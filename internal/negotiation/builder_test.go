package negotiation

import (
	"strings"
	"testing"

	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
)

func TestBuildNegotiationProposal(t *testing.T) {
	tests := []struct {
		name     string
		guest    []string
		host     []string
		status   policyv1alpha1.NegotiationState
		contains []string
		conflict string
	}{
		{"stronger bound", []string{`cpu >= 500`}, []string{`cpu >= 1000`}, policyv1alpha1.NegotiationStateOK, []string{`cpu >= 1000`}, ""},
		{"reverse comparison", []string{`500 <= cpu`}, []string{`cpu <= 4000`}, policyv1alpha1.NegotiationStateOK, []string{`500 <= cpu`, `cpu <= 4000`}, ""},
		{"contradictory bounds", []string{`cpu >= 500`}, []string{`cpu <= 400`}, policyv1alpha1.NegotiationStateConflict, nil, "ConflictContradiction"},
		{"strict bound", []string{`cpu > 4`}, []string{`cpu <= 4`}, policyv1alpha1.NegotiationStateConflict, nil, "ConflictContradiction"},
		{"incompatible equality", []string{`tier == "gold"`}, []string{`tier == "silver"`}, policyv1alpha1.NegotiationStateConflict, nil, "ConflictContradiction"},
		{"presence", []string{`has(object.spec)`}, []string{`!has(object.spec)`}, policyv1alpha1.NegotiationStateConflict, nil, "ConflictContradiction"},
		{"membership", []string{`"gpu" in object.spec.features`}, []string{`!("gpu" in object.spec.features)`}, policyv1alpha1.NegotiationStateConflict, nil, "ConflictContradiction"},
		{"different memberships", []string{`"gpu" in object.spec.features`}, []string{`"ssd" in object.spec.features`}, policyv1alpha1.NegotiationStateOK, []string{`"gpu" in object.spec.features`, `"ssd" in object.spec.features`}, ""},
		{"conjunction", []string{`cpu >= 2 && cpu <= 8`}, []string{`cpu >= 4`}, policyv1alpha1.NegotiationStateOK, []string{`cpu >= 4`, `cpu <= 8`}, ""},
		{"nested field", []string{`object.spec.cpu >= 2`}, []string{`object.spec.cpu <= 3`}, policyv1alpha1.NegotiationStateOK, []string{`object.spec.cpu >= 2`, `object.spec.cpu <= 3`}, ""},
		{"duplicate", []string{`cpu >= 2`, `cpu >= 2`}, []string{`cpu <= 5`}, policyv1alpha1.NegotiationStateOK, []string{`cpu >= 2`, `cpu <= 5`}, ""},
		{"host only", nil, []string{`cpu >= 2`}, policyv1alpha1.NegotiationStateOK, []string{`cpu >= 2`}, ""},
		{"guest only", []string{`cpu >= 2`}, nil, policyv1alpha1.NegotiationStateOK, []string{`cpu >= 2`}, ""},
		{"intra-partner contradiction", []string{`cpu >= 5`, `cpu <= 4`}, []string{`cpu >= 1`}, policyv1alpha1.NegotiationStateError, nil, "INTRA_PARTNER_CONFLICT"},
		{"logical OR unsupported", []string{`cpu <= 2 || cpu >= 8`}, []string{`cpu >= 1`}, policyv1alpha1.NegotiationStateError, nil, "UNMERGEABLE"},
		{"unknown function", []string{`cpu.startsWith("1")`}, []string{`cpu >= 1`}, policyv1alpha1.NegotiationStateError, nil, "UNMERGEABLE"},
		{"unguarded oldObject", []string{`oldObject.spec.cpu >= 2`}, []string{`cpu >= 1`}, policyv1alpha1.NegotiationStateError, nil, "UNMERGEABLE"},
		{"guarded oldObject", []string{`cpu >= 1`}, []string{`oldObject != null && oldObject.spec.cpu >= 2`}, policyv1alpha1.NegotiationStateError, nil, "UNMERGEABLE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildNegotiationProposal(tt.guest, tt.host)
			if got.Status != tt.status {
				t.Fatalf("status = %s, conflicts = %+v; want %s", got.Status, got.Conflicts, tt.status)
			}
			if got.Status != policyv1alpha1.NegotiationStateOK && len(got.ProposedOffer) != 0 {
				t.Fatalf("non-OK result has proposed offer %#v", got.ProposedOffer)
			}
			if got.Status == policyv1alpha1.NegotiationStateOK && len(got.Conflicts) != 0 {
				t.Fatalf("successful intersection reported conflicts: %+v", got.Conflicts)
			}
			expression := strings.Join(got.ProposedOffer, " && ")
			for _, text := range tt.contains {
				if !strings.Contains(expression, text) {
					t.Errorf("expression %q does not contain %q", expression, text)
				}
			}
			if tt.conflict != "" && (len(got.Conflicts) == 0 || got.Conflicts[0].Kind != tt.conflict) {
				t.Fatalf("conflicts = %+v, want %s", got.Conflicts, tt.conflict)
			}
		})
	}
}

