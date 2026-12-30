package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/annotationplan"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/workflow"
	"github.com/hirebrianm/gobigo/internal/writeback"
)

const mutationFixture = "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n"

func TestMutationHelpDoesNotTouchFiles(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": mutationFixture})
	before := snapshotTree(t, root)

	for _, args := range [][]string{
		{"annotate", "--help"},
		{"annotate", "-h"},
		{"strip", "--help"},
		{"strip", "-h"},
	} {
		stdout, stderr, code := execute(t, args...)
		command := args[0]
		if code != exitSuccess || stderr != "" || stdout != mutationUsage(command) {
			t.Errorf("%v: code=%d stderr=%q usage=%t", args, code, stderr, stdout == mutationUsage(command))
		}
		if command == "annotate" && !strings.Contains(flatten(stdout), "For an allocation lifetime") {
			t.Errorf("annotate help does not describe the lifetime summary:\n%s", stdout)
		}
	}
	requireTreeUnchanged(t, root, before)
}

func TestInvalidMutationFlagsDoNotTouchFiles(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": mutationFixture})
	before := snapshotTree(t, root)

	cases := [][]string{
		{"annotate"},
		{"strip"},
		{"annotate", ""},
		{"annotate", "--detail"},
		{"annotate", "--detail="},
		{"annotate", "--detail=bad"},
		{"annotate", "--detail=Summary", "demo.go"},
		{"annotate", "--detail=summary", "--detail=blocks", "demo.go"},
		{"annotate", "--detail", "summary", "--detail", "blocks", "demo.go"},
		{"annotate", "--dry-run=false", "demo.go"},
		{"annotate", "--dry-run=true", "demo.go"},
		{"annotate", "--dry-run", "--dry-run", "demo.go"},
		{"annotate", "--bogus", "demo.go"},
		{"annotate", "-x", "demo.go"},
		{"annotate", "--detail=summary", "--bogus", "demo.go"},
		{"strip", "--detail", "demo.go"},
		{"strip", "--detail=summary", "demo.go"},
		{"strip", "--dry-run=false", "demo.go"},
		{"strip", "--bogus", "demo.go"},
	}
	for _, args := range cases {
		stdout, stderr, code := execute(t, args...)
		if code != exitFailure || stdout != "" || stderr == "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want argument failure on stderr only",
				args, code, stdout, stderr)
		}
	}
	requireTreeUnchanged(t, root, before)
}

func TestMutationOptionsMayPrecedeOrFollowTargets(t *testing.T) {
	root := workspace(t, map[string]string{
		"a.go":         mutationFixture,
		"-weird.go":    mutationFixture,
		"summary.go":   mutationFixture,
		"detail.go":    mutationFixture,
		"separated.go": mutationFixture,
	})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "annotate", "--dry-run", "--detail=educational", "a.go")
	if code != exitSuccess || !strings.Contains(stdout, "--- a/a.go") || !strings.Contains(stderr, "would change") {
		t.Fatalf("options before targets: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	stdout, _, code = execute(t, "annotate", "summary.go", "--detail", "summary", "--dry-run")
	if code != exitSuccess || !strings.Contains(stdout, "--- a/summary.go") {
		t.Fatalf("space-separated detail after target: code=%d stdout=%q", code, stdout)
	}
	stdout, _, code = execute(t, "annotate", "--dry-run", "separated.go", "--", "-weird.go")
	if code != exitSuccess || !strings.Contains(stdout, "--- a/separated.go") || !strings.Contains(stdout, "--- a/-weird.go") {
		t.Fatalf("targets on both sides of --: code=%d stdout=%q", code, stdout)
	}
	requireTreeUnchanged(t, root, before)
}

func TestAnnotateStripRoundTripPreservesBytes(t *testing.T) {
	cases := map[string]string{
		"LF":              mutationFixture,
		"CRLF":            strings.ReplaceAll(mutationFixture, "\n", "\r\n"),
		"UTF-8":           "package demo\n\n// Réponse renvoie une constante.\nfunc Answer() int {\n\treturn 42\n}\n",
		"BOM":             "\ufeff" + mutationFixture,
		"missing newline": strings.TrimSuffix(mutationFixture, "\n"),
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": source})
			if _, _, code := execute(t, "annotate", "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code=%d", code)
			}
			annotated := readFileString(t, filepath.Join(root, "demo.go"))
			if !strings.Contains(annotated, "gobigo:begin") {
				t.Fatalf("annotate did not add a block: %q", annotated)
			}
			if _, _, code := execute(t, "strip", "demo.go"); code != exitSuccess {
				t.Fatalf("strip: code=%d", code)
			}
			if got := readFileString(t, filepath.Join(root, "demo.go")); got != source {
				t.Errorf("round trip = %q, want %q", got, source)
			}
		})
	}
}

