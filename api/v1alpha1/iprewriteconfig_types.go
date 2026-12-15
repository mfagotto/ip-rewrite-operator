/*
Copyright 2026 The ip-rewrite-operator Authors.
Licensed under the Apache License, Version 2.0.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Target namespace selection modes for IPRewriteConfigSpec.TargetNamespaceMode.
const (
	// TargetNamespaceModeAllowList limits rewrite to TargetNamespaces (default).
	// An empty TargetNamespaces list means no namespaces (deny all).
	TargetNamespaceModeAllowList = "AllowList"
	// TargetNamespaceModeAll allows rewrite in any namespace when the VM opts in
	// (enabled label). TargetNamespaces is ignored for gating. SCC auto-binding
	// still uses TargetNamespaces only — see ManageSCC docs.
	TargetNamespaceModeAll = "All"
)

// IPRewriteConfigSpec defines the desired state of IPRewriteConfig.
type IPRewriteConfigSpec struct {
	// TargetNamespaceMode selects how TargetNamespaces is interpreted.
	// AllowList (default): only listed namespaces. All: any namespace (VM must
	// still set enabled=true). Empty TargetNamespaces with AllowList denies all.
	// +kubebuilder:default=AllowList
	// +kubebuilder:validation:Enum=AllowList;All
	// +optional
	TargetNamespaceMode string `json:"targetNamespaceMode,omitempty"`

	// TargetNamespaces is the allow-list when TargetNamespaceMode is AllowList.
	// Ignored for inject/applied gating when mode is All. When ManageSCC is true
	// and mode is AllowList, SCC use is granted to virt-launcher ServiceAccounts
	// in these namespaces. When mode is All, the operator does not auto-expand
	// SCC bindings to every namespace (use AllowList for SCC subjects, or manage
	// SCC bindings out of band).
	// +optional
	TargetNamespaces []string `json:"targetNamespaces,omitempty"`

	// VirtLauncherServiceAccountNames are ServiceAccount names used by
	// virt-launcher pods (default: ["default"]).
	// +optional
	VirtLauncherServiceAccountNames []string `json:"virtLauncherServiceAccountNames,omitempty"`

	// InitContainerImage is the image injected into virt-launcher pods.
	// +optional
	InitContainerImage string `json:"initContainerImage,omitempty"`

	// InitContainerPullPolicy is the imagePullPolicy for the init container.
	// +kubebuilder:default=IfNotPresent
	// +optional
	InitContainerPullPolicy string `json:"initContainerPullPolicy,omitempty"`

	// RequestKVMDevice requests devices.kubevirt.io/kvm for the init container.
	// +kubebuilder:default=true
	// +optional
	RequestKVMDevice *bool `json:"requestKVMDevice,omitempty"`

	// ManageSCC controls whether the operator creates/updates the
	// SecurityContextConstraints object and ClusterRole/Binding granting
	// virt-launcher ServiceAccounts use of that SCC in targetNamespaces.
	// +kubebuilder:default=true
	// +optional
	ManageSCC *bool `json:"manageSCC,omitempty"`

	// WebhookFailurePolicy is informational; the MWC is installed as Ignore (fail-open).
	// +kubebuilder:default=Ignore
	// +kubebuilder:validation:Enum=Ignore;Fail
	// +optional
	WebhookFailurePolicy string `json:"webhookFailurePolicy,omitempty"`
}

// IPRewriteConfigStatus defines the observed state of IPRewriteConfig.
type IPRewriteConfigStatus struct {
	// Conditions represent the latest available observations.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,shortName=irc
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// IPRewriteConfig is the Schema for the iprewriteconfigs API (cluster singleton).
type IPRewriteConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   IPRewriteConfigSpec   `json:"spec,omitempty"`
	Status IPRewriteConfigStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// IPRewriteConfigList contains a list of IPRewriteConfig.
type IPRewriteConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []IPRewriteConfig `json:"items"`
}

func init() {
	SchemeBuilder.Register(&IPRewriteConfig{}, &IPRewriteConfigList{})
}

// NamespaceAllowed reports whether rewrite may run in ns for this config.
// Unknown modes are treated as AllowList for safety.
func (s IPRewriteConfigSpec) NamespaceAllowed(ns string) bool {
	if ns == "" {
		return false
	}
	mode := s.TargetNamespaceMode
	if mode == "" {
		mode = TargetNamespaceModeAllowList
	}
	switch mode {
	case TargetNamespaceModeAll:
		return true
	case TargetNamespaceModeAllowList:
		for _, t := range s.TargetNamespaces {
			if t == ns {
				return true
			}
		}
		return false
	default:
		for _, t := range s.TargetNamespaces {
			if t == ns {
				return true
			}
		}
		return false
	}
}
