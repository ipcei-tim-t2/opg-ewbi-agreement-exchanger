package controller

import (
	"context"
	"errors"
	"net"
	"net/url"
	"reflect"

	"github.com/google/uuid"
	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// patchResourceMetadata patches changed metadata and returns any patch error.
func patchResourceMetadata(ctx context.Context, c client.Client, resource, original client.Object) error {
	metadataChanged := !reflect.DeepEqual(resource.GetAnnotations(), original.GetAnnotations()) ||
		!reflect.DeepEqual(resource.GetLabels(), original.GetLabels()) ||
		!reflect.DeepEqual(resource.GetFinalizers(), original.GetFinalizers())
	if !metadataChanged {
		return nil
	}
	return c.Patch(ctx, resource, client.MergeFrom(original))
}

// patchResourceStatus patches status only when it changed and returns any patch error.
func patchResourceStatus(ctx context.Context, c client.Client, resource, original client.Object, status, originalStatus any) error {
	if reflect.DeepEqual(status, originalStatus) {
		return nil
	}
	return c.Status().Patch(ctx, resource, client.MergeFrom(original))
}

// ensureMetadataMaps initializes the annotation and label maps when needed.
func ensureMetadataMaps(object metav1.Object) {
	if object.GetAnnotations() == nil {
		object.SetAnnotations(make(map[string]string))
	}
	if object.GetLabels() == nil {
		object.SetLabels(make(map[string]string))
	}
}

// setResourceID sets a stable federation resource identifier in the specified label map.
func setResourceID(labels map[string]string, labelKey, prefix, federationID, countryCode string) {
	labels[labelKey] = prefix + "-" + uuid.NewSHA1(uuid.Nil, []byte(federationID+countryCode)).String()
}

// IsGuestResource reports whether the relation identifies a guest resource.
func IsGuestResource(relation policyv1alpha1.PartnerDiscoveryRelation) bool {
	return relation == policyv1alpha1.PartnerDiscoveryRelationGuest
}

// IsRestTechnology reports whether the selected technology uses the REST transport.
func IsRestTechnology(technology policyv1alpha1.PartnerDiscoveryTechnology) bool {
	return technology == policyv1alpha1.PartnerDiscoveryTechnologyRest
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
