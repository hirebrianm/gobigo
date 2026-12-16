package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// capacityFixture is the declaration the CLI expectations are reasoned against. Its
// whole body is one capacity read, so every claim the commands render belongs to it.
const capacityFixture = `package demo

// Capacity reports the longest slice xs can be resliced to without allocating.
func Capacity(xs []int) int {
	capacity := cap(xs)
	return capacity
}
`

// TestAnalyzeAndExplainReportTheCapRead covers the two read-only commands over a
// capacity read.
//
// Reasoning: the read is one load of a fixed descriptor field, so the declaration
// reports Θ(1), and it reports it conditionally because a sibling file of the package
// could declare cap. analyze states the bound and the condition, and explain adds the
// expression's own reason and the two pieces of evidence behind it, the checker's
// resolution and the descriptor read itself.
func TestAnalyzeAndExplainReportTheCapRead(t *testing.T) {
	workspace(t, map[string]string{"demo.go": capacityFixture})

	stdout, stderr, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("analyze: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("analyze stderr = %q, want empty", stderr)
	}
	declaration := "func Capacity, line " + fmt.Sprint(lineOf(t, capacityFixture, "func Capacity")) +
		": Θ(1) (conditional)"
	if !strings.Contains(stdout, declaration) {
		t.Errorf("analyze does not report the declaration, missing %q:\n%s", declaration, stdout)
	}
	if want := "conditional on: the predeclared cap is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"; !strings.Contains(flatten(stdout), want) {
		t.Errorf("analyze does not state the cap condition, missing %q:\n%s", want, stdout)
	}

	stdout, stderr, code = execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("explain: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("explain stderr = %q, want empty", stderr)
	}
	// The read's own position, taken from the fixture so the expectation follows it.
	offset := strings.Index(capacityFixture, "cap(xs)")
	lineStart := strings.LastIndex(capacityFixture[:offset], "\n") + 1
	expression := fmt.Sprintf("expression, line %d:%d: Θ(1) (conditional)",
		lineOf(t, capacityFixture, "cap(xs)"), offset-lineStart+1)
	for _, want := range []string{
		expression,
		"cap of a slice, conditional on the predeclared built-in not being shadowed elsewhere in the package",
		"cap resolved to the predeclared built-in by the checker",
		"the capacity is one fixed-width field of the slice descriptor, read in place",
		"conditional on: the predeclared cap is not shadowed by a declaration in another file of the " +
			"same package, which this analysis cannot read",
	} {
		if !strings.Contains(flatten(stdout), want) {
			t.Errorf("explain does not contain %q:\n%s", want, stdout)
		}
	}
}

// TestGuideCapacityExampleIsTheRealOutput holds the analysis guide's capacity example to its
// claim that the two blocks are the actual source and the actual report the command
// produces over it.
//
// Reasoning: a documented example is the first thing a reader trusts and the last
// thing anyone re-runs, so the source is taken from the document itself and run
// through analyze here. The one difference the comparison allows is indentation,
// because Go source indents with tabs and the document indents its blocks with spaces.
// The bound and the condition are compared exactly.
func TestGuideCapacityExampleIsTheRealOutput(t *testing.T) {
	const heading = "**A capacity read is one descriptor load.**"
	source := analysisGuideBlock(t, heading, "go")
	report := analysisGuideBlock(t, heading, "text")

	workspace(t, map[string]string{"capacity.go": strings.ReplaceAll(source, "    ", "\t")})
	stdout, stderr, code := execute(t, "analyze", "capacity.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	// The report opens with the model that bounds it, which the document leaves out
	// of this excerpt.
	start := strings.Index(stdout, "capacity.go")
	if start < 0 {
		t.Fatalf("missing capacity.go in analyze output: %q", stdout)
	}
	excerpt := stdout[start:]
	if got, want := excerpt, report; got != want {
		t.Errorf("the analysis guide excerpt is not what analyze produces.\nproduced:\n%s\ndocumented:\n%s", got, want)
	}
}

// TestAnnotateStatesBothDescriptorReadsByName covers the summary of a declaration that
// reads both descriptor fields.
//
// Reasoning: the two reads rest on two preconditions, so the summary states both, each
// once and by name. A precondition that names no built-in would leave a reader to work
// out which read it covers.
func TestAnnotateStatesBothDescriptorReadsByName(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": `package demo

func Both(xs []int) int {
	return len(xs) + cap(xs)
}
`})

	if _, stderr, code := execute(t, "annotate", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	block := summaryBlock(t, readFileString(t, filepath.Join(root, "demo.go")), "// gobigo| Function: Both\n")
	for _, want := range []string{
		"the predeclared len is not shadowed",
		"the predeclared cap is not shadowed",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("the summary lacks %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, "the predeclared name is not shadowed") {
		t.Errorf("the summary states a precondition that names no built-in:\n%s", block)
	}
}

// TestCheckLeavesTheCapDeclarationInconclusive keeps the budget command honest about
// a conditional bound.
//
// Reasoning: the capacity read rests on a precondition this file cannot settle, so
// the budget neither passes the declaration nor reports it as over. The run evaluated
// nothing against the policy and decides nothing, which is the inconclusive outcome.
func TestCheckLeavesTheCapDeclarationInconclusive(t *testing.T) {
	workspace(t, map[string]string{"demo.go": capacityFixture})
	stdout, _, code := execute(t, "check", "--max-time=constant", "demo.go")

	if code != checkInconclusive {
		t.Fatalf("check returned %d, want %d:\n%s", code, checkInconclusive, stdout)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"conditional bound, not established: it rests on the predeclared cap is not shadowed by a " +
			"declaration in another file of the same package, which this analysis cannot read",
		"0 within, 0 over, 1 inconclusive",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("check does not contain %q:\n%s", want, stdout)
		}
	}
}

// TestAnnotateCarriesTheCapAndStripRemovesIt covers the annotation of a capacity read
// and that stripping the file restores the source byte for byte.
//
// Reasoning: the declaration's summary states the bound and the one condition it
// rests on, and the statement beside the capacity read carries the same pair. Nothing
// else in the file is annotated, and strip removes exactly what annotate inserted.
func TestAnnotateCarriesTheCapAndStripRemovesIt(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": capacityFixture})
	path := filepath.Join(root, "demo.go")

	if _, stderr, code := execute(t, "annotate", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	block := summaryBlock(t, annotated, "// gobigo| Function: Capacity\n")
	for _, line := range []string{
		"// gobigo| Time: Θ(1) (conditional)",
		"// gobigo| Assumptions: the predeclared cap is not shadowed by a declaration in another file of the",
	} {
		if !strings.Contains(block, line) {
			t.Errorf("the summary lacks %q:\n%s", line, block)
		}
	}
	if count := strings.Count(annotated, "// gobigo| Assumptions: the predeclared cap"); count != 2 {
		t.Errorf("the cap condition is stated %d times in the file, want twice:\n%s", count, annotated)
	}

	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != capacityFixture {
		t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, capacityFixture)
	}
}
