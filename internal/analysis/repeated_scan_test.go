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

// bareCaller builds the same proof from the bare integer range header, which names no
// index, with the zeroed accumulator written as `var total int`.
func bareCaller(limit string) string {
	return `func SumMany(xs []int) int {
	var total int
	for range ` + limit + ` {
		total += sum(xs)
	}
	return total
}`
}

// TestRepeatedScanCosts covers both accepted headers, and both zeroed accumulator
// spellings, over all four scopes. Each scope reports the one scan's own linear cost, the
// pass count reaches the declaration and the loop alone, and no scope picks up an
// unrelated count, trip or storage fact.
func TestRepeatedScanCosts(t *testing.T) {
	for _, header := range []struct{ caller, prelude, loop string }{
		{repeatedCaller("8"), "total := 0", "for i := 0"},
		{strings.Replace(repeatedCaller("8"), "total := 0", "var total int", 1), "var total int", "for i := 0"},
		{bareCaller("8"), "var total int", "for range 8"},
		{strings.Replace(bareCaller("8"), "var total int", "total := 0", 1), "total := 0", "for range 8"},
	} {
		src := "package demo\n" + repeatedScanSum + "\n" + header.caller
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatal(report.TypeErrors)
		}
		dim := analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}
		for label, result := range map[string]analysis.Result{
			"declaration": declarationOf(t, report, "SumMany"),
			"loop":        onlyResultAt(t, report, src, header.loop, analysis.TargetStatement, ""),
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
		for _, anchor := range []string{header.prelude, "return total"} {
			result := onlyResultAt(t, report, src, anchor, analysis.TargetStatement, "")
			if describeBound(result) != establishedBound {
				t.Errorf("%s: %s", anchor, describeBound(result))
			}
		}
	}
}

// TestRepeatedScanBareLimits covers the bare header's count. A positive integer literal
// in any of Go's spellings fixes the same pass count, while a zero or negative bound, a
// rune spelling, a named constant and a count too large for int admit nothing.
func TestRepeatedScanBareLimits(t *testing.T) {
	for _, limit := range []string{"1", "8", "0x10", "2_5", "0o10", "0", "0x0", "00", "0_0", "K", "len(ys)",
		"-1", "'a'"} {
		src := "package demo\nconst K = 8\nvar ys []int\n" + repeatedScanSum + "\n" + bareCaller(limit)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", limit, report.TypeErrors)
		}
		want := boundUnknown
		switch limit {
		case "1", "8", "0x10", "2_5", "0o10":
			want = linearBound
		}
		if got := describeBound(declarationOf(t, report, "SumMany")); got != want {
			t.Errorf("limit %s: got %s, want %s", limit, got, want)
		}
	}
	// A count too large for int admits nothing, whatever the digits spell. 2^63 still
	// fits a uint64 count, which is why the header reads the resolved type as well as
	// the literal's own text.
	for _, limit := range []string{"9223372036854775808", "18446744073709551616"} {
		report, _ := analyzeSource(t, "package demo\n"+repeatedScanSum+"\n"+bareCaller(limit))
		if got := describeBound(declarationOf(t, report, "SumMany")); got != boundUnknown {
			t.Errorf("count %s: got %s, want %s", limit, got, boundUnknown)
		}
	}
}

// TestRepeatedScanBareRefusals covers the bare header's near misses. An argument that is
// not the caller's own slice and a helper whose traversal is conditional each leave all
// four scopes without a bound, so neither leaks the scan proof it was offered.
func TestRepeatedScanBareRefusals(t *testing.T) {
	const helpers = `
var other []int
func cond(x []int) int { s:=0; for i:=0;i<len(x);i++ { s+=x[i] };return s }
func pair(x []int) int { s:=0; for i:=0;i<len(x);i++ { s+=x[i] }; for i:=0;i<len(x);i++ { s+=x[i] };return s }
`
	for _, argument := range []string{"sum(other)", "cond(xs)", "pair(xs)"} {
		src := "package demo\n" + repeatedScanSum + helpers +
			strings.Replace(bareCaller("8"), "sum(xs)", argument, 1)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", argument, report.TypeErrors)
		}
		for label, result := range map[string]analysis.Result{
			"declaration": declarationOf(t, report, "SumMany"),
			"loop":        onlyResultAt(t, report, src, "for range 8", analysis.TargetStatement, ""),
			"addition":    onlyResultAt(t, report, src, "total += "+argument, analysis.TargetStatement, ""),
			"call":        onlyResultAt(t, report, src, argument, analysis.TargetExpression, ""),
		} {
			if result.Time.Supported() || len(result.Time.Evidence) != 0 {
				t.Errorf("%s: %s leaked a scan proof: %s", argument, label, result.Reason)
			}
		}
	}
}

