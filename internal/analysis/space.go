package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// SpaceScope applies to all storage measures on a declaration.
const SpaceScope = "one invocation of this declaration"

// The two facts one storage proof rests on, each naming one measure. The
// modelling limits are stated once in the package documentation and the help,
// not per declaration, so these name the facts alone.
const (
	spaceAdditionalFact = "a fixed logical call frame plus fixed-width locals, excluding inputs and results"
	spaceOutputFact     = "one fixed-width scalar returned"
)

// Space records logical storage over one invocation. The scalar and slice
// sum rules both separate working storage from the returned value, and the
// slice sum alone reports total space. The slice allocation and copying rule
// alone reports a cumulative allocation. The frequency map rule reports two
// conditional measures, a linear one over the distinct-key count beside a
// constant output. Missing measures are unknown.
type Space struct {
	// Additional is the logical storage the invocation sets aside beyond its
	// inputs and its result.
	Additional Bound
	// Output is the logical storage of the one value the declaration returns.
	Output Bound
	// Total counts existing input and peak working and output storage without
	// double counting. Slice storage is measured by length, excluding spare capacity.
	Total *Bound
	// CumulativeAllocation counts newly allocated logical elements per invocation.
	// A nil bound means the proof makes no allocation claim.
	CumulativeAllocation *Bound
	// Scope states what every measure is measured over, which is one invocation
	// of the declaration they belong to.
	Scope string
	// Evidence names the facts every measure rests on, one short clause per fact.
	Evidence []string
}

// ConditionalMeasure returns the bound that supplies the size and shared
// assumptions for conditional storage. Unconditional and invalid records return nil.
func (s *Space) ConditionalMeasure() *Bound {
	if s == nil || !s.Supported() {
		return nil
	}
	if s.CumulativeAllocation != nil {
		return &s.Output
	}
	if s.Total == nil && s.Additional.Certainty == CertaintyConditional {
		return &s.Additional
	}
	return nil
}

// Supported checks all measures together so a partial or mixed record cannot render.
func (s Space) Supported() bool {
	if s.Scope != SpaceScope || !hasEvidence(s.Evidence) {
		return false
	}
	if s.CumulativeAllocation != nil {
		return s.cloneSupported()
	}
	return s.scalarOrSumSupported() || s.mapSupported()
}

// cloneSupported validates the slice-clone record as one complete proof: a
// constant working measure beside two linear element measures over the same size,
// all conditional on the same two assumptions, and no total. A record carrying a
// cumulative allocation is only ever this shape, so any measure that is missing,
// of the wrong class, stated in a different size, or conditional on something
// else refuses the whole record.
func (s Space) cloneSupported() bool {
	if s.Total != nil {
		return false
	}
	if !cloneConstant(s.Additional) {
		return false
	}
	dimension := s.Output.Dimension
	if !provedSize(dimension) {
		return false
	}
	return cloneElements(s.Output, dimension) && cloneElements(*s.CumulativeAllocation, dimension)
}

// scalarOrSumSupported admits the two records that carry no cumulative
// allocation and no conditional measure: a scalar function's two constant
// measures, and the slice sum's two constant measures beside a proved total.
// Both hold every measure established and unconditional, so a conditional
// measure never reaches this path and the map's record is refused here and
// validated by mapSupported instead.
func (s Space) scalarOrSumSupported() bool {
	if !hasEvidence(s.Additional.Evidence) || !hasEvidence(s.Output.Evidence) {
		return false
	}
	if !scalarStorage(s.Additional) || !scalarStorage(s.Output) {
		return false
	}
	if s.Total == nil {
		return true
	}
	return hasEvidence(s.Total.Evidence) && totalStorage(*s.Total)
}

// scalarStorage reports whether one measure is the constant storage this proof
// establishes: a tight Θ(1) with no input size, established, and unconditional.
func scalarStorage(measure Bound) bool {
	if measure.Kind != Theta || measure.Expression != "1" || measure.Growth != GrowthConstant {
		return false
	}
	if !noSize(measure.Dimension) || !noSize(measure.InnerDimension) {
		return false
	}
	return measure.Certainty == CertaintyEstablished && len(measure.Assumptions) == 0 &&
		measure.Supported()
}

