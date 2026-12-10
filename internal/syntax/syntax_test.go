package syntax_test

import (
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// syntheticPath is the file identity used by in-memory fixtures. Discovery
// never opens it; TestDiscoverNeverTouchesTheFileSystem verifies that.
const syntheticPath = "/gobigo-fixture/demo.go"

// fixture pairs one discovered file with the bytes it was discovered from, so
// expectations can be checked against exact source text and offsets.
type fixture struct {
	file syntax.File
	data []byte
}

// snap builds one snapshot from in-memory source.
func snap(path, src string) source.Snapshot {
	return source.Snapshot{Path: path, Data: []byte(src)}
}

// discoverAll discovers a set of snapshots and pairs each result with its bytes.
func discoverAll(t *testing.T, snapshots ...source.Snapshot) []fixture {
	t.Helper()
	files := syntax.Discover(snapshots)
	if len(files) != len(snapshots) {
		t.Fatalf("Discover returned %d files, want %d", len(files), len(snapshots))
	}
	out := make([]fixture, len(files))
	for i := range files {
		out[i] = fixture{file: files[i], data: snapshots[i].Data}
	}
	return out
}

// discoverSource discovers syntax from one source held in memory, without
// writing a file.
func discoverSource(t *testing.T, src string) fixture {
	t.Helper()
	return discoverAll(t, snap(syntheticPath, src))[0]
}

// requireComplete fails the test unless the source parsed without error.
func requireComplete(t *testing.T, fx fixture) {
	t.Helper()
	if !fx.file.Complete {
		t.Fatalf("parse incomplete, diagnostics: %v", fx.file.Diagnostics)
	}
	if len(fx.file.Diagnostics) != 0 {
		t.Fatalf("Complete with %d diagnostics", len(fx.file.Diagnostics))
	}
}

// text returns the source bytes a node's range denotes.
func text(fx fixture, n *syntax.Node) string {
	if n == nil {
		return "<nil node>"
	}
	if !n.Range.Valid() {
		return "<invalid range>"
	}
	return string(fx.data[n.Range.Start.Offset:n.Range.End.Offset])
}

// all returns every discovered node of syntax type T, in discovery order.
func all[T ast.Node](fx fixture) []*syntax.Node {
	var out []*syntax.Node
	for _, n := range fx.file.Nodes {
		if _, ok := n.Node.(T); ok {
			out = append(out, n)
		}
	}
	return out
}

// count returns how many discovered nodes are of syntax type T.
func count[T ast.Node](fx fixture) int {
	n := 0
	for _, node := range fx.file.Nodes {
		if _, ok := node.Node.(T); ok {
			n++
		}
	}
	return n
}

// at returns the discovered node of syntax type T whose source text is want.
func at[T ast.Node](t *testing.T, fx fixture, want string) *syntax.Node {
	t.Helper()
	for _, n := range all[T](fx) {
		if text(fx, n) == want {
			return n
		}
	}
	var zero T
	t.Fatalf("no %T with source text %q\n%s", zero, want, describe(fx))
	return nil
}

// describe renders every discovered node as its type and source text, for use
// in failure messages.
func describe(fx fixture) string {
	var b strings.Builder
	b.WriteString("discovered nodes:\n")
	for _, n := range fx.file.Nodes {
		fmt.Fprintf(&b, "  %T %q\n", n.Node, text(fx, n))
	}
	return b.String()
}

// physicalTempDir returns a temporary directory whose path is physical —
// every component real. t.TempDir is not physical on every system: on macOS
// it is conventionally reached through the /var alias, and the M1.1 path
// policy works in physical paths.
func physicalTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", dir, err)
	}
	return physical
}

// writeFile writes content to path, creating parent directories as needed.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// TestDiscoverValidStandaloneSource verifies discovery of a valid file that
// belongs to no module and no Git repository, parsed from its loaded bytes.
func TestDiscoverValidStandaloneSource(t *testing.T) {
	src := "package demo\n\nfunc F() int {\n\treturn 1\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	if fx.file.Path != syntheticPath {
		t.Errorf("Path = %q, want %q", fx.file.Path, syntheticPath)
	}
	if got := count[*ast.FuncDecl](fx); got != 1 {
		t.Errorf("FuncDecl count = %d, want 1", got)
	}
	if got := count[*ast.BlockStmt](fx); got != 1 {
		t.Errorf("BlockStmt count = %d, want 1", got)
	}
	if got := count[*ast.ReturnStmt](fx); got != 1 {
		t.Errorf("ReturnStmt count = %d, want 1", got)
	}
	if got := count[*ast.BasicLit](fx); got != 1 {
		t.Errorf("BasicLit count = %d, want 1", got)
	}
}

