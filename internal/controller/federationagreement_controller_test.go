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
	"reflect"
	"testing"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	"github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/internal/helper"
)

func TestFederationAgreementInvalidNegotiationStopsReconciliation(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	agreement := newTestFederationAgreement("invalid-agreement", policyv1alpha1.FederationAgreementRelationHost, "context")
	agreement.Spec.Negotiation.Rules = []policyv1alpha1.PolicyRule{{
		ID: "invalid", Expression: "cpu.startsWith('1')",
	}}
	agreement.Status.State = policyv1alpha1.FederationAgreementStateAvailable
	agreement.Status.Negotiation = &policyv1alpha1.NegotiationStatus{
		ProposedOffer: []string{"cpu >= 1"},
	}
	discovery := newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "context")
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).
		WithStatusSubresource(agreement).WithObjects(agreement, discovery).Build()
	reconciler := &FederationAgreementReconciler{Client: k8sClient, Scheme: scheme, FederationAgreementOperations: &helper.FederationAgreementReconciler{Client: k8sClient}}
	key := types.NamespacedName{Name: agreement.Name, Namespace: agreement.Namespace}
	ctx := context.Background()
	if _, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: key}); err != nil {
		t.Fatalf("Guest rule must not be validated before Host rules exist: %v", err)
	}
	got := &policyv1alpha1.FederationAgreement{}
	if err := k8sClient.Get(ctx, key, got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Negotiation.ProposedOffer != nil || got.Status.Negotiation.State != policyv1alpha1.NegotiationStatePending {
		t.Fatal("proposal must be cleared without Host rules")
	}
	got.Status.Negotiation.Rules = []policyv1alpha1.PolicyRule{{ID: "host", Expression: "cpu >= 1"}}
	if err := k8sClient.Status().Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: key}); err == nil {
			t.Fatal("expected invalid negotiation error")
		}
		got := &policyv1alpha1.FederationAgreement{}
		if err := k8sClient.Get(ctx, key, got); err != nil {
			t.Fatal(err)
		}
		if got.Status.State != policyv1alpha1.FederationAgreementStateFailed ||
			got.Status.Negotiation.State != policyv1alpha1.NegotiationStateError ||
			got.Status.Negotiation.ProposedOffer != nil {
			t.Fatalf("invalid negotiation must not proceed: %#v", got)
		}
	}
}

