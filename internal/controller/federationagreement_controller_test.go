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
	"testing"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
)

var _ = Describe("FederationAgreement Controller", func() {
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
		federationagreement := &policyv1alpha1.FederationAgreement{}

		BeforeEach(func() {
			By("creating the custom resource for the Kind FederationAgreement")
			err := k8sClient.Get(ctx, typeNamespacedName, federationagreement)
			if err != nil && apierrors.IsNotFound(err) {
				discovery := &policyv1alpha1.PartnerDiscovery{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-discovery",
						Namespace: resourceNamespace,
					},
					Spec: policyv1alpha1.PartnerDiscoverySpec{
						FederationData: &policyv1alpha1.FederationData{
							RelationType:       policyv1alpha1.PartnerDiscoveryRelationHost,
							TechnologyType:     policyv1alpha1.PartnerDiscoveryTechnologyK8s,
							InitialDate:        metav1.Now(),
							OrigOPFederationId: "test-federation",
							OrigOPCountryCode:  "IT",
							K8sOptions:         &policyv1alpha1.K8sOptions{Namespace: resourceNamespace},
						},
					},
				}
				Expect(k8sClient.Create(ctx, discovery)).To(Succeed())
				discovery.Status = policyv1alpha1.PartnerDiscoveryStatus{
					LatestVersionId:       "version-a",
					PreAgreementContextId: "context-a",
					State:                 policyv1alpha1.PartnerDiscoveryStateAvailable,
					BypassNegotiation:     policyv1alpha1.PartnerDiscoveryBypassNegotiationDenied,
				}
				Expect(k8sClient.Status().Update(ctx, discovery)).To(Succeed())

				resource := &policyv1alpha1.FederationAgreement{
					ObjectMeta: metav1.ObjectMeta{
						Name:      resourceName,
						Namespace: resourceNamespace,
					},
					Spec: policyv1alpha1.FederationAgreementSpec{
						RelationType:          policyv1alpha1.FederationAgreementRelationHost,
						LatestVersionId:       "version-a",
						PreAgreementContextId: "context-a",
					},
				}
				Expect(k8sClient.Create(ctx, resource)).To(Succeed())
			}
		})

		AfterEach(func() {
			// TODO(user): Cleanup logic after each test, like removing the resource instance.
			resource := &policyv1alpha1.FederationAgreement{}
			err := k8sClient.Get(ctx, typeNamespacedName, resource)
			Expect(err).NotTo(HaveOccurred())

			By("Cleanup the specific resource instance FederationAgreement")
			Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
		})
		It("should successfully reconcile the resource", func() {
			_, err := getPartnerDiscovery(ctx, k8sClient,
				policyv1alpha1.FederationAgreementRelationHost, "version-a", "wrong-context", resourceNamespace)
			Expect(err).To(HaveOccurred())

			By("Reconciling the created resource")
			controllerReconciler := &FederationAgreementReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			_, err = controllerReconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())

			_, err = controllerReconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: typeNamespacedName,
			})
			Expect(err).NotTo(HaveOccurred())

			By("adding a finalizer and setting the initial status")
			Expect(k8sClient.Get(ctx, typeNamespacedName, federationagreement)).To(Succeed())
			Expect(federationagreement.Finalizers).To(ContainElement(policyv1alpha1.FederationAgreementFinalizer))
			Expect(federationagreement.Status.State).To(Equal(policyv1alpha1.FederationAgreementStateAvailable))
			Expect(federationagreement.Labels[policyv1alpha1.FederationAgreementIdLabel]).To(Equal(
				"agreement-" + uuid.NewSHA1(uuid.Nil, []byte("test-federationIT")).String(),
			))
		})
		AfterEach(func() {
			discovery := &policyv1alpha1.PartnerDiscovery{}
			err := k8sClient.Get(ctx, types.NamespacedName{Name: "test-discovery", Namespace: resourceNamespace}, discovery)
			if err == nil {
				Expect(k8sClient.Delete(ctx, discovery)).To(Succeed())
			}
		})
	})
})

