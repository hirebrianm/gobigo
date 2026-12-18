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
		declaration := findResult(t, report, src, analysis.TargetFunction, "func "+name)
		if declaration == nil {
			t.Fatalf("no result for %s", name)
		}
		if got := describeBound(*declaration); got != "Θ(1 + n)/established" {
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

// refusalSource is the canonical declaration with one header and one body substituted
// in, so a refusal case states only what makes it refuse.
func refusalSource(header, body string) string {
	return refusalDeclaration("xs []int", "", header, body, "total", "")
}

// refusalDeclaration builds that declaration with the pieces a case has to vary.
func refusalDeclaration(params, pre, header, body, closing, after string) string {
	return "package demo\n\nfunc Total(" + params + ") int {\n\ttotal := 0\n" + pre + "\t" + header +
		" {\n\t\t" + body + "\n\t}\n\treturn " + closing + "\n}\n" + after
}

// TestRangeKeyRefusals keeps the rule on its narrow shape. Every fixture is a range
// loop over the declaration's own slice parameter whose body reaches into the parameter
// somewhere the rule does not admit, so each loop states no count and no bound. The
// last fixture is the one case the checker reports a problem in: the declaration's
// evidence is then incomplete, and the loop is refused with the rest of it.
func TestRangeKeyRefusals(t *testing.T) {
	tests := []struct {
		name, src, anchor string
		broken            bool
	}{
		{
			name:   "an index expression",
			src:    refusalSource("for i := range xs", "total += xs[i+1]"),
			anchor: "for i := range xs {",
		},
		{
			name:   "a constant index",
			src:    refusalSource("for i := range xs", "total += xs[0] + i"),
			anchor: "for i := range xs {",
		},
		{
			name:   "another slice",
			src:    refusalDeclaration("xs, ys []int", "", "for i := range xs", "total += ys[i]", "total", ""),
			anchor: "for i := range xs {",
		},
		{
			name:   "the value as index",
			src:    refusalSource("for i, v := range xs", "total += xs[v] + i"),
			anchor: "for i, v := range xs {",
		},
		{
			name:   "a blank key",
			src:    refusalSource("for _, i := range xs", "total += xs[i]"),
			anchor: "for _, i := range xs {",
		},
		{
			name:   "the key mutated",
			src:    refusalSource("for i := range xs", "i++\n\t\ttotal += xs[i]"),
			anchor: "for i := range xs {",
		},
		{
			name:   "the slice rebound",
			src:    refusalSource("for i := range xs", "xs = nil\n\t\ttotal += xs[i]"),
			anchor: "for i := range xs {",
		},
		{
			name:   "the key shadowed",
			src:    refusalSource("for i := range xs", "i := i\n\t\ttotal += xs[i]"),
			anchor: "for i := range xs {",
		},
		{
			name:   "a division of the element",
			src:    refusalSource("for i := range xs", "total += xs[i] / 2"),
			anchor: "for i := range xs {",
		},
		{
			name:   "a shift of the element",
			src:    refusalSource("for i := range xs", "total += xs[i] << 1"),
			anchor: "for i := range xs {",
		},
		{
			name: "a call over the element",
			src: refusalSource("for i := range xs", "total += read(xs[i])") +
				"\nfunc read(x int) int { return x }\n",
			anchor: "for i := range xs {",
		},
		{
			name:   "an early exit",
			src:    refusalSource("for i := range xs", "if xs[i] == 0 {\n\t\t\tbreak\n\t\t}\n\t\ttotal += xs[i]"),
			anchor: "for i := range xs {",
		},
		{
			name:   "a conditional beside the safe assignment",
			src:    refusalSource("for i := range xs", "if xs[i] > 0 {\n\t\t\ttotal++\n\t\t}\n\t\ttotal += xs[i]"),
			anchor: "for i := range xs {",
		},
		{
			name:   "an assignment header",
			src:    refusalDeclaration("xs []int", "\tindex := 0\n\t", "for index = range xs", "total += xs[index]", "total", ""),
			anchor: "for index = range xs {",
		},
		{
			name:   "an array",
			src:    refusalDeclaration("xs [4]int", "", "for i := range xs", "total += xs[i]", "total", ""),
			anchor: "for i := range xs {",
		},
		{
			name:   "a string",
			src:    refusalDeclaration("xs string", "", "for i := range xs", "total += int(xs[i])", "total", ""),
			anchor: "for i := range xs {",
		},
		{
			name:   "an ill-typed declaration",
			src:    refusalDeclaration("xs []int", "", "for i := range xs", "total += xs[i]", "total + missing", ""),
			anchor: "for i := range xs {",
			broken: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped != tt.broken {
				t.Fatalf("the fixture's type errors are not what this case is about: %v", report.TypeErrors)
			}
			loop := findLoop(t, report, tt.src, tt.anchor)
			if loop.Trips != nil {
				t.Errorf("the loop states a trip count:\n%+v", *loop.Trips)
			}
			if loop.Supported() {
				t.Errorf("the loop reports a bound: %s (%s)", describeBound(loop), loop.Reason)
			}
		})
	}
}

