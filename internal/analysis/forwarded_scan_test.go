package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The proven helper shapes a forwarded scan may call: a range sum, a simple
// for-range counter, and one parameter the rules prove over two traversals.
const (
	scanSum = `func total(items []int) int {
	s := 0
	for _, v := range items {
		s += v
	}
	return s
}`
	scanCount = `func count(items []int) int {
	c := 0
	for range items {
		c++
	}
	return c
}`
	// scanTwice is the two-pass helper: one parameter the rules prove over two
	// sequential traversals, admitted by that proof and not by its spelling.
	scanTwice = `func twice(items []int) int {
	first := 0
	for _, v := range items {
		first += v
	}
	second := 0
	for _, v := range items {
		second += v
	}
	return first + second
}`
	// scanTwiceShared keeps the same two passes over one accumulator.
	scanTwiceShared = `func twice(items []int) int {
	s := 0
	for _, v := range items {
		s += v
	}
	for _, v := range items {
		s += v
	}
	return s
}`
)

// TestForwardedScanLocal covers the default single-file mode. The whole caller —
// declaration, return and call — earns the helper's bound in a dimension of the
// caller's own parameter, and the call to the wrapper itself earns nothing: the
// proof never chains, and an established caller keeps a bound that exceeds a
// constant instead of collapsing into one.
func TestForwardedScanLocal(t *testing.T) {
	const src = `package demo

` + scanSum + `

func Count(xs []int) int { return total(xs) }

func Use(xs []int) int { return Count(xs) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	helper := onlyResultAt(t, report, src, "func total", analysis.TargetFunction, "")
	if got := describeBound(helper); got != linearBound {
		t.Errorf("total is %s, want %s\n  reason: %s", got, linearBound, helper.Reason)
	}
	declared := onlyResultAt(t, report, src, "func Count", analysis.TargetFunction, "")
	if got := describeBound(declared); got != linearBound {
		t.Errorf("Count is %s, want %s\n  reason: %s", got, linearBound, declared.Reason)
	}
	if declared.Time.Growth != analysis.GrowthLinear {
		t.Errorf("Count growth = %v, want GrowthLinear", declared.Time.Growth)
	}
	want := analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}
	if declared.Time.Dimension != want {
		t.Errorf("Count dimension = %+v, want %+v", declared.Time.Dimension, want)
	}
	if !strings.Contains(declared.Reason, "forwards") {
		t.Errorf("Count reason %q does not name the forwarding", declared.Reason)
	}
	returned := onlyResultAt(t, report, src, "return total(xs)", analysis.TargetStatement, "")
	called := onlyResultAt(t, report, src, "total(xs)", analysis.TargetExpression, "")
	if describeBound(returned) != linearBound || describeBound(called) != linearBound {
		t.Errorf("the return is %s and the call is %s, want %s both",
			describeBound(returned), describeBound(called), linearBound)
	}
	if carriesAForeignFact(called) {
		t.Error("the forwarded call carries a count, a storage measure or an advice record")
	}
	if !containsEvidence(called.Time.Evidence, "preserves its length") {
		t.Errorf("the forwarded call lacks the descriptor fact: %v", called.Time.Evidence)
	}
	// Only the caller's own size is stated anywhere in the record.
	for _, clause := range append([]string{declared.Reason}, called.Time.Evidence...) {
		if strings.Contains(clause, "items") {
			t.Errorf("the helper's own spelling appears in the caller's record: %q", clause)
		}
	}
	// One hop only: the call to the wrapper keeps the ordinary unknown.
	second := onlyResultAt(t, report, src, "Count(xs)", analysis.TargetExpression, "")
	if second.Time.Supported() || !strings.Contains(second.Reason, "this file declares it") {
		t.Errorf("the call to Count is %s, want the ordinary unknown\n  reason: %s",
			describeBound(second), second.Reason)
	}
}

// TestForwardedScanOwnsItsSymbol checks the fresh dimension: a caller whose
// parameter is itself named n is stated in m, and the callee's spelling never
// becomes the caller's size.
func TestForwardedScanOwnsItsSymbol(t *testing.T) {
	const src = `package demo

` + scanSum + `

func Count(n []int) int { return total(n) }
`
	report, _ := analyzeSource(t, src)
	declared := onlyResultAt(t, report, src, "func Count", analysis.TargetFunction, "")
	if got := describeBound(declared); got != "Θ(1 + m)/established" {
		t.Errorf("Count is %s, want Θ(1 + m)/established\n  reason: %s", got, declared.Reason)
	}
	want := analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"}
	if declared.Time.Dimension != want {
		t.Errorf("Count dimension = %+v, want %+v", declared.Time.Dimension, want)
	}
}

// TestForwardedScanCounter covers the other proven helper shape.
func TestForwardedScanCounter(t *testing.T) {
	const src = `package demo

` + scanCount + `

func Count(xs []int) int { return count(xs) }
`
	report, _ := analyzeSource(t, src)
	declared := onlyResultAt(t, report, src, "func Count", analysis.TargetFunction, "")
	if got := describeBound(declared); got != linearBound {
		t.Errorf("Count is %s, want %s\n  reason: %s", got, linearBound, declared.Reason)
	}
}

// TestForwardedScanTwoPasses covers the helper the rules prove over two sequential
// traversals of its one parameter. Both passes visit the length the caller's own
// parameter defines, so the bound is the same Θ(1 + symbol) and only the record
// differs: every level names the two passes of one call and the length it forwards.
func TestForwardedScanTwoPasses(t *testing.T) {
	const src = "package demo\n\n" + scanTwice + "\n\nfunc Count(xs []int) int { return twice(xs) }\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	for label, result := range map[string]analysis.Result{
		"return":   onlyResultAt(t, report, src, "return twice(xs)", analysis.TargetStatement, ""),
		"call":     onlyResultAt(t, report, src, "twice(xs)", analysis.TargetExpression, ""),
		"declared": declarationOf(t, report, "Count"),
	} {
		if got := describeBound(result); got != linearBound {
			t.Errorf("%s is %s, want %s\n  reason: %s", label, got, linearBound, result.Reason)
		}
		if !strings.Contains(result.Reason, "two full") {
			t.Errorf("%s: the reason does not name the two passes: %s", label, result.Reason)
		}
		if carriesAForeignFact(result) {
			t.Errorf("%s: the record carries an unrelated fact: %+v", label, result)
		}
		if !containsEvidence(result.Time.Evidence, "preserves its length") {
			t.Errorf("%s: the record does not state the length it forwards: %v", label, result.Time.Evidence)
		}
		if !containsEvidence(result.Time.Evidence, "two full traversals") {
			t.Errorf("%s: the record does not state both traversals: %v", label, result.Time.Evidence)
		}
		if strings.Contains(result.Reason, "items") {
			t.Errorf("%s: the helper's own spelling appears in the caller's record: %s", label, result.Reason)
		}
	}
}

// TestForwardedScanTwoPassesOwnsItsSymbol is the same proof over a caller whose
// parameter is itself spelled n: the size is stated in m, so the symbol cannot drift
// into the caller's own slice and the helper's spelling stays out of the record. Both
// accumulator spellings of the helper take the same proof.
func TestForwardedScanTwoPassesOwnsItsSymbol(t *testing.T) {
	for _, helper := range []string{scanTwice, scanTwiceShared} {
		src := "package demo\n" + helper + "\nfunc Count(n []int) int { return twice(n) }\n"
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		declared := onlyResultAt(t, report, src, "func Count", analysis.TargetFunction, "")
		if got := describeBound(declared); got != "Θ(1 + m)/established" {
			t.Errorf("Count is %s, want Θ(1 + m)/established\n  reason: %s", got, declared.Reason)
		}
		want := analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"}
		if declared.Time.Dimension != want {
			t.Errorf("Count dimension = %+v, want %+v", declared.Time.Dimension, want)
		}
	}
}

// TestForwardedScanTwoPassesAcrossFiles resolves the two-pass helper from a sibling
// file of the same selection, in either input order, and states the bound in the
// caller's own size.
func TestForwardedScanTwoPassesAcrossFiles(t *testing.T) {
	const caller = "func Count(xs []int) int { return twice(xs) }"
	for _, layout := range [][]source.Snapshot{
		{packageInput("a.go", scanTwice), packageInput("b.go", caller)},
		{packageInput("a.go", caller), packageInput("b.go", scanTwice)},
	} {
		files, set := syntax.DiscoverTogether(layout)
		reports := packageReports(t, files, set)
		var found bool
		for _, report := range reports {
			for _, result := range report.Results {
				if result.Kind == analysis.TargetFunction && result.Name == "Count" {
					found = true
					if got := describeBound(result); got != linearBound {
						t.Errorf("Count is %s, want %s\n  reason: %s", got, linearBound, result.Reason)
					}
					if !strings.Contains(result.Reason, "two full") {
						t.Errorf("Count does not name the two passes: %s", result.Reason)
					}
				}
			}
		}
		if !found {
			t.Error("the caller was not classified")
		}
	}
}

// TestForwardedScanTwoPassRefusals keeps the two-pass admission narrow. Only a pair of
// traversals the rules proved over the helper's own parameter counts, so a reslice
// between the two and a helper that is itself a forwarder both leave the caller at the
// ordinary unknown with no proof leaked into its record.
func TestForwardedScanTwoPassRefusals(t *testing.T) {
	for _, tc := range []struct{ name, helper, caller, anchor string }{
		{
			name: "a reslice between the two passes", anchor: "twice(xs)",
			helper: "func twice(items []int) int { s := 0; for _, v := range items { s += v }; items = items[1:]; " +
				"for _, v := range items { s += v }; return s }",
			caller: "func Count(xs []int) int { return twice(xs) }",
		},
		{
			name: "a helper that forwards is no helper", anchor: "wrap(xs)",
			helper: scanTwice + "\nfunc wrap(items []int) int { return twice(items) }",
			caller: "func Count(xs []int) int { return wrap(xs) }",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package p\n" + tc.helper + "\n" + tc.caller + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, "")
			if call.Time.Supported() || len(call.Time.Evidence) != 0 {
				t.Errorf("the call is %s and leaked %v", describeBound(call), call.Time.Evidence)
			}
			if got := declarationOf(t, report, "Count"); got.Time.Supported() {
				t.Errorf("Count gained a bound: %+v", got.Time)
			}
		})
	}
}

// TestForwardedScanAcrossFiles checks the package mode: the helper may sit in the
// caller's own file or in a selected sibling, in either input order, and the
// selection earns the same bound the combined file does, still stated in the
// caller's own parameter.
func TestForwardedScanAcrossFiles(t *testing.T) {
	const caller = "func Count(xs []int) int { return total(xs) }"
	combined := syntax.Discover([]source.Snapshot{packageInput("combined.go", scanSum+"\n"+caller)})
	alone, err := analysis.Analyze(combined[0])
	if err != nil || alone.IllTyped {
		t.Fatalf("invalid combined fixture: %v", err)
	}
	want := describeBound(declarationOf(t, alone, "Count"))
	for _, layout := range []struct {
		name      string
		selection []source.Snapshot
	}{
		{"helper first", []source.Snapshot{packageInput("a.go", scanSum), packageInput("b.go", caller)}},
		{"caller first", []source.Snapshot{packageInput("a.go", caller), packageInput("b.go", scanSum)}},
		{"same file", []source.Snapshot{packageInput("a.go", scanSum+"\n"+caller)}},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			reports := packageReports(t, files, set)
			var declared, called bool
			for _, report := range reports {
				for _, result := range report.Results {
					if result.Kind == analysis.TargetFunction && result.Name == "Count" {
						declared = true
						if got := describeBound(result); got != want {
							t.Errorf("Count is %s, want %s\n  reason: %s", got, want, result.Reason)
						}
						if result.Time.Dimension.Name != "xs" || result.Time.Dimension.Symbol != "n" {
							t.Errorf("Count dimension = %+v, want the caller's xs in n", result.Time.Dimension)
						}
					}
					if result.Kind == analysis.TargetExpression && result.Time.Supported() &&
						strings.Contains(result.Reason, "forwards") {
						called = true
					}
				}
			}
			if !declared || !called {
				t.Errorf("the declaration was classified = %v, the call = %v", declared, called)
			}
		})
	}
}

// TestForwardedScanScope checks the evidence boundary. The default mode reads only
// the file it was given, so a helper in another file is unknown, and a selection
// that leaves the helper out stays unknown as well.
func TestForwardedScanScope(t *testing.T) {
	const caller = "func Count(xs []int) int { return total(xs) }"
	const callerSrc = "package p\n" + caller + "\n"
	isolated, err := analysis.Analyze(discoverSource(t, callerSrc))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	call := onlyResultAt(t, isolated, callerSrc, "total(xs)", analysis.TargetExpression, "")
	if call.Time.Supported() || !strings.Contains(call.Reason, "not a supported operation") {
		t.Errorf("the isolated call is %s, want unknown\n  reason: %s", describeBound(call), call.Reason)
	}
	files, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("caller.go", caller)})
	single := packageReports(t, files, set)[0]
	unselected := onlyResultAt(t, single, callerSrc, "total(xs)", analysis.TargetExpression, "")
	if unselected.Time.Supported() {
		t.Errorf("an unselected helper earned a bound: %s\n  reason: %s",
			describeBound(unselected), unselected.Reason)
	}
}

// TestForwardedScanRefusals checks the fail-closed shapes: nothing but the one
// precise return of a direct call to a proved helper earns the bound, and every
// refusal keeps the ordinary unknown of a call to a declared non-leaf.
func TestForwardedScanRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, anchor, helper, caller, reason string
		// broken marks the one fixture the checker is meant to reject.
		broken bool
	}{
		{
			name: "the helper holds a type problem", anchor: "total(xs)", broken: true,
			helper: "func total(items []int) int { s := 0; for _, v := range items { s += v }; return wrong }",
			caller: "func Count(xs []int) int { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the helper makes three traversals", anchor: "total(xs)",
			helper: "func total(items []int) int { s := 0; for _, v := range items { s += v }; " +
				"for _, v := range items { s += v }; for _, v := range items { s += v }; return s }",
			caller: "func Count(xs []int) int { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the helper has a named result", anchor: "total(xs)",
			helper: "func total(items []int) (sum int) { s := 0; for _, v := range items { s += v }; return s }",
			caller: "func Count(xs []int) int { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the helper is variadic", anchor: "total(xs)", broken: true,
			helper: "func total(items ...int) int { s := 0; for _, v := range items { s += v }; return s }",
			caller: "func Count(xs []int) int { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the helper takes an aliased slice type", anchor: "total(xs)",
			helper: "type Ints = []int\n" +
				"func total(items Ints) int { s := 0; for _, v := range items { s += v }; return s }",
			caller: "func Count(xs []int) int { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the caller passes an aliased slice type", anchor: "total(xs)",
			helper: scanSum,
			caller: "type Ints = []int\nfunc Count(xs Ints) int { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "both sides spell a different but matching width", anchor: "total(xs)",
			helper: "func total(items []int64) int64 { var s int64; for _, v := range items { s += v }; " +
				"return s }",
			caller: "func Count(xs []int64) int64 { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the helper hands back an aliased int", anchor: "total(xs)",
			helper: "type Total = int\n" +
				"func total(items []int) Total { s := 0; for _, v := range items { s += v }; return s }",
			caller: "func Count(xs []int) int { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the caller hands back an aliased int", anchor: "total(xs)",
			helper: scanSum,
			caller: "type Total = int\nfunc Count(xs []int) Total { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the argument is a different slice", anchor: "total(shared)",
			helper: scanSum + "\nvar shared []int",
			caller: "func Count(xs []int) int { return total(shared) }", reason: "this file declares it",
		},
		{
			name: "the caller passes a derived slice type", anchor: "total(xs)",
			helper: scanSum,
			caller: "type Ints []int\nfunc Count(xs Ints) int { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the caller passes a different element type", anchor: "total(xs)", broken: true,
			helper: scanSum,
			caller: "func Count(xs []int64) int { return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the caller slices the input", anchor: "total(xs[:])",
			helper: scanSum,
			caller: "func Count(xs []int) int { return total(xs[:]) }", reason: "this file declares it",
		},
		{
			name: "the caller adds work", anchor: "total(xs)",
			helper: scanSum,
			caller: "func Count(xs []int) int { n := len(xs); _ = n; return total(xs) }", reason: "this file declares it",
		},
		{
			name: "the caller is a method", anchor: "total(xs)",
			helper: scanSum,
			caller: "type box struct{ xs []int }\nfunc (b box) Count(xs []int) int { return total(xs) }",
			reason: "this file declares it",
		},
		{
			name: "a local hides the helper with the same name", anchor: "total(xs)",
			caller: "func Count(xs []int) int { total := func(items []int) int { return 0 }; return total(xs) }",
			reason: "the cost of a call belongs to its callee",
		},
		{
			name: "a declaration cannot forward to itself", anchor: "A(xs)",
			caller: "func A(xs []int) int { return A(xs) }", reason: "this file declares it",
		},
		{
			name: "mutual forwarding never proves either side", anchor: "B(xs)",
			caller: "func A(xs []int) int { return B(xs) }\nfunc B(xs []int) int { return A(xs) }",
			reason: "this file declares it",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package p\n"
			if tc.helper != "" {
				src += tc.helper + "\n"
			}
			src += tc.caller + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tc.broken {
				t.Fatalf("the fixture is ill-typed = %v, want %v: %v", report.IllTyped, tc.broken,
					report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, "")
			if call.Time.Supported() || !strings.Contains(call.Reason, tc.reason) {
				t.Errorf("the call is %s, want unknown\n  reason: %s", describeBound(call), call.Reason)
			}
		})
	}
}

// TestForwardedScanRefusesAnAssumedHelper checks the other half of the proof a
// helper has to carry: a linear bound that is only conditional on an assumption is
// not an established complete traversal, so the helper keeps its own conditional
// bound and a call to it earns nothing.
func TestForwardedScanRefusesAnAssumedHelper(t *testing.T) {
	const src = `package demo

func total(items []int) int {
	s := 0
	for i := 0; i < len(items); i++ {
		s += items[i]
	}
	return s
}

func Count(xs []int) int { return total(xs) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	helper := onlyResultAt(t, report, src, "func total", analysis.TargetFunction, "")
	if got := describeBound(helper); got != "Θ(1 + n)/conditional" {
		t.Errorf("total is %s, want Θ(1 + n)/conditional\n  reason: %s", got, helper.Reason)
	}
	call := onlyResultAt(t, report, src, "total(xs)", analysis.TargetExpression, "")
	if call.Time.Supported() || !strings.Contains(call.Reason, "this file declares it") {
		t.Errorf("the call is %s, want unknown\n  reason: %s", describeBound(call), call.Reason)
	}
}

func TestForwardedScanRequiresOwnSlice(t *testing.T) {
	for _, body := range []string{
		"var other []int;func F(xs []int) int{return total(other)}",
		"func F(xs []int) int{return total(nil)}",
		"func F(xs []int) int{return total(xs[:])}",
		"func F(xs []int) int{return total(xs)+1}",
		"func F(xs []int) int{xs=nil;return total(xs)}",
		"func F(xs []int) int{return total(append(xs,1))}",
		"func F(xs []int) int{return total(xs)};func G(xs []int)int{return F(xs)}",
	} {
		src := "package demo\n" + scanSum + "\n" + body
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", body, report.TypeErrors)
		}
		name := "F"
		if strings.Contains(body, "func G(") {
			name = "G"
		}
		if got := declarationOf(t, report, name); got.Supported() {
			t.Errorf("%s: %+v", body, got.Time)
		}
	}
}

