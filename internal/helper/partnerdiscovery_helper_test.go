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
	"testing"
	"time"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type partnerDiscoveryTestClient struct {
	createErr, deleteErr, renewErr, statusErr error
	created, deleteCalled, renewCalled        bool
	statusSynced                              bool
	statusState                               policyv1alpha1.PartnerDiscoveryState
	statusBypass                              policyv1alpha1.PartnerDiscoveryBypassNegotiation
}

func (c *partnerDiscoveryTestClient) CreatePartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error {
	c.created = true
	return c.createErr
}

func (c *partnerDiscoveryTestClient) RenewPartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error {
	c.renewCalled = true
	return c.renewErr
}

func (c *partnerDiscoveryTestClient) DeletePartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error {
	c.deleteCalled = true
	return c.deleteErr
}

func (c *partnerDiscoveryTestClient) UpdatePartnerDiscoveryStatus(_ context.Context, discovery *policyv1alpha1.PartnerDiscovery) error {
	c.statusSynced = true
	if c.statusErr != nil {
		return c.statusErr
	}
	discovery.Status.State = c.statusState
	discovery.Status.BypassNegotiation = c.statusBypass
	return nil
}

func newPartnerDiscoveryTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func newPartnerDiscoveryTestResource(relation policyv1alpha1.PartnerDiscoveryRelation, technology policyv1alpha1.PartnerDiscoveryTechnology) *policyv1alpha1.PartnerDiscovery {
	return &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Name: "discovery", Namespace: "ns", Labels: map[string]string{},
			Annotations: map[string]string{}, Finalizers: []string{policyv1alpha1.PartnerDiscoveryFinalizer},
		},
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType: relation, TechnologyType: technology, InitialDate: metav1.Now(),
				OrigOPFederationId: "federation", OrigOPCountryCode: "IT",
				K8sOptions: &policyv1alpha1.K8sOptions{Namespace: "remote"},
			},
		},
	}
}

