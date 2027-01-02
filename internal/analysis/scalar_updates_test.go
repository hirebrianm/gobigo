package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
)

var scalarUpdateOps = []string{"-=", "*=", "&=", "|=", "^=", "&^="}

func analyzeUpdate(t *testing.T, src string, broken bool) analysis.Report {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped != broken {
		t.Fatalf("the fixture's type errors are not what this case is about: %v", report.TypeErrors)
	}
	return report
}

func checkLinearUpdate(t *testing.T, report analysis.Report, src, anchor string) {
	t.Helper()
	const want = "Θ(1 + n)/established"
	loop := findLoop(t, report, src, anchor)
	if got := describeBound(loop); got != want {
		t.Errorf("the loop is %s, want %s (reason: %s)", got, want, loop.Reason)
	}
	if loop.Trips == nil || loop.Trips.Certainty != analysis.CertaintyEstablished {
		t.Errorf("the loop states no established count: %+v", loop.Trips)
	}
	if loop.Space != nil {
		t.Errorf("the loop states unrelated space:\n%s", dumpResults(report))
	}
	declaration := declarationOf(t, report, "Total")
	if got := describeBound(declaration); got != want {
		t.Errorf("the declaration is %s, want %s (reason: %s)", got, want, declaration.Reason)
	}
}

func checkRejectedUpdate(t *testing.T, report analysis.Report, src, anchor string) {
	t.Helper()
	loop := findLoop(t, report, src, anchor)
	if loop.Trips != nil {
		t.Errorf("the loop at %q states a trip count:\n%+v", anchor, *loop.Trips)
	}
	if loop.Supported() {
		t.Errorf("the loop at %q reports a bound: %s (%s)", anchor, describeBound(loop), loop.Reason)
	}
}

func TestScalarUpdates(t *testing.T) {
	for _, op := range scalarUpdateOps {
		for _, variant := range []struct{ name, header, body string }{
			{"value", "for _, v := range xs", "total " + op + " v"},
			{"fresh key", "for i := range xs", "total " + op + " xs[i]"},
			{"indexed store", "for i := range xs", "xs[i] " + op + " i"},
		} {
			t.Run(op+" on a "+variant.name, func(t *testing.T) {
				src := rangeBodySource(variant.header, variant.body)
				report := analyzeUpdate(t, src, false)
				checkLinearUpdate(t, report, src, variant.header+" {")
			})
		}
	}
}

func TestBitClearOperatorForms(t *testing.T) {
	const header = "for _, v := range xs"
	src := rangeFunctionSource("xs []int, mask int", "", header,
		"total += v &^ mask\n\t\ttotal &= mask", "total", "")
	report := analyzeUpdate(t, src, false)
	checkLinearUpdate(t, report, src, header+" {")
	statement := findResult(t, report, src, analysis.TargetStatement, "total += v &^ mask")
	if statement == nil {
		t.Fatal("no result for the bit-clear statement")
	}
	if got := describeBound(*statement); got != "Θ(1)/established" {
		t.Errorf("the bit-clear statement is %s, want Θ(1)/established (reason: %s)", got, statement.Reason)
	}
}

func TestBitClearUnknownOperandRefused(t *testing.T) {
	src := rangeFunctionSource("xs []int", "", "for _, v := range xs",
		"total += v &^ read(v)", "total", "\nvar read func(int) int\n")
	report := analyzeUpdate(t, src, false)
	statement := findResult(t, report, src, analysis.TargetStatement, "total += v &^ read(v)")
	if statement == nil {
		t.Fatal("no statement result for unknown call")
	}
	if statement.Time.Supported() {
		t.Errorf("the unknown callee left a supported cost on the statement: %s", describeBound(*statement))
	}
	checkRejectedUpdate(t, report, src, "for _, v := range xs {")
}

