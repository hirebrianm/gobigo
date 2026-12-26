package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// classifyFixedCount proves constant time per entry for a loop that is a
// direct statement of a non-generic declaration's body. The iteration count
// is independent of inputs even when the body reads a parameter, and the
// proof is the one fixedCountLoop shares with the inner-loop rule.
func (a *analyzer) classifyFixedCount(loop *ast.ForStmt) (classification, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	return a.fixedCountLoop(loop, traversal{declaration: declaration})
}

// fixedCountLoop proves the counted for loop a fixed-count rule admits, in
// either direction: the sole statement of a slice traversal's body or a
// direct statement of a declaration body. The header states the count and
// the direction the index travels; the body proof is one and the same.
func (a *analyzer) fixedCountLoop(loop *ast.ForStmt, state traversal) (classification, bool) {
	header, ok := a.fixedCountHeader(loop)
	if !ok {
		return classification{}, false
	}
	state.ranged = append(state.ranged, header.index)
	if !a.straightLine(loop.Body.List, &state) {
		return classification{}, false
	}
	return constant(fixedCountEvidence(header.direction), fixedCountReason(header.direction)), true
}

// fixedCountHeader is one counted for loop's fixed iteration count, the
// fresh index that drives it, and the direction that index travels, read
// from either accepted direction: the ascending header over the zero start
// and the one-step increment, then the descending header over the fixed
// count start, the exact positive guard and the one-step decrement. Both
// name the count as an integer literal or a supported named int constant,
// so a dynamic start, a shadowed name, a rune, a float, a wider or named
// integer type and inline arithmetic at the start each name no count here.
func (a *analyzer) fixedCountHeader(loop *ast.ForStmt) (fixedCountHeader, bool) {
	if index, bound, ok := a.strictLoopHeader(loop); ok {
		count, ok := a.fixedCountBound(bound, index)
		if !ok {
			return fixedCountHeader{}, false
		}
		return fixedCountHeader{index: index, count: count, direction: integerCountUp}, true
	}
	var count uint64
	var admitted bool
	index, ok := a.guardedCountdownHeader(loop, func(expr ast.Expr) bool {
		count, admitted = a.nonnegativeCount(expr)
		return admitted
	}, a.positiveGuard)
	if !ok {
		return fixedCountHeader{}, false
	}
	return fixedCountHeader{index: index, count: count, direction: integerCountDown}, true
}

// fixedCountHeader is one counted for loop's fixed iteration count, the
// fresh index that drives it, and the direction that index travels.
type fixedCountHeader struct {
	index     *types.Var
	count     uint64
	direction integerDirection
}

// classifyFixedBodyRange proves a complete traversal with constant work
// per element. Only the inner loop receives a cumulative count.
func (a *analyzer) classifyFixedBodyRange(loop *ast.RangeStmt) (classification, bool) {
	inner, ok := innerStatementOf(loop.Body)
	if !ok {
		return classification{}, false
	}
	state, ok := a.traversalHeader(loop)
	if !ok || a.declarationHasProblems(state.declaration) {
		return classification{}, false
	}
	class, ok := a.fixedBodyInner(inner, state)
	if !ok {
		return classification{}, false
	}
	// Reuse the proof when visiting the inner statement.
	a.statements[inner] = class
	dimension := state.dimension()
	lifted := linear(fixedBodyTimeEvidence(dimension.Symbol), dimension, fixedBodyReason(dimension.Symbol))
	lifted.cause = linearLoopCause
	lifted.trips = fixedBodyTrips(state)
	a.recordBodyWork(loop, state)
	return lifted, true
}

// innerStatementOf requires the body to hold exactly one statement and returns it.
func innerStatementOf(body *ast.BlockStmt) (ast.Stmt, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, false
	}
	return body.List[0], true
}

// fixedBodyInner proves the only statement of a counted range body: a counted for loop,
// or a range over a fixed integer bound checked with the traversal's own facts. Every
// other statement is refused here, so this is the only place the body's shape is decided.
func (a *analyzer) fixedBodyInner(inner ast.Stmt, state traversal) (classification, bool) {
	switch loop := inner.(type) {
	case *ast.ForStmt:
		return a.fixedCountLoop(loop, state)
	case *ast.RangeStmt:
		return a.intRangeBody(loop, state)
	default:
		return classification{}, false
	}
}

func fixedBodyTrips(state traversal) *Trips {
	symbol := state.dimension().Symbol
	return &Trips{
		Scope:     "per entry into this loop",
		Dimension: state.dimension(),
		Certainty: CertaintyEstablished,
		Evidence: traversalEvidence(symbol,
			"the body's only statement is a fixed-count loop over a fixed limit, so every entry "+
				"performs one fixed block of work and no path leaves the traversal early"),
	}
}

// fixedBodyReason states why such a loop's inclusive time is linear in its size.
func fixedBodyReason(symbol string) string {
	return "setup takes constant time and each of the " + symbol +
		" elements runs one fixed-count loop, giving Θ(1 + " + symbol + ") per range entry"
}

func fixedBodyTimeEvidence(symbol string) []string {
	return append(linearTimeEvidence(symbol),
		"the body's only statement is a fixed-count loop proved Θ(1) per entry, so that is what each of the "+
			symbol+" body entries costs")
}

// classifyIntRange checks the body of a range over a fixed integer bound.
// A fresh index can be read but is protected from writes.
func (a *analyzer) classifyIntRange(loop *ast.RangeStmt) (classification, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	return a.intRangeBody(loop, traversal{declaration: declaration})
}

