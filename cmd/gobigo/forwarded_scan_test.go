package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// forwardedScanFixture pairs a scan loop with the complete-sum helper it forwards to.
// The parameters are named n and m, the first two letters a pair would otherwise take,
// so the proof states its sizes in the letters the pair assigns instead: p counts the
// ranged m and q the scanned n.
const forwardedScanFixture = `package demo

// total sums one slice in a single complete traversal.
func total(xs []int) int {
	sum := 0
	for _, v := range xs {
		sum += v
	}
	return sum
}

// Work adds one total to a count, once per entry of m.
func Work(n []int, m []bool) int {
	count := 0
	for range m {
		count += total(n)
	}
	return count
}
`

// TestExplainStatesTheScanLoopsBodyCount covers what the report says about the scan
// loop's own traversal count.
func TestExplainStatesTheScanLoopsBodyCount(t *testing.T) {
	workspace(t, map[string]string{"demo.go": forwardedScanFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}

	// declarationEntry stops at the first nested entry, so both assertions hold on the
	// declaration's own lines and not on any statement reported beneath it.
	declaration := flatten(declarationEntry(stdout, fmt.Sprintf("func Work, line %d:",
		lineOf(t, forwardedScanFixture, "func Work("))))
	if !strings.Contains(declaration, fmt.Sprintf("func Work, line %d: Θ(1 + p·(q + 1))",
		lineOf(t, forwardedScanFixture, "func Work("))) {
		t.Errorf("the declaration does not state the product:\n%s", declaration)
	}
	if !strings.Contains(declaration,
		"size: p = len(m) and q = len(n), measured over one invocation of the declaration") {
		t.Errorf("the declaration does not state both of its sizes:\n%s", declaration)
	}

	loop := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:2:",
		lineOf(t, forwardedScanFixture, "for range m {"))))
	for _, want := range []string{
		"Θ(1 + p·(q + 1))",
		"body entries: exactly p per entry into this loop, where p = len(m) is the length " +
			"the slice held at range entry, and a nil or empty slice gives zero",
	} {
		if !strings.Contains(loop, want) {
			t.Errorf("Work's range does not state %q:\n%s", want, loop)
		}
	}

	// Cut the addition's entry before the expression entry reported beneath it, so the
	// bound and size tested are the addition's own and not the call's.
	addition := entryOf(t, stdout, fmt.Sprintf("statement, line %d:3:",
		lineOf(t, forwardedScanFixture, "count += total(n)")))
	addition, _, _ = strings.Cut(flatten(addition), "expression, line ")
	if !strings.Contains(addition, fmt.Sprintf("statement, line %d:3: Θ(1 + q)",
		lineOf(t, forwardedScanFixture, "count += total(n)"))) ||
		!strings.Contains(addition, "size: q = len(n), measured over one execution of the target") {
		t.Errorf("the addition does not state its own bound over the scanned size:\n%s", addition)
	}
	if strings.Contains(addition, "body entries:") {
		t.Errorf("the addition states a count that belongs to the enclosing range:\n%s", addition)
	}
	// One entry in the whole report counts p, and it is the range's.
	if count := strings.Count(stdout, "exactly p per entry"); count != 1 {
		t.Errorf("the report states exactly p entries %d times, want once:\n%s", count, stdout)
	}
}

// TestCheckEvaluatesTheScanLoopAndItsHelper covers the QA outcome over the two proved
// bounds under the constant budget: both are established and both report over.
func TestCheckEvaluatesTheScanLoopAndItsHelper(t *testing.T) {
	workspace(t, map[string]string{"demo.go": forwardedScanFixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q):\n%s", code, checkNeedsImprovement, stderr, stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	for _, want := range []string{
		fmt.Sprintf("func Work, line %d: Θ(1 + p·(q + 1))", lineOf(t, forwardedScanFixture, "func Work(")),
		fmt.Sprintf("func total, line %d: Θ(1 + n)", lineOf(t, forwardedScanFixture, "func total(")),
		"p = len(m) and q = len(n), measured over one invocation of the declaration",
		"0 within, 2 over, 0 inconclusive (2 established, 0 conditional, 0 unknown)",
		"outcome: needs improvement",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the run does not state %q:\n%s", want, stdout)
		}
	}
	exceeded := "exceeds the O(1) per invocation budget selected with --max-time=constant"
	if count := strings.Count(stdout, exceeded); count != 2 {
		t.Errorf("the run reports the budget exceeded %d times, want twice:\n%s", count, stdout)
	}
}

// TestAnnotatePutsTheBodyCountOnTheScanLoop covers the generated annotation, the
// idempotent refresh over it and the byte-exact strip.
func TestAnnotatePutsTheBodyCountOnTheScanLoop(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": forwardedScanFixture})
	path := filepath.Join(root, "demo.go")
	if _, stderr, code := execute(t, "annotate", "--detail=blocks", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)

	loop := statementBlock(t, annotated, "for range m {")
	for _, want := range []string{
		"// gobigo| Input size: p = len(m) and q = len(n) at outer range entry",
		"// gobigo| Time: Θ(1 + p·(q + 1))",
		"// gobigo| Iterations: p (per execution)",
	} {
		if !strings.Contains(loop, want) {
			t.Errorf("Work's range block lacks %q:\n%s", want, loop)
		}
	}
	// No count multiplies the two sizes, because the product is the loop's cost and
	// not a number of entries any of its targets runs.
	for _, line := range strings.Split(annotated, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "// gobigo| Iterations:"); ok &&
			strings.Contains(rest, "·") {
			t.Errorf("a generated count multiplies the two sizes: %q", line)
		}
	}
	if summary := summaryBlock(t, annotated, "// gobigo| Function: Work\n"); strings.Contains(summary, "Iterations:") {
		t.Errorf("Work's declaration summary states a count of entries:\n%s", summary)
	}

	for range 2 {
		if _, stderr, code := execute(t, "annotate", "--detail=blocks", "demo.go"); code != exitSuccess {
			t.Fatalf("the refresh: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
		}
		if got := readFileString(t, path); got != annotated {
			t.Fatalf("the refresh changed the file:\n%s\nwant\n%s", got, annotated)
		}
	}
	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != forwardedScanFixture {
		t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, forwardedScanFixture)
	}
}
