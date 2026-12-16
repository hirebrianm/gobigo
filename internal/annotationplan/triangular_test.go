package annotationplan_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/annotationplan"
)

// This file covers the counts one proved pair of dependent indexed loops projects onto
// its four targets. Every expected figure is written out here as the string the analysis
// states it in, so a renamed declaration is held to its own names and no expectation
// depends on a letter this package picked.

const (
	// pairSize is the size definition the canonical pair states.
	pairSize = "n = len(values)"
	// pairAssumption is the one precondition the pair's counts and its cost share.
	pairAssumption = "the predeclared len is not shadowed by a declaration in another file of the same package, " +
		"which this analysis cannot read"
	// unnamedLenAssumption is the same precondition as a bare length read states it.
	unnamedLenAssumption = "the predeclared name is not shadowed by a declaration in another file of the same " +
		"package, which this analysis cannot read"
	// pairLoopCount is the explanation a target of the pair gives in place of the generic
	// diagnostic its own counts contradict.
	pairLoopCount = "the counts of this target are known under an assumption, but its inclusive time is not"
)

// The four lines the canonical pair writes its targets on. Each is an anchor a test
// locates a target by, so no expectation restates a physical line number.
var pairAnchors = []string{
	"for i := 0; i < n; i++ {",
	"for j := i + 1; j < n; j++ {",
	"if values[i] == values[j] {",
	"count++",
}

// triangularSource is the canonical dependent pair: the outer index runs the whole input
// and the inner index starts past it, over one slice parameter of fixed-width scalars.
const triangularSource = "package demo\n" +
	"\n" +
	"// CountEqualPairs counts the unordered pairs of equal values.\n" +
	"func CountEqualPairs(values []int) int {\n" +
	"\tn := len(values)\n" +
	"\tcount := 0\n" +
	"\tfor i := 0; i < n; i++ {\n" +
	"\t\tfor j := i + 1; j < n; j++ {\n" +
	"\t\t\tif values[i] == values[j] {\n" +
	"\t\t\t\tcount++\n" +
	"\t\t\t}\n" +
	"\t\t}\n" +
	"\t}\n" +
	"\treturn count\n" +
	"}\n"

// pairFigures are the six counts one declaration's four targets state, in the order the
// requests carry them. Every one is written over the pair's own size symbol, so a fixture
// that renames the pair states different figures and this test holds it to them.
type pairFigures struct {
	outerIterations  string
	outerEvaluations string
	innerIterations  string
	innerEvaluations string
	comparison       string
	increment        string
}

// over writes the six figures of one pair over one size symbol.
func over(symbol string) pairFigures {
	pairs := symbol + "·(" + symbol + " - 1)/2"
	return pairFigures{
		outerIterations:  symbol + " (per execution)",
		outerEvaluations: symbol + " + 1 (per execution)",
		innerIterations:  pairs + " (total)",
		innerEvaluations: symbol + "·(" + symbol + " + 1)/2 (total)",
		comparison:       pairs + " (total)",
		increment:        "0 to " + pairs + " (total)",
	}
}

// counts are the six count fields in request order: the outer loop's two, the inner
// loop's two, the comparison's total and the increment's span.
func (f pairFigures) counts() [][2]string {
	return [][2]string{
		{"Iterations", f.outerIterations},
		{"Evaluations", f.outerEvaluations},
		{"Iterations", f.innerIterations},
		{"Evaluations", f.innerEvaluations},
		{"Evaluations", f.comparison},
		{"Executions", f.increment},
	}
}

