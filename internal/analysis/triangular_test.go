package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The anchors the triangular fixtures are read by. Each names the construct an
// expectation is about, so no expectation carries a hard-coded position.
const (
	triangularOuter = "for i := 0; i < n; i++ {"
	triangularInner = "for j := i + 1; j < n; j++ {"
	triangularGuard = "if values[i] == values[j] {"
	triangularBody  = "count++"
)

// triangularBlock is the whole guarded statement, written with the indentation the
// fixture gives it, so a case can edit the if without touching the loops around it.
const triangularBlock = "if values[i] == values[j] {\n\t\t\t\tcount++\n\t\t\t}"

// triangularFixture is the analysis guide's CountEqualPairs pair of loops, with each case's
// substitutions applied in order.
func triangularFixture(options ...nestedFixtureOption) string {
	src := `package demo

func CountEqualPairs(values []int) int {
	n := len(values)
	count := 0
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if values[i] == values[j] {
				count++
			}
		}
	}
	return count
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

// The three renamed declarations TestTriangularRenames runs. Each is the reference
// declaration written out again under different names, because a blanket substitution of
// one letter would also rewrite the words around it.
const (
	triangularRenamed = `package demo

func CountEqualPairs(xs []int) int {
	total := len(xs)
	found := 0
	for left := 0; left < total; left++ {
		for right := left + 1; right < total; right++ {
			if xs[left] == xs[right] {
				found++
			}
		}
	}
	return found
}
`
	triangularOwnsN = `package demo

func CountEqualPairs(n []int) int {
	size := len(n)
	count := 0
	for i := 0; i < size; i++ {
		for j := i + 1; j < size; j++ {
			if n[i] == n[j] {
				count++
			}
		}
	}
	return count
}
`
	triangularUnicode = `package demo

func CountEqualPairs(数据 []int) int {
	长度 := len(数据)
	计数 := 0
	for 甲 := 0; 甲 < 长度; 甲++ {
		for 乙 := 甲 + 1; 乙 < 长度; 乙++ {
			if 数据[甲] == 数据[乙] {
				计数++
			}
		}
	}
	return 计数
}
`
)

// triangularNames are the four names one declaration renders its counts with.
type triangularNames struct{ parameter, size, outer, inner string }

// TestTriangularPairStatesItsCounts covers the positive half.
//
// Reasoning: the pair's inner length is what the outer index leaves of the same slice, so
// the record separates a per-entry figure over the outer index from a summed figure over
// the size alone, and carries the guarded increment as two endpoints because the values
// decide it. The counts are conditional on len and belong to the outer statement alone,
// and the cost stated beside them is TestTriangularPairStatesItsTime's subject.
func TestTriangularPairStatesItsCounts(t *testing.T) {
	src := triangularFixture()
	report, _ := analyzeSource(t, src)

	result := resultAt(t, report, src, triangularOuter)
	pair := result.Triangular
	if pair == nil {
		t.Fatalf("the outer loop carries no triangular record:\n%s", dumpResults(report))
	}
	checkTriangularPair(t, pair, triangularNames{"values", "n", "i", "j"}, triangularInner, src)

	// Exactly one result in the report carries the record, and it is the outer loop's
	// own discovered statement and nothing else.
	outerLine, outerColumn := positionOf(t, src, triangularOuter)
	carriers := 0
	for _, each := range report.Results {
		if each.Triangular == nil {
			continue
		}
		carriers++
		start := each.Target.Range.Start
		if start.Line != outerLine || start.Column != outerColumn {
			t.Errorf("the record sits at line %d column %d, want %d %d",
				start.Line, start.Column, outerLine, outerColumn)
		}
	}
	if carriers != 1 {
		t.Errorf("the record is carried by %d results, want 1", carriers)
	}

	// The proved cost belongs to the outer loop and to the declaration that holds it, and
	// nothing else. The inner loop and the guarded if keep the unknowns the ordinary rules
	// gave them, and no target gains a record the rules do not prove for it.
	for _, anchor := range []string{triangularInner, triangularGuard} {
		each := resultAt(t, report, src, anchor)
		if each.Time.Supported() {
			t.Errorf("%s states a bound %s", anchor, describeBound(each))
		}
		if each.Trips != nil || each.Indexed != nil || each.NestedRanges != nil || each.Halving != nil {
			t.Errorf("%s carries a record the rules do not prove for it: %+v", anchor, each)
		}
	}
	for _, anchor := range []string{"func CountEqualPairs(", triangularOuter} {
		each := resultAt(t, report, src, anchor)
		if each.Trips != nil || each.Indexed != nil || each.NestedRanges != nil || each.Halving != nil {
			t.Errorf("%s carries a record the rules do not prove for it: %+v", anchor, each)
		}
	}
	if got := describeBound(resultAt(t, report, src, triangularBody)); got != "Θ(1)/established" {
		t.Errorf("the guarded increment states %s, want Θ(1)/established", got)
	}
	if resultAt(t, report, src, triangularGuard).Cumulative != nil {
		t.Error("the guarded block gained a cumulative record")
	}
}

// TestTriangularPairStatesItsTime covers the cost the pair carries beside its counts.
//
// Reasoning: the counts and the bound are two separate claims, so the bound is checked as
// its own typed value and never read out of a rendered figure. Both carriers state the
// same size and the same one precondition, and the size is the local the loops guard on
// rather than a letter picked from the parameter, which is what the renamed declarations
// pin. A bound that grows states one size for this class, so an inner dimension beside it
// would be a field the class has no meaning for.
func TestTriangularPairStatesItsTime(t *testing.T) {
	cases := map[string]struct {
		src   string
		outer string
		names triangularNames
	}{
		"the reference declaration": {
			src:   triangularFixture(),
			outer: triangularOuter,
			names: triangularNames{"values", "n", "i", "j"},
		},
		"every name replaced": {
			src:   triangularRenamed,
			outer: "for left := 0; left < total; left++ {",
			names: triangularNames{"xs", "total", "left", "right"},
		},
		"the parameter owns the default size letter": {
			src:   triangularOwnsN,
			outer: "for i := 0; i < size; i++ {",
			names: triangularNames{"n", "size", "i", "j"},
		},
		"unicode identifiers": {
			src:   triangularUnicode,
			outer: "for 甲 := 0; 甲 < 长度; 甲++ {",
			names: triangularNames{"数据", "长度", "甲", "乙"},
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type-check: %v", report.TypeErrors)
			}
			size := analysis.Dimension{
				Name:       testCase.names.parameter,
				Symbol:     testCase.names.size,
				Definition: testCase.names.size + " = len(" + testCase.names.parameter + ")",
			}
			for _, anchor := range []string{"func CountEqualPairs(", testCase.outer} {
				bound := resultAt(t, report, testCase.src, anchor).Time
				if !bound.Supported() {
					t.Fatalf("%s states no bound", anchor)
				}
				if bound.Kind != analysis.Theta {
					t.Errorf("%s states kind %v, want Θ", anchor, bound.Kind)
				}
				if bound.Growth != analysis.GrowthTriangular {
					t.Errorf("%s states growth %d, want the triangular class", anchor, bound.Growth)
				}
				if want := "1 + " + testCase.names.size + "²"; bound.Expression != want {
					t.Errorf("%s states %q, want %q", anchor, bound.Expression, want)
				}
				if bound.Dimension != size {
					t.Errorf("%s states size %+v, want %+v", anchor, bound.Dimension, size)
				}
				if bound.InnerDimension != (analysis.Dimension{}) {
					t.Errorf("%s carries a second size %+v", anchor, bound.InnerDimension)
				}
				if bound.Certainty != analysis.CertaintyConditional {
					t.Errorf("%s states certainty %v, want conditional", anchor, bound.Certainty)
				}
				if len(bound.Assumptions) != 1 || !strings.Contains(bound.Assumptions[0], "len") {
					t.Errorf("%s lists assumptions %v, want the one len precondition", anchor, bound.Assumptions)
				}
				if len(bound.Evidence) == 0 {
					t.Errorf("%s carries no evidence", anchor)
				}
			}
			// The declaration is lifted from the loop's own proof, so the two agree on the
			// size and on the condition and neither invents a second one.
			loop := resultAt(t, report, testCase.src, testCase.outer)
			declared := resultAt(t, report, testCase.src, "func CountEqualPairs(")
			if declared.Time.Expression != loop.Time.Expression ||
				declared.Time.Dimension != loop.Time.Dimension ||
				!slices.Equal(declared.Time.Assumptions, loop.Time.Assumptions) {
				t.Errorf("the declaration states %+v and the loop %+v", declared.Time, loop.Time)
			}
			if declared.Triangular != nil {
				t.Error("the declaration carries the pair's counts")
			}
		})
	}
}

// checkTriangularPair asserts every field of one record, in one field order, so no
// expectation is read back out of a formatted string.
func checkTriangularPair(t *testing.T, pair *analysis.Triangular, names triangularNames, innerAnchor, src string) {
	t.Helper()
	if pair.Scope != "per entry into the outer loop" {
		t.Errorf("scope = %q, want %q", pair.Scope, "per entry into the outer loop")
	}
	size := analysis.Dimension{
		Name:       names.parameter,
		Symbol:     names.size,
		Definition: names.size + " = len(" + names.parameter + ")",
	}
	if pair.Size != size {
		t.Errorf("size = %+v, want %+v", pair.Size, size)
	}
	if pair.Outer != names.outer || pair.Inner != names.inner {
		t.Errorf("indices = %q and %q, want %q and %q", pair.Outer, pair.Inner, names.outer, names.inner)
	}
	innerLine, _ := positionOf(t, src, innerAnchor)
	if pair.InnerLine != innerLine {
		t.Errorf("inner line = %d, want %d", pair.InnerLine, innerLine)
	}
	symbol, outer := names.size, names.outer
	for _, field := range []struct {
		name string
		got  string
		want string
	}{
		{"OuterIterations", pair.OuterIterations, symbol},
		{"OuterEvaluations", pair.OuterEvaluations, symbol + " + 1"},
		{"InnerEntries", pair.InnerEntries, symbol},
		{"InnerIterations", pair.InnerIterations, symbol + " - " + outer + " - 1"},
		{"InnerEvaluations", pair.InnerEvaluations, symbol + " - " + outer},
		{"PairIterations", pair.PairIterations, symbol + "·(" + symbol + " - 1)/2"},
		{"PairEvaluations", pair.PairEvaluations, symbol + "·(" + symbol + " + 1)/2"},
		{"IncrementLower", pair.IncrementLower, "0"},
		{"IncrementUpper", pair.IncrementUpper, symbol + "·(" + symbol + " - 1)/2"},
	} {
		if field.got != field.want {
			t.Errorf("%s = %q, want %q", field.name, field.got, field.want)
		}
	}
	if pair.Certainty != analysis.CertaintyConditional {
		t.Errorf("certainty = %v, want conditional", pair.Certainty)
	}
	if len(pair.Assumptions) != 1 || !strings.Contains(pair.Assumptions[0], "len") {
		t.Errorf("assumptions = %v, want the one len precondition", pair.Assumptions)
	}
	if len(pair.Evidence) == 0 {
		t.Error("the record carries no evidence")
	}
}

// TestTriangularRenames covers the names the record renders.
//
// Reasoning: every figure is written with the source's own names, so a renamed declaration
// states the same counts under different letters and the record follows the source rather
// than a fixed vocabulary. Three cases pin the limits. One replaces every name at once,
// one gives the parameter the letter a default vocabulary would reach for, so the record
// has to name the actual size local instead, and one renames everything into Unicode
// identifiers, which are ordinary Go identifiers and are carried unchanged.
func TestTriangularRenames(t *testing.T) {
	cases := map[string]struct {
		src   string
		outer string
		inner string
		names triangularNames
	}{
		"every name replaced": {
			src:   triangularRenamed,
			outer: "for left := 0; left < total; left++ {",
			inner: "for right := left + 1; right < total; right++ {",
			names: triangularNames{"xs", "total", "left", "right"},
		},
		"the parameter owns the default size letter": {
			src:   triangularOwnsN,
			outer: "for i := 0; i < size; i++ {",
			inner: "for j := i + 1; j < size; j++ {",
			names: triangularNames{"n", "size", "i", "j"},
		},
		"unicode identifiers": {
			src:   triangularUnicode,
			outer: "for 甲 := 0; 甲 < 长度; 甲++ {",
			inner: "for 乙 := 甲 + 1; 乙 < 长度; 乙++ {",
			names: triangularNames{"数据", "长度", "甲", "乙"},
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type-check: %v", report.TypeErrors)
			}
			pair := resultAt(t, report, testCase.src, testCase.outer).Triangular
			if pair == nil {
				t.Fatalf("the outer loop carries no triangular record:\n%s", dumpResults(report))
			}
			checkTriangularPair(t, pair, testCase.names, testCase.inner, testCase.src)
		})
	}
}

// TestTriangularAcceptsEquivalentCounterForms covers the counter forms the proof recognizes
// beyond the single spelling the guide writes: the two zeroed accumulators and the four
// spellings of one step.
//
// Reasoning: an increment is one step whatever its spelling, and a counter starts at zero
// whether the source writes the zero or lets the language supply it, so all eight
// combinations state the same counts and the same cost. Each is matched by object identity
// and not by syntax, so every case owes the record the reference declaration's own counts,
// the same conditional bound over the same size, and advice that still belongs to the
// declaration alone.
func TestTriangularAcceptsEquivalentCounterForms(t *testing.T) {
	// The accumulator's two spellings and the increment's four, each replacing the
	// reference fixture's own text.
	initializers := []string{"count := 0", "var count int"}
	increments := []string{"count++", "count += 1", "count = count + 1", "count = 1 + count"}
	for _, initializer := range initializers {
		for _, increment := range increments {
			t.Run(initializer+" with "+increment, func(t *testing.T) {
				src := triangularFixture(replace("count := 0", initializer), replace("count++", increment))
				report, _ := analyzeSource(t, src)
				if report.IllTyped {
					t.Fatalf("the fixture does not type-check: %v", report.TypeErrors)
				}

				outer := resultAt(t, report, src, triangularOuter)
				pair := outer.Triangular
				if pair == nil {
					t.Fatalf("the outer loop carries no triangular record:\n%s", dumpResults(report))
				}
				checkTriangularPair(t, pair, triangularNames{"values", "n", "i", "j"}, triangularInner, src)

				if got := describeBound(resultAt(t, report, src, increment)); got != "Θ(1)/established" {
					t.Errorf("the guarded increment states %s, want Θ(1)/established", got)
				}

				// The declaration and its outer loop state one bound each, over the same
				// size and on the same one precondition.
				for _, anchor := range []string{"func CountEqualPairs(", triangularOuter} {
					bound := resultAt(t, report, src, anchor).Time
					if !bound.Supported() || bound.Kind != analysis.Theta ||
						bound.Growth != analysis.GrowthTriangular {
						t.Fatalf("%s states %s", anchor, describeBound(resultAt(t, report, src, anchor)))
					}
					if want := "1 + n²"; bound.Expression != want {
						t.Errorf("%s states %q, want %q", anchor, bound.Expression, want)
					}
					if want := (analysis.Dimension{
						Name: "values", Symbol: "n", Definition: "n = len(values)",
					}); bound.Dimension != want {
						t.Errorf("%s states size %+v, want %+v", anchor, bound.Dimension, want)
					}
					if bound.Certainty != analysis.CertaintyConditional {
						t.Errorf("%s states certainty %v, want conditional", anchor, bound.Certainty)
					}
					if len(bound.Assumptions) != 1 || !strings.Contains(bound.Assumptions[0], "len") {
						t.Errorf("%s lists assumptions %v, want the one len precondition",
							anchor, bound.Assumptions)
					}
				}

				// The advice rides on the proved declaration and on nothing else, however
				// the counter is spelled.
				declared := resultAt(t, report, src, "func CountEqualPairs(")
				if declared.OptimizationAdvice() == nil {
					t.Errorf("the declaration carries no optimization advice:\n%s", dumpResults(report))
				}
				stated := 0
				for _, result := range report.Results {
					if result.OptimizationAdvice() == nil {
						continue
					}
					stated++
					if result.Target != declared.Target {
						t.Errorf("a second result carries advice at line %d",
							result.Target.Range.Start.Line)
					}
				}
				if stated != 1 {
					t.Errorf("%d results carry advice, want exactly the declaration", stated)
				}
			})
		}
	}
}

// TestTriangularReferenceCounts ties the record's formulas to the figures a counted run of
// the reference loops gives, at the four sizes this package documents and over inputs whose
// values are distinct, mixed and equal.
//
// Reasoning: the formulas are asserted literally on the fields that hold them, so a formula
// that stops matching the shape fails here instead of being resolved by an evaluator that
// could agree with anything. Each figure then comes from running the reference loops, which
// is independent of anything the analyzer says, and a formula read at those sizes has to
// agree with the counted figure beside it. The increment is only ever counted, never
// predicted, so what is checked is that it lands inside the two endpoints the record states
// and that the empty and singleton ends behave the way the record says they do.
func TestTriangularReferenceCounts(t *testing.T) {
	src := triangularFixture()
	report, _ := analyzeSource(t, src)
	pair := resultAt(t, report, src, triangularOuter).Triangular
	if pair == nil {
		t.Fatal("the outer loop carries no triangular record")
	}

	// The cost does not depend on the values, which is what the pair work's at most one
	// increment clause buys, so every input shape below is stated against this one bound.
	decl := resultAt(t, report, src, "func CountEqualPairs(")
	bound := decl.Time
	if bound.Expression != analysis.TriangularExpression("n") || bound.Certainty != analysis.CertaintyConditional {
		t.Fatalf("the declaration states %s", describeBound(decl))
	}

	for _, size := range []int{0, 1, 2, 4} {
		for _, values := range triangularInputs(size) {
			figures := countTriangularRun(values)
			if figures.outerIterations != size || figures.outerEvaluations != size+1 ||
				figures.innerEntries != size || figures.iterations != size*(size-1)/2 ||
				figures.guards != size*(size+1)/2 {
				t.Fatalf("len %d: the counted figures are %+v", size, figures)
			}
			if figures.increments < 0 || figures.increments > figures.iterations {
				t.Errorf("len %d: the increment ran %d times, outside 0 and %d",
					size, figures.increments, figures.iterations)
			}
			if size == 0 && figures.comparisons != 0 {
				t.Errorf("an empty input made %d comparisons", figures.comparisons)
			}
			if size == 1 && figures.guards != 1 {
				t.Errorf("a single element evaluated the inner guard %d times, want 1", figures.guards)
			}

			// The per-entry figures are read at every outer index the pair reaches,
			// which is the scope the record states them in.
			for outer := 0; outer < size; outer++ {
				for _, formula := range []struct {
					name string
					text string
					want int
				}{
					{"InnerIterations", pair.InnerIterations, size - outer - 1},
					{"InnerEvaluations", pair.InnerEvaluations, size - outer},
				} {
					if got := readTriangularAt(formula.text, size, outer); got != formula.want {
						t.Errorf("len %d, outer %d: %s states %q, which reads %d and the figure is %d",
							size, outer, formula.name, formula.text, got, formula.want)
					}
				}
			}
			for _, formula := range []struct {
				name string
				text string
				want int
			}{
				{"OuterIterations", pair.OuterIterations, size},
				{"OuterEvaluations", pair.OuterEvaluations, size + 1},
				{"InnerEntries", pair.InnerEntries, size},
				{"PairIterations", pair.PairIterations, size * (size - 1) / 2},
				{"PairEvaluations", pair.PairEvaluations, size * (size + 1) / 2},
				{"IncrementUpper", pair.IncrementUpper, size * (size - 1) / 2},
			} {
				if got := readTriangularAt(formula.text, size, 0); got != formula.want {
					t.Errorf("len %d: %s states %q, which reads %d and the counted figure is %d",
						size, formula.name, formula.text, got, formula.want)
				}
			}
			if pair.IncrementLower != "0" {
				t.Errorf("IncrementLower = %q, want %q", pair.IncrementLower, "0")
			}
		}
	}
}

// triangularFigures are the counts one run of the reference loops performs.
type triangularFigures struct {
	outerIterations  int
	outerEvaluations int
	innerEntries     int
	iterations       int
	guards           int
	comparisons      int
	increments       int
}

// countTriangularRun runs the reference pair over the given values and counts what it does,
// which is the evidence the record's formulas are checked against.
func countTriangularRun(values []int) triangularFigures {
	var counted triangularFigures
	n := len(values)
	for i := 0; ; {
		counted.outerEvaluations++
		if i >= n {
			break
		}
		counted.outerIterations++
		counted.innerEntries++
		for j := i + 1; ; {
			counted.guards++
			if j >= n {
				break
			}
			counted.iterations++
			counted.comparisons++
			if values[i] == values[j] {
				counted.increments++
			}
			j++
		}
		i++
	}
	return counted
}

// triangularInputs returns the three value shapes the counts are checked over: every
// element distinct, a mix with two values, and every element equal.
func triangularInputs(size int) [][]int {
	distinct, mixed, equal := make([]int, size), make([]int, size), make([]int, size)
	for index := range distinct {
		distinct[index] = index
		mixed[index] = index % 2
		equal[index] = 7
	}
	return [][]int{distinct, mixed, equal}
}

// readTriangularAt reads one of the formulas the record states at one size and one outer
// index. Each is one of the six shapes the record writes, so the whole set is read here
// without an evaluator. Anything else returns -1 and fails the case.
func readTriangularAt(formula string, n, i int) int {
	switch formula {
	case "n":
		return n
	case "n + 1":
		return n + 1
	case "n - i - 1":
		return n - i - 1
	case "n - i":
		return n - i
	case "n·(n - 1)/2":
		return n * (n - 1) / 2
	case "n·(n + 1)/2":
		return n * (n + 1) / 2
	default:
		return -1
	}
}

// TestTriangularRefusals keeps the proof on the one shape. Each case is the canonical
// declaration with the fewest edits that isolate one construct, and every one of them
// states no counts at all. The illTyped flag marks the cases the checker refuses outright,
// and the rest are well typed, so each refuses on shape and on object identity rather than
// on a type error.
//
// The whole declaration is verified before any count is granted, so a shape that adds
// work anywhere in the body is refused by the statement counts rather than by a separate
// rule, which is why no case here rebinds the size or the slice inside the loops.
func TestTriangularRefusals(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		illTyped bool
	}{
		{name: "outer loop skips the first element", src: triangularFixture(replace("i := 0", "i := 1"))},
		{name: "inner loop starts from the counter", src: triangularFixture(replace("j := i + 1", "j := count + 1"))},
		{name: "inner loop starts before i", src: triangularFixture(replace("j := i + 1", "j := i - 1"))},
		{name: "match decrements the counter", src: triangularFixture(replace("count++", "count--"))},
		{name: "match increments the index", src: triangularFixture(replace("count++", "j++"))},
		{name: "the outer guard admits the size", src: triangularFixture(replace("i < n", "i <= n"))},
		{name: "the inner guard admits the size", src: triangularFixture(replace("j < n", "j <= n"))},
		{name: "the outer guard is reversed", src: triangularFixture(replace("i < n", "n > i"))},
		{name: "the inner guard is reversed", src: triangularFixture(replace("j < n", "n > j"))},
		{name: "the inner start is reversed", src: triangularFixture(replace("j := i + 1", "j := 1 + i"))},
		{name: "the inner start steps by two", src: triangularFixture(replace("j := i + 1", "j := i + 2"))},
		{name: "the inner start omits the step", src: triangularFixture(replace("j := i + 1", "j := i"))},
		{name: "the inner post decrements", src: triangularFixture(replace("j++", "j--"))},
		{name: "the inner post moves the outer index", src: triangularFixture(replace("j++", "i++"))},
		{name: "the inner guard reads the outer index", src: triangularFixture(replace("j < n", "j < i"))},
		{name: "the size is read from another slice", src: triangularFixture(
			replace("package demo", "package demo\n\nvar other = []int{1, 2, 3}"),
			replace("n := len(values)", "n := len(other)"),
		)},
		{name: "the inner index is assigned in place of a fresh local", src: triangularFixture(
			replace("for i := 0; i < n; i++ {", "for i, j := 0, 0; i < n; i++ {"),
			replace("for j := i + 1;", "for j = i + 1;"),
		)},
		{name: "the comparison reads the wrong index", src: triangularFixture(replace("values[j]", "values[i]"))},
		{name: "the comparison reads a length", src: triangularFixture(replace("values[j]", "values[n]"))},
		{name: "the comparison is reversed", src: triangularFixture(
			replace("values[i] == values[j]", "values[j] == values[i]"),
		)},
		{name: "the comparison uses another operator", src: triangularFixture(replace("==", "!="))},
		{name: "the comparison reads another slice", src: triangularFixture(
			replace("package demo", "package demo\n\nvar other = []int{1, 2, 3}"),
			replace("values[j]", "other[j]"),
		)},
		{name: "the guarded body holds a second statement", src: triangularFixture(
			replace(triangularBlock, "if values[i] == values[j] {\n\t\t\t\tcount++\n\t\t\t\t_ = count\n\t\t\t}"),
		)},
		{name: "the guarded statement transfers control", src: triangularFixture(
			replace(triangularBlock, "if values[i] == values[j] {\n\t\t\t\tcontinue\n\t\t\t}"),
		)},
		{name: "the guarded increment moves elsewhere", src: triangularFixture(
			replace(triangularBlock, "if values[i] == values[j] {\n\t\t\t\tvalues[i]++\n\t\t\t}"),
		)},
		// An initializer the body never reads is also a type error, so the checker
		// refuses this shape as well and the case is marked accordingly. The else case
		// below carries the isolated claim about a branch the shape does not admit.
		{name: "the if carries an initializer", illTyped: true, src: triangularFixture(
			replace(triangularGuard, "if k := 0; values[i] == values[j] {"),
		)},
		{name: "the if carries an else", src: triangularFixture(
			replace(triangularBlock, "if values[i] == values[j] {\n\t\t\t\tcount++\n\t\t\t} else {\n\t\t\t\t_ = count\n\t\t\t}"),
		)},
		{name: "the inner body holds a second loop", src: triangularFixture(
			replace(triangularBlock, triangularBlock+"\n\t\t\tfor k := 0; k < n; k++ {\n\t\t\t\t_ = k\n\t\t\t}"),
		)},
		{name: "the outer body holds a second statement", src: triangularFixture(
			replace("\t\t}\n\t}\n\treturn count", "\t\t}\n\t\t_ = count\n\t}\n\treturn count"),
		)},
		// The equivalent forms are accepted by identity and not by spelling, so each of
		// these differs from one accepted form in exactly the figure the counts rest on.
		{name: "the increment steps by two", src: triangularFixture(replace("count++", "count += 2"))},
		{name: "the written increment steps by two", src: triangularFixture(replace("count++", "count = count + 2"))},
		{name: "the written increment reads another object", src: triangularFixture(replace("count++", "count = n + 1"))},
		{name: "the written increment writes another object", src: triangularFixture(replace("count++", "j = j + 1"))},
		{name: "the accumulator carries an explicit zero", src: triangularFixture(replace("count := 0", "var count int = 0"))},
		{name: "the accumulator does not start at zero", src: triangularFixture(replace("count := 0", "count := 1"))},
		{name: "the accumulator is not returned", src: triangularFixture(replace("return count", "return n"))},
		{name: "a statement precedes the size", src: triangularFixture(
			replace("n := len(values)", "step := 0\n\t_ = step\n\tn := len(values)"),
		)},
		{name: "the declaration holds a fifth statement", src: triangularFixture(
			replace("return count", "count += 0\n\treturn count"),
		)},
		{name: "len is shadowed by the package", src: triangularFixture(
			replace("package demo", "package demo\n\nfunc len([]int) int { return 3 }"),
		)},
		{name: "a second parameter is present", src: triangularFixture(
			replace("values []int) int {", "values []int, limit int) int {"),
		)},
		{name: "the parameter is a named slice type", src: triangularFixture(
			replace("values []int", "values pairs"),
			replace("package demo", "package demo\n\ntype pairs []int"),
		)},
		{name: "the parameter is an alias of the slice type", src: triangularFixture(
			replace("values []int", "values pairs"),
			replace("package demo", "package demo\n\ntype pairs = []int"),
		)},
		{name: "the parameter is an array", src: triangularFixture(replace("values []int", "values [3]int"))},
		{name: "the elements are a named integer type", src: triangularFixture(
			replace("values []int", "values []pair"),
			replace("package demo", "package demo\n\ntype pair int"),
			replace("count := 0", "count := pair(0)"),
			replace("return count", "return int(count)"),
		)},
		{name: "the result is a named result", src: triangularFixture(
			replace("values []int) int {", "values []int) (total int) {"),
			replace("count := 0", "total = 0"),
			replace("count++", "total++"),
			replace("return count", "return"),
		)},
		{name: "the declaration is generic", src: triangularFixture(
			replace("func CountEqualPairs(", "func CountEqualPairs[T any]("),
		)},
		{name: "the declaration is a method", src: triangularFixture(
			replace("func CountEqualPairs(", "func (grid) CountEqualPairs("),
			replace("package demo", "package demo\n\ntype grid struct{}"),
		)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped != tt.illTyped {
				t.Fatalf("IllTyped = %v, want %v: %v", report.IllTyped, tt.illTyped, report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Triangular != nil {
					t.Errorf("the %s result %q states the pair's counts:\n%s",
						result.Kind, result.Name, dumpResults(report))
				}
				if result.Time.Growth == analysis.GrowthTriangular {
					t.Errorf("the %s result %q states the pair's cost %s:\n%s",
						result.Kind, result.Name, describeBound(result), dumpResults(report))
				}
				if result.Kind == analysis.TargetFunction && result.Name == "CountEqualPairs" &&
					result.Time.Supported() {
					t.Errorf("CountEqualPairs states a bound %s", describeBound(result))
				}
			}
		})
	}
}
