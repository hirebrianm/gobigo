package analysis

import (
	"go/ast"
	"go/types"
)

// The splitting rule recognizes this complete body:
//
//	func Fields(s string) []string { return strings.Split(s, ",") }
//
// Under the scan cost model, the modeled Split splits the input on the
// source-fixed nonempty separator into one piece per nonoverlapping match plus
// one, so the declaration and its sole return each take the conditional Θ(1 + n)
// bound, where n is the input's byte length on entry, and the result holds at
// most n+1 pieces. The cost is a model of the call, not a guarantee about the
// Go implementation. The call earns no bound of its own: the scan is accounted
// for inside the return and the invocation it belongs to.
func (a *analyzer) composeStringSplit(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Name.Name == "_" ||
		a.declarationHasProblems(declaration) || !a.bindsStringsImport {
		return classification{}, false
	}
	parameter, ok := a.splitSignature(declaration)
	if !ok {
		return classification{}, false
	}
	body := declaration.Body.List
	// The filter form carries this same signature over a four statement body, so
	// it is tried here and the body's own shape decides which form applies.
	if lifted, ok := a.composeStringSplitFilter(body, parameter); ok {
		return lifted, true
	}
	if len(body) != 1 {
		return classification{}, false
	}
	closing, ok := body[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 || !a.splitCall(closing.Results[0], parameter) {
		return classification{}, false
	}
	a.modeledOperation = true
	dimension := concatDimension(parameter)
	// Each target gets its own classification, so no evidence slice or
	// assumption slice is shared between the return and the declaration. The
	// walk visits the return after the declaration, so the memo is written here.
	a.statements[closing] = conditionalLinear(
		splitReturnEvidence(dimension), splitAssumptions(), dimension,
		splitReturnReason(dimension))
	return conditionalLinear(
		splitDeclarationEvidence(dimension), splitAssumptions(), dimension,
		splitDeclarationReason(dimension)), true
}

// splitSignature checks the declaration against the modeled signature: a
// receiverless non-generic free function with exactly one named nonblank
// parameter spelled as the predeclared string and exactly one unnamed result
// spelled as a slice of the predeclared string. A receiver, a type parameter,
// a variadic field, a grouped field, a blank or unnamed parameter, a named
// result and every other result spelling are outside the model.
func (a *analyzer) splitSignature(declaration *ast.FuncDecl) (*types.Var, bool) {
	signature := declaration.Type
	if signature == nil || declaration.Recv != nil {
		return nil, false
	}
	if typeParams := signature.TypeParams; typeParams != nil && len(typeParams.List) > 0 {
		return nil, false
	}
	parameters := signature.Params
	if parameters == nil || len(parameters.List) != 1 {
		return nil, false
	}
	field := parameters.List[0]
	if len(field.Names) != 1 || field.Names[0].Name == "" || field.Names[0].Name == "_" {
		return nil, false
	}
	parameter, ok := a.searchParameter(field)
	if !ok || !a.isPredeclared(field.Type, types.Typ[types.String]) {
		return nil, false
	}
	results := signature.Results
	if results == nil || len(results.List) != 1 {
		return nil, false
	}
	closing := results.List[0]
	if len(closing.Names) != 0 || !a.splitResultType(closing.Type) {
		return nil, false
	}
	return parameter, true
}

// splitResultType requires the []string spelling over an element spelled as
// the predeclared string. The variadic ...string spelling is not a result
// form, so it is excluded here even though the shared helper admits it.
func (a *analyzer) splitResultType(expr ast.Expr) bool {
	if _, ok := expr.(*ast.Ellipsis); ok {
		return false
	}
	return a.stringSliceType(expr)
}

// splitCall reports whether expr is the modeled call
//
//	strings.Split(parameter, sep)
//
// as a call of the modeled package's Split behind the package's own qualifier
// and without an ellipsis, passing the parameter by the checker's object and
// one separator fixed by the source and nonempty. The separator test is the
// shared fixed-value check: a string literal, or a constant the checker bound
// whose type is the untyped string or the predeclared string type, an alias of
// which is that same type. A variable, a computed argument, a conversion, a
// constant of another type, the empty string and every malformed call are
// refused.
func (a *analyzer) splitCall(expr ast.Expr, parameter *types.Var) bool {
	call, ok := a.normalizeStringsCall(expr, "Split")
	if !ok || len(call.Args) != 2 {
		return false
	}
	if a.objectOf(call.Args[0]) != parameter {
		return false
	}
	separator, ok := a.concatFixedValue(call.Args[1])
	return ok && separator != ""
}

// The split assumptions describe the imported operation without loading it.
// They name the unloaded signature, the successful representable results and
// the scan cost model, and claim nothing about safety, allocation or space.
const splitSignatureAssumption = "the import of strings was not loaded, so the model assumes the standard " +
	"signature of strings.Split and that each call completes successfully with a result the slice " +
	"representation can hold"

const splitScanAssumption = "the model assumes strings.Split scans the input with bounded work per byte for the fixed " +
	"nonempty separator and bounded work per piece. The number of pieces equals one plus the " +
	"number of nonoverlapping matches, including when there are no matches"

// splitAssumptions returns the pair of preconditions as a fresh slice, so the
// return and the declaration never share one.
func splitAssumptions() []string {
	return []string{splitSignatureAssumption, splitScanAssumption}
}

// splitScanEvidence states the scan cost model both targets share: what the
// modeled scan charges and what the degenerate inputs pay. It builds a fresh
// slice per call.
func splitScanEvidence(dimension Dimension) []string {
	return []string{
		"the modeled " + stringAffixPath + ".Split scans every byte of the input with bounded work per byte " +
			"for the source-fixed nonempty delimiter and bounded work per piece, and the result holds at most " +
			dimension.Symbol + "+1 pieces, including empty pieces for empty input and between " +
			"adjacent separators",
	}
}

// splitDeclarationEvidence names what the invocation's bound rests on: the
// source-fixed body, the checker's own qualifier binding, the size the bound
// is stated in, the shared scan cost model, and the absence of a separate
// linear bound on the call. It builds a fresh slice per call.
func splitDeclarationEvidence(dimension Dimension) []string {
	evidence := []string{
		"the source fixes the whole body: the single return is one call of the modeled " +
			stringAffixPath + ".Split over the parameter itself by the checker's own object and one " +
			"source-fixed nonempty separator",
		"the qualifier of the call is bound by the checker to the package this file imports as " +
			stringAffixPath,
		dimension.Symbol + " is the input's byte length on entry, before the scan begins",
	}
	evidence = append(evidence, splitScanEvidence(dimension)...)
	return append(evidence,
		"the call earns no linear bound of its own: its scan is accounted for inside the return and the "+
			"invocation it belongs to")
}

// splitReturnEvidence names what the return's bound rests on, inclusive of its
// expression: the source-fixed return and the shared scan cost model. It
// builds a fresh slice per call.
func splitReturnEvidence(dimension Dimension) []string {
	evidence := []string{
		"the source fixes the return: one call of the modeled " + stringAffixPath + ".Split over the parameter " +
			"itself by the checker's own object and one source-fixed nonempty separator",
		"the bound includes evaluating that expression, so the call carries no linear bound of its own",
		dimension.Symbol + " is the input's byte length on entry, so the scan of the returned expression is " +
			"linear in it and the return adds constant work",
	}
	return append(evidence, splitScanEvidence(dimension)...)
}

func splitDeclarationReason(dimension Dimension) string {
	return "the declaration performs the source-fixed split and returns the pieces, so each " +
		"invocation takes Θ(1 + " + dimension.Symbol + ") under the conditional splitting model"
}

func splitReturnReason(dimension Dimension) string {
	return "the return is the source-fixed split call over the parameter, so the return including the " +
		"evaluation of its expression takes Θ(1 + " + dimension.Symbol + ") under the conditional splitting " +
		"model"
}
