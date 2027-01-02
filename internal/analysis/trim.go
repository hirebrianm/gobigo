package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// trimSearchReason states why a byte-trimming declaration reports no single time.
const trimSearchReason = "an empty input or an immediate mismatch ends the loop at once, " +
	"so the best and worst cases differ"

// trimSearchCause is the root cause an enclosing operation reports in place of such
// a declaration's whole reason.
const trimSearchCause = "the inclusive time of a byte-trimming loop has two separate conditional " +
	"cases and no single tight bound"

// trimEnd names the fixed end a trimming loop guards and reslices.
type trimEnd int

const (
	// trimLeading drops the first byte, s = s[1:].
	trimLeading trimEnd = iota
	// trimTrailing drops the last byte, s = s[:len(s)-1].
	trimTrailing
)

// trimSearchFacts recognizes the two byte-trimming loops by object identity.
//
//	func trimLeftByte(s string, c byte) string {
//	    for len(s) > 0 && s[0] == c {
//	        s = s[1:]
//	    }
//	    return s
//	}
//
//	func trimRightByte(s []byte, c byte) []byte {
//	    for len(s) > 0 && s[len(s)-1] == c {
//	        s = s[:len(s)-1]
//	    }
//	    return s
//	}
//
// The whole body is the loop and the final return of the same object. The guard
// tests the built-in length of the parameter before the byte comparison, so an
// empty input is never indexed, and the one update reslices away exactly one
// matching byte at the guarded end. The direction of the guard fixes the
// direction of the update, and every len occurrence must be the built-in over
// the same parameter.
//
// A plain []byte may also carry that guarded exit between the unchanged loop and
// the final return, which catches the initially empty input and the one the
// traversal consumed. It follows the loop, because a check placed before it would
// miss the exhausted remainder, and it adds the predeclared nil to the pair's
// preconditions beside the built-in len the loop guard already states.
func (a *analyzer) trimSearchFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	// A blank name provides no callable binding for the cases to attach to.
	if !a.searchDeclarationReady(declaration) || declaration.Name.Name == "_" {
		return SearchCases{}, false
	}
	values, key, ok := a.byteScanParameters(declaration)
	if !ok || !a.trimResult(declaration, values) {
		return SearchCases{}, false
	}
	body := declaration.Body.List
	// The body is the loop and the final return, with the optional guarded nil exit
	// of a plain []byte between them.
	if len(body) != 2 && len(body) != 3 {
		return SearchCases{}, false
	}
	loop, ok := body[0].(*ast.ForStmt)
	if !ok || loop.Init != nil || loop.Post != nil || loop.Body == nil || len(loop.Body.List) != 1 {
		return SearchCases{}, false
	}
	update := loop.Body.List[0]
	end, ok := a.trimLoop(loop, values, key, update)
	if !a.trimReturn(body[len(body)-1], values) || !ok {
		return SearchCases{}, false
	}
	// The exit admits a slice alone: only a slice has the nil it returns.
	guarded := len(body) == 3
	if guarded && (!trimByteSlice(values) || !a.trimNilExit(body[1], values)) {
		return SearchCases{}, false
	}
	symbol := searchSymbolFor(values.Name(), key.Name())
	a.trimUpdate(update, end == trimTrailing)
	cases := trimCases(values, symbol, guarded)
	if guarded {
		cases.NilReturn = true
		cases.Assumptions = append(cases.Assumptions, nilShadowAssumption)
	}
	return cases, true
}

// trimByteSlice reports whether the input is a byte slice rather than a string,
// which is the only input the guarded exit admits.
func trimByteSlice(values *types.Var) bool {
	_, isSlice := types.Unalias(values.Type()).(*types.Slice)
	return isSlice
}

