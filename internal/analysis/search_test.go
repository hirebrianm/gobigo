package analysis_test

import (
	"reflect"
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

// scanNilPrecondition is the second one a guarded trim's nil exit adds.
const scanNilPrecondition = "the predeclared nil is not shadowed by a declaration in another file of the " +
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

// TestScanHeaderAcceptsBothStrictSpellings covers the indexed scan header's strict
// comparison in its two spellings, against the canonical control and the near misses
// beside them.
//
// Reasoning: `i < len(values)` and `len(values) > i` test the same strict upper bound,
// so both spellings prove the same two cases with the same size, len assumption and
// first-match work.
func TestScanHeaderAcceptsBothStrictSpellings(t *testing.T) {
	for _, testCase := range []struct {
		guard string
		want  bool
	}{
		{"for i := 0; i < len(values); i++ {", true},
		{"for i := 0; len(values) > i; i++ {", true},
		{"for i := 0; len(values) >= i; i++ {", false},
		{"for i := 0; i <= len(values); i++ {", false},
		{"for i := 0; len(values) < i; i++ {", false},
		{"for i := 0; i > len(values); i++ {", false},
	} {
		src := strings.Replace(scanFixture(), scanLoop, testCase.guard, 1)
		report, _ := analyzeSource(t, src)
		declaration := resultAt(t, report, src, "func FirstIndex(")
		if !testCase.want {
			if declaration.Search != nil || declaration.Time.Supported() {
				t.Errorf("%s admitted the scan: %s", testCase.guard, describeBound(declaration))
			}
			continue
		}
		cases := declaration.Search
		if cases == nil {
			t.Fatalf("%s: the declaration carries no cases:\n%s", testCase.guard, dumpResults(report))
		}
		if cases.Size.Symbol != "n" || cases.Certainty != analysis.CertaintyConditional ||
			len(cases.Assumptions) != 1 || cases.Assumptions[0] != scanLenPrecondition {
			t.Errorf("%s: size = %+v, certainty = %v, assumptions = %v",
				testCase.guard, cases.Size, cases.Certainty, cases.Assumptions)
		}
		if cases.Best.Expression != "1" || cases.Worst.Expression != "1 + n" {
			t.Errorf("%s: cases = %q and %q, want 1 and 1 + n",
				testCase.guard, cases.Best.Expression, cases.Worst.Expression)
		}
		// The first-match work stays with the reversed header, over the same size.
		work := resultAt(t, report, src, testCase.guard).FirstMatchWork()
		if work == nil {
			t.Fatalf("%s: the loop carries no statement counts:\n%s", testCase.guard, dumpResults(report))
		}
		if work.Size != cases.Size {
			t.Errorf("%s: counts state %+v, want the pair's %+v", testCase.guard, work.Size, cases.Size)
		}
	}

	// The reversed header rests on the same built-in len, so a shadowed len refuses it too.
	src := strings.Replace(
		scanFixture(replace("package demo", "package demo\n\nfunc len(values []int) int { return 0 }")),
		scanLoop, "for i := 0; len(values) > i; i++ {", 1)
	report, _ := analyzeSource(t, src)
	declaration := resultAt(t, report, src, "func FirstIndex(")
	if declaration.Search != nil || declaration.Time.Supported() {
		t.Errorf("the shadowed len admitted the reversed guard: %s", describeBound(declaration))
	}
}

// TestScanHeaderAcceptsOneStepPostSpellings covers the indexed scan header's post
// statement in the three other spellings of one step, and the refusals beside them.
//
// Reasoning: `i += 1`, `i = i + 1` and `i = 1 + i` each write the very index the header
// declares fresh from zero and advance it by exactly one, so the scan proves the same two
// cases and records the same statement counts over its loop as `i++` does. A stride of two
// whether spelled compoundly or as a sum, and a post over another object, are each a
// different post statement and none of them advances that index by one.
func TestScanHeaderAcceptsOneStepPostSpellings(t *testing.T) {
	for _, post := range []string{"i += 1", "i = i + 1", "i = 1 + i"} {
		header := "for i := 0; i < len(values); " + post + " {"
		src := strings.Replace(scanFixture(), scanLoop, header, 1)
		report, _ := analyzeSource(t, src)
		declaration := resultAt(t, report, src, "func FirstIndex(")
		cases := declaration.Search
		if cases == nil || cases.Best.Expression != "1" || cases.Worst.Expression != "1 + n" {
			t.Fatalf("%s admitted no scan: %s", post, describeBound(declaration))
		}
		work := resultAt(t, report, src, header).FirstMatchWork()
		if work == nil {
			t.Fatalf("%s: the loop carries no statement counts:\n%s", post, dumpResults(report))
		}
		if work.Iterations != "0 if n = 0, otherwise 1 to n" || work.Evaluations != "1 to n + 1" {
			t.Errorf("%s: counts = %q and %q, want the canonical scan's", post, work.Iterations,
				work.Evaluations)
		}
	}

	for _, testCase := range []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"a compound stride", []nestedFixtureOption{replace("i++ {", "i += 2 {")}},
		{"a sum stride", []nestedFixtureOption{replace("i++ {", "i = i + 2 {")}},
		{"another object", []nestedFixtureOption{
			replace("package demo", "package demo\n\nvar other int"), replace("i++ {", "other++ {"),
		}},
	} {
		src := scanFixture(testCase.options...)
		report, _ := analyzeSource(t, src)
		declaration := resultAt(t, report, src, "func FirstIndex(")
		if declaration.Search != nil || declaration.Time.Supported() {
			t.Errorf("%s admitted the scan: %s", testCase.name, describeBound(declaration))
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
// an equality that no longer tests the element the index reads, a comparison against
// something other than the target parameter, a return of something other than the index,
// an extra branch, an extra statement, a different signature, a receiver, a generic
// parameter, a closure, and a type the source does not spell plainly are each a
// different shape, and none of them is the scan whose two cases this rule states.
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
		{"a reversed not equal", []nestedFixtureOption{
			replace("values[i] == target", "target != values[i]"),
		}},
		{"a reversed key compared with itself", []nestedFixtureOption{
			replace("values[i] == target", "target == target"),
		}},
		{"a reversed comparison at another index", []nestedFixtureOption{
			replace("values[i] == target", "target == values[0]"),
		}},
		{"a reversed comparison against a call", []nestedFixtureOption{
			replace("values[i] == target", "target == len(values)"),
		}},
		{"a reversed comparison over another slice", []nestedFixtureOption{
			replace("package demo", "package demo\nvar others []int"),
			replace("values[i] == target", "target == others[i]"),
		}},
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
	record := resultAt(t, report, src, "func FirstIndex(").Cases()
	if record == nil {
		t.Fatalf("the declaration carries no cases the gate would read:\n%s", dumpResults(report))
	}
	sound := *record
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
	if sound.Search == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}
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

// indexedScanSource builds one explicit indexed scan over the given parameter
// pair. The loop reads the parameter `name` and the key, and the result type and
// the two returns are the ones that shape requires.
func indexedScanSource(parameter, name, result, hit, miss string) string {
	return `package demo

func Find(` + parameter + `) ` + result + ` {
	for i := 0; i < len(` + name + `); i++ {
		if ` + name + `[i] == key {
			return ` + hit + `
		}
	}
	return ` + miss + `
}
`
}

// indexedByteSource builds one explicit indexed scan over (data []byte, key byte).
func indexedByteSource(result, hit, miss string) string {
	return indexedScanSource("data []byte, key byte", "data", result, hit, miss)
}

// indexedStringSource builds the same scan over (text string, key byte).
func indexedStringSource(result, hit, miss string) string {
	return indexedScanSource("text string, key byte", "text", result, hit, miss)
}

// indexedSkipSource builds the skip form of an explicit indexed scan over the
// given parameter pair and parameter name: the guard tests !=, a bare continue
// skips a mismatch and the match return hands the index back after the if.
func indexedSkipSource(t *testing.T, parameter, name string) string {
	t.Helper()
	src := indexedScanSource(parameter, name, "int", "i", "-1")
	skip := strings.Replace(src,
		"\t\tif "+name+"[i] == key {\n\t\t\treturn i\n\t\t}",
		"\t\tif "+name+"[i] != key {\n\t\t\tcontinue\n\t\t}\n\t\treturn i", 1)
	if skip == src {
		t.Fatalf("the equality form of %s did not match the skip fixture", name)
	}
	return skip
}

// intFlagFixture is the canonical indexed scan reporting membership instead
// of a position.
func intFlagFixture() string {
	return scanFixture(
		replace(") int {", ") bool {"),
		replace("\t\t\treturn i", "\t\t\treturn true"),
		replace(scanClosing, "\treturn false\n}"),
	)
}

// TestIndexedScanByteAndBoolForms covers the new positive combinations.
//
// Reasoning: the explicit loop also recognizes a []byte and a string against
// a byte key, and for all three signatures the match may hand back the
// predeclared true and the miss the predeclared false. The byte pair states
// its size in bytes and never claims rune semantics; the int pair keeps
// counting elements. Every form stays conditional on the built-in len, keeps
// the two separate cases, and claims no single time.
func TestIndexedScanByteAndBoolForms(t *testing.T) {
	testCases := []struct {
		name     string
		src      string
		strategy analysis.SearchStrategy
		size     analysis.Dimension
		byIndex  bool
		fromStr  bool
	}{
		{"byte slice, index", indexedByteSource("int", "i", "-1"),
			analysis.SearchByteScan,
			analysis.Dimension{Name: "data", Symbol: "n", Definition: "n = len(data) in bytes"}, true, false},
		{"byte slice, flag", indexedByteSource("bool", "true", "false"),
			analysis.SearchByteScan,
			analysis.Dimension{Name: "data", Symbol: "n", Definition: "n = len(data) in bytes"}, false, false},
		{"string, index", indexedStringSource("int", "i", "-1"),
			analysis.SearchByteScan,
			analysis.Dimension{Name: "text", Symbol: "n", Definition: "n = len(text) in bytes"}, true, true},
		{"string, flag", indexedStringSource("bool", "true", "false"),
			analysis.SearchByteScan,
			analysis.Dimension{Name: "text", Symbol: "n", Definition: "n = len(text) in bytes"}, false, true},
		{"int slice, flag", intFlagFixture(),
			analysis.SearchScan,
			analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}, false, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
			result := resultAt(t, report, testCase.src, "func ")
			cases := result.Cases()
			if cases == nil || !cases.Valid() {
				t.Fatalf("no valid cases:\n%s", dumpResults(report))
			}
			if result.Time.Supported() {
				t.Errorf("the declaration claims a single time of %s", result.Time.Expression)
			}
			if cases.Strategy != testCase.strategy || cases.Size != testCase.size {
				t.Errorf("strategy = %v, size = %+v, want %v and %+v",
					cases.Strategy, cases.Size, testCase.strategy, testCase.size)
			}
			if cases.Scope != "per invocation of this declaration" {
				t.Errorf("scope = %q", cases.Scope)
			}
			if cases.Certainty != analysis.CertaintyConditional || len(cases.Assumptions) != 1 ||
				cases.Assumptions[0] != scanLenPrecondition {
				t.Errorf("certainty = %v, assumptions = %v", cases.Certainty, cases.Assumptions)
			}
			if cases.Best.Kind != analysis.Theta || cases.Best.Growth != analysis.GrowthConstant ||
				cases.Best.Expression != "1" || cases.Worst.Kind != analysis.Theta ||
				cases.Worst.Growth != analysis.GrowthLinear || cases.Worst.Expression != "1 + n" {
				t.Errorf("cases = %+v and %+v", cases.Best, cases.Worst)
			}
			if strings.Contains(result.Reason, "Θ") ||
				!strings.Contains(result.Reason, "two separate conditional cases") {
				t.Errorf("the reason does not state two cases without a figure:\n%s", result.Reason)
			}

			best := strings.Join(cases.Best.Evidence, " ")
			worst := strings.Join(cases.Worst.Evidence, " ")
			// The hit and miss clauses name what the result shape hands back.
			if testCase.byIndex {
				for _, want := range []string{"returns its index", "returns -1"} {
					if !strings.Contains(worst, want) {
						t.Errorf("the worst evidence never states %q:\n%s", want, worst)
					}
				}
			} else {
				for _, want := range []string{"returns true", "returns false"} {
					if !strings.Contains(worst, want) {
						t.Errorf("the worst evidence never states %q:\n%s", want, worst)
					}
				}
			}
			for _, want := range []string{"last position", "absent", "without overflowing"} {
				if !strings.Contains(worst, want) {
					t.Errorf("the worst evidence never states %q:\n%s", want, worst)
				}
			}
			if testCase.strategy == analysis.SearchByteScan {
				// The size counts bytes and the guard clauses name an empty
				// input, and no clause may claim rune semantics for a byte
				// scan.
				for _, want := range []string{"byte", "empty input"} {
					if !strings.Contains(best+" "+worst, want) {
						t.Errorf("the evidence never states %q:\n%s %s", want, best, worst)
					}
				}
				if !strings.Contains(cases.Best.Reason, "empty input") {
					t.Errorf("the best reason states no empty input guard:\n%s", cases.Best.Reason)
				}
				if strings.Contains(best+" "+worst, "rune") {
					t.Errorf("the byte evidence claims rune semantics:\n%s %s", best, worst)
				}
				if testCase.fromStr {
					for _, want := range []string{"UTF-8 continuation byte", "invalid UTF-8"} {
						if !strings.Contains(worst, want) {
							t.Errorf("the string evidence never states %q:\n%s", want, worst)
						}
					}
				} else if strings.Contains(worst, "UTF-8") {
					t.Errorf("a []byte evidence claims string decoding:\n%s", worst)
				}
			} else if !strings.Contains(worst, "empty slice") {
				t.Errorf("the int evidence lost the empty slice guard:\n%s", worst)
			}

			var carriers int
			for _, candidate := range report.Results {
				if candidate.Search != nil {
					carriers++
					if candidate.Kind != analysis.TargetFunction {
						t.Errorf("a %s target carries the cases", candidate.Kind)
					}
				}
			}
			if carriers != 1 {
				t.Errorf("%d results carry the cases, want exactly the declaration", carriers)
			}
		})
	}
}

