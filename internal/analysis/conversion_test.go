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

// TestConversionComposesAProvedScan covers the composed growing conversion: the
// conversion's own step is one fixed-width operation, so a proved scan under it
// composes through the shared straight-line sum and the whole states that scan's
// bound over the caller's own size, as cost only and never about the converted
// value or the storage. The rows hold the sizes beside it.
func TestConversionComposesAProvedScan(t *testing.T) {
	for _, tc := range []struct{ name, caller, bound, scan string }{
		{
			name:   "a declared type narrows a proved scan",
			caller: "func Counted(xs []int) Count { return Count(Sum(xs)) }",
			bound:  "Θ(1 + n)/established",
			// The traversal is charged once, at the scan call, and keeps the bound
			// it earned on its own.
			scan: "Sum(xs)",
		},
		{
			name:   "two independent lengths add to one bound",
			caller: "func Wide(a, b []int) Count { return Count(Sum(a) + Sum(b)) }",
			bound:  "Θ(1 + n + m)/established",
		},
		{
			name:   "one object scanned by two parts stays one size",
			caller: "func Twice(xs []int) Count { return Count(Sum(xs) + Sum(xs)) }",
			bound:  "Θ(1 + n)/established",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource("type Count int32\n\n" + tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declared := declarationOf(t, report, compositionName(tc.caller))
			if got := describeBound(declared); got != tc.bound {
				t.Errorf("the declaration is %s, want %s\n  reason: %s", got, tc.bound, declared.Reason)
			}
			if len(declared.Time.Assumptions) != 0 {
				t.Errorf("the declaration carries assumptions %v, want none", declared.Time.Assumptions)
			}
			if carriesAForeignFact(declared) {
				t.Error("the declaration carries a count, a storage measure or an advice record")
			}
			// The conversion is charged once at its own call, over the operand work.
			call := onlyResultAt(t, report, src, tc.caller[strings.Index(tc.caller, "Count("):],
				analysis.TargetExpression, "explicit conversion")
			if got := describeBound(call); got != tc.bound {
				t.Errorf("the conversion call is %s, want %s\n  reason: %s", got, tc.bound, call.Reason)
			}
			// The conversion states the cost of the step beside it, the boundary the
			// sizes actually leave and the cost-only claim about the converted value.
			emptyInput := "an empty input still costs Θ(1)"
			if tc.bound == "Θ(1 + n + m)/established" {
				emptyInput = "an input empty in both sizes"
			}
			if !containsEvidence(call.Time.Evidence, emptyInput) {
				t.Errorf("the conversion call does not state the empty-input fact: %v", call.Time.Evidence)
			}
			if !containsEvidence(call.Time.Evidence, "never a guarantee about the converted value") {
				t.Errorf("the conversion call does not state the cost-only fact: %v", call.Time.Evidence)
			}
			if tc.scan != "" {
				scan := onlyResultAt(t, report, src, tc.scan, analysis.TargetExpression, "forwards")
				if got := describeBound(scan); got != linearBound {
					t.Errorf("the scan is %s, want %s\n  reason: %s", got, linearBound, scan.Reason)
				}
			}
		})
	}
}

