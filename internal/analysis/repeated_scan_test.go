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
// in any of Go's spellings, and a positive named integer constant, fix the same pass
// count, while a zero or negative bound, a rune spelling and a count too large for int
// admit nothing.
func TestRepeatedScanBareLimits(t *testing.T) {
	for _, limit := range []string{"1", "8", "0x10", "2_5", "0o10", "K", "0", "0x0", "00", "0_0", "len(ys)",
		"-1", "'a'"} {
		src := "package demo\nconst K = 8\nvar ys []int\n" + repeatedScanSum + "\n" + bareCaller(limit)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", limit, report.TypeErrors)
		}
		want := boundUnknown
		switch limit {
		case "1", "8", "0x10", "2_5", "0o10", "K":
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
	for _, limit := range []string{"1", "0x10", "2_5", "0o10", "K", "0", "0x0", "00", "0_0", "len(xs)", "-1"} {
		src := "package demo\nconst K = 8\n" + repeatedScanSum + "\n" + repeatedCaller(limit)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", limit, report.TypeErrors)
		}
		want := boundUnknown
		switch limit {
		case "1", "0x10", "2_5", "0o10", "K":
			want = linearBound
		}
		if got := describeBound(declarationOf(t, report, "SumMany")); got != want {
			t.Errorf("limit %s: got %s, want %s", limit, got, want)
		}
	}
}

// TestRepeatedScanNamedCounts covers the named constant bound under both headers. A
// positive named integer constant fixes the same pass count as the literal it spells,
// and the record states that count in decimal: the constant's own expression, such as
// 2 * 4, never reaches the report, and a count other than eight, such as a computed
// 3 * 5, is stated as its decimal result so the record cannot hardcode one count. The
// constant may be computed, declared as int or as an alias of it, and the count is the
// declaration's value, fixed without regard to the input's length, while the call and
// the addition keep the one scan each.
func TestRepeatedScanNamedCounts(t *testing.T) {
	for _, testCase := range []struct{ decl, header, loop, want string }{
		{"const Passes = 2 * 4", repeatedCaller("Passes"), "for i := 0", "8"},
		{"const Passes = 3 * 5", repeatedCaller("Passes"), "for i := 0", "15"},
		{"const Passes int = 8", repeatedCaller("Passes"), "for i := 0", "8"},
		{"const Passes = 2 * 4", strings.Replace(repeatedCaller("Passes"), "i < Passes", "Passes > i", 1),
			"for i := 0", "8"},
		{"const Passes = 2 * 4", bareCaller("Passes"), "for range Passes", "8"},
		{"const Passes int = 8", bareCaller("Passes"), "for range Passes", "8"},
		{"type count = int\nconst Passes count = 8", bareCaller("Passes"), "for range Passes", "8"},
		{"const Passes = 9223372036854775807", bareCaller("Passes"), "for range Passes", "9223372036854775807"},
	} {
		src := "package demo\n" + testCase.decl + "\n" + repeatedScanSum + "\n" + testCase.header
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", testCase.decl, report.TypeErrors)
		}
		for label, result := range map[string]analysis.Result{
			"declaration": declarationOf(t, report, "SumMany"),
			"loop":        onlyResultAt(t, report, src, testCase.loop, analysis.TargetStatement, ""),
			"addition":    onlyResultAt(t, report, src, "total += sum(xs)", analysis.TargetStatement, ""),
			"call":        onlyResultAt(t, report, src, "sum(xs)", analysis.TargetExpression, ""),
		} {
			if describeBound(result) != linearBound {
				t.Errorf("%s: %s: unexpected cost: %+v", testCase.decl, label, result)
			}
			counted := strings.Contains(result.Reason, testCase.want) ||
				containsEvidence(result.Time.Evidence, testCase.want)
			if counted != (label == "loop" || label == "declaration") {
				t.Errorf("%s: %s: wrong pass count %q: %s %v", testCase.decl, label, testCase.want,
					result.Reason, result.Time.Evidence)
			}
		}
	}
}

