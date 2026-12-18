package main

import (
	"strings"
	"testing"
)

// TestSubsliceGuide covers the documented subslice example end to end.
//
// Reasoning: the guide's own source is what a reader runs, so the test runs it. The
// bounds here are plain parameters, so the proof carries no assumption and the
// constant budget passes rather than staying inconclusive as it does for a bound that
// reads len or cap. The evidence names what the return actually does — a fixed number
// of slice operations, their constant-time checks, and one fixed-size descriptor over
// shared backing data — and says nothing about the range of the bounds or about what
// retains the shared storage afterwards.
func TestSubsliceGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Returning a subslice or substring", "go")
	workspace(t, map[string]string{"demo.go": src})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")
	if code != exitSuccess {
		t.Fatalf("check returned %d (stderr %q):\n%s", code, stderr, stdout)
	}
	for _, want := range []string{
		"demo.go: func Window, line 3: Θ(1)",
		"1 within, 0 over, 0 inconclusive",
		"1 established, 0 conditional, 0 unknown",
		"outcome: pass",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}

	explained, _, explainCode := execute(t, "explain", "demo.go")
	if explainCode != exitSuccess {
		t.Fatalf("explain returned %d:\n%s", explainCode, explained)
	}
	text := flatten(explained)
	for _, want := range []string{"fixed number of slice operations", "bounds checks", "backing data",
		"fixed-size descriptor", "return of a subslice or substring view into existing storage"} {
		if !strings.Contains(text, want) {
			t.Errorf("explain omits %q:\n%s", want, explained)
		}
	}
}
