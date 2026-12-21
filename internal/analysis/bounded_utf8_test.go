package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The bounded byte validator family admits one optional rejection between its cap
// guard and its scan: a call of unicode/utf8 that refuses input the byte scan
// alone would admit. The import is never loaded, so the bound carries a second
// precondition beside the len one and the report must say a modeled operation
// contributed. Every fixture below pairs one change to that shape with the
// outcome the rule must produce, and the refusals matter as much as the
// positives: a rule that silently widened would still pass the positives alone.

// utf8AssumptionFor is the second precondition a validity rejection carries,
// restated here rather than shared with the rules, so a change to its wording
// fails a test.
func utf8AssumptionFor(operation string) string {
	return "the import of unicode/utf8 was not loaded, so the model assumes unicode/utf8." + operation +
		" takes one argument of the input's own type and returns the predeclared bool, and validates it in at " +
		"most linear time in the number of bytes it examines, which the fixed cap bounds"
}

// utf8File wraps declarations in a package clause holding one import
// specification, so a fixture holds only the shape the case is about.
func utf8File(importSpec string, declarations ...string) string {
	return decl(append([]string{"import " + importSpec}, declarations...)...)
}

// utf8StringValidator is the reference shape with the rejection: a len(s) != K cap
// test, the validity rejection on the input itself, the canonical indexed scan and
// one fresh byte read tested against fixed literals.
const utf8StringValidator = `func Safe(text string) bool {
	if len(text) != 16 {
		return false
	}
	if !utf8.ValidString(text) {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}`

// utf8ByteValidator is the plain []byte form with a cap read from a sibling
// constant, no fresh local and its input reads inline in the rejection.
const utf8ByteValidator = `func Safe(data []byte) bool {
	if len(data) > limit {
		return false
	}
	if !utf8.Valid(data) {
		return false
	}
	for i := 0; i < len(data); i++ {
		if data[i] < 0x20 || data[i] == 0x7f {
			return false
		}
	}
	return true
}`

// validityBreak derives one refusal fixture by replacing exactly one fragment of
// the reference validator. It fails when the fragment is absent, so a fixture
// cannot silently collapse into the shape it is meant to break.
func validityBreak(t *testing.T, from, to string) string {
	t.Helper()
	if !strings.Contains(utf8StringValidator, from) {
		t.Fatalf("the reference validator does not contain %q", from)
	}
	return utf8File(`"unicode/utf8"`, strings.Replace(utf8StringValidator, from, to, 1))
}

// checkUTF8Validator asserts one well-typed validator with the rejection earns the
// conditional constant bound: the exact bound and certainty, the len precondition
// first and the modeled one beside it, evidence, the modeled operation the report
// names, and no fact outside the time bound.
func checkUTF8Validator(t *testing.T, src, function, operation string) analysis.Result {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != conditionalBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
	}
	if result.Time.Certainty != analysis.CertaintyConditional {
		t.Errorf("certainty = %v, want %v", result.Time.Certainty, analysis.CertaintyConditional)
	}
	want := []string{boundedLenAssumption, utf8AssumptionFor(operation)}
	if !slices.Equal(result.Time.Assumptions, want) {
		t.Errorf("assumptions = %v, want %v", result.Time.Assumptions, want)
	}
	if len(result.Time.Evidence) == 0 {
		t.Error("a supported bound carries no evidence")
	}
	if carriesAForeignFact(result) {
		t.Error("the declaration claims a fact outside its time bound")
	}
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	return result
}

// checkUTF8Refusal asserts one well-typed fixture the rule turns away: the named
// declaration reports an unknown bound and the report claims no modeled operation,
// so a refusal leaks no flag to the rest of the file.
func checkUTF8Refusal(t *testing.T, src, function string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture should be well typed, but is not: %v\n  source: %s", report.TypeErrors, src)
	}
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("%s reports %s, want %s\n  reason: %s", function, got, boundUnknown, result.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused validator")
	}
}

