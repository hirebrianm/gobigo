package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// normalizeSource is the exact normalization function the model covers.
const normalizeSource = `package demo

import "strings"

func clean(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(s, ".")
	return s
}
`

// normalizeExpectedAssumptions is the pair of preconditions the modeled bounds
// carry. They are restated here rather than shared with the rules, so a change
// to the wording fails a test.
func normalizeExpectedAssumptions() []string {
	return []string{
		"the import of strings was not loaded, so the model assumes the standard signatures of " +
			"strings.TrimSpace, strings.ToLower and strings.TrimSuffix, and that each call completes successfully " +
			"with a result the string representation can hold",
		"the scan cost model has the modeled TrimSpace process the bytes it removes plus bounded overhead and " +
			"the modeled ToLower scan every remaining byte even when unchanged, with bounded work per rune or " +
			"invalid byte and amortized linear output construction while the UTF-8 width can change, and the " +
			"fixed suffix and its constant-time descriptor add bounded cost only in the invocation, and claims " +
			"no guarantee about Go allocation or run-time behavior",
	}
}

// normalizeNoLinear fails when any result carries a growing bound: a refused
// shape must leave the whole report without the model's linear claim.
func normalizeNoLinear(t *testing.T, report analysis.Report) {
	t.Helper()
	for i, result := range report.Results {
		if result.Time.Supported() && result.Time.Growth != analysis.GrowthConstant {
			t.Errorf("result %d (%s) carries the growing bound %s for a refused shape:\n  %s",
				i, result.Kind, describeBound(result), result.Reason)
		}
	}
}

// TestStringNormalizeReport covers the whole report of the reference function.
//
// Reasoning: the declaration and the first assignment inclusive of its
// right-hand side each carry the conditional Θ(1 + n) bound and nothing else.
// The import keeps its own unknown record, the three calls and the assignments
// keep the ordinary rules' unknown outcomes, and the nested calls earn no linear
// bound of their own. The tail return is the variable return rule's own
// established Θ(1): it copies one string descriptor and claims nothing about the
// scan the assignments performed. The declaration's bound is conditional because
// the import was never loaded, so the assumptions name the standard signatures,
// the successful representable results and the scan cost model.
func TestStringNormalizeReport(t *testing.T) {
	report, _ := analyzeSource(t, normalizeSource)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkResults(t, report, normalizeSource, []want{
		{kind: analysis.TargetStatement, anchor: "import ",
			bound: boundUnknown, reason: "import declaration"},
		{kind: analysis.TargetFunction, name: "clean", anchor: "func clean",
			bound: "Θ(1 + n)/conditional", certainty: analysis.CertaintyConditional, assumptions: 2,
			reason: "each invocation takes Θ(1 + n)"},
		{kind: analysis.TargetStatement, anchor: "s = strings.ToLower(strings.TrimSpace(s))",
			bound: "Θ(1 + n)/conditional", certainty: analysis.CertaintyConditional, assumptions: 2,
			reason: "including its right-hand side takes Θ(1 + n)"},
		{kind: analysis.TargetExpression, anchor: "strings.ToLower(strings.TrimSpace(s))",
			bound: boundUnknown, reason: "call through ToLower is not resolved to a supported operation"},
		{kind: analysis.TargetExpression, anchor: "strings.TrimSpace(s)",
			bound: boundUnknown, reason: "call through TrimSpace is not resolved to a supported operation"},
		{kind: analysis.TargetStatement, anchor: `s = strings.TrimSuffix(s, ".")`,
			bound: boundUnknown, reason: "assignment is not a supported constant-time operation"},
		{kind: analysis.TargetExpression, anchor: `strings.TrimSuffix(s, ".")`,
			bound: boundUnknown, reason: "the body of clean is not the one direct return of this call"},
		{kind: analysis.TargetStatement, anchor: "return s",
			bound: establishedBound, certainty: analysis.CertaintyEstablished,
			reason: "return of an existing variable copies one fixed-size value"},
	})
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	if strings.Contains(strings.Join(report.Limitations, "\n"), "modeled calls have conditional bounds") {
		t.Errorf("the modeled report keeps the misleading claim about calls: %v", report.Limitations)
	}
	dim := analysis.Dimension{Name: "s", Symbol: "n", Definition: "n = len(s) in bytes"}
	declaration := declarationOf(t, report, "clean")
	assignment := wantResult(t, report, normalizeSource, analysis.TargetStatement,
		"s = strings.ToLower(strings.TrimSpace(s))")
	for _, target := range []struct {
		label  string
		result analysis.Result
	}{
		{"declaration", declaration},
		{"first assignment", assignment},
	} {
		if target.result.Time.Growth != analysis.GrowthLinear ||
			target.result.Time.Dimension != dim {
			t.Errorf("%s: growth or dimension = %v %+v, want linear %+v",
				target.label, target.result.Time.Growth, target.result.Time.Dimension, dim)
		}
		if !slices.Equal(target.result.Time.Assumptions, normalizeExpectedAssumptions()) {
			t.Errorf("%s: assumptions = %v, want the modeled pair",
				target.label, target.result.Time.Assumptions)
		}
		if len(target.result.Time.Evidence) == 0 {
			t.Errorf("%s: supported bound carries no evidence", target.label)
		}
		if target.result.Space != nil || carriesAForeignFact(target.result) {
			t.Errorf("%s: unexpected space or foreign facts", target.label)
		}
	}
	if len(declaration.Time.Assumptions) == 2 && len(assignment.Time.Assumptions) == 2 &&
		&declaration.Time.Assumptions[0] == &assignment.Time.Assumptions[0] {
		t.Error("declaration and first assignment share the assumption slice")
	}
	if len(declaration.Time.Evidence) > 0 && len(assignment.Time.Evidence) > 0 &&
		&declaration.Time.Evidence[0] == &assignment.Time.Evidence[0] {
		t.Error("declaration and first assignment share the evidence slice")
	}
	proof := declaration.Reason + " " + strings.Join(declaration.Time.Evidence, " ")
	for _, phrase := range []string{"on entry", "removed plus remaining", "all-whitespace",
		"UTF-8 width", "bounded cost only in the invocation", "no allocation promise",
		"no linear bound of their own"} {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the declaration's proof lacks %q:\n%s", phrase, proof)
		}
	}
	assignProof := assignment.Reason + " " + strings.Join(assignment.Time.Evidence, " ")
	for _, phrase := range []string{"right-hand side", "on entry", "no linear bound of their own",
		"removed plus remaining", "UTF-8 width", "bounded cost only in the invocation",
		"no allocation promise"} {
		if !strings.Contains(assignProof, phrase) {
			t.Errorf("the first assignment's proof lacks %q:\n%s", phrase, assignProof)
		}
	}
}

