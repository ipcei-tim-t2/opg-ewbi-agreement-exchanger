package rest

import (
	"context"
	"errors"

	ewbiv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type FederationAgreementReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// CreateFederationAgreement is a placeholder for the REST transport implementation of FederationAgreement creation.
func (r *FederationAgreementReconciler) CreateFederationAgreement(context.Context, *ewbiv1alpha1.FederationAgreement, *ewbiv1alpha1.ResourceDiscovery) error {
	return errors.New("REST transport for FederationAgreement is not implemented: REST API contract is not defined")
}

// DeleteFederationAgreement is a placeholder for the REST transport implementation of FederationAgreement deletion.
func (r *FederationAgreementReconciler) DeleteFederationAgreement(context.Context, *ewbiv1alpha1.FederationAgreement, *ewbiv1alpha1.ResourceDiscovery) error {
	return errors.New("REST transport for FederationAgreement is not implemented: REST API contract is not defined")
}

// UpdateFederationAgreementStatus is a placeholder for the REST transport implementation of FederationAgreement status update.
func (r *FederationAgreementReconciler) UpdateFederationAgreementStatus(context.Context, *ewbiv1alpha1.FederationAgreement, *ewbiv1alpha1.ResourceDiscovery) error {
	return errors.New("REST transport for FederationAgreement is not implemented: REST API contract is not defined")
}
