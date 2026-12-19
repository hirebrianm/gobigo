package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The bounded byte validator family enforces a fixed cap before a bounded
// scan, which makes the whole declaration conditional Θ(1) even though the
// scan alone has no constant bound. Each fixture below pairs one change to
// the reference shape with the outcome the rules must produce. The near
// misses matter as much as the positives: a rule that silently widened would
// still pass the positives alone.

// boundedLenAssumption is the one precondition a bounded validator's bound
// carries in file mode.
const boundedLenAssumption = "the predeclared len is not shadowed by a declaration in another file of the " +
	"same package, which this analysis cannot read"

// boundedPackageLenAssumption is that precondition as package mode restates it.
const boundedPackageLenAssumption = "no file outside the checked set shadows the predeclared len"

// hexValidator is the reference shape: a len(s) != K cap test, the canonical
// indexed scan over the same input, one fresh byte read per pass, and one
// rejection that tests that byte against fixed literals.
const hexValidator = `func Safe(text string) bool {
	if len(text) != 16 {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}`

// byteValidator is the []byte form with a len(s) > K cap test, no fresh
// local, and its input reads inline in the rejection.
const byteValidator = `func Over(data []byte) bool {
	if len(data) > 8 {
		return false
	}
	for i := 0; i < len(data); i++ {
		if data[i] < '0' || data[i] > '9' {
			return false
		}
	}
	return true
}`

// validatorFunction builds the reference shape around one cap test: the test
// before the scan, the canonical indexed scan over the input, one fresh byte
// read per pass, one rejection of that byte below '0', and a closing return
// of the predeclared true.
func validatorFunction(capTest string) string {
	return "func Safe(text string) bool {\n" +
		"\tif " + capTest + " {\n" +
		"\t\treturn false\n" +
		"\t}\n" +
		"\tfor i := 0; i < len(text); i++ {\n" +
		"\t\tc := text[i]\n" +
		"\t\tif c < '0' {\n" +
		"\t\t\treturn false\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\treturn true\n}"
}

// validatorSource wraps validatorFunction in a package clause.
func validatorSource(capTest string) string {
	return decl(validatorFunction(capTest))
}

// nearMissBase is the accepted reference shape the near-miss fixtures break:
// one len(text) != 16 cap test, the canonical indexed scan, one fresh byte
// read per pass, and one rejection of that byte below '0'.
var nearMissBase = validatorFunction("len(text) != 16")

// nearMiss derives one near-miss fixture by replacing exactly one fragment of
// the base validator with the break. It fails when the fragment is absent, so
// a fixture cannot silently collapse into the base shape it is meant to break.
func nearMiss(t *testing.T, from, to string) string {
	t.Helper()
	if !strings.Contains(nearMissBase, from) {
		t.Fatalf("the base validator does not contain %q", from)
	}
	return decl(strings.Replace(nearMissBase, from, to, 1))
}

// checkBoundedValidator asserts one well-typed validator fixture earns the
// conditional constant bound: the exact bound and certainty, the single len
// assumption, evidence, and no fact outside the time bound.
func checkBoundedValidator(t *testing.T, src, function string) analysis.Result {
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
	if len(result.Time.Assumptions) != 1 || result.Time.Assumptions[0] != boundedLenAssumption {
		t.Errorf("assumptions = %v, want exactly [%s]", result.Time.Assumptions, boundedLenAssumption)
	}
	if len(result.Time.Evidence) == 0 {
		t.Error("a supported bound carries no evidence")
	}
	if carriesAForeignFact(result) {
		t.Error("the declaration claims a fact outside its time bound")
	}
	return result
}

