package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// composeScanSum admits a declaration whose whole body is one return of one addition
// of two direct calls, each handing one of the caller's own slice parameters over
// unchanged to a proved scan helper: `return total(b) + twice(a)`.
//
// Each operand keeps the linear time of the call it is, both operands are complete
// traversals the rules proved, and the one fixed-width addition between them forms the
// returned value, so the declaration, the return and the addition all carry that one
// sum. Two distinct parameters state two independent lengths, and both operands over
// one parameter state that one size, because any fixed number of complete linear
// traversals still adds up to a linear total.
//
// Nothing here claims anything about the elements the two calls traverse, since a
// proved helper may store into them, nor about the numeric value of the result.
func (a *analyzer) composeScanSum(declaration *ast.FuncDecl, closing *ast.ReturnStmt) (classification, bool) {
	addition, ok := closing.Results[0].(*ast.BinaryExpr)
	if !ok || addition.Op != token.ADD {
		return classification{}, false
	}
	parameters, ok := a.scanSumParameters(declaration)
	if !ok {
		return classification{}, false
	}
	var operands [2]scanSumOperand
	for index, expr := range [...]ast.Expr{addition.X, addition.Y} {
		call, ok := expr.(*ast.CallExpr)
		if !ok {
			return classification{}, false
		}
		operand, ok := a.scanSumOperandOf(declaration, call, parameters)
		if !ok {
			return classification{}, false
		}
		operands[index] = operand
	}
	// Two parameters state two independent lengths, so both have to be scanned: two
	// operands over one parameter say nothing about the other and are refused.
	if parameters[1] != nil && operands[0].parameter == operands[1].parameter {
		return classification{}, false
	}
	class, sizes := a.scanSumClass(operands)
	// The walk reaches the return, the addition and both calls after this rule runs, so
	// each record is written here and the walk keeps it. Nothing is published before
	// both operands are proved.
	a.statements[closing] = class
	a.expressions[addition] = class
	for index, operand := range operands {
		a.expressions[operand.call] = a.forwardedScanClass(operand.callee.Name(), sizes[index], operand.passes)
	}
	return class, true
}

// scanSumOperand is one operand of an admitted sum: the direct call, the proved helper
// it resolved to, the caller's own parameter it forwards, and how many complete
// traversals that helper proved over it.
type scanSumOperand struct {
	call      *ast.CallExpr
	callee    *types.Func
	parameter *types.Var
	passes    int
}

// scanSumOperandOf reads one operand of the sum: a direct call handing the
// declaration's own parameter over unchanged to a proved helper. The parameter is the
// object the argument denotes and never the operand's position, so the pairing follows
// the syntax, and the two parameters are distinct objects, so at most one can match.
func (a *analyzer) scanSumOperandOf(declaration *ast.FuncDecl, call *ast.CallExpr,
	parameters [2]*types.Var,
) (scanSumOperand, bool) {
	if len(call.Args) != 1 {
		return scanSumOperand{}, false
	}
	argument := a.objectOf(call.Args[0])
	if argument == nil || (argument != parameters[0] && argument != parameters[1]) {
		return scanSumOperand{}, false
	}
	callee, passes, ok := a.scanHelperCall(declaration, call, argument)
	if !ok {
		return scanSumOperand{}, false
	}
	return scanSumOperand{call: call, callee: callee, parameter: argument, passes: passes}, true
}

// scanSumParameters accepts one or two plain []int parameters. NumFields
// counts both a and b in a grouped declaration such as a, b []int.
// The operand checks require every parameter to be forwarded.
func (a *analyzer) scanSumParameters(declaration *ast.FuncDecl) ([2]*types.Var, bool) {
	switch declaration.Type.Params.NumFields() {
	case 1:
		_, parameter, ok := a.scanDeclaration(declaration)
		return [2]*types.Var{parameter, nil}, ok
	case 2:
		if declaration.Recv != nil || !a.resultIsPlainInt(declaration) {
			return [2]*types.Var{}, false
		}
		first, second, ok := a.indexedSlices(declaration)
		return [2]*types.Var{first, second}, ok
	}
	return [2]*types.Var{}, false
}