// A sibling function named len is an ordinary function, even when its
// signature and return value mimic the built-in.
func TestForwardedScanShadowsLen(t *testing.T) {
	const caller = "func Size(xs []int)int{return len(xs)}"
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("caller.go", caller),
		packageInput("length.go", "func len(s []int)int{count:=0;for range s{count++};return count}"),
	})
	r := packageReports(t, files, set)[0]
	if f := declarationOf(t, r, "Size"); describeBound(f) != linearBound || f.Time.Dimension.Name != "xs" {
		t.Errorf("shadowed len: %+v", f.Time)
	}
	solo, err := analysis.Analyze(syntax.Discover([]source.Snapshot{packageInput("caller.go", caller)})[0])
	if err != nil {
		t.Fatal(err)
	}
	if f := declarationOf(t, solo, "Size"); f.Time.Growth != analysis.GrowthConstant || f.Time.Certainty != analysis.CertaintyConditional {
		t.Errorf("isolated len: %+v", f.Time)
	}
}

func TestForwardedScanNeedsValidCaller(t *testing.T) {
	// The call itself is well typed. A diagnostic on the caller's name
	// must still prevent both child records from inheriting a bound.
	for _, caller := range []string{
		"func Duplicate() {}; func Duplicate(xs []int) int { return total(xs) }",
		"func init(xs []int) int { return total(xs) }",
	} {
		src := decl(scanSum, caller)
		r, _ := analyzeSource(t, src)
		if !r.IllTyped {
			t.Fatalf("%s: expected an invalid declaration", caller)
		}
		for _, anchor := range []string{"return total(xs)", "total(xs)"} {
			if child := resultAt(t, r, src, anchor); child.Supported() {
				t.Errorf("%s: %s gained a bound: %+v", caller, anchor, child.Time)
			}
		}
	}
}

