/*
Copyright 2026 The ip-rewrite-operator Authors.
Licensed under the Apache License, Version 2.0.
*/

package controller

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// desiredSCC returns the SecurityContextConstraints object the operator owns.
// Mirrors config/openshift/scc.yaml (virt-launcher + IP rewrite init privileges).
func desiredSCC() *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   "security.openshift.io",
		Version: "v1",
		Kind:    "SecurityContextConstraints",
	})
	u.SetName(sccName)
	u.SetLabels(map[string]string{
		"app.kubernetes.io/name": "ip-rewrite-operator",
	})
	u.SetAnnotations(map[string]string{
		"kubernetes.io/description": "SCC for virt-launcher pods with IP rewrite init container",
	})
	_ = unstructured.SetNestedStringSlice(u.Object, []string{"NET_BIND_SERVICE", "SYS_NICE"}, "allowedCapabilities")
	_ = unstructured.SetNestedStringSlice(u.Object, []string{"*"}, "volumes")
	_ = unstructured.SetNestedField(u.Object, true, "allowHostDirVolumePlugin")
	_ = unstructured.SetNestedField(u.Object, false, "allowHostNetwork")
	_ = unstructured.SetNestedField(u.Object, false, "allowHostPorts")
	_ = unstructured.SetNestedField(u.Object, false, "allowHostPID")
	_ = unstructured.SetNestedField(u.Object, false, "allowHostIPC")
	_ = unstructured.SetNestedField(u.Object, false, "allowPrivilegedContainer")
	_ = unstructured.SetNestedField(u.Object, true, "allowPrivilegeEscalation")
	_ = unstructured.SetNestedField(u.Object, false, "readOnlyRootFilesystem")
	_ = unstructured.SetNestedStringMap(u.Object, map[string]string{"type": "RunAsAny"}, "runAsUser")
	_ = unstructured.SetNestedStringMap(u.Object, map[string]string{"type": "RunAsAny"}, "seLinuxContext")
	_ = unstructured.SetNestedStringMap(u.Object, map[string]string{"type": "RunAsAny"}, "fsGroup")
	_ = unstructured.SetNestedStringMap(u.Object, map[string]string{"type": "RunAsAny"}, "supplementalGroups")
	_ = unstructured.SetNestedStringSlice(u.Object, []string{
		"runtime/default",
		"unconfined",
		"localhost/kubevirt/kubevirt.json",
	}, "seccompProfiles")
	// users granted via ClusterRoleBinding reconcile from IPRewriteConfig
	_ = unstructured.SetNestedStringSlice(u.Object, []string{}, "users")
	return u
}
