package analysis

import (
	"go/ast"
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

// Space is the logical storage one invocation of a declaration sets aside.
//
// It measures storage and not cost, and nothing here is read back out of a bound
// on time, because a declaration whose work is constant is not thereby proved to
// store one. Additional space is what the invocation sets aside for itself beyond
// its inputs and its result, and output space is the one value it returns,
// reported apart so the same value is not charged twice.
//
// A nil Space on a Result states nothing, which is the case for every target the
// rules do not prove storage for. Absent evidence is unknown and never zero.
type Space struct {
	// Additional is the logical storage the invocation sets aside beyond its
	// inputs and its result.
	Additional Bound
	// Output is the logical storage of the one value the declaration returns.
	Output Bound
	// Scope states what both measures are measured over, which is one invocation
	// of the declaration they belong to.
	Scope string
	// Evidence names the facts both measures rest on, one short clause per fact.
	Evidence []string
}

// Supported validates the complete proof before either consumer renders it.
func (s Space) Supported() bool {
	if s.Scope != SpaceScope || !hasEvidence(s.Evidence) ||
		!hasEvidence(s.Additional.Evidence) || !hasEvidence(s.Output.Evidence) {
		return false
	}
	return scalarStorage(s.Additional) && scalarStorage(s.Output)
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

// spaceFacts checks local scalar operations and the final return separately.
// The zero-valued traversal fields mean there is no loop or ranged variable.
func (a *analyzer) spaceFacts(declaration *ast.FuncDecl) *Space {
	if !a.spaceShape(declaration) {
		return nil
	}
	state := traversal{declaration: declaration}
	statements := declaration.Body.List
	closing, ok := statements[len(statements)-1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil
	}
	// The closing return is held to the same allowlist as every other statement of
	// the body, so the operand it hands back is storage work the rules recognize.
	if !a.straightLine(statements[:len(statements)-1], &state) {
		return nil
	}
	if !a.returnedOperandsComplete(closing, &state) || !constantPerExecution(a.classifyStatement(closing)) {
		return nil
	}
	return &Space{
		Additional: spaceMeasure([]string{spaceAdditionalFact}),
		Output:     spaceMeasure([]string{spaceOutputFact}),
		Scope:      SpaceScope,
		Evidence:   spaceEvidence(),
	}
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
