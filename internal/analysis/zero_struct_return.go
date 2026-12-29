package analysis

import (
	"go/ast"
	"go/types"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// zeroStructBoolReturnProof establishes the local cost of one
// `return T{}, false`, where the empty literal's own type is one plain
// package-level defined struct T the checker resolved, and the innermost
// enclosing function, method or closure declares two unnamed results, the first
// of that identical type and the second the predeclared bool: Θ(1) per execution,
// at the size this program has.
//
// The proof writes the zero value of one fixed type and copies one boolean. The
// type fixes how much that zero value takes, so for as long as the program is the
// program this analysis reads the work is a fixed number of fixed-size words, and
// no field is evaluated: a reference a field holds is zeroed and never followed,
// and the literal holds no element to charge. It says nothing about how often the
// statement is reached, the cost of the enclosing declaration, any deferred work,
// storage, allocation or the caller, and it only ever lands on a return no rule
// has already classified.
func (a *analyzer) zeroStructBoolReturnProof(node *syntax.Node, stmt ast.Stmt) (classification, bool) {
	closing, ok := stmt.(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 2 || a.unsound(node) {
		return classification{}, false
	}
	// One empty literal and the predeclared false, each written directly. A
	// populated literal charges elements this proof does not read, a call is work
	// of its own, and a name a declaration rebound denotes another object.
	literal, ok := closing.Results[0].(*ast.CompositeLit)
	if !ok || len(literal.Elts) != 0 || !a.evidence.resolved(literal) ||
		!a.objectIs(closing.Results[1], types.Universe.Lookup("false")) {
		return classification{}, false
	}
	// The checker's own object names the type on both sides, so an alias, a
	// generic instantiation and a conversion to another defined type all fail
	// here rather than comparing equal by spelling. The broken indexes alone do
	// not settle the layout: an unloaded import leaves a field an invalid type
	// with no diagnostic inside the spec, so the fields the zero value writes are
	// read themselves before the bound is offered.
	named, ok := a.evidence.typeOf(literal).(*types.Named)
	if !ok || !a.plainPackageStruct(named) || !a.fixedZeroLayout(named) {
		return classification{}, false
	}
	fields, ok := a.enclosingResults(stmt)
	if !ok || fields == nil || len(fields.List) != 2 ||
		len(fields.List[0].Names) != 0 || len(fields.List[1].Names) != 0 {
		return classification{}, false
	}
	// The first result is the literal's own type by the checker's object, and the
	// second is the predeclared bool spelled as a plain identifier the checker
	// resolved to the universe object, so an alias, a defined bool and a rebound
	// name all fail here rather than matching by type alone.
	if a.evidence.typeOf(fields.List[0].Type) != named ||
		!a.isPredeclared(fields.List[1].Type, types.Typ[types.Bool]) {
		return classification{}, false
	}
	return conditionalConstant([]string{
		"the checker resolved the returned literal to one plain package-level defined struct",
		"every field the zero value writes is a resolved fixed-width scalar, string or " +
			"descriptor, read through any nested by-value struct to its own fields",
		"the literal holds no element, so no element is charged and no field is evaluated",
		"the innermost enclosing function declares two unnamed results, the first of that " +
			"identical type and the second the predeclared bool",
		"the checker resolved the returned boolean to the predeclared false by identity",
		"writing the zero value of one fixed struct type and copying one boolean is a fixed " +
			"number of fixed-size words for this program, and no reference a field holds is " +
			"followed",
	}, []string{lockedGetterBoolShadowAssumption("false"), conversionTypeShadowAssumption("bool")},
		"return of one empty struct literal and the predeclared false is a fixed number of "+
			"fixed-size words"), true
}

// plainPackageStruct reports whether named is one plain package-level defined
// struct: a non-generic type the package declares at its top level, whose
// underlying is a struct the checker accepted.
//
// The scope test is what keeps a local type out. A type declared inside a function
// belongs to that function's own scope rather than the package's, so it is not a
// plain package-level declaration, in a generic function included. Whether or not
// such a type mentions the function's type parameters, the scope test refuses it.
// The two broken indexes catch a diagnostic the checker places inside a struct
// spec, which still leaves recovered fields behind, and a name a diagnostic
// reached, which carries its fault into every declaration derived from it. They
// are not enough on their own: an unloaded import leaves a field an invalid type
// with no diagnostic inside the spec, so fixedZeroLayout reads the fields the
// zero value writes before this proof offers its bound.
func (a *analyzer) plainPackageStruct(named *types.Named) bool {
	owner := named.Obj()
	if owner == nil || owner.Pkg() == nil || owner.Parent() != owner.Pkg().Scope() ||
		named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0 {
		return false
	}
	if a.evidence.brokenTypeNames[owner] {
		return false
	}
	structure, ok := underlyingOf(named).(*types.Struct)
	return ok && !a.evidence.brokenStructs[structure]
}

// fixedZeroLayout reports whether the zero value of named is a fixed number of
// fixed-size words this program fixes. The walk reads the fields the zero value
// writes: a nested by-value struct is entered and its own fields read the same
// way, while a pointer, slice, map, channel or interface field settles at one
// fixed-size descriptor or pointer.
//
// Neither the walk nor the runtime zeroing follows a descriptor or pointer field
// into the value it references: zeroing writes the descriptor or pointer and
// stops. validDescriptorValue still reads such a field's component types, so the
// walk fails closed on a component the checker could not resolve — an invalid
// type an unloaded import leaves behind carries no size this analysis can read —
// on a field of a shape the rules never size, on a name a checker diagnostic
// reached, and on a generic instantiation. The seen set enters every struct once,
// so a shared or recursive type is never descended into twice.
func (a *analyzer) fixedZeroLayout(named *types.Named) bool {
	structure, ok := underlyingOf(named).(*types.Struct)
	if !ok {
		return false
	}
	walk := zeroLayoutWalk{seen: map[*types.Struct]struct{}{}, broken: a.evidence.brokenTypeNames}
	return walk.structure(structure)
}

// zeroLayoutWalk is one descent over the by-value fields of a struct. seen keeps
// every struct it entered from being entered twice, and broken is the index of the
// type names a checker diagnostic reached, so the walk refuses a field naming one.
type zeroLayoutWalk struct {
	seen   map[*types.Struct]struct{}
	broken map[*types.TypeName]bool
}

// structure reads every field of one struct and enters each by-value struct field
// the same way. A struct already entered needs no second descent, so a shared or
// recursive type settles after a single visit.
func (w zeroLayoutWalk) structure(structure *types.Struct) bool {
	if _, done := w.seen[structure]; done {
		return true
	}
	w.seen[structure] = struct{}{}
	for index := 0; index < structure.NumFields(); index++ {
		if !w.field(structure.Field(index).Type()) {
			return false
		}
	}
	return true
}

// field reports whether one field's type is a shape the zero value writes as a
// fixed number of fixed-size words: a resolved fixed-width scalar or string, a
// fixed-size descriptor or pointer whose component types validDescriptorValue
// reads and whose referenced value neither the walk nor the zero value follows,
// or a by-value struct entered into its own fields. An invalid component, an
// unsupported shape, a broken name and a generic instantiation all fail closed.
func (w zeroLayoutWalk) field(typ types.Type) bool {
	typ = types.Unalias(typ)
	if typ == nil || underlyingOf(typ) == types.Typ[types.Invalid] {
		return false
	}
	if named, ok := typ.(*types.Named); ok {
		if w.broken[named.Obj()] || named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0 {
			return false
		}
	}
	if structure, ok := underlyingOf(typ).(*types.Struct); ok {
		return w.structure(structure)
	}
	return validDescriptorValue(typ)
}
