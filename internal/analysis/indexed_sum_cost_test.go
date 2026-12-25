package analysis

import (
	"go/ast"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Keep the source unchanged and vary only the evidence for its addition.
// A known number of steps cannot justify a bound when their cost is unknown.
func TestIndexedSumRequiresAdditionCost(t *testing.T) {
	const src = `package p
func Sum(xs []int) int {
 total := 0
 for i := 0; i < len(xs); i++ { total += xs[i] }
 return total
}`
	a, fn := costFixture(t, src)
	loop := fn.Body.List[1].(*ast.ForStmt)
	if _, _, ok := a.indexedSumFacts(fn); !ok {
		t.Fatal("valid sum rejected")
	}
	a.statements[loop.Body.List[0]] = unknown("missing addition cost")
	if _, _, ok := a.indexedSumFacts(fn); ok {
		t.Fatal("accepted sum without an addition cost")
	}
}

// TestIndexedSumCountdownsRequireEveryCost varies the evidence for each descending sum's
// start, guard, update and addition one at a time. No known shape justifies a bound when
// any one of those costs is unknown, and neither start stands in for the other's.
func TestIndexedSumCountdownsRequireEveryCost(t *testing.T) {
	for _, descending := range []struct {
		name string
		src  string
	}{
		{"length start", `package p
func Sum(xs []int) int {
 total := 0
 for i := len(xs); i > 0; i-- { total += xs[i-1] }
 return total
}`},
		{"inclusive start", `package p
func Sum(xs []int) int {
 total := 0
 for k := len(xs) - 1; k >= 0; k-- { total += xs[k] }
 return total
}`},
	} {
		a, fn := costFixture(t, descending.src)
		loop := fn.Body.List[1].(*ast.ForStmt)
		if _, _, ok := a.indexedSumFacts(fn); !ok {
			t.Fatalf("valid %s sum rejected", descending.name)
		}
		start := loop.Init.(*ast.AssignStmt).Rhs[0]
		savedStart, savedGuard := a.expressions[start], a.expressions[loop.Cond]
		savedUpdate, savedAddition := a.statements[loop.Post], a.statements[loop.Body.List[0]]

		a.expressions[start] = unknown("missing start cost")
		if _, _, ok := a.indexedSumFacts(fn); ok {
			t.Errorf("accepted %s sum without a start cost", descending.name)
		}
		a.expressions[start] = savedStart

		a.expressions[loop.Cond] = unknown("missing guard cost")
		if _, _, ok := a.indexedSumFacts(fn); ok {
			t.Errorf("accepted %s sum without a guard cost", descending.name)
		}
		a.expressions[loop.Cond] = savedGuard

		a.statements[loop.Post] = unknown("missing update cost")
		if _, _, ok := a.indexedSumFacts(fn); ok {
			t.Errorf("accepted %s sum without an update cost", descending.name)
		}
		a.statements[loop.Post] = savedUpdate

		a.statements[loop.Body.List[0]] = unknown("missing addition cost")
		if _, _, ok := a.indexedSumFacts(fn); ok {
			t.Errorf("accepted %s sum without an addition cost", descending.name)
		}
		a.statements[loop.Body.List[0]] = savedAddition
	}
}

func TestIntegerTraversalRequiresEveryCost(t *testing.T) {
	for _, src := range []string{
		`package p
func Count(n int) int {
 c := 0
 for range n { c++ }
 return c
}`,
		`package p
func Term(n int) int {
 a, b := 2, 3
 for range n { a, b = b, a+b }
 return a
}`,
	} {
		a, fn := costFixture(t, src)
		if _, ok := a.proveIntegerTraversal(fn); !ok {
			t.Fatalf("valid traversal rejected: %s", fn.Name)
		}
		body := fn.Body.List
		for _, stmt := range []ast.Stmt{body[0], body[1].(*ast.RangeStmt).Body.List[0], body[2]} {
			saved := a.statements[stmt]
			a.statements[stmt] = unknown("missing statement cost")
			if _, ok := a.proveIntegerTraversal(fn); ok {
				t.Errorf("%s accepted without cost of %T", fn.Name, stmt)
			}
			a.statements[stmt] = saved
		}
	}

}

func costFixture(t *testing.T, src string) (*analyzer, *ast.FuncDecl) {
	t.Helper()
	file := syntax.Discover([]source.Snapshot{{Path: "/sum.go", Data: []byte(src)}})[0]
	parsed, err := fileTree(file)
	if err != nil {
		t.Fatal(err)
	}
	a := analyzer{nodes: map[ast.Node]*syntax.Node{}, cumulative: map[ast.Node]*Cumulative{}, statements: map[ast.Stmt]classification{},
		expressions: map[ast.Expr]classification{}, evidence: collectEvidence(parsed, file.TokenFileSet())}
	a.index(file.Nodes)
	return &a, parsed.Decls[0].(*ast.FuncDecl)
}

func TestCounterRequiresGuardAndIncrementCosts(t *testing.T) {
	const src = `package p
func Count(n int) int {
 i:=0
 for i<n { i++ }
 return i
}`
	a, fn := costFixture(t, src)
	loop := fn.Body.List[1].(*ast.ForStmt)
	if _, ok := a.proveIntegerTraversal(fn); !ok {
		t.Fatal("valid counter rejected")
	}
	guard := a.expressions[loop.Cond]
	a.expressions[loop.Cond] = unknown("missing guard")
	if _, ok := a.proveIntegerTraversal(fn); ok {
		t.Error("accepted unpriced guard")
	}
	a.expressions[loop.Cond] = guard
	a.statements[loop.Body.List[0]] = unknown("missing increment")
	if _, ok := a.proveIntegerTraversal(fn); ok {
		t.Error("accepted unpriced increment")
	}
}

func TestHalvingCounterRequiresEveryCost(t *testing.T) {
	const src = `package p
func Steps(n int) int {
 c:=0
 for n>1 { n/=2; c++ }
 return c
}`
	a, fn := costFixture(t, src)
	body := fn.Body.List
	loop := body[1].(*ast.ForStmt)
	if _, ok := a.counterHalvingLoop(loop); !ok {
		t.Fatal("valid counter rejected")
	}
	for _, step := range []ast.Stmt{body[0], loop.Body.List[0], loop.Body.List[1], body[2]} {
		saved := a.statements[step]
		a.statements[step] = unknown("missing cost")
		if _, ok := a.counterHalvingLoop(loop); ok {
			t.Errorf("accepted missing cost of %T", step)
		}
		a.statements[step] = saved
	}
	a.expressions[loop.Cond] = unknown("missing guard")
	if _, ok := a.counterHalvingLoop(loop); ok {
		t.Fatal("accepted missing guard cost")
	}
}