func TestNonAdmittedOperators(t *testing.T) {
	for _, tt := range []struct{ op, name string }{
		{"/=", "division"},
		{"%=", "remainder"},
		{"<<=", "left shift"},
		{">>=", "right shift"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// The body reads the element so that the only refusal reason is the token:
			// had the token been admitted, the loop would have been proved.
			src := rangeBodySource("for _, v := range xs", "total "+tt.op+" v")
			report := analyzeUpdate(t, src, false)
			checkRejectedUpdate(t, report, src, "for _, v := range xs {")
		})
	}
}

func TestScalarUpdateRefusals(t *testing.T) {
	tests := []struct {
		name, src string
		broken    bool
	}{
		{
			name: "an unsafe RHS",
			src:  rangeBodySource("for _, v := range xs", "total -= read(v)") + "\nfunc read(x int) int { return x }\n",
		},
		{
			name: "a package-level destination",
			src: `package demo

var total = 0

func Total(xs []int) int {
	for _, v := range xs {
		total -= v
	}
	return total
}
`,
		},
		{
			name: "a package-level operand",
			src:  rangeFunctionSource("xs []int", "", "for range xs", "total -= seed", "total", "\nvar seed = 3\n"),
		},
		{name: "shifted store", src: rangeBodySource("for i := range xs", "xs[i+1] &^= i")},
		{name: "shift count", src: rangeBodySource("for i := range xs", "xs[i] <<= 1")},
		{name: "a wrong index", src: rangeBodySource("for i := range xs", "total -= xs[i+1]")},
		{name: "the loop variable modified", src: rangeBodySource("for _, v := range xs", "total += v\n\t\tv -= 1")},
		{name: "the key modified", src: rangeBodySource("for i := range xs", "i ^= 1\n\t\ttotal += xs[i]")},
		{
			name: "a string concatenation",
			src: `package demo

func Total(xs []int, word string) string {
	total := ""
	for range xs {
		total += word
	}
	return total
}
`,
		},
		{
			name: "a string operand (explicitly invalid)",
			src:  rangeFunctionSource("xs []int, word string", "", "for _, v := range xs", "total += v &^ word", "total", ""),

			broken: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := analyzeUpdate(t, tt.src, tt.broken)
			checkRejectedUpdate(t, report, tt.src, "for ")
		})
	}
}

func TestSequentialScalarUpdates(t *testing.T) {
	const src = `package demo

func Both(xs, ys []int) int {
	total := 0
	for i := range xs {
		total += xs[i]
	}
	for j := range ys {
		total &= ys[j]
	}
	return total
}
`
	report := analyzeUpdate(t, src, false)
	declaration := declarationOf(t, report, "Both")
	if got := describeBound(declaration); got != "Θ(1 + n + m)/established" {
		t.Errorf("Both: bound = %s, want Θ(1 + n + m)/established (reason: %s)", got, declaration.Reason)
	}
}

func TestStraightLineScalarUpdates(t *testing.T) {
	const src = `package demo

func Around(xs []int, mask int) int {
	total := 1
	total *= 2
	for _, v := range xs {
		total &^= v
	}
	total ^= mask
	return total
}
`
	report := analyzeUpdate(t, src, false)
	declaration := declarationOf(t, report, "Around")
	if got := describeBound(declaration); got != "Θ(1 + n)/established" {
		t.Errorf("Around: bound = %s, want Θ(1 + n)/established (reason: %s)", got, declaration.Reason)
	}
}