// TestRepeatedScanMutatingHelper keeps both headers honest about an eligible helper that
// stores into the elements it visits. Such a scan is still proved, so both headers keep
// the bound, and neither scope may claim the contents stay as they were.
func TestRepeatedScanMutatingHelper(t *testing.T) {
	const bump = `func bump(xs []int) int {
	total := 0
	for i := range xs {
		xs[i]++
		total++
	}
	return total
}
`
	for _, entry := range []struct{ caller, loop string }{
		{repeatedCaller("8"), "for i := 0"},
		{bareCaller("8"), "for range 8"},
	} {
		src := "package demo\n" + bump + "\n" + strings.Replace(entry.caller, "sum(xs)", "bump(xs)", 1)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatal(report.TypeErrors)
		}
		loops, whole := onlyResultAt(t, report, src, entry.loop, analysis.TargetStatement, ""),
			declarationOf(t, report, "SumMany")
		if describeBound(loops) != linearBound || describeBound(whole) != linearBound {
			t.Fatalf("%s: a mutating helper lost the proof: %s and %s", entry.loop,
				describeBound(loops), describeBound(whole))
		}
		for label, result := range map[string]analysis.Result{"loop": loops, "declaration": whole} {
			if containsEvidence(result.Time.Evidence, "unchanged") {
				t.Errorf("%s: %s claims unchanged contents: %v", entry.loop, label, result.Time.Evidence)
			}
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

// twoPassCallers builds the repeated scan over the two-pass helper under both accepted
// headers, with the loop limit spelled as given.
func twoPassCallers(limit string) []struct{ caller, loop string } {
	return []struct{ caller, loop string }{
		{strings.ReplaceAll(repeatedCaller(limit), "sum(xs)", "twice(xs)"), "for i := 0"},
		{strings.ReplaceAll(bareCaller(limit), "sum(xs)", "twice(xs)"), "for range " + limit},
	}
}

// TestRepeatedScanTwoPasses covers a fixed number of calls to a helper the rules prove
// over two sequential traversals, under both headers. Every level names the passes of
// one call, and the loop and the declaration are the only levels that count the calls:
// the two counts are never multiplied into one number, so the record still states eight
// calls with two full traversals each rather than a product of them.
func TestRepeatedScanTwoPasses(t *testing.T) {
	dim := analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}
	for _, header := range twoPassCallers("8") {
		src := "package demo\n" + scanTwice + "\n" + header.caller
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatal(report.TypeErrors)
		}
		for label, result := range map[string]analysis.Result{
			"declaration": declarationOf(t, report, "SumMany"),
			"loop":        onlyResultAt(t, report, src, header.loop, analysis.TargetStatement, ""),
			"addition":    onlyResultAt(t, report, src, "total += twice(xs)", analysis.TargetStatement, ""),
			"call":        onlyResultAt(t, report, src, "twice(xs)", analysis.TargetExpression, ""),
		} {
			if describeBound(result) != linearBound || result.Time.Dimension != dim || carriesAForeignFact(result) {
				t.Errorf("%s: unexpected cost or unrelated evidence: %+v", label, result)
			}
			if !strings.Contains(result.Reason, "two full") {
				t.Errorf("%s: the reason does not name the two passes: %s", label, result.Reason)
			}
			if strings.Contains(result.Reason, "16") || containsEvidence(result.Time.Evidence, "16") {
				t.Errorf("%s: the record multiplies the calls by the passes: %s %v",
					label, result.Reason, result.Time.Evidence)
			}
			counts := strings.Contains(result.Reason, "8") || containsEvidence(result.Time.Evidence, "8")
			if counts != (label == "loop" || label == "declaration") {
				t.Errorf("%s: wrong call count: %s %v", label, result.Reason, result.Time.Evidence)
			}
		}
		if whole := declarationOf(t, report, "SumMany"); !strings.Contains(whole.Reason,
			"8 calls with two full traversals each") {
			t.Errorf("%s: the declaration does not spell the calls and the passes apart: %s",
				header.loop, whole.Reason)
		}
	}
}

