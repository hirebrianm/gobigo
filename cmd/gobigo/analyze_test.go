package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hirebrianm/gobigo/internal/targets"
)

// mixed is the fixture the declaration-level expectations are reasoned against.
// It holds a supported constant declaration, a conditional one, a declaration
// whose bound grows with an input size, and two methods that share a name and
// differ only by receiver type.
const mixed = `package demo

// Length reports a slice length.
func Length(xs []int) int {
	n := len(xs)
	return n
}

// Width reports a row width: zero for an empty row.
func Width(xs []int) int {
	n := len(xs)
	if n != 0 {
		n++
	}
	return n
}

// Total sums a slice.
func Total(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}

type counter struct{ total int }

// Add adds to the counter.
func (c *counter) Add(n int) {
	c.total += n
}

type tally struct{ total int }

// Add adds to the tally.
func (t tally) Add(n int) int {
	return t.total + n
}
`

// physicalTempDir returns the physical spelling of a temporary directory. On
// macOS t.TempDir may be reached through the /var system alias, and analysis
// resolves against a physical base, so every workspace is physical.
func physicalTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", dir, err)
	}
	return physical
}

// workspace creates a fresh physical temporary directory holding files, makes it
// the working directory, and returns it. The command then runs where a user runs
// it: relative targets resolve against this directory.
func workspace(t *testing.T, files map[string]string) string {
	t.Helper()
	root := physicalTempDir(t)
	for name, content := range files {
		write(t, filepath.Join(root, name), content)
	}
	t.Chdir(root)
	return root
}

// write creates one file, its parent directories included.
func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// displayBase returns the display base of dir for a renderer under test.
func displayBase(t *testing.T, dir string) *targets.DisplayBase {
	t.Helper()
	origin, err := targets.NewDisplayBase(dir)
	if err != nil {
		t.Fatalf("NewDisplayBase(%s): %v", dir, err)
	}
	return origin
}

// execute runs the CLI in the current directory and returns its streams.
func execute(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut, version)
	return out.String(), errOut.String(), code
}

// flatten collapses a report's line breaks and runs of spaces, so an assertion
// about a phrase does not depend on where the report wrapped it.
func flatten(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// lineOf returns the one-based physical line a source anchor begins on, so an
// expectation names the construct it is about instead of a hard-coded number.
func lineOf(t *testing.T, source, anchor string) int {
	t.Helper()
	offset := strings.Index(source, anchor)
	if offset < 0 {
		t.Fatalf("fixture does not contain the anchor %q", anchor)
	}
	return 1 + strings.Count(source[:offset], "\n")
}

// entryOf returns one report entry, from the heading line that begins with heading up
// to the next entry's heading, so a check about one entry cannot be satisfied by a
// later entry of a different role. It fails when the report holds no such entry.
func entryOf(t *testing.T, stdout, heading string) string {
	t.Helper()
	lines := strings.Split(stdout, "\n")
	for index, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), heading) {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		end := index + 1
		for end < len(lines) {
			next := lines[end]
			if next == "" || len(next)-len(strings.TrimLeft(next, " ")) <= indent {
				break
			}
			end++
		}
		return strings.Join(lines[index:end], "\n")
	}
	t.Fatalf("stdout reports no entry beginning with %q:\n%s", heading, stdout)
	return ""
}

func TestAnalyzeSummarizesDeclarations(t *testing.T) {
	workspace(t, map[string]string{
		"demo.go":  mixed,
		"other.go": "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
	})
	stdout, stderr, code := execute(t, "analyze", "demo.go", "other.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	tests := []struct {
		name   string
		anchor string
		want   string
	}{
		{name: "supported tight bound", anchor: "func Length", want: fmt.Sprintf("  func Length, line %d: Θ(1) (conditional)", lineOf(t, mixed, "func Length"))},
		{name: "unsupported construct", anchor: "func Width", want: fmt.Sprintf("  func Width, line %d: unknown", lineOf(t, mixed, "func Width"))},
		{name: "growing bound", anchor: "func Total", want: fmt.Sprintf("  func Total, line %d: Θ(1 + n)", lineOf(t, mixed, "func Total"))},
	}
	for _, tt := range tests {
		if !strings.Contains(stdout, tt.want) {
			t.Errorf("%s: stdout does not contain %q:\n%s", tt.name, tt.want, stdout)
		}
	}
	flat := flatten(stdout)
	for _, want := range []string{
		// The specific reason of an unsupported result, the condition the
		// supported one rests on, and the size a growing bound is stated in with
		// the scope it is measured over. A bound of Θ(1 + n) names a letter, and
		// the letter is not a size until the report says whose length it is.
		"GoBigO combines branch costs",
		"conditional on: the predeclared name is not shadowed",
		"size: n = len(xs), measured over one invocation of the declaration",
		// The model, stated once for the run.
		"Bounds are inclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	if count := strings.Count(stdout, "Bounds are inclusive"); count != 1 {
		t.Errorf("the model is stated %d times, want once:\n%s", count, stdout)
	}
	// analyze summarizes declarations only: no statement or expression result.
	if strings.Contains(stdout, "statement,") || strings.Contains(stdout, "expression,") {
		t.Errorf("analyze reported statement or expression results:\n%s", stdout)
	}
	// Discovery order is source order.
	order := []string{"func Length", "func Width", "func Total", "(*counter) Add", "(tally) Add"}
	previous := -1
	for _, name := range order {
		index := strings.Index(stdout, name)
		if index < 0 {
			t.Errorf("stdout does not report %q:\n%s", name, stdout)
			continue
		}
		if index <= previous {
			t.Errorf("%q is not reported after the declaration before it:\n%s", name, stdout)
		}
		previous = index
	}
}

// TestNoteIsCompact covers the size of the note that introduces every report: it
// states the model in at most three lines, so it does not outweigh the results it
// introduces. The bound allows for both kinds of target the note names — a
// statement and an expression — which is what the note has to say; anything
// longer would be commentary on the model rather than the model.
func TestNoteIsCompact(t *testing.T) {
	workspace(t, map[string]string{"demo.go": "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n"})
	stdout, _, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	lines := strings.Split(stdout, "\n")
	if !strings.HasPrefix(lines[0], "Note: ") {
		t.Fatalf("stdout does not open with the note:\n%s", stdout)
	}
	// The first file's section follows the note, so the note is every line before
	// that line: never more than the bound above.
	for index, line := range lines {
		if line != "demo.go" {
			continue
		}
		if index > 3 {
			t.Errorf("the note runs to %d lines, want at most three:\n%s", index, stdout)
		}
		return
	}
	t.Errorf("stdout does not report the file after the note:\n%s", stdout)
}

func TestAnalyzeDistinguishesSameNamedMethods(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mixed})
	stdout, _, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	// The receiver type is what tells the two methods apart; the receiver's own
	// name is not part of the signature.
	for _, want := range []string{"func (*counter) Add,", "func (tally) Add,"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not distinguish the methods, missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "func (c) Add") || strings.Contains(stdout, "func (t) Add") {
		t.Errorf("stdout reports a receiver's own name rather than its type:\n%s", stdout)
	}
}

func TestAnalyzeRendersGenericReceivers(t *testing.T) {
	source := `package demo

// Stack holds values of one type.
type Stack[T any] struct{ items []T }

// Push adds one value.
func (s *Stack[T]) Push(v T) {
}

// Map holds values of two types.
type Map[K comparable, V any] struct{ entries map[K]V }

// Get reads one entry.
func (m *Map[K, V]) Get(k K) (V, bool) {
	var zero V
	return zero, false
}
`
	workspace(t, map[string]string{"demo.go": source})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	for _, want := range []string{
		"func (*Stack[T]) Push, line 7:",
		"func (*Map[K, V]) Get, line 14:",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not render the receiver, missing %q:\n%s", want, stdout)
		}
	}
}

func TestAnalyzeReportsNoFunctions(t *testing.T) {
	workspace(t, map[string]string{"const.go": "package demo\n\nconst Answer = 42\n"})
	stdout, stderr, code := execute(t, "analyze", "const.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if !strings.Contains(stdout, "const.go\n  no functions or methods declared\n") {
		t.Errorf("stdout does not say the file declares no functions:\n%s", stdout)
	}
}

func TestExplainAddsStatementsExpressionsAndClosures(t *testing.T) {
	source := `package demo

// Run applies f a fixed number of times and returns the last value.
func Run(f func(int) int) int {
	value := 0
	apply := func(x int) int {
		return x * 2
	}
	value = apply(3)
	return f(value)
}
`
	workspace(t, map[string]string{"demo.go": source})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	closure := fmt.Sprintf("func Run, line %d", lineOf(t, source, "func Run"))
	body := strings.Index(stdout, closure)
	if body < 0 {
		t.Fatalf("stdout does not report the declaration:\n%s", stdout)
	}
	// A known child inside an unsupported construct: the declaration is unknown,
	// and the statement that is supported keeps its own result.
	for _, want := range []string{
		"statement, line " + fmt.Sprint(lineOf(t, source, "value := 0")) + ":2: Θ(1)",
		"expression, line " + fmt.Sprint(lineOf(t, source, "x * 2")) + ":10: Θ(1)",
		"fixed-width scalar arithmetic",
		"because: ",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("explain does not contain %q:\n%s", want, stdout)
		}
	}
	// A closure is reported in its own scope, beneath the declaration it sits in
	// and beside the statements of that declaration.
	closureLine := "    closure, line " + fmt.Sprint(lineOf(t, source, "apply := func")) + ":11: Θ(1)"
	if !strings.Contains(stdout, closureLine) {
		t.Errorf("explain does not report the closure in its own scope, missing %q:\n%s", closureLine, stdout)
	}
	inner := "      statement, line " + fmt.Sprint(lineOf(t, source, "return x * 2")) + ":3: Θ(1)"
	if !strings.Contains(stdout, inner) {
		t.Errorf("explain does not nest the closure's statement under it, missing %q:\n%s", inner, stdout)
	}
}

func TestExplainReportsAssumptions(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mixed})
	stdout, _, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"because: len resolved to the predeclared built-in by the checker",
		"conditional on: the predeclared name is not shadowed",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
}

