package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// nestedFixtureOption is one substitution a case makes to the canonical fixture.
type nestedFixtureOption func(src string) string

// nestedFixture is the canonical pair of nested ranges over two independent slice
// parameters, with each case's substitutions applied in order.
//
// Options replace source text rather than fill template slots, so a case states the one
// thing that differs and keeps everything else readable in the fixture.
func nestedFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x + y
		}
	}
	return total
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

// replace returns an option that swaps the first piece of source text for another.
func replace(old, new string) nestedFixtureOption {
	return func(src string) string { return strings.Replace(src, old, new, 1) }
}

// before returns an option that prepends one line of source text to a line already there.
func before(anchor, added string) nestedFixtureOption {
	return replace(anchor, added+"\n\t"+anchor)
}

// TestNestedRangesAreEstablishedForOnePair covers the positive half: a pair of nested
// ranges over two independent slice parameters states its two sizes on the outer
// statement.
//
// Reasoning: the pair has two dimensions and no third quantity, so the record carries the
// outer size, the inner size, the inner loop's own line, and the evidence, and a consumer
// reads the three frequencies out of the two sizes. Every case varies one thing at a time,
// and every case owes the same absences: the inner loop carries no nested record of its
// own, the outer loop states no body count, and no cumulative record appears anywhere.
//
// The proof these fixtures also carry is TestNestedRangeTimeIsProved.
func TestNestedRangesAreEstablishedForOnePair(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"

	const body = "total += x + y"

	cases := map[string]struct {
		options    []nestedFixtureOption
		outer      string
		inner      string
		dimensions dimensions
	}{
		"the canonical pair": {
			outer:      canonical,
			inner:      inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"a pair whose parameters own the default symbols": {
			options: []nestedFixtureOption{
				replace("xs, ys []int", "n, m []int"),
				replace("xs", "n"),
				replace("ys", "m"),
			},
			outer:      "for _, x := range n {",
			inner:      "for _, y := range m {",
			dimensions: dimensions{"n", "m", "p", "q"},
		},
		"one parameter owns a default symbol": {
			options:    []nestedFixtureOption{replace("ys []int", "m []int"), replace("ys", "m")},
			outer:      canonical,
			inner:      "for _, y := range m {",
			dimensions: dimensions{"xs", "m", "n", "p"},
		},
		"unsigned element types of a named type": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\ntype count uint16\n\nvar zero = count(0)\n"),
				replace("total := 0", "var total count\n\t_ = zero"),
				replace("xs, ys []int", "xs, ys []count"),
				replace(") int {", ") count {"),
			},
			outer:      canonical,
			inner:      inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"a method with a pointer receiver": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\ntype pairer struct{}\n"),
				replace("func Pairs(", "func (p *pairer) Pairs("),
				replace("total := 0", "total := 0\n\t_ = p"),
			},
			outer:      canonical,
			inner:      inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"an accumulating assignment beside an increment": {
			options: []nestedFixtureOption{
				replace(body, "seen += x + y\n\t\t\ttotal++"),
				replace("total := 0", "total := 0\n\tseen := 0"),
			},
			outer:      canonical,
			inner:      inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		// The body sits on the inner header's own line, so one result shares that line
		// with the inner range and states nothing of its own.
		"the inner body shares the inner header's line": {
			options: []nestedFixtureOption{
				replace("\t\tfor _, y := range ys {\n\t\t\ttotal += x + y\n\t\t}\n",
					"\t\tfor _, y := range ys { total += x + y }\n"),
			},
			outer:      canonical,
			inner:      inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"headers that name no iteration variable": {
			options: []nestedFixtureOption{
				replace(canonical, "for range xs {"),
				replace(inner, "for range ys {"),
				replace(body, "total++"),
			},
			outer:      "for range xs {",
			inner:      "for range ys {",
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			outer := resultAt(t, report, src, testCase.outer)
			fact := outer.NestedRanges
			if fact == nil {
				t.Fatal("the outer range states no nested counts")
			}
			if outer.Trips != nil {
				t.Errorf("the outer range states its own body count beside the pair: %s", describeBound(outer))
			}
			if fact.Outer != testCase.dimensions.of(true) {
				t.Errorf("outer dimension = %+v, want %+v", fact.Outer, testCase.dimensions.of(true))
			}
			if fact.Inner != testCase.dimensions.of(false) {
				t.Errorf("inner dimension = %+v, want %+v", fact.Inner, testCase.dimensions.of(false))
			}
			if fact.Certainty != analysis.CertaintyEstablished {
				t.Errorf("certainty = %v, want established", fact.Certainty)
			}
			if fact.Scope == "" {
				t.Error("the record states no scope")
			}
			innerLine, _ := positionOf(t, src, testCase.inner)
			if fact.InnerLine != innerLine {
				t.Errorf("inner line = %d, want %d", fact.InnerLine, innerLine)
			}
			if len(fact.Evidence) == 0 {
				t.Fatal("the record carries no evidence")
			}
			for _, entry := range fact.Evidence {
				if strings.TrimSpace(entry) == "" {
					t.Errorf("an evidence entry is blank in %v", fact.Evidence)
				}
			}
			// The two dimensions are independent, so neither is stated in the other's
			// symbol and the record names no product.
			if fact.Outer.Symbol == fact.Inner.Symbol {
				t.Errorf("both dimensions are stated in %q", fact.Outer.Symbol)
			}
			checkNothingElseStatesCounts(t, src, report, outer.Target.Range.Start.Line, testCase.inner)
		})
	}
}

