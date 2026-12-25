package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// conditionalShape identifies a single guarded increment in a slice range.
type conditionalShape struct {
	state     traversal
	statement *ast.IfStmt
	increment ast.Stmt
	// thresholdIsParameter records that the operand across from the guarded one was
	// a signed integer parameter rather than the literal zero, so the evidence can
	// name what the guard actually compares against.
	thresholdIsParameter bool
}

// conditionalFacts checks the body shape before resolving the header.
// The comparison must use the loop's own signed storage against the literal zero
// or against a signed integer parameter of the enclosing declaration, with the
// threshold on either side. The destination must resolve to integer storage
// declared locally before this loop.
func (a *analyzer) conditionalFacts(loop *ast.RangeStmt) (conditionalShape, bool) {
	statement, condition, increment, ok := conditionalBody(loop.Body)
	if !ok {
		return conditionalShape{}, false
	}
	state, ok := a.traversalHeader(loop)
	if !ok || a.declarationHasProblems(state.declaration) {
		return conditionalShape{}, false
	}
	if !isComparison(condition.Op) {
		return conditionalShape{}, false
	}
	// The threshold may sit on either side of the comparison, and the operand
	// across from it is the one that must be the loop's own signed storage. The
	// condition itself is classified as written; no operator is swapped.
	var operand ast.Expr
	parameter := false
	switch {
	case a.thresholdOperand(condition.Y, &state):
		operand, parameter = condition.X, !zeroLiteral(condition.Y)
	case a.thresholdOperand(condition.X, &state):
		operand, parameter = condition.Y, !zeroLiteral(condition.X)
	default:
		return conditionalShape{}, false
	}
	if !a.guardedOperand(operand, &state) {
		return conditionalShape{}, false
	}
	if !constantPerExecution(a.classifyExpr(condition)) {
		return conditionalShape{}, false
	}
	incrementExpr := incrementTarget(increment)
	counter := a.objectOf(incrementExpr)
	if counter == nil || !isInteger(counter.Type()) || !a.declaredBeforeLoop(counter, &state) {
		return conditionalShape{}, false
	}
	// The step is settled before the update is classified, so a statement the rule
	// refuses leaves no classification of its own behind.
	if a.isRangedVariable(incrementExpr, &state) || !a.counterStep(increment, counter) {
		return conditionalShape{}, false
	}
	if !constantPerExecution(a.classifyStatement(increment)) {
		return conditionalShape{}, false
	}
	return conditionalShape{
		state:                state,
		statement:            statement,
		increment:            increment,
		thresholdIsParameter: parameter,
	}, true
}

// thresholdOperand reports whether one operand of the comparison may take the part the
// literal zero takes: either that literal, or a signed integer parameter of the
// enclosing declaration.
//
// A parameter qualifies by the checker's own object identity with the declaration's
// parameter list and never by name, so a local, a package variable, a range variable,
// an arithmetic expression and a call are each refused. Nothing here claims anything
// about the value the parameter holds, before the loop or inside it: the guard costs
// the same comparison either way and the counts below never depend on that value.
func (a *analyzer) thresholdOperand(operand ast.Expr, state *traversal) bool {
	if zeroLiteral(operand) {
		return true
	}
	variable := a.objectOf(operand)
	if variable == nil {
		return false
	}
	parameter := a.declaredParameter(state.declaration, variable)
	return parameter != nil && isSignedInteger(parameter.Type())
}

// guardedOperand reports whether the operand across from the threshold is the loop's
// own signed storage, read once per iteration at constant cost.
//
// A header that binds a value guards that value itself. A header with no value guards
// one element of the ranged parameter, and only at the header's own fresh key: the
// parameter and the key are matched by the checker's own objects, so an offset index, a
// second slice and a key the body reassigns are each refused rather than reasoned
// about. The body holds nothing but this condition and the guarded increment, whose
// destination is a local of its own, so neither the key nor the slice is ever written.
func (a *analyzer) guardedOperand(operand ast.Expr, state *traversal) bool {
	if state.loop.Value != nil {
		value := a.objectOf(state.loop.Value)
		if value == nil || !isSignedInteger(value.Type()) {
			return false
		}
		return a.resolvedScalar(operand) && a.objectOf(operand) == value
	}
	if !sumKeyHeader(state.loop) {
		return false
	}
	key := a.freshRangeKey(state.loop)
	slice, ok := underlyingOf(state.parameter.Type()).(*types.Slice)
	if key == nil || !ok || !isSignedInteger(slice.Elem()) {
		return false
	}
	if !a.indexedTerm(operand, state.parameter, key) {
		return false
	}
	// The access is asked the same question as the condition: an element read the
	// rules cannot cost at a constant number of steps states nothing here.
	return constantPerExecution(a.classifyExpr(operand))
}

