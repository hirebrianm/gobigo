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
	index, bound, ok := a.strictLoopHeader(loop)
	if !ok || !a.fixedCountBound(bound, index) {
		return classification{}, false
	}
	// The body may read the index and may not store into it.
	state := traversal{declaration: declaration, ranged: []*types.Var{index}}
	if !a.straightLine(loop.Body.List, &state) {
		return classification{}, false
	}
	return constant(fixedCountEvidence(), fixedCountReason()), true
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