// TestConversionRefusesWhatTheCombinationRefuses holds the refusals beside the
// composed conversion: a third size, a possible index trap, a statement ahead of
// the scan, an operand the rules cannot cost, a duplicate alias and a shadow
// function each stay at the ordinary unknown, so each refusal is the refused
// premise and not the conversion's shape.
func TestConversionRefusesWhatTheCombinationRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, caller, reason string
		// types holds declarations the fixture states beside the helpers, ahead of
		// the caller, so the caller stays the one declaration compositionName reads.
		types string
		// broken marks a fixture whose source the checker rejects, which is the
		// premise the case is about and not an invalid fixture.
		broken bool
		// callReason, when set, is the refusal the conversion frames at its own
		// call over the refused operand.
		callReason string
	}{
		{
			name:   "a third size joins the operand",
			caller: "func Three(a, b, c []int) Count { return Count(Sum(a) + Sum(b) + Sum(c)) }",
			types:  "type Count int32",
			reason: "more than one input size",
		},
		{
			// Go does not order the operands of `+`, so xs[0] is only a possible
			// index trap here, not one ordered before or after the scan.
			name:   "a possible index trap refuses the completion",
			caller: "func Trapped(xs []int) Count { return Count(Sum(xs) + xs[0]) }",
			types:  "type Count int32",
			reason: "the operation may not run to completion",
		},
		{
			// A statement ahead of the conversion refuses the whole completion on
			// its own, even though the conversion result alone supports growth.
			name:   "a statement before the scan refuses the completion",
			caller: "func Prior(xs []int, d int) Count { _ = 1 / d; return Count(Sum(xs)) }",
			types:  "type Count int32",
			reason: "the operation may not run to completion",
		},
		{
			name:   "an operand the rules cannot cost stays refused",
			caller: "func Unknown(xs []int) Count { return Count(Fetch(xs)) }",
			types:  "type Count int32\n\nfunc Fetch(xs []int) int",
			reason: "call to Fetch is not a supported operation",
			// The conversion frames the refused operand as its own at the call.
			callReason: "the conversion cannot be classified because its operand cannot",
		},
		{
			// The alias is declared twice over, so the checker rejects the written
			// name while go/types still holds a usable int32. Inside the ill-typed
			// file the operand call is unsupported on its own, so this case pins
			// the refused-name reason and proves no scan.
			name:   "a conversion to a type the checker rejected",
			caller: "func Bad(xs []int) Broken { return Broken(Sum(xs)) }",
			types:  "type Broken = int32\n\ntype Broken = int32",
			reason: "rests on a name the type checker rejected",
			broken: true,
		},
		{
			// The shadowing function is no scalar leaf and its own declaration is
			// unproved, so the call is the ordinary unsupported call and never
			// reaches the conversion rule at all.
			name:   "a shadow function is not a conversion",
			caller: "func Shadowed(xs []int) int { return int64(Sum(xs)) }",
			types:  "func int64(v int) int { return fetch(v) }\n\nfunc fetch(v int) int",
			reason: "call to int64 is not a supported operation",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.types + "\n\n" + tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tc.broken {
				t.Fatalf("invalid fixture: ill typed = %v, want %v: %v",
					report.IllTyped, tc.broken, report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, compositionName(tc.caller)), tc.reason)
			if tc.callReason != "" {
				call := onlyResultAt(t, report, src, tc.caller[strings.Index(tc.caller, "Count("):],
					analysis.TargetExpression, "the conversion cannot be classified")
				wantUnknown(t, call, tc.callReason)
			}
		})
	}
	// One sound `type Broken = int32` is admitted and proves its scan, so the
	// refused case above states its premise by reason alone: the refusal is the
	// rejected declaration and not the alias, the parameter or the conversion.
	src := compositionSource("type Broken = int32\n\nfunc Bad(xs []int) Broken { return Broken(Sum(xs)) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	declared := declarationOf(t, report, "Bad")
	if got := describeBound(declared); got != linearBound {
		t.Errorf("the healthy alias is %s, want %s\n  reason: %s", got, linearBound, declared.Reason)
	}
}

