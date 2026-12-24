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
}

// conditionalFacts checks the body shape before resolving the header.
// The comparison must use the range value itself against literal zero,
// with the zero on either side. The destination must resolve to integer
// storage declared locally before this loop.
func (a *analyzer) conditionalFacts(loop *ast.RangeStmt) (conditionalShape, bool) {
	statement, condition, increment, ok := conditionalBody(loop.Body)
	if !ok {
		return conditionalShape{}, false
	}
	state, ok := a.traversalHeader(loop)
	if !ok || a.declarationHasProblems(state.declaration) {
		return conditionalShape{}, false
	}
	value := a.objectOf(loop.Value)
	if value == nil || !isSignedInteger(value.Type()) {
		return conditionalShape{}, false
	}
	if !isComparison(condition.Op) {
		return conditionalShape{}, false
	}
	// The literal zero may sit on either side of the comparison, and the
	// operand across from it is the one that must be the range value. The
	// condition itself is classified as written; no operator is swapped.
	var operand ast.Expr
	switch {
	case zeroLiteral(condition.Y):
		operand = condition.X
	case zeroLiteral(condition.X):
		operand = condition.Y
	default:
		return conditionalShape{}, false
	}
	if !a.resolvedScalar(operand) {
		return conditionalShape{}, false
	}
	if a.objectOf(operand) != value {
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
	return conditionalShape{state: state, statement: statement, increment: increment}, true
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
	// The block is reached by the walk after the loop, so its result is held in the
	// memo here and the walk reuses it rather than classifying an if a second way.
	a.statements[shape.statement] = constant(conditionalStatementEvidence(),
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
	class.trips = conditionalTrips(dimension)
	return class
}

// conditionalTrips states the body count of the range the shape's block sits in.
//
// The count is the same one an ordinary proved range states, and it rests on the same
// facts. The evidence names this body rather than the straight-line allowlist, because
// the allowlist is what a conditional body statement is not on and what the rule
// accounts for instead.
func conditionalTrips(dimension Dimension) *Trips {
	symbol := dimension.Symbol
	return &Trips{
		Scope:     "per entry into this loop",
		Dimension: dimension,
		Certainty: CertaintyEstablished,
		Evidence: []string{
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
		},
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

func conditionalStatementEvidence() []string {
	return []string{
		"the condition compares the signed integer range value with zero",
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