// TestRepeatedScanNamedCountRefusals covers the named constant bound's near misses. A
// bound that is not a positive untyped int or int constant leaves the declaration
// unknown: a zero count, a count past MaxInt, a wider or named integer type, a rune,
// an untyped float, a negative, a variable, inline arithmetic at the bound and a
// counter that shadows the constant each admit nothing. Every case states its own
// typing, so the well typed refusals are checked as such and the one count too large
// for int stays apart as ill typed.
func TestRepeatedScanNamedCountRefusals(t *testing.T) {
	for _, testCase := range []struct {
		decl, caller string
		illTyped     bool
	}{
		{"const Passes = 0", repeatedCaller("Passes"), false},
		{"const Passes = -8", repeatedCaller("Passes"), false},
		{"const Passes = 'a'", repeatedCaller("Passes"), false},
		{"const Passes = 8.0", repeatedCaller("Passes"), false},
		{"", repeatedCaller("2 * 4"), false},
		{"var Passes = 8", repeatedCaller("Passes"), false},
		{"const Passes = 0", bareCaller("Passes"), false},
		{"const Passes int64 = 8", bareCaller("Passes"), false},
		{"const Passes rune = 'a'", bareCaller("Passes"), false},
		{"var Passes = 8", bareCaller("Passes"), false},
		{"const Passes = 9223372036854775808", bareCaller("Passes"), true},
	} {
		src := "package demo\n" + testCase.decl + "\n" + repeatedScanSum + "\n" + testCase.caller
		report, _ := analyzeSource(t, src)
		if report.IllTyped != testCase.illTyped {
			t.Errorf("%s %s: ill typed = %t, want %t: %v", testCase.decl, testCase.caller,
				report.IllTyped, testCase.illTyped, report.TypeErrors)
		}
		if got := describeBound(declarationOf(t, report, "SumMany")); got != boundUnknown {
			t.Errorf("%s: got %s, want %s", testCase.decl, got, boundUnknown)
		}
	}
	// A name that shadows the constant at the bound resolves to the shadowing variable,
	// not the constant, so neither header names a count: the counted loop's own index
	// shadows the package constant i, and the bare header's bound is shadowed by the
	// accumulator the body declares. Both bodies keep the three-statement shape, so the
	// refusal comes from the bound's object, not the header's shape.
	for _, source := range []string{
		"package demo\nconst i = 8\n" + repeatedScanSum + repeatedCaller("i"),
		"package demo\nconst total = 8\n" + repeatedScanSum + bareCaller("total"),
	} {
		report, _ := analyzeSource(t, source)
		if report.IllTyped {
			t.Fatal(report.TypeErrors)
		}
		if got := describeBound(declarationOf(t, report, "SumMany")); got != boundUnknown {
			t.Errorf("shadowed constant: got %s, want %s", got, boundUnknown)
		}
	}
}