// checkKeyFirst verifies that swapping the operands preserves the entire search
// record, including its evidence. Return the new source and report for further checks.
func checkKeyFirst(t *testing.T, canonical, operand, key string) (string, analysis.Report) {
	t.Helper()
	reversed := strings.Replace(canonical, operand+" == "+key, key+" == "+operand, 1)
	if reversed == canonical {
		t.Fatalf("the fixture makes no %s == %s comparison", operand, key)
	}
	wantReport, _ := analyzeSource(t, canonical)
	want := resultAt(t, wantReport, canonical, "func ").Search
	if want == nil {
		t.Fatalf("the canonical fixture states no cases:\n%s", dumpResults(wantReport))
	}
	gotReport, _ := analyzeSource(t, reversed)
	if gotReport.IllTyped {
		t.Fatalf("the reversed fixture does not type check:\n%v", gotReport.TypeErrors)
	}
	if got := resultAt(t, gotReport, reversed, "func ").Search; !reflect.DeepEqual(got, want) {
		t.Errorf("the key on the left states\n%+v\nwant the record the key on the right states\n%+v",
			got, want)
	}
	return reversed, gotReport
}

// Explicit indexed scans still depend on the built-in len in either operand order.
func TestSearchAcceptsTheKeyOnEitherSide(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		src      string
		operand  string
		key      string
		strategy analysis.SearchStrategy
		size     analysis.Dimension
	}{
		{"int slice, index", scanFixture(), "values[i]", "target", analysis.SearchScan,
			analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}},
		{"int slice, flag", intFlagFixture(), "values[i]", "target", analysis.SearchScan,
			analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}},
		{"byte slice, index", indexedByteSource("int", "i", "-1"), "data[i]", "key", analysis.SearchByteScan,
			analysis.Dimension{Name: "data", Symbol: "n", Definition: "n = len(data) in bytes"}},
		{"byte slice, flag", indexedByteSource("bool", "true", "false"), "data[i]", "key", analysis.SearchByteScan,
			analysis.Dimension{Name: "data", Symbol: "n", Definition: "n = len(data) in bytes"}},
		{"string, index", indexedStringSource("int", "i", "-1"), "text[i]", "key", analysis.SearchByteScan,
			analysis.Dimension{Name: "text", Symbol: "n", Definition: "n = len(text) in bytes"}},
		{"string, flag", indexedStringSource("bool", "true", "false"), "text[i]", "key", analysis.SearchByteScan,
			analysis.Dimension{Name: "text", Symbol: "n", Definition: "n = len(text) in bytes"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			src, report := checkKeyFirst(t, testCase.src, testCase.operand, testCase.key)
			result := resultAt(t, report, src, "func ")
			if result.Time.Supported() {
				t.Errorf("the declaration claims a single time of %s", result.Time.Expression)
			}
			cases := result.Cases()
			if cases == nil || !cases.Valid() {
				t.Fatalf("no valid cases:\n%s", dumpResults(report))
			}
			if cases.Strategy != testCase.strategy || cases.Size != testCase.size {
				t.Errorf("strategy = %v, size = %+v, want %v and %+v",
					cases.Strategy, cases.Size, testCase.strategy, testCase.size)
			}
			if cases.Certainty != analysis.CertaintyConditional || len(cases.Assumptions) != 1 ||
				cases.Assumptions[0] != scanLenPrecondition {
				t.Errorf("certainty = %v, assumptions = %v", cases.Certainty, cases.Assumptions)
			}
			if cases.Best.Expression != "1" || cases.Worst.Expression != "1 + n" {
				t.Errorf("cases = %+v and %+v", cases.Best, cases.Worst)
			}
		})
	}
}