// The scan loop composition: a bare range over one of the caller's slice parameters,
// one proved scan of the other added into a zeroed local per iteration, and that local
// returned. The declaration and the loop carry the product of the two sizes; the call
// and the addition alone are linear in the scanned size.

// scanLoopProduct and scanLoopScanned are how describeBound renders the composition's
// two bounds over the default parameter names rounds and values.
const (
	scanLoopProduct = "Θ(1 + n·(m + 1))/established"
	scanLoopScanned = "Θ(1 + m)/established"
)

// scanLoopSource spells the composition over one pair of parameter names, one helper
// and either accepted spelling of the zeroed local.
func scanLoopSource(rounds, values, callee, prelude string) string {
	return "func Work(" + rounds + ", " + values + " []int) int {\n\t" + prelude +
		"\n\tfor range " + rounds + " {\n\t\tcount += " + callee + "(" + values + ")\n\t}\n\treturn count\n}"
}

// scanLoopRoundTypes declares the named slice and the alias a widened outer parameter
// may be written as, and scanLoopSignature is the grouped spelling one widens.
const (
	scanLoopRoundTypes = "type Rounds []byte\n\ntype Bytes = []byte\n"
	scanLoopSignature  = "func Work(rounds, values []int) int"
)

// TestScanLoop covers the positive core over both proved helpers and both spellings
// of the zeroed local. The declaration and the loop take the product bound in the two
// sizes, the call and the addition are linear in the scanned size alone, all four
// records keep the one call an iteration makes apart from the traversals that call
// completes, and the record states the descriptor fact and the length stability even
// where the two parameters share backing storage. The loop also carries its exact body
// count: the outer size the pair assigned it, established, however the scanned length
// and the helper's pass count may vary.
//
// The widened cases take the outer parameter as a slice of numeric or boolean
// elements, named or aliased, while the scanned one stays a plain []int.
func TestScanLoop(t *testing.T) {
	for _, tc := range []struct{ name, rounds, helper, callee, prelude, traversal string }{
		{"one pass", "", scanSum, "total", "count := 0", "one linear traversal"},
		{"one pass, var local", "", scanSum, "total", "var count int", "one linear traversal"},
		{"two passes", "", scanTwice, "twice", "count := 0", "two full"},
		{"one pass, byte rounds", "[]byte", scanSum, "total", "count := 0", "one linear traversal"},
		{"one pass, boolean rounds", "[]bool", scanSum, "total", "count := 0", "one linear traversal"},
		{"one pass, named scalar slice", "Rounds", scanSum, "total", "count := 0", "one linear traversal"},
		{"one pass, aliased scalar slice", "Bytes", scanSum, "total", "count := 0", "one linear traversal"},
		{"two passes, byte rounds", "[]byte", scanTwice, "twice", "count := 0", "two full"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, roundTypes := scanLoopSource("rounds", "values", tc.callee, tc.prelude), ""
			if tc.rounds != "" {
				// The separate-field form is the one that spells each type. A stale
				// target would leave the plain pair behind and widen nothing.
				widened := strings.Replace(work, scanLoopSignature,
					"func Work(rounds "+tc.rounds+", values []int) int", 1)
				if widened == work {
					t.Fatalf("scanLoopSignature does not match the fixture: %q", scanLoopSignature)
				}
				work, roundTypes = widened, scanLoopRoundTypes
			}
			src := "package demo\n\n" + tc.helper + "\n\n" + roundTypes + work + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declared := declarationOf(t, report, "Work")
			if declared.Time.Growth != analysis.GrowthNestedRanges {
				t.Errorf("Work growth = %v, want GrowthNestedRanges", declared.Time.Growth)
			}
			wantOuter := analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"}
			wantInner := analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"}
			if declared.Time.Dimension != wantOuter || declared.Time.InnerDimension != wantInner {
				t.Errorf("Work dimensions = %+v and %+v, want %+v and %+v",
					declared.Time.Dimension, declared.Time.InnerDimension, wantOuter, wantInner)
			}
			loop := onlyResultAt(t, report, src, "for range rounds", analysis.TargetStatement, "")
			call := onlyResultAt(t, report, src, tc.callee+"(values)", analysis.TargetExpression, "")
			addition := onlyResultAt(t, report, src, "count += "+tc.callee+"(values)", analysis.TargetStatement, "")
			// Every record states its bound in the size the pair assigned it, and keeps
			// the one call an iteration makes apart from the traversals that call makes.
			for _, scope := range []struct {
				name      string
				result    analysis.Result
				bound     string
				dimension analysis.Dimension
			}{
				{"the declaration", declared, scanLoopProduct, wantOuter},
				{"the loop", loop, scanLoopProduct, wantOuter},
				{"the call", call, scanLoopScanned, wantInner},
				{"the addition", addition, scanLoopScanned, wantInner},
			} {
				if got := describeBound(scope.result); got != scope.bound {
					t.Errorf("%s is %s, want %s\n  reason: %s", scope.name, got, scope.bound, scope.result.Reason)
				}
				if scope.result.Time.Dimension != scope.dimension {
					t.Errorf("%s is stated in %+v, want %+v", scope.name, scope.result.Time.Dimension, scope.dimension)
				}
				if !strings.Contains(scope.result.Reason, tc.traversal) {
					t.Errorf("%s does not state the traversals one call makes: %s", scope.name, scope.result.Reason)
				}
				if !containsEvidence(scope.result.Time.Evidence, tc.traversal) {
					t.Errorf("%s lacks the traversal fact: %v", scope.name, scope.result.Time.Evidence)
				}
			}
			if !containsEvidence(call.Time.Evidence, "preserves its length") {
				t.Errorf("the call lacks the descriptor fact: %v", call.Time.Evidence)
			}
			if !containsEvidence(loop.Time.Evidence, "overlapping backing storage") {
				t.Errorf("the loop lacks the length stability fact: %v", loop.Time.Evidence)
			}
			if !containsEvidence(loop.Time.Evidence, "fixes the count") {
				t.Errorf("the loop lacks the range-entry fact: %v", loop.Time.Evidence)
			}
			if !containsEvidence(loop.Time.Evidence, "still pays one call per iteration") {
				t.Errorf("the loop lacks the empty-scanned fact: %v", loop.Time.Evidence)
			}
			if !containsEvidence(declared.Time.Evidence, "runs no iterations") {
				t.Errorf("the declaration lacks the empty-ranged fact: %v", declared.Time.Evidence)
			}
			if loop.Trips == nil {
				t.Fatal("the loop states no body count")
			}
			if loop.Trips.Scope != "per entry into this loop" || loop.Trips.Dimension != wantOuter ||
				loop.Trips.Certainty != analysis.CertaintyEstablished {
				t.Errorf("the loop's count = %+v, want %+v per entry into this loop", *loop.Trips, wantOuter)
			}
			if len(loop.Trips.Evidence) == 0 {
				t.Error("the loop's count carries no evidence")
			}
			for _, clause := range loop.Trips.Evidence {
				if strings.TrimSpace(clause) == "" {
					t.Errorf("an evidence clause of the count is blank: %q", clause)
				}
			}
			if !containsEvidence(loop.Trips.Evidence, "nil or empty slice gives zero") {
				t.Errorf("the count lacks the empty-ranged fact: %v", loop.Trips.Evidence)
			}
			if !containsEvidence(loop.Trips.Evidence, "proved complete") {
				t.Errorf("the count lacks the completion fact: %v", loop.Trips.Evidence)
			}
			// The count is the one fact the loop may carry beside its bound, so it is
			// set aside before the rest of the record is asked about.
			counted := loop
			counted.Trips = nil
			if carriesAForeignFact(declared) || carriesAForeignFact(counted) {
				t.Error("the declaration or the loop carries a storage measure, a cumulative or an advice record")
			}
			spelled := append([]string{declared.Reason, loop.Reason}, loop.Time.Evidence...)
			spelled = append(spelled, loop.Trips.Evidence...)
			for _, clause := range spelled {
				if strings.Contains(clause, "items") {
					t.Errorf("the helper's own spelling appears in the caller's record: %q", clause)
				}
			}
		})
	}
}

