package analysis

import (
	"go/ast"
	"go/types"
)

// Unchecked files can shadow the conversion target.
const stringConversionShadow = "no unchecked source shadows the predeclared type string"

// A direct conversion of an existing string copies its fixed-size descriptor.
func (a *analyzer) composeStringConversion(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
		return classification{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || !a.stringConversionSignature(declaration, function) || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok || a.stringConversionVariable(function, call) == nil {
		return classification{}, false
	}
	// Each target gets its own classification, so no evidence slice or reason is
	// shared between the declaration, the return and the conversion.
	classify := func(reason string) classification {
		return conditionalConstant([]string{
			"the expression is one direct string conversion of the receiver or parameter itself",
			"the checker resolved that conversion to the predeclared string type",
			"the conversion copies a fixed-size descriptor without traversing the bytes",
		}, []string{stringConversionShadow}, reason)
	}
	class := classify("each invocation converts and returns one existing string")
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify("the return passes a fixed-size string descriptor")
	a.expressions[call] = classify("converting the string value reuses its bytes")
	return class, true
}

// Only a single receiver or parameter can supply the returned string.
func (a *analyzer) stringConversionSignature(declaration *ast.FuncDecl, function *types.Func) bool {
	signature := function.Signature()
	results := declaration.Type.Results
	if signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Results().Len() != 1 ||
		results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return false
	}
	if signature.Recv() != nil {
		return declaration.Recv != nil && len(declaration.Recv.List) == 1 &&
			len(declaration.Recv.List[0].Names) == 1 && signature.Params().Len() == 0 &&
			a.namedStringReceiver(function)
	}
	return signature.Params().Len() == 1 && signature.Params().At(0).Name() != ""
}

// Check ownership and genericity here. The operand check verifies the underlying type.
func (a *analyzer) namedStringReceiver(function *types.Func) bool {
	receiver := types.Unalias(function.Signature().Recv().Type())
	named, ok := receiver.(*types.Named)
	return ok && named.Obj().Pkg() == function.Pkg() && named.TypeParams().Len() == 0
}

// The conversion must read exactly the input that the signature identified.
func (a *analyzer) stringConversionVariable(function *types.Func, call *ast.CallExpr) *types.Var {
	if call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return nil
	}
	target, ok := call.Fun.(*ast.Ident)
	if !ok || !a.evidence.isConversion(target) || !a.isPredeclared(target, types.Typ[types.String]) {
		return nil
	}
	argument, ok := call.Args[0].(*ast.Ident)
	if !ok {
		return nil
	}
	variable := a.objectOf(argument)
	signature := function.Signature()
	input := signature.Recv()
	if input == nil {
		input = signature.Params().At(0)
	}
	if variable == nil || variable != input || underlyingOf(variable.Type()) != types.Typ[types.String] {
		return nil
	}
	return variable
}
