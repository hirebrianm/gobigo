package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The preconditions the hex proof carries, for the source-fixed array form and
// for the dynamic-size form. They are restated here rather than shared with the
// rules, so a change to any wording fails a test.
const (
	hexFmtAssumption = "fmt was not loaded, so the model assumes standard fmt.Sprintf behavior " +
		"for this fixed format and one source-fixed byte array"
	hexMaterializeAssumption = "the call completes successfully and materializes its result, " +
		"so the bound covers a successful materialization and no failure path"
	hexDynamicFmtAssumption = "fmt was not loaded, so the model assumes standard fmt.Sprintf behavior " +
		"for this exact format and one parameter type whose names the checker verified as predeclared"
	hexDynamicMaterializeAssumption = "the call completes successfully and its result is representable, " +
		"so the bound covers a successful materialization and no failure path"
	hexByteShadowAssumption   = "no unchecked source shadows the predeclared type byte"
	hexStringShadowAssumption = "no unchecked source shadows the predeclared type string"
)

// hexSizedBound is how describeBound renders the dynamic-size form's bound over
// a parameter that does not own the first symbol.
const hexSizedBound = "Θ(1 + n)/conditional"

// hexSizedDimension states the byte length the dynamic-size form measures, in
// the exact form the QA byte-length check admits.
func hexSizedDimension(name, symbol string) analysis.Dimension {
	return analysis.Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ") in bytes"}
}

// hexSizedEvidence is the shared evidence checker of the dynamic-size form: the
// clauses both parameter kinds state, plus the ones the kind's own spelling
// states. It also refuses the array form's evidence, so the two forms cannot
// trade claims, and it refuses any allocation or space claim.
func hexSizedEvidence(t *testing.T, result analysis.Result, syntax string) {
	t.Helper()
	text := strings.Join(result.Time.Evidence, " ")
	phrases := []string{
		"the parameter is one " + syntax,
		"whose length no source literal fixes",
		"the checker verified the predeclared names in that spelling of the parameter type",
		"exactly one %x or %X verb",
		"parameter itself by the checker's own object",
		"never consults a custom Formatter, String or Error method",
		"admits no user-defined method",
		"exactly two hex digits for every input byte",
		"multi-byte rune",
		"the work is bounded below by the cost of writing every one of the digits of that output",
		"bounded work per input byte and per output digit",
		"nil slice or an empty string still pays the call's setup",
	}
	for _, phrase := range phrases {
		if !strings.Contains(text, phrase) {
			t.Errorf("%s: missing evidence %q in %q", syntax, phrase, text)
		}
	}
	for _, forbidden := range []string{"allocat", "space", "source-fixed"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("%s: the proof claims %q or carries the array form's evidence: %q", syntax, forbidden, text)
		}
	}
}

// hexFile wraps declarations in the one file shape the hex rule sees: a
// package clause and one fmt import, so a fixture holds only the shape the
// case is about.
func hexFile(declarations ...string) string {
	return "package demo\n\nimport \"fmt\"\n\n" + strings.Join(declarations, "\n\n") + "\n"
}

// hexParts names the three targets the rule records for one accepted wrapper:
// the declaration, its sole return and the call itself.
var hexParts = []struct {
	kind   analysis.TargetKind
	anchor string
}{
	{analysis.TargetFunction, "func Hex"},
	{analysis.TargetStatement, "return fmt.Sprintf("},
	{analysis.TargetExpression, "fmt.Sprintf("},
}

