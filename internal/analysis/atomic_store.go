package analysis

import (
	"go/ast"
	"go/types"
)

// For h.second.Store(v), go/types identifies the direct field h.second even when
// the unloaded import leaves its atomic.Pointer type and Store unresolved. Match the
// field definition, the qualifier it is written behind and the element it names
// against the one pointer parameter before assuming a signature.

// A blank name provides no callable binding. The method must store its one parameter
// into one field and do nothing else.
func (a *analyzer) composeAtomicStore(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Name.Name == "_" ||
		!a.bindsAtomicImport || declaration.Type.TypeParams != nil || declaration.Recv == nil ||
		len(declaration.Recv.List) != 1 {
		return classification{}, false
	}
	params := declaration.Type.Params
	if params == nil || len(params.List) != 1 {
		return classification{}, false
	}
	if results := declaration.Type.Results; results != nil && len(results.List) != 0 {
		return classification{}, false
	}
	parameter, element, ok := a.atomicStoreParameter(params.List[0])
	if !ok {
		return classification{}, false
	}
	receiver, structure, ok := a.atomicReceiver(declaration)
	if !ok {
		return classification{}, false
	}
	stmt, call, selector, ok := atomicStoreBody(declaration.Body)
	if !ok {
		return classification{}, false
	}
	target, ok := selector.X.(*ast.SelectorExpr)
	if !ok || a.objectOf(target.X) != receiver {
		return classification{}, false
	}
	stored, ok := a.atomicFieldStore(target, structure, element)
	if !ok {
		return classification{}, false
	}
	// The argument must be the parameter itself by object identity: another name
	// denotes storage this rule holds no proof about.
	argument, ok := call.Args[0].(*ast.Ident)
	if !ok || a.objectOf(argument) != parameter {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	a.modeledOperation = true
	// Each target gets its own classification, so no evidence slice, assumption
	// slice or reason is shared between the declaration, the statement and the call.
	// The walk visits the statement and the call after the declaration, so both memos
	// are written here.
	a.expressions[call] = conditionalConstant(
		atomicStoreCallEvidence(declaration.Name.Name, stored),
		[]string{atomicStoreAssumption},
		atomicStoreCallReason(stored))
	a.statements[stmt] = conditionalConstant(
		atomicStoreStatementEvidence(stored),
		[]string{atomicStoreAssumption},
		atomicStoreStatementReason)
	return conditionalConstant(
		atomicStoreDeclarationEvidence(declaration.Name.Name, stored),
		[]string{atomicStoreAssumption},
		atomicStoreDeclarationReason), true
}

// atomicStoreBody requires the whole body to be one expression statement whose one
// call is a Store of one argument, and returns the nodes the report and the memos
// name.
func atomicStoreBody(body *ast.BlockStmt) (*ast.ExprStmt, *ast.CallExpr, *ast.SelectorExpr, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, nil, nil, false
	}
	stmt, ok := body.List[0].(*ast.ExprStmt)
	if !ok {
		return nil, nil, nil, false
	}
	call, ok := stmt.X.(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return nil, nil, nil, false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Store" {
		return nil, nil, nil, false
	}
	return stmt, call, selector, true
}

// atomicStoreParameter returns the one parameter object of a field and the element
// type its pointer type names. The field must declare exactly one non-blank name, so
// a grouped parameter list refuses, and the type must be a pointer spelled as one.
func (a *analyzer) atomicStoreParameter(field *ast.Field) (*types.Var, *types.TypeName, bool) {
	// searchParameter admits one name the checker defined, so the list holds one
	// name here and it can be read for the blank test. A blank name declares no
	// binding a caller can name, so no store can bind to the declaration.
	parameter, ok := a.searchParameter(field)
	if !ok || parameter == nil {
		return nil, nil, false
	}
	if field.Names[0].Name == "_" {
		return nil, nil, false
	}
	star, ok := field.Type.(*ast.StarExpr)
	if !ok {
		return nil, nil, false
	}
	spell, ok := star.X.(*ast.Ident)
	if !ok {
		return nil, nil, false
	}
	element, ok := a.atomicStoreElement(spell)
	if !ok {
		return nil, nil, false
	}
	return parameter, element, true
}

