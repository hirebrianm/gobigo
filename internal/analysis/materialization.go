package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The materialization family reads one shape and serves two members: a fresh
// destination built by make over the length of one existing slice, one built-in copy
// into it from that same slice, and the destination handed back.
//
//	func Clone(values []int) []int {
//	    out := make([]int, len(values))
//	    copy(out, values)
//	    return out
//	}
//
// The clone member states the whole cost of that shape, because its source is the
// declaration's own parameter and its destination escapes only as the result. The
// field member states the same relation over one field of one value and claims no
// cost at all, because its source is storage the declaration does not own and its
// count is a field's length, which today's parameter dimension cannot name. Both
// members read the shape through the checker's own objects and never by the spelling
// the source gives it.

// materialElement is one element the family admits: the predeclared name the source
// has to spell, the basic type the checker has to resolve it to, the unit the
// family's wording counts one element in, and the syntax test that reads the
// spelling.
//
// The table holds the predeclared spellings alone, so a named type over one of them,
// an alias of one and every other element are refused by absence rather than by a
// check of their own. The unit is what a record counts: fixed-width elements, bytes,
// or the fixed-width descriptors of a string, whose underlying bytes a copy of
// descriptors never touches and never counts.
type materialElement struct {
	name    string
	basic   *types.Basic
	unit    string
	spelled func(*analyzer, ast.Expr) bool
}

var (
	materialInt = materialElement{
		name: "int", basic: types.Typ[types.Int], unit: "elements",
		spelled: func(a *analyzer, expr ast.Expr) bool { return a.isPlainInt(expr) },
	}
	materialByte = materialElement{
		name: "byte", basic: types.Universe.Lookup("byte").Type().(*types.Basic), unit: "bytes",
		spelled: func(a *analyzer, expr ast.Expr) bool { return a.isPlainByte(expr) },
	}
	materialString = materialElement{
		name: "string", basic: types.Typ[types.String], unit: "string descriptors",
		spelled: func(a *analyzer, expr ast.Expr) bool {
			return a.isPredeclared(expr, types.Typ[types.String])
		},
	}

	materialElements = []materialElement{materialInt, materialByte, materialString}
)

// is reports whether one element is this very element of the closed table. The
// resolved basic type is the identity, so the wording fields never decide it.
func (element materialElement) is(other materialElement) bool { return element.basic == other.basic }

// plainSliceOf reports whether one type expression spells a plain []T of one admitted
// element, in the source and as the checker resolved it, and reports which element.
//
// The element has to be the predeclared spelling under its own universe object and
// the container has to resolve to a slice of that very type, so a named slice type,
// an alias of one, an array and any element outside the table are each refused.
func (a *analyzer) plainSliceOf(expr ast.Expr) (materialElement, bool) {
	slice, ok := expr.(*ast.ArrayType)
	if !ok || slice.Len != nil {
		return materialElement{}, false
	}
	resolved, ok := types.Unalias(a.evidence.typeOf(expr)).(*types.Slice)
	if !ok {
		return materialElement{}, false
	}
	for _, element := range materialElements {
		if element.spelled(a, slice.Elt) && types.Identical(types.Unalias(resolved.Elem()), element.basic) {
			return element, true
		}
	}
	return materialElement{}, false
}

// plainResult reports the element of one declaration's single unnamed plain slice
// result, which is the result gate both members of the family share. A named result,
// an aliased or named element type and any other result state nothing here.
func (a *analyzer) plainResult(declaration *ast.FuncDecl) (materialElement, bool) {
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return materialElement{}, false
	}
	return a.plainSliceOf(results.List[0].Type)
}

// barePath reads one operand as the storage the declaration's own parameter names: the
// variable the identifier's use denotes, and nothing else. A selection, a computed
// operand and a parenthesized spelling all stay outside it.
func (a *analyzer) barePath(expr ast.Expr) (copyReference, bool) {
	root := a.objectOf(expr)
	if root == nil {
		return copyReference{}, false
	}
	return copyReference{root: root}, true
}

// materialization is what the family's shape proved over one declaration: the fresh
// destination, the element it allocates, the source path its length reads, the
// built-in copy that filled it, and whether the make proved the capacity equal to
// that length. copyCall stays nil for a make binding read on its own.
type materialization struct {
	destination *types.Var
	element     materialElement
	source      copyReference
	copyCall    *ast.CallExpr
	capacity    bool
}

