package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// affixAssumption is the one precondition a modeled affix call carries. It is
// restated here rather than shared with the rules, so a change to the wording
// fails a test.
func affixAssumption(name, kind string) string {
	return "the import of strings was not loaded, so the model assumes strings." + name +
		" has the standard signature of two string arguments and one bool result and takes Θ(1) for the source-fixed " +
		kind + " under the fixed-affix model"
}

// affix wraps declarations in a package clause holding the one import the affix
// rule covers, so a fixture holds only the shapes the case is about.
func affix(declarations ...string) string {
	return "package demo\n\nimport \"strings\"\n\n" + strings.Join(declarations, "\n\n") + "\n"
}

// TestStringAffixWrapperReport covers the whole report of the reference
// wrapper.
//
// Reasoning: the call, the return that hands its result back and the declaration
// each carry conditional Θ(1) and nothing else, and the package-level const and
// import keep their own unknown records. The bound is conditional because the
// import was never loaded, so the assumption names its path, the operation and
// its standard signature over the source-fixed affix. No target carries a
// storage measure or a trip count, and the call carries no type the checker
// established.
func TestStringAffixWrapperReport(t *testing.T) {
	const src = `package demo

import "strings"

const reserved = "gobigo"

func IsMarker(body string) bool { return strings.HasPrefix(body, reserved) }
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
		{kind: analysis.TargetFunction, name: "IsMarker", anchor: "func IsMarker",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "the body performs only supported constant-time operations"},
		{kind: analysis.TargetStatement, anchor: "return ",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "return of supported scalar values"},
		{kind: analysis.TargetExpression, anchor: "strings.HasPrefix(",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "call of the modeled strings.HasPrefix operation"},
	})
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	for _, target := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetFunction, "func IsMarker"},
		{analysis.TargetStatement, "return "},
		{analysis.TargetExpression, "strings.HasPrefix("},
	} {
		result := wantResult(t, report, src, target.kind, target.anchor)
		if got := result.Time.Assumptions; len(got) != 1 || got[0] != affixAssumption("HasPrefix", "prefix") {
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
	call := wantResult(t, report, src, analysis.TargetExpression, "strings.HasPrefix(")
	for _, evidence := range []string{
		"the checker bound the qualifier of this selector to the package this file imports as strings",
		"the selection names HasPrefix",
		"the declaration of IsMarker is one named string parameter and one unnamed bool result",
		"the first argument is the parameter body itself by the checker's own object",
		"the affix is reserved, fixed by the source",
		"the length check rejects shorter inputs before comparing bytes",
	} {
		if !contains(call.Time.Evidence, evidence) {
			t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
		}
	}
}

// TestStringAffixWrapperIsOneConditionalConstant covers the accepted wrapper
// shapes: both operations, over a literal and over a named constant, with the
// import in its default and alias forms.
//
// Reasoning: every fixture is valid Go, so the report must not call it ill
// typed, and each earns the one conditional bound carrying the one modeled
// assumption. The alias of the string names the same type as the predeclared
// one, so a constant declared through it fixes the affix just the same.
func TestStringAffixWrapperIsOneConditionalConstant(t *testing.T) {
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
			src:    affix(`func IsMarker(body string) bool { return strings.HasPrefix(body, "gobigo") }`),
			caller: "IsMarker", callee: "HasPrefix", kind: "prefix",
			anchor: `strings.HasPrefix(body, "gobigo")`, affix: "a string literal",
		},
		{
			name: "prefix over a named constant",
			src: affix(`const reserved = "gobigo"`,
				`func IsMarker(body string) bool { return strings.HasPrefix(body, reserved) }`),
			caller: "IsMarker", callee: "HasPrefix", kind: "prefix",
			anchor: `strings.HasPrefix(body, reserved)`, affix: "reserved",
		},
		{
			name:   "suffix over a string literal",
			src:    affix(`func IsRelease(body string) bool { return strings.HasSuffix(body, ".0") }`),
			caller: "IsRelease", callee: "HasSuffix", kind: "suffix",
			anchor: `strings.HasSuffix(body, ".0")`, affix: "a string literal",
		},
		{
			name: "suffix over a typed string constant",
			src: affix(`const tail string = ".0"`,
				`func IsRelease(body string) bool { return strings.HasSuffix(body, tail) }`),
			caller: "IsRelease", callee: "HasSuffix", kind: "suffix",
			anchor: `strings.HasSuffix(body, tail)`, affix: "tail",
		},
		{
			name:   "imported alias",
			src:    "package demo\n\nimport s \"strings\"\n\nfunc IsMarker(body string) bool { return s.HasPrefix(body, \"gobigo\") }\n",
			caller: "IsMarker", callee: "HasPrefix", kind: "prefix",
			anchor: `s.HasPrefix(body, "gobigo")`, affix: "a string literal",
		},
		{
			name: "affix constant through an alias of string",
			src: affix(`type Badge = string`, `const reserved Badge = "gobigo"`,
				`func IsMarker(body string) bool { return strings.HasPrefix(body, reserved) }`),
			caller: "IsMarker", callee: "HasPrefix", kind: "prefix",
			anchor: `strings.HasPrefix(body, reserved)`, affix: "reserved",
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
				if got := result.Time.Assumptions; len(got) != 1 || got[0] != affixAssumption(tt.callee, tt.kind) {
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
				"the declaration of " + tt.caller + " is one named string parameter and one unnamed bool result",
				"the first argument is the parameter body itself by the checker's own object",
				"the affix is " + tt.affix + ", fixed by the source",
				"the length check rejects shorter inputs before comparing bytes",
			} {
				if !contains(call.Time.Evidence, evidence) {
					t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
				}
			}
		})
	}
}

// TestStringAffixRefusesShapesOutsideTheModel covers what the model refuses.
//
// Reasoning: each fixture is one shape away from the wrapper the model covers,
// and each refusal names itself rather than falling back to a generic reason.
// The valid fixtures are well typed, so their refusal is the model's and not the
// checker's. A missing import hides a type error, so the malformed fixtures are
// kept apart from them: an unloaded import may hide the signature error that
// makes one invalid, and no report claim can be read from those fixtures. Every
// refused call leaves the report saying no modeled operation was classified.
// The malformed affix case is invalid Go on its own terms: the report keeps its
// type error visible while the call still earns no bound.
func TestStringAffixRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		anchor    string
		reason    string
		valid     bool
		malformed bool
	}{
		{
			name:   "an operation outside the model",
			src:    affix(`func Fold(s string) bool { return strings.EqualFold(s, "gobigo") }`),
			anchor: `strings.EqualFold(s, "gobigo")`,
			reason: "call through EqualFold is not resolved to a supported operation",
			valid:  true,
		},
		{
			name:   "a second parameter",
			src:    affix(`func Mark(s, t string) bool { return strings.HasPrefix(s, "gobigo") }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "a named result",
			src:    affix(`func Mark(s string) (ok bool) { return strings.HasPrefix(s, "gobigo") }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "a result spelled as an alias of bool",
			src:    affix(`type Flag = bool`, `func Mark(s string) Flag { return strings.HasPrefix(s, "gobigo") }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name: "a method with a receiver",
			src: affix(`type marker struct{ name string }`,
				`func (m marker) Mark(s string) bool { return strings.HasPrefix(s, "gobigo") }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "a generic declaration",
			src:    affix(`func Mark[T any](s string) bool { return strings.HasPrefix(s, "gobigo") }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "an unnamed parameter",
			src:    affix(`func Mark(string) bool { return strings.HasPrefix("", "gobigo") }`),
			anchor: `strings.HasPrefix("", "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "a blank parameter",
			src:    affix(`func Mark(_ string) bool { return strings.HasPrefix("", "gobigo") }`),
			anchor: `strings.HasPrefix("", "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
			valid:  true,
		},
		{
			name:   "a blank function name",
			src:    affix(`func _(s string) bool { return strings.HasPrefix(s, "gobigo") }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the declaration is named _, so it has no callable binding",
			valid:  true,
		},
		{
			name: "a call inside a function literal",
			src: affix("func Mark(s string) bool {\n" +
				"\tf := func() bool { return strings.HasPrefix(s, \"gobigo\") }\n" +
				"\treturn f()\n" +
				"}"),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the modeled call is inside a function literal",
			valid:  true,
		},
		{
			name:   "a statement after the direct return",
			src:    affix(`func Mark(s string) bool { return strings.HasPrefix(s, "gobigo"); return false }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the body of Mark is not the one direct return",
			valid:  true,
		},
		{
			name:   "a second statement in the body",
			src:    affix(`func Mark(s string) bool { ok := strings.HasPrefix(s, "gobigo"); return ok }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the body of Mark is not the one direct return",
			valid:  true,
		},
		{
			name:   "the call inside a larger expression",
			src:    affix(`func Mark(s string) bool { return strings.HasPrefix(s, "gobigo") && true }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the body of Mark is not the one direct return",
			valid:  true,
		},
		{
			name: "the first argument is another variable",
			src: affix(`var other string`,
				`func Mark(s string) bool { return strings.HasPrefix(other, "gobigo") }`),
			anchor: `strings.HasPrefix(other, "gobigo")`,
			reason: "is not the parameter s of the enclosing declaration",
			valid:  true,
		},
		{
			name:   "the first argument is a conversion",
			src:    affix(`func Mark(s string) bool { return strings.HasPrefix(string(s), "gobigo") }`),
			anchor: `strings.HasPrefix(string(s), "gobigo")`,
			reason: "the first argument of the call to strings.HasPrefix is not a plain variable reference",
			valid:  true,
		},
		{
			name: "the affix is a variable",
			src: affix(`var tail = ".0"`,
				`func Mark(s string) bool { return strings.HasPrefix(s, tail) }`),
			anchor: `strings.HasPrefix(s, tail)`,
			reason: "the second argument of the call to strings.HasPrefix is not a string literal or a checked " +
				"string constant",
			valid: true,
		},
		{
			name:   "the affix is a computation",
			src:    affix(`func Mark(s string) bool { return strings.HasPrefix(s, "go" + "bigo") }`),
			anchor: `strings.HasPrefix(s, "go" + "bigo")`,
			reason: "the second argument of the call to strings.HasPrefix is not a string literal or a checked " +
				"string constant",
			valid: true,
		},
		{
			name:   "the affix is a call",
			src:    affix(`func Mark(s string) bool { return strings.HasPrefix(s, strings.TrimPrefix(s, "go")) }`),
			anchor: `strings.HasPrefix(s, strings.TrimPrefix(s, "go"))`,
			reason: "the second argument of the call to strings.HasPrefix is not a string literal or a checked " +
				"string constant",
			valid: true,
		},
		{
			name: "a parameter of a defined string type",
			src: affix(`type Badge string`,
				`func Mark(t Badge) bool { return strings.HasPrefix(t, "gobigo") }`),
			anchor: `strings.HasPrefix(t, "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
		},
		{
			name:   "a result that is not bool",
			src:    affix(`func Mark(s string) int { return strings.HasPrefix(s, "gobigo") }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
		},
		{
			name: "an affix of a defined string constant",
			src: affix(`type Badge string`, `const reserved Badge = "gobigo"`,
				`func Mark(s string) bool { return strings.HasPrefix(s, reserved) }`),
			anchor: `strings.HasPrefix(s, reserved)`,
			reason: "the second argument of the call to strings.HasPrefix is not a string literal or a checked " +
				"string constant",
		},
		{
			name: "an affix of a malformed string constant",
			src: affix(`const Bad string = 123`,
				`func Mark(s string) bool { return strings.HasPrefix(s, Bad) }`),
			anchor: `strings.HasPrefix(s, Bad)`,
			reason: "the second argument of the call to strings.HasPrefix is not a string literal or a checked " +
				"string constant",
			malformed: true,
		},
		{
			name:   "an affix that is a rune literal",
			src:    affix(`func Mark(s string) bool { return strings.HasPrefix(s, 'g') }`),
			anchor: `strings.HasPrefix(s, 'g')`,
			reason: "the second argument of the call to strings.HasPrefix is not a string literal or a checked " +
				"string constant",
		},
		{
			name: "an affix reached through an import",
			src: "package demo\n\nimport (\n\t\"strings\"\n\t\"example.org/marks\"\n)\n\n" +
				`func Mark(body string) bool { return strings.HasPrefix(body, marks.Marker) }` + "\n",
			anchor: `strings.HasPrefix(body, marks.Marker)`,
			reason: "the second argument of the call to strings.HasPrefix is not a string literal or a checked " +
				"string constant",
		},
		{
			name: "an ellipsis argument",
			src: affix(`var rest []string`,
				`func Mark(s string) bool { return strings.HasPrefix(s, rest...) }`),
			anchor: `strings.HasPrefix(s, rest...)`,
			reason: "called with an ellipsis",
		},
		{
			name:   "no affix argument",
			src:    affix(`func Mark(s string) bool { return strings.HasPrefix(s) }`),
			anchor: `strings.HasPrefix(s)`,
			reason: "called with the wrong number of arguments",
		},
		{
			name:   "an extra argument",
			src:    affix(`func Mark(s string) bool { return strings.HasPrefix(s, "gobigo", "x") }`),
			anchor: `strings.HasPrefix(s, "gobigo", "x")`,
			reason: "called with the wrong number of arguments",
		},
		{
			name: "a declaration the checker reports a problem in",
			src: affix(`func Mark(s string) bool { return strings.HasPrefix(s, "gobigo") }`,
				`var Mark = 1`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the type checker reported a problem in the declaration of Mark",
		},
		{
			name:   "the qualifier shadowed by a parameter",
			src:    affix(`func Mark(strings string) bool { return strings.HasPrefix(strings, "gobigo") }`),
			anchor: `strings.HasPrefix(strings, "gobigo")`,
			reason: "call through HasPrefix is not resolved to a supported operation",
		},
		{
			name: "the parameter names a shadowed predeclared string",
			src: affix(`type string int`,
				`func Mark(s string) bool { return strings.HasPrefix(s, "gobigo") }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
		},
		{
			name: "the result names a shadowed predeclared bool",
			src: affix(`type bool int`,
				`func Mark(s string) bool { return strings.HasPrefix(s, "gobigo") }`),
			anchor: `strings.HasPrefix(s, "gobigo")`,
			reason: "the declaration of Mark is not the modeled signature",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if tt.valid && report.IllTyped {
				t.Fatalf("valid fixture is not well typed: %v", report.TypeErrors)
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

// TestStringAffixRefusesImportFormsOutsideTheRule covers the import forms the
// rule refuses.
//
// Reasoning: a blank import declares no qualifier, a dot import puts the members
// in the file's own scope, a repeated path leaves the qualifier more than one
// binding to resolve against, and a conflicting qualifier can still resolve to
// the first import in go/types. Each of these reports no modeled operation and
// keeps the import as a limitation with no exception stated.
func TestStringAffixRefusesImportFormsOutsideTheRule(t *testing.T) {
	marker := `func Mark(body string) bool { return strings.HasPrefix(body, reserved) }`
	aliased := `func Mark(body string) bool { return s.HasPrefix(body, reserved) }`
	file := func(specs []string, declaration string) string {
		return "package demo\n\nimport (\n\t" + strings.Join(specs, "\n\t") +
			"\n)\n\nconst reserved = \"gobigo\"\n\n" + declaration + "\n"
	}
	tests := []struct {
		name   string
		src    string
		anchor string
	}{
		{
			name:   "dot import beside a usable alias",
			src:    file([]string{`. "strings"`, `s "strings"`}, aliased),
			anchor: `s.HasPrefix(body, reserved)`,
		},
		{
			name:   "blank import beside a usable alias",
			src:    file([]string{`_ "strings"`, `s "strings"`}, aliased),
			anchor: `s.HasPrefix(body, reserved)`,
		},
		{
			name:   "duplicate strings import",
			src:    file([]string{`"strings"`, `"strings"`}, marker),
			anchor: `strings.HasPrefix(body, reserved)`,
		},
		{
			name:   "an alias bound to the strings qualifier",
			src:    file([]string{`"strings"`, `strings "example.org/marks"`}, marker),
			anchor: `strings.HasPrefix(body, reserved)`,
		},
		{
			name:   "the alias before the strings import",
			src:    file([]string{`strings "example.org/marks"`, `"strings"`}, marker),
			anchor: `strings.HasPrefix(body, reserved)`,
		},
		{
			name:   "one alias for two paths",
			src:    file([]string{`s "strings"`, `s "example.org/marks"`}, aliased),
			anchor: `s.HasPrefix(body, reserved)`,
		},
		{
			name:   "the same implicit qualifier",
			src:    file([]string{`"strings"`, `"example.org/strings"`}, marker),
			anchor: `strings.HasPrefix(body, reserved)`,
		},
		{
			name: "a qualifier of another package",
			src: file([]string{`"strings"`, `other "example.org/other"`},
				`func Mark(body string) bool { return other.Prefix(body, reserved) }`),
			anchor: `other.Prefix(body, reserved)`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			call := findResult(t, report, tt.src, analysis.TargetExpression, tt.anchor)
			if call == nil {
				t.Fatalf("the report holds no expression result at %q", tt.anchor)
			}
			wantUnknown(t, *call, "not resolved to a supported operation")
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused import")
			}
			if !hasLimitation(report, "imports were not loaded") {
				t.Errorf("the report does not keep the import visible: %v", report.Limitations)
			}
			if strings.Contains(strings.Join(report.Limitations, "\n"), "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims an exception for a refused import: %v", report.Limitations)
			}
		})
	}
}

// TestStringAffixCompetingSelectors covers a same-named method beside the
// package operation.
//
// Reasoning: the qualifier's binding decides the model, not the selection's
// name. A parameter named like the package holds a method call of its own, and
// only the package-qualified call over the declaration's own parameter earns the
// conditional bound.
func TestStringAffixCompetingSelectors(t *testing.T) {
	const src = `package demo

import "strings"

type marker struct{ name string }

func (m marker) HasPrefix(p string) bool { return m.name == p }

func Mark(strings marker) bool { return strings.HasPrefix("x") }

func Guard(s string) bool { return strings.HasPrefix(s, "gobigo") }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	competing := wantResult(t, report, src, analysis.TargetExpression, `strings.HasPrefix("x")`)
	wantUnknown(t, competing, "call through HasPrefix is not resolved to a supported operation")
	competingDeclaration := declarationOf(t, report, "Mark")
	wantUnknown(t, competingDeclaration, "not a supported constant-time function")
	modeled := wantResult(t, report, src, analysis.TargetExpression, `strings.HasPrefix(s, "gobigo")`)
	if got := describeBound(modeled); got != conditionalBound {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, conditionalBound, modeled.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
}

// TestStringAffixConstantFromASiblingFile covers the affix constant declared in
// another file of the same package, in both file orders.
//
// Reasoning: the selection is checked together, so the wrapper resolves the
// constant through the package scope whatever the order. The bound stays
// conditional on the wrapper file's own unambiguous import of the package, and
// only the wrapper's report claims a modeled operation. Both files are valid
// Go, so neither report may mark its own file ill typed.
func TestStringAffixConstantFromASiblingFile(t *testing.T) {
	const wrapperCode = "import \"strings\"\n\nfunc IsMarker(body string) bool { return strings.HasPrefix(body, reserved) }"
	wrapper := packageInput("affix.go", wrapperCode)
	sibling := packageInput("const.go", `const reserved = "gobigo"`)
	wrapperSrc := "package p\n" + wrapperCode + "\n"
	for _, order := range []struct {
		name         string
		files        []source.Snapshot
		wrapperIndex int
	}{
		{"sibling first", []source.Snapshot{sibling, wrapper}, 1},
		{"wrapper first", []source.Snapshot{wrapper, sibling}, 0},
	} {
		t.Run(order.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(order.files)
			reports := packageReports(t, files, set)
			wrapperReport := reports[order.wrapperIndex]
			siblingReport := reports[1-order.wrapperIndex]
			if wrapperReport.IllTyped {
				t.Fatalf("invalid wrapper fixture: %v", wrapperReport.TypeErrors)
			}
			if siblingReport.IllTyped {
				t.Fatalf("invalid sibling fixture: %v", siblingReport.TypeErrors)
			}
			call := wantResult(t, wrapperReport, wrapperSrc, analysis.TargetExpression, "strings.HasPrefix(")
			if got := describeBound(call); got != conditionalBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, call.Reason)
			}
			if got := call.Time.Assumptions; len(got) != 1 || got[0] != affixAssumption("HasPrefix", "prefix") {
				t.Errorf("assumptions = %q, want the one modeled assumption", got)
			}
			declaration := declarationOf(t, wrapperReport, "IsMarker")
			if got := describeBound(declaration); got != conditionalBound {
				t.Errorf("bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
			}
			if !wrapperReport.ModeledOperation {
				t.Error("the wrapper report does not say a modeled operation was classified")
			}
			if siblingReport.ModeledOperation {
				t.Error("the sibling report claims a modeled operation it never proved")
			}
		})
	}
}
