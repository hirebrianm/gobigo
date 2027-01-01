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

// Space records logical storage over one invocation. Each proof separates
// working storage from output. Only the slice sum and the guarded count include
// total storage.
// The slice clone, temporary buffer and reused buffer proofs count cumulative allocation.
// Only a direct recursion states a stack measure.
// Missing measures are unknown.
type Space struct {
	// Additional is the logical storage the invocation sets aside beyond its
	// inputs and its result.
	Additional Bound
	// Output is the logical storage of the one value the declaration returns.
	Output Bound
	// Stack is the peak logical stack space of the invocation, counted once inside
	// Additional rather than beside it. It is a model of logical call frames and
	// makes no claim about physical stack bytes, allocation, or what a compiler or
	// the runtime does with them. Nil means no proof states a stack measure.
	Stack *Bound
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
		// The lifetime and reused buffer proofs state their size in the working
		// measure; the clone and append clone proofs state theirs in the output.
		if s.Additional.Growth == GrowthConditionalBuffer || s.Additional.Growth == GrowthLinear {
			return &s.Additional
		}
		return &s.Output
	}
	if s.Total == nil && s.Additional.Certainty == CertaintyConditional {
		return &s.Additional
	}
	return nil
}

// Supported checks all measures together so a partial or mixed record cannot render.
//
// Only the recursion proofs can support a stack measure, and each states it in one
// growth class over one size, so a record carrying one is validated as that pair.
func (s Space) Supported() bool {
	if s.Scope != SpaceScope || !hasEvidence(s.Evidence) {
		return false
	}
	if s.Stack != nil || s.Additional.Growth == GrowthLogarithmic {
		return s.recursionSupported()
	}
	if s.CumulativeAllocation != nil {
		return s.lifetimeSupported() || s.scratchBufferSupported() || s.cloneSupported() ||
			s.appendCloneSupported()
	}
	return s.scalarOrSumSupported() || s.mapSupported()
}

// recursionSupported requires the same growth class and size for both measures.
func (s Space) recursionSupported() bool {
	if s.Stack == nil || s.Total != nil || s.CumulativeAllocation != nil {
		return false
	}
	dimension := s.Additional.Dimension
	growth := stackGrowthForSize(dimension)
	if growth == GrowthNone || !recursionMeasure(s.Additional, dimension, growth) ||
		!recursionMeasure(*s.Stack, dimension, growth) {
		return false
	}
	// The output measure is checked as the whole clause the scalar proof uses, and
	// its own evidence is required here too, so an output bound carrying no rule
	// cannot ride along on a record whose stack measure would otherwise render.
	return scalarStorage(s.Output) && hasEvidence(s.Output.Evidence)
}

// stackGrowthForSize pairs each canonical size with its supported stack bound.
func stackGrowthForSize(dimension Dimension) Growth {
	switch {
	case provedHalvingSize(dimension), dimension.SignedHalvingSize():
		return GrowthLogarithmic
	case provedIntegerSize(dimension):
		return GrowthLinear
	default:
		return GrowthNone
	}
}

// recursionMeasure validates the time, additional space or stack bound for this size.
func recursionMeasure(measure Bound, want Dimension, growth Growth) bool {
	if measure.Kind != Theta || measure.Growth != growth {
		return false
	}
	if measure.Expression != recursionExpression(want.Symbol, growth) || measure.Dimension != want {
		return false
	}
	if !noSize(measure.InnerDimension) {
		return false
	}
	if measure.Certainty != CertaintyEstablished || len(measure.Assumptions) != 0 {
		return false
	}
	return hasEvidence(measure.Evidence) && measure.Supported()
}

// StackTimeMatches checks the time bound against the size of a validated stack proof.
func StackTimeMatches(bound Bound, want Dimension) bool {
	growth := stackGrowthForSize(want)
	return growth != GrowthNone && recursionMeasure(bound, want, growth)
}

// cloneSupported checks the clone's constant working storage and its two growing
// measures over the same input length.
//
// The plain member counts logical elements alone, so both growing measures are the
// element class Θ(symbol). The extra-slot member proves the destination holds n+1
// slots and charges the fixed setup beside them, so both are the inclusive class
// Θ(1 + symbol) and the record states one further condition. Each premise list admits
// only its own class, so a record that pairs the slot's conditions with the element
// class, or the plain conditions with the inclusive one, fails both and states nothing.
func (s Space) cloneSupported() bool {
	if s.Total != nil {
		return false
	}
	return s.cloneRecordSupported(sliceAssumptions(), conditionalElements) ||
		s.cloneRecordSupported(slotAssumptions(), provedScratchWorking)
}

