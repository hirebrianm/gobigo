package analysis_test

import (
	"math/bits"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// binarySearchFixture is the canonical bounded binary search, with each case's
// substitutions applied in order.
func binarySearchFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Locate(a []int, key int) int {
	low, high := 0, len(a)-1
	for low <= high {
		center := low + (high-low)/2
		switch {
		case a[center] == key:
			return center
		case a[center] < key:
			low = center + 1
		default:
			high = center - 1
		}
	}
	return -1
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

func TestBinarySearchStatesItsTwoCases(t *testing.T) {
	src := binarySearchFixture()
	report, _ := analyzeSource(t, src)

	result := resultAt(t, report, src, "func Locate(")
	cases := result.Search
	if cases == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}
	if !cases.Valid() {
		t.Errorf("the record the rules produced fails the gate it is required to pass")
	}
	if got := result.Cases(); got != result.Search {
		t.Errorf("the selection did not return the record the rules produced")
	}
	if result.Time.Supported() {
		t.Errorf("the declaration claims a single time of %s", result.Time.Expression)
	}
	if cases.Strategy != analysis.SearchBisect {
		t.Errorf("strategy = %v, want the binary search strategy", cases.Strategy)
	}
	if cases.Scope != "per invocation of this declaration" {
		t.Errorf("scope = %q", cases.Scope)
	}
	if got := cases.Size; got != (analysis.Dimension{
		Name: "a", Symbol: "n", Definition: "n = len(a)",
	}) {
		t.Errorf("size = %+v", got)
	}
	if cases.Certainty != analysis.CertaintyConditional ||
		len(cases.Assumptions) != 1 || cases.Assumptions[0] != scanLenPrecondition {
		t.Errorf("certainty = %v, assumptions = %v", cases.Certainty, cases.Assumptions)
	}
	want := []struct {
		caseName, expression string
		growth               analysis.Growth
	}{
		{"best", "1", analysis.GrowthConstant},
		{"worst", "1 + log₂(1 + n)", analysis.GrowthLogarithmic},
	}
	for _, expected := range want {
		got := cases.Best
		if expected.caseName == "worst" {
			got = cases.Worst
		}
		if got.Case != expected.caseName || got.Kind != analysis.Theta ||
			got.Growth != expected.growth || got.Expression != expected.expression {
			t.Errorf("%s case = %+v, want %s of %s", expected.caseName, got, expected.caseName,
				expected.expression)
		}
		if len(got.Evidence) == 0 || strings.TrimSpace(got.Reason) == "" {
			t.Errorf("the %s case states no evidence or no explanation", expected.caseName)
		}
	}

	// The situations the two cases divide the input into are each named, and the
	// runtime evidence names what it does not claim.
	best := cases.Best.Reason + strings.Join(cases.Best.Evidence, " ")
	worst := cases.Worst.Reason + strings.Join(cases.Worst.Evidence, " ")
	for _, text := range []struct{ stated, wanted string }{
		{best, "initial interval guard"}, {best, "empty slice"}, {best, "tight"},
		{worst, "empty slice"}, {worst, "floor(width/2)"}, {worst, "forced to the right side"},
		{worst, "ceil(log₂(1 + n))"}, {worst, "lookup correctness"},
	} {
		if !strings.Contains(text.stated, text.wanted) {
			t.Errorf("the cases never state %q:\n%s", text.wanted, text.stated)
		}
	}
}

// When the key exceeds every element, each comparison retains the right half.
func longestMissPasses(n int) int {
	passes := 0
	for low, high := 0, n-1; low <= high; {
		center := low + (high-low)/2
		low = center + 1
		passes++
	}
	return passes
}

func TestBinarySearchMissCountIsTheCeiling(t *testing.T) {
	src := binarySearchFixture()
	report, _ := analyzeSource(t, src)
	cases := resultAt(t, report, src, "func Locate(").Search
	if cases == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}
	worst := cases.Worst.Reason + strings.Join(cases.Worst.Evidence, " ")
	if !strings.Contains(worst, "ceil(log₂(1 + n))") || !strings.Contains(worst, "constant work") {
		t.Errorf("the worst case never states the ceiling pass count or constant work:\n%s", worst)
	}
	if strings.Contains(worst, "floor(log₂") {
		t.Errorf("the worst case still states the floor pass count:\n%s", worst)
	}
	for _, n := range []int{0, 1, 2, 3, 4, 7, 8, 15, 16, 31, 32, 1023, 1024} {
		if got, want := longestMissPasses(n), bits.Len(uint(n)); got != want {
			t.Errorf("n = %d: the longest miss takes %d passes, the ceiling says %d", n, got, want)
		}
	}
}

