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

package helper

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"
	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	"github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/internal/k8s"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	ContextLifetime    = 7 * 24 * time.Hour
	ContextRenewalLead = time.Hour
)

// ExternalPartnerDiscoveryClient abstracts transport operations for a PartnerDiscovery.
type ExternalPartnerDiscoveryClient interface {
	// CreatePartnerDiscovery builds the host copy and applies it to the remote cluster.
	CreatePartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error
	// RenewPartnerDiscovery requests manual renewal on the host copy.
	RenewPartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error
	// DeletePartnerDiscovery removes the host copy associated with the guest from the remote cluster.
	DeletePartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error
	// UpdatePartnerDiscoveryStatus reads the host copy and synchronizes its status to the guest.
	UpdatePartnerDiscoveryStatus(context.Context, *policyv1alpha1.PartnerDiscovery) error
}

type PartnerDiscoveryReconciler struct {
	Client     client.Client
	Scheme     *runtime.Scheme
	K8sClient  ExternalPartnerDiscoveryClient
	RestClient ExternalPartnerDiscoveryClient
}

// GetExternalClient selects the configured transport client.
func (r *PartnerDiscoveryReconciler) GetExternalClient(isRest bool) ExternalPartnerDiscoveryClient {
	if isRest {
		return r.RestClient
	}
	return r.K8sClient
}

// DeletePartnerDiscovery deletes the remote guest copy when needed and removes the local finalizer.
func (r *PartnerDiscoveryReconciler) DeletePartnerDiscovery(ctx context.Context, discovery *policyv1alpha1.PartnerDiscovery, isGuest, isRest bool) (ctrl.Result, error) {
	if isGuest {
		externalClient := r.GetExternalClient(isRest)
		if err := externalClient.DeletePartnerDiscovery(ctx, discovery); err != nil {
			ctrl.Log.Error(err, ">>> [PartnerDiscovery] Error during the deletion.", "name", discovery.Name, "namespace", discovery.Namespace)
			return ctrl.Result{}, err
		}
	}
	if controllerutil.RemoveFinalizer(discovery, policyv1alpha1.PartnerDiscoveryFinalizer) {
		ctrl.Log.Info(">>> [PartnerDiscovery] Removed basic finalizer for PartnerDiscovery, exiting...", "name", discovery.Name, "namespace", discovery.Namespace)
	}
	return ctrl.Result{}, nil
}

// InitializeGuestPartnerDiscovery sets the initial guest state and creates the remote resource.
func (r *PartnerDiscoveryReconciler) InitializeGuestPartnerDiscovery(ctx context.Context, discovery *policyv1alpha1.PartnerDiscovery, externalClient ExternalPartnerDiscoveryClient) (ctrl.Result, error) {
	discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateNotAvailable
	ctrl.Log.Info(">>> [PartnerDiscovery] Initialized guest state to NOT_AVAILABLE.", "name", discovery.Name, "namespace", discovery.Namespace)
	if err := externalClient.CreatePartnerDiscovery(ctx, discovery); err != nil {
		ctrl.Log.Error(err, ">>> [PartnerDiscovery] Error APPLYING/UPDATING SPEC PartnerDiscovery.", "name", discovery.Name, "namespace", discovery.Namespace)
		return ctrl.Result{}, err
	}
	ctrl.Log.Info(">>> [PartnerDiscovery] Successfully applied spec and set initial status.", "name", discovery.Name, "namespace", discovery.Namespace)
	return ctrl.Result{}, nil
}

