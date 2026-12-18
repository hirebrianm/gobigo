package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// binarySearchCause is the root cause an enclosing operation reports in place of such
// a declaration's whole reason.
const binarySearchCause = "the inclusive time of a bounded binary search has two separate conditional cases and " +
	"no single tight bound"

// binarySearchReason states why the declaration reports no single time and points at
// the two cases the same result carries. It names no figure: each figure belongs to
// one case, not to the declaration.
const binarySearchReason = "a first midpoint match and a longest miss have different costs, so the search has two conditional cases"

// binarySearchFacts verifies the complete inclusive-interval loop.
// The two updates must discard the midpoint, even on a miss.
//
// The loop body holds the one midpoint declaration and then the whole rest of the
// search, which is either the switch the guide documents or one of the if chains
// that spell the same three-way split. Every spelling is proved in full, so none of
// them admits an extra statement, an initialiser, another pairing or another object.
func (a *analyzer) binarySearchFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil || a.declarationHasProblems(declaration) {
		return SearchCases{}, false
	}
	values, target, ok := a.searchParameters(declaration)
	if !ok || !a.resultIsPlainInt(declaration) {
		return SearchCases{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 || !searchReturnsMissing(body[2]) {
		return SearchCases{}, false
	}
	low, high, ok := a.binarySearchEndpoints(body[0], values)
	if !ok {
		return SearchCases{}, false
	}
	loop, ok := body[1].(*ast.ForStmt)
	if !ok || loop.Init != nil || loop.Post != nil || !a.binarySearchInterval(loop, low, high) {
		return SearchCases{}, false
	}
	if loop.Body == nil || len(loop.Body.List) == 0 {
		return SearchCases{}, false
	}
	center, ok := a.binarySearchMidpoint(loop.Body.List[0], low, high)
	if !ok {
		return SearchCases{}, false
	}
	if !a.binarySearchBranch(loop.Body.List[1:], values, target, low, high, center) {
		return SearchCases{}, false
	}
	taken := []string{values.Name(), target.Name(), low.Name(), high.Name(), center.Name()}
	return binarySearchCases(values, searchSymbolFor(taken...)), true
}

// The inclusive search starts with the last valid index as its upper endpoint.
func (a *analyzer) binarySearchEndpoints(statement ast.Stmt, values *types.Var) (*types.Var, *types.Var, bool) {
	assign, low, high, ok := a.searchEndpointPair(statement)
	if !ok {
		return nil, nil, false
	}
	return low, high, a.lengthMinusOne(assign.Rhs[1], values)
}

// lengthMinusOne reports whether one expression reads the predeclared len of
// exactly the searched slice and subtracts the literal one, the last valid index.
func (a *analyzer) lengthMinusOne(expr ast.Expr, values *types.Var) bool {
	minus, ok := expr.(*ast.BinaryExpr)
	if !ok || minus.Op != token.SUB || !isIntegerLiteral(minus.Y, searchUnit) {
		return false
	}
	return a.indexedLengthGuard(minus.X, values)
}

// The searches start with two fresh integer locals. The caller checks the upper endpoint.
func (a *analyzer) searchEndpointPair(statement ast.Stmt) (*ast.AssignStmt, *types.Var, *types.Var, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 2 || len(assign.Rhs) != 2 {
		return nil, nil, nil, false
	}
	low, ok := a.freshIntegerLocal(assign.Lhs[0], types.Int)
	if !ok {
		return nil, nil, nil, false
	}
	high, ok := a.freshIntegerLocal(assign.Lhs[1], types.Int)
	if !ok || low == high || !zeroLiteral(assign.Rhs[0]) {
		return nil, nil, nil, false
	}
	return assign, low, high, true
}

// binarySearchInterval reports whether one loop guards exactly these two endpoint
// objects with the inclusive low <= high test. The caller has already refused a loop
// with an initialiser or a post statement of its own.
func (a *analyzer) binarySearchInterval(loop *ast.ForStmt, low, high *types.Var) bool {
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.LEQ {
		return false
	}
	return a.objectOf(condition.X) == low && a.objectOf(condition.Y) == high
}

// binarySearchCenter keeps the exact two-statement body the other interval searches
// share, which is the midpoint declaration and then the one branch statement their
// own caller checks. It refuses a body of any other length.
func (a *analyzer) binarySearchCenter(body *ast.BlockStmt, low, high *types.Var) (*types.Var, bool) {
	if body == nil || len(body.List) != 2 {
		return nil, false
	}
	return a.binarySearchMidpoint(body.List[0], low, high)
}

// binarySearchMidpoint proves the one statement that declares the midpoint, which
// every spelling of this search shares. The searches use low + (high-low)/2 to keep
// the midpoint in range without adding the endpoints, and the local is fresh, an
// integer, and distinct from both endpoints.
func (a *analyzer) binarySearchMidpoint(statement ast.Stmt, low, high *types.Var) (*types.Var, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, false
	}
	center, ok := a.freshIntegerLocal(assign.Lhs[0], types.Int)
	if !ok || center == low || center == high {
		return nil, false
	}
	sum, ok := assign.Rhs[0].(*ast.BinaryExpr)
	if !ok || sum.Op != token.ADD || a.objectOf(sum.X) != low {
		return nil, false
	}
	quotient, ok := ast.Unparen(sum.Y).(*ast.BinaryExpr)
	if !ok || quotient.Op != token.QUO || !isIntegerLiteral(quotient.Y, halvingDivisor) {
		return nil, false
	}
	difference, ok := ast.Unparen(quotient.X).(*ast.BinaryExpr)
	return center, ok && difference.Op == token.SUB &&
		a.objectOf(difference.X) == high && a.objectOf(difference.Y) == low
}