// TestConstantOperandUpdates covers the constant-operand premise inside one proved
// range body: a quotient, a remainder and a shift complete when the shared local
// decision reads a checked integer literal or named constant — a strictly positive
// divisor for / and %, a nonnegative count for a shift, parentheses around either
// included — and the accumulator keeps every fact any proved traversal keeps. The
// update runs exactly n times at Θ(1) each, so its cumulative work is Θ(n) over one
// entry and zero over an empty slice, the loop and the declaration each state
// Θ(1 + n) including the setup, the keyed forms keep the range-key clause, and no
// storage claim follows: the declaration storage rule needs the exact addend, which
// v/2 is not. Each case holds its one source through both paths — the file analysis
// and the real directory load of the same bytes — because the proof rests on the
// loop's own facts and on constants the same package declares.
func TestConstantOperandUpdates(t *testing.T) {
	tests := []struct {
		name, src, header, body string
		keyed                   bool
	}{
		{
			name:   "a quotient by a literal",
			src:    rangeBodySource("for _, v := range xs", "total += v / 2"),
			header: "for _, v := range xs {", body: "total += v / 2",
		},
		{
			name:   "a quotient at the key",
			src:    rangeBodySource("for i := range xs", "total += xs[i] / 2"),
			header: "for i := range xs {", body: "total += xs[i] / 2", keyed: true,
		},
		{
			name:   "a left shift at the key",
			src:    rangeBodySource("for i := range xs", "total += xs[i] << 1"),
			header: "for i := range xs {", body: "total += xs[i] << 1", keyed: true,
		},
		{
			name: "a remainder by a parenthesized named constant",
			src: rangeFunctionSource("xs []int", "", "for _, v := range xs",
				"total += v % (Step)", "total", "\nconst Step = 2\n"),
			header: "for _, v := range xs {", body: "total += v % (Step)",
		},
		{
			name:   "a zero shift count",
			src:    rangeBodySource("for _, v := range xs", "total += v >> 0"),
			header: "for _, v := range xs {", body: "total += v >> 0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := analyzeUpdate(t, tt.src, false)
			checkLinearUpdate(t, report, tt.src, tt.header)
			statement := findResult(t, report, tt.src, analysis.TargetStatement, tt.body)
			if statement == nil {
				t.Fatalf("no result for the update statement:\n%s", dumpResults(report))
			}
			if got := describeBound(*statement); got != "Θ(1)/established" {
				t.Errorf("the update statement is %s, want Θ(1)/established (reason: %s)", got, statement.Reason)
			}
			if statement.Cumulative == nil || statement.Cumulative.Scope != "one entry into the enclosing range loop" ||
				statement.Cumulative.Expression != "n" || statement.Cumulative.Certainty != analysis.CertaintyEstablished {
				t.Errorf("the update states %+v, want cumulative Θ(n) over one entry, established",
					statement.Cumulative)
			}
			if declarationOf(t, report, "Total").Space != nil {
				t.Errorf("the declaration states a storage claim the addend rule does not earn:\n%s",
					dumpResults(report))
			}
			if tt.keyed {
				loop := findLoop(t, report, tt.src, tt.header)
				if loop.Trips == nil {
					t.Fatal("the keyed loop states no trip count to read the clause from")
				}
				if clause, ok := keyClause(loop.Trips.Evidence); !ok {
					t.Errorf("the count drops the range-key clause: %v", loop.Trips.Evidence)
				} else if strings.Contains(clause, "len(") {
					t.Errorf("the count clause states a size the count is not stated in:\n%s", clause)
				}
			}
			packaged := directoryReportFor(t, tt.src)
			declaration := declarationOf(t, packaged, "Total")
			if got := describeBound(declaration); got != "Θ(1 + n)/established" {
				t.Errorf("the directory report's declaration is %s, want Θ(1 + n)/established (reason: %s)",
					got, declaration.Reason)
			}
			if declaration.Space != nil {
				t.Errorf("the directory report's declaration states a storage claim the addend rule does not earn:\n%s",
					dumpResults(packaged))
			}
		})
	}
}

// directoryReportFor writes one fixture's own bytes into the real temporary
// directory and returns their directory report — the base of fixturePath names the
// file the loader reads — so a case can hold the same source through the package
// path beside the file path.
func directoryReportFor(t *testing.T, src string) analysis.Report {
	t.Helper()
	return directoryReport(t, directoryLoad(t, source.Snapshot{Path: fixturePath, Data: []byte(src)}),
		"fixture.go")
}