// TestScanLoopReversed keeps each role with the syntax that uses it: the range operand
// fixes the outer size and the direct argument the inner one. A declaration that spells
// the scanned parameter first, or that ranges over the second parameter of a grouped
// pair, earns the same proof. TestScanLoop and TestScanLoopSymbolCollisions carry the
// bounds, reasons and evidence of the composition, so these cases check only which
// parameter each record states.
func TestScanLoopReversed(t *testing.T) {
	for _, tc := range []struct {
		name, caller, helper, callee, ranged, scanned, expression string
		outer, inner                                              analysis.Dimension
	}{
		{
			name: "the grouped pair takes the roles in the other order",
			caller: "func Work(rounds, values []int) int { count := 0; for range values { " +
				"count += total(rounds) }; return count }",
			helper: scanSum, callee: "total", ranged: "values", scanned: "rounds",
			expression: "1 + n·(m + 1)",
			outer:      analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
			inner:      analysis.Dimension{Name: "rounds", Symbol: "m", Definition: "m = len(rounds)"},
		},
		{
			name: "the scanned parameter is declared first",
			caller: "func Work(values []int, rounds []bool) int { count := 0; for range rounds { " +
				"count += total(values) }; return count }",
			helper: scanSum, callee: "total", ranged: "rounds", scanned: "values",
			expression: "1 + n·(m + 1)",
			outer:      analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			inner:      analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name: "a named outer slice and a two-pass helper",
			caller: "func Work(values []int, rounds Rounds) int { count := 0; for range rounds { " +
				"count += twice(values) }; return count }",
			helper: scanSum + "\n" + scanTwice + "\ntype Rounds []byte",
			callee: "twice", ranged: "rounds", scanned: "values",
			expression: "1 + n·(m + 1)",
			outer:      analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			inner:      analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name: "the parameters are named n and m in the other order",
			caller: "func Work(n []int, m []bool) int { count := 0; for range m { " +
				"count += total(n) }; return count }",
			helper: scanSum, callee: "total", ranged: "m", scanned: "n",
			expression: "1 + p·(q + 1)",
			outer:      analysis.Dimension{Name: "m", Symbol: "p", Definition: "p = len(m)"},
			inner:      analysis.Dimension{Name: "n", Symbol: "q", Definition: "q = len(n)"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package demo\n\n" + tc.helper + "\n\n" + tc.caller + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declared := declarationOf(t, report, "Work")
			if got := describeBound(declared); got != "Θ("+tc.expression+")/established" {
				t.Errorf("Work is %s, want Θ(%s)/established\n  reason: %s", got, tc.expression, declared.Reason)
			}
			if declared.Time.Growth != analysis.GrowthNestedRanges {
				t.Errorf("Work growth = %v, want GrowthNestedRanges", declared.Time.Growth)
			}
			if declared.Time.Dimension != tc.outer || declared.Time.InnerDimension != tc.inner {
				t.Errorf("Work dimensions = %+v and %+v, want %+v and %+v",
					declared.Time.Dimension, declared.Time.InnerDimension, tc.outer, tc.inner)
			}
			if !strings.Contains(declared.Reason, tc.outer.Definition) ||
				!strings.Contains(declared.Reason, tc.inner.Definition) {
				t.Errorf("Work does not state both sizes with their roles: %s", declared.Reason)
			}
			loop := onlyResultAt(t, report, src, "for range "+tc.ranged, analysis.TargetStatement, "")
			if loop.Time.Dimension != tc.outer {
				t.Errorf("the loop is stated in %+v, want the ranged size %+v", loop.Time.Dimension, tc.outer)
			}
			// The count is the ranged size the syntax assigned it, in either spelling.
			if loop.Trips == nil || loop.Trips.Dimension != tc.outer {
				t.Errorf("the loop's count %+v is not the ranged size %+v", loop.Trips, tc.outer)
			}
			call := onlyResultAt(t, report, src, tc.callee+"("+tc.scanned+")", analysis.TargetExpression, "")
			if call.Time.Dimension != tc.inner {
				t.Errorf("the call is stated in %+v, want the scanned size %+v", call.Time.Dimension, tc.inner)
			}
		})
	}
}

