package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// checkGuardResult asserts the bound and the assumption count of one
// declaration and returns the result for further checks.
func checkGuardResult(t *testing.T, report analysis.Report, function, want string, assumptions int) analysis.Result {
	t.Helper()
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != want {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, want, result.Reason)
	}
	if got := len(result.Time.Assumptions); got != assumptions {
		t.Errorf("%d assumptions, want %d: %v", got, assumptions, result.Time.Assumptions)
	}
	return result
}

// checkGuardReturn is the positive check the guard tables share: the fixture
// is well typed, the named declaration reports the exact bound want with the
// expected assumption count, the bound carries evidence, and the result claims
// no space. It returns the result for the caller's own checks.
func checkGuardReturn(t *testing.T, src, function, want string, assumptions int) analysis.Result {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	result := checkGuardResult(t, report, function, want, assumptions)
	if len(result.Time.Evidence) == 0 {
		t.Error("a supported bound carries no evidence")
	}
	if result.Space != nil {
		t.Error("unexpected space measure")
	}
	return result
}

// checkGuardRefusal asserts a well-typed fixture the rule turns away: the
// named declaration reports an unknown bound, and the failure carries the
// reason the rule gives.
func checkGuardRefusal(t *testing.T, src, function string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture should be well typed, but is not: %v\n  source: %s", report.TypeErrors, src)
	}
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("%s reports %s, want %s\n  reason: %s", function, got, boundUnknown, result.Reason)
	}
}

// checkGuardIllTyped asserts a malformed fixture: the type error, not the
// rule, is the first thing found, and the named declaration then reports an
// unknown bound.
func checkGuardIllTyped(t *testing.T, src, function string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v\n  source: %s", report.TypeErrors, src)
	}
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("%s reports %s, want %s", function, got, boundUnknown)
	}
}

// checkGuardProof asserts the named declaration is supported and its proof
// carries every required phrase and none of the forbidden ones.
func checkGuardProof(t *testing.T, src, function string, required, forbidden []string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	result := declarationOf(t, report, function)
	if !result.Time.Supported() {
		t.Fatalf("bound = %s, want a supported bound\n  reason: %s\n  source: %s",
			describeBound(result), result.Reason, src)
	}
	proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
	for _, phrase := range required {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the proof lacks %q:\n%s", phrase, proof)
		}
	}
	for _, phrase := range forbidden {
		if strings.Contains(proof, phrase) {
			t.Errorf("the proof carries %q:\n%s", phrase, proof)
		}
	}
}

// checkGuardScope asserts the scope facts a guarded declaration proof must not
// disturb: the declaration reports want, while the guard statement and every
// listed return anchor stay unknown in isolation.
func checkGuardScope(t *testing.T, src, function, want, guardAnchor string, returnAnchors ...string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, function)); got != want {
		t.Fatalf("the declaration reports %s, want %s", got, want)
	}
	branch := findResult(t, report, src, analysis.TargetStatement, guardAnchor)
	if branch == nil {
		t.Fatalf("no statement result for the guard of %s", function)
	}
	if got := describeBound(*branch); got != boundUnknown {
		t.Errorf("the if statement reports %s, want it to stay unknown", got)
	}
	for _, anchor := range returnAnchors {
		stmt := findResult(t, report, src, analysis.TargetStatement, anchor)
		if stmt == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if got := describeBound(*stmt); got != boundUnknown {
			t.Errorf("the guarded return %q reports %s, want it to stay unknown", anchor, got)
		}
	}
}