func TestAnnotateIsIdempotentAndLeavesMtime(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": mutationFixture})
	if _, _, code := execute(t, "annotate", "demo.go"); code != exitSuccess {
		t.Fatalf("first annotate: code=%d", code)
	}
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "annotate", "demo.go")
	if code != exitSuccess || stdout != "" || !strings.Contains(stderr, "demo.go: unchanged") {
		t.Fatalf("second annotate: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	requireTreeUnchanged(t, root, before)
}

func TestDetailLevelsChangeAnnotations(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": `package demo

func F(n int) int {
	if n == 0 {
		return 1
	}
	return n + 1
}
`})
	levels := []string{"summary", "blocks", "statements", "expressions", "educational"}
	previous := ""
	for _, level := range levels {
		if _, _, code := execute(t, "annotate", "--detail="+level, "demo.go"); code != exitSuccess {
			t.Fatalf("annotate --detail=%s: code=%d", level, code)
		}
		got := readFileString(t, filepath.Join(root, "demo.go"))
		if got == previous {
			t.Errorf("%s did not change the annotations", level)
		}
		previous = got
	}
	if !strings.Contains(previous, "Subexpression") || !strings.Contains(previous, "Reason") {
		t.Errorf("educational output lacks expression or reasoning detail:\n%s", previous)
	}
}

func TestMalformedOwnershipIsSkippedByBothCommands(t *testing.T) {
	source := "package demo\n\n// gobigo:begin\n// gobigo| Time: Θ(1)\n\nfunc F() {}\n"
	root := workspace(t, map[string]string{"demo.go": source})
	before := snapshotTree(t, root)

	for _, command := range []string{"annotate", "strip"} {
		for _, args := range [][]string{{command, "--dry-run", "demo.go"}, {command, "demo.go"}} {
			stdout, stderr, code := execute(t, args...)
			if code != exitSuccess || stdout != "" || !strings.Contains(stderr, "skipped") ||
				!strings.Contains(stderr, "malformed") {
				t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, stdout, stderr)
			}
		}
	}
	requireTreeUnchanged(t, root, before)
}

func TestNearMissIsReportedAndPreserved(t *testing.T) {
	source := "package demo\n\n// gobigo notes\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n"
	root := workspace(t, map[string]string{"demo.go": source})

	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess ||
		!strings.Contains(stderr, "near-miss") || readFileString(t, filepath.Join(root, "demo.go")) != source {
		t.Fatalf("strip near-miss: code=%d stderr=%q", code, stderr)
	}
	if _, _, code := execute(t, "annotate", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate near-miss: code=%d", code)
	}
	annotated := readFileString(t, filepath.Join(root, "demo.go"))
	if !strings.Contains(annotated, "// gobigo notes") || !strings.Contains(annotated, "gobigo:begin") {
		t.Fatalf("annotate did not preserve the near-miss and add owned output:\n%s", annotated)
	}
	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess ||
		!strings.Contains(stderr, "near-miss") {
		t.Fatalf("strip owned output: code=%d stderr=%q", code, stderr)
	}
	stripped := readFileString(t, filepath.Join(root, "demo.go"))
	if !strings.Contains(stripped, "// gobigo notes") || strings.Contains(stripped, "gobigo:begin") {
		t.Fatalf("strip did not preserve only the near-miss:\n%s", stripped)
	}
}

func TestBadTargetsAndSyntaxDoNotBlockSiblings(t *testing.T) {
	root := workspace(t, map[string]string{
		"good.go": mutationFixture,
		"bad.go":  "package demo\n\nfunc Broken( {\n",
	})
	stdout, stderr, code := execute(t, "annotate", "good.go", "bad.go", "missing.go")
	if code != exitFailure || stdout != "" || !strings.Contains(stderr, "good.go: changed") ||
		!strings.Contains(stderr, "does not parse") || !strings.Contains(stderr, "missing.go") {
		t.Fatalf("mixed batch: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(readFileString(t, filepath.Join(root, "good.go")), "gobigo:begin") {
		t.Error("the successful sibling was not annotated")
	}
	if got := readFileString(t, filepath.Join(root, "bad.go")); got != "package demo\n\nfunc Broken( {\n" {
		t.Errorf("the invalid file was modified: %q", got)
	}
}

// TestParseFailureIsReportedOnce checks the one place two statements would say
// the same thing: a file that does not parse is reported with its reason and with
// the parser's positioned diagnostics, and the error the workflow raises for that
// same file restates the diagnostics without a position. The positioned
// diagnostics are the whole report, so the restatement is suppressed.
func TestParseFailureIsReportedOnce(t *testing.T) {
	workspace(t, map[string]string{"bad.go": "package demo\n\nfunc Broken( {\n"})
	_, stderr, code := execute(t, "annotate", "--dry-run", "bad.go")
	flat := flatten(stderr)
	if code != exitFailure {
		t.Fatalf("code = %d, want a failure for a file that does not parse", code)
	}
	if got := strings.Count(flat, "does not parse completely"); got != 1 {
		t.Errorf("stderr = %q, want the refusal reason once", stderr)
	}
	if got := strings.Count(flat, "expected ')', found '{'"); got != 1 {
		t.Errorf("stderr = %q, want the parser's diagnostic once", stderr)
	}
	if strings.Contains(flat, "gobigo: bad.go:") {
		t.Errorf("stderr = %q, want the restated error suppressed", stderr)
	}
}

// TestParseFailureSuppressionReadsDiagnosticsNotWording checks that the decision
// to suppress a file's error is made from the parse diagnostics themselves, never
// from the human wording of the reason or the error. A reworded reason with the
// diagnostics present still suppresses the restatement, and a file that failed for
// any other reason keeps its error even when the reason reads the same.
func TestParseFailureSuppressionReadsDiagnosticsNotWording(t *testing.T) {
	root := physicalTempDir(t)
	diagnostics := []syntax.Diagnostic{{Message: "expected ')', found '{'", Position: syntax.Position{Line: 3, Column: 14}}}
	for _, tc := range []struct {
		name      string
		result    workflow.FileResult
		wantError bool
	}{
		{
			name: "reworded reason with diagnostics",
			result: workflow.FileResult{
				Path: "bad.go", Physical: filepath.Join(root, "bad.go"),
				Reason: "some other wording for the same refusal",
				Err:    errors.New("gobigo: bad.go: expected ')', found '{'"),
				Parse:  diagnostics,
			},
		},
		{
			name: "same reason wording without diagnostics",
			result: workflow.FileResult{
				Path: "bad.go", Physical: filepath.Join(root, "bad.go"),
				Reason: "the file does not parse completely, so no change was planned",
				Err:    errors.New("gobigo: bad.go: something else went wrong"),
			},
			wantError: true,
		},
		{
			name: "load failure keeps its error",
			result: workflow.FileResult{
				Path: "missing.go", Physical: filepath.Join(root, "missing.go"),
				Reason: "the file could not be loaded",
				Err:    errors.New("gobigo: missing.go: no such file"),
			},
			wantError: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr strings.Builder
			renderer := mutationRenderer{runner: runner{stderr: &stderr, origin: displayBase(t, root)}, command: "annotate"}
			renderer.file(tc.result, annotationRecord{})
			if got := strings.Contains(stderr.String(), tc.result.Err.Error()); got != tc.wantError {
				t.Errorf("stderr = %q, want the file's error printed = %t", stderr.String(), tc.wantError)
			}
		})
	}
}

// TestUnknownExamplesAreCollectedWhileTraversing checks the bounded collection
// itself on results whose reasons repeat: one reason carrying several results is
// kept once, at the one position it was first seen at, the second distinct reason
// is kept as well, the count still states every unknown result, and a distinct
// third reason is withheld rather than collected.
func TestUnknownExamplesAreCollectedWhileTraversing(t *testing.T) {
	const repeated = "the same unsupported construct on another line"
	const other = "another unsupported construct"
	const withheld = "a third unsupported construct"
	plan := annotationplan.PlanResult{Report: analysis.Report{Results: []analysis.Result{
		unknownResult(3, repeated),
		unknownResult(4, other),
		unknownResult(5, repeated),
		unknownResult(6, withheld),
		unknownResult(7, repeated),
	}}}
	record := analyzeRecord(plan, nil)
	if record.unknown != 5 {
		t.Errorf("unknown = %d, want every unknown result counted", record.unknown)
	}
	if got := len(record.unknownExamples); got != maxUnknownExamples {
		t.Fatalf("kept %d examples, want %d: %+v", got, maxUnknownExamples, record.unknownExamples)
	}
	if record.unknownExamples[0] != (reasonExample{line: 3, reason: repeated}) {
		t.Errorf("first example = %+v, want the first position of the first reason", record.unknownExamples[0])
	}
	if record.unknownExamples[1] != (reasonExample{line: 4, reason: other}) {
		t.Errorf("second example = %+v, want the second distinct reason at its own position", record.unknownExamples[1])
	}
	var stderr strings.Builder
	renderer := mutationRenderer{runner: runner{stderr: &stderr}, command: "annotate"}
	renderer.analysis(record, workflow.FileResult{})
	out := stderr.String()
	if strings.Contains(out, withheld) {
		t.Errorf("stderr = %q, want the third distinct reason withheld", out)
	}
	if got := strings.Count(out, repeated); got != 1 {
		t.Errorf("stderr = %q, want the repeated reason named once", out)
	}
	if !strings.Contains(out, "3 more unknown results not listed; use gobigo explain for the full list") {
		t.Errorf("stderr = %q, want the remainder to be the unknown count less the examples printed", out)
	}
}

// unknownResult builds one unsupported result at one line, which is all the
// bounded summary reads.
func unknownResult(line int, reason string) analysis.Result {
	return analysis.Result{
		Target: &syntax.Node{Range: syntax.Range{
			Start: syntax.Position{Line: line, Column: 1},
			End:   syntax.Position{Line: line, Column: 2},
		}},
		Time:   analysis.Bound{Certainty: analysis.CertaintyUnknown},
		Reason: reason,
	}
}

func TestSymlinkNoticeDoesNotWrite(t *testing.T) {
	root := workspace(t, map[string]string{
		"outside.go": mutationFixture,
		"other.go":   mutationFixture,
	})
	if err := os.Symlink("outside.go", filepath.Join(root, "link.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "annotate", "link.go")
	if code != exitSuccess || stdout != "" || !strings.Contains(stderr, "symbolic link") {
		t.Fatalf("symlink notice: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	requireTreeUnchanged(t, root, before)
}

func TestHardLinkedTargetIsReported(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": mutationFixture})
	alias := filepath.Join(root, "alias.go")
	if err := os.Link(filepath.Join(root, "demo.go"), alias); err != nil {
		t.Fatalf("hard link: %v", err)
	}
	_, stderr, code := execute(t, "annotate", "demo.go")
	if code != exitSuccess || !strings.Contains(stderr, "hard-linked") {
		t.Fatalf("annotate hard link: code=%d stderr=%q", code, stderr)
	}
	if got := readFileString(t, alias); got != mutationFixture {
		t.Errorf("the other hard-link name was modified: %q", got)
	}
	if _, _, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip hard link: code=%d", code)
	}
	if got := readFileString(t, filepath.Join(root, "demo.go")); got != mutationFixture {
		t.Errorf("strip did not restore the target: %q", got)
	}
}

func TestPublicationFailureInReadOnlyDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a read-only directory does not deny root write access")
	}
	root := workspace(t, map[string]string{"demo.go": mutationFixture})
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(root, 0o755); err != nil {
			t.Errorf("restore directory mode: %v", err)
		}
	})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "annotate", "demo.go")
	if code != exitFailure || stdout != "" || !strings.Contains(stderr, "failed") {
		t.Fatalf("read-only publication: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	requireTreeUnchanged(t, root, before)
}

func TestConflictIsReportedAsConflict(t *testing.T) {
	root := physicalTempDir(t)
	var stderr strings.Builder
	renderer := mutationRenderer{
		runner:  runner{stderr: &stderr, origin: displayBase(t, root)},
		command: "annotate",
	}
	renderer.file(workflow.FileResult{
		Path:     "demo.go",
		Physical: filepath.Join(root, "demo.go"),
		Reason:   "the planned change was not published",
		Err:      fmt.Errorf("gobigo: demo.go changed: %w", writeback.ErrConflict),
	}, annotationRecord{})
	if !strings.Contains(stderr.String(), "demo.go: conflict") {
		t.Errorf("stderr = %q, want a conflict outcome", stderr.String())
	}
}

func TestPositionWarningIsReportedForNetZeroChange(t *testing.T) {
	root := physicalTempDir(t)
	var stderr strings.Builder
	renderer := mutationRenderer{
		runner:  runner{stderr: &stderr, origin: displayBase(t, root)},
		command: "annotate",
	}
	renderer.file(workflow.FileResult{
		Path:      "demo.go",
		Physical:  filepath.Join(root, "demo.go"),
		Changed:   true,
		LineShift: 0,
	}, annotationRecord{})
	flat := flatten(stderr.String())
	if !strings.Contains(flat, "warning: annotation can shift source positions") ||
		!strings.Contains(flat, "net line-count change: 0 lines") {
		t.Errorf("stderr = %q, want the net-zero position warning", stderr.String())
	}
}

// TestPositionWarningAgreesWithTheLineCount checks the grammar of the one number
// the position warning carries: a change of a single line is singular in either
// direction, and every other count is plural.
func TestPositionWarningAgreesWithTheLineCount(t *testing.T) {
	root := physicalTempDir(t)
	for _, tc := range []struct {
		shift int
		want  string
	}{
		{1, "net line-count change: +1 line"},
		{-1, "net line-count change: -1 line"},
		{2, "net line-count change: +2 lines"},
	} {
		var stderr strings.Builder
		renderer := mutationRenderer{
			runner:  runner{stderr: &stderr, origin: displayBase(t, root)},
			command: "annotate",
		}
		renderer.file(workflow.FileResult{
			Path:      "demo.go",
			Physical:  filepath.Join(root, "demo.go"),
			Changed:   true,
			LineShift: tc.shift,
		}, annotationRecord{})
		if !strings.Contains(flatten(stderr.String()), tc.want) {
			t.Errorf("LineShift=%d: stderr = %q, want %q", tc.shift, stderr.String(), tc.want)
		}
	}
}

func TestUnresolvedImportIsReported(t *testing.T) {
	workspace(t, map[string]string{"demo.go": "package demo\n\nimport \"fmt\"\n\nvar _ = fmt.Sprint\n"})
	_, stderr, code := execute(t, "annotate", "--dry-run", "demo.go")
	if code != exitSuccess || !strings.Contains(stderr, "imports were not loaded: 1 import") {
		t.Fatalf("unresolved import: code=%d stderr=%q", code, stderr)
	}
	if strings.Contains(stderr, "evidence is single-file") {
		t.Errorf("stderr = %q, want the generic single-file limitation not forwarded per file", stderr)
	}
}

// TestUnknownSummaryIsBounded checks the one part of the per-file report whose
// length grows with the file: a file with many distinct unsupported constructs
// names at most maxUnknownExamples of them, keeps the exact counts, and points at
// explain for the rest.
func TestUnknownSummaryIsBounded(t *testing.T) {
	const source = `package demo

import "strings"

func A(s string) int {
	return len(strings.TrimSpace(s))
}

func B(n int) int {
	if n > 0 {
		return 1
	}
	for i := 0; i < n; i++ {
		_ = i
	}
	switch n {
	case 1:
		return 2
	}
	return n
}
`
	workspace(t, map[string]string{"demo.go": source})
	stdout, stderr, code := execute(t, "annotate", "--dry-run", "demo.go")
	if code != exitSuccess || stdout == "" {
		t.Fatalf("dry run: code=%d stdout=%q", code, stdout)
	}
	flat := flatten(stderr)
	if !strings.Contains(flat, "analysis: 8 established, 0 conditional, 10 unknown") {
		t.Errorf("stderr = %q, want the exact per-certainty counts", stderr)
	}
	if got := strings.Count(stderr, "unknown result at "); got > maxUnknownExamples {
		t.Errorf("stderr names %d distinct unknown reasons, want at most %d:\n%s",
			got, maxUnknownExamples, stderr)
	}
	if !strings.Contains(flat, "8 more unknown results not listed; use gobigo explain for the full list") {
		t.Errorf("stderr = %q, want the remaining count and the explain hint", stderr)
	}
	// The counts and the examples must agree: nothing unlisted may be claimed.
	if strings.Contains(stderr, "conditional assumptions") {
		t.Errorf("stderr = %q, want no assumption for an all-established file", stderr)
	}
}

// TestConditionalAssumptionsAreComplete checks that the bounded summary caps only
// unknown reasons. A conditional bound's assumptions are what the bound rests on,
// so every distinct one is reported with its positions, uncapped, and identical
// assumptions are grouped into one entry rather than repeated per result.
func TestConditionalAssumptionsAreComplete(t *testing.T) {
	const source = `package demo

func A(xs []int) int {
	return len(xs)
}

func B(xs []int) int {
	n := len(xs)
	return n
}
`
	workspace(t, map[string]string{"demo.go": source})
	_, stderr, code := execute(t, "annotate", "--dry-run", "demo.go")
	flat := flatten(stderr)
	if code != exitSuccess || !strings.Contains(flat, "conditional assumptions: assumptions at line 3, line 4, line 7, line 8") {
		t.Fatalf("assumptions: code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(flat, "the predeclared name is not shadowed by a declaration in another file") {
		t.Errorf("stderr = %q, want the assumption itself", stderr)
	}
	if got := strings.Count(stderr, "conditional assumptions:"); got != 1 {
		t.Errorf("stderr = %q, want one grouped entry for one distinct assumption", stderr)
	}
}

// TestPositionedSafetyInformationIsNeverCapped checks the other direction: the
// bounded cap applies to unknown reasons alone. Placement skips and malformed and
// near-miss ownership are reported in full, with findings that share a message
// grouped into one entry carrying every position rather than repeated text.
func TestPositionedSafetyInformationIsNeverCapped(t *testing.T) {
	const source = `package demo

// gobigo:begin
// gobigo| Time: Θ(1)

func F() {}

// gobigo notes

func G() int {
	return 1 + 2 + 3 + 4 + 5 + 6 + 7 + 8 + 9 + 10 + 11
}
`
	workspace(t, map[string]string{"demo.go": source})
	_, stderr, code := execute(t, "annotate", "--dry-run", "--detail=expressions", "demo.go")
	flat := flatten(stderr)
	if code != exitSuccess {
		t.Fatalf("dry run: code=%d stderr=%q", code, stderr)
	}
	// A malformed region is a deliberate skip, so the file is left alone and its
	// ownership is still reported in full.
	if !strings.Contains(flat, "demo.go: skipped") ||
		!strings.Contains(flat, "malformed at line 3, line 4, line 8: the line is part of a malformed block annotation region") {
		t.Errorf("stderr = %q, want the grouped malformed findings with every position", stderr)
	}
	if !strings.Contains(flat, "malformed at line 5: a block annotation contains a line that is not one of its own field or continuation lines") {
		t.Errorf("stderr = %q, want the differently worded malformed finding in full", stderr)
	}
}

// TestSummaryCountsAccountForEveryUnknown checks that the bounded summary and
// its remainder add up to the count it states. A summary that claimed more than
// it listed, or listed more than it claimed, would be wrong in a way the counts
// alone cannot show.
func TestSummaryCountsAccountForEveryUnknown(t *testing.T) {
	const source = `package demo

import "strings"

func A(s string) int {
	return len(strings.TrimSpace(s))
}

func B(n int) int {
	if n > 0 {
		return 1
	}
	for i := 0; i < n; i++ {
		_ = i
	}
	return n
}
`
	workspace(t, map[string]string{"demo.go": source})
	_, stderr, code := execute(t, "annotate", "--dry-run", "demo.go")
	if code != exitSuccess {
		t.Fatalf("dry run: code=%d stderr=%q", code, stderr)
	}
	claimed, listed, capped := summaryCounts(stderr)
	if claimed == 0 {
		t.Fatalf("stderr = %q, want an analysis summary", stderr)
	}
	if capped != maxUnknownExamples {
		t.Errorf("stderr = %q, want exactly %d distinct unknown reasons named",
			stderr, maxUnknownExamples)
	}
	if claimed-listed != 6 {
		t.Errorf("the summary claims %d unknown results, lists %d, and says %d remain:\n%s",
			claimed, listed, claimed-listed, stderr)
	}
	if !strings.Contains(stderr, "use gobigo explain for the full list") {
		t.Errorf("stderr = %q, want the hint to explain for the unlisted results", stderr)
	}
}

// summaryCounts reads the unknown count the summary states, the positions its
// entries name, and how many distinct reasons it named. It works on the unwrapped
// report, where each entry and the remainder begin a line, so a count is never
// read from a line the wrapper broke in the middle of.
func summaryCounts(report string) (claimed, listed, named int) {
	for _, line := range strings.Split(report, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "analysis: "):
			// "analysis: 7 established, 0 conditional, 8 unknown"
			fields := strings.Fields(strings.TrimPrefix(trimmed, "analysis: "))
			if len(fields) != 6 || strings.TrimSuffix(fields[5], ",") != "unknown" {
				continue
			}
			claimed, _ = strconv.Atoi(fields[4])
		case strings.HasPrefix(trimmed, "unknown result at "):
			// "unknown result at line 3: ...", one representative position each.
			named++
			listed++
		case strings.HasPrefix(trimmed, "more unknown "):
			if count, err := strconv.Atoi(strings.Fields(strings.TrimPrefix(trimmed, "more unknown "))[0]); err == nil {
				listed += count
			}
		}
	}
	return claimed, listed, named
}

func TestPlacementSkipsAndExpressionOmissionsAreReported(t *testing.T) {
	workspace(t, map[string]string{
		"label.go": `package demo

func F() int {
loop:
	x := 1
	return x
}
`,
		"deep.go": `package demo

func Deep(a int) int {
	return a + 1 + 2 + 3 + 4 + 5 + 6 + 7 + 8 + 9 + 10 + 11
}
`,
	})
	_, stderr, code := execute(t, "annotate", "--dry-run", "--detail=expressions", "label.go", "deep.go")
	flat := flatten(stderr)
	if code != exitSuccess || !strings.Contains(flat, "placement skips") ||
		!strings.Contains(flat, "label") || !strings.Contains(flat, "expression omissions") ||
		!strings.Contains(flat, "budget") {
		t.Fatalf("placement or omission report: code=%d stderr=%q", code, stderr)
	}
}

func TestDryRunStdoutIsOnlyDiffsAndDeterministic(t *testing.T) {
	root := workspace(t, map[string]string{
		"a.go": mutationFixture,
		"b.go": mutationFixture,
	})
	firstA, _, code := execute(t, "annotate", "--dry-run", "a.go")
	if code != exitSuccess {
		t.Fatalf("single dry run: code=%d", code)
	}
	firstB, _, code := execute(t, "annotate", "--dry-run", "b.go")
	if code != exitSuccess {
		t.Fatalf("single dry run: code=%d", code)
	}
	stdout, stderr, code := execute(t, "annotate", "--dry-run", "a.go", "b.go")
	if code != exitSuccess || stdout != firstA+firstB || strings.Contains(stdout, "would change") ||
		!strings.Contains(stderr, "would change") {
		t.Fatalf("combined dry run: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	again, againErr, code := execute(t, "annotate", "--dry-run", "a.go", "b.go")
	if code != exitSuccess || again != stdout || againErr != stderr {
		t.Fatal("dry-run output is not deterministic")
	}

	if _, _, code := execute(t, "annotate", "a.go", "b.go"); code != exitSuccess {
		t.Fatalf("real annotate: code=%d", code)
	}
	annotated := snapshotTree(t, root)
	stripStdout, stripStderr, code := execute(t, "strip", "--dry-run", "a.go", "b.go")
	if code != exitSuccess || !strings.Contains(stripStdout, "--- a/a.go") ||
		!strings.Contains(stripStdout, "--- a/b.go") || strings.Contains(stripStdout, "would change") ||
		!strings.Contains(stripStderr, "would change") {
		t.Fatalf("strip dry run: code=%d stdout=%q stderr=%q", code, stripStdout, stripStderr)
	}
	stripAgain, stripAgainErr, code := execute(t, "strip", "--dry-run", "a.go", "b.go")
	if code != exitSuccess || stripAgain != stripStdout || stripAgainErr != stripStderr {
		t.Fatal("strip dry-run output is not deterministic")
	}
	requireTreeUnchanged(t, root, annotated)
}

func TestMutationOutputWriteFailures(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mutationFixture})
	var out, errOut bytes.Buffer
	if code := run([]string{"annotate", "--dry-run", "demo.go"}, failingWriter{}, &errOut, version); code != exitFailure {
		t.Errorf("stdout write failure: code=%d, want %d", code, exitFailure)
	}
	out.Reset()
	if code := run([]string{"annotate", "demo.go"}, &out, failingWriter{}, version); code != exitFailure {
		t.Errorf("stderr write failure: code=%d, want %d", code, exitFailure)
	}
}

// TestDryAndRealRunsCarryTheSameStatus checks the two modes report equally: the
// same per-file status, the same analysis summary, and the same warnings, with
// stdout holding only diffs in a dry run and nothing at all in a real one.
func TestDryAndRealRunsCarryTheSameStatus(t *testing.T) {
	const source = `package demo

import "strings"

func A(s string) int {
	return len(strings.TrimSpace(s))
}

func B(n int) int {
	if n > 0 {
		return 1
	}
	return n
}
`
	root := workspace(t, map[string]string{"demo.go": source})
	dryOut, dryErr, code := execute(t, "annotate", "--dry-run", "demo.go")
	if code != exitSuccess {
		t.Fatalf("dry run: code=%d", code)
	}
	if !strings.HasPrefix(dryOut, "--- a/demo.go") || strings.Contains(dryOut, "would change") {
		t.Errorf("dry-run stdout = %q, want only the unified diff", dryOut)
	}
	realOut, realErr, code := execute(t, "annotate", "demo.go")
	if code != exitSuccess {
		t.Fatalf("real run: code=%d", code)
	}
	if realOut != "" {
		t.Errorf("real-run stdout = %q, want it empty", realOut)
	}
	for _, want := range []string{
		// B has two constant-time returns. A still depends on an unloaded import.
		"analysis: 4 established, 0 conditional, 6 unknown",
		"more unknown results not listed; use gobigo explain for the full list",
		"imports were not loaded: 1 import",
		"warning: annotation can shift source positions",
	} {
		if !strings.Contains(dryErr, want) || !strings.Contains(realErr, want) {
			t.Errorf("%q is missing from one mode:\n dry: %s\n real: %s", want, dryErr, realErr)
		}
	}
	if !strings.Contains(dryErr, "would change") || !strings.Contains(realErr, "demo.go: changed") {
		t.Errorf("the outcome wording differs between modes:\n dry: %s\n real: %s", dryErr, realErr)
	}
	// The published file is the file the preview described.
	annotated := readFileString(t, filepath.Join(root, "demo.go"))
	if !strings.Contains(annotated, "gobigo:begin") || !strings.Contains(annotated, "unknown") {
		t.Errorf("the published file lacks the annotations or the unknown annotation:\n%s", annotated)
	}
	if strings.Contains(annotated, "evidence is single-file") {
		t.Errorf("the published file carries the generic analyzer boilerplate:\n%s", annotated)
	}
}

func TestMutationDoesNotChangeModuleMetadata(t *testing.T) {
	root := workspace(t, map[string]string{
		"go.mod":      "module demo\n\ngo 1.27\n",
		"go.sum":      "",
		"a.go":        mutationFixture,
		"nested/b.go": mutationFixture,
	})
	before := snapshotTree(t, root)
	if _, _, code := execute(t, "annotate", "a.go"); code != exitSuccess {
		t.Fatalf("annotate: code=%d", code)
	}
	after := snapshotTree(t, root)
	for _, name := range []string{"go.mod", "go.sum", "nested/b.go"} {
		if after[name].content != before[name].content || !after[name].modTime.Equal(before[name].modTime) {
			t.Errorf("%s changed", name)
		}
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- reading the test's own fixture is the point.
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func requireTreeUnchanged(t *testing.T, root string, before map[string]treeEntry) {
	t.Helper()
	after := snapshotTree(t, root)
	if len(before) != len(after) {
		t.Fatalf("tree entry count changed: %d before, %d after", len(before), len(after))
	}
	for name, previous := range before {
		current, ok := after[name]
		if !ok || current.content != previous.content || current.mode != previous.mode ||
			!current.modTime.Equal(previous.modTime) {
			t.Errorf("%s changed", name)
		}
	}
}

// TestGroupedPositionsKeepAnUnavailableOne checks the position list of a group:
// a repeat collapses into one entry, and a line the source never established is
// still reported rather than silently dropped by the deduplication.
func TestGroupedPositionsKeepAnUnavailableOne(t *testing.T) {
	group := reasonGroup{
		reason: "a repeated reason",
		lines:  []int{0, 0, 7, 7, 3},
	}
	if got := linesReason(group); got != "position unavailable, line 3, line 7" {
		t.Errorf("linesReason = %q, want every distinct position kept in ascending order", got)
	}
}

// TestOwnershipSummaryCompactsConsecutiveRuns checks the owned-line list of the
// ownership summary: the count names every owned line, a run of three or more
// consecutive lines reads as one inclusive range, and singles, pairs, gaps,
// repeats, unavailable positions and out-of-order positions are never bridged
// into a range. Safety findings keep their own grouping unchanged.
func TestOwnershipSummaryCompactsConsecutiveRuns(t *testing.T) {
	owned := func(positions ...int) []annotate.Finding {
		findings := make([]annotate.Finding, 0, len(positions))
		for _, line := range positions {
			findings = append(findings, annotate.Finding{
				Class:    annotate.ClassOwned,
				Position: syntax.Position{Line: line},
			})
		}
		return findings
	}
	for _, tc := range []struct {
		name     string
		findings []annotate.Finding
		want     string
	}{
		{"single", owned(7), "ownership: 1 owned at line 7"},
		{"pair", owned(7, 8), "ownership: 2 owned at line 7, line 8"},
		{"run of three", owned(7, 8, 9), "ownership: 3 owned at lines 7-9"},
		{"gap keeps both sides", owned(7, 8, 10, 11, 12),
			"ownership: 5 owned at line 7, line 8, lines 10-12"},
		{"repeat breaks the run", owned(7, 7, 8, 9, 10),
			"ownership: 5 owned at line 7, lines 7-10"},
		{"unavailable position never joins a run", owned(0, 7, 8, 9),
			"ownership: 4 owned at position unavailable, lines 7-9"},
		{"descending order is not a run", owned(9, 8, 7),
			"ownership: 3 owned at line 9, line 8, line 7"},
		{"run ends at a gap", owned(7, 8, 9, 10, 11, 13),
			"ownership: 6 owned at lines 7-11, line 13"},
		{
			"safety findings keep their own rendering",
			append(owned(7, 8, 9), annotate.Finding{
				Class:    annotate.ClassNearMiss,
				Position: syntax.Position{Line: 4},
				Message:  "a near-miss comment",
			}),
			"ownership: 3 owned at lines 7-9; near-miss at line 4: a near-miss comment",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr strings.Builder
			renderer := mutationRenderer{runner: runner{stderr: &stderr}, command: "strip"}
			renderer.ownership(tc.findings)
			if got := flatten(stderr.String()); !strings.Contains(got, tc.want) {
				t.Errorf("ownership output = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}
