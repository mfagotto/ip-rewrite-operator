/*
Copyright 2026 The ip-rewrite-operator Authors.
Licensed under the Apache License, Version 2.0.
*/

package webhook

import (
	"context"
	"encoding/json"
	"testing"

	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	virtv1 "kubevirt.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	iprewritev1alpha1 "github.com/mfagotto/ip-rewrite-operator/api/v1alpha1"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := iprewritev1alpha1.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return s
}

func fakeClientWithTargetNS(t *testing.T, namespaces ...string) client.Client {
	t.Helper()
	return fakeClientWithModeAndNS(t, "", namespaces...)
}

func fakeClientWithModeAndNS(t *testing.T, mode string, namespaces ...string) client.Client {
	t.Helper()
	cfg := &iprewritev1alpha1.IPRewriteConfig{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		Spec: iprewritev1alpha1.IPRewriteConfigSpec{
			TargetNamespaceMode: mode,
			TargetNamespaces:    namespaces,
		},
	}
	return fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(cfg).Build()
}

func rewritePod(ns string) corev1.Pod {
	return corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "virt-launcher-x",
			Namespace: ns,
			Labels: map[string]string{
				EnabledLabel: "true",
			},
			Annotations: map[string]string{
				"iprewrite.reip.io/eth0-ip": "10.0.2.100/24;10.0.2.1",
			},
		},
		Spec: corev1.PodSpec{
			Volumes: []corev1.Volume{{
				Name: "rootdisk",
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "rootdisk"},
				},
			}},
			Containers: []corev1.Container{{Name: "compute", Image: "kubevirt/virt-launcher"}},
		},
	}
}

func TestAnnotationsToEnvVars(t *testing.T) {
	env := annotationsToEnvVars(map[string]string{
		"iprewrite.reip.io/eth0-ip": "10.0.2.100/24;10.0.2.1",
		"iprewrite.reip.io/dns":     "10.0.2.10,10.0.2.11",
		"other.io/foo":              "bar",
	})
	if len(env) != 2 {
		t.Fatalf("expected 2 env vars, got %d", len(env))
	}
	if env[0].Name != "IPREWRITE_DNS" || env[0].Value != "10.0.2.10,10.0.2.11" {
		t.Fatalf("unexpected DNS env: %+v", env[0])
	}
	if env[1].Name != "IPREWRITE_ETH0_IP" || env[1].Value != "10.0.2.100/24;10.0.2.1" {
		t.Fatalf("unexpected eth0 env: %+v", env[1])
	}
}

func TestHandleMigrationSkip(t *testing.T) {
	pod := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "virt-launcher-x",
			Labels: map[string]string{
				EnabledLabel:             "true",
				virtv1.MigrationJobLabel: "abc",
			},
			Annotations: map[string]string{
				"iprewrite.reip.io/eth0-ip": "10.0.2.100/24;10.0.2.1",
			},
		},
	}
	raw, _ := json.Marshal(pod)
	h := &Handler{
		Client:             fakeClientWithTargetNS(t, "my-vms"),
		InitContainerImage: "test:latest",
		RequestKVMDevice:   true,
	}
	resp := h.Handle(context.Background(), admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Namespace: "my-vms",
			Object:    runtime.RawExtension{Raw: raw},
		},
	})
	if !resp.Allowed || len(resp.Patches) != 0 {
		t.Fatalf("expected allow with no patches for migration pod, got allowed=%v patches=%d", resp.Allowed, len(resp.Patches))
	}
}

func TestDesiredConfigFingerprintStable(t *testing.T) {
	a := map[string]string{
		"iprewrite.reip.io/dns":     "8.8.8.8,1.1.1.1",
		"iprewrite.reip.io/eth0-ip": "192.168.100.60/24;192.168.100.1",
		AppliedAnnotation:           "should-be-ignored",
		"unrelated":                 "x",
	}
	b := map[string]string{
		"iprewrite.reip.io/eth0-ip": "192.168.100.60/24;192.168.100.1",
		"iprewrite.reip.io/dns":     "8.8.8.8,1.1.1.1",
	}
	fa, fb := DesiredConfigFingerprint(a), DesiredConfigFingerprint(b)
	if fa == "" || fa != fb {
		t.Fatalf("expected stable fingerprint, got %q vs %q", fa, fb)
	}
	b["iprewrite.reip.io/eth0-ip"] = "192.168.100.61/24;192.168.100.1"
	if DesiredConfigFingerprint(b) == fa {
		t.Fatal("fingerprint should change when IP changes")
	}
}

