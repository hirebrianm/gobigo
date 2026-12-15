package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// recursionBase is the integer literal the base case returns. The other two literals
// the shape is written with are the ones the halving loop is written with, so they are
// matched by those same tokens and never by a name or by text inside a string.
const recursionBase = "0"

// composeRecursion lifts the inclusive Θ(1 + log₂ symbol) bound of one direct halving
// recursion to the declaration that holds it, and reports whether the shape is narrow
// enough for the lift to be sound.
//
// This is a declaration lift and not a traversal. Nothing walks the callee, no graph of
// calls is built, and the recurrence is never indexed as a leaf, so a function that
// calls itself is reasoned about from its own two statements and nothing else. The
// recursive call and the return that encloses it keep their own results from the
// ordinary call rules, which leave both unknown, and a caller of the declaration is
// never upgraded by this.
//
// The shape is exact. The body holds two direct statements, a guard whose branch
// returns the base case at once and a closing return of one plus the call of this same
// function on half of the declaration's own parameter. Anything else keeps whatever the
// ordinary composition reports.
func (a *analyzer) composeRecursion(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	parameter, function, ok := a.recursionSignature(declaration)
	if !ok {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 || !a.recursionGuardReturns(declaration, body[0], parameter) ||
		!a.recursionStepCloses(declaration, function, body[1], parameter) {
		return classification{}, false
	}
	dimension := halvingDimension(parameter)
	return logarithmic(
		recursionEvidence(dimension, parameter.Name(), function.Name()),
		dimension,
		recursionReason(dimension),
	), true
}

// recursionSignature requires one named parameter and one unnamed
// result, both resolved to the predeclared int.
func (a *analyzer) recursionSignature(declaration *ast.FuncDecl) (*types.Var, *types.Func, bool) {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || !scalarResult(function) {
		return nil, nil, false
	}
	signature := declaration.Type
	if signature == nil || signature.Params == nil || signature.Results == nil ||
		len(signature.Params.List) != 1 || len(signature.Results.List) != 1 ||
		len(signature.Results.List[0].Names) != 0 {
		return nil, nil, false
	}
	field := signature.Params.List[0]
	if len(field.Names) != 1 || field.Names[0].Name == "" || field.Names[0].Name == "_" {
		return nil, nil, false
	}
	integer := types.Typ[types.Int]
	if !a.isPredeclared(field.Type, integer) || !a.isPredeclared(signature.Results.List[0].Type, integer) {
		return nil, nil, false
	}
	parameter, ok := a.evidence.defs[field.Names[0]].(*types.Var)
	if !ok || parameter.Type() != integer {
		return nil, nil, false
	}
	return parameter, function, true
}

// recursionGuardReturns reports whether one statement is the base case and nothing
// else: a comparison of the declaration's own parameter against the integer literal
// one, whose one-statement branch returns the integer literal zero. An initializer, an
// else, a second statement in the branch and any other operand are all refused.
func (a *analyzer) recursionGuardReturns(declaration *ast.FuncDecl, statement ast.Stmt,
	parameter *types.Var) bool {
	branch, ok := statement.(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil {
		return false
	}
	condition, ok := branch.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.LEQ || !isIntegerLiteral(condition.Y, halvingGuard) {
		return false
	}
	read, ok := a.halvingVariable(condition.X, declaration)
	if !ok || read != parameter {
		return false
	}
	if branch.Body == nil || len(branch.Body.List) != 1 {
		return false
	}
	closing, ok := branch.Body.List[0].(*ast.ReturnStmt)
	return ok && len(closing.Results) == 1 && isIntegerLiteral(closing.Results[0], recursionBase)
}

// recursionStepCloses reports whether one statement is the closing return of the
// recursive step and nothing else: one plus a call of this very function object on the
// declaration's own parameter divided by the integer literal two.
//
// The callee and the dividend are both matched by the checker's identity with the
// declaration's own objects, so a call of another function, a method, a value that
// holds a function, a local of the parameter's name and a global of another name are
// all refused.
func (a *analyzer) recursionStepCloses(declaration *ast.FuncDecl, function *types.Func,
	statement ast.Stmt, parameter *types.Var) bool {
	closing, ok := statement.(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return false
	}
	operation, ok := closing.Results[0].(*ast.BinaryExpr)
	if !ok || operation.Op != token.ADD || !isIntegerLiteral(operation.X, halvingGuard) {
		return false
	}
	call, ok := operation.Y.(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok || callee != function {
		return false
	}
	argument, ok := call.Args[0].(*ast.BinaryExpr)
	if !ok || argument.Op != token.QUO || !isIntegerLiteral(argument.Y, halvingDivisor) {
		return false
	}
	dividend, ok := a.halvingVariable(argument.X, declaration)
	return ok && dividend == parameter
}

// recursionReason states why one direct halving recursion's inclusive time is
// logarithmic in the size its parameter is stated in, naming both the size and the
// scope.
func recursionReason(dimension Dimension) string {
	return "the body is the base case and one recursive step over the same integer parameter, so the " +
		"inclusive cost per invocation is Θ(1 + log₂ " + dimension.Symbol + ") where " + dimension.Definition
}

// recursionEvidence separates the constant work from the recursive call.
func recursionEvidence(dimension Dimension, parameter, name string) []string {
	edges := halvingFormula(dimension.Symbol)
	return []string{
		"the checker resolves the recursive call to " + name + " and both reads to its parameter " + parameter,
		"when " + parameter + " ≤ 1 the function returns zero immediately",
		"the comparison, division, addition and return take constant work around one recursive call, so T(" +
			parameter + ") = T(⌊" + parameter + "/2⌋) + Θ(1) for " + parameter + " > 1 over a constant base case",
		"the positive argument strictly decreases to one, giving exactly " + edges +
			" recursive edges and 1 + " + edges + " invocations",
		"halving stays within int range and the additions count at most one edge per input bit",
	}
}
