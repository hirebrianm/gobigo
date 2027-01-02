package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// appendBuiltinAssumption states that the call the shape spells is the
// language's own append: a sibling file of the same package could declare a
// function of the same name, which this analysis cannot read.
const appendBuiltinAssumption = "append resolves to the built-in"

// appendCopyAssumption states the precondition of the bound: the append must
// run to completion and its result must be representable, and the explicit
// byte-copy model charges the allocation and copy work linear in the bytes
// copied. No check in one file establishes the first half for every input, and
// the second half is a model the bound names, not a promise about the Go
// runtime.
const appendCopyAssumption = "the append completes successfully and its result is representable, " +
	"and the byte-copy cost model charges the allocation and copy work linear in the bytes copied, " +
	"claiming no guarantee about Go allocation or run-time behavior"

// appendCloneAssumptions returns the preconditions of the bound as a fresh
// slice, so the declaration, its return and the call never share one. The nil
// shadow qualifies only the []byte(nil) form, which reads the predeclared nil,
// and the string shadow only the string input, whose spelling the source names
// as the parameter's own type.
//
// The guarded spelling reads the predeclared nil in its own guard, so nilForm is
// true there as well. The storage record states these same preconditions, one
// fresh copy per measure, and a consumer may therefore read the two records as
// resting on one set of conditions.
func appendCloneAssumptions(nilForm, stringForm bool) []string {
	assumptions := []string{appendBuiltinAssumption, byteConversionShadow}
	if stringForm {
		assumptions = append(assumptions, stringConversionShadow)
	}
	if nilForm {
		assumptions = append(assumptions, nilShadowAssumption)
	}
	return append(assumptions, appendCopyAssumption)
}

// appendCloneShape is what the family's two rules read off one declaration: the
// byte length of the input, which of the two fresh destinations the copy builds
// into, whether the input is spelled as a string, and whether a nil guard runs
// before the copy.
type appendCloneShape struct {
	dimension  Dimension
	nilForm    bool
	stringForm bool
	guarded    bool
}

// composeAppendClone classifies the snapshot-copy shape of one plain []byte or
// one plain predeclared string parameter: a non-generic free function whose body
// returns one append that spreads the parameter into a fresh destination spelled
// either as the conversion []byte(nil) of the predeclared nil or as the empty
// literal []byte{}.
//
//	func Snapshot(data []byte) []byte { return append([]byte(nil), data...) }
//	func Seed(data []byte) []byte     { return append([]byte{}, data...) }
//	func Copy(s string) []byte        { return append([]byte(nil), s...) }
//
// Both destination forms start at zero length and zero capacity, so the call
// copies the parameter's bytes into the storage the append builds. Go's append
// special case spreads the bytes of a string operand with no rune
// decoding, so the string form copies arbitrary bytes, including any invalid
// UTF-8. The bound is the conditional Θ(1 + n) of the byte-copy model: the
// fixed setup an empty input still pays, then one Θ(1) unit for every input
// byte. The declaration, the sole return and the append call each get their own
// classification, so no evidence slice, assumption slice or reason is shared
// between them.
//
// The rule refuses a preexisting destination, a parameter type the source does
// not spell as the plain []byte or the predeclared string, a conversion of the
// parameter, extra work, a shadowed built-in and any declaration the checker
// reported a problem in. It claims no exact capacity, no allocation count, no
// space, no promise about whether either form's result is nil and nothing
// about any modeled import. The guarded spelling takes the same bound, and one
// invocation of it takes that bound in total as well, because the guard leaves
// exactly one of the two paths and the nil path is the one whose symbol is zero.
func (a *analyzer) composeAppendClone(declaration *ast.FuncDecl) (classification, bool) {
	shape, closing, call, ok := a.appendCloneFamily(declaration)
	if !ok {
		return classification{}, false
	}
	nilForm, stringForm := shape.nilForm || shape.guarded, shape.stringForm
	dimension, symbol := shape.dimension, shape.dimension.Symbol
	input := "byte slice parameter"
	if stringForm {
		input = "string parameter"
	}
	// The guard decides which of the two paths one execution takes: a nil argument
	// leaves in constant time and every other argument reaches the copy, so the
	// guarded spelling names the branch each of its targets sits on. A string
	// parameter can never equal the predeclared nil, so that spelling is ill typed
	// and the guarded branch always copies a byte slice.
	var facts func() []string
	var declarationReason, closingReason, callReason string
	if shape.guarded {
		facts = func() []string { return appendCloneGuardedEvidence(dimension) }
		declarationReason = "the declaration copies its whole byte slice parameter into one fresh slice behind a nil " +
			"guard, and one invocation takes Θ(1 + " + symbol + ") under the byte-copy model: a nil argument leaves " +
			"in constant time and every other argument pays the setup and the copy of " + symbol + " bytes"
		closingReason = "the return hands back the fresh slice the append built on the executions whose argument is " +
			"not nil, Θ(1 + " + symbol + ") under the byte-copy model"
		callReason = "building the result copies all " + symbol + " input bytes into the fresh destination on the " +
			"executions whose guard falls through, Θ(1 + " + symbol + ") under the byte-copy model"
	} else {
		facts = func() []string { return appendCloneEvidence(dimension, stringForm) }
		declarationReason = "the declaration copies its whole " + input + " into one fresh slice and returns it, " +
			"so each invocation takes Θ(1 + " + symbol + ") under the byte-copy model"
		closingReason = "the return hands back the fresh slice the append built, Θ(1 + " + symbol +
			") under the byte-copy model"
		callReason = "building the result copies all " + symbol + " input bytes into the fresh destination, " +
			"Θ(1 + " + symbol + ") under the byte-copy model"
	}
	// Each target gets its own evidence and assumption slices, so no consumer
	// mutation of one reaches another.
	classify := func(reason string) classification {
		return conditionalLinear(facts(), appendCloneAssumptions(nilForm, stringForm), dimension, reason)
	}
	class := classify(declarationReason)
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify(closingReason)
	a.expressions[call] = classify(callReason)
	return class, true
}

