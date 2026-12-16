package annotationplan

import (
	"go/ast"
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// dependentPair is the canonical pair of dependent indexed loops.
const dependentPair = `package demo

func CountEqualPairs(values []int) int {
	n := len(values)
	count := 0
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if values[i] == values[j] {
				count++
			}
		}
	}
	return count
}
`

// TestTriangularProjectionNeedsNoBound checks that the counts stand on their own.
//
// A proved count is not a proved time, so the projection reads the fact and never the
// bound beside it. Stripping the outer loop's bound leaves the four targets stating their
// counts exactly as before, with the unknown bound rendering the explanation its own
// counts make true and with no cost appearing anywhere.
func TestTriangularProjectionNeedsNoBound(t *testing.T) {
	report := analyzeDependentPair(t)
	outer := countedResult(t, report)

	proved := annotationFor(outer, targetStmt, triangularIndex(report)[outer.Target.Node])
	counted := outer
	counted.Time = analysis.Bound{}
	counted.Reason = "the analysis could not prove this loop's total cost from its control flow and body"
	unknown := annotationFor(counted, targetStmt, triangularIndex(stripBound(report))[outer.Target.Node])

	// Only the bound's rendering differs, and the fields stand in the same order, because
	// the counts were never read from the bound.
	want := proved
	want.Fields = slices.Clone(proved.Fields)
	for index, field := range want.Fields {
		if field.Label == "Time" {
			want.Fields[index].Value = "unknown (" + triangularReason + ")"
		}
	}
	if got, expected := fieldsOf(unknown), fieldsOf(want); !slices.Equal(got, expected) {
		t.Errorf("the stripped loop states %v, want its own fields with only the bound replaced: %v", got, expected)
	}
	if hasLabel(unknown, "Cumulative time") {
		t.Error("a count became a cost")
	}
}

// TestTriangularIndexSkipsWhatItCannotAttribute checks the two ways the index declines a
// fact. A fact whose tree does not still hold its four nodes, and a fact with no size to
// render, state nothing, and a second fact over a node the first one already speaks for
// leaves that node with the first fact alone rather than a blend of the two.
func TestTriangularIndexSkipsWhatItCannotAttribute(t *testing.T) {
	report := analyzeDependentPair(t)
	outer, inner := countedResult(t, report), innerResult(t, report)

	cases := []struct {
		name   string
		report analysis.Report
	}{
		{
			name: "a fact whose outer node is the pair's inner loop",
			report: analysis.Report{Results: []analysis.Result{
				{Target: inner.Target, Triangular: outer.Triangular},
			}},
		},
		{
			name: "a fact with no size to render",
			report: analysis.Report{Results: []analysis.Result{
				{Target: outer.Target, Triangular: unnamedFact(outer)},
			}},
		},
		{
			name: "a fact with no precondition to state",
			report: analysis.Report{Results: []analysis.Result{
				{Target: outer.Target, Triangular: assumptionFreeFact(outer)},
			}},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if index := triangularIndex(testCase.report); len(index) != 0 {
				t.Errorf("triangularIndex holds %d entries, want none", len(index))
			}
		})
	}

	t.Run("a contested node keeps one fact whole", func(t *testing.T) {
		contested := analysis.Report{Results: []analysis.Result{
			{Target: outer.Target, Triangular: outer.Triangular},
			{Target: outer.Target, Triangular: renamedFact(outer)},
		}}
		index := triangularIndex(contested)
		if len(index) != 4 {
			t.Fatalf("the contested pair indexes %d nodes, want its four", len(index))
		}
		for _, counts := range index {
			if counts.size != outer.Triangular.Size.Definition {
				t.Errorf("a contested node states the size %q, want the first fact's %q: one node "+
					"was left holding a blend of two pairs", counts.size, outer.Triangular.Size.Definition)
			}
		}
	})

	if index := triangularIndex(report); len(index) != 4 {
		t.Errorf("the analyzed pair indexes %d nodes, want its four", len(index))
	}
}

