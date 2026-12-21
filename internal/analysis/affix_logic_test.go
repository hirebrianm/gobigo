package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// wantAssumptions asserts one result's listed preconditions, in order.
func wantAssumptions(t *testing.T, label string, result analysis.Result, want ...string) {
	t.Helper()
	got := result.Time.Assumptions
	if len(got) != len(want) {
		t.Errorf("%s assumptions = %q, want %q", label, got, want)
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s assumptions = %q, want %q", label, got, want)
			return
		}
	}
}

// wantLogicTargets asserts the two targets the tree rule bounds: the
// declaration and its one return, each the one conditional bound carrying the
// listed assumptions and nothing else. The leaves keep their own records, so
// only one leaf is checked here, and it stays unknown.
func wantLogicTargets(t *testing.T, report analysis.Report, src, caller, leaf string, want []string) {
	t.Helper()
	declaration := declarationOf(t, report, caller)
	returning := wantResult(t, report, src, analysis.TargetStatement, "return ")
	for _, target := range []struct {
		label  string
		result analysis.Result
	}{
		{"func " + caller, declaration},
		{"return", returning},
	} {
		if got := describeBound(target.result); got != conditionalBound {
			t.Fatalf("%s bound = %s, want %s\n  reason: %s", target.label, got, conditionalBound,
				target.result.Reason)
		}
		wantAssumptions(t, target.label, target.result, want...)
		if target.result.Space != nil {
			t.Errorf("%s reports a storage measure the model does not prove", target.label)
		}
		if target.result.Trips != nil {
			t.Errorf("%s reports a trip count the model does not prove", target.label)
		}
	}
	wantUnknown(t, wantResult(t, report, src, analysis.TargetExpression, leaf), "not the one direct return")
}

