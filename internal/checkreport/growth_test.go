package checkreport_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// The growth trial reads one declaration pair out of two reports. Every report
// here is aggregated by the budget evaluator and decoded back, so the trial is
// never handed a document it would have to reject.
//
// Every source here is parsed and never compiled or run, so these fixtures are
// synthetic: they supply a signature and a bound constructed independently of one
// another, and nothing here establishes that an analyzed body earned that bound.
// The live tests under cmd/gobigo are what pair a real report with the source its
// check read. What this package reads is only the formals a declaration states and
// the bound its entry carries.

const growthFile = "a.go"

// growthEvidence names one rule behind each test bound.
var growthEvidence = []string{"the declaration performs the work its bound states"}

// growthConstantBound is the established Θ(1) a declaration that grows with no
// input carries.
func growthConstantBound() analysis.Bound {
	return analysis.Bound{
		Kind: analysis.Theta, Growth: analysis.GrowthConstant, Expression: "1",
		Certainty: analysis.CertaintyEstablished, Evidence: growthEvidence,
	}
}

// growthSliceLength states the length of a slice over its own parameter.
func growthSliceLength(parameter string) analysis.Dimension {
	return analysis.Dimension{Name: parameter, Symbol: "n", Definition: "n = len(" + parameter + ")"}
}

// growthLinearBound is the established Θ(1 + n) one traversal of a slice states.
func growthLinearBound(parameter string) analysis.Bound {
	size := growthSliceLength(parameter)
	return analysis.Bound{
		Kind: analysis.Theta, Growth: analysis.GrowthLinear,
		Expression: "1 + " + size.Symbol, Dimension: size,
		Certainty: analysis.CertaintyEstablished, Evidence: growthEvidence,
	}
}

// growthIntegerBound is the established Θ(1 + N) a traversal of a nonnegative
// integer limit states.
func growthIntegerBound(parameter string) analysis.Bound {
	size := analysis.Dimension{
		Name: parameter, Symbol: "N", Definition: "N = max(0, " + parameter + ")",
	}
	return analysis.Bound{
		Kind: analysis.Theta, Growth: analysis.GrowthLinear,
		Expression: "1 + " + size.Symbol, Dimension: size,
		Certainty: analysis.CertaintyEstablished, Evidence: growthEvidence,
	}
}

// growthStringBound is the established Θ(1 + n) a traversal over a string's
// validated byte length states, with the first symbol the analyzer's string rules
// pick for the parameter's name.
func growthStringBound(parameter string) analysis.Bound {
	first, _ := analysis.StringByteSymbols(parameter)
	return growthStringBoundWith(parameter, first)
}

// growthStringBoundWith states the same byte-length bound with the caller's
// symbol, for the renamed and colliding dimension cases.
func growthStringBoundWith(parameter, symbol string) analysis.Bound {
	size := analysis.Dimension{
		Name: parameter, Symbol: symbol,
		Definition: symbol + " = len(" + parameter + ") in bytes",
	}
	return analysis.Bound{
		Kind: analysis.Theta, Growth: analysis.GrowthLinear,
		Expression: "1 + " + size.Symbol, Dimension: size,
		Certainty: analysis.CertaintyEstablished, Evidence: growthEvidence,
	}
}

// growthLogarithmicBound is the established Θ(1 + log₂ N) a halving loop states.
func growthLogarithmicBound(parameter string) analysis.Bound {
	size := analysis.Dimension{
		Name: parameter, Symbol: "N", Definition: "N = max(1, " + parameter + ")",
	}
	return analysis.Bound{
		Kind: analysis.Theta, Growth: analysis.GrowthLogarithmic,
		Expression: "1 + log₂ " + size.Symbol, Dimension: size,
		Certainty: analysis.CertaintyEstablished, Evidence: growthEvidence,
	}
}

// growthNestedBound is the established product one traversal of one slice inside
// a traversal of another states.
func growthNestedBound(outer, inner string) analysis.Bound {
	return growthTwoSized(analysis.GrowthNestedRanges, analysis.NestedExpression("n", "m"), outer, inner)
}

// growthSequentialBound is the established sum two independent traversals state.
func growthSequentialBound(outer, inner string) analysis.Bound {
	return growthTwoSized(analysis.GrowthSequentialRanges, analysis.SequentialExpression("n", "m"), outer, inner)
}

func growthTwoSized(growth analysis.Growth, expression, outer, inner string) analysis.Bound {
	return analysis.Bound{
		Kind: analysis.Theta, Growth: growth, Expression: expression,
		Dimension:      growthSliceLength(outer),
		InnerDimension: analysis.Dimension{Name: inner, Symbol: "m", Definition: "m = len(" + inner + ")"},
		Certainty:      analysis.CertaintyEstablished, Evidence: growthEvidence,
	}
}

// growthConditionalBound is a supported bound that rests on an assumption, which
// the trial refuses beside an established one.
func growthConditionalBound(parameter string) analysis.Bound {
	bound := growthLinearBound(parameter)
	bound.Certainty = analysis.CertaintyConditional
	bound.Assumptions = []string{triangularPrecondition}
	return bound
}

// growthReport builds one valid report over the given declarations, in order, and
// proves it decodes before handing it back.
func growthReport(t testing.TB, declarations ...complexityqa.Declaration) checkreport.Report {
	t.Helper()
	return growthReportIn(t, complexityqa.Aggregate(selectedBudget(),
		complexityqa.Budgeted(selectedBudget(), declarations), 0, 0))
}

// growthReportIn projects one summary the caller assembled into a report and
// proves it decodes.
func growthReportIn(t testing.TB, summary complexityqa.Summary) checkreport.Report {
	t.Helper()
	return growthReportInFiles(t, summary, []checkreport.File{{Path: growthFile, Selected: true}})
}

