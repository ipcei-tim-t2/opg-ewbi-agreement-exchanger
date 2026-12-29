package helper

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"sort"
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/types"
	policyv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	exprpb "google.golang.org/genproto/googleapis/api/expr/v1alpha1"
)

// negotiationComparison represents a single comparison in a negotiation rule.
type negotiationComparison struct {
	expression string 
	path       []string
	op         string
	value      any
}

// parseNegotiationRules extracts supported comparisons from CEL rules.
func parseNegotiationRules(guest, host []policyv1alpha1.PolicyRule) ([]negotiationComparison, error) {
	// Create a new CEL environment for parsing negotiation expressions.
	parser, err := cel.NewEnv()
	if err != nil {
		return nil, fmt.Errorf("create negotiation CEL environment: %w", err)
	}

	var result []negotiationComparison
	// Local function to parse and validate rules for a given partner.
	parseRules := func(partner string, rules []policyv1alpha1.PolicyRule) error {
		for _, rule := range rules {
			name := fmt.Sprintf("%s rule %q", partner, rule.ID)
			comparison, err := parseNegotiationExpression(parser, rule.Expression)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			comparison.expression = rule.Expression

			result = append(result, comparison)
		}
		return nil
	}

	if err := parseRules("Guest", guest); err != nil {
		return nil, err
	}
	if err := parseRules("Host", host); err != nil {
		return nil, err
	}
	return result, nil
}

func parseNegotiationExpression(parser *cel.Env, expression string) (negotiationComparison, error) {
	parsed, issues := parser.Parse(expression)
	if issues != nil && issues.Err() != nil {
		return negotiationComparison{}, issues.Err()
	}
	parsedExpr, err := cel.AstToParsedExpr(parsed)
	if err != nil {
		return negotiationComparison{}, err
	}
	return parseNegotiationComparison(parsedExpr.GetExpr())
}

// parseNegotiationComparison extracts a single comparison from a CEL expression.
func parseNegotiationComparison(expression *exprpb.Expr) (negotiationComparison, error) {
	call := expression.GetCallExpr()
	if call == nil || len(call.Args) != 2 || call.Target != nil {
		return negotiationComparison{}, fmt.Errorf("expected a comparison between a field and a constant")
	}
	switch call.Function {
	case operators.Equals, operators.Less, operators.LessEquals, operators.Greater, operators.GreaterEquals:
	default:
		return negotiationComparison{}, fmt.Errorf("unsupported operator %q", call.Function)
	}
	path, ok := negotiationFieldPath(call.Args[0])
	constant := call.Args[1]
	op := call.Function
	if !ok {
		path, ok = negotiationFieldPath(call.Args[1])
		constant = call.Args[0]
		switch op {
		case operators.Less:
			op = operators.Greater
		case operators.LessEquals:
			op = operators.GreaterEquals
		case operators.Greater:
			op = operators.Less
		case operators.GreaterEquals:
			op = operators.LessEquals
		}
	}
	if !ok {
		return negotiationComparison{}, fmt.Errorf("expected a field in the comparison")
	}
	value, err := negotiationLiteral(constant)
	if err != nil {
		return negotiationComparison{}, err
	}
	if _, numeric := negotiationNumber(value); !numeric && op != operators.Equals {
		return negotiationComparison{}, fmt.Errorf("non-numeric fields support only equality")
	}
	return negotiationComparison{path: path, op: op, value: value}, nil
}

func negotiationFieldPath(expression *exprpb.Expr) ([]string, bool) {
	var path []string
	for expression.GetSelectExpr() != nil {
		selectExpr := expression.GetSelectExpr()
		if selectExpr.TestOnly {
			return nil, false
		}
		path = append(path, selectExpr.Field)
		expression = selectExpr.Operand
	}
	if expression.GetIdentExpr() == nil {
		return nil, false
	}
	path = append(path, expression.GetIdentExpr().Name)
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path, true
}