func TestFederationAgreementRejectsDuplicateContextForHostAndGuest(t *testing.T) {
	tests := []struct {
		name         string
		relation     policyv1alpha1.FederationAgreementRelation
		existingRole policyv1alpha1.FederationAgreementRelation
	}{
		{
			name:         "host",
			relation:     policyv1alpha1.FederationAgreementRelationHost,
			existingRole: policyv1alpha1.FederationAgreementRelationGuest,
		},
		{
			name:         "guest",
			relation:     policyv1alpha1.FederationAgreementRelationGuest,
			existingRole: policyv1alpha1.FederationAgreementRelationHost,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := policyv1alpha1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}

			agreement := &policyv1alpha1.FederationAgreement{
				ObjectMeta: metav1.ObjectMeta{Name: "new-agreement", Namespace: "default"},
				Spec: policyv1alpha1.FederationAgreementSpec{
					RelationType:          tt.relation,
					LatestVersionId:       "version-a",
					PreAgreementContextId: "context-a",
				},
			}
			existing := &policyv1alpha1.FederationAgreement{
				ObjectMeta: metav1.ObjectMeta{Name: "existing-agreement", Namespace: "default"},
				Spec: policyv1alpha1.FederationAgreementSpec{
					RelationType:          tt.existingRole,
					LatestVersionId:       "version-a",
					PreAgreementContextId: "context-a",
				},
			}
			k8sClient := fake.NewClientBuilder().
				WithScheme(scheme).
				WithStatusSubresource(&policyv1alpha1.FederationAgreement{}).
				WithObjects(agreement, existing).
				Build()
			reconciler := &FederationAgreementReconciler{Client: k8sClient, Scheme: scheme}
			request := reconcile.Request{NamespacedName: types.NamespacedName{
				Name: agreement.Name, Namespace: agreement.Namespace,
			}}

			if _, err := reconciler.Reconcile(context.Background(), request); err != nil {
				t.Fatalf("reconcile to add finalizer: %v", err)
			}
			if _, err := reconciler.Reconcile(context.Background(), request); err == nil {
				t.Fatal("expected duplicate context ID to stop reconciliation")
			}

			got := &policyv1alpha1.FederationAgreement{}
			if err := k8sClient.Get(context.Background(), request.NamespacedName, got); err != nil {
				t.Fatalf("get FederationAgreement: %v", err)
			}
			if got.Status.State != policyv1alpha1.FederationAgreementStateFailed {
				t.Fatalf("state = %q, want %q", got.Status.State, policyv1alpha1.FederationAgreementStateFailed)
			}
		})
	}
}

type federationAgreementMockClient struct {
	created      bool
	deleted      bool
	statusSynced bool
	createErr    error
	deleteErr    error
	statusErr    error
}

func (m *federationAgreementMockClient) CreateFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error {
	m.created = true
	return m.createErr
}

func (m *federationAgreementMockClient) DeleteFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error {
	m.deleted = true
	return m.deleteErr
}