// TestIndexedScanByteRenamesAndCollisions covers the names the new forms may
// use.
//
// Reasoning: the checker's object identity ties the guard, the access and the
// comparison together however the source names them, and the size symbol
// yields to every name the source spends on the parameter, the key or the
// index, so the size never redefines a letter the source already reads.
func TestIndexedScanByteRenamesAndCollisions(t *testing.T) {
	// The parameter owns n and the index owns N, so the size is stated in M.
	const collision = `package demo

func Find(n []byte, m byte) bool {
	for N := 0; N < len(n); N++ {
		if n[N] == m {
			return true
		}
	}
	return false
}
`
	// No name collides with the size symbols, so the size is stated in n.
	const renamed = `package demo

func IndexOf(text string, sep byte) int {
	for pos := 0; pos < len(text); pos++ {
		if text[pos] == sep {
			return pos
		}
	}
	return -1
}
`
	testCases := []struct {
		name string
		src  string
		size analysis.Dimension
	}{
		{"collision", collision,
			analysis.Dimension{Name: "n", Symbol: "M", Definition: "M = len(n) in bytes"}},
		{"renamed", renamed,
			analysis.Dimension{Name: "text", Symbol: "n", Definition: "n = len(text) in bytes"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
			cases := resultAt(t, report, testCase.src, "func ").Cases()
			if cases == nil || !cases.Valid() {
				t.Fatalf("no valid cases:\n%s", dumpResults(report))
			}
			if cases.Size != testCase.size {
				t.Errorf("size = %+v, want %+v", cases.Size, testCase.size)
			}
			if !strings.Contains(cases.Worst.Expression, testCase.size.Symbol) {
				t.Errorf("the worst case is stated in %q, not %q", cases.Worst.Expression, testCase.size.Symbol)
			}
		})
	}
}

