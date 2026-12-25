package analysis

import (
	"fmt"
	"go/ast"
	"go/types"
)

// minShadowAssumption and maxShadowAssumption qualify a use of the predeclared
// numeric selection built-ins. The checker verified the binding in the files it
// saw, but an unchecked sibling can still shadow either name, so every claim
// stays conditional.
const (
	minShadowAssumption = "the predeclared min is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
	maxShadowAssumption = "the predeclared max is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
)

// minMaxShadow names the one precondition a call of the named built-in carries.
func minMaxShadow(name string) string {
	if name == "max" {
		return maxShadowAssumption
	}
	return minShadowAssumption
}

// classifyMinMax bounds one call of the predeclared min or max, which selects
// among fixed-width numeric operands.
//
// The source fixes the operand count, every operand is evaluated once at
// constant cost, and the comparisons that order the operands compare
// fixed-width values, so the selection is Θ(1) under the preconditions its
// operands carry plus the one precondition of the built-in itself. The rule
// therefore classifies the call conditionally on that built-in precondition;
// only the whole-directory settlement can rule it out and establish the bound.
// Every operand is checked with the ordinary expression rule, so a nested min
// or max carries its assumptions up through appendAssumptions and duplicates
// collapse.
func (a *analyzer) classifyMinMax(name string, call *ast.CallExpr) classification {
	if call.Ellipsis.IsValid() {
		return unknown(fmt.Sprintf("%s is called with an ellipsis, so the invocation is not the supported form",
			name))
	}
	if len(call.Args) == 0 {
		return unknown(fmt.Sprintf("%s is called with no argument; the operation requires at least one", name))
	}
	var assumptions []string
	for position, argument := range call.Args {
		if !a.numericOperand(argument) {
			return unknown(fmt.Sprintf("%s is applied to %s, which is not a resolved integer or floating-point operand",
				name, describe(argument)))
		}
		child := a.classifyExpr(argument)
		if !constantPerEvaluation(child) {
			return unsupported(fmt.Sprintf("%s cannot be classified because operand %d cannot", name, position+1),
				minMaxOperandCause(child))
		}
		assumptions = appendAssumptions(assumptions, child.assumptions...)
	}
	if !a.evidence.resolved(call) || !isIntegerOrFloat(a.evidence.typeOf(call)) {
		return unknown(fmt.Sprintf("the result of %s is not a resolved integer or floating-point value", name))
	}
	return conditionalConstant(minMaxEvidence(name, len(call.Args)),
		appendAssumptions(assumptions, minMaxShadow(name)),
		// The reason states the selection, not the condition: settlement replaces the
		// shadow assumption without reading reason text, so an established bound keeps
		// this neutral wording.
		name+" of fixed-width numeric operands")
}

// numericOperand reports whether the checker resolved the expression to an
// integer or floating-point value, a named type, an alias and an untyped
// numeric constant included.
func (a *analyzer) numericOperand(expr ast.Expr) bool {
	return a.evidence.resolved(expr) && isIntegerOrFloat(a.evidence.typeOf(expr))
}

// isIntegerOrFloat reports whether a type is an integer or floating-point
// basic type once aliases and named types resolve to the underlying type. An
// untyped constant carries its untyped basic type, which is still integer or
// float. A type parameter, an invalid type and every other basic kind — string,
// complex, boolean — fail the test, because the comparisons the selection
// makes order integers and floats only.
func isIntegerOrFloat(typ types.Type) bool {
	basic, ok := underlyingOf(typ).(*types.Basic)
	if !ok {
		return false
	}
	info := basic.Info()
	return info&(types.IsInteger|types.IsFloat) != 0
}

// minMaxOperandCause names why one operand cannot carry the call. A supported
// operand whose cost grows names no failed part, so the fallback states what
// the operand has to be instead.
func minMaxOperandCause(child classification) string {
	var failed causeSet
	failed.add(child)
	if cause := failed.text(); cause != "" {
		return cause
	}
	return "the operand does not carry a constant cost per evaluation with real evidence"
}

// minMaxEvidence names the facts one supported min or max call rests on.
func minMaxEvidence(name string, count int) []string {
	return []string{
		name + " resolved to the predeclared built-in by the checker",
		fmt.Sprintf("the source fixes the operand count at %d, and every operand is evaluated with fixed cost", count),
		"the comparisons that select among the operands are ordered comparisons of fixed-width numeric values",
	}
}
