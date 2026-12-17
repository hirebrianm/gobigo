package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// decrementBody writes the admitted reference shape over one function and parameter name: a
// base case that returns at once, and one closing return of that parameter combined with one
// call of this same function on one less. vary substitutes one part of it, so every case below
// stays a single difference from the reference.
func decrementBody(name, parameter string) string {
	return "if " + parameter + " <= 1 {\n\t\treturn 1\n\t}\n\treturn " + parameter + " * " +
		name + "(" + parameter + "-1)"
}

var decrementReference = decrementBody("Factorial", "n")

func decrementFile(parameter string) string {
	return "package demo\n\n" + wrapRecursion("Factorial("+parameter+" int) int",
		decrementBody("Factorial", parameter))
}

func vary(body, old, new string) string { return strings.Replace(body, old, new, 1) }

func TestDecrementRecursionStatesItsBoundAndItsFrames(t *testing.T) {
	cases := []struct{ signature, body, name, symbol, definition string }{
		{"Factorial(n int) int", decrementReference, "Factorial", "N", "N = max(0, n)"},
		{"Sum(n int) int", vary(decrementBody("Sum", "n"), "n *", "n +"), "Sum", "N", "N = max(0, n)"},
		{"Product(n int) int", vary(decrementBody("Product", "n"), "return 1", "return 0"), "Product", "N", "N = max(0, n)"},
		{"Count(n int) int", vary(vary(decrementBody("Count", "n"), "n *", "1 +"), "return 1", "return 0"),
			"Count", "N", "N = max(0, n)"},
		{"Steps(size int) int", decrementBody("Steps", "size"), "Steps", "N", "N = max(0, size)"},
		{"Factorial(N int) int", decrementBody("Factorial", "N"), "Factorial", "M", "M = max(0, N)"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+
				wrapRecursion(testCase.signature, testCase.body))
			result := declarationOf(t, report, testCase.name)
			space := result.Space
			if !result.Time.Supported() || space == nil || !space.Supported() || space.Stack == nil {
				t.Fatalf("the declaration states no bound or no supported record:\n%s",
					dumpResults(report))
			}
			if got := describeBound(result); got != "Θ(1 + "+testCase.symbol+")/established" {
				t.Errorf("bound = %s, want the established linear bound", got)
			}
			if dimension := result.Time.Dimension; dimension.Symbol != testCase.symbol ||
				dimension.Definition != testCase.definition || result.Time.Growth != analysis.GrowthLinear ||
				len(result.Time.Assumptions) != 0 || !strings.Contains(result.Reason, "per invocation") {
				t.Errorf("the bound is not the linear one over %q: %+v\n%s", testCase.symbol,
					result.Time.Dimension, result.Reason)
			}
			for name, measure := range map[string]analysis.Bound{
				"additional space": space.Additional, "stack space": *space.Stack,
			} {
				if measure.Kind != analysis.Theta || measure.Expression != "1 + "+testCase.symbol ||
					measure.Growth != analysis.GrowthLinear ||
					measure.Certainty != analysis.CertaintyEstablished || len(measure.Assumptions) != 0 ||
					measure.Dimension.Symbol != testCase.symbol ||
					measure.InnerDimension != (analysis.Dimension{}) || len(measure.Evidence) == 0 ||
					!measure.Supported() {
					t.Errorf("%s = %+v, want Θ(1 + %s) linear and established over its own size",
						name, measure, testCase.symbol)
				}
			}
			wantMeasure(t, "output space", space.Output)
			if space.Total != nil || space.CumulativeAllocation != nil || space.Scope != analysis.SpaceScope {
				t.Errorf("the record states a total, an allocation or the wrong scope: %+v", space)
			}
			// The size's own definition belongs to the size field, not to the evidence.
			evidence := strings.Join(space.Evidence, " ")
			for _, fact := range []string{"each non-base frame waits for its child",
				"one fixed-width operation",
				"the base frame has no child", "max(1, " + testCase.symbol + ")", "including the base",
				"fixed size", "Θ(1 + " + testCase.symbol + ")", "output is Θ(1)",
				"predicts no physical stack bytes"} {
				if !strings.Contains(evidence, fact) {
					t.Errorf("the space evidence does not state %q:\n%s", fact, evidence)
				}
			}
			if strings.Contains(evidence, testCase.symbol+" = max(") ||
				!slices.Equal(space.Evidence, space.Stack.Evidence) {
				t.Errorf("the space evidence restates the size or disagrees with the stack:\n%q",
					space.Evidence)
			}
			if !analysis.StackTimeMatches(result.Time, space.Stack.Dimension) {
				t.Error("the time bound and the stack measure are not the one pair")
			}
			descent := strings.Join(result.Time.Evidence, " ")
			for _, fact := range []string{"the guard and argument use its parameter", " - 1) + Θ(1)",
				"strictly decreases", "may wrap", "after all recursive calls"} {
				if !strings.Contains(descent, fact) {
					t.Errorf("the time evidence does not state %q:\n%s", fact, descent)
				}
			}
			if result.Halving != nil || result.Trips != nil || result.Cumulative != nil ||
				result.Indexed != nil || result.Triangular != nil {
				t.Error("the declaration carries a count or a record the rule does not establish")
			}
		})
	}
}

