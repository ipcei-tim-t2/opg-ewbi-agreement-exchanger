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
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	"github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/internal/helper"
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
			By("cleaning up the PartnerDiscovery")
			resource := &policyv1alpha1.PartnerDiscovery{}
			err := k8sClient.Get(ctx, typeNamespacedName, resource)
			if err == nil {
				if len(resource.Finalizers) > 0 {
					resource.Finalizers = nil
					Expect(k8sClient.Update(ctx, resource)).To(Succeed())
				}
				Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
			} else {
				Expect(apierrors.IsNotFound(err)).To(BeTrue(), "get PartnerDiscovery: %v", err)
			}
		})
		It("should successfully reconcile the resource", func() {
			By("Reconciling the created resource")
			controllerReconciler := &PartnerDiscoveryReconciler{
				Client:                     k8sClient,
				Scheme:                     k8sClient.Scheme(),
				PartnerDiscoveryOperations: &helper.PartnerDiscoveryReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()},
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
		Scheme: scheme,
	}
	reconciler.PartnerDiscoveryOperations = &helper.PartnerDiscoveryReconciler{Client: reconciler.Client, Scheme: scheme, RestClient: stub}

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
		Client:                     k8sClient,
		Scheme:                     scheme,
		PartnerDiscoveryOperations: &helper.PartnerDiscoveryReconciler{Client: k8sClient, Scheme: scheme, K8sClient: externalClient},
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
	reconciler := &PartnerDiscoveryReconciler{Client: k8sClient, Scheme: scheme, PartnerDiscoveryOperations: &helper.PartnerDiscoveryReconciler{Client: k8sClient, Scheme: scheme}}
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
		Client:                     k8sClient,
		Scheme:                     scheme,
		PartnerDiscoveryOperations: &helper.PartnerDiscoveryReconciler{Client: k8sClient, Scheme: scheme, K8sClient: externalClient},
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
				Client:                     c,
				Scheme:                     scheme,
				PartnerDiscoveryOperations: &helper.PartnerDiscoveryReconciler{Client: c, Scheme: scheme, RestClient: &partnerDiscoveryClientStub{createErr: tt.createErr}},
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
