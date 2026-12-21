package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// checkElementSingleProof asserts one single direct return of a slice element:
// the declaration and its sole return carry the same supported bound with the
// expected assumption count, the proof explains the index, the bounds check and
// the fixed-size copy, and it claims no safety, no allocation, no storage and
// no guard.
func checkElementSingleProof(t *testing.T, src, declaration, closing, want string, assumptions int) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v\n  source: %s", report.TypeErrors, src)
	}
	for _, target := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetFunction, declaration},
		{analysis.TargetStatement, closing},
	} {
		result := wantResult(t, report, src, target.kind, target.anchor)
		if got := describeBound(result); got != want {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", target.anchor, got, want, result.Reason)
			continue
		}
		if got := len(result.Time.Assumptions); got != assumptions {
			t.Errorf("%s: %d assumptions, want %d: %v", target.anchor, got, assumptions, result.Time.Assumptions)
		}
		joined := strings.Join(result.Time.Evidence, " ")
		for _, part := range []string{"one return", "bounds check", "fixed-size element"} {
			if !strings.Contains(joined, part) {
				t.Errorf("%s: evidence omits %q: %s", target.anchor, part, joined)
			}
		}
		if strings.Contains(joined+result.Reason, "in bounds") || strings.Contains(joined, "in range") ||
			strings.Contains(joined, "safe") || strings.Contains(joined, "allocat") ||
			strings.Contains(joined, "guard") {
			t.Errorf("%s: claims more than the element read: %s | %s", target.anchor, joined, result.Reason)
		}
		if result.Space != nil || carriesAForeignFact(result) {
			t.Errorf("%s: carried storage or foreign facts: %+v", target.anchor, result)
		}
	}
}

// TestElementReturnDirectSingle covers the single direct return of one element
// of an existing slice for every element kind the proof admits: the built-in
// string, a named string type, a pointer, a map, a channel, a slice (a checked
// element can itself be a slice), a fixed-cost struct, an interface including
// error, and a bidirectional channel element that legally narrows to the
// declared one-directional result, behind a plain parameter, a variable index
// and a length bound. The first case is the former Subscript refusal of
// value_return_test.go.
func TestElementReturnDirectSingle(t *testing.T) {
	checkElementSingleProof(t, decl(`func Subscript(v []string) string { return v[0] }`),
		"func Subscript", "return v[0]", establishedBound, 0)
	checkElementSingleProof(t, decl("type Label string",
		`func First(ls []Label) Label { return ls[0] }`),
		"func First", "return ls[0]", establishedBound, 0)
	checkElementSingleProof(t, decl("type Item struct{ Name string }", "type Set struct{ items []*Item }",
		`func (s *Set) At(i int) *Item { return s.items[i] }`),
		"func (s *Set)", "return s.items[i]", establishedBound, 0)
	checkElementSingleProof(t, decl(`func Cell(cells []map[string]int, i int) map[string]int { return cells[i] }`),
		"func Cell", "return cells[i]", establishedBound, 0)
	checkElementSingleProof(t, decl(`func Stream(chans []chan int, i int) chan int { return chans[i] }`),
		"func Stream", "return chans[i]", establishedBound, 0)
	checkElementSingleProof(t, decl(`func Narrow(chs []chan int, i int) <-chan int { return chs[i] }`),
		"func Narrow", "return chs[i]", establishedBound, 0)
	checkElementSingleProof(t, decl(`func Failure(fails []error, i int) error { return fails[i] }`),
		"func Failure", "return fails[i]", establishedBound, 0)
	checkElementSingleProof(t, decl(`func Boxed(vals []any, i int) any { return vals[i] }`),
		"func Boxed", "return vals[i]", establishedBound, 0)
	checkElementSingleProof(t, decl(`func At(xs []string, i int) string { return xs[i] }`),
		"func At", "return xs[i]", establishedBound, 0)
	checkElementSingleProof(t, decl(`func Rows(rows [][]int, i int) []int { return rows[i] }`),
		"func Rows", "return rows[i]", establishedBound, 0)
	// A fixed-cost struct element reads like the other element kinds; this is
	// the former aggregate-element refusal, whose struct the fixed-cost field
	// check admits.
	checkElementSingleProof(t, decl("type Pair struct{ A, B int; Name string }",
		`func Rows(rows []Pair, i int) Pair { return rows[i] }`),
		"func Rows", "return rows[i]", establishedBound, 0)
	// A named slice base and a field reached from a verified receiver qualify
	// like the plain slice parameter does.
	checkElementSingleProof(t, decl("type Pair struct{ A, B int; Name string }", "type Pairs []Pair",
		`func First(pairs Pairs, i int) Pair { return pairs[i] }`),
		"func First", "return pairs[i]", establishedBound, 0)
	checkElementSingleProof(t, decl("type Pair struct{ A, B int; Name string }", "type Box struct{ Values []Pair }",
		`func (b *Box) At(i int) Pair { return b.Values[i] }`),
		"func (b *Box)", "return b.Values[i]", establishedBound, 0)
	// A length bound in the index reaches the declaration as its assumption.
	checkElementSingleProof(t, decl(`func Tail(xs []string) string { return xs[len(xs)-1] }`),
		"func Tail", "return xs[len(xs)-1]", conditionalBound, 1)
}

