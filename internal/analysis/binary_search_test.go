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

// searchSkeleton is the complete inclusive-interval search with one slot for the
// statements the loop body holds after the midpoint declaration, so each accepted if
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

// binarySearchForm builds one search around the given loop-body statements.
func binarySearchForm(body string, options ...nestedFixtureOption) string {
	src := fmt.Sprintf(searchSkeleton, body)
	for _, option := range options {
		src = option(src)
	}
	return src
}

// binarySearchDeclaration analyzes one fixture and returns the report and the search
// declaration's result. The fixture must type check, the declaration must hold valid
// cases, and the two absences every proved search owes are checked here once: the
// selection hands back the record the rules produced, and the declaration claims no
// single time of its own.
func binarySearchDeclaration(t *testing.T, src string) (analysis.Report, analysis.Result) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	result := resultAt(t, report, src, "func Locate(")
	if result.Search == nil || !result.Search.Valid() {
		t.Fatalf("the declaration holds no valid cases:\n%s", dumpResults(report))
	}
	if result.Time.Supported() {
		t.Errorf("the declaration claims a single time of %s", result.Time.Expression)
	}
	if got := result.Cases(); got != result.Search {
		t.Errorf("the selection did not return the record the rules produced")
	}
	return report, result
}

// refuseBinarySearch asserts that every option changes the source it is given, that
// the result stays well typed, and that no result in it holds search cases, which is
// how a refused shape reports itself. A mutation that names text the fixture does not
// hold fails here instead of quietly re-testing an accepted shape.
func refuseBinarySearch(t *testing.T, src string, options ...nestedFixtureOption) {
	t.Helper()
	for _, option := range options {
		mutated := option(src)
		if mutated == src {
			t.Fatalf("a mutation leaves the fixture unchanged, so this case tests an accepted shape")
		}
		src = mutated
	}
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	for _, result := range report.Results {
		if result.Search != nil {
			t.Errorf("a %s holds the cases:\n%s", result.Kind, dumpResults(report))
		}
	}
}

// shadowMidpoint renames every use of center to key across the whole fixture, so
// the midpoint shadows the target parameter and every reference below the midpoint
// denotes the local and not the parameter.
func shadowMidpoint(src string) string {
	return strings.ReplaceAll(src, "center", "key")
}