// InitializeHostPartnerDiscovery sets the initial host state and context.
func (r *PartnerDiscoveryReconciler) InitializeHostPartnerDiscovery(discovery *policyv1alpha1.PartnerDiscovery) (ctrl.Result, error) {
	if discovery.Status.BypassNegotiation == "" {
		if discovery.Spec.FederationData.PolicyId == "" {
			discovery.Status.BypassNegotiation = policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied
		} else {
			discovery.Status.BypassNegotiation = policyv1alpha1.PartnerDiscoveryBypassNegotiationPending
		}
	}
	isBypassAccepted := discovery.Status.BypassNegotiation == policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted
	switch {
	case isBypassAccepted:
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
		ctrl.Log.Info(">>> [PartnerDiscovery] Set host state to AVAILABLE after bypass negotiation was accepted.", "name", discovery.Name, "namespace", discovery.Namespace)
	case !isBypassAccepted && len(discovery.Status.Regions) == 0:
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStatePending
		ctrl.Log.Info(">>> [PartnerDiscovery] Set host state to PENDING because no regions are configured.", "name", discovery.Name, "namespace", discovery.Namespace)
	default:
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
		ctrl.Log.Info(">>> [PartnerDiscovery] Initialized host state to AVAILABLE.", "name", discovery.Name, "namespace", discovery.Namespace)
	}
	requeueAfter, ok := ReconcileHostContext(discovery, isBypassAccepted)
	if !ok {
		return ctrl.Result{}, nil
	}
	return ctrl.Result{RequeueAfter: requeueAfter}, nil
}

// ReconcileHostContext creates the required context IDs and schedules context renewal.
func ReconcileHostContext(discovery *policyv1alpha1.PartnerDiscovery, isBypassAccepted bool) (time.Duration, bool) {
	preAgreementContextID := discovery.Status.PreAgreementContextId
	if preAgreementContextID == "" {
		federationData := discovery.Spec.FederationData
		preAgreementContextID = uuid.NewSHA1(uuid.Nil, []byte(
			federationData.OrigOPFederationId+
				strconv.FormatInt(federationData.InitialDate.UnixMilli(), 10)+
				federationData.OrigOPCountryCode,
		)).String()
	}
	if isBypassAccepted {
		if discovery.Status.AgreementContextId == "" {
			discovery.Status.AgreementContextId = uuid.NewSHA1(uuid.Nil, []byte(preAgreementContextID)).String()
		}
		discovery.Status.PreAgreementContextId = ""
	} else if discovery.Status.PreAgreementContextId == "" {
		discovery.Status.PreAgreementContextId = preAgreementContextID
	}
	return ReconcileContextExpiry(discovery, time.Now())
}

// ReconcileContextExpiry updates the context expiry schedule and returns the next requeue delay.
func ReconcileContextExpiry(discovery *policyv1alpha1.PartnerDiscovery, now time.Time) (time.Duration, bool) {
	if discovery.Spec.FederationData.InitialDate.IsZero() {
		ctrl.Log.Info("Cannot manage context expiry", "reason", "federationData.initialDate is required", "name", discovery.Name, "namespace", discovery.Namespace)
		return 0, false
	}
	expiryDate := &discovery.Status.ContextExpiryDate
	renewalDate := &discovery.Status.ContextRenewalDate
	if discovery.Status.State == policyv1alpha1.PartnerDiscoveryStateLocked {
		if discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] != "required" {
			return 0, true
		}
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
		*expiryDate = metav1.NewTime(now.Add(ContextLifetime))
		*renewalDate = metav1.NewTime(now.Add(ContextLifetime - ContextRenewalLead))
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "not-required"
		ctrl.Log.Info(">>> [PartnerDiscovery] Accepted manual renewal and reactivated the context.", "name", discovery.Name, "namespace", discovery.Namespace)
		return renewalDate.Sub(now) + time.Second, true
	}
	if expiryDate.IsZero() || renewalDate.IsZero() {
		initialDate := discovery.Spec.FederationData.InitialDate.Time
		*expiryDate = metav1.NewTime(initialDate.Add(ContextLifetime))
		*renewalDate = metav1.NewTime(initialDate.Add(ContextLifetime - ContextRenewalLead))
	}
	if discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] == "required" &&
		!now.Before(renewalDate.Time) && now.Before(expiryDate.Time) {
		*expiryDate = metav1.NewTime(now.Add(ContextLifetime))
		*renewalDate = metav1.NewTime(now.Add(ContextLifetime - ContextRenewalLead))
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "not-required"
		ctrl.Log.Info(">>> [PartnerDiscovery] Accepted manual renewal and extended the context.", "name", discovery.Name, "namespace", discovery.Namespace)
	}
	if !expiryDate.IsZero() && !now.Before(expiryDate.Time) {
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateLocked
		*expiryDate = metav1.Time{}
		*renewalDate = metav1.Time{}
		return 0, true
	}
	nextDate := expiryDate
	if !renewalDate.IsZero() && now.Before(renewalDate.Time) && renewalDate.Before(nextDate) {
		nextDate = renewalDate
	}
	if nextDate.IsZero() {
		return 0, true
	}
	return nextDate.Sub(now) + time.Second, true
}

