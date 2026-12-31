package negotiation

import (
	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
)

// ProposalResult contains the proposed offer only when negotiation succeeds.
type ProposalResult struct {
	Status        policyv1alpha1.NegotiationState
	ProposedOffer []string
	Conflicts     []Conflict
}

// BuildNegotiationProposal combines Guest and Host rules and reports contradictions.
// Each partner's rules form a conjunction.
func BuildNegotiationProposal(guestExpressions, hostExpressions []string) ProposalResult {
	// Parsing and type-checking are intentionally kept separate for the two
	// partners: an error must not hide whether it belongs to Guest or Host.
	// Keep the two sources separate so only cross-partner contradictions are CONFLICT.
	guestAtoms, err := parseConstraints(guestExpressions)
	if err != nil {
		return ProposalResult{Status: policyv1alpha1.NegotiationStateError, Conflicts: []Conflict{{Kind: "UNMERGEABLE", Description: err.Error()}}}
	}
	hostAtoms, err := parseConstraints(hostExpressions)
	if err != nil {
		return ProposalResult{Status: policyv1alpha1.NegotiationStateError, Conflicts: []Conflict{{Kind: "UNMERGEABLE", Description: err.Error()}}}
	}

	guestConstraints := make([]Atom, 0, len(guestAtoms))
	for _, atom := range guestAtoms {
		// A contradiction detected while building one partner's set is
		// intra-partner validation, not a disagreement between partners.
		updated, conflict, err := intersectConstraintSet(guestConstraints, atom)
		if err != nil {
			return ProposalResult{Status: policyv1alpha1.NegotiationStateError, Conflicts: []Conflict{{Kind: "UNMERGEABLE", Description: err.Error()}}}
		}
		if conflict != nil {
			// A partner's own contradictory rules are invalid, not a negotiation conflict.
			conflict.Kind = "INTRA_PARTNER_CONFLICT"
			return ProposalResult{Status: policyv1alpha1.NegotiationStateError, Conflicts: []Conflict{*conflict}}
		}
		guestConstraints = updated
	}

	hostConstraints := make([]Atom, 0, len(hostAtoms))
	for _, atom := range hostAtoms {
		updated, conflict, err := intersectConstraintSet(hostConstraints, atom)
		if err != nil {
			return ProposalResult{Status: policyv1alpha1.NegotiationStateError, Conflicts: []Conflict{{Kind: "UNMERGEABLE", Description: err.Error()}}}
		}
		if conflict != nil {
			conflict.Kind = "INTRA_PARTNER_CONFLICT"
			return ProposalResult{Status: policyv1alpha1.NegotiationStateError, Conflicts: []Conflict{*conflict}}
		}
		hostConstraints = updated
	}

	atoms := append([]Atom(nil), guestConstraints...)
	// Only after each partner is internally consistent, intersect Host and Guest.
	// A result here represents a real cross-partner negotiation conflict.
	for _, atom := range hostConstraints {
		updated, conflict, err := intersectConstraintSet(atoms, atom)
		if err != nil {
			return ProposalResult{Status: policyv1alpha1.NegotiationStateError, Conflicts: []Conflict{{Kind: "UNMERGEABLE", Description: err.Error()}}}
		}
		if conflict != nil {
			return ProposalResult{Status: policyv1alpha1.NegotiationStateConflict, Conflicts: []Conflict{*conflict}}
		}
		atoms = updated
	}

	proposedOffer := make([]string, 0, len(atoms))
	for _, atom := range atoms {
		proposedOffer = append(proposedOffer, atom.RawExpr)
	}
	return ProposalResult{Status: policyv1alpha1.NegotiationStateOK, ProposedOffer: proposedOffer}
}