// TestElementReturnDirectList covers the element read inside a fixed list, in
// a reference position and beside a scalar, a list mixing a string element with
// a pointer element, a list mixing a string element with a slice element, and a
// list holding a fixed-cost struct element.
func TestElementReturnDirectList(t *testing.T) {
	checkDirectProof(t, decl("type Item struct{ Name string }",
		`func At(items []*Item, i int) (*Item, bool) { return items[i], true }`),
		"func At", "return items[i], true", establishedBound, 0)
	checkDirectProof(t, decl("type Pair struct{ A, B int; Name string }",
		`func Rows(rows []Pair, i int) (Pair, bool) { return rows[i], true }`),
		"func Rows", "return rows[i], true", establishedBound, 0)
	checkDirectProof(t, decl("type Item struct{ Name string }",
		`func First(fails []error, ok bool) (error, bool) { return fails[0], ok }`),
		"func First", "return fails[0], ok", establishedBound, 0)
	checkDirectProof(t, decl("type Item struct{ Name string }",
		`func Pair(names []string, items []*Item, i int) (string, *Item) { return names[i], items[i] }`),
		"func Pair", "return names[i], items[i]", establishedBound, 0)
	checkDirectProof(t, decl(`func Pair(rows [][]int, names []string, i int) ([]int, string) { return rows[i], names[i] }`),
		"func Pair", "return rows[i], names[i]", establishedBound, 0)
}

// TestElementReturnGuarded covers the guarded element read: a pointer element
// behind a flag, an error element behind a nil arm, a slice element that is
// itself a slice behind a flag, a length-bound index merging with the nil
// assumption, and a fixed-cost struct element behind a length guard.
func TestElementReturnGuarded(t *testing.T) {
	checkGuardReturn(t, decl("type Item struct{ Name string }",
		`func Head(items []*Item, ok bool) *Item { if !ok { return nil }; return items[0] }`),
		"Head", conditionalBound, 1)
	checkGuardReturn(t, decl(
		`func First(fails []error, ok bool) error { if !ok { return nil }; return fails[0] }`),
		"First", conditionalBound, 1)
	checkGuardReturn(t, decl(
		`func Row(rows [][]int, i int, ok bool) []int { if !ok { return nil }; return rows[i] }`),
		"Row", conditionalBound, 1)
	checkGuardReturn(t, decl("type Item struct{ Name string }",
		`func At(items []*Item) *Item { if len(items) == 0 { return nil }; return items[len(items)-1] }`),
		"At", conditionalBound, 2)
	// A struct element behind a length guard: the guard's len carries its
	// assumption, and the plain index adds none.
	checkGuardReturn(t, decl("type Pair struct{ A, B int; Name string }",
		`func Rows(rows []Pair) (Pair, bool) { if len(rows) == 0 { return Pair{}, false }; return rows[0], true }`),
		"Rows", conditionalBound, 1)
}

