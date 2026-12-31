package negotiation

import (
	"fmt"
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/operators"
	exprpb "google.golang.org/genproto/googleapis/api/expr/v1alpha1"
)

// parseConstraints checks CEL expressions and extracts the supported conjunction.
func parseConstraints(expressions []string) ([]Atom, error) {
	// Parse once before type-checking so that every expression can be
	// associated with an index in validation error messages.
	parser, err := cel.NewEnv()
	if err != nil {
		return nil, fmt.Errorf("create CEL environment: %w", err)
	}
	parsed := make([]*cel.Ast, 0, len(expressions))
	identifiers := make(map[string]struct{})
	for i, expression := range expressions {
		ast, issues := parser.Parse(expression)
		if issues != nil && issues.Err() != nil {
			return nil, fmt.Errorf("expression %d: %w", i+1, issues.Err())
		}
		parsedExpr, err := cel.AstToParsedExpr(ast)
		if err != nil {
			return nil, fmt.Errorf("expression %d: convert parsed AST: %w", i+1, err)
		}
		collectCELIdentifiers(parsedExpr.GetExpr(), identifiers)
		parsed = append(parsed, ast)
	}

	// Dynamic declarations let CEL type-check expressions without a fixed offer schema.
	options := make([]cel.EnvOption, 0, len(identifiers))
	for name := range identifiers {
		options = append(options, cel.Variable(name, cel.DynType))
	}
	env, err := parser.Extend(options...)
	if err != nil {
		return nil, err
	}

	var atoms []Atom
	for i, ast := range parsed {
		checked, issues := env.Check(ast)
		if issues != nil && issues.Err() != nil {
			return nil, fmt.Errorf("expression %d: %w", i+1, issues.Err())
		}
		if checked.OutputType() != cel.BoolType {
			return nil, fmt.Errorf("expression %d: expected a boolean expression", i+1)
		}
		checkedExpr, err := cel.AstToCheckedExpr(checked)
		if err != nil {
			return nil, fmt.Errorf("expression %d: convert checked AST: %w", i+1, err)
		}
		expressionAtoms, err := extractConjunctiveConstraints(checkedExpr.GetExpr())
		if err != nil {
			return nil, fmt.Errorf("expression %d: %w", i+1, err)
		}
		for _, atom := range expressionAtoms {
			if atom.Path == "oldObject" || strings.HasPrefix(atom.Path, "oldObject.") {
				return nil, fmt.Errorf("expression %d: oldObject is unsupported in negotiation", i+1)
			}
		}
		atoms = append(atoms, expressionAtoms...)
	}
	return atoms, nil
}

// collectCELIdentifiers declares every referenced variable as dynamic.
func collectCELIdentifiers(expr *exprpb.Expr, identifiers map[string]struct{}) {
	if expr == nil {
		return
	}
	if ident := expr.GetIdentExpr(); ident != nil {
		identifiers[ident.Name] = struct{}{}
	}
	if selectExpr := expr.GetSelectExpr(); selectExpr != nil {
		collectCELIdentifiers(selectExpr.Operand, identifiers)
	}
	if call := expr.GetCallExpr(); call != nil {
		collectCELIdentifiers(call.Target, identifiers)
		for _, arg := range call.Args {
			collectCELIdentifiers(arg, identifiers)
		}
	}
	if list := expr.GetListExpr(); list != nil {
		for _, element := range list.Elements {
			collectCELIdentifiers(element, identifiers)
		}
	}
	if comp := expr.GetComprehensionExpr(); comp != nil {
		collectCELIdentifiers(comp.IterRange, identifiers)
	}
}

// extractConjunctiveConstraints flattens AND expressions; other compound operators are unsupported.
func extractConjunctiveConstraints(expr *exprpb.Expr) ([]Atom, error) {
	if call := expr.GetCallExpr(); call != nil && call.Target == nil &&
		call.Function == operators.LogicalAnd && len(call.Args) == 2 {
		left, err := extractConjunctiveConstraints(call.Args[0])
		if err != nil {
			return nil, err
		}
		right, err := extractConjunctiveConstraints(call.Args[1])
		if err != nil {
			return nil, err
		}
		return append(left, right...), nil
	}
	atom, err := extractConstraint(expr)
	if err != nil {
		return nil, err
	}
	return []Atom{atom}, nil
}

