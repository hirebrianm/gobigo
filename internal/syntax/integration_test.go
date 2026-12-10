package syntax_test

import (
	"fmt"
	"go/ast"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/targets"
)

// project is the fixture tree the integration tests select from. It mixes
// valid and malformed source, a nested directory, and a module file that is
// not Go source.
var project = []struct{ name, content string }{
	{"go.mod", "module example.com/demo\n\ngo 1.27\n"},
	{"a.go", "package demo\n\nfunc A() int { return 1 }\n"},
	{"b.go", "package demo\n\nimport \"fmt\"\n\nfunc B() { fmt.Println(len(\"x\")) }\n"},
	{"sub/c.go", "package demo\n\nfunc C( { not go\n"},
	{"sub/d.go", "package demo\n\nfunc D() { for i := 0; i < 10; i++ { _ = i } }\n"},
}

// projectRoot builds the fixture tree under a physical temporary directory and
// returns its absolute physical path.
func projectRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(physicalTempDir(t), "proj")
	for _, f := range project {
		writeFile(t, filepath.Join(root, f.name), f.content)
	}
	return root
}

// relativeNames returns the slash-separated names of paths under root, sorted,
// so expectations can be written in terms of the fixture rather than of where
// the temporary directory happened to be.
func relativeNames(t *testing.T, root string, paths []string) []string {
	t.Helper()
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatalf("Rel(%s, %s): %v", root, p, err)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	sort.Strings(out)
	return out
}

// runPipeline exercises the whole read-only path: select targets, load the
// selected source, and discover its syntax. It returns the discovery results
// paired with the snapshots they were discovered from.
func runPipeline(t *testing.T, base string, args ...string) ([]fixture, targets.Result) {
	t.Helper()

	result, err := targets.Select(base, args)
	if err != nil {
		t.Fatalf("Select(%s, %q): %v", base, args, err)
	}
	snapshots, err := source.Load(result.Files)
	if err != nil {
		t.Fatalf("Load(%v): %v", result.Files, err)
	}
	if len(snapshots) != len(result.Files) {
		t.Fatalf("Load returned %d snapshots for %d selected files", len(snapshots), len(result.Files))
	}

	files := syntax.Discover(snapshots)
	if len(files) != len(snapshots) {
		t.Fatalf("Discover returned %d files for %d snapshots", len(files), len(snapshots))
	}

	out := make([]fixture, len(files))
	for i := range files {
		if files[i].Path != snapshots[i].Path {
			t.Fatalf("files[%d].Path = %q, want the snapshot path %q",
				i, files[i].Path, snapshots[i].Path)
		}
		out[i] = fixture{file: files[i], data: snapshots[i].Data}
	}
	return out, result
}

// assertPhysicalPathContract verifies the M1.1 physical-path contract on every
// path the pipeline produces: absolute, clean, and reached without traversing
// a symbolic link.
func assertPhysicalPathContract(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			t.Errorf("%q is not absolute", p)
		}
		if filepath.Clean(p) != p {
			t.Errorf("%q is not clean", p)
		}
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Errorf("EvalSymlinks(%q): %v", p, err)
			continue
		}
		if resolved != p {
			t.Errorf("%q reaches its file through a symbolic link, which resolves to %q", p, resolved)
		}
	}
}

