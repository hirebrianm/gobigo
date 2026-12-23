package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// firstOccurrenceFixture is the canonical first-occurrence search, with each case's
// substitutions applied in order.
func firstOccurrenceFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Leftmost(items []int, needle int) int {
	left, right, found := 0, len(items)-1, -1
	for left <= right {
		pivot := left + (right-left)/2
		if items[pivot] >= needle {
			if items[pivot] == needle {
				found = pivot
			}
			right = pivot - 1
		} else {
			left = pivot + 1
		}
	}
	return found
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

// The second fixture takes all six preferred size symbols.
var firstOccurrencePartialNames = strings.NewReplacer(
	"Leftmost", "First", "items", "m", "needle", "key",
	"left", "N", "right", "M", "pivot", "L", "found", "k")

var firstOccurrenceCollisionNames = strings.NewReplacer(
	"items", "n", "needle", "m", "left", "N", "right", "M", "pivot", "k", "found", "L")

func TestFirstOccurrenceTime(t *testing.T) {
	for _, tc := range []struct{ src, parameter, symbol string }{
		{firstOccurrenceFixture(), "items", "n"},
		{firstOccurrencePartialNames.Replace(firstOccurrenceFixture()), "m", "n"},
		{firstOccurrenceCollisionNames.Replace(firstOccurrenceFixture()), "n", "S"},
	} {
		t.Run(tc.symbol+"/"+tc.parameter, func(t *testing.T) {
			checkOccurrenceSearch(t, tc.src, tc.parameter, tc.symbol, "first", "last")
		})
	}
}

// checkOccurrenceSearch asserts one of the two closed-interval searches: the
// same conditional logarithmic bound as the other interval searches, plus the
// evidence checks that keep the directions apart. The accumulator starts at the
// miss marker, so no empty-input return value may appear in the proof, and the
// evidence names only the proved direction.
func checkOccurrenceSearch(t *testing.T, src, parameter, symbol, direction, other string) {
	t.Helper()
	report := checkIntervalSearch(t, src, parameter, symbol,
		"floor(w/2)", "floor((w-1)/2)", "zero when w = 1", "logarithm",
		"without indexing", "constant time", "never ends the loop", "no order",
		"finding the "+direction+" occurrence")
	for _, r := range report.Results {
		evidence := strings.Join(r.Time.Evidence, " ")
		if strings.Contains(evidence, "returns 0") || strings.Contains(evidence, other+" occurrence") {
			t.Errorf("the %s-occurrence evidence claims another search's facts:\n%s", direction, dumpResults(report))
		}
	}
}

func TestFirstOccurrenceRefusesNeighbouringShapes(t *testing.T) {
	testCases := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"an exclusive guard", []nestedFixtureOption{replace("for left <= right {", "for left < right {")}},
		{"a reversed guard", []nestedFixtureOption{replace("for left <= right {", "for right <= left {")}},
		{"a guard over another object", []nestedFixtureOption{replace("for left <= right {", "for left <= needle {")}},
		{"a loop initialiser", []nestedFixtureOption{replace("for left <= right {", "for _ = needle; left <= right; {")}},
		{"a loop post statement", []nestedFixtureOption{replace("for left <= right {", "for ; left <= right; left++ {")}},
		{"the overflow-prone midpoint", []nestedFixtureOption{
			replace("(right-left)/2", "(left+right)/2"),
		}},
		{"an unparenthesized difference", []nestedFixtureOption{
			replace("(right-left)/2", "right-left/2"),
		}},
		{"a midpoint off the low endpoint", []nestedFixtureOption{
			replace("pivot := left +", "pivot := right +"),
		}},
		{"another divisor", []nestedFixtureOption{replace("(right-left)/2", "(right-left)/3")}},
		{"an extra operation in the midpoint", []nestedFixtureOption{
			replace("pivot := left + (right-left)/2", "pivot := left + (right-left)/2 + 0"),
		}},
		{"a statement before the midpoint", []nestedFixtureOption{
			replace("pivot := left + (right-left)/2", "_ = needle\n\t\tpivot := left + (right-left)/2"),
		}},
		{"another comparison operator", []nestedFixtureOption{
			replace("items[pivot] >= needle", "items[pivot] > needle"),
		}},
		{"a reversed comparison", []nestedFixtureOption{
			replace("items[pivot] >= needle", "needle <= items[pivot]"),
		}},
		{"an element of another index", []nestedFixtureOption{
			replace("items[pivot] >= needle", "items[left] >= needle"),
		}},
		{"another target", []nestedFixtureOption{
			replace("items[pivot] >= needle", "items[pivot] >= right"),
		}},
		{"an if with an initialiser", []nestedFixtureOption{
			replace("if items[pivot] >= needle {", "if _ = 0; items[pivot] >= needle {"),
		}},
		{"an inner if with an initialiser", []nestedFixtureOption{
			replace("if items[pivot] == needle {", "if _ = 0; items[pivot] == needle {"),
		}},
		{"a missing else", []nestedFixtureOption{
			replace("\t\t} else {\n\t\t\tleft = pivot + 1\n\t\t}", "\t\t}")}},
		{"a hidden else if", []nestedFixtureOption{
			replace("\t\t} else {", "\t\t} else if items[pivot] < needle {"),
		}},
		{"a second statement in the else", []nestedFixtureOption{
			replace("left = pivot + 1", "left = pivot + 1\n\t\t\tneedle++"),
		}},
		{"another stride", []nestedFixtureOption{replace("left = pivot + 1", "left = pivot + 2")}},
		{"a move without arithmetic", []nestedFixtureOption{replace("right = pivot - 1", "right = pivot")}},
		{"a branch moving the other endpoint", []nestedFixtureOption{
			replace("right = pivot - 1", "left = pivot - 1"),
		}},
		{"a nonshrinking update", []nestedFixtureOption{replace("right = pivot - 1", "right = right")}},
		{"an update that adds", []nestedFixtureOption{replace("right = pivot - 1", "right = pivot + 1")}},
		{"a second update in the first branch", []nestedFixtureOption{
			replace("right = pivot - 1", "right = pivot - 1\n\t\t\tneedle++"),
		}},
		{"the inner test without a store", []nestedFixtureOption{
			replace("\t\t\tif items[pivot] == needle {\n\t\t\t\tfound = pivot\n\t\t\t}\n\t\t\tright = pivot - 1",
				"\t\t\tright = pivot - 1"),
		}},
		{"an equality that returns instead of storing", []nestedFixtureOption{
			replace("\t\t\tif items[pivot] == needle {\n\t\t\t\tfound = pivot\n\t\t\t}",
				"\t\t\tif items[pivot] == needle {\n\t\t\t\treturn pivot\n\t\t\t}"),
		}},
		{"an else on the equality test", []nestedFixtureOption{
			replace("found = pivot\n\t\t\t}", "found = pivot\n\t\t\t} else {\n\t\t\t\tfound = right\n\t\t\t}"),
		}},
		{"equality with the wrong object", []nestedFixtureOption{
			replace("items[pivot] == needle", "items[pivot] == left"),
		}},
		{"equality at another index", []nestedFixtureOption{
			replace("items[pivot] == needle", "items[left] == needle"),
		}},
		{"another slice at both comparisons", []nestedFixtureOption{
			replace("package demo", "package demo\n\nvar other []int\n"),
			replace("items[pivot] >= needle", "other[pivot] >= needle"),
			replace("items[pivot] == needle", "other[pivot] == needle"),
		}},
		{"a store of another object", []nestedFixtureOption{replace("found = pivot", "found = right")}},
		{"a store into the target", []nestedFixtureOption{replace("found = pivot", "needle = pivot")}},
		{"another opening literal", []nestedFixtureOption{replace("left, right, found := 0,", "left, right, found := 1,")}},
		{"a different miss marker", []nestedFixtureOption{replace("len(items)-1, -1", "len(items)-1, 0")}},
		{"an open endpoint", []nestedFixtureOption{replace("len(items)-1", "len(items)")}},
		{"a cap instead of len", []nestedFixtureOption{replace("len(items)-1", "cap(items)-1")}},
		{"a length of another slice", []nestedFixtureOption{
			replace("package demo", "package demo\n\nvar other []int\n"),
			replace("len(items)-1", "len(other)-1"),
		}},
		{"the endpoints in three statements", []nestedFixtureOption{
			replace("left, right, found := 0, len(items)-1, -1", "left := 0\n\tright := len(items)-1\n\tfound := -1"),
		}},
		{"another closing return", []nestedFixtureOption{replace("\treturn found\n}", "\treturn found+1\n}")}},
		{"a statement after the loop", []nestedFixtureOption{
			replace("\treturn found\n}", "\tneedle++\n\treturn found\n}"),
		}},
		{"a trailing statement after the return", []nestedFixtureOption{
			replace("\treturn found\n}", "\treturn found\n\treturn found\n}"),
		}},
		{"a named result", []nestedFixtureOption{replace(") int {", ") (pos int) {")}},
		{"a third parameter", []nestedFixtureOption{replace("needle int) int", "needle int, extra int) int")}},
		{"a named slice type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype ints []int\n"),
			replace("items []int", "items ints"),
		}},
		{"a method", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype demo struct{}\n"),
			replace("func Leftmost(", "func (box demo) Leftmost("),
		}},
		{"a generic declaration", []nestedFixtureOption{replace("func Leftmost(", "func Leftmost[T any](")}},
		{"the search in a closure", []nestedFixtureOption{
			replace("func Leftmost(items []int, needle int) int {", "var leftmost = func(items []int, needle int) int {"),
			replace("\treturn found\n}", "\treturn found\n}\n\nvar _ = leftmost\n"),
		}},
		// A package-level len shadows the predeclared one, so the guard no longer
		// reads the built-in and the shape is refused.
		{"a shadowed package len", []nestedFixtureOption{
			replace("package demo", "package demo\n\nfunc len(items []int) int { return 0 }\n"),
		}},
		// The midpoint shadows the target parameter by the same name, so every
		// reference below the loop denotes the local and not the parameter. The
		// binding checks compare objects, not names, and refuse the shape.
		{"a midpoint that shadows the target", []nestedFixtureOption{
			replace("pivot := left + (right-left)/2", "needle := left + (right-left)/2"),
			replace("items[pivot] >= needle", "items[needle] >= needle"),
			replace("items[pivot] == needle", "items[needle] == needle"),
			replace("found = pivot", "found = needle"),
			replace("right = pivot - 1", "right = needle - 1"),
			replace("left = pivot + 1", "left = needle + 1"),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkRefusesSource(t, firstOccurrenceFixture(testCase.options...))
		})
	}
}

