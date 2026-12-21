package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// checkDirectProof asserts the declaration and its sole return carry the same
// supported bound with the expected assumption count. The proof explains the
// fixed list of fixed-size values, refers to no guard, promises no safety and
// carries no storage.
func checkDirectProof(t *testing.T, src, declaration, closing, want string, assumptions int) {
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
		for _, part := range []string{"one return", "list is fixed", "fixed-size value"} {
			if !strings.Contains(joined, part) {
				t.Errorf("%s: evidence omits %q: %s", target.anchor, part, joined)
			}
		}
		// nil enters only through the assumption of a returned nil literal, so
		// the evidence of a list without one must not mention nil at all.
		nilFree := true
		for _, assumption := range result.Time.Assumptions {
			if strings.Contains(assumption, "nil") {
				nilFree = false
			}
		}
		if nilFree && strings.Contains(joined, "nil") {
			t.Errorf("%s: evidence mentions nil without a nil result: %s", target.anchor, joined)
		}
		if strings.Contains(joined+result.Reason, "guard") || strings.Contains(joined, "in range") ||
			strings.Contains(joined, "safe") || strings.Contains(joined, "allocat") {
			t.Errorf("%s: claims more than the fixed list: %s | %s", target.anchor, joined, result.Reason)
		}
		if result.Space != nil || carriesAForeignFact(result) {
			t.Errorf("%s: carried storage or foreign facts: %+v", target.anchor, result)
		}
	}
}

// TestDirectResultsPositions covers every result position the rule accepts
// beside another: an existing reference, a string, a read of an existing
// []string element, a view, a scalar, an error position and the predeclared
// nil. Unnamed parameters qualify like named ones, and no parameter owes a
// nil test, which is where the direct input restrictions stay separate from
// the guard's.
func TestDirectResultsPositions(t *testing.T) {
	const header = `package demo

type Box struct{ Values []string }
type Row struct{ Name string; Active bool }
`
	for _, tt := range []struct {
		name, declaration, closing, want string
		assumptions                      int
	}{
		{"reference beside nil", "func Read(data []byte) ([]byte, error) { return data, nil }", "return data, nil", conditionalBound, 1},
		{"two substrings", "func Split(s string, i int) (string, string) { return s[:i], s[i:] }", "return s[:i], s[i:]", establishedBound, 0},
		{"method pair", "func (r *Row) Pair() (string, bool) { return r.Name, r.Active }", "return r.Name, r.Active", establishedBound, 0},
		{"element read beside a reference", "func Tagged(b *Box, i int) ([]string, string) { return b.Values, b.Values[i] }", "return b.Values, b.Values[i]", establishedBound, 0},
		{"view beside nil", "func Viewed(values []int, i int) ([]int, error) { return values[:i], nil }", "return values[:i], nil", conditionalBound, 1},
		{"existing error beside a scalar", "func Wrapped(e error) (error, bool) { return e, true }", "return e, true", establishedBound, 0},
		{"length beside a reference", "func Counted(values []int) ([]int, int) { return values, len(values) }", "return values, len(values)", conditionalBound, 1},
		{"a pointer beside a scalar", "func Held(b *Box) (*Box, bool) { return b, true }", "return b, true", establishedBound, 0},
		{"three positions", "func Triple(v string, ok bool, err error) (string, bool, error) { return v, ok, err }", "return v, ok, err", establishedBound, 0},
		{"unnamed parameters", `func Pick(bool, []string) (string, bool) { return "", true }`, `return "", true`, establishedBound, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkDirectProof(t, header+tt.declaration+"\n", tt.declaration, tt.closing, tt.want, tt.assumptions)
		})
	}
}

// TestDirectResultsStructValues covers the fixed-cost struct kind in a direct
// list: a local non-generic named struct whose declared fields all have fixed
// cost. An empty literal zero-initializes the value in place, a plain variable
// of the exact type is copied, an alias resolves to the struct it denotes, and
// a grouped field declaration such as A, B int holds two fields. The
// declaration and its sole return carry the same bound, and a returned nil
// error neighbour adds its assumption.
func TestDirectResultsStructValues(t *testing.T) {
	const header = `package demo

type State struct{ A, B int; Tags []string }
type Alias = State

var Zero State
`
	for _, tt := range []struct {
		name, declaration, closing, want string
		assumptions                      int
	}{
		{"an empty literal beside nil", "func Miss() (State, error) { return State{}, nil }", "return State{}, nil", conditionalBound, 1},
		{"an aliased empty literal", "func AliasMiss() (State, bool) { return Alias{}, false }", "return Alias{}, false", establishedBound, 0},
		{"a plain variable beside a scalar", "func Held() (State, bool) { return Zero, true }", "return Zero, true", establishedBound, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkDirectProof(t, header+tt.declaration+"\n", tt.declaration, tt.closing, tt.want, tt.assumptions)
		})
	}
}