func TestFederationAgreementProducesIntersectionProposal(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	agreement := newTestFederationAgreement("negotiation", policyv1alpha1.FederationAgreementRelationHost, "context")
	agreement.Labels["test"] = "value"
	agreement.Annotations = map[string]string{"test": "value"}
	agreement.Spec.Negotiation = policyv1alpha1.NegotiationSpec{
		Rules: []policyv1alpha1.PolicyRule{{ID: "guest", Expression: "cpu >= 1000"}},
	}
	agreement.Status.State = policyv1alpha1.FederationAgreementStateAvailable
	agreement.Status.Negotiation = &policyv1alpha1.NegotiationStatus{}
	discovery := newTestParentDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "context")
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(agreement).WithObjects(agreement, discovery).Build()
	r := &FederationAgreementReconciler{Client: c, Scheme: scheme, FederationAgreementOperations: &helper.FederationAgreementReconciler{Client: c}}
	key := types.NamespacedName{Name: agreement.Name, Namespace: agreement.Namespace}
	ctx := context.Background()
	reconcileOnce := func() *policyv1alpha1.FederationAgreement {
		t.Helper()
		if _, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
		got := &policyv1alpha1.FederationAgreement{}
		if err := c.Get(ctx, key, got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := reconcileOnce()
	if got.Status.Negotiation.ProposedOffer != nil || got.Status.Negotiation.State != policyv1alpha1.NegotiationStatePending {
		t.Fatal("negotiation must wait for at least one Host rule")
	}
	got.Status.Negotiation.Rules = []policyv1alpha1.PolicyRule{{ID: "host", Expression: "cpu >= 1500"}}
	if err := c.Status().Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	got = reconcileOnce()
	if got.Status.Negotiation.State != policyv1alpha1.NegotiationStateOK || !reflect.DeepEqual(got.Status.Negotiation.ProposedOffer, []string{"cpu >= 1500"}) {
		t.Fatalf("unexpected proposal: %#v", got.Status.Negotiation)
	}
	version := got.ResourceVersion
	got = reconcileOnce()
	if got.ResourceVersion != version {
		t.Fatal("repeated reconciliation must not write status")
	}
	got.Status.Negotiation.Rules[0].Expression = "cpu <= 500"
	if err := c.Status().Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	got = reconcileOnce()
	if got.Status.Negotiation.State != policyv1alpha1.NegotiationStateConflict || got.Status.Negotiation.ConflictReason == "" || got.Status.Negotiation.ProposedOffer != nil {
		t.Fatalf("expected negotiation conflict: %#v", got.Status.Negotiation)
	}
	got.Status.Negotiation.Rules[0].Expression = "cpu >= 1700"
	if err := c.Status().Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	got = reconcileOnce()
	if got.Status.Negotiation.State != policyv1alpha1.NegotiationStateOK || got.Status.Negotiation.ConflictReason != "" || !reflect.DeepEqual(got.Status.Negotiation.ProposedOffer, []string{"cpu >= 1700"}) {
		t.Fatalf("unexpected proposal after resolving conflict: %#v", got.Status.Negotiation)
	}
	got.Status.Negotiation.Rules = nil
	if err := c.Status().Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	got = reconcileOnce()
	if got.Status.Negotiation.ProposedOffer != nil || got.Status.Negotiation.State != policyv1alpha1.NegotiationStatePending || got.Status.Negotiation.ConflictReason != "" {
		t.Fatalf("removing Host rules must clear the proposal: %#v", got.Status.Negotiation)
	}
}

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
			By("cleaning up the FederationAgreement")
			agreement := &policyv1alpha1.FederationAgreement{}
			err := k8sClient.Get(ctx, typeNamespacedName, agreement)
			if err == nil {
				if len(agreement.Finalizers) > 0 {
					agreement.Finalizers = nil
					Expect(k8sClient.Update(ctx, agreement)).To(Succeed())
				}
				Expect(k8sClient.Delete(ctx, agreement)).To(Succeed())
			} else {
				Expect(apierrors.IsNotFound(err)).To(BeTrue(), "get FederationAgreement: %v", err)
			}

			By("cleaning up the parent PartnerDiscovery")
			discoveryKey := types.NamespacedName{Name: "test-discovery", Namespace: resourceNamespace}
			discovery := &policyv1alpha1.PartnerDiscovery{}
			err = k8sClient.Get(ctx, discoveryKey, discovery)
			if err == nil {
				if len(discovery.Finalizers) > 0 {
					discovery.Finalizers = nil
					Expect(k8sClient.Update(ctx, discovery)).To(Succeed())
				}
				Expect(k8sClient.Delete(ctx, discovery)).To(Succeed())
			} else {
				Expect(apierrors.IsNotFound(err)).To(BeTrue(), "get PartnerDiscovery: %v", err)
			}
		})
		It("defaults an omitted spec negotiation to an empty object", func() {
			agreement := &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": policyv1alpha1.GroupVersion.String(),
				"kind":       "FederationAgreement",
				"metadata":   map[string]any{"name": "default-negotiation", "namespace": resourceNamespace},
				"spec": map[string]any{
					"relationType":          "HOST",
					"latestVersionId":       "version-a",
					"preAgreementContextId": "default-context",
				},
			}}
			Expect(k8sClient.Create(ctx, agreement)).To(Succeed())
			DeferCleanup(func() {
				Expect(k8sClient.Delete(ctx, agreement)).To(Succeed())
			})
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "default-negotiation", Namespace: resourceNamespace}, agreement)).To(Succeed())
			negotiation, found, err := unstructured.NestedMap(agreement.Object, "spec", "negotiation")
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeTrue())
			Expect(negotiation).To(BeEmpty())
		})
		It("should successfully reconcile the resource", func() {
			By("Reconciling the created resource")
			controllerReconciler := &FederationAgreementReconciler{
				Client:                        k8sClient,
				Scheme:                        k8sClient.Scheme(),
				FederationAgreementOperations: &helper.FederationAgreementReconciler{Client: k8sClient},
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
			Expect(k8sClient.Get(ctx, typeNamespacedName, federationagreement)).To(Succeed())
			Expect(federationagreement.Finalizers).To(ContainElement(policyv1alpha1.FederationAgreementFinalizer))
			Expect(federationagreement.Status.State).To(Equal(policyv1alpha1.FederationAgreementStateAvailable))
			Expect(federationagreement.Labels[policyv1alpha1.FederationAgreementIdLabel]).To(Equal(
				"agreement-" + uuid.NewSHA1(uuid.Nil, []byte("test-federationIT")).String(),
			))
		})
		It("persists the negotiation proposal in status", func() {
			reconciler := &FederationAgreementReconciler{
				Client:                        k8sClient,
				Scheme:                        k8sClient.Scheme(),
				FederationAgreementOperations: &helper.FederationAgreementReconciler{Client: k8sClient},
			}
			request := reconcile.Request{NamespacedName: typeNamespacedName}
			for range 2 {
				_, err := reconciler.Reconcile(ctx, request)
				Expect(err).NotTo(HaveOccurred())
			}
			agreement := &policyv1alpha1.FederationAgreement{}
			Expect(k8sClient.Get(ctx, typeNamespacedName, agreement)).To(Succeed())
			agreement.Spec.Negotiation = policyv1alpha1.NegotiationSpec{
				Rules: []policyv1alpha1.PolicyRule{{ID: "guest", Target: policyv1alpha1.PartnerDiscoveryRelationGuest, Expression: "cpu >= 1000"}},
			}
			Expect(k8sClient.Update(ctx, agreement)).To(Succeed())
			agreement.Status.Negotiation = &policyv1alpha1.NegotiationStatus{
				Rules: []policyv1alpha1.PolicyRule{{ID: "host", Target: policyv1alpha1.PartnerDiscoveryRelationHost, Expression: "cpu >= 1500"}},
			}
			Expect(k8sClient.Status().Update(ctx, agreement)).To(Succeed())

			_, err := reconciler.Reconcile(ctx, request)
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, typeNamespacedName, agreement)).To(Succeed())
			Expect(agreement.Status.Negotiation.ProposedOffer).To(Equal([]string{"cpu >= 1500"}))
			Expect(agreement.Spec.Negotiation.Rules).To(HaveLen(1))
			Expect(agreement.Status.Negotiation.Rules).To(HaveLen(1))

			_, err = reconciler.Reconcile(ctx, request)
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Get(ctx, typeNamespacedName, agreement)).To(Succeed())
			Expect(agreement.Status.Negotiation.ProposedOffer).To(Equal([]string{"cpu >= 1500"}))
		})
	})
})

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
			reconciler := &FederationAgreementReconciler{Client: k8sClient, Scheme: scheme, FederationAgreementOperations: &helper.FederationAgreementReconciler{Client: k8sClient}}
			request := reconcile.Request{NamespacedName: types.NamespacedName{
				Name: agreement.Name, Namespace: agreement.Namespace,
			}}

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
			if len(got.Finalizers) != 0 {
				t.Fatalf("validation must run before adding a finalizer: %v", got.Finalizers)
			}
		})
	}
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
	r := &FederationAgreementReconciler{Client: c, Scheme: scheme, FederationAgreementOperations: &helper.FederationAgreementReconciler{Client: c}}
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
	r := &FederationAgreementReconciler{Client: c, Scheme: scheme, FederationAgreementOperations: &helper.FederationAgreementReconciler{Client: c}}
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
