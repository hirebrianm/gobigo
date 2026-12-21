package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// splitSource is the exact splitting function the model covers.
const splitSource = `package demo

import "strings"

func Fields(s string) []string { return strings.Split(s, ",") }
`

// splitExpectedAssumptions is the pair of preconditions the modeled bounds
// carry. They are restated here rather than shared with the rules, so a change
// to the wording fails a test.
func splitExpectedAssumptions() []string {
	return []string{
		"the import of strings was not loaded, so the model assumes the standard signature of " +
			"strings.Split and that each call completes successfully with a result the slice representation " +
			"can hold",
		"the model assumes strings.Split scans the input with bounded work per byte for the fixed " +
			"nonempty separator and bounded work per piece. The number of pieces equals one plus the " +
			"number of nonoverlapping matches, including when there are no matches",
	}
}

// splitDimension states the input size one variant's bound uses.
func splitDimension(parameter, symbol string) analysis.Dimension {
	return analysis.Dimension{Name: parameter, Symbol: symbol,
		Definition: symbol + " = len(" + parameter + ") in bytes"}
}

// TestStringSplitReport covers the whole report of the reference function.
//
// Reasoning: the declaration and its sole return each carry the conditional
// Θ(1 + n) bound and nothing else. The import keeps its own unknown record and
// the call stays unknown: the scan is accounted for inside the return and the
// invocation, so no other node earns a growing bound.
func TestStringSplitReport(t *testing.T) {
	report, _ := analyzeSource(t, splitSource)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkResults(t, report, splitSource, []want{
		{kind: analysis.TargetStatement, anchor: "import ",
			bound: boundUnknown, reason: "import declaration"},
		{kind: analysis.TargetFunction, name: "Fields", anchor: "func Fields",
			bound: "Θ(1 + n)/conditional", certainty: analysis.CertaintyConditional, assumptions: 2,
			reason: "each invocation takes Θ(1 + n)"},
		{kind: analysis.TargetStatement, anchor: `return strings.Split(s, ",")`,
			bound: "Θ(1 + n)/conditional", certainty: analysis.CertaintyConditional, assumptions: 2,
			reason: "including the evaluation of its expression takes Θ(1 + n)"},
		{kind: analysis.TargetExpression, anchor: `strings.Split(s, ",")`,
			bound: boundUnknown, reason: "call through Split is not resolved to a supported operation"},
	})
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}

	// The declaration and the return are checked as separate targets, and the
	// call's own record is checked apart from both.
	declaration := declarationOf(t, report, "Fields")
	returned := wantResult(t, report, splitSource, analysis.TargetStatement,
		`return strings.Split(s, ",")`)
	called := wantResult(t, report, splitSource, analysis.TargetExpression, `strings.Split(s, ",")`)
	wantUnknown(t, called, "call through Split")

	dim := splitDimension("s", "n")
	for _, target := range []struct {
		label  string
		result analysis.Result
	}{{"declaration", declaration}, {"return", returned}} {
		if got := describeBound(target.result); got != "Θ(1 + n)/conditional" {
			t.Errorf("%s: bound = %s, want Θ(1 + n)/conditional\n  reason: %s",
				target.label, got, target.result.Reason)
		}
		if target.result.Time.Growth != analysis.GrowthLinear ||
			target.result.Time.Dimension != dim {
			t.Errorf("%s: growth or dimension = %v %+v, want linear %+v",
				target.label, target.result.Time.Growth, target.result.Time.Dimension, dim)
		}
		if !slices.Equal(target.result.Time.Assumptions, splitExpectedAssumptions()) {
			t.Errorf("%s: assumptions = %v, want the modeled pair",
				target.label, target.result.Time.Assumptions)
		}
		if len(target.result.Time.Evidence) == 0 {
			t.Errorf("%s: supported bound carries no evidence", target.label)
		}
		if target.result.Space != nil || carriesAForeignFact(target.result) {
			t.Errorf("%s: unexpected space or foreign facts", target.label)
		}
		proof := target.result.Reason + " " + strings.Join(target.result.Time.Evidence, " ")
		for _, phrase := range []string{"on entry", "source-fixed", "+1 pieces", "no linear bound of its own"} {
			if !strings.Contains(proof, phrase) {
				t.Errorf("%s: the proof lacks %q:\n%s", target.label, phrase, proof)
			}
		}
		for _, forbidden := range []string{"suffix", "store", "allocation"} {
			if strings.Contains(proof, forbidden) {
				t.Errorf("%s: the proof claims %q:\n%s", target.label, forbidden, proof)
			}
		}
	}
	if len(declaration.Time.Assumptions) > 0 && len(returned.Time.Assumptions) > 0 &&
		&declaration.Time.Assumptions[0] == &returned.Time.Assumptions[0] {
		t.Error("declaration and return share the assumption slice")
	}
	if len(declaration.Time.Evidence) > 0 && len(returned.Time.Evidence) > 0 &&
		&declaration.Time.Evidence[0] == &returned.Time.Evidence[0] {
		t.Error("declaration and return share the evidence slice")
	}
}

