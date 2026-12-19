package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// Check every condition and return, including paths skipped on some inputs.
// The body may start with short declarations and each guard may declare
// its own variables. A sequence of early returns may end with an
// else-if chain. Once an else appears, no statements may follow the chain.
// Each unnamed result must be a fixed-width scalar or the built-in string.
func (a *analyzer) composeGuard(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil {
		return classification{}, false
	}
	list := declaration.Body.List
	prefix, first := guardStart(list)
	if first == nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	slots := a.guardSlots(declaration, first.Cond)
	if len(slots) == 0 {
		return classification{}, false
	}
	// Collect assumptions and evidence across all paths.
	var assumptions []string
	indexed := false
	views := false
	accept := func(part classification) bool {
		if !constantPerEvaluation(part) {
			return false
		}
		assumptions = appendAssumptions(assumptions, part.assumptions...)
		return true
	}
	// Require one expression per result, even when a single call could supply
	// a tuple. The descriptor-copy proof applies only to the declaration.
	acceptReturn := func(statement *ast.ReturnStmt) bool {
		if len(statement.Results) != len(slots) {
			return false
		}
		for position, isString := range slots {
			returned := statement.Results[position]
			if !isString {
				if !accept(a.classifyExpr(returned)) {
					return false
				}
				continue
			}
			switch node := ast.Unparen(returned).(type) {
			case *ast.IndexExpr:
				if !a.indexedStringRead(node) || !accept(a.classifyExpr(node.Index)) {
					return false
				}
				indexed = true
			case *ast.SliceExpr:
				if !isBuiltInString(a.evidence.typeOf(node)) {
					return false
				}
				bounds, ok := a.sliceViewLayers(node)
				if !ok {
					return false
				}
				assumptions = appendAssumptions(assumptions, bounds...)
				views = true
			default:
				if !a.stringReturnQualifies(node) {
					return false
				}
			}
		}
		return true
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

	evidence, reason := guardExplanation(declaration.Name.Name, guards, declared, slots)
	if indexed {
		evidence = append(evidence, indexedReadClause)
	}
	if views {
		evidence = append(evidence, substringViewClause)
	}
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

// guardSlots marks each built-in string result true and each scalar false.
// An unsupported signature returns nil. Check both syntax and type identity
// because a string alias has the same type but a different spelling.
func (a *analyzer) guardSlots(declaration *ast.FuncDecl, condition ast.Expr) []bool {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return nil
	}
	signature := function.Signature()
	if signature.Variadic() || signature.TypeParams().Len() != 0 {
		return nil
	}
	if !a.guardReceiverEligible(declaration, function) {
		return nil
	}
	if !a.guardParametersEligible(function, condition) {
		return nil
	}
	results := signature.Results()
	declared := declaration.Type.Results
	if results.Len() == 0 || declared == nil || len(declared.List) != results.Len() {
		return nil
	}
	slots := make([]bool, results.Len())
	for index, field := range declared.List {
		if len(field.Names) != 0 {
			return nil
		}
		result := results.At(index)
		if result.Name() != "" {
			return nil
		}
		if a.isPredeclared(field.Type, types.Typ[types.String]) {
			slots[index] = true
			continue
		}
		if a.resultTypeCause(field.Type) != "" {
			return nil
		}
		if !isFixedWidthScalar(result.Type()) {
			return nil
		}
	}
	return slots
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

// indexedReadClause names the extra cost of a string result that reads one
// slice element. It claims no safety for the index.
const indexedReadClause = "each indexed string result includes the cost of computing " +
	"its index and a bounds check"

// Describe the work of forming a view without promising bounds safety.
const substringViewClause = "each substring result does constant work per explicit bound and copies " +
	"one fixed-size descriptor sharing the bytes of an existing string"

// A constant, variable or field can supply a string descriptor directly.
func (a *analyzer) stringReturnQualifies(node ast.Expr) bool {
	if a.fixedStringOperand(node) {
		return true
	}
	return a.rootedVariable(node) != nil && isBuiltInString(a.evidence.typeOf(node))
}

// indexedStringRead reports whether a subscript reads one element of a slice
// whose element is the built-in string itself, reached through a plain variable
// or a verified field path, with a checked integer index. Nothing here says the
// index is in bounds; the caller still requires the cost of the index.
func (a *analyzer) indexedStringRead(index *ast.IndexExpr) bool {
	slice, ok := underlyingOf(a.evidence.typeOf(index.X)).(*types.Slice)
	if !ok || !isBuiltInString(slice.Elem()) || a.rootedVariable(index.X) == nil {
		return false
	}
	return isBuiltInString(a.evidence.typeOf(index)) && isInteger(a.evidence.typeOf(index.Index))
}

// Aliases preserve string identity. Defined types have their own identity.
func isBuiltInString(typ types.Type) bool {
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

// Preserve the existing explanations for scalar lists and single strings.
func guardExplanation(name string, guards int, declared bool, slots []bool) ([]string, string) {
	switch {
	case len(slots) == 1 && slots[0]:
		return guardStringExplanation(name, guards, declared)
	case slices.Contains(slots, true):
		return guardMixedExplanation(name, guards, declared)
	default:
		return guardScalarExplanation(name, guards, declared)
	}
}

func guardScalarExplanation(name string, guards int, declared bool) ([]string, string) {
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

// A result list can contain several strings.
const mixedReturnClause = "every returned value is a fixed-width scalar or a string copied as a " +
	"fixed-size descriptor without traversing its contents"

func guardMixedExplanation(name string, guards int, declared bool) ([]string, string) {
	switch {
	case declared:
		return []string{
			"the source bounds how many short declarations and conditions can run",
			"each short declaration and condition takes constant time, and " + mixedReturnClause,
		}, name + " takes Θ(1) time because the short declarations and tests have bounded cost and every returned value has constant cost"
	case guards == 1:
		return []string{
			"the function tests one boolean condition without an initializer",
			"the second return follows the if or appears in its else block",
			"the condition has constant cost and " + mixedReturnClause,
		}, name + " tests one condition and takes one of two paths. Each returned value costs Θ(1), so the call takes Θ(1)"
	default:
		return []string{
			"the source fixes the maximum number of conditions tested",
			mixedReturnClause,
		}, name + " tests a bounded number of conditions and returns values of fixed cost, so the call takes Θ(1)"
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
