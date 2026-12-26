package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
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

// combinedFixture extends the scan fixture with the additive sum: Combined forwards
// both of its []int parameters to total in one return, so the proof states the sum of
// the two traversals instead of Work's nested product.
const combinedFixture = forwardedScanFixture + `
// Combined adds one total of each slice, in sequence.
func Combined(n []int, m []int) int {
	return total(m) + total(n)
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

// TestCheckJSONStatesTheSequentialSum covers the JSON report of the additive sum: the
// Combined declaration is established over the constant budget in the sum's own
// expression and both of its independent sizes, where Work keeps the nested product.
func TestCheckJSONStatesTheSequentialSum(t *testing.T) {
	workspace(t, map[string]string{"demo.go": combinedFixture})
	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if doc.Schema != checkreport.Schema || doc.Mode != "file" || doc.Budget != "constant" ||
		doc.Outcome != "needs_improvement" {
		t.Errorf("schema/mode/budget/outcome = %q/%q/%q/%q",
			doc.Schema, doc.Mode, doc.Budget, doc.Outcome)
	}
	byName := findingsByName(t, doc, []string{"func Combined", "func Work", "func total"})
	combined := byName["func Combined"]
	if combined.Verdict != "over" || combined.Time.Certainty != "established" ||
		combined.Time.Growth != "sequential" || combined.Time.Expression != "1 + p + q" {
		t.Errorf("Combined = %+v, want an established over sequential sum", combined)
	}
	if want := []checkreport.Dimension{
		{Name: "m", Symbol: "p", Definition: "p = len(m)"},
		{Name: "n", Symbol: "q", Definition: "q = len(n)"},
	}; !slices.Equal(combined.Time.Dimensions, want) {
		t.Errorf("Combined dimensions = %+v, want the pair's two sizes in the order the return spells them",
			combined.Time.Dimensions)
	}
	// The nested pair keeps its product beside the sum, so the contrast the report draws
	// is the growth class the two declarations carry.
	if work := byName["func Work"]; work.Time.Growth != "nested" {
		t.Errorf("Work growth = %q, want nested beside the sum", work.Time.Growth)
	}
}

// TestAnnotateStatesTheSequentialSumAndKeepsTheBytes covers the sum as annotations on a
// CRLF file the tool must give back exactly: the declaration and its return state the two
// independent sizes and the additive bound with no count or entry wording, and the bytes
// survive refresh and strip.
func TestAnnotateStatesTheSequentialSumAndKeepsTheBytes(t *testing.T) {
	crlf := strings.ReplaceAll(combinedFixture, "\n", "\r\n")
	root := workspace(t, map[string]string{"demo.go": crlf})
	path := filepath.Join(root, "demo.go")
	if _, stderr, code := execute(t, "annotate", "--detail=statements", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	if breaks, pairs := strings.Count(annotated, "\n"), strings.Count(annotated, "\r\n"); pairs != breaks {
		t.Errorf("annotate wrote %d bare line breaks among %d, want every break to stay CRLF", breaks-pairs, breaks)
	}
	if !strings.HasSuffix(annotated, "\r\n") {
		t.Errorf("annotate did not keep the final CRLF break:\n%q", annotated)
	}
	for _, comment := range []string{
		"// total sums one slice in a single complete traversal.\r\n",
		"// Work adds one total to a count, once per entry of m.\r\n",
		"// Combined adds one total of each slice, in sequence.\r\n",
	} {
		if !strings.Contains(annotated, comment) {
			t.Errorf("annotate dropped the human comment %q:\n%s", comment, annotated)
		}
	}

	// The field assertions read the same bytes with the breaks folded back to LF, so the
	// block helpers can address their lines without restating the endings.
	blocks := strings.ReplaceAll(annotated, "\r\n", "\n")
	const size = "Input size: p = len(m) and q = len(n)"
	const bound = "Time: Θ(1 + p + q)"
	for _, scope := range []struct {
		name  string
		block string
	}{
		{"declaration", summaryBlock(t, blocks, "// gobigo| Function: Combined\n")},
		{"return", statementBlock(t, blocks, "return total(m) + total(n)")},
	} {
		fields := blockFields(scope.block)
		if !slices.Contains(fields, size) || !slices.Contains(fields, bound) {
			t.Errorf("Combined's %s block does not state %q and %q: %q", scope.name, size, bound, fields)
		}
		for _, field := range fields {
			if strings.HasPrefix(field, "Iterations:") || strings.HasPrefix(field, "Evaluations:") ||
				strings.HasPrefix(field, "Executions:") || strings.Contains(field, "entry") {
				t.Errorf("Combined's %s block states count or entry wording the sum never proved: %q",
					scope.name, field)
			}
		}
	}

	for range 2 {
		if _, stderr, code := execute(t, "annotate", "--detail=statements", "demo.go"); code != exitSuccess {
			t.Fatalf("the refresh: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
		}
		if got := readFileString(t, path); got != annotated {
			t.Fatalf("the refresh changed the file:\n%q\nwant\n%q", got, annotated)
		}
	}
	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != crlf {
		t.Errorf("stripping did not restore the source bytes:\n%q\nwant\n%q", got, crlf)
	}
}
