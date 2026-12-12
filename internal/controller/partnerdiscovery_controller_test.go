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
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
)

var _ = Describe("PartnerDiscovery Controller", func() {
	Context("When reconciling a resource", func() {
		const (
			resourceName      = "test-resource"
			resourceNamespace = "default"
		)

		ctx := context.Background()

		typeNamespacedName := types.NamespacedName{
			Name:      resourceName,
			Namespace: resourceNamespace,
		}
		partnerdiscovery := &policyv1alpha1.PartnerDiscovery{}

		BeforeEach(func() {
			By("creating the custom resource for the Kind PartnerDiscovery")
			err := k8sClient.Get(ctx, typeNamespacedName, partnerdiscovery)
			if err != nil && apierrors.IsNotFound(err) {
				resource := &policyv1alpha1.PartnerDiscovery{
					ObjectMeta: metav1.ObjectMeta{
						Name:      resourceName,
						Namespace: resourceNamespace,
					},
					Spec: policyv1alpha1.PartnerDiscoverySpec{
						FederationData: &policyv1alpha1.FederationData{
							RelationType:       policyv1alpha1.PartnerDiscoveryRelationHost,
							TechnologyType:     policyv1alpha1.PartnerDiscoveryTechnologyK8s,
							InitialDate:        metav1.NewTime(time.Now()),
							OrigOPFederationId: "test-federation",
							OrigOPCountryCode:  "IT",
							K8sOptions:         &policyv1alpha1.K8sOptions{Namespace: resourceNamespace},
						},
					},
				}
				Expect(k8sClient.Create(ctx, resource)).To(Succeed())
			}
		})

		AfterEach(func() {
			// TODO(user): Cleanup logic after each test, like removing the resource instance.
			resource := &policyv1alpha1.PartnerDiscovery{}
			err := k8sClient.Get(ctx, typeNamespacedName, resource)
			Expect(err).NotTo(HaveOccurred())

			By("Cleanup the specific resource instance PartnerDiscovery")
			Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
		})
		It("should successfully reconcile the resource", func() {
			By("Reconciling the created resource")
			controllerReconciler := &PartnerDiscoveryReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			_, err := controllerReconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())

			_, err = controllerReconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())

			By("adding a finalizer and setting the initial status")
			Expect(k8sClient.Get(ctx, typeNamespacedName, partnerdiscovery)).To(Succeed())
			Expect(partnerdiscovery.Finalizers).To(ContainElement(policyv1alpha1.PartnerDiscoveryFinalizer))
			Expect(partnerdiscovery.Status.State).To(Equal(policyv1alpha1.PartnerDiscoveryStatePending))
			expectedContextID := uuid.NewSHA1(uuid.Nil, []byte(
				"test-federation"+
					strconv.FormatInt(partnerdiscovery.Spec.FederationData.InitialDate.UnixMilli(), 10)+
					"IT",
			)).String()
			Expect(partnerdiscovery.Status.PreAgreementContextId).To(Equal(expectedContextID))
			Expect(partnerdiscovery.Labels[policyv1alpha1.PartnerDiscoveryIdLabel]).To(Equal(
				"discovery-" +
					uuid.NewSHA1(uuid.Nil, []byte("test-federationIT")).String(),
			))

			originalContextID := partnerdiscovery.Status.PreAgreementContextId
			partnerdiscovery.Spec.FederationData.InitialDate = metav1.NewTime(
				partnerdiscovery.Spec.FederationData.InitialDate.Add(24 * time.Hour),
			)
			Expect(k8sClient.Update(ctx, partnerdiscovery)).To(Succeed())
			_, err = controllerReconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, typeNamespacedName, partnerdiscovery)).To(Succeed())
			Expect(partnerdiscovery.Status.PreAgreementContextId).To(Equal(originalContextID))
		})
	})
})

type partnerDiscoveryClientStub struct {
	createdLabel       string
	createdInitialDate []metav1.Time
	created            bool
	renewCalled        bool
	deleteCalled       bool
	statusSynced       bool
	statusState        policyv1alpha1.PartnerDiscoveryState
	statusBypass       policyv1alpha1.PartnerDiscoveryBypassNegotiation
	createErr          error
	renewErr           error
	deleteErr          error
	statusErr          error
}

func (s *partnerDiscoveryClientStub) CreatePartnerDiscovery(_ context.Context, discovery *policyv1alpha1.PartnerDiscovery) error {
	s.created = true
	s.createdLabel = discovery.Labels[policyv1alpha1.PartnerDiscoveryIdLabel]
	s.createdInitialDate = append(s.createdInitialDate, discovery.Spec.FederationData.InitialDate)
	return s.createErr
}

func (s *partnerDiscoveryClientStub) RenewPartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error {
	s.renewCalled = true
	return s.renewErr
}

func (s *partnerDiscoveryClientStub) DeletePartnerDiscovery(context.Context, *policyv1alpha1.PartnerDiscovery) error {
	s.deleteCalled = true
	return s.deleteErr
}

func (s *partnerDiscoveryClientStub) UpdatePartnerDiscoveryStatus(_ context.Context, discovery *policyv1alpha1.PartnerDiscovery) error {
	s.statusSynced = true
	if s.statusState != "" {
		discovery.Status.State = s.statusState
	}
	discovery.Status.BypassNegotiation = s.statusBypass
	return s.statusErr
}

func newControllerTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func newTestPartnerDiscovery(relation policyv1alpha1.PartnerDiscoveryRelation, technology policyv1alpha1.PartnerDiscoveryTechnology) *policyv1alpha1.PartnerDiscovery {
	return &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "discovery",
			Namespace:   "ns",
			Labels:      map[string]string{},
			Annotations: map[string]string{},
			Finalizers:  []string{policyv1alpha1.PartnerDiscoveryFinalizer},
		},
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType:       relation,
				TechnologyType:     technology,
				InitialDate:        metav1.NewTime(time.Now()),
				OrigOPFederationId: "federation",
				OrigOPCountryCode:  "IT",
				K8sOptions:         &policyv1alpha1.K8sOptions{Namespace: "host"},
			},
		},
	}
}