// TestElementReturnInputRestrictions keeps the single-result rule's input and
// receiver restrictions on the element read: a variadic signature, a value
// receiver with an array field and an aggregate parameter stay unknown even
// when the read itself would qualify.
func TestElementReturnInputRestrictions(t *testing.T) {
	for _, tt := range []struct{ name, function, src string }{
		{"a variadic signature", "Spread", decl(
			`func Spread(xs []string, rest ...int) string { return xs[0] }`,
		)},
		{"a value receiver with an array field", "First", decl("type Pair struct{ Data [512]int }",
			`func (p Pair) First(xs []string, i int) string { return xs[i] }`,
		)},
		{"an aggregate parameter", "First", decl("type Pair struct{ A, B int }",
			`func First(p Pair, xs []string, i int) string { return xs[i] }`,
		)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed: %v\n  source: %s", report.TypeErrors, tt.src)
			}
			result := declarationOf(t, report, tt.function)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("%s reports %s, want %s\n  reason: %s", tt.function, got, boundUnknown, result.Reason)
			}
		})
	}
}

// TestElementReturnRefusals covers the reads the rule turns away. Each keeps
// the signature the single-return rule admits, so the refused part is the read
// itself: a base that is not a plain slice reference, an element or subscript
// that does not carry the declared type, a conversion, or an index the rules
// cannot cost. The array-field aggregate is the exception: its fields fail the
// fixed-cost field check, so no struct position ever validates for it.
func TestElementReturnRefusals(t *testing.T) {
	for _, tt := range []struct{ name, function, src string }{
		{"a map base", "Cell", decl(
			`func Cell(words map[int]string, k int) string { return words[k] }`,
		)},
		{"an array base", "Head", decl("type Box struct{ Names [2]string }",
			`func Head(b *Box) string { return b.Names[1] }`,
		)},
		{"a nested subscript", "Cell", decl(
			`func Cell(rows [][]string, i int) string { return rows[0][1] }`,
		)},
		{"a slice view base", "Head", decl(
			`func Head(xs []string, i int) string { return xs[1:][0] }`,
		)},
		{"a call base", "Head", decl("func rest(xs []string) []string { return xs }",
			`func Head(xs []string) string { return rest(xs)[0] }`,
		)},
		{"an explicit conversion", "First", decl(
			`func First(rs []rune) string { return string(rs[0]) }`,
		)},
		{"a boxed element", "Wrap", decl(
			`func Wrap(v []string, i int) any { return v[i] }`,
		)},
		{"an aggregate with an array field", "Rows", decl("type Pair struct{ Data [2]int }",
			`func Rows(rows []Pair, i int) Pair { return rows[i] }`,
		)},
		{"a function-value index", "At", decl("var work func() int",
			`func At(xs []string, i int) string { return xs[work()] }`,
		)},
		{"a call index", "At", decl(
			`func At(xs []string, f func() int) string { return xs[f()] }`,
		)},
		{"a non-identical element", "Pick", decl("type Row []int",
			`func Pick(xs []Row) []int { return xs[0] }`,
		)},
		{"a view of a slice element", "Cell", decl(
			`func Cell(rows [][]int, i int) []int { return rows[i][:] }`,
		)},
		{"a nested subscript of a slice element", "Cell", decl(
			`func Cell(rows [][][]int, i, j int) []int { return rows[i][j] }`,
		)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkGuardRefusal(t, tt.src, tt.function)
		})
	}
}

// TestElementReturnIllTypedConversion keeps the ill-typed near miss of the
// element proof: a defined string element does not supply the built-in string,
// so the declaration is malformed, the type error is found first, and the bound
// stays unknown.
func TestElementReturnIllTypedConversion(t *testing.T) {
	checkGuardIllTyped(t, decl("type Label string",
		`func First(ls []Label, i int) string { return ls[i] }`), "First")
}

