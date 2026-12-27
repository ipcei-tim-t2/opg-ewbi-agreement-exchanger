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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/google/cel-go/cel"
	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// ExternalFederationAgreementClient abstracts transport operations for a FederationAgreement.
type ExternalFederationAgreementClient interface {
	// CreateFederationAgreement builds the host copy and applies it to the remote cluster.
	CreateFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error
	// DeleteFederationAgreement removes the host copy associated with the guest from the remote cluster.
	DeleteFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error
	// UpdateFederationAgreementStatus reads the host copy and synchronizes its status to the guest.
	UpdateFederationAgreementStatus(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error
}

type FederationAgreementReconciler struct {
	Client     client.Client
	K8sClient  ExternalFederationAgreementClient
	RestClient ExternalFederationAgreementClient
}

// GetExternalClient selects the configured transport client.
func (r *FederationAgreementReconciler) GetExternalClient(isRest bool) ExternalFederationAgreementClient {
	if isRest {
		return r.RestClient
	}
	return r.K8sClient
}

// GetPartnerDiscovery finds the discovery matching the agreement's relation and context identifiers.
func (r *FederationAgreementReconciler) GetPartnerDiscovery(ctx context.Context, relation policyv1alpha1.FederationAgreementRelation, latestVersionID, preAgreementContextID, namespace string) (*policyv1alpha1.PartnerDiscovery, error) {
	var discoveries policyv1alpha1.PartnerDiscoveryList
	if err := r.Client.List(ctx, &discoveries, client.InNamespace(namespace)); err != nil {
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

// DeleteFederationAgreement deletes the remote guest copy when needed and removes the local finalizer.
func (r *FederationAgreementReconciler) DeleteFederationAgreement(ctx context.Context, agreement *policyv1alpha1.FederationAgreement, isGuest bool) (ctrl.Result, error) {
	if isGuest {
		parentDiscovery, err := r.GetPartnerDiscovery(ctx, agreement.Spec.RelationType, agreement.Spec.LatestVersionId, agreement.Spec.PreAgreementContextId, agreement.Namespace)
		if err != nil {
			ctrl.Log.Error(err, ">>> [FederationAgreement] Should always have a parent PartnerDiscovery.", "name", agreement.Name, "namespace", agreement.Namespace, "relationType", agreement.Spec.RelationType, "latestVersionId", agreement.Spec.LatestVersionId, "preAgreementContextId", agreement.Spec.PreAgreementContextId)
			return ctrl.Result{}, err
		}
		isRest := parentDiscovery.Spec.FederationData.TechnologyType == policyv1alpha1.PartnerDiscoveryTechnologyRest
		externalClient := r.GetExternalClient(isRest)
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

// ValidateFederationAgreement checks negotiation expressions and context uniqueness.
func (r *FederationAgreementReconciler) ValidateFederationAgreement(ctx context.Context, agreement *policyv1alpha1.FederationAgreement) error {
	if err := r.ValidateUniquePreAgreementContext(ctx, agreement); err != nil {
		return fmt.Errorf("validate pre-agreement context: %w", err)
	}
	if err := r.ValidateNegotiationExpressions(agreement); err != nil {
		return fmt.Errorf("validate negotiation expressions: %w", err)
	}
	return nil
}

// ValidateUniquePreAgreementContext rejects agreements that reuse a context ID in the same namespace.
func (r *FederationAgreementReconciler) ValidateUniquePreAgreementContext(ctx context.Context, agreement *policyv1alpha1.FederationAgreement) error {
	var agreements policyv1alpha1.FederationAgreementList
	if err := r.Client.List(ctx, &agreements, client.InNamespace(agreement.Namespace)); err != nil {
		return err
	}
	for i := range agreements.Items {
		existing := &agreements.Items[i]
		if existing.Name != agreement.Name && existing.Spec.PreAgreementContextId == agreement.Spec.PreAgreementContextId {
			return fmt.Errorf(
				"FederationAgreement %q in namespace %q already uses preAgreementContextId %q",
				existing.Name, existing.Namespace, agreement.Spec.PreAgreementContextId,
			)
		}
	}
	return nil
}

// ValidateNegotiationExpressions checks CEL expressions without evaluating them.
func (r *FederationAgreementReconciler) ValidateNegotiationExpressions(agreement *policyv1alpha1.FederationAgreement) error {
	if agreement.Spec.Negotiation == nil {
		return nil
	}
	// Offer fields can differ between partners, so their values have dynamic CEL types.
	env, err := cel.NewEnv(cel.Variable("offer", cel.MapType(cel.StringType, cel.DynType)))
	if err != nil {
		return fmt.Errorf("create negotiation CEL environment: %w", err)
	}

	// Guest rules come from spec; Host rules may be absent from status.
	policies := []struct {
		name   string
		policy *policyv1alpha1.NegotiationParameters
	}{
		{name: "guest", policy: &agreement.Spec.Negotiation.Parameters},
	}
	if agreement.Status.Negotiation != nil && agreement.Status.Negotiation.Parameters != nil {
		policies = append(policies, struct {
			name   string
			policy *policyv1alpha1.NegotiationParameters
		}{name: "host", policy: agreement.Status.Negotiation.Parameters})
	}
	for _, entry := range policies {
		for _, rule := range entry.policy.Rules {
			// Compile the CEL expression to check for syntax errors and type correctness.
			ast, issues := env.Compile(rule.Expression)
			if issues != nil && issues.Err() != nil {
				return fmt.Errorf("%s rule %q: %w", entry.name, rule.ID, issues.Err())
			}
			// Reject expressions whose result is not statically known to be boolean.
			if !ast.OutputType().IsExactType(cel.BoolType) {
				return fmt.Errorf("%s rule %q must return bool, got %s", entry.name, rule.ID, ast.OutputType())
			}
		}
	}
	return nil
}

// InitializeHostFederationAgreement sets the host state and resource identifier.
func (r *FederationAgreementReconciler) InitializeHostFederationAgreement(agreement *policyv1alpha1.FederationAgreement, discovery *policyv1alpha1.PartnerDiscovery) (ctrl.Result, error) {
	agreement.Status.State = policyv1alpha1.FederationAgreementStateAvailable
	ctrl.Log.Info(">>> [FederationAgreement] Initialized host state to AVAILABLE.", "name", agreement.Name, "namespace", agreement.Namespace)
	return ctrl.Result{}, nil
}

// InitializeGuestFederationAgreement sets the guest state and creates the remote resource.
func (r *FederationAgreementReconciler) InitializeGuestFederationAgreement(ctx context.Context, agreement *policyv1alpha1.FederationAgreement, discovery *policyv1alpha1.PartnerDiscovery, externalClient ExternalFederationAgreementClient) (ctrl.Result, error) {
	agreement.Status.State = policyv1alpha1.FederationAgreementStateNotAvailable
	ctrl.Log.Info(">>> [FederationAgreement] Initialized guest state to NOT_AVAILABLE.", "name", agreement.Name, "namespace", agreement.Namespace)
	if err := externalClient.CreateFederationAgreement(ctx, agreement, discovery); err != nil {
		ctrl.Log.Error(err, ">>> [FederationAgreement] Error APPLYING/UPDATING SPEC FederationAgreement.", "name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, err
	}
	ctrl.Log.Info(">>> [FederationAgreement] Successfully applied spec and set initial status.", "name", agreement.Name, "namespace", agreement.Namespace)
	return ctrl.Result{}, nil
}

// ReconcileHostFederationAgreement records negotiation turns and synchronizes host status when needed.
func (r *FederationAgreementReconciler) ReconcileHostFederationAgreement(ctx context.Context, agreement, original *policyv1alpha1.FederationAgreement, discovery *policyv1alpha1.PartnerDiscovery, externalClient ExternalFederationAgreementClient, isRest bool, maxRounds int) (ctrl.Result, error) {
	// Persist the turn before sending a REST callback with the updated status.
	if err := r.persistNegotiationHistory(ctx, agreement, original, maxRounds); err != nil {
		return ctrl.Result{}, err
	}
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

// ReconcileGuestFederationAgreement synchronizes guest status using the selected transport.
func (r *FederationAgreementReconciler) ReconcileGuestFederationAgreement(ctx context.Context, agreement *policyv1alpha1.FederationAgreement, discovery *policyv1alpha1.PartnerDiscovery, externalClient ExternalFederationAgreementClient, isRest bool) (ctrl.Result, error) {
	if isRest {
		ctrl.Log.Info(">>> [FederationAgreement][REST] Received updates via CALLBACK OPERATION with OPG EWBI API.", "name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, nil
	}
	ctrl.Log.Info(">>> [FederationAgreement][K8s] Syncing status from HOST FederationAgreement.", "name", agreement.Name, "namespace", agreement.Namespace)
	if err := externalClient.UpdateFederationAgreementStatus(ctx, agreement, discovery); err != nil {
		ctrl.Log.Error(err, ">>> [FederationAgreement][K8s] Error syncing status.", "name", agreement.Name, "namespace", agreement.Namespace)
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// persistNegotiationHistory records the negotiation history for the given agreement, ensuring turns alternate between guest and host, and stops at the specified maximum number of rounds.
func (r *FederationAgreementReconciler) persistNegotiationHistory(ctx context.Context, agreement, original *policyv1alpha1.FederationAgreement, maxRounds int) error {
	guest := agreement.Spec.Negotiation
	host := agreement.Status.Negotiation

	// -- Validate preconditions for recording negotiation history.

	// Wait for Guest negotiation configuration and a non-empty Host offer.
	if guest == nil || host == nil || len(host.Offer) == 0 {
		return nil
	}
	if maxRounds < 1 {
		return fmt.Errorf("maximum negotiation rounds must be positive")
	}
	history := host.History
	if len(history) > maxRounds {
		return fmt.Errorf("invalid negotiation history entry %d", maxRounds)
	}
	// Validate that the history alternates correctly between guest and host and that the round numbers are sequential.
	for i, entry := range history {
		partner := policyv1alpha1.FederationAgreementRelationGuest
		if i%2 == 1 {
			partner = policyv1alpha1.FederationAgreementRelationHost
		}
		if entry.Partner != partner || entry.Round != int64(i+1) {
			return fmt.Errorf("invalid negotiation history entry %d", i)
		}
	}
	if len(history) == maxRounds {
		ctrl.Log.Info(">>> [FederationAgreement] Negotiation round limit reached", "name", agreement.Name, "namespace", agreement.Namespace, "round", host.CurrentRound)
		return nil
	}

	// -- Record the next negotiation turn based on the current history and offers.

	if len(history) < 2 {
		// Preserve independent snapshots of the initial offers.
		initialOffers := []struct {
			partner policyv1alpha1.FederationAgreementRelation
			offer   policyv1alpha1.FederationAgreementOffers
		}{
			{policyv1alpha1.FederationAgreementRelationGuest, guest.Offer},
			{policyv1alpha1.FederationAgreementRelationHost, host.Offer},
		}
		for i := len(history); i < len(initialOffers) && i < maxRounds; i++ {
			offer := initialOffers[i].offer.DeepCopy()
			if offer == nil {
				offer = make(policyv1alpha1.FederationAgreementOffers)
			}
			host.History = append(host.History, policyv1alpha1.NegotiationHistoryEntry{
				Round: int64(i + 1), Partner: initialOffers[i].partner, Offer: offer,
			})
		}
	} else {
		// Preserve snapshots of the last two negotiation offers to determine the next turn.
		last := history[len(history)-1]
		previous := history[len(history)-2].Offer
		var nextPartner policyv1alpha1.FederationAgreementRelation
		var nextOffer, otherOffer policyv1alpha1.FederationAgreementOffers
		if last.Partner == policyv1alpha1.FederationAgreementRelationGuest {
			nextPartner = policyv1alpha1.FederationAgreementRelationHost
			nextOffer, otherOffer = host.Offer, guest.Offer
		} else {
			nextPartner = policyv1alpha1.FederationAgreementRelationGuest
			nextOffer, otherOffer = guest.Offer, host.Offer
		}
		otherEqual, err := equalNegotiationOffers(otherOffer, last.Offer)
		if err != nil {
			return err
		}
		if !otherEqual {
			// Concurrent or out-of-turn updates cannot be ordered from the current offers alone.
			ctrl.Log.Info(">>> [FederationAgreement] Waiting: offer changed out of turn", "name", agreement.Name, "namespace", agreement.Namespace)
			return nil
		}
		equal, err := equalNegotiationOffers(nextOffer, previous)
		if err != nil {
			return err
		}
		if equal {
			// A repeated reconcile without a changed offer must not create another turn.
			return nil
		}
		offer := nextOffer.DeepCopy()
		if offer == nil {
			offer = make(policyv1alpha1.FederationAgreementOffers)
		}
		host.History = append(host.History, policyv1alpha1.NegotiationHistoryEntry{
			Round: int64(len(history) + 1), Partner: nextPartner, Offer: offer,
		})
	}
	host.CurrentRound = int64(len(host.History))

	// -- Patch the status with optimistic locking.

	// Use optimistic locking to avoid overwriting concurrent changes to the offers.
	patch := client.MergeFromWithOptions(original, client.MergeFromWithOptimisticLock{})
	if err := r.Client.Status().Patch(ctx, agreement, patch); err != nil {
		// Prevent the deferred controller patch from retrying with stale status.
		agreement.Status = *original.Status.DeepCopy()
		return err
	}
	// Keep the controller's deferred patch aligned with the status already persisted.
	original.Status = *agreement.Status.DeepCopy()
	original.ResourceVersion = agreement.ResourceVersion

	return nil
}

// equalNegotiationOffers compares JSON values without treating object key order as a change.
func equalNegotiationOffers(a, b policyv1alpha1.FederationAgreementOffers) (bool, error) {
	if len(a) != len(b) {
		return false, nil
	}
	for key, av := range a {
		bv, ok := b[key]
		if !ok {
			return false, nil
		}
		var left, right any
		for _, item := range []struct {
			raw []byte
			dst *any
		}{{av.Raw, &left}, {bv.Raw, &right}} {
			decoder := json.NewDecoder(bytes.NewReader(item.raw))
			// Preserve numeric precision when comparing arbitrary JSON values.
			decoder.UseNumber()
			if err := decoder.Decode(item.dst); err != nil || !json.Valid(item.raw) {
				return false, fmt.Errorf("invalid JSON in offer field %q", key)
			}
		}
		if !reflect.DeepEqual(left, right) {
			return false, nil
		}
	}
	return true, nil
}
