package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Only the declaration receives this proof. The guard returns nil before
// construction, so only the other path needs fixed-cost storage. Check the
// result counts before structConstructorProof indexes the first result.
func (a *analyzer) composeGuardConstructor(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 2 ||
		declaration.Recv != nil || declaration.Name == nil || declaration.Name.Name == "" ||
		declaration.Name.Name == "_" {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	signature := function.Signature()
	if signature.Recv() != nil || signature.Params().Len() != 1 {
		return classification{}, false
	}
	parameter := signature.Params().At(0)
	if parameter.Name() == "" || parameter.Name() == "_" {
		return classification{}, false
	}
	if _, isPointer := types.Unalias(parameter.Type()).(*types.Pointer); !isPointer {
		return classification{}, false
	}
	if !a.valueReturnInputs(declaration, function) {
		return classification{}, false
	}
	list := declaration.Body.List
	branch, ok := list[0].(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil {
		return classification{}, false
	}
	// Only an equality test against the predeclared nil qualifies, on either
	// side, and the tested operand must be the parameter itself by identity:
	// a field, another variable or a shadowed nil says nothing about it.
	binary, ok := ast.Unparen(branch.Cond).(*ast.BinaryExpr)
	if !ok || binary.Op != token.EQL {
		return classification{}, false
	}
	tested, ok := a.nilTestOperand(binary)
	if !ok || a.objectOf(ast.Unparen(tested)) != parameter {
		return classification{}, false
	}
	exit := guardReturn(branch.Body)
	if exit == nil || len(exit.Results) != 1 || !a.isNilLiteral(exit.Results[0]) {
		return classification{}, false
	}
	closing, ok := list[1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	if _, ok := a.structConstructorProof(declaration, function, closing); !ok {
		return classification{}, false
	}
	return guardConstructorCost(), true
}

func guardConstructorCost() classification {
	return conditionalConstant([]string{
		"the entire body is one nil test and one constructor return, and performs no other work",
		"the function tests one pointer parameter against the predeclared nil, comparing one fixed-size reference without traversing its contents",
		"when the test holds, the function returns the predeclared nil and performs no further work",
		"otherwise the constructor initializes a fixed number of fields, copying only fixed-size scalars or descriptors without traversing referenced data",
		"the result is one fixed-size pointer, so the return copies one pointer and does not copy the pointed-to value",
	}, []string{nilShadowAssumption, constructorStorageAssumption},
		"nil-guarded constructor returning nil or one pointer to a fixed-size struct value")
}
