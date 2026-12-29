package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The preconditions the scalar formatting proof carries are restated here rather
// than shared with the rules, so a change to any wording fails a test.
const (
	strconvMaterializeAssumption = "the call completes successfully and materializes its result, " +
		"so the bound covers a successful materialization and no failure path"
	strconvReceiverAssumption = "the receiver is not nil, so reading through it completes; no check in " +
		"one file establishes that for every caller"
	strconvStringShadowAssumption = "no unchecked source shadows the predeclared type string"
)

// strconvSignatureAssumption restates the one precondition the unloaded standard
// signature forces, for one member, its value type and whether it takes a base.
func strconvSignatureAssumption(member, value string, base bool) string {
	arguments := "one " + value + " argument"
	if base {
		arguments += " and one int base argument"
	}
	return "the import of strconv was not loaded, so the model assumes the standard strconv." + member +
		" signature of " + arguments + " and one predeclared string result, and fixed Θ(1) work per call over " +
		"the text one value of that type holds"
}

// strconvValueShadowAssumption restates the shadow precondition one spelled
// predeclared value type carries.
func strconvValueShadowAssumption(value string) string {
	return "no unchecked source shadows the predeclared type " + value
}

// strconvFile wraps declarations in the one file shape the rule sees: a package
// clause and one strconv import.
func strconvFile(declarations ...string) string {
	return "package demo\n\nimport \"strconv\"\n\n" + strings.Join(declarations, "\n\n") + "\n"
}

// strconvMethodCase is the accepted method form the three-scope test reads.
const strconvMethodCase = `package demo

import "strconv"

type int8Value int8

func (i *int8Value) String() string { return strconv.FormatInt(int64(*i), 10) }
`

// TestStrconvFormatIsOneConditionalConstant covers the accepted method form in
// all three scopes the rule records: the declaration, its sole return and the
// call. Each reports an independent conditional Θ(1) carrying the stated
// preconditions in order, no result claims space or any other foreign fact, and
// no reason, evidence slice or assumption slice is shared between the three
// targets. The bound is conditional and never established, which is the state
// the constant-time budget reads as inconclusive rather than as a pass. The
// report says the modeled call earned a conditional bound.
func TestStrconvFormatIsOneConditionalConstant(t *testing.T) {
	src := strconvMethodCase
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The fixture's typing is the compiler's own: with the real strconv loaded the
	// whole file type-checks cleanly, so the bound below is the rule's and not a
	// diagnostic's.
	checkFixtureClean(t, src)
	want := []string{
		strconvSignatureAssumption("FormatInt", "int64", true),
		strconvMaterializeAssumption,
		strconvReceiverAssumption,
		strconvValueShadowAssumption("int64"),
		strconvStringShadowAssumption,
	}
	parts := []struct {
		kind    analysis.TargetKind
		anchor  string
		phrases []string
	}{
		{analysis.TargetFunction, "func (i *int8Value) String()", []string{
			"one non-generic method with no parameters",
			"one named pointer receiver to a local defined fixed-width integer",
			"the package this file imports as strconv",
			"one of the four strconv members the rules model",
			"the dereferenced receiver by the checker's own object",
			"converted to the predeclared int64",
			"the plain decimal literal 10",
			"at most 20 characters",
			"even at its most negative value",
			"bounded work per character of that text and one fixed setup",
		}},
		{analysis.TargetStatement, "return strconv.FormatInt(", []string{
			"the entire body is this one return and performs no other work",
			"the one direct strconv.FormatInt call the model admits",
			"copies only its fixed-size descriptor",
		}},
		{analysis.TargetExpression, "strconv.FormatInt(", []string{
			"the package this file imports as strconv",
			"one of the four strconv members the rules model",
			"the dereferenced receiver by the checker's own object",
			"converted to the predeclared int64",
			"the plain decimal literal 10",
			"at most 20 characters",
			"even at its most negative value",
			"bounded work per character of that text and one fixed setup",
			"the call belongs to the declaration of String",
		}},
	}
	reasons := map[string]bool{}
	evidence := map[*string]bool{}
	assumptions := map[*string]bool{}
	for _, part := range parts {
		result := wantResult(t, report, src, part.kind, part.anchor)
		if got := describeBound(result); got != conditionalBound {
			t.Fatalf("%s at %q: bound = %s, want %s\n  reason: %s",
				part.kind, part.anchor, got, conditionalBound, result.Reason)
		}
		bound := result.Time
		if bound.Growth != analysis.GrowthConstant || bound.Expression != "1" ||
			bound.Certainty != analysis.CertaintyConditional ||
			carriesAForeignFact(result) || result.Reason == "" {
			t.Errorf("%s at %q: unexpected bound %s\n  reason: %s",
				part.kind, part.anchor, describeBound(result), result.Reason)
		}
		if len(bound.Assumptions) != len(want) {
			t.Fatalf("%s at %q: assumptions = %q, want %q", part.kind, part.anchor, bound.Assumptions, want)
		}
		for index := range want {
			if bound.Assumptions[index] != want[index] {
				t.Errorf("%s at %q: assumption %d = %q, want %q",
					part.kind, part.anchor, index, bound.Assumptions[index], want[index])
			}
		}
		text := strings.Join(bound.Evidence, " ")
		for _, phrase := range part.phrases {
			if !strings.Contains(text, phrase) {
				t.Errorf("%s at %q: missing evidence %q in %q", part.kind, part.anchor, phrase, text)
			}
		}
		if strings.Contains(text, "allocat") || strings.Contains(text, "space") {
			t.Errorf("%s at %q: the proof claims allocation or space: %q", part.kind, part.anchor, text)
		}
		if reasons[result.Reason] || evidence[&bound.Evidence[0]] || assumptions[&bound.Assumptions[0]] {
			t.Errorf("%s at %q: proof data shared between targets", part.kind, part.anchor)
		}
		reasons[result.Reason] = true
		evidence[&bound.Evidence[0]] = true
		assumptions[&bound.Assumptions[0]] = true
	}
	// Each reason states its own target's share of the proof.
	if got := declarationOf(t, report, "String").Reason; !strings.Contains(got, "formats the scalar its receiver holds") {
		t.Errorf("declaration reason %q does not state the formatting", got)
	}
	if got := wantResult(t, report, src, analysis.TargetStatement, "return strconv.FormatInt(").Reason; !strings.Contains(got, "hands back the one string the call built") {
		t.Errorf("return reason %q does not state the return", got)
	}
	if got := wantResult(t, report, src, analysis.TargetExpression, "strconv.FormatInt(").Reason; !strings.Contains(got, "call of the modeled strconv.FormatInt operation") {
		t.Errorf("call reason %q does not state the call", got)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the report does not narrow the import limitation: %v", report.Limitations)
	}
}