func TestBinarySearchStatesTheSizeInAFreshSymbol(t *testing.T) {
	// The parameters and the three locals spend n, m, N, M and k, so the size is
	// stated in the next candidate.
	const allTaken = `package demo

func Locate(n []int, m int) int {
	N, M := 0, len(n)-1
	for N <= M {
		k := N + (M-N)/2
		switch {
		case n[k] == m:
			return k
		case n[k] < m:
			N = k + 1
		default:
			M = k - 1
		}
	}
	return -1
}
`
	testCases := []struct{ name, source, parameter, size string }{
		{"plain names", binarySearchFixture(), "a", "n"},
		{"every shared symbol taken", allTaken, "n", "L"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.source)
			cases := resultAt(t, report, testCase.source, "func ").Search
			if cases == nil || !cases.Valid() {
				t.Fatalf("no valid cases for the declaration:\n%s", dumpResults(report))
			}
			if cases.Size.Name != testCase.parameter || cases.Size.Symbol != testCase.size ||
				cases.Size.Definition != testCase.size+" = len("+testCase.parameter+")" {
				t.Errorf("size = %+v, want %s = len(%s)", cases.Size, testCase.size, testCase.parameter)
			}
			if !strings.Contains(cases.Worst.Expression, testCase.size) {
				t.Errorf("the worst case is stated in %q, not %q", cases.Worst.Expression, testCase.size)
			}
		})
	}
}

func TestBinarySearchRefusesNeighbouringShapes(t *testing.T) {
	testCases := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"an exclusive guard", []nestedFixtureOption{replace("for low <= high {", "for low < high {")}},
		{"a reversed guard", []nestedFixtureOption{replace("for low <= high {", "for high <= low {")}},
		{"a loop post statement", []nestedFixtureOption{
			replace("for low <= high {", "for ; low <= high; low++ {"),
		}},
		{"a midpoint off the low endpoint", []nestedFixtureOption{
			replace("center := low +", "center := high +"),
		}},
		{"a midpoint that adds the endpoints", []nestedFixtureOption{
			replace("(high-low)/2", "(low+high)/2"),
		}},
		{"another divisor", []nestedFixtureOption{replace("(high-low)/2", "(high-low)/3")}},
		{"a midpoint with an extra operation", []nestedFixtureOption{
			replace("center := low + (high-low)/2", "center := low + (high-low)/2 + 0"),
		}},
		{"a switch tag", []nestedFixtureOption{replace("switch {", "switch key == key {")}},
		{"a switch initialiser", []nestedFixtureOption{replace("switch {", "switch _ = 0; {")}},
		{"a second statement in the hit case", []nestedFixtureOption{replace("return center", "return center; key++")}},
		{"a conditional last clause", []nestedFixtureOption{replace("default:", "case high > center:")}},
		{"discarding the loop condition", []nestedFixtureOption{replace("low <= high", "low <= key")}},
		{"wrong indexed operand", []nestedFixtureOption{replace("a[center] < key", "a[low] < key")}},
		{"different target", []nestedFixtureOption{replace("a[center] < key", "a[center] < high")}},
		{"a fourth clause", []nestedFixtureOption{
			replace("\t\tdefault:", "\t\tcase high > center:\n\t\t\thigh = center - 1\n\t\tdefault:"),
		}},
		{"a labelled loop", []nestedFixtureOption{
			replace("for low <= high {", "scan: for low <= high {"),
			replace("return center", "break scan"),
		}},
		{"a fallthrough", []nestedFixtureOption{
			replace("low = center + 1", "low = center + 1\n\t\t\tfallthrough"),
		}},
		{"returning the target", []nestedFixtureOption{replace("return center", "return key")}},
		{"a reversed equality", []nestedFixtureOption{replace("a[center] == key", "key == a[center]")}},
		{"another equality operator", []nestedFixtureOption{replace("a[center] == key", "a[center] != key")}},
		{"another index compared", []nestedFixtureOption{replace("a[center] ==", "a[low] ==")}},
		{"another target compared", []nestedFixtureOption{replace("== key:", "== len(a):")}},
		{"an inclusive less-than", []nestedFixtureOption{replace("a[center] < key", "a[center] <= key")}},
		{"a clause moving the wrong endpoint", []nestedFixtureOption{
			replace("low = center + 1", "high = center + 1"),
		}},
		{"another stride", []nestedFixtureOption{replace("low = center + 1", "low = center + 2")}},
		{"a move without arithmetic", []nestedFixtureOption{replace("low = center + 1", "low = center")}},
		{"a default that grows the endpoint", []nestedFixtureOption{
			replace("high = center - 1", "high = center + 1"),
		}},
		{"a default that moves the other endpoint", []nestedFixtureOption{
			replace("high = center - 1", "low = center - 1"),
		}},
		{"a cap instead of len", []nestedFixtureOption{replace("len(a)-1", "cap(a)-1")}},
		{"another opening literal", []nestedFixtureOption{replace("low, high := 0,", "low, high := 1,")}},
		{"an opening endpoint off the built-in", []nestedFixtureOption{
			replace("len(a)-1", "len(a)-2"),
		}},
		{"endpoints in two statements", []nestedFixtureOption{
			replace("low, high := 0, len(a)-1", "low := 0\n\thigh := len(a)-1"),
		}},
		{"a statement inside the loop", []nestedFixtureOption{
			replace("switch {", "_ = key\n\t\tswitch {"),
		}},
		{"a statement after the search", []nestedFixtureOption{
			replace("\treturn -1\n}", "\treturn -1\n\treturn 0\n}"),
		}},
		{"another closing return", []nestedFixtureOption{replace("\treturn -1\n}", "\treturn 0\n}")}},
		{"a positive one", []nestedFixtureOption{replace("\treturn -1\n}", "\treturn +1\n}")}},
		{"a named result", []nestedFixtureOption{replace(") int {", ") (found int) {")}},
		{"a third parameter", []nestedFixtureOption{replace("key int) int", "key int, extra int) int")}},
		{"a named slice type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype ints []int\n"),
			replace("a []int", "a ints"),
		}},
		{"a method", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype demo struct{}\n"),
			replace("func Locate(", "func (box demo) Locate("),
		}},
		{"a generic declaration", []nestedFixtureOption{replace("func Locate(", "func Locate[T any](")}},
		{"a search in a closure", []nestedFixtureOption{
			replace("func Locate(a []int, key int) int {", "var search = func(a []int, key int) int {"),
			replace("\treturn -1\n}", "\treturn -1\n}\n\nvar _ = search\n"),
		}},
		// The midpoint shadows the target parameter by the same name, so every
		// reference below the loop denotes the local and not the parameter. The
		// binding checks compare objects, not names, and refuse the shape.
		{"a midpoint that shadows the target", []nestedFixtureOption{
			replace("center := low + (high-low)/2", "key := low + (high-low)/2"),
			replace("a[center] == key", "a[key] == key"),
			replace("return center", "return key"),
			replace("a[center] < key", "a[key] < key"),
			replace("low = center + 1", "low = key + 1"),
			replace("high = center - 1", "high = key - 1"),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			src := binarySearchFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Search != nil {
					t.Errorf("a %s carries the cases:\n%s", result.Kind, dumpResults(report))
				}
			}
		})
	}
}

