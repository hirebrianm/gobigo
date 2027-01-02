package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// scanSumHelpers are the two helpers the fixtures pair: one the rules prove over a
// single traversal and one over two. Every fixture carries them both beside the
// declarations a case adds of its own.
const scanSumHelpers = scanSum + "\n\n" + scanTwice

// scanSumBound is how describeBound renders the sum's two-parameter form.
const scanSumBound = "Θ(1 + n + m)/established"

// scanSumOperand is one fixture operand: the source its own call is anchored on and
// the traversals its helper makes. Both halves are reasoned by hand from the caller, so
// the expectation never reads the analyzer's assignment.
type scanSumOperand struct {
	anchor, traversal string
}

// TestScanSum covers the accepted forms. The declaration, the return and the addition
// all carry the one sum, each call keeps its own linear time in the dimension its own
// parameter was assigned, and no record claims anything about the elements the two
// calls visit or the numeric value of the result.
//
// The assignment follows the argument an operand denotes and never the declaration
// order or the operand's position, so a parameter that owns one of the letters never
// lends it, either helper may hold either pass count in either operand, and the same
// helper may hold both.
func TestScanSum(t *testing.T) {
	onePass, twoPass := "one linear traversal", "two full"
	size := func(name, symbol string) analysis.Dimension {
		return analysis.Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ")"}
	}
	for _, tc := range []struct {
		name, caller, expression string
		growth                   analysis.Growth
		// sizes states each operand's own call in the order the return spells them.
		sizes    [2]analysis.Dimension
		operands [2]scanSumOperand
	}{
		{
			name:       "two distinct parameters in call order",
			caller:     "func Combined(a, b []int) int { return total(b) + twice(a) }",
			expression: "1 + n + m",
			growth:     analysis.GrowthSequentialRanges,
			sizes:      [2]analysis.Dimension{size("b", "n"), size("a", "m")},
			operands:   [2]scanSumOperand{{"total(b)", onePass}, {"twice(a)", twoPass}},
		},
		{
			name:       "the parameters are named n and m",
			caller:     "func Combined(n, m []int) int { return total(m) + twice(n) }",
			expression: "1 + p + q",
			growth:     analysis.GrowthSequentialRanges,
			sizes:      [2]analysis.Dimension{size("m", "p"), size("n", "q")},
			operands:   [2]scanSumOperand{{"total(m)", onePass}, {"twice(n)", twoPass}},
		},
		{
			name:       "only the first parameter is named n",
			caller:     "func Combined(xs, n []int) int { return total(n) + twice(xs) }",
			expression: "1 + m + p",
			growth:     analysis.GrowthSequentialRanges,
			sizes:      [2]analysis.Dimension{size("n", "m"), size("xs", "p")},
			operands:   [2]scanSumOperand{{"total(n)", onePass}, {"twice(xs)", twoPass}},
		},
		{
			name:       "the two-pass helper first",
			caller:     "func Combined(a, b []int) int { return twice(a) + total(b) }",
			expression: "1 + n + m",
			growth:     analysis.GrowthSequentialRanges,
			sizes:      [2]analysis.Dimension{size("a", "n"), size("b", "m")},
			operands:   [2]scanSumOperand{{"twice(a)", twoPass}, {"total(b)", onePass}},
		},
		{
			name:       "one helper in both operands",
			caller:     "func Combined(a, b []int) int { return total(b) + total(a) }",
			expression: "1 + n + m",
			growth:     analysis.GrowthSequentialRanges,
			sizes:      [2]analysis.Dimension{size("b", "n"), size("a", "m")},
			operands:   [2]scanSumOperand{{"total(b)", onePass}, {"total(a)", onePass}},
		},
		{
			name:       "the counter helper",
			caller:     "func Combined(a, b []int) int { return count(b) + count(a) }",
			expression: "1 + n + m",
			growth:     analysis.GrowthSequentialRanges,
			sizes:      [2]analysis.Dimension{size("b", "n"), size("a", "m")},
			operands:   [2]scanSumOperand{{"count(b)", onePass}, {"count(a)", onePass}},
		},
		{
			name:       "the pair is written as separate fields",
			caller:     "func Combined(a []int, b []int) int { return total(b) + twice(a) }",
			expression: "1 + n + m",
			growth:     analysis.GrowthSequentialRanges,
			sizes:      [2]analysis.Dimension{size("b", "n"), size("a", "m")},
			operands:   [2]scanSumOperand{{"total(b)", onePass}, {"twice(a)", twoPass}},
		},
		{
			name:       "one parameter scanned twice",
			caller:     "func Combined(xs []int) int { return total(xs) + twice(xs) }",
			expression: "1 + n",
			growth:     analysis.GrowthLinear,
			sizes:      [2]analysis.Dimension{size("xs", "n"), size("xs", "n")},
			operands:   [2]scanSumOperand{{"total(xs)", onePass}, {"twice(xs)", twoPass}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package demo\n\n" + scanSumHelpers + "\n\n" + scanCount + "\n\n" + tc.caller + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			addition := tc.operands[0].anchor + " + " + tc.operands[1].anchor
			returned := onlyResultAt(t, report, src, "return "+addition, analysis.TargetStatement, "")
			sum := onlyResultAt(t, report, src, addition, analysis.TargetExpression, "addition")
			declared := declarationOf(t, report, "Combined")
			// The whole body is one return of one addition, so every enclosing record
			// states the same sum, states it in the sizes this pair assigned, and says
			// why it holds.
			//
			// The pair keeps its first size on the declaration and its second on the
			// inner dimension; both operands over one parameter state that one size and
			// leave the inner dimension absent.
			inner := tc.sizes[1]
			if tc.sizes[0] == tc.sizes[1] {
				inner = analysis.Dimension{}
			}
			for _, scope := range []struct {
				name   string
				result analysis.Result
			}{
				{"the declaration", declared},
				{"the return", returned},
				{"the addition", sum},
			} {
				if got := describeBound(scope.result); got != "Θ("+tc.expression+")/established" {
					t.Errorf("%s is %s, want Θ(%s)/established\n  reason: %s",
						scope.name, got, tc.expression, scope.result.Reason)
				}
				if scope.result.Time.Growth != tc.growth {
					t.Errorf("%s growth = %v, want %v", scope.name, scope.result.Time.Growth, tc.growth)
				}
				if scope.result.Time.Dimension != tc.sizes[0] || scope.result.Time.InnerDimension != inner {
					t.Errorf("%s dimensions = %+v and %+v, want %+v and %+v",
						scope.name, scope.result.Time.Dimension, scope.result.Time.InnerDimension,
						tc.sizes[0], inner)
				}
				for _, clause := range []string{"one direct call to", "copies one slice descriptor",
					"complete traversals the rules proved", "nil or empty"} {
					if !containsEvidence(scope.result.Time.Evidence, clause) {
						t.Errorf("%s lacks the clause %q: %v", scope.name, clause, scope.result.Time.Evidence)
					}
				}
				if carriesAForeignFact(scope.result) {
					t.Errorf("%s carries a count, a storage measure or an advice record", scope.name)
				}
			}
			// Each call keeps its own linear time over the parameter it forwards, and
			// states the traversals its own helper makes.
			for index, operand := range tc.operands {
				call := onlyResultAt(t, report, src, operand.anchor, analysis.TargetExpression, "forwards")
				if got := describeBound(call); got != "Θ(1 + "+tc.sizes[index].Symbol+")/established" {
					t.Errorf("%s is %s, want Θ(1 + %s)/established\n  reason: %s",
						operand.anchor, got, tc.sizes[index].Symbol, call.Reason)
				}
				if call.Time.Dimension != tc.sizes[index] {
					t.Errorf("%s is stated in %+v, want %+v",
						operand.anchor, call.Time.Dimension, tc.sizes[index])
				}
				if !strings.Contains(call.Reason, operand.traversal) {
					t.Errorf("%s does not state the traversals its call makes: %s",
						operand.anchor, call.Reason)
				}
				if !containsEvidence(call.Time.Evidence, "preserves its length") {
					t.Errorf("%s lacks the descriptor fact: %v", operand.anchor, call.Time.Evidence)
				}
			}
			// The helper's own spelling stays out of the caller's record, which says
			// nothing about the elements either call visits.
			for _, clause := range append([]string{declared.Reason, sum.Reason}, declared.Time.Evidence...) {
				if strings.Contains(clause, "items") {
					t.Errorf("the helper's own spelling appears in the caller's record: %q", clause)
				}
			}
		})
	}
}