// TestDirectResultsStructValuePaths covers the single direct return of an
// existing fixed-cost struct value: a field path rooted in the receiver, an
// alias of the declared type, a plain variable and the same field path in a
// list. Each proof lands on the declaration and its sole return, established
// with no assumption, no storage and no safety claim.
func TestDirectResultsStructValuePaths(t *testing.T) {
	const header = `package demo

type Target struct{ A, B string }
type Inner struct{ val Target }
type Box struct{ inner *Inner }
type Alias = Target

var spare Target
`
	for _, tt := range []struct {
		name, declaration, closing string
	}{
		{"a field path alone", "func (b *Box) Get() Target { return b.inner.val }", "return b.inner.val"},
		{"a field path beside a scalar", "func (b *Box) GetOrMiss() (Target, bool) { return b.inner.val, true }", "return b.inner.val, true"},
		{"an aliased result", "func (b *Box) Label() Alias { return b.inner.val }", "return b.inner.val"},
		{"a plain variable", "func Held() Target { return spare }", "return spare"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := header + tt.declaration + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			for _, target := range []struct {
				kind   analysis.TargetKind
				anchor string
			}{
				{analysis.TargetFunction, tt.declaration},
				{analysis.TargetStatement, tt.closing},
			} {
				result := wantResult(t, report, src, target.kind, target.anchor)
				if got := describeBound(result); got != establishedBound {
					t.Errorf("%s: bound = %s, want %s\n  reason: %s", target.anchor, got, establishedBound, result.Reason)
				}
				if assumptions := result.Time.Assumptions; len(assumptions) != 0 {
					t.Errorf("%s: assumptions = %v, want none", target.anchor, assumptions)
				}
				if result.Space != nil || carriesAForeignFact(result) {
					t.Errorf("%s: carried storage or foreign facts: %+v", target.anchor, result)
				}
			}
		})
	}
}

// TestGuardedStructFieldPaths covers the verified field path under the guard
// rule: a nil-guarded method returning one field of the struct it reaches
// through its receiver. The proof lands on the declaration alone, conditional
// on the predeclared nil, and each guarded return stays unknown in isolation.
func TestGuardedStructFieldPaths(t *testing.T) {
	src := decl(
		"type Target struct{ A, B string }",
		"type Inner struct{ val Target }",
		"type Box struct{ inner *Inner }",
		"func (b *Box) Get() Target { if b == nil || b.inner == nil { return Target{} }; return b.inner.val }",
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	result := wantResult(t, report, src, analysis.TargetFunction, "func (b *Box) Get")
	if got := describeBound(result); got != conditionalBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
	}
	if len(result.Time.Assumptions) != 1 || !strings.Contains(result.Time.Assumptions[0], "nil") {
		t.Errorf("assumptions = %v, want the predeclared nil alone", result.Time.Assumptions)
	}
	for _, anchor := range []string{"return Target{}", "return b.inner.val"} {
		if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, anchor)); got != boundUnknown {
			t.Errorf("the return %q reports %s, want it to stay unknown", anchor, got)
		}
	}
}

// TestDirectResultsEvidenceKinds keeps the list evidence honest about the
// shapes a list holds: a list with no struct result keeps the non-struct
// wording and names no struct, and a list holding one names the fixed-cost
// struct kind. Echo holds a slice beside a scalar, and the pair holds a struct
// beside a scalar; both land established on the declaration and its sole
// return, with no assumption.
func TestDirectResultsEvidenceKinds(t *testing.T) {
	for _, tt := range []struct {
		name, src, declaration, closing string
		want, avoid                     []string
	}{
		{
			"a list without a struct names none",
			decl("func Echo(data []byte) ([]byte, bool) { return data, true }"),
			"func Echo", "return data, true",
			[]string{"a scalar, a string, a slice or a reference"},
			[]string{"struct", "zero-initializ"},
		},
		{
			"a list with a struct names the kind",
			decl("type Pair struct{ Name string }", "func F() (Pair, bool) { return Pair{}, true }"),
			"func F", "return Pair{}, true",
			[]string{"a fixed-cost struct copied or zero-initialized over its declared fields"},
			nil,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			for _, target := range []struct {
				kind   analysis.TargetKind
				anchor string
			}{
				{analysis.TargetFunction, tt.declaration},
				{analysis.TargetStatement, tt.closing},
			} {
				result := wantResult(t, report, tt.src, target.kind, target.anchor)
				if got := describeBound(result); got != establishedBound {
					t.Errorf("%s: bound = %s, want %s\n  reason: %s", target.anchor, got, establishedBound, result.Reason)
				}
				if assumptions := result.Time.Assumptions; len(assumptions) != 0 {
					t.Errorf("%s: assumptions = %v, want none", target.anchor, assumptions)
				}
				joined := strings.Join(result.Time.Evidence, " ")
				for _, part := range tt.want {
					if !strings.Contains(joined, part) {
						t.Errorf("%s: evidence omits %q: %s", target.anchor, part, joined)
					}
				}
				for _, part := range tt.avoid {
					if strings.Contains(joined, part) {
						t.Errorf("%s: evidence claims %q without a struct result: %s", target.anchor, part, joined)
					}
				}
			}
		})
	}
}

