package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
	"math"
)

// stringCount holds the counter one plain count adds into, the statements that follow
// the counter's initialization, and whether that counter is the named result.
type stringCount struct {
	counter *types.Var
	// named reports that the counter is the declaration's own named result, which is
	// what makes a bare return hand back the counter as well.
	named bool
	body  []ast.Stmt
}

// The loop counts runes. One step consumes one to four bytes, so for
// a byte length n there are at least ceil(n/4) and at most n steps.
//
// The closing statement has to hand back the counter whatever the loop shape is,
// and that check runs once, before any shape dispatches, so no shape proves a
// count the declaration never returns. The unbound range keeps its original
// behavior under a blank function name; the two counter forms added beside it
// refuse that name, which provides no callable binding, but only after the
// unbound form has been checked.
func (a *analyzer) composeStringRange(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || declaration.Recv != nil ||
		!a.stringCountSignature(declaration) || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return classification{}, false
	}
	count, ok := a.stringCountStorage(declaration)
	if !ok || len(count.body) != 2 {
		return classification{}, false
	}
	if !a.stringCountReturn(count.body[1], count) {
		return classification{}, false
	}
	switch loop := count.body[0].(type) {
	case *ast.RangeStmt:
		if a.stringCounted(loop, parameter, count.counter) {
			dimension := stringCountDimension(parameter, count.counter)
			// The loop's own per-entry cost is this very proof, so it is recorded for the
			// statement the traversal reaches afterwards instead of being left unknown.
			a.statements[loop] = linear(stringCountLoopEvidence(dimension), dimension,
				stringCountLoopReason(dimension))
			// The declaration also states its logical storage beside the time bound; the loop
			// statement carries no storage measure.
			classified := linear(stringCountDeclarationEvidence(dimension), dimension,
				stringCountDeclarationReason(dimension))
			classified.space = fixedLocalSpace(stringCountReuseFact)
			return classified, true
		}
		if declaration.Name.Name == "_" {
			return classification{}, false
		}
		if class, ok := a.composeStringMatchCount(loop, count, parameter); ok {
			return class, true
		}
	case *ast.ForStmt:
		if declaration.Name.Name == "_" {
			return classification{}, false
		}
		if class, ok := a.composeStringIndexedCount(loop, count, parameter); ok {
			return class, true
		}
	}
	return classification{}, false
}

// composeStringIndexedCount proves the indexed byte counters over one plain string:
// the strict `for i := 0; i < len(s); i++` header — the shared strict header and the
// exact built-in len over that very parameter — whose whole body is either the
// counter's one-step increment, charging exactly one byte step and exactly one
// increment per index value, or one if with no init and no else guarding a single
// such increment behind an equality between the byte at that loop's own index and a
// source-fixed literal, charging at most one increment per step.
//
// The shape and symbol checks run before anything is classified, so a refused shape
// leaves no new evidence behind. The proof rests on the built-in len the guard reads,
// so the guard's own constant classification is inspected as a copy and settled
// against the analyzer's active-set evidence when it holds any, exactly as
// rangeConstant settles a copy; the growing bound is never settled here. An
// established guard yields an established loop and declaration beside the storage
// record, and a residual premise rides on both.
func (a *analyzer) composeStringIndexedCount(loop *ast.ForStmt, count stringCount,
	parameter *types.Var) (classification, bool) {
	index, bound, ok := a.strictLoopHeader(loop)
	if !ok || !a.indexedLengthGuard(bound, parameter) {
		return classification{}, false
	}
	dimension, ok := stringTraversalDimension(parameter, count.counter, index)
	if !ok {
		return classification{}, false
	}
	guard, ok := a.stringLengthGuardCost(a.classifyExpr(loop.Cond))
	if !ok {
		return classification{}, false
	}
	guarded, ok := a.stringIndexedBody(loop.Body, count.counter, parameter, index)
	if !ok {
		return classification{}, false
	}
	// The guard's resolved evidence rides on the loop and the declaration alike, so
	// each states the len premise it actually rests on in the wording it resolved to.
	evidence := append(stringIndexedLoopEvidence(dimension, guarded), guard.Evidence...)
	declared := append(stringIndexedDeclarationEvidence(dimension, guarded), guard.Evidence...)
	if guard.Certainty == CertaintyEstablished {
		a.statements[loop] = linear(evidence, dimension, stringIndexedLoopReason(dimension, guarded))
		classified := linear(declared, dimension, stringCountDeclarationReason(dimension))
		classified.space = fixedLocalSpace(stringIndexedReuseFact)
		return classified, true
	}
	a.statements[loop] = conditionalLinear(evidence, guard.Assumptions, dimension,
		stringIndexedLoopReason(dimension, guarded))
	return conditionalLinear(declared, guard.Assumptions, dimension,
		stringCountDeclarationReason(dimension)), true
}