// TestBoundedBytesValidators covers the accepted shapes: the reference hex
// validator, the []byte form with a greater-than cap test and inline reads,
// each remaining accepted spelling of the cap test, a zero cap, sibling
// constants of both kinds, a negated and reversed predicate, and the inline
// single comparison.
func TestBoundedBytesValidators(t *testing.T) {
	t.Run("hex example", func(t *testing.T) {
		checkBoundedValidator(t, decl(hexValidator), "Safe")
	})
	t.Run("byte slice over cap", func(t *testing.T) {
		checkBoundedValidator(t, decl(byteValidator), "Over")
	})
	for _, tc := range []struct{ name, capTest string }{
		{"reversed equality cap", "16 != len(text)"},
		{"reversed greater cap", "16 < len(text)"},
		{"zero cap", "len(text) != 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkBoundedValidator(t, validatorSource(tc.capTest), "Safe")
		})
	}
	t.Run("sibling untyped constant", func(t *testing.T) {
		checkBoundedValidator(t, decl("const MaxLen = 16", validatorFunction("len(text) != MaxLen")), "Safe")
	})
	t.Run("sibling typed constant", func(t *testing.T) {
		checkBoundedValidator(t, decl("const MaxHex int = 16", validatorFunction("len(text) != MaxHex")), "Safe")
	})
	t.Run("negated and reversed predicate", func(t *testing.T) {
		checkBoundedValidator(t, decl(`func Safe(text string) bool {
	if len(text) != 16 {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if !(c == 'x') && 'z' > c {
			return false
		}
	}
	return true
}`), "Safe")
	})
	t.Run("inline single comparison", func(t *testing.T) {
		checkBoundedValidator(t, decl(`func Check(text string) bool {
	if len(text) != 16 {
		return false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' {
			return false
		}
	}
	return true
}`), "Check")
	})
}