func TestFirstOccurrenceRefusesIllTypedEvidence(t *testing.T) {
	src := firstOccurrenceFixture(replace("needle int", "items int"))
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

// lastOccurrenceFixture is the canonical last-occurrence search: the
// first-occurrence fixture's comparison turned to at-most, with the two
// endpoint updates mirrored so the saved match moves right.
func lastOccurrenceFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Rightmost(items []int, needle int) int {
	left, right, found := 0, len(items)-1, -1
	for left <= right {
		pivot := left + (right-left)/2
		if items[pivot] <= needle {
			if items[pivot] == needle {
				found = pivot
			}
			left = pivot + 1
		} else {
			right = pivot - 1
		}
	}
	return found
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

func TestLastOccurrenceTime(t *testing.T) {
	for _, tc := range []struct{ src, parameter, symbol string }{
		{lastOccurrenceFixture(), "items", "n"},
		{firstOccurrencePartialNames.Replace(lastOccurrenceFixture()), "m", "n"},
		{firstOccurrenceCollisionNames.Replace(lastOccurrenceFixture()), "n", "S"},
	} {
		t.Run(tc.symbol+"/"+tc.parameter, func(t *testing.T) {
			checkOccurrenceSearch(t, tc.src, tc.parameter, tc.symbol, "last", "first")
		})
	}
}

// TestOccurrenceSearchesAcceptTheMirroredGuard covers the closed-interval guard
// written the other way around in both occurrence searches.
//
// Reasoning: the guard proves the closed interval nonempty over the same two
// endpoint objects, so right >= left states the same fact as left <= right with
// the operands and the operator mirrored. Each search must therefore report the
// same conditional logarithmic bound in both scopes and the same evidence, with
// the direction still named only by the search that was proved. The controls
// keep the acceptance tight: a wrong direction, an exclusive operator and a
// foreign object each stay refused, and every control stays well typed.
func TestOccurrenceSearchesAcceptTheMirroredGuard(t *testing.T) {
	mirror := replace("for left <= right {", "for right >= left {")
	t.Run("the first occurrence", func(t *testing.T) {
		checkOccurrenceSearch(t, firstOccurrenceFixture(mirror), "items", "n", "first", "last")
	})
	t.Run("the last occurrence", func(t *testing.T) {
		checkOccurrenceSearch(t, lastOccurrenceFixture(mirror), "items", "n", "last", "first")
	})
	controls := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"a reversed inclusive guard", []nestedFixtureOption{replace("for left <= right {", "for left >= right {")}},
		{"an exclusive mirrored guard", []nestedFixtureOption{replace("for left <= right {", "for right > left {")}},
		{"a mirrored guard over a foreign low", []nestedFixtureOption{replace("for left <= right {", "for right >= needle {")}},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			checkRefusesSource(t, firstOccurrenceFixture(control.options...))
		})
	}
}