// TestDependentPairCountsLandOnTheirOwnFourTargets covers the projection over the
// canonical pair at the default level.
//
// Reasoning: four targets carry a count and the other eight state nothing of the pair, so
// the whole request set is stated rather than the four alone. Each of the four states the
// pair's size and the one precondition exactly once, and none of them states a cost the
// count produced — the outer loop keeps the conditional bound the rules proved for it, the
// two statements inside the pair keep an unknown time with the reason its own counts make
// true, and the increment keeps its unconditional per-execution bound. Each loop still
// receives the requests of its own header, which placement then skips, so those are
// unchanged.
func TestDependentPairCountsLandOnTheirOwnFourTargets(t *testing.T) {
	_, file := load(t, "pairs.go", triangularSource)
	result := plan(t, file, annotationplan.Statements)
	lines := anchorLines(t, triangularSource, pairAnchors...)

	checkRequests(t, result.Requests, []wantRequest{
		{line: 4, block: true, separator: true, fields: [][2]string{
			{"Function", "CountEqualPairs"},
			{"Input size", pairSize},
			{"Time", "Θ(1 + n²) (conditional)"},
			{"Assumptions", pairAssumption},
		}},
		{line: 5, block: true, separator: false, fields: [][2]string{
			{"Time", "Θ(1) (conditional)"},
			{"Assumptions", unnamedLenAssumption},
		}},
		{line: 6, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"},
		}},
		{line: lines[0], block: true, separator: false, fields: [][2]string{
			{"Input size", pairSize},
			{"Time", "Θ(1 + n²) (conditional)"},
			{"Iterations", "n (per execution)"},
			{"Evaluations", "n + 1 (per execution)"},
			{"Assumptions", pairAssumption},
		}},
		{line: lines[0], block: false, separator: false, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: lines[0], block: false, separator: false, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: lines[1], block: true, separator: false, fields: [][2]string{
			{"Input size", pairSize},
			{"Time", "unknown (" + pairLoopCount + ")"},
			{"Iterations", "n·(n - 1)/2 (total)"},
			{"Evaluations", "n·(n + 1)/2 (total)"},
			{"Assumptions", pairAssumption},
		}},
		{line: lines[1], block: false, separator: false, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: lines[1], block: false, separator: false, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: lines[2], block: true, separator: false, fields: [][2]string{
			{"Input size", pairSize},
			{"Time", "unknown (" + pairLoopCount + ")"},
			{"Evaluations", "n·(n - 1)/2 (total)"},
			{"Assumptions", pairAssumption},
		}},
		{line: lines[3], block: true, separator: false, fields: [][2]string{
			{"Input size", pairSize},
			{"Time", "Θ(1)"},
			{"Executions", "0 to n·(n - 1)/2 (total)"},
			{"Assumptions", pairAssumption},
		}},
		{line: 14, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"},
		}},
	})
	requireExactNodes(t, file, result.Requests)

	for _, testCase := range []struct {
		name string
		line int
		want string
	}{
		{
			name: "the outer loop keeps its proved conditional bound beside its two counts",
			line: lines[0],
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(values)\n" +
				"// gobigo| Time: Θ(1 + n²) (conditional)\n" +
				"// gobigo| Iterations: n (per execution)\n" +
				"// gobigo| Evaluations: n + 1 (per execution)\n" +
				"// gobigo| Assumptions: the predeclared len is not shadowed by a declaration in another file of the\n" +
				"// gobigo+ same package, which this analysis cannot read\n" +
				"// gobigo:end\n",
		},
		{
			name: "the inner loop states the two figures summed over the whole pair",
			line: lines[1],
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(values)\n" +
				"// gobigo| Time: unknown (the counts of this target are known under an assumption, but its inclusive\n" +
				"// gobigo+ time is not)\n" +
				"// gobigo| Iterations: n·(n - 1)/2 (total)\n" +
				"// gobigo| Evaluations: n·(n + 1)/2 (total)\n" +
				"// gobigo| Assumptions: the predeclared len is not shadowed by a declaration in another file of the\n" +
				"// gobigo+ same package, which this analysis cannot read\n" +
				"// gobigo:end\n",
		},
		{
			name: "the guarded comparison states how many comparisons ran",
			line: lines[2],
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(values)\n" +
				"// gobigo| Time: unknown (the counts of this target are known under an assumption, but its inclusive\n" +
				"// gobigo+ time is not)\n" +
				"// gobigo| Evaluations: n·(n - 1)/2 (total)\n" +
				"// gobigo| Assumptions: the predeclared len is not shadowed by a declaration in another file of the\n" +
				"// gobigo+ same package, which this analysis cannot read\n" +
				"// gobigo:end\n",
		},
		{
			name: "the guarded increment states the span its executions cover",
			line: lines[3],
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(values)\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo| Executions: 0 to n·(n - 1)/2 (total)\n" +
				"// gobigo| Assumptions: the predeclared len is not shadowed by a declaration in another file of the\n" +
				"// gobigo+ same package, which this analysis cannot read\n" +
				"// gobigo:end\n",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			request := blockAt(t, result.Requests, testCase.line)
			if got := strings.Join(render(t, request), "\n") + "\n"; got != testCase.want {
				t.Errorf("the annotation for line %d renders as:\n%s\nwant:\n%s", testCase.line, got, testCase.want)
			}
		})
	}

	// No count became a cost, and no generic diagnostic survives beside the counts that
	// contradict it.
	for _, request := range result.Requests {
		text := describeFields(request.Annotation.Fields)
		if hasLabel(request.Annotation.Fields, "Cumulative time") {
			t.Errorf("line %d states a cumulative figure from a count: %s", request.Target.Range.Start.Line, text)
		}
		if strings.Contains(text, "could not prove this loop's total cost") ||
			strings.Contains(text, "conditional execution is not supported") {
			t.Errorf("line %d keeps a diagnostic its own counts contradict: %s",
				request.Target.Range.Start.Line, text)
		}
	}
}

