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

package controller

import (
	"context"
	"errors"
	"fmt"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
)

// getExternalClient selects the transport client indicated by the PartnerDiscovery.
func (r *FederationAgreementReconciler) getExternalClient(isRest bool) ExternalFederationAgreementClient {
	if isRest {
		return r.RestClient
	}
	return r.K8sClient
}

// getPartnerDiscovery finds the discovery that matches the agreement's relation and context identifiers.
func getPartnerDiscovery(ctx context.Context, c client.Client, relation policyv1alpha1.FederationAgreementRelation, latestVersionID, preAgreementContextID, namespace string) (*policyv1alpha1.PartnerDiscovery, error) {
	var discoveries policyv1alpha1.PartnerDiscoveryList
	if err := c.List(ctx, &discoveries, client.InNamespace(namespace)); err != nil {
		return nil, err
	}
	for i := range discoveries.Items {
		discovery := &discoveries.Items[i]
		if discovery.Spec.FederationData != nil &&
			discovery.Spec.FederationData.RelationType == policyv1alpha1.PartnerDiscoveryRelation(relation) &&
			discovery.Status.LatestVersionId == latestVersionID &&
			discovery.Status.PreAgreementContextId == preAgreementContextID {
			return discovery, nil
		}
	}
	return nil, errors.New("no PartnerDiscovery found for the specified relationType, latestVersionId, and preAgreementContextId")
}

// deleteFederationAgreement deletes the remote guest copy when needed and removes the local finalizer.
func (r *FederationAgreementReconciler) deleteFederationAgreement(ctx context.Context, agreement *policyv1alpha1.FederationAgreement, isGuest bool) (ctrl.Result, error) {
	if isGuest {
		parentDiscovery, err := getPartnerDiscovery(ctx, r.Client, agreement.Spec.RelationType, agreement.Spec.LatestVersionId, agreement.Spec.PreAgreementContextId, agreement.Namespace)
		if err != nil {
			ctrl.Log.Error(err, ">>> [FederationAgreement] Should always have a parent PartnerDiscovery.", "name", agreement.Name, "namespace", agreement.Namespace, "relationType", agreement.Spec.RelationType, "latestVersionId", agreement.Spec.LatestVersionId, "preAgreementContextId", agreement.Spec.PreAgreementContextId)
			return ctrl.Result{}, err
		}
		isRest := IsRestTechnology(parentDiscovery.Spec.FederationData.TechnologyType)
		externalClient := r.getExternalClient(isRest)
		if err := externalClient.DeleteFederationAgreement(ctx, agreement, parentDiscovery); err != nil {
			ctrl.Log.Error(err, ">>> [FederationAgreement] Error during the deletion.", "name", agreement.Name, "namespace", agreement.Namespace)
			return ctrl.Result{}, err
		}
	}
	if controllerutil.RemoveFinalizer(agreement, policyv1alpha1.FederationAgreementFinalizer) {
		ctrl.Log.Info(">>> [FederationAgreement] Removed basic finalizer for FederationAgreement, exiting...", "name", agreement.Name, "namespace", agreement.Namespace)
	}
	return ctrl.Result{}, nil
}

// enforceUniquePreAgreementContext rejects agreements that reuse a context ID in the same namespace.
func enforceUniquePreAgreementContext(ctx context.Context, c client.Client, agreement *policyv1alpha1.FederationAgreement) error {
	var agreements policyv1alpha1.FederationAgreementList
	if err := c.List(ctx, &agreements, client.InNamespace(agreement.Namespace)); err != nil {
		return err
	}
	for i := range agreements.Items {
		existing := &agreements.Items[i]
		if existing.Name != agreement.Name &&
			existing.Spec.PreAgreementContextId == agreement.Spec.PreAgreementContextId {
			return fmt.Errorf(
				"FederationAgreement %q in namespace %q already uses preAgreementContextId %q",
				existing.Name, existing.Namespace, agreement.Spec.PreAgreementContextId,
			)
		}
	}
	return nil
}

