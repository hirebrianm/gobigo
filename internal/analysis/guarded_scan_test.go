package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// guardedFixture builds one file holding the proved scan helper, a direct forward of
// it, and the guarded declaration under test, so every control substitutes only the
// last declaration and every file type-checks.
func guardedFixture(header, body string) string {
	const helpers = `func Sum(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}

func Pass(values []int) int {
	return Sum(values)
}
`
	return "package demo\n\n" + helpers + "\n" + header + " {\n" + body + "\n}\n"
}

// defaultGuard is the header the demonstrated gap spells.
const defaultGuard = "func Direct(skip bool, values []int) int"

// inlineScan is the scanning path that inlines the scan.
const inlineScan = `	total := 0
	for _, value := range values {
		total += value
	}
	return total`

// checkGuardedCases asserts the two cases of one proved guarded scan and the absences
// they owe: the declaration keeps its unknown inclusive time, no other target carries
// cases, and no count, single time or storage record is derived from the two cases.
// The scanned clauses name the work the scanning path performs, which differs between
// an inlined scan and a forward.
func checkGuardedCases(t *testing.T, src, anchor, name string, size analysis.Dimension, scanned ...string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	result := resultAt(t, report, src, anchor)
	pair := result.Cases()
	if report.IllTyped || result.Name != name || result.Time.Supported() || pair == nil ||
		pair != result.Search || pair.Strategy != analysis.SearchGuardedScan ||
		pair.Certainty != analysis.CertaintyEstablished || len(pair.Assumptions) != 0 ||
		result.Space != nil || strings.Contains(result.Reason, "Θ") {
		t.Fatalf("unexpected result for %s:\n%s", name, dumpResults(report))
	}
	if pair.Size != size || pair.Best.Expression != "1" || pair.Best.Growth != analysis.GrowthConstant ||
		pair.Worst.Expression != "1 + "+size.Symbol || pair.Worst.Growth != analysis.GrowthLinear {
		t.Errorf("unexpected cases for %s: %+v", name, pair)
	}
	worst := strings.Join(pair.Worst.Evidence, " ")
	// Both paths state the same shared facts: the guard, the setup and the return stay
	// constant even over an empty slice, each complete pass charges fixed work per
	// iteration, and the scanning path is what makes the linear term tight.
	for _, want := range []string{"the linear term is tight", "constant even over an empty slice",
		"fixed work per iteration"} {
		if !strings.Contains(worst, want) {
			t.Errorf("the worst-case evidence of %s lacks %q", name, want)
		}
	}
	// Each path names the work it performs in its own words, and neither may claim the
	// other's: an inlined scan states its own complete traversal, while a forward states
	// the traversals the helper it calls proved.
	for _, want := range scanned {
		if !strings.Contains(worst, want) {
			t.Errorf("the worst-case evidence of %s lacks %q", name, want)
		}
	}
	// No case may claim a read of the elements: a body may count the iterations without
	// reading an element at all, so the proof states traversals and never element reads.
	for _, claim := range []string{"every element", "reads each element", "reads the elements"} {
		if strings.Contains(worst, claim) || strings.Contains(strings.Join(pair.Best.Evidence, " "), claim) {
			t.Errorf("the cases of %s claim element reads: %q", name, claim)
		}
	}
	if !strings.Contains(strings.Join(pair.Best.Evidence, " "), "constant bound is tight") {
		t.Errorf("the best-case evidence of %s does not state its tightness", name)
	}
	for _, child := range report.Results {
		if child.Search != nil && child.Kind != analysis.TargetFunction {
			t.Errorf("cases leaked to the %s at line %d", child.Kind, child.Target.Range.Start.Line)
		}
	}
	// Each path states its own facts, so neither a count, nor one time for both paths,
	// nor a storage record may ride along with the cases.
	if result.Trips != nil || result.Cumulative != nil || result.NestedRanges != nil || result.Indexed != nil ||
		result.Triangular != nil || result.Halving != nil || result.Amortized != nil || result.Optimization != nil {
		t.Errorf("%s states a count or a single bound derived from its cases", name)
	}
}

// inlineEvidence and forwardEvidence name the work each scanning path states.
var (
	inlineEvidence  = []string{"complete traversal", "runs to the end of the slice", "outside that range"}
	forwardEvidence = []string{"one linear traversal", "preserves the length", "pays its setup"}
)

// requireCasesOnlyOn asserts that exactly the named declarations carry cases in one
// report, so a proof never reaches a statement, an expression or a third declaration.
func requireCasesOnlyOn(t *testing.T, report analysis.Report, names ...string) {
	t.Helper()
	proved := map[string]bool{}
	for _, name := range names {
		proved[name] = true
	}
	for _, result := range report.Results {
		if result.Search == nil {
			continue
		}
		if result.Kind != analysis.TargetFunction || !proved[result.Name] {
			t.Errorf("cases on the %s %q at line %d", result.Kind, result.Name, result.Target.Range.Start.Line)
		}
	}
}

