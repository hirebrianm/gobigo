package analysis_test

import (
	"fmt"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func TestSequentialSizes(t *testing.T) {
	for _, tc := range []struct{ left, right, a, b string }{
		{"xs", "ys", "n", "m"}, {"ys", "xs", "n", "m"}, {"n", "m", "p", "q"}, {"p", "n", "m", "q"}, {"π", "σ", "n", "m"},
	} {
		// Parameters are listed in reverse traversal order.
		src := decl(fmt.Sprintf(`func F(%s,%s []int)int{
   l,r:=0,0
   for _,v:=range %s{l+=v}
   r++
   for _,w:=range %s{r+=w}
   return l+r
  }`, tc.right, tc.left, tc.left, tc.right))
		report, _ := analyzeSource(t, src)
		f := declarationOf(t, report, "F")
		d := func(name, symbol string) analysis.Dimension {
			return analysis.Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ")"}
		}
		if f.Time.Growth != analysis.GrowthSequentialRanges || f.Time.Kind != analysis.Theta ||
			f.Time.Expression != "1 + "+tc.a+" + "+tc.b || f.Time.Certainty != analysis.CertaintyEstablished ||
			len(f.Time.Assumptions) > 0 || len(f.Time.Evidence) == 0 || carriesAForeignFact(f) ||
			f.Time.Dimension != d(tc.left, tc.a) || f.Time.InnerDimension != d(tc.right, tc.b) {
			t.Errorf("%+v: %s %+v", tc, f.Reason, f.Time)
		}
		for _, name := range []string{tc.left, tc.right} {
			loop := resultAt(t, report, src, "for _,v")
			if name == tc.right {
				loop = resultAt(t, report, src, "for _,w")
			}
			if loop.Time.Growth != analysis.GrowthLinear || loop.Time.Dimension.Name != name ||
				loop.Trips == nil || loop.Trips.Dimension.Name != name || loop.Time.InnerDimension != (analysis.Dimension{}) {
				t.Errorf("%s lost its local proof: %+v", name, loop.Time)
			}
		}
	}
}

func TestSequentialVsNested(t *testing.T) {
	src := decl("func Add(xs,ys []int)int{c:=0;for range xs{c++};for range ys{c++};return c}",
		"func Product(xs,ys []int)int{c:=0;for range xs{for range ys{c++}};return c}",
		"func Sum(xs,ys []int)int{c:=0;for _,x:=range xs{c+=x};for _,y:=range ys{c+=y};return c}")
	r, _ := analyzeSource(t, src)
	for _, name := range []string{"Add", "Sum"} {
		if got := declarationOf(t, r, name).Time; got.Expression != "1 + n + m" || got.Growth != analysis.GrowthSequentialRanges {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := declarationOf(t, r, "Product").Time; got.Growth != analysis.GrowthNestedRanges || got.Expression != "1 + n·(m + 1)" {
		t.Error(got)
	}
}

func TestSequentialRefusals(t *testing.T) {
	const left = "for range xs{c++};"
	const right = "for range ys{c++};"
	for _, body := range []string{
		left + left,
		left + right + left,
		left + "ys=ys[:0];" + right,
		left + "ys=xs;" + right,
		left + "if c>0{return c};" + right,
		left + "for range xs{c++};" + right,
		left + "c=unknown(c);" + right,
		"for range xs{ys=nil};" + right,
		"for range xs{c+=missing};" + right,
		"for range xs{if c==0{break};c++};" + right,
		left + "for range ys{c+=unknown(c)};",
		left + "other:=ys;for range other{c++};",
		left + right + "c=xs[0];",
		"return c;" + left + right,
		left + "go unknown(c);" + right,
	} {
		src := decl("func unknown(int)int", "func F(xs,ys []int)int{c:=0;"+body+"return c}")
		r, _ := analyzeSource(t, src)
		if f := declarationOf(t, r, "F"); f.Supported() {
			t.Errorf("%s: %s", body, f.Reason)
		}
	}
}

func TestSequentialRequiresTwoProvedLoops(t *testing.T) {
	for _, sig := range []string{"(xs []any,ys []int)", "[T any](xs,ys []T)", "(xs,ys []string)"} {
		src := decl("func F" + sig + "int{c:=0;for range xs{c++};for range ys{c++};return c}")
		r, _ := analyzeSource(t, src)
		if f := declarationOf(t, r, "F"); f.Supported() {
			t.Errorf("%s: %s", sig, f.Reason)
		}
	}
}

func TestSequentialUnsupportedResult(t *testing.T) {
	src := decl("func F(xs,ys []int)any{c:=0;for range xs{c++};for range ys{c++};return c}")
	r, _ := analyzeSource(t, src)
	if f := declarationOf(t, r, "F"); f.Supported() {
		t.Errorf("unchecked result conversion: %s", f.Reason)
	}
}
