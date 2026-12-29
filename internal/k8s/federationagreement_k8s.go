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
	"fmt"

	ewbiv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type FederationAgreementReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// CreateFederationAgreement builds the host copy and applies it to the remote cluster.
func (r *FederationAgreementReconciler) CreateFederationAgreement(ctx context.Context, agreement *ewbiv1alpha1.FederationAgreement, discovery *ewbiv1alpha1.PartnerDiscovery) error {
	options := discovery.Spec.FederationData.K8sOptions
	if agreement.Spec.PreAgreementContextId != discovery.Status.PreAgreementContextId {
		err := fmt.Errorf("FederationAgreement preAgreementContextId does not match PartnerDiscovery")
		ctrl.Log.Error(err, "Cannot create host FederationAgreement",
			"name", agreement.Name, "namespace", agreement.Namespace)
		return err
	}
	hostAgreement := &ewbiv1alpha1.FederationAgreement{
		TypeMeta: agreement.TypeMeta,
		ObjectMeta: metav1.ObjectMeta{
			Name:      agreement.Name,
			Namespace: options.Namespace,
		},
		Spec: ewbiv1alpha1.FederationAgreementSpec{
			RelationType:          ewbiv1alpha1.FederationAgreementRelationHost,
			LatestVersionId:       agreement.Spec.LatestVersionId,
			PreAgreementContextId: discovery.Status.PreAgreementContextId,
			Negotiation:           *agreement.Spec.Negotiation.DeepCopy(),
		},
	}
	// ApplyRemoteResource creates the copy if missing or updates its spec if it already exists.
	return ApplyRemoteResource(
		ctx, r.Client, r.Scheme, options, hostAgreement, &ewbiv1alpha1.FederationAgreement{},
		agreement.Name, agreement.Namespace,
		ewbiv1alpha1.GroupVersion.Group, ewbiv1alpha1.GroupVersion.Version,
		"federationagreements", "federationagreement-controller", "[FederationAgreement][K8s]",
	)
}

// UpdateFederationAgreementStatus reads the host copy and synchronizes its status to the guest.
func (r *FederationAgreementReconciler) UpdateFederationAgreementStatus(ctx context.Context, agreement *ewbiv1alpha1.FederationAgreement, discovery *ewbiv1alpha1.PartnerDiscovery) error {
	options := discovery.Spec.FederationData.K8sOptions
	hostAgreement := &ewbiv1alpha1.FederationAgreement{}
	// A read error stops synchronization and is retried by the controller.
	if err := GetRemoteResource(
		ctx, r.Client, r.Scheme, options, hostAgreement,
		agreement.Name, agreement.Name, agreement.Namespace, "[FederationAgreement][K8s]",
	); err != nil {
		return err
	}
	// Copy only the status, leaving the guest's local spec unchanged.
	agreement.Status = hostAgreement.Status
	return nil
}

// DeleteFederationAgreement removes the host copy associated with the guest from the remote cluster.
func (r *FederationAgreementReconciler) DeleteFederationAgreement(ctx context.Context, agreement *ewbiv1alpha1.FederationAgreement, discovery *ewbiv1alpha1.PartnerDiscovery) error {
	options := discovery.Spec.FederationData.K8sOptions
	return DeleteRemoteResource(
		ctx, r.Client, r.Scheme, options,
		&ewbiv1alpha1.FederationAgreement{}, agreement.Name,
		agreement.Name, agreement.Namespace, "federationagreements", "[FederationAgreement][K8s]",
	)
}
