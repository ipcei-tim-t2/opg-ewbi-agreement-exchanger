package negotiation

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/google/cel-go/common/types"
)

// Conflict describes either an impossible conjunction or an unmergeable result.
type Conflict struct {
	Key         string
	Kind        string
	LeftExpr    string
	RightExpr   string
	Description string
}

// intersectConstraintSet adds a constraint and simplifies compatible ones
// without mutating the input slice. The loop keeps the most restrictive
// bound and leaves independent constraints, such as separate exclusions,
// available for later conflict detection.
func intersectConstraintSet(atoms []Atom, incoming Atom) ([]Atom, *Conflict, error) {
	selected := slices.Clone(atoms)
	for i := 0; i < len(selected); {
		current := selected[i]
		if current.Key() != incoming.Key() {
			// A dynamically typed scalar may not support field selection. This is
			// a runtime risk, not proof that the constraints are contradictory.
			if current.Type != AtomHas && current.Type != AtomNotHas &&
				incoming.Type != AtomHas && incoming.Type != AtomNotHas &&
				(strings.HasPrefix(current.Path, incoming.Path+".") || strings.HasPrefix(incoming.Path, current.Path+".")) {
				return nil, nil, fmt.Errorf("cannot determine compatibility of %q and %q with dynamic types", current.RawExpr, incoming.RawExpr)
			}
			i++
			continue
		}
		if current.Type == AtomHas || current.Type == AtomNotHas {
			if current.Type != incoming.Type {
				return nil, &Conflict{Key: current.Key(), Kind: "ConflictContradiction",
					LeftExpr: current.RawExpr, RightExpr: incoming.RawExpr,
					Description: "field presence and absence are incompatible"}, nil
			}
			return selected, nil, nil
		}
		if current.Type == AtomIn || current.Type == AtomNotIn {
			if current.Type != incoming.Type {
				return nil, &Conflict{Key: current.Key(), Kind: "ConflictContradiction",
					LeftExpr: current.RawExpr, RightExpr: incoming.RawExpr,
					Description: "membership and non-membership constraints are incompatible"}, nil
			}
			return selected, nil, nil
		}
		if current.Type == AtomNotEquals || incoming.Type == AtomNotEquals {
			// Different exclusions must remain separate constraints.
			equal := equalLiteralValues(current.Value, incoming.Value)
			if current.Type == incoming.Type && equal {
				return selected, nil, nil
			}
			if equal && (current.Type == AtomEquals || incoming.Type == AtomEquals) {
				return nil, &Conflict{Key: current.Key(), Kind: "ConflictContradiction",
					LeftExpr: current.RawExpr, RightExpr: incoming.RawExpr,
					Description: "equality and inequality constraints exclude the same value"}, nil
			}
			i++
			continue
		}
		order, ordered, err := compareConstraintValues(current, incoming)
		if err != nil {
			return nil, nil, err
		}
		if !ordered {
			if order != 0 {
				return nil, &Conflict{Key: current.Key(), Kind: "ConflictContradiction",
					LeftExpr: current.RawExpr, RightExpr: incoming.RawExpr,
					Description: "incompatible equality constraints"}, nil
			}
			return selected, nil, nil
		}
		if boundsAreConflicting(current.Type, incoming.Type, order) {
			return nil, &Conflict{Key: current.Key(), Kind: "ConflictContradiction",
				LeftExpr: current.RawExpr, RightExpr: incoming.RawExpr,
				Description: "numeric constraints have an empty intersection"}, nil
		}
		if isAtLeastAsRestrictive(current.Type, incoming.Type, order) {
			return selected, nil, nil
		}
		if isAtLeastAsRestrictive(incoming.Type, current.Type, -order) {
			// Keep the incoming expression at its original position, after its guards.
			selected = slices.Delete(selected, i, i+1)
			continue
		}
		i++
	}
	// A lower bound, upper bound and exclusion can conflict together even when
	// no pair alone is contradictory.
	selected = append(selected, incoming)
	if conflict := findExcludedSingletonConflict(selected, incoming.Key()); conflict != nil {
		return nil, conflict, nil
	}
	return selected, nil, nil
}

