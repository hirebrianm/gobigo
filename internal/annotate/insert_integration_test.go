package annotate_test

import (
	"bytes"
	"go/ast"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/targets"
)

// These tests exercise the complete in-memory pipeline of specification section 7:
// target selection, source loading, syntax discovery, fixture annotation
// information, serialization and planning, in-memory insertion, ownership
// discovery, stripping, and comparison with the original source. They run over a
// directory tree on disk and verify that every file — selected sources, unselected
// sources, module files, and Git metadata alike — is left exactly as it was,
// because insertion never writes.

// The insertion fixture tree. The Go sources are annotation-free, so insertion is
// eligible; broken.go is the invalid file whose parse does not complete, so
// insertion refuses it whole. The module, metadata, and non-source files are never
// selected and must never be touched.
const (
	insertFixtureModule = "module example.com/insertion\n\ngo 1.27\n"
	insertFixtureReadme = "# Insertion fixture\n"
	insertFixtureGitRef = "ref: refs/heads/main\n"
	insertFixtureNotes  = "not Go source\n"

	insertAlpha = "package demo\n" +
		"\n" +
		"// Alpha sums a range.\n" +
		"func Alpha(n int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor i := 0; i < n; i++ {\n" +
		"\t\ttotal += i\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	insertBeta = "package demo\n" +
		"\n" +
		"func Beta() int {\n" +
		"\tvalue := 1\n" +
		"\treturn value\n" +
		"}\n"

	insertGamma = "package sub\n" +
		"\n" +
		"func Gamma() {}\n"

	// insertBroken has no closing brace: its parse does not complete.
	insertBroken = "package demo\n" +
		"\n" +
		"func Broken() int {\n" +
		"\treturn 1\n"
)

var insertFixtureTree = []struct {
	name    string
	content string
}{
	{"go.mod", insertFixtureModule},
	{"README.md", insertFixtureReadme},
	{".git/HEAD", insertFixtureGitRef},
	{"notes.txt", insertFixtureNotes},
	{"alpha.go", insertAlpha},
	{"beta.go", insertBeta},
	{"sub/gamma.go", insertGamma},
	{"broken.go", insertBroken},
}

// writeInsertFixture writes the insertion fixture tree under root.
func writeInsertFixture(t *testing.T, root string) {
	t.Helper()
	for _, f := range insertFixtureTree {
		writeFile(t, filepath.Join(root, f.name), f.content)
	}
}

// insertRequest supplies fixture annotation information for one file's first
// function declaration. The complexity value is supplied by the fixture, never
// calculated by the tool (section 9).
func insertRequest(t *testing.T, file syntax.File) []annotate.Request {
	t.Helper()
	fn := findNode(t, file, isKind[*ast.FuncDecl])
	name := fn.Node.(*ast.FuncDecl).Name.Name
	return []annotate.Request{{
		Target:     fn,
		Annotation: summary(field("Function", name), field("Time", "Θ(n)")),
	}}
}

// selectedGoFiles is the set of Go sources the recursive selection reaches.
var selectedGoFiles = []string{"alpha.go", "beta.go", "broken.go", "sub/gamma.go"}