func TestGuestPartnerDiscoveryDeletionPersistsFinalizerRemoval(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	discovery := &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "guest-discovery",
			Namespace:  "guest",
			Finalizers: []string{policyv1alpha1.PartnerDiscoveryFinalizer},
		},
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType:   policyv1alpha1.PartnerDiscoveryRelationGuest,
				TechnologyType: policyv1alpha1.PartnerDiscoveryTechnologyK8s,
				InitialDate:    metav1.NewTime(time.Now()),
			},
		},
	}
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(discovery).Build()
	if err := k8sClient.Delete(ctx, discovery); err != nil {
		t.Fatal(err)
	}

	externalClient := &partnerDiscoveryClientStub{}
	reconciler := &PartnerDiscoveryReconciler{
		Client:    k8sClient,
		Scheme:    scheme,
		K8sClient: externalClient,
	}
	_, err := reconciler.Reconcile(ctx, reconcile.Request{
		NamespacedName: types.NamespacedName{Name: discovery.Name, Namespace: discovery.Namespace},
	})
	if err != nil {
		t.Fatalf("reconcile deletion: %v", err)
	}
	if !externalClient.deleteCalled {
		t.Fatal("expected remote PartnerDiscovery deletion")
	}

	updated := &policyv1alpha1.PartnerDiscovery{}
	err = k8sClient.Get(ctx, types.NamespacedName{Name: discovery.Name, Namespace: discovery.Namespace}, updated)
	if apierrors.IsNotFound(err) {
		return
	}
	if err != nil {
		t.Fatalf("get PartnerDiscovery after reconcile: %v", err)
	}
	for _, finalizer := range updated.Finalizers {
		if finalizer == policyv1alpha1.PartnerDiscoveryFinalizer {
			t.Fatal("PartnerDiscovery finalizer was not persisted as removed")
		}
	}
}

func TestGuestPartnerDiscoveryGetsResourceIDLabel(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	expectedLabel := "discovery-" +
		uuid.NewSHA1(uuid.Nil, []byte("test-federationIT")).String()
	discovery := &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{Name: "guest-discovery", Namespace: "default"},
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType:       policyv1alpha1.PartnerDiscoveryRelationGuest,
				TechnologyType:     policyv1alpha1.PartnerDiscoveryTechnologyRest,
				InitialDate:        metav1.NewTime(time.Now()),
				OrigOPFederationId: "test-federation",
				OrigOPCountryCode:  "IT",
				RestOptions: &policyv1alpha1.RestOptions{
					TokenUrl:          "https://example.test/token",
					PartnerStatusLink: "https://example.test/status",
				},
			},
		},
	}
	stub := &partnerDiscoveryClientStub{}
	reconciler := &PartnerDiscoveryReconciler{
		Client: fake.NewClientBuilder().
			WithScheme(scheme).
			WithStatusSubresource(&policyv1alpha1.PartnerDiscovery{}).
			WithObjects(discovery).
			Build(),
		Scheme:     scheme,
		RestClient: stub,
	}

	request := reconcile.Request{NamespacedName: types.NamespacedName{
		Name: discovery.Name, Namespace: discovery.Namespace,
	}}
	for range 2 {
		if _, err := reconciler.Reconcile(context.Background(), request); err != nil {
			t.Fatal(err)
		}
	}

	got := &policyv1alpha1.PartnerDiscovery{}
	if err := reconciler.Get(context.Background(), request.NamespacedName, got); err != nil {
		t.Fatal(err)
	}
	if got.Labels[policyv1alpha1.PartnerDiscoveryIdLabel] != expectedLabel {
		t.Fatalf("local label %q, want %q", got.Labels[policyv1alpha1.PartnerDiscoveryIdLabel], expectedLabel)
	}
	if stub.createdLabel != expectedLabel {
		t.Fatalf("created guest label %q, want %q", stub.createdLabel, expectedLabel)
	}
}

