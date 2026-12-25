package main

import (
	"fmt"
	"strings"
	"testing"
)

// sequentialFixture is the shape the analysis lifts: two complete traversals over two
// distinct slice parameters, with constant straight-line work around them.
const sequentialFixture = `package demo

// Totals sums two slices in sequence.
func Totals(xs, ys []int) int {
	total := 0
	for range xs {
		total++
	}
	for range ys {
		total++
	}
	return total
}
`

// TestAnalyzeStatesTheSequentialSumWithBothSizes covers what the report says about a
// declaration whose inclusive time is the sum of two complete traversals.
//
// Reasoning: the bound is Θ(1 + n + m) over two independent lengths, so the size line
// names both parameter definitions rather than one of them, because a letter on its
// own names neither. The bound is a claim about the declaration, so it carries no loop
// record: no body entries, no nested counts, and no cumulative work at the
// declaration. Each loop keeps its own per-entry Θ(1 + n) proof, its own count over
// its own parameter, and the size of that proof, which is the symbol its own rule
// picked rather than the symbol the pair reserved.
func TestAnalyzeStatesTheSequentialSumWithBothSizes(t *testing.T) {
	workspace(t, map[string]string{"demo.go": sequentialFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}

	// The declaration is the first entry the report states, and the statement entries
	// that follow sit deeper than it, so the segment up to the first one is the
	// declaration's own block.
	first := strings.Index(stdout, "  statement, line ")
	if first < 0 {
		t.Fatalf("the report states no statement entry:\n%s", stdout)
	}
	declaration := flatten(stdout[:first])
	if !strings.Contains(declaration, fmt.Sprintf("func Totals, line %d: Θ(1 + n + m)",
		lineOf(t, sequentialFixture, "func Totals("))) {
		t.Errorf("the declaration does not state the sum:\n%s", declaration)
	}
	if !strings.Contains(declaration,
		"size: n = len(xs) and m = len(ys), measured over one invocation of the declaration") {
		t.Errorf("the declaration does not state both of its sizes:\n%s", declaration)
	}
	// The sum adds no record of its own: the declaration states no count, no nested
	// pair, and no cumulative figure.
	for _, forbidden := range []string{"body entries:", "nested counts:", "cumulative work:"} {
		if strings.Contains(declaration, forbidden) {
			t.Errorf("the declaration states %s, which the sum never proved:\n%s", forbidden, declaration)
		}
	}
	// Each loop keeps its own per-entry proof, its own size, and its own count over
	// its own parameter.
	for _, tc := range []struct{ anchor, definition string }{
		{"for range xs {", "n = len(xs)"},
		{"for range ys {", "n = len(ys)"},
	} {
		loop := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:",
			lineOf(t, sequentialFixture, tc.anchor))))
		if !strings.Contains(loop, "Θ(1 + n)") {
			t.Errorf("the loop at %q lost its own per-entry proof:\n%s", tc.anchor, loop)
		}
		if !strings.Contains(loop, tc.definition) {
			t.Errorf("the loop at %q does not state the size its own count is in (%s):\n%s",
				tc.anchor, tc.definition, loop)
		}
	}
}

// TestCheckProvesTheSequentialSumOverTheConstantBudget covers the QA outcome.
//
// Reasoning: an established additive bound of two lengths exceeds a constant budget, so
// the run reports one declaration over and exits with the needs-improvement status. The
// same declaration under no budget decides nothing and exits inconclusive, because a
// run that selected no policy compares nothing whatever the bound it holds is.
func TestCheckProvesTheSequentialSumOverTheConstantBudget(t *testing.T) {
	workspace(t, map[string]string{"demo.go": sequentialFixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q):\n%s", code, checkNeedsImprovement, stderr, stdout)
	}
	if !strings.Contains(stdout, "1 over") || !strings.Contains(stdout, "outcome: needs improvement") {
		t.Errorf("the run does not report a proven exceedance:\n%s", stdout)
	}
	if !strings.Contains(stdout, "Θ(1 + n + m)") {
		t.Errorf("the finding does not state the sum:\n%s", stdout)
	}
	if !strings.Contains(stdout, "n = len(xs) and m = len(ys), measured over one invocation of the declaration") {
		t.Errorf("the finding does not state both of its sizes:\n%s", stdout)
	}
	if !strings.Contains(stdout, "exceeds the O(1) per invocation budget selected with --max-time=constant") {
		t.Errorf("the finding does not name the budget it exceeds:\n%s", stdout)
	}

	plain, _, plainCode := execute(t, "check", "demo.go")
	if plainCode != checkInconclusive {
		t.Fatalf("exit code = %d, want %d:\n%s", plainCode, checkInconclusive, plain)
	}
	if !strings.Contains(plain, "budget: none selected") || !strings.Contains(plain, "outcome: inconclusive") {
		t.Errorf("a run with no budget states an outcome it did not reach:\n%s", plain)
	}
	// The size is a fact about the bound, so it is stated with no budget selected.
	if !strings.Contains(plain, "n = len(xs) and m = len(ys)") {
		t.Errorf("the unselected run does not state both sizes:\n%s", plain)
	}
}

// TestCheckProvesTwoPassesOverOneSliceOverTheConstantBudget covers the same rule at
// the command line for one slice traversed twice.
//
// Reasoning: the fixture counts each pass rather than summing values, and the two
// passes visit the same slice in sequence, so the bound stays a single linear size
// rather than a sum of two. It is still an established bound that grows, so the
// constant budget is exceeded by a proven declaration and the run exits with the
// needs-improvement status while stating that one size.
func TestCheckProvesTwoPassesOverOneSliceOverTheConstantBudget(t *testing.T) {
	const fixture = `package demo

// Two counts the same slice twice.
func Two(values []int) int {
	total := 0
	for range values {
		total++
	}
	for range values {
		total++
	}
	return total
}
`
	workspace(t, map[string]string{"demo.go": fixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q):\n%s", code, checkNeedsImprovement, stderr, stdout)
	}
	for _, want := range []string{"1 over", "outcome: needs improvement", "Θ(1 + n)",
		"n = len(values), measured over one invocation of the declaration",
		"exceeds the O(1) per invocation budget selected with --max-time=constant"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the run does not state %q:\n%s", want, stdout)
		}
	}
}
