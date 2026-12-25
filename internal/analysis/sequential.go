package analysis

import (
	"go/ast"
)

// A sum requires two complete, direct traversals, over distinct parameters or over
// one parameter proved twice. Each pass reads its own length even if the backing
// arrays overlap. The ordinary traversal proof admits straight-line fixed-width work
// in the body, including stores through the loop's own key. Validate the surrounding
// work against both original slice parameters.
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
	sameSlice := states[0].parameter == states[1].parameter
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
	if sameSlice {
		// One parameter proved twice: both visits count, so the bound carries one size.
		return sameSliceRanges(states[0]), true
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

// sameSliceRanges proves the Θ(1 + n) of one slice parameter traversed twice in
// sequence. Both loops visit every element in turn, so the visits add to 2n while
// the bound stays stated in the single size the parameter defines. The traversal
// state supplies that size, so the symbol cannot drift from the loops' own.
func sameSliceRanges(state traversal) classification {
	dimension := state.dimension()
	return linear(sameSliceEvidence(dimension.Symbol), dimension, sameSliceReason(dimension.Symbol))
}

func sameSliceReason(symbol string) string {
	return "the two full traversals run in sequence over the same slice, giving Θ(1 + " + symbol +
		") per invocation"
}

// sameSliceEvidence claims only what the two proofs and the validated surroundings
// establish: the order of the visits and the stability of the length. It says nothing
// about the elements, which the bodies may read or store.
func sameSliceEvidence(symbol string) []string {
	return []string{
		"both loops range over one slice parameter, matched by the checker's own object identity and never by name",
		"the two loops are statements in sequence, so their visits add to 2" + symbol +
			" over one invocation and neither loop's count depends on the other",
		"the work before, between and after the loops has constant cost and leaves the slice length unchanged, " +
			"so both loops traverse the same length",
		"each traversal has a fixed setup cost even when the slice is nil or empty",
	}
}

func sequentialDeclarationEvidence(firstSymbol, secondSymbol string) []string {
	return []string{
		"the first loop visits " + firstSymbol + " elements and the second visits " + secondSymbol,
		"both loops complete with constant work per element, even if the slices share storage",
		"the surrounding work has constant cost and leaves both slice lengths unchanged",
		"each traversal has a fixed setup cost even when its input is empty",
	}
}
