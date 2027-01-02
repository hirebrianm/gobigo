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

func TestConversionDoesNotEstablishStorageOrLeaf(t *testing.T) {
	src := decl("type Count int", "func F(v int)Count{return Count(v)}", "func Call(x int)Count{return F(x)}")
	r, _ := analyzeSource(t, src)
	f := declarationOf(t, r, "F")
	if !f.Time.Supported() || f.Space != nil {
		t.Fatal("a time proof alone cannot establish space")
	}
	wantUnknown(t, wantResult(t, r, src, analysis.TargetExpression, "F(x)"), "not a scalar leaf")
}
