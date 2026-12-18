package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// occurrenceSearch matches the closed-interval searches that remember a match
// while they keep halving, over a []int slice and an int target: a first
// occurrence remembers the leftmost match and a last occurrence the rightmost.
// The caller has already refused a declaration with problems, a receiver, type
// parameters, the wrong parameter or result types, or a body that is not
// exactly three statements: the endpoint definition, the guarded loop and the
// final return. Every reference below is matched by the checker's object
// identity, so each name denotes the one object it spells.
func (a *analyzer) occurrenceSearch(body []ast.Stmt, values, target *types.Var) (classification, bool) {
	low, high, found, ok := a.occurrenceEndpoints(body[0], values)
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
	last, ok := a.occurrenceBranch(loop.Body.List[1], values, target, low, high, center, found)
	if !ok {
		return classification{}, false
	}
	returnStatement, ok := body[2].(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 || a.objectOf(returnStatement.Results[0]) != found {
		return classification{}, false
	}
	names := []string{values.Name(), target.Name(), low.Name(), high.Name(), center.Name(), found.Name()}
	symbol := searchSymbolFor(names...)
	size := searchDimension(values, symbol)
	a.statements[loop] = intervalClassification(size, true, occurrenceEvidence(size.Symbol, true, last))
	return intervalClassification(size, false, occurrenceEvidence(size.Symbol, false, last)), true
}

// occurrenceEndpoints matches the opening statement, which declares three
// fresh integer locals: the two endpoints and the accumulator that remembers a
// match. The upper endpoint is the last valid index and the accumulator starts
// at the miss marker.
func (a *analyzer) occurrenceEndpoints(statement ast.Stmt, values *types.Var) (*types.Var, *types.Var, *types.Var, bool) {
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

// occurrenceBranch checks the loop body's one if statement: the element at the
// midpoint against the target, saving a match and moving the endpoints in the
// two branches. Only the two exact pairings of comparison and updates are
// accepted: at-least discards the right half for a first occurrence, and
// at-most discards the left half for a last one. The returned bool names the
// direction whose pairing matched, so the evidence never describes the other
// search. Both updates discard the midpoint, and the else is one visible block.
func (a *analyzer) occurrenceBranch(statement ast.Stmt, values, target, low, high, center,
	found *types.Var) (bool, bool) {
	choice, ok := statement.(*ast.IfStmt)
	if !ok || choice.Init != nil || choice.Body == nil || choice.Else == nil {
		return false, false
	}
	elseBody, ok := choice.Else.(*ast.BlockStmt)
	if !ok || len(choice.Body.List) != 2 || len(elseBody.List) != 1 {
		return false, false
	}
	condition, ok := choice.Cond.(*ast.BinaryExpr)
	if !ok || !a.indexedTerm(condition.X, values, center) || a.objectOf(condition.Y) != target {
		return false, false
	}
	if !a.occurrenceStore(choice.Body.List[0], values, target, center, found) {
		return false, false
	}
	switch condition.Op {
	case token.GEQ:
		// A first occurrence keeps the left half: the upper endpoint moves
		// down past the midpoint and the else moves the lower one up.
		return false, a.binarySearchUpdate(choice.Body.List[1], high, center, token.SUB) &&
			a.binarySearchUpdate(elseBody.List[0], low, center, token.ADD)
	case token.LEQ:
		// A last occurrence keeps the right half: the lower endpoint moves
		// up past the midpoint and the else moves the upper one down.
		return true, a.binarySearchUpdate(choice.Body.List[1], low, center, token.ADD) &&
			a.binarySearchUpdate(elseBody.List[0], high, center, token.SUB)
	}
	return false, false
}

// occurrenceStore checks the equality test that saves the midpoint: it
// compares the midpoint element against the target, stores exactly that
// midpoint, and carries no else, so a match never ends the search.
func (a *analyzer) occurrenceStore(statement ast.Stmt, values, target, center, found *types.Var) bool {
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

// occurrenceEvidence names the facts that bound the proved search. The
// declaration scope adds the constant setup and return; the loop scope does
// not. Only the closing fact names the direction, so the evidence for a last
// occurrence never describes a first one.
func occurrenceEvidence(symbol string, loopEntry, last bool) []string {
	opening := "the loop tests the closed interval even for an empty slice, without indexing the slice"
	if !loopEntry {
		opening = "endpoint setup and the final return take constant time, and the loop tests even for an empty slice without indexing it"
	}
	which := "first"
	if last {
		which = "last"
	}
	return []string{
		opening,
		"while low <= high, the midpoint low + (high-low)/2 lies between low and high without overflow",
		"discarding the midpoint reduces width w to floor(w/2) or floor((w-1)/2), both zero when w = 1",
		"the step count is logarithmic, between floor(log₂(1 + " + symbol + ")) and ceil(log₂(1 + " + symbol + "))",
		"each step takes constant time. Equality saves the midpoint and never ends the loop early",
		"finding the " + which + " occurrence requires a sorted slice. The time bound assumes no order",
	}
}
