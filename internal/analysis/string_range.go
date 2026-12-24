package analysis

import (
	"go/ast"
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
	if variable, ok := a.zeroedAccumulator(body[0], declaration, body[1]); ok {
		return stringCount{counter: variable, body: body[1:]}, true
	}
	if variable, ok := a.varZeroedLocal(body[0], declaration, body[1]); ok {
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
	if !a.stringCountStep(increment, counter) {
		return false
	}
	return constantPerExecution(a.classifyStatement(increment))
}

// stringCountStep reports whether one statement is the counter's increment spelled
// n++, n += 1, n = n + 1 or n = 1 + n. Both operands and the written object are
// matched by identity, so a statement writing some other variable is refused even
// where its operands name the counter.
func (a *analyzer) stringCountStep(statement ast.Stmt, counter *types.Var) bool {
	switch step := statement.(type) {
	case *ast.IncDecStmt:
		return step.Tok == token.INC && a.objectOf(step.X) == counter
	case *ast.AssignStmt:
		if len(step.Lhs) != 1 || len(step.Rhs) != 1 || a.objectOf(step.Lhs[0]) != counter {
			return false
		}
		if step.Tok == token.ADD_ASSIGN {
			return isIntegerLiteral(step.Rhs[0], "1")
		}
		sum, ok := step.Rhs[0].(*ast.BinaryExpr)
		if step.Tok != token.ASSIGN || !ok || sum.Op != token.ADD {
			return false
		}
		return (a.objectOf(sum.X) == counter && isIntegerLiteral(sum.Y, "1")) ||
			(a.objectOf(sum.Y) == counter && isIntegerLiteral(sum.X, "1"))
	}
	return false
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
