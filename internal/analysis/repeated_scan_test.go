package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

const repeatedScanSum = `func sum(items []int) int {
	s := 0
	for _, v := range items {
		s += v
	}
	return s
}
`

// repeatedCaller builds the accepted shape with the loop limit spelled as given.
func repeatedCaller(limit string) string {
	return `func SumMany(xs []int) int {
	total := 0
	for i := 0; i < ` + limit + `; i++ {
		total += sum(xs)
	}
	return total
}`
}

func TestRepeatedScanCosts(t *testing.T) {
	src := "package demo\n" + repeatedScanSum + "\n" + repeatedCaller("8")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatal(report.TypeErrors)
	}
	dim := analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}
	for label, result := range map[string]analysis.Result{
		"declaration": declarationOf(t, report, "SumMany"),
		"loop":        onlyResultAt(t, report, src, "for i := 0", analysis.TargetStatement, ""),
		"addition":    onlyResultAt(t, report, src, "total += sum(xs)", analysis.TargetStatement, ""),
		"call":        onlyResultAt(t, report, src, "sum(xs)", analysis.TargetExpression, ""),
	} {
		if describeBound(result) != linearBound || result.Time.Dimension != dim || carriesAForeignFact(result) {
			t.Errorf("%s: unexpected cost or unrelated evidence: %+v", label, result)
		}
		multiple := strings.Contains(result.Reason, "8") || containsEvidence(result.Time.Evidence, "8")
		if multiple != (label == "loop" || label == "declaration") {
			t.Errorf("%s: wrong pass count: %s %v", label, result.Reason, result.Time.Evidence)
		}
	}
	for _, anchor := range []string{"total := 0", "return total"} {
		result := onlyResultAt(t, report, src, anchor, analysis.TargetStatement, "")
		if describeBound(result) != establishedBound {
			t.Errorf("%s: %s", anchor, describeBound(result))
		}
	}
}

func TestRepeatedScanLimits(t *testing.T) {
	for _, limit := range []string{"1", "0x10", "2_5", "0o10", "0", "0x0", "00", "0_0", "K", "len(xs)", "-1"} {
		src := "package demo\nconst K = 8\n" + repeatedScanSum + "\n" + repeatedCaller(limit)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", limit, report.TypeErrors)
		}
		want := boundUnknown
		switch limit {
		case "1", "0x10", "2_5", "0o10":
			want = linearBound
		}
		if got := describeBound(declarationOf(t, report, "SumMany")); got != want {
			t.Errorf("limit %s: got %s, want %s", limit, got, want)
		}
	}
}

// TestRepeatedScanGuardSpelling covers the repeated scan's fixed-count header in both
// strict spellings and in the post statement's other spellings of one step.
//
// Reasoning: `i < 8` and `8 > i` test the same strict upper bound, so both spellings
// fix the same positive pass count and the declaration keeps the same linear bound. A post
// of `i += 1` advances the same fresh index by one and keeps that bound, while `i = i + 2`
// is a different stride and admits nothing.
func TestRepeatedScanGuardSpelling(t *testing.T) {
	for _, testCase := range []struct {
		from, to string
		want     string
	}{
		{"i < 8", "i < 8", linearBound},
		{"i < 8", "8 > i", linearBound},
		{"i < 8", "8 >= i", boundUnknown},
		{"i < 8", "8 < i", boundUnknown},
		{"i++", "i += 1", linearBound},
		{"i++", "i = 1 + i", linearBound},
		{"i++", "i = i + 2", boundUnknown},
	} {
		src := "package demo\n" + repeatedScanSum + "\n" +
			strings.Replace(repeatedCaller("8"), testCase.from, testCase.to, 1)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", testCase.to, report.TypeErrors)
		}
		if got := describeBound(declarationOf(t, report, "SumMany")); got != testCase.want {
			t.Errorf("%s -> %s: got %s, want %s", testCase.from, testCase.to, got, testCase.want)
		}
	}
}

func TestRepeatedScanRefusals(t *testing.T) {
	const helpers = `
var shared []int
func wrap(x []int) int { return sum(x) }
func cond(x []int) int { s:=0; for i:=0;i<len(x);i++ { s+=x[i] };return s }
type box struct{}
`
	for _, tc := range []struct{ from, to, call string }{
		{"total := 0", "total := 1", "sum(xs)"},
		{"return total", "return total+1", "sum(xs)"},
		{"total +=", "total = total +", "sum(xs)"},
		{"total +=", "total *=", "sum(xs)"},
		{"total +=", "i +=", "sum(xs)"},
		{"i++", "i += 2", "sum(xs)"},
		{"i < 8", "i <= 8", "sum(xs)"},
		{"sum(xs)", "sum(xs);total++", "sum(xs)"},
		{"sum(xs)", "sum(xs[:])", "sum(xs[:])"},
		{"sum(xs)", "sum(shared)", "sum(shared)"},
		{"func SumMany", "func (b box) SumMany", "sum(xs)"},
		{"sum(xs)", "wrap(xs)", "wrap(xs)"},
		{"sum(xs)", "cond(xs)", "cond(xs)"},
		{"sum(xs)", "SumMany(xs)", "SumMany(xs)"},
	} {
		src := "package demo\n" + repeatedScanSum + helpers + strings.Replace(repeatedCaller("8"), tc.from, tc.to, 1)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", tc.to, report.TypeErrors)
		}
		call := onlyResultAt(t, report, src, tc.call, analysis.TargetExpression, "")
		if call.Time.Supported() || declarationOf(t, report, "SumMany").Time.Supported() {
			t.Errorf("%q admitted an unproved scan", tc.to)
		}
	}
}

func TestRepeatedScanAcrossFiles(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("a.go", repeatedScanSum),
		packageInput("b.go", strings.ReplaceAll(repeatedCaller("8"), "xs", "n")),
	})
	reports := packageReports(t, files, set)
	result := declarationOf(t, reports[1], "SumMany")
	if got := describeBound(result); got != "Θ(1 + m)/established" {
		t.Errorf("SumMany: %s, want the caller's size m", got)
	}
}