// stringIndexedBody checks the indexed loop's whole body and reports whether it
// guards the increment. The unguarded body is the counter's one-step increment and
// nothing else, which reads no byte at all; the guarded body is the shared one-if
// shape with the loop's own indexed byte behind the equality.
func (a *analyzer) stringIndexedBody(body *ast.BlockStmt, counter, parameter, index *types.Var) (bool, bool) {
	if a.counterStepBody(body, counter) {
		return false, constantPerExecution(a.classifyStatement(body.List[0]))
	}
	return true, a.guardedIncrementBody(body, counter, func(expr ast.Expr) bool {
		return a.indexedTerm(expr, parameter, index)
	})
}

// guardedIncrementBody accepts the one guarded body the counter rules admit: one if
// with no init and no else holding the counter's one-step increment behind one exact
// equality between the guarded operand and a checked, representable source-fixed
// literal, in either operand order. The caller supplies how the guarded side matches
// the loop's own object — the byte at the loop's index or the step's rune.
func (a *analyzer) guardedIncrementBody(body *ast.BlockStmt, counter *types.Var,
	matches func(ast.Expr) bool) bool {
	_, condition, increment, ok := conditionalBody(body)
	if !ok || !a.stringMatchedEquality(condition, matches) || !constantPerExecution(a.classifyExpr(condition)) {
		return false
	}
	return a.counterStep(increment, counter) && constantPerExecution(a.classifyStatement(increment))
}

// composeStringMatchCount proves the guarded range counter: a `for _, r := range s`
// header over the original string parameter — a blank key and a fresh rune value —
// whose whole body is the shared guarded increment behind an equality between that
// rune and a checked, representable source-fixed literal.
//
// A rune named like the parameter would shadow it inside the loop, so the size the
// definition names would no longer be the size the body reads, and the shape is
// refused. The shape and symbol checks run before anything is classified, so a
// refused shape leaves no new evidence behind.
//
// Ranging over a string reads no built-in, so this proof needs no len premise and
// stays established even where the checked set is not complete. The steps are rune
// steps, distinct from the indexed form's byte steps: between ceil(n/4) and n of
// them for n bytes, and the counter gains at most one per step.
func (a *analyzer) composeStringMatchCount(loop *ast.RangeStmt, count stringCount,
	parameter *types.Var) (classification, bool) {
	if loop.Key == nil || loop.Tok != token.DEFINE {
		return classification{}, false
	}
	blank, ok := loop.Key.(*ast.Ident)
	if !ok || blank.Name != "_" {
		return classification{}, false
	}
	ident, ok := loop.Value.(*ast.Ident)
	if !ok {
		return classification{}, false
	}
	value, ok := a.evidence.defs[ident].(*types.Var)
	if !ok || value == nil || !types.Identical(value.Type(), types.Typ[types.Int32]) {
		return classification{}, false
	}
	if a.objectOf(loop.X) != parameter || value.Name() == parameter.Name() {
		return classification{}, false
	}
	dimension, ok := stringTraversalDimension(parameter, count.counter, value)
	if !ok {
		return classification{}, false
	}
	if !a.guardedIncrementBody(loop.Body, count.counter, func(expr ast.Expr) bool {
		return a.objectOf(expr) == value
	}) {
		return classification{}, false
	}
	a.statements[loop] = linear(stringMatchedLoopEvidence(dimension), dimension,
		stringMatchedLoopReason(dimension))
	classified := linear(stringMatchedDeclarationEvidence(dimension), dimension,
		stringCountDeclarationReason(dimension))
	classified.space = fixedLocalSpace(stringCountReuseFact)
	return classified, true
}

