package analysis

import (
	"go/ast"
	"go/types"
)

// For return c.y.Load(), go/types identifies the direct field c.y even
// when the unloaded import leaves its type and Load unresolved. Match
// the field definition and its import binding before assuming a signature.

const atomicPath = "sync/atomic"

func atomicLoadResult(name string) (*types.Basic, bool) {
	switch name {
	case "Bool":
		return types.Typ[types.Bool], true
	case "Int32":
		return types.Typ[types.Int32], true
	case "Int64":
		return types.Typ[types.Int64], true
	case "Uint32":
		return types.Typ[types.Uint32], true
	case "Uint64":
		return types.Typ[types.Uint64], true
	case "Uintptr":
		return types.Typ[types.Uintptr], true
	default:
		return nil, false
	}
}

// A blank name provides no callable binding. The method must do exactly
// one load and return its result.
func (a *analyzer) composeAtomicLoad(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Name.Name == "_" ||
		!a.bindsAtomicImport || declaration.Type.TypeParams != nil || declaration.Recv == nil ||
		len(declaration.Recv.List) != 1 {
		return classification{}, false
	}
	if params := declaration.Type.Params; params != nil && len(params.List) != 0 {
		return classification{}, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return classification{}, false
	}
	receiver, structure, ok := a.atomicReceiver(declaration)
	if !ok {
		return classification{}, false
	}
	closing, call, selector, ok := atomicLoadBody(declaration.Body)
	if !ok {
		return classification{}, false
	}
	field, ok := selector.X.(*ast.SelectorExpr)
	if !ok || a.objectOf(field.X) != receiver {
		return classification{}, false
	}
	if _, ok := results.List[0].Type.(*ast.StarExpr); ok {
		// The pointer form reads its element off the result, so the proof is the
		// store rule's element match against that result rather than against a
		// parameter.
		return a.composeAtomicPointerLoad(declaration, structure, closing, call, field, results.List[0].Type)
	}
	loaded, ok := a.atomicFieldLoad(field, structure, results.List[0].Type)
	if !ok {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	a.modeledOperation = true
	// Each target gets its own classification, so no evidence slice, assumption
	// slice or reason is shared between the declaration, the return and the call.
	// The walk visits the return and the call after the declaration, so both memos
	// are written here.
	a.expressions[call] = conditionalConstant(
		atomicLoadCallEvidence(declaration.Name.Name, loaded),
		[]string{atomicLoadAssumption},
		atomicLoadCallReason(loaded))
	a.statements[closing] = conditionalConstant(
		atomicLoadReturnEvidence(loaded),
		[]string{atomicLoadAssumption},
		atomicLoadReturnReason)
	return conditionalConstant(
		atomicLoadDeclarationEvidence(declaration.Name.Name, loaded),
		[]string{atomicLoadAssumption},
		atomicLoadDeclarationReason), true
}

// The pointer form of the load rule: one unnamed pointer result whose pointee is the
// element the field's atomic type names. It reuses the receiver, body and direct
// field proofs of the scalar form and the store rule's element match, reading the
// element off the result instead of a parameter.
func (a *analyzer) composeAtomicPointerLoad(declaration *ast.FuncDecl, structure *types.Struct,
	closing *ast.ReturnStmt, call *ast.CallExpr, field *ast.SelectorExpr, result ast.Expr) (classification, bool) {
	element, ok := a.atomicPointerElement(result)
	if !ok {
		return classification{}, false
	}
	pointer, ok := a.atomicPointerField(field, structure, element)
	if !ok {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	a.modeledOperation = true
	// Each target gets its own classification, so no evidence slice, assumption
	// slice or reason is shared between the declaration, the return and the call.
	// The walk visits the return and the call after the declaration, so both memos
	// are written here.
	a.expressions[call] = conditionalConstant(
		atomicPointerLoadCallEvidence(declaration.Name.Name, pointer),
		atomicPointerLoadAssumptions(pointer),
		atomicPointerLoadCallReason(pointer))
	a.statements[closing] = conditionalConstant(
		atomicPointerLoadReturnEvidence(pointer),
		atomicPointerLoadAssumptions(pointer),
		atomicPointerLoadReturnReason)
	return conditionalConstant(
		atomicPointerLoadDeclarationEvidence(declaration.Name.Name, pointer),
		atomicPointerLoadAssumptions(pointer),
		atomicPointerLoadDeclarationReason), true
}

// Require a pointer to a local non-generic struct with a valid declaration.
func (a *analyzer) atomicReceiver(declaration *ast.FuncDecl) (*types.Var, *types.Struct, bool) {
	if len(declaration.Recv.List[0].Names) != 1 || declaration.Recv.List[0].Names[0].Name == "_" {
		return nil, nil, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || function == nil || !a.fixedCostReceiver(declaration, function) {
		return nil, nil, false
	}
	receiver := types.Unalias(a.evidence.typeOf(declaration.Recv.List[0].Type))
	if receiver == nil {
		return nil, nil, false
	}
	if _, ok := receiver.(*types.Pointer); !ok {
		return nil, nil, false
	}
	named := receiverNamedType(receiver)
	if named == nil {
		return nil, nil, false
	}
	structure, ok := named.Underlying().(*types.Struct)
	if !ok || a.evidence.brokenStructs[structure] {
		return nil, nil, false
	}
	variable, ok := a.evidence.defs[declaration.Recv.List[0].Names[0]].(*types.Var)
	if !ok || variable == nil {
		return nil, nil, false
	}
	return variable, structure, true
}

// atomicLoadBody requires the whole body to be one return of one zero-argument
// Load call, and returns the three nodes the report and the memos name.
func atomicLoadBody(body *ast.BlockStmt) (*ast.ReturnStmt, *ast.CallExpr, *ast.SelectorExpr, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, nil, nil, false
	}
	closing, ok := body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil, nil, nil, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 0 {
		return nil, nil, nil, false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Load" {
		return nil, nil, nil, false
	}
	return closing, call, selector, true
}

// Use the selected object's name even if the field declaration groups several names.
type atomicLoadField struct {
	name   string
	atomic string
	result *types.Basic
}

// Match a direct field by identity, then check its declared type in this file.
func (a *analyzer) atomicFieldLoad(selection *ast.SelectorExpr, structure *types.Struct,
	resultType ast.Expr) (atomicLoadField, bool) {
	field, ok := a.directAtomicField(selection, structure)
	if !ok {
		return atomicLoadField{}, false
	}
	if !a.isPredeclared(resultType, field.result) {
		return atomicLoadField{}, false
	}
	return field, true
}

// Match one selection against the checker's own field object, then read the atomic
// type this file declares for it behind a qualifier bound to sync/atomic.
func (a *analyzer) directAtomicField(selection *ast.SelectorExpr,
	structure *types.Struct) (atomicLoadField, bool) {
	field, declared, ok := a.directAtomicFieldObject(selection, structure)
	if !ok {
		return atomicLoadField{}, false
	}
	typ, ok := declared.Type.(*ast.SelectorExpr)
	if !ok {
		return atomicLoadField{}, false
	}
	qualifier, ok := typ.X.(*ast.Ident)
	if !ok || !a.atomicQualifier(qualifier) {
		return atomicLoadField{}, false
	}
	result, modeled := atomicLoadResult(typ.Sel.Name)
	if !modeled {
		return atomicLoadField{}, false
	}
	return atomicLoadField{name: field.Name(), atomic: typ.Sel.Name, result: result}, true
}

// directAtomicFieldObject matches one selection against the checker's own field
// object at the checker's own field index and returns that field together with the
// declaration this file spells for it. The load, increment and store rules read this
// one match, so all three agree on the object, the file and the index. A promoted
// field has a longer index path, an embedded field declares no name of its own here,
// and a field of another file is never indexed, so each of those misses.
func (a *analyzer) directAtomicFieldObject(selection *ast.SelectorExpr,
	structure *types.Struct) (*types.Var, *ast.Field, bool) {
	recorded := a.evidence.selections[selection]
	if recorded == nil || recorded.Kind() != types.FieldVal || len(recorded.Index()) != 1 {
		return nil, nil, false
	}
	index := recorded.Index()[0]
	field, ok := recorded.Obj().(*types.Var)
	if !ok || field == nil || !field.IsField() ||
		index < 0 || index >= structure.NumFields() ||
		structure.Field(index) != field {
		return nil, nil, false
	}
	declared, ok := a.atomicFields[field]
	if !ok {
		return nil, nil, false
	}
	return field, declared, true
}

func (a *analyzer) atomicQualifier(qualifier *ast.Ident) bool {
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	return ok && binding.Imported() != nil && binding.Imported().Path() == atomicPath
}

const atomicLoadAssumption = "the import of sync/atomic was not loaded, so the model assumes the standard " +
	"zero-argument Load signature of the field's atomic type returning its matching predeclared type, a valid " +
	"receiver and fixed Θ(1) work per load, and claims no latency and no synchronization guarantee"

func atomicLoadDeclarationEvidence(caller string, field atomicLoadField) []string {
	return []string{
		"the declaration of " + caller + " is a non-generic method with one pointer receiver on a local struct " +
			"this file declares, no parameters and one unnamed " + field.result.Name() + " result",
		"the receiver is a pointer to the local non-generic named struct, resolved by the checker to the method's " +
			"own signature receiver",
		"the entire body is this one return of the Load method of the field's atomic type, on one direct named " +
			"field of that struct at the checker's own field index",
		"the field " + field.name + " is declared in this file as " + atomicPath + "." +
			field.atomic + " behind the qualifier this file imports as " + atomicPath,
		"the result type " + field.result.Name() + " is the predeclared type the Load method of " +
			atomicPath + "." + field.atomic + " returns",
	}
}

func atomicLoadReturnEvidence(field atomicLoadField) []string {
	return []string{
		"the entire body is this one return and performs no other work",
		"the returned call is the Load method of the receiver's direct named field " +
			field.name + ", at the checker's own field index",
		"the receiver and the field are the checker's own objects, so no promoted, nested or foreign field is " +
			"read",
		"the return hands back the one value the load reads and performs no further work",
	}
}

func atomicLoadCallEvidence(caller string, field atomicLoadField) []string {
	return []string{
		"the checker bound the qualifier of the field's declared type to the package this file imports as " +
			atomicPath,
		"the selection names " + field.name + " at the receiver's own field index, and its " +
			"object is the field definition this file declares as " + atomicPath + "." + field.atomic,
		"given a valid receiver, the atomic field is at a fixed offset and its Load method " +
			"returns one fixed-size scalar",
		"the call is Load with no arguments and no ellipsis, the one form the model admits",
		"the declaration of " + caller + " is one pointer receiver, no parameters and one unnamed " +
			field.result.Name() + " result matching the field's atomic type",
	}
}

const atomicLoadDeclarationReason = "the method loads one direct atomic field of its receiver in a single " +
	"return, so each invocation takes Θ(1) under the conditional atomic load model"

const atomicLoadReturnReason = "the return hands back the one fixed-size load of the receiver's own direct " +
	"atomic field"

func atomicLoadCallReason(field atomicLoadField) string {
	return "call of the modeled Load method of " + atomicPath + "." + field.atomic +
		" on one direct field of the receiver"
}

const atomicPointerLoadAssumption = "the import of sync/atomic was not loaded, so the model assumes the " +
	"standard zero-argument Load signature of the field's atomic.Pointer type returning a pointer to its " +
	"element, a valid receiver and fixed Θ(1) work per pointer load, and claims no latency and no " +
	"synchronization guarantee"

// atomicPointerLoadImportedAssumption adds the one extra assumption the imported
// pointee form forces: the pointee's package is unloaded too, so its member has no
// resolvable type and the load's well-typedness is assumed, never established.
const atomicPointerLoadImportedAssumption = atomicPointerLoadAssumption +
	". Additionally, the import of the pointee's package was not loaded either, so the model assumes the " +
	"imported member is a valid type and the load is well typed"

// atomicPointerLoadAssumptions returns the one assumption the pointee form is proved
// under. An imported pointee adds the clause the unloaded import of its package
// forces. Each target gets its own slice, so no assumption is shared.
func atomicPointerLoadAssumptions(pointer atomicStoreField) []string {
	if pointer.imported {
		return []string{atomicPointerLoadImportedAssumption}
	}
	return []string{atomicPointerLoadAssumption}
}

func atomicPointerLoadDeclarationEvidence(caller string, pointer atomicStoreField) []string {
	return []string{
		"the declaration of " + caller + " is a non-generic method with one pointer receiver on a local struct " +
			"this file declares, no parameters and one unnamed pointer result",
		"the receiver is a pointer to the local non-generic named struct, resolved by the checker to the method's " +
			"own signature receiver",
		"the entire body is this one return of the Load method of the field's atomic type, on one direct named " +
			"field of that struct at the checker's own field index",
		"the field " + pointer.name + " is declared in this file as " + atomicPath + ".Pointer[" + pointer.element +
			"] behind the qualifier this file imports as " + atomicPath,
		atomicPointerLoadPointeeEvidence(pointer),
	}
}

// atomicPointerLoadPointeeEvidence states the pointee match. The imported form
// states what was checked — the one shared recorded qualifier binding and the
// exported member name — and never claims the checker resolved the member, because
// the unloaded import leaves it with no type on either side.
func atomicPointerLoadPointeeEvidence(pointer atomicStoreField) string {
	if pointer.imported {
		return "the result is a pointer to " + pointer.element + ", the one exported member of the package this " +
			"file imports under the import path " + pointer.path + " that the field's atomic type names, matched " +
			"by the one shared recorded qualifier binding and the exported member name rather than by a resolved " +
			"type"
	}
	return "the result is a pointer to " + pointer.element + ", the one local non-generic struct the field's " +
		"atomic type names, resolved by the checker to one type name"
}

func atomicPointerLoadReturnEvidence(pointer atomicStoreField) []string {
	return []string{
		"the entire body is this one return and performs no other work",
		"the returned call is the Load method of the receiver's direct named field " + pointer.name +
			", at the checker's own field index",
		"the receiver and the field are the checker's own objects, so no promoted, nested or foreign field is " +
			"read",
		"the return hands back the one pointer the load reads and follows nothing that pointer refers to",
	}
}

func atomicPointerLoadCallEvidence(caller string, pointer atomicStoreField) []string {
	return []string{
		"the checker bound the qualifier of the field's declared type to the package this file imports as " +
			atomicPath,
		"the selection names " + pointer.name + " at the receiver's own field index, and its object is the field " +
			"definition this file declares as " + atomicPath + ".Pointer[" + pointer.element + "]",
		atomicPointerLoadElementEvidence(pointer),
		"given a valid receiver, the atomic field is at a fixed offset and its Load method returns one pointer",
		"the call is Load with no arguments and no ellipsis, the one form the model admits",
		"the declaration of " + caller + " is one pointer receiver, no parameters and one unnamed pointer result " +
			"matching the field's atomic type",
	}
}

// atomicPointerLoadElementEvidence states the pointee match behind the call. The
// local form is the checker's own resolution; the imported form states what was
// checked and never claims a resolved type, which the unloaded import leaves
// unestablished.
func atomicPointerLoadElementEvidence(pointer atomicStoreField) string {
	if pointer.imported {
		return "the element the field's atomic type names and the element the result points to are the same " +
			"exported member of the package this file imports under the import path " + pointer.path +
			": the checker recorded one package binding for the qualifier, the result side's qualifier resolves " +
			"to that same binding by identity, and the import was never loaded, so no type was resolved for " +
			"the member"
	}
	return "the element the field's atomic type names and the element the result points to are the same local " +
		"non-generic struct, resolved by the checker to one type name"
}

const atomicPointerLoadDeclarationReason = "the method loads one pointer from one direct atomic field of " +
	"its receiver in a single return, so each invocation takes Θ(1) under the conditional atomic pointer load " +
	"model"

const atomicPointerLoadReturnReason = "the return hands back the one fixed-size pointer the receiver's own " +
	"direct atomic field loads"

func atomicPointerLoadCallReason(pointer atomicStoreField) string {
	return "call of the modeled Load method of " + atomicPath + ".Pointer[" + pointer.element +
		"] on one direct field of the receiver"
}
