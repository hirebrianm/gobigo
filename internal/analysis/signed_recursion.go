package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const zeroBaseCase = "at zero"

// Squaring reuses one recursive result. Two calls would change the recurrence.
func (a *analyzer) signedSquaringRecursion(declaration *ast.FuncDecl) (recursionFacts, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Recv != nil ||
		declaration.Type.TypeParams != nil {
		return recursionFacts{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	base, exponent, ok2 := a.powerParameters(declaration)
	body := declaration.Body.List
	if !ok || !ok2 || !a.resultIsPlainInt(declaration) || len(body) != 4 {
		return recursionFacts{}, false
	}
	step, ok := body[1].(*ast.AssignStmt)
	if !ok || step.Tok != token.DEFINE || len(step.Lhs) != 1 || len(step.Rhs) != 1 {
		return recursionFacts{}, false
	}
	// The product must come into one fresh local, which is not either parameter.
	part, ok := a.freshIntegerLocal(step.Lhs[0], types.Int)
	if !ok || part == base || part == exponent {
		return recursionFacts{}, false
	}
	if !a.signedZeroGuard(body[0], exponent, recursionOne) ||
		!a.signedRecursiveStep(step, function, base, exponent) ||
		!a.signedParityReturn(body[2], exponent, part) || !a.signedScaledReturn(body[3], base, part) {
		return recursionFacts{}, false
	}
	dimension := signedHalvingDimension(exponent)
	// One letter names one quantity, so the size yields to any other name in the body.
	if dimension.Symbol == base.Name() || dimension.Symbol == part.Name() {
		return recursionFacts{}, false
	}
	return recursionFacts{function: function, parameter: exponent, growth: GrowthLogarithmic,
		dimension: dimension}, true
}

func (a *analyzer) signedZeroGuard(statement ast.Stmt, parameter *types.Var, closing string) bool {
	branch, ok := statement.(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil || branch.Body == nil || len(branch.Body.List) != 1 {
		return false
	}
	condition, ok := branch.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.EQL || !isIntegerLiteral(condition.Y, recursionBase) ||
		a.objectOf(condition.X) != parameter {
		return false
	}
	returnStmt, ok := branch.Body.List[0].(*ast.ReturnStmt)
	return ok && len(returnStmt.Results) == 1 && isIntegerLiteral(returnStmt.Results[0], closing)
}

func (a *analyzer) signedRecursiveStep(step *ast.AssignStmt, function *types.Func,
	base, exponent *types.Var) bool {
	call, ok := step.Rhs[0].(*ast.CallExpr)
	if !ok || len(call.Args) != 2 || call.Ellipsis.IsValid() {
		return false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return false
	}
	if callee, ok := a.evidence.object(ident).(*types.Func); !ok || callee != function {
		return false
	}
	// The halving is a division by two and not a shift: a right shift of a negative
	// value fills with a one and does not head to zero.
	argument, ok := call.Args[1].(*ast.BinaryExpr)
	if !ok || argument.Op != token.QUO || !isIntegerLiteral(argument.Y, halvingDivisor) ||
		a.objectOf(argument.X) != exponent {
		return false
	}
	return a.objectOf(call.Args[0]) == base
}

func (a *analyzer) signedParityReturn(statement ast.Stmt, exponent, part *types.Var) bool {
	branch, ok := statement.(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil || branch.Body == nil || len(branch.Body.List) != 1 {
		return false
	}
	condition, ok := branch.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.EQL || !isIntegerLiteral(condition.Y, recursionBase) {
		return false
	}
	parity, ok := condition.X.(*ast.BinaryExpr)
	if !ok || parity.Op != token.REM || !isIntegerLiteral(parity.Y, halvingDivisor) ||
		a.objectOf(parity.X) != exponent {
		return false
	}
	returned, ok := returnedExpression(branch.Body.List[0])
	return ok && a.squareOf(returned, part)
}

// The odd branch multiplies the squared result by the unchanged base.
func (a *analyzer) signedScaledReturn(statement ast.Stmt, base, part *types.Var) bool {
	returned, ok := returnedExpression(statement)
	if !ok {
		return false
	}
	product, ok := returned.(*ast.BinaryExpr)
	if !ok || product.Op != token.MUL || a.objectOf(product.Y) != base {
		return false
	}
	return a.squareOf(product.X, part)
}

func returnedExpression(statement ast.Stmt) (ast.Expr, bool) {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return nil, false
	}
	return returnStatement.Results[0], true
}

func (a *analyzer) squareOf(expr ast.Expr, part *types.Var) bool {
	product, ok := expr.(*ast.BinaryExpr)
	return ok && product.Op == token.MUL && a.objectOf(product.X) == part && a.objectOf(product.Y) == part
}

func signedHalvingDimension(parameter *types.Var) Dimension {
	name := parameter.Name()
	symbol := halvingSymbolFor(name)
	return Dimension{
		Name:       name,
		Symbol:     symbol,
		Definition: signedHalvingDefinition(name, symbol),
	}
}

func signedHalvingDefinition(name, symbol string) string {
	return symbol + " = 1 + abs(" + name + ")"
}

// SignedHalvingSize checks that the size names the original parameter and
// measures its mathematical magnitude, including for the minimum signed int.
func (d Dimension) SignedHalvingSize() bool {
	if !isIdentifier(d.Name) || d.Symbol != halvingSymbolFor(d.Name) {
		return false
	}
	return d.Definition == signedHalvingDefinition(d.Name, d.Symbol)
}

func signedHalvingFormula(symbol string) string { return "⌈log₂ " + symbol + "⌉" }

func signedFrames(symbol string) string { return "1 + " + signedHalvingFormula(symbol) }

func signedRecursionReason(dimension Dimension) string {
	return "one recursive call halves the magnitude at each step, so time per invocation is Θ(" +
		logarithmicExpression(dimension.Symbol) + ") where " + dimension.Definition
}

func signedRecursionEvidence(dimension Dimension, parameter, name string) []string {
	return []string{
		name + " returns at zero. Every other invocation makes one direct call to itself with " + parameter + "/2",
		"Go integer division truncates toward zero and strictly reduces the magnitude, even for the minimum int",
		"the absolute value in the size definition is mathematical. The program never needs to negate the input",
		"there are exactly " + signedHalvingFormula(dimension.Symbol) + " halvings and " +
			signedFrames(dimension.Symbol) + " calls including the base case",
		"each call does constant work around its child. Arithmetic on the way back cannot affect the call count",
	}
}
