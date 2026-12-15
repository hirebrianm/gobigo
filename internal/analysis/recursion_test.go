package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// recursionFixture is the reference shape the rule admits: a base case that returns at
// once and one closing return of one plus the call of the same function on half of the
// declaration's own parameter.
const recursionFixture = `package demo

// Depth counts the halvings of n down to one.
func Depth(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Depth(n/2)
}
`

// recursionBody is the same shape's body on its own, so a refusal case can differ from
// it in exactly one part.
const recursionBody = "if n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(n/2)"

// wrapRecursion writes one signature and body into a file, which is how a refusal stays
// a single difference from the reference shape.
func wrapRecursion(signature, body string) string {
	return "func " + signature + " {\n\t" + body + "\n}\n"
}

// TestHalvingRecursionIsLogarithmicPerInvocation covers the accepted shape and the
// renamings the rule allows.
//
// Reasoning: the guard returns at once for every value at or below one, and every other
// value is halved into a strictly smaller positive argument, so the recurrence is
// T(n) = T(⌊n/2⌋) + Θ(1) over a constant base and unrolls into ⌊log₂ N⌋ edges plus the
// invocation that closes them. The bound is that function of the input value clamped at
// one, established and unconditional, and it belongs to one invocation of the
// declaration. Nothing else rides along: no loop count and no halving record.
func TestHalvingRecursionIsLogarithmicPerInvocation(t *testing.T) {
	const renamed = `package demo

// Levels counts the halvings of size down to one.
func Levels(size int) int {
	if size <= 1 {
		return 0
	}
	return 1 + Levels(size/2)
}
`
	const owning = `package demo

func Depth(N int) int {
	if N <= 1 {
		return 0
	}
	return 1 + Depth(N/2)
}
`
	cases := map[string]struct {
		src        string
		name       string
		symbol     string
		definition string
	}{
		"the reference shape": {src: recursionFixture, name: "Depth", symbol: "N",
			definition: "N = max(1, n)"},
		"a renamed function and parameter": {src: renamed, name: "Levels", symbol: "N",
			definition: "N = max(1, size)"},
		"a parameter that already owns the symbol": {src: owning, name: "Depth", symbol: "M",
			definition: "M = max(1, N)"},
	}
	for label, testCase := range cases {
		t.Run(label, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			result := declarationOf(t, report, testCase.name)
			if !result.Time.Supported() {
				t.Fatalf("bound is unknown: %s", result.Reason)
			}
			if got := describeBound(result); got != "Θ(1 + log₂ "+testCase.symbol+")/established" {
				t.Errorf("bound = %s, want the established logarithmic bound", got)
			}
			if result.Time.Growth != analysis.GrowthLogarithmic {
				t.Errorf("growth = %v, want logarithmic", result.Time.Growth)
			}
			dimension := result.Time.Dimension
			if dimension.Symbol != testCase.symbol || dimension.Definition != testCase.definition {
				t.Errorf("dimension = %+v, want symbol %q and definition %q", dimension,
					testCase.symbol, testCase.definition)
			}
			if len(result.Time.Assumptions) != 0 || len(result.Time.Evidence) == 0 {
				t.Errorf("bound carries %d assumptions and %d evidence clauses",
					len(result.Time.Assumptions), len(result.Time.Evidence))
			}
			if !strings.Contains(result.Reason, "per invocation") {
				t.Errorf("reason does not state the scope:\n%s", result.Reason)
			}
			// No count rides along with a bound. The storage record is the proof's own
			// and is checked where the three measures are stated.
			if result.Halving != nil || result.Trips != nil || result.Cumulative != nil {
				t.Errorf("the declaration carries a count the rule does not establish: halving %v trips %v "+
					"cumulative %v", result.Halving, result.Trips, result.Cumulative)
			}
		})
	}
}

// refusal is one shape the rule must not lift, named by the declarations that make its
// body legal Go and by the signature and body that break the shape.
type refusal struct {
	preamble  string
	signature string
	body      string
	name      string
	// wantTypeErrors reports that the case is expected to be ill typed, which only
	// the deliberately malformed call is. Every other case is legal Go and is
	// refused by the shape alone, so a pass cannot rest on a type error.
	wantTypeErrors bool
}

