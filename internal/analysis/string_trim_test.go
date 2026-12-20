package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// trimAssumption is the one precondition a modeled trim call carries. It is
// restated here rather than shared with the rules, so a change to the wording
// fails a test.
func trimAssumption(name, kind string) string {
	return "the import of strings was not loaded, so the model assumes strings." + name +
		" has the standard signature of two string arguments and one string result and takes Θ(1) for the source-fixed " +
		kind + " under the fixed-byte comparison and constant-time substring descriptor model"
}

// trim wraps declarations in a package clause holding the aliased import and
// the fixed affix constant the reference wrappers use, so a fixture holds only
// the shapes the case is about.
func trim(declarations ...string) string {
	return "package demo\n\nimport st \"strings\"\n\nconst prefix = \"urn:\"\n\n" +
		strings.Join(declarations, "\n\n") + "\n"
}

// TestStringTrimWrapperReport covers the whole report of the reference
// wrappers.
//
// Reasoning: each call, the return that hands its result back and the
// declaration each carry conditional Θ(1) and nothing else, and the
// package-level const and import keep their own unknown records. The bound is
// conditional because the import was never loaded, so the assumption names its
// path, the operation, its standard signature over the source-fixed affix, and
// the two models the trim bound rests on. No target carries a storage measure
// or a trip count, and the call carries no type the checker established.
func TestStringTrimWrapperReport(t *testing.T) {
	const src = `package demo

import st "strings"

const prefix = "urn:"

func Remove(s string) string { return st.TrimPrefix(s, prefix) }
func Clean(s string) string { return st.TrimSuffix(s, ".") }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkResults(t, report, src, []want{
		{kind: analysis.TargetStatement, anchor: "import ",
			bound: boundUnknown, reason: "import declaration"},
		{kind: analysis.TargetStatement, anchor: "const ",
			bound: boundUnknown, reason: "compile-time constant"},
		{kind: analysis.TargetFunction, name: "Remove", anchor: "func Remove",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "the declaration returns one modeled strings.TrimPrefix call"},
		{kind: analysis.TargetStatement, anchor: "return st.TrimPrefix(",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "the return hands back the trimmed string"},
		{kind: analysis.TargetExpression, anchor: "st.TrimPrefix(s, prefix)",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "call of the modeled strings.TrimPrefix operation"},
		{kind: analysis.TargetFunction, name: "Clean", anchor: "func Clean",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "the declaration returns one modeled strings.TrimSuffix call"},
		{kind: analysis.TargetStatement, anchor: "return st.TrimSuffix(",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "the return hands back the trimmed string"},
		{kind: analysis.TargetExpression, anchor: `st.TrimSuffix(s, ".")`,
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "call of the modeled strings.TrimSuffix operation"},
	})
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	wrappers := []struct {
		caller   string
		callee   string
		kind     string
		call     string
		evidence []string
	}{
		{
			caller: "Remove",
			callee: "TrimPrefix",
			kind:   "prefix",
			call:   "st.TrimPrefix(s, prefix)",
			evidence: []string{
				"the checker bound the qualifier of this selector to the package this file imports as strings",
				"the selection names TrimPrefix",
				"the declaration of Remove is one named string parameter and one unnamed string result",
				"the first argument is the parameter s itself by the checker's own object",
				"the affix is prefix, fixed by the source",
				"the result is one substring descriptor of the input",
			},
		},
		{
			caller: "Clean",
			callee: "TrimSuffix",
			kind:   "suffix",
			call:   `st.TrimSuffix(s, ".")`,
			evidence: []string{
				"the checker bound the qualifier of this selector to the package this file imports as strings",
				"the selection names TrimSuffix",
				"the declaration of Clean is one named string parameter and one unnamed string result",
				"the first argument is the parameter s itself by the checker's own object",
				"the affix is a string literal, fixed by the source",
				"the result is one substring descriptor of the input",
			},
		},
	}
	for _, w := range wrappers {
		returnAnchor := "return " + w.call
		for _, target := range []struct {
			kind   analysis.TargetKind
			anchor string
		}{
			{analysis.TargetFunction, "func " + w.caller},
			{analysis.TargetStatement, returnAnchor},
			{analysis.TargetExpression, w.call},
		} {
			result := wantResult(t, report, src, target.kind, target.anchor)
			if got := result.Time.Assumptions; len(got) != 1 || got[0] != trimAssumption(w.callee, w.kind) {
				t.Errorf("%v at %q carries assumptions %q, want the one modeled assumption",
					target.kind, target.anchor, got)
			}
			if result.Space != nil {
				t.Errorf("%v at %q reports a storage measure the model does not prove", target.kind, target.anchor)
			}
			if result.Trips != nil {
				t.Errorf("%v at %q reports a trip count the model does not prove", target.kind, target.anchor)
			}
		}
		call := wantResult(t, report, src, analysis.TargetExpression, w.call)
		for _, evidence := range w.evidence {
			if !contains(call.Time.Evidence, evidence) {
				t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
			}
		}
	}
}

// TestStringTrimWrapperIsOneConditionalConstant covers the accepted wrapper
// shapes: both operations, over a literal and over a named constant, with the
// import in its default and alias forms.
//
// Reasoning: every fixture is valid Go, so the report must not call it ill
// typed, and each earns the one conditional bound carrying the one modeled
// assumption on the call, the return and the declaration. The alias of the
// string names the same type as the predeclared one, so a constant declared
// through it fixes the affix just the same.
func TestStringTrimWrapperIsOneConditionalConstant(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		caller string
		callee string
		kind   string
		anchor string
		affix  string
	}{
		{
			name:   "prefix over a string literal",
			src:    trim(`func Remove(s string) string { return st.TrimPrefix(s, "urn:") }`),
			caller: "Remove", callee: "TrimPrefix", kind: "prefix",
			anchor: `st.TrimPrefix(s, "urn:")`, affix: "a string literal",
		},
		{
			name:   "prefix over a named constant",
			src:    trim(`func Remove(s string) string { return st.TrimPrefix(s, prefix) }`),
			caller: "Remove", callee: "TrimPrefix", kind: "prefix",
			anchor: "st.TrimPrefix(s, prefix)", affix: "prefix",
		},
		{
			name:   "suffix over a string literal",
			src:    trim(`func Clean(s string) string { return st.TrimSuffix(s, ".") }`),
			caller: "Clean", callee: "TrimSuffix", kind: "suffix",
			anchor: `st.TrimSuffix(s, ".")`, affix: "a string literal",
		},
		{
			name: "suffix over a typed string constant",
			src: trim(`const tail string = "."`,
				`func Clean(s string) string { return st.TrimSuffix(s, tail) }`),
			caller: "Clean", callee: "TrimSuffix", kind: "suffix",
			anchor: "st.TrimSuffix(s, tail)", affix: "tail",
		},
		{
			name:   "default import",
			src:    "package demo\n\nimport \"strings\"\n\nfunc Remove(s string) string { return strings.TrimPrefix(s, \"urn:\") }\n",
			caller: "Remove", callee: "TrimPrefix", kind: "prefix",
			anchor: `strings.TrimPrefix(s, "urn:")`, affix: "a string literal",
		},
		{
			name: "affix constant through an alias of string",
			src: trim(`type Badge = string`, `const reserved Badge = "urn:"`,
				`func Remove(s string) string { return st.TrimPrefix(s, reserved) }`),
			caller: "Remove", callee: "TrimPrefix", kind: "prefix",
			anchor: "st.TrimPrefix(s, reserved)", affix: "reserved",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			call := wantResult(t, report, tt.src, analysis.TargetExpression, tt.anchor)
			if got := describeBound(call); got != conditionalBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, call.Reason)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say a modeled operation was classified")
			}
			for _, target := range []struct {
				kind   analysis.TargetKind
				anchor string
			}{
				{analysis.TargetFunction, "func " + tt.caller},
				{analysis.TargetStatement, "return "},
				{analysis.TargetExpression, tt.anchor},
			} {
				result := wantResult(t, report, tt.src, target.kind, target.anchor)
				if got := result.Time.Assumptions; len(got) != 1 || got[0] != trimAssumption(tt.callee, tt.kind) {
					t.Errorf("%v at %q carries assumptions %q, want the one modeled assumption",
						target.kind, target.anchor, got)
				}
				if result.Space != nil {
					t.Errorf("%v at %q reports a storage measure the model does not prove", target.kind, target.anchor)
				}
				if result.Trips != nil {
					t.Errorf("%v at %q reports a trip count the model does not prove", target.kind, target.anchor)
				}
			}
			for _, evidence := range []string{
				"the checker bound the qualifier of this selector to the package this file imports as strings",
				"the selection names " + tt.callee,
				"the declaration of " + tt.caller + " is one named string parameter and one unnamed string result",
				"the first argument is the parameter s itself by the checker's own object",
				"the affix is " + tt.affix + ", fixed by the source",
				"the result is one substring descriptor of the input",
			} {
				if !contains(call.Time.Evidence, evidence) {
					t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
				}
			}
		})
	}
}

// TestStringTrimRefusesShapesOutsideTheModel covers what the model refuses.
//
// Reasoning: each fixture is one shape away from the wrapper the model covers,
// and each refusal names itself rather than falling back to a generic reason.
// The valid fixtures are well typed Go, so their refusal is the model's and not
// the checker's. The compiler-invalid fixtures are the ones the Go compiler
// rejects through the loaded strings signature, which this analysis never loads:
// the isolated checker holds no diagnostic in their own code, so their refusal
// is the model's as well. The malformed fixtures carry a defect the checker sees
// without the import, so the report keeps its type error visible while the call
// still earns no bound. Every refused call leaves the report saying no modeled
// operation was classified.
func TestStringTrimRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name            string
		src             string
		anchor          string
		reason          string
		valid           bool
		compilerInvalid bool
		malformed       bool
	}{
		{
			name:   "an operation outside the model",
			src:    trim(`func Fold(s string) string { return st.Trim(s, "urn:") }`),
			anchor: `st.Trim(s, "urn:")`,
			reason: "call through Trim is not resolved to a supported operation",
			valid:  true,
		},
		{
			name:   "a second parameter",
			src:    trim(`func Mark(s, t string) string { return st.TrimSuffix(s, ".") }`),
			anchor: `st.TrimSuffix(s, ".")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "a named result",
			src:    trim(`func Mark(s string) (ok string) { return st.TrimSuffix(s, ".") }`),
			anchor: `st.TrimSuffix(s, ".")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:            "a result that is not string",
			src:             trim(`func Mark(s string) bool { return st.TrimSuffix(s, ".") }`),
			anchor:          `st.TrimSuffix(s, ".")`,
			reason:          "the declaration of Mark is not the modeled signature",
			compilerInvalid: true,
		},
		{
			name: "a method with a receiver",
			src: trim(`type marker struct{ name string }`,
				`func (m marker) Mark(s string) string { return st.TrimSuffix(s, ".") }`),
			anchor: `st.TrimSuffix(s, ".")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "a generic declaration",
			src:    trim(`func Mark[T any](s string) string { return st.TrimSuffix(s, ".") }`),
			anchor: `st.TrimSuffix(s, ".")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "an unnamed parameter",
			src:    trim(`func Mark(string) string { return st.TrimSuffix("", ".") }`),
			anchor: `st.TrimSuffix("", ".")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "a blank parameter",
			src:    trim(`func Mark(_ string) string { return st.TrimSuffix("", ".") }`),
			anchor: `st.TrimSuffix("", ".")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "a blank function name",
			src:    trim(`func _(s string) string { return st.TrimSuffix(s, ".") }`),
			anchor: `st.TrimSuffix(s, ".")`,
			reason: "the declaration is named _, so it has no callable binding",
			valid:  true,
		},
		{
			name: "a call inside a function literal",
			src: trim("func Mark(s string) string {\n" +
				"\tf := func() string { return st.TrimSuffix(s, \".\") }\n" +
				"\treturn f()\n" +
				"}"),
			anchor: `st.TrimSuffix(s, ".")`,
			reason: "the modeled call is inside a function literal",
			valid:  true,
		},
		{
			name:   "a statement after the direct return",
			src:    trim(`func Mark(s string) string { return st.TrimSuffix(s, "."); return s }`),
			anchor: `st.TrimSuffix(s, ".")`,
			reason: "the body of Mark is not the one direct return",
			valid:  true,
		},
		{
			name:   "a second statement in the body",
			src:    trim(`func Mark(s string) string { trimmed := st.TrimSuffix(s, "."); return trimmed }`),
			anchor: `st.TrimSuffix(s, ".")`,
			reason: "the body of Mark is not the one direct return",
			valid:  true,
		},
		{
			name:   "the call inside a larger expression",
			src:    trim(`func Mark(s string) string { return "urn:" + st.TrimSuffix(s, ".") }`),
			anchor: `st.TrimSuffix(s, ".")`,
			reason: "the body of Mark is not the one direct return",
			valid:  true,
		},
		{
			name: "the first argument is another variable",
			src: trim(`var other string`,
				`func Mark(s string) string { return st.TrimSuffix(other, ".") }`),
			anchor: `st.TrimSuffix(other, ".")`,
			reason: "is not the parameter s of the enclosing declaration",
			valid:  true,
		},
		{
			name:   "the first argument is a conversion",
			src:    trim(`func Mark(s string) string { return st.TrimSuffix(string(s), ".") }`),
			anchor: `st.TrimSuffix(string(s), ".")`,
			reason: "the first argument of the call to strings.TrimSuffix is not a plain variable reference",
			valid:  true,
		},
		{
			name: "the affix is a variable",
			src: trim(`var tail = "."`,
				`func Mark(s string) string { return st.TrimSuffix(s, tail) }`),
			anchor: "st.TrimSuffix(s, tail)",
			reason: "the second argument of the call to strings.TrimSuffix is not a string literal or a checked " +
				"string constant",
			valid: true,
		},
		{
			name:   "the affix is a computation",
			src:    trim(`func Mark(s string) string { return st.TrimSuffix(s, "u" + "rn:") }`),
			anchor: `st.TrimSuffix(s, "u" + "rn:")`,
			reason: "the second argument of the call to strings.TrimSuffix is not a string literal or a checked " +
				"string constant",
			valid: true,
		},
		{
			name:   "the affix is a nested call",
			src:    trim(`func Mark(s string) string { return st.TrimSuffix(st.TrimPrefix(s, "u"), ".") }`),
			anchor: `st.TrimSuffix(st.TrimPrefix(s, "u"), ".")`,
			reason: "the first argument of the call to strings.TrimSuffix is not a plain variable reference",
			valid:  true,
		},
		{
			name: "a parameter of a defined string type",
			src: trim(`type Badge string`,
				`func Mark(t Badge) string { return st.TrimSuffix(t, ".") }`),
			anchor:          `st.TrimSuffix(t, ".")`,
			reason:          "the declaration of Mark is not the modeled signature",
			compilerInvalid: true,
		},
		{
			name: "an affix of a defined string constant",
			src: trim(`type Badge string`, `const reserved Badge = "urn:"`,
				`func Mark(s string) string { return st.TrimSuffix(s, reserved) }`),
			anchor: "st.TrimSuffix(s, reserved)",
			reason: "the second argument of the call to strings.TrimSuffix is not a string literal or a checked " +
				"string constant",
			compilerInvalid: true,
		},
		{
			name:   "an affix that is a rune literal",
			src:    trim(`func Mark(s string) string { return st.TrimSuffix(s, '.') }`),
			anchor: `st.TrimSuffix(s, '.')`,
			reason: "the second argument of the call to strings.TrimSuffix is not a string literal or a checked " +
				"string constant",
			compilerInvalid: true,
		},
		{
			name: "an ellipsis argument",
			src: trim(`var rest []string`,
				`func Mark(s string) string { return st.TrimSuffix(s, rest...) }`),
			anchor:          "st.TrimSuffix(s, rest...)",
			reason:          "called with an ellipsis",
			compilerInvalid: true,
		},
		{
			name:            "no affix argument",
			src:             trim(`func Mark(s string) string { return st.TrimSuffix(s) }`),
			anchor:          "st.TrimSuffix(s)",
			reason:          "called with the wrong number of arguments",
			compilerInvalid: true,
		},
		{
			name:            "an extra argument",
			src:             trim(`func Mark(s string) string { return st.TrimSuffix(s, ".", "x") }`),
			anchor:          `st.TrimSuffix(s, ".", "x")`,
			reason:          "called with the wrong number of arguments",
			compilerInvalid: true,
		},
		{
			name: "a duplicate strings import",
			src: "package demo\n\nimport (\n\t\"strings\"\n\t\"strings\"\n)\n\n" +
				`func Mark(s string) string { return strings.TrimSuffix(s, "urn:") }` + "\n",
			anchor:          `strings.TrimSuffix(s, "urn:")`,
			reason:          "call through TrimSuffix is not resolved to a supported operation",
			compilerInvalid: true,
		},
		{
			name: "the qualifier shadowed by a parameter",
			src: trim(`var _ = st.TrimSuffix`,
				`type marker struct{}`,
				`func (marker) TrimSuffix(a,b string) string {return a+b}`,
				`func Mark(st marker) string {return st.TrimSuffix("a",".")}`),
			anchor: `st.TrimSuffix("a",".")`,
			reason: "call through TrimSuffix is not resolved to a supported operation",
			valid:  true,
		},
		{
			name: "a declaration the checker reports a problem in",
			src: trim(`func Mark(s string) string { return st.TrimSuffix(s, "urn:") }`,
				`var Mark = 1`),
			anchor:    `st.TrimSuffix(s, "urn:")`,
			reason:    "the type checker reported a problem in the declaration of Mark",
			malformed: true,
		},
		{
			name: "an affix of a malformed string constant",
			src: trim(`const Bad string = 123`,
				`func Mark(s string) string { return st.TrimSuffix(s, Bad) }`),
			anchor: "st.TrimSuffix(s, Bad)",
			reason: "the second argument of the call to strings.TrimSuffix is not a string literal or a checked " +
				"string constant",
			malformed: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if tt.valid && report.IllTyped {
				t.Fatalf("valid fixture is not well typed: %v", report.TypeErrors)
			}
			if tt.compilerInvalid && report.IllTyped {
				t.Fatalf("the compiler-invalid fixture carries an isolated diagnostic: %v", report.TypeErrors)
			}
			if tt.malformed && (!report.IllTyped || len(report.TypeErrors) == 0) {
				t.Fatalf("the malformed fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			call := findResult(t, report, tt.src, analysis.TargetExpression, tt.anchor)
			if call == nil {
				t.Fatalf("the report holds no expression result at %q", tt.anchor)
			}
			wantUnknown(t, *call, tt.reason)
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused call")
			}
			if !hasLimitation(report, "imports were not loaded") {
				t.Errorf("the report does not keep the import visible: %v", report.Limitations)
			}
			if strings.Contains(strings.Join(report.Limitations, "\n"), "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused call: %v", report.Limitations)
			}
		})
	}
}

// TestStringTrimLimitationStatesTheException covers how the report describes an
// import the trim rule models.
//
// Reasoning: the import stays listed as not loaded, because it is. What changes
// is only the claim about the work that depends on one, which the model narrows
// for the file it applied to. A file that imports the package without a modeled
// call keeps the blanket claim.
func TestStringTrimLimitationStatesTheException(t *testing.T) {
	withModel, _ := analyzeSource(t, trim(`func Remove(s string) string { return st.TrimPrefix(s, prefix) }`))
	withoutModel, _ := analyzeSource(t, "package demo\n\nimport \"strings\"\n\nfunc Keep(s string) string { return strings.TrimSpace(s) }\n")
	if !withModel.ModeledOperation {
		t.Error("the modeled file does not report a modeled operation")
	}
	if withoutModel.ModeledOperation {
		t.Error("a file with no modeled call reports one")
	}
	modeled := "imports were not loaded: strings; modeled operations contribute to conditional bounds and all " +
		"other import-dependent work is unknown"
	if !hasLimitation(withModel, modeled) {
		t.Errorf("the modeled report does not state the modeled case: %v", withModel.Limitations)
	}
	blanket := "imports were not loaded: strings; every import is outside this isolated analysis, so the " +
		"operations that depend on one are unknown"
	if !hasLimitation(withoutModel, blanket) {
		t.Errorf("the unmodeled report lost the blanket claim: %v", withoutModel.Limitations)
	}
	if hasLimitation(withModel, blanket) {
		t.Errorf("the modeled report keeps the blanket claim: %v", withModel.Limitations)
	}
}