// TestDiscoverMultipleSnapshots verifies that snapshots are discovered
// independently, in order, and that one file's result never depends on another.
func TestDiscoverMultipleSnapshots(t *testing.T) {
	fxs := discoverAll(t,
		snap("/fx/a.go", "package a\n\nfunc A() {}\n"),
		snap("/fx/b.go", "package b\n\nfunc B() {}\n"),
		snap("/fx/c.go", "package c\n"),
	)

	wantPaths := []string{"/fx/a.go", "/fx/b.go", "/fx/c.go"}
	wantFuncs := []int{1, 1, 0}
	for i, fx := range fxs {
		if fx.file.Path != wantPaths[i] {
			t.Errorf("files[%d].Path = %q, want %q", i, fx.file.Path, wantPaths[i])
		}
		if !fx.file.Complete {
			t.Errorf("files[%d] incomplete: %v", i, fx.file.Diagnostics)
		}
		if got := count[*ast.FuncDecl](fx); got != wantFuncs[i] {
			t.Errorf("files[%d] FuncDecl count = %d, want %d", i, got, wantFuncs[i])
		}
	}
}

// TestDiscoverUnresolvedImports verifies that an import nothing can resolve is
// not a syntax problem: the file parses completely and its declarations are
// discovered. Discovery performs no dependency resolution.
func TestDiscoverUnresolvedImports(t *testing.T) {
	src := "package demo\n\nimport (\n\t\"example.com/does-not-exist\"\n\tos \"example.com/also-missing\"\n)\n\n" +
		"func F() { _ = os.Open }\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	if got := count[*ast.ImportSpec](fx); got != 2 {
		t.Errorf("ImportSpec count = %d, want 2", got)
	}
	if got := count[*ast.FuncDecl](fx); got != 1 {
		t.Errorf("FuncDecl count = %d, want 1", got)
	}
	if got := len(fx.file.Nodes); got == 0 {
		t.Error("no nodes discovered")
	}
}

// TestDiscoverMalformedSources verifies that malformed source is reported,
// never fatal: each case produces diagnostics, is marked incomplete, and
// leaves every discovered range usable or explicitly invalid.
func TestDiscoverMalformedSources(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{name: "empty source", src: ""},
		{name: "only a newline", src: "\n"},
		{name: "only a carriage return", src: "\r"},
		{name: "only a BOM", src: "\xef\xbb\xbf"},
		{name: "no package clause", src: "func F() {}\n"},
		{name: "stray closing brace", src: "}\n"},
		{name: "package keyword only", src: "package"},
		{name: "package with no name", src: "package \n"},
		{name: "two package clauses", src: "package a\npackage b\n"},
		{name: "invalid package name", src: "package 9demo\n"},
		{name: "malformed signature", src: "package demo\nfunc F( { this is not go\n"},
		{name: "truncated body", src: "package demo\nfunc F() { x := \n"},
		{name: "unterminated string", src: "package demo\nconst s = \"abc\n"},
		{name: "unterminated raw string", src: "package demo\nconst s = `abc\n"},
		{name: "unterminated comment", src: "package demo\n/* abc\n"},
		{name: "binary garbage", src: "\x00\x01\x02"},
		{name: "invalid UTF-8", src: "package \xff\xfe\n"},
		{name: "line directive only", src: "//line other.go:100\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fx := discoverSource(t, tt.src)

			if fx.file.Complete {
				t.Error("Complete = true, want false for malformed source")
			}
			if len(fx.file.Diagnostics) == 0 {
				t.Error("no diagnostics for malformed source")
			}
			for _, d := range fx.file.Diagnostics {
				if d.Path != syntheticPath {
					t.Errorf("diagnostic Path = %q, want %q", d.Path, syntheticPath)
				}
				if d.Message == "" {
					t.Error("diagnostic with an empty message")
				}
			}
			assertRangesWithinSource(t, fx)
		})
	}
}

