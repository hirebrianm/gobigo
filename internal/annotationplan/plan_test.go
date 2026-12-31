package annotationplan_test

import (
	"fmt"
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/annotationplan"
)

// The expectations below are reasoned by hand from the cost model internal/analysis
// documents and the form rules the annotation specification states. Each fixture
// pairs a construct with the target set and the fields every annotation must carry,
// and the negative cases matter as much as the positive ones: a level that silently
// widened, or a bound that quietly became a constant, would still pass the positive
// cases.
//
// The reason strings are the analysis's own, quoted here so an expectation states
// what an annotation says rather than merely that it says something.

// The analysis's explanations for the shapes these fixtures contain.
const (
	reasonTypeDecl = "a package-level type declaration introduces a type; no run-time execution is reported for it"
	reasonVarDecl  = "a package-level var declaration is evaluated during initialization, outside the " +
		"per-invocation and per-execution scopes this package reports"
	reasonFor        = "the analysis could not prove this loop's total cost from its control flow and body"
	reasonRange      = "the total cost of this range loop is not established"
	causeRange       = reasonRange
	reasonBranch     = "GoBigO combines branch costs only when it recognizes the surrounding function or loop"
	reasonWalk       = "Walk is not a supported constant-time function: " + reasonFor + "; " + reasonBranch
	reasonUnresolved = "call through Println is not resolved to a supported operation"
	assumptionLen    = "the predeclared name is not shadowed by a declaration in another file of the same " +
		"package, which this analysis cannot read"
)

// knownFixture is the representative source: one established scalar function, one
// method, one top-level declaration of each kind, and one function whose cost is not
// established. It is gofmt-clean, so an end-to-end run over it is not refused for
// formatting.
//
// Add is the one declaration the storage rules prove, so its summary is also the one
// that carries the two space measures. Total is a method, Walk takes a slice and
// holds a loop and a branch, and neither is proved storage.
const knownFixture = "package demo\n" +
	"\n" +
	"import \"fmt\"\n" +
	"\n" +
	"type Counter struct{ total int }\n" +
	"\n" +
	"var limit = 10\n" +
	"\n" +
	"// Add sums two counts.\n" +
	"func Add(a, b int) int {\n" +
	"\tsum := a + b\n" +
	"\treturn sum\n" +
	"}\n" +
	"\n" +
	"// Total reports the counter.\n" +
	"func (c Counter) Total() int {\n" +
	"\treturn c.total\n" +
	"}\n" +
	"\n" +
	"// Walk sums a slice and prints the total.\n" +
	"func Walk(xs []int) int {\n" +
	"\tn := len(xs)\n" +
	"\ttotal := 0\n" +
	"\tfor i := 0; i < n; i++ {\n" +
	"\t\ttotal += xs[i]\n" +
	"\t}\n" +
	"\tif total > 0 {\n" +
	"\t\tfmt.Println(total)\n" +
	"\t}\n" +
	"\tvar local = n * 2\n" +
	"\treturn total + local\n" +
	"}\n"

// TestSummaryLevelAnnotatesDeclarationsOnly covers the summary level: a separated
// summary block above every function, method, and top-level declaration, and nothing
// at a statement.
//
// Reasoning: a type declaration introduces a type and performs no run-time work, and
// a var declaration is evaluated during initialization, so neither is inside the
// per-invocation or per-execution scope the analysis reports — both are unknown,
// stated explicitly rather than defaulted. Add and Total are straight-line bodies of
// supported scalar operations, so both are established constant. Walk contains a loop
// and a branch, so its inclusive cost is unknown. The import is excluded.
//
// addSummaryFields is the summary the proved scalar function Add receives at every
// level: its name, its time, and the two storage measures the analysis proved.
var addSummaryFields = [][2]string{
	{"Function", "Add"}, {"Time", "Θ(1)"},
	{"Additional space", "Θ(1)"}, {"Output space", "Θ(1)"},
}

// TestScalarSummaryCarriesSpaceAtEveryLevel asserts the two storage measures on the
// one proved declaration summary, with their exact labels, values and order, at each
// of the five detail levels. Widening the level adds targets and content elsewhere;
// it never adds, drops, reorders, or rewrites one of these fields.
//
// Reasoning: Add is a straight-line body of supported scalar work with one unnamed
// scalar result, so the storage rules prove both measures for it. The educational
// level alone adds the reasoning behind the bound beside them.
func TestScalarSummaryCarriesSpaceAtEveryLevel(t *testing.T) {
	const reasonAdd = "every statement in the body is a supported constant-time operation"

	educational := append(append([][2]string{}, addSummaryFields...), [2]string{"Reason", reasonAdd})
	_, file := load(t, "space.go", knownFixture)
	for _, tc := range []struct {
		level annotationplan.Detail
		want  [][2]string
	}{
		{annotationplan.Summary, addSummaryFields},
		{annotationplan.Blocks, addSummaryFields},
		{annotationplan.Statements, addSummaryFields},
		{annotationplan.Expressions, addSummaryFields},
		{annotationplan.Educational, educational},
	} {
		t.Run(string(tc.level), func(t *testing.T) {
			result := plan(t, file, tc.level)
			summary := targetAt(t, result.Requests, 10)
			if !summary.Annotation.Block || !summary.Annotation.Separator {
				t.Errorf("line 10 renders as block=%v separator=%v, want a separated block",
					summary.Annotation.Block, summary.Annotation.Separator)
			}
			checkFields(t, 0, "line 10", summary.Annotation.Fields, tc.want)
		})
	}
}

// cloneFixture pairs the slice allocation and copying proof with the one declaration
// the scalar storage rules prove. Clone states a conditional Θ(1 + n) time bound and
// the three conditional measures in the one size the bound names, over the one
// condition they share, so the summary states each of them once.
const cloneFixture = "package demo\n" +
	"\n" +
	"// Twice doubles a scalar.\n" +
	"func Twice(x int) int {\n" +
	"\ty := x + x\n" +
	"\treturn y\n" +
	"}\n" +
	"\n" +
	"// Clone copies values into a fresh slice.\n" +
	"func Clone(values []int) []int {\n" +
	"\tout := make([]int, len(values))\n" +
	"\tcopy(out, values)\n" +
	"\treturn out\n" +
	"}\n"

// reasonClone is the analysis's explanation of the clone's conditional time bound,
// which the educational level states beside the summary's fields. It is the bound's
// own evidence, joined in order: the source-fixed shape, the cost model's charge and
// its one refusal, the three charges the model makes for the body's work, and the
// fixed setup an empty input still pays.
const reasonClone = "the source is one make of a fresh []int destination of n elements, one copy of " +
	"the parameter into that destination, and the return of the destination; the logical per-element " +
	"cost model charges the work below and claims no promise about the Go run-time, its allocation " +
	"behavior or an exact instruction count; make initializes the fresh destination at most linearly " +
	"in its length n; the destination and the source have equal length n, so copy performs exactly " +
	"n fixed-cost element copies and no others, whatever the elements hold; the return hands back " +
	"the destination's one fixed-width descriptor; an empty input copies no element but still pays " +
	"the fixed setup of the three statements"

// storageLabels are the fields a proved storage record and the size it names put on
// an annotation, and no other result does.
var storageLabels = []string{"Input size", "Additional space", "Output space", "Cumulative allocation"}

