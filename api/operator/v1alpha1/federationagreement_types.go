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
type FederationAgreementTechnology string
type FederationAgreementState string

const (
	// finalizers
	FederationAgreementFinalizer = "katalis.com/federationagreement.opg.ewbi.finalizer"

	// labels
	FederationAgreementIdLabel = "opg.ewbi.katalis.com/id"

	// relations and technologies
	FederationAgreementRelationHost   FederationAgreementRelation   = "HOST"
	FederationAgreementRelationGuest  FederationAgreementRelation   = "GUEST"
	FederationAgreementTechnologyK8s  FederationAgreementTechnology = "K8S"
	FederationAgreementTechnologyRest FederationAgreementTechnology = "REST"

	// states
	FederationAgreementStateFailed           FederationAgreementState = "FAILED"
	FederationAgreementStateTemporaryFailure FederationAgreementState = "TEMPORARY_FAILURE"
	FederationAgreementStateAvailable        FederationAgreementState = "AVAILABLE"
	FederationAgreementStateLocked           FederationAgreementState = "LOCKED"
	FederationAgreementStateNotAvailable     FederationAgreementState = "NOT_AVAILABLE"
)

// +kubebuilder:validation:XValidation:rule="self.technologyType == 'REST' ? has(self.restOptions) && !has(self.k8sOptions) : true",message="If technologyType is 'REST', restOptions must be specified and k8sOptions must be omitted"
// +kubebuilder:validation:XValidation:rule="self.technologyType == 'K8S' ? has(self.k8sOptions) && !has(self.restOptions) : true",message="If technologyType is 'K8S', k8sOptions must be specified and restOptions must be omitted"
// +kubebuilder:validation:XValidation:rule="!has(self.technologyType) || size(self.technologyType) == 0 ? !has(self.restOptions) && !has(self.k8sOptions) : true",message="technologyType is required to set restOptions or k8sOptions"
// +kubebuilder:validation:XValidation:rule="(has(self.relationType) && self.relationType == 'GUEST' && has(self.restOptions)) ? has(self.restOptions.tokenUrl) : true",message="tokenUrl is required for GUEST using REST"
// +kubebuilder:validation:XValidation:rule="self.technologyType == 'K8S' ? has(self.k8sOptions) && size(self.k8sOptions.namespace) > 0 : true",message="k8sOptions.namespace is required when technologyType is K8S"
// +kubebuilder:validation:XValidation:rule="self.relationType == 'GUEST' && self.technologyType == 'K8S' ? has(self.k8sOptions.secretName) && size(self.k8sOptions.secretName) > 0 && has(self.k8sOptions.contextName) && size(self.k8sOptions.contextName) > 0 : true",message="k8sOptions.secretName and k8sOptions.contextName are required for GUEST using K8S"
// FederationAgreementSpec defines the desired state of FederationAgreement
type FederationAgreementSpec struct {
	// +kubebuilder:validation:Enum=HOST;GUEST
	// Relation type of the operator in the federation.
	RelationType FederationAgreementRelation `json:"relationType"`

	// +kubebuilder:validation:Enum=K8S;REST
	// Technology used to communicate with the federation partner.
	TechnologyType FederationAgreementTechnology `json:"technologyType"`

	// LatestVersionId identifies the latest available ResourceDiscovery version.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	LatestVersionId string `json:"latestVersionId"`

	// +kubebuilder:validation:Optional
	RestOptions *RestOptions `json:"restOptions,omitempty"`

	// +kubebuilder:validation:Optional
	K8sOptions *K8sOptions `json:"k8sOptions,omitempty"`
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
