package analysis_test

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// stringCounterFile holds one fixture per supported and refused shape of the full
// string counters: the indexed byte count over the built-in len, the guarded byte
// and rune counts, and the near misses each shape refuses. Every fixture here is
// well-typed, so each refusal rests on the shape and never on a checker problem;
// the overflow literals that cannot compile live in stringCounterOverflowFile.
// Each shape lives on one line so the shape it pins is readable at a glance.
const stringCounterFile = `package demo

type MyString string

var total int
var target byte

func ByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; return n }
func VarByteCount(s string) int { var n int; for i := 0; i < len(s); i++ { n++ }; return n }
func AddedByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { n = 1 + n }; return n }
func SymbolN(s string) int { c := 0; for i := 0; i < len(s); i++ { c++ }; return c }
func OwnsByteSymbol(n string) int { c := 0; for i := 0; i < len(n); i++ { c++ }; return c }
func GuardedByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i] == 'x' { n++ } }; return n }
func ReversedByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { if 'x' == s[i] { n++ } }; return n }
func NumericByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i] == 120 { n++ } }; return n }
func MaxByteLiteral(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i] == 255 { n++ } }; return n }
func NamedIndexedLocalCounter(s string) (c int) { n := 0; for i := 0; i < len(s); i++ { n++ }; return n }
func RuneMatchCount(s string) int { n := 0; for _, r := range s { if r == 'x' { n++ } }; return n }
func ReversedRuneCount(s string) int { n := 0; for _, r := range s { if 'x' == r { n++ } }; return n }
func NumericRuneCount(s string) int { n := 0; for _, r := range s { if r == 120 { n++ } }; return n }
func MaxRuneLiteral(s string) int { n := 0; for _, r := range s { if r == 1114111 { n++ } }; return n }
func NamedRuneMatch(s string) (c int) { for _, r := range s { if r == 'x' { c++ } }; return }

func InclusiveByteCount(s string) int { n := 0; for i := 0; i <= len(s); i++ { n++ }; return n }
func StridedByteCount(s string) int { n := 0; for i := 0; i < len(s); i += 2 { n++ }; return n }
func ExtraStep(s string) int { n := 0; for i := 0; i < len(s); i++ { n++; n++ }; return n }
func ExtraWrite(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; total++; return n }
func GuardElse(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i] == 'x' { n++ } else { n-- } }; return n }
func GuardInit(s string) int { n := 0; for i := 0; i < len(s); i++ { if c := s[i]; c == 'x' { n++ } }; return n }
func DynamicByte(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i] == target { n++ } }; return n }
func DynamicRune(s string) int { n := 0; for _, r := range s { if r == rune(target) { n++ } }; return n }
func AddsByte(s string) int { n := 0; for i := 0; i < len(s); i++ { n += int(s[i]) }; return n }
func MismatchedGuard(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i+1-1] == 'x' { n++ } }; return n }
func BothTaken(s string) int { n := 0; for m := 0; m < len(s); m++ { n++ }; return n }
func RangeBothTaken(s string) int { n := 0; for _, m := range s { if m == 'x' { n++ } }; return n }
func KeyedByteCount(s string) int { n := 0; for i := range s { if s[i] == 'x' { n++ } }; return n }
func WritesRune(s string) int { n := 0; for _, r := range s { if r == 'x' { n++; r = 0 } }; return n }
func NotEquality(s string) int { n := 0; for _, r := range s { if r != 'x' { n++ } }; return n }
func WrongTypeCount(s MyString) int { n := 0; for i := 0; i < len(s); i++ { n++ }; return n }
func WrongTypeMatch(s MyString) int { n := 0; for _, r := range s { if r == 'x' { n++ } }; return n }
func BlankMatch(s string) (_ int) { for _, r := range s { if r == 'x' { total++ } }; return }
func NamedByteCount(s string) (c int) { for i := 0; i < len(s); i++ { c++ }; return }
func ShadowedRune(s string) int { n := 0; for _, s := range s { if s == 'x' { n++ } }; return n }
`

// stringCounterOverflowFile holds the two overflow controls the main file cannot
// hold: a literal the byte and rune operands cannot represent never compiles, so
// these refusals rest on the checker's own problem report, while the well-typed
// MaxByteLiteral and MaxRuneLiteral controls pin that an in-range literal is
// admitted.
const stringCounterOverflowFile = `package demo

func OverflowByte(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i] == '界' { n++ } }; return n }
func OverflowRune(s string) int { n := 0; for _, r := range s { if r == 3000000000 { n++ } }; return n }
`

