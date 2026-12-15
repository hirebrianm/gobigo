package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// carriesFixture is the reference CountCarries declaration: one operation is one execution
// of the inner loop, and the sequence is the n operations of one invocation.
const carriesFixture = `package demo

func CountCarries(n int) int {
	total := 0
	for i := 0; i < n; i++ {
		for x := i; x % 2 == 1; x /= 2 {
			total++
		}
	}
	return total
}
`

// carriesRenamed is the same declaration written again under different names, because the
// report has to name the source's own identifiers and not the reference's.
const carriesRenamed = `package demo

func CountCarries(count int) int {
	acc := 0
	for k := 0; k < count; k++ {
		for bit := k; bit % 2 == 1; bit /= 2 {
			acc++
		}
	}
	return acc
}
`

const (
	carriesOuter = "for i := 0; i < n; i++ {"
	carriesInner = "for x := i; x % 2 == 1; x /= 2 {"

	// carriesScope is the sequence the average is over, as the analysis states it.
	carriesScope = "the n operations of one invocation at i = 0, 1, ..., n - 1, in that order"

	// carriesSum is the successful iterations the whole sequence performs.
	carriesSum = "⌊n/2⌋ + ⌊n/4⌋ + ⌊n/8⌋ + ... < n"
)

// TestExplainStatesTheCarryAverage covers how the CLI presents the amortized measure.
//
// Reasoning: the measure is an average over one named sequence and not a bound on one
// execution, so the report states the operation, the sequence, the two figures it comes
// from and the facts behind them, and keeps the inner loop's own time unknown beside
// them. No other target of the file carries any of it: the outer loop, the increment and
// the declaration all report only what the ordinary rules report for them.
func TestExplainStatesTheCarryAverage(t *testing.T) {
	workspace(t, map[string]string{"demo.go": carriesFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	inner := flatten(entryOf(t, stdout, statementHeading(t, carriesFixture, carriesInner)))
	for _, want := range []string{
		"amortized:",
		"one operation is one execution of the entire inner loop at line " +
			fmt.Sprintf("%d", lineOf(t, carriesFixture, carriesInner)) + ", including its initialization and its " +
			"final failed guard",
		"sequence: " + carriesScope,
		"the average is over that sequence only for n > 0",
		"An invocation at n ≤ 0 performs no operation and claims no average",
		"successful iterations summed over the sequence: " + carriesSum,
		"work summed over the sequence: Θ(n), so the average per operation is Θ(1) (established)",
		"successive terms count how often i + 1 is divisible by 2, 4, 8 and higher powers of two",
	} {
		if !strings.Contains(inner, want) {
			t.Errorf("the inner loop does not state %q:\n%s", want, inner)
		}
	}
	if !strings.Contains(inner, "unknown") {
		t.Errorf("the inner loop states no unknown per-execution time beside its average:\n%s", inner)
	}

	// Isolation: the measure is stated once in the whole report and that one statement is
	// the inner loop's. A whole entry is not evidence for the other targets, because the
	// declaration's and the outer loop's entries nest the inner loop's entry inside them,
	// so each target is pinned by its own heading line instead.
	if count := strings.Count(stdout, "amortized:"); count != 1 {
		t.Errorf("the amortized block is stated %d times, want once:\n%s", count, stdout)
	}
	for _, target := range []struct{ heading, measure string }{
		{"func CountCarries,", "unknown"},
		{statementHeading(t, carriesFixture, carriesOuter), "unknown"},
		{statementHeading(t, carriesFixture, "total++"), "Θ(1)"},
	} {
		head := entryHead(t, stdout, target.heading)
		if strings.Contains(head, "amortized") || !strings.Contains(head, target.measure) {
			t.Errorf("%s states no %q of its own beside the average:\n%s", target.heading, target.measure, head)
		}
	}

	// analyze summarizes declarations only, and the declaration keeps the unknown it has.
	workspace(t, map[string]string{"demo.go": carriesFixture})
	summary, _, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("analyze: exit code = %d, want %d", code, exitSuccess)
	}
	if strings.Contains(summary, "amortized") || strings.Contains(summary, "Θ(1) per") {
		t.Errorf("the summary carries an amortized claim:\n%s", summary)
	}
	if entry := entryOf(t, summary, "func CountCarries,"); !strings.Contains(entry, "unknown") {
		t.Errorf("the summary does not keep the declaration unknown:\n%s", entry)
	}
}

// TestExplainRenamesTheCarrySequence covers the names the CLI renders.
func TestExplainRenamesTheCarrySequence(t *testing.T) {
	workspace(t, map[string]string{"demo.go": carriesRenamed})
	stdout, _, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	inner := flatten(entryOf(t, stdout, statementHeading(t, carriesRenamed, "for bit := k; bit % 2 == 1; bit /= 2 {")))
	for _, want := range []string{
		"sequence: the count operations of one invocation at k = 0, 1, ..., count - 1, in that order",
		"⌊count/2⌋ + ⌊count/4⌋ + ⌊count/8⌋ + ... < count",
		"successive terms count how often k + 1 is divisible by 2, 4, 8 and higher powers of two",
	} {
		if !strings.Contains(inner, want) {
			t.Errorf("the renamed report does not state %q:\n%s", want, inner)
		}
	}
}

// TestCarriesAnnotatesOnlyTheInnerLoop covers the annotations at every detail level and
// the reversibility of the bytes.
//
// Reasoning: the average is one field on one statement, so exactly one block in the file
// carries `Time (amortized)` at every level from blocks up, and no block at all carries it
// at the summary, where only the declaration is a target. The sequence is named in
// `Assumptions` on that same block, because an average over no stated sequence states
// nothing. Annotating an annotated file changes nothing, and stripping removes exactly
// what annotate inserted.
func TestCarriesAnnotatesOnlyTheInnerLoop(t *testing.T) {
	for _, detail := range detailLevels {
		t.Run(detail, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": carriesFixture})
			path := filepath.Join(root, "demo.go")
			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			annotated := readFileString(t, path)
			if got := strings.Count(annotated, "Time (amortized):"); got != counts(detail) {
				t.Errorf("%d blocks carry Time (amortized), want %d:\n%s", got, counts(detail), annotated)
			}
			if summary := summaryBlock(t, annotated, "// gobigo| Function: CountCarries\n"); strings.Contains(
				summary, "amortized") {
				t.Errorf("the declaration's summary carries the average:\n%s", summary)
			}
			if detail == "summary" {
				return
			}
			block := statementBlock(t, annotated, carriesInner)
			fields := blockFields(block)
			if !slices.Contains(fields, amortizedField) {
				t.Errorf("the block above the inner loop lacks %q:\n%s", amortizedField, block)
			}
			// The sequence is long enough that the serializer wraps it, so the expectation
			// is checked against the folded field and not the raw block.
			named := false
			for _, field := range fields {
				if strings.Contains(field, carriesScope) {
					named = true
					break
				}
			}
			if !named {
				t.Errorf("the block above the inner loop does not name the sequence:\n%s", block)
			}
			// Isolation: every mention of the average sits inside that one block, so no
			// other target of the file carries it. A statement annotated with an inline
			// comment has no block of its own to inspect, so the check removes the inner
			// loop's block and inspects what is left rather than reading a neighbour.
			if rest := strings.Replace(annotated, block, "", 1); strings.Contains(rest, "amortized") {
				t.Errorf("a target other than the inner loop carries the average:\n%s", rest)
			}
			if got := statementBlock(t, annotated, carriesOuter); strings.Contains(got, "amortized") {
				t.Errorf("%s carries the average the inner loop owns alone:\n%s", carriesOuter, got)
			}

			// The lifecycle: annotating again changes nothing, and stripping restores the
			// original bytes exactly.
			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("refresh: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			if again := readFileString(t, path); again != annotated {
				t.Errorf("a second annotate changed the file:\n%s", again)
			}
			if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
				t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			if got := readFileString(t, path); got != carriesFixture {
				t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, carriesFixture)
			}
		})
	}
}

