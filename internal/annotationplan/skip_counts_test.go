package annotationplan_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotationplan"
	"github.com/hirebrianm/gobigo/internal/workflow"
)

// TestSkipSearchStatementCounts covers a CRLF first-match scan whose guard skips
// non-matches with continue: on a first hit at k the skip runs k times, on a miss
// it runs for the whole scan, and an empty slice skips none (0).
func TestSkipSearchStatementCounts(t *testing.T) {
	fixture := strings.Join([]string{
		"package main",
		"",
		// Human comment preserved through annotate and strip.
		"// Human comment.",
		"func Find(n []int, key int) int {",
		"\tfor i := 0; i < len(n); i++ {",
		"\t\tif key != n[i] {",
		"\t\t\tcontinue",
		"\t\t}",
		"\t\treturn i",
		"\t}",
		"\treturn -1",
		"}",
	}, "\r\n") + "\r\n"
	dir := physicalDir(t)
	path := put(t, dir, "skip.go", fixture)

	requireClean(t, runAnnotate(t, dir, "skip.go", annotationplan.Statements, false))
	published := get(t, path)
	// continue skips each non-match: at most m when the key is absent, zero when
	// the slice is empty.
	cont := commentsAbove(t, published, "continue")
	for _, want := range []string{
		"Executions: 0 to m (per execution)", "Cumulative time: O(m) (conditional)",
		"Time: unknown", "Assumptions:",
	} {
		if !strings.Contains(cont, want) {
			t.Errorf("continue annotation missing %q; got:\n%s", want, cont)
		}
	}
	// Each counted statement carries its own assumption, not one shared across the whole scan.
	if n := strings.Count(cont, "Assumptions:"); n != 1 {
		t.Errorf("continue annotation must name the shared assumption exactly once, got %d; got:\n%s", n, cont)
	}
	if strings.Contains(cont, "Evaluations") {
		t.Errorf("continue annotation must not carry Evaluations; got:\n%s", cont)
	}
	// A hit returns at most once per scan; zero when the slice is empty.
	match := commentsAbove(t, published, "return i")
	for _, want := range []string{
		"Executions: 0 if m = 0, otherwise 0 or 1 (per execution)", "Cumulative time: O(1) (conditional)",
	} {
		if !strings.Contains(match, want) {
			t.Errorf("match return annotation missing %q; got:\n%s", want, match)
		}
	}
	// The fallback miss return carries no executions.
	if miss := commentsAbove(t, published, "return -1"); strings.Contains(miss, "Executions") {
		t.Errorf("miss return must carry no executions; got:\n%s", miss)
	}

	requireClean(t, runAnnotate(t, dir, "skip.go", annotationplan.Blocks, false))
	blocks := get(t, path)
	// Downgrade drops both statement Executions and keeps loop and guard counts.
	if strings.Contains(blocks, "Executions:") {
		t.Errorf("blocks level must remove both Executions; got:\n%s", blocks)
	}
	loop := commentsAbove(t, blocks, "for i := 0; i < len(n); i++ {")
	for _, want := range []string{"Iterations:", "Evaluations: 1 to m + 1"} {
		if !strings.Contains(loop, want) {
			t.Errorf("loop annotation missing %q at the blocks level; got:\n%s", want, loop)
		}
	}
	// The inequality guard keeps its own comparisons above the statement.
	guard := commentsAbove(t, blocks, "if key != n[i] {")
	if !strings.Contains(guard, "Evaluations: 0 if m = 0, otherwise 1 to m") {
		t.Errorf("guard annotation missing its comparisons at the blocks level; got:\n%s", guard)
	}

	for range 2 {
		requireClean(t, runAnnotate(t, dir, "skip.go", annotationplan.Statements, false))
		if again := get(t, path); again != published {
			t.Errorf("restore not byte-identical:\n%s", again)
		}
	}
	stripped, err := workflow.Strip(dir, []string{"skip.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if after := get(t, path); after != fixture {
		t.Errorf("strip not byte-exact; got:\n%s", after)
	}
}

// commentsAbove joins the gobigo annotation lines directly above the statement
// named by needle, in order.
func commentsAbove(t *testing.T, content, needle string) string {
	t.Helper()
	var lines []string
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == needle {
			return strings.Join(lines, "\n")
		}
		if strings.HasPrefix(trimmed, "// gobigo") {
			lines = append(lines, trimmed)
		} else {
			lines = nil
		}
	}
	t.Fatalf("no line %q in:\n%s", needle, content)
	return ""
}
