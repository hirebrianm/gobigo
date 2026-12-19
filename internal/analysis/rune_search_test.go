package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// runeFixture is the canonical first-match rune range scan, with each case's substitutions
// applied in order.
func runeFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Locate(text string, key rune) int {
	for pos, current := range text {
		if current == key {
			return pos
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

func TestRuneSearchCases(t *testing.T) {
	for _, tc := range []struct{ src, param, symbol string }{
		{runeFixture(), "text", "n"},
		{strings.ReplaceAll(runeFixture(), "text", "n"), "n", "m"},
		{strings.ReplaceAll(runeFixture(), "current", "n"), "text", "m"},
		{strings.NewReplacer("text", "n", "key", "m", "current", "N", "for pos,", "for M,", "return pos", "return M").Replace(runeFixture()), "n", "k"},
	} {
		t.Run(tc.symbol, func(t *testing.T) {
			size := analysis.Dimension{Name: tc.param, Symbol: tc.symbol, Definition: tc.symbol + " = len(" + tc.param + ") in bytes"}
			checkRangeSearch(t, tc.src, analysis.SearchRuneRange, size)
		})
	}
	t.Run("key on the left", func(t *testing.T) {
		size := analysis.Dimension{Name: "text", Symbol: "n", Definition: "n = len(text) in bytes"}
		swapped, _ := checkKeyFirst(t, runeFixture(), "current", "key")
		checkRangeSearch(t, swapped, analysis.SearchRuneRange, size)
	})
	// The shared explanation must still identify a string as the input.
	t.Run("best reason", func(t *testing.T) {
		src := runeFixture()
		report, _ := analyzeSource(t, src)
		cases := resultAt(t, report, src, "func ").Cases()
		if cases == nil {
			t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
		}
		if reason := cases.Best.Reason; !strings.Contains(reason, "empty string") ||
			strings.Contains(reason, "empty slice") {
			t.Errorf("the best reason does not name an empty string:\n%s", reason)
		}
	})
}

func TestRuneSearchGate(t *testing.T) {
	src := runeFixture()
	report, _ := analyzeSource(t, src)
	pair := resultAt(t, report, src, "func ").Cases()
	if pair == nil || pair.Strategy != analysis.SearchRuneRange {
		t.Fatal("missing rune cases")
	}
	forged := *pair
	forged.Size.Definition = strings.TrimSuffix(forged.Size.Definition, " in bytes")
	if forged.Valid() {
		t.Error("accepted a rune search without byte units")
	}
}

func TestRuneSearchRefusesNeighbouringShapes(t *testing.T) {
	testCases := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"another string", []nestedFixtureOption{replace("package demo", "package demo\nvar s string"), replace("range text", "range s")}},
		{"another key", []nestedFixtureOption{
			replace("package demo", "package demo\nvar other rune"),
			replace("current == key", "current == other"),
		}},
		{"another value", []nestedFixtureOption{replace("package demo", "package demo\nvar x rune"), replace("pos, current :=", "pos, _ :="), replace("current == key", "x == key")}},
		{"another sentinel", []nestedFixtureOption{replace("return -1", "return 0")}},
		{"assignment", []nestedFixtureOption{
			replace("package demo", "package demo\nvar pos int\nvar current rune"),
			replace("pos, current :=", "pos, current ="),
		}},
		{"another operator", []nestedFixtureOption{replace("current == key", "current != key")}},
		{"a reversed not equal", []nestedFixtureOption{replace("current == key", "key != current")}},
		{"a reversed transformed operand", []nestedFixtureOption{replace("current == key", "key == rune(current)")}},
		{"an if initializer", []nestedFixtureOption{
			replace("if current == key {", "if v := current; v == key {"),
		}},
		{"an else branch", []nestedFixtureOption{
			replace("\t\t\treturn pos\n\t\t}", "\t\t\treturn pos\n\t\t} else {\n\t\t\t_ = key\n\t\t}"),
		}},
		{"a statement inside the loop", []nestedFixtureOption{
			replace("\t\tif current == key {", "\t\t_ = key\n\t\tif current == key {"),
		}},
		{"a byte index-only range", []nestedFixtureOption{
			replace("for pos, current := range text {", "for pos := range text {"),
			replace("if current == key {", "if rune(text[pos]) == key {"),
		}},
		{"a position shadowing a parameter", []nestedFixtureOption{
			replace("text string", "pos string"),
			replace("range text", "range pos"),
		}},
		{"a wrong returned index", []nestedFixtureOption{replace("return pos", "return pos + 1")}},
		{"a named string type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype textStr string\n"),
			replace("text string", "text textStr"),
		}},
		{"a named rune type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype char rune\n"),
			replace("key rune", "key char"),
			replace("current == key", "current == rune(key)"),
		}},
		{"an explicit int32 key", []nestedFixtureOption{
			replace("key rune", "key int32"),
		}},
		{"a local rune alias", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype rune = int32\n"),
		}},
		{"a shadowed string", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype string = []rune\n"),
		}},
		{"a string alias", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype Text = string\n"), replace("text string", "text Text"),
		}},
		{"a method", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype demo struct{}\n"),
			replace("func Locate(", "func (box demo) Locate("),
		}},
		{"a generic declaration", []nestedFixtureOption{replace("func Locate(", "func Locate[T any](")}},
		{"a scan in a closure", []nestedFixtureOption{
			replace("func Locate(text string, key rune) int {", "var scan = func(text string, key rune) int {"),
			replace("\treturn -1\n}", "\treturn -1\n}\n\nvar _ = scan\n"),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			src := runeFixture(testCase.options...)
			checkNoSearch(t, src)
		})
	}
}