// binarySearchBranch checks the statements the loop body holds after the midpoint
// declaration, which are the whole rest of the search.
//
// One statement is either the switch or an if chain that carries the match and the
// split together, and two statements are the match followed by the split. Each is
// proved on its own account, and a body of any other length is refused, so no form
// falls back to a weaker check of another.
func (a *analyzer) binarySearchBranch(tail []ast.Stmt, values, target, low, high, center *types.Var) bool {
	switch len(tail) {
	case 1:
		if choice, ok := tail[0].(*ast.IfStmt); ok {
			return a.binarySearchMatchedElse(choice, values, target, low, high, center) ||
				a.binarySearchSplitElse(choice, values, target, low, high, center)
		}
		return a.binarySearchSwitch(tail[0], values, target, low, high, center)
	case 2:
		// The match stands alone here, so it carries no else of its own.
		match, isMatch := tail[0].(*ast.IfStmt)
		split, isSplit := tail[1].(*ast.IfStmt)
		return isMatch && isSplit && match.Else == nil &&
			a.binarySearchMatch(match, values, target, center) &&
			a.binarySearchSplit(split, values, target, low, high, center)
	}
	return false
}

// binarySearchSwitch checks the loop body's one switch statement and its three
// clauses.
//
// The switch carries no initialiser and no tag, holds exactly three clauses in this
// order, and each clause body is exactly one statement: equality of the midpoint
// element against the target returning the midpoint, less-than moving the low endpoint
// to the midpoint plus one, and the default moving the high endpoint to the midpoint
// minus one. Anything else is refused.
func (a *analyzer) binarySearchSwitch(statement ast.Stmt, values, target, low, high,
	center *types.Var) bool {
	choice, ok := statement.(*ast.SwitchStmt)
	if !ok || choice.Init != nil || choice.Tag != nil || choice.Body == nil ||
		len(choice.Body.List) != 3 {
		return false
	}
	var clauses [3]*ast.CaseClause
	for i, item := range choice.Body.List {
		clause, ok := item.(*ast.CaseClause)
		if !ok {
			return false
		}
		clauses[i] = clause
	}
	if !a.binarySearchCompare(clauses[0], values, target, center, token.EQL) ||
		!a.binarySearchReturn(clauses[0].Body[0], center) {
		return false
	}
	if !a.binarySearchCompare(clauses[1], values, target, center, token.LSS) ||
		!a.binarySearchMove(clauses[1], low, center, token.ADD) {
		return false
	}
	// The third clause is the default: it carries no case expression, and its one
	// body statement moves the high endpoint.
	return clauses[2].List == nil && a.binarySearchMove(clauses[2], high, center, token.SUB)
}

