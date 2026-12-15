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
	// applied rewrite annotations. When it matches the current desired fingerprint,
	// the webhook skips init injection (stop/start with unchanged config → no re-IP).
	AppliedAnnotation = "iprewrite.reip.io/applied"

	// AnnotationPrefix is the shared prefix for rewrite annotations.
	AnnotationPrefix = "iprewrite.reip.io/"
	dnsSuffix        = "dns"
	ipSuffix         = "-ip"
	modeSuffix       = "-mode"
	macSuffix        = "-mac"
	interfaceSuffix  = "-interface"

	// ModeDHCP / ModeStatic are values for iprewrite.reip.io/<id>-mode.
	ModeDHCP   = "dhcp"
	ModeStatic = "static"

	initContainerName = "ip-rewrite"
	diskMountPrefix   = "/disks/"
	diskDevicePrefix  = "/disks/"
	kvmDeviceResource = "devices.kubevirt.io/kvm"

	// DefaultInitContainerImage used when not configured.
	DefaultInitContainerImage = "quay.io/mfagotto/ip-rewrite-operator:init-0.2.1"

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
		logger.Info("Namespace not allowed by IPRewriteConfig (targetNamespaceMode/targetNamespaces), skipping injection",
			"namespace", ns)
		return admission.Allowed("")
	}

	if !HasRewriteRequest(pod.Annotations) {
		logger.Info("No IP rewrite annotations found, skipping injection")
		return admission.Allowed("")
	}

	if err := ValidateBindingMethod(pod.Annotations); err != nil {
		logger.Info("Rejecting pod: invalid IP rewrite binding method", "reason", err.Error())
		return admission.Denied(err.Error())
	}

	envVars := annotationsToEnvVars(pod.Annotations)
	if len(envVars) == 0 {
		logger.Info("No IP rewrite env mapping produced, skipping injection")
		return admission.Allowed("")
	}

	desired := DesiredConfigFingerprint(pod.Annotations)
	if applied := pod.Annotations[AppliedAnnotation]; applied != "" && applied == desired {
		logger.Info("Desired IP config unchanged (applied fingerprint match), skipping injection",
			"fingerprint", desired)
		return admission.Allowed("")
	}

	image, pullPolicy, requestKVM := h.resolveInitSettings(ctx)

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

	if requestKVM {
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

// namespaceTargeted reports whether ns is allowed by IPRewriteConfig
// (AllowList membership or mode All). If the config cannot be read, returns
// false (admit unmodified — fail-open for the pod, conservative for rewrite).
// Matches VMApplied gating.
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
		if list.Items[i].Spec.NamespaceAllowed(ns) {
			return true
		}
	}
	cfg := &iprewritev1alpha1.IPRewriteConfig{}
	if err := h.Client.Get(ctx, types.NamespacedName{Name: ipConfigName}, cfg); err != nil {
		return false
	}
	return cfg.Spec.NamespaceAllowed(ns)
}

// ipRewriteConfig returns the cluster singleton IPRewriteConfig when readable.
func (h *Handler) ipRewriteConfig(ctx context.Context) (*iprewritev1alpha1.IPRewriteConfig, bool) {
	if h.Client == nil {
		return nil, false
	}
	cfg := &iprewritev1alpha1.IPRewriteConfig{}
	if err := h.Client.Get(ctx, types.NamespacedName{Name: ipConfigName}, cfg); err != nil {
		list := &iprewritev1alpha1.IPRewriteConfigList{}
		if err := h.Client.List(ctx, list); err != nil || len(list.Items) == 0 {
			return nil, false
		}
		return &list.Items[0], true
	}
	return cfg, true
}

// resolveInitSettings prefers IPRewriteConfig.spec over Deployment flag defaults.
func (h *Handler) resolveInitSettings(ctx context.Context) (string, corev1.PullPolicy, bool) {
	image := h.InitContainerImage
	if image == "" {
		image = DefaultInitContainerImage
	}
	pullPolicy := h.InitContainerPullPolicy
	if pullPolicy == "" {
		pullPolicy = corev1.PullIfNotPresent
	}
	requestKVM := h.RequestKVMDevice

	cfg, ok := h.ipRewriteConfig(ctx)
	if !ok {
		return image, pullPolicy, requestKVM
	}
	if v := strings.TrimSpace(cfg.Spec.InitContainerImage); v != "" {
		image = v
	}
	if v := strings.TrimSpace(cfg.Spec.InitContainerPullPolicy); v != "" {
		pullPolicy = corev1.PullPolicy(v)
	}
	if cfg.Spec.RequestKVMDevice != nil {
		requestKVM = *cfg.Spec.RequestKVMDevice
	}
	return image, pullPolicy, requestKVM
}