// TestHalvingRecursionRefusalsStayUnknown covers every shape the rule refuses.
//
// Reasoning: each case breaks one part of the shape, so an acceptance would have to rest
// on something other than the two statements and the checker's own objects. The
// declaration keeps whatever the ordinary composition reports, which is unknown for every
// one of them.
func TestHalvingRecursionRefusalsStayUnknown(t *testing.T) {
	cases := map[string]refusal{
		"a different threshold":                 {body: with("n <= 2")},
		"a guard that increments the parameter": {body: with("n++; n <= 1")},
		"an empty else before the closing step": {
			body: strings.Replace(recursionBody, "}", "} else {}", 1),
		},
		"a different comparison":         {body: with("n < 1")},
		"a comparison that never guards": {body: with("n >= 1")},
		"a guard with an initializer": {body: "if n := n - 1; n <= 1 {\n\t\treturn 0\n\t}\n\t" +
			"return 1 + Depth(n/2)"},
		"a wrong base-case integer":  {body: strings.Replace(recursionBody, "return 0", "return 1", 1)},
		"an added statement":         {body: "total := 0\n\t_ = total\n\t" + recursionBody},
		"a statement after the step": {body: recursionBody + "\n\treturn 1"},
		"an else on the guard":       {body: "if n <= 1 {\n\t\treturn 0\n\t} else {\n\t\treturn 1 + Depth(n/2)\n\t}"},
		"an empty base-case branch":  {body: strings.Replace(recursionBody, "return 0", "", 1)},
		"a nested base case": {body: strings.Replace(recursionBody, "return 0",
			"if n == 0 {\n\t\t\treturn 0\n\t\t}", 1)},
		"a second statement in the base-case branch": {body: strings.Replace(recursionBody, "return 0",
			"total := n\n\t\t\t_ = total\n\t\t\treturn 0", 1)},
		"a guard over a package variable of the same name": {
			preamble:  "var n int\n\n",
			signature: "Depth(other int) int",
			body:      "if n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(other/2)",
		},
		"a step over a package variable": {
			preamble: "var width int\n\n",
			body:     strings.Replace(recursionBody, "n/2", "width/2", 1),
		},
		"a different divisor":                    {body: strings.Replace(recursionBody, "n/2", "n/3", 1)},
		"a multiplication instead of a division": {body: strings.Replace(recursionBody, "n/2", "n*2", 1)},
		"a changed summand":                      {body: strings.Replace(recursionBody, "return 1 +", "return 2 +", 1)},
		"a different operator in the step":       {body: strings.Replace(recursionBody, "return 1 +", "return 1 -", 1)},
		"a wider argument expression":            {body: strings.Replace(recursionBody, "n/2", "n/2 + 0", 1)},
		"a call of another function of this file": {
			preamble: "func Step(n int) int {\n\treturn n / 2\n}\n\n",
			body:     strings.Replace(recursionBody, "Depth(n/2)", "Step(n/2)", 1),
		},
		"a call of a variable that holds a function": {
			preamble: "func Step(n int) int {\n\treturn n / 2\n}\n\nvar step = Step\n\n",
			body:     strings.Replace(recursionBody, "Depth(n/2)", "step(n/2)", 1),
		},
		"a parenthesized callee": {body: strings.Replace(recursionBody, "Depth(n/2)", "(Depth)(n/2)", 1)},
		"a parenthesized call":   {body: strings.Replace(recursionBody, "Depth(n/2)", "(Depth(n / 2))", 1)},
		"a receiver": {
			preamble:  "type box struct{}\n\n",
			signature: "(b box) Depth(n int) int",
			body:      strings.Replace(recursionBody, "Depth(n/2)", "b.Depth(n/2)", 1),
		},
		"a second parameter": {
			signature: "Depth(n, m int) int",
			body:      strings.Replace(recursionBody, "Depth(n/2)", "Depth(n/2, m)", 1),
		},
		"a named result": {signature: "Depth(n int) (depth int)"},
		"a float parameter": {
			signature: "Depth(n float64) float64",
			body:      "if n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(n/2)",
		},
		"a float result":            {signature: "Depth(n int) float64"},
		"a named integer parameter": {preamble: "type count int\n\n", signature: "Depth(n count) count"},
		"a type alias of int":       {preamble: "type count = int\n\n", signature: "Depth(n count) count"},
		"a call the checker rejected": {
			body:           strings.Replace(recursionBody, "Depth(n/2)", "Depth(n/2, n)", 1),
			wantTypeErrors: true,
		},
	}
	for label, testCase := range cases {
		t.Run(label, func(t *testing.T) {
			signature, body := testCase.signature, testCase.body
			if signature == "" {
				signature = "Depth(n int) int"
			}
			if body == "" {
				body = recursionBody
			}
			source := "package demo\n\n" + testCase.preamble + wrapRecursion(signature, body)
			report, _ := analyzeSource(t, source)
			name := testCase.name
			if name == "" {
				name = "Depth"
			}
			result := declarationOf(t, report, name)
			if result.Time.Supported() {
				t.Errorf("refused shape earned a bound: %s\n%s", describeBound(result), source)
			}
			if result.Reason == "" {
				t.Error("refused declaration carries no reason")
			}
			if report.IllTyped != testCase.wantTypeErrors {
				t.Errorf("ill typed = %v, want %v, so the refusal is not the shape alone\n%v",
					report.IllTyped, testCase.wantTypeErrors, report.TypeErrors)
			}
		})
	}
}

