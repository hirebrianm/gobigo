package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// triangularScope is what every count of the triangular pair is measured against.
const triangularScope = "per entry into the outer loop"

// triangularAssumption is the one precondition the counts rest on. Every count is a
// count of iterations against a length, so a len that a sibling file shadows would
// settle a different quantity than the one the loop guards on.
const triangularAssumption = lenNamedShadowAssumption

// triangularFacts verifies the whole canonical triangular declaration and returns the
// exact counts of its outer loop.
//
// The declaration is the pair of indexed loops over one slice, with the inner loop
// starting past the outer index and a guarded increment inside it. Every reference is
// matched by the checker's own object identity, so the two indices, the size local, the
// accumulator and the slice cannot be confused with one another however the source
// names them, and the outer index reused in the inner initialiser is the very object
// the outer loop declares and increments.
//
// Nothing here composes a cost. The proof grants frequencies and leaves every time
// bound of the loops and of the declaration exactly as the ordinary rules report it.
func (a *analyzer) triangularFacts(loop *ast.ForStmt) (Triangular, bool) {
	if loop == nil {
		return Triangular{}, false
	}
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok || !a.sumSignature(declaration) || a.declarationHasProblems(declaration) {
		return Triangular{}, false
	}
	body := declaration.Body.List
	// The loop counted is the third statement of the four, so the positional match is
	// stated rather than left to the other checks to imply.
	if len(body) != 4 || body[2] != ast.Stmt(loop) {
		return Triangular{}, false
	}
	parameter, ok := a.triangularParameter(declaration)
	if !ok {
		return Triangular{}, false
	}
	// The body holds exactly the size local, the accumulator, the pair of loops and
	// the closing return, so no statement can skip the loops, end the invocation
	// early, or rebind anything the counts are stated over.
	size, ok := a.triangularSize(body[0], declaration, parameter, loop)
	if !ok {
		return Triangular{}, false
	}
	accumulator, ok := a.zeroedAccumulator(body[1], declaration, loop)
	if !ok || !a.returnsAccumulator(body[3], accumulator) {
		return Triangular{}, false
	}
	outerIndex, ok := a.triangularHeader(loop, size)
	if !ok {
		return Triangular{}, false
	}
	inner, ok := innerIndexedLoop(loop.Body)
	if !ok || a.nodes[inner] == nil || !a.nodes[inner].Range.Valid() {
		return Triangular{}, false
	}
	innerIndex, ok := a.triangularInnerHeader(inner, outerIndex, size)
	if !ok {
		return Triangular{}, false
	}
	if !a.triangularGuard(inner.Body, parameter, outerIndex, innerIndex, accumulator) {
		return Triangular{}, false
	}
	return triangularFact(a.nodes[inner].Range.Start.Line, parameter, size, outerIndex, innerIndex), true
}

// triangularLoop attaches the proved counts to the outer loop's own result and leaves
// everything else about that result exactly as the ordinary rules report it.
//
// No time bound is composed here, so the loop keeps the reason it already had, its
// bound stays whatever the ordinary rules give it, and every record of the statements
// inside the pair is untouched. The counts are frequencies and the declaration keeps
// its own unknown.
func (a *analyzer) triangularLoop(fact Triangular) classification {
	class := unknown(forLoopReason)
	class.triangular = &fact
	return class
}

// triangularParameter returns the checker's own object for the declaration's one
// parameter, which sumSignature has already established is written as a plain []int.
func (a *analyzer) triangularParameter(declaration *ast.FuncDecl) (*types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) != 1 || len(fields[0].Names) != 1 {
		return nil, false
	}
	variable, ok := a.evidence.defs[fields[0].Names[0]].(*types.Var)
	return variable, ok && variable != nil
}

