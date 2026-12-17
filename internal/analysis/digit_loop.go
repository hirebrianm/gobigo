package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// Support the conventional range of bases for integer digits.
const (
	digitMinRadix = 2
	digitMaxRadix = 36
)

type digitProof struct {
	loop      *ast.ForStmt
	dimension Dimension
	radix     string
}

// proveDigitLoop requires a fresh accumulator, a complete digit loop and a direct return.
func (a *analyzer) proveDigitLoop(declaration *ast.FuncDecl) (digitProof, bool) {
	body := declaration.Body
	if body == nil || len(body.List) != 3 || !a.integerSignature(declaration) ||
		a.declarationHasProblems(declaration) {
		return digitProof{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	accumulator, fresh := a.zeroedAccumulator(body.List[0], declaration, body.List[1])
	loop, isLoop := body.List[1].(*ast.ForStmt)
	if !ok || !fresh || accumulator == parameter || !isLoop || loop.Init != nil || loop.Post != nil {
		return digitProof{}, false
	}
	radix, ok := a.digitLoop(loop, parameter, accumulator)
	if !ok || !a.returnsAccumulator(body.List[2], accumulator) {
		return digitProof{}, false
	}
	if !constantPerExecution(a.classifyStatement(body.List[0])) ||
		!constantPerExecution(a.classifyStatement(body.List[2])) {
		return digitProof{}, false
	}
	return digitProof{loop: loop, dimension: halvingDimension(parameter), radix: radix}, true
}

func (a *analyzer) composeDigitLoop(declaration *ast.FuncDecl) (classification, bool) {
	proof, ok := a.proveDigitLoop(declaration)
	if !ok {
		return classification{}, false
	}
	return logarithmic(digitDeclarationEvidence(proof), proof.dimension, digitDeclarationReason(proof)), true
}

// digitLoopBound publishes the per-entry bound only for the loop covered by the declaration proof.
func (a *analyzer) digitLoopBound(loop *ast.ForStmt) (classification, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok {
		return classification{}, false
	}
	proof, ok := a.proveDigitLoop(declaration)
	if !ok || proof.loop != loop {
		return classification{}, false
	}
	return logarithmic(digitLoopEvidence(proof), proof.dimension, digitLoopReason(proof)), true
}

func (a *analyzer) digitLoop(loop *ast.ForStmt, parameter, accumulator *types.Var) (string, bool) {
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.GTR || a.objectOf(condition.X) != parameter ||
		!isIntegerLiteral(condition.Y, "0") || loop.Body == nil || len(loop.Body.List) != 2 {
		return "", false
	}
	radix, ok := a.radixStep(loop.Body.List[1], parameter)
	if !ok || !a.digitStep(loop.Body.List[0], parameter, accumulator, radix) {
		return "", false
	}
	if !constantPerExecution(a.classifyExpr(condition)) ||
		!constantPerExecution(a.classifyStatement(loop.Body.List[0])) ||
		!constantPerExecution(a.classifyStatement(loop.Body.List[1])) {
		return "", false
	}
	return radix, true
}

// digitStep accepts either a count or a sum of the discarded digits.
func (a *analyzer) digitStep(statement ast.Stmt, parameter, accumulator *types.Var, radix string) bool {
	if increment, ok := statement.(*ast.IncDecStmt); ok {
		return increment.Tok == token.INC && a.objectOf(increment.X) == accumulator
	}
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ADD_ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != accumulator {
		return false
	}
	operation, ok := assign.Rhs[0].(*ast.BinaryExpr)
	if !ok || operation.Op != token.REM || a.objectOf(operation.X) != parameter {
		return false
	}
	divisor, ok := digitRadix(operation.Y)
	return ok && divisor == radix
}

func (a *analyzer) radixStep(statement ast.Stmt, parameter *types.Var) (string, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.QUO_ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != parameter {
		return "", false
	}
	return digitRadix(assign.Rhs[0])
}

// digitRadix requires a decimal literal with no sign, prefix, separator or leading zero.
func digitRadix(expr ast.Expr) (string, bool) {
	literal, ok := expr.(*ast.BasicLit)
	if !ok || literal.Kind != token.INT {
		return "", false
	}
	radix, err := strconv.ParseInt(literal.Value, 10, 64)
	if err != nil || strconv.FormatInt(radix, 10) != literal.Value ||
		radix < digitMinRadix || radix > digitMaxRadix {
		return "", false
	}
	return literal.Value, true
}

func digitLoopEvidence(proof digitProof) []string {
	return []string{
		"a nonpositive input skips the body and still pays for one guard check",
		"each pass divides the same positive integer by " + proof.radix +
			", removing one digit and strictly decreasing the value toward zero",
		"the guard, accumulator update and division each take constant time on fixed-width integers",
		"the radix is fixed, so changing the logarithm to base two scales it by a constant factor",
	}
}

func digitDeclarationEvidence(proof digitProof) []string {
	return append(digitLoopEvidence(proof),
		"initializing and returning the accumulator take constant time and leave the input unchanged at loop entry")
}

func digitLoopReason(proof digitProof) string {
	return "one pass per base-" + proof.radix + " digit of a positive input takes Θ(" +
		logarithmicExpression(proof.dimension.Symbol) + ") per loop entry where " + proof.dimension.Definition
}

func digitDeclarationReason(proof digitProof) string {
	return "one digit loop with constant setup and return takes Θ(" +
		logarithmicExpression(proof.dimension.Symbol) + ") per invocation where " + proof.dimension.Definition
}
