package checkreport_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// The fixtures below restate the bounds the analyzer reports, so the report is
// verified against real aggregation through the public complexityqa API.

func constantBound() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1",
		Growth:     analysis.GrowthConstant,
		Certainty:  analysis.CertaintyEstablished,
		Evidence:   []string{"every statement in the body is a supported constant-time operation"},
	}
}

func linearBound() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n",
		Growth:     analysis.GrowthLinear,
		Dimension: analysis.Dimension{
			Name: "values", Symbol: "n", Definition: "n = len(values)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the body holds exactly one range loop and the rules proved it linear"},
	}
}

func nestedBound() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n·(m + 1)",
		Growth:     analysis.GrowthNestedRanges,
		Dimension: analysis.Dimension{
			Name: "xs", Symbol: "n", Definition: "n = len(xs)",
		},
		InnerDimension: analysis.Dimension{
			Name: "ys", Symbol: "m", Definition: "m = len(ys)",
		},
		Certainty: analysis.CertaintyEstablished,
		Evidence:  []string{"the body holds exactly one pair of nested slice ranges and the rules proved it"},
	}
}

// triangularPrecondition is the one assumption a triangular bound rests on.
const triangularPrecondition = "the predeclared len is not shadowed by a declaration in another file of the " +
	"same package, which this analysis cannot read"

func triangularBound() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n²",
		Growth:     analysis.GrowthTriangular,
		Dimension: analysis.Dimension{
			Name: "values", Symbol: "n", Definition: "n = len(values)",
		},
		Certainty:   analysis.CertaintyConditional,
		Assumptions: []string{triangularPrecondition},
		Evidence:    []string{"the body holds exactly one pair of dependent indexed loops and the rules proved its inclusive cost"},
	}
}

func selectedBudget() complexityqa.Budget {
	return complexityqa.Budget{Kind: complexityqa.BudgetConstantTime}
}

func marshal(t testing.TB, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(data)
}

func run(t testing.TB, budget complexityqa.Budget, declarations []complexityqa.Declaration, gaps, typeGaps int) complexityqa.Summary {
	t.Helper()
	return complexityqa.Aggregate(budget, complexityqa.Budgeted(budget, declarations), gaps, typeGaps)
}

// TestEmptyReportJSON pins the exact contract of a run that evaluated nothing:
// every key present, every list encoded as [] instead of null, and the JSON
// byte-identical across repeated marshals.
func TestEmptyReportJSON(t *testing.T) {
	summary := run(t, selectedBudget(), nil, 0, 0)
	report := checkreport.New(summary, false, nil)
	const want = `{"schema":"gobigo.check/v1","mode":"file","budget":"constant","outcome":"inconclusive",` +
		`"counts":{"evaluated":0,"within":0,"over":0,"inconclusive":0,"established":0,"conditional":0,"unknown":0},` +
		`"statements":{"total":0,"within":0,"over":0,"inconclusive":0,"missing":0,"excluded":0},` +
		`"type_gaps":0,"files":[],"findings":[],"skipped":[],"partial":[]}`
	if got := marshal(t, report); got != want {
		t.Errorf("empty report JSON =\n%s\nwant\n%s", got, want)
	}
	if again := marshal(t, report); again != marshal(t, report) {
		t.Errorf("repeated marshals differ:\n%s\n%s", marshal(t, report), again)
	}
	packageReport := checkreport.New(summary, true, []checkreport.File{{Path: "a.go", Selected: true}})
	if packageReport.Mode != "package" || len(packageReport.Files) != 1 || !packageReport.Files[0].Selected {
		t.Errorf("package mode report = %+v", packageReport)
	}
}