// cloneConstant reports whether one measure is the slice clone's constant working
// storage: a tight Θ(1) with no input size, conditional on the two shared
// assumptions, and carrying evidence of its own.
func cloneConstant(measure Bound) bool {
	return conditionalStorageConstant(measure, cloneAssumptions())
}

// conditionalStorageConstant reports whether one measure is the constant working
// storage of a conditional proof: a tight Θ(1) with no input size and no
// secondary size, conditional on exactly the shared assumptions in their stated
// order, and carrying evidence of its own. Both conditional storage proofs
// state this measure, so the shape is checked once here and the assumptions are
// named by the caller.
func conditionalStorageConstant(measure Bound, assumptions []string) bool {
	if measure.Kind != Theta || measure.Expression != "1" || measure.Growth != GrowthConstant {
		return false
	}
	if !noSize(measure.Dimension) || !noSize(measure.InnerDimension) {
		return false
	}
	if measure.Certainty != CertaintyConditional || !slices.Equal(measure.Assumptions, assumptions) {
		return false
	}
	return hasEvidence(measure.Evidence) && measure.Supported()
}

// cloneElements reports whether one measure is the slice clone's linear
// element-storage bound over one size: a tight Θ(symbol) in the pure element
// class with no setup, in the very size the proof names, conditional on the two
// shared assumptions, and carrying evidence of its own. want is the dimension
// both linear measures must state, so a measure that names a different size, or
// one that is not a proved size, is refused.
func cloneElements(measure Bound, want Dimension) bool {
	if measure.Kind != Theta || measure.Growth != GrowthLinearElements {
		return false
	}
	if measure.Expression != want.Symbol || measure.Dimension != want {
		return false
	}
	if !noSize(measure.InnerDimension) {
		return false
	}
	if measure.Certainty != CertaintyConditional || !slices.Equal(measure.Assumptions, cloneAssumptions()) {
		return false
	}
	return hasEvidence(measure.Evidence) && measure.Supported()
}

// noSize reports whether a dimension names no input size.
func noSize(dimension Dimension) bool {
	return dimension.Name == "" && dimension.Symbol == "" && dimension.Definition == ""
}

// totalStorage checks the single-length bound, including the fixed cost at length zero.
func totalStorage(measure Bound) bool {
	if measure.Kind != Theta || measure.Growth != GrowthLinear {
		return false
	}
	if measure.Expression != linearExpression(measure.Dimension.Symbol) {
		return false
	}
	if !provedSize(measure.Dimension) || !noSize(measure.InnerDimension) {
		return false
	}
	return measure.Certainty == CertaintyEstablished && len(measure.Assumptions) == 0 &&
		measure.Supported()
}

// provedSize reports whether a dimension is the collision-safe size the traversal
// rules state: a parameter name, the symbol that parameter's length takes, and the
// definition tying the two together.
func provedSize(dimension Dimension) bool {
	if dimension.Name == "" || dimension.Symbol != dimensionSymbolFor(dimension.Name) {
		return false
	}
	return dimension.Definition == dimension.Symbol+" = len("+dimension.Name+")"
}

// spaceFacts checks each supported declaration shape independently of its time bound.
func (a *analyzer) spaceFacts(declaration *ast.FuncDecl) *Space {
	if space, ok := a.scalarSpace(declaration); ok {
		return space
	}
	if space, ok := a.sumFacts(declaration); ok {
		return space
	}
	if space, ok := a.mapSpace(declaration); ok {
		return space
	}
	space, _ := a.cloneSpace(declaration)
	return space
}