// growthReportInFiles builds one valid report over the given input files and
// proves it decodes.
func growthReportInFiles(t testing.TB, summary complexityqa.Summary, files []checkreport.File) checkreport.Report {
	t.Helper()
	report := checkreport.New(summary, false, files)
	if _, err := checkreport.Decode([]byte(marshal(t, report))); err != nil {
		t.Fatalf("the growth fixture is not a valid report: %v", err)
	}
	return report
}

// growthSource parses one declaration source and pairs it with the entry identity
// its own name gives.
func growthSource(t testing.TB, source string) checkreport.GrowthSide {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), growthFile, "package p\n"+source,
		parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse the fixture source: %v", err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		return checkreport.GrowthSide{
			File: growthFile, Name: "func " + fn.Name.Name, Source: file, Decl: fn,
		}
	}
	t.Fatalf("the fixture source declares no function: %q", source)
	return checkreport.GrowthSide{}
}

// growthPair is one side of a fixture: the report and the source declaring it.
type growthPair struct {
	report checkreport.Report
	side   checkreport.GrowthSide
}

// growthFixture states one side from the bound its report carries and the
// declaration its source declares, so the two cannot drift apart.
func growthFixture(t testing.TB, bound analysis.Bound, source string) growthPair {
	t.Helper()
	side := growthSource(t, source)
	declaration := complexityqa.Declaration{
		File: growthFile, Name: side.Name, Line: 1, Bound: bound,
	}
	return growthPair{report: growthReport(t, declaration), side: side}
}

// The declaration sources the fixtures charge, each stating the parameters its
// bound names.
const (
	growthTwoFormals = "func F(xs, ys []int) int { return 0 }"
	growthOneSlice   = "func F(xs []int) int { return 0 }"
	growthOneCount   = "func F(count int) int { return 0 }"
	growthOneHalf    = "func F(n int) int { return 0 }"
	growthOneString  = "func F(text string) int { return 0 }"
)

// growthReviewed states the reviewer's premise for one pair over the charged
// positions. Equal lengths is the caller's, because it is the one premise that
// decides which classes the stated domain orders.
func growthReviewed(equalLengths bool, positions []int, before, after checkreport.GrowthSide) checkreport.GrowthReview {
	return checkreport.GrowthReview{
		SameTask: true, Completes: true, SameModel: true, FittingArithmetic: true,
		DomainStated: true, EqualLengths: equalLengths,
		Match: checkreport.GrowthMatch{Before: before, After: after, Positions: positions},
	}
}

// score compares one pair under the stated premise.
func score(t testing.TB, equalLengths bool, positions []int, before, after growthPair) checkreport.GrowthComparison {
	t.Helper()
	comparison, err := checkreport.CompareGrowth(before.report, after.report,
		growthReviewed(equalLengths, positions, before.side, after.side))
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	return comparison
}

// wantGrowthDirection fails unless the trial scored exactly the direction named.
func wantGrowthDirection(t *testing.T, comparison checkreport.GrowthComparison, want string) {
	t.Helper()
	if comparison.Direction != want {
		t.Fatalf("direction = %q, want %q (reason %q)", comparison.Direction, want, comparison.Reason)
	}
	if comparison.Reason != "" {
		t.Errorf("a scored direction also carried the reason %q", comparison.Reason)
	}
}

// wantGrowthRefusal fails unless the trial scored nothing and said why.
func wantGrowthRefusal(t *testing.T, comparison checkreport.GrowthComparison, reason string) {
	t.Helper()
	if comparison.Direction != "" {
		t.Fatalf("direction = %q, want none (reason %q)", comparison.Direction, comparison.Reason)
	}
	if comparison.Reason != reason {
		t.Fatalf("reason = %q, want %q", comparison.Reason, reason)
	}
}

// TestCompareGrowthOrdersTheClasses covers one input size on both sides: the
// established constant, linear and logarithmic classes over a slice length and
// over an integer size. Each quantity is compared in its own match, because a
// size means one thing in one comparison and is never borrowed from another.
func TestCompareGrowthOrdersTheClasses(t *testing.T) {
	constant := growthFixture(t, growthConstantBound(), growthOneSlice)
	traversal := growthFixture(t, growthLinearBound("xs"), growthOneSlice)
	limit := growthFixture(t, growthIntegerBound("count"), growthOneCount)
	halving := growthFixture(t, growthLogarithmicBound("n"), growthOneHalf)

	cases := []struct {
		name          string
		before, after growthPair
		want          string
	}{
		{name: "a constant against a traversal", before: constant, after: traversal,
			want: checkreport.GrowthIncreased},
		{name: "a traversal against a constant", before: traversal, after: constant,
			want: checkreport.GrowthReduced},
		{name: "the same traversal twice", before: traversal, after: traversal,
			want: checkreport.GrowthEquivalent},
		// A constant side states no size, but its declaration still states the
		// input it does not grow with, and that input is one type on both sides.
		{name: "a constant against an integer limit",
			before: growthFixture(t, growthConstantBound(), growthOneCount), after: limit,
			want: checkreport.GrowthIncreased},
		{name: "a constant against a halving",
			before: growthFixture(t, growthConstantBound(), growthOneHalf), after: halving,
			want: checkreport.GrowthIncreased},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			wantGrowthDirection(t, score(t, false, []int{0}, testCase.before, testCase.after), testCase.want)
		})
	}
}

// TestCompareGrowthRefusesUnorderedSizes is the abstention the unrestricted
// comparison has to keep. Over independent inputs a product and a sum are not
// ordered, so the same two bounds score nothing until the reviewer states the
// domain that orders them.
func TestCompareGrowthRefusesUnorderedSizes(t *testing.T) {
	product := growthFixture(t, growthNestedBound("xs", "ys"), growthTwoFormals)
	sum := growthFixture(t, growthSequentialBound("xs", "ys"), growthTwoFormals)

	for _, pair := range []struct {
		name          string
		before, after growthPair
		reason        string
	}{
		{name: "a product against a sum", before: product, after: sum,
			reason: "the nested and sequential bounds are not ordered over the stated domain"},
		{name: "a sum against a product", before: sum, after: product,
			reason: "the sequential and nested bounds are not ordered over the stated domain"},
	} {
		t.Run(pair.name, func(t *testing.T) {
			wantGrowthRefusal(t, score(t, false, []int{0, 1}, pair.before, pair.after), pair.reason)
		})
	}
}