// TestIndexedScanRefusesNearMisses covers the well-typed shapes the new forms
// must refuse.
//
// Reasoning: each case differs from an accepted form in exactly the construct
// it names and is otherwise legal Go, so a refusal cannot rest on an unrelated
// guard. A substituted predeclared name, a named or aliased type, a different
// stride, receiver, target or index, additional work, a named result and a
// swapped flag are each a different shape, and none of them is the scan whose
// two cases this rule states.
func TestIndexedScanRefusesNearMisses(t *testing.T) {
	byteSrc := indexedByteSource("int", "i", "-1")
	flagSrc := indexedByteSource("bool", "true", "false")
	stringSrc := indexedStringSource("int", "i", "-1")
	testCases := []struct {
		name string
		src  string
	}{
		{"a shadowed byte", strings.Replace(byteSrc, "package demo", "package demo\n\ntype byte = uint8", 1)},
		{"a defined byte type", strings.NewReplacer(
			"package demo", "package demo\n\ntype myByte byte",
			"data []byte, key byte", "data []myByte, key myByte",
		).Replace(byteSrc)},
		{"a slice alias", strings.NewReplacer(
			"package demo", "package demo\n\ntype bytes = []byte",
			"data []byte", "data bytes",
		).Replace(byteSrc)},
		// A package-level len leaves the canonical body untouched, so the refusal
		// has to rest on the binding and not on extra work.
		{"a package-level len", strings.Replace(byteSrc, "package demo",
			"package demo\n\nfunc len(data []byte) int { return 0 }", 1)},
		{"a wrong return", strings.Replace(byteSrc, "\t\t\treturn i", "\t\t\treturn len(data)", 1)},
		{"a swapped flag", strings.NewReplacer(
			"return true", "return false",
			"return false", "return true",
		).Replace(flagSrc)},
		{"a shadowed true", strings.Replace(flagSrc, "package demo", "package demo\nvar true = false", 1)},
		{"a shadowed false", strings.Replace(flagSrc, "package demo", "package demo\nvar false = true", 1)},
		{"a shadowed bool", strings.Replace(flagSrc, "package demo", "package demo\ntype bool interface{}", 1)},
		{"another stride", strings.Replace(byteSrc, "i++ {", "i += 2 {", 1)},
		{"another index compared", strings.Replace(byteSrc, "data[i] ==", "data[0] ==", 1)},
		{"a shifted index", strings.Replace(byteSrc, "data[i] ==", "data[i+1] ==", 1)},
		{"a reversed not equal", strings.Replace(byteSrc, "data[i] == key", "key != data[i]", 1)},
		{"a reversed key compared with itself", strings.Replace(byteSrc, "data[i] == key", "key == key", 1)},
		{"a reversed comparison at another index", strings.Replace(byteSrc, "data[i] == key", "key == data[0]", 1)},
		{"a reversed comparison over another slice", strings.NewReplacer(
			"package demo", "package demo\n\nvar others []byte",
			"data[i] == key", "key == others[i]",
		).Replace(byteSrc)},
		{"a reversed transformed operand",
			strings.Replace(stringSrc, "text[i] == key", "key == byte(text[i])", 1)},
		{"another value compared", strings.NewReplacer(
			"package demo", "package demo\n\nvar other byte",
			"== key {", "== other {",
		).Replace(byteSrc)},
		{"a match expression", strings.Replace(stringSrc, "text[i] == key", "text[i] == byte(key)", 1)},
		{"a wrong parameter", strings.NewReplacer(
			"package demo", "package demo\n\nvar other []byte",
			"text[i] ==", "other[i] ==",
		).Replace(stringSrc)},
		{"a statement inside the loop", strings.Replace(byteSrc, "\t\tif data[i] == key {",
			"\t\t_ = key\n\t\tif data[i] == key {", 1)},
		{"an else branch", strings.Replace(byteSrc, "\t\t}\n\t}",
			"\t\t} else {\n\t\t\t_ = key\n\t\t}\n\t}", 1)},
		{"a named result", strings.Replace(byteSrc, ") int {", ") (found int) {", 1)},
		{"a named flag result", strings.Replace(flagSrc, ") bool {", ") (ok bool) {", 1)},
		{"a third parameter", strings.Replace(byteSrc, "key byte) int", "key byte, extra int) int", 1)},
		{"a method", strings.NewReplacer(
			"package demo", "package demo\n\ntype box struct{}",
			"func Find(", "func (b box) Find(",
		).Replace(byteSrc)},
		{"a generic declaration", strings.Replace(byteSrc, "func Find(", "func Find[T any](", 1)},
		{"an index declared outside the loop", strings.Replace(byteSrc, "\tfor i := 0;",
			"\tvar i int\n\tfor i = 0;", 1)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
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

// TestIndexedScanRefusesIllTyped covers the near misses the checker refuses
// inside the declaration.
//
// Reasoning: a key of another type cannot be compared with an element or a
// byte, and a result shape cannot hand back a value of the other, so each of
// these fixtures is ill typed before any rule reads it. None of them may state
// cases.
func TestIndexedScanRefusesIllTyped(t *testing.T) {
	testCases := []struct {
		name string
		src  string
	}{
		{"a rune key against a string index",
			strings.Replace(indexedStringSource("int", "i", "-1"), "key byte", "key rune", 1)},
		{"an int key against a string index",
			strings.Replace(indexedStringSource("int", "i", "-1"), "key byte", "key int", 1)},
		{"a byte key against an int slice",
			strings.Replace(indexedByteSource("int", "i", "-1"), "data []byte, key byte", "data []int, key byte", 1)},
		{"a flag result returning the index",
			strings.Replace(indexedByteSource("bool", "true", "false"), "return true", "return i", 1)},
		{"an index result returning a flag",
			strings.Replace(indexedByteSource("int", "i", "-1"), "return i", "return true", 1)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if !report.IllTyped {
				t.Fatalf("the fixture was expected not to type check:\n%v", report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Search != nil {
					t.Errorf("the ill typed declaration states cases:\n%s", dumpResults(report))
				}
			}
		})
	}
}

// TestIndexedScanByteGateRefusesMalformedFacts covers the gate over a byte
// record.
//
// Reasoning: a byte pair states its size in bytes and the search guard rests
// on the one len precondition, so a record pairing the byte strategy with an
// element size, a logarithmic worst, or another certainty or assumption
// contradicts itself and is refused. Each case below breaks exactly one field
// of an otherwise sound record read out of the analysis.
func TestIndexedScanByteGateRefusesMalformedFacts(t *testing.T) {
	src := indexedByteSource("int", "i", "-1")
	report, _ := analyzeSource(t, src)
	record := resultAt(t, report, src, "func ").Cases()
	if record == nil {
		t.Fatalf("the declaration carries no cases the gate would read:\n%s", dumpResults(report))
	}
	sound := *record
	if !sound.Valid() {
		t.Fatalf("the record the rules produced fails the gate")
	}

	testCases := []struct {
		name  string
		flake func(*analysis.SearchCases)
	}{
		{"an element strategy over bytes", func(f *analysis.SearchCases) {
			f.Strategy = analysis.SearchScan
		}},
		{"no byte unit", func(f *analysis.SearchCases) {
			f.Size.Definition = "n = len(data)"
		}},
		{"a doubled unit", func(f *analysis.SearchCases) {
			f.Size.Definition += " in bytes"
		}},
		{"a unit over another parameter", func(f *analysis.SearchCases) {
			f.Size.Definition = "n = len(other) in bytes"
		}},
		{"a logarithmic worst", func(f *analysis.SearchCases) {
			f.Worst.Growth = analysis.GrowthLogarithmic
		}},
		{"an established certainty", func(f *analysis.SearchCases) {
			f.Certainty = analysis.CertaintyEstablished
		}},
		{"no assumption", func(f *analysis.SearchCases) { f.Assumptions = nil }},
		{"a second assumption", func(f *analysis.SearchCases) {
			f.Assumptions = append(f.Assumptions, scanLenPrecondition)
		}},
		{"a different precondition", func(f *analysis.SearchCases) {
			f.Assumptions = []string{"the allocation succeeds"}
		}},
		{"a best case that is not constant", func(f *analysis.SearchCases) {
			f.Best.Growth, f.Best.Expression = analysis.GrowthLinear, "1 + n"
		}},
		{"two cases that state the same bound", func(f *analysis.SearchCases) {
			f.Worst.Expression = f.Best.Expression
		}},
		{"a case with no evidence", func(f *analysis.SearchCases) { f.Worst.Evidence = nil }},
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

// TestFirstMatchWorkStatesTheThreeStatementCounts covers the positive half of the
// statement counts.
//
// Reasoning: the canonical scan counts its three statements per entry into the
// loop. An empty slice enters the body zero times and still evaluates the guard
// once; a first match at index k evaluates the guard and the equality k + 1
// times and returns once; a miss evaluates the guard n + 1 times, compares n
// times and never returns from inside. The strings carry the pair's own size
// symbol, the counts are conditional on the same len assumption as the pair, and
// the cumulative figures are upper bounds only, the loop states none because an
// inclusive loop pays setup and guard even at n = 0, and no count feeds a budget. The
// declaration carries the two cases and no counts, which stay on the three
// statements.
func TestFirstMatchWorkStatesTheThreeStatementCounts(t *testing.T) {
	src := scanFixture()
	report, _ := analyzeSource(t, src)
	declaration := resultAt(t, report, src, "func FirstIndex(")
	if declaration.FirstMatchWork() != nil {
		t.Errorf("the declaration carries statement counts:\n%s", dumpResults(report))
	}
	cases := declaration.Search
	if cases == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}

	testCases := []struct {
		anchor                  string
		iterations, evaluations string
		executions, cumulative  string
	}{
		{scanLoop, "0 if n = 0, otherwise 1 to n", "1 to n + 1", "", ""},
		{scanGuard, "", "0 if n = 0, otherwise 1 to n", "", "O(n)"},
		{"return i", "", "", "0 if n = 0, otherwise 0 or 1", "O(1)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.anchor, func(t *testing.T) {
			work := resultAt(t, report, src, testCase.anchor).FirstMatchWork()
			if work == nil {
				t.Fatalf("%q carries no statement counts:\n%s", testCase.anchor, dumpResults(report))
			}
			if work.Size != cases.Size || work.Certainty != analysis.CertaintyConditional {
				t.Errorf("size = %+v, certainty = %v, want the pair's %+v and conditional",
					work.Size, work.Certainty, cases.Size)
			}
			if !reflect.DeepEqual(work.Assumptions, cases.Assumptions) || len(work.Assumptions) != 1 {
				t.Errorf("assumptions = %v, want the pair's %v", work.Assumptions, cases.Assumptions)
			}
			if work.Iterations != testCase.iterations || work.Evaluations != testCase.evaluations ||
				work.Executions != testCase.executions || work.CumulativeTime != testCase.cumulative {
				t.Errorf("counts = %q, %q, %q and %q, want %q, %q, %q and %q",
					work.Iterations, work.Evaluations, work.Executions, work.CumulativeTime,
					testCase.iterations, testCase.evaluations, testCase.executions, testCase.cumulative)
			}
		})
	}
}

// TestFirstMatchWorkFollowsTheSizeSymbol covers the symbol the counts state.
//
// Reasoning: the pair yields its size symbol to every name the source spends on
// the parameter, the target or the index, and every count is written over that
// one symbol. A parameter named n moves the size to m, so no count may define n
// as a length the source reads as the slice, and no count may restate a symbol
// the pair does not carry.
func TestFirstMatchWorkFollowsTheSizeSymbol(t *testing.T) {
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
	report, _ := analyzeSource(t, ownsN)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	// The parameter owns n, so the pair states the size in m and the counts follow.
	cases := resultAt(t, report, ownsN, "func ").Search
	if cases == nil || cases.Size.Symbol != "m" {
		t.Fatalf("the pair does not state the size in m:\n%s", dumpResults(report))
	}
	testCases := []struct {
		anchor                  string
		iterations, evaluations string
		executions, cumulative  string
	}{
		{"for i := 0; i < len(n); i++ {", "0 if m = 0, otherwise 1 to m", "1 to m + 1", "", ""},
		{"if n[i] == target {", "", "0 if m = 0, otherwise 1 to m", "", "O(m)"},
		{"return i", "", "", "0 if m = 0, otherwise 0 or 1", "O(1)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.anchor, func(t *testing.T) {
			work := resultAt(t, report, ownsN, testCase.anchor).FirstMatchWork()
			if work == nil {
				t.Fatalf("%q carries no statement counts:\n%s", testCase.anchor, dumpResults(report))
			}
			if work.Size != cases.Size {
				t.Errorf("size = %+v, want the pair's %+v", work.Size, cases.Size)
			}
			if work.Iterations != testCase.iterations || work.Evaluations != testCase.evaluations ||
				work.Executions != testCase.executions || work.CumulativeTime != testCase.cumulative {
				t.Errorf("counts = %q, %q, %q and %q, want %q, %q, %q and %q",
					work.Iterations, work.Evaluations, work.Executions, work.CumulativeTime,
					testCase.iterations, testCase.evaluations, testCase.executions, testCase.cumulative)
			}
		})
	}
}

// TestFirstMatchWorkReadsTheLinkedPair covers how the counts stay tied to the
// pair they qualify.
//
// Reasoning: the counts are conditional on the pair's len assumption, and the
// package scoping of that assumption restates the pair's wording after
// classification. The work links the pair itself and the gate restates the
// assumptions through the link on every read, so the scoped wording reaches the
// counts with it, and a pair whose proof was corrupted or retargeted refuses the
// counts derived from it.
func TestFirstMatchWorkReadsTheLinkedPair(t *testing.T) {
	src := scanFixture()

	t.Run("scoped assumptions reach the counts", func(t *testing.T) {
		report, _ := analyzeSource(t, src)
		declaration := resultAt(t, report, src, "func FirstIndex(")
		if declaration.Search == nil {
			t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
		}
		loop := resultAt(t, report, src, scanLoop)
		scoped := "no file outside the checked set shadows the predeclared len"
		declaration.Search.Assumptions = []string{scoped}
		work := loop.FirstMatchWork()
		if work == nil {
			t.Fatalf("the loop carries no statement counts:\n%s", dumpResults(report))
		}
		if !reflect.DeepEqual(work.Assumptions, []string{scoped}) {
			t.Errorf("the counts state %v after the pair was scoped to %q", work.Assumptions, scoped)
		}
	})

	t.Run("a corrupted pair refuses the counts", func(t *testing.T) {
		report, _ := analyzeSource(t, src)
		declaration := resultAt(t, report, src, "func FirstIndex(")
		if declaration.Search == nil {
			t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
		}
		loop := resultAt(t, report, src, scanLoop)
		corrupted := *declaration.Search
		corrupted.Scope = "per execution"
		*declaration.Search = corrupted
		if got := loop.FirstMatchWork(); got != nil {
			t.Errorf("a corrupted pair still carries counts: %+v", *got)
		}
	})

	t.Run("a retargeted pair refuses the counts", func(t *testing.T) {
		report, _ := analyzeSource(t, src)
		declaration := resultAt(t, report, src, "func FirstIndex(")
		if declaration.Search == nil {
			t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
		}
		loop := resultAt(t, report, src, scanLoop)
		retargeted := *declaration.Search
		retargeted.Strategy = analysis.SearchRange
		*declaration.Search = retargeted
		if got := loop.FirstMatchWork(); got != nil {
			t.Errorf("a retargeted pair still carries counts: %+v", *got)
		}
	})
}

// TestFirstMatchWorkRefusesAnotherPairSize covers a pair of another size.
//
// Reasoning: the counts were recorded for the size the pair stated at proof
// time. A consumer that swaps the declaration's pair in place for another valid
// indexed pair leaves the old loop linked to a pair that no longer states that
// size, and the gate reads nil instead of handing back counts of a size its own
// parent contradicts. The swap renames the parameter to n, which is how this
// scan states its size in m, so the linked pair stays a real pair of this shape
// and the refusal comes from the size alone and not from a corrupted pair.
func TestFirstMatchWorkRefusesAnotherPairSize(t *testing.T) {
	other := strings.ReplaceAll(scanFixture(), "values", "n")
	otherReport, _ := analyzeSource(t, other)
	otherCases := resultAt(t, otherReport, other, "func FirstIndex(").Search
	if otherCases == nil || otherCases.Size.Symbol != "m" {
		t.Fatalf("the swapped pair does not state the size in m:\n%s", dumpResults(otherReport))
	}

	src := scanFixture()
	report, _ := analyzeSource(t, src)
	declaration := resultAt(t, report, src, "func FirstIndex(")
	if declaration.Search == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}
	loop := resultAt(t, report, src, scanLoop)
	*declaration.Search = *otherCases
	if got := loop.FirstMatchWork(); got != nil {
		t.Errorf("a pair of another size still carries counts: %+v", *got)
	}
}

// TestFirstMatchWorkStaysOnTheThreeStatements covers where the counts may sit.
//
// Reasoning: the counts are facts about the three statements of one proved scan,
// measured per entry into its loop. Every other target is a different operation
// with its own per-execution result: the declaration carries the two cases, the
// closing return is the miss path, and the comparison and the increment are
// their own operations. Exactly the three statements carry the counts, and each
// of them is a statement result.
func TestFirstMatchWorkStaysOnTheThreeStatements(t *testing.T) {
	src := scanFixture()
	report, _ := analyzeSource(t, src)

	var carriers int
	for _, result := range report.Results {
		if result.FirstMatchWork() == nil {
			continue
		}
		carriers++
		if result.Kind != analysis.TargetStatement {
			t.Errorf("a %s target carries the counts", result.Kind)
		}
	}
	if carriers != 3 {
		t.Errorf("%d results carry the counts, want exactly the three statements:\n%s",
			carriers, dumpResults(report))
	}
	for _, anchor := range []string{"func FirstIndex(", "return -1"} {
		if result := resultAt(t, report, src, anchor); result.FirstMatchWork() != nil {
			t.Errorf("%q carries the counts", anchor)
		}
	}
}

// TestFirstMatchWorkGateRefusesFabricatedResults covers the gate over results
// the analyzer did not produce.
//
// Reasoning: the counts are a claim, so the gate refuses a result that was never
// granted them: the zero Result, a Result assembled by hand even with a real
// target and a real pair, a copy retargeted at another statement, a relabeled
// target kind and a target-less copy. Only the analyzer's own grant for one of
// the three statement nodes ever reads.
func TestFirstMatchWorkGateRefusesFabricatedResults(t *testing.T) {
	src := scanFixture()
	report, _ := analyzeSource(t, src)
	declaration := resultAt(t, report, src, "func FirstIndex(")
	loop := resultAt(t, report, src, scanLoop)
	guard := resultAt(t, report, src, scanGuard)
	if declaration.Search == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}

	t.Run("zero", func(t *testing.T) {
		if got := (analysis.Result{}).FirstMatchWork(); got != nil {
			t.Errorf("the zero Result carries counts: %+v", *got)
		}
	})
	t.Run("fabricated", func(t *testing.T) {
		fabricated := analysis.Result{
			Target: loop.Target,
			Kind:   analysis.TargetStatement,
			Search: declaration.Search,
		}
		if got := fabricated.FirstMatchWork(); got != nil {
			t.Errorf("a fabricated Result carries counts: %+v", *got)
		}
	})
	t.Run("retargeted", func(t *testing.T) {
		swapped := loop
		swapped.Target = guard.Target
		if got := swapped.FirstMatchWork(); got != nil {
			t.Errorf("a retargeted Result carries counts: %+v", *got)
		}
	})
	t.Run("another kind", func(t *testing.T) {
		relabeled := loop
		relabeled.Kind = analysis.TargetFunction
		if got := relabeled.FirstMatchWork(); got != nil {
			t.Errorf("a relabeled Result carries counts: %+v", *got)
		}
	})
	t.Run("no target", func(t *testing.T) {
		headless := loop
		headless.Target = nil
		if got := headless.FirstMatchWork(); got != nil {
			t.Errorf("a target-less Result carries counts: %+v", *got)
		}
	})
}