// TestCloneSummaryCarriesConditionalSpaceAtEveryLevel asserts the conditional
// Θ(1 + n) time, the size, the three conditional measures, and the one shared
// condition on the summary of the slice allocation and copying proof, at each of
// the five detail levels.
//
// Reasoning: Clone's time and its three measures are conditional and state the one
// size and the one condition, so the summary renders them once each through the
// rendering a conditional bound uses. The size and the condition belong to the
// declaration alone: no total is stated, because output space and cumulative
// allocation are two measures of the one backing store. The educational level adds
// the bound's own evidence beside the fields.
//
// The scalar sibling is proved storage too and keeps its two established constants.
// Every conditional label belongs to Clone alone, stated once over the whole file,
// and reaches no statement and no other target at any level.
func TestCloneSummaryCarriesConditionalSpaceAtEveryLevel(t *testing.T) {
	summary := [][2]string{
		{"Function", "Clone"},
		{"Input size", "n = len(values)"},
		{"Time", "Θ(1 + n) (conditional)"},
		{"Additional space", "Θ(1) (conditional)"},
		{"Output space", "Θ(n) (conditional)"},
		{"Cumulative allocation", "Θ(n) (conditional)"},
		{"Assumptions", "make, len and copy resolve to the built-ins; allocation succeeds"},
	}
	scalar := [][2]string{
		{"Function", "Twice"}, {"Time", "Θ(1)"},
		{"Additional space", "Θ(1)"}, {"Output space", "Θ(1)"},
	}
	educationalClone := append(append([][2]string{}, summary...), [2]string{"Reason", reasonClone})
	educationalScalar := append(append([][2]string{}, scalar...),
		[2]string{"Reason", "every statement in the body is a supported constant-time operation"})
	_, file := load(t, "clone.go", cloneFixture)
	for _, tc := range []struct {
		level  annotationplan.Detail
		clone  [][2]string
		scalar [][2]string
	}{
		{annotationplan.Summary, summary, scalar},
		{annotationplan.Blocks, summary, scalar},
		{annotationplan.Statements, summary, scalar},
		{annotationplan.Expressions, summary, scalar},
		{annotationplan.Educational, educationalClone, educationalScalar},
	} {
		t.Run(string(tc.level), func(t *testing.T) {
			result := plan(t, file, tc.level)
			clone := targetAt(t, result.Requests, 10)
			if !clone.Annotation.Block || !clone.Annotation.Separator {
				t.Errorf("line 10 renders as block=%v separator=%v, want a separated block",
					clone.Annotation.Block, clone.Annotation.Separator)
			}
			checkFields(t, 0, "line 10", clone.Annotation.Fields, tc.clone)
			checkFields(t, 1, "line 4", targetAt(t, result.Requests, 4).Annotation.Fields, tc.scalar)
			// The size, the three conditional measures, and the condition belong to
			// the clone alone, so each is stated once over the whole file apart from
			// the scalar summary's own two constant measures.
			for _, label := range append(append([]string{}, storageLabels...), "Assumptions") {
				if count := countLabel(result.Requests, 4, label); count != 1 {
					t.Errorf("%q is stated on %d targets besides the scalar summary, want one:\n%s",
						label, count, describeRequests(result.Requests))
				}
			}
		})
	}
}

// TestCloneSizeFollowsTheOccupiedSymbol keeps the size's symbol the one the analysis
// chose when the source already uses it.
//
// Reasoning: the parameter is itself named n, so the proof states its size in m and
// defines it as m = len(n). The definition, the conditional time bound and the two
// linear measures move together; the shared condition does not.
func TestCloneSizeFollowsTheOccupiedSymbol(t *testing.T) {
	const source = "package demo\n" +
		"\n" +
		"// Clone copies n into a fresh slice.\n" +
		"func Clone(n []int) []int {\n" +
		"\tout := make([]int, len(n))\n" +
		"\tcopy(out, n)\n" +
		"\treturn out\n" +
		"}\n"
	_, file := load(t, "clone.go", source)
	checkFields(t, 0, "line 4", targetAt(t, plan(t, file, annotationplan.Summary).Requests, 4).Annotation.Fields,
		[][2]string{
			{"Function", "Clone"},
			{"Input size", "m = len(n)"},
			{"Time", "Θ(1 + m) (conditional)"},
			{"Additional space", "Θ(1) (conditional)"},
			{"Output space", "Θ(m) (conditional)"},
			{"Cumulative allocation", "Θ(m) (conditional)"},
			{"Assumptions", "make, len and copy resolve to the built-ins; allocation succeeds"},
		})
}

// TestUnprovedStorageStatesNoFields covers what a refused or partial proof leaves
// behind: the declaration keeps its time alone.
//
// Reasoning: each source below is the clone shape with one fact the proof requires
// missing, shadowed, or broken, so the analysis states no storage record for it. A
// record the proof does not hold as a whole states no field at all — no size, no
// measure, no condition — and the summary is exactly the time-only block a
// declaration without storage carried before any measure existed.
func TestUnprovedStorageStatesNoFields(t *testing.T) {
	const body = "\tout := make([]int, len(values))\n\tcopy(out, values)\n\treturn out\n"
	for _, tc := range []struct{ name, source string }{
		{"shadowedLen", "package demo\n\nfunc len(xs []int) int { return 0 }\n\n// Clone copies values.\n" +
			"func Clone(values []int) []int {" + body + "}\n"},
		{"shadowedCopy", "package demo\n\nfunc copy(dst, src []int) {}\n\n// Clone copies values.\n" +
			"func Clone(values []int) []int {" + body + "}\n"},
		{"shadowedMake", "package demo\n\nfunc make(typ int, size int) int { return 0 }\n\n// Clone copies values.\n" +
			"func Clone(values []int) []int {" + body + "}\n"},
		{"noCopy", "package demo\n\n// Clone allocates a fresh slice.\n" +
			"func Clone(values []int) []int {\n\tout := make([]int, len(values))\n\treturn out\n}\n"},
		{"differentResult", "package demo\n\n// Clone counts the values it copies.\n" +
			"func Clone(values []int) int {\n\tout := make([]int, len(values))\n\tcopy(out, values)\n" +
			"\treturn len(out)\n}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, file := load(t, "clone.go", tc.source)
			requests := plan(t, file, annotationplan.Educational).Requests
			clone := summaryOf(t, requests, "Clone")
			fields := clone.Annotation.Fields
			if len(fields) != 2 || fields[0].Label != "Function" || fields[0].Value != "Clone" {
				t.Fatalf("the summary of Clone is not its name beside one field: %s", describeFields(fields))
			}
			if time := clone.Annotation.Fields[1]; time.Label != "Time" || !strings.HasPrefix(time.Value, "unknown (") {
				t.Errorf("Clone states %q where an unknown time and its explanation are expected", describeFields(clone.Annotation.Fields))
			}
			for _, label := range append(append([]string{}, storageLabels...), "Assumptions") {
				if hasLabel(clone.Annotation.Fields, label) {
					t.Errorf("the refused proof left %q on Clone's summary: %s", label, describeFields(clone.Annotation.Fields))
				}
			}
		})
	}
}

// summaryOf returns the request whose annotation names the given symbol.
func summaryOf(t *testing.T, requests []annotate.Request, symbol string) annotate.Request {
	t.Helper()
	for _, request := range requests {
		for _, field := range request.Annotation.Fields {
			if (field.Label == "Function" || field.Label == "Method") && field.Value == symbol {
				return request
			}
		}
	}
	t.Fatalf("no summary names %s", symbol)
	return annotate.Request{}
}

