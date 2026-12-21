package analysis_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// hexEncodeAssumption is the precondition the encoding/hex proof carries about
// the import it does not load. It is restated here rather than shared with the
// rules, so a change to any wording fails a test.
const hexEncodeAssumption = "encoding/hex was not loaded, so the model assumes standard " +
	"encoding/hex.EncodeToString behavior for one plain []byte parameter whose names the checker " +
	"verified as predeclared"

// hexEncodeParts names the three targets the rule records for one accepted
// wrapper: the declaration, its sole return and the call itself.
var hexEncodeParts = []struct {
	kind   analysis.TargetKind
	anchor string
}{
	{analysis.TargetFunction, "func Hex"},
	{analysis.TargetStatement, "return hex.EncodeToString("},
	{analysis.TargetExpression, "hex.EncodeToString("},
}

// wantHexEncodeEvidence checks one encoding/hex proof's evidence: the clauses
// the bound states, plus the refusal of any allocation, space or fmt-specific
// claim, so the proof cannot trade the fmt form's claims.
func wantHexEncodeEvidence(t *testing.T, result analysis.Result) {
	t.Helper()
	text := strings.Join(result.Time.Evidence, " ")
	for _, phrase := range []string{
		"the parameter is one plain []byte",
		"whose length no source literal fixes",
		"the checker verified the predeclared names in that spelling of the parameter type",
		"the checker bound the qualifier of this selector to the package this file imports as encoding/hex",
		"one direct encoding/hex.EncodeToString call with exactly one argument, no ellipsis",
		"parameter itself by the checker's own object",
		"exactly two hex digits for every input byte",
		"multi-byte rune",
		"the work is bounded below by the cost of writing every one of the digits of that output",
		"bounded work per input byte and per output digit",
		"nil slice still pays the call's setup",
	} {
		if !strings.Contains(text, phrase) {
			t.Errorf("missing evidence %q in %q", phrase, text)
		}
	}
	for _, forbidden := range []string{"allocat", "space", "fmt", "Sprintf", "verb", "source-fixed"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("the proof claims %q: %q", forbidden, text)
		}
	}
}

