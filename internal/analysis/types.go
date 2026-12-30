package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// isComparison reports whether an operator compares two values.
func isComparison(op token.Token) bool {
	switch op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		return true
	default:
		return false
	}
}

// isArithmetic reports whether an operator computes a value from its operands.
func isArithmetic(op token.Token) bool {
	switch op {
	case token.ADD, token.SUB, token.MUL, token.QUO, token.REM,
		token.AND, token.OR, token.XOR, token.AND_NOT,
		token.SHL, token.SHR:
		return true
	default:
		return false
	}
}

// isSliceType reports whether a type is a slice.
//
// The assertion is on the checked type, not on the source spelling: a named
// type whose underlying type is a slice is reported by Unalias and by its
// underlying type, so the rule accepts what the runtime actually stores.
func isSliceType(typ types.Type) bool {
	if typ == nil {
		return false
	}
	_, ok := underlyingOf(typ).(*types.Slice)
	return ok
}

// isFixedWidthScalar reports whether a checked type is a scalar of fixed width.
//
// Integer, float, complex, boolean, and rune types all occupy a fixed number of
// bytes, so an operation on one takes a fixed number of machine steps. String is
// excluded by the same test: it is not numeric and not boolean, and its length
// varies with its value, so a copy or a comparison of one can cost whatever its
// operands cost. An interface, a map, a channel, a function, a pointer, a slice,
// an array, and a struct are excluded because they are not scalar of a fixed
// width, which is a narrower statement than that their cost is unbounded: an
// array, say, has a size its type fixes, but the rules cover none of these
// shapes.
func isFixedWidthScalar(typ types.Type) bool {
	if typ == nil {
		return false
	}
	basic, ok := underlyingOf(typ).(*types.Basic)
	if !ok {
		return false
	}
	info := basic.Info()
	return info&types.IsNumeric != 0 || info&types.IsBoolean != 0
}

// isBooleanType includes named booleans and aliases.
func isBooleanType(typ types.Type) bool {
	if typ == nil {
		return false
	}
	basic, ok := underlyingOf(typ).(*types.Basic)
	return ok && basic.Info()&types.IsBoolean != 0
}

// underlyingOf returns the type the runtime actually stores, with aliases and
// named types resolved down to it.
//
// Unalias matters because a type alias is the same type written differently, and
// the underlying type matters because the rules ask what the runtime stores, not
// how the source named it. The loop covers a chain of named types — type A B,
// type B int — where one step reaches another name rather than the base type.
func underlyingOf(typ types.Type) types.Type {
	if typ == nil {
		return nil
	}
	resolved := types.Unalias(typ)
	for {
		named, ok := resolved.(*types.Named)
		if !ok {
			return resolved
		}
		resolved = types.Unalias(named.Underlying())
	}
}

// typeRestsOnBrokenName reports whether one checked type is an alias or a named
// type whose own name the broken-name index reaches. The scalar rules rest on the
// recovered type alone, and a declaration the checker rejected still leaves
// go/types holding a usable type for the name, so the index is what shows the
// source declared that name soundly. The name is read before unaliasing, for the
// reason wordTypeIsBroken states: the underlying type may be sound while the name
// is faulty.
func (a *analyzer) typeRestsOnBrokenName(typ types.Type) bool {
	return len(a.evidence.brokenTypeNames) != 0 && wordTypeIsBroken(&a.evidence, typ)
}

// soundScalarType reports whether one checked type is the fixed-width scalar a
// proof rests on. Both halves are evidence, and neither alone is enough: the
// checker has to establish a fixed width, and the broken-name index has to reach
// no name the type is written as, because a declaration the checker rejected
// still leaves go/types holding a usable type for it. The refusal is one decision
// and not one per rule: every gate that asks for a width on behalf of a
// declaration — a parameter, a receiver, a declared local, an indexed element, a
// store target — rests on these two halves. A parameter and a receiver read this
// test; a rule that states a more precise cause spells the two halves out to name
// the rejected name.
//
// resolvedScalar stays the pure width question. An operand is classified on its
// own, and the rules that read one state a more precise refusal for a rejected
// name than the width gate's does, so a name the index reaches has to be
// refused there and not here.
func (a *analyzer) soundScalarType(typ types.Type) bool {
	return isFixedWidthScalar(typ) && !a.typeRestsOnBrokenName(typ)
}

