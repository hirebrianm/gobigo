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
//
// One further member reads the same shape with the destination one slot longer than
// the source and one direct store at that index filling the last slot:
//
//	func Grow(values []int, piece int) []int {
//	    out := make([]int, len(values)+1)
//	    copy(out, values)
//	    out[len(values)] = piece
//	    return out
//	}
//
// The copy and the store together fill the destination exactly, so over the
// declaration's own parameter it states the whole cost of those n+1 slots under one
// further condition, and over one field it stays the field member's weaker
// explanation.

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

// materialElementOf resolves one type expression as a slice of one admitted element
// and reports which: the storage has to be a slice whose element is one of the closed
// table's basic types, matched by the checker's own identity and never by the spelling
// the source gives it.
//
// The identity is what admits a defined slice type over one of the three and refuses a
// defined element, an array and every element outside the table. Which spelling a
// member of the family admits beside it is that member's own question.
func (a *analyzer) materialElementOf(expr ast.Expr) (materialElement, bool) {
	slice, ok := underlyingOf(a.evidence.typeOf(expr)).(*types.Slice)
	if !ok {
		return materialElement{}, false
	}
	for _, element := range materialElements {
		if types.Identical(types.Unalias(slice.Elem()), element.basic) {
			return element, true
		}
	}
	return materialElement{}, false
}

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
	element, ok := a.materialElementOf(expr)
	if !ok || !element.spelled(a, slice.Elt) {
		return materialElement{}, false
	}
	return element, true
}

// unnamedResult reports the type expression of one declaration's single unnamed
// result. A named, a blank-named or any other result state nothing here, and which of
// the two resolutions the family's members admit beside this shape is their own
// question.
func (a *analyzer) unnamedResult(declaration *ast.FuncDecl) (ast.Expr, bool) {
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return nil, false
	}
	return results.List[0].Type, true
}