// TestStrconvFormatAcceptsBothForms covers every admitted shape: the four
// members over a free function and over a pointer receiver, each with one
// unnamed predeclared string result and one direct return. The free function
// states the shadow of the predeclared type its parameter spells, the method
// states the non-nil receiver, and both state the shadow of the predeclared
// value type the source spells, through the parameter or the conversion.
func TestStrconvFormatAcceptsBothForms(t *testing.T) {
	tests := []struct {
		name         string
		declared     string
		declarations []string
		member       string
		value        string
		base         bool
		method       bool
	}{
		{"free function over an int64", "format",
			[]string{`func format(i int64) string { return strconv.FormatInt(i, 10) }`},
			"FormatInt", "int64", true, false},
		{"free function over a uint64", "format",
			[]string{`func format(u uint64) string { return strconv.FormatUint(u, 10) }`},
			"FormatUint", "uint64", true, false},
		{"free function over an int", "itoa",
			[]string{`func itoa(i int) string { return strconv.Itoa(i) }`},
			"Itoa", "int", false, false},
		{"free function over a bool", "format",
			[]string{`func format(b bool) string { return strconv.FormatBool(b) }`},
			"FormatBool", "bool", false, false},
		{"method over a defined int8", "String", []string{"type int8Value int8",
			`func (i *int8Value) String() string { return strconv.FormatInt(int64(*i), 10) }`},
			"FormatInt", "int64", true, true},
		{"method over a defined uint16", "String", []string{"type uint16Value uint16",
			`func (u *uint16Value) String() string { return strconv.FormatUint(uint64(*u), 10) }`},
			"FormatUint", "uint64", true, true},
		{"method over a defined int", "String", []string{"type countValue int",
			`func (i *countValue) String() string { return strconv.Itoa(int(*i)) }`},
			"Itoa", "int", false, true},
		{"method over a defined bool", "String", []string{"type boolValue bool",
			`func (b *boolValue) String() string { return strconv.FormatBool(bool(*b)) }`},
			"FormatBool", "bool", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := strconvFile(tt.declarations...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			checkFixtureClean(t, src)
			want := []string{strconvSignatureAssumption(tt.member, tt.value, tt.base), strconvMaterializeAssumption}
			if tt.method {
				want = append(want, strconvReceiverAssumption)
			}
			want = append(want, strconvValueShadowAssumption(tt.value), strconvStringShadowAssumption)
			result := declarationOf(t, report, tt.declared)
			if got := describeBound(result); got != conditionalBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
			}
			if len(result.Time.Assumptions) != len(want) {
				t.Fatalf("assumptions = %q, want %q", result.Time.Assumptions, want)
			}
			for index := range want {
				if result.Time.Assumptions[index] != want[index] {
					t.Errorf("assumption %d = %q, want %q", index, result.Time.Assumptions[index], want[index])
				}
			}
			if !report.ModeledOperation {
				t.Error("the report does not say an imported call earned a conditional bound")
			}
		})
	}
}