func TestBuildNegotiationProposalInequalities(t *testing.T) {
	tests := []struct {
		name      string
		guest     []string
		host      []string
		status    policyv1alpha1.NegotiationState
		wantAtoms int
	}{
		{"multiple exclusions", []string{`tier != "gold"`}, []string{`tier != "silver"`}, policyv1alpha1.NegotiationStateOK, 2},
		{"duplicate exclusion", []string{`tier != "gold"`}, []string{`"gold" != tier`}, policyv1alpha1.NegotiationStateOK, 1},
		{"equality excluded", []string{`tier == "gold"`}, []string{`tier != "gold"`}, policyv1alpha1.NegotiationStateConflict, 0},
		{"other equality", []string{`tier == "gold"`}, []string{`tier != "silver"`}, policyv1alpha1.NegotiationStateOK, 2},
		{"numeric excluded", []string{`cpu == 1`}, []string{`cpu != 1`}, policyv1alpha1.NegotiationStateConflict, 0},
		{"numeric bound", []string{`cpu >= 1`}, []string{`cpu != 2`}, policyv1alpha1.NegotiationStateOK, 2},
		{"excluded single value", []string{`cpu >= 2`, `cpu != 2`}, []string{`cpu <= 2`}, policyv1alpha1.NegotiationStateConflict, 0},
		{"null exclusion conflict", []string{`object != null`}, []string{`object == null`}, policyv1alpha1.NegotiationStateConflict, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildNegotiationProposal(tt.guest, tt.host)
			if got.Status != tt.status || len(got.ProposedOffer) != tt.wantAtoms {
				t.Fatalf("got %+v, want status %s and %d atoms", got, tt.status, tt.wantAtoms)
			}
			if got.Status != policyv1alpha1.NegotiationStateOK && len(got.ProposedOffer) != 0 {
				t.Fatalf("conflicting result has proposed offer %#v", got.ProposedOffer)
			}
		})
	}
}

func TestParseConstraintsUsesAtomTypes(t *testing.T) {
	atoms, err := parseConstraints([]string{`cpu >= 500 && has(object.spec) && "gpu" in object.spec.features && tier != "silver"`})
	if err != nil {
		t.Fatalf("parseConstraints() error = %v", err)
	}
	wantTypes := []AtomType{AtomGreaterEqual, AtomHas, AtomIn, AtomNotEquals}
	if len(atoms) != len(wantTypes) {
		t.Fatalf("got %d atoms, want %d", len(atoms), len(wantTypes))
	}
	for i, want := range wantTypes {
		if atoms[i].Type != want {
			t.Errorf("atom %d type = %q, want %q", i, atoms[i].Type, want)
		}
	}
}

func TestParseConstraintsRejectsUnsupportedCEL(t *testing.T) {
	for _, expression := range []string{
		`cpu >`, `1 + 2`, `cpu > memory`,
		`items.all(x, x > 0)`, `cpu.matches(".*")`,
		`quantity(cpu).compareTo(quantity("500m")) >= 0`,
		`quantity(cpu).isGreaterThan(quantity("1"))`,
	} {
		t.Run(expression, func(t *testing.T) {
			if _, err := parseConstraints([]string{expression}); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestParseConstraintsRejectsOldObject(t *testing.T) {
	for _, expression := range []string{
		`oldObject == null`,
		`null != oldObject`,
		`oldObject.spec.cpu >= 2`,
		`oldObject != null && oldObject.spec.cpu >= 2`,
		`has(oldObject.spec)`,
		`!has(oldObject.spec)`,
		`"gpu" in oldObject.features`,
		`!("gpu" in oldObject.features)`,
	} {
		t.Run(expression, func(t *testing.T) {
			_, err := parseConstraints([]string{`cpu >= 1`, expression})
			if err == nil || !strings.Contains(err.Error(), "expression 2: oldObject is unsupported") {
				t.Fatalf("got error %v; want indexed oldObject rejection", err)
			}
		})
	}
}

func TestParseConstraintsAllowsOldObjectInOtherNamesAndStrings(t *testing.T) {
	for _, expression := range []string{
		`oldObjectVersion == 1`,
		`object.oldObject == "oldObject"`,
		`label == "oldObject.spec"`,
	} {
		t.Run(expression, func(t *testing.T) {
			if _, err := parseConstraints([]string{expression}); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
