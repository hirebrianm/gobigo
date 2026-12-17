package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The symbol is N unless the parameter owns that name.
const (
	digitBound       = "Θ(1 + log₂ N)/established"
	digitOccupiedKey = "Θ(1 + log₂ M)/established"
)

// digitFile holds one fixture per shape, each on one line: the two supported bodies, the
// radix range and the parameter names, and then the near misses.
const digitFile = `package demo

type Rank int

type MyInt int

var other int

const radixConst = 7

func Digits(n int) int { total := 0; for n > 0 { total += n % 10; n /= 10 }; return total }
func BitCount(n int) int { total := 0; for n > 0 { total++; n /= 2 }; return total }
func MaxRadix(n int) int { total := 0; for n > 0 { total++; n /= 36 }; return total }
func Renamed(count int) int { digits := 0; for count > 0 { digits++; count /= 8 }; return digits }
func OwnsN(N int) int { total := 0; for N > 0 { total += N % 16; N /= 16 }; return total }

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
func Octal(n int) int { total := 0; for n > 0 { total++; n /= 010 }; return total }
func Increase(n int) int { total := 0; for n > 0 { total++; n *= 10 }; return total }
func WrongCount(n int) int { total := 0; for n > 0 { n++; n /= 10 }; return total }
func WrongSum(n int) int { total := 0; for n > 0 { n += n % 10; n /= 10 }; return total }
func ForeignGuard(n int) int { total := 0; for other > 0 { total++; n /= 10 }; return total }
func Signed(n int) int { total := 0; for n > 0 { total += n / 10; n /= 10 }; return total }
func Broken(n int) int { total := 0; for n > 0 { total++; n /= 10 }; return total + missing }
`

func TestDigitLoopIsLogarithmicInBothScopes(t *testing.T) {
	report, _ := analyzeSource(t, digitFile)
	for _, want := range []struct{ declaration, loop, bound, definition string }{
		{"func Digits", "for n > 0 { total += n % 10; n /= 10 }", digitBound, "N = max(1, n)"},
		{"func BitCount", "for n > 0 { total++; n /= 2 }", digitBound, "N = max(1, n)"},
		{"func MaxRadix", "for n > 0 { total++; n /= 36 }", digitBound, "N = max(1, n)"},
		{"func Renamed", "for count > 0 { digits++; count /= 8 }", digitBound, "N = max(1, count)"},
		{"func OwnsN", "for N > 0 { total += N % 16; N /= 16 }", digitOccupiedKey, "M = max(1, N)"},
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
			if carriesAForeignFact(*result) {
				t.Errorf("%s %s: carries a fact this proof does not establish: halving=%v trips=%v "+
					"cumulative=%v space=%v",
					want.declaration, name, result.Halving, result.Trips, result.Cumulative, result.Space)
			}
		}
	}
}

func TestDigitLoopRefusalsStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, digitFile)
	for _, anchor := range []string{
		"func TwoParams", "func (r Rank) Method", "func Generic", "func NamedResult", "func NamedType",
		"func ExtraStatement", "func LoopHeader", "func NoDecrease", "func Decrement", "func Reversed",
		"func SameObject", "func MismatchedRadix", "func OtherOperand", "func OtherTarget", "func RadixOne",
		"func RadixThirtySeven", "func HexRadix", "func UnderscoreRadix", "func ConstRadix",
		"func Guard", "func Limit", "func Octal", "func Increase", "func WrongCount", "func WrongSum",
		"func ForeignGuard", "func Signed", "func Shadowed", "func WrongReturn", "func Broken",
	} {
		result := findResult(t, report, digitFile, analysis.TargetFunction, anchor)
		if result == nil {
			t.Fatalf("no function result for %q", anchor)
		}
		if got := describeBound(*result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				anchor, got, result.Reason)
		}
	}
	for _, anchor := range []string{
		"for n > 0 { n /= 10; total++ }", "for n > 0 { total += n % 8; n /= 10 }",
		"for n > 0 { total += n % 1; n /= 1 }", "for n > 0 { total += n % 37; n /= 37 }",
		"for n > 0 { total += n % 0x10; n /= 0x10 }", "for n > 0 { total += n % radixConst; n /= radixConst }",
		"for n > 0 { total++; other /= 10 }", "for n > 0 { total += total % 10; total /= 10 }",
	} {
		loop := findResult(t, report, digitFile, analysis.TargetStatement, anchor)
		if loop == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if got := describeBound(*loop); got != boundUnknown {
			t.Errorf("%s: loop reports %s, want it to stay unknown", anchor, got)
		}
	}
}
