package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// lowerBoundFixture is the canonical half-open lower-bound search, with each case's
// substitutions applied in order.
func lowerBoundFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Position(xs []int, key int) int {
	lo, hi := 0, len(xs)
	for lo < hi {
		m := lo + (hi-lo)/2
		if xs[m] < key {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

func TestLowerBoundTime(t *testing.T) {
	const collision = `package demo
func Position(n []int, m int) int {
	N, M := 0, len(n)
	for N < M {
		k := N + (M-N)/2
		if n[k] < m { N = k + 1 } else { M = k }
	}
	return N
}
`
	for _, tc := range []struct{ src, parameter, symbol string }{
		{lowerBoundFixture(), "xs", "n"},
		{collision, "n", "L"},
	} {
		t.Run(tc.symbol, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			decl := resultAt(t, report, tc.src, "func Position(")
			loop := resultAt(t, report, tc.src, "for ")
			want := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol,
				Definition: tc.symbol + " = len(" + tc.parameter + ")"}
			for _, r := range []analysis.Result{decl, loop} {
				b := r.Time
				if report.IllTyped || !b.ValidLowerBoundTime() || b.Dimension != want ||
					b.Expression != "1 + log₂(1 + "+tc.symbol+")" || b.Assumptions[0] != scanLenPrecondition {
					t.Fatalf("unexpected search bound:\n%s", dumpResults(report))
				}
				evidence := strings.Join(b.Evidence, " ")
				for _, term := range []string{"empty slice", "floor(w/2)", "floor((w-1)/2)", "equal keys"} {
					if !strings.Contains(evidence, term) {
						t.Errorf("missing %q in %s", term, evidence)
					}
				}
				if strings.Contains(evidence, "setup") != (r.Kind == analysis.TargetFunction) {
					t.Errorf("wrong scope for %s: %s", r.Kind, evidence)
				}
			}
			if &decl.Time.Evidence[0] == &loop.Time.Evidence[0] || &decl.Time.Assumptions[0] == &loop.Time.Assumptions[0] {
				t.Error("the loop and declaration share mutable proof data")
			}
			for _, r := range report.Results {
				if carriesAForeignFact(r) || (r.Time.Growth == analysis.GrowthLogarithmic &&
					r.Target != decl.Target && r.Target != loop.Target) {
					t.Errorf("unexpected result:\n%s", dumpResults(report))
				}
			}
		})
	}
}

func TestLowerBoundRefusesNeighbouringShapes(t *testing.T) {
	testCases := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"an inclusive guard", []nestedFixtureOption{replace("for lo < hi {", "for lo <= hi {")}},
		{"a reversed guard", []nestedFixtureOption{replace("for lo < hi {", "for hi < lo {")}},
		{"a guard over another object", []nestedFixtureOption{replace("for lo < hi {", "for lo < key {")}},
		{"a loop initialiser", []nestedFixtureOption{replace("for lo < hi {", "for _ = key; lo < hi; {")}},
		{"a loop post statement", []nestedFixtureOption{replace("for lo < hi {", "for ; lo < hi; lo++ {")}},
		{"the overflow-prone midpoint", []nestedFixtureOption{
			replace("(hi-lo)/2", "(lo+hi)/2"),
		}},
		{"a midpoint off the low endpoint", []nestedFixtureOption{
			replace("m := lo +", "m := hi +"),
		}},
		{"another divisor", []nestedFixtureOption{replace("(hi-lo)/2", "(hi-lo)/3")}},
		{"an extra operation in the midpoint", []nestedFixtureOption{
			replace("m := lo + (hi-lo)/2", "m := lo + (hi-lo)/2 + 0"),
		}},
		{"a statement before the midpoint", []nestedFixtureOption{
			replace("m := lo +", "_ = key\n\t\tm := lo +"),
		}},
		{"another comparison operator", []nestedFixtureOption{replace("xs[m] < key", "xs[m] <= key")}},
		{"a reversed comparison", []nestedFixtureOption{replace("xs[m] < key", "key > xs[m]")}},
		{"an element of another index", []nestedFixtureOption{replace("xs[m] < key", "xs[lo] < key")}},
		{"another target", []nestedFixtureOption{replace("xs[m] < key", "xs[m] < hi")}},
		{"an if with an initialiser", []nestedFixtureOption{
			replace("if xs[m] < key {", "if _ = 0; xs[m] < key {"),
		}},
		{"a missing else", []nestedFixtureOption{replace("\t\t} else {\n\t\t\thi = m\n\t\t}", "\t\t}")}},
		{"a second update in the first branch", []nestedFixtureOption{
			replace("lo = m + 1", "lo = m + 1\n\t\t\tkey++"),
		}},
		{"another stride", []nestedFixtureOption{replace("lo = m + 1", "lo = m + 2")}},
		{"a move without arithmetic", []nestedFixtureOption{replace("lo = m + 1", "lo = m")}},
		{"a branch moving the other endpoint", []nestedFixtureOption{replace("hi = m", "lo = m")}},
		{"a nonshrinking else", []nestedFixtureOption{replace("hi = m", "hi = hi")}},
		{"an else that adds", []nestedFixtureOption{replace("hi = m", "hi = m + 1")}},
		{"a second statement in the else", []nestedFixtureOption{
			replace("hi = m", "hi = m\n\t\t\tkey++"),
		}},
		{"a call instead of a comparison", []nestedFixtureOption{
			replace("if xs[m] < key {", "if helper(xs, m) {"),
			replace("package demo", "package demo\n\nfunc helper(xs []int, m int) bool { return m < len(xs) }\n"),
		}},
		{"an unparenthesized difference", []nestedFixtureOption{
			replace("(hi-lo)/2", "hi-lo/2"),
		}},
		{"a cap instead of len", []nestedFixtureOption{replace("len(xs)", "cap(xs)")}},
		{"a length of another slice", []nestedFixtureOption{
			replace("package demo", "package demo\n\nvar other []int\n"),
			replace("len(xs)", "len(other)"),
		}},
		{"another opening literal", []nestedFixtureOption{replace("lo, hi := 0,", "lo, hi := 1,")}},
		{"the endpoints in two statements", []nestedFixtureOption{
			replace("lo, hi := 0, len(xs)", "lo := 0\n\thi := len(xs)"),
		}},
		{"a statement after the loop", []nestedFixtureOption{
			replace("\treturn lo\n}", "\t_ = hi\n\treturn lo\n}"),
		}},
		{"a trailing statement after the return", []nestedFixtureOption{
			replace("\treturn lo\n}", "\treturn lo\n\treturn lo\n}"),
		}},
		{"another closing return", []nestedFixtureOption{replace("\treturn lo\n}", "\treturn hi\n}")}},
		{"a named result", []nestedFixtureOption{replace(") int {", ") (pos int) {")}},
		{"a third parameter", []nestedFixtureOption{replace("key int) int", "key int, extra int) int")}},
		{"a named slice type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype ints []int\n"),
			replace("xs []int", "xs ints"),
		}},
		{"a method", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype demo struct{}\n"),
			replace("func Position(", "func (box demo) Position("),
		}},
		{"a generic declaration", []nestedFixtureOption{replace("func Position(", "func Position[T any](")}},
		{"the search in a closure", []nestedFixtureOption{
			replace("func Position(xs []int, key int) int {", "var position = func(xs []int, key int) int {"),
			replace("\treturn lo\n}", "\treturn lo\n}\n\nvar _ = position\n"),
		}},
		// The midpoint shadows the target parameter by the same name, so every
		// reference below the loop denotes the local and not the parameter. The
		// binding checks compare objects, not names, and refuse the shape.
		{"a midpoint that shadows the target", []nestedFixtureOption{
			replace("m := lo + (hi-lo)/2", "key := lo + (hi-lo)/2"),
			replace("xs[m] < key", "xs[key] < key"),
			replace("lo = m + 1", "lo = key + 1"),
			replace("hi = m", "hi = key"),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			src := lowerBoundFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Time.Growth == analysis.GrowthLogarithmic {
					t.Errorf("a %s carries a logarithmic bound:\n%s", result.Kind, dumpResults(report))
				}
			}
		})
	}
}

func TestLowerBoundRefusesIllTypedEvidence(t *testing.T) {
	src := lowerBoundFixture(replace("key int", "xs int"))
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture was expected not to type check:\n%v", report.TypeErrors)
	}
	for _, result := range report.Results {
		if result.Time.Growth == analysis.GrowthLogarithmic {
			t.Errorf("the ill typed declaration states a logarithmic bound:\n%s", dumpResults(report))
		}
	}
}
