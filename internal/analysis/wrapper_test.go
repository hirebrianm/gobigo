package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// wrapperHelpers are the three callees the wrapper rule reads: a fixed scalar leaf,
// a plain scan the ordinary rules prove over one traversal, and a wrapper that is
// itself composed from the leaf. A wrapper is a declaration the ordinary rules
// already bound whose body is straight-line work over callables the rule admits, so
// one call of it composes the callee's proved work with the evaluation of its
// arguments, the invocation and the result the call reads back.
const wrapperHelpers = `func Twice(x int) int { return x + x }

func Sum(items []int) int {
	s := 0
	for _, v := range items {
		s += v
	}
	return s
}

func Wrap(x int) int { return Twice(x) }

func Count(items []int) int { return Sum(items) }
`

// wrapperSize is the caller's own size, which is the only size a composed call states.
var wrapperSize = analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}

// wrapperClause is the one clause the chain's verdict rests on: that the callee's own
// declaration is a free-function wrapper the ordinary rules bounded.
const wrapperClause = "that declaration is a free-function wrapper"

// wrapperScanRefusal is what a call of a growing wrapper states when the argument does
// not denote the unchanged plain []int parameter the wrapper's size is stated over.
const wrapperScanRefusal = "does not denote an unchanged plain []int parameter"

func TestWrapperCallComposesTheCalleeBound(t *testing.T) {
	for _, tc := range []struct {
		name, caller, anchor string
		bound                string
		dimension            analysis.Dimension
		clause               string
	}{
		{
			name:   "a leaf underneath a wrapper",
			caller: "func Use(x int) int { return Wrap(x) }",
			anchor: "Wrap(x)",
			bound:  establishedBound,
			clause: wrapperClause,
		},
		{
			name:   "a local value between the two",
			caller: "func Use(x int) int { doubled := Wrap(x)\nreturn doubled + doubled }",
			anchor: "Wrap(x)",
			bound:  establishedBound,
			clause: wrapperClause,
		},
		{
			name:      "a scan wrapper in the caller's own size",
			caller:    "func Use(xs []int) int { return Count(xs) }",
			anchor:    "Count(xs)",
			bound:     linearBound,
			dimension: wrapperSize,
			clause:    wrapperClause,
		},
		{
			name:      "a growing scalar argument carries the growth",
			caller:    "func Use(xs []int) int { return Wrap(Sum(xs)) }",
			anchor:    "Wrap(Sum(xs))",
			bound:     linearBound,
			dimension: wrapperSize,
			clause:    "the call evaluates every argument exactly once",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperHelpers, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, "")
			if got := describeBound(call); got != tc.bound {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, tc.bound, call.Reason)
			}
			if got := describeBound(declarationOf(t, report, "Use")); got != tc.bound {
				t.Errorf("Use is %s, want %s\n  reason: %s", got, tc.bound, declarationOf(t, report, "Use").Reason)
			}
			if tc.dimension.Name != "" && call.Time.Dimension != tc.dimension {
				t.Errorf("the call states %+v, want %+v", call.Time.Dimension, tc.dimension)
			}
			if !containsEvidence(call.Time.Evidence, tc.clause) {
				t.Errorf("the call evidence lacks %q: %v", tc.clause, call.Time.Evidence)
			}
			if carriesAForeignFact(call) {
				t.Error("the composed call carries a storage measure, a count or an advice record")
			}
		})
	}
}

// TestWrapperBodyComposesEveryCallItMakes covers a body that holds more than the one
// call beside it.
//
// Reasoning: the rule reads the bound the ordinary rules proved for the whole
// declaration, so a body that calls one admitted leaf and adds to it is bounded like
// any other straight-line declaration, and the call of it composes that bound. The
// leaf underneath stays a leaf of its own and keeps the record it already had.
func TestWrapperBodyComposesEveryCallItMakes(t *testing.T) {
	src := decl("func Half(x int) int { return x }",
		"func Twice(x int) int { return Half(x) + x }",
		"func Use(x int) int { return Twice(x) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	for _, name := range []string{"Half", "Twice", "Use"} {
		if got := describeBound(declarationOf(t, report, name)); got != establishedBound {
			t.Errorf("%s is %s, want %s\n  reason: %s", name, got, establishedBound,
				declarationOf(t, report, name).Reason)
		}
	}
	call := onlyResultAt(t, report, src, "Twice(x)", analysis.TargetExpression, "")
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence, wrapperClause) {
		t.Errorf("the call evidence lacks the wrapper clause: %v", call.Time.Evidence)
	}
	// The leaf underneath keeps the record it earned on its own: the call of it inside
	// the wrapper still reads as a scalar-leaf call, and nothing here re-words it.
	underneath := onlyResultAt(t, report, src, "Half(x)", analysis.TargetExpression, "call of the scalar leaf")
	if got := describeBound(underneath); got != establishedBound {
		t.Errorf("the call of the leaf is %s, want %s\n  reason: %s", got, establishedBound, underneath.Reason)
	}
	if !containsEvidence(underneath.Time.Evidence, "that declaration is a scalar leaf") {
		t.Errorf("the call of the leaf lacks the scalar-leaf clause: %v", underneath.Time.Evidence)
	}
}

// TestWrapperCallAccountsForOneEvaluation keeps the accounting the composed call states.
//
// Reasoning: a growing wrapper is handed the one slice its size is stated over, and the
// call charges the bound the wrapper's own declaration states once beside a constant for
// paying the invocation and reading the fixed-width result back, with every argument
// charged exactly once in the same sum. The claim is the declaration's bound and not a
// count of the work inside it, because a body may hold more than one admitted call. The
// size is the caller's own parameter and never the callee's spelling, which is what a
// renamed caller parameter checks.
func TestWrapperCallAccountsForOneEvaluation(t *testing.T) {
	const src = `package demo

` + wrapperHelpers + `

func Use(xs []int) int { return Count(xs) }
`
	report, _ := analyzeSource(t, src)
	call := onlyResultAt(t, report, src, "Count(xs)", analysis.TargetExpression, "")
	if describeBound(call) != linearBound {
		t.Fatalf("the call is %s, want %s\n  reason: %s", describeBound(call), linearBound, call.Reason)
	}
	text := strings.Join(call.Time.Evidence, " ")
	for _, clause := range []string{
		"the argument xs denotes xs, a plain []int parameter of the declaration that holds this call",
		"copies one slice descriptor and preserves the length the wrapper counts",
		"the wrapper's own work is the bound its declaration states and the call charges it once",
		"paying the invocation and reading back the fixed-width result each add a constant",
		"charges nothing twice",
		"every part is constant-time work with real evidence or linear in the one size n, so the parts add to one " +
			"Θ(1 + n) and not to a sum of two sizes",
		"so an empty xs still pays that setup and the whole body walks nothing, and the bound holds there",
	} {
		if !strings.Contains(text, clause) {
			t.Errorf("the evidence lacks %q:\n  %s", clause, text)
		}
	}
	if call.Time.Dimension != wrapperSize {
		t.Errorf("the call states %+v, want %+v", call.Time.Dimension, wrapperSize)
	}
	for _, clause := range append([]string{call.Reason}, call.Time.Evidence...) {
		if strings.Contains(clause, "items") {
			t.Errorf("the callee's own spelling appears in the caller's record: %q", clause)
		}
	}
}