// TestGuardedStructResults covers the struct kind under the guard rule: the
// proof lands on the declaration alone, each guarded return stays unknown in
// isolation, and a nil error neighbour adds its assumption. A path the struct
// position cannot carry leaves the declaration unknown.
func TestGuardedStructResults(t *testing.T) {
	src := decl(
		"type State struct{ A, B int; Tags []string }",
		"func OrDefault(ok bool, s State) State { if ok { return s }; return State{} }",
		"func Missed(ok bool, s State) (State, error) { if ok { return s, nil }; return State{}, nil }",
		"func Broken(ok bool, s State) State { if ok { return s }; return State{A: 1} }",
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	if got := describeBound(declarationOf(t, report, "OrDefault")); got != establishedBound {
		t.Errorf("OrDefault: bound = %s, want %s", got, establishedBound)
	}
	missed := declarationOf(t, report, "Missed")
	if got := describeBound(missed); got != conditionalBound {
		t.Errorf("Missed: bound = %s, want %s\n  reason: %s", got, conditionalBound, missed.Reason)
	}
	if assumptions := missed.Time.Assumptions; len(assumptions) != 1 || !strings.Contains(assumptions[0], "nil") {
		t.Errorf("Missed: assumptions = %v, want the predeclared nil alone", assumptions)
	}
	if got := describeBound(declarationOf(t, report, "Broken")); got != boundUnknown {
		t.Errorf("Broken: bound = %s, want %s\n  reason: %s", got, boundUnknown, declarationOf(t, report, "Broken").Reason)
	}
	// The guarded declaration proves nothing on its returns: each stays
	// unknown in isolation.
	for _, anchor := range []string{"return s }", "return State{} }", "return s, nil }", "return State{}, nil }"} {
		if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, anchor)); got != boundUnknown {
			t.Errorf("the return %q reports %s, want it to stay unknown", anchor, got)
		}
	}
}

// TestDirectResultsAssumptionOrder states the assumptions in first-use order:
// a bound read enters where it stands and the predeclared nil follows it,
// however the positions are ordered.
func TestDirectResultsAssumptionOrder(t *testing.T) {
	for _, tt := range []struct {
		name, declaration string
		want              []string
	}{
		{"a length bound then nil", "func Trimmed(values []int, i int) ([]int, error) { return values[len(values):i], nil }",
			[]string{"len", "nil"}},
		{"a capacity bound then nil", "func Shifted(values []int, i int) ([]int, error) { return values[i:cap(values)], nil }",
			[]string{"cap", "nil"}},
		{"nil then a length bound", "func Mixed(err error, values []int, i int) (error, []int) { return nil, values[len(values):i] }",
			[]string{"nil", "len"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := decl(tt.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			result := wantResult(t, report, src, analysis.TargetFunction, "func ")
			if got := describeBound(result); got != conditionalBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
			}
			if len(result.Time.Assumptions) != len(tt.want) {
				t.Fatalf("%d assumptions, want %d: %v", len(result.Time.Assumptions), len(tt.want), result.Time.Assumptions)
			}
			for position, part := range tt.want {
				if !strings.Contains(result.Time.Assumptions[position], part) {
					t.Errorf("assumption %d is %q, want it to state %s", position, result.Time.Assumptions[position], part)
				}
			}
		})
	}
}