// TestConstantOperandSequentialRanges covers the two-sequential-range prediction: a
// quotient over xs then a shift over ys state one bound over the two lengths in the
// order the loops spell them, each loop keeping its own proof. The one source holds
// through both the file analysis and the directory load of the same bytes.
func TestConstantOperandSequentialRanges(t *testing.T) {
	const src = `package demo

func Total(xs, ys []int) int {
	total := 0
	for _, v := range xs {
		total += v / 2
	}
	for _, w := range ys {
		total += w << 1
	}
	return total
}
`
	for _, mode := range []struct {
		label  string
		report analysis.Report
	}{
		{"the file analysis", analyzeUpdate(t, src, false)},
		{"the directory load", directoryReportFor(t, src)},
	} {
		declaration := declarationOf(t, mode.report, "Total")
		if got := describeBound(declaration); got != "Θ(1 + n + m)/established" {
			t.Errorf("%s: Total: bound = %s, want Θ(1 + n + m)/established (reason: %s)",
				mode.label, got, declaration.Reason)
		}
		if got := declaration.Time.Expression; got != "1 + n + m" {
			t.Errorf("%s: the expression is %q, want %q", mode.label, got, "1 + n + m")
		}
		if got := declaration.Time.Dimension.Definition; got != "n = len(xs)" {
			t.Errorf("%s: the first dimension is %q, want %q", mode.label, got, "n = len(xs)")
		}
		if got := declaration.Time.InnerDimension.Definition; got != "m = len(ys)" {
			t.Errorf("%s: the second dimension is %q, want %q", mode.label, got, "m = len(ys)")
		}
		if declaration.Space != nil {
			t.Errorf("%s: the declaration states a storage claim the addend rule does not earn:\n%s",
				mode.label, dumpResults(mode.report))
		}
	}
}

// originalConstantOperand rebuilds one of the three original positive declarations
// over values []int with their exact names, headers, expressions and returns.
func originalConstantOperand(name, expr string) string {
	return "package demo\n\nfunc " + name + "(values []int) int {\n\ttotal := 0\n" +
		"\tfor _, v := range values {\n\t\ttotal += " + expr + "\n\t}\n\treturn total\n}\n"
}

// TestConstantOperandOriginalPositives keeps the three original positive inputs the
// hazard fixtures replaced: Halved and DividesInBody by v / 2 and ShiftsInBody by
// v << 1. Each declaration states Θ(1 + n), the loop states its exact visits, and
// the checker reports no problem in any of them.
func TestConstantOperandOriginalPositives(t *testing.T) {
	for _, tt := range []struct{ name, expr string }{
		{"Halved", "v / 2"},
		{"DividesInBody", "v / 2"},
		{"ShiftsInBody", "v << 1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := originalConstantOperand(tt.name, tt.expr)
			report := analyzeUpdate(t, src, false)
			declaration := declarationOf(t, report, tt.name)
			if got := describeBound(declaration); got != "Θ(1 + n)/established" {
				t.Errorf("%s: bound = %s, want Θ(1 + n)/established (reason: %s)", tt.name, got, declaration.Reason)
			}
			loop := findLoop(t, report, src, "for _, v := range values {")
			if loop.Trips == nil || loop.Trips.Certainty != analysis.CertaintyEstablished {
				t.Errorf("%s: the loop states no established exact count: %+v", tt.name, loop.Trips)
			}
		})
	}
}

