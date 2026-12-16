package annotationplan_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotationplan"
)

// sequentialSource is the shape the composition lifts: two complete traversals over
// two distinct slice parameters with constant work around them.
const sequentialSource = "package demo\n" +
	"\n" +
	"// Totals sums two slices in sequence.\n" +
	"func Totals(xs, ys []int) int {\n" +
	"\ttotal := 0\n" +
	"\tfor range xs {\n" +
	"\t\ttotal++\n" +
	"\t}\n" +
	"\tfor range ys {\n" +
	"\t\ttotal++\n" +
	"\t}\n" +
	"\treturn total\n" +
	"}\n"

// TestSequentialDeclarationNamesBothLengths covers the one size field the sequential
// sum produces: the declaration states both parameter lengths, with no entry
// qualifier, and each of the two loops keeps the size, the bound, and the count of
// its own proof.
//
// Reasoning: the sum is over two independent lengths, so one definition alone would
// state a bound no proof supports, and both are named at the declaration's own scope:
// the bound is per invocation, so both lengths are invocation inputs and neither is
// dated at some loop entry. No count, product scope, or storage claim belongs to the
// sum: the declaration states no iteration count, because a count of the sum is not a
// fact the composition established, and each loop keeps its own Θ(1 + symbol) beside
// its own per-execution count over its own parameter.
func TestSequentialDeclarationNamesBothLengths(t *testing.T) {
	_, file := load(t, "totals.go", sequentialSource)
	result := plan(t, file, annotationplan.Statements)

	const pair = "n = len(xs) and m = len(ys)"
	checkRequests(t, result.Requests, []wantRequest{
		{line: 4, block: true, separator: true, fields: [][2]string{
			{"Function", "Totals"},
			{"Input size", pair},
			{"Time", "Θ(1 + n + m)"}},
		},
		{line: 5, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
		{line: 6, block: true, separator: false, fields: [][2]string{
			{"Input size", "n = len(xs)"},
			{"Time", "Θ(1 + n)"},
			{"Iterations", "n (per execution)"}},
		},
		{line: 7, block: true, separator: false, fields: [][2]string{
			{"Input size", "n = len(xs) at range entry"},
			{"Time", "Θ(1)"},
			{"Cumulative time", "Θ(n)"},
			{"Executions", "n (per execution)"}},
		},
		// Each loop states its own size in the symbol its own proof picks, which is
		// n for a parameter that does not own it, so both loops read n here.
		{line: 9, block: true, separator: false, fields: [][2]string{
			{"Input size", "n = len(ys)"},
			{"Time", "Θ(1 + n)"},
			{"Iterations", "n (per execution)"}},
		},
		{line: 10, block: true, separator: false, fields: [][2]string{
			{"Input size", "n = len(ys) at range entry"},
			{"Time", "Θ(1)"},
			{"Cumulative time", "Θ(n)"},
			{"Executions", "n (per execution)"}},
		},
		{line: 12, block: false, separator: false, fields: [][2]string{
			{"Time", "Θ(1)"}},
		},
	})
	requireExactNodes(t, file, result.Requests)

	// The rendered lines, verbatim: both definitions on one `Input size` line at the
	// declaration, and neither loop carrying the pair.
	cases := []struct {
		name string
		line int
		want string
	}{
		{
			name: "the declaration summary names both lengths with no entry qualifier",
			line: 4,
			want: "// gobigo:begin\n" +
				"// gobigo| Function: Totals\n" +
				"// gobigo| Input size: n = len(xs) and m = len(ys)\n" +
				"// gobigo| Time: Θ(1 + n + m)\n" +
				"// gobigo:end:sep\n",
		},
		{
			name: "the first loop keeps its own size and count",
			line: 6,
			want: "// gobigo:begin\n" +
				"// gobigo| Input size: n = len(xs)\n" +
				"// gobigo| Time: Θ(1 + n)\n" +
				"// gobigo| Iterations: n (per execution)\n" +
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

	// The sum carries no count of its own, and neither loop states the pair.
	if fields := targetAt(t, result.Requests, 4).Annotation.Fields; hasLabel(fields, "Iterations") {
		t.Errorf("the declaration states an iteration count the sum never proved: %s", describeFields(fields))
	}
	for _, line := range []int{6, 9} {
		if got := describeFields(targetAt(t, result.Requests, line).Annotation.Fields); strings.Contains(got, pair) {
			t.Errorf("the loop at line %d states the pair's two sizes: %s", line, got)
		}
	}
}

// TestSequentialProductIsNotReadAsASum covers the nested pair beside the sum, whose
// annotations keep the product bound and the outer-entry scope of both of its sizes.
func TestSequentialProductIsNotReadAsASum(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// Pairs sums every pair of two slices.\n" +
		"func Pairs(xs, ys []int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor range xs {\n" +
		"\t\tfor range ys {\n" +
		"\t\t\ttotal++\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	_, file := load(t, "pairs.go", src)
	result := plan(t, file, annotationplan.Statements)
	const pair = "n = len(xs) and m = len(ys)"
	fields := targetAt(t, result.Requests, 4).Annotation.Fields
	if got := describeFields(fields); !strings.Contains(got, "Input size: "+pair+" | Time: Θ(1 + n·(m + 1))") {
		t.Errorf("the nested declaration states %q", got)
	}
	if outer := describeFields(targetAt(t, result.Requests, 6).Annotation.Fields); !strings.Contains(outer,
		"Input size: "+pair+" at outer range entry") {
		t.Errorf("the nested outer loop states %q", outer)
	}
}