// binarySearchCompare reports whether one case clause is the single comparison of the
// element at the midpoint against the declaration's own target with exactly one
// operator, guarding one statement.
func (a *analyzer) binarySearchCompare(clause *ast.CaseClause, values, target, center *types.Var,
	op token.Token) bool {
	if len(clause.List) != 1 || len(clause.Body) != 1 {
		return false
	}
	return a.binarySearchCondition(clause.List[0], values, target, center, op)
}

// binarySearchCondition reports whether one expression is the comparison of the
// element at the midpoint against the declaration's own target with exactly one
// operator. Every spelling of the search compares those two objects and nothing else.
func (a *analyzer) binarySearchCondition(condition ast.Expr, values, target, center *types.Var,
	op token.Token) bool {
	test, ok := condition.(*ast.BinaryExpr)
	if !ok || test.Op != op {
		return false
	}
	return a.indexedTerm(test.X, values, center) && a.objectOf(test.Y) == target
}

// binarySearchMove reports whether one clause body holds the single assignment of one
// endpoint to the midpoint plus or minus the literal one.
func (a *analyzer) binarySearchMove(clause *ast.CaseClause, endpoint, center *types.Var, op token.Token) bool {
	if len(clause.Body) != 1 {
		return false
	}
	return a.binarySearchUpdate(clause.Body[0], endpoint, center, op)
}

// binarySearchUpdate reports whether one statement is the assignment of one endpoint to
// the midpoint plus or minus the literal one.
func (a *analyzer) binarySearchUpdate(statement ast.Stmt, endpoint, center *types.Var, op token.Token) bool {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != endpoint {
		return false
	}
	move, ok := assign.Rhs[0].(*ast.BinaryExpr)
	return ok && move.Op == op && a.objectOf(move.X) == center && isIntegerLiteral(move.Y, searchUnit)
}

// binarySearchMatchedElse proves the first if form, which ends the search on a match
// and carries the split as the else of that same if, one else-if comparing the
// midpoint element against the target with strict less-than, keeping the right half
// in its body and moving the upper endpoint down past the midpoint in its else.
func (a *analyzer) binarySearchMatchedElse(choice *ast.IfStmt, values, target, low, high,
	center *types.Var) bool {
	if !a.binarySearchMatch(choice, values, target, center) {
		return false
	}
	elseIf, ok := choice.Else.(*ast.IfStmt)
	return ok && a.binarySearchSplit(elseIf, values, target, low, high, center)
}

// binarySearchSplitElse proves the third if form, which splits first and returns the
// midpoint from the final else. The comparisons run in the other order, where
// less-than keeps the right half, greater-than moves the upper endpoint down, and
// only a key that is neither returns the midpoint.
func (a *analyzer) binarySearchSplitElse(choice *ast.IfStmt, values, target, low, high,
	center *types.Var) bool {
	if choice.Init != nil || choice.Body == nil || len(choice.Body.List) != 1 ||
		!a.binarySearchCondition(choice.Cond, values, target, center, token.LSS) ||
		!a.binarySearchUpdate(choice.Body.List[0], low, center, token.ADD) {
		return false
	}
	elseIf, ok := choice.Else.(*ast.IfStmt)
	if !ok || elseIf.Init != nil || elseIf.Body == nil || len(elseIf.Body.List) != 1 ||
		!a.binarySearchCondition(elseIf.Cond, values, target, center, token.GTR) ||
		!a.binarySearchUpdate(elseIf.Body.List[0], high, center, token.SUB) {
		return false
	}
	elseBody, ok := elseIf.Else.(*ast.BlockStmt)
	if !ok || len(elseBody.List) != 1 {
		return false
	}
	return a.binarySearchReturn(elseBody.List[0], center)
}

// binarySearchMatch proves the statement that ends the search on a match, which is
// one if with no initialiser whose single body statement returns the midpoint for the
// equality of the midpoint element against the declaration's own target. Whether the
// if carries an else belongs to the form that holds it.
func (a *analyzer) binarySearchMatch(statement ast.Stmt, values, target, center *types.Var) bool {
	choice, ok := statement.(*ast.IfStmt)
	if !ok || choice.Init != nil || choice.Body == nil || len(choice.Body.List) != 1 {
		return false
	}
	return a.binarySearchCondition(choice.Cond, values, target, center, token.EQL) &&
		a.binarySearchReturn(choice.Body.List[0], center)
}

