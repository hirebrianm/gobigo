package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func TestOptimizationAdviceStatesTheGuidance(t *testing.T) {
	src := triangularFixture()
	report, _ := analyzeSource(t, src)
	decl := resultAt(t, report, src, "func CountEqualPairs(")

	advice := decl.OptimizationAdvice()
	if advice == nil {
		t.Fatalf("the proved declaration carries no optimization advice:\n%s", dumpResults(report))
	}
	if advice.Size != decl.Time.Dimension {
		t.Errorf("advice size %+v, want the bound's %+v", advice.Size, decl.Time.Dimension)
	}
	for text, required := range map[string][]string{
		advice.Improvement:   {"frequency map", "expected O(1 + n)", "uniform hashing", "amortized", "prior frequency", "before incrementing", "every matching pair once"},
		advice.Tradeoff:      {"constant storage", "one entry per distinct value", "Θ(1 + d) auxiliary storage", "number of distinct input values", "Each stored frequency fits", "The same int result is returned even if the pair total overflows", "no worst-case", "guaranteed speedup"},
		advice.Prerequisites: {"only for the count", "built-in len and make", "successful allocation", "fresh table", "reads the same stable input in order", "unchanged", "no mutation through an alias", "no side effect to preserve", "single-element", "return zero"},
	} {
		for _, want := range required {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q in %q", want, text)
			}
		}
	}
	if !slices.Equal(advice.Assumptions, decl.Time.Assumptions) {
		t.Errorf("advice assumptions %v, want the bound's %v", advice.Assumptions, decl.Time.Assumptions)
	}
	if len(advice.Evidence) == 0 {
		t.Error("the advice carries no evidence")
	}
	// The guidance is advisory and belongs to the declaration alone. No other target in
	// the file carries it, and no time or space measure of the analyzed code is invented.
	stated := 0
	for _, result := range report.Results {
		if result.OptimizationAdvice() != nil {
			stated++
			if result.Target != decl.Target {
				t.Errorf("a second result carries advice at line %d", result.Target.Range.Start.Line)
			}
		}
	}
	if stated != 1 {
		t.Errorf("%d results carry advice, want exactly the declaration", stated)
	}
}

// triangularNamed is the reference declaration with the parameter and the size local
// renamed. Only the size local's declaration and both guards are rewritten; a bare n
// would also match the words around it.
func triangularNamed(parameter, size string) string {
	return strings.NewReplacer("values", parameter, "n :=", size+" :=", "< n;", "< "+size+";").
		Replace(triangularFixture())
}

// The size local is d, so the guidance must not reuse d for the distinct count.
var triangularSizeIsD = triangularNamed("values", "d")

// The parameter is d and the size local is k, so both letters the guidance would
// reach for are taken and it must fall back to a third.
var triangularBothDK = triangularNamed("d", "k")

// Use the declared size in the time bound and a distinct, uncollided symbol in the
// auxiliary storage bound, so one letter never names two different quantities.
func TestOptimizationAdviceFollowsTheSourceSymbol(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		symbol   string
		distinct string
	}{
		{name: "the size local is renamed", src: triangularRenamed, symbol: "total", distinct: "d"},
		{name: "the parameter owns n", src: triangularOwnsN, symbol: "size", distinct: "d"},
		{name: "the names are not ascii", src: triangularUnicode, symbol: "长度", distinct: "d"},
		{name: "the size local is d", src: triangularSizeIsD, symbol: "d", distinct: "k"},
		{name: "both d and k are taken", src: triangularBothDK, symbol: "k", distinct: "m"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			decl := resultAt(t, report, testCase.src, "func CountEqualPairs(")
			advice := decl.OptimizationAdvice()
			if advice == nil {
				t.Fatalf("the proved declaration carries no optimization advice:\n%s", dumpResults(report))
			}
			if !strings.Contains(advice.Improvement, "O(1 + "+testCase.symbol+")") ||
				decl.Time.Expression != "1 + "+testCase.symbol+"²" {
				t.Errorf("inconsistent original and proposed costs: %s, %s", decl.Time.Expression, advice.Improvement)
			}
			// The reference spelling must not leak into a declaration that does not use it.
			if strings.Contains(advice.Improvement, "O(1 + n)") {
				t.Errorf("the improvement keeps the reference symbol:\n%s", advice.Improvement)
			}
			if !strings.Contains(advice.Tradeoff, "Θ(1 + "+testCase.distinct+")") {
				t.Errorf("the tradeoff does not state the distinct storage bound Θ(1 + %s):\n%s", testCase.distinct, advice.Tradeoff)
			}
			// When the size symbol differs from the distinct symbol, the storage bound
			// must not restate the size symbol, which would name two quantities at once.
			if testCase.symbol != testCase.distinct &&
				strings.Contains(advice.Tradeoff, "Θ(1 + "+testCase.symbol+")") {
				t.Errorf("the tradeoff collides with the size symbol %s:\n%s", testCase.symbol, advice.Tradeoff)
			}
		})
	}
}