// with substitutes the guard comparison of the reference body.
func with(comparison string) string {
	return strings.Replace(recursionBody, "n <= 1", comparison, 1)
}

// TestHalvingRecursionCallSitesStayUnknown covers the results the rule leaves alone.
//
// Reasoning: the guard is a branch, so its statement is unknown, and the closing return
// hands back a call of a declaration this file does not treat as a scalar leaf, so the
// return, the addition and the call are each unknown through the ordinary call rules.
// Nothing is inferred upward from the declaration's own bound.
func TestHalvingRecursionCallSitesStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, recursionFixture)
	var sites int
	for _, result := range report.Results {
		if !strings.Contains(result.Reason, "the call to Depth") {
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
	if !declarationOf(t, report, "Depth").Time.Supported() {
		t.Error("the declaration itself lost its bound beside an unknown call site")
	}
}

// TestCallerOfHalvingRecursionIsNotUpgraded covers a caller of the recursion.
//
// Reasoning: the bound belongs to one invocation of Depth and says nothing about how
// many times a caller invokes it. A caller holding a growing call is unknown, exactly as
// it was before this rule existed.
func TestCallerOfHalvingRecursionIsNotUpgraded(t *testing.T) {
	const source = `package demo

func Depth(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Depth(n/2)
}

// Outer adds one to the depth of n.
func Outer(n int) int {
	return Depth(n) + 1
}
`
	report, _ := analyzeSource(t, source)
	if got := describeBound(declarationOf(t, report, "Depth")); !strings.HasPrefix(got, "Θ(1 + log₂ N)") {
		t.Errorf("Depth bound = %s, want the logarithmic bound", got)
	}
	caller := declarationOf(t, report, "Outer")
	if caller.Time.Supported() {
		t.Errorf("the caller was upgraded: %s\n%s", describeBound(caller), caller.Reason)
	}
}

// TestMutualRecursionStaysUnknown covers a pair that calls itself only through the
// other.
//
// Reasoning: neither declaration calls the function object its own name denotes, so
// neither is the shape, and nothing here builds a graph of calls that could close the
// pair.
func TestMutualRecursionStaysUnknown(t *testing.T) {
	const source = `package demo

func Even(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Odd(n/2)
}

func Odd(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Even(n/2)
}
`
	report, _ := analyzeSource(t, source)
	for _, name := range []string{"Even", "Odd"} {
		if result := declarationOf(t, report, name); result.Time.Supported() {
			t.Errorf("%s earned a bound: %s\n%s", name, describeBound(result), result.Reason)
		}
	}
}