func TestHandleSkipsWhenAppliedMatches(t *testing.T) {
	anns := map[string]string{
		"iprewrite.reip.io/eth0-ip": "10.0.2.100/24;10.0.2.1",
		"iprewrite.reip.io/dns":     "10.0.2.10,10.0.2.11",
	}
	anns[AppliedAnnotation] = DesiredConfigFingerprint(anns)
	pod := rewritePod("my-vms")
	pod.Annotations = anns
	raw, _ := json.Marshal(pod)
	h := &Handler{
		Client:             fakeClientWithTargetNS(t, "my-vms"),
		InitContainerImage: "init:dev",
	}
	resp := h.Handle(context.Background(), admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Namespace: "my-vms",
			Object:    runtime.RawExtension{Raw: raw},
		},
	})
	if !resp.Allowed || len(resp.Patches) != 0 {
		t.Fatalf("expected allow with no patches when applied matches, got allowed=%v patches=%d", resp.Allowed, len(resp.Patches))
	}
}

func TestHandleInjectsInit(t *testing.T) {
	pod := rewritePod("my-vms")
	raw, _ := json.Marshal(pod)
	h := &Handler{
		Client:                  fakeClientWithTargetNS(t, "my-vms"),
		InitContainerImage:      "init:dev",
		InitContainerPullPolicy: corev1.PullIfNotPresent,
		RequestKVMDevice:        true,
	}
	resp := h.Handle(context.Background(), admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Namespace: "my-vms",
			Object:    runtime.RawExtension{Raw: raw},
		},
	})
	if !resp.Allowed {
		t.Fatalf("expected allowed")
	}
	if len(resp.Patches) == 0 {
		t.Fatalf("expected JSON patches for init injection")
	}
}

func TestHandleSkipsOutsideTargetNamespaces(t *testing.T) {
	pod := rewritePod("other-ns")
	raw, _ := json.Marshal(pod)
	h := &Handler{
		Client:             fakeClientWithTargetNS(t, "my-vms"),
		InitContainerImage: "init:dev",
		RequestKVMDevice:   true,
	}
	resp := h.Handle(context.Background(), admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Namespace: "other-ns",
			Object:    runtime.RawExtension{Raw: raw},
		},
	})
	if !resp.Allowed || len(resp.Patches) != 0 {
		t.Fatalf("expected allow with no patches outside targetNamespaces, got allowed=%v patches=%d", resp.Allowed, len(resp.Patches))
	}
}