// stringLengthGuardCost inspects a copy of the classification of one loop guard
// reading len over the string parameter and returns the settled bound itself. It
// requires exactly the one shape the string length rule states — a conditional
// Θ(1) with real evidence whose single assumption is the named len premise —
// which the rule states even under a complete active set, so the copy is settled
// against the analyzer's evidence here, the way rangeConstant settles a copy; the
// growing bound is never settled here.
func (a *analyzer) stringLengthGuardCost(class classification) (Bound, bool) {
	bound := class.bound
	if bound.Kind != Theta || bound.Growth != GrowthConstant || bound.Expression != "1" ||
		!hasEvidence(bound.Evidence) || bound.Certainty != CertaintyConditional ||
		len(bound.Assumptions) != 1 || bound.Assumptions[0] != lenNamedShadowAssumption {
		return Bound{}, false
	}
	if a.settled != nil {
		settleActiveSetAssumption(&bound, a.settled)
	}
	return bound, true
}

// stringMatchedEquality reports whether one comparison is an exact equality between
// the guarded expression and a checked, representable literal, in either operand
// order: the guarded side satisfies the supplied identity match and the other side
// is a character or integer literal the guarded operand's type represents. Another
// operator, a dynamic operand and an out-of-range literal are each refused.
func (a *analyzer) stringMatchedEquality(condition *ast.BinaryExpr, guarded func(ast.Expr) bool) bool {
	if condition.Op != token.EQL {
		return false
	}
	left, right := ast.Unparen(condition.X), ast.Unparen(condition.Y)
	return (guarded(left) && a.checkedLiteralFor(right, left)) ||
		(guarded(right) && a.checkedLiteralFor(left, right))
}

// checkedLiteralFor reports whether an expression is a character or integer literal
// whose value the guarded operand's type represents. The syntax half is the shared
// checkedLiteral; the range half refuses a literal too large or too small for the
// byte or rune it is compared with, so the proof never rests on a comparison the
// source could not have compiled.
func (a *analyzer) checkedLiteralFor(literal, operand ast.Expr) bool {
	parsed, ok := literal.(*ast.BasicLit)
	if !ok || !checkedLiteral(literal) {
		return false
	}
	basic, ok := types.Unalias(a.evidence.typeOf(operand)).(*types.Basic)
	if !ok {
		return false
	}
	value := a.evidence.types[parsed].Value
	if value == nil || value.Kind() != gobconstant.Int {
		return false
	}
	count, ok := gobconstant.Int64Val(value)
	if !ok {
		return false
	}
	switch basic.Kind() {
	case types.Uint8:
		return count >= 0 && count <= math.MaxUint8
	case types.Int32:
		return count >= math.MinInt32 && count <= math.MaxInt32
	default:
		return false
	}
}

// stringCountReuseFact is the clause this rule adds to the two storage facts every
// record shares.
const stringCountReuseFact = "the range keeps only a bounded decoder state, every pass reuses that one " +
	"fixed-width int counter in place, and the count never exceeds the string's byte length, within MaxInt " +
	"even for invalid UTF-8, so no pass adds logical output beyond the returned value"

// stringIndexedReuseFact is the clause the indexed forms state beside the two shared
// storage facts: the loop keeps one fixed-width index and one fixed-width counter
// live across its steps.
const stringIndexedReuseFact = "the loop keeps one fixed-width int index and one fixed-width int counter " +
	"live across its steps, and the count never exceeds the string's byte length, within MaxInt, " +
	"so no pass adds logical output beyond the returned value"

// Require the predeclared string and int by object identity.
func (a *analyzer) stringCountSignature(declaration *ast.FuncDecl) bool {
	typ := declaration.Type
	if typ.TypeParams != nil {
		return false
	}
	params := typ.Params.List
	if len(params) != 1 || len(params[0].Names) != 1 || params[0].Names[0].Name == "_" ||
		!a.isPredeclared(params[0].Type, types.Typ[types.String]) {
		return false
	}
	results := typ.Results
	return results != nil && len(results.List) == 1 && len(results.List[0].Names) <= 1 &&
		a.isPredeclared(results.List[0].Type, types.Typ[types.Int])
}