// countLabel counts the targets other than the one on the excluded line whose
// annotation carries the label.
func countLabel(requests []annotate.Request, excluded int, label string) int {
	count := 0
	for _, request := range requests {
		if request.Target.Range.Start.Line != excluded && hasLabel(request.Annotation.Fields, label) {
			count++
		}
	}
	return count
}

func TestSummaryLevelAnnotatesDeclarationsOnly(t *testing.T) {
	_, file := load(t, "summary.go", knownFixture)
	result := plan(t, file, annotationplan.Summary)

	checkRequests(t, result.Requests, []wantRequest{
		{line: 5, block: true, separator: true, fields: [][2]string{{"Time", "unknown (" + reasonTypeDecl + ")"}}},
		{line: 7, block: true, separator: true, fields: [][2]string{{"Time", "unknown (" + reasonVarDecl + ")"}}},
		{line: 10, block: true, separator: true, fields: addSummaryFields},
		{line: 16, block: true, separator: true, fields: [][2]string{
			{"Method", "Total"}, {"Time", "Θ(1)"}},
		},
		{line: 21, block: true, separator: true, fields: [][2]string{
			{"Function", "Walk"}, {"Time", "unknown (" + reasonWalk + ")"}},
		},
	})
	requireExactNodes(t, file, result.Requests)
}

// TestMethodAndFunctionAreDistinctSymbolLabels covers the method-versus-function
// naming: a declaration with a receiver is named as a method and one without as a
// function, and the two labels never appear on one annotation.
func TestMethodAndFunctionAreDistinctSymbolLabels(t *testing.T) {
	_, file := load(t, "names.go", knownFixture)
	result := plan(t, file, annotationplan.Summary)

	var functions, methods int
	for _, request := range result.Requests {
		funcDecl, ok := request.Target.Node.(*ast.FuncDecl)
		if !ok {
			continue
		}
		want := "Function"
		if funcDecl.Recv != nil && len(funcDecl.Recv.List) > 0 {
			want = "Method"
		}
		var symbols int
		for _, field := range request.Annotation.Fields {
			switch field.Label {
			case "Function", "Method":
				symbols++
				if field.Label != want {
					t.Errorf("%s is named with the %q label, want %q",
						funcDecl.Name.Name, field.Label, want)
				}
				if field.Value != funcDecl.Name.Name {
					t.Errorf("%s is named %q, want its own declared name",
						funcDecl.Name.Name, field.Value)
				}
			}
		}
		if symbols != 1 {
			t.Errorf("%s carries %d symbol labels, want exactly one", funcDecl.Name.Name, symbols)
		}
		if want == "Function" {
			functions++
		} else {
			methods++
		}
	}
	if functions != 2 || methods != 1 {
		t.Errorf("the fixture names %d functions and %d methods, want 2 and 1", functions, methods)
	}
}

// TestBlocksLevelAddsControlStructures covers the blocks level: the same declaration
// summaries plus an annotation at each control structure, and still nothing at an
// ordinary statement.
//
// Reasoning: a loop's trip count and a branch's taken path are both values the
// analysis does not evaluate, so both controls are unknown with their own specific
// reason. The statements inside them are not targets at this level.
func TestBlocksLevelAddsControlStructures(t *testing.T) {
	_, file := load(t, "blocks.go", knownFixture)
	result := plan(t, file, annotationplan.Blocks)

	checkRequests(t, result.Requests, blocksWants())
}

// blocksWants is the blocks-level target set, reused as the narrower set the wider
// level must contain unchanged.
//
// The loop and the branch are blocks rather than compact lines: their explanations
// are full sentences that run past the serializer's column budget, and a compact
// line has no continuation to wrap them into. Rendering them as blocks keeps the
// whole explanation instead of truncating it.
func blocksWants() []wantRequest {
	return []wantRequest{
		{line: 5, block: true, separator: true, fields: [][2]string{{"Time", "unknown (" + reasonTypeDecl + ")"}}},
		{line: 7, block: true, separator: true, fields: [][2]string{{"Time", "unknown (" + reasonVarDecl + ")"}}},
		{line: 10, block: true, separator: true, fields: addSummaryFields},
		{line: 16, block: true, separator: true, fields: [][2]string{
			{"Method", "Total"}, {"Time", "Θ(1)"}},
		},
		{line: 21, block: true, separator: true, fields: [][2]string{
			{"Function", "Walk"}, {"Time", "unknown (" + reasonWalk + ")"}},
		},
		{line: 24, block: true, fields: [][2]string{{"Time", "unknown (" + reasonFor + ")"}}},
		{line: 27, block: true, fields: [][2]string{{"Time", "unknown (" + reasonBranch + ")"}}},
	}
}

// TestStatementsLevelIsTheDefaultAndAddsStatements covers the default level: the
// declaration summaries, the control structures, and every supported statement, in
// discovery order.
//
// Reasoning: the scalar declarations and returns in Add, Total, and Walk are
// established constants. Walk's len of a slice is conditional — the analysis cannot
// read a sibling file that might shadow len — so it carries the certainty tag and the
// assumption it depends on. The loop's init and post statements and its body keep
// their own results even though the loop itself is unknown.
func TestStatementsLevelIsTheDefaultAndAddsStatements(t *testing.T) {
	_, file := load(t, "statements.go", knownFixture)
	empty := plan(t, file, "")
	explicit := plan(t, file, annotationplan.Statements)

	if len(empty.Requests) != len(explicit.Requests) {
		t.Fatalf("the empty level produced %d requests and statements produced %d; the default must be statements",
			len(empty.Requests), len(explicit.Requests))
	}
	if annotationplan.Detail("").String() != string(annotationplan.Statements) {
		t.Errorf("Detail(\"\").String() = %q, want %q",
			annotationplan.Detail("").String(), annotationplan.Statements)
	}

	blocks := plan(t, file, annotationplan.Blocks)
	// Widening the level adds targets and never reorders, rewrites, or drops one the
	// narrower level already covered. The two plans analyze the file separately, so
	// the sets are compared by what each request says rather than by a shared prefix.
	checkSubsequence(t, explicit.Requests, blocks.Requests)

	// What statements adds over blocks: the scalar declarations and returns in Add,
	// Total, and Walk; the conditional len and the statement it feeds; the loop's
	// init and post statements; the unresolved call; and the local declaration, which
	// renders as the separated block a declaration receives.
	checkRequests(t, requestsOutside(explicit.Requests, blocks.Requests), []wantRequest{
		{line: 11, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: 12, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: 17, fields: [][2]string{{"Time", "Θ(1)"}}},
		{
			line: 22, block: true,
			fields: [][2]string{{"Time", "Θ(1) (conditional)"}, {"Assumptions", assumptionLen}},
		},
		{line: 23, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: 24, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: 24, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: 25, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: 28, fields: [][2]string{{"Time", "unknown (" + reasonUnresolved + ")"}}},
		{line: 30, block: true, separator: true, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: 31, fields: [][2]string{{"Time", "Θ(1)"}}},
	})
	requireExactNodes(t, file, explicit.Requests)
}

