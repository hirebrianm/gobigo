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
	// An imported element carries the one extra assumption the unloaded import of
	// the element's package forces; a local element keeps the store assumption
	// alone. Each target still gets its own classification, so no evidence slice,
	// assumption slice or reason is shared between the declaration, the statement
	// and the call. The walk visits the statement and the call after the
	// declaration, so both memos are written here.
	a.expressions[call] = conditionalConstant(
		atomicStoreCallEvidence(declaration.Name.Name, stored),
		atomicStoreAssumptions(stored),
		atomicStoreCallReason(stored))
	a.statements[stmt] = conditionalConstant(
		atomicStoreStatementEvidence(stored),
		atomicStoreAssumptions(stored),
		atomicStoreStatementReason)
	return conditionalConstant(
		atomicStoreDeclarationEvidence(declaration.Name.Name, stored),
		atomicStoreAssumptions(stored),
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
// its pointer type names, in either of the two forms the store rule admits. The
// field must declare exactly one non-blank name, so a grouped parameter list
// refuses, and the type must be a pointer spelled as one.
func (a *analyzer) atomicStoreParameter(field *ast.Field) (*types.Var, atomicStoreElement, bool) {
	// searchParameter admits one name the checker defined, so the list holds one
	// name here and it can be read for the blank test. A blank name declares no
	// binding a caller can name, so no store can bind to the declaration.
	parameter, ok := a.searchParameter(field)
	if !ok || parameter == nil {
		return nil, atomicStoreElement{}, false
	}
	if field.Names[0].Name == "_" {
		return nil, atomicStoreElement{}, false
	}
	star, ok := field.Type.(*ast.StarExpr)
	if !ok {
		return nil, atomicStoreElement{}, false
	}
	switch spell := star.X.(type) {
	case *ast.Ident:
		element, ok := a.atomicStoreElement(spell)
		if !ok {
			return nil, atomicStoreElement{}, false
		}
		return parameter, atomicStoreElement{local: element}, true
	case *ast.SelectorExpr:
		element, ok := a.atomicStoreImportedElement(spell)
		if !ok {
			return nil, atomicStoreElement{}, false
		}
		return parameter, element, true
	}
	return nil, atomicStoreElement{}, false
}

// atomicStoreElement is the one element the store rule matched, in the form both
// sides spell: either a local non-generic struct the checker resolved to one type
// name, or an exported member of an imported package. The unloaded import leaves
// the imported form with no resolvable type on either side, so it holds the
// qualifier's recorded package binding instead of a type.
type atomicStoreElement struct {
	local *types.TypeName
	// The imported form: the recorded package binding of the qualifier, the
	// exported member name both sides spell and the path that binding names.
	binding *types.PkgName
	member  string
	path    string
}

// atomicStoreImportedElement matches the imported form of the element: one simple
// selector whose qualifier the checker recorded as a package binding and whose
// member is exported. The unloaded import leaves the member with no resolvable
// type on either side, so no type is read or compared here; the field side must
// resolve its own qualifier to this same binding object, and the import itself
// must be the file's one unambiguous binding of the path.
func (a *analyzer) atomicStoreImportedElement(selector *ast.SelectorExpr) (atomicStoreElement, bool) {
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok || qualifier == nil {
		return atomicStoreElement{}, false
	}
	member := selector.Sel.Name
	if !ast.IsExported(member) {
		return atomicStoreElement{}, false
	}
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	if !ok || binding == nil || binding.Imported() == nil {
		return atomicStoreElement{}, false
	}
	path := binding.Imported().Path()
	if path == "" || !a.bindsUnambiguousImport(path) {
		return atomicStoreElement{}, false
	}
	return atomicStoreElement{binding: binding, member: member, path: path}, true
}

// bindsUnambiguousImport reuses bindsImportSpec over this file's own import list,
// memoized per path, so repeated declarations scanning one path read the list once.
func (a *analyzer) bindsUnambiguousImport(path string) bool {
	if a.importBindings == nil {
		a.importBindings = map[string]bool{}
	}
	bound, ok := a.importBindings[path]
	if !ok {
		bound = bindsImportSpec(a.atomicFile, path)
		a.importBindings[path] = bound
	}
	return bound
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
// the element the field's atomic type names, which must be the one element the
// method's parameter points to, in the same form on both sides.
type atomicStoreField struct {
	name    string
	element string
	// imported reports the element is an exported member of an imported package:
	// the checker recorded no type for it on either side, so the match rests on the
	// one shared qualifier binding and the exported member name. path is that
	// package's path.
	imported bool
	path     string
}

// atomicFieldStore matches one selection against the checker's own field object at
// the checker's own field index, then requires the atomic type this file declares for
// it to be a Pointer whose element is the one element the parameter names. The two
// sides must be in the same form: a local element matches a plain identifier index
// and an imported element a simple qualified index, and a mixed spelling refuses.
func (a *analyzer) atomicFieldStore(selection *ast.SelectorExpr, structure *types.Struct,
	element atomicStoreElement) (atomicStoreField, bool) {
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
	switch spell := indexed.Index.(type) {
	case *ast.Ident:
		if element.local == nil {
			return atomicStoreField{}, false
		}
		if !a.atomicFieldElement(qualifier, spell, element.local) {
			return atomicStoreField{}, false
		}
		return atomicStoreField{name: field.Name(), element: element.local.Name()}, true
	case *ast.SelectorExpr:
		if element.local != nil {
			return atomicStoreField{}, false
		}
		if !a.atomicImportedFieldElement(spell, element) {
			return atomicStoreField{}, false
		}
		return atomicStoreField{
			name:     field.Name(),
			element:  element.path + "." + element.member,
			imported: true,
			path:     element.path,
		}, true
	}
	return atomicStoreField{}, false
}

// atomicImportedFieldElement reports whether the field side of the imported element
// matches the parameter side: the same simple selector shape, the same exported
// member, and a qualifier that resolves — through the scope the recorded binding
// lives in, as atomicFieldElement does — to that same binding object by identity.
// The unloaded import leaves the member with no type on either side, so the shared
// binding is the only match and no type is ever compared. A conflicting recorded
// binding, a shadowing declaration and a second qualifier for the member all
// refuse.
func (a *analyzer) atomicImportedFieldElement(spell *ast.SelectorExpr, element atomicStoreElement) bool {
	qualifier, ok := spell.X.(*ast.Ident)
	if !ok || qualifier == nil || spell.Sel.Name != element.member {
		return false
	}
	scope := element.binding.Parent()
	if scope == nil {
		return false
	}
	_, object := scope.LookupParent(qualifier.Name, qualifier.Pos())
	binding, ok := object.(*types.PkgName)
	return ok && binding == element.binding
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

// atomicStoreImportedAssumption adds the one extra assumption the imported element
// form forces: the element's package is unloaded too, so its member has no
// resolvable type and the store's well-typedness is assumed, never established.
const atomicStoreImportedAssumption = atomicStoreAssumption +
	". Additionally, the import of the element's package was not loaded either, so the model assumes the " +
	"imported member is a valid type and the store is well typed"

// atomicStoreAssumptions returns the one assumption the store form is proved
// under. An imported element adds the clause the unloaded import of the element's
// package forces. Each target gets its own slice, so no assumption is shared.
func atomicStoreAssumptions(field atomicStoreField) []string {
	if field.imported {
		return []string{atomicStoreImportedAssumption}
	}
	return []string{atomicStoreAssumption}
}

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
		atomicStoreParameterEvidence(field),
	}
}

// atomicStoreParameterEvidence states the parameter's element match. The imported
// form states what was checked — the shared recorded qualifier binding and the
// exported member name — and never claims the checker resolved the member or a
// local struct, because the unloaded import leaves it with no type on either side.
func atomicStoreParameterEvidence(field atomicStoreField) string {
	if field.imported {
		return "the parameter points to " + field.element + ", the one exported member of the package this file " +
			"imports under the import path " + field.path + " that the field's atomic type names, matched by the " +
			"one shared recorded qualifier binding and the exported member name rather than by a resolved type, " +
			"and the one argument is that parameter itself"
	}
	return "the parameter points to " + field.element + ", the one local non-generic struct the field's atomic " +
		"type names, and the one argument is that parameter itself"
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
		atomicStoreElementEvidence(field),
		"given a valid receiver, the atomic field is at a fixed offset and its Store method writes one pointer",
		"the call is Store with the parameter as its one argument and no ellipsis, the one form the model admits",
		"the declaration of " + caller + " is one pointer receiver, one named pointer parameter and no results",
	}
}

