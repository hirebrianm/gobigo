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
	class, sizes := scanSumClass(operands)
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
	// One argument is the arity every indexed helper was held to, and the guard is what
	// makes the argument below safe to read.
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

// scanSumParameters returns the two parameters the operands may forward: the one
// parameter and a nil, or the two distinct ones.
//
// The one-parameter form is exactly the signature scanDeclaration already checks, down
// to the parameter's own object, so that form is asked for it. The two-parameter form
// is a non-generic free function with one unnamed plain int result over exactly two
// distinct named plain []int parameters, which indexedSlices establishes for the pair
// and which the receiver and the result then complete.
func (a *analyzer) scanSumParameters(declaration *ast.FuncDecl) ([2]*types.Var, bool) {
	params := declaration.Type.Params
	if params == nil {
		return [2]*types.Var{}, false
	}
	// The count is the names and not the fields, because one field may spell both.
	names := 0
	for _, field := range params.List {
		names += len(field.Names)
	}
	if names == 1 {
		_, parameter, ok := a.scanDeclaration(declaration)
		return [2]*types.Var{parameter, nil}, ok
	}
	if names != 2 || declaration.Recv != nil || !a.resultIsPlainInt(declaration) {
		return [2]*types.Var{}, false
	}
	first, second, ok := a.indexedSlices(declaration)
	return [2]*types.Var{first, second}, ok
}

// scanSumClass builds the one bound the declaration, the return and the addition all
// carry, together with the size each operand's own call is stated in: the two sizes
// added in the order the return spells them, or the one size where both operands
// forward the same parameter.
func scanSumClass(operands [2]scanSumOperand) (classification, [2]Dimension) {
	paired := operands[0].parameter != operands[1].parameter
	sizes := scanSumSizes(operands, paired)
	evidence := scanSumEvidence(operands, sizes, paired)
	reason := scanSumReason(operands, sizes, paired)
	if !paired {
		return linear(evidence, sizes[0], reason), sizes
	}
	return sequentialRanges(evidence, sizes[0], sizes[1], reason), sizes
}

// scanSumSizes states each operand's own scan in the size its own parameter states: the
// pair's collision-safe symbols in the order the return spells them, or the one size
// where both operands forward the same parameter.
func scanSumSizes(operands [2]scanSumOperand, paired bool) [2]Dimension {
	if !paired {
		size := scanDimension(operands[0].parameter)
		return [2]Dimension{size, size}
	}
	symbols := NestedSymbols(operands[0].parameter.Name(), operands[1].parameter.Name())
	return [2]Dimension{
		nestedDimension(operands[0].parameter, symbols[0]),
		nestedDimension(operands[1].parameter, symbols[1]),
	}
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
