package analysis

import (
	"go/ast"
	"go/token"
)

// TriangularDerivation shows the comparison sum and inclusive time of
// the outer loop. Both proofs must agree on the input size.
func (r Result) TriangularDerivation() ([]string, bool) {
	fact := r.Triangular
	if fact == nil || !triangularOuterTarget(r) {
		return nil, false
	}
	if !triangularFactCohesive(fact) {
		return nil, false
	}
	if !r.Time.ValidTriangularTime() || r.Time.Dimension != fact.Size {
		return nil, false
	}
	symbol, outer := fact.Size.Symbol, fact.Outer
	return []string{
		"Σ(0 ≤ " + outer + " < " + symbol + ") (" + fact.InnerIterations + ") = " + fact.PairIterations,
		"Θ(1 + " + symbol + " + " + fact.PairIterations + ") = Θ(" + r.Time.Expression + ")",
	}, true
}

// Match the exact statement in the verified four-statement declaration.
// Nested loops can share a physical line.
func triangularOuterTarget(r Result) bool {
	if r.Kind != TargetStatement || r.Target == nil || r.Target.Func == nil {
		return false
	}
	loop, ok := r.Target.Node.(*ast.ForStmt)
	if !ok || loop == nil {
		return false
	}
	decl, ok := r.Target.Func.Node.(*ast.FuncDecl)
	if !ok || decl == nil || decl.Body == nil || len(decl.Body.List) != 4 {
		return false
	}
	return decl.Body.List[2] == ast.Stmt(loop)
}

// Check the assumptions and counts used by the equations.
func triangularFactCohesive(fact *Triangular) bool {
	if fact.Scope != triangularScope || fact.Certainty != CertaintyConditional ||
		!hasEvidence(fact.Evidence) || len(fact.Assumptions) != 1 ||
		!isLenNamedShadowAssumption(fact.Assumptions[0]) {
		return false
	}
	symbol, outer := fact.Size.Symbol, fact.Outer
	if outer == symbol || outer == "_" || symbol == "_" ||
		!token.IsIdentifier(outer) || !token.IsIdentifier(symbol) {
		return false
	}
	return fact.OuterIterations == symbol &&
		fact.InnerIterations == triangularInnerCount(symbol, outer) &&
		fact.PairIterations == triangularPairCount(symbol)
}
