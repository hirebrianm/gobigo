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