// TestStrconvFormatAcceptsAnImportAlias covers the qualifier bound through an
// explicit import name: the model reads the checker's package binding, not the
// spelling, so an alias is accepted like the plain import.
func TestStrconvFormatAcceptsAnImportAlias(t *testing.T) {
	src := "package demo\n\nimport s \"strconv\"\n\ntype countValue int\n\n" +
		"func (i *countValue) String() string { return s.Itoa(int(*i)) }\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	result := declarationOf(t, report, "String")
	if got := describeBound(result); got != conditionalBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
}

// TestStrconvFormatReadsTheConversionTarget pins the conversion identity the
// method form rests on. The member's own predeclared type spelled in the source
// earns the bound; an alias of that same type, which is equally assignable and
// type-checks just as well, does not, because the model reads the checker's own
// object for the spelling and an alias names no predeclared type of its own.
func TestStrconvFormatReadsTheConversionTarget(t *testing.T) {
	for _, tt := range []struct {
		name        string
		preamble    []string
		declaration string
		supported   bool
	}{
		{"the predeclared spelling", []string{"type int8Value int8"},
			`func (i *int8Value) String() string { return strconv.FormatInt(int64(*i), 10) }`, true},
		{"an alias of the same type", []string{"type int8Value int8", "type wide = int64"},
			`func (i *int8Value) String() string { return strconv.FormatInt(wide(*i), 10) }`, false},
		{"a redundant conversion of the parameter", nil,
			`func itoa(i int) string { return strconv.Itoa(int(i)) }`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := strconvFile(append(tt.preamble, tt.declaration)...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			checkFixtureClean(t, src)
			name := "String"
			if strings.HasPrefix(tt.declaration, "func itoa") {
				name = "itoa"
			}
			result := declarationOf(t, report, name)
			if got := result.Time.Supported(); got != tt.supported {
				t.Errorf("supported = %t, want %t\n  reason: %s", got, tt.supported, result.Reason)
			}
			if !tt.supported && report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for a refused shape")
			}
		})
	}
}

