/*
Copyright 2026 The ip-rewrite-operator Authors.
Licensed under the Apache License, Version 2.0.

Design inspired by the Soteria IP rewrite webhook (Apache-2.0);
see NOTICE for attribution.
*/

// Package webhook injects an IP rewrite init container into virt-launcher pods.
package webhook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/types"
	virtv1 "kubevirt.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	iprewritev1alpha1 "github.com/mfagotto/ip-rewrite-operator/api/v1alpha1"
)

const (
	// EnabledLabel opts a VM (via pod template) into IP rewrite.
	EnabledLabel = "iprewrite.reip.io/enabled"

	// AppliedAnnotation stores DesiredConfigFingerprint of the last successfully
	// applied IP/DNS annotations. When it matches the current desired fingerprint,
	// the webhook skips init injection (stop/start with unchanged IP → no re-IP).
	AppliedAnnotation = "iprewrite.reip.io/applied"

	// AnnotationPrefix is the shared prefix for IP/DNS/applied annotations.
	AnnotationPrefix = "iprewrite.reip.io/"
	dnsSuffix        = "dns"
	ipSuffix         = "-ip"

	initContainerName = "ip-rewrite"
	diskMountPrefix   = "/disks/"
	diskDevicePrefix  = "/disks/"
	kvmDeviceResource = "devices.kubevirt.io/kvm"

	// DefaultInitContainerImage used when not configured.
	DefaultInitContainerImage = "quay.io/mfagotto/ip-rewrite-operator:init-0.2.0"

	// MutatePodPath is the admission webhook HTTP path.
	MutatePodPath = "/mutate-v1-pod"

	// ipConfigName is the conventional singleton IPRewriteConfig.
	ipConfigName = "cluster"
)

// Handler mutates pods labeled for IP rewrite.
type Handler struct {
	Client                  client.Client
	InitContainerImage      string
	RequestKVMDevice        bool
	InitContainerPullPolicy corev1.PullPolicy
}

// Handle processes Pod CREATE admission requests (fail-open on internal errors).
func (h *Handler) Handle(ctx context.Context, req admission.Request) admission.Response {
	logger := log.FromContext(ctx)

	pod := &corev1.Pod{}
	if err := json.Unmarshal(req.Object.Raw, pod); err != nil {
		logger.Error(err, "Failed to unmarshal Pod, admitting unmodified (fail-open)")
		return admission.Allowed("")
	}

	logger = logger.WithValues("pod", pod.Name, "namespace", req.Namespace)

	if _, isMigration := pod.Labels[virtv1.MigrationJobLabel]; isMigration {
		logger.Info("Skipping injection for migration pod")
		return admission.Allowed("")
	}

	for _, c := range pod.Spec.InitContainers {
		if c.Name == initContainerName {
			logger.Info("Init container already present, skipping injection")
			return admission.Allowed("")
		}
	}

	ns := req.Namespace
	if ns == "" {
		ns = pod.Namespace
	}
	if !h.namespaceTargeted(ctx, ns) {
		logger.Info("Namespace not in IPRewriteConfig.targetNamespaces, skipping injection",
			"namespace", ns)
		return admission.Allowed("")
	}

	envVars := annotationsToEnvVars(pod.Annotations)
	if len(envVars) == 0 {
		logger.Info("No IP rewrite annotations found, skipping injection")
		return admission.Allowed("")
	}

	desired := DesiredConfigFingerprint(pod.Annotations)
	if applied := pod.Annotations[AppliedAnnotation]; applied != "" && applied == desired {
		logger.Info("Desired IP config unchanged (applied fingerprint match), skipping injection",
			"fingerprint", desired)
		return admission.Allowed("")
	}

	image := h.InitContainerImage
	if image == "" {
		image = DefaultInitContainerImage
	}
	pullPolicy := h.InitContainerPullPolicy
	if pullPolicy == "" {
		pullPolicy = corev1.PullIfNotPresent
	}

	blockVolumes := blockModeVolumes(pod)
	volumeMounts, volumeDevices := pvcVolumeAccess(pod.Spec.Volumes, blockVolumes)

	guestfsEnv := []corev1.EnvVar{
		{Name: "LIBGUESTFS_BACKEND", Value: "direct"},
		{Name: "LIBGUESTFS_PATH", Value: "/guestfs-appliance"},
	}
	envVars = append(guestfsEnv, envVars...)

	runAsUser := int64(107)
	runAsNonRoot := true
	allowPrivEsc := false
	initContainer := corev1.Container{
		Name:            initContainerName,
		Image:           image,
		ImagePullPolicy: pullPolicy,
		Env:             envVars,
		VolumeMounts:    volumeMounts,
		VolumeDevices:   volumeDevices,
		SecurityContext: &corev1.SecurityContext{
			RunAsUser:                &runAsUser,
			RunAsNonRoot:             &runAsNonRoot,
			AllowPrivilegeEscalation: &allowPrivEsc,
			Capabilities: &corev1.Capabilities{
				Drop: []corev1.Capability{"ALL"},
			},
		},
	}

	if h.RequestKVMDevice {
		initContainer.Resources = corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				corev1.ResourceName(kvmDeviceResource): resource.MustParse("1"),
			},
		}
	}

	pod.Spec.InitContainers = append([]corev1.Container{initContainer}, pod.Spec.InitContainers...)

	marshaledPod, err := json.Marshal(pod)
	if err != nil {
		logger.Error(err, "Failed to marshal mutated Pod, admitting unmodified (fail-open)")
		return admission.Allowed("")
	}

	logger.Info("Injected IP rewrite init container",
		"image", image,
		"envVars", len(envVars),
		"volumeMounts", len(volumeMounts),
		"volumeDevices", len(volumeDevices))

	return admission.PatchResponseFromRaw(req.Object.Raw, marshaledPod)
}

