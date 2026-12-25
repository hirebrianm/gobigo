package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const (
	integerSymbol         = "N"
	occupiedIntegerSymbol = "M"
)

// integerDirection records the way a proved traversal drives its loop control index,
// which decides how the loop's and its guard's evidence words that index's progress.
type integerDirection int

const (
	// integerCountUp counts an index from zero up to the limit.
	integerCountUp integerDirection = iota
	// integerCountDown counts a fresh index from the limit down to zero.
	integerCountDown
	// integerCountDownInclusive counts a fresh index from the last valid index down
	// to and through zero. Only the reverse indexed sum's header produces it, so no
	// integer traversal rule can ever report it.
	integerCountDownInclusive
)

type integerProof struct {
	loop      ast.Stmt
	dimension Dimension
	paired    bool
	direction integerDirection
}

// Both scopes require the full traversal. Only the accumulator or the
// two local values may change inside the body.
func (a *analyzer) proveIntegerTraversal(declaration *ast.FuncDecl) (integerProof, bool) {
	if declaration.Body == nil || !a.integerSignature(declaration) || a.declarationHasProblems(declaration) {
		return integerProof{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 {
		return integerProof{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return integerProof{}, false
	}
	accumulator, isAccumulator := a.zeroedPrelude(body[0], declaration, body[1])
	first, second, isPair := a.pairInitialization(body[0])
	paired := false
	direction := integerCountUp
	proved := false
	switch {
	case isAccumulator && a.returnsAccumulator(body[2], accumulator):
		direction, proved = a.integerLoop(body[1], parameter, accumulator)
	case isPair && (a.returnsAccumulator(body[2], first) || a.returnsAccumulator(body[2], second)):
		paired = a.integerPairLoop(body[1], parameter, first, second)
		proved = paired
	}
	if !proved {
		return integerProof{}, false
	}
	if !constantPerExecution(a.classifyStatement(body[0])) ||
		!constantPerExecution(a.classifyStatement(body[2])) {
		return integerProof{}, false
	}
	return integerProof{loop: body[1], dimension: integerDimension(parameter), paired: paired,
		direction: direction}, true
}

// The verified shape also states the declaration's logical storage, proved separately
// from the time bound and attached to the declaration's own classification; the loop
// statement carries no storage measure.
func (a *analyzer) composeIntegerTraversal(declaration *ast.FuncDecl) (classification, bool) {
	proof, ok := a.proveIntegerTraversal(declaration)
	if !ok {
		return classification{}, false
	}
	if proof.paired {
		classified := linear(integerPairDeclarationEvidence(proof.dimension), proof.dimension,
			integerPairDeclarationReason(proof.dimension))
		classified.space = fixedLocalSpace(integerPairReuseFact)
		return classified, true
	}
	classified := linear(integerDeclarationEvidence(proof.dimension), proof.dimension,
		integerDeclarationReason(proof.dimension))
	classified.space = fixedLocalSpace(integerReuseFact)
	return classified, true
}

// The two clauses each form adds to the shared storage facts, worded apart so the
// single-accumulator evidence never describes the paired form.
const (
	integerReuseFact     = "every pass reuses that same fixed-width int accumulator in place, so no pass adds storage"
	integerPairReuseFact = "every pass reuses those same two fixed-width int locals in place, so no pass adds storage"
)

// Both variables must be fresh. A parameter reused in a short declaration
// retains its original position and could change the loop limit.
func (a *analyzer) pairInitialization(statement ast.Stmt) (*types.Var, *types.Var, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 2 || len(assign.Rhs) != 2 {
		return nil, nil, false
	}
	variables := [2]*types.Var{}
	for position, lhs := range assign.Lhs {
		ident, ok := lhs.(*ast.Ident)
		if !ok || ident.Name == "_" {
			return nil, nil, false
		}
		variable := a.objectOf(lhs)
		literal, isLiteral := assign.Rhs[position].(*ast.BasicLit)
		if variable == nil || !isInt(variable.Type()) || !isLiteral || literal.Kind != token.INT {
			return nil, nil, false
		}
		if variable.Pos() != lhs.Pos() {
			return nil, nil, false
		}
		if variables[0] == variable || variables[1] == variable {
			return nil, nil, false
		}
		variables[position] = variable
	}
	return variables[0], variables[1], true
}

// The assignment must be the only work in the body.
func (a *analyzer) integerPairLoop(loop ast.Stmt, parameter, first, second *types.Var) bool {
	if _, ok := a.integerIndex(loop, parameter); !ok {
		return false
	}
	body := loopBody(loop)
	if body == nil || len(body.List) != 1 || !a.integerPairUpdate(body.List[0], first, second) {
		return false
	}
	return constantPerExecution(a.classifyStatement(body.List[0]))
}

// Match both destinations in declaration order.
func (a *analyzer) integerPairUpdate(statement ast.Stmt, first, second *types.Var) bool {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 2 || len(assign.Rhs) != 2 {
		return false
	}
	if a.objectOf(assign.Lhs[0]) != first || a.objectOf(assign.Lhs[1]) != second {
		return false
	}
	return a.pairOperand(assign.Rhs[0], first, second) && a.pairOperand(assign.Rhs[1], first, second)
}

// Each right-hand side reads one local or combines two local reads.
func (a *analyzer) pairOperand(expr ast.Expr, first, second *types.Var) bool {
	if operand := a.objectOf(expr); operand != nil {
		return operand == first || operand == second
	}
	operation, ok := expr.(*ast.BinaryExpr)
	if !ok {
		return false
	}
	switch operation.Op {
	case token.ADD, token.SUB, token.MUL:
	default:
		return false
	}
	left, right := a.objectOf(operation.X), a.objectOf(operation.Y)
	return (left == first || left == second) && (right == first || right == second)
}

// Reuse the declaration proof only for the exact loop it covers.
func (a *analyzer) integerLoopBound(loop ast.Stmt) (classification, bool) {
	declaration, ok := a.directDeclaration(loop, loopBody(loop))
	if !ok {
		return classification{}, false
	}
	proof, ok := a.proveIntegerTraversal(declaration)
	if !ok || proof.loop != loop {
		return classification{}, false
	}
	a.recordIntegerBodyWork(loop, proof.dimension)
	a.recordIntegerGuardWork(loop, proof.dimension, proof.direction)
	if proof.paired {
		return linear(integerPairLoopEvidence(proof.dimension), proof.dimension,
			integerLoopReason(proof.dimension)), true
	}
	return linear(integerLoopEvidence(proof.dimension, proof.direction), proof.dimension,
		integerLoopReason(proof.dimension)), true
}

// recordIntegerBodyWork records the cumulative work of the one direct statement of a
// proved integer traversal's loop body, keyed by that statement's own node.
//
// Every admitted shape — counter, index sum, condition counter and the two running
// values — carries exactly one body statement, and proveIntegerTraversal has already
// established that statement's constant per-execution cost, so the count is exact and
// no setup term enters the cumulative figure.
func (a *analyzer) recordIntegerBodyWork(loop ast.Stmt, dimension Dimension) {
	a.cumulative[loopBody(loop).List[0]] = &Cumulative{
		Loop:       a.nodes[loop].Range.Start.Line,
		Over:       CumulativeInteger,
		Scope:      cumulativeScope(CumulativeInteger),
		Dimension:  dimension,
		Kind:       Theta,
		Expression: dimension.Symbol,
		Count:      dimension.Symbol,
		Certainty:  CertaintyEstablished,
		Evidence:   integerBodyWorkEvidence(dimension.Symbol),
	}
}

// recordIntegerGuardWork records the cumulative work of the condition expression of a
// proved integer traversal written as a for statement, keyed by that expression's own
// node, and records it on no other node.
//
// The comparison is evaluated once before every body entry and once more when it
// fails, so over one entry the count is the mathematical N + 1 — the sum the guard
// performs in the mathematics of the loop, never a machine addition — and one even when
// the limit is nonpositive and the loop makes no passes. proveIntegerTraversal has
// already established the exact pass count, and the gate here is the condition's own
// constant per-evaluation cost: a condition the rules cannot settle at a constant earns
// no record. A range loop has no condition of its own, so no guard is synthesized for
// one, and the initializer and the post statement carry no record either.
func (a *analyzer) recordIntegerGuardWork(loop ast.Stmt, dimension Dimension, direction integerDirection) {
	forStmt, ok := loop.(*ast.ForStmt)
	if !ok {
		return
	}
	condition := forStmt.Cond
	if !constantPerExecution(a.classifyExpr(condition)) {
		return
	}
	a.cumulative[condition] = &Cumulative{
		Loop:       a.nodes[loop].Range.Start.Line,
		Over:       CumulativeInteger,
		Scope:      cumulativeScope(CumulativeInteger),
		Dimension:  dimension,
		Kind:       Theta,
		Expression: "1 + " + dimension.Symbol,
		Count:      dimension.Symbol + " + 1",
		Certainty:  CertaintyEstablished,
		Evidence:   integerGuardWorkEvidence(dimension.Symbol, direction),
	}
}

func (a *analyzer) integerSignature(declaration *ast.FuncDecl) bool {
	if declaration.Recv != nil || declaration.Type.TypeParams != nil {
		return false
	}
	params := declaration.Type.Params.List
	if len(params) != 1 || len(params[0].Names) != 1 || !a.isPlainInt(params[0].Type) {
		return false
	}
	return a.resultIsPlainInt(declaration)
}

// The increment and addition have separate shape checks. Both must
// have an unconditional constant cost in the current model. The control index comes
// either from the descending header the ascending shapes cannot reach or from one of
// them; the single body statement is then checked once for either direction.
func (a *analyzer) integerLoop(loop ast.Stmt, parameter, accumulator *types.Var) (integerDirection, bool) {
	if a.integerConditionLoop(loop, parameter, accumulator) {
		return integerCountUp, true
	}
	var index *types.Var
	direction, ok := integerCountUp, false
	if forStmt, isFor := loop.(*ast.ForStmt); isFor {
		index, ok = a.integerCountdownHeader(forStmt, parameter)
		if ok {
			direction = integerCountDown
		}
	}
	if !ok {
		index, ok = a.integerIndex(loop, parameter)
	}
	if !ok {
		return integerCountUp, false
	}
	body := loopBody(loop)
	if !a.counterStepBody(body, accumulator) {
		assign, ok := a.addendInto(body, accumulator)
		if !ok || index == nil || a.objectOf(assign.Rhs[0]) != index {
			return integerCountUp, false
		}
	}
	return direction, constantPerExecution(a.classifyStatement(body.List[0]))
}

// guardedCountdownHeader checks the shape every countdown loop shares: a fresh integer
// index short-declared in the init, a guard that admits exactly the indices the caller's
// predicate accepts, and the index's own one-step decrement as the post — i--, i -= 1 or
// i = i - 1 — which has to carry an established constant cost. Each caller supplies the
// two parts that differ, because the rules read the starting value and the admitted range
// from different sources: the integer traversal starts at the parameter itself and stops
// before zero, the descending indexed sum starts at the built-in len of the same
// parameter and also stops before zero, the reverse indexed sum starts one below that
// length and counts down to and through zero, and the fixed-count rule starts at an
// integer literal or a supported named int constant and stops before zero.
//
// Each pass subtracts one, so the guard decides both where a start inside the admitted
// range ends up and whether a start outside it makes any passes at all.
func (a *analyzer) guardedCountdownHeader(loop *ast.ForStmt, start func(ast.Expr) bool,
	admitted func(*ast.BinaryExpr, *types.Var) bool) (*types.Var, bool) {
	if loop.Init == nil || loop.Cond == nil || loop.Post == nil {
		return nil, false
	}
	init, ok := loop.Init.(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return nil, false
	}
	index, ok := a.declaredInteger(init)
	if !ok || !start(init.Rhs[0]) {
		return nil, false
	}
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || !admitted(condition, index) {
		return nil, false
	}
	if !a.countdownStep(loop.Post, index) || !constantPerExecution(a.classifyStatement(loop.Post)) {
		return nil, false
	}
	return index, true
}

// integerCountdownHeader checks a descending loop's own header. The initializer has to
// read the parameter itself by object identity, so a literal, another object or an
// expression never stands in for the value the size measures, and the guard has to admit
// exactly the positive integers.
func (a *analyzer) integerCountdownHeader(loop *ast.ForStmt, parameter *types.Var) (*types.Var, bool) {
	return a.guardedCountdownHeader(loop, func(start ast.Expr) bool {
		return a.objectOf(start) == parameter
	}, a.positiveGuard)
}

// counterStep reports whether one statement is the counter's increment spelled
// n++, n += 1, n = n + 1 or n = 1 + n. Both operands and the written object are
// matched by identity, so a statement writing some other variable is refused even
// where its operands name the counter. The rune count, the integer traversal, the
// halving counter, the digit and bit-length counts and the shared counted loop
// header use it because each of those proofs needs the one step to advance its
// counter or index by exactly one.
func (a *analyzer) counterStep(statement ast.Stmt, counter *types.Var) bool {
	switch step := statement.(type) {
	case *ast.IncDecStmt:
		return step.Tok == token.INC && a.objectOf(step.X) == counter
	case *ast.AssignStmt:
		if len(step.Lhs) != 1 || len(step.Rhs) != 1 || a.objectOf(step.Lhs[0]) != counter {
			return false
		}
		if step.Tok == token.ADD_ASSIGN {
			return isIntegerLiteral(step.Rhs[0], "1")
		}
		sum, ok := step.Rhs[0].(*ast.BinaryExpr)
		if step.Tok != token.ASSIGN || !ok || sum.Op != token.ADD {
			return false
		}
		return (a.objectOf(sum.X) == counter && isIntegerLiteral(sum.Y, "1")) ||
			(a.objectOf(sum.Y) == counter && isIntegerLiteral(sum.X, "1"))
	}
	return false
}

// counterStepBody reports whether a loop body's single statement is that counter's
// increment, which is what fixes the pass count at the limit for both proofs.
func (a *analyzer) counterStepBody(body *ast.BlockStmt, counter *types.Var) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	return a.counterStep(body.List[0], counter)
}

// countdownStep reports whether one statement is the countdown index's decrement spelled
// i--, i -= 1 or i = i - 1. The written object and, where the subtraction is explicit,
// the read operand are matched by identity against the index and the subtracted literal
// is exactly the text 1, so a reversed subtraction such as i = 1 - i, another literal,
// another object and a statement writing some other variable are each refused even where
// the statement's operands name the index. The shared countdown header uses it because
// every countdown proof needs the one step to advance its index by exactly one.
func (a *analyzer) countdownStep(statement ast.Stmt, index *types.Var) bool {
	switch step := statement.(type) {
	case *ast.IncDecStmt:
		return step.Tok == token.DEC && a.objectOf(step.X) == index
	case *ast.AssignStmt:
		if len(step.Lhs) != 1 || len(step.Rhs) != 1 || a.objectOf(step.Lhs[0]) != index {
			return false
		}
		if step.Tok == token.SUB_ASSIGN {
			return isIntegerLiteral(step.Rhs[0], "1")
		}
		difference, ok := step.Rhs[0].(*ast.BinaryExpr)
		if step.Tok != token.ASSIGN || !ok || difference.Op != token.SUB {
			return false
		}
		return a.objectOf(difference.X) == index && isIntegerLiteral(difference.Y, "1")
	}
	return false
}

// The counter is also the result. The strict comparison, in either of its two
// spellings c < n and n > c, stops the loop before incrementing MaxInt. No
// initializer or post can change its progress.
func (a *analyzer) integerConditionLoop(loop ast.Stmt, parameter, accumulator *types.Var) bool {
	node, ok := loop.(*ast.ForStmt)
	if !ok || node.Init != nil || node.Post != nil {
		return false
	}
	condition, ok := node.Cond.(*ast.BinaryExpr)
	if !ok {
		return false
	}
	bound, ok := a.strictBound(condition, accumulator)
	if !ok || a.objectOf(bound) != parameter {
		return false
	}
	if !a.counterStepBody(node.Body, accumulator) || !constantPerExecution(a.classifyExpr(condition)) {
		return false
	}
	return constantPerExecution(a.classifyStatement(node.Body.List[0]))
}

func (a *analyzer) integerIndex(loop ast.Stmt, parameter *types.Var) (*types.Var, bool) {
	switch node := loop.(type) {
	case *ast.RangeStmt:
		return a.integerRangeIndex(node, parameter)
	case *ast.ForStmt:
		return a.integerCountedIndex(node, parameter)
	default:
		return nil, false
	}
}

// An integer range can omit its key. In that case only c++ qualifies.
func (a *analyzer) integerRangeIndex(loop *ast.RangeStmt, parameter *types.Var) (*types.Var, bool) {
	if a.objectOf(loop.X) != parameter || !declaresFreshVariables(loop) {
		return nil, false
	}
	if loop.Key == nil {
		return nil, true
	}
	if ident, ok := loop.Key.(*ast.Ident); !ok || ident.Name == "_" {
		return nil, false
	}
	index := a.objectOf(loop.Key)
	return index, index != nil
}

func (a *analyzer) integerCountedIndex(loop *ast.ForStmt, parameter *types.Var) (*types.Var, bool) {
	index, bound, ok := a.strictLoopHeader(loop)
	if !ok || a.objectOf(bound) != parameter {
		return nil, false
	}
	return index, true
}

func loopBody(loop ast.Stmt) *ast.BlockStmt {
	switch node := loop.(type) {
	case *ast.RangeStmt:
		return node.Body
	case *ast.ForStmt:
		return node.Body
	default:
		return nil
	}
}

// integerDimension clamps nonpositive inputs to zero for loops and recursion.
func integerDimension(parameter *types.Var) Dimension { return integerDimensionFor(parameter.Name()) }

func integerDimensionFor(name string) Dimension {
	symbol := integerSymbol
	if name == integerSymbol {
		symbol = occupiedIntegerSymbol
	}
	return Dimension{
		Name:       name,
		Symbol:     symbol,
		Definition: symbol + " = max(0, " + name + ")",
	}
}

func provedIntegerSize(dimension Dimension) bool {
	return isIdentifier(dimension.Name) && dimension == integerDimensionFor(dimension.Name)
}

func integerLoopReason(dimension Dimension) string {
	return "one loop entry costs Θ(1 + " + dimension.Symbol + ") for setup and one constant-time step per index"
}

func integerDeclarationReason(dimension Dimension) string {
	return "each call takes Θ(1 + " + dimension.Symbol + ") for a single traversal plus constant work " +
		"to initialize and return the accumulator"
}

// integerLoopEvidence ties the proved traversal's exact pass count to the constant work
// each pass performs, one clause per fact. Only the index's own progress is directional.
func integerLoopEvidence(dimension Dimension, direction integerDirection) []string {
	progress := "the last index is strictly below the limit, so advancing it cannot overflow"
	if direction == integerCountDown {
		progress = "for a positive limit the index counts down from the limit and the guard " +
			"stops it at zero, so decreasing it cannot overflow"
	}
	return []string{
		"the loop makes " + dimension.Symbol + " passes and skips the body for a nonpositive limit",
		progress,
		"each pass takes constant time and a wrapped sum cannot change the iteration count",
	}
}

// integerBodyWorkEvidence ties the traversal's exact pass count to the one direct
// statement's constant work per pass, one clause per fact.
func integerBodyWorkEvidence(symbol string) []string {
	return []string{
		"the enclosing integer traversal is proved, so the loop makes exactly " + symbol +
			" passes and skips the body for a nonpositive limit",
		"each pass executes this direct body statement once, for a total of " + symbol +
			" executions per entry into the loop",
		"the statement's own inclusive time is an established unconditional Θ(1) bound with real evidence and " +
			"no assumption, so one execution costs a fixed number of machine steps",
		"the cumulative work is those per-execution costs taken over the exact count, so it is Θ(" + symbol +
			") with no setup term and zero work where the limit is nonpositive",
	}
}

// integerGuardWorkEvidence ties the traversal's exact guard evaluation count to the
// condition expression's constant work per evaluation, one clause per fact. Only the two
// clauses that describe where the index comes to rest and where a nonpositive limit
// leaves it are directional.
func integerGuardWorkEvidence(symbol string, direction integerDirection) []string {
	ending := "a positive limit ends the loop at the limit itself: the loop control counter reaches that limit " +
		"exactly and is never advanced past it, so only that counter's increment is at stake and it " +
		"cannot overflow even when the limit is the fixed-width integer's maximum value; this claim " +
		"covers the loop control counter alone and says nothing about the body's own arithmetic"
	empty := "a nonpositive limit fails the initial check, so the loop control counter starts at zero and stays " +
		"there while the loop makes no passes"
	if direction == integerCountDown {
		ending = "a positive limit ends the loop at zero: the index counts down from the limit and the guard " +
			"stops it exactly at zero, so only that index's decrement is at stake and it cannot overflow " +
			"even when the limit is the fixed-width integer's maximum value; this claim covers the loop " +
			"control index alone and says nothing about the body's own arithmetic"
		empty = "a nonpositive limit fails the initial check, so the index never leaves the limit it started " +
			"at while the loop makes no passes"
	}
	return []string{
		"the enclosing integer traversal is proved, so the exact number of condition evaluations one entry " +
			"into that loop performs is established for that very loop",
		"this comparison is evaluated once before every body entry and once more when it fails, for a total " +
			"of " + symbol + " + 1 evaluations per entry into the loop",
		ending,
		empty,
		"the comparison's own inclusive time is an established unconditional Θ(1) bound with real evidence " +
			"and no assumption, so one evaluation costs a fixed number of machine steps",
		"the cumulative work is those per-execution costs taken over that count, so it is Θ(1 + " + symbol +
			") and is never zero: a nonpositive limit still evaluates this comparison once and ends the " +
			"loop",
	}
}

func integerDeclarationEvidence(dimension Dimension) []string {
	return []string{
		"the parameter is unchanged and determines all " + dimension.Symbol + " constant-time steps",
		"the function initializes and returns the accumulator even when the loop makes no passes",
	}
}

func integerPairLoopEvidence(dimension Dimension) []string {
	return []string{
		"the loop makes " + dimension.Symbol + " passes and skips the body for a nonpositive limit",
		"the last index is strictly below the limit, so advancing it cannot overflow",
		"each update takes constant time and cannot change the iteration count, even on overflow",
	}
}

func integerPairDeclarationReason(dimension Dimension) string {
	return "each call takes Θ(1 + " + dimension.Symbol + ") for a single traversal plus constant work " +
		"to initialize two values and return one of them"
}

func integerPairDeclarationEvidence(dimension Dimension) []string {
	return []string{
		"the parameter is unchanged and determines all " + dimension.Symbol + " constant-time steps",
		"each pass updates two fixed-width integers in one simultaneous assignment",
		"the function initializes both values and returns one even when the loop makes no passes",
	}
}
