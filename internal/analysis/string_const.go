package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/types"
)

// composeStringConst proves Θ(1) for a declaration whose whole body is one return of a compile-time string.
// A method qualifies when its single receiver passes at fixed cost.
func (a *analyzer) composeStringConst(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
		return classification{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return classification{}, false
	}
	signature := function.Signature()
	if signature.Variadic() || signature.TypeParams().Len() != 0 ||
		signature.Params().Len() != 0 || signature.Results().Len() != 1 {
		return classification{}, false
	}
	method := signature.Recv() != nil
	if method && !a.fixedCostReceiver(declaration, function) {
		return classification{}, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	returned := closing.Results[0]
	if value := a.evidence.types[returned].Value; value == nil || value.Kind() != gobconstant.String {
		return classification{}, false
	}
	// In isolation, min("a", "b") looks constant even if another file
	// declares an ordinary min function. Exclude all call syntax.
	for node := range ast.Preorder(returned) {
		switch node.(type) {
		case *ast.CallExpr, *ast.FuncLit:
			return classification{}, false
		}
	}
	outcome := "one compile-time string constant"
	if isStringLiteralReturn(closing) {
		outcome = "one string literal"
	}
	subject := "function"
	evidence := []string{
		"the only statement returns a string with a compile-time value",
		"the expression contains no calls or conversions",
	}
	if method {
		subject = "method"
		evidence = append(evidence, "passing a pointer, a scalar or an empty struct takes constant time for this receiver")
	}
	return constant(evidence, "the "+subject+" returns "+outcome+" with no other work, so each invocation takes Θ(1)"), true
}

// Check the receiver against both the declared type and the method signature.
func (a *analyzer) fixedCostReceiver(declaration *ast.FuncDecl, function *types.Func) bool {
	if declaration.Recv == nil || len(declaration.Recv.List) != 1 {
		return false
	}
	field := declaration.Recv.List[0]
	resolved := types.Unalias(a.evidence.typeOf(field.Type))
	if resolved == nil || !types.Identical(resolved, function.Signature().Recv().Type()) {
		return false
	}
	if named := receiverNamedType(resolved); named == nil || named.Obj().Pkg() != function.Pkg() {
		return false
	}
	if _, ok := resolved.(*types.Pointer); ok {
		return true
	}
	return isFixedWidthScalar(resolved) || isEmptyStruct(resolved)
}

// A failed type declaration can leave a name with an invalid underlying
// type, even when the method signature reports a pointer to that name.
func receiverNamedType(receiver types.Type) *types.Named {
	named, ok := types.Unalias(receiver).(*types.Named)
	if !ok {
		if pointer, isPointer := receiver.(*types.Pointer); isPointer {
			named, ok = types.Unalias(pointer.Elem()).(*types.Named)
		}
	}
	if !ok {
		return nil
	}
	if named.Obj() == nil || named.Obj().Pkg() == nil ||
		named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0 {
		return nil
	}
	underlying := named.Underlying()
	if underlying == nil || underlying == types.Typ[types.Invalid] {
		return nil
	}
	return named
}

// The value receiver rule covers only structs with no fields.
func isEmptyStruct(typ types.Type) bool {
	structure, ok := underlyingOf(typ).(*types.Struct)
	return ok && structure.NumFields() == 0
}
