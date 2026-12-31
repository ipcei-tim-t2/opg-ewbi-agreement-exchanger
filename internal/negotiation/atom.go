package negotiation

import "fmt"

// AtomType identifies the semantic operation represented by an Atom.
// Keeping this independent of CEL operator names makes the negotiation model
// easier to extend with constraint types that do not come directly from CEL.
type AtomType string

const (
	AtomEquals       AtomType = "equals"
	AtomNotEquals    AtomType = "not_equals"
	AtomLess         AtomType = "less"
	AtomLessEqual    AtomType = "less_equal"
	AtomGreater      AtomType = "greater"
	AtomGreaterEqual AtomType = "greater_equal"
	AtomIn           AtomType = "in"
	AtomNotIn        AtomType = "not_in"
	AtomHas          AtomType = "has"
	AtomNotHas       AtomType = "not_has"
)

// Atom is a supported field constraint. RawExpr is retained for diagnostics
// and for the CEL expression returned in a successful proposed offer.
type Atom struct {
	Path    string
	Value   any
	RawExpr string
	Type    AtomType
}

// Key derives the identity of a constraint. Membership constraints include
// their value so that different allowed or excluded values remain separate.
func (a Atom) Key() string {
	switch a.Type {
	case AtomHas, AtomNotHas:
		return "presence:" + a.Path
	case AtomIn, AtomNotIn:
		return fmt.Sprintf("in:%s:%#v", a.Path, a.Value)
	default:
		return "field:" + a.Path
	}
}