// TestDependentPairCountsFollowSourceNames covers the names the projection renders.
//
// Reasoning: the pair is recognized by object identity and its fact states every figure
// in the source's own names, so the projection carries those names and never a letter it
// picked itself. Two declarations stand in for that, one with all four names replaced and
// one whose parameter owns the letter the size would otherwise take.
func TestDependentPairCountsFollowSourceNames(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		source  string
		anchors []string
		size    string
		symbol  string
	}{
		{
			name: "every name replaced",
			source: "package demo\n" +
				"\n" +
				"func CountEqualPairs(xs []int) int {\n" +
				"\ttotal := len(xs)\n" +
				"\tfound := 0\n" +
				"\tfor left := 0; left < total; left++ {\n" +
				"\t\tfor right := left + 1; right < total; right++ {\n" +
				"\t\t\tif xs[left] == xs[right] {\n" +
				"\t\t\t\tfound++\n" +
				"\t\t\t}\n" +
				"\t\t}\n" +
				"\t}\n" +
				"\treturn found\n" +
				"}\n",
			anchors: []string{
				"for left := 0; left < total; left++ {",
				"for right := left + 1; right < total; right++ {",
				"if xs[left] == xs[right] {",
				"found++",
			},
			size: "total = len(xs)", symbol: "total",
		},
		{
			name: "the parameter owns the default size letter",
			source: "package demo\n" +
				"\n" +
				"func CountEqualPairs(n []int) int {\n" +
				"\tsize := len(n)\n" +
				"\tcount := 0\n" +
				"\tfor i := 0; i < size; i++ {\n" +
				"\t\tfor j := i + 1; j < size; j++ {\n" +
				"\t\t\tif n[i] == n[j] {\n" +
				"\t\t\t\tcount++\n" +
				"\t\t\t}\n" +
				"\t\t}\n" +
				"\t}\n" +
				"\treturn count\n" +
				"}\n",
			anchors: []string{
				"for i := 0; i < size; i++ {",
				"for j := i + 1; j < size; j++ {",
				"if n[i] == n[j] {",
				"count++",
			},
			size: "size = len(n)", symbol: "size",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			_, file := load(t, "renamed.go", testCase.source)
			result := plan(t, file, annotationplan.Statements)
			if result.Report.IllTyped {
				t.Fatalf("the fixture does not type-check: %v", result.Report.TypeErrors)
			}
			lines := anchorLines(t, testCase.source, testCase.anchors...)
			figures := over(testCase.symbol)

			for index, want := range []struct {
				line   int
				fields [][2]string
			}{
				{lines[0], [][2]string{
					{"Input size", testCase.size},
					{"Time", "Θ(1 + " + testCase.symbol + "²) (conditional)"},
					{"Iterations", figures.outerIterations},
					{"Evaluations", figures.outerEvaluations},
					{"Assumptions", pairAssumption},
				}},
				{lines[1], [][2]string{
					{"Input size", testCase.size},
					{"Time", "unknown (" + pairLoopCount + ")"},
					{"Iterations", figures.innerIterations},
					{"Evaluations", figures.innerEvaluations},
					{"Assumptions", pairAssumption},
				}},
				{lines[2], [][2]string{
					{"Input size", testCase.size},
					{"Time", "unknown (" + pairLoopCount + ")"},
					{"Evaluations", figures.comparison},
					{"Assumptions", pairAssumption},
				}},
				{lines[3], [][2]string{
					{"Input size", testCase.size},
					{"Time", "Θ(1)"},
					{"Executions", figures.increment},
					{"Assumptions", pairAssumption},
				}},
			} {
				request := blockAt(t, result.Requests, want.line)
				checkFields(t, index, "line "+strconv.Itoa(want.line), request.Annotation.Fields, want.fields)
			}
		})
	}
}