// TestScanSumScope checks the evidence boundary. A selection holding both helpers
// earns the same sum in either input order, while a selection that leaves one of them
// out and the default single-file mode each leave the caller at the ordinary unknown.
// Each layout names the file its caller sits in, so the report that holds it is read
// rather than searched for.
func TestScanSumScope(t *testing.T) {
	const caller = "func Combined(a, b []int) int { return total(b) + twice(a) }"
	for _, layout := range []struct {
		name  string
		files []source.Snapshot
		index int
		bound string
	}{
		{
			name:  "the helpers lead the selection",
			index: 2,
			bound: scanSumBound,
			files: []source.Snapshot{packageInput("a.go", scanSum), packageInput("b.go", scanTwice),
				packageInput("c.go", caller)},
		},
		{
			name:  "the caller leads the selection",
			index: 0,
			bound: scanSumBound,
			files: []source.Snapshot{packageInput("a.go", caller), packageInput("b.go", scanTwice),
				packageInput("c.go", scanSum)},
		},
		{
			name:  "one selection",
			index: 1,
			bound: scanSumBound,
			files: []source.Snapshot{packageInput("a.go", scanSumHelpers), packageInput("b.go", caller)},
		},
		{
			name:  "one selection with the caller first",
			index: 0,
			bound: scanSumBound,
			files: []source.Snapshot{packageInput("a.go", caller), packageInput("b.go", scanSumHelpers)},
		},
		{
			name:  "the two-pass helper is missing",
			index: 1,
			bound: boundUnknown,
			files: []source.Snapshot{packageInput("a.go", scanSum), packageInput("b.go", caller)},
		},
		{
			name:  "the one-pass helper is missing",
			index: 1,
			bound: boundUnknown,
			files: []source.Snapshot{packageInput("a.go", scanTwice), packageInput("b.go", caller)},
		},
		{
			name:  "both helpers are missing",
			index: 0,
			bound: boundUnknown,
			files: []source.Snapshot{packageInput("caller.go", caller)},
		},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.files)
			declared := declarationOf(t, packageReports(t, files, set)[layout.index], "Combined")
			if got := describeBound(declared); got != layout.bound {
				t.Errorf("Combined is %s, want %s\n  reason: %s", got, layout.bound, declared.Reason)
			}
		})
	}
	// The default single-file mode resolves neither helper, so the caller stays unknown.
	isolated, err := analysis.Analyze(discoverSource(t, "package p\n"+caller+"\n"))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if got := describeBound(declarationOf(t, isolated, "Combined")); got != boundUnknown {
		t.Errorf("the isolated caller is %s, want unknown", got)
	}
}

