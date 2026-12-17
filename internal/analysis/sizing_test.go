package analysis

import (
	"go/ast"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

func TestResultCapacityHint(t *testing.T) {
	// Operators inside array lengths and type constraints should not
	// reserve space. The same operators in a function body need results.
	const src = `package sample
type Block [1 + 2 + 3 + 4]byte
type Integer interface { int | int32 | int64 }
func F(n int) int {
 var x = n + 1
 return x
}
`
	file := syntax.Discover([]source.Snapshot{{Path: "/sample.go", Data: []byte(src)}})[0]
	if !file.Complete {
		t.Fatal(file.Diagnostics)
	}
	a := analyzer{nodes: make(map[ast.Node]*syntax.Node)}
	// Count two type declarations, F, the local declaration, n+1 and the return.
	if got := a.index(file.Nodes); got != 6 {
		t.Fatalf("reserved %d slots, want 6", got)
	}
	for _, node := range file.Nodes {
		if a.nodes[node.Node] != node {
			t.Fatalf("missing discovery record for %T", node.Node)
		}
	}
	copyOfFile := *file.Nodes[0]
	if got := a.index([]*syntax.Node{nil, {}, &copyOfFile}); got != 0 || a.nodes[copyOfFile.Node] != file.Nodes[0] {
		t.Error("duplicate or empty nodes changed the index")
	}
}

func TestEmptyFileHasNoResults(t *testing.T) {
	file := syntax.Discover([]source.Snapshot{{Path: "/empty.go", Data: []byte("package sample")}})[0]
	report, err := Analyze(file)
	if err != nil || report.Results != nil {
		t.Fatalf("unexpected results %v or error %v", report.Results, err)
	}
}
