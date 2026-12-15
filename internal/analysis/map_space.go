package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// The two facts the frequency map proof is conditional on. A sibling file could
// shadow make, and the runtime could fail an allocation, so every measure the
// proof states carries both. The logical-entry model needs no hashing
// assumption, and the proof states nothing about hashing cost or time.
const (
	mapBuiltinAssumption    = "make resolves to the built-in"
	mapAllocationAssumption = "allocation succeeds"
)

// mapAssumptions is the shared assumption list every map measure carries.
func mapAssumptions() []string {
	return []string{mapBuiltinAssumption, mapAllocationAssumption}
}

// The distinct count is stated in the symbol d, unless the source already uses
// d for the parameter itself, in which case both halves of the definition use
// k so one letter never names two different quantities at once.
const (
	mapDimensionSymbol = "d"
	mapFallbackSymbol  = "k"
)

// mapDimension builds the distinct-count dimension of one map proof.
func mapDimension(parameterName string) Dimension {
	symbol := mapDimensionSymbolFor(parameterName)
	return Dimension{
		Name:       parameterName,
		Symbol:     symbol,
		Definition: mapDimensionText(parameterName, symbol),
	}
}

// mapDimensionSymbolFor returns the size symbol the distinct count is stated in.
func mapDimensionSymbolFor(parameterName string) string {
	if parameterName == mapDimensionSymbol {
		return mapFallbackSymbol
	}
	return mapDimensionSymbol
}

// mapDimensionText writes the definition tying the symbol and the parameter
// together, with the bounds the distinct count can take.
func mapDimensionText(parameterName, symbol string) string {
	return symbol + " = number of distinct values in " + parameterName +
		", 0 <= " + symbol + " <= len(" + parameterName + ")"
}

// mapSpace checks the frequency map pattern: a fresh map[int]int counted
// through one range over the declaration's own slice parameter, then the
// counter returned.
//
// The logical model is one fixed-size entry per distinct key. Entries
// accumulate through the traversal, duplicates update an existing entry, and
// nothing is deleted, so the peak retained entries are one per distinct value.
//
// The proof is conditional, and its shape proof is a precondition of every
// measure it states. The map, the counter, the ranged value, and every entry
// read or written are matched by the checker's own object identity and never
// by name, so a declaration that reads a global or another declaration's
// storage, or that adds a step, states nothing. A declaration the checker
// reported a problem in is refused before any measure is built.
func (a *analyzer) mapSpace(declaration *ast.FuncDecl) (*Space, bool) {
	// The signature is the slice sum's, exactly one named parameter written as a
	// plain []int and one unnamed result written as plain int, nongeneric and
	// without a receiver.
	if !a.sumSignature(declaration) || a.declarationHasProblems(declaration) {
		return nil, false
	}
	body := declaration.Body
	if body == nil || len(body.List) != 4 {
		return nil, false
	}
	// The map is the fresh definition of the identifier make's result is bound to,
	// and the call is the predeclared make with exactly the map type and no size
	// hint.
	alloc, ok := body.List[0].(*ast.AssignStmt)
	if !ok || alloc.Tok != token.DEFINE || len(alloc.Lhs) != 1 || len(alloc.Rhs) != 1 {
		return nil, false
	}
	name, ok := alloc.Lhs[0].(*ast.Ident)
	if !ok || name.Name == "_" {
		return nil, false
	}
	seen, ok := a.evidence.defs[name].(*types.Var)
	if !ok || seen == nil {
		return nil, false
	}
	call, ok := alloc.Rhs[0].(*ast.CallExpr)
	if !ok || !a.builtinCall(call, "make") || call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return nil, false
	}
	mapType, ok := call.Args[0].(*ast.MapType)
	if !ok || !a.isPlainInt(mapType.Key) || !a.isPlainInt(mapType.Value) {
		return nil, false
	}
	// The checker's resolved type must be a map, so a spelling the checker typed
	// otherwise, such as a conversion through a named type, states nothing.
	if _, ok := a.evidence.typeOf(call).(*types.Map); !ok {
		return nil, false
	}
	// The loop is a fresh blank-key range directly over the declaration's own
	// slice parameter, with one nonblank value. The header is the sum rule's, and
	// the body guard is not the traversal's, because a map store is not on the
	// straight-line allowlist.
	loop, ok := body.List[2].(*ast.RangeStmt)
	if !ok {
		return nil, false
	}
	state, ok := a.traversalHeader(loop)
	if !ok || !sumHeader(loop) || len(state.ranged) != 1 {
		return nil, false
	}
	ranged := state.ranged[0]
	// The counter is the declaration's own zeroed local declared ahead of the
	// loop, and the three objects are distinct, so no reference can be mistaken
	// for another.
	accumulator, ok := a.zeroedAccumulator(body.List[1], declaration, loop)
	if !ok {
		return nil, false
	}
	if seen == accumulator || seen == ranged || seen == state.parameter ||
		accumulator == ranged || accumulator == state.parameter || ranged == state.parameter {
		return nil, false
	}
	// The body is exactly the two statements in order, each matched by the
	// checker's object, and the closing return hands back the same counter.
	if !a.mapBody(loop.Body, seen, ranged, accumulator) ||
		!a.returnsAccumulator(body.List[3], accumulator) {
		return nil, false
	}
	dimension := mapDimension(state.parameter.Name())
	return &Space{
		Additional: mapEntriesMeasure(dimension),
		Output:     mapOutputMeasure(),
		Scope:      SpaceScope,
		Evidence: []string{
			"one fixed-size logical entry per distinct key in the input, and no entry per duplicate",
			"retained entries accumulate through the traversal with no deletion, so the peak is one entry per distinct value",
			"the map header, the counter and the returned scalar are each constant-width storage matched by the checker's own object identity",
			"the entries grow with the distinct count d, so the header alone is constant",
		},
	}, true
}