func negotiationLiteral(expression *exprpb.Expr) (any, error) {
	if constant := expression.GetConstExpr(); constant != nil {
		switch value := constant.ConstantKind.(type) {
		case *exprpb.Constant_BoolValue:
			return value.BoolValue, nil
		case *exprpb.Constant_StringValue:
			return value.StringValue, nil
		case *exprpb.Constant_Int64Value:
			return value.Int64Value, nil
		case *exprpb.Constant_Uint64Value:
			return value.Uint64Value, nil
		case *exprpb.Constant_DoubleValue:
			if !math.IsNaN(value.DoubleValue) && !math.IsInf(value.DoubleValue, 0) {
				return value.DoubleValue, nil
			}
		}
	}
	if call := expression.GetCallExpr(); call != nil && call.Function == operators.Negate && len(call.Args) == 1 {
		value, err := negotiationLiteral(call.Args[0])
		if err != nil {
			return nil, err
		}
		switch number := value.(type) {
		case int64:
			if number != math.MinInt64 {
				return -number, nil
			}
		case float64:
			return -number, nil
		}
	}
	if list := expression.GetListExpr(); list != nil && len(list.OptionalIndices) == 0 {
		values := make([]any, 0, len(list.Elements))
		for _, element := range list.Elements {
			value, err := negotiationLiteral(element)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return values, nil
	}
	return nil, fmt.Errorf("expected a numeric, string, boolean or array constant")
}

func negotiationNumber(value any) (*big.Rat, bool) {
	switch number := value.(type) {
	case int64:
		return new(big.Rat).SetInt64(number), true
	case uint64:
		return new(big.Rat).SetInt(new(big.Int).SetUint64(number)), true
	case float64:
		return new(big.Rat).SetFloat64(number), true
	default:
		return nil, false
	}
}

func buildNegotiationProposal(rules []negotiationComparison) ([]string, string) {
	var selected []negotiationComparison
	for _, incoming := range rules {
		var reason string
		selected, reason = mergeNegotiationCondition(selected, incoming)
		if reason != "" {
			return nil, reason
		}
	}
	sort.SliceStable(selected, func(i, j int) bool {
		left, right := strings.Join(selected[i].path, "\x00"), strings.Join(selected[j].path, "\x00")
		if left != right {
			return left < right
		}
		return isLowerBound(selected[i].op) && !isLowerBound(selected[j].op)
	})
	var proposal []string
	for _, comparison := range selected {
		proposal = append(proposal, comparison.expression)
	}
	return proposal, ""
}

func mergeNegotiationCondition(selected []negotiationComparison, incoming negotiationComparison) ([]negotiationComparison, string) {
	key := strings.Join(incoming.path, "\x00")
	for i := 0; i < len(selected); {
		existing := selected[i]
		existingKey := strings.Join(existing.path, "\x00")
		if strings.HasPrefix(key, existingKey+"\x00") || strings.HasPrefix(existingKey, key+"\x00") {
			return nil, fmt.Sprintf("field %s conflicts with an enclosing field", strings.Join(incoming.path, "."))
		}
		if key != existingKey {
			i++
			continue
		}
		switch compareNegotiationConditions(existing, incoming) {
		case conditionsConflict:
			return nil, fmt.Sprintf("field %s has incompatible constraints", strings.Join(incoming.path, "."))
		case keepExisting:
			return selected, ""
		case useIncoming:
			selected = slices.Delete(selected, i, i+1)
			continue
		default:
			i++
		}
	}
	return append(selected, incoming), ""
}

const (
	keepBoth = iota
	keepExisting
	useIncoming
	conditionsConflict
)

func compareNegotiationConditions(existing, incoming negotiationComparison) int {
	left, leftNumeric := negotiationNumber(existing.value)
	right, rightNumeric := negotiationNumber(incoming.value)
	if leftNumeric != rightNumeric {
		return conditionsConflict
	}
	if !leftNumeric {
		if types.DefaultTypeAdapter.NativeToValue(existing.value).Equal(types.DefaultTypeAdapter.NativeToValue(incoming.value)) != types.True {
			return conditionsConflict
		}
		return keepExisting
	}
	order := left.Cmp(right)
	if numericConditionsConflict(existing.op, incoming.op, order) {
		return conditionsConflict
	}
	if atLeastAsRestrictive(existing.op, incoming.op, order) {
		return keepExisting
	}
	if atLeastAsRestrictive(incoming.op, existing.op, -order) {
		return useIncoming
	}
	return keepBoth
}

func numericConditionsConflict(existing, incoming string, order int) bool {
	return (isLowerBound(existing) && isUpperBound(incoming) && boundsConflict(order, existing, incoming)) ||
		(isLowerBound(incoming) && isUpperBound(existing) && boundsConflict(-order, incoming, existing))
}

func boundsConflict(order int, lower, upper string) bool {
	return order > 0 || (order == 0 && (isStrictBound(lower) || isStrictBound(upper)))
}

func atLeastAsRestrictive(op, other string, order int) bool {
	if isLowerBound(other) {
		if !isLowerBound(op) || order < 0 || (order == 0 && !isStrictBound(op) && isStrictBound(other)) {
			return false
		}
	}
	if isUpperBound(other) {
		if !isUpperBound(op) || order > 0 || (order == 0 && !isStrictBound(op) && isStrictBound(other)) {
			return false
		}
	}
	return true
}

func isLowerBound(op string) bool {
	return op == operators.Greater || op == operators.GreaterEquals || op == operators.Equals
}

func isUpperBound(op string) bool {
	return op == operators.Less || op == operators.LessEquals || op == operators.Equals
}

func isStrictBound(op string) bool {
	return op == operators.Greater || op == operators.Less
}