// scalarSpace checks local scalar operations and the final return separately.
// The zero-valued traversal fields mean there is no loop or ranged variable.
func (a *analyzer) scalarSpace(declaration *ast.FuncDecl) (*Space, bool) {
	if !a.spaceShape(declaration) {
		return nil, false
	}
	state := traversal{declaration: declaration}
	statements := declaration.Body.List
	closing, ok := statements[len(statements)-1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil, false
	}
	// The closing return is held to the same allowlist as every other statement of
	// the body, so the operand it hands back is storage work the rules recognize.
	if !a.straightLine(statements[:len(statements)-1], &state) {
		return nil, false
	}
	if !a.returnedOperandsComplete(closing, &state) || !constantPerExecution(a.classifyStatement(closing)) {
		return nil, false
	}
	return &Space{
		Additional: spaceMeasure([]string{spaceAdditionalFact}),
		Output:     spaceMeasure([]string{spaceOutputFact}),
		Scope:      SpaceScope,
		Evidence:   spaceEvidence(),
	}, true
}

// sumFacts checks a zeroed accumulator, one range adding each value,
// and a final return of the same accumulator. Only one scalar value
// and a fixed amount of loop state are needed at a time.
func (a *analyzer) sumFacts(declaration *ast.FuncDecl) (*Space, bool) {
	body := declaration.Body
	if body == nil || len(body.List) != 3 || !a.sumSignature(declaration) {
		return nil, false
	}
	loop, ok := body.List[1].(*ast.RangeStmt)
	if !ok || !sumHeader(loop) {
		return nil, false
	}
	state, ok := a.traversalOf(loop)
	if !ok || len(state.ranged) != 1 {
		return nil, false
	}
	accumulator, ok := a.zeroedAccumulator(body.List[0], declaration, loop)
	if !ok || !a.returnsAccumulator(body.List[2], accumulator) ||
		!a.sumBody(loop.Body, accumulator, state.ranged[0]) {
		return nil, false
	}
	dimension := state.dimension()
	return &Space{
		Additional: spaceMeasure([]string{spaceAdditionalFact}),
		Output:     spaceMeasure([]string{spaceOutputFact}),
		Total:      spaceTotal(dimension),
		Scope:      SpaceScope,
		Evidence:   append(spaceEvidence(), spaceTotalFact(dimension.Symbol)),
	}, true
}

// sumSignature requires an ordinary nongeneric function with no receiver, exactly one
// named parameter written as a plain []int, and one unnamed result written as plain
// int.
//
// The spelling is asked of the source and the type of the checker, both, so a named
// slice type, an alias of one, an array, an ellipsis, a second parameter, a grouped
// name, a receiver, a type parameter, and any other element type are each refused.
func (a *analyzer) sumSignature(declaration *ast.FuncDecl) bool {
	if declaration.Recv != nil || declaration.Type.TypeParams != nil {
		return false
	}
	params := declaration.Type.Params.List
	if len(params) != 1 || len(params[0].Names) != 1 || !a.plainIntSlice(params[0].Type) {
		return false
	}
	return a.resultIsPlainInt(declaration)
}

// sumHeader requires the one range of the shape: a fresh header, a blank key, and a
// nonblank value the body can read.
func sumHeader(loop *ast.RangeStmt) bool {
	if loop.Tok != token.DEFINE || loop.Key == nil || loop.Value == nil {
		return false
	}
	blank, ok := loop.Key.(*ast.Ident)
	if !ok || blank.Name != "_" {
		return false
	}
	value, ok := loop.Value.(*ast.Ident)
	return ok && value.Name != "_"
}

// sumBody requires the loop's one statement to add the ranged value into the
// declaration's own accumulator, matched by the checker's object and not by name.
func (a *analyzer) sumBody(body *ast.BlockStmt, accumulator, value *types.Var) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	assign, ok := body.List[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.ADD_ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	return a.objectOf(assign.Lhs[0]) == accumulator && a.objectOf(assign.Rhs[0]) == value
}

// spaceShape requires a complete declaration with a possible final return.
func (a *analyzer) spaceShape(declaration *ast.FuncDecl) bool {
	if declaration.Body == nil || len(declaration.Body.List) == 0 {
		return false
	}
	if a.declarationHasProblems(declaration) {
		return false
	}
	return a.spaceSignature(declaration)
}