func TestDecrementRecursionRefusalsStayUnknown(t *testing.T) {
	const step = "func Step(n int) int {\n\treturn n / 2\n}\n\n"
	plain := "Factorial(n int) int"
	cases := []struct{ label, preamble, signature, body string }{
		{"a different threshold", "", plain, vary(decrementReference, "n <= 1", "n <= 2")},
		{"a different comparison", "", plain, vary(decrementReference, "n <= 1", "n < 1")},
		{"a guard with an initializer", "", plain,
			"if n := n - 1; n <= 1 {\n\t\treturn 1\n\t}\n\treturn n * Factorial(n-1)"},
		{"an else on the guard", "", plain,
			"if n <= 1 {\n\t\treturn 1\n\t} else {\n\t\treturn n * Factorial(n-1)\n\t}"},
		{"a base case of two", "", plain, vary(decrementReference, "return 1", "return 2")},
		{"an empty base-case branch", "", plain, vary(decrementReference, "return 1", "")},
		{"an added statement", "", plain, "total := 0\n\t_ = total\n\t" + decrementReference},
		{"a statement after the step", "", plain, decrementReference + "\n\treturn 1"},
		{"a descent of two", "", plain, vary(decrementReference, "n-1", "n-2")},
		{"a halved argument", "", plain, vary(decrementReference, "n-1", "n/2")},
		{"an argument that does not descend", "", plain, vary(decrementReference, "n-1", "n")},
		{"a wider argument expression", "", plain, vary(decrementReference, "n-1", "n-1 + 0")},
		{"a parenthesized argument", "", plain, vary(decrementReference, "n-1", "(n-1)")},
		{"a subtraction outside the call", "", plain, vary(decrementReference, "n *", "n -")},
		{"constant times the call", "", plain, vary(decrementReference, "n *", "1 *")},
		{"foreign step", "var width int\n", plain, vary(decrementReference, "n-1", "width-1")},
		{"foreign summand", "var width int\n", plain, vary(decrementReference, "n *", "width +")},
		{"two calls", "", plain, vary(decrementReference, "n *", "Factorial(n-1) +")},
		{"a literal factor", "", plain, vary(decrementReference, "n *", "2 *")},
		{"a parenthesized callee", "", plain, vary(decrementReference, "Factorial(n-1)", "(Factorial)(n-1)")},
		{"a call of another function of this file", step, plain,
			vary(decrementReference, "Factorial(n-1)", "Step(n-1)")},
		{"a call of a variable that holds a function", step + "var step = Step\n\n", plain,
			vary(decrementReference, "Factorial(n-1)", "step(n-1)")},
		{"a guard over a package variable of the same name", "var n int\n\n", "Factorial(other int) int",
			"if n <= 1 {\n\t\treturn 1\n\t}\n\treturn other * Factorial(other-1)"},
		{"a step over a package variable", "var width int\n\n", plain,
			"if width <= 1 {\n\t\treturn 1\n\t}\n\treturn width * Factorial(width-1)"},
		{"a receiver", "type box struct{}\n\n", "(b box) Factorial(n int) int",
			vary(decrementReference, "Factorial(n-1)", "b.Factorial(n-1)")},
		{"a second parameter", "", "Factorial(n, m int) int",
			vary(decrementReference, "Factorial(n-1)", "Factorial(n-1, m)")},
		{"a named result", "", "Factorial(n int) (value int)", decrementReference},
		{"a float parameter", "", "Factorial(n float64) float64", decrementReference},
		{"a float result", "", "Factorial(n int) float64",
			"if n <= 1 {\n\t\treturn 1\n\t}\n\treturn float64(n) * Factorial(n-1)"},
		{"a named integer parameter", "type count int\n\n", "Factorial(n count) count",
			decrementReference},
	}
	for _, testCase := range cases {
		t.Run(testCase.label, func(t *testing.T) {
			source := "package demo\n\n" + testCase.preamble +
				wrapRecursion(testCase.signature, testCase.body)
			report, _ := analyzeSource(t, source)
			result := declarationOf(t, report, "Factorial")
			if result.Time.Supported() || result.Reason == "" {
				t.Errorf("refused shape earned %s or no reason:\n%s", describeBound(result), source)
			}
			if report.IllTyped {
				t.Errorf("the case is ill typed, so the refusal is not the shape alone:\n%v",
					report.TypeErrors)
			}
			if space := result.Space; space != nil && space.Stack != nil {
				t.Errorf("refused shape states a stack measure:\n%s", dumpResults(report))
			}
		})
	}
}