// atomicStoreElement returns the type name an identifier denotes when it names one
// local, non-generic struct the checker resolved and accepted. The struct may be
// declared in a sibling file, since a package selection is checked as one package.
//
// No import is ever loaded, so the only names the checker resolves here are this
// package's own declarations, and a type object whose package is nil is one of the
// language's own, which the package test refuses. The IsAlias test refuses an alias
// whatever representation go/types uses for it; a type parameter, an instantiated
// generic and a qualified name are refused as well. A struct the checker reported a
// problem inside is refused, because its recovered fields alone cannot show the spec
// was sound.
func (a *analyzer) atomicStoreElement(ident *ast.Ident) (*types.TypeName, bool) {
	if ident == nil {
		return nil, false
	}
	typeName, ok := a.evidence.object(ident).(*types.TypeName)
	if !ok || typeName == nil || typeName.IsAlias() {
		return nil, false
	}
	named, ok := typeName.Type().(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil ||
		named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0 {
		return nil, false
	}
	if structure, ok := underlyingOf(named).(*types.Struct); !ok || a.evidence.brokenStructs[structure] {
		return nil, false
	}
	return typeName, true
}

// atomicStoreField is the one match the store rule reads: the field's own name and
// the element the field's atomic type names, which must be the one type the method's
// parameter points to.
type atomicStoreField struct {
	name    string
	element string
}

// atomicFieldStore matches one selection against the checker's own field object at
// the checker's own field index, then requires the atomic type this file declares for
// it to be a Pointer whose element is the one type the parameter names.
func (a *analyzer) atomicFieldStore(selection *ast.SelectorExpr, structure *types.Struct,
	element *types.TypeName) (atomicStoreField, bool) {
	field, declared, ok := a.directAtomicFieldObject(selection, structure)
	if !ok {
		return atomicStoreField{}, false
	}
	indexed, ok := declared.Type.(*ast.IndexExpr)
	if !ok {
		return atomicStoreField{}, false
	}
	qualified, ok := indexed.X.(*ast.SelectorExpr)
	if !ok {
		return atomicStoreField{}, false
	}
	qualifier, ok := qualified.X.(*ast.Ident)
	if !ok || !a.atomicQualifier(qualifier) || qualified.Sel.Name != "Pointer" {
		return atomicStoreField{}, false
	}
	spell, ok := indexed.Index.(*ast.Ident)
	if !ok {
		return atomicStoreField{}, false
	}
	if !a.atomicFieldElement(qualifier, spell, element) {
		return atomicStoreField{}, false
	}
	return atomicStoreField{name: field.Name(), element: element.Name()}, true
}

// atomicFieldElement reports whether the identifier the field's atomic type argument
// spells denotes the one element the parameter names.
//
// The unloaded import leaves the checker no use record for the type argument of an
// unresolved index expression, so the name is read from the scope the qualifier's own
// package binding lives in, which holds for the default and an alias form alike. A
// name that scope resolves to anything but the element refuses the match, so an alias,
// a shadowing declaration and a language name all refuse, and nothing is ever matched
// on the spelling alone.
func (a *analyzer) atomicFieldElement(qualifier, spell *ast.Ident, element *types.TypeName) bool {
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	if !ok || binding == nil {
		return false
	}
	scope := binding.Parent()
	if scope == nil {
		return false
	}
	_, object := scope.LookupParent(spell.Name, spell.Pos())
	resolved, ok := object.(*types.TypeName)
	return ok && resolved == element
}

const atomicStoreAssumption = "the import of sync/atomic was not loaded, so the model assumes the standard " +
	"one-argument Store signature of the field's atomic.Pointer type, a valid receiver and fixed Θ(1) work " +
	"per pointer store, and claims no latency and no synchronization guarantee"

func atomicStoreDeclarationEvidence(caller string, field atomicStoreField) []string {
	return []string{
		"the declaration of " + caller + " is a non-generic method with one pointer receiver on a local struct " +
			"this file declares, one named pointer parameter and no results",
		"the receiver is a pointer to the local non-generic named struct, resolved by the checker to the method's " +
			"own signature receiver",
		"the entire body is this one statement storing the parameter, on one direct named field of that struct at " +
			"the checker's own field index",
		"the field " + field.name + " is declared in this file as " + atomicPath + ".Pointer[" + field.element +
			"] behind the qualifier this file imports as " + atomicPath,
		"the parameter points to " + field.element + ", the one local non-generic struct the field's atomic type " +
			"names, and the one argument is that parameter itself",
	}
}

func atomicStoreStatementEvidence(field atomicStoreField) []string {
	return []string{
		"the entire body is this one statement and performs no other work",
		"the call is the Store method of the receiver's direct named field " + field.name +
			", at the checker's own field index",
		"the receiver and the field are the checker's own objects, so no promoted, nested or foreign field is " +
			"stored",
		"the one argument is the method's own pointer parameter, so the statement stores one pointer and follows " +
			"nothing that pointer refers to",
	}
}

func atomicStoreCallEvidence(caller string, field atomicStoreField) []string {
	return []string{
		"the checker bound the qualifier of the field's declared type to the package this file imports as " +
			atomicPath,
		"the selection names " + field.name + " at the receiver's own field index, and its object is the field " +
			"definition this file declares as " + atomicPath + ".Pointer[" + field.element + "]",
		"the element the field's atomic type names and the element the one parameter points to are the same " +
			"local non-generic struct, resolved by the checker to one type name",
		"given a valid receiver, the atomic field is at a fixed offset and its Store method writes one pointer",
		"the call is Store with the parameter as its one argument and no ellipsis, the one form the model admits",
		"the declaration of " + caller + " is one pointer receiver, one named pointer parameter and no results",
	}
}

const atomicStoreDeclarationReason = "the method stores one pointer into one direct atomic field of its " +
	"receiver in a single statement, so each invocation takes Θ(1) under the conditional atomic store model"

const atomicStoreStatementReason = "the statement stores one pointer into the receiver's own direct atomic " +
	"field and performs no other work"

func atomicStoreCallReason(field atomicStoreField) string {
	return "call of the modeled Store method of " + atomicPath + ".Pointer[" + field.element +
		"] on one direct field of the receiver"
}