// treeContents records every regular file under root, keyed by
// slash-separated path relative to root, so a test can prove nothing on disk
// changed. Directory structure is covered too: a directory that appears or
// disappears changes the key set.
func treeContents(t *testing.T, root string) map[string]string {
	t.Helper()
	out := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, readErr := os.ReadFile(path) // #nosec G304 -- test helper reading fixture files.
		if readErr != nil {
			return readErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		out[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir(%s): %v", root, err)
	}
	return out
}

// render describes a discovery result so two runs can be compared.
func render(files []fixture) string {
	var b strings.Builder
	for _, fx := range files {
		fmt.Fprintf(&b, "%s complete=%v diagnostics=%d nodes=%d comments=%d\n",
			fx.file.Path, fx.file.Complete, len(fx.file.Diagnostics),
			len(fx.file.Nodes), len(fx.file.Comments))
		for _, n := range fx.file.Nodes {
			fmt.Fprintf(&b, "  %T %v parent=%v func=%v %q\n",
				n.Node, n.Range, describeParent(n), describeFunc(n), text(fx, n))
		}
	}
	return b.String()
}

// describeParent names a node's parent by type and text, for comparison only.
func describeParent(n *syntax.Node) string {
	if n.Parent == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%T", n.Parent.Node)
}

// describeFunc names a node's enclosing function by type, for comparison only.
func describeFunc(n *syntax.Node) string {
	if n.Func == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%T", n.Func.Node)
}

// TestIntegrationSelectLoadDiscover runs the whole read-only path over a
// project and verifies that target selection, source loading, and syntax
// discovery compose without any of them interfering with the others.
func TestIntegrationSelectLoadDiscover(t *testing.T) {
	root := projectRoot(t)

	fxs, result := runPipeline(t, root, "./...")

	want := []string{"a.go", "b.go", "sub/c.go", "sub/d.go"}
	if got := relativeNames(t, root, result.Files); !equalStrings(got, want) {
		t.Errorf("selected files = %v, want %v", got, want)
	}
	if len(result.Diagnostics) != 0 {
		t.Errorf("selection diagnostics = %v, want none", result.Diagnostics)
	}
	assertPhysicalPathContract(t, result.Files...)

	for _, fx := range fxs {
		name := filepath.Base(fx.file.Path)
		switch name {
		case "c.go":
			if fx.file.Complete {
				t.Errorf("%s reported complete, want incomplete", name)
			}
			if len(fx.file.Diagnostics) == 0 {
				t.Errorf("%s has no diagnostics", name)
			}
		default:
			if !fx.file.Complete {
				t.Errorf("%s incomplete: %v", name, fx.file.Diagnostics)
			}
		}
		// The physical identity is the selected path, unchanged by loading.
		assertPhysicalPathContract(t, fx.file.Path)
	}

	// Discovery found real syntax in the files that parsed.
	byName := make(map[string]fixture, len(fxs))
	for _, fx := range fxs {
		byName[filepath.Base(fx.file.Path)] = fx
	}
	if got := count[*ast.FuncDecl](byName["a.go"]); got != 1 {
		t.Errorf("a.go FuncDecl count = %d, want 1", got)
	}
	if got := count[*ast.CallExpr](byName["b.go"]); got == 0 {
		t.Error("b.go has no discovered call expressions")
	}
	if got := count[*ast.ForStmt](byName["d.go"]); got != 1 {
		t.Errorf("sub/d.go ForStmt count = %d, want 1", got)
	}
}

// TestIntegrationSingleFileTargeting verifies that a single named file is
// selected, loaded, and discovered on its own.
func TestIntegrationSingleFileTargeting(t *testing.T) {
	root := projectRoot(t)

	fxs, result := runPipeline(t, root, "a.go")

	if len(result.Files) != 1 {
		t.Fatalf("selected %d files, want 1: %v", len(result.Files), result.Files)
	}
	if got := result.Files[0]; got != filepath.Join(root, "a.go") {
		t.Errorf("selected file = %q, want %q", got, filepath.Join(root, "a.go"))
	}
	assertPhysicalPathContract(t, result.Files...)

	if len(fxs) != 1 {
		t.Fatalf("discovered %d files, want 1", len(fxs))
	}
	if !fxs[0].file.Complete {
		t.Errorf("incomplete: %v", fxs[0].file.Diagnostics)
	}
	if got := count[*ast.FuncDecl](fxs[0]); got != 1 {
		t.Errorf("FuncDecl count = %d, want 1", got)
	}
	if got := text(fxs[0], at[*ast.FuncDecl](t, fxs[0], "func A() int { return 1 }")); got == "" {
		t.Error("the declaration has no source range")
	}
}

// TestIntegrationMultipleSelectedFiles verifies that overlapping targets are
// deduplicated, sorted, and discovered independently.
func TestIntegrationMultipleSelectedFiles(t *testing.T) {
	root := projectRoot(t)

	// The same files named explicitly and again through the recursive pattern.
	fxs, result := runPipeline(t, root, "a.go", "sub/d.go", "./...")

	want := []string{"a.go", "b.go", "sub/c.go", "sub/d.go"}
	if got := relativeNames(t, root, result.Files); !equalStrings(got, want) {
		t.Errorf("selected files = %v, want %v (deduplicated and sorted)", got, want)
	}
	if len(fxs) != len(want) {
		t.Fatalf("discovered %d files, want %d", len(fxs), len(want))
	}
	assertPhysicalPathContract(t, result.Files...)

	// Each file is discovered on its own, in selection order.
	for i, fx := range fxs {
		if fx.file.Path != result.Files[i] {
			t.Errorf("files[%d].Path = %q, want the selected path %q", i, fx.file.Path, result.Files[i])
		}
		if !fx.file.Complete && filepath.Base(fx.file.Path) != "c.go" {
			t.Errorf("%s is unexpectedly incomplete: %v", fx.file.Path, fx.file.Diagnostics)
		}
	}
}

// TestIntegrationMalformedSourceAlongsideValidSource verifies that a file the
// parser cannot recover is reported without disturbing the files around it.
func TestIntegrationMalformedSourceAlongsideValidSource(t *testing.T) {
	root := projectRoot(t)

	fxs, _ := runPipeline(t, root, "./...")

	var good, bad []fixture
	for _, fx := range fxs {
		if fx.file.Complete {
			good = append(good, fx)
		} else {
			bad = append(bad, fx)
		}
	}
	if len(bad) != 1 || filepath.Base(bad[0].file.Path) != "c.go" {
		t.Fatalf("incomplete files = %v, want only sub/c.go", bad)
	}
	if len(good) != 3 {
		t.Fatalf("complete files = %d, want 3", len(good))
	}

	for _, fx := range bad {
		for _, d := range fx.file.Diagnostics {
			if d.Path != fx.file.Path {
				t.Errorf("diagnostic names %q, want the affected file %q", d.Path, fx.file.Path)
			}
			if d.Message == "" {
				t.Error("a diagnostic has an empty message")
			}
		}
		assertRangesWithinSource(t, fx)
	}

	// The valid files keep full results, including enclosing-function
	// relationships that later milestones depend on. The file node is the one
	// construct that legitimately has no parent.
	for _, fx := range good {
		for _, n := range fx.file.Nodes {
			if _, isFile := n.Node.(*ast.File); !isFile && n.Parent == nil {
				t.Errorf("%s: node %T has no parent", fx.file.Path, n.Node)
			}
		}
		decl := at[*ast.FuncDecl](t, fx, funcDeclText(t, fx))
		for _, n := range all[*ast.AssignStmt](fx) {
			if n.Func != decl {
				t.Errorf("%s: statement %q is not attributed to the enclosing function",
					fx.file.Path, text(fx, n))
			}
		}
	}
}

// funcDeclText returns the source text of the single function declaration in a
// file, so a test can locate it without repeating the literal.
func funcDeclText(t *testing.T, fx fixture) string {
	t.Helper()
	decls := all[*ast.FuncDecl](fx)
	if len(decls) != 1 {
		t.Fatalf("file has %d function declarations, want 1", len(decls))
	}
	return text(fx, decls[0])
}

// TestIntegrationDeterministic verifies that repeated runs of the whole
// pipeline produce identical results, including ordering and ranges.
func TestIntegrationDeterministic(t *testing.T) {
	root := projectRoot(t)

	first, _ := runPipeline(t, root, "./...")
	want := render(first)

	for i := range 5 {
		again, _ := runPipeline(t, root, "./...")
		if got := render(again); got != want {
			t.Errorf("run %d differs:\n%s\nwant:\n%s", i, got, want)
		}
	}
}

// TestIntegrationLeavesSourceUnchanged verifies that the whole pipeline is
// read-only: neither the source files, the directory structure, nor the
// process working directory is touched.
func TestIntegrationLeavesSourceUnchanged(t *testing.T) {
	root := projectRoot(t)
	// Metadata fixtures match the M1.1 read-only tests. The pipeline must
	// leave these bytes alone without needing a working Git repository.
	writeFile(t, filepath.Join(root, "go.sum"), "")
	writeFile(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(root, ".git", "index"), "DIRC\x00\x00\x00\x02fixture index bytes")
	writeFile(t, filepath.Join(root, ".git", "objects", "aa", "bbcc"), "fake object\n")

	before := treeContents(t, root)
	cwdBefore, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}

	runPipeline(t, root, "./...")
	runPipeline(t, root, "a.go")

	after := treeContents(t, root)
	if len(after) != len(before) {
		t.Errorf("the tree holds %d files, want %d", len(after), len(before))
	}
	for name, want := range before {
		got, ok := after[name]
		if !ok {
			t.Errorf("%s disappeared", name)
			continue
		}
		if got != want {
			t.Errorf("%s changed:\n got %q\nwant %q", name, got, want)
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			t.Errorf("%s appeared", name)
		}
	}

	cwdAfter, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if cwdBefore != cwdAfter {
		t.Errorf("the working directory changed: %q -> %q", cwdBefore, cwdAfter)
	}
}