// TestHexEncodeIsOneConditionalLinear covers the accepted encoding/hex wrapper
// in all three scopes the rule records. The declaration, the return and the
// call each report an independent conditional Θ(1 + n) over the parameter's
// byte length, carrying the stated preconditions, no result claims space or
// any fmt-specific fact, and no reason, evidence slice or assumption slice is
// shared between the three targets. The report says the modeled call earned a
// conditional bound and names the import the bound rests on.
func TestHexEncodeIsOneConditionalLinear(t *testing.T) {
	const src = `package demo

import "encoding/hex"

func Hex(b []byte) string { return hex.EncodeToString(b) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The accepted wrapper is valid Go with the real encoding/hex loaded; the
	// proof below is not resting on a fixture defect.
	checkFixtureClean(t, src)
	want := []string{hexEncodeAssumption, hexDynamicMaterializeAssumption,
		hexByteShadowAssumption, hexStringShadowAssumption}
	dimension := hexSizedDimension("b", "n")
	reasons := map[string]bool{}
	evidence := map[*string]bool{}
	assumptions := map[*string]bool{}
	for _, part := range hexEncodeParts {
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
		wantHexEncodeEvidence(t, result)
		if reasons[result.Reason] || evidence[&bound.Evidence[0]] || assumptions[&bound.Assumptions[0]] {
			t.Errorf("%s at %q: proof data shared between targets", part.kind, part.anchor)
		}
		reasons[result.Reason] = true
		evidence[&bound.Evidence[0]] = true
		assumptions[&bound.Assumptions[0]] = true
	}
	// Each reason states its own target's share of the proof.
	if got := declarationOf(t, report, "Hex").Reason; !strings.Contains(got, "encodes its whole parameter") {
		t.Errorf("declaration reason %q does not state the encoding", got)
	}
	if got := wantResult(t, report, src, analysis.TargetStatement, "return hex.EncodeToString(").Reason; !strings.Contains(got, "hands back the encoded string") {
		t.Errorf("return reason %q does not state the return", got)
	}
	if got := wantResult(t, report, src, analysis.TargetExpression, "hex.EncodeToString(").Reason; !strings.Contains(got, "hex digits of every one of the n input bytes") {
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

// TestHexEncodeAcceptsAnImportAlias covers the qualifier bound through an
// explicit import name: the model reads the checker's package binding, not the
// spelling, so an alias is accepted like the plain import.
func TestHexEncodeAcceptsAnImportAlias(t *testing.T) {
	src := "package demo\n\nimport h \"encoding/hex\"\n\nfunc Hex(b []byte) string { return h.EncodeToString(b) }\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, src)
	declaration := declarationOf(t, report, "Hex")
	if got := describeBound(declaration); got != hexSizedBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, hexSizedBound, declaration.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say an imported call earned a conditional bound")
	}
}

// hexEncodeRefusals holds the well-typed near misses the rule refuses: a byte
// slice reached through an alias or a defined type, the element name spelled as
// an alias of itself, arguments that are another slice or a conversion or a
// slice expression rather than the parameter, and a body with extra work.
// Every fixture type-checks and every call is one go vet admits, so each
// refusal is the rule's own and not a type error's or a vet complaint.
const hexEncodeRefusals = `package demo

import "encoding/hex"

type Bytes = []byte
type Data []byte
type Byte = byte

var fallback []byte

func AliasedSlice(v Bytes) string  { return hex.EncodeToString(v) }
func DefinedSlice(v Data) string   { return hex.EncodeToString(v) }
func SpelledByte(v []Byte) string  { return hex.EncodeToString(v) }
func OtherOperand(v []byte) string { return hex.EncodeToString(fallback) }
func Converted(v []byte) string    { return hex.EncodeToString([]byte(v)) }
func Sliced(v []byte) string       { return hex.EncodeToString(v[:]) }
func ExtraWork(v []byte) string    { s := hex.EncodeToString(v); return s }
`

// TestHexEncodeRefusals covers the well-typed boundaries the rule refuses.
// Each named declaration keeps its unknown cost, no result anywhere in the
// fixture carries an encoding/hex proof, and the report never says an imported
// call earned a conditional bound.
func TestHexEncodeRefusals(t *testing.T) {
	report, _ := analyzeSource(t, hexEncodeRefusals)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The fixture's typing is the compiler's own: with the real encoding/hex
	// loaded the whole file type-checks cleanly, so every refusal below is the
	// rule's own.
	checkFixtureClean(t, hexEncodeRefusals)
	for _, name := range []string{"AliasedSlice", "DefinedSlice", "SpelledByte", "OtherOperand",
		"Converted", "Sliced", "ExtraWork"} {
		result := declarationOf(t, report, name)
		if result.Time.Supported() {
			t.Errorf("%s claimed %s, want unknown\n  reason: %s", name, describeBound(result), result.Reason)
		}
	}
	for _, r := range report.Results {
		for _, assumption := range r.Time.Assumptions {
			if assumption == hexEncodeAssumption {
				t.Errorf("unexpected encoding/hex proof at line %d", r.Target.Range.Start.Line)
			}
		}
	}
	if report.ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for a refused shape")
	}
}

// TestHexEncodeRefusesDotImport covers the dot-import binding: a dot import
// puts the package members in the file's own scope and binds no qualifier, so
// the isolated checker leaves the bare member of the unloaded package
// undefined and the rule binds no qualifier for the call either way. The
// declaration keeps its unknown cost and the report earns no modeled-operation
// flag. The fixture itself is valid Go with the real package loaded: the one
// diagnostic the isolated analyzer reports is pinned to the unresolved member
// and kept apart from the fixture's real validity.
func TestHexEncodeRefusesDotImport(t *testing.T) {
	const src = `package demo

import . "encoding/hex"

func DotImport(v []byte) string { return EncodeToString(v) }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("expected a type error for the undefined dot-imported member, got none:\n%s", dumpResults(report))
	}
	if len(report.TypeErrors) != 1 {
		t.Fatalf("expected exactly the one diagnostic for the dot-imported member, got %d: %v",
			len(report.TypeErrors), report.TypeErrors)
	}
	line, column := positionOf(t, src, "EncodeToString")
	want := fmt.Sprintf("line %d, column %d: type error reported", line, column)
	if got := report.TypeErrors[0]; !strings.HasPrefix(got, want) {
		t.Errorf("the diagnostic does not sit at the dot-imported member: %q, want prefix %q", got, want)
	}
	if result := declarationOf(t, report, "DotImport"); result.Time.Supported() {
		t.Errorf("DotImport claimed %s for a dot import, want unknown\n  reason: %s",
			describeBound(result), result.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for a dot import")
	}
}

