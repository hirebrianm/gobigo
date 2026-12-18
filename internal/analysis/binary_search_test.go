package analysis_test

import (
	"fmt"
	"math/bits"
	"reflect"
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

// searchSkeleton is the complete inclusive-interval search with one slot for the
// statements the loop body holds after the midpoint declaration, so every accepted if
// form is a readable fixture of its own rather than a substitution over the switch.
const searchSkeleton = `package demo

func Locate(a []int, key int) int {
	low, high := 0, len(a)-1
	for low <= high {
		center := low + (high-low)/2
%s
	}
	return -1
}
`

// binarySearchForm builds one search around the given loop-body statements, applying
// each option in order.
func binarySearchForm(body string, options ...nestedFixtureOption) string {
	src := fmt.Sprintf(searchSkeleton, body)
	for _, option := range options {
		src = option(src)
	}
	return src
}

// The three if forms the search accepts beside the switch. Each spells the same
// three-way split over the same names, the same midpoint and the same two endpoints.
const (
	// elseMatch ends the search on a match and carries the split as the else of the
	// same if.
	elseMatch = `		if a[center] == key {
			return center
		} else if a[center] < key {
			low = center + 1
		} else {
			high = center - 1
		}`

	// separateMatch states the match and the split as two statements of the body.
	separateMatch = `		if a[center] == key {
			return center
		}
		if a[center] < key {
			low = center + 1
		} else {
			high = center - 1
		}`

	// splitFirst compares in the other order and returns the midpoint from the final
	// else.
	splitFirst = `		if a[center] < key {
			low = center + 1
		} else if a[center] > key {
			high = center - 1
		} else {
			return center
		}`
)

// The near-miss bodies below each differ from an accepted form in exactly the
// construct their name states, and each is a complete loop body of its own.
const (
	// elseMatchWithoutElse drops the final else of the chained form.
	elseMatchWithoutElse = `		if a[center] == key {
			return center
		} else if a[center] < key {
			low = center + 1
		}`

	// elseMatchWithoutMatch keeps the split and drops the match.
	elseMatchWithoutMatch = `		if a[center] < key {
			low = center + 1
		} else {
			high = center - 1
		}`

	// separateMatchWithElse gives the match an else of its own.
	separateMatchWithElse = `		if a[center] == key {
			return center
		} else {
			high = center - 1
		}
		if a[center] < key {
			low = center + 1
		} else {
			high = center - 1
		}`

	// separateMatchReversed states the split before the match.
	separateMatchReversed = `		if a[center] < key {
			low = center + 1
		} else {
			high = center - 1
		}
		if a[center] == key {
			return center
		}`

	// splitFirstWithoutElse drops the final else that returns the midpoint.
	splitFirstWithoutElse = `		if a[center] < key {
			low = center + 1
		} else if a[center] > key {
			high = center - 1
		}`

	// splitFirstWithMatchLast moves the return into a third comparison.
	splitFirstWithMatchLast = `		if a[center] < key {
			low = center + 1
		} else if a[center] > key {
			high = center - 1
		} else if a[center] == key {
			return center
		}`

	// splitFirstSwappedUpdates exchanges the two updates, so neither branch pairs
	// its comparison with the endpoint that comparison calls for.
	splitFirstSwappedUpdates = `		if a[center] < key {
			high = center - 1
		} else if a[center] > key {
			low = center + 1
		} else {
			return center
		}`

	// workAfterTheChain states an accepted form and then does more work in the loop.
	workAfterTheChain = elseMatch + `
		_ = key`
)

// TestBinarySearchAcceptsTheIfForms covers the three if chains that state the same
// three-way split as the switch.
//
// Reasoning: each chain compares the element at the midpoint against the target and
// returns the midpoint on a match, and each keeps one half on a miss by moving one
// endpoint past the midpoint. The proof rests on the same facts over the same objects
// and the same size, so the record a chain carries must be exactly the record the
// switch carries, down to the size symbol and both cases. The declaration still
// reports two conditional cases and no single bound, and no other target in the file
// carries the record.
func TestBinarySearchAcceptsTheIfForms(t *testing.T) {
	switchSrc := binarySearchFixture()
	switchReport, _ := analyzeSource(t, switchSrc)
	switchDeclaration := resultAt(t, switchReport, switchSrc, "func Locate(")
	want := switchDeclaration.Search
	if want == nil || !want.Valid() {
		t.Fatalf("the switch carries no valid cases:\n%s", dumpResults(switchReport))
	}
	testCases := []struct{ name, body string }{
		{"the match and the split in one chain", elseMatch},
		{"the match and the split as two statements", separateMatch},
		{"the split before the match", splitFirst},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			src := binarySearchForm(testCase.body)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
			declaration := resultAt(t, report, src, "func Locate(")
			cases := declaration.Search
			if cases == nil {
				t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
			}
			if !cases.Valid() {
				t.Errorf("the record the rules produced fails the gate it is required to pass")
			}
			if !reflect.DeepEqual(cases, want) {
				t.Errorf("cases =\n%+v\nwant the record the switch carries\n%+v", cases, want)
			}
			if declaration.Reason != switchDeclaration.Reason {
				t.Errorf("reason = %q, want the switch's %q", declaration.Reason, switchDeclaration.Reason)
			}
			if got := declaration.Cases(); got != cases {
				t.Errorf("the selection did not return the record the rules produced")
			}
			if declaration.Time.Supported() {
				t.Errorf("the declaration claims a single time of %s", declaration.Time.Expression)
			}

			var carriers int
			for _, result := range report.Results {
				if result.Search == nil {
					continue
				}
				carriers++
				if result.Kind != analysis.TargetFunction || result.Name != "Locate" {
					t.Errorf("a %s target carries the cases", result.Kind)
				}
			}
			if carriers != 1 {
				t.Errorf("%d results carry the cases, want exactly the declaration", carriers)
			}
			for _, anchor := range []string{"for low <= high {", "return -1"} {
				if result := resultAt(t, report, src, anchor); result.Search != nil {
					t.Errorf("%q carries the cases", anchor)
				}
			}
		})
	}
}