// The three if forms the search accepts beside the switch. Each spells the same
// three-way split over the same names, the same midpoint and the same two endpoints.
const (
	// elseMatch ends the search on a match and holds the split as the else of the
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

// The rejected chain bodies below are each a complete loop body that differs from an
// accepted form in more than the one line a mutation can state.
const (
	// splitWithoutMatch keeps the split of the chained form and drops its match.
	splitWithoutMatch = `		if a[center] < key {
			low = center + 1
		} else {
			high = center - 1
		}`

	// matchWithElse gives the match of the two-statement form an else of its own.
	matchWithElse = `		if a[center] == key {
			return center
		} else {
			high = center - 1
		}
		if a[center] < key {
			low = center + 1
		} else {
			high = center - 1
		}`

	// splitBeforeMatch states the split ahead of the match.
	splitBeforeMatch = `		if a[center] < key {
			low = center + 1
		} else {
			high = center - 1
		}
		if a[center] == key {
			return center
		}`

	// exchangedUpdates pairs each comparison with the endpoint the other calls for.
	exchangedUpdates = `		if a[center] < key {
			high = center - 1
		} else if a[center] > key {
			low = center + 1
		} else {
			return center
		}`
)

func TestBinarySearchStatesItsTwoCases(t *testing.T) {
	_, result := binarySearchDeclaration(t, binarySearchFixture())
	cases := result.Search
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
	if cases.Certainty != analysis.CertaintyConditional || len(cases.Assumptions) != 1 ||
		cases.Assumptions[0] != scanLenPrecondition {
		t.Errorf("certainty = %v, assumptions = %v", cases.Certainty, cases.Assumptions)
	}
	for _, expected := range []struct {
		caseName, expression string
		growth               analysis.Growth
	}{
		{"best", "1", analysis.GrowthConstant},
		{"worst", "1 + log₂(1 + n)", analysis.GrowthLogarithmic},
	} {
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
	// evidence names what it does not claim.
	best := cases.Best.Reason + strings.Join(cases.Best.Evidence, " ")
	worst := cases.Worst.Reason + strings.Join(cases.Worst.Evidence, " ")
	for _, stated := range []struct{ text, wanted string }{
		{best, "initial interval guard"}, {best, "empty slice"}, {best, "tight"},
		{worst, "empty slice"}, {worst, "floor(width/2)"}, {worst, "forced to the right side"},
		{worst, "ceil(log₂(1 + n))"}, {worst, "constant work"}, {worst, "lookup correctness"},
	} {
		if !strings.Contains(stated.text, stated.wanted) {
			t.Errorf("the cases never state %q:\n%s", stated.wanted, stated.text)
		}
	}
	if strings.Contains(worst, "floor(log₂") {
		t.Errorf("the worst case states the floor pass count instead of the ceiling")
	}
}

// TestBinarySearchMissCountIsTheCeiling checks the pass count the evidence calls the
// ceiling against the search itself. TestBinarySearchStatesItsTwoCases checks that the
// evidence states this ceiling and no floor.
func TestBinarySearchMissCountIsTheCeiling(t *testing.T) {
	for _, n := range []int{0, 1, 2, 3, 4, 7, 8, 15, 16, 31, 32, 1023, 1024} {
		if got, want := longestMissPasses(n), bits.Len(uint(n)); got != want {
			t.Errorf("n = %d: the longest miss takes %d passes, the ceiling says %d", n, got, want)
		}
	}
}

// longestMissPasses counts the passes of the search whose key exceeds every element,
// where each comparison keeps the right half.
func longestMissPasses(n int) int {
	passes := 0
	for low, high := 0, n-1; low <= high; {
		center := low + (high-low)/2
		low = center + 1
		passes++
	}
	return passes
}

func TestBinarySearchStatesTheSizeInAFreshSymbol(t *testing.T) {
	// Every name the search uses then spends n, m, N, M and k, so the size is stated
	// in the next candidate. The same renaming states both spellings.
	taken := []nestedFixtureOption{
		replace("a []int, key int", "n []int, m int"),
		replace("low, high := 0, len(a)-1", "N, M := 0, len(n)-1"),
		replace("for low <= high {", "for N <= M {"),
		replace("center := low + (high-low)/2", "k := N + (M-N)/2"),
		replace("a[center] == key", "n[k] == m"),
		replace("a[center] < key", "n[k] < m"),
		replace("return center", "return k"),
		replace("low = center + 1", "N = k + 1"),
		replace("high = center - 1", "M = k - 1"),
	}
	testCases := []struct{ name, source, parameter, size string }{
		{"the switch with plain names", binarySearchFixture(), "a", "n"},
		{"the switch with every symbol taken", binarySearchFixture(taken...), "n", "L"},
		{"a chain with plain names", binarySearchForm(elseMatch), "a", "n"},
		{"a chain with every symbol taken", binarySearchForm(elseMatch, taken...), "n", "L"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, result := binarySearchDeclaration(t, testCase.source)
			cases := result.Search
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

// TestBinarySearchAcceptsTheIfForms covers the three if chains that state the same
// three-way split as the switch.
//
// Reasoning: each chain compares the element at the midpoint against the target and
// returns the midpoint on a match, and each keeps one half on a miss by moving one
// endpoint past the midpoint. The proof rests on the same facts over the same objects
// and the same size, so a chain must report exactly what the switch reports, down to
// the size symbol and both cases, and no other target in the file reports the cases.
func TestBinarySearchAcceptsTheIfForms(t *testing.T) {
	_, switchResult := binarySearchDeclaration(t, binarySearchFixture())
	for _, form := range []struct{ name, body string }{
		{"the match and the split in one chain", elseMatch},
		{"the match and the split as two statements", separateMatch},
		{"the split stated first", splitFirst},
	} {
		t.Run(form.name, func(t *testing.T) {
			src := binarySearchForm(form.body)
			report, result := binarySearchDeclaration(t, src)
			if !reflect.DeepEqual(result.Search, switchResult.Search) {
				t.Errorf("cases =\n%+v\nwant the record the switch holds\n%+v",
					result.Search, switchResult.Search)
			}
			if result.Reason != switchResult.Reason {
				t.Errorf("reason = %q, want the switch's %q", result.Reason, switchResult.Reason)
			}
			var carriers int
			for _, candidate := range report.Results {
				if candidate.Search == nil {
					continue
				}
				carriers++
				if candidate.Kind != analysis.TargetFunction || candidate.Name != "Locate" {
					t.Errorf("a %s target holds the cases", candidate.Kind)
				}
			}
			if carriers != 1 {
				t.Errorf("%d results hold the cases, want exactly the declaration", carriers)
			}
			for _, anchor := range []string{"for low <= high {", "return -1"} {
				if other := resultAt(t, report, src, anchor); other.Search != nil {
					t.Errorf("%q holds the cases", anchor)
				}
			}
		})
	}
}

// TestBinarySearchAcceptsTheMirroredGuard covers the inclusive guard written the
// other way around.
//
// Reasoning: the guard proves the interval nonempty over the same two endpoint
// objects, so high >= low states the same fact as low <= high with the operands
// and the operator mirrored, and the search must report exactly the record the
// straight guard holds: the same two conditional cases over the same size, and
// no single time of its own. The controls keep the acceptance tight: a wrong
// direction, an exclusive operator and a foreign object each stay refused, and
// every control stays well typed.
func TestBinarySearchAcceptsTheMirroredGuard(t *testing.T) {
	switchSource := binarySearchFixture()
	_, switchResult := binarySearchDeclaration(t, switchSource)
	testCases := []struct{ name, src string }{
		{"the switch under the mirrored guard",
			binarySearchFixture(replace("for low <= high {", "for high >= low {"))},
		{"a chain under the mirrored guard",
			binarySearchForm(elseMatch, replace("for low <= high {", "for high >= low {"))},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, result := binarySearchDeclaration(t, testCase.src)
			if !reflect.DeepEqual(result.Search, switchResult.Search) {
				t.Errorf("cases =\n%+v\nwant the record the straight guard holds\n%+v",
					result.Search, switchResult.Search)
			}
			if result.Reason != switchResult.Reason {
				t.Errorf("reason = %q, want the straight guard's %q", result.Reason, switchResult.Reason)
			}
		})
	}
	controls := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"a reversed inclusive guard", []nestedFixtureOption{replace("for low <= high {", "for low >= high {")}},
		{"an exclusive mirrored guard", []nestedFixtureOption{replace("for low <= high {", "for high > low {")}},
		{"a mirrored guard over a foreign low", []nestedFixtureOption{replace("for low <= high {", "for high >= key {")}},
		{"a mirrored guard over a foreign high", []nestedFixtureOption{replace("for low <= high {", "for key >= high {")}},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			refuseBinarySearch(t, switchSource, control.options...)
		})
	}
}