func TestPartnerDiscoveryClientSelectionAndDeletion(t *testing.T) {
	k8sClient, restClient := &partnerDiscoveryTestClient{}, &partnerDiscoveryTestClient{}
	r := &PartnerDiscoveryReconciler{K8sClient: k8sClient, RestClient: restClient}
	if r.GetExternalClient(false) != k8sClient {
		t.Fatal("expected K8s client")
	}
	if r.GetExternalClient(true) != restClient {
		t.Fatal("expected REST client")
	}

	discovery := newPartnerDiscoveryTestResource(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	if _, err := r.DeletePartnerDiscovery(context.Background(), discovery, true, true); err != nil {
		t.Fatal(err)
	}
	if !restClient.deleteCalled || k8sClient.deleteCalled || len(discovery.Finalizers) != 0 {
		t.Fatalf("delete calls (k8s, rest) = (%v, %v), finalizers = %v", k8sClient.deleteCalled, restClient.deleteCalled, discovery.Finalizers)
	}

	discovery = newPartnerDiscoveryTestResource(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	k8sClient.deleteErr = errors.New("delete failed")
	if _, err := r.DeletePartnerDiscovery(context.Background(), discovery, true, false); err == nil {
		t.Fatal("expected delete error")
	}
	if len(discovery.Finalizers) == 0 {
		t.Fatal("finalizer must remain after delete failure")
	}
}

func TestInitializePartnerDiscovery(t *testing.T) {
	r := &PartnerDiscoveryReconciler{}
	guest := newPartnerDiscoveryTestResource(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	guestClient := &partnerDiscoveryTestClient{}
	if _, err := r.InitializeGuestPartnerDiscovery(context.Background(), guest, guestClient); err != nil {
		t.Fatal(err)
	}
	if !guestClient.created || guest.Status.State != policyv1alpha1.PartnerDiscoveryStateNotAvailable {
		t.Fatalf("created = %v, state = %q", guestClient.created, guest.Status.State)
	}
	guestClient.createErr = errors.New("create failed")
	if _, err := r.InitializeGuestPartnerDiscovery(context.Background(), guest, guestClient); err == nil {
		t.Fatal("expected create error")
	}

	tests := []struct {
		name       string
		policy     string
		bypass     policyv1alpha1.PartnerDiscoveryBypassNegotiation
		regions    []policyv1alpha1.Region
		wantBypass policyv1alpha1.PartnerDiscoveryBypassNegotiation
		wantState  policyv1alpha1.PartnerDiscoveryState
	}{
		{"no policy or regions", "", "", nil, policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied, policyv1alpha1.PartnerDiscoveryStatePending},
		{"policy and no regions", "policy", "", nil, policyv1alpha1.PartnerDiscoveryBypassNegotiationPending, policyv1alpha1.PartnerDiscoveryStatePending},
		{"regions configured", "", "", []policyv1alpha1.Region{{}}, policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied, policyv1alpha1.PartnerDiscoveryStateAvailable},
		{"bypass accepted", "policy", policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted, nil, policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted, policyv1alpha1.PartnerDiscoveryStateAvailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discovery := newPartnerDiscoveryTestResource(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
			discovery.Spec.FederationData.PolicyId = tt.policy
			discovery.Status.BypassNegotiation = tt.bypass
			discovery.Status.Regions = tt.regions
			result, err := r.InitializeHostPartnerDiscovery(discovery)
			if err != nil || discovery.Status.BypassNegotiation != tt.wantBypass || discovery.Status.State != tt.wantState {
				t.Fatalf("state = %q, bypass = %q, err = %v", discovery.Status.State, discovery.Status.BypassNegotiation, err)
			}
			if result.RequeueAfter <= 0 {
				t.Fatal("expected context expiry requeue")
			}
		})
	}
}

func TestReconcileContextExpiry(t *testing.T) {
	initial := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	discovery := newPartnerDiscoveryTestResource(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	discovery.Spec.FederationData.InitialDate = metav1.NewTime(initial)
	discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable

	requeue, ok := ReconcileContextExpiry(discovery, initial)
	if !ok || !discovery.Status.ContextRenewalDate.Equal(&metav1.Time{Time: initial.Add(ContextLifetime - ContextRenewalLead)}) {
		t.Fatalf("initial expiry schedule not set: ok = %v, requeue = %s", ok, requeue)
	}
	expiry := discovery.Status.ContextExpiryDate
	if want := ContextLifetime - ContextRenewalLead + time.Second; requeue <= 0 || requeue != want {
		t.Fatalf("requeue = %s, expiry = %s, want %s", requeue, expiry, want)
	}

	renewalTime := discovery.Status.ContextRenewalDate.Add(time.Second)
	requeue, ok = ReconcileContextExpiry(discovery, renewalTime)
	if !ok || !discovery.Status.ContextExpiryDate.Equal(&expiry) || requeue <= 0 {
		t.Fatalf("renewal window changed without request: ok = %v, requeue = %s", ok, requeue)
	}

	discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "required"
	requeue, ok = ReconcileContextExpiry(discovery, renewalTime)
	if !ok || discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] != "not-required" {
		t.Fatalf("requested renewal not applied: ok = %v, annotation = %q", ok, discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation])
	}
	if want := ContextLifetime - ContextRenewalLead + time.Second; requeue != want {
		t.Fatalf("requeue after renewal = %s, want %s", requeue, want)
	}

	if _, ok := ReconcileContextExpiry(discovery, discovery.Status.ContextExpiryDate.Add(time.Second)); !ok ||
		discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateLocked {
		t.Fatalf("expired context state = %q, ok = %v", discovery.Status.State, ok)
	}

	discovery = newPartnerDiscoveryTestResource(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateLocked
	if requeue, ok := ReconcileContextExpiry(discovery, time.Now()); !ok || requeue != 0 {
		t.Fatalf("locked context without request: requeue = %s, ok = %v", requeue, ok)
	}
	discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "required"
	if requeue, ok := ReconcileContextExpiry(discovery, time.Now()); !ok ||
		discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateAvailable || requeue <= 0 {
		t.Fatalf("locked context was not renewed: requeue = %s, state = %q, ok = %v", requeue, discovery.Status.State, ok)
	}

	discovery.Spec.FederationData.InitialDate = metav1.Time{}
	if _, ok := ReconcileContextExpiry(discovery, time.Now()); ok {
		t.Fatal("expected missing initial date to return false")
	}
}

func TestReconcilePartnerDiscoveryTransportAndState(t *testing.T) {
	r := &PartnerDiscoveryReconciler{}
	discovery := newPartnerDiscoveryTestResource(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	discovery.Status.State = policyv1alpha1.PartnerDiscoveryStatePending
	discovery.Status.BypassNegotiation = policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted
	client := &partnerDiscoveryTestClient{}
	if _, err := r.ReconcileHostPartnerDiscovery(context.Background(), discovery, client, false); err != nil {
		t.Fatal(err)
	}
	if discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateAvailable || client.statusSynced {
		t.Fatalf("state = %q, statusSynced = %v", discovery.Status.State, client.statusSynced)
	}
	if _, err := r.ReconcileHostPartnerDiscovery(context.Background(), discovery, client, true); err != nil || !client.statusSynced {
		t.Fatalf("REST callback statusSynced = %v, err = %v", client.statusSynced, err)
	}
	client.statusErr = errors.New("callback failed")
	if _, err := r.ReconcileHostPartnerDiscovery(context.Background(), discovery, client, true); err == nil {
		t.Fatal("expected callback error")
	}

	scheme := newPartnerDiscoveryTestScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	r.Client, r.Scheme = c, scheme
	guest := newPartnerDiscoveryTestResource(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	guest.Status.State = policyv1alpha1.PartnerDiscoveryStateLocked
	guest.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "required"
	client = &partnerDiscoveryTestClient{}
	if _, err := r.ReconcileGuestPartnerDiscovery(context.Background(), guest, client, false); err != nil {
		t.Fatal(err)
	}
	if !client.renewCalled || client.statusSynced || guest.Status.State != policyv1alpha1.PartnerDiscoveryStateNotAvailable {
		t.Fatalf("renew = %v, status sync = %v, state = %q", client.renewCalled, client.statusSynced, guest.Status.State)
	}

	client = &partnerDiscoveryTestClient{statusState: policyv1alpha1.PartnerDiscoveryStateAvailable}
	guest.Status.State = policyv1alpha1.PartnerDiscoveryStateNotAvailable
	guest.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "required"
	if _, err := r.ReconcileGuestPartnerDiscovery(context.Background(), guest, client, false); err != nil {
		t.Fatal(err)
	}
	if !client.statusSynced || guest.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] != "not-required" {
		t.Fatalf("statusSynced = %v, renewal annotation = %q", client.statusSynced, guest.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation])
	}
	client.statusErr = errors.New("status failed")
	if _, err := r.ReconcileGuestPartnerDiscovery(context.Background(), guest, client, false); err == nil {
		t.Fatal("expected status sync error")
	}
	if _, err := r.ReconcileGuestPartnerDiscovery(context.Background(), guest, client, true); err != nil {
		t.Fatalf("REST guest callback path: %v", err)
	}
}

func TestGuestFederationAgreementLookupAndWatcherAnnotations(t *testing.T) {
	scheme := newPartnerDiscoveryTestScheme(t)
	agreement := &policyv1alpha1.FederationAgreement{
		ObjectMeta: metav1.ObjectMeta{Name: "guest-agreement", Namespace: "ns"},
		Spec: policyv1alpha1.FederationAgreementSpec{
			RelationType: policyv1alpha1.FederationAgreementRelationGuest, PreAgreementContextId: "ctx",
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(agreement).Build()
	discovery := newPartnerDiscoveryTestResource(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	discovery.Status.PreAgreementContextId = "ctx"
	got, err := GetGuestFederationAgreement(context.Background(), c, discovery)
	if err != nil || got == nil || got.Name != agreement.Name {
		t.Fatalf("agreement = %v, err = %v", got, err)
	}

	discovery.Status.PreAgreementContextId = "no-match"
	discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "not-stopped"
	if err := StopFederationAgreementWatchers(context.Background(), c, discovery); err != nil {
		t.Fatal(err)
	}
	if discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] != "stopped" {
		t.Fatal("watcher should be marked stopped")
	}
	if err := StartFederationAgreementWatchers(context.Background(), c, scheme, discovery); err != nil {
		t.Fatal(err)
	}
	if discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] != "not-stopped" {
		t.Fatal("watcher should be marked running")
	}
}