// TestFirstMatchWorkRefusesOtherSearches covers the shapes that carry no counts.
//
// Reasoning: the counts describe one shape: the int pair or a byte pair handing
// its index back over a loop body that is exactly the equality form's one if or
// the skip form's if-over-continue. A range scan, a byte scan handing back a bool
// and a membership scan state their cases on records the counts are never derived
// from, a reversed comparison keeps the same counts because only the operand
// order changes, and a comparison that does not type check withdraws every claim.
func TestFirstMatchWorkRefusesOtherSearches(t *testing.T) {
	const rangeScan = `package demo

func FirstIndex(values []int, target int) int {
	for i, value := range values {
		if value == target {
			return i
		}
	}
	return -1
}
`
	testCases := []struct {
		name    string
		src     string
		illType bool
	}{
		{"a range scan", rangeScan, false},
		{"a byte bool scan", indexedByteSource("bool", "true", "false"), false},
		{"a membership scan", intFlagFixture(), false},
		{"a comparison that does not type check",
			strings.Replace(scanFixture(), "values[i] == target", "values[i] == string(target)", 1), true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if testCase.illType != report.IllTyped {
				t.Fatalf("IllTyped = %v, want %v:\n%v", report.IllTyped, testCase.illType, report.TypeErrors)
			}
			for _, result := range report.Results {
				if got := result.FirstMatchWork(); got != nil {
					t.Errorf("a %s carries the counts: %+v", result.Kind, *got)
				}
			}
			if testCase.illType {
				return
			}
			// The shape still states its cases on the declaration; only the counts
			// stay away.
			if result := resultAt(t, report, testCase.src, "func "); result.Search == nil {
				t.Errorf("the declaration states no cases:\n%s", dumpResults(report))
			}
		})
	}

	t.Run("reversed operands keep the counts", func(t *testing.T) {
		src := scanFixture(replace("values[i] == target", "target == values[i]"))
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
		}
		testCases := []struct {
			anchor                  string
			iterations, evaluations string
			executions, cumulative  string
		}{
			{scanLoop, "0 if n = 0, otherwise 1 to n", "1 to n + 1", "", ""},
			{"if target == values[i] {", "", "0 if n = 0, otherwise 1 to n", "", "O(n)"},
			{"return i", "", "", "0 if n = 0, otherwise 0 or 1", "O(1)"},
		}
		for _, testCase := range testCases {
			work := resultAt(t, report, src, testCase.anchor).FirstMatchWork()
			if work == nil {
				t.Fatalf("%q carries no statement counts:\n%s", testCase.anchor, dumpResults(report))
			}
			if work.Iterations != testCase.iterations || work.Evaluations != testCase.evaluations ||
				work.Executions != testCase.executions || work.CumulativeTime != testCase.cumulative {
				t.Errorf("counts = %q, %q, %q and %q, want %q, %q, %q and %q",
					work.Iterations, work.Evaluations, work.Executions, work.CumulativeTime,
					testCase.iterations, testCase.evaluations, testCase.executions, testCase.cumulative)
			}
		}
	})
}