func TestReconcileContextExpiry(t *testing.T) {
	initialDate := metav1.NewTime(time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC))
	discovery := &policyv1alpha1.PartnerDiscovery{
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{InitialDate: initialDate},
		},
		Status: policyv1alpha1.PartnerDiscoveryStatus{
			State: policyv1alpha1.PartnerDiscoveryStateAvailable,
		},
	}

	initialRenewal := metav1.NewTime(initialDate.Add(7*24*time.Hour - time.Hour))
	initialExpiry := metav1.NewTime(initialDate.Add(7 * 24 * time.Hour))
	requeueAfter, ok := reconcileContextExpiry(discovery, initialDate.Time)
	if !ok {
		t.Fatal("initializing expiry returned false")
	}
	if !discovery.Status.ContextRenewalDate.Equal(&initialRenewal) {
		t.Fatalf("renewal date = %s, want %s", discovery.Status.ContextRenewalDate, initialRenewal)
	}
	if !discovery.Status.ContextExpiryDate.Equal(&initialExpiry) {
		t.Fatalf("expiry date = %s, want %s", discovery.Status.ContextExpiryDate, initialExpiry)
	}
	if want := initialRenewal.Sub(initialDate.Time) + time.Second; requeueAfter != want {
		t.Fatalf("requeue after = %s, want %s", requeueAfter, want)
	}

	renewalTime := initialRenewal.Add(time.Second)
	requeueAfter, ok = reconcileContextExpiry(discovery, renewalTime)
	if !ok {
		t.Fatal("waiting for a requested renewal returned false")
	}
	if !discovery.Status.ContextExpiryDate.Equal(&initialExpiry) {
		t.Fatalf("expiry date changed without a renewal request: got %s, want %s", discovery.Status.ContextExpiryDate, initialExpiry)
	}
	if !discovery.Status.ContextRenewalDate.Equal(&initialRenewal) {
		t.Fatalf("renewal date changed without a renewal request: got %s, want %s", discovery.Status.ContextRenewalDate, initialRenewal)
	}
	if want := initialExpiry.Sub(renewalTime) + time.Second; requeueAfter != want {
		t.Fatalf("requeue after renewal date = %s, want expiry delay %s", requeueAfter, want)
	}

	discovery.Annotations = map[string]string{
		policyv1alpha1.PartnerDiscoveryRenewalAnnotation: "required",
	}
	renewalRequestTime := renewalTime.Add(time.Minute)
	requeueAfter, ok = reconcileContextExpiry(discovery, renewalRequestTime)
	if !ok {
		t.Fatal("applying requested renewal returned false")
	}
	renewedExpiry := metav1.NewTime(renewalRequestTime.Add(contextLifetime))
	renewedRenewal := metav1.NewTime(renewalRequestTime.Add(contextLifetime - contextRenewalLead))
	if !discovery.Status.ContextExpiryDate.Equal(&renewedExpiry) {
		t.Fatalf("renewed expiry = %s, want %s", discovery.Status.ContextExpiryDate, renewedExpiry)
	}
	if !discovery.Status.ContextRenewalDate.Equal(&renewedRenewal) {
		t.Fatalf("renewal date = %s, want %s after requested renewal", discovery.Status.ContextRenewalDate, renewedRenewal)
	}
	if discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] != "not-required" {
		t.Fatalf("renewal annotation = %q, want not-required after requested renewal", discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation])
	}
	if want := renewedRenewal.Sub(renewalRequestTime) + time.Second; requeueAfter != want {
		t.Fatalf("requeue after renewal = %s, want %s", requeueAfter, want)
	}

	requeueAfter, ok = reconcileContextExpiry(discovery, renewedExpiry.Add(time.Second))
	if !ok {
		t.Fatal("locking expired context returned false")
	}
	if discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateLocked {
		t.Fatalf("state = %q, want %q", discovery.Status.State, policyv1alpha1.PartnerDiscoveryStateLocked)
	}
	if !discovery.Status.ContextExpiryDate.IsZero() {
		t.Fatalf("expiry date = %s, want zero after lock", discovery.Status.ContextExpiryDate)
	}
	if !discovery.Status.ContextRenewalDate.IsZero() {
		t.Fatalf("renewal date = %s, want zero after lock", discovery.Status.ContextRenewalDate)
	}
	if requeueAfter != 0 {
		t.Fatalf("requeue after lock = %s, want 0", requeueAfter)
	}
}

func TestGuestManualRenewalSendsRequestAndWaitsForHostStatus(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	discovery := &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "guest-discovery",
			Namespace:  "guest",
			Finalizers: []string{policyv1alpha1.PartnerDiscoveryFinalizer},
			Labels: map[string]string{
				policyv1alpha1.PartnerDiscoveryIdLabel: "remote-discovery",
			},
			Annotations: map[string]string{
				policyv1alpha1.PartnerDiscoveryRenewalAnnotation: "required",
			},
		},
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType:   policyv1alpha1.PartnerDiscoveryRelationGuest,
				TechnologyType: policyv1alpha1.PartnerDiscoveryTechnologyK8s,
				K8sOptions:     &policyv1alpha1.K8sOptions{Namespace: "host"},
			},
		},
		Status: policyv1alpha1.PartnerDiscoveryStatus{
			State: policyv1alpha1.PartnerDiscoveryStateLocked,
		},
	}
	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&policyv1alpha1.PartnerDiscovery{}).
		WithObjects(discovery).
		Build()
	externalClient := &partnerDiscoveryClientStub{}
	reconciler := &PartnerDiscoveryReconciler{
		Client:    k8sClient,
		Scheme:    scheme,
		K8sClient: externalClient,
	}

	request := reconcile.Request{NamespacedName: types.NamespacedName{
		Name: discovery.Name, Namespace: discovery.Namespace,
	}}
	if _, err := reconciler.Reconcile(context.Background(), request); err != nil {
		t.Fatalf("reconcile manual renewal request: %v", err)
	}
	if !externalClient.renewCalled {
		t.Fatal("expected manual renewal request to be sent to host")
	}

	got := &policyv1alpha1.PartnerDiscovery{}
	if err := k8sClient.Get(context.Background(), request.NamespacedName, got); err != nil {
		t.Fatalf("get guest PartnerDiscovery: %v", err)
	}
	if got.Status.State != policyv1alpha1.PartnerDiscoveryStateNotAvailable {
		t.Fatalf("guest state = %q, want %q", got.Status.State, policyv1alpha1.PartnerDiscoveryStateNotAvailable)
	}
	if got.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] != "required" {
		t.Fatalf("guest renewal annotation = %q, want required until host renewal is observed", got.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation])
	}
}

