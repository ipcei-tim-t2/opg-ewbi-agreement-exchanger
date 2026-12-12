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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/source"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	"github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/internal/k8s"
)

// ExternalFederationAgreementClient abstracts the REST and remote-Kubernetes operations for a FederationAgreement.
type ExternalFederationAgreementClient interface {
	// CreateFederationAgreement creates or applies the HOST copy for a guest resource.
	CreateFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error
	// DeleteFederationAgreement removes the HOST copy created for a guest resource.
	DeleteFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error
	// UpdateFederationAgreementStatus synchronizes status from the selected transport.
	UpdateFederationAgreementStatus(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error
}

// FederationAgreementReconciler coordinates local and remote reconciliation of a FederationAgreement.
type FederationAgreementReconciler struct {
	client.Client
	Scheme     *runtime.Scheme
	K8sClient  ExternalFederationAgreementClient
	RestClient ExternalFederationAgreementClient
}

// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=federationagreements,verbs=*
// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=federationagreements/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=federationagreements/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=create
// +kubebuilder:rbac:groups=admissionregistration.k8s.io,resources=validatingadmissionpolicies,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=admissionregistration.k8s.io,resources=validatingadmissionpolicybindings,verbs=get;list;watch;create;update;patch;delete

// Reconcile validates the resource, applies remote transport operations, and updates status and metadata.
func (r *FederationAgreementReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	log := ctrl.Log
	log.Info(">>> [FederationAgreement] Starting RECONCILE FUNCTION", "name", req.Name, "namespace", req.Namespace)
	defer log.Info(">>> [FederationAgreement] End RECONCILE FUNCTION", "name", req.Name, "namespace", req.Namespace)

	// Fetch the requested resource.
	// If the resource is already removed, no further action is required.
	var agreement policyv1alpha1.FederationAgreement
	if err := r.Get(ctx, req.NamespacedName, &agreement); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		log.Error(err, ">>> [FederationAgreement] Error getting resource.", "name", req.Name, "namespace", req.Namespace)
		return ctrl.Result{}, err
	}

	// DeepCopy to avoid mutating the original object during reconciliation.
	original := agreement.DeepCopy()

	// Defer patching so metadata and status changes are persisted even when reconciliation returns an error.
	defer func() {
		// If the resource is being deleted, skip status updates but still persist finalizer changes.
		isDeleting := !agreement.GetDeletionTimestamp().IsZero()
		if !isDeleting && err != nil {
			if !isTransientError(err) {
				log.Error(err, ">>> [FederationAgreement] UNEXPECTED ERROR detected in Reconcile, setting state to Failed before patching", "name", agreement.Name, "namespace", agreement.Namespace)
				agreement.Status.State = policyv1alpha1.FederationAgreementStateFailed
			} else {
				log.Info(">>> [FederationAgreement] Transient error detected in Reconcile, will retry without changing state", "name", agreement.Name, "namespace", agreement.Namespace, "error", err.Error())
			}
		}

		// Metadata Patch (Annotations, Labels, Finalizers) if changed.
		currentStatus := agreement.Status.DeepCopy()
		// Using Patch instead of Update to avoid overwriting changes made by other controllers.
		if patchErr := patchResourceMetadata(ctx, r.Client, &agreement, original); patchErr != nil {
			if !apierrors.IsNotFound(patchErr) {
				log.Error(patchErr, ">>> [FederationAgreement] UNEXPECTED ERROR during FederationAgreement Metadata UPDATE.", "name", agreement.Name, "namespace", agreement.Namespace)
			}
			if err == nil {
				err = patchErr
			}
			return
		}
		// Restore the status after patching metadata to avoid losing any status changes.
		agreement.Status = *currentStatus
		// Align the original resource version after patching metadata.
		original.SetResourceVersion(agreement.GetResourceVersion())

		if isDeleting {
			return
		}
		// Status Update if changed.
		if patchErr := patchResourceStatus(ctx, r.Client, &agreement, original, agreement.Status, original.Status); patchErr != nil {
			if !apierrors.IsNotFound(patchErr) {
				log.Error(patchErr, ">>> [FederationAgreement] UNEXPECTED ERROR during FederationAgreement Status UPDATE.", "name", agreement.Name, "namespace", agreement.Namespace)
			}
			if err == nil {
				err = patchErr
			}
		} else {
			log.Info(">>> [FederationAgreement] SUCCESSFULLY Reconciled.", "name", agreement.Name, "namespace", agreement.Namespace)
		}
	}()

	// Ensure that the annotations and labels maps are initialized to avoid nil map assignment errors.
	ensureMetadataMaps(&agreement)

	isGuest := agreement.Spec.RelationType == policyv1alpha1.FederationAgreementRelationGuest

	// Handle deletion
	if !agreement.GetDeletionTimestamp().IsZero() {
		return r.deleteFederationAgreement(ctx, &agreement, isGuest)
	}

	// Add the finalizer before normal reconciliation.
	if controllerutil.AddFinalizer(&agreement, policyv1alpha1.FederationAgreementFinalizer) {
		log.Info(">>> [FederationAgreement] Added finalizer to FederationAgreement", "name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, nil
	}

	// Check for uniqueness of the resource within the pre-agreement context before initiating further reconciliation.
	if err := enforceUniquePreAgreementContext(ctx, r.Client, &agreement); err != nil {
		log.Error(err, ">>> [FederationAgreement] Another agreement already uses this pre-agreement context.", "name", agreement.Name, "namespace", agreement.Namespace, "preAgreementContextId", agreement.Spec.PreAgreementContextId)
		agreement.Status.State = policyv1alpha1.FederationAgreementStateFailed
		return ctrl.Result{}, err
	}

	discovery, err := getPartnerDiscovery(ctx, r.Client, agreement.Spec.RelationType, agreement.Spec.LatestVersionId, agreement.Spec.PreAgreementContextId, agreement.Namespace)
	if err != nil {
		log.Error(err, ">>> [FederationAgreement] Should always have a parent PartnerDiscovery.", "name", agreement.Name, "namespace", agreement.Namespace, "relationType", agreement.Spec.RelationType, "latestVersionId", agreement.Spec.LatestVersionId, "preAgreementContextId", agreement.Spec.PreAgreementContextId)
		return ctrl.Result{}, err
	}
	isRest := IsRestTechnology(discovery.Spec.FederationData.TechnologyType)
	extClient := r.getExternalClient(isRest)
	// A guest always needs a client; a host only needs one for REST callbacks.
	if extClient == nil && (isGuest || isRest) {
		err := errors.New("FederationAgreement client is not configured for the selected technologyType")
		log.Error(err, ">>> [FederationAgreement] Cannot synchronize without an external client.", "name", agreement.Name, "namespace", agreement.Namespace, "technologyType", discovery.Spec.FederationData.TechnologyType)
		return ctrl.Result{}, err
	}

	// Pause operations until the parent PartnerDiscovery is available.
	if discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateAvailable {
		log.Info(">>> [FederationAgreement] Waiting for PartnerDiscovery to become AVAILABLE.", "name", agreement.Name, "namespace", agreement.Namespace, "partnerDiscovery", discovery.Name, "state", discovery.Status.State)
		return ctrl.Result{}, nil
	}

	// Initialize new FederationAgreement resources.
	if agreement.Status.State == "" {
		if isGuest {
			return r.initializeGuestFederationAgreement(ctx, &agreement, discovery, extClient)
		}
		return r.initializeHostFederationAgreement(&agreement, discovery)
	}

	// Reconcile existing FederationAgreement resources.
	if isGuest {
		return r.reconcileGuestFederationAgreement(ctx, &agreement, discovery, extClient, isRest)
	}
	return r.reconcileHostFederationAgreement(ctx, &agreement, discovery, extClient, isRest)
}

// SetupWithManager sets up the controller with the Manager.
func (r *FederationAgreementReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&policyv1alpha1.FederationAgreement{}).
		Named("federationagreement").
		// Convert remote watch events into reconciliation requests for the resource.
		WatchesRawSource(source.Channel(
			k8s.FederationAgreementRemoteEvents,
			&handler.EnqueueRequestForObject{},
		)).
		Complete(r)
}