// TestScanSumRefusals keeps the admission narrow. Only the one shape earns the two-size
// sum from this rule, so a partial match, a foreign object, an unused parameter and
// every attempted chain leave the declaration at the ordinary unknown.
//
// A refusal here says the pair does not state two independent lengths; it does not say
// the operand that did match costs nothing. Where the left operand hands one of the
// caller's own slice parameters over unchanged to a proved helper, the ordinary rules
// state that call's own linear bound and, when nothing else in the body grows in a
// second size, the declaration's too. Those fixtures name the bound they earn in
// bound and the parameter their operand forwards in operand. The rest still hold the
// operand at the unknown it had before composition, except where the operand is itself
// a wrapper the wrapper rule admits: that call composes, the sum then grows in one
// size, and the fixture names the bound in bound.
//
// The shared straight-line composition now states a sum over two independent sizes on
// its own, so the fixtures that used to refuse over an extra operand, a subtraction, a
// named result and a forwarding helper keep their original source and state the bound
// that composition earns, in the sizes the two scanned parameters assign. What still
// refuses is what no two-size bound can carry: a third scan of a third parameter, an
// operand the rules cannot cost, a foreign slice, a derived argument, a variadic rest,
// a generic, a method, a named or aliased slice parameter, a call through a package
// variable, a self-call and a conditional pass.
func TestScanSumRefusals(t *testing.T) {
	for _, tc := range []struct {
		// extra holds the declarations a fixture adds beside the two helpers, and left
		// is the operand the sum would have admitted had the other one matched.
		name, extra, left, caller string
		// bound is the declaration's expected bound, the ordinary unknown when empty,
		// and operand names the parameter the left operand forwards when that operand
		// earns a bound of its own.
		bound, operand string
		// sizes states the declaration's two sizes in the order the return spells them,
		// for the fixtures the composition admits over two parameters.
		sizes [2]analysis.Dimension
		// clause names the clause that picks the operand out of the results sharing its
		// position, and defaults to the forwarding clause a proved helper states.
		clause string
	}{
		{
			name:    "the second operand is not a call",
			left:    "total(b)",
			bound:   "Θ(1 + n)/established",
			operand: "b",
			caller:  "func Combined(a, b []int) int { return total(b) + 1 }",
		},
		{
			name:    "the second operand is a call the rules did not prove",
			extra:   "func size(items []int) int { n := len(items); return n }",
			left:    "total(b)",
			bound:   "Θ(1 + n)/conditional",
			operand: "b",
			caller:  "func Combined(a, b []int) int { return total(b) + size(a) }",
		},
		{
			name:    "the second operand is derived from the parameter",
			left:    "total(b)",
			operand: "b",
			caller:  "func Combined(a, b []int) int { return total(b) + twice(a[1:]) }",
		},
		{
			name:   "an operand forwards a foreign slice",
			extra:  "var shared []int",
			left:   "total(shared)",
			caller: "func Combined(a, b []int) int { return total(shared) + twice(a) }",
		},
		{
			// The composition charges the extra addition once and keeps both scans, so
			// this is the two-size sum and not a refusal.
			name:    "an extra operation joins the two calls",
			left:    "total(b)",
			operand: "b",
			bound:   scanSumBound,
			sizes:   [2]analysis.Dimension{scanSumSize("b", "n"), scanSumSize("a", "m")},
			caller:  "func Combined(a, b []int) int { return total(b) + twice(a) + 1 }",
		},
		{
			// Costs add whatever the operator between them is, so a subtraction states
			// the same sum. Nothing here claims the numeric value of the result.
			name:    "the two calls are subtracted",
			left:    "total(b)",
			operand: "b",
			bound:   scanSumBound,
			sizes:   [2]analysis.Dimension{scanSumSize("b", "n"), scanSumSize("a", "m")},
			caller:  "func Combined(a, b []int) int { return total(b) - twice(a) }",
		},
		{
			// The near miss the two-size rule leaves: a third scan of a third parameter
			// is a size no bound here carries, and an unused third parameter is not.
			name:    "a third scan of a third parameter",
			left:    "total(b)",
			operand: "b",
			caller:  "func Combined(a, b, c []int) int { return total(b) + twice(a) + total(c) }",
		},
		{
			name:    "the second parameter is never scanned",
			left:    "total(a)",
			bound:   "Θ(1 + n)/established",
			operand: "a",
			caller:  "func Combined(a, b []int) int { return total(a) + twice(a) }",
		},
		{
			// A third parameter nothing scans states no size of its own.
			name:    "a third parameter",
			left:    "total(b)",
			operand: "b",
			bound:   scanSumBound,
			sizes:   [2]analysis.Dimension{scanSumSize("b", "n"), scanSumSize("a", "m")},
			caller:  "func Combined(a, b, c []int) int { return total(b) + twice(a) }",
		},
		{
			name:   "a variadic parameter",
			left:   "total(rest)",
			caller: "func Combined(xs []int, rest ...int) int { return total(rest) + twice(xs) }",
		},
		{
			name:    "an unused blank slice parameter",
			left:    "total(a)",
			bound:   "Θ(1 + n)/established",
			operand: "a",
			caller:  "func Combined(a, _ []int) int { return total(a) + twice(a) }",
		},
		{
			name:   "the caller is generic",
			left:   "total(b)",
			caller: "func Combined[T any](a, b []int) int { return total(b) + twice(a) }",
		},
		{
			name:    "a named result",
			left:    "total(b)",
			operand: "b",
			bound:   scanSumBound,
			sizes:   [2]analysis.Dimension{scanSumSize("b", "n"), scanSumSize("a", "m")},
			caller:  "func Combined(a, b []int) (sum int) { return total(b) + twice(a) }",
		},
		{
			name:   "the caller is a method",
			left:   "total(a)",
			caller: "type box struct{}\nfunc (c box) Combined(a []int) int { return total(a) + twice(a) }",
		},
		{
			name:   "a named slice parameter",
			extra:  "type IDs []int",
			left:   "total(xs)",
			caller: "func Combined(xs IDs) int { return total(xs) + twice(xs) }",
		},
		{
			name:   "an aliased slice parameter",
			extra:  "type Ints = []int",
			left:   "total(xs)",
			caller: "func Combined(xs Ints) int { return total(xs) + twice(xs) }",
		},
		{
			// The wrapper rule admits the forwarding call, so both operands compose and
			// the sum states the two sizes the scanned parameters assign.
			name:    "a helper that only forwards",
			extra:   "func wrap(items []int) int { return twice(items) }",
			left:    "wrap(b)",
			operand: "b",
			clause:  "hands b over to wrap",
			bound:   scanSumBound,
			sizes:   [2]analysis.Dimension{scanSumSize("b", "n"), scanSumSize("a", "m")},
			caller:  "func Combined(a, b []int) int { return wrap(b) + twice(a) }",
		},
		{
			name:   "the helper is reached through a package variable",
			extra:  "var run = total",
			left:   "run(b)",
			caller: "func Combined(a, b []int) int { return run(b) + twice(a) }",
		},
		{
			name:   "the caller tries to forward to itself",
			left:   "Combined(xs)",
			caller: "func Combined(xs []int) int { return Combined(xs) + twice(xs) }",
		},
		{
			name: "one helper's cost is only conditional",
			extra: "func scan(items []int) int { s := 0; for i := 0; i < len(items); i++ { " +
				"s += items[i] }; return s }",
			left:   "scan(b)",
			caller: "func Combined(a, b []int) int { return scan(b) + twice(a) }",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package p\n\n" + scanSumHelpers + "\n\n" + tc.extra + "\n\n" + tc.caller + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declared := declarationOf(t, report, "Combined")
			want := tc.bound
			if want == "" {
				want = boundUnknown
				if len(declared.Time.Evidence) != 0 {
					t.Errorf("the refused shape leaked evidence: %v", declared.Time.Evidence)
				}
			}
			if got := describeBound(declared); got != want {
				t.Errorf("Combined is %s, want %s\n  reason: %s", got, want, declared.Reason)
			}
			if tc.sizes[0].Name != "" {
				if declared.Time.Growth != analysis.GrowthSequentialRanges {
					t.Errorf("Combined growth = %v, want %v", declared.Time.Growth,
						analysis.GrowthSequentialRanges)
				}
				if declared.Time.Dimension != tc.sizes[0] || declared.Time.InnerDimension != tc.sizes[1] {
					t.Errorf("Combined dimensions = %+v and %+v, want %+v and %+v",
						declared.Time.Dimension, declared.Time.InnerDimension, tc.sizes[0], tc.sizes[1])
				}
			}
			// A call on the left of an addition shares the addition's start, so a
			// position alone does not name it here. Where the operand forwards one of
			// the caller's own parameters the call is picked out by the clause its own
			// reason states and has to state that parameter's size and nothing else;
			// where it does not, nothing at that position may have earned the scan
			// proof the refused sum would have published. `clause` names the clause
			// that picks the operand out, which is the forwarding clause for a proved
			// helper and the wrapper clause for a call the wrapper rule composed.
			if tc.operand != "" {
				clause := tc.clause
				if clause == "" {
					clause = "forwards"
				}
				operand := onlyResultAt(t, report, src, tc.left, analysis.TargetExpression, clause)
				if got := describeBound(operand); got != "Θ(1 + n)/established" {
					t.Errorf("%s is %s, want Θ(1 + n)/established\n  reason: %s",
						tc.left, got, operand.Reason)
				}
				if operand.Time.Growth != analysis.GrowthLinear {
					t.Errorf("%s growth = %v, want %v", tc.left, operand.Time.Growth, analysis.GrowthLinear)
				}
				if operand.Time.Dimension.Name != tc.operand {
					t.Errorf("%s is stated in %+v, want the caller's %s",
						tc.left, operand.Time.Dimension, tc.operand)
				}
			}
			line, column := positionOf(t, src, tc.left)
			for _, result := range report.Results {
				start := result.Target.Range.Start
				if result.Kind == analysis.TargetExpression && result.Time.Supported() &&
					start.Line == line && start.Column == column && tc.operand == "" {
					t.Errorf("%s earned %s\n  reason: %s", tc.left, describeBound(result), result.Reason)
				}
			}
		})
	}
}

// scanSumSize states one of the sum's two sizes over a caller parameter, in the symbol
// the pair over the two parameter names assigns it.
func scanSumSize(name, symbol string) analysis.Dimension {
	return analysis.Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ")"}
}
