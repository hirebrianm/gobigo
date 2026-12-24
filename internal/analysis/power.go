package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The setup leaves both inputs unchanged. Verify the full declaration
// before publishing the bound for either scope.
func (a *analyzer) composePower(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil || !a.resultIsPlainInt(declaration) ||
		a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 {
		return classification{}, false
	}
	base, exponent, ok := a.powerParameters(declaration)
	setup, isSetup := body[0].(*ast.AssignStmt)
	if !ok || !isSetup || setup.Tok != token.DEFINE || len(setup.Lhs) != 1 || len(setup.Rhs) != 1 {
		return classification{}, false
	}
	// The product must be a fresh int local.
	product, ok2 := a.freshIntegerLocal(setup.Lhs[0], types.Int)
	if !ok2 || !isIntegerLiteral(setup.Rhs[0], "1") {
		return classification{}, false
	}
	loop, ok := body[1].(*ast.ForStmt)
	if !ok || loop.Init != nil || loop.Post != nil || !a.powerLoop(loop, base, exponent, product) ||
		!a.returnsAccumulator(body[2], product) {
		return classification{}, false
	}
	// Keep the size symbol distinct from both other variables.
	size := halvingDimension(exponent)
	if size.Symbol == base.Name() || size.Symbol == product.Name() ||
		!constantPerExecution(a.classifyStatement(body[0])) ||
		!constantPerExecution(a.classifyStatement(body[2])) {
		return classification{}, false
	}
	a.statements[loop] = powerClass(size, true)
	// The verified shape also states the declaration's logical storage, proved
	// separately from the time bound and attached to the declaration's own
	// classification; the loop statement carries no storage measure.
	classified := powerClass(size, false)
	classified.space = fixedLocalSpace(powerReuseFact)
	return classified, true
}

// powerReuseFact is the clause this rule adds to the two storage facts every record
// shares: the loop reuses the base, the exponent and the product in place, updating
// the product only on the odd steps that multiply, so the passes add no storage.
const powerReuseFact = "every pass reuses the base, the exponent and the product in place, " +
	"so no pass adds storage"

// Accept grouped or separate parameters in base, exponent order.
func (a *analyzer) powerParameters(declaration *ast.FuncDecl) (*types.Var, *types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) == 0 || len(fields) > 2 {
		return nil, nil, false
	}
	var names []*ast.Ident
	for _, field := range fields {
		if !a.isPlainInt(field.Type) || len(field.Names) == 0 || len(field.Names) > 2 {
			return nil, nil, false
		}
		names = append(names, field.Names...)
	}
	if len(names) != 2 {
		return nil, nil, false
	}
	base, ok := a.evidence.defs[names[0]].(*types.Var)
	exponent, ok2 := a.evidence.defs[names[1]].(*types.Var)
	if !ok || !ok2 || base == nil || exponent == nil || names[0].Name == "_" ||
		names[1].Name == "_" || base == exponent {
		return nil, nil, false
	}
	return base, exponent, true
}

// Both paths must take constant time and reach the same shift. The guard admits exactly
// the positive exponents under any of the four spellings positiveGuard accepts. The
// low-bit test admits the odd exponents under either equivalent spelling powerParity
// accepts, and the shift under either spelling shiftStep accepts.
func (a *analyzer) powerLoop(loop *ast.ForStmt, base, exponent, product *types.Var) bool {
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || !a.positiveGuard(condition, exponent) || loop.Body == nil || len(loop.Body.List) != 3 {
		return false
	}
	choice, ok := loop.Body.List[0].(*ast.IfStmt)
	if !ok || choice.Init != nil || choice.Else != nil || choice.Body == nil || len(choice.Body.List) != 1 {
		return false
	}
	test, ok := choice.Cond.(*ast.BinaryExpr)
	if !ok || !a.powerParity(test, exponent) {
		return false
	}
	// Only the final shift may write to the exponent.
	if !a.shiftStep(loop.Body.List[2], exponent) {
		return false
	}
	if !a.powerAssign(choice.Body.List[0], product, base) || !a.powerAssign(loop.Body.List[1], base, base) {
		return false
	}
	return constantPerExecution(a.classifyExpr(condition)) &&
		constantPerExecution(a.classifyExpr(test)) &&
		constantPerExecution(a.classifyStatement(choice.Body.List[0])) &&
		constantPerExecution(a.classifyStatement(loop.Body.List[1])) &&
		constantPerExecution(a.classifyStatement(loop.Body.List[2]))
}

// Check both operands of the multiply or square by object identity.
func (a *analyzer) powerAssign(statement ast.Stmt, target, operand *types.Var) bool {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.MUL_ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != target {
		return false
	}
	return a.objectOf(assign.Rhs[0]) == operand
}

// The low-bit test selects the odd exponents: exponent&1 compared by == 1 or != 0 with
// the comparison literal on either side. Masking yields only zero or one, so both forms
// are equivalent, but the operator and the literal must pair, since == 0 or != 1 test
// the even exponents instead.
func (a *analyzer) powerParity(condition *ast.BinaryExpr, exponent *types.Var) bool {
	var literal string
	switch condition.Op {
	case token.EQL:
		literal = "1"
	case token.NEQ:
		literal = "0"
	default:
		return false
	}
	if a.powerMask(condition.X, exponent) && isIntegerLiteral(condition.Y, literal) {
		return true
	}
	return a.powerMask(condition.Y, exponent) && isIntegerLiteral(condition.X, literal)
}

// The mask keeps the operand order the proof uses, with object identity on the masked
// operand and the bare literal one on the other side.
func (a *analyzer) powerMask(expr ast.Expr, exponent *types.Var) bool {
	mask, ok := expr.(*ast.BinaryExpr)
	return ok && mask.Op == token.AND && a.objectOf(mask.X) == exponent && isIntegerLiteral(mask.Y, "1")
}

// Only the invocation includes setup and return.
func powerClass(size Dimension, loopEntry bool) classification {
	evidence, scope := powerEvidence(size.Symbol), "per loop entry"
	if !loopEntry {
		scope = "per invocation"
		evidence = append(evidence, "initializing and returning the product each take constant time")
	}
	return logarithmic(evidence, size, "square-and-multiply "+scope+" is Θ(1 + log₂ "+size.Symbol+
		") where "+size.Definition)
}

// Progress depends solely on the exponent.
func powerEvidence(symbol string) []string {
	return []string{
		"a nonpositive exponent skips the body after one guard check",
		"each pass shifts a positive exponent right by one bit, so the number of passes grows as 1 + log₂ " + symbol,
		"the tests, optional multiplication, squaring and shift each take constant time on fixed-width integers",
		"overflow in the product or base cannot affect the exponent or the loop guard",
	}
}