// TestBinarySearchRefusesNeighbouringShapes covers every shape the search refuses.
//
// Reasoning: the declaration checks its parameters, its result and the three statements
// of its body before any loop shape is read, so those cases are stated once. Every
// accepted spelling matches the loop branch on its own, so each mutation of that
// branch is checked against all four. The last group states the constructs one
// spelling alone has, such as the switch's clauses and the second if of a chain.
func TestBinarySearchRefusesNeighbouringShapes(t *testing.T) {
	switchSource := binarySearchFixture()
	chainSource := binarySearchForm(elseMatch)
	separateSource := binarySearchForm(separateMatch)
	splitSource := binarySearchForm(splitFirst)
	accepted := []struct{ name, src string }{
		{"the switch", switchSource},
		{"a chained match", chainSource},
		{"the match stated apart", separateSource},
		{"the split stated first", splitSource},
	}

	t.Run("the declaration", func(t *testing.T) {
		testCases := []struct {
			name    string
			options []nestedFixtureOption
		}{
			{"a third parameter", []nestedFixtureOption{replace("key int) int", "key int, extra int) int")}},
			{"a named result", []nestedFixtureOption{replace(") int {", ") (found int) {")}},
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
			{"a statement after the search", []nestedFixtureOption{
				replace("\treturn -1\n}", "\treturn -1\n\treturn 0\n}"),
			}},
			{"another closing return", []nestedFixtureOption{replace("\treturn -1\n}", "\treturn 0\n}")}},
			{"a positive one", []nestedFixtureOption{replace("\treturn -1\n}", "\treturn +1\n}")}},
			{"a cap instead of len", []nestedFixtureOption{replace("len(a)-1", "cap(a)-1")}},
			{"another opening literal", []nestedFixtureOption{replace("low, high := 0,", "low, high := 1,")}},
			{"an opening endpoint off the built-in", []nestedFixtureOption{
				replace("len(a)-1", "len(a)-2"),
			}},
			{"endpoints in two statements", []nestedFixtureOption{
				replace("low, high := 0, len(a)-1", "low := 0\n\thigh := len(a)-1"),
			}},
			{"an exclusive guard", []nestedFixtureOption{replace("for low <= high {", "for low < high {")}},
			{"a reversed guard", []nestedFixtureOption{replace("for low <= high {", "for high <= low {")}},
			{"a loop post statement", []nestedFixtureOption{
				replace("for low <= high {", "for ; low <= high; low++ {"),
			}},
			{"discarding the loop condition", []nestedFixtureOption{replace("low <= high", "low <= key")}},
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
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				refuseBinarySearch(t, switchSource, testCase.options...)
			})
		}
	})

	t.Run("every spelling", func(t *testing.T) {
		mutations := []struct {
			name    string
			options []nestedFixtureOption
		}{
			{"returning the target", []nestedFixtureOption{replace("return center", "return key")}},
			{"a second statement in the match", []nestedFixtureOption{
				replace("return center", "return center; key++"),
			}},
			{"comparing another index", []nestedFixtureOption{replace("a[center]", "a[low]")}},
			{"another target", []nestedFixtureOption{replace("a[center] < key", "a[center] < high")}},
			{"a reversed comparison", []nestedFixtureOption{replace("a[center] < key", "key < a[center]")}},
			{"an inclusive less-than", []nestedFixtureOption{replace("a[center] <", "a[center] <=")}},
			{"another stride", []nestedFixtureOption{replace("low = center + 1", "low = center + 2")}},
			{"keeping the midpoint in the low endpoint", []nestedFixtureOption{
				replace("low = center + 1", "low = center"),
			}},
			{"keeping the midpoint in the high endpoint", []nestedFixtureOption{
				replace("high = center - 1", "high = center"),
			}},
			{"growing the high endpoint", []nestedFixtureOption{
				replace("high = center - 1", "high = center + 1"),
			}},
			{"the low update moving the other endpoint", []nestedFixtureOption{
				replace("low = center + 1", "high = center + 1"),
			}},
			{"the high update moving the other endpoint", []nestedFixtureOption{
				replace("high = center - 1", "low = center - 1"),
			}},
			{"a second statement in the split", []nestedFixtureOption{
				replace("high = center - 1", "high = center - 1\n\t\t\tkey++"),
			}},
			{"an extra statement after the midpoint", []nestedFixtureOption{
				replace("center := low + (high-low)/2", "center := low + (high-low)/2\n\t\t_ = key"),
			}},
			{"an extra statement at the end of the loop body", []nestedFixtureOption{
				replace("\t}\n\treturn -1", "\t\t_ = key\n\t}\n\treturn -1"),
			}},
		}
		for _, mutation := range mutations {
			for _, spelling := range accepted {
				t.Run(spelling.name+" "+mutation.name, func(t *testing.T) {
					refuseBinarySearch(t, spelling.src, mutation.options...)
				})
			}
		}
	})

	t.Run("one spelling", func(t *testing.T) {
		testCases := []struct {
			name, src string
			options   []nestedFixtureOption
		}{
			// The switch's own clauses and the operand mutations of its
			// comparisons, stated against the switch alone.
			{"a switch tag", switchSource, []nestedFixtureOption{replace("switch {", "switch key == key {")}},
			{"a switch initialiser", switchSource, []nestedFixtureOption{replace("switch {", "switch _ = 0; {")}},
			{"a conditional last clause", switchSource, []nestedFixtureOption{
				replace("default:", "case high > center:"),
			}},
			{"a fourth clause", switchSource, []nestedFixtureOption{
				replace("\t\tdefault:", "\t\tcase high > center:\n\t\t\thigh = center - 1\n\t\tdefault:"),
			}},
			{"a labelled loop", switchSource, []nestedFixtureOption{
				replace("for low <= high {", "scan: for low <= high {"),
				replace("return center", "break scan"),
			}},
			{"a fallthrough", switchSource, []nestedFixtureOption{
				replace("low = center + 1", "low = center + 1\n\t\t\tfallthrough"),
			}},
			{"another equality operator", switchSource, []nestedFixtureOption{
				replace("a[center] == key", "a[center] != key"),
			}},
			{"an equality with its operands reversed", switchSource, []nestedFixtureOption{
				replace("a[center] == key", "key == a[center]"),
			}},
			{"the equality compared against the length", switchSource, []nestedFixtureOption{
				replace("a[center] == key", "a[center] == len(a)"),
			}},
			{"the second comparison indexing the low endpoint", switchSource, []nestedFixtureOption{
				replace("a[center] < key", "a[low] < key"),
			}},
			// The chains: complete bodies that no single line turns an accepted form
			// into, every if of every chain with an initialiser of its own, the
			// second ifs with their own elements, and the objects a binding check
			// compares.
			{"a chained match without its final else", chainSource, []nestedFixtureOption{
				replace("\t\t} else {\n\t\t\thigh = center - 1\n\t\t}", "\t\t}"),
			}},
			{"a split with no match to return", binarySearchForm(splitWithoutMatch), nil},
			{"a match that has an else of its own", binarySearchForm(matchWithElse), nil},
			{"the split stated before the match", binarySearchForm(splitBeforeMatch), nil},
			{"the two updates exchanged", binarySearchForm(exchangedUpdates), nil},
			{"a split first without its final else", splitSource, []nestedFixtureOption{
				replace("\t\t} else {\n\t\t\treturn center\n\t\t}", "\t\t}"),
			}},
			{"the match moved into a third comparison", splitSource, []nestedFixtureOption{
				replace("\t\t} else {", "\t\t} else if a[center] == key {"),
			}},
			{"an initialiser on the chained match", chainSource, []nestedFixtureOption{
				replace("if a[center] ==", "if _ = key; a[center] =="),
			}},
			{"an initialiser on the else-if", chainSource, []nestedFixtureOption{
				replace("} else if a[center] <", "} else if _ = key; a[center] <"),
			}},
			{"another element in the else-if", chainSource, []nestedFixtureOption{
				replace("} else if a[center] <", "} else if a[low] <"),
			}},
			{"an initialiser on the separate match", separateSource, []nestedFixtureOption{
				replace("if a[center] ==", "if _ = key; a[center] =="),
			}},
			{"an initialiser on the second if", separateSource, []nestedFixtureOption{
				replace("if a[center] < key {", "if _ = key; a[center] < key {"),
			}},
			{"another element in the second if", separateSource, []nestedFixtureOption{
				replace("if a[center] < key {", "if a[low] < key {"),
			}},
			{"an initialiser on the first comparison", splitSource, []nestedFixtureOption{
				replace("if a[center] <", "if _ = key; a[center] <"),
			}},
			{"an initialiser on the second comparison", splitSource, []nestedFixtureOption{
				replace("} else if a[center] >", "} else if _ = key; a[center] >"),
			}},
			{"another element in the second comparison", splitSource, []nestedFixtureOption{
				replace("a[center] >", "a[low] >"),
			}},
			{"an inclusive operator in the second comparison", splitSource, []nestedFixtureOption{
				replace("a[center] >", "a[center] >="),
			}},
			// The midpoint shadows the target parameter by the same name, so every
			// reference below it denotes the local and not the parameter. The binding
			// checks compare objects, not names, and refuse the shape.
			{"the switch whose midpoint shadows the target", switchSource, []nestedFixtureOption{
				shadowMidpoint,
			}},
			{"a chained match whose midpoint shadows the target", chainSource, []nestedFixtureOption{
				shadowMidpoint,
			}},
			{"the match stated apart whose midpoint shadows the target", separateSource, []nestedFixtureOption{
				shadowMidpoint,
			}},
			{"the split stated first whose midpoint shadows the target", splitSource, []nestedFixtureOption{
				shadowMidpoint,
			}},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				refuseBinarySearch(t, testCase.src, testCase.options...)
			})
		}
	})
}