// conditionalRange proves the inclusive time of one range whose body is a single
// conditional increment, and records the work of the block and of the increment it
// holds.
//
// The loop keeps the ordinary shape of a proved range result: the same dimension, the
// same body count, and a linear inclusive time of the same cause. What the body decides
// is stated only on the two cumulative records, so no data-dependent figure ever
// reaches the bound.
func (a *analyzer) conditionalRange(shape conditionalShape) classification {
	dimension := shape.state.dimension()
	symbol := dimension.Symbol
	// Derive once whether the guard reads an element at the key (no value header) or a
	// bound value (value header present).
	guardReadsElement := shape.state.loop.Value == nil
	// The block is reached by the walk after the loop, so its result is held in the
	// memo here and the walk reuses it rather than classifying an if a second way.
	a.statements[shape.statement] = constant(
		conditionalStatementEvidence(guardReadsElement, shape.thresholdIsParameter),
		conditionalStatementReason())
	a.cumulative[shape.statement] = &Cumulative{
		Loop:       a.nodes[shape.state.loop].Range.Start.Line,
		Over:       CumulativeConditional,
		Scope:      cumulativeScope(CumulativeRange),
		Dimension:  dimension,
		Kind:       Theta,
		Expression: symbol,
		Count:      symbol,
		Certainty:  CertaintyEstablished,
		Evidence:   conditionalEvaluationEvidence(symbol),
	}
	a.cumulative[shape.increment] = &Cumulative{
		Loop:       a.nodes[shape.state.loop].Range.Start.Line,
		Over:       CumulativeRange,
		Scope:      cumulativeScope(CumulativeRange),
		Dimension:  dimension,
		Kind:       BigO,
		Expression: symbol,
		Count:      "0 to " + symbol,
		Certainty:  CertaintyEstablished,
		Evidence:   conditionalIncrementEvidence(symbol),
	}
	class := linear(conditionalTimeEvidence(symbol), dimension, conditionalTimeReason(symbol))
	class.cause = linearLoopCause
	class.trips = conditionalTrips(dimension, guardReadsElement)
	return class
}

// conditionalTrips states the body count of the range the shape's block sits in.
//
// The count is the same one an ordinary proved range states, and it rests on the same
// facts. The evidence names this body rather than the straight-line allowlist, because
// the allowlist is what a conditional body statement is not on and what the rule
// accounts for instead. A shape that guards one element at its own fresh key states that
// access too, and why it is in bounds.
func conditionalTrips(dimension Dimension, guardReadsElement bool) *Trips {
	symbol := dimension.Symbol
	evidence := []string{
		"the loop is a direct statement of a non-generic function declaration's own body, so every " +
			"statement of that body belongs to one invocation and none of them is shared",
		"the ranged expression is that declaration's own slice parameter of fixed-width scalar elements, " +
			"matched by the checker's own object identity and never by name",
		"Go evaluates the range expression once, so " + symbol + " is the length the slice held at range " +
			"entry, and a nil or empty slice gives zero",
		"the body holds exactly one conditional statement, which runs to completion whatever its " +
			"condition decides, so no path leaves the traversal early",
		"the checker reported no problem anywhere in the enclosing declaration, so its evidence is " +
			"complete rather than partly missing",
	}
	if guardReadsElement {
		evidence = append(evidence, rangeKeyEvidence)
	}
	return &Trips{
		Scope:     "per entry into this loop",
		Dimension: dimension,
		Certainty: CertaintyEstablished,
		Evidence:  evidence,
	}
}

// conditionalBody requires an if with no init and no else, and one statement in
// its body. The caller settles that statement's shape with incrementTarget and
// counterStep, which is what admits every one-step spelling of the increment.
func conditionalBody(body *ast.BlockStmt) (*ast.IfStmt, *ast.BinaryExpr, ast.Stmt, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, nil, nil, false
	}
	statement, ok := body.List[0].(*ast.IfStmt)
	if !ok || statement.Init != nil || statement.Else != nil ||
		statement.Body == nil || len(statement.Body.List) != 1 {
		return nil, nil, nil, false
	}
	condition, ok := statement.Cond.(*ast.BinaryExpr)
	if !ok {
		return nil, nil, nil, false
	}
	return statement, condition, statement.Body.List[0], true
}