// TestElementReturnGuardedRefusals holds the guard rule to the same reads: the
// shared element proof refuses a map base in a reference position and an index
// the rules cannot cost.
func TestElementReturnGuardedRefusals(t *testing.T) {
	for _, tt := range []struct{ name, function, src string }{
		{"a map lookup", "Get", decl(
			`func Get(m map[int]string, k int, ok bool) (string, bool) { if m == nil || ok { return "", false }; return m[k], true }`,
		)},
		{"a boxed element", "Wrap", decl(
			`func Wrap(v []string, ok bool) any { if len(v) == 0 { return nil }; return v[0] }`,
		)},
		{"an uncosted index", "At", decl("type Item struct{ Name string }", "var work func() int",
			`func At(items []*Item, ok bool) *Item { if !ok { return nil }; return items[work()] }`,
		)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkGuardRefusal(t, tt.src, tt.function)
		})
	}
}

// TestElementReturnEvidence checks what the proof of an element read says: the
// index, the bounds check and the fixed-size copy, and no claim of safety,
// allocation or space. A list mixing a string element with a reference element
// mentions the indexed work once, in the element clause rather than the
// string-only clause.
func TestElementReturnEvidence(t *testing.T) {
	checkGuardProof(t, decl("type Item struct{ Name string }",
		`func Head(items []*Item, ok bool) *Item { if !ok { return nil }; return items[0] }`),
		"Head",
		[]string{"fixed-size descriptor", "bounds check", "fixed-size element"},
		[]string{"each indexed string result", "in bounds", "in range", "allocat", "safety"})

	report, _ := analyzeSource(t, decl("type Item struct{ Name string }",
		`func Pair(names []string, items []*Item, i int) (string, *Item) { return names[i], items[i] }`))
	declaration := declarationOf(t, report, "Pair")
	joined := strings.Join(declaration.Time.Evidence, " ")
	if got := strings.Count(joined, "bounds check"); got != 1 {
		t.Errorf("the indexed work is mentioned %d times, want once: %s", got, joined)
	}
	if !strings.Contains(joined, "each indexed result includes") {
		t.Errorf("the element clause is missing: %s", joined)
	}
	if strings.Contains(joined, "each indexed string result") {
		t.Errorf("the string-only clause is inaccurate for a mixed list: %s", joined)
	}
}

// TestElementReturnScope counts where the proof lands: a single direct return
// is proved on the declaration and its sole return only, while a guarded read
// is proved on the declaration alone and the guard and the returns keep the
// standalone results the ordinary rules give them.
func TestElementReturnScope(t *testing.T) {
	report, _ := analyzeSource(t, decl(`func Subscript(v []string) string { return v[0] }`))
	supported := 0
	for _, result := range report.Results {
		if result.Supported() {
			supported++
		}
	}
	if supported != 2 {
		t.Errorf("%d supported results, want the declaration and its return:\n%s", supported, dumpResults(report))
	}

	checkGuardScope(t, decl("type Item struct{ Name string }",
		`func At(items []*Item, ok bool) *Item { if !ok { return nil }; return items[0] }`),
		"At", conditionalBound, "if !ok", `return nil`, "return items[0]")
}

// TestElementReturnInvalidComponents keeps the invalid-component refusal: a
// slice with an invalid element leaves its element read unknown while a
// well-typed sibling keeps its proof.
func TestElementReturnInvalidComponents(t *testing.T) {
	src := decl("type Q []Absent", "func F(x []Q) Q { return x[0] }",
		"func Good(x []string) string { return x[0] }")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || declarationOf(t, report, "F").Time.Supported() ||
		!declarationOf(t, report, "Good").Time.Supported() {
		t.Error("invalid or unrelated type handled incorrectly")
	}
}
