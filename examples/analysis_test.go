package examples_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/paths"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Empty fields mean the analyzer makes no such claim.
type spaces struct {
	additional, output, stack string
	conditional               bool
}

type want struct {
	name string

	time      string
	certainty analysis.Certainty
	space     spaces
	best      string
	worst     string

	advice    bool
	pairs     string
	amortized string
}

// Expected results in source order, independent of the analyzer.
var catalog = []struct {
	file  string
	decls []want
}{
	{"scalar.go", []want{
		{name: "Double", time: "Θ(1)", certainty: analysis.CertaintyEstablished,
			space: spaces{additional: "Θ(1)", output: "Θ(1)"},
		},
	}},
	{"traversal.go", []want{
		{name: "CountPositive", time: "Θ(1 + n)", certainty: analysis.CertaintyEstablished},
	}},
	{"recursion.go", []want{
		{name: "Depth", time: "Θ(1 + log₂ N)", certainty: analysis.CertaintyEstablished,
			space: spaces{additional: "Θ(1 + log₂ N)", output: "Θ(1)", stack: "Θ(1 + log₂ N)"},
		},
	}},
	{"search.go", []want{
		{name: "FirstIndex", time: "unknown", certainty: analysis.CertaintyUnknown, best: "Θ(1)", worst: "Θ(1 + n)"},
	}},
	{"pairs.go", []want{
		{name: "CountEqualPairs", time: "Θ(1 + n²)", certainty: analysis.CertaintyConditional, advice: true, pairs: "n·(n - 1)/2"},
		{name: "CountEqualPairsMap", time: "unknown", certainty: analysis.CertaintyUnknown,
			space: spaces{additional: "Θ(1 + d)", output: "Θ(1)", conditional: true},
		},
	}},
	{"carries.go", []want{
		{name: "CountCarries", time: "unknown", certainty: analysis.CertaintyUnknown, amortized: "Θ(1)"},
	}},
}

func TestExampleCatalog(t *testing.T) {
	for _, file := range catalog {
		t.Run(file.file, func(t *testing.T) {
			report := analyze(t, file.file)
			declared := functionResults(report)
			if len(declared) != len(file.decls) {
				t.Fatalf("%s holds %d functions, want %d", file.file, len(declared), len(file.decls))
			}
			for i, decl := range declared {
				if got := read(t, report, decl); got != file.decls[i] {
					t.Errorf("%s reports\n got %+v\nwant %+v", decl.Name, got, file.decls[i])
				}
			}
		})
	}
}

// Group loop results by the enclosing target so the two pair counters
// cannot inherit each other's evidence.
func read(t *testing.T, report analysis.Report, decl analysis.Result) want {
	t.Helper()
	facts := want{name: decl.Name, time: renderBound(decl.Time), certainty: decl.Time.Certainty}
	checkAssumptions(t, decl.Name+" time", facts.certainty, decl.Time.Assumptions)

	if space := decl.Space; space != nil {
		if !space.Supported() || space.Total != nil || space.CumulativeAllocation != nil {
			t.Errorf("%s has unexpected storage evidence: %+v", decl.Name, space)
		}
		facts.space = spaces{additional: renderBound(space.Additional), output: renderBound(space.Output), conditional: space.ConditionalMeasure() != nil}
		if space.Stack != nil {
			facts.space.stack = renderBound(*space.Stack)
		}
	}
	if cases := decl.Cases(); cases != nil {
		facts.best = render(cases.Best.Kind, cases.Best.Expression)
		facts.worst = render(cases.Worst.Kind, cases.Worst.Expression)
		if cases.Certainty != analysis.CertaintyConditional {
			t.Errorf("%s search cases certainty = %v, want conditional", decl.Name, cases.Certainty)
		}
		checkAssumptions(t, decl.Name+" search cases", cases.Certainty, cases.Assumptions)
	}
	facts.advice = decl.OptimizationAdvice() != nil

	triangular, amortized := 0, 0
	for _, one := range report.Results {
		if one.Target == nil || (one.Target != decl.Target && one.Target.Func != decl.Target) {
			continue
		}
		if (one.Triangular != nil || one.Amortized != nil) && one.Kind != analysis.TargetStatement {
			t.Errorf("%s loop record sits on a %s, want a statement", decl.Name, one.Kind)
		}
		if one.Triangular != nil {
			triangular++
			if one.Triangular.Certainty != analysis.CertaintyConditional {
				t.Errorf("%s comparison count must be conditional", decl.Name)
			}
			facts.pairs = one.Triangular.PairIterations
			checkAssumptions(t, decl.Name+" triangular counts", one.Triangular.Certainty, one.Triangular.Assumptions)
		}
		if record := one.AmortizedMeasure(); record != nil {
			amortized++
			facts.amortized = render(record.Kind, record.Expression)
			if record.Certainty != analysis.CertaintyEstablished {
				t.Errorf("%s amortized time certainty = %v, want established", decl.Name, record.Certainty)
			}
		}
	}
	if triangular > 1 || amortized > 1 {
		t.Errorf("%s holds %d triangular counts and %d amortized times, want one of each at most",
			decl.Name, triangular, amortized)
	}
	return facts
}

// checkAssumptions holds the analyzer's invariant: a conditional fact lists what it rests
// on, and an established one lists nothing.
func checkAssumptions(t *testing.T, what string, certainty analysis.Certainty, assumptions []string) {
	t.Helper()
	if (certainty == analysis.CertaintyConditional) != (len(assumptions) > 0) {
		t.Errorf("%s at certainty %v lists assumptions %v", what, certainty, assumptions)
	}
}

func renderBound(bound analysis.Bound) string {
	if !bound.Supported() {
		return "unknown"
	}
	return render(bound.Kind, bound.Expression)
}

// render states one bound, search case or amortized figure in that notation.
func render(kind analysis.Kind, expression string) string {
	return kind.String() + "(" + expression + ")"
}

func functionResults(report analysis.Report) []analysis.Result {
	var functions []analysis.Result
	for _, result := range report.Results {
		if result.Kind == analysis.TargetFunction {
			functions = append(functions, result)
		}
	}
	return functions
}

func analyze(t *testing.T, name string) analysis.Report {
	t.Helper()
	physical, err := paths.Resolve(".", name)
	if err != nil {
		t.Fatalf("resolve %s: %v", name, err)
	}
	snapshots, err := source.Load([]string{physical})
	if err != nil || len(snapshots) != 1 {
		t.Fatalf("load %s: %v", physical, err)
	}
	files := syntax.Discover(snapshots)
	if len(files) != 1 {
		t.Fatalf("discovery returned %d files for %s, want 1", len(files), physical)
	}
	if !files[0].Complete {
		t.Fatalf("%s did not parse completely: %v", physical, files[0].Diagnostics)
	}
	report, err := analysis.Analyze(files[0])
	if err != nil {
		t.Fatalf("analyze %s: %v", physical, err)
	}
	if report.IllTyped {
		t.Errorf("%s reported type errors: %v", physical, report.TypeErrors)
	}
	return report
}