// spaceSignature checks the resolved parameter types regardless of grouping or names.
func (a *analyzer) spaceSignature(declaration *ast.FuncDecl) bool {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return false
	}
	signature := function.Signature()
	if signature == nil || signature.Recv() != nil || signature.Variadic() {
		return false
	}
	if typeParams := signature.TypeParams(); typeParams != nil && typeParams.Len() > 0 {
		return false
	}
	params := signature.Params()
	for i := 0; i < params.Len(); i++ {
		if !isFixedWidthScalar(params.At(i).Type()) {
			return false
		}
	}
	results := signature.Results()
	if results.Len() != 1 {
		return false
	}
	result := results.At(0)
	return result.Name() == "" && isFixedWidthScalar(result.Type())
}

// spaceMeasure builds one supported constant storage measure.
//
// A measure carries no Dimension, because logical storage here grows with no input
// size, and no InnerDimension, because one size is the whole of it.
func spaceMeasure(evidence []string) Bound {
	return Bound{
		Kind:       Theta,
		Expression: "1",
		Growth:     GrowthConstant,
		Certainty:  CertaintyEstablished,
		Evidence:   evidence,
	}
}

// spaceEvidence names the two facts one declaration's storage proof rests on.
func spaceEvidence() []string {
	return []string{spaceAdditionalFact, spaceOutputFact}
}

func spaceTotal(dimension Dimension) *Bound {
	return &Bound{
		Kind:       Theta,
		Expression: linearExpression(dimension.Symbol),
		Growth:     GrowthLinear,
		Dimension:  dimension,
		Certainty:  CertaintyEstablished,
		Evidence:   []string{spaceTotalFact(dimension.Symbol)},
	}
}

func spaceTotalFact(symbol string) string {
	return "the " + symbol + " input elements count once alongside constant working and output space"
}

// The two facts the slice clone proof is conditional on. A sibling file could
// shadow any of the three built-ins, and the runtime could fail an allocation,
// neither of which single-file evidence can settle, so every measure the proof
// states carries both.
const (
	cloneBuiltinAssumption    = "make, len and copy resolve to the built-ins"
	cloneAllocationAssumption = "allocation succeeds"
)

// cloneAssumptions is the shared assumption list every clone measure carries.
func cloneAssumptions() []string {
	return []string{cloneBuiltinAssumption, cloneAllocationAssumption}
}