// TestRepeatedScanTwoPassesSingleCall keeps the two-pass wording grammatical at the
// smallest count: a header of one reads as one call with two full traversals, never as
// "1 calls", and the two traversals of that call stay spelled apart from its count.
func TestRepeatedScanTwoPassesSingleCall(t *testing.T) {
	for _, header := range twoPassCallers("1") {
		src := "package demo\n" + scanTwice + "\n" + header.caller
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatal(report.TypeErrors)
		}
		whole := declarationOf(t, report, "SumMany")
		if describeBound(whole) != linearBound {
			t.Fatalf("%s: %s\n  reason: %s", header.loop, describeBound(whole), whole.Reason)
		}
		if !strings.Contains(whole.Reason, "one call with two full traversals costs") {
			t.Errorf("%s: the declaration does not read as one call: %s", header.loop, whole.Reason)
		}
		if strings.Contains(whole.Reason, "1 calls") {
			t.Errorf("%s: the declaration pluralizes one call: %s", header.loop, whole.Reason)
		}
		if !containsEvidence(whole.Time.Evidence, "the loop makes one call to twice") {
			t.Errorf("%s: the evidence does not count the one call: %v", header.loop, whole.Time.Evidence)
		}
	}
}

// TestRepeatedScanTwoPassesIntCeiling pins the upper int boundary of the two-pass
// proof. The strict header stops before it increments past MaxInt64, so that is the
// largest count either fixed header can hold: both keep the caller's established linear
// cost, state that exact decimal count of calls, and hold the two traversals of one call
// apart from it instead of multiplying them. One past MaxInt64 is not an int the checker
// accepts, so neither header admits a bound there.
func TestRepeatedScanTwoPassesIntCeiling(t *testing.T) {
	const ceiling, doubled = "9223372036854775807", "18446744073709551614"
	for _, header := range twoPassCallers(ceiling) {
		src := "package demo\n" + scanTwice + "\n" + header.caller
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", header.loop, report.TypeErrors)
		}
		whole := declarationOf(t, report, "SumMany")
		for label, result := range map[string]analysis.Result{
			"declaration": whole,
			"loop":        onlyResultAt(t, report, src, header.loop, analysis.TargetStatement, ""),
		} {
			if describeBound(result) != linearBound || carriesAForeignFact(result) {
				t.Errorf("%s: %s: unexpected cost or unrelated evidence: %+v", header.loop, label, result)
			}
			if counted := strings.Contains(result.Reason, ceiling) ||
				containsEvidence(result.Time.Evidence, ceiling); !counted {
				t.Errorf("%s: %s: the record drops the exact count: %s %v",
					header.loop, label, result.Reason, result.Time.Evidence)
			}
			if strings.Contains(result.Reason, doubled) || containsEvidence(result.Time.Evidence, doubled) {
				t.Errorf("%s: %s: the record multiplies the calls by the passes: %s %v",
					header.loop, label, result.Reason, result.Time.Evidence)
			}
		}
		if !strings.Contains(whole.Reason, ceiling+" calls with two full traversals each") {
			t.Errorf("%s: the declaration does not keep the passes apart from the count: %s",
				header.loop, whole.Reason)
		}
	}
	for _, header := range twoPassCallers("9223372036854775808") {
		report, _ := analyzeSource(t, "package demo\n"+scanTwice+"\n"+header.caller)
		whole := declarationOf(t, report, "SumMany")
		if got := describeBound(whole); got != boundUnknown {
			t.Errorf("%s over MaxInt64: got %s, want %s\n  reason: %s",
				header.loop, got, boundUnknown, whole.Reason)
		}
	}
}

// TestRepeatedScanAcrossFiles resolves the helper from a sibling file of the same
// selection, for both headers, and states the bound in each caller's own size.
func TestRepeatedScanAcrossFiles(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("a.go", repeatedScanSum),
		packageInput("b.go", strings.ReplaceAll(repeatedCaller("8"), "xs", "n")),
		packageInput("c.go", strings.ReplaceAll(strings.ReplaceAll(bareCaller("8"), "SumMany", "EightRange"),
			"xs", "n")),
	})
	reports := packageReports(t, files, set)
	for _, want := range []struct {
		index int
		name  string
	}{{1, "SumMany"}, {2, "EightRange"}} {
		if got := describeBound(declarationOf(t, reports[want.index], want.name)); got != "Θ(1 + m)/established" {
			t.Errorf("%s: %s, want the caller's size m", want.name, got)
		}
	}
}