// TestDependentPairCountsStayOffEveryOtherShape keeps the projection on the one shape.
//
// Reasoning: each case is the canonical pair with exactly one construct changed and the
// fixture still type-checks, so a refusal here rests on that one construct and on nothing
// else. A shape the rules do not recognize states no pair, so none of its targets carries
// any count field at all.
func TestDependentPairCountsStayOffEveryOtherShape(t *testing.T) {
	for _, testCase := range []struct {
		name string
		from string
		to   string
	}{
		{"the inner initialiser does not depend on the outer index", "j := i + 1;", "j := i;"},
		{"the inner post is not one increment statement", "j++ {", "j += 1 {"},
		{"the guard is not the equality the pair counts", "values[i] == values[j]", "values[i] != values[j]"},
		{"the body is not one increment statement", "count++", "count += 1;"},
		{"the size is not one direct read of len", "n := len(values)", "n := len(values) + 0"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			source := strings.Replace(triangularSource, testCase.from, testCase.to, 1)
			if source == triangularSource {
				t.Fatal("the fixture changed nothing, so the case names no construct")
			}
			_, file := load(t, "lookalike.go", source)
			result := plan(t, file, annotationplan.Statements)
			if result.Report.IllTyped {
				t.Fatalf("the fixture does not type-check: %v", result.Report.TypeErrors)
			}
			for _, request := range result.Requests {
				for _, label := range []string{"Iterations", "Evaluations", "Executions"} {
					if hasLabel(request.Annotation.Fields, label) {
						t.Errorf("line %d states %s for a shape the rules do not recognize: %s",
							request.Target.Range.Start.Line, label, describeFields(request.Annotation.Fields))
					}
				}
			}
		})
	}
}

// TestTwoDependentPairsKeepTheirOwnCounts covers a file that holds two of them.
//
// Reasoning: the counts belong to the four nodes one proof established, so a second pair
// in the same file states its own names and figures and no target of either pair carries
// the other's. Nothing about physical position decides this, which is what keeps two
// pairs apart even where their lines sit close together.
func TestTwoDependentPairsKeepTheirOwnCounts(t *testing.T) {
	const second = "func CountEqualTrips(xs []int) int {\n" +
		"\ttotal := len(xs)\n" +
		"\tfound := 0\n" +
		"\tfor left := 0; left < total; left++ {\n" +
		"\t\tfor right := left + 1; right < total; right++ {\n" +
		"\t\t\tif xs[left] == xs[right] {\n" +
		"\t\t\t\tfound++\n" +
		"\t\t\t}\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\treturn found\n" +
		"}\n"
	source := triangularSource + "\n" + second

	_, file := load(t, "twopairs.go", source)
	result := plan(t, file, annotationplan.Statements)
	if result.Report.IllTyped {
		t.Fatalf("the fixture does not type-check: %v", result.Report.TypeErrors)
	}
	// The second declaration opens on the line its own text starts at, which is the only
	// split the two groups need.
	split := 1 + strings.Count(source[:strings.Index(source, "func CountEqualTrips")], "\n")

	for _, group := range []struct {
		name   string
		size   string
		symbol string
		other  string
		from   int
		to     int
	}{
		{name: "the first declaration", size: pairSize, symbol: "n", other: "total = len(xs)",
			from: 1, to: split - 1},
		{name: "the second declaration", size: "total = len(xs)", symbol: "total", other: pairSize,
			from: split, to: 1 << 30},
	} {
		t.Run(group.name, func(t *testing.T) {
			var sizes []string
			var figures [][2]string
			for _, request := range result.Requests {
				line := request.Target.Range.Start.Line
				if line < group.from || line > group.to {
					continue
				}
				if strings.Contains(describeFields(request.Annotation.Fields), group.other) {
					t.Errorf("line %d states the other pair's size: %s", line,
						describeFields(request.Annotation.Fields))
				}
				if hasLabel(request.Annotation.Fields, "Input size") {
					sizes = append(sizes, fieldValue(t, request, "Input size"))
				}
				for _, field := range request.Annotation.Fields {
					if slices.Contains([]string{"Iterations", "Evaluations", "Executions"}, field.Label) {
						figures = append(figures, [2]string{field.Label, field.Value})
					}
				}
			}
			// The declaration states the size once and so does each of the four targets,
			// and the six figures are the pair's own counts over that one symbol.
			if want := []string{group.size, group.size, group.size, group.size, group.size}; !slices.Equal(sizes, want) {
				t.Errorf("this declaration states the sizes %v, want %q five times", sizes, group.size)
			}
			if want := over(group.symbol).counts(); !slices.Equal(figures, want) {
				t.Errorf("this declaration states %v, want %v", figures, want)
			}
		})
	}
}

