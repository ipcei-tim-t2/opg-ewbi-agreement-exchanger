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
	"reflect"
	"strings"
	"testing"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestBuildNegotiationProposal(t *testing.T) {
	guest := []policyv1alpha1.PolicyRule{
		{ID: "cpuMin", Expression: `500 <= cpu`},
		{ID: "cpuMax", Expression: `cpu <= 4000`},
		{ID: "network", Expression: `network.bandwidth >= 1.5`},
		{ID: "tier", Expression: `tier == "gold"`},
		{ID: "zones", Expression: `zones == ["a", "b"]`},
	}
	host := []policyv1alpha1.PolicyRule{
		{ID: "cpuMin", Expression: `cpu >= 1000`},
		{ID: "cpuMax", Expression: `cpu <= 3500`},
		{ID: "network", Expression: `network.bandwidth <= 5`},
		{ID: "tier", Expression: `tier == "gold"`},
	}
	rules, err := parseNegotiationRules(guest, host)
	if err != nil {
		t.Fatal(err)
	}
	proposal, reason := buildNegotiationProposal(rules)
	want := []string{`cpu >= 1000`, `cpu <= 3500`, `network.bandwidth >= 1.5`, `network.bandwidth <= 5`, `tier == "gold"`, `zones == ["a", "b"]`}
	if reason != "" || !reflect.DeepEqual(proposal, want) {
		t.Fatalf("proposal=%v reason=%q, want %v", proposal, reason, want)
	}
}

func TestBuildNegotiationProposalOpenAndUnbounded(t *testing.T) {
	tests := []struct {
		name, guest, host string
		want              []string
	}{
		{"open minimum", `cpu > 0`, `cpu <= 4`, []string{`cpu > 0`, `cpu <= 4`}},
		{"unbounded minimum", `cpu <= 5`, `cpu <= 4`, []string{`cpu <= 4`}},
		{"equality simplifies bounds", `cpu >= 5`, `cpu == 5`, []string{`cpu == 5`}},
		{"strict bound wins", `cpu >= 5`, `cpu > 5`, []string{`cpu > 5`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules, err := parseNegotiationRules(
				[]policyv1alpha1.PolicyRule{{ID: "guest", Expression: tt.guest}},
				[]policyv1alpha1.PolicyRule{{ID: "host", Expression: tt.host}},
			)
			if err != nil {
				t.Fatal(err)
			}
			proposal, reason := buildNegotiationProposal(rules)
			if reason != "" || !reflect.DeepEqual(proposal, tt.want) {
				t.Fatalf("proposal=%v reason=%q, want %v", proposal, reason, tt.want)
			}
		})
	}
}

func TestBuildNegotiationProposalEqualityReplacesBothBounds(t *testing.T) {
	rules, err := parseNegotiationRules(
		[]policyv1alpha1.PolicyRule{
			{ID: "min", Expression: `cpu >= 2`},
			{ID: "max", Expression: `cpu <= 5`},
		},
		[]policyv1alpha1.PolicyRule{{ID: "equal", Expression: `cpu == 3`}},
	)
	if err != nil {
		t.Fatal(err)
	}
	proposal, reason := buildNegotiationProposal(rules)
	if reason != "" || !reflect.DeepEqual(proposal, []string{`cpu == 3`}) {
		t.Fatalf("proposal=%v reason=%q", proposal, reason)
	}
}