// TestUnknownControlFlowKeepsKnownBodyWork covers the rule that an unknown
// control-flow cost must not erase separately known work inside it.
//
// Reasoning: the loop ranges over a slice expression rather than over the parameter
// itself, so no rule states a count or a cost for it, but every statement in its body
// still has a per-execution result, and the body's own results are requested
// independently of the loop's.
func TestUnknownControlFlowKeepsKnownBodyWork(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"func Sum(xs []int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor _, x := range xs[1:] {\n" +
		"\t\ttotal += x\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	_, file := load(t, "body.go", src)
	result := plan(t, file, annotationplan.Statements)

	// Line 3 is the function and carries the declaration summary; line 4 is the
	// initialization before the loop; line 5 is the range statement; line 6 is the
	// accumulation inside it; line 8 is the return. All five keep their own results —
	// the unknown loop neither swallows the statements around it nor the one inside it.
	checkRequests(t, result.Requests, []wantRequest{
		{line: 3, block: true, separator: true, fields: [][2]string{
			{"Function", "Sum"},
			// The declaration frames the loop's root cause rather than repeating
			// the loop's whole explanation.
			{"Time", "unknown (Sum is not a supported constant-time function: " + causeRange + ")"},
		}},
		{line: 4, fields: [][2]string{{"Time", "Θ(1)"}}},
		// The shorter reason now fits a compact annotation.
		{line: 5, fields: [][2]string{{"Time", "unknown (" + reasonRange + ")"}}},
		{line: 6, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: 8, fields: [][2]string{{"Time", "Θ(1)"}}},
	})

	// The known statement inside the unknown loop is still a supported result in the
	// report, which is what makes an erasure detectable rather than merely absent.
	var known int
	for _, r := range result.Report.Results {
		if r.Target.Range.Start.Line == 6 && r.Supported() {
			known++
		}
	}
	if known != 1 {
		t.Errorf("the accumulation inside the unknown loop has %d supported results, want 1", known)
	}
}

// TestLocalDeclarationIsASeparatedBlock covers the local declaration statement: it is
// a statement target at the statements level only, and it receives the separated block
// a declaration receives rather than a compact line that would become its
// documentation (rule P12).
func TestLocalDeclarationIsASeparatedBlock(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"func Store() int {\n" +
		"\tvar limit = 10\n" +
		"\treturn limit\n" +
		"}\n"

	_, file := load(t, "local.go", src)
	statements := plan(t, file, annotationplan.Statements)
	checkRequests(t, statements.Requests, []wantRequest{
		{line: 3, block: true, separator: true, fields: [][2]string{
			{"Function", "Store"}, {"Time", "Θ(1)"}},
		},
		{line: 4, block: true, separator: true, fields: [][2]string{{"Time", "Θ(1)"}}},
		{line: 5, fields: [][2]string{{"Time", "Θ(1)"}}},
	})

	// The blocks level covers control structures only, so the declaration statement is
	// not a target there.
	blocks := plan(t, file, annotationplan.Blocks)
	if len(blocks.Requests) != 1 || blocks.Requests[0].Target.Range.Start.Line != 3 {
		t.Fatalf("the blocks level targets %d requests, want only the function on line 3:\n%s",
			len(blocks.Requests), dumpRequests(t, blocks.Requests))
	}
}

// TestExpressionAndClosureResultsAreNotTargets covers the two result kinds that are
// reported but never requested: an expression result, whose interior has no insertion
// point, and a function literal, which the placement rules do not accept as a target.
//
// Reasoning: the arithmetic inside the short declaration is a result of the analysis
// and stays in the report, but no comment can be placed inside the statement's token
// span. The closure is classified per invocation of the literal, and the literal is
// not a declaration.
func TestExpressionAndClosureResultsAreNotTargets(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"func Compute(a int) int {\n" +
		"\tsum := a * 2\n" +
		"\tdouble := func(x int) int { return x * 2 }\n" +
		"\treturn double(sum)\n" +
		"}\n"

	_, file := load(t, "expr.go", src)
	result := plan(t, file, annotationplan.Statements)

	var expressions, closures int
	for _, r := range result.Report.Results {
		switch r.Target.Node.(type) {
		case *ast.BinaryExpr, *ast.CallExpr:
			expressions++
		case *ast.FuncLit:
			closures++
		}
	}
	if expressions == 0 || closures == 0 {
		t.Fatalf("the fixture reports %d expression and %d closure results; both must be present to be excluded",
			expressions, closures)
	}
	for _, request := range result.Requests {
		switch request.Target.Node.(type) {
		case *ast.BinaryExpr, *ast.CallExpr, *ast.FuncLit:
			t.Errorf("line %d requested an annotation for %T, which is not a target",
				request.Target.Range.Start.Line, request.Target.Node)
		}
	}
}

// TestImportIsNeverATarget covers the import exclusion: an import is resolved by the
// compiler, and an annotation above it would separate it from a cgo preamble.
func TestImportIsNeverATarget(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"import \"fmt\"\n" +
		"\n" +
		"func Print() {\n" +
		"\tfmt.Println(1)\n" +
		"}\n"

	_, file := load(t, "import.go", src)
	result := plan(t, file, annotationplan.Statements)

	// The import is a reported result of the analysis, so its absence from the
	// requests is a selection decision rather than a missing finding.
	var reported bool
	for _, r := range result.Report.Results {
		if r.Target.Range.Start.Line == 3 {
			reported = true
		}
	}
	if !reported {
		t.Error("the import produced no analysis result, so its exclusion is untested")
	}
	for _, request := range result.Requests {
		if request.Target.Range.Start.Line == 3 {
			t.Error("the import on line 3 received an annotation request")
		}
	}
}

// TestUnknownIsAnExplicitResultNotADefault covers the honesty rule for a result the
// rules do not cover: the annotation states an unknown with the analysis's own
// specific reason, and never a constant and never nothing.
//
// Reasoning: no importer is installed, so strings.Fields is outside this analysis and
// the call has no established cost. The annotation must say so, and the reason must
// be the analysis's own statement rather than a guess this package invented.
func TestUnknownIsAnExplicitResultNotADefault(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"import \"strings\"\n" +
		"\n" +
		"func Shape(s string) int {\n" +
		"\twords := strings.Fields(s)\n" +
		"\tn := len(words)\n" +
		"\treturn n\n" +
		"}\n"

	_, file := load(t, "unknown.go", src)
	result := plan(t, file, annotationplan.Statements)

	for _, request := range result.Requests {
		for _, line := range render(t, request) {
			if strings.Contains(line, "Θ") {
				t.Errorf("line %d renders %q, which claims a bound the analysis did not establish",
					request.Target.Range.Start.Line, line)
			}
		}
	}

	var unknowns int
	for _, r := range result.Report.Results {
		if r.Supported() {
			continue
		}
		unknowns++
		if r.Reason == "" {
			t.Errorf("line %d is unknown with no reason", r.Target.Range.Start.Line)
		}
	}
	if unknowns == 0 {
		t.Error("the fixture produced no unknown result, so the case is untested")
	}
}

// TestSpaceIsNotInferredFromConstantTime covers the negative that matters most here:
// a declaration whose time bound is supported and whose storage the rules do not
// prove carries no space field, and neither does any statement of it.
//
// Reasoning: Length reads a slice length, so its Θ(1) is conditional on the built-in
// not being shadowed, and its parameter is a slice the storage rules do not admit. A
// constant cost is not a storage claim, so the summary states the bound and its
// assumption and nothing about storage.
func TestSpaceIsNotInferredFromConstantTime(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Length reports a slice length.\n" +
		"func Length(xs []int) int {\n" +
		"\tn := len(xs)\n" +
		"\treturn n\n" +
		"}\n"

	_, file := load(t, "length.go", src)
	result := plan(t, file, annotationplan.Educational)

	var supported int
	for _, r := range result.Report.Results {
		if r.Kind == analysis.TargetFunction && r.Supported() {
			supported++
			if r.Space != nil {
				t.Errorf("the declaration states a space record the rules did not prove")
			}
		}
	}
	if supported != 1 {
		t.Fatalf("the fixture produced %d supported declarations, want one", supported)
	}
	for _, request := range result.Requests {
		for _, field := range request.Annotation.Fields {
			if field.Label == "Additional space" || field.Label == "Output space" {
				t.Errorf("line %d carries %q, and no storage proof supports it",
					request.Target.Range.Start.Line, field.Label)
			}
		}
	}
}