// TestConversionShadowPremiseDischargesInAnIntactSet holds the one premise the
// conversion's own step carries and the one evidence that discharges it. Read as
// one file, `int64(Sum(xs))` is conditional on the predeclared type name, and the
// bound is the scan's. Under an intact active directory the settled evidence
// stands in place of that one assumption, so the same bound is established there
// and its evidence records the active set.
//
// The len residual keeps the premise the directory cannot discharge for a growing
// bound: `int64(Sum(xs) + len(xs))` stays conditional in the directory too, on
// the len shadow alone, because settlement promotes a conditional Θ(1) and this
// bound grows.
func TestConversionShadowPremiseDischargesInAnIntactSet(t *testing.T) {
	const caller = `func Widened(xs []int) int64 { return int64(Sum(xs)) }

func Residual(xs []int) int64 { return int64(Sum(xs) + len(xs)) }
`
	const shadow = "no unchecked source shadows the predeclared type int64"
	src := compositionSource(caller)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	widened := declarationOf(t, report, "Widened")
	if got := describeBound(widened); got != "Θ(1 + n)/conditional" {
		t.Errorf("Widened is %s, want Θ(1 + n)/conditional\n  reason: %s", got, widened.Reason)
	}
	if !slices.Equal(widened.Time.Assumptions, []string{shadow}) {
		t.Errorf("Widened assumptions = %v, want the type shadow alone", widened.Time.Assumptions)
	}
	residual := declarationOf(t, report, "Residual")
	if got := describeBound(residual); got != "Θ(1 + n)/conditional" {
		t.Errorf("Residual is %s, want Θ(1 + n)/conditional\n  reason: %s", got, residual.Reason)
	}
	if len(residual.Time.Assumptions) != 2 {
		t.Errorf("Residual assumptions = %v, want the len and type premises", residual.Time.Assumptions)
	}

	loaded := directoryLoad(t, packageInput("a.go", compositionHelpers+caller))
	directory := directoryReport(t, loaded, "a.go")
	if directory.IllTyped {
		t.Fatalf("invalid fixture: %v", directory.TypeErrors)
	}
	settled := declarationOf(t, directory, "Widened")
	if got := describeBound(settled); got != "Θ(1 + n)/established" {
		t.Errorf("the directory reading is %s, want Θ(1 + n)/established\n  reason: %s",
			got, settled.Reason)
	}
	if len(settled.Time.Assumptions) != 0 {
		t.Errorf("the directory reading carries assumptions %v, want none", settled.Time.Assumptions)
	}
	// The discharged evidence travels with the conversion itself.
	dirSrc := "package p\n" + compositionHelpers + caller + "\n"
	call := onlyResultAt(t, directory, dirSrc, "int64(Sum(xs))",
		analysis.TargetExpression, "explicit conversion")
	if got := describeBound(call); got != "Θ(1 + n)/established" {
		t.Errorf("the directory conversion call is %s, want Θ(1 + n)/established\n  reason: %s",
			got, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence,
		"every active non-test Go file of the directory was checked together, "+
			"so no unchecked file can shadow the predeclared type int64 in this build context") {
		t.Errorf("the directory conversion call does not record the settled evidence: %v", call.Time.Evidence)
	}
	kept := declarationOf(t, directory, "Residual")
	if got := describeBound(kept); got != "Θ(1 + n)/conditional" {
		t.Errorf("the directory Residual is %s, want the same conditional bound\n  reason: %s",
			got, kept.Reason)
	}
	if len(kept.Time.Assumptions) != 1 || !strings.Contains(kept.Time.Assumptions[0], "len") {
		t.Errorf("the directory Residual assumptions = %v, want the len premise alone",
			kept.Time.Assumptions)
	}
}

// TestConversionDoesNotEstablishStorageOrLeaf keeps the conversion route off the
// storage and leaf records.
//
// Reasoning: a conversion-only body makes F a wrapper of its own, so the call of it
// reads the bound that declaration states and the evidence names the wrapper route —
// and nothing more. The conversion still establishes no space, and the nearby control
// keeps the no-scalar-leaf obligation: a division ahead of the conversion refuses the
// body's completion, so that declaration is no wrapper and the call of it keeps the
// refusal the scalar-leaf rule states.
func TestConversionDoesNotEstablishStorageOrLeaf(t *testing.T) {
	src := decl("type Count int", "func F(v int)Count{return Count(v)}", "func Call(x int)Count{return F(x)}")
	r, _ := analyzeSource(t, src)
	f := declarationOf(t, r, "F")
	if !f.Time.Supported() || f.Space != nil {
		t.Fatal("a time proof alone cannot establish space")
	}
	call := wantResult(t, r, src, analysis.TargetExpression, "F(x)")
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence, "that declaration is a free-function wrapper") {
		t.Errorf("the call evidence lacks the wrapper clause: %v", call.Time.Evidence)
	}

	trapped := decl("type Count int", "func G(v int)Count{ _ = 1 / v; return Count(v) }",
		"func CallG(x int)Count{return G(x)}")
	rt, _ := analyzeSource(t, trapped)
	if rt.IllTyped {
		t.Fatalf("invalid fixture: %v", rt.TypeErrors)
	}
	wantUnknown(t, wantResult(t, rt, trapped, analysis.TargetExpression, "G(x)"), "not a scalar leaf")
}