// TestBinarySearchIfFormsStateTheSizeInAFreshSymbol covers the names the chains may
// use.
//
// Reasoning: every reference is matched by object identity, so the source is free to
// rename the slice, the target and the three locals, and the size is stated in the
// first symbol the source has not spent on one of those objects, exactly as it is for
// the switch.
func TestBinarySearchIfFormsStateTheSizeInAFreshSymbol(t *testing.T) {
	const renamed = `package demo

func Find(xs []int, wanted int) int {
	lo, hi := 0, len(xs)-1
	for lo <= hi {
		mid := lo + (hi-lo)/2
		if xs[mid] == wanted {
			return mid
		} else if xs[mid] < wanted {
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return -1
}
`
	// The parameters and the three locals spend n, m, N, M and k, so the size is
	// stated in the next candidate.
	const everySymbolTaken = `package demo

func Locate(n []int, m int) int {
	N, M := 0, len(n)-1
	for N <= M {
		k := N + (M-N)/2
		if n[k] == m {
			return k
		} else if n[k] < m {
			N = k + 1
		} else {
			M = k - 1
		}
	}
	return -1
}
`
	testCases := []struct{ name, source, parameter, size string }{
		{"plain names", renamed, "xs", "n"},
		{"every shared symbol taken", everySymbolTaken, "n", "L"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.source)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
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

// refusesSearchCases asserts that a fixture stays well typed and that no result in it
// carries search cases, which is how a refused shape reports itself.
func refusesSearchCases(t *testing.T, src string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	for _, result := range report.Results {
		if result.Search != nil {
			t.Errorf("a %s carries the cases:\n%s", result.Kind, dumpResults(report))
		}
	}
}

// TestBinarySearchIfFormsRefuseNeighbouringShapes covers what the chains refuse.
//
// Reasoning: each mutation below changes one thing every form carries, so it is
// checked against all three, and each complete body below differs from an accepted
// form in exactly one construct. A missing statement, an extra statement, an if
// initialiser, a comparison or an update paired with the wrong endpoint, another
// object, and a return in the wrong place are each a different shape, and none of
// them is the search whose two cases this rule states.
func TestBinarySearchIfFormsRefuseNeighbouringShapes(t *testing.T) {
	forms := []struct{ name, body string }{
		{"the chained match", elseMatch},
		{"the separate match", separateMatch},
		{"the split first", splitFirst},
	}
	mutations := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"returning the target", []nestedFixtureOption{replace("return center", "return key")}},
		{"carrying a second statement in the match", []nestedFixtureOption{
			replace("return center", "return center; key++"),
		}},
		{"comparing another index", []nestedFixtureOption{replace("a[center]", "a[low]")}},
		{"comparing with an inclusive operator", []nestedFixtureOption{
			replace("a[center] <", "a[center] <="),
		}},
		{"another stride", []nestedFixtureOption{replace("low = center + 1", "low = center + 2")}},
		{"a low update that keeps the midpoint", []nestedFixtureOption{
			replace("low = center + 1", "low = center"),
		}},
		{"a high update that keeps the midpoint", []nestedFixtureOption{
			replace("high = center - 1", "high = center"),
		}},
		{"a high update that grows the endpoint", []nestedFixtureOption{
			replace("high = center - 1", "high = center + 1"),
		}},
		{"a split that moves the other endpoint", []nestedFixtureOption{
			replace("high = center - 1", "low = center - 1"),
		}},
		{"carrying a second statement in the split", []nestedFixtureOption{
			replace("high = center - 1", "high = center - 1\n\t\t\tkey++"),
		}},
		{"carrying an extra statement after the chain", []nestedFixtureOption{
			replace("\t}\n\treturn -1", "\t\t_ = key\n\t}\n\treturn -1"),
		}},
		{"an if with an initialiser", []nestedFixtureOption{
			replace("if a[center]", "if _ = key; a[center]"),
		}},
		// The midpoint shadows the target parameter by the same name, so every
		// reference below it denotes the local and not the parameter. The binding
		// checks compare objects, not names, and refuse the shape.
		{"a midpoint that shadows the target", []nestedFixtureOption{
			replace("center := low + (high-low)/2", "key := low + (high-low)/2"),
			replace("a[center] ==", "a[key] =="),
			replace("a[center] <", "a[key] <"),
			replace("a[center] >", "a[key] >"),
			replace("return center", "return key"),
			replace("low = center + 1", "low = key + 1"),
			replace("high = center - 1", "high = key - 1"),
		}},
	}
	for _, mutation := range mutations {
		for _, form := range forms {
			t.Run(form.name+" "+mutation.name, func(t *testing.T) {
				refusesSearchCases(t, binarySearchForm(form.body, mutation.options...))
			})
		}
	}

	nearMisses := []struct {
		name string
		body string
	}{
		{"a chained match without a final else", elseMatchWithoutElse},
		{"a split with no match to return", elseMatchWithoutMatch},
		{"a match that carries an else of its own", separateMatchWithElse},
		{"the split stated before the match", separateMatchReversed},
		{"a split first without a final else", splitFirstWithoutElse},
		{"the match moved into a third comparison", splitFirstWithMatchLast},
		{"the two updates exchanged", splitFirstSwappedUpdates},
		{"work stated after the chain", workAfterTheChain},
	}
	for _, nearMiss := range nearMisses {
		t.Run(nearMiss.name, func(t *testing.T) {
			refusesSearchCases(t, binarySearchForm(nearMiss.body))
		})
	}
}