// TestOutcomes covers the three outcomes a completed check reports, each
// produced by real aggregation, plus a type gap that keeps a passing run from
// certifying.
func TestOutcomes(t *testing.T) {
	cases := []struct {
		name     string
		bound    analysis.Bound
		typeGaps int
		want     string
	}{
		{"pass", constantBound(), 0, "pass"},
		{"needs_improvement", linearBound(), 0, "needs_improvement"},
		{"inconclusive", analysis.Bound{}, 0, "inconclusive"},
		{"type gap keeps a pass from certifying", constantBound(), 1, "inconclusive"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			summary := run(t, selectedBudget(), []complexityqa.Declaration{{
				File: "a.go", Line: 3, Name: "Answer", Bound: testCase.bound, Reason: "a reason",
			}}, 0, testCase.typeGaps)
			report := checkreport.New(summary, false, nil)
			if report.Outcome != testCase.want {
				t.Errorf("outcome = %q, want %q", report.Outcome, testCase.want)
			}
			if report.TypeGaps != testCase.typeGaps {
				t.Errorf("type_gaps = %d, want %d", report.TypeGaps, testCase.typeGaps)
			}
			if !strings.Contains(marshal(t, report), `"outcome":"`+testCase.want+`"`) {
				t.Errorf("JSON does not carry outcome %q: %s", testCase.want, marshal(t, report))
			}
		})
	}
	// The pass case counts one evaluated, within, established declaration.
	summary := run(t, selectedBudget(), []complexityqa.Declaration{{
		File: "a.go", Line: 3, Name: "Answer", Bound: constantBound(),
	}}, 0, 0)
	report := checkreport.New(summary, false, nil)
	if report.Counts.Evaluated != 1 || report.Counts.Within != 1 || report.Counts.Established != 1 {
		t.Errorf("pass counts = %+v", report.Counts)
	}
}

// TestBudgetKinds covers both budget names the report states.
func TestBudgetKinds(t *testing.T) {
	declaration := complexityqa.Declaration{File: "a.go", Line: 3, Name: "Answer", Bound: constantBound()}
	none := checkreport.New(run(t, complexityqa.Budget{}, []complexityqa.Declaration{declaration}, 0, 0), false, nil)
	if none.Budget != "none" {
		t.Errorf("budget = %q, want %q", none.Budget, "none")
	}
	if none.Findings[0].Verdict != "inconclusive" {
		t.Errorf("verdict without a budget = %q, want %q", none.Findings[0].Verdict, "inconclusive")
	}
	constantReport := checkreport.New(run(t, selectedBudget(), []complexityqa.Declaration{declaration}, 0, 0), false, nil)
	if constantReport.Budget != "constant" {
		t.Errorf("budget = %q, want %q", constantReport.Budget, "constant")
	}
	if constantReport.Findings[0].Verdict != "within" {
		t.Errorf("verdict with a constant budget = %q, want %q", constantReport.Findings[0].Verdict, "within")
	}
}

// TestFindingTimeAndEscaping pins the time object of a two-size finding, the
// method name as supplied, and JSON escaping of reason text.
func TestFindingTimeAndEscaping(t *testing.T) {
	summary := run(t, selectedBudget(), []complexityqa.Declaration{
		{File: "a.go", Line: 8, Name: "(T).Run", Bound: nestedBound(), Reason: "nested ranges"},
		{File: "a.go", Line: 20, Name: "Mystery", Bound: analysis.Bound{}, Reason: "has \"quote\" and\nnewline"},
	}, 0, 0)
	report := checkreport.New(summary, false, nil)
	finding := report.Findings[0]
	if finding.Name != "(T).Run" || finding.File != "a.go" || finding.Line != 8 {
		t.Errorf("finding identity = %+v", finding)
	}
	if finding.Verdict != "over" {
		t.Errorf("verdict = %q, want %q", finding.Verdict, "over")
	}
	// The measured time states the nested class and both sizes, distinct from
	// the verdict the budget comparison reached.
	const wantTime = `{"kind":"theta","growth":"nested","expression":"1 + n·(m + 1)","certainty":"established",` +
		`"dimensions":[{"name":"xs","symbol":"n","definition":"n = len(xs)"},` +
		`{"name":"ys","symbol":"m","definition":"m = len(ys)"}],"assumptions":[],` +
		`"evidence":["the body holds exactly one pair of nested slice ranges and the rules proved it"]}`
	if got := marshal(t, finding.Time); got != wantTime {
		t.Errorf("time JSON =\n%s\nwant\n%s", got, wantTime)
	}
	const wantReason = `"reason":"has \"quote\" and\nnewline"`
	if !strings.Contains(marshal(t, report.Findings[1]), wantReason) {
		t.Errorf("finding JSON does not escape the reason as %s: %s", wantReason, marshal(t, report.Findings[1]))
	}
}

