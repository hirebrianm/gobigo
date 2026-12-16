package analysis

import (
	"go/ast"
	"go/types"
)

// indexScanHelpers records only complete traversals proved in their
// defining file. Requiring a direct range excludes forwarding chains.
func (a *analyzer) indexScanHelpers(parsed *ast.File) {
	for _, declaration := range parsed.Decls {
		funcDecl, ok := declaration.(*ast.FuncDecl)
		if !ok || !hasDirectRange(funcDecl.Body) {
			continue
		}
		function, parameter, ok := a.scanDeclaration(funcDecl)
		if !ok {
			continue
		}
		class, ok := a.composeLoop(funcDecl)
		if !ok {
			continue
		}
		if !provedScanTraversal(class, parameter) {
			continue
		}
		a.scanHelpers[function] = true
	}
}

func hasDirectRange(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	for _, statement := range body.List {
		if _, ok := statement.(*ast.RangeStmt); ok {
			return true
		}
	}
	return false
}

// scanDeclaration checks the source spelling and resolved objects for
// both sides of a direct call. Each must have signature func([]int) int.
func (a *analyzer) scanDeclaration(decl *ast.FuncDecl) (*types.Func, *types.Var, bool) {
	function, ok := a.evidence.defs[decl.Name].(*types.Func)
	if !ok || !scalarResult(function) || decl.Type.TypeParams != nil {
		return nil, nil, false
	}
	signature := function.Signature()
	fields, parameters := decl.Type.Params, signature.Params()
	if fields == nil || len(fields.List) != 1 || parameters.Len() != 1 || len(fields.List[0].Names) != 1 {
		return nil, nil, false
	}
	parameter, ok := a.evidence.defs[fields.List[0].Names[0]].(*types.Var)
	if !ok || parameter == nil || parameter != parameters.At(0) {
		return nil, nil, false
	}
	if name := parameter.Name(); name == "" || name == "_" {
		return nil, nil, false
	}
	if !a.plainIntSlice(fields.List[0].Type) || !a.resultIsPlainInt(decl) {
		return nil, nil, false
	}
	return function, parameter, true
}

// provedScanTraversal requires an unconditional bound over the helper's
// own parameter. A conditional traversal cannot certify its caller.
func provedScanTraversal(class classification, parameter *types.Var) bool {
	bound := class.bound
	if !bound.Supported() || bound.Kind != Theta || bound.Growth != GrowthLinear {
		return false
	}
	if bound.Certainty != CertaintyEstablished || len(bound.Assumptions) > 0 {
		return false
	}
	if !hasEvidence(bound.Evidence) {
		return false
	}
	dimension := bound.Dimension
	if dimension.Name != parameter.Name() || dimension.Symbol != dimensionSymbolFor(parameter.Name()) {
		return false
	}
	if dimension.Definition != dimension.Symbol+" = len("+dimension.Name+")" {
		return false
	}
	return bound.Expression == linearExpression(dimension.Symbol)
}

// composeForwardedScan admits only a single return of a direct call that
// passes the caller's slice unchanged. Bind the cost to the caller's size.
func (a *analyzer) composeForwardedScan(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
		return classification{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return classification{}, false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return classification{}, false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok || !a.scanHelpers[callee] {
		return classification{}, false
	}
	caller, parameter, ok := a.scanDeclaration(declaration)
	if !ok || caller == callee {
		return classification{}, false
	}
	argument, ok := call.Args[0].(*ast.Ident)
	if !ok {
		return classification{}, false
	}
	passed, ok := a.evidence.object(argument).(*types.Var)
	if !ok || passed != parameter {
		return classification{}, false
	}
	// The helper was held to the same signature when it was indexed, so its one
	// parameter is the storage the caller's argument has to match.
	helper := callee.Signature().Params()
	if helper.Len() != 1 || !types.Identical(parameter.Type(), helper.At(0).Type()) {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	class := a.forwardedScanClass(callee.Name(), parameter)
	// The walk visits the return and call after the declaration.
	a.statements[closing] = class
	a.expressions[call] = class
	return class, true
}

func (a *analyzer) forwardedScanClass(name string, parameter *types.Var) classification {
	symbol := dimensionSymbolFor(parameter.Name())
	dimension := Dimension{
		Name:       parameter.Name(),
		Symbol:     symbol,
		Definition: symbol + " = len(" + parameter.Name() + ")",
	}
	evidence := []string{
		"the call resolves to " + name + " in " + a.calleeScope(),
		"the argument " + parameter.Name() + " is the caller's own slice parameter, and passing it copies " +
			"one slice descriptor and preserves its length",
		name + " completes one linear traversal, and its cost includes that traversal once",
	}
	reason := "the invocation forwards " + parameter.Name() + " to " + name + ", which completes one linear " +
		"traversal, so the whole call costs Θ(1 + " + symbol + ") where " + dimension.Definition
	return linear(evidence, dimension, reason)
}
