package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// The lower- and upper-bound searches halve a half-open interval. Peak search
// and the first- and last-occurrence searches halve a closed one. Publish a
// loop result only after checking the entire body.
func (a *analyzer) composeIntervalSearch(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	values, target, ok := a.searchArguments(declaration)
	if !ok || !a.resultIsPlainInt(declaration) {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 {
		return classification{}, false
	}
	if target != nil {
		// Two named parameters spell either the half-open lower or upper bound
		// or the closed first- or last-occurrence search with its found accumulator.
		if class, ok := a.occurrenceSearch(body, values, target); ok {
			return class, true
		}
	}
	peak := target == nil
	low, high, ok := a.searchEndpoints(body[0], values, peak)
	if !ok {
		return classification{}, false
	}
	loop, ok := body[1].(*ast.ForStmt)
	if !ok || loop.Init != nil || loop.Post != nil || !a.intervalGuard(loop, low, high) {
		return classification{}, false
	}
	center, ok := a.binarySearchCenter(loop.Body, low, high)
	if !ok {
		return classification{}, false
	}
	if !a.intervalBranch(loop.Body.List[1], values, target, low, high, center) {
		return classification{}, false
	}
	returnStatement, ok := body[2].(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 || a.objectOf(returnStatement.Results[0]) != low {
		return classification{}, false
	}
	names := []string{values.Name(), low.Name(), high.Name(), center.Name()}
	if !peak {
		names = append(names, target.Name())
	}
	symbol := searchSymbolFor(names...)
	size := searchDimension(values, symbol)
	a.statements[loop] = intervalClass(size, true, peak)
	return intervalClass(size, false, peak), true
}

// searchArguments accepts the canonical two-parameter search or a single
// named []int parameter for peak search, which yields a nil target.
func (a *analyzer) searchArguments(declaration *ast.FuncDecl) (*types.Var, *types.Var, bool) {
	if values, target, ok := a.searchParameters(declaration); ok {
		return values, target, true
	}
	params := declaration.Type.Params
	if params == nil || len(params.List) != 1 {
		return nil, nil, false
	}
	field := params.List[0]
	values, ok := a.searchParameter(field)
	if !ok || values.Name() == "" || values.Name() == "_" || !a.plainIntSlice(field.Type) {
		return nil, nil, false
	}
	return values, nil, true
}

// Peak search starts at [0, len(values)-1]. The lower- and upper-bound
// searches start at [0, len(values)).
func (a *analyzer) searchEndpoints(statement ast.Stmt, values *types.Var, peak bool) (*types.Var, *types.Var, bool) {
	if peak {
		return a.binarySearchEndpoints(statement, values)
	}
	assign, low, high, ok := a.searchEndpointPair(statement)
	if !ok {
		return nil, nil, false
	}
	return low, high, a.indexedLengthGuard(assign.Rhs[1], values)
}

// The guard must compare the same two locals as the initializer, written either
// as low < high or as its mirror high > low. The strict comparison's two
// spellings are the only ones admitted; a wrong direction, an inclusive
// operator or a foreign object is refused.
func (a *analyzer) intervalGuard(loop *ast.ForStmt, low, high *types.Var) bool {
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok {
		return false
	}
	bound, ok := a.strictBound(condition, low)
	return ok && a.objectOf(bound) == high
}

// The lower bound tests strict less and the upper bound tests at-most; both
// use the same updates. Peak search has no target, compares the midpoint with
// the next element and keeps the strict comparison only.
func (a *analyzer) intervalBranch(statement ast.Stmt, values, target, low, high,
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
	if !ok || !a.indexedTerm(condition.X, values, center) {
		return false
	}
	if target == nil {
		if condition.Op != token.LSS || !a.indexedSuccessor(condition.Y, values, center) {
			return false
		}
	} else if (condition.Op != token.LSS && condition.Op != token.LEQ) ||
		a.objectOf(condition.Y) != target {
		return false
	}
	return a.binarySearchUpdate(choice.Body.List[0], low, center, token.ADD) &&
		a.setUpperToCenter(elseBody.List[0], high, center)
}

// Setting the upper endpoint to the midpoint keeps only the left half.
func (a *analyzer) setUpperToCenter(statement ast.Stmt, high, center *types.Var) bool {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	return a.objectOf(assign.Lhs[0]) == high && a.objectOf(assign.Rhs[0]) == center
}

// Build separate evidence for the invocation and loop.
func intervalClass(size Dimension, loopEntry, peak bool) classification {
	return intervalClassification(size, loopEntry, intervalEvidence(size.Symbol, loopEntry, peak))
}

// intervalClassification builds the shape every proved interval search shares:
// the conditional logarithmic bound, the len assumption and the scoped reason.
// Only the evidence names the facts of the form that was proved.
func intervalClassification(size Dimension, loopEntry bool, evidence []string) classification {
	return classification{
		bound: Bound{
			Kind:        Theta,
			Expression:  binarySearchWorstExpression(size.Symbol),
			Growth:      GrowthLogarithmic,
			Dimension:   size,
			Certainty:   CertaintyConditional,
			Evidence:    evidence,
			Assumptions: []string{searchAssumption},
		},
		reason:      intervalReason(size, loopEntry),
		assumptions: []string{searchAssumption},
	}
}

// The smaller remaining width gives the lower bound on the number of steps.
func intervalEvidence(symbol string, loopEntry, peak bool) []string {
	if peak {
		return peakEvidence(loopEntry)
	}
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

// Both scopes include the first guard. Only the declaration includes
// endpoint setup and the final return.
func peakEvidence(loopEntry bool) []string {
	first := "the guard tests the closed interval even for an empty slice or a singleton, without indexing either"
	if !loopEntry {
		first = "setup and return take constant work. Empty input returns 0 without indexing the slice"
	}
	return []string{
		first,
		"when the lower endpoint is less than the upper endpoint, the midpoint and its successor both lie in the closed interval",
		"each comparison leaves floor(w/2) or ceil(w/2) of the w candidates",
		"constant work per step gives logarithmic time regardless of input order",
	}
}

func intervalReason(size Dimension, loopEntry bool) string {
	form := "Θ(" + binarySearchWorstExpression(size.Symbol) + ") where " + size.Definition
	if loopEntry {
		return "per loop entry, including the first guard, " + form
	}
	return "per search, including setup and return, " + form
}

// ValidIntervalSearchTime checks the conditional logarithmic bound for a slice search.
// Integer halving uses a different size and can be unconditional.
func (b Bound) ValidIntervalSearchTime() bool {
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