func TestHostManualRenewalReactivatesLockedContextWithoutChangingID(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	const contextID = "stable-context-id"
	discovery := &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "host-discovery",
			Namespace:  "host",
			Finalizers: []string{policyv1alpha1.PartnerDiscoveryFinalizer},
			Annotations: map[string]string{
				policyv1alpha1.PartnerDiscoveryRenewalAnnotation: "required",
			},
		},
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType: policyv1alpha1.PartnerDiscoveryRelationHost,
				InitialDate:  metav1.NewTime(time.Now().Add(-30 * 24 * time.Hour)),
			},
		},
		Status: policyv1alpha1.PartnerDiscoveryStatus{
			State:                 policyv1alpha1.PartnerDiscoveryStateLocked,
			PreAgreementContextId: contextID,
		},
	}
	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&policyv1alpha1.PartnerDiscovery{}).
		WithObjects(discovery).
		Build()
	reconciler := &PartnerDiscoveryReconciler{Client: k8sClient, Scheme: scheme}
	request := reconcile.Request{NamespacedName: types.NamespacedName{
		Name: discovery.Name, Namespace: discovery.Namespace,
	}}

	if _, err := reconciler.Reconcile(context.Background(), request); err != nil {
		t.Fatalf("reconcile host manual renewal: %v", err)
	}
	got := &policyv1alpha1.PartnerDiscovery{}
	if err := k8sClient.Get(context.Background(), request.NamespacedName, got); err != nil {
		t.Fatalf("get host PartnerDiscovery: %v", err)
	}
	if got.Status.State != policyv1alpha1.PartnerDiscoveryStateAvailable {
		t.Fatalf("host state = %q, want %q", got.Status.State, policyv1alpha1.PartnerDiscoveryStateAvailable)
	}
	if got.Status.PreAgreementContextId != contextID {
		t.Fatalf("context ID = %q, want unchanged %q", got.Status.PreAgreementContextId, contextID)
	}
	if got.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] != "not-required" {
		t.Fatalf("host renewal annotation = %q, want not-required", got.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation])
	}

	now := time.Now()
	wantMinExpiry := now.Add(7*24*time.Hour - time.Minute)
	wantMaxExpiry := now.Add(7*24*time.Hour + time.Minute)
	if got.Status.ContextExpiryDate.Before(&metav1.Time{Time: wantMinExpiry}) ||
		got.Status.ContextExpiryDate.After(wantMaxExpiry) {
		t.Fatalf("expiry date = %s, want about 7 days from host receipt", got.Status.ContextExpiryDate)
	}
	wantMinRenewal := now.Add(7*24*time.Hour - time.Hour - time.Minute)
	wantMaxRenewal := now.Add(7*24*time.Hour - time.Hour + time.Minute)
	if got.Status.ContextRenewalDate.Before(&metav1.Time{Time: wantMinRenewal}) ||
		got.Status.ContextRenewalDate.After(wantMaxRenewal) {
		t.Fatalf("renewal date = %s, want about 1 hour before expiry", got.Status.ContextRenewalDate)
	}
}

func TestLockedGuestPartnerDiscoveryMarksAgreementWatcherStopped(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	discovery := &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "guest-discovery",
			Namespace: "guest",
			Annotations: map[string]string{
				policyv1alpha1.PartnerDiscoveryWatcherAnnotation: "not-stopped",
			},
		},
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType: policyv1alpha1.PartnerDiscoveryRelationGuest,
				K8sOptions:   &policyv1alpha1.K8sOptions{Namespace: "host"},
			},
		},
		Status: policyv1alpha1.PartnerDiscoveryStatus{
			State:                 policyv1alpha1.PartnerDiscoveryStateLocked,
			PreAgreementContextId: "context-a",
		},
	}
	agreement := &policyv1alpha1.FederationAgreement{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "guest-agreement",
			Namespace: "guest",
			Labels: map[string]string{
				policyv1alpha1.FederationAgreementIdLabel: "remote-agreement",
			},
		},
		Spec: policyv1alpha1.FederationAgreementSpec{
			RelationType:          policyv1alpha1.FederationAgreementRelationGuest,
			PreAgreementContextId: "context-a",
		},
	}
	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(agreement).
		Build()
	reconciler := &PartnerDiscoveryReconciler{Client: k8sClient, Scheme: scheme}

	if err := reconciler.stopFederationAgreementWatchers(context.Background(), discovery); err != nil {
		t.Fatalf("stop FederationAgreement watchers: %v", err)
	}
	if got := discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation]; got != "stopped" {
		t.Fatalf("watcher annotation = %q, want stopped", got)
	}
}

func TestAvailableGuestPartnerDiscoveryRestartsWatcherAndResetsAnnotation(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	discovery := &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "guest-discovery",
			Namespace: "guest",
			Annotations: map[string]string{
				policyv1alpha1.PartnerDiscoveryWatcherAnnotation: "stopped",
			},
		},
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType: policyv1alpha1.PartnerDiscoveryRelationGuest,
				K8sOptions:   &policyv1alpha1.K8sOptions{Namespace: "host"},
			},
		},
		Status: policyv1alpha1.PartnerDiscoveryStatus{
			State:                 policyv1alpha1.PartnerDiscoveryStateAvailable,
			PreAgreementContextId: "context-a",
		},
	}
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).Build()
	reconciler := &PartnerDiscoveryReconciler{Client: k8sClient, Scheme: scheme}

	if err := reconciler.startFederationAgreementWatchers(context.Background(), discovery); err != nil {
		t.Fatalf("start FederationAgreement watchers: %v", err)
	}
	if got := discovery.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation]; got != "not-stopped" {
		t.Fatalf("watcher annotation = %q, want not-stopped after restart", got)
	}
}

func TestReconcileContextExpiryReturnsFalseWithoutInitialDate(t *testing.T) {
	discovery := &policyv1alpha1.PartnerDiscovery{
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{},
		},
	}

	if _, ok := reconcileContextExpiry(discovery, time.Now()); ok {
		t.Fatal("expected false when InitialDate is missing")
	}
}

func TestSetResourceID(t *testing.T) {
	labels := map[string]string{}
	setResourceID(labels, "key", "discovery", "federation", "IT")
	first := labels["key"]
	if !strings.HasPrefix(first, "discovery-") {
		t.Fatalf("label %q should start with the prefix", first)
	}

	setResourceID(labels, "key", "discovery", "federation", "IT")
	if labels["key"] != first {
		t.Fatalf("label changed for the same input: %q != %q", labels["key"], first)
	}

	setResourceID(labels, "key", "discovery", "federation", "DE")
	if labels["key"] == first {
		t.Fatal("label should change when the country code changes")
	}
}