// TestCompareGrowthOrdersTwoSizesOverAMatchedDomain is the same pair under the
// domain the reviewer states, which puts the product above the sum. The reversed
// pair and the self comparison are the live pair's controls; what only this fixture
// states is a side that measures one of the two charged positions, which is the
// order of a single traversal.
func TestCompareGrowthOrdersTwoSizesOverAMatchedDomain(t *testing.T) {
	product := growthFixture(t, growthNestedBound("xs", "ys"), growthTwoFormals)
	sum := growthFixture(t, growthSequentialBound("xs", "ys"), growthTwoFormals)
	outer := growthFixture(t, growthLinearBound("xs"), growthTwoFormals)

	cases := []struct {
		name          string
		before, after growthPair
		want          string
	}{
		{name: "a product against a sum", before: product, after: sum,
			want: checkreport.GrowthReduced},
		{name: "a sum read over one traversal", before: sum, after: outer,
			want: checkreport.GrowthEquivalent},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			wantGrowthDirection(t, score(t, true, []int{0, 1}, testCase.before, testCase.after), testCase.want)
		})
	}
}

// TestCompareGrowthRefusesUnboundPositions keeps the binding honest: a charge is
// a position, and the size a bound states has to be the size of the parameter
// actually declared there.
func TestCompareGrowthRefusesUnboundPositions(t *testing.T) {
	product := growthFixture(t, growthNestedBound("xs", "ys"), growthTwoFormals)
	traversal := growthFixture(t, growthLinearBound("xs"), growthTwoFormals)
	// The same charge with the two sizes read the other way round: the newer
	// declaration states one signature and its bound names the other parameter at
	// each position, so the roles are exchanged under unchanged positions.
	exchanged := growthFixture(t, growthNestedBound("ys", "xs"), growthTwoFormals)
	moved := growthFixture(t, growthLinearBound("xs"), "func F(ys, xs []int) int { return 0 }")
	integer := growthFixture(t, growthLinearBound("count"), "func F(count, spare int) int { return 0 }")
	text := growthFixture(t, growthLinearBound("xs"), "func F(xs []string) int { return 0 }")
	gained := growthFixture(t, growthLinearBound("xs"), "func F(xs, ys []int, spare int) int { return 0 }")
	reordered := growthFixture(t, growthLinearBound("xs"), "func F(xs []int, spare []byte) int { return 0 }")
	// A type this trial does not read at a position the match never charges: both
	// sides state the same unsupported second parameter, so the two types agree and
	// only the reading of that parameter refuses.
	pointer := growthFixture(t, growthLinearBound("xs"), "func F(xs []int, spare *int) int { return 0 }")

	cases := []struct {
		name          string
		before, after growthPair
		positions     []int
		reason        string
	}{
		{name: "a size no charged position covers", before: product, after: product, positions: []int{0},
			reason: "the before bound states 2 size(s) the match charges no input for"},
		{name: "the two roles exchanged", before: product, after: exchanged, positions: []int{0, 1},
			reason: `the after bound states the size "ys" where position 0 is the parameter "xs"`},
		{name: "a parameter moved to another position", before: traversal, after: moved, positions: []int{0},
			reason: `the after bound states the size "xs" where position 0 is the parameter "ys"`},
		{name: "two inputs of one type", before: traversal, after: integer, positions: []int{0},
			reason: "parameter 0 differs: []int versus int"},
		{name: "a position the declaration has no parameter at", before: traversal, after: traversal,
			positions: []int{2},
			reason:    "the before declaration states 2 parameter(s), so position 2 names none"},
		{name: "a parameter type this trial does not read", before: text, after: traversal, positions: []int{0},
			reason: "the before declaration states a parameter type at position 0 this trial does not read"},
		{name: "an unsupported parameter the charge never reaches", before: pointer, after: pointer,
			positions: []int{0},
			reason:    "the before declaration states a parameter type at position 1 this trial does not read"},
		// A charge at a position both sides declare is one input each, yet the
		// signatures differ, so the two declarations are not one signature measured
		// twice even though every charged position binds.
		{name: "a declaration that gained a parameter", before: traversal, after: gained, positions: []int{0, 1},
			reason: "the before and after declarations state 2 and 3 parameter(s), so they are not one signature"},
		{name: "a parameter the charge never reaches", before: traversal, after: reordered, positions: []int{0},
			reason: "parameter 1 differs: []int versus []byte"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			wantGrowthRefusal(t, score(t, true, testCase.positions, testCase.before, testCase.after),
				testCase.reason)
		})
	}
}

