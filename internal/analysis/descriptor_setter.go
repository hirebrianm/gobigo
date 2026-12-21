package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A descriptor setter stores one descriptor parameter into one direct field of
// its receiver. The store copies a fixed-size value — a pointer, a string, a
// slice header, a map handle, a channel or an interface — and traverses none of
// the data behind it, so the body is constant whatever the stored value holds.
// Record the proof on the declaration and on the assignment it covers.
//
// The rule also covers one callback parameter: an existing function value
// stored into one direct field of the same function type. That shape records a
// conditional bound on both targets, because copying a function value is
// assumed constant whatever the value captures, and storing a callback never
// invokes it; see functionCopyAssumption.
//
// The rule also covers one imported pointer form: a parameter whose declared
// type in this file is a pointer to one exported member of an imported package,
// stored into one direct field declared the same way. No import is ever loaded,
// so the member has no type on either side and the match rests on the one
// shared recorded qualifier binding and the exported member name; the bound is
// conditional and claims no resolved type. See recordImportedPointerSetter.
//
// A fluent setter also returns its receiver. See composeFluentSetter.
func (a *analyzer) composeDescriptorSetter(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || declaration.Recv == nil {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	if function.Signature().Results().Len() != 0 {
		return a.composeFluentSetter(declaration, function)
	}
	// The imported pointer form is admitted for the single-assignment shape
	// alone, so the body shape decides whether the parameter may carry the one
	// imported spelling.
	param, receiver, structure, callback, pointer, ok := a.descriptorSetterInputs(declaration, function,
		importedPointerBody(declaration))
	if !ok {
		return classification{}, false
	}
	list := declaration.Body.List
	switch len(list) {
	case 1:
		if assign, ok := list[0].(*ast.AssignStmt); ok {
			if a.descriptorSetterStore(receiver, structure, param, assign) {
				if pointer.binding != nil {
					return a.recordImportedPointerSetter(pointer, assign, structure)
				}
				return a.recordSetter(assign, false, callback), true
			}
			return classification{}, false
		}
		return a.descriptorSetterGuard(list, receiver, structure, param, callback)
	case 2:
		return a.descriptorSetterGuard(list, receiver, structure, param, callback)
	}
	return classification{}, false
}

// importedPointerBody limits the imported form to a named method containing
// just one assignment. The caller has already checked that it returns nothing.
func importedPointerBody(declaration *ast.FuncDecl) bool {
	if declaration.Name.Name == "_" {
		return false
	}
	list := declaration.Body.List
	if len(list) != 1 {
		return false
	}
	_, ok := list[0].(*ast.AssignStmt)
	return ok
}

// descriptorSetterBase matches a named pointer receiver on a checked,
// non-generic local struct and one named parameter — the admission every setter
// shape starts from. The receiver is the method's own signature receiver, and
// the struct is one the checker resolved and accepted; the parameter is the
// method's only parameter.
func (a *analyzer) descriptorSetterBase(declaration *ast.FuncDecl, function *types.Func) (param, receiver *types.Var, structure *types.Struct, ok bool) {
	signature := function.Signature()
	if signature.TypeParams().Len() != 0 || signature.Variadic() ||
		signature.Params().Len() != 1 || signature.Recv() == nil {
		return nil, nil, nil, false
	}
	receiver = signature.Recv()
	if receiver.Name() == "" || receiver.Name() == "_" {
		return nil, nil, nil, false
	}
	if !a.fixedCostReceiver(declaration, function) {
		return nil, nil, nil, false
	}
	if _, isPointer := types.Unalias(receiver.Type()).(*types.Pointer); !isPointer {
		return nil, nil, nil, false
	}
	named := receiverNamedType(receiver.Type())
	if named == nil {
		return nil, nil, nil, false
	}
	structure, isStruct := underlyingOf(named).(*types.Struct)
	if !isStruct || a.evidence.brokenStructs[structure] {
		return nil, nil, nil, false
	}
	param = signature.Params().At(0)
	if param.Name() == "" || param.Name() == "_" {
		return nil, nil, nil, false
	}
	return param, receiver, structure, true
}

// descriptorSetterInputs admits one setter parameter form on the base
// admission. Both setter shapes take descriptors or callbacks. Only the fluent
// shape takes fixed-width scalars, leaving zero-result scalar setters to
// ordinary assignment analysis.
//
// The imported pointer form is a separate admission for the single-assignment
// shape alone, and only where allowImported says the caller has already proved
// that shape: the parameter may then be the one pointer spelling the imported
// form matches, whose element no unloaded import resolves. validDescriptorType
// is unchanged. The returned element reports the imported match and its zero
// value reports no imported form; the local and callback forms never carry one.
//
// The imported callback form is not admitted here: it is proved separately for
// the fluent shape alone. See composeImportedCallbackFluent.
func (a *analyzer) descriptorSetterInputs(declaration *ast.FuncDecl, function *types.Func, allowImported bool) (param, receiver *types.Var, structure *types.Struct, callback bool, pointer atomicStoreElement, ok bool) {
	param, receiver, structure, ok = a.descriptorSetterBase(declaration, function)
	if !ok {
		return nil, nil, nil, false, atomicStoreElement{}, false
	}
	signature := function.Signature()
	switch {
	case validDescriptorType(param.Type()):
		return param, receiver, structure, false, atomicStoreElement{}, true
	case callbackSignatureOf(param):
		return param, receiver, structure, true, atomicStoreElement{}, true
	case allowImported:
		// The imported form cannot collide with the scalar case below:
		// allowImported says the caller has proved the single-assignment shape,
		// which a zero-result declaration reaches and the fluent shape never
		// admits, and the scalar case needs one result.
		if element, ok := a.importedPointerElement(declaration, param); ok {
			return param, receiver, structure, false, element, true
		}
	case signature.Results().Len() == 1 && isFixedWidthScalar(param.Type()):
		return param, receiver, structure, false, atomicStoreElement{}, true
	}
	return nil, nil, nil, false, atomicStoreElement{}, false
}

// importedPointerElement matches the imported pointer form on the parameter
// side: the parameter's declared type in this file is spelled exactly one star
// over one simple selector, whose qualifier the checker recorded as the package
// binding of an unambiguously imported package and whose member is exported.
// The unloaded import leaves the member with no type on either side, so the
// spelling and the recorded binding are the whole match and no type is read or
// compared: two invalid checker components are never read as evidence of one
// type. A pointer alias, a named pointer type, a local element, an unexported
// member, a generic index and a conflicting or duplicated import all refuse.
func (a *analyzer) importedPointerElement(declaration *ast.FuncDecl, param *types.Var) (atomicStoreElement, bool) {
	if declaration.Type.Params == nil {
		return atomicStoreElement{}, false
	}
	for _, field := range declaration.Type.Params.List {
		candidate, ok := a.searchParameter(field)
		if !ok || candidate != param {
			continue
		}
		selector, ok := starOperand(field.Type)
		if !ok {
			return atomicStoreElement{}, false
		}
		return a.atomicStoreImportedElement(selector)
	}
	return atomicStoreElement{}, false
}

// starOperand reads the one simple selector a type spelled as a pointer names,
// refusing every other spelling: the star must be there and its operand must
// be a selector — not an identifier, a parenthesized type, an index or any
// other form.
func starOperand(expr ast.Expr) (*ast.SelectorExpr, bool) {
	star, ok := expr.(*ast.StarExpr)
	if !ok || star.X == nil {
		return nil, false
	}
	selector, ok := star.X.(*ast.SelectorExpr)
	return selector, ok
}

// functionCopyAssumption qualifies the cost of storing an existing function
// value. The rule proves the store copies a value and performs no other work,
// but what the copy itself costs is not visible here: nothing in this file
// shows what a function value's representation holds, and nothing runs the
// callback. The assumption is that copying an already-created value is constant
// whatever data it captures; it never claims what that representation is.
const functionCopyAssumption = "copying an already-created function value costs constant time independent of the " +
	"data the value captures, which this analysis assumes and cannot verify"

// callbackSignatureOf reports whether a parameter type is a function type —
// named, anonymous or an alias — whose signature the callback setter covers:
// not variadic, without a receiver or type parameters, with every parameter
// and result a resolved fixed-width scalar or descriptor, and with no name
// repeated across the parameters and results. The check reads the checker's
// own signature, never the spelling of the parameter's type, so a named type,
// an anonymous function type and an alias of either all read as what they
// denote. A defined generic type is refused: a type parameter or type
// argument leaves the signature it denotes unsettled, while an alias reads
// as the concrete signature it resolves to. A repeated name is refused for
// the same reason: the checker recovers a signature for a duplicate anyway,
// but the declaration is invalid Go, so the recovered signature is not one
// the rule covers. The names are checked on both sides of a store — the
// parameter and the destination field — because types.Identical ignores
// names. Blanks repeat freely.
func callbackSignatureOf(param *types.Var) bool {
	if named, ok := types.Unalias(param.Type()).(*types.Named); ok &&
		(named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0) {
		return false
	}
	signature, ok := underlyingOf(param.Type()).(*types.Signature)
	if !ok || signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Recv() != nil {
		return false
	}
	seen := make(map[string]bool)
	for _, tuple := range [2]*types.Tuple{signature.Params(), signature.Results()} {
		for index := 0; index < tuple.Len(); index++ {
			variable := tuple.At(index)
			if !validCallbackComponent(variable.Type()) {
				return false
			}
			name := variable.Name()
			if name == "" || name == "_" {
				continue
			}
			if seen[name] {
				return false
			}
			seen[name] = true
		}
	}
	return true
}

// validCallbackComponent reports whether one callback parameter or result type
// is a resolved fixed-width scalar or descriptor. A type the checker left
// unresolved, or one it recovered as invalid, is refused: the signature the
// rule covers states the width of its own components, and a component the
// checker could not resolve has none.
func validCallbackComponent(typ types.Type) bool {
	if typ == nil || types.Unalias(typ) == types.Typ[types.Invalid] {
		return false
	}
	return validDescriptorValue(typ)
}

// descriptorSetterGuard proves one of the two nil-guarded shapes: the
// assignment guarded by a positive test, "if c != nil { assign }", or the
// assignment that follows an early exit, "if c == nil { bare return }". Both
// test the exact parameter against the predeclared nil, with nil on either
// side. For a descriptor parameter the checker's own nil comparison must accept
// the test; a callback parameter is outside the general nil rule, so its test
// is proved on its own terms (callbackNilTest) and the general rule stays
// unchanged. The proof is conditional: it rests on nil retaining its
// predeclared meaning, which this file alone cannot state. A guard with an
// initializer, an else arm, a wrong comparison direction, or any other
// statement in the body is refused.
func (a *analyzer) descriptorSetterGuard(list []ast.Stmt, receiver *types.Var, structure *types.Struct, param *types.Var, callback bool) (classification, bool) {
	branch, ok := list[0].(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil ||
		branch.Body == nil || len(branch.Body.List) != 1 {
		return classification{}, false
	}
	binary, ok := branch.Cond.(*ast.BinaryExpr)
	if !ok {
		return classification{}, false
	}
	tested, ok := a.nilTestOperand(binary)
	if !ok || a.objectOf(ast.Unparen(tested)) != param {
		return classification{}, false
	}
	if callback {
		if !a.callbackNilTest(binary) {
			return classification{}, false
		}
	} else if !nilComparable(param.Type()) {
		return classification{}, false
	} else if _, ok := a.classifyNilCompare(binary); !ok {
		return classification{}, false
	}
	if binary.Op == token.NEQ {
		// The assignment is the guarded statement, and nothing may follow it.
		if len(list) != 1 {
			return classification{}, false
		}
		if assign, ok := branch.Body.List[0].(*ast.AssignStmt); ok &&
			a.descriptorSetterStore(receiver, structure, param, assign) {
			return a.recordSetter(assign, true, callback), true
		}
		return classification{}, false
	}
	// An equal-to-nil test must exit bare; the assignment runs on the
	// fall-through path.
	exit, _ := branch.Body.List[0].(*ast.ReturnStmt)
	if exit == nil || len(exit.Results) != 0 {
		return classification{}, false
	}
	if len(list) != 2 {
		return classification{}, false
	}
	assign, ok := list[1].(*ast.AssignStmt)
	if !ok || !a.descriptorSetterStore(receiver, structure, param, assign) {
		return classification{}, false
	}
	return a.recordSetter(assign, true, callback), true
}

// callbackNilTest proves one nil test on a callback parameter, for the guarded
// setter shape alone. The caller has already proved exactly one operand is the
// predeclared nil and the other is the parameter itself; what remains is what
// the general nil rule also requires of the comparison it reads: a resolved
// boolean result, and no diagnostic the checker reported inside the comparison.
// Function comparisons stay outside the general nil rule — a standalone nil
// test on a callback keeps the result the rules always gave it — and this test
// accepts the comparison only where the guarded shape has already proved the
// operand is the callback parameter.
func (a *analyzer) callbackNilTest(binary *ast.BinaryExpr) bool {
	if !isBooleanType(a.evidence.typeOf(binary)) {
		return false
	}
	if discovered := a.nodes[binary]; discovered != nil && a.unsound(discovered) {
		return false
	}
	return true
}

// descriptorSetterStore proves one assignment writes the parameter itself into
// one direct field of the receiver's struct. The destination is the receiver
// object's own field at the selector's single index, the source is the
// parameter object itself, and the two agree on one type: no promotion, no
// nested field, no dereference, no call, no conversion, no boxing, no channel
// narrowing, and no compound or extra operation is admitted. A direct selection
// through a pointer receiver is validated by the receiver object, the pointer
// element type and the direct field, not by a blanket !Indirect.
func (a *analyzer) descriptorSetterStore(receiver *types.Var, structure *types.Struct, param *types.Var, assign *ast.AssignStmt) bool {
	if assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	selector, ok := assign.Lhs[0].(*ast.SelectorExpr)
	if !ok {
		return false
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok || a.objectOf(base) != receiver {
		return false
	}
	selection := a.evidence.selections[selector]
	if selection == nil || selection.Kind() != types.FieldVal || len(selection.Index()) != 1 {
		return false
	}
	index := selection.Index()[0]
	field, ok := selection.Obj().(*types.Var)
	if !ok || field == nil || !field.IsField() ||
		index < 0 || index >= structure.NumFields() ||
		structure.Field(index) != field {
		return false
	}
	if !types.Identical(types.Unalias(field.Type()), types.Unalias(param.Type())) {
		return false
	}
	// types.Identical ignores parameter and result names, even the names the
	// checker recovered after an illegal duplicate. A function-typed
	// destination must therefore pass the same callbackSignatureOf check as
	// the parameter, so a signature the rule refuses cannot enter through
	// the field.
	if _, ok := underlyingOf(field.Type()).(*types.Signature); ok && !callbackSignatureOf(field) {
		return false
	}
	return a.objectOf(ast.Unparen(assign.Rhs[0])) == param
}

// recordImportedPointerSetter proves the field side of the imported pointer
// form and records both targets. The store proof has already established that
// the assignment writes the parameter itself into one direct field of the
// receiver at the checker's own field index; what remains is that the field's
// own declaration in this file spells the same one exported member behind the
// same one recorded package binding as the parameter's declared type. The bound
// is conditional on both targets: the unloaded import leaves the member with no
// type on either side, so the model assumes the member is a valid type and the
// assignment is well typed, and claims no resolved type and no atomic
// operation.
func (a *analyzer) recordImportedPointerSetter(pointer atomicStoreElement, assign *ast.AssignStmt,
	structure *types.Struct) (classification, bool) {
	selector, ok := assign.Lhs[0].(*ast.SelectorExpr)
	if !ok {
		return classification{}, false
	}
	field, declared, ok := a.directAtomicFieldObject(selector, structure)
	if !ok {
		return classification{}, false
	}
	spell, ok := starOperand(declared.Type)
	if !ok {
		return classification{}, false
	}
	if !a.atomicImportedFieldElement(spell, pointer) {
		return classification{}, false
	}
	// The bound is import-dependent, so the report records the modeled operation
	// only now that the whole proof holds. Each target gets its own assumption
	// slice, so nothing is shared between the declaration and the assignment.
	a.modeledOperation = true
	match := importedPointerField{name: field.Name(), member: pointer.member, path: pointer.path}
	a.statements[assign] = conditionalConstant(importedPointerAssignmentEvidence(match),
		[]string{importedPointerAssumption}, importedPointerAssignmentReason)
	return conditionalConstant(importedPointerDeclarationEvidence(match),
		[]string{importedPointerAssumption}, importedPointerDeclarationReason), true
}

// importedPointerField is the one match the imported pointer setter form reads:
// the field's own name and the exported member both sides spell, with the path
// of the package the one shared qualifier binding names. The unloaded import
// leaves the member with no resolvable type on either side, so the match rests
// on the binding identity and the member name alone.
type importedPointerField struct {
	name   string
	member string
	path   string
}

// importedPointerAssumption states what the one unloaded import forces: the
// member has no resolvable type on either side, so the model assumes the member
// is a valid type and the assignment is well typed, and claims no resolved type
// for the member. It never claims an atomic operation, which the shape does not
// perform.
const importedPointerAssumption = "the import of the pointer's package was not loaded, so the model assumes " +
	"the exported member is a valid type and the assignment is well typed, and claims no resolved type for the " +
	"member"

// importedPointerDeclarationEvidence states the declaration's facts: the shape,
// the destination, and the one match both sides share. The match entry states
// what was checked — the one shared recorded qualifier binding and the exported
// member name — and never claims a resolved type, which the unloaded import
// leaves unestablished.
func importedPointerDeclarationEvidence(pointer importedPointerField) []string {
	return []string{
		"the entire body is one assignment and performs no other work",
		"the receiver is a pointer to a non-generic struct this package declares, " +
			"so the method works through one fixed-size pointer",
		"the destination is one direct field of that struct at a fixed offset",
		"the field " + pointer.name + " is declared in this file as a pointer to " + pointer.member +
			", the one exported member of the package this file imports under the import path " + pointer.path,
		"the parameter points to the same one exported member, matched by the one shared recorded qualifier " +
			"binding and the exported member name rather than by a resolved type",
		"the store copies one fixed-size pointer and follows nothing the pointer refers to",
	}
}

// importedPointerAssignmentEvidence states the assignment's own facts: the one
// store it performs, the direct field it writes and the one match it rests on.
func importedPointerAssignmentEvidence(pointer importedPointerField) []string {
	return []string{
		"the entire body is this one assignment and performs no other work",
		"the destination is one direct field of the receiver at a fixed offset, and the field is the " +
			"checker's own object, so no promoted, nested or foreign field is written",
		"the parameter and the field declare the same one exported member " + pointer.member + " of the package " +
			"this file imports under the import path " + pointer.path + ", matched by the one shared recorded " +
			"qualifier binding and the exported member name rather than by a resolved type",
		"the store copies one fixed-size pointer and follows nothing the pointer refers to",
	}
}

const importedPointerDeclarationReason = "the method stores one pointer to an exported member of an imported " +
	"package into one direct field of its receiver in a single assignment, so each invocation takes Θ(1) under " +
	"the conditional imported pointer setter model"

const importedPointerAssignmentReason = "the statement stores one pointer to an exported member of an imported " +
	"package into the receiver's own direct field and performs no other work"

// composeImportedCallbackFluent proves the one fluent shape the ordinary
// admission refuses: the parameter's declared type in this file is exactly a
// zero-parameter function returning one exported member of an imported package,
// stored into one direct field declared the same way, with the receiver
// returned. No import is ever loaded, so the member has no type on either side
// and the two function types are never equated: the match rests on the one
// shared recorded qualifier binding and the exported member name, exactly as
// the imported pointer setter form does. The store copies an existing function
// value and never invokes it, and no resolved type is claimed for the member.
// callbackSignatureOf stays untouched, so a signature with an unresolved
// component never enters the ordinary callback shape, and the zero-result and
// guarded setter forms never admit this form.
func (a *analyzer) composeImportedCallbackFluent(declaration *ast.FuncDecl, function *types.Func) (classification, bool) {
	if declaration.Name.Name == "_" {
		return classification{}, false
	}
	param, receiver, structure, ok := a.descriptorSetterBase(declaration, function)
	if !ok {
		return classification{}, false
	}
	// The fluent shape returns one unnamed result of the receiver pointer type;
	// any other result shape says nothing about returning this receiver.
	signature := function.Signature()
	results := declaration.Type.Results
	if signature.Results().Len() != 1 || results == nil ||
		len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return classification{}, false
	}
	if !types.Identical(types.Unalias(signature.Results().At(0).Type()), types.Unalias(receiver.Type())) {
		return classification{}, false
	}
	list := declaration.Body.List
	if len(list) != 2 {
		return classification{}, false
	}
	assign, ok := list[0].(*ast.AssignStmt)
	if !ok {
		return classification{}, false
	}
	closing, ok := list[1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	// The returned expression must denote the receiver itself. Another variable
	// of the same pointer type, a conversion of the receiver and a boxed value
	// each denote something else, so none of them says what this proof reads.
	if a.objectOf(ast.Unparen(closing.Results[0])) != receiver {
		return classification{}, false
	}
	element, ok := a.importedCallbackElement(declaration, param)
	if !ok {
		return classification{}, false
	}
	// The store proof reads the one direct-field lookup and hands its field
	// object and the declaration's own spelling to the recording, so the field
	// is never looked up twice and nothing is recorded before the lookup holds.
	field, declared, ok := a.importedCallbackStore(receiver, structure, param, assign)
	if !ok {
		return classification{}, false
	}
	return a.recordImportedCallbackSetter(element, field, declared, assign, closing)
}

// importedCallbackElement matches the imported callback form on the parameter
// side: the parameter's declared type in this file is spelled exactly a
// zero-parameter function whose one unnamed result is a simple selector, whose
// qualifier the checker recorded as the package binding of an unambiguously
// imported package and whose member is exported. The unloaded import leaves
// the member with no type on either side, so the spelling and the recorded
// binding are the whole match and no type is read or compared. A named callback
// type, an alias, a parenthesized spelling, a callback with parameters or a
// named result, an unexported member, a generic index and a conflicting or
// duplicated import all refuse.
func (a *analyzer) importedCallbackElement(declaration *ast.FuncDecl, param *types.Var) (atomicStoreElement, bool) {
	if declaration.Type.Params == nil {
		return atomicStoreElement{}, false
	}
	for _, field := range declaration.Type.Params.List {
		candidate, ok := a.searchParameter(field)
		if !ok || candidate != param {
			continue
		}
		selector, ok := importedCallbackResult(field.Type)
		if !ok {
			return atomicStoreElement{}, false
		}
		return a.atomicStoreImportedElement(selector)
	}
	return atomicStoreElement{}, false
}

// importedCallbackResult reads the one result member a callback spelling names:
// the type must be an explicit function type with no parameters and exactly one
// unnamed result, and the result must be a simple selector — not an identifier,
// a pointer, a parenthesized type, an index or any other form. Both sides of
// the imported callback form are read this way from this file's own
// declaration; the unresolved member it names has no checker type to compare.
func importedCallbackResult(expr ast.Expr) (*ast.SelectorExpr, bool) {
	funcType, ok := expr.(*ast.FuncType)
	if !ok || (funcType.Params != nil && len(funcType.Params.List) != 0) {
		return nil, false
	}
	if funcType.Results == nil || len(funcType.Results.List) != 1 {
		return nil, false
	}
	result := funcType.Results.List[0]
	if len(result.Names) != 0 {
		return nil, false
	}
	selector, ok := result.Type.(*ast.SelectorExpr)
	return selector, ok
}

// importedCallbackStore proves one assignment writes the parameter itself into
// one direct field of the receiver's struct: the destination is the receiver
// object's own field at the checker's own field index, and the source is the
// parameter object itself. The two declared types are never compared — an
// unloaded import leaves the callback's result member unresolved on both sides
// — so the assignment's well-typedness is assumed under the import assumption,
// never established here. No promotion, no nested field, no dereference, no
// call, no conversion, and no compound or extra operation is admitted. The one
// successful direct-field lookup is returned with the spelling of the field's
// own declaration, so the recording reads it once and never looks the field up
// again.
func (a *analyzer) importedCallbackStore(receiver *types.Var, structure *types.Struct, param *types.Var,
	assign *ast.AssignStmt) (field *types.Var, declared *ast.Field, ok bool) {
	if assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, nil, false
	}
	selector, ok := assign.Lhs[0].(*ast.SelectorExpr)
	if !ok {
		return nil, nil, false
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok || a.objectOf(base) != receiver {
		return nil, nil, false
	}
	field, declared, ok = a.directAtomicFieldObject(selector, structure)
	if !ok {
		return nil, nil, false
	}
	if a.objectOf(ast.Unparen(assign.Rhs[0])) != param {
		return nil, nil, false
	}
	return field, declared, true
}

// recordImportedCallbackSetter proves the field side of the imported callback
// form and records the targets: the assignment, the receiver return and the
// declaration. The store proof has already established that the assignment
// writes the parameter itself into one direct field of the receiver at the
// checker's own field index, and hands over that field together with the
// spelling of its own declaration; what remains is that that declaration
// spells the same one exported member behind the same one recorded package
// binding as the parameter's declared type. The bound is conditional on both
// targets: the copy of an already-created function value, and the unloaded
// import that leaves the member with no type on either side, so the model
// assumes the member denotes a valid type and the assignment is well typed. No
// resolved type is claimed for the member, and the callback is never invoked.
func (a *analyzer) recordImportedCallbackSetter(pointer atomicStoreElement, field *types.Var, declared *ast.Field,
	assign *ast.AssignStmt, closing *ast.ReturnStmt) (classification, bool) {
	spell, ok := importedCallbackResult(declared.Type)
	if !ok {
		return classification{}, false
	}
	if !a.atomicImportedFieldElement(spell, pointer) {
		return classification{}, false
	}
	// The bound is import-dependent, so the report records the modeled operation
	// only now that the whole proof holds. Each target gets its own assumption
	// slice, so nothing is shared between the declaration and the assignment.
	a.modeledOperation = true
	// The receiver return is established independently of the callback and of
	// the import, exactly as the ordinary fluent shape records it.
	a.statements[closing] = fluentReceiverReturnCost()
	match := importedCallbackField{name: field.Name(), member: pointer.member, path: pointer.path}
	a.statements[assign] = conditionalConstant(importedCallbackAssignmentEvidence(match),
		importedCallbackAssumptions(), importedCallbackAssignmentReason)
	return conditionalConstant(importedCallbackDeclarationEvidence(match),
		importedCallbackAssumptions(), importedCallbackDeclarationReason), true
}

// importedCallbackField is the one match the imported callback form reads: the
// field's own name and the exported member both sides spell, with the path of
// the package the one shared qualifier binding names. The unloaded import
// leaves the member with no resolvable type on either side, so the match rests
// on the binding identity and the member name alone.
type importedCallbackField struct {
	name   string
	member string
	path   string
}

// importedCallbackImportAssumption states what the one unloaded import forces
// on the callback form: the callback result's own package was not loaded, so
// the model assumes the exported member denotes a valid type and the assignment
// is well typed, and claims no resolved type for the member. The pointer rule's
// wording does not fit this shape — its only pointer is the receiver's own,
// which is local — so the import is named for the callback result.
const importedCallbackImportAssumption = "the import of the callback result's package was not loaded, so the model " +
	"assumes the exported member denotes a valid type and the assignment is well typed, and claims no resolved " +
	"type for the member"

// importedCallbackAssumptions returns the one assumption pair the imported
// callback form rests on: the copy of an already-created function value, and
// the unloaded import that leaves the callback's result member unresolved on
// both sides. Each target gets its own slice, so no assumption is shared.
func importedCallbackAssumptions() []string {
	return []string{functionCopyAssumption, importedCallbackImportAssumption}
}

// importedCallbackDeclarationEvidence states the declaration's facts: the
// store, the receiver and the callback copy the callback shape states, the one
// match both sides share, and the receiver return. The match entry states what
// was checked — the one shared recorded qualifier binding and the exported
// member name — and never claims a resolved type, which the unloaded import
// leaves unestablished.
func importedCallbackDeclarationEvidence(callback importedCallbackField) []string {
	return append(setterEvidence("the entire body is one store and one return, and performs no other work", true),
		"the field "+callback.name+" is declared in this file as a zero-parameter function returning "+
			callback.member+", the one exported member of the package this file imports under the import path "+
			callback.path,
		"the callback parameter returns the same one exported member, matched by the one shared recorded "+
			"qualifier binding and the exported member name rather than by a resolved type",
		"the returned expression is the receiver itself, so the return copies one fixed-size pointer "+
			"and does not copy the pointed-to value")
}

// importedCallbackAssignmentEvidence states the assignment's own facts: the one
// store it performs, the direct field it writes and the one match it rests on.
func importedCallbackAssignmentEvidence(callback importedCallbackField) []string {
	return append(callbackAssignmentEvidence(),
		"the parameter's callback and the field declare the same one exported member "+callback.member+" of the "+
			"package this file imports under the import path "+callback.path+", matched by the one shared "+
			"recorded qualifier binding and the exported member name rather than by a resolved type")
}

const importedCallbackDeclarationReason = "the method stores one callback returning an exported member of an " +
	"imported package into one direct field of its receiver, followed by the return of the receiver, so each " +
	"invocation takes Θ(1) under the conditional callback setter model"

const importedCallbackAssignmentReason = "the statement stores one callback returning an exported member of an " +
	"imported package into the receiver's own direct field and performs no other work"

// recordSetter memoizes the store's proof on the assignment and returns the
// declaration's proof for one zero-result setter shape. The descriptor shape
// claims the fixed-size copy it establishes; the callback shape claims only
// the copy it assumes, so its assignment carries the copy assumption alone.
func (a *analyzer) recordSetter(assign *ast.AssignStmt, guarded, callback bool) classification {
	a.recordSetterAssignment(assign, callback)
	if callback {
		return callbackSetterCost(guarded)
	}
	return descriptorSetterCost(guarded)
}

// recordSetterAssignment memoizes the assignment's own proof on the statement.
// Both setter forms share this assignment-only classification. The assignment
// states only the one store it performs, whatever guard the body may carry: no
// nil assumption and no claim about the whole body. The callback shape
// additionally carries the copy assumption, so both targets state that the
// store copies the existing value and never invokes the callback.
func (a *analyzer) recordSetterAssignment(assign *ast.AssignStmt, callback bool) {
	if callback {
		a.statements[assign] = conditionalConstant(callbackAssignmentEvidence(), []string{functionCopyAssumption},
			"one function-value store to one direct field of the receiver")
		return
	}
	a.statements[assign] = constant([]string{
		"on a valid receiver, locating the field uses one pointer to a local struct",
		"the destination is one direct field of that struct at a fixed offset",
		"the store writes one fixed-size descriptor without traversing its contents",
	}, "one fixed-size descriptor write to one direct field of the receiver")
}

// callbackAssignmentEvidence states what the one store performs: the field is
// located through the receiver, and the value stored is copied, never invoked.
func callbackAssignmentEvidence() []string {
	return []string{
		"on a valid receiver, locating the field uses one pointer to a local struct",
		"the destination is one direct field of that struct at a fixed offset",
		"the store copies the existing function value itself and never invokes it",
	}
}

// descriptorSetterCost states the bound and its evidence for one descriptor
// setter shape. The bound covers time on valid inputs.
func descriptorSetterCost(guarded bool) classification {
	evidence := setterEvidence(setterBodyShape(guarded), false)
	if guarded {
		return conditionalConstant(evidence, []string{nilShadowAssumption},
			"nil-guarded store of one descriptor into a direct field of the receiver")
	}
	return constant(evidence, "store of one descriptor into a direct field of the receiver")
}

// callbackSetterCost states the bound and its evidence for one callback setter
// shape. Both targets are conditional: the copy assumption qualifies every
// callback proof, and a guarded shape adds the nil assumption. The bound
// covers time on valid inputs.
func callbackSetterCost(guarded bool) classification {
	assumptions := []string{functionCopyAssumption}
	if guarded {
		assumptions = []string{nilShadowAssumption, functionCopyAssumption}
	}
	reason := "store of one callback into a direct field of the receiver"
	if guarded {
		reason = "nil-guarded store of one callback into a direct field of the receiver"
	}
	return conditionalConstant(setterEvidence(setterBodyShape(guarded), true), assumptions, reason)
}

// setterBodyShape describes the whole body for the zero-result shapes: one
// assignment, or one nil test guarding at most one assignment.
func setterBodyShape(guarded bool) string {
	if guarded {
		return "the entire body is one nil test and at most one assignment, and performs no other work"
	}
	return "the entire body is one assignment and performs no other work"
}

// setterEvidence builds the declaration evidence the descriptor and callback
// shapes share, given the body description: the store, the receiver it stores
// through, and the parameter and copy the store reads. The callback variant's
// last entry separates the proof from a call: the store copies the value, and
// storing a callback never runs it.
func setterEvidence(body string, callback bool) []string {
	source := "the source is the method's own descriptor parameter"
	store := "the store copies one fixed-size descriptor without traversing its contents"
	if callback {
		source = "the source is the method's own callback parameter"
		store = "the store copies the existing function value itself and never invokes it, " +
			"so the data the value captures is not traversed"
	}
	return []string{
		body,
		"the receiver is a pointer to a non-generic struct this package declares, " +
			"so the method works through one fixed-size pointer",
		"the destination is one direct field of that struct at a fixed offset",
		source,
		store,
	}
}

// composeFluentSetter proves the fluent shape: one store of the descriptor,
// callback or fixed-width scalar parameter into one direct field of the
// receiver, followed by one return of that same receiver. The two statements
// are the whole body — no guard, no second store and no other statement — and
// every check runs before anything is recorded, so a shape this rule refuses
// leaves each target exactly where the other rules left it.
//
// One exception is proved separately: a callback parameter whose declared type
// in this file is a zero-parameter function returning one exported member of
// an unloaded import. See composeImportedCallbackFluent.
func (a *analyzer) composeFluentSetter(declaration *ast.FuncDecl, function *types.Func) (classification, bool) {
	// The fluent shape never admits the imported pointer form; the imported
	// callback form is the single exception, and it is proved on its own terms.
	param, receiver, structure, callback, _, ok := a.descriptorSetterInputs(declaration, function, false)
	if !ok {
		return a.composeImportedCallbackFluent(declaration, function)
	}
	// A fluent setter returns one unnamed result of the receiver pointer type;
	// any other result shape says nothing about returning this receiver.
	signature := function.Signature()
	results := declaration.Type.Results
	if signature.Results().Len() != 1 || results == nil ||
		len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return classification{}, false
	}
	if !types.Identical(types.Unalias(signature.Results().At(0).Type()), types.Unalias(receiver.Type())) {
		return classification{}, false
	}
	list := declaration.Body.List
	if len(list) != 2 {
		return classification{}, false
	}
	assign, ok := list[0].(*ast.AssignStmt)
	if !ok || !a.descriptorSetterStore(receiver, structure, param, assign) {
		return classification{}, false
	}
	closing, ok := list[1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	// The returned expression must denote the receiver itself. Another variable
	// of the same pointer type, a conversion of the receiver and a boxed value
	// each denote something else, so none of them says what this proof reads.
	if a.objectOf(ast.Unparen(closing.Results[0])) != receiver {
		return classification{}, false
	}
	// Keep the ordinary scalar store proof and check it before recording the return.
	scalar := !callback && isFixedWidthScalar(param.Type())
	if scalar {
		class := a.classifyStatement(assign)
		if !constantCost(class.bound) || class.bound.Certainty != CertaintyEstablished {
			return classification{}, false
		}
	}
	return a.recordFluentSetter(assign, closing, callback, scalar), true
}

// Each statement carries its own cost. Only the declaration covers both.
// classifyStatement already recorded the scalar assignment.
func (a *analyzer) recordFluentSetter(assign *ast.AssignStmt, closing *ast.ReturnStmt, callback, scalar bool) classification {
	a.statements[closing] = fluentReceiverReturnCost()
	if scalar {
		return scalarFluentSetterCost()
	}
	a.recordSetterAssignment(assign, callback)
	return fluentSetterCost(callback)
}

// fluentReceiverReturnCost states what returning the receiver performs: one
// fixed-size pointer copied out. Nothing is read through it and nothing is
// built, so the copy is the whole of the statement whatever the receiver holds.
func fluentReceiverReturnCost() classification {
	return constant([]string{
		"the returned expression is the receiver itself, so nothing is read through it or built",
		"the result is one fixed-size pointer, so the return copies one pointer and not the pointed-to value",
	}, "return of the receiver pointer")
}

// Copying the pointer adds constant work and no extra assumptions.
func fluentSetterCost(callback bool) classification {
	reason := "store of one descriptor into a direct field of the receiver and return of the receiver"
	if callback {
		reason = "store of one callback into a direct field of the receiver and return of the receiver"
		return conditionalConstant(fluentSetterEvidence(callback), []string{functionCopyAssumption}, reason)
	}
	return constant(fluentSetterEvidence(callback), reason)
}

func fluentSetterEvidence(callback bool) []string {
	return append(setterEvidence("the entire body is one store and one return, and performs no other work", callback),
		"the returned expression is the receiver itself, so the return copies one fixed-size pointer "+
			"and does not copy the pointed-to value")
}

func scalarFluentSetterCost() classification {
	return constant(scalarFluentSetterEvidence(),
		"store of one fixed-width scalar into a direct field of the receiver and return of the receiver")
}

func scalarFluentSetterEvidence() []string {
	return []string{
		"the entire body is one store and one return, and performs no other work",
		"the receiver is a pointer to a non-generic struct this package declares, " +
			"so the method works through one fixed-size pointer",
		"the destination is one direct field of that struct at a fixed offset",
		"the source is the method's own fixed-width scalar parameter",
		"the store copies one fixed-width scalar value, and a scalar's width is fixed by its type " +
			"rather than by the value",
		"the returned expression is the receiver itself, so the return copies one fixed-size pointer " +
			"and does not copy the pointed-to value",
	}
}
