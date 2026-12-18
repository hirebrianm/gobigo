package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// firstOccurrenceSearch matches the closed-interval search that remembers the
// leftmost match while it keeps halving, over a []int slice and an int target.
// The caller has already refused a declaration with problems, a receiver, type
// parameters, the wrong parameter or result types, or a body that is not
// exactly three statements: the endpoint definition, the guarded loop and the
// final return. Every reference below is matched by the checker's object
// identity, so each name denotes the one object it spells.
func (a *analyzer) firstOccurrenceSearch(body []ast.Stmt, values, target *types.Var) (classification, bool) {
	low, high, found, ok := a.firstOccurrenceEndpoints(body[0], values)
	if !ok {
		return classification{}, false
	}
	loop, ok := body[1].(*ast.ForStmt)
	if !ok || loop.Init != nil || loop.Post != nil || !a.binarySearchInterval(loop, low, high) {
		return classification{}, false
	}
	center, ok := a.binarySearchCenter(loop.Body, low, high)
	if !ok {
		return classification{}, false
	}
	if !a.firstOccurrenceBranch(loop.Body.List[1], values, target, low, high, center, found) {
		return classification{}, false
	}
	returnStatement, ok := body[2].(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 || a.objectOf(returnStatement.Results[0]) != found {
		return classification{}, false
	}
	names := []string{values.Name(), target.Name(), low.Name(), high.Name(), center.Name(), found.Name()}
	symbol := searchSymbolFor(names...)
	size := searchDimension(values, symbol)
	a.statements[loop] = intervalClassification(size, true, firstOccurrenceEvidence(size.Symbol, true))
	return intervalClassification(size, false, firstOccurrenceEvidence(size.Symbol, false)), true
}

// firstOccurrenceEndpoints matches the opening statement, which declares three
// fresh integer locals: the two endpoints and the accumulator that remembers a
// match. The upper endpoint is the last valid index and the accumulator starts
// at the miss marker.
func (a *analyzer) firstOccurrenceEndpoints(statement ast.Stmt, values *types.Var) (*types.Var, *types.Var, *types.Var, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 3 || len(assign.Rhs) != 3 {
		return nil, nil, nil, false
	}
	low, ok := a.freshIntegerLocal(assign.Lhs[0], types.Int)
	if !ok {
		return nil, nil, nil, false
	}
	high, ok := a.freshIntegerLocal(assign.Lhs[1], types.Int)
	if !ok || low == high || !zeroLiteral(assign.Rhs[0]) || !a.lengthMinusOne(assign.Rhs[1], values) {
		return nil, nil, nil, false
	}
	found, ok := a.freshIntegerLocal(assign.Lhs[2], types.Int)
	if !ok || found == low || found == high || !isMinusOne(assign.Rhs[2]) {
		return nil, nil, nil, false
	}
	return low, high, found, true
}

// firstOccurrenceBranch checks the loop body's one if statement: the element at
// the midpoint against the target with at-least, saving a match and moving the
// upper endpoint down in one branch and moving the lower endpoint up in the
// other. Both updates discard the midpoint, and the else is one visible block.
func (a *analyzer) firstOccurrenceBranch(statement ast.Stmt, values, target, low, high, center, found *types.Var) bool {
	choice, ok := statement.(*ast.IfStmt)
	if !ok || choice.Init != nil || choice.Body == nil || choice.Else == nil {
		return false
	}
	elseBody, ok := choice.Else.(*ast.BlockStmt)
	if !ok || len(choice.Body.List) != 2 || len(elseBody.List) != 1 {
		return false
	}
	condition, ok := choice.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.GEQ || !a.indexedTerm(condition.X, values, center) ||
		a.objectOf(condition.Y) != target {
		return false
	}
	if !a.firstOccurrenceStore(choice.Body.List[0], values, target, center, found) {
		return false
	}
	return a.binarySearchUpdate(choice.Body.List[1], high, center, token.SUB) &&
		a.binarySearchUpdate(elseBody.List[0], low, center, token.ADD)
}

// firstOccurrenceStore checks the equality test that saves the midpoint: it
// compares the midpoint element against the target, stores exactly that
// midpoint, and carries no else, so a match never ends the search.
func (a *analyzer) firstOccurrenceStore(statement ast.Stmt, values, target, center, found *types.Var) bool {
	choice, ok := statement.(*ast.IfStmt)
	if !ok || choice.Init != nil || choice.Else != nil || choice.Body == nil || len(choice.Body.List) != 1 {
		return false
	}
	condition, ok := choice.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.EQL || !a.indexedTerm(condition.X, values, center) ||
		a.objectOf(condition.Y) != target {
		return false
	}
	assign, ok := choice.Body.List[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	return a.objectOf(assign.Lhs[0]) == found && a.objectOf(assign.Rhs[0]) == center
}

// firstOccurrenceEvidence names the facts that bound the proved search. The
// declaration scope adds the constant setup and return; the loop scope does not.
func firstOccurrenceEvidence(symbol string, loopEntry bool) []string {
	first := "the loop tests the closed interval even for an empty slice, without indexing the slice"
	if !loopEntry {
		first = "endpoint setup and the final return take constant time, and the loop tests even for an empty slice without indexing it"
	}
	return []string{
		first,
		"while low <= high, the midpoint low + (high-low)/2 lies between low and high without overflow",
		"discarding the midpoint reduces width w to floor(w/2) or floor((w-1)/2), both zero when w = 1",
		"the step count is logarithmic, between floor(log₂(1 + " + symbol + ")) and ceil(log₂(1 + " + symbol + "))",
		"each step takes constant time. Equality saves the midpoint and never ends the loop early",
		"finding the first occurrence requires a sorted slice. The time bound assumes no order",
	}
}
