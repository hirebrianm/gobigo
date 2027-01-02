package analysis

import (
	"fmt"
	"go/ast"
	"go/types"
)

// conversionReason states the cost one supported conversion carries.
const conversionReason = "explicit conversion between fixed-width scalar types"

// conversionTypeShadowAssumption states the fact one supported conversion to a
// predeclared type rests on. It is the single wording the classification and
// the intact active-set settlement share, so the two cannot drift apart.
func conversionTypeShadowAssumption(name string) string {
	return "no unchecked source shadows the predeclared type " + name
}

// predeclaredScalarTypeNames returns the names of the fixed-width scalar types
// go/types resolves in its own Universe scope, which is the whole candidate set
// for a conversion shadow key. The test reads the checker's own objects rather
// than a list of spellings, so it covers the byte and rune aliases the same as
// the basic kinds they name, and refuses every other name: a non-scalar such as
// string or error, a type parameter, and any name a package declares for itself.
func predeclaredScalarTypeNames() []string {
	var names []string
	for _, name := range types.Universe.Names() {
		if object, ok := types.Universe.Lookup(name).(*types.TypeName); ok && isFixedWidthScalar(object.Type()) {
			names = append(names, name)
		}
	}
	return names
}

// Include the cost and the preconditions of evaluating the operand.
//
// The conversion's own type name is an evidence input like its operand: an alias
// restores the width its right-hand side has, so the recovered types of `A(n)`
// can both be sound while A itself is a name the checker rejected, and the
// written name is what the conversion rests on.
//
// The conversion's own work is one fixed-width step, so the whole reads the shared
// straight-line combination over the step and the operand: one execution performs
// the conversion step exactly once and evaluates the operand exactly once, so a
// proved operand composes into one growing bound here and the conversion states a
// cost whatever the two widths are relative to each other.
func (a *analyzer) classifyConversion(ident *ast.Ident, call *ast.CallExpr) classification {
	name := ident.Name
	if typeName, ok := a.evidence.object(ident).(*types.TypeName); ok && a.evidence.brokenTypeNames[typeName] {
		return unknown(fmt.Sprintf("%s rests on a name the type checker rejected, so no cost is established "+
			"for the conversion to it", name))
	}
	argument, refusal := a.conversionOperands(name, call)
	if refusal != "" {
		return unknown(refusal)
	}
	operand := a.classifyExpr(argument)
	if operand.failed() {
		return unsupported("the conversion cannot be classified because its operand cannot", operand.cause)
	}
	// The shadow premise belongs to the conversion's own step and to that step alone:
	// the operand keeps whatever premises it arrived with, so a len the operand rests
	// on stays a residual however clean the directory is.
	evidence := conversionEvidence(name, argument)
	step := constant(evidence, conversionReason)
	// An unchecked file can shadow a predeclared name with a function.
	if object := a.evidence.object(ident); object != nil && object.Parent() == types.Universe {
		key := conversionTypeShadowAssumption(name)
		replacement, discharged := a.settled[key]
		// The intact active-set evidence stands in for the step's premise only where
		// the composed bound grows: settlement promotes a conditional Θ(1) at report
		// time and a conditional growing bound is not that shape, so the growing
		// composition discharges the key here, while a constant conversion keeps the
		// assumption and the settlement that replaces it.
		if !discharged || !operand.growing() {
			step = conditionalConstant(evidence, []string{key}, conversionReason)
		} else {
			evidence = append(evidence, replacement)
			step = constant(evidence, conversionReason)
		}
	}
	return a.composeStraightLine(
		call,
		"conversion",
		conversionReason,
		evidence,
		"the conversion performs one fixed-width conversion step over its operand and evaluates the operand "+
			"once, so the operand carries the whole of its cost, and the step states a cost whatever the two "+
			"widths are relative to each other, never a guarantee about the converted value",
		operand, step,
	)
}

// Require a valid one-argument scalar conversion with complete type evidence.
func (a *analyzer) conversionOperands(name string, call *ast.CallExpr) (ast.Expr, string) {
	if call.Ellipsis.IsValid() {
		return nil, fmt.Sprintf("%s is called with an ellipsis, so the conversion is not the supported form", name)
	}
	if len(call.Args) != 1 {
		return nil, fmt.Sprintf("%s is called with the wrong number of arguments, so the conversion is not the "+
			"supported form", name)
	}
	argument := call.Args[0]
	if !a.evidence.resolved(argument) {
		return nil, fmt.Sprintf("the operand %s of the conversion to %s is not resolved by the checker, so no width "+
			"is established for it", describe(argument), name)
	}
	if !a.evidence.resolved(call) {
		return nil, fmt.Sprintf("the checker established no type for the conversion to %s, so its cost is not "+
			"classified", name)
	}
	destination, source := a.evidence.typeOf(call), a.evidence.typeOf(argument)
	if !isFixedWidthScalar(destination) {
		return nil, fmt.Sprintf("conversion to %s is not a supported fixed-width scalar conversion", name)
	}
	if !isFixedWidthScalar(source) {
		return nil, fmt.Sprintf("converting %s to %s is not a supported fixed-width scalar conversion",
			describe(argument), name)
	}
	// Check convertibility even if the checker recovered a result type.
	if !types.ConvertibleTo(source, destination) {
		return nil, fmt.Sprintf("%s is not convertible to %s, so no cost is established for the conversion",
			describe(argument), name)
	}
	if discovered := a.nodes[call]; discovered != nil && a.unsound(discovered) {
		return nil, "the conversion is inside a subtree the type checker reported a problem for, so its cost is not " +
			"classified"
	}
	return argument, ""
}

// conversionEvidence names the facts one supported conversion rests on, one clause per fact.
func conversionEvidence(name string, argument ast.Expr) []string {
	return []string{
		"the checker resolved " + name + " to a type",
		"both types have fixed width and Go permits this conversion",
		"the bound includes the cost of evaluating " + describe(argument),
	}
}
