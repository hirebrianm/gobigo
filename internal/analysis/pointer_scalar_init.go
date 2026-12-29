package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A pointer-initialized value form initializes one value through a pointer
// parameter and returns the same pointer converted to point at a package-local
// defined type of the identical underlying type:
//
//	type Count int
//	func InitCount(x int, out *int) *Count { *out = x; return (*Count)(out) }
//
//	type Bytes []byte
//	func InitBytes(x []byte, out *[]byte) *Bytes { *out = x; return (*Bytes)(out) }
//
// The store writes one value, and the conversion and the return copy one fixed-size
// pointer whatever else the package holds, so a valid execution takes Θ(1). A
// fixed-width scalar states its width and a string or slice descriptor is
// fixed-size however long the value it names is, so neither bound depends on the
// length or the capacity of a descriptor. Nothing here proves the pointer is nonnil,
// and the proof claims no storage measure, no isolated expression and no caller
// claim.
//
// The shape is read as the types the source spells, because types.Identical erases
// an element alias: a pointer over a user alias of the value, a result over an
// alias of the target and a defined target whose own slice element is spelled
// through an alias all leave the rule, while the predeclared byte and rune aliases
// resolve to basic types and stay valid. The statement records are written only
// once the whole proof holds.
func (a *analyzer) composePointerScalarInit(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || declaration.Recv != nil || declaration.Name.Name == "_" {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	signature := function.Signature()
	if signature.Recv() != nil || signature.TypeParams().Len() != 0 || signature.Variadic() ||
		signature.Params().Len() != 2 || signature.Results().Len() != 1 {
		return classification{}, false
	}
	// One value first, a pointer to exactly that value second, each under its own
	// nonblank name, and one unnamed result.
	input, pointer := signature.Params().At(0), signature.Params().At(1)
	if input.Name() == "" || input.Name() == "_" || pointer.Name() == "" || pointer.Name() == "_" ||
		signature.Results().At(0).Name() != "" {
		return classification{}, false
	}
	if !isPointerInitValue(input.Type()) {
		return classification{}, false
	}
	// The pointee is read as the type itself, so a pointer declared over a user
	// alias of the value is refused rather than matched.
	pointed, ok := pointer.Type().(*types.Pointer)
	if !ok {
		return classification{}, false
	}
	if !isPointerInitValue(pointed.Elem()) || !types.Identical(pointed.Elem(), input.Type()) {
		return classification{}, false
	}
	// Exactly two statements: the store of the input through the pointer parameter,
	// and the return of the converted pointer.
	list := declaration.Body.List
	if len(list) != 2 {
		return classification{}, false
	}
	assign, ok := list[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return classification{}, false
	}
	closing, ok := list[1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	if a.objectOf(ast.Unparen(assign.Rhs[0])) != input {
		return classification{}, false
	}
	stored, ok := assign.Lhs[0].(*ast.StarExpr)
	if !ok || a.objectOf(stored.X) != pointer {
		return classification{}, false
	}
	target, ok := a.pointerScalarInitTarget(closing.Results[0], function)
	if !ok {
		return classification{}, false
	}
	result, ok := signature.Results().At(0).Type().(*types.Pointer)
	if !ok {
		return classification{}, false
	}
	// The result element is read the same way, so a result declared over an alias of
	// the target leaves the shape.
	if named, ok := result.Elem().(*types.Named); !ok || named != target {
		return classification{}, false
	}
	// Only the narrow width reading is the scalar family; everything else the rule
	// admits here is a fixed-size descriptor, and each writes its own sentences.
	if isPredeclaredFixedWidthScalar(input.Type()) {
		a.statements[assign] = pointerScalarInitStoreCost()
		a.statements[closing] = pointerScalarInitReturnCost()
		return constant(pointerScalarInitEvidence(), pointerScalarInitReason), true
	}
	a.statements[assign] = pointerDescriptorInitStoreCost()
	a.statements[closing] = pointerDescriptorInitReturnCost()
	return constant(pointerDescriptorInitEvidence(), pointerDescriptorInitReason), true
}

// pointerScalarInitTarget matches the returned conversion: one star over one name
// the checker resolved to a package-local, non-generic, non-alias defined type
// whose underlying type is the input's, converting the pointer parameter itself to
// exactly the declared result type. A slice target is read one layer deeper too,
// because types.Identical erases an element alias and would otherwise admit a
// target whose own element the input's reading refuses; a scalar target states a
// width and has no element, so that deeper reading changes no target the rule
// already accepted. A call, a generic, an alias, an aggregate, a foreign name and
// any name a checker diagnostic reaches are refused, because a recovered type
// alone does not show the declaration was sound. The broken-name index is consulted
// per name, so one faulty declaration elsewhere never vetoes another target.
func (a *analyzer) pointerScalarInitTarget(returned ast.Expr, function *types.Func) (*types.Named, bool) {
	call, ok := returned.(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 1 || !a.evidence.resolved(call) {
		return nil, false
	}
	// A parenthesized spelling is the same conversion, and a name denoting a
	// variable makes this a call however much it resembles one.
	star, ok := ast.Unparen(call.Fun).(*ast.StarExpr)
	if !ok {
		return nil, false
	}
	name, ok := star.X.(*ast.Ident)
	if !ok {
		return nil, false
	}
	typeName, ok := a.evidence.object(name).(*types.TypeName)
	if !ok || typeName.IsAlias() || a.evidence.brokenTypeNames[typeName] {
		return nil, false
	}
	target, ok := typeName.Type().(*types.Named)
	if !ok || target.TypeParams().Len() != 0 || target.Obj().Pkg() != function.Pkg() {
		return nil, false
	}
	signature := function.Signature()
	if !types.Identical(underlyingOf(target), signature.Params().At(0).Type()) ||
		a.objectOf(call.Args[0]) != signature.Params().At(1) {
		return nil, false
	}
	// The target's own element is read as the type the source spells, so a defined
	// slice over an aliased element leaves the shape. A scalar target's underlying
	// type is a basic type and never reaches this reading.
	if slice, ok := underlyingOf(target).(*types.Slice); ok &&
		!isPredeclaredFixedWidthScalarOrString(slice.Elem()) {
		return nil, false
	}
	if !types.Identical(a.evidence.typeOf(call), signature.Results().At(0).Type()) {
		return nil, false
	}
	return target, true
}

// isPredeclaredFixedWidthScalar reports whether a type is one of the fixed-width
// numeric or boolean types go/types resolves in its own Universe scope. A named
// type, a string and an aggregate are refused: only these state a width without a
// declaration the rule would have to read.
func isPredeclaredFixedWidthScalar(typ types.Type) bool {
	basic, ok := typ.(*types.Basic)
	if !ok || !isFixedWidthScalar(basic) {
		return false
	}
	typeName, ok := types.Universe.Lookup(basic.Name()).(*types.TypeName)
	return ok && types.Identical(typeName.Type(), basic)
}

// isPointerInitValue reports whether a type states a value the two statements copy
// in one fixed-size descriptor: a predeclared fixed-width scalar, the predeclared
// string, or an unnamed slice of either.
//
// Every layer is read as the type the source spells. A named type, an alias, a
// slice of anything but a predeclared scalar or the predeclared string and a
// nested slice are all refused: a name a package declares reaches the rule as an
// alias or a defined type rather than as a basic type, and the Universe lookup
// insists a predeclared name resolves to the very type go/types resolves there.
func isPointerInitValue(typ types.Type) bool {
	if isPredeclaredFixedWidthScalarOrString(typ) {
		return true
	}
	slice, ok := typ.(*types.Slice)
	return ok && isPredeclaredFixedWidthScalarOrString(slice.Elem())
}

// isPredeclaredFixedWidthScalarOrString is the width reading above widened to the
// predeclared string, whose descriptor is fixed-size however long its bytes are.
// The shared classifier answers the numeric and boolean half and the predeclared
// string is the one basic type this rule adds, so no second reading of the width
// policy stands here.
func isPredeclaredFixedWidthScalarOrString(typ types.Type) bool {
	if isPredeclaredFixedWidthScalar(typ) {
		return true
	}
	basic, ok := typ.(*types.Basic)
	return ok && basic == types.Typ[types.String]
}

// The two families write fixed sentences, spelled out once each so no bound is
// assembled from shared fragments. The scalar wording is the wording this rule has
// used since it was introduced, so widening the shape to descriptors changes no
// bound it already proved.

// pointerScalarInitStoreCost states the scalar store's own proof. The bound covers
// a valid pointer; nothing here proves the pointer is nonnil.
func pointerScalarInitStoreCost() classification {
	return constant([]string{
		"the destination is the pointee of the pointer parameter itself, matched by the checker's own object",
		"the stored value is the scalar parameter itself, one fixed-width value copied into one fixed-width pointee",
		"the store performs no call and follows nothing else",
	}, "store of one fixed-width scalar through the pointer parameter")
}

// pointerDescriptorInitStoreCost states the descriptor store's own proof over the
// same fixed-size pointer. The bound covers a valid pointer and says nothing about
// the length or the capacity of the value the descriptor names.
func pointerDescriptorInitStoreCost() classification {
	return constant([]string{
		"the destination is the pointee of the pointer parameter itself, matched by the checker's own object",
		"the stored value is the descriptor parameter itself, one fixed-size descriptor copied into one fixed-size pointee " +
			"whatever length or capacity the value it names holds",
		"the store performs no call and follows nothing else",
	}, "store of one fixed-size descriptor through the pointer parameter")
}

// pointerScalarInitReturnCost states the scalar return's own proof: a pointer
// conversion copies one pointer and traverses nothing the pointer refers to.
func pointerScalarInitReturnCost() classification {
	return constant([]string{
		"the returned expression converts the pointer parameter itself to the declared result type",
		"the conversion is genuine, not a call, and copies one fixed-size pointer",
	}, "return of the pointer parameter converted to a pointer to a local defined scalar type")
}

// pointerDescriptorInitReturnCost states the descriptor return's own proof, which
// one pointer conversion writes for either family.
func pointerDescriptorInitReturnCost() classification {
	return constant([]string{
		"the returned expression converts the pointer parameter itself to the declared result type",
		"the conversion is genuine, not a call, and copies one fixed-size pointer",
	}, "return of the pointer parameter converted to a pointer to a local defined type")
}

// pointerScalarInitEvidence names the facts the scalar declaration's bound rests on.
func pointerScalarInitEvidence() []string {
	return []string{
		"the body is exactly one store through the pointer parameter and one return of the converted pointer, and performs no other work",
		"the first parameter has a predeclared fixed-width numeric or boolean type and the second points to exactly that scalar",
		"the return converts the second parameter itself to the declared result, copying one fixed-size pointer to a package-local defined scalar type with the identical underlying type",
	}
}

// pointerDescriptorInitEvidence names the facts the descriptor declaration's bound
// rests on. It states neither the length nor the capacity of the value the
// descriptor names, because neither bound depends on either.
func pointerDescriptorInitEvidence() []string {
	return []string{
		"the body is exactly one store through the pointer parameter and one return of the converted pointer, and performs no other work",
		"the first parameter has the predeclared string or an unnamed slice of predeclared fixed-width scalar or string elements and the second points to exactly that descriptor",
		"the return converts the second parameter itself to the declared result, copying one fixed-size pointer to a package-local defined type with the identical underlying type",
	}
}

// pointerScalarInitReason states the scalar declaration's bound in one line.
const pointerScalarInitReason = "store of one fixed-width scalar through the pointer parameter and return of " +
	"the same pointer converted to a pointer to a local defined scalar type"

// pointerDescriptorInitReason states the descriptor declaration's bound in one line.
const pointerDescriptorInitReason = "store of one fixed-size descriptor through the pointer parameter and " +
	"return of the same pointer converted to a pointer to a local defined type"