// TestNoUnrequestedFieldsAreInvented covers the scope limit: no annotation may carry
// a storage measure the analysis did not prove, an execution count, an input-size
// symbol, or a field no result supports.
//
// The two space measures the analysis proves for a scalar function are the one
// exception, and they are allowed on that declaration's summary alone — never on a
// method, a statement, an expression target, or a declaration whose storage the rules
// leave unknown.
func TestNoUnrequestedFieldsAreInvented(t *testing.T) {
	_, file := load(t, "scope.go", knownFixture)
	result := plan(t, file, annotationplan.Statements)

	forbidden := map[string]bool{
		"Input size": true, "Iterations": true, "Evaluations": true, "Executions": true,
		"Total space": true,
		"Stack space": true, "Peak retained": true, "Cumulative allocation": true,
		"Time (best)": true, "Time (worst)": true, "Time (expected)": true,
		"Time (amortized)": true, "Local time": true, "Cumulative time": true,
		"Subexpression": true, "Bound": true, "Improvement": true, "Trade-off": true,
		"Prerequisites": true, "Limitations": true, "Reason": true,
	}
	space := map[string]bool{"Additional space": true, "Output space": true}
	measures := 0
	for _, request := range result.Requests {
		summary := request.Target.Range.Start.Line == 10
		for _, field := range request.Annotation.Fields {
			if forbidden[field.Label] {
				t.Errorf("line %d carries the %q field, which no analysis result supports",
					request.Target.Range.Start.Line, field.Label)
			}
			if !space[field.Label] {
				continue
			}
			if !summary {
				t.Errorf("line %d carries the %q field, and only the proved scalar summary may",
					request.Target.Range.Start.Line, field.Label)
				continue
			}
			measures++
		}
	}
	if measures != 2 {
		t.Errorf("the proved scalar summary carries %d space measures, want 2", measures)
	}
}

// TestUnknownDetailLevelsAreRejected covers the explicit rejection: a level that is
// not one of the five is an error naming it and listing the implemented levels, and
// every implemented level is accepted, with the empty level meaning statements.
//
// The message is compared exactly, because it is the whole of what a caller is told:
// it must call the level invalid, name it, list every implemented level, and state
// that statements is the default rather than whichever level the list ends on.
func TestUnknownDetailLevelsAreRejected(t *testing.T) {
	_, file := load(t, "levels.go", knownFixture)

	for _, detail := range []annotationplan.Detail{"Expressions", "Educational", "expression", "detail", "x"} {
		t.Run(string(detail), func(t *testing.T) {
			result, err := annotationplan.Plan(file, detail)
			if err == nil {
				t.Fatalf("Plan(%q) succeeded with %d requests, want an error", detail, len(result.Requests))
			}
			want := fmt.Sprintf("gobigo: %q is not a valid annotation detail level; the implemented levels "+
				"are summary, blocks, statements (the default), expressions, and educational", detail)
			if err.Error() != want {
				t.Errorf("Plan(%q) error is\n%q\nwant\n%q", detail, err, want)
			}
			if !strings.Contains(err.Error(), string(detail)) {
				t.Errorf("Plan(%q) error %q does not name the level", detail, err)
			}
			if len(result.Requests) != 0 || len(result.Report.Results) != 0 {
				t.Errorf("Plan(%q) returned %d requests and %d results, want none",
					detail, len(result.Requests), len(result.Report.Results))
			}
			// Provider validates before any file work, so the same refusal comes from
			// it without a file being analyzed at all.
			if provider, err := annotationplan.Provider(detail); err == nil && provider != nil {
				t.Errorf("Provider(%q) succeeded, want an error", detail)
			}
		})
	}

	for _, detail := range []annotationplan.Detail{"", annotationplan.Summary, annotationplan.Blocks,
		annotationplan.Statements, annotationplan.Expressions, annotationplan.Educational} {
		if _, err := annotationplan.Provider(detail); err != nil {
			t.Errorf("Provider(%q): %v", detail, err)
		}
		if _, err := annotationplan.Plan(file, detail); err != nil {
			t.Errorf("Plan(%q): %v", detail, err)
		}
	}
}

// TestSerializationUsesTheOwnedGrammar checks the rendered lines verbatim for the
// forms the mapping produces, so the markers, the certainty tag, the wrapped
// continuation, and the separator are asserted as text rather than as fields.
func TestSerializationUsesTheOwnedGrammar(t *testing.T) {
	_, file := load(t, "grammar.go", knownFixture)
	result := plan(t, file, annotationplan.Statements)

	cases := []struct {
		name string
		line int
		want string
	}{
		{
			name: "an established declaration summary is a separated block",
			line: 10,
			want: "// gobigo:begin\n" +
				"// gobigo| Function: Add\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo| Additional space: Θ(1)\n" +
				"// gobigo| Output space: Θ(1)\n" +
				"// gobigo:end:sep\n",
		},
		{
			name: "a conditional statement carries its tag and its assumption",
			line: 22,
			want: "// gobigo:begin\n" +
				"// gobigo| Time: Θ(1) (conditional)\n" +
				"// gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the\n" +
				"// gobigo+ same package, which this analysis cannot read\n" +
				"// gobigo:end\n",
		},
		{
			name: "an explanation too long for one line is wrapped, not truncated",
			line: 24,
			want: "// gobigo:begin\n" +
				"// gobigo| Time: unknown (the analysis could not prove this loop's total cost from its control flow\n" +
				"// gobigo+ and body)\n" +
				"// gobigo:end\n",
		},
		{
			name: "a short unknown stays compact",
			line: 28,
			want: "// gobigo Time: unknown (call through Println is not resolved to a supported operation)\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := targetAt(t, result.Requests, tc.line)
			if got := strings.Join(render(t, request), "\n") + "\n"; got != tc.want {
				t.Errorf("the annotation for line %d renders as:\n%s\nwant:\n%s", tc.line, got, tc.want)
			}
		})
	}
}