// checkInvalidUTF8Call asserts one fixture that would not compile against a loaded
// import. An unloaded import hides the checker's complaint about the call, so
// neither well-typedness nor a diagnostic is asserted here: only that the
// declaration earns no bound and that no modeled operation is claimed for it.
func checkInvalidUTF8Call(t *testing.T, src, function string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("%s reports %s, want %s\n  reason: %s", function, got, boundUnknown, result.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused call")
	}
}

// TestBoundedUTF8Validators covers the accepted shapes: the string form, the
// plain []byte form with a cap read from a sibling constant, the same string
// form behind an aliased qualifier, and the byte form beside a second import
// that takes the modeled qualifier's name.
func TestBoundedUTF8Validators(t *testing.T) {
	t.Run("string validity rejection", func(t *testing.T) {
		checkUTF8Validator(t, utf8File(`"unicode/utf8"`, utf8StringValidator), "Safe", "ValidString")
	})
	t.Run("byte slice validity rejection", func(t *testing.T) {
		src := utf8File(`"unicode/utf8"`, "const limit = 64", utf8ByteValidator)
		checkUTF8Validator(t, src, "Safe", "Valid")
	})
	t.Run("aliased qualifier", func(t *testing.T) {
		if !strings.Contains(utf8StringValidator, "utf8.") {
			t.Fatalf("the reference validator does not name the qualifier: %s", utf8StringValidator)
		}
		aliased := strings.ReplaceAll(utf8StringValidator, "utf8.", "u.")
		checkUTF8Validator(t, utf8File(`u "unicode/utf8"`, aliased), "Safe", "ValidString")
	})
	t.Run("both imports", func(t *testing.T) {
		// The byte form behind the alias u while another import binds the
		// modeled name utf8 to encoding/json: the import flag is true, so only
		// the checker's binding of the qualifier the source spells accepts it,
		// and the other import stays used by the package-level blank.
		if !strings.Contains(utf8ByteValidator, "utf8.Valid(data)") {
			t.Fatalf("the byte validator does not name the validity call: %s", utf8ByteValidator)
		}
		src := decl(
			`import u "unicode/utf8"`,
			`import utf8 "encoding/json"`,
			"var _ = utf8.Valid",
			"const limit = 64",
			strings.Replace(utf8ByteValidator, "utf8.Valid(data)", "u.Valid(data)", 1),
		)
		checkUTF8Validator(t, src, "Safe", "Valid")
	})
}

// directUTF8Return is the direct-return shape: the cap guard followed by a
// single return of the modeled validity call on the input itself, behind an
// aliased import.
const directUTF8Return = `func Safe(text string) bool {
	if len(text) > 64 {
		return false
	}
	return u.ValidString(text)
}`

// TestBoundedUTF8DirectReturn covers the shape beside the scan: the cap guard
// followed by nothing but a return of the modeled validity call on the input
// itself. The positives cover the string and plain []byte forms, an aliased
// import, an upper cap, an exact cap and a zero cap; the refusals cover a
// variable cap, an operand that is not the input and the modeled qualifier
// bound to another package. The scan family's tests remain the authority for
// those shapes.
func TestBoundedUTF8DirectReturn(t *testing.T) {
	t.Run("string upper cap behind an alias", func(t *testing.T) {
		checkUTF8Validator(t, utf8File(`u "unicode/utf8"`, directUTF8Return), "Safe", "ValidString")
	})
	t.Run("byte slice exact cap", func(t *testing.T) {
		checkUTF8Validator(t, utf8File(`"unicode/utf8"`, "const limit = 64",
			`func Safe(data []byte) bool {
	if len(data) != limit {
		return false
	}
	return utf8.Valid(data)
}`), "Safe", "Valid")
	})
	t.Run("zero cap", func(t *testing.T) {
		checkUTF8Validator(t, utf8File(`"unicode/utf8"`,
			`func Safe(text string) bool {
	if len(text) != 0 {
		return false
	}
	return utf8.ValidString(text)
}`), "Safe", "ValidString")
	})
	t.Run("variable cap", func(t *testing.T) {
		checkUTF8Refusal(t, decl(`import "unicode/utf8"`, "var limit int",
			`func Safe(text string) bool {
	if len(text) > limit {
		return false
	}
	return utf8.ValidString(text)
}`), "Safe")
	})
	t.Run("operand that is not the input", func(t *testing.T) {
		checkUTF8Refusal(t, decl(`import "unicode/utf8"`, `var other = "0123456789abcdef"`,
			`func Safe(text string) bool {
	if len(text) > 64 {
		return false
	}
	return utf8.ValidString(other)
}`), "Safe")
	})
	t.Run("lookalike package path", func(t *testing.T) {
		checkUTF8Refusal(t, utf8File(`utf8 "encoding/json"`, "const limit = 64",
			`func Safe(data []byte) bool {
	if len(data) > limit {
		return false
	}
	return utf8.Valid(data)
}`), "Safe")
	})
	t.Run("two aliases of the modeled path", func(t *testing.T) {
		// Go accepts both imports of unicode/utf8 and both aliases bind, but
		// the file's import policy admits exactly one unambiguous qualifier,
		// so the direct form refuses the validator.
		checkUTF8Refusal(t, decl(`import u "unicode/utf8"`, `import v "unicode/utf8"`,
			"var _ = v.Valid", directUTF8Return), "Safe")
	})
}

