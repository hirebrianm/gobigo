package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// splitFilterSource is the exact split-trim-filter function the model covers.
const splitFilterSource = `package demo

import "strings"

func Fields(s string) []string {
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}
`

// splitFilterExpectedAssumptions restates the four preconditions the modeled
// bound carries: the shared split pair followed by the trim's and the built-ins'
// own. They are written here rather than shared with the rules, so a change to
// the wording fails a test.
func splitFilterExpectedAssumptions() []string {
	return append(splitExpectedAssumptions(),
		"the model assumes the standard signature of strings.TrimSpace "+
			"and bounds the work for each piece by a constant plus its original byte length",
		"make, len and append resolve to the built-ins. The model assumes "+
			"make succeeds with a representable slice in at most linear time in its capacity, and copying a "+
			"string descriptor and appending within capacity take constant time")
}

// splitFilterVariant returns the reference fixture with one source text replaced
// by another, so every refusal below is a single edit away from valid code.
func splitFilterVariant(t *testing.T, from, to string) string {
	t.Helper()
	variant := strings.Replace(splitFilterSource, from, to, 1)
	if variant == splitFilterSource {
		t.Fatalf("the reference fixture does not contain %q", from)
	}
	return variant
}

// checkSplitFilterDeclaration asserts the one bound an accepted shape earns: the
// declaration's conditional Θ(1 + symbol) in the input's byte length, on the
// modeled assumptions, and the report's modeled-operation flag.
func checkSplitFilterDeclaration(t *testing.T, report analysis.Report, name, parameter, symbol string) {
	t.Helper()
	declaration := declarationOf(t, report, name)
	dimension := splitDimension(parameter, symbol)
	if got := describeBound(declaration); got != "Θ(1 + "+symbol+")/conditional" {
		t.Errorf("bound = %s, want Θ(1 + %s)/conditional\n  reason: %s", got, symbol, declaration.Reason)
	}
	if declaration.Time.Growth != analysis.GrowthLinear || declaration.Time.Dimension != dimension {
		t.Errorf("growth or dimension = %v %+v, want linear %+v",
			declaration.Time.Growth, declaration.Time.Dimension, dimension)
	}
	if !slices.Equal(declaration.Time.Assumptions, splitFilterExpectedAssumptions()) {
		t.Errorf("assumptions = %v, want the modeled four", declaration.Time.Assumptions)
	}
	if len(declaration.Time.Evidence) == 0 {
		t.Error("a supported bound carries no evidence")
	}
	if !strings.Contains(declaration.Reason, "each invocation takes Θ(1 + "+symbol+")") {
		t.Errorf("reason = %q", declaration.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
}

// TestSplitFilterDeclaration covers the reference function: the declaration
// alone carries the conditional Θ(1 + n) bound, and the modeled calls keep their
// own unknown records.
func TestSplitFilterDeclaration(t *testing.T) {
	report, _ := analyzeSource(t, splitFilterSource)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkSplitFilterDeclaration(t, report, "Fields", "s", "n")

	declaration := declarationOf(t, report, "Fields")
	proof := strings.Join(declaration.Time.Evidence, " ")
	for _, phrase := range []string{"on entry", "source-fixed", "disjoint", "+1 pieces", "lower bound"} {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the proof lacks %q:\n%s", phrase, proof)
		}
	}
	// Both modeled calls inside the declaration keep the unknown records the
	// direct wrappers' calls keep: no inner node earns a bound of its own.
	called := wantResult(t, report, splitFilterSource, analysis.TargetExpression, `strings.Split(s, ",")`)
	wantUnknown(t, called, "call through Split")
	trimmed := wantResult(t, report, splitFilterSource, analysis.TargetExpression, `strings.TrimSpace(p)`)
	wantUnknown(t, trimmed, "call through TrimSpace")
}

// Each accepted shape renames the locals, aliases the import or shadows a name,
// and still earns the same single bound. The objects, not the spellings, decide.
func TestSplitFilterAcceptsShapes(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		parameter string
		symbol    string
	}{
		{
			// The range element shadows the parameter, so the body's reads and
			// writes resolve to two different objects under one spelling.
			name: "renamed locals and an element that shadows the parameter",
			src: "package demo\n\nimport \"strings\"\n\n" +
				"func Fields(s string) []string {\n" +
				"\tchunks := strings.Split(s, \";\")\n" +
				"\tkept := make([]string, 0, len(chunks))\n" +
				"\tfor _, s := range chunks {\n" +
				"\t\ts = strings.TrimSpace(s)\n" +
				"\t\tif s != \"\" {\n" +
				"\t\t\tkept = append(kept, s)\n" +
				"\t\t}\n" +
				"\t}\n" +
				"\treturn kept\n" +
				"}\n",
			parameter: "s", symbol: "n",
		},
		{
			name: "an aliased import and another parameter name",
			src: "package demo\n\nimport st \"strings\"\n\n" +
				"func Fields(text string) []string {\n" +
				"\tchunks := st.Split(text, \"|\")\n" +
				"\tkept := make([]string, 0, len(chunks))\n" +
				"\tfor _, chunk := range chunks {\n" +
				"\t\tchunk = st.TrimSpace(chunk)\n" +
				"\t\tif chunk != \"\" {\n" +
				"\t\t\tkept = append(kept, chunk)\n" +
				"\t\t}\n" +
				"\t}\n" +
				"\treturn kept\n" +
				"}\n",
			parameter: "text", symbol: "n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			checkSplitFilterDeclaration(t, report, "Fields", tt.parameter, tt.symbol)
		})
	}
}