// A named result already starts at zero. A local must be initialized here.
func (a *analyzer) stringCountStorage(declaration *ast.FuncDecl) (stringCount, bool) {
	body := declaration.Body.List
	if len(body) == 0 {
		return stringCount{}, false
	}
	if _, isLoop := body[0].(*ast.RangeStmt); isLoop {
		if len(body) != 2 {
			return stringCount{}, false
		}
		function, _ := a.evidence.defs[declaration.Name].(*types.Func)
		if function == nil {
			return stringCount{}, false
		}
		result := function.Signature().Results().At(0)
		if result.Name() == "" {
			return stringCount{}, false
		}
		return stringCount{counter: result, named: true, body: body}, true
	}
	if len(body) != 3 {
		return stringCount{}, false
	}
	if variable, ok := a.zeroedPrelude(body[0], declaration, body[1]); ok {
		return stringCount{counter: variable, body: body[1:]}, true
	}
	return stringCount{}, false
}

// varZeroedLocal returns the object of a `var n int` declaration with no initializer,
// which is fixed-width storage the body declares ahead of its loop.
func (a *analyzer) varZeroedLocal(statement ast.Stmt, declaration *ast.FuncDecl, loop ast.Node) (*types.Var, bool) {
	generation, ok := statement.(*ast.DeclStmt)
	if !ok {
		return nil, false
	}
	declared, ok := generation.Decl.(*ast.GenDecl)
	if !ok || declared.Tok != token.VAR || declared.Lparen.IsValid() || len(declared.Specs) != 1 {
		return nil, false
	}
	spec, ok := declared.Specs[0].(*ast.ValueSpec)
	if !ok || len(spec.Names) != 1 || spec.Names[0].Name == "_" || len(spec.Values) != 0 ||
		!a.isPlainInt(spec.Type) {
		return nil, false
	}
	variable, ok := a.evidence.defs[spec.Names[0]].(*types.Var)
	if !ok || variable == nil || !variable.Pos().IsValid() ||
		variable.Pos() <= declaration.Body.Lbrace || variable.Pos() >= loop.Pos() {
		return nil, false
	}
	return variable, true
}

// stringCounted reports whether the loop is an unbound range over that very parameter
// whose whole body is one increment of that very counter.
func (a *analyzer) stringCounted(loop *ast.RangeStmt, parameter, counter *types.Var) bool {
	if loop.Key != nil || loop.Value != nil || a.objectOf(loop.X) != parameter {
		return false
	}
	if loop.Body == nil || len(loop.Body.List) != 1 {
		return false
	}
	increment := loop.Body.List[0]
	if !a.counterStep(increment, counter) {
		return false
	}
	return constantPerExecution(a.classifyStatement(increment))
}

// stringCountReturn reports whether the closing statement hands back the counter and
// nothing else. A bare return is only that where the counter is the named result.
func (a *analyzer) stringCountReturn(statement ast.Stmt, count stringCount) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok {
		return false
	}
	if len(returnStatement.Results) == 0 {
		return count.named
	}
	return a.returnsAccumulator(returnStatement, count.counter)
}

// StringByteSymbols names the two symbols a byte length over a parameter of the given
// name may carry: the first of n, m and k the parameter does not own, and the next one
// after it. It is the closed set both scopes share — the dimension here picks from it
// and the QA byte-length check admits from it — so the two cannot drift apart.
func StringByteSymbols(parameter string) (first, alternate string) {
	switch parameter {
	case "n":
		return "m", "k"
	case "m":
		return "n", "k"
	default:
		return "n", "m"
	}
}

// stringCountDimension states the byte length in a symbol the declaration does not
// already use for its counter, in the exact "<symbol> = len(<parameter>) in bytes" form
// the QA check recognizes for this rule alone. The suffix keeps the byte length
// distinct from the rune count the loop performs.
func stringCountDimension(parameter, counter *types.Var) Dimension {
	first, alternate := StringByteSymbols(parameter.Name())
	symbol := first
	if counter.Name() == first {
		symbol = alternate
	}
	return byteLengthDimension(parameter, symbol)
}