// appendCloneGuardedEvidence names what the guarded bound rests on: the guarded
// source, the constant-time exit a nil argument takes, the copy the fall-through
// runs, the setup an empty non-nil argument still pays and the one charge the model
// makes for that copy. It says nothing about any loop inside the built-in, and it
// is built fresh per call, so the declaration, its return and the call never share
// one.
func appendCloneGuardedEvidence(dimension Dimension) []string {
	symbol := dimension.Symbol
	return []string{
		"the source is one append that spreads the byte slice parameter itself into a fresh destination spelled " +
			"[]byte(nil) or []byte{} behind a guard that compares the parameter with the predeclared nil",
		"the guard exits with the predeclared nil, so an invocation whose argument is nil leaves in constant time, " +
			"evaluates neither the append nor the destination and takes " + symbol + " to be zero",
		"on the executions whose guard falls through the destination starts at zero length and zero capacity, so " +
			"exactly those " + symbol + " bytes are the ones copied into the storage the append builds",
		"the caller declares no loop, so an execution that reaches the copy pays it once, together with the fixed " +
			"setup an empty non-nil argument still pays",
		"the byte-copy model charges that copy linear in the bytes copied only when the append completes " +
			"successfully",
	}
}

// appendCloneFamily matches the whole of one declaration of the family and reports
// its shape together with the closing return and the append call, which is what the
// time rule records its own bounds on.
//
// The body is either the single return of the direct form, or the two statements the
// guarded spelling holds: one nil guard that returns the predeclared nil, and that
// same return. Everything after the guard is the direct form, checked by the very
// same conditions, so the two spellings cannot drift apart.
func (a *analyzer) appendCloneFamily(declaration *ast.FuncDecl) (
	shape appendCloneShape, closing *ast.ReturnStmt, call *ast.CallExpr, ok bool,
) {
	body := declaration.Body
	if body == nil || len(body.List) == 0 || len(body.List) > 2 {
		return shape, nil, nil, false
	}
	shape.guarded = len(body.List) == 2
	var guard *ast.IfStmt
	if shape.guarded {
		branch, ok := body.List[0].(*ast.IfStmt)
		if !ok || !appendCloneGuardShape(branch) {
			return shape, nil, nil, false
		}
		guard = branch
	}
	closing, ok = body.List[len(body.List)-1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return shape, nil, nil, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return shape, nil, nil, false
	}
	call, ok = closing.Results[0].(*ast.CallExpr)
	if !ok || !a.builtinCall(call, "append") {
		return shape, nil, nil, false
	}
	if declaration.Recv != nil || declaration.Name.Name == "_" {
		return shape, nil, nil, false
	}
	signature := function.Signature()
	results := declaration.Type.Results
	params := declaration.Type.Params
	if signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Recv() != nil ||
		signature.Params().Len() != 1 || signature.Results().Len() != 1 ||
		results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPlainByteSlice(results.List[0].Type) {
		return shape, nil, nil, false
	}
	if params == nil || len(params.List) != 1 {
		return shape, nil, nil, false
	}
	field := params.List[0]
	if len(field.Names) != 1 || field.Names[0].Name == "_" {
		return shape, nil, nil, false
	}
	plain := a.isPlainByteSlice(field.Type)
	// Go also permits append(dst, s...) for a byte slice dst and a string s.
	shape.stringForm = !plain && a.isPredeclared(field.Type, types.Typ[types.String])
	if !plain && !shape.stringForm {
		return shape, nil, nil, false
	}
	// The second argument is the parameter itself by the checker's own object,
	// spread into the destination, and never a name another object answers to.
	parameter := signature.Params().At(0)
	if !call.Ellipsis.IsValid() || len(call.Args) != 2 || a.objectOf(call.Args[1]) != parameter {
		return shape, nil, nil, false
	}
	// The guard has to test that very parameter and exit with the predeclared nil,
	// which is the only way it can leave the copy without running.
	if shape.guarded && !a.appendCloneGuardExits(guard, parameter) {
		return shape, nil, nil, false
	}
	// The first argument is one of the two fresh destinations, so no preexisting
	// storage can pass for them.
	shape.nilForm, ok = a.appendCloneDestination(call.Args[0])
	if !ok {
		return shape, nil, nil, false
	}
	shape.dimension = bytesToStringDimension(parameter)
	return shape, closing, call, true
}

