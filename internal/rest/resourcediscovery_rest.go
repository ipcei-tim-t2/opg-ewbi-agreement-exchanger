package rest

import (
	"context"
	"errors"

	ewbiv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type ResourceDiscoveryReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// CreateResourceDiscovery is a placeholder for the REST transport implementation of ResourceDiscovery creation.
func (r *ResourceDiscoveryReconciler) CreateResourceDiscovery(context.Context, *ewbiv1alpha1.ResourceDiscovery) error {
	return errors.New("REST transport for ResourceDiscovery is not implemented: REST API contract is not defined")
}

// RenewResourceDiscovery is a placeholder for the REST transport implementation of ResourceDiscovery renewal.
func (r *ResourceDiscoveryReconciler) RenewResourceDiscovery(context.Context, *ewbiv1alpha1.ResourceDiscovery) error {
	return errors.New("REST transport for ResourceDiscovery renewal is not implemented: REST API contract is not defined")
}

// DeleteResourceDiscovery is a placeholder for the REST transport implementation of ResourceDiscovery deletion.
func (r *ResourceDiscoveryReconciler) DeleteResourceDiscovery(context.Context, *ewbiv1alpha1.ResourceDiscovery) error {
	return errors.New("REST transport for ResourceDiscovery is not implemented: REST API contract is not defined")
}

// UpdateResourceDiscoveryStatus is a placeholder for the REST transport implementation of ResourceDiscovery status update.
func (r *ResourceDiscoveryReconciler) UpdateResourceDiscoveryStatus(context.Context, *ewbiv1alpha1.ResourceDiscovery) error {
	return errors.New("REST transport for ResourceDiscovery is not implemented: REST API contract is not defined")
}