// TestFirstMatchWorkRefusesShadowedLen covers the binding the counts depend on.
//
// Reasoning: the guard's len must be the built-in the analysis assumes, and a
// package-level function of that name leaves the canonical body untouched, so the
// refusal rests on the binding and not on extra work. With the built-in shadowed
// the scan states no cases at all, and neither do the counts derived from it.
func TestFirstMatchWorkRefusesShadowedLen(t *testing.T) {
	src := strings.Replace(scanFixture(), "package demo",
		"package demo\n\nfunc len(values []int) int { return 0 }", 1)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	for _, result := range report.Results {
		if result.Search != nil {
			t.Errorf("a %s carries the cases under a shadowed len", result.Kind)
		}
		if got := result.FirstMatchWork(); got != nil {
			t.Errorf("a %s carries the counts under a shadowed len: %+v", result.Kind, *got)
		}
	}
}

// skipFixture is the canonical first-match scan in its skip form: the guard tests
// != and a bare continue skips a mismatch before the match return hands the index
// back. It proves the same indexed scan, so it carries the same counts on the loop,
// the guard and the match return, plus one more on the continue.
const skipFixture = `package demo

func FirstIndex(values []int, target int) int {
	for i := 0; i < len(values); i++ {
		if values[i] != target {
			continue
		}
		return i
	}
	return -1
}
`