// appendCloneGuardShape requires the statement ahead of the copy to be one guard: an
// if with no init and no else whose body is a single statement.
func appendCloneGuardShape(branch *ast.IfStmt) bool {
	return branch.Init == nil && branch.Else == nil &&
		branch.Body != nil && len(branch.Body.List) == 1
}

// appendCloneGuardExits requires the guard to test the parameter itself against the
// predeclared nil, on either side of the comparison, and to return that nil. A
// shadowed nil, another operand, the comparison reversed into an inequality, an
// assignment instead of a return and any other condition leave the copy's
// precondition unproved, so they state nothing here.
func (a *analyzer) appendCloneGuardExits(branch *ast.IfStmt, parameter *types.Var) bool {
	binary, ok := ast.Unparen(branch.Cond).(*ast.BinaryExpr)
	if !ok || binary.Op != token.EQL {
		return false
	}
	tested, ok := a.nilTestOperand(binary)
	if !ok || a.objectOf(ast.Unparen(tested)) != parameter {
		return false
	}
	exit, ok := branch.Body.List[0].(*ast.ReturnStmt)
	return ok && len(exit.Results) == 1 && a.isNilLiteral(exit.Results[0])
}

// appendCloneDestination reports whether the first argument is one of the two
// fresh destinations the rule admits, and reports which: the conversion of the
// sole predeclared nil to a plain []byte, or the empty plain []byte literal. A
// conversion whose argument is anything else, a literal that already holds
// elements, a named or aliased destination and any other expression are all
// refused.
func (a *analyzer) appendCloneDestination(argument ast.Expr) (nilForm, ok bool) {
	switch destination := argument.(type) {
	case *ast.CallExpr:
		// A conversion, not a call: its function is the literal []byte syntax.
		target, isArray := destination.Fun.(*ast.ArrayType)
		if !isArray || destination.Ellipsis.IsValid() || len(destination.Args) != 1 {
			return false, false
		}
		if !a.isPlainByteSlice(target) || !a.isNilLiteral(destination.Args[0]) {
			return false, false
		}
		return true, true
	case *ast.CompositeLit:
		if len(destination.Elts) != 0 || !a.isPlainByteSlice(destination.Type) {
			return false, false
		}
		return false, true
	default:
		return false, false
	}
}