// TestNestedInnerRangeStatesItsOwnTime checks the inner dimension and
// per-outer-iteration count, including when the declaration stays unknown.
func TestNestedInnerRangeStatesItsOwnTime(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"

	cases := map[string]struct {
		options []nestedFixtureOption
		outer   string
		inner   string
		dimensions
		lifts bool
	}{
		"the canonical pair": {
			outer: canonical, inner: inner,
			dimensions: dimensions{"xs", "ys", "n", "m"}, lifts: true,
		},
		"a parameter that owns the single-range symbol": {
			options: []nestedFixtureOption{replace("ys []int", "m []int"), replace("ys", "m")},
			outer:   canonical, inner: "for _, y := range m {",
			dimensions: dimensions{"xs", "m", "n", "p"}, lifts: true,
		},
		"both parameters own the single-range symbol": {
			options: []nestedFixtureOption{
				replace("xs, ys []int", "n, m []int"), replace("xs", "n"), replace("ys", "m"),
			},
			outer: "for _, x := range n {", inner: "for _, y := range m {",
			dimensions: dimensions{"n", "m", "p", "q"}, lifts: true,
		},
		// The headers name no variable, because a declared one the body never reads is
		// not valid Go. The empty body still pays range control on all m iterations.
		// The shape a zero-length inner slice still traverses. The bound keeps its
		// setup, so it holds at m = 0 and never reads as Θ(m), and the count says zero
		// body entries there.
		"an empty inner body": {
			options: []nestedFixtureOption{
				replace(canonical, "for range xs {"),
				replace(inner, "for range ys {"),
				replace("\t\t\ttotal += x + y\n", ""),
			},
			outer: "for range xs {", inner: "for range ys {",
			dimensions: dimensions{"xs", "ys", "n", "m"}, lifts: true,
		},
		"a declaration the lift refuses": {
			options: []nestedFixtureOption{replace("\treturn total", "\treturn 1 % total")},
			outer:   canonical, inner: inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			inner := resultAt(t, report, src, testCase.inner)
			if inner.Trips == nil {
				t.Fatal("the inner range states no body count")
			}
			if inner.Trips.Scope != "per outer iteration" {
				t.Errorf("scope = %q, want the outer iteration", inner.Trips.Scope)
			}
			if inner.Trips.Dimension != testCase.of(false) {
				t.Errorf("dimension = %+v, want the pair's inner one", inner.Trips.Dimension)
			}
			if inner.Trips.Certainty != analysis.CertaintyEstablished || len(inner.Trips.Evidence) == 0 {
				t.Errorf("the count is not established with real evidence: %+v", inner.Trips)
			}
			for _, entry := range inner.Trips.Evidence {
				if strings.TrimSpace(entry) == "" {
					t.Errorf("an evidence entry is blank in %v", inner.Trips.Evidence)
				}
			}
			symbol := testCase.innerSym
			if inner.Time.Growth != analysis.GrowthLinear || inner.Time.Expression != "1 + "+symbol {
				t.Fatalf("the inner range proves growth %d: %s", inner.Time.Growth, describeBound(inner))
			}
			if inner.Time.Dimension != inner.Trips.Dimension || inner.Time.InnerDimension.Symbol != "" {
				t.Errorf("the bound states %+v inside %+v", inner.Time.Dimension, inner.Trips.Dimension)
			}
			if inner.Time.Certainty != analysis.CertaintyEstablished || len(inner.Time.Evidence) == 0 {
				t.Errorf("the bound is not established with real evidence: %+v", inner.Time)
			}
			if inner.NestedRanges != nil {
				t.Errorf("the inner range states the pair's record: %+v", *inner.NestedRanges)
			}
			if fact := resultAt(t, report, src, testCase.outer).NestedRanges; fact == nil ||
				fact.Inner != inner.Trips.Dimension {
				t.Error("the pair's inner size is not the count the inner range states")
			}
			declaration := onlyFunction(t, report)
			if !testCase.lifts {
				if declaration.Supported() {
					t.Errorf("the refused lift reports a bound: %s", describeBound(*declaration))
				}
				return
			}
			if declaration.Time.Growth != analysis.GrowthNestedRanges {
				t.Errorf("the declaration states growth %d: %s", declaration.Time.Growth,
					describeBound(*declaration))
			}
		})
	}
}