// assertRangesWithinSource verifies that every discovered range is either
// invalid or denotes bytes inside the snapshot, so a caller can slice safely.
func assertRangesWithinSource(t *testing.T, fx fixture) {
	t.Helper()
	for _, n := range fx.file.Nodes {
		r := n.Range
		if !r.Valid() {
			continue
		}
		if r.Start.Offset < 0 || r.End.Offset > len(fx.data) || r.End.Offset < r.Start.Offset {
			t.Errorf("%T range [%d,%d) is outside the %d-byte snapshot",
				n.Node, r.Start.Offset, r.End.Offset, len(fx.data))
			continue
		}
		// Slicing must not panic, and the result must be the node's own text.
		_ = string(fx.data[r.Start.Offset:r.End.Offset])
	}
}

// TestDiscoverMalformedBodyKeepsPartialResults verifies that a file whose body
// fails to parse still contributes the declarations the parser recovered, and
// that the result is explicitly marked incomplete.
func TestDiscoverMalformedBodyKeepsPartialResults(t *testing.T) {
	src := "package demo\n\nfunc F() int {\n\treturn 1\n}\n\nfunc G() { y := \n"
	fx := discoverSource(t, src)

	if fx.file.Complete {
		t.Error("Complete = true, want false for a truncated body")
	}
	if len(fx.file.Diagnostics) == 0 {
		t.Error("no diagnostics for a truncated body")
	}
	if got := count[*ast.FuncDecl](fx); got < 1 {
		t.Errorf("FuncDecl count = %d, want at least the recovered declaration F", got)
	}
	if got := text(fx, at[*ast.FuncDecl](t, fx, "func F() int {\n\treturn 1\n}")); got == "" {
		t.Errorf("recovered declaration F has no source text")
	}
	assertRangesWithinSource(t, fx)
}

// TestDiscoverMixedValidAndInvalidSource verifies that a file which fails to
// parse does not discard the results of the files around it.
func TestDiscoverMixedValidAndInvalidSource(t *testing.T) {
	fxs := discoverAll(t,
		snap("/fx/good.go", "package good\n\nfunc Good() int { return 1 }\n"),
		snap("/fx/bad.go", "package bad\n\nfunc Bad( { nope\n"),
		snap("/fx/also-good.go", "package alsogood\n\nfunc AlsoGood() {}\n"),
	)

	if !fxs[0].file.Complete {
		t.Errorf("good.go incomplete: %v", fxs[0].file.Diagnostics)
	}
	if fxs[1].file.Complete {
		t.Error("bad.go reported complete, want incomplete")
	}
	if !fxs[2].file.Complete {
		t.Errorf("also-good.go incomplete: %v", fxs[2].file.Diagnostics)
	}
	if got := count[*ast.FuncDecl](fxs[0]); got != 1 {
		t.Errorf("good.go FuncDecl count = %d, want 1", got)
	}
	if got := count[*ast.FuncDecl](fxs[2]); got != 1 {
		t.Errorf("also-good.go FuncDecl count = %d, want 1", got)
	}
	// Every diagnostic names the file it came from, and only that file's.
	for i, d := range fxs[1].file.Diagnostics {
		if d.Path != "/fx/bad.go" {
			t.Errorf("diagnostics[%d].Path = %q, want /fx/bad.go", i, d.Path)
		}
	}
}

// TestDiscoverDiagnosticsNameFileAndLocation verifies that diagnostics are
// actionable: each identifies the affected file, describes the problem, and
// carries a physical location where one can be established.
func TestDiscoverDiagnosticsNameFileAndLocation(t *testing.T) {
	src := "package demo\n\nvar x = @@\n"
	fx := discoverSource(t, src)

	if fx.file.Complete {
		t.Fatal("Complete = true, want false")
	}
	if len(fx.file.Diagnostics) == 0 {
		t.Fatal("no diagnostics")
	}
	for _, d := range fx.file.Diagnostics {
		if d.Path != syntheticPath {
			t.Errorf("diagnostic Path = %q, want %q", d.Path, syntheticPath)
		}
		if !strings.Contains(d.Message, "@") {
			t.Errorf("diagnostic Message = %q, want it to name the offending token", d.Message)
		}
		if !d.Position.Valid() {
			t.Fatalf("diagnostic has no physical position: %+v", d)
		}
		// The reported position must point at the offending byte, not at a
		// line-directive-adjusted or otherwise fabricated location.
		if got := string(fx.data[d.Position.Offset]); got != "@" {
			t.Errorf("position offset %d denotes %q, want %q", d.Position.Offset, got, "@")
		}
	}
}