// plainResult reports the element of one declaration's single unnamed plain slice
// result, which is the result gate the plain members of the family share. A named
// result, an aliased or named element type and any other result state nothing here.
func (a *analyzer) plainResult(declaration *ast.FuncDecl) (materialElement, bool) {
	expr, ok := a.unnamedResult(declaration)
	if !ok {
		return materialElement{}, false
	}
	return a.plainSliceOf(expr)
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
// destination, the element it allocates, the slice type the make spelled, the source
// path its length reads, the built-in copy that filled it, whether the make proved the
// capacity equal to that length, and the one slot beyond that length the extra-slot
// member reads and fills. copyCall stays nil for a make binding read on its own, and
// value stays nil for every reading but that member's.
//
// slice holds the type the checker resolved for the make's own type argument exactly
// as the checker holds it, because the extra-slot member compares that type by
// identity against the source's and the result's, and an underlying type would let two
// defined types that only share a slice pass for one.
type materialization struct {
	destination *types.Var
	element     materialElement
	slice       types.Type
	source      copyReference
	copyCall    *ast.CallExpr
	value       *types.Var
	capacity    bool
	slot        bool
}

// readMake reports whether one statement binds a fresh nonblank local destination to
// make over the length of one source path or that length plus the literal one, and
// reports what it proved.
//
// The destination has to be the object the definition index binds to one nonblank
// name, and the length has to be one of the two readings lengthPlusOneOver takes.
// Neither call may be spelled with an ellipsis. A third argument is read only as the
// same built-in len over the same path, which is what proves the capacity equals the
// length and no more; a caller that admits no capacity refuses the record's capacity
// instead. sliceOf is the family member's own element resolution, because the plain
// member admits the predeclared spellings alone and the extra-slot member reads a
// slice the checker resolved by its identity.
func (a *analyzer) readMake(statement ast.Stmt,
	path func(ast.Expr) (copyReference, bool),
	sliceOf func(ast.Expr) (materialElement, bool)) (materialization, bool) {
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
	element, ok := sliceOf(call.Args[0])
	if !ok {
		return materialization{}, false
	}
	source, slot, ok := a.lengthPlusOneOver(call.Args[1], path)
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
	return materialization{destination: destination, element: element,
		slice:  a.evidence.typeOf(call.Args[0]),
		source: source, capacity: capacity, slot: slot}, true
}

// lengthPlusOneOver reads one make length argument as either the length of one source
// path or that length plus the literal one, and reports which of the two it read.
//
// Only the literal one adds. A name that denotes one, a constant declared elsewhere,
// another operand on the other side and any other arithmetic state nothing here.
func (a *analyzer) lengthPlusOneOver(argument ast.Expr,
	path func(ast.Expr) (copyReference, bool)) (source copyReference, slot, ok bool) {
	if source, ok = a.lengthOver(argument, path); ok {
		return source, false, true
	}
	plus, isPlus := ast.Unparen(argument).(*ast.BinaryExpr)
	if !isPlus || plus.Op != token.ADD || !isIntegerLiteral(plus.Y, "1") {
		return copyReference{}, false, false
	}
	source, ok = a.lengthOver(plus.X, path)
	return source, true, ok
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
// buffer and allocation lifetime proofs have always admitted: the plain int element,
// no capacity the make spelled out and no slot beyond the source's own length. Which
// objects the caller refuses besides the ones named here is the caller's own question,
// and it is asked of the returned object.
func (a *analyzer) freshIntSliceBinding(statement ast.Stmt, source *types.Var) (*types.Var, bool) {
	proved, ok := a.readMake(statement, a.barePath, a.plainSliceOf)
	if !ok || proved.capacity || proved.slot || !proved.element.is(materialInt) ||
		!proved.source.names(copyReference{root: source}) {
		return nil, false
	}
	return proved.destination, true
}

// readMaterialization reads the statements the family's shape holds and reports what
// they proved:
//
//	out := make([]T, len(source))             // or the length plus one
//	copy(out, source)
//	out[len(source)] = value                  // only in the one-slot-longer form
//	return out
//
// The exact number of statements decides which member it reads. Three state the plain
// shape, so the make has to read the source's own length and may spell that same
// length as the capacity. Four state the extra-slot shape, so the make has to read
// that length plus one, may spell no capacity, and the store has to fill the one slot
// the copy leaves.
//
// The destination is the fresh local make binds and the very object the copy writes
// into, the copy reads the very path the length named, and the return hands back that
// very destination, so the built-ins can never disagree about what is allocated, what
// is copied and what the declaration hands back. path resolves the source operands and
// sliceOf the make's element, the two things the family's members differ on.
func (a *analyzer) readMaterialization(body *ast.BlockStmt,
	path func(ast.Expr) (copyReference, bool),
	sliceOf func(ast.Expr) (materialElement, bool)) (materialization, bool) {
	if body == nil || len(body.List) < 3 || len(body.List) > 4 {
		return materialization{}, false
	}
	slot := len(body.List) == 4
	proved, ok := a.readMake(body.List[0], path, sliceOf)
	if !ok || proved.slot != slot || (slot && proved.capacity) {
		return materialization{}, false
	}
	call, ok := a.readCopyInto(body.List[1], proved, path)
	if !ok {
		return materialization{}, false
	}
	proved.copyCall = call
	if slot {
		value, ok := a.readFinalStore(body.List[2], proved, path)
		if !ok {
			return materialization{}, false
		}
		proved.value = value
	}
	if !a.readReturnOf(body.List[len(body.List)-1], proved) {
		return materialization{}, false
	}
	return proved, true
}

// readCopyInto reads one statement as the built-in copy that fills the proved
// destination from the very path the make named its length over, and reports the call.
func (a *analyzer) readCopyInto(statement ast.Stmt, proved materialization,
	path func(ast.Expr) (copyReference, bool)) (*ast.CallExpr, bool) {
	expression, ok := statement.(*ast.ExprStmt)
	if !ok {
		return nil, false
	}
	call, ok := a.copyInvocation(expression.X)
	if !ok {
		return nil, false
	}
	if a.objectOf(call.Args[0]) != proved.destination {
		return nil, false
	}
	source, ok := path(call.Args[1])
	if !ok || !source.names(proved.source) {
		return nil, false
	}
	return call, true
}

// readReturnOf reads one statement as the return that hands back the proved
// destination unchanged.
func (a *analyzer) readReturnOf(statement ast.Stmt, proved materialization) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return false
	}
	return a.objectOf(returnStatement.Results[0]) == proved.destination
}