// binarySearchSplit proves the statement that halves the interval on a miss, which is
// one if with no initialiser comparing the midpoint element against the target with
// strict less-than, keeping the right half in its body and moving the upper endpoint
// down past the midpoint in an else that is one visible block.
func (a *analyzer) binarySearchSplit(statement ast.Stmt, values, target, low, high, center *types.Var) bool {
	choice, ok := statement.(*ast.IfStmt)
	if !ok || choice.Init != nil || choice.Body == nil || choice.Else == nil ||
		len(choice.Body.List) != 1 {
		return false
	}
	elseBody, ok := choice.Else.(*ast.BlockStmt)
	if !ok || len(elseBody.List) != 1 {
		return false
	}
	return a.binarySearchCondition(choice.Cond, values, target, center, token.LSS) &&
		a.binarySearchUpdate(choice.Body.List[0], low, center, token.ADD) &&
		a.binarySearchUpdate(elseBody.List[0], high, center, token.SUB)
}

// binarySearchReturn proves the statement that ends the search, which is one return
// of the midpoint object and nothing else. A return of anything else, or one placed
// in another branch, leaves the match unproved.
func (a *analyzer) binarySearchReturn(statement ast.Stmt, center *types.Var) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return false
	}
	return a.objectOf(returnStatement.Results[0]) == center
}

// binarySearchCases writes the two cases of one proved binary search in the source's
// own names.
func binarySearchCases(values *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchBisect, searchDimension(values, symbol),
		SearchCase{Evidence: binarySearchBestEvidence(), Reason: binarySearchBestReason()},
		SearchCase{Growth: GrowthLogarithmic, Expression: binarySearchWorstExpression(symbol),
			Evidence: binarySearchWorstEvidence(symbol), Reason: binarySearchWorstReason()})
}

// binarySearchWorstExpression writes the worst-case bound as the formula over the size
// symbol: the setup, then the base-two logarithm of one plus the size. The one inside
// the logarithm keeps the bound at or above the setup when the slice is empty.
func binarySearchWorstExpression(symbol string) string {
	return "1 + log₂(1 + " + symbol + ")"
}

// binarySearchBestEvidence names the facts that make the setup and one midpoint
// comparison the whole cost, and the fact that makes the constant bound a floor.
func binarySearchBestEvidence() []string {
	return []string{
		"every call evaluates the initial interval guard, even for an empty slice",
		"an empty slice, or a key equal to the first midpoint element, ends the search after the setup and a " +
			"constant number of comparisons, making the constant bound tight",
	}
}

// binarySearchBestReason states what the best case covers. It does not restate the
// bound, which is rendered beside it, so the figure appears once.
func binarySearchBestReason() string {
	return "an empty slice, or a key equal to the first midpoint element, ends the search after a constant " +
		"number of comparisons"
}

// binarySearchWorstEvidence names the facts that bound the miss path and show the
// bound tight. The pass count is a proof detail: the declaration still reports two
// conditional cases, never one unconditional bound.
func binarySearchWorstEvidence(symbol string) []string {
	return []string{
		"the initial guard is evaluated even for an empty slice",
		"a nonempty interval keeps 0 <= low <= center <= high < len, so high-low is never negative and the " +
			"midpoint is always an index of the slice",
		"the endpoint updates only move low as far as len and high as far as -1, values compared and never " +
			"indexed, so neither update overflows",
		"a continuation excludes the midpoint, so it retains at most floor(width/2) of the interval, and a " +
			"miss against a key above every element is forced to the right side and retains the full " +
			"floor(width/2) on every pass",
		"each pass is constant work, and halving the width to 0 takes at most ceil(log₂(1 + " + symbol +
			")) passes, so a miss performs the setup, those passes, and one failed guard",
		"the bound counts time only and does not guarantee lookup correctness for unsorted input",
	}
}

// binarySearchWorstReason states what the worst case covers. The figure is rendered
// beside it and appears once.
func binarySearchWorstReason() string {
	return "a miss over the longest path keeps halving the interval until it is empty"
}