// mapBody requires the loop's two statements in order: the counter takes the
// map's entry for the ranged value, then that same entry is incremented. Both
// references are matched by the checker's object and never by name, so a
// statement that reads a different key, stores into another map, or adds a
// third statement states nothing.
func (a *analyzer) mapBody(body *ast.BlockStmt, seen, value, accumulator *types.Var) bool {
	if body == nil || len(body.List) != 2 {
		return false
	}
	read, ok := body.List[0].(*ast.AssignStmt)
	if !ok || read.Tok != token.ADD_ASSIGN || len(read.Lhs) != 1 || len(read.Rhs) != 1 {
		return false
	}
	if a.objectOf(read.Lhs[0]) != accumulator || !a.mapEntry(read.Rhs[0], seen, value) {
		return false
	}
	increment, ok := body.List[1].(*ast.IncDecStmt)
	if !ok || increment.Tok != token.INC {
		return false
	}
	return a.mapEntry(increment.X, seen, value)
}

// mapEntry reports whether one expression reads one entry of the map at the
// ranged value, matched by the checker's object on both the map and the key.
func (a *analyzer) mapEntry(expr ast.Expr, seen, value *types.Var) bool {
	index, ok := expr.(*ast.IndexExpr)
	if !ok {
		return false
	}
	return a.objectOf(index.X) == seen && a.objectOf(index.Index) == value
}

// mapEntriesMeasure builds the map proof's peak additional space, Θ(1 + d): the
// fixed frame, map header and counter beside one retained entry per distinct
// key. The setup keeps the bound true at a zero count, so an empty input states
// the constant storage alone.
func mapEntriesMeasure(dimension Dimension) Bound {
	return Bound{
		Kind:       Theta,
		Expression: linearExpression(dimension.Symbol),
		Growth:     GrowthLinear,
		Dimension:  dimension,
		Certainty:  CertaintyConditional,
		Evidence: []string{
			"one fixed-size logical entry per distinct key, retained for the whole traversal",
			"duplicates update an existing entry and delete nothing, so no key beyond the distinct values ever occupies storage",
			"the fixed logical call frame, the map header and the counter, which the 1 covers even for an empty input",
		},
		Assumptions: mapAssumptions(),
	}
}

// mapOutputMeasure builds the map proof's output space, Θ(1): the one
// fixed-width scalar the declaration returns.
func mapOutputMeasure() Bound {
	return Bound{
		Kind:        Theta,
		Expression:  "1",
		Growth:      GrowthConstant,
		Certainty:   CertaintyConditional,
		Evidence:    []string{spaceOutputFact},
		Assumptions: mapAssumptions(),
	}
}

// mapSupported validates the frequency map record as one complete proof: a
// linear measure over the distinct-count size beside a constant output
// measure, both conditional on the same two assumptions, and neither a total
// nor a cumulative allocation. A record carrying a conditional measure is only
// ever a clone or this shape, and the clone is routed away by its cumulative
// allocation, so any measure that is missing, of the wrong class, stated in a
// different size, or conditional on something else refuses the whole record.
func (s Space) mapSupported() bool {
	if s.Total != nil || s.CumulativeAllocation != nil {
		return false
	}
	dimension := s.Additional.Dimension
	if !provedMapSize(dimension) {
		return false
	}
	return mapEntries(s.Additional, dimension) && conditionalStorageConstant(s.Output, mapAssumptions())
}

// mapEntries reports whether one measure is the map proof's linear entry-storage
// bound over the distinct count: a tight Θ(1 + symbol) in the setup-keeping
// linear class, in the very size the proof names, conditional on the two shared
// assumptions, and carrying evidence of its own. want is the dimension the proof
// states, so a measure that names a different size, or one that is not a proved
// size, is refused.
func mapEntries(measure Bound, want Dimension) bool {
	if measure.Kind != Theta || measure.Growth != GrowthLinear {
		return false
	}
	if measure.Expression != linearExpression(want.Symbol) || measure.Dimension != want {
		return false
	}
	if !noSize(measure.InnerDimension) {
		return false
	}
	if measure.Certainty != CertaintyConditional || !slices.Equal(measure.Assumptions, mapAssumptions()) {
		return false
	}
	return hasEvidence(measure.Evidence) && measure.Supported()
}

// provedMapSize reports whether a dimension is the distinct-count size the map
// proof states: a parameter name, the symbol that parameter's distinct count
// takes, and the definition tying the two together.
func provedMapSize(dimension Dimension) bool {
	if dimension.Name == "" || dimension.Symbol != mapDimensionSymbolFor(dimension.Name) {
		return false
	}
	return dimension.Definition == mapDimensionText(dimension.Name, dimension.Symbol)
}
