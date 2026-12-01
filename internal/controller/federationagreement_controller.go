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

// ExternalFederationAgreementClient abstracts the REST and remote-Kubernetes operations for a FederationAgreement.
type ExternalFederationAgreementClient interface {
	// CreateFederationAgreement creates or applies the HOST copy for a guest resource.
	CreateFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.ResourceDiscovery) error
	// DeleteFederationAgreement removes the HOST copy created for a guest resource.
	DeleteFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.ResourceDiscovery) error
	// UpdateFederationAgreementStatus synchronizes status from the selected transport.
	UpdateFederationAgreementStatus(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.ResourceDiscovery) error
}

// FederationAgreementReconciler coordinates local and remote reconciliation of a FederationAgreement.
type FederationAgreementReconciler struct {
	client.Client
	Scheme     *runtime.Scheme
	K8sClient  ExternalFederationAgreementClient
	RestClient ExternalFederationAgreementClient
}

// getExternalClient selects the transport client indicated by the ResourceDiscovery.
func (r *FederationAgreementReconciler) getExternalClient(isRest bool) ExternalFederationAgreementClient {
	if isRest {
		return r.RestClient
	}
	return r.K8sClient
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

	// Fetch the requested resource; an already-removed resource requires no further action.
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
				log.Error(err, ">>> [FederationAgreement] UNEXPECTED ERROR detected in Reconcile, setting state to Failed before patching",
					"name", agreement.Name, "namespace", agreement.Namespace)
				agreement.Status.State = policyv1alpha1.FederationAgreementStateFailed
			} else {
				log.Info(">>> [FederationAgreement] Transient error detected in Reconcile, will retry without changing state",
					"name", agreement.Name, "namespace", agreement.Namespace, "error", err.Error())
			}
		}

		// Metadata Patch (Annotations, Labels, Finalizers) if changed
		metaChanged := !reflect.DeepEqual(agreement.Annotations, original.Annotations) ||
			!reflect.DeepEqual(agreement.Labels, original.Labels) ||
			!reflect.DeepEqual(agreement.Finalizers, original.Finalizers)
		if metaChanged {
			currentStatus := agreement.Status.DeepCopy()
			// Using Patch instead of Update to avoid overwriting changes made by other controllers
			if patchErr := r.Patch(ctx, &agreement, client.MergeFrom(original)); patchErr != nil {
				if !apierrors.IsNotFound(patchErr) {
					log.Error(patchErr, ">>> [FederationAgreement] UNEXPECTED ERROR during FederationAgreement Metadata UPDATE.",
						"name", agreement.Name, "namespace", agreement.Namespace)
				}
				if err == nil {
					err = patchErr
				}
				return
			}
			// Restore the status after patching metadata to avoid losing any status changes
			agreement.Status = *currentStatus
			// Alignment of the resource version after patching metadata
			original.SetResourceVersion(agreement.GetResourceVersion())
		}

		if isDeleting {
			return
		}
		// Status Update if changed
		if reflect.DeepEqual(agreement.Status, original.Status) {
			log.Info(">>> [FederationAgreement] SUCCESSFULLY Reconciled.", "name", agreement.Name, "namespace", agreement.Namespace)
			return
		}
		if patchErr := r.Status().Patch(ctx, &agreement, client.MergeFrom(original)); patchErr != nil {
			if !apierrors.IsNotFound(patchErr) {
				log.Error(patchErr, ">>> [FederationAgreement] UNEXPECTED ERROR during FederationAgreement Status UPDATE.",
					"name", agreement.Name, "namespace", agreement.Namespace)
			}
			if err == nil {
				err = patchErr
			}
		} else {
			log.Info(">>> [FederationAgreement] SUCCESSFULLY Reconciled.", "name", agreement.Name, "namespace", agreement.Namespace)
		}
	}()

	// Ensure that the annotations and labels maps are initialized to avoid nil map assignment errors.
	if agreement.Annotations == nil {
		agreement.Annotations = make(map[string]string)
	}
	if agreement.Labels == nil {
		agreement.Labels = make(map[string]string)
	}

	// Determine the role and find the ResourceDiscovery that owns the context.
	isGuest := IsGuestResource(policyv1alpha1.ResourceDiscoveryRelation(agreement.Spec.RelationType))

	// Handle deletion
	if !agreement.GetDeletionTimestamp().IsZero() {
		if isGuest {
			discovery, err := getResourceDiscovery(ctx, r.Client,
				policyv1alpha1.ResourceDiscoveryRelation(agreement.Spec.RelationType),
				agreement.Spec.LatestVersionId, agreement.Spec.PreAgreementContextId, agreement.Namespace)
			if err != nil {
				log.Error(err, ">>> [FederationAgreement] Should always have a parent ResourceDiscovery.",
					"name", agreement.Name, "namespace", agreement.Namespace,
					"relationType", agreement.Spec.RelationType,
					"latestVersionId", agreement.Spec.LatestVersionId,
					"preAgreementContextId", agreement.Spec.PreAgreementContextId)
				return ctrl.Result{}, err
			}
			isRest := IsRestTechnology(discovery.Spec.FederationData.TechnologyType)
			extClient := r.getExternalClient(isRest)
			if extClient == nil {
				err := errors.New("FederationAgreement client is not configured")
				log.Error(err, ">>> [FederationAgreement] Cannot delete without an external client.",
					"name", agreement.Name, "namespace", agreement.Namespace)
				return ctrl.Result{}, err
			}
			if err := extClient.DeleteFederationAgreement(ctx, &agreement, discovery); err != nil {
				log.Error(err, ">>> [FederationAgreement] Error during the deletion.",
					"name", agreement.Name, "namespace", agreement.Namespace)
				return ctrl.Result{}, err
			}
		}
		if controllerutil.RemoveFinalizer(&agreement, policyv1alpha1.FederationAgreementFinalizer) {
			log.Info(">>> [FederationAgreement] Removed basic finalizer for FederationAgreement, exiting...",
				"name", agreement.Name, "namespace", agreement.Namespace)
		}
		return ctrl.Result{}, nil
	}

	// Handle finalizer
	if controllerutil.AddFinalizer(&agreement, policyv1alpha1.FederationAgreementFinalizer) {
		log.Info(">>> [FederationAgreement] Added finalizer to FederationAgreement",
			"name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, nil
	}

	if err := ensureUniquePreAgreementContext(ctx, r.Client, &agreement); err != nil {
		log.Error(err, ">>> [FederationAgreement] Another agreement already uses this pre-agreement context.",
			"name", agreement.Name, "namespace", agreement.Namespace,
			"preAgreementContextId", agreement.Spec.PreAgreementContextId)
		agreement.Status.State = policyv1alpha1.FederationAgreementStateFailed
		return ctrl.Result{}, err
	}

	discovery, err := getResourceDiscovery(ctx, r.Client,
		policyv1alpha1.ResourceDiscoveryRelation(agreement.Spec.RelationType),
		agreement.Spec.LatestVersionId, agreement.Spec.PreAgreementContextId, agreement.Namespace)
	if err != nil {
		log.Error(err, ">>> [FederationAgreement] Should always have a parent ResourceDiscovery.",
			"name", agreement.Name, "namespace", agreement.Namespace,
			"relationType", agreement.Spec.RelationType,
			"latestVersionId", agreement.Spec.LatestVersionId,
			"preAgreementContextId", agreement.Spec.PreAgreementContextId)
		return ctrl.Result{}, err
	}
	isRest := IsRestTechnology(discovery.Spec.FederationData.TechnologyType)
	extClient := r.getExternalClient(isRest)
	// Pause operations until the parent ResourceDiscovery is available.
	if !checkResourceDiscoveryState(discovery, agreement.Name, agreement.Namespace) {
		return ctrl.Result{}, nil
	}

	isNewAgreement := agreement.Status.State == ""
	if !isGuest {
		// Host FederationAgreement handling
		if isNewAgreement {
			agreement.Labels[policyv1alpha1.FederationAgreementIdLabel] = "agreement-" +
				uuid.NewSHA1(uuid.Nil, []byte(discovery.Spec.FederationData.OrigOPFederationId+discovery.Spec.FederationData.OrigOPCountryCode)).String()
			agreement.Status.State = policyv1alpha1.FederationAgreementStateAvailable
			log.Info(">>> [FederationAgreement] Initialized host state to AVAILABLE.",
				"name", agreement.Name, "namespace", agreement.Namespace)
		} else {
			// Callback for REST; K8s changes arrive through the remote watcher.
			if isRest {
				if extClient == nil {
					err := errors.New("FederationAgreement REST client is not configured")
					log.Error(err, ">>> [FederationAgreement] Cannot update status without a REST client.",
						"name", agreement.Name, "namespace", agreement.Namespace)
					return ctrl.Result{}, err
				}
				log.Info(">>> [FederationAgreement][REST] Execution CALLBACK OPERATION via OPG EWBI API.",
					"name", agreement.Name, "namespace", agreement.Namespace)
				if err := extClient.UpdateFederationAgreementStatus(ctx, &agreement, discovery); err != nil {
					log.Error(err, ">>> [FederationAgreement][REST] Error during CALLBACK OPERATION via OPG EWBI API.",
						"name", agreement.Name, "namespace", agreement.Namespace)
					return ctrl.Result{}, err
				}
			} else {
				log.Info(">>> [FederationAgreement][K8s] Resource updated through the remote watcher.",
					"name", agreement.Name, "namespace", agreement.Namespace)
			}
		}
		return ctrl.Result{}, nil
	} else {
		// Guest FederationAgreement handling
		if isNewAgreement {
			agreement.Labels[policyv1alpha1.FederationAgreementIdLabel] = "agreement-" +
				uuid.NewSHA1(uuid.Nil, []byte(discovery.Spec.FederationData.OrigOPFederationId+discovery.Spec.FederationData.OrigOPCountryCode)).String()
			agreement.Status.State = policyv1alpha1.FederationAgreementStateNotAvailable
			log.Info(">>> [FederationAgreement] Initialized guest state to NOT_AVAILABLE.",
				"name", agreement.Name, "namespace", agreement.Namespace)
		}
		// The guest resource cannot be synchronized without a client for the selected transport.
		if extClient == nil {
			err := errors.New("FederationAgreement client is not configured for the selected technologyType")
			log.Error(err, ">>> [FederationAgreement] Cannot synchronize without an external client.",
				"name", agreement.Name, "namespace", agreement.Namespace,
				"technologyType", discovery.Spec.FederationData.TechnologyType)
			return ctrl.Result{}, err
		}
		if isNewAgreement {
			if err := extClient.CreateFederationAgreement(ctx, &agreement, discovery); err != nil {
				log.Error(err, ">>> [FederationAgreement] Error APPLYING/UPDATING SPEC FederationAgreement.",
					"name", agreement.Name, "namespace", agreement.Namespace)
				return ctrl.Result{}, err
			}
			log.Info(">>> [FederationAgreement] Successfully applied spec and set initial status.",
				"name", agreement.Name, "namespace", agreement.Namespace)
		} else {
			// Callback for REST; K8s changes arrive through the remote watcher.
			if isRest {
				log.Info(">>> [FederationAgreement][REST] Received updates via CALLBACK OPERATION with OPG EWBI API.",
					"name", agreement.Name, "namespace", agreement.Namespace)
			} else {
				// K8s guests read status from the HOST copy; later changes arrive through the remote watch.
				log.Info(">>> [FederationAgreement][K8s] Syncing status from HOST FederationAgreement.",
					"name", agreement.Name, "namespace", agreement.Namespace)
				if err := extClient.UpdateFederationAgreementStatus(ctx, &agreement, discovery); err != nil {
					log.Error(err, ">>> [FederationAgreement][K8s] Error syncing status.",
						"name", agreement.Name, "namespace", agreement.Namespace)
					return ctrl.Result{}, err
				}
			}
		}
	}

	return ctrl.Result{}, nil
}