func TestEnsureMetadataMaps(t *testing.T) {
	empty := &policyv1alpha1.PartnerDiscovery{}
	ensureMetadataMaps(empty)
	if empty.Annotations == nil || empty.Labels == nil {
		t.Fatal("expected nil maps to be initialized")
	}

	existing := &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Annotations: map[string]string{"a": "1"},
			Labels:      map[string]string{"l": "2"},
		},
	}
	ensureMetadataMaps(existing)
	if existing.Annotations["a"] != "1" || existing.Labels["l"] != "2" {
		t.Fatal("existing metadata must be preserved")
	}
}

func TestResourceClassificationHelpers(t *testing.T) {
	if !IsGuestResource(policyv1alpha1.PartnerDiscoveryRelationGuest) {
		t.Fatal("expected guest relation to return true")
	}
	if IsGuestResource(policyv1alpha1.PartnerDiscoveryRelationHost) {
		t.Fatal("expected host relation to return false")
	}
	if !IsRestTechnology(policyv1alpha1.PartnerDiscoveryTechnologyRest) {
		t.Fatal("expected REST technology to return true")
	}
	if IsRestTechnology(policyv1alpha1.PartnerDiscoveryTechnologyK8s) {
		t.Fatal("expected K8s technology to return false")
	}
}