// scanSumClass builds the one bound the declaration, the return and the addition all
// carry, together with the size each operand's own scan is stated in: the pair's
// collision-safe symbols in the order the return spells them, or the one size where
// both operands forward the same parameter.
//
// Both halves carry the typed identity of the parameter each size counts, so an
// operation that reads this bound back composes the two lengths as two independent sizes
// and never reads the pair out of a rendered symbol.
func (a *analyzer) scanSumClass(operands [2]scanSumOperand) (classification, [2]scanSize) {
	paired := operands[0].parameter != operands[1].parameter
	var sizes [2]scanSize
	if paired {
		// The pair naming belongs to the shared composition, so this rule renders its two
		// sizes the same way a sum over the same two objects does.
		sizes = pairSizes(scanSize{parameter: operands[0].parameter}, scanSize{parameter: operands[1].parameter})
	} else {
		size := a.scanSizeOf(operands[0].parameter)
		sizes = [2]scanSize{size, size}
	}
	dimensions := [2]Dimension{sizes[0].dimension, sizes[1].dimension}
	evidence := scanSumEvidence(operands, dimensions, paired)
	reason := scanSumReason(operands, dimensions, paired)
	if paired {
		// The bound over two distinct lengths is the one the shared composition builds, and
		// this rule carries no precondition of its own into it.
		return classifySizes(evidence, nil, sizes[:], reason), sizes
	}
	// Both operands forward the one parameter, so the bound carries that one size and not
	// the same size twice.
	class := linear(evidence, dimensions[0], reason)
	class.sizes = []scanSize{sizes[0]}
	return class, sizes
}

// scanSumEvidence states the whole proof in the clauses all three scopes share: what
// each operand's call performs, the descriptor each argument copies and the length it
// fixes, the completion of both calls, and the fixed-width addition over an input that
// may be empty.
func scanSumEvidence(operands [2]scanSumOperand, sizes [2]Dimension, paired bool) []string {
	scanned := "each argument hands one of the caller's two distinct slice parameters over unchanged, which " +
		"copies one slice descriptor and fixes the length that call traverses, and the two lengths stay " +
		"independent even where the parameters share backing storage"
	if !paired {
		scanned = "both arguments hand the caller's one slice parameter " + sizes[0].Name + " over unchanged, " +
			"which copies one slice descriptor and fixes the length both calls traverse"
	}
	return []string{
		"the two operands are " + scanSumCall(operands[0]) + " and " + scanSumCall(operands[1]),
		scanned,
		"both operands are complete traversals the rules proved, so both return and the invocation ends with them",
		"the addition adds two int results in constant time, and each call still pays its own setup when the " +
			"slice it forwards is nil or empty, so the sum holds at zero",
	}
}

// scanSumCall names one operand's call and the complete traversals its own helper
// proved, so the sum states two calls and never a count of passes of its own.
func scanSumCall(operand scanSumOperand) string {
	return "one direct call to " + operand.callee.Name() + " that " + forwardedScanPasses(operand.passes)
}

// scanSumReason states the sum: the two complete calls, the one fixed-width addition
// between them, and the lengths those two arguments held at entry.
func scanSumReason(operands [2]scanSumOperand, sizes [2]Dimension, paired bool) string {
	bound, definitions := "Θ("+linearExpression(sizes[0].Symbol)+")", sizes[0].Definition
	if paired {
		bound = "Θ(" + SequentialExpression(sizes[0].Symbol, sizes[1].Symbol) + ")"
		definitions += " and " + sizes[1].Definition
	}
	return "each invocation reaches the one return once and makes one call to " + operands[0].callee.Name() +
		" and one call to " + operands[1].callee.Name() + ", each over the length its own argument held at " +
		"entry; both calls are complete before the one fixed-width addition, so it costs " + bound +
		" where " + definitions
}
