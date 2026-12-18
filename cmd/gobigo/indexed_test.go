package main

import (
	"fmt"
	"strings"
	"testing"
)

// indexedFixture is the reference pair of indexed loops from section 7.5 of the
// annotation specification.
const indexedFixture = `package demo

func Products(a, b []int) int {
	total := 0
	for i := 0; i < len(a); i++ {
		for j := 0; j < len(b); j++ {
			total += a[i] * b[j]
		}
	}
	return total
}
`

// TestExplainStatesTheCountsOfAnIndexedPair covers how the CLI presents the pair.
//
// Reasoning: the counts are a conditional fact, so the report says so in the same breath
// it states them, and the bound beside them carries the same qualification. The summary
// command states bounds only, so it carries neither the counts nor the evidence behind
// them. The inner loop's own bound is stated per entry into it and names no record of the
// pair, because the pair's counts belong to the outer statement alone.
func TestExplainStatesTheCountsOfAnIndexedPair(t *testing.T) {
	workspace(t, map[string]string{"demo.go": indexedFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}

	outer := fmt.Sprintf("statement, line %d:2:", lineOf(t, indexedFixture, "for i := 0; i < len(a); i++ {"))
	entry := flatten(entryOf(t, stdout, outer))
	want := flatten("indexed counts: Assuming built-in len, the outer loop runs n iterations and checks its guard n + 1 times. " +
		"Per outer iteration, the inner loop at line 6 runs m iterations and checks its guard m + 1 times. " +
		"The body runs n·m times in total. An empty outer slice skips all inner checks.")
	if !strings.Contains(entry, "Each checks its guard m + 1 times.") || !strings.Contains(entry, "Θ(n·m)") {
		t.Errorf("missing per-entry checks or total product cost: %s", entry)
	}
	if !strings.Contains(entry, want) {
		t.Errorf("the outer loop does not state the pair's counts %q:\n%s", want, entry)
	}
	if !strings.Contains(entry, "Θ(1 + n·(m + 1)) (conditional)") {
		t.Errorf("the outer loop does not state its conditional bound:\n%s", entry)
	}
	if count := strings.Count(stdout, "indexed counts:"); count != 1 {
		t.Errorf("the pair's counts are stated %d times, want once:\n%s", count, stdout)
	}

	inner := fmt.Sprintf("statement, line %d:3:", lineOf(t, indexedFixture, "for j := 0; j < len(b); j++ {"))
	if entry := flatten(entryOf(t, stdout, inner)); !strings.Contains(entry, "Θ(1 + m) (conditional)") {
		t.Errorf("the inner loop does not state its conditional bound:\n%s", entry)
	}
	if !strings.Contains(stdout, "func Products, line 3: Θ(1 + n·(m + 1)) (conditional)") {
		t.Errorf("the declaration lost its conditional bound:\n%s", stdout)
	}

	summary, _, summaryCode := execute(t, "analyze", "demo.go")
	if summaryCode != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d", summaryCode, exitSuccess)
	}
	if strings.Contains(summary, "indexed counts:") {
		t.Errorf("the summary states counts it does not belong to:\n%s", summary)
	}
}

// TestIndexedPairIsInconclusiveUnderTheConstantBudget covers the QA outcome.
//
// Reasoning: the bound is conditional, so the budget neither passes it nor reports it as
// over. The same holds when a directive excludes the declaration, because an exclusion
// removes the evaluation rather than settling it, and the run then evaluated nothing and
// decides nothing.
func TestIndexedPairIsInconclusiveUnderTheConstantBudget(t *testing.T) {
	workspace(t, map[string]string{"demo.go": indexedFixture})
	stdout, _, code := execute(t, "check", "--max-time=constant", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d:\n%s", code, checkInconclusive, stdout)
	}
	if !strings.Contains(stdout, "outcome: inconclusive") || !strings.Contains(stdout, "conditional bound") {
		t.Errorf("the run does not report a conditional inconclusive:\n%s", stdout)
	}
	if !strings.Contains(stdout, "0 over") {
		t.Errorf("the run reports an exceedance:\n%s", stdout)
	}

	skipped := strings.Replace(indexedFixture, "func Products(",
		"//gobigo:skip-check needed for the demonstration\nfunc Products(", 1)
	workspace(t, map[string]string{"demo.go": skipped})
	stdout, _, code = execute(t, "check", "--max-time=constant", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("excluded exit code = %d, want %d:\n%s", code, checkInconclusive, stdout)
	}
	if !strings.Contains(stdout, "outcome: inconclusive") || !strings.Contains(stdout, "excluded by directive") {
		t.Errorf("the excluded run does not report an inconclusive exclusion:\n%s", stdout)
	}
}

// TestAnnotatedIndexedPairStatesItsCondition covers the generated annotation.
//
// Reasoning: a conditional bound states its precondition, so every unit carrying one is a
// block and carries the assumption beside its bound. The outer loop additionally carries
// its own two counts, and the body statement carries neither a count nor a cumulative
// figure, because the total over one entry into the outer loop is a fact about the pair
// and not about that statement.
func TestAnnotatedIndexedPairStatesItsCondition(t *testing.T) {
	workspace(t, map[string]string{"demo.go": indexedFixture})
	stdout, _, code := execute(t, "annotate", "--dry-run", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	for _, want := range []string{
		"// gobigo| Time: Θ(1 + n·(m + 1)) (conditional)",
		"// gobigo| Input size: n = len(a) and m = len(b) at outer loop entry",
		"// gobigo| Iterations: n (per execution)",
		"// gobigo| Evaluations: n + 1 (per execution)",
		"// gobigo| Time: Θ(1 + m) (conditional)",
		"// gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the preview lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "Cumulative time") || strings.Contains(stdout, "Executions:") {
		t.Errorf("the preview states a cumulative figure the pair does not annotate:\n%s", stdout)
	}
}

func TestAdjacentSwapGuide(t *testing.T) {
	checkSortingGuide(t, "### Adjacent swaps", "adjacent", "one pass per element")
}

func TestSelectionSortGuide(t *testing.T) {
	checkSortingGuide(t, "### Selection sort", "selection", "shrinking suffix")
}

func checkSortingGuide(t *testing.T, heading, kind, reason string) {
	t.Helper()
	src := analysisGuideBlock(t, heading, "go")
	workspace(t, map[string]string{"order.go": src})
	out, err, code := execute(t, "explain", "order.go")
	if code != exitSuccess || err != "" {
		t.Fatalf("explain returned %d: %s", code, err)
	}
	text := flatten(out)
	for _, want := range []string{"Θ(1 + n²) (conditional)", "n·(n-1)/2 " + kind + " comparisons", reason} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(text, "unordered pair") || strings.Contains(text, "frequency map") {
		t.Fatalf("unexpected equality advice: %s", out)
	}
	out, _, code = execute(t, "check", "--max-time=constant", "order.go")
	if code != checkInconclusive || !strings.Contains(out, "0 over, 1 inconclusive") || !strings.Contains(out, "1 conditional, 0 unknown") {
		t.Fatalf("conditional check returned %d: %s", code, out)
	}
}