// intRangeBody proves the Θ(1) per entry of a range over a fixed integer bound, given
// the facts its enclosing rule already established.
//
// The bound alone fixes the number of passes, so the only remaining question is what
// the body does. nonnegativeCount reads the bound: an integer literal or a named
// nonnegative int constant, and a rune, a float, a wider or named integer type and a
// dynamic limit are refused by that shared reader. A literal too large for an int
// never type-checks, so the enclosing declaration's health check refuses it. The
// loop's own variables are added to the ones the state already protects rather than
// replacing them, so the straight-line check covers every loop variable in scope, and
// the state carries no key, so no indexed read of the ranged parameter is admitted.
func (a *analyzer) intRangeBody(loop *ast.RangeStmt, state traversal) (classification, bool) {
	if _, ok := a.nonnegativeCount(loop.X); !ok {
		return classification{}, false
	}
	if !declaresFreshVariables(loop) {
		return classification{}, false
	}
	if !a.collectRangedVariables(loop, &state) {
		return classification{}, false
	}
	for _, variable := range state.ranged {
		if !isFixedWidthScalar(variable.Type()) {
			return classification{}, false
		}
	}
	if !a.straightLine(loop.Body.List, &state) {
		return classification{}, false
	}
	return constant(intRangeEvidence(), intRangeReason()), true
}

// nonnegativeCount reads the fixed, nonnegative iteration count of one loop header
// bound, the single reader both header forms share: a counted loop's guard limit and
// a bare integer range's expression. The bound is an integer literal, or a direct
// identifier the checker resolved to a named untyped int or int constant — which
// identical aliases share — whose own value may be any expression the checker can
// evaluate, such as 2 * 4.
//
// The count is read once, as the checker's own exact value, and the bound must
// resolve to plain int, which happens only when the count fits: a negative, an
// overflow past MaxInt, an unloaded import, an unparsable literal and inline
// arithmetic at the bound each name no count and admit nothing. A rune, a float or a
// typed constant of another integer type states a different count, and only an
// untyped rune or float constant would silently convert at a guard, so the declared
// type is checked too. Zero is a count a fixed loop header itself states — the body
// never runs and the setup still runs — so this reader admits it, and a rule that
// needs a strictly positive count refuses zero itself.
//
// A named bound the checker will not vouch for names no count either. go/types
// keeps a usable object and value for a name the source declares twice, and a
// constant derived from one inherits that value, so the recovered figure is not a
// fact about the program. This reader declines both, by the constant's object
// identity and never by its name or by any diagnostic prose, so a clean constant
// that shares a name with a faulty one still states its count.
func (a *analyzer) nonnegativeCount(bound ast.Expr) (uint64, bool) {
	switch expr := bound.(type) {
	case *ast.BasicLit:
		if expr.Kind != token.INT {
			return 0, false
		}
	case *ast.Ident:
		konst, ok := a.evidence.object(expr).(*types.Const)
		if !ok || a.evidence.brokenConstants[konst] {
			return 0, false
		}
		if basic, ok := types.Unalias(konst.Type()).(*types.Basic); !ok ||
			(basic.Kind() != types.Int && basic.Kind() != types.UntypedInt) {
			return 0, false
		}
	default:
		return 0, false
	}
	if !isInt(a.evidence.typeOf(bound)) {
		return 0, false
	}
	value := a.evidence.types[bound].Value
	if value == nil || value.Kind() != gobconstant.Int {
		return 0, false
	}
	count, ok := gobconstant.Int64Val(value)
	if !ok || count < 0 {
		return 0, false
	}
	return uint64(count), true
}

// fixedCountBound requires an integer bound the shared reader reads as a nonnegative
// count and the checker resolved to the index type, and reports the count the reader
// reads. A leading minus would make the operand a unary expression.
func (a *analyzer) fixedCountBound(operand ast.Expr, index *types.Var) (uint64, bool) {
	count, ok := a.nonnegativeCount(operand)
	if !ok {
		return 0, false
	}
	if !types.Identical(underlyingOf(a.evidence.typeOf(operand)), underlyingOf(index.Type())) {
		return 0, false
	}
	return count, true
}

// fixedCountReason states the loop's inclusive time per entry and the
// exact figures of one entry: one setup, K + 1 comparisons, one step of the
// index per pass and K constant-time passes through the body. Only the
// step's direction is directional, and the figures are the mathematics of
// the loop, never a machine computation.
func fixedCountReason(direction integerDirection) string {
	step := "K increments"
	if direction == integerCountDown {
		step = "K decrements"
	}
	return "the loop takes Θ(1) per entry. For a fixed limit K it performs one setup, " +
		"K + 1 comparisons, " + step + " and K constant-time passes through the body"
}

func fixedCountEvidence(direction integerDirection) []string {
	if direction == integerCountDown {
		return []string{
			"the fresh index starts at K and decreases by one while it is strictly above zero, " +
				"so the guard admits exactly the positive integers",
			"K fits in the index type, and the guard stops the index at zero, so the decrement " +
				"cannot overflow even for K at the index type's maximum. At K = 0 the body never " +
				"runs and only setup and the first comparison run",
			"each body statement completes in constant time and leaves the index unchanged",
		}
	}
	return []string{
		"the fresh index starts at zero and increases by one while it is strictly below K",
		"K fits in the index type, so the increment cannot overflow. At K = 0 only setup and the first comparison run",
		"each body statement completes in constant time and leaves the index unchanged",
	}
}

func intRangeReason() string {
	return "the limit fixes the number of passes, each with constant work, so the loop takes Θ(1) per entry"
}

func intRangeEvidence() []string {
	return []string{
		"the loop performs setup even when the limit is zero and the body never runs",
		"each statement completes in constant time without changing the iteration variable, if present",
	}
}
