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

// TestPackageSelectionSettlesVersusIsolated covers the min and max keys: the
// package run settles the clamp over the whole active directory and the constant
// budget passes it, while the isolated run keeps all three assumptions and stays
// inconclusive. The settled evidence names each built-in it replaced, and no
// reason claims an outstanding shadow.
func TestPackageSelectionSettlesVersusIsolated(t *testing.T) {
	workspace(t, map[string]string{"clamp.go": minMaxClampSource})

	out, _, code := execute(t, "check", "--package", "--json", "--max-time="+budgetToken, "clamp.go")
	if code != exitSuccess {
		t.Fatalf("exit %d\n%s", code, out)
	}
	doc := decodeCheckJSON(t, out)
	if doc.Mode != "package" || doc.Outcome != "pass" {
		t.Errorf("mode/outcome = %q/%q, want package/pass", doc.Mode, doc.Outcome)
	}
	if len(doc.Findings) != 1 {
		t.Fatalf("findings = %+v, want one entry", doc.Findings)
	}
	finding := doc.Findings[0]
	if finding.Name != "func Limit" || finding.Verdict != "within" ||
		finding.Time.Certainty != "established" || len(finding.Time.Assumptions) != 0 {
		t.Fatalf("%s = %+v, want an established assumption-free bound", finding.Name, finding)
	}
	evidence := strings.Join(finding.Time.Evidence, " ")
	if !strings.Contains(evidence, "every active non-test Go file of the directory was checked together") {
		t.Errorf("the evidence does not record the active set: %v", finding.Time.Evidence)
	}
	for _, name := range []string{"len", "min", "max"} {
		if !strings.Contains(evidence, "predeclared "+name+" in this build context") {
			t.Errorf("the evidence does not record the settled %s: %v", name, finding.Time.Evidence)
		}
	}
	if strings.Contains(finding.Reason, "shadow") {
		t.Errorf("the settled reason still claims a shadow: %q", finding.Reason)
	}

	out, _, code = execute(t, "check", "--json", "--max-time="+budgetToken, "clamp.go")
	if code != checkInconclusive {
		t.Fatalf("isolated exit %d, want %d", code, checkInconclusive)
	}
	doc = decodeCheckJSON(t, out)
	if len(doc.Findings) != 1 {
		t.Fatalf("findings = %+v, want one entry", doc.Findings)
	}
	isolated := doc.Findings[0]
	if isolated.Verdict != "inconclusive" || isolated.Time.Certainty != "conditional" ||
		len(isolated.Time.Assumptions) != 3 {
		t.Fatalf("isolated Limit = %+v, want a conditional inconclusive bound over three assumptions",
			isolated)
	}
	for _, assumption := range isolated.Time.Assumptions {
		if !strings.Contains(assumption, "another file of the same package") {
			t.Errorf("the isolated report lost an unchecked-sibling assumption: %q", assumption)
		}
	}
}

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
		nilSettledClause,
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
