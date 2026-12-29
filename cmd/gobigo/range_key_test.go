package main

import (
	"strings"
	"testing"
)

// TestGuideRangeKeyExample runs the documented indexing example through the CLI.
//
// Reasoning: a documented example is the first thing a reader trusts, so the source
// is taken from the guide itself and analyzed here. The range body reaches one
// element of the ranged parameter at the loop's own key, and the declaration still
// states the proved Θ(1 + n): no len call is involved, so the bound carries no
// assumption. Under the constant budget the same bound exceeds O(1), which is the
// needs-improvement outcome the guide describes.
func TestGuideRangeKeyExample(t *testing.T) {
	source := analysisGuideBlock(t, "### Indexing with the range key", "go")
	workspace(t, map[string]string{"index_sum.go": strings.ReplaceAll(source, "    ", "\t")})

	stdout, stderr, code := execute(t, "analyze", "index_sum.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if !strings.Contains(flatten(stdout), "func IndexSum, line 4: Θ(1 + n)") {
		t.Errorf("the report does not state the proved bound:\n%s", stdout)
	}
	if strings.Contains(flatten(stdout), "(conditional)") {
		t.Errorf("the bound carries an assumption the range-key proof does not have:\n%s", stdout)
	}

	stdout, stderr, code = execute(t, "check", "--max-time=constant", "index_sum.go")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q):\n%s", code, checkNeedsImprovement, stderr, stdout)
	}
	if !strings.Contains(stdout, "1 over") || !strings.Contains(stdout, "outcome: needs improvement") {
		t.Errorf("the run does not report a proven exceedance:\n%s", stdout)
	}
	if !strings.Contains(stdout, "Θ(1 + n)") {
		t.Errorf("the finding does not state the bound:\n%s", stdout)
	}
	if !strings.Contains(stdout, "exceeds the O(1) per invocation budget selected with --max-time=constant") {
		t.Errorf("the finding does not name the budget it exceeds:\n%s", stdout)
	}
}

func TestGuideRangeConversionBudget(t *testing.T) {
	source := analysisGuideBlock(t, "### Converting scalar elements", "go")
	workspace(t, map[string]string{"sum.go": source + `
func UntilZero(data []byte, total uint64) uint64 {
	for _, b := range data {
		if b == 0 { break }
		total += uint64(b)
	}
	return total
}
`})

	stdout, stderr, code := execute(t, "check", "--json", "--max-time=constant", "sum.go")
	if code != checkInconclusive || decodeCheckJSON(t, stdout).Counts.Unknown != 2 {
		t.Fatalf("file mode must leave both traversals unknown: %d %s %s", code, stdout, stderr)
	}

	stdout, stderr, code = execute(t, "check", "--package", "--json", "--max-time=constant", "sum.go")
	if code != checkNeedsImprovement {
		t.Fatalf("expected a constant-budget violation, got %d: %s %s", code, stdout, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if doc.TypeGaps != 0 || doc.Outcome != "needs_improvement" || doc.Counts.Over != 1 || doc.Counts.Unknown != 1 {
		t.Fatalf("expected one violation alongside one unknown: %+v", doc)
	}
	results := findingsByName(t, doc, []string{"func SumBytes", "func UntilZero"})
	sum := results["func SumBytes"]
	if sum.Verdict != "over" || sum.Time.Certainty != "established" || sum.Time.Growth != "linear" ||
		sum.Time.Expression != "1 + n" || len(sum.Time.Dimensions) != 1 || sum.Time.Dimensions[0].Definition != "n = len(data)" ||
		results["func UntilZero"].Verdict != "inconclusive" {
		t.Errorf("unexpected traversal findings: %+v", results)
	}
}
