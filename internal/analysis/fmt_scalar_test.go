package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The preconditions the primitive formatting proof carries are restated here
// rather than shared with the rules, so a change to any wording fails a test.
const (
	fmtScalarBehaviorAssumption = "fmt was not loaded, so the model assumes standard fmt.Sprintf behavior " +
		"for this exact format literal and one predeclared fixed-width primitive of the width the source " +
		"spells, including boxing the argument into the variadic interface and bounded processing of that value"
	fmtScalarMaterializeAssumption = "the call completes successfully and materializes its result, " +
		"so the bound covers a successful materialization and no failure path"
	fmtScalarStringShadowAssumption = "no unchecked source shadows the predeclared type string"
)

// fmtScalarValueShadowAssumption restates the shadow precondition the spelled
// predeclared parameter type carries.
func fmtScalarValueShadowAssumption(value string) string {
	return "no unchecked source shadows the predeclared type " + value
}

// fmtFile wraps declarations in the one file shape the rule sees: a package
// clause and one fmt import.
func fmtFile(declarations ...string) string {
	return "package demo\n\nimport \"fmt\"\n\n" + strings.Join(declarations, "\n\n") + "\n"
}

// fmtScalarMethodCase is the accepted pflag method form the three-scope test
// reads: one pointer receiver to a local defined struct the body never reads,
// one named parameter and the direct Sprintf return.
const fmtScalarMethodCase = `package demo

import "fmt"

type float32SliceValue struct{ values []float32 }

func (s *float32SliceValue) toString(val float32) string { return fmt.Sprintf("%f", val) }
`

