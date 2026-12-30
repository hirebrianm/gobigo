package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A struct reset replaces the whole value behind one pointer receiver with a
// single positional struct literal of that receiver's own type:
//
//	type Reader struct{ s []byte; i int64; prevRune int }
//	func (r *Reader) Reset(b []byte) { *r = Reader{b, 0, -1} }
//
// The literal stores the method's own string or []byte parameter into the
// first field as one fixed-size descriptor and writes one fixed-width scalar
// literal into every other field, so the whole assignment copies a value the
// type fixes however long the input is, and performs no call, conversion or
// traversal. The proof covers valid receivers, claims no storage measure and
// says nothing about backing allocation.
//
// The rule refuses keyed literals, empty literals, any other target, a blank
// method name, blank fields, a first field that is not the parameter itself,
// derived descriptors, conversions, boxed values, calls, computed expressions,
// every malformed type and every name a checker diagnostic reached, in the
// declaration or behind one of the receiver's fields. A pointer-returning
// constructor that stores the receiver is a separate shape and stays outside
// it.
func (a *analyzer) composeStructReset(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || declaration.Recv == nil || declaration.Name.Name == "_" {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	if function.Signature().Results().Len() != 0 {
		return classification{}, false
	}
	param, receiver, structure, ok := a.descriptorSetterBase(declaration, function)
	if !ok {
		return classification{}, false
	}
	// The parameter is the predeclared string or an unnamed slice of the
	// predeclared byte. True aliases of either resolve to the very type
	// go/types resolves there and stay; a defined type of the same shape is a
	// different type and leaves the rule.
	if !isResetDescriptorParam(param.Type()) {
		return classification{}, false
	}
	list := declaration.Body.List
	if len(list) != 1 {
		return classification{}, false
	}
	assign, ok := list[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return classification{}, false
	}
	target, ok := assign.Lhs[0].(*ast.StarExpr)
	if !ok || a.objectOf(target.X) != receiver {
		return classification{}, false
	}
	literal, ok := assign.Rhs[0].(*ast.CompositeLit)
	if !ok {
		return classification{}, false
	}
	// The literal constructs the receiver's own element type, read through
	// aliases: the checker's type for the literal and the receiver's pointee
	// must be the same type, so an alias of the receiver resolves to it and a
	// local shadow of the name does not.
	pointer, ok := types.Unalias(receiver.Type()).(*types.Pointer)
	if !ok || !a.evidence.resolved(literal) ||
		!types.Identical(types.Unalias(a.evidence.typeOf(literal)), pointer.Elem()) {
		return classification{}, false
	}
	// The literal is positional and nonempty, so every field is supplied
	// exactly once in declaration order. The first element must denote the
	// parameter itself under the field's exact type; every other field is a
	// fixed-width scalar written from a numeric or signed integer literal.
	if !a.descriptorFirstPositionalElements(literal, structure, param) {
		return classification{}, false
	}
	// The proof reads the types the checker recovered, and a redeclared name
	// still leaves go/types holding a usable one, so a name a diagnostic
	// reached keeps the declaration unknown: the names the declaration spells,
	// receiver, parameter, literal included, and the names behind the
	// receiver's own fields, which a field's faulty name does not mark broken.
	if !a.structNamesAreSound(declaration, structure) {
		return classification{}, false
	}
	a.statements[assign] = structResetStoreCost()
	return constant(structResetEvidence(), structResetReason), true
}

// isResetDescriptorParam reports whether a parameter type is the predeclared
// string or an unnamed slice of the predeclared byte, read through the type the
// source spells: true aliases of either resolve to the very type go/types
// resolves there, while a defined type of the same shape is a different type.
// A component the checker left unresolved never reads equal to either.
func isResetDescriptorParam(typ types.Type) bool {
	switch stored := types.Unalias(typ).(type) {
	case *types.Basic:
		return stored == types.Typ[types.String]
	case *types.Slice:
		return types.Identical(stored.Elem(), types.Typ[types.Byte])
	default:
		return false
	}
}

// resetScalarLiteral charges one non-first field of the reset literal: the
// field must be a fixed-width scalar, and its value a resolved numeric or rune
// basic literal or a signed integer literal over one. A conversion, a call, a
// computed expression, a boxed value, a string literal and any unresolved
// spelling leave the rule.
func (a *analyzer) resetScalarLiteral(field *types.Var, value ast.Expr) bool {
	if !isFixedWidthScalar(field.Type()) || !a.evidence.resolved(value) {
		return false
	}
	switch node := value.(type) {
	case *ast.BasicLit:
		return isNumericLiteral(node)
	case *ast.UnaryExpr:
		return a.signedIntegerLiteral(node)
	default:
		return false
	}
}

// descriptorFirstPositionalElements reports whether one literal is the shared
// descriptor-first shape both rules accept: positional and nonempty, so every
// field is supplied exactly once in declaration order, the first field denoting
// the descriptor parameter itself under the field's exact type, and every other
// field a fixed-width scalar written from a numeric or signed integer literal.
// The literal and the structure must already be resolved.
func (a *analyzer) descriptorFirstPositionalElements(literal *ast.CompositeLit, structure *types.Struct,
	param *types.Var) bool {
	positional, elements := a.literalElements(literal, structure, func(field *types.Var, value ast.Expr) bool {
		if field != structure.Field(0) {
			return a.resetScalarLiteral(field, value)
		}
		return a.objectOf(ast.Unparen(value)) == param &&
			types.Identical(types.Unalias(field.Type()), types.Unalias(param.Type()))
	})
	return positional && elements
}

// structResetStoreCost states the store's own proof. The bound covers a valid
// receiver and says nothing about the length or the capacity of the value the
// first field's descriptor names.
func structResetStoreCost() classification {
	return constant([]string{
		"the destination is the pointee of the receiver pointer itself, on a valid receiver",
		"the stored value is one positional struct literal of the receiver's own type: one fixed-size " +
			"descriptor for the parameter, whatever length or capacity the value it names holds, and " +
			"one fixed-width scalar literal for every other field",
		"the literal performs a fixed number of stores independent of the length of the input and " +
			"traverses none of the data a field refers to",
	}, "store of one fixed-size struct value through the receiver pointer")
}

// structResetEvidence names the facts the declaration's bound rests on: the
// whole body, the fixed-size receiver, the positional literal of the receiver's
// own type, the descriptor first field, the scalar literals beside it, and the
// fixed store count the type fixes.
func structResetEvidence() []string {
	return []string{
		"the entire body is one assignment and performs no other work",
		"the receiver is a pointer to a non-generic struct this package declares, " +
			"so the method works through one fixed-size pointer",
		"the assignment writes the whole receiver value through the receiver pointer itself, " +
			"on a valid receiver",
		"the stored value is one positional struct literal of the receiver's own type, supplying " +
			"every field exactly once in declaration order",
		"the first field holds the method's own string or byte-slice parameter as one fixed-size " +
			"descriptor, whatever length or capacity the value it names holds",
		"every other field is a fixed-width scalar written from a numeric or signed integer literal",
		"the type fixes how many fields there are, so the assignment performs a fixed number of " +
			"stores independent of the length of the input, and traverses none of the data a field refers to",
	}
}

// structResetReason states the declaration's bound in one line.
const structResetReason = "the method stores one positional struct literal of its receiver's own type " +
	"through the receiver pointer, one fixed-size descriptor for the parameter and one fixed-width scalar " +
	"literal for every other field, so each invocation takes Θ(1)"

// A paired positional descriptor constructor is the free-function counterpart of
// the reset above: one named, non-blank, non-generic function taking a single
// string or []byte parameter and returning the address of one positional struct
// literal of the same descriptor-first shape, as the standard library readers do:
//
//	func NewReader(b []byte) *Reader { return &Reader{b, 0, -1} }
//
// The constructor rule already proves the declaration's conditional Θ(1) time.
// This rule adds the declaration's own logical storage record beside that bound:
// one logical call frame and the bounded temporaries of the literal beyond the
// inputs and the result, and the one fixed-size pointer the result holds, naming
// one newly constructed fixed-size struct whose descriptor field shares the
// input's existing bytes. The measures hold whatever length or capacity the
// input holds, so the empty input and shared storage state the same figures.
// They are established and unconditional even though the time bound is
// conditional on the storage assumption, and the record is the declaration's
// alone: the return statement keeps its own proof and states no storage.
//
// The element validation is the reset rule's own. Keyed and empty literals,
// methods, blank names, generics, a second parameter, a defined type of the same
// shape, conversions, computed expressions, boxed values, copies and arbitrary
// pointers stay outside it, as does any name a checker diagnostic reached, which
// the constructor rule refuses before this record is reached. No cumulative
// allocation, total, stack, lifetime, retention, escape or heap claim rides on
// the record.
func (a *analyzer) descriptorConstructorSpace(declaration *ast.FuncDecl, function *types.Func,
	closing *ast.ReturnStmt) *Space {
	signature := function.Signature()
	if declaration.Recv != nil || signature.Recv() != nil || signature.Variadic() ||
		signature.TypeParams().Len() != 0 || signature.Params().Len() != 1 ||
		function.Name() == "" || function.Name() == "_" {
		return nil
	}
	param := signature.Params().At(0)
	if param.Name() == "" || param.Name() == "_" || !isResetDescriptorParam(param.Type()) {
		return nil
	}
	// The literal is the constructor's own: the same single return of the address
	// of one composite literal the constructor proof just read, so the element
	// validation stays the reset rule's alone.
	address, ok := closing.Results[0].(*ast.UnaryExpr)
	if !ok || address.Op != token.AND {
		return nil
	}
	literal, ok := address.X.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	named, ok := types.Unalias(a.evidence.typeOf(literal)).(*types.Named)
	if !ok {
		return nil
	}
	structure, ok := underlyingOf(named).(*types.Struct)
	if !ok {
		return nil
	}
	if !a.descriptorFirstPositionalElements(literal, structure, param) {
		return nil
	}
	return descriptorConstructorStorage()
}

// The two facts the constructor's storage record states, one per measure. The
// output fact names the pointer and the struct it names, and says the descriptor
// field's bytes are the input's own: they are not copied and not counted again.
const (
	descriptorConstructorFrameFact = "one logical call frame and the bounded temporaries of the literal, " +
		"excluding the inputs and the result"
	descriptorConstructorOutputFact = "the one fixed-size pointer the result holds and the one newly " +
		"constructed fixed-size struct it names, whose descriptor field shares the input's existing " +
		"bytes, so no backing byte is counted again"
)

// descriptorConstructorStorage builds the record the paired positional descriptor
// constructor states: the two constant measures, established and unconditional,
// with no total, stack or cumulative allocation claim.
func descriptorConstructorStorage() *Space {
	return &Space{
		Additional: spaceMeasure([]string{descriptorConstructorFrameFact}),
		Output:     spaceMeasure([]string{descriptorConstructorOutputFact}),
		Scope:      SpaceScope,
		Evidence:   []string{descriptorConstructorFrameFact, descriptorConstructorOutputFact},
	}
}