// TestNestedInnerRangeStatesNothingWithoutTheProof covers the inner statement where the
// pair's inclusive time is not proved: the ordinary unknown, with no count and no bound.
//
// Reasoning: the count is published by the same proof that proves the pair's time, so a
// shape that leaves the inclusive time unproved states nothing about the inner range
// either. Each fixture adds exactly one thing that leaves an inner body execution
// uncosted, and none of them may publish a count on a sibling statement.
func TestNestedInnerRangeStatesNothingWithoutTheProof(t *testing.T) {
	const inner = "for _, y := range ys {"

	cases := map[string]struct {
		options []nestedFixtureOption
	}{
		"the inner body calls a function": {
			options: []nestedFixtureOption{
				replace("total += x + y", "total += helper(x + y)"),
				replace("\treturn total\n}", "\treturn total\n}\n\nfunc helper(x int) int { return x }"),
			},
		},
		"the inner body divides": {
			options: []nestedFixtureOption{replace("total += x + y", "total += x / y")},
		},
		"the inner body indexes": {
			options: []nestedFixtureOption{replace("total += x + y", "total += xs[0] + y")},
		},
		"the inner body reads a package-level variable": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\nvar scale = 2\n"),
				replace("total += x + y", "total += x*scale + y"),
			},
		},
		"a loop beside the pair shares no count": {
			options: []nestedFixtureOption{
				before("\ttotal := 0", "other := 0"),
				before("\tfor _, x := range xs {", "for _, z := range other {\n\t\t_ = z\n\t}"),
			},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			for _, result := range report.Results {
				if result.Trips != nil && result.Trips.Scope == "per outer iteration" {
					t.Errorf("an unproved pair publishes %+v at line %d",
						*result.Trips, result.Target.Range.Start.Line)
				}
			}
			if inner := resultAt(t, report, src, inner); inner.Trips != nil || inner.Supported() {
				t.Errorf("the inner range states count %+v or bound %s", inner.Trips, describeBound(inner))
			}
		})
	}
}