// resolvedScalar reports whether an expression is a resolved fixed-width scalar.
//
// Both halves are required. The checker must have established a type — an
// unresolved operand has none, and a rule that depends on an operand's width
// cannot be applied to one — and that type must be a fixed-width scalar. An
// expression whose result type happens to be int is not thereby supported: the
// rules that follow ask about the operands too.
func (a *analyzer) resolvedScalar(expr ast.Expr) bool {
	if !a.evidence.resolved(expr) {
		return false
	}
	return isFixedWidthScalar(a.evidence.typeOf(expr))
}

// isScalarValue reports whether an expression denotes a fixed-width scalar
// value, without requiring the checker to have typed it as an expression.
//
// It is used where the operand is a variable rather than a computed expression,
// so the question is what the variable holds.
func (a *analyzer) isScalarValue(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return a.resolvedScalar(expr)
	}
	object := a.evidence.object(ident)
	variable, ok := object.(*types.Var)
	if !ok {
		return a.resolvedScalar(expr)
	}
	return a.soundScalarType(variable.Type())
}

// declaredInteger resolves the index variable by object identity. Callers
// check for a single-name short declaration and validate the initializer.
func (a *analyzer) declaredInteger(init *ast.AssignStmt) (*types.Var, bool) {
	index := a.objectOf(init.Lhs[0])
	if index == nil || !isInteger(index.Type()) {
		return nil, false
	}
	return index, true
}

// isValueReference reports whether an expression is a plain reference to a value
// rather than an operation that performs work.
//
// It is what lets the rules tell the two kinds of sub-expression apart. The base
// of an index and the argument of len name a container, and reading such a
// reference is a load of the value the variable holds. An index's index, or any
// other operand, is an operand of the operation and is classified as one.
func (a *analyzer) isValueReference(expr ast.Expr) bool {
	switch node := expr.(type) {
	case *ast.Ident:
		_, ok := a.evidence.object(node).(*types.Var)
		return ok
	case *ast.SelectorExpr:
		return a.evidence.isResolvedSelector(node) && a.isValueReference(node.X)
	case *ast.ParenExpr:
		return a.isValueReference(node.X)
	case *ast.StarExpr:
		return a.isValueReference(node.X)
	default:
		return false
	}
}

// referenceClassification accounts for an expression used as the container of an
// operation rather than as an operand of one.
//
// A plain reference is a load of the value the variable holds, and the container's
// type does not make that load scale with an input: a slice's length and a map's
// header both live in fixed-size descriptors. What *can* hide cost is a
// sub-expression that performs work — a call, an index, an arithmetic operation —
// and those are classified normally, so whether they are supported or not, and
// whatever they depend on, is carried into the enclosing operation rather than
// dropped.
func (a *analyzer) referenceClassification(expr ast.Expr) classification {
	if a.isValueReference(expr) {
		return constant(
			[]string{"the expression is a plain reference to a value the checker resolved"},
			"read of a referenced value",
		)
	}
	return a.classifyExpr(expr)
}

// sameWidthClass reports whether two operands belong to the same fixed-width
// scalar class.
//
// Go does not mix integer and floating-point operands in one arithmetic
// operation, so an operation whose operands span the classes is not the
// operation the rule describes. Comparing across classes is legal and is
// handled by the comparison rule instead.
func (a *analyzer) sameWidthClass(left, right ast.Expr) bool {
	return scalarClass(a.evidence.typeOf(left)) == scalarClass(a.evidence.typeOf(right))
}

// scalarClass names the arithmetic class a scalar type belongs to.
func scalarClass(typ types.Type) int {
	basic, ok := underlyingOf(typ).(*types.Basic)
	if !ok {
		return 0
	}
	info := basic.Info()
	switch {
	case info&types.IsInteger != 0:
		return 1
	case info&types.IsFloat != 0:
		return 2
	case info&types.IsComplex != 0:
		return 3
	case info&types.IsBoolean != 0:
		return 4
	default:
		return 0
	}
}
