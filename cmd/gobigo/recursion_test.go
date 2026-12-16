package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// recursionFixture is the one direct halving recursion the commands are reasoned
// against. A base case returns at once and one closing return adds one to the call of
// the same function on half of the declaration's own parameter.
const recursionFixture = `package demo

// Depth counts the halvings of n down to one.
func Depth(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Depth(n/2)
}
`

// TestAnalyzeAndExplainReportTheHalvingRecursion covers the two read-only commands
// over the recursion.
//
// Reasoning: the recurrence unrolls into ⌊log₂ N⌋ edges plus the invocation that closes
// them, so the declaration is Θ(1 + log₂ N) per invocation with no assumption, because a
// function name cannot be shadowed by a sibling file. Its storage is the same shape's frame
// count, so analyze states the three measures beside the bound and explain adds the reason,
// the evidence, and the exact frame count beside the asymptotic measure. The recursive call
// and the return around it stay unknown through the ordinary call rules.
func TestAnalyzeAndExplainReportTheHalvingRecursion(t *testing.T) {
	workspace(t, map[string]string{"demo.go": recursionFixture})

	stdout, stderr, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("analyze: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("analyze stderr = %q, want empty", stderr)
	}
	for _, want := range []string{
		"func Depth, line " + fmt.Sprint(lineOf(t, recursionFixture, "func Depth")) + ": Θ(1 + log₂ N)",
		"size: N = max(1, n), measured over one invocation of the declaration",
		"additional space: Θ(1 + log₂ N) per invocation",
		"output space: Θ(1) per invocation",
		"stack space: Θ(1 + log₂ N) per invocation",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("analyze does not report %q:\n%s", want, stdout)
		}
	}
	for _, label := range []string{"additional space:", "output space:", "stack space:"} {
		if count := strings.Count(stdout, label); count != 1 {
			t.Errorf("%s is stated %d times, want once:\n%s", label, count, stdout)
		}
	}
	if strings.Contains(stdout, "space evidence") {
		t.Errorf("analyze reported space evidence:\n%s", stdout)
	}
	if strings.Contains(stdout, "conditional") || strings.Contains(stdout, "loop entry") {
		t.Errorf("analyze states a condition or a loop entry on an established invocation bound:\n%s", stdout)
	}

	stdout, stderr, code = execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("explain: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("explain stderr = %q, want empty", stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"the inclusive cost per invocation is Θ(1 + log₂ N) where N = max(1, n)",
		"T(n) = T(⌊n/2⌋) + Θ(1) for n > 1 over a constant base case",
		"exactly ⌊log₂ N⌋ recursive edges and 1 + ⌊log₂ N⌋ invocations",
		"the call to Depth is not a supported operation",
		"additional space: Θ(1 + log₂ N) per invocation",
		"output space: Θ(1) per invocation",
		"stack space: Θ(1 + log₂ N) per invocation",
		"space evidence:",
		// The evidence states what the frame count establishes, and the base case is
		// counted rather than waited on.
		"only a non-base frame waits on a child",
		"the base frame has no child",
		"the peak is exactly 1 + ⌊log₂ N⌋ logical frames including the base, each of a fixed size",
		"that peak is the record's Θ(1 + log₂ N) logical stack space",
		"whose output is Θ(1)",
		"the model counts logical frames and predicts no physical stack bytes",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("explain does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(flat, "halving counts") {
		t.Errorf("explain states a loop count for a recursion:\n%s", stdout)
	}
}

// TestStackSpaceStaysWithTheRecursion covers the commands over a file that holds an ordinary
// iterative halving beside the recursion.
//
// Reasoning: the frame count follows from one recursive shape and from no other. The iterative
// halving proves its own logarithmic time and states no storage at all, so no stack field reaches
// its entry, while the recursion keeps all three of its own.
func TestStackSpaceStaysWithTheRecursion(t *testing.T) {
	const source = recursionFixture + `
// Loop halves n until the guard fails.
func Loop(n int) int {
	for n > 1 {
		n = n / 2
	}
	return n
}
`
	workspace(t, map[string]string{"demo.go": source})

	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("explain: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if entry := entryOf(t, stdout, "func Loop,"); strings.Contains(entry, "stack space") {
		t.Errorf("the iterative halving reports a stack measure:\n%s", entry)
	}
	if entry := entryOf(t, stdout, "func Depth,"); !strings.Contains(entry, "stack space:") {
		t.Errorf("the recursion reports no stack measure:\n%s", entry)
	}
}

