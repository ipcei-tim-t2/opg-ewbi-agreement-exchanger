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
	"reflect"

	"github.com/google/uuid"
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

// ExternalResourceDiscoveryClient abstracts the REST and remote-Kubernetes operations for a ResourceDiscovery.
type ExternalResourceDiscoveryClient interface {
	// CreateResourceDiscovery creates or applies the HOST copy for a guest resource.
	CreateResourceDiscovery(context.Context, *policyv1alpha1.ResourceDiscovery) error
	// DeleteResourceDiscovery removes the HOST copy created for a guest resource.
	DeleteResourceDiscovery(context.Context, *policyv1alpha1.ResourceDiscovery) error
	// UpdateResourceDiscoveryStatus synchronizes status from the selected transport.
	UpdateResourceDiscoveryStatus(context.Context, *policyv1alpha1.ResourceDiscovery) error
}

// ResourceDiscoveryReconciler reconciles a ResourceDiscovery object
type ResourceDiscoveryReconciler struct {
	client.Client
	Scheme     *runtime.Scheme
	K8sClient  ExternalResourceDiscoveryClient
	RestClient ExternalResourceDiscoveryClient
}

// getExternalClient selects the transport implementation configured for this reconciler.
func (r *ResourceDiscoveryReconciler) getExternalClient(isRest bool) ExternalResourceDiscoveryClient {
	if isRest {
		return r.RestClient
	}
	return r.K8sClient
}

// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=resourcediscoveries,verbs=*
// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=resourcediscoveries/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=resourcediscoveries/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=create

