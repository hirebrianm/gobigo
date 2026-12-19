package analysis

import (
	"go/ast"
	"testing"
)

// The guard reads the slice at the loop's own index, and that indexed read
// carries the per-iteration cost. Without its exact expression cost the
// cases must be refused, whichever side of the equality the key stands on.
func TestRangeSearchRequiresIndexCost(t *testing.T) {
	const elementLeft = `package p
func Lookup(values []int, key int) int {
	for i := range values {
		if values[i] == key {
			return i
		}
	}
	return -1
}
`
	const keyLeft = `package p
func Lookup(values []int, key int) int {
	for i := range values {
		if key == values[i] {
			return i
		}
	}
	return -1
}
`
	// keyOnLeft marks the fixture whose key stands on the left, so the indexed
	// read the proof has to cost is its right-hand operand.
	for _, testCase := range []struct {
		name      string
		src       string
		keyOnLeft bool
	}{
		{"the element on the left", elementLeft, false},
		{"the key on the left", keyLeft, true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			a, fn := costFixture(t, testCase.src)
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
			indexed := comparison.X
			if testCase.keyOnLeft {
				indexed = comparison.Y
			}
			a.expressions[indexed] = unknown("missing index cost")
			if _, ok := a.rangeSearchFacts(fn); ok {
				t.Error("accepted a search without the indexed read cost")
			}
		})
	}
}
