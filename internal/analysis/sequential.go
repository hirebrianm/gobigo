package analysis

import (
	"go/ast"
)

// A sum requires two complete, direct traversals over distinct parameters.
// Each pass reads its own length even if the backing arrays overlap. The
// ordinary traversal proof permits only local scalar stores in the body.
// Validate the surrounding work against both original slice parameters.
func (a *analyzer) composeSequentialRanges(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	positions := [2]int{}
	loops := [2]*ast.RangeStmt{}
	count := 0
	for position, statement := range declaration.Body.List {
		rangeStatement, ok := statement.(*ast.RangeStmt)
		if !ok {
			continue
		}
		if count == len(loops) {
			return classification{}, false
		}
		positions[count], loops[count] = position, rangeStatement
		count++
	}
	if count != len(loops) {
		return classification{}, false
	}
	var states [2]traversal
	for i, loop := range loops {
		// The loop's own proof is cached, so only the eligibility and the shape of
		// the established bound are asked here; the body is not re-proved.
		class := a.classifyStatement(loop)
		if !class.bound.Supported() || class.bound.Growth != GrowthLinear ||
			class.bound.Certainty != CertaintyEstablished || len(class.bound.Assumptions) > 0 ||
			!hasEvidence(class.bound.Evidence) ||
			class.trips == nil || class.trips.Certainty != CertaintyEstablished {
			return classification{}, false
		}
		state, ok := a.traversalOf(loop)
		if !ok {
			return classification{}, false
		}
		if class.trips.Dimension.Name != state.parameter.Name() {
			return classification{}, false
		}
		states[i] = state
	}
	if states[0].parameter == states[1].parameter {
		return classification{}, false
	}
	// Ordinary constant straight-line work is admitted before, between, and after
	// the two traversals, checked against both parameter objects, and the body may
	// end in a single ordinary return.
	segments := [3][]ast.Stmt{
		declaration.Body.List[:positions[0]],
		declaration.Body.List[positions[0]+1 : positions[1]],
		declaration.Body.List[positions[1]+1:],
	}
	returned := false
	if last := len(segments[2]) - 1; last >= 0 {
		if _, ok := segments[2][last].(*ast.ReturnStmt); ok {
			segments[2], returned = segments[2][:last], true
		}
	}
	for _, segment := range segments {
		for i := range states {
			if !a.straightLine(segment, &states[i]) {
				return classification{}, false
			}
		}
	}
	if returned {
		closing := declaration.Body.List[len(declaration.Body.List)-1]
		for i := range states {
			if !a.returnedOperandsComplete(closing, &states[i]) {
				return classification{}, false
			}
		}
		if !constantPerExecution(a.classifyStatement(closing)) {
			return classification{}, false
		}
	}
	symbols := NestedSymbols(states[0].parameter.Name(), states[1].parameter.Name())
	first := nestedDimension(states[0].parameter, symbols[0])
	second := nestedDimension(states[1].parameter, symbols[1])
	return sequentialRanges(sequentialDeclarationEvidence(symbols[0], symbols[1]),
		first, second, sequentialDeclarationReason(first, second)), true
}

func sequentialDeclarationReason(first, second Dimension) string {
	return "the two full traversals run in sequence, giving Θ(" + SequentialExpression(first.Symbol, second.Symbol) + ") per invocation"
}

func sequentialDeclarationEvidence(firstSymbol, secondSymbol string) []string {
	return []string{
		"the first loop visits " + firstSymbol + " elements and the second visits " + secondSymbol,
		"both loops complete with constant work per element, even if the slices share storage",
		"the surrounding work has constant cost and leaves both slice lengths unchanged",
		"each traversal has a fixed setup cost even when its input is empty",
	}
}
