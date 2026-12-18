package analysis

import (
	"go/ast"
	"testing"
)

// The guard reads the slice at the loop's own index, and that indexed read
// carries the per-iteration cost. Without its exact expression cost the
// cases must be refused.
func TestRangeSearchRequiresIndexCost(t *testing.T) {
	const src = `package p
func Lookup(values []int, key int) int {
	for i := range values {
		if values[i] == key {
			return i
		}
	}
	return -1
}
`
	a, fn := costFixture(t, src)
	if _, ok := a.rangeSearchFacts(fn); !ok {
		t.Fatal("valid range search rejected")
	}
	loop, ok := fn.Body.List[0].(*ast.RangeStmt)
	if !ok {
		t.Fatal("missing range statement")
	}
	guard, ok := loop.Body.List[0].(*ast.IfStmt)
	if !ok {
		t.Fatal("missing guard")
	}
	comparison, ok := guard.Cond.(*ast.BinaryExpr)
	if !ok {
		t.Fatal("missing comparison")
	}
	a.expressions[comparison.X] = unknown("missing index cost")
	if _, ok := a.rangeSearchFacts(fn); ok {
		t.Error("accepted a search without the indexed read cost")
	}
}