func TestPhysicalPositionsIgnoreLineDirectives(t *testing.T) {
	source := "//line demo.go:9999\npackage demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n"
	workspace(t, map[string]string{"demo.go": source})
	stdout, _, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	// The physical line of the declaration, not the logical line the directive
	// names for it.
	if want := "func Answer, line 5: Θ(1)"; !strings.Contains(stdout, want) {
		t.Errorf("stdout does not report the physical position, missing %q:\n%s", want, stdout)
	}
	if strings.Contains(stdout, "9999") {
		t.Errorf("stdout reports a logical position:\n%s", stdout)
	}
}

func TestMixedBatchReportsEveryFile(t *testing.T) {
	workspace(t, map[string]string{
		"good.go":   "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
		"broken.go": "package demo\n\nfunc Broken( {\n}\n",
		"notgo.txt": "package demo\n",
	})
	stdout, stderr, code := execute(t, "analyze", "good.go", "broken.go", "missing.go", "notgo.txt")

	if code != exitFailure {
		t.Errorf("exit code = %d, want %d", code, exitFailure)
	}
	// The eligible file is still analyzed after the others failed.
	if !strings.Contains(stdout, "good.go\n  func Answer, line 4: Θ(1)") {
		t.Errorf("stdout does not report the eligible file:\n%s", stdout)
	}
	if strings.Contains(stdout, "broken.go") {
		t.Errorf("a file that did not parse completely presents a result:\n%s", stdout)
	}
	for _, want := range []string{
		`broken.go: does not parse completely`,
		`"missing.go": target does not exist`,
		`"notgo.txt": target is not a Go source file`,
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not contain %q:\n%s", want, stderr)
		}
	}
}

func TestDeterministicOutput(t *testing.T) {
	workspace(t, map[string]string{
		"a.go":        "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
		"nested/b.go": "package demo\n\n// Loop sums a slice.\nfunc Loop(xs []int) int {\n\ttotal := 0\n\tfor _, x := range xs {\n\t\ttotal += x\n\t}\n\treturn total\n}\n",
	})
	firstOut, firstErr, firstCode := execute(t, "analyze", ".")
	secondOut, secondErr, secondCode := execute(t, "analyze", ".")

	if firstCode != exitSuccess || secondCode != firstCode {
		t.Errorf("exit codes = %d and %d, want %d twice", firstCode, secondCode, exitSuccess)
	}
	if firstOut != secondOut || firstErr != secondErr {
		t.Errorf("repeated runs differ:\nfirst:\n%s%s\nsecond:\n%s%s", firstOut, firstErr, secondOut, secondErr)
	}
}

func TestOverlappingTargetsSelectEachFileOnce(t *testing.T) {
	workspace(t, map[string]string{
		"a.go":        "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
		"nested/b.go": "package demo\n\n// AlsoAnswer returns a constant.\nfunc AlsoAnswer() int {\n\treturn 43\n}\n",
	})
	stdout, stderr, code := execute(t, "analyze", ".", "./...", "a.go", "nested/b.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	for _, want := range []string{"a.go\n  func Answer", "nested/b.go\n  func AlsoAnswer"} {
		if count := strings.Count(stdout, want); count != 1 {
			t.Errorf("stdout reports %q %d times, want once:\n%s", want, count, stdout)
		}
	}
}

func TestUnresolvedImportsAreReportedAtTheFile(t *testing.T) {
	source := "package demo\n\nimport \"fmt\"\n\n// Print reports a value.\nfunc Print(v int) {\n\tfmt.Println(v)\n}\n"
	workspace(t, map[string]string{"demo.go": source})
	stdout, _, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	for _, want := range []string{
		"demo.go\n",
		"analyzed with limitations:",
		"imports were not loaded: fmt",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	// A file analyzed with limited evidence is a successful run.
	if !strings.Contains(stdout, "func Print,") {
		t.Errorf("stdout does not report the declaration:\n%s", stdout)
	}
}

// multipleProblems is the fixture the checker reports several problems in: two
// calls it cannot resolve, one per function, plus an import the isolated check
// never loaded. It is small and its diagnostics are deterministic, so the
// presentation of the checker's report can be reasoned about without a corpus.
const multipleProblems = `package demo

import "fmt"

// Answer returns a constant.
func Answer() int {
	fmt.Println(undefined)
	return 1
}

// AlsoAnswer returns another constant.
func AlsoAnswer() int {
	return missing() + 1
}
`

// TestMultipleCheckerDiagnosticsAreSummarizedByAnalyze covers what analyze does
// with a file the checker reports several problems in. In isolated checking that
// is common — a whole project produces thousands — so the count and the first
// diagnostic are what the summary states, and the rest are pointed at rather than
// printed. The import limitation is still stated in full alongside them.
func TestMultipleCheckerDiagnosticsAreSummarizedByAnalyze(t *testing.T) {
	workspace(t, map[string]string{"demo.go": multipleProblems})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	first := fmt.Sprintf("2 type errors reported: line %d, column", lineOf(t, multipleProblems, "fmt.Println(undefined)"))
	if !strings.Contains(flat, first) {
		t.Errorf("stdout does not count the diagnostics and give the first as an example, want %q:\n%s", first, stdout)
	}
	if !strings.Contains(flat, "Use gobigo explain for the full list.") {
		t.Errorf("stdout does not point at explain for the remaining diagnostics:\n%s", stdout)
	}
	// Only the first diagnostic is printed, so the second one's own position is
	// absent: the report counts what it withholds rather than repeating it.
	second := fmt.Sprintf("line %d, column", lineOf(t, multipleProblems, "return missing()"))
	if strings.Contains(flat, second) {
		t.Errorf("analyze printed a diagnostic past the first example:\n%s", stdout)
	}
	if !strings.Contains(flat, "analyzed with limitations: imports were not loaded: fmt") {
		t.Errorf("stdout does not state the import limitation:\n%s", stdout)
	}
	if strings.Contains(stdout, "type errors:\n") {
		t.Errorf("analyze printed the diagnostic list rather than the summary:\n%s", stdout)
	}
}

// TestExplainKeepsEveryCheckerDiagnostic covers the other half of that
// distinction: explain is the command a reader reaches for the whole list, so it
// reports every diagnostic the checker produced and does not point anywhere else.
func TestExplainKeepsEveryCheckerDiagnostic(t *testing.T) {
	workspace(t, map[string]string{"demo.go": multipleProblems})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	if !strings.Contains(flat, "type errors: line") {
		t.Errorf("stdout does not list the diagnostics:\n%s", stdout)
	}
	for _, anchor := range []string{"fmt.Println(undefined)", "return missing()"} {
		position := fmt.Sprintf("line %d, column", lineOf(t, multipleProblems, anchor))
		if !strings.Contains(flat, position) {
			t.Errorf("stdout does not report the diagnostic at %s:\n%s", position, stdout)
		}
	}
	if strings.Contains(flat, "Use gobigo explain") {
		t.Errorf("explain points at itself for the full list:\n%s", stdout)
	}
}

// TestSingleCheckerDiagnosticIsReportedWithoutAHint covers the single-item report:
// with one diagnostic there is no list to withhold, so the wording stays singular
// and the hint that would send a reader to another command for one item is not
// printed.
func TestSingleCheckerDiagnosticIsReportedWithoutAHint(t *testing.T) {
	source := "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn missing()\n}\n"
	workspace(t, map[string]string{"demo.go": source})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	position := fmt.Sprintf("1 type error reported: line %d, column", lineOf(t, source, "return missing()"))
	if !strings.Contains(flat, position) {
		t.Errorf("stdout does not report the single diagnostic, want %q:\n%s", position, stdout)
	}
	if strings.Contains(flat, "Use gobigo explain") {
		t.Errorf("a single diagnostic is told to use explain for a full list:\n%s", stdout)
	}
}

func TestAnalysisIsReadOnly(t *testing.T) {
	root := workspace(t, map[string]string{
		"go.mod":      "module demo\n\ngo 1.27\n",
		"go.sum":      "",
		"a.go":        "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
		"nested/b.go": "package demo\n\n// Loop sums a slice.\nfunc Loop(xs []int) int {\n\ttotal := 0\n\tfor _, x := range xs {\n\t\ttotal += x\n\t}\n\treturn total\n}\n",
	})
	before := snapshotTree(t, root)

	for _, command := range []string{"analyze", "explain"} {
		if _, _, code := execute(t, command, "."); code != exitSuccess {
			t.Fatalf("%s: exit code = %d, want %d", command, code, exitSuccess)
		}
	}

	after := snapshotTree(t, root)
	if len(before) != len(after) {
		t.Fatalf("the tree changed: %d entries before, %d after", len(before), len(after))
	}
	for name, previous := range before {
		current, ok := after[name]
		if !ok {
			t.Errorf("%s disappeared", name)
			continue
		}
		if current.content != previous.content || current.mode != previous.mode ||
			!current.modTime.Equal(previous.modTime) || !os.SameFile(current.info, previous.info) {
			t.Errorf("%s changed: content %v, mode %v, modified %v, identity %v",
				name, current.content != previous.content, current.mode, current.modTime,
				!os.SameFile(current.info, previous.info))
		}
	}
}

// treeEntry is everything a read-only check records about one path.
type treeEntry struct {
	content string
	info    fs.FileInfo
	mode    fs.FileMode
	modTime time.Time
}

// snapshotTree records every path in a directory tree.
func snapshotTree(t *testing.T, root string) map[string]treeEntry {
	t.Helper()
	entries := make(map[string]treeEntry)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		recorded := treeEntry{info: info, mode: info.Mode(), modTime: info.ModTime()}
		if !d.IsDir() {
			data, err := os.ReadFile(path) // #nosec G304 -- reading the test's own tree is the point of the check.
			if err != nil {
				return err
			}
			recorded.content = string(data)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		entries[relative] = recorded
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	return entries
}

func TestInvocationOutsideModuleOrRepository(t *testing.T) {
	root := workspace(t, map[string]string{
		"standalone.go": "package main\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
	})
	for _, name := range []string{"go.mod", ".git"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s exists in the workspace: %v", name, err)
		}
	}
	stdout, stderr, code := execute(t, "analyze", "standalone.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if !strings.Contains(stdout, "standalone.go\n  func Answer, line 4: Θ(1)") {
		t.Errorf("a standalone file outside a module was not analyzed:\n%s", stdout)
	}
}

func TestInvocationInsideModuleDoesNotChangeModuleFiles(t *testing.T) {
	root := workspace(t, map[string]string{
		"go.mod": "module demo\n\ngo 1.27\n",
		"a.go":   "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
	})
	modFile := filepath.Join(root, "go.mod")
	before, err := os.Stat(modFile)
	if err != nil {
		t.Fatalf("stat go.mod: %v", err)
	}
	if _, _, code := execute(t, "analyze", "./..."); code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	after, err := os.Stat(modFile)
	if err != nil {
		t.Fatalf("stat go.mod: %v", err)
	}
	if !after.ModTime().Equal(before.ModTime()) || !os.SameFile(after, before) {
		t.Errorf("go.mod changed: modified %v -> %v", before.ModTime(), after.ModTime())
	}
	if _, err := os.Lstat(filepath.Join(root, "go.sum")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("go.sum was created: %v", err)
	}
}

func TestFlagValidation(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mixed})
	tests := []struct {
		name string
		args []string
		want string
		// namesCommand reports whether the diagnostic is about the invocation
		// rather than about one target, and so names the command.
		namesCommand bool
	}{
		{name: "no targets", args: []string{"analyze"}, want: "no targets specified", namesCommand: true},
		{name: "explain with no targets", args: []string{"explain"}, want: "no targets specified", namesCommand: true},
		{name: "unknown flag", args: []string{"analyze", "--bogus", "demo.go"}, want: `unknown flag "--bogus"`, namesCommand: true},
		{name: "unknown short flag", args: []string{"explain", "-x", "demo.go"}, want: `unknown flag "-x"`, namesCommand: true},
		{name: "unknown flag before the separator", args: []string{"analyze", "--bogus", "--", "demo.go"},
			want: `unknown flag "--bogus"`, namesCommand: true},
		{name: "empty target", args: []string{"analyze", ""}, want: `"": empty target`},
		{name: "separator alone", args: []string{"analyze", "--"}, want: "no targets specified", namesCommand: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, code := execute(t, tt.args...)
			if code != exitFailure {
				t.Errorf("exit code = %d, want %d", code, exitFailure)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if !strings.Contains(stderr, tt.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tt.want)
			}
			if tt.namesCommand && !strings.Contains(stderr, "gobigo: "+tt.args[0]) {
				t.Errorf("stderr = %q, want it to name the command", stderr)
			}
		})
	}
}