// TestScanLoopExplicitSum covers the accumulation written out in either operand order,
// over a reversed declaration whose parameters are themselves named n and m. Every
// scope keeps the cost the bare `+=` earns, the written-out sum carries its own
// statement's per-iteration bound, and the body count stays the range's alone.
func TestScanLoopExplicitSum(t *testing.T) {
	rounds := analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"}
	values := analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"}
	for _, tc := range []struct {
		name, params, ranged, accumulation, scanned string
		outer, inner                                analysis.Dimension
	}{
		{"the accumulator first", "rounds, values []int", "rounds", "count = count + total(values)",
			"values", rounds, values},
		{"the sum first", "rounds, values []int", "rounds", "count = total(values) + count",
			"values", rounds, values},
		{"a reversed pair named n and m", "n []int, m []bool", "m", "count = total(n) + count",
			"n", analysis.Dimension{Name: "m", Symbol: "p", Definition: "p = len(m)"},
			analysis.Dimension{Name: "n", Symbol: "q", Definition: "q = len(n)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caller := "func Work(" + tc.params + ") int { count := 0; for range " + tc.ranged +
				" { " + tc.accumulation + " }; return count }"
			src := "package demo\n\n" + scanSum + "\n\n" + caller + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			product := "Θ(1 + " + tc.outer.Symbol + "·(" + tc.inner.Symbol + " + 1))/established"
			perIteration := "Θ(1 + " + tc.inner.Symbol + ")/established"
			if got := describeBound(declarationOf(t, report, "Work")); got != product {
				t.Errorf("Work is %s, want %s", got, product)
			}
			loop := onlyResultAt(t, report, src, "for range "+tc.ranged, analysis.TargetStatement, "")
			if got := describeBound(loop); got != product || loop.Time.Dimension != tc.outer {
				t.Errorf("the loop is %s in %+v, want %s in %+v", got, loop.Time.Dimension, product, tc.outer)
			}
			if loop.Trips == nil || loop.Trips.Dimension != tc.outer ||
				loop.Trips.Certainty != analysis.CertaintyEstablished {
				t.Errorf("the loop's count %+v is not the established ranged size %+v", loop.Trips, tc.outer)
			}
			// The written-out sum is the accumulation less the store it makes, and it
			// starts after that store's target, so it shares its start column with the
			// call alone where the call comes first, and the reason tells those apart.
			sum := onlyResultAt(t, report, src, strings.TrimPrefix(tc.accumulation, "count = "),
				analysis.TargetExpression, "one execution includes")
			call := onlyResultAt(t, report, src, "total("+tc.scanned+")", analysis.TargetExpression,
				"the invocation forwards")
			for label, result := range map[string]analysis.Result{
				"the statement": onlyResultAt(t, report, src, tc.accumulation, analysis.TargetStatement, ""),
				"the sum":       sum,
				"the call":      call,
			} {
				if got := describeBound(result); got != perIteration || result.Time.Dimension != tc.inner {
					t.Errorf("%s is %s in %+v, want %s in %+v", label, got, result.Time.Dimension,
						perIteration, tc.inner)
				}
				// The body count belongs to the range alone.
				if carriesAForeignFact(result) {
					t.Errorf("%s carries a fact the range does not: %+v", label, result)
				}
			}
		})
	}
}

// TestScanLoopSymbolCollisions keeps the symbols consistent when the parameters
// themselves are named n or m: the pair takes the collision-safe symbols, and the
// per-execution records state the scanned size with the very symbol the pair
// assigned it, never the letter the pair gave the ranged size.
func TestScanLoopSymbolCollisions(t *testing.T) {
	for _, tc := range []struct {
		name, rounds, values string
		expression           string
		outer, inner         analysis.Dimension
	}{
		{
			name: "the ranged parameter is named n", rounds: "n", values: "values",
			expression: "1 + m·(p + 1)",
			outer:      analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
			inner:      analysis.Dimension{Name: "values", Symbol: "p", Definition: "p = len(values)"},
		},
		{
			name: "the scanned parameter is named m", rounds: "rounds", values: "m",
			expression: "1 + n·(p + 1)",
			outer:      analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			inner:      analysis.Dimension{Name: "m", Symbol: "p", Definition: "p = len(m)"},
		},
		{
			name: "both parameters are named", rounds: "n", values: "m",
			expression: "1 + p·(q + 1)",
			outer:      analysis.Dimension{Name: "n", Symbol: "p", Definition: "p = len(n)"},
			inner:      analysis.Dimension{Name: "m", Symbol: "q", Definition: "q = len(m)"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package demo\n\n" + scanSum + "\n\n" +
				scanLoopSource(tc.rounds, tc.values, "total", "count := 0") + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declared := declarationOf(t, report, "Work")
			if got := describeBound(declared); got != "Θ("+tc.expression+")/established" {
				t.Errorf("Work is %s, want Θ(%s)/established\n  reason: %s",
					got, tc.expression, declared.Reason)
			}
			if declared.Time.Dimension != tc.outer || declared.Time.InnerDimension != tc.inner {
				t.Errorf("Work dimensions = %+v and %+v, want %+v and %+v",
					declared.Time.Dimension, declared.Time.InnerDimension, tc.outer, tc.inner)
			}
			called := onlyResultAt(t, report, src, "total("+tc.values+")", analysis.TargetExpression, "")
			if called.Time.Dimension != tc.inner {
				t.Errorf("the call is stated in %+v, want the pair's inner size %+v",
					called.Time.Dimension, tc.inner)
			}
			// The count states the ranged size under the symbol the pair assigned it,
			// never the letter a parameter of the source may already own.
			loop := onlyResultAt(t, report, src, "for range "+tc.rounds, analysis.TargetStatement, "")
			if loop.Trips == nil || loop.Trips.Dimension != tc.outer {
				t.Errorf("the loop's count %+v is not the pair's outer size %+v", loop.Trips, tc.outer)
			}
		})
	}
}

// TestScanLoopSeparateLocals checks the accumulator is this declaration's own: two
// declarations each zero their own local of the same name, and both take the proof
// without sharing anything with the other.
func TestScanLoopSeparateLocals(t *testing.T) {
	caller := scanLoopSource("rounds", "values", "total", "count := 0")
	src := "package demo\n\n" + scanSum + "\n\n" + caller + "\n\n" +
		strings.Replace(caller, "Work", "Again", 1) + "\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	for _, name := range []string{"Work", "Again"} {
		declared := declarationOf(t, report, name)
		if got := describeBound(declared); got != scanLoopProduct {
			t.Errorf("%s is %s, want %s\n  reason: %s", name, got, scanLoopProduct, declared.Reason)
		}
	}
}

