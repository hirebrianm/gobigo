package analysis

import (
	"go/ast"
	"testing"
)

func TestRangeKeyRequiresKnownCostAndExpiresAfterBody(t *testing.T) {
	a, fn := costFixture(t, "package p\nfunc Bump(xs []int) { for i := range xs { xs[i]++ } }")
	loop := fn.Body.List[0].(*ast.RangeStmt)
	access := loop.Body.List[0].(*ast.IncDecStmt).X
	state, ok := a.traversalOf(loop)
	if !ok || !state.keyUsed {
		t.Fatal("valid range-key access rejected")
	}
	if state.key != nil || a.rangeKeyAccess(access, &state) {
		t.Error("range key remains active outside its body")
	}
	a.expressions[access] = unknown("missing index cost")
	if _, ok := a.traversalOf(loop); ok {
		t.Error("accepted a traversal with unknown access cost")
	}
}
