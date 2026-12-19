package analysis_test

import "testing"

// TestGuardedNilChain covers the nil-test rule across a complete early-return
// chain: every pointer, map, channel or interface parameter may be compared
// directly with nil in any validated guard condition, not only in the first,
// and the declaration is accepted once no required parameter remains. One
// condition may carry several tests, nested in a boolean expression, in any
// order beside len, and the assumptions the tests leave reach the declaration
// once however many guards or returns carry them.
func TestGuardedNilChain(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"a pointer pair in two guards", "Choose", decl(nodeType,
			`func Choose(a, b *Node) *Node { if a != nil { return a }; if b == nil { return nil }; return b.next }`,
		), conditionalBound, 1},
		{"both pointers in one condition", "Pick", decl(nodeType,
			`func Pick(a, b *Node) *Node { if a == nil || b == nil { return nil }; return a }`,
		), conditionalBound, 1},
		{"a pair of reference results", "Pair", decl(nodeType,
			`func Pair(a, b *Node) (*Node, *Node) { if a == nil { return nil, nil }; if b == nil { return nil, nil }; return a, b }`,
		), conditionalBound, 1},
		{"mixed reference kinds", "Pick", decl(nodeType,
			`func Pick(m map[string]int, c chan int, err error, p *Node) *Node { if m == nil { return nil }; if c == nil { return nil }; if err == nil { return nil }; if p == nil { return nil }; return p }`,
		), conditionalBound, 1},
		{"an else-if chain testing each parameter", "Choose", decl(nodeType,
			`func Choose(a, b *Node) *Node { if a == nil { return nil } else if b == nil { return nil } else { return a } }`,
		), conditionalBound, 1},
		{"a later test after a scalar guard", "Pick", decl(nodeType,
			`func Pick(x int, p *Node) *Node { if x < 0 { return nil }; if p == nil { return nil }; return p }`,
		), conditionalBound, 1},
		{"a nested boolean condition", "Pick", decl(nodeType,
			`func Pick(p *Node, q *Node, ok bool) *Node { if (p == nil || q == nil) && !ok { return nil }; return p }`,
		), conditionalBound, 1},
		{"several tests in one condition", "Pick", decl(nodeType,
			`func Pick(p *Node, q *Node, x int) *Node { if x < 0 || p == nil || q == nil { return nil }; return p }`,
		), conditionalBound, 1},
		{"a length test before the nil test", "Pick", decl(nodeType,
			`func Pick(xs []int, p *Node) *Node { if len(xs) == 0 || p == nil { return nil }; return p }`,
		), conditionalBound, 2},
		{"the nil test before the length test", "Pick", decl(nodeType,
			`func Pick(xs []int, p *Node) *Node { if p == nil || len(xs) == 0 { return nil }; return p }`,
		), conditionalBound, 2},
		{"a parameter tested twice leaves one assumption", "Pick", decl(nodeType,
			`func Pick(p *Node, ok bool) *Node { if p == nil || !ok { return nil }; if p == nil { return nil }; return p }`,
		), conditionalBound, 1},
		{"a prefix declaration before the chain", "Pick", decl(nodeType,
			`func Pick(n int, p *Node) *Node { limit := n; if limit < 0 || p == nil { return nil }; return p }`,
		), conditionalBound, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedNilChainRefusals covers what a chain of nil tests turns away. The
// parameter rule matches by variable identity: a test on a field of the
// parameter, on a local or a short declaration that reuses the name, in a guard
// initializer or inside a returned expression does not test the parameter, a
// package variable takes the place of the predeclared nil, and a declaration
// keeps its unknown bound while any admitted parameter remains untested after
// every path is checked.
func TestGuardedNilChainRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"only a field of a parameter tested", "Choose", decl(nodeType,
			`func Choose(a, b *Node) *Node { if a.next == nil { return nil }; if b == nil { return nil }; return b }`,
		)},
		{"an untested parameter", "Choose", decl(nodeType,
			`func Choose(a, b *Node) *Node { if a != nil { return a }; return b }`,
		)},
		{"a test only in a returned expression", "Flag", decl(nodeType,
			`func Flag(p *Node, ok bool) bool { if ok { return p == nil }; return false }`,
		)},
		{"a short declaration shadowing a parameter", "Choose", decl(nodeType,
			`func Choose(a, b *Node) *Node { if a := (a == nil); a { return nil }; if b == nil { return nil }; return b }`,
		)},
		{"a package variable named nil", "Choose", decl(nodeType, "var nil *Node",
			`func Choose(a, b *Node) *Node { if a != nil { return a }; if b == nil { return nil }; return b }`,
		)},
		{"a condition the rules do not bound", "Choose", decl(nodeType,
			`func Choose(a, b *Node) *Node { if a == b { return nil }; if b == nil { return nil }; return b }`,
		)},
		{"a guard body that does not return", "Choose", decl(nodeType,
			`func Choose(a, b *Node) *Node { if a == nil { return nil }; if b == nil { println(b) }; return b }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedNilChainIllTyped isolates the malformed input: an int parameter
// compared with nil, where the checker's error comes first.
func TestGuardedNilChainIllTyped(t *testing.T) {
	checkGuardIllTyped(t, decl(nodeType,
		`func Choose(a int, b *Node) *Node { if a != nil { return nil }; if b == nil { return nil }; return b }`), "Choose")
}