// TestRepeatedScanNamedCountAcrossFiles resolves a named constant declared in a sibling
// file of the same selection, for both headers, and states the bound in each caller's
// own size. The same bare caller analyzed in isolation has no declaration for the
// constant in its own file, so it stays unknown there.
func TestRepeatedScanNamedCountAcrossFiles(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("a.go", repeatedScanSum+"const Passes = 2 * 4"),
		packageInput("b.go", strings.ReplaceAll(repeatedCaller("Passes"), "xs", "n")),
		packageInput("c.go", strings.ReplaceAll(strings.ReplaceAll(bareCaller("Passes"), "SumMany", "PassRange"),
			"xs", "n")),
	})
	reports := packageReports(t, files, set)
	for _, want := range []struct {
		index int
		name  string
	}{{1, "SumMany"}, {2, "PassRange"}} {
		if got := describeBound(declarationOf(t, reports[want.index], want.name)); got != "Θ(1 + m)/established" {
			t.Errorf("%s: %s, want the caller's size m", want.name, got)
		}
	}
	// Isolated, the constant has no declaration in the caller's own file, the file is
	// ill typed and the proof does not reach.
	singleReport, _ := analyzeSource(t, "package demo\n"+repeatedScanSum+"\n"+bareCaller("Passes"))
	if !singleReport.IllTyped {
		t.Error("isolated caller: want the undeclared constant to be ill typed")
	}
	if got := describeBound(declarationOf(t, singleReport, "SumMany")); got != boundUnknown {
		t.Errorf("isolated caller: got %s, want %s", got, boundUnknown)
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

// countdownCaller builds the accepted shape with a descending loop header, so
// the header alone varies between rows.
func countdownCaller(loop string) string {
	return `func SumMany(xs []int) int {
	total := 0
	` + loop + ` {
		total += sum(xs)
	}
	return total
}`
}

// TestRepeatedScanCountdown covers the repeated scan's descending header: a
// fresh index that starts at the fixed count and counts down by one through
// one of the four positive guards and one of the three one-step decrements.
// The loop and the declaration keep the same linear bound as the ascending
// header and state the same decimal count, and the loop's own evidence words
// the descent — never the ascending index's wording.
func TestRepeatedScanCountdown(t *testing.T) {
	dim := analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}
	for _, testCase := range []struct{ decl, loop, count string }{
		{"", "for i := 8; i > 0; i--", "8"},
		{"", "for i := 8; 0 < i; i--", "8"},
		{"", "for i := 8; i >= 1; i--", "8"},
		{"", "for i := 8; 1 <= i; i--", "8"},
		{"", "for i := 8; i > 0; i -= 1", "8"},
		{"", "for i := 8; i > 0; i = i - 1", "8"},
		{"const Passes = 2 * 4", "for i := Passes; i > 0; i--", "8"},
		{"", "for i := 9223372036854775807; i > 0; i--", "9223372036854775807"},
	} {
		src := "package demo\n" + testCase.decl + "\n" + repeatedScanSum + "\n" + countdownCaller(testCase.loop)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", testCase.loop, report.TypeErrors)
		}
		for label, result := range map[string]analysis.Result{
			"declaration": declarationOf(t, report, "SumMany"),
			"loop":        onlyResultAt(t, report, src, "for i :=", analysis.TargetStatement, ""),
			"addition":    onlyResultAt(t, report, src, "total += sum(xs)", analysis.TargetStatement, ""),
			"call":        onlyResultAt(t, report, src, "sum(xs)", analysis.TargetExpression, ""),
		} {
			if describeBound(result) != linearBound || result.Time.Dimension != dim ||
				carriesAForeignFact(result) || len(result.Time.Assumptions) != 0 {
				t.Errorf("%s: %s: unexpected cost or unrelated evidence: %+v", testCase.loop, label, result)
			}
			counted := strings.Contains(result.Reason, testCase.count) ||
				containsEvidence(result.Time.Evidence, testCase.count)
			if counted != (label == "loop" || label == "declaration") {
				t.Errorf("%s: %s: wrong pass count %q: %s %v", testCase.loop, label, testCase.count,
					result.Reason, result.Time.Evidence)
			}
		}
		evidence := strings.Join(onlyResultAt(t, report, src, "for i :=", analysis.TargetStatement, "").
			Time.Evidence, " ")
		if !strings.Contains(evidence, "counts down by one") || strings.Contains(evidence, "advances by one") ||
			strings.Contains(evidence, "starts at zero") {
			t.Errorf("%s: the loop does not word its descent: %s", testCase.loop, evidence)
		}
	}
}

// TestRepeatedScanCountdownSingleCall keeps the descending header's figures
// grammatical at the smallest count: a count of one reads as one pass and one
// decrement, never as "1 passes" or "1 decrements", and the guard checks stay the
// mathematical 1 + 1.
func TestRepeatedScanCountdownSingleCall(t *testing.T) {
	dim := analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}
	src := "package demo\n" + repeatedScanSum + "\n" + countdownCaller("for i := 1; i > 0; i--")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatal(report.TypeErrors)
	}
	whole := declarationOf(t, report, "SumMany")
	if describeBound(whole) != linearBound || carriesAForeignFact(whole) ||
		len(whole.Time.Assumptions) != 0 {
		t.Fatalf("declaration: %s\n  reason: %s", describeBound(whole), whole.Reason)
	}
	loop := onlyResultAt(t, report, src, "for i := 1", analysis.TargetStatement, "")
	if describeBound(loop) != linearBound || loop.Time.Dimension != dim || carriesAForeignFact(loop) ||
		len(loop.Time.Assumptions) != 0 {
		t.Fatalf("loop: %+v", loop)
	}
	evidence := strings.Join(loop.Time.Evidence, " ")
	if !strings.Contains(evidence, "one pass") || !strings.Contains(evidence, "one decrement") ||
		!strings.Contains(evidence, "1 + 1 guard checks") ||
		strings.Contains(evidence, "1 passes") || strings.Contains(evidence, "1 decrements") {
		t.Errorf("the loop does not read as one pass and one decrement: %s", evidence)
	}
}