// TestStrconvFormatRefusesAmbiguousImport keeps the import gate visible: a file
// that imports the path twice gives the qualifier no single binding, so neither
// wrapper earns a bound even though both calls are well formed.
func TestStrconvFormatRefusesAmbiguousImport(t *testing.T) {
	const src = `package demo

import (
	"strconv"
	s "strconv"
)

func itoa(i int) string { return strconv.Itoa(i) }
func other(i int) string { return s.Itoa(i) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, src)
	for _, name := range []string{"itoa", "other"} {
		if result := declarationOf(t, report, name); result.Time.Supported() {
			t.Errorf("%s claimed %s, want unknown\n  reason: %s", name, describeBound(result), result.Reason)
		}
	}
	if report.ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for an ambiguous import")
	}
}

// strconvRefusals holds the well-typed near misses the rule refuses: a value
// receiver, an alias receiver, a receiver over a struct, a method with a
// parameter, extra work, a named result, two results, a result the source does
// not spell as the predeclared string, a foreign operand, a wrong radix, a
// named-constant radix, an unmodeled member, a base handed in as a parameter, a
// parameter of the wrong predeclared type, an operand that is an expression and
// a generic declaration. Every fixture type-checks and every call is one go vet
// admits, so each refusal is the rule's own and not a type error's or a vet
// complaint.
const strconvRefusals = `package demo

import "strconv"

type int8Value int8
type Alias = int8Value
type label = string
type Box struct{ count int8 }

const radix = 10

var fallback int64

func (v int8Value) Value() string         { return strconv.FormatInt(int64(v), 10) }
func (a *Alias) Text() string             { return strconv.FormatInt(int64(*a), 10) }
func (b *Box) Count() string              { return strconv.FormatInt(int64(b.count), 10) }
func (i *int8Value) Render(j int8) string { return strconv.FormatInt(int64(*i), 10) }
func (i *int8Value) Extra() string        { text := strconv.FormatInt(int64(*i), 10); return text }
func (i *int8Value) Named() (out string)  { return strconv.FormatInt(int64(*i), 10) }
func (i *int8Value) Two() (string, error) { return strconv.FormatInt(int64(*i), 10), nil }
func (i *int8Value) Padded() string       { return strconv.FormatInt(int64(*i), 10) + "!" }
func (i *int8Value) Label() label         { return strconv.FormatInt(int64(*i), 10) }
func (i *int8Value) Foreign() string      { return strconv.FormatInt(int64(fallback), 10) }
func (i *int8Value) Hexadecimal() string  { return strconv.FormatInt(int64(*i), 16) }
func (i *int8Value) Constant() string     { return strconv.FormatInt(int64(*i), radix) }
func (i *int8Value) Float() string        { return strconv.FormatFloat(float64(*i), 'g', -1, 64) }
func WithBase(i int64, base int) string   { return strconv.FormatInt(i, base) }
func Eight(i int64) string                { return strconv.FormatInt(i, 8) }
func Narrow(i int32) string               { return strconv.Itoa(int(i)) }
func Other(i int) string                  { return strconv.Itoa(int(fallback)) }
func Negated(b bool) string               { return strconv.FormatBool(!b) }
func Generic[T int64](i T) string         { return strconv.FormatInt(int64(i), 10) }
`

// TestStrconvFormatRefusals covers the well-typed boundaries the rule refuses.
// Each named declaration keeps its unknown cost, no result anywhere in the
// fixture carries a strconv proof, and the report never says an imported call
// earned a conditional bound.
func TestStrconvFormatRefusals(t *testing.T) {
	report, _ := analyzeSource(t, strconvRefusals)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The fixture's typing is the compiler's own, so every refusal below is the
	// rule's own rather than a diagnostic's.
	checkFixtureClean(t, strconvRefusals)
	for _, name := range []string{"Value", "Text", "Count", "Render", "Extra", "Named", "Two", "Padded",
		"Label", "Foreign", "Hexadecimal", "Constant", "Float", "WithBase", "Eight", "Narrow", "Other",
		"Negated", "Generic"} {
		result := declarationOf(t, report, name)
		if result.Time.Supported() {
			t.Errorf("%s claimed %s, want unknown\n  reason: %s", name, describeBound(result), result.Reason)
		}
	}
	for _, result := range report.Results {
		for _, assumption := range result.Time.Assumptions {
			if strings.HasPrefix(assumption, "the import of strconv was not loaded") {
				t.Errorf("unexpected strconv proof at line %d", result.Target.Range.Start.Line)
			}
		}
	}
	if report.ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for a refused shape")
	}
	if !hasLimitation(report, "imports were not loaded") {
		t.Errorf("the report does not keep the import visible: %v", report.Limitations)
	}
	if hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the limitation claims an exception for a refused shape: %v", report.Limitations)
	}
}

// TestStrconvFormatShadow keeps the shadowed near miss isolated: a package-level
// alias of the predeclared string leaves the fixture well typed, but the rule
// reads the checker's own object for the result spelling and refuses the alias.
func TestStrconvFormatShadow(t *testing.T) {
	for _, declaration := range []string{
		"func itoa(i int) string { return strconv.Itoa(i) }",
		"func (i *int8Value) String() string { return strconv.Itoa(int(*i)) }",
	} {
		t.Run(declaration, func(t *testing.T) {
			src := strconvFile("type string = interface{}", "type int8Value int8", declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			// The shadowed spelling is valid Go; the compiler says so with the real
			// strconv loaded, which is what the rule's refusal below rests on.
			checkFixtureClean(t, src)
			name := "itoa"
			if strings.Contains(declaration, "int8Value") {
				name = "String"
			}
			if result := declarationOf(t, report, name); result.Time.Supported() {
				t.Errorf("claimed a bound for a shadowed result spelling:\n%s", dumpResults(report))
			}
			if report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for a shadowed spelling")
			}
		})
	}
}

// TestStrconvFormatRefusesIllTyped isolates the malformed input: an undeclared
// operand and a receiver whose type declaration the checker could not resolve.
// In both cases the checker reports a problem and the declaration keeps its
// unknown cost even though the wrapper shape alone looks supported.
func TestStrconvFormatRefusesIllTyped(t *testing.T) {
	for _, tt := range []struct {
		name        string
		preamble    []string
		declaration string
		anchor      string
	}{
		{"itoa", nil, "func itoa(i int) string { return strconv.Itoa(missing) }", "missing"},
		{"String", []string{"type int8Value int8"},
			"func (i *int8Value) String() string { return strconv.FormatInt(int64(*missing), 10) }", "missing"},
		{"String", []string{"type brokenValue NoSuchType"},
			"func (i *brokenValue) String() string { return strconv.FormatInt(int64(*i), 10) }", "NoSuchType"},
	} {
		t.Run(tt.name+tt.anchor, func(t *testing.T) {
			src := strconvFile(append(tt.preamble, tt.declaration)...)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("expected a type error, got none:\n%s", dumpResults(report))
			}
			if result := declarationOf(t, report, tt.name); result.Time.Supported() {
				t.Errorf("claimed a bound for an ill-typed declaration:\n%s", dumpResults(report))
			}
			if report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for an ill-typed declaration")
			}
			// The analyzer's own report is silent about the checker's prose; pin
			// the one real diagnostic: at the unique anchor, with the expected text.
			checkFixtureIllTyped(t, src, tt.anchor, "undefined: "+tt.anchor)
		})
	}
}

// TestStrconvFormatRefusesABrokenReceiver covers the false proof a faulty receiver
// declaration used to produce. go/types keeps a usable object for a redeclared or
// derived type name, so the recovered receiver type alone would prove the claim on
// a package the checker rejects, and only the broken-name index turns the proof
// away, which is why it is consulted before the pointee is read at all. The
// refusal covers the declaration and the two records inside it, and a sound
// receiver beside the faulty one keeps its bound rather than inheriting a
// package-wide veto.
func TestStrconvFormatRefusesABrokenReceiver(t *testing.T) {
	for _, tt := range []struct{ name, types string }{
		{"a redeclared name, first", "type Bad int\n\ntype Bad string"},
		{"a redeclared name, second", "type Bad string\n\ntype Bad int"},
		{"a name derived from a faulty base", "type Base int\n\ntype Base string\n\ntype Bad Base"},
		{"declared before its faulty base", "type Bad Base\n\ntype Base int\n\ntype Base string"},
		{"a faulty cycle", "type Ping Pong\n\ntype Pong Ping\n\ntype Bad Ping"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := strconvFile(tt.types, "type Sound int",
				"func (b *Bad) Text() string { return strconv.Itoa(int(*b)) }",
				"func (s *Sound) Label() string { return strconv.Itoa(int(*s)) }")
			report, _ := analyzeSource(t, src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the checker must reject the faulty declaration: %v", report.TypeErrors)
			}
			wantUnknownDecl(t, report, "Text")
			wantAt(t, report, src, analysis.TargetStatement, "return strconv.Itoa(int(*b))", boundUnknown)
			wantAt(t, report, src, analysis.TargetExpression, "strconv.Itoa(int(*b))", boundUnknown)
			kept := declarationOf(t, report, "Label")
			if got := describeBound(kept); got != conditionalBound {
				t.Errorf("Label reports %s beside a faulty receiver, want %s\n  reason: %s",
					got, conditionalBound, kept.Reason)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say the sound sibling earned a conditional bound")
			}
		})
	}
}

// strconvShadowFixture is valid Go and type-checks cleanly: shadow declares a
// local value named after the import and calls a method of the modeled name on
// it, so the qualifier there denotes a variable and the call is a method call,
// while keep holds the wrapper the rule admits.
const strconvShadowFixture = `package demo

import "strconv"

type width int

func (w width) Itoa(n int) string { return "" }

func keep(value int) string { return strconv.Itoa(value) }

func shadow(i int) string {
	strconv := width(0)
	return strconv.Itoa(i)
}
`

// TestStrconvFormatRefusesAQualifierBoundElsewhere keeps the qualifier gate
// visible. The rule reads the qualifier through the checker's own package
// binding, so a qualifier denoting anything else refuses even though the call has
// the admitted shape. The two import forms are refused on that binding alone and
// are not compiler-clean by construction, because this analysis never loads an
// import. The shadowing local is the row a spelling-only rule would pass, and it
// leaves the unshadowed sibling in the same file with its bound.
func TestStrconvFormatRefusesAQualifierBoundElsewhere(t *testing.T) {
	for _, tt := range []struct {
		name    string
		src     string
		refused string
		clean   bool
	}{
		{
			name:    "an alias bound to the strconv qualifier",
			src:     "package demo\n\nimport (\n\t\"strconv\"\n\tstrconv \"strings\"\n)\n\nfunc itoa(i int) string { return strconv.Itoa(i) }\n",
			refused: "itoa",
		},
		{
			name:    "the same implicit qualifier over another path",
			src:     "package demo\n\nimport (\n\t\"strconv\"\n\t\"example.org/strconv\"\n)\n\nfunc itoa(i int) string { return strconv.Itoa(i) }\n",
			refused: "itoa",
		},
		{
			name:    "a local value shadowing the qualifier",
			src:     strconvShadowFixture,
			refused: "shadow",
			clean:   true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if tt.clean {
				checkFixtureClean(t, tt.src)
			}
			if result := declarationOf(t, report, tt.refused); result.Time.Supported() {
				t.Errorf("%s claimed %s, want unknown\n  reason: %s",
					tt.refused, describeBound(result), result.Reason)
			}
			if !tt.clean && report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for a foreign qualifier")
			}
		})
	}
	report, _ := analyzeSource(t, strconvShadowFixture)
	kept := declarationOf(t, report, "keep")
	if got := describeBound(kept); got != conditionalBound {
		t.Errorf("keep reports %s beside a shadowed qualifier, want %s\n  reason: %s",
			got, conditionalBound, kept.Reason)
	}
	wantAt(t, report, strconvShadowFixture, analysis.TargetExpression, "strconv.Itoa(value)", conditionalBound)
	if !report.ModeledOperation {
		t.Error("the report does not say the unshadowed sibling earned a conditional bound")
	}
}

// TestStrconvFormatPreservesUnrelatedModeledEvidence covers a file whose scalar
// wrapper shares its imports with a hex wrapper and with declarations the rules
// bound nowhere. Each modeled rule keeps its own bound and preconditions, the
// unmodeled siblings keep their unknown results, the report says a modeled call
// earned a conditional bound, and the limitation still names every import the
// file holds.
func TestStrconvFormatPreservesUnrelatedModeledEvidence(t *testing.T) {
	const src = `package demo

import (
	"fmt"
	"strconv"
)

func Hex(h [32]byte) string { return fmt.Sprintf("%x", h) }

func itoa(i int) string { return strconv.Itoa(i) }

func Name(i int) string { return external(i) }

func external(i int) string { return "" }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, src)
	scalar := declarationOf(t, report, "itoa")
	if got := describeBound(scalar); got != conditionalBound {
		t.Errorf("itoa bound = %s, want %s\n  reason: %s", got, conditionalBound, scalar.Reason)
	}
	if len(scalar.Time.Assumptions) != 4 {
		t.Errorf("itoa assumptions = %q, want the four it states", scalar.Time.Assumptions)
	}
	hex := declarationOf(t, report, "Hex")
	if got := describeBound(hex); got != conditionalBound {
		t.Errorf("Hex bound = %s, want %s\n  reason: %s", got, conditionalBound, hex.Reason)
	}
	for _, assumption := range hex.Time.Assumptions {
		if assumption == strconvSignatureAssumption("Itoa", "int", false) {
			t.Error("the hex wrapper carries the strconv precondition")
		}
	}
	for _, assumption := range scalar.Time.Assumptions {
		if strings.Contains(assumption, "fmt") {
			t.Error("the scalar wrapper carries the fmt precondition")
		}
	}
	if result := declarationOf(t, report, "Name"); result.Time.Supported() {
		t.Errorf("Name claimed %s, want unknown\n  reason: %s", describeBound(result), result.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
	if !hasLimitation(report, "imports were not loaded") {
		t.Errorf("the report does not keep the imports visible: %v", report.Limitations)
	}
	if !hasLimitation(report, "strconv") {
		t.Errorf("the limitation does not name the scalar formatting import: %v", report.Limitations)
	}
}