func TestIsTransientError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"plain error", errors.New("boom"), false},
		{"not found", apierrors.NewNotFound(schema.GroupResource{Resource: "x"}, "n"), false},
		{"timeout", apierrors.NewTimeoutError("slow", 1), true},
		{"conflict", apierrors.NewConflict(schema.GroupResource{Resource: "x"}, "n", errors.New("c")), true},
		{"service unavailable", apierrors.NewServiceUnavailable("down"), true},
		{"deadline exceeded", context.DeadlineExceeded, true},
		{"canceled", context.Canceled, true},
		{"url error", &url.Error{Op: "Get", URL: "http://x", Err: errors.New("refused")}, true},
		{"dns error", &net.DNSError{Err: "no such host"}, true},
		{"wrapped timeout", errors.Join(errors.New("ctx"), context.DeadlineExceeded), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isTransientError(tt.err); got != tt.want {
				t.Fatalf("isTransientError() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPatchResourceMetadataPersistsOnlyChanges(t *testing.T) {
	scheme := newControllerTestScheme(t)
	discovery := &policyv1alpha1.PartnerDiscovery{ObjectMeta: metav1.ObjectMeta{Name: "d", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(discovery).Build()
	key := types.NamespacedName{Name: "d", Namespace: "ns"}

	current := &policyv1alpha1.PartnerDiscovery{}
	if err := c.Get(context.Background(), key, current); err != nil {
		t.Fatal(err)
	}
	original := current.DeepCopy()

	if err := patchResourceMetadata(context.Background(), c, current, original); err != nil {
		t.Fatalf("unchanged metadata: %v", err)
	}
	if current.ResourceVersion != original.ResourceVersion {
		t.Fatal("unchanged metadata must not be patched")
	}

	current.Labels = map[string]string{"k": "v"}
	current.Finalizers = []string{policyv1alpha1.PartnerDiscoveryFinalizer}
	if err := patchResourceMetadata(context.Background(), c, current, original); err != nil {
		t.Fatalf("changed metadata: %v", err)
	}
	stored := &policyv1alpha1.PartnerDiscovery{}
	if err := c.Get(context.Background(), key, stored); err != nil {
		t.Fatal(err)
	}
	if stored.Labels["k"] != "v" || len(stored.Finalizers) != 1 {
		t.Fatalf("metadata was not persisted: %+v", stored.ObjectMeta)
	}
}

func TestPatchResourceStatusPersistsOnlyChanges(t *testing.T) {
	scheme := newControllerTestScheme(t)
	discovery := &policyv1alpha1.PartnerDiscovery{ObjectMeta: metav1.ObjectMeta{Name: "d", Namespace: "ns"}}
	c := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&policyv1alpha1.PartnerDiscovery{}).
		WithObjects(discovery).
		Build()
	key := types.NamespacedName{Name: "d", Namespace: "ns"}

	current := &policyv1alpha1.PartnerDiscovery{}
	if err := c.Get(context.Background(), key, current); err != nil {
		t.Fatal(err)
	}
	original := current.DeepCopy()

	if err := patchResourceStatus(context.Background(), c, current, original, current.Status, original.Status); err != nil {
		t.Fatalf("unchanged status: %v", err)
	}
	if current.ResourceVersion != original.ResourceVersion {
		t.Fatal("unchanged status must not be patched")
	}

	current.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
	if err := patchResourceStatus(context.Background(), c, current, original, current.Status, original.Status); err != nil {
		t.Fatalf("changed status: %v", err)
	}
	stored := &policyv1alpha1.PartnerDiscovery{}
	if err := c.Get(context.Background(), key, stored); err != nil {
		t.Fatal(err)
	}
	if stored.Status.State != policyv1alpha1.PartnerDiscoveryStateAvailable {
		t.Fatalf("status was not persisted: %q", stored.Status.State)
	}
}

func TestPartnerDiscoveryGetExternalClient(t *testing.T) {
	k8sStub := &partnerDiscoveryClientStub{}
	restStub := &partnerDiscoveryClientStub{}
	r := &PartnerDiscoveryReconciler{K8sClient: k8sStub, RestClient: restStub}

	if got := r.getExternalClient(false); got != k8sStub {
		t.Fatal("expected K8sClient when isRest is false")
	}
	if got := r.getExternalClient(true); got != restStub {
		t.Fatal("expected RestClient when isRest is true")
	}
}

func TestDeletePartnerDiscoveryHelper(t *testing.T) {
	tests := []struct {
		name        string
		isGuest     bool
		isRest      bool
		deleteErr   error
		wantK8s     bool
		wantRest    bool
		wantErr     bool
		wantRemoved bool
	}{
		{name: "host removes only the finalizer", wantRemoved: true},
		{name: "guest K8s deletes the remote copy first", isGuest: true, wantK8s: true, wantRemoved: true},
		{name: "guest REST deletes via REST client first", isGuest: true, isRest: true, wantRest: true, wantRemoved: true},
		{name: "guest keeps finalizer when remote deletion fails", isGuest: true, deleteErr: errors.New("boom"), wantK8s: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
			k8sStub := &partnerDiscoveryClientStub{deleteErr: tt.deleteErr}
			restStub := &partnerDiscoveryClientStub{deleteErr: tt.deleteErr}
			r := &PartnerDiscoveryReconciler{K8sClient: k8sStub, RestClient: restStub}

			_, err := r.deletePartnerDiscovery(context.Background(), discovery, tt.isGuest, tt.isRest)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if k8sStub.deleteCalled != tt.wantK8s || restStub.deleteCalled != tt.wantRest {
				t.Fatalf("k8s deleted = %v, rest deleted = %v; want %v, %v", k8sStub.deleteCalled, restStub.deleteCalled, tt.wantK8s, tt.wantRest)
			}
			if removed := len(discovery.Finalizers) == 0; removed != tt.wantRemoved {
				t.Fatalf("finalizer removed = %v, want %v", removed, tt.wantRemoved)
			}
		})
	}
}

func TestInitializeGuestPartnerDiscoveryHelper(t *testing.T) {
	discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	stub := &partnerDiscoveryClientStub{}
	r := &PartnerDiscoveryReconciler{}

	if _, err := r.initializeGuestPartnerDiscovery(context.Background(), discovery, stub); err != nil {
		t.Fatal(err)
	}
	label := discovery.Labels[policyv1alpha1.PartnerDiscoveryIdLabel]
	if label == "" || stub.createdLabel != label {
		t.Fatalf("label %q must be set before remote copy is created (got %q)", label, stub.createdLabel)
	}
	if discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateNotAvailable {
		t.Fatalf("state = %q, want NOT_AVAILABLE", discovery.Status.State)
	}
	if discovery.Status.BypassNegotiation != "" {
		t.Fatalf("bypass negotiation = %q, want absent until host status is received", discovery.Status.BypassNegotiation)
	}

	withPolicy := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	withPolicy.Spec.FederationData.PolicyId = "policy01"
	if _, err := r.initializeGuestPartnerDiscovery(context.Background(), withPolicy, stub); err != nil {
		t.Fatal(err)
	}
	if withPolicy.Status.BypassNegotiation != "" {
		t.Fatalf("bypass negotiation = %q, want absent until host status is received", withPolicy.Status.BypassNegotiation)
	}

	stub.createErr = errors.New("boom")
	if _, err := r.initializeGuestPartnerDiscovery(context.Background(), discovery, stub); err == nil {
		t.Fatal("expected the remote creation error to be returned")
	}
}

func TestInitializeHostPartnerDiscoveryHelper(t *testing.T) {
	tests := []struct {
		name               string
		policyID           string
		bypass             policyv1alpha1.PartnerDiscoveryBypassNegotiation
		regions            []policyv1alpha1.Region
		wantBypass         policyv1alpha1.PartnerDiscoveryBypassNegotiation
		wantState          policyv1alpha1.PartnerDiscoveryState
		wantPreContext     bool
		wantAgreementCtxID bool
	}{
		{
			name:           "without policy and regions, bypass is denied and state is pending",
			wantBypass:     policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied,
			wantState:      policyv1alpha1.PartnerDiscoveryStatePending,
			wantPreContext: true,
		},
		{
			name:           "with policy and no regions, bypass is pending and state is pending",
			policyID:       "policy",
			wantBypass:     policyv1alpha1.PartnerDiscoveryBypassNegotiationPending,
			wantState:      policyv1alpha1.PartnerDiscoveryStatePending,
			wantPreContext: true,
		},
		{
			name:           "with regions and denied bypass, state is available",
			regions:        []policyv1alpha1.Region{{}},
			wantBypass:     policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied,
			wantState:      policyv1alpha1.PartnerDiscoveryStateAvailable,
			wantPreContext: true,
		},
		{
			name:               "accepted bypass is available with an agreement context",
			policyID:           "policy",
			bypass:             policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted,
			wantBypass:         policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted,
			wantState:          policyv1alpha1.PartnerDiscoveryStateAvailable,
			wantAgreementCtxID: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
			discovery.Spec.FederationData.PolicyId = tt.policyID
			discovery.Status.BypassNegotiation = tt.bypass
			discovery.Status.Regions = tt.regions
			r := &PartnerDiscoveryReconciler{}

			result, err := r.initializeHostPartnerDiscovery(discovery)
			if err != nil {
				t.Fatal(err)
			}
			if discovery.Labels[policyv1alpha1.PartnerDiscoveryIdLabel] == "" {
				t.Fatal("expected the resource ID label to be set")
			}
			if discovery.Status.BypassNegotiation != tt.wantBypass {
				t.Fatalf("bypass = %q, want %q", discovery.Status.BypassNegotiation, tt.wantBypass)
			}
			if discovery.Status.State != tt.wantState {
				t.Fatalf("state = %q, want %q", discovery.Status.State, tt.wantState)
			}
			if got := discovery.Status.PreAgreementContextId != ""; got != tt.wantPreContext {
				t.Fatalf("pre-agreement context set = %v, want %v", got, tt.wantPreContext)
			}
			if got := discovery.Status.AgreementContextId != ""; got != tt.wantAgreementCtxID {
				t.Fatalf("agreement context set = %v, want %v", got, tt.wantAgreementCtxID)
			}
			if result.RequeueAfter <= 0 {
				t.Fatal("expected a requeue for the context expiry")
			}
		})
	}
}

func TestInitializeHostPartnerDiscoveryWithoutInitialDateDoesNotRequeue(t *testing.T) {
	discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	discovery.Spec.FederationData.InitialDate = metav1.Time{}
	r := &PartnerDiscoveryReconciler{}

	result, err := r.initializeHostPartnerDiscovery(discovery)
	if err != nil || result.RequeueAfter != 0 {
		t.Fatalf("result = %+v, err = %v; want an empty result", result, err)
	}
}

func TestReconcileHostPartnerDiscoveryHelper(t *testing.T) {
	regions := []policyv1alpha1.Region{{}}
	tests := []struct {
		name      string
		state     policyv1alpha1.PartnerDiscoveryState
		bypass    policyv1alpha1.PartnerDiscoveryBypassNegotiation
		regions   []policyv1alpha1.Region
		wantState policyv1alpha1.PartnerDiscoveryState
	}{
		{"regions configured make pending discovery available", policyv1alpha1.PartnerDiscoveryStatePending, policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied, regions, policyv1alpha1.PartnerDiscoveryStateAvailable},
		{"no regions make available discovery pending", policyv1alpha1.PartnerDiscoveryStateAvailable, policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied, nil, policyv1alpha1.PartnerDiscoveryStatePending},
		{"accepted bypass makes pending discovery available", policyv1alpha1.PartnerDiscoveryStatePending, policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted, nil, policyv1alpha1.PartnerDiscoveryStateAvailable},
		{"locked discovery stays locked without renewal", policyv1alpha1.PartnerDiscoveryStateLocked, policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied, nil, policyv1alpha1.PartnerDiscoveryStateLocked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
			discovery.Status.State = tt.state
			discovery.Status.BypassNegotiation = tt.bypass
			discovery.Status.Regions = tt.regions
			stub := &partnerDiscoveryClientStub{}
			r := &PartnerDiscoveryReconciler{}

			if _, err := r.reconcileHostPartnerDiscovery(context.Background(), discovery, stub, false); err != nil {
				t.Fatal(err)
			}
			if discovery.Status.State != tt.wantState {
				t.Fatalf("state = %q, want %q", discovery.Status.State, tt.wantState)
			}
			if stub.statusSynced {
				t.Fatal("K8s hosts receive updates through the watcher and must not poll")
			}
		})
	}
}

