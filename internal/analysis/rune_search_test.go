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
			report, _ := analyzeSource(t, tc.src)
			result := resultAt(t, report, tc.src, "func Locate(")
			pair := result.Cases()
			if report.IllTyped || pair == nil || pair != result.Search || result.Time.Supported() ||
				pair.Strategy != analysis.SearchRuneRange || pair.Certainty != analysis.CertaintyEstablished ||
				len(pair.Assumptions) != 0 || strings.Contains(result.Reason, "Θ") {
				t.Fatalf("unexpected result:\n%s", dumpResults(report))
			}
			size := analysis.Dimension{Name: tc.param, Symbol: tc.symbol, Definition: tc.symbol + " = len(" + tc.param + ") in bytes"}
			if pair.Size != size || pair.Best.Expression != "1" || pair.Best.Growth != analysis.GrowthConstant ||
				pair.Worst.Expression != "1 + "+tc.symbol || pair.Worst.Growth != analysis.GrowthLinear {
				t.Errorf("unexpected cases: %+v", pair)
			}
			worst := strings.Join(pair.Worst.Evidence, " ")
			if !strings.Contains(worst, "1 to "+tc.symbol) || !strings.Contains(worst, "early match") ||
				!strings.Contains(worst, "absent") || strings.Contains(worst, "runs exactly") ||
				!strings.Contains(worst, "byte offset") || !strings.Contains(worst, "invalid UTF-8") ||
				!strings.Contains(worst, "ceil("+tc.symbol+"/4)") || strings.Contains(worst, "all "+tc.symbol+" byte steps") ||
				strings.Contains(worst+strings.Join(pair.Best.Evidence, " "), "len(") {
				t.Errorf("unexpected rune evidence: %s", worst)
			}
			for _, child := range report.Results {
				if child.Target != result.Target && child.Search != nil {
					t.Errorf("cases leaked to %s", child.Kind)
				}
			}
		})
	}
}

func TestRuneSearchGate(t *testing.T) {
	src := runeFixture()
	report, _ := analyzeSource(t, src)
	pair := resultAt(t, report, src, "func ").Cases()
	if pair == nil {
		t.Fatalf("missing cases:\n%s", dumpResults(report))
	}
	if pair.Strategy != analysis.SearchRuneRange {
		t.Fatalf("expected SearchRuneRange strategy, got %v", pair.Strategy)
	}
	for name, change := range map[string]func(*analysis.SearchCases){
		"conditional":      func(f *analysis.SearchCases) { f.Certainty = analysis.CertaintyConditional },
		"assumption":       func(f *analysis.SearchCases) { f.Assumptions = []string{scanLenPrecondition} },
		"strategy":         func(f *analysis.SearchCases) { f.Strategy = analysis.SearchRange },
		"worst":            func(f *analysis.SearchCases) { f.Worst.Growth = analysis.GrowthLogarithmic },
		"best":             func(f *analysis.SearchCases) { f.Best.Expression = "1 + n" },
		"equal":            func(f *analysis.SearchCases) { f.Worst.Expression = f.Best.Expression },
		"double-unit":      func(f *analysis.SearchCases) { f.Size.Definition += " in bytes" },
		"mismatched-input": func(f *analysis.SearchCases) { f.Size.Name = "bad" },
		"no-bytes":         func(f *analysis.SearchCases) { f.Size.Definition = strings.TrimSuffix(f.Size.Definition, " in bytes") },
	} {
		forged := *pair
		change(&forged)
		if forged.Valid() {
			t.Errorf("accepted forged %s", name)
		}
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
		{"reversed comparison", []nestedFixtureOption{replace("current == key", "key == current")}},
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