func TestBinarySearchRefusesMissingEvidence(t *testing.T) {
	t.Run("redeclared parameter", func(t *testing.T) {
		src := binarySearchFixture(replace("key int", "a int"))
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("the fixture was expected not to type check:\n%v", report.TypeErrors)
		}
		for _, result := range report.Results {
			if result.Search != nil {
				t.Errorf("the ill typed declaration states cases")
			}
		}
	})

	t.Run("sibling problem", func(t *testing.T) {
		src := binarySearchFixture(replace("\treturn -1\n}", "\treturn -1\n}\n\nvar broken = undefinedName\n"))
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("the fixture was expected not to type check:\n%v", report.TypeErrors)
		}
		if cases := resultAt(t, report, src, "func Locate(").Search; cases == nil || !cases.Valid() {
			t.Errorf("a problem in another declaration withdrew the cases of this one")
		}
	})
}

// TestSearchCasesGateRefusesMismatchedStrategy covers the strategy the gate reads.
//
// Reasoning: the two shapes state different worst bounds over the same size, so a
// record pairing one shape's strategy with the other's bound contradicts itself and
// is refused, as is a record whose strategy names no shape at all. Each case below
// breaks exactly one field of an otherwise sound record read out of the analysis.
func TestSearchCasesGateRefusesMismatchedStrategy(t *testing.T) {
	bisectSrc := binarySearchFixture()
	bisectReport, _ := analyzeSource(t, bisectSrc)
	bisect := *resultAt(t, bisectReport, bisectSrc, "func Locate(").Search

	scanSrc := scanFixture()
	scanReport, _ := analyzeSource(t, scanSrc)
	scan := *resultAt(t, scanReport, scanSrc, "func FirstIndex(").Search

	if !bisect.Valid() || !scan.Valid() {
		t.Fatalf("the records the rules produced fail the gate:\nbisect %+v\nscan %+v", bisect, scan)
	}

	testCases := []struct {
		name    string
		base    *analysis.SearchCases
		corrupt func(*analysis.SearchCases)
	}{
		{"a bisect record claimed as a scan", &bisect, func(f *analysis.SearchCases) {
			f.Strategy = analysis.SearchScan
		}},
		{"a scan record claimed as a bisect", &scan, func(f *analysis.SearchCases) {
			f.Strategy = analysis.SearchBisect
		}},
		{"an unknown strategy", &bisect, func(f *analysis.SearchCases) {
			f.Strategy = analysis.SearchStrategy(9)
		}},
		{"a bisect worst stated with the scan's expression", &bisect, func(f *analysis.SearchCases) {
			f.Worst.Expression = "1 + n"
		}},
		{"a scan worst stated with the bisect's class", &scan, func(f *analysis.SearchCases) {
			f.Worst.Growth, f.Worst.Expression = analysis.GrowthLogarithmic, "1 + log₂(1 + n)"
		}},
		{"a corrupt best expression", &bisect, func(f *analysis.SearchCases) {
			f.Best.Expression = "n"
		}},
		{"a corrupt size definition", &bisect, func(f *analysis.SearchCases) {
			f.Size.Definition = "m = len(a)"
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			broken := *testCase.base
			testCase.corrupt(&broken)
			if broken.Valid() {
				t.Errorf("the gate accepted the broken record")
			}
		})
	}
}
