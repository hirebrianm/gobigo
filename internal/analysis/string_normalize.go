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
//
// A declaration whose whole body is one direct call that forwards its own string
// parameter, unchanged, to a helper this file already modeled takes the same
// conditional bound the helper holds. With the import aliased to st:
//
//	func Wrap(n string) string { return clean(n) }
//	func clean(s string) string { return st.ToLower(st.TrimSpace(s)) }
func (a *analyzer) composeStringNormalize(declaration *ast.FuncDecl) (classification, bool) {
	// The helper index holds every body this file's recognition accepted, so a
	// modeled helper publishes its proof from the index and no declaration is
	// recognized twice during the traversal.
	if declaration != nil && declaration.Body != nil {
		if function, ok := a.evidence.defs[declaration.Name].(*types.Func); ok && function != nil {
			if form, indexed := a.normalizeHelpers[function]; indexed {
				return a.publishNormalizeForm(form), true
			}
		}
	}
	// Only a file that models a helper can hold a caller forwarding to one.
	if len(a.normalizeHelpers) == 0 {
		return classification{}, false
	}
	return a.composeForwardedNormalize(declaration)
}

// publishNormalizeForm writes the modeled helper's memo and states the bound the
// helper's own shape holds, in the helper's own dimension.
func (a *analyzer) publishNormalizeForm(form normalizeForm) classification {
	a.modeledOperation = true
	dimension := concatDimension(form.parameter)
	// Each target gets its own classification, so no evidence slice, assumption
	// slice or reason is shared between the invocation and the statement that
	// holds the body's cost. The walk visits that statement after the declaration,
	// so the memo is written here.
	if form.shape == normalizeShapeSuffix {
		a.statements[form.statement] = conditionalLinear(
			normalizeAssignmentEvidence(dimension), normalizeAssumptions(), dimension,
			normalizeAssignmentReason(dimension))
		return conditionalLinear(
			normalizeDeclarationEvidence(dimension), normalizeAssumptions(), dimension,
			normalizeDeclarationReason(dimension))
	}
	a.statements[form.statement] = conditionalLinear(
		normalizeDirectReturnEvidence(dimension), normalizeDirectAssumptions(), dimension,
		normalizeDirectReturnReason(dimension))
	return conditionalLinear(
		normalizeDirectDeclarationEvidence(dimension), normalizeDirectAssumptions(), dimension,
		normalizeDirectDeclarationReason(dimension))
}

// normalizeShape says which of the two modeled normalization bodies a helper
// holds, so a caller forwarding to it reuses exactly that body's assumptions.
type normalizeShape uint8

const (
	// normalizeShapeSuffix is the three-statement body: the case assignment, the
	// fixed suffix assignment and the return of the parameter.
	normalizeShapeSuffix normalizeShape = iota + 1
	// normalizeShapeDirect is the single return holding the chain.
	normalizeShapeDirect
)

// indexNormalizeHelpers records the two modeled bodies by function identity, and
// only for a declaration the shared semantic premise admits: a helper it refuses
// models no bound a caller may forward to. Recognition never follows calls or
// publishes results. This keeps the index independent of declaration order and
// excludes forwarding chains.
//
// The pass runs after the broken-name closure over the whole selection, exactly
// where the leaf, method and scan indexes run, so the premise a helper is admitted
// under reads the same closed indexes every proof reads. Only a file that models
// the strings import holds an index at all, which is what keeps a forwarded
// normalization same-file only.
func (a *analyzer) indexNormalizeHelpers(parsed *ast.File) {
	if !a.bindsStringsImport {
		return
	}
	if a.normalizeHelpers == nil {
		a.normalizeHelpers = map[*types.Func]normalizeForm{}
	}
	for _, declaration := range parsed.Decls {
		funcDecl, ok := declaration.(*ast.FuncDecl)
		if !ok || funcDecl.Body == nil {
			continue
		}
		function, ok := a.evidence.defs[funcDecl.Name].(*types.Func)
		if !ok || function == nil {
			continue
		}
		if _, valid := a.semanticValidity(funcDecl); !valid {
			continue
		}
		form, ok := a.recognizeNormalize(funcDecl)
		if !ok {
			continue
		}
		a.normalizeHelpers[function] = form
	}
}

