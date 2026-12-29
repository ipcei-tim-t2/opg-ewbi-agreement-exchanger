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
	if err := r.validateUniquePreAgreementContext(ctx, agreement); err != nil {
		return fmt.Errorf("validate pre-agreement context: %w", err)
	}
	var hostRules []policyv1alpha1.PolicyRule
	if agreement.Status.Negotiation != nil {
		hostRules = agreement.Status.Negotiation.Rules
	}
	if err := r.validateNegotiationExpressions(agreement.Spec.Negotiation.Rules, hostRules); err != nil {
		return fmt.Errorf("validate negotiation expressions: %w", err)
	}
	return nil
}

// validateUniquePreAgreementContext rejects agreements that reuse a context ID in the same namespace.
func (r *FederationAgreementReconciler) validateUniquePreAgreementContext(ctx context.Context, agreement *policyv1alpha1.FederationAgreement) error {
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

// validateNegotiationExpressions checks that rules use supported CEL comparisons.
func (r *FederationAgreementReconciler) validateNegotiationExpressions(guestRules, hostRules []policyv1alpha1.PolicyRule) error {
	parser, err := cel.NewEnv()
	if err != nil {
		return fmt.Errorf("create negotiation CEL environment: %w", err)
	}

	validateRules := func(partner string, rules []policyv1alpha1.PolicyRule) error {
		for _, rule := range rules {
			if _, err := parseNegotiationExpression(parser, rule.Expression); err != nil {
				return fmt.Errorf("%s rule %q: %w", partner, rule.ID, err)
			}
		}
		return nil
	}

	if err := validateRules("Guest", guestRules); err != nil {
		return err
	}
	return validateRules("Host", hostRules)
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

// ReconcileHostFederationAgreement prepares a proposal and synchronizes host status when needed.
func (r *FederationAgreementReconciler) ReconcileHostFederationAgreement(ctx context.Context, agreement, original *policyv1alpha1.FederationAgreement, discovery *policyv1alpha1.PartnerDiscovery, externalClient ExternalFederationAgreementClient, isRest bool) (ctrl.Result, error) {
	if err := r.updateNegotiationProposal(ctx, agreement, original); err != nil {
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

// updateNegotiationProposal saves the proposal derived from both partners' rules.
func (r *FederationAgreementReconciler) updateNegotiationProposal(ctx context.Context, agreement, original *policyv1alpha1.FederationAgreement) error {
	guest := agreement.Spec.Negotiation
	host := agreement.Status.Negotiation

	var proposal []string
	var reason string
	// Only attempt to build a proposal if there are host rules available.
	if len(host.Rules) > 0 {
		rules, err := parseNegotiationRules(guest.Rules, host.Rules)
		if err != nil {
			return err
		}
		proposal, reason = buildNegotiationProposal(rules)
	}
	host.ProposedOffer = proposal
	host.State = ""
	host.ConflictReason = reason
	if reason != "" {
		host.State = "Conflict"
	}

	// If the status has not changed compared to the original, there is nothing to patch.
	if reflect.DeepEqual(agreement.Status, original.Status) {
		return nil
	}
	// Prepare a patch to update the status with optimistic locking.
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
