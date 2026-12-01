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

package k8s

import (
	"context"

	ewbiv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type ResourceDiscoveryReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// CreateResourceDiscovery builds the host copy and applies it to the remote cluster.
func (r *ResourceDiscoveryReconciler) CreateResourceDiscovery(ctx context.Context, discovery *ewbiv1alpha1.ResourceDiscovery) error {
	federationData := discovery.Spec.FederationData
	options := federationData.K8sOptions
	remoteName := discovery.Labels[ewbiv1alpha1.ResourceDiscoveryIdLabel]
	hostDiscovery := &ewbiv1alpha1.ResourceDiscovery{
		TypeMeta: discovery.TypeMeta,
		ObjectMeta: metav1.ObjectMeta{
			Name:      remoteName,
			Namespace: options.Namespace,
			Labels: map[string]string{
				ewbiv1alpha1.ResourceDiscoveryIdLabel: remoteName,
			},
		},
		Spec: ewbiv1alpha1.ResourceDiscoverySpec{
			FederationData: &ewbiv1alpha1.FederationData{
				RelationType:       ewbiv1alpha1.ResourceDiscoveryRelationHost,
				TechnologyType:     ewbiv1alpha1.ResourceDiscoveryTechnologyK8s,
				InitialDate:        federationData.InitialDate,
				OrigOPFederationId: federationData.OrigOPFederationId,
				OrigOPCountryCode:  federationData.OrigOPCountryCode,
				K8sOptions:         &ewbiv1alpha1.K8sOptions{Namespace: options.Namespace},
			},
		},
	}
	// ApplyRemoteResource creates the copy if missing or updates its spec if it already exists.
	return ApplyRemoteResource(
		ctx, r.Client, r.Scheme, options, hostDiscovery, &ewbiv1alpha1.ResourceDiscovery{},
		discovery.Name, discovery.Namespace,
		ewbiv1alpha1.GroupVersion.Group, ewbiv1alpha1.GroupVersion.Version,
		"resourcediscoveries", "resourcediscovery-controller", "[ResourceDiscovery][K8s]",
	)
}

// RenewResourceDiscovery requests manual renewal on the host copy.
func (r *ResourceDiscoveryReconciler) RenewResourceDiscovery(ctx context.Context, discovery *ewbiv1alpha1.ResourceDiscovery) error {
	remoteDiscovery := &ewbiv1alpha1.ResourceDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Name: discovery.Labels[ewbiv1alpha1.ResourceDiscoveryIdLabel],
		},
	}
	return AddRemoteAnnotation(
		ctx, r.Client, r.Scheme, discovery.Spec.FederationData.K8sOptions,
		remoteDiscovery, discovery.Name, discovery.Namespace,
		ewbiv1alpha1.ResourceDiscoveryRenewalAnnotation, "required", "[ResourceDiscovery][K8s]",
	)
}

// UpdateResourceDiscoveryStatus reads the host copy and synchronizes its status to the guest.
func (r *ResourceDiscoveryReconciler) UpdateResourceDiscoveryStatus(ctx context.Context, discovery *ewbiv1alpha1.ResourceDiscovery) error {
	hostDiscovery := &ewbiv1alpha1.ResourceDiscovery{}
	if err := GetRemoteResource(
		ctx, r.Client, r.Scheme, discovery.Spec.FederationData.K8sOptions, hostDiscovery,
		discovery.Labels[ewbiv1alpha1.ResourceDiscoveryIdLabel], discovery.Name, discovery.Namespace, "[ResourceDiscovery][K8s]",
	); err != nil {
		return err
	}
	// Copy only the status, leaving the guest's local spec unchanged.
	discovery.Status = hostDiscovery.Status
	return nil
}

// DeleteResourceDiscovery removes the host copy associated with the guest from the remote cluster.
func (r *ResourceDiscoveryReconciler) DeleteResourceDiscovery(ctx context.Context, discovery *ewbiv1alpha1.ResourceDiscovery) error {
	return DeleteRemoteResource(
		ctx, r.Client, r.Scheme, discovery.Spec.FederationData.K8sOptions,
		&ewbiv1alpha1.ResourceDiscovery{}, discovery.Labels[ewbiv1alpha1.ResourceDiscoveryIdLabel],
		discovery.Name, discovery.Namespace, "resourcediscoveries", "[ResourceDiscovery][K8s]",
	)
}