// TestCompareGrowthScoresStringByteLengths covers the one plain string form the
// trial reads: the constant length read against an indexed byte count and back,
// the self comparison, a dimension under the other permitted symbol and a
// parameter owning the first symbol. Each side states the same validated byte
// length, and the rank comes from the growth class alone, never from prose.
func TestCompareGrowthScoresStringByteLengths(t *testing.T) {
	constant := growthFixture(t, growthConstantBound(), growthOneString)
	traversal := growthFixture(t, growthStringBound("text"), growthOneString)
	renamed := growthFixture(t, growthStringBoundWith("text", "m"), growthOneString)
	colliding := growthFixture(t, growthStringBound("n"), "func F(n string) int { return 0 }")
	// A parameter named string does not shadow its own signature: the parameter
	// name scopes to the body, so the top-level shadow check leaves it alone.
	ownName := growthFixture(t, growthStringBoundWith("string", "n"), "func F(string string) int { return 0 }")

	cases := []struct {
		name          string
		before, after growthPair
		want          string
	}{
		{name: "a length read against a byte count", before: constant, after: traversal,
			want: checkreport.GrowthIncreased},
		{name: "a byte count against a length read", before: traversal, after: constant,
			want: checkreport.GrowthReduced},
		{name: "the same byte count twice", before: traversal, after: traversal,
			want: checkreport.GrowthEquivalent},
		{name: "the other permitted symbol", before: traversal, after: renamed,
			want: checkreport.GrowthEquivalent},
		{name: "a parameter owning the first symbol", before: traversal, after: colliding,
			want: checkreport.GrowthEquivalent},
		{name: "a parameter named string", before: ownName, after: ownName,
			want: checkreport.GrowthEquivalent},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			wantGrowthDirection(t, score(t, false, []int{0}, testCase.before, testCase.after), testCase.want)
		})
	}

	// The string form licenses nothing by itself: one dropped premise stops the
	// direction exactly as it does for a slice pair.
	review := growthReviewed(false, []int{0}, traversal.side, traversal.side)
	review.SameTask = false
	comparison, err := checkreport.CompareGrowth(traversal.report, traversal.report, review)
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	wantGrowthRefusal(t, comparison,
		"the reviewer has not established that the two declarations do the same task")
}

// TestCompareGrowthRefusesStringUnits covers the pairing of unit and parameter
// type in both directions. Each invalid bound is validly encoded and decodes: a
// slice length or an integer unit beside a string, and a byte dimension beside a
// nonstring. Only the typed pairing refuses them. Every pair states one signature
// on both sides, so an earlier signature or type refusal cannot mask the unit
// check under test.
func TestCompareGrowthRefusesStringUnits(t *testing.T) {
	traversal := growthFixture(t, growthStringBound("text"), growthOneString)
	sliceUnit := growthFixture(t, growthLinearBound("text"), growthOneString)
	integerUnit := growthFixture(t, growthIntegerBound("text"), growthOneString)
	// The byte dimension beside a nonstring pairs with a slice side, not the
	// string traversal, whose differing type would refuse first.
	sliceSide := growthFixture(t, growthLinearBound("xs"), growthOneSlice)
	byteOnSlice := growthFixture(t, growthStringBound("xs"), growthOneSlice)

	cases := []struct {
		name          string
		before, after growthPair
		reason        string
	}{
		{name: "a slice length beside a string, newer", before: traversal, after: sliceUnit,
			reason: `the after bound pairs the string parameter "text" with the size "n = len(text)", which is not its validated byte length`},
		{name: "a slice length beside a string, older", before: sliceUnit, after: traversal,
			reason: `the before bound pairs the string parameter "text" with the size "n = len(text)", which is not its validated byte length`},
		{name: "an integer unit beside a string, newer", before: traversal, after: integerUnit,
			reason: `the after bound pairs the string parameter "text" with the size "N = max(0, text)", which is not its validated byte length`},
		{name: "an integer unit beside a string, older", before: integerUnit, after: traversal,
			reason: `the before bound pairs the string parameter "text" with the size "N = max(0, text)", which is not its validated byte length`},
		{name: "a byte length beside a slice, newer", before: sliceSide, after: byteOnSlice,
			reason: `the after bound states the byte length "n = len(xs) in bytes" over the nonstring parameter "xs", which this trial does not read`},
		{name: "a byte length beside a slice, older", before: byteOnSlice, after: sliceSide,
			reason: `the before bound states the byte length "n = len(xs) in bytes" over the nonstring parameter "xs", which this trial does not read`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			wantGrowthRefusal(t, score(t, false, []int{0}, testCase.before, testCase.after), testCase.reason)
		})
	}
}

// TestCompareGrowthRefusesUnitsOfAnotherType covers the pairing of a bound's unit
// with the parameter type its own charged position declares. Each invalid unit is
// validly encoded and decodes: an integer unit over a slice, a slice length over
// an integer, a clamped logarithmic unit over a slice, an integer unit over a
// byte slice, a product length over a second, integer formal, and a sequential
// length over a first, integer formal. Each stands beside a constant control
// whose declaration states the same signature, so an earlier signature or type
// refusal cannot mask the unit check under test. The old comparison scored an
// increase from constant to the mismatched bound and a reduction in reverse,
// except that it already abstained for an independent two-size bound. In that
// case the unit refusal must precede the domain refusal. Both EqualLengths
// values and both sides are covered, because the refusal is the unit's and not
// the domain's.
func TestCompareGrowthRefusesUnitsOfAnotherType(t *testing.T) {
	cases := []struct {
		name      string
		source    string
		bound     analysis.Bound
		positions []int
		reason    string
	}{
		{name: "an integer unit over a slice", source: growthOneSlice,
			bound: growthIntegerBound("xs"), positions: []int{0},
			reason: `pairs the slice parameter "xs" with the size "N = max(0, xs)", which is not its slice length`},
		{name: "a slice length over an integer", source: growthOneCount,
			bound: growthLinearBound("count"), positions: []int{0},
			reason: `pairs the integer parameter "count" with the size "n = len(count)", which is not a nonnegative or clamped integer unit`},
		{name: "a clamped unit over a slice", source: growthOneSlice,
			bound: growthLogarithmicBound("xs"), positions: []int{0},
			reason: `pairs the slice parameter "xs" with the size "N = max(1, xs)", which is not its slice length`},
		{name: "an integer unit over a byte slice", source: "func F(data []byte) int { return 0 }",
			bound: growthIntegerBound("data"), positions: []int{0},
			reason: `pairs the slice parameter "data" with the size "N = max(0, data)", which is not its slice length`},
		{name: "a product length over an integer formal", source: "func F(xs []int, ys int) int { return 0 }",
			bound: growthNestedBound("xs", "ys"), positions: []int{0, 1},
			reason: `pairs the integer parameter "ys" with the size "m = len(ys)", which is not a nonnegative or clamped integer unit`},
		{name: "a sequential length over a first, integer formal", source: "func F(xs int, ys []int) int { return 0 }",
			bound: growthSequentialBound("xs", "ys"), positions: []int{0, 1},
			reason: `pairs the integer parameter "xs" with the size "n = len(xs)", which is not a nonnegative or clamped integer unit`},
	}
	for _, testCase := range cases {
		constant := growthFixture(t, growthConstantBound(), testCase.source)
		invalid := growthFixture(t, testCase.bound, testCase.source)
		for _, equalLengths := range []bool{false, true} {
			for _, newer := range []bool{true, false} {
				side := "after"
				before, after := constant, invalid
				if !newer {
					side = "before"
					before, after = invalid, constant
				}
				t.Run(testCase.name+fmt.Sprintf(", equal lengths %t, %s unit", equalLengths, side),
					func(t *testing.T) {
						wantGrowthRefusal(t, score(t, equalLengths, testCase.positions, before, after),
							"the "+side+" bound "+testCase.reason)
					})
			}
		}
	}

	// The legal pairings beside the refusals still score: a slice length over a
	// []byte parameter is the one unit that type carries, and the pair is one
	// signature measured twice. The legal integer and slice scores are the
	// controls in TestCompareGrowthOrdersTheClasses.
	byteTraversal := growthFixture(t, growthLinearBound("data"), "func F(data []byte) int { return 0 }")
	wantGrowthDirection(t, score(t, false, []int{0}, byteTraversal, byteTraversal),
		checkreport.GrowthEquivalent)
}