// normalizeForm is one recognized modeled normalization body.
type normalizeForm struct {
	// parameter is the helper's own string parameter, by the checker's object.
	parameter *types.Var
	// shape says which of the two bodies the helper holds.
	shape normalizeShape
	// statement holds the body's whole cost: the direct body's only return, or the
	// suffix body's first assignment. The walk visits it after the declaration, so
	// the composer writes its memo there.
	statement ast.Stmt
}

// recognizeNormalize reports the modeled normalization body of one declaration:
// the parameter the two scan operations run over, the shape the body has and the
// statement that holds the body's cost.
//
// Recognition is side-effect-free. It reads the tree, the checker's bindings and
// the signature, and it never classifies a statement, sets the modeled operation
// flag, writes a memo or follows a call into another declaration. That lets the
// helper index run it once before any traversal and lets the composer publish
// each helper's proof from the index without recognizing a body twice. The shared
// semantic premise is the index's to read, and it admits no helper the premise
// refuses.
func (a *analyzer) recognizeNormalize(declaration *ast.FuncDecl) (normalizeForm, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Name.Name == "_" ||
		!a.bindsStringsImport {
		return normalizeForm{}, false
	}
	// The signature is the modeled one with the predeclared string on both
	// sides: one named nonblank string parameter and one unnamed string
	// result, with no receiver, no type parameter and no variadic field.
	if !a.modeledSignature(declaration, types.Typ[types.String], types.Typ[types.String]) {
		return normalizeForm{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return normalizeForm{}, false
	}
	body := declaration.Body.List
	if len(body) == 1 {
		// Only the combined scan earns a linear bound. The calls remain unknown.
		closing, ok := body[0].(*ast.ReturnStmt)
		if !ok || len(closing.Results) != 1 || !a.normalizeChainExpression(closing.Results[0], parameter) {
			return normalizeForm{}, false
		}
		return normalizeForm{parameter: parameter, shape: normalizeShapeDirect, statement: closing}, true
	}
	if len(body) != 3 {
		return normalizeForm{}, false
	}
	first, ok := body[0].(*ast.AssignStmt)
	if !ok {
		return normalizeForm{}, false
	}
	second, ok := body[1].(*ast.AssignStmt)
	if !ok {
		return normalizeForm{}, false
	}
	closing, ok := body[2].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 || a.objectOf(closing.Results[0]) != parameter {
		return normalizeForm{}, false
	}
	if !a.normalizeCaseAssignment(first, parameter) {
		return normalizeForm{}, false
	}
	if !a.normalizeSuffixAssignment(second, declaration, parameter) {
		return normalizeForm{}, false
	}
	return normalizeForm{parameter: parameter, shape: normalizeShapeSuffix, statement: first}, true
}

// composeForwardedNormalize admits a declaration whose whole body is one return of
// one direct call that forwards the caller's own string parameter, unchanged, to a
// normalization helper this file already modeled, and charges the helper's cost to
// the caller in the caller's own size.
//
// The declaration and its one return each take the conditional Θ(1 + m) bound the
// helper's shape holds, under exactly that shape's assumptions. The call earns no
// bound of its own: the helper's scan is charged once, inside the invocation and
// the return that carry it, so no isolated call proof is added.
func (a *analyzer) composeForwardedNormalize(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Name.Name == "_" {
		return classification{}, false
	}
	// The declaration's own record is withheld at its entry. This keeps the local
	// records the proof writes from inheriting a bound the premise refuses.
	if _, valid := a.semanticValidity(declaration); !valid {
		return classification{}, false
	}
	// The caller is held to the modeled signature, so its one parameter and its one
	// result are the predeclared string the helper takes and returns.
	if !a.modeledSignature(declaration, types.Typ[types.String], types.Typ[types.String]) {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 1 {
		return classification{}, false
	}
	closing, ok := body[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok {
		return classification{}, false
	}
	identifier, ok := call.Fun.(*ast.Ident)
	if !ok {
		return classification{}, false
	}
	callee, ok := a.evidence.object(identifier).(*types.Func)
	if !ok || callee == nil {
		return classification{}, false
	}
	// Only the two original normalization forms are indexed.
	form, indexed := a.normalizeHelpers[callee]
	if !indexed {
		return classification{}, false
	}
	shape := form.shape
	parameter, ok := a.forwardedNormalizeArgument(declaration, call)
	if !ok {
		return classification{}, false
	}
	dimension := concatDimension(parameter)
	name := callee.Name()
	// The walk visits the return after the declaration, so the memo is written
	// here, and each target gets its own classification, so no evidence slice or
	// assumption slice is shared between the invocation and the return.
	a.statements[closing] = conditionalLinear(
		a.normalizeForwardEvidence(name, shape, parameter, dimension),
		normalizeShapeAssumptions(shape), dimension,
		normalizeForwardReturnReason(name, parameter, dimension))
	return conditionalLinear(
		a.normalizeForwardEvidence(name, shape, parameter, dimension),
		normalizeShapeAssumptions(shape), dimension,
		normalizeForwardDeclarationReason(name, parameter, dimension)), true
}

// forwardedNormalizeArgument checks that one call hands the declaration's own
// parameter, unchanged, to its callee: no ellipsis, exactly one argument, and that
// argument a plain identifier the checker resolved to the parameter itself. A
// conversion, a nested call, a selector, a second parameter and every other
// transformed argument are refused, because the bound is stated in the bytes the
// invocation received and only the parameter's own object establishes that the
// helper receives those same bytes.
func (a *analyzer) forwardedNormalizeArgument(declaration *ast.FuncDecl,
	call *ast.CallExpr) (*types.Var, bool) {
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return nil, false
	}
	if call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return nil, false
	}
	// objectOf refuses every expression that is not a plain identifier, so the
	// parameter's own object alone establishes the unchanged argument.
	if a.objectOf(call.Args[0]) != parameter {
		return nil, false
	}
	return parameter, true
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

// normalizeShapeAssumptions returns the modeled pair of preconditions of one shape
// as a fresh slice, so a forwarded caller carries exactly the assumptions of the
// helper body it forwards to and never shares one slice with another target.
func normalizeShapeAssumptions(shape normalizeShape) []string {
	if shape == normalizeShapeSuffix {
		return normalizeAssumptions()
	}
	return normalizeDirectAssumptions()
}

// normalizeForwardEvidence accounts for one call in the caller's dimension.
func (a *analyzer) normalizeForwardEvidence(name string, shape normalizeShape,
	parameter *types.Var, dimension Dimension) []string {
	// The shape the helper holds decides what the caller's bound includes, so the
	// suffix clause appears only for the suffix shape.
	charges := "the helper's whole body is the chain of the two modeled scan operations over its own parameter, " +
		"so it charges those scans and bounded overhead"
	if shape == normalizeShapeSuffix {
		charges = "the helper's whole body is the case assignment, the fixed suffix assignment and the return " +
			"of its parameter, so it charges those scans, the fixed suffix comparison and bounded overhead"
	}
	evidence := []string{
		"the source fixes the whole body: the single statement is one return of one direct call of " + name,
		"the call resolves to " + name + " in " + a.calleeScope() + ", a free function declaration the " +
			"normalization model already proved",
		"the argument " + parameter.Name() + " is the caller's own parameter by the checker's own object and is " +
			"passed unchanged, so the helper normalizes the same bytes this invocation received",
		charges,
		dimension.Symbol + " is the input's byte length on entry, before any operation removes a byte",
		"the invocation performs no scan and no traversal of its own: passing one string and returning one " +
			"string copy a fixed-size descriptor and add constant work",
	}
	evidence = append(evidence, normalizeScanCostEvidence(dimension)...)
	return append(evidence,
		"the helper's nested calls earn no linear bound of their own: their scan is charged once, inside this "+
			"invocation and the return that carries it")
}

func normalizeForwardDeclarationReason(name string, parameter *types.Var, dimension Dimension) string {
	return "the declaration forwards " + parameter.Name() + " to " + name + ", which performs the source-fixed " +
		"normalization, so each invocation takes Θ(1 + " + dimension.Symbol + ") under the conditional " +
		"normalization model"
}

func normalizeForwardReturnReason(name string, parameter *types.Var, dimension Dimension) string {
	return "the return hands " + parameter.Name() + " to " + name + ", which performs the source-fixed " +
		"normalization, so the return including the evaluation of its expression takes Θ(1 + " + dimension.Symbol +
		") under the conditional normalization model"
}
