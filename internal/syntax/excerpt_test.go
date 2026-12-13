package syntax_test

import (
	"go/ast"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These tests cover File.Excerpt, the one place this package hands source text
// back. The contract is narrow: the bytes are the snapshot's own bytes for the
// node's physical range, and anything else is refused rather than approximated.

// excerptFixture holds one function declaration and one binary operation inside it,
// the two shapes a consumer quotes: a whole declaration and an expression whose
// source spans a line.
const excerptFixture = "package demo\n" +
	"\n" +
	"func Add(a, b int) int {\n" +
	"\treturn a +\n" +
	"\t\tb\n" +
	"}\n"

// discover returns the discovery result for one in-memory snapshot.
func discover(t *testing.T, path, src string) syntax.File {
	t.Helper()
	file := syntax.Discover([]source.Snapshot{{Path: path, Data: []byte(src)}})[0]
	if !file.Complete {
		t.Fatalf("the fixture did not parse completely: %v", file.Diagnostics)
	}
	return file
}

// TestExcerptReturnsTheSnapshotBytes verifies that an excerpt is the exact source
// bytes a discovered node occupies, with no trimming, re-encoding, or rendering.
func TestExcerptReturnsTheSnapshotBytes(t *testing.T) {
	file := discover(t, "/gobigo-fixture/demo.go", excerptFixture)

	var declarations, operations int
	for _, node := range file.Nodes {
		switch node.Node.(type) {
		case *ast.FuncDecl:
			declarations++
			if got, want := excerpt(t, file, node), "func Add(a, b int) int {\n\treturn a +\n\t\tb\n}"; got != want {
				t.Errorf("the declaration's excerpt is %q, want %q", got, want)
			}
		case *ast.BinaryExpr:
			operations++
			if got, want := excerpt(t, file, node), "a +\n\t\tb"; got != want {
				t.Errorf("the operation's excerpt is %q, want the source across its own line break %q", got, want)
			}
		}
	}
	if declarations != 1 || operations != 1 {
		t.Errorf("the fixture holds %d declarations and %d operations, want one of each", declarations, operations)
	}
}

// TestExcerptMatchesTheNodeRange verifies that an excerpt is exactly the bytes the
// node's own range denotes, for every node the result holds.
func TestExcerptMatchesTheNodeRange(t *testing.T) {
	file := discover(t, "/gobigo-fixture/demo.go", excerptFixture)
	data := []byte(excerptFixture)

	for _, node := range file.Nodes {
		text, ok := file.Excerpt(node)
		if !node.Range.Valid() {
			if ok {
				t.Errorf("the node at line %d has an invalid range but yielded an excerpt",
					node.Range.Start.Line)
			}
			continue
		}
		if !ok {
			t.Errorf("the node at line %d has a valid range but yielded no excerpt", node.Range.Start.Line)
			continue
		}
		if want := string(data[node.Range.Start.Offset:node.Range.End.Offset]); text != want {
			t.Errorf("the excerpt at line %d is %q, want the range's bytes %q",
				node.Range.Start.Line, text, want)
		}
	}
}

// TestExcerptRefusesAForeignNode verifies the membership rule: a node another
// discovery result holds, a nil node, and a result this package did not discover
// all yield nothing rather than bytes read from the wrong tree.
func TestExcerptRefusesAForeignNode(t *testing.T) {
	first := discover(t, "/gobigo-fixture/first.go", excerptFixture)
	second := discover(t, "/gobigo-fixture/second.go", "package other\n\nfunc G() {}\n")

	for _, node := range second.Nodes {
		if text, ok := first.Excerpt(node); ok {
			t.Fatalf("the first result yielded %q for a node of the second result", text)
		}
	}
	if text, ok := first.Excerpt(nil); ok {
		t.Errorf("a nil node yielded %q, want nothing", text)
	}
	var zero syntax.File
	if text, ok := zero.Excerpt(&syntax.Node{}); ok {
		t.Errorf("a zero result yielded %q, want nothing", text)
	}
	// A node the first result does hold is still accepted, so the refusal above is
	// membership and not a blanket failure.
	if _, ok := first.Excerpt(first.Nodes[1]); !ok {
		t.Error("a node the result holds yielded no excerpt")
	}
}

// TestExcerptRefusesAForgedRange verifies that Node.Range is not trusted merely
// because it is exported, mutable, and in bounds: a range the tree does not
// establish for the node yields nothing, even when it is valid and denotes real
// source, because those bytes are another construct's.
func TestExcerptRefusesAForgedRange(t *testing.T) {
	file := discover(t, "/gobigo-fixture/demo.go", excerptFixture)

	var node *syntax.Node
	for _, candidate := range file.Nodes {
		if _, ok := candidate.Node.(*ast.BinaryExpr); ok {
			node = candidate
			break
		}
	}
	if node == nil {
		t.Fatal("the fixture holds no binary expression")
	}
	recorded, want := node.Range, excerpt(t, file, node)

	// The whole source of the package clause and the function prefix, starting at
	// offset 0 and ending where the operation really ends: valid, in bounds, and
	// completely unlike the operation.
	node.Range = syntax.Range{
		Start: syntax.Position{Offset: 0, Line: 1, Column: 1},
		End:   recorded.End,
	}
	if text, ok := file.Excerpt(node); ok {
		t.Errorf("a forged in-bounds range yielded %q, want nothing", text)
	}

	// The same operation shifted by one byte: still in bounds, still overlapping the
	// real source, and still not the operation's own bytes.
	node.Range = syntax.Range{
		Start: syntax.Position{Offset: recorded.Start.Offset + 1, Line: recorded.Start.Line,
			Column: recorded.Start.Column + 1},
		End: syntax.Position{Offset: recorded.End.Offset + 1, Line: recorded.End.Line,
			Column: recorded.End.Column},
	}
	if text, ok := file.Excerpt(node); ok {
		t.Errorf("a shifted in-bounds range yielded %q, want nothing", text)
	}

	// An invalid range is refused too, and the recorded range still yields the exact
	// bytes once it is put back.
	node.Range = syntax.Range{}
	if text, ok := file.Excerpt(node); ok {
		t.Errorf("an invalid range yielded %q, want nothing", text)
	}
	node.Range = recorded
	if got := excerpt(t, file, node); got != want {
		t.Errorf("the restored range yielded %q, want %q", got, want)
	}
}

// TestExcerptRefusesAReplacedSyntaxNode verifies the identity half of the check: a
// node this result holds but whose Node has been swapped for the equivalent node of
// another tree yields nothing, even when the replacement occupies the very same
// bytes and so passes the range check on its own.
func TestExcerptRefusesAReplacedSyntaxNode(t *testing.T) {
	file := discover(t, "/gobigo-fixture/demo.go", excerptFixture)
	other := discover(t, "/gobigo-fixture/elsewhere.go", excerptFixture)

	node, replacement := binaryOperation(t, file), binaryOperation(t, other)
	if node.Range != replacement.Range {
		t.Fatalf("the two results do not place the operation identically: %v vs %v",
			node.Range, replacement.Range)
	}
	if node.Node == replacement.Node {
		t.Fatal("the two results share one syntax node, so the test proves nothing")
	}
	want := excerpt(t, file, node)

	recorded := node.Node
	node.Node = replacement.Node
	if text, ok := file.Excerpt(node); ok {
		t.Errorf("a replaced syntax node yielded %q, want nothing", text)
	}
	if text, ok := file.Excerpt(&syntax.Node{Node: replacement.Node, Range: node.Range}); ok {
		t.Errorf("a copy of a held node with a replaced syntax node yielded %q, want nothing", text)
	}
	node.Node = recorded
	if got := excerpt(t, file, node); got != want {
		t.Errorf("the restored syntax node yielded %q, want %q", got, want)
	}
}

// binaryOperation returns the fixture's binary expression.
func binaryOperation(t *testing.T, file syntax.File) *syntax.Node {
	t.Helper()
	for _, node := range file.Nodes {
		if _, ok := node.Node.(*ast.BinaryExpr); ok {
			return node
		}
	}
	t.Fatal("the fixture holds no binary expression")
	return nil
}

// TestExcerptDoesNotAliasTheCallerBuffer verifies that the retained source is a
// copy: editing the snapshot bytes after discovery cannot change what an excerpt
// reports, so a result and the text it hands out stay bound to one another.
func TestExcerptDoesNotAliasTheCallerBuffer(t *testing.T) {
	data := []byte(excerptFixture)
	file := syntax.Discover([]source.Snapshot{{Path: "/gobigo-fixture/demo.go", Data: data}})[0]

	var node *syntax.Node
	for _, candidate := range file.Nodes {
		if _, ok := candidate.Node.(*ast.FuncDecl); ok {
			node = candidate
			break
		}
	}
	if node == nil {
		t.Fatal("the fixture holds no declaration")
	}
	before, ok := file.Excerpt(node)
	if !ok {
		t.Fatal("the declaration yielded no excerpt")
	}

	// Rewrite every byte the caller still holds. A result that aliased the buffer
	// would report the rewritten text here.
	for i := range data {
		data[i] = 'z'
	}
	after, ok := file.Excerpt(node)
	if !ok {
		t.Fatal("the declaration yielded no excerpt after the buffer was edited")
	}
	if after != before {
		t.Errorf("the excerpt changed with the caller's buffer:\n%q\n%q", after, before)
	}
	if !file.MatchesSnapshot(source.Snapshot{Path: file.Path, Data: []byte(excerptFixture)}) {
		t.Error("the result no longer matches the bytes it was discovered from")
	}
}

// excerpt returns a node's excerpt, failing the test when the result refuses it.
func excerpt(t *testing.T, file syntax.File, node *syntax.Node) string {
	t.Helper()
	text, ok := file.Excerpt(node)
	if !ok {
		t.Fatalf("the node at line %d yielded no excerpt", node.Range.Start.Line)
	}
	return text
}