// amortizedField is the field the inner loop's block carries and nothing else does.
const amortizedField = "Time (amortized): Θ(1)"

// counts is how many blocks carry the amortized field at one detail level.
func counts(detail string) int {
	if detail == "summary" {
		return 0
	}
	return 1
}

// TestCarriesCheckStaysInconclusive covers the budget verdict.
//
// Reasoning: the average is not a bound of any execution and the declaration proves no
// time, so nothing here can be compared with a budget and the run is inconclusive rather
// than a pass.
func TestCarriesCheckStaysInconclusive(t *testing.T) {
	workspace(t, map[string]string{"demo.go": carriesFixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if strings.Contains(stdout, "amortized") {
		t.Errorf("the check carries an amortized claim:\n%s", stdout)
	}
}

// entryHead returns the first line of one report entry, the heading that names the
// target and states its own measure, so a check can pin one target's verdict without
// reading the entries nested inside it.
func entryHead(t *testing.T, stdout, heading string) string {
	t.Helper()
	head, _, _ := strings.Cut(entryOf(t, stdout, heading), "\n")
	return head
}

// statementHeading returns the report heading one source statement's result carries, so
// an expectation names the construct it is about instead of a hard-coded line.
func statementHeading(t *testing.T, source, anchor string) string {
	t.Helper()
	return fmt.Sprintf("statement, line %d:", lineOf(t, source, anchor))
}
