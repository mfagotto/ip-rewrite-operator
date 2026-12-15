/*
Copyright 2026 The ip-rewrite-operator Authors.
Licensed under the Apache License, Version 2.0.
*/

package webhook

import (
	"context"
	"encoding/json"
	"strings"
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
		"iprewrite.reip.io/eth0-ip":        "10.0.2.100/24;10.0.2.1",
		"iprewrite.reip.io/eth0-mode":      "static",
		"iprewrite.reip.io/eth0-mac":       "02:00:00:aa:bb:cc",
		"iprewrite.reip.io/eth0-interface": "net1",
		"iprewrite.reip.io/dns":            "10.0.2.10,10.0.2.11",
		"other.io/foo":                     "bar",
	})
	want := map[string]string{
		"IPREWRITE_DNS":            "10.0.2.10,10.0.2.11",
		"IPREWRITE_ETH0_IP":        "10.0.2.100/24;10.0.2.1",
		"IPREWRITE_ETH0_INTERFACE": "net1",
		"IPREWRITE_ETH0_MAC":       "02:00:00:aa:bb:cc",
		"IPREWRITE_ETH0_MODE":      "static",
	}
	if len(env) != len(want) {
		t.Fatalf("expected %d env vars, got %d (%+v)", len(want), len(env), env)
	}
	for _, e := range env {
		if want[e.Name] != e.Value {
			t.Fatalf("env %s=%q want %q", e.Name, e.Value, want[e.Name])
		}
	}
}

func TestHasRewriteRequestAndDHCPOnly(t *testing.T) {
	if HasRewriteRequest(map[string]string{"iprewrite.reip.io/dns": "8.8.8.8"}) {
		t.Fatal("dns-only must not request rewrite")
	}
	if !HasRewriteRequest(map[string]string{"iprewrite.reip.io/eth0-ip": "10.0.0.1/24;10.0.0.254"}) {
		t.Fatal("*-ip must request rewrite")
	}
	dhcp := map[string]string{"iprewrite.reip.io/net1-mode": "dhcp", "iprewrite.reip.io/net1-mac": "02:00:00:11:22:33"}
	if !HasRewriteRequest(dhcp) {
		t.Fatal("mode=dhcp must request rewrite")
	}
	if !IsDHCPOnly(dhcp) {
		t.Fatal("expected DHCP-only")
	}
	if IsDHCPOnly(map[string]string{
		"iprewrite.reip.io/eth0-mode": "dhcp",
		"iprewrite.reip.io/eth0-ip":   "10.0.0.1/24;10.0.0.254",
	}) {
		t.Fatal("static IP present → not DHCP-only")
	}
}

func TestDesiredConfigFingerprintIncludesCompanions(t *testing.T) {
	base := map[string]string{"iprewrite.reip.io/eth0-ip": "10.0.0.1/24;10.0.0.254"}
	withMac := map[string]string{
		"iprewrite.reip.io/eth0-ip":  "10.0.0.1/24;10.0.0.254",
		"iprewrite.reip.io/eth0-mac": "02:00:00:aa:bb:cc",
	}
	if DesiredConfigFingerprint(base) == DesiredConfigFingerprint(withMac) {
		t.Fatal("fingerprint must change when MAC targeting is added")
	}
}

func TestValidateBindingMethod(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		anns    map[string]string
		wantErr bool
	}{
		{
			name: "method1 guest name only",
			anns: map[string]string{
				"iprewrite.reip.io/enp1s0-ip": "10.0.2.100/24;10.0.2.1",
			},
		},
		{
			name: "method2 mac + ip",
			anns: map[string]string{
				"iprewrite.reip.io/nic0-mac": "02:00:00:aa:bb:cc",
				"iprewrite.reip.io/nic0-ip":  "10.0.2.100/24;10.0.2.1",
			},
		},
		{
			name: "method2 multi-nic all mac",
			anns: map[string]string{
				"iprewrite.reip.io/nic0-mac": "02:00:00:aa:bb:01",
				"iprewrite.reip.io/nic0-ip":  "10.0.2.100/24;10.0.2.1",
				"iprewrite.reip.io/nic1-mac": "02:00:00:aa:bb:02",
				"iprewrite.reip.io/nic1-ip":  "10.0.3.100/24;10.0.3.1",
			},
		},
		{
			name: "method2 dhcp by mac",
			anns: map[string]string{
				"iprewrite.reip.io/nic0-mac":  "02:00:00:aa:bb:cc",
				"iprewrite.reip.io/nic0-mode": "dhcp",
			},
		},
		{
			name: "reject mix guest-name and mac",
			anns: map[string]string{
				"iprewrite.reip.io/enp1s0-ip": "10.0.2.100/24;10.0.2.1",
				"iprewrite.reip.io/nic0-mac":  "02:00:00:aa:bb:cc",
				"iprewrite.reip.io/nic0-ip":   "10.0.3.100/24;10.0.3.1",
			},
			wantErr: true,
		},
		{
			name: "reject partial mac on one of two nics",
			anns: map[string]string{
				"iprewrite.reip.io/nic0-mac": "02:00:00:aa:bb:01",
				"iprewrite.reip.io/nic0-ip":  "10.0.2.100/24;10.0.2.1",
				"iprewrite.reip.io/nic1-ip":  "10.0.3.100/24;10.0.3.1",
			},
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateBindingMethod(tc.anns)
			if tc.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestHandleDeniesMixedBindingMethod(t *testing.T) {
	pod := rewritePod("my-vms")
	pod.Annotations = map[string]string{
		"iprewrite.reip.io/enp1s0-ip": "10.0.2.100/24;10.0.2.1",
		"iprewrite.reip.io/nic0-mac":  "02:00:00:aa:bb:cc",
		"iprewrite.reip.io/nic0-ip":   "10.0.3.100/24;10.0.3.1",
	}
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
	if resp.Allowed {
		t.Fatal("expected Denied for mixed Method 1 + Method 2 annotations")
	}
	if resp.Result == nil || !strings.Contains(resp.Result.Message, "binding method") {
		t.Fatalf("expected binding method deny message, got %#v", resp.Result)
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

func TestResolveInitSettingsPrefersIPRewriteConfig(t *testing.T) {
	cfg := &iprewritev1alpha1.IPRewriteConfig{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		Spec: iprewritev1alpha1.IPRewriteConfigSpec{
			TargetNamespaces:        []string{"my-vms"},
			InitContainerImage:      "quay.io/example/init:from-cr",
			InitContainerPullPolicy: "Always",
			RequestKVMDevice:        boolPtr(false),
		},
	}
	cl := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(cfg).Build()
	h := &Handler{
		Client:                  cl,
		InitContainerImage:      "init:flag-default",
		InitContainerPullPolicy: corev1.PullIfNotPresent,
		RequestKVMDevice:        true,
	}
	image, pull, kvm := h.resolveInitSettings(context.Background())
	if image != "quay.io/example/init:from-cr" {
		t.Fatalf("image=%q want CR override", image)
	}
	if pull != corev1.PullAlways {
		t.Fatalf("pull=%q want Always", pull)
	}
	if kvm {
		t.Fatal("expected RequestKVMDevice=false from CR")
	}
}

func boolPtr(v bool) *bool { return &v }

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
		{
			name:     "in-scope mode=dhcp without *-ip injects",
			podNS:    "vm-net-demo",
			targetNS: []string{"vm-net-demo"},
			annotations: map[string]string{
				"iprewrite.reip.io/net1-mode": "dhcp",
				"iprewrite.reip.io/net1-mac":  "02:00:00:11:22:33",
			},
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
