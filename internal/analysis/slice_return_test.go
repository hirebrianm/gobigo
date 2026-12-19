package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// Every declaration below is one return of a view into storage the value already
// refers to: a subslice of a parameter, of a named or aliased slice type, of a
// resolved field, repeated, three-indexed, a substring with its high bound
// omitted, and a substring of a named string reached through a method receiver.
const sliceReturnFile = `package demo

type Box struct{ Values []int; Tag string }
type Names []int
type Alias = []int
type Tag string

func Sliced(v []string) []string { return v[0:1] }
func Window(values []int, lo, hi int) []int { return values[lo:hi] }
func NamedWindow(v Names, lo, hi int) Names { return v[lo:hi] }
func AliasedWindow(v Alias, lo, hi int) Alias { return v[0:hi] }
func Prefix(text string, n int) string { return text[:n] }
func OpenText(text string) string { return text[1:] }
func WholeText(text string) string { return text[:] }
func NestedTag(text string) string { return text[1:][:] }
func Tagged(t Tag) Tag { return t[:2] }
func (b *Box) TagView() string { return b.Tag[1:] }
func Parened(values []int, lo, hi int) []int { return (values[lo:hi]) }
func Nested(values []int, lo, hi int) []int { return values[lo:hi][:0] }
func TwiceNested(values []int, a, b, c int) []int { return (values[a:b])[c:c] }
func NestedText(text string, a, b int) string { return text[a:b][0:1] }
func Tail(b *Box) []int { return b.Values[1:] }
func Capped(values []int, lo, hi, top int) []int { return values[lo:hi:top] }
`

// TestSliceReturnEstablished pins the supported shapes and what their proof claims.
//
// The declaration and its one return carry the same proof, and the claim is about the
// descriptor and the bounds only: no assumption, no storage measure, and no word about
// the range of the bounds or about what happens to the shared data afterwards.
func TestSliceReturnEstablished(t *testing.T) {
	report, _ := analyzeSource(t, sliceReturnFile)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, tt := range []struct{ declaration, statement string }{
		{"func Sliced", "return v[0:1]"},
		{"func Window", "return values[lo:hi]"},
		{"func NamedWindow", "return v[lo:hi]"},
		{"func AliasedWindow", "return v[0:hi]"},
		{"func Prefix", "return text[:n]"},
		{"func OpenText", "return text[1:]"},
		{"func WholeText", "return text[:]"},
		{"func NestedTag", "return text[1:][:]"},
		{"func Tagged", "return t[:2]"},
		{"func (b *Box) TagView", "return b.Tag[1:]"},
		{"func Parened", "return (values[lo:hi])"},
		{"func Nested", "return values[lo:hi][:0]"},
		{"func TwiceNested", "return (values[a:b])[c:c]"},
		{"func NestedText", "return text[a:b][0:1]"},
		{"func Tail", "return b.Values[1:]"},
		{"func Capped", "return values[lo:hi:top]"},
	} {
		declaration := wantResult(t, report, sliceReturnFile, analysis.TargetFunction, tt.declaration)
		closing := wantResult(t, report, sliceReturnFile, analysis.TargetStatement, tt.statement)
		for _, result := range []analysis.Result{declaration, closing} {
			label := tt.declaration
			if got := describeBound(result); got != establishedBound {
				t.Errorf("%s: bound = %s, want %s\n  reason: %s", label, got, establishedBound, result.Reason)
				continue
			}
			joined := strings.Join(result.Time.Evidence, " ")
			for _, want := range []string{"fixed number of slice operations", "bounds checks", "backing data",
				"fixed-size descriptor"} {
				if !strings.Contains(joined, want) {
					t.Errorf("%s: evidence omits %q: %s", label, want, joined)
				}
			}
			// The proof says nothing about whether the bounds are in range, and no
			// more about storage than the fixed-size descriptor itself.
			if strings.Contains(joined+result.Reason, "allocat") || strings.Contains(joined, "in range") ||
				strings.Contains(joined, "valid bound") {
				t.Errorf("%s: claims more than the descriptor and the checks: %s", label, joined)
			}
			if len(result.Time.Assumptions) != 0 || result.Space != nil || carriesAForeignFact(result) {
				t.Errorf("%s: carried storage or assumptions: %+v", label, result)
			}
		}
		if !strings.Contains(declaration.Reason, "subslice or substring") {
			t.Errorf("%s: reason %q does not name the view", tt.declaration, declaration.Reason)
		}
		if !strings.Contains(closing.Reason, "subslice or substring") {
			t.Errorf("%s: return reason %q does not name the view", tt.statement, closing.Reason)
		}
	}
}

// A bound that reads len or cap is still constant, but the precondition travels with
// the whole return, however many layers state it, and never duplicates one condition.
func TestSliceReturnConditionalBounds(t *testing.T) {
	for _, tt := range []struct {
		name, declaration string
		assumptions       int
	}{
		{"Capacity", "func Shift(values []int, i int) []int { return values[i:cap(values)] }", 1},
		{"Length", "func Trimmed(values []int, i int) []int { return values[len(values):i] }", 1},
		{"Both", "func Both(values []int, i int) []int { return values[cap(values)-len(values):cap(values)] }", 2},
		{"Inner", "func Inner(values []int) []int { return values[len(values):][:1] }", 1},
		{"TwoLayers", "func TwoLayers(values []int, i int) []int { return values[i:cap(values)][:len(values)] }", 2},
		{"OmittedLow", "func OmittedLow(values []int) []int { return values[:0:cap(values)] }", 1},
	} {
		src := decl(tt.declaration)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", tt.name, report.TypeErrors)
		}
		declaration := wantResult(t, report, src, analysis.TargetFunction, "func ")
		closing := wantResult(t, report, src, analysis.TargetStatement, "return values")
		for _, result := range []analysis.Result{declaration, closing} {
			if got := describeBound(result); got != conditionalBound {
				t.Errorf("%s: bound = %s, want %s\n  reason: %s", tt.name, got, conditionalBound, result.Reason)
				continue
			}
			if result.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("%s: certainty = %v, want conditional", tt.name, result.Time.Certainty)
			}
			if got := len(result.Time.Assumptions); got != tt.assumptions {
				t.Errorf("%s: %d assumptions, want %d: %v", tt.name, got, tt.assumptions, result.Time.Assumptions)
			}
		}
	}
}

