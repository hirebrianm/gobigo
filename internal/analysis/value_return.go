package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A direct return copies a fixed-size reference or descriptor, returns one
// element of an existing slice, or returns a fixed list of them. Record the
// proof only on the declaration and its one return statement. A two-statement
// body is the nil-guarded constructor's shape, which has its own rule.
func (a *analyzer) composeValueReturn(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil {
		return classification{}, false
	}
	if len(declaration.Body.List) == 2 {
		return a.composeGuardConstructor(declaration)
	}
	if len(declaration.Body.List) != 1 {
		return classification{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	if len(closing.Results) >= 2 {
		return a.directResults(declaration, function, closing)
	}
	if len(closing.Results) != 1 {
		return classification{}, false
	}
	// The imported pointer getter returns one direct field of its receiver that
	// declares a pointer to one exported member of an imported package. No
	// import is ever loaded, so the member has no type on either side: the proof
	// matches the one shared recorded qualifier binding and the exported member
	// name, never a resolved type, and the bound is conditional. The proof
	// records its own return memo, so it lands only on success. See
	// importedPointerGetterProof.
	if proof, ok := a.importedPointerGetterProof(declaration, function, closing); ok {
		return proof, true
	}
	// The empty literal is the zero-value construction: the sole return of a
	// parameterless free function, T{} or &T{}, with T the exact local named
	// struct the single unnamed result declares. The proof runs before the
	// literal walkers, which require at least one element, and before
	// valueReturnInputs, which refuses struct results.
	if pointer, ok := a.zeroValueProof(declaration, function, closing); ok {
		declarationReason, returnReason := zeroValueReasons(pointer)
		a.statements[closing] = zeroValueCost(pointer, returnReason)
		return zeroValueCost(pointer, declarationReason), true
	}
	// A keyed or positional struct literal returned by value constructs one
	// value of fixed cost without taking its address. valueReturnInputs refuses
	// struct results for the other rules, so this proof runs before it: the
	// literal initializes one value in place and the return copies it, so the
	// proof is unconditional. An explicit empty slice literal among its values
	// keeps that bound and adds the clause that words the descriptor it writes.
	if positional, emptySlices, ok := a.structProjectionProof(declaration, function, closing); ok {
		declarationReason, returnReason := structProjectionReasons(positional)
		a.statements[closing] = structProjectionCost(positional, emptySlices, returnReason)
		return structProjectionCost(positional, emptySlices, declarationReason), true
	}
	// A fixed-cost struct result is not a descriptor, so the element proof
	// runs before the descriptor gate below.
	if proof, ok := a.elementReturnProof(declaration, function, closing); ok {
		a.statements[closing] = proof
		return proof, true
	}
	// An existing fixed-cost struct value is not a descriptor either, so its
	// proof runs before valueReturnInputs, which refuses struct results.
	if proof, ok := a.structValueReturnProof(declaration, function, closing); ok {
		a.statements[closing] = proof
		return proof, true
	}
	if !a.valueReturnInputs(declaration, function) {
		return classification{}, false
	}
	// A keyed or positional struct literal constructs one value of fixed cost;
	// the constructor rule charges its initialization and its one-pointer
	// return. This dispatch entry admits the empty map literals the free
	// function form allows; the nil-guarded constructor keeps them out.
	// Everything the constructor rule refuses falls through to the address
	// branch unchanged. The paired positional descriptor constructor states its
	// own logical storage record on the declaration alone, beside the
	// conditional time bound; every other constructor shape keeps the record the
	// storage rules prove separately.
	if positional, emptyMaps, ok := a.structConstructorProofFor(declaration, function, closing, true); ok {
		declarationReason, returnReason := structConstructorReasons(positional)
		method := function.Signature().Recv() != nil
		a.statements[closing] = structConstructorCost(positional, method, emptyMaps, returnReason)
		declarationCost := structConstructorCost(positional, method, emptyMaps, declarationReason)
		declarationCost.space = a.descriptorConstructorSpace(declaration, function, closing)
		return declarationCost, true
	}
	if address, isAddress := closing.Results[0].(*ast.UnaryExpr); isAddress && address.Op == token.AND {
		if !a.addressReturnProof(function.Signature().Results().At(0).Type(), address) {
			return classification{}, false
		}
		a.statements[closing] = addressReturnCost("the return passes the address as one pointer")
		return addressReturnCost("the only statement returns the address of existing storage"), true
	}
	if proof, ok := a.sliceReturnProof(function.Signature(), closing); ok {
		a.statements[closing] = proof
		return proof, true
	}
	// A direct transfer the resolved signature cannot vouch for states no bound,
	// so both sides and a getter's receiver owe the soundness checks
	// directTransferSound reads before any proof is recorded.
	if !a.directTransferSound(declaration, function, closing) {
		return classification{}, false
	}
	proof, ok := a.valueReturnProof(function.Signature(), closing.Results[0])
	if !ok {
		return classification{}, false
	}
	a.statements[closing] = proof
	return proof, true
}

// importedPointerGetterProof proves one single return of one direct field that
// declares a pointer to one exported member of an imported package: a named
// nonblank method on a named nonblank pointer receiver of a local non-generic
// struct, zero arguments, one unnamed result, reading the field off the
// receiver object itself. No import is ever loaded, so the member has no type
// on either side and no go/types component is read or compared: the match is
// the one shared recorded qualifier binding and the exported member name, on
// the result's and the same-file field's own star-over-selector spelling. The
// bound is conditional: the model assumes the member is a valid type and the
// return is well typed, and claims no resolved type. Each target gets its own
// assumption slice, and the report records the modeled operation only once the
// whole proof holds.
func (a *analyzer) importedPointerGetterProof(declaration *ast.FuncDecl, function *types.Func,
	closing *ast.ReturnStmt) (classification, bool) {
	if declaration.Recv == nil || len(declaration.Recv.List) != 1 || declaration.Name.Name == "_" {
		return classification{}, false
	}
	if function.Signature().Params().Len() != 0 {
		return classification{}, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return classification{}, false
	}
	selector, ok := starOperand(results.List[0].Type)
	if !ok {
		return classification{}, false
	}
	element, ok := a.atomicStoreImportedElement(selector)
	if !ok {
		return classification{}, false
	}
	receiver, structure, ok := a.atomicReceiver(declaration)
	if !ok {
		return classification{}, false
	}
	field, ok := closing.Results[0].(*ast.SelectorExpr)
	if !ok {
		return classification{}, false
	}
	base, ok := field.X.(*ast.Ident)
	if !ok || a.objectOf(base) != receiver {
		return classification{}, false
	}
	member, declared, ok := a.directAtomicFieldObject(field, structure)
	if !ok {
		return classification{}, false
	}
	spell, ok := starOperand(declared.Type)
	if !ok {
		return classification{}, false
	}
	if !a.atomicImportedFieldElement(spell, element) {
		return classification{}, false
	}
	a.modeledOperation = true
	match := importedPointerField{name: member.Name(), member: element.member, path: element.path}
	a.statements[closing] = conditionalConstant(importedPointerGetterReturnEvidence(match),
		[]string{importedPointerGetterAssumption}, importedPointerGetterReturnReason)
	return conditionalConstant(importedPointerGetterDeclarationEvidence(match),
		[]string{importedPointerGetterAssumption}, importedPointerGetterDeclarationReason), true
}

// importedPointerGetterAssumption states what the one unloaded import forces on
// the getter: the member has no resolvable type on either side, so the model
// assumes the member is a valid type and the return is well typed, copying one
// fixed-size pointer without traversing the value the pointer refers to. It
// claims no resolved type for the member.
const importedPointerGetterAssumption = "the import of the pointer's package was not loaded, so the model assumes " +
	"the exported member is a valid type and the return is well typed, copying one fixed-size pointer and " +
	"traversing nothing the pointer refers to, and claims no resolved type for the member"

// importedPointerGetterDeclarationEvidence states the declaration's facts: the
// shape, the direct field it reads and the one match both sides share. The
// match entry states what was checked — the one shared recorded qualifier
// binding and the exported member name — and never claims a resolved type,
// which the unloaded import leaves unestablished.
func importedPointerGetterDeclarationEvidence(pointer importedPointerField) []string {
	return []string{
		"the entire body is one return and performs no other work",
		"the receiver is a pointer to a non-generic struct this package declares, the method takes no " +
			"arguments and declares one unnamed result",
		"the returned expression is one direct field of that struct at the checker's own field index, read " +
			"off the receiver object itself",
		"the field " + pointer.name + " is declared in this file as a pointer to " + pointer.member +
			", the one exported member of the package this file imports under the import path " + pointer.path,
		"the result and the field declare the same one exported member, matched by the one shared recorded " +
			"qualifier binding and the exported member name rather than by a resolved type",
		"the return copies one fixed-size pointer and traverses nothing the pointer refers to",
	}
}

// importedPointerGetterReturnEvidence states the return's own facts: the one
// read it performs, the direct field it reads and the one match it rests on.
func importedPointerGetterReturnEvidence(pointer importedPointerField) []string {
	return []string{
		"the entire body is this one return and performs no other work",
		"the returned expression is one direct field of the receiver at the checker's own field index, so " +
			"no promoted, nested or foreign field is read",
		"the field declares the same one exported member " + pointer.member + " of the package this file " +
			"imports under the import path " + pointer.path + ", matched by the one shared recorded qualifier " +
			"binding and the exported member name rather than by a resolved type",
		"the return copies one fixed-size pointer and traverses nothing the pointer refers to",
	}
}

const importedPointerGetterDeclarationReason = "the method returns one pointer to an exported member of an " +
	"imported package from one direct field of its receiver in a single return, so each invocation takes " +
	"Θ(1) under the conditional imported pointer getter model"

const importedPointerGetterReturnReason = "the statement returns one pointer to an exported member of an " +
	"imported package from the receiver's own direct field and performs no other work"

// elementReturnProof proves one single return of an element of an existing
// slice. The slot validation the guard rule and the fixed-list rule share runs
// here through resultSlots and guardSlotResult, so the direct single return,
// the direct list and the guard admit the same reads; the input and receiver
// restrictions stay the single-result rule's own. The proof records its own
// evidence about the index, the bounds check and the fixed-size copy of the
// element, and it lands on the declaration and its one return only after it
// succeeds.
func (a *analyzer) elementReturnProof(declaration *ast.FuncDecl, function *types.Func, closing *ast.ReturnStmt) (classification, bool) {
	if _, ok := ast.Unparen(closing.Results[0]).(*ast.IndexExpr); !ok ||
		!a.directReturnInputs(declaration, function) {
		return classification{}, false
	}
	slots := a.resultSlots(declaration, function)
	if len(slots) != 1 || slots[0].kind == slotScalar {
		return classification{}, false
	}
	var proved guardProof
	if !a.guardSlotResult(&proved, slots[0], closing.Results[0]) {
		return classification{}, false
	}
	evidence := []string{
		"the entire body is one return and performs no other work",
		"the subscript evaluates its integer index once and performs one bounds check",
		"the result is one fixed-size element copied without traversing its contents",
	}
	if function.Signature().Recv() != nil {
		evidence = append(evidence, "passing this verified receiver takes constant time")
	}
	if proved.narrowed {
		// The element proof builds its own evidence, so it names a legal channel
		// narrowing here rather than through conclude.
		evidence = append(evidence, channelNarrowClause)
	}
	reason := "return of one element of an existing slice"
	if len(proved.assumptions) > 0 {
		return conditionalConstant(evidence, proved.assumptions, reason), true
	}
	return constant(evidence, reason), true
}

// structValueReturnProof proves one return of an existing fixed-cost struct
// value, testing the result shape before any walk or input check.
func (a *analyzer) structValueReturnProof(declaration *ast.FuncDecl, function *types.Func, closing *ast.ReturnStmt) (classification, bool) {
	results := function.Signature().Results()
	if results.Len() != 1 {
		return classification{}, false
	}
	if _, isStruct := underlyingOf(results.At(0).Type()).(*types.Struct); !isStruct {
		return classification{}, false
	}
	if a.rootedVariable(closing.Results[0]) == nil || !a.structValueReturnInputs(declaration, function) {
		return classification{}, false
	}
	// A value parameter is copied field by field, so the proof rests on every
	// field the copy carries, and a redeclared name still leaves the checker a
	// usable type: a declaration that spells a rejected name states no bound.
	if len(a.evidence.brokenTypeNames) != 0 && a.usesBrokenTypeName(declaration) {
		return classification{}, false
	}
	slots := a.resultSlots(declaration, function)
	if len(slots) != 1 || slots[0].kind != slotStruct {
		return classification{}, false
	}
	if !a.matchesSlotType(slots[0], closing.Results[0]) {
		return classification{}, false
	}
	evidence := []string{
		"the entire body is one return and performs no other work",
		"the returned expression is an existing variable or a chain of resolved fields rooted in one",
		"the result is one fixed-cost struct copied as one fixed-size value covering a source-fixed " +
			"number of declared fields, traversing none of the data those fields refer to",
	}
	if function.Signature().Recv() != nil {
		evidence = append(evidence, "passing this verified receiver takes constant time")
	}
	return constant(evidence, "return of an existing fixed-cost struct value"), true
}

// directResults proves one return of a fixed list of two or more fixed-size
// values. The list must hold at least one non-scalar: a list of scalars alone
// already has the general return rule, and this rule adds the descriptor
// shapes beside them. Every position is checked like a guard return, and the
// proof lands on the declaration and the sole return only after every position
// succeeds.
func (a *analyzer) directResults(declaration *ast.FuncDecl, function *types.Func, closing *ast.ReturnStmt) (classification, bool) {
	signature := function.Signature()
	if signature.Results().Len() < 2 || !a.directReturnInputs(declaration, function) {
		return classification{}, false
	}
	nonScalar := false
	for index := 0; index < signature.Results().Len(); index++ {
		if !isFixedWidthScalar(signature.Results().At(index).Type()) {
			nonScalar = true
			break
		}
	}
	if !nonScalar {
		return classification{}, false
	}
	var proved guardProof
	slots := a.resultSlots(declaration, function)
	if len(slots) == 0 || !a.guardReturnResults(&proved, slots, closing) {
		return classification{}, false
	}
	// The wording names only the shapes the list holds: a list without a
	// struct result keeps the scalar, string, slice and reference wording.
	shapes := "a scalar, a string, a slice or a reference"
	if hasSlotKind(slots, slotStruct) {
		shapes = "a scalar, a string, a slice, a reference, or a fixed-cost struct copied or " +
			"zero-initialized over its declared fields"
	}
	evidence := []string{
		"the entire body is one return and performs no other work",
		"the returned list is fixed: the return supplies exactly one expression for every declared result",
		"each expression supplies one fixed-size value without traversing its contents: " + shapes,
	}
	if signature.Recv() != nil {
		evidence = append(evidence, "passing this verified receiver takes constant time")
	}
	class := proved.conclude(evidence, "return of a fixed list of fixed-size values")
	a.statements[closing] = class
	return class, true
}

// directReturnInputs checks the input restrictions the single-result and the
// fixed-list rules share, kept separate from the guard's: no variadic
// signature and no type parameter, every parameter, named or not, must carry
// fixed scalar or descriptor cost, and a method must pass its receiver at
// fixed cost. No parameter owes a nil test in either rule, because nothing
// either rule returns requires one. Each rule keeps its own result checks
// around this one.
func (a *analyzer) directReturnInputs(declaration *ast.FuncDecl, function *types.Func) bool {
	signature := function.Signature()
	if signature.Variadic() || signature.TypeParams().Len() != 0 {
		return false
	}
	for index := 0; index < signature.Params().Len(); index++ {
		if !validDescriptorValue(signature.Params().At(index).Type()) {
			return false
		}
	}
	if signature.Recv() != nil && !a.fixedCostReceiver(declaration, function) {
		return false
	}
	return true
}

// structValueReturnInputs keeps the input restrictions the struct value rule
// needs: the restrictions directReturnInputs states, and for a struct parameter
// the direct single-parameter transfer the storage rule states — one parameter,
// no receiver, and the sole return reading the parameter itself, which owes the
// field walk every value parameter owes. A declaration that returns another root
// beside its struct parameter states no bound.
func (a *analyzer) structValueReturnInputs(declaration *ast.FuncDecl, function *types.Func) bool {
	if a.directReturnInputs(declaration, function) {
		return true
	}
	parameter, ok := a.directTransferParameter(declaration, function)
	if !ok {
		return false
	}
	return a.fixedCostStructParameter(parameter.Type(), function) && a.copiedFieldsSound(parameter.Type())
}

// directTransferParameter reports the one parameter a direct value transfer
// copies, by the checker's own object: the declaration is a free function whose
// whole body is one return of its single parameter, with one unnamed result.
// The storage rule states its record on this shape alone, and the struct
// parameter the single-result return rule admits rests on the same identity, so
// the check lives here once and the two rules cannot diverge.
func (a *analyzer) directTransferParameter(declaration *ast.FuncDecl, function *types.Func) (*types.Var, bool) {
	if declaration.Body == nil || declaration.Recv != nil || len(declaration.Body.List) != 1 ||
		declaration.Name.Name == "_" {
		return nil, false
	}
	signature := function.Signature()
	if signature.Variadic() || signature.TypeParams().Len() != 0 || signature.Params().Len() != 1 ||
		signature.Results().Len() != 1 || signature.Results().At(0).Name() != "" {
		return nil, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil, false
	}
	parameter := signature.Params().At(0)
	rooted, ok := ast.Unparen(closing.Results[0]).(*ast.Ident)
	if !ok || a.objectOf(rooted) != parameter {
		return nil, false
	}
	return parameter, true
}

// directTransferSides reports whether one direct transfer reads no name the
// broken-name index reaches on either side of the copy: the source the return
// reads — the transfer's own parameter or the receiver's own field — and the
// declared result. types.Identical erases the alias a rejected declaration
// leaves behind, so the identity the transfer rests on cannot show either side
// was sound: both spellings owe the walk the broken-name index runs over a
// component's structure, a rejected result spelling and a faulty field read the
// same as a faulty parameter, and the healthy field of a struct whose other
// field is faulty keeps its own proof.
func (a *analyzer) directTransferSides(source, result types.Type) bool {
	walk := &descriptorWalk{seen: map[types.Type]struct{}{}, broken: a.evidence.brokenTypeNames}
	return walk.valid(source) && walk.valid(result)
}

// directTransferSound vetoes the fallback return of one direct transfer the
// resolved signature alone cannot vouch for. The shapes are the ones the value
// transfer record states: the return of the one parameter itself, over a slice
// or a pointer result, and the return of the receiver's own field, over a slice
// result. The checker reports a duplicate declaration at its second copy only,
// so the copy it resolved leaves no diagnostic of its own to read, and the
// identity the fallback rests on erases the alias a rejected chain leaves
// behind: both sides owe the broken-name walk, and a getter's receiver owes the
// slot and the receiver soundness sliceGetterReceiverSound states. A pointer
// result owes no getter form here, because the pointer the transfer records is
// the one parameter handed straight back.
func (a *analyzer) directTransferSound(declaration *ast.FuncDecl, function *types.Func,
	closing *ast.ReturnStmt) bool {
	declared := function.Signature().Results().At(0).Type()
	if _, isPointer := underlyingOf(declared).(*types.Pointer); isPointer {
		parameter, ok := a.directTransferParameter(declaration, function)
		if !ok {
			return true
		}
		return a.directTransferSides(parameter.Type(), declared)
	}
	if _, isSlice := underlyingOf(declared).(*types.Slice); !isSlice {
		return true
	}
	returned := closing.Results[0]
	switch node := ast.Unparen(returned).(type) {
	case *ast.Ident:
		parameters := function.Signature().Params()
		if parameters.Len() != 1 || a.objectOf(node) != parameters.At(0) {
			return true
		}
	case *ast.SelectorExpr:
		receiver := function.Signature().Recv()
		base, ok := ast.Unparen(node.X).(*ast.Ident)
		if receiver == nil || !ok || a.objectOf(base) != receiver {
			return true
		}
		if !a.sliceGetterReceiverSound(declaration, function, receiver) {
			return false
		}
	default:
		return true
	}
	return a.directTransferSides(a.evidence.typeOf(returned), declared)
}

// sliceGetterReceiverSound holds the two premises a slice field getter's receiver
// owes the bound its field read states, which neither the resolved signature nor
// the field read shows: the method slot the source states once, because the
// checker reports a redeclared method at its second declaration only, and a
// receiver the checker accepted, because a recovered type survives a rejected
// declaration. The name the receiver spells is read as well as the type it
// unaliases to, so a faulty alias over a sound struct refuses the getter too.
func (a *analyzer) sliceGetterReceiverSound(declaration *ast.FuncDecl, function *types.Func,
	receiver *types.Var) bool {
	if _, unique := a.indexedMethod(receiver, function.Name()); !unique {
		return false
	}
	if len(declaration.Recv.List) != 1 || len(declaration.Recv.List[0].Names) != 1 ||
		a.receiverTypeIsBroken(declaration.Recv.List[0].Type) {
		return false
	}
	named := receiverNamedType(receiver.Type())
	if named == nil || a.evidence.brokenTypeNames[named.Obj()] {
		return false
	}
	structure, ok := named.Underlying().(*types.Struct)
	return !ok || !a.evidence.brokenStructs[structure]
}

// Taking an address requires existing storage. Reject the address of a
// parameter itself, even when the parameter holds a pointer.
func (a *analyzer) addressReturnProof(result types.Type, address *ast.UnaryExpr) bool {
	declared := types.Unalias(result)
	if _, isPointer := declared.(*types.Pointer); !isPointer {
		return false
	}
	if !a.evidence.types[address.X].Addressable() ||
		!types.Identical(types.Unalias(a.evidence.typeOf(address)), declared) {
		return false
	}
	root := a.rootedVariable(address.X)
	if root == nil {
		return false
	}
	if root.Pkg() != nil && root.Parent() == root.Pkg().Scope() {
		return true
	}
	_, isPointer := underlyingOf(root.Type()).(*types.Pointer)
	_, isField := ast.Unparen(address.X).(*ast.SelectorExpr)
	return isPointer && isField
}

// Give the declaration and its return independent evidence.
func addressReturnCost(reason string) classification {
	return constant([]string{
		"the operand is a package variable or a resolved field path rooted in a package variable or pointer",
		"locating the storage follows a fixed path on valid inputs",
		"the result is one fixed-size pointer, so returning it does not copy the pointed-to value",
	}, reason)
}

// valueReturnInputs keeps the single-result rule's own result checks: exactly
// one unnamed result of a fixed descriptor type. The input restrictions the
// rule shares with the fixed-list rule live in directReturnInputs.
func (a *analyzer) valueReturnInputs(declaration *ast.FuncDecl, function *types.Func) bool {
	signature := function.Signature()
	results := declaration.Type.Results
	if signature.Results().Len() != 1 || !validDescriptorType(signature.Results().At(0).Type()) ||
		results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return false
	}
	return a.directReturnInputs(declaration, function)
}

func (a *analyzer) valueReturnProof(signature *types.Signature, returned ast.Expr) (classification, bool) {
	if a.isNilLiteral(returned) && nilComparable(signature.Results().At(0).Type()) {
		return conditionalConstant([]string{
			"the checker resolved the returned expression to the predeclared nil",
			"the result is a fixed-size reference or descriptor, so the return copies it without traversing contents",
		}, []string{nilShadowAssumption},
			"return of the predeclared nil into a fixed-size reference or descriptor"), true
	}
	if !a.evidence.resolved(returned) || a.rootedVariable(returned) == nil {
		return classification{}, false
	}
	declared := types.Unalias(signature.Results().At(0).Type())
	returnedType := types.Unalias(a.evidence.typeOf(returned))
	narrowed := false
	if !types.Identical(returnedType, declared) {
		if !channelNarrowing(returnedType, declared) {
			return classification{}, false
		}
		narrowed = true
	}
	evidence := []string{
		"the entire body is one return and performs no other work",
		"the returned expression is an existing variable or a chain of resolved fields",
	}
	if narrowed {
		// A narrowed result does not carry the declared type, so the proof names
		// the legal narrowing instead of claiming identity.
		evidence = append(evidence, channelNarrowClause)
	} else {
		evidence = append(evidence, "the result has the declared type")
	}
	evidence = append(evidence, "copying the fixed-size reference or descriptor does not traverse its contents")
	if signature.Recv() != nil {
		evidence = append(evidence, receiverCopyEvidence(signature.Recv().Type()))
	}
	return constant(evidence, "return of an existing reference or descriptor"), true
}

// A subslice or substring is a view of storage the value already refers to. The
// same declaration shape and input restrictions apply; only the returned
// expression differs, so the same evidence is recorded on the return itself.
func (a *analyzer) sliceReturnProof(signature *types.Signature, closing *ast.ReturnStmt) (classification, bool) {
	outer, ok := ast.Unparen(closing.Results[0]).(*ast.SliceExpr)
	if !ok || !a.evidence.resolved(outer) {
		return classification{}, false
	}
	declared := types.Unalias(signature.Results().At(0).Type())
	if !types.Identical(types.Unalias(a.evidence.typeOf(outer)), declared) {
		return classification{}, false
	}
	assumptions, ok := a.sliceViewLayers(outer)
	if !ok {
		return classification{}, false
	}
	evidence := []string{
		"the entire body is one return and performs no other work",
		"the expression performs a fixed number of slice operations over storage that already exists, " +
			"so every explicit bound is evaluated once per layer",
		"each layer performs the constant-time bounds checks and descriptor arithmetic of one slice expression",
		"the result is one fixed-size descriptor sharing the backing data of its base, " +
			"so forming the view copies or traverses no element, though an explicit bound may read the container",
	}
	if signature.Recv() != nil {
		evidence = append(evidence, receiverCopyEvidence(signature.Recv().Type()))
	}
	reason := "return of a subslice or substring view into existing storage"
	if len(assumptions) > 0 {
		return conditionalConstant(evidence, assumptions, reason), true
	}
	return constant(evidence, reason), true
}

// sliceViewLayers checks a returned slice expression one layer at a time, from
// the outside in, and returns the assumptions of every bound it found. A bound
// the rules cannot charge a constant to refuses the whole proof, and so does
// any layer whose base is not storage the innermost expression already names.
func (a *analyzer) sliceViewLayers(outer *ast.SliceExpr) ([]string, bool) {
	var assumptions []string
	slice := outer
	for {
		if !a.sliceLayer(slice) {
			return nil, false
		}
		for _, bound := range []ast.Expr{slice.Low, slice.High, slice.Max} {
			if bound == nil {
				continue
			}
			if !isInteger(a.evidence.typeOf(bound)) {
				return nil, false
			}
			class := a.classifyExpr(bound)
			if !constantPerEvaluation(class) {
				return nil, false
			}
			assumptions = appendAssumptions(assumptions, class.assumptions...)
		}
		next, nested := ast.Unparen(slice.X).(*ast.SliceExpr)
		if !nested {
			// The innermost base names the storage: a parameter, a variable or a chain
			// of resolved fields. A base computed here is work this rule does not read.
			if a.rootedVariable(slice.X) == nil {
				return nil, false
			}
			return assumptions, true
		}
		slice = next
	}
}

// sliceLayer checks one slice expression against the storage it slices, and
// requires the slice and its base to agree on one type. A slice base and a
// substring are views; an array, a pointer, an invalid component and a
// three-index string are none of those.
func (a *analyzer) sliceLayer(slice *ast.SliceExpr) bool {
	if !a.evidence.resolved(slice) || !a.evidence.resolved(slice.X) {
		return false
	}
	if !types.Identical(types.Unalias(a.evidence.typeOf(slice)), types.Unalias(a.evidence.typeOf(slice.X))) {
		return false
	}
	switch stored := underlyingOf(a.evidence.typeOf(slice.X)).(type) {
	case *types.Slice:
		if !validDescriptorComponent(stored.Elem()) {
			return false
		}
		// A three-index slice states its capacity, so it must supply both limits.
		if slice.Slice3 {
			return slice.High != nil && slice.Max != nil
		}
		return slice.Max == nil
	case *types.Basic:
		// A substring is a view of an existing string, and the high bound is optional.
		return stored == types.Typ[types.String] && !slice.Slice3 && slice.Max == nil
	default:
		return false
	}
}

// rootedVariable follows only parenthesized wrappers and checker-resolved fields.
func (a *analyzer) rootedVariable(expr ast.Expr) *types.Var {
	for {
		switch node := expr.(type) {
		case *ast.ParenExpr:
			expr = node.X
		case *ast.SelectorExpr:
			selection := a.evidence.selections[node]
			if selection == nil || selection.Kind() != types.FieldVal {
				return nil
			}
			field, _ := selection.Obj().(*types.Var)
			if field == nil || !field.IsField() {
				return nil
			}
			expr = node.X
		case *ast.Ident:
			return a.objectOf(node)
		default:
			return nil
		}
	}
}

// Reject invalid direct component types left by checker recovery. Values are
// never walked, and a component's type is walked only through its own
// anonymous structure: a defined named type stops the walk at its settled
// identity.
func validDescriptorType(typ types.Type) bool {
	if typ == nil {
		return false
	}
	switch stored := underlyingOf(typ).(type) {
	case *types.Basic:
		return stored == types.Typ[types.String]
	case *types.Slice:
		return validDescriptorComponent(stored.Elem())
	case *types.Pointer:
		return validDescriptorComponent(stored.Elem())
	case *types.Chan:
		return validDescriptorComponent(stored.Elem())
	case *types.Map:
		return validDescriptorComponent(stored.Key()) && types.Comparable(stored.Key()) &&
			validDescriptorComponent(stored.Elem())
	case *types.Interface:
		for index := 0; index < stored.NumEmbeddeds(); index++ {
			if !validDescriptorComponent(stored.EmbeddedType(index)) {
				return false
			}
		}
		// The anonymous form owes its method set the walk the embeds get:
		// no import is loaded, so a method component spelling an unloaded
		// member reads as Invalid, and two distinct spellings then read as
		// one type. A named interface stops at its own identity even when a
		// method references an unloaded import.
		if _, named := types.Unalias(typ).(*types.Named); !named {
			if !newDescriptorWalk().methods(stored) {
				return false
			}
		}
		return stored.IsMethodSet()
	default:
		return false
	}
}

func validDescriptorValue(typ types.Type) bool {
	return isFixedWidthScalar(typ) || validDescriptorType(typ)
}

// validDescriptorComponent rejects an invalid placeholder anywhere in a
// component's structural identity, not only at its outermost layer. The
// checker loads no import, so a component spelling an unloaded import member
// keeps the Invalid type, and two distinct members then collapse into one
// shape that the setter and return proofs would accept as identical. The walk
// follows every anonymous shape a component can take — aliases, slices,
// pointers, channels, arrays, maps, function parameters and results, anonymous
// interfaces with their embeds and method set, and struct fields — and checks
// a defined named type's instantiation arguments before stopping: a named
// type's identity is settled even when it references an import, so the
// underlying fields and methods of a named object are never descended into.
// A type already walked is not re-entered, so no shape can loop.
func validDescriptorComponent(typ types.Type) bool {
	return newDescriptorWalk().valid(typ)
}

// descriptorWalk is one walk over a component's structural identity. seen keeps
// every type it enters from being entered twice, and broken, when the caller
// supplies it, is the index of type names a checker diagnostic reached: the walk
// then refuses a type that reads such a name, because the checker still holds a
// usable type for it. A nil index leaves the walk answering identity alone, so
// the callers that carry no such index keep exactly the answer they carried.
type descriptorWalk struct {
	seen   map[types.Type]struct{}
	broken map[*types.TypeName]bool
}

func newDescriptorWalk() *descriptorWalk {
	return &descriptorWalk{seen: map[types.Type]struct{}{}}
}

func (w *descriptorWalk) valid(typ types.Type) bool {
	if typ == nil {
		return false
	}
	if w.broken != nil {
		switch stored := typ.(type) {
		case *types.Alias:
			if w.broken[stored.Obj()] {
				return false
			}
			if _, done := w.seen[stored]; done {
				return true
			}
			w.seen[stored] = struct{}{}
			args := stored.TypeArgs()
			for index := 0; index < args.Len(); index++ {
				if !w.valid(args.At(index)) {
					return false
				}
			}
			return w.valid(stored.Rhs())
		case *types.Named:
			if w.broken[stored.Obj()] {
				return false
			}
		}
	}
	typ = types.Unalias(typ)
	if underlyingOf(typ) == types.Typ[types.Invalid] {
		return false
	}
	if _, done := w.seen[typ]; done {
		return true
	}
	w.seen[typ] = struct{}{}
	switch stored := typ.(type) {
	case *types.Named:
		args := stored.TypeArgs()
		for index := 0; index < args.Len(); index++ {
			if !w.valid(args.At(index)) {
				return false
			}
		}
		return true
	case *types.Signature:
		// A method receiver is not a component a caller supplies, so the
		// walk covers the parameters and results alone.
		params := stored.Params()
		for index := 0; index < params.Len(); index++ {
			if !w.valid(params.At(index).Type()) {
				return false
			}
		}
		results := stored.Results()
		for index := 0; index < results.Len(); index++ {
			if !w.valid(results.At(index).Type()) {
				return false
			}
		}
		return true
	case *types.Interface:
		for index := 0; index < stored.NumEmbeddeds(); index++ {
			if !w.valid(stored.EmbeddedType(index)) {
				return false
			}
		}
		return w.methods(stored)
	case *types.Struct:
		for index := 0; index < stored.NumFields(); index++ {
			if !w.valid(stored.Field(index).Type()) {
				return false
			}
		}
		return true
	case *types.Slice:
		return w.valid(stored.Elem())
	case *types.Pointer:
		return w.valid(stored.Elem())
	case *types.Chan:
		return w.valid(stored.Elem())
	case *types.Array:
		return w.valid(stored.Elem())
	case *types.Map:
		return w.valid(stored.Key()) && w.valid(stored.Elem())
	default:
		// A basic type other than Invalid — rejected above — and any other
		// shape the rules never walk owe no further structure.
		return true
	}
}

// methods walks one interface's method set: every method signature owes its
// parameters and results the same structural walk.
func (w *descriptorWalk) methods(stored *types.Interface) bool {
	methods := types.NewMethodSet(stored)
	for index := 0; index < methods.Len(); index++ {
		method := methods.At(index).Obj()
		if method == nil || !w.valid(method.Type()) {
			return false
		}
	}
	return true
}

// channelNarrowing reports whether one channel type legally narrows to another.
// Go copies the same reference and only restricts its direction, so a return of
// one still copies one fixed-size descriptor and traverses nothing. The
// original type must be assignable to the declared type, both underlying forms
// must be channels, the original must be bidirectional and the declared type
// send-only or receive-only, and the element types must be identical and valid.
// Widening, a direction change that is not a narrowing, and two different
// defined types do not narrow. The identical-type paths never reach this test.
func channelNarrowing(original, declared types.Type) bool {
	if original == nil || declared == nil {
		return false
	}
	original, declared = types.Unalias(original), types.Unalias(declared)
	if !types.AssignableTo(original, declared) {
		return false
	}
	source, ok := underlyingOf(original).(*types.Chan)
	if !ok || source.Dir() != types.SendRecv {
		return false
	}
	target, ok := underlyingOf(declared).(*types.Chan)
	if !ok || target.Dir() == types.SendRecv {
		return false
	}
	if !validDescriptorComponent(source.Elem()) || !types.Identical(source.Elem(), target.Elem()) {
		return false
	}
	if _, defined := original.(*types.Named); defined {
		if _, alsoDefined := declared.(*types.Named); alsoDefined {
			return false
		}
	}
	return true
}

// channelNarrowClause states the one change a narrowed result makes: the
// direction of the copied channel reference. It claims no identity with the
// declared type and no safety, nonblocking operation or storage.
const channelNarrowClause = "the returned channel legally narrows its direction to the declared " +
	"result type, which copies the same reference"