// A declaration that never hands its counter back proves no count, whatever the
// loop runs: the closing statement has to return the counter. The counter forms
// refuse a blank function name, which provides no callable binding, beside it;
// the unbound range keeps its original behavior under that name, pinned in
// stringCounterBlankNameFile. The slow callee keeps the wrong-return controls
// well-typed; nothing here executes.
const stringCounterWrongReturnFile = `package demo

func slow(s string) int { return slow(s) }

func PanicByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; panic("x") }
func ZeroByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; return 0 }
func SlowByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; return slow(s) }
func PanicRuneCount(s string) int { n := 0; for _, r := range s { if r == 'x' { n++ } }; panic("x") }
func ZeroRuneCount(s string) int { n := 0; for _, r := range s { if r == 'x' { n++ } }; return 0 }
func SlowRuneCount(s string) int { n := 0; for _, r := range s { if r == 'x' { n++ } }; return slow(s) }
func PanicGuardedByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i] == 'x' { n++ } }; panic("x") }
func ZeroGuardedByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i] == 'x' { n++ } }; return 0 }
func _(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; return n }
`

// stringCounterBlankNameFile pins the blank-name boundary: the unbound range keeps
// the behavior it had before the counter forms and stays established under a blank
// function name, while the two counter forms added beside it refuse that name.
const stringCounterBlankNameFile = `package demo

func _(text string) int { count := 0; for range text { count++ }; return count }
func _(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; return n }
func _(s string) (c int) { for _, r := range s { if r == 'x' { c++ } }; return }
`

// A user-defined len resolves to the declaration, not the built-in, so the indexed
// proof refuses the shape however the name is bound.
const stringCounterUserLenFile = `package demo

func len(x string) int { return 0 }

func ByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; return n }
`

// A package-level declaration of a predeclared name shadows it for the whole file,
// so the parameter and result identity gates are pinned by a fixture of their own.
const stringCounterTypeShadowFile = `package demo

type string map[int]int

func ByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; return n }
`

// loopResult returns the one loop-statement result of a declaration, matching by the
// node kind so a missing loop cannot borrow another statement's proof.
func loopResult(t *testing.T, report analysis.Report, decl analysis.Result, kind string) analysis.Result {
	t.Helper()
	for _, result := range report.Results {
		matches := false
		switch kind {
		case "for":
			_, matches = result.Target.Node.(*ast.ForStmt)
		case "range":
			_, matches = result.Target.Node.(*ast.RangeStmt)
		}
		if matches && result.Target.Func == decl.Target {
			return result
		}
	}
	t.Fatalf("%s: no %s statement result", decl.Name, kind)
	return analysis.Result{}
}

// TestStringIndexedCountsStayConditionalInIsolation covers the indexed byte counters
// in a single-file analysis, where nothing attests the completeness of the checked
// set: the loop and the declaration both stay conditional on the one named len
// premise, neither carries a storage record, and only the exact all-byte count
// explains the built-in that returns the same value in constant time.
func TestStringIndexedCountsStayConditionalInIsolation(t *testing.T) {
	report, _ := analyzeSource(t, stringCounterFile)
	for _, tc := range []struct {
		name, parameter, symbol string
		guarded                 bool
	}{
		{"ByteCount", "s", "m", false}, {"VarByteCount", "s", "m", false},
		{"AddedByteCount", "s", "m", false}, {"SymbolN", "s", "n", false},
		{"OwnsByteSymbol", "n", "m", false}, {"NamedIndexedLocalCounter", "s", "m", false},
		{"GuardedByteCount", "s", "m", true}, {"ReversedByteCount", "s", "m", true},
		{"NumericByteCount", "s", "m", true}, {"MaxByteLiteral", "s", "m", true},
	} {
		decl := declarationOf(t, report, tc.name)
		dim := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol,
			Definition: tc.symbol + " = len(" + tc.parameter + ") in bytes"}
		if describeBound(decl) != "Θ(1 + "+tc.symbol+")/conditional" || decl.Time.Dimension != dim ||
			len(decl.Time.Assumptions) != 1 ||
			!strings.Contains(decl.Time.Assumptions[0], "another file of the same package") {
			t.Errorf("%s: %s, dimension %+v, assumptions %q", tc.name, describeBound(decl),
				decl.Time.Dimension, decl.Time.Assumptions)
		}
		if decl.Space != nil {
			t.Errorf("%s: an unresolved declaration states storage: %+v", tc.name, *decl.Space)
		}
		loop := loopResult(t, report, decl, "for")
		if describeBound(loop) != "Θ(1 + "+tc.symbol+")/conditional" || len(loop.Time.Assumptions) != 1 {
			t.Errorf("%s loop: %s, assumptions %q", tc.name, describeBound(loop), loop.Time.Assumptions)
		}
		if loop.Space != nil {
			t.Errorf("%s loop: carries a storage record", tc.name)
		}
		text := decl.Reason + " " + strings.Join(decl.Time.Evidence, " ") + " " +
			loop.Reason + " " + strings.Join(loop.Time.Evidence, " ")
		for _, part := range []string{"byte steps", "cannot wrap"} {
			if !strings.Contains(text, part) {
				t.Errorf("%s: proof evidence missing %q in %s", tc.name, part, text)
			}
		}
		if tc.guarded {
			if !strings.Contains(text, "at most one increment") {
				t.Errorf("%s: guarded proof evidence missing the at-most-one clause in %s", tc.name, text)
			}
			if strings.Contains(text, "returns in constant time") {
				t.Errorf("%s: guarded proof carries the built-in len advice: %s", tc.name, text)
			}
		} else if !strings.Contains(text, "returns in constant time") {
			t.Errorf("%s: proof evidence missing the built-in len explanation in %s", tc.name, text)
		}
	}
}