// readMake reports whether one statement binds a fresh nonblank local destination to
// make over exactly the length of one source path, and reports what it proved.
//
// The destination has to be the object the definition index binds to one nonblank
// name, the element has to be one the family admits, and the length has to be one
// call to the predeclared len over exactly the source path. Neither call may be
// spelled with an ellipsis. A third argument is read only as the same built-in len
// over the same path, which is what proves the capacity equals the length and no
// more; a caller that admits no capacity refuses the record's capacity instead.
func (a *analyzer) readMake(statement ast.Stmt,
	path func(ast.Expr) (copyReference, bool)) (materialization, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return materialization{}, false
	}
	name, ok := assign.Lhs[0].(*ast.Ident)
	if !ok || name.Name == "_" {
		return materialization{}, false
	}
	destination, ok := a.evidence.defs[name].(*types.Var)
	if !ok || destination == nil {
		return materialization{}, false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok || !a.builtinCall(call, "make") || call.Ellipsis.IsValid() ||
		(len(call.Args) != 2 && len(call.Args) != 3) {
		return materialization{}, false
	}
	element, ok := a.plainSliceOf(call.Args[0])
	if !ok {
		return materialization{}, false
	}
	source, ok := a.lengthOver(call.Args[1], path)
	if !ok {
		return materialization{}, false
	}
	capacity := false
	if len(call.Args) == 3 {
		proved, ok := a.lengthOver(call.Args[2], path)
		if !ok || !proved.names(source) {
			return materialization{}, false
		}
		capacity = true
	}
	return materialization{destination: destination, element: element, source: source, capacity: capacity}, true
}

// lengthOver reads one argument as the length of one source path: one call to the
// predeclared len with exactly one argument, not spelled with an ellipsis, resolved
// by path.
func (a *analyzer) lengthOver(argument ast.Expr, path func(ast.Expr) (copyReference, bool)) (copyReference, bool) {
	call, ok := argument.(*ast.CallExpr)
	if !ok || !a.builtinCall(call, "len") || call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return copyReference{}, false
	}
	return path(call.Args[0])
}

// freshIntSliceBinding reports whether one statement is a fresh nonblank local
// destination bound to make([]int, len(source)), and returns that destination's
// object.
//
// This is the strictest reading of the family's shape, and the one the scratch
// buffer and allocation lifetime proofs have always admitted: the plain int element
// and no capacity the make spelled out. Which objects the caller refuses besides the
// ones named here is the caller's own question, and it is asked of the returned
// object.
func (a *analyzer) freshIntSliceBinding(statement ast.Stmt, source *types.Var) (*types.Var, bool) {
	proved, ok := a.readMake(statement, a.barePath)
	if !ok || proved.capacity || !proved.element.is(materialInt) ||
		!proved.source.names(copyReference{root: source}) {
		return nil, false
	}
	return proved.destination, true
}

// readMaterialization reads the three statements every member of the family holds and
// reports what they proved:
//
//	out := make([]T, len(source))             // or make([]T, len(source), len(source))
//	copy(out, source)
//	return out
//
// The destination is the fresh local make binds and the very object the copy writes
// into, the copy reads the very path the length named, and the return hands back that
// very destination, so the three built-ins can never disagree about what is
// allocated, what is copied and what the declaration hands back. path resolves the
// source operands, which is the one thing the family's members differ on.
func (a *analyzer) readMaterialization(body *ast.BlockStmt,
	path func(ast.Expr) (copyReference, bool)) (materialization, bool) {
	if body == nil || len(body.List) != 3 {
		return materialization{}, false
	}
	proved, ok := a.readMake(body.List[0], path)
	if !ok {
		return materialization{}, false
	}
	copyStatement, ok := body.List[1].(*ast.ExprStmt)
	if !ok {
		return materialization{}, false
	}
	call, ok := a.copyInvocation(copyStatement.X)
	if !ok {
		return materialization{}, false
	}
	if a.objectOf(call.Args[0]) != proved.destination {
		return materialization{}, false
	}
	source, ok := path(call.Args[1])
	if !ok || !source.names(proved.source) {
		return materialization{}, false
	}
	returnStatement, ok := body.List[2].(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return materialization{}, false
	}
	if a.objectOf(returnStatement.Results[0]) != proved.destination {
		return materialization{}, false
	}
	proved.copyCall = call
	return proved, true
}

// The clause the field relation closes with, and the words that close it around the
// declaration's own name. It is an explanation and not a bound, so the built-ins and
// the allocation are named as the condition the relation rests on rather than carried
// as the assumptions of a bound this declaration never states.
const (
	fieldRelationPremise = "assuming make, len and copy resolve to the built-ins and the allocation succeeds, "
	fieldRelationNoBound = "the count is one field's length, which no parameter dimension of this declaration " +
		"names, so "
	fieldRelationSilent = " states no bound and no storage measure from it"
)

