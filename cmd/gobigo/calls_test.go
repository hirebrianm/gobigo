package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// leafFixture is the declaration pair the CLI expectations are reasoned against.
// Twice is a scalar leaf and Next calls it, so every claim the commands render about
// one of them belongs to that pair alone.
const leafFixture = `package demo

// Next adds one to the doubled value of x.
func Next(x int) int {
	return Twice(x) + 1
}

// Twice doubles a scalar.
func Twice(x int) int {
	return x + x
}
`

// TestAnalyzeAndExplainReportTheLeafCall covers the two read-only commands over a
// call of a scalar leaf.
//
// Reasoning: the leaf's own cost is an established Θ(1), so the call of it is one
// constant operand and the caller is established too, with no assumption because a
// function name cannot be shadowed by a sibling file. analyze states both bounds,
// and explain adds the call's reason and the evidence behind it, which names the
// callee the checker resolved.
func TestAnalyzeAndExplainReportTheLeafCall(t *testing.T) {
	workspace(t, map[string]string{"demo.go": leafFixture})

	stdout, stderr, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("analyze: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("analyze stderr = %q, want empty", stderr)
	}
	for _, want := range []string{
		"func Next, line " + fmt.Sprint(lineOf(t, leafFixture, "func Next")) + ": Θ(1)",
		"func Twice, line " + fmt.Sprint(lineOf(t, leafFixture, "func Twice")) + ": Θ(1)",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("analyze does not report %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "conditional") {
		t.Errorf("analyze states a condition on an established bound:\n%s", stdout)
	}

	stdout, stderr, code = execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("explain: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("explain stderr = %q, want empty", stderr)
	}
	for _, want := range []string{
		"call of the scalar leaf Twice, whose own inclusive cost is Θ(1) per invocation",
		"the checker resolved the callee to the function object this file declares as Twice",
		"that declaration is a scalar leaf",
	} {
		if !strings.Contains(flatten(stdout), want) {
			t.Errorf("explain does not contain %q:\n%s", want, stdout)
		}
	}
}

// TestCheckPassesBothFunctionsOfALeafCall covers the budget over the pair.
//
// Reasoning: both bounds are established, unconditional Θ(1), so the constant budget
// evaluates both against O(1) and passes. Neither rests on a precondition, which is
// what separates this from a conditional read.
func TestCheckPassesBothFunctionsOfALeafCall(t *testing.T) {
	workspace(t, map[string]string{"demo.go": leafFixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")

	if code != exitSuccess {
		t.Fatalf("check: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	for _, want := range []string{
		"2 within, 0 over, 0 inconclusive (2 established, 0 conditional, 0 unknown)",
		"outcome: pass",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("check does not contain %q:\n%s", want, stdout)
		}
	}
}

// TestGuideLeafCallExampleIsTheRealOutput holds the analysis guide's leaf-call example to
// its claim that the two blocks are the actual source and the actual report the
// command produces over it.
//
// Reasoning: a documented example is the first thing a reader trusts and the last
// thing anyone re-runs, so the source is taken from the document itself and run here.
// The one difference the comparison allows is indentation, because Go source indents
// with tabs and the document indents its blocks with spaces.
func TestGuideLeafCallExampleIsTheRealOutput(t *testing.T) {
	const heading = "**A direct call to a scalar leaf carries its cost.**"
	source := analysisGuideBlock(t, heading, "go")
	report := analysisGuideBlock(t, heading, "text")

	workspace(t, map[string]string{"call.go": strings.ReplaceAll(source, "    ", "\t")})
	stdout, stderr, code := execute(t, "analyze", "call.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	start := strings.Index(stdout, "call.go")
	if start < 0 {
		t.Fatalf("missing call.go in analyze output: %q", stdout)
	}
	if got, want := stdout[start:], report; got != want {
		t.Errorf("the analysis guide excerpt is not what analyze produces.\nproduced:\n%s\ndocumented:\n%s", got, want)
	}
}

// Check the guide's example and its output together.
func TestGuideMethodLeafCallExampleIsTheRealOutput(t *testing.T) {
	const heading = "**A direct call to a scalar value-receiver method leaf carries its cost.**"
	source := analysisGuideBlock(t, heading, "go")
	report := analysisGuideBlock(t, heading, "text")

	workspace(t, map[string]string{"call.go": strings.ReplaceAll(source, "    ", "\t")})
	stdout, stderr, code := execute(t, "analyze", "call.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	start := strings.Index(stdout, "call.go")
	if start < 0 {
		t.Fatalf("missing call.go in analyze output: %q", stdout)
	}
	if got, want := stdout[start:], report; got != want {
		t.Errorf("the analysis guide excerpt is not what analyze produces.\nproduced:\n%s\ndocumented:\n%s", got, want)
	}
}

// TestAnnotateCarriesTheLeafCallAndStripRemovesIt covers the annotation of the pair
// and that stripping the file restores the source byte for byte.
//
// Reasoning: each declaration is annotated on its own, so both summary blocks carry
// an established Θ(1) and neither carries an assumption. Nothing else in the file is
// annotated, and strip removes exactly what annotate inserted.
func TestAnnotateCarriesTheLeafCallAndStripRemovesIt(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": leafFixture})
	path := filepath.Join(root, "demo.go")

	if _, stderr, code := execute(t, "annotate", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	for _, symbol := range []string{"Next", "Twice"} {
		block := summaryBlock(t, annotated, "// gobigo| Function: "+symbol+"\n")
		if !strings.Contains(block, "// gobigo| Time: Θ(1)\n") {
			t.Errorf("the %s summary lacks the established bound:\n%s", symbol, block)
		}
		if strings.Contains(block, "Assumptions") {
			t.Errorf("the %s summary states an assumption:\n%s", symbol, block)
		}
	}

	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != leafFixture {
		t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, leafFixture)
	}
}

// TestHelpDescribesTheLeafCall covers what the help claims about calls.
//
// The help must distinguish direct scalar leaves and scalar value-receiver
// method leaves from arbitrary calls, without claiming a general propagation
// the rule does not perform or that every method call stays unknown.
func TestHelpDescribesTheLeafCall(t *testing.T) {
	for _, want := range []string{
		"A direct call to a scalar leaf takes Θ(1)",
		"evaluating each argument has established constant cost",
		"a direct call to a scalar value-receiver method leaf on a plain scalar receiver",
		"Calls to wrappers, other methods and closures remain unknown",
	} {
		if !strings.Contains(flatten(usage), want) {
			t.Errorf("usage does not contain %q", want)
		}
	}
	if strings.Contains(flatten(usage), "propagates supported function costs") {
		t.Error("usage claims a general propagation the rule does not perform")
	}
	if strings.Contains(flatten(usage), "Calls to wrappers, methods and closures remain unknown") {
		t.Error("usage still claims every method call stays unknown")
	}
}

// TestSkipCheckExemptsTheCallerAndStillReportsTheLeaf covers an excluded caller.
//
// Reasoning: a directive removes a unit from evaluation and changes nothing the
// analysis reports about its cost. The caller is therefore listed as excluded and
// the leaf is still evaluated on its own bound, which is what shows an exemption is
// not a cost and that one declaration's exclusion never reaches its callee.
func TestSkipCheckExemptsTheCallerAndStillReportsTheLeaf(t *testing.T) {
	const skipped = `package demo

//gobigo:skip-check the doubling is required by an external contract
//
// Next adds one to the doubled value of x.
func Next(x int) int {
	return Twice(x) + 1
}

// Twice doubles a scalar.
func Twice(x int) int {
	return x + x
}
`
	workspace(t, map[string]string{"demo.go": skipped})
	stdout, _, code := execute(t, "check", "--max-time=constant", "demo.go")

	if code != exitSuccess {
		t.Fatalf("check returned %d, want %d:\n%s", code, exitSuccess, stdout)
	}
	for _, want := range []string{
		"func Twice",
		"func Next, line " + fmt.Sprint(lineOf(t, skipped, "func Next")) + ": excluded by directive",
		"1 within, 0 over, 0 inconclusive",
		"1 declaration excluded by directive",
	} {
		if !strings.Contains(flatten(stdout), want) {
			t.Errorf("check does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "2 within") {
		t.Errorf("check evaluated the excluded caller:\n%s", stdout)
	}
}
