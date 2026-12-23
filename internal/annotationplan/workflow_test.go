package annotationplan_test

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/annotationplan"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/workflow"
)

// These tests drive the mapping through the real lifecycle: analysis produces the
// requests, the annotate engine places them, the workflow publishes them over a
// physical file, and stripping the result restores the original bytes. Every
// expected byte string is written out independently of the implementation, so a
// transformation this package invented fails here rather than passing because two
// packages agreed with each other.
//
// The complexity values are the analysis's own, reasoned by hand from the cost
// model internal/analysis documents. Nothing here classifies anything.

// addFixture is the representative source: one straight-line function over supported
// scalar operations. It is gofmt-clean, so a run over it is not refused for
// formatting.
const addFixture = "package demo\n" +
	"\n" +
	"// Add sums two counts.\n" +
	"func Add(a, b int) int {\n" +
	"\ttotal := a + b\n" +
	"\treturn total\n" +
	"}\n"

// addSummary and addStatements are addFixture after one published run at each level.
// Both are written out literally: the summary block above the documented
// declaration, the compact lines inside the body, and nothing else changed. Add is a
// proved scalar function, so its summary also carries the two storage measures.
const addSummary = "package demo\n" +
	"\n" +
	"// gobigo:begin\n" +
	"// gobigo| Function: Add\n" +
	"// gobigo| Time: Θ(1)\n" +
	"// gobigo| Additional space: Θ(1)\n" +
	"// gobigo| Output space: Θ(1)\n" +
	"// gobigo:end:sep\n" +
	"\n" +
	"// Add sums two counts.\n" +
	"func Add(a, b int) int {\n" +
	"\ttotal := a + b\n" +
	"\treturn total\n" +
	"}\n"

const addStatements = "package demo\n" +
	"\n" +
	"// gobigo:begin\n" +
	"// gobigo| Function: Add\n" +
	"// gobigo| Time: Θ(1)\n" +
	"// gobigo| Additional space: Θ(1)\n" +
	"// gobigo| Output space: Θ(1)\n" +
	"// gobigo:end:sep\n" +
	"\n" +
	"// Add sums two counts.\n" +
	"func Add(a, b int) int {\n" +
	"\t// gobigo Time: Θ(1)\n" +
	"\ttotal := a + b\n" +
	"\t// gobigo Time: Θ(1)\n" +
	"\treturn total\n" +
	"}\n"

// closureFixture holds every construct the mapping treats differently in one file:
// an import, a top-level type declaration, a function literal, and expressions
// inside statements. It exists so the exclusions are exercised rather than assumed.
const closureFixture = "package demo\n" +
	"\n" +
	"import \"strings\"\n" +
	"\n" +
	"type Counter struct{ total int }\n" +
	"\n" +
	"// Shape counts the words in s.\n" +
	"func Shape(s string) int {\n" +
	"\twords := strings.Fields(s)\n" +
	"\tn := len(words)\n" +
	"\tdouble := func(x int) int { return x * 2 }\n" +
	"\treturn double(n)\n" +
	"}\n"

// physicalDir returns a physical temporary root for a test. t.TempDir() can name
// the root through an operating-system alias — /tmp is a symbolic link to
// /private/tmp on macOS — while selection resolves physical paths, so normalizing
// once keeps the paths a test writes and the paths a run reports the same strings.
func physicalDir(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve the temporary root: %v", err)
	}
	return root
}