// TestCheckReportsTheHalvingRecursionOverBudget covers the budget over the recursion.
//
// Reasoning: the bound is established and grows with an input size, so it is a proven
// exceedance of the constant budget and the run reports needs improvement. With no budget
// selected nothing is evaluated and the run is inconclusive instead.
func TestCheckReportsTheHalvingRecursionOverBudget(t *testing.T) {
	workspace(t, map[string]string{"demo.go": recursionFixture})

	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("check: code = %d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
	}
	for _, want := range []string{
		"0 within, 1 over, 0 inconclusive (1 established, 0 conditional, 0 unknown)",
		"outcome: needs improvement",
		"exceeds the O(1) per invocation budget",
	} {
		if !strings.Contains(flatten(stdout), want) {
			t.Errorf("check does not contain %q:\n%s", want, stdout)
		}
	}

	stdout, _, code = execute(t, "check", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("bare check: code = %d, want %d", code, checkInconclusive)
	}
	if !strings.Contains(flatten(stdout), "outcome: inconclusive") {
		t.Errorf("a bare check is not inconclusive:\n%s", stdout)
	}
}

// TestAnnotateCarriesTheRecursionSizeAndStripRemovesIt covers the annotation of the
// recursion and that stripping the file restores the source byte for byte.
//
// Reasoning: the declaration summary carries the size its bound grows in, dated at the
// invocation, the three storage measures in field order, and no assumption, because the rule
// rests on nothing a sibling file could change. The statements inside keep their own unknown
// results, and strip removes exactly what annotate inserted.
func TestAnnotateCarriesTheRecursionSizeAndStripRemovesIt(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": recursionFixture})
	path := filepath.Join(root, "demo.go")

	if _, stderr, code := execute(t, "annotate", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	block := summaryBlock(t, annotated, "// gobigo| Function: Depth\n")
	for _, want := range []string{
		"// gobigo| Input size: N = max(1, n)\n",
		"// gobigo| Time: Θ(1 + log₂ N)\n",
		"// gobigo| Additional space: Θ(1 + log₂ N)\n",
		"// gobigo| Output space: Θ(1)\n",
		"// gobigo| Stack space: Θ(1 + log₂ N)\n",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("the Depth summary lacks %q:\n%s", want, block)
		}
	}
	// Stack space is a v1 field that follows Output space in the block.
	output := strings.Index(block, "// gobigo| Output space:")
	stack := strings.Index(block, "// gobigo| Stack space:")
	if output < 0 || stack < output {
		t.Errorf("Stack space does not follow Output space:\n%s", block)
	}
	for _, label := range []string{"Total space", "Cumulative allocation", "Peak retained"} {
		if strings.Contains(block, label) {
			t.Errorf("the Depth summary states %s, which no proof of this shape establishes:\n%s", label, block)
		}
	}
	if strings.Contains(block, "at loop entry") || strings.Contains(block, "Assumptions") {
		t.Errorf("the Depth summary states a loop entry or an assumption:\n%s", block)
	}

	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != recursionFixture {
		t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, recursionFixture)
	}
}

// TestGuideRecursionExampleIsTheRealOutput holds the analysis guide's recursion example to its
// claim that the two blocks are the actual source and the actual report the command
// produces over it.
//
// Reasoning: a documented example is the first thing a reader trusts and the last thing
// anyone re-runs, so the source is taken from the document itself and run here. The one
// difference the comparison allows is indentation, because Go source indents with tabs
// and the document indents its blocks with spaces.
func TestGuideRecursionExampleIsTheRealOutput(t *testing.T) {
	const heading = "**One direct halving recursion costs logarithmic time.**"
	source := analysisGuideBlock(t, heading, "go")
	report := analysisGuideBlock(t, heading, "text")

	workspace(t, map[string]string{"recursion.go": strings.ReplaceAll(source, "    ", "\t")})
	stdout, stderr, code := execute(t, "analyze", "recursion.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	start := strings.Index(stdout, "recursion.go")
	if start < 0 {
		t.Fatalf("missing recursion.go in analyze output: %q", stdout)
	}
	if got, want := stdout[start:], report; got != want {
		t.Errorf("the analysis guide excerpt is not what analyze produces.\nproduced:\n%s\ndocumented:\n%s", got, want)
	}
}

// TestHelpDescribesTheHalvingRecursion covers what the help claims about recursion.
//
// Reasoning: the help is the first statement of what the analysis does, so it has to
// name the one recursion the rule covers, say what the bound is and what it leaves
// alone. A help text that claimed a general treatment of recursion would overstate the
// rule.
func TestHelpDescribesTheHalvingRecursion(t *testing.T) {
	for _, want := range []string{
		"one direct halving recursion",
		"Θ(1 + log₂ N) per invocation",
		"Θ(1) output space and Θ(1 + log₂ N) stack space per invocation",
		"The stack measure counts logical frames and no physical bytes",
	} {
		if !strings.Contains(flatten(usage), want) {
			t.Errorf("usage does not contain %q", want)
		}
	}
	if strings.Contains(flatten(usage), "general recursion") {
		t.Error("usage claims a general treatment of recursion the rule does not perform")
	}
}