// TestCompareGrowthRefusesStringScope covers the single-string scope: the string
// is read only as the one parameter at position 0, so a string beside another
// parameter, spelled as an alias or as a []string, and a top-level declaration of
// string beside a string comparison are each refused. A file declaring string
// beside a comparison that reads no string settles nothing this trial reads, so
// it withdraws no prior slice comparison, and a string bound resting on an
// assumption abstains like every conditional bound.
func TestCompareGrowthRefusesStringScope(t *testing.T) {
	traversal := growthFixture(t, growthStringBound("text"), growthOneString)
	sliceTraversal := growthFixture(t, growthLinearBound("xs"), growthOneSlice)
	alias := growthFixture(t, growthStringBound("text"),
		"type mystring = string\n\nfunc F(text mystring) int { return 0 }")
	stringSlice := growthFixture(t, growthLinearBound("xs"), "func F(xs []string) int { return 0 }")
	mixed := growthFixture(t, growthStringBound("text"),
		"func F(text string, spare int) int { return 0 }")
	neighbor := growthFixture(t, growthStringBound("text"), "func F(n int, text string) int { return 0 }")
	shadowPair := growthFixture(t, growthStringBound("text"),
		"type string = []byte\n\nfunc F(text string) int { return 0 }")
	unrelated := growthFixture(t, growthLinearBound("xs"),
		"type string = []byte\n\nfunc F(xs []int) int { return 0 }")
	conditional := growthStringBound("text")
	conditional.Certainty = analysis.CertaintyConditional
	conditional.Assumptions = []string{triangularPrecondition}
	conditionalPair := growthFixture(t, conditional, growthOneString)

	cases := []struct {
		name          string
		before, after growthPair
		reason        string
	}{
		{name: "an aliased string spelling", before: alias, after: traversal,
			reason: "the before declaration states a parameter type at position 0 this trial does not read"},
		{name: "a string slice", before: stringSlice, after: traversal,
			reason: "the before declaration states a parameter type at position 0 this trial does not read"},
		{name: "a string beside another parameter", before: traversal, after: mixed,
			reason: "the after declaration states the string among 2 parameter(s), and this trial reads one " +
				"plain string as the single parameter at position 0"},
		{name: "a string at another position", before: traversal, after: neighbor,
			reason: "the after declaration states the string among 2 parameter(s), and this trial reads one " +
				"plain string as the single parameter at position 0"},
		{name: "a shadowed string spelling", before: shadowPair, after: traversal,
			reason: "the before side's file redeclares a predeclared type name, so its parameter types denote " +
				"nothing this trial reads"},
		{name: "a conditional string bound", before: traversal, after: conditionalPair,
			reason: "the after bound for a.go: func F rests on assumptions"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			wantGrowthRefusal(t, score(t, false, []int{0}, testCase.before, testCase.after), testCase.reason)
		})
	}

	// The shadow control: the same string declaration beside a comparison that
	// reads no string withdraws nothing, so the slice pair still scores.
	wantGrowthDirection(t, score(t, false, []int{0}, unrelated, sliceTraversal), checkreport.GrowthEquivalent)
}