// TestLastOccurrenceRefusesNeighbouringShapes keeps the near-misses the
// mirrored acceptance could have admitted. The shared guards keep their
// coverage in the first-occurrence refusals, which check the same objects
// under the at-least comparison.
func TestLastOccurrenceRefusesNeighbouringShapes(t *testing.T) {
	testCases := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"the comparison of a first occurrence", []nestedFixtureOption{
			replace("items[pivot] <= needle", "items[pivot] >= needle"),
		}},
		{"the updates of a first occurrence", []nestedFixtureOption{
			replace("\t\t\tleft = pivot + 1\n\t\t} else {\n\t\t\tright = pivot - 1",
				"\t\t\tright = pivot - 1\n\t\t} else {\n\t\t\tleft = pivot + 1"),
		}},
		{"a missed equality store", []nestedFixtureOption{
			replace("\t\t\tif items[pivot] == needle {\n\t\t\t\tfound = pivot\n\t\t\t}\n\t\t\tleft = pivot + 1",
				"\t\t\tleft = pivot + 1"),
		}},
		{"an equality at another index", []nestedFixtureOption{
			replace("items[pivot] == needle", "items[left] == needle"),
		}},
		{"an element of another index", []nestedFixtureOption{
			replace("items[pivot] <= needle", "items[right] <= needle"),
		}},
		{"the overflow-prone midpoint", []nestedFixtureOption{
			replace("(right-left)/2", "(left+right)/2"),
		}},
		{"a nonshrinking update", []nestedFixtureOption{replace("left = pivot + 1", "left = left")}},
		{"another closing return", []nestedFixtureOption{replace("\treturn found\n}", "\treturn found+1\n}")}},
		// The midpoint shadows the target parameter by the same name, so every
		// reference below the loop denotes the local and not the parameter. The
		// binding checks compare objects, not names, and refuse the shape.
		{"a midpoint that shadows the target", []nestedFixtureOption{
			replace("pivot := left + (right-left)/2", "needle := left + (right-left)/2"),
			replace("items[pivot] <= needle", "items[needle] <= needle"),
			replace("items[pivot] == needle", "items[needle] == needle"),
			replace("found = pivot", "found = needle"),
			replace("left = pivot + 1", "left = needle + 1"),
			replace("right = pivot - 1", "right = needle - 1"),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkRefusesSource(t, lastOccurrenceFixture(testCase.options...))
		})
	}
}
