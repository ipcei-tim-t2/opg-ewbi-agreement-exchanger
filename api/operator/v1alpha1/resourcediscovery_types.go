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

type ResourceDiscoveryRelation string
type ResourceDiscoveryTechnology string
type ResourceDiscoveryState string

const (
	// finalizers
	ResourceDiscoveryFinalizer = "katalis.com/resourcediscovery.opg.ewbi.finalizer"

	// annotations
	ResourceDiscoveryWatcherAnnotation = "opg.ewbi.katalis.com/resource-discovery-watchers-stopped"
	ResourceDiscoveryRenewalAnnotation = "opg.ewbi.katalis.com/renew-federation"

	// labels
	ResourceDiscoveryIdLabel = "opg.ewbi.katalis.com/id"

	// relations and technologies
	ResourceDiscoveryRelationHost   ResourceDiscoveryRelation   = "HOST"
	ResourceDiscoveryRelationGuest  ResourceDiscoveryRelation   = "GUEST"
	ResourceDiscoveryTechnologyK8s  ResourceDiscoveryTechnology = "K8S"
	ResourceDiscoveryTechnologyRest ResourceDiscoveryTechnology = "REST"

	// states
	ResourceDiscoveryStateFailed           ResourceDiscoveryState = "FAILED"
	ResourceDiscoveryStateTemporaryFailure ResourceDiscoveryState = "TEMPORARY_FAILURE"
	ResourceDiscoveryStateAvailable        ResourceDiscoveryState = "AVAILABLE"
	ResourceDiscoveryStateLocked           ResourceDiscoveryState = "LOCKED"
	ResourceDiscoveryStateNotAvailable     ResourceDiscoveryState = "NOT_AVAILABLE"
)

// ResourceDiscoverySpec defines the desired state of ResourceDiscovery
type ResourceDiscoverySpec struct {
	// +kubebuilder:validation:Required
	FederationData *FederationData `json:"federationData"`
}

// +kubebuilder:validation:XValidation:rule="self.technologyType == 'REST' ? has(self.restOptions) && !has(self.k8sOptions) : true",message="If technologyType is 'REST', restOptions must be specified and k8sOptions must be omitted"
// +kubebuilder:validation:XValidation:rule="self.technologyType == 'K8S' ? has(self.k8sOptions) && !has(self.restOptions) : true",message="If technologyType is 'K8S', k8sOptions must be specified and restOptions must be omitted"
// +kubebuilder:validation:XValidation:rule="!has(self.technologyType) || size(self.technologyType) == 0 ? !has(self.restOptions) && !has(self.k8sOptions) : true",message="technologyType is required to set restOptions or k8sOptions"
// +kubebuilder:validation:XValidation:rule="(has(self.relationType) && self.relationType == 'GUEST' && has(self.restOptions)) ? has(self.restOptions.tokenUrl) : true",message="tokenUrl is required for GUEST using REST"
// +kubebuilder:validation:XValidation:rule="self.technologyType == 'K8S' ? has(self.k8sOptions) && size(self.k8sOptions.namespace) > 0 : true",message="k8sOptions.namespace is required when technologyType is K8S"
// +kubebuilder:validation:XValidation:rule="self.relationType == 'GUEST' && self.technologyType == 'K8S' ? has(self.k8sOptions.secretName) && size(self.k8sOptions.secretName) > 0 && has(self.k8sOptions.contextName) && size(self.k8sOptions.contextName) > 0 : true",message="k8sOptions.secretName and k8sOptions.contextName are required for GUEST using K8S"
type FederationData struct {
	// Relation type of the operator in the federation.
	// +kubebuilder:validation:Enum=HOST;GUEST
	RelationType ResourceDiscoveryRelation `json:"relationType"`

	// Technology used to communicate with the federation partner.
	// +kubebuilder:validation:Enum=K8S;REST
	TechnologyType ResourceDiscoveryTechnology `json:"technologyType"`

	// InitialDate is the date and time the pre-agreement context was initiated.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Format=date-time
	InitialDate metav1.Time `json:"initialDate"`

	// Globally unique identifier allocated to an operator platform.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9][A-Za-z0-9-]*$`
	OrigOPFederationId string `json:"origOPFederationId,omitempty"`

	// ISO 3166-1 Alpha-2 code for the country of the partner operator.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Pattern=`^[A-Z]{2}$`
	OrigOPCountryCode string `json:"origOPCountryCode,omitempty"`

	// +kubebuilder:validation:Optional
	RestOptions *RestOptions `json:"restOptions,omitempty"`

	// +kubebuilder:validation:Optional
	K8sOptions *K8sOptions `json:"k8sOptions,omitempty"`
}

// RestOptions contains the REST connection details used to reach the federation partner.
type RestOptions struct {
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Pattern=`^https?://[^\s/$.?#].[^\s]*$`
	TokenUrl string `json:"tokenUrl,omitempty"`

	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Pattern=`^https?://[^\s/$.?#].[^\s]*$`
	PartnerStatusLink string `json:"partnerStatusLink"`
}

