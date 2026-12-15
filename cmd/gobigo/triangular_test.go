package main

import (
	"fmt"
	"strings"
	"testing"
)

// triangularFixture is the README's CountEqualPairs pair of loops, the dependent shape
// whose inner length is what the outer index leaves of the same slice.
const triangularFixture = `package demo

func CountEqualPairs(values []int) int {
	n := len(values)
	count := 0
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if values[i] == values[j] {
				count++
			}
		}
	}
	return count
}
`

const (
	triangularOuter = "for i := 0; i < n; i++ {"
	triangularInner = "for j := i + 1; j < n; j++ {"

	// genericLoopReason is the reason every unsupported loop carries in every command.
	genericLoopReason = "loops are not supported; the number of iterations depends on a bound this analysis does " +
		"not evaluate"
)

// TestExplainStatesTheDependentLoopCounts covers how the CLI presents the pair.
//
// Reasoning: the counts are a conditional frequency, so each line states one figure and the
// block opens with the size and the condition the size rests on, both read from the record
// rather than hardcoded here. The inner loop is named by its own physical line, which is
// the only way a reader can tell the two loops of the pair apart. The reason printed above
// the block has to agree with it, so the generic "no iteration bound is evaluated" reason is
// replaced on this one statement, and nowhere else: the inner loop of the same pair keeps
// the generic reason, and the summary command keeps it for both.
func TestExplainStatesTheDependentLoopCounts(t *testing.T) {
	workspace(t, map[string]string{"demo.go": triangularFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}

	outerHeading := fmt.Sprintf("statement, line %d:2:", lineOf(t, triangularFixture, triangularOuter))
	raw := entryOf(t, stdout, outerHeading)
	entry := flatten(raw)
	innerLine := lineOf(t, triangularFixture, triangularInner)
	for _, want := range []string{
		"triangular counts: size: n = len(values), the length every figure is stated in",
		"assuming: the predeclared len is not shadowed by a declaration in another file of the same package, " +
			"which this analysis cannot read",
		"outer loop: n body entries, n + 1 guard evaluations",
		fmt.Sprintf("inner loop at line %d: index j starts at i + 1, entered n times", innerLine),
		"measured per entry into the outer loop, each i with 0 ≤ i < n: n - i - 1 inner iterations, " +
			"n - i inner guard evaluations",
		"over the whole pair: n·(n - 1)/2 inner iterations and as many comparisons",
		"over the whole pair: n·(n + 1)/2 inner guard evaluations",
		"guarded increment: 0 to n·(n - 1)/2, decided by which values are equal",
		"no exact figure and no distribution over the values is claimed for it",
		"every figure is a count in the mathematical integers, never a Go int product",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the outer loop does not state %q:\n%s", want, entry)
		}
	}
	if !strings.Contains(entry, "unknown") {
		t.Errorf("the outer loop resolved to a bound beside its counts:\n%s", entry)
	}

	// Representative figures open their own line, which is what keeps the block scannable
	// instead of one wrapped paragraph.
	for _, lead := range []string{"size: n = len(values)", "outer loop: n body entries", "guarded increment: 0 to"} {
		found := false
		for _, line := range strings.Split(raw, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), lead) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no line of the block opens with %q:\n%s", lead, raw)
		}
	}
	if count := strings.Count(stdout, "triangular counts:"); count != 1 {
		t.Errorf("the pair's counts are stated %d times, want once:\n%s", count, stdout)
	}

	// The reason above the counts states what the counts leave unsettled rather than
	// denying that any iteration count is known.
	if !strings.Contains(entry, triangularReason) {
		t.Errorf("the outer loop's reason contradicts its counts:\n%s", entry)
	}
	if strings.Contains(entry, genericLoopReason) {
		t.Errorf("the outer loop keeps the reason its counts contradict:\n%s", entry)
	}

	// The substitution belongs to the statement carrying the record alone. The inner loop
	// of the same pair states no counts, so it keeps the reason the analysis gives it.
	innerHeading := fmt.Sprintf("statement, line %d:3:", lineOf(t, triangularFixture, triangularInner))
	inner := flatten(entryOf(t, stdout, innerHeading))
	if strings.Contains(inner, "triangular counts:") {
		t.Errorf("the inner loop states the pair's counts:\n%s", inner)
	}
	if !strings.Contains(inner, genericLoopReason) {
		t.Errorf("the inner loop lost the reason it still owes:\n%s", inner)
	}

	// The summary command prints reasons for unsupported results too, and its reason and
	// its whole report stay exactly as they were before the counts existed.
	summary, _, summaryCode := execute(t, "analyze", "demo.go")
	if summaryCode != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d", summaryCode, exitSuccess)
	}
	if strings.Contains(summary, "triangular counts:") {
		t.Errorf("the summary states counts it does not belong to:\n%s", summary)
	}
	if !strings.Contains(flatten(summary), genericLoopReason) {
		t.Errorf("the summary lost the reason for an unsupported loop:\n%s", summary)
	}
	if strings.Contains(summary, triangularReason) {
		t.Errorf("the summary restates a reason only explain carries:\n%s", summary)
	}
}