// equalLiteralValues compares literals only when their CEL representations match.
func equalLiteralValues(left, right any) bool {
	if reflect.TypeOf(left) != reflect.TypeOf(right) {
		return false
	}
	return types.DefaultTypeAdapter.NativeToValue(left).Equal(types.DefaultTypeAdapter.NativeToValue(right)) == types.True
}

// findExcludedSingletonConflict detects a closed numeric interval whose only value is excluded.
func findExcludedSingletonConflict(atoms []Atom, key string) *Conflict {
	for _, excluded := range atoms {
		if excluded.Key() != key || excluded.Type != AtomNotEquals {
			continue
		}
		if _, ok := numericRational(excluded.Value); !ok {
			continue
		}
		for _, min := range atoms {
			if min.Key() != key || min.Type != AtomGreaterEqual || !equalLiteralValues(min.Value, excluded.Value) {
				continue
			}
			for _, max := range atoms {
				if max.Key() == key && max.Type == AtomLessEqual && equalLiteralValues(max.Value, excluded.Value) {
					return &Conflict{Key: key, Kind: "ConflictContradiction",
						LeftExpr: min.RawExpr + " && " + max.RawExpr, RightExpr: excluded.RawExpr,
						Description: "the only value in the interval is excluded"}
				}
			}
		}
	}
	return nil
}

// compareConstraintValues compares numeric values or equality-only literals.
func compareConstraintValues(left, right Atom) (int, bool, error) {
	l, ln := numericRational(left.Value)
	r, rn := numericRational(right.Value)
	if ln || rn {
		if !ln || !rn {
			return 0, false, fmt.Errorf("cannot compare values of different dynamic types for %s", left.Path)
		}
		return l.Cmp(r), true, nil
	}
	if left.Type != AtomEquals || right.Type != AtomEquals {
		return 0, false, fmt.Errorf("unsupported comparison for %s", left.Path)
	}
	equal := types.DefaultTypeAdapter.NativeToValue(left.Value).Equal(types.DefaultTypeAdapter.NativeToValue(right.Value))
	if equal == types.True {
		return 0, false, nil
	}
	if equal == types.False {
		return 1, false, nil
	}
	return 0, false, fmt.Errorf("cannot compare equality values for %s: %v", left.Path, equal)
}

// isLowerBound reports whether an operator sets a lower bound.
func isLowerBound(op AtomType) bool {
	return op == AtomGreater || op == AtomGreaterEqual || op == AtomEquals
}

// isUpperBound reports whether an operator sets an upper bound.
func isUpperBound(op AtomType) bool {
	return op == AtomLess || op == AtomLessEqual || op == AtomEquals
}

// isStrictBound reports whether a bound excludes its endpoint.
func isStrictBound(op AtomType) bool { return op == AtomGreater || op == AtomLess }

// boundsAreConflicting reports whether two numeric bounds have an empty intersection.
func boundsAreConflicting(left, right AtomType, order int) bool {
	// At an equal endpoint, either strict bound makes the interval empty.
	return isLowerBound(left) && isUpperBound(right) && (order > 0 || order == 0 && (isStrictBound(left) || isStrictBound(right))) ||
		isLowerBound(right) && isUpperBound(left) && (order < 0 || order == 0 && (isStrictBound(left) || isStrictBound(right)))
}

// isAtLeastAsRestrictive reports whether the first bound implies the second.
func isAtLeastAsRestrictive(op, other AtomType, order int) bool {
	if isLowerBound(other) && (!isLowerBound(op) || order < 0 || order == 0 && !isStrictBound(op) && isStrictBound(other)) {
		return false
	}
	if isUpperBound(other) && (!isUpperBound(op) || order > 0 || order == 0 && !isStrictBound(op) && isStrictBound(other)) {
		return false
	}
	return true
}
