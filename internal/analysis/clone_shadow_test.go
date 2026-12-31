package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Same-file shadowing invalidates the proof even when the call type-checks: the
// time rule reads the one shape match the storage rule does, so a shadowed
// built-in leaves the declaration stating neither.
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
			result := declarationOf(t, report, "Clone")
			if result.Space != nil {
				t.Errorf("shadowed %s produced a space bound", tc.name)
			}
			if result.Time.Supported() {
				t.Errorf("shadowed %s produced a time bound:\n%s", tc.name, dumpResults(report))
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
	// The unrelated neighbor leaves the time proof as well: both records rest on
	// the declaration's own shape, so the conditional bound survives beside the
	// record.
	if got := describeBound(declarationOf(t, report, "Clone")); got != "Θ(1 + n)/conditional" {
		t.Errorf("a sibling error erased the clone time bound: %s", got)
	}
}

// TestCloneRefusedBySiblingCopy covers the package-mode view of the built-in
// assumption. A sibling declaring its own copy leaves the call well typed, so the
// checker reports nothing, but copy no longer resolves to the predeclared
// built-in and the family's one recognition refuses the declaration: it states
// neither time nor storage, whichever order the two files were discovered in.
// The same declaration analyzed alone keeps its conditional proof, because the
// sibling is outside the set the file alone sees.
func TestCloneRefusedBySiblingCopy(t *testing.T) {
	const cloneDecl = "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); return out }"
	const shadowDecl = "func copy(a, b []int) int { return 0 }"
	cloneSnap, shadowSnap := packageInput("clone.go", cloneDecl), packageInput("shadow.go", shadowDecl)
	for _, selection := range [][]source.Snapshot{
		{cloneSnap, shadowSnap}, {shadowSnap, cloneSnap},
	} {
		files, set := syntax.DiscoverTogether(selection)
		found := 0
		for _, report := range packageReports(t, files, set) {
			if report.IllTyped {
				t.Fatalf("the sibling copy leaves the call well typed: %v", report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Kind != analysis.TargetFunction || result.Name != "Clone" {
					continue
				}
				found++
				if result.Time.Supported() {
					t.Errorf("the sibling copy produced a time bound:\n%s", dumpResults(report))
				}
				if result.Space != nil {
					t.Errorf("the sibling copy produced a space bound:\n%s", dumpResults(report))
				}
			}
		}
		if found != 1 {
			t.Fatalf("the ordering found %d Clone declarations, want exactly 1", found)
		}
	}
	isolated, _ := analyzeSource(t, decl(cloneDecl))
	clone := declarationOf(t, isolated, "Clone")
	if got := describeBound(clone); got != "Θ(1 + n)/conditional" {
		t.Errorf("the isolated clone states %s, want the conditional bound", got)
	}
	if clone.Space == nil || !clone.Space.Supported() {
		t.Error("the isolated clone states no supported storage record")
	}
}
