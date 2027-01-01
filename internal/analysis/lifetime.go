package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// lifetimeSpace recognizes a loop that copies one slice parameter into a fresh
// buffer on each iteration of a bare range over a second slice parameter. Only
// the integer result of copy reaches the accumulator. No reference to the
// buffer survives the iteration, regardless of when the runtime reclaims storage.
//
// Which parameter plays which role comes from the syntax that uses them: the
// ranged operand fixes the count of iterations, and the copied one fixes the size
// of each buffer. The declaration may therefore spell the pair in either order.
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
	body := declaration.Body
	if body == nil || len(body.List) != 3 {
		return nil, false
	}
	loop, ok := body.List[1].(*ast.RangeStmt)
	if !ok {
		return nil, false
	}
	// The same shared role check the scan loop uses keeps the range bare, reads the
	// two roles off its operand and holds the pair to two distinct checker objects.
	rounds, values, ok := a.loopRoleParameters(declaration, loop)
	if !ok {
		return nil, false
	}
	accumulator, ok := a.zeroedPrelude(body.List[0], declaration, body.List[1])
	if !ok {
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
	return a.accumulatorTakesCopy(body.List[1], accumulator, destination, values)
}

// accumulatorTakesCopy reports whether one statement is the single statement both
// copying rules accept: the accumulator's own object taking the integer result of
// one built-in copy that writes into destination and reads from source, with
// neither side spelled with an ellipsis. Which statement carries it and how the
// destination was bound are the caller's questions.
func (a *analyzer) accumulatorTakesCopy(statement ast.Stmt, accumulator, destination, values *types.Var) bool {
	addAssign, ok := statement.(*ast.AssignStmt)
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

// scratchBufferSpace recognizes the lifetime pattern's sibling in which the
// throwaway buffer is bound once ahead of the loop instead of inside it:
//
//	func Reuse(rounds, values []int) int {
//	    total := 0
//	    tmp := make([]int, len(values))
//	    for range rounds {
//	        total += copy(tmp, values)
//	    }
//	    return total
//	}
//
// Every pass writes into that one buffer, so the peak is one buffer whatever the
// iteration count is and the whole invocation allocates it once. The two parameters
// keep the roles, types and either spelling order the lifetime rule reads, and no
// time claim is added here.
func (a *analyzer) scratchBufferSpace(declaration *ast.FuncDecl) (*Space, bool) {
	if declaration.Recv != nil || declaration.Type.TypeParams != nil {
		return nil, false
	}
	if a.declarationHasProblems(declaration) {
		return nil, false
	}
	if !a.resultIsPlainInt(declaration) {
		return nil, false
	}
	body := declaration.Body
	if body == nil || len(body.List) != 4 {
		return nil, false
	}
	loop, ok := body.List[2].(*ast.RangeStmt)
	if !ok {
		return nil, false
	}
	rounds, values, ok := a.loopRoleParameters(declaration, loop)
	if !ok {
		return nil, false
	}
	accumulator, ok := a.zeroedPrelude(body.List[0], declaration, loop)
	if !ok {
		return nil, false
	}
	// The buffer is the fresh local ahead of the loop, and it may be neither
	// parameter: the inputs may share backing with each other, but the scratch has
	// to be storage of its own.
	destination, ok := a.freshIntSliceBinding(body.List[1], values)
	if !ok || destination == rounds || destination == values {
		return nil, false
	}
	if !a.scratchBufferBody(loop.Body, accumulator, destination, values) {
		return nil, false
	}
	if !a.returnsAccumulator(body.List[3], accumulator) {
		return nil, false
	}
	// Only the buffer's own length enters the record. The iteration count changes
	// how often the same buffer is written and nothing about how much storage the
	// invocation holds, so it states no size of its own. The count of backing
	// elements is the slice clone proof's own measure: one make over this size,
	// counted once per invocation.
	dimension := cloneDimension(values.Name())
	// The buffer is the plain int slice the shape bound proved, so its allocation is
	// the clone measure's own, over this proof's size.
	allocation := cloneAllocationMeasure(dimension, materialInt, sliceAssumptions())
	return &Space{
		Additional:           scratchBufferWorking(dimension),
		Output:               lifetimeOutputMeasure(),
		CumulativeAllocation: &allocation,
		Total:                nil,
		Scope:                SpaceScope,
		Evidence:             scratchBufferEvidence(dimension),
	}, true
}

// scratchBufferBody requires the loop's whole body to be the one statement that adds
// that copy's result into the accumulator. Nothing else in the declaration names the
// buffer, so no reference to it escapes the statement and no second buffer or rebind
// can appear.
func (a *analyzer) scratchBufferBody(body *ast.BlockStmt, accumulator *types.Var,
	destination, values *types.Var) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	return a.accumulatorTakesCopy(body.List[0], accumulator, destination, values)
}