// TestFirstMatchWorkCountsTheSkipForm covers the positive half of the statement
// counts for the skip form.
//
// Reasoning: the skip form proves the same indexed scan with the guard inverted and
// a bare continue, so exactly four statement results carry the counts: the loop, the
// inequality guard, the continue and the match return. A first match at index k
// evaluates the guard and the inequality k + 1 times, enters the body k + 1 times,
// continues k times and returns once; a miss evaluates the guard n + 1 times and
// continues n times. The declaration and the miss return carry no counts, the
// continue's executions reach the size, and the counts stay conditional on the same
// len assumption as the pair.
func TestFirstMatchWorkCountsTheSkipForm(t *testing.T) {
	src := skipFixture
	report, _ := analyzeSource(t, src)
	declaration := resultAt(t, report, src, "func FirstIndex(")
	if declaration.FirstMatchWork() != nil {
		t.Errorf("the declaration carries statement counts:\n%s", dumpResults(report))
	}
	cases := declaration.Search
	if cases == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}

	var carriers int
	for _, result := range report.Results {
		if result.FirstMatchWork() == nil {
			continue
		}
		carriers++
		if result.Kind != analysis.TargetStatement {
			t.Errorf("a %s target carries the counts", result.Kind)
		}
	}
	if carriers != 4 {
		t.Errorf("%d results carry the counts, want exactly the four statements:\n%s",
			carriers, dumpResults(report))
	}

	testCases := []struct {
		anchor                  string
		iterations, evaluations string
		executions, cumulative  string
	}{
		{scanLoop, "0 if n = 0, otherwise 1 to n", "1 to n + 1", "", ""},
		{"if values[i] != target {", "", "0 if n = 0, otherwise 1 to n", "", "O(n)"},
		{"continue", "", "", "0 to n", "O(n)"},
		{"return i", "", "", "0 if n = 0, otherwise 0 or 1", "O(1)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.anchor, func(t *testing.T) {
			work := resultAt(t, report, src, testCase.anchor).FirstMatchWork()
			if work == nil {
				t.Fatalf("%q carries no statement counts:\n%s", testCase.anchor, dumpResults(report))
			}
			if work.Size != cases.Size || work.Certainty != analysis.CertaintyConditional {
				t.Errorf("size = %+v, certainty = %v, want the pair's %+v and conditional",
					work.Size, work.Certainty, cases.Size)
			}
			if !reflect.DeepEqual(work.Assumptions, cases.Assumptions) || len(work.Assumptions) != 1 {
				t.Errorf("assumptions = %v, want the pair's %v", work.Assumptions, cases.Assumptions)
			}
			if work.Iterations != testCase.iterations || work.Evaluations != testCase.evaluations ||
				work.Executions != testCase.executions || work.CumulativeTime != testCase.cumulative {
				t.Errorf("counts = %q, %q, %q and %q, want %q, %q, %q and %q",
					work.Iterations, work.Evaluations, work.Executions, work.CumulativeTime,
					testCase.iterations, testCase.evaluations, testCase.executions, testCase.cumulative)
			}
		})
	}
	if result := resultAt(t, report, src, "return -1"); result.FirstMatchWork() != nil {
		t.Error("the miss return carries the counts")
	}
}

// TestFirstMatchWorkSkipFormFollowsOperandsAndSymbol covers the operand order and
// the size symbol the skip form's counts carry.
//
// Reasoning: the target may appear on either side of the inequality, and only the
// operand order changes, so the counts stay. A parameter named n moves the pair's
// size symbol to m, and the continue's executions and cumulative work move with it,
// because one letter names one size everywhere.
func TestFirstMatchWorkSkipFormFollowsOperandsAndSymbol(t *testing.T) {
	t.Run("swapped operands", func(t *testing.T) {
		src := strings.Replace(skipFixture, "values[i] != target", "target != values[i]", 1)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
		}
		for _, anchor := range []string{scanLoop, "if target != values[i] {", "continue", "return i"} {
			if resultAt(t, report, src, anchor).FirstMatchWork() == nil {
				t.Errorf("%q carries no statement counts:\n%s", anchor, dumpResults(report))
			}
		}
	})

	t.Run("renamed parameter", func(t *testing.T) {
		const collision = `package demo

func FirstIndex(n []int, wanted int) int {
	for i := 0; i < len(n); i++ {
		if n[i] != wanted {
			continue
		}
		return i
	}
	return -1
}
`
		report, _ := analyzeSource(t, collision)
		if report.IllTyped {
			t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
		}
		work := resultAt(t, report, collision, "continue").FirstMatchWork()
		if work == nil {
			t.Fatalf("the continue carries no statement counts:\n%s", dumpResults(report))
		}
		if work.Executions != "0 to m" || work.CumulativeTime != "O(m)" {
			t.Errorf("continue counts = %q and %q, want the m symbol",
				work.Executions, work.CumulativeTime)
		}
	})
}

// TestFirstMatchWorkRefusesMalformedSkipControl covers the control shapes the skip
// form's counts refuse.
//
// Reasoning: the counts describe the skip form exactly, so a guard of the wrong
// polarity, extra work in the loop body, a break in place of the continue and an
// initializer on the if each withdraw the claim. None of them proves the indexed
// scan, so none carries the counts.
func TestFirstMatchWorkRefusesMalformedSkipControl(t *testing.T) {
	testCases := []struct {
		name string
		src  string
	}{
		{"wrong polarity", strings.Replace(skipFixture, "values[i] != target", "values[i] == target", 1)},
		{"extra work", strings.Replace(skipFixture, "\t\tif values[i] != target {",
			"\t\t_ = i\n\t\tif values[i] != target {", 1)},
		{"break", strings.Replace(skipFixture, "continue", "break", 1)},
		{"initializer", strings.Replace(skipFixture, "if values[i] != target {",
			"if _ = 0; values[i] != target {", 1)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			for _, result := range report.Results {
				if got := result.FirstMatchWork(); got != nil {
					t.Errorf("a %s carries the counts: %+v", result.Kind, *got)
				}
			}
		})
	}
}

// TestFirstMatchWorkSkipFormGateRefusesFabricated covers the gate over skip-form
// results the analyzer did not produce.
//
// Reasoning: the counts are a claim, so the gate refuses a result assembled by hand
// even with a real target and a real pair, and a copy retargeted at another of the
// skip form's statement nodes. Only the analyzer's own grant for one of the proved
// statement nodes ever reads.
func TestFirstMatchWorkSkipFormGateRefusesFabricated(t *testing.T) {
	src := skipFixture
	report, _ := analyzeSource(t, src)
	declaration := resultAt(t, report, src, "func FirstIndex(")
	loop := resultAt(t, report, src, scanLoop)
	guard := resultAt(t, report, src, "if values[i] != target {")
	if declaration.Search == nil {
		t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
	}

	t.Run("fabricated", func(t *testing.T) {
		fabricated := analysis.Result{
			Target: loop.Target,
			Kind:   analysis.TargetStatement,
			Search: declaration.Search,
		}
		if got := fabricated.FirstMatchWork(); got != nil {
			t.Errorf("a fabricated Result carries counts: %+v", *got)
		}
	})
	t.Run("retargeted", func(t *testing.T) {
		swapped := loop
		swapped.Target = guard.Target
		if got := swapped.FirstMatchWork(); got != nil {
			t.Errorf("a retargeted Result carries counts: %+v", *got)
		}
	})
}