// TestLinearAnnotationsCarrySizeAndCount covers the mapping for the one bound the
// analysis proves to grow: the declaration's summary and the loop's own annotation
// each name the input size the bound grows in, the loop additionally states the body
// count the analysis established for it, and no other target gains either field.
//
// Reasoning: Sum holds exactly one range loop over its own slice parameter with
// straight-line fixed-width scalar body work, so the loop and the declaration that
// holds exactly that loop both carry Θ(1 + n) in n = len(values). Input size is a
// block-only field, so both targets render as blocks rather than compact lines. The
// count belongs to the loop alone — an enclosing declaration's block states the
// target's own bound and no iteration count of a statement inside it. The statement the
// loop's body holds is the one target that carries the work of that one entry instead:
// the size taken at range entry, its own Θ(1), and the cumulative time and execution
// count the analysis established for it over one entry into the loop. The statements
// beside the loop are established constants outside that body and carry none of them.
//
// Sum is also the canonical slice sum, so its storage rules prove three measures and
// its summary alone carries them, after the size and the bound. The loop, the body
// statement, and the two constants beside them carry no storage field.
func TestLinearAnnotationsCarrySizeAndCount(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Sum adds a slice.\n" +
		"func Sum(values []int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor _, v := range values {\n" +
		"\t\ttotal += v\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	_, file := load(t, "sum.go", src)
	result := plan(t, file, annotationplan.Statements)

	checkRequests(t, result.Requests, []wantRequest{
		{line: 4, block: true, separator: true, fields: [][2]string{
			{"Function", "Sum"},
			{"Input size", "n = len(values)"},
			{"Time", "Θ(1 + n)"},
			{"Additional space", "Θ(1)"},
			{"Output space", "Θ(1)"},
			{"Total space", "Θ(1 + n)"}},
		},
		{line: 5, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
		{line: 6, block: true, separator: false, fields: [][2]string{
			{"Input size", "n = len(values)"},
			{"Time", "Θ(1 + n)"},
			{"Iterations", "n (per execution)"}},
		},
		{line: 7, block: true, separator: false, fields: [][2]string{
			{"Input size", "n = len(values) at range entry"},
			{"Time", "Θ(1)"},
			{"Cumulative time", "Θ(n)"},
			{"Executions", "n (per execution)"}},
		},
		{line: 9, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
	})
	requireExactNodes(t, file, result.Requests)

	// The rendered lines, verbatim: the size precedes the bound it explains, the
	// count follows it on the loop alone, the body statement's three extra fields
	// follow in canonical order, and every form stays inside the owned grammar the
	// serializer defines.
	cases := []struct {
		name string
		line int
		want string
	}{
		{
			name: "the declaration summary is a separated block carrying the size and the three measures",
			line: 4,
			want: "// gobigo:begin\n" +
				"// gobigo| Function: Sum\n" +
				"// gobigo| Input size: n = len(values)\n" +
				"// gobigo| Time: Θ(1 + n)\n" +
				"// gobigo| Additional space: Θ(1)\n" +
				"// gobigo| Output space: Θ(1)\n" +
				"// gobigo| Total space: Θ(1 + n)\n" +
				"// gobigo:end:sep\n",
		},
		{
			name: "the loop is a block carrying the size, the bound, and its count",
			line: 6,
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(values)\n" +
				"// gobigo| Time: Θ(1 + n)\n" +
				"// gobigo| Iterations: n (per execution)\n" +
				"// gobigo:end\n",
		},
		{
			name: "the body statement states its own bound and the work of one entry",
			line: 7,
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(values) at range entry\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo| Cumulative time: Θ(n)\n" +
				"// gobigo| Executions: n (per execution)\n" +
				"// gobigo:end\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := targetAt(t, result.Requests, tc.line)
			if got := strings.Join(render(t, request), "\n") + "\n"; got != tc.want {
				t.Errorf("the annotation for line %d renders as:\n%s\nwant:\n%s", tc.line, got, tc.want)
			}
		})
	}
}

// TestHalvingAnnotationsCarrySizeAndBothCounts covers the mapping for a proved
// halving loop: its own annotation and the declaration that holds it each name the
// input size, the loop additionally states the two exact counts the analysis
// established for it, and no other target gains either.
//
// Reasoning: Halve holds one proved halving loop as its first statement and a closing
// return of that same parameter, so the loop is Θ(1 + log₂ N) per entry and the
// declaration lifts that bound, stated in the same size. `Input size` is a block-only
// field, so both render as blocks, and the loop's says when the value was taken —
// `at loop entry` — because a statement before the loop may have changed the parameter
// in a declaration the lift does not cover. `Iterations` and `Evaluations` carry the
// body and guard counts with their mandatory scope qualifier, and neither is a bound:
// the bound is in `Time`. The halving assignment is a direct statement of that proved
// body, so it carries the same size, its own Θ(1), and the cumulative time and exact
// count the analysis established for it over one entry into the loop. Counted — whose
// loop the rules refuse — carries no count and no cumulative work. The loop's condition
// carries none either, because it is an expression and never a target, and the loop
// already reports that operation's count as `Evaluations`.
//
// The declaration's own summary also carries the two constant storage measures the
// halving rule proves for that signature.
func TestHalvingAnnotationsCarrySizeAndBothCounts(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Halve divides n by two while n is greater than one.\n" +
		"func Halve(n int) int {\n" +
		"\tfor n > 1 {\n" +
		"\t\tn /= 2\n" +
		"\t}\n" +
		"\treturn n\n" +
		"}\n" +
		"\n" +
		"// Counted counts something else too, so its loop is refused.\n" +
		"func Counted(n int) int {\n" +
		"\tstep := 0\n" +
		"\tfor n > 1 {\n" +
		"\t\tn /= 2\n" +
		"\t\tstep++\n" +
		"\t}\n" +
		"\treturn step + n\n" +
		"}\n"

	_, file := load(t, "halve.go", src)
	result := plan(t, file, annotationplan.Statements)

	unknownLoop := "unknown (" + reasonFor + ")"
	checkRequests(t, result.Requests, []wantRequest{
		{line: 4, block: true, separator: true, fields: [][2]string{
			{"Function", "Halve"},
			{"Input size", "N = max(1, n)"},
			{"Time", "Θ(1 + log₂ N)"},
			{"Additional space", "Θ(1)"},
			{"Output space", "Θ(1)"}},
		},
		{line: 5, block: true, separator: false, fields: [][2]string{
			{"Input size", "N = max(1, n) at loop entry"},
			{"Time", "Θ(1 + log₂ N)"},
			{"Iterations", "⌊log₂ N⌋ (per execution)"},
			{"Evaluations", "⌊log₂ N⌋ + 1 (per execution)"}},
		},
		{line: 6, block: true, separator: false, fields: [][2]string{
			{"Input size", "N = max(1, n) at loop entry"},
			{"Time", "Θ(1)"},
			{"Cumulative time", "Θ(log₂ N)"},
			{"Executions", "⌊log₂ N⌋ (per execution)"}},
		},
		{line: 8, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
		{line: 12, block: true, separator: true, fields: [][2]string{
			{"Function", "Counted"},
			{"Time", "unknown (Counted is not a supported constant-time function: " + reasonFor + ")"}},
		},
		{line: 13, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
		{line: 14, block: true, separator: false, fields: [][2]string{
			{"Time", unknownLoop}},
		},
		{line: 15, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
		{line: 16, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
		{line: 18, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
	})
	requireExactNodes(t, file, result.Requests)

	for _, tc := range []struct {
		name string
		line int
		want string
	}{
		{
			name: "the declaration summary is a separated block carrying the size and the two storage measures",
			line: 4,
			want: "// gobigo:begin\n" +
				"// gobigo| Function: Halve\n" +
				"// gobigo| Input size: N = max(1, n)\n" +
				"// gobigo| Time: Θ(1 + log₂ N)\n" +
				"// gobigo| Additional space: Θ(1)\n" +
				"// gobigo| Output space: Θ(1)\n" +
				"// gobigo:end:sep\n",
		},
		{
			name: "the loop is a block carrying the size, the bound, and both counts",
			line: 5,
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: N = max(1, n) at loop entry\n" +
				"// gobigo| Time: Θ(1 + log₂ N)\n" +
				"// gobigo| Iterations: ⌊log₂ N⌋ (per execution)\n" +
				"// gobigo| Evaluations: ⌊log₂ N⌋ + 1 (per execution)\n" +
				"// gobigo:end\n",
		},
		{
			name: "the halving statement states its own bound and the work of one entry",
			line: 6,
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: N = max(1, n) at loop entry\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo| Cumulative time: Θ(log₂ N)\n" +
				"// gobigo| Executions: ⌊log₂ N⌋ (per execution)\n" +
				"// gobigo:end\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := targetAt(t, result.Requests, tc.line)
			if got := strings.Join(render(t, request), "\n") + "\n"; got != tc.want {
				t.Errorf("the annotation for line %d renders as:\n%s\nwant:\n%s", tc.line, got, tc.want)
			}
		})
	}
}

// TestBodyWorkAnnotationsStayScopedToOneLoop covers two proved loops in one body and
// one loop the rules did not prove.
//
// Reasoning: each of the two loops is proved over its own parameter, so each body
// statement carries the size of the loop that holds it — the same symbol n, but two
// different definitions, and an annotation that mixed them up would state a size the
// statement is not counted in. The guarded loop is not proved at all, so its body
// statement is the ordinary compact constant it always was: no size, no cumulative
// time, and no execution count.
func TestBodyWorkAnnotationsStayScopedToOneLoop(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"func Both(values []int, other []int) int {\n" +
		"\tfirst := 0\n" +
		"\tsecond := 0\n" +
		"\tfor _, v := range values {\n" +
		"\t\tfirst += v\n" +
		"\t}\n" +
		"\tfor _, v := range other {\n" +
		"\t\tsecond += v\n" +
		"\t}\n" +
		"\treturn first + second\n" +
		"}\n" +
		"\n" +
		"// Guarded stops early, so nothing about its body is proved.\n" +
		"func Guarded(values []int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor _, v := range values {\n" +
		"\t\tif v == 0 {\n" +
		"\t\t\tcontinue\n" +
		"\t\t}\n" +
		"\t\ttotal += v\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	_, file := load(t, "both.go", src)
	result := plan(t, file, annotationplan.Statements)

	for _, want := range []struct {
		line int
		want string
	}{
		{line: 7, want: "Input size: n = len(values) at range entry | Time: Θ(1) | Cumulative time: Θ(n) | " +
			"Executions: n (per execution)"},
		{line: 10, want: "Input size: n = len(other) at range entry | Time: Θ(1) | Cumulative time: Θ(n) | " +
			"Executions: n (per execution)"},
		{line: 22, want: "Time: Θ(1)"},
	} {
		request := targetAt(t, result.Requests, want.line)
		if got := describeFields(request.Annotation.Fields); got != want.want {
			t.Errorf("the annotation for line %d states %q, want %q", want.line, got, want.want)
		}
		if want.line != 22 && !request.Annotation.Block {
			t.Errorf("the annotation for line %d is compact, want the block a size field requires",
				want.line)
		}
	}
}

// TestHalvingAssignmentKeepsTheLoopFactWithoutALift covers the assignment's record
// where the composition around it is not the one the declaration lift accepts.
//
// Reasoning: a parameter already named N is stated in M, so the size and both counts
// follow that symbol and never the parameter's own name. A preceding reassignment
// leaves the loop proved and the declaration unlifted, which is a fact about the
// composition and not about the loop: the assignment still carries the size, the exact
// count, and the growth the loop established. The record belongs to a statement, so a
// level that requests declarations and control structures alone carries none of it.
func TestHalvingAssignmentKeepsTheLoopFactWithoutALift(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Halve halves N.\n" +
		"func Halve(N int) int {\n" +
		"\tfor N > 1 {\n" +
		"\t\tN = N / 2\n" +
		"\t}\n" +
		"\treturn N\n" +
		"}\n"

	_, file := load(t, "renamed.go", src)
	result := plan(t, file, annotationplan.Statements)

	const size = "M = max(1, N) at loop entry"
	for _, want := range []struct {
		line int
		want string
	}{
		{line: 5, want: "Input size: " + size + " | Time: Θ(1 + log₂ M) | " +
			"Iterations: ⌊log₂ M⌋ (per execution) | Evaluations: ⌊log₂ M⌋ + 1 (per execution)"},
		{line: 6, want: "Input size: " + size + " | Time: Θ(1) | Cumulative time: Θ(log₂ M) | " +
			"Executions: ⌊log₂ M⌋ (per execution)"},
	} {
		request := targetAt(t, result.Requests, want.line)
		if got := describeFields(request.Annotation.Fields); got != want.want {
			t.Errorf("the annotation for line %d states %q, want %q", want.line, got, want.want)
		}
		if !request.Annotation.Block {
			t.Errorf("the annotation for line %d is compact, want the block a size field requires",
				want.line)
		}
	}

	// The unlifted shape: a preceding reassignment keeps the loop proved and its body
	// statement's record intact while the declaration states no size at all.
	const unlifted = "package demo\n" +
		"\n" +
		"func Halve(n int) int {\n" +
		"\tn = 4\n" +
		"\tfor n > 1 {\n" +
		"\t\tn /= 2\n" +
		"\t}\n" +
		"\treturn n\n" +
		"}\n"

	_, other := load(t, "unlifted.go", unlifted)
	wider := plan(t, other, annotationplan.Statements)
	if got := describeFields(targetAt(t, wider.Requests, 6).Annotation.Fields); got !=
		"Input size: N = max(1, n) at loop entry | Time: Θ(1) | Cumulative time: Θ(log₂ N) | "+
			"Executions: ⌊log₂ N⌋ (per execution)" {
		t.Errorf("the unlifted body statement states %q", got)
	}
	if fields := targetAt(t, wider.Requests, 3).Annotation.Fields; hasLabel(fields, "Input size") {
		t.Errorf("a declaration the lift refuses states a size: %s", describeFields(fields))
	}
	// The record is a statement's, so the level below statements carries no target for
	// the assignment at all.
	if narrower := plan(t, other, annotationplan.Blocks); targetsLine(narrower.Requests, 6) {
		t.Error("the blocks level requests the halving assignment")
	}

	// The widest level folds every expression into its host and still folds none of the
	// condition's cumulative work: it is not a field the mapping ever emits, and the
	// loop already states that operation's count.
	widest := plan(t, file, annotationplan.Educational)
	if fields := targetAt(t, widest.Requests, 5).Annotation.Fields; hasLabel(fields, "Cumulative time") {
		t.Errorf("the proved loop's own block states a cumulative time: %s", describeFields(fields))
	}
	if got := describeFields(targetAt(t, widest.Requests, 6).Annotation.Fields); !strings.Contains(got,
		"Cumulative time: Θ(log₂ M)") {
		t.Errorf("the assignment lost its cumulative time at the widest level: %q", got)
	}
}

// TestNestedRangeAnnotationsCarryBothSizes covers the one v1 size field for the pair of
// nested slice ranges: both lengths, named once, and the loop and the declaration that
// holds it each state the same two definitions with the scope that applies to them.
//
// Reasoning: the pair grows in two independent sizes and the annotation states both,
// because one letter alone would assert a bound no proof supports. The loop's size is
// read at outer range entry, which is where both lengths hold, and the declaration's is
// read over the whole invocation, which is the scope of that target's own bound. The
// loop states only the outer symbol as its iteration count, since one execution of the
// loop is one outer step and the inner range is a step inside it. The inner range states
// its own Θ(1 + m) and its count per outer iteration, and the body statement carries the
// pair's cumulative work: both sizes at outer range entry, its own Θ(1), and the Θ(n·m)
// total over one entry into the outer range.
func TestNestedRangeAnnotationsCarryBothSizes(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Pairs sums every pair of two slices.\n" +
		"func Pairs(xs, ys []int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor _, x := range xs {\n" +
		"\t\tfor _, y := range ys {\n" +
		"\t\t\ttotal += x + y\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	_, file := load(t, "pairs.go", src)
	result := plan(t, file, annotationplan.Statements)

	const loopSize = "n = len(xs) and m = len(ys)"
	checkRequests(t, result.Requests, []wantRequest{
		{line: 4, block: true, separator: true, fields: [][2]string{
			{"Function", "Pairs"},
			{"Input size", loopSize},
			{"Time", "Θ(1 + n·(m + 1))"}},
		},
		{line: 5, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
		{line: 6, block: true, separator: false, fields: [][2]string{
			{"Input size", loopSize + " at outer range entry"},
			{"Time", "Θ(1 + n·(m + 1))"},
			{"Iterations", "n (per execution)"}},
		},
		{line: 7, block: true, separator: false, fields: [][2]string{
			{"Input size", "m = len(ys) at outer range entry"},
			{"Time", "Θ(1 + m)"},
			{"Iterations", "m (per outer iteration)"}},
		},
		{line: 8, block: true, separator: false, fields: [][2]string{
			{"Input size", loopSize + " at outer range entry"},
			{"Time", "Θ(1)"},
			{"Cumulative time", "Θ(n·m)"},
			{"Executions", "n·m (total)"}},
		},
		{line: 11, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
	})
	requireExactNodes(t, file, result.Requests)

	for _, tc := range []struct {
		name string
		line int
		want string
	}{
		{
			name: "the declaration summary is a separated block naming both sizes",
			line: 4,
			want: "// gobigo:begin\n" +
				"// gobigo| Function: Pairs\n" +
				"// gobigo| Input size: n = len(xs) and m = len(ys)\n" +
				"// gobigo| Time: Θ(1 + n·(m + 1))\n" +
				"// gobigo:end:sep\n",
		},
		{
			name: "the outer loop states both sizes at entry and one count",
			line: 6,
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry\n" +
				"// gobigo| Time: Θ(1 + n·(m + 1))\n" +
				"// gobigo| Iterations: n (per execution)\n" +
				"// gobigo:end\n",
		},
		{
			name: "the body statement carries the pair's cumulative work in canonical order",
			line: 8,
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo| Cumulative time: Θ(n·m)\n" +
				"// gobigo| Executions: n·m (total)\n" +
				"// gobigo:end\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := targetAt(t, result.Requests, tc.line)
			if got := strings.Join(render(t, request), "\n") + "\n"; got != tc.want {
				t.Errorf("the annotation for line %d renders as:\n%s\nwant:\n%s", tc.line, got, tc.want)
			}
		})
	}

	// The unlifted shape: a closing return the composition does not accept leaves the
	// loop proved with both sizes intact while the declaration names no size at all.
	const unlifted = "package demo\n" +
		"\n" +
		"func Pairs(xs, ys []int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor _, x := range xs {\n" +
		"\t\tfor _, y := range ys {\n" +
		"\t\t\ttotal += x + y\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\treturn total % len(xs)\n" +
		"}\n"

	_, other := load(t, "unlifted.go", unlifted)
	wider := plan(t, other, annotationplan.Statements)
	if got := describeFields(targetAt(t, wider.Requests, 5).Annotation.Fields); !strings.Contains(got,
		"Input size: n = len(xs) and m = len(ys) at outer range entry | Time: Θ(1 + n·(m + 1))") {
		t.Errorf("the unlifted outer loop states %q", got)
	}
	if fields := targetAt(t, wider.Requests, 3).Annotation.Fields; hasLabel(fields, "Input size") {
		t.Errorf("a declaration the lift refuses states a size: %s", describeFields(fields))
	}
}

// TestConditionalIncrementAnnotationsStateBothFigures covers the two annotations the
// conditional increment produces, and the one it does not.
//
// The block is the whole body, so one entry into the loop evaluates it exactly n times
// and its figure is tight: Θ(n), reported under `Evaluations` because what was counted
// is evaluations. The guarded statement runs a number of times the data decides, so its
// figure is an upper bound of O(n) and its count is the span, reported under
// `Executions`. The condition is one expression and not a target, so it carries neither
// figure: the block already reports how often it ran. Both blocks state the size the
// enclosing range measured, dated at range entry. The declaration's own block carries
// the three storage measures a guarded count proves beside the bound, in the order the
// summary states them, and no statement inside the body carries one.
func TestConditionalIncrementAnnotationsStateBothFigures(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// CountPositive counts the positive elements of a slice.\n" +
		"func CountPositive(values []int) int {\n" +
		"\tcount := 0\n" +
		"\tfor _, v := range values {\n" +
		"\t\tif v > 0 {\n" +
		"\t\t\tcount++\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\treturn count\n" +
		"}\n"

	_, file := load(t, "positive.go", src)
	result := plan(t, file, annotationplan.Statements)

	const size = "n = len(values) at range entry"
	checkRequests(t, result.Requests, []wantRequest{
		{line: 4, block: true, separator: true, fields: [][2]string{
			{"Function", "CountPositive"},
			{"Input size", "n = len(values)"},
			{"Time", "Θ(1 + n)"},
			{"Additional space", "Θ(1)"},
			{"Output space", "Θ(1)"},
			{"Total space", "Θ(1 + n)"}},
		},
		{line: 5, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
		{line: 6, block: true, separator: false, fields: [][2]string{
			{"Input size", "n = len(values)"},
			{"Time", "Θ(1 + n)"},
			{"Iterations", "n (per execution)"}},
		},
		{line: 7, block: true, separator: false, fields: [][2]string{
			{"Input size", size},
			{"Time", "Θ(1)"},
			{"Cumulative time", "Θ(n)"},
			{"Evaluations", "n (per execution)"}},
		},
		{line: 8, block: true, separator: false, fields: [][2]string{
			{"Input size", size},
			{"Time", "Θ(1)"},
			{"Cumulative time", "O(n)"},
			{"Executions", "0 to n (per execution)"}},
		},
		{line: 11, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
	})
	requireExactNodes(t, file, result.Requests)

	for _, tc := range []struct {
		name string
		line int
		want string
	}{
		{
			name: "the block states the evaluations its condition performed",
			line: 7,
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(values) at range entry\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo| Cumulative time: Θ(n)\n" +
				"// gobigo| Evaluations: n (per execution)\n" +
				"// gobigo:end\n",
		},
		{
			name: "the guarded statement states the span its executions cover",
			line: 8,
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(values) at range entry\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo| Cumulative time: O(n)\n" +
				"// gobigo| Executions: 0 to n (per execution)\n" +
				"// gobigo:end\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := targetAt(t, result.Requests, tc.line)
			if got := strings.Join(render(t, request), "\n") + "\n"; got != tc.want {
				t.Errorf("the annotation for line %d renders as:\n%s\nwant:\n%s", tc.line, got, tc.want)
			}
		})
	}
}

// hasLabel reports whether any field carries the given label.
func hasLabel(fields []annotate.Field, label string) bool {
	for _, field := range fields {
		if field.Label == label {
			return true
		}
	}
	return false
}

// targetsLine reports whether any request's target starts on the given physical line.
func targetsLine(requests []annotate.Request, line int) bool {
	for _, request := range requests {
		if request.Target.Range.Start.Line == line {
			return true
		}
	}
	return false
}

// targetAt returns the request whose target starts on the given physical line.
func targetAt(t *testing.T, requests []annotate.Request, line int) annotate.Request {
	t.Helper()
	for _, request := range requests {
		if request.Target.Range.Start.Line == line {
			return request
		}
	}
	t.Fatalf("no request targets line %d", line)
	return annotate.Request{}
}