// requireNoGuardedCases asserts one declaration earns no cases. The fixture has to
// type-check for the refusal to mean anything, so an ill-typed control fails here
// instead of passing on a diagnostic.
func requireNoGuardedCases(t *testing.T, src, anchor, name string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("control does not type-check: %v", report.TypeErrors)
	}
	result := resultAt(t, report, src, anchor)
	if result.Cases() != nil {
		t.Errorf("%s earned cases it should not have:\n%s", name, dumpResults(report))
	}
	for _, child := range report.Results {
		if child.Search != nil && child.Target != result.Target {
			t.Errorf("cases leaked to the %s at line %d", child.Kind, child.Target.Range.Start.Line)
		}
	}
}

func TestGuardedScanCases(t *testing.T) {
	size := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
	src := guardedFixture(defaultGuard, "	if skip {\n\t\treturn 0\n\t}\n"+inlineScan)
	checkGuardedCases(t, src, "func Direct", "Direct", size, inlineEvidence...)
	checkGuardedCases(t, guardedScanFixture, "func Forward", "Forward", size, forwardEvidence...)
	// The two unconditional declarations the guarded ones rest on stay intact, and the
	// two guarded declarations are the only ones carrying cases in the fixture.
	report, _ := analyzeSource(t, guardedScanFixture)
	for _, expected := range []struct{ name, bound string }{
		{"Sum", "Θ(1 + n)/established"}, {"Pass", "Θ(1 + n)/established"},
	} {
		result := declarationOf(t, report, expected.name)
		if got := describeBound(result); got != expected.bound {
			t.Errorf("%s is %s, want %s\n  reason: %s", expected.name, got, expected.bound, result.Reason)
		}
		if result.Cases() != nil {
			t.Errorf("%s carries cases beside its bound: %+v", expected.name, result.Cases())
		}
	}
	requireCasesOnlyOn(t, report, "Direct", "Forward")
}

// guardedScanFixture is the demonstrated gap in one file: the two unconditional
// declarations stay proved and the two guarded ones earn their cases.
const guardedScanFixture = `package demo

func Sum(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}

func Pass(values []int) int {
	return Sum(values)
}

func Direct(skip bool, values []int) int {
	if skip {
		return 0
	}
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}

func Forward(values []int, run bool) int {
	if !run {
		return -1
	}
	return Sum(values)
}
`

