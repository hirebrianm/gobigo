package analysis_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The symbol is N unless the parameter owns that name.
const (
	digitBound       = "Θ(1 + log₂ N)/established"
	digitOccupiedKey = "Θ(1 + log₂ M)/established"

	// digitReuse is the clause of the storage record's joint evidence naming the
	// in-place reuse both bodies perform.
	digitReuse = "reuses that same fixed-width int accumulator and parameter in place"
)

// digitFile holds one fixture per shape, each on one line: the two supported bodies, the
// radix range, the parameter names, the guard spellings that admit the same positives,
// and then the near misses.
const digitFile = `package demo

type Rank int

type MyInt int

var other int

const radixConst = 7

const radixOne = 1

const zeroLimit = 0

func Digits(n int) int { total := 0; for n > 0 { total += n % 10; n /= 10 }; return total }
func BitCount(n int) int { total := 0; for n > 0 { total++; n /= 2 }; return total }
func MaxRadix(n int) int { total := 0; for n > 0 { total++; n /= 36 }; return total }
func Renamed(count int) int { digits := 0; for count > 0 { digits++; count /= 8 }; return digits }
func OwnsN(N int) int { total := 0; for N > 0 { total += N % 16; N /= 16 }; return total }
func SpelledSum(n int) int { total := 0; for n > 0 { total += n % 10; n = n / 10 }; return total }
func SpelledCount(n int) int { total := 0; for n > 0 { total++; n = n / 10 }; return total }
func SpelledMinBase(n int) int { total := 0; for n > 0 { total++; n = n / 2 }; return total }
func SpelledMaxBase(n int) int { total := 0; for n > 0 { total += n % 36; n = n / 36 }; return total }
func SpelledRenamed(count int) int { digits := 0; for count > 0 { digits++; count = count / 8 }; return digits }
func SpelledOwnsN(N int) int { total := 0; for N > 0 { total += N % 16; N = N / 16 }; return total }
func BitLength(n int) int { total := 0; for n > 0 { total++; n >>= 1 }; return total }
func BitRenamed(count int) int { bits := 0; for count > 0 { bits++; count >>= 1 }; return bits }
func OwnsBits(N int) int { bits := 0; for N > 0 { bits++; N >>= 1 }; return bits }
func ZeroSum(n int) int { total := 0; for 0 < n { total += n % 10; n /= 10 }; return total }
func AtLeastSum(n int) int { total := 0; for n >= 1 { total += n % 10; n /= 10 }; return total }
func OneLeftSum(n int) int { total := 0; for 1 <= n { total += n % 10; n /= 10 }; return total }
func ZeroCount(n int) int { total := 0; for 0 < n { total++; n /= 10 }; return total }
func OneLeftBits(n int) int { total := 0; for 1 <= n { total++; n >>= 1 }; return total }
func AddCount(n int) int { total := 0; for n > 0 { total += 1; n /= 10 }; return total }
func SumCount(n int) int { total := 0; for n > 0 { total = total + 1; n /= 10 }; return total }
func SumFirstBits(n int) int { bits := 0; for n > 0 { bits = 1 + bits; n >>= 1 }; return bits }

// The same two bodies with the accumulator declared bare, "var c int", instead of
// short-declared from zero; renamed names keep each loop's text unique in this file.
func Bits(n int) int { var c int; for n > 0 { c++; n >>= 1 }; return c }
func VarDigits(count int) int { var digits int; for 0 < count { digits++; count /= 8 }; return digits }

func TwoParams(n int, m int) int { total := 0; for n > 0 { total++; n /= 10 }; return total }
func (r Rank) Method(n int) int { total := 0; for n > 0 { total++; n /= 10 }; return total }
func Generic[T ~int](n T) int { total := 0; for n > 0 { total++; n /= 10 }; return total }
func NamedResult(n int) (value int) { total := 0; for n > 0 { total++; n /= 10 }; return total }
func NamedType(n MyInt) int { total := 0; for n > 0 { total++; n /= 10 }; return total }
func ExtraStatement(n int) int { total := 0; total = 0; for n > 0 { total++; n /= 10 }; return total }
func LoopHeader(n int) int { total := 0; for i := 0; n > 0; i = i + 1 { total++; n /= 10 }; return total }
func NoDecrease(n int) int { total := 0; for n > 0 { total++ }; return total }
func Decrement(n int) int { total := 0; for n > 0 { total--; n /= 10 }; return total }
func Reversed(n int) int { total := 0; for n > 0 { n /= 10; total++ }; return total }
func SameObject(n int) int { total := 0; for n > 0 { total += total % 10; total /= 10 }; return total }
func MismatchedRadix(n int) int { total := 0; for n > 0 { total += n % 8; n /= 10 }; return total }
func OtherOperand(n int) int { total := 0; for n > 0 { total += other % 10; n /= 10 }; return total }
func OtherTarget(n int) int { total := 0; for n > 0 { total++; other /= 10 }; return total }
func RadixOne(n int) int { total := 0; for n > 0 { total += n % 1; n /= 1 }; return total }
func RadixThirtySeven(n int) int { total := 0; for n > 0 { total += n % 37; n /= 37 }; return total }
func HexRadix(n int) int { total := 0; for n > 0 { total += n % 0x10; n /= 0x10 }; return total }
func UnderscoreRadix(n int) int { total := 0; for n > 0 { total += n % 1_0; n /= 1_0 }; return total }
func ConstRadix(n int) int { total := 0; for n > 0 { total += n % radixConst; n /= radixConst }; return total }
func Shadowed(n int) int { limit := n; total := 0; for limit > 0 { total++; limit /= 10 }; return total }
func WrongReturn(n int) int { total := 0; for n > 0 { total++; n /= 10 }; return n }
func Guard(n int) int { total := 0; for n >= 0 { total++; n /= 10 }; return total }
func Limit(n int) int { total := 0; for n > 1 { total += n % 10; n /= 10 }; return total }
func ZeroInclusive(n int) int { total := 0; for 0 <= n { total++; n /= 10 }; return total }
func BelowOne(n int) int { total := 0; for 1 < n { total++; n /= 10 }; return total }
func NotZero(n int) int { total := 0; for n != 0 { total++; n /= 10 }; return total }
func ParenGuard(n int) int { total := 0; for (n) > 0 { total++; n /= 10 }; return total }
func ConstZero(n int) int { total := 0; for n > zeroLimit { total++; n /= 10 }; return total }
func Octal(n int) int { total := 0; for n > 0 { total++; n /= 010 }; return total }
func Increase(n int) int { total := 0; for n > 0 { total++; n *= 10 }; return total }
func SpelledOtherSource(n int) int { total := 0; for n > 0 { total++; n = other / 10 }; return total }
func SpelledOtherTarget(n int) int { total := 0; for n > 0 { total++; other = n / 10 }; return total }
func SpelledWrongOp(n int) int { total := 0; for n > 0 { total++; n = n * 10 }; return total }
func SpelledMismatchedRadix(n int) int { total := 0; for n > 0 { total += n % 8; n = n / 10 }; return total }
func SpelledBadRadix(n int) int { total := 0; for n > 0 { total++; n = n / 37 }; return total }
func SpelledMultiTarget(n int) int { total := 0; for n > 0 { total++; total, n = total, n / 10 }; return total }
func WrongCount(n int) int { total := 0; for n > 0 { n++; n /= 10 }; return total }
func CountLast(n int) int { total := 0; for n > 0 { n /= 10; total += 1 }; return total }
func TwoStride(n int) int { total := 0; for n > 0 { total += 2; n /= 10 }; return total }
func SelfSum(n int) int { total := 0; for n > 0 { total = total + total; n /= 10 }; return total }
func Redeclared(n int) int { total := 0; for n > 0 { total := total + 1; n /= 10 }; return total }
func WrongSum(n int) int { total := 0; for n > 0 { n += n % 10; n /= 10 }; return total }
func ForeignGuard(n int) int { total := 0; for other > 0 { total++; n /= 10 }; return total }
func Signed(n int) int { total := 0; for n > 0 { total += n / 10; n /= 10 }; return total }
func ShiftSum(n int) int { total := 0; for n > 0 { total += n % 2; n >>= 1 }; return total }
func ShiftGuard(n int) int { total := 0; for n >= 0 { total++; n >>= 1 }; return total }
func ShiftOrder(n int) int { total := 0; for n > 0 { n >>= 1; total++ }; return total }
func ShiftTwo(n int) int { total := 0; for n > 0 { total++; n >>= 2 }; return total }
func ShiftOther(n int) int { total := 0; for n > 0 { total++; other >>= 1 }; return total }
func Shifted(n int) int { limit := n; total := 0; for limit > 0 { total++; limit >>= 1 }; return total }
func ShiftShadow(n int) int { total := 0; for n > 0 { total++; n := n; n >>= 1 }; return total }
func ShiftConstOne(n int) int { total := 0; for n > 0 { total++; n >>= radixOne }; return total }
func ShiftSpelled(n int) int { total := 0; for n > 0 { total++; n = n >> 1 }; return total }
func ShiftForeignSource(n int) int { total := 0; for n > 0 { total++; n = other >> 1 }; return total }
func ShiftLeft(n int) int { total := 0; for n > 0 { total++; n <<= 1 }; return total }
func ShiftTyped(n MyInt) int { total := 0; for n > 0 { total++; n >>= 1 }; return total }
func ShiftExtra(n int) int { total := 0; for n > 0 { total++; n >>= 1; total++ }; return total }
func ShiftBroken(n int) int { total := 0; for n > 0 { total++; n >>= 1 }; return total + missing }
func Broken(n int) int { total := 0; for n > 0 { total++; n /= 10 }; return total + missing }
func VarInitialized(count int) int { var digits int = 0; for count >= 1 { digits++; count /= 8 }; return digits }
func VarNonInt(count int) int { var digits MyInt; for 1 <= count { digits++; count /= 8 }; return int(digits) }
`