// TestBoundedUTF8DirectReturnEvidence asserts the proof the direct-return form
// carries: the cap facts, the qualifier binding, the one returned call and the
// work of one validation, stated as constant setup plus linear work in the
// capped length. The shape holds no scan, so the proof names no pass, index or
// iteration and claims nothing the scan family's facts would carry.
func TestBoundedUTF8DirectReturnEvidence(t *testing.T) {
	result := checkUTF8Validator(t, utf8File(`u "unicode/utf8"`, directUTF8Return), "Safe", "ValidString")
	proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
	for _, phrase := range []string{
		"the package this file imports as unicode/utf8",
		"the return hands back ValidString",
		"its one argument is the input itself with no conversion and no ellipsis",
		"at most 64 bytes costs at most constant setup plus work linear in the length of that capped input",
		"including invalid and empty inputs",
		"Θ(1)",
	} {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the proof lacks %q:\n%s", phrase, proof)
		}
	}
	for _, phrase := range []string{"pass", "loop", "iteration", "index", "scan", "Θ(1 + "} {
		if strings.Contains(proof, phrase) {
			t.Errorf("the proof carries %q:\n%s", phrase, proof)
		}
	}
}

// TestBoundedUTF8Refusals covers the refusals of a well-typed fixture: the
// rejection in the wrong place, on the wrong operand, behind another package's
// qualifier, with an initializer, an else, extra work or another result, without
// its negation, and over a scan the family does not read. None of these states
// anything the rule admits, and each leaves the report claiming no modeled
// operation.
func TestBoundedUTF8Refusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			// The cap must be enforced before any other work.
			"validity before the cap",
			utf8File(`"unicode/utf8"`, `func Safe(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	if len(text) != 16 {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c < 0x20 {
			return false
		}
	}
	return true
}`),
		},
		{
			// The rejection belongs between the guard and the scan, not after it.
			"validity after the scan",
			utf8File(`"unicode/utf8"`, `func Safe(text string) bool {
	if len(text) != 16 {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c < 0x20 {
			return false
		}
	}
	if !utf8.ValidString(text) {
		return false
	}
	return true
}`),
		},
		{
			// A package variable of the same type is a different object.
			"other string as the argument",
			decl(`import "unicode/utf8"`, `var other = "0123456789abcdef"`,
				strings.Replace(utf8StringValidator, "ValidString(text)", "ValidString(other)", 1)),
		},
		{
			// A real package imported under the modeled name is not
			// unicode/utf8, and its Valid operation reads the same []byte
			// argument, so the source compiles while the path still refuses it.
			"lookalike package path",
			utf8File(`utf8 "encoding/json"`, "const limit = 64", utf8ByteValidator),
		},
		{
			// Both packages bound: the alias keeps unicode/utf8 in use while
			// the modeled name utf8 is bound to encoding/json, so the body's
			// unchanged call is still the lookalike's and a true bound-import
			// flag alone must not carry the validator.
			"lookalike with both packages bound",
			decl(`import u "unicode/utf8"`,
				`import utf8 "encoding/json"`,
				"var _ = u.Valid",
				"const limit = 64",
				utf8ByteValidator),
		},
		{"hidden initializer", validityBreak(t,
			"\tif !utf8.ValidString(text) {",
			"\tif _ = len(text); !utf8.ValidString(text) {")},
		{"rejection else", validityBreak(t,
			"\t\treturn false\n\t}\n\tfor i := 0",
			"\t\treturn false\n\t} else {\n\t\treturn false\n\t}\n\tfor i := 0")},
		{"rejection extra work", validityBreak(t,
			"\t\treturn false\n\t}\n\tfor i := 0",
			"\t\tprintln(\"bad input\")\n\t\treturn false\n\t}\n\tfor i := 0")},
		{"rejection returns true", validityBreak(t,
			"\tif !utf8.ValidString(text) {\n\t\treturn false",
			"\tif !utf8.ValidString(text) {\n\t\treturn true")},
		{"unnegated validity call", validityBreak(t,
			"!utf8.ValidString(text)",
			"utf8.ValidString(text)")},
		{"parenthesized negation", validityBreak(t,
			"\tif !utf8.ValidString(text) {",
			"\tif !(utf8.ValidString(text)) {")},
		{"unsupported scan step", validityBreak(t, "i++", "i += 2")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkUTF8Refusal(t, tc.src, "Safe")
		})
	}
	// A blank name has no callable binding, so the new form refuses it as the
	// modeled rules do.
	t.Run("blank declaration name", func(t *testing.T) {
		src := utf8File(`"unicode/utf8"`, strings.Replace(utf8StringValidator, "func Safe(", "func _(", 1))
		checkUTF8Refusal(t, src, "_")
	})
}