// TestStringNormalizeAcceptsLookalikes covers the accepted shapes: the import
// in its default and alias forms, parameters that own a size symbol, and every
// source-fixed suffix the affix rule admits.
//
// Reasoning: every fixture is valid Go, so the report must not call it ill
// typed, and the declaration and the first assignment each earn the one
// conditional Θ(1 + symbol) bound over the parameter's byte length on entry.
// The symbol is the first free one the closed byte-length set offers, the same
// choice the concatenation rule makes.
func TestStringNormalizeAcceptsLookalikes(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		caller    string
		parameter string
		qualifier string
		symbol    string
	}{
		{
			name:   "aliased import",
			src:    "package demo\n\nimport st \"strings\"\n\nfunc Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, \".\"); return s }\n",
			caller: "Clean", parameter: "s", qualifier: "st", symbol: "n",
		},
		{
			name:   "default import",
			src:    "package demo\n\nimport \"strings\"\n\nfunc Clean(s string) string { s = strings.ToLower(strings.TrimSpace(s)); s = strings.TrimSuffix(s, \".\"); return s }\n",
			caller: "Clean", parameter: "s", qualifier: "strings", symbol: "n",
		},
		{
			name:   "a parameter that owns n",
			src:    trim(`func OwnsN(n string) string { n = st.ToLower(st.TrimSpace(n)); n = st.TrimSuffix(n, "."); return n }`),
			caller: "OwnsN", parameter: "n", qualifier: "st", symbol: "m",
		},
		{
			name:   "a parameter that owns m",
			src:    trim(`func OwnsM(m string) string { m = st.ToLower(st.TrimSpace(m)); m = st.TrimSuffix(m, "."); return m }`),
			caller: "OwnsM", parameter: "m", qualifier: "st", symbol: "n",
		},
		{
			name:   "a parameter that owns no size symbol",
			src:    trim(`func OwnsValue(value string) string { value = st.ToLower(st.TrimSpace(value)); value = st.TrimSuffix(value, "."); return value }`),
			caller: "OwnsValue", parameter: "value", qualifier: "st", symbol: "n",
		},
		{
			name:   "a named constant suffix",
			src:    trim(`const tail = "."`, `func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, tail); return s }`),
			caller: "Clean", parameter: "s", qualifier: "st", symbol: "n",
		},
		{
			name:   "a typed string constant suffix",
			src:    trim(`const tail string = "."`, `func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, tail); return s }`),
			caller: "Clean", parameter: "s", qualifier: "st", symbol: "n",
		},
		{
			name: "an affix constant through an alias of string",
			src: trim(`type Badge = string`, `const reserved Badge = "."`,
				`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, reserved); return s }`),
			caller: "Clean", parameter: "s", qualifier: "st", symbol: "n",
		},
		{
			name:   "a different source-fixed suffix",
			src:    trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "..."); return s }`),
			caller: "Clean", parameter: "s", qualifier: "st", symbol: "n",
		},
		{
			name:   "an empty source-fixed suffix",
			src:    trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, ""); return s }`),
			caller: "Clean", parameter: "s", qualifier: "st", symbol: "n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say a modeled operation was classified")
			}
			dim := analysis.Dimension{Name: tt.parameter, Symbol: tt.symbol,
				Definition: tt.symbol + " = len(" + tt.parameter + ") in bytes"}
			assignAnchor := tt.parameter + " = " + tt.qualifier + ".ToLower(" + tt.qualifier +
				".TrimSpace(" + tt.parameter + "))"
			declaration := declarationOf(t, report, tt.caller)
			assignment := wantResult(t, report, tt.src, analysis.TargetStatement, assignAnchor)
			for _, target := range []struct {
				label  string
				result analysis.Result
			}{{"declaration", declaration}, {"first assignment", assignment}} {
				if got := describeBound(target.result); got != "Θ(1 + "+tt.symbol+")/conditional" {
					t.Errorf("%s: bound = %s, want Θ(1 + %s)/conditional\n  reason: %s",
						target.label, got, tt.symbol, target.result.Reason)
				}
				if target.result.Time.Growth != analysis.GrowthLinear ||
					target.result.Time.Dimension != dim {
					t.Errorf("%s: growth or dimension = %v %+v, want linear %+v",
						target.label, target.result.Time.Growth, target.result.Time.Dimension, dim)
				}
				if !slices.Equal(target.result.Time.Assumptions, normalizeExpectedAssumptions()) {
					t.Errorf("%s: assumptions = %v, want the modeled pair",
						target.label, target.result.Time.Assumptions)
				}
				if len(target.result.Time.Evidence) == 0 {
					t.Errorf("%s: supported bound carries no evidence", target.label)
				}
				if target.result.Space != nil || carriesAForeignFact(target.result) {
					t.Errorf("%s: unexpected space or foreign facts", target.label)
				}
			}
		})
	}
}