// TestHexEncodeRefusesDuplicateImportBinding covers two specifications of the
// same path: the rule needs one unambiguous binding of the qualifier, so a
// second import of encoding/hex under another name refuses the wrapper even
// though the qualifier it spells is bound and the call is well typed.
func TestHexEncodeRefusesDuplicateImportBinding(t *testing.T) {
	const src = `package demo

import (
	"encoding/hex"
	second "encoding/hex"
)

func Hex(b []byte) string { return hex.EncodeToString(b) }

func Decode(s string) ([]byte, error) { return second.DecodeString(s) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// Two names for one path are valid Go; the compiler says so with the real
	// package loaded, so the refusal below rests on the binding, not the file.
	checkFixtureClean(t, src)
	if result := declarationOf(t, report, "Hex"); result.Time.Supported() {
		t.Errorf("Hex claimed %s for a duplicate import, want unknown\n  reason: %s",
			describeBound(result), result.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says an imported call earned a conditional bound for a duplicate import")
	}
}

// TestHexEncodeQualifierObjectIdentity keeps the real lookalike isolated: a
// package-level variable named hex mimics the package's own name, so the
// wrapper's selector denotes a method on that value rather than the package's
// function even though the wrapper is a one-return function over one plain
// []byte that reaches the hex call check. The sibling declaration spells the
// same call through the file's real encoding/hex binding, imported as real,
// and keeps its conditional bound, so the refusal rests on the qualifier's
// object and not on the name. A positive control re-spells the Fake
// declaration's qualifier as the real import and changes nothing else, and
// keeps the conditional bound, so the refusal is not an early refusal of the
// wrapper shape.
func TestHexEncodeQualifierObjectIdentity(t *testing.T) {
	const src = `package demo

import real "encoding/hex"

type Look struct{}

func (Look) EncodeToString(b []byte) string { return "fake" }

var hex Look

func Real(b []byte) string { return real.EncodeToString(b) }

func Fake(b []byte) string { return hex.EncodeToString(b) }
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
	control := strings.Replace(src, "hex.EncodeToString(", "real.EncodeToString(", 1)
	checkFixtureClean(t, control)
	controlReport, _ := analyzeSource(t, control)
	controlDecl := declarationOf(t, controlReport, "Fake")
	if got := describeBound(controlDecl); got != hexSizedBound {
		t.Errorf("control bound = %s, want %s\n  reason: %s", got, hexSizedBound, controlDecl.Reason)
	}
}