// TestConversionWrapperComposesAConstantBound covers the conversion-only body the
// wrapper rule now admits: `uint(x)` is a checked fixed-width scalar conversion, so
// Narrow is a declaration the ordinary rules already bound and a call of it reads that
// bound like any other wrapper.
//
// Reasoning: the conversion to a predeclared name keeps the type shadow premise, so
// the isolated read states a constant conditional on it, at the declaration and at the
// call alike, and the call's evidence names the wrapper route. A clean active directory
// settles that one premise and the same bound is established there.
func TestConversionWrapperComposesAConstantBound(t *testing.T) {
	const body = `func Narrow(x int64) uint { return uint(x) }

func Via(x int64) uint { return Narrow(x) }
`
	const shadow = "no unchecked source shadows the predeclared type uint"
	src := "package demo\n" + body
	isolated, _ := analyzeSource(t, src)
	if isolated.IllTyped {
		t.Fatalf("invalid fixture: %v", isolated.TypeErrors)
	}
	for _, name := range []string{"Narrow", "Via"} {
		result := declarationOf(t, isolated, name)
		if describeBound(result) != conditionalBound ||
			!slices.Equal(result.Time.Assumptions, []string{shadow}) {
			t.Errorf("isolated %s: %s, assumptions %q", name, describeBound(result), result.Time.Assumptions)
		}
	}
	call := wantResult(t, isolated, src, analysis.TargetExpression, "Narrow(x)")
	if got := describeBound(call); got != conditionalBound {
		t.Errorf("the isolated call is %s, want %s\n  reason: %s", got, conditionalBound, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence, "that declaration is a free-function wrapper") {
		t.Errorf("the isolated call evidence lacks the wrapper clause: %v", call.Time.Evidence)
	}

	directory := directoryReport(t, directoryLoad(t, packageInput("conv.go", body)), "conv.go")
	if directory.IllTyped {
		t.Fatalf("invalid fixture: %v", directory.TypeErrors)
	}
	for _, name := range []string{"Narrow", "Via"} {
		result := declarationOf(t, directory, name)
		if describeBound(result) != establishedBound || len(result.Time.Assumptions) != 0 {
			t.Errorf("directory %s: %s, assumptions %q", name, describeBound(result), result.Time.Assumptions)
		}
	}
}

// TestConversionWrapperCarriesAGrowingActual covers a constant conversion wrapper
// handed an actual whose own cost grows: the call is the invocation plus the cost of
// every argument, so `F(Sum(xs))` states the scan's bound over the caller's own size.
func TestConversionWrapperCarriesAGrowingActual(t *testing.T) {
	src := compositionSource("type Count int\n\nfunc F(v int) Count { return Count(v) }\n\n" +
		"func Use(xs []int) Count { return F(Sum(xs)) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if got := describeBound(declarationOf(t, report, "F")); got != establishedBound {
		t.Errorf("F is %s, want %s\n  reason: %s", got, establishedBound,
			declarationOf(t, report, "F").Reason)
	}
	call := wantResult(t, report, src, analysis.TargetExpression, "F(Sum(xs))")
	if got := describeBound(call); got != linearBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, linearBound, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence, "that declaration is a free-function wrapper") {
		t.Errorf("the call evidence lacks the wrapper clause: %v", call.Time.Evidence)
	}
	if got := describeBound(declarationOf(t, report, "Use")); got != linearBound {
		t.Errorf("Use is %s, want %s\n  reason: %s", got, linearBound,
			declarationOf(t, report, "Use").Reason)
	}
}

