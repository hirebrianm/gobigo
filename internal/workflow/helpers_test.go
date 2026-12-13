package workflow_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These helpers drive the workflow over real files in physical temporary
// directories. Every expected byte string is written out independently of the
// implementation, so an invented transformation fails here rather than passing
// because two packages agreed with each other.
//
// The complexity values are fixture data. Nothing here calculates a complexity
// class, which specification section 4.4 assigns to the analysis engine.

// demoFixture is the source every happy-path test annotates. It is gofmt-clean
// and holds one documented declaration and one statement.
const demoFixture = "package demo\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"func Demo(n int) int {\n" +
	"\ttotal := 0\n" +
	"\tfor i := 0; i < n; i++ {\n" +
	"\t\ttotal += i\n" +
	"\t}\n" +
	"\treturn total\n" +
	"}\n"

// annotationBlock is the generated summary that summaryProvider requests for Demo,
// and annotatedDemo is demoFixture after one real annotate run. Both are written
// out literally so the tests assert bytes rather than derive them.
const annotationBlock = "// gobigo:begin\n" +
	"// gobigo| Function: Demo\n" +
	"// gobigo| Time: Θ(n)\n" +
	"// gobigo:end:sep\n"

const annotatedDemo = "package demo\n\n" +
	annotationBlock +
	"\n" +
	"// Demo sums a range.\n" +
	"func Demo(n int) int {\n" +
	"\ttotal := 0\n" +
	"\tfor i := 0; i < n; i++ {\n" +
	"\t\ttotal += i\n" +
	"\t}\n" +
	"\treturn total\n" +
	"}\n"

// tempDir returns a physical temporary root for a test. t.TempDir() can name the
// root through an operating-system alias — /tmp is a symbolic link to
// /private/tmp on macOS, and the per-user temporary directory hangs off /var —
// while selection reports and resolves physical paths. Normalizing the root once
// here keeps the paths a test writes, the paths selection returns, and the paths
// it asserts on the same strings under either spelling of TMPDIR. Fixture
// symbolic links are deliberately left unnormalized: they are what the test is
// about.
func tempDir(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve the temporary root: %v", err)
	}
	return root
}

// write creates one file under dir with exactly data and returns its absolute
// path. Parent directories are created as needed.
func write(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("create directory for %s: %v", name, err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return full
}

// read returns a file's exact bytes.
func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- reading the fixture the test created is the point.
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

// entry is the observed state of one path in a directory tree.
type entry struct {
	data    []byte
	mode    os.FileMode
	modTime time.Time
}

// tree records every path at or below dir with its bytes, mode, and modification
// time, so a test can show that a run created, replaced, or touched nothing.
func tree(t *testing.T, dir string) map[string]entry {
	t.Helper()
	observed := map[string]entry{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		record := entry{mode: info.Mode(), modTime: info.ModTime()}
		if !d.IsDir() {
			record.data = read(t, path)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		observed[filepath.ToSlash(rel)] = record
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return observed
}

// requireTreeUnchanged fails the test unless the tree is exactly what it was
// before the run, which is the whole of the dry-run guarantee.
func requireTreeUnchanged(t *testing.T, before, after map[string]entry) {
	t.Helper()
	for name, want := range before {
		got, ok := after[name]
		if !ok {
			t.Errorf("%s disappeared", name)
			continue
		}
		if string(got.data) != string(want.data) {
			t.Errorf("%s bytes changed", name)
		}
		if got.mode != want.mode {
			t.Errorf("%s mode = %v, want %v", name, got.mode, want.mode)
		}
		if !got.modTime.Equal(want.modTime) {
			t.Errorf("%s modification time changed", name)
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			t.Errorf("%s was created by the run", name)
		}
	}
}

// summaryProvider requests one function summary block for each named declaration
// in the clean snapshot's own discovery result, which is the requirement the
// lifecycle enforces.
func summaryProvider(t *testing.T, names ...string) func(syntax.File) ([]annotate.Request, error) {
	t.Helper()
	return func(clean syntax.File) ([]annotate.Request, error) {
		requests := make([]annotate.Request, 0, len(names))
		for _, name := range names {
			requests = append(requests, annotate.Request{
				Target: funcDecl(t, clean, name),
				Annotation: annotate.Annotation{
					Fields: []annotate.Field{
						{Label: "Function", Value: name},
						{Label: "Time", Value: "Θ(n)"},
					},
					Block:     true,
					Separator: true,
				},
			})
		}
		return requests, nil
	}
}

// emptyRequests is the explicit empty annotation set: a provider that was called
// and found nothing, which is a different request from no provider at all.
func emptyRequests(syntax.File) ([]annotate.Request, error) { return nil, nil }

// funcDecl returns the discovered function declaration named name, failing the
// test when there is none. A nil target would be silently skipped by the planner,
// so a wrong lookup must not pass as a working test.
func funcDecl(t *testing.T, file syntax.File, name string) *syntax.Node {
	t.Helper()
	for _, node := range file.Nodes {
		decl, ok := node.Node.(*ast.FuncDecl)
		if ok && decl.Name.Name == name {
			return node
		}
	}
	t.Fatalf("no discovered function declaration is named %q", name)
	return nil
}
