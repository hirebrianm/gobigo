package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// hexDecodeAssumption is the precondition the decoding proof carries about the
// import it does not load. It is restated here rather than shared with the
// rules, so a change to any wording fails a test.
const hexDecodeAssumption = "encoding/hex was not loaded, so the model assumes standard " +
	"encoding/hex.DecodeString behavior for one plain string parameter whose names the checker " +
	"verified as predeclared"

// hexDecodeErrorShadow is the third shadow precondition the decoding proof adds
// over the encoding one: its second result spells error.
const hexDecodeErrorShadow = "no unchecked source shadows the predeclared type error"

// hexDecodeDestinationAssumption is the cost precondition the decoding proof
// adds: the Θ term charges the prepared destination even when invalid or odd
// input stops the call early, and the assumption is not a runtime guarantee.
// It is restated here for the fixture's parameter s, whose size is stated in
// n, rather than shared with the rules, so a change to any wording fails a
// test.
const hexDecodeDestinationAssumption = "the model assumes the standard DecodeString successfully prepares " +
	"a representable destination of floor(n/2) bytes before it validates any of the input, and charges a " +
	"constant positive amount of work per destination byte over those floor(n/2) bytes even when invalid " +
	"or odd input stops the call early with a partial result and an error; this is a modeling assumption, " +
	"not a runtime guarantee, and it requires no success from the decoding itself"

// hexDecodeParts names the three targets the rule records for one accepted
// wrapper: the declaration, its sole return and the call itself.
var hexDecodeParts = []struct {
	kind   analysis.TargetKind
	anchor string
}{
	{analysis.TargetFunction, "func Decode"},
	{analysis.TargetStatement, "return hex.DecodeString("},
	{analysis.TargetExpression, "hex.DecodeString("},
}

// wantHexDecodeEvidence checks one decoding proof's evidence: the clauses the
// conditional model states, plus the refusal of any encoding-form, fmt,
// allocation, latency or space claim, so the proof cannot trade the encoder's
// claims or promise more than the model charges.
func wantHexDecodeEvidence(t *testing.T, result analysis.Result) {
	t.Helper()
	text := strings.Join(result.Time.Evidence, " ")
	for _, phrase := range []string{
		"the parameter is one plain string",
		"whose length no source literal fixes",
		"the checker verified the predeclared names in that spelling of the parameter type",
		"the plain []byte and the universe's error",
		"the checker bound the qualifier of this selector to the package this file imports as encoding/hex",
		"one direct encoding/hex.DecodeString call with exactly one argument, no ellipsis",
		"parameter itself by the checker's own object",
		"prepares a destination of floor(n/2) bytes before it validates any of the input",
		"charges that preparation over the full destination length even when the call stops early",
		"consumes at most the n input bytes",
		"bounded work per pair of them",
		"partial result and an error for invalid or odd input",
		"claims no scan of every input byte and no value for the result",
		"bounded work per prepared destination byte and per consumed input byte",
		"empty or a one-byte string still pays the call's setup",
	} {
		if !strings.Contains(text, phrase) {
			t.Errorf("missing evidence %q in %q", phrase, text)
		}
	}
	for _, forbidden := range []string{"allocat", "space", "latency", "fmt", "Sprintf", "verb",
		"EncodeToString", "source-fixed"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("the proof claims %q: %q", forbidden, text)
		}
	}
}