// fieldMaterialization reads the family's shape over one field of one value and words
// the relation it proves, reporting false for every declaration it does not read.
//
//	func Parts(c CompiledPath) []string {
//	    parts := make([]string, len(c.parts))
//	    copy(parts, c.parts)
//	    return parts
//	}
//
// The relation is the clone member's over storage the declaration does not own, so it
// stays an explanation. The source is one field of one value, so its length is an
// input size this declaration cannot name as a parameter dimension; the destination's
// own element decides the unit, and a string element copies descriptors while the
// bytes behind them stay shared; and nothing here composes the relation into a cost.
//
// The gates are the clone member's own — the one unnamed plain slice result of the
// same element and both operands existing storage of a shape the predeclared copy
// reads — beside three of the field's: the source has to be one direct field of the
// one value the declaration names, and the field's own slice type and element have to
// be the plain types the checker resolved, with no alias standing over either.
func (a *analyzer) fieldMaterialization(declaration *ast.FuncDecl) (string, bool) {
	root, ok := a.materializationRoot(declaration)
	if !ok {
		return "", false
	}
	proved, ok := a.readMaterialization(declaration.Body, a.copyReference)
	// The source has to be one direct field of that very value: a different root, the
	// value itself and a path this shape cannot resolve all state nothing here.
	if !ok || proved.source.root != root || len(proved.source.fields) == 0 {
		return "", false
	}
	handed, ok := a.plainResult(declaration)
	if !ok || !handed.is(proved.element) {
		return "", false
	}
	// The operands are the ones the shape already proved, so the soundness premise
	// reads them instead of walking the copy's arguments a second time.
	operands := copyOperands{
		destination: copyReference{root: proved.destination},
		source:      proved.source,
	}
	if !a.copyOperandsSound(proved.copyCall, operands) {
		return "", false
	}
	// The field's own type has to be the plain slice and the plain element the
	// checker resolved for it. An alias over the slice or over the element is the
	// same type written differently, and this relation reads the spelling neither.
	field := proved.source.fields[len(proved.source.fields)-1]
	slice, ok := field.Type().(*types.Slice)
	if !ok || slice.Elem() != proved.element.basic {
		return "", false
	}
	return fieldMaterializationReason(declaration.Name.Name, proved.source, proved.element, proved.capacity), true
}

// materializationRoot reports the one value a field materialization reads its field
// out of: the declaration's single parameter, or its receiver when the source spells
// a method and no parameter.
//
// Together the receiver and the parameter list have to name exactly one value, each
// under one nonblank name, and a generic declaration states nothing this rule may
// rest on. A pointer root needs no check of its own: a field reached through one is
// an indirection, which copyReference refuses, so the source path never resolves and
// the shape stays unread.
func (a *analyzer) materializationRoot(declaration *ast.FuncDecl) (*types.Var, bool) {
	if declaration.Type.TypeParams != nil || a.isGenericReceiver(declaration.Recv) {
		return nil, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || function == nil {
		return nil, false
	}
	signature := function.Signature()
	if signature.TypeParams().Len() != 0 || signature.Variadic() {
		return nil, false
	}
	if receiver := signature.Recv(); receiver != nil {
		if len(declaration.Recv.List) != 1 || len(declaration.Recv.List[0].Names) != 1 ||
			declaration.Recv.List[0].Names[0].Name == "_" || signature.Params().Len() != 0 {
			return nil, false
		}
		return receiver, true
	}
	if declaration.Recv != nil || signature.Params().Len() != 1 ||
		declaration.Type.Params == nil || len(declaration.Type.Params.List) != 1 ||
		len(declaration.Type.Params.List[0].Names) != 1 ||
		declaration.Type.Params.List[0].Names[0].Name == "_" {
		return nil, false
	}
	return signature.Params().At(0), true
}

// fieldMaterializationReason words one proved field relation: the condition it rests
// on, the fresh destination and the one count the copy writes into it, the proved
// capacity when the make spelled it, and why no whole bound follows. It names the
// path the way the copy explanation does, from the checker's own objects, and it
// states no dimension, because the count is one field's length and no parameter
// dimension of this declaration names it.
func fieldMaterializationReason(name string, source copyReference, element materialElement, capacity bool) string {
	path := copyOperandName(source)
	relation := fieldRelationPremise + name + " builds one fresh destination of len(" + path + ") " + element.unit +
		", copies exactly that many out of " + path + " into it once and hands it back, so the destination's " +
		"length and capacity are both len(" + path + ") and nothing else is written"
	if capacity {
		relation += ", and the make spells that same len(" + path + ") as the capacity too"
	}
	return relation + "; " + fieldRelationNoBound + name + fieldRelationSilent
}
