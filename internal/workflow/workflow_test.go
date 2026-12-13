package workflow_test

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/workflow"
	"github.com/hirebrianm/gobigo/internal/writeback"
)

// TestAnnotateDryRunPreviewsWithoutWriting is the dry-run contract for annotate:
// the changed file is reported with a diff of its planned bytes and nothing on
// disk moves (specification section 4.8, test DRY-1).
func TestAnnotateDryRunPreviewsWithoutWriting(t *testing.T) {
	dir := tempDir(t)
	path := write(t, dir, "demo.go", []byte(demoFixture))
	before := tree(t, dir)

	report, err := workflow.Annotate(dir, []string{"demo.go"}, true, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if report.Failed() {
		t.Fatalf("Failed() = true: %+v", report.Files)
	}
	if len(report.Files) != 1 {
		t.Fatalf("got %d file results, want 1", len(report.Files))
	}

	got := report.Files[0]
	if got.Path != "demo.go" {
		t.Errorf("Path = %q, want %q", got.Path, "demo.go")
	}
	if got.Physical != path {
		t.Errorf("Physical = %q, want %q", got.Physical, path)
	}
	if !got.Changed {
		t.Error("Changed = false, want true for a preview")
	}
	if got.Err != nil || got.Reason != "" {
		t.Errorf("Err = %v, Reason = %q, want both empty", got.Err, got.Reason)
	}
	if got.LineShift != 5 {
		t.Errorf("LineShift = %d, want 5 for the block and its separator", got.LineShift)
	}
	if got.HardLinked {
		t.Error("HardLinked = true, want false when nothing is published")
	}

	// The diff names the display path and adds the annotation without rewriting
	// executable source.
	diff := string(got.Diff)
	if !strings.HasPrefix(diff, "--- a/demo.go\n+++ b/demo.go\n") {
		t.Errorf("diff headers =\n%s\nwant the a/ and b/ display path", head(diff))
	}
	if !strings.Contains(diff, "+// gobigo| Function: Demo") {
		t.Errorf("diff does not add the annotation:\n%s", diff)
	}
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			t.Errorf("dry-run diff removes source: %q", line)
		}
	}

	requireTreeUnchanged(t, before, tree(t, dir))
}

// TestStripDryRunPreviewsWithoutWriting is the dry-run contract for strip: the
// owned units are reported as removals and nothing is written.
func TestStripDryRunPreviewsWithoutWriting(t *testing.T) {
	dir := tempDir(t)
	write(t, dir, "demo.go", []byte(annotatedDemo))
	before := tree(t, dir)

	report, err := workflow.Strip(dir, []string{"demo.go"}, true)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	if report.Failed() {
		t.Fatalf("Failed() = true: %+v", report.Files)
	}
	got := report.Files[0]
	if !got.Changed {
		t.Error("Changed = false, want true for a preview")
	}
	if got.LineShift != -5 {
		t.Errorf("LineShift = %d, want -5 for the block and its separator", got.LineShift)
	}
	if len(got.Findings) == 0 {
		t.Error("Findings is empty, want the owned units that were classified")
	}

	diff := string(got.Diff)
	if !strings.HasPrefix(diff, "--- a/demo.go\n") || !strings.Contains(diff, "-// gobigo:begin") {
		t.Errorf("diff does not remove the block:\n%s", diff)
	}
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			t.Errorf("strip diff adds source: %q", line)
		}
	}

	requireTreeUnchanged(t, before, tree(t, dir))
}