// stringTraversalDimension states the byte length in one of the two symbols
// StringByteSymbols permits that neither the counter nor the one loop variable owns,
// so the definition never reads as though one letter named two different quantities.
// It refuses the form when the source occupies both permitted symbols.
func stringTraversalDimension(parameter, counter, loopVar *types.Var) (Dimension, bool) {
	first, alternate := StringByteSymbols(parameter.Name())
	for _, symbol := range []string{first, alternate} {
		if (counter == nil || counter.Name() != symbol) && (loopVar == nil || loopVar.Name() != symbol) {
			return byteLengthDimension(parameter, symbol), true
		}
	}
	return Dimension{}, false
}

func stringCountLoopReason(dimension Dimension) string {
	return "the range scans all bytes of " + dimension.Name + " with fixed setup and bounded work per step"
}

func stringCountLoopEvidence(dimension Dimension) []string {
	return []string{
		"the loop counts runes in the original string parameter",
		stringStepEvidence(dimension),
		"the range has a fixed setup cost even for an empty string",
	}
}

func stringCountDeclarationReason(dimension Dimension) string {
	return "one complete pass over " + dimension.Name + " plus constant work to initialize and return the counter"
}

func stringCountDeclarationEvidence(dimension Dimension) []string {
	return []string{
		"every invocation counts runes in the original string parameter with one increment per step",
		stringStepEvidence(dimension),
		"zeroing and returning the counter take constant time, including for empty input",
	}
}

func stringStepEvidence(dimension Dimension) string {
	return "each step consumes between one and four bytes. An invalid UTF-8 encoding advances by one byte. " +
		"For " + dimension.Symbol + " bytes the number of steps lies between ceil(" + dimension.Symbol +
		"/4) and " + dimension.Symbol
}

func stringIndexedLoopReason(dimension Dimension, guarded bool) string {
	if guarded {
		return "the loop scans all " + dimension.Symbol + " bytes with fixed setup, one in-bounds byte " +
			"comparison per step and at most one increment per step"
	}
	return "the loop scans all " + dimension.Symbol + " bytes with fixed setup, one index advance and one " +
		"increment per step, reading no byte"
}

// stringIndexedLoopEvidence states the indexed form's proof: the strict index advances
// without wrapping, the step count is exactly the byte length, and the unguarded body
// reads no byte while charging one increment per step, or the guarded body reads the
// byte at the index in bounds behind one source-fixed equality. The exact all-byte
// count also names the built-in that returns the same value in constant time, under
// the premise the bound rests on.
func stringIndexedLoopEvidence(dimension Dimension, guarded bool) []string {
	evidence := []string{
		"the index is a fixed-width int that starts at zero and advances by exactly one while strictly " +
			"below len(" + dimension.Name + "), so the loop performs exactly " + dimension.Symbol +
			" index advances and the increment cannot wrap even when the length is the integer type's " +
			"maximum",
		"for " + dimension.Symbol + " bytes the loop performs exactly " + dimension.Symbol +
			" byte steps, one per index value from zero to len(" + dimension.Name + ") - 1",
	}
	if guarded {
		evidence = append(evidence,
			"each step reads the byte at that index in bounds and compares it against one source-fixed "+
				"literal guarding a single increment, so the counter gains at most one per step: between "+
				"zero and "+dimension.Symbol+" increments and no step costs more")
	} else {
		evidence = append(evidence,
			"the unguarded body reads no byte at all: every step only increments the counter, so the "+
				"count is exactly "+dimension.Symbol,
			"this exact count is what the built-in len("+dimension.Name+") returns in constant time, under "+
				"the same premise this bound rests on: that the predeclared len is not shadowed")
	}
	return append(evidence, "the loop has a fixed setup cost even for an empty string")
}