// ReconcileHostPartnerDiscovery handles host callbacks, state changes, and context renewal.
func (r *PartnerDiscoveryReconciler) ReconcileHostPartnerDiscovery(ctx context.Context, discovery *policyv1alpha1.PartnerDiscovery, externalClient ExternalPartnerDiscoveryClient, isRest bool) (ctrl.Result, error) {
	if isRest {
		ctrl.Log.Info(">>> [PartnerDiscovery][REST] Execution CALLBACK OPERATION via OPG EWBI API.", "name", discovery.Name, "namespace", discovery.Namespace)
		if err := externalClient.UpdatePartnerDiscoveryStatus(ctx, discovery); err != nil {
			ctrl.Log.Error(err, ">>> [PartnerDiscovery][REST] Error during CALLBACK OPERATION via OPG EWBI API.", "name", discovery.Name, "namespace", discovery.Namespace)
			return ctrl.Result{}, err
		}
	} else {
		ctrl.Log.Info(">>> [PartnerDiscovery][K8s] Resource updated through the remote watcher.", "name", discovery.Name, "namespace", discovery.Namespace)
	}
	isBypassAccepted := discovery.Status.BypassNegotiation == policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted
	hasRegions := len(discovery.Status.Regions) > 0
	switch {
	case isBypassAccepted && discovery.Status.State == policyv1alpha1.PartnerDiscoveryStatePending:
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
		ctrl.Log.Info(">>> [PartnerDiscovery] Set host state to AVAILABLE after bypass negotiation was accepted.", "name", discovery.Name, "namespace", discovery.Namespace)
	case !isBypassAccepted && !hasRegions && discovery.Status.State != policyv1alpha1.PartnerDiscoveryStatePending && discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateLocked:
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStatePending
		ctrl.Log.Info(">>> [PartnerDiscovery] Set host state to PENDING because no regions are configured.", "name", discovery.Name, "namespace", discovery.Namespace)
	case hasRegions && discovery.Status.State == policyv1alpha1.PartnerDiscoveryStatePending:
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
		ctrl.Log.Info(">>> [PartnerDiscovery] Set host state to AVAILABLE after regions were configured.", "name", discovery.Name, "namespace", discovery.Namespace)
	}
	requeueAfter, ok := ReconcileHostContext(discovery, isBypassAccepted)
	if !ok {
		return ctrl.Result{}, nil
	}
	return ctrl.Result{RequeueAfter: requeueAfter}, nil
}