// TestConditionalVersusUnknown keeps a conditional bound's stated assumptions
// and growth visible while its verdict stays inconclusive, and states an
// unsupported bound as unknown everywhere with empty arrays.
func TestConditionalVersusUnknown(t *testing.T) {
	summary := run(t, selectedBudget(), []complexityqa.Declaration{
		{File: "a.go", Line: 5, Name: "Halve", Bound: triangularBound(), Reason: "dependent pair"},
		{File: "a.go", Line: 9, Name: "Mystery", Bound: analysis.Bound{}},
	}, 0, 0)
	report := checkreport.New(summary, false, nil)
	conditional, unknown := report.Findings[0], report.Findings[1]
	if conditional.Verdict != "inconclusive" {
		t.Errorf("conditional verdict = %q, want %q", conditional.Verdict, "inconclusive")
	}
	if conditional.Time.Growth != "triangular" || conditional.Time.Certainty != "conditional" {
		t.Errorf("conditional time = %+v", conditional.Time)
	}
	if len(conditional.Time.Assumptions) != 1 || conditional.Time.Assumptions[0] != triangularPrecondition {
		t.Errorf("conditional assumptions = %+v", conditional.Time.Assumptions)
	}
	if !strings.Contains(conditional.Reason, "conditional bound") {
		t.Errorf("conditional reason = %q", conditional.Reason)
	}
	const wantUnknown = `{"kind":"unknown","growth":"unknown","expression":"","certainty":"unknown",` +
		`"dimensions":[],"assumptions":[],"evidence":[]}`
	if got := marshal(t, unknown.Time); got != wantUnknown {
		t.Errorf("unknown time JSON = %s, want %s", got, wantUnknown)
	}
	if unknown.Verdict != "inconclusive" || unknown.Reason != "no supported bound" {
		t.Errorf("unknown finding = %+v", unknown)
	}
	if report.Counts.Conditional != 1 || report.Counts.Unknown != 1 {
		t.Errorf("counts = %+v", report.Counts)
	}
}

// TestSkippedAndPartial covers a wholly skipped declaration and a partially
// checked one: the statement tally, the excluded and assessed lists in source
// order, the missing statement, and the declaration's own time kept distinct
// from any verdict.
func TestSkippedAndPartial(t *testing.T) {
	skipped := complexityqa.Declaration{
		File: "a.go", Line: 10, Name: "(T).Dump", Bound: linearBound(),
		Skip: complexityqa.Skip{Whole: true, Line: 7, Reason: "debug aid"},
	}
	partial := complexityqa.Declaration{
		File: "a.go", Line: 14, Name: "Sum", Bound: linearBound(),
		Skip: complexityqa.Skip{Excluded: []complexityqa.Excluded{{Line: 20, Reason: "intentional"}}},
		Statements: []complexityqa.Statement{
			{Line: 20, Bound: linearBound(), Reason: "excluded", Excluded: true},
			{Line: 21, Bound: constantBound(), Reason: "constant work"},
			{Line: 22, Bound: linearBound(), Reason: "a range loop"},
			{Line: 23, Missing: true, Reason: "no rule applies"},
		},
	}
	summary := run(t, selectedBudget(), []complexityqa.Declaration{skipped, partial}, 0, 0)
	report := checkreport.New(summary, false, nil)

	if len(report.Skipped) != 1 {
		t.Fatalf("skipped = %+v, want one entry", report.Skipped)
	}
	wantSkipped := checkreport.Skipped{File: "a.go", Name: "(T).Dump", Line: 10, DirectiveLine: 7, Reason: "debug aid"}
	if report.Skipped[0] != wantSkipped {
		t.Errorf("skipped entry = %+v, want %+v", report.Skipped[0], wantSkipped)
	}

	if report.Statements != (checkreport.Statements{Total: 3, Within: 1, Over: 1, Missing: 1, Excluded: 1}) {
		t.Errorf("statements = %+v", report.Statements)
	}
	if report.Outcome != "needs_improvement" {
		t.Errorf("outcome = %q, want %q", report.Outcome, "needs_improvement")
	}
	if len(report.Partial) != 1 {
		t.Fatalf("partial = %+v, want one entry", report.Partial)
	}
	entry := report.Partial[0]
	if entry.File != "a.go" || entry.Name != "Sum" || entry.Line != 14 {
		t.Errorf("partial identity = %+v", entry)
	}
	if entry.Time.Growth != "linear" || entry.Time.Expression != "1 + n" {
		t.Errorf("partial declaration time = %+v", entry.Time)
	}
	if len(entry.Excluded) != 1 || entry.Excluded[0].Line != 20 || entry.Excluded[0].Reason != "intentional" {
		t.Errorf("excluded = %+v", entry.Excluded)
	}
	if len(entry.Assessed) != 3 {
		t.Fatalf("assessed = %+v, want three entries", entry.Assessed)
	}
	if entry.Assessed[0].Line != 21 || entry.Assessed[0].Verdict != "within" || entry.Assessed[0].Time.Growth != "constant" {
		t.Errorf("assessed[0] = %+v", entry.Assessed[0])
	}
	if entry.Assessed[1].Line != 22 || entry.Assessed[1].Verdict != "over" || entry.Assessed[1].Time.Growth != "linear" {
		t.Errorf("assessed[1] = %+v", entry.Assessed[1])
	}
	missing := entry.Assessed[2]
	if missing.Line != 23 || missing.Verdict != "missing" {
		t.Errorf("missing statement = %+v", missing)
	}
	const wantUnknown = `{"kind":"unknown","growth":"unknown","expression":"","certainty":"unknown",` +
		`"dimensions":[],"assumptions":[],"evidence":[]}`
	if got := marshal(t, missing.Time); got != wantUnknown {
		t.Errorf("missing time JSON = %s, want %s", got, wantUnknown)
	}
}

