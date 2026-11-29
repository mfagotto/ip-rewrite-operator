/*
Copyright 2026 The ip-rewrite-operator Authors.
Licensed under the Apache License, Version 2.0.
*/

package v1alpha1

import "testing"

func TestNamespaceAllowed(t *testing.T) {
	cases := []struct {
		name string
		spec IPRewriteConfigSpec
		ns   string
		want bool
	}{
		{
			name: "default AllowList membership hit",
			spec: IPRewriteConfigSpec{TargetNamespaces: []string{"a", "b"}},
			ns:   "b",
			want: true,
		},
		{
			name: "default AllowList miss",
			spec: IPRewriteConfigSpec{TargetNamespaces: []string{"a"}},
			ns:   "other",
			want: false,
		},
		{
			name: "explicit AllowList empty denies",
			spec: IPRewriteConfigSpec{
				TargetNamespaceMode: TargetNamespaceModeAllowList,
				TargetNamespaces:    nil,
			},
			ns:   "any",
			want: false,
		},
		{
			name: "All ignores list and allows any ns",
			spec: IPRewriteConfigSpec{
				TargetNamespaceMode: TargetNamespaceModeAll,
				TargetNamespaces:    []string{"only-this"},
			},
			ns:   "foreign",
			want: true,
		},
		{
			name: "All still rejects empty ns",
			spec: IPRewriteConfigSpec{TargetNamespaceMode: TargetNamespaceModeAll},
			ns:   "",
			want: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.spec.NamespaceAllowed(c.ns); got != c.want {
				t.Fatalf("NamespaceAllowed(%q)=%v want %v", c.ns, got, c.want)
			}
		})
	}
}
