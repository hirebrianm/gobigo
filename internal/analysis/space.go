package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// SpaceScope is the scope both of one declaration's space measures are stated over.
const SpaceScope = "one invocation of this declaration"

// The two facts one storage proof rests on, each naming one measure. The
// modelling limits are stated once in the package documentation and the help,
// not per declaration, so these name the facts alone.
const (
	spaceAdditionalFact = "a fixed logical call frame plus fixed-width locals, excluding inputs and results"
	spaceOutputFact     = "one fixed-width scalar returned"
)

// Space records logical storage over one invocation. The scalar and slice
// sum rules both separate working storage from the returned value. Only
// the slice sum also reports total space. Missing measures are unknown.
type Space struct {
	// Additional is the logical storage the invocation sets aside beyond its
	// inputs and its result.
	Additional Bound
	// Output is the logical storage of the one value the declaration returns.
	Output Bound
	// Total counts existing input and peak working and output storage without
	// double counting. Slice storage is measured by length, excluding spare capacity.
	Total *Bound
	// Scope states what every measure is measured over, which is one invocation
	// of the declaration they belong to.
	Scope string
	// Evidence names the facts every measure rests on, one short clause per fact.
	Evidence []string
}

// Supported validates the complete proof before either consumer renders it.
func (s Space) Supported() bool {
	if s.Scope != SpaceScope || !hasEvidence(s.Evidence) ||
		!hasEvidence(s.Additional.Evidence) || !hasEvidence(s.Output.Evidence) {
		return false
	}
	if !scalarStorage(s.Additional) || !scalarStorage(s.Output) {
		return false
	}
	return s.Total == nil || (hasEvidence(s.Total.Evidence) && totalStorage(*s.Total))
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
	return a.sumFacts(declaration)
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
func (a *analyzer) sumFacts(declaration *ast.FuncDecl) *Space {
	body := declaration.Body
	if body == nil || len(body.List) != 3 || !a.sumSignature(declaration) {
		return nil
	}
	loop, ok := body.List[1].(*ast.RangeStmt)
	if !ok || !sumHeader(loop) {
		return nil
	}
	state, ok := a.traversalOf(loop)
	if !ok || len(state.ranged) != 1 {
		return nil
	}
	accumulator, ok := a.zeroedAccumulator(body.List[0], declaration, loop)
	if !ok || !a.returnsAccumulator(body.List[2], accumulator) ||
		!a.sumBody(loop.Body, accumulator, state.ranged[0]) {
		return nil
	}
	dimension := state.dimension()
	return &Space{
		Additional: spaceMeasure([]string{spaceAdditionalFact}),
		Output:     spaceMeasure([]string{spaceOutputFact}),
		Total:      spaceTotal(dimension),
		Scope:      SpaceScope,
		Evidence:   append(spaceEvidence(), spaceTotalFact(dimension.Symbol)),
	}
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
