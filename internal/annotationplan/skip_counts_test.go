package annotationplan_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotationplan"
	"github.com/hirebrianm/gobigo/internal/workflow"
)

// skipSearchCase is one parameter pair of the indexed first-match skip scan the
// shared workflow runs, and the size definition its counted statements state.
// Every case keeps the input parameter named n, so the size symbol is m in all
// of them and only the size's unit differs.
type skipSearchCase struct {
	name      string
	signature string
	size      string
}

// TestSkipSearchStatementCounts covers a CRLF first-match scan whose guard skips
// non-matches with continue, over the int pair and both byte forms: on a first
// hit at k the skip runs k times, on a miss the guard makes m comparisons but
// the loop guard still evaluates m + 1 times, and an empty input skips none (0).
// Every counted statement states the scan's size taken at loop entry: the int
// pair in elements, both byte forms in bytes.
func TestSkipSearchStatementCounts(t *testing.T) {
	for _, testCase := range []skipSearchCase{
		{name: "int slice", signature: "n []int, key int", size: "m = len(n)"},
		{name: "byte slice", signature: "n []byte, key byte", size: "m = len(n) in bytes"},
		{name: "string", signature: "n string, key byte", size: "m = len(n) in bytes"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			checkSkipSearchStatementCounts(t, testCase)
		})
	}
}

// checkSkipSearchStatementCounts runs the whole statement-level workflow for one
// skip scan case: annotate, check the counted statements' conditional counts and
// their size, downgrade to blocks, restore statements twice, and strip back to
// the exact original bytes.
func checkSkipSearchStatementCounts(t *testing.T, testCase skipSearchCase) {
	t.Helper()
	fixture := strings.Join([]string{
		"package main",
		"",
		// Human comment preserved through annotate and strip; the multibyte text
		// keeps the byte-exact strip check honest across encodings.
		"// Human comment: naïve café — 進歩.",
		"func Find(" + testCase.signature + ") int {",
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
	// Every counted statement carries the scan's own size taken at loop entry:
	// the loop, its guard, the continue and the match return.
	sizeField := "Input size: " + testCase.size + " at loop entry"
	for _, needle := range []string{
		"for i := 0; i < len(n); i++ {",
		"if key != n[i] {",
		"continue",
		"return i",
	} {
		if above := commentsAbove(t, published, needle); !strings.Contains(above, sizeField) {
			t.Errorf("%s annotation missing %q; got:\n%s", needle, sizeField, above)
		}
	}
	// continue skips each non-match: at most m when the key is absent, zero when
	// the input is empty. Its own time is the transfer's Θ(1) — the jump to the
	// enclosing loop's continuation point costs nothing the scan's counts do not
	// already carry — while the assumption belongs to the cumulative record.
	cont := commentsAbove(t, published, "continue")
	for _, want := range []string{
		"Executions: 0 to m (per execution)", "Cumulative time: O(m) (conditional)",
		"Time: Θ(1)", "Assumptions:",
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
	// A hit returns at most once per scan; zero when the input is empty.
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
