package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The normalization rule recognizes this complete body with a fixed suffix.
//
//	func clean(s string) string {
//	    s = strings.ToLower(strings.TrimSpace(s))
//	    s = strings.TrimSuffix(s, ".")
//	    return s
//	}
//
// Trimming and lowercasing together account for the entry bytes. Either
// operation alone can do bounded work, so only the first assignment and
// the declaration receive the conditional linear bound.
//
// The rule also recognizes the chain as the whole body of its one direct
// return, and gives the declaration and the return the same conditional
// bound:
//
//	func clean(s string) string {
//	    return strings.ToLower(strings.TrimSpace(s))
//	}
//
// The direct form makes no allocation prediction.
func (a *analyzer) composeStringNormalize(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Name.Name == "_" ||
		a.declarationHasProblems(declaration) || !a.bindsStringsImport {
		return classification{}, false
	}
	// The signature is the modeled one with the predeclared string on both
	// sides: one named nonblank string parameter and one unnamed string
	// result, with no receiver, no type parameter and no variadic field.
	if !a.modeledSignature(declaration, types.Typ[types.String], types.Typ[types.String]) {
		return classification{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) == 1 {
		return a.composeDirectNormalize(body[0], parameter)
	}
	if len(body) != 3 {
		return classification{}, false
	}
	first, ok := body[0].(*ast.AssignStmt)
	if !ok {
		return classification{}, false
	}
	second, ok := body[1].(*ast.AssignStmt)
	if !ok {
		return classification{}, false
	}
	closing, ok := body[2].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 || a.objectOf(closing.Results[0]) != parameter {
		return classification{}, false
	}
	if !a.normalizeCaseAssignment(first, parameter) {
		return classification{}, false
	}
	if !a.normalizeSuffixAssignment(second, declaration, parameter) {
		return classification{}, false
	}
	a.modeledOperation = true
	dimension := concatDimension(parameter)
	// Each target gets its own classification, so no evidence slice, assumption
	// slice or reason is shared between the invocation and the first assignment.
	// The walk visits the first assignment after the declaration, so the memo is
	// written here.
	a.statements[first] = conditionalLinear(
		normalizeAssignmentEvidence(dimension), normalizeAssumptions(), dimension,
		normalizeAssignmentReason(dimension))
	return conditionalLinear(
		normalizeDeclarationEvidence(dimension), normalizeAssumptions(), dimension,
		normalizeDeclarationReason(dimension)), true
}

// Only the combined scan earns a linear bound. The calls remain unknown.
func (a *analyzer) composeDirectNormalize(stmt ast.Stmt, parameter *types.Var) (classification, bool) {
	closing, ok := stmt.(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 || !a.normalizeChainExpression(closing.Results[0], parameter) {
		return classification{}, false
	}
	a.modeledOperation = true
	dimension := concatDimension(parameter)
	// Each target gets its own classification, so no evidence slice or assumption
	// slice is shared between the return and the declaration. The walk visits the
	// return after the declaration, so the memo is written here.
	a.statements[closing] = conditionalLinear(
		normalizeDirectReturnEvidence(dimension), normalizeDirectAssumptions(), dimension,
		normalizeDirectReturnReason(dimension))
	return conditionalLinear(
		normalizeDirectDeclarationEvidence(dimension), normalizeDirectAssumptions(), dimension,
		normalizeDirectDeclarationReason(dimension)), true
}

// normalizeAssignmentToParameter reports whether assign is a single
// token.ASSIGN whose one destination is the parameter.
func (a *analyzer) normalizeAssignmentToParameter(assign *ast.AssignStmt,
	parameter *types.Var) bool {
	return assign.Tok == token.ASSIGN && len(assign.Lhs) == 1 && len(assign.Rhs) == 1 &&
		a.objectOf(assign.Lhs[0]) == parameter
}

// normalizeCaseAssignment checks one assignment of the shape
//
//	s = strings.ToLower(strings.TrimSpace(s))
//
// as a single assignment into the parameter whose right-hand side is the
// modeled chain.
func (a *analyzer) normalizeCaseAssignment(assign *ast.AssignStmt, parameter *types.Var) bool {
	if !a.normalizeAssignmentToParameter(assign, parameter) {
		return false
	}
	return a.normalizeChainExpression(assign.Rhs[0], parameter)
}

// normalizeChainExpression reports whether expr is the modeled chain
//
//	strings.ToLower(strings.TrimSpace(parameter))
//
// as the two scan operations chained over the parameter by the checker's own
// object, each behind the package's own qualifier with the exact arity.
func (a *analyzer) normalizeChainExpression(expr ast.Expr, parameter *types.Var) bool {
	outer, ok := a.normalizeStringsCall(expr, "ToLower")
	if !ok || len(outer.Args) != 1 {
		return false
	}
	inner, ok := a.normalizeStringsCall(outer.Args[0], "TrimSpace")
	if !ok || len(inner.Args) != 1 {
		return false
	}
	return a.objectOf(inner.Args[0]) == parameter
}

// normalizeStringsCall reports whether expr is a call of the modeled package's
// op behind the package's own qualifier and without an ellipsis.
func (a *analyzer) normalizeStringsCall(expr ast.Expr, op string) (*ast.CallExpr, bool) {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != op || !a.normalizeStringsQualifier(selector) {
		return nil, false
	}
	if call.Ellipsis.IsValid() {
		return nil, false
	}
	return call, true
}

// normalizeSuffixAssignment checks one assignment of the shape
//
//	s = strings.TrimSuffix(s, affix)
//
// as one modeled TrimSuffix call over the parameter and a source-fixed affix.
// stringAffixArguments checks the arity, the ellipsis, the parameter and the
// affix together, so no rule is expanded here.
func (a *analyzer) normalizeSuffixAssignment(assign *ast.AssignStmt, declaration *ast.FuncDecl,
	parameter *types.Var) bool {
	if !a.normalizeAssignmentToParameter(assign, parameter) {
		return false
	}
	call, ok := a.normalizeStringsCall(assign.Rhs[0], "TrimSuffix")
	if !ok {
		return false
	}
	_, _, refused := a.stringAffixArguments("TrimSuffix", declaration, call)
	return refused == ""
}

// normalizeStringsQualifier reports whether a selector's plain qualifier is
// bound by the checker to the package this file imports as strings. The
// binding is the checker's own *types.PkgName and never the qualifier's
// spelling, so an alias is accepted and a local declaration of the same name
// is not the package.
func (a *analyzer) normalizeStringsQualifier(selector *ast.SelectorExpr) bool {
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	return ok && binding.Imported() != nil && binding.Imported().Path() == stringAffixPath
}

// These assumptions describe the imported operations without loading them.
const normalizeSignatureAssumption = "the import of strings was not loaded, so the model assumes the standard " +
	"signatures of strings.TrimSpace, strings.ToLower and strings.TrimSuffix, and that each call completes " +
	"successfully with a result the string representation can hold"

// normalizeScanClauses is the scan cost model both rules state: what the two
// modeled scans charge and what the degenerate inputs pay.
const normalizeScanClauses = "the scan cost model has the modeled TrimSpace process the bytes it removes " +
	"plus bounded overhead and the modeled ToLower scan every remaining byte even when unchanged, with bounded " +
	"work per rune or invalid byte and amortized linear output construction while the UTF-8 width can change"

const normalizeScanAssumption = normalizeScanClauses +
	", and the fixed suffix and its constant-time descriptor add bounded cost only in the invocation, and " +
	"claims no guarantee about Go allocation or run-time behavior"

// The direct return calls no suffix operation and performs no store, so its
// assumptions name only the two modeled calls and drop the suffix clause.
const normalizeDirectSignatureAssumption = "the import of strings was not loaded, so the model assumes the standard " +
	"signatures of strings.TrimSpace and strings.ToLower, and that each call completes " +
	"successfully with a result the string representation can hold"

const normalizeDirectScanAssumption = normalizeScanClauses +
	" and claims no guarantee about Go allocation or run-time behavior"

// normalizeAssumptions returns the pair of preconditions as a fresh slice, so
// the invocation and the first assignment never share one.
func normalizeAssumptions() []string {
	return []string{normalizeSignatureAssumption, normalizeScanAssumption}
}

// normalizeDirectAssumptions returns the direct return's pair of preconditions
// as a fresh slice, so the return and the declaration never share one.
func normalizeDirectAssumptions() []string {
	return []string{normalizeDirectSignatureAssumption, normalizeDirectScanAssumption}
}

// normalizeScanCostEvidence states the scan cost model every target shares:
// what each operation charges and what the degenerate inputs pay. It builds a
// fresh slice per call.
func normalizeScanCostEvidence(dimension Dimension) []string {
	return []string{
		"the modeled " + stringAffixPath + ".TrimSpace processes the bytes it removes plus bounded overhead and " +
			"the modeled " + stringAffixPath + ".ToLower scans every remaining byte even when unchanged, and " +
			"removed plus remaining bytes equal the entry byte length " + dimension.Symbol,
		"an all-whitespace input pays for trimming its bytes and an empty input pays the constant setup, and " +
			"the scan does bounded work per rune or invalid byte with amortized linear output construction " +
			"while the UTF-8 width can change",
	}
}

// normalizeCostEvidence states the scan cost model both targets share: what
// each operation charges, what the degenerate inputs pay, where the suffix and
// descriptor cost is charged and that nothing is promised about allocation. It
// builds a fresh slice per call.
func normalizeCostEvidence(dimension Dimension) []string {
	return append(normalizeScanCostEvidence(dimension),
		"the fixed suffix and its constant-time descriptor add bounded cost only in the invocation",
		"the model makes no allocation promise")
}

// normalizeDeclarationEvidence names what the invocation's bound rests on: the
// source-fixed body, the checker's own qualifier binding, the size the bound is
// stated in, the shared scan cost model, and the absence of a separate linear
// bound on the nested calls. It builds a fresh slice per call.
func normalizeDeclarationEvidence(dimension Dimension) []string {
	evidence := []string{
		"the source fixes the whole body: the first assignment chains the two scan operations over the " +
			"parameter, the second assignment trims a source-fixed suffix and the return hands the parameter back",
		"the qualifier of every modeled call is bound by the checker to the package this file imports as " +
			stringAffixPath,
		dimension.Symbol + " is the input's byte length on entry, before any operation removes a byte",
	}
	evidence = append(evidence, normalizeCostEvidence(dimension)...)
	return append(evidence,
		"the nested calls earn no linear bound of their own: their scan is accounted for inside the first "+
			"assignment and the invocation it belongs to")
}

// normalizeAssignmentEvidence names what the first assignment's bound rests on,
// inclusive of its right-hand side: the source-fixed assignment, the shared
// scan cost model. It builds a fresh slice per call, so the invocation and the
// first assignment never share one.
func normalizeAssignmentEvidence(dimension Dimension) []string {
	evidence := []string{
		"the source fixes the first assignment: one call of the modeled " + stringAffixPath + ".TrimSpace inside " +
			"one call of the modeled " + stringAffixPath + ".ToLower over the parameter itself by the checker's own object",
		"the bound includes evaluating that right-hand side, so the nested calls carry no linear bound of their own",
		dimension.Symbol + " is the input's byte length on entry, so the scan of the right-hand side is linear " +
			"in it and the store adds constant work",
	}
	return append(evidence, normalizeCostEvidence(dimension)...)
}

// normalizeDirectDeclarationEvidence names what the direct invocation's bound
// rests on: the source-fixed body, the checker's own qualifier binding, the
// size the bound is stated in, the shared scan cost model, and the absence of
// a separate linear bound on the nested calls. It builds a fresh slice per
// call.
func normalizeDirectDeclarationEvidence(dimension Dimension) []string {
	evidence := []string{
		"the source fixes the whole body: the single return chains the two scan operations over the " +
			"parameter itself by the checker's own object",
		"the qualifier of every modeled call is bound by the checker to the package this file imports as " +
			stringAffixPath,
		dimension.Symbol + " is the input's byte length on entry, before any operation removes a byte",
	}
	evidence = append(evidence, normalizeScanCostEvidence(dimension)...)
	return append(evidence,
		"the nested calls earn no linear bound of their own: their scan is accounted for inside the "+
			"return and the invocation it belongs to")
}

// normalizeDirectReturnEvidence names what the direct return's bound rests on,
// inclusive of its expression: the source-fixed return and the shared scan
// cost model. It builds a fresh slice per call.
func normalizeDirectReturnEvidence(dimension Dimension) []string {
	evidence := []string{
		"the source fixes the return: one call of the modeled " + stringAffixPath + ".TrimSpace inside " +
			"one call of the modeled " + stringAffixPath + ".ToLower over the parameter itself by the checker's own object",
		"the bound includes evaluating that expression, so the nested calls carry no linear bound of their own",
		dimension.Symbol + " is the input's byte length on entry, so the scan of the returned expression is " +
			"linear in it and the return adds constant work",
	}
	return append(evidence, normalizeScanCostEvidence(dimension)...)
}

func normalizeDeclarationReason(dimension Dimension) string {
	return "the declaration performs the source-fixed normalization chain and returns the parameter, so each " +
		"invocation takes Θ(1 + " + dimension.Symbol + ") under the conditional normalization model"
}

func normalizeAssignmentReason(dimension Dimension) string {
	return "the first assignment chains the two scan operations over the parameter, so the assignment including " +
		"its right-hand side takes Θ(1 + " + dimension.Symbol + ") under the conditional normalization model"
}

func normalizeDirectDeclarationReason(dimension Dimension) string {
	return "the declaration performs the source-fixed normalization chain and returns its result, so each " +
		"invocation takes Θ(1 + " + dimension.Symbol + ") under the conditional normalization model"
}

func normalizeDirectReturnReason(dimension Dimension) string {
	return "the return chains the two scan operations over the parameter, so the return including the " +
		"evaluation of its expression takes Θ(1 + " + dimension.Symbol + ") under the conditional normalization model"
}