// overSize states both growing measures in one size, which is how a record is handed a size
// no decrement proof states.
func overSize(dimension analysis.Dimension) func(*analysis.Space) {
	return func(s *analysis.Space) {
		expression := "1 + " + dimension.Symbol
		s.Additional.Dimension, s.Stack.Dimension = dimension, dimension
		s.Additional.Expression, s.Stack.Expression = expression, expression
	}
}

func TestSpaceSupportedRefusesMixedDecrementRecords(t *testing.T) {
	proved, _ := analyzeSource(t, decrementFile("n"))
	coherent := declarationOf(t, proved, "Factorial").Space
	if coherent == nil || !coherent.Supported() {
		t.Fatalf("the proved record reads as unsupported:\n%s", dumpResults(proved))
	}
	// Each case mutates its own copy, stack and all, so no case can edit the next one.
	fresh := func() analysis.Space {
		record, stack := *coherent, *coherent.Stack
		record.Stack = &stack
		return record
	}
	logarithmic, text := analysis.GrowthLogarithmic, "1 + log₂ N"
	halvingSize := analysis.Dimension{Name: "n", Symbol: "N", Definition: "N = max(1, n)"}
	lengthSize := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
	unclamped := analysis.Dimension{Name: "n", Symbol: "N", Definition: "N = n"}
	owningName := analysis.Dimension{Name: "N", Symbol: "N", Definition: "N = max(0, N)"}
	blankName := analysis.Dimension{Name: "_", Symbol: "N", Definition: "N = max(0, _)"}
	keywordName := analysis.Dimension{Name: "for", Symbol: "N", Definition: "N = max(0, for)"}
	cases := []struct {
		name    string
		corrupt func(*analysis.Space)
	}{
		{"missing stack", func(s *analysis.Space) { s.Stack = nil }},
		{"stack in the logarithmic class", func(s *analysis.Space) {
			s.Stack.Growth, s.Stack.Expression = logarithmic, text
		}},
		{"additional in the logarithmic class", func(s *analysis.Space) {
			s.Additional.Growth, s.Additional.Expression = logarithmic, text
		}},
		{"both measures over the halving size", overSize(halvingSize)},
		{"both measures over a len size", overSize(lengthSize)},
		{"both measures over an unclamped size", overSize(unclamped)},
		{"a symbol that collides with the parameter", overSize(owningName)},
		{"a blank parameter", overSize(blankName)},
		{"a keyword parameter", overSize(keywordName)},
		{"stack expression disagrees", func(s *analysis.Space) { s.Stack.Expression = "N" }},
		{"stack carries an inner size", func(s *analysis.Space) {
			s.Stack.InnerDimension = analysis.Dimension{Name: "m", Symbol: "m"}
		}},
		{"stack conditional", func(s *analysis.Space) {
			s.Stack.Certainty, s.Stack.Assumptions = analysis.CertaintyConditional, []string{"fixed"}
		}},
		{"stack is an upper bound", func(s *analysis.Space) { s.Stack.Kind = analysis.BigO }},
		{"stack kind is not a named relation", func(s *analysis.Space) { s.Stack.Kind = analysis.Kind(99) }},
		{"stack carries no evidence", func(s *analysis.Space) { s.Stack.Evidence = nil }},
		{"additional carries a total", func(s *analysis.Space) { s.Total = &s.Additional }},
		{"additional carries an allocation", func(s *analysis.Space) { s.CumulativeAllocation = &s.Additional }},
		{"output is not constant", func(s *analysis.Space) { s.Output.Growth = analysis.GrowthLinear }},
		{"output carries no evidence", func(s *analysis.Space) { s.Output.Evidence = nil }},
		{"no joint evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"foreign scope", func(s *analysis.Space) { s.Scope = "one execution of this statement" }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			record := fresh()
			testCase.corrupt(&record)
			if record.Supported() {
				t.Error("the record reads as supported, want it refused")
			}
		})
	}
}

