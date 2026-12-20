package analysis_test

import "testing"

// nodeType is the list node the fixtures read through, and shared by the cases
// that return a pointer to one.
const nodeType = "type Node struct{ next *Node }"

// TestGuardedReferenceReturns covers the guard rule over existing references: a
// pointer, a map, a channel and an interface, including error, alone and beside
// scalars, strings and slices, in every position and behind every guard form the
// rule admits. One shared proof reads each path: the predeclared nil, a value
// that already carries the exact declared type, or a bidirectional channel that
// legally narrows to the declared one-directional type. Every nil leaves the same
// assumption, which reaches the declaration once however many paths return one.
func TestGuardedReferenceReturns(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"a list getter", "Front", decl(
			nodeType,
			"type List struct{ n int; root Node }",
			`func (l *List) Front() *Node { if l.n == 0 { return nil }; return l.root.next }`,
		), conditionalBound, 1},
		{"a pointer beside a string", "Pick", decl(
			"type Row struct{ Name string }",
			`func Pick(r *Row) (string, *Row) { if r == nil { return "", nil }; return r.Name, r }`,
		), conditionalBound, 1},
		{"a map beside a scalar", "Late", decl(
			`func Late(x int) (int, map[int]int) { if x < 0 { return 0, nil }; return x, nil }`,
		), conditionalBound, 1},
		{"a lone map result", "Solo", decl(
			`func Solo(xs map[int]int, x int) map[int]int { if xs == nil || x < 0 { return nil }; return nil }`,
		), conditionalBound, 1},
		{"a lone channel result", "Hold", decl(
			`func Hold(c chan int) chan int { if c == nil { return nil }; return c }`,
		), conditionalBound, 1},
		{"a narrowed channel", "Narrow", decl(
			nodeType,
			`func Narrow(c chan *Node) <-chan *Node { if c == nil { return nil }; return c }`,
		), conditionalBound, 1},
		{"an error result", "OrNil", decl(
			`func OrNil(err error) error { if err == nil { return nil }; return err }`,
		), conditionalBound, 1},
		{"a string and a nil error", "Parse", decl(
			`func Parse(s string) (string, error) { if s == "" { return "", nil }; return s, nil }`,
		), conditionalBound, 1},
		{"a string and an existing error", "Parse", decl(
			`func Parse(s string, fallback error) (string, error) { if s == "" || fallback == nil { return "", nil }; return s, fallback }`,
		), conditionalBound, 1},
		{"a named interface result", "Pick", decl(
			"type Reader interface{ Read() int }",
			`func Pick(r Reader) Reader { if r == nil { return nil }; return r }`,
		), conditionalBound, 1},
		{"a named pointer type", "Pick", decl(
			nodeType, "type NodeRef *Node",
			`func Pick(n NodeRef) NodeRef { if n == nil { return nil }; return n }`,
		), conditionalBound, 1},
		{"an aliased interface", "Pick", decl(
			"type Reader interface{ Read() int }", "type Source = Reader",
			`func Pick(r Source) Source { if r == nil { return nil }; return r }`,
		), conditionalBound, 1},
		{"an unrelated field name inside the result", "Pick", decl(
			`func Pick(ok bool) *struct{ len int } { if ok { return nil }; return nil }`,
		), conditionalBound, 1},
		{"a reference behind a nil-tested receiver", "Label", decl(
			"type Row struct{ Count int }",
			`func (r *Row) Label() (*Row, bool) { if r == nil { return nil, false }; return r, true }`,
		), conditionalBound, 1},
		{"a reference in a middle position", "Middle", decl(
			nodeType,
			`func Middle(n *Node, ok bool) (bool, *Node, int) { if n == nil || ok { return false, nil, 0 }; return true, n, 1 }`,
		), conditionalBound, 1},
		{"a reference beside a string and a slice", "Mixed", decl(
			nodeType,
			`func Mixed(s string, xs []int, n *Node, ok bool) (string, []int, *Node, bool) { if n == nil || !ok { return "", nil, nil, false }; return s, xs, n, true }`,
		), conditionalBound, 1},
		{"an else arm", "Pick", decl(
			nodeType,
			`func Pick(n *Node, ok bool) *Node { if n == nil { return nil } else { return n } }`,
		), conditionalBound, 1},
		{"an else if chain", "Pick", decl(
			nodeType,
			`func Pick(n *Node, ok bool) *Node { if n == nil { return nil } else if ok { return n.next } else { return n } }`,
		), conditionalBound, 1},
		{"a chained guard", "Pick", decl(
			nodeType,
			`func Pick(n *Node, ok bool) *Node { if n == nil { return nil }; if ok { return n.next }; return n }`,
		), conditionalBound, 1},
		{"a length prefix", "Pick", decl(
			nodeType,
			`func Pick(n *Node, xs []int) *Node { step := len(xs); if n == nil || step < 0 { return nil }; return n.next }`,
		), conditionalBound, 2},
		{"a capacity initializer", "Pick", decl(
			nodeType,
			`func Pick(n *Node, xs []int) *Node { if k := cap(xs); n == nil || k < 0 { return nil }; return n.next }`,
		), conditionalBound, 2},
		{"a parenthesized nil", "Pick", decl(
			nodeType,
			`func Pick(n *Node, ok bool) *Node { if n == nil { return (nil) }; return n }`,
		), conditionalBound, 1},
		{"a concrete error type", "Report", decl(
			"type Failure struct{ Code int }",
			`func (f *Failure) Error() string { return "failed" }`,
			`func Report(f *Failure, ok bool) *Failure { if f == nil || ok { return nil }; return f }`,
		), conditionalBound, 1},
		{"two nils over two positions merge one assumption", "Split", decl(
			"type Box struct{ first *Node; second error }", nodeType,
			`func (b *Box) Split(ok bool) (*Node, error) { if b == nil || ok { return nil, nil }; return b.first, b.second }`,
		), conditionalBound, 1},
		{"a variable named nil is a variable", "Pick", decl(
			nodeType, "var nil *Node",
			`func Pick(ok bool) *Node { if ok { return nil }; return nil }`,
		), establishedBound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedReferenceReturnsRefusals covers what a reference position turns
// away. Most fixtures keep the guard and the signature the rule admits, so the
// refused part is the expression itself: a value the rule does not read, or a
// conversion — implicit or explicit — that hands back another type. The last one
// keeps a supported expression but spells its result with a reserved name the
// file redeclares, so the spelling denotes a type other than the one it names.
func TestGuardedReferenceReturnsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"an explicit dereference", "Deref", decl(
			"type Box struct{ Name string }",
			`func Deref(p **Box) *Box { if p == nil { return nil }; return *p }`,
		)},
		{"an address of", "Addressed", decl(
			"type Box struct{ Name string }", "var shared Box",
			`func Addressed(ok bool) *Box { if !ok { return nil }; return &shared }`,
		)},
		{"a new", "Fresh", decl(
			"type Box struct{ Name string }",
			`func Fresh(ok bool) *Box { if ok { return nil }; return new(Box) }`,
		)},
		{"a make", "Built", decl(
			`func Built(ok bool) map[int]int { if ok { return nil }; return make(map[int]int) }`,
		)},
		{"a map lookup", "Get", decl(
			nodeType,
			`func Get(m map[int]*Node, k int, ok bool) (*Node, bool) { if m == nil || ok { return nil, false }; return m[k], true }`,
		)},
		{"a channel receive", "Take", decl(
			nodeType,
			`func Take(c chan *Node) *Node { if c == nil { return nil }; return <-c }`,
		)},
		{"a call", "Made", decl(
			nodeType, "func fresh() *Node { return nil }",
			`func Made(ok bool) *Node { if ok { return nil }; return fresh() }`,
		)},
		{"an explicit conversion", "Cast", decl(
			nodeType,
			`func Cast(n *Node, ok bool) *Node { if n == nil { return nil }; return (*Node)(n) }`,
		)},
		{"a boxed concrete value", "Wrap", decl(
			`func Wrap(v string, ok bool) any { if v == "" || ok { return nil }; return v }`,
		)},
		{"a boxed typed value", "Load", decl(
			"type Failure struct{ Code int }",
			`func (f *Failure) Error() string { return "failed" }`,
			`func Load(f *Failure, ok bool) error { if f == nil || ok { return nil }; return f }`,
		)},
		{"a different interface", "Pick", decl(
			"type Reader interface{ Error() string }",
			`func Pick(r Reader, ok bool) error { if r == nil || ok { return nil }; return r }`,
		)},
		{"a different named type", "Pick", decl(
			nodeType, "type NodeRef *Node",
			`func Pick(n NodeRef) *Node { if n == nil { return nil }; return n }`,
		)},
		{"a pointer to a shadowed name", "Pick", decl(
			"type string interface{}",
			`func Pick(x *string, ok bool) *string { if x == nil || ok { return nil }; return x }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedReferenceReturnsIllTyped isolates the malformed input: a reference
// position handed a value of another type, where the checker's error comes first.
func TestGuardedReferenceReturnsIllTyped(t *testing.T) {
	checkGuardIllTyped(t, decl("type Box struct{ Name string }",
		`func Bad(b *Box, ok bool) *Box { if b == nil { return 0 }; return b }`), "Bad")
}

// TestGuardedReferenceReturnsEvidence checks what the proof of a reference result
// says. It names every returned value and the fixed-size descriptor behind it,
// and it never claims a string descriptor, an index, an allocation, safety or
// retention. A declaration without a reference keeps the explanation it had.
func TestGuardedReferenceReturnsEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, src, function string
		required, forbidden []string
	}{
		{
			"a reference beside a flag",
			decl(nodeType, `func Hold(n *Node, ok bool) (*Node, bool) { if n == nil || ok { return nil, false }; return n, true }`),
			"Hold",
			[]string{"every returned value", "fixed-size descriptor", "without traversing", "Θ(1)"},
			[]string{"one fixed-size string descriptor", "in bounds", "allocat", "safety", "retention", "backing data"},
		},
		{
			"a list mixing every kind",
			decl(nodeType, `func Mixed(s string, xs []int, n *Node, ok bool) (string, []int, *Node, bool) { if n == nil || !ok { return "", nil, nil, false }; return s, xs, n, true }`),
			"Mixed",
			[]string{"every returned value", "a string, a slice, or an existing reference", "fixed-size descriptor"},
			[]string{"one fixed-size string descriptor", "backing data", "allocat"},
		},
		{
			"no reference result keeps its explanation",
			decl(`func Present(s string) (string, bool) { if s == "" { return "", false }; return s, true }`),
			"Present",
			[]string{"fixed-size descriptor"},
			[]string{"existing reference"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardProof(t, tc.src, tc.function, tc.required, tc.forbidden)
		})
	}
}

// TestGuardedReferenceReturnsKeepScope holds the line the declaration proof must
// not move: the guard of a reference result list stays unknown in isolation, and
// its returns keep the standalone cost the ordinary rules give them.
func TestGuardedReferenceReturnsKeepScope(t *testing.T) {
	src := decl(nodeType, "type List struct{ n int; root Node }",
		`func (l *List) Front() *Node { if l.n == 0 { return nil }; return l.root.next }`)
	checkGuardScope(t, src, "Front", conditionalBound, "if l.n", `return nil`, "return l.root.next")
}
