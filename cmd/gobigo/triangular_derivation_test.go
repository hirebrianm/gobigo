package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pairDerivation is the two equations the outer loop's derivation states, the first
// summing comparisons and the second simplifying their sum plus the overhead into the
// proved bound.
const (
	pairDerivationSum   = "Σ(0 ≤ i < n) (n - i - 1) = n·(n - 1)/2"
	pairDerivationTotal = "Θ(1 + n + n·(n - 1)/2) = Θ(1 + n²)"
	pairDerivationField = pairDerivationSum + ", and " + pairDerivationTotal
)

// TestExplainShowsThePairDerivationOnce covers how explain presents the derivation.
//
// Reasoning: the derivation connects the counts explain already states to the proved
// bound beside them, so it is stated once, under its own label, on the outer loop's own
// result. The summary command states declarations alone and shows nothing of it, and no
// other result of the file carries an equation.
func TestExplainShowsThePairDerivationOnce(t *testing.T) {
	workspace(t, map[string]string{"demo.go": triangularFixture})
	stdout, _, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}

	outerHeading := fmt.Sprintf("statement, line %d:2:", lineOf(t, triangularFixture, triangularOuter))
	entry := flatten(entryOf(t, stdout, outerHeading))
	for _, want := range []string{"derivation: " + pairDerivationSum, pairDerivationTotal} {
		if !strings.Contains(entry, want) {
			t.Errorf("the outer loop does not state %q:\n%s", want, entry)
		}
	}
	if count := strings.Count(stdout, "Σ"); count != 1 {
		t.Errorf("the sum appears %d times in the report, want once:\n%s", count, stdout)
	}

	analyze, _, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d", code, exitSuccess)
	}
	if strings.Contains(analyze, "derivation") || strings.Contains(analyze, "Σ") {
		t.Errorf("the summary carries the derivation:\n%s", analyze)
	}
}

// TestEducationalAnnotationStatesTheDerivationField covers the field the educational
// level adds and the bytes it round-trips through.
//
// Reasoning: the field belongs to the pair's outer loop alone and to the educational
// level alone, and the serializer places it in its canonical position between the
// subexpression groups and the assumption and reasoning fields. Annotating twice
// changes nothing, a dry run previews no change, and stripping restores the source,
// which is what holds the new field to the same reversibility the pair's counts
// already have.
func TestEducationalAnnotationStatesTheDerivationField(t *testing.T) {
	for _, detail := range detailLevels {
		if detail == "educational" {
			continue
		}
		root := workspace(t, map[string]string{"demo.go": triangularFixture})
		if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
			t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
		}
		if strings.Contains(readFileString(t, filepath.Join(root, "demo.go")), "// gobigo| Bound:") {
			t.Errorf("the %s level states a Bound field:\n%s", detail,
				readFileString(t, filepath.Join(root, "demo.go")))
		}
	}

	root := workspace(t, map[string]string{"demo.go": triangularFixture})
	path := filepath.Join(root, "demo.go")
	if _, stderr, code := execute(t, "annotate", "--detail=educational", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	block := statementBlock(t, annotated, triangularOuter)

	fields := blockFields(block)
	if !slices.Contains(fields, "Bound: "+pairDerivationField) {
		t.Errorf("missing or incorrect derivation in %q", fields)
	}
	var labels []string
	for _, field := range fields {
		label, _, _ := strings.Cut(field, ":")
		labels = append(labels, label)
	}
	want := []string{"Input size", "Time", "Iterations", "Evaluations", "Subexpression", "Bound", "Assumptions", "Reason"}
	if !slices.Equal(labels, want) {
		t.Errorf("outer loop fields = %v, want %v", labels, want)
	}

	// A second run recognizes what it inserted and changes no byte, the dry run states
	// the same on the diagnostic stream, and stripping restores the source exactly.
	_, dryRun, code := execute(t, "annotate", "--dry-run", "--detail=educational", "demo.go")
	if code != exitSuccess {
		t.Fatalf("dry run: code = %d, want %d (stderr %q)", code, exitSuccess, dryRun)
	}
	if !strings.Contains(dryRun, "demo.go: unchanged") {
		t.Errorf("the dry run reports a change:\n%s", dryRun)
	}
	_, second, code := execute(t, "annotate", "--detail=educational", "demo.go")
	if code != exitSuccess {
		t.Fatalf("second annotate: code = %d, want %d (stderr %q)", code, exitSuccess, second)
	}
	if !strings.Contains(second, "demo.go: unchanged") {
		t.Errorf("the second run reports a change:\n%s", second)
	}
	if got := readFileString(t, path); got != annotated {
		t.Errorf("the second run rewrote the file:\n%q\nwant\n%q", got, annotated)
	}
	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != triangularFixture {
		t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, triangularFixture)
	}
}