// triangularSize checks the opening statement and returns the object the fresh local
// it declares denotes.
//
// The statement has to bind a fresh integer local ahead of the loops to exactly one
// call of the predeclared len over the declaration's own parameter. An assignment to
// an existing name, a second call, a call over anything else, and a len this file
// shadows are each refused, because the counts are counts of iterations against that
// one length.
func (a *analyzer) triangularSize(statement ast.Stmt, declaration *ast.FuncDecl,
	parameter *types.Var, loop ast.Node) (*types.Var, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, false
	}
	variable := a.objectOf(assign.Lhs[0])
	if variable == nil || !isInteger(variable.Type()) {
		return nil, false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok || !a.builtinCall(call, "len") || call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return nil, false
	}
	if a.objectOf(call.Args[0]) != parameter {
		return nil, false
	}
	body := declaration.Body
	if body == nil || !variable.Pos().IsValid() ||
		variable.Pos() <= body.Lbrace || variable.Pos() >= loop.Pos() {
		return nil, false
	}
	return variable, true
}

// triangularHeader checks the outer header i := 0; i < size; i++ and returns the fresh
// index.
//
// The guard is the less-than operator with the index on the left and the size local on
// the right, and the post statement increments that very index. A reversed operand, a
// different operator, a different bound and a different stride are each a different
// loop, and none of them is the loop whose counts this rule states.
func (a *analyzer) triangularHeader(loop *ast.ForStmt, size *types.Var) (*types.Var, bool) {
	init, condition, post, ok := triangularParts(loop)
	if !ok {
		return nil, false
	}
	index, ok := a.triangularIndex(init)
	if !ok || !zeroLiteral(init.Rhs[0]) || a.objectOf(condition.X) != index || a.objectOf(condition.Y) != size {
		return nil, false
	}
	if post.Tok != token.INC || a.objectOf(post.X) != index {
		return nil, false
	}
	return index, true
}

// triangularInnerHeader checks the inner header j := outer + 1; j < size; j++ and
// returns the fresh index.
//
// The initialiser adds the literal one to the outer loop's own index object, which is
// what makes the inner count depend on the outer one rather than on a second
// independent length.
func (a *analyzer) triangularInnerHeader(loop *ast.ForStmt, outerIndex, size *types.Var) (*types.Var, bool) {
	init, condition, post, ok := triangularParts(loop)
	if !ok {
		return nil, false
	}
	start, ok := init.Rhs[0].(*ast.BinaryExpr)
	if !ok || start.Op != token.ADD {
		return nil, false
	}
	if a.objectOf(start.X) != outerIndex || !isIntegerLiteral(start.Y, "1") {
		return nil, false
	}
	index, ok := a.triangularIndex(init)
	if !ok || a.objectOf(condition.X) != index || a.objectOf(condition.Y) != size {
		return nil, false
	}
	if post.Tok != token.INC || a.objectOf(post.X) != index {
		return nil, false
	}
	return index, true
}

// triangularParts splits one loop into its initialiser, its guard and its post
// statement, each present and of the one kind the two headers are written with.
func triangularParts(loop *ast.ForStmt) (*ast.AssignStmt, *ast.BinaryExpr, *ast.IncDecStmt, bool) {
	if loop.Init == nil || loop.Cond == nil || loop.Post == nil {
		return nil, nil, nil, false
	}
	init, ok := loop.Init.(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return nil, nil, nil, false
	}
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.LSS {
		return nil, nil, nil, false
	}
	post, ok := loop.Post.(*ast.IncDecStmt)
	if !ok {
		return nil, nil, nil, false
	}
	return init, condition, post, true
}

// triangularIndex checks that an initialiser declares one fresh integer index and
// returns its object. What the index starts at is matched by each caller, since the two
// headers start at different things.
func (a *analyzer) triangularIndex(init *ast.AssignStmt) (*types.Var, bool) {
	index := a.objectOf(init.Lhs[0])
	if index == nil || !isInteger(index.Type()) {
		return nil, false
	}
	return index, true
}