// aliasedBase spells a physical directory through a symbolic link that sits
// above it, the shape a macOS temporary path has with its /var alias. The base
// itself is real, which the M1.1 policy requires; the link above it is absorbed.
func aliasedBase(t *testing.T, root string) string {
	t.Helper()
	parent := filepath.Dir(root)
	alias := filepath.Join(parent, "alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Fatalf("symlink %s: %v", alias, err)
	}
	spelled := filepath.Join(alias, filepath.Base(root))

	resolved, err := filepath.EvalSymlinks(spelled)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", spelled, err)
	}
	if resolved != root {
		t.Fatalf("the alias resolves to %s, want %s", resolved, root)
	}
	return spelled
}

// TestIntegrationAliasedTemporaryDirectory exercises the same pipeline through
// a temporary directory reached by a symbolic-link alias, and verifies that
// every path that comes back is physical rather than the spelling used. This
// is the mistake the M1.1 tests already guard against: comparing a logical
// path against a physical one.
func TestIntegrationAliasedTemporaryDirectory(t *testing.T) {
	root := projectRoot(t)
	spelled := aliasedBase(t, root)

	plain, plainResult := runPipeline(t, root, "./...")
	aliased, aliasedResult := runPipeline(t, spelled, "./...")

	if len(aliasedResult.Files) != len(plainResult.Files) {
		t.Fatalf("the aliased run selected %d files, want %d",
			len(aliasedResult.Files), len(plainResult.Files))
	}
	// The aliased base resolves to the same physical files; the logical
	// spelling never reaches a result.
	for i, p := range aliasedResult.Files {
		if p != plainResult.Files[i] {
			t.Errorf("files[%d] = %q, want the physical path %q", i, p, plainResult.Files[i])
		}
		if strings.HasPrefix(p, spelled) {
			t.Errorf("files[%d] keeps the alias spelling %q", i, p)
		}
	}
	assertPhysicalPathContract(t, aliasedResult.Files...)

	for i, fx := range aliased {
		if fx.file.Path != plain[i].file.Path {
			t.Errorf("files[%d].Path = %q, want the physical path %q",
				i, fx.file.Path, plain[i].file.Path)
		}
		if fx.file.Complete != plain[i].file.Complete {
			t.Errorf("files[%d] complete = %v, want %v",
				i, fx.file.Complete, plain[i].file.Complete)
		}
		if len(fx.file.Nodes) != len(plain[i].file.Nodes) {
			t.Errorf("files[%d] has %d nodes, want %d",
				i, len(fx.file.Nodes), len(plain[i].file.Nodes))
		}
	}

	// An explicit target spelled through the alias resolves physically too.
	single, singleResult := runPipeline(t, spelled, "a.go")
	if len(singleResult.Files) != 1 || singleResult.Files[0] != filepath.Join(root, "a.go") {
		t.Errorf("aliased single target selected %v, want [%s]",
			singleResult.Files, filepath.Join(root, "a.go"))
	}
	if len(single) != 1 || !single[0].file.Complete {
		t.Errorf("the aliased single file did not discover completely: %v", single)
	}
}

// equalStrings reports whether two sorted string slices hold the same values.
func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
