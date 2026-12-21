package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// bitsFixture is the reference wrapper the CLI expectations are reasoned against.
// Its body is one modeled call, so every claim the commands render belongs to it.
const bitsFixture = `package demo

import "math/bits"

// Count reports how many bits of x are set.
func Count(x uint64) int {
	return bits.OnesCount64(x)
}
`

// bitsAssumption is the one precondition a modeled call carries, restated here
// rather than shared with the rules so a change to the wording fails a test.
const bitsAssumption = "the import of math/bits was not loaded, so the model assumes math/bits.OnesCount64 " +
	"has the standard signature of one uint64 argument and one int result and takes Θ(1) under the " +
	"fixed-width model"

// TestAnalyzeAndExplainReportTheModeledOperation covers the two read-only commands
// over a modeled call.
//
// Reasoning: the import is never loaded, so the bound is conditional and the
// assumption names its path, the operation and its standard signature. analyze
// states the bound and the condition and keeps the import in its limitations
// block. explain adds the call's own reason and the four pieces of evidence
// behind it, and the import stays visible there too.
func TestAnalyzeAndExplainReportTheModeledOperation(t *testing.T) {
	workspace(t, map[string]string{"bits.go": bitsFixture})

	stdout, stderr, code := execute(t, "analyze", "bits.go")
	if code != exitSuccess {
		t.Fatalf("analyze: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("analyze stderr = %q, want empty", stderr)
	}
	declaration := "func Count, line " + fmt.Sprint(lineOf(t, bitsFixture, "func Count")) + ": Θ(1) (conditional)"
	if !strings.Contains(stdout, declaration) {
		t.Errorf("analyze does not report the declaration, missing %q:\n%s", declaration, stdout)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"conditional on: " + bitsAssumption,
		"imports were not loaded: math/bits",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("analyze does not contain %q:\n%s", want, stdout)
		}
	}

	stdout, stderr, code = execute(t, "explain", "bits.go")
	if code != exitSuccess {
		t.Fatalf("explain: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("explain stderr = %q, want empty", stderr)
	}
	offset := strings.Index(bitsFixture, "bits.OnesCount64(x)")
	lineStart := strings.LastIndex(bitsFixture[:offset], "\n") + 1
	expression := fmt.Sprintf("expression, line %d:%d: Θ(1) (conditional)",
		lineOf(t, bitsFixture, "bits.OnesCount64(x)"), offset-lineStart+1)
	for _, want := range []string{
		expression,
		"call of the modeled math/bits.OnesCount64 operation on a fixed-width operand",
		"the checker bound the qualifier of this selector to the package this file imports as math/bits",
		"the selection names OnesCount64, one of the two math/bits operations the rules model",
		"the declaration of Count is one named uint64 parameter and one unnamed int result",
		"the argument x is the parameter itself by the checker's own object",
		bitsAssumption,
		"imports were not loaded: math/bits",
	} {
		if !strings.Contains(flatten(stdout), want) {
			t.Errorf("explain does not contain %q:\n%s", want, stdout)
		}
	}
}

// TestGuideModeledExampleIsTheRealOutput holds the analysis guide's modeled example to its
// claim that the two blocks are the actual source and the actual report the command
// produces over it.
//
// Reasoning: a documented example is the first thing a reader trusts and the last
// thing anyone re-runs, so the source is taken from the document itself and run
// through analyze here. The one difference the comparison allows is indentation,
// because Go source indents with tabs and the document indents its blocks with
// spaces. Everything after the file name is compared exactly, the limitations
// block included, because that block is what keeps the unloaded import visible.
func TestGuideModeledExampleIsTheRealOutput(t *testing.T) {
	const heading = "**A modeled operation of an unloaded import is conditional.**"
	source := analysisGuideBlock(t, heading, "go")
	report := analysisGuideBlock(t, heading, "text")

	workspace(t, map[string]string{"bits.go": strings.ReplaceAll(source, "    ", "\t")})
	stdout, stderr, code := execute(t, "analyze", "bits.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	start := strings.Index(stdout, "bits.go")
	if start < 0 {
		t.Fatalf("missing bits.go in analyze output: %q", stdout)
	}
	if got, want := stdout[start:], report; got != want {
		t.Errorf("the analysis guide excerpt is not what analyze produces.\nproduced:\n%s\ndocumented:\n%s", got, want)
	}
}

// TestCheckLeavesTheModeledDeclarationInconclusive keeps the budget command honest
// about a conditional bound.
//
// Reasoning: the modeled bound rests on the standard library signature the model
// assumes, which this file cannot settle, so the budget neither passes the
// declaration nor reports it as over. The run evaluated nothing against the policy
// and decides nothing, which is the inconclusive outcome. The file's limitations
// block states the exception the model earns, because one operation of the import
// did earn a bound.
func TestCheckLeavesTheModeledDeclarationInconclusive(t *testing.T) {
	workspace(t, map[string]string{"bits.go": bitsFixture})
	stdout, _, code := execute(t, "check", "--max-time=constant", "bits.go")

	if code != checkInconclusive {
		t.Fatalf("check returned %d, want %d:\n%s", code, checkInconclusive, stdout)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"conditional bound, not established: it rests on " + bitsAssumption,
		"imports were not loaded: 1 import; modeled operations contribute to conditional bounds and all " +
			"other import-dependent work is unknown",
		"0 within, 0 over, 1 inconclusive",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("check does not contain %q:\n%s", want, stdout)
		}
	}
}

// TestCheckKeepsTheBlanketClaimWithoutAModeledCall covers the other side of that
// sentence.
//
// Reasoning: the exception is stated only where a rule did model an operation of
// the import. A file that imports the same package and calls nothing modeled keeps
// the blanket claim, so the wording is not a standing disclaimer.
func TestCheckKeepsTheBlanketClaimWithoutAModeledCall(t *testing.T) {
	workspace(t, map[string]string{"bits.go": `package demo

import "math/bits"

// Count returns x unchanged.
func Count(x uint64) uint64 {
	return x
}
`})
	stdout, _, code := execute(t, "check", "--max-time=constant", "bits.go")
	if code != exitSuccess {
		t.Fatalf("check: code = %d, want %d:\n%s", code, exitSuccess, stdout)
	}
	flat := flatten(stdout)
	want := "imports were not loaded: 1 import; every operation that depends on one is unknown"
	if !strings.Contains(flat, want) {
		t.Errorf("check does not contain %q:\n%s", want, stdout)
	}
	if strings.Contains(flat, "modeled operations contribute to conditional bounds") {
		t.Errorf("check states a modeled exception for a file with no modeled call:\n%s", stdout)
	}
}

// TestUnmodeledSiblingStaysUnknown covers an operation of the modeled package the
// rules do not model.
//
// Reasoning: the model holds two operations and nothing else, and an unrecognized
// selector keeps the ordinary unresolved-selector result rather than a reason of
// its own. The declaration states no bound.
func TestUnmodeledSiblingStaysUnknown(t *testing.T) {
	workspace(t, map[string]string{"bits.go": `package demo

import "math/bits"

// Count reverses the low eight bits of x.
func Count(x uint64) uint8 {
	return bits.Reverse8(x)
}
`})
	stdout, _, code := execute(t, "analyze", "bits.go")
	if code != exitSuccess {
		t.Fatalf("analyze: code = %d, want %d", code, exitSuccess)
	}
	flat := flatten(stdout)
	if !strings.Contains(flat, "call through Reverse8 is not resolved to a supported operation") {
		t.Errorf("analyze does not give the unmodeled operation its ordinary result:\n%s", stdout)
	}
	if strings.Contains(flat, "Θ(1)") {
		t.Errorf("analyze reports a bound for an unmodeled operation:\n%s", stdout)
	}
	if strings.Contains(flat, "modeled operations contribute to conditional bounds") {
		t.Errorf("the limitations block states a modeled exception for an unmodeled operation:\n%s", stdout)
	}
}

// TestAnnotateCarriesTheModeledAssumptionAndStripRemovesIt covers the annotation of
// a modeled call and that stripping the file restores the source byte for byte.
//
// Reasoning: the declaration's summary states the bound and the one assumption it
// rests on, and the statement beside the call carries the same pair. Nothing else
// in the file is annotated, and strip removes exactly what annotate inserted.
func TestAnnotateCarriesTheModeledAssumptionAndStripRemovesIt(t *testing.T) {
	root := workspace(t, map[string]string{"bits.go": bitsFixture})
	path := filepath.Join(root, "bits.go")

	if _, stderr, code := execute(t, "annotate", "bits.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	block := summaryBlock(t, annotated, "// gobigo| Function: Count\n")
	for _, line := range []string{
		"// gobigo| Time: Θ(1) (conditional)",
		"// gobigo| Assumptions: the import of math/bits was not loaded, so the model assumes",
		"// gobigo+ result and takes Θ(1) under the fixed-width model",
	} {
		if !strings.Contains(block, line) {
			t.Errorf("the summary lacks %q:\n%s", line, block)
		}
	}
	if count := strings.Count(annotated, "// gobigo| Assumptions: the import of math/bits"); count != 2 {
		t.Errorf("the assumption is stated %d times in the file, want twice:\n%s", count, annotated)
	}

	if _, stderr, code := execute(t, "strip", "bits.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != bitsFixture {
		t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, bitsFixture)
	}
}