// TestBoundedUTF8InvalidCalls covers the calls this rule refuses that a real
// unicode/utf8 would also refuse. Each is labeled as intentionally invalid Go:
// with the import unloaded the checker resolves no member of it, so a wrong
// operation, a second argument or an ellipsis can pass the checker without a
// diagnostic, and the rule must refuse them on the shape alone.
func TestBoundedUTF8InvalidCalls(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{
			"Valid on a string input",
			utf8File(`"unicode/utf8"`,
				strings.Replace(utf8StringValidator, "utf8.ValidString(text)", "utf8.Valid(text)", 1)),
		},
		{
			"ValidString on a byte slice input",
			utf8File(`"unicode/utf8"`, "const limit = 64",
				strings.Replace(utf8ByteValidator, "utf8.Valid(data)", "utf8.ValidString(data)", 1)),
		},
		{
			"second argument",
			utf8File(`"unicode/utf8"`,
				strings.Replace(utf8StringValidator, "ValidString(text)", "ValidString(text, text)", 1)),
		},
		{
			"ellipsis",
			utf8File(`"unicode/utf8"`, "const limit = 64",
				strings.Replace(utf8ByteValidator, "utf8.Valid(data)", "utf8.Valid(data...)", 1)),
		},
		{
			"argument is a conversion",
			utf8File(`"unicode/utf8"`,
				strings.Replace(utf8StringValidator, "ValidString(text)", "ValidString([]byte(text))", 1)),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkInvalidUTF8Call(t, tc.src, "Safe")
		})
	}
}