// TestStringMatchedCountsAreEstablishedInIsolation covers the guarded range counters,
// which read no built-in and so stay established even in a single-file analysis,
// with the rune step range distinct from the indexed form's byte steps.
func TestStringMatchedCountsAreEstablishedInIsolation(t *testing.T) {
	report, _ := analyzeSource(t, stringCounterFile)
	for _, tc := range []struct {
		name, parameter, symbol string
	}{
		{"RuneMatchCount", "s", "m"}, {"ReversedRuneCount", "s", "m"}, {"NumericRuneCount", "s", "m"},
		{"MaxRuneLiteral", "s", "m"}, {"NamedRuneMatch", "s", "n"},
	} {
		decl := declarationOf(t, report, tc.name)
		dim := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol,
			Definition: tc.symbol + " = len(" + tc.parameter + ") in bytes"}
		if describeBound(decl) != "Θ(1 + "+tc.symbol+")/established" || decl.Time.Dimension != dim ||
			len(decl.Time.Assumptions) != 0 {
			t.Errorf("%s: %s, dimension %+v, assumptions %q", tc.name, describeBound(decl),
				decl.Time.Dimension, decl.Time.Assumptions)
		}
		text := decl.Reason + " " + strings.Join(decl.Time.Evidence, " ")
		for _, part := range []string{"one and four bytes", "invalid UTF-8", "at most one increment"} {
			if !strings.Contains(text, part) {
				t.Errorf("%s: declaration evidence missing %q in %s", tc.name, part, text)
			}
		}
		if strings.Contains(text, "returns in constant time") {
			t.Errorf("%s: the ranged proof rests on no len, yet carries its advice: %s", tc.name, text)
		}
		loop := loopResult(t, report, decl, "range")
		if describeBound(loop) != "Θ(1 + "+tc.symbol+")/established" || len(loop.Time.Assumptions) != 0 {
			t.Errorf("%s loop: %s, assumptions %q", tc.name, describeBound(loop), loop.Time.Assumptions)
		}
		if loop.Space != nil {
			t.Errorf("%s loop: carries the storage record the proof attaches to the declaration alone", tc.name)
		}
		requireLoopReuseSpace(t, "func "+tc.name, decl.Space, "bounded decoder state")
	}
}

// TestStringCountersRefuseNearMisses keeps every refused shape unknown, with the
// reason the shape itself names: an inclusive limit, a strided post, extra writes,
// a guard with init or else, a dynamic literal, a mismatched index, an occupied
// symbol pair, a keyed or unbound header, a written range variable, another
// operator, a named-type parameter, a blank result, a rune shadowing the parameter
// and the named-result indexed form.
func TestStringCountersRefuseNearMisses(t *testing.T) {
	report, _ := analyzeSource(t, stringCounterFile)
	if report.IllTyped {
		t.Fatalf("the well-typed fixture reports checker problems: %v", report.TypeErrors)
	}
	for _, anchor := range []string{
		"func InclusiveByteCount", "func StridedByteCount", "func ExtraStep", "func ExtraWrite",
		"func GuardElse", "func GuardInit", "func DynamicByte", "func DynamicRune",
		"func AddsByte", "func MismatchedGuard",
		"func BothTaken", "func RangeBothTaken", "func KeyedByteCount", "func WritesRune",
		"func NotEquality", "func WrongTypeCount", "func WrongTypeMatch", "func BlankMatch",
		"func NamedByteCount", "func ShadowedRune",
	} {
		result := declarationOf(t, report, strings.TrimPrefix(anchor, "func "))
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				anchor, got, result.Reason)
		}
		if result.Space != nil {
			t.Errorf("%s: declaration states storage from a rule that did not apply: %+v", anchor, *result.Space)
		}
	}
}