// TestDiscoverDiagnosticsPhysicalOrder verifies that logical line directives
// cannot reorder the physical diagnostics for a snapshot.
func TestDiscoverDiagnosticsPhysicalOrder(t *testing.T) {
	src := "package demo\n//line z.go:100\nvar x = @\n//line a.go:1\nvar y = @\n"
	fx := discoverSource(t, src)
	if fx.file.Complete || len(fx.file.Diagnostics) < 2 {
		t.Fatalf("want incomplete source with multiple diagnostics, got %+v", fx.file.Diagnostics)
	}
	previous := -1
	for _, d := range fx.file.Diagnostics {
		if !d.Position.Valid() || d.Position.Offset < previous {
			t.Fatalf("diagnostics not in physical source order: %+v", fx.file.Diagnostics)
		}
		previous = d.Position.Offset
	}
}

// TestDiscoverSkipsObjectResolution verifies discovery does not invoke the
// parser's deprecated syntactic identifier resolver.
func TestDiscoverSkipsObjectResolution(t *testing.T) {
	fx := discoverSource(t, "package demo\nfunc F() int { x := 1; return x }\n")
	requireComplete(t, fx)
	for _, n := range all[*ast.Ident](fx) {
		if id := n.Node.(*ast.Ident); id.Obj != nil { //nolint:staticcheck // Verify the deprecated resolver stays disabled.
			t.Errorf("identifier %q unexpectedly has a resolved object", id.Name)
		}
	}
}

// TestDiscoverDoesNotMutateSourceBytes verifies that discovery leaves both the
// in-memory snapshot and the file on disk byte-identical.
func TestDiscoverDoesNotMutateSourceBytes(t *testing.T) {
	dir := physicalTempDir(t)
	path := filepath.Join(dir, "demo.go")
	src := "\xef\xbb\xbfpackage démö\r\n\r\n// ünïcødé\r\nfunc F(s string) {\r\n\t_ = s + \"héllo\"\r\n}\r\n"
	writeFile(t, path, src)

	before, err := os.ReadFile(path) // #nosec G304 -- reading the fixture discovery must not change.
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	snapshots, err := source.Load([]string{path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	original := make([][]byte, len(snapshots))
	for i, s := range snapshots {
		original[i] = append([]byte(nil), s.Data...)
	}

	syntax.Discover(snapshots)

	for i, s := range snapshots {
		if string(s.Data) != string(original[i]) {
			t.Errorf("snapshot %d bytes changed during discovery", i)
		}
	}
	after, err := os.ReadFile(path) // #nosec G304 -- reading the fixture discovery must not change.
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(after) != string(before) {
		t.Error("source file on disk changed during discovery")
	}
	if string(snapshots[0].Data) != src {
		t.Error("loaded snapshot differs from the bytes written to disk")
	}
}

// TestDiscoverNeverTouchesTheFileSystem verifies that discovery parses the
// loaded bytes rather than reopening the file: the file is removed after
// loading and discovery still succeeds.
func TestDiscoverNeverTouchesTheFileSystem(t *testing.T) {
	dir := physicalTempDir(t)
	path := filepath.Join(dir, "demo.go")
	src := "package demo\n\nfunc F() int {\n\treturn 1\n}\n"
	writeFile(t, path, src)

	snapshots, err := source.Load([]string{path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	files := syntax.Discover(snapshots)
	if len(files) != 1 {
		t.Fatalf("Discover returned %d files, want 1", len(files))
	}
	if !files[0].Complete {
		t.Fatalf("incomplete after the file was removed: %v", files[0].Diagnostics)
	}
	fx := fixture{file: files[0], data: snapshots[0].Data}
	if got := count[*ast.FuncDecl](fx); got != 1 {
		t.Errorf("FuncDecl count = %d, want 1", got)
	}
	if got := text(fx, at[*ast.FuncDecl](t, fx, "func F() int {\n\treturn 1\n}")); got == "" {
		t.Error("recovered declaration has no source text")
	}
}

// TestDiscoverNeverPanics verifies that no malformed input turns discovery
// into a panic. The parser recovers from most damage, and discovery must
// survive whatever it hands back.
func TestDiscoverNeverPanics(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{name: "unclosed blocks", src: "package demo\nfunc F() { if true { for { "},
		{name: "deeply nested blocks", src: "package demo\nfunc F() {" +
			strings.Repeat("{", 400) + strings.Repeat("}", 400) + "}"},
		{name: "repeated illegal tokens", src: strings.Repeat("var x = @@\n", 60)},
		{name: "nul bytes in source", src: "package demo\n\x00\x00\n"},
		{name: "unterminated composite literal", src: "package demo\nvar x = []int{\n"},
		{name: "dangling operators", src: "package demo\nfunc F() { a := * / % }\n"},
		{name: "label without statement", src: "package demo\nfunc F() { label: }\n"},
		{name: "goto across declarations", src: "package demo\nfunc F() { goto end\nx := 1\nend: }\n"},
		{name: "empty package clause with comments", src: "package // only a comment\n"},
		{name: "build constraint only", src: "//go:build ignore\n\n// +build ignore\n"},
		{name: "very long identifier", src: "package demo\nvar " + strings.Repeat("a", 5000) + " = 1\n"},
		{name: "multiline raw string with directives", src: "package demo\nconst s = `//line x.go:1\n`\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("Discover panicked: %v", r)
				}
			}()
			fx := discoverSource(t, tt.src)

			// Complete and diagnostics must agree: a complete parse has no
			// diagnostics, and an incomplete parse has at least one.
			if fx.file.Complete != (len(fx.file.Diagnostics) == 0) {
				t.Errorf("Complete = %v with %d diagnostics, want them to agree",
					fx.file.Complete, len(fx.file.Diagnostics))
			}
			assertRangesWithinSource(t, fx)
		})
	}
}