// TestStringAffixLogicReport covers the whole report of the GoBigO shape: the
// declaration and the return take the one conditional bound, the two leaf
// calls and the operator keep their ordinary unknown records, and the import
// keeps its own.
//
// Reasoning: the tree rule bounds the declaration and the return together and
// claims nothing for the subexpressions, as in normalization. The bound is
// conditional because the import was never loaded, so the one assumption names
// the operation and its standard signature over the source-fixed affix. No
// target carries a storage measure or a trip count.
func TestStringAffixLogicReport(t *testing.T) {
	const src = `package demo

import "strings"

func isExcludedName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkResults(t, report, src, []want{
		{kind: analysis.TargetStatement, anchor: "import ",
			bound: boundUnknown, reason: "import declaration"},
		{kind: analysis.TargetFunction, name: "isExcludedName", anchor: "func isExcludedName",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "source-fixed tree of modeled strings affix tests"},
		{kind: analysis.TargetStatement, anchor: "return ",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "source-fixed tree of modeled strings affix tests"},
		{kind: analysis.TargetExpression, anchor: `strings.HasPrefix(name, ".")`,
			bound: boundUnknown, reason: "binary operation is not a supported constant-time operation"},
		{kind: analysis.TargetExpression, anchor: `strings.HasPrefix(name, ".")`,
			bound: boundUnknown, reason: "the body of isExcludedName is not the one direct return"},
		{kind: analysis.TargetExpression, anchor: `strings.HasPrefix(name, "_")`,
			bound: boundUnknown, reason: "the body of isExcludedName is not the one direct return"},
	})
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	declaration := declarationOf(t, report, "isExcludedName")
	for _, evidence := range []string{
		"the entire body is this one direct return and performs no other work",
		"the declaration of isExcludedName is one named string parameter and one unnamed bool result",
		"every leaf of the tree is one modeled test over the parameter name itself by the checker's own object",
		"&& and || short-circuit",
		"the source fixes the whole tree, so one or more tests run bounded by the source",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	returning := wantResult(t, report, src, analysis.TargetStatement, "return ")
	for _, evidence := range []string{
		"the return hands back the bool one source-fixed tree of modeled strings affix tests computes",
		"every leaf of the tree is one modeled test over the parameter name itself",
		"&& and || short-circuit",
	} {
		if !contains(returning.Time.Evidence, evidence) {
			t.Errorf("the return's evidence does not state %q: %q", evidence, returning.Time.Evidence)
		}
	}
}

// TestStringAffixLogicAcceptsTrees covers the accepted trees: the GoBigO
// shape, a mixed tree behind an import alias with parentheses and an
// alias-typed constant, and a nested tree whose assumptions follow source
// order.
//
// Reasoning: every fixture is valid Go, so the report must not call it ill
// typed. The declaration and the return each earn the one conditional bound
// with one assumption per distinct operation in first-appearance order, the
// report says a modeled operation was classified, and the leaves keep their
// own unknown records.
func TestStringAffixLogicAcceptsTrees(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		caller string
		leaf   string
		want   []string
	}{
		{
			name:   "the GoBigO shape",
			src:    affix(`func isExcludedName(name string) bool { return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") }`),
			caller: "isExcludedName",
			leaf:   `strings.HasPrefix(name, "_")`,
			want:   []string{affixAssumption("HasPrefix", "prefix")},
		},
		{
			name: "a mixed tree behind an import alias",
			src: "package demo\n\nimport s \"strings\"\n\ntype Badge = string\n\n" +
				"const reserved Badge = \"gobigo\"\n\n" +
				"func isReserved(name string) bool { return (s.HasPrefix(name, reserved) || s.HasSuffix(name, \".0\")) && s.HasPrefix(name, \"_\") }\n",
			caller: "isReserved",
			leaf:   `s.HasSuffix(name, ".0")`,
			want: []string{
				affixAssumption("HasPrefix", "prefix"),
				affixAssumption("HasSuffix", "suffix"),
			},
		},
		{
			name:   "a nested tree in source order",
			src:    affix(`func isQuiet(name string) bool { return (strings.HasPrefix(name, ".") || strings.HasSuffix(name, "_")) && strings.HasSuffix(name, ".log") }`),
			caller: "isQuiet",
			leaf:   `strings.HasSuffix(name, ".log")`,
			want: []string{
				affixAssumption("HasPrefix", "prefix"),
				affixAssumption("HasSuffix", "suffix"),
			},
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
			wantLogicTargets(t, report, tt.src, tt.caller, tt.leaf, tt.want)
		})
	}
}

// TestStringAffixLogicRefusesTreesOutsideTheModel covers what the tree rule
// refuses: a variable affix on either side, an operand that is not the
// declaration's own parameter, a lookalike operation, an unrelated call and an
// operand outside the modeled leaves.
//
// Reasoning: each fixture is one shape away from the accepted tree, and the
// rule bounds the declaration and the return only after the whole tree
// matches, so both keep the ordinary unknown. Every fixture is valid Go, so
// the refusal is the model's and not the checker's, and no report claims a
// modeled operation was classified.
func TestStringAffixLogicRefusesTreesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		caller string
	}{
		{
			name: "a variable affix on the left",
			src: affix(`var tail = ".0"`,
				`func Mark(name string) bool { return strings.HasPrefix(name, tail) || strings.HasSuffix(name, "_") }`),
			caller: "Mark",
		},
		{
			name: "a variable affix on the right",
			src: affix(`var tail = ".0"`,
				`func Mark(name string) bool { return strings.HasPrefix(name, ".") || strings.HasSuffix(name, tail) }`),
			caller: "Mark",
		},
		{
			name: "a wrong operand",
			src: affix(`var other string`,
				`func Mark(name string) bool { return strings.HasPrefix(other, ".") || strings.HasSuffix(name, "_") }`),
			caller: "Mark",
		},
		{
			name:   "a lookalike operation",
			src:    affix(`func Mark(name string) bool { return strings.EqualFold(name, ".") || strings.HasPrefix(name, "_") }`),
			caller: "Mark",
		},
		{
			name: "an unrelated call",
			src: affix(`func Mark(name string) bool { return isDot(name) || strings.HasPrefix(name, "_") }`,
				`func isDot(name string) bool { return name == "." }`),
			caller: "Mark",
		},
		{
			name:   "an operand outside the model",
			src:    affix(`func Mark(name string) bool { return strings.HasPrefix(name, ".") || true }`),
			caller: "Mark",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("valid fixture is not well typed: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, tt.caller), "is not a supported constant-time function")
			returning := wantResult(t, report, tt.src, analysis.TargetStatement, "return ")
			wantUnknown(t, returning, "return is not a supported constant-time operation")
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused tree")
			}
			if !hasLimitation(report, "imports were not loaded") {
				t.Errorf("the report does not keep the import visible: %v", report.Limitations)
			}
			if strings.Contains(strings.Join(report.Limitations, "\n"), "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused tree: %v", report.Limitations)
			}
		})
	}
}

