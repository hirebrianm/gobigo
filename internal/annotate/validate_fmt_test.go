package annotate

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This is a white-box test of the FMT-1 formatter safeguard, the final validation
// step validateCandidate runs once per changed file. It is internal because the
// safeguard is unexported logic: the conservative planner rules keep the public
// Insert path from producing an unstable candidate for clean source, so the refusal
// decision itself is verified here rather than through a fixture that the planner
// would already have skipped.

// cleanOriginal is gofmt-clean source whose two var declarations are adjacent.
const cleanOriginal = "package p\n\nvar x = 1\nvar longer = 2\n\nfunc f() {}\n"

// unstableCandidate is what the consecutive-declaration defect produced: a separated
// summary block placed between two adjacent declarations. gofmt rewrites it by
// inserting a blank line before the block, so it is not gofmt-stable.
const unstableCandidate = "package p\n\nvar x = 1\n// gobigo:begin\n// gobigo| Time: O(1)\n// gobigo:end:sep\n\nvar longer = 2\n\nfunc f() {}\n"

func TestFmtStability(t *testing.T) {
	// A clean original paired with a candidate the formatter would change is refused.
	if reason := fmtStability([]byte(cleanOriginal), []byte(unstableCandidate)); reason == "" {
		t.Error("fmtStability(clean original, unstable candidate) = \"\", want an actionable refusal reason")
	}
	// A clean original paired with a gofmt-stable candidate is allowed.
	if reason := fmtStability([]byte(cleanOriginal), []byte(cleanOriginal)); reason != "" {
		t.Errorf("fmtStability(clean original, stable candidate) = %q, want empty", reason)
	}
	// An original the formatter would already change is outside the FMT-1 guarantee,
	// so it is not checked and any candidate is allowed.
	dirty := []byte("package p\n\nvar x   =   1\nfunc f() {}\n")
	if fmtStable(dirty) {
		t.Fatalf("the dirty fixture is unexpectedly gofmt-stable; this test needs an original the formatter would change")
	}
	if reason := fmtStability(dirty, []byte(cleanOriginal)); reason != "" {
		t.Errorf("fmtStability(dirty original, any candidate) = %q, want empty", reason)
	}
}

// TestValidateCandidateRejectsFormattingRegression verifies that the final
// candidate validator actually invokes the formatting safeguard, independently
// of the placement planner.
func TestValidateCandidateRejectsFormattingRegression(t *testing.T) {
	original := []byte(cleanOriginal)
	file := syntax.Discover([]source.Snapshot{{Path: "/fixture.go", Data: original}})[0]
	if !file.Complete {
		t.Fatal("original fixture did not parse")
	}
	reason := validateCandidate(original, file, []byte(unstableCandidate), 1)
	if !strings.Contains(reason, "FMT-1") {
		t.Fatalf("validateCandidate reason = %q, want FMT-1 refusal", reason)
	}
}