// TestStringCountersRefuseOverflowLiterals pins the two overflow controls the main
// file cannot hold: a byte and a rune literal the operands cannot represent never
// compiles, so the fixture reports checker problems and each refusal rests on the
// checker's own problem report. The well-typed MaxByteLiteral and MaxRuneLiteral
// controls in the main file pin that an in-range literal is admitted, so the
// overflow controls stay distinct from them.
func TestStringCountersRefuseOverflowLiterals(t *testing.T) {
	report, _ := analyzeSource(t, stringCounterOverflowFile)
	if !report.IllTyped {
		t.Fatal("the overflow fixture compiles; its refusals would not rest on the checker")
	}
	for _, anchor := range []string{"func OverflowByte", "func OverflowRune"} {
		result := declarationOf(t, report, strings.TrimPrefix(anchor, "func "))
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				anchor, got, result.Reason)
		}
		if result.Space != nil {
			t.Errorf("%s: declaration states storage from a rule that did not apply: %+v", anchor, *result.Space)
		}
	}
}

// TestStringCountersRefuseUnreturnedCounts pins that a declaration that never hands
// its counter back — a panic, a zero or another call each replaces the counter —
// stays unknown whatever the loop runs, with no loop evidence and no storage
// leaking from the refusal. The counter forms refuse a blank function name, which
// provides no callable binding, the same way.
func TestStringCountersRefuseUnreturnedCounts(t *testing.T) {
	report, _ := analyzeSource(t, stringCounterWrongReturnFile)
	if report.IllTyped {
		t.Fatalf("the well-typed fixture reports checker problems: %v", report.TypeErrors)
	}
	for _, name := range []string{
		"PanicByteCount", "ZeroByteCount", "SlowByteCount",
		"PanicRuneCount", "ZeroRuneCount", "SlowRuneCount",
		"PanicGuardedByteCount", "ZeroGuardedByteCount", "_",
	} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				name, got, result.Reason)
		}
		if result.Space != nil {
			t.Errorf("%s: declaration states storage from a rule that did not apply: %+v", name, *result.Space)
		}
		for _, found := range report.Results {
			if found.Kind != analysis.TargetStatement || found.Target.Func != result.Target {
				continue
			}
			switch found.Target.Node.(type) {
			case *ast.ForStmt, *ast.RangeStmt:
				if bound := describeBound(found); bound != boundUnknown {
					t.Errorf("%s: the refused declaration leaks a loop bound: %s", name, bound)
				}
			}
		}
	}
}

// TestStringCountersKeepTheUnboundRangeUnderABlankName pins the blank-name
// boundary: the unbound range proves its count under a blank function name, as it
// did before the counter forms, while the indexed and guarded range forms refuse
// that name, which provides no callable binding.
func TestStringCountersKeepTheUnboundRangeUnderABlankName(t *testing.T) {
	report, _ := analyzeSource(t, stringCounterBlankNameFile)
	if report.IllTyped {
		t.Fatalf("the well-typed fixture reports checker problems: %v", report.TypeErrors)
	}
	for _, tc := range []struct{ anchor, want string }{
		{"func _(text string)", "Θ(1 + n)/established"},
		{"func _(s string) int", boundUnknown},
		{"func _(s string) (c int)", boundUnknown},
	} {
		line, column := positionOf(t, stringCounterBlankNameFile, tc.anchor)
		var found bool
		for _, result := range report.Results {
			if result.Kind != analysis.TargetFunction || result.Name != "_" ||
				result.Target.Range.Start.Line != line || result.Target.Range.Start.Column != column {
				continue
			}
			found = true
			if got := describeBound(result); got != tc.want {
				t.Errorf("%s: %s, want %s\n  reason: %s", tc.anchor, got, tc.want, result.Reason)
			}
		}
		if !found {
			t.Errorf("%s: no function result begins at its anchor", tc.anchor)
		}
	}
}

// TestStringCountersUserDefinedLenRefuses pins that an actual user-defined len is
// not the built-in, so the indexed proof refuses the shape.
func TestStringCountersUserDefinedLenRefuses(t *testing.T) {
	report, _ := analyzeSource(t, stringCounterUserLenFile)
	result := declarationOf(t, report, "ByteCount")
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("declaration reports %s, want it to stay unknown\n  reason: %s", got, result.Reason)
	}
}