// TestDependentLoopCountsAddNoAnnotationField covers what the annotation and the budget
// do with the pair.
//
// Reasoning: an annotation field is emitted only from a bound the analysis supports, and
// this shape supports none, so every generated line for it is exactly the unknown the
// ordinary rules report and no new field appears. The same holds for the budget, which
// reads a bound and never a frequency, so the run stays inconclusive on the same ground it
// already had.
func TestDependentLoopCountsAddNoAnnotationField(t *testing.T) {
	workspace(t, map[string]string{"demo.go": triangularFixture})
	stdout, _, code := execute(t, "annotate", "--dry-run", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	for _, unwanted := range []string{
		"// gobigo| Input size:", "// gobigo| Iterations:", "// gobigo| Evaluations:",
		"// gobigo| Executions:", "// gobigo| Cumulative time:", "triangular counts",
	} {
		if strings.Contains(stdout, unwanted) {
			t.Errorf("the preview carries %q:\n%s", unwanted, stdout)
		}
	}
	for _, want := range []string{
		"// gobigo| Time: unknown (loops are not supported; the number of iterations depends on a bound this",
		"// gobigo| Time: Θ(1) (conditional)",
		"// gobigo Time: Θ(1)",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the preview lacks %q:\n%s", want, stdout)
		}
	}

	check, _, checkCode := execute(t, "check", "--max-time=constant", "demo.go")
	if checkCode != checkInconclusive {
		t.Fatalf("check exit code = %d, want %d:\n%s", checkCode, checkInconclusive, check)
	}
	if !strings.Contains(check, "outcome: inconclusive") || !strings.Contains(check, "1 unknown") {
		t.Errorf("the run does not report the unknown it already reported:\n%s", check)
	}
	if strings.Contains(check, "triangular") || strings.Contains(check, "n·(n - 1)/2") {
		t.Errorf("the budget reports a frequency:\n%s", check)
	}
}

// TestDependentLoopCountsLeaveTheMapExampleAlone covers the neighbouring shape.
//
// Reasoning: the frequency map in section 7.7 counts the same pairs in one traversal and
// states storage rather than loop counts, so its report has to come out byte for byte as
// it did before this rule existed. The pair's record belongs to one shape and one outer
// statement, and a declaration of the other shape states neither.
func TestDependentLoopCountsLeaveTheMapExampleAlone(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mapFixture})
	stdout, _, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	if strings.Contains(stdout, "triangular counts:") {
		t.Errorf("the frequency map states the dependent pair's counts:\n%s", stdout)
	}
	entry := flatten(entryOf(t, stdout, "func CountEqualPairs,"))
	for _, want := range []string{
		"size: d = number of distinct values in values, 0 <= d <= len(values), measured over one invocation of the declaration",
		"additional space: Θ(1 + d) (conditional) per invocation",
		"output space: Θ(1) (conditional) per invocation",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the map's entry does not contain %q:\n%s", want, entry)
		}
	}
}
