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

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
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
			if err != nil && errors.IsNotFound(err) {
				discovery := &policyv1alpha1.ResourceDiscovery{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-discovery",
						Namespace: resourceNamespace,
					},
					Spec: policyv1alpha1.ResourceDiscoverySpec{
						FederationData: &policyv1alpha1.FederationData{
							RelationType:       policyv1alpha1.ResourceDiscoveryRelationHost,
							TechnologyType:     policyv1alpha1.ResourceDiscoveryTechnologyK8s,
							InitialDate:        metav1.Now(),
							OrigOPFederationId: "test-federation",
							OrigOPCountryCode:  "IT",
							K8sOptions:         &policyv1alpha1.K8sOptions{Namespace: resourceNamespace},
						},
					},
				}
				Expect(k8sClient.Create(ctx, discovery)).To(Succeed())
				discovery.Status = policyv1alpha1.ResourceDiscoveryStatus{
					LatestVersionId:       "version-a",
					PreAgreementContextId: "context-a",
					State:                 policyv1alpha1.ResourceDiscoveryStateAvailable,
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
			_, err := getResourceDiscovery(ctx, k8sClient,
				policyv1alpha1.ResourceDiscoveryRelationHost, "version-a", "wrong-context", resourceNamespace)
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
			discovery := &policyv1alpha1.ResourceDiscovery{}
			err := k8sClient.Get(ctx, types.NamespacedName{Name: "test-discovery", Namespace: resourceNamespace}, discovery)
			if err == nil {
				Expect(k8sClient.Delete(ctx, discovery)).To(Succeed())
			}
		})
	})
})
