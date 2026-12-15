package main

import (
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