func (m *federationAgreementMockClient) UpdateFederationAgreementStatus(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error {
	m.statusSynced = true
	return m.statusErr
}

func newTestFederationAgreement(name string, relation policyv1alpha1.FederationAgreementRelation, contextID string) *policyv1alpha1.FederationAgreement {
	return &policyv1alpha1.FederationAgreement{
		ObjectMeta: metav1.ObjectMeta{
			Name:       name,
			Namespace:  "ns",
			Labels:     map[string]string{},
			Finalizers: []string{policyv1alpha1.FederationAgreementFinalizer},
		},
		Spec: policyv1alpha1.FederationAgreementSpec{
			RelationType:          relation,
			LatestVersionId:       "v1",
			PreAgreementContextId: contextID,
		},
	}
}

func newTestParentDiscovery(relation policyv1alpha1.PartnerDiscoveryRelation, technology policyv1alpha1.PartnerDiscoveryTechnology, contextID string) *policyv1alpha1.PartnerDiscovery {
	discovery := newTestPartnerDiscovery(relation, technology)
	discovery.Name = "parent-" + string(relation)
	discovery.Status.LatestVersionId = "v1"
	discovery.Status.PreAgreementContextId = contextID
	discovery.Status.State = policyv1alpha1.PartnerDiscoveryStateAvailable
	return discovery
}

func TestFederationAgreementGetExternalClient(t *testing.T) {
	k8sStub := &federationAgreementMockClient{}
	restStub := &federationAgreementMockClient{}
	r := &FederationAgreementReconciler{K8sClient: k8sStub, RestClient: restStub}

	if got := r.getExternalClient(false); got != k8sStub {
		t.Fatal("expected K8sClient when isRest is false")
	}
	if got := r.getExternalClient(true); got != restStub {
		t.Fatal("expected RestClient when isRest is true")
	}
}

func TestGetPartnerDiscoveryHelper(t *testing.T) {
	scheme := newControllerTestScheme(t)
	withoutFederationData := &policyv1alpha1.PartnerDiscovery{ObjectMeta: metav1.ObjectMeta{Name: "empty", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		withoutFederationData,
		newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "context-a"),
		newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "context-a"),
	).Build()

	tests := []struct {
		name     string
		relation policyv1alpha1.FederationAgreementRelation
		version  string
		context  string
		wantName string
	}{
		{"host agreement finds the host discovery", policyv1alpha1.FederationAgreementRelationHost, "v1", "context-a", "parent-HOST"},
		{"guest agreement finds the guest discovery", policyv1alpha1.FederationAgreementRelationGuest, "v1", "context-a", "parent-GUEST"},
		{"unknown context is not found", policyv1alpha1.FederationAgreementRelationHost, "v1", "other", ""},
		{"unknown version is not found", policyv1alpha1.FederationAgreementRelationHost, "v2", "context-a", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getPartnerDiscovery(context.Background(), c, tt.relation, tt.version, tt.context, "ns")
			if tt.wantName == "" {
				if err == nil {
					t.Fatalf("expected an error, got %v", got)
				}
				return
			}
			if err != nil || got.Name != tt.wantName {
				t.Fatalf("discovery = %v, err = %v; want %s", got, err, tt.wantName)
			}
		})
	}
}

func TestEnforceUniquePreAgreementContextHelper(t *testing.T) {
	scheme := newControllerTestScheme(t)
	first := newTestFederationAgreement("first", policyv1alpha1.FederationAgreementRelationHost, "context-1")
	duplicate := newTestFederationAgreement("duplicate", policyv1alpha1.FederationAgreementRelationGuest, "context-1")
	unique := newTestFederationAgreement("unique", policyv1alpha1.FederationAgreementRelationHost, "context-2")
	otherNamespace := newTestFederationAgreement("other", policyv1alpha1.FederationAgreementRelationHost, "context-3")
	otherNamespace.Namespace = "elsewhere"
	sameContextOtherNamespace := newTestFederationAgreement("same", policyv1alpha1.FederationAgreementRelationHost, "context-3")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(first, duplicate, unique, otherNamespace, sameContextOtherNamespace).Build()

	if err := enforceUniquePreAgreementContext(context.Background(), c, first); err == nil {
		t.Fatal("expected a duplicate context to be rejected")
	}
	if err := enforceUniquePreAgreementContext(context.Background(), c, unique); err != nil {
		t.Fatalf("unique context rejected: %v", err)
	}
	if err := enforceUniquePreAgreementContext(context.Background(), c, sameContextOtherNamespace); err != nil {
		t.Fatalf("a context used in another namespace must be accepted: %v", err)
	}
}

