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
	"strconv"
	"time"

	"github.com/google/uuid"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/source"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	"github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/internal/k8s"
)

const (
	// contextLifetime defines the duration for which a context remains valid before it expires.
	contextLifetime = 7 * 24 * time.Hour
	// The renewal lead time is set to one hour before the expiry date.
	contextRenewalLead = time.Hour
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

// getExternalClient selects the transport implementation configured for this reconciler.
func (r *PartnerDiscoveryReconciler) getExternalClient(isRest bool) ExternalPartnerDiscoveryClient {
	if isRest {
		return r.RestClient
	}
	return r.K8sClient
}

// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=partnerdiscoveries,verbs=*
// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=partnerdiscoveries/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=policy.opg.ewbi.katalis.com,resources=partnerdiscoveries/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=create

func (r *PartnerDiscoveryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	log := ctrl.Log
	log.Info(">>> [PartnerDiscovery] Starting RECONCILE FUNCTION", "name", req.Name, "namespace", req.Namespace)
	defer log.Info(">>> [PartnerDiscovery] End RECONCILE FUNCTION", "name", req.Name, "namespace", req.Namespace)

	// Fetch the requested resource
	// If the resource is already removed, no further action is required.
	var discovery policyv1alpha1.PartnerDiscovery
	if err := r.Get(ctx, req.NamespacedName, &discovery); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		log.Error(err, ">>> [PartnerDiscovery] Error getting resource.", "name", req.Name, "namespace", req.Namespace)
		return ctrl.Result{}, err
	}

	// DeepCopy to avoid mutating the original object during reconciliation.
	original := discovery.DeepCopy()

	// Defer the patching of the resource to ensure that any changes made during reconciliation are persisted even if an error occurs.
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

		// Metadata Patch (Annotations, Labels, Finalizers) if changed
		metaChanged := !reflect.DeepEqual(discovery.Annotations, original.Annotations) ||
			!reflect.DeepEqual(discovery.Labels, original.Labels) ||
			!reflect.DeepEqual(discovery.Finalizers, original.Finalizers)
		if metaChanged {
			currentStatus := discovery.Status.DeepCopy()
			// Using Patch instead of Update to avoid overwriting changes made by other controllers
			if patchErr := r.Patch(ctx, &discovery, client.MergeFrom(original)); patchErr != nil {
				if !apierrors.IsNotFound(patchErr) {
					log.Error(patchErr, ">>> [PartnerDiscovery] UNEXPECTED ERROR during PartnerDiscovery Metadata UPDATE.",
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

		if isDeleting {
			return
		}

		// Status Update if changed
		if reflect.DeepEqual(discovery.Status, original.Status) {
			log.Info(">>> [PartnerDiscovery] SUCCESSFULLY Reconciled.", "name", discovery.Name, "namespace", discovery.Namespace)
			return
		}
		if patchErr := r.Status().Patch(ctx, &discovery, client.MergeFrom(original)); patchErr != nil {
			if !apierrors.IsNotFound(patchErr) {
				log.Error(patchErr, ">>> [PartnerDiscovery] UNEXPECTED ERROR during PartnerDiscovery Status UPDATE.",
					"name", discovery.Name, "namespace", discovery.Namespace)
			}
			if err == nil {
				err = patchErr
			}
		} else {
			log.Info(">>> [PartnerDiscovery] SUCCESSFULLY Reconciled.", "name", discovery.Name, "namespace", discovery.Namespace)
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
			if err := extClient.DeletePartnerDiscovery(ctx, &discovery); err != nil {
				log.Error(err, ">>> [PartnerDiscovery] Error during the deletion.", "name", discovery.Name, "namespace", discovery.Namespace)
				return ctrl.Result{}, err
			}
		}
		if controllerutil.RemoveFinalizer(&discovery, policyv1alpha1.PartnerDiscoveryFinalizer) {
			log.Info(">>> [PartnerDiscovery] Removed basic finalizer for PartnerDiscovery, exiting...",
				"name", discovery.Name, "namespace", discovery.Namespace)
		}
		return ctrl.Result{}, nil
	}

	// Handle finalizer
	if controllerutil.AddFinalizer(&discovery, policyv1alpha1.PartnerDiscoveryFinalizer) {
		log.Info(">>> [PartnerDiscovery] Added finalizer to PartnerDiscovery",
			"name", discovery.Name, "namespace", discovery.Namespace)
		if isGuest && !isRest {
			discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "not-stopped"
		}
		return ctrl.Result{}, nil
	}

	if isGuest && !isRest && discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] == "" {
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "not-stopped"
	}

	// Handle new or existing PartnerDiscovery
	isNewDiscovery := discovery.Status.State == ""
	if !isGuest {
		// Host PartnerDiscovery handling
		if isNewDiscovery {
			if discovery.Status.BypassNegotiation == "" {
				if federationData.PolicyId == "" {
					discovery.Status.BypassNegotiation = policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied
				} else {
					discovery.Status.BypassNegotiation = policyv1alpha1.PartnerDiscoveryBypassNegotiationPending
				}
			}
			discovery.Labels[policyv1alpha1.PartnerDiscoveryIdLabel] = "discovery-" +
				uuid.NewSHA1(uuid.Nil, []byte(federationData.OrigOPFederationId+federationData.OrigOPCountryCode)).String()
		} else {
			// Callback for REST; K8s changes arrive through the remote watcher.
			if isRest {
				log.Info(">>> [PartnerDiscovery][REST] Execution CALLBACK OPERATION via OPG EWBI API.", "name", discovery.Name, "namespace", discovery.Namespace)
				if err := extClient.UpdatePartnerDiscoveryStatus(ctx, &discovery); err != nil {
					log.Error(err, ">>> [PartnerDiscovery][REST] Error during CALLBACK OPERATION via OPG EWBI API.", "name", discovery.Name, "namespace", discovery.Namespace)
					return ctrl.Result{}, err
				}
			} else {
				log.Info(">>> [PartnerDiscovery][K8s] Resource updated through the remote watcher.", "name", discovery.Name, "namespace", discovery.Namespace)
			}
		}
		isBypassAccepted := discovery.Status.BypassNegotiation == policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted
		if isBypassAccepted {
			preAgreementContextId := discovery.Status.PreAgreementContextId
			if preAgreementContextId == "" {
				preAgreementContextId = uuid.NewSHA1(uuid.Nil, []byte(
					federationData.OrigOPFederationId+
						strconv.FormatInt(federationData.InitialDate.UnixMilli(), 10)+
						federationData.OrigOPCountryCode,
				)).String()
			}
			if discovery.Status.AgreementContextId == "" {
				discovery.Status.AgreementContextId = uuid.NewSHA1(uuid.Nil, []byte(preAgreementContextId)).String()
			} 
			discovery.Status.PreAgreementContextId = ""
			// discovery.Status.Regions = nil
			// discovery.Status.Rules = policyv1alpha1.PolicyKinds{}
		}
		hasRegions := len(discovery.Status.Regions) > 0
		if isBypassAccepted {
			if isNewDiscovery || discovery.Status.State == policyv1alpha1.PartnerDiscoveryStatePending {
				discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
				log.Info(">>> [PartnerDiscovery] Set host state to AVAILABLE after bypass negotiation was accepted.",
					"name", discovery.Name, "namespace", discovery.Namespace)
			}
		} else if !hasRegions {
			if discovery.Status.State != policyv1alpha1.PartnerDiscoveryStatePending {
				discovery.Status.State = policyv1alpha1.PartnerDiscoveryStatePending
				log.Info(">>> [PartnerDiscovery] Set host state to PENDING because no regions are configured.",
					"name", discovery.Name, "namespace", discovery.Namespace)
			}
		} else if discovery.Status.State == policyv1alpha1.PartnerDiscoveryStatePending {
			discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
			log.Info(">>> [PartnerDiscovery] Set host state to AVAILABLE after regions were configured.",
				"name", discovery.Name, "namespace", discovery.Namespace)
		} else if isNewDiscovery {
			discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
			log.Info(">>> [PartnerDiscovery] Initialized host state to AVAILABLE.", "name", discovery.Name, "namespace", discovery.Namespace)
		}
		requeueAfter := time.Duration(0)
		if discovery.Status.BypassNegotiation == policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied ||
			isBypassAccepted {
			if discovery.Status.PreAgreementContextId == "" {
				if !isBypassAccepted {
					// Generate a unique PreAgreementContextId based on the federation data.
					discovery.Status.PreAgreementContextId = uuid.NewSHA1(uuid.Nil, []byte(
						federationData.OrigOPFederationId+
							strconv.FormatInt(federationData.InitialDate.UnixMilli(), 10)+
							federationData.OrigOPCountryCode,
					)).String()
				}
			}
			var ok bool
			requeueAfter, ok = reconcileContextExpiry(&discovery, time.Now())
			if !ok {
				return ctrl.Result{}, nil
			}
			if discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] == "required" {
				if discovery.Status.State == policyv1alpha1.PartnerDiscoveryStateLocked {
					now := time.Now()
					discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
					discovery.Status.ContextExpiryDate = metav1.NewTime(now.Add(contextLifetime))
					discovery.Status.ContextRenewalDate = metav1.NewTime(now.Add(contextLifetime - contextRenewalLead))
					requeueAfter, ok = reconcileContextExpiry(&discovery, now)
					if !ok {
						return ctrl.Result{}, nil
					}
					log.Info(">>> [PartnerDiscovery] Accepted manual renewal and reactivated the context.",
						"name", discovery.Name, "namespace", discovery.Namespace)
				} else {
					log.Info(">>> [PartnerDiscovery] Cleared manual renewal request because the context is not locked.",
						"name", discovery.Name, "namespace", discovery.Namespace)
				}
				discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "not-required"
			}
		}
		if !isBypassAccepted && !hasRegions {
			if discovery.Status.State != policyv1alpha1.PartnerDiscoveryStatePending {
				discovery.Status.State = policyv1alpha1.PartnerDiscoveryStatePending
				log.Info(">>> [PartnerDiscovery] Set host state to PENDING because no regions are configured.",
					"name", discovery.Name, "namespace", discovery.Namespace)
			}
		}
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	} else {
		// Guest PartnerDiscovery handling
		if isNewDiscovery {
			discovery.Labels[policyv1alpha1.PartnerDiscoveryIdLabel] = "discovery-" +
				uuid.NewSHA1(uuid.Nil, []byte(federationData.OrigOPFederationId+federationData.OrigOPCountryCode)).String()
			discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateNotAvailable
			log.Info(">>> [PartnerDiscovery] Initialized guest state to NOT_AVAILABLE.", "name", discovery.Name, "namespace", discovery.Namespace)
			if err := extClient.CreatePartnerDiscovery(ctx, &discovery); err != nil {
				log.Error(err, ">>> [PartnerDiscovery] Error APPLYING/UPDATING SPEC PartnerDiscovery.", "name", discovery.Name, "namespace", discovery.Namespace)
				return ctrl.Result{}, err
			}
			log.Info(">>> [PartnerDiscovery] Successfully applied spec and set initial status.", "name", discovery.Name, "namespace", discovery.Namespace)
		} else {
			// Callback for REST; K8s changes arrive through the remote watcher.
			if isRest {
				log.Info(">>> [PartnerDiscovery][REST] Received updates via CALLBACK OPERATION with OPG EWBI API.", "name", discovery.Name, "namespace", discovery.Namespace)
			} else {
				renewalRequested := false
				if discovery.Status.State == policyv1alpha1.PartnerDiscoveryStateLocked &&
					discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] == "required" {
					if err := extClient.RenewPartnerDiscovery(ctx, &discovery); err != nil {
						log.Error(err, ">>> [PartnerDiscovery][K8s] Error sending the manual renewal request.",
							"name", discovery.Name, "namespace", discovery.Namespace)
						return ctrl.Result{}, err
					}
					discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateNotAvailable
					renewalRequested = true
				}

				// K8s guests read status from the HOST copy; later changes arrive through the remote watch.
				if !renewalRequested {
					log.Info(">>> [PartnerDiscovery][K8s] Syncing status from HOST PartnerDiscovery.", "name", discovery.Name, "namespace", discovery.Namespace)
					if err := extClient.UpdatePartnerDiscoveryStatus(ctx, &discovery); err != nil {
						log.Error(err, ">>> [PartnerDiscovery][K8s] Error syncing status.", "name", discovery.Name, "namespace", discovery.Namespace)
						return ctrl.Result{}, err
					}
					if discovery.Status.State == policyv1alpha1.PartnerDiscoveryStateAvailable {
						discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "not-required"
					}
				}
				if !renewalRequested &&
					(discovery.Status.State == policyv1alpha1.PartnerDiscoveryStateLocked ||
						discovery.Status.State == policyv1alpha1.PartnerDiscoveryStateAvailable) {
					if err := r.syncFederationAgreementWatcher(ctx, &discovery); err != nil {
						log.Error(err, ">>> [PartnerDiscovery][K8s] Error coordinating FederationAgreement watcher.",
							"name", discovery.Name, "namespace", discovery.Namespace,
							"preAgreementContextId", discovery.Status.PreAgreementContextId)
						return ctrl.Result{}, err
					}
				}
			}
		}
	}
	return ctrl.Result{}, nil
}