// TestPhase0aGAScopeMatrix mirrors the 0.2.0 matrix scope checks that gate 0.2.1 Phase 0a.
// The out-of-NS + enabled=true case FAILED on 0.2.0 and must PASS here (no inject).
func TestPhase0aGAScopeMatrix(t *testing.T) {
	type tc struct {
		name        string
		podNS       string
		mode        string
		targetNS    []string
		emptyList   bool // explicit empty AllowList
		annotations map[string]string
		wantInject  bool
	}
	cases := []tc{
		{
			name:       "in-scope enabled+ip injects",
			podNS:      "vm-net-demo",
			targetNS:   []string{"vm-net-demo"},
			wantInject: true,
		},
		{
			name:       "out-of-NS enabled+ip must NOT inject (0.2.0 FAIL → 0.2.1 PASS)",
			podNS:      "foreign-ns",
			targetNS:   []string{"vm-net-demo"},
			wantInject: false,
		},
		{
			name:       "AllowList empty targetNamespaces list skips",
			podNS:      "vm-net-demo",
			emptyList:  true,
			wantInject: false,
		},
		{
			name:        "in-scope enabled without *-ip skips (label-only ≠ rewrite)",
			podNS:       "vm-net-demo",
			targetNS:    []string{"vm-net-demo"},
			annotations: map[string]string{
				// no *-ip / dns
			},
			wantInject: false,
		},
		{
			name:       "multi targetNS includes pod NS",
			podNS:      "team-b",
			targetNS:   []string{"team-a", "team-b"},
			wantInject: true,
		},
		{
			name:       "mode All injects outside former allow-list",
			podNS:      "foreign-ns",
			mode:       iprewritev1alpha1.TargetNamespaceModeAll,
			targetNS:   []string{"vm-net-demo"},
			wantInject: true,
		},
		{
			name:       "mode All with empty list still injects",
			podNS:      "anywhere",
			mode:       iprewritev1alpha1.TargetNamespaceModeAll,
			emptyList:  true,
			wantInject: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pod := rewritePod(c.podNS)
			if c.annotations != nil {
				pod.Annotations = c.annotations
			}
			raw, err := json.Marshal(pod)
			if err != nil {
				t.Fatal(err)
			}
			var cl client.Client
			switch {
			case c.emptyList:
				cl = fakeClientWithModeAndNS(t, c.mode /* may be "" → AllowList */)
			default:
				cl = fakeClientWithModeAndNS(t, c.mode, c.targetNS...)
			}
			h := &Handler{Client: cl, InitContainerImage: "init:dev", RequestKVMDevice: true}
			resp := h.Handle(context.Background(), admission.Request{
				AdmissionRequest: admissionv1.AdmissionRequest{
					Namespace: c.podNS,
					Object:    runtime.RawExtension{Raw: raw},
				},
			})
			if !resp.Allowed {
				t.Fatalf("expected Allowed (fail-open for pod)")
			}
			gotInject := len(resp.Patches) > 0
			if gotInject != c.wantInject {
				t.Fatalf("inject=%v want %v (patches=%d)", gotInject, c.wantInject, len(resp.Patches))
			}
		})
	}
}

func TestHandleSkipsWhenNoClient(t *testing.T) {
	pod := rewritePod("my-vms")
	raw, _ := json.Marshal(pod)
	h := &Handler{
		InitContainerImage: "init:dev",
		RequestKVMDevice:   true,
	}
	resp := h.Handle(context.Background(), admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Namespace: "my-vms",
			Object:    runtime.RawExtension{Raw: raw},
		},
	})
	if !resp.Allowed || len(resp.Patches) != 0 {
		t.Fatalf("expected allow with no patches when Client is nil, got allowed=%v patches=%d", resp.Allowed, len(resp.Patches))
	}
}

func TestHandleSkipsWhenNoIPRewriteConfig(t *testing.T) {
	pod := rewritePod("my-vms")
	raw, _ := json.Marshal(pod)
	h := &Handler{
		Client:             fake.NewClientBuilder().WithScheme(testScheme(t)).Build(),
		InitContainerImage: "init:dev",
	}
	resp := h.Handle(context.Background(), admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Namespace: "my-vms",
			Object:    runtime.RawExtension{Raw: raw},
		},
	})
	if !resp.Allowed || len(resp.Patches) != 0 {
		t.Fatalf("expected allow with no patches when config missing, got allowed=%v patches=%d", resp.Allowed, len(resp.Patches))
	}
}

func TestHandleBlockVolumeDevice(t *testing.T) {
	pod := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Annotations: map[string]string{
				"iprewrite.reip.io/eth0-ip": "10.0.2.100/24;10.0.2.1",
			},
		},
		Spec: corev1.PodSpec{
			Volumes: []corev1.Volume{{
				Name: "rootdisk",
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "rootdisk"},
				},
			}},
			Containers: []corev1.Container{{
				Name: "compute",
				VolumeDevices: []corev1.VolumeDevice{{
					Name:       "rootdisk",
					DevicePath: "/dev/rootdisk",
				}},
			}},
		},
	}
	blocks := blockModeVolumes(&pod)
	if !blocks["rootdisk"] {
		t.Fatal("expected rootdisk as block")
	}
	mounts, devices := pvcVolumeAccess(pod.Spec.Volumes, blocks)
	if len(mounts) != 0 || len(devices) != 1 || devices[0].DevicePath != "/disks/rootdisk" {
		t.Fatalf("mounts=%v devices=%v", mounts, devices)
	}
}