// TestHexFormatIsOneConditionalConstant covers the accepted shape in all
// three scopes the rule records. The declaration, the return and the call
// each report an independent conditional Θ(1) bound carrying the four stated
// preconditions, no result claims space or any other foreign fact, and no
// reason, evidence slice or assumption slice is shared between the three
// targets. The report says the modeled call earned a conditional bound.
func TestHexFormatIsOneConditionalConstant(t *testing.T) {
	const src = `package demo

import "fmt"

func Hex(h [32]byte) string { return fmt.Sprintf("%x", h) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	want := []string{hexFmtAssumption, hexMaterializeAssumption, hexByteShadowAssumption, hexStringShadowAssumption}
	reasons := map[string]bool{}
	evidence := map[*string]bool{}
	assumptions := map[*string]bool{}
	for _, part := range hexParts {
		result := wantResult(t, report, src, part.kind, part.anchor)
		if got := describeBound(result); got != conditionalBound {
			t.Fatalf("%s at %q: bound = %s, want %s\n  reason: %s",
				part.kind, part.anchor, got, conditionalBound, result.Reason)
		}
		bound := result.Time
		if bound.Growth != analysis.GrowthConstant || bound.Expression != "1" ||
			carriesAForeignFact(result) || result.Reason == "" {
			t.Errorf("%s at %q: unexpected bound %s\n  reason: %s", part.kind, part.anchor, describeBound(result), result.Reason)
		}
		if len(bound.Assumptions) != len(want) {
			t.Fatalf("%s at %q: assumptions = %q, want %q", part.kind, part.anchor, bound.Assumptions, want)
		}
		for i := range want {
			if bound.Assumptions[i] != want[i] {
				t.Errorf("%s at %q: assumption %d = %q, want %q", part.kind, part.anchor, i, bound.Assumptions[i], want[i])
			}
		}
		text := strings.Join(bound.Evidence, " ")
		for _, phrase := range []string{
			"integer literal fixed in the source",
			"array of the predeclared byte",
			"exactly one %x or %X verb",
			"parameter itself by the checker's own object",
			"never consults a custom Formatter, String or Error method",
			"exactly two hex digits",
			"bounded work per byte",
			"copies a fixed-size array",
			"fixed-size descriptor",
			"zero-length array",
		} {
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
	if got := declarationOf(t, report, "Hex").Reason; !strings.Contains(got, "formats its whole source-fixed byte array parameter") {
		t.Errorf("declaration reason %q does not state the formatting", got)
	}
	if got := wantResult(t, report, src, analysis.TargetStatement, "return fmt.Sprintf(").Reason; !strings.Contains(got, "hands back the formatted string") {
		t.Errorf("return reason %q does not state the return", got)
	}
	if got := wantResult(t, report, src, analysis.TargetExpression, "fmt.Sprintf(").Reason; !strings.Contains(got, "writes the source-fixed hex digits") {
		t.Errorf("call reason %q does not state the call", got)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the report does not narrow the import limitation: %v", report.Limitations)
	}
}

// TestHexFormatAcceptsVerbAndLengthLiteralShapes covers the bounds the rule
// admits: either verb case, the verb reached through an escape, and the
// source-fixed length in its decimal, hexadecimal and underscore literal
// forms, including the zero length that still pays the call's setup.
func TestHexFormatAcceptsVerbAndLengthLiteralShapes(t *testing.T) {
	tests := []struct {
		name        string
		declaration string
	}{
		{"upper-case verb", `func Hex(h [32]byte) string { return fmt.Sprintf("%X", h) }`},
		{"verb reached through an escape", `func Hex(h [32]byte) string { return fmt.Sprintf("\x25x", h) }`},
		{"zero-length array", `func Hex(h [0]byte) string { return fmt.Sprintf("%x", h) }`},
		{"hexadecimal length literal", `func Hex(h [0x10]byte) string { return fmt.Sprintf("%x", h) }`},
		{"underscore length literal", `func Hex(h [1_0]byte) string { return fmt.Sprintf("%x", h) }`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := hexFile(tt.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, "Hex")
			if got := describeBound(declaration); got != conditionalBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
			}
			if len(declaration.Time.Assumptions) != 4 {
				t.Errorf("assumptions = %q, want the four stated preconditions", declaration.Time.Assumptions)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say an imported call earned a conditional bound")
			}
		})
	}
}

// TestHexFormatAcceptsAnImportAlias covers the qualifier bound through an
// explicit import name: the model reads the checker's package binding, not
// the spelling, so an alias is accepted like the plain import.
func TestHexFormatAcceptsAnImportAlias(t *testing.T) {
	src := "package demo\n\nimport f \"fmt\"\n\nfunc Hex(h [32]byte) string { return f.Sprintf(\"%x\", h) }\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Hex")
	if got := describeBound(declaration); got != conditionalBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
}

// TestHexFormatSizedIsOneConditionalLinear covers the dynamic-size form over
// both parameter kinds in all three scopes the rule records. The declaration,
// the return and the call each report an independent conditional Θ(1 + n) over
// the parameter's byte length, carrying the preconditions this form states, no
// result claims space or any other foreign fact, and no reason, evidence slice
// or assumption slice is shared between the three targets. The []byte form
// states the byte shadow too, being the only kind whose element type the source
// names; both state the string shadow, the result being spelled string either
// way. The report says the modeled call earned a conditional bound.
func TestHexFormatSizedIsOneConditionalLinear(t *testing.T) {
	for _, tt := range []struct {
		name        string
		declaration string
		syntax      string
		parameter   string
		slice       bool
	}{
		{"byte slice", `func Hex(b []byte) string { return fmt.Sprintf("%x", b) }`, "[]byte", "b", true},
		{"string", `func Hex(s string) string { return fmt.Sprintf("%X", s) }`, "string", "s", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := hexFile(tt.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			want := []string{hexDynamicFmtAssumption, hexDynamicMaterializeAssumption}
			if tt.slice {
				want = append(want, hexByteShadowAssumption)
			}
			want = append(want, hexStringShadowAssumption)
			reasons := map[string]bool{}
			evidence := map[*string]bool{}
			assumptions := map[*string]bool{}
			for _, part := range hexParts {
				result := wantResult(t, report, src, part.kind, part.anchor)
				if got := describeBound(result); got != hexSizedBound {
					t.Fatalf("%s at %q: bound = %s, want %s\n  reason: %s",
						part.kind, part.anchor, got, hexSizedBound, result.Reason)
				}
				bound := result.Time
				if bound.Growth != analysis.GrowthLinear || bound.Expression != "1 + n" ||
					bound.Dimension != hexSizedDimension(tt.parameter, "n") ||
					carriesAForeignFact(result) || result.Reason == "" {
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
				hexSizedEvidence(t, result, tt.syntax)
				if reasons[result.Reason] || evidence[&bound.Evidence[0]] || assumptions[&bound.Assumptions[0]] {
					t.Errorf("%s at %q: proof data shared between targets", part.kind, part.anchor)
				}
				reasons[result.Reason] = true
				evidence[&bound.Evidence[0]] = true
				assumptions[&bound.Assumptions[0]] = true
			}
			// Each reason states its own target's share of the proof.
			if got := declarationOf(t, report, "Hex").Reason; !strings.Contains(got, "formats its whole parameter") {
				t.Errorf("declaration reason %q does not state the formatting", got)
			}
			if got := wantResult(t, report, src, analysis.TargetStatement, "return fmt.Sprintf(").Reason; !strings.Contains(got, "hands back the formatted string") {
				t.Errorf("return reason %q does not state the return", got)
			}
			if got := wantResult(t, report, src, analysis.TargetExpression, "fmt.Sprintf(").Reason; !strings.Contains(got, "hex digits of every one of the n input bytes") {
				t.Errorf("call reason %q does not state the call", got)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say an imported call earned a conditional bound")
			}
			if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the report does not narrow the import limitation: %v", report.Limitations)
			}
		})
	}
}

// TestHexFormatSizedAcceptsVerbAndNameShapes covers the bounds the dynamic-size
// form admits: either verb case over either kind, the verb reached through an
// escape, and the byte length stated in the first symbol the parameter does not
// own, so a parameter named n states its length in m and one named m states it
// in n.
func TestHexFormatSizedAcceptsVerbAndNameShapes(t *testing.T) {
	tests := []struct {
		name        string
		declaration string
		symbol      string
		slice       bool
	}{
		{"upper-case verb over a byte slice", `func Hex(b []byte) string { return fmt.Sprintf("%X", b) }`, "n", true},
		{"upper-case verb over a string", `func Hex(s string) string { return fmt.Sprintf("%X", s) }`, "n", false},
		{"verb reached through an escape", `func Hex(b []byte) string { return fmt.Sprintf("\x25x", b) }`, "n", true},
		{"parameter that owns the first symbol", `func Hex(n []byte) string { return fmt.Sprintf("%x", n) }`, "m", true},
		{"parameter that owns the second symbol", `func Hex(m string) string { return fmt.Sprintf("%x", m) }`, "n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := hexFile(tt.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, "Hex")
			if got := describeBound(declaration); got != "Θ(1 + "+tt.symbol+")/conditional" {
				t.Fatalf("bound = %s\n  reason: %s", got, declaration.Reason)
			}
			if declaration.Time.Dimension.Symbol != tt.symbol {
				t.Errorf("size symbol = %q, want %q", declaration.Time.Dimension.Symbol, tt.symbol)
			}
			stated := 3
			if tt.slice {
				stated = 4
			}
			if len(declaration.Time.Assumptions) != stated {
				t.Errorf("assumptions = %q, want the %d stated preconditions", declaration.Time.Assumptions, stated)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say an imported call earned a conditional bound")
			}
		})
	}
}

// TestHexFormatSizedAcceptsAnImportAlias covers both kinds through an explicit
// import name: the model reads the checker's package binding, not the spelling,
// so an alias is accepted like the plain import.
func TestHexFormatSizedAcceptsAnImportAlias(t *testing.T) {
	for _, body := range []string{
		"func Hex(b []byte) string { return f.Sprintf(\"%x\", b) }",
		"func Hex(s string) string { return f.Sprintf(\"%x\", s) }",
	} {
		t.Run(body, func(t *testing.T) {
			src := "package demo\n\nimport f \"fmt\"\n\n" + body + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, "Hex")
			if got := describeBound(result); got != hexSizedBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, hexSizedBound, result.Reason)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say an imported call earned a conditional bound")
			}
		})
	}
}

// hexRefusals holds the well-typed near misses the array form refuses: a named
// array with a custom String method, an aliased array, a length written as a
// named constant, a receiver, a blank parameter name, an operand that is not
// the parameter, a format that does not decode to exactly one %x or %X verb, a
// computed format, a conversion, a named result, a second parameter, two
// results, a variadic parameter and extra work. Every fixture type-checks and
// every call is one go vet admits, so each refusal is the rule's own and not a
// type error's or a vet complaint.
//
// The plain []byte and string spellings are no longer refusals here: the
// dynamic-size form accepts them, so hexSizedRefusals holds the near misses of
// that form instead.
const hexRefusals = `package demo

import "fmt"

type Digest [32]byte
type Alias = [32]byte
type Box struct{}

const N = 32

var fallback [32]byte
var format = "%x"

func (d Digest) String() string { return "digest" }

func Named(v Digest) string                  { return fmt.Sprintf("%x", v) }
func Aliased(v Alias) string                 { return fmt.Sprintf("%x", v) }
func ConstantLength(v [N]byte) string        { return fmt.Sprintf("%x", v) }
func (b Box) Render(h [32]byte) string       { return fmt.Sprintf("%x", h) }
func Blank(_ [32]byte) string                { return fmt.Sprintf("%x", fallback) }
func OtherOperand(v [32]byte) string         { return fmt.Sprintf("%x", fallback) }
func Lower(v [32]byte) string                { return fmt.Sprintf("%v", v) }
func Prefixed(v [32]byte) string             { return fmt.Sprintf("0x%x", v) }
func Spaced(v [32]byte) string               { return fmt.Sprintf("% x", v) }
func Width(v [32]byte) string                { return fmt.Sprintf("%5x", v) }
func Doubled(v [32]byte) string              { return fmt.Sprintf("%%x%x", v) }
func TwoVerbs(v [32]byte) string             { return fmt.Sprintf("%x %x", v, v) }
func Computed(v [32]byte) string             { return fmt.Sprintf(format, v) }
func NoValue() string                        { return fmt.Sprintf("%%x") }
func ThreeValues(v [32]byte) string          { return fmt.Sprintf("%x%x%d", v, v, 1) }
func Converted(v [32]byte) string            { return fmt.Sprintf("%x", string(v[:])) }
func NamedResult(v [32]byte) (out string)    { return fmt.Sprintf("%x", v) }
func TwoParams(v [32]byte, w [4]byte) string { return fmt.Sprintf("%x", v) }
func TwoResults(v [32]byte) (string, string) { return fmt.Sprintf("%x", v), "" }
func Variadic(v ...[32]byte) string          { return fmt.Sprintf("%x", v) }
func ExtraWork(v [32]byte) string            { s := fmt.Sprintf("%x", v); return s }
`

// TestHexFormatRefusals covers the well-typed boundaries the rule refuses.
// Each named declaration keeps its unknown cost, no result anywhere in the
// fixture carries a hex proof, and the report never says an imported call
// earned a conditional bound.
func TestHexFormatRefusals(t *testing.T) {
	report, _ := analyzeSource(t, hexRefusals)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The fixture's typing is the compiler's own: with the real fmt loaded, the
	// whole file type-checks cleanly, so every refusal below is the rule's own.
	checkFixtureClean(t, hexRefusals)
	for _, name := range []string{"Named", "Aliased", "ConstantLength", "Render", "Blank",
		"OtherOperand", "Lower", "Prefixed", "Spaced", "Width", "Doubled", "TwoVerbs", "Computed",
		"NoValue", "ThreeValues", "Converted", "NamedResult", "TwoParams", "TwoResults", "Variadic",
		"ExtraWork"} {
		result := declarationOf(t, report, name)
		if result.Time.Supported() {
			t.Errorf("%s claimed %s, want unknown\n  reason: %s", name, describeBound(result), result.Reason)
		}
	}
	for _, r := range report.Results {
		for _, assumption := range r.Time.Assumptions {
			if assumption == hexFmtAssumption || assumption == hexMaterializeAssumption {
				t.Errorf("unexpected hex proof at line %d", r.Target.Range.Start.Line)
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

// TestHexFormatShadow keeps the shadowed near misses isolated: either
// predeclared type replaced by a package-level alias leaves the fixture well
// typed, but the rule refuses every form that spells the shadowed name instead
// of trusting the spelling.
func TestHexFormatShadow(t *testing.T) {
	for _, tt := range []struct{ shadow, declaration string }{
		{"type byte = rune", "func Hex(h [32]byte) string { return fmt.Sprintf(\"%x\", h) }"},
		{"type byte = rune", "func Hex(b []byte) string { return fmt.Sprintf(\"%x\", b) }"},
		{"type string = interface{}", "func Hex(h [32]byte) string { return fmt.Sprintf(\"%x\", h) }"},
		{"type string = interface{}", "func Hex(s string) string { return fmt.Sprintf(\"%x\", s) }"},
	} {
		t.Run(tt.shadow+" "+tt.declaration, func(t *testing.T) {
			src := hexFile(tt.shadow, tt.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			// The shadowed spellings are valid Go; the compiler says so with the
			// real fmt loaded, which is what the rule's refusal below rests on.
			checkFixtureClean(t, src)
			if declarationOf(t, report, "Hex").Time.Supported() {
				t.Errorf("claimed a bound for a shadowed spelling:\n%s", dumpResults(report))
			}
			if report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for a shadowed spelling")
			}
		})
	}
}

// TestHexFormatRefusesIllTyped isolates the malformed input: the operand is
// undeclared, so the checker reports a problem and the declaration keeps its
// unknown cost even though the wrapper shape alone looks supported, in either
// form.
func TestHexFormatRefusesIllTyped(t *testing.T) {
	for _, declaration := range []string{
		"func Hex(h [32]byte) string { return fmt.Sprintf(\"%x\", missing) }",
		"func Hex(b []byte) string { return fmt.Sprintf(\"%x\", missing) }",
		"func Hex(s string) string { return fmt.Sprintf(\"%x\", missing) }",
	} {
		t.Run(declaration, func(t *testing.T) {
			src := hexFile(declaration)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("expected a type error, got none:\n%s", dumpResults(report))
			}
			if declarationOf(t, report, "Hex").Time.Supported() {
				t.Errorf("claimed a bound for an ill-typed declaration:\n%s", dumpResults(report))
			}
			if report.ModeledOperation {
				t.Error("the report says an imported call earned a conditional bound for an ill-typed declaration")
			}
			// The analyzer's own report is silent about the checker's prose; pin
			// the one real diagnostic: at the unique anchor, with the expected text.
			checkFixtureIllTyped(t, src, "missing", "undefined: missing")
		})
	}
}

// TestHexFormatPreservesUnrelatedModeledEvidence covers a file whose hex
// wrapper shares its imports with a formatted switch fallback and with other
// import-dependent declarations. The two modeled rules each keep their own
// bound and preconditions, the unmodeled siblings keep their unknown call
// results, the report says a modeled call earned a conditional bound, and the
// limitation still names every import the file holds.
func TestHexFormatPreservesUnrelatedModeledEvidence(t *testing.T) {
	const src = `package demo

import (
	"fmt"
	"strings"
)

type Phase int

const On Phase = 1

func Hex(h [32]byte) string { return fmt.Sprintf("%x", h) }

func (p Phase) String() string {
	switch p {
	case On:
		return "on"
	default:
		return fmt.Sprintf("phase(%d)", int(p))
	}
}

func Banner(n int) string { return fmt.Sprintf("n=%d", n) }

func Normalize(s string) string { return strings.ToLower(s) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	hexDecl := declarationOf(t, report, "Hex")
	if got := describeBound(hexDecl); got != conditionalBound {
		t.Fatalf("Hex bound = %s, want %s\n  reason: %s", got, conditionalBound, hexDecl.Reason)
	}
	if len(hexDecl.Time.Assumptions) != 4 {
		t.Errorf("Hex assumptions = %q, want the four stated preconditions", hexDecl.Time.Assumptions)
	}
	switchDecl := declarationOf(t, report, "String")
	if got := describeBound(switchDecl); got != conditionalBound {
		t.Fatalf("String bound = %s, want %s\n  reason: %s", got, conditionalBound, switchDecl.Reason)
	}
	if len(switchDecl.Time.Assumptions) != 2 {
		t.Errorf("String assumptions = %q, want the two stated preconditions", switchDecl.Time.Assumptions)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say the modeled call earned a conditional bound")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the report does not narrow the import limitation: %v", report.Limitations)
	}
	listed := strings.Join(report.Limitations, "\n")
	for _, path := range []string{"fmt", "strings"} {
		if !strings.Contains(listed, path) {
			t.Errorf("the limitation does not name %s: %v", path, report.Limitations)
		}
	}
	for _, name := range []string{"Banner", "Normalize"} {
		if sibling := declarationOf(t, report, name); sibling.Time.Supported() {
			t.Errorf("%s claimed %s, want unknown\n  reason: %s", name, describeBound(sibling), sibling.Reason)
		}
	}
}