// Each refusal is one replacement away from the valid fixture, compiles and
// stays well typed, and earns no bound: the declaration keeps its unknown record,
// the report's flag stays clear and no node carries a growing bound.
func TestSplitFilterRefusesShapes(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "an empty separator",
			src:  splitFilterVariant(t, `strings.Split(s, ",")`, `strings.Split(s, "")`),
		},
		{
			name: "a separator that is not source-fixed",
			src:  splitFilterVariant(t, `strings.Split(s, ",")`, `strings.Split(s, s)`),
		},
		{
			name: "a capacity that is not the piece count",
			src:  splitFilterVariant(t, "len(parts)", "len(s)"),
		},
		{
			name: "a make without an explicit capacity",
			src:  splitFilterVariant(t, "make([]string, 0, len(parts))", "make([]string, len(parts))"),
		},
		{
			name: "a length that is not the literal zero",
			src:  splitFilterVariant(t, "make([]string, 0, len(parts))", "make([]string, 1, len(parts))"),
		},
		{
			name: "another operation in place of the trim",
			src:  splitFilterVariant(t, "strings.TrimSpace(p)", "strings.ToLower(p)"),
		},
		{
			name: "a trim of another operand",
			src:  splitFilterVariant(t, "strings.TrimSpace(p)", "strings.TrimSpace(s)"),
		},
		{
			name: "a comparison that is not the empty literal",
			src:  splitFilterVariant(t, `p != ""`, `p != " "`),
		},
		{
			name: "a comparison of two runtime strings",
			src:  splitFilterVariant(t, `p != ""`, "p != p"),
		},
		{
			name: "a hidden initializer in the guard",
			src:  splitFilterVariant(t, `if p != "" {`, `if kept := p; kept != "" {`),
		},
		{
			name: "a hidden else in the guard",
			src: splitFilterVariant(t,
				"if p != \"\" {\n\t\t\tresult = append(result, p)\n\t\t}",
				"if p != \"\" {\n\t\t\tresult = append(result, p)\n\t\t} else {\n\t\t\tp = strings.TrimSpace(p)\n\t\t}"),
		},
		{
			name: "two appends in the guard",
			src: splitFilterVariant(t, "result = append(result, p)",
				"result = append(result, p)\n\t\t\tresult = append(result, p)"),
		},
		{
			name: "an append into another local",
			src:  splitFilterVariant(t, "result = append(result, p)", "parts = append(parts, p)"),
		},
		{
			name: "an append of another element",
			src:  splitFilterVariant(t, "append(result, p)", "append(result, s)"),
		},
		{
			name: "an append with one argument",
			src:  splitFilterVariant(t, "append(result, p)", "append(result)"),
		},
		{
			name: "a shadowed append built-in",
			src: splitFilterVariant(t, `import "strings"`,
				"import \"strings\"\n\nfunc append(dst []string, src ...string) []string { return dst }"),
		},
		{
			name: "a loop over the result instead of the pieces",
			src:  splitFilterVariant(t, "for _, p := range parts", "for _, p := range result"),
		},
		{
			name: "a different returned local",
			src:  splitFilterVariant(t, "return result", "return parts"),
		},
		{
			// The isolated modeled calls are not the idiom: the split alone and
			// the split beside its make both leave the declaration unknown.
			name: "an isolated split call",
			src: splitFilterVariant(t,
				"result := make([]string, 0, len(parts))\n\tfor _, p := range parts {\n\t\tp = strings.TrimSpace(p)\n"+
					"\t\tif p != \"\" {\n\t\t\tresult = append(result, p)\n\t\t}\n\t}\n\treturn result",
				"return parts"),
		},
		{
			name: "the pieces and the result without the filter",
			src: splitFilterVariant(t,
				"for _, p := range parts {\n\t\tp = strings.TrimSpace(p)\n\t\tif p != \"\" {\n\t\t\tresult = append(result, p)\n\t\t}\n\t}\n\treturn result",
				"return result"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("refusal fixture is not well typed: %v", report.TypeErrors)
			}
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused shape")
			}
			wantUnknown(t, declarationOf(t, report, "Fields"), "")
			normalizeNoLinear(t, report)
		})
	}
}

// TestSplitFilterRefusesIllTypedFixture keeps the one invalid fixture apart from
// the compilable refusals above: the file is ill typed, the problem sits inside
// the declaration, and the declaration still earns no bound and no flag.
func TestSplitFilterRefusesIllTypedFixture(t *testing.T) {
	src := splitFilterVariant(t, "len(parts)", "len(42)")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the intentional invalid fixture is well typed; TypeErrors: %v", report.TypeErrors)
	}
	if len(report.TypeErrors) == 0 {
		t.Error("the report lists no type error for the intentional invalid fixture")
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for an invalid fixture")
	}
	wantUnknown(t, declarationOf(t, report, "Fields"), "")
}

// TestSplitFilterRefusesSpreadVariants keeps the fixtures Go rejects apart from
// the compilable refusals: none of the three spread forms compiles, and the test
// does not assume how the report's ill-typed flag answers for them. Either way
// the shape match refuses the spread, the report carries no modeled-operation
// flag, the declaration keeps its unknown record and no node carries a growing
// bound.
func TestSplitFilterRefusesSpreadVariants(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "a spread of the string element into the append",
			src:  splitFilterVariant(t, "append(result, p)", "append(result, p...)"),
		},
		{
			name: "a spread of the pieces into the count",
			src:  splitFilterVariant(t, "len(parts)", "len(parts...)"),
		},
		{
			name: "a spread into the make's capacity",
			src:  splitFilterVariant(t, "make([]string, 0, len(parts))", "make([]string, 0, len(parts)...)"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for an invalid spread fixture")
			}
			wantUnknown(t, declarationOf(t, report, "Fields"), "")
			normalizeNoLinear(t, report)
		})
	}
}