func (r *PartnerDiscoveryReconciler) syncFederationAgreementWatcher(ctx context.Context, discovery *policyv1alpha1.PartnerDiscovery) error {
	if discovery.Status.PreAgreementContextId == "" {
		return nil
	}

	switch discovery.Status.State {
	case policyv1alpha1.PartnerDiscoveryStateLocked:
		if discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] != "not-stopped" {
			return nil
		}
		if err := r.forEachGuestFederationAgreement(ctx, discovery, func(agreement *policyv1alpha1.FederationAgreement) error {
			if _, err := k8s.StopRemoteFederationAgreementWatcher(
				discovery.Spec.FederationData.K8sOptions, agreement,
			); err != nil {
				return err
			}
			ctrl.Log.Info("Stopped remote FederationAgreement watcher because its PartnerDiscovery is LOCKED.",
				"name", agreement.Name, "namespace", agreement.Namespace)
			return nil
		}); err != nil {
			return err
		}
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "stopped"
	case policyv1alpha1.PartnerDiscoveryStateAvailable:
		if discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] == "true" ||
			discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] == "stopped" {
			if err := r.forEachGuestFederationAgreement(ctx, discovery, func(agreement *policyv1alpha1.FederationAgreement) error {
				if err := k8s.StartRemoteFederationAgreementWatcher(
					ctx, r.Client, r.Scheme, discovery.Spec.FederationData.K8sOptions, agreement,
				); err != nil {
					return err
				}
				ctrl.Log.Info("Restarted remote FederationAgreement watcher because its PartnerDiscovery is AVAILABLE.",
					"name", agreement.Name, "namespace", agreement.Namespace)
				return nil
			}); err != nil {
				return err
			}
			discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "not-stopped"
		}
	}
	return nil
}