// trimNilExit checks the optional statement between the loop and the final return:
// one if with no initializer and no else whose guard tests the built-in len of the
// same parameter against zero and whose body is exactly one return of the
// predeclared nil. It catches the initially empty input and the input the traversal
// consumed, and leaves a positive remaining length to the final return.
func (a *analyzer) trimNilExit(statement ast.Stmt, values *types.Var) bool {
	guard, ok := statement.(*ast.IfStmt)
	if !ok || guard.Init != nil || guard.Else != nil || guard.Body == nil ||
		len(guard.Body.List) != 1 {
		return false
	}
	condition, ok := guard.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.EQL || !a.indexedLengthGuard(condition.X, values) ||
		!zeroLiteral(condition.Y) {
		return false
	}
	exit, ok := guard.Body.List[0].(*ast.ReturnStmt)
	return ok && len(exit.Results) == 1 && a.isNilLiteral(exit.Results[0])
}

// trimResult requires one unnamed result whose plainly spelled type matches the
// input: the predeclared string for a string input, the plain []byte for a byte
// slice.
func (a *analyzer) trimResult(declaration *ast.FuncDecl, values *types.Var) bool {
	fields := declaration.Type.Results
	if fields == nil || len(fields.List) != 1 || len(fields.List[0].Names) != 0 {
		return false
	}
	result := fields.List[0].Type
	if types.Unalias(values.Type()) == types.Typ[types.String] {
		return a.isPredeclared(result, types.Typ[types.String])
	}
	return a.isPlainByteSlice(result)
}

// trimLoop checks the guard's short-circuit order, the fixed-end comparison and
// the reslice update that drops the same end the comparison reads. It reports
// the guarded end alongside the verdict.
func (a *analyzer) trimLoop(loop *ast.ForStmt, values, key *types.Var, update ast.Stmt) (trimEnd, bool) {
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.LAND {
		return trimLeading, false
	}
	// The length guard is tested first, so an empty input is never indexed.
	guard, ok := condition.X.(*ast.BinaryExpr)
	if !ok || guard.Op != token.GTR || !a.indexedLengthGuard(guard.X, values) || !zeroLiteral(guard.Y) {
		return trimLeading, false
	}
	comparison, ok := condition.Y.(*ast.BinaryExpr)
	if !ok || comparison.Op != token.EQL || a.objectOf(comparison.Y) != key {
		return trimLeading, false
	}
	switch {
	case a.trimLeadingGuard(comparison.X, values):
		return trimLeading, a.trimLeadingStep(update, values)
	case a.trimTrailingGuard(comparison.X, values):
		return trimTrailing, a.trimTrailingStep(update, values)
	}
	return trimLeading, false
}

// trimReturn reports whether the final statement returns the same object the
// loop resliced, with exactly one result.
func (a *analyzer) trimReturn(statement ast.Stmt, values *types.Var) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	return ok && len(returnStatement.Results) == 1 && a.objectOf(returnStatement.Results[0]) == values
}

// trimLeadingGuard reports whether the comparison reads the byte at the left
// end of the input, s[0], and nothing else.
func (a *analyzer) trimLeadingGuard(index ast.Expr, values *types.Var) bool {
	read, ok := index.(*ast.IndexExpr)
	return ok && a.objectOf(read.X) == values && isIntegerLiteral(read.Index, searchStart)
}

// trimTrailingGuard reports whether the comparison reads the byte at the right
// end of the input, s[len(s)-1], through the built-in len of the same parameter.
func (a *analyzer) trimTrailingGuard(index ast.Expr, values *types.Var) bool {
	read, ok := index.(*ast.IndexExpr)
	return ok && a.objectOf(read.X) == values && a.lengthMinusOne(read.Index, values)
}

// trimLeadingStep reports whether the update is the plain assignment s = s[1:],
// dropping exactly one leading byte.
func (a *analyzer) trimLeadingStep(statement ast.Stmt, values *types.Var) bool {
	slice, ok := a.trimSlice(statement, values)
	return ok && isIntegerLiteral(slice.Low, searchUnit) && slice.High == nil
}

