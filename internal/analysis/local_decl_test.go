package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func TestLocalCompileTimeDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		illTyped         bool
	}{
		{"constant", "const unit=4;return x*unit", establishedBound, false},
		{"constant group", "const (one=1;two=one+1);return x+two", establishedBound, false},
		{"local type", "type count = int; var n count;return n+x", establishedBound, false},
		{"conditional", "const extra=1; return len(xs)+extra", conditionalBound, false},
		{"call remains unknown", "type value int;return f()", boundUnknown, false},
		{"store remains unknown", "const n=2;var a [n]int;return a[0]", boundUnknown, false},
		{"invalid constant", "const x1 = f(); return x", boundUnknown, true},
		{"invalid type", "type Bad Missing;return x", boundUnknown, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("func Total(x int,xs []int,f func()int)int{" + tc.body + "}")
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tc.illTyped {
				t.Fatalf("type errors: %v", report.TypeErrors)
			}
			r := declarationOf(t, report, "Total")
			if got := describeBound(r); got != tc.want {
				t.Errorf("Total = %s, want %s (%s)", got, tc.want, r.Reason)
			}
			if r.Time.Supported() && !strings.Contains(strings.Join(r.Time.Evidence, " "), "runtime work") {
				t.Errorf("missing evidence: %v", r.Time.Evidence)
			}
			anchor, _, _ := strings.Cut(tc.body, ";")
			local := resultAt(t, report, src, anchor)
			if !strings.Contains(local.Reason, "no per-execution cost") {
				t.Errorf("unexpected reason: %s", local.Reason)
			}
			if local.Kind != analysis.TargetStatement || local.Time.Supported() {
				t.Errorf("unexpected declaration result: %v %s", local.Kind, describeBound(local))
			}
		})
	}
}

func TestClosureLocalConstant(t *testing.T) {
	src := decl("var twice = func(x int)int{const k=2;return k*x}")
	report, _ := analyzeSource(t, src)
	closure := wantResult(t, report, src, analysis.TargetClosure, "func(x int)")
	if got := describeBound(closure); got != establishedBound {
		t.Errorf("closure = %s (%s)", got, closure.Reason)
	}
	if resultAt(t, report, src, "var twice").Time.Supported() {
		t.Error("unexpected bound on package initialization")
	}
}