// TestBinarySearchIfFormsRefuseMissingEvidence covers the type evidence the cases
// rest on. A problem the checker reported inside the declaration leaves that
// declaration without cases, while a problem in a sibling declaration is outside it
// and withdraws nothing.
func TestBinarySearchIfFormsRefuseMissingEvidence(t *testing.T) {
	t.Run("redeclared parameter", func(t *testing.T) {
		src := binarySearchForm(elseMatch, replace("key int", "a int"))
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
		src := binarySearchForm(splitFirst, replace("package demo", "package demo\n\nvar broken = undefinedName\n"))
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("the fixture was expected not to type check:\n%v", report.TypeErrors)
		}
		if cases := resultAt(t, report, src, "func Locate(").Search; cases == nil || !cases.Valid() {
			t.Errorf("a problem in another declaration withdrew the cases of this one")
		}
	})
}

// TestBinarySearchIfFormsLeaveTheOtherIntervalSearchesAlone keeps the new chains out
// of the bodies the other interval searches share.
//
// Reasoning: the half-open searches and the occurrence searches prove one midpoint
// statement and then exactly one branch statement, and that two-statement contract is
// unchanged here. One extra statement inside either loop leaves the declaration at
// three statements and the loop body at three, which still refuses the whole shape,
// so sharing the midpoint proof with this search cannot have widened them into
// accepting an extra statement.
func TestBinarySearchIfFormsLeaveTheOtherIntervalSearchesAlone(t *testing.T) {
	halfOpen := lowerBoundFixture(replace("\t}\n\treturn lo", "\t\t_ = key\n\t}\n\treturn lo"))
	occurrence := firstOccurrenceFixture(replace("\t}\n\treturn found", "\t\t_ = needle\n\t}\n\treturn found"))
	testCases := []struct {
		name string
		src  string
	}{
		{"a half-open search with a statement after its branch", halfOpen},
		{"an occurrence search with a statement after its branch", occurrence},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkRefusesSource(t, testCase.src)
		})
	}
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
