package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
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
		t.Errorf("the loop states a trip count:\n%+v", *loop.Trips)
	}
	if loop.Supported() {
		t.Errorf("the loop reports a bound: %s (%s)", describeBound(loop), loop.Reason)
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
				src := refusalSource(variant.header, variant.body)
				report := analyzeUpdate(t, src, false)
				checkLinearUpdate(t, report, src, variant.header+" {")
			})
		}
	}
}

func TestBitClearOperatorForms(t *testing.T) {
	src := refusalDeclaration("xs []int, mask int", "", "for _, v := range xs",
		"total += v &^ mask\n\t\ttotal &= mask", "total", "")
	report := analyzeUpdate(t, src, false)
	loop := findLoop(t, report, src, "for _, v := range xs {")
	if got := describeBound(loop); got != "Θ(1 + n)/established" {
		t.Errorf("the loop is %s, want Θ(1 + n)/established (reason: %s)", got, loop.Reason)
	}
	statement := findResult(t, report, src, analysis.TargetStatement, "total += v &^ mask")
	if statement == nil {
		t.Fatal("no result for the bit-clear statement")
	}
	if got := describeBound(*statement); got != "Θ(1)/established" {
		t.Errorf("the bit-clear statement is %s, want Θ(1)/established (reason: %s)", got, statement.Reason)
	}
	declaration := declarationOf(t, report, "Total")
	if got := describeBound(declaration); got != "Θ(1 + n)/established" {
		t.Errorf("the declaration is %s, want Θ(1 + n)/established (reason: %s)", got, declaration.Reason)
	}
}

func TestBitClearUnknownOperandRefused(t *testing.T) {
	src := refusalDeclaration("xs []int", "", "for _, v := range xs",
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
			src := refusalSource("for _, v := range xs", "total "+tt.op+" v")
			report := analyzeUpdate(t, src, false)
			checkRejectedUpdate(t, report, src, "for _, v := range xs {")
		})
	}
}

func TestScalarUpdateRefusals(t *testing.T) {
	tests := []struct {
		name, src, anchor string
		broken            bool
	}{
		{
			name:   "an unsafe RHS",
			src:    refusalSource("for _, v := range xs", "total -= read(v)") + "\nfunc read(x int) int { return x }\n",
			anchor: "for _, v := range xs {",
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
			anchor: "for _, v := range xs {",
		},
		{
			name:   "a package-level operand",
			src:    refusalDeclaration("xs []int", "", "for range xs", "total -= seed", "total", "\nvar seed = 3\n"),
			anchor: "for range xs {",
		},
		{
			name: "shifted store", src: refusalSource("for i := range xs", "xs[i+1] &^= i"), anchor: "for i := range xs {",
		}, {name: "shift count", src: refusalSource("for i := range xs", "xs[i] <<= 1"), anchor: "for i := range xs {"}, {name: "a wrong index",
			src:    refusalSource("for i := range xs", "total -= xs[i+1]"),
			anchor: "for i := range xs {",
		},
		{
			name:   "the loop variable modified",
			src:    refusalSource("for _, v := range xs", "total += v\n\t\tv -= 1"),
			anchor: "for _, v := range xs {",
		},
		{
			name:   "the key modified",
			src:    refusalSource("for i := range xs", "i ^= 1\n\t\ttotal += xs[i]"),
			anchor: "for i := range xs {",
		},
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
			anchor: "for range xs {",
		},
		{
			name:   "a string operand (explicitly invalid)",
			src:    refusalDeclaration("xs []int, word string", "", "for _, v := range xs", "total += v &^ word", "total", ""),
			anchor: "for _, v := range xs {",
			broken: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := analyzeUpdate(t, tt.src, tt.broken)
			checkRejectedUpdate(t, report, tt.src, tt.anchor)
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

func TestScalarUpdateCumulativeScope(t *testing.T) {
	const anchor = "total -= xs[i]"
	src := refusalSource("for i := range xs", anchor)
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
