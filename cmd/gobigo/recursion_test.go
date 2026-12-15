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
// function name cannot be shadowed by a sibling file. analyze states the bound and the
// size it grows in, dated at the invocation rather than at any loop entry, and explain
// adds the reason and the evidence behind it. The recursive call and the return around
// it stay unknown through the ordinary call rules.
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
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("analyze does not report %q:\n%s", want, stdout)
		}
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
	for _, want := range []string{
		"the inclusive cost per invocation is Θ(1 + log₂ N) where N = max(1, n)",
		"T(n) = T(⌊n/2⌋) + Θ(1) for n > 1 over a constant base case",
		"exactly ⌊log₂ N⌋ recursive edges and 1 + ⌊log₂ N⌋ invocations",
		"the call to Depth is not a supported operation",
	} {
		if !strings.Contains(flatten(stdout), want) {
			t.Errorf("explain does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(flatten(stdout), "halving counts") {
		t.Errorf("explain states a loop count for a recursion:\n%s", stdout)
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
// invocation, and no assumption, because the rule rests on nothing a sibling file could
// change. The statements inside keep their own unknown results, and strip removes exactly
// what annotate inserted.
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
	} {
		if !strings.Contains(block, want) {
			t.Errorf("the Depth summary lacks %q:\n%s", want, block)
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

// TestReadmeRecursionExampleIsTheRealOutput holds the README's recursion example to its
// claim that the two blocks are the actual source and the actual report the command
// produces over it.
//
// Reasoning: a documented example is the first thing a reader trusts and the last thing
// anyone re-runs, so the source is taken from the document itself and run here. The one
// difference the comparison allows is indentation, because Go source indents with tabs
// and the document indents its blocks with spaces.
func TestReadmeRecursionExampleIsTheRealOutput(t *testing.T) {
	const heading = "**One direct halving recursion costs logarithmic time.**"
	source := readmeBlock(t, heading, "go")
	report := readmeBlock(t, heading, "text")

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
		t.Errorf("the README excerpt is not what analyze produces.\nproduced:\n%s\ndocumented:\n%s", got, want)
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
		"No storage or stack bound is inferred for this shape yet",
	} {
		if !strings.Contains(flatten(usage), want) {
			t.Errorf("usage does not contain %q", want)
		}
	}
	if strings.Contains(flatten(usage), "general recursion") {
		t.Error("usage claims a general treatment of recursion the rule does not perform")
	}
}