// TestStringCountersRefuseShadowedPredeclaredTypes pins the universe identity gate
// for the indexed form beside the one the unbound range already carries.
func TestStringCountersRefuseShadowedPredeclaredTypes(t *testing.T) {
	report, _ := analyzeSource(t, stringCounterTypeShadowFile)
	result := declarationOf(t, report, "ByteCount")
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("declaration reports %s, want it to stay unknown\n  reason: %s", got, result.Reason)
	}
}

// stringCounterPackage holds the three supported shapes for the complete-set test.
const stringCounterPackage = `
func ByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { n++ }; return n }
func GuardedByteCount(s string) int { n := 0; for i := 0; i < len(s); i++ { if s[i] == 'x' { n++ } }; return n }
func RuneMatchCount(s string) int { n := 0; for _, r := range s { if r == 'x' { n++ } }; return n }
`

// TestStringCountersSettleWithTheActiveSet covers the complete active set: the
// indexed counters become established with the settled len evidence and the storage
// record, while the range counter was already established. The same fixtures through
// AnalyzePackage keep the restated len premise. The single-file isolation wording is
// pinned by TestStringIndexedCountsStayConditionalInIsolation, which analyzes the
// same shapes through analyzeSource.
func TestStringCountersSettleWithTheActiveSet(t *testing.T) {
	loaded := directoryLoad(t, packageInput("counters.go", stringCounterPackage))
	report := directoryReport(t, loaded, "counters.go")
	for _, tc := range []struct {
		name    string
		indexed bool
	}{
		{"ByteCount", true}, {"GuardedByteCount", true}, {"RuneMatchCount", false},
	} {
		decl := declarationOf(t, report, tc.name)
		if describeBound(decl) != "Θ(1 + m)/established" || len(decl.Time.Assumptions) != 0 {
			t.Fatalf("%s: %s, assumptions %q", tc.name, describeBound(decl), decl.Time.Assumptions)
		}
		text := strings.Join(decl.Time.Evidence, " ")
		if tc.indexed {
			if !strings.Contains(text, directorySettledLen) {
				t.Errorf("%s: established evidence never records the settled len: %q", tc.name, text)
			}
			requireLoopReuseSpace(t, "func "+tc.name, decl.Space, "fixed-width int index")
		} else {
			if strings.Contains(text, directorySettledLen) {
				t.Errorf("%s: the range proof carries a len clause it never rests on: %q", tc.name, text)
			}
			requireLoopReuseSpace(t, "func "+tc.name, decl.Space, "bounded decoder state")
		}
		kind := "range"
		if tc.indexed {
			kind = "for"
		}
		loop := loopResult(t, report, decl, kind)
		if describeBound(loop) != "Θ(1 + m)/established" || len(loop.Time.Assumptions) != 0 {
			t.Errorf("%s loop: %s, assumptions %q", tc.name, describeBound(loop), loop.Time.Assumptions)
		}
	}

	partial, err := analysis.AnalyzePackage(loaded.Files, loaded.FileSet)
	if err != nil {
		t.Fatal(err)
	}
	partialUse := analysis.Report{}
	for _, rep := range partial {
		if strings.HasSuffix(rep.Path, "counters.go") {
			partialUse = rep
		}
	}
	for _, tc := range []struct {
		name    string
		indexed bool
	}{
		{"ByteCount", true}, {"GuardedByteCount", true}, {"RuneMatchCount", false},
	} {
		decl := declarationOf(t, partialUse, tc.name)
		want := "Θ(1 + m)/established"
		assumptions := 0
		if tc.indexed {
			want = "Θ(1 + m)/conditional"
			assumptions = 1
		}
		if describeBound(decl) != want || len(decl.Time.Assumptions) != assumptions {
			t.Errorf("AnalyzePackage %s: %s, assumptions %q", tc.name, describeBound(decl),
				decl.Time.Assumptions)
		}
		if tc.indexed && len(decl.Time.Assumptions) == 1 {
			if decl.Time.Assumptions[0] != directoryRestatedLen {
				t.Errorf("AnalyzePackage %s: assumption %q, want the restated len premise",
					tc.name, decl.Time.Assumptions[0])
			}
			if decl.Space != nil {
				t.Errorf("AnalyzePackage %s: an unresolved declaration states storage: %+v",
					tc.name, *decl.Space)
			}
		}
	}
}