// TestWrapperBodyMayWalkTheSliceTwice keeps the composed claim honest for a wrapper
// whose own body holds more than one scan.
//
// Reasoning: the rule admits a body that makes any number of admitted calls, so a
// wrapper may walk the slice twice. The call still charges the bound the wrapper's
// declaration states and adds a constant for the argument, the invocation and the
// result, which keeps Θ(1 + n) in the caller's own size. The evidence therefore names
// the declaration's bound and not a count of the traversals inside the body, and a
// clause that claimed one traversal would be false here.
func TestWrapperBodyMayWalkTheSliceTwice(t *testing.T) {
	const src = `package demo

` + wrapperHelpers + `

func Again(xs []int) int { return Count(xs) + Count(xs) }

func Use(xs []int) int { return Again(xs) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	for _, name := range []string{"Again", "Use"} {
		if got := describeBound(declarationOf(t, report, name)); got != linearBound {
			t.Errorf("%s is %s, want %s\n  reason: %s", name, got, linearBound,
				declarationOf(t, report, name).Reason)
		}
	}
	call := onlyResultAt(t, report, src, "Again(xs)", analysis.TargetExpression, "")
	if got := describeBound(call); got != linearBound {
		t.Fatalf("the call is %s, want %s\n  reason: %s", got, linearBound, call.Reason)
	}
	if call.Time.Dimension != wrapperSize {
		t.Errorf("the call states %+v, want %+v", call.Time.Dimension, wrapperSize)
	}
	text := strings.Join(call.Time.Evidence, " ")
	if !strings.Contains(text, "the wrapper's own work is the bound its declaration states") {
		t.Errorf("the evidence does not name the declaration's bound: %v", call.Time.Evidence)
	}
	for _, clause := range append([]string{call.Reason}, call.Time.Evidence...) {
		if strings.Contains(clause, "one traversal") || strings.Contains(clause, "traversal of nothing") {
			t.Errorf("the evidence claims one traversal of a body that holds two: %q", clause)
		}
	}
}

// TestWrapperOfLenIsEstablishedInACleanActivePackage covers the control the rule is
// about: a wrapper of the predeclared length of a slice.
//
// Reasoning: the wrapper's own bound is the conditional Θ(1) the ordinary rules prove
// for len of a slice, so the call composes that bound and carries the same assumption
// wherever the analysis cannot show that no other file shadows len. A clean active
// directory can show it, and there the call is established. The spelling of the
// declaration proves nothing on its own: what settles the certainty is the checked set.
func TestWrapperOfLenIsEstablishedInACleanActivePackage(t *testing.T) {
	const body = `
func Size(items []int) int { return len(items) }

func Use(xs []int) int { return Size(xs) }
`
	isolated, _ := analyzeSource(t, "package demo\n"+body)
	for _, name := range []string{"Size", "Use"} {
		result := declarationOf(t, isolated, name)
		if describeBound(result) != conditionalBound ||
			!slices.Equal(result.Time.Assumptions, []string{lenAssumption}) {
			t.Errorf("isolated %s: %s, assumptions %q", name, describeBound(result), result.Time.Assumptions)
		}
	}

	files, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("size.go", body)})
	for _, report := range packageReports(t, files, set) {
		for _, name := range []string{"Size", "Use"} {
			result := declarationOf(t, report, name)
			if describeBound(result) != conditionalBound ||
				!slices.Equal(result.Time.Assumptions, []string{packageLenShadow}) {
				t.Errorf("partial package %s: %s, assumptions %q", name, describeBound(result),
					result.Time.Assumptions)
			}
		}
	}

	loaded := directoryLoad(t, packageInput("size.go", body))
	report := directoryReport(t, loaded, "size.go")
	for _, name := range []string{"Size", "Use"} {
		result := declarationOf(t, report, name)
		if describeBound(result) != establishedBound || len(result.Time.Assumptions) != 0 {
			t.Errorf("directory %s: %s, assumptions %q", name, describeBound(result), result.Time.Assumptions)
		}
		if !strings.Contains(strings.Join(result.Time.Evidence, " "), directorySettledLen) {
			t.Errorf("directory %s evidence lacks the settled clause: %v", name, result.Time.Evidence)
		}
	}
}

// TestWrapperChainAcrossFiles covers a chain that crosses two files, in both physical
// orders, beside every kind of callee the rule refuses.
//
// Reasoning: the chain is keyed by the checker's own object and each candidate keeps
// the analyzer of the file that declares it, so a proof reads the syntax and the
// discovery records of its own declaration whichever file asks for it. Exchanging the
// two bodies between the two file names is what states the other order — the checker
// reads the trees in path order — and no declaration may earn or lose a bound by which
// file it sits in. Each refusal is a fact about one declaration's own body, so it holds
// in both orders beside the healthy chain and a peer that holds no wrapper.
func TestWrapperChainAcrossFiles(t *testing.T) {
	const leaf = "func Twice(x int) int { return x + x }"
	const chain = leaf + "\n\nfunc Wrap(x int) int { return Twice(x) }\n\nfunc Top(x int) int { return Wrap(x) }"
	const peer = "func Healthy(x int) int { return x + 1 }"

	t.Run("the chain composes beside a healthy peer", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Twice", establishedBound, ""}, {"Wrap", establishedBound, ""}, {"Top", establishedBound, ""},
			{"Use", establishedBound, ""}, {"Healthy", establishedBound, ""},
		}, chain, peer+"\n\nfunc Use(x int) int { return Top(x) }")
	})

	t.Run("a cycle states no first wrapper", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Even", boundUnknown, ""}, {"Odd", boundUnknown, ""},
			{"Use", boundUnknown, "not a scalar leaf"},
		}, "func Even(x int) int { return Odd(x) }",
			"func Odd(x int) int { return Even(x) }\n\nfunc Use(x int) int { return Even(x) }")
	})

	t.Run("a callee reached through a variable", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Twice", establishedBound, ""}, {"Use", boundUnknown, "call to run is not a supported operation"},
		}, leaf+"\n\nvar run = Twice", "func Use(x int) int { return run(x) }")
	})

	// A declaration keeps the bound its own body earns, so the division below leaves
	// Hazard's own record alone and refuses the call of it. The caller reads a bound as
	// work every invocation pays for, and a call that may not reach its own end states
	// none, however constant the callee's declaration looks.
	t.Run("a body that may not complete", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Hazard", establishedBound, ""}, {"Use", boundUnknown, "not a scalar leaf"},
		}, leaf+"\n\nfunc Hazard(i int) int { return Twice(10 / i) }",
			"func Use(i int) int { return Hazard(i) }")
	})

	t.Run("a body that writes shared storage", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Use", boundUnknown, "not a scalar leaf"},
		}, leaf+"\n\nvar store int",
			"func Write(i int) int { store = i; return Twice(i) }\n\nfunc Use(i int) int { return Write(i) }")
	})

	t.Run("a body that reads shared storage", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Use", boundUnknown, "not a scalar leaf"},
		}, leaf+"\n\nvar base = 1",
			"func Read(x int) int { return base + Twice(x) }\n\nfunc Use(x int) int { return Read(x) }")
	})

	// The rival spelling of one name is what makes the dependency rejected, and it may
	// sit in either file: the premise is one statement about the selection, so the
	// wrapper candidate that spells the name states no summary and the caller above it
	// keeps the refusal, while the healthy peer beside them keeps its bound.
	t.Run("a rejected dependency", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Twice", establishedBound, ""}, {"Wrap", boundUnknown, rejectedDependency},
			{"Use", boundUnknown, "not a scalar leaf"}, {"Healthy", establishedBound, ""},
		}, leaf+"\n\ntype alias = int\n\nfunc Wrap(x alias) int { return Twice(x) }",
			"type alias = int\n\nfunc Use(x alias) int { return Wrap(x) }\n\n"+peer)
	})

	// A name the source declares twice leaves the checker a usable object for each
	// copy, so the chain keys them apart and the premise refuses both. One copy in each
	// file is what states the cross-file shape of that, and checkSelection reads it in
	// both orders: whichever copy the chain settles first, the caller above them
	// answers to no proved wrapper.
	t.Run("a name the source declares twice", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Twice", establishedBound, ""}, {"Healthy", establishedBound, ""},
			{"Use", boundUnknown, "not a scalar leaf"},
		}, leaf+"\n\nfunc Wrap(x int) int { return Twice(x) }",
			peer+"\n\nfunc Wrap(x int) int { return Twice(x) }\n\nfunc Use(x int) int { return Wrap(x) }")
	})

	// A call through an interface names no declaration for the chain to settle, so a
	// body that dispatches that way is not a wrapper and the caller above it keeps the
	// refusal. Which implementation runs is not a fact this package states.
	t.Run("a callee that dispatches through an interface", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Twice", establishedBound, ""},
			{"Via", boundUnknown, "call through Next is not resolved to a supported operation"},
			{"Use", boundUnknown, "not a scalar leaf"},
		}, leaf+"\n\ntype counter interface{ Next() int }",
			"func Via(c counter) int { return c.Next() }\n\nfunc Use(c counter) int { return Via(c) }")
	})
}

// TestWrapperCallRefusesWhatItCannotMap keeps the refusals beside the admitted calls.
//
// Reasoning: a growing wrapper's bound is stated over the length of one of its own
// parameters, and a call may carry that size over only when its argument denotes, by
// the checker's own object, an unchanged plain []int parameter of the declaration that
// holds the call. A mutated actual, a derived slice, a literal, a package variable, a
// field and a field behind a pointer each state a different length, so the call keeps
// the refusal and no proof leaks into the caller.
func TestWrapperCallRefusesWhatItCannotMap(t *testing.T) {
	for _, tc := range []struct{ name, caller, reason string }{
		{"the slice is changed before the call",
			"func Use(xs []int) int { xs = append(xs, 1); return Count(xs) }", wrapperScanRefusal},
		{"the argument is a derived slice",
			"func Use(xs []int) int { return Count(xs[1:]) }", wrapperScanRefusal},
		{"the argument is a literal",
			"func Use() int { return Count(nil) }", wrapperScanRefusal},
		{"the argument is a package variable",
			"var shared []int\nfunc Use() int { return Count(shared) }", wrapperScanRefusal},
		{"the argument is a field",
			"type pair struct{ items []int }\nfunc Use(p pair) int { return Count(p.items) }",
			wrapperScanRefusal},
		{"the argument is a field behind a pointer",
			"type pair struct{ items []int }\n" +
				"func Use(p *pair) int { return Count(p.items) }", wrapperScanRefusal},
		{"the caller is a method",
			"type box struct{}\nfunc (b box) Use(xs []int) int { return Count(xs) }",
			"not a supported operation"},
		// The near miss keeps the call: a generic caller that hands its own slice to the
		// same wrapper is refused by the caller's own shape, and not by the argument.
		{"the caller is generic",
			"func Use[T any](xs []int) int { return Count(xs) }", "Use is generic"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperHelpers, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, "Use"), tc.reason)
		})
	}
}

// wrapperMulti are the helpers the multi-argument route composes: a plain scan, a
// wrapper over one scan beside a scalar, and a wrapper over two scans whose own size is
// its second parameter's.
const wrapperMulti = `func Sum(items []int) int {
	total := 0
	for _, v := range items {
		total += v
	}
	return total
}

func Multi(k int, xs []int) int { return k + Sum(xs) }

func Both(xs, ys []int) int { return Sum(ys) + Sum(ys) }
`

// wrapperPartsClause is the fact one composed call rests on beside its mapped size: the
// call's parts add up to one bound rather than to a sum of two sizes.
const wrapperPartsClause = "every part is constant-time work with real evidence or linear in the one size"

// TestWrapperCallCarriesItsSizeOverSeveralArguments covers a call that hands a growing
// wrapper more than one argument.
//
// Reasoning: the wrapper's size belongs to one of its own parameters, so the call reads
// the actual that stands in that parameter's position and composes it with the cost of
// every other argument, each charged once where the call evaluates it. A scalar beside
// the sized slice adds a constant, an argument that grows in the caller's own size adds
// to the same bound, and a hop further out reads the bound the middle declaration
// already states. The size stays the caller's own parameter, so a caller whose parameter
// the source names n states its size in the symbol that name leaves free.
func TestWrapperCallCarriesItsSizeOverSeveralArguments(t *testing.T) {
	for _, tc := range []struct {
		name, caller, anchor, bound string
		// statement is the statement that holds the call, empty when the caller
		// returns the call and no statement of its own holds it.
		statement string
		// later is the statement that reads the result again, empty when none does.
		// It stays the constant read of one scalar, because the size is charged where
		// the call runs and never beside it.
		later     string
		dimension analysis.Dimension
	}{
		{
			name:      "a scalar beside the sized slice",
			caller:    "func Use(ys []int, k int) int { return Multi(k, ys) }",
			anchor:    "Multi(k, ys)",
			bound:     linearBound,
			dimension: analysis.Dimension{Name: "ys", Symbol: "n", Definition: "n = len(ys)"},
		},
		{
			name: "a local between the sized call and the return",
			caller: "func Use(ys []int, k int) int { total := Multi(k, ys)\n" +
				"return total + total }",
			anchor:    "Multi(k, ys)",
			statement: "total := Multi(k, ys)",
			later:     "return total + total",
			bound:     linearBound,
			dimension: analysis.Dimension{Name: "ys", Symbol: "n", Definition: "n = len(ys)"},
		},
		{
			name: "a hop further out through the same wrapper",
			caller: "func Middle(ys []int, k int) int { return Multi(k, ys) }\n" +
				"func Use(n []int) int { return Middle(n, 5) }",
			anchor:    "Middle(n, 5)",
			bound:     "Θ(1 + m)/established",
			dimension: analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
		},
		{
			name:      "an argument that grows in the caller's own size",
			caller:    "func Use(x []int) int { return Multi(Sum(x), x) }",
			anchor:    "Multi(Sum(x), x)",
			bound:     linearBound,
			dimension: analysis.Dimension{Name: "x", Symbol: "n", Definition: "n = len(x)"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperMulti, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, "")
			if got := describeBound(call); got != tc.bound {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, tc.bound, call.Reason)
			}
			if call.Time.Dimension != tc.dimension {
				t.Errorf("the call states %+v, want %+v", call.Time.Dimension, tc.dimension)
			}
			if !containsEvidence(call.Time.Evidence, wrapperClause) ||
				!containsEvidence(call.Time.Evidence, wrapperPartsClause) {
				t.Errorf("the call evidence lacks the declaration or the parts clause: %v", call.Time.Evidence)
			}
			if !containsEvidence(call.Time.Evidence,
				"so an empty "+tc.dimension.Name+" still pays that setup and the whole body walks nothing") {
				t.Errorf("the call evidence does not keep the empty input: %v", call.Time.Evidence)
			}
			if carriesAForeignFact(call) {
				t.Error("the composed call carries a storage measure, a count or an advice record")
			}
			if tc.statement != "" {
				statement := wantResult(t, report, src, analysis.TargetStatement, tc.statement)
				if got := describeBound(statement); got != tc.bound {
					t.Errorf("the statement is %s, want %s\n  reason: %s", got, tc.bound, statement.Reason)
				}
			}
			if tc.later != "" {
				reread := wantResult(t, report, src, analysis.TargetStatement, tc.later)
				if got := describeBound(reread); got != establishedBound {
					t.Errorf("the later read of the result is %s, want %s\n  reason: %s", got, establishedBound,
						reread.Reason)
				}
			}
			if got := describeBound(declarationOf(t, report, "Use")); got != tc.bound {
				t.Errorf("Use is %s, want %s\n  reason: %s", got, tc.bound,
					declarationOf(t, report, "Use").Reason)
			}
		})
	}
}

// TestWrapperCallTiesItsSizeToTheFormalPosition keeps the mapping off the shape of the
// argument list.
//
// Reasoning: Both states its own size over its second parameter, so a call of it states
// the caller's size over whichever actual stands in that position and over no other.
// Exchanging the two actuals exchanges the stated size, which neither the first slice in
// the list nor the first slice of the caller's own list can do, and neither caller slice
// is rewritten, so the two reads differ in position alone.
func TestWrapperCallTiesItsSizeToTheFormalPosition(t *testing.T) {
	for _, tc := range []struct {
		name, caller, anchor string
		dimension            analysis.Dimension
	}{
		{"the sized position carries the caller's first parameter",
			"func Use(x, y []int) int { return Both(y, x) }", "Both(y, x)",
			analysis.Dimension{Name: "x", Symbol: "n", Definition: "n = len(x)"}},
		{"and exchanging the actuals exchanges the size",
			"func Use(x, y []int) int { return Both(x, y) }", "Both(x, y)",
			analysis.Dimension{Name: "y", Symbol: "n", Definition: "n = len(y)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperMulti, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, "")
			if got := describeBound(call); got != linearBound {
				t.Fatalf("the call is %s, want %s\n  reason: %s", got, linearBound, call.Reason)
			}
			if call.Time.Dimension != tc.dimension {
				t.Errorf("the call states %+v, want %+v", call.Time.Dimension, tc.dimension)
			}
			if !containsEvidence(call.Time.Evidence, "the argument "+tc.dimension.Name+" denotes "+
				tc.dimension.Name+", a plain []int parameter of the declaration that holds this call") {
				t.Errorf("the call does not name the actual that carries the size: %v", call.Time.Evidence)
			}
			if got := describeBound(declarationOf(t, report, "Use")); got != linearBound {
				t.Errorf("Use is %s, want %s\n  reason: %s", got, linearBound,
					declarationOf(t, report, "Use").Reason)
			}
		})
	}
}

// TestWrapperCallRefusesSeveralArgumentsItCannotAdd keeps the refusals beside the
// multi-argument calls the rule composes.
//
// Reasoning: the call is one straight-line sum over its arguments, so an argument the
// rules cannot cost refuses the whole, a third argument growing in a third input size is
// a sum no bound here states, and an operation that may not run to completion states no
// work every invocation pays for. The sized argument keeps the gate it always had: an
// actual that is not the unchanged plain []int parameter the wrapper's size is stated
// over states no bound, whichever position it stands in and whatever length it holds.
//
// A second argument growing in a second size composes, since a bound carries two
// independent lengths, so the size refusal now needs a third distinct size and the
// discriminating near miss beside it scans a third parameter.
func TestWrapperCallRefusesSeveralArgumentsItCannotAdd(t *testing.T) {
	for _, tc := range []struct{ name, declarations, call, bound, reason string }{
		{"a second argument grows in another size",
			"func Use(x, y []int) int { return Multi(Sum(y), x) }", "Multi(Sum(y), x)",
			"Θ(1 + n + m)", ""},
		{"a third argument grows in a third size",
			"func Use(x, y, z []int) int { return Multi(Sum(y) + Sum(z), x) }",
			"Multi(Sum(y) + Sum(z), x)", "", "more than one input size"},
		{"an argument that may not run to completion",
			"func Use(d int, x []int) int { return Multi(1/d, x) }", "Multi(1/d, x)",
			"", "may not run to completion"},
		{"an argument the rules cannot cost",
			"func Use(p *int, x []int) int { return Multi(*p, x) }", "Multi(*p, x)",
			"", "a pointer type is not a supported expression shape"},
		{"an argument the callee never reads",
			"var next func() int\nfunc Unused(k int, xs []int) int { return Sum(xs) }\n" +
				"func Use(x []int) int { return Unused(next(), x) }", "Unused(next(), x)",
			"", "call to next is not a supported operation"},
		{"the sized argument is changed before the call",
			"func Use(x []int) int { x = append(x, 1); return Multi(0, x) }", "Multi(0, x)",
			"", wrapperScanRefusal},
		{"the sized argument is a derived slice",
			"func Use(x []int) int { return Multi(0, x[1:]) }", "Multi(0, x[1:])",
			"", wrapperScanRefusal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperMulti, tc.declarations)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			if tc.bound != "" {
				// The wrapper's own size is stated over x and the other argument over y,
				// so the call states both and the declaration states the same sum.
				call := onlyResultAt(t, report, src, tc.call, analysis.TargetExpression, "")
				if got := describeBound(call); got != tc.bound+"/established" {
					t.Errorf("the call is %s, want %s\n  reason: %s", got, tc.bound, call.Reason)
				}
				if call.Time.Growth != analysis.GrowthSequentialRanges {
					t.Errorf("the call growth = %v, want %v", call.Time.Growth, analysis.GrowthSequentialRanges)
				}
				want := [2]analysis.Dimension{
					{Name: "y", Symbol: "n", Definition: "n = len(y)"},
					{Name: "x", Symbol: "m", Definition: "m = len(x)"},
				}
				if call.Time.Dimension != want[0] || call.Time.InnerDimension != want[1] {
					t.Errorf("the call dimensions = %+v and %+v, want %+v and %+v",
						call.Time.Dimension, call.Time.InnerDimension, want[0], want[1])
				}
				if !containsEvidence(call.Time.Evidence,
					"another actual of this call grows in a second size of its own") {
					t.Errorf("the call does not name where its second size comes from: %v",
						call.Time.Evidence)
				}
				declared := declarationOf(t, report, "Use")
				if got := describeBound(declared); got != tc.bound+"/established" {
					t.Errorf("Use is %s, want %s\n  reason: %s", got, tc.bound, declared.Reason)
				}
				return
			}
			// The call itself has to refuse, so a caller the ordinary rules refuse
			// for another reason cannot stand in for the argument the call reads.
			wantUnknown(t, onlyResultAt(t, report, src, tc.call, analysis.TargetExpression, ""), tc.reason)
			wantUnknown(t, declarationOf(t, report, "Use"), tc.reason)
		})
	}

	// The same callee composes when the argument it never reads is a constant, so the
	// refusals above are the arguments and not the declaration.
	src := decl(wrapperMulti, "func Unused(k int, xs []int) int { return Sum(xs) }\n"+
		"func Use(x []int) int { return Unused(0, x) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if got, want := describeBound(declarationOf(t, report, "Use")), linearBound; got != want {
		t.Errorf("Use is %s, want %s\n  reason: %s", got, want, declarationOf(t, report, "Use").Reason)
	}
}

// TestWrapperCallNamesItsOwnSizeInARenderedSymbol keeps the wrapper's own work stated in
// the symbol the composed bound renders it in, whichever position the sized actual stands
// in and whatever pair the two parameter names leave free.
//
// Reasoning: a call whose other actual also grows states two independent sizes, and the
// sum renders them in the pair symbols in the order the parts spell them. The clause that
// states the wrapper's own Θ(1 + symbol) has to name the rendered size of the object the
// sized actual denotes, which the checker holds as one parameter; the single-size
// dimension that argument's own part arrived in may name that same object in another
// symbol once a second size joins, since the pair naming picks its symbols over the two
// objects and not over the dimensions the parts arrived in, so reading it can state a
// symbol the bound does not carry. The collision fixture maps the sized actual n to q
// in the pair p, q. Alone, n would get m.
func TestWrapperCallNamesItsOwnSizeInARenderedSymbol(t *testing.T) {
	for _, tc := range []struct {
		name, declarations, call string
		// sized is the caller parameter the sized actual denotes, and symbol is the
		// symbol the sum renders that size in. other is the symbol of the second size,
		// which the clause must not state as the wrapper's own.
		sized, symbol, other, bound string
	}{
		{name: "the sized actual stands in the second position",
			declarations: "func Use(x, y []int) int { return Multi(Sum(y), x) }",
			call:         "Multi(Sum(y), x)",
			sized:        "x", symbol: "m", other: "n", bound: "Θ(1 + n + m)/established"},
		{name: "and in the first",
			declarations: "func Sized(xs []int, k int) int { return Sum(xs) + k }\n" +
				"func Use(x, y []int) int { return Sized(x, Sum(y)) }",
			call:  "Sized(x, Sum(y))",
			sized: "x", symbol: "n", other: "m", bound: "Θ(1 + n + m)/established"},
		{name: "the pair yields when the parameters occupy the pair's symbols",
			declarations: "func Use(n, m []int) int { return Multi(Sum(m), n) }",
			call:         "Multi(Sum(m), n)",
			sized:        "n", symbol: "q", other: "p", bound: "Θ(1 + p + q)/established"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperMulti, tc.declarations)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.call, analysis.TargetExpression, "")
			if got := describeBound(call); got != tc.bound {
				t.Fatalf("the call is %s, want %s\n  reason: %s", got, tc.bound, call.Reason)
			}
			// The wrapper's own work is stated over the length the mapped actual carries,
			// in the symbol that size is rendered in and in no other.
			own := "whose own inclusive cost is Θ(1 + " + tc.symbol + ")"
			if !strings.Contains(call.Reason, own) {
				t.Errorf("the reason does not state the wrapper's work in %s: %s", tc.symbol, call.Reason)
			}
			if strings.Contains(call.Reason, "whose own inclusive cost is Θ(1 + "+tc.other+")") {
				t.Errorf("the reason states the wrapper's work in %s, the other size: %s", tc.other, call.Reason)
			}
			// Both lengths are defined in the reason, each over the object it counts.
			for _, want := range []string{
				"len(" + tc.sized + ")", "Θ(1 + " + tc.symbol + ")",
			} {
				if !strings.Contains(call.Reason, want) {
					t.Errorf("the reason does not state %s: %s", want, call.Reason)
				}
			}
			if got := describeBound(declarationOf(t, report, "Use")); got != tc.bound {
				t.Errorf("Use is %s, want %s\n  reason: %s", got, tc.bound,
					declarationOf(t, report, "Use").Reason)
			}
		})
	}
}

// TestWrapperCallKeepsAConditionalArgumentBesideItsSize keeps a precondition an
// argument carries from disappearing at a wrapper that also states a size.
//
// Reasoning: the call evaluates every argument, so an argument the rules can cost but
// not bound unconditionally is composed like any other and rides up onto the call beside
// the size the mapped actual states. The entry count of a map is a premise no directory
// can settle, so the call stays conditional however clean the directory is, and it stays
// a bound rather than a refusal because the premise is one the rules can state.
func TestWrapperCallKeepsAConditionalArgumentBesideItsSize(t *testing.T) {
	const src = wrapperMulti + `

func Use(xs []int, counts map[string]int) int { return Multi(len(counts), xs) }
`
	report := directoryReport(t, directoryLoad(t, packageInput("multi.go", src)), "multi.go")
	call := declarationOf(t, report, "Use")
	if got := describeBound(call); got != "Θ(1 + n)/conditional" {
		t.Fatalf("Use is %s, want Θ(1 + n)/conditional\n  reason: %s", got, call.Reason)
	}
	if call.Time.Dimension != (analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}) {
		t.Errorf("Use states %+v, want the length of xs", call.Time.Dimension)
	}
	if !slices.Contains(call.Time.Assumptions, directoryMapCount) {
		t.Errorf("Use dropped the map premise: %v", call.Time.Assumptions)
	}
}

// TestWrapperChainAcrossFilesWithSeveralArguments covers a multi-argument chain over two
// files, in both physical orders, beside a callee the chain refuses.
//
// Reasoning: the chain is keyed by the checker's own object and each candidate keeps the
// analyzer of the file that declares it, so a wrapper that states its size over its
// second parameter composes the same bound whichever file declares it, and no
// declaration earns or loses a bound by the order the checker reads the trees. A body
// that dispatches through an interface names no declaration, so the call of it keeps the
// refusal that follows from it however many arguments it carries.
func TestWrapperChainAcrossFilesWithSeveralArguments(t *testing.T) {
	t.Run("the chain composes in either order", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Sum", linearBound, ""}, {"Multi", linearBound, ""}, {"Middle", linearBound, ""},
			{"Use", linearBound, ""},
		}, wrapperMulti,
			"func Middle(ys []int, k int) int { return Multi(k, ys) }\n\n"+
				"func Use(ys []int, k int) int { return Middle(ys, k) }")
	})

	t.Run("a callee that dispatches through an interface", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Sum", linearBound, ""},
			{"Via", boundUnknown, "call through Next is not resolved to a supported operation"},
			{"Use", boundUnknown, "not a scalar leaf"},
		}, wrapperMulti, "type counter interface{ Next() int }\n\n"+
			"func Via(c counter, xs []int) int { return c.Next() }\n\n"+
			"func Use(c counter, xs []int) int { return Via(c, xs) }")
	})
}

// TestWrapperChainRefusesUnprovedCallees keeps the callees the chain does not settle.
//
// Reasoning: the chain settles a declaration once, by checker object, and refuses a
// declaration whose proof is already running. A callee reached through a function
// value, a self-call, a mutual cycle, a body the ordinary rules refuse, a variadic
// signature and a name a local shadows each answer to no proved wrapper, so the call
// keeps the refusal the scalar-leaf rule states and no bound leaks into the caller.
func TestWrapperChainRefusesUnprovedCallees(t *testing.T) {
	for _, tc := range []struct{ name, caller, reason string }{
		{"the callee is reached through a function value",
			"var run = Twice\nfunc Use(x int) int { return run(x) }", "call to run is not a supported operation"},
		{"the callee calls itself",
			"func Loop(x int) int { return Loop(x) }\nfunc Use(x int) int { return Loop(x) }",
			"not a scalar leaf"},
		{"two callees call each other",
			"func Even(x int) int { return Odd(x) }\nfunc Odd(x int) int { return Even(x) }\n" +
				"func Use(x int) int { return Even(x) }", "not a scalar leaf"},
		{"a local shadows the callee",
			"func Use(x int) int { Wrap := func(n int) int { return n }; return Wrap(x) }",
			"call to Wrap is not a supported operation"},
		{"the callee holds a loop",
			"func Many(xs []int) int { t := 0; for i := range xs { t += Sum(xs[i:]) }; return t }\n" +
				"func Use(xs []int) int { return Many(xs) }", "not a scalar leaf"},
		{"the callee is variadic",
			"func Spread(xs []int, rest ...int) int { return Sum(xs) }\n" +
				"func Use(xs []int) int { return Spread(xs) }", "not a scalar leaf"},
		{"the callee calls nothing the rule admits",
			"func Bare(x int) int { return x << 1 }\nfunc Use(x int) int { return Bare(x) }",
			"not a scalar leaf"},
		// The first return ends the body, so the call behind it is work no invocation
		// performs: the declaration keeps the constant its own record states, and it is
		// no wrapper a caller may compose.
		{"the body returns before its last statement",
			"func Dead(x int) int { return x; return Twice(x) }\nfunc Use(x int) int { return Dead(x) }",
			"not a scalar leaf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperHelpers, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, "Use"), tc.reason)
		})
	}
}

// TestWrapperCallRefusesHiddenWork keeps the bodies the rule does not read.
//
// Reasoning: a call composes the bound its own declaration states, so a body that
// holds work the ordinary rules refuse — an implicit pointer read, a branch, a
// goroutine — earns no bound, and the call of it keeps the refusal the scalar-leaf
// rule states. The rule proves nothing about a body and refuses to widen what the
// ordinary rules proved for it.
func TestWrapperCallRefusesHiddenWork(t *testing.T) {
	for _, tc := range []struct{ name, callee, declarations, reason string }{
		{
			name: "the body dereferences a pointer",
			// The implicit read is the callee's own refusal, and the caller keeps the
			// refusal that follows from it.
			callee: "Deref",
			reason: "a pointer type is not a supported expression shape",
			declarations: "func Deref(p *int) int { return Twice(*p) }\n" +
				"func Use(p *int) int { return Deref(p) }",
		},
		{
			// The scan helper is an admitted callee, so the dereference is what the
			// ordinary rules refuse for the body, and the body earns no bound to
			// compose. The caller above it keeps the refusal that follows.
			name:   "the body dereferences a pointer before a scan",
			callee: "Use",
			reason: "not a scalar leaf",
			declarations: "func Walk(p *[]int) int { return Sum(*p) }\n" +
				"func Use(p *[]int) int { return Walk(p) }",
		},
		// A branching body is no longer a refusal of the caller: the established constant
		// callee route charges a call of a guarded declaration whose bound the ordinary
		// rules proved, and TestConstantCalleeChargesGuardedCalleeControls holds this
		// source as the positive control it now is.
		{
			name:   "the body starts a goroutine",
			callee: "Use",
			reason: "not a scalar leaf",
			declarations: "func async() {}\nfunc Go(x int) int { go async(); return Twice(x) }\n" +
				"func Use(x int) int { return Go(x) }",
		},
		{
			name:   "the body holds a deferred call",
			callee: "Use",
			reason: "not a scalar leaf",
			declarations: "func quiet() {}\nfunc Later(x int) int { defer quiet(); return Twice(x) }\n" +
				"func Use(x int) int { return Later(x) }",
		},
		{
			// A literal is work no single invocation of this body composes, and whatever
			// it does to storage is not this body's straight-line work either, so the
			// body holds one more shape the rule does not read.
			name:   "the body holds a function literal",
			callee: "Use",
			reason: "not a scalar leaf",
			declarations: "func Lazy(x int) int { keep := func(n int) int { return Twice(n) };" +
				" _ = keep; return Twice(x) }\nfunc Use(x int) int { return Lazy(x) }",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperHelpers, tc.declarations)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, tc.callee), tc.reason)
		})
	}
}

// TestWrapperRefusesAFieldBehindAPointerBeforeAScan keeps the implicit hop honest
// beside a body that spells the same dereference.
//
// Reasoning: a selector over a pointer dereferences its operand without the source
// writing it, so `box.items` reaches storage through a hop the completion premise
// refuses and the ordinary rules refuse for the body beside the scan. The body therefore
// earns no bound, the candidate is no wrapper, and the caller above it keeps the refusal
// that follows. The explicit `*p` form the table above covers is a different refusal:
// there the pointer is the argument itself. A healthy declaration beside them keeps the
// bound it earned, in either file order.
func TestWrapperRefusesAFieldBehindAPointerBeforeAScan(t *testing.T) {
	const scan = `func sum(items []int) int {
	total := 0
	for _, v := range items {
		total += v
	}
	return total
}`
	checkSelection(t, []validityWant{
		{"Count", boundUnknown, "not a scalar leaf"},
		{"Use", boundUnknown, "not a scalar leaf"},
		{"Healthy", establishedBound, ""},
	}, "type Box struct{ items []int }\n\n"+scan+"\n\nfunc Count(box *Box) int { return sum(box.items) }",
		"func Use(box *Box) int { return Count(box) }\n\nfunc Healthy(x int) int { return x + 1 }")
}

// TestWrapperCallComposesAConditionalArgument keeps a precondition the call cannot
// settle from disappearing at a wrapper.
//
// Reasoning: a wrapper call evaluates each argument, so an argument the rules can cost
// but not bound unconditionally is composed like any other and the call keeps the
// precondition it carries. An isolated file states the shadow premise len keeps and the
// call stays conditional on it; a clean active directory settles that premise and the
// call is established there; and an assumption nothing in the directory can settle — a
// map's entry count — keeps the call conditional however clean the directory is. A call
// whose actual the rules cannot cost at all still refuses.
func TestWrapperCallComposesAConditionalArgument(t *testing.T) {
	const body = `
func Leaf(i int) int { return i + 1 }

func Wrap(i int) int { return Leaf(i) }

func Size(xs []int) int { return len(xs) }

func Combined(xs []int) int { return Wrap(Size(xs)) }
`
	isolated, _ := analyzeSource(t, "package demo\n"+body)
	if got := describeBound(declarationOf(t, isolated, "Wrap")); got != establishedBound {
		t.Errorf("isolated Wrap: %s, want %s", got, establishedBound)
	}
	for _, name := range []string{"Size", "Combined"} {
		result := declarationOf(t, isolated, name)
		if describeBound(result) != conditionalBound ||
			!slices.Equal(result.Time.Assumptions, []string{lenAssumption}) {
			t.Errorf("isolated %s: %s, assumptions %q", name, describeBound(result), result.Time.Assumptions)
		}
	}

	// A partial selection keeps the premise it cannot settle: read as one package, the
	// shadow premise is restated the way a package restates it, and the composed call
	// keeps it rather than dropping it.
	files, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("combined.go", body)})
	for _, report := range packageReports(t, files, set) {
		result := declarationOf(t, report, "Combined")
		if describeBound(result) != conditionalBound ||
			!slices.Equal(result.Time.Assumptions, []string{packageLenShadow}) {
			t.Errorf("partial package Combined: %s, assumptions %q", describeBound(result),
				result.Time.Assumptions)
		}
	}

	loaded := directoryLoad(t, packageInput("combined.go", body))
	report := directoryReport(t, loaded, "combined.go")
	for _, name := range []string{"Wrap", "Size", "Combined"} {
		result := declarationOf(t, report, name)
		if describeBound(result) != establishedBound || len(result.Time.Assumptions) != 0 {
			t.Errorf("directory %s: %s, assumptions %q", name, describeBound(result), result.Time.Assumptions)
		}
	}

	// A map length keeps the entry-count precondition no directory can settle, so the
	// call stays conditional on it beside the shadow premise the directory does settle.
	const mapped = `
func Wrap(i int) int { return Leaf(i) }

func Leaf(i int) int { return i + 1 }

func Size(counts map[string]int) int { return len(counts) }

func Combined(counts map[string]int) int { return Wrap(Size(counts)) }
`
	mappedReport := directoryReport(t, directoryLoad(t, packageInput("mapped.go", mapped)), "mapped.go")
	result := declarationOf(t, mappedReport, "Combined")
	if describeBound(result) != conditionalBound ||
		!slices.Contains(result.Time.Assumptions, directoryMapCount) {
		t.Errorf("directory over a map: %s, assumptions %q", describeBound(result), result.Time.Assumptions)
	}

	// Composing a conditional argument is not composing an uncosted one: an actual the
	// rules cannot cost at all still refuses the call, and the refusal is the argument's.
	const uncosted = `package demo

func Leaf(i int) int { return i + 1 }

func Wrap(i int) int { return Leaf(i) }

var next func() int

func Use() int { return Wrap(next()) }
`
	uncostedReport, _ := analyzeSource(t, uncosted)
	wantUnknown(t, declarationOf(t, uncostedReport, "Use"), "call to next is not a supported operation")
}

// unconditionalArgumentEvidence is the claim one argument of a composed call may make
// only when the rules bound that argument as an established unconditional constant.
const unconditionalArgumentEvidence = "established unconditional"

// TestWrapperCallWordsItsArgumentEvidenceTruthfully keeps the argument clause of one
// composed call honest about the arguments it holds.
//
// Reasoning: the call evaluates every argument once and each costs a constant per
// invocation, but the callee's own Θ(1) is a fact about the callee and says nothing
// about its arguments. An argument the rules bound as an established unconditional
// constant is one, and an argument that merely costs a supported constant under a
// precondition is not, so the clause is read off the classifications the call already
// made instead of claimed from the arity or the callee. It states what each argument
// costs and never which premise the enclosing selection did or did not settle, so one
// call keeps a truthful clause before a directory settles the premises an isolated read
// carries and after. The exact established clause is kept for the arguments that
// earned it, at both arities.
func TestWrapperCallWordsItsArgumentEvidenceTruthfully(t *testing.T) {
	const helpers = `func Leaf(i int) int { return i + 1 }

func Wrap(i int) int { return Leaf(i) }

func Plus(x int, y int) int { return x + y }

func Pair(x int, y int) int { return Plus(x, y) }
`

	// One argument: the actual is the conditional length of a map, which no directory
	// can settle, so the call keeps the precondition and the clause keeps saying so.
	const oneArgument = helpers + `
func Size(counts map[string]int) int { return len(counts) }

func Combined(counts map[string]int) int { return Wrap(Size(counts)) }
`
	isolatedSrc := "package demo\n" + oneArgument
	isolated, _ := analyzeSource(t, isolatedSrc)
	mapped := directoryReport(t, directoryLoad(t, packageInput("one.go", oneArgument)), "one.go")
	for _, read := range []struct {
		name   string
		report analysis.Report
	}{
		{"isolated", isolated},
		{"directory", mapped},
	} {
		call := onlyResultAt(t, read.report, isolatedSrc, "Wrap(Size(counts))", analysis.TargetExpression, "")
		if describeBound(call) != conditionalBound {
			t.Fatalf("%s: the call is %s, want %s\n  reason: %s", read.name, describeBound(call), conditionalBound,
				call.Reason)
		}
		if !containsEvidence(call.Time.Evidence,
			"the argument the call to Size is a supported Θ(1) operation, so evaluating it adds a constant") {
			t.Errorf("%s: the call evidence states the argument's cost untruthfully: %v", read.name,
				call.Time.Evidence)
		}
		if containsEvidence(call.Time.Evidence, unconditionalArgumentEvidence) {
			t.Errorf("%s: the call claims an unconditional argument it does not hold: %v", read.name,
				call.Time.Evidence)
		}
	}
	if !slices.Contains(declarationOf(t, mapped, "Combined").Time.Assumptions, directoryMapCount) {
		t.Errorf("the directory call dropped the map premise: %v", declarationOf(t, mapped, "Combined").
			Time.Assumptions)
	}

	// Two arguments: neither actual is an established unconditional constant an isolated
	// read can claim, and a directory that settles the shadow premise leaves the map's
	// entry count standing, so the clause states the cost at both readings instead of
	// claiming one for the list.
	const twoArguments = helpers + `
func Use(xs []int, counts map[int]int) int { return Pair(len(xs), len(counts)) }
`
	const pairClause = "the source fixes the argument count at 2 and each argument is a supported Θ(1) operation, " +
		"so evaluating the list adds a constant"
	pairSrc := "package demo\n" + twoArguments
	isolatedPair, _ := analyzeSource(t, pairSrc)
	call := onlyResultAt(t, isolatedPair, pairSrc, "Pair(len(xs), len(counts))", analysis.TargetExpression, "")
	if !containsEvidence(call.Time.Evidence, pairClause) ||
		containsEvidence(call.Time.Evidence, unconditionalArgumentEvidence) {
		t.Errorf("isolated pair: the call evidence states the argument list untruthfully: %v", call.Time.Evidence)
	}

	settled := directoryReport(t, directoryLoad(t, packageInput("two.go", twoArguments)), "two.go")
	call = onlyResultAt(t, settled, pairSrc, "Pair(len(xs), len(counts))", analysis.TargetExpression, "")
	if describeBound(call) != conditionalBound ||
		!slices.Contains(call.Time.Assumptions, directoryMapCount) {
		t.Errorf("directory pair: %s, assumptions %q", describeBound(call), call.Time.Assumptions)
	}
	if !containsEvidence(call.Time.Evidence, pairClause) ||
		containsEvidence(call.Time.Evidence, unconditionalArgumentEvidence) {
		t.Errorf("directory pair: the call evidence states the argument list untruthfully: %v", call.Time.Evidence)
	}

	// The control: an argument the rules bound as an established unconditional constant
	// keeps the exact clause it earned, at both arities.
	const established = helpers + `
func Single(x int) int { return Wrap(x) }

func Double(x int, y int) int { return Pair(x, y) }
`
	establishedSrc := "package demo\n" + established
	establishedReport, _ := analyzeSource(t, establishedSrc)
	single := onlyResultAt(t, establishedReport, establishedSrc, "Wrap(x)", analysis.TargetExpression, "")
	if !containsEvidence(single.Time.Evidence,
		"the argument x is an established unconditional Θ(1) operation with real evidence") {
		t.Errorf("the single argument lost its established clause: %v", single.Time.Evidence)
	}
	double := onlyResultAt(t, establishedReport, establishedSrc, "Pair(x, y)", analysis.TargetExpression, "")
	if !containsEvidence(double.Time.Evidence, "the source fixes the argument count at 2 and each argument has "+
		"established Θ(1) cost") {
		t.Errorf("the two arguments lost their established clause: %v", double.Time.Evidence)
	}
}

// methodLeafHelpers are the method route beside the free callees wrapperHelpers
// already holds: a named scalar receiver, one leaf over it, and a wrapper of that
// leaf whose own bound is the constant the method call states.
const methodLeafHelpers = `type Num int

func (n Num) Id(x int) int { return x }

func Number(n Num, x int) int { return n.Id(x) }
`

// TestWrapperCarriesAMethodLeafBound covers a wrapper whose body holds a call the
// ordinary rules prove to a scalar value-receiver method leaf.
//
// Reasoning: the chain admits that callee the one way the method rule resolves it, so
// the wrapper is a declaration the ordinary rules already bound and a call of it reads
// that bound like any other. The size stays the caller's own parameter, the statement
// that holds the call states the same bound, and the later read of the result stays the
// constant read of one local, so nothing is charged twice.
func TestWrapperCarriesAMethodLeafBound(t *testing.T) {
	for _, tc := range []struct {
		name, caller, anchor string
		// statement is the statement that holds the anchored call and later is the
		// statement that reads its result again, each empty when the case holds none.
		statement, later string
		// holder is the declaration the call sits in, and callee with calleeBound the
		// declaration the call composes and the bound it keeps for itself.
		holder, callee, calleeBound string
		bound                       string
		dimension                   analysis.Dimension
	}{
		{
			name: "a hop over a wrapper of a method leaf and a scan",
			caller: "func Use(n Num, xs []int) int { return n.Id(Sum(xs)) }\n" +
				"func Via(n Num, xs []int) int { return Use(n, xs) }\n" +
				"func Outer(ys []int, n Num) int { total := Via(n, ys)\nreturn total + total }",
			anchor:      "Via(n, ys)",
			statement:   "total := Via(n, ys)",
			later:       "return total + total",
			holder:      "Outer",
			callee:      "Use",
			calleeBound: linearBound,
			bound:       linearBound,
			dimension:   analysis.Dimension{Name: "ys", Symbol: "n", Definition: "n = len(ys)"},
		},
		{
			name:        "a growing argument under a wrapper of a constant method leaf",
			caller:      "func Use(n Num, xs []int) int { return Number(n, Sum(xs)) }",
			anchor:      "Number(n, Sum(xs))",
			holder:      "Use",
			callee:      "Number",
			calleeBound: establishedBound,
			bound:       linearBound,
			dimension:   wrapperSize,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperHelpers, methodLeafHelpers, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, "")
			if got := describeBound(call); got != tc.bound {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, tc.bound, call.Reason)
			}
			if call.Time.Dimension != tc.dimension {
				t.Errorf("the call states %+v, want %+v", call.Time.Dimension, tc.dimension)
			}
			if !containsEvidence(call.Time.Evidence, wrapperClause) {
				t.Errorf("the call evidence lacks the wrapper clause: %v", call.Time.Evidence)
			}
			if carriesAForeignFact(call) {
				t.Error("the composed call carries a storage measure, a count or an advice record")
			}
			if tc.statement != "" {
				if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, tc.statement)); got != tc.bound {
					t.Errorf("the statement is %s, want %s", got, tc.bound)
				}
			}
			if tc.later != "" {
				reread := wantResult(t, report, src, analysis.TargetStatement, tc.later)
				if got := describeBound(reread); got != establishedBound {
					t.Errorf("the later read of the result is %s, want %s\n  reason: %s", got, establishedBound,
						reread.Reason)
				}
			}
			if got := describeBound(declarationOf(t, report, tc.holder)); got != tc.bound {
				t.Errorf("%s is %s, want %s\n  reason: %s", tc.holder, got, tc.bound,
					declarationOf(t, report, tc.holder).Reason)
			}
			// The callee keeps the bound its own declaration earned, which is what the
			// call reads rather than a second derivation of it.
			if got := describeBound(declarationOf(t, report, tc.callee)); got != tc.calleeBound {
				t.Errorf("%s is %s, want %s\n  reason: %s", tc.callee, got, tc.calleeBound,
					declarationOf(t, report, tc.callee).Reason)
			}
		})
	}
}

// TestWrapperCarriesThePreconditionItsCalleeHolds keeps a premise a method-leaf wrapper
// cannot settle from disappearing at the call of it.
//
// Reasoning: a wrapper composes the bound its own declaration states, and that bound
// carries whatever premises the calls inside it could not settle. A capacity read is
// conditional on the predeclared cap not being shadowed wherever the analysis cannot
// show otherwise and established under a clean active package, exactly as the length
// read beside it is. A map's entry count is a premise no directory can settle, so the
// call of a wrapper over it stays conditional however clean the directory is.
func TestWrapperCarriesThePreconditionItsCalleeHolds(t *testing.T) {
	const capacity = `
func Capacity(n Num, xs []int) int { return n.Id(cap(xs)) }

func ViaCap(n Num, xs []int) int { return Capacity(n, xs) }
`
	src := methodLeafHelpers + capacity
	isolated, _ := analyzeSource(t, "package demo\n"+src)
	if isolated.IllTyped {
		t.Fatalf("invalid fixture: %v", isolated.TypeErrors)
	}
	for _, name := range []string{"Capacity", "ViaCap"} {
		result := declarationOf(t, isolated, name)
		if describeBound(result) != conditionalBound ||
			!slices.Equal(result.Time.Assumptions, []string{capAssumption}) {
			t.Errorf("isolated %s: %s, assumptions %q", name, describeBound(result), result.Time.Assumptions)
		}
	}

	settled := directoryReport(t, directoryLoad(t, packageInput("capacity.go", src)), "capacity.go")
	for _, name := range []string{"Capacity", "ViaCap"} {
		result := declarationOf(t, settled, name)
		if describeBound(result) != establishedBound || len(result.Time.Assumptions) != 0 {
			t.Errorf("directory %s: %s, assumptions %q", name, describeBound(result), result.Time.Assumptions)
		}
		if !strings.Contains(strings.Join(result.Time.Evidence, " "), directorySettledCap) {
			t.Errorf("directory %s evidence lacks the settled clause: %v", name, result.Time.Evidence)
		}
	}

	const mapped = `
func Count(n Num, entries map[string]int) int { return n.Id(len(entries)) }

func ViaCount(n Num, entries map[string]int) int { return Count(n, entries) }
`
	mappedReport := directoryReport(t,
		directoryLoad(t, packageInput("mapped.go", methodLeafHelpers+mapped)), "mapped.go")
	for _, name := range []string{"Count", "ViaCount"} {
		result := declarationOf(t, mappedReport, name)
		if describeBound(result) != conditionalBound ||
			!slices.Contains(result.Time.Assumptions, directoryMapCount) {
			t.Errorf("directory over a map, %s: %s, assumptions %q", name, describeBound(result),
				result.Time.Assumptions)
		}
	}
}

// TestWrapperMethodRouteAcrossFiles covers a method-leaf chain over two files, in both
// physical orders, beside the one refusal the resolution itself makes.
//
// Reasoning: the chain is keyed by the checker's own object and each candidate keeps the
// analyzer of the file that declares it, so a wrapper over a method leaf composes the
// same bound whichever file declares it. A name the source declares over one receiver's
// type twice answers to no one method, so the slot gate refuses both copies and the
// propagated proof stays unknown in either order, while the healthy declarations of the
// selection keep the bounds they earned.
func TestWrapperMethodRouteAcrossFiles(t *testing.T) {
	// Both cases declare the receiver type and the leaf it holds in one file and the
	// callers in the other, so the duplicate below is the only difference: the second
	// case adds a second Id and nothing else.
	const callers = "func Use(n Num, xs []int) int { return n.Id(Sum(xs)) }\n\n" +
		"func Via(n Num, xs []int) int { return Use(n, xs) }"
	const peer = "func Healthy(x int) int { return x + 1 }"

	t.Run("the chain composes beside a healthy peer", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Sum", linearBound, ""}, {"Number", establishedBound, ""}, {"Use", linearBound, ""},
			{"Via", linearBound, ""}, {"Healthy", establishedBound, ""},
		}, wrapperHelpers+"\n\n"+methodLeafHelpers, callers+"\n\n"+peer)
	})

	t.Run("a method name the source declares twice", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"Sum", linearBound, ""}, {"Twice", establishedBound, ""}, {"Healthy", establishedBound, ""},
			{"Use", boundUnknown, "call through Id is not resolved to a supported operation"},
			{"Via", boundUnknown, "not a scalar leaf"},
		}, wrapperHelpers+"\n\n"+methodLeafHelpers,
			"func (n Num) Id(x int) int { return x + 1 }\n\n"+callers+"\n\n"+peer)
	})
}

// TestWrapperMethodRouteRefusesWhatItsDeclarationRefuses keeps the callees and the
// bodies the chain does not carry.
//
// Reasoning: admitting a callee decides only that a body holds nothing this rule
// refuses. What the declaration costs is still the whole-declaration verdict, so a
// receiver form the method rule refuses, a shadowed built-in, work that may not run to
// completion and a bound over two input sizes each leave the propagated proof unknown,
// and no bound leaks into the caller. The indirect receiver is the sharpest of them:
// the shared resolution admits the selector, and the method rule's own receiver gate
// refuses the declaration, which is where the refusal belongs.
func TestWrapperMethodRouteRefusesWhatItsDeclarationRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, declarations string
		wants              []validityWant
	}{
		{
			name: "a pointer receiver",
			declarations: "type Ptr int\n\nfunc (n *Ptr) Poke(x int) int { return x }\n\n" +
				"func Via(n *Ptr, xs []int) int { return n.Poke(1) + Sum(xs) }",
			wants: []validityWant{
				{"Via", boundUnknown, "call through Poke is not resolved to a supported operation"},
			},
		},
		{
			name: "an indirect receiver",
			declarations: "func Via(n *Num, xs []int) int { return n.Id(1) + Sum(xs) }\n\n" +
				"func Down(n *Num, xs []int) int { return Via(n, xs) }",
			wants: []validityWant{
				{"Via", boundUnknown, "the receiver of Num.Id must be a variable or direct field path"},
				{"Down", boundUnknown, "not a scalar leaf"},
			},
		},
		{
			name: "a callee that dispatches through an interface",
			declarations: "type counter interface{ Next() int }\n\n" +
				"func Via(c counter, xs []int) int { return c.Next() + Sum(xs) }",
			wants: []validityWant{
				{"Via", boundUnknown, "call through Next is not resolved to a supported operation"},
			},
		},
		{
			name: "a method that is no leaf",
			declarations: "func (n Num) Many(xs []int) int { total := 0; for range xs { total++ }; return total }\n\n" +
				"func Via(n Num, xs []int) int { return n.Many(xs) }\n\n" +
				"func Down(n Num, xs []int) int { return Via(n, xs) }",
			wants: []validityWant{
				{"Via", boundUnknown, "not a scalar leaf"},
				{"Down", boundUnknown, "not a scalar leaf"},
			},
		},
		{
			name: "a shadowed cap",
			declarations: "type readCap func([]int) int\n\n" +
				"func Shadow(n Num, xs []int, cap readCap) int { return n.Id(cap(xs)) }\n\n" +
				"func Via(n Num, xs []int, cap readCap) int { return Shadow(n, xs, cap) }",
			wants: []validityWant{
				{"Shadow", boundUnknown, "the name is shadowed here"},
				{"Via", boundUnknown, "not a scalar leaf"},
			},
		},
		{
			name: "a division that may divide by zero before the scan",
			declarations: "func Hazard(n Num, d int, xs []int) int { return n.Id(10/d) + Sum(xs) }\n\n" +
				"func Via(n Num, d int, xs []int) int { return Hazard(n, d, xs) }",
			wants: []validityWant{
				{"Hazard", boundUnknown, "may not run to completion"},
				{"Via", boundUnknown, "not a scalar leaf"},
			},
		},
		{
			// Pair is proved over one size, and Same hands it one argument that grows in
			// that same size, so the composition stays linear. Two hands it an argument
			// that grows in a second independent size, which a bound carrying two lengths
			// does state, so it composes; Three hands it a third size, which no bound here
			// states, and the wrapper below it keeps the refusal that follows.
			name: "three input sizes",
			declarations: "func Pair(n Num, k int, x []int) int { return n.Id(k) + Sum(x) }\n\n" +
				"func Same(n Num, x []int) int { return Pair(n, Sum(x), x) }\n\n" +
				"func Two(n Num, x, y []int) int { return Pair(n, Sum(y), x) }\n\n" +
				"func Three(n Num, x, y, z []int) int { return Pair(n, Sum(y) + Sum(z), x) }\n\n" +
				"func Via(n Num, x, y []int) int { return Two(n, x, y) }",
			wants: []validityWant{
				{"Pair", linearBound, ""},
				{"Same", linearBound, ""},
				{"Two", "Θ(1 + n + m)/established", ""},
				{"Three", boundUnknown, "more than one input size"},
				{"Via", boundUnknown, "not a scalar leaf"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(wrapperHelpers, methodLeafHelpers, tc.declarations)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			checkRows(t, []analysis.Report{report}, tc.wants)
		})
	}
}
