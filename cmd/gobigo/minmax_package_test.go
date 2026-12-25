package main

import (
	"fmt"
	"strings"
	"testing"
)

// minMaxClampSource is one self-contained clean package holding the realistic
// capacity clamp: a length read clamped from below at zero by both selection
// built-ins.
const minMaxClampSource = `package p

// Limit clamps a bound into the slice.
func Limit(xs []int, bound int) int { return max(0, min(len(xs), bound)) }
`

// TestPackageExplainLimitShowsSettledProof reads the real flattened explain
// --package report for the clamp and asserts the settled proof it shows: the
// established bound, the body and selection reasons and the active-set
// evidence, with neither stale clause about outstanding assumptions. The check
// JSON carries no reason for a finding, so this is where the wording is read.
func TestPackageExplainLimitShowsSettledProof(t *testing.T) {
	workspace(t, map[string]string{"clamp.go": minMaxClampSource})
	limit := fmt.Sprintf("func Limit, line %d: Θ(1)", lineOf(t, minMaxClampSource, "func Limit("))

	out, _, code := execute(t, "explain", "--package", "clamp.go")
	if code != exitSuccess {
		t.Fatalf("exit %d\n%s", code, out)
	}
	flat := flatten(out)
	if !strings.Contains(flat, limit) || strings.Contains(flat, limit+" (conditional)") {
		t.Errorf("explain --package does not show the established bound: %s", out)
	}
	for _, proof := range []string{
		"the body performs only supported constant-time operations",
		"min of fixed-width numeric operands",
		"max of fixed-width numeric operands",
		packageSettledClause,
	} {
		if !strings.Contains(flat, proof) {
			t.Errorf("explain --package does not show the proof %q: %s", proof, out)
		}
	}
	for _, stale := range []string{"conditional on its assumptions", "under the stated assumptions"} {
		if strings.Contains(flat, stale) {
			t.Errorf("explain --package keeps the stale clause %q: %s", stale, out)
		}
	}
}