// TestScanLoopAcrossFiles resolves the helper from a sibling file of the same
// selection, in either input order, and keeps the default single-file mode honest:
// without the helper in the file, the composition stays unknown.
func TestScanLoopAcrossFiles(t *testing.T) {
	caller := scanLoopSource("rounds", "values", "total", "count := 0")
	for _, layout := range [][]source.Snapshot{
		{packageInput("a.go", scanSum), packageInput("b.go", caller)},
		{packageInput("a.go", caller), packageInput("b.go", scanSum)},
	} {
		files, set := syntax.DiscoverTogether(layout)
		reports := packageReports(t, files, set)
		var found bool
		for _, report := range reports {
			for _, result := range report.Results {
				if result.Kind == analysis.TargetFunction && result.Name == "Work" {
					found = true
					if got := describeBound(result); got != scanLoopProduct {
						t.Errorf("Work is %s, want %s\n  reason: %s", got, scanLoopProduct, result.Reason)
					}
				}
			}
		}
		if !found {
			t.Error("the caller was not classified")
		}
	}
	isolated, err := analysis.Analyze(syntax.Discover([]source.Snapshot{packageInput("caller.go", caller)})[0])
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if got := describeBound(declarationOf(t, isolated, "Work")); got != boundUnknown {
		t.Errorf("the isolated caller is %s, want unknown", got)
	}
}

