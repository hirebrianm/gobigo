package analysis_test

import (
	"testing"
)

// Same-file shadowing invalidates the proof even when the call type-checks.
func TestSpaceCloneShadowedBuiltins(t *testing.T) {
	const decl = "func Clone(values []int) []int { out:=make([]int,len(values)); copy(out,values); return out }"
	for _, tc := range []struct {
		name, shadow string
		illTyped     bool
	}{
		{"len", "func len(xs []int) int { return 0 }", false},
		{"copy", "func copy(dst, src []int) {}", false},
		{"make", "func make(typ int, size int) int { return 0 }", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n"+tc.shadow+"\n"+decl+"\n")
			if report.IllTyped != tc.illTyped {
				t.Fatalf("unexpected type diagnostics: %v", report.TypeErrors)
			}
			if result := declarationOf(t, report, "Clone"); result.Space != nil {
				t.Errorf("shadowed %s produced a space bound", tc.name)
			}
		})
	}
}

func TestCloneSpaceWithUnresolvedSibling(t *testing.T) {
	const source = "package demo\nfunc Other() int { return missing }\nfunc Clone(values []int) []int { out:=make([]int,len(values)); copy(out,values); return out }"
	report, _ := analyzeSource(t, source)
	if !report.IllTyped || declarationOf(t, report, "Other").Space != nil {
		t.Fatal("expected only Other to have incomplete evidence")
	}
	if s := declarationOf(t, report, "Clone").Space; s == nil || !s.Supported() {
		t.Fatal("a sibling error erased the clone proof")
	}
}
