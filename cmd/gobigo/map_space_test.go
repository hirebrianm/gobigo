package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// mapFixture pairs the frequency map with the scalar function, so the two
// conditional measures are checked on one declaration and the two constants on
// the other. CountEqualPairs states no time bound, so its size comes from the
// storage proof rather than from a bound.
const mapFixture = `package demo

// Twice doubles a scalar.
func Twice(x int) int {
	y := x + x
	return y
}

// CountEqualPairs counts the equal pairs in values through one frequency map.
func CountEqualPairs(values []int) int {
	seen := make(map[int]int)
	count := 0
	for _, v := range values {
		count += seen[v]
		seen[v]++
	}
	return count
}
`

// TestAnalyzeReportsMapSpace covers the frequency map's two conditional
// measures, the size stated once beside them, and the one shared condition
// block. The cumulative allocation label belongs to the clone alone and never
// reaches this declaration.
func TestAnalyzeReportsMapSpace(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mapFixture})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func CountEqualPairs,")
	flat := flatten(entry)
	for _, want := range []string{
		"size: d = number of distinct values in values, 0 <= d <= len(values), measured over one invocation of the declaration",
		"additional space: Θ(1 + d) (conditional) per invocation",
		"output space: Θ(1) (conditional) per invocation",
		"conditional on: make resolves to the built-in allocation succeeds",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
	// The size and the condition are each stated once, and the measure labels
	// belong to this declaration alone.
	for _, tc := range []struct {
		needle string
		want   int
	}{
		{"d = number of distinct values", 1},
		{"additional space:", 1},
		{"output space:", 1},
		{"conditional on:", 1},
		{"cumulative allocation:", 0},
		{"total space:", 0},
	} {
		if count := strings.Count(flat, tc.needle); count != tc.want {
			t.Errorf("%q is stated %d times in the entry, want %d:\n%s", tc.needle, count, tc.want, entry)
		}
	}
	// The scalar sibling states its two constants and gains no size or condition
	// block of its own.
	scalar := entryOf(t, stdout, "func Twice,")
	for _, unwanted := range []string{"size:", "conditional on:", "cumulative allocation:"} {
		if strings.Contains(flatten(scalar), unwanted) {
			t.Errorf("the scalar declaration reports %q:\n%s", unwanted, scalar)
		}
	}
}

// TestExplainReportsMapSpaceEvidence covers what explain adds to the map's
// measures: the short supporting evidence, beside the size and the shared
// condition.
func TestExplainReportsMapSpaceEvidence(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mapFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func CountEqualPairs,")
	flat := flatten(entry)
	for _, want := range []string{
		"size: d = number of distinct values in values, 0 <= d <= len(values), measured over one invocation of the declaration",
		"additional space: Θ(1 + d) (conditional) per invocation",
		"space evidence:",
		"one fixed-size logical entry per distinct key in the input, and no entry per duplicate",
		"retained entries accumulate through the traversal with no deletion, so the peak is one entry per distinct value",
		"the map header, the counter and the returned scalar are each constant-width storage matched by the checker's own object identity",
		"the entries grow with the distinct count d, so the header alone is constant",
		"conditional on: make resolves to the built-in allocation succeeds",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
	// Neither measure leaks to a statement of the declaration, so each is stated
	// exactly once inside the entry.
	for _, label := range []string{"additional space:", "output space:"} {
		if count := strings.Count(entry, label); count != 1 {
			t.Errorf("%q is stated %d times inside the entry, want once:\n%s", label, count, entry)
		}
	}
}

// TestCheckIsInconclusiveForMap keeps the budget command out of the conditional
// storage fact. The map declaration's time bound is unknown, so check evaluates
// it as inconclusive, and no space label reaches the report.
func TestCheckIsInconclusiveForMap(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mapFixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")

	// Twice meets the constant budget. CountEqualPairs' time is unknown, so it
	// is inconclusive.
	if code != checkInconclusive || !strings.Contains(stdout, "1 within, 0 over, 1 inconclusive") {
		t.Fatalf("check returned %d, want partial evidence and exit 3: %s %s", code, stdout, stderr)
	}
	for _, label := range []string{"additional space", "output space", "space evidence", "conditional on"} {
		if strings.Contains(stdout, label) {
			t.Errorf("check reports %q:\n%s", label, stdout)
		}
	}
}

// TestAnnotateCarriesMapSpaceAtEveryDetail covers the generated summary of the
// frequency map at each of the five detail levels: the size the proof states its
// measures in, the two conditional measures, and the one condition they share,
// each stated once, in canonical order, and removed exactly by strip.
//
// Reasoning: CountEqualPairs' time is unknown, so its summary carries the
// analysis's own explanation beside the storage proof's fields. The size, the
// measures, and the condition belong to that declaration alone, and the scalar
// sibling keeps its two constant measures and gains none of them. Widening the
// level adds targets elsewhere and never touches this block.
func TestAnnotateCarriesMapSpaceAtEveryDetail(t *testing.T) {
	want := "Function,Input size,Time,Additional space,Output space,Assumptions"
	for _, detail := range []string{"summary", "blocks", "statements", "expressions", "educational"} {
		t.Run(detail, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": mapFixture})
			path := filepath.Join(root, "demo.go")

			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			annotated := readFileString(t, path)
			block := summaryBlock(t, annotated, "// gobigo| Function: CountEqualPairs\n")
			if got := fieldLabels(block); got != want {
				t.Errorf("CountEqualPairs' summary states %s, want %s:\n%s", got, want, block)
			}
			for _, line := range []string{
				"// gobigo| Input size: d = number of distinct values in values, 0 <= d <= len(values)",
				"// gobigo| Additional space: Θ(1 + d) (conditional)",
				"// gobigo| Output space: Θ(1) (conditional)",
				"// gobigo| Assumptions: make resolves to the built-in; allocation succeeds",
			} {
				if !strings.Contains(block, line) {
					t.Errorf("CountEqualPairs' summary lacks %q:\n%s", line, block)
				}
			}
			for _, unwanted := range []string{"Total space:", "Cumulative allocation:"} {
				if strings.Contains(block, unwanted) {
					t.Errorf("CountEqualPairs' summary states %q:\n%s", unwanted, block)
				}
			}
			// The size and the condition belong to the map alone, and the scalar
			// sibling keeps its two measures, so each label is stated the expected
			// number of times over the whole file.
			for _, tc := range []struct {
				label string
				want  int
			}{
				{"Input size:", 1}, {"Assumptions:", 1}, {"Cumulative allocation:", 0}, {"Total space:", 0},
				{"Additional space:", 2}, {"Output space:", 2},
			} {
				if count := strings.Count(annotated, tc.label); count != tc.want {
					t.Errorf("%q appears %d times in the file, want %d:\n%s", tc.label, count, tc.want, annotated)
				}
			}
			scalar := summaryBlock(t, annotated, "// gobigo| Function: Twice\n")
			for _, label := range []string{"Input size:", "Assumptions:", "Cumulative allocation:"} {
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
			if got := readFileString(t, path); got != mapFixture {
				t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, mapFixture)
			}
		})
	}
}