// TestStringNormalizeRefusesShapesOutsideTheModel covers what the model
// refuses.
//
// Reasoning: each fixture is one shape away from the reference function, and
// each leaves the whole report without the model's linear claim. The valid
// fixtures are well typed Go, so their refusal is the model's and not the
// checker's. The compiler-invalid fixtures are the ones the Go compiler
// rejects in a full build, mostly through the loaded strings signature this
// analysis never loads and the duplicate import through its import block,
// while the isolated checker holds no diagnostic in their own code, so their
// refusal is the model's as well. The malformed fixtures carry a defect the
// checker sees without the import, so the report keeps its type error visible.
// Every refused shape leaves the report saying no modeled operation was
// classified.
func TestStringNormalizeRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name            string
		src             string
		caller          string
		reason          string
		valid           bool
		compilerInvalid bool
		malformed       bool
	}{
		{
			name:   "the chain is swapped",
			src:    trim(`func Clean(s string) string { s = st.TrimSpace(st.ToLower(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "TrimSpace with the wrong arity",
			src:    trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s, ".")); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", compilerInvalid: true,
		},
		{
			name:   "ToLower with the wrong arity",
			src:    trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s), "."); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", compilerInvalid: true,
		},
		{
			name:   "TrimSuffix with the wrong arity",
			src:    trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s); return s }`),
			caller: "Clean", reason: "not a supported constant-time", compilerInvalid: true,
		},
		{
			name: "an ellipsis argument",
			src: trim(`var rest []string`,
				`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, rest...); return s }`),
			caller: "Clean", reason: "not a supported constant-time", compilerInvalid: true,
		},
		{
			name:   "a short declaration",
			src:    trim(`func Clean(s string) string { t := st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(t, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a compound assignment",
			src:    trim(`func Clean(s string) string { s += st.TrimSpace(s); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a different call in the chain",
			src:    trim(`func Clean(s string) string { s = st.ToUpper(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "the qualifier is bound to another package",
			src:    "package demo\n\nimport (\n\tfm \"fmt\"\n\t\"strings\"\n)\n\nfunc Clean(s string) string { s = fm.ToLower(strings.TrimSpace(s)); s = strings.TrimSuffix(s, \".\"); return s }\n",
			caller: "Clean", reason: "not a supported constant-time", compilerInvalid: true,
		},
		{
			name:   "the inner call is a function literal",
			src:    trim(`func Clean(s string) string { s = st.ToLower(func() string { return st.TrimSpace(s) }()); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "the affix is a variable",
			src:    trim(`var tail = "."`, `func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, tail); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "the affix is a computation",
			src:    trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "." + "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "the first argument is another variable",
			src:    trim(`var other string`, `func Clean(s string) string { s = st.ToLower(st.TrimSpace(other)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "the destination is another variable",
			src:    trim(`var other string`, `func Clean(s string) string { other = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "the return is another variable",
			src:    trim(`var other string`, `func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return other }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a second parameter",
			src:    trim(`func Clean(s, t string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a named result",
			src:    trim(`func Clean(s string) (ok string) { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a result that is not string",
			src:    trim(`func Clean(s string) int { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", malformed: true,
		},
		{
			name:   "an unnamed parameter",
			src:    trim(`func Clean(string) string { s := st.ToLower(st.TrimSpace("x")); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a blank parameter",
			src:    trim(`func Clean(_ string) string { s := st.ToLower(st.TrimSpace("x")); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a blank function name",
			src:    trim(`func _(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "_", reason: "not a supported constant-time", valid: true,
		},
		{
			name: "a method with a receiver",
			src: trim(`type marker struct{}`,
				`func (marker) Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a generic declaration",
			src:    trim(`func Clean[T any](s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "is generic", valid: true,
		},
		{
			name:   "an extra statement in the body",
			src:    trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = "done"; s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "no return",
			src:    trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, ".") }`),
			caller: "Clean", reason: "not a supported constant-time", malformed: true,
		},
		{
			name:   "a duplicate strings import",
			src:    "package demo\n\nimport (\n\t\"strings\"\n\t\"strings\"\n)\n\nfunc Clean(s string) string {\n\ts = strings.ToLower(strings.TrimSpace(s))\n\ts = strings.TrimSuffix(s, \".\")\n\treturn s\n}\n",
			caller: "Clean", reason: "not a supported constant-time", compilerInvalid: true,
		},
		{
			name: "a declaration the checker reports a problem in",
			src: trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`,
				`var Clean = 1`),
			caller: "Clean", reason: "not a supported constant-time", malformed: true,
		},
		{
			name:   "a discarded first call",
			src:    trim(`func Clean(s string) string { st.ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a discarded second call",
			src:    trim(`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name:   "a non-call argument to ToLower",
			src:    trim(`func Clean(s string) string { s = st.ToLower(s); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name: "the TrimSuffix destination is a global",
			src: trim(`var other string`,
				`func Clean(s string) string { s = st.ToLower(st.TrimSpace(s)); other = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
		},
		{
			name: "a lookalike non-package selector",
			src: trim(`var custom struct{ ToLower func(string) string }`,
				`func Clean(s string) string { s = (custom).ToLower(st.TrimSpace(s)); s = st.TrimSuffix(s, "."); return s }`),
			caller: "Clean", reason: "not a supported constant-time", valid: true,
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
			wantUnknown(t, declarationOf(t, report, tt.caller), tt.reason)
			normalizeNoLinear(t, report)
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused shape")
			}
		})
	}
}

// normalizeDirectExpectedAssumptions is the pair of preconditions the direct
// return's bounds carry. They name only the two modeled calls and drop the
// suffix clause, and are restated here rather than shared with the rules, so a
// change to the wording fails a test.
func normalizeDirectExpectedAssumptions() []string {
	return []string{
		"the import of strings was not loaded, so the model assumes the standard signatures of " +
			"strings.TrimSpace and strings.ToLower, and that each call completes successfully with a " +
			"result the string representation can hold",
		"the scan cost model has the modeled TrimSpace process the bytes it removes plus bounded overhead and " +
			"the modeled ToLower scan every remaining byte even when unchanged, with bounded work per rune or " +
			"invalid byte and amortized linear output construction while the UTF-8 width can change and " +
			"claims no guarantee about Go allocation or run-time behavior",
	}
}

// Check both inclusive bounds and keep each nested call unknown.
func TestStringNormalizeDirectReturn(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		parameter string
		qualifier string
		symbol    string
	}{
		{
			name:      "the default import",
			src:       "package demo\n\nimport \"strings\"\n\nfunc Clean(s string) string { return strings.ToLower(strings.TrimSpace(s)) }\n",
			parameter: "s", qualifier: "strings", symbol: "n",
		},
		{
			name:      "an aliased import and a parameter that owns n",
			src:       "package demo\n\nimport st \"strings\"\n\nfunc Clean(n string) string { return st.ToLower(st.TrimSpace(n)) }\n",
			parameter: "n", qualifier: "st", symbol: "m",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say a modeled operation was classified")
			}
			dim := analysis.Dimension{Name: tt.parameter, Symbol: tt.symbol,
				Definition: tt.symbol + " = len(" + tt.parameter + ") in bytes"}
			declaration := declarationOf(t, report, "Clean")
			returned := wantResult(t, report, tt.src, analysis.TargetStatement,
				"return "+tt.qualifier+".ToLower("+tt.qualifier+".TrimSpace("+tt.parameter+"))")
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
				if !slices.Equal(target.result.Time.Assumptions, normalizeDirectExpectedAssumptions()) {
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
				for _, phrase := range []string{"on entry", "removed plus remaining", "all-whitespace",
					"UTF-8 width", "no linear bound of their own"} {
					if !strings.Contains(proof, phrase) {
						t.Errorf("%s: the proof lacks %q:\n%s", target.label, phrase, proof)
					}
				}
				for _, forbidden := range []string{"suffix", "store", "allocation"} {
					if strings.Contains(proof, forbidden) {
						t.Errorf("%s: the direct proof claims %q:\n%s", target.label, forbidden, proof)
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
			for _, anchor := range []string{tt.qualifier + ".ToLower(", tt.qualifier + ".TrimSpace("} {
				nested := wantResult(t, report, tt.src, analysis.TargetExpression, anchor)
				if got := describeBound(nested); got != boundUnknown {
					t.Errorf("nested %s: bound = %s, want %s\n  reason: %s",
						anchor, got, boundUnknown, nested.Reason)
				}
			}
		})
	}
}

// Each refusal compiles and must leave the modeled operation flag clear.
func TestStringNormalizeDirectReturnRefusesShapes(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "the chain is swapped",
			src:  "package demo\n\nimport st \"strings\"\n\nfunc Clean(s string) string { return st.TrimSpace(st.ToLower(s)) }\n",
		},
		{
			name: "the operand is another variable",
			src:  "package demo\n\nimport st \"strings\"\n\nvar other string\n\nfunc Clean(s string) string { return st.ToLower(st.TrimSpace(other)) }\n",
		},
		{
			name: "the qualifier is not the package",
			src:  "package demo\n\nimport \"strings\"\n\nvar custom struct{ ToLower func(string) string }\n\nfunc Clean(s string) string { return custom.ToLower(strings.TrimSpace(s)) }\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("valid fixture is not well typed: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, "Clean"), "not a supported constant-time")
			normalizeNoLinear(t, report)
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused shape")
			}
			for i, result := range report.Results {
				proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
				if strings.Contains(proof, "suffix") {
					t.Errorf("result %d carries a suffix fact for a shape with no suffix:\n  %s", i, proof)
				}
			}
		})
	}
}