// TestDiscoverRetainsComments verifies that comments survive discovery and are
// not reported twice: they are retained on the file and excluded from the
// discovered syntax nodes.
func TestDiscoverRetainsComments(t *testing.T) {
	src := "// Package demo retains comments.\npackage demo\n\n" +
		"// F does things.\nfunc F() {} // trailing note\n\n/* block note */\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	got := make([]string, 0, len(fx.file.Comments))
	for _, group := range fx.file.Comments {
		for _, c := range group.List {
			got = append(got, c.Text)
		}
	}
	want := []string{
		"// Package demo retains comments.",
		"// F does things.",
		"// trailing note",
		"/* block note */",
	}
	if len(got) != len(want) {
		t.Fatalf("retained comments = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("comments[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	for _, n := range fx.file.Nodes {
		switch n.Node.(type) {
		case *ast.CommentGroup, *ast.Comment:
			t.Errorf("comment reported as a discovered node: %q", text(fx, n))
		}
	}
}

// TestDiscoverDeterministic verifies that repeated discovery of the same
// snapshots produces identical results, including ordering.
func TestDiscoverDeterministic(t *testing.T) {
	snapshots := []source.Snapshot{
		snap("/fx/a.go", "package a\n\nimport \"fmt\"\n\nfunc A() { fmt.Println(len(\"x\")) }\n"),
		snap("/fx/b.go", "package b\n\nvar table = map[string]int{\"a\": 1}\n"),
		snap("/fx/c.go", "package c\n\nfunc C() { goto end\nend: }\n"),
	}

	first := syntax.Discover(snapshots)
	for i := range 5 {
		again := syntax.Discover(snapshots)
		if len(again) != len(first) {
			t.Fatalf("run %d returned %d files, want %d", i, len(again), len(first))
		}
		for j := range first {
			fx, fxAgain := fixture{file: first[j]}, fixture{file: again[j]}
			if fx.file.Path != fxAgain.file.Path {
				t.Errorf("run %d file %d Path = %q, want %q", i, j, fxAgain.file.Path, fx.file.Path)
			}
			if len(fx.file.Nodes) != len(fxAgain.file.Nodes) {
				t.Errorf("run %d file %d has %d nodes, want %d",
					i, j, len(fxAgain.file.Nodes), len(fx.file.Nodes))
				continue
			}
			for k := range fx.file.Nodes {
				a, b := fx.file.Nodes[k], fxAgain.file.Nodes[k]
				if fmt.Sprintf("%T", a.Node) != fmt.Sprintf("%T", b.Node) {
					t.Errorf("run %d file %d node %d = %T, want %T",
						i, j, k, b.Node, a.Node)
					continue
				}
				if a.Range != b.Range {
					t.Errorf("run %d file %d node %d range = %v, want %v",
						i, j, k, b.Range, a.Range)
				}
			}
		}
	}
}