// TestConversionWrapperStatesTwoIndependentLengths covers a growing conversion wrapper
// over two parameters: the wrapper's own size belongs to its slice parameter, so the
// call maps the actual in that position and charges the other actual, which grows in
// the caller's own size, beside it. A repeated object contributes one size, and the
// bound is established in a clean active set, where the directory settles the
// predeclared type name the conversion inside Wrap carries.
func TestConversionWrapperStatesTwoIndependentLengths(t *testing.T) {
	const wrap = "func Wrap(d int, x []int) int64 { return int64(Sum(x) + d) }"
	const two = "func Use(xs, ys []int) int64 { return Wrap(Sum(xs), ys) }"
	const one = "func Same(xs []int) int64 { return Wrap(Sum(xs), xs) }"
	body := compositionHelpers + "\n\n" + wrap + "\n\n" + two + "\n\n" + one
	src := decl(compositionHelpers, wrap, two, one)
	isolated, _ := analyzeSource(t, src)
	if isolated.IllTyped {
		t.Fatalf("invalid fixture: %v", isolated.TypeErrors)
	}
	// Isolated, the conversion inside Wrap keeps the predeclared type premise, so the
	// mapped call stays conditional on it beside the two lengths.
	call := wantResult(t, isolated, src, analysis.TargetExpression, "Wrap(Sum(xs), ys)")
	if got := describeBound(call); got != "Θ(1 + n + m)/conditional" {
		t.Errorf("the isolated call is %s, want Θ(1 + n + m)/conditional\n  reason: %s",
			got, call.Reason)
	}

	directory := directoryReport(t, directoryLoad(t, packageInput("wrap.go", body)), "wrap.go")
	if directory.IllTyped {
		t.Fatalf("invalid fixture: %v", directory.TypeErrors)
	}
	if got := describeBound(declarationOf(t, directory, "Wrap")); got != linearBound {
		t.Errorf("Wrap is %s, want %s\n  reason: %s", got, linearBound,
			declarationOf(t, directory, "Wrap").Reason)
	}
	twoSizes := wantResult(t, directory, "package p\n"+body, analysis.TargetExpression, "Wrap(Sum(xs), ys)")
	if got := describeBound(twoSizes); got != "Θ(1 + n + m)/established" {
		t.Errorf("the call is %s, want Θ(1 + n + m)/established\n  reason: %s", got, twoSizes.Reason)
	}
	size := compositionSizeOf
	if twoSizes.Time.Dimension != size("xs", "n") || twoSizes.Time.InnerDimension != size("ys", "m") {
		t.Errorf("the call dimensions = %+v and %+v, want %+v and %+v",
			twoSizes.Time.Dimension, twoSizes.Time.InnerDimension, size("xs", "n"), size("ys", "m"))
	}
	if !containsEvidence(twoSizes.Time.Evidence, "that declaration is a free-function wrapper") {
		t.Errorf("the call evidence lacks the wrapper clause: %v", twoSizes.Time.Evidence)
	}
	if !containsEvidence(twoSizes.Time.Evidence, "another actual of this call grows in a second size of its own") {
		t.Errorf("the call does not name where its second size comes from: %v", twoSizes.Time.Evidence)
	}
	// The repeated object contributes one size: the sized actual denotes xs itself and
	// the other actual grows in that same length.
	same := wantResult(t, directory, "package p\n"+body, analysis.TargetExpression, "Wrap(Sum(xs), xs)")
	if got := describeBound(same); got != linearBound {
		t.Errorf("the repeated-object call is %s, want %s\n  reason: %s", got, linearBound, same.Reason)
	}
	if same.Time.Dimension != size("xs", "n") {
		t.Errorf("the repeated-object call states %+v, want the one length of xs", same.Time.Dimension)
	}
}