// ReconcileGuestPartnerDiscovery handles guest status synchronization and renewal requests.
func (r *PartnerDiscoveryReconciler) ReconcileGuestPartnerDiscovery(ctx context.Context, discovery *policyv1alpha1.PartnerDiscovery, externalClient ExternalPartnerDiscoveryClient, isRest bool) (ctrl.Result, error) {
	if isRest {
		ctrl.Log.Info(">>> [PartnerDiscovery][REST] Received updates via CALLBACK OPERATION with OPG EWBI API.", "name", discovery.Name, "namespace", discovery.Namespace)
		return ctrl.Result{}, nil
	}
	renewalRequested := false
	if discovery.Status.State == policyv1alpha1.PartnerDiscoveryStateLocked &&
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] == "required" {
		if err := externalClient.RenewPartnerDiscovery(ctx, discovery); err != nil {
			ctrl.Log.Error(err, ">>> [PartnerDiscovery][K8s] Error sending the manual renewal request.", "name", discovery.Name, "namespace", discovery.Namespace)
			return ctrl.Result{}, err
		}
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateNotAvailable
		renewalRequested = true
	}
	if !renewalRequested {
		ctrl.Log.Info(">>> [PartnerDiscovery][K8s] Syncing status from HOST PartnerDiscovery.", "name", discovery.Name, "namespace", discovery.Namespace)
		if err := externalClient.UpdatePartnerDiscoveryStatus(ctx, discovery); err != nil {
			ctrl.Log.Error(err, ">>> [PartnerDiscovery][K8s] Error syncing status.", "name", discovery.Name, "namespace", discovery.Namespace)
			return ctrl.Result{}, err
		}
		if discovery.Status.State == policyv1alpha1.PartnerDiscoveryStateAvailable {
			discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "not-required"
		}
	}
	if !renewalRequested && discovery.Status.PreAgreementContextId != "" {
		switch discovery.Status.State {
		case policyv1alpha1.PartnerDiscoveryStateLocked:
			if err := StopFederationAgreementWatchers(ctx, r.Client, discovery); err != nil {
				ctrl.Log.Error(err, ">>> [PartnerDiscovery][K8s] Error coordinating FederationAgreement watcher.", "name", discovery.Name, "namespace", discovery.Namespace, "preAgreementContextId", discovery.Status.PreAgreementContextId)
				return ctrl.Result{}, err
			}
		case policyv1alpha1.PartnerDiscoveryStateAvailable:
			if err := StartFederationAgreementWatchers(ctx, r.Client, r.Scheme, discovery); err != nil {
				ctrl.Log.Error(err, ">>> [PartnerDiscovery][K8s] Error coordinating FederationAgreement watcher.", "name", discovery.Name, "namespace", discovery.Namespace, "preAgreementContextId", discovery.Status.PreAgreementContextId)
				return ctrl.Result{}, err
			}
		}
	}
	return ctrl.Result{}, nil
}

// StopFederationAgreementWatchers stops remote watchers while the discovery is locked.
func StopFederationAgreementWatchers(ctx context.Context, c client.Client, discovery *policyv1alpha1.PartnerDiscovery) error {
	if discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] != "not-stopped" {
		return nil
	}
	agreement, err := GetGuestFederationAgreement(ctx, c, discovery)
	if err != nil {
		return err
	}
	if agreement != nil {
		if _, err := k8s.StopRemoteFederationAgreementWatcher(discovery.Spec.FederationData.K8sOptions, agreement); err != nil {
			return err
		}
		ctrl.Log.Info("Stopped remote FederationAgreement watcher because its PartnerDiscovery is LOCKED.", "name", agreement.Name, "namespace", agreement.Namespace)
	}
	discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "stopped"
	return nil
}

// StartFederationAgreementWatchers restarts remote watchers when the discovery becomes available.
func StartFederationAgreementWatchers(ctx context.Context, c client.Client, scheme *runtime.Scheme, discovery *policyv1alpha1.PartnerDiscovery) error {
	watcherState := discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation]
	if watcherState != "true" && watcherState != "stopped" {
		return nil
	}
	agreement, err := GetGuestFederationAgreement(ctx, c, discovery)
	if err != nil {
		return err
	}
	if agreement != nil {
		if err := k8s.StartRemoteFederationAgreementWatcher(ctx, c, scheme, discovery.Spec.FederationData.K8sOptions, agreement); err != nil {
			return err
		}
		ctrl.Log.Info("Restarted remote FederationAgreement watcher because its PartnerDiscovery is AVAILABLE.", "name", agreement.Name, "namespace", agreement.Namespace)
	}
	discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "not-stopped"
	return nil
}

// GetGuestFederationAgreement finds the guest agreement referencing this discovery context.
func GetGuestFederationAgreement(ctx context.Context, c client.Client, discovery *policyv1alpha1.PartnerDiscovery) (*policyv1alpha1.FederationAgreement, error) {
	var agreements policyv1alpha1.FederationAgreementList
	if err := c.List(ctx, &agreements, client.InNamespace(discovery.Namespace)); err != nil {
		return nil, err
	}
	for i := range agreements.Items {
		agreement := &agreements.Items[i]
		if agreement.Spec.RelationType == policyv1alpha1.FederationAgreementRelationGuest &&
			agreement.Spec.PreAgreementContextId == discovery.Status.PreAgreementContextId {
			return agreement, nil
		}
	}
	return nil, nil
}