func TestDeleteFederationAgreementHelper(t *testing.T) {
	scheme := newControllerTestScheme(t)
	tests := []struct {
		name         string
		isGuest      bool
		technology   policyv1alpha1.PartnerDiscoveryTechnology
		withParent   bool
		deleteErr    error
		wantK8s      bool
		wantRest     bool
		wantErr      bool
		wantFinalize bool
	}{
		{name: "host removes only the finalizer", wantFinalize: true},
		{name: "guest on K8s deletes through the K8s client", isGuest: true, technology: policyv1alpha1.PartnerDiscoveryTechnologyK8s, withParent: true, wantK8s: true, wantFinalize: true},
		{name: "guest on REST deletes through the REST client", isGuest: true, technology: policyv1alpha1.PartnerDiscoveryTechnologyRest, withParent: true, wantRest: true, wantFinalize: true},
		{name: "guest without parent discovery keeps the finalizer", isGuest: true, wantErr: true},
		{name: "guest keeps finalizer when remote deletion fails", isGuest: true, technology: policyv1alpha1.PartnerDiscoveryTechnologyK8s, withParent: true, deleteErr: errors.New("boom"), wantK8s: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			builder := fake.NewClientBuilder().WithScheme(scheme)
			if tt.withParent {
				builder = builder.WithObjects(newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, tt.technology, "context-a"))
			}
			agreement := newTestFederationAgreement("agreement", policyv1alpha1.FederationAgreementRelationHost, "context-a")
			if tt.isGuest {
				agreement.Spec.RelationType = policyv1alpha1.FederationAgreementRelationGuest
			}
			k8sStub := &federationAgreementMockClient{deleteErr: tt.deleteErr}
			restStub := &federationAgreementMockClient{deleteErr: tt.deleteErr}
			r := &FederationAgreementReconciler{
				Client:     builder.Build(),
				Scheme:     scheme,
				K8sClient:  k8sStub,
				RestClient: restStub,
			}

			_, err := r.deleteFederationAgreement(context.Background(), agreement, tt.isGuest)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if k8sStub.deleted != tt.wantK8s || restStub.deleted != tt.wantRest {
				t.Fatalf("k8s deleted = %v, rest deleted = %v; want %v, %v", k8sStub.deleted, restStub.deleted, tt.wantK8s, tt.wantRest)
			}
			if removed := len(agreement.Finalizers) == 0; removed != tt.wantFinalize {
				t.Fatalf("finalizer removed = %v, want %v", removed, tt.wantFinalize)
			}
		})
	}
}

func TestInitializeHostFederationAgreementHelper(t *testing.T) {
	agreement := newTestFederationAgreement("agreement", policyv1alpha1.FederationAgreementRelationHost, "context-a")
	discovery := newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "context-a")
	r := &FederationAgreementReconciler{}

	if _, err := r.initializeHostFederationAgreement(agreement, discovery); err != nil {
		t.Fatal(err)
	}
	if agreement.Labels[policyv1alpha1.FederationAgreementIdLabel] == "" {
		t.Fatal("expected the resource ID label to be set")
	}
	if agreement.Status.State != policyv1alpha1.FederationAgreementStateAvailable {
		t.Fatalf("state = %q, want AVAILABLE", agreement.Status.State)
	}
}

func TestInitializeGuestFederationAgreementHelper(t *testing.T) {
	agreement := newTestFederationAgreement("agreement", policyv1alpha1.FederationAgreementRelationGuest, "context-a")
	discovery := newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "context-a")
	stub := &federationAgreementMockClient{}
	r := &FederationAgreementReconciler{}

	if _, err := r.initializeGuestFederationAgreement(context.Background(), agreement, discovery, stub); err != nil {
		t.Fatal(err)
	}
	if !stub.created {
		t.Fatal("expected the remote copy to be created")
	}
	if agreement.Labels[policyv1alpha1.FederationAgreementIdLabel] == "" {
		t.Fatal("expected the resource ID label to be set")
	}
	if agreement.Status.State != policyv1alpha1.FederationAgreementStateNotAvailable {
		t.Fatalf("state = %q, want NOT_AVAILABLE", agreement.Status.State)
	}

	stub.createErr = errors.New("boom")
	if _, err := r.initializeGuestFederationAgreement(context.Background(), agreement, discovery, stub); err == nil {
		t.Fatal("expected the remote creation error to be returned")
	}
}