// TestCompareGrowthRefusesUnreadableSources covers the forms the trial does not
// read, each beside the supported source the same fixtures score.
func TestCompareGrowthRefusesUnreadableSources(t *testing.T) {
	traversal := growthFixture(t, growthLinearBound("xs"), growthOneSlice)
	renamed := growthFixture(t, growthNestedBound("left", "right"),
		"func F(left, right []int) int { return 0 }")

	// A rename is a rename only by position: the newer declaration states its two
	// parameters under other names and the charge still binds one input each.
	wantGrowthDirection(t, score(t, true, []int{0, 1}, renamed, renamed), checkreport.GrowthEquivalent)

	cases := []struct {
		name   string
		side   func(t testing.TB) checkreport.GrowthSide
		reason string
	}{
		{name: "no source at all",
			side: func(testing.TB) checkreport.GrowthSide {
				return checkreport.GrowthSide{File: growthFile, Name: "func F"}
			},
			reason: "the before side states no source declaration for a.go: func F"},
		// The entry is carried, so the pairing is what fails: the side names one
		// declaration and the source it brings declares another.
		{name: "an entry the source does not declare",
			side: func(t testing.TB) checkreport.GrowthSide {
				side := growthSource(t, "func G(xs []int) int { return 0 }")
				side.Name = "func F"
				return side
			},
			reason: `the before entry names "func F", which the source declares as "func G"`},
		{name: "a declaration parsed from another file",
			side: func(t testing.TB) checkreport.GrowthSide {
				side := growthSource(t, growthOneSlice)
				// The same signature parsed a second time: the name and the formals
				// match, but this declaration is not the one its own file holds.
				side.Decl = growthSource(t, growthOneSlice).Decl
				return side
			},
			reason: "the before declaration was not parsed from the file it is paired with"},
		{name: "a method",
			side: func(t testing.TB) checkreport.GrowthSide {
				return growthSource(t, "func (counter) F(xs []int) int { return 0 }")
			},
			reason: "the before side scores the method func F, which this trial does not read"},
		{name: "a generic declaration",
			side: func(t testing.TB) checkreport.GrowthSide {
				return growthSource(t, "func F[T any](xs []T) int { return 0 }")
			},
			reason: "the before side scores the generic declaration func F, which this trial does not read"},
		{name: "a file that imports",
			side: func(t testing.TB) checkreport.GrowthSide {
				return growthSource(t, "import \"strings\"\n\nfunc F(xs []int) int { return 0 }")
			},
			reason: "the before side's file imports other sources, so its parameter types are not settled here"},
		{name: "a shadowed predeclared spelling",
			side: func(t testing.TB) checkreport.GrowthSide {
				return growthSource(t, "type byte = rune\n\nfunc F(xs []byte) int { return 0 }")
			},
			reason: "the before side's file redeclares a predeclared type name, so its parameter types denote " +
				"nothing this trial reads"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			review := growthReviewed(true, []int{0}, testCase.side(t), traversal.side)
			comparison, err := checkreport.CompareGrowth(traversal.report, traversal.report, review)
			if err != nil {
				t.Fatalf("CompareGrowth: %v", err)
			}
			wantGrowthRefusal(t, comparison, testCase.reason)
		})
	}
}

// TestCompareGrowthRefusesAnUnpairedSignaturelessDeclaration is the
// foreign-source control above stated most sharply: provenance is settled before
// a single formal is read. The after side brings a declaration that is not the
// one its file holds and carries no signature at all, so the trial must refuse it
// for provenance rather than read formals the declaration never stated.
func TestCompareGrowthRefusesAnUnpairedSignaturelessDeclaration(t *testing.T) {
	before := growthFixture(t, growthConstantBound(), growthOneSlice)
	after := before
	after.side.Decl = &ast.FuncDecl{Name: ast.NewIdent("F")}
	wantGrowthRefusal(t, score(t, false, []int{0}, before, after),
		"the after declaration was not parsed from the file it is paired with")
}

// TestCompareGrowthRefusesAWiderReport keeps the pairing to the one file its
// source reads. A local spelling settles a type only where nothing else the check
// saw can hold another declaration of that name, so a report that read a second
// selected file, a file that imports, or a file the analysis could not type leaves
// the source unable to settle what it writes. Each of these is a document the
// decoder accepts, so the refusal is the trial's own and not a validation error.
func TestCompareGrowthRefusesAWiderReport(t *testing.T) {
	traversal := growthFixture(t, growthLinearBound("xs"), growthOneSlice)
	declaration := complexityqa.Declaration{File: growthFile, Name: "func F", Line: 1,
		Bound: growthLinearBound("xs")}
	summary := func(typeGaps int) complexityqa.Summary {
		return complexityqa.Aggregate(selectedBudget(),
			complexityqa.Budgeted(selectedBudget(), []complexityqa.Declaration{declaration}), 0, typeGaps)
	}

	cases := []struct {
		name    string
		files   []checkreport.File
		summary complexityqa.Summary
		side    string
		reason  string
	}{
		// The second file is appended and nothing else in the report is touched.
		{name: "a second selected file", side: "before",
			files:   []checkreport.File{{Path: growthFile, Selected: true}, {Path: "b.go", Selected: true}},
			summary: summary(0),
			reason:  "the before report reads 2 file(s), so the source it pairs does not settle the types its siblings write"},
		{name: "a second selected file", side: "after",
			files:   []checkreport.File{{Path: growthFile, Selected: true}, {Path: "b.go", Selected: true}},
			summary: summary(0),
			reason:  "the after report reads 2 file(s), so the source it pairs does not settle the types its siblings write"},
		{name: "an importing file", side: "before",
			files:   []checkreport.File{{Path: growthFile, Selected: true, Imports: 2}},
			summary: summary(0),
			reason:  "the before report states 2 import(s) in a.go, so its parameter types are not settled here"},
		{name: "a file with a type gap", side: "before",
			files:   []checkreport.File{{Path: growthFile, Selected: true, TypeGap: true}},
			summary: summary(1),
			reason:  "the before report states a type gap in a.go, so its parameter types are not settled here"},
	}
	for _, testCase := range cases {
		t.Run(testCase.side+" "+testCase.name, func(t *testing.T) {
			wider := growthReportInFiles(t, testCase.summary, testCase.files)
			before, after := traversal.report, traversal.report
			if testCase.side == "before" {
				before = wider
			} else {
				after = wider
			}
			comparison, err := checkreport.CompareGrowth(before, after,
				growthReviewed(true, []int{0}, traversal.side, traversal.side))
			if err != nil {
				t.Fatalf("CompareGrowth: %v", err)
			}
			wantGrowthRefusal(t, comparison, testCase.reason)
		})
	}
}

