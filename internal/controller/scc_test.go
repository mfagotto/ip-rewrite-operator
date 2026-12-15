/*
Copyright 2026 The ip-rewrite-operator Authors.
Licensed under the Apache License, Version 2.0.
*/

package controller

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestDesiredSCC(t *testing.T) {
	scc := desiredSCC()
	if scc.GetName() != sccName {
		t.Fatalf("name=%q", scc.GetName())
	}
	if scc.GetKind() != "SecurityContextConstraints" {
		t.Fatalf("kind=%q", scc.GetKind())
	}
	caps, _, _ := unstructured.NestedStringSlice(scc.Object, "allowedCapabilities")
	if len(caps) != 2 || caps[0] != "NET_BIND_SERVICE" {
		t.Fatalf("allowedCapabilities=%v", caps)
	}
	users, _, _ := unstructured.NestedStringSlice(scc.Object, "users")
	if users == nil || len(users) != 0 {
		t.Fatalf("users must be empty slice, got %#v", users)
	}
	vols, _, _ := unstructured.NestedStringSlice(scc.Object, "volumes")
	if len(vols) != 1 || vols[0] != "*" {
		t.Fatalf("volumes=%v", vols)
	}
	runAs, _, _ := unstructured.NestedStringMap(scc.Object, "runAsUser")
	if runAs["type"] != "RunAsAny" {
		t.Fatalf("runAsUser=%v", runAs)
	}
}