// TestRepeatedScanCountdownRefusals covers the descending header's near misses:
// a zero count, which skips every scan, a dynamic bound at the start, a post
// that ascends, an ascending guard over a descending start, a stride other than
// one, guards that are not exactly the positive integers, a start that is not a
// constant, and a body that writes the index instead of the accumulator. Each
// leaves the declaration unknown.
func TestRepeatedScanCountdownRefusals(t *testing.T) {
	for _, testCase := range []struct{ decl, caller string }{
		{"", countdownCaller("for i := 0; i > 0; i--")},
		{"", countdownCaller("for i := -8; i > 0; i--")},
		{"", countdownCaller("for i := len(xs); i > 0; i--")},
		{"", countdownCaller("for i := 8; i > 0; i++")},
		{"", countdownCaller("for i := 0; i < 8; i--")},
		{"", countdownCaller("for i := 8; i > 0; i -= 2")},
		{"", countdownCaller("for i := 8; i > 1; i--")},
		{"", countdownCaller("for i := 8; i >= 0; i--")},
		{"var Passes = 8", countdownCaller("for i := Passes; i > 0; i--")},
		{"", strings.Replace(countdownCaller("for i := 8; i > 0; i--"),
			"total += sum(xs)", "i += sum(xs)", 1)},
	} {
		src := "package demo\n" + testCase.decl + "\n" + repeatedScanSum + "\n" + testCase.caller
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", testCase.caller, report.TypeErrors)
		}
		whole := declarationOf(t, report, "SumMany")
		if got := describeBound(whole); got != boundUnknown {
			t.Errorf("%s: got %s, want %s\n  reason: %s", testCase.caller, got, boundUnknown, whole.Reason)
		}
	}
}

// TestRepeatedScanCountdownTwoPasses keeps the two-pass record honest under a
// descending header: the declaration states the calls and the two full
// traversals of one call apart, the loop keeps its own descent wording, and
// neither level multiplies the calls by the passes.
func TestRepeatedScanCountdownTwoPasses(t *testing.T) {
	dim := analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}
	for _, testCase := range []struct{ loop, count, doubled string }{
		{"for i := 8; i > 0; i--", "8", "16"},
		{"for i := 9223372036854775807; i > 0; i--", "9223372036854775807", "18446744073709551614"},
	} {
		caller := strings.Replace(countdownCaller(testCase.loop), "sum(xs)", "twice(xs)", 1)
		src := "package demo\n" + scanTwice + "\n" + caller
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatal(report.TypeErrors)
		}
		for label, result := range map[string]analysis.Result{
			"declaration": declarationOf(t, report, "SumMany"),
			"loop":        onlyResultAt(t, report, src, "for i :=", analysis.TargetStatement, ""),
			"addition":    onlyResultAt(t, report, src, "total += twice(xs)", analysis.TargetStatement, ""),
			"call":        onlyResultAt(t, report, src, "twice(xs)", analysis.TargetExpression, ""),
		} {
			if describeBound(result) != linearBound || result.Time.Dimension != dim || carriesAForeignFact(result) {
				t.Errorf("%s: %s: unexpected cost or unrelated evidence: %+v", testCase.loop, label, result)
			}
			if !strings.Contains(result.Reason, "two full") {
				t.Errorf("%s: %s: the reason does not name the two passes: %s", testCase.loop, label, result.Reason)
			}
			if strings.Contains(result.Reason, testCase.doubled) ||
				containsEvidence(result.Time.Evidence, testCase.doubled) {
				t.Errorf("%s: %s: the record multiplies the calls by the passes: %s %v",
					testCase.loop, label, result.Reason, result.Time.Evidence)
			}
			counted := strings.Contains(result.Reason, testCase.count) ||
				containsEvidence(result.Time.Evidence, testCase.count)
			if counted != (label == "loop" || label == "declaration") {
				t.Errorf("%s: %s: wrong call count: %s %v", testCase.loop, label, result.Reason, result.Time.Evidence)
			}
		}
		whole := declarationOf(t, report, "SumMany")
		if !strings.Contains(whole.Reason, testCase.count+" calls with two full traversals each") {
			t.Errorf("%s: the declaration does not spell the calls and the passes apart: %s",
				testCase.loop, whole.Reason)
		}
		evidence := strings.Join(onlyResultAt(t, report, src, "for i :=", analysis.TargetStatement, "").
			Time.Evidence, " ")
		if !strings.Contains(evidence, "counts down by one") {
			t.Errorf("%s: the loop does not word its descent: %s", testCase.loop, evidence)
		}
	}
}