// Each declaration below is a well-typed near miss: a bound this file cannot charge a
// constant to, a base that is not existing storage, a type that does not match, or a
// signature the direct return rule never accepted. The pair of views is the exception:
// the direct result rule now proves it as a fixed list.
const sliceReturnRefusals = `package demo

type Names []int

func UnknownLow(values []int) []int { return values[limit(values):] }
func UnknownHigh(values []int) []int { return values[:limit(values)] }
func UnknownMax(values []int) []int { return values[0:0:limit(values)] }
func UnknownInner(values []int) []int { return values[limit(values):][:1] }
func ArrayView(v *[4]int) []int { return (*v)[:] }
func Fresh(values []int) []int { return make([]int, 0)[:1] }
func MismatchedType(v []int) Names { return v[0:1] }
func MismatchedBase(v Names, hi int) []int { return v[:hi] }
func VariadicView(values []string, lo int, rest ...int) []string { return values[:lo] }
func TwoViews(values []string) ([]string, []string) { return values[:], values[:] }
func NamedView(v []int, hi int) (out []int) { return v[:hi] }
func GenericView[T any](values []T, hi int) []T { return values[:hi] }
func LiteralBase() []int { return []int{1, 2, 3}[:] }
func IndexedBase(values [][]int, i int) []int { return values[i][:] }

// limit sums a slice, which is linear, so no call to it has constant cost here.
func limit(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`

func TestSliceReturnRefusals(t *testing.T) {
	report, _ := analyzeSource(t, sliceReturnRefusals)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, anchor := range []string{"func UnknownLow", "func UnknownHigh", "func UnknownMax", "func UnknownInner",
		"func ArrayView", "func Fresh", "func LiteralBase", "func IndexedBase", "func MismatchedType",
		"func MismatchedBase", "func VariadicView", "func NamedView", "func GenericView"} {
		result := wantResult(t, report, sliceReturnRefusals, analysis.TargetFunction, anchor)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", anchor, got, boundUnknown, result.Reason)
		}
	}
	// The unknown bound is refused where it stands, not only through the declaration.
	for _, anchor := range []string{"return values[limit(values):]", "return (*v)[:]"} {
		if result := wantResult(t, report, sliceReturnRefusals, analysis.TargetStatement, anchor); result.Time.Supported() {
			t.Errorf("%s: unexpected proof: %+v", anchor, result)
		}
	}
}

// The pair of views was a refusal of the single-result rule. The direct result
// rule now proves both positions as one fixed list, states the shared view work
// once, and carries no assumption: an omitted bound is not a precondition.
func TestSliceReturnTwoViewsProved(t *testing.T) {
	report, _ := analyzeSource(t, sliceReturnRefusals)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	declaration := wantResult(t, report, sliceReturnRefusals, analysis.TargetFunction, "func TwoViews")
	closing := wantResult(t, report, sliceReturnRefusals, analysis.TargetStatement, "return values[:], values[:]")
	for _, result := range []analysis.Result{declaration, closing} {
		if got := describeBound(result); got != establishedBound {
			t.Errorf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
			continue
		}
		joined := strings.Join(result.Time.Evidence, " ")
		for _, want := range []string{"list is fixed", "fixed-size", "backing data of an existing slice"} {
			if !strings.Contains(joined, want) {
				t.Errorf("evidence omits %q: %s", want, joined)
			}
		}
		if len(result.Time.Assumptions) != 0 || result.Space != nil || carriesAForeignFact(result) {
			t.Errorf("carried assumptions, storage or foreign facts: %+v", result)
		}
	}
}

// A slice expression the checker cannot type is refused as ill typed rather than
// proved, and the malformed fixture is kept apart from the well-typed refusals.
func TestSliceReturnIllTyped(t *testing.T) {
	src := decl("func Bad(v []string) []int { return v[0:1] }")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Error("a []string returned as []int was analyzed as well typed")
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetFunction, "func ")); got != boundUnknown {
		t.Errorf("bound = %s, want %s", got, boundUnknown)
	}
}

// The slice rule adds one returned shape and loosens nothing around it. The
// direct return rule still refuses a multi-statement body, so a write before the
// return keeps the declaration unknown. A guarded body of the same shape now
// qualifies through guard composition instead, but its view return has no
// standalone proof: the declaration carries the conditional bound and the
// return stays unknown in isolation.
func TestSliceReturnKeepsTheInputChecks(t *testing.T) {
	src := decl("func Guarded(values []int, lo, hi int) []int { values[0] = lo; return values[lo:hi] }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	result := wantResult(t, report, src, analysis.TargetFunction, "func ")
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
	}

	src = decl("func Guarded(values []int, lo, hi int) []int { if lo > hi { return nil }; return values[lo:hi] }")
	report, _ = analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	result = wantResult(t, report, src, analysis.TargetFunction, "func ")
	if got := describeBound(result); got != conditionalBound {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "return values[lo:hi]")); got != boundUnknown {
		t.Errorf("the standalone view return reports %s, want it to stay unknown", got)
	}
}