func TestStackTimeMatchesRequiresOneClassAndOneSize(t *testing.T) {
	halving, _ := analyzeSource(t, "package demo\n\n"+
		wrapRecursion("Depth(n int) int", "if n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(n/2)"))
	depth := declarationOf(t, halving, "Depth").Time
	factorial, _ := analyzeSource(t, decrementFile("n"))
	result := declarationOf(t, factorial, "Factorial")
	decrement, dimension := result.Time, result.Time.Dimension
	for _, testCase := range []struct {
		label   string
		bound   analysis.Bound
		size    analysis.Dimension
		matches bool
	}{
		{"the decrement pair", decrement, dimension, true},
		{"the halving pair", depth, depth.Dimension, true},
		{"a halving bound over a decrement size", depth, dimension, false},
		{"a decrement bound over a halving size", decrement, depth.Dimension, false},
		{"a decrement bound over a length size", decrement,
			analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}, false},
		{"a decrement bound over no size", decrement, analysis.Dimension{}, false},
		{"a decrement bound over an unclamped size", decrement,
			analysis.Dimension{Name: "n", Symbol: "N", Definition: "N = n"}, false},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			if got := analysis.StackTimeMatches(testCase.bound, testCase.size); got != testCase.matches {
				t.Errorf("StackTimeMatches = %v, want %v", got, testCase.matches)
			}
		})
	}
}

func TestDecrementRecursionStaysWithinItsOwnInvocation(t *testing.T) {
	report, _ := analyzeSource(t, "package demo\n\n"+wrapRecursion("Factorial(n int) int",
		decrementReference)+"\nfunc Scaled(n int) int {\n\treturn Factorial(n) * 2\n}\n")
	if got := describeBound(declarationOf(t, report, "Factorial")); !strings.HasPrefix(got, "Θ(1 + N)") {
		t.Errorf("Factorial bound = %s, want the linear bound", got)
	}
	if caller := declarationOf(t, report, "Scaled"); caller.Time.Supported() {
		t.Errorf("the caller was upgraded: %s\n%s", describeBound(caller), caller.Reason)
	}
	var sites int
	for _, result := range report.Results {
		if !strings.Contains(result.Reason, "the call to Factorial") {
			continue
		}
		sites++
		if result.Time.Supported() {
			t.Errorf("%v at line %d claims a bound over the recursive call:\n%s", result.Kind,
				result.Target.Range.Start.Line, result.Reason)
		}
	}
	if sites == 0 {
		t.Error("no result reports the recursive call as unsupported")
	}
	pair, _ := analyzeSource(t, "package demo\n\n"+
		wrapRecursion("Even(n int) int", vary(decrementBody("Even", "n"), "Even(n-1)", "Odd(n-1)"))+
		"\n"+wrapRecursion("Odd(n int) int", vary(decrementBody("Odd", "n"), "Odd(n-1)", "Even(n-1)")))
	for _, name := range []string{"Even", "Odd"} {
		if result := declarationOf(t, pair, name); result.Time.Supported() {
			t.Errorf("%s earned a bound: %s\n%s", name, describeBound(result), result.Reason)
		}
	}
}
