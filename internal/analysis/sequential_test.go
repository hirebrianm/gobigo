package analysis_test

import (
	"fmt"
	"strings"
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

// TestSequentialSameSliceStaysLinear covers two complete traversals of one slice
// parameter.
//
// Reasoning: both loops visit every element of the same slice, one after the other, so
// the combined visits are 2n — but only one length grows, so the bound stays the
// linear class in the parameter's own symbol rather than the pair's additive class.
// The declaration states that one size and carries no record of its own, and each loop
// keeps the proof and the count it established over that same slice. A parameter the
// source already names n takes the next free symbol for its length.
func TestSequentialSameSliceStaysLinear(t *testing.T) {
	for _, tc := range []struct{ parameter, symbol string }{{"xs", "n"}, {"n", "m"}} {
		src := decl(fmt.Sprintf(`func F(%s []int)int{
  total:=0
  for _,v:=range %s{total+=v}
  for _,w:=range %s{total+=w}
  return total
 }`, tc.parameter, tc.parameter, tc.parameter))
		report, _ := analyzeSource(t, src)
		f := declarationOf(t, report, "F")
		dimension := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol,
			Definition: tc.symbol + " = len(" + tc.parameter + ")"}
		if f.Time.Growth != analysis.GrowthLinear || f.Time.Kind != analysis.Theta ||
			f.Time.Expression != "1 + "+tc.symbol || f.Time.Certainty != analysis.CertaintyEstablished ||
			len(f.Time.Assumptions) > 0 || len(f.Time.Evidence) == 0 || carriesAForeignFact(f) ||
			f.Time.Dimension != dimension || f.Time.InnerDimension != (analysis.Dimension{}) {
			t.Errorf("%s: %s %+v", tc.parameter, f.Reason, f.Time)
		}
		// The combined visits are the one figure this rule adds over two separate
		// proofs, so the evidence has to state it in the symbol the bound uses.
		if !evidenceStates(f.Time.Evidence, "add to 2"+tc.symbol) {
			t.Errorf("%s: the evidence does not state the 2%s visits: %v", tc.parameter, tc.symbol, f.Time.Evidence)
		}
		for _, anchor := range []struct{ loop, body string }{
			{"for _,v:=range " + tc.parameter, "total+=v"},
			{"for _,w:=range " + tc.parameter, "total+=w"},
		} {
			loop := resultAt(t, report, src, anchor.loop)
			if loop.Time.Growth != analysis.GrowthLinear || loop.Time.Dimension != dimension ||
				loop.Trips == nil || loop.Trips.Dimension != dimension {
				t.Errorf("%s lost its own proof at %q: %+v", tc.parameter, anchor.loop, loop.Time)
			}
			// Each body statement counts over the loop that holds it, so the two
			// cumulative records name two different loops and one shared size.
			work := resultAt(t, report, src, anchor.body).Cumulative
			if work == nil || work.Loop != loop.Target.Range.Start.Line ||
				work.Over != analysis.CumulativeRange || work.Dimension != dimension ||
				work.Count != tc.symbol || work.Expression != tc.symbol {
				t.Errorf("%s: %q does not count over %q: %+v", tc.parameter, anchor.body, anchor.loop, work)
			}
		}
	}
}

// TestSequentialSameSliceIgnoresAnUnusedParameter keeps the coverage of the old
// left+left refusal fixture, now as a positive.
//
// Reasoning: only the two ranged parameters enter the proof, and both name the same
// object, so a second parameter the loops never touch contributes no size and cannot
// spoil the single linear bound.
func TestSequentialSameSliceIgnoresAnUnusedParameter(t *testing.T) {
	src := decl("func F(xs,ys []int)int{c:=0;for range xs{c++};for range xs{c++};return c}")
	report, _ := analyzeSource(t, src)
	f := declarationOf(t, report, "F")
	dimension := analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}
	if f.Time.Growth != analysis.GrowthLinear || f.Time.Expression != "1 + n" ||
		f.Time.Certainty != analysis.CertaintyEstablished || len(f.Time.Evidence) == 0 ||
		carriesAForeignFact(f) || f.Time.Dimension != dimension ||
		f.Time.InnerDimension != (analysis.Dimension{}) {
		t.Errorf("%s %+v", f.Reason, f.Time)
	}
}

// TestSequentialSameSliceKeyedWritesStayLinear covers bodies that write through the
// loop's own key.
//
// Reasoning: a keyed store is part of the traversal proof, so each pass still visits
// every element once and the length is untouched. The bound therefore counts the same
// 2n visits, and the evidence claims the length is unchanged while claiming nothing
// about the elements the stores read or change.
func TestSequentialSameSliceKeyedWritesStayLinear(t *testing.T) {
	src := decl(`func Double(values []int) int {
  total:=0
  for i:=range values{values[i]*=2;total+=values[i]}
  for i:=range values{values[i]++;total+=values[i]}
  return total
 }`)
	report, _ := analyzeSource(t, src)
	f := declarationOf(t, report, "Double")
	dimension := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
	if f.Time.Growth != analysis.GrowthLinear || f.Time.Expression != "1 + n" ||
		f.Time.Certainty != analysis.CertaintyEstablished || len(f.Time.Assumptions) > 0 ||
		len(f.Time.Evidence) == 0 || carriesAForeignFact(f) || f.Time.Dimension != dimension ||
		f.Time.InnerDimension != (analysis.Dimension{}) {
		t.Errorf("%s %+v", f.Reason, f.Time)
	}
	// The length claim is what makes the second pass read the same size, so it has to
	// be stated. The elements are stored into here, so no clause may claim they are
	// unchanged — the word "element" itself is fine, the claim is not.
	if !evidenceStates(f.Time.Evidence, "length unchanged") {
		t.Errorf("the evidence does not state that the length is unchanged: %v", f.Time.Evidence)
	}
	for _, evidence := range f.Time.Evidence {
		if strings.Contains(evidence, "elements unchanged") {
			t.Errorf("the evidence claims the elements are unchanged: %q", evidence)
		}
	}
}

// TestSequentialSameSliceRefusals keeps the shapes that stay unproved even when both
// traversals read one parameter: a third scan, the same input nested inside itself, a
// reslice between the passes, an unknown call and an early exit. Each of them breaks
// either the two-loop shape or the claim that both passes see the whole slice.
func TestSequentialSameSliceRefusals(t *testing.T) {
	const first = "for _,v:=range xs{c+=v};"
	const second = "for _,w:=range xs{c+=w};"
	for _, body := range []string{
		first + second + first,
		"for range xs{for range xs{c++}};",
		first + "xs=xs[:0];" + second,
		first + "c=unknown(c);" + second,
		"for _,v:=range xs{if c==0{break};c+=v};" + second,
		"return c;" + first + second,
	} {
		src := decl("func unknown(int)int", "func F(xs []int)int{c:=0;"+body+"return c}")
		r, _ := analyzeSource(t, src)
		// A refusal has to come from the rules, so the fixture must type-check first.
		if r.IllTyped {
			t.Errorf("%s: the fixture does not type-check: %v", body, r.TypeErrors)
			continue
		}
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

// evidenceStates reports whether any evidence clause contains the given claim.
func evidenceStates(evidence []string, claim string) bool {
	for _, clause := range evidence {
		if strings.Contains(clause, claim) {
			return true
		}
	}
	return false
}
