package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// recursionBase is the integer literal the base case returns. The other two literals
// the shape is written with are the ones the halving loop is written with, so they are
// matched by those same tokens and never by a name or by text inside a string.
const recursionBase = "0"

// recursionFacts is the whole recurrence shape one direct halving recursion's rules
// rest on: the function object the step calls, the one parameter both of its references
// name, and the dimension the size of that parameter is stated in.
//
// It is built once per declaration from the checker's own objects, so the time bound and
// the storage record read the same evidence rather than three readings of it. Nothing
// here is a cost: the bound is composed separately from these facts, and the storage
// record from the same ones.
type recursionFacts struct {
	function  *types.Func
	parameter *types.Var
	dimension Dimension
}

// recursionShape establishes the exact shape and nothing about cost.
//
// This is a shape proof and not a traversal. Nothing walks the callee, no graph of calls
// is built, and the recurrence is never indexed as a leaf, so a function that calls
// itself is reasoned about from its own two statements and nothing else. The shape is
// exact. The body holds two direct statements, a guard whose branch returns the base
// case at once and a closing return of one plus the call of this same function on half
// of the declaration's own parameter. Anything else states nothing.
func (a *analyzer) recursionShape(declaration *ast.FuncDecl) (recursionFacts, bool) {
	if declaration.Body == nil || a.declarationHasProblems(declaration) {
		return recursionFacts{}, false
	}
	parameter, function, ok := a.recursionSignature(declaration)
	if !ok {
		return recursionFacts{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 || !a.recursionGuardReturns(body[0], parameter) ||
		!a.recursionStepCloses(function, body[1], parameter) {
		return recursionFacts{}, false
	}
	return recursionFacts{
		function:  function,
		parameter: parameter,
		dimension: halvingDimension(parameter),
	}, true
}

// composeRecursion lifts the inclusive Θ(1 + log₂ symbol) bound of one direct halving
// recursion to the declaration that holds it.
//
// The lift reads the shared shape proof and states nothing of its own beyond the bound.
// The recursive call and the return that encloses it keep their own results from the
// ordinary call rules, which leave both unknown, and a caller of the declaration is
// never upgraded by this. A declaration the shape refuses keeps whatever the ordinary
// composition reports.
func (a *analyzer) composeRecursion(declaration *ast.FuncDecl) (classification, bool) {
	facts, ok := a.recursionShape(declaration)
	if !ok {
		return classification{}, false
	}
	dimension := facts.dimension
	return logarithmic(
		recursionEvidence(dimension, facts.parameter.Name(), facts.function.Name()),
		dimension,
		recursionReason(dimension),
	), true
}

// recursionSignature requires one named parameter and one unnamed
// result, both resolved to the predeclared int.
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

// recursionGuardReturns reports whether one statement is the base case and nothing
// else: a comparison of the declaration's own parameter against the integer literal
// one, whose one-statement branch returns the integer literal zero. An initializer, an
// else, a second statement in the branch and any other operand are all refused.
func (a *analyzer) recursionGuardReturns(statement ast.Stmt, parameter *types.Var) bool {
	branch, ok := statement.(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil {
		return false
	}
	condition, ok := branch.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.LEQ || !isIntegerLiteral(condition.Y, halvingGuard) {
		return false
	}
	// The signature already settled the sole parameter by object and by type, so the
	// guard's operand is asked that one question and only that one.
	if a.objectOf(condition.X) != parameter {
		return false
	}
	if branch.Body == nil || len(branch.Body.List) != 1 {
		return false
	}
	closing, ok := branch.Body.List[0].(*ast.ReturnStmt)
	return ok && len(closing.Results) == 1 && isIntegerLiteral(closing.Results[0], recursionBase)
}

// recursionStepCloses reports whether one statement is the closing return of the
// recursive step and nothing else: one plus a call of this very function object on the
// declaration's own parameter divided by the integer literal two.
//
// The callee and the dividend are both matched by the checker's identity with the
// declaration's own objects, so a call of another function, a method, a value that
// holds a function, a local of the parameter's name and a global of another name are
// all refused.
func (a *analyzer) recursionStepCloses(function *types.Func, statement ast.Stmt,
	parameter *types.Var) bool {
	closing, ok := statement.(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return false
	}
	operation, ok := closing.Results[0].(*ast.BinaryExpr)
	if !ok || operation.Op != token.ADD || !isIntegerLiteral(operation.X, halvingGuard) {
		return false
	}
	call, ok := operation.Y.(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok || callee != function {
		return false
	}
	argument, ok := call.Args[0].(*ast.BinaryExpr)
	if !ok || argument.Op != token.QUO || !isIntegerLiteral(argument.Y, halvingDivisor) {
		return false
	}
	return a.objectOf(argument.X) == parameter
}

// recursionSpace states the logical storage of one direct halving recursion, from the
// same shape proof the time bound is composed from.
//
// The proof counts logical call frames and nothing else. Every invocation holds one
// constant-size frame from its own entry until it returns, and only a non-base frame
// waits on a child and adds one after that child returns, the base case having no child
// at all. The frames that are outstanding together therefore peak at exactly one plus
// the number of halvings, the base case included. That count is a mathematical
// consequence of the shape and no part of it is read from the logarithmic time bound,
// which is a different fact about a different quantity.
//
// The frame storage is part of the declaration's additional space and is counted there
// once. Stack reports the same peak as the frames themselves, so the two measures read
// as one storage fact stated twice rather than as two additions.
func (a *analyzer) recursionSpace(declaration *ast.FuncDecl) (*Space, bool) {
	facts, ok := a.recursionShape(declaration)
	if !ok {
		return nil, false
	}
	dimension := facts.dimension
	symbol := dimension.Symbol
	stack := recursionStackMeasure(dimension)
	return &Space{
		Additional: recursionAdditionalMeasure(dimension),
		Output:     spaceMeasure([]string{spaceOutputFact}),
		Stack:      &stack,
		Scope:      SpaceScope,
		Evidence:   recursionSpaceClauses(symbol),
	}, true
}

// recursionFrames writes the exact number of logical frames outstanding at the deepest
// point of one invocation, which counts the base case.
func recursionFrames(symbol string) string { return "1 + " + halvingFormula(symbol) }

// recursionAdditionalMeasure builds the recursion's additional space, Θ(1 + log₂ symbol):
// the peak frames beside the constant-width locals of the declaration, which add nothing
// that grows. The setup keeps the bound true for an input at or below one, where the
// base case alone is one frame.
func recursionAdditionalMeasure(dimension Dimension) Bound {
	symbol := dimension.Symbol
	return Bound{
		Kind:       Theta,
		Expression: logarithmicExpression(symbol),
		Growth:     GrowthLogarithmic,
		Dimension:  dimension,
		Certainty:  CertaintyEstablished,
		Evidence: []string{
			"the frames outstanding at the deepest point are exactly " + recursionFrames(symbol) +
				", the base case included",
			"the declaration holds no other storage that grows with " + symbol + ", so the frames are the " +
				"whole of the growth",
			"the constant-width locals of one invocation are covered by the 1 the bound keeps at an input at " +
				"or below one",
		},
	}
}

// recursionStackMeasure builds the recursion's peak logical stack space, Θ(1 + log₂ symbol).
//
// The size symbol is the one the record is actually stated in, which is not always N.
func recursionStackMeasure(dimension Dimension) Bound {
	symbol := dimension.Symbol
	return Bound{
		Kind:       Theta,
		Expression: logarithmicExpression(symbol),
		Growth:     GrowthLogarithmic,
		Dimension:  dimension,
		Certainty:  CertaintyEstablished,
		Evidence:   recursionSpaceClauses(symbol),
	}
}

// recursionSpaceClauses names the facts one direct halving recursion's logical stack
// space rests on, one clause per fact, and is the single statement of those facts.
//
// Both the record's own evidence, which is what explain prints, and the stack measure's
// evidence are built from this one set in independent slices, so the two can never
// disagree about the base case or about which symbol the peak is counted in. The size's
// own definition is stated once, in the record's size field, and is not restated here.
func recursionSpaceClauses(symbol string) []string {
	return []string{
		"only a non-base frame waits on a child and adds one after that child returns, and the base frame has " +
			"no child, so the peak is exactly " + recursionFrames(symbol) + " logical frames including the base, " +
			"each of a fixed size",
		"that peak is the record's Θ(" + logarithmicExpression(symbol) + ") logical stack space, which the " +
			"working space counts once beside the returned scalar, whose output is Θ(1)",
		"the model counts logical frames and predicts no physical stack bytes, allocation, or runtime behaviour",
	}
}

// recursionReason states why one direct halving recursion's inclusive time is
// logarithmic in the size its parameter is stated in, naming both the size and the
// scope.
func recursionReason(dimension Dimension) string {
	return "the body is the base case and one recursive step over the same integer parameter, so the " +
		"inclusive cost per invocation is Θ(1 + log₂ " + dimension.Symbol + ") where " + dimension.Definition
}

// recursionEvidence separates the constant work from the recursive call.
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
