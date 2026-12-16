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
	center, ok := a.binarySearchCenter(loop.Body, low, high)
	if !ok {
		return SearchCases{}, false
	}
	if !a.binarySearchSwitch(loop.Body.List[1], values, target, low, high, center) {
		return SearchCases{}, false
	}
	taken := []string{values.Name(), target.Name(), low.Name(), high.Name(), center.Name()}
	return binarySearchCases(values, searchSymbolFor(taken...)), true
}

// binarySearchEndpoints checks the declaration's opening statement, which declares the
// two endpoints, and returns the checker's own objects for them.
//
// Each endpoint is a fresh plain int local from the one short declaration, the two
// objects are distinct, the first comes from the literal zero and the second from the
// built-in len of exactly this slice parameter minus the literal one, so the initial
// interval is the whole slice or nothing at all.
func (a *analyzer) binarySearchEndpoints(statement ast.Stmt, values *types.Var) (*types.Var, *types.Var, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 2 || len(assign.Rhs) != 2 {
		return nil, nil, false
	}
	low, ok := a.binarySearchLocal(assign.Lhs[0])
	if !ok {
		return nil, nil, false
	}
	high, ok := a.binarySearchLocal(assign.Lhs[1])
	if !ok || low == high {
		return nil, nil, false
	}
	if !zeroLiteral(assign.Rhs[0]) {
		return nil, nil, false
	}
	minus, ok := assign.Rhs[1].(*ast.BinaryExpr)
	if !ok || minus.Op != token.SUB || !isIntegerLiteral(minus.Y, searchUnit) {
		return nil, nil, false
	}
	return low, high, a.indexedLengthGuard(minus.X, values)
}

// binarySearchLocal returns the fresh plain int object one short-declaration name
// declares, or refuses the name. Only the definition the checker recorded for the
// identifier itself is admitted, so selectors, indices, calls, and names denoting
// storage declared elsewhere are refused.
func (a *analyzer) binarySearchLocal(expr ast.Expr) (*types.Var, bool) {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return nil, false
	}
	variable, ok := a.evidence.defs[ident].(*types.Var)
	if !ok || variable == nil || !isInt(variable.Type()) {
		return nil, false
	}
	return variable, true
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

// binarySearchCenter checks the loop body's midpoint statement and returns the
// checker's own object for the fresh local it declares.
//
// The body holds this one short declaration and the switch, and nothing else. The
// midpoint is a fresh plain int local distinct from both endpoints, valued at the
// exact arithmetic low + (high-low)/2, with parentheses around the difference and the
// quotient unwrapped by ast.Unparen. A different dividend, divisor, operand order,
// endpoint object, or an extra operation is refused, because the halving count is a
// claim about this exact expression.
func (a *analyzer) binarySearchCenter(body *ast.BlockStmt, low, high *types.Var) (*types.Var, bool) {
	if body == nil || len(body.List) != 2 {
		return nil, false
	}
	assign, ok := body.List[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, false
	}
	center, ok := a.binarySearchLocal(assign.Lhs[0])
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
	if !a.binarySearchCompare(clauses[0], values, target, center, token.EQL) {
		return false
	}
	returnStatement, ok := clauses[0].Body[0].(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 || a.objectOf(returnStatement.Results[0]) != center {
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
	condition, ok := clause.List[0].(*ast.BinaryExpr)
	if !ok || condition.Op != op {
		return false
	}
	return a.indexedTerm(condition.X, values, center) && a.objectOf(condition.Y) == target
}

// binarySearchMove reports whether one clause body holds the single assignment of one
// endpoint to the midpoint plus or minus the literal one.
func (a *analyzer) binarySearchMove(clause *ast.CaseClause, endpoint, center *types.Var, op token.Token) bool {
	if len(clause.Body) != 1 {
		return false
	}
	assign, ok := clause.Body[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != endpoint {
		return false
	}
	move, ok := assign.Rhs[0].(*ast.BinaryExpr)
	return ok && move.Op == op && a.objectOf(move.X) == center && isIntegerLiteral(move.Y, searchUnit)
}

// binarySearchCases writes the two cases of one proved binary search in the source's
// own names.
func binarySearchCases(values *types.Var, symbol string) SearchCases {
	size := searchDimension(values, symbol)
	return SearchCases{
		Strategy: SearchBisect,
		Scope:    searchScope,
		Size:     size,
		Best: SearchCase{
			Case:       searchBest,
			Kind:       Theta,
			Growth:     GrowthConstant,
			Expression: "1",
			Evidence:   binarySearchBestEvidence(),
			Reason:     binarySearchBestReason(),
		},
		Worst: SearchCase{
			Case:       searchWorst,
			Kind:       Theta,
			Growth:     GrowthLogarithmic,
			Expression: binarySearchWorstExpression(symbol),
			Evidence:   binarySearchWorstEvidence(symbol),
			Reason:     binarySearchWorstReason(),
		},
		Certainty:   CertaintyConditional,
		Assumptions: []string{searchAssumption},
	}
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
