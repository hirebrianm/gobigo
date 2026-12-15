package main

import (
	"strings"
	"testing"
)

// spaceFixture is the declaration the CLI reports space for, beside one that states
// nothing. Length is the constant-time counterexample: its bound is supported and
// conditional, and its parameter is a slice, so no storage measure follows from it.
const spaceFixture = `package demo

// Twice doubles a scalar.
func Twice(x int) int {
	y := x + x
	return y
}

// Length reports a slice length.
func Length(xs []int) int {
	n := len(xs)
	return n
}
`

// TestAnalyzeReportsSpaceOnQualifyingDeclaration covers the one short line analyze
// prints per measure.
func TestAnalyzeReportsSpaceOnQualifyingDeclaration(t *testing.T) {
	workspace(t, map[string]string{"demo.go": spaceFixture})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func Twice,")
	for _, want := range []string{
		"additional space: Θ(1) per invocation",
		"output space: Θ(1) per invocation",
	} {
		if !strings.Contains(flatten(entry), want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
	// The two measures are distinct fields, and each is stated once.
	if count := strings.Count(entry, "additional space:"); count != 1 {
		t.Errorf("additional space is stated %d times, want once:\n%s", count, entry)
	}
	if count := strings.Count(entry, "output space:"); count != 1 {
		t.Errorf("output space is stated %d times, want once:\n%s", count, entry)
	}
	// analyze summarizes declarations only, so no space evidence block appears.
	if strings.Contains(stdout, "space evidence") {
		t.Errorf("analyze reported space evidence:\n%s", stdout)
	}
}

// TestAnalyzeLeavesSpaceOffOtherDeclarations keeps the fact on the declaration it
// was proved for. The constant-time sibling states nothing.
func TestAnalyzeLeavesSpaceOffOtherDeclarations(t *testing.T) {
	workspace(t, map[string]string{"demo.go": spaceFixture})
	stdout, _, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	if count := strings.Count(stdout, "additional space:"); count != 1 {
		t.Errorf("additional space is stated %d times over the file, want once:\n%s", count, stdout)
	}
	if count := strings.Count(stdout, "output space:"); count != 1 {
		t.Errorf("output space is stated %d times over the file, want once:\n%s", count, stdout)
	}
	if entry := entryOf(t, stdout, "func Length,"); strings.Contains(entry, "space") {
		t.Errorf("the constant-time sibling reports space:\n%s", entry)
	}
}

// TestExplainReportsSpaceEvidence covers what explain adds to the two measures.
func TestExplainReportsSpaceEvidence(t *testing.T) {
	workspace(t, map[string]string{"demo.go": spaceFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func Twice,")
	for _, want := range []string{
		"additional space: Θ(1) per invocation",
		"output space: Θ(1) per invocation",
		"space evidence:",
		"a fixed logical call frame plus fixed-width locals, excluding inputs and results",
		"one fixed-width scalar returned",
	} {
		if !strings.Contains(flatten(entry), want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
	// Neither measure leaks to a statement or an expression of the declaration, so
	// each is stated exactly once inside the entry.
	for _, label := range []string{"additional space:", "output space:"} {
		if count := strings.Count(entry, label); count != 1 {
			t.Errorf("%q is stated %d times inside the entry, want once:\n%s", label, count, entry)
		}
	}
}

// TestAnnotateCarriesBothSpaceMeasures covers the generated annotation.
//
// Reasoning: Twice is a proved scalar function, so its summary block states the two
// measures in the canonical order, after its Time and before nothing else. Length is
// the constant-time sibling whose storage is unproved, so neither measure reaches it,
// and no statement of either declaration carries one.
func TestAnnotateCarriesBothSpaceMeasures(t *testing.T) {
	workspace(t, map[string]string{"demo.go": spaceFixture})
	stdout, stderr, code := execute(t, "annotate", "--dry-run", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	// The preview is a unified diff, so every added line carries its own "+" prefix.
	block := strings.Join([]string{
		"+// gobigo:begin",
		"+// gobigo| Function: Twice",
		"+// gobigo| Time: Θ(1)",
		"+// gobigo| Additional space: Θ(1)",
		"+// gobigo| Output space: Θ(1)",
		"+// gobigo:end:sep",
	}, "\n")
	if !strings.Contains(stdout, block) {
		t.Errorf("the preview lacks the ordered summary block:\n%s\nwant\n%s", stdout, block)
	}
	for _, want := range []string{"Total space", "Stack space", "Cumulative allocation"} {
		if strings.Contains(stdout, want) {
			t.Errorf("the preview states %q, which no result supports:\n%s", want, stdout)
		}
	}
	// The unproved sibling states neither measure, so each appears once over the file.
	for _, label := range []string{"Additional space:", "Output space:"} {
		if count := strings.Count(stdout, label); count != 1 {
			t.Errorf("%q appears %d times in the preview, want once:\n%s", label, count, stdout)
		}
	}
}

// TestCheckIsUnchangedBySpace keeps the budget command out of the new fact. check
// reports declarations and their time bound only, so no space label reaches it.
func TestCheckIsUnchangedBySpace(t *testing.T) {
	workspace(t, map[string]string{"demo.go": spaceFixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")

	// Twice meets the budget. Length relies on built-in len and is inconclusive.
	if code != checkInconclusive || !strings.Contains(stdout, "1 within, 0 over, 1 inconclusive") {
		t.Fatalf("check returned %d, want partial evidence and exit 3: %s %s", code, stdout, stderr)
	}
	for _, label := range []string{"additional space", "output space", "space evidence", "logical storage"} {
		if strings.Contains(stdout, label) {
			t.Errorf("check reports %q:\n%s", label, stdout)
		}
	}
}