func TestReconcileHostPartnerDiscoveryRestCallback(t *testing.T) {
	discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyRest)
	discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
	discovery.Status.Regions = []policyv1alpha1.Region{{}}
	stub := &partnerDiscoveryClientStub{}
	r := &PartnerDiscoveryReconciler{}

	if _, err := r.reconcileHostPartnerDiscovery(context.Background(), discovery, stub, true); err != nil {
		t.Fatal(err)
	}
	if !stub.statusSynced {
		t.Fatal("expected the REST callback to update the status")
	}

	stub.statusErr = errors.New("boom")
	if _, err := r.reconcileHostPartnerDiscovery(context.Background(), discovery, stub, true); err == nil {
		t.Fatal("expected the callback error to be returned")
	}
}

func TestReconcileGuestPartnerDiscoveryHelper(t *testing.T) {
	scheme := newControllerTestScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	r := &PartnerDiscoveryReconciler{Client: c, Scheme: scheme}

	t.Run("REST guests wait for callbacks", func(t *testing.T) {
		discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyRest)
		stub := &partnerDiscoveryClientStub{}
		if _, err := r.reconcileGuestPartnerDiscovery(context.Background(), discovery, stub, true); err != nil {
			t.Fatal(err)
		}
		if stub.statusSynced || stub.renewCalled {
			t.Fatal("REST guests must not contact the host")
		}
	})

	t.Run("locked discovery with renewal request asks the host and waits", func(t *testing.T) {
		discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateLocked
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "required"
		stub := &partnerDiscoveryClientStub{statusState: policyv1alpha1.PartnerDiscoveryStateAvailable}

		if _, err := r.reconcileGuestPartnerDiscovery(context.Background(), discovery, stub, false); err != nil {
			t.Fatal(err)
		}
		if !stub.renewCalled || stub.statusSynced {
			t.Fatalf("renewCalled = %v, statusSynced = %v; want renewal without status sync", stub.renewCalled, stub.statusSynced)
		}
		if discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateNotAvailable {
			t.Fatalf("state = %q, want NOT_AVAILABLE", discovery.Status.State)
		}
		if discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] != "required" {
			t.Fatal("the renewal request must stay until the host renews")
		}
	})

	t.Run("renewal request failure is returned", func(t *testing.T) {
		discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateLocked
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "required"
		stub := &partnerDiscoveryClientStub{renewErr: errors.New("boom")}
		if _, err := r.reconcileGuestPartnerDiscovery(context.Background(), discovery, stub, false); err == nil {
			t.Fatal("expected the renewal error")
		}
	})

	t.Run("host status is copied and the renewal annotation reset", func(t *testing.T) {
		discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateNotAvailable
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "required"
		stub := &partnerDiscoveryClientStub{
			statusState:  policyv1alpha1.PartnerDiscoveryStateAvailable,
			statusBypass: policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted,
		}

		if _, err := r.reconcileGuestPartnerDiscovery(context.Background(), discovery, stub, false); err != nil {
			t.Fatal(err)
		}
		if !stub.statusSynced || discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateAvailable {
			t.Fatalf("statusSynced = %v, state = %q", stub.statusSynced, discovery.Status.State)
		}
		if discovery.Status.BypassNegotiation != policyv1alpha1.PartnerDiscoveryBypassNegotiationAccepted {
			t.Fatalf("bypass negotiation = %q, want host value ACCEPTED", discovery.Status.BypassNegotiation)
		}
		if discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] != "not-required" {
			t.Fatal("an available discovery must reset the renewal annotation")
		}
	})

	t.Run("status sync failure is returned", func(t *testing.T) {
		discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
		stub := &partnerDiscoveryClientStub{statusErr: errors.New("boom")}
		if _, err := r.reconcileGuestPartnerDiscovery(context.Background(), discovery, stub, false); err == nil {
			t.Fatal("expected the sync error")
		}
	})
}