// TestScanLoopSiblingOuterType reaches the sibling dependency TestScanLoopAcrossFiles
// does not: the outer parameter's named type is declared in another file while the
// caller and the helper stay together. A boolean sibling earns the product and a string
// sibling does not, so the proof follows that declaration rather than the file holding
// it, and the caller alone has no such type at all.
func TestScanLoopSiblingOuterType(t *testing.T) {
	base := scanLoopSource("rounds", "values", "total", "count := 0")
	widened := strings.Replace(base, scanLoopSignature, "func Work(rounds Rounds, values []int) int", 1)
	if widened == base {
		t.Fatalf("scanLoopSignature does not match the fixture: %q", scanLoopSignature)
	}
	caller := scanSum + "\n\n" + widened
	for _, tc := range []struct{ name, element, want string }{
		{"a boolean sibling", "bool", scanLoopProduct},
		{"a string sibling", "string", boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether([]source.Snapshot{
				packageInput("rounds.go", "type Rounds []"+tc.element),
				packageInput("caller.go", caller),
			})
			reports := packageReports(t, files, set)
			for _, report := range reports {
				if report.IllTyped {
					t.Fatalf("invalid fixture: %v", report.TypeErrors)
				}
			}
			declared := declarationOf(t, reports[1], "Work")
			if got := describeBound(declared); got != tc.want {
				t.Errorf("Work over a sibling type of []%s is %s, want %s\n  reason: %s",
					tc.element, got, tc.want, declared.Reason)
			}
		})
	}
	isolated, err := analysis.Analyze(syntax.Discover([]source.Snapshot{packageInput("caller.go", caller)})[0])
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if got := describeBound(declarationOf(t, isolated, "Work")); got != boundUnknown {
		t.Errorf("the caller without its sibling type is %s, want unknown", got)
	}
}

