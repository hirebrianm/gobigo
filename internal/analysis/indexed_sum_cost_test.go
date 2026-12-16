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
	if _, ok := a.indexedSumFacts(fn); !ok {
		t.Fatal("valid sum rejected")
	}
	a.statements[loop.Body.List[0]] = unknown("missing addition cost")
	if _, ok := a.indexedSumFacts(fn); ok {
		t.Fatal("accepted sum without an addition cost")
	}
}

func TestIntegerTraversalRequiresEveryCost(t *testing.T) {
	const src = `package p
func Count(n int) int {
 c := 0
 for range n { c++ }
 return c
}`
	a, fn := costFixture(t, src)
	if _, _, ok := a.integerTraversalFacts(fn); !ok {
		t.Fatal("valid traversal rejected")
	}
	body := fn.Body.List
	for _, stmt := range []ast.Stmt{body[0], body[1].(*ast.RangeStmt).Body.List[0], body[2]} {
		saved := a.statements[stmt]
		a.statements[stmt] = unknown("missing statement cost")
		if _, _, ok := a.integerTraversalFacts(fn); ok {
			t.Errorf("accepted traversal without cost of %T", stmt)
		}
		a.statements[stmt] = saved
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
	if _, _, ok := a.integerTraversalFacts(fn); !ok {
		t.Fatal("valid counter rejected")
	}
	guard := a.expressions[loop.Cond]
	a.expressions[loop.Cond] = unknown("missing guard")
	if _, _, ok := a.integerTraversalFacts(fn); ok {
		t.Error("accepted unpriced guard")
	}
	a.expressions[loop.Cond] = guard
	a.statements[loop.Body.List[0]] = unknown("missing increment")
	if _, _, ok := a.integerTraversalFacts(fn); ok {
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
