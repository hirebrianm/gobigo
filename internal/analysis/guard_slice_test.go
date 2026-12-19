package analysis_test

import "testing"

// TestGuardedSliceReturns covers the guard rule over slice descriptor results
// alone and beside scalars, strings and other slices: a nil arm, an existing
// slice, views with checked bounds, named and aliased slices, a variable named
// nil, and assumptions from every position. Every position is proved on its
// own path, and each assumption reaches the declaration exactly once.
func TestGuardedSliceReturns(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"a bounded view beside a flag", "Take", decl(
			`func Take(data []byte, n int) ([]byte, bool) { if n < 0 || n > len(data) { return nil, false }; return data[:n:n], true }`,
		), conditionalBound, 2},
		{"a choice between existing slices", "Pick", decl(
			`func Pick(xs, ys []int, left bool) ([]int, bool) { if !left { return ys, false }; return xs, true }`,
		), establishedBound, 0},
		{"a choice between existing slices alone", "Pick", decl(
			`func Pick(xs, ys []int, left bool) []int { if !left { return ys }; return xs }`,
		), establishedBound, 0},
		{"a lone subslice", "Head", decl(
			`func Head(xs []int, n int) []int { if n < 0 { return nil }; return xs[:n] }`,
		), conditionalBound, 1},
		{"a nil path", "None", decl(
			`func None(xs []int, ok bool) []int { if !ok { return nil }; return xs }`,
		), conditionalBound, 1},
		{"a split into two subslices", "Split", decl(
			`func Split(xs []int, at int) ([]int, []int) { if at < 0 { return nil, nil }; return xs[:at], xs[at:] }`,
		), conditionalBound, 1},
		{"a slice beside a scalar", "Pair", decl(
			`func Pair(x int, xs []int) (int, []int) { if x < 0 { return 0, nil }; return x, xs[:x] }`,
		), conditionalBound, 1},
		{"a string, a slice and a flag", "Mixed", decl(
			`func Mixed(s string, data []byte) (string, []byte, bool) { if len(s) == 0 { return "", nil, false }; return s, data[:1], true }`,
		), conditionalBound, 2},
		{"a view behind an eligible receiver", "Head", decl(
			"type Box struct{ Values []int }",
			`func (b *Box) Head() ([]int, bool) { if b == nil { return nil, false }; return b.Values[:1], true }`,
		), conditionalBound, 1},
		{"a named slice", "Named", decl(
			"type Names []int",
			`func Named(names Names, ok bool) (Names, bool) { if !ok { return nil, false }; return names[:1], true }`,
		), conditionalBound, 1},
		{"an aliased slice", "Aliased", decl(
			"type Rows = []int",
			`func Aliased(rows Rows, ok bool) ([]int, bool) { if !ok { return nil, false }; return rows[:1], true }`,
		), conditionalBound, 1},
		{"a nested and a three-index view", "Nested", decl(
			`func Nested(xs []int, a, b, c int) ([]int, []int) { if a > b { return nil, nil }; return xs[a:b][:c], xs[:b:c] }`,
		), conditionalBound, 1},
		{"assumptions across slots", "Cross", decl(
			`func Cross(xs, ys []int, ok bool) ([]int, int, bool) { if !ok { return nil, 0, false }; return xs[:cap(ys)], len(xs), true }`,
		), conditionalBound, 3},
		{"a variable named nil is a variable", "Pick", decl(
			`func Pick(nil []int, ok bool) ([]int, bool) { if ok { return nil, false }; return nil, true }`,
		), establishedBound, 0},
		{"a prefix and a length bound", "Sized", decl(
			`func Sized(xs []int, ok bool) ([]int, bool) { n := len(xs); if !ok { return nil, false }; return xs[:n], true }`,
		), conditionalBound, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedSliceReturnsRefusals covers the slice positions the rule turns
// away. Every fixture keeps the guard the rule admits, so the refused part is
// the expression itself: a value the rule does not read, a base that is not
// existing storage, a bound it cannot cost, or a type that is not the exact
// declared one. A lone map result is refused by its signature before any
// expression is read.
func TestGuardedSliceReturnsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a slice literal", "Late", decl(
			`func Late(x int) (int, []int) { if x < 0 { return 0, nil }; return x, []int{} }`,
		)},
		{"a make", "Built", decl(
			`func Built(x int) (int, []int) { if x < 0 { return 0, nil }; return x, make([]int, 0) }`,
		)},
		{"an append", "Grow", decl(
			`func Grow(xs []int, x int) (int, []int) { if x < 0 { return 0, nil }; return x, append(xs, x) }`,
		)},
		{"a call", "Rest", decl(
			"func rest(xs []int) []int { return xs }",
			`func Rest(xs []int, x int) (int, []int) { if x < 0 { return 0, nil }; return x, rest(xs) }`,
		)},
		{"a conversion", "Wrap", decl(
			`func Wrap(data []byte, x int) (int, []byte) { if x < 0 { return 0, nil }; return x, []byte(data[:1]) }`,
		)},
		{"an array base", "View", decl(
			"type Box struct{ Values [4]int }",
			`func (b *Box) View(x int) (int, []int) { if x < 0 { return 0, nil }; return x, b.Values[:1] }`,
		)},
		{"an indexed base", "Row", decl(
			`func Row(rows [][]int, i, x int) (int, []int) { if x < 0 { return 0, nil }; return x, rows[i][:1] }`,
		)},
		{"a call base", "View", decl(
			"func rest(xs []int) []int { return xs }",
			`func View(xs []int, x int) (int, []int) { if x < 0 { return 0, nil }; return x, rest(xs)[:1] }`,
		)},
		{"an unknown bound", "View", decl("var work func() int",
			`func View(xs []int, x int) (int, []int) { if x < 0 { return 0, nil }; return x, xs[work():] }`,
		)},
		{"an unknown inner bound in an else arm", "View", decl("var work func() int",
			`func View(xs []int, x int) (int, []int) { if x < 0 { return 0, nil } else { return 1, xs[work():][:1] } }`,
		)},
		{"a named type where []int is declared", "First", decl(
			"type Names []int",
			`func First(names Names, x int) ([]int, bool) { if x < 0 { return nil, false }; return names, true }`,
		)},
		{"a lone map result", "Solo", decl(
			`func Solo(xs map[int]int, x int) map[int]int { if xs == nil || x < 0 { return nil }; return nil }`,
		)},
		{"a lone slice with a computed bound", "Solo", decl("var work func() int",
			`func Solo(xs []int, x int) []int { if x < 0 { return nil }; return xs[work():] }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedSliceReturnsIllTyped isolates the malformed inputs: a slice
// position holding a value of another type and a return whose count does not
// match the declaration.
func TestGuardedSliceReturnsIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a string where a slice is declared", "Bad", decl(
			`func Bad(x int) (int, []int) { if x < 0 { return 0, "s" }; return x, nil }`)},
		{"one result where two are declared", "Short", decl(
			`func Short(x int) (int, []int) { if x < 0 { return 0 }; return x, nil }`)},
		{"a parameter named nil of another type", "Bad", decl(
			`func Bad(nil string, x int) (int, []int) { if x < 0 { return 0, nil }; return x, nil }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardIllTyped(t, tc.src, tc.function)
		})
	}
}