// TestBoundedBytesNearMisses covers the refusals. Every fixture below is well
// typed and states nothing the family accepts: a cap test that admits
// unbounded lengths or refuses the bounded inputs, a cap that is not a fixed
// constant, work the body hides, a byte read through another object or index,
// a fresh read that shadows the parameter or the index, and every signature
// the family does not cover. The guard and body fixtures are targeted breaks
// of one base validator, so each names exactly the fragment it breaks.
func TestBoundedBytesNearMisses(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"less-than cap", validatorSource("len(text) < 16")},
		{"greater-or-equal cap", validatorSource("len(text) >= 16")},
		{"less-or-equal cap", validatorSource("len(text) <= 16")},
		{"equality cap", validatorSource("len(text) == 16")},
		{"reversed equality cap", validatorSource("16 == len(text)")},
		{"reversed greater cap", validatorSource("16 > len(text)")},
		{"variable cap", decl("var limit = 16", validatorFunction("len(text) != limit"))},
		{"computed cap", validatorSource("len(text) != 8*2")},
		{"other length operand", validatorSource(`len(text) != len("0123456789abcdef")`)},
		{"negative constant cap", decl("const Neg = -1", validatorFunction("len(text) != Neg"))},
		{"float constant cap", decl("const K = 3.0", validatorFunction("len(text) != K"))},
		{"complex constant cap", decl("const K = 3+0i", validatorFunction("len(text) != K"))},
		{"guard else", nearMiss(t,
			"\t\treturn false\n\t}\n\tfor i := 0",
			"\t\treturn false\n\t} else {\n\t\treturn false\n\t}\n\tfor i := 0")},
		{"guard initializer", nearMiss(t,
			"\tif len(text) != 16 {\n\t\treturn false",
			"\tif n := len(text); n != 16 {\n\t\treturn false")},
		{"guard returns true", nearMiss(t,
			"\t\treturn false\n\t}\n\tfor i := 0",
			"\t\treturn true\n\t}\n\tfor i := 0")},
		{"closing returns false", nearMiss(t,
			"\treturn true\n}",
			"\treturn false\n}")},
		{"guard does extra work", nearMiss(t,
			"\t\treturn false\n\t}\n\tfor i := 0",
			"\t\tprintln(\"bad length\")\n\t\treturn false\n\t}\n\tfor i := 0")},
		{"extra leading statement", nearMiss(t,
			"\tif len(text) != 16 {",
			"\t_ = len(text)\n\tif len(text) != 16 {")},
		{"rejection initializer", nearMiss(t,
			"\t\tif c < '0' {",
			"\t\tif b := c; b < '0' {")},
		{"rejection else", nearMiss(t,
			"\t\tif c < '0' {\n\t\t\treturn false\n\t\t}",
			"\t\tif c < '0' {\n\t\t\treturn false\n\t\t} else {\n\t\t\treturn false\n\t\t}")},
		{"rejection returns true", nearMiss(t,
			"\t\tif c < '0' {\n\t\t\treturn false",
			"\t\tif c < '0' {\n\t\t\treturn true")},
		{"loop mutates the byte", nearMiss(t,
			"\t\tc := text[i]\n\t\tif c < '0' {",
			"\t\tc := text[i]\n\t\tc = '0'\n\t\tif c < '0' {")},
		{"extra loop statement", nearMiss(t,
			"\t\tc := text[i]\n",
			"\t\tc := text[i]\n\t\tc++\n")},
		{"index arithmetic read", nearMiss(t,
			"\t\tc := text[i]\n",
			"\t\tc := text[i+1]\n")},
		{"shadowed parameter read", nearMiss(t,
			"\t\tc := text[i]\n",
			"\t\ttext := \"0123456789abcdef\"\n\t\tc := text[i]\n")},
		{"fresh read named as parameter", nearMiss(t,
			"\t\tc := text[i]\n\t\tif c < '0' {",
			"\t\ttext := text[i]\n\t\tif text < '0' {")},
		{"fresh read named as index", nearMiss(t,
			"\t\tc := text[i]\n\t\tif c < '0' {",
			"\t\ti := text[i]\n\t\tif i < '0' {")},
		{"arithmetic in predicate", nearMiss(t,
			"\t\tif c < '0' {",
			"\t\tif c-'0' < 10 {")},
		{"mixed predicate operands", nearMiss(t,
			"\t\tif c < '0' {",
			"\t\tif c < '0' || text[i] < 'a' {")},
		{"literal index read", nearMiss(t,
			"\t\tc := text[i]\n\t\tif c < '0' {",
			"\t\tif text[0] < '0' {")},
		{"unrelated operand", nearMiss(t,
			"\t\tc := text[i]\n\t\tif c < '0' {",
			"\t\tif i < 5 {")},
		{"hidden call in predicate", decl(`func isLower(b byte) bool {
	return b >= 'a'
}

func Safe(text string) bool {
	if len(text) != 16 {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if isLower(c) {
			return false
		}
	}
	return true
}`)},
		{"second parameter", nearMiss(t,
			"func Safe(text string) bool {",
			"func Safe(text string, flag bool) bool {")},
		{"named result", nearMiss(t,
			"func Safe(text string) bool {",
			"func Safe(text string) (ok bool) {")},
		{"integer result", decl(`func Safe(text string) int {
	if len(text) != 16 {
		return 0
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c < '0' {
			return 0
		}
	}
	return 1
}`)},
		{"blank parameter", decl(`func Safe(_ string) bool {
	if len("ab") != 16 {
		return false
	}
	for i := 0; i < len("ab"); i++ {
		if "ab"[i] < '0' {
			return false
		}
	}
	return true
}`)},
		{"cap operand on slice", decl(`func Safe(data []byte) bool {
	if len(data) != cap(data) {
		return false
	}
	for i := 0; i < len(data); i++ {
		if data[i] < '0' {
			return false
		}
	}
	return true
}`)},
		{"array input", decl(`func Safe(data [16]byte) bool {
	if len(data) != 16 {
		return false
	}
	for i := 0; i < len(data); i++ {
		if data[i] < '0' {
			return false
		}
	}
	return true
}`)},
		{"method receiver", decl(`type wrapper struct {
	text string
}

func (w wrapper) Safe() bool {
	if len(w.text) != 16 {
		return false
	}
	for i := 0; i < len(w.text); i++ {
		if w.text[i] < '0' {
			return false
		}
	}
	return true
}`)},
		{"defined slice type", decl(`type Bytes []byte

func Safe(data Bytes) bool {
	if len(data) != 8 {
		return false
	}
	for i := 0; i < len(data); i++ {
		if data[i] < '0' {
			return false
		}
	}
	return true
}`)},
		{"alias byte slice", decl(`type Bytes = []byte

func Safe(data Bytes) bool {
	if len(data) != 8 {
		return false
	}
	for i := 0; i < len(data); i++ {
		if data[i] < '0' {
			return false
		}
	}
	return true
}`)},
		{"alias string", decl(`type Text = string

func Safe(text Text) bool {
	if len(text) != 16 {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c < '0' {
			return false
		}
	}
	return true
}`)},
		{"shadowed len", decl(`func len(s string) int {
	return 0
}

func Safe(text string) bool {
	if len(text) != 16 {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c < '0' {
			return false
		}
	}
	return true
}`)},
		{"generic declaration", decl(`func Safe[T ~[]byte](data T) bool {
	if len(data) != 16 {
		return false
	}
	for i := 0; i < len(data); i++ {
		if data[i] < '0' {
			return false
		}
	}
	return true
}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, "Safe")
		})
	}
}

// TestBoundedBytesDiagnosticsStayUnknown covers the fixtures the checker
// refuses outright: the diagnostic comes first, and the declaration then
// reports an unknown bound. The overflowing constants cannot type-check
// against an int length, an unresolved name resolves to no object, cap does
// not apply to a string, and a string literal is not a byte.
func TestBoundedBytesDiagnosticsStayUnknown(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"overflowing literal", decl(validatorFunction("len(text) != 99999999999999999999"))},
		{"overflowing sibling constant", decl("const Big = 99999999999999999999",
			validatorFunction("len(text) != Big"))},
		{"unresolved operand", decl(validatorFunction("len(text) != missing"))},
		{"cap operand on string", decl(validatorFunction("len(text) != cap(text)"))},
		{"string literal in predicate", decl(`func Safe(text string) bool {
	if len(text) != 16 {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c < "0" {
			return false
		}
	}
	return true
}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardIllTyped(t, tc.src, "Safe")
		})
	}
}