// namespaceTargeted reports whether ns is listed in any IPRewriteConfig.targetNamespaces.
// If the config cannot be read, returns false (admit unmodified — fail-open for the pod,
// conservative for rewrite). Matches VMApplied gating.
func (h *Handler) namespaceTargeted(ctx context.Context, ns string) bool {
	if ns == "" || h.Client == nil {
		return false
	}
	list := &iprewritev1alpha1.IPRewriteConfigList{}
	if err := h.Client.List(ctx, list); err != nil {
		log.FromContext(ctx).Error(err, "Failed to list IPRewriteConfig, skipping injection (fail-open)")
		return false
	}
	for i := range list.Items {
		for _, t := range list.Items[i].Spec.TargetNamespaces {
			if t == ns {
				return true
			}
		}
	}
	cfg := &iprewritev1alpha1.IPRewriteConfig{}
	if err := h.Client.Get(ctx, types.NamespacedName{Name: ipConfigName}, cfg); err != nil {
		return false
	}
	for _, t := range cfg.Spec.TargetNamespaces {
		if t == ns {
			return true
		}
	}
	return false
}

func annotationsToEnvVars(annotations map[string]string) []corev1.EnvVar {
	keys := make([]string, 0, len(annotations))
	for key := range annotations {
		if strings.HasPrefix(key, AnnotationPrefix) && key != AppliedAnnotation {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)

	var envVars []corev1.EnvVar
	for _, key := range keys {
		value := annotations[key]
		suffix := key[len(AnnotationPrefix):]
		switch {
		case suffix == dnsSuffix:
			envVars = append(envVars, corev1.EnvVar{Name: "IPREWRITE_DNS", Value: value})
		case strings.HasSuffix(suffix, ipSuffix):
			name := suffix[:len(suffix)-len(ipSuffix)]
			envName := "IPREWRITE_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_IP"
			envVars = append(envVars, corev1.EnvVar{Name: envName, Value: value})
		}
	}
	return envVars
}

// DesiredConfigFingerprint returns a stable SHA-256 hex digest of the desired
// IP/DNS rewrite annotations (excludes the applied marker itself).
func DesiredConfigFingerprint(annotations map[string]string) string {
	lines := make([]string, 0, len(annotations))
	for key, value := range annotations {
		if !strings.HasPrefix(key, AnnotationPrefix) || key == AppliedAnnotation {
			continue
		}
		suffix := key[len(AnnotationPrefix):]
		if suffix != dnsSuffix && !strings.HasSuffix(suffix, ipSuffix) {
			continue
		}
		lines = append(lines, key+"="+value)
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

func blockModeVolumes(pod *corev1.Pod) map[string]bool {
	blocks := make(map[string]bool)
	for _, c := range pod.Spec.Containers {
		for _, vd := range c.VolumeDevices {
			blocks[vd.Name] = true
		}
	}
	for _, c := range pod.Spec.InitContainers {
		for _, vd := range c.VolumeDevices {
			blocks[vd.Name] = true
		}
	}
	return blocks
}

func pvcVolumeAccess(volumes []corev1.Volume, blockVolumes map[string]bool) ([]corev1.VolumeMount, []corev1.VolumeDevice) {
	var mounts []corev1.VolumeMount
	var devices []corev1.VolumeDevice
	for _, vol := range volumes {
		if vol.PersistentVolumeClaim == nil {
			continue
		}
		if blockVolumes[vol.Name] {
			devices = append(devices, corev1.VolumeDevice{
				Name:       vol.Name,
				DevicePath: diskDevicePrefix + vol.Name,
			})
		} else {
			mounts = append(mounts, corev1.VolumeMount{
				Name:      vol.Name,
				MountPath: diskMountPrefix + vol.Name,
			})
		}
	}
	return mounts, devices
}