// initializeHostFederationAgreement sets the host state and resource identifier.
func (r *FederationAgreementReconciler) initializeHostFederationAgreement(
	agreement *policyv1alpha1.FederationAgreement,
	discovery *policyv1alpha1.PartnerDiscovery,
) (ctrl.Result, error) {
	setResourceID(agreement.Labels, policyv1alpha1.FederationAgreementIdLabel, "agreement", discovery.Spec.FederationData.OrigOPFederationId, discovery.Spec.FederationData.OrigOPCountryCode)
	agreement.Status.State = policyv1alpha1.FederationAgreementStateAvailable
	ctrl.Log.Info(">>> [FederationAgreement] Initialized host state to AVAILABLE.", "name", agreement.Name, "namespace", agreement.Namespace)
	return ctrl.Result{}, nil
}

// initializeGuestFederationAgreement sets the guest state and creates the remote resource.
func (r *FederationAgreementReconciler) initializeGuestFederationAgreement(
	ctx context.Context,
	agreement *policyv1alpha1.FederationAgreement,
	discovery *policyv1alpha1.PartnerDiscovery,
	externalClient ExternalFederationAgreementClient,
) (ctrl.Result, error) {
	setResourceID(agreement.Labels, policyv1alpha1.FederationAgreementIdLabel, "agreement", discovery.Spec.FederationData.OrigOPFederationId, discovery.Spec.FederationData.OrigOPCountryCode)
	agreement.Status.State = policyv1alpha1.FederationAgreementStateNotAvailable
	ctrl.Log.Info(">>> [FederationAgreement] Initialized guest state to NOT_AVAILABLE.", "name", agreement.Name, "namespace", agreement.Namespace)
	if err := externalClient.CreateFederationAgreement(ctx, agreement, discovery); err != nil {
		ctrl.Log.Error(err, ">>> [FederationAgreement] Error APPLYING/UPDATING SPEC FederationAgreement.", "name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, err
	}
	ctrl.Log.Info(">>> [FederationAgreement] Successfully applied spec and set initial status.", "name", agreement.Name, "namespace", agreement.Namespace)
	return ctrl.Result{}, nil
}

// reconcileHostFederationAgreement synchronizes host status through REST callbacks when needed.
func (r *FederationAgreementReconciler) reconcileHostFederationAgreement(
	ctx context.Context,
	agreement *policyv1alpha1.FederationAgreement,
	discovery *policyv1alpha1.PartnerDiscovery,
	externalClient ExternalFederationAgreementClient,
	isRest bool,
) (ctrl.Result, error) {
	// Callback for REST; K8s changes arrive through the remote watcher.
	if !isRest {
		ctrl.Log.Info(">>> [FederationAgreement][K8s] Resource updated through the remote watcher.", "name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, nil
	}
	ctrl.Log.Info(">>> [FederationAgreement][REST] Execution CALLBACK OPERATION via OPG EWBI API.", "name", agreement.Name, "namespace", agreement.Namespace)
	if err := externalClient.UpdateFederationAgreementStatus(ctx, agreement, discovery); err != nil {
		ctrl.Log.Error(err, ">>> [FederationAgreement][REST] Error during CALLBACK OPERATION via OPG EWBI API.", "name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// reconcileGuestFederationAgreement synchronizes the guest status using the selected transport.
func (r *FederationAgreementReconciler) reconcileGuestFederationAgreement(
	ctx context.Context,
	agreement *policyv1alpha1.FederationAgreement,
	discovery *policyv1alpha1.PartnerDiscovery,
	externalClient ExternalFederationAgreementClient,
	isRest bool,
) (ctrl.Result, error) {
	// Callback for REST; K8s changes arrive through the remote watcher.
	if isRest {
		ctrl.Log.Info(">>> [FederationAgreement][REST] Received updates via CALLBACK OPERATION with OPG EWBI API.", "name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, nil
	}
	// K8s guests read status from the HOST copy; later changes arrive through the remote watch.
	ctrl.Log.Info(">>> [FederationAgreement][K8s] Syncing status from HOST FederationAgreement.", "name", agreement.Name, "namespace", agreement.Namespace)
	if err := externalClient.UpdateFederationAgreementStatus(ctx, agreement, discovery); err != nil {
		ctrl.Log.Error(err, ">>> [FederationAgreement][K8s] Error syncing status.", "name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}