// TestHexEncodePreservesFmtEvidence covers a file whose wrappers split between
// the two modeled imports: the encoding/hex wrapper keeps its own bound and
// preconditions, the fmt wrapper keeps its own bound and fmt-specific
// evidence, the unmodeled sibling keeps its unknown call result, and the
// limitation names both imports.
func TestHexEncodePreservesFmtEvidence(t *testing.T) {
	const src = `package demo

import (
	"encoding/hex"
	"fmt"
)

func Hex(b []byte) string { return hex.EncodeToString(b) }
func Tag(s string) string { return fmt.Sprintf("%x", s) }

func Banner(n int) string { return fmt.Sprintf("n=%d", n) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkFixtureClean(t, src)
	hexDecl := declarationOf(t, report, "Hex")
	if got := describeBound(hexDecl); got != hexSizedBound {
		t.Fatalf("Hex bound = %s, want %s\n  reason: %s", got, hexSizedBound, hexDecl.Reason)
	}
	if len(hexDecl.Time.Assumptions) != 4 || hexDecl.Time.Assumptions[0] != hexEncodeAssumption {
		t.Errorf("Hex assumptions = %q, want the four stated preconditions led by the encoding/hex one",
			hexDecl.Time.Assumptions)
	}
	wantHexEncodeEvidence(t, hexDecl)
	fmtDecl := declarationOf(t, report, "Tag")
	if got := describeBound(fmtDecl); got != hexSizedBound {
		t.Fatalf("Tag bound = %s, want %s\n  reason: %s", got, hexSizedBound, fmtDecl.Reason)
	}
	if len(fmtDecl.Time.Assumptions) != 3 || fmtDecl.Time.Assumptions[0] != hexDynamicFmtAssumption {
		t.Errorf("Tag assumptions = %q, want the three stated preconditions led by the fmt one",
			fmtDecl.Time.Assumptions)
	}
	if text := strings.Join(fmtDecl.Time.Evidence, " "); !strings.Contains(text, "exactly one %x or %X verb") {
		t.Errorf("Tag evidence %q does not keep the fmt-specific clause", text)
	}
	if sibling := declarationOf(t, report, "Banner"); sibling.Time.Supported() {
		t.Errorf("Banner claimed %s, want unknown\n  reason: %s", describeBound(sibling), sibling.Reason)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say the modeled calls earned a conditional bound")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the report does not narrow the import limitation: %v", report.Limitations)
	}
	listed := strings.Join(report.Limitations, "\n")
	for _, path := range []string{"encoding/hex", "fmt"} {
		if !strings.Contains(listed, path) {
			t.Errorf("the limitation does not name %s: %v", path, report.Limitations)
		}
	}
}

// TestHexEncodeRefusesIllTyped isolates the malformed input: the operand is
// undeclared, so the checker reports a problem in the file's own code and the
// declaration keeps its unknown cost even though the wrapper shape alone looks
// supported.
func TestHexEncodeRefusesIllTyped(t *testing.T) {
	const src = "package demo\n\nimport \"encoding/hex\"\n\nfunc Hex(b []byte) string { return hex.EncodeToString(missing) }\n"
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
	// The analyzer's own report is silent about the checker's prose; pin the
	// one real diagnostic: at the unique anchor, with the expected text.
	checkFixtureIllTyped(t, src, "missing", "undefined: missing")
}

// TestHexEncodeRefusesMalformedCalls covers the two malformed call forms the
// isolated checker cannot judge, because the callee is unresolved and no
// argument or arity check runs against it: an ellipsis argument and a string
// operand. Against the real compiler each fixture carries exactly one
// diagnostic, pinned below; the isolated analyzer sees neither error, so the
// rule refuses both on its own checks, each declaration keeps its unknown
// cost and the report earns no modeled-operation flag.
func TestHexEncodeRefusesMalformedCalls(t *testing.T) {
	tests := []struct{ name, declaration, anchor, message string }{
		{"ellipsis argument", "func Hex(b []byte) string { return hex.EncodeToString(b...) }", "...",
			"cannot use ... in call to non-variadic hex.EncodeToString"},
		{"string operand", "func Hex(s string) string { return hex.EncodeToString(s) }", "s) }",
			"cannot use s (variable of type string) as []byte value in argument to hex.EncodeToString"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package demo\n\nimport \"encoding/hex\"\n\n" + tt.declaration + "\n"
			report, _ := analyzeSource(t, src)
			if result := declarationOf(t, report, "Hex"); result.Time.Supported() {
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