// scratchBufferEvidence names the facts the reused buffer record rests on: the one
// allocation ahead of the loop, the reason no pass adds storage, and the two empty
// inputs. The make runs before the range, so an empty ranged parameter still costs
// the whole buffer, while an empty buffer allocates no logical elements however
// many passes run over it.
func scratchBufferEvidence(dimension Dimension) []string {
	return []string{
		"make allocates one buffer of " + dimension.Symbol + " elements before the loop, and every entry into " +
			"the loop copies into that same buffer",
		"the body's only reference to that buffer is as the destination of the built-in copy, and the " +
			"accumulator takes only that copy's integer result",
		"the peak is the frame plus that one buffer whatever the iteration count is, and the invocation " +
			"allocates the buffer once",
		"the make runs before the range, so a zero iteration count still allocates the whole buffer",
		"an empty buffer leaves the fixed frame and the one returned integer, and allocates no logical elements",
	}
}

// scratchBufferWorking builds the reused buffer proof's peak additional space: the
// constant frame plus the one buffer the iterations write into, Θ(1 + symbol) over
// the buffer's own length. That length is the whole of the size, so an empty or a
// nonempty ranged parameter states the same bound.
func scratchBufferWorking(dimension Dimension) Bound {
	return Bound{
		Kind:       Theta,
		Expression: linearExpression(dimension.Symbol),
		Growth:     GrowthLinear,
		Dimension:  dimension,
		Certainty:  CertaintyConditional,
		Evidence: []string{
			"one buffer of " + dimension.Symbol + " elements is in reach for the whole invocation, so the peak " +
				"counts it once however many passes write into it",
			"the leading 1 covers the fixed logical call frame and the fixed-width locals",
		},
		Assumptions: sliceAssumptions(),
	}
}

// scratchBufferSupported validates the reused buffer record as one complete proof:
// a conditional working measure and the cumulative allocation both stated over the
// one collision-safe size of the buffer, a constant conditional output measure, all
// conditional on the shared assumptions, and no total.
func (s Space) scratchBufferSupported() bool {
	if s.Total != nil || s.CumulativeAllocation == nil {
		return false
	}
	dimension := s.Additional.Dimension
	if !provedSizeName(dimension.Name) || !provedSize(dimension) {
		return false
	}
	// Working and allocation are checked against the one size, so a record whose
	// two growing measures name different sizes is refused.
	if !provedScratchWorking(s.Additional, dimension, sliceAssumptions()) {
		return false
	}
	return conditionalStorageConstant(s.Output, sliceAssumptions()) &&
		conditionalElements(*s.CumulativeAllocation, dimension, sliceAssumptions())
}

// provedScratchWorking reports whether one measure is a conditional proof's inclusive
// bound over the very size the record names: a tight Θ(1 + symbol) in the setup class,
// in that size and no second one, conditional on exactly the stated assumptions in
// their stated order, and carrying evidence of its own. The reused buffer proof states
// it over the shared assumptions and the materialization family's extra-slot member
// over its own one further condition, so the caller names the list.
func provedScratchWorking(measure Bound, want Dimension, assumptions []string) bool {
	if measure.Kind != Theta || measure.Growth != GrowthLinear {
		return false
	}
	if measure.Expression != linearExpression(want.Symbol) || measure.Dimension != want {
		return false
	}
	if !noSize(measure.InnerDimension) {
		return false
	}
	if measure.Certainty != CertaintyConditional || !slices.Equal(measure.Assumptions, assumptions) {
		return false
	}
	return hasEvidence(measure.Evidence) && measure.Supported()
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
	return lifetimeBound(measure, GrowthConditionalBuffer,
		ConditionalBufferExpression(outer.Symbol, inner.Symbol), outer, inner)
}

// lifetimeAllocation reports whether one measure is the lifetime proof's
// cumulative product allocation over both sizes.
func lifetimeAllocation(measure Bound, outer, inner Dimension) bool {
	return lifetimeBound(measure, GrowthProductAllocation,
		ProductAllocationExpression(outer.Symbol, inner.Symbol), outer, inner)
}

// Both measures must describe the same ordered pair of sizes and assumptions.
// Growth and expression distinguish peak storage from cumulative allocation.
func lifetimeBound(measure Bound, growth Growth, expression string, outer, inner Dimension) bool {
	if measure.Kind != Theta || measure.Growth != growth || measure.Expression != expression {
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
	if !provedSizeName(outer.Name) || !provedSizeName(inner.Name) || outer.Name == inner.Name {
		return false
	}
	want := NestedSymbols(outer.Name, inner.Name)
	return provedLifetimeSize(outer, want[0]) && provedLifetimeSize(inner, want[1])
}

// provedSizeName reports whether a dimension's parameter name is one a storage
// proof may state a size in: a real identifier and not the blank.
func provedSizeName(name string) bool {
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