// incrementTarget returns the expression the increment writes, or nil when the
// statement has no single assignment target.
func incrementTarget(stmt ast.Stmt) ast.Expr {
	switch s := stmt.(type) {
	case *ast.IncDecStmt:
		return s.X
	case *ast.AssignStmt:
		if len(s.Lhs) == 1 {
			return s.Lhs[0]
		}
	}
	return nil
}

// objectOf returns the variable an expression denotes, or nil when it denotes none.
//
// An identifier is read as the use it is and never through the definitions alone,
// because an identifier that refers to storage declared elsewhere has no definition of
// its own here. That is what makes one object one variable across the loop's own
// header, the condition's operand and the increment's target.
func (a *analyzer) objectOf(expr ast.Expr) *types.Var {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return nil
	}
	variable, _ := a.evidence.object(ident).(*types.Var)
	return variable
}

// declaredBeforeLoop reports whether an object is storage the enclosing declaration's
// own body declares ahead of the loop, which is what makes it one counter rather than
// a parameter, a range variable, or something another loop declares.
func (a *analyzer) declaredBeforeLoop(variable *types.Var, state *traversal) bool {
	body := state.declaration.Body
	if body == nil || body.Lbrace == token.NoPos || state.loop == nil {
		return false
	}
	position := variable.Pos()
	return position.IsValid() && position > body.Lbrace && position < state.loop.Pos()
}

// zeroLiteral reports whether an operand is the literal integer zero.
func zeroLiteral(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	return ok && literal.Kind == token.INT && literal.Value == "0"
}

// isSignedInteger restricts the rule to types with values on both sides of zero.
func isSignedInteger(typ types.Type) bool {
	info, ok := integerInfo(typ)
	return ok && info&types.IsInteger != 0 && info&types.IsUnsigned == 0
}

// isInteger accepts signed and unsigned integers, including untyped
// integer and rune constants. A type parameter does not resolve to a basic type.
func isInteger(typ types.Type) bool {
	info, ok := integerInfo(typ)
	return ok && info&types.IsInteger != 0
}

// integerInfo resolves aliases and named types once for both integer predicates.
func integerInfo(typ types.Type) (types.BasicInfo, bool) {
	basic, ok := underlyingOf(typ).(*types.Basic)
	if !ok {
		return 0, false
	}
	info := basic.Info()
	if info&(types.IsNumeric|types.IsBoolean) == 0 {
		return 0, false
	}
	return info, true
}

// conditionalTimeReason accounts for a fixed setup and constant work per element.
func conditionalTimeReason(symbol string) string {
	return "one setup and " + symbol + " iterations, each with one comparison and at most one increment"
}

func conditionalTimeEvidence(symbol string) []string {
	return []string{
		"the range visits all " + symbol + " elements, with constant setup even for an empty slice",
		"each iteration does constant work regardless of the comparison result",
	}
}

func conditionalStatementReason() string {
	return "one comparison and at most one increment, each costing Θ(1)"
}

// conditionalStatementEvidence names the two halves of the guard: what is compared, and
// the one operation the comparison guards. The threshold is named as written, so a
// parameter is never reported as the literal zero it is not.
func conditionalStatementEvidence(guardReadsElement, thresholdIsParameter bool) []string {
	operand, threshold := "the signed integer range value", "zero"
	if guardReadsElement {
		operand = "one element of the ranged slice, read at the loop's own fresh key"
		threshold = "the literal zero"
	}
	if thresholdIsParameter {
		threshold = "a signed integer parameter of the enclosing declaration"
	}
	return []string{
		"the condition compares " + operand + " with " + threshold,
		"the only guarded operation increments a local fixed-width integer",
	}
}

func conditionalEvaluationEvidence(symbol string) []string {
	return []string{"each of the " + symbol + " iterations evaluates the condition once at constant cost"}
}

func conditionalIncrementEvidence(symbol string) []string {
	return []string{
		"only matching elements trigger the constant-time increment",
		"between zero and " + symbol + " elements can match",
	}
}