// TestOptimizationAdviceIsTiedToItsDeclaration covers the anchor the proof leaves on the
// record.
//
// Reasoning: the guidance was built for one exact declaration node, so the accessor requires
// the record's anchor to be that very node. A record whose target was cleared, moved onto the
// loop statement, or re-pointed at a different free function states nothing, even when the
// name is swapped to match, because the tie is node identity and not a name or a position.
// This is the reproduction of the misplaced-advice defect: a structurally different target
// must not be able to acquire guidance that belongs to the proved declaration alone.
func TestOptimizationAdviceIsTiedToItsDeclaration(t *testing.T) {
	src := triangularFixture() + `
func Total(values []int) int {
	count := 0
	for _, value := range values {
		count += value
	}
	return count
}
`
	report, _ := analyzeSource(t, src)
	decl := resultAt(t, report, src, "func CountEqualPairs(")
	base := decl.OptimizationAdvice()
	if base == nil {
		t.Fatalf("the proved declaration carries no optimization advice:\n%s", dumpResults(report))
	}
	outer := resultAt(t, report, src, "for i := 0; i < n; i++ {")
	other := resultAt(t, report, src, "func Total(")

	cases := []struct {
		name   string
		mutate func(analysis.Result) analysis.Result
	}{
		{name: "a nil target", mutate: func(r analysis.Result) analysis.Result { r.Target = nil; return r }},
		{
			name: "the target is moved onto the loop statement",
			mutate: func(r analysis.Result) analysis.Result {
				r.Target = outer.Target
				return r
			},
		},
		{
			name: "the target is another free function with its name swapped in",
			mutate: func(r analysis.Result) analysis.Result {
				r.Target = other.Target
				r.Name = other.Name
				return r
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if granted := testCase.mutate(decl).OptimizationAdvice(); granted != nil {
				t.Errorf("advice was granted to a record the proof does not support:\n%+v", *granted)
			}
		})
	}
}

// TestOptimizationAdviceStaysOffOtherShapes covers the absences.
//
// Reasoning: the guidance describes an alternative to a bound that was proved, so a
// declaration the triangular rule does not prove carries none. A shape near the pair, and
// a shape the rule never recognizes, both state nothing, and no near miss is handed
// advice just for resembling the proved declaration.
func TestOptimizationAdviceStaysOffOtherShapes(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "the shape is not the pair",
			src: `package demo

func Count(values []int) int {
	total := 0
	for _, value := range values {
		if value > 0 {
			total++
		}
	}
	return total
}
`,
		},
		{
			name: "the comparison reads a length",
			src:  triangularFixture(replace("values[j]", "values[n]")),
		},
		{
			// One premise changed: the guard tests inequality, so this counts pairs that
			// differ, and the equal-pair advice no longer describes the declaration.
			name: "the comparison is inequality, not equality",
			src:  triangularFixture(replace("values[i] == values[j]", "values[i] != values[j]")),
		},
		{name: "the accumulator is not returned", src: triangularFixture(replace("return count", "return n"))},
		{name: "len is shadowed by the package", src: triangularFixture(
			replace("package demo", "package demo\n\nfunc len([]int) int { return 3 }"),
		)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			for _, result := range report.Results {
				if result.OptimizationAdvice() != nil {
					t.Errorf("the %s result %q carries advice for a shape the rule does not prove:\n%s",
						result.Kind, result.Name, dumpResults(report))
				}
			}
		})
	}
}