func TestDigitLoopIsLogarithmicInBothScopes(t *testing.T) {
	report, _ := analyzeSource(t, digitFile)
	for _, want := range []struct{ declaration, loop, bound, definition string }{
		{"func Digits", "for n > 0 { total += n % 10; n /= 10 }", digitBound, "N = max(1, n)"},
		{"func BitCount", "for n > 0 { total++; n /= 2 }", digitBound, "N = max(1, n)"},
		{"func MaxRadix", "for n > 0 { total++; n /= 36 }", digitBound, "N = max(1, n)"},
		{"func Renamed", "for count > 0 { digits++; count /= 8 }", digitBound, "N = max(1, count)"},
		{"func OwnsN", "for N > 0 { total += N % 16; N /= 16 }", digitOccupiedKey, "M = max(1, N)"},
		{"func SpelledSum", "for n > 0 { total += n % 10; n = n / 10 }", digitBound, "N = max(1, n)"},
		{"func SpelledCount", "for n > 0 { total++; n = n / 10 }", digitBound, "N = max(1, n)"},
		{"func SpelledMinBase", "for n > 0 { total++; n = n / 2 }", digitBound, "N = max(1, n)"},
		{"func SpelledMaxBase", "for n > 0 { total += n % 36; n = n / 36 }", digitBound, "N = max(1, n)"},
		{"func SpelledRenamed", "for count > 0 { digits++; count = count / 8 }", digitBound, "N = max(1, count)"},
		{"func SpelledOwnsN", "for N > 0 { total += N % 16; N = N / 16 }", digitOccupiedKey, "M = max(1, N)"},
		{"func BitLength", "for n > 0 { total++; n >>= 1 }", digitBound, "N = max(1, n)"},
		{"func BitRenamed", "for count > 0 { bits++; count >>= 1 }", digitBound, "N = max(1, count)"},
		{"func OwnsBits", "for N > 0 { bits++; N >>= 1 }", digitOccupiedKey, "M = max(1, N)"},
		{"func ShiftSpelled", "for n > 0 { total++; n = n >> 1 }", digitBound, "N = max(1, n)"},
		{"func ZeroSum", "for 0 < n { total += n % 10; n /= 10 }", digitBound, "N = max(1, n)"},
		{"func AtLeastSum", "for n >= 1 { total += n % 10; n /= 10 }", digitBound, "N = max(1, n)"},
		{"func OneLeftSum", "for 1 <= n { total += n % 10; n /= 10 }", digitBound, "N = max(1, n)"},
		{"func ZeroCount", "for 0 < n { total++; n /= 10 }", digitBound, "N = max(1, n)"},
		{"func OneLeftBits", "for 1 <= n { total++; n >>= 1 }", digitBound, "N = max(1, n)"},
		{"func AddCount", "for n > 0 { total += 1; n /= 10 }", digitBound, "N = max(1, n)"},
		{"func SumCount", "for n > 0 { total = total + 1; n /= 10 }", digitBound, "N = max(1, n)"},
		{"func SumFirstBits", "for n > 0 { bits = 1 + bits; n >>= 1 }", digitBound, "N = max(1, n)"},
		// The bare `var c int` prelude. Zero and negative inputs still pay one guard
		// check and never enter the body, as they do for the short declaration.
		{"func Bits", "for n > 0 { c++; n >>= 1 }", digitBound, "N = max(1, n)"},
		{"func VarDigits", "for 0 < count { digits++; count /= 8 }", digitBound, "N = max(1, count)"},
	} {
		declaration := findResult(t, report, digitFile, analysis.TargetFunction, want.declaration)
		loop := findResult(t, report, digitFile, analysis.TargetStatement, want.loop)
		if declaration == nil || loop == nil {
			t.Fatalf("%s: no declaration or loop result", want.declaration)
		}
		if declaration.Time.Dimension != loop.Time.Dimension {
			t.Errorf("%s: the two scopes state different sizes", want.declaration)
		}
		for name, result := range map[string]*analysis.Result{"declaration": declaration, "loop": loop} {
			if got := describeBound(*result); got != want.bound {
				t.Errorf("%s %s: bound = %s, want %s\n  reason: %s",
					want.declaration, name, got, want.bound, result.Reason)
			}
			if got := result.Time.Dimension.Definition; got != want.definition {
				t.Errorf("%s %s: definition = %q, want %q", want.declaration, name, got, want.definition)
			}
			if len(result.Time.Evidence) == 0 || len(result.Time.Assumptions) != 0 {
				t.Errorf("%s %s: %d evidence entries, assumptions %v",
					want.declaration, name, len(result.Time.Evidence), result.Time.Assumptions)
			}
			// The declaration's one expected fact is its storage record; every other
			// fact this proof does not establish is refused in both scopes.
			withoutSpace := *result
			withoutSpace.Space = nil
			if carriesAForeignFact(withoutSpace) {
				t.Errorf("%s %s: carries a fact this proof does not establish: halving=%v trips=%v "+
					"cumulative=%v",
					want.declaration, name, result.Halving, result.Trips, result.Cumulative)
			}
			if name == "declaration" {
				requireLoopReuseSpace(t, want.declaration, result.Space, digitReuse)
			} else if result.Space != nil {
				t.Errorf("%s loop: carries a storage record %+v the proof attaches to the declaration alone",
					want.declaration, *result.Space)
			}
		}
	}
}