// put writes one file under dir with exactly src and returns its path.
func put(t *testing.T, dir, name, src string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

// get returns a file's exact bytes.
func get(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- reading the fixture the test created is the point.
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// runAnnotate runs the workflow over one file at a detail level and requires the
// run itself to be usable. A per-file failure is left for the caller to inspect.
func runAnnotate(t *testing.T, dir, name string, detail annotationplan.Detail, dryRun bool) workflow.Report {
	t.Helper()
	provider := providerFor(t, detail)
	report, err := workflow.Annotate(dir, []string{name}, dryRun, provider)
	if err != nil {
		t.Fatalf("Annotate(%q): %v", detail, err)
	}
	return report
}

// TestPublishThenStripRestoresTheOriginal is the round trip read through the real
// lifecycle: a published annotation run writes the annotated bytes, and stripping
// the result restores the original exactly.
//
// Reasoning: the mapping requests a separated summary block above the documented
// declaration and a compact line above each of the two statements. The summary goes
// above the whole documentation group, so the comment stays attached to the function
// it documents, and the blank line after the separator keeps gofmt from re-separating
// the group.
func TestPublishThenStripRestoresTheOriginal(t *testing.T) {
	dir := physicalDir(t)
	path := put(t, dir, "demo.go", addFixture)

	report := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	requireClean(t, report)
	if !report.Files[0].Changed {
		t.Fatal("Changed = false on a real run, want true")
	}
	if report.Files[0].Diff != nil {
		t.Error("Diff is set on a real run, want nil")
	}
	if got := get(t, path); got != addStatements {
		t.Errorf("published bytes =\n%q\nwant\n%q", got, addStatements)
	}

	stripped, err := workflow.Strip(dir, []string{"demo.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if !stripped.Files[0].Changed {
		t.Error("Changed = false on strip, want true")
	}
	if got := get(t, path); got != addFixture {
		t.Errorf("round trip =\n%q\nwant\n%q", got, addFixture)
	}
}

// TestRefreshUpgradesATimeOnlySummary covers the migration of a file annotated before
// the storage measures existed: a refresh replaces the time-only summary with the one
// the current analysis produces, a second run changes nothing, and stripping the
// result restores the original bytes.
//
// Reasoning: the refresh lifecycle removes the annotations a file already holds before
// it places the provider's requests, so an old block is rewritten rather than appended
// to. The old block is the published time-only form of addFixture, written out here
// literally so the expectation does not depend on what this revision emits.
func TestRefreshUpgradesATimeOnlySummary(t *testing.T) {
	const timeOnly = "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: Add\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"// Add sums two counts.\n" +
		"func Add(a, b int) int {\n" +
		"\t// gobigo Time: Θ(1)\n" +
		"\ttotal := a + b\n" +
		"\t// gobigo Time: Θ(1)\n" +
		"\treturn total\n" +
		"}\n"

	dir := physicalDir(t)
	path := put(t, dir, "demo.go", timeOnly)

	report := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	requireClean(t, report)
	if !report.Files[0].Changed {
		t.Fatal("Changed = false on the first refresh, want true")
	}
	if got := get(t, path); got != addStatements {
		t.Errorf("the refreshed file =\n%q\nwant\n%q", got, addStatements)
	}
	for _, stale := range []string{"Additional space", "Output space"} {
		if count := strings.Count(get(t, path), stale); count != 1 {
			t.Errorf("%q appears %d times after one refresh, want once", stale, count)
		}
	}

	again := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	requireClean(t, again)
	if again.Files[0].Changed {
		t.Error("Changed = true on the repeat refresh, want the run to be a no-op")
	}
	if got := get(t, path); got != addStatements {
		t.Errorf("the repeat refresh changed the file to\n%q", got)
	}

	stripped, err := workflow.Strip(dir, []string{"demo.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if got := get(t, path); got != addFixture {
		t.Errorf("round trip =\n%q\nwant\n%q", got, addFixture)
	}
}

// TestDryRunPreviewsWithoutWriting covers the dry-run half of the publication gate:
// the planned change is reported as a diff and no byte of the file is touched.
func TestDryRunPreviewsWithoutWriting(t *testing.T) {
	dir := physicalDir(t)
	path := put(t, dir, "demo.go", addFixture)

	report := runAnnotate(t, dir, "demo.go", annotationplan.Statements, true)
	requireClean(t, report)
	file := report.Files[0]
	if !file.Changed {
		t.Fatal("Changed = false in a dry run, want true")
	}
	if got := get(t, path); got != addFixture {
		t.Errorf("a dry run wrote bytes:\n%q", got)
	}
	// The diff carries the annotations the mapping requested, and nothing else.
	for _, want := range []string{
		"+// gobigo:begin",
		"+// gobigo| Function: Add",
		"+// gobigo| Time: Θ(1)",
		"+// gobigo:end:sep",
		"+\t// gobigo Time: Θ(1)",
	} {
		if !bytes.Contains(file.Diff, []byte(want)) {
			t.Errorf("the diff does not carry %q:\n%s", want, file.Diff)
		}
	}
	if lines := strings.Count(string(file.Diff), "\n"); lines == 0 {
		t.Error("the diff is empty")
	}
}

// TestDetailLevelTransitionsReplaceTheAnnotationSet covers what a level change owes
// the reader: the wider level adds targets, and narrowing back removes exactly the
// ones the wider level added, leaving the file byte-identical to the narrower plan.
//
// Reasoning: the refresh lifecycle removes the annotations a file carries before the
// provider's requests are placed, so a transition is a replacement and never an
// accumulation. The third run reproduces the first run's bytes exactly, which is what
// makes the cycle deterministic rather than merely stable.
func TestDetailLevelTransitionsReplaceTheAnnotationSet(t *testing.T) {
	dir := physicalDir(t)
	path := put(t, dir, "demo.go", addFixture)

	first := runAnnotate(t, dir, "demo.go", annotationplan.Summary, false)
	requireClean(t, first)
	if got := get(t, path); got != addSummary {
		t.Fatalf("the summary run published:\n%q\nwant\n%q", got, addSummary)
	}

	wider := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	requireClean(t, wider)
	if got := get(t, path); got != addStatements {
		t.Fatalf("widening to statements published:\n%q\nwant\n%q", got, addStatements)
	}
	if count := strings.Count(get(t, path), "// gobigo:begin"); count != 1 {
		t.Errorf("gobigo:begin appears %d times, want exactly one declaration block", count)
	}

	narrower := runAnnotate(t, dir, "demo.go", annotationplan.Summary, false)
	requireClean(t, narrower)
	if got := get(t, path); got != addSummary {
		t.Errorf("narrowing back to summary published:\n%q\nwant\n%q", got, addSummary)
	}
}

// TestDefaultLevelIsTheExplicitOne covers the default: an empty detail level and the
// explicit statements level produce the same published bytes, so a caller that names
// no level gets the documented default rather than a narrower plan.
func TestDefaultLevelIsTheExplicitOne(t *testing.T) {
	dir := physicalDir(t)
	empty := put(t, dir, "empty.go", addFixture)
	explicit := put(t, dir, "explicit.go", addFixture)

	for _, run := range []struct {
		name   string
		path   string
		detail annotationplan.Detail
	}{
		{"empty", empty, ""},
		{"explicit", explicit, annotationplan.Statements},
	} {
		provider := providerFor(t, run.detail)
		report, err := workflow.Annotate(dir, []string{filepath.Base(run.path)}, false, provider)
		if err != nil {
			t.Fatalf("%s: Annotate: %v", run.name, err)
		}
		requireClean(t, report)
		if got := get(t, run.path); got != addStatements {
			t.Errorf("%s level published:\n%q\nwant\n%q", run.name, got, addStatements)
		}
	}
}

// TestRefreshReplacesAStaleAnnotation is the refresh lifecycle read through the
// mapping: an edit that changes a function's cost replaces the annotation the file
// already carries, and the run after that writes nothing.
//
// Reasoning: adding a loop makes the function's inclusive cost unknown, because a
// loop's trip count depends on a bound this analysis does not evaluate. The replaced
// annotation must say so and must not keep the constant the function used to have —
// and it must be the only annotation the file holds, not one added beside the old.
func TestRefreshReplacesAStaleAnnotation(t *testing.T) {
	dir := physicalDir(t)
	path := put(t, dir, "demo.go", addFixture)
	if report := runAnnotate(t, dir, "demo.go", annotationplan.Summary, false); report.Failed() {
		t.Fatalf("the first run failed: %v", report.Files[0].Err)
	}

	edited := strings.Replace(addFixture,
		"\ttotal := a + b\n",
		"\ttotal := a + b\n\tfor i := 0; i < b; i++ {\n\t\ttotal += i\n\t}\n", 1)
	if !strings.Contains(edited, "for i := 0") {
		t.Fatal("the fixture edit did not apply")
	}
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatalf("write the edit: %v", err)
	}

	want := "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: Add\n" +
		"// gobigo| Time: unknown (Add is not a supported constant-time function: the analysis could not\n" +
		"// gobigo+ prove this loop's total cost from its control flow and body)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"// Add sums two counts.\n" +
		"func Add(a, b int) int {\n" +
		"\ttotal := a + b\n" +
		"\tfor i := 0; i < b; i++ {\n" +
		"\t\ttotal += i\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	refreshed := runAnnotate(t, dir, "demo.go", annotationplan.Summary, false)
	requireClean(t, refreshed)
	if !refreshed.Files[0].Changed {
		t.Error("Changed = false on the refresh, want true")
	}
	if got := get(t, path); got != want {
		t.Errorf("refreshed bytes =\n%q\nwant\n%q", got, want)
	}
	if count := strings.Count(get(t, path), "gobigo:begin"); count != 1 {
		t.Errorf("gobigo:begin appears %d times, want exactly one annotation unit", count)
	}
	if strings.Contains(get(t, path), "Θ(1)") {
		t.Error("the refreshed file still claims the constant the edit removed")
	}

	again := runAnnotate(t, dir, "demo.go", annotationplan.Summary, false)
	requireClean(t, again)
	if again.Files[0].Changed {
		t.Error("Changed = true on the run after the refresh, want false")
	}
}

// TestSecondAnnotateChangesNothing is determinism and duplicate collapse read
// together: the second run plans no change, so the file keeps its bytes and its
// modification time, and no annotation is added beside the ones it already holds.
func TestSecondAnnotateChangesNothing(t *testing.T) {
	dir := physicalDir(t)
	path := put(t, dir, "demo.go", addFixture)
	if report := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false); report.Failed() {
		t.Fatalf("the first run failed: %v", report.Files[0].Err)
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	published := get(t, path)
	markers := strings.Count(published, "gobigo")

	second := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	requireClean(t, second)
	file := second.Files[0]
	if file.Changed {
		t.Error("Changed = true on the second run, want false")
	}
	if file.Diff != nil || file.Reason != "" {
		t.Errorf("Diff = %q, Reason = %q, want both empty", file.Diff, file.Reason)
	}
	if got := get(t, path); got != published {
		t.Error("the second run rewrote the file")
	}
	// Duplicate collapse read from the bytes: the marker count is the count the first
	// run left, so no annotation was added beside the ones already there.
	if got := strings.Count(get(t, path), "gobigo"); got != markers {
		t.Errorf("the marker count is %d, want the %d the first run left", got, markers)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if !os.SameFile(first, after) || !after.ModTime().Equal(first.ModTime()) {
		t.Error("the second run touched the file it did not change")
	}
}

// TestAnnotatedOutputStaysGofmtStable covers the formatting guarantee over source
// that was already formatted: the annotations this mapping requests are placed where
// gofmt leaves them alone, so the published file is its own formatted form and a
// second run has nothing to do.
func TestAnnotatedOutputStaysGofmtStable(t *testing.T) {
	if formatted, err := format.Source([]byte(addFixture)); err != nil || string(formatted) != addFixture {
		t.Fatalf("the fixture is not gofmt-clean, so this test proves nothing:\n%q\n%v", formatted, err)
	}

	dir := physicalDir(t)
	path := put(t, dir, "demo.go", addFixture)
	report := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	requireClean(t, report)

	published := get(t, path)
	formatted, err := format.Source([]byte(published))
	if err != nil {
		t.Fatalf("gofmt the published file: %v\n%s", err, published)
	}
	if string(formatted) != published {
		t.Errorf("the published file is not gofmt-stable:\n%s\ngofmt would rewrite it as:\n%s",
			published, formatted)
	}
}

// TestUnsafePlacementIsSkippedNotSuppressed covers the rule that placement safety is
// the planner's decision and its skips are reported: two statements sharing one
// physical line cannot each host an annotation, so both requests are skipped with the
// planner's own reason while the declaration summary still applies.
//
// The run stays clean. A skip is a deliberate safety outcome, not a failure, and this
// package must not swallow it or turn it into one.
func TestUnsafePlacementIsSkippedNotSuppressed(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"func Add(a, b int) int {\n" +
		"\ttotal := a + b; return total\n" +
		"}\n"

	dir := physicalDir(t)
	path := put(t, dir, "demo.go", src)
	report := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	if report.Failed() {
		t.Fatalf("Failed() = true on a run whose only outcome is a placement skip: %v",
			report.Files[0].Err)
	}

	// Both statements on the shared line are requested and both are declined, each
	// with its own reason. Suppressing either would hide a placement the reader needs
	// to know about.
	skips := report.Files[0].Skips
	if len(skips) != 2 {
		t.Fatalf("the run reported %d skips, want 2:\n%s", len(skips), describeSkips(skips))
	}
	for _, skip := range skips {
		if skip.Line != 4 {
			t.Errorf("a skip names line %d, want line 4, the line both statements share", skip.Line)
		}
		if skip.Reason == "" {
			t.Error("a skip carries no reason")
		}
	}

	// The declaration summary is still placed: a declined statement does not cancel
	// the requests that resolved.
	want := "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: Add\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo| Additional space: Θ(1)\n" +
		"// gobigo| Output space: Θ(1)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"func Add(a, b int) int {\n" +
		"\ttotal := a + b; return total\n" +
		"}\n"
	if got := get(t, path); got != want {
		t.Errorf("published bytes =\n%q\nwant\n%q", got, want)
	}
}

// TestUnicodeAndCrlfSurviveTheRoundTrip covers the two encodings a real file brings:
// a source file whose comments carry non-ASCII text, and one whose lines end with
// CRLF. Both must annotate, strip, and restore exactly, with the inserted lines
// taking the file's own line ending.
func TestUnicodeAndCrlfSurviveTheRoundTrip(t *testing.T) {
	const unicode = "package demo\n" +
		"\n" +
		"// Höser sums two counts — naïve.\n" +
		"func Add(a, b int) int {\n" +
		"\ttotal := a + b // café\n" +
		"\treturn total\n" +
		"}\n"

	const crlf = "package demo\r\n" +
		"\r\n" +
		"// Add sums two counts.\r\n" +
		"func Add(a, b int) int {\r\n" +
		"\ttotal := a + b\r\n" +
		"\treturn total\r\n" +
		"}\r\n"

	t.Run("unicode", func(t *testing.T) {
		dir := physicalDir(t)
		path := put(t, dir, "unicode.go", unicode)
		report := runAnnotate(t, dir, "unicode.go", annotationplan.Statements, false)
		requireClean(t, report)

		published := get(t, path)
		for _, want := range []string{"// Höser sums two counts — naïve.", "// café"} {
			if !strings.Contains(published, want) {
				t.Errorf("the published file lost %q:\n%s", want, published)
			}
		}
		if !strings.Contains(published, "// gobigo| Function: Add") {
			t.Errorf("the annotation was not inserted:\n%s", published)
		}
		if _, err := workflow.Strip(dir, []string{"unicode.go"}, false); err != nil {
			t.Fatalf("Strip: %v", err)
		}
		if got := get(t, path); got != unicode {
			t.Errorf("the round trip changed the file:\n%q\nwant\n%q", got, unicode)
		}
	})

	t.Run("crlf", func(t *testing.T) {
		dir := physicalDir(t)
		path := put(t, dir, "crlf.go", crlf)
		report := runAnnotate(t, dir, "crlf.go", annotationplan.Statements, false)
		requireClean(t, report)

		published := get(t, path)
		if strings.Contains(published, "\n\n") {
			t.Errorf("the published file mixes line endings:\n%q", published)
		}
		for _, want := range []string{
			"// gobigo:begin\r\n",
			"// gobigo| Function: Add\r\n",
			"// gobigo| Time: Θ(1)\r\n",
			"// gobigo:end:sep\r\n",
			"\t// gobigo Time: Θ(1)\r\n",
		} {
			if !strings.Contains(published, want) {
				t.Errorf("the published file does not carry %q:\n%q", want, published)
			}
		}
		if _, err := workflow.Strip(dir, []string{"crlf.go"}, false); err != nil {
			t.Fatalf("Strip: %v", err)
		}
		if got := get(t, path); got != crlf {
			t.Errorf("the round trip changed the file:\n%q\nwant\n%q", got, crlf)
		}
	})
}

// TestSyntaxErrorFailsTheRunAndChangesNothing covers the fail-closed boundary at the
// workflow: a file that does not parse completely is refused, and the bytes on disk —
// including any annotations it already carries — are left exactly as they were.
//
// Reasoning: a request built from a parser-recovered tree could target a construct
// that is not there, so the run refuses instead of guessing. Crucially the refusal is
// not an empty request set: an empty set would drive the refresh lifecycle to remove
// the annotations the file holds.
func TestSyntaxErrorFailsTheRunAndChangesNothing(t *testing.T) {
	const broken = "package demo\n" +
		"\n" +
		"func Add(a, b int) int {\n" +
		"\ttotal := a +\n" +
		"\treturn total\n" +
		"}\n"

	dir := physicalDir(t)
	path := put(t, dir, "demo.go", broken)
	report := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	if !report.Failed() {
		t.Fatal("Failed() = false on a file that does not parse, want true")
	}
	file := report.Files[0]
	if file.Err == nil {
		t.Error("Err is nil, want the parse failure")
	}
	if file.Changed {
		t.Error("Changed = true on a refused file, want false")
	}
	if got := get(t, path); got != broken {
		t.Errorf("a refused run changed the file:\n%q\nwant\n%q", got, broken)
	}

	// The mapping itself refuses the incomplete discovery result rather than mapping
	// what the parser recovered.
	incomplete := loadIncomplete(t, "broken.go", broken)
	if incomplete.Complete {
		t.Fatal("the fixture parsed completely, so this case is untested")
	}
	result, err := annotationplan.Plan(incomplete, annotationplan.Statements)
	if err == nil {
		t.Fatalf("Plan over an incomplete result succeeded with %d requests, want an error",
			len(result.Requests))
	}
	if len(result.Requests) != 0 || len(result.Report.Results) != 0 {
		t.Errorf("Plan returned %d requests and %d results, want none",
			len(result.Requests), len(result.Report.Results))
	}
	if !strings.Contains(err.Error(), "parse") {
		t.Errorf("the error %q does not say what was wrong", err)
	}
}

// TestProviderCallbackIsStatelessAndScoped covers the two properties the workflow
// relies on in the callback Provider returns: it captures nothing but the level, so
// two files analyzed through one callback each get requests targeting their own
// nodes, and it analyzes only the snapshot it is handed.
func TestProviderCallbackIsStatelessAndScoped(t *testing.T) {
	const first = "package demo\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"
	const second = "package demo\n\nfunc Join(parts []string) string {\n\treturn \"\" + parts[0]\n}\n"

	dir := physicalDir(t)
	firstPath := put(t, dir, "first.go", first)
	secondPath := put(t, dir, "second.go", second)

	provider := providerFor(t, annotationplan.Summary)

	firstFile := discover(t, firstPath)
	firstRequests, err := provider(firstFile)
	if err != nil {
		t.Fatalf("the first call failed: %v", err)
	}
	secondFile := discover(t, secondPath)
	secondRequests, err := provider(secondFile)
	if err != nil {
		t.Fatalf("the second call failed: %v", err)
	}

	if len(firstRequests) != 1 || len(secondRequests) != 1 {
		t.Fatalf("the callback returned %d and %d requests, want one each",
			len(firstRequests), len(secondRequests))
	}
	requireExactNodes(t, firstFile, firstRequests)
	requireExactNodes(t, secondFile, secondRequests)

	// The second call's target is not the first call's: a callback that retained the
	// first file would report it here.
	if firstRequests[0].Target == secondRequests[0].Target {
		t.Error("both calls returned the same target node, so the callback retains state")
	}
	if got := nameOf(t, firstRequests[0]); got != "Add" {
		t.Errorf("the first call requested %q, want Add", got)
	}
	if got := nameOf(t, secondRequests[0]); got != "Join" {
		t.Errorf("the second call requested %q, want Join", got)
	}
}

// TestAnalysisFailureIsNeverAnEmptySuccess covers the honesty rule at the callback:
// a file that cannot be analyzed makes the callback fail, and never returns an empty
// request set, because an empty set asks the refresh lifecycle to remove the
// annotations the file already holds.
func TestAnalysisFailureIsNeverAnEmptySuccess(t *testing.T) {
	provider := providerFor(t, annotationplan.Statements)

	requests, err := provider(syntax.File{})
	if err == nil {
		t.Fatalf("the callback over an empty discovery result returned %d requests and no error, "+
			"want a failure", len(requests))
	}
	if requests != nil {
		t.Errorf("the callback returned %d requests alongside the error, want none", len(requests))
	}
}

// TestProviderValidatesBeforeAnyFileWork covers the once-only validation: a level
// that is not one of the five is refused by Provider itself, before any file is
// loaded or analyzed, and the implemented levels — including the empty default — are
// accepted.
func TestProviderValidatesBeforeAnyFileWork(t *testing.T) {
	for _, detail := range []annotationplan.Detail{"nonsense", "expression", "Educational"} {
		provider, err := annotationplan.Provider(detail)
		if err == nil {
			t.Errorf("Provider(%q) succeeded, want an error", detail)
		}
		if provider != nil {
			t.Errorf("Provider(%q) returned a callback alongside the error", detail)
		}
	}
	for _, detail := range []annotationplan.Detail{"", annotationplan.Summary,
		annotationplan.Blocks, annotationplan.Statements, annotationplan.Expressions,
		annotationplan.Educational} {
		provider, err := annotationplan.Provider(detail)
		if err != nil {
			t.Errorf("Provider(%q): %v", detail, err)
		}
		if provider == nil {
			t.Errorf("Provider(%q) returned no callback", detail)
		}
	}
}

// TestEveryResultIsEitherARequestOrInherited covers the completeness rule: every
// analysis result is either requested at this level or is one the level deliberately
// does not target, every request's target is a reported result, and no node is
// requested twice. Nothing disappears and nothing is duplicated.
func TestEveryResultIsEitherARequestOrInherited(t *testing.T) {
	_, file := load(t, "all.go", closureFixture)
	result := plan(t, file, annotationplan.Statements)

	reported := make(map[*syntax.Node]bool, len(result.Report.Results))
	for _, r := range result.Report.Results {
		reported[r.Target] = true
	}
	requested := make(map[*syntax.Node]bool, len(result.Requests))
	for i, request := range result.Requests {
		if !reported[request.Target] {
			t.Errorf("request %d (line %d) targets a node the report does not hold",
				i, request.Target.Range.Start.Line)
		}
		requested[request.Target] = true
	}

	var untargeted int
	for _, r := range result.Report.Results {
		if requested[r.Target] {
			continue
		}
		untargeted++
		// The three kinds the statements level never targets are an expression, whose
		// interior has no insertion point; a function literal, which the placement
		// rules do not accept as a target; and an import. Anything else left out would
		// be a finding the mapping dropped.
		switch node := r.Target.Node.(type) {
		case *ast.BinaryExpr, *ast.CallExpr, *ast.FuncLit:
		case *ast.GenDecl:
			if node.Tok == token.IMPORT {
				continue
			}
			t.Errorf("the top-level declaration at line %d is reported but not requested",
				r.Target.Range.Start.Line)
		default:
			t.Errorf("the %T at line %d is reported but not requested, and no rule excludes it",
				r.Target.Node, r.Target.Range.Start.Line)
		}
	}
	if untargeted == 0 {
		t.Error("every result was requested, so the fixture does not exercise the exclusions")
	}

	// One request per target: a node is never annotated twice.
	seen := make(map[*syntax.Node]int, len(result.Requests))
	for _, request := range result.Requests {
		seen[request.Target]++
	}
	for node, count := range seen {
		if count > 1 {
			t.Errorf("the node at line %d is requested %d times, want once",
				node.Range.Start.Line, count)
		}
	}
}

// requireClean fails the test unless the run reported no failure.
func requireClean(t *testing.T, report workflow.Report) {
	t.Helper()
	if report.Failed() {
		for _, file := range report.Files {
			if file.Err != nil {
				t.Fatalf("the run failed on %s: %v", file.Path, file.Err)
			}
		}
		t.Fatalf("the run failed: %v", report.Failed())
	}
}

// discover loads one physical file and requires a complete parse.
func discover(t *testing.T, path string) syntax.File {
	t.Helper()
	snapshots, err := source.Load([]string{path})
	if err != nil {
		t.Fatalf("load %s: %v", path, err)
	}
	if len(snapshots) != 1 {
		t.Fatalf("load returned %d snapshots, want 1", len(snapshots))
	}
	file := syntax.Discover(snapshots)[0]
	if !file.Complete {
		t.Fatalf("%s did not parse completely: %v", path, file.Diagnostics)
	}
	return file
}

// nameOf returns the name a request's target declares, failing the test when the
// target is not a function declaration.
func nameOf(t *testing.T, request annotate.Request) string {
	t.Helper()
	funcDecl, ok := request.Target.Node.(*ast.FuncDecl)
	if !ok {
		t.Fatalf("the target at line %d is a %T, want a function declaration",
			request.Target.Range.Start.Line, request.Target.Node)
	}
	return funcDecl.Name.Name
}

// describeSkips renders the skips a run reported for a failure message.
func describeSkips(skips []workflow.Skip) string {
	var out strings.Builder
	for _, skip := range skips {
		out.WriteString("  line " + strconv.Itoa(skip.Line) + ": " + skip.Reason + "\n")
	}
	return out.String()
}

// The previous summary had an unknown time and no storage fields.
// Refresh it once, then check a no-op repeat and byte-for-byte restoration.
func TestRefreshUpgradesTimeOnlyCloneSummary(t *testing.T) {
	const original = `package demo

// Clone copies values into a fresh slice.
func Clone(values []int) []int {
	out := make([]int, len(values))
	copy(out, values)
	return out
}
`
	const oldSummary = `// gobigo:begin
// gobigo| Function: Clone
// gobigo| Time: unknown (Clone is not a supported constant-time function: out holds storage that is
// gobigo+ not fixed-width; call to make is not a supported operation; the cost of a call belongs to
// gobigo+ its callee, which this analysis does not read; call to copy is not a supported operation;
// gobigo+ the cost of a call belongs to its callee, which this analysis does not read; and 1 more
// gobigo+ unsupported part)
// gobigo:end:sep

`
	previous := strings.Replace(original, "// Clone copies", oldSummary+"// Clone copies", 1)
	dir := physicalDir(t)
	path := put(t, dir, "clone.go", previous)

	report := runAnnotate(t, dir, "clone.go", annotationplan.Summary, false)
	requireClean(t, report)
	if !report.Files[0].Changed {
		t.Fatal("Changed = false on the first refresh, want true")
	}

	annotated := get(t, path)
	for _, label := range []string{"Input size:", "Additional space:", "Output space:", "Cumulative allocation:", "Assumptions:"} {
		if count := strings.Count(annotated, label); count != 1 {
			t.Errorf("%q appears %d times after one refresh, want once", label, count)
		}
	}

	again := runAnnotate(t, dir, "clone.go", annotationplan.Summary, false)
	requireClean(t, again)
	if again.Files[0].Changed {
		t.Error("Changed = true on the repeat refresh, want the run to be a no-op")
	}
	if got := get(t, path); got != annotated {
		t.Error("the repeat refresh changed the file")
	}

	stripped, err := workflow.Strip(dir, []string{"clone.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if got := get(t, path); got != original {
		t.Errorf("round trip =\n%q\nwant\n%q", got, original)
	}
}

// The previous recursion summary carried the bound and its size and no storage fields.
// Refresh it once, then check a no-op repeat and byte-for-byte restoration.
func TestRefreshUpgradesTimeOnlyRecursionSummary(t *testing.T) {
	const original = `package demo

// Depth counts the halvings of n down to one.
func Depth(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Depth(n/2)
}
`
	const oldSummary = `// gobigo:begin
// gobigo| Function: Depth
// gobigo| Input size: N = max(1, n)
// gobigo| Time: Θ(1 + log₂ N)
// gobigo:end:sep

`
	previous := strings.Replace(original, "// Depth counts", oldSummary+"// Depth counts", 1)
	dir := physicalDir(t)
	path := put(t, dir, "depth.go", previous)

	report := runAnnotate(t, dir, "depth.go", annotationplan.Summary, false)
	requireClean(t, report)
	if !report.Files[0].Changed {
		t.Fatal("Changed = false on the first refresh, want true")
	}

	annotated := get(t, path)
	for _, label := range []string{"Input size:", "Additional space:", "Output space:", "Stack space:"} {
		if count := strings.Count(annotated, label); count != 1 {
			t.Errorf("%q appears %d times after one refresh, want once", label, count)
		}
	}
	for _, label := range []string{"Total space:", "Cumulative allocation:", "Assumptions:"} {
		if strings.Contains(annotated, label) {
			t.Errorf("the refreshed summary states %q, which no proof of this shape establishes", label)
		}
	}

	again := runAnnotate(t, dir, "depth.go", annotationplan.Summary, false)
	requireClean(t, again)
	if again.Files[0].Changed {
		t.Error("Changed = true on the repeat refresh, want the run to be a no-op")
	}
	if got := get(t, path); got != annotated {
		t.Error("the repeat refresh changed the file")
	}

	stripped, err := workflow.Strip(dir, []string{"depth.go"}, false)
	requireClean(t, stripped)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	if got := get(t, path); got != original {
		t.Errorf("round trip =\n%q\nwant\n%q", got, original)
	}
}

// The previous lifetime summary had an unknown time and no storage fields.
// Refresh it once, then check a no-op repeat and byte-for-byte restoration.
func TestRefreshUpgradesTimeOnlyLifetimeSummary(t *testing.T) {
	const original = `package demo

// Copied counts elements copied into a fresh buffer at each entry.
func Copied(rounds, values []int) int {
	total := 0
	for range rounds {
		tmp := make([]int, len(values))
		total += copy(tmp, values)
	}
	return total
}
`
	const oldSummary = `// gobigo:begin
// gobigo| Function: Copied
// gobigo| Time: unknown (Copied is not a supported constant-time function: the inclusive cost of a
// gobigo+ range loop is not composed)
// gobigo:end:sep

`
	previous := strings.Replace(original, "// Copied counts", oldSummary+"// Copied counts", 1)
	dir := physicalDir(t)
	path := put(t, dir, "lifetime.go", previous)

	report := runAnnotate(t, dir, "lifetime.go", annotationplan.Summary, false)
	requireClean(t, report)
	if !report.Files[0].Changed {
		t.Fatal("Changed = false on the first refresh, want true")
	}

	annotated := get(t, path)
	for _, label := range []string{"Input size:", "Additional space:", "Output space:", "Cumulative allocation:", "Assumptions:"} {
		if count := strings.Count(annotated, label); count != 1 {
			t.Errorf("%q appears %d times after one refresh, want once", label, count)
		}
	}

	again := runAnnotate(t, dir, "lifetime.go", annotationplan.Summary, false)
	requireClean(t, again)
	if again.Files[0].Changed {
		t.Error("Changed = true on the repeat refresh, want the run to be a no-op")
	}
	if got := get(t, path); got != annotated {
		t.Error("the repeat refresh changed the file")
	}

	stripped, err := workflow.Strip(dir, []string{"lifetime.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if got := get(t, path); got != original {
		t.Errorf("round trip =\n%q\nwant\n%q", got, original)
	}
}

// TestFirstMatchCountsStayWithTheRightStatements is the regression for counts that
// follow a first-match scan through detail transitions: each count must sit on the
// statement it describes, a downgrade must remove the match return's counts without
// leaving stale ones, and the cycle must end on the bytes it started with.
//
// Reasoning: the fixture is chosen so every count has a different home — the loop
// carries the iteration and evaluation counts, the guard carries only the guard's
// evaluations, the match return carries only its executions, and the final return is
// miss-only and carries no derived count. File-wide label counts cannot tell a
// count placed on the wrong statement from one placed correctly, so the assertions
// anchor each annotation to the exact statement line it was placed above.
func TestFirstMatchCountsStayWithTheRightStatements(t *testing.T) {
	const fixture = "package demo\r\n" +
		"\r\n" +
		"// First returns the index of target in n, or -1 when n does not hold it.\r\n" +
		"func First(n []int, target int) int {\r\n" +
		"\t// Keep the scan order stable for the caller.\r\n" +
		"\tfor i := 0; i < len(n); i++ {\r\n" +
		"\t\tif n[i] == target {\r\n" +
		"\t\t\treturn i\r\n" +
		"\t\t}\r\n" +
		"\t}\r\n" +
		"\treturn -1\r\n" +
		"}\r\n"

	dir := physicalDir(t)
	path := put(t, dir, "first.go", fixture)

	// annotationAbove returns the gobigo comment lines published directly above the
	// first line whose trimmed text is target, joined for substring checks. It fails
	// when the target line is not there, and returns the empty string when the target
	// carries no annotation, so "no annotation" stays distinguishable from "the file
	// does not hold the line at all".
	annotationAbove := func(published, target string) string {
		lines := strings.Split(published, "\r\n")
		for i, line := range lines {
			if strings.TrimSpace(line) != target {
				continue
			}
			j := i
			for j > 0 && strings.HasPrefix(strings.TrimSpace(lines[j-1]), "// gobigo") {
				j--
			}
			return strings.Join(lines[j:i], "\n")
		}
		t.Fatalf("the published file does not hold the line %q:\n%s", target, published)
		return ""
	}

	// checkCounts verifies the gobigo comment above one statement line: include
	// lists the substrings the comment must state and exclude those it must not.
	// Checking values as well as labels catches a count borrowed from a
	// neighbouring statement even when every label is present somewhere.
	checkCounts := func(published, target string, include, exclude []string) {
		got := annotationAbove(published, target)
		for _, s := range include {
			if !strings.Contains(got, s) {
				t.Errorf("the annotation above %q does not state %q:\n%s\npublished:\n%s", target, s, got, published)
			}
		}
		for _, s := range exclude {
			if strings.Contains(got, s) {
				t.Errorf("the annotation above %q states %q:\n%s\npublished:\n%s", target, s, got, published)
			}
		}
	}

	// The loop carries the trip count and its own guard evaluations, both per
	// execution, plus the shared size and assumption records. Its Evaluations is
	// the loop guard i < len(n), 1 to m + 1, distinct from the if condition
	// n[i] == target, which is evaluated once per body entry, including zero
	// times for an empty slice. Only the comparison has a cumulative bound here.
	loopTarget := "for i := 0; i < len(n); i++ {"
	guardTarget := "if n[i] == target {"
	loopInclude := []string{
		"Input size: m = len(n)",
		"Iterations: 0 if m = 0, otherwise 1 to m (per execution)",
		"Evaluations: 1 to m + 1 (per execution)",
		"Assumptions:",
	}
	loopExclude := []string{"Executions", "Cumulative"}
	guardInclude := []string{
		"Input size: m = len(n)",
		"Evaluations: 0 if m = 0, otherwise 1 to m (per execution)",
		"Cumulative time: O(m) (conditional)",
		"Assumptions:",
	}
	guardExclude := []string{"Iterations", "Executions"}
	statements := runAnnotate(t, dir, "first.go", annotationplan.Statements, false)
	requireClean(t, statements)
	published := get(t, path)
	checkCounts(published, loopTarget, loopInclude, loopExclude)
	checkCounts(published, guardTarget, guardInclude, guardExclude)
	for _, target := range []string{loopTarget, guardTarget} {
		if got := strings.Count(annotationAbove(published, target), "Assumptions:"); got != 1 {
			t.Errorf("the annotation above %q carries %d Assumptions fields, want 1:\n%s", target, got, published)
		}
	}

	// In statements mode the match return carries only its execution count, and
	// the miss-only final return may carry its own time but no derived count.
	checkCounts(published, "return i",
		[]string{"Input size: m = len(n)", "Executions: 0 if m = 0, otherwise 0 or 1 (per execution)", "Cumulative time: O(1) (conditional)", "Assumptions:"},
		[]string{"Iterations", "Evaluations"},
	)
	checkCounts(published, "return -1", nil,
		[]string{"Iterations", "Evaluations", "Executions", "Cumulative", "(per execution)"},
	)

	// Downgrading to blocks drops the match return's counts and keeps the loop and
	// the guard with the same values statements mode gave them.
	blocks := runAnnotate(t, dir, "first.go", annotationplan.Blocks, false)
	requireClean(t, blocks)
	blockPublished := get(t, path)
	if got := annotationAbove(blockPublished, "return i"); got != "" {
		t.Errorf("the downgrade left the match return annotated:\n%s\npublished:\n%s", got, blockPublished)
	}
	checkCounts(blockPublished, loopTarget, loopInclude, loopExclude)
	checkCounts(blockPublished, guardTarget, guardInclude, guardExclude)

	// The summary drops every count from the body and keeps only the declaration
	// block above the documented declaration.
	summary := runAnnotate(t, dir, "first.go", annotationplan.Summary, false)
	requireClean(t, summary)
	summaryPublished := get(t, path)
	for _, count := range []string{"Iterations", "Evaluations", "Executions", "(per execution)", "Cumulative"} {
		if strings.Contains(summaryPublished, count) {
			t.Errorf("the summary still carries %q:\n%s", count, summaryPublished)
		}
	}
	for _, label := range []string{"Time (best)", "Time (worst)"} {
		if !strings.Contains(summaryPublished, label) {
			t.Errorf("the summary dropped %q:\n%s", label, summaryPublished)
		}
	}
	if !strings.Contains(summaryPublished, "// gobigo:begin") {
		t.Errorf("the summary dropped the declaration block:\n%s", summaryPublished)
	}

	// Restoring statements reproduces the first run's bytes exactly, so no stale
	// count survived the transitions and no placement drifted.
	restored := runAnnotate(t, dir, "first.go", annotationplan.Statements, false)
	requireClean(t, restored)
	if got := get(t, path); got != published {
		t.Errorf("the restored statements file =\n%q\nwant\n%q", got, published)
	}

	stripped, err := workflow.Strip(dir, []string{"first.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if got := get(t, path); got != fixture {
		t.Errorf("the round trip =\n%q\nwant\n%q", got, fixture)
	}
}

// TestIntegerTraversalBodyCarriesCumulativeWork is the regression for projecting the
// proved integer traversal's cumulative record through the real lifecycle: the one
// direct body statement of `for range N { c++ }` carries the size taken at loop entry,
// its own Θ(1), and the exact cumulative figures, and no other target carries them.
//
// Reasoning: the parameter is named N, so the record states M = max(0, N), and the
// body dates it at loop entry — the integer range takes the value at loop entry exactly
// as a counted for does, not at range entry as a slice range does. The Steps control is
// the refused inclusive counter loop: its declaration and loop stay unknown and its
// body keeps only its own Θ(1), so a leaked cumulative field would show there. The
// fixture is CRLF with a multibyte human comment so the byte-exact strip check is
// honest across encodings.
func TestIntegerTraversalBodyCarriesCumulativeWork(t *testing.T) {
	fixture := strings.Join([]string{
		"package demo",
		"",
		"// Human comment: naïve café — 進歩.",
		"// Count walks an integer range and counts the passes.",
		"func Count(N int) int {",
		"\tc := 0",
		"\tfor range N {",
		"\t\tc++",
		"\t}",
		"\treturn c",
		"}",
		"",
		"// Steps is the refused control: an inclusive guard can wrap the counter.",
		"func Steps(N int) int {",
		"\tsteps := 0",
		"\tfor steps <= N {",
		"\t\tsteps++",
		"\t}",
		"\treturn steps",
		"}",
	}, "\r\n") + "\r\n"
	dir := physicalDir(t)
	path := put(t, dir, "count.go", fixture)

	requireClean(t, runAnnotate(t, dir, "count.go", annotationplan.Statements, false))
	published := get(t, path)

	// The proved body states the size at loop entry, its own Θ(1), and the exact
	// cumulative figures the analysis established over one entry into the loop.
	body := commentsAbove(t, published, "c++")
	for _, want := range []string{
		"Input size: M = max(0, N) at loop entry",
		"Time: Θ(1)",
		"Cumulative time: Θ(M)",
		"Executions: M (per execution)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the body annotation is missing %q; got:\n%s", want, body)
		}
	}

	// The cumulative fields belong to that body alone: the file states each of them
	// once, and neither the proved loop nor any statement of the refused inclusive
	// counter loop carries one.
	for _, once := range []string{"Cumulative time:", "Executions:", "at loop entry"} {
		if count := strings.Count(published, once); count != 1 {
			t.Errorf("%q appears %d times in the published file, want once on the body alone:\n%s",
				once, count, published)
		}
	}
	// No iteration or guard field comes with the record: the traversal states no
	// separate count of its own, and the body's block adds no guard figure.
	for _, absent := range []string{"Iterations:", "Evaluations:"} {
		if strings.Contains(published, absent) {
			t.Errorf("the published file carries %q:\n%s", absent, published)
		}
	}
	for _, needle := range []string{"for range N {", "steps++", "for steps <= N {"} {
		if above := commentsAbove(t, published, needle); strings.Contains(above, "Cumulative") ||
			strings.Contains(above, "Executions") || strings.Contains(above, "at loop entry") {
			t.Errorf("the annotation above %q carries cumulative fields:\n%s", needle, above)
		}
	}

	// The downgrade drops the statement-level fields and keeps the declaration block
	// and the loop with their bounds and the bare size.
	requireClean(t, runAnnotate(t, dir, "count.go", annotationplan.Blocks, false))
	blocks := get(t, path)
	for _, stale := range []string{"Cumulative time:", "Executions:", "at loop entry"} {
		if strings.Contains(blocks, stale) {
			t.Errorf("the blocks level still carries %q:\n%s", stale, blocks)
		}
	}
	if !strings.Contains(blocks, "// gobigo:begin") {
		t.Errorf("the blocks level dropped the declaration block:\n%s", blocks)
	}
	if loop := commentsAbove(t, blocks, "for range N {"); !strings.Contains(loop, "Time: Θ(1 + M)") {
		t.Errorf("the loop lost its bound at the blocks level; got:\n%s", loop)
	}

	// Restoring statements reproduces the first run's bytes exactly, so no stale
	// figure survived the transition and no placement drifted.
	requireClean(t, runAnnotate(t, dir, "count.go", annotationplan.Statements, false))
	if got := get(t, path); got != published {
		t.Errorf("the restored statements file =\n%q\nwant\n%q", got, published)
	}

	stripped, err := workflow.Strip(dir, []string{"count.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if got := get(t, path); got != fixture {
		t.Errorf("the round trip =\n%q\nwant\n%q", got, fixture)
	}
}