// TestAnnotateAndStripPublishRoundTrip publishes for real: annotate writes the
// annotated bytes and stripping the result restores the original exactly, with the
// mode bits kept (guarantee 1, tests RT-1 and REF-1).
func TestAnnotateAndStripPublishRoundTrip(t *testing.T) {
	dir := tempDir(t)
	path := write(t, dir, "demo.go", []byte(demoFixture))
	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	annotated, err := workflow.Annotate(dir, []string{"."}, false, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if annotated.Failed() {
		t.Fatalf("Failed() = true: %v", annotated.Files[0].Err)
	}
	if !annotated.Files[0].Changed {
		t.Fatal("Changed = false, want true on a real run")
	}
	if annotated.Files[0].Diff != nil {
		t.Error("Diff is set on a real run, want nil")
	}
	if got := string(read(t, path)); got != annotatedDemo {
		t.Errorf("published bytes =\n%q\nwant\n%q", got, annotatedDemo)
	}

	stripped, err := workflow.Strip(dir, []string{"."}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	if stripped.Failed() {
		t.Fatalf("Failed() = true: %v", stripped.Files[0].Err)
	}
	if !stripped.Files[0].Changed {
		t.Error("Changed = false on strip, want true")
	}
	if got := read(t, path); !bytes.Equal(got, []byte(demoFixture)) {
		t.Errorf("round trip = %q, want %q", got, demoFixture)
	}

	after, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if after.Mode() != before.Mode() {
		t.Errorf("mode = %v, want %v", after.Mode(), before.Mode())
	}

	// Annotating the restored source again reproduces the first annotated bytes
	// exactly: the cycle is deterministic (test IDEM-2).
	again, err := workflow.Annotate(dir, []string{"demo.go"}, false, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if again.Failed() {
		t.Fatalf("Failed() = true: %v", again.Files[0].Err)
	}
	if got := string(read(t, path)); got != annotatedDemo {
		t.Errorf("second cycle =\n%q\nwant\n%q", got, annotatedDemo)
	}
}

// TestSecondAnnotateChangesNothing is idempotency: the second run plans no change,
// so the file keeps its identity and its modification time and no write is
// attempted (guarantee 2, test IDEM-1).
func TestSecondAnnotateChangesNothing(t *testing.T) {
	dir := tempDir(t)
	path := write(t, dir, "demo.go", []byte(demoFixture))
	if _, err := workflow.Annotate(dir, []string{"demo.go"}, false, summaryProvider(t, "Demo")); err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	published := read(t, path)

	second, err := workflow.Annotate(dir, []string{"demo.go"}, false, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if second.Failed() {
		t.Fatalf("Failed() = true: %v", second.Files[0].Err)
	}
	got := second.Files[0]
	if got.Changed {
		t.Error("Changed = true on the second run, want false")
	}
	if got.Diff != nil || got.Reason != "" {
		t.Errorf("Diff = %q, Reason = %q, want both empty", got.Diff, got.Reason)
	}
	if !bytes.Equal(read(t, path), published) {
		t.Error("the second run rewrote the file")
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if !os.SameFile(first, after) || !after.ModTime().Equal(first.ModTime()) {
		t.Error("the second run touched the file it did not change")
	}

	// A dry run of the same state agrees: there is nothing left to preview.
	dry, err := workflow.Annotate(dir, []string{"demo.go"}, true, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if dry.Files[0].Changed || dry.Files[0].Diff != nil {
		t.Error("a dry run of unchanged source reports a change")
	}
}

// TestRefreshReplacesAStaleAnnotation is the refresh lifecycle read through the
// workflow: an edit under an existing annotation replaces it in place, and the run
// after that writes nothing (test REF-1).
func TestRefreshReplacesAStaleAnnotation(t *testing.T) {
	dir := tempDir(t)
	path := write(t, dir, "demo.go", []byte(demoFixture))
	if _, err := workflow.Annotate(dir, []string{"demo.go"}, false, summaryProvider(t, "Demo")); err != nil {
		t.Fatalf("Annotate: %v", err)
	}

	edited := strings.Replace(demoFixture, "\tfor i := 0; i < n; i++ {\n", "\tfor i := 0; i < n*2; i++ {\n", 1)
	if !strings.Contains(edited, "n*2") {
		t.Fatal("the fixture edit did not apply")
	}
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatalf("write edit: %v", err)
	}

	refreshed, err := workflow.Annotate(dir, []string{"demo.go"}, false, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if refreshed.Failed() {
		t.Fatalf("Failed() = true: %v", refreshed.Files[0].Err)
	}
	if !refreshed.Files[0].Changed {
		t.Error("Changed = false, want true for the refreshed file")
	}
	want := "package demo\n\n" + annotationBlock + "\n// Demo sums a range.\n" +
		"func Demo(n int) int {\n\ttotal := 0\n\tfor i := 0; i < n*2; i++ {\n\t\ttotal += i\n\t}\n\treturn total\n}\n"
	got := string(read(t, path))
	if got != want {
		t.Errorf("refreshed bytes =\n%q\nwant\n%q", got, want)
	}
	if count := strings.Count(got, "gobigo:begin"); count != 1 {
		t.Errorf("gobigo:begin appears %d times, want exactly one annotation block", count)
	}
}

// TestByteExactRoundTrip publishes byte-exactly for the preservation cases: a byte
// order mark, CRLF endings, no final newline, mixed endings, and Unicode text all
// survive annotate and strip unchanged (guarantee 1, test RT-3).
func TestByteExactRoundTrip(t *testing.T) {
	crlf := "package demo\r\n" +
		"\r\n" +
		"// Demo sums a range.\r\n" +
		"func Demo(n int) int {\r\n" +
		"\ttotal := 0\r\n" +
		"\treturn total\r\n" +
		"}\r\n"
	cases := []struct {
		name string
		src  string
	}{
		{name: "lf", src: demoFixture},
		{name: "crlf", src: crlf},
		{name: "byte-order-mark", src: "\ufeff" + demoFixture},
		{name: "no-final-newline", src: strings.TrimSuffix(demoFixture, "\n")},
		{name: "mixed-endings", src: "package demo\r\n\n// Demo sums a range.\nfunc Demo(n int) int {\n\ttotal := 0\n\treturn total\n}\n"},
		{name: "unicode", src: "package demo\n\n// Démo sums a range with Ω notation.\nfunc Demo(n int) int {\n\ttotal := 0\n\treturn total\n}\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := tempDir(t)
			path := write(t, dir, "demo.go", []byte(tc.src))

			annotated, err := workflow.Annotate(dir, []string{"demo.go"}, false, summaryProvider(t, "Demo"))
			if err != nil {
				t.Fatalf("Annotate: %v", err)
			}
			if annotated.Failed() {
				t.Fatalf("Failed() = true: %v", annotated.Files[0].Err)
			}
			if !annotated.Files[0].Changed {
				t.Fatal("Changed = false, want true")
			}

			stripped, err := workflow.Strip(dir, []string{"demo.go"}, false)
			if err != nil {
				t.Fatalf("Strip: %v", err)
			}
			if stripped.Failed() {
				t.Fatalf("Failed() = true: %v", stripped.Files[0].Err)
			}
			if !stripped.Files[0].Changed {
				t.Fatal("Changed = false on strip, want true")
			}
			if got := read(t, path); !bytes.Equal(got, []byte(tc.src)) {
				t.Errorf("round trip = %q, want %q", got, tc.src)
			}
		})
	}
}

// TestConflictStopsPublication injects a concurrent edit into the interval between
// the load and the publication of one file: the write is refused with ErrConflict,
// the concurrent bytes stay, and the rest of the batch is still published (test
// FAIL-2, section 4.9).
func TestConflictStopsPublication(t *testing.T) {
	dir := tempDir(t)
	path := write(t, dir, "a-demo.go", []byte(demoFixture))
	sibling := write(t, dir, "z-other.go", []byte(demoFixture))
	const concurrent = "package demo\n\n// Edited while the run was working.\n"

	provider := summaryProvider(t, "Demo")
	report, err := workflow.Annotate(dir, []string{"..."}, false, func(clean syntax.File) ([]annotate.Request, error) {
		// The provider runs after the snapshot is loaded and before anything is
		// published, which is the interval a concurrent edit lands in.
		if err := os.WriteFile(path, []byte(concurrent), 0o644); err != nil {
			t.Fatalf("inject concurrent edit: %v", err)
		}
		return provider(clean)
	})
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if !report.Failed() {
		t.Fatal("Failed() = false, want true for a refused publication")
	}

	var conflicting *workflow.FileResult
	for i := range report.Files {
		if report.Files[i].Physical == path {
			conflicting = &report.Files[i]
		}
	}
	if conflicting == nil {
		t.Fatalf("no result for the conflicting file: %+v", report.Files)
	}
	if !errors.Is(conflicting.Err, writeback.ErrConflict) {
		t.Errorf("Err = %v, want it to match writeback.ErrConflict", conflicting.Err)
	}
	if conflicting.Changed {
		t.Error("Changed = true, want false for a refused publication")
	}
	// Nothing was published, so the report claims no change of any kind: no diff,
	// no hard-link report, and no line shift. Only Err and Reason explain it.
	if conflicting.Diff != nil || conflicting.HardLinked || conflicting.LineShift != 0 {
		t.Errorf("Diff = %q, HardLinked = %v, LineShift = %d, want none of them reported",
			conflicting.Diff, conflicting.HardLinked, conflicting.LineShift)
	}
	if conflicting.Reason == "" {
		t.Error("Reason is empty, want the refusal explained")
	}
	if got := string(read(t, path)); got != concurrent {
		t.Errorf("the concurrent edit was overwritten: %q", got)
	}

	// The other file in the batch was still published, so a conflict is per file
	// and neither rolls back nor blocks the others.
	if got := string(read(t, sibling)); !strings.Contains(got, "gobigo:begin") {
		t.Errorf("the sibling was not annotated after the conflict: %q", got)
	}
}

// TestHardLinkedTargetIsReported publishes over a hard-linked target and reports
// that the other name keeps the old contents (section 4.9, test FAIL-4).
func TestHardLinkedTargetIsReported(t *testing.T) {
	dir := tempDir(t)
	path := write(t, dir, "demo.go", []byte(demoFixture))
	alias := dir + "/alias.go"
	if err := os.Link(path, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}

	report, err := workflow.Annotate(dir, []string{"demo.go"}, false, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if report.Failed() {
		t.Fatalf("Failed() = true: %v", report.Files[0].Err)
	}
	got := report.Files[0]
	if !got.HardLinked {
		t.Error("HardLinked = false, want true for a target with more than one name")
	}
	if !strings.Contains(string(read(t, path)), "gobigo:begin") {
		t.Error("the target was not annotated")
	}
	if aliasData := read(t, alias); !bytes.Equal(aliasData, []byte(demoFixture)) {
		t.Error("the other name of a hard-linked target was modified")
	}
}

// TestDisplayPathsFollowSelectionOrder checks that the report follows selection
// order, that overlapping targets are processed once, and that a display path is
// relative to the base with slash separators.
func TestDisplayPathsFollowSelectionOrder(t *testing.T) {
	dir := tempDir(t)
	write(t, dir, "a.go", []byte(demoFixture))
	write(t, dir, "pkg/b.go", []byte(demoFixture))

	report, err := workflow.Annotate(dir, []string{"pkg", "a.go", "pkg/b.go", "..."}, false,
		summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if report.Failed() {
		t.Fatalf("Failed() = true: %v", report.Files[0].Err)
	}
	if len(report.Diagnostics) != 0 {
		t.Errorf("Diagnostics = %+v, want none for valid targets", report.Diagnostics)
	}

	var paths []string
	for _, file := range report.Files {
		paths = append(paths, file.Path)
		if !file.Changed {
			t.Errorf("%s was not annotated", file.Path)
		}
	}
	want := []string{"a.go", "pkg/b.go"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Errorf("paths = %v, want %v in selection order", paths, want)
	}
}

// head returns the first two lines of a diff, for a readable failure message.
func head(diff string) string {
	lines := strings.SplitN(diff, "\n", 3)
	if len(lines) > 2 {
		return lines[0] + "\n" + lines[1]
	}
	return diff
}