func TestReconcileHostFederationAgreementHelper(t *testing.T) {
	agreement := newTestFederationAgreement("agreement", policyv1alpha1.FederationAgreementRelationHost, "context-a")
	discovery := newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "context-a")
	r := &FederationAgreementReconciler{}

	t.Run("K8s hosts rely on the remote watcher", func(t *testing.T) {
		stub := &federationAgreementMockClient{}
		if _, err := r.reconcileHostFederationAgreement(context.Background(), agreement, discovery, stub, false); err != nil {
			t.Fatal(err)
		}
		if stub.statusSynced {
			t.Fatal("K8s hosts must not poll the remote status")
		}
	})

	t.Run("REST hosts update the status through the callback", func(t *testing.T) {
		stub := &federationAgreementMockClient{}
		if _, err := r.reconcileHostFederationAgreement(context.Background(), agreement, discovery, stub, true); err != nil {
			t.Fatal(err)
		}
		if !stub.statusSynced {
			t.Fatal("expected the REST callback to update the status")
		}
		stub.statusErr = errors.New("boom")
		if _, err := r.reconcileHostFederationAgreement(context.Background(), agreement, discovery, stub, true); err == nil {
			t.Fatal("expected the callback error to be returned")
		}
	})
}

func TestReconcileGuestFederationAgreementHelper(t *testing.T) {
	agreement := newTestFederationAgreement("agreement", policyv1alpha1.FederationAgreementRelationGuest, "context-a")
	discovery := newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "context-a")
	r := &FederationAgreementReconciler{}

	t.Run("REST guests wait for callbacks", func(t *testing.T) {
		stub := &federationAgreementMockClient{}
		if _, err := r.reconcileGuestFederationAgreement(context.Background(), agreement, discovery, stub, true); err != nil {
			t.Fatal(err)
		}
		if stub.statusSynced {
			t.Fatal("REST guests must not contact the host")
		}
	})

	t.Run("K8s guests read the status from the host", func(t *testing.T) {
		stub := &federationAgreementMockClient{}
		if _, err := r.reconcileGuestFederationAgreement(context.Background(), agreement, discovery, stub, false); err != nil {
			t.Fatal(err)
		}
		if !stub.statusSynced {
			t.Fatal("expected the host status to be synchronized")
		}
		stub.statusErr = errors.New("boom")
		if _, err := r.reconcileGuestFederationAgreement(context.Background(), agreement, discovery, stub, false); err == nil {
			t.Fatal("expected the sync error to be returned")
		}
	})
}

func TestFederationAgreementReconcileWaitsForAvailablePartnerDiscovery(t *testing.T) {
	scheme := newControllerTestScheme(t)
	discovery := newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "context-a")
	discovery.Status.State = policyv1alpha1.PartnerDiscoveryStatePending
	agreement := newTestFederationAgreement("agreement", policyv1alpha1.FederationAgreementRelationHost, "context-a")
	c := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&policyv1alpha1.FederationAgreement{}).
		WithObjects(discovery, agreement).
		Build()
	r := &FederationAgreementReconciler{Client: c, Scheme: scheme}
	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: agreement.Name, Namespace: agreement.Namespace}}

	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatalf("unexpected error while waiting for PartnerDiscovery: %v", err)
	}
	stored := &policyv1alpha1.FederationAgreement{}
	if err := c.Get(context.Background(), req.NamespacedName, stored); err != nil {
		t.Fatal(err)
	}
	if stored.Status.State != "" {
		t.Fatalf("state = %q, want empty while PartnerDiscovery is not AVAILABLE", stored.Status.State)
	}
}

func TestFederationAgreementReconcileFailsWithoutExternalClient(t *testing.T) {
	scheme := newControllerTestScheme(t)
	discovery := newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyRest, "context-a")
	agreement := newTestFederationAgreement("agreement", policyv1alpha1.FederationAgreementRelationGuest, "context-a")
	c := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&policyv1alpha1.FederationAgreement{}).
		WithObjects(discovery, agreement).
		Build()
	r := &FederationAgreementReconciler{Client: c, Scheme: scheme}
	req := reconcile.Request{NamespacedName: types.NamespacedName{Name: agreement.Name, Namespace: agreement.Namespace}}

	if _, err := r.Reconcile(context.Background(), req); err == nil {
		t.Fatal("expected error when REST client is nil")
	}
	stored := &policyv1alpha1.FederationAgreement{}
	if err := c.Get(context.Background(), req.NamespacedName, stored); err != nil {
		t.Fatal(err)
	}
	if stored.Status.State != policyv1alpha1.FederationAgreementStateFailed {
		t.Fatalf("state = %q, want FAILED", stored.Status.State)
	}
}