// TestStringAffixSwitchFallback covers the bool switch whose one fallback is a
// fixed affix expression: the compiled shape with a trailing tree, a default
// clause holding one suffix test behind an import alias, and two refusals — a
// variable affix and an ordinary clause that does not return a constant — each
// valid Go.
//
// Reasoning: the fallback runs only when no label matched, so an accepted
// declaration alone takes the one conditional bound with one assumption per
// distinct operation, and the report says a modeled operation was classified.
// A refusal keeps the ordinary unknown and claims no modeled operation, so
// nothing leaks from a shape the model does not bound. The switch, the fallback
// return and the calls keep their own records.
func TestStringAffixSwitchFallback(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		caller string
		want   []string // the fallback's assumptions; nil means the declaration is refused
	}{
		{
			name: "the compiled trailing tree",
			src: affix(`func isExcludedDir(name string) bool {
	switch name {
	case "vendor", "testdata":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}`),
			caller: "isExcludedDir",
			want:   []string{affixAssumption("HasPrefix", "prefix")},
		},
		{
			name: "a default clause with one suffix test behind an alias",
			src: "package demo\n\nimport s \"strings\"\n\n" +
				"func isTemp(name string) bool {\n" +
				"	switch name {\n" +
				"	case \"ready\":\n" +
				"		return true\n" +
				"	default:\n" +
				"		return s.HasSuffix(name, \".tmp\")\n" +
				"	}\n" +
				"}\n",
			caller: "isTemp",
			want:   []string{affixAssumption("HasSuffix", "suffix")},
		},
		{
			name: "a variable affix in the fallback",
			src: affix(`var hidden = ".git"`,
				`func isHidden(name string) bool {
	switch name {
	case "vendor":
		return true
	}
	return strings.HasPrefix(name, hidden)
}`),
			caller: "isHidden",
		},
		{
			name: "an ordinary clause that is not a constant",
			src: affix(`func isDot(name string) bool {
	switch name {
	case "vendor":
		return strings.HasPrefix(name, ".")
	default:
		return false
	}
}`),
			caller: "isDot",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("valid fixture is not well typed: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, tt.caller)
			if tt.want == nil {
				wantUnknown(t, declaration, "is not a supported constant-time function")
				if report.ModeledOperation {
					t.Error("the report says a modeled operation was classified for a refused fallback")
				}
				return
			}
			if !report.ModeledOperation {
				t.Error("the report does not say a modeled operation was classified")
			}
			if got := describeBound(declaration); got != conditionalBound {
				t.Fatalf("func %s bound = %s, want %s\n  reason: %s", tt.caller, got, conditionalBound,
					declaration.Reason)
			}
			wantAssumptions(t, "func "+tt.caller, declaration, tt.want...)
			if declaration.Space != nil {
				t.Errorf("%s reports a storage measure the model does not prove", tt.caller)
			}
			if declaration.Trips != nil {
				t.Errorf("%s reports a trip count the model does not prove", tt.caller)
			}
		})
	}
}