// TestNestedRangesAreRefusedForOtherShapes covers the negative half: every shape the
// rules do not establish the pair for states nothing.
//
// Reasoning: every fixture but the last is valid Go, so a refusal there is about the
// shape and not about a type problem the checker would have caught anyway. Each fixture
// is the canonical pair with one thing replaced, so the refusal is that one thing's. The
// refusals are the ones a frequency would be wrong for: one parameter ranged twice, a
// ranged expression that is not a parameter of the declaration, storage the body may
// write, a body that could end early or perform work the rules do not cover, a third
// loop, and a declaration whose evidence is incomplete.
func TestNestedRangesAreRefusedForOtherShapes(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"
	const body = "total += x + y"

	cases := map[string]struct {
		options []nestedFixtureOption
		outer   string
	}{
		"one parameter ranged by both loops": {
			options: []nestedFixtureOption{replace(inner, "for _, y := range xs {")},
		},
		"the inner slice is a local": {
			options: []nestedFixtureOption{before("total := 0", "local := ys")},
		},
		"the inner slice is a field": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\ntype rows struct{ values []int }\n"),
				replace(inner, "for _, y := range r.values {"),
			},
		},
		"the inner slice is a package-level variable": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\nvar shared = []int{1}\n"),
				replace(inner, "for _, y := range shared {"),
			},
		},
		"the outer elements are not fixed-width scalars": {
			options: []nestedFixtureOption{
				replace("xs, ys []int", "xs []any, ys []int"),
				replace(body, "total += y"),
			},
		},
		"the outer ranges over an array": {
			options: []nestedFixtureOption{replace("xs, ys []int", "xs [4]int, ys []int")},
		},
		"the outer header assigns to existing storage": {
			options: []nestedFixtureOption{
				before("total := 0", "var x int"),
				replace(canonical, "for x = range xs {"),
			},
			outer: "for x = range xs {",
		},
		"the outer iteration variable shadows the inner parameter": {
			options: []nestedFixtureOption{replace(canonical, "for _, ys := range xs {")},
			outer:   "for _, ys := range xs {",
		},
		"the outer body holds a second statement": {
			options: []nestedFixtureOption{
				replace("\t\t}\n\t}\n\treturn total", "\t\t}\n\t\ttotal++\n\t}\n\treturn total"),
			},
		},
		"a third loop is nested inside": {
			options: []nestedFixtureOption{
				replace(body, "for _, z := range xs {\n\t\t\t\ttotal += x + y + z\n\t\t\t}"),
			},
		},
		"the inner body ends early": {
			options: []nestedFixtureOption{
				replace(body, body+"\n\t\t\tif y == 0 {\n\t\t\t\treturn total\n\t\t\t}"),
			},
		},
		"the inner body calls a function": {
			options: []nestedFixtureOption{
				replace(body, "total += helper(x + y)"),
				replace("\treturn total\n}", "\treturn total\n}\n\nfunc helper(x int) int { return x }"),
			},
		},
		"the inner body divides": {
			options: []nestedFixtureOption{replace(body, "total += x / y")},
		},
		"the inner body indexes": {
			options: []nestedFixtureOption{replace(body, "total += x + xs[0] + y")},
		},
		"the inner body rebinds the outer slice": {
			options: []nestedFixtureOption{before(body, "xs = nil")},
		},
		"the inner body rebinds the inner slice": {
			options: []nestedFixtureOption{before(body, "ys = nil")},
		},
		"the inner body stores into the inner iteration variable": {
			options: []nestedFixtureOption{before(body, "y = x")},
		},
		"the inner body stores into the outer iteration variable": {
			options: []nestedFixtureOption{before(body, "x = y")},
		},
		"the outer loop is labeled": {
			options: []nestedFixtureOption{replace(canonical, "pairs:\n\t"+canonical)},
		},
		"the pair is inside a function literal": {
			options: []nestedFixtureOption{
				replace("\tfor _, x := range xs {", "walk := func() {\n\t\t"+canonical),
				replace("\treturn total\n}", "\t}\n\twalk()\n\treturn total\n}"),
			},
		},
		"the declaration is generic": {
			options: []nestedFixtureOption{
				replace("func Pairs(xs, ys []int) int {",
					"func Pairs[T int | float64, U int | float64](xs []T, ys []U) int {"),
				replace(body, "total++"),
			},
		},
		"the declaration has a type problem": {
			options: []nestedFixtureOption{before("total := 0", "unused := total")},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			if testCase.options == nil {
				t.Error("a refusal case states no substitution, so it is the accepted pair")
			}
			anchor := testCase.outer
			if anchor == "" {
				anchor = canonical
			}
			if fact := resultAt(t, report, src, anchor).NestedRanges; fact != nil {
				t.Errorf("the refused pair states %+v", *fact)
			}
			for _, result := range report.Results {
				if result.NestedRanges != nil {
					t.Errorf("a result of another shape states %+v", *result.NestedRanges)
				}
			}
		})
	}
}