// TestBoundedUTF8Evidence asserts what the proof states beside the cap facts: the
// binding of the qualifier, the one operation and argument the rule admits, the
// work one validation of the capped input can take — stated as constant setup
// plus linear work in the capped length, never as exact work or as a validation
// that stops early — and the fact that the rejection adds no pass. It never
// claims a bound that grows with the input.
func TestBoundedUTF8Evidence(t *testing.T) {
	safe := checkUTF8Validator(t, utf8File(`"unicode/utf8"`, utf8StringValidator), "Safe", "ValidString")
	proof := safe.Reason + " " + strings.Join(safe.Time.Evidence, " ")
	for _, phrase := range []string{
		"the package this file imports as unicode/utf8",
		"the selection names ValidString",
		"its one argument is the input itself with no conversion and no ellipsis",
		"at most 16 bytes costs at most constant setup plus work linear in the length of that capped input",
		"including invalid and empty inputs",
		"adds no pass to the passes the cap admits",
		"at most 16 passes",
		"Θ(1)",
	} {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the proof lacks %q:\n%s", phrase, proof)
		}
	}
	for _, phrase := range []string{
		"Θ(1 + ", "every pass", "all 16 passes",
		"one unit of work per byte", "invalid early", "invalid only at its last byte", "costs less",
	} {
		if strings.Contains(proof, phrase) {
			t.Errorf("the proof carries %q:\n%s", phrase, proof)
		}
	}

	over := checkUTF8Validator(t,
		utf8File(`"unicode/utf8"`, "const limit = 64", utf8ByteValidator), "Safe", "Valid")
	proof = over.Reason + " " + strings.Join(over.Time.Evidence, " ")
	for _, phrase := range []string{"the selection names Valid", "at most 64 bytes", "at most 64 passes"} {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the byte form's proof lacks %q:\n%s", phrase, proof)
		}
	}
}

// TestBoundedUTF8LeavesLocalFactsUnchanged asserts the rule classifies the whole
// declaration and nothing else: the cap guard, the validity rejection and the scan
// keep their own unknown results inside the fixture that earns the bound, so no
// isolated call or loop gains a proof of its own.
func TestBoundedUTF8LeavesLocalFactsUnchanged(t *testing.T) {
	src := utf8File(`"unicode/utf8"`, utf8StringValidator)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	if got := describeBound(declarationOf(t, report, "Safe")); got != conditionalBound {
		t.Fatalf("the declaration reports %s, want %s", got, conditionalBound)
	}
	for _, anchor := range []string{"if len(text) != 16", "if !utf8.ValidString(text)", "for i := 0"} {
		stmt := findResult(t, report, src, analysis.TargetStatement, anchor)
		if stmt == nil {
			t.Fatalf("no statement result at %q", anchor)
		}
		if got := describeBound(*stmt); got != boundUnknown {
			t.Errorf("the statement %q reports %s, want it to stay unknown", anchor, got)
		}
	}
}

// TestBoundedUTF8IsolatedCallStaysUnknown asserts the rule grants nothing outside
// a whole validator: in a file that imports unicode/utf8, an isolated call of the
// operation earns no bound of its own and sets no modeled flag, while a validator
// with no rejection keeps the bound and the single len precondition it had before
// this rule grew the optional rejection.
func TestBoundedUTF8IsolatedCallStaysUnknown(t *testing.T) {
	src := decl(`import "unicode/utf8"`,
		"func Checked(text string) bool { return utf8.ValidString(text) }",
		hexValidator)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	isolated := declarationOf(t, report, "Checked")
	if got := describeBound(isolated); got != boundUnknown {
		t.Errorf("the isolated call's declaration reports %s, want %s\n  reason: %s",
			got, boundUnknown, isolated.Reason)
	}
	call := findResult(t, report, src, analysis.TargetExpression, "utf8.ValidString(text)")
	if call == nil {
		t.Fatal("the report holds no expression result at the isolated call")
	}
	if got := describeBound(*call); got != boundUnknown {
		t.Errorf("the isolated call reports %s, want %s\n  reason: %s", got, boundUnknown, call.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for an isolated call")
	}
	plain := declarationOf(t, report, "Safe")
	if got := describeBound(plain); got != conditionalBound {
		t.Fatalf("the validator reports %s, want %s\n  reason: %s", got, conditionalBound, plain.Reason)
	}
	if len(plain.Time.Assumptions) != 1 || plain.Time.Assumptions[0] != boundedLenAssumption {
		t.Errorf("the validator lists assumptions %v, want exactly [%s]",
			plain.Time.Assumptions, boundedLenAssumption)
	}
}
