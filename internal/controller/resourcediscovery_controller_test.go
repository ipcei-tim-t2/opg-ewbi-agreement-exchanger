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
	"testing"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
)

var _ = Describe("ResourceDiscovery Controller", func() {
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
		resourcediscovery := &policyv1alpha1.ResourceDiscovery{}

		BeforeEach(func() {
			By("creating the custom resource for the Kind ResourceDiscovery")
			err := k8sClient.Get(ctx, typeNamespacedName, resourcediscovery)
			if err != nil && errors.IsNotFound(err) {
				resource := &policyv1alpha1.ResourceDiscovery{
					ObjectMeta: metav1.ObjectMeta{
						Name:      resourceName,
						Namespace: resourceNamespace,
					},
					Spec: policyv1alpha1.ResourceDiscoverySpec{
						FederationData: &policyv1alpha1.FederationData{
							RelationType:       policyv1alpha1.ResourceDiscoveryRelationHost,
							TechnologyType:     policyv1alpha1.ResourceDiscoveryTechnologyK8s,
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
			resource := &policyv1alpha1.ResourceDiscovery{}
			err := k8sClient.Get(ctx, typeNamespacedName, resource)
			Expect(err).NotTo(HaveOccurred())

			By("Cleanup the specific resource instance ResourceDiscovery")
			Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
		})
		It("should successfully reconcile the resource", func() {
			By("Reconciling the created resource")
			controllerReconciler := &ResourceDiscoveryReconciler{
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
			Expect(k8sClient.Get(ctx, typeNamespacedName, resourcediscovery)).To(Succeed())
			Expect(resourcediscovery.Finalizers).To(ContainElement(policyv1alpha1.ResourceDiscoveryFinalizer))
			Expect(resourcediscovery.Status.State).To(Equal(policyv1alpha1.ResourceDiscoveryStateAvailable))
			Expect(resourcediscovery.Labels[policyv1alpha1.ResourceDiscoveryIdLabel]).To(Equal(
				"discovery-" +
					uuid.NewSHA1(uuid.Nil, []byte("test-federationIT")).String(),
			))
		})
	})
})

type resourceDiscoveryClientStub struct {
	createdLabel string
	deleteCalled bool
}

func (s *resourceDiscoveryClientStub) CreateResourceDiscovery(_ context.Context, discovery *policyv1alpha1.ResourceDiscovery) error {
	s.createdLabel = discovery.Labels[policyv1alpha1.ResourceDiscoveryIdLabel]
	return nil
}

func (s *resourceDiscoveryClientStub) DeleteResourceDiscovery(context.Context, *policyv1alpha1.ResourceDiscovery) error {
	s.deleteCalled = true
	return nil
}

func (*resourceDiscoveryClientStub) UpdateResourceDiscoveryStatus(context.Context, *policyv1alpha1.ResourceDiscovery) error {
	return nil
}

func TestGuestResourceDiscoveryDeletionPersistsFinalizerRemoval(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	discovery := &policyv1alpha1.ResourceDiscovery{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "guest-discovery",
			Namespace:  "guest",
			Finalizers: []string{policyv1alpha1.ResourceDiscoveryFinalizer},
		},
		Spec: policyv1alpha1.ResourceDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType:   policyv1alpha1.ResourceDiscoveryRelationGuest,
				TechnologyType: policyv1alpha1.ResourceDiscoveryTechnologyK8s,
			},
		},
	}
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(discovery).Build()
	if err := k8sClient.Delete(ctx, discovery); err != nil {
		t.Fatal(err)
	}

	externalClient := &resourceDiscoveryClientStub{}
	reconciler := &ResourceDiscoveryReconciler{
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
		t.Fatal("expected remote ResourceDiscovery deletion")
	}

	updated := &policyv1alpha1.ResourceDiscovery{}
	err = k8sClient.Get(ctx, types.NamespacedName{Name: discovery.Name, Namespace: discovery.Namespace}, updated)
	if errors.IsNotFound(err) {
		return
	}
	if err != nil {
		t.Fatalf("get ResourceDiscovery after reconcile: %v", err)
	}
	for _, finalizer := range updated.Finalizers {
		if finalizer == policyv1alpha1.ResourceDiscoveryFinalizer {
			t.Fatal("ResourceDiscovery finalizer was not persisted as removed")
		}
	}
}

func TestGuestResourceDiscoveryGetsResourceIDLabel(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	expectedLabel := "discovery-" +
		uuid.NewSHA1(uuid.Nil, []byte("test-federationIT")).String()
	discovery := &policyv1alpha1.ResourceDiscovery{
		ObjectMeta: metav1.ObjectMeta{Name: "guest-discovery", Namespace: "default"},
		Spec: policyv1alpha1.ResourceDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType:       policyv1alpha1.ResourceDiscoveryRelationGuest,
				TechnologyType:     policyv1alpha1.ResourceDiscoveryTechnologyRest,
				OrigOPFederationId: "test-federation",
				OrigOPCountryCode:  "IT",
				RestOptions: &policyv1alpha1.RestOptions{
					TokenUrl:          "https://example.test/token",
					PartnerStatusLink: "https://example.test/status",
				},
			},
		},
	}
	stub := &resourceDiscoveryClientStub{}
	reconciler := &ResourceDiscoveryReconciler{
		Client: fake.NewClientBuilder().
			WithScheme(scheme).
			WithStatusSubresource(&policyv1alpha1.ResourceDiscovery{}).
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

	got := &policyv1alpha1.ResourceDiscovery{}
	if err := reconciler.Get(context.Background(), request.NamespacedName, got); err != nil {
		t.Fatal(err)
	}
	if got.Labels[policyv1alpha1.ResourceDiscoveryIdLabel] != expectedLabel {
		t.Fatalf("local label %q, want %q", got.Labels[policyv1alpha1.ResourceDiscoveryIdLabel], expectedLabel)
	}
	if stub.createdLabel != expectedLabel {
		t.Fatalf("created guest label %q, want %q", stub.createdLabel, expectedLabel)
	}
}