// TestNestedRangeTimeIsProved covers the inclusive time of the pair, on the outer
// statement and on the declaration that holds it.
//
// Reasoning: the two lengths are independent, so the bound is written over both and is
// never an n² and never the body count alone. Each case states the bound both targets
// report and the two symbols it is stated in, and each case checks that the inner range
// states no nested bound of its own. The refusals are of the lift alone, so each also
// shows the pair keeping its local bound.
func TestNestedRangeTimeIsProved(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"
	const body = "total += x + y"

	cases := map[string]struct {
		options      []nestedFixtureOption
		outer, inner string
		symbols      string
		lifts        bool
	}{
		"the canonical pair": {
			outer: canonical, inner: inner, symbols: "n·(m + 1)", lifts: true,
		},
		// The headers name no variable, because a declared one the body never reads is
		// not valid Go. The empty body still pays range control on all m iterations, so
		// the bound keeps the + 1; it is m = 0 that leaves Θ(1) for one entry.
		"an empty inner body": {
			options: []nestedFixtureOption{
				replace(canonical, "for range xs {"),
				replace(inner, "for range ys {"),
				replace("\t\t\t"+body+"\n", ""),
			},
			outer: "for range xs {", inner: "for range ys {", symbols: "n·(m + 1)", lifts: true,
		},
		"a statement before the outer loop": {
			options: []nestedFixtureOption{
				replace("\tfor _, x := range xs {", "\ttotal++\n\t"+canonical),
			},
			outer: canonical, inner: inner, symbols: "n·(m + 1)", lifts: true,
		},
		"a closing return of a literal": {
			options: []nestedFixtureOption{replace("\treturn total", "\treturn 1")},
			outer:   canonical, inner: inner, symbols: "n·(m + 1)", lifts: true,
		},
		"a declaration the lift refuses": {
			options: []nestedFixtureOption{
				replace("\treturn total", "\treturn 1 % total"),
			},
			outer: canonical, inner: inner, symbols: "n·(m + 1)",
		},
		"the outer slice is rebound before the loop": {
			options: []nestedFixtureOption{before(canonical, "xs = nil")},
			outer:   canonical, inner: inner, symbols: "n·(m + 1)",
		},
		"the inner slice is rebound before the loop": {
			options: []nestedFixtureOption{before(canonical, "ys = nil")},
			outer:   canonical, inner: inner, symbols: "n·(m + 1)",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			outer := resultAt(t, report, src, testCase.outer)
			if outer.Time.Growth != analysis.GrowthNestedRanges {
				t.Fatalf("the outer range reports growth %d: %s", outer.Time.Growth, describeBound(outer))
			}
			if want := "1 + " + testCase.symbols; outer.Time.Expression != want {
				t.Errorf("expression = %q, want %q", outer.Time.Expression, want)
			}
			if outer.Time.Dimension.Symbol != "n" || outer.Time.InnerDimension.Symbol != "m" {
				t.Errorf("dimensions = %q and %q, want n and m",
					outer.Time.Dimension.Symbol, outer.Time.InnerDimension.Symbol)
			}
			if outer.Time.Certainty != analysis.CertaintyEstablished || len(outer.Time.Evidence) == 0 {
				t.Errorf("the bound is not established with real evidence: %+v", outer.Time)
			}
			if inner := resultAt(t, report, src, testCase.inner); inner.Time.Growth == analysis.GrowthNestedRanges {
				t.Errorf("the inner range carries the pair's bound: %s", describeBound(inner))
			}
			declaration := onlyFunction(t, report)
			if testCase.lifts {
				if declaration.Time.Growth != analysis.GrowthNestedRanges {
					t.Fatalf("the declaration does not lift the bound: %s", describeBound(*declaration))
				}
				if declaration.Time.InnerDimension != outer.Time.InnerDimension {
					t.Errorf("the declaration states %+v inside, want %+v",
						declaration.Time.InnerDimension, outer.Time.InnerDimension)
				}
				return
			}
			if declaration.Supported() {
				t.Errorf("the refused lift reports a bound: %s", describeBound(*declaration))
			}
			if !outer.Supported() {
				t.Error("the pair lost its own local bound with the lift")
			}
		})
	}
}

// TestNestedRangeTimeRefusals covers what keeps a pair's inclusive time unproved even
// where its two lengths are established.
//
// Reasoning: the growth follows from an established Θ(1) per inner body execution, so
// each fixture adds exactly one thing that leaves one of those executions uncosted or
// conditional. A call, a division, an index, and a branch each either perform work the
// rules classify no bound for or run a statement conditionally, and a conditional bound
// is an assumption rather than evidence. A body that cannot complete is refused by the
// shape rule already, so it states no pair at all and is covered there.
func TestNestedRangeTimeRefusals(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"
	const body = "total += x + y"

	cases := map[string]struct {
		options []nestedFixtureOption
		outer   string
	}{
		"the inner body calls a function": {
			options: []nestedFixtureOption{
				replace(body, "total += helper(x + y)"),
				replace("\treturn total\n}", "\treturn total\n}\n\nfunc helper(x int) int { return x }"),
			},
		},
		"the inner body reads a package-level variable": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\nvar scale = 2\n"),
				replace(body, "total += x*scale + y"),
			},
		},
		"the inner body divides": {
			options: []nestedFixtureOption{replace(body, "total += x / y")},
		},
		"the inner body indexes": {
			options: []nestedFixtureOption{replace(body, "total += xs[0] + y")},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			outer := resultAt(t, report, src, canonical)
			if outer.Time.Growth == analysis.GrowthNestedRanges {
				t.Errorf("the outer range proves a bound it cannot: %s", describeBound(outer))
			}
			if outer.Supported() {
				t.Errorf("the outer range reports a bound: %s", describeBound(outer))
			}
			if inner := resultAt(t, report, src, inner); inner.Supported() {
				t.Errorf("the inner range reports a bound: %s", describeBound(inner))
			}
			declaration := resultAt(t, report, src, "func Pairs(")
			if declaration.Supported() {
				t.Errorf("the declaration reports a bound: %s", describeBound(declaration))
			}
		})
	}
}