func TestDoubleDashAllowsNamesBeginningWithDash(t *testing.T) {
	workspace(t, map[string]string{"-weird.go": "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n"})
	stdout, stderr, code := execute(t, "analyze", "--", "-weird.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if !strings.Contains(stdout, "-weird.go\n  func Answer, line 4: Θ(1)") {
		t.Errorf("the file was not analyzed:\n%s", stdout)
	}
	// Without the separator the same name is a flag, and a flag is never a target.
	if _, _, code := execute(t, "analyze", "-weird.go"); code != exitFailure {
		t.Errorf("exit code = %d, want %d for a bare dash name", code, exitFailure)
	}
}

// TestSeparatorKeepsTheTargetsNamedBeforeIt covers the mixed case: an ordinary
// target named before -- and a dash name named after it are both targets of the
// same invocation, for either command.
func TestSeparatorKeepsTheTargetsNamedBeforeIt(t *testing.T) {
	workspace(t, map[string]string{
		"first.go":    "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
		"-leading.go": "package demo\n\n// Leading returns a constant.\nfunc Leading() int {\n\treturn 43\n}\n",
	})
	for _, command := range []string{"analyze", "explain"} {
		stdout, stderr, code := execute(t, command, "first.go", "--", "-leading.go")
		if code != exitSuccess {
			t.Errorf("%s: exit code = %d, want %d (stderr %q)", command, code, exitSuccess, stderr)
		}
		for _, want := range []string{
			"first.go\n  func Answer, line 4: Θ(1)",
			"-leading.go\n  func Leading, line 4: Θ(1)",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("%s: stdout does not report %q:\n%s", command, want, stdout)
			}
		}
	}
}

// TestSeparatorKeepsAnInvalidTargetNamedBeforeIt covers the same mix when the
// target before -- cannot be honoured: its error is still reported and the run
// still fails, while the file after -- is analyzed.
func TestSeparatorKeepsAnInvalidTargetNamedBeforeIt(t *testing.T) {
	workspace(t, map[string]string{
		"-leading.go": "package demo\n\n// Leading returns a constant.\nfunc Leading() int {\n\treturn 43\n}\n",
	})
	for _, command := range []string{"analyze", "explain"} {
		stdout, stderr, code := execute(t, command, "missing.go", "--", "-leading.go")
		if code != exitFailure {
			t.Errorf("%s: exit code = %d, want %d", command, code, exitFailure)
		}
		if !strings.Contains(stderr, `"missing.go": target does not exist`) {
			t.Errorf("%s: stderr loses the error for the target before --:\n%s", command, stderr)
		}
		if !strings.Contains(stdout, "-leading.go\n  func Leading, line 4: Θ(1)") {
			t.Errorf("%s: the target after -- was not analyzed:\n%s", command, stdout)
		}
	}
}

func TestInvalidTargetFailsAlongsideASuccessfulFile(t *testing.T) {
	workspace(t, map[string]string{
		"good.go":   "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
		"notgo.txt": "package demo\n",
	})
	stdout, stderr, code := execute(t, "analyze", "good.go", "notgo.txt")

	// The eligible file is still reported, but an invalid target fails the run.
	if code != exitFailure {
		t.Errorf("exit code = %d, want %d", code, exitFailure)
	}
	if !strings.Contains(stdout, "good.go\n  func Answer, line 4: Θ(1)") {
		t.Errorf("stdout does not report the eligible file:\n%s", stdout)
	}
	if !strings.Contains(stderr, `"notgo.txt": target is not a Go source file`) {
		t.Errorf("stderr does not report the invalid target:\n%s", stderr)
	}
}

func TestNoEligibleSources(t *testing.T) {
	workspace(t, map[string]string{"README.md": "# demo\n", "nested/notes.txt": "nothing here\n"})
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "directory", args: []string{"analyze", "."}, want: "directory contains no eligible Go source files"},
		{name: "recursive pattern", args: []string{"analyze", "./..."}, want: "recursive pattern matched no eligible Go source files"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, code := execute(t, tt.args...)
			if code != exitFailure {
				t.Errorf("exit code = %d, want %d", code, exitFailure)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty: nothing was analyzed", stdout)
			}
			if !strings.Contains(stderr, tt.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tt.want)
			}
		})
	}
}

func TestSubcommandHelp(t *testing.T) {
	workspace(t, nil)
	for _, command := range []string{"analyze", "explain"} {
		for _, flag := range []string{"-h", "--help"} {
			stdout, stderr, code := execute(t, command, flag)
			if code != exitSuccess {
				t.Errorf("%s %s: exit code = %d, want %d", command, flag, code, exitSuccess)
			}
			if stderr != "" {
				t.Errorf("%s %s: stderr = %q, want empty", command, flag, stderr)
			}
			if want := "gobigo " + command + " [--package] TARGET..."; !strings.Contains(stdout, want) {
				t.Errorf("%s %s: stdout does not begin with %q:\n%s", command, flag, want, stdout)
			}
			for _, section := range []string{"Exit status", "Flags", "single-file"} {
				if !strings.Contains(stdout, section) {
					t.Errorf("%s %s: help does not mention %q", command, flag, section)
				}
			}
		}
	}
}