// TestConversionWrapperRefusesWhatItCannotCarry keeps the refusals beside the admitted
// conversion wrappers.
//
// Reasoning: admitting the conversion syntax decides only that a body holds nothing
// this rule refuses. A recursion that returns to the declaration being proved, a
// recursive shadow of a predeclared type, a conversion to a name the checker rejected
// and a wrapper whose own bound states two sizes each leave the candidate no summary.
// An actual the rules cannot cost and a sized actual the caller rewrote before the
// call keep the candidate's proved summary and refuse the call instead, and each
// keeps the caller unknown.
func TestConversionWrapperRefusesWhatItCannotCarry(t *testing.T) {
	for _, tc := range []struct {
		name, declarations, caller, reason string
		broken                             bool
		// callAnchor, when set, is the expression whose own refusal the case checks
		// beside the caller's, with callReason the refusal it states.
		callAnchor, callReason string
	}{
		{
			name: "a recursion through the conversion body",
			// The conversion operand calls the declaration being proved, so the chain
			// reaches a proof already running and refuses it.
			declarations: "type Count int\n\nfunc F(v int) Count { return Count(F(v)) }",
			caller:       "func Use(x int) Count { return F(x) }",
			reason:       "not a scalar leaf",
		},
		{
			// The shadowing function calls itself by the name it shadows, so the
			// chain reaches a proof already running, and no declaration behind the
			// shadow earns a summary either.
			name: "a recursive shadow of a predeclared type",
			declarations: "func uint(x int64) int { return uint(x) }\n\n" +
				"func Narrow(x int64) int { return uint(x) }",
			caller: "func Via(x int64) int { return Narrow(x) }",
			reason: "not a scalar leaf",
		},
		{
			name: "a conversion to a type the checker rejected",
			declarations: "type Broken = int32\n\ntype Broken = int32\n\n" +
				"func F(v int) Broken { return Broken(v) }",
			caller: "func Use(x int) Broken { return F(x) }",
			reason: "not a scalar leaf",
			broken: true,
		},
		{
			// The declaration keeps the refusal the inner callee states, and the call
			// of the wrapper frames the same actual as the argument it cannot compose.
			name: "an actual the rules cannot cost",
			declarations: "type Count int\n\nfunc F(v int) Count { return Count(v) }\n\n" +
				"func Fetch(xs []int) int",
			caller:     "func Use(xs []int) Count { return F(Fetch(xs)) }",
			reason:     "call to Fetch is not a supported operation",
			callAnchor: "F(Fetch(xs))",
			callReason: "no composable bound",
		},
		{
			// The caller rewrites ys before the call, so the wrapper keeps its own
			// summary and the call refuses the rewritten actual.
			name:         "a sized actual the caller rewrote",
			declarations: "func Wrap(d int, x []int) int64 { return int64(Sum(x) + d) }",
			caller:       "func Use(xs, ys []int) int64 { ys = append(ys, 1); return Wrap(Sum(xs), ys) }",
			reason:       "does not denote an unchanged plain []int parameter",
		},
		{
			name:         "a wrapper whose own bound states two sizes",
			declarations: "func Wide(x, y []int) int64 { return int64(Sum(x) + Sum(y)) }",
			caller:       "func Use(xs []int) int64 { return Wide(xs, xs) }",
			reason:       "not a scalar leaf",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(compositionHelpers, tc.declarations, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tc.broken {
				t.Fatalf("invalid fixture: ill typed = %v, want %v: %v",
					report.IllTyped, tc.broken, report.TypeErrors)
			}
			// Whether the candidate earns no summary or the call refuses the
			// actual, the caller keeps the refusal that follows.
			wantUnknown(t, declarationOf(t, report, compositionName(tc.caller)), tc.reason)
			if tc.callAnchor != "" {
				wantUnknown(t, wantResult(t, report, src, analysis.TargetExpression, tc.callAnchor),
					tc.callReason)
			}
		})
	}
}
