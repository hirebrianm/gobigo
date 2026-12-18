package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

const (
	recursionBase = "0"
	recursionOne  = "1"
)

// recursionFacts lets time and storage use the same shape without deriving either cost from the other.
type recursionFacts struct {
	function  *types.Func
	parameter *types.Var
	growth    Growth
	dimension Dimension
}

// recursionShape verifies a single shrinking self-call and all surrounding work.
func (a *analyzer) recursionShape(declaration *ast.FuncDecl) (recursionFacts, bool) {
	if declaration == nil || declaration.Body == nil || a.declarationHasProblems(declaration) {
		return recursionFacts{}, false
	}
	body := declaration.Body.List
	if len(body) == 4 {
		return a.signedSquaringRecursion(declaration)
	}
	if len(body) != 2 {
		return recursionFacts{}, false
	}
	parameter, function, ok := a.recursionSignature(declaration)
	if !ok {
		return recursionFacts{}, false
	}
	growth, ok := a.recursionGrowth(body[1], function, parameter)
	if !ok {
		return recursionFacts{}, false
	}
	if a.recursionGuardReturns(body[0], parameter, growth) {
		dimension := halvingDimension(parameter)
		if growth == GrowthLinear {
			dimension = integerDimension(parameter)
		}
		return recursionFacts{function: function, parameter: parameter, growth: growth,
			dimension: dimension}, true
	}
	// A decrementing step is never a signed form: a parameter decreased by one does not
	// head to zero for a negative input.
	if growth == GrowthLogarithmic && declaration.Recv == nil && declaration.Type.TypeParams == nil &&
		a.signedZeroGuard(body[0], parameter, recursionBase) {
		return recursionFacts{function: function, parameter: parameter, growth: GrowthLogarithmic,
			dimension: signedHalvingDimension(parameter)}, true
	}
	return recursionFacts{}, false
}

// composeRecursion applies to the declaration alone. Calls keep their own classifications.
func (a *analyzer) composeRecursion(declaration *ast.FuncDecl) (classification, bool) {
	facts, ok := a.recursionShape(declaration)
	if !ok {
		return classification{}, false
	}
	dimension, name := facts.dimension, facts.parameter.Name()
	if dimension.SignedHalvingSize() {
		return logarithmic(signedRecursionEvidence(dimension, name, facts.function.Name()),
			dimension, signedRecursionReason(dimension)), true
	}
	reason := recursionReason(facts.growth, dimension)
	if facts.growth == GrowthLinear {
		return linear(decrementEvidence(dimension, name, facts.function.Name()), dimension, reason), true
	}
	return logarithmic(recursionEvidence(dimension, name, facts.function.Name()), dimension, reason), true
}

// recursionSignature requires one named parameter and one unnamed result, both predeclared int.
func (a *analyzer) recursionSignature(declaration *ast.FuncDecl) (*types.Var, *types.Func, bool) {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || !scalarResult(function) {
		return nil, nil, false
	}
	signature := declaration.Type
	if signature == nil || signature.Params == nil || signature.Results == nil ||
		len(signature.Params.List) != 1 || len(signature.Results.List) != 1 ||
		len(signature.Results.List[0].Names) != 0 {
		return nil, nil, false
	}
	field := signature.Params.List[0]
	if len(field.Names) != 1 || field.Names[0].Name == "" || field.Names[0].Name == "_" {
		return nil, nil, false
	}
	integer := types.Typ[types.Int]
	if !a.isPredeclared(field.Type, integer) || !a.isPredeclared(signature.Results.List[0].Type, integer) {
		return nil, nil, false
	}
	parameter, ok := a.evidence.defs[field.Names[0]].(*types.Var)
	if !ok || parameter.Type() != integer {
		return nil, nil, false
	}
	return parameter, function, true
}

// recursionGuardReturns requires if n <= 1 with a single literal return and no initializer or else.
func (a *analyzer) recursionGuardReturns(statement ast.Stmt, parameter *types.Var, growth Growth) bool {
	branch, ok := statement.(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil {
		return false
	}
	condition, ok := branch.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.LEQ || !isIntegerLiteral(condition.Y, halvingGuard) ||
		a.objectOf(condition.X) != parameter || branch.Body == nil || len(branch.Body.List) != 1 {
		return false
	}
	closing, ok := branch.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return false
	}

	return isIntegerLiteral(closing.Results[0], recursionBase) ||
		(growth == GrowthLinear && isIntegerLiteral(closing.Results[0], recursionOne))
}

// recursionGrowth checks a direct self-call on the same parameter by object identity.
func (a *analyzer) recursionGrowth(statement ast.Stmt, function *types.Func,
	parameter *types.Var) (Growth, bool) {
	closing, ok := statement.(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return GrowthNone, false
	}
	operation, ok := closing.Results[0].(*ast.BinaryExpr)
	if !ok {
		return GrowthNone, false
	}
	call, ok := operation.Y.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return GrowthNone, false
	}

	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return GrowthNone, false
	}
	if callee, ok := a.evidence.object(ident).(*types.Func); !ok || callee != function {
		return GrowthNone, false
	}

	argument, ok := call.Args[0].(*ast.BinaryExpr)
	if !ok || a.objectOf(argument.X) != parameter {
		return GrowthNone, false
	}
	switch {
	case argument.Op == token.QUO && isIntegerLiteral(argument.Y, halvingDivisor):

		if operation.Op == token.ADD && isIntegerLiteral(operation.X, halvingGuard) {
			return GrowthLogarithmic, true
		}
	case argument.Op == token.SUB && isIntegerLiteral(argument.Y, recursionOne) &&
		(operation.Op == token.MUL || operation.Op == token.ADD) &&
		(a.objectOf(operation.X) == parameter ||
			(operation.Op == token.ADD && isIntegerLiteral(operation.X, recursionOne))):

		return GrowthLinear, true
	}
	return GrowthNone, false
}