// Each accepted shape earns the conditional linear bound on the declaration
// and its sole return only. The call, the import and every other node keep
// their unknown records, and the report flags the modeled operation once.
func TestStringSplitPositiveShapes(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		parameter string
		qualifier string
		symbol    string
	}{
		// The default import with a literal separator is the reference
		// function, which TestStringSplitReport covers in full; the table
		// carries only the shapes that differ from it.
		{
			name:      "an aliased import, an untyped constant separator and a parameter that owns n",
			src:       "package demo\n\nimport st \"strings\"\n\nconst sep = \",\"\n\nfunc Fields(n string) []string { return st.Split(n, sep) }\n",
			parameter: "n", qualifier: "st", symbol: "m",
		},
		{
			name:      "a typed string constant separator",
			src:       "package demo\n\nimport \"strings\"\n\nconst sep string = \",\"\n\nfunc Fields(s string) []string { return strings.Split(s, sep) }\n",
			parameter: "s", qualifier: "strings", symbol: "n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			// The report flag is checked on its own, apart from the two
			// modeled targets.
			if !report.ModeledOperation {
				t.Error("the report does not say a modeled operation was classified")
			}
			declaration := declarationOf(t, report, "Fields")
			returned := wantResult(t, report, tt.src, analysis.TargetStatement,
				"return "+tt.qualifier+".Split(")
			called := wantResult(t, report, tt.src, analysis.TargetExpression,
				tt.qualifier+".Split(")

			dim := splitDimension(tt.parameter, tt.symbol)
			for _, target := range []struct {
				label  string
				result analysis.Result
			}{{"declaration", declaration}, {"return", returned}} {
				if got := describeBound(target.result); got != "Θ(1 + "+tt.symbol+")/conditional" {
					t.Errorf("%s: bound = %s, want Θ(1 + %s)/conditional\n  reason: %s",
						target.label, got, tt.symbol, target.result.Reason)
				}
				if target.result.Time.Growth != analysis.GrowthLinear ||
					target.result.Time.Dimension != dim {
					t.Errorf("%s: growth or dimension = %v %+v, want linear %+v",
						target.label, target.result.Time.Growth, target.result.Time.Dimension, dim)
				}
				if !slices.Equal(target.result.Time.Assumptions, splitExpectedAssumptions()) {
					t.Errorf("%s: assumptions = %v, want the modeled pair",
						target.label, target.result.Time.Assumptions)
				}
				if target.result.Space != nil || carriesAForeignFact(target.result) {
					t.Errorf("%s: unexpected space or foreign facts", target.label)
				}
			}
			if len(declaration.Time.Evidence) > 0 && len(returned.Time.Evidence) > 0 &&
				&declaration.Time.Evidence[0] == &returned.Time.Evidence[0] {
				t.Error("declaration and return share the evidence slice")
			}
			// The call keeps its own unknown record.
			wantUnknown(t, called, "call through Split")
		})
	}
}

