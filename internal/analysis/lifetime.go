package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// lifetimeSpace recognizes a loop that copies the second slice into a fresh
// buffer on each iteration over the first slice. Only the integer result of
// copy reaches the accumulator. No reference to the buffer survives the
// iteration, regardless of when the runtime reclaims storage.
func (a *analyzer) lifetimeSpace(declaration *ast.FuncDecl) (*Space, bool) {
	if declaration.Recv != nil || declaration.Type.TypeParams != nil {
		return nil, false
	}
	if a.declarationHasProblems(declaration) {
		return nil, false
	}
	if !a.resultIsPlainInt(declaration) {
		return nil, false
	}
	// The two parameters are the declaration's own, each its own object, so a
	// pair over one slice written twice states nothing.
	rounds, values, ok := a.indexedSlices(declaration)
	if !ok || rounds == values {
		return nil, false
	}
	body := declaration.Body
	if body == nil || len(body.List) != 3 {
		return nil, false
	}
	accumulator, ok := a.zeroedAccumulator(body.List[0], declaration, body.List[1])
	if !ok {
		return nil, false
	}
	loop, ok := body.List[1].(*ast.RangeStmt)
	if !ok || !a.lifetimeHeader(loop, rounds) {
		return nil, false
	}
	if !a.lifetimeBody(loop.Body, accumulator, values) {
		return nil, false
	}
	if !a.returnsAccumulator(body.List[2], accumulator) {
		return nil, false
	}
	symbols := NestedSymbols(rounds.Name(), values.Name())
	outer := nestedDimension(rounds, symbols[0])
	inner := nestedDimension(values, symbols[1])
	allocation := lifetimeAllocationMeasure(outer, inner)
	return &Space{
		Additional:           lifetimeWorkingMeasure(outer, inner),
		Output:               lifetimeOutputMeasure(),
		CumulativeAllocation: &allocation,
		Total:                nil,
		Scope:                SpaceScope,
		Evidence:             lifetimeEvidence(outer, inner),
	}, true
}

// lifetimeHeader requires a direct range with both operands omitted.
func (a *analyzer) lifetimeHeader(loop *ast.RangeStmt, parameter *types.Var) bool {
	// for range rounds has Tok = ILLEGAL (0) because there is no assignment.
	if loop.Key != nil || loop.Value != nil {
		return false
	}
	return a.objectOf(loop.X) == parameter
}

// lifetimeBody requires exactly two statements: a fresh make binding, and the
// accumulator taking that copy's result. The two shapes are the slice clone
// proof's, checked by the same helpers, and the only extra fact here is which
// objects the destination may not be.
func (a *analyzer) lifetimeBody(body *ast.BlockStmt, accumulator, values *types.Var) bool {
	if body == nil || len(body.List) != 2 {
		return false
	}
	destination, ok := a.freshIntSliceBinding(body.List[0], values)
	if !ok || destination == accumulator || destination == values {
		return false
	}
	addAssign, ok := body.List[1].(*ast.AssignStmt)
	if !ok || addAssign.Tok != token.ADD_ASSIGN || len(addAssign.Lhs) != 1 || len(addAssign.Rhs) != 1 {
		return false
	}
	if a.objectOf(addAssign.Lhs[0]) != accumulator {
		return false
	}
	return a.copyIntoIntSlice(addAssign.Rhs[0], destination, values)
}

// lifetimeEvidence names the facts every lifetime measure rests on, each stated
// in the symbols the proof assigned to the two lengths. These are the clauses a
// reader is shown, so they carry the whole of what the proof establishes: what
// each entry allocates, why nothing retains it, when no buffer exists at all, and
// what a zero count contributes.
func lifetimeEvidence(outer, inner Dimension) []string {
	return []string{
		"each entry into the outer loop allocates one logical buffer of " + inner.Symbol + " elements",
		"the body's only reference to that buffer is as the destination of the built-in copy, and the " +
			"accumulator takes only that copy's integer result, so nothing retains it past that statement",
		"no buffer exists before the first entry, and none at all when " + outer.Symbol + " is zero",
		"cumulative allocation is zero if either slice is empty",
	}
}

// lifetimeWorkingMeasure builds the lifetime proof's peak additional space,
// Θ(1 + min(1, n)·m) over the two sizes. The leading 1 covers the constant frame
// even when the outer count is zero, and the factor is 1 once the outer loop is
// entered and 0 before it, so the bound is 1 + m where the loop runs at least once
// and the frame alone where it does not.
func lifetimeWorkingMeasure(outer, inner Dimension) Bound {
	return Bound{
		Kind:           Theta,
		Expression:     ConditionalBufferExpression(outer.Symbol, inner.Symbol),
		Growth:         GrowthConditionalBuffer,
		Dimension:      outer,
		InnerDimension: inner,
		Certainty:      CertaintyConditional,
		Evidence:       lifetimeWorkingEvidence(outer, inner),
		Assumptions:    sliceAssumptions(),
	}
}

// lifetimeWorkingEvidence names the facts that shape the working bound: why the
// peak is one buffer, and what the leading 1 and the factor of at most one each
// contribute.
func lifetimeWorkingEvidence(outer, inner Dimension) []string {
	return []string{
		"one buffer of " + inner.Symbol + " elements is in reach at a time, so the peak counts one buffer " +
			"rather than one per entry",
		"the leading 1 covers the fixed logical call frame and the fixed-width locals",
		"the buffer contributes " + inner.Symbol + " elements to the peak only when " + outer.Symbol + " is positive",
	}
}