// recursionSpace counts peak frames once in additional space. Stack reports the same peak.
func (a *analyzer) recursionSpace(declaration *ast.FuncDecl) (*Space, bool) {
	facts, ok := a.recursionShape(declaration)
	if !ok {
		return nil, false
	}

	additional, stack := recursionClauses(facts.growth, facts.dimension)
	peak := recursionBound(facts.growth, facts.dimension, stack)
	return &Space{
		Additional: recursionBound(facts.growth, facts.dimension, additional),
		Output:     spaceMeasure([]string{spaceOutputFact}),
		Stack:      &peak,
		Scope:      SpaceScope,
		Evidence:   slices.Clone(stack),
	}, true
}

func recursionBound(growth Growth, dimension Dimension, evidence []string) Bound {
	return Bound{
		Kind:       Theta,
		Expression: recursionExpression(dimension.Symbol, growth),
		Growth:     growth,
		Dimension:  dimension,
		Certainty:  CertaintyEstablished,
		Evidence:   evidence,
	}
}

func recursionExpression(symbol string, growth Growth) string {
	if growth == GrowthLinear {
		return linearExpression(symbol)
	}
	return logarithmicExpression(symbol)
}

// recursionFrames includes the base frame even when the input is negative.
func recursionFrames(growth Growth, symbol string) string {
	if growth == GrowthLinear {
		return "max(1, " + symbol + ")"
	}
	return "1 + " + halvingFormula(symbol)
}

// recursionClauses counts the peak logical stack once within additional space.
func recursionClauses(growth Growth, dimension Dimension) (additional, stack []string) {
	symbol := dimension.Symbol
	frames, baseCase := recursionFrames(growth, symbol), "at an input at or below one"
	wait := "only a non-base frame waits on a child and adds one after that child returns"
	switch {
	case dimension.SignedHalvingSize():
		frames, baseCase = signedFrames(symbol), zeroBaseCase
		wait = "non-base frames retain fixed-width data while waiting and finish constant work after the child returns"
	case growth == GrowthLinear:
		wait = "each non-base frame waits for its child before completing one fixed-width operation"
	}
	additional = []string{
		"the frames outstanding at the deepest point are exactly " + frames + ", the base case included",
		"the declaration holds no other storage that grows with " + symbol + ", so the frames are the " +
			"whole of the growth",
		"the constant-width locals of one invocation are covered by the 1 the bound keeps " + baseCase,
	}
	stack = []string{
		wait + ", and the base frame has no child, so the peak is exactly " + frames +
			" logical frames including the base, each of a fixed size",
		"that peak is the record's Θ(" + recursionExpression(symbol, growth) + ") logical stack space, " +
			"which the working space counts once beside the returned scalar, whose output is Θ(1)",
		"the model counts logical frames and predicts no physical stack bytes, allocation, or runtime behaviour",
	}
	return additional, stack
}

func recursionReason(growth Growth, dimension Dimension) string {
	return "the body is the base case and one recursive step over the same integer parameter, so the " +
		"inclusive cost per invocation is Θ(" + recursionExpression(dimension.Symbol, growth) +
		") where " + dimension.Definition
}

// recursionEvidence separates the constant work from the recursive call of one halving recursion.
func recursionEvidence(dimension Dimension, parameter, name string) []string {
	edges := halvingFormula(dimension.Symbol)
	return []string{
		"the checker resolves the recursive call to " + name + " and both reads to its parameter " + parameter,
		"when " + parameter + " ≤ 1 the function returns zero immediately",
		"the comparison, division, addition and return take constant work around one recursive call, so T(" +
			parameter + ") = T(⌊" + parameter + "/2⌋) + Θ(1) for " + parameter + " > 1 over a constant base case",
		"the positive argument strictly decreases to one, giving exactly " + edges +
			" recursive edges and 1 + " + edges + " invocations",
		"halving stays within int range and the additions count at most one edge per input bit",
	}
}

func decrementEvidence(dimension Dimension, parameter, name string) []string {
	symbol, frames := dimension.Symbol, recursionFrames(GrowthLinear, dimension.Symbol)
	return []string{
		"the call resolves to " + name + " and the guard and argument use its parameter " + parameter,
		"when " + parameter + " ≤ 1 the function returns immediately",
		"only values above one reach the subtraction, so the argument strictly decreases without underflow",
		"one fixed-width operation follows the call, so T(" + parameter + ") = T(" + parameter +
			" - 1) + Θ(1) for " + parameter + " > 1",
		"the result may wrap on return, after all recursive calls have been made",
		"there are max(0, " + symbol + " - 1) recursive edges and " + frames + " invocations",
	}
}
