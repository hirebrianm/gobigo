package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The anchors the scan fixtures are read by. Each names one construct an expectation is
// about, so no expectation carries a hard-coded position.
const (
	scanLoop    = "for i := 0; i < len(values); i++ {"
	scanGuard   = "if values[i] == target {"
	scanClosing = "\treturn -1\n}"
)

// scanLenPrecondition is the one precondition both cases share.
const scanLenPrecondition = "the predeclared len is not shadowed by a declaration in another file of the " +
	"same package, which this analysis cannot read"

// scanFixture is the canonical first-match scan, with each case's substitutions applied
// in order.
func scanFixture(options ...nestedFixtureOption) string {
	src := `package demo

func FirstIndex(values []int, target int) int {
	for i := 0; i < len(values); i++ {
		if values[i] == target {
			return i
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

// TestFirstIndexScanStatesItsTwoCases covers the positive half.
//
// Reasoning: the scan stops at the first match, so its cost is two facts and not one. A
// match at the front costs the fixed setup and one comparison, a match at the last
// position or none costs that setup and one comparison per element, and an empty slice
// performs the one guard that fails and no comparison at all. Each case is a tight bound
// of one case and conditional on the built-in len, and neither is the cost of the
// declaration, so the declaration's own single time stays unknown beside them.
func TestFirstIndexScanStatesItsTwoCases(t *testing.T) {
	src := scanFixture()
	report, _ := analyzeSource(t, src)

	result := resultAt(t, report, src, "func FirstIndex(")
	cases := result.Search
	if cases == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}
	if !cases.Valid() {
		t.Errorf("the record the rules produced fails the gate it is required to pass")
	}
	if result.Time.Supported() {
		t.Errorf("the declaration claims a single time of %s", result.Time.Expression)
	}
	for _, want := range []string{"two separate conditional cases", "one tight bound"} {
		if !strings.Contains(result.Reason, want) {
			t.Errorf("the reason %q does not point at %q", result.Reason, want)
		}
	}
	// The reason is reported beside a bound that renders as unknown, so a figure in it
	// would read as a bound of the declaration when each belongs to one case of it.
	if strings.Contains(result.Reason, "Θ") {
		t.Errorf("the reason states a figure:\n%s", result.Reason)
	}

	if cases.Scope != "per invocation of this declaration" {
		t.Errorf("scope = %q", cases.Scope)
	}
	if got := cases.Size; got != (analysis.Dimension{
		Name: "values", Symbol: "n", Definition: "n = len(values)",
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
		{"worst", "1 + n", analysis.GrowthLinear},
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

	// Each of the situations the two cases divide the input into is named by one of
	// them, which is what keeps the pair from reading as a single number. The empty
	// input belongs to the best case, because it performs no comparison at all, and
	// the late and absent matches belong to the worst.
	best := cases.Best.Reason + strings.Join(cases.Best.Evidence, " ")
	worst := cases.Worst.Reason + strings.Join(cases.Worst.Evidence, " ")
	for _, text := range []struct{ stated, wanted string }{
		{best, "a match at the front"}, {best, "tight"}, {best, "empty slice"},
		{worst, "last position"}, {worst, "absent"}, {worst, "tight"}, {worst, "empty slice"},
	} {
		if !strings.Contains(text.stated, text.wanted) {
			t.Errorf("the cases never state %q:\n%s", text.wanted, text.stated)
		}
	}
}

// TestFirstIndexScanSeparatesTheTwoWorstPaths covers the two paths the one worst bound
// covers.
//
// Reasoning: a target at the last position and an absent target both compare every element
// once, which is why one bound covers both, but they part after the comparisons. A last
// match succeeds on the final comparison and returns its index from inside the loop, so it
// never fails the guard and never reaches the closing return; only an absent target fails
// all of them, fails the guard once more, and returns minus one. A clause that lumped the
// two together would claim the closing return runs on both paths.
func TestFirstIndexScanSeparatesTheTwoWorstPaths(t *testing.T) {
	src := scanFixture()
	report, _ := analyzeSource(t, src)
	cases := resultAt(t, report, src, "func FirstIndex(").Search
	if cases == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}
	worst := strings.Join(cases.Worst.Evidence, " ")
	for _, want := range []string{
		"a first match at the last position returns its index from inside the loop",
		"only an absent target reaches the failed guard and returns -1",
		"both paths compare all n elements",
	} {
		if !strings.Contains(worst, want) {
			t.Errorf("the worst evidence never states %q:\n%s", want, worst)
		}
	}
}

// TestFirstIndexScanStatesCasesOnTheDeclarationAlone covers where the record may sit.
//
// Reasoning: the two cases are facts about one invocation of one declaration. Every
// statement and expression inside the body is a separate target with its own per
// execution result, and none of them is the scan, so none of them may carry a case.
func TestFirstIndexScanStatesCasesOnTheDeclarationAlone(t *testing.T) {
	src := scanFixture()
	report, _ := analyzeSource(t, src)

	var carriers int
	for _, result := range report.Results {
		if result.Search == nil {
			continue
		}
		carriers++
		if result.Kind != analysis.TargetFunction || result.Name != "FirstIndex" {
			t.Errorf("a %s target carries the cases", result.Kind)
		}
	}
	if carriers != 1 {
		t.Errorf("%d results carry the cases, want exactly the declaration", carriers)
	}
	for _, anchor := range []string{scanLoop, scanGuard, "return i", "return -1"} {
		if result := resultAt(t, report, src, anchor); result.Search != nil {
			t.Errorf("%q carries the cases", anchor)
		}
	}
}

// TestFirstIndexScanRenamesFreely covers the names the declaration may use.
//
// Reasoning: every reference is matched by the checker's object identity, so the slice,
// the target and the index cannot be confused with one another however the source names
// them, and the size is stated in the source's own parameter name.
//
// The symbol the size is stated in yields to every name the source already spends on one
// of those three objects, so a definition never gives a letter the source reads as a
// parameter or as the index a second meaning.
func TestFirstIndexScanRenamesFreely(t *testing.T) {
	const renamed = `package demo

func FindFirst(xs []int, wanted int) int {
	for position := 0; position < len(xs); position++ {
		if xs[position] == wanted {
			return position
		}
	}
	return -1
}
`
	const ownsN = `package demo

func FirstIndex(n []int, target int) int {
	for i := 0; i < len(n); i++ {
		if n[i] == target {
			return i
		}
	}
	return -1
}
`
	// The target is named m, so a size stated in m would define a letter the source
	// spends on an int as the length of a slice.
	const targetOwnsM = `package demo

func FirstIndex(n []int, m int) int {
	for i := 0; i < len(n); i++ {
		if n[i] == m {
			return i
		}
	}
	return -1
}
`
	// The index is named n, which the loop's own scope allows to shadow the parameter,
	// so a size stated in n would define the index as a length.
	const indexOwnsN = `package demo

func FirstIndex(values []int, target int) int {
	for n := 0; n < len(values); n++ {
		if values[n] == target {
			return n
		}
	}
	return -1
}
`
	testCases := []struct{ name, source, parameter, size string }{
		{"renamed", renamed, "xs", "n"},
		{"parameter owns n", ownsN, "n", "m"},
		{"target owns m", targetOwnsM, "n", "N"},
		{"index owns n", indexOwnsN, "values", "m"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.source)
			cases := resultAt(t, report, testCase.source, "func ").Search
			if cases == nil || !cases.Valid() {
				t.Fatalf("no valid cases for the renamed declaration:\n%s", dumpResults(report))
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

// TestFirstIndexScanRefusesNeighbouringShapes covers what does not qualify.
//
// Reasoning: each case differs from the accepted shape in exactly the construct it names
// and is otherwise legal Go, so a refusal cannot rest on an unrelated guard. A second
// comparison operator, a different guard bound, a different stride, a descending index,
// a reversed comparison, a comparison against something other than the target parameter,
// a return of something other than the index, an extra branch, an extra statement, a
// different signature, a receiver, a generic parameter, a closure, and a type the source
// does not spell plainly are each a different shape, and none of them is the scan whose
// two cases this rule states.
func TestFirstIndexScanRefusesNeighbouringShapes(t *testing.T) {
	testCases := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"not equal", []nestedFixtureOption{replace("==", "!=")}},
		{"another guard bound", []nestedFixtureOption{replace("len(values);", "len(values)-1;")}},
		{"another stride", []nestedFixtureOption{replace("i++ {", "i += 2 {")}},
		{"a descending index", []nestedFixtureOption{
			replace("i := 0; i < len(values); i++", "i := len(values) - 1; i >= 0; i--"),
		}},
		{"reversed comparison", []nestedFixtureOption{replace("values[i] == target", "target == values[i]")}},
		{"another value compared", []nestedFixtureOption{replace("== target {", "== len(values) {")}},
		{"another index compared", []nestedFixtureOption{replace("values[i] ==", "values[0] ==")}},
		{"returning the target", []nestedFixtureOption{replace("\t\t\treturn i", "\t\t\treturn target")}},
		{"positive one", []nestedFixtureOption{replace(scanClosing, "\treturn +1\n}")}},
		{"negative two", []nestedFixtureOption{replace(scanClosing, "\treturn -2\n}")}},
		{"another condition operator", []nestedFixtureOption{replace("values[i] == target", "values[i] != target")}},
		{"a statement after the scan", []nestedFixtureOption{replace(scanClosing, "\treturn -1\n\treturn 0\n}")}},
		{"another closing return", []nestedFixtureOption{replace(scanClosing, "\treturn 0\n}")}},
		{"an else branch", []nestedFixtureOption{
			replace("\t\t}\n\t}", "\t\t} else {\n\t\t\t_ = target\n\t\t}\n\t}"),
		}},
		{"initializer changes target", []nestedFixtureOption{
			replace(scanGuard, "if target++; values[i] == target {"),
		}},
		{"an if initializer", []nestedFixtureOption{
			replace("if values[i] == target {", "if found := values[i]; found == target {"),
		}},
		{"a statement inside the loop", []nestedFixtureOption{replace(scanLoop, scanLoop+"\n\t\t_ = target")}},
		{"a statement before the loop", []nestedFixtureOption{replace(scanLoop, "_ = target\n\t"+scanLoop)}},
		{"a statement inside the if", []nestedFixtureOption{
			replace("\t\t\treturn i", "\t\t\treturn i\n\t\t\t_ = target"),
		}},
		{"a named result", []nestedFixtureOption{replace(") int {", ") (found int) {")}},
		{"a third parameter", []nestedFixtureOption{replace("target int) int", "target int, extra int) int")}},
		{"two names in one field", []nestedFixtureOption{replace("target int) int", "target, other int) int")}},
		{"a named slice type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype ints []int\n"),
			replace("values []int", "values ints"),
		}},
		{"a slice alias", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype ints = []int\n"),
			replace("values []int", "values ints"),
		}},
		{"a named element type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype count int\n"),
			replace("values []int", "values []count"),
			replace("target int) int", "target count) int"),
		}},
		{"an array parameter", []nestedFixtureOption{replace("values []int", "values [4]int")}},
		{"a method", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype demo struct{}\n"),
			replace("func FirstIndex(", "func (box demo) FirstIndex("),
		}},
		{"a generic declaration", []nestedFixtureOption{replace("func FirstIndex(", "func FirstIndex[T any](")}},
		{"a scan in a closure", []nestedFixtureOption{
			replace("func FirstIndex(values []int, target int) int {",
				"var scan = func(values []int, target int) int {"),
			replace(scanClosing, scanClosing+"\n\nvar _ = scan\n"),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			src := scanFixture(testCase.options...)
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

// TestFirstIndexScanRefusesMissingEvidence covers the type evidence the cases rest on.
//
// Reasoning: a problem the checker reported inside the declaration can leave the evidence
// for its own signature partly missing, so that declaration states no cases there, while
// a problem in a sibling declaration is outside that evidence and withdraws nothing.
func TestFirstIndexScanRefusesMissingEvidence(t *testing.T) {
	t.Run("redeclared parameter", func(t *testing.T) {
		src := scanFixture(replace("target int", "values int"))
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
		src := scanFixture(replace(scanClosing, scanClosing+"\n\nvar broken = undefinedName\n"))
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("the fixture was expected not to type check:\n%v", report.TypeErrors)
		}
		if cases := resultAt(t, report, src, "func FirstIndex(").Search; cases == nil || !cases.Valid() {
			t.Errorf("a problem in another declaration withdrew the cases of this one")
		}
	})
}

// TestSearchCasesGateRefusesAnIncompleteRecord covers the gate every consumer reads.
//
// Reasoning: the record is a claim, so a consumer refuses one whose halves disagree rather
// than rendering whatever it holds. Each case below breaks exactly one field of an
// otherwise sound record, and each of them is refused, including the two that would make
// one case stand for the other.
func TestSearchCasesGateRefusesAnIncompleteRecord(t *testing.T) {
	// A sound record is read out of the analysis rather than written by hand, so the
	// gate is tested against the shape the rules actually produce.
	src := scanFixture()
	report, _ := analyzeSource(t, src)
	sound := *resultAt(t, report, src, "func FirstIndex(").Search
	if !sound.Valid() {
		t.Fatalf("the record the rules produced fails the gate")
	}

	testCases := []struct {
		name  string
		flake func(*analysis.SearchCases)
	}{
		{"no scope", func(f *analysis.SearchCases) { f.Scope = " " }},
		{"another scope", func(f *analysis.SearchCases) { f.Scope = "per execution" }},
		{"no size symbol", func(f *analysis.SearchCases) { f.Size.Symbol = "" }},
		{"a size that names no parameter", func(f *analysis.SearchCases) {
			f.Size.Name, f.Size.Definition = "_", "_ = len(_)"
		}},
		{"a definition that does not tie the symbol", func(f *analysis.SearchCases) {
			f.Size.Definition = "m = len(values)"
		}},
		{"no certainty", func(f *analysis.SearchCases) { f.Certainty = analysis.CertaintyEstablished }},
		{"no assumption", func(f *analysis.SearchCases) { f.Assumptions = nil }},
		{"a second assumption", func(f *analysis.SearchCases) {
			f.Assumptions = append(f.Assumptions, scanLenPrecondition)
		}},
		{"a different precondition", func(f *analysis.SearchCases) {
			f.Assumptions = []string{"the allocation succeeds"}
		}},
		{"an unlabelled case", func(f *analysis.SearchCases) { f.Best.Case = "first" }},
		{"a case with no relation", func(f *analysis.SearchCases) { f.Best.Kind = analysis.Unknown }},
		{"a case with no growth class", func(f *analysis.SearchCases) { f.Worst.Growth = analysis.GrowthNone }},
		{"a case whose expression disagrees with its class", func(f *analysis.SearchCases) {
			f.Worst.Expression = "n"
		}},
		{"a best case that is not constant", func(f *analysis.SearchCases) {
			f.Best.Growth, f.Best.Expression = analysis.GrowthLinear, "1 + n"
		}},
		{"two cases that state the same bound", func(f *analysis.SearchCases) {
			f.Worst.Expression = f.Best.Expression
		}},
		{"a case with no evidence", func(f *analysis.SearchCases) { f.Worst.Evidence = nil }},
		{"a case with a blank evidence clause", func(f *analysis.SearchCases) {
			f.Worst.Evidence = []string{" "}
		}},
		{"a case with no explanation", func(f *analysis.SearchCases) { f.Best.Reason = "  " }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			broken := sound
			testCase.flake(&broken)
			if broken.Valid() {
				t.Errorf("the gate accepted the broken record")
			}
		})
	}
}

// TestSearchCasesSelectionIsTheOneGate covers the selection every consumer reads.
//
// Reasoning: the record is attached to a result, and a result may also carry a bound. The
// selection refuses a record that is absent, held by a target that is not a named function
// declaration, refused by the gate above, or contradicted by a supported single time,
// because two conditional cases and one supported bound are two answers to one question.
// Every consumer reads this selection, so none of them can render what another refuses.
func TestSearchCasesSelectionIsTheOneGate(t *testing.T) {
	src := scanFixture()
	report, _ := analyzeSource(t, src)
	sound := resultAt(t, report, src, "func FirstIndex(")
	if got := sound.Cases(); got != sound.Search {
		t.Fatalf("the selection did not return the record the rules produced")
	}

	testCases := []struct {
		name     string
		conflict func(analysis.Result) analysis.Result
	}{
		{"no record", func(r analysis.Result) analysis.Result { r.Search = nil; return r }},
		{"a statement target", func(r analysis.Result) analysis.Result {
			r.Kind = analysis.TargetStatement
			return r
		}},
		{"an unnamed declaration", func(r analysis.Result) analysis.Result { r.Name = "  "; return r }},
		{"a supported time beside them", func(r analysis.Result) analysis.Result {
			r.Time = analysis.Bound{Kind: analysis.Theta, Growth: analysis.GrowthConstant,
				Expression: "1", Certainty: analysis.CertaintyEstablished,
				Evidence: []string{"a proved constant operation"}}
			return r
		}},
		{"a record the gate refuses", func(r analysis.Result) analysis.Result {
			r.Search = &analysis.SearchCases{Scope: sound.Search.Scope}
			return r
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := testCase.conflict(sound).Cases(); got != nil {
				t.Errorf("the selection rendered %+v", *got)
			}
		})
	}
}