// appendCloneEvidence names what the bound rests on: the source-fixed shape,
// the zero start both destination forms share, the linear allocation and copy
// charge the byte-copy model makes when the parameter holds bytes, and the
// constant setup an empty parameter still pays. The string input adds the Go
// property that append spreads its bytes without decoding runes, and drops the
// nil word a string parameter cannot take. It builds a fresh slice per call,
// so the declaration, its return and the call never share one.
func appendCloneEvidence(dimension Dimension, stringForm bool) []string {
	parameter, empty := "the byte slice parameter itself", "an empty or nil parameter"
	if stringForm {
		parameter, empty = "the string parameter itself", "an empty parameter"
	}
	evidence := []string{
		"the source is one append that spreads " + parameter + " into a fresh destination " +
			"spelled []byte(nil) or []byte{}",
	}
	if stringForm {
		evidence = append(evidence, "append spreads a string operand one byte at a time and no rune decoding runs, "+
			"so the arbitrary bytes of the parameter, including any invalid UTF-8, are copied into the destination")
	}
	return append(evidence,
		"both destination forms start at zero length and zero capacity, so a parameter of "+dimension.Symbol+" bytes "+
			"has exactly those "+dimension.Symbol+" bytes copied into the storage the append builds and nothing else",
		"the byte-copy model charges work linear in the bytes copied only when the append completes successfully, "+
			"so one invocation costs Θ(1 + "+dimension.Symbol+") where "+dimension.Definition,
		empty+" still pays the constant setup of the call and of the fresh destination")
}

// appendCloneSpace proves the conditional logical storage of one declaration of
// the family, both spellings of it:
//
//	func Snapshot(data []byte) []byte { return append([]byte(nil), data...) }
//	func Clone(b []byte) []byte {
//	    if b == nil {
//	        return nil
//	    }
//	    return append([]byte{}, b...)
//	}
//
// Both destination forms start at zero length and zero capacity, so the copy
// writes exactly the parameter's logical bytes and nothing else, and the
// invocation sets aside one logical call frame beyond them. The guard changes no
// measure: it returns the predeclared nil before any copy runs, so a nil argument
// writes none and the same three measures still hold.
//
// Every measure is conditional on the preconditions the time rule states for the
// same shape, and each carries a fresh copy of them, so the two records rest on
// one set of conditions and a consumer states that set once. Time is proved apart
// from storage: the guarded spelling states the same time bound, and this record
// still states what one invocation sets aside.
//
// No measure names spare capacity, a physical heap byte, a number of allocations
// or how long the result lives.
func (a *analyzer) appendCloneSpace(declaration *ast.FuncDecl) (*Space, bool) {
	shape, _, _, ok := a.appendCloneFamily(declaration)
	if !ok {
		return nil, false
	}
	return appendCloneRecord(shape), true
}

// appendCloneElementFact names the one logical count both linear measures state,
// in the symbol the declaration's own byte length takes: the bytes the copy
// writes into the fresh destination the caller receives. It names no allocation
// and promises no physical storage, and the guarded spelling states the one input
// the copy never sees. A string parameter is never nil, so only a byte slice can
// take that clause.
func appendCloneElementFact(dimension Dimension, guarded bool) string {
	fact := "the copy writes exactly " + dimension.Symbol +
		" logical bytes into the fresh destination the caller receives"
	if guarded {
		return fact + ", and a nil argument writes none because the guard exits before the copy"
	}
	return fact
}

// appendCloneRecord builds the record of one matched shape: the constant working
// measure beside the two linear byte measures over the declaration's own size.
// Every measure carries its own evidence and its own fresh copy of the shared
// preconditions, so no two measures can drift apart and no consumer mutation of
// one reaches another.
func appendCloneRecord(shape appendCloneShape) *Space {
	dimension := shape.dimension
	fact := appendCloneElementFact(dimension, shape.guarded)
	output, allocation := appendCloneBytes(dimension, fact, shape), appendCloneBytes(dimension, fact, shape)
	return &Space{
		Additional:           appendCloneFrame(shape),
		Output:               output,
		CumulativeAllocation: &allocation,
		Total:                nil,
		Scope:                SpaceScope,
		Evidence:             appendCloneEvidenceFacts(dimension, shape),
	}
}

