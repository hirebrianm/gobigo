package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Check every condition and return, including paths skipped on some inputs.
// The body may start with short declarations and each guard may declare
// its own variables. A sequence of early returns may end with an
// else-if chain. Once an else appears, no statements may follow the chain.
// The results are a fixed number of fixed-width scalars, or the single
// predeclared builtin string.
func (a *analyzer) composeGuard(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil {
		return classification{}, false
	}
	list := declaration.Body.List
	prefix, first := guardStart(list)
	if first == nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	resultCount, returnsString := a.guardSignature(declaration, first.Cond)
	if resultCount == 0 {
		return classification{}, false
	}
	// Keep only the assumptions. Each path can be checked as we reach it.
	var assumptions []string
	accept := func(part classification) bool {
		if !constantPerEvaluation(part) {
			return false
		}
		assumptions = appendAssumptions(assumptions, part.assumptions...)
		return true
	}
	// Every return must carry the declared result count before it is
	// classified or indexed. A string return qualifies as a copy of one
	// fixed-size descriptor. The declaration proof is whole-body only, so it
	// never records a statement result for these returns and leaves their
	// standalone cost alone.
	acceptReturn := func(statement *ast.ReturnStmt) bool {
		if len(statement.Results) != resultCount {
			return false
		}
		if returnsString {
			return a.stringReturnQualifies(statement.Results[0])
		}
		return accept(a.classifyStatement(statement))
	}
	for _, decl := range list[:prefix] {
		if !accept(a.classifyStatement(decl)) {
			return classification{}, false
		}
	}
	list = list[prefix:]
	guards := 0
	declared := prefix > 0
	for {
		if len(list) == 0 {
			return classification{}, false
		}
		stmt := list[0]
		list = list[1:]
		if ret, ok := stmt.(*ast.ReturnStmt); ok {
			if len(list) != 0 || !acceptReturn(ret) {
				return classification{}, false
			}
			break
		}
		branch, ok := stmt.(*ast.IfStmt)
		if !ok || !isBooleanType(a.evidence.typeOf(branch.Cond)) {
			return classification{}, false
		}
		// An optional short declaration as the guard initializer.
		if branch.Init != nil {
			init, ok := branch.Init.(*ast.AssignStmt)
			if !ok || init.Tok != token.DEFINE || !accept(a.classifyStatement(init)) {
				return classification{}, false
			}
			declared = true
		}
		guarded := guardReturn(branch.Body)
		if guarded == nil || !accept(a.classifyExpr(branch.Cond)) || !acceptReturn(guarded) {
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
		if ret == nil || !acceptReturn(ret) {
			return classification{}, false
		}
		break
	}

	evidence, reason := guardExplanation(declaration.Name.Name, guards, declared, returnsString)
	if len(assumptions) > 0 {
		return conditionalConstant(evidence, assumptions, reason), true
	}
	return constant(evidence, reason), true
}

// Find the first guard before classifying any leading short declarations.
func guardStart(list []ast.Stmt) (int, *ast.IfStmt) {
	declared := 0
	for declared < len(list) {
		decl, ok := list[declared].(*ast.AssignStmt)
		if !ok || decl.Tok != token.DEFINE {
			break
		}
		declared++
	}
	if declared == len(list) {
		return 0, nil
	}
	guard, ok := list[declared].(*ast.IfStmt)
	if !ok {
		return 0, nil
	}
	return declared, guard
}

// guardReturn reports the one return of one block, or nil when the block is not
// exactly that. How many results the return carries is left to the caller,
// which knows the declared count and checks every return against it.
func guardReturn(statement ast.Stmt) *ast.ReturnStmt {
	block, ok := statement.(*ast.BlockStmt)
	if !ok || block == nil || len(block.List) != 1 {
		return nil
	}
	closing, _ := block.List[0].(*ast.ReturnStmt)
	return closing
}

// guardSignature returns the explicit result count, or zero for an unsupported
// signature. Only a single built-in string may use the descriptor-copy rule.
func (a *analyzer) guardSignature(declaration *ast.FuncDecl, condition ast.Expr) (resultCount int, returnsString bool) {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return 0, false
	}
	signature := function.Signature()
	if signature.Variadic() || signature.TypeParams().Len() != 0 {
		return 0, false
	}
	if !a.guardReceiverEligible(declaration, function) {
		return 0, false
	}
	if !a.guardParametersEligible(function, condition) {
		return 0, false
	}
	if guardScalarResults(signature) {
		return signature.Results().Len(), false
	}
	results := signature.Results()
	if results.Len() != 1 {
		return 0, false
	}
	declared := declaration.Type.Results
	if declared == nil || len(declared.List) != 1 || len(declared.List[0].Names) != 0 ||
		!a.isPredeclared(declared.List[0].Type, types.Typ[types.String]) {
		return 0, false
	}
	return 1, true
}