// trimTrailingStep reports whether the update is the plain assignment
// s = s[:len(s)-1], dropping exactly one trailing byte through the built-in len
// of the same parameter.
func (a *analyzer) trimTrailingStep(statement ast.Stmt, values *types.Var) bool {
	slice, ok := a.trimSlice(statement, values)
	return ok && slice.Low == nil && a.lengthMinusOne(slice.High, values)
}

// trimSlice checks the shape both updates share: one plain assignment into the
// same parameter of a two-index reslice of it, with no third index.
func (a *analyzer) trimSlice(statement ast.Stmt, values *types.Var) (*ast.SliceExpr, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != values {
		return nil, false
	}
	slice, ok := assign.Rhs[0].(*ast.SliceExpr)
	if !ok || a.objectOf(slice.X) != values || slice.Max != nil {
		return nil, false
	}
	return slice, true
}

// trimUpdate records the per-execution Θ(1) of one proved reslice update under
// the statement's own node, so the statement's result carries it. The trailing
// form reads the built-in len on the right, so its bound carries the one len
// assumption; the leading form reads nothing but a literal and stays
// established. An earlier classification of the node is kept when it already
// supports a bound, so no proved evidence is replaced.
func (a *analyzer) trimUpdate(update ast.Stmt, trailing bool) {
	if cached, ok := a.statements[update]; ok && cached.supported() {
		return
	}
	if trailing {
		a.statements[update] = conditionalConstant(
			[]string{
				"the reslice copies one fixed-size descriptor and moves no element",
				"the upper bound reads the built-in len of the same parameter",
			},
			[]string{lenNamedShadowAssumption},
			"the update reslices away one trailing byte in constant time")
		return
	}
	a.statements[update] = constant(
		[]string{
			"the reslice copies one fixed-size descriptor and moves no element",
			"the lower bound is a fixed literal",
		},
		"the update reslices away one leading byte in constant time")
}

// trimCases builds the pair of one proved trim. The guarded form keeps the same
// size, the same two cases and the same two reasons, and only names the extra exit
// its evidence states beside the loop's own guard.
func trimCases(values *types.Var, symbol string, guarded bool) SearchCases {
	return searchCasesPair(SearchTrim, byteLengthDimension(values, symbol),
		SearchCase{Evidence: trimBestEvidence(guarded),
			Reason: "an empty input or an immediate mismatch ends the loop before any update"},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: trimWorstEvidence(symbol, guarded),
			Reason:   "every byte at the tested end matches, so the loop updates once per byte"})
}

func trimBestEvidence(guarded bool) []string {
	evidence := []string{
		"the guard reads the length before any byte, so an empty input performs no indexing",
		"an input whose first tested byte differs stops after one guard check and one comparison",
	}
	if !guarded {
		return evidence
	}
	return append(evidence,
		"after the loop, one separate length check returns the predeclared nil on an empty "+
			"remainder, including an initially empty input",
		"a mismatch at a positive remaining length skips that exit and reaches the final "+
			"return with the residual slice")
}

func trimWorstEvidence(symbol string, guarded bool) []string {
	evidence := []string{
		"each successful iteration reslices away exactly one byte at the tested end, so " +
			symbol + " matches take " + symbol + " updates",
		"the guard is then checked " + symbol + " + 1 times, one more than the updates. This " +
			"mathematical count can exceed the largest int, but the loop never computes it",
	}
	if guarded {
		return append(evidence,
			"the check after the loop is a guard of its own and adds one further constant "+
				"length test, which those "+symbol+" + 1 in-loop guard tests do not count",
			"an all-matching input leaves no byte, so the guarded exit returns the predeclared nil "+
				"and skips the final return of the residual slice",
			"the trailing form subtracts one from the length only at positive length")
	}
	return append(evidence,
		"the trailing form subtracts one from the length only at positive length, and the final "+
			"return copies one fixed-size descriptor")
}