// cloneRecordSupported validates one complete record against one premise list and the
// one growth class that list admits: the constant working measure, the proved size and
// the pair of growing measures over that same size, every one of them conditional on
// exactly those conditions.
func (s Space) cloneRecordSupported(premises []string, class func(Bound, Dimension, []string) bool) bool {
	if !conditionalStorageConstant(s.Additional, premises) {
		return false
	}
	dimension := s.Output.Dimension
	if !provedSize(dimension) || s.CumulativeAllocation == nil {
		return false
	}
	return class(s.Output, dimension, premises) && class(*s.CumulativeAllocation, dimension, premises)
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

// conditionalStorageConstant reports whether one measure is the constant working
// storage of a conditional proof: a tight Θ(1) with no input size and no
// secondary size, conditional on exactly the shared assumptions in their stated
// order, and carrying evidence of its own. Every conditional storage proof
// states this measure, so the shape is checked once here and the assumptions are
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

// conditionalElements reports whether one measure is a conditional storage
// proof's linear element bound over one size: a tight Θ(symbol) in the pure
// element class with no setup, in the very size the proof names and no second
// size, conditional on exactly the shared assumptions in their stated order, and
// carrying evidence of its own. Every conditional storage proof states such a
// measure, so the shape is checked once here and the size and the assumptions are
// named by the caller.
func conditionalElements(measure Bound, want Dimension, assumptions []string) bool {
	if measure.Kind != Theta || measure.Growth != GrowthLinearElements {
		return false
	}
	if measure.Expression != want.Symbol || measure.Dimension != want {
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
	if space, ok := a.recursionSpace(declaration); ok {
		return space
	}
	if space, ok := a.scalarSpace(declaration); ok {
		return space
	}
	if space, ok := a.sumFacts(declaration); ok {
		return space
	}
	if space, ok := a.guardedAccumulatorSpace(declaration); ok {
		return space
	}
	if space, ok := a.mapSpace(declaration); ok {
		return space
	}
	if space, ok := a.lifetimeSpace(declaration); ok {
		return space
	}
	if space, ok := a.scratchBufferSpace(declaration); ok {
		return space
	}
	if space, ok := a.fieldGetterSpace(declaration); ok {
		return space
	}
	if space, ok := a.valueTransferSpace(declaration); ok {
		return space
	}
	if space, ok := a.appendCloneSpace(declaration); ok {
		return space
	}
	return nil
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

// The facts the getter record states: one frame fact, and one returned-form fact per
// shape, because a copied scalar and a copied string descriptor state different things.
const (
	fieldGetterFrameFact = "one logical call frame holding the pointer receiver and the bounded " +
		"temporaries of the field read, excluding the inputs and the result"
	fieldGetterValueFact = "the one fixed-width scalar the field holds, copied into the result"
	fieldGetterTextFact  = "the one string descriptor copied into the result, while the " +
		"field's existing string bytes stay shared and are not copied"
)

// fieldGetterSpace proves the storage of the simplest pointer-receiver field getter:
//
//	type Options struct{ label string; count int }
//	func (o *Options) Label() string { return o.label }
//	func (o *Options) Count() int { return o.count }
//
// The whole body is one read of one direct field of the receiver itself and its
// return, so the invocation sets aside one logical call frame — the pointer receiver
// and the bounded temporaries of that read — beyond its inputs and its result, and
// the result copies the one value the field holds. The read follows the receiver, so
// the measure covers an execution that completes it, and nothing here proves the
// receiver is nonnil.
//
// A string field states the descriptor alone: the bytes it names stay shared input
// and are not copied. A slice field states the one descriptor the getter copies:
// the backing array stays shared input storage and is not copied, and the record
// claims nothing about what keeps it live.
func (a *analyzer) fieldGetterSpace(declaration *ast.FuncDecl) (*Space, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 || declaration.Recv == nil ||
		declaration.Name.Name == "_" {
		return nil, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return nil, false
	}
	signature := function.Signature()
	if signature.Recv() == nil || signature.TypeParams().Len() != 0 || signature.Params().Len() != 0 ||
		signature.Results().Len() != 1 || signature.Results().At(0).Name() != "" {
		return nil, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil, false
	}
	receiver, structure, ok := a.fieldGetterReceiver(declaration, function)
	if !ok {
		return nil, false
	}
	field, ok := a.directReceiverField(closing.Results[0], receiver, structure)
	if !ok {
		return nil, false
	}
	value, ok := fieldGetterValue(field.Type(), signature.Results().At(0).Type())
	if !ok {
		// A slice field states the one descriptor the getter copies and nothing
		// else. The shared premise holds this method's slot for exactly the
		// declaration it admits, so no record is ever stated for a name the source
		// declares twice over.
		var sliceOK bool
		value, sliceOK = a.sliceFieldGetterValue(field.Type(), signature.Results().At(0).Type())
		if !sliceOK {
			return nil, false
		}
	}
	return &Space{
		Additional: spaceMeasure([]string{fieldGetterFrameFact}),
		Output:     spaceMeasure([]string{value}),
		Scope:      SpaceScope,
		Evidence:   []string{fieldGetterFrameFact, value},
	}, true
}

// fieldGetterReceiver admits the receiver this rule reads: one named nonblank pointer
// receiver of a local, non-generic named struct whose spec the checker accepted. The
// signature's receiver is the very object the body reads, and the broken-spec indexes
// are shared across a package selection, so a faulty receiver declaration in a sibling
// file vetoes the proof too while a faulty unrelated one does not.
func (a *analyzer) fieldGetterReceiver(declaration *ast.FuncDecl, function *types.Func) (*types.Var, *types.Struct, bool) {
	if len(declaration.Recv.List) != 1 || len(declaration.Recv.List[0].Names) != 1 ||
		declaration.Recv.List[0].Names[0].Name == "_" {
		return nil, nil, false
	}
	if !a.fixedCostReceiver(declaration, function) {
		return nil, nil, false
	}
	if !a.receiverTypeIsSound(declaration.Recv.List[0].Type, function.Signature().Recv()) {
		return nil, nil, false
	}
	pointer, ok := types.Unalias(a.evidence.typeOf(declaration.Recv.List[0].Type)).(*types.Pointer)
	if !ok || pointer == nil {
		return nil, nil, false
	}
	named := receiverNamedType(pointer)
	if named == nil {
		return nil, nil, false
	}
	structure, ok := named.Underlying().(*types.Struct)
	if !ok {
		return nil, nil, false
	}
	return function.Signature().Recv(), structure, true
}

// receiverTypeIsSound reports whether the receiver a getter reads states a type the
// checker accepted. Unaliasing the receiver erases the name the source wrote, so the
// name the receiver's own syntax spells and the named type its resolved type
// unaliases to are both read, together with the struct that type underlies: a faulty
// alias over a sound struct vetoes the proof, and so does a faulty struct read
// through either spelling. A receiver whose underlying type is not a struct owes the
// struct test nothing.
func (a *analyzer) receiverTypeIsSound(expr ast.Expr, receiver *types.Var) bool {
	if a.receiverTypeIsBroken(expr) {
		return false
	}
	named := receiverNamedType(receiver.Type())
	if named == nil || a.evidence.brokenTypeNames[named.Obj()] {
		return false
	}
	structure, ok := named.Underlying().(*types.Struct)
	return !ok || !a.evidence.brokenStructs[structure]
}

// receiverTypeIsBroken reports whether the receiver's own syntax reads a type name the
// broken-name index reaches. One star is the pointer this rule admits and is
// transparent, so `*Alias` and `Alias` read the same name; nothing deeper is walked,
// because the receiver is a name and a pointer to it here.
func (a *analyzer) receiverTypeIsBroken(expr ast.Expr) bool {
	expr = ast.Unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = ast.Unparen(star.X)
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	typeName, ok := a.evidence.uses[ident].(*types.TypeName)
	return ok && a.evidence.brokenTypeNames[typeName]
}

// directReceiverField matches the returned expression against one direct, named,
// non-embedded field of the receiver itself. The selector's base denotes the receiver
// variable by the checker's own object, the selection is a field value at one index,
// and that index names the very field the struct declares there. A promoted field has
// a longer index path, and an embedded field is not one the declaration names.
func (a *analyzer) directReceiverField(returned ast.Expr, receiver *types.Var,
	structure *types.Struct) (*types.Var, bool) {
	selector, ok := ast.Unparen(returned).(*ast.SelectorExpr)
	if !ok || a.objectOf(selector.X) != receiver {
		return nil, false
	}
	recorded := a.evidence.selections[selector]
	if recorded == nil || recorded.Kind() != types.FieldVal || len(recorded.Index()) != 1 {
		return nil, false
	}
	index := recorded.Index()[0]
	field, ok := recorded.Obj().(*types.Var)
	if !ok || field == nil || !field.IsField() || field.Embedded() ||
		index < 0 || index >= structure.NumFields() || structure.Field(index) != field {
		return nil, false
	}
	return field, true
}

// fieldGetterValue returns the fact the getter's returned value earns. The field and
// the result must each be a predeclared type itself — a fixed-width numeric or boolean
// type, or the predeclared string — because types.Identical erases a user alias and
// would let one through when only one side is checked.
func fieldGetterValue(field, result types.Type) (string, bool) {
	if !types.Identical(field, result) {
		return "", false
	}
	switch {
	case isPredeclaredFixedWidthScalar(field) && isPredeclaredFixedWidthScalar(result):
		return fieldGetterValueFact, true
	case field == types.Typ[types.String] && result == types.Typ[types.String]:
		return fieldGetterTextFact, true
	default:
		return "", false
	}
}

// sliceFieldGetterFact states the one slice descriptor a slice field getter copies:
// the backing array the descriptor names stays shared input storage and is not
// copied, so the result earns the descriptor alone. The record claims nothing
// about what keeps the shared storage live, and no element is traversed.
const sliceFieldGetterFact = "the one slice descriptor copied into the result, while the " +
	"field's existing backing array stays shared and is not copied"

// sliceFieldGetterValue returns the fact a slice field getter's returned value
// earns. The field and the result must be one type by the checker's own
// comparison, which erases a sound alias on either side, and both sides owe the
// walk the broken-name index runs over a component's structure: a recovered
// value survives a rejected declaration, so a field or a result spelling reading
// a name the checker rejected states no record.
func (a *analyzer) sliceFieldGetterValue(field, result types.Type) (string, bool) {
	if !types.Identical(field, result) {
		return "", false
	}
	if _, ok := underlyingOf(field).(*types.Slice); !ok {
		return "", false
	}
	if !a.directTransferSides(field, result) {
		return "", false
	}
	return sliceFieldGetterFact, true
}

// The facts the value transfer record states: one frame fact, and one
// returned-form fact per shape, because a copied struct value, a copied pointer
// and a copied slice descriptor state different things.
const (
	transferFrameFact = "one logical call frame holding the one parameter and the bounded " +
		"temporaries of the return, excluding the inputs and the result"
	transferStructFact = "the one fixed-size struct value copied into the result over its " +
		"declared fields, traversing none of the data those fields refer to"
	transferPointerFact = "the one fixed-size pointer copied into the result, while the " +
		"storage the pointer names stays shared and is not copied"
	transferSliceFact = "the one slice descriptor copied into the result, while the backing " +
		"array the descriptor names stays shared and is not copied"
)

// valueTransferSpace proves the storage of one direct transfer of an existing
// value: a free function whose whole body is one return of its one parameter,
// over one fixed-cost struct, one pointer or one slice type:
//
//	type Desc struct{ a, b int }
//	func CopyDesc(d Desc) Desc { return d }
//	func TransferDesc(d *Desc) *Desc { return d }
//	func Identity(d []int) []int { return d }
//
// The parameter and the result are one type by the checker's own comparison, so
// the return copies the parameter into the result without traversing what the
// value names: a struct value copies one value per declared field, a pointer
// copies the pointer alone, and a slice copies one descriptor while its backing
// array stays shared input storage, which can remain live even at zero length
// and which a nil slice need not have at all. The invocation sets aside one
// logical call frame beyond its inputs and its result, and the record claims no
// total, cumulative, physical or garbage-collection measure.
func (a *analyzer) valueTransferSpace(declaration *ast.FuncDecl) (*Space, bool) {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return nil, false
	}
	// The returned expression is the one parameter itself, by the checker's own
	// object, so no clone, another root, mutation or call is in play, and no
	// package-level variable or global root is the source of the result.
	parameter, ok := a.directTransferParameter(declaration, function)
	if !ok {
		return nil, false
	}
	fact, ok := a.transferForm(parameter.Type(), function.Signature().Results().At(0).Type(), function)
	if !ok {
		return nil, false
	}
	return &Space{
		Additional: spaceMeasure([]string{transferFrameFact}),
		Output:     spaceMeasure([]string{fact}),
		Scope:      SpaceScope,
		Evidence:   []string{transferFrameFact, fact},
	}, true
}

// transferForm reports the fact one transfer shape earns. The parameter and the
// result must be one type, and each shape owes the check its copy owes: a
// struct value owes the fixed-cost field check and the walk every by-value copy
// carries, and a pointer or a slice owes both spellings the walk
// directTransferSides runs over a component's structure, which never descends
// into the data the value names.
func (a *analyzer) transferForm(parameter, result types.Type, owner *types.Func) (string, bool) {
	if !types.Identical(types.Unalias(parameter), types.Unalias(result)) {
		return "", false
	}
	switch underlyingOf(parameter).(type) {
	case *types.Struct:
		if !a.fixedCostStructParameter(parameter, owner) || !a.copiedFieldsSound(parameter) {
			return "", false
		}
		return transferStructFact, true
	case *types.Pointer:
		if !a.directTransferSides(parameter, result) {
			return "", false
		}
		return transferPointerFact, true
	case *types.Slice:
		if !a.directTransferSides(parameter, result) {
			return "", false
		}
		return transferSliceFact, true
	default:
		return "", false
	}
}

// sumFacts checks a zeroed accumulator — written `total := 0` or as a bare
// `var total int` — one range adding each element of the ranged slice, and a final
// return of the same accumulator. Only one scalar value and a fixed amount of loop
// state are needed at a time.
func (a *analyzer) sumFacts(declaration *ast.FuncDecl) (*Space, bool) {
	body := declaration.Body
	if body == nil || len(body.List) != 3 || !a.sumSignature(declaration) {
		return nil, false
	}
	loop, ok := body.List[1].(*ast.RangeStmt)
	if !ok || (!sumHeader(loop) && !sumKeyHeader(loop)) {
		return nil, false
	}
	state, ok := a.traversalOf(loop)
	if !ok || len(state.ranged) != 1 {
		return nil, false
	}
	accumulator, ok := a.zeroedPrelude(body.List[0], declaration, loop)
	if !ok || !a.returnsAccumulator(body.List[2], accumulator) {
		return nil, false
	}
	assign, ok := a.addendInto(loop.Body, accumulator)
	if !ok {
		return nil, false
	}
	// The addend is either the loop's own value or the parameter's element at the
	// loop's own fresh key, each matched by the checker's object and not by name.
	if loop.Value == nil {
		key := a.freshRangeKey(loop)
		if key == nil || !a.indexedTerm(assign.Rhs[0], state.parameter, key) {
			return nil, false
		}
	} else if a.objectOf(assign.Rhs[0]) != state.ranged[0] {
		return nil, false
	}
	return rangedInputSpace(state.dimension()), true
}

// guardedAccumulatorSpace checks the declaration that accumulates under a guard: a
// zeroed local, one range whose whole body is a single guarded update of that local,
// and a final return of it.
//
// The body proof is the conditional time rule's own, so every comparison and every
// update it admits — the unit step or one addition of the guarded element — states this
// record, and no data-dependent figure enters any measure: the guard decides which
// elements the local takes, not how much storage the invocation sets aside. The guarded
// statement still has to update the very object the prelude zeroed and the return has
// to hand back that same object.
func (a *analyzer) guardedAccumulatorSpace(declaration *ast.FuncDecl) (*Space, bool) {
	body := declaration.Body
	if body == nil || len(body.List) != 3 || !a.sumSignature(declaration) {
		return nil, false
	}
	loop, ok := body.List[1].(*ast.RangeStmt)
	if !ok || (!sumHeader(loop) && !sumKeyHeader(loop)) {
		return nil, false
	}
	accumulator, ok := a.zeroedPrelude(body.List[0], declaration, loop)
	if !ok || !a.returnsAccumulator(body.List[2], accumulator) {
		return nil, false
	}
	// The conditional rule settles which of the two headers the loop states, so the
	// header check above only refuses the shapes neither header admits.
	shape, ok := a.conditionalFacts(loop)
	if !ok || a.objectOf(incrementTarget(shape.increment)) != accumulator {
		return nil, false
	}
	return rangedInputSpace(shape.state.dimension()), true
}

// rangedInputSpace builds the storage record the two ranged-input proofs state: the two
// constant measures beside a total that counts the input elements once. Both walk every
// element of the declaration's one ranged slice parameter through a single fixed-width
// local they return — the sum adds each element into it, the count advances it only
// under its guard — so one element at a time and one result suffice, and both state the
// total in the very size the declaration's own traversal is measured in.
func rangedInputSpace(dimension Dimension) *Space {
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

// sumHeader requires the value-range header of the shape: a fresh header, a blank
// key, and a nonblank value the body can read.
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

// sumKeyHeader requires the indexed header of the shape: a fresh nonblank key and
// no value, so the body reads each element at the loop's own key.
func sumKeyHeader(loop *ast.RangeStmt) bool {
	if loop.Tok != token.DEFINE || loop.Key == nil || loop.Value != nil {
		return false
	}
	ident, ok := loop.Key.(*ast.Ident)
	return ok && ident.Name != "_"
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
//
// A parameter is eligibility for the record, not storage the record charges:
// spaceAdditionalFact counts the call frame and fixed-width locals while excluding
// inputs and results. A parameter typed over a name the checker rejected states no
// width the record may rest on, so the record is declined, exactly as a leaf is.
func (a *analyzer) spaceSignature(declaration *ast.FuncDecl) bool {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || !scalarResult(function) {
		return false
	}
	params := function.Signature().Params()
	for i := 0; i < params.Len(); i++ {
		if !a.soundScalarType(params.At(i).Type()) {
			return false
		}
	}
	return true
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

// fixedLocalSpace builds the storage record a whole-declaration loop proof earns from
// the shape its time proof verified: one fixed logical call frame and a fixed set of
// fixed-width integer locals updated in place, so additional and output space are Θ(1)
// per invocation, with no total, stack or allocation claim. reuseFact is the rule's own
// clause beside the two shared facts, naming the locals its passes reuse. The shared
// Supported checks validate the record as they validate the scalar proof's.
func fixedLocalSpace(reuseFact string) *Space {
	return &Space{
		Additional: spaceMeasure([]string{spaceAdditionalFact}),
		Output:     spaceMeasure([]string{spaceOutputFact}),
		Scope:      SpaceScope,
		Evidence:   append(spaceEvidence(), reuseFact),
	}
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

// The two facts the storage proofs that involve make, len and copy are
// conditional on. A sibling file could shadow any of the three built-ins, and the
// runtime could fail an allocation, neither of which single-file evidence can
// settle, so every measure either proof states carries both.
const (
	sliceBuiltinAssumption    = "make, len and copy resolve to the built-ins"
	sliceAllocationAssumption = "allocation succeeds"
)

// sliceAssumptions is the shared assumption list every such measure carries.
func sliceAssumptions() []string {
	return []string{sliceBuiltinAssumption, sliceAllocationAssumption}
}

// slotOverflowAssumption is the one further condition the extra-slot member states:
// the length it reads one slot beyond has to be a representable count, which no single
// file can show for every input. It is the length that overflows, never the
// allocation, and the member states it for its time and its storage alike.
const slotOverflowAssumption = "the source length is less than MaxInt, so adding one cannot overflow"

// slotAssumptions is the family's premise list where the make read one slot beyond
// the source's own length: the two shared facts beside the representability of that
// extra length.
func slotAssumptions() []string {
	return append(sliceAssumptions(), slotOverflowAssumption)
}

// clonePremises names the conditions one proved shape states, so the record and the
// bound it earns agree on them. Every caller takes a fresh list, so no two records
// share one and drift apart.
func clonePremises(proved materialization) []string {
	if !proved.slot {
		return sliceAssumptions()
	}
	return slotAssumptions()
}

// copyIntoIntSlice reports whether one expression is a call to the predeclared
// copy writing into destination from source, both matched by the checker's own
// object and neither spelled with an ellipsis.
//
// The invocation guard is the shared copy-operation fact, so the two storage
// rules and the copy explanation read one answer to what the call names. The
// operands here stay the bare objects the checker resolved for each side: a
// parenthesized or a field path is not the storage these rules proved, even
// though the copy explanation reads such a path.
func (a *analyzer) copyIntoIntSlice(expr ast.Expr, destination, source *types.Var) bool {
	call, ok := a.copyInvocation(expr)
	if !ok {
		return false
	}
	return a.objectOf(call.Args[0]) == destination && a.objectOf(call.Args[1]) == source
}

// cloneSpace checks the slice allocation and copying pattern:
//
//	func Clone(values []int) []int {
//	    out := make([]int, len(values))
//	    copy(out, values)
//	    return out
//	}
//
// The proof is conditional, and this is the family's one recognition: the
// whole-declaration time rule reads it too, so the two records state one size,
// one element unit and one set of conditions. The parameter, the destination,
// and the three built-in calls are matched by the checker's own object identity
// and never by name, so a well-typed function that reads a different slice, or
// binds its result to the parameter itself, states nothing. A declaration the
// checker reported a problem in, or a built-in call spelled with an ellipsis,
// is refused before any measure or bound is built.
//
// The element is one of the three the materialization family admits, spelled
// plainly in the parameter, the result and the make alike, and a make may spell
// the capacity out as a third argument only when it is the same length call,
// which is what proves the destination holds no spare element. The shape comes
// back beside the record so the time rule words its own bound in the same unit
// and states the same conditions. The extra-slot member beside it states its own
// record, so this member refuses a destination one slot longer than its source.
//
// The caller has already resolved the family's root and value over the
// declaration, and a value==nil shape routes here: the root is the one parameter
// the signature declares, the one object len and copy must both read.
func (a *analyzer) cloneSpace(declaration *ast.FuncDecl, root *types.Var) (*Space, materialization, bool) {
	if declaration.Recv != nil {
		return nil, materialization{}, false
	}
	if a.declarationHasProblems(declaration) {
		return nil, materialization{}, false
	}
	element, ok := a.plainSliceOf(declaration.Type.Params.List[0].Type)
	if !ok {
		return nil, materialization{}, false
	}
	if handed, ok := a.plainResult(declaration); !ok || !handed.is(element) {
		return nil, materialization{}, false
	}
	// The destination is the fresh definition make's result is bound to, filled
	// from the parameter itself and handed back, so the proof can never mistake
	// the input for the result or read another slice for either.
	proved, ok := a.readMaterialization(declaration.Body, a.barePath, a.plainSliceOf)
	if !ok || proved.slot || proved.destination == root ||
		!proved.source.names(copyReference{root: root}) || !proved.element.is(element) {
		return nil, materialization{}, false
	}
	return cloneRecord(root.Name(), proved), proved, true
}

// slotSpace proves the storage of the family's extra-slot member, the one-slot-longer
// shape the family's header spells. The copy fills the first n of the n+1 slots and the
// store at index n fills the last, which leaves the destination exactly full, so both
// growing measures state that count with the fixed setup beside them: the inclusive
// Θ(1 + symbol) the reused buffer proof states, under the same conditional certainty
// and one further condition the extra length adds.
//
// The slice type the make, the result and the source share has to be one and the same
// type by the checker's own identity, with no alias over it, which is what admits a
// defined slice type spelled the same way in all three places and refuses every shape
// whose halves disagree.
func (a *analyzer) slotSpace(declaration *ast.FuncDecl, root, value *types.Var) (*Space, materialization, bool) {
	if _, valid := a.semanticValidity(declaration); !valid {
		return nil, materialization{}, false
	}
	proved, ok := a.readMaterialization(declaration.Body, a.operandReference, a.materialElementOf)
	if !ok || !proved.slot || !a.storedSlotValue(proved, value) ||
		!proved.source.names(copyReference{root: root}) || len(proved.source.fields) != 0 {
		return nil, materialization{}, false
	}
	handed, ok := a.unnamedResult(declaration)
	if !ok || !a.slotSliceShared(root, handed, proved) {
		return nil, materialization{}, false
	}
	return cloneRecord(root.Name(), proved), proved, true
}

// slotSliceShared reports whether the source, the make and the result name one and the
// same slice of one admitted element: the checker's own identity over all three, each
// of them the type itself and no alias over the slice or over its element.
func (a *analyzer) slotSliceShared(root *types.Var, result ast.Expr, proved materialization) bool {
	declared := a.evidence.typeOf(result)
	if declared == nil || !types.Identical(declared, proved.slice) || !types.Identical(root.Type(), proved.slice) {
		return false
	}
	return slotSliceIsPlain(proved.slice) && slotSliceIsPlain(root.Type()) && slotSliceIsPlain(declared)
}

// slotSliceIsPlain reports whether one type is a slice of one admitted element with no
// alias over the type itself or over its element, so the record never names the
// destination in two spellings at once. The underlying type is read for the slice shape
// alone; the identity of the three stays the checker's own.
func slotSliceIsPlain(typ types.Type) bool {
	if _, aliased := typ.(*types.Alias); aliased {
		return false
	}
	slice, ok := underlyingOf(typ).(*types.Slice)
	if !ok {
		return false
	}
	_, aliased := slice.Elem().(*types.Alias)
	return !aliased
}

// cloneRecord builds the storage record both members of the family state over one
// proved shape: the conditional constant frame beyond the result, the two growing
// measures over the one size the source's length takes, and the evidence naming what
// the shape proves and what it does not claim.
func cloneRecord(rootName string, proved materialization) *Space {
	dimension := cloneDimension(rootName)
	length := cloneLength(dimension, proved)
	allocation := cloneGrowingMeasure(dimension, proved, clonePremises(proved),
		"the "+length+" logical backing "+proved.element.unit+" make allocates once per invocation")
	return &Space{
		Additional: cloneConstantMeasure(clonePremises(proved)),
		Output: cloneGrowingMeasure(dimension, proved, clonePremises(proved),
			"the "+length+" logical result "+proved.element.unit+" allocated by make"),
		CumulativeAllocation: &allocation,
		Total:                nil,
		Scope:                SpaceScope,
		Evidence:             cloneEvidence(dimension, proved),
	}
}

// cloneLength names the count the record's two growing measures state: the source's
// own length for the plain member, and that length plus one for the extra-slot member,
// whose destination holds the one slot the store fills.
func cloneLength(dimension Dimension, proved materialization) string {
	if !proved.slot {
		return dimension.Symbol
	}
	return dimension.Symbol + "+1"
}

// cloneEvidence names what the record rests on, one short clause per fact, in the
// unit the destination's own element type fixes. It states the two figures the
// shape proves and the three it does not claim: the length and the capacity of the
// fresh destination, the one allocation the returned result retains, and the logical
// count alone, with no physical heap byte, no spare element and no promise about the
// Go run-time. A string element copies descriptors and leaves the bytes behind them
// shared with the source, so the record says so rather than counting them.
//
// The extra-slot member names the slot its one store fills instead of the length the
// copy alone reaches, and states the length and the capacity as that length plus one.
func cloneEvidence(dimension Dimension, proved materialization) []string {
	length := dimension.Symbol
	writes := "so the copy writes exactly that many " + proved.element.unit + " into it and nothing else"
	empty := "an empty or nil parameter copies nothing and still pays the constant frame"
	if proved.slot {
		length += "+1"
		writes = "so the copy writes " + dimension.Symbol + " of those " + proved.element.unit +
			" and the one store at the index " + dimension.Symbol + " writes the last, and nothing else"
		empty = "an empty or nil parameter copies nothing, so the one store writes the destination's only " +
			"element and the record keeps that one slot, and the invocation still pays the constant frame"
	}
	facts := []string{
		spaceAdditionalFact,
		"the " + length + " logical result " + proved.element.unit + " allocated by make",
		"make allocates the result backing store, copy writes into it without allocating",
		"the destination's length and capacity are both " + length + ", " + writes,
		"the returned destination retains that one allocation, so the output and cumulative allocation " +
			"measures name the same " + proved.element.unit + " and are never added together",
	}
	if proved.capacity {
		facts = append(facts, "the make spells the capacity out as the same len call as the length, so no "+
			"spare element sits behind the length")
	}
	if proved.element.is(materialString) {
		facts = append(facts, "a string element is one fixed-width descriptor, so the copy moves descriptors "+
			"and the bytes behind them stay shared with the source instead of being counted")
	}
	return append(facts, empty+", and the "+
		"record counts logical "+proved.element.unit+" only, claiming no physical heap byte, no spare capacity "+
		"and no promise about the Go run-time")
}

// composeClone routes one declaration to the single member that reads it by the
// root's underlying type: a struct states only the field relation, and a slice the
// plain member (cloneSpace) or the extra-slot member (slotSpace). Each slice reader
// returns the conditional Θ(1 + n) bound beside the record's three conditional
// measures — constant working storage, the proved size and the pair of growing
// measures — all conditional on the one premise list clonePremises names. The
// struct reader earns no bound and no measure: it answers with the field relation's
// explanation alone. The model claims no promise about the Go run-time and never
// sums the setup and the element work into a second size.
func (a *analyzer) composeClone(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) < 3 || len(declaration.Body.List) > 4 {
		return classification{}, false
	}
	// The root's underlying type routes the declaration to the one member that can
	// read it — a struct only ever states the field relation, and a slice the plain
	// or the extra-slot member — so no member re-reads another's refusal.
	root, value, ok := a.familyValues(declaration)
	if !ok {
		return classification{}, false
	}
	var (
		space  *Space
		proved materialization
	)
	switch underlyingOf(root.Type()).(type) {
	case *types.Struct:
		proved, ok := a.readFieldRelation(declaration, root, value)
		if !ok {
			return classification{}, false
		}
		return unknown(fieldMaterializationReason(declaration.Name.Name, proved)), true
	case *types.Slice:
		if value == nil {
			space, proved, ok = a.cloneSpace(declaration, root)
		} else {
			space, proved, ok = a.slotSpace(declaration, root, value)
		}
		if !ok {
			return classification{}, false
		}
	default:
		return classification{}, false
	}
	element := proved.element
	dimension := space.Output.Dimension
	reason := "the declaration allocates one fresh slice of " + dimension.Symbol + " " + element.unit +
		", copies every element once into it and returns the fresh slice"
	if proved.slot {
		reason = "the declaration allocates one fresh slice of " + dimension.Symbol + "+1 " + element.unit +
			", copies every element of the source once into it, stores one more element in the slot that " +
			"remains and returns the fresh slice"
	}
	class := conditionalLinear(cloneTimeEvidence(dimension, proved), clonePremises(proved),
		dimension, reason+", so each invocation takes Θ(1 + "+dimension.Symbol+
			") under the logical per-element cost model")
	class.space = space
	return class, true
}

// cloneTimeEvidence names the facts the conditional time bound rests on: the
// source-fixed shape, the charge the logical per-element cost model makes for
// each piece of work, and the fixed setup an empty input still pays. It states
// no storage figure of its own, and the copy charge counts the one element set
// once: the bound is the inclusive Θ(1 + n), never a sum of the setup, the
// initialization and the copies into a second cost. The element fixes the
// spelling of the destination and the unit the count is read in, so the same
// shape states the same bound whatever it holds.
//
// The extra-slot member names the destination as one slot longer than the source, the
// copy as the n element copies it fills and the store as the one further write that
// completes it, which is the same order of work and so the same bound. Its source may be
// a receiver rather than a parameter, so it names the source and not the signature, and
// it names the destination as a fresh slice rather than by the element's spelling, which
// a defined slice type does not share.
func cloneTimeEvidence(dimension Dimension, proved materialization) []string {
	element := proved.element
	length := cloneLength(dimension, proved)
	spelling := "[]" + element.name
	source := "one copy of the parameter into that destination, and the return of the destination"
	initialized := dimension.Symbol
	copies := "the destination and the source have equal length " + dimension.Symbol +
		", so copy performs exactly " + dimension.Symbol +
		" fixed-cost element copies and no others, whatever the elements hold"
	setup := "the three statements"
	if proved.slot {
		spelling = "slice"
		source = "one copy of the source into that destination, one store that fills the slot that " +
			"remains, and the return of the destination"
		initialized = dimension.Symbol + "+1"
		copies = "the destination holds one slot more than the source, so copy performs exactly " +
			dimension.Symbol + " fixed-cost element copies and the store performs one more, whatever the elements hold"
		setup = "the four statements"
	}
	return []string{
		"the source is one make of a fresh " + spelling + " destination of " + length +
			" " + element.unit + ", " + source,
		"the logical per-element cost model charges the work below and claims no promise about the " +
			"Go run-time, its allocation behavior or an exact instruction count",
		"make initializes the fresh destination at most linearly in its length " + initialized,
		copies,
		"the return hands back the destination's one fixed-width descriptor",
		"an empty input copies no element but still pays the fixed setup of " + setup,
	}
}

func cloneDimension(parameterName string) Dimension {
	symbol := dimensionSymbolFor(parameterName)
	return Dimension{Name: parameterName, Symbol: symbol, Definition: symbol + " = len(" + parameterName + ")"}
}

// The three measures the family's record states, each conditional on the premise
// list clonePremises names for the shape it proved. Each caller passes a fresh list,
// so no two measures share one.
func cloneConstantMeasure(assumptions []string) Bound {
	return Bound{
		Kind:        Theta,
		Expression:  "1",
		Growth:      GrowthConstant,
		Certainty:   CertaintyConditional,
		Evidence:    []string{spaceAdditionalFact},
		Assumptions: assumptions,
	}
}

// cloneGrowingMeasure states one of the record's two growing measures over the one
// size the source's length takes. The plain member counts logical elements alone, so
// its measure is the pure element class Θ(symbol); the extra-slot member counts the
// destination's slots with the fixed setup beside them, so its measure is the
// inclusive class Θ(1 + symbol). Each caller passes a fresh premise list, so no two
// measures share one.
func cloneGrowingMeasure(dimension Dimension, proved materialization, assumptions []string, evidence string) Bound {
	growth, expression := GrowthLinearElements, dimension.Symbol
	if proved.slot {
		growth, expression = GrowthLinear, linearExpression(dimension.Symbol)
	}
	return Bound{
		Kind:        Theta,
		Expression:  expression,
		Growth:      growth,
		Dimension:   dimension,
		Certainty:   CertaintyConditional,
		Evidence:    []string{evidence},
		Assumptions: assumptions,
	}
}

// cloneAllocationMeasure states the reused buffer proof's allocation of one plain int
// slice: the plain member's element class over that proof's own size.
func cloneAllocationMeasure(dimension Dimension, element materialElement, assumptions []string) Bound {
	return cloneGrowingMeasure(dimension, materialization{element: element}, assumptions,
		"the "+dimension.Symbol+" logical backing "+element.unit+" make allocates once per invocation")
}

func (a *analyzer) builtinCall(call *ast.CallExpr, name string) bool {
	ident, ok := call.Fun.(*ast.Ident)
	return ok && ident.Name == name && a.evidence.isBuiltin(ident)
}