func TestGuardedScanVariations(t *testing.T) {
	for _, tc := range []struct {
		name, src, param, symbol string
		scanned                  []string
	}{
		{"negated flag", guardedFixture(defaultGuard, "	if !skip {\n\t\treturn -1\n\t}\n"+inlineScan),
			"values", "n", inlineEvidence},
		{"flag last", guardedFixture("func Direct(values []int, skip bool) int",
			"	if skip {\n\t\treturn 0\n\t}\n"+inlineScan), "values", "n", inlineEvidence},
		{"var accumulator", guardedFixture(defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\tvar total int\n\tfor _, value := range values {\n\t\ttotal += value\n\t}\n\treturn total"),
			"values", "n", inlineEvidence},
		{"forwarded scan", guardedFixture(defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\treturn Sum(values)"), "values", "n", forwardEvidence},
		// A count-only body reads no element, and a count-only helper is no more than
		// one complete traversal, so both earn the same two cases.
		{"count-only scan", guardedFixture(defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\tcount := 0\n\tfor range values {\n\t\tcount++\n\t}\n\treturn count"),
			"values", "n", inlineEvidence},
		{"count-only helper",
			guardedFixture(defaultGuard, "	if skip {\n\t\treturn 0\n\t}\n\treturn Count(values)") +
				"\nfunc Count(values []int) int {\n\tcount := 0\n\tfor range values {\n\t\tcount++\n\t}\n\treturn count\n}\n",
			"values", "n", forwardEvidence},
		{"two-pass helper", guardedFixture(defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\treturn Twice(values)"), "values", "n",
			[]string{"two full traversals"}},
		// The size symbol yields when the source already uses the letters the search
		// vocabulary holds, so the definition never reads as one letter for two sizes.
		{"collision", guardedFixture("func Direct(n []int, m bool) int",
			"	if m {\n\t\treturn 0\n\t}\n\ttotal := 0\n\tfor _, value := range n {\n\t\ttotal += value\n\t}\n\treturn total"),
			"n", "N", inlineEvidence},
		{"flag owns the default symbol", guardedFixture("func Direct(values []int, n bool) int",
			"	if n {\n\t\treturn 0\n\t}\n\ttotal := 0\n\tfor _, value := range values {\n\t\ttotal += value\n\t}\n\treturn total"),
			"values", "m", inlineEvidence},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "two-pass helper" {
				tc.src += "\nfunc Twice(values []int) int {\n\ttotal := 0\n\tfor _, value := range values {\n\t\ttotal += value\n\t}\n\tfor _, value := range values {\n\t\ttotal -= value\n\t}\n\treturn total\n}\n"
			}
			size := analysis.Dimension{Name: tc.param, Symbol: tc.symbol,
				Definition: tc.symbol + " = len(" + tc.param + ")"}
			checkGuardedCases(t, tc.src, "func Direct", "Direct", size, tc.scanned...)
		})
	}
}

func TestGuardedScanRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, header, body, extra string
	}{
		{"guard without a scan", defaultGuard, "	if skip {\n\t\treturn 0\n\t}\n\treturn 1", ""},
		{"guard not first", defaultGuard, "	skip = false\n\tif skip {\n\t\treturn 0\n\t}\n\treturn Sum(values)", ""},
		{"comparison instead of the flag", defaultGuard,
			"	if skip == false {\n\t\treturn 0\n\t}\n\treturn Sum(values)", ""},
		{"parenthesised negation", defaultGuard,
			"	if !(skip) {\n\t\treturn 0\n\t}\n\treturn Sum(values)", ""},
		{"guard initializer", defaultGuard,
			"	if x := len(values); skip {\n\t\treturn x\n\t}\n\treturn Sum(values)", ""},
		{"guard else block", defaultGuard,
			"	if !skip {\n\t\treturn 0\n\t} else {\n\t\treturn Sum(values)\n\t}", ""},
		{"two skip returns", defaultGuard,
			"	if skip {\n\t\treturn 0\n\t\treturn 1\n\t}\n\treturn Sum(values)", ""},
		// The skipped return has to be one scalar the rules can charge as constant work,
		// so a call, an index that may panic and a length all refuse.
		{"skip return calls a helper", defaultGuard,
			"	if skip {\n\t\treturn Sum(values)\n\t}\n\treturn Sum(values)", ""},
		{"skip return reads the length", defaultGuard,
			"	if skip {\n\t\treturn len(values)\n\t}\n\treturn Sum(values)", ""},
		{"skip return may panic", defaultGuard,
			"	if skip {\n\t\treturn values[0]\n\t}\n\treturn Sum(values)", ""},
		{"unproved helper", defaultGuard, "	if skip {\n\t\treturn 0\n\t}\n\treturn Help(values)",
			"func Help(values []int) int {\n\ttotal := 0\n\tfor _, value := range values {\n\t\tif value == 0 {\n\t\t\tbreak\n\t\t}\n\t\ttotal += value\n\t}\n\treturn total\n}\n"},
		{"helper over another slice", defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\treturn Sum(values[1:])", ""},
		{"double hop", defaultGuard, "	if skip {\n\t\treturn 0\n\t}\n\treturn Pass(values)", ""},
		{"cycle through itself", "func Direct(values []int, skip bool) int",
			"	if !skip {\n\t\treturn -1\n\t}\n\treturn Direct(values, true)", ""},
		{"second loop", defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\ttotal := 0\n\tfor _, value := range values {\n\t\ttotal += value\n\t}\n\tfor _, value := range values {\n\t\ttotal -= value\n\t}\n\treturn total",
			""},
		{"exit inside the loop", defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\ttotal := 0\n\tfor _, value := range values {\n\t\tif value == 0 {\n\t\t\tbreak\n\t\t}\n\t\ttotal += value\n\t}\n\treturn total",
			""},
		{"division before the range", defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\tx := 0\n\ttotal := 1 / x\n\tfor _, value := range values {\n\t\ttotal += value\n\t}\n\treturn total",
			""},
		{"extra call in the path", defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\ttotal := 0\n\tfor _, value := range values {\n\t\ttotal += value\n\t}\n\ttotal += Help2(values)\n\treturn total",
			"func Help2(values []int) int {\n\treturn len(values)\n}\n"},
		// Identity, not spelling, decides both the flag and the scanned slice, so a
		// package variable of either name earns nothing however it is spelled.
		{"flag shadowed by a package variable", "func Direct(other bool, values []int) int",
			"	if skip {\n\t\treturn 0\n\t}\n" + inlineScan, "var skip = true\n\n"},
		{"scan over a package variable", defaultGuard,
			"	if skip {\n\t\treturn 0\n\t}\n\ttotal := 0\n\tfor _, value := range shared {\n\t\ttotal += value\n\t}\n\treturn total",
			"var shared = []int{1, 2, 3}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := guardedFixture(tc.header, tc.body)
			if tc.extra != "" {
				src += "\n" + tc.extra
			}
			requireNoGuardedCases(t, src, tc.header, guardedName(tc.header))
		})
	}
}

// guardedName reads the declaration name out of one header, which is the text between
// the func keyword and the opening parenthesis of its parameter list.
func guardedName(header string) string {
	return header[len("func "):strings.Index(header, "(")]
}

func TestGuardedScanTypeGaps(t *testing.T) {
	// The two parameters are held to the plain spelling and the plain resolved types,
	// and the result to one unnamed plain int, so a named type, an extra parameter and
	// a named result each name no shape this rule proves.
	for _, tc := range []struct{ name, header, body string }{
		{"named flag type", "func Direct(skip flags, values []int) int",
			"	if skip {\n\t\treturn 0\n\t}\n" + inlineScan},
		{"named slice type", "func Direct(skip bool, values Ints) int",
			"	if skip {\n\t\treturn 0\n\t}\n" + inlineScan},
		{"third parameter", "func Direct(skip bool, values []int, extra int) int",
			"	if skip {\n\t\treturn 0\n\t}\n" + inlineScan},
		{"named result", "func Direct(skip bool, values []int) (total int)",
			"	if skip {\n\t\treturn 0\n\t}\n\tsum := 0\n\tfor _, value := range values {\n\t\tsum += value\n\t}\n\treturn sum"},
		{"float slice", "func Direct(skip bool, values []float64) int",
			"	if skip {\n\t\treturn 0\n\t}\n\ttotal := 0\n\tfor _, value := range values {\n\t\ttotal += int(value)\n\t}\n\treturn total"},
		{"slice of slices", "func Direct(skip bool, values [][]int) int",
			"	if skip {\n\t\treturn 0\n\t}\n\ttotal := 0\n\tfor _, value := range values {\n\t\ttotal += len(value)\n\t}\n\treturn total"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := guardedFixture(tc.header, tc.body)
			if strings.Contains(src, "flags") {
				src = strings.Replace(src, "package demo", "package demo\n\ntype flags bool", 1)
			}
			if strings.Contains(src, "Ints") {
				src = strings.Replace(src, "package demo", "package demo\n\ntype Ints []int", 1)
			}
			requireNoGuardedCases(t, src, tc.header, guardedName(tc.header))
		})
	}
	// A blank name has no object a caller can reach, so the declaration is refused
	// whatever the two parameters and the guard look like.
	t.Run("blank declaration", func(t *testing.T) {
		src := guardedFixture("func _(skip bool, values []int) int",
			"	if skip {\n\t\treturn 0\n\t}\n"+inlineScan)
		requireNoGuardedCases(t, src, "func _", "the blank declaration")
	})
}