func TestReconcileContextExpiryLockedContext(t *testing.T) {
	newLocked := func() *policyv1alpha1.PartnerDiscovery {
		discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
		discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateLocked
		return discovery
	}

	t.Run("stays locked without a renewal request", func(t *testing.T) {
		discovery := newLocked()
		requeueAfter, ok := reconcileContextExpiry(discovery, time.Now())
		if !ok || requeueAfter != 0 || discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateLocked {
			t.Fatalf("requeue = %s, ok = %v, state = %q; want locked without requeue", requeueAfter, ok, discovery.Status.State)
		}
	})

	t.Run("is reactivated by a renewal request", func(t *testing.T) {
		discovery := newLocked()
		discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] = "required"
		now := time.Now()

		requeueAfter, ok := reconcileContextExpiry(discovery, now)
		if !ok || discovery.Status.State != policyv1alpha1.PartnerDiscoveryStateAvailable {
			t.Fatalf("ok = %v, state = %q; want available", ok, discovery.Status.State)
		}
		wantExpiry := metav1.NewTime(now.Add(contextLifetime))
		if !discovery.Status.ContextExpiryDate.Equal(&wantExpiry) {
			t.Fatalf("expiry date = %s, want %s", discovery.Status.ContextExpiryDate, wantExpiry)
		}
		if discovery.Annotations[policyv1alpha1.PartnerDiscoveryRenewalAnnotation] != "not-required" {
			t.Fatal("the renewal annotation must be reset")
		}
		if want := contextLifetime - contextRenewalLead + time.Second; requeueAfter != want {
			t.Fatalf("requeue after = %s, want %s", requeueAfter, want)
		}
	})
}

func TestGetGuestFederationAgreementHelper(t *testing.T) {
	scheme := newControllerTestScheme(t)
	newAgreement := func(name string, relation policyv1alpha1.FederationAgreementRelation, contextID string) *policyv1alpha1.FederationAgreement {
		return &policyv1alpha1.FederationAgreement{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns"},
			Spec:       policyv1alpha1.FederationAgreementSpec{RelationType: relation, PreAgreementContextId: contextID},
		}
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		newAgreement("host", policyv1alpha1.FederationAgreementRelationHost, "context-a"),
		newAgreement("other-context", policyv1alpha1.FederationAgreementRelationGuest, "context-b"),
		newAgreement("match", policyv1alpha1.FederationAgreementRelationGuest, "context-a"),
	).Build()
	r := &PartnerDiscoveryReconciler{Client: c, Scheme: scheme}
	discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)

	discovery.Status.PreAgreementContextId = "context-a"
	agreement, err := r.getGuestFederationAgreement(context.Background(), discovery)
	if err != nil || agreement == nil || agreement.Name != "match" {
		t.Fatalf("agreement = %+v, err = %v; want guest agreement of the context", agreement, err)
	}

	discovery.Status.PreAgreementContextId = "unknown"
	if agreement, err = r.getGuestFederationAgreement(context.Background(), discovery); err != nil || agreement != nil {
		t.Fatalf("agreement = %+v, err = %v; want nil without a match", agreement, err)
	}
}

func TestWatcherCoordinationSkipsUnexpectedAnnotations(t *testing.T) {
	scheme := newControllerTestScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	r := &PartnerDiscoveryReconciler{Client: c, Scheme: scheme}

	stopped := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	stopped.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "stopped"
	if err := r.stopFederationAgreementWatchers(context.Background(), stopped); err != nil {
		t.Fatal(err)
	}
	if got := stopped.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation]; got != "stopped" {
		t.Fatalf("already stopped watchers must be left alone, got %q", got)
	}

	running := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s)
	running.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation] = "not-stopped"
	if err := r.startFederationAgreementWatchers(context.Background(), running); err != nil {
		t.Fatal(err)
	}
	if got := running.Annotations[policyv1alpha1.PartnerDiscoveryWatcherAnnotation]; got != "not-stopped" {
		t.Fatalf("running watchers must be left alone, got %q", got)
	}
}

func TestPartnerDiscoveryReconcileErrorHandling(t *testing.T) {
	scheme := newControllerTestScheme(t)
	tests := []struct {
		name      string
		createErr error
		wantState policyv1alpha1.PartnerDiscoveryState
	}{
		{
			name:      "non-transient error sets state to FAILED",
			createErr: errors.New("permanent failure"),
			wantState: policyv1alpha1.PartnerDiscoveryStateFailed,
		},
		{
			name:      "transient error does not set state to FAILED",
			createErr: context.DeadlineExceeded,
			wantState: policyv1alpha1.PartnerDiscoveryStateNotAvailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discovery := newTestPartnerDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyRest)
			discovery.Labels = nil
			discovery.Annotations = nil
			c := fake.NewClientBuilder().
				WithScheme(scheme).
				WithStatusSubresource(&policyv1alpha1.PartnerDiscovery{}).
				WithObjects(discovery).
				Build()
			r := &PartnerDiscoveryReconciler{
				Client:     c,
				Scheme:     scheme,
				RestClient: &partnerDiscoveryClientStub{createErr: tt.createErr},
			}
			req := reconcile.Request{NamespacedName: types.NamespacedName{Name: discovery.Name, Namespace: discovery.Namespace}}
			if _, err := r.Reconcile(context.Background(), req); err == nil {
				t.Fatal("expected error during creation")
			}
			stored := &policyv1alpha1.PartnerDiscovery{}
			if err := c.Get(context.Background(), req.NamespacedName, stored); err != nil {
				t.Fatal(err)
			}
			if stored.Status.State != tt.wantState {
				t.Fatalf("state = %q, want %q", stored.Status.State, tt.wantState)
			}
		})
	}
}