// cloneSpace checks the slice allocation and copying pattern.
//
// The proof is conditional, and its shape proof is a precondition of every
// measure it states. The parameter, the destination, and the three built-in
// calls are matched by the checker's own object identity and never by name, so a
// well-typed function that reads a different slice, or binds its result to the
// parameter itself, states nothing. A declaration the checker reported a problem
// in, or a built-in call spelled with an ellipsis, is refused before any measure
// is built.
func (a *analyzer) cloneSpace(declaration *ast.FuncDecl) (*Space, bool) {
	if declaration.Recv != nil || declaration.Type.TypeParams != nil {
		return nil, false
	}
	if a.declarationHasProblems(declaration) {
		return nil, false
	}
	params := declaration.Type.Params.List
	if len(params) != 1 || len(params[0].Names) != 1 || !a.plainIntSlice(params[0].Type) {
		return nil, false
	}
	// The parameter is the very object the signature declares, taken from the
	// definition of the parameter's own name, and never a blank. It is the one
	// object len and copy must both read.
	parameter, ok := a.evidence.defs[params[0].Names[0]].(*types.Var)
	if !ok || parameter == nil || parameter.Name() == "_" {
		return nil, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 || !a.plainIntSlice(results.List[0].Type) {
		return nil, false
	}
	body := declaration.Body
	if body == nil || len(body.List) != 3 {
		return nil, false
	}
	// The destination is the fresh definition of the identifier make's result is
	// bound to, and it is a different object from the parameter, so the proof can
	// never mistake the input for the result.
	alloc, ok := body.List[0].(*ast.AssignStmt)
	if !ok || alloc.Tok != token.DEFINE || len(alloc.Lhs) != 1 || len(alloc.Rhs) != 1 {
		return nil, false
	}
	lhs, ok := alloc.Lhs[0].(*ast.Ident)
	if !ok || lhs.Name == "_" {
		return nil, false
	}
	destination, ok := a.evidence.defs[lhs].(*types.Var)
	if !ok || destination == nil || destination == parameter {
		return nil, false
	}
	allocCall, ok := alloc.Rhs[0].(*ast.CallExpr)
	if !ok || !a.builtinCall(allocCall, "make") || allocCall.Ellipsis.IsValid() || len(allocCall.Args) != 2 {
		return nil, false
	}
	sliceType, ok := allocCall.Args[0].(*ast.ArrayType)
	if !ok || !a.plainIntSlice(sliceType) {
		return nil, false
	}
	length, ok := allocCall.Args[1].(*ast.CallExpr)
	if !ok || !a.builtinCall(length, "len") || length.Ellipsis.IsValid() || len(length.Args) != 1 {
		return nil, false
	}
	// len reads the very parameter object, not another slice of the same type.
	if a.objectOf(length.Args[0]) != parameter {
		return nil, false
	}
	copyStmt, ok := body.List[1].(*ast.ExprStmt)
	if !ok {
		return nil, false
	}
	copyCall, ok := copyStmt.X.(*ast.CallExpr)
	if !ok || !a.builtinCall(copyCall, "copy") || copyCall.Ellipsis.IsValid() || len(copyCall.Args) != 2 {
		return nil, false
	}
	// copy writes into the destination from the parameter, both by object identity.
	if a.objectOf(copyCall.Args[0]) != destination || a.objectOf(copyCall.Args[1]) != parameter {
		return nil, false
	}
	returnStmt, ok := body.List[2].(*ast.ReturnStmt)
	if !ok || len(returnStmt.Results) != 1 {
		return nil, false
	}
	if a.objectOf(returnStmt.Results[0]) != destination {
		return nil, false
	}
	dimension := cloneDimension(parameter.Name())
	allocation := cloneAllocationMeasure(dimension)
	return &Space{
		Additional:           cloneConstantMeasure(),
		Output:               cloneOutputMeasure(dimension),
		CumulativeAllocation: &allocation,
		Total:                nil,
		Scope:                SpaceScope,
		Evidence: []string{
			spaceAdditionalFact,
			"the " + dimension.Symbol + " logical result elements allocated by make",
			"make allocates the result backing store, copy writes into it without allocating",
		},
	}, true
}

func cloneDimension(parameterName string) Dimension {
	symbol := dimensionSymbolFor(parameterName)
	return Dimension{Name: parameterName, Symbol: symbol, Definition: symbol + " = len(" + parameterName + ")"}
}

func cloneConstantMeasure() Bound {
	return Bound{
		Kind:        Theta,
		Expression:  "1",
		Growth:      GrowthConstant,
		Certainty:   CertaintyConditional,
		Evidence:    []string{spaceAdditionalFact},
		Assumptions: cloneAssumptions(),
	}
}

func cloneOutputMeasure(dimension Dimension) Bound {
	return Bound{
		Kind:        Theta,
		Expression:  dimension.Symbol,
		Growth:      GrowthLinearElements,
		Dimension:   dimension,
		Certainty:   CertaintyConditional,
		Evidence:    []string{"the " + dimension.Symbol + " logical result elements allocated by make"},
		Assumptions: cloneAssumptions(),
	}
}

func cloneAllocationMeasure(dimension Dimension) Bound {
	return Bound{
		Kind:        Theta,
		Expression:  dimension.Symbol,
		Growth:      GrowthLinearElements,
		Dimension:   dimension,
		Certainty:   CertaintyConditional,
		Evidence:    []string{"the " + dimension.Symbol + " logical backing elements make allocates once per invocation"},
		Assumptions: cloneAssumptions(),
	}
}

func (a *analyzer) builtinCall(call *ast.CallExpr, name string) bool {
	ident, ok := call.Fun.(*ast.Ident)
	return ok && ident.Name == name && a.evidence.isBuiltin(ident)
}