// extractConstraint converts a CEL comparison, presence check, or membership check to an atom.
func extractConstraint(expr *exprpb.Expr) (Atom, error) {
	raw, err := cel.AstToString(cel.ParsedExprToAst(&exprpb.ParsedExpr{
		Expr: expr, SourceInfo: &exprpb.SourceInfo{},
	}))
	if err != nil {
		return Atom{}, err
	}
	if path, ok := presenceFieldPath(expr); ok {
		return Atom{Type: AtomHas, Path: path, RawExpr: raw}, nil
	}
	call := expr.GetCallExpr()
	if call == nil {
		return Atom{}, fmt.Errorf("unsupported expression %q", raw)
	}
	if call.Function == operators.LogicalNot && call.Target == nil && len(call.Args) == 1 {
		if path, ok := presenceFieldPath(call.Args[0]); ok {
			return Atom{Type: AtomNotHas, Path: path, RawExpr: raw}, nil
		}
		inner := call.Args[0].GetCallExpr()
		if inner != nil && inner.Target == nil && len(inner.Args) == 2 &&
			(inner.Function == operators.In || inner.Function == operators.OldIn) {
			atom, err := extractMembershipConstraint(inner, raw)
			if err != nil {
				return Atom{}, err
			}
			atom.Type = AtomNotIn
			return atom, nil
		}
		return Atom{}, fmt.Errorf("unsupported negation %q", raw)
	}
	if call.Target != nil || len(call.Args) != 2 {
		return Atom{}, fmt.Errorf("unsupported function or expression %q", raw)
	}
	if call.Function == operators.In || call.Function == operators.OldIn {
		return extractMembershipConstraint(call, raw)
	}
	op := call.Function
	switch op {
	case operators.Equals, operators.Less, operators.LessEquals, operators.Greater, operators.GreaterEquals, operators.NotEquals:
	default:
		return Atom{}, fmt.Errorf("unsupported operator or function in %q", raw)
	}
	path, ok := celFieldPath(call.Args[0])
	constant := call.Args[1]
	if !ok {
		path, ok = celFieldPath(call.Args[1])
		constant = call.Args[0]
		op = reverseComparisonOperator(op)
	}
	value, literalOK := celLiteral(constant)
	if !ok || !literalOK {
		return Atom{}, fmt.Errorf("expected a field and literal in %q", raw)
	}
	if _, numeric := numericRational(value); !numeric && op != operators.Equals && op != operators.NotEquals {
		return Atom{}, fmt.Errorf("non-numeric ordering is unsupported in %q", raw)
	}
	return Atom{Type: atomTypeForComparison(op), Path: path, Value: value, RawExpr: raw}, nil
}

// extractMembershipConstraint accepts a literal tested for membership in a field collection.
func extractMembershipConstraint(call *exprpb.Expr_Call, raw string) (Atom, error) {
	value, ok := celLiteral(call.Args[0])
	path, pathOK := celFieldPath(call.Args[1])
	if !ok || !pathOK {
		return Atom{}, fmt.Errorf("expected a literal in a field collection in %q", raw)
	}
	return Atom{
		Type:    AtomIn,
		Path:    path,
		Value:   value,
		RawExpr: raw,
	}, nil
}

// atomTypeForComparison maps a CEL comparison operator to the negotiation
// model. Reverse comparisons are normalized before this function is called.
func atomTypeForComparison(op string) AtomType {
	switch op {
	case operators.Equals:
		return AtomEquals
	case operators.NotEquals:
		return AtomNotEquals
	case operators.Less:
		return AtomLess
	case operators.LessEquals:
		return AtomLessEqual
	case operators.Greater:
		return AtomGreater
	case operators.GreaterEquals:
		return AtomGreaterEqual
	default:
		return ""
	}
}

// presenceFieldPath returns the selected field tested by CEL's has() macro.
func presenceFieldPath(expr *exprpb.Expr) (string, bool) {
	sel := expr.GetSelectExpr()
	if sel == nil || !sel.TestOnly {
		return "", false
	}
	parent, ok := celFieldPath(sel.Operand)
	if !ok {
		return "", false
	}
	return parent + "." + sel.Field, true
}

// celFieldPath resolves a dotted CEL field selection to its stable path.
func celFieldPath(expr *exprpb.Expr) (string, bool) {
	if expr == nil {
		return "", false
	}
	if id := expr.GetIdentExpr(); id != nil {
		return id.Name, true
	}
	if sel := expr.GetSelectExpr(); sel != nil && !sel.TestOnly {
		parent, ok := celFieldPath(sel.Operand)
		if ok {
			return parent + "." + sel.Field, true
		}
	}
	return "", false
}

// celLiteral returns constants representable by the constraint resolver.
func celLiteral(expr *exprpb.Expr) (any, bool) {
	if expr == nil {
		return nil, false
	}
	if c := expr.GetConstExpr(); c != nil {
		switch v := c.ConstantKind.(type) {
		case *exprpb.Constant_BoolValue:
			return v.BoolValue, true
		case *exprpb.Constant_StringValue:
			return v.StringValue, true
		case *exprpb.Constant_Int64Value:
			return v.Int64Value, true
		case *exprpb.Constant_Uint64Value:
			return v.Uint64Value, true
		case *exprpb.Constant_DoubleValue:
			_, ok := numericRational(v.DoubleValue)
			return v.DoubleValue, ok
		case *exprpb.Constant_NullValue:
			return nil, true
		}
	}
	if call := expr.GetCallExpr(); call != nil && call.Function == operators.Negate && len(call.Args) == 1 {
		value, ok := celLiteral(call.Args[0])
		if ok {
			switch v := value.(type) {
			case int64:
				if v != -1<<63 {
					return -v, true
				}
			case float64:
				return -v, true
			}
		}
	}
	if list := expr.GetListExpr(); list != nil && len(list.OptionalIndices) == 0 {
		values := make([]any, 0, len(list.Elements))
		for _, element := range list.Elements {
			v, ok := celLiteral(element)
			if !ok {
				return nil, false
			}
			values = append(values, v)
		}
		return values, true
	}
	return nil, false
}

// reverseComparisonOperator swaps an ordering operator when the field is on its right.
func reverseComparisonOperator(op string) string {
	switch op {
	case operators.Less:
		return operators.Greater
	case operators.LessEquals:
		return operators.GreaterEquals
	case operators.Greater:
		return operators.Less
	case operators.GreaterEquals:
		return operators.LessEquals
	default:
		return op
	}
}
