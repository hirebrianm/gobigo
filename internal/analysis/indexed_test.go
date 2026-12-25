package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The anchors the indexed fixtures are read by. Each names the construct an expectation
// is about, so no expectation carries a hard-coded position.
const (
	indexedOuter = "for i := 0; i < len(a); i++ {"
	indexedInner = "for j := 0; j < len(b); j++ {"
	indexedBody  = "total += a[i] * b[j]"
)

// indexedFixture is the reference pair of indexed loops from section 7.5 of the
// annotation specification, with each case's substitutions applied in order.
func indexedFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Products(a, b []int) int {
	total := 0
	for i := 0; i < len(a); i++ {
		for j := 0; j < len(b); j++ {
			total += a[i] * b[j]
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

// TestIndexedPairStatesItsBoundAndCounts covers the positive half.
//
// Reasoning: the pair states one inclusive bound over two independent lengths, and that
// same bound is proved twice, once per entry into the outer loop and once per invocation
// of the declaration that reaches the pair exactly once. Both are conditional, because
// every length is read through the built-in len and a sibling file may shadow that name,
// and both name exactly one assumption. The five counts belong to the outer statement
// alone and are conditional with it, while the inner statement carries its own Θ(1 + m)
// and no record of its own.
func TestIndexedPairStatesItsBoundAndCounts(t *testing.T) {
	cases := map[string]struct {
		options     []nestedFixtureOption
		outer       string
		inner       string
		dimensions  dimensions
		accumulator string
	}{
		"the reference pair": {
			outer: indexedOuter, inner: indexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		"a pair whose parameters own the default symbols": {
			options: []nestedFixtureOption{
				replace("a, b []int", "n, m []int"), replace("len(a)", "len(n)"),
				replace("len(b)", "len(m)"), replace("a[i]", "n[i]"), replace("b[j]", "m[j]"),
			},
			outer:      "for i := 0; i < len(n); i++ {",
			inner:      "for j := 0; j < len(m); j++ {",
			dimensions: dimensions{"n", "m", "p", "q"},
		},
		"a pair whose posts add one": {
			options: []nestedFixtureOption{
				replace("i++ {", "i += 1 {"), replace("j++ {", "j = 1 + j {"),
			},
			outer:      "for i := 0; i < len(a); i += 1 {",
			inner:      "for j := 0; j < len(b); j = 1 + j {",
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		"a pair with both guards reversed": {
			options: []nestedFixtureOption{
				replace("i < len(a)", "len(a) > i"),
				replace("j < len(b)", "len(b) > j"),
			},
			outer:      "for i := 0; len(a) > i; i++ {",
			inner:      "for j := 0; len(b) > j; j++ {",
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// The accumulator's own prelude is the one spelling this rule adds: a bare
		// `var total int`, whose fixed-width storage the language starts at zero.
		"the accumulator declared as a bare var": {
			options:     []nestedFixtureOption{replace("total := 0", "var total int")},
			outer:       indexedOuter,
			inner:       indexedInner,
			dimensions:  dimensions{"a", "b", "n", "m"},
			accumulator: "var total int",
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := indexedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)

			pair := resultAt(t, report, src, testCase.outer).Indexed
			if pair == nil {
				t.Fatalf("the outer loop carries no indexed record:\n%s", dumpResults(report))
			}
			outer, inner := testCase.dimensions.outerSym, testCase.dimensions.innerSym
			checkIndexedPair(t, pair, referenceCounts(outer, inner), testCase.dimensions, testCase.inner, src)

			// The pair's own symbol choice is what the record states, so a case whose
			// parameters are already named n and m still states collision-safe symbols.
			if pair.Outer.Symbol != outer || pair.Inner.Symbol != inner {
				t.Errorf("symbols = %q and %q, want %q and %q",
					pair.Outer.Symbol, pair.Inner.Symbol, outer, inner)
			}

			bound := analysis.NestedExpression(outer, inner)
			for _, anchor := range []string{"func Products(", testCase.outer} {
				result := resultAt(t, report, src, anchor)
				if got := describeBound(result); got != "Θ("+bound+")/conditional" {
					t.Errorf("%s: bound = %s, want Θ(%s)/conditional", anchor, got, bound)
				}
				if got := len(result.Time.Assumptions); got != 1 {
					t.Errorf("%s: %d assumptions, want 1: %v", anchor, got, result.Time.Assumptions)
				}
				if len(result.Time.Evidence) == 0 {
					t.Errorf("%s: supported bound carries no evidence", anchor)
				}
			}

			innerResult := resultAt(t, report, src, testCase.inner)
			if got := describeBound(innerResult); got != "Θ(1 + "+inner+")/conditional" {
				t.Errorf("inner loop: bound = %s, want Θ(1 + %s)/conditional", got, inner)
			}
			if innerResult.Indexed != nil || innerResult.NestedRanges != nil || innerResult.Trips != nil {
				t.Errorf("the inner loop carries a record of the pair: %+v", innerResult)
			}
			if innerResult.Time.Dimension != testCase.dimensions.of(false) {
				t.Errorf("the inner loop states the wrong dimension: %+v", innerResult.Time.Dimension)
			}

			// The accumulator keeps its own local bound and no record, so nothing about
			// the pair leaks onto a statement the proof does not describe.
			accumulator := testCase.accumulator
			if accumulator == "" {
				accumulator = "total := 0"
			}
			for _, anchor := range []string{accumulator, "return total"} {
				if result := resultAt(t, report, src, anchor); result.Indexed != nil {
					t.Errorf("%s carries the pair's record", anchor)
				}
			}
			checkDiscoveryOrder(t, report, src, testCase.outer, testCase.inner)
		})
	}
}

// counts is the five exact figures one proved pair states, in the field order below.
type counts struct {
	outerIterations  string
	outerEvaluations string
	innerIterations  string
	innerEvaluations string
	body             string
}

// checkIndexedPair asserts the counts one proved pair states, and the condition they rest
// on. Every figure is asserted on the field that holds it, in one field order, so no
// expectation is read back out of a formatted string.
func checkIndexedPair(t *testing.T, pair *analysis.IndexedPair, want counts, wantDimensions dimensions,
	innerAnchor, src string) {
	t.Helper()
	if pair.Scope != "per entry into the outer loop" {
		t.Errorf("scope = %q, want %q", pair.Scope, "per entry into the outer loop")
	}
	if pair.Outer != wantDimensions.of(true) || pair.Inner != wantDimensions.of(false) {
		t.Errorf("dimensions = %+v and %+v, want %+v and %+v",
			pair.Outer, pair.Inner, wantDimensions.of(true), wantDimensions.of(false))
	}
	innerLine, _ := positionOf(t, src, innerAnchor)
	if pair.InnerLine != innerLine {
		t.Errorf("inner line = %d, want %d", pair.InnerLine, innerLine)
	}
	for _, field := range []struct {
		name string
		got  string
		want string
	}{
		{"OuterIterations", pair.OuterIterations, want.outerIterations},
		{"OuterEvaluations", pair.OuterEvaluations, want.outerEvaluations},
		{"InnerIterations", pair.InnerIterations, want.innerIterations},
		{"InnerEvaluations", pair.InnerEvaluations, want.innerEvaluations},
		{"BodyExecutions", pair.BodyExecutions, want.body},
	} {
		if field.got != field.want {
			t.Errorf("%s = %q, want %q", field.name, field.got, field.want)
		}
	}
	if pair.Certainty != analysis.CertaintyConditional {
		t.Errorf("certainty = %v, want conditional", pair.Certainty)
	}
	if len(pair.Assumptions) != 1 || !strings.Contains(pair.Assumptions[0], "shadowed") {
		t.Errorf("assumptions = %v, want the one shadowing precondition", pair.Assumptions)
	}
	if len(pair.Evidence) == 0 {
		t.Error("the record carries no evidence")
	}
}

// referenceCounts is the one set of formulas the reference shapes state.
func referenceCounts(outer, inner string) counts {
	return counts{
		outerIterations: outer, outerEvaluations: outer + " + 1",
		innerIterations: inner, innerEvaluations: inner + " + 1",
		body: outer + "·" + inner,
	}
}

// checkDiscoveryOrder asserts the report visits the declaration, then the outer loop,
// then the inner loop, each exactly once, which is the order the walk discovers them in.
func checkDiscoveryOrder(t *testing.T, report analysis.Report, src, outer, inner string) {
	t.Helper()
	outerLine, outerColumn := positionOf(t, src, outer)
	innerLine, innerColumn := positionOf(t, src, inner)
	order := map[analysis.TargetKind]int{}
	positions := [][2]int{}
	for _, result := range report.Results {
		start := result.Target.Range.Start
		positions = append(positions, [2]int{start.Line, start.Column})
		if start.Line == outerLine && start.Column == outerColumn {
			order[analysis.TargetStatement]++
		}
		if start.Line == innerLine && start.Column == innerColumn {
			order[analysis.TargetStatement]++
		}
	}
	if order[analysis.TargetStatement] != 2 {
		t.Errorf("the two loops are reported %d times, want once each", order[analysis.TargetStatement])
	}
	declaration, outerIndex, innerIndex := -1, -1, -1
	declLine, declColumn := positionOf(t, src, "func Products(")
	for index, position := range positions {
		switch position {
		case [2]int{declLine, declColumn}:
			declaration = index
		case [2]int{outerLine, outerColumn}:
			outerIndex = index
		case [2]int{innerLine, innerColumn}:
			innerIndex = index
		}
	}
	if declaration < 0 || outerIndex < 0 || innerIndex < 0 ||
		declaration >= outerIndex || outerIndex >= innerIndex {
		t.Errorf("discovery order is %d, %d, %d, want the declaration before both loops",
			declaration, outerIndex, innerIndex)
	}
}

// TestIndexedPairReferenceCounts ties the record's five formulas to the figures a counted
// run of the reference loops gives, at the four sizes section 7.5 names.
//
// Reasoning: the five formulas are asserted literally on the fields that hold them, so a
// formula that stops matching the documented shape fails here instead of being resolved by
// an evaluator that could agree with anything. Each figure then comes from running the
// reference loops over slices of the stated size, which is independent of anything the
// analyzer says, and a formula read at those sizes has to agree with the counted figure.
func TestIndexedPairReferenceCounts(t *testing.T) {
	src := indexedFixture()
	report, _ := analyzeSource(t, src)
	pair := resultAt(t, report, src, indexedOuter).Indexed
	if pair == nil {
		t.Fatal("the outer loop carries no indexed record")
	}
	if got := referenceCounts("n", "m"); got != readCounts(pair) {
		t.Errorf("the record states %+v, want %+v", readCounts(pair), got)
	}

	for _, size := range []struct{ n, m int }{{0, 0}, {0, 3}, {3, 0}, {3, 5}} {
		n, m := size.n, size.m
		iterations, evaluations, body := indexedFigures(n, m)
		innerIterations, innerEvaluations := indexedInnerFigures(m)
		if iterations != n || evaluations != n+1 || body != n*m ||
			innerIterations != m || innerEvaluations != m+1 {
			t.Fatalf("n=%d m=%d: the counted figures are %d, %d, %d, %d and %d",
				n, m, iterations, evaluations, body, innerIterations, innerEvaluations)
		}
		// The record states n, n + 1, m, m + 1 and n·m, so each formula read at these
		// sizes has to be the counted figure beside it.
		for _, formula := range []struct {
			name string
			text string
			want int
		}{
			{"OuterIterations", pair.OuterIterations, iterations},
			{"OuterEvaluations", pair.OuterEvaluations, evaluations},
			{"InnerIterations", pair.InnerIterations, innerIterations},
			{"InnerEvaluations", pair.InnerEvaluations, innerEvaluations},
			{"BodyExecutions", pair.BodyExecutions, body},
		} {
			if got := readAt(formula.text, n, m); got != formula.want {
				t.Errorf("n=%d m=%d: %s states %q, which reads %d and the counted figure is %d",
					n, m, formula.name, formula.text, got, formula.want)
			}
		}
	}
}

// readCounts reads the five formulas off a record into one comparable value.
func readCounts(pair *analysis.IndexedPair) counts {
	return counts{
		outerIterations: pair.OuterIterations, outerEvaluations: pair.OuterEvaluations,
		innerIterations: pair.InnerIterations, innerEvaluations: pair.InnerEvaluations,
		body: pair.BodyExecutions,
	}
}

// readAt reads one of the five formulas the record states at two lengths. Each is a symbol
// or that symbol plus one, and the body is the product of the two, so the whole set is read
// here without an evaluator. Anything else returns -1 and fails the case.
func readAt(formula string, n, m int) int {
	switch formula {
	case "n":
		return n
	case "n + 1":
		return n + 1
	case "m":
		return m
	case "m + 1":
		return m + 1
	case "n·m":
		return n * m
	default:
		return -1
	}
}

// indexedFigures counts the reference program's outer figures over slices of the stated
// length, together with the body executions those entries perform.
//
// The guard is counted as evaluated once more than the loop enters its body, because the
// evaluation that fails is what ends the traversal.
func indexedFigures(n, m int) (outerIterations, outerEvaluations, body int) {
	a, b := make([]int, n), make([]int, m)
	for i := 0; ; {
		outerEvaluations++
		if i >= len(a) {
			break
		}
		outerIterations++
		for j := 0; j < len(b); j++ {
			body++
		}
		i++
	}
	return outerIterations, outerEvaluations, body
}

// indexedInnerFigures counts one entry into the inner loop over a slice of the stated
// length, which is the scope the report states the inner figures in.
func indexedInnerFigures(m int) (iterations, evaluations int) {
	b := make([]int, m)
	for j := 0; ; {
		evaluations++
		if j >= len(b) {
			break
		}
		iterations++
		j++
	}
	return iterations, evaluations
}

// Rejected shapes must leave no indexed counts or enclosing time bound.
// Constant-time facts for individual operations may still apply.
func TestIndexedPairRefusesOtherShapes(t *testing.T) {
	cases := map[string]string{
		// An inclusive bound admits an out-of-range access even on an empty slice.
		"outer guard includes the length":    indexedFixture(replace("i < len(a)", "i <= len(a)")),
		"inner guard includes the length":    indexedFixture(replace("j < len(b)", "j <= len(b)")),
		"inner index starts at one":          indexedFixture(replace("j := 0", "j := 1")),
		"inner post changes the outer index": indexedFixture(replace("j++", "i++")),
		"inner guard uses the outer slice":   indexedFixture(replace("len(b)", "len(a)")),
		"inner read uses the outer slice":    indexedFixture(replace("b[j]", "a[j]")),
		"package shadows len": indexedFixture(replace("package demo",
			"package demo\n\nfunc len([]int) int { return 3 }")),
		"both guards read the same slice": indexedFixture(
			replace("a, b []int", "a []int"), replace("len(b)", "len(a)"), replace("b[j]", "a[j]")),
		"the reversed guard points the wrong way": indexedFixture(
			replace("i < len(a)", "len(a) < i")),
		"the reversed guard is inclusive": indexedFixture(
			replace("i < len(a)", "len(a) >= i")),
		"the reversed guard reads the wrong slice": indexedFixture(
			replace("i < len(a)", "len(b) > i")),
		"the post clause decrements": indexedFixture(replace("i++", "i--")),
		"the inner body holds a second statement": indexedFixture(
			replace(indexedBody, indexedBody+"\n\t\t\ttotal++")),
		"the declaration holds a fourth statement": indexedFixture(
			replace("return total", "total += 1\n\treturn total")),
		"the product reads the wrong index": indexedFixture(
			replace("b[j]", "b[i]")),
		"the product uses another operator": indexedFixture(
			replace("a[i] * b[j]", "a[i] + b[j]")),
		"the accumulator does not start at zero": indexedFixture(
			replace("total := 0", "total := 1")),
		// The bare `var total int` prelude is admitted and nothing wider beside it: an
		// initializer, a grouped declaration and a package that rebinds the predeclared
		// int each leave the pair unproved.
		"the accumulator is an initialized var": indexedFixture(
			replace("total := 0", "var total int = 1")),
		"the accumulator is a grouped var": indexedFixture(
			replace("total := 0", "var (total int)")),
		"the package rebinds the predeclared int": indexedFixture(
			replace("total := 0", "var total int"),
			replace("package demo", "package demo\n\ntype int = int32")),
		"the return hands back something else": indexedFixture(
			replace("return total", "return len(a)")),
		"a parameter is a named slice type": indexedFixture(
			replace("a, b []int", "a, b numbers"), replace("package demo", "package demo\n\ntype numbers []int")),
		"a parameter is an alias of the slice type": indexedFixture(
			replace("a, b []int", "a, b ints"), replace("package demo", "package demo\n\ntype ints = []int")),
		"a third parameter is present": indexedFixture(
			replace("a, b []int", "a, b []int, c []int")),
		"the elements are a named integer type": indexedFixture(
			replace("a, b []int", "a, b []count"), replace("package demo", "package demo\n\ntype count int"),
			replace("total := 0", "total := count(0)"), replace("return total", "return int(total)")),
		"the elements are an alias of int": indexedFixture(
			replace("a, b []int", "a, b []number"), replace("package demo", "package demo\n\ntype number = int")),
		"the elements are not integers": indexedFixture(
			replace("a, b []int", "a, b []float64"), replace("total := 0", "total := 0.0")),
		"the result is a named integer type": indexedFixture(
			replace("a, b []int) int", "a, b []int) count"), replace("package demo", "package demo\n\ntype count int")),
		"the result is an alias of int": indexedFixture(
			replace("a, b []int) int", "a, b []int) number"), replace("package demo", "package demo\n\ntype number = int")),
		"the result is a narrower integer": indexedFixture(
			replace("a, b []int) int", "a, b []int) int8")),
		"the declaration is generic": indexedFixture(
			replace("a, b []int", "a, b []T"),
			replace("func Products(a, b []T) int", "func Products[T any](a, b []T) T"),
			replace("total := 0", "var total T")),
		"len is shadowed in the file": indexedFixture(
			replace("total := 0", "len := func(s []int) int { return 3 }\n\t_ = len\n\ttotal := 0")),
	}

	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			for _, result := range report.Results {
				if result.Indexed != nil {
					t.Errorf("%s states the pair's counts: %s", result.Kind, result.Reason)
				}
				if result.Kind == analysis.TargetFunction && result.Name == "Products" && result.Time.Supported() {
					t.Errorf("%s states a bound %s", result.Name, describeBound(result))
				}
			}
		})
	}
}

// TestIndexedPairWorksAsAnOrdinaryMethod covers the receiver the rule admits.
//
// Reasoning: the proof is of a declaration and its statements, so a receiver changes
// nothing about it, and a method on a named type is still supported. A method on a generic
// receiver is not, which the next test asserts, so both halves are stated here rather than
// left to one case each.
func TestIndexedPairWorksAsAnOrdinaryMethod(t *testing.T) {
	src := strings.Replace(indexedFixture(), "func Products(", "func (grid) Products(", 1) +
		"\ntype grid struct{}\n"
	report, _ := analyzeSource(t, src)

	result := resultAt(t, report, src, "func (grid) Products(")
	if got := describeBound(result); got != "Θ(1 + n·(m + 1))/conditional" {
		t.Errorf("declaration bound = %s, want Θ(1 + n·(m + 1))/conditional", got)
	}
	if result.Indexed != nil {
		t.Error("the declaration carries the pair's counts, which belong to the outer loop alone")
	}
	pair := resultAt(t, report, src, indexedOuter).Indexed
	if pair == nil {
		t.Fatal("the outer loop carries no indexed record")
	}
	checkIndexedPair(t, pair, referenceCounts("n", "m"),
		dimensions{"a", "b", "n", "m"}, indexedInner, src)
}

// TestIndexedPairRefusesAGenericReceiver covers the receiver the rule refuses.
//
// Reasoning: a method on a generic receiver depends on type arguments this file does not
// see, so the whole declaration states no bound even though its body is the reference
// pair. The inner statements still carry their own local Θ(1), which is not a bound the
// pair claims, so only the declaration and the two loops are asserted here.
func TestIndexedPairRefusesAGenericReceiver(t *testing.T) {
	src := strings.Replace(indexedFixture(), "func Products(", "func (box[T]) Products(", 1) +
		"\ntype box[T any] struct{}\n"
	report, _ := analyzeSource(t, src)
	for _, anchor := range []string{"func (box[T]) Products(", indexedOuter, indexedInner} {
		result := resultAt(t, report, src, anchor)
		if result.Time.Supported() {
			t.Errorf("%s states a bound %s", anchor, describeBound(result))
		}
	}
	for _, result := range report.Results {
		if result.Indexed != nil {
			t.Errorf("%s states the pair's counts: %s", result.Kind, result.Reason)
		}
	}
}

// TestIndexedPairNeedsTheWholeDeclaration covers the lift's boundary.
//
// Reasoning: the pair's proof covers the whole declaration, so a body holding anything
// else refuses the pair too and not merely the lift. A declaration that keeps the pair
// and adds work around it therefore states nothing about either loop, which is the fail
// closed behaviour rather than a partial fact beside an unsupported whole.
func TestIndexedPairNeedsTheWholeDeclaration(t *testing.T) {
	cases := map[string]string{
		"a statement precedes the pair": indexedFixture(
			replace(indexedOuter, "seen := 0\n\t_ = seen\n\t"+indexedOuter)),
		"the pair holds a fourth statement after it": indexedFixture(
			replace("return total", "total += 1\n\treturn total")),
	}

	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			for _, result := range report.Results {
				if result.Indexed != nil || result.NestedRanges != nil {
					t.Errorf("%s states a pair record: %s", result.Kind, result.Reason)
				}
			}
		})
	}
}
