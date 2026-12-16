package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// classifyFixedCount proves constant time per entry. The iteration count
// is independent of inputs even when the body reads a parameter.
func (a *analyzer) classifyFixedCount(loop *ast.ForStmt) (classification, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	return a.fixedCountLoop(loop, traversal{declaration: declaration})
}

// fixedCountLoop protects the index and any enclosing range variables
// from writes. The shared header check requires a zero start and unit step.
func (a *analyzer) fixedCountLoop(loop *ast.ForStmt, state traversal) (classification, bool) {
	index, bound, ok := a.strictLoopHeader(loop)
	if !ok || !a.fixedCountBound(bound, index) {
		return classification{}, false
	}
	state.ranged = append(state.ranged, index)
	if !a.straightLine(loop.Body.List, &state) {
		return classification{}, false
	}
	return constant(fixedCountEvidence(), fixedCountReason()), true
}

// classifyFixedBodyRange proves a complete traversal with constant work
// per element. Only the inner loop receives a cumulative count.
func (a *analyzer) classifyFixedBodyRange(loop *ast.RangeStmt) (classification, bool) {
	inner, ok := innerLoopOf(loop.Body)
	if !ok {
		return classification{}, false
	}
	state, ok := a.traversalHeader(loop)
	if !ok || a.declarationHasProblems(state.declaration) {
		return classification{}, false
	}
	class, ok := a.fixedCountLoop(inner, state)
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

// innerLoopOf requires a for loop as the body's only statement.
func innerLoopOf(body *ast.BlockStmt) (*ast.ForStmt, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, false
	}
	inner, ok := body.List[0].(*ast.ForStmt)
	return inner, ok
}

func fixedBodyTrips(state traversal) *Trips {
	symbol := state.dimension().Symbol
	return &Trips{
		Scope:     "per entry into this loop",
		Dimension: state.dimension(),
		Certainty: CertaintyEstablished,
		Evidence: traversalEvidence(symbol,
			"the body's only statement is a fixed-count for loop over a literal limit, so every entry "+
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
		"the body's only statement is a fixed-count for loop proved Θ(1) per entry, so that is what each of the "+
			symbol+" body entries costs")
}

// classifyIntRange checks the body of a range over an integer literal.
// A fresh index can be read but is protected from writes.
func (a *analyzer) classifyIntRange(loop *ast.RangeStmt) (classification, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	if !declaresFreshVariables(loop) {
		return classification{}, false
	}
	state := traversal{declaration: declaration}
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

// fixedCountBound requires an integer literal converted to the index type
// by the checker. A leading minus would make the operand a unary expression.
func (a *analyzer) fixedCountBound(operand ast.Expr, index *types.Var) bool {
	literal, ok := operand.(*ast.BasicLit)
	if !ok || literal.Kind != token.INT {
		return false
	}
	return types.Identical(underlyingOf(a.evidence.typeOf(operand)), underlyingOf(index.Type()))
}

func fixedCountReason() string {
	return "the loop takes Θ(1) per entry. For a fixed literal limit K it performs one setup, " +
		"K + 1 comparisons, K increments and K constant-time passes through the body"
}

func fixedCountEvidence() []string {
	return []string{
		"the fresh index starts at zero and increases by one while it is strictly below K",
		"K fits in the index type, so the increment cannot overflow. At K = 0 only setup and the first comparison run",
		"each body statement completes in constant time and leaves the index unchanged",
	}
}

func intRangeReason() string {
	return "the literal fixes the number of passes, each with constant work, so the loop takes Θ(1) per entry"
}

func intRangeEvidence() []string {
	return []string{
		"the loop performs setup even when the literal is zero and the body never runs",
		"each statement completes in constant time without changing the iteration variable, if present",
	}
}