// TestDirectResultsWriterShape covers the real io.Writer shape: a method on a
// valid empty struct receiver returning the length of its parameter beside
// nil. Both assumptions enter in first-use order, on the declaration and on
// its sole return.
func TestDirectResultsWriterShape(t *testing.T) {
	const src = `package demo

type Discard struct{}

func (d Discard) Write(p []byte) (int, error) { return len(p), nil }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, target := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetFunction, "func ("},
		{analysis.TargetStatement, "return len(p), nil"},
	} {
		result := wantResult(t, report, src, target.kind, target.anchor)
		if got := describeBound(result); got != conditionalBound {
			t.Fatalf("%s: bound = %s, want %s\n  reason: %s", target.anchor, got, conditionalBound, result.Reason)
		}
		assumptions := result.Time.Assumptions
		if len(assumptions) != 2 || !strings.Contains(assumptions[0], "len") ||
			!strings.Contains(assumptions[1], "nil") {
			t.Errorf("%s: assumptions = %v, want the length bound then the predeclared nil",
				target.anchor, assumptions)
		}
	}
}

// TestDirectResultsKeepsIsolation holds the line the direct rule must not
// move: a statement before the return keeps the declaration unknown, a
// guarded list is proved by the guard rule and keeps its own scope, and an
// all-scalar list keeps the general return rule.
func TestDirectResultsKeepsIsolation(t *testing.T) {
	// A write before the return: the body is not one return, so no direct
	// proof exists and the list stays unknown.
	src := decl("func Guarded(values []int, i int) ([]int, error) { values[0] = i; return values, nil }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetFunction, "func ")); got != boundUnknown {
		t.Errorf("bound = %s, want %s", got, boundUnknown)
	}

	// A guarded list: the guard rule proves the declaration and leaves each of
	// its returns unknown in isolation.
	src = decl("func Guarded(values []int, i int) ([]int, error) { if i < 0 { return nil, nil }; return values, nil }")
	report, _ = analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	result := wantResult(t, report, src, analysis.TargetFunction, "func ")
	if got := describeBound(result); got != conditionalBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
	}
	if !strings.Contains(result.Reason, "condition") {
		t.Errorf("reason %q does not state the guarded shape", result.Reason)
	}
	for _, anchor := range []string{"return nil, nil", "return values, nil"} {
		if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, anchor)); got != boundUnknown {
			t.Errorf("the return %q reports %s, want it to stay unknown", anchor, got)
		}
	}

	// An all-scalar list keeps the general return rule: established, but with
	// the scalar return's own reason, not the fixed-list proof.
	src = decl("func pair(x int) (int, bool) { return x, true }")
	report, _ = analyzeSource(t, src)
	result = wantResult(t, report, src, analysis.TargetFunction, "func ")
	if got := describeBound(result); got != establishedBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
	}
	if strings.Contains(result.Reason, "fixed list") {
		t.Errorf("the all-scalar list carries the direct proof: %s", result.Reason)
	}
}

// TestDirectResultsRefusals covers the near misses: work in a position the
// list cannot carry, a signature or input the rule never accepts, and a list
// the shared position loop refuses. Each stays unknown.
func TestDirectResultsRefusals(t *testing.T) {
	for _, tt := range []struct{ name, src, function string }{
		{"an allocation in the slice position", decl("func F() ([]int, bool) { return make([]int, 0), true }"), "func F"},
		{"an unknown call in the slice position", decl("var work func() []int\nfunc F() ([]int, bool) { return work(), true }"), "func F"},
		{"an unknown call in the scalar position", decl("var work func() bool\nfunc F(v []int) ([]int, bool) { return v, work() }"), "func F"},
		{"an unknown call in a middle position", decl("var work func() bool\nfunc F(v []int) ([]int, bool, error) { return v, work(), nil }"), "func F"},
		{"an unknown call in the string position", decl("var work func() string\nfunc F() (string, bool) { return work(), true }"), "func F"},
		{"an unknown call in the reference position", decl("var work func() error\nfunc F() (error, bool) { return work(), true }"), "func F"},
		{"an implicit tuple", decl("func pair(xs []int) ([]int, bool)\nfunc F(xs []int) ([]int, bool) { return pair(xs) }"), "func F"},
		{"a boxed value", decl("func F(v string) (any, bool) { return v, true }"), "func F"},
		{"a conversion", decl("type Label string\nfunc F(v Label) (string, bool) { return string(v), true }"), "func F"},
		{"an unknown bound", decl("func F(values []int) ([]int, bool) { return values[sum(values):], true }\nfunc sum(values []int) int { total := 0; for _, v := range values { total += v }; return total }"), "func F"},
		{"a composite literal base", decl("func F() ([]int, bool) { return []int{1}[:], true }"), "func F"},
		{"a named result", decl("func F(v []int) (out []int, ok bool) { return v, true }"), "func F"},
		{"a generic function", decl("func F[T any](v T) ([]T, bool) { return nil, true }"), "func F"},
		{"an aggregate parameter", decl("type Pair struct{ Name string }\nfunc F(p Pair) ([]int, bool) { return nil, true }"), "func F"},
		{"an aggregate result", decl("type Pair struct{ Data [512]int }\nfunc F() (Pair, bool) { return Pair{}, true }"), "func F"},
		{"a nonempty struct literal", decl("type State struct{ A, B int; Tags []string }\nfunc F() (State, bool) { return State{A: 1}, true }"), "func F"},
		{"a single struct field of another type", decl("type Target struct{ A string }\ntype Other struct{ val struct{ A string } }\nfunc Get(b *Other) Target { return b.val }"), "func Get"},
		{"a call in the field root", decl("type Target struct{ A string }\ntype Inner struct{ val Target }\nvar lookup func() Inner\nfunc Get() Target { return lookup().val }"), "func Get"},
		{"an index in the field root", decl("type Target struct{ A string }\ntype Inner struct{ val Target }\ntype Box struct{ items []Inner }\nfunc (b *Box) Get() Target { return b.items[0].val }"), "func ("},
		{"a conversion of a struct value", decl("type Target struct{ A string }\ntype Inner struct{ val Target }\ntype Box struct{ inner *Inner }\nfunc (b *Box) Get() Target { return Target(b.inner.val) }"), "func ("},
		{"a nonempty literal behind a receiver", decl("type Target struct{ A string }\ntype Box struct{}\nfunc (b *Box) Get() Target { return Target{A: \"x\"} }"), "func ("},
		{"an array-containing struct result", decl("type Wrap struct{ Data [512]int }\nvar spare Wrap\nfunc Get() Wrap { return spare }"), "func Get"},
		{"an unsupported receiver for a struct field", decl("type Target struct{ A string }\ntype Inner struct{ val Target }\ntype Big struct{ inner *Inner; pad [8]byte }\nfunc (b Big) Get() Target { return b.inner.val }"), "func ("},
		{"a named struct result", decl("type Target struct{ A string }\ntype Inner struct{ val Target }\ntype Box struct{ inner *Inner }\nfunc (b *Box) Get() (out Target) { return b.inner.val }"), "func ("},
		{"variadic parameters", decl("func F(v []int, rest ...string) ([]int, bool) { return v, true }"), "func F"},
		{"a value receiver with an array field", decl("type Pair struct{ Data [512]int }\nfunc (p Pair) F() ([]int, bool) { return nil, true }"), "func ("},
		{"a defined string receiver", decl("type Label string\nfunc (l Label) F(s string) (string, bool) { return s, true }"), "func ("},
		{"an aggregate method parameter", decl("type Pair struct{ Name string }\ntype Row struct{ Name string }\nfunc (r *Row) F(p Pair) ([]int, bool) { return nil, true }"), "func ("},
		{"a shadowed string result", decl("type string interface{}\nfunc F(x int) (string, bool) { return nil, true }"), "func F"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed: %v\n  source: %s", report.TypeErrors, tt.src)
			}
			result := wantResult(t, report, tt.src, analysis.TargetFunction, tt.function)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
			}
		})
	}
}

// TestDirectResultsInvalidComponents keeps the invalid-component refusals: a
// type with an invalid component leaves its list unknown while a well-typed
// sibling keeps its proof.
func TestDirectResultsInvalidComponents(t *testing.T) {
	for _, definition := range []string{
		"type Q []Absent",
		"type Q map[[]int]int",
	} {
		src := decl(definition, "func F(x Q) (Q, bool) { return x, true }",
			"func Good(x string) (string, bool) { return x, true }")
		report, _ := analyzeSource(t, src)
		if !report.IllTyped || declarationOf(t, report, "F").Time.Supported() ||
			!declarationOf(t, report, "Good").Time.Supported() {
			t.Errorf("%s: invalid or unrelated type handled incorrectly", definition)
		}
	}
}

// TestDirectResultsScope counts where the proof lands: the declaration and its
// sole return only.
func TestDirectResultsScope(t *testing.T) {
	src := decl("func Read(data []byte) ([]byte, error) { return data, nil }")
	report, _ := analyzeSource(t, src)
	supported := 0
	for _, result := range report.Results {
		if result.Supported() {
			supported++
		}
	}
	if supported != 2 {
		t.Errorf("%d supported results, want the declaration and its return:\n%s", supported, dumpResults(report))
	}
}
