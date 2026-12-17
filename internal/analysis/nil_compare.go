package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// nilShadowAssumption qualifies a use of the predeclared nil, in a comparison or
// in a returned value.
const nilShadowAssumption = "the predeclared nil is not shadowed by a declaration in another file of the " +
	"same package, which this analysis cannot read"

// Comparing an existing reference to nil tests its representation.
// There is no separate operation to classify on the nil side.
func (a *analyzer) classifyNilCompare(binary *ast.BinaryExpr) (classification, bool) {
	tested, ok := a.nilTestOperand(binary)
	if !ok || !isBooleanType(a.evidence.typeOf(binary)) || a.rootedVariable(tested) == nil ||
		!nilComparable(a.evidence.typeOf(tested)) {
		return classification{}, false
	}
	if discovered := a.nodes[binary]; discovered != nil && a.unsound(discovered) {
		return classification{}, false
	}
	return conditionalConstant(nilCompareEvidence(a.evidence.typeOf(tested)), []string{nilShadowAssumption},
		"comparison of "+describe(tested)+" with nil"), true
}

// Require exactly one operand that resolves to predeclared nil.
func (a *analyzer) nilTestOperand(binary *ast.BinaryExpr) (ast.Expr, bool) {
	if binary.Op != token.EQL && binary.Op != token.NEQ {
		return nil, false
	}
	left, right := a.isNilLiteral(binary.X), a.isNilLiteral(binary.Y)
	switch {
	case left == right:
		return nil, false
	case left:
		return binary.Y, true
	default:
		return binary.X, true
	}
}

// A local declaration named nil has a different checker object.
func (a *analyzer) isNilLiteral(expr ast.Expr) bool {
	ident, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	_, isNil := a.evidence.object(ident).(*types.Nil)
	return isNil
}

// nilCompareEvidence names the facts one nil test's bound rests on.
func nilCompareEvidence(typ types.Type) []string {
	evidence := []string{
		"the checker resolved nil to the predeclared identifier",
		"the comparison tests a variable or field without traversing its contents",
	}
	if _, isInterface := underlyingOf(typ).(*types.Interface); isInterface {
		evidence = append(evidence,
			"an interface is nil only when its dynamic type is absent. An interface holding a typed nil has a dynamic type")
	}
	return evidence
}

// Restrict nil tests to the supported reference types with valid components.
func nilComparable(typ types.Type) bool {
	if !validDescriptorType(typ) {
		return false
	}
	// validDescriptorType also accepts a string, and a string has no nil value.
	_, isBasic := underlyingOf(typ).(*types.Basic)
	return !isBasic
}
