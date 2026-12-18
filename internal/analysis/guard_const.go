package analysis

import (
	"go/ast"
	"go/types"
)

// Check every condition and return, including paths skipped on some inputs.
// A sequence of early returns may end with an else-if chain. Once an else
// appears, no statements may follow the chain.
func (a *analyzer) composeGuard(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil {
		return classification{}, false
	}
	list := declaration.Body.List
	if len(list) == 0 {
		return classification{}, false
	}
	first, ok := list[0].(*ast.IfStmt)
	if !ok || !a.guardSignature(declaration, first.Cond) || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	// Keep only the assumptions. Each path can be checked as we reach it.
	var assumptions []string
	guards := 0
	accept := func(part classification) bool {
		if !constantPerEvaluation(part) {
			return false
		}
		assumptions = appendAssumptions(assumptions, part.assumptions...)
		return true
	}
	for {
		if len(list) == 0 {
			return classification{}, false
		}
		stmt := list[0]
		list = list[1:]
		if ret, ok := stmt.(*ast.ReturnStmt); ok {
			if len(list) != 0 || len(ret.Results) != 1 || !accept(a.classifyStatement(ret)) {
				return classification{}, false
			}
			break
		}
		branch, ok := stmt.(*ast.IfStmt)
		if !ok || branch.Init != nil || !isBooleanType(a.evidence.typeOf(branch.Cond)) {
			return classification{}, false
		}
		guarded := guardReturn(branch.Body)
		if guarded == nil || !accept(a.classifyExpr(branch.Cond)) || !accept(a.classifyStatement(guarded)) {
			return classification{}, false
		}
		guards++
		if branch.Else == nil {
			continue
		}
		if len(list) != 0 {
			return classification{}, false
		}
		if next, ok := branch.Else.(*ast.IfStmt); ok {
			list = []ast.Stmt{next}
			continue
		}
		ret := guardReturn(branch.Else)
		if ret == nil || !accept(a.classifyStatement(ret)) {
			return classification{}, false
		}
		break
	}

	var evidence []string
	var reason string
	if guards == 1 {
		evidence = guardEvidence()
		reason = guardReason(declaration.Name.Name)
	} else {
		evidence = []string{
			"the source fixes the maximum number of conditions tested",
			"each condition and every possible return takes constant time",
		}
		reason = declaration.Name.Name + " tests a bounded number of conditions and executes one return, so the call takes Θ(1)"
	}
	if len(assumptions) > 0 {
		return conditionalConstant(evidence, assumptions, reason), true
	}
	return constant(evidence, reason), true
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