// TestDependentPairCountsWidenWithTheLevel covers which levels carry the projection.
//
// Reasoning: a declaration summary states a declaration and never a statement inside it,
// so it carries no count. The three statements of the pair are control structures from
// the blocks level up, and the increment is a statement, so it arrives one level later. A
// wider level adds targets and never rewrites or drops one the narrower level covered.
func TestDependentPairCountsWidenWithTheLevel(t *testing.T) {
	_, file := load(t, "levels.go", triangularSource)
	lines := anchorLines(t, triangularSource, pairAnchors...)
	summary := plan(t, file, annotationplan.Summary)
	blocks := plan(t, file, annotationplan.Blocks)
	statements := plan(t, file, annotationplan.Statements)

	for _, request := range summary.Requests {
		for _, label := range []string{"Iterations", "Evaluations", "Executions"} {
			if hasLabel(request.Annotation.Fields, label) {
				t.Errorf("the summary states %s: %s", label, describeFields(request.Annotation.Fields))
			}
		}
	}
	checkSubsequence(t, blocks.Requests, summary.Requests)
	checkSubsequence(t, statements.Requests, blocks.Requests)

	// The blocks level adds exactly the three statements of the pair, and says nothing
	// about the other statements of the body.
	if got := targetLines(requestsOutside(blocks.Requests, summary.Requests)); !slices.Equal(got, lines[:3]) {
		t.Errorf("blocks adds the lines %v, want %v", got, lines[:3])
	}

	// The statements level adds the guarded increment, which is the one target of the pair
	// a statement level introduces. Every other statement of the body arrives with it.
	added := 0
	for _, request := range requestsOutside(statements.Requests, blocks.Requests) {
		if request.Target.Range.Start.Line != lines[3] {
			continue
		}
		added++
		if !hasLabel(request.Annotation.Fields, "Executions") {
			t.Errorf("the increment added at this level states no count: %s",
				describeFields(request.Annotation.Fields))
		}
	}
	if added != 1 {
		t.Errorf("this level adds %d requests for the guarded increment, want one", added)
	}
}

// targetLines lists the physical lines a set of requests starts on, in order.
func targetLines(requests []annotate.Request) []int {
	lines := make([]int, 0, len(requests))
	for _, request := range requests {
		lines = append(lines, request.Target.Range.Start.Line)
	}
	return lines
}

// anchorLines returns the physical line each anchor starts on, in the order given.
func anchorLines(t *testing.T, source string, anchors ...string) []int {
	t.Helper()
	lines := make([]int, 0, len(anchors))
	for _, anchor := range anchors {
		offset := strings.Index(source, anchor)
		if offset < 0 {
			t.Fatalf("the source holds no %q", anchor)
		}
		lines = append(lines, 1+strings.Count(source[:offset], "\n"))
	}
	return lines
}

// blockAt returns the request whose target starts on the given line and whose annotation
// is a block. A loop shares its line with the requests of its own header, so the form is
// what tells the loop's annotation apart from them.
func blockAt(t *testing.T, requests []annotate.Request, line int) annotate.Request {
	t.Helper()
	for _, request := range requests {
		if request.Target.Range.Start.Line == line && request.Annotation.Block {
			return request
		}
	}
	t.Fatalf("no block request targets line %d", line)
	return annotate.Request{}
}
