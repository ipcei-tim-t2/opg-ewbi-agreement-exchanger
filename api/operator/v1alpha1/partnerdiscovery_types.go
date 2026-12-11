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

type PartnerDiscoveryRelation string
type PartnerDiscoveryTechnology string
type PartnerDiscoveryState string
type PartnerDiscoveryBypassNegotiation string

const (
	// finalizers
	PartnerDiscoveryFinalizer = "katalis.com/partnerdiscovery.opg.ewbi.finalizer"

	// annotations
	PartnerDiscoveryWatcherAnnotation = "opg.ewbi.katalis.com/resource-discovery-watchers-stopped"
	PartnerDiscoveryRenewalAnnotation = "opg.ewbi.katalis.com/renew-federation"

	// labels
	PartnerDiscoveryIdLabel = "opg.ewbi.katalis.com/id"

	// relations and technologies
	PartnerDiscoveryRelationHost   PartnerDiscoveryRelation   = "HOST"
	PartnerDiscoveryRelationGuest  PartnerDiscoveryRelation   = "GUEST"
	PartnerDiscoveryTechnologyK8s  PartnerDiscoveryTechnology = "K8S"
	PartnerDiscoveryTechnologyRest PartnerDiscoveryTechnology = "REST"

	// states
	PartnerDiscoveryStateFailed           PartnerDiscoveryState = "FAILED"
	PartnerDiscoveryStateTemporaryFailure PartnerDiscoveryState = "TEMPORARY_FAILURE"
	PartnerDiscoveryStatePending          PartnerDiscoveryState = "PENDING"
	PartnerDiscoveryStateAvailable        PartnerDiscoveryState = "AVAILABLE"
	PartnerDiscoveryStateLocked           PartnerDiscoveryState = "LOCKED"
	PartnerDiscoveryStateNotAvailable     PartnerDiscoveryState = "NOT_AVAILABLE"

	// bypass negotiation states
	PartnerDiscoveryBypassNegotiationPending  PartnerDiscoveryBypassNegotiation = "PENDING"
	PartnerDiscoveryBypassNegotiationAccepted PartnerDiscoveryBypassNegotiation = "ACCEPTED"
	PartnerDiscoveryBypassNegotiationDenied   PartnerDiscoveryBypassNegotiation = "DENIED"
)

// PartnerDiscoverySpec defines the desired state of PartnerDiscovery
type PartnerDiscoverySpec struct {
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
	RelationType PartnerDiscoveryRelation `json:"relationType"`

	// Technology used to communicate with the federation partner.
	// +kubebuilder:validation:Enum=K8S;REST
	TechnologyType PartnerDiscoveryTechnology `json:"technologyType"`

	// InitialDate is the date and time the pre-agreement context was initiated.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Format=date-time
	InitialDate metav1.Time `json:"initialDate"`

	// PolicyId optionally selects the policy-specific agreement context flow.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9]*$`
	PolicyId string `json:"policyId,omitempty"`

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

// PartnerDiscoveryStatus defines the observed state of PartnerDiscovery.
// +kubebuilder:validation:XValidation:rule="!has(self.rules) || (!has(self.rules.Offer) && !has(self.rules.Agreement))",message="PartnerDiscovery status rules must all be Set rules"
type PartnerDiscoveryStatus struct {
	// PreAgreementContextId identifies the pre-agreement context provided by the host.
	// +kubebuilder:validation:MinLength=1
	PreAgreementContextId string `json:"preAgreementContextId,omitempty"`

	// AgreementContextId identifies the agreement context derived from the pre-agreement context.
	// +kubebuilder:validation:MinLength=1
	AgreementContextId string `json:"agreementContextId,omitempty"`

	// ContextExpiryDate is the current expiry date of the context.
	// +kubebuilder:validation:Format=date-time
	ContextExpiryDate metav1.Time `json:"contextExpiryDate,omitzero"`

	// ContextRenewalDate is the one-time automatic renewal date.
	// +kubebuilder:validation:Format=date-time
	ContextRenewalDate metav1.Time `json:"contextRenewalDate,omitzero"`

	// State of the resource discovery.
	// +kubebuilder:validation:Enum=FAILED;TEMPORARY_FAILURE;PENDING;AVAILABLE;LOCKED;NOT_AVAILABLE
	State PartnerDiscoveryState `json:"state,omitempty"`

	// LatestVersionId is the host-provided identifier of the latest available version.
	// +kubebuilder:validation:MinLength=1
	LatestVersionId string `json:"latestVersionId,omitempty"`

	// BypassNegotiation records the result of bypassing negotiation.
	// +kubebuilder:validation:Enum=PENDING;ACCEPTED;DENIED
	// +kubebuilder:validation:Required
	BypassNegotiation PartnerDiscoveryBypassNegotiation `json:"bypassNegotiation"`

	Regions []Region `json:"regions,omitempty"`

	Rules PolicyKinds `json:"rules,omitzero"`
}

// Region describes a region.
type Region struct {
	// Name is the display name of the region.
	Name string `json:"name"`

	// Country is the country where the region is located.
	// +kubebuilder:validation:Required
	Country string `json:"country"`

	// RegionId is the unique identifier of the region.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9]+$`
	RegionId string `json:"regionId"`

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

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=discovery
// +kubebuilder:printcolumn:name="VERSION POLICY ID",type=string,JSONPath=".status.latestVersionId"
// +kubebuilder:printcolumn:name="STATUS",type=string,JSONPath=".status.state"

// PartnerDiscovery is the Schema for the partnerdiscoveries API
type PartnerDiscovery struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of PartnerDiscovery
	// +required
	Spec PartnerDiscoverySpec `json:"spec"`

	// status defines the observed state of PartnerDiscovery
	// +optional
	Status PartnerDiscoveryStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// PartnerDiscoveryList contains a list of PartnerDiscovery
type PartnerDiscoveryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []PartnerDiscovery `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &PartnerDiscovery{}, &PartnerDiscoveryList{})
		return nil
	})
}