// TestBoundedBytesLeavesLocalFactsUnchanged asserts the rule classifies the
// whole declaration and nothing else: the cap guard and the scan keep their
// own unknown results inside the fixture that earns the bound.
func TestBoundedBytesLeavesLocalFactsUnchanged(t *testing.T) {
	src := decl(hexValidator)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	if got := describeBound(declarationOf(t, report, "Safe")); got != conditionalBound {
		t.Fatalf("the declaration reports %s, want %s", got, conditionalBound)
	}
	for _, anchor := range []string{"if len(text) != 16", "for i := 0"} {
		stmt := findResult(t, report, src, analysis.TargetStatement, anchor)
		if stmt == nil {
			t.Fatalf("no statement result at %q", anchor)
		}
		if got := describeBound(*stmt); got != boundUnknown {
			t.Errorf("the statement %q reports %s, want it to stay unknown", anchor, got)
		}
	}
}

// TestBoundedBytesKeepsPriorLoopBehavior asserts the new lift leaves the
// earlier indexed-sum proof untouched: a sum in the same file keeps its
// conditional linear bound while the validator keeps its conditional constant
// bound.
func TestBoundedBytesKeepsPriorLoopBehavior(t *testing.T) {
	src := decl(`func Total(data []int) int {
	total := 0
	for i := 0; i < len(data); i++ {
		total += data[i]
	}
	return total
}`, hexValidator)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	total := declarationOf(t, report, "Total")
	if got := describeBound(total); got != "Θ(1 + n)/conditional" {
		t.Errorf("the indexed sum reports %s, want its prior conditional linear bound\n  reason: %s",
			got, total.Reason)
	}
	if got := describeBound(declarationOf(t, report, "Safe")); got != conditionalBound {
		t.Errorf("the validator reports %s, want %s", got, conditionalBound)
	}
}