// ValidateBindingMethod enforces mutual exclusion of the two admin binding styles:
//
//	Method 1 — guest OS interface name + IP/mode (no *-mac on the VM)
//	Method 2 — MAC + IP/mode (*-mac present; every rewrite id must have *-mac)
//
// Mixing guest-name-only targets with *-mac targets on the same VM is rejected.
func ValidateBindingMethod(annotations map[string]string) error {
	macIDs := map[string]struct{}{}
	guestOnlyIDs := map[string]struct{}{}

	for key, value := range annotations {
		if !strings.HasPrefix(key, AnnotationPrefix) || key == AppliedAnnotation {
			continue
		}
		if strings.TrimSpace(value) == "" {
			continue
		}
		suffix := key[len(AnnotationPrefix):]
		switch {
		case strings.HasSuffix(suffix, macSuffix):
			id := suffix[:len(suffix)-len(macSuffix)]
			if id != "" {
				macIDs[id] = struct{}{}
			}
		}
	}

	for key, value := range annotations {
		if !strings.HasPrefix(key, AnnotationPrefix) || key == AppliedAnnotation {
			continue
		}
		suffix := key[len(AnnotationPrefix):]
		var id string
		switch {
		case strings.HasSuffix(suffix, ipSuffix) && strings.TrimSpace(value) != "":
			id = suffix[:len(suffix)-len(ipSuffix)]
		case strings.HasSuffix(suffix, modeSuffix) && strings.EqualFold(strings.TrimSpace(value), ModeDHCP):
			id = suffix[:len(suffix)-len(modeSuffix)]
		default:
			continue
		}
		if id == "" {
			continue
		}
		if _, ok := macIDs[id]; !ok {
			guestOnlyIDs[id] = struct{}{}
		}
	}

	if len(macIDs) > 0 && len(guestOnlyIDs) > 0 {
		return errBindingMethodMixed
	}
	return nil
}

// errBindingMethodMixed is returned when Method 1 and Method 2 annotations coexist.
var errBindingMethodMixed = bindingMethodError(
	"iprewrite: choose one binding method per VM — either guest interface name + IP " +
		"(e.g. enp1s0-ip) OR MAC + IP (*-mac with matching *-ip/*-mode); do not mix both",
)

type bindingMethodError string

func (e bindingMethodError) Error() string { return string(e) }

// HasRewriteRequest reports whether annotations request a rewrite: at least one
// *-ip value, or *-mode=dhcp (DHCP can omit *-ip).
func HasRewriteRequest(annotations map[string]string) bool {
	for key, value := range annotations {
		if !strings.HasPrefix(key, AnnotationPrefix) || key == AppliedAnnotation {
			continue
		}
		suffix := key[len(AnnotationPrefix):]
		switch {
		case strings.HasSuffix(suffix, ipSuffix) && strings.TrimSpace(value) != "":
			return true
		case strings.HasSuffix(suffix, modeSuffix) && strings.EqualFold(strings.TrimSpace(value), ModeDHCP):
			return true
		}
	}
	return false
}

// IsDHCPOnly reports whether the desired config has no static *-ip addresses
// (DHCP-only or empty). Used by the applied reconciler stamp policy.
func IsDHCPOnly(annotations map[string]string) bool {
	hasDHCP := false
	for key, value := range annotations {
		if !strings.HasPrefix(key, AnnotationPrefix) || key == AppliedAnnotation {
			continue
		}
		suffix := key[len(AnnotationPrefix):]
		if strings.HasSuffix(suffix, ipSuffix) && strings.TrimSpace(value) != "" {
			return false
		}
		if strings.HasSuffix(suffix, modeSuffix) && strings.EqualFold(strings.TrimSpace(value), ModeDHCP) {
			hasDHCP = true
		}
	}
	return hasDHCP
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
			envVars = append(envVars, corev1.EnvVar{Name: envName(name, "IP"), Value: value})
		case strings.HasSuffix(suffix, modeSuffix):
			name := suffix[:len(suffix)-len(modeSuffix)]
			envVars = append(envVars, corev1.EnvVar{Name: envName(name, "MODE"), Value: value})
		case strings.HasSuffix(suffix, macSuffix):
			name := suffix[:len(suffix)-len(macSuffix)]
			envVars = append(envVars, corev1.EnvVar{Name: envName(name, "MAC"), Value: value})
		case strings.HasSuffix(suffix, interfaceSuffix):
			name := suffix[:len(suffix)-len(interfaceSuffix)]
			envVars = append(envVars, corev1.EnvVar{Name: envName(name, "INTERFACE"), Value: value})
		}
	}
	return envVars
}

func envName(id, kind string) string {
	return "IPREWRITE_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_" + kind
}

// DesiredConfigFingerprint returns a stable SHA-256 hex digest of the desired
// rewrite annotations (IP/DNS/mode/mac/interface; excludes the applied marker).
func DesiredConfigFingerprint(annotations map[string]string) string {
	lines := make([]string, 0, len(annotations))
	for key, value := range annotations {
		if !strings.HasPrefix(key, AnnotationPrefix) || key == AppliedAnnotation {
			continue
		}
		suffix := key[len(AnnotationPrefix):]
		if !fingerprintKey(suffix) {
			continue
		}
		lines = append(lines, key+"="+value)
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

func fingerprintKey(suffix string) bool {
	if suffix == dnsSuffix {
		return true
	}
	for _, s := range []string{ipSuffix, modeSuffix, macSuffix, interfaceSuffix} {
		if strings.HasSuffix(suffix, s) {
			return true
		}
	}
	return false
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