func (r *ResourceDiscoveryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	log := ctrl.Log
	log.Info(">>> [ResourceDiscovery] Starting RECONCILE FUNCTION", "name", req.Name, "namespace", req.Namespace)
	defer log.Info(">>> [ResourceDiscovery] End RECONCILE FUNCTION", "name", req.Name, "namespace", req.Namespace)

	// Fetch the requested resource
	// If the resource is already removed, no further action is required.
	var discovery policyv1alpha1.ResourceDiscovery
	if err := r.Get(ctx, req.NamespacedName, &discovery); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		log.Error(err, ">>> [ResourceDiscovery] Error getting resource.", "name", req.Name, "namespace", req.Namespace)
		return ctrl.Result{}, err
	}

	// DeepCopy to avoid mutating the original object during reconciliation.
	original := discovery.DeepCopy()

	// Defer the patching of the resource to ensure that any changes made during reconciliation are persisted even if an error occurs.
	defer func() {
		//If the resource is being deleted, skip further processing to avoid unnecessary updates.
		isDeleting := !discovery.GetDeletionTimestamp().IsZero()
		if isDeleting {
			return
		}

		// If an error occurred during reconciliation, set the state to Failed unless it's a transient error or the resource is being deleted.
		if err != nil && !isDeleting {
			if !isTransientError(err) {
				log.Error(err, ">>> [ResourceDiscovery] UNEXPECTED ERROR detected in Reconcile, setting state to Failed before patching", "name", discovery.Name, "namespace", discovery.Namespace)
				discovery.Status.State = policyv1alpha1.ResourceDiscoveryStateFailed
			} else {
				log.Info(">>> [ResourceDiscovery] Transient error detected in Reconcile, will retry without changing state", "name", discovery.Name, "namespace", discovery.Namespace, "error", err.Error())
			}
		}

		// Metadata Patch (Annotations, Labels, Finalizers) if changed
		metaChanged := !reflect.DeepEqual(discovery.Annotations, original.Annotations) ||
			!reflect.DeepEqual(discovery.Labels, original.Labels) ||
			!reflect.DeepEqual(discovery.Finalizers, original.Finalizers)
		if metaChanged {
			currentStatus := discovery.Status.DeepCopy()
			// Using Patch instead of Update to avoid overwriting changes made by other controllers
			if patchErr := r.Patch(ctx, &discovery, client.MergeFrom(original)); patchErr != nil {
				if !apierrors.IsNotFound(patchErr) {
					log.Error(patchErr, ">>> [ResourceDiscovery] UNEXPECTED ERROR during ResourceDiscovery Metadata UPDATE.",
						"name", discovery.Name, "namespace", discovery.Namespace)
				}
				if err == nil {
					err = patchErr
				}
				// If there's an error patching metadata, we return early to avoid patching status with potentially inconsistent data
				return
			}
			// Restore the status after patching metadata to avoid losing any status changes
			discovery.Status = *currentStatus
			// Alignment of the resource version after patching metadata
			original.SetResourceVersion(discovery.GetResourceVersion())
		}

		// Status Update if changed
		if reflect.DeepEqual(discovery.Status, original.Status) {
			log.Info(">>> [ResourceDiscovery] SUCCESSFULLY Reconciled.", "name", discovery.Name, "namespace", discovery.Namespace)
			return
		}
		if patchErr := r.Status().Patch(ctx, &discovery, client.MergeFrom(original)); patchErr != nil {
			if !apierrors.IsNotFound(patchErr) {
				log.Error(patchErr, ">>> [ResourceDiscovery] UNEXPECTED ERROR during ResourceDiscovery Status UPDATE.",
					"name", discovery.Name, "namespace", discovery.Namespace)
			}
			if err == nil {
				err = patchErr
			}
		} else {
			log.Info(">>> [ResourceDiscovery] SUCCESSFULLY Reconciled.", "name", discovery.Name, "namespace", discovery.Namespace)
		}
	}()

	// Ensure that the annotations and labels maps are initialized to avoid nil map assignment errors.
	if discovery.Annotations == nil {
		discovery.Annotations = make(map[string]string)
	}
	if discovery.Labels == nil {
		discovery.Labels = make(map[string]string)
	}

	federationData := discovery.Spec.FederationData
	isGuest := IsGuestResource(federationData.RelationType)
	isRest := IsRestTechnology(federationData.TechnologyType)
	extClient := r.getExternalClient(isRest)

	// Handle deletion
	if !discovery.GetDeletionTimestamp().IsZero() {
		if isGuest {
			if err := extClient.DeleteResourceDiscovery(ctx, &discovery); err != nil {
				log.Error(err, ">>> [ResourceDiscovery] Error during the deletion.", "name", discovery.Name, "namespace", discovery.Namespace)
				return ctrl.Result{}, err
			}
		}
		if controllerutil.RemoveFinalizer(&discovery, policyv1alpha1.ResourceDiscoveryFinalizer) {
			log.Info(">>> [ResourceDiscovery] Removed basic finalizer for ResourceDiscovery, exiting...",
				"name", discovery.Name, "namespace", discovery.Namespace)
		}
		return ctrl.Result{}, nil
	}

	// Handle finalizer
	if controllerutil.AddFinalizer(&discovery, policyv1alpha1.ResourceDiscoveryFinalizer) {
		log.Info(">>> [ResourceDiscovery] Added finalizer to ResourceDiscovery",
			"name", discovery.Name, "namespace", discovery.Namespace)
		return ctrl.Result{}, nil
	}

	// Handle new or existing ResourceDiscovery
	isNewDiscovery := discovery.Status.State == ""
	if !isGuest {
		// Host ResourceDiscovery handling
		if isNewDiscovery {
			discovery.Labels[policyv1alpha1.ResourceDiscoveryIdLabel] = "discovery-" +
				uuid.NewSHA1(uuid.Nil, []byte(federationData.OrigOPFederationId+federationData.OrigOPCountryCode)).String()
			discovery.Status.State = policyv1alpha1.ResourceDiscoveryStateAvailable
			log.Info(">>> [ResourceDiscovery] Initialized host state to AVAILABLE.", "name", discovery.Name, "namespace", discovery.Namespace)
		} else {
			// Callback for REST; K8s changes arrive through the remote watcher.
			if isRest {
				log.Info(">>> [ResourceDiscovery][REST] Execution CALLBACK OPERATION via OPG EWBI API.", "name", discovery.Name, "namespace", discovery.Namespace)
				if err := extClient.UpdateResourceDiscoveryStatus(ctx, &discovery); err != nil {
					log.Error(err, ">>> [ResourceDiscovery][REST] Error during CALLBACK OPERATION via OPG EWBI API.", "name", discovery.Name, "namespace", discovery.Namespace)
					return ctrl.Result{}, err
				}
			} else {
				log.Info(">>> [ResourceDiscovery][K8s] Resource updated through the remote watcher.", "name", discovery.Name, "namespace", discovery.Namespace)
			}
		}
		return ctrl.Result{}, nil
	} else {
		// Guest ResourceDiscovery handling
		if isNewDiscovery {
			discovery.Labels[policyv1alpha1.ResourceDiscoveryIdLabel] = "discovery-" +
				uuid.NewSHA1(uuid.Nil, []byte(federationData.OrigOPFederationId+federationData.OrigOPCountryCode)).String()
			discovery.Status.State = policyv1alpha1.ResourceDiscoveryStateNotAvailable
			log.Info(">>> [ResourceDiscovery] Initialized guest state to NOT_AVAILABLE.", "name", discovery.Name, "namespace", discovery.Namespace)
			if err := extClient.CreateResourceDiscovery(ctx, &discovery); err != nil {
				log.Error(err, ">>> [ResourceDiscovery] Error APPLYING/UPDATING SPEC ResourceDiscovery.", "name", discovery.Name, "namespace", discovery.Namespace)
				return ctrl.Result{}, err
			}
			log.Info(">>> [ResourceDiscovery] Successfully applied spec and set initial status.", "name", discovery.Name, "namespace", discovery.Namespace)
		} else {
			// Callback for REST; K8s changes arrive through the remote watcher.
			if isRest {
				log.Info(">>> [ResourceDiscovery][REST] Received updates via CALLBACK OPERATION with OPG EWBI API.", "name", discovery.Name, "namespace", discovery.Namespace)
			} else {
				// K8s guests read status from the HOST copy; later changes arrive through the remote watch.
				log.Info(">>> [ResourceDiscovery][K8s] Syncing status from HOST ResourceDiscovery.", "name", discovery.Name, "namespace", discovery.Namespace)
				if err := extClient.UpdateResourceDiscoveryStatus(ctx, &discovery); err != nil {
					log.Error(err, ">>> [ResourceDiscovery][K8s] Error syncing status.", "name", discovery.Name, "namespace", discovery.Namespace)
					return ctrl.Result{}, err
				}
			}
		}
	}
	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *ResourceDiscoveryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&policyv1alpha1.ResourceDiscovery{}).
		Named("resourcediscovery").
		WatchesRawSource(source.Channel(
			k8s.ResourceDiscoveryEvents,
			&handler.EnqueueRequestForObject{},
		)).
		Complete(r)
}