// K8sOptions contains the Kubernetes connection details used to reach the host cluster.
type K8sOptions struct {
	// +kubebuilder:validation:Required
	Namespace string `json:"namespace,omitempty"`

	// +kubebuilder:validation:Optional
	SecretName string `json:"secretName,omitempty"`

	// +kubebuilder:validation:Optional
	ContextName string `json:"contextName,omitempty"`
}

// ResourceDiscoveryStatus defines the observed state of ResourceDiscovery.
type ResourceDiscoveryStatus struct {
	// LatestVersionId is the host-provided identifier of the latest available version.
	// +kubebuilder:validation:MinLength=1
	LatestVersionId string `json:"latestVersionId,omitempty"`

	// PreAgreementContextId identifies the pre-agreement context provided by the host.
	// +kubebuilder:validation:MinLength=1
	PreAgreementContextId string `json:"preAgreementContextId,omitempty"`

	// PreAgreementContextExpiryDate is the current expiry date of the pre-agreement context.
	// +kubebuilder:validation:Format=date-time
	PreAgreementContextExpiryDate metav1.Time `json:"preAgreementContextExpiryDate,omitempty"`

	// PreAgreementContextRenewalDate is the one-time automatic renewal date.
	// +kubebuilder:validation:Format=date-time
	PreAgreementContextRenewalDate metav1.Time `json:"preAgreementContextRenewalDate,omitempty"`

	// +kubebuilder:validation:Enum=FAILED;TEMPORARY_FAILURE;AVAILABLE;LOCKED;NOT_AVAILABLE
	// State of the resource discovery.
	State ResourceDiscoveryState `json:"state,omitempty"`

	// +kubebuilder:validation:Required
	// +kubebuilder:default={}
	Regions []ProvidedRegion `json:"regions"`

	Rules []ProvidedPolicyRule `json:"rules,omitempty"`
}

// ProvidedRegion describes a region provided by the host.
type ProvidedRegion struct {
	// Name is the display name of the region.
	Name string `json:"name"`

	// Country is the country where the region is located.
	Country string `json:"country"`

	// Features contains region-specific properties.
	// +kubebuilder:validation:Required
	Features ProvidedRegionFeatures `json:"features"`
}

// ProvidedRegionFeatures contains optional, region-specific capabilities.
type ProvidedRegionFeatures struct {
	// HCPEnabled indicates whether HCP is enabled in the region.
	// Example: true.
	HCPEnabled *bool `json:"hcpEnabled,omitempty"`

	// GPUAcceleration indicates whether GPU acceleration is available.
	// Example: true.
	GPUAcceleration *bool `json:"gpuAcceleration,omitempty"`

	// EnergyConsumption is the region's energy consumption value.
	// Example: 75.
	EnergyConsumption *int64 `json:"energyConsumption,omitempty"`

	// SLATier is the service-level agreement tier available in the region.
	// Example: "gold".
	SLATier *string `json:"slaTier,omitempty"`

	// DataCenterTier is the data center tier available in the region.
	// Example: "tier-3".
	DataCenterTier *string `json:"dataCenterTier,omitempty"`

	// RenewableEnergy indicates whether renewable energy is used.
	// Example: true.
	RenewableEnergy *bool `json:"renewableEnergy,omitempty"`

	// NetworkBandwidth is the available network bandwidth value.
	// Example: 1000.
	NetworkBandwidth *int64 `json:"networkBandwidth,omitempty"`

	// StorageCapacity is the available storage capacity value.
	// Example: 500.
	StorageCapacity *int64 `json:"storageCapacity,omitempty"`

	// CarbonIntensity is the carbon intensity value for the region.
	// Example: 42.
	CarbonIntensity *int64 `json:"carbonIntensity,omitempty"`
}

// ProvidedPolicyRule describes a host policy rule for the guest.
type ProvidedPolicyRule struct {
	// +kubebuilder:validation:Required
	// ID is the policy rule identifier.
	ID string `json:"id"`

	// +kubebuilder:validation:Required
	// Name is the policy rule name.
	Name string `json:"name"`

	// +kubebuilder:validation:Required
	// Description explains the policy rule.
	Description string `json:"description"`

	// +kubebuilder:validation:Required
	// Value is the value associated with the policy rule.
	Value string `json:"value"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=discovery
// +kubebuilder:printcolumn:name="VERSION POLICY ID",type=string,JSONPath=".status.latestVersionId"
// +kubebuilder:printcolumn:name="STATUS",type=string,JSONPath=".status.state"

// ResourceDiscovery is the Schema for the resourcediscoveries API
type ResourceDiscovery struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of ResourceDiscovery
	// +required
	Spec ResourceDiscoverySpec `json:"spec"`

	// status defines the observed state of ResourceDiscovery
	// +optional
	Status ResourceDiscoveryStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// ResourceDiscoveryList contains a list of ResourceDiscovery
type ResourceDiscoveryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []ResourceDiscovery `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &ResourceDiscovery{}, &ResourceDiscoveryList{})
		return nil
	})
}