func (r *PartnerDiscoveryReconciler) forEachGuestFederationAgreement(
	ctx context.Context,
	discovery *policyv1alpha1.PartnerDiscovery,
	visit func(*policyv1alpha1.FederationAgreement) error,
) error {
	var agreements policyv1alpha1.FederationAgreementList
	if err := r.List(ctx, &agreements, client.InNamespace(discovery.Namespace)); err != nil {
		return err
	}
	for i := range agreements.Items {
		agreement := &agreements.Items[i]
		if agreement.Spec.RelationType != policyv1alpha1.FederationAgreementRelationGuest ||
			agreement.Spec.PreAgreementContextId != discovery.Status.PreAgreementContextId {
			continue
		}
		if err := visit(agreement); err != nil {
			return err
		}
	}
	return nil
}

// reconcileContextExpiry updates the context expiry schedule and returns the next requeue delay.
func reconcileContextExpiry(discovery *policyv1alpha1.PartnerDiscovery, now time.Time) (time.Duration, bool) {
	// Require InitialDate as the reference for expiry and renewal calculations.
	if discovery.Spec.FederationData.InitialDate.IsZero() {
		ctrl.Log.Info("Cannot manage context expiry",
			"reason", "federationData.initialDate is required",
			"name", discovery.Name, "namespace", discovery.Namespace)
		return 0, false
	}

	// A locked context has no further expiry work to schedule.
	if discovery.Status.State == policyv1alpha1.PartnerDiscoveryStateLocked {
		return 0, true
	}

	// Initialize the seven-day expiry and the renewal one hour before it.
	expiryDate := &discovery.Status.ContextExpiryDate
	renewalDate := &discovery.Status.ContextRenewalDate
	if expiryDate.IsZero() && renewalDate.IsZero() {
		initialDate := discovery.Spec.FederationData.InitialDate.Time
		*expiryDate = metav1.NewTime(initialDate.Add(contextLifetime))
		*renewalDate = metav1.NewTime(initialDate.Add(contextLifetime - contextRenewalLead))
	}

	// Apply the one-time automatic renewal by extending expiry from its scheduled date.
	if !renewalDate.IsZero() && !now.Before(renewalDate.Time) {
		*expiryDate = metav1.NewTime(renewalDate.Add(contextLifetime))
		*renewalDate = metav1.Time{}
	}

	// Lock the context after its final expiry and clear the expired date.
	if !expiryDate.IsZero() && !now.Before(expiryDate.Time) {
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateLocked
		*expiryDate = metav1.Time{}
		return 0, true
	}

	// Schedule reconciliation for whichever date occurs first.
	nextDate := expiryDate
	if !renewalDate.IsZero() && (nextDate.IsZero() || renewalDate.Before(nextDate)) {
		nextDate = renewalDate
	}
	if nextDate.IsZero() {
		return 0, true
	}

	return nextDate.Sub(now) + time.Second, true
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
