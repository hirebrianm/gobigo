package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The time bound assumes fixed-cost storage without predicting escape behavior.
const constructorStorageAssumption = "obtaining storage for this one fixed-size value succeeds and takes constant time, which this analysis cannot observe"

// The declaration and its return carry independent wording for the same proof,
// the way the address rule words its two targets.
const (
	structConstructorDeclarationReason = "the only statement returns the address of one keyed struct literal of fixed cost"
	structConstructorReturnReason      = "the return passes the address of one keyed struct literal as one pointer"
)

// structConstructorProof checks a free function returning &T{...} after
// valueReturnInputs has checked the signature. The local struct must have
// fixed-size fields, including those the literal leaves at their zero values.
// Match both field keys and parameters by checker object identity.
func (a *analyzer) structConstructorProof(function *types.Func, closing *ast.ReturnStmt) bool {
	// The shape check runs first, ahead of any map building: the one return
	// must be &T{...} with at least one element.
	address, ok := closing.Results[0].(*ast.UnaryExpr)
	if !ok || address.Op != token.AND {
		return false
	}
	literal, ok := address.X.(*ast.CompositeLit)
	if !ok || len(literal.Elts) == 0 {
		return false
	}
	signature := function.Signature()
	if signature.Recv() != nil {
		return false
	}
	params := signature.Params()
	parameters := make(map[*types.Var]bool, params.Len())
	for index := 0; index < params.Len(); index++ {
		param := params.At(index)
		if param.Name() == "" || param.Name() == "_" {
			return false
		}
		parameters[param] = true
	}
	pointer, ok := types.Unalias(signature.Results().At(0).Type()).(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := types.Unalias(a.evidence.typeOf(literal)).(*types.Named)
	if !ok || !a.isLocalNamedStruct(named, function) {
		return false
	}
	if !types.Identical(pointer.Elem(), named) {
		return false
	}
	structure, ok := underlyingOf(named).(*types.Struct)
	if !ok {
		return false
	}
	fields := make(map[*types.Var]bool, structure.NumFields())
	for index := 0; index < structure.NumFields(); index++ {
		fields[structure.Field(index)] = true
	}
	for _, element := range literal.Elts {
		keyed, ok := element.(*ast.KeyValueExpr)
		if !ok {
			return false
		}
		key, ok := keyed.Key.(*ast.Ident)
		if !ok {
			return false
		}
		variable, ok := a.evidence.uses[key].(*types.Var)
		if !ok || !variable.IsField() || !fields[variable] {
			return false
		}
		if !a.constructorValue(keyed.Value, variable, parameters) {
			return false
		}
	}
	return true
}

// isLocalNamedStruct reports whether named is a local non-generic named type
// that is a struct the checker accepted, with every field of fixed-cost shape.
// The locality test follows the receiver rule: the type belongs to the package
// the function is checked in.
func (a *analyzer) isLocalNamedStruct(named *types.Named, function *types.Func) bool {
	if named == nil || named.Obj() == nil || named.Obj().Pkg() == nil ||
		named.Obj().Pkg() != function.Pkg() ||
		named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0 {
		return false
	}
	return a.isFixedCostStruct(named)
}

// An exact-type parameter already holds the value the field needs. A
// literal assigned to an interface would introduce implicit boxing.
func (a *analyzer) constructorValue(expr ast.Expr, field *types.Var, parameters map[*types.Var]bool) bool {
	_, isInterface := underlyingOf(field.Type()).(*types.Interface)
	switch node := expr.(type) {
	case *ast.Ident:
		if !isInterface &&
			(a.objectIs(node, types.Universe.Lookup("true")) || a.objectIs(node, types.Universe.Lookup("false"))) {
			return true
		}
		variable := a.objectOf(expr)
		if variable == nil || !parameters[variable] || !a.evidence.resolved(expr) {
			return false
		}
		return types.Identical(variable.Type(), field.Type())
	case *ast.BasicLit:
		return !isInterface && a.evidence.resolved(expr)
	default:
		return false
	}
}

// Each target receives its own evidence and reason for the same conditional cost.
func structConstructorCost(reason string) classification {
	return conditionalConstant([]string{
		"the entire body is one return of the address of one struct literal and performs no other work",
		"every element names one direct field of the type by an explicit key, and every value is one of the parameters of the field's exact type, a basic literal of a non-interface field, or the predeclared true or false",
		"a field the literal does not name keeps its zero value, which the same fixed initialization writes",
		"the type fixes how many fields there are, and every field is a fixed-size scalar or descriptor, so the literal performs a fixed number of copies and traverses none of the data a field refers to",
		"the result is one fixed-size pointer, so the return copies one pointer and does not copy the pointed-to value",
	}, []string{constructorStorageAssumption}, reason)
}
