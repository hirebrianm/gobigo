package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

func TestFixedWidthConversions(t *testing.T) {
	const shadow = "no unchecked source shadows the predeclared type "
	for _, tc := range []struct {
		src, expr   string
		assumptions []string
	}{
		{decl("type Weight int", "func F(v float64)Weight{return Weight(v)}"), "Weight(v)", nil},
		{decl("type Count = int", "func F(v uint64)Count{return Count(v)}"), "Count(v)", nil},
		{decl("type Flag bool", "func F(v bool)Flag{return Flag(v)}"), "Flag(v)", nil},
		{decl("type Pair complex64", "func F(v complex128)Pair{return Pair(v)}"), "Pair(v)", nil},
		{decl("func F(v rune)byte{return byte(v)}"), "byte(v)", []string{shadow + "byte"}},
		{decl("func F(v float64)int{return int(int(v))}"), "int(int(v))", []string{shadow + "int"}},
		{decl("func F(v []int)int{return int(len(v))}"), "int(len(v))", []string{lenAssumption, shadow + "int"}},
		{decl("func F(v []int)int{return int(cap(v))}"), "int(cap(v))", []string{capAssumption, shadow + "int"}},
	} {
		r, _ := analyzeSource(t, tc.src)
		expr := wantResult(t, r, tc.src, analysis.TargetExpression, tc.expr)
		want := establishedBound
		if len(tc.assumptions) > 0 {
			want = conditionalBound
		}
		for _, v := range []analysis.Result{expr, declarationOf(t, r, "F")} {
			if describeBound(v) != want || len(v.Time.Evidence) == 0 || !slices.Equal(v.Time.Assumptions, tc.assumptions) {
				t.Errorf("%s: %s %q (%s)", tc.expr, describeBound(v), v.Time.Assumptions, v.Reason)
			}
		}
		if !strings.Contains(expr.Reason, "explicit conversion") {
			t.Error(expr.Reason)
		}
	}
}

func TestConversionRequiresScalarEvidence(t *testing.T) {
	for _, tc := range []struct{ src, anchor string }{
		{decl("func F(x int)string{return string(x)}"), "string(x)"},
		{decl("type Text = string", "func F(x int)Text{return Text(x)}"), "Text(x)"},
		{decl("type Raw []byte", "func F(x string)Raw{return Raw(x)}"), "Raw(x)"},
		{decl("func F(x string)[]byte{return []byte(x[:])}"), "[]byte(x[:])"},
		{decl("type Ptr *int", "func F(p *int)Ptr{return Ptr(p)}"), "Ptr(p)"},
		{decl("type Out interface{}", "func F(x int)Out{return Out(x)}"), "Out(x)"},
		{decl("func F[T ~int](x T)T{return T(x)}"), "T(x)"},
		{decl("func Ext()int", "type Num int", "func F()Num{return Num(Ext())}"), "Num(Ext())"},
		{decl("func F(xs []int)int{return int(xs...)}"), "int(xs...)"},
		{decl("func F(x int)int{return int(x,x)}"), "int(x,x)"},
		{decl("func F()int{return int()}"), "int()"},
		{decl("func F()int{return int(missing)}"), "int(missing)"},
		{decl("func F(x float64)int{return int(x>0)}"), "int(x>0)"},
		{decl("func F()byte{return byte(300)}"), "byte(300)"},
	} {
		r, _ := analyzeSource(t, tc.src)
		v := wantResult(t, r, tc.src, analysis.TargetExpression, tc.anchor)
		if v.Time.Supported() || len(v.Time.Assumptions) != 0 || v.Reason == "" {
			t.Errorf("%s: %+v", tc.anchor, v.Time)
		}
	}
}

// Distinguish malformed calls from a missing type or an invalid operand.
func TestConversionDiagnostics(t *testing.T) {
	for _, tc := range []struct{ arg, reason string }{
		{"x,x", "wrong number of arguments"},
		{"x...", "ellipsis"},
		{"256", "no type for the conversion"},
		{"1 << 800", "the conversion is inside a subtree"},
	} {
		expr := "T(" + tc.arg + ")"
		src := decl("type T byte", "func F(x uint8)T{return "+expr+"}")
		r, _ := analyzeSource(t, src)
		v := wantResult(t, r, src, analysis.TargetExpression, expr)
		wantUnknown(t, v, tc.reason)
	}
}

func TestConversionOrSiblingFunction(t *testing.T) {
	const expr = "int(v)"
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("f.go", "func F(v int64)int64{return int64(int(v))}"),
		packageInput("shadow.go", "func int(v int64)int64{return int(v)}"),
	})
	for _, selection := range [][]syntax.File{files[:1], files} {
		r := packageReports(t, selection, set)[0]
		v := wantResult(t, r, "package p\nfunc F(v int64)int64{return int64(int(v))}\n", analysis.TargetExpression, expr)
		if r.IllTyped || v.Supported() != (len(selection) == 1) {
			t.Errorf("selection %d: %s, %v", len(selection), v.Reason, r.TypeErrors)
		}
		if len(selection) == 1 && v.Time.Certainty != analysis.CertaintyConditional {
			t.Error("lost shadow assumption")
		}
	}
}

func TestConversionDoesNotEstablishStorageOrLeaf(t *testing.T) {
	src := decl("type Count int", "func F(v int)Count{return Count(v)}", "func Call(x int)Count{return F(x)}")
	r, _ := analyzeSource(t, src)
	f := declarationOf(t, r, "F")
	if !f.Time.Supported() || f.Space != nil {
		t.Fatal("a time proof alone cannot establish space")
	}
	wantUnknown(t, wantResult(t, r, src, analysis.TargetExpression, "F(x)"), "not a scalar leaf")
}