func TestGuardedScanPackageHelper(t *testing.T) {
	const helper = "func Sum(values []int) int {\n\ttotal := 0\n\tfor _, value := range values {\n\t\ttotal += value\n\t}\n\treturn total\n}\n"
	const caller = "func Forward(values []int, run bool) int {\n\tif !run {\n\t\treturn -1\n\t}\n\treturn Sum(values)\n}\n"
	size := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
	// The helper may be declared in either file of the selection and ahead of or behind
	// the caller, because the scan helper index is shared by the whole selection and is
	// filled before any file is classified.
	for _, helperFirst := range []bool{true, false} {
		helperFile, callerFile := packageInput("a.go", helper), packageInput("z.go", caller)
		snapshots := []source.Snapshot{helperFile, callerFile}
		if !helperFirst {
			snapshots = []source.Snapshot{callerFile, helperFile}
		}
		files, set := syntax.DiscoverTogether(snapshots)
		byPath := map[string]analysis.Report{}
		for _, report := range packageReports(t, files, set) {
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			byPath[report.Path] = report
		}
		result := declarationOf(t, byPath["/fixtures/z.go"], "Forward")
		pair := result.Cases()
		if result.Time.Supported() || pair == nil || pair.Strategy != analysis.SearchGuardedScan ||
			pair.Certainty != analysis.CertaintyEstablished || len(pair.Assumptions) != 0 || pair.Size != size {
			t.Errorf("helper first = %t: unexpected result: %+v\n  reason: %s", helperFirst, pair, result.Reason)
		}
	}
	// A selection that holds no declaration of the helper proves nothing.
	files, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("b.go", caller)})
	byPath := map[string]analysis.Report{}
	for _, report := range packageReports(t, files, set) {
		byPath[report.Path] = report
	}
	if pair := declarationOf(t, byPath["/fixtures/b.go"], "Forward").Cases(); pair != nil {
		t.Errorf("cases over an unresolved helper: %+v", pair)
	}
	// An empty file states nothing and claims nothing.
	empty, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("empty.go", "")})
	if reports := packageReports(t, empty, set); len(reports) != 1 {
		t.Errorf("got %d reports for an empty file, want 1", len(reports))
	}
}