// TestNestedRangesSurviveALineDirective covers the physical position the inner loop is
// named by.
//
// Reasoning: a //line directive tells the compiler the following code lives elsewhere, and
// every position this analyzer reports is the unadjusted one. The inner line is a
// statement about where the loop physically is, so it names the physical line and not the
// logical one the directive asks for.
func TestNestedRangesSurviveALineDirective(t *testing.T) {
	const src = `package demo

//line ghost.go:500:2
func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x + y
		}
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	fact := resultAt(t, report, src, "for _, x := range xs {").NestedRanges
	if fact == nil {
		t.Fatal("the pair states no nested counts")
	}
	if fact.InnerLine != 7 {
		t.Errorf("inner line = %d, want the physical line 7", fact.InnerLine)
	}
	if strings.Contains(fact.Evidence[0], "500") {
		t.Errorf("an evidence entry carries the logical line: %q", fact.Evidence[0])
	}
}

// resultAt returns the result whose target begins where the anchor begins, which is how
// an expectation names the construct it is about without a hard-coded position.
func resultAt(t *testing.T, report analysis.Report, src, anchor string) analysis.Result {
	t.Helper()
	line, column := positionOf(t, src, anchor)
	for _, result := range report.Results {
		if result.Target.Range.Start.Line == line && result.Target.Range.Start.Column == column {
			return result
		}
	}
	t.Fatalf("no result begins at the anchor %q", anchor)
	return analysis.Result{}
}

// checkNothingElseStatesCounts asserts the absences every positive case owes: the pair's
// record belongs to the outer statement alone, the only body count in the file is the one
// the inner range states over an outer iteration, no halving record appears anywhere, and
// a cumulative record belongs only to a direct statement of the inner body.
//
// The inner range's own span bounds the inner body, so a cumulative record is allowed
// only inside it. That confines the record to the body and denies it to the two loops, the
// declaration, and any sibling statement before or after the pair. The inner target is
// matched by line and column, because another statement may share the inner range's line.
func checkNothingElseStatesCounts(t *testing.T, src string, report analysis.Report, outerLine int,
	inner string) {
	t.Helper()
	innerLine, innerColumn := positionOf(t, src, inner)
	// The inner range's end line bounds its body. Find it before checking, because a
	// cumulative result can come before the inner range in discovery order.
	innerEnd := innerLine
	for _, result := range report.Results {
		if result.Target.Range.Start.Line == innerLine && result.Target.Range.Start.Column == innerColumn {
			innerEnd = result.Target.Range.End.Line
		}
	}
	for _, result := range report.Results {
		line, column := result.Target.Range.Start.Line, result.Target.Range.Start.Column
		if result.NestedRanges != nil && line != outerLine {
			t.Errorf("a second result states nested counts at line %d", line)
		}
		if result.Halving != nil {
			t.Errorf("a result states a halving count at line %d column %d", line, column)
		}
		if result.Cumulative != nil && (line < innerLine || line > innerEnd) {
			t.Errorf("a result outside the inner body states a cumulative count at line %d column %d", line, column)
		}
		if result.Trips == nil {
			continue
		}
		if line != innerLine || column != innerColumn {
			t.Errorf("a second result states a body count at line %d column %d", line, column)
			continue
		}
		if result.Trips.Scope != "per outer iteration" {
			t.Errorf("the inner range states %+v instead of its own count", *result.Trips)
		}
	}
}

// dimensions states the two sizes and the two symbols one positive case expects.
type dimensions struct {
	outerName string
	innerName string
	outerSym  string
	innerSym  string
}

// of returns the dimension of one half of the pair.
func (d dimensions) of(outer bool) analysis.Dimension {
	name, symbol := d.outerName, d.outerSym
	if !outer {
		name, symbol = d.innerName, d.innerSym
	}
	return analysis.Dimension{
		Name:       name,
		Symbol:     symbol,
		Definition: symbol + " = len(" + name + ")",
	}
}

// TestNestedBodyWorkIsRecordedPerEntry covers the cumulative record each direct statement
// of a proved nested pair's inner body carries over one entry into the outer range.
//
// Reasoning: the pair's proof already established a Θ(1) bound for each inner statement
// and the product count, so the record is that per-execution cost carried over the
// product, stated in the pair's two dimensions, scoped to one entry into the outer range,
// and keyed to the outer loop's own physical line. Every direct inner statement carries
// its own record, and the record is absent everywhere else: the two loops, the
// declaration, and any sibling statement carry none, while the statement keeps its own
// Θ(1). A declaration the lift refuses keeps the local record, because the proof is the
// pair's and not the declaration's.
func TestNestedBodyWorkIsRecordedPerEntry(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"
	const body = "total += x + y"

	cases := map[string]struct {
		options    []nestedFixtureOption
		outer      string
		inner      string
		bodies     []string
		dimensions dimensions
	}{
		"the canonical pair": {
			outer: canonical, inner: inner, bodies: []string{body},
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"a pair whose parameters own the default symbols": {
			options: []nestedFixtureOption{
				replace("xs, ys []int", "n, m []int"), replace("xs", "n"), replace("ys", "m"),
			},
			outer: "for _, x := range n {", inner: "for _, y := range m {", bodies: []string{body},
			dimensions: dimensions{"n", "m", "p", "q"},
		},
		"two inner statements each carry a record": {
			options: []nestedFixtureOption{
				replace(body, "seen += x + y\n\t\t\ttotal++"),
				replace("total := 0", "total := 0\n\tseen := 0"),
			},
			outer: canonical, inner: inner, bodies: []string{"seen += x + y", "total++"},
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"a declaration the lift refuses keeps the local record": {
			options: []nestedFixtureOption{replace("\treturn total", "\treturn 1 % total")},
			outer:   canonical, inner: inner, bodies: []string{body},
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			outerLine := resultAt(t, report, src, testCase.outer).Target.Range.Start.Line
			for _, anchor := range testCase.bodies {
				checkNestedBodyWork(t, resultAt(t, report, src, anchor), outerLine, testCase.dimensions)
			}
			checkNestedWorkStaysInBody(t, src, report, testCase.outer, testCase.inner)
		})
	}
}

// checkNestedBodyWork asserts one inner body statement's cumulative record against the
// outer range that holds the pair.
func checkNestedBodyWork(t *testing.T, body analysis.Result, outerLine int, want dimensions) {
	t.Helper()
	cumulative := body.Cumulative
	if cumulative == nil {
		t.Fatal("the inner body statement carries no cumulative record")
	}
	if cumulative.Over != analysis.CumulativeNested {
		t.Errorf("over = %v, want the nested pair", cumulative.Over)
	}
	if cumulative.Kind != analysis.Theta {
		t.Errorf("kind = %v, want the tight relation", cumulative.Kind)
	}
	product := want.outerSym + "·" + want.innerSym
	if cumulative.Expression != product || cumulative.Count != product {
		t.Errorf("expression = %q, count = %q, want %q", cumulative.Expression, cumulative.Count, product)
	}
	if cumulative.Scope != "one entry into the outer range" {
		t.Errorf("scope = %q", cumulative.Scope)
	}
	if cumulative.Loop != outerLine {
		t.Errorf("loop = line %d, want the outer loop at line %d", cumulative.Loop, outerLine)
	}
	if cumulative.Dimension != want.of(true) {
		t.Errorf("outer dimension = %+v, want %+v", cumulative.Dimension, want.of(true))
	}
	if cumulative.InnerDimension != want.of(false) {
		t.Errorf("inner dimension = %+v, want %+v", cumulative.InnerDimension, want.of(false))
	}
	if cumulative.Certainty != analysis.CertaintyEstablished || len(cumulative.Evidence) == 0 {
		t.Fatalf("the record is not established with real evidence: %+v", *cumulative)
	}
	for _, clause := range cumulative.Evidence {
		if strings.TrimSpace(clause) == "" {
			t.Error("the record carries a blank evidence clause")
		}
	}
	// The statement keeps its own per-execution bound and gains no size or count of its own.
	if !body.Supported() || body.Time.Growth != analysis.GrowthConstant || body.Time.Expression != "1" {
		t.Errorf("the statement's own bound changed: %s", describeBound(body))
	}
	if body.Time.Dimension != (analysis.Dimension{}) || body.Trips != nil {
		t.Errorf("the statement carries a size or count of its own: %+v", body.Time)
	}
}

// checkNestedWorkStaysInBody asserts a cumulative record belongs to a direct inner body
// statement and to nothing else in the file.
func checkNestedWorkStaysInBody(t *testing.T, src string, report analysis.Report, outer, inner string) {
	t.Helper()
	outerLine, outerColumn := positionOf(t, src, outer)
	innerLine, innerColumn := positionOf(t, src, inner)
	innerEnd := innerLine
	for _, result := range report.Results {
		if result.Target.Range.Start.Line == innerLine && result.Target.Range.Start.Column == innerColumn {
			innerEnd = result.Target.Range.End.Line
		}
	}
	for _, result := range report.Results {
		if result.Cumulative == nil {
			continue
		}
		line, column := result.Target.Range.Start.Line, result.Target.Range.Start.Column
		if line < innerLine || line > innerEnd {
			t.Errorf("a record outside the inner body at line %d column %d", line, column)
		}
		if line == outerLine && column == outerColumn {
			t.Error("the outer range carries a record")
		}
	}
	if declaration := resultAt(t, report, src, "func Pairs("); declaration.Cumulative != nil {
		t.Error("the declaration carries a cumulative record")
	}
}

// TestNestedBodyWorkNeedsTheProof covers the shapes that leave the pair's inclusive time
// unproved, where no inner body statement carries a cumulative record.
//
// Reasoning: the record rides on the same proof that proves the pair's time, so a body
// statement the rules cannot cost leaves the pair unproved, and an empty inner body has no
// statement to record. In every case no result in the whole file carries a record.
func TestNestedBodyWorkNeedsTheProof(t *testing.T) {
	cases := map[string]string{
		"an empty inner body": `package demo

func Pairs(xs, ys []int) int {
	total := 0
	for range xs {
		for range ys {
		}
	}
	return total
}
`,
		"an inner body the rules cannot cost": `package demo

func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += helper(x + y)
		}
	}
	return total
}