// TestInsertionPipelineAnnotatesAndRestores runs the whole pipeline over a
// recursive selection: each valid source is annotated in memory, its annotated
// bytes are recognized by ownership discovery, they strip back to the original
// bytes exactly, and every file on disk — selected, unselected, module, and Git
// metadata alike — is unchanged.
func TestInsertionPipelineAnnotatesAndRestores(t *testing.T) {
	root := physicalTempDir(t)
	writeInsertFixture(t, root)
	before := recordTree(t, root)

	// 1. Recursive target selection.
	selection, err := targets.Select(root, []string{"./..."})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if got := relativeNames(t, root, selection.Files); !slices.Equal(got, selectedGoFiles) {
		t.Fatalf("selected = %q, want %q", got, selectedGoFiles)
	}

	// 2. Source loading.
	snapshots, err := source.Load(selection.Files)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(snapshots) != len(selectedGoFiles) {
		t.Fatalf("loaded %d snapshots, want %d", len(snapshots), len(selectedGoFiles))
	}

	// 3. Syntax discovery.
	files := syntax.Discover(snapshots)

	// 4 through 9, per snapshot.
	for i, snap := range snapshots {
		file := files[i]
		name := filepath.Base(snap.Path)

		var reqs []annotate.Request
		if file.Complete {
			reqs = insertRequest(t, file)
		}

		// 5 and 6. Serialize, plan, and insert in memory.
		res := annotate.Insert(snap, file, reqs)

		if name == "broken.go" {
			// The invalid file is refused whole and its bytes are preserved.
			if res.Outcome != annotate.OutcomeRefused {
				t.Errorf("%s outcome = %v, want OutcomeRefused", name, res.Outcome)
			}
			if !bytes.Equal(res.Data, snap.Data) {
				t.Errorf("%s bytes changed on refusal", name)
			}
			continue
		}

		requireInserted(t, res)

		// 7. Discover ownership on the annotated bytes.
		annotatedSnap := source.Snapshot{Path: snap.Path, Data: res.Data}
		annotatedFiles := syntax.Discover([]source.Snapshot{annotatedSnap})
		ownerships := annotate.Discover([]source.Snapshot{annotatedSnap}, annotatedFiles)
		if !ownerships[0].Eligible {
			t.Errorf("%s annotated result is ineligible: %s", name, ownerships[0].Reason)
		}
		if countClass(ownerships[0].Findings, annotate.ClassOwned) == 0 {
			t.Errorf("%s annotated result holds no owned annotation", name)
		}

		// 8. Strip the annotated bytes.
		stripped := annotate.Strip([]source.Snapshot{annotatedSnap}, annotatedFiles)
		if stripped[0].Outcome != annotate.OutcomeStripped {
			t.Errorf("%s strip outcome = %v, want OutcomeStripped", name, stripped[0].Outcome)
		}

		// 9. Compare with the original source.
		if !bytes.Equal(stripped[0].Data, snap.Data) {
			t.Errorf("%s stripped bytes differ from the original:\n got %q\nwant %q",
				name, stripped[0].Data, snap.Data)
		}
	}

	// Nothing was written: the tree is exactly as it was, entry for entry.
	requireTreeUnchanged(t, before, recordTree(t, root))
}

// TestInsertionSingleFileTargeting verifies that selecting one file annotates only
// that file in memory and leaves every neighbour — and the whole tree on disk —
// untouched.
func TestInsertionSingleFileTargeting(t *testing.T) {
	root := physicalTempDir(t)
	writeInsertFixture(t, root)
	before := recordTree(t, root)

	selection, err := targets.Select(root, []string{"alpha.go"})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if got := relativeNames(t, root, selection.Files); !slices.Equal(got, []string{"alpha.go"}) {
		t.Fatalf("selected = %q, want only alpha.go", got)
	}

	snapshots, err := source.Load(selection.Files)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	files := syntax.Discover(snapshots)
	res := annotate.Insert(snapshots[0], files[0], insertRequest(t, files[0]))
	requireInserted(t, res)

	// The whole tree on disk is unchanged: insertion never writes.
	requireTreeUnchanged(t, before, recordTree(t, root))
}

// TestInsertionOverlappingTargetsSelectedOnce verifies that naming the same file
// in several ways still yields one snapshot per file, so insertion runs once per
// file and no file is annotated twice.
func TestInsertionOverlappingTargetsSelectedOnce(t *testing.T) {
	root := physicalTempDir(t)
	writeInsertFixture(t, root)
	before := recordTree(t, root)

	selection, err := targets.Select(root, []string{"alpha.go", "./...", "sub", "./alpha.go"})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if got := relativeNames(t, root, selection.Files); !slices.Equal(got, selectedGoFiles) {
		t.Fatalf("selected = %q, want %q", got, selectedGoFiles)
	}

	snapshots, err := source.Load(selection.Files)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(snapshots) != len(selectedGoFiles) {
		t.Fatalf("loaded %d snapshots, want %d", len(snapshots), len(selectedGoFiles))
	}

	// Each file is inserted exactly once; no file appears twice.
	files := syntax.Discover(snapshots)
	seen := make(map[string]bool, len(snapshots))
	for i, snap := range snapshots {
		if seen[snap.Path] {
			t.Errorf("%s was loaded and would be inserted twice", snap.Path)
		}
		seen[snap.Path] = true
		var reqs []annotate.Request
		if files[i].Complete {
			reqs = insertRequest(t, files[i])
		}
		annotate.Insert(snap, files[i], reqs)
	}

	requireTreeUnchanged(t, before, recordTree(t, root))
}
