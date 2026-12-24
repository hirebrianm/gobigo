package examples_test

import (
	"go/ast"
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/paths"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Empty fields mean the analyzer makes no such claim.
type spaces struct {
	additional, output, stack, total string
	conditional                      bool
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

	// Counts of the declaration's own statement records by the statement each sits
	// on, so a duplicated or misplaced record fails the comparison: the first-match
	// records of one proved scan and the cumulative records over one loop entry.
	firstMatch firstMatchKinds
	cumulative cumulativeKinds
}

// firstMatchKinds counts the first-match records by the statement each sits on: the
// scan's loop, its single guard and the match return. Zero counts no record.
type firstMatchKinds struct{ loop, guard, hit int }

// cumulativeKinds counts the cumulative records by the statement each sits on: the
// conditional block and its increment. Zero counts no record.
type cumulativeKinds struct{ conditional, increment int }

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
		{name: "CountPositive", time: "Θ(1 + n)", certainty: analysis.CertaintyEstablished,
			space:      spaces{additional: "Θ(1)", output: "Θ(1)", total: "Θ(1 + n)"},
			cumulative: cumulativeKinds{conditional: 1, increment: 1},
		},
	}},
	{"recursion.go", []want{
		{name: "Depth", time: "Θ(1 + log₂ N)", certainty: analysis.CertaintyEstablished,
			space: spaces{additional: "Θ(1 + log₂ N)", output: "Θ(1)", stack: "Θ(1 + log₂ N)"},
		},
	}},
	{"search.go", []want{
		{name: "FirstIndex", time: "unknown", certainty: analysis.CertaintyUnknown, best: "Θ(1)", worst: "Θ(1 + n)",
			firstMatch: firstMatchKinds{loop: 1, guard: 1, hit: 1},
		},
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
	{"doubling.go", []want{
		{name: "FloorPower", time: "Θ(1 + log₂ N)", certainty: analysis.CertaintyEstablished,
			space: spaces{additional: "Θ(1)", output: "Θ(1)"},
		},
	}},
}

func TestExampleCatalog(t *testing.T) {
	var tally catalogTally
	for _, file := range catalog {
		t.Run(file.file, func(t *testing.T) {
			report := analyze(t, file.file)
			declared := functionResults(report)
			if len(declared) != len(file.decls) {
				t.Fatalf("%s holds %d functions, want %d", file.file, len(declared), len(file.decls))
			}
			for i, decl := range declared {
				got := read(t, report, decl)
				if got != file.decls[i] {
					t.Errorf("%s reports\n got %+v\nwant %+v", decl.Name, got, file.decls[i])
				}
				tally.add(t, decl, got)
			}
		})
	}
	tally.log(t)
}

// catalogTally counts what the checked declarations state about their own statements,
// on top of the per-declaration comparison. Every figure is observed from the actual
// analysis of those declarations, never asserted up front.
type catalogTally struct {
	declarations int
	established  int
	conditional  int
	unknown      int
	casePairs    int
	firstMatch   int
	cumulative   int
}

// add folds one checked declaration's single time, search cases and statement-record
// counts into the tally. The record counts come from the declaration's own results as
// read() observed them, so no declaration can carry a record another declaration
// proved as its own.
func (tally *catalogTally) add(t *testing.T, decl analysis.Result, got want) {
	t.Helper()
	tally.declarations++
	switch decl.Time.Certainty {
	case analysis.CertaintyEstablished:
		tally.established++
	case analysis.CertaintyConditional:
		tally.conditional++
	case analysis.CertaintyUnknown:
		tally.unknown++
	default:
		t.Errorf("%s states the single-time certainty %v", decl.Name, decl.Time.Certainty)
	}
	if decl.Cases() != nil {
		tally.casePairs++
	}
	tally.firstMatch += got.firstMatch.loop + got.firstMatch.guard + got.firstMatch.hit
	tally.cumulative += got.cumulative.conditional + got.cumulative.increment
}

// log states the coverage the catalog holds and logs what the run observed, in a fixed
// order, so one run reads like the next. The per-declaration comparison already fixes
// every expectation, so no global count is asserted here and a filtered run still logs
// only its own observations. The counts are observations of these fixtures, not a
// claim about how often the analyzer proves such shapes in general.
func (tally catalogTally) log(t *testing.T) {
	t.Helper()
	t.Logf("catalog tally: declarations = %d, established single times = %d, conditional single times = %d, "+
		"unknown single times = %d, search case pairs = %d, first-match statement counts = %d, "+
		"cumulative records = %d",
		tally.declarations, tally.established, tally.conditional, tally.unknown, tally.casePairs,
		tally.firstMatch, tally.cumulative)
}

// checkFirstMatch validates one statement record of a proved first-match scan against
// the search cases the same declaration states. The counts are conditional and they
// qualify those two cases: the guard and match return carry a cumulative figure while
// the loop record carries counts alone. A record off a statement or node, or with a
// misstated figure, fails here.
func checkFirstMatch(t *testing.T, decl analysis.Result, one analysis.Result,
	work *analysis.FirstMatchWork, cases *analysis.SearchCases,
) {
	t.Helper()
	if one.Kind != analysis.TargetStatement {
		t.Errorf("%s carries first-match counts on a %s, want a statement", decl.Name, one.Kind)
	}
	var iterations, evaluations, executions, bound string
	switch one.Target.Node.(type) {
	case *ast.ForStmt:
		iterations, evaluations = "0 if n = 0, otherwise 1 to n", "1 to n + 1"
	case *ast.IfStmt:
		evaluations, bound = "0 if n = 0, otherwise 1 to n", "O(n)"
	case *ast.ReturnStmt:
		returned := one.Target.Node.(*ast.ReturnStmt).Results
		if len(returned) != 1 {
			t.Errorf("%s states the match return on %d returned expressions, want one",
				decl.Name, len(returned))
			return
		}
		if ident, ok := returned[0].(*ast.Ident); !ok || ident.Name != "i" {
			t.Errorf("%s places the match record on the returned %T, want the identifier i rather than the miss return -1",
				decl.Name, returned[0])
			return
		}
		executions, bound = "0 if n = 0, otherwise 0 or 1", "O(1)"
	default:
		t.Errorf("%s states first-match counts on a %T, want the loop, the guard or the match return",
			decl.Name, one.Target.Node)
		return
	}
	if cases == nil {
		t.Errorf("%s states first-match counts with no search cases to qualify", decl.Name)
		return
	}
	if work.Certainty != analysis.CertaintyConditional {
		t.Errorf("%s states first-match counts at certainty %v, want conditional",
			decl.Name, work.Certainty)
	}
	if work.Size != cases.Size {
		t.Errorf("%s counts the size %+v, want the cases' %+v", decl.Name, work.Size, cases.Size)
	}
	if len(work.Assumptions) == 0 || !slices.Equal(work.Assumptions, cases.Assumptions) {
		t.Errorf("%s counts rest on %v, want the cases' %v", decl.Name, work.Assumptions, cases.Assumptions)
	}
	if work.Iterations != iterations || work.Evaluations != evaluations ||
		work.Executions != executions || work.CumulativeTime != bound {
		t.Errorf("%s states the %T counts iterations = %q, evaluations = %q, executions = %q and "+
			"bound = %q, want iterations = %q, evaluations = %q, executions = %q and bound = %q",
			decl.Name, one.Target.Node, work.Iterations, work.Evaluations, work.Executions,
			work.CumulativeTime, iterations, evaluations, executions, bound)
	}
}

// checkCumulative validates one work record measured over a loop entry, off the statement
// node it sits on. Such a record is work across the loop, established under no assumption,
// and it is never the cost of the declaration.
func checkCumulative(t *testing.T, decl analysis.Result, one analysis.Result,
	record *analysis.Cumulative, loops map[int]bool,
) {
	t.Helper()
	if one.Kind != analysis.TargetStatement {
		t.Errorf("%s carries a cumulative record on a %s, want a statement", decl.Name, one.Kind)
	}
	var over analysis.CumulativeLoop
	var kind analysis.Kind
	var count string
	switch one.Target.Node.(type) {
	case *ast.IfStmt:
		over, kind, count = analysis.CumulativeConditional, analysis.Theta, "n"
	case *ast.IncDecStmt:
		over, kind, count = analysis.CumulativeRange, analysis.BigO, "0 to n"
	default:
		t.Errorf("%s carries a cumulative record on a %T, want the conditional block or its increment",
			decl.Name, one.Target.Node)
		return
	}
	if record.Over != over || record.Kind != kind || record.Count != count {
		t.Errorf("%s carries over = %v, kind = %v and count = %q, want %v, %v and %q",
			decl.Name, record.Over, record.Kind, record.Count, over, kind, count)
	}
	if record.Certainty != analysis.CertaintyEstablished {
		t.Errorf("%s carries cumulative work at certainty %v, want established",
			decl.Name, record.Certainty)
	}
	if record.Scope != "one entry into the enclosing range loop" {
		t.Errorf("%s scopes cumulative work to %q, want the one enclosing range entry",
			decl.Name, record.Scope)
	}
	if !loops[record.Loop] {
		t.Errorf("%s scopes cumulative work to line %d, which is no loop of this declaration",
			decl.Name, record.Loop)
	}
	if symbol := record.Dimension.Symbol; symbol == "" || record.Expression != symbol {
		t.Errorf("%s states the cumulative growth %q over %+v, want the size symbol alone",
			decl.Name, record.Expression, record.Dimension)
	}
	if len(record.Evidence) == 0 {
		t.Errorf("%s carries cumulative work with no evidence", decl.Name)
	}
}

// Group results by the enclosing target so the pair counters and the statement-record
// counts cannot inherit another declaration's evidence.
func read(t *testing.T, report analysis.Report, decl analysis.Result) want {
	t.Helper()
	facts := want{name: decl.Name, time: renderBound(decl.Time), certainty: decl.Time.Certainty}
	checkAssumptions(t, decl.Name+" time", facts.certainty, decl.Time.Assumptions)

	if space := decl.Space; space != nil {
		if !space.Supported() || space.CumulativeAllocation != nil {
			t.Errorf("%s has unexpected storage evidence: %+v", decl.Name, space)
		}
		facts.space = spaces{additional: renderBound(space.Additional), output: renderBound(space.Output), conditional: space.ConditionalMeasure() != nil}
		if space.Stack != nil {
			facts.space.stack = renderBound(*space.Stack)
		}
		if space.Total != nil {
			facts.space.total = renderBound(*space.Total)
		}
	}
	cases := decl.Cases()
	if cases != nil {
		facts.best = render(cases.Best.Kind, cases.Best.Expression)
		facts.worst = render(cases.Worst.Kind, cases.Worst.Expression)
		if cases.Certainty != analysis.CertaintyConditional {
			t.Errorf("%s search cases certainty = %v, want conditional", decl.Name, cases.Certainty)
		}
		checkAssumptions(t, decl.Name+" search cases", cases.Certainty, cases.Assumptions)
	}
	facts.advice = decl.OptimizationAdvice() != nil

	// The loop lines of this declaration's own statements, so a cumulative record
	// cannot scope itself to a loop another declaration proved.
	loops := map[int]bool{}
	for _, one := range report.Results {
		if one.Target == nil || one.Target.Func != decl.Target {
			continue
		}
		switch one.Target.Node.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			loops[one.Target.Range.Start.Line] = true
		}
	}

	triangular, amortized := 0, 0
	var firstMatch firstMatchKinds
	var cumulative cumulativeKinds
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
		if work := one.FirstMatchWork(); work != nil {
			checkFirstMatch(t, decl, one, work, cases)
			switch one.Target.Node.(type) {
			case *ast.ForStmt:
				firstMatch.loop++
			case *ast.IfStmt:
				firstMatch.guard++
			case *ast.ReturnStmt:
				firstMatch.hit++
			}
		}
		if record := one.Cumulative; record != nil {
			checkCumulative(t, decl, one, record, loops)
			switch one.Target.Node.(type) {
			case *ast.IfStmt:
				cumulative.conditional++
			case *ast.IncDecStmt:
				cumulative.increment++
			}
		}
	}
	if triangular > 1 || amortized > 1 {
		t.Errorf("%s holds %d triangular counts and %d amortized times, want one of each at most",
			decl.Name, triangular, amortized)
	}
	facts.firstMatch = firstMatch
	facts.cumulative = cumulative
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
