package main

import (
	"fmt"
	"path/filepath"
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

// sumFixture pairs the canonical slice sum with the scalar function, so the three
// measures are checked on one declaration and the two on the other.
const sumFixture = `package demo

// Twice doubles a scalar.
func Twice(x int) int {
	y := x + x
	return y
}

// Sum adds every element of values.
func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`

// TestAnalyzeReportsTotalSpaceForSliceSum covers the third measure in the report and
// the one size the declaration names.
func TestAnalyzeReportsTotalSpaceForSliceSum(t *testing.T) {
	workspace(t, map[string]string{"demo.go": sumFixture})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func Sum,")
	flat := flatten(entry)
	for _, want := range []string{
		"additional space: Θ(1) per invocation",
		"output space: Θ(1) per invocation",
		"total space: Θ(1 + n) per invocation",
		"size: n = len(values), measured over one invocation of the declaration",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
	// The size is named once in the entry, and it is the size the total is stated in.
	if count := strings.Count(entry, "n = len(values)"); count != 1 {
		t.Errorf("the entry names the input size %d times, want once:\n%s", count, entry)
	}
	if count := strings.Count(entry, "total space:"); count != 1 {
		t.Errorf("total space is stated %d times, want once:\n%s", count, entry)
	}
	// The scalar sibling keeps its two measures and gains no third.
	if scalar := entryOf(t, stdout, "func Twice,"); strings.Contains(scalar, "total space:") {
		t.Errorf("the scalar declaration reports a total space:\n%s", scalar)
	}
}

// TestExplainReportsTotalSpaceEvidence covers what explain adds to the third measure,
// and that no statement of the declaration carries a storage field of its own.
func TestExplainReportsTotalSpaceEvidence(t *testing.T) {
	workspace(t, map[string]string{"demo.go": sumFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func Sum,")
	flat := flatten(entry)
	for _, want := range []string{
		"total space: Θ(1 + n) per invocation",
		"space evidence:",
		"the n input elements count once alongside constant working and output space",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
	// The entry reaches every statement of the declaration, so one statement of each
	// label is the whole of it and none belongs to the loop or to a statement.
	for _, label := range []string{"additional space:", "output space:", "total space:"} {
		if count := strings.Count(entry, label); count != 1 {
			t.Errorf("%q is stated %d times inside the entry, want once:\n%s", label, count, entry)
		}
	}
}

// TestAnnotateCarriesTotalSpaceAtEveryDetail covers the generated summary at each of
// the five detail levels, the one size the declaration names, and the reversibility
// of the bytes under the version 1 grammar.
//
// Reasoning: Sum is the canonical slice sum, so its summary states the size, the
// bound, and the three measures in canonical order, and the level adds targets and
// content elsewhere without touching any of them. Twice is not proved storage, so it
// carries no space field at any level. Stripping removes exactly what annotate
// inserted, which is what keeps the new field inside the grammar the strip rules
// already own.
func TestAnnotateCarriesTotalSpaceAtEveryDetail(t *testing.T) {
	summary := "// gobigo:begin\n" +
		"// gobigo| Function: Sum\n" +
		"// gobigo| Input size: n = len(values)\n" +
		"// gobigo| Time: Θ(1 + n)\n" +
		"// gobigo| Additional space: Θ(1)\n" +
		"// gobigo| Output space: Θ(1)\n" +
		"// gobigo| Total space: Θ(1 + n)\n"
	for _, detail := range []string{"summary", "blocks", "statements", "expressions", "educational"} {
		t.Run(detail, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": sumFixture})
			path := filepath.Join(root, "demo.go")

			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			annotated := readFileString(t, path)
			if !strings.Contains(annotated, summary) {
				t.Errorf("the summary lacks the ordered block:\n%s\nwant\n%s", annotated, summary)
			}
			// The size is defined once in the declaration's own block, and so is every
			// measure, so no statement, loop, or sibling carries one.
			block := summaryBlock(t, annotated, "// gobigo| Function: Sum\n")
			for _, label := range []string{"Input size:", "Additional space:", "Output space:", "Total space:"} {
				if count := strings.Count(block, "// gobigo| "+label); count != 1 {
					t.Errorf("%q appears %d times in the summary, want once:\n%s", label, count, block)
				}
			}
			// The scalar sibling is proved storage too, and carries the two constant
			// measures but no third, so the file states one total space and one only.
			if count := strings.Count(annotated, "Total space:"); count != 1 {
				t.Errorf("Total space appears %d times in the file, want once:\n%s", count, annotated)
			}

			if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
				t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			if got := readFileString(t, path); got != sumFixture {
				t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, sumFixture)
			}
		})
	}
}

// summaryBlock returns the summary block of an annotated file that names one symbol,
// from the begin marker that opens it through the separator line that closes it.
func summaryBlock(t *testing.T, annotated, symbol string) string {
	t.Helper()
	const begin = "// gobigo:begin\n"
	const end = "// gobigo:end:sep\n"
	found := strings.Index(annotated, symbol)
	if found < 0 {
		t.Fatalf("the file holds no block naming %q:\n%s", symbol, annotated)
	}
	start := strings.LastIndex(annotated[:found], begin)
	if start < 0 {
		t.Fatalf("the block naming %q is not opened:\n%s", symbol, annotated)
	}
	stop := strings.Index(annotated[found:], end)
	if stop < 0 {
		t.Fatalf("the block naming %q is not closed:\n%s", symbol, annotated)
	}
	return annotated[start : found+stop+len(end)]
}

// indexSumFixture is the range-key sum: the canonical shape reading each element at
// the loop's own fresh key instead of by value. The %s holds the accumulator's
// declaration, so one assertion set exercises both accepted spellings.
const indexSumFixture = `package demo

// IndexSum adds every element of xs by its index.
func IndexSum(xs []int) int {
	%s
	for i := range xs {
		total += xs[i]
	}
	return total
}
`

// TestKeySumKeepsTimeAndGainsTheThreeMeasures covers the range-key variant end to
// end, once with each accepted accumulator spelling: the proved Θ(1 + n) time
// survives the storage proof and names the same size as the three measures, the
// generated summary carries the size, the bound and the measures in canonical order,
// and the constant budget still reports the exceedance the time bound proves.
func TestKeySumKeepsTimeAndGainsTheThreeMeasures(t *testing.T) {
	for _, accumulator := range []string{"total := 0", "var total int"} {
		t.Run(accumulator, func(t *testing.T) {
			workspace(t, map[string]string{"demo.go": fmt.Sprintf(indexSumFixture, accumulator)})
			stdout, stderr, code := execute(t, "analyze", "demo.go")
			if code != exitSuccess {
				t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			entry := entryOf(t, stdout, "func IndexSum,")
			flat := flatten(entry)
			for _, want := range []string{
				"func IndexSum, line 4: Θ(1 + n)",
				"additional space: Θ(1) per invocation",
				"output space: Θ(1) per invocation",
				"total space: Θ(1 + n) per invocation",
				"size: n = len(xs), measured over one invocation of the declaration",
			} {
				if !strings.Contains(flat, want) {
					t.Errorf("the entry does not contain %q:\n%s", want, entry)
				}
			}
			if strings.Contains(entry, "(conditional)") {
				t.Errorf("the entry carries an assumption the range-key proof does not have:\n%s", entry)
			}
			for label, count := range map[string]int{
				"additional space:": 1, "output space:": 1, "total space:": 1, "size:": 1,
			} {
				if got := strings.Count(entry, label); got != count {
					t.Errorf("%q is stated %d times inside the entry, want %d:\n%s", label, got, count, entry)
				}
			}

			stdout, stderr, code = execute(t, "annotate", "--dry-run", "demo.go")
			if code != exitSuccess {
				t.Fatalf("annotate: exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			block := strings.Join([]string{
				"+// gobigo:begin",
				"+// gobigo| Function: IndexSum",
				"+// gobigo| Input size: n = len(xs)",
				"+// gobigo| Time: Θ(1 + n)",
				"+// gobigo| Additional space: Θ(1)",
				"+// gobigo| Output space: Θ(1)",
				"+// gobigo| Total space: Θ(1 + n)",
				"+// gobigo:end:sep",
			}, "\n")
			if !strings.Contains(stdout, block) {
				t.Errorf("the preview lacks the ordered summary block:\n%s\nwant\n%s", stdout, block)
			}

			stdout, stderr, code = execute(t, "check", "--max-time=constant", "demo.go")
			if code != checkNeedsImprovement || !strings.Contains(stdout, "1 over") {
				t.Fatalf("check returned %d, want a proven exceedance and exit %d: %s %s",
					code, checkNeedsImprovement, stdout, stderr)
			}
			if !strings.Contains(stdout, "Θ(1 + n)") {
				t.Errorf("the finding does not state the bound:\n%s", stdout)
			}
		})
	}
}

// cloneFixture pairs the slice clone with the scalar function, so the three
// conditional measures are checked on one declaration and the two constants on
// the other. Clone states a conditional Θ(1 + n) time bound whose size and
// conditions are the storage proof's own, so the summary states each once.
const cloneFixture = `package demo

// Twice doubles a scalar.
func Twice(x int) int {
	y := x + x
	return y
}

// Clone copies values into a fresh slice.
func Clone(values []int) []int {
	out := make([]int, len(values))
	copy(out, values)
	return out
}
`

// TestAnalyzeReportsCloneSpace covers the slice clone's three conditional measures,
// the size stated once beside them, and the one shared condition block.
func TestAnalyzeReportsCloneSpace(t *testing.T) {
	workspace(t, map[string]string{"demo.go": cloneFixture})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func Clone,")
	flat := flatten(entry)
	for _, want := range []string{
		"size: n = len(values), measured over one invocation of the declaration",
		"additional space: Θ(1) (conditional) per invocation",
		"output space: Θ(n) (conditional) per invocation",
		"cumulative allocation: Θ(n) (conditional) per invocation",
		"conditional on: make, len and copy resolve to the built-ins allocation succeeds",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
	// The size and the third measure are each stated once, and the shared condition
	// names both assumptions exactly once.
	if count := strings.Count(entry, "n = len(values)"); count != 1 {
		t.Errorf("the entry names the input size %d times, want once:\n%s", count, entry)
	}
	if count := strings.Count(entry, "cumulative allocation:"); count != 1 {
		t.Errorf("cumulative allocation is stated %d times, want once:\n%s", count, entry)
	}
	if count := strings.Count(entry, "allocation succeeds"); count != 1 {
		t.Errorf("the shared condition states %q %d times, want once:\n%s", "allocation succeeds", count, entry)
	}
	// The scalar sibling states its two constants and gains no size, allocation, or
	// condition block of its own.
	scalar := entryOf(t, stdout, "func Twice,")
	for _, unwanted := range []string{"size:", "cumulative allocation:", "conditional on:"} {
		if strings.Contains(flatten(scalar), unwanted) {
			t.Errorf("the scalar declaration reports %q:\n%s", unwanted, scalar)
		}
	}
}

// TestExplainReportsCloneSpaceEvidence covers what explain adds to the clone's
// measures: the short supporting evidence, beside the size and the shared condition.
func TestExplainReportsCloneSpaceEvidence(t *testing.T) {
	workspace(t, map[string]string{"demo.go": cloneFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func Clone,")
	flat := flatten(entry)
	for _, want := range []string{
		"size: n = len(values), measured over one invocation of the declaration",
		"cumulative allocation: Θ(n) (conditional) per invocation",
		"space evidence:",
		"a fixed logical call frame plus fixed-width locals, excluding inputs and results",
		"the n logical result elements allocated by make",
		"make allocates the result backing store, copy writes into it without allocating",
		"conditional on: make, len and copy resolve to the built-ins allocation succeeds",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
}

// TestCheckIsInconclusiveForClone keeps the budget command out of the conditional
// facts. Clone's time is a conditional Θ(1 + n) and its storage measures are
// conditional too, and a conditional bound decides nothing against a budget, so
// check evaluates Clone as inconclusive, and no space label reaches the report.
func TestCheckIsInconclusiveForClone(t *testing.T) {
	workspace(t, map[string]string{"demo.go": cloneFixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")

	// Twice meets the constant budget. Clone's conditional time is no established
	// bound, so it is inconclusive.
	if code != checkInconclusive || !strings.Contains(stdout, "1 within, 0 over, 1 inconclusive") {
		t.Fatalf("check returned %d, want partial evidence and exit 3: %s %s", code, stdout, stderr)
	}
	for _, label := range []string{"additional space", "output space", "cumulative allocation", "space evidence"} {
		if strings.Contains(stdout, label) {
			t.Errorf("check reports %q:\n%s", label, stdout)
		}
	}
}

// TestAnnotateCarriesCloneSpaceAtEveryDetail covers the generated summary of the
// slice clone at each of the five detail levels: the conditional Θ(1 + n) time,
// the size the proof states its measures in, the three conditional measures, and
// the one condition they share, each stated once, in canonical order, and removed
// exactly by strip.
//
// Reasoning: Clone's time and its three measures are conditional and agree on the
// one size and the one condition, so the summary states each of them once. The
// size, the measures, and the condition belong to that declaration alone, and the
// scalar sibling keeps its two constant measures and gains none of them. Widening
// the level adds targets elsewhere; this block itself only ever gains the
// educational level's own Reason field beside the fields above.
func TestAnnotateCarriesCloneSpaceAtEveryDetail(t *testing.T) {
	want := "Function,Input size,Time,Additional space,Output space,Cumulative allocation,Assumptions"
	for _, detail := range []string{"summary", "blocks", "statements", "expressions", "educational"} {
		t.Run(detail, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": cloneFixture})
			path := filepath.Join(root, "demo.go")

			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			annotated := readFileString(t, path)
			block := summaryBlock(t, annotated, "// gobigo| Function: Clone\n")
			wantLabels := want
			if detail == "educational" {
				wantLabels += ",Reason"
			}
			if got := fieldLabels(block); got != wantLabels {
				t.Errorf("Clone's summary states %s, want %s:\n%s", got, wantLabels, block)
			}
			for _, line := range []string{
				"// gobigo| Input size: n = len(values)",
				"// gobigo| Time: Θ(1 + n) (conditional)",
				"// gobigo| Additional space: Θ(1) (conditional)",
				"// gobigo| Output space: Θ(n) (conditional)",
				"// gobigo| Cumulative allocation: Θ(n) (conditional)",
				"// gobigo| Assumptions: make, len and copy resolve to the built-ins; allocation succeeds",
			} {
				if !strings.Contains(block, line) {
					t.Errorf("Clone's summary lacks %q:\n%s", line, block)
				}
			}
			if strings.Contains(block, "Total space:") {
				t.Errorf("Clone's summary states a total space:\n%s", block)
			}
			// The size and the condition belong to the clone alone, and the scalar
			// sibling keeps its two measures, so each label is stated the expected
			// number of times over the whole file.
			for _, tc := range []struct {
				label string
				want  int
			}{
				{"Input size:", 1}, {"Cumulative allocation:", 1}, {"Assumptions:", 1},
				{"Additional space:", 2}, {"Output space:", 2}, {"Total space:", 0},
			} {
				if count := strings.Count(annotated, tc.label); count != tc.want {
					t.Errorf("%q appears %d times in the file, want %d:\n%s", tc.label, count, tc.want, annotated)
				}
			}
			scalar := summaryBlock(t, annotated, "// gobigo| Function: Twice\n")
			for _, label := range []string{"Input size:", "Cumulative allocation:", "Assumptions:"} {
				if strings.Contains(scalar, label) {
					t.Errorf("the scalar summary carries %q:\n%s", label, scalar)
				}
			}

			// A second run over an annotated file changes nothing, and stripping
			// removes exactly what the first inserted.
			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("the second annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			if got := readFileString(t, path); got != annotated {
				t.Errorf("annotating twice changed the file:\n%s\nwant\n%s", got, annotated)
			}
			if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
				t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			if got := readFileString(t, path); got != cloneFixture {
				t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, cloneFixture)
			}
		})
	}
}

// pairFixture is the paired traversal: two fresh locals advanced in one simultaneous
// assignment, with either one returned.
const pairFixture = `package demo

func Term(n int) int {
	prev, curr := 2, 3
	for i := 0; i < n; i++ {
		prev, curr = curr, prev+curr
	}
	return prev
}
`

// TestExplainKeepsPairedTraversalStorageOnTheDeclaration covers the paired traversal's
// storage: the declaration alone states the two constant measures and the clause naming
// the two locals its passes reuse, while the loop, its guard and the paired update keep
// the bounds and cumulative figures they already state and claim no storage of their own.
func TestExplainKeepsPairedTraversalStorageOnTheDeclaration(t *testing.T) {
	workspace(t, map[string]string{"demo.go": pairFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	entry := entryOf(t, stdout, "func Term,")
	for _, want := range []string{
		"additional space: Θ(1) per invocation", "output space: Θ(1) per invocation",
		"space evidence:", "every pass reuses those same two fixed-width int locals in place",
	} {
		if !strings.Contains(flatten(entry), want) {
			t.Errorf("the declaration does not state %q:\n%s", want, entry)
		}
	}
	// Each measure is stated once, and no third one appears: the proof claims no total,
	// stack or allocation figure.
	for label, count := range map[string]int{
		"additional space:": 1, "output space:": 1,
		"total space:": 0, "stack space:": 0, "cumulative allocation:": 0,
	} {
		if got := strings.Count(entry, label); got != count {
			t.Errorf("%q is stated %d times inside the entry, want %d:\n%s", label, got, count, entry)
		}
	}
	// The three targets that carry the work keep it, and none of them states storage.
	loop := lineOf(t, pairFixture, "for i := 0; i < n; i++ {")
	update := lineOf(t, pairFixture, "prev, curr = curr, prev+curr")
	for _, target := range []struct{ heading, phrase string }{
		{fmt.Sprintf("statement, line %d:2:", loop), "Θ(1 + N)"},
		{fmt.Sprintf("expression, line %d:14:", loop), "cumulative work: Θ(1 + N)"},
		{fmt.Sprintf("statement, line %d:3:", update), "cumulative work: Θ(N)"},
	} {
		block := entryOf(t, stdout, target.heading)
		if !strings.Contains(flatten(block), target.phrase) {
			t.Errorf("%s does not state %q:\n%s", target.heading, target.phrase, block)
		}
		if strings.Contains(block, "space") {
			t.Errorf("%s states a storage measure:\n%s", target.heading, block)
		}
	}
}

// halvingStorageFixture is the plain halving loop beside its counter form.
const halvingStorageFixture = `package demo

// Halve divides n by two while n is greater than one.
func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}

// Halves counts the halvings of n.
func Halves(n int) int {
	steps := 0
	for n > 1 {
		n /= 2
		steps++
	}
	return steps
}
`

// TestExplainKeepsHalvingStorageOnTheDeclaration covers both halving forms' storage:
// each declaration alone states the two constant measures and the clause naming the
// locals its own shape holds, while the loop, its guard and the body statements keep the
// bounds and cumulative figures they already state and claim no storage of their own.
func TestExplainKeepsHalvingStorageOnTheDeclaration(t *testing.T) {
	workspace(t, map[string]string{"demo.go": halvingStorageFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	for _, want := range []struct{ entry, clause, absent string }{
		{"func Halve,", "every halving reuses that same fixed-width int parameter in place", "counter"},
		{"func Halves,", "every pass reuses that same fixed-width int parameter and counter in place",
			"integer literal"},
	} {
		block := entryOf(t, stdout, want.entry)
		flat := flatten(block)
		for _, phrase := range []string{"additional space: Θ(1) per invocation",
			"output space: Θ(1) per invocation", "space evidence:", want.clause} {
			if !strings.Contains(flat, phrase) {
				t.Errorf("%s does not state %q:\n%s", want.entry, phrase, block)
			}
		}
		if strings.Contains(flat, want.absent) {
			t.Errorf("%s states %q, which its own shape does not hold:\n%s", want.entry, want.absent, block)
		}
	}
	// The plain form's loop and its halving statement keep their own figures and state
	// no storage.
	for _, line := range []struct{ source, anchor string }{
		{halvingStorageFixture, "for n > 1 {"}, {halvingStorageFixture, "n /= 2"},
	} {
		heading := fmt.Sprintf("statement, line %d:", lineOf(t, line.source, line.anchor))
		if block := entryOf(t, stdout, heading); strings.Contains(block, "space") {
			t.Errorf("%s states a storage measure:\n%s", heading, block)
		}
	}
}

// fieldLabels returns the labels a block states, in the order the block states them,
// as one comma-separated list. Continuation lines are not fields, so they carry no
// label of their own.
func fieldLabels(block string) string {
	var labels []string
	for _, line := range strings.Split(block, "\n") {
		rest, ok := strings.CutPrefix(line, "// gobigo| ")
		if !ok {
			continue
		}
		label, _, ok := strings.Cut(rest, ":")
		if !ok {
			continue
		}
		labels = append(labels, label)
	}
	return strings.Join(labels, ",")
}