// atomicStoreElementEvidence states the element match behind the call. The local
// form is the checker's own resolution; the imported form states what was checked
// — the parameter side's recorded qualifier binding, the field side's qualifier
// resolving to that same binding by identity and the exported member name — and
// never claims a resolved type, which the unloaded import leaves unestablished.
func atomicStoreElementEvidence(field atomicStoreField) string {
	if field.imported {
		return "the element the field's atomic type names and the element the one parameter points to are the " +
			"same exported member of the package this file imports under the import path " + field.path +
			": the checker recorded one package binding for the qualifier, the field side's qualifier resolves " +
			"to that same binding by identity, and the import was never loaded, so no type was resolved for " +
			"the member"
	}
	return "the element the field's atomic type names and the element the one parameter points to are the same " +
		"local non-generic struct, resolved by the checker to one type name"
}

const atomicStoreDeclarationReason = "the method stores one pointer into one direct atomic field of its " +
	"receiver in a single statement, so each invocation takes Θ(1) under the conditional atomic store model"

const atomicStoreStatementReason = "the statement stores one pointer into the receiver's own direct atomic " +
	"field and performs no other work"

func atomicStoreCallReason(field atomicStoreField) string {
	return "call of the modeled Store method of " + atomicPath + ".Pointer[" + field.element +
		"] on one direct field of the receiver"
}
