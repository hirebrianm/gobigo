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

// The by-value result initializes one value in place and copies it out, and
// the proof carries no assumption.
const (
	structProjectionDeclarationReason = "the only statement returns one keyed struct literal of fixed cost"
	structProjectionReturnReason      = "the return copies one keyed struct literal as one fixed-size value"
)

// structConstructorProof checks a free function returning &T{...} after
// valueReturnInputs has checked the signature. The local struct must have
// fixed-size fields, including those the literal leaves at their zero values.
// Match both field keys and parameters by checker object identity.
func (a *analyzer) structConstructorProof(function *types.Func, closing *ast.ReturnStmt) bool {
	// The shape check runs first, ahead of any map building: the one return
	// must be &T{...}; the element count belongs to the shared literal check.
	address, ok := closing.Results[0].(*ast.UnaryExpr)
	if !ok || address.Op != token.AND {
		return false
	}
	literal, ok := address.X.(*ast.CompositeLit)
	if !ok {
		return false
	}
	signature := function.Signature()
	if signature.Recv() != nil {
		return false
	}
	parameters, ok := namedParameters(signature)
	if !ok {
		return false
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
	return a.keyedLiteralElements(literal, structure, func(field *types.Var, value ast.Expr) bool {
		return a.constructorValue(value, field, parameters)
	})
}

// structProjectionProof handles a single keyed struct returned by value.
// The input and output structs must both have fixed-size fields.
func (a *analyzer) structProjectionProof(declaration *ast.FuncDecl, function *types.Func, closing *ast.ReturnStmt) bool {
	literal, ok := closing.Results[0].(*ast.CompositeLit)
	if !ok {
		return false
	}
	signature := function.Signature()
	if signature.Recv() != nil || signature.Variadic() || signature.TypeParams().Len() != 0 ||
		signature.Results().Len() != 1 {
		return false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return false
	}
	named, ok := types.Unalias(signature.Results().At(0).Type()).(*types.Named)
	if !ok || !a.isLocalNamedStruct(named, function) {
		return false
	}
	structure, ok := underlyingOf(named).(*types.Struct)
	if !ok {
		return false
	}
	// The literal must construct the declared result itself; the identical test
	// refuses any implicit conversion between the literal's type and the result.
	if !a.evidence.resolved(literal) || !types.Identical(types.Unalias(a.evidence.typeOf(literal)), named) {
		return false
	}
	parameters, ok := a.projectionParameters(signature, function)
	if !ok {
		return false
	}
	return a.keyedLiteralElements(literal, structure, func(field *types.Var, value ast.Expr) bool {
		return a.projectionValue(value, field, parameters)
	})
}

// namedParameters collects the function's parameters for identity matching,
// refusing the proof when any parameter is unnamed or blank: the literal's
// values can only come from parameters the rule can name.
func namedParameters(signature *types.Signature) (map[*types.Var]bool, bool) {
	params := signature.Params()
	parameters := make(map[*types.Var]bool, params.Len())
	for index := 0; index < params.Len(); index++ {
		param := params.At(index)
		if param.Name() == "" || param.Name() == "_" {
			return nil, false
		}
		parameters[param] = true
	}
	return parameters, true
}

// projectionParameters adds the by-value rule's type restriction to the shared
// name check: every parameter must carry fixed descriptor cost or be a local
// fixed-cost named struct passed by value.
func (a *analyzer) projectionParameters(signature *types.Signature, function *types.Func) (map[*types.Var]bool, bool) {
	parameters, ok := namedParameters(signature)
	if !ok {
		return nil, false
	}
	params := signature.Params()
	for index := 0; index < params.Len(); index++ {
		param := params.At(index)
		if validDescriptorValue(param.Type()) {
			continue
		}
		named, isNamed := types.Unalias(param.Type()).(*types.Named)
		if !isNamed || !a.isLocalNamedStruct(named, function) {
			return nil, false
		}
	}
	return parameters, true
}

// keyedLiteralElements checks that the composite literal holds at least one
// element and that every element is a keyed entry naming one direct field of
// structure, with keys and fields matched by checker object identity. The
// charge callback decides whether each element's value is admitted: the address
// rule charges it with constructorValue and the by-value rule with
// projectionValue.
func (a *analyzer) keyedLiteralElements(literal *ast.CompositeLit, structure *types.Struct,
	charge func(field *types.Var, value ast.Expr) bool) bool {
	if len(literal.Elts) == 0 {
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
		if !charge(variable, keyed.Value) {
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

// projectionValue charges one element value of a by-value literal. It admits
// everything constructorValue admits — a parameter of the field's exact type, a
// basic literal of a non-interface field, the predeclared true or false — and
// additionally one direct field read of a checked struct value parameter.
func (a *analyzer) projectionValue(value ast.Expr, field *types.Var, parameters map[*types.Var]bool) bool {
	if a.projectionFieldRead(value, field, parameters) {
		return true
	}
	return a.constructorValue(value, field, parameters)
}

// projectionFieldRead admits one selector reading a direct field of one of the
// function's struct value parameters. The selection must resolve, as the
// checker recorded it, to one field of the parameter's own struct type by
// object identity: no promotion, no pointer indirection, no nested step, and
// the field read must have the target field's exact type.
func (a *analyzer) projectionFieldRead(value ast.Expr, field *types.Var, parameters map[*types.Var]bool) bool {
	selector, ok := value.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	selection := a.evidence.selections[selector]
	if selection == nil || selection.Kind() != types.FieldVal || selection.Indirect() ||
		len(selection.Index()) != 1 {
		return false
	}
	read, ok := selection.Obj().(*types.Var)
	if !ok || !read.IsField() || !a.evidence.resolved(selector) {
		return false
	}
	base := a.objectOf(selector.X)
	if base == nil || !parameters[base] {
		return false
	}
	// projectionParameters already checked every parameter, so the base is
	// either a local fixed-cost named struct or a fixed descriptor. Only the
	// former yields a struct here, which keeps a pointer parameter out.
	structure, ok := underlyingOf(base.Type()).(*types.Struct)
	if !ok {
		return false
	}
	pos := selection.Index()[0]
	if pos < 0 || pos >= structure.NumFields() || structure.Field(pos) != read ||
		!types.Identical(read.Type(), field.Type()) {
		return false
	}
	return true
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

// The time bound covers the by-value result and all its inputs.
func structProjectionCost(reason string) classification {
	return constant([]string{
		"the function returns a single keyed literal and performs no other work",
		"passing the parameters by value copies a fixed number of scalars and descriptors",
		"each explicit key selects one direct field initialized from a parameter, a direct field of a struct parameter, or a literal or boolean constant",
		"each omitted field takes its zero value",
		"initializing and returning this fixed-size struct value makes a fixed number of copies and traverses none of the referenced data",
	}, reason)
}
