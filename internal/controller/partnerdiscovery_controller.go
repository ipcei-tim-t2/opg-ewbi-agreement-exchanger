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

// ExternalPartnerDiscoveryClient abstracts the REST and remote-Kubernetes operations for a PartnerDiscovery.
type ExternalPartnerDiscoveryClient interface {
	// CreatePartnerDiscovery creates or applies the HOST copy for a guest resource.
	CreatePartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error
	// RenewPartnerDiscovery sends the guest's manual renewal request to the HOST copy.
	RenewPartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error
	// DeletePartnerDiscovery removes the HOST copy created for a guest resource.
	DeletePartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error
	// UpdatePartnerDiscoveryStatus synchronizes status from the selected transport.
	UpdatePartnerDiscoveryStatus(context.Context, *policyv1alpha1.PartnerDiscovery) error
}

// PartnerDiscoveryReconciler reconciles a PartnerDiscovery object
type PartnerDiscoveryReconciler struct {
	client.Client
	Scheme     *runtime.Scheme
	K8sClient  ExternalPartnerDiscoveryClient
	RestClient ExternalPartnerDiscoveryClient
}

// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=partnerdiscoveries,verbs=*
// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=partnerdiscoveries/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=partnerdiscoveries/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=create

// Reconcile fetches the resource, routes host and guest behavior, and persists metadata and status changes.
func (r *PartnerDiscoveryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	log := ctrl.Log
	log.Info(">>> [PartnerDiscovery] Starting RECONCILE FUNCTION", "name", req.Name, "namespace", req.Namespace)
	defer log.Info(">>> [PartnerDiscovery] End RECONCILE FUNCTION", "name", req.Name, "namespace", req.Namespace)

	// Fetch the requested resource.
	// If the resource is already removed, no further action is required.
	var discovery policyv1alpha1.PartnerDiscovery
	if err := r.Get(ctx, req.NamespacedName, &discovery); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return ctrl.Result{}, nil
		}
		log.Error(err, ">>> [PartnerDiscovery] Error getting resource.", "name", req.Name, "namespace", req.Namespace)
		return ctrl.Result{}, err
	}

	// DeepCopy to avoid mutating the original object during reconciliation.
	original := discovery.DeepCopy()
	// Defer patching so changes are persisted even when reconciliation returns an error.
	defer func() {
		isDeleting := !discovery.GetDeletionTimestamp().IsZero()
		if !isDeleting && err != nil {
			if !isTransientError(err) {
				log.Error(err, ">>> [PartnerDiscovery] UNEXPECTED ERROR detected in Reconcile, setting state to Failed before patching", "name", discovery.Name, "namespace", discovery.Namespace)
				discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateFailed
			} else {
				log.Info(">>> [PartnerDiscovery] Transient error detected in Reconcile, will retry without changing state", "name", discovery.Name, "namespace", discovery.Namespace, "error", err.Error())
			}
		}

		// Metadata Patch (Annotations, Labels, Finalizers) if changed.
		currentStatus := discovery.Status.DeepCopy()
		// Using Patch instead of Update to avoid overwriting changes made by other controllers.
		if patchErr := patchResourceMetadata(ctx, r.Client, &discovery, original); patchErr != nil {
			if !apierrors.IsNotFound(patchErr) {
				log.Error(patchErr, ">>> [PartnerDiscovery] UNEXPECTED ERROR during PartnerDiscovery Metadata UPDATE.", "name", discovery.Name, "namespace", discovery.Namespace)
			}
			if err == nil {
				err = patchErr
			}
			// Return early to avoid patching status with potentially inconsistent metadata.
			return
		}
		// Restore status after patching metadata to avoid losing status changes.
		discovery.Status = *currentStatus
		// Align the original resource version after patching metadata.
		original.SetResourceVersion(discovery.GetResourceVersion())

		if isDeleting {
			return
		}
		// Update status only when it changed.
		if patchErr := patchResourceStatus(ctx, r.Client, &discovery, original, discovery.Status, original.Status); patchErr != nil {
			if !apierrors.IsNotFound(patchErr) {
				log.Error(patchErr, ">>> [PartnerDiscovery] UNEXPECTED ERROR during PartnerDiscovery Status UPDATE.", "name", discovery.Name, "namespace", discovery.Namespace)
			}
			if err == nil {
				err = patchErr
			}
		} else {
			log.Info(">>> [PartnerDiscovery] SUCCESSFULLY Reconciled.", "name", discovery.Name, "namespace", discovery.Namespace)
		}
	}()

	// Ensure annotation and label maps are initialized before assigning values.
	ensureMetadataMaps(&discovery)

	federationData := discovery.Spec.FederationData
	isGuest := IsGuestResource(federationData.RelationType)
	isRest := IsRestTechnology(federationData.TechnologyType)

	// Handle deletion.
	if !discovery.GetDeletionTimestamp().IsZero() {
		return r.deletePartnerDiscovery(ctx, &discovery, isGuest, isRest)
	}

	externalClient := r.getExternalClient(isRest)

	// Add the finalizer before normal reconciliation.
	if controllerutil.AddFinalizer(&discovery, policyv1alpha1.PartnerDiscoveryFinalizer) {
		log.Info(">>> [PartnerDiscovery] Added finalizer to PartnerDiscovery", "name", discovery.Name, "namespace", discovery.Namespace)
		return ctrl.Result{}, nil
	}

	// Initialize the Kubernetes Guest watcher annotation.
	if isGuest && !isRest && discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] == "" {
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "not-stopped"
	}

	// Initialize new PartnerDiscovery resources.
	if discovery.Status.State == "" {
		if isGuest {
			return r.initializeGuestPartnerDiscovery(ctx, &discovery, externalClient)
		}
		return r.initializeHostPartnerDiscovery(ctx, &discovery)
	}

	// Handle existing PartnerDiscovery resources.
	if isGuest {
		return r.reconcileGuestPartnerDiscovery(ctx, &discovery, externalClient, isRest)
	}
	return r.reconcileHostPartnerDiscovery(ctx, &discovery, externalClient, isRest)
}

// SetupWithManager sets up the controller with the Manager.
func (r *PartnerDiscoveryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&policyv1alpha1.PartnerDiscovery{}).
		Named("partnerdiscovery").
		WatchesRawSource(source.Channel(
			k8s.PartnerDiscoveryEvents,
			&handler.EnqueueRequestForObject{},
		)).
		Complete(r)
}
