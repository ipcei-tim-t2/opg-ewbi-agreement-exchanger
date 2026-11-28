package controller

import (
	"context"
	"errors"
	"net"
	"net/url"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// IsGuestResource reports whether the relation identifies a guest resource.
func IsGuestResource(relation policyv1alpha1.ResourceDiscoveryRelation) bool {
	return relation == policyv1alpha1.ResourceDiscoveryRelationGuest
}

// IsRestTechnology reports whether the selected technology uses the REST transport.
func IsRestTechnology(technology policyv1alpha1.ResourceDiscoveryTechnology) bool {
	return technology == policyv1alpha1.ResourceDiscoveryTechnologyRest
}

// isTransientError identifies temporary errors that should be retried without setting the state to Failed.
func isTransientError(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsTimeout(err) || apierrors.IsServerTimeout(err) || apierrors.IsServiceUnavailable(err) ||
		apierrors.IsTooManyRequests(err) || apierrors.IsInternalError(err) || apierrors.IsConflict(err) {
		return true
	}
	// Context cancellation and deadlines are also transient reconciliation conditions.
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr)
}
