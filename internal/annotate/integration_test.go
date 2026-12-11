package annotate_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/targets"
)

// The fixture sources. Each holds one condition the chain has to tell apart.
const (
	fixtureModule = "module example.com/integration\n\ngo 1.27\n"
	fixtureReadme = "# Integration fixture\n"
	fixtureGitRef = "ref: refs/heads/main\n"
	fixtureNotes  = "not Go source\n"

	fixtureClean = "package demo\n" +
		"\n" +
		"// A developer note that is never owned.\n" +
		"func F() int { return 0 }\n"

	fixtureAnnotated = "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: Sum\n" +
		"// gobigo| Time: Θ(n)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"// Sum adds every element of values.\n" +
		"func Sum(values []int) int {\n" +
		"\t// gobigo Time: Θ(1)\n" +
		"\ttotal := 0\n" +
		"\tfor _, v := range values {\n" +
		"\t\ttotal += v\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	fixtureAnnotatedStripped = "package demo\n" +
		"\n" +
		"// Sum adds every element of values.\n" +
		"func Sum(values []int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor _, v := range values {\n" +
		"\t\ttotal += v\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	fixtureMalformed = "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: G\n" +
		"// gobigo| Time: Θ(1)\n" +
		"\n" +
		"func G() {}\n"

	fixtureInvalid = "package demo\n" +
		"\n" +
		"// gobigo Time: Θ(1)\n" +
		"func F( {\n" +
		"}\n"

	fixtureInner = "package sub\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: H\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo:end\n" +
		"\n" +
		"func H() {}\n"
)

// fixtureTree is the directory the integration tests select from. It holds one
// file of every condition, plus the non-source and metadata files that must never
// be selected or touched.
var fixtureTree = []struct {
	name    string
	content string
}{
	{"go.mod", fixtureModule},
	{"README.md", fixtureReadme},
	{".git/HEAD", fixtureGitRef},
	{"notes.txt", fixtureNotes},
	{"annotated.go", fixtureAnnotated},
	{"clean.go", fixtureClean},
	{"invalid.go", fixtureInvalid},
	{"malformed.go", fixtureMalformed},
	{"sub/inner.go", fixtureInner},
}

// physicalTempDir returns a temporary directory whose path is physical — every
// component real. t.TempDir is not physical on every system: on macOS it is
// conventionally reached through the /var alias, and target selection and source
// loading both enforce the physical-path contract.
func physicalTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", dir, err)
	}
	return physical
}