// readFinalStore reads one statement as the single direct store that fills the proved
// destination's final slot, and reports the object its operand denotes.
//
// The target has to be one element of that very destination, read by the checker's own
// object and never by name, and the index has to be one call to the predeclared len
// over the very path the make named its length over. Both halves are what place the
// store in the one slot the copy left. The operand is read by the checker's own object
// too, so a conversion, a call, a selector, a compound assignment and any other work
// state nothing here; whether the operand is one the declaration may charge for is the
// caller's own question, which storedSlotValue answers.
func (a *analyzer) readFinalStore(statement ast.Stmt, proved materialization,
	path func(ast.Expr) (copyReference, bool)) (*types.Var, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, false
	}
	index, ok := assign.Lhs[0].(*ast.IndexExpr)
	if !ok || a.objectOf(index.X) != proved.destination {
		return nil, false
	}
	source, ok := a.lengthOver(index.Index, path)
	if !ok || !source.names(proved.source) {
		return nil, false
	}
	value := a.objectOf(assign.Rhs[0])
	if value == nil {
		return nil, false
	}
	return value, true
}

// slotValues reports the two values the extra-slot member names and nothing else does:
// the one value its source path roots in — the declaration's single parameter, or its
// direct value receiver beside one parameter — and the one parameter its final slot
// stores. A generic declaration, a pointer receiver, a variadic parameter, a blank
// name and any other signature state no such pair.
func (a *analyzer) slotValues(declaration *ast.FuncDecl) (root, value *types.Var, ok bool) {
	if declaration.Body == nil || declaration.Type.TypeParams != nil ||
		a.isGenericReceiver(declaration.Recv) {
		return nil, nil, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || function == nil {
		return nil, nil, false
	}
	signature := function.Signature()
	if signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Results().Len() != 1 {
		return nil, nil, false
	}
	// Every parameter has to name exactly one value under one nonblank name, and the
	// declaration has to hold exactly the two the shape reads: a receiver beside one
	// parameter, or the source parameter and the stored value's.
	params := declaration.Type.Params
	if params == nil || len(params.List) == 0 {
		return nil, nil, false
	}
	for _, field := range params.List {
		if len(field.Names) != 1 || field.Names[0].Name == "_" {
			return nil, nil, false
		}
	}
	if declaration.Recv != nil {
		if signature.Recv() == nil || len(declaration.Recv.List) != 1 ||
			len(declaration.Recv.List[0].Names) != 1 || declaration.Recv.List[0].Names[0].Name == "_" ||
			len(params.List) != 1 || signature.Params().Len() != 1 {
			return nil, nil, false
		}
		// A pointer receiver is an indirection the copy path refuses on its own, and
		// the member states the length of one value it holds, so only a direct value
		// receiver names the value this relation reads.
		if _, pointer := types.Unalias(signature.Recv().Type()).(*types.Pointer); pointer {
			return nil, nil, false
		}
		return signature.Recv(), signature.Params().At(0), true
	}
	if signature.Recv() != nil || len(params.List) != 2 || signature.Params().Len() != 2 {
		return nil, nil, false
	}
	return signature.Params().At(0), signature.Params().At(1), true
}

// storedSlotValue reports whether one operand the final store names is a value the
// extra-slot member may charge for: the very parameter the declaration's own reading
// named for that slot, under a real name the checker did not reject, and of exactly
// the fixed element type the destination holds and not an alias over it. Any other
// operand — a conversion, a call, a selector, a package variable, a parameter of
// another element type — states work this shape does not prove.
//
// The straight line of statements is what leaves that parameter unchanged: no other
// statement can write it, and the store reads it by the checker's own object.
func (a *analyzer) storedSlotValue(proved materialization, value, stored *types.Var) bool {
	if stored == nil || stored != value || stored.Name() == "_" || a.evidence.brokenVariables[stored] {
		return false
	}
	if _, aliased := stored.Type().(*types.Alias); aliased {
		return false
	}
	return types.Identical(stored.Type(), proved.element.basic)
}

// The clause the field relation closes with, and the words that close it around the
// declaration's own name. It is an explanation and not a bound, so the built-ins, the
// allocation and the extra slot's overflow are named as the condition the relation
// rests on rather than carried as the assumptions of a bound this declaration never
// states.
const (
	fieldRelationPremise     = "assuming make, len and copy resolve to the built-ins and the allocation succeeds, "
	fieldRelationSlotPremise = "assuming make, len and copy resolve to the built-ins, the allocation succeeds " +
		"and the source length is less than MaxInt, so adding one cannot overflow, "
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
//
// The extra-slot member's shape over the same field states the same relation with one
// more slot and one more write, and it stays this weak explanation for the same
// reason: the count is still one field's length and no parameter dimension names it.
func (a *analyzer) fieldMaterialization(declaration *ast.FuncDecl) (string, bool) {
	proved, ok := a.readFieldRelation(declaration)
	if !ok {
		return "", false
	}
	return fieldMaterializationReason(declaration.Name.Name, proved), true
}

// readFieldRelation reads either member of the family's shape over one direct field of
// the one value the declaration names, and reports what the shape proved.
func (a *analyzer) readFieldRelation(declaration *ast.FuncDecl) (materialization, bool) {
	proved, ok := a.readMaterialization(declaration.Body, a.copyReference, a.plainSliceOf)
	if !ok {
		return materialization{}, false
	}
	root, single := a.materializationRoot(declaration)
	if proved.slot {
		// The extra-slot member reads the same field relation with the destination one
		// slot longer, so its source, its result and its field are held to the very
		// same gates and only the store is new. Its two values are the shape's own
		// reading, because the field relation's root names one value alone.
		slotRoot, value, pair := a.slotValues(declaration)
		if !pair || !a.storedSlotValue(proved, value, proved.value) {
			return materialization{}, false
		}
		root, single = slotRoot, true
	}
	// The source has to be one direct field of that very value: a different root, the
	// value itself and a path this shape cannot resolve all state nothing here.
	if !single || proved.source.root != root || len(proved.source.fields) == 0 {
		return materialization{}, false
	}
	handed, ok := a.plainResult(declaration)
	if !ok || !handed.is(proved.element) {
		return materialization{}, false
	}
	// The operands are the ones the shape already proved, so the soundness premise
	// reads them instead of walking the copy's arguments a second time.
	operands := copyOperands{
		destination: copyReference{root: proved.destination},
		source:      proved.source,
	}
	if !a.copyOperandsSound(proved.copyCall, operands) {
		return materialization{}, false
	}
	// The field's own type has to be the plain slice and the plain element the
	// checker resolved for it. An alias over the slice or over the element is the
	// same type written differently, and this relation reads the spelling neither.
	field := proved.source.fields[len(proved.source.fields)-1]
	slice, ok := field.Type().(*types.Slice)
	if !ok || slice.Elem() != proved.element.basic {
		return materialization{}, false
	}
	return proved, true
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
// on, the fresh destination and the writes that fill it, the proved capacity when the
// make spelled it, and why no whole bound follows. It names the path the way the copy
// explanation does, from the checker's own objects, and it states no dimension,
// because the count is one field's length and no parameter dimension of this
// declaration names it.
func fieldMaterializationReason(name string, proved materialization) string {
	path := copyOperandName(proved.source)
	count := "len(" + path + ")"
	length := count
	premise := fieldRelationPremise
	writes := "copies exactly that many out of " + path + " into it once"
	if proved.slot {
		// The extra slot is the one the copy leaves, so the relation names both the
		// copies and the single store that fills it, and the condition that length
		// plus one is representable.
		length += "+1"
		premise = fieldRelationSlotPremise
		writes = "copies " + count + " of them out of " + path +
			" into it once and stores one more element at the index " + count
	}
	relation := premise + name + " builds one fresh destination of " + length + " " +
		proved.element.unit + ", " + writes + " and hands it back, so the destination's " +
		"length and capacity are both " + length + " and nothing else is written"
	if proved.capacity {
		relation += ", and the make spells that same len(" + path + ") as the capacity too"
	}
	return relation + "; " + fieldRelationNoBound + name + fieldRelationSilent
}