// TestBoundedBytesPackageModeCarriesTheLenAssumption asserts package mode
// keeps the same bound and restates the one precondition for the checked set
// of files. A sibling file can hold the cap constant, which the bound reads
// across files, or really shadow len, which the proof refuses. Both file
// orders behave the same.
func TestBoundedBytesPackageModeCarriesTheLenAssumption(t *testing.T) {
	const capValidator = `func Safe(text string) bool {
	if len(text) != MaxLen {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c < '0' {
			return false
		}
	}
	return true
}`
	const lenShadow = "func len(s string) int { return 0 }"
	for _, tc := range []struct {
		name         string
		validator    string
		sibling      string
		siblingFirst bool
		bound        string
	}{
		{"helper sibling", hexValidator, "func Helper(n int) int { return n }", false, conditionalBound},
		{"sibling constant, validator first", capValidator, "const MaxLen = 16", false, conditionalBound},
		{"sibling constant, sibling first", capValidator, "const MaxLen = 16", true, conditionalBound},
		{"shadowed len, validator first", hexValidator, lenShadow, false, boundUnknown},
		{"shadowed len, sibling first", hexValidator, lenShadow, true, boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			validator, sibling := packageInput("validator.go", tc.validator), packageInput("sibling.go", tc.sibling)
			snapshots := []source.Snapshot{validator, sibling}
			if tc.siblingFirst {
				snapshots = []source.Snapshot{sibling, validator}
			}
			files, set := syntax.DiscoverTogether(snapshots)
			var safe analysis.Result
			found := false
			for _, report := range packageReports(t, files, set) {
				for _, result := range report.Results {
					if result.Kind == analysis.TargetFunction && result.Name == "Safe" {
						safe, found = result, true
					}
				}
			}
			if !found {
				t.Fatal("no declaration result for Safe")
			}
			if got := describeBound(safe); got != tc.bound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, tc.bound, safe.Reason)
			}
			if tc.bound == conditionalBound {
				if len(safe.Time.Assumptions) != 1 || safe.Time.Assumptions[0] != boundedPackageLenAssumption {
					t.Errorf("assumptions = %v, want exactly [%s]", safe.Time.Assumptions, boundedPackageLenAssumption)
				}
			} else if len(safe.Time.Assumptions) != 0 {
				t.Errorf("an unknown bound lists assumptions: %v", safe.Time.Assumptions)
			}
		})
	}
}

// TestBoundedBytesEvidence asserts what the proof states: bytes, the cap, at
// most K passes with the early return, the index and the bounds check of one
// pass, the fixed reads and predicate of a pass, and the constant cost of the
// whole declaration even at zero bytes. It never claims that every admitted
// pass runs, and it never grows the bound.
func TestBoundedBytesEvidence(t *testing.T) {
	safe := checkBoundedValidator(t, decl(hexValidator), "Safe")
	proof := safe.Reason + " " + strings.Join(safe.Time.Evidence, " ")
	for _, phrase := range []string{
		"count of bytes",
		"whose length differs from 16 bytes",
		"exactly 16 bytes",
		"at most 16 passes",
		"returns false immediately",
		"can stop earlier",
		"advances by one each pass",
		"in bounds",
		"a fixed number of possible reads of the current byte and a fixed predicate",
		"even at zero bytes",
		"Θ(1)",
	} {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the proof lacks %q:\n%s", phrase, proof)
		}
	}
	for _, phrase := range []string{"all 16 passes", "every pass", "Θ(1 + "} {
		if strings.Contains(proof, phrase) {
			t.Errorf("the proof carries %q:\n%s", phrase, proof)
		}
	}

	over := checkBoundedValidator(t, decl(byteValidator), "Over")
	proof = over.Reason + " " + strings.Join(over.Time.Evidence, " ")
	for _, phrase := range []string{
		"longer than 8 bytes",
		"at most 8 bytes",
		"at most 8 passes",
		"can stop earlier",
		"even at zero bytes",
	} {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the proof lacks %q:\n%s", phrase, proof)
		}
	}
	for _, phrase := range []string{"all 8 passes", "every pass", "Θ(1 + "} {
		if strings.Contains(proof, phrase) {
			t.Errorf("the proof carries %q:\n%s", phrase, proof)
		}
	}
}