// TestTriangularIndexSkipsAnIncompleteFact checks that a fact carrying a gap in what the
// four targets render states nothing: a certainty other than conditional, a blank figure,
// or a condition left blank. Each case edits the one field it names and nothing else.
func TestTriangularIndexSkipsAnIncompleteFact(t *testing.T) {
	report := analyzeDependentPair(t)
	outer := countedResult(t, report)

	cases := []struct {
		name string
		edit func(*analysis.Triangular)
	}{
		{"the certainty is not conditional", func(fact *analysis.Triangular) {
			fact.Certainty = analysis.CertaintyEstablished
		}},
		{"one rendered figure is blank", func(fact *analysis.Triangular) { fact.PairIterations = "  " }},
		{"the precondition is blank", func(fact *analysis.Triangular) { fact.Assumptions = []string{" "} }},
		{"the evidence is missing", func(fact *analysis.Triangular) { fact.Evidence = nil }},
		{"one evidence clause is blank", func(fact *analysis.Triangular) { fact.Evidence = []string{"supported", "\t"} }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fact := *outer.Triangular
			testCase.edit(&fact)
			index := triangularIndex(analysis.Report{Results: []analysis.Result{
				{Target: outer.Target, Triangular: &fact},
			}})
			if len(index) != 0 {
				t.Errorf("triangularIndex holds %d entries, want none", len(index))
			}
		})
	}
}

// stripBound returns the report with every proved bound replaced by an unknown one, which
// is the state a counted loop the rules could not cost is in.
func stripBound(report analysis.Report) analysis.Report {
	stripped := report
	stripped.Results = slices.Clone(report.Results)
	for index := range stripped.Results {
		if stripped.Results[index].Triangular != nil {
			stripped.Results[index].Time = analysis.Bound{}
		}
	}
	return stripped
}

// unnamedFact returns the pair's own fact with no size stated.
func unnamedFact(result analysis.Result) *analysis.Triangular {
	fact := *result.Triangular
	fact.Size = analysis.Dimension{}
	return &fact
}

// renamedFact returns the pair's own fact stated over another size symbol.
func renamedFact(result analysis.Result) *analysis.Triangular {
	fact := *result.Triangular
	fact.Size.Symbol = "m"
	fact.Size.Definition = "m = len(values)"
	return &fact
}

// assumptionFreeFact returns the pair's own fact carrying no precondition, which is a
// state the analysis never reaches but the index must still decline.
func assumptionFreeFact(result analysis.Result) *analysis.Triangular {
	fact := *result.Triangular
	fact.Assumptions = nil
	return &fact
}

// fieldsOf states an annotation's fields as one line each, which is the shape the
// serializer emits and so the shape a reader of the file sees.
func fieldsOf(annotation annotate.Annotation) []string {
	lines := make([]string, 0, len(annotation.Fields))
	for _, field := range annotation.Fields {
		lines = append(lines, field.Label+": "+field.Value)
	}
	return lines
}

// hasLabel reports whether an annotation states a field of that name.
func hasLabel(annotation annotate.Annotation, label string) bool {
	for _, field := range annotation.Fields {
		if field.Label == label {
			return true
		}
	}
	return false
}

// countedResult returns the result carrying the pair's counts.
func countedResult(t *testing.T, report analysis.Report) analysis.Result {
	t.Helper()
	for _, result := range report.Results {
		if result.Triangular != nil {
			if _, ok := result.Target.Node.(*ast.ForStmt); !ok {
				t.Fatal("the pair's counts sit on a node that is not a loop")
			}
			return result
		}
	}
	t.Fatal("no result carries the pair's counts")
	return analysis.Result{}
}

// innerResult returns the result of the loop nested inside the one that carries the counts.
func innerResult(t *testing.T, report analysis.Report) analysis.Result {
	t.Helper()
	outer, ok := countedResult(t, report).Target.Node.(*ast.ForStmt)
	if !ok || outer.Body == nil || len(outer.Body.List) != 1 {
		t.Fatal("the pair's outer loop holds no single statement")
	}
	body := outer.Body.List
	for _, result := range report.Results {
		if result.Target.Node == body[0] {
			return result
		}
	}
	t.Fatal("no result describes the pair's inner loop")
	return analysis.Result{}
}

func analyzeDependentPair(t *testing.T) analysis.Report {
	t.Helper()
	snapshots := []source.Snapshot{{Path: "/pair.go", Data: []byte(dependentPair)}}
	file := syntax.Discover(snapshots)[0]
	if !file.Complete {
		t.Fatalf("fixture did not parse completely: %v", file.Diagnostics)
	}
	report, err := analysis.Analyze(file)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	return report
}