// writeFixture writes the fixture tree under root.
func writeFixture(t *testing.T, root string) {
	t.Helper()
	for _, f := range fixtureTree {
		path := filepath.Join(root, f.name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(f.content), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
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

// treeEntry is the recorded state of one file in a directory tree.
type treeEntry struct {
	mode os.FileMode
	data []byte
}

// recordTree captures every file in a directory tree, keyed by its path relative
// to the root. It is the evidence that the chain never writes: the recording taken
// after the chain must equal the one taken before it, selected files and all.
func recordTree(t *testing.T, root string) map[string]treeEntry {
	t.Helper()
	out := make(map[string]treeEntry)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, readErr := os.ReadFile(path) // #nosec G304 -- reading fixture files is the purpose of this check.
		if readErr != nil {
			return readErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		out[rel] = treeEntry{mode: info.Mode(), data: data}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir(%s): %v", root, err)
	}
	return out
}

// requireTreeUnchanged fails the test unless the tree after the chain equals the
// tree before it, entry for entry: no file changed, disappeared, or appeared.
func requireTreeUnchanged(t *testing.T, before, after map[string]treeEntry) {
	t.Helper()
	for name, want := range before {
		got, ok := after[name]
		if !ok {
			t.Errorf("%s disappeared", name)
			continue
		}
		if got.mode != want.mode {
			t.Errorf("%s mode = %v, want %v", name, got.mode, want.mode)
		}
		if !bytes.Equal(got.data, want.data) {
			t.Errorf("%s changed:\n got %q\nwant %q", name, got.data, want.data)
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			t.Errorf("%s appeared", name)
		}
	}
}

// relativeNames renders selected paths relative to root, for comparison against a
// fixture's own names.
func relativeNames(t *testing.T, root string, files []string) []string {
	t.Helper()
	out := make([]string, 0, len(files))
	for _, file := range files {
		rel, err := filepath.Rel(root, file)
		if err != nil {
			t.Fatalf("Rel(%s, %s): %v", root, file, err)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	slices.Sort(out)
	return out
}

// TestSelectionToStripLeavesEveryFileOnDiskUnchanged runs the whole read-only
// chain over a directory tree: target selection, source loading, syntax discovery,
// ownership classification, and in-memory stripping.
//
// The chain reports what it would remove and never writes any of it: every file on
// disk keeps its bytes, its mode, and its place, selected sources, unselected
// sources, module files, and Git metadata alike.
func TestSelectionToStripLeavesEveryFileOnDiskUnchanged(t *testing.T) {
	root := physicalTempDir(t)
	writeFixture(t, root)
	before := recordTree(t, root)

	// A recursive pattern reaches the whole tree; a bare directory does not.
	selection, err := targets.Select(root, []string{"./..."})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	want := []string{"annotated.go", "clean.go", "invalid.go", "malformed.go", "sub/inner.go"}
	if got := relativeNames(t, root, selection.Files); !slices.Equal(got, want) {
		t.Fatalf("selected = %q, want %q", got, want)
	}

	snapshots, err := source.Load(selection.Files)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(snapshots) != len(want) {
		t.Fatalf("loaded %d snapshots, want %d", len(snapshots), len(want))
	}

	files := syntax.Discover(snapshots)
	ownerships := annotate.Discover(snapshots, files)
	results := annotate.Strip(snapshots, files)

	// Each snapshot is judged on its own bytes, and each result names its file.
	for i, snapshot := range snapshots {
		name := filepath.Base(snapshot.Path)
		if ownerships[i].Path != snapshot.Path {
			t.Errorf("ownerships[%d].Path = %q, want %q", i, ownerships[i].Path, snapshot.Path)
		}
		if results[i].Ownership.Path != snapshot.Path {
			t.Errorf("results[%d].Ownership.Path = %q, want %q", i, results[i].Ownership.Path, snapshot.Path)
		}

		switch name {
		case "annotated.go", "sub/inner.go":
			if !ownerships[i].Eligible {
				t.Errorf("%s is ineligible: %s", name, ownerships[i].Reason)
			}
			if results[i].Outcome != annotate.OutcomeStripped {
				t.Errorf("%s outcome = %v, want OutcomeStripped", name, results[i].Outcome)
			}
			if len(results[i].Removals) == 0 {
				t.Errorf("%s reports no removals", name)
			}
		case "clean.go":
			if !ownerships[i].Eligible {
				t.Errorf("%s is ineligible: %s", name, ownerships[i].Reason)
			}
			if results[i].Outcome != annotate.OutcomeUnchanged {
				t.Errorf("%s outcome = %v, want OutcomeUnchanged", name, results[i].Outcome)
			}
		case "malformed.go":
			if ownerships[i].Eligible {
				t.Errorf("%s is eligible despite a malformed region", name)
			}
			if results[i].Outcome != annotate.OutcomeSkipped {
				t.Errorf("%s outcome = %v, want OutcomeSkipped", name, results[i].Outcome)
			}
			if countClass(ownerships[i].Findings, annotate.ClassMalformed) == 0 {
				t.Errorf("%s reports no malformed finding", name)
			}
		case "invalid.go":
			if files[i].Complete {
				t.Errorf("%s parsed without error", name)
			}
			if results[i].Outcome != annotate.OutcomeSkipped {
				t.Errorf("%s outcome = %v, want OutcomeSkipped", name, results[i].Outcome)
			}
		}
	}

	// Nothing was written: the tree is exactly as it was.
	requireTreeUnchanged(t, before, recordTree(t, root))
}

// TestStrippedResultsAreAnnotationFree verifies that the bytes the chain produces
// in memory are the bytes the annotated source would have had, and that they are
// never confused with what is on disk.
func TestStrippedResultsAreAnnotationFree(t *testing.T) {
	root := physicalTempDir(t)
	writeFile(t, filepath.Join(root, "annotated.go"), fixtureAnnotated)

	selection, err := targets.Select(root, []string{"annotated.go"})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	snapshots, err := source.Load(selection.Files)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	results := annotate.Strip(snapshots, syntax.Discover(snapshots))
	if len(results) != 1 {
		t.Fatalf("Strip returned %d results, want 1", len(results))
	}
	if got := string(results[0].Data); got != fixtureAnnotatedStripped {
		t.Errorf("stripped bytes =\n%q\nwant\n%q", got, fixtureAnnotatedStripped)
	}

	// The file on disk still holds every annotation.
	onDisk, err := os.ReadFile(filepath.Join(root, "annotated.go")) // #nosec G304 -- reading the fixture is the check.
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(onDisk) != fixtureAnnotated {
		t.Errorf("the file on disk changed:\n got %q\nwant %q", onDisk, fixtureAnnotated)
	}
}

// TestOverlappingTargetsAreSelectedOnce verifies that targets naming the same
// file in different ways still produce one result per file, so no file is
// classified or reported twice.
func TestOverlappingTargetsAreSelectedOnce(t *testing.T) {
	root := physicalTempDir(t)
	writeFixture(t, root)

	selection, err := targets.Select(root, []string{"annotated.go", "./...", "sub", "./annotated.go"})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	want := []string{"annotated.go", "clean.go", "invalid.go", "malformed.go", "sub/inner.go"}
	if got := relativeNames(t, root, selection.Files); !slices.Equal(got, want) {
		t.Fatalf("selected = %q, want %q", got, want)
	}

	snapshots, err := source.Load(selection.Files)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	results := annotate.Strip(snapshots, syntax.Discover(snapshots))
	if len(results) != len(want) {
		t.Fatalf("Strip returned %d results, want %d", len(results), len(want))
	}

	seen := make(map[string]int, len(results))
	for _, result := range results {
		if _, dup := seen[result.Ownership.Path]; dup {
			t.Errorf("%s was reported twice", result.Ownership.Path)
		}
		seen[result.Ownership.Path] = 1
	}
}

// TestSingleFileTargetingStripsOnlyThatFile verifies that selecting one file
// neither selects nor reports its neighbours.
func TestSingleFileTargetingStripsOnlyThatFile(t *testing.T) {
	root := physicalTempDir(t)
	writeFixture(t, root)

	selection, err := targets.Select(root, []string{"malformed.go"})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if got := relativeNames(t, root, selection.Files); !slices.Equal(got, []string{"malformed.go"}) {
		t.Fatalf("selected = %q, want only malformed.go", got)
	}

	snapshots, err := source.Load(selection.Files)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ownerships := annotate.Discover(snapshots, syntax.Discover(snapshots))
	if len(ownerships) != 1 {
		t.Fatalf("Discover returned %d ownerships, want 1", len(ownerships))
	}
	if ownerships[0].Eligible {
		t.Errorf("malformed.go is eligible: %s", ownerships[0].Reason)
	}
	if !strings.Contains(ownerships[0].Reason, "malformed") {
		t.Errorf("Reason = %q, want it to name the malformed region", ownerships[0].Reason)
	}
}

// TestDirectoryTargetStaysWithinItsOwnDirectory verifies that a bare directory
// target selects only that directory's own source, so the chain's scope is exactly
// what selection produced and the nested package is left outside the run.
func TestDirectoryTargetStaysWithinItsOwnDirectory(t *testing.T) {
	root := physicalTempDir(t)
	writeFixture(t, root)
	before := recordTree(t, root)

	selection, err := targets.Select(root, []string{"."})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	want := []string{"annotated.go", "clean.go", "invalid.go", "malformed.go"}
	if got := relativeNames(t, root, selection.Files); !slices.Equal(got, want) {
		t.Fatalf("selected = %q, want %q", got, want)
	}

	snapshots, err := source.Load(selection.Files)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	results := annotate.Strip(snapshots, syntax.Discover(snapshots))
	if len(results) != len(want) {
		t.Fatalf("Strip returned %d results, want %d", len(results), len(want))
	}

	requireTreeUnchanged(t, before, recordTree(t, root))
}

// TestSymlinkedDirectoryAliasIsReportedNotFollowed verifies that a directory
// reached through a symbolic link is reported rather than followed, so the chain
// never derives a trusted base from a path that resolves somewhere else.
//
// This is the macOS temporary-directory case in miniature: t.TempDir is
// conventionally reached through the /var alias, and a chain that followed links
// would report the wrong physical paths.
func TestSymlinkedDirectoryAliasIsReportedNotFollowed(t *testing.T) {
	root := physicalTempDir(t)
	writeFixture(t, root)

	alias := filepath.Join(filepath.Dir(root), "alias-"+filepath.Base(root))
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlink not supported here: %v", err)
	}

	selection, err := targets.Select(root, []string{alias})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(selection.Files) != 0 {
		t.Errorf("selected = %q, want none through a symlinked alias", selection.Files)
	}
	if len(selection.Diagnostics) == 0 {
		t.Fatal("the symlinked alias produced no diagnostic")
	}

	// The physical spelling of the same tree still selects normally.
	physical, err := targets.Select(root, []string{"."})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(physical.Files) == 0 {
		t.Error("the physical spelling selected nothing")
	}
	for _, file := range physical.Files {
		if !filepath.IsAbs(file) || filepath.Clean(file) != file {
			t.Errorf("selected %q is not an absolute canonical path", file)
		}
	}
}
