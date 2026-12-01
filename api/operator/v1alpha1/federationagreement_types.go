/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

type FederationAgreementRelation string
type FederationAgreementState string

const (
	// finalizers
	FederationAgreementFinalizer = "katalis.com/federationagreement.opg.ewbi.finalizer"

	// labels
	FederationAgreementIdLabel = "opg.ewbi.katalis.com/id"

	// relations
	FederationAgreementRelationHost  FederationAgreementRelation = "HOST"
	FederationAgreementRelationGuest FederationAgreementRelation = "GUEST"

	// states
	FederationAgreementStateFailed           FederationAgreementState = "FAILED"
	FederationAgreementStateTemporaryFailure FederationAgreementState = "TEMPORARY_FAILURE"
	FederationAgreementStateAvailable        FederationAgreementState = "AVAILABLE"
	FederationAgreementStateLocked           FederationAgreementState = "LOCKED"
	FederationAgreementStateNotAvailable     FederationAgreementState = "NOT_AVAILABLE"
)

// FederationAgreementSpec defines the desired state of FederationAgreement
type FederationAgreementSpec struct {
	// +kubebuilder:validation:Enum=HOST;GUEST
	// Relation type of the operator in the federation.
	RelationType FederationAgreementRelation `json:"relationType"`

	// LatestVersionId identifies the latest available ResourceDiscovery version.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	LatestVersionId string `json:"latestVersionId"`

	// PreAgreementContextId identifies the ResourceDiscovery context this agreement belongs to.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	PreAgreementContextId string `json:"preAgreementContextId"`
}

// FederationAgreementStatus defines the observed state of FederationAgreement.
type FederationAgreementStatus struct {
	// +kubebuilder:validation:Enum=FAILED;TEMPORARY_FAILURE;AVAILABLE;LOCKED;NOT_AVAILABLE
	// State of the federation agreement.
	State FederationAgreementState `json:"state,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=agreement
// +kubebuilder:printcolumn:name="VERSION POLICY ID",type=string,JSONPath=".spec.latestVersionId"
// +kubebuilder:printcolumn:name="STATUS",type=string,JSONPath=".status.state"

// FederationAgreement is the Schema for the federationagreements API
type FederationAgreement struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of FederationAgreement
	// +required
	Spec FederationAgreementSpec `json:"spec"`

	// status defines the observed state of FederationAgreement
	// +optional
	Status FederationAgreementStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// FederationAgreementList contains a list of FederationAgreement
type FederationAgreementList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []FederationAgreement `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &FederationAgreement{}, &FederationAgreementList{})
		return nil
	})
}
