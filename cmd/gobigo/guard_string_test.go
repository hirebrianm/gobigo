package main

import (
	"fmt"
	"strings"
	"testing"
)

// TestGuardedStringReturnsGuide holds the analysis guide's guarded string
// returns example to its claim: the documented source is the source the
// command runs, the declaration reports Θ(1), and explain states the evidence
// of the fixed-size descriptor behind the bound.
//
// Reasoning: the example is a complete package with one declaration, so the
// whole report belongs to OrDefault. The bound is established, not conditional,
// because nothing in the file rests on a built-in or an unloaded import.
func TestGuardedStringReturnsGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Guarded string returns", "go")
	workspace(t, map[string]string{"demo.go": src})

	stdout, stderr, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("analyze: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("analyze stderr = %q, want empty", stderr)
	}
	declaration := fmt.Sprintf("func OrDefault, line %d: Θ(1)", lineOf(t, src, "func OrDefault"))
	if !strings.Contains(flatten(stdout), declaration) {
		t.Errorf("analyze does not report the declaration, missing %q:\n%s", declaration, stdout)
	}

	stdout, stderr, code = execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("explain: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("explain stderr = %q, want empty", stderr)
	}
	for _, want := range []string{
		"fixed-size string descriptor",
		"the condition has constant cost",
	} {
		if !strings.Contains(flatten(stdout), want) {
			t.Errorf("explain does not contain %q:\n%s", want, stdout)
		}
	}
}