// stringIndexedDeclarationEvidence states the declaration's half of the proof. The
// built-in len guidance stays with the unguarded exact count, where it belongs, and
// the guarded form states no exact count and no such guidance.
func stringIndexedDeclarationEvidence(dimension Dimension, guarded bool) []string {
	evidence := []string{
		"every invocation scans the original string parameter with exactly one byte step per index value " +
			"from zero to len(" + dimension.Name + ") - 1",
	}
	if guarded {
		evidence = append(evidence,
			"each step guards its increment behind one source-fixed equality, so at most one increment "+
				"runs per step")
	} else {
		evidence = append(evidence,
			"each step increments the counter once, so the count is exactly "+dimension.Symbol,
			"this exact count is what the built-in len("+dimension.Name+") returns in constant time, under "+
				"the same premise this bound rests on: that the predeclared len is not shadowed")
	}
	return append(evidence, "zeroing and returning the counter take constant time, including for empty input")
}

func stringMatchedLoopReason(dimension Dimension) string {
	return "the range scans all bytes of " + dimension.Name + " with fixed setup, one constant comparison " +
		"per step and at most one increment per step"
}

func stringMatchedLoopEvidence(dimension Dimension) []string {
	return []string{
		"the loop compares the rune of each step against one source-fixed literal at constant cost",
		stringStepEvidence(dimension),
		"the body increments the counter at most once per step, so the count is between zero and the number " +
			"of steps, and the range has a fixed setup cost even for an empty string",
	}
}

func stringMatchedDeclarationEvidence(dimension Dimension) []string {
	return []string{
		"every invocation compares every rune of the original string parameter against one source-fixed " +
			"literal with at most one increment per step",
		stringStepEvidence(dimension),
		"zeroing and returning the counter take constant time, including for empty input",
	}
}

// composeStringValidation proves the complete validation scan: a fresh bool local
// set to the predeclared true, one unbound range over the original parameter
// whose whole body is a single store of the predeclared false to that local
// behind one source-fixed condition on the fresh rune. At three statements the
// body closes with a return of the local:
//
//	func Valid(s string) bool {
//	    ok := true
//	    for _, r := range s {
//	        if r < ' ' || r == 127 {
//	            ok = false
//	        }
//	    }
//	    return ok
//	}
//
// At four statements the scan is a parser's prefix: a negative guard over the
// same flag and a bounded switch over the same parameter follow, each constant
// on every path, so the declaration stays Θ(1 + n) as well. The guard and the
// switch keep their own unknown bounds.
//
// The scan checks every rune of the original string, so its cost is the same
// Θ(1 + n) in the parameter's byte length as a rune count: every step consumes
// one to four bytes and an invalid UTF-8 encoding advances by one byte. Nothing
// in the body can leave the range early, change the parameter or add work the
// steps do not cover. The proof states no exact step count, no storage and no
// count of the stores, which depend on the input's runes.
func (a *analyzer) composeStringValidation(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || declaration.Recv != nil {
		return classification{}, false
	}
	// The scan proof is the whole body at three statements, or a parser's
	// prefix at four: the guard and the switch follow the scan.
	body := declaration.Body.List
	if len(body) != 3 && len(body) != 4 {
		return classification{}, false
	}
	if !a.stringScanSignature(declaration) || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return classification{}, false
	}
	flag, ok := a.validationFlag(body[0], declaration, body[1])
	if !ok {
		return classification{}, false
	}
	loop, ok := body[1].(*ast.RangeStmt)
	if !ok || !a.validationScanned(loop, parameter, flag) {
		return classification{}, false
	}
	dimension := stringCountDimension(parameter, flag)
	classified, ok := a.stringScanTail(declaration, body, parameter, flag, dimension)
	if !ok {
		return classification{}, false
	}
	// The loop's own per-entry cost is this very proof, so it is recorded for the
	// statement the traversal reaches afterwards instead of being left unknown.
	a.statements[loop] = linear(stringValidationLoopEvidence(dimension), dimension,
		stringValidationLoopReason(dimension))
	return classified, true
}

// stringScanSignature requires the predeclared string by object identity, as the
// count rule requires its string, and one unnamed result. Each tail checks the
// result type its own returns hand back through.
func (a *analyzer) stringScanSignature(declaration *ast.FuncDecl) bool {
	typ := declaration.Type
	if typ.TypeParams != nil {
		return false
	}
	params := typ.Params.List
	if len(params) != 1 || len(params[0].Names) != 1 || params[0].Names[0].Name == "_" ||
		!a.isPredeclared(params[0].Type, types.Typ[types.String]) {
		return false
	}
	results := typ.Results
	return results != nil && len(results.List) == 1 && len(results.List[0].Names) == 0
}