// TestFirstMatchWorkCountsTheByteForms covers the conditional statement counts of
// the proved byte scans handing back their index: the []byte/byte pair and the
// string/byte pair, over either loop body.
//
// Reasoning: a byte comparison advances exactly one index per mismatch even
// within UTF-8, so a proved byte scan performs the same statement work the int
// scan does, over its size in bytes. At a first match at k there are k + 1
// guards, entries and comparisons, k continues when the form skips and one hit
// return; a miss evaluates the guard n + 1 times but reaches only n entries
// and n comparisons, the n skips belong to the skip form alone, and no hit
// return runs. The counts sit on the pair's own byte size, stay conditional
// on the same len assumption and keep the same cumulative O(n) test and O(1)
// match upper bounds, and no count sits on the fallback or the declaration.
func TestFirstMatchWorkCountsTheByteForms(t *testing.T) {
	testCases := []struct {
		name string
		src  string
		size analysis.Dimension
		rows []workRow
	}{
		{
			"byte slice, equality form", indexedByteSource("int", "i", "-1"),
			analysis.Dimension{Name: "data", Symbol: "n", Definition: "n = len(data) in bytes"},
			byteFormRows("data", false),
		},
		{
			"string, equality form", indexedStringSource("int", "i", "-1"),
			analysis.Dimension{Name: "text", Symbol: "n", Definition: "n = len(text) in bytes"},
			byteFormRows("text", false),
		},
		{
			"byte slice, skip form", indexedSkipSource(t, "data []byte, key byte", "data"),
			analysis.Dimension{Name: "data", Symbol: "n", Definition: "n = len(data) in bytes"},
			byteFormRows("data", true),
		},
		{
			"string, skip form", indexedSkipSource(t, "text string, key byte", "text"),
			analysis.Dimension{Name: "text", Symbol: "n", Definition: "n = len(text) in bytes"},
			byteFormRows("text", true),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
			}
			declaration := resultAt(t, report, testCase.src, "func ")
			cases := declaration.Search
			if cases == nil || !cases.Valid() || cases.Strategy != analysis.SearchByteScan {
				t.Fatalf("the declaration carries no valid byte scan pair:\n%s", dumpResults(report))
			}
			if cases.Size != testCase.size {
				t.Errorf("size = %+v, want %+v", cases.Size, testCase.size)
			}
			// Exactly the counted statements carry the counts, and each of them is
			// a statement result.
			var carriers int
			for _, result := range report.Results {
				if result.FirstMatchWork() == nil {
					continue
				}
				carriers++
				if result.Kind != analysis.TargetStatement {
					t.Errorf("a %s target carries the counts", result.Kind)
				}
			}
			if carriers != len(testCase.rows) {
				t.Errorf("%d results carry the counts, want %d:\n%s",
					carriers, len(testCase.rows), dumpResults(report))
			}
			for _, row := range testCase.rows {
				work := resultAt(t, report, testCase.src, row.anchor).FirstMatchWork()
				if work == nil {
					t.Fatalf("%q carries no statement counts:\n%s", row.anchor, dumpResults(report))
				}
				if work.Size != cases.Size || work.Certainty != analysis.CertaintyConditional {
					t.Errorf("size = %+v, certainty = %v, want the pair's %+v and conditional",
						work.Size, work.Certainty, cases.Size)
				}
				if !reflect.DeepEqual(work.Assumptions, cases.Assumptions) || len(work.Assumptions) != 1 {
					t.Errorf("assumptions = %v, want the pair's %v", work.Assumptions, cases.Assumptions)
				}
				if work.Iterations != row.iterations || work.Evaluations != row.evaluations ||
					work.Executions != row.executions || work.CumulativeTime != row.cumulative {
					t.Errorf("%s counts = %q, %q, %q and %q, want %q, %q, %q and %q",
						row.anchor, work.Iterations, work.Evaluations,
						work.Executions, work.CumulativeTime,
						row.iterations, row.evaluations, row.executions, row.cumulative)
				}
			}
			// The declaration and the miss return carry no counts.
			if declaration.FirstMatchWork() != nil {
				t.Error("the declaration carries statement counts")
			}
			if result := resultAt(t, report, testCase.src, "return -1"); result.FirstMatchWork() != nil {
				t.Error("the miss return carries the counts")
			}
		})
	}
}

// workRow is one statement anchor with the conditional counts it must carry.
type workRow struct {
	anchor                  string
	iterations, evaluations string
	executions, cumulative  string
}

// byteFormRows names the anchors and the counts of one proved byte scan over the
// parameter called name, in the equality form or the skip form. The counts are
// the int scan's counts over the pair's symbol, which is n for these fixtures.
func byteFormRows(name string, skip bool) []workRow {
	const (
		entries = "0 if n = 0, otherwise 1 to n"
		noHit   = "0 if n = 0, otherwise 0 or 1"
	)
	rows := []workRow{
		{"for i := 0; i < len(" + name + "); i++ {", entries, "1 to n + 1", "", ""},
	}
	if skip {
		rows = append(rows,
			workRow{"if " + name + "[i] != key {", "", entries, "", "O(n)"},
			workRow{"continue", "", "", "0 to n", "O(n)"})
	} else {
		rows = append(rows, workRow{"if " + name + "[i] == key {", "", entries, "", "O(n)"})
	}
	return append(rows, workRow{"return i", "", "", noHit, "O(1)"})
}

// TestFirstMatchWorkByteFormBoundaries covers the symbol and operand order the
// byte form's counts follow, and the linked-pair mutations that withdraw them.
//
// Reasoning: a parameter that owns n moves the pair's size to m and the counts
// move with it, because one letter names one size everywhere. A reversed
// comparison keeps the same counts because only the operand order changes. A
// corrupted or retargeted pair refuses the counts derived from it: the gate
// revalidates the recorded scope and strategy on every read, the scope stays
// one invocation of the declaration, and a byte-size pair is not a valid plain
// scan.
func TestFirstMatchWorkByteFormBoundaries(t *testing.T) {
	t.Run("symbol collision with reversed operands", func(t *testing.T) {
		src := strings.Replace(indexedScanSource("n []byte, key byte", "n", "int", "i", "-1"),
			"n[i] == key", "key == n[i]", 1)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
		}
		cases := resultAt(t, report, src, "func ").Search
		if cases == nil || cases.Size.Symbol != "m" ||
			cases.Size.Definition != "m = len(n) in bytes" {
			t.Fatalf("the pair does not state the size in m:\n%s", dumpResults(report))
		}
		loop := resultAt(t, report, src, "for i := 0; i < len(n); i++ {").FirstMatchWork()
		if loop == nil {
			t.Fatalf("the loop carries no statement counts:\n%s", dumpResults(report))
		}
		if loop.Evaluations != "1 to m + 1" {
			t.Errorf("loop guard range = %q, want %q", loop.Evaluations, "1 to m + 1")
		}
		comparison := resultAt(t, report, src, "if key == n[i] {").FirstMatchWork()
		if comparison == nil {
			t.Fatalf("the comparison carries no statement counts:\n%s", dumpResults(report))
		}
		if comparison.Size != cases.Size || comparison.Evaluations != "0 if m = 0, otherwise 1 to m" ||
			comparison.CumulativeTime != "O(m)" {
			t.Errorf("comparison size, evaluations and cumulative = %+v, %q and %q, want the pair's %+v, %q and %q",
				comparison.Size, comparison.Evaluations, comparison.CumulativeTime,
				cases.Size, "0 if m = 0, otherwise 1 to m", "O(m)")
		}
	})

	t.Run("a corrupted or retargeted pair refuses the counts", func(t *testing.T) {
		src := indexedByteSource("int", "i", "-1")
		report, _ := analyzeSource(t, src)
		declaration := resultAt(t, report, src, "func ")
		if declaration.Search == nil {
			t.Fatalf("the declaration carries no cases:\n%s", dumpResults(report))
		}
		loop := resultAt(t, report, src, "for i := 0; i < len(data); i++ {")
		original := *declaration.Search
		corrupted := original
		corrupted.Scope = "per execution"
		*declaration.Search = corrupted
		if got := loop.FirstMatchWork(); got != nil {
			t.Errorf("a corrupted pair still carries counts: %+v", *got)
		}
		retargeted := original
		retargeted.Strategy = analysis.SearchScan
		*declaration.Search = retargeted
		if got := loop.FirstMatchWork(); got != nil {
			t.Errorf("a retargeted pair still carries counts: %+v", *got)
		}
	})
}
