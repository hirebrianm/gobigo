package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// countdownHuman is the comment a human wrote above the declaration, and countdownCRLF is
// the fixture as a disposable file: CRLF breaks throughout, that comment above the
// declaration, and no final line break.
const countdownHuman = "// SumThrough adds every positive integer through n.\r\n"

// countdownSum is the descending sum the proof admits: a zero-valued accumulator, an
// index short-declared from the parameter, the positive guard, and that index's own i--.
const countdownSum = `func SumThrough(n int) int {
	var total int
	for i := n; i > 0; i-- {
		total += i
	}
	return total
}`

var countdownCRLF = "package demo\r\n\r\n" + countdownHuman + strings.ReplaceAll(countdownSum, "\n", "\r\n")

// The guard the proof rests on and the inclusive guard that admits zero and breaks it.
// Both are CRLF, so one constant spells each side of the one-line edit.
const (
	countdownProvedGuard    = "\tfor i := n; i > 0; i-- {\r\n"
	countdownInclusiveGuard = "\tfor i := n; i >= 0; i-- {\r\n"
)

// The fields each proved block states, in the order it states them. Every figure belongs
// to one block and is stated there once, so each list is exact rather than a set of
// substrings: the two constant storage measures ride on the declaration alone, and the
// body's own constant time stays beside the cumulative figure carried over its count.
var (
	countdownDeclarationFields = []string{
		"Function: SumThrough",
		"Input size: N = max(0, n)",
		"Time: Θ(1 + N)",
		"Additional space: Θ(1)",
		"Output space: Θ(1)",
	}
	countdownLoopFields = []string{
		"Input size: N = max(0, n)",
		"Time: Θ(1 + N)",
	}
	countdownBodyFields = []string{
		"Input size: N = max(0, n) at loop entry",
		"Time: Θ(1)",
		"Cumulative time: Θ(N)",
		"Executions: N (per execution)",
	}
)

// TestCountdownAnnotationLifecycleRetiresWhenTheGuardChanges covers the descending sum
// through the whole annotation lifecycle.
//
// Reasoning: the statements level has to reach the body and not stop at the control
// structures, and each block states its own figures and nothing else, so the three lists
// above are compared whole. An unchanged source has to annotate to the same bytes, and
// strip has to hand them back down to the missing final break. Replacing the guard with
// the one that admits zero breaks the proof, so the refresh retires the size, the
// measures and both cumulative figures together while the human comment and the CRLF
// breaks are not the tool's to change.
func TestCountdownAnnotationLifecycleRetiresWhenTheGuardChanges(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": countdownCRLF})
	path := filepath.Join(root, "demo.go")

	// assertBytesPreserved states that a written file keeps every break CRLF and adds no
	// final break, the source having none.
	assertBytesPreserved := func(action, text string) {
		t.Helper()
		breaks, pairs := strings.Count(text, "\n"), strings.Count(text, "\r\n")
		if pairs != breaks {
			t.Errorf("%s wrote %d bare line breaks among %d, want every break to stay CRLF",
				action, breaks-pairs, breaks)
		}
		if strings.HasSuffix(text, "\n") {
			t.Errorf("%s added the final line break the source never had", action)
		}
	}

	if _, stderr, code := execute(t, "annotate", "--detail=statements", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	assertBytesPreserved("annotate", annotated)

	// The field assertions read the same bytes with the breaks folded back to LF, so the
	// block helpers can address their lines without restating the endings.
	blocks := strings.ReplaceAll(annotated, "\r\n", "\n")
	for _, check := range []struct {
		label string
		block string
		want  []string
	}{
		{"the declaration", summaryBlock(t, blocks, "// gobigo| Function: SumThrough\n"),
			countdownDeclarationFields},
		{"the loop", statementBlock(t, blocks, "for i := n; i > 0; i-- {"), countdownLoopFields},
		{"the body", statementBlock(t, blocks, "total += i"), countdownBodyFields},
	} {
		if got := blockFields(check.block); !slices.Equal(got, check.want) {
			t.Errorf("%s states %v, want %v:\n%s", check.label, got, check.want, check.block)
		}
	}

	// An unchanged source annotates to the same bytes, and strip hands them back.
	if _, second, code := execute(t, "annotate", "--detail=statements", "demo.go"); code != exitSuccess ||
		!strings.Contains(second, "demo.go: unchanged") {
		t.Fatalf("the second annotate: code = %d, want %d (stderr %q)", code, exitSuccess, second)
	}
	if got := readFileString(t, path); got != annotated {
		t.Errorf("the second run rewrote the file:\n%q\nwant\n%q", got, annotated)
	}
	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != countdownCRLF {
		t.Errorf("stripping did not restore the source bytes:\n%q\nwant\n%q", got, countdownCRLF)
	}

	// The one-line guard edit on the annotated file is what the refresh retires against,
	// and the same edit on the clean source is what strip has to hand back afterwards.
	if count := strings.Count(annotated, countdownProvedGuard); count != 1 {
		t.Fatalf("the annotated file carries the proved guard %d times, want once", count)
	}
	edited := strings.Replace(countdownCRLF, countdownProvedGuard, countdownInclusiveGuard, 1)
	write(t, path, strings.Replace(annotated, countdownProvedGuard, countdownInclusiveGuard, 1))

	if _, stderr, code := execute(t, "annotate", "--detail=statements", "demo.go"); code != exitSuccess {
		t.Fatalf("refresh: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	refreshed := readFileString(t, path)
	assertBytesPreserved("refresh", refreshed)
	if !strings.Contains(refreshed, countdownHuman) {
		t.Errorf("the refresh dropped the human comment:\n%s", refreshed)
	}
	// Every figure the proof rested on is refused by its label whatever value sits
	// beside it, and neither bound survives as a value either.
	for _, stale := range []string{
		"Input size:", "Additional space:", "Output space:", "Cumulative time:", "Executions:",
		"Θ(1 + N)", "Θ(N)",
	} {
		if strings.Contains(refreshed, stale) {
			t.Errorf("the refresh keeps the stale claim %q:\n%s", stale, refreshed)
		}
	}
	if count := strings.Count(refreshed, "Time: unknown"); count != 2 {
		t.Errorf("the refresh states unknown %d times, want the declaration and its loop:\n%s", count, refreshed)
	}

	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != edited {
		t.Errorf("stripping did not restore the edited source:\n%q\nwant\n%q", got, edited)
	}
}
