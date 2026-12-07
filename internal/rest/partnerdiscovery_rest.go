package rest

import (
	"context"
	"errors"

	ewbiv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type PartnerDiscoveryReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// CreatePartnerDiscovery is a placeholder for the REST transport implementation of PartnerDiscovery creation.
func (r *PartnerDiscoveryReconciler) CreatePartnerDiscovery(context.Context, *ewbiv1alpha1.PartnerDiscovery) error {
	return errors.New("REST transport for PartnerDiscovery is not implemented: REST API contract is not defined")
}

// RenewPartnerDiscovery is a placeholder for the REST transport implementation of PartnerDiscovery renewal.
func (r *PartnerDiscoveryReconciler) RenewPartnerDiscovery(context.Context, *ewbiv1alpha1.PartnerDiscovery) error {
	return errors.New("REST transport for PartnerDiscovery renewal is not implemented: REST API contract is not defined")
}

// DeletePartnerDiscovery is a placeholder for the REST transport implementation of PartnerDiscovery deletion.
func (r *PartnerDiscoveryReconciler) DeletePartnerDiscovery(context.Context, *ewbiv1alpha1.PartnerDiscovery) error {
	return errors.New("REST transport for PartnerDiscovery is not implemented: REST API contract is not defined")
}

// UpdatePartnerDiscoveryStatus is a placeholder for the REST transport implementation of PartnerDiscovery status update.
func (r *PartnerDiscoveryReconciler) UpdatePartnerDiscoveryStatus(context.Context, *ewbiv1alpha1.PartnerDiscovery) error {
	return errors.New("REST transport for PartnerDiscovery is not implemented: REST API contract is not defined")
}
