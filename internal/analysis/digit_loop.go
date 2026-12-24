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

// digitForm records which supported body the proof recognized. The right-shift form moves the
// parameter right by the bare literal one and carries no radix; the division form does.
type digitForm struct {
	radix      string
	rightShift bool
}

type digitProof struct {
	loop      *ast.ForStmt
	dimension Dimension
	form      digitForm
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
	form, ok := a.digitLoop(loop, parameter, accumulator)
	if !ok || !a.returnsAccumulator(body.List[2], accumulator) {
		return digitProof{}, false
	}
	if !constantPerExecution(a.classifyStatement(body.List[0])) ||
		!constantPerExecution(a.classifyStatement(body.List[2])) {
		return digitProof{}, false
	}
	return digitProof{loop: loop, dimension: halvingDimension(parameter), form: form}, true
}

// The verified shape also states the declaration's logical storage, proved separately
// from the time bound and attached to the declaration's own classification; the loop
// statement carries no storage measure.
func (a *analyzer) composeDigitLoop(declaration *ast.FuncDecl) (classification, bool) {
	proof, ok := a.proveDigitLoop(declaration)
	if !ok {
		return classification{}, false
	}
	classified := logarithmic(digitDeclarationEvidence(proof), proof.dimension, digitDeclarationReason(proof))
	classified.space = fixedLocalSpace(digitReuseFact)
	return classified, true
}

// digitReuseFact is the clause this rule adds to the two storage facts every record
// shares: every pass of either body updates the one accumulator and the parameter in
// place, so the passes add no storage to the constant working set.
const digitReuseFact = "every pass reuses that same fixed-width int accumulator and parameter in place, " +
	"so no pass adds storage"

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

// digitLoop accepts the count-first bit-length body, which shifts the parameter right by the
// bare literal one, and the fixed-base digit body, which divides the parameter by a radix literal.
// Its guard admits exactly the positive integers under any of the four spellings
// positiveGuard accepts.
func (a *analyzer) digitLoop(loop *ast.ForStmt, parameter, accumulator *types.Var) (digitForm, bool) {
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || !a.positiveGuard(condition, parameter) || loop.Body == nil || len(loop.Body.List) != 2 {
		return digitForm{}, false
	}
	var form digitForm
	if a.shiftStep(loop.Body.List[1], parameter) {
		form.rightShift = true
		if !a.digitCountStep(loop.Body.List[0], accumulator) {
			return digitForm{}, false
		}
	} else {
		radix, ok := a.radixStep(loop.Body.List[1], parameter)
		if !ok || !a.digitStep(loop.Body.List[0], parameter, accumulator, radix) {
			return digitForm{}, false
		}
		form.radix = radix
	}
	if !constantPerExecution(a.classifyExpr(condition)) ||
		!constantPerExecution(a.classifyStatement(loop.Body.List[0])) ||
		!constantPerExecution(a.classifyStatement(loop.Body.List[1])) {
		return digitForm{}, false
	}
	return form, true
}

// digitStep accepts either a count or a sum of the discarded digits.
func (a *analyzer) digitStep(statement ast.Stmt, parameter, accumulator *types.Var, radix string) bool {
	if a.digitCountStep(statement, accumulator) {
		return true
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

// digitCountStep accepts only the bare increment that counts passes, never a sum.
func (a *analyzer) digitCountStep(statement ast.Stmt, accumulator *types.Var) bool {
	increment, ok := statement.(*ast.IncDecStmt)
	return ok && increment.Tok == token.INC && a.objectOf(increment.X) == accumulator
}

// shiftStep accepts only the parameter's own right shift by the bare literal one, written
// either as the compound n >>= 1 or as the plain assignment n = n >> 1 with the same
// parameter on both sides.
func (a *analyzer) shiftStep(statement ast.Stmt, parameter *types.Var) bool {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != parameter {
		return false
	}
	if assign.Tok == token.SHR_ASSIGN {
		return isIntegerLiteral(assign.Rhs[0], "1")
	}
	if assign.Tok != token.ASSIGN {
		return false
	}
	shift, ok := assign.Rhs[0].(*ast.BinaryExpr)
	return ok && shift.Op == token.SHR && a.objectOf(shift.X) == parameter &&
		isIntegerLiteral(shift.Y, "1")
}

// radixStep accepts only the parameter's own division by a radix literal, written either as
// the compound n /= K or as the plain assignment n = n / K with the same parameter on both
// sides as the dividend.
func (a *analyzer) radixStep(statement ast.Stmt, parameter *types.Var) (string, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != parameter {
		return "", false
	}
	if assign.Tok == token.QUO_ASSIGN {
		return digitRadix(assign.Rhs[0])
	}
	if assign.Tok != token.ASSIGN {
		return "", false
	}
	quotient, ok := assign.Rhs[0].(*ast.BinaryExpr)
	if !ok || quotient.Op != token.QUO || a.objectOf(quotient.X) != parameter {
		return "", false
	}
	return digitRadix(quotient.Y)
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
	guard := "a nonpositive input skips the body and still pays for one guard check"
	if proof.form.rightShift {
		return []string{
			guard,
			"each pass shifts the same positive integer right by one bit, strictly decreasing the value toward zero",
			"the guard, increment and right shift each take constant time on fixed-width integers",
			"the shift amount is the fixed literal one, so every pass removes one bit of the value",
		}
	}
	return []string{
		guard,
		"each pass divides the same positive integer by " + proof.form.radix +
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
	if proof.form.rightShift {
		return "one pass per bit of a positive input takes Θ(" +
			logarithmicExpression(proof.dimension.Symbol) + ") per loop entry where " + proof.dimension.Definition
	}
	return "one pass per base-" + proof.form.radix + " digit of a positive input takes Θ(" +
		logarithmicExpression(proof.dimension.Symbol) + ") per loop entry where " + proof.dimension.Definition
}

func digitDeclarationReason(proof digitProof) string {
	kind := "digit"
	if proof.form.rightShift {
		kind = "bit-length"
	}
	return "one " + kind + " loop with constant setup and return takes Θ(" +
		logarithmicExpression(proof.dimension.Symbol) + ") per invocation where " + proof.dimension.Definition
}