// TestScanLoopThroughVariable refuses a call the checker resolves to a package
// variable rather than to a proved function. The variable holds the proved helper,
// but the composition reads the variable's own object, so neither the declaration nor
// the call nor the addition gains any bound from the function it holds.
func TestScanLoopThroughVariable(t *testing.T) {
	src := "package p\n\n" + scanSum + "\n\nvar run = total\n\n" +
		scanLoopSource("rounds", "values", "run", "count := 0") + "\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	declared := declarationOf(t, report, "Work")
	if got := describeBound(declared); got != boundUnknown {
		t.Errorf("Work is %s, want unknown\n  reason: %s", got, declared.Reason)
	}
	call := onlyResultAt(t, report, src, "run(values)", analysis.TargetExpression, "")
	addition := onlyResultAt(t, report, src, "count += run(values)", analysis.TargetStatement, "")
	if call.Time.Supported() || addition.Time.Supported() {
		t.Errorf("the refused call is %s and its addition is %s, want both unknown",
			describeBound(call), describeBound(addition))
	}
}

// TestScanLoopRefusals keeps the admission narrow: only the one shape earns the
// product bound, and every near miss leaves the declaration at the ordinary unknown.
func TestScanLoopRefusals(t *testing.T) {
	for _, tc := range []struct{ name, helper, caller string }{
		{
			name: "the scanned argument is the range's own slice",
			caller: "func Work(rounds, values []int) int { count := 0; for range rounds { " +
				"count += total(rounds) }; return count }",
		},
		{
			name: "the range keeps a key",
			caller: "func Work(rounds, values []int) int { count := 0; for _ = range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			name: "the loop body does more than the one addition",
			caller: "func Work(rounds, values []int) int { count := 0; for range rounds { " +
				"count += total(values); count++ }; return count }",
		},
		{
			name: "the addend is more than the bare call",
			caller: "func Work(rounds, values []int) int { count := 0; for range rounds { " +
				"count += total(values) + 1 }; return count }",
		},
		{
			// The written-out sum keeps both gates: it has to add the call to the
			// accumulator, and that call still has to take the scanned parameter.
			name: "the written-out sum adds nothing",
			caller: "func Work(rounds, values []int) int { count := 0; for range rounds { " +
				"count = total(values) }; return count }",
		},
		{
			name: "the written-out sum scans the ranged slice",
			caller: "func Work(rounds, values []int) int { count := 0; for range rounds { " +
				"count = count + total(rounds) }; return count }",
		},
		{
			name: "the descriptor is rewritten before the loop",
			caller: "func Work(rounds, values []int) int { count := 0; values = values[1:]; " +
				"for range rounds { count += total(values) }; return count }",
		},
		{
			name: "the helper's cost is only conditional",
			helper: "func total(items []int) int { s := 0; for i := 0; i < len(items); i++ { " +
				"s += items[i] }; return s }",
			caller: "func Work(rounds, values []int) int { count := 0; for range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			name:   "the helper only forwards",
			helper: scanSum + "\nfunc wrap(items []int) int { return total(items) }",
			caller: "func Work(rounds, values []int) int { count := 0; for range rounds { " +
				"count += wrap(values) }; return count }",
		},
		{
			name: "the caller is a method",
			caller: "type box struct{ xs []int }\nfunc (b box) Work(rounds, values []int) int { " +
				"count := 0; for range rounds { count += total(values) }; return count }",
		},
		{
			name: "the result is named",
			caller: "func Work(rounds, values []int) (count int) { count = 0; for range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			name: "one slice serves both roles",
			caller: "func Work(xs []int) int { count := 0; for range xs { " +
				"count += total(xs) }; return count }",
		},
		{
			name: "the outer slice holds strings",
			caller: "func Work(rounds []string, values []int) int { count := 0; for range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			name: "the outer slice holds strings, declared second",
			caller: "func Work(values []int, rounds []string) int { count := 0; for range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			name:   "a named outer slice holds strings",
			helper: scanSum + "\ntype Words []string",
			caller: "func Work(rounds Words, values []int) int { count := 0; for range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			name: "the outer parameter is not a slice",
			caller: "func Work(rounds string, values []int) int { count := 0; for range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			// Well typed: the checker resolves rounds to []bool, but the signature
			// spells it `...bool` and not as a slice type, so the outer role
			// refuses it by spelling.
			name: "the outer parameter is variadic",
			caller: "func Work(values []int, rounds ...bool) int { count := 0; for range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			// Well typed: IDs has underlying []int, so Go permits passing a value of
			// it to total, but this rule requires the literal []int spelling.
			name:   "the scanned parameter is a named slice",
			helper: scanSum + "\ntype IDs []int",
			caller: "func Work(rounds []byte, values IDs) int { count := 0; for range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			// The same near miss with the scanned parameter declared first, so the
			// spelling rule follows the role and not the position.
			name:   "the scanned parameter is a named slice, declared first",
			helper: scanSum + "\ntype IDs []int",
			caller: "func Work(values IDs, rounds []byte) int { count := 0; for range rounds { " +
				"count += total(values) }; return count }",
		},
		{
			name: "a third parameter",
			caller: "func Work(rounds []byte, values []int, extra int) int { count := 0; " +
				"for range rounds { count += total(values) }; return count }",
		},
		{
			name: "the range names the other parameter",
			caller: "func Work(rounds []byte, values []int) int { count := 0; for range values { " +
				"count += total(values) }; return count }",
		},
		{
			name: "the range counts a reslice",
			caller: "func Work(rounds []byte, values []int) int { count := 0; for range rounds[1:] { " +
				"count += total(values) }; return count }",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			helper := tc.helper
			if helper == "" {
				helper = scanSum
			}
			src := "package p\n" + helper + "\n" + tc.caller + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declared := declarationOf(t, report, "Work")
			if got := describeBound(declared); got != boundUnknown {
				t.Errorf("Work is %s, want unknown\n  reason: %s", got, declared.Reason)
			}
			// A refused shape leaks no count either: the range states nothing about how
			// often it is entered. Only Work's own range is checked, because the helper
			// holds a traversal of its own that the ordinary range rule does prove. The
			// anchor starts at the loop's keyword, however its header is spelled.
			header := tc.caller[strings.Index(tc.caller, "for "):]
			if loop := onlyResultAt(t, report, src, header, analysis.TargetStatement, ""); loop.Trips != nil {
				t.Errorf("the refused shape leaks a body count: %+v", *loop.Trips)
			}
		})
	}
}
