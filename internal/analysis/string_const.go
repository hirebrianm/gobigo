package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/types"
)

// composeStringConst proves Θ(1) for a declaration whose whole body is one return of a compile-time string.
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
	if signature.Recv() != nil || signature.Variadic() || signature.TypeParams().Len() != 0 ||
		signature.Params().Len() != 0 || signature.Results().Len() != 1 {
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
	return constant([]string{
		"the only statement returns a string with a compile-time value",
		"the expression contains no calls or conversions",
	}, "the function returns "+outcome+" with no other work, so each invocation takes Θ(1)"), true
}