// validationFlag returns the object of the fresh bool local the scan flips: a
// short declaration ahead of the loop whose one initializer is the predeclared
// true. A shadowed spelling of true is not the universe constant and is refused.
func (a *analyzer) validationFlag(statement ast.Stmt, declaration *ast.FuncDecl,
	loop ast.Node) (*types.Var, bool) {
	declare, ok := statement.(*ast.AssignStmt)
	if !ok || declare.Tok != token.DEFINE || len(declare.Lhs) != 1 || len(declare.Rhs) != 1 {
		return nil, false
	}
	name, ok := declare.Lhs[0].(*ast.Ident)
	if !ok {
		return nil, false
	}
	variable, ok := a.evidence.defs[name].(*types.Var)
	if !ok || variable == nil || !variable.Pos().IsValid() ||
		variable.Pos() <= declaration.Body.Lbrace || variable.Pos() >= loop.Pos() {
		return nil, false
	}
	if !a.predeclaredBoolean(declare.Rhs[0], "true") {
		return nil, false
	}
	return variable, true
}

// predeclaredBoolean reports whether one expression is the predeclared true or
// false constant by the checker's own object, so a declaration that shadows the
// name is refused rather than taken for the universe constant.
func (a *analyzer) predeclaredBoolean(expr ast.Expr, name string) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name != name {
		return false
	}
	predeclared := types.Universe.Lookup(name)
	return predeclared != nil && a.evidence.object(ident) == predeclared
}

// validationScanned reports whether the loop is the scan the proof describes: an
// unbound range over that very parameter with a blank key and a fresh rune
// value, whose whole body is one if — no init and no else — whose condition
// checks that rune against source-fixed literals and whose single statement
// stores the predeclared false to that very flag.
func (a *analyzer) validationScanned(loop *ast.RangeStmt, parameter, flag *types.Var) bool {
	if loop.Key == nil || loop.Value == nil || a.objectOf(loop.X) != parameter {
		return false
	}
	if blank, ok := loop.Key.(*ast.Ident); !ok || blank.Name != "_" {
		return false
	}
	ident, ok := loop.Value.(*ast.Ident)
	if !ok {
		return false
	}
	value, ok := a.evidence.defs[ident].(*types.Var)
	if !ok || value == nil || !types.Identical(value.Type(), types.Typ[types.Int32]) {
		return false
	}
	if loop.Body == nil || len(loop.Body.List) != 1 {
		return false
	}
	condition, ok := loop.Body.List[0].(*ast.IfStmt)
	if !ok || condition.Init != nil || condition.Else != nil || condition.Body == nil ||
		len(condition.Body.List) != 1 {
		return false
	}
	if !a.validationCondition(condition.Cond, value) {
		return false
	}
	store, ok := condition.Body.List[0].(*ast.AssignStmt)
	if !ok || store.Tok != token.ASSIGN || len(store.Lhs) != 1 || len(store.Rhs) != 1 ||
		a.objectOf(store.Lhs[0]) != flag {
		return false
	}
	return a.predeclaredBoolean(store.Rhs[0], "false")
}

// validationCondition accepts the scan's condition: comparisons between the
// fresh rune value and source-fixed rune or integer literals, in either order,
// combined only by && and ||, with parentheses grouping either. Every other
// expression — a call, another variable, an arithmetic operand — is refused.
func (a *analyzer) validationCondition(condition ast.Expr, value *types.Var) bool {
	switch node := ast.Unparen(condition).(type) {
	case *ast.BinaryExpr:
		switch node.Op {
		case token.LAND, token.LOR:
			return a.validationCondition(node.X, value) && a.validationCondition(node.Y, value)
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			return a.validationComparison(node, value)
		default:
			return false
		}
	default:
		return false
	}
}

// validationComparison reports whether one comparison checks the rune value
// against a source-fixed literal, on either side.
func (a *analyzer) validationComparison(node *ast.BinaryExpr, value *types.Var) bool {
	left, right := ast.Unparen(node.X), ast.Unparen(node.Y)
	return (a.objectOf(left) == value && checkedLiteral(right)) ||
		(a.objectOf(right) == value && checkedLiteral(left))
}