// The count form must name the operations the source performs and never a division it omits.
func TestBitCountEvidenceNamesTheOperations(t *testing.T) {
	report, _ := analyzeSource(t, digitFile)
	check := func(text string, result *analysis.Result) {
		if result == nil {
			t.Fatalf("no result for %q", text)
		}
		evidence := strings.Join(result.Time.Evidence, "\n")
		for _, named := range []string{"guard", "increment", "right shift", "decreasing"} {
			if !strings.Contains(evidence, named) {
				t.Errorf("%s: evidence never names %q", text, named)
			}
		}
		if strings.Contains(evidence, "divid") || strings.Contains(evidence, "division") {
			t.Errorf("%s: evidence claims a division the source does not perform", text)
		}
	}
	for _, pair := range [][2]string{
		{"func BitLength", "for n > 0 { total++; n >>= 1 }"},
		{"func BitRenamed", "for count > 0 { bits++; count >>= 1 }"},
		{"func OwnsBits", "for N > 0 { bits++; N >>= 1 }"},
		{"func ShiftSpelled", "for n > 0 { total++; n = n >> 1 }"},
	} {
		check(pair[0], findResult(t, report, digitFile, analysis.TargetFunction, pair[0]))
		check(pair[1], findResult(t, report, digitFile, analysis.TargetStatement, pair[1]))
	}
}

func TestDigitLoopRefusalsStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, digitFile)
	for _, anchor := range []string{
		"func TwoParams", "func (r Rank) Method", "func Generic", "func NamedResult", "func NamedType",
		"func ExtraStatement", "func LoopHeader", "func NoDecrease", "func Decrement", "func Reversed",
		"func SameObject", "func MismatchedRadix", "func OtherOperand", "func OtherTarget", "func RadixOne",
		"func RadixThirtySeven", "func HexRadix", "func UnderscoreRadix", "func ConstRadix",
		"func Guard", "func Limit", "func ZeroInclusive", "func BelowOne", "func NotZero",
		"func ParenGuard", "func ConstZero", "func Octal", "func Increase", "func WrongCount",
		"func CountLast", "func TwoStride", "func SelfSum", "func Redeclared",
		"func WrongSum", "func ForeignGuard", "func Signed", "func Shadowed", "func WrongReturn",
		"func SpelledOtherSource", "func SpelledOtherTarget", "func SpelledWrongOp",
		"func SpelledMismatchedRadix", "func SpelledBadRadix", "func SpelledMultiTarget",
		"func Broken",
		"func ShiftSum", "func ShiftGuard", "func ShiftOrder", "func ShiftTwo",
		"func ShiftOther", "func Shifted", "func ShiftTyped", "func ShiftExtra", "func ShiftBroken",
		"func ShiftShadow", "func ShiftConstOne", "func ShiftForeignSource", "func ShiftLeft",
		"func VarInitialized", "func VarNonInt",
	} {
		result := findResult(t, report, digitFile, analysis.TargetFunction, anchor)
		if result == nil {
			t.Fatalf("no function result for %q", anchor)
		}
		if got := describeBound(*result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				anchor, got, result.Reason)
		}
		if result.Space != nil {
			t.Errorf("%s: the refused declaration carries a storage record %+v", anchor, *result.Space)
		}
	}
	for _, anchor := range []string{
		"for n > 0 { n /= 10; total++ }", "for n > 0 { n /= 10; total += 1 }",
		"for n > 0 { total += n % 8; n /= 10 }",
		"for n > 0 { total += n % 1; n /= 1 }", "for n > 0 { total += n % 37; n /= 37 }",
		"for n > 0 { total += n % 0x10; n /= 0x10 }", "for n > 0 { total += n % radixConst; n /= radixConst }",
		"for n > 0 { total++; other /= 10 }", "for n > 0 { total += total % 10; total /= 10 }",
		"for n > 0 { total += n % 2; n >>= 1 }", "for n > 0 { n >>= 1; total++ }",
		"for n > 0 { total++; n >>= 2 }", "for n > 0 { total++; other >>= 1 }",
		"for limit > 0 { total++; limit >>= 1 }",
		"for 0 <= n { total++; n /= 10 }", "for 1 < n { total++; n /= 10 }",
		"for n != 0 { total++; n /= 10 }", "for (n) > 0 { total++; n /= 10 }",
		"for n > zeroLimit { total++; n /= 10 }",
		"for n > 0 { total++; n = other >> 1 }", "for n > 0 { total++; n <<= 1 }",
		"for n > 0 { total++; n >>= radixOne }",
		"for n > 0 { total++; n = other / 10 }", "for n > 0 { total++; other = n / 10 }",
		"for n > 0 { total++; n = n * 10 }", "for n > 0 { total += n % 8; n = n / 10 }",
		"for n > 0 { total++; n = n / 37 }", "for n > 0 { total++; total, n = total, n / 10 }",
	} {
		loop := findResult(t, report, digitFile, analysis.TargetStatement, anchor)
		if loop == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if got := describeBound(*loop); got != boundUnknown {
			t.Errorf("%s: loop reports %s, want it to stay unknown", anchor, got)
		}
		if loop.Space != nil {
			t.Errorf("%s: the refused loop carries a storage record %+v", anchor, *loop.Space)
		}
	}
}

// For positive n, the count-first loop body runs once per binary digit. The halving
// loop body skips the last step from one to zero. Neither body runs for n <= 0.
// Each guard is evaluated once more than its body runs.
func TestCountFirstShiftBoundaryCounts(t *testing.T) {
	for _, want := range []struct{ value, passes int }{
		{-1, 0}, {0, 0},
		{1, 1},
		{2, 2}, {3, 2},
		{4, 3}, {7, 3},
		{8, 4}, {15, 4}, {16, 5},
		{math.MaxInt, strconv.IntSize - 1},
	} {
		counts := want.value
		passes := 0
		for counts > 0 {
			passes++
			counts >>= 1
		}
		if passes != want.passes {
			t.Errorf("n = %d: %d count-first passes, want %d", want.value, passes, want.passes)
		}
		if want.value > 0 {
			halves := want.value
			halving := 0
			for halves > 1 {
				halving++
				halves >>= 1
			}
			if halving != want.passes-1 {
				t.Errorf("n = %d: %d halving passes, want %d", want.value, halving, want.passes-1)
			}
		}
	}
}