// Each refusal compiles and stays well typed, and no node carries the model's
// linear claim. The declaration keeps its unknown record and the report flag
// stays clear.
func TestStringSplitRefusesShapes(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "a method with a receiver",
			src:  "package demo\n\nimport \"strings\"\n\ntype Bag struct{ items []string }\n\nfunc (b Bag) Fields(s string) []string { return strings.Split(s, \",\") }\n",
		},
		{
			name: "a generic declaration",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Fields[T any](s string) []string { return strings.Split(s, \",\") }\n",
		},
		{
			name: "a variadic parameter",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Fields(s ...string) []string { return strings.Split(s[0], \",\") }\n",
		},
		{
			name: "grouped parameters",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Fields(s, other string) []string { return strings.Split(s, \",\") }\n",
		},
		{
			name: "a blank parameter",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Fields(_ string) []string { return strings.Split(\"\", \",\") }\n",
		},
		{
			name: "a named result",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Fields(s string) (parts []string) { return strings.Split(s, \",\") }\n",
		},
		{
			name: "a defined slice result type",
			src:  "package demo\n\nimport \"strings\"\n\ntype Lines []string\n\nfunc Fields(s string) Lines { return strings.Split(s, \",\") }\n",
		},
		{
			name: "a variable separator",
			src:  "package demo\n\nimport \"strings\"\n\nvar sep string = \",\"\n\nfunc Fields(s string) []string { return strings.Split(s, sep) }\n",
		},
		{
			name: "an empty constant separator",
			src:  "package demo\n\nimport \"strings\"\n\nconst empty = \"\"\n\nfunc Fields(s string) []string { return strings.Split(s, empty) }\n",
		},
		{
			name: "a converted separator",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Fields(s string) []string { return strings.Split(s, string(\",\")) }\n",
		},
		{
			name: "another variable as the operand",
			src:  "package demo\n\nimport \"strings\"\n\nvar other string\n\nfunc Fields(s string) []string { return strings.Split(other, \",\") }\n",
		},
		{
			// The blank assignment keeps the import used, so the fixture
			// isolates the wrong qualifier: one direct call over the
			// parameter and no nested call.
			name: "a qualifier that is not the package",
			src:  "package demo\n\nimport \"strings\"\n\nvar custom struct{ Split func(string, string) []string }\n\nvar _ = strings.Split\n\nfunc Fields(s string) []string { return custom.Split(s, \",\") }\n",
		},
		{
			name: "extra work in the body",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Fields(s string) []string {\n\tout := strings.Split(s, \",\")\n\treturn out\n}\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("refusal fixture is not well typed: %v", report.TypeErrors)
			}
			// The report flag is checked on its own, apart from the targets.
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused shape")
			}
			wantUnknown(t, declarationOf(t, report, "Fields"), "")
			normalizeNoLinear(t, report)
			for i, result := range report.Results {
				proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
				if strings.Contains(proof, "+1 pieces") {
					t.Errorf("result %d carries the model's piece claim for a refused shape:\n  %s",
						i, proof)
				}
			}
		})
	}
}

// The four fixtures whose calls are invalid against the real strings package
// are labeled and checked apart from the compilable refusals above: an int
// constant as the separator, the one- and three-argument arities and the
// spread separator all fail to compile once the package is loaded, while the
// import-free analysis cannot detect a standard-library signature mismatch.
// The typedness flag therefore carries no signal for these fixtures, and the
// test asserts neither way; what every fixture must show is the same: no
// modeled flag, an unknown declaration and no split claim anywhere.
func TestStringSplitRefusesInvalidStdlibCalls(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "an int constant as the separator",
			src:  "package demo\n\nimport \"strings\"\n\nconst count = 42\n\nfunc Fields(s string) []string { return strings.Split(s, count) }\n",
		},
		{
			name: "a call with one argument",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Fields(s string) []string { return strings.Split(s) }\n",
		},
		{
			name: "a call with three arguments",
			src:  "package demo\n\nimport \"strings\"\n\nfunc Fields(s string) []string { return strings.Split(s, \",\", \"\") }\n",
		},
		{
			name: "a call with an ellipsis",
			src:  "package demo\n\nimport \"strings\"\n\nvar seps []string\n\nfunc Fields(s string) []string { return strings.Split(s, seps...) }\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			// The report's typedness is deliberately not asserted: the
			// import-free analysis cannot detect a standard-library
			// signature mismatch, so the flag carries no signal.
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for an invalid stdlib call")
			}
			wantUnknown(t, declarationOf(t, report, "Fields"), "")
			normalizeNoLinear(t, report)
			for i, result := range report.Results {
				proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
				if strings.Contains(proof, "+1 pieces") {
					t.Errorf("result %d carries the model's piece claim for an invalid stdlib call:\n  %s",
						i, proof)
				}
			}
		})
	}
}

// The one invalid fixture within user code is labeled and checked apart from
// the refusals above: the file is ill typed, and the declaration still earns
// no bound and no flag.
func TestStringSplitRefusesIllTypedFixture(t *testing.T) {
	src := "package demo\n\nimport \"strings\"\n\nvar sep string = 42\n\nfunc Fields(s string) []string { return strings.Split(s, sep) }\n"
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
	normalizeNoLinear(t, report)
}
