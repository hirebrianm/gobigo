package analysis

import (
	"go/ast"
	"go/types"
)

// composeGuard proves the condition and both possible returns separately.
// Only one return runs. Either path must have constant cost.
func (a *analyzer) composeGuard(declaration *ast.FuncDecl) (classification, bool) {
	// The cheap structural refusals come first, so a declaration that is not this
	// shape never costs a signature resolution or a scan of the diagnostics. An
	// empty body holds no if to guard, and reading body.List[0] of one panics.
	body := declaration.Body
	if body == nil || len(body.List) == 0 || len(body.List) > 2 {
		return classification{}, false
	}
	ifStmt, ok := body.List[0].(*ast.IfStmt)
	if !ok || ifStmt.Init != nil || !isBooleanType(a.evidence.typeOf(ifStmt.Cond)) {
		return classification{}, false
	}
	if !a.guardSignature(declaration) {
		return classification{}, false
	}
	arms, ok := guardArms(body, ifStmt)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	parts := [3]classification{a.classifyExpr(ifStmt.Cond),
		a.classifyStatement(arms[0]), a.classifyStatement(arms[1])}
	for _, part := range parts {
		if !constantPerEvaluation(part) {
			return classification{}, false
		}
	}
	return promote(guardEvidence(), guardReason(declaration.Name.Name), parts[:]...), true
}

// guardArms collects one guard's two returns: the one the guard holds, and the one
// an explicit else holds or the body falls through to. An else-if is an if rather
// than a block, so it is refused instead of unwrapped into a second guard, and a
// body holding both arms plus a third statement would have a third arm.
func guardArms(body *ast.BlockStmt, ifStmt *ast.IfStmt) ([2]*ast.ReturnStmt, bool) {
	missing := [2]*ast.ReturnStmt{}
	guarded := guardReturn(ifStmt.Body)
	if guarded == nil {
		return missing, false
	}
	if ifStmt.Else != nil {
		if len(body.List) != 1 {
			return missing, false
		}
		if other := guardReturn(ifStmt.Else); other != nil {
			return [2]*ast.ReturnStmt{guarded, other}, true
		}
		return missing, false
	}
	if len(body.List) != 2 {
		return missing, false
	}
	fallsTo, ok := body.List[1].(*ast.ReturnStmt)
	if !ok || len(fallsTo.Results) != 1 {
		return missing, false
	}
	return [2]*ast.ReturnStmt{guarded, fallsTo}, true
}

// guardReturn reports the one return of one block, or nil when the block is not
// exactly that. One result expression is asked for, so the shape is decided by the
// syntax and not by whatever diagnostics the checker happened to report.
func guardReturn(statement ast.Stmt) *ast.ReturnStmt {
	block, ok := statement.(*ast.BlockStmt)
	if !ok || block == nil || len(block.List) != 1 {
		return nil
	}
	closing, ok := block.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil
	}
	return closing
}

// guardSignature requires the signature the scalar rules already ask for — an
// ordinary non-generic function of no receiver with one unnamed fixed-width scalar
// result — plus the one condition this rule adds: every parameter must be named
// and hold a fixed-width scalar or a slice, because a rule that reads a
// parameter's width or its container says nothing about an unnamed one.
func (a *analyzer) guardSignature(declaration *ast.FuncDecl) bool {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || !scalarResult(function) {
		return false
	}
	parameters := function.Signature().Params()
	for index := 0; index < parameters.Len(); index++ {
		parameter := parameters.At(index)
		if name := parameter.Name(); name == "" || name == "_" ||
			!isFixedWidthScalar(parameter.Type()) && !isSliceType(parameter.Type()) {
			return false
		}
	}
	return true
}

func guardEvidence() []string {
	return []string{
		"the function tests one boolean condition without an initializer",
		"the second return follows the if or appears in its else block",
		"the condition and both scalar returns each have constant cost",
	}
}

func guardReason(caller string) string {
	return caller + " tests one condition and takes one of two paths. " +
		"The test and either return cost Θ(1), so the call takes Θ(1)"
}