// TestHexDecodeIsOneConditionalLinear covers the accepted decoding wrapper in
// all three scopes the rule records. The declaration, the return and the call
// each report an independent conditional Θ(1 + n) over the parameter's byte
// length, carrying the stated preconditions, no result claims space, allocation
// or any encoding-form fact, and no reason, evidence slice or assumption slice
// is shared between the three targets. The report says the modeled call earned
// a conditional bound and names the import the bound rests on.
func TestHexDecodeIsOneConditionalLinear(t *testing.T) {
	const src = `package demo

import "encoding/hex"

func Decode(s string) ([]byte, error) { return hex.DecodeString(s) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The accepted wrapper is valid Go with the real encoding/hex loaded; the
	// proof below is not resting on a fixture defect.
	checkFixtureClean(t, src)
	want := []string{hexDecodeAssumption, hexByteShadowAssumption, hexStringShadowAssumption,
		hexDecodeErrorShadow, hexDecodeDestinationAssumption}
	dimension := hexSizedDimension("s", "n")
	reasons := map[string]bool{}
	evidence := map[*string]bool{}
	assumptions := map[*string]bool{}
	for _, part := range hexDecodeParts {
		result := wantResult(t, report, src, part.kind, part.anchor)
		if got := describeBound(result); got != hexSizedBound {
			t.Fatalf("%s at %q: bound = %s, want %s\n  reason: %s",
				part.kind, part.anchor, got, hexSizedBound, result.Reason)
		}
		bound := result.Time
		if bound.Growth != analysis.GrowthLinear || bound.Expression != "1 + n" ||
			bound.Dimension != dimension || carriesAForeignFact(result) || result.Reason == "" {
			t.Errorf("%s at %q: unexpected bound %s over %+v\n  reason: %s",
				part.kind, part.anchor, describeBound(result), bound.Dimension, result.Reason)
		}
		if len(bound.Assumptions) != len(want) {
			t.Fatalf("%s at %q: assumptions = %q, want %q", part.kind, part.anchor, bound.Assumptions, want)
		}
		for i := range want {
			if bound.Assumptions[i] != want[i] {
				t.Errorf("%s at %q: assumption %d = %q, want %q", part.kind, part.anchor, i, bound.Assumptions[i], want[i])
			}
		}
		wantHexDecodeEvidence(t, result)
		if reasons[result.Reason] || evidence[&bound.Evidence[0]] || assumptions[&bound.Assumptions[0]] {
			t.Errorf("%s at %q: proof data shared between targets", part.kind, part.anchor)
		}
		reasons[result.Reason] = true
		evidence[&bound.Evidence[0]] = true
		assumptions[&bound.Assumptions[0]] = true
	}
	// Each reason states its own target's share of the proof.
	if got := declarationOf(t, report, "Decode").Reason; !strings.Contains(got,
		"passes its whole parameter string to encoding/hex.DecodeString") {
		t.Errorf("declaration reason %q does not state the decoding", got)
	}
	if got := wantResult(t, report, src, analysis.TargetStatement, "return hex.DecodeString(").Reason; !strings.Contains(got, "hands back the decoded bytes") {
		t.Errorf("return reason %q does not state the return", got)
	}
	if got := wantResult(t, report, src, analysis.TargetExpression, "hex.DecodeString(").Reason; !strings.Contains(got, "prepares its destination") {
		t.Errorf("call reason %q does not state the call", got)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the report does not narrow the import limitation: %v", report.Limitations)
	}
	if listed := strings.Join(report.Limitations, "\n"); !strings.Contains(listed, "encoding/hex") {
		t.Errorf("the limitation does not name encoding/hex: %v", report.Limitations)
	}
}

// TestHexDecodeStatesTheSizeInASymbolTheParameterDoesNotOwn covers the symbol
// collision: the size is stated in the first of n and m the parameter does not
// own, so a parameter named n states its length in m and one named m in n.
func TestHexDecodeStatesTheSizeInASymbolTheParameterDoesNotOwn(t *testing.T) {
	for _, tt := range []struct{ parameter, symbol string }{
		{"s", "n"}, {"n", "m"}, {"m", "n"},
	} {
		t.Run(tt.parameter, func(t *testing.T) {
			src := "package demo\n\nimport \"encoding/hex\"\n\nfunc Decode(" + tt.parameter +
				" string) ([]byte, error) { return hex.DecodeString(" + tt.parameter + ") }\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			checkFixtureClean(t, src)
			result := declarationOf(t, report, "Decode")
			if got := describeBound(result); got != "Θ(1 + "+tt.symbol+")/conditional" {
				t.Fatalf("bound = %s, want Θ(1 + %s)/conditional\n  reason: %s",
					got, tt.symbol, result.Reason)
			}
			if result.Time.Dimension != hexSizedDimension(tt.parameter, tt.symbol) {
				t.Errorf("size = %+v, want the byte length of %s in %s",
					result.Time.Dimension, tt.parameter, tt.symbol)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say an imported call earned a conditional bound")
			}
		})
	}
}

// TestHexDecodeAcceptsAnImportAlias covers the qualifier bound through an
// explicit import name: the model reads the checker's package binding, not the
// spelling, so an alias is accepted like the plain import.
func TestHexDecodeAcceptsAnImportAlias(t *testing.T) {
	src := "package demo\n\nimport h \"encoding/hex\"\n\nfunc Decode(s string) ([]byte, error) { return h.DecodeString(s) }\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, src)
	declaration := declarationOf(t, report, "Decode")
	if got := describeBound(declaration); got != hexSizedBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, hexSizedBound, declaration.Reason)
	}
	if len(declaration.Time.Assumptions) != 5 {
		t.Errorf("assumptions = %q, want the five stated preconditions", declaration.Time.Assumptions)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
}

// hexDecodeRefusals holds the well-typed near misses the rule refuses: the
// parameter or either result reached through an alias or a defined type, a
// blank parameter, a receiver, a generic declaration, a variadic parameter, a
// second parameter, a body with more than the one call, an operand that is
// another value, a conversion or a slice expression rather than the parameter,
// and a call that is not a direct member of the import. Every fixture
// type-checks and every call is one go vet admits, so each refusal is the rule's
// own and not a type error's or a vet complaint.
const hexDecodeRefusals = `package demo

import "encoding/hex"

type Bytes = []byte
type Text = string
type Words string
type Raw []byte
type Byte = byte
type Err = error
type Trouble error

var fallback string

func AliasedText(v Text) ([]byte, error) { return hex.DecodeString(v) }
func DefinedText(v Words) ([]byte, error) { return hex.DecodeString(string(v)) }
func AliasedBytes(s string) (Bytes, error) { return hex.DecodeString(s) }
func AliasedByte(s string) ([]Byte, error) { return hex.DecodeString(s) }
func AliasedError(s string) ([]byte, Err) { return hex.DecodeString(s) }
func DefinedError(s string) ([]byte, Trouble) { return hex.DecodeString(s) }
func NamedResult(s string) (out []byte, err error) { return hex.DecodeString(s) }
func Blank(_ string) ([]byte, error) { return hex.DecodeString(fallback) }
func (raw Raw) Decode(s string) ([]byte, error) { return hex.DecodeString(s) }
func Generic[T any](s string) ([]byte, error) { return hex.DecodeString(s) }
func Variadic(s ...string) ([]byte, error) { return hex.DecodeString(s[0]) }
func TwoParams(s string, t string) ([]byte, error) { return hex.DecodeString(s) }
func TwoCalls(s string) ([]byte, error) { _, _ = hex.DecodeString(s); return hex.DecodeString(s) }
func Wrapped(s string) ([]byte, error) { return func() ([]byte, error) { return hex.DecodeString(s) }() }
func OtherSource(s string) ([]byte, error) { return hex.DecodeString(fallback) }
func Converted(s string) ([]byte, error) { return hex.DecodeString(string([]byte(s))) }
func Sliced(s string) ([]byte, error) { return hex.DecodeString(s[:]) }
func ExtraWork(s string) ([]byte, error) { u, e := hex.DecodeString(s); return u, e }
`

// TestHexDecodeRefusals covers the well-typed boundaries the rule refuses. Each
// named declaration keeps its unknown cost, no result anywhere in the fixture
// carries a decoding proof, and the report never says an imported call earned a
// conditional bound.
func TestHexDecodeRefusals(t *testing.T) {
	report, _ := analyzeSource(t, hexDecodeRefusals)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The fixture's typing is the compiler's own: with the real encoding/hex
	// loaded the whole file type-checks cleanly, so every refusal below is the
	// rule's own.
	checkFixtureClean(t, hexDecodeRefusals)
	for _, name := range []string{"DefinedText", "AliasedText", "AliasedBytes", "AliasedByte",
		"AliasedError", "DefinedError", "NamedResult", "Blank", "Decode", "Generic", "Variadic",
		"TwoParams", "TwoCalls", "Wrapped", "OtherSource", "Converted", "Sliced", "ExtraWork"} {
		result := declarationOf(t, report, name)
		if result.Time.Supported() {
			t.Errorf("%s claimed %s, want unknown\n  reason: %s", name, describeBound(result), result.Reason)
		}
	}
	for _, r := range report.Results {
		for _, assumption := range r.Time.Assumptions {
			if assumption == hexDecodeAssumption {
				t.Errorf("unexpected decoding proof at line %d", r.Target.Range.Start.Line)
			}
		}
	}
	if report.ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for a refused shape")
	}
}

// TestHexDecodeRefusesShadowedResultNames keeps the shadowed near misses
// isolated: a package-level alias of error or of byte leaves the fixture well
// typed, but the rule refuses the wrapper that spells the shadowed name instead
// of trusting the spelling.
func TestHexDecodeRefusesShadowedResultNames(t *testing.T) {
	for _, tt := range []struct{ shadow, declaration string }{
		{"type error = any", "func Decode(s string) ([]byte, error) { return hex.DecodeString(s) }"},
		{"type byte = uint8", "func Decode(s string) ([]byte, error) { return hex.DecodeString(s) }"},
	} {
		t.Run(tt.shadow, func(t *testing.T) {
			src := "package demo\n\nimport \"encoding/hex\"\n\n" + tt.shadow + "\n\n" + tt.declaration + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			// The shadowed spellings are valid Go; the compiler says so with the
			// real encoding/hex loaded, which is what the refusal rests on.
			checkFixtureClean(t, src)
			if declarationOf(t, report, "Decode").Time.Supported() {
				t.Errorf("claimed a bound for a shadowed result name:\n%s", dumpResults(report))
			}
			if report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for a shadowed spelling")
			}
		})
	}
}

// TestHexDecodeQualifierObjectIdentity keeps the real lookalike isolated: a
// package-level variable named hex carries a DecodeString method, so the
// wrapper's selector denotes a method on that value rather than the package's
// function even though the declaration states the accepted shape. The sibling
// declaration spells the same call through the file's real encoding/hex
// binding, imported as real, and keeps its conditional bound, so the refusal
// rests on the qualifier's object and not on the name. A positive control
// re-spells the Fake declaration's qualifier as the real import and changes
// nothing else, and keeps the conditional bound.
func TestHexDecodeQualifierObjectIdentity(t *testing.T) {
	const src = `package demo

import real "encoding/hex"

type Look struct{}

func (Look) DecodeString(s string) ([]byte, error) { return nil, nil }

var hex Look

func Real(s string) ([]byte, error) { return real.DecodeString(s) }

func Fake(s string) ([]byte, error) { return hex.DecodeString(s) }
`
	// The lookalike file is valid Go with the real imports loaded: the method
	// call on the variable and the qualified call on the import both
	// type-check.
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	accepted := declarationOf(t, report, "Real")
	if got := describeBound(accepted); got != hexSizedBound {
		t.Fatalf("Real bound = %s, want %s\n  reason: %s", got, hexSizedBound, accepted.Reason)
	}
	if result := declarationOf(t, report, "Fake"); result.Time.Supported() {
		t.Errorf("Fake claimed %s for a qualifier bound to a variable, want unknown\n  reason: %s",
			describeBound(result), result.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say the real binding earned a conditional bound")
	}
	// Positive control: the same declaration through the real qualifier keeps
	// the conditional bound, so the Fake refusal above rests on the object.
	control := strings.Replace(src, "hex.DecodeString(", "real.DecodeString(", 1)
	checkFixtureClean(t, control)
	controlReport, _ := analyzeSource(t, control)
	controlResult := declarationOf(t, controlReport, "Fake")
	if got := describeBound(controlResult); got != hexSizedBound {
		t.Errorf("control bound = %s, want %s\n  reason: %s", got, hexSizedBound, controlResult.Reason)
	}
}

// TestHexDecodeRefusesDuplicateImportBinding covers two specifications of the
// same path: the rule needs one unambiguous binding of the qualifier, so a
// second import of encoding/hex under another name refuses the wrapper even
// though the qualifier it spells is bound and the call is well typed.
func TestHexDecodeRefusesDuplicateImportBinding(t *testing.T) {
	const src = `package demo

import (
	"encoding/hex"
	second "encoding/hex"
)

func Encode(b []byte) string { return hex.EncodeToString(b) }

func Decode(s string) ([]byte, error) { return second.DecodeString(s) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// Two names for one path are valid Go; the compiler says so with the real
	// package loaded, so the refusal below rests on the binding, not the file.
	checkFixtureClean(t, src)
	if result := declarationOf(t, report, "Decode"); result.Time.Supported() {
		t.Errorf("Decode claimed %s for a duplicate import, want unknown\n  reason: %s",
			describeBound(result), result.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for a duplicate import")
	}
}

// TestHexDecodePreservesEncodingEvidence covers a file whose wrappers split
// between the two modeled members of one import: the decoding wrapper keeps its
// own bound, preconditions and evidence, the encoding wrapper keeps its own,
// and the limitation names the import both rest on.
func TestHexDecodePreservesEncodingEvidence(t *testing.T) {
	const src = `package demo

import "encoding/hex"

func Encode(b []byte) string { return hex.EncodeToString(b) }

func Decode(s string) ([]byte, error) { return hex.DecodeString(s) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, src)
	decoded := declarationOf(t, report, "Decode")
	if got := describeBound(decoded); got != hexSizedBound {
		t.Fatalf("Decode bound = %s, want %s\n  reason: %s", got, hexSizedBound, decoded.Reason)
	}
	if len(decoded.Time.Assumptions) != 5 || decoded.Time.Assumptions[0] != hexDecodeAssumption ||
		decoded.Time.Assumptions[4] != hexDecodeDestinationAssumption {
		t.Errorf("Decode assumptions = %q, want the five stated preconditions led by the decoding one",
			decoded.Time.Assumptions)
	}
	wantHexDecodeEvidence(t, decoded)
	encoded := declarationOf(t, report, "Encode")
	if got := describeBound(encoded); got != hexSizedBound {
		t.Fatalf("Encode bound = %s, want %s\n  reason: %s", got, hexSizedBound, encoded.Reason)
	}
	if len(encoded.Time.Assumptions) != 4 || encoded.Time.Assumptions[0] != hexEncodeAssumption {
		t.Errorf("Encode assumptions = %q, want the four stated preconditions led by the encoding one",
			encoded.Time.Assumptions)
	}
	wantHexEncodeEvidence(t, encoded)
	if !report.ModeledOperation {
		t.Error("the report does not say the modeled calls earned a conditional bound")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the report does not narrow the import limitation: %v", report.Limitations)
	}
}

// TestHexDecodeRefusesIllTyped isolates the malformed input: the operand is
// undeclared, so the checker reports a problem in the file's own code and the
// declaration keeps its unknown cost even though the wrapper shape alone looks
// supported.
func TestHexDecodeRefusesIllTyped(t *testing.T) {
	const src = "package demo\n\nimport \"encoding/hex\"\n\nfunc Decode(s string) ([]byte, error) { return hex.DecodeString(missing) }\n"
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("expected a type error, got none:\n%s", dumpResults(report))
	}
	if declarationOf(t, report, "Decode").Time.Supported() {
		t.Errorf("claimed a bound for an ill-typed declaration:\n%s", dumpResults(report))
	}
	if report.ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for an ill-typed declaration")
	}
	// The analyzer's own report is silent about the checker's prose; pin the
	// one real diagnostic: at the unique anchor, with the expected text.
	checkFixtureIllTyped(t, src, "missing", "undefined: missing")
}

// TestHexDecodeRefusesMalformedCalls covers the two malformed call forms the
// isolated checker cannot judge, because the callee is unresolved and no
// argument or arity check runs against it: an ellipsis argument and a byte
// slice operand. Against the real compiler each fixture carries exactly one
// diagnostic, pinned below; the isolated analyzer sees neither error, so the
// rule refuses both on its own checks, each declaration keeps its unknown cost
// and the report earns no modeled-operation flag.
func TestHexDecodeRefusesMalformedCalls(t *testing.T) {
	tests := []struct{ name, declaration, anchor, message string }{
		{"ellipsis argument", "func Decode(s string) ([]byte, error) { return hex.DecodeString(s...) }", "...",
			"cannot use ... in call to non-variadic hex.DecodeString"},
		{"byte slice operand", "func Decode(b []byte) ([]byte, error) { return hex.DecodeString(b) }", "b) }",
			"cannot use b (variable of type []byte) as string value in argument to hex.DecodeString"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package demo\n\nimport \"encoding/hex\"\n\n" + tt.declaration + "\n"
			report, _ := analyzeSource(t, src)
			if result := declarationOf(t, report, "Decode"); result.Time.Supported() {
				t.Errorf("claimed %s for a malformed call, want unknown\n  reason: %s",
					describeBound(result), result.Reason)
			}
			if report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for a malformed call")
			}
			checkFixtureIllTyped(t, src, tt.anchor, tt.message)
		})
	}
}