// TestCompareGrowthRefusesAnUnsuitableMatch covers the charge itself: no
// position, a negative one, a repeated one and a declaration nobody named.
func TestCompareGrowthRefusesAnUnsuitableMatch(t *testing.T) {
	traversal := growthFixture(t, growthLinearBound("xs"), growthOneSlice)
	cases := []struct {
		name      string
		positions []int
		rename    func(*checkreport.GrowthMatch)
		reason    string
	}{
		{name: "no position charged", positions: nil,
			reason: "the match charges no input position"},
		{name: "a negative position", positions: []int{-1},
			reason: "the match charges the negative parameter position -1"},
		{name: "a position charged twice", positions: []int{0, 0},
			reason: "two charged inputs claim the parameter position 0"},
		{name: "an unnamed declaration", positions: []int{0},
			rename: func(match *checkreport.GrowthMatch) { match.After.Name = "" },
			reason: "the match does not name one declaration on each side"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			review := growthReviewed(false, testCase.positions, traversal.side, traversal.side)
			if testCase.rename != nil {
				testCase.rename(&review.Match)
			}
			comparison, err := checkreport.CompareGrowth(traversal.report, traversal.report, review)
			if err != nil {
				t.Fatalf("CompareGrowth: %v", err)
			}
			wantGrowthRefusal(t, comparison, testCase.reason)
		})
	}
}

// TestCompareGrowthRefusesMissingPremise keeps each reviewer premise a control of
// its own: dropping one stops the direction and the reason names the premise. The
// pair here is one a direction would otherwise follow, and the two declarations
// are identical in every respect the reports and their sources carry.
func TestCompareGrowthRefusesMissingPremise(t *testing.T) {
	constant := growthFixture(t, growthConstantBound(), growthOneSlice)
	traversal := growthFixture(t, growthLinearBound("xs"), growthOneSlice)

	cases := []struct {
		name   string
		drop   func(*checkreport.GrowthReview)
		reason string
	}{
		{name: "a changed task", drop: func(r *checkreport.GrowthReview) { r.SameTask = false },
			reason: "the reviewer has not established that the two declarations do the same task"},
		{name: "an unsettled completion", drop: func(r *checkreport.GrowthReview) { r.Completes = false },
			reason: "the reviewer has not established that both declarations complete on the inputs compared"},
		{name: "a different cost model", drop: func(r *checkreport.GrowthReview) { r.SameModel = false },
			reason: "the reviewer has not established that both sides were measured under one cost model"},
		{name: "arithmetic that may not fit", drop: func(r *checkreport.GrowthReview) { r.FittingArithmetic = false },
			reason: "the reviewer has not established that every operation succeeds and its arithmetic fits"},
		{name: "no stated domain", drop: func(r *checkreport.GrowthReview) { r.DomainStated = false },
			reason: "the reviewer has not stated the input domain tied to these two sources"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			review := growthReviewed(false, []int{0}, constant.side, traversal.side)
			testCase.drop(&review)
			comparison, err := checkreport.CompareGrowth(constant.report, traversal.report, review)
			if err != nil {
				t.Fatalf("CompareGrowth: %v", err)
			}
			wantGrowthRefusal(t, comparison, testCase.reason)
		})
	}

	// The zero review licenses nothing, which is the whole point of a positive
	// premise: no default approval for two reports that happen to match.
	comparison, err := checkreport.CompareGrowth(constant.report, traversal.report, checkreport.GrowthReview{
		Match: checkreport.GrowthMatch{
			Before: constant.side, After: traversal.side, Positions: []int{0},
		},
	})
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	wantGrowthRefusal(t, comparison,
		"the reviewer has not established that the two declarations do the same task")
}

// TestCompareGrowthRefusesUnusableStanding covers what the shared index already
// decides: an absent key, a repeated one, an exclusion and a partially checked
// declaration each state no whole bound for a declaration.
func TestCompareGrowthRefusesUnusableStanding(t *testing.T) {
	linear := growthFixture(t, growthLinearBound("xs"), growthOneSlice)
	declaration := complexityqa.Declaration{File: growthFile, Name: "func F", Line: 1,
		Bound: growthLinearBound("xs")}
	excluded := growthReport(t, declaration, complexityqa.Declaration{
		File: growthFile, Name: "func G", Line: 5,
		Skip: complexityqa.Skip{Whole: true, Line: 4, Reason: "the work is a debug aid"},
	})
	narrowed := growthReportIn(t, complexityqa.Aggregate(selectedBudget(), complexityqa.Run{
		Findings: []complexityqa.Finding{{
			Declaration: declaration, Verdict: complexityqa.VerdictOver,
			Fact: complexityqa.FactOf(complexityqa.Declaration{Bound: declaration.Bound}),
		}},
		Partial: []complexityqa.Partial{{
			Declaration: complexityqa.Declaration{
				File: growthFile, Name: "func G", Line: 5, Bound: growthConstantBound(),
			},
			Excluded: []complexityqa.Excluded{{Line: 6, Reason: "one statement is a debug aid"}},
			Assessed: []complexityqa.Assessed{{
				Line: 7, Bound: growthLinearBound("xs"), Verdict: complexityqa.VerdictOver,
				Fact: complexityqa.FactOf(complexityqa.Declaration{Bound: growthLinearBound("xs")}),
			}},
		}},
	}, 0, 0))

	review := growthReviewed(false, []int{0}, linear.side, linear.side)
	cases := []struct {
		name          string
		before, after checkreport.Report
		review        checkreport.GrowthReview
		reason        string
	}{
		{name: "an absent older declaration", before: growthReport(t), after: linear.report,
			review: review, reason: "the before report carries no entry for a.go: func F"},
		{name: "an absent newer declaration", before: linear.report, after: growthReport(t),
			review: review, reason: "the after report carries no entry for a.go: func F"},
		{name: "a repeated name", before: growthReport(t, declaration, declaration), after: linear.report,
			review: review, reason: "the before report states a.go: func F more than once"},
		{name: "an excluded declaration", before: linear.report, after: excluded,
			review: growthReviewedExcluding("func G", linear.side),
			reason: "the after report excludes a.go: func G by directive, so no bound is evaluated"},
		{name: "a partially checked declaration", before: linear.report, after: narrowed,
			review: growthReviewedExcluding("func G", linear.side),
			reason: "the after report checks a.go: func G statement by statement, so no whole bound is stated"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			comparison, err := checkreport.CompareGrowth(testCase.before, testCase.after, testCase.review)
			if err != nil {
				t.Fatalf("CompareGrowth: %v", err)
			}
			if comparison.Direction != "" {
				t.Errorf("direction = %q, want none (reason %q)", comparison.Direction, comparison.Reason)
			}
			if !strings.Contains(comparison.Reason, testCase.reason) {
				t.Errorf("reason = %q, want it to contain %q", comparison.Reason, testCase.reason)
			}
		})
	}
}