// TestRangeKeyPermissionStaysInsideTheLoop covers the scope of the extension: the key
// admits one element of the ranged parameter inside the proved body and nowhere else.
// In each fixture the declaration keeps its unknown while the loops keep their own
// proofs, because the permission is carried on the body check alone.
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
			name: "an index before the loop", fn: "func Peek",
			src: "package demo\n\nfunc Peek(xs []int) int {\n\tfirst := xs[0]\n\ttotal := 0" + provedLoop +
				"\treturn total + first\n}\n",
			anchors: []string{"for i := range xs {"},
		},
		{
			name: "an index after the loop", fn: "func Peek",
			src: "package demo\n\nfunc Peek(xs []int) int {\n\ttotal := 0" + provedLoop +
				"\tfirst := xs[0]\n\treturn total + first\n}\n",
			anchors: []string{"for i := range xs {"},
		},
		{
			name: "an index between two loops", fn: "func Seq",
			src: "package demo\n\nfunc Seq(xs, ys []int) int {\n\ttotal := 0" + provedLoop +
				"\ttotal += ys[0]\n\tfor j := range ys {\n\t\ttotal += ys[j]\n\t}\n\treturn total\n}\n",
			anchors: []string{"for i := range xs {", "for j := range ys {"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			declaration := findResult(t, report, tt.src, analysis.TargetFunction, tt.fn)
			if declaration == nil {
				t.Fatalf("no result for %s", tt.fn)
			}
			if declaration.Supported() {
				t.Errorf("the declaration lifted a bound past an index outside the loop: %s (%s)",
					describeBound(*declaration), declaration.Reason)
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
	declaration := findResult(t, report, src, analysis.TargetFunction, "func Both")
	if declaration == nil {
		t.Fatal("no result for Both")
	}
	if got := describeBound(*declaration); got != "Θ(1 + n + m)/established" {
		t.Errorf("Both: bound = %s, want Θ(1 + n + m)/established (reason: %s)", got, declaration.Reason)
	}
}

// TestNestedRangesDoNotGainTheRangeKeyAccess keeps the extension out of nested ranges:
// the inner body is checked against a state that carries no key for the outer index, so
// an indexed access there leaves both loops unproved exactly as before. The sum reads
// the outer index so that the fixture is well typed and the inner loop is the only
// thing under test.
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
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	for _, anchor := range []string{"for i := range xs {", "for j := range ys {"} {
		loop := findLoop(t, report, src, anchor)
		if loop.Trips != nil || loop.Supported() {
			t.Errorf("the loop at %q states a proof nested ranges do not have:\n%s", anchor,
				dumpResults(report))
		}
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
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	loop := findLoop(t, report, src, "for i := range xs {")
	if loop.Trips != nil || loop.Supported() {
		t.Errorf("the fixed-body range states a proof it does not have:\n%s", dumpResults(report))
	}
}
