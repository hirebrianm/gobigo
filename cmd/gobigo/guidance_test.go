package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestExplainStatesTheAdvisoryGuidance covers how the read-only explain view presents the
// advisory for the proved declaration.
//
// Reasoning: the advisory is an improvement suggestion beside a bound that was proved, and
// explain is the one detailed read-only view that states it. Each of the three fields is
// stated once, under the declaration the proof belongs to, and the prose describes the
// conditional alternative without inventing a measure of the analyzed code. The advice is
// never a time or a space figure, so no expected time or additional space appears beside
// it.
func TestExplainStatesTheAdvisoryGuidance(t *testing.T) {
	workspace(t, map[string]string{"demo.go": triangularFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}

	// The three fields are stated once each, and only the declaration carries them.
	for _, label := range []string{"improvement:", "trade-off:", "prerequisites:"} {
		if count := strings.Count(stdout, label); count != 1 {
			t.Errorf("the report states %q %d times, want once:\n%s", label, count, stdout)
		}
	}

	// The prose is wrapped across lines, so it is checked after the wrap is collapsed.
	entry := flatten(entryOf(t, stdout, "func CountEqualPairs,"))
	for _, want := range []string{
		"A one-pass frequency map takes expected O(1 + n)",
		"Go promises no worst-case map bound",
		"one entry per distinct value",
		"Θ(1 + d) auxiliary storage",
		"number of distinct input values",
		"successful allocation of a fresh table",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the advisory lacks %q:\n%s", want, entry)
		}
	}

	// The advisory is not a measure of the analyzed code, so it leaves the declaration's
	// proved bound intact and states no expected time and no additional space.
	if !strings.Contains(entry, triangularCost) {
		t.Errorf("the declaration lost its proved bound:\n%s", entry)
	}
	for _, fabricated := range []string{"Time (expected)", "Additional space", "additional space"} {
		if strings.Contains(entry, fabricated) {
			t.Errorf("the advisory fabricated a measure %q:\n%s", fabricated, entry)
		}
	}
}

// TestAnalyzeAndCheckOmitTheAdvisoryGuidance covers the two views that must not state it.
//
// Reasoning: the advisory belongs to the detailed explain read and to the educational
// annotation, and to neither the summary analyze view nor the budget check. A reader of
// either of those must see the proved bound and nothing that could be mistaken for a
// guarantee or a replacement the analysis does not offer.
func TestAnalyzeAndCheckOmitTheAdvisoryGuidance(t *testing.T) {
	workspace(t, map[string]string{"demo.go": triangularFixture})

	stdout, _, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("analyze: exit code = %d, want %d", code, exitSuccess)
	}
	assertNoGuidance(t, "analyze", stdout)

	check, _, _ := execute(t, "check", "--max-time=constant", "demo.go")
	assertNoGuidance(t, "check", check)
}

// TestEducationalAnnotationCarriesTheGuidance covers the annotation surface.
//
// Reasoning: the educational level is the one annotation detail that folds the advisory
// into the declaration's block, and the serializer fills the three fields with the same
// prose explain states. The fields are folded back into one string each here, so the
// check is about the prose the serializer carries and not about where its wrap fell.
func TestEducationalAnnotationCarriesTheGuidance(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": triangularFixture})
	path := filepath.Join(root, "demo.go")
	if _, stderr, code := execute(t, "annotate", "--detail=educational", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	block := summaryBlock(t, readFileString(t, path), "// gobigo| Function: CountEqualPairs\n")

	fields := map[string]string{}
	for _, field := range blockFields(block) {
		if label, value, found := strings.Cut(field, ":"); found {
			fields[label] = strings.TrimSpace(value)
		}
	}
	for label, wants := range map[string][]string{
		"Improvement":   {"A one-pass frequency map takes expected O(1 + n)"},
		"Trade-off":     {"one entry per distinct value", "Θ(1 + d) auxiliary storage", "number of distinct input values"},
		"Prerequisites": {"successful allocation of a fresh table", "reads the same stable input in order"},
	} {
		for _, want := range wants {
			if !strings.Contains(fields[label], want) {
				t.Errorf("the %s field lacks %q:\n%s", label, want, block)
			}
		}
	}
}

// assertNoGuidance states that one view carries none of the advisory's fields or prose.
func assertNoGuidance(t *testing.T, command, output string) {
	t.Helper()
	for _, unwanted := range []string{
		"improvement:", "trade-off:", "prerequisites:",
		"frequency map", "worst-case map bound", "guaranteed speedup",
	} {
		if strings.Contains(output, unwanted) {
			t.Errorf("%s states the advisory %q:\n%s", command, unwanted, output)
		}
	}
}
