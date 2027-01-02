package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// TestRangeKeyIndexedBodiesAreProved covers the positive half of the rule: a
// straight-line range body may read or store one element of the ranged parameter at
// the loop's own fresh key, and the loop then proves the same facts any complete
// traversal proves. The named slice fixture pins that a named slice type keeps the
// shape the rule admits.
func TestRangeKeyIndexedBodiesAreProved(t *testing.T) {
	const src = `package demo

type Ints []int

// IndexSum adds every element of xs by its index.
func IndexSum(xs []int) int {
	total := 0
	for i := range xs {
		total += xs[i]
	}
	return total
}

func SumBoth(xs []int) int {
	total := 0
	for i, v := range xs {
		total += xs[i] + v
	}
	return total
}

// Bump increments every element of xs in place.
func Bump(xs []int) {
	for i := range xs {
		xs[i]++
	}
}

// Scale doubles every element of xs in place.
func Scale(xs []int) {
	for i, v := range xs {
		xs[i] = v + v
	}
}

// Named sums xs by index over a named slice type.
func Named(xs Ints) int {
	total := 0
	for index := range xs {
		total += xs[index]
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	for _, name := range []string{"IndexSum", "SumBoth", "Bump", "Scale", "Named"} {
		declaration := declarationOf(t, report, name)
		if got := describeBound(declaration); got != "Θ(1 + n)/established" {
			t.Errorf("%s: bound = %s, want Θ(1 + n)/established (reason: %s)",
				name, got, declaration.Reason)
		}
		if got := declaration.Time.Dimension.Definition; got != "n = len(xs)" {
			t.Errorf("%s: dimension = %q, want %q", name, got, "n = len(xs)")
		}
	}

	// IndexSum also keeps the exact count, the access statement's own cost, and its
	// cumulative work over one entry.
	loop := findLoop(t, report, src, "for i := range xs {\n\t\ttotal += xs[i]")
	if loop.Trips == nil {
		t.Fatal("IndexSum's loop states no trip count")
	}
	if loop.Trips.Certainty != analysis.CertaintyEstablished {
		t.Errorf("IndexSum's count is %v, want established", loop.Trips.Certainty)
	}
	statement := findResult(t, report, src, analysis.TargetStatement, "total += xs[i]")
	if statement == nil {
		t.Fatal("no result for the access statement")
	}
	if got := describeBound(*statement); got != "Θ(1)/established" {
		t.Errorf("the access statement is %s, want Θ(1)/established (reason: %s)", got, statement.Reason)
	}
	if statement.Cumulative == nil || statement.Cumulative.Expression != "n" {
		t.Errorf("the access statement states %+v, want cumulative Θ(n) work", statement.Cumulative)
	}

	// The store-only forms prove the loop the same way, resolved by the body that
	// makes each of them distinct.
	for _, anchor := range []string{"for i := range xs {\n\t\txs[i]++", "for i, v := range xs {"} {
		loop := findLoop(t, report, src, anchor)
		if loop.Trips == nil || !loop.Supported() || loop.Time.Growth != analysis.GrowthLinear {
			t.Errorf("the loop at %q lost its proof:\n%s", anchor, dumpResults(report))
		}
	}
}

// keyClause returns the evidence clause that explains an indexed access, and whether
// the list carries one.
func keyClause(evidence []string) (string, bool) {
	for _, entry := range evidence {
		if strings.Contains(entry, "fresh range key") && strings.Contains(entry, "in bounds") {
			return entry, true
		}
	}
	return "", false
}

// TestRangeKeyEvidenceStaysWithTheIndexedShape covers the evidence an indexed body
// adds and the evidence a plain body keeps. The clause names no size, so it also serves
// a count stated in another symbol, as it is when the ranged parameter is itself named
// n.
func TestRangeKeyEvidenceStaysWithTheIndexedShape(t *testing.T) {
	for _, fixture := range []struct{ name, src, anchor, dimension string }{
		{
			name: "a plain parameter", anchor: "for i := range xs {", dimension: "n = len(xs)",
			src: `package demo

func Sum(xs []int) int {
	total := 0
	for i := range xs {
		total += xs[i]
	}
	return total
}
`,
		},
		{
			name: "a parameter named n", anchor: "for i := range n {", dimension: "m = len(n)",
			src: `package demo

func Sum(n []int) int {
	total := 0
	for i := range n {
		total += n[i]
	}
	return total
}
`,
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			report, _ := analyzeSource(t, fixture.src)
			loop := findLoop(t, report, fixture.src, fixture.anchor)
			if loop.Trips == nil {
				t.Fatal("the indexed loop states no trip count")
			}
			if got := loop.Trips.Dimension.Definition; got != fixture.dimension {
				t.Errorf("the count is stated as %q, want %q", got, fixture.dimension)
			}
			for name, evidence := range map[string][]string{
				"count": loop.Trips.Evidence, "time": loop.Time.Evidence,
			} {
				clause, ok := keyClause(evidence)
				if !ok {
					t.Errorf("the %s does not explain the indexed access: %v", name, evidence)
					continue
				}
				if strings.Contains(clause, "len(") {
					t.Errorf("the %s clause states a size the count is not stated in:\n%s", name, clause)
				}
			}
		})
	}

	const plain = `package demo

func Sum(xs []int) int {
	total := 0
	for _, v := range xs {
		total += v
	}
	return total
}
`
	report, _ := analyzeSource(t, plain)
	loop := findLoop(t, report, plain, "for _, v := range xs {")
	if loop.Trips == nil {
		t.Fatal("the plain loop states no trip count")
	}
	if _, inCount := keyClause(loop.Trips.Evidence); inCount {
		t.Errorf("the plain count states an indexed clause it never proved: %v", loop.Trips.Evidence)
	}
	if _, inTime := keyClause(loop.Time.Evidence); inTime {
		t.Errorf("the plain time states an indexed clause it never proved: %v", loop.Time.Evidence)
	}
}

func rangeBodySource(header, body string) string {
	return rangeFunctionSource("xs []int", "", header, body, "total", "")
}

// rangeFunctionSource builds that declaration with the pieces a case has to vary.
func rangeFunctionSource(params, pre, header, body, closing, after string) string {
	return "package demo\n\nfunc Total(" + params + ") int {\n\ttotal := 0\n" + pre + "\t" + header +
		" {\n\t\t" + body + "\n\t}\n\treturn " + closing + "\n}\n" + after
}

func TestRangeKeyRefusals(t *testing.T) {
	tests := []struct {
		name, src string
		broken    bool
	}{
		{name: "an index expression", src: rangeBodySource("for i := range xs", "total += xs[i+1]")},
		{name: "a constant index", src: rangeBodySource("for i := range xs", "total += xs[0] + i")},
		{
			name: "another slice",
			src:  rangeFunctionSource("xs, ys []int", "", "for i := range xs", "total += ys[i]", "total", ""),
		},
		{name: "the value as index", src: rangeBodySource("for i, v := range xs", "total += xs[v] + i")},
		{name: "a blank key", src: rangeBodySource("for _, i := range xs", "total += xs[i]")},
		{name: "the key mutated", src: rangeBodySource("for i := range xs", "i++\n\t\ttotal += xs[i]")},
		{name: "the slice rebound", src: rangeBodySource("for i := range xs", "xs = nil\n\t\ttotal += xs[i]")},
		{name: "the key shadowed", src: rangeBodySource("for i := range xs", "i := i\n\t\ttotal += xs[i]")},
		// The constant divisor and count in these two shapes prove (see
		// TestConstantOperandUpdates), so the refusal slots hold the one-premise
		// hazards instead: the loop's own runtime key as divisor and as shift
		// count, which no constant reading can vouch for.
		{name: "a division by the key", src: rangeBodySource("for i := range xs", "total += xs[i] / i")},
		{name: "a shift by the key", src: rangeBodySource("for i := range xs", "total += xs[i] << i")},
		{
			name: "a call over the element",
			src: rangeBodySource("for i := range xs", "total += read(xs[i])") +
				"\nfunc read(x int) int { return x }\n",
		},
		{
			name: "an early exit",
			src:  rangeBodySource("for i := range xs", "if xs[i] == 0 {\n\t\t\tbreak\n\t\t}\n\t\ttotal += xs[i]"),
		},
		{
			name: "a conditional beside the safe assignment",
			src:  rangeBodySource("for i := range xs", "if xs[i] > 0 {\n\t\t\ttotal++\n\t\t}\n\t\ttotal += xs[i]"),
		},
		{
			name: "an assignment header",
			src:  rangeFunctionSource("xs []int", "\tindex := 0\n\t", "for index = range xs", "total += xs[index]", "total", ""),
		},
		{name: "an array", src: rangeFunctionSource("xs [4]int", "", "for i := range xs", "total += xs[i]", "total", "")},
		{name: "a string", src: rangeFunctionSource("xs string", "", "for i := range xs", "total += int(xs[i])", "total", "")},
		// The one fixture the checker reports a problem in: the declaration's evidence
		// is then incomplete, and the loop is refused with the rest of it.
		{
			name: "an ill-typed declaration",
			src:  rangeFunctionSource("xs []int", "", "for i := range xs", "total += xs[i]", "total + missing", ""),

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

func TestRangeKeyPermissionStaysInsideTheLoop(t *testing.T) {
	// provedLoop is the one indexed body the rule admits, placed in each fixture
	// somewhere the rule does not cover.
	const provedLoop = `
	for i := range xs {
		total += xs[i]
	}
`
	tests := []struct {
		name, fn, src string
		anchors       []string
	}{
		{
			name: "an index before the loop", fn: "Peek",
			src: "package demo\n\nfunc Peek(xs []int) int {\n\tfirst := xs[0]\n\ttotal := 0" + provedLoop +
				"\treturn total + first\n}\n",
			anchors: []string{"for i := range xs {"},
		},
		{
			name: "an index after the loop", fn: "Peek",
			src: "package demo\n\nfunc Peek(xs []int) int {\n\ttotal := 0" + provedLoop +
				"\tfirst := xs[0]\n\treturn total + first\n}\n",
			anchors: []string{"for i := range xs {"},
		},
		{
			name: "an index between two loops", fn: "Seq",
			src: "package demo\n\nfunc Seq(xs, ys []int) int {\n\ttotal := 0" + provedLoop +
				"\ttotal += ys[0]\n\tfor j := range ys {\n\t\ttotal += ys[j]\n\t}\n\treturn total\n}\n",
			anchors: []string{"for i := range xs {", "for j := range ys {"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			declaration := declarationOf(t, report, tt.fn)
			if declaration.Supported() {
				t.Errorf("the declaration lifted a bound past an index outside the loop: %s (%s)",
					describeBound(declaration), declaration.Reason)
			}
			for _, anchor := range tt.anchors {
				loop := findLoop(t, report, tt.src, anchor)
				if loop.Trips == nil || !loop.Supported() {
					t.Errorf("work outside the loop took the loop at %q away:\n%s", anchor, dumpResults(report))
				}
			}
		})
	}
}

// TestSequentialIndexedRangesQualifyOneByOne covers the positive scope: two indexed
// traversals in sequence keep their own proofs and the additive declaration bound,
// because each loop is proved under its own conditions.
func TestSequentialIndexedRangesQualifyOneByOne(t *testing.T) {
	const src = `package demo

func Both(xs, ys []int) int {
	total := 0
	for i := range xs {
		total += xs[i]
	}
	for j := range ys {
		total += ys[j]
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	declaration := declarationOf(t, report, "Both")
	if got := describeBound(declaration); got != "Θ(1 + n + m)/established" {
		t.Errorf("Both: bound = %s, want Θ(1 + n + m)/established (reason: %s)", got, declaration.Reason)
	}
}

// TestNestedRangesDoNotGainTheRangeKeyAccess keeps the extension out of nested ranges:
// the inner body is checked against a state that carries no key for the outer index. The
// sum reads the outer index so that the fixture is well typed and the inner loop is the
// only thing under test.
func TestNestedRangesDoNotGainTheRangeKeyAccess(t *testing.T) {
	const src = `package demo

func Nested(xs, ys []int) int {
	total := 0
	for i := range xs {
		for j := range ys {
			total += i + ys[j]
		}
	}
	return total
}
`
	report := analyzeUpdate(t, src, false)
	for _, anchor := range []string{"for i := range xs {", "for j := range ys {"} {
		checkRejectedUpdate(t, report, src, anchor)
	}
}

// TestFixedCountBodiesDoNotGainTheRangeKeyAccess keeps the extension out of the
// fixed-count body shape: the inner loop's body is straight-line work checked against a
// state with no key, so the indexed access leaves the range unproved.
func TestFixedCountBodiesDoNotGainTheRangeKeyAccess(t *testing.T) {
	const src = `package demo

func FixedBody(xs []int) int {
	total := 0
	for i := range xs {
		for j := 0; j < 4; j++ {
			total += i + xs[j]
		}
	}
	return total
}
`
	report := analyzeUpdate(t, src, false)
	checkRejectedUpdate(t, report, src, "for i := range xs {")
}