// checkedLiteral reports whether an expression is a rune or integer literal, the
// only operands the scan's comparisons check the rune against.
func checkedLiteral(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	return ok && (literal.Kind == token.CHAR || literal.Kind == token.INT)
}

func stringValidationLoopReason(dimension Dimension) string {
	return "the range checks every rune of " + dimension.Name + " with fixed setup and bounded work per step"
}

func stringValidationLoopEvidence(dimension Dimension) []string {
	return []string{
		"the loop checks every rune of the original string parameter against source-fixed literals",
		stringStepEvidence(dimension),
		"the range has a fixed setup cost even for an empty string",
	}
}

func stringValidationDeclarationReason(dimension Dimension) string {
	return "one complete pass over " + dimension.Name + " plus constant work to initialize and return the flag"
}

func stringValidationDeclarationEvidence(dimension Dimension) []string {
	return []string{
		"every invocation checks every rune of the original string parameter with one source-fixed condition per step",
		stringStepEvidence(dimension),
		"initializing and returning the flag take constant time, including for empty input",
	}
}

// stringScanTail proves the body the scan closes. Three statements return the
// flag through the predeclared bool result; four make it a parser, whose
// negative guard over the same flag and bounded switch over the same parameter
// each hand one constant back through the unnamed integer result, including a
// named enum.
func (a *analyzer) stringScanTail(declaration *ast.FuncDecl, body []ast.Stmt,
	parameter, flag *types.Var, dimension Dimension) (classification, bool) {
	result := declaration.Type.Results.List[0].Type
	if len(body) == 3 {
		if !a.returnsAccumulator(body[2], flag) || !a.isPredeclared(result, types.Typ[types.Bool]) {
			return classification{}, false
		}
		return linear(stringValidationDeclarationEvidence(dimension), dimension,
			stringValidationDeclarationReason(dimension)), true
	}
	if !isInteger(a.evidence.typeOf(result)) || !a.validatedSwitchGuard(body[2], flag) {
		return classification{}, false
	}
	switchStmt, ok := body[3].(*ast.SwitchStmt)
	if !ok || switchStmt.Body == nil || switchStmt.Init != nil {
		return classification{}, false
	}
	tag, ok := switchStmt.Tag.(*ast.Ident)
	if !ok || a.evidence.object(tag) != parameter {
		return classification{}, false
	}
	fallback, ok := a.switchClauses(switchStmt.Body.List, true, gobconstant.Int, nil)
	if !ok || !a.switchReturn(fallback, gobconstant.Int) {
		return classification{}, false
	}
	return linear(validatedSwitchDeclarationEvidence(dimension), dimension,
		validatedSwitchDeclarationReason(dimension)), true
}

// validatedSwitchGuard reports whether the statement after the scan is the
// negative guard: one if with no init and no else whose condition negates that
// very flag by object identity, so a shadowed spelling is refused, and whose
// single statement returns one checked constant.
func (a *analyzer) validatedSwitchGuard(statement ast.Stmt, flag *types.Var) bool {
	guard, ok := statement.(*ast.IfStmt)
	if !ok || guard.Init != nil || guard.Else != nil || guard.Body == nil || len(guard.Body.List) != 1 {
		return false
	}
	test, ok := guard.Cond.(*ast.UnaryExpr)
	if !ok || test.Op != token.NOT || a.objectOf(test.X) != flag {
		return false
	}
	return a.switchReturn(guard.Body.List[0], gobconstant.Int)
}

func validatedSwitchDeclarationReason(dimension Dimension) string {
	return "one complete pass over " + dimension.Name +
		" plus constant work to initialize and test the flag and to select one constant from the switch's fixed cases"
}

func validatedSwitchDeclarationEvidence(dimension Dimension) []string {
	return []string{
		"every invocation checks every rune of the original string parameter with one source-fixed condition per step",
		stringStepEvidence(dimension),
		"initializing the flag, testing it after the scan and selecting one constant from the switch's fixed cases " +
			"take constant time, including for empty input",
	}
}
