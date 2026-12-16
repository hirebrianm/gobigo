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
	file := syntax.Discover([]source.Snapshot{{Path: "/sum.go", Data: []byte(src)}})[0]
	parsed, err := fileTree(file)
	if err != nil {
		t.Fatal(err)
	}
	a := analyzer{nodes: map[ast.Node]*syntax.Node{}, statements: map[ast.Stmt]classification{},
		expressions: map[ast.Expr]classification{}, evidence: collectEvidence(parsed, file.TokenFileSet())}
	a.index(file.Nodes)
	fn := parsed.Decls[0].(*ast.FuncDecl)
	loop := fn.Body.List[1].(*ast.ForStmt)
	if _, ok := a.indexedSumFacts(fn); !ok {
		t.Fatal("valid sum rejected")
	}
	a.statements[loop.Body.List[0]] = unknown("missing addition cost")
	if _, ok := a.indexedSumFacts(fn); ok {
		t.Fatal("accepted sum without an addition cost")
	}
}