// TestConstantOperandNearMisses holds one-premise refusals beside the proved forms:
// a trap inside an operand the constant reading cannot vouch for, a constant the
// checker rejected beside a healthy one, and a negative constant divisor. Each
// differs from a proved form by exactly the one premise it refuses.
func TestConstantOperandNearMisses(t *testing.T) {
	tests := []struct {
		name, src string
		broken    bool
		// healthy names a declaration beside the refused one that keeps the bound
		// the reading earns.
		healthy string
	}{
		{
			name: "an unsafe operand beside a constant divisor",
			src:  rangeBodySource("for i := range xs", "total += xs[i+1] / 2"),
		},
		{
			// The duplicate leaves go/types holding a usable value for Step, so the
			// broken-constant index is what refuses the read of the divisor.
			name: "a constant the checker rejected beside a healthy one",
			src: `package demo

const Step = 2

const Step = 3

const Good = 2

func Total(xs []int) int {
	total := 0
	for _, v := range xs {
		total += v % Step
	}
	return total
}

func Healthy(xs []int) int {
	total := 0
	for _, v := range xs {
		total += v % Good
	}
	return total
}
`,
			broken:  true,
			healthy: "Healthy",
		},
		{
			name: "a negative constant divisor",
			src: "package demo\n\nconst Neg = -1\n\nfunc Total(xs []int) int {\n\ttotal := 0\n" +
				"\tfor _, v := range xs {\n\t\ttotal += v / Neg\n\t}\n\treturn total\n}\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := analyzeUpdate(t, tt.src, tt.broken)
			checkRejectedUpdate(t, report, tt.src, "for ")
			if tt.healthy != "" {
				if got := describeBound(declarationOf(t, report, tt.healthy)); got != "Θ(1 + n)/established" {
					t.Errorf("the healthy declaration is %s, want Θ(1 + n)/established", got)
				}
			}
		})
	}
}

// TestConstantOperandReturnAfterTheLoop pins the surrounding return's unchanged
// permission: the closing return sits outside the body, so the body's
// constant-operand permission never reaches it and the lift keeps refusing every
// quotient, remainder and shift there, whatever the divisor. The declaration stays
// unknown, and the loop keeps the proof it earned on its own.
func TestConstantOperandReturnAfterTheLoop(t *testing.T) {
	const src = `package demo

func Halved(values []int) int {
	total := 0
	for _, v := range values {
		total += v / 2
	}
	return total / 2
}
`
	report, _ := analyzeSource(t, src)
	declaration := declarationOf(t, report, "Halved")
	if declaration.Supported() {
		t.Errorf("the declaration lifted a bound past a quotient in the return: %s (%s)",
			describeBound(declaration), declaration.Reason)
	}
	if len(declaration.Time.Assumptions) != 0 {
		t.Errorf("the unknown declaration lists assumptions: %v", declaration.Time.Assumptions)
	}
	loop := findLoop(t, report, src, "for _, v := range values {")
	if loop.Time.Growth != analysis.GrowthLinear {
		t.Errorf("the loop reports growth %d, want the linear class it proved for itself", loop.Time.Growth)
	}
	if loop.Trips == nil || loop.Trips.Certainty != analysis.CertaintyEstablished {
		t.Error("the loop lost the exact body count it established")
	}
}

func TestScalarUpdateCumulativeScope(t *testing.T) {
	const anchor = "total -= xs[i]"
	src := rangeBodySource("for i := range xs", anchor)
	report := analyzeUpdate(t, src, false)
	statement := findResult(t, report, src, analysis.TargetStatement, anchor)
	if statement == nil {
		t.Fatal("no result for the update statement")
	}
	if got := describeBound(*statement); got != "Θ(1)/established" {
		t.Errorf("the update statement is %s, want Θ(1)/established (reason: %s)", got, statement.Reason)
	}
	if statement.Cumulative == nil {
		t.Fatal("the update statement states no cumulative work")
	}
	cumulative := *statement.Cumulative
	if cumulative.Scope != "one entry into the enclosing range loop" ||
		cumulative.Expression != "n" || cumulative.Certainty != analysis.CertaintyEstablished {
		t.Errorf("cumulative record = %+v, want the one-entry scope, expression n, established", cumulative)
	}
	loop := findLoop(t, report, src, "for i := range xs {")
	if loop.Space != nil {
		t.Errorf("the loop states unrelated space:\n%s", dumpResults(report))
	}
	declaration := declarationOf(t, report, "Total")
	if declaration.Space != nil {
		t.Errorf("the declaration states unrelated space:\n%s", dumpResults(report))
	}
}