// TestOptimizationAdviceRefusesRecordsItDidNotProve covers the refusals.
//
// Reasoning: the guidance is tied to the proof that built it, and the accessor refuses
// any record that is not standing on that proof. A record with no bound, off the
// declaration kind, unnamed, sized differently from the bound, grafted onto a near miss,
// half filled, or withdrawn from its precondition all state nothing, so a consumer can
// never render guidance the analysis did not prove.
func TestOptimizationAdviceRefusesRecordsItDidNotProve(t *testing.T) {
	src := triangularFixture()
	report, _ := analyzeSource(t, src)
	decl := resultAt(t, report, src, "func CountEqualPairs(")
	base := decl.OptimizationAdvice()
	if base == nil {
		t.Fatalf("the fixture proves no advice to mutate:\n%s", dumpResults(report))
	}

	cases := []struct {
		name   string
		mutate func(analysis.Result) analysis.Result
	}{
		{name: "no record at all", mutate: func(r analysis.Result) analysis.Result { r.Optimization = nil; return r }},
		{name: "different function name", mutate: func(r analysis.Result) analysis.Result { r.Name = "Other"; return r }},
		{name: "time without evidence", mutate: func(r analysis.Result) analysis.Result { r.Time.Evidence = nil; return r }},
		{name: "time rests on another assumption", mutate: func(r analysis.Result) analysis.Result {
			r.Time.Assumptions = []string{"input already sorted"}
			return r
		}},
		{name: "no bound of its own", mutate: func(r analysis.Result) analysis.Result { r.Time = analysis.Bound{}; return r }},
		{name: "off the declaration kind", mutate: func(r analysis.Result) analysis.Result { r.Kind = analysis.TargetStatement; return r }},
		{name: "unnamed", mutate: func(r analysis.Result) analysis.Result { r.Name = "  "; return r }},
		{
			name: "sized differently from the bound",
			mutate: func(r analysis.Result) analysis.Result {
				moved := *base
				moved.Size = analysis.Dimension{Name: "other", Symbol: "m", Definition: "m = len(other)"}
				r.Optimization = &moved
				return r
			},
		},
		{
			name: "blank improvement prose",
			mutate: func(r analysis.Result) analysis.Result {
				half := *base
				half.Improvement = "  "
				r.Optimization = &half
				return r
			},
		},
		{
			name: "a withdrawn precondition",
			mutate: func(r analysis.Result) analysis.Result {
				changed := *base
				changed.Assumptions = nil
				r.Optimization = &changed
				return r
			},
		},
		{
			name: "no evidence",
			mutate: func(r analysis.Result) analysis.Result {
				bare := *base
				bare.Evidence = nil
				r.Optimization = &bare
				return r
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if granted := testCase.mutate(decl).OptimizationAdvice(); granted != nil {
				t.Errorf("advice was granted to a record the proof does not support:\n%+v", *granted)
			}
		})
	}
}

// TestOptimizationValidGatesTheRecord covers the record gate on its own.
//
// Reasoning: the accessor reads the gate before it hands a record to a consumer, so the
// gate is checked directly here. The proved record passes, and a record with any half
// missing fails, which is what lets a grafted or half-filled record be refused without
// each consumer re-checking it.
func TestOptimizationValidGatesTheRecord(t *testing.T) {
	src := triangularFixture()
	report, _ := analyzeSource(t, src)
	proved := resultAt(t, report, src, "func CountEqualPairs(").OptimizationAdvice()
	if proved == nil {
		t.Fatalf("the fixture proves no advice to gate:\n%s", dumpResults(report))
	}
	if !proved.Valid() {
		t.Error("the proved record fails its own gate")
	}
	if (analysis.Optimization{}).Valid() {
		t.Error("the zero record passes the gate")
	}
}