// guardScalarResults checks every result, including those after the first.
func guardScalarResults(signature *types.Signature) bool {
	results := signature.Results()
	for index := 0; index < results.Len(); index++ {
		result := results.At(index)
		if result.Name() != "" || !isFixedWidthScalar(result.Type()) {
			return false
		}
	}
	return true
}

// guardReceiverEligible checks that the declaration and the signature agree on
// the receiver and that passing the receiver takes fixed cost.
func (a *analyzer) guardReceiverEligible(declaration *ast.FuncDecl, function *types.Func) bool {
	if function.Signature().Recv() != nil {
		return declaration.Recv != nil && a.fixedCostReceiver(declaration, function)
	}
	return declaration.Recv == nil
}

// guardParametersEligible applies the guard's parameter rules: scalars, slices
// and strings pass in constant time, and any other reference needs a direct nil
// test in the condition.
func (a *analyzer) guardParametersEligible(function *types.Func, condition ast.Expr) bool {
	parameters := function.Signature().Params()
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

// stringReturnQualifies reports whether one guard return hands back a string
// without traversing its contents: a literal or a known string constant, or an
// existing string variable or field whose checked type is exactly the builtin
// string after aliases. Selectors, indexes, dereferences and calls beyond a
// rooted field path are not returned here.
func (a *analyzer) stringReturnQualifies(returned ast.Expr) bool {
	if a.fixedStringOperand(ast.Unparen(returned)) {
		return true
	}
	if a.rootedVariable(returned) == nil {
		return false
	}
	typ := a.evidence.typeOf(returned)
	return typ != nil && types.Identical(types.Unalias(typ), types.Typ[types.String])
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

func guardExplanation(name string, guards int, declared, returnsString bool) ([]string, string) {
	if returnsString {
		return guardStringExplanation(name, guards, declared)
	}
	switch {
	case declared:
		return []string{
			"the source bounds how many short declarations and conditions can run",
			"each short declaration, condition and possible return takes constant time",
		}, name + " takes Θ(1) time because the short declarations, tests and return have bounded cost"
	case guards == 1:
		return guardEvidence(), guardReason(name)
	default:
		return []string{
			"the source fixes the maximum number of conditions tested",
			"each condition and every possible return takes constant time",
		}, name + " tests a bounded number of conditions and executes one return, so the call takes Θ(1)"
	}
}

// stringReturnClause states what every guard return of a string result does.
const stringReturnClause = "every possible return copies one fixed-size string descriptor without traversing its contents"

func guardStringExplanation(name string, guards int, declared bool) ([]string, string) {
	switch {
	case declared:
		return []string{
			"the source bounds how many short declarations and conditions can run",
			"each short declaration and condition takes constant time, and " + stringReturnClause,
		}, name + " takes Θ(1) time because the short declarations and tests have bounded cost and every return copies one fixed-size string descriptor"
	case guards == 1:
		return []string{
			"the function tests one boolean condition without an initializer",
			"the second return follows the if or appears in its else block",
			"the condition has constant cost and " + stringReturnClause,
		}, name + " tests one condition and takes one of two paths. Each return copies one fixed-size string descriptor, so the call takes Θ(1)"
	default:
		return []string{
			"the source fixes the maximum number of conditions tested",
			stringReturnClause,
		}, name + " tests a bounded number of conditions and copies one fixed-size string descriptor, so the call takes Θ(1)"
	}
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