// TestNoInputMutation proves the report shares no mutable state with its
// inputs: mutating the report leaves the summary identical, and mutating the
// summary or the files afterward leaves the report identical.
func TestNoInputMutation(t *testing.T) {
	summary := run(t, selectedBudget(), []complexityqa.Declaration{
		{File: "a.go", Line: 3, Name: "Answer", Bound: nestedBound(), Reason: "nested"},
		{File: "a.go", Line: 9, Name: "Dump", Bound: linearBound(),
			Skip: complexityqa.Skip{Whole: true, Line: 7, Reason: "debug aid"}},
	}, 0, 0)
	files := []checkreport.File{{Path: "a.go", Selected: true}}
	before := marshal(t, summary)
	report := checkreport.New(summary, false, files)

	report.Files[0].Path = "mutated"
	report.Findings[0].Name = "mutated"
	report.Findings[0].Time.Evidence[0] = "mutated"
	report.Findings[0].Time.Dimensions[0].Name = "mutated"
	report.Skipped[0].Reason = "mutated"
	if after := marshal(t, summary); after != before {
		t.Errorf("summary changed after mutating the report:\nbefore %s\nafter %s", before, after)
	}

	// A fresh report, so the input-mutation checks below start from a clean one.
	fresh := checkreport.New(summary, false, files)
	origEvidence := summary.Findings[0].Declaration.Bound.Evidence[0]
	summary.Findings[0].Declaration.Bound.Evidence[0] = "mutated"
	files[0].Path = "mutated"
	if fresh.Findings[0].Time.Evidence[0] != origEvidence {
		t.Errorf("report evidence aliases the summary: %q", fresh.Findings[0].Time.Evidence[0])
	}
	if fresh.Files[0].Path != "a.go" {
		t.Errorf("report files alias the caller's slice: %q", fresh.Files[0].Path)
	}
}

func TestSequentialAndConditionalCounts(t *testing.T) {
	sum := nestedBound()
	sum.Growth = analysis.GrowthSequentialRanges
	sum.Expression = "1 + n + m"
	sum.Evidence = []string{"each slice is traversed once in sequence"}
	calls := []complexityqa.Declaration{
		{File: "a.go", Line: 2, Name: "func Add", Bound: sum},
		{File: "a.go", Line: 9, Name: "func Pairs", Bound: triangularBound()},
	}
	summary := run(t, selectedBudget(), calls, 0, 0)
	r := checkreport.New(summary, false, []checkreport.File{{Path: "a.go", Selected: true}})
	if r.Counts.Over != 1 || r.Counts.Within != 0 || r.Counts.Inconclusive != 1 || r.Counts.Conditional != 1 ||
		r.Findings[0].Time.Growth != "sequential" || r.Findings[0].Time.Expression != sum.Expression {
		t.Fatalf("sequential traversal and conditional pair: %+v", r)
	}
	r.Findings[1].Time.Assumptions[0] = "changed"
	if summary.Findings[1].Declaration.Bound.Assumptions[0] != triangularPrecondition {
		t.Fatal("changing the output changed the assumptions on the input")
	}
}