// lifetimeOutputMeasure builds the lifetime proof's output space, Θ(1): the
// one fixed-width scalar the declaration returns.
func lifetimeOutputMeasure() Bound {
	return Bound{
		Kind:        Theta,
		Expression:  "1",
		Growth:      GrowthConstant,
		Certainty:   CertaintyConditional,
		Evidence:    []string{spaceOutputFact},
		Assumptions: sliceAssumptions(),
	}
}

// lifetimeAllocationMeasure builds the lifetime proof's cumulative allocation:
// outer·inner backing elements. Each of the outer entries allocates one buffer of
// inner elements, and all of those buffers are allocated over one invocation.
func lifetimeAllocationMeasure(outer, inner Dimension) Bound {
	return Bound{
		Kind:           Theta,
		Expression:     ProductAllocationExpression(outer.Symbol, inner.Symbol),
		Growth:         GrowthProductAllocation,
		Dimension:      outer,
		InnerDimension: inner,
		Certainty:      CertaintyConditional,
		Evidence:       lifetimeAllocationEvidence(outer, inner),
		Assumptions:    sliceAssumptions(),
	}
}

// lifetimeAllocationEvidence names the facts the allocation total is counted from,
// and what a total is not.
func lifetimeAllocationEvidence(outer, inner Dimension) []string {
	return []string{
		"each of the " + outer.Symbol + " entries contributes one buffer of " + inner.Symbol + " elements",
		"the total is over one invocation and is not a peak, so it says nothing about how much storage is " +
			"in reach at any one moment",
	}
}

// lifetimeSupported validates the allocation lifetime record as one complete
// proof: a conditional buffer working measure, a constant output measure, and a
// product allocation measure, all conditional on the same two assumptions, over
// one collision-safe pair of sizes, and no total.
func (s Space) lifetimeSupported() bool {
	if s.Total != nil {
		return false
	}
	if !conditionalStorageConstant(s.Output, sliceAssumptions()) {
		return false
	}
	outer := s.Additional.Dimension
	inner := s.Additional.InnerDimension
	if !provedLifetimePair(outer, inner) {
		return false
	}
	// Both measures are checked against this one pair, so a record whose two
	// measures name different sizes is refused even where each half looks whole.
	return lifetimeWorking(s.Additional, outer, inner) &&
		lifetimeAllocation(*s.CumulativeAllocation, outer, inner)
}

// lifetimeWorking reports whether one measure is the lifetime proof's working
// buffer bound over both sizes.
func lifetimeWorking(measure Bound, outer, inner Dimension) bool {
	if measure.Kind != Theta || measure.Growth != GrowthConditionalBuffer {
		return false
	}
	if measure.Expression != ConditionalBufferExpression(outer.Symbol, inner.Symbol) {
		return false
	}
	if measure.Dimension != outer || measure.InnerDimension != inner {
		return false
	}
	if measure.Certainty != CertaintyConditional || !slices.Equal(measure.Assumptions, sliceAssumptions()) {
		return false
	}
	return hasEvidence(measure.Evidence) && measure.Supported()
}

// lifetimeAllocation reports whether one measure is the lifetime proof's
// cumulative product allocation over both sizes.
func lifetimeAllocation(measure Bound, outer, inner Dimension) bool {
	if measure.Kind != Theta || measure.Growth != GrowthProductAllocation {
		return false
	}
	if measure.Expression != ProductAllocationExpression(outer.Symbol, inner.Symbol) {
		return false
	}
	if measure.Dimension != outer || measure.InnerDimension != inner {
		return false
	}
	if measure.Certainty != CertaintyConditional || !slices.Equal(measure.Assumptions, sliceAssumptions()) {
		return false
	}
	return hasEvidence(measure.Evidence) && measure.Supported()
}

// provedLifetimePair reports whether two dimensions are the collision-safe pair
// of sizes the lifetime proof states, checked jointly rather than one at a time.
//
// Each half alone can look whole and still be wrong. Two halves over the same
// parameter name state two definitions of one quantity, and two halves whose
// symbols are not the ones NestedSymbols assigns to those two names in that
// order restate the sizes in letters the proof never assigned, so a record that
// forges both definitions and both expressions coherently would otherwise pass.
func provedLifetimePair(outer, inner Dimension) bool {
	if !provedLifetimeName(outer.Name) || !provedLifetimeName(inner.Name) || outer.Name == inner.Name {
		return false
	}
	want := NestedSymbols(outer.Name, inner.Name)
	return provedLifetimeSize(outer, want[0]) && provedLifetimeSize(inner, want[1])
}

// provedLifetimeName reports whether a dimension's parameter name is one the
// lifetime proof may state a size in: a real identifier and not the blank.
func provedLifetimeName(name string) bool {
	return token.IsIdentifier(name) && name != "_"
}

// provedLifetimeSize reports whether one dimension states its parameter's length
// in exactly the symbol the caller says the pair assigns it.
func provedLifetimeSize(dimension Dimension, symbol string) bool {
	if dimension.Symbol != symbol {
		return false
	}
	return dimension.Definition == symbol+" = len("+dimension.Name+")"
}