func ensureUniquePreAgreementContext(ctx context.Context, c client.Client, agreement *policyv1alpha1.FederationAgreement) error {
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

func getResourceDiscovery(ctx context.Context, c client.Client, relation policyv1alpha1.ResourceDiscoveryRelation, latestVersionID, preAgreementContextID, namespace string) (*policyv1alpha1.ResourceDiscovery, error) {
	var discoveries policyv1alpha1.ResourceDiscoveryList
	if err := c.List(ctx, &discoveries, client.InNamespace(namespace)); err != nil {
		return nil, err
	}
	for i := range discoveries.Items {
		discovery := &discoveries.Items[i]
		if discovery.Spec.FederationData != nil &&
			discovery.Spec.FederationData.RelationType == relation &&
			discovery.Status.LatestVersionId == latestVersionID &&
			discovery.Status.PreAgreementContextId == preAgreementContextID {
			return discovery, nil
		}
	}
	return nil, errors.New("no ResourceDiscovery found for the specified relationType, latestVersionId, and preAgreementContextId")
}

func checkResourceDiscoveryState(discovery *policyv1alpha1.ResourceDiscovery, name, namespace string) bool {
	if discovery.Status.State != policyv1alpha1.ResourceDiscoveryStateAvailable {
		ctrl.Log.Info(">>> [FederationAgreement] Waiting for ResourceDiscovery to become AVAILABLE.",
			"name", name, "namespace", namespace, "resourceDiscovery", discovery.Name, "state", discovery.Status.State)
		return false
	}
	return true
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