// TestFmtScalarIsOneConditionalConstant covers the accepted method form in all
// three scopes the rule records: the declaration, its sole return and the call.
// Each reports an independent conditional Θ(1) carrying the stated
// preconditions in order, no result claims space or any other foreign fact, and
// no reason, evidence slice or assumption slice is shared between the three
// targets. The bound is conditional and never established, which is the state
// the constant-time budget reads as inconclusive rather than as a pass. The
// report says the modeled call earned a conditional bound.
func TestFmtScalarIsOneConditionalConstant(t *testing.T) {
	src := fmtScalarMethodCase
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The fixture's typing is the compiler's own: with the real fmt loaded the
	// whole file type-checks cleanly, so the bound below is the rule's and not a
	// diagnostic's.
	checkFixtureClean(t, src)
	want := []string{
		fmtScalarBehaviorAssumption,
		fmtScalarMaterializeAssumption,
		fmtScalarValueShadowAssumption("float32"),
		fmtScalarStringShadowAssumption,
	}
	parts := []struct {
		kind    analysis.TargetKind
		anchor  string
		phrases []string
	}{
		{analysis.TargetFunction, "func (s *float32SliceValue) toString(", []string{
			"one non-generic method with one named pointer receiver to a local defined struct the body " +
				"never reads",
			"one named float32 parameter",
			"one unnamed predeclared string result",
			"imports under the import path fmt",
			"decodes to exactly %f, with no flag, no width, no precision and no extra text",
			"the argument is the parameter itself by the checker's own object",
			"the argument is a value of that predeclared type",
			"never consults a custom Formatter",
			"default precision of six fractional digits",
			"an integer part bounded by the float32 range",
			"never read or dereferenced",
			"bounded work per character of that text",
			"copies only its fixed-size descriptor",
		}},
		{analysis.TargetStatement, "return fmt.Sprintf(", []string{
			"the entire body is this one return and performs no other work",
			"the one direct fmt.Sprintf call the model admits",
			"copies only its fixed-size descriptor",
		}},
		{analysis.TargetExpression, "fmt.Sprintf(", []string{
			"imports under the import path fmt",
			"decodes to exactly %f",
			"the argument is the parameter itself by the checker's own object",
			"bounded work per character of that text",
			"the call belongs to the declaration of toString",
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
	if got := declarationOf(t, report, "toString").Reason; !strings.Contains(got, "never reads its receiver") {
		t.Errorf("declaration reason %q does not state the ignored receiver", got)
	}
	if got := wantResult(t, report, src, analysis.TargetStatement, "return fmt.Sprintf(").Reason; !strings.Contains(got, "hands back the one string the call built") {
		t.Errorf("return reason %q does not state the return", got)
	}
	if got := wantResult(t, report, src, analysis.TargetExpression, "fmt.Sprintf(").Reason; !strings.Contains(got, "call of the modeled fmt.Sprintf operation") {
		t.Errorf("call reason %q does not state the call", got)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the report does not narrow the import limitation: %v", report.Limitations)
	}
}

// TestFmtScalarAcceptsBothForms covers every admitted shape: the six predeclared
// types over the free function, the raw and the interpreted escape spellings of
// the byte form, and the method form over one pointer receiver to a local
// defined struct. Each states the shadow of the predeclared type its parameter
// spells and the shadow of the predeclared string result.
func TestFmtScalarAcceptsBothForms(t *testing.T) {
	tests := []struct {
		name         string
		declared     string
		declarations []string
		value        string
	}{
		{"free function over a byte with the raw escape", "escaped",
			[]string{"func escaped(value byte) string { return fmt.Sprintf(`\\x%02x`, value) }"},
			"byte"},
		{"free function over a byte with the interpreted escape", "escaped",
			[]string{`func escaped(value byte) string { return fmt.Sprintf("\x5cx%02x", value) }`},
			"byte"},
		{"free function over an int32", "label",
			[]string{`func label(v int32) string { return fmt.Sprintf("%d", v) }`},
			"int32"},
		{"free function over an int64", "label",
			[]string{`func label(v int64) string { return fmt.Sprintf("%d", v) }`},
			"int64"},
		{"free function over a uint", "label",
			[]string{`func label(v uint) string { return fmt.Sprintf("%d", v) }`},
			"uint"},
		{"free function over a float32", "label",
			[]string{`func label(v float32) string { return fmt.Sprintf("%f", v) }`},
			"float32"},
		{"free function over a float64", "label",
			[]string{`func label(v float64) string { return fmt.Sprintf("%f", v) }`},
			"float64"},
		{"method over a struct receiver", "toString",
			[]string{"type float32SliceValue struct{ values []float32 }",
				`func (s *float32SliceValue) toString(val float32) string { return fmt.Sprintf("%f", val) }`},
			"float32"},
		{"method over a struct receiver with a field", "toString",
			[]string{"type int32SliceValue struct{ values []int32 }",
				`func (s *int32SliceValue) toString(val int32) string { return fmt.Sprintf("%d", val) }`},
			"int32"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := fmtFile(tt.declarations...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			checkFixtureClean(t, src)
			want := []string{fmtScalarBehaviorAssumption, fmtScalarMaterializeAssumption,
				fmtScalarValueShadowAssumption(tt.value), fmtScalarStringShadowAssumption}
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

// TestFmtScalarAcceptsARenamedImport covers the qualifier bound through an
// explicit import name: the model reads the checker's package binding, not the
// spelling, so an alias is accepted like the plain import.
func TestFmtScalarAcceptsARenamedImport(t *testing.T) {
	src := "package demo\n\nimport f \"fmt\"\n\n" +
		"func escaped(value byte) string { return f.Sprintf(`\\x%02x`, value) }\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, src)
	if got := describeBound(declarationOf(t, report, "escaped")); got != conditionalBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound,
			declarationOf(t, report, "escaped").Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
}

// fmtScalarShadowFixture is valid Go and type-checks cleanly: shadow declares a
// local variable named after the import and calls a method of the modeled name
// on it, so the qualifier there denotes a variable and the call is a method
// call, while keep holds the wrapper the rule admits.
const fmtScalarShadowFixture = `package demo

import "fmt"

type fake struct{}

func (fake) Sprintf(string, byte) string { return "" }

func keep(value byte) string { return fmt.Sprintf(` + "`\\x%02x`" + `, value) }

func shadowed(value byte) string {
	fmt := fake{}
	return fmt.Sprintf(` + "`\\x%02x`" + `, value)
}
`

// TestFmtScalarRefusesAQualifierBoundElsewhere keeps the qualifier gate visible.
// The rule reads the qualifier through the checker's own package binding, so a
// qualifier denoting anything else refuses even though the call has the admitted
// shape, and the shadowed sibling leaves the unshadowed one in the same file
// with its bound.
func TestFmtScalarRefusesAQualifierBoundElsewhere(t *testing.T) {
	report, _ := analyzeSource(t, fmtScalarShadowFixture)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, fmtScalarShadowFixture)
	if got := describeBound(declarationOf(t, report, "keep")); got != conditionalBound {
		t.Errorf("keep reports %s, want %s\n  reason: %s", got, conditionalBound,
			declarationOf(t, report, "keep").Reason)
	}
	wantUnknownDecl(t, report, "shadowed")
	if !report.ModeledOperation {
		t.Error("the report does not say the unshadowed sibling earned a conditional bound")
	}
}

// fmtScalarReceiverShadowFixture holds the qualifier shadow a receiver name
// provides: the receiver is itself named fmt and carries a Sprintf method, so the
// call in Label reads that method while the rest of the body matches the admitted
// shape exactly. keep holds the wrapper the rule admits through the same file's
// real fmt import.
const fmtScalarReceiverShadowFixture = `package demo

import "fmt"

type Fake struct{}

func (Fake) Sprintf(string, int32) string { return "" }

func keep(v int32) string { return fmt.Sprintf("%d", v) }

func (fmt *Fake) Label(v int32) string { return fmt.Sprintf("%d", v) }
`

// TestFmtScalarRefusesAShadowedByTheReceiver covers the receiver that takes the
// import's name: a matching body whose qualifier denotes the receiver rather than
// the package refuses, and the sibling that reaches the real import keeps its
// bound.
func TestFmtScalarRefusesAShadowedByTheReceiver(t *testing.T) {
	report, _ := analyzeSource(t, fmtScalarReceiverShadowFixture)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, fmtScalarReceiverShadowFixture)
	if got := describeBound(declarationOf(t, report, "keep")); got != conditionalBound {
		t.Errorf("keep reports %s, want %s\n  reason: %s", got, conditionalBound,
			declarationOf(t, report, "keep").Reason)
	}
	wantUnknownDecl(t, report, "Label")
	if !report.ModeledOperation {
		t.Error("the report does not say the unshadowed sibling earned a conditional bound")
	}
}

// fmtScalarRefusals holds the well-typed near misses the rule refuses under one
// unambiguous fmt import: a field of the receiver in place of the parameter, a
// value, an alias and a non-struct receiver, verbs and formats outside the six
// exact pairings, a type and a format that do not match, a conversion of the
// argument, a foreign operand, a named, aliased or second result, an extra
// statement, a concatenation, a generic, a variadic, an unnamed and a blank
// parameter, a blank name, an ellipsis, defined types including one with a real
// custom formatter, a true alias of int32, and the predeclared int, the narrow
// integer kinds, the uint8 spelling over both admitted formats and rune. Every
// fixture type-checks, so each refusal is the rule's own and not a type error's,
// and no row here leans on the import gate, which its own test pins separately.
const fmtScalarRefusals = `package demo

import "fmt"

type count int32
type fancy count
type box struct{ number int32 }
type Alias = box
type ident = int32
type num int32

var fallback int32

func (fancy) Format(s fmt.State, verb rune) {}
func (b *box) Render(v int32) string        { return fmt.Sprintf("%d", b.number) }
func (b box) ValueTag(v int32) string       { return fmt.Sprintf("%d", v) }
func (b *Alias) AliasTag(v int32) string    { return fmt.Sprintf("%d", v) }
func (n *num) NumTag(v int32) string        { return fmt.Sprintf("%d", v) }
func hexed(v byte) string                   { return fmt.Sprintf("%x", v) }
func texted(v byte) string                  { return fmt.Sprintf("%s", v) }
func wide(v int) string                     { return fmt.Sprintf("%d", v) }
func small(v int8) string                   { return fmt.Sprintf("%d", v) }
func spelled(v uint8) string                { return fmt.Sprintf("%d", v) }
func escapedByte(v uint8) string            { return fmt.Sprintf("\\x%02x", v) }
func aliasedType(v ident) string            { return fmt.Sprintf("%d", v) }
func glyph(v rune) string                   { return fmt.Sprintf("%d", v) }
func defined(v count) string                { return fmt.Sprintf("%d", v) }
func custom(v fancy) string                 { return fmt.Sprintf("%d", v) }
func padded(v int32) string                 { return fmt.Sprintf("x=%d", v) }
func padded2(v int32) string                { return fmt.Sprintf("%08d", v) }
func prec(v float32) string                 { return fmt.Sprintf("%.2f", v) }
func mismatched(v int32) string             { return fmt.Sprintf("%f", v) }
func converted(v int32) string              { return fmt.Sprintf("%d", int64(v)) }
func foreign(v int32) string                { return fmt.Sprintf("%d", fallback) }
func named(v int32) (out string)            { return fmt.Sprintf("%d", v) }
func two(v int32) (string, error)           { return fmt.Sprintf("%d", v), nil }
func extra(v int32) string                  { text := fmt.Sprintf("%d", v); return text }
func joined(v int32) string                 { return fmt.Sprintf("%d", v) + "!" }
func generic[T int32](v T) string           { return fmt.Sprintf("%d", v) }
func variadic(v ...int32) string            { return fmt.Sprintf("%d", v[0]) }
func unnamed(int32) string                  { return fmt.Sprintf("%d", fallback) }
func blank(_ int32) string                  { return fmt.Sprintf("%d", fallback) }
func _(v int32) string                      { return fmt.Sprintf("%d", v) }
func ellipsis(args []interface{}) string    { return fmt.Sprintf("%d", args...) }
`

// TestFmtScalarRefusals covers the well-typed boundaries the rule refuses. Each
// named declaration keeps its unknown cost, no result anywhere in the fixture
// carries an fmt proof, and the report never says an imported call earned a
// conditional bound.
func TestFmtScalarRefusals(t *testing.T) {
	report, _ := analyzeSource(t, fmtScalarRefusals)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The fixture's typing is the compiler's own, so every refusal below is the
	// rule's own rather than a diagnostic's.
	checkFixtureClean(t, fmtScalarRefusals)
	for _, name := range []string{"Render", "ValueTag", "AliasTag", "NumTag",
		"hexed", "texted", "wide", "small", "spelled", "escapedByte", "aliasedType", "glyph", "defined",
		"custom", "padded", "padded2", "prec", "mismatched", "converted", "foreign", "named", "two",
		"extra", "joined", "generic", "variadic", "unnamed", "blank", "_", "ellipsis"} {
		if result := declarationOf(t, report, name); result.Time.Supported() {
			t.Errorf("%s claimed %s, want unknown\n  reason: %s", name, describeBound(result), result.Reason)
		}
	}
	for _, result := range report.Results {
		for _, assumption := range result.Time.Assumptions {
			if strings.HasPrefix(assumption, "fmt was not loaded") {
				t.Errorf("unexpected fmt proof at line %d", result.Target.Range.Start.Line)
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

// TestFmtScalarRefusesAnAmbiguousQualifier pins the import gate on its own. A
// second import of the same path leaves the qualifier no single binding, so the
// two wrappers below, each of the admitted shape and each well formed, keep their
// unknown cost: the plain spelling and the renamed one together.
func TestFmtScalarRefusesAnAmbiguousQualifier(t *testing.T) {
	src := "package demo\n\nimport (\n\t\"fmt\"\n\tf \"fmt\"\n)\n\n" +
		"func gate(v int32) string  { return fmt.Sprintf(\"%d\", v) }\n" +
		"func aliased(v int32) string { return f.Sprintf(\"%d\", v) }\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, src)
	for _, name := range []string{"gate", "aliased"} {
		wantUnknownDecl(t, report, name)
	}
	if report.ModeledOperation {
		t.Error("the report says an ambiguous qualifier earned a conditional bound")
	}
}

// TestFmtScalarRefusesShadowedSpellings keeps the shadowed near misses isolated:
// a package-level alias of the predeclared string and one of the predeclared
// int32 leave the fixtures well typed, but the rule reads the checker's own
// object for the spellings and refuses the alias, because a shadowed name denotes
// the declaration, not the predeclared type.
func TestFmtScalarRefusesShadowedSpellings(t *testing.T) {
	for _, tt := range []struct{ name, preamble string }{
		{"a shadowed result spelling", "type string = interface{}"},
		{"a shadowed parameter spelling", "type int32 = int64"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := fmtFile(tt.preamble, `func label(v int32) string { return fmt.Sprintf("%d", v) }`)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			checkFixtureClean(t, src)
			if got := describeBound(declarationOf(t, report, "label")); got != boundUnknown {
				t.Errorf("claimed %s for a shadowed spelling\n  reason: %s", got,
					declarationOf(t, report, "label").Reason)
			}
			if report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for a shadowed spelling")
			}
		})
	}
}

// TestFmtScalarRefusesIllTyped isolates the malformed input: an undeclared
// operand and a receiver whose type declaration the checker rejected. In both
// cases the declaration keeps its unknown cost even though the wrapper shape
// alone looks supported.
func TestFmtScalarRefusesIllTyped(t *testing.T) {
	for _, tt := range []struct {
		name        string
		preamble    []string
		declaration string
		anchor      string
	}{
		{"escaped", nil, "func escaped(value byte) string { return fmt.Sprintf(`\\x%02x`, missing) }", "missing"},
		{"toString", []string{"type Bad struct{ values []int32 }", "type Bad string"},
			`func (b *Bad) toString(val int32) string { return fmt.Sprintf("%d", val) }`, "values []int32"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := fmtFile(append(tt.preamble, tt.declaration)...)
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
			if strings.Contains(tt.anchor, "missing") {
				// The analyzer's own report is silent about the checker's prose; pin
				// the one real diagnostic: at the unique anchor, with the expected text.
				checkFixtureIllTyped(t, src, tt.anchor, "undefined: "+tt.anchor)
			}
		})
	}
}

// TestFmtScalarRefusesABrokenReceiver covers the false proof a faulty receiver
// declaration would produce. go/types keeps a usable object for a redeclared
// type name, so the recovered receiver type alone would prove the claim on a
// package the checker rejects, and only the broken-name index turns the proof
// away, which is why it is consulted before the pointee is read. The refusal
// covers the declaration and the two records inside it, and a sound receiver
// beside the faulty one keeps its bound rather than inheriting a package-wide
// veto.
func TestFmtScalarRefusesABrokenReceiver(t *testing.T) {
	for _, tt := range []struct{ name, types string }{
		{"a redeclared name, first", "type Bad struct{ values []int32 }\n\ntype Bad string"},
		{"a redeclared name, second", "type Bad string\n\ntype Bad struct{ values []int32 }"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := fmtFile(tt.types, "type Sound struct{ values []int32 }",
				`func (b *Bad) Text(val int32) string { return fmt.Sprintf("%d", val) }`,
				`func (s *Sound) Label(val int32) string { return fmt.Sprintf("%d", val) }`)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the checker must reject the faulty declaration: %v", report.TypeErrors)
			}
			wantUnknownDecl(t, report, "Text")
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

// TestFmtScalarRefusesADuplicateMethod covers the false proof a redeclared method
// would produce. go/types reports a redeclared method at its second declaration
// only, so the first copy keeps a usable object and clean diagnostics of its own
// and its admitted shape would prove a bound over a name the source declares twice
// on one receiver type, which answers to no single method. The slot index refuses
// the pair, while a same-named method of another type claims a slot of its own and
// keeps its bound.
func TestFmtScalarRefusesADuplicateMethod(t *testing.T) {
	src := fmtFile("type Other struct{ values []int32 }", "type Sound struct{ values []int32 }",
		`func (s *Other) Wrap(v int32) string { return fmt.Sprintf("%d", v) }`,
		`func (s *Other) Wrap(v int32) string { return "no" }`,
		`func (s *Sound) Wrap(v int32) string { return fmt.Sprintf("%d", v) }`)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the checker must reject the redeclared method: %v", report.TypeErrors)
	}
	duplicate := wantResult(t, report, src, analysis.TargetFunction,
		`func (s *Other) Wrap(v int32) string { return fmt.Sprintf`)
	if got := describeBound(duplicate); got != boundUnknown {
		t.Errorf("the first of two Wrap declarations reports %s, want %s\n  reason: %s",
			got, boundUnknown, duplicate.Reason)
	}
	kept := wantResult(t, report, src, analysis.TargetFunction,
		`func (s *Sound) Wrap(v int32) string`)
	if got := describeBound(kept); got != conditionalBound {
		t.Errorf("a same-named method of another type reports %s, want %s\n  reason: %s",
			got, conditionalBound, kept.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say the sound sibling earned a conditional bound")
	}
}
