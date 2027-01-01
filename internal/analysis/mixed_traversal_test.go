package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The mixed pair composes the two existing two-slice proofs into one: a plain range
// over one slice parameter and a strict indexed loop over the other, nested in either
// order. The fixtures below vary one thing at a time, and every positive case owes the
// same absences: no record of either pure pair (no nested counts, no indexed counts, no
// body count, no cumulative work and no storage record) appears anywhere in the report,
// because the mixed pair states its inclusive time and nothing else.

// mixedFixture is the canonical mixed pair — a range over the first parameter with a
// strict indexed loop nested inside it over the second — with each case's
// substitutions applied in order.
func mixedFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Mixed(a, b []int) int {
	total := 0
	for _, x := range a {
		for j := 0; j < len(b); j++ {
			total += x + b[j]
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

const (
	mixedRangeOuter   = "for _, x := range a {"
	mixedIndexedInner = "for j := 0; j < len(b); j++ {"
)

// TestMixedTraversalStatesItsBound covers the positive half in both nesting orders and
// in both parameter orders.
//
// Reasoning: the outer loop is a complete traversal of its slice's entry length, so it
// starts exactly one inner traversal per visit; the inner traversal costs Θ(1 + its own
// length), so the pair costs Θ(1 + n·(m + 1)) per invocation, conditional on the built-in
// len the indexed header reads. The bound is the same whichever loop is outer and whichever
// parameter comes first in the signature, because the roles are resolved by object: the
// ranged parameter is the outer size and the indexed parameter the inner one. The inner
// loop states its own Θ(1 + m) per outer visit under the same one assumption, and no count,
// cumulative record, storage record or record of either pure pair appears anywhere.
func TestMixedTraversalStatesItsBound(t *testing.T) {
	cases := map[string]struct {
		options    []nestedFixtureOption
		outer      string
		inner      string
		dimensions dimensions
	}{
		"the canonical range-outer pair": {
			outer: mixedRangeOuter, inner: mixedIndexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		"the indexed-outer pair with a mirrored guard and a one-step post": {
			options: []nestedFixtureOption{
				replace("for _, x := range a {\n\t\tfor j := 0; j < len(b); j++ {",
					"for i := 0; len(a) > i; i += 1 {\n\t\tfor _, y := range b {"),
				replace("total += x + b[j]", "total += a[i] * y"),
			},
			outer:      "for i := 0; len(a) > i; i += 1 {",
			inner:      "for _, y := range b {",
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// The reversed parameter roles with the reversed signature order: the range
		// reads the second parameter and the indexed loop the first, so the pair
		// states the same sizes in the same symbols as the canonical one.
		"the pair with the signature spelling the parameters reversed": {
			options:    []nestedFixtureOption{replace("a, b []int", "b, a []int")},
			outer:      mixedRangeOuter,
			inner:      mixedIndexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// The roles follow the loops, not the spelling: the range reads m and the
		// indexed loop guards on len(n), so the outer size is the length of m and the
		// inner size the length of n, in the collision-safe symbols the pair picks.
		"the flipped pair over swapped roles": {
			options: []nestedFixtureOption{
				replace("a, b []int", "n, m []int"),
				replace("total := 0", "var s int"),
				replace("for _, x := range a {", "for _, v := range m {"),
				replace("j < len(b)", "j < len(n)"),
				replace("total += x + b[j]", "s += v ^ n[j]"),
				replace("return total", "return s"),
			},
			outer:      "for _, v := range m {",
			inner:      "for j := 0; j < len(n); j++ {",
			dimensions: dimensions{"m", "n", "p", "q"},
		},
		// A pair whose parameters own the default symbols states collision-safe ones.
		"the pair whose parameters own the default symbols": {
			options: []nestedFixtureOption{
				replace("a, b []int", "n, m []int"), replace("range a", "range n"),
				replace("len(b)", "len(m)"), replace("b[j]", "m[j]"),
			},
			outer:      "for _, x := range n {",
			inner:      "for j := 0; j < len(m); j++ {",
			dimensions: dimensions{"n", "m", "p", "q"},
		},
		"the pair whose inner parameter owns the single-range symbol": {
			options: []nestedFixtureOption{
				replace("a, b []int", "a, m []int"), replace("len(b)", "len(m)"),
				replace("b[j]", "m[j]"),
			},
			outer:      mixedRangeOuter,
			inner:      "for j := 0; j < len(m); j++ {",
			dimensions: dimensions{"a", "m", "n", "p"},
		},
		// The indexed header's post admits the one-step forms the shared header lists.
		"the indexed post written as a sum": {
			options:    []nestedFixtureOption{replace("j++ {", "j = 1 + j {")},
			outer:      mixedRangeOuter,
			inner:      "for j := 0; j < len(b); j = 1 + j {",
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// The strict comparison's mirrored spelling qualifies like the canonical one.
		"the indexed guard mirrored": {
			options:    []nestedFixtureOption{replace("j < len(b)", "len(b) > j")},
			outer:      mixedRangeOuter,
			inner:      "for j := 0; len(b) > j; j++ {",
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// The visit proof is fixed scalar work, not one operator: a second
		// straight-line statement qualifies beside the first. The extra statement
		// belongs to the visit body and not to the prelude, because the pair is
		// proved over the declaration's three-statement shape.
		"two inner statements each carry constant work": {
			options: []nestedFixtureOption{
				replace("total += x + b[j]", "total += x + b[j]\n\t\t\ttotal += x"),
			},
			outer:      mixedRangeOuter,
			inner:      mixedIndexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		"an inner body that reads neither slice": {
			options: []nestedFixtureOption{
				replace(mixedRangeOuter, "for range a {"),
				replace("total += x + b[j]", "total++"),
			},
			outer:      "for range a {",
			inner:      mixedIndexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// An empty inner body still pays the inner loop's setup and its m guard
		// checks and increments, so the same bound holds and never reads as Θ(1 + n·m).
		// The bare `for range` header names no iteration variable, so emptying the
		// body leaves nothing the checker would report as unused.
		"an empty inner body": {
			options: []nestedFixtureOption{
				replace(mixedRangeOuter, "for range a {"),
				replace("\t\t\ttotal += x + b[j]\n", ""),
			},
			outer:      "for range a {",
			inner:      mixedIndexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// The bare `var total int` prelude qualifies like the short declaration.
		"the accumulator declared as a bare var": {
			options:    []nestedFixtureOption{replace("total := 0", "var total int")},
			outer:      mixedRangeOuter,
			inner:      mixedIndexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// The two parameters may be listed in separate fields of their own.
		"the parameters in separate fields": {
			options:    []nestedFixtureOption{replace("a, b []int", "a []int, b []int")},
			outer:      mixedRangeOuter,
			inner:      mixedIndexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// The range header may bind a fresh key, which the body may read but not
		// write and which is not the indexed loop's own key.
		"the range header binds a key the body reads": {
			options: []nestedFixtureOption{
				replace(mixedRangeOuter, "for i, x := range a {"),
				replace("total += x + b[j]", "total += i + x + b[j]"),
			},
			outer:      "for i, x := range a {",
			inner:      mixedIndexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
		// A checked package constant supplies an operand like any other.
		"the body multiplies by a package constant": {
			options: []nestedFixtureOption{
				replace("package demo", "package demo\n\nconst scale = 2"),
				replace("total += x + b[j]", "total += x*scale + b[j]"),
			},
			outer:      mixedRangeOuter,
			inner:      mixedIndexedInner,
			dimensions: dimensions{"a", "b", "n", "m"},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := mixedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			outer, inner := testCase.dimensions.outerSym, testCase.dimensions.innerSym
			bound := "Θ(" + analysis.NestedExpression(outer, inner) + ")/conditional"

			for _, anchor := range []string{"func Mixed(", testCase.outer} {
				result := resultAt(t, report, src, anchor)
				if got := describeBound(result); got != bound {
					t.Errorf("%s: bound = %s, want %s\n  reason: %s", anchor, got, bound, result.Reason)
				}
				if result.Time.Growth != analysis.GrowthNestedRanges {
					t.Errorf("%s: growth = %v, want the nested pair", anchor, result.Time.Growth)
				}
				if len(result.Time.Assumptions) != 1 ||
					!strings.Contains(result.Time.Assumptions[0], "shadowed") {
					t.Errorf("%s: assumptions = %v, want the one shadowing precondition",
						anchor, result.Time.Assumptions)
				}
				if result.Time.Dimension != testCase.dimensions.of(true) ||
					result.Time.InnerDimension != testCase.dimensions.of(false) {
					t.Errorf("%s: dimensions = %+v and %+v, want %+v and %+v", anchor,
						result.Time.Dimension, result.Time.InnerDimension,
						testCase.dimensions.of(true), testCase.dimensions.of(false))
				}
				if len(result.Time.Evidence) == 0 {
					t.Errorf("%s: supported bound carries no evidence", anchor)
				}
				if carriesAForeignFact(result) {
					t.Errorf("%s carries a record: %+v", anchor, result)
				}
			}

			innerResult := resultAt(t, report, src, testCase.inner)
			if got := describeBound(innerResult); got != "Θ(1 + "+inner+")/conditional" {
				t.Errorf("the inner loop: bound = %s, want Θ(1 + %s)/conditional", got, inner)
			}
			if innerResult.Time.Growth != analysis.GrowthLinear ||
				innerResult.Time.Dimension != testCase.dimensions.of(false) {
				t.Errorf("the inner loop states %+v inside %+v", innerResult.Time, innerResult.Time)
			}
			if len(innerResult.Time.Assumptions) != 1 {
				t.Errorf("the inner loop: assumptions = %v, want the one shadowing precondition",
					innerResult.Time.Assumptions)
			}
			if carriesAForeignFact(innerResult) {
				t.Errorf("the inner loop carries a record: %+v", innerResult)
			}

			for _, result := range report.Results {
				if carriesAForeignFact(result) {
					t.Errorf("the %s at line %d carries a record %+v", result.Kind,
						result.Target.Range.Start.Line, result)
				}
			}
			checkMixedDiscoveryOrder(t, report, src, testCase.outer, testCase.inner)
		})
	}
}

// checkMixedDiscoveryOrder asserts the report visits the declaration, then the outer
// loop, then the inner loop, which is the order the walk discovers them in: the
// declaration's proof runs when the walk reaches the function, and the walk keeps the
// two loop classifications the proof recorded.
func checkMixedDiscoveryOrder(t *testing.T, report analysis.Report, src, outer, inner string) {
	t.Helper()
	declLine, declColumn := positionOf(t, src, "func Mixed(")
	outerLine, outerColumn := positionOf(t, src, outer)
	innerLine, innerColumn := positionOf(t, src, inner)
	declaration, outerAt, innerAt := -1, -1, -1
	for index, result := range report.Results {
		position := [2]int{result.Target.Range.Start.Line, result.Target.Range.Start.Column}
		switch position {
		case [2]int{declLine, declColumn}:
			declaration = index
		case [2]int{outerLine, outerColumn}:
			outerAt = index
		case [2]int{innerLine, innerColumn}:
			innerAt = index
		}
	}
	if declaration < 0 || outerAt < 0 || innerAt < 0 {
		t.Fatalf("the pair is reported at %d, %d, %d, want the declaration and both loops each once",
			declaration, outerAt, innerAt)
	}
	if declaration > outerAt || outerAt > innerAt {
		t.Errorf("discovery order is %d, %d, %d, want the declaration before the outer loop "+
			"and the outer loop before the inner", declaration, outerAt, innerAt)
	}
}

// TestMixedTraversalRefusesAReceiver covers the declarations this rule leaves alone: the
// mixed pair states free functions only, so a value or a pointer receiver refuses it even
// though the pair's shape is the pair's own. The proof reads the declaration's two slice
// parameters and nothing of the receiver, so the receiver adds a value the bound never
// accounts for, and the pure indexed pair's own receiver support is untouched by it.
func TestMixedTraversalRefusesAReceiver(t *testing.T) {
	for name, receiver := range map[string]string{
		"a value receiver":   "(grid) Mixed(",
		"a pointer receiver": "(*grid) Mixed(",
	} {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(mixedFixture(), "func Mixed(", "func "+receiver, 1) +
				"\ntype grid struct{}\n"
			report, _ := analyzeSource(t, src)

			if declaration := declarationOf(t, report, "Mixed"); declaration.Time.Supported() {
				t.Errorf("the declaration with a receiver states %s", describeBound(declaration))
			}
			for _, anchor := range []string{mixedRangeOuter, mixedIndexedInner} {
				if result := resultAt(t, report, src, anchor); result.Time.Supported() {
					t.Errorf("%s states %s", anchor, describeBound(result))
				}
			}
			for _, result := range report.Results {
				if result.Indexed != nil || result.NestedRanges != nil {
					t.Errorf("the %s at line %d carries a pair record: %+v", result.Kind,
						result.Target.Range.Start.Line, result)
				}
			}
		})
	}
}

// TestMixedTraversalReferenceCounts ties the bound's two sizes to the figures a counted
// run of the mixed loops gives, over sizes the table fixes independently.
//
// Reasoning: the report states the pair's inclusive cost as Θ(1 + n·(m + 1)) with the
// inner loop's own cost Θ(1 + m), so the counted figures have to agree: the inner
// traversal is entered once per outer visit, its guard is evaluated m + 1 times under
// each and its body runs m times, so the growing part n·(m + 1) is the entries and the
// body visits together, and an empty inner slice still leaves the n entries. The counts
// come from an independent traversal of fresh slices, never from the analyzed source.
func TestMixedTraversalReferenceCounts(t *testing.T) {
	src := mixedFixture()
	report, _ := analyzeSource(t, src)
	declaration := resultAt(t, report, src, "func Mixed(")
	if declaration.Time.Expression != "1 + n·(m + 1)" {
		t.Fatalf("the declaration states %q, want 1 + n·(m + 1)", declaration.Time.Expression)
	}
	inner := resultAt(t, report, src, mixedIndexedInner)
	if inner.Time.Expression != "1 + m" {
		t.Fatalf("the inner loop states %q, want 1 + m", inner.Time.Expression)
	}

	for _, size := range []struct{ n, m int }{{0, 0}, {0, 3}, {3, 0}, {3, 5}} {
		n, m := size.n, size.m
		// The reference traversal mirrors the canonical pair over fresh slices, counting
		// the three figures separately: an inner traversal is entered once per outer
		// visit, its guard is evaluated once per body visit plus the final failed check,
		// and its body runs once per successful check.
		body, innerEntries, guardEvaluations := 0, 0, 0
		a, b := make([]int, n), make([]int, m)
		for _, x := range a {
			innerEntries++
			j := 0
			for {
				guardEvaluations++
				if j >= len(b) {
					break
				}
				body++
				_ = x + b[j]
				j++
			}
		}
		if body != n*m || innerEntries != n || guardEvaluations != n*(m+1) {
			t.Fatalf("n=%d m=%d: the counted figures are %d body visits, %d inner entries "+
				"and %d guard evaluations", n, m, body, innerEntries, guardEvaluations)
		}
		// The bound's growing part, n·(m + 1), is the counted body visits and the counted
		// inner entries together: one entry per outer visit, however short its slice, and
		// m bodies under each. The leading 1 is the setup the declaration and the outer
		// loop pay when there is nothing to enter, which no figure above counts.
		if got := body + innerEntries; got != n*(m+1) {
			t.Errorf("n=%d m=%d: the counted work reads %d and the bound's growing part reads %d",
				n, m, got, n*(m+1))
		}
	}
}

// TestMixedTraversalRefusesOtherShapes covers the negative half: every shape the rules
// do not prove states nothing.
//
// Reasoning: each fixture is the canonical pair with one thing replaced, and each
// refusal is the one premise the replaced thing invalidates: the guard, the post, the
// header, the body's writes, the body's work, the declaration's parameters, result,
// shape or premise. Every fixture type-checks except the one that deliberately carries a
// type problem, and the report says so, so the refusals are about the shape rather than
// about diagnostics the checker states on its own. A refused pair publishes neither record of either pure
// pair nor a bound of the pair's growth class, nothing rides on the pair's own
// statements, and the declaration states no bound at all. Constant-time facts for
// individual operations, and a healthy declaration beside the pair, keep their own
// results: a refusal scopes to the pair it refuses.
func TestMixedTraversalRefusesOtherShapes(t *testing.T) {
	cases := map[string]struct {
		src      string
		illTyped bool
	}{
		// The outer body must hold exactly one loop of the other kind.
		"the outer body holds a second statement": {src: mixedFixture(
			replace("\t\t}\n\t}\n\treturn total", "\t\t}\n\t\ttotal++\n\t}\n\treturn total"))},
		"a third loop is nested inside": {src: mixedFixture(
			replace("total += x + b[j]", "for _, z := range b {\n\t\t\t\ttotal += x + z\n\t\t\t}"))},
		// The indexed header's own premises: the zero start, the strict comparison,
		// the built-in len of the indexed slice and the one-step post.
		"the index starts at one": {src: mixedFixture(replace("j := 0", "j := 1"))},
		"the guard is inclusive":  {src: mixedFixture(replace("j < len(b)", "j <= len(b)"))},
		"the guard reads the outer slice": {src: mixedFixture(
			replace("j < len(b)", "j < len(a)"))},
		"the guard subtracts the other length": {src: mixedFixture(
			replace("j < len(b)", "j < len(b)-len(a)"))},
		"the post stride is two": {src: mixedFixture(replace("j++ {", "j += 2 {"))},
		"the post decrements":    {src: mixedFixture(replace("j++ {", "j-- {"))},
		// Both loops over the one slice: the roles resolve the indexed loop onto the
		// declaration's other parameter, so the guard's slice is not the indexed
		// loop's slice, and the pair's two sizes would not be two distinct lengths.
		"both loops traverse the same parameter": {src: mixedFixture(
			replace("j < len(b)", "j < len(a)"), replace("b[j]", "a[j]"))},
		// Neither loop variable may be written, however the write is spelled.
		"the body decrements the index": {src: mixedFixture(
			replace("total += x + b[j]", "j--\n\t\t\ttotal += x + b[j]"))},
		"the body writes the range value": {src: mixedFixture(
			replace("total += x + b[j]", "x = 1\n\t\t\ttotal += x + b[j]"))},
		"the body tuple-writes both loop variables": {src: mixedFixture(
			replace("total += x + b[j]", "x, j = j, x\n\t\t\ttotal += x + b[j]"))},
		"the body parenthesizes the index write": {src: mixedFixture(
			replace("total += x + b[j]", "(j) = 0\n\t\t\ttotal += x + b[j]"))},
		// The same refusal in the other nesting order: the indexed loop is outer and
		// the range loop inner, so the counter the header owns is written from the
		// range's own body, where the traversal state has to catch it either way.
		"the inner body writes the indexed counter in the reversed pair": {src: mixedFixture(
			replace("for _, x := range a {\n\t\tfor j := 0; j < len(b); j++ {",
				"for i := 0; i < len(a); i++ {\n\t\tfor _, y := range b {"),
			replace("total += x + b[j]", "i = 0\n\t\t\ttotal += a[i] * y"))},
		// The one admitted element access is the indexed slice at the indexed loop's
		// own index: another slice, another index, the range key and the value as an
		// index are each refused.
		"the body reads the outer slice at the inner index": {src: mixedFixture(
			replace("total += x + b[j]", "total += x + a[j]"))},
		"the body reads the outer key as an index": {src: mixedFixture(
			replace(mixedRangeOuter, "for i, x := range a {"),
			replace("total += x + b[j]", "total += x + b[i]"))},
		"the body reads the value as an index": {src: mixedFixture(
			replace("total += x + b[j]", "total += b[x]"))},
		// The traversal must complete, and every visit is fixed scalar work that
		// cannot panic: a branch, a call and a division each leave that premise.
		"the body exits early": {src: mixedFixture(
			replace("total += x + b[j]", "if x == 0 {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\ttotal += x + b[j]"))},
		"the body calls a function": {src: mixedFixture(
			replace("total += x + b[j]", "total += helper(x)"),
			replace("\treturn total\n}", "\treturn total\n}\n\nfunc helper(x int) int { return x }"))},
		"the body divides": {src: mixedFixture(replace("total += x + b[j]", "total += x / b[j]"))},
		"the body shifts":  {src: mixedFixture(replace("total += x + b[j]", "total += x << b[j]"))},
		"the body reads a package variable": {src: mixedFixture(
			replace("package demo", "package demo\n\nvar scale = 2"),
			replace("total += x + b[j]", "total += x*scale + b[j]"))},
		// Neither parameter may be rebound or resliced, in the body or before the
		// pair, and the pair is the whole body, so a fourth statement refuses it.
		"the body reslices the indexed slice": {src: mixedFixture(
			replace("total += x + b[j]", "b = b[:1]\n\t\t\ttotal += x + b[j]"))},
		"the body rebinds the ranged slice": {src: mixedFixture(
			replace("total += x + b[j]", "a = a[:1]\n\t\t\ttotal += x + b[j]"))},
		"a statement precedes the pair": {src: mixedFixture(
			replace("total := 0", "total := 0\n\tseen := 0\n\t_ = seen"))},
		// The pair traverses the declaration's two distinct plain []int parameters:
		// one slice, an alias of the slice type and a named slice type each state
		// less, and both loops over one slice states nothing about a pair.
		"the declaration takes one slice parameter": {src: mixedFixture(
			replace("a, b []int", "a []int"), replace("j < len(b)", "j < len(a)"),
			replace("b[j]", "a[j]"))},
		"a parameter is an alias of the slice type": {src: mixedFixture(
			replace("package demo", "package demo\n\ntype ints = []int"),
			replace("a, b []int", "a, b ints"))},
		"a parameter is a named slice type": {src: mixedFixture(
			replace("package demo", "package demo\n\ntype numbers []int"),
			replace("a, b []int", "a, b numbers"))},
		// The declaration's own premises: the accumulator, the result, the health of
		// the declaration and its genericity.
		"the accumulator does not start at zero": {src: mixedFixture(replace("total := 0", "total := 1"))},
		"the return hands back something else":   {src: mixedFixture(replace("return total", "return len(a)"))},
		"the declaration has a type problem": {
			src:      mixedFixture(replace("total := 0", "unused := total")),
			illTyped: true,
		},
		"the declaration is generic": {src: mixedFixture(
			replace("func Mixed(a, b []int) int {", "func Mixed[T any](a, b []int) int {"))},
		"the receiver is generic": {src: mixedFixture(
			replace("func Mixed(", "func (box[T]) Mixed("),
			replace("\treturn total\n}", "\treturn total\n}\n\ntype box[T any] struct{}"))},
		// The indexed length is only the built-in's: a package-level len that shadows
		// it reads as an ordinary call and the guard states no length premise.
		"the package shadows len": {src: mixedFixture(
			replace("package demo", "package demo\n\nfunc len([]int) int { return 3 }"))},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped != testCase.illTyped {
				t.Fatalf("type diagnostics = %v, want ill-typed %v", report.TypeErrors, testCase.illTyped)
			}
			declaration := declarationOf(t, report, "Mixed")
			span := declaration.Target.Range
			for _, result := range report.Results {
				if result.Indexed != nil || result.NestedRanges != nil {
					t.Errorf("the %s at line %d carries a pair record: %+v", result.Kind,
						result.Target.Range.Start.Line, result)
				}
				if result.Time.Growth == analysis.GrowthNestedRanges {
					t.Errorf("the %s at line %d states the pair's growth: %s", result.Kind,
						result.Target.Range.Start.Line, describeBound(result))
				}
				inPair := result.Target.Range.Start.Line >= span.Start.Line &&
					result.Target.Range.End.Line <= span.End.Line
				if inPair && carriesAForeignFact(result) {
					t.Errorf("the %s at line %d carries a record: %+v", result.Kind,
						result.Target.Range.Start.Line, result)
				}
			}
			if declaration.Time.Supported() {
				t.Errorf("the refused pair states %s", describeBound(declaration))
			}
		})
	}
}

// TestMixedTraversalKeepsHealthyNeighbors covers the file beside a refusal: the mixed
// pair states nothing, and an independent plain traversal in the same file keeps its
// established bound, because a refusal scopes to the declaration it refuses.
func TestMixedTraversalKeepsHealthyNeighbors(t *testing.T) {
	src := mixedFixture(
		replace("j < len(b)", "j <= len(b)")) +
		"\nfunc Healthy(xs []int) int {\n\ttotal := 0\n\tfor _, x := range xs {\n\t\ttotal += x\n\t}\n\treturn total\n}\n"
	report, _ := analyzeSource(t, src)

	if declaration := resultAt(t, report, src, "func Mixed("); declaration.Time.Supported() {
		t.Errorf("the refused pair states %s", describeBound(declaration))
	}
	healthy := resultAt(t, report, src, "func Healthy(")
	if got := describeBound(healthy); got != "Θ(1 + n)/established" {
		t.Errorf("the healthy neighbor states %s, want Θ(1 + n)/established", got)
	}
}
