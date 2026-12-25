package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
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
func (a *analyzer) composeStringRange(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || declaration.Recv != nil || !a.stringCountSignature(declaration) ||
		a.declarationHasProblems(declaration) {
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
	loop, ok := count.body[0].(*ast.RangeStmt)
	if !ok || !a.stringCounted(loop, parameter, count.counter) {
		return classification{}, false
	}
	if !a.stringCountReturn(count.body[1], count) {
		return classification{}, false
	}
	dimension := stringCountDimension(parameter, count.counter)
	// The loop's own per-entry cost is this very proof, so it is recorded for the
	// statement the traversal reaches afterwards instead of being left unknown.
	a.statements[loop] = linear(stringCountLoopEvidence(dimension), dimension, stringCountLoopReason(dimension))
	// The declaration also states its logical storage beside the time bound; the loop
	// statement carries no storage measure.
	classified := linear(stringCountDeclarationEvidence(dimension), dimension,
		stringCountDeclarationReason(dimension))
	classified.space = fixedLocalSpace(stringCountReuseFact)
	return classified, true
}

// stringCountReuseFact is the clause this rule adds to the two storage facts every
// record shares.
const stringCountReuseFact = "the range keeps only a bounded decoder state, every pass reuses that one " +
	"fixed-width int counter in place, and the count never exceeds the string's byte length, within MaxInt " +
	"even for invalid UTF-8, so no pass adds logical output beyond the returned value"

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
	name := parameter.Name()
	first, alternate := StringByteSymbols(name)
	symbol := first
	if counter.Name() == first {
		symbol = alternate
	}
	return Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ") in bytes"}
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

// composeStringValidation proves a complete validation scan: a fresh bool local
// set to the predeclared true, one unbound range over the original parameter
// whose whole body is a single store of the predeclared false to that local
// behind one source-fixed condition on the fresh rune, and a return of the local.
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
// The scan checks every rune of the original string, so its cost is the same
// Θ(1 + n) in the parameter's byte length as a rune count: every step consumes
// one to four bytes and an invalid UTF-8 encoding advances by one byte. Nothing
// in the body can leave the range early, change the parameter or add work the
// steps do not cover. The proof states no exact step count, no storage and no
// count of the stores, which depend on the input's runes.
func (a *analyzer) composeStringValidation(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || declaration.Recv != nil || !a.stringValidationSignature(declaration) ||
		a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 {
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
	if !a.returnsAccumulator(body[2], flag) {
		return classification{}, false
	}
	dimension := stringCountDimension(parameter, flag)
	// The loop's own per-entry cost is this very proof, so it is recorded for the
	// statement the traversal reaches afterwards instead of being left unknown.
	a.statements[loop] = linear(stringValidationLoopEvidence(dimension), dimension,
		stringValidationLoopReason(dimension))
	return linear(stringValidationDeclarationEvidence(dimension), dimension,
		stringValidationDeclarationReason(dimension)), true
}

// Require the predeclared string and the unnamed predeclared bool by object
// identity, as the count rule requires its string and int.
func (a *analyzer) stringValidationSignature(declaration *ast.FuncDecl) bool {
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
	return results != nil && len(results.List) == 1 && len(results.List[0].Names) == 0 &&
		a.isPredeclared(results.List[0].Type, types.Typ[types.Bool])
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

// composeValidatedSwitch proves the string-to-enum parser: the complete validation
// scan, then a negative guard over the scan's flag, then a bounded switch over the
// same parameter.
//
//	func Parse(s string) Kind {
//	    ok := true
//	    for _, r := range s {
//	        if r < ' ' || r == 127 {
//	            ok = false
//	        }
//	    }
//	    if !ok {
//	        return Invalid
//	    }
//	    switch s {
//	    case "ping":
//	        return Ping
//	    default:
//	        return Invalid
//	    }
//	}
//
// The scan is the growing part and carries the validation proof itself: Θ(1 + n)
// over the original bytes, one step per one to four bytes, including empty and
// invalid UTF-8 input. The guard and the switch run after it: the guard negates
// that very flag and returns one constant, and the switch selects one constant
// from source-fixed labels, its default included. Both take constant time on
// every path, so the declaration stays Θ(1 + n). It states no storage, no exact
// step count and no search cases, and the guard and the switch keep their own
// unknown bounds.
func (a *analyzer) composeValidatedSwitch(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || declaration.Recv != nil || !a.validatedSwitchSignature(declaration) ||
		a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 4 {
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
	if !a.validatedSwitchGuard(body[2], flag) {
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
	dimension := stringCountDimension(parameter, flag)
	// The loop's own per-entry cost is this very proof, so it is recorded for the
	// statement the traversal reaches afterwards instead of being left unknown.
	a.statements[loop] = linear(stringValidationLoopEvidence(dimension), dimension,
		stringValidationLoopReason(dimension))
	return linear(validatedSwitchDeclarationEvidence(dimension), dimension,
		validatedSwitchDeclarationReason(dimension)), true
}

// validatedSwitchSignature requires the predeclared string by object identity and
// one unnamed result whose type is an integer, including a named enum, which is
// what the guard's and the switch's constant returns hand back.
func (a *analyzer) validatedSwitchSignature(declaration *ast.FuncDecl) bool {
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
	return results != nil && len(results.List) == 1 && len(results.List[0].Names) == 0 &&
		isInteger(a.evidence.typeOf(results.List[0].Type))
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
