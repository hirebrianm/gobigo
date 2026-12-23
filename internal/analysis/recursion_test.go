package analysis_test

import (
	"reflect"
	"strconv"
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

// runRefusals analyzes every case and requires the shape alone to refuse it, with the
// signature and body arguments standing in for the ones a case leaves out.
func runRefusals(t *testing.T, cases map[string]refusal, signature, body string) {
	t.Helper()
	for label, testCase := range cases {
		t.Run(label, func(t *testing.T) {
			caseSignature, caseBody := testCase.signature, testCase.body
			if caseSignature == "" {
				caseSignature = signature
			}
			if caseBody == "" {
				caseBody = body
			}
			source := "package demo\n\n" + testCase.preamble + wrapRecursion(caseSignature, caseBody)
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
	runRefusals(t, cases, "Depth(n int) int", recursionBody)
}

// with substitutes the guard comparison of the reference body.
func with(comparison string) string {
	return strings.Replace(recursionBody, "n <= 1", comparison, 1)
}

// shiftFixture is the reference shape with a guarded one-bit right shift standing in for
// the division, once on int and once on uint.
const shiftFixture = `package demo

// Depth counts the halvings of n down to one.
func Depth(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Depth(n >> 1)
}
`

const uintShiftFixture = `package demo

// Depth counts the halvings of n down to one.
func Depth(n uint) uint {
	if n <= 1 {
		return 0
	}
	return 1 + Depth(n >> 1)
}
`

// TestShiftRecursionIsLogarithmicPerInvocation covers the guarded one-bit right shift the
// halving recursion admits on a matching int and uint signature.
//
// Reasoning: the guard returns at once for every value at or below one, so only values
// above one ever shift, and for those one place of right shift is exactly the floor of
// half and strictly smaller, which TestShiftRecursionEdgesMatchTheGuardedWalk counts value
// by value. A negative input never reaches the shift, and zero and one stop at the guard,
// so N = max(1, n) clamps them all. The recurrence is therefore T(n) = T(⌊n/2⌋) + Θ(1)
// over a constant base and unrolls into ⌊log₂ N⌋ edges plus the invocation that closes
// them. The bound is that function of the input value, established and unconditional, over
// one invocation of the declaration, and the evidence names the right shift the source
// carries instead of a division it does not.
func TestShiftRecursionIsLogarithmicPerInvocation(t *testing.T) {
	const renamed = `package demo

func Levels(size int) int {
	if size <= 1 {
		return 0
	}
	return 1 + Levels(size >> 1)
}
`
	const owning = `package demo

func Depth(N uint) uint {
	if N <= 1 {
		return 0
	}
	return 1 + Depth(N >> 1)
}
`
	cases := map[string]struct {
		src        string
		name       string
		symbol     string
		definition string
	}{
		"a right shift on int": {src: shiftFixture, name: "Depth", symbol: "N",
			definition: "N = max(1, n)"},
		"a right shift on uint": {src: uintShiftFixture, name: "Depth", symbol: "N",
			definition: "N = max(1, n)"},
		"a renamed parameter": {src: renamed, name: "Levels", symbol: "N",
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
			var evidence strings.Builder
			for _, entry := range result.Time.Evidence {
				evidence.WriteString(entry)
			}
			for _, fact := range []string{"right shift", "floor of half",
				"recursive edges and 1 + ⌊log₂ " + testCase.symbol + "⌋ invocations"} {
				if !strings.Contains(evidence.String(), fact) {
					t.Errorf("the time evidence does not state %q:\n%s", fact, evidence.String())
				}
			}
			if strings.Contains(evidence.String(), "division") ||
				strings.Contains(evidence.String(), "int range") {
				t.Errorf("the shift evidence claims an operation the source does not carry:\n%s",
					evidence.String())
			}
			if result.Halving != nil || result.Trips != nil || result.Cumulative != nil {
				t.Errorf("the declaration carries a count the rule does not establish: halving %v trips %v "+
					"cumulative %v", result.Halving, result.Trips, result.Cumulative)
			}
		})
	}
}

// TestShiftRecursionEdgesMatchTheGuardedWalk counts the guarded shift the rule proves on
// the test's own arithmetic and checks the counts against expectations counted by hand.
//
// Reasoning: the guard stops every value at or below one before any shift happens, so a
// negative int, zero and one each cost one invocation and no edge. Above one the walk takes
// one right shift per invocation, which is the floor of half, and stops at one, so the edge
// count is the number of halvings, and every further power of two adds exactly one: two and
// three take one edge, four to seven take two, eight to fifteen take three, and the largest
// int takes strconv.IntSize - 2 edges with the largest uint taking one more, since uint
// carries one more bit. The table states every expectation by hand and the walk counts it
// again by shifting. Nothing here runs analyzed source.
func TestShiftRecursionEdgesMatchTheGuardedWalk(t *testing.T) {
	const (
		maxInt  = int(^uint(0) >> 1)
		maxUint = uint(^uint(0))
	)
	signed := []struct {
		value int
		edges int
	}{
		{-8, 0}, {-1, 0}, {0, 0}, {1, 0}, {2, 1}, {3, 1}, {4, 2}, {7, 2},
		{8, 3}, {9, 3}, {15, 3}, {16, 4}, {17, 4}, {maxInt, strconv.IntSize - 2},
	}
	unsigned := []struct {
		value uint
		edges int
	}{
		{0, 0}, {1, 0}, {2, 1}, {17, 4}, {maxUint, strconv.IntSize - 1},
	}
	for _, testCase := range signed {
		edges, invocations := guardedShiftCount(testCase.value)
		if edges != testCase.edges || invocations != testCase.edges+1 {
			t.Errorf("the guarded shift of %d takes %d edges and %d invocations, want %d and %d",
				testCase.value, edges, invocations, testCase.edges, testCase.edges+1)
		}
	}
	for _, testCase := range unsigned {
		edges, invocations := guardedShiftCount(testCase.value)
		if edges != testCase.edges || invocations != testCase.edges+1 {
			t.Errorf("the guarded uint shift of %d takes %d edges and %d invocations, want %d and %d",
				testCase.value, edges, invocations, testCase.edges, testCase.edges+1)
		}
	}
}

// guardedShiftCount is a test-only walk of the accepted shape's two statements on the
// test's own value: a value at or below one stops at the guard, and every other value
// takes one arithmetic right shift into the next invocation. It reports the recursive
// edges and the base-inclusive invocations of one call, and it never runs analyzed
// source.
func guardedShiftCount[T int | uint](value T) (edges, invocations int) {
	invocations = 1
	for value > 1 {
		value >>= 1
		edges++
		invocations++
	}
	return edges, invocations
}

// TestShiftRecursionRefusalsStayUnknown covers the shift shapes the rule must not lift.
//
// Reasoning: each case breaks one part of the guarded shift, or moves the step to an
// operation this proof reserves for int, so acceptance would have to rest on something
// other than the two statements and the checker's own objects. Repeated arithmetic shifts
// of a negative int converge to -1 instead of heading to one, which is why a zero guard is
// refused, and division and decrement are proved for int only, which is why the uint forms
// of them are refused even though Go defines both for uint.
func TestShiftRecursionRefusalsStayUnknown(t *testing.T) {
	const shiftBody = "if n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(n >> 1)"
	cases := map[string]refusal{
		"a shift by two": {
			body: strings.Replace(shiftBody, "n >> 1", "n >> 2", 1),
		},
		"a left shift": {
			body: strings.Replace(shiftBody, "n >> 1", "n << 1", 1),
		},
		"a shift by a named one": {
			preamble: "const one = 1\n\n",
			body:     strings.Replace(shiftBody, "n >> 1", "n >> one", 1),
		},
		"a different threshold": {
			body: strings.Replace(shiftBody, "n <= 1", "n <= 2", 1),
		},
		"a different comparison": {
			body: strings.Replace(shiftBody, "n <= 1", "n < 1", 1),
		},
		"a wrong base-case integer": {
			body: strings.Replace(shiftBody, "return 0", "return 1", 1),
		},
		"a zero guard over a shift": {
			body: strings.Replace(shiftBody, "n <= 1", "n == 0", 1),
		},
		"a shift of another object": {
			preamble: "var width int\n\n",
			body:     strings.Replace(shiftBody, "n >> 1", "width >> 1", 1),
		},
		"a guard over a package variable of the same name": {
			preamble:  "var n int\n\n",
			signature: "Depth(other int) int",
			body:      "if n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(other >> 1)",
		},
		"a call of another function": {
			preamble: "func Step(n int) int {\n\treturn n >> 1\n}\n\n",
			body:     strings.Replace(shiftBody, "Depth(n >> 1)", "Step(n >> 1)", 1),
		},
		"a zero guard over a uint shift": {
			signature: "Depth(n uint) uint",
			body:      strings.Replace(shiftBody, "n <= 1", "n == 0", 1),
		},
		"uint division": {
			signature: "Depth(n uint) uint",
			body:      strings.Replace(shiftBody, "n >> 1", "n/2", 1),
		},
		"uint decrement": {
			signature: "Depth(n uint) uint",
			body:      "if n <= 1 {\n\t\treturn 1\n\t}\n\treturn n + Depth(n-1)",
		},
		"a mixed int parameter with a uint result": {
			signature: "Depth(n int) uint",
			body:      shiftBody,
		},
		"a mixed uint parameter with an int result": {
			signature: "Depth(n uint) int",
			body:      shiftBody,
		},
		"a named uint parameter": {
			preamble:  "type count uint\n\n",
			signature: "Depth(n count) count",
			body:      shiftBody,
		},
		"a call the checker rejected": {
			body:           strings.Replace(shiftBody, "Depth(n >> 1)", "Depth(n >> 1, n)", 1),
			wantTypeErrors: true,
		},
	}
	runRefusals(t, cases, "Depth(n int) int", shiftBody)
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

// TestEquivalentBaseGuardsStateTheSameRecursion covers the four spellings of the base
// guard, `n <= 1`, `1 >= n`, `n < 2` and `2 > n`, over each step the rule admits: int
// division, int and uint right shift, and int decrement.
//
// Reasoning: all four spellings admit exactly the values at or below one for an int or a
// uint, so each states the same base case and the same recurrence as the shape it is
// compared against. The comparison is the verified canonical result of the same function
// written with the reference spelling: the same bound, the same size and the same frames.
// Signature, base case and step are held fixed in every case, so any difference between a
// spelling and its canonical result could only come from the guard itself.
func TestEquivalentBaseGuardsStateTheSameRecursion(t *testing.T) {
	decrement := "package demo\n\n" + wrapRecursion("Depth(n int) int",
		"if n <= 1 {\n\t\treturn 1\n\t}\n\treturn n + Depth(n-1)")
	canonicals := []struct {
		label     string
		canonical string
	}{
		{"int division", recursionFixture},
		{"int shift", shiftFixture},
		{"uint shift", uintShiftFixture},
		{"int decrement", decrement},
	}
	for _, testCase := range canonicals {
		t.Run(testCase.label, func(t *testing.T) {
			canonicalReport, _ := analyzeSource(t, testCase.canonical)
			canonical := resultAt(t, canonicalReport, testCase.canonical, "func ")
			if !canonical.Time.Supported() || canonical.Space == nil || canonical.Space.Stack == nil {
				t.Fatalf("the canonical shape states no bound or no stack: %s", dumpResults(canonicalReport))
			}
			for _, guard := range []string{"n <= 1", "1 >= n", "n < 2", "2 > n"} {
				t.Run(guard, func(t *testing.T) {
					src := strings.Replace(testCase.canonical, "n <= 1", guard, 1)
					report, _ := analyzeSource(t, src)
					got := resultAt(t, report, src, "func ")
					if !got.Time.Supported() {
						t.Fatalf("the spelling states no bound: %s\n%s", dumpResults(report), src)
					}
					if got.Space == nil || got.Space.Stack == nil {
						t.Fatalf("the spelling states no space record or no stack: %s", dumpResults(report))
					}
					if !reflect.DeepEqual(got.Time, canonical.Time) {
						t.Errorf("time = %+v, want the canonical %+v", got.Time, canonical.Time)
					}
					if !reflect.DeepEqual(*got.Space, *canonical.Space) {
						t.Errorf("space = %+v, want the canonical %+v", got.Space, canonical.Space)
					}
				})
			}
		})
	}
}

// TestEquivalentGuardRefusalsStayUnknown covers the guards near the four spellings.
//
// Reasoning: each case is a single difference from the reference shape — a comparison
// that admits the wrong side of the guard, a threshold one value or one literal off, a
// guard over another object, a threshold that is a name rather than the literal, or an
// unsigned step the proof reserves for int — so an acceptance would have to rest on the
// spelling rather than on the proof. Every refused declaration stays unknown and states
// no recursive storage.
func TestEquivalentGuardRefusalsStayUnknown(t *testing.T) {
	cases := map[string]refusal{
		"a wrong polarity":        {body: with("n >= 2")},
		"a reversed loop guard":   {body: with("1 < n")},
		"an off-by-one threshold": {body: with("2 >= n")},
		"a guard over a package variable": {
			preamble:  "var n int\n\n",
			signature: "Depth(other int) int",
			body:      "if n < 2 {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(other/2)",
		},
		"a named threshold": {
			preamble: "const two = 2\n\n",
			body:     "if n < two {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(n/2)",
		},
		"a uint division under a new guard": {
			signature: "Depth(n uint) uint",
			body:      "if 2 > n {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(n/2)",
		},
		"a uint decrement under a new guard": {
			signature: "Depth(n uint) uint",
			body:      "if n < 2 {\n\t\treturn 1\n\t}\n\treturn n + Depth(n-1)",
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
			result := resultAt(t, report, source, "func ")
			if result.Time.Supported() {
				t.Errorf("refused shape earned a bound: %s\n%s", describeBound(result), source)
			}
			if result.Reason == "" {
				t.Error("refused declaration carries no reason")
			}
			if space := result.Space; space != nil && space.Stack != nil {
				t.Errorf("refused shape states a recursive stack measure:\n%s", dumpResults(report))
			}
			if report.IllTyped {
				t.Errorf("the case is ill typed, so the refusal is not the shape alone:\n%v",
					report.TypeErrors)
			}
		})
	}
}
