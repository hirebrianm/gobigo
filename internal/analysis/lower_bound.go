package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// All paths halve the half-open interval, even on equality. Only publish the
// loop bound once all references and updates in the declaration match.
func (a *analyzer) composeLowerBound(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	values, target, ok := a.searchParameters(declaration)
	if !ok || !a.resultIsPlainInt(declaration) {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 {
		return classification{}, false
	}
	low, high, ok := a.lowerBoundEndpoints(body[0], values)
	if !ok {
		return classification{}, false
	}
	loop, ok := body[1].(*ast.ForStmt)
	if !ok || loop.Init != nil || loop.Post != nil || !a.lowerBoundInterval(loop, low, high) {
		return classification{}, false
	}
	center, ok := a.binarySearchCenter(loop.Body, low, high)
	if !ok || !a.lowerBoundBranch(loop.Body.List[1], values, target, low, high, center) {
		return classification{}, false
	}
	returnStatement, ok := body[2].(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 || a.objectOf(returnStatement.Results[0]) != low {
		return classification{}, false
	}
	symbol := searchSymbolFor(values.Name(), target.Name(), low.Name(), high.Name(), center.Name())
	size := searchDimension(values, symbol)
	a.statements[loop] = lowerBoundClass(size, true)
	return lowerBoundClass(size, false), true
}

// The half-open interval starts at [0, len(values)).
func (a *analyzer) lowerBoundEndpoints(statement ast.Stmt, values *types.Var) (*types.Var, *types.Var, bool) {
	assign, low, high, ok := a.searchEndpointPair(statement)
	if !ok {
		return nil, nil, false
	}
	return low, high, a.indexedLengthGuard(assign.Rhs[1], values)
}

// The guard must compare the same two locals as the initializer.
func (a *analyzer) lowerBoundInterval(loop *ast.ForStmt, low, high *types.Var) bool {
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.LSS {
		return false
	}
	return a.objectOf(condition.X) == low && a.objectOf(condition.Y) == high
}

// Each branch must discard the midpoint and one side of the interval.
func (a *analyzer) lowerBoundBranch(statement ast.Stmt, values, target, low, high,
	center *types.Var) bool {
	choice, ok := statement.(*ast.IfStmt)
	if !ok || choice.Init != nil || choice.Body == nil || choice.Else == nil {
		return false
	}
	elseBody, ok := choice.Else.(*ast.BlockStmt)
	if !ok || len(choice.Body.List) != 1 || len(elseBody.List) != 1 {
		return false
	}
	condition, ok := choice.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.LSS || !a.indexedTerm(condition.X, values, center) ||
		a.objectOf(condition.Y) != target {
		return false
	}
	return a.binarySearchUpdate(choice.Body.List[0], low, center, token.ADD) &&
		a.lowerBoundShrink(elseBody.List[0], high, center)
}

// Setting the exclusive upper endpoint to the midpoint keeps only the left half.
func (a *analyzer) lowerBoundShrink(statement ast.Stmt, high, center *types.Var) bool {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	return a.objectOf(assign.Lhs[0]) == high && a.objectOf(assign.Rhs[0]) == center
}

// Build separate evidence for the invocation and loop.
func lowerBoundClass(size Dimension, loopEntry bool) classification {
	return classification{
		bound: Bound{
			Kind:        Theta,
			Expression:  binarySearchWorstExpression(size.Symbol),
			Growth:      GrowthLogarithmic,
			Dimension:   size,
			Certainty:   CertaintyConditional,
			Evidence:    lowerBoundEvidence(size.Symbol, loopEntry),
			Assumptions: []string{searchAssumption},
		},
		reason:      lowerBoundReason(size, loopEntry),
		assumptions: []string{searchAssumption},
	}
}

// The smaller remaining width gives the lower bound on the number of steps.
func lowerBoundEvidence(symbol string, loopEntry bool) []string {
	first := "the loop tests the interval even for an empty slice"
	if !loopEntry {
		first = "endpoint setup and the final return take constant time, and the loop tests even an empty slice"
	}
	return []string{
		first,
		"for endpoints lo < hi, the midpoint lo + (hi-lo)/2 lies between lo and hi-1 without overflow",
		"each step reduces width w to floor(w/2) or floor((w-1)/2), even for equal keys",
		"each step takes constant time and both paths take logarithmically many steps in 1 + " + symbol,
		"the cost assumes no order in the input",
	}
}

func lowerBoundReason(size Dimension, loopEntry bool) string {
	form := "Θ(" + binarySearchWorstExpression(size.Symbol) + ") where " + size.Definition
	if loopEntry {
		return "per loop entry, including the first guard, " + form
	}
	return "per search, including setup and return, " + form
}

// ValidLowerBoundTime checks the conditional form of a half-open search.
// Integer halving uses a different size and can be unconditional.
func (b Bound) ValidLowerBoundTime() bool {
	if b.Kind != Theta || b.Growth != GrowthLogarithmic || b.InnerDimension != (Dimension{}) {
		return false
	}
	if b.Certainty != CertaintyConditional || len(b.Assumptions) != 1 ||
		!isLenNamedShadowAssumption(b.Assumptions[0]) {
		return false
	}
	if !hasEvidence(b.Evidence) || !plausibleDimension(b.Dimension) {
		return false
	}
	if !slices.Contains(searchSymbols, b.Dimension.Symbol) {
		return false
	}
	return b.Expression == binarySearchWorstExpression(b.Dimension.Symbol)
}