// hexSizedRefusals holds the well-typed near misses the dynamic-size form
// refuses: a byte slice or a string reached through an alias or through a
// defined type, either predeclared name spelled as a package-level alias of
// itself, an argument that is a conversion rather than the parameter, and a
// format that carries a width, a flag or a second verb. Every fixture
// type-checks and every call is one go vet admits, so each refusal is the
// rule's own and not a type error's or a vet complaint.
const hexSizedRefusals = `package demo

import "fmt"

type Byte = byte
type String = string
type Bytes = []byte
type Data []byte
type Text string

var fallback []byte

func AliasedSlice(v Bytes) string   { return fmt.Sprintf("%x", v) }
func DefinedSlice(v Data) string    { return fmt.Sprintf("%x", v) }
func AliasedString(v String) string { return fmt.Sprintf("%x", v) }
func DefinedString(v Text) string   { return fmt.Sprintf("%x", v) }
func SpelledByte(v []Byte) string   { return fmt.Sprintf("%x", v) }
func OtherOperand(v []byte) string  { return fmt.Sprintf("%x", fallback) }
func Converted(v []byte) string     { return fmt.Sprintf("%x", string(v)) }
func Width(v []byte) string         { return fmt.Sprintf("%5x", v) }
func Flagged(v string) string       { return fmt.Sprintf("% x", v) }
func TwoVerbs(v string) string      { return fmt.Sprintf("%x %x", v, v) }
`

// TestHexFormatSizedRefusals covers the well-typed boundaries the dynamic-size
// form refuses. Each named declaration keeps its unknown cost, no result
// anywhere in the fixture carries a hex proof of either form, and the report
// never says an imported call earned a conditional bound.
func TestHexFormatSizedRefusals(t *testing.T) {
	report, _ := analyzeSource(t, hexSizedRefusals)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	for _, name := range []string{"AliasedSlice", "DefinedSlice", "AliasedString", "DefinedString",
		"SpelledByte", "OtherOperand", "Converted", "Width", "Flagged", "TwoVerbs"} {
		result := declarationOf(t, report, name)
		if result.Time.Supported() {
			t.Errorf("%s claimed %s, want unknown\n  reason: %s", name, describeBound(result), result.Reason)
		}
	}
	for _, r := range report.Results {
		for _, assumption := range r.Time.Assumptions {
			if assumption == hexDynamicFmtAssumption || assumption == hexDynamicMaterializeAssumption ||
				assumption == hexFmtAssumption || assumption == hexMaterializeAssumption {
				t.Errorf("unexpected hex proof at line %d", r.Target.Range.Start.Line)
			}
		}
	}
	if report.ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for a refused shape")
	}
}
