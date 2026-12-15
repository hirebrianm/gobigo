package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The anchors the carry-counting fixtures are read by. Each names the construct an
// expectation is about, so no expectation carries a hard-coded position.
const (
	carriesOuter  = "for i := 0; i < n; i++ {"
	carriesInner  = "for x := i; x % 2 == 1; x /= 2 {"
	carriesUpdate = "total++"
)

// carriesFixture is the reference CountCarries declaration, with each case's
// substitutions applied in order.
func carriesFixture(options ...func(string) string) string {
	src := `package demo

func CountCarries(n int) int {
	total := 0
	for i := 0; i < n; i++ {
		for x := i; x % 2 == 1; x /= 2 {
			total++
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

// carriesSameLine is the reference declaration with both loops written on one physical
// line, so the inner and the outer loop share a start line and only their structure, not
// their line, tells them apart.
const carriesSameLine = `package demo

func CountCarries(n int) int {
	total := 0
	for i := 0; i < n; i++ { for x := i; x % 2 == 1; x /= 2 { total++ } }
	return total
}
`

// TestCarriesInnerLoopStatesItsAmortized covers the positive half.
//
// Reasoning: one operation is one execution of the entire inner loop, and the sequence is
// the n operations of one invocation at consecutive outer indices. The measure is the
// average over that sequence and belongs to the inner loop alone: the outer loop, the
// increment, the accumulator and the declaration all keep the unknown the ordinary rules
// report, and the inner loop keeps its own unknown per-execution time beside the measure.
func TestCarriesInnerLoopStatesItsAmortized(t *testing.T) {
	src := carriesFixture()
	report, _ := analyzeSource(t, src)
	inner := resultAt(t, report, src, carriesInner)
	measure := inner.AmortizedMeasure()
	if measure == nil {
		t.Fatalf("the inner loop carries no amortized measure:\n%s", dumpResults(report))
	}
	checkCarriesMeasure(t, measure, "n", "i", innerLine(t, src, carriesInner))
	if inner.Time.Supported() {
		t.Errorf("the inner loop states %s per execution beside its measure", describeBound(inner))
	}
	if !strings.Contains(inner.Reason, "trailing") || !strings.Contains(inner.Reason, "per-execution bound") {
		t.Errorf("the inner loop's reason does not explain why no per-execution bound is stated: %s",
			inner.Reason)
	}

	for _, anchor := range []string{"func CountCarries(", carriesOuter, carriesUpdate} {
		if other := resultAt(t, report, src, anchor); other.Amortized != nil {
			t.Errorf("%s carries an amortized record the inner loop owns alone", anchor)
		}
	}
	if declaration := resultAt(t, report, src, "func CountCarries("); declaration.Time.Supported() {
		t.Errorf("the declaration states %s, which no rule here proves", describeBound(declaration))
	}
}

// TestCarriesAmortizedMeasureBindsOnlyTheInnerLoop covers the consumer gate against a
// misplaced record.
//
// Reasoning: the measure belongs to the inner loop statement alone. A result with a nil
// target must be refused without panicking, and a valid record set on the outer loop —
// including where both loops share one physical line, so a line match cannot tell them
// apart — states nothing. The genuine inner loop still renders, and a target that carries
// no record states nothing.
func TestCarriesAmortizedMeasureBindsOnlyTheInnerLoop(t *testing.T) {
	src := carriesFixture()
	report, _ := analyzeSource(t, src)
	inner := resultAt(t, report, src, carriesInner)
	if inner.AmortizedMeasure() == nil {
		t.Fatalf("the inner loop carries no amortized measure:\n%s", dumpResults(report))
	}

	// A nil target is refused, not dereferenced.
	nilTarget := analysis.Result{Kind: analysis.TargetStatement, Amortized: inner.Amortized}
	if nilTarget.AmortizedMeasure() != nil {
		t.Error("a result with a nil target rendered an amortized measure")
	}

	// The outer loop carries no record of its own, and a record set on it states nothing,
	// even though it is a statement of the same declaration and shares its unknown time.
	outer := resultAt(t, report, src, carriesOuter)
	if outer.AmortizedMeasure() != nil {
		t.Error("the outer loop rendered an amortized measure it does not carry")
	}
	outer.Amortized = inner.Amortized
	if outer.AmortizedMeasure() != nil {
		t.Error("the outer loop rendered a measure that belongs to the inner loop")
	}

	// With both loops on one line the start line no longer separates them, so only the
	// structural decision can: the inner still renders and the outer still refuses.
	sameReport, _ := analyzeSource(t, carriesSameLine)
	sameInner := resultAt(t, sameReport, carriesSameLine, carriesInner)
	if sameInner.AmortizedMeasure() == nil {
		t.Fatalf("the same-line inner loop carries no amortized measure:\n%s", dumpResults(sameReport))
	}
	sameOuter := resultAt(t, sameReport, carriesSameLine, carriesOuter)
	sameOuter.Amortized = sameInner.Amortized
	if sameOuter.AmortizedMeasure() != nil {
		t.Error("the same-line outer loop rendered a measure that belongs to the inner loop")
	}
}

// checkCarriesMeasure asserts every field of one record, in one field order, so no field
// is left unchecked by a rename or a rewording.
func checkCarriesMeasure(t *testing.T, measure *analysis.Amortized, parameter, index string, line int) {
	t.Helper()
	if measure.Parameter != parameter || measure.Index != index {
		t.Errorf("record names parameter %q and index %q, want %q and %q",
			measure.Parameter, measure.Index, parameter, index)
	}
	if measure.InnerLine != line {
		t.Errorf("record names line %d, want the physical line %d", measure.InnerLine, line)
	}
	if measure.Kind != analysis.Theta || measure.Growth != analysis.GrowthConstant || measure.Expression != "1" {
		t.Errorf("record states %v(%s) with growth %d, want the constant class",
			measure.Kind, measure.Expression, measure.Growth)
	}
	if measure.Certainty != analysis.CertaintyEstablished {
		t.Errorf("record certainty = %v, want established", measure.Certainty)
	}
	if want := "⌊" + parameter + "/2⌋ + ⌊" + parameter + "/4⌋ + ⌊" + parameter + "/8⌋ + ... < " + parameter; measure.SuccessfulIterations != want {
		t.Errorf("record states successful iterations %q, want %q", measure.SuccessfulIterations, want)
	}
	if want := "Θ(" + parameter + ")"; measure.TotalWork != want {
		t.Errorf("record states total work %q, want %q", measure.TotalWork, want)
	}
	if len(measure.Evidence) == 0 {
		t.Error("record carries no evidence")
	}
	for _, clause := range measure.Evidence {
		if strings.TrimSpace(clause) == "" {
			t.Error("record carries a blank evidence clause")
		}
	}
	if len(measure.Assumptions) != 1 {
		t.Fatalf("record carries %d assumptions, want the one scope clause", len(measure.Assumptions))
	}
	scope := measure.Assumptions[0]
	if !strings.Contains(scope, "average over") || !strings.Contains(scope, parameter+" > 0") ||
		!strings.Contains(scope, "claims no average") {
		t.Errorf("the scope clause does not name the sequence and its range: %s", scope)
	}
	if !strings.Contains(measure.Operation, "entire inner loop") || !strings.Contains(measure.Operation, "final") {
		t.Errorf("the operation does not name one entire traversal, not one iteration: %s", measure.Operation)
	}
	if !strings.Contains(measure.Sequence, index+" = 0") || !strings.Contains(measure.Sequence, "in that order") {
		t.Errorf("the sequence does not name the operations it averages over: %s", measure.Sequence)
	}
}

// innerLine resolves an operation's physical line from a fixture.
func innerLine(t *testing.T, src, anchor string) int {
	t.Helper()
	line, _ := positionOf(t, src, anchor)
	return line
}

// carriesRenamed is the reference declaration written again under different names, because
// a blanket substitution of one letter would also rewrite the words around it.
const carriesRenamed = `package demo

func CountCarries(count int) int {
	acc := 0
	for k := 0; k < count; k++ {
		for bit := k; bit % 2 == 1; bit /= 2 {
			acc++
		}
	}
	return acc
}
`

// TestCarriesRenames covers the names the record renders.
func TestCarriesRenames(t *testing.T) {
	report, _ := analyzeSource(t, carriesRenamed)
	const renamedInner = "for bit := k; bit % 2 == 1; bit /= 2 {"
	measure := resultAt(t, report, carriesRenamed, renamedInner).AmortizedMeasure()
	if measure == nil {
		t.Fatal("the renamed declaration states no amortized measure")
	}
	checkCarriesMeasure(t, measure, "count", "k", innerLine(t, carriesRenamed, renamedInner))
}

// carriesNearMiss is one refused shape. Every case but the last differs from the reference
// in exactly the one construct the row names and type-checks, so a refusal cannot rest on
// some other guard. The last row is the one case that is meant to be ill typed.
type carriesNearMiss struct {
	name     string
	source   string
	illTyped bool
}

// TestCarriesNearMisses are refused.
//
// Reasoning: the measure is an average over one exact sequence of operations, so a shape
// that runs a different sequence, a different divisor, a different parameter, a receiver,
// a type parameter, a named result or a body that can leave early states nothing. Each
// case below varies one construct and nothing else.
func TestCarriesNearMisses(t *testing.T) {
	cases := []carriesNearMiss{
		{name: "first index one", source: carriesFixture(withCarries("i := 0", "i := 1"))},
		{name: "inclusive guard", source: carriesFixture(withCarries("i < n", "i <= n"))},
		{name: "guard reads counter", source: carriesFixture(withCarries("i < n", "i < total"))},
		{name: "post changes limit", source: carriesFixture(withCarries("i++ {", "n++ {"))},
		{name: "even values", source: carriesFixture(withCarries("x % 2 == 1", "x % 2 == 0"))},
		{name: "unequal comparison", source: carriesFixture(withCarries("x % 2 == 1", "x % 2 != 1"))},
		{name: "division in guard", source: carriesFixture(withCarries("x % 2", "x / 2"))},
		{name: "guard reads outer index", source: carriesFixture(withCarries("x % 2", "i % 2"))},
		{name: "multiplication in post", source: carriesFixture(withCarries("x /= 2", "x *= 2"))},
		{name: "post changes outer index", source: carriesFixture(withCarries("x /= 2", "i /= 2"))},
		{name: "decrement counter", source: carriesFixture(withCarries("total++", "total--"))},
		{name: "increment input", source: carriesFixture(withCarries("total++", "n++"))},
		{name: "a second parameter", source: carriesFixture(withCarries("func CountCarries(n int) int {",
			"func CountCarries(n int, m int) int {\n\t_ = m"))},
		{name: "a named result", source: carriesFixture(withCarries("func CountCarries(n int) int {",
			"func CountCarries(n int) (result int) {"))},
		{name: "an int64 parameter", source: carriesReplace(
			carriesReplace(carriesFixture(), "func CountCarries(n int) int {", "func CountCarries(n int64) int {"),
			"for i := 0; i < n; i++ {", "for i := int64(0); i < n; i++ {")},
		{name: "a method", source: carriesReplace(
			carriesReplace(carriesFixture(), "package demo\n\n", "package demo\n\ntype counter struct{}\n\n"),
			"func CountCarries", "func (counter) CountCarries")},
		{name: "a generic declaration", source: carriesReplace(carriesFixture(),
			"func CountCarries(n int) int {", "func CountCarries[T any](n int) int {")},
		{name: "a reversed outer guard",
			source: carriesFixture(withCarries(carriesOuter, "for i := 0; n > i; i++ {"))},
		{name: "an outer stride of two", source: carriesFixture(withCarries("i++ {", "i += 2 {"))},
		{name: "an inner divisor of three", source: carriesFixture(withCarries("x % 2 == 1", "x % 3 == 1"))},
		{name: "an inner update by three", source: carriesFixture(withCarries("x /= 2 {", "x /= 3 {"))},
		{name: "an inner index started elsewhere",
			source: carriesFixture(withCarries(carriesInner, "for x := n; x % 2 == 1; x /= 2 {"))},
		{name: "a second inner body statement",
			source: carriesFixture(withCarries(carriesUpdate, "total++\n\t\t\ttotal++"))},
		{name: "an early exit in the outer loop",
			source: carriesFixture(withCarries(carriesOuter, "for i := 0; i < n; i++ {\n\t\tif i > 3 {\n\t\t\tbreak\n\t\t}"))},
		{name: "a call inside the inner loop",
			source: carriesReplace(carriesFixture(withCarries(carriesUpdate, "total = double(total)")),
				"package demo\n\n", "package demo\n\nfunc double(v int) int { return v }\n\n")},
		{name: "a declaration the checker reports a problem in", illTyped: true,
			source: carriesFixture(withCarries("total := 0", "total := 0\n\tmissing := undefinedName"))},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.source)
			// A refusal has to rest on the shape it names, so every case but the last is
			// required to be well typed and the last is required to be ill typed.
			if report.IllTyped != testCase.illTyped {
				t.Fatalf("fixture ill typed = %v, want %v: %v",
					report.IllTyped, testCase.illTyped, report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Amortized != nil || result.AmortizedMeasure() != nil {
					t.Errorf("%s states an amortized measure it does not describe:\n%s",
						testCase.name, dumpResults(report))
					return
				}
			}
		})
	}
}

// withCarries replaces one occurrence in the reference fixture.
func withCarries(old, replacement string) func(string) string {
	return func(src string) string { return carriesReplace(src, old, replacement) }
}

// carriesReplace substitutes one occurrence of old in src, so a case can build a fixture out of
// the reference by naming the one construct it changes.
func carriesReplace(src, old, replacement string) string {
	return strings.Replace(src, old, replacement, 1)
}

// TestCarriesSumMatchesItsFormula checks the arithmetic the record states.
//
// Reasoning: the record claims the successful iterations across the sequence total
// ⌊n/2⌋ + ⌊n/4⌋ + ⌊n/8⌋ + ... and stay below n. Both halves are checked by running the
// reference loop itself over a range of parameters that includes the powers of two, where
// the count is smallest relative to n, and comparing with the closed form. Nothing here
// reads the analyzer: the point is that the formula the record states is the one the loop
// performs.
func TestCarriesSumMatchesItsFormula(t *testing.T) {
	for _, size := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 15, 16, 17, 31, 32} {
		performed := successfulIterations(size)
		closedForm := carriesSeries(size)
		if performed != closedForm {
			t.Errorf("at n = %d the loop performs %d successful iterations and the series gives %d",
				size, performed, closedForm)
		}
		if size > 0 && performed >= size {
			t.Errorf("at n = %d the loop performs %d successful iterations, which is not below n",
				size, performed)
		}
	}
}

// successfulIterations runs the reference inner loop for one parameter and counts the
// successful iterations of the whole sequence.
func successfulIterations(size int) int {
	total := 0
	for i := 0; i < size; i++ {
		for x := i; x%2 == 1; x /= 2 {
			total++
		}
	}
	return total
}

// carriesSeries writes ⌊size/2⌋ + ⌊size/4⌋ + ⌊size/8⌋ + ... in the mathematical integers.
func carriesSeries(size int) int {
	sum := 0
	for power := 2; power/2 <= size; power *= 2 {
		sum += size / power
	}
	return sum
}

// TestCarriesMalformedRecordStatesNothing covers the gate.
//
// Reasoning: the measure is one record and every half of it has to agree, so a record with
// a blank name, a wrong line, a bound of another relation, a substituted sequence or
// another record's evidence states nothing. Each case below changes exactly one field of
// the record the analyzer proved.
func TestCarriesMalformedRecordStatesNothing(t *testing.T) {
	src := carriesFixture()
	report, _ := analyzeSource(t, src)
	proved := *resultAt(t, report, src, carriesInner).Amortized

	cases := map[string]analysis.Amortized{
		"a blank parameter name":       withCarriesField(&proved, func(a *analysis.Amortized) { a.Parameter = "" }),
		"a blank index name":           withCarriesField(&proved, func(a *analysis.Amortized) { a.Index = "" }),
		"one name for both quantities": withCarriesField(&proved, func(a *analysis.Amortized) { a.Index = a.Parameter }),
		"a line that is not there":     withCarriesField(&proved, func(a *analysis.Amortized) { a.InnerLine = 0 }),
		"a sentence the line is not in": withCarriesField(&proved, func(a *analysis.Amortized) {
			a.Operation = "one operation is one execution of this loop"
		}),
		"a sequence of another shape": withCarriesField(&proved, func(a *analysis.Amortized) {
			a.Sequence = "the operations of every invocation"
		}),
		"an upper bound alone": withCarriesField(&proved, func(a *analysis.Amortized) { a.Kind = analysis.BigO }),
		"a growing class":      withCarriesField(&proved, func(a *analysis.Amortized) { a.Growth = analysis.GrowthLinear }),
		"a non-constant figure": withCarriesField(&proved, func(a *analysis.Amortized) {
			a.Expression = "1 + n"
		}),
		"a bound of unknown certainty": withCarriesField(&proved, func(a *analysis.Amortized) {
			a.Certainty = analysis.CertaintyUnknown
		}),
		"a claimed assumption": withCarriesField(&proved, func(a *analysis.Amortized) {
			a.Certainty = analysis.CertaintyConditional
		}),
		"a summed figure of another size": withCarriesField(&proved, func(a *analysis.Amortized) {
			a.TotalWork = "Θ(1 + n)"
		}),
		"a series that does not sum to below n": withCarriesField(&proved, func(a *analysis.Amortized) {
			a.SuccessfulIterations = "n"
		}),
		"no evidence": withCarriesField(&proved, func(a *analysis.Amortized) { a.Evidence = nil }),
		"a blank evidence clause": withCarriesField(&proved, func(a *analysis.Amortized) {
			a.Evidence = []string{a.Evidence[0], " "}
		}),
		"no scope clause": withCarriesField(&proved, func(a *analysis.Amortized) { a.Assumptions = nil }),
		"a scope clause of another shape": withCarriesField(&proved, func(a *analysis.Amortized) {
			a.Assumptions = []string{"the average is over every invocation"}
		}),
	}
	for name, record := range cases {
		if record.Valid() {
			t.Errorf("%s passes the gate", name)
		}
	}
	if !proved.Valid() {
		t.Error("the record the analyzer proved does not pass its own gate")
	}
}

// withCarriesField copies one record and applies one change to the copy.
func withCarriesField(record *analysis.Amortized, change func(*analysis.Amortized)) analysis.Amortized {
	copied := *record
	change(&copied)
	return copied
}

// TestCarriesEmptySequenceClaimsNoAverage covers the parameter range the measure does not
// claim.
//
// Reasoning: the sequence holds n operations, so an invocation at n ≤ 0 performs none and
// has no average. That is not a gap the record hides: its one scope clause states it, and
// the summed figure is written as an inequality that holds at every positive n.
func TestCarriesEmptySequenceClaimsNoAverage(t *testing.T) {
	src := carriesFixture()
	report, _ := analyzeSource(t, src)
	measure := resultAt(t, report, src, carriesInner).AmortizedMeasure()
	if measure == nil {
		t.Fatal("the reference declaration states no amortized measure")
	}
	scope := measure.Assumptions[0]
	if !strings.Contains(scope, "An invocation at n ≤ 0 performs no operation") {
		t.Errorf("the scope clause does not state what an empty sequence claims: %s", scope)
	}
	if !strings.Contains(measure.SuccessfulIterations, "< n") {
		t.Errorf("the summed figure does not state the inequality it rests on: %s",
			measure.SuccessfulIterations)
	}
}