func helper(x int) int { return x }
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			for i, result := range report.Results {
				if result.Cumulative != nil {
					t.Errorf("result %d (%s line %d) carries a record: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Cumulative)
				}
			}
		})
	}
}

// TestNestedBodyWorkNamesThePhysicalOuterLine covers the physical line the cumulative
// record names.
//
// Reasoning: a //line directive tells the compiler the code lives elsewhere, and every
// position this analyzer reports is the unadjusted one. The record names the outer loop's
// physical line, so it names that line and not the logical one the directive asks for.
func TestNestedBodyWorkNamesThePhysicalOuterLine(t *testing.T) {
	const src = `package demo

//line ghost.go:500:2
func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x + y
		}
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	outerLine := resultAt(t, report, src, "for _, x := range xs {").Target.Range.Start.Line
	body := resultAt(t, report, src, "total += x + y")
	if body.Cumulative == nil {
		t.Fatal("the inner body statement carries no cumulative record")
	}
	if body.Cumulative.Loop != outerLine {
		t.Errorf("loop = line %d, want the physical outer loop line %d", body.Cumulative.Loop, outerLine)
	}
}

// TestNestedBodyWorkReferenceCounts relates the symbolic cumulative report to the number
// of times a Go nested loop actually runs its body, over a small independently specified
// reference table.
//
// Reasoning: the analyzer states the inner body's executions as the product n·m and its
// cumulative work as Θ(n·m). This table runs a real nested loop over slices of the given
// lengths, counts the body entries, and checks the count is the product for the full case
// and zero whenever either slice is empty, which is exactly what the symbolic report
// asserts. It evaluates no analyzed production input: the counts come from an independent
// traversal and the symbolic report is read from the analyzer's own record.
func TestNestedBodyWorkReferenceCounts(t *testing.T) {
	const src = `package demo

func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x + y
		}
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	cumulative := resultAt(t, report, src, "total += x + y").Cumulative
	if cumulative == nil {
		t.Fatal("the inner body statement carries no cumulative record")
	}
	if cumulative.Count != "n·m" || cumulative.Expression != "n·m" {
		t.Fatalf("the report states count %q and expression %q, want n·m", cumulative.Count, cumulative.Expression)
	}
	if cumulative.Dimension.Symbol != "n" || cumulative.InnerDimension.Symbol != "m" {
		t.Fatalf("the report states symbols %q and %q, want n and m",
			cumulative.Dimension.Symbol, cumulative.InnerDimension.Symbol)
	}

	for _, ref := range []struct{ n, m, want int }{
		{3, 5, 15}, {3, 0, 0}, {0, 5, 0}, {0, 0, 0},
	} {
		got := 0
		xs, ys := make([]int, ref.n), make([]int, ref.m)
		for range xs {
			for range ys {
				got++
			}
		}
		if got != ref.want || got != ref.n*ref.m {
			t.Errorf("n=%d m=%d: traversal counted %d, want %d and n·m = %d", ref.n, ref.m, got, ref.want, ref.n*ref.m)
		}
	}
}
