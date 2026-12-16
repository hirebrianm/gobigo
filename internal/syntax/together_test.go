package syntax_test

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

func TestDiscoverTogether(t *testing.T) {
	inputs := []source.Snapshot{
		snap("/a.go", "package p\nfunc A() {}\n"),
		snap("/empty.go", ""),
		snap("/bad.go", "package p\nfunc Bad(\n"),
		snap("/last.go", "\ufeffpackage p\r\n//line elsewhere.go:90\r\nfunc Last() {}\r\n"),
	}
	files, set := syntax.DiscoverTogether(inputs)
	if set == nil || len(files) != len(inputs) {
		t.Fatalf("got %d files and set %v", len(files), set)
	}
	var previous token.Pos
	for i, f := range files {
		input := inputs[i]
		single := syntax.Discover([]source.Snapshot{input})[0]
		if f.Path != input.Path || f.Complete != single.Complete || !f.MatchesSnapshot(input) ||
			!slices.Equal(f.Diagnostics, single.Diagnostics) || len(f.Nodes) != len(single.Nodes) || len(f.Comments) != len(single.Comments) {
			t.Fatalf("%s: batch and standalone discovery differ", input.Path)
		}
		own := f.TokenFileSet()
		if own == nil || own.File(previous) != nil || f.Physical(previous).Valid() {
			t.Fatalf("%s: position from preceding file resolved", f.Path)
		}
		first := previous + 1
		tf := set.File(first)
		if tf == nil || tf != own.File(first) || tf.Name() != f.Path || tf.Size() != len(input.Data) {
			t.Fatalf("%s: wrong token file", f.Path)
		}
		previous = tf.Pos(tf.Size())
		for j, node := range f.Nodes {
			a, ok := f.Excerpt(node)
			b, want := single.Excerpt(single.Nodes[j])
			if ok != want || a != b || node.Range != single.Nodes[j].Range {
				t.Fatalf("%s: node %d excerpt or range changed", f.Path, j)
			}
		}
	}
	last := files[3].Nodes[0].Node.(*ast.File).Decls[0].Pos()
	if p := set.PositionFor(last, false); p.Filename != "/last.go" || p.Line != 3 || p.Column != 1 {
		t.Fatalf("unexpected physical position %v", p)
	}
	inputs[3].Data[0] = '!'
	if files[3].MatchesSnapshot(inputs[3]) {
		t.Error("matched an edited snapshot")
	}
}

func TestDiscoverTogetherResolvesSibling(t *testing.T) {
	const helper = "package p\nfunc Helper() int {return 7}\n"
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		snap("/use.go", "package p\nfunc Use() int {return Helper()}\n"),
		snap("/helper.go", helper),
	})
	trees := []*ast.File{files[0].Nodes[0].Node.(*ast.File), files[1].Nodes[0].Node.(*ast.File)}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}
	if _, err := new(types.Config).Check("p", set, trees, info); err != nil {
		t.Fatal(err)
	}
	def := info.Defs[trees[1].Decls[0].(*ast.FuncDecl).Name]
	for id, obj := range info.Uses {
		if id.Name != "Helper" {
			continue
		}
		if obj != def || set.PositionFor(id.Pos(), false).Filename != "/use.go" {
			t.Fatal("wrong sibling binding")
		}
		if p := set.PositionFor(obj.Pos(), false); p.Filename != "/helper.go" || p.Offset != strings.Index(helper, "Helper") {
			t.Fatalf("wrong declaration position %v", p)
		}
		return
	}
	t.Fatal("no reference to Helper")
}

func TestDiscoverTogetherEmpty(t *testing.T) {
	files, set := syntax.DiscoverTogether(nil)
	if len(files) != 0 || set == nil || set.Base() != 1 {
		t.Fatal("expected a fresh empty file set")
	}
}