func TestOutputWriteFailures(t *testing.T) {
	workspace(t, map[string]string{
		"demo.go":   mixed,
		"broken.go": "package demo\n\nfunc Broken( {\n}\n",
	})
	t.Run("stdout failure fails the run", func(t *testing.T) {
		var stderr bytes.Buffer
		if code := run([]string{"analyze", "demo.go"}, failingWriter{}, &stderr, version); code != exitFailure {
			t.Errorf("exit code = %d, want %d", code, exitFailure)
		}
	})
	t.Run("stderr failure fails the run", func(t *testing.T) {
		var stdout bytes.Buffer
		if code := run([]string{"analyze", "missing.go"}, &stdout, failingWriter{}, version); code != exitFailure {
			t.Errorf("exit code = %d, want %d", code, exitFailure)
		}
	})
	t.Run("stderr failure fails a notice", func(t *testing.T) {
		root := physicalTempDir(t)
		write(t, filepath.Join(root, "a.go"), "package demo\n")
		if err := os.Symlink(filepath.Join(root, "a.go"), filepath.Join(root, "link.go")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		t.Chdir(root)
		var stdout bytes.Buffer
		if code := run([]string{"analyze", "."}, &stdout, failingWriter{}, version); code != exitFailure {
			t.Errorf("exit code = %d, want %d", code, exitFailure)
		}
	})
}

func TestSymbolicLinkNoticeDoesNotFailTheRun(t *testing.T) {
	root := physicalTempDir(t)
	write(t, filepath.Join(root, "a.go"), "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n")
	if err := os.Symlink(filepath.Join(root, "a.go"), filepath.Join(root, "link.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	t.Chdir(root)
	stdout, stderr, code := execute(t, "analyze", ".")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if !strings.Contains(stderr, "note:") || !strings.Contains(stderr, "symbolic link skipped") {
		t.Errorf("the skipped link is not reported:\n%s", stderr)
	}
	if !strings.Contains(stdout, "a.go\n  func Answer") {
		t.Errorf("the real file was not analyzed:\n%s", stdout)
	}
}

// TestExplicitSymlinkAloneSucceedsWithANotice covers the case where selection
// skipped the only target on purpose: the notice is the whole answer, so the run
// is clean and there is no report. A target selection refused to honour still
// fails the run, which the other tests cover.
func TestExplicitSymlinkAloneSucceedsWithANotice(t *testing.T) {
	root := physicalTempDir(t)
	write(t, filepath.Join(root, "a.go"), "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n")
	if err := os.Symlink(filepath.Join(root, "a.go"), filepath.Join(root, "link.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	t.Chdir(root)
	stdout, stderr, code := execute(t, "analyze", "link.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want no report: the link was not selected", stdout)
	}
	if !strings.Contains(stderr, "note:") || !strings.Contains(stderr, "symbolic link") {
		t.Errorf("the skipped link is not reported:\n%s", stderr)
	}
	// A notice that cannot be written is still a failed run.
	var failing bytes.Buffer
	if code := run([]string{"analyze", "link.go"}, &failing, failingWriter{}, version); code != exitFailure {
		t.Errorf("exit code = %d, want %d when the notice cannot be written", code, exitFailure)
	}
}

func TestHostileNamesAreEscaped(t *testing.T) {
	directory := "odd\x07name"
	file := "esc\x1b[31ape.go"
	root := workspace(t, map[string]string{
		filepath.Join(directory, file): "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
	})
	stdout, stderr, code := execute(t, "analyze", directory)

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if !strings.Contains(stdout, `\x07name/esc\x1b[31ape.go`) {
		t.Errorf("stdout does not name the file with escapes:\n%s", stdout)
	}
	for _, output := range []string{stdout, stderr} {
		for _, control := range []string{"\x07", "\x1b"} {
			if strings.Contains(output, control) {
				t.Errorf("output carries the raw control character %q:\n%q", control, output)
			}
		}
	}
	if _, err := os.Lstat(filepath.Join(root, directory)); err != nil {
		t.Errorf("the workspace changed: %v", err)
	}
}

// TestC1ControlInAnImportPathIsEscaped covers the eight-bit controls: U+009B is
// a control character a terminal may honour, and it is escaped like any other.
// The path is carried by an import rather than a filename because the file
// systems this runs on refuse some control characters in a name, and report.Path
// covers the filename spelling separately.
func TestC1ControlInAnImportPathIsEscaped(t *testing.T) {
	source := "package demo\n\nimport \"eg.io/\u009bpath\"\n\n// Print reports a value.\nfunc Print(v int) {\n\t_ = v\n}\n"
	workspace(t, map[string]string{"demo.go": source})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	// U+009B is encoded as the two bytes C2 9B, and each byte is spelled out.
	if !strings.Contains(stdout, `imports were not loaded: eg.io/\xc2\x9bpath`) {
		t.Errorf("stdout does not spell the C1 control out:\n%s", stdout)
	}
	for _, output := range []string{stdout, stderr} {
		if strings.Contains(output, "\u009b") {
			t.Errorf("output carries the raw C1 control character:\n%q", output)
		}
	}
}

// TestHostileImportPathIsEscaped covers an import path that carries a control
// character. The path is source text, and it is printed as a limitation of the
// file rather than only in a header, so it is escaped where it is reported.
func TestHostileImportPathIsEscaped(t *testing.T) {
	source := `package demo

import "eg.io/\x1b[31mimport"

// Print reports a value.
func Print(v int) {
	_ = v
}
`
	workspace(t, map[string]string{"demo.go": source})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if !strings.Contains(stdout, `imports were not loaded: eg.io/\x1b[31mimport`) {
		t.Errorf("stdout does not report the import path escaped:\n%s", stdout)
	}
	for _, output := range []string{stdout, stderr} {
		if strings.Contains(output, "\x1b") {
			t.Errorf("output carries the raw escape character:\n%q", output)
		}
	}
}

// TestFailureDetailsAreEscaped covers the failure paths, including the ones that
// happen while loading: a loader, parser, or analyzer error can quote a path or
// source text, and it reaches the stream escaped rather than as a control.
func TestFailureDetailsAreEscaped(t *testing.T) {
	got := detail("cannot read /base/odd\x07name/esc\x1b[31m.go: permission denied")
	if strings.ContainsAny(got, "\x07\x1b") {
		t.Errorf("the failure detail carries a raw control character: %q", got)
	}
	if !strings.Contains(got, `odd\x07name/esc\x1b[31m.go`) {
		t.Errorf("the failure detail does not spell the control characters out: %q", got)
	}
}

func TestUnimplementedCommandsStayUnknown(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mixed})
	// No command in this repository evaluates a budget other than the constant
	// time one, and no command compares a revision against an earlier one, so
	// neither is silently accepted as a target or a flag.
	for _, args := range [][]string{
		{"budget", "demo.go"},
		{"regressions", "demo.go"},
		{"check", "--max-time=Θ(n)", "demo.go"},
	} {
		stdout, stderr, code := execute(t, args...)
		if code != exitFailure {
			t.Errorf("%v: exit code = %d, want %d", args, code, exitFailure)
		}
		if stdout != "" {
			t.Errorf("%v: stdout = %q, want empty", args, stdout)
		}
		if !strings.Contains(stderr, "unknown command") && !strings.Contains(stderr, "unsupported time budget") {
			t.Errorf("%v: stderr = %q, want an unknown command or an unsupported budget", args, stderr)
		}
	}
}

// loopTripFixture is the canonical shape the loop rule proves, plus one loop the
// rule refuses. Every position below is resolved against this fixture rather than
// hard-coded, so an expectation names the construct it is about.
const loopTripFixture = `package demo

// Sum adds a slice.
func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}

// Guarded stops early, so its body count is not established.
func Guarded(values []int) int {
	total := 0
	for _, v := range values {
		if v == 0 {
			continue
		}
		total += v
	}
	return total
}
`

// TestExplainReportsABodyCountForASupportedLoop covers the CLI presentation of the
// loop frequency, on a disposable file in a temporary workspace.
//
// Reasoning: the count is stated at the range statement it belongs to, in the
// parameter's own name, and scoped to one entry into that loop. It says what n is
// and what an empty slice gives, because a bare "n body executions per values"
// reads as a cost claim. The count and the bound are separate facts and both are
// reported here: the loop's own line carries the Θ(1 + n) the rules established for
// it, and the size line under it names the parameter that n is the length of, so
// neither fact is left to be recovered from the other.
func TestExplainReportsABodyCountForASupportedLoop(t *testing.T) {
	workspace(t, map[string]string{"demo.go": loopTripFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	counted := "body entries: exactly n per entry into this loop, where n = len(values) is the length " +
		"the slice held at range entry, and a nil or empty slice gives zero"
	if !strings.Contains(flat, counted) {
		t.Errorf("stdout does not state the count %q:\n%s", counted, stdout)
	}
	// The count sits under the range statement it was established for, and nowhere
	// else. A range statement is reported as the statement it is, so the entry
	// names that kind and the loop's own position.
	countedLine := fmt.Sprintf("statement, line %d:2: Θ(1 + n)",
		lineOf(t, loopTripFixture, "for _, v := range values {"))
	if !strings.Contains(stdout, countedLine) {
		t.Errorf("stdout does not report the loop at its physical position:\n%s", stdout)
	}
	if count := strings.Count(stdout, "body entries:"); count != 1 {
		t.Errorf("the count is stated %d times, want once:\n%s", count, stdout)
	}
	if index := strings.Index(stdout, countedLine); index < 0 || !strings.Contains(stdout[index:], "body entries:") {
		t.Errorf("the count is not stated under its own loop:\n%s", stdout)
	}
	// The loop's bound and its size are both stated where the loop is reported, and
	// the size names the parameter rather than leaving the letter to be resolved.
	if !strings.Contains(flat, "size: n = len(values), measured over one execution of the target") {
		t.Errorf("the loop does not state the size its bound grows in:\n%s", stdout)
	}
	// The count is not a bound, and the loop's own report says so: no Θ(n) appears
	// anywhere in the section the count belongs to. The one Θ(n) the report does hold
	// is the cumulative work of the body statement, which is a claim about a different
	// target and is checked on its own below.
	loopReport := stdout[strings.Index(stdout, countedLine):]
	if next := strings.Index(loopReport[len(countedLine):], "\n    statement, line"); next >= 0 {
		loopReport = loopReport[:len(countedLine)+next]
	}
	if strings.Contains(loopReport, "Θ(n)") || strings.Contains(loopReport, "Θ(values)") {
		t.Errorf("the count was rendered as a bound:\n%s", loopReport)
	}
	// The refused loop states no count at all, rather than a zero: it is reported
	// as unknown, and the only count in the report is the other loop's.
	guarded := fmt.Sprintf("statement, line %d:2: unknown",
		lineOf(t, loopTripFixture, "for _, v := range values {\n\t\tif v == 0 {"))
	if !strings.Contains(stdout, guarded) {
		t.Errorf("the guarded loop is not reported as unknown:\n%s", stdout)
	}
}

// TestExplainStatesABodyStatementsCumulativeWork covers the CLI presentation of the
// work one direct statement of a proved body performs over one entry into that loop.
//
// Reasoning: the report states three facts together and none of them stands for
// another — the cumulative bound, the exact number of executions one entry into the
// loop performs with the size defined at range entry, and what a zero size means, which
// is zero executions and zero work. The statement's own Θ(1) is named in the same
// breath, because the cumulative figure is that cost taken over the count and not a
// replacement for it, and the loop is named by its own physical line so the entry the
// figure is measured over is one a reader can find. Nothing in it claims anything about
// how many times the enclosing declaration reaches the loop.
func TestExplainStatesABodyStatementsCumulativeWork(t *testing.T) {
	workspace(t, map[string]string{"demo.go": loopTripFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	body := lineOf(t, loopTripFixture, "total += v")
	stated := flatten(fmt.Sprintf("cumulative work: Θ(n) over one entry into the enclosing range loop, the "+
		"range statement at line %d: this statement costs Θ(1) per execution and executes exactly n times "+
		"per entry into that loop, where n = len(values) is the length the slice held at range entry, so "+
		"at a zero size it executes zero times and performs zero cumulative work",
		lineOf(t, loopTripFixture, "for _, v := range values {")))
	if !strings.Contains(flat, stated) {
		t.Errorf("stdout does not state the cumulative work %q:\n%s", stated, stdout)
	}
	// The figure belongs to the statement it was established for and to no other:
	// exactly one in this file's whole report, under the body statement's own entry.
	if count := strings.Count(stdout, "cumulative work:"); count != 1 {
		t.Errorf("the cumulative work is stated %d times, want once:\n%s", count, stdout)
	}
	statement := fmt.Sprintf("statement, line %d:3: Θ(1)", body)
	if index := strings.Index(stdout, statement); index < 0 ||
		!strings.Contains(stdout[index:], "cumulative work:") {
		t.Errorf("the cumulative work is not stated under its own statement:\n%s", stdout)
	}
	// The guarded loop's body is not proved, so nothing in the report states work for
	// it and the summary command states none of it either.
	if strings.Contains(stdout, "len(other)") {
		t.Errorf("the report states a size the fixture does not have:\n%s", stdout)
	}
	summary, summaryErr, summaryCode := execute(t, "analyze", "demo.go")
	if summaryCode != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d (stderr %q)", summaryCode, exitSuccess, summaryErr)
	}
	if strings.Contains(summary, "cumulative work:") {
		t.Errorf("the summary reports a cumulative figure:\n%s", summary)
	}
}

// TestExplainStatesAnIntegerTraversalBodyCumulativeWork covers the CLI presentation of
// the work the one direct body statement of a proved integer traversal performs over
// one entry into that loop.
//
// Reasoning: the count is the parameter's value clamped from below at zero, so the
// sentence names the clamped definition and says what a nonpositive limit gives — zero
// executions and zero work — instead of the slice rule's length at range entry. The
// loop is named by its own physical line, the statement keeps its own Θ(1) because the
// cumulative figure is that cost taken over the count, and the figure belongs to the
// body statement alone: the loop states none, the traversal states no separate trip
// count, and the summary command states none of it either.
func TestExplainStatesAnIntegerTraversalBodyCumulativeWork(t *testing.T) {
	const src = `package demo

func Count(n int) int {
	c := 0
	for range n {
		c++
	}
	return c
}
`
	workspace(t, map[string]string{"demo.go": src})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	// The figure belongs to the body statement and to no other target: exactly once
	// in the whole report, under the body statement's own entry.
	if count := strings.Count(stdout, "cumulative work:"); count != 1 {
		t.Errorf("the cumulative work is stated %d times, want once:\n%s", count, stdout)
	}
	loop := lineOf(t, src, "for range n {")
	body := fmt.Sprintf("statement, line %d:3: Θ(1)", lineOf(t, src, "c++"))
	entry := flatten(entryOf(t, stdout, body))
	for _, phrase := range []string{
		"cumulative work: Θ(N)",
		"over one entry into the enclosing integer traversal loop",
		fmt.Sprintf("the loop statement at line %d", loop),
		"executes exactly N times per entry into that loop",
		"N = max(0, n) is the integer parameter's value clamped from below at zero",
		"at a nonpositive limit it executes zero times and performs zero cumulative work",
	} {
		if !strings.Contains(entry, phrase) {
			t.Errorf("the body entry does not state %q:\n%s", phrase, entry)
		}
	}
	// The sentence carries no slice fact, and the loop keeps its own proved bound
	// without a figure of its own: the record belongs to the body statement alone,
	// and the traversal states no separate trip count.
	if strings.Contains(entry, "slice") || strings.Contains(entry, "range entry") {
		t.Errorf("the body entry states a slice fact for an integer traversal:\n%s", entry)
	}
	loopEntry := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:2:", loop)))
	if !strings.Contains(loopEntry, "Θ(1 + N)") {
		t.Errorf("the loop lost its proved bound:\n%s", loopEntry)
	}
	if strings.Contains(loopEntry, "cumulative work:") || strings.Contains(loopEntry, "body entries:") {
		t.Errorf("the loop entry states a figure the body statement owns:\n%s", loopEntry)
	}
	// The summary command states none of it either.
	summary, summaryErr, summaryCode := execute(t, "analyze", "demo.go")
	if summaryCode != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d (stderr %q)", summaryCode, exitSuccess, summaryErr)
	}
	if strings.Contains(summary, "cumulative work:") {
		t.Errorf("the summary reports a cumulative figure:\n%s", summary)
	}
}

// TestExplainStatesAnIntegerTraversalGuardCumulativeWork covers the CLI presentation of
// the condition expression of a proved integer traversal written as a for statement.
//
// Reasoning: the guard is the one operation whose figure does not stop at a nonpositive
// limit, so its own explain line names the exact count N + 1 — evaluated once before
// every body entry and once more for the final test that fails, and once even when the
// loop makes no passes — beside the loop's own physical line and the clamped size, while
// the body statement keeps its own figure and the loop statement carries none. The count
// is the mathematical N + 1, never a machine sum, and the sentence says what a
// nonpositive limit gives rather than leaving it to be recovered from the formula.
func TestExplainStatesAnIntegerTraversalGuardCumulativeWork(t *testing.T) {
	const src = `package demo

func Count(n int) int {
	c := 0
	for i := 0; i < n; i++ {
		c++
	}
	return c
}
`
	workspace(t, map[string]string{"demo.go": src})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	// The guard and the body each carry their own figure, and nothing else does:
	// exactly two cumulative work lines in the whole report.
	if count := strings.Count(stdout, "cumulative work:"); count != 2 {
		t.Errorf("the cumulative work is stated %d times, want twice, once for the guard and once "+
			"for the body:\n%s", count, stdout)
	}
	loop := lineOf(t, src, "for i := 0; i < n; i++ {")
	guard := flatten(entryOf(t, stdout, fmt.Sprintf("expression, line %d:", loop)))
	for _, phrase := range []string{
		"cumulative work: Θ(1 + N)",
		"over one entry into the enclosing integer traversal loop",
		fmt.Sprintf("the loop statement at line %d", loop),
		"this comparison costs Θ(1) per evaluation",
		"runs exactly N + 1 times per entry into that loop",
		"including the final failed test",
		"N = max(0, n) is the integer parameter's value clamped from below at zero",
		"at a nonpositive limit the loop makes no passes and this comparison runs once",
	} {
		if !strings.Contains(guard, phrase) {
			t.Errorf("the guard entry does not state %q:\n%s", phrase, guard)
		}
	}
	// The body statement keeps its own figure, its own count and its own Θ(1).
	bodyEntry := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:3:", lineOf(t, src, "c++"))))
	for _, phrase := range []string{
		"cumulative work: Θ(N)",
		"executes exactly N times per entry into that loop",
	} {
		if !strings.Contains(bodyEntry, phrase) {
			t.Errorf("the body entry does not state %q:\n%s", phrase, bodyEntry)
		}
	}
	// The loop statement carries no figure of its own: the guard's belongs to the
	// comparison and the body's to the statement.
	loopEntry := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:", loop)))
	if strings.Contains(loopEntry, "cumulative work:") || strings.Contains(loopEntry, "body entries:") {
		t.Errorf("the loop entry states a figure the guard and the body own:\n%s", loopEntry)
	}
	// The summary command states none of it either.
	summary, summaryErr, summaryCode := execute(t, "analyze", "demo.go")
	if summaryCode != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d (stderr %q)", summaryCode, exitSuccess, summaryErr)
	}
	if strings.Contains(summary, "cumulative work:") {
		t.Errorf("the summary reports a cumulative figure:\n%s", summary)
	}
}

// countdownFixture is the descending traversal: a fresh index short-declared from the
// parameter, the positive guard, and that index's own i--.
const countdownFixture = `package demo

func Countdown(n int) int {
	c := 0
	for i := n; i > 0; i-- {
		c++
	}
	return c
}
`

// TestExplainStatesACountdownTraversalAsADescent covers the countdown form as a reader
// sees it: the same Θ(1 + N) in both scopes and the same two cumulative figures as the
// ascending form, with the loop's stated evidence describing an index that counts down
// from the limit and stops at zero.
//
// Reasoning: the pass count is max(0, n) either way, so no figure changes. Only the
// evidence is directional, and it has to say so here rather than only inside the
// analysis package: a descending loop that borrowed the ascending clause would tell a
// reader the index ends strictly below the limit, which is false of this shape.
func TestExplainStatesACountdownTraversalAsADescent(t *testing.T) {
	workspace(t, map[string]string{"demo.go": countdownFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	declaration := flatten(entryOf(t, stdout, "func Countdown,"))
	for _, want := range []string{
		"Θ(1 + N)", "N = max(0, n)", "additional space: Θ(1) per invocation",
		"output space: Θ(1) per invocation",
	} {
		if !strings.Contains(declaration, want) {
			t.Errorf("the declaration does not state %q:\n%s", want, declaration)
		}
	}
	loopHeading := fmt.Sprintf("statement, line %d:", lineOf(t, countdownFixture, "for i := n; i > 0; i-- {"))
	loop := flatten(entryOf(t, stdout, loopHeading))
	if !strings.Contains(loop, "Θ(1 + N)") {
		t.Errorf("the loop does not state Θ(1 + N):\n%s", loop)
	}
	for _, want := range []string{"counts down from the limit", "stops it at zero"} {
		if !strings.Contains(loop, want) {
			t.Errorf("the loop's stated evidence does not say %q:\n%s", want, loop)
		}
	}
	if strings.Contains(loop, "strictly below the limit") {
		t.Errorf("the descending loop states the ascending claim:\n%s", loop)
	}
	for heading, want := range map[string]string{
		fmt.Sprintf("expression, line %d:", lineOf(t, countdownFixture, "i > 0")): "cumulative work: Θ(1 + N)",
		fmt.Sprintf("statement, line %d:", lineOf(t, countdownFixture, "c++")):    "cumulative work: Θ(N)",
	} {
		entry := flatten(entryOf(t, stdout, heading))
		if !strings.Contains(entry, want) {
			t.Errorf("%s does not state %q:\n%s", heading, want, entry)
		}
	}
}

// TestExplainStatesNoCumulativeWorkForARefusedIntegerLoop covers the CLI side of a
// refusal: a loop the integer proof does not admit states no cumulative figure.
//
// Reasoning: the inclusive guard can wrap the counter, so the traversal is not proved
// and no body statement carries a record. The report keeps the loop's unknown reason
// and the statement's own Θ(1), and nothing in it states cumulative work or a trip
// count for the refused shape.
func TestExplainStatesNoCumulativeWorkForARefusedIntegerLoop(t *testing.T) {
	const src = `package demo

func SumUp(n int) int {
	steps := 0
	for steps <= n {
		steps++
	}
	return steps
}
`
	workspace(t, map[string]string{"demo.go": src})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if strings.Contains(stdout, "cumulative work:") {
		t.Errorf("the refused traversal states a cumulative figure:\n%s", stdout)
	}
	if strings.Contains(stdout, "body entries:") {
		t.Errorf("the refused traversal states a trip count:\n%s", stdout)
	}
	loop := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:2:", lineOf(t, src, "for steps <= n {"))))
	if !strings.Contains(loop, "unknown") {
		t.Errorf("the refused loop does not report unknown:\n%s", loop)
	}
	body := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:3:", lineOf(t, src, "steps++"))))
	if !strings.Contains(body, "Θ(1)") {
		t.Errorf("the refused loop's body statement lost its own Θ(1):\n%s", body)
	}
}

// TestExplainStatesTheTwoFiguresOfAConditionalIncrement covers the CLI presentation of
// the work a conditional increment states over one entry into its range.
//
// Reasoning: the block is the whole body, so its figure counts evaluations and is tight,
// and a zero size evaluates it not at all. The guarded statement runs a number of times
// the data decides, so its figure is an upper bound and its count is the span from zero
// to the size, with no exact count claimed. Each sentence is read from the one entry that
// carries it, so a figure rendered under the other target cannot satisfy either check.
// Both name the enclosing range by its own physical line, and both are stated twice and
// twice only in the report — once under the block and once under the guarded statement.
func TestExplainStatesTheTwoFiguresOfAConditionalIncrement(t *testing.T) {
	const src = `package demo

func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count++
		}
	}
	return count
}
`
	workspace(t, map[string]string{"demo.go": src})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	loop := lineOf(t, src, "for _, v := range values {")
	block := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:3:", lineOf(t, src, "if v > 0 {"))))
	want := flatten(fmt.Sprintf("cumulative work: Θ(n) over one entry into the enclosing range loop at line %d. "+
		"The condition runs exactly n times, once per element, where n = len(values) at range entry. "+
		"Empty input gives zero evaluations.", loop))
	if !strings.Contains(block, want) {
		t.Errorf("the block's entry does not state its work %q:\n%s", want, block)
	}
	guarded := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:4:", lineOf(t, src, "count++"))))
	wantGuarded := flatten(fmt.Sprintf("cumulative work: O(n) over one entry into the enclosing range loop at line %d. "+
		"The increment runs 0 to n times depending on the values, where n = len(values) at range entry. "+
		"Empty input gives zero increments.", loop))
	if !strings.Contains(guarded, wantGuarded) {
		t.Errorf("the guarded statement's entry does not state its work %q:\n%s", wantGuarded, guarded)
	}
	if count := strings.Count(stdout, "cumulative work:"); count != 2 {
		t.Errorf("cumulative work is stated %d times, want once per figure:\n%s", count, stdout)
	}
	// The upper bound belongs to a cumulative record and to no time claim, so the
	// declaration and the range both still state the proved Θ(1 + n) and nothing in
	// the report states O(n) as a bound.
	if !strings.Contains(stdout, "func CountPositive, line 3: Θ(1 + n)") {
		t.Errorf("the declaration lost its proved bound:\n%s", stdout)
	}
	summary, _, summaryCode := execute(t, "analyze", "demo.go")
	if summaryCode != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d", summaryCode, exitSuccess)
	}
	if strings.Contains(summary, "cumulative work:") || strings.Contains(summary, "O(n)") {
		t.Errorf("the summary reports a figure it does not state:\n%s", summary)
	}
	// The guard decides which elements the counter takes and not how much storage the
	// invocation sets aside, so the same declaration also proves the three measures and
	// the summary states them beside the bound.
	declaration := flatten(entryOf(t, summary, "func CountPositive,"))
	for _, measure := range []string{
		"additional space: Θ(1) per invocation",
		"output space: Θ(1) per invocation",
		"total space: Θ(1 + n) per invocation",
	} {
		if !strings.Contains(declaration, measure) {
			t.Errorf("the summary's declaration entry lacks %q:\n%s", measure, declaration)
		}
	}
	// The budget reads the declaration's own proved bound and never the cumulative
	// upper bound, which is not a time classification and cannot enter a verdict.
	checkOut, _, checkCode := execute(t, "check", "--max-time=constant", "demo.go")
	if checkCode != 2 || !strings.Contains(checkOut, "outcome: needs improvement") {
		t.Fatalf("check exit code = %d, want %d:\n%s", checkCode, 2, checkOut)
	}
	if !strings.Contains(checkOut, "func CountPositive, line 3: Θ(1 + n)") {
		t.Errorf("the budget evaluated something other than the proved bound:\n%s", checkOut)
	}
}

// TestExplainStatesTheCountInAnotherSymbolWhenTheParameterIsNamedN covers the
// dimension symbol as the CLI renders it.
//
// Reasoning: the count is stated in the size symbol n, so a parameter that is itself
// named n has to be stated in another one. `func F(n []int)` reported "exactly n ...
// where n = len(n)", which defined a letter by the very quantity the loop's body uses
// that letter for. The rendered sentence now names m in both places it speaks of the
// size, and n appears nowhere in it as a size: the parameter's own name survives only
// inside the len call, which is the one place the source's own name belongs.
func TestExplainStatesTheCountInAnotherSymbolWhenTheParameterIsNamedN(t *testing.T) {
	const src = `package demo

func F(n []int) int {
	total := 0
	for _, v := range n {
		total += v
	}
	return total
}
`
	workspace(t, map[string]string{"demo.go": src})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	stated := "body entries: exactly m per entry into this loop, where m = len(n) is the length " +
		"the slice held at range entry, and a nil or empty slice gives zero"
	if !strings.Contains(flat, stated) {
		t.Errorf("stdout does not state the count %q:\n%s", stated, stdout)
	}
	if strings.Contains(flat, "exactly n ") || strings.Contains(flat, "where n = ") {
		t.Errorf("the count is stated in the symbol the parameter already owns:\n%s", stdout)
	}
	// The parameter's own name is what the size is the length of, so it is still
	// reported as the dimension; the symbol and the name are different facts.
	if !strings.Contains(flat, "len(n)") {
		t.Errorf("the definition does not name the ranged parameter:\n%s", stdout)
	}
}

// TestAnalyzeDoesNotReportTripCounts covers the summary command's boundary: a
// frequency belongs to the detailed report, and the summary states declarations
// only.
func TestAnalyzeDoesNotReportTripCounts(t *testing.T) {
	workspace(t, map[string]string{"demo.go": loopTripFixture})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if strings.Contains(stdout, "body entries:") {
		t.Errorf("the summary reports a body count:\n%s", stdout)
	}
	if !strings.Contains(stdout, "func Sum,") {
		t.Errorf("the summary does not report the declaration:\n%s", stdout)
	}
}

// TestTripCountMutationIsRefusedWhenPromotedUnsafe covers the unsafe promotion the
// loop rule must not make.
//
// Reasoning: the same body proves a count when it only accumulates, and proves
// nothing once one statement can end the traversal. The mutated copy below adds a
// conditional to the supported fixture, so the count must disappear entirely rather
// than survive as a lower bound or as a zero. The mutation lives in this test's own
// disposable workspace; no repository file is touched.
func TestTripCountMutationIsRefusedWhenPromotedUnsafe(t *testing.T) {
	const mutation = "\t\tif v == 0 {\n\t\t\tcontinue\n\t\t}\n"
	mutated := strings.Replace(loopTripFixture, "\t\ttotal += v\n", mutation+"\t\ttotal += v\n", 1)
	if mutated == loopTripFixture {
		t.Fatal("the mutation did not apply to the fixture")
	}
	workspace(t, map[string]string{"demo.go": mutated})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if strings.Contains(stdout, "body entries:") {
		t.Errorf("a body that can end early still states a body count:\n%s", stdout)
	}
	if !strings.Contains(stdout, "GoBigO combines branch costs") {
		t.Errorf("the mutated body is not reported as unsupported:\n%s", stdout)
	}
}

// TestTripCountMutationIsLostWhenTheLoopChangesShape covers the lost count the loop
// rule must not preserve.
//
// Reasoning: changing what the loop ranges over — from the function's own slice
// parameter to a local slice of the same type — removes the evidence the count
// rests on, so the count must be lost rather than carried over from the shape it
// was established for. The mutation lives in this test's own disposable workspace.
func TestTripCountMutationIsLostWhenTheLoopChangesShape(t *testing.T) {
	const replacement = "\tlocal := values[:1]\n\tfor _, v := range local {\n"
	mutated := strings.Replace(loopTripFixture, "\tfor _, v := range values {\n", replacement, 1)
	if mutated == loopTripFixture {
		t.Fatal("the mutation did not apply to the fixture")
	}
	workspace(t, map[string]string{"demo.go": mutated})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if strings.Contains(stdout, "body entries:") {
		t.Errorf("a loop over a local still states the parameter's body count:\n%s", stdout)
	}
	if !strings.Contains(stdout, "func Sum,") {
		t.Errorf("the mutated declaration is not reported:\n%s", stdout)
	}
}

// halvingFixture holds one recognized halving loop in each canonical spelling, one
// loop in a symbol the parameter does not own, and two shapes the rule refuses.
const halvingFixture = `package demo

// Halve divides n by two while n is greater than one.
func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}

// Divide spells the same loop the long way.
func Divide(n int) int {
	for n > 1 {
		n = n / 2
	}
	return n
}

// Named shows the counts in the symbol the parameter does not own.
func Named(N int) int {
	for N > 1 {
		N /= 2
	}
	return N
}

// Counted counts something else too, so no count is established.
func Counted(n int) int {
	step := 0
	for n > 1 {
		n /= 2
		step++
	}
	return step + n
}
`

// TestExplainStatesBothHalvingCounts covers the CLI presentation of a recognized
// halving loop's two exact counts, on a disposable file in a temporary workspace.
//
// Reasoning: the two counts differ by exactly one, and that difference is the fact
// worth stating — the guard runs once before every body entry and once more when it
// fails — so both are rendered together under the loop statement they belong to.
// The size is defined beside them and says when the value it is defined over was
// taken, because a statement before the loop may already have changed the parameter.
// The counts are stated for every recognized loop, proved or not: the loop the rule
// refused states none, the three it recognized state the same two figures, and a
// logarithmic bound — where one is proved — sits on the entry line and not inside
// the counts.
func TestExplainStatesBothHalvingCounts(t *testing.T) {
	workspace(t, map[string]string{"demo.go": halvingFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	for symbol, name := range map[string]string{"N": "n", "M": "N"} {
		stated := flatten(fmt.Sprintf("halving counts: exactly ⌊log₂ %s⌋ body executions and exactly "+
			"⌊log₂ %s⌋ + 1 condition evaluations per entry into this loop, where %s = max(1, %s) is the "+
			"mathematical maximum of one and the value the integer parameter %s held at loop entry, which a "+
			"statement before the loop may already have changed, so a value at or below one enters the body "+
			"zero times and evaluates the condition once; neither count is a bound or a time claim",
			symbol, symbol, symbol, name, name))
		if !strings.Contains(flat, stated) {
			t.Errorf("stdout does not state the counts %q:\n%s", stated, stdout)
		}
	}
	if count := strings.Count(stdout, "halving counts:"); count != 3 {
		t.Errorf("the counts are stated %d times, want once per recognized loop:\n%s", count, stdout)
	}
	// Each recognized loop carries its proved logarithmic bound on its own entry, with
	// the size and the scope it is measured over beside it, and the refused loop's own
	// line stays unknown and states none of either.
	for _, anchor := range []string{"for n > 1 {", "for N > 1 {"} {
		line := lineOf(t, halvingFixture, anchor)
		loop := fmt.Sprintf("statement, line %d:2: Θ(1 + log₂ ", line)
		if !strings.Contains(stdout, loop) {
			t.Errorf("stdout does not report the loop at its physical position with a logarithmic bound:\n%s",
				stdout)
		}
		size := "N = max(1, n)"
		if anchor == "for N > 1 {" {
			size = "M = max(1, N)"
		}
		if !strings.Contains(flat, flatten(size+", measured over one execution of the target")) {
			t.Errorf("stdout does not state the loop's size and scope:\n%s", stdout)
		}
	}
	refused := fmt.Sprintf("statement, line %d:2: unknown",
		lineOf(t, halvingFixture, "\tfor n > 1 {\n\t\tn /= 2\n\t\tstep++"))
	if index := strings.Index(stdout, refused); index >= 0 &&
		strings.Contains(stdout[index:], "halving counts:") {
		t.Errorf("a loop the rule refused states counts:\n%s", stdout)
	}
	summary, summaryErr, summaryCode := execute(t, "analyze", "demo.go")
	if summaryCode != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d (stderr %q)", summaryCode, exitSuccess, summaryErr)
	}
	if strings.Contains(summary, "halving counts:") {
		t.Errorf("the summary reports halving counts:\n%s", summary)
	}
	// Each proved loop's two operations state the work they perform over one entry
	// into that loop, under the entry that operation owns and nowhere else. The growth
	// and the exact count are checked as separate facts, and each check is scoped to
	// that one entry, so a later entry of the other role cannot satisfy it.
	for _, want := range []struct {
		anchor string
		body   string
		symbol string
		name   string
	}{
		{"\tfor n > 1 {\n\t\tn /= 2", "n /= 2", "N", "n"},
		{"\tfor n > 1 {\n\t\tn = n / 2", "n = n / 2", "N", "n"},
		{"\tfor N > 1 {", "N /= 2", "M", "N"},
	} {
		loopLine := lineOf(t, halvingFixture, want.anchor)
		size := fmt.Sprintf("%s = max(1, %s) at entry", want.symbol, want.name)
		step := entryOf(t, stdout, fmt.Sprintf("statement, line %d:3:", lineOf(t, halvingFixture, want.body)))
		checks := []struct {
			entry string
			role  string
			facts []string
		}{
			{step, "the halving step", []string{
				"cumulative work: Θ(log₂ " + want.symbol + ")",
				fmt.Sprintf("at line %d", loopLine),
				size,
				"costs Θ(1) per execution",
				"runs exactly ⌊log₂ " + want.symbol + "⌋ times",
				"does no work when " + want.name + " starts at one or below",
			}},
			{entryOf(t, stdout, fmt.Sprintf("expression, line %d:6:", loopLine)), "the guard", []string{
				"cumulative work: Θ(1 + log₂ " + want.symbol + ")",
				fmt.Sprintf("at line %d", loopLine),
				size,
				"costs Θ(1) per evaluation",
				"runs exactly ⌊log₂ " + want.symbol + "⌋ + 1 times including the final failed test",
				"runs once when " + want.name + " starts at one or below",
			}},
		}
		for _, check := range checks {
			entry := flatten(check.entry)
			for _, fact := range check.facts {
				if !strings.Contains(entry, fact) {
					t.Errorf("%s's entry does not state %q:\n%s", check.role, fact, check.entry)
				}
			}
		}
	}
	if count := strings.Count(stdout, "cumulative work:"); count != 6 {
		t.Errorf("the halving children's work is stated %d times, want six:\n%s", count, stdout)
	}
	// The loop the rule refused is not proved, so its own entry and its guard's state
	// no cumulative work over one entry into it.
	for _, heading := range []string{
		fmt.Sprintf("statement, line %d:", lineOf(t, halvingFixture, "\tfor n > 1 {\n\t\tn /= 2\n\t\tstep++")),
		fmt.Sprintf("expression, line %d:6:", lineOf(t, halvingFixture, "\tfor n > 1 {\n\t\tn /= 2\n\t\tstep++")),
	} {
		if entry := entryOf(t, stdout, heading); strings.Contains(entry, "cumulative work:") {
			t.Errorf("a loop the rule refused states cumulative work for its children:\n%s", entry)
		}
	}

	// The declarations that hold nothing but a proved halving loop lift that loop's
	// bound, so a budget run over this file reports a proven exceedance and names the
	// size and the budget it exceeds. The refused loop's declaration stays
	// inconclusive, and the run is not a pass over it.
	checkOut, checkErr, checkCode := execute(t, "check", "--max-time=constant", "demo.go")
	if checkCode != checkNeedsImprovement {
		t.Errorf("check exit code = %d, want %d (stderr %q)", checkCode, checkNeedsImprovement, checkErr)
	}
	flatCheck := flatten(checkOut)
	for _, want := range []string{
		"outcome: needs improvement",
		"func Halve, line 4: Θ(1 + log₂ N)",
		"N = max(1, n), measured over one invocation of the declaration",
		"exceeds the O(1) per invocation budget selected with --max-time=constant",
		"func Counted, line 28: unknown",
	} {
		if !strings.Contains(flatCheck, flatten(want)) {
			t.Errorf("check does not state %q:\n%s", want, checkOut)
		}
	}
}

// counterFixture holds the counter form of the halving loop beside the plain one, so
// the two renderings of a proved halving loop body sit in one report.
const counterFixture = `package demo

// Count halves n and counts the halvings.
func Count(n int) int {
	step := 0
	for n > 1 {
		n /= 2
		step++
	}
	return step
}

// Halve divides n by two while n is greater than one.
func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`

// Compare the three operations of a step counter with the two operations
// of a plain halving loop. Each must have the right label and count.
func TestExplainNamesAHalvingLoopIncrementBesideItsAssignment(t *testing.T) {
	workspace(t, map[string]string{"demo.go": counterFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	lines := struct{ counterLoop, counterStep, counterHalve, legacyLoop, legacyHalve int }{
		lineOf(t, counterFixture, "\tfor n > 1 {\n\t\tn /= 2\n\t\tstep++"),
		lineOf(t, counterFixture, "step++"),
		lineOf(t, counterFixture, "n /= 2"),
		lineOf(t, counterFixture, "for n > 1 {\n\t\tn /= 2\n\t}"),
		lineOf(t, counterFixture, "n /= 2\n\t}\n\treturn n"),
	}
	for _, want := range []struct {
		entry string
		role  string
		facts []string
	}{
		{fmt.Sprintf("statement, line %d:3:", lines.counterStep), "the counter form's increment", []string{
			fmt.Sprintf("cumulative work: Θ(log₂ N) over one entry into the enclosing halving loop at line %d",
				lines.counterLoop),
			"This increment costs Θ(1) per execution and runs exactly ⌊log₂ N⌋ times",
		}},
		{fmt.Sprintf("statement, line %d:3:", lines.counterHalve), "the counter form's halving step", []string{
			fmt.Sprintf("cumulative work: Θ(log₂ N) over one entry into the enclosing halving loop at line %d",
				lines.counterLoop),
			"This assignment costs Θ(1) per execution and runs exactly ⌊log₂ N⌋ times",
		}},
		{fmt.Sprintf("expression, line %d:6:", lines.counterLoop), "the counter form's comparison", []string{
			fmt.Sprintf("cumulative work: Θ(1 + log₂ N) over one entry into the enclosing halving loop at line %d",
				lines.counterLoop),
			"This comparison costs Θ(1) per evaluation and runs exactly ⌊log₂ N⌋ + 1 times",
		}},
		{fmt.Sprintf("statement, line %d:3:", lines.legacyHalve), "the plain form's halving step", []string{
			fmt.Sprintf("cumulative work: Θ(log₂ N) over one entry into the enclosing halving loop at line %d",
				lines.legacyLoop),
			"This assignment costs Θ(1) per execution and runs exactly ⌊log₂ N⌋ times",
		}},
		{fmt.Sprintf("expression, line %d:6:", lines.legacyLoop), "the plain form's comparison", []string{
			fmt.Sprintf("cumulative work: Θ(1 + log₂ N) over one entry into the enclosing halving loop at line %d",
				lines.legacyLoop),
			"This comparison costs Θ(1) per evaluation and runs exactly ⌊log₂ N⌋ + 1 times",
		}},
	} {
		entry := flatten(entryOf(t, stdout, want.entry))
		for _, fact := range want.facts {
			if !strings.Contains(entry, fact) {
				t.Errorf("%s's entry does not state %q:\n%s", want.role, fact, entry)
			}
		}
	}
	// The two loops between them hold one increment, two assignments and two
	// comparisons, and each is named exactly once.
	flat := flatten(stdout)
	for _, want := range []struct {
		phrase string
		count  int
	}{
		{"This increment costs", 1},
		{"This assignment costs", 2},
		{"This comparison costs", 2},
	} {
		if count := strings.Count(flat, want.phrase); count != want.count {
			t.Errorf("the report names %q %d times, want %d:\n%s", want.phrase, count, want.count, stdout)
		}
	}
}

// nestedFixture is the pair of nested ranges over two independent slice parameters the
// nested counts are reasoned against.
const nestedFixture = `package demo

func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x + y
		}
	}
	return total
}
`

// TestExplainStatesTheThreeCountsOfANestedPair covers the CLI presentation of one pair of
// nested ranges, and the bounds the same proof establishes for it, its inner range and its
// declaration.
//
// Reasoning: three counts and one section, because they are three different facts about
// one entry into the outer loop, and each has to say what it counts. Entering the inner
// range and executing its body are different events, so the section separates the n inner
// entries from the m body executions per entry and the n·m in total, and names the entry
// both sizes are read at. The inner loop is named by its own physical line.
//
// The counts stay frequencies, but the same proof establishes an inclusive time over both
// lengths, so the outer range and the declaration each carry Θ(1 + n·(m + 1)) and name
// both sizes in one size field. The inner range carries the Θ(1 + m) that traversal costs
// and the count scoped per outer iteration, so each of the three states its own scope and
// none borrows another's. The bound is never the body count alone, which is what the
// assertion against Θ(n·m) holds. Each assertion reads one entry of the report, so a later
// entry of another role cannot satisfy it.
func TestExplainStatesTheThreeCountsOfANestedPair(t *testing.T) {
	workspace(t, map[string]string{"demo.go": nestedFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	outerLine := lineOf(t, nestedFixture, "for _, x := range xs {")
	innerLine := lineOf(t, nestedFixture, "for _, y := range ys {")
	outer := fmt.Sprintf("statement, line %d:2: Θ(1 + n·(m + 1))", outerLine)
	entry := flatten(entryOf(t, stdout, outer))
	if !strings.HasPrefix(entry, outer+" ") {
		t.Fatalf("stdout reports no proved entry for the outer range:\n%s", stdout)
	}
	if !strings.HasPrefix(entry, outer+" the inclusive cost per entry into the outer range") {
		t.Fatalf("the counts are not stated under the outer range:\n%s", entry)
	}
	for _, want := range []string{
		"nested counts: At outer entry n = len(xs) and m = len(ys)",
		fmt.Sprintf("inner range at line %d is entered n times per entry into this loop", innerLine),
		"Its body runs exactly m times per entry and n·m times in total",
		"empty outer slice gives zero inner entries",
		"empty inner slice gives n entries and zero body executions",
		"counts alone establish no time bound",
		"size: n = len(xs) and m = len(ys), measured over one execution of the target",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the nested entry does not state %q:\n%s", want, entry)
		}
	}
	if count := strings.Count(stdout, "nested counts:"); count != 1 {
		t.Errorf("the nested counts are stated %d times, want once:\n%s", count, stdout)
	}
	// The inner range states what the same proof establishes for it: its own Θ(1 + m)
	// and the count that proof gives it, scoped per outer iteration. The pair's record
	// stays on the outer statement alone.
	inner := fmt.Sprintf("statement, line %d:3: Θ(1 + m)", innerLine)
	innerEntry := flatten(entryOf(t, stdout, inner))
	if !strings.HasPrefix(innerEntry, inner+" the inclusive cost per outer iteration of the inner range") {
		t.Errorf("the inner range states no bound of its own:\n%s", innerEntry)
	}
	for _, want := range []string{
		"size: m = len(ys), measured over one execution of the target",
		"body entries: exactly m per outer iteration, where m = len(ys) is the length the slice held " +
			"at outer range entry, and a nil or empty slice gives zero",
	} {
		if !strings.Contains(innerEntry, want) {
			t.Errorf("the inner entry does not state %q:\n%s", want, innerEntry)
		}
	}
	if strings.Contains(innerEntry, "nested counts:") {
		t.Errorf("the inner range states the pair's counts as well:\n%s", innerEntry)
	}
	// The bound is never the body count alone. Θ(n·m) appears only as the inner body
	// statement's cumulative work, so every occurrence is a cumulative work figure and
	// no time bound or size was reduced to the product.
	flat := flatten(stdout)
	if got, want := strings.Count(flat, "Θ(n·m)"), strings.Count(flat, "cumulative work: Θ(n·m)"); got != want {
		t.Errorf("Θ(n·m) appears %d times but only %d are cumulative work, so a bound was reduced:\n%s",
			got, want, stdout)
	}
	// The declaration lifts the bound, and a budget run over it is a proven exceedance
	// that names both sizes it grows in.
	declaration := "func Pairs, line 3: Θ(1 + n·(m + 1))"
	if !strings.Contains(flatten(stdout), flatten(declaration)) {
		t.Errorf("the declaration does not lift the bound:\n%s", stdout)
	}
	summary, summaryErr, summaryCode := execute(t, "analyze", "demo.go")
	if summaryCode != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d (stderr %q)", summaryCode, exitSuccess, summaryErr)
	}
	if strings.Contains(summary, "nested counts:") {
		t.Errorf("the summary reports the counts:\n%s", summary)
	}
	if !strings.Contains(flatten(summary),
		flatten(declaration+" size: n = len(xs) and m = len(ys), measured over one invocation")) {
		t.Errorf("the summary does not state both sizes of the lifted bound:\n%s", summary)
	}
	checkOut, checkErr, checkCode := execute(t, "check", "--max-time=constant", "demo.go")
	if checkCode != checkNeedsImprovement {
		t.Errorf("check exit code = %d, want %d (stderr %q)", checkCode, checkNeedsImprovement, checkErr)
	}
	for _, want := range []string{
		flatten(declaration),
		flatten("n = len(xs) and m = len(ys), measured over one invocation of the declaration"),
		"exceeds the O(1) per invocation budget selected with --max-time=constant",
	} {
		if !strings.Contains(flatten(checkOut), want) {
			t.Errorf("check does not state %q:\n%s", want, checkOut)
		}
	}
}

// TestExplainStatesTheNestedBodyCumulativeWork covers the CLI presentation of the
// cumulative work a proved nested pair records for each direct inner body statement.
//
// Reasoning: explain names both sizes at outer entry, the exact product count, and the
// cumulative total over one entry into the outer range, and says the statement keeps its
// own Θ(1). It scopes the total to one execution of the pair and not the lifetime of the
// invocation, and it reports zero executions when either slice is empty even though the
// loops still pay setup. It never collapses the two sizes into n² and never claims the
// outer loop runs per invocation. The summary does not carry the figure.
func TestExplainStatesTheNestedBodyCumulativeWork(t *testing.T) {
	workspace(t, map[string]string{"demo.go": nestedFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	outerLine := lineOf(t, nestedFixture, "for _, x := range xs {")
	bodyLine := lineOf(t, nestedFixture, "total += x + y")
	heading := fmt.Sprintf("statement, line %d:4: Θ(1)", bodyLine)
	entry := flatten(entryOf(t, stdout, heading))
	if !strings.HasPrefix(entry, heading+" ") {
		t.Fatalf("stdout reports no entry for the inner body statement:\n%s", stdout)
	}
	for _, want := range []string{
		"cumulative work: Θ(n·m) over one entry into the outer range",
		fmt.Sprintf("one entry into the outer range at line %d", outerLine),
		"At outer entry n = len(xs) and m = len(ys).",
		"This statement runs exactly n·m times at Θ(1) per execution.",
		"If either slice is empty it runs zero times. Outer setup still applies.",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the inner body entry does not state %q:\n%s", want, entry)
		}
	}
	if count := strings.Count(stdout, "cumulative work:"); count != 1 {
		t.Errorf("the cumulative work is stated %d times, want once:\n%s", count, stdout)
	}
	if strings.Contains(entry, "n²") || strings.Contains(entry, "n·n") {
		t.Errorf("the cumulative work collapses the two sizes:\n%s", entry)
	}
	summary, _, summaryCode := execute(t, "analyze", "demo.go")
	if summaryCode != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d", summaryCode, exitSuccess)
	}
	if strings.Contains(summary, "cumulative work:") {
		t.Errorf("the summary reports a cumulative figure:\n%s", summary)
	}
}

// TestANestedPairWithAnUncostedBodyStatesNoBound covers a shape whose inclusive time is
// not established, so nothing about it becomes a bound.
//
// Reasoning: the growth follows from an established Θ(1) per inner body execution, so an
// inner body the rules classify no constant for leaves the whole pair unproved, its
// declaration unknown, and no size stated for either.
func TestANestedPairWithAnUncostedBodyStatesNoBound(t *testing.T) {
	const src = `package demo

func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += helper(x + y)
		}
	}
	return total
}

func helper(x int) int { return x }
`
	workspace(t, map[string]string{"demo.go": src})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if count := strings.Count(stdout, "nested counts:"); count != 0 {
		t.Errorf("an uncosted inner body states nested counts:\n%s", stdout)
	}
	for _, want := range []string{
		"func Pairs, line 3: unknown",
		"statement, line 5:2: unknown",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not report %q:\n%s", want, stdout)
		}
	}
}

// TestExplainStatesANestedPairInFreeSymbols covers the symbol choice as the CLI renders
// it.
//
// Reasoning: the default symbols belong to the count of a single range, so a pair whose
// two parameters are themselves named n and m has to be stated in the next two symbols
// that are free. The rendered definitions name the parameters inside the len calls, which
// is the only place a parameter's own name belongs, and no letter names two sizes.
func TestExplainStatesANestedPairInFreeSymbols(t *testing.T) {
	const src = `package demo

func Pairs(n, m []int) int {
	total := 0
	for _, x := range n {
		for _, y := range m {
			total += x + y
		}
	}
	return total
}
`
	workspace(t, map[string]string{"demo.go": src})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	entry := flatten(entryOf(t, stdout, "statement, line 5:2:"))
	for _, want := range []string{
		"is entered p times per entry into this loop",
		"Its body runs exactly q times per entry and p·q times in total",
		"At outer entry p = len(n) and q = len(m)",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the nested counts do not state %q:\n%s", want, entry)
		}
	}
	// The size line names the two parameters by their own names inside the len calls
	// and the symbols by the letters the bound is written in.
	summary := entryOf(t, stdout, "func Pairs, line 3:")
	if !strings.Contains(flatten(summary),
		flatten("size: p = len(n) and q = len(m), measured over one invocation of the declaration")) {
		t.Errorf("the size is not stated in the free symbols:\n%s", summary)
	}
}

// exemptNestedPair is the canonical pair excluded whole by a directive in its doc group.
const exemptNestedPair = `package demo

//gobigo:skip-check the pair traversal is required by an external format
// Pairs sums every pair of two slices.
func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x + y
		}
	}
	return total
}
`

// TestAWholeSkipIgnoresAProvedNestedPairBound covers the directive's precedence over the
// bound the nested proof establishes: the declaration is excluded as a unit with its
// identity, its location, and its reason, and the proved bound decides nothing while it is
// excluded. Exemptions keep their meaning across the new class, so nothing is decided for
// a selection with nothing else in it.
func TestAWholeSkipIgnoresAProvedNestedPairBound(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": exemptNestedPair})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat := flatten(stdout)
	excluded := "demo.go: func Pairs, line " + strconv.Itoa(lineOf(t, exemptNestedPair, "func Pairs")) +
		": excluded by directive, line " + strconv.Itoa(lineOf(t, exemptNestedPair, "//gobigo:skip-check")) +
		": the pair traversal is required by an external format"
	for _, want := range []string{
		excluded,
		"evaluated 0 declarations: 0 within, 0 over, 0 inconclusive",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(flat, "Θ(1 + n·(m + 1))") || strings.Contains(flat, "needs improvement") {
		t.Errorf("an excluded nested declaration was decided:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}