// triangularGuard checks the inner loop's one body statement, which has to be a single
// comparison of the two elements at the two indices of that very slice guarding a single
// increment of the declaration's own accumulator.
//
// The if has no initialiser and no else, and the comparison reads the outer index on
// the left and the inner index on the right. A second statement, a branch, an element of
// another slice and an index of the other loop are each refused, because the summed
// figures are sums of exactly one guarded increment over exactly the pairs the two loops
// enumerate.
func (a *analyzer) triangularGuard(body *ast.BlockStmt, parameter *types.Var, outerIndex, innerIndex,
	accumulator *types.Var) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	statement, ok := body.List[0].(*ast.IfStmt)
	if !ok || statement.Init != nil || statement.Else != nil ||
		statement.Body == nil || len(statement.Body.List) != 1 {
		return false
	}
	increment, ok := statement.Body.List[0].(*ast.IncDecStmt)
	if !ok || increment.Tok != token.INC || a.objectOf(increment.X) != accumulator {
		return false
	}
	condition, ok := statement.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.EQL {
		return false
	}
	return a.indexedTerm(condition.X, parameter, outerIndex) &&
		a.indexedTerm(condition.Y, parameter, innerIndex)
}

// triangularFact writes the counts of one proved triangular pair in the source's own
// names.
//
// The four names the formulas are written with are the parameter, the size local and the
// two indices, and each is the very object the shape proof matched, so no name is read
// out of the source as text. None of the four can share a name with another, because a
// loop that shadowed the slice parameter with an integer index could not then index that
// parameter, and an index that shadowed the size local would sit on the wrong side of
// its own guard.
//
// innerLine is the physical start line of the inner loop, which is how a report tells
// the two loops of the pair apart. Every figure is a formula over the size symbol and
// the outer index name, stated in the mathematical integers.
func triangularFact(innerLine int, parameter, size, outerIndex, innerIndex *types.Var) Triangular {
	symbol := size.Name()
	outer, inner := outerIndex.Name(), innerIndex.Name()
	pairs := symbol + "·(" + symbol + " - 1)/2"
	return Triangular{
		Scope:            triangularScope,
		Size:             triangularDimension(parameter.Name(), symbol),
		Outer:            outer,
		Inner:            inner,
		InnerLine:        innerLine,
		OuterIterations:  symbol,
		OuterEvaluations: symbol + " + 1",
		InnerEntries:     symbol,
		InnerIterations:  symbol + " - " + outer + " - 1",
		InnerEvaluations: symbol + " - " + outer,
		PairIterations:   pairs,
		PairEvaluations:  symbol + "·(" + symbol + " + 1)/2",
		IncrementLower:   "0",
		IncrementUpper:   pairs,
		Certainty:        CertaintyConditional,
		Assumptions:      []string{triangularAssumption},
		Evidence:         triangularEvidence(symbol, outer),
	}
}

// triangularDimension states the one input size every count is stated in, which is the
// length the parameter held, read into the local the loops guard on.
func triangularDimension(parameterName, symbol string) Dimension {
	return Dimension{
		Name:       parameterName,
		Symbol:     symbol,
		Definition: symbol + " = len(" + parameterName + ")",
	}
}

// triangularEvidence names the facts the counts rest on, one clause per fact. The last
// two are the two the record is careful not to overstate, the increment's own count and
// the arithmetic the formulas are stated in.
func triangularEvidence(symbol, outer string) []string {
	return []string{
		"the size is read once from len of the parameter into a local declared before both loops, and neither " +
			"loop writes it, so every entry of the pair guards against the same " + symbol,
		"the outer index runs from 0 up to " + symbol + " - 1, so its post increment reaches " + symbol +
			" at most, which is the first value that fails the guard",
		"the inner index starts at " + outer + " + 1 and its body is entered only while the index is below " +
			symbol + ", so the terminating guard is the one that evaluates at " + symbol + " and fails, and the " +
			"largest index either body reads is below " + symbol,
		"the inner loop is entered once per outer iteration, and for each " + outer + " below " + symbol +
			" it runs " + symbol + " - " + outer + " - 1 iterations and evaluates its guard " +
			symbol + " - " + outer + " times",
		"the increment sits behind a comparison of two elements, so its own count is a range over the pairs and " +
			"never one exact figure, and no distribution over the values is claimed",
		"every formula is stated in the mathematical integers and none of them is evaluated in a Go int, so " +
			"nothing is claimed about the overflow of the returned counter",
	}
}