// appendCloneEvidenceFacts names what every measure of the record rests on, and
// what no measure is: the two linear figures count the same logical bytes seen
// from either side, an input holding no byte copies none, and no figure claims
// spare capacity, a physical byte, a number of allocations or a lifetime. The
// shape adds the one fact only it has: the string input copies bytes with no rune
// decoding, and the guard exits before the copy runs.
func appendCloneEvidenceFacts(dimension Dimension, shape appendCloneShape) []string {
	empty := "a nil or empty parameter"
	if shape.stringForm {
		empty = "an empty parameter"
	}
	facts := []string{spaceAdditionalFact, appendCloneElementFact(dimension, shape.guarded),
		"the two linear measures name those same bytes from either side, so they are never added together",
		empty + " copies no byte, so both linear measures are zero and only the constant frame remains"}
	if shape.stringForm {
		facts = append(facts, "append spreads a string operand one byte at a time with no rune decoding, so the "+
			"counted bytes are the parameter's byte length and not its rune count")
	}
	if shape.guarded {
		facts = append(facts, "the guard returns the predeclared nil before the copy runs, so a nil argument "+
			"copies no byte and no measure of this record changes")
	}
	return append(facts, "the record counts logical bytes only, claiming no spare capacity, no physical heap "+
		"byte, no number of allocations and no statement about when the runtime reclaims the result")
}

// appendCloneFrame builds the working measure: the fixed frame and the fixed-width
// locals of the call, with neither the input's bytes nor the result's counted here.
func appendCloneFrame(shape appendCloneShape) Bound {
	return appendCloneConditionalBound("1", GrowthConstant, Dimension{},
		[]string{spaceAdditionalFact}, shape)
}

// appendCloneBytes builds one of the two linear measures: Θ(symbol) logical bytes
// over the declaration's own size. Both state the one element count the record
// names, seen from either side.
func appendCloneBytes(dimension Dimension, fact string, shape appendCloneShape) Bound {
	return appendCloneConditionalBound(dimension.Symbol, GrowthLinearElements, dimension,
		[]string{fact}, shape)
}

// appendCloneConditionalBound builds one conditional measure of the record. The
// family's precondition list is freshly allocated per call, so every measure gets
// its own.
func appendCloneConditionalBound(expression string, growth Growth, dimension Dimension,
	evidence []string, shape appendCloneShape) Bound {
	return Bound{
		Kind:        Theta,
		Expression:  expression,
		Growth:      growth,
		Dimension:   dimension,
		Certainty:   CertaintyConditional,
		Evidence:    evidence,
		Assumptions: appendCloneAssumptions(shape.nilForm || shape.guarded, shape.stringForm),
	}
}

// appendCloneSupported validates the append-clone storage record as one complete
// proof: the constant working measure and the pair of linear byte measures over
// one proved byte-length size, every one of them conditional on one shared list
// this family states, with no total and no stack. The two measure shapes are the
// ones every conditional storage proof states, so only the size, the assumptions
// and the byte-length dimension are this family's own. A record that forges any
// half of that agreement is refused, so a partial or mixed record never renders.
func (s Space) appendCloneSupported() bool {
	if s.Total != nil || s.Stack != nil {
		return false
	}
	assumptions := s.Output.Assumptions
	if !appendCloneAssumptionsListed(assumptions) ||
		!slices.Equal(s.Additional.Assumptions, assumptions) ||
		!slices.Equal(s.CumulativeAllocation.Assumptions, assumptions) {
		return false
	}
	dimension := s.Output.Dimension
	if !appendCloneSize(dimension) {
		return false
	}
	return conditionalStorageConstant(s.Additional, assumptions) &&
		conditionalElements(s.Output, dimension, assumptions) &&
		conditionalElements(*s.CumulativeAllocation, dimension, assumptions)
}

// appendCloneSize reports whether one dimension is the byte length this family
// states: a real parameter name, the first symbol the closed byte-length set
// offers for that name, and the definition tying the two together in bytes.
func appendCloneSize(dimension Dimension) bool {
	if !validByteLengthDimension(dimension) {
		return false
	}
	first, _ := StringByteSymbols(dimension.Name)
	return dimension.Symbol == first
}

// appendCloneAssumptionsListed reports whether one list is exactly the
// preconditions the family states for one of its shapes, in their stated order.
// The comparison reads both sides in the wording of a checked set, because a
// package selection restates a shadow precondition into its own words and the
// record is the same record either way.
func appendCloneAssumptionsListed(assumptions []string) bool {
	scoped := scopeAssumptions(assumptions)
	return slices.ContainsFunc([][]string{
		appendCloneAssumptions(false, false),
		appendCloneAssumptions(false, true),
		appendCloneAssumptions(true, false),
		appendCloneAssumptions(true, true),
	}, func(list []string) bool { return slices.Equal(scoped, scopeAssumptions(list)) })
}
