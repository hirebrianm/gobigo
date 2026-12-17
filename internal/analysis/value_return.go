package analysis

import (
	"go/ast"
	"go/types"
)

// A direct return copies a fixed-size reference or descriptor. Record
// the proof only on the declaration and its one return statement.
func (a *analyzer) composeValueReturn(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
		return classification{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || !a.valueReturnInputs(declaration, function) || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	proof, ok := a.valueReturnProof(function.Signature(), closing.Results[0])
	if !ok {
		return classification{}, false
	}
	a.statements[closing] = proof
	return proof, true
}

func (a *analyzer) valueReturnInputs(declaration *ast.FuncDecl, function *types.Func) bool {
	signature := function.Signature()
	results := declaration.Type.Results
	if signature.Variadic() || signature.TypeParams().Len() != 0 || signature.Results().Len() != 1 ||
		!validDescriptorType(signature.Results().At(0).Type()) || results == nil ||
		len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return false
	}
	if signature.Recv() != nil && !a.fixedCostReceiver(declaration, function) {
		return false
	}
	for index := 0; index < signature.Params().Len(); index++ {
		if !validDescriptorValue(signature.Params().At(index).Type()) {
			return false
		}
	}
	return true
}

func (a *analyzer) valueReturnProof(signature *types.Signature, returned ast.Expr) (classification, bool) {
	if a.isNilLiteral(returned) && nilComparable(signature.Results().At(0).Type()) {
		return conditionalConstant([]string{
			"the checker resolved the returned expression to the predeclared nil",
			"the result is a fixed-size reference or descriptor, so the return copies it without traversing contents",
		}, []string{nilShadowAssumption},
			"return of the predeclared nil into a fixed-size reference or descriptor"), true
	}
	if !a.evidence.resolved(returned) || a.rootedVariable(returned) == nil {
		return classification{}, false
	}
	declared := types.Unalias(signature.Results().At(0).Type())
	if !types.Identical(types.Unalias(a.evidence.typeOf(returned)), declared) {
		return classification{}, false
	}
	evidence := []string{
		"the entire body is one return and performs no other work",
		"the returned expression is an existing variable or a chain of resolved fields",
		"the result has the declared type",
		"copying the fixed-size reference or descriptor does not traverse its contents",
	}
	if signature.Recv() != nil {
		evidence = append(evidence,
			"passing a pointer, a scalar or an empty struct takes constant time for this receiver")
	}
	return constant(evidence, "return of an existing reference or descriptor"), true
}

// rootedVariable follows only parenthesized wrappers and checker-resolved fields.
func (a *analyzer) rootedVariable(expr ast.Expr) *types.Var {
	for {
		switch node := expr.(type) {
		case *ast.ParenExpr:
			expr = node.X
		case *ast.SelectorExpr:
			selection := a.evidence.selections[node]
			if selection == nil || selection.Kind() != types.FieldVal {
				return nil
			}
			field, _ := selection.Obj().(*types.Var)
			if field == nil || !field.IsField() {
				return nil
			}
			expr = node.X
		case *ast.Ident:
			return a.objectOf(node)
		default:
			return nil
		}
	}
}

// Reject invalid direct component types left by checker recovery.
// Do not walk reachable values or recursively inspect type graphs.
func validDescriptorType(typ types.Type) bool {
	if typ == nil {
		return false
	}
	switch stored := underlyingOf(typ).(type) {
	case *types.Basic:
		return stored == types.Typ[types.String]
	case *types.Slice:
		return validDescriptorComponent(stored.Elem())
	case *types.Pointer:
		return validDescriptorComponent(stored.Elem())
	case *types.Chan:
		return validDescriptorComponent(stored.Elem())
	case *types.Map:
		return validDescriptorComponent(stored.Key()) && types.Comparable(stored.Key()) &&
			validDescriptorComponent(stored.Elem())
	case *types.Interface:
		for index := 0; index < stored.NumEmbeddeds(); index++ {
			if !validDescriptorComponent(stored.EmbeddedType(index)) {
				return false
			}
		}
		return stored.IsMethodSet()
	default:
		return false
	}
}

func validDescriptorValue(typ types.Type) bool {
	return isFixedWidthScalar(typ) || validDescriptorType(typ)
}

func validDescriptorComponent(typ types.Type) bool {
	return typ != nil && underlyingOf(typ) != types.Typ[types.Invalid]
}