func TestBuildNegotiationProposalConflict(t *testing.T) {
	tests := []struct {
		name, guest, host string
	}{
		{"disjoint", `cpu >= 5`, `cpu <= 4`},
		{"exclusive endpoint", `cpu > 4`, `cpu <= 4`},
		{"string mismatch", `tier == "gold"`, `tier == "silver"`},
		{"array mismatch", `zones == ["a"]`, `zones == ["b"]`},
		{"overlapping path", `network == "private"`, `network.cpu >= 1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules, err := parseNegotiationRules(
				[]policyv1alpha1.PolicyRule{{ID: "guest", Expression: tt.guest}},
				[]policyv1alpha1.PolicyRule{{ID: "host", Expression: tt.host}},
			)
			if err != nil {
				t.Fatal(err)
			}
			proposal, reason := buildNegotiationProposal(rules)
			if reason == "" || proposal != nil {
				t.Fatalf("proposal=%v reason=%q", proposal, reason)
			}
		})
	}
}

func TestUpdateNegotiationProposalRejectsConcurrentStatusUpdate(t *testing.T) {
	ctx := context.Background()
	agreement := &policyv1alpha1.FederationAgreement{
		ObjectMeta: metav1.ObjectMeta{Name: "negotiation", Namespace: "default"},
		Spec: policyv1alpha1.FederationAgreementSpec{Negotiation: policyv1alpha1.NegotiationSpec{
			Rules: []policyv1alpha1.PolicyRule{{ID: "guest", Expression: "cpu >= 1"}},
		}},
		Status: policyv1alpha1.FederationAgreementStatus{Negotiation: &policyv1alpha1.NegotiationStatus{
			Rules: []policyv1alpha1.PolicyRule{{ID: "host", Expression: "cpu >= 2"}},
		}},
	}
	c := fake.NewClientBuilder().WithScheme(newFederationAgreementTestScheme(t)).
		WithStatusSubresource(agreement).WithObjects(agreement).Build()
	key := types.NamespacedName{Name: agreement.Name, Namespace: agreement.Namespace}
	stale := &policyv1alpha1.FederationAgreement{}
	if err := c.Get(ctx, key, stale); err != nil {
		t.Fatal(err)
	}
	original := stale.DeepCopy()
	concurrent := stale.DeepCopy()
	concurrent.Status.Negotiation.Rules[0].Expression = "cpu >= 3"
	if err := c.Status().Update(ctx, concurrent); err != nil {
		t.Fatal(err)
	}
	err := (&FederationAgreementReconciler{Client: c}).updateNegotiationProposal(ctx, stale, original)
	if !apierrors.IsConflict(err) || stale.Status.Negotiation.ProposedOffer != nil {
		t.Fatalf("expected conflict and restored status, got err=%v status=%#v", err, stale.Status.Negotiation)
	}
	if err := c.Get(ctx, key, concurrent); err != nil {
		t.Fatal(err)
	}
	if concurrent.Status.Negotiation.Rules[0].Expression != "cpu >= 3" || concurrent.Status.Negotiation.ProposedOffer != nil {
		t.Fatalf("concurrent update was overwritten: %#v", concurrent.Status.Negotiation)
	}
}

func TestUpdateNegotiationProposalWithHostRulesOnly(t *testing.T) {
	ctx := context.Background()
	agreement := &policyv1alpha1.FederationAgreement{
		ObjectMeta: metav1.ObjectMeta{Name: "host-only", Namespace: "default"},
		Status: policyv1alpha1.FederationAgreementStatus{Negotiation: &policyv1alpha1.NegotiationStatus{
			Rules: []policyv1alpha1.PolicyRule{{ID: "host", Expression: "cpu >= 2"}},
		}},
	}
	c := fake.NewClientBuilder().WithScheme(newFederationAgreementTestScheme(t)).
		WithStatusSubresource(agreement).WithObjects(agreement).Build()
	stored := &policyv1alpha1.FederationAgreement{}
	if err := c.Get(ctx, types.NamespacedName{Name: agreement.Name, Namespace: agreement.Namespace}, stored); err != nil {
		t.Fatal(err)
	}
	if err := (&FederationAgreementReconciler{Client: c}).updateNegotiationProposal(ctx, stored, stored.DeepCopy()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stored.Status.Negotiation.ProposedOffer, []string{"cpu >= 2"}) {
		t.Fatalf("unexpected proposal: %#v", stored.Status.Negotiation)
	}
}

func TestValidateNegotiationExpressions(t *testing.T) {
	tests := []struct {
		name    string
		guest   string
		host    string
		wantErr string
	}{
		{name: "valid", guest: `cpu > 0`, host: `sla == "gold"`},
		{name: "valid reversed comparison", guest: `1 <= network.bandwidth`},
		{name: "valid array equality", guest: `zones == ["a", "b"]`},
		{name: "guest syntax", guest: `cpu >`, wantErr: `Guest rule "guest"`},
		{name: "non boolean expression", guest: `1 + 2`, wantErr: `Guest rule "guest"`},
		{name: "host syntax", guest: `cpu >= 0`, host: `cpu.`, wantErr: `Host rule "host"`},
		{name: "field compared to field", guest: `cpu > memory`, wantErr: `Guest rule "guest"`},
		{name: "conjunction", guest: `cpu >= 1 && cpu <= 2`, wantErr: `Guest rule "guest"`},
		{name: "disjunction", guest: `cpu >= 1 || cpu <= 2`, wantErr: `Guest rule "guest"`},
		{name: "host conjunction", guest: `cpu >= 0`, host: `cpu >= 1 && cpu <= 2`, wantErr: `Host rule "host"`},
		{name: "unsupported operator", guest: `cpu != 1`, wantErr: `Guest rule "guest"`},
		{name: "non numeric ordering", guest: `sla > "gold"`, wantErr: `Guest rule "guest"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			guestRules := []policyv1alpha1.PolicyRule{
				{ID: "guest", Target: policyv1alpha1.PartnerDiscoveryRelationGuest, Expression: tt.guest},
			}
			var hostRules []policyv1alpha1.PolicyRule
			if tt.host != "" {
				hostRules = []policyv1alpha1.PolicyRule{
					{ID: "host", Target: policyv1alpha1.PartnerDiscoveryRelationHost, Expression: tt.host},
				}
			}
			err := (&FederationAgreementReconciler{}).validateNegotiationExpressions(guestRules, hostRules)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("validation error %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseNegotiationRulesRejectsUnsupportedExpressions(t *testing.T) {
	for _, expression := range []string{`cpu > memory`, `cpu >= 1 && cpu <= 2`, `cpu >= 1 || cpu <= 2`, `1 + 2`} {
		t.Run(expression, func(t *testing.T) {
			_, err := parseNegotiationRules([]policyv1alpha1.PolicyRule{{ID: "guest", Expression: expression}}, nil)
			if err == nil {
				t.Fatal("expected unsupported expression error")
			}
		})
	}
}

type federationAgreementTestClient struct {
	createErr, deleteErr, statusErr error
	created, deleted, statusSynced  bool
}

func (c *federationAgreementTestClient) CreateFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error {
	c.created = true
	return c.createErr
}

func (c *federationAgreementTestClient) DeleteFederationAgreement(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error {
	c.deleted = true
	return c.deleteErr
}

func (c *federationAgreementTestClient) UpdateFederationAgreementStatus(context.Context, *policyv1alpha1.FederationAgreement, *policyv1alpha1.PartnerDiscovery) error {
	c.statusSynced = true
	return c.statusErr
}

func newFederationAgreementTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := policyv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func newFederationAgreementTestDiscovery(relation policyv1alpha1.PartnerDiscoveryRelation, technology policyv1alpha1.PartnerDiscoveryTechnology, contextID string) *policyv1alpha1.PartnerDiscovery {
	return &policyv1alpha1.PartnerDiscovery{
		ObjectMeta: metav1.ObjectMeta{Name: "discovery-" + string(relation), Namespace: "ns", Labels: map[string]string{}},
		Spec: policyv1alpha1.PartnerDiscoverySpec{
			FederationData: &policyv1alpha1.FederationData{
				RelationType: relation, TechnologyType: technology, OrigOPFederationId: "federation",
				OrigOPCountryCode: "IT", K8sOptions: &policyv1alpha1.K8sOptions{Namespace: "remote"},
			},
		},
		Status: policyv1alpha1.PartnerDiscoveryStatus{
			LatestVersionId: "v1", PreAgreementContextId: contextID,
		},
	}
}

func newFederationAgreementTestAgreement(name string, relation policyv1alpha1.FederationAgreementRelation, contextID string) *policyv1alpha1.FederationAgreement {
	return &policyv1alpha1.FederationAgreement{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns", Finalizers: []string{policyv1alpha1.FederationAgreementFinalizer}, Labels: map[string]string{}},
		Spec: policyv1alpha1.FederationAgreementSpec{
			RelationType: relation, LatestVersionId: "v1", PreAgreementContextId: contextID,
		},
	}
}

func TestFederationAgreementClientSelection(t *testing.T) {
	k8sClient, restClient := &federationAgreementTestClient{}, &federationAgreementTestClient{}
	r := &FederationAgreementReconciler{K8sClient: k8sClient, RestClient: restClient}
	if got := r.GetExternalClient(false); got != k8sClient {
		t.Fatal("expected K8s client")
	}
	if got := r.GetExternalClient(true); got != restClient {
		t.Fatal("expected REST client")
	}
}

func TestGetPartnerDiscovery(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(newFederationAgreementTestScheme(t)).WithObjects(
		newFederationAgreementTestDiscovery(policyv1alpha1.PartnerDiscoveryRelationHost, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "host-context"),
		newFederationAgreementTestDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "guest-context"),
	).Build()

	r := &FederationAgreementReconciler{Client: c}
	discovery, err := r.GetPartnerDiscovery(context.Background(), policyv1alpha1.FederationAgreementRelationGuest, "v1", "guest-context", "ns")
	if err != nil || discovery.Spec.FederationData.RelationType != policyv1alpha1.PartnerDiscoveryRelationGuest {
		t.Fatalf("discovery = %v, err = %v", discovery, err)
	}
	if _, err := r.GetPartnerDiscovery(context.Background(), policyv1alpha1.FederationAgreementRelationGuest, "wrong-version", "guest-context", "ns"); err == nil {
		t.Fatal("expected an error for an unmatched discovery")
	}
}

func TestValidateUniquePreAgreementContext(t *testing.T) {
	first := newFederationAgreementTestAgreement("first", policyv1alpha1.FederationAgreementRelationHost, "shared")
	duplicate := newFederationAgreementTestAgreement("duplicate", policyv1alpha1.FederationAgreementRelationGuest, "shared")
	unique := newFederationAgreementTestAgreement("unique", policyv1alpha1.FederationAgreementRelationHost, "unique")
	c := fake.NewClientBuilder().WithScheme(newFederationAgreementTestScheme(t)).WithObjects(first, duplicate, unique).Build()

	r := &FederationAgreementReconciler{Client: c}
	if err := r.validateUniquePreAgreementContext(context.Background(), first); err == nil {
		t.Fatal("expected duplicate context to be rejected")
	}
	if err := r.validateUniquePreAgreementContext(context.Background(), unique); err != nil {
		t.Fatalf("unique context rejected: %v", err)
	}
}

func TestValidateFederationAgreement(t *testing.T) {
	first := newFederationAgreementTestAgreement("first", policyv1alpha1.FederationAgreementRelationHost, "shared")
	duplicate := newFederationAgreementTestAgreement("duplicate", policyv1alpha1.FederationAgreementRelationGuest, "shared")
	unique := newFederationAgreementTestAgreement("unique", policyv1alpha1.FederationAgreementRelationHost, "unique")
	c := fake.NewClientBuilder().WithScheme(newFederationAgreementTestScheme(t)).WithObjects(first, duplicate, unique).Build()
	r := &FederationAgreementReconciler{Client: c}

	if err := r.ValidateFederationAgreement(context.Background(), unique); err != nil {
		t.Fatalf("valid agreement rejected: %v", err)
	}
	if err := r.ValidateFederationAgreement(context.Background(), first); err == nil || !strings.Contains(err.Error(), "pre-agreement context") {
		t.Fatalf("expected duplicate context error, got %v", err)
	}
	unique.Spec.Negotiation = policyv1alpha1.NegotiationSpec{
		Rules: []policyv1alpha1.PolicyRule{{ID: "invalid", Expression: "cpu >"}},
	}
	if err := r.ValidateFederationAgreement(context.Background(), unique); err == nil || !strings.Contains(err.Error(), "negotiation expressions") {
		t.Fatalf("expected negotiation expression error, got %v", err)
	}
}

func TestDeleteFederationAgreement(t *testing.T) {
	scheme := newFederationAgreementTestScheme(t)
	parent := newFederationAgreementTestDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyRest, "ctx")
	parent.Status.LatestVersionId = "v1"
	agreement := newFederationAgreementTestAgreement("agreement", policyv1alpha1.FederationAgreementRelationGuest, "ctx")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(parent).Build()
	k8sClient, restClient := &federationAgreementTestClient{}, &federationAgreementTestClient{}
	r := &FederationAgreementReconciler{Client: c, K8sClient: k8sClient, RestClient: restClient}

	if _, err := r.DeleteFederationAgreement(context.Background(), agreement, true); err != nil {
		t.Fatal(err)
	}
	if k8sClient.deleted || !restClient.deleted || len(agreement.Finalizers) != 0 {
		t.Fatalf("deleted (k8s, rest) = (%v, %v), finalizers = %v", k8sClient.deleted, restClient.deleted, agreement.Finalizers)
	}

	agreement = newFederationAgreementTestAgreement("agreement", policyv1alpha1.FederationAgreementRelationHost, "ctx")
	_, err := r.DeleteFederationAgreement(context.Background(), agreement, false)
	if err != nil || len(agreement.Finalizers) != 0 {
		t.Fatalf("host deletion: err = %v, finalizers = %v", err, agreement.Finalizers)
	}

	restClient.deleteErr = errors.New("delete failed")
	agreement = newFederationAgreementTestAgreement("agreement", policyv1alpha1.FederationAgreementRelationGuest, "ctx")
	if _, err := r.DeleteFederationAgreement(context.Background(), agreement, true); err == nil {
		t.Fatal("expected remote delete error")
	}
	if len(agreement.Finalizers) == 0 {
		t.Fatal("finalizer must remain after remote delete failure")
	}
}

func TestInitializeAndReconcileFederationAgreement(t *testing.T) {
	r := &FederationAgreementReconciler{}
	discovery := newFederationAgreementTestDiscovery(policyv1alpha1.PartnerDiscoveryRelationGuest, policyv1alpha1.PartnerDiscoveryTechnologyK8s, "ctx")
	agreement := newFederationAgreementTestAgreement("agreement", policyv1alpha1.FederationAgreementRelationGuest, "ctx")
	client := &federationAgreementTestClient{}

	if _, err := r.InitializeGuestFederationAgreement(context.Background(), agreement, discovery, client); err != nil {
		t.Fatal(err)
	}
	if !client.created || agreement.Status.State != policyv1alpha1.FederationAgreementStateNotAvailable {
		t.Fatalf("created = %v, state = %q", client.created, agreement.Status.State)
	}
	client.createErr = errors.New("create failed")
	if _, err := r.InitializeGuestFederationAgreement(context.Background(), agreement, discovery, client); err == nil {
		t.Fatal("expected create error")
	}

	host := newFederationAgreementTestAgreement("host", policyv1alpha1.FederationAgreementRelationHost, "ctx")
	if _, err := r.InitializeHostFederationAgreement(host, discovery); err != nil || host.Status.State != policyv1alpha1.FederationAgreementStateAvailable {
		t.Fatalf("host state = %q, err = %v", host.Status.State, err)
	}

	client = &federationAgreementTestClient{}
	if _, err := r.ReconcileHostFederationAgreement(context.Background(), host, host.DeepCopy(), discovery, client, false); err != nil || client.statusSynced {
		t.Fatalf("K8s host: statusSynced = %v, err = %v", client.statusSynced, err)
	}
	if _, err := r.ReconcileHostFederationAgreement(context.Background(), host, host.DeepCopy(), discovery, client, true); err != nil || !client.statusSynced {
		t.Fatalf("REST host: statusSynced = %v, err = %v", client.statusSynced, err)
	}

	client = &federationAgreementTestClient{}
	if _, err := r.ReconcileGuestFederationAgreement(context.Background(), agreement, discovery, client, true); err != nil || client.statusSynced {
		t.Fatalf("REST guest: statusSynced = %v, err = %v", client.statusSynced, err)
	}
	if _, err := r.ReconcileGuestFederationAgreement(context.Background(), agreement, discovery, client, false); err != nil || !client.statusSynced {
		t.Fatalf("K8s guest: statusSynced = %v, err = %v", client.statusSynced, err)
	}
	client.statusErr = errors.New("status failed")
	if _, err := r.ReconcileGuestFederationAgreement(context.Background(), agreement, discovery, client, false); err == nil {
		t.Fatal("expected status sync error")
	}
}