// growthReviewedExcluding is growthReviewed with the newer side named as one
// other declaration, so an exclusion or a narrowing can be read off either side.
func growthReviewedExcluding(name string, side checkreport.GrowthSide) checkreport.GrowthReview {
	review := growthReviewed(false, []int{0}, side, side)
	review.Match.After = checkreport.GrowthSide{File: growthFile, Name: name,
		Source: side.Source, Decl: side.Decl}
	return review
}

// TestCompareGrowthRefusesConditionalBound keeps the certainty control: the same
// traversal proved conditionally states no established tight bound, so it scores
// nothing beside an established one, on whichever side it stands.
func TestCompareGrowthRefusesConditionalBound(t *testing.T) {
	established := growthFixture(t, growthLinearBound("xs"), growthOneSlice)
	conditional := growthFixture(t, growthConditionalBound("xs"), growthOneSlice)

	for _, pair := range []struct {
		name          string
		before, after growthPair
		side          string
	}{
		{name: "a conditional newer bound", before: established, after: conditional, side: "after"},
		{name: "a conditional older bound", before: conditional, after: established, side: "before"},
	} {
		t.Run(pair.name, func(t *testing.T) {
			wantGrowthRefusal(t, score(t, false, []int{0}, pair.before, pair.after),
				"the "+pair.side+" bound for a.go: func F rests on assumptions")
		})
	}
}

// TestCompareGrowthRefusesASignedSize keeps the domain control the clamped classes
// rest on. A clamped count such as N = max(1, n) and a signed magnitude such as
// N = 1 + abs(n) state one size only over a nonnegative n: over an integer that
// may go negative the clamped count stays flat while the magnitude grows, so the
// two are not ordered over one domain and the trial reads neither as the other.
func TestCompareGrowthRefusesASignedSize(t *testing.T) {
	halving := growthFixture(t, growthLogarithmicBound("n"), growthOneHalf)
	clamped := growthLogarithmicBound("n")
	signed := clamped
	signed.Dimension.Definition = "N = 1 + abs(n)"
	magnitude := growthFixture(t, signed, growthOneHalf)

	for _, pair := range []struct {
		name          string
		before, after growthPair
		side          string
	}{
		{name: "a signed newer size", before: halving, after: magnitude, side: "after"},
		{name: "a signed older size", before: magnitude, after: halving, side: "before"},
	} {
		t.Run(pair.name, func(t *testing.T) {
			wantGrowthRefusal(t, score(t, false, []int{0}, pair.before, pair.after),
				"the "+pair.side+" bound for a.go: func F states the signed magnitude \"N = 1 + abs(n)\", "+
					"which this trial does not read")
		})
	}

	// A clamped size on both sides is the supported pair, which the recognition
	// above leaves alone.
	wantGrowthDirection(t, score(t, false, []int{0}, halving, growthFixture(t, clamped, growthOneHalf)),
		checkreport.GrowthEquivalent)
}

// TestCompareGrowthRefusesAnInvalidReport keeps the one distinction this makes at
// the error level: a document that is not a valid report is an error, and a
// document that is one but scores nothing is a reasoned result.
func TestCompareGrowthRefusesAnInvalidReport(t *testing.T) {
	linear := growthFixture(t, growthLinearBound("xs"), growthOneSlice)
	broken := linear.report
	broken.Counts.Evaluated++

	// A finding may carry only a Θ relation, so the relation of a cumulative
	// annotation is a document this package reads no further than its decoder. The
	// findings are cloned first, so the fixture the sound documents share keeps its
	// own slice and the two controls cannot mask each other.
	annotation := linear.report
	annotation.Findings = slices.Clone(linear.report.Findings)
	annotation.Findings[0].Time.Kind = "o"

	cases := []struct {
		name          string
		before, after checkreport.Report
		wantError     string
	}{
		{name: "a broken older report", before: broken, after: linear.report, wantError: "counts.evaluated"},
		{name: "a broken newer report", before: linear.report, after: broken, wantError: "counts.evaluated"},
		{name: "an annotated older report", before: annotation, after: linear.report, wantError: "kind:"},
		{name: "an annotated newer report", before: linear.report, after: annotation, wantError: "kind:"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			comparison, err := checkreport.CompareGrowth(testCase.before, testCase.after,
				growthReviewed(false, []int{0}, linear.side, linear.side))
			if err == nil {
				t.Fatalf("CompareGrowth accepted a document that is not a valid report: %+v", comparison)
			}
			if comparison.Direction != "" || comparison.Reason != "" {
				t.Errorf("an invalid report also stated a result: %+v", comparison)
			}
			if !strings.Contains(err.Error(), testCase.wantError) {
				t.Errorf("error = %q, want it to name %q", err, testCase.wantError)
			}
		})
	}

	// The sound report the same fixture produced still scores, which is what the
	// clones above keep true.
	if comparison, err := checkreport.CompareGrowth(linear.report, linear.report,
		growthReviewed(false, []int{0}, linear.side, linear.side)); err != nil ||
		comparison.Direction != checkreport.GrowthEquivalent {
		t.Errorf("the untouched fixture = %+v, %v, want an equivalent direction", comparison, err)
	}
}
