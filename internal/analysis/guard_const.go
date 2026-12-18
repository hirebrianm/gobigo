package analysis

import (
	"go/ast"
	"go/types"
)

// composeGuard proves the condition and both possible returns separately.
// Only one return runs. Either path must have constant cost.
func (a *analyzer) composeGuard(declaration *ast.FuncDecl) (classification, bool) {
	// Cheap structural refusals come first, so a declaration that is not this
	// shape never costs a signature resolution or a scan of the diagnostics.
	body := declaration.Body
	if body == nil || len(body.List) == 0 || len(body.List) > 2 {
		return classification{}, false
	}
	ifStmt, ok := body.List[0].(*ast.IfStmt)
	if !ok || ifStmt.Init != nil || !isBooleanType(a.evidence.typeOf(ifStmt.Cond)) {
		return classification{}, false
	}
	if !a.guardSignature(declaration, ifStmt.Cond) {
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

// guardArms collects one guard's two returns: the one the guard holds, and the
// one an explicit else holds or the body falls through to. An else-if is
// refused rather than unwrapped into a second guard.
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
// exactly that. One result expression is asked for, so the shape is decided by
// the syntax alone.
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

// Scalars, slices and strings pass in constant time. Each use in the
// condition and returns still needs its own proof. Other references
// require a direct nil test in the condition.
func (a *analyzer) guardSignature(declaration *ast.FuncDecl, condition ast.Expr) bool {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return false
	}
	signature := function.Signature()
	if !scalarSignature(signature) {
		return false
	}
	if signature.Recv() != nil {
		if declaration.Recv == nil || !a.fixedCostReceiver(declaration, function) {
			return false
		}
	} else if declaration.Recv != nil {
		return false
	}
	parameters := signature.Params()
	var tested map[*types.Var]bool
	for index := 0; index < parameters.Len(); index++ {
		parameter := parameters.At(index)
		if name := parameter.Name(); name == "" || name == "_" {
			return false
		}
		if isFixedWidthScalar(parameter.Type()) || isSliceType(parameter.Type()) ||
			underlyingOf(parameter.Type()) == types.Typ[types.String] {
			continue
		}
		if tested == nil {
			tested = a.nilTestedParameters(condition)
		}
		if !nilComparable(parameter.Type()) || !tested[parameter] {
			return false
		}
	}
	return true
}

// Match by variable identity. A test of p.next says nothing about p itself.
func (a *analyzer) nilTestedParameters(condition ast.Expr) map[*types.Var]bool {
	tests := map[*types.Var]bool{}
	ast.Inspect(condition, func(node ast.Node) bool {
		binary, ok := node.(*ast.BinaryExpr)
		if !ok {
			return true
		}
		if operand, isTest := a.nilTestOperand(binary); isTest {
			if variable := a.objectOf(ast.Unparen(operand)); variable != nil {
				tests[variable] = true
			}
		}
		return true
	})
	return tests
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
