package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

const (
	packageShadow   = "no file outside the checked set shadows the predeclared "
	packageLength   = packageShadow + "len"
	packageCapacity = packageShadow + "cap"
)

func withSibling(t *testing.T, code string) analysis.Report {
	t.Helper()
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		{Path: "/fixtures/source.go", Data: []byte(code)},
		{Path: "/fixtures/other.go", Data: []byte("package demo\nconst Other = 1")},
	})
	return packageReports(t, files, set)[0]
}

func TestPackageDescriptorScope(t *testing.T) {
	const src = "package demo\nfunc Sizes(xs,ys []int)int { length:=len(xs); capacity:=cap(ys); return length+capacity }"
	report := withSibling(t, src)
	for _, tc := range []struct {
		anchor string
		want   []string
	}{
		{"length:=len(xs)", []string{"no unchecked source shadows the built-in slice length operation"}},
		{"capacity:=cap(ys)", []string{packageCapacity}},
		{"func Sizes", []string{packageLength, packageCapacity}},
	} {
		got := resultAt(t, report, src, tc.anchor).Time
		if got.Certainty != analysis.CertaintyConditional || !slices.Equal(got.Assumptions, tc.want) {
			t.Errorf("%s: %v, %q", tc.anchor, got.Certainty, got.Assumptions)
		}
	}
	isolated, _ := analyzeSource(t, src)
	for _, text := range resultAt(t, isolated, src, "func Sizes").Time.Assumptions {
		if !strings.Contains(text, "another file of the same package") {
			t.Errorf("changed isolated scope: %s", text)
		}
	}
}

func TestPackageConditionalProofs(t *testing.T) {
	pair := triangularFixture()
	report := withSibling(t, pair)
	outer := resultAt(t, report, pair, triangularOuter)
	decl := resultAt(t, report, pair, "func CountEqualPairs(")
	scan := scanFixture()
	first := resultAt(t, withSibling(t, scan), scan, "func FirstIndex(")
	indexed := indexedFixture()
	loops := resultAt(t, withSibling(t, indexed), indexed, indexedOuter)
	_, ok := outer.TriangularDerivation()
	if !ok || decl.OptimizationAdvice() == nil || first.Cases() == nil || loops.Indexed == nil {
		t.Fatal("lost a structured result")
	}
	for _, got := range [][]string{outer.Time.Assumptions, outer.Triangular.Assumptions, decl.Optimization.Assumptions, first.Search.Assumptions} {
		if !slices.Equal(got, []string{packageLength}) {
			t.Errorf("want checked len condition, got %q", got)
		}
	}
	if !slices.Equal(loops.Indexed.Assumptions, []string{"no unchecked source shadows the built-in slice length operation"}) {
		t.Error(loops.Indexed.Assumptions)
	}

	// A different condition cannot justify a proof tied to len.
	for _, bad := range []string{packageCapacity, "no unchecked source shadows the built-in slice length operation", packageLength + " extra", ""} {
		time := outer.Time
		counts := *outer.Triangular
		cases := *first.Search
		advice := *decl.Optimization
		time.Assumptions = []string{bad}
		counts.Assumptions = time.Assumptions
		cases.Assumptions = time.Assumptions
		advice.Assumptions = time.Assumptions
		changed := outer
		changed.Triangular = &counts
		if _, ok := changed.TriangularDerivation(); ok || time.ValidTriangularTime() || cases.Valid() || advice.Valid() {
			t.Errorf("invalid precondition accepted: %q", bad)
		}
	}
}