// TestBinarySearchRefusesMissingEvidence covers the type evidence the cases rest on.
// A problem the checker reported inside the declaration leaves that declaration
// without cases, while a problem in a sibling declaration is outside it and withdraws
// nothing. Both spellings reach the check before any shape is matched, so each
// mutation is stated once for each.
func TestBinarySearchRefusesMissingEvidence(t *testing.T) {
	fixtures := []struct{ name, src string }{
		{"the switch", binarySearchFixture()},
		{"a chain", binarySearchForm(elseMatch)},
	}
	t.Run("a problem inside the declaration", func(t *testing.T) {
		for _, fixture := range fixtures {
			t.Run(fixture.name, func(t *testing.T) {
				src := replace("key int", "a int")(fixture.src)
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
		}
	})

	t.Run("a problem in a sibling declaration", func(t *testing.T) {
		for _, fixture := range fixtures {
			t.Run(fixture.name, func(t *testing.T) {
				src := replace("\treturn -1\n}", "\treturn -1\n}\n\nvar broken = undefinedName\n")(fixture.src)
				report, _ := analyzeSource(t, src)
				if !report.IllTyped {
					t.Fatalf("the fixture was expected not to type check:\n%v", report.TypeErrors)
				}
				if cases := resultAt(t, report, src, "func Locate(").Search; cases == nil || !cases.Valid() {
					t.Errorf("a problem in another declaration withdrew the cases of this one")
				}
			})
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