// TestGuardedSliceReturnsEvidence checks what the proof of a slice result list
// says. It names the fixed-size descriptor and the missing traversal, and a
// view adds its checked bounds and shared backing data. It claims no safety,
// no retention and no space, and a declaration without a slice result keeps
// the explanation it already had.
func TestGuardedSliceReturnsEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, src, function string
		required, forbidden []string
	}{
		{
			"a view result",
			decl(`func Take(data []byte, n int) ([]byte, bool) { if n < 0 || n > len(data) { return nil, false }; return data[:n:n], true }`),
			"Take",
			[]string{"fixed-size descriptor", "without traversing", "constant work per explicit bound", "backing data"},
			[]string{"in bounds", "in range", "allocat", "safety", "retention"},
		},
		{
			"existing slices without a view",
			decl(`func Pick(xs, ys []int, left bool) ([]int, bool) { if !left { return ys, false }; return xs, true }`),
			"Pick",
			[]string{"fixed-size descriptor", "without traversing"},
			[]string{"explicit bound", "backing data", "in bounds", "allocat"},
		},
		{
			"a lone subslice result",
			decl(`func Head(xs []int, n int) []int { if n < 0 { return nil }; return xs[:n] }`),
			"Head",
			[]string{"fixed-size descriptor", "without traversing", "constant work per explicit bound", "backing data"},
			[]string{"in bounds", "in range", "allocat", "safety", "retention"},
		},
		{
			"no slice result keeps its explanation",
			decl(`func Present(s string) (string, bool) { if s == "" { return "", false }; return s, true }`),
			"Present",
			[]string{"fixed-size descriptor", "one boolean condition"},
			[]string{"slice", "bounds check"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardProof(t, tc.src, tc.function, tc.required, tc.forbidden)
		})
	}
}

// TestGuardedSliceReturnsKeepScope holds the line the declaration proof must
// not move: the guard of a slice result list stays unknown in isolation, and
// the returns keep the standalone results the ordinary rules give them.
func TestGuardedSliceReturnsKeepScope(t *testing.T) {
	src := decl(`func Take(data []byte, n int) ([]byte, bool) { if n < 0 || n > len(data) { return nil, false }; return data[:n:n], true }`)
	checkGuardScope(t, src, "Take", conditionalBound, "if n < 0", `return nil, false`, "return data[:n:n], true")
}
