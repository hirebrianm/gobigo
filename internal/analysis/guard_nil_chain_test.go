package analysis_test

import (
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The length-and-nil guard fixtures the table and the wording test share.
const (
	lenBeforeNilGuard = "func Pick(xs []int, p *Node) *Node { if len(xs) == 0 || p == nil { return nil }; return p }"
	nilBeforeLenGuard = "func Pick(xs []int, p *Node) *Node { if p == nil || len(xs) == 0 { return nil }; return p }"
)

// Different conditions may account for different reference parameters.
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
			lenBeforeNilGuard,
		), conditionalBound, 2},
		{"the nil test before the length test", "Pick", decl(nodeType,
			nilBeforeLenGuard,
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

// Mixed assumptions name each operation once, in first-use order.
func TestGuardedNilChainStatesPreconditionsByName(t *testing.T) {
	const nilAssumption = "the predeclared nil is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
	const (
		packageNil        = packageShadow + "nil"
		packageLenUnnamed = "no unchecked source shadows the built-in slice length operation"
	)
	check := func(mode, src string, report analysis.Report, anchor string, want []string) {
		t.Helper()
		result := resultAt(t, report, src, anchor)
		if describeBound(result) != conditionalBound ||
			result.Time.Certainty != analysis.CertaintyConditional ||
			!slices.Equal(result.Time.Assumptions, want) {
			t.Errorf("%s scope: %s, certainty %s, assumptions %q, want %q",
				mode, describeBound(result), result.Time.Certainty, result.Time.Assumptions, want)
		}
	}
	for _, tc := range []struct {
		name, function, src string
		file, pkg           []string
	}{
		{"len before nil", "Pick", decl(nodeType, lenBeforeNilGuard),
			[]string{lenNamedAssumption, nilAssumption}, []string{packageLength, packageNil}},
		{"nil before len", "Pick", decl(nodeType, nilBeforeLenGuard),
			[]string{nilAssumption, lenNamedAssumption}, []string{packageNil, packageLength}},
		{"a returned nil beside a view bound", "Pick", decl(nodeType,
			`func Pick(xs []int, p *Node) ([]int, *Node) { if len(xs) == 0 || p == nil { return nil, nil }; return xs[:len(xs)], p }`,
		), []string{lenNamedAssumption, nilAssumption}, []string{packageLength, packageNil}},
		{"cap, len and nil once each however often they repeat", "Pick", decl(nodeType,
			`func Pick(xs []int, p *Node) *Node { if cap(xs) == 0 || len(xs) == 0 || len(xs) == 0 || p == nil { return nil }; if len(xs) == 0 { return nil }; return p }`,
		), []string{capAssumption, lenNamedAssumption, nilAssumption},
			[]string{packageCapacity, packageLength, packageNil}},
		{"a length guard alone keeps the unnamed wording", "Pick",
			decl(`func Pick(xs []int) bool { if len(xs) == 0 { return false }; return true }`),
			[]string{lenAssumption}, []string{packageLenUnnamed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, _ := analyzeSource(t, tc.src)
			check("file", tc.src, file, "func "+tc.function, tc.file)
			check("package", tc.src, withSibling(t, tc.src), "func "+tc.function, tc.pkg)
		})
	}

	// A standalone slice-length read keeps its wording even in a file that also
	// holds a nil guard: the nil precondition renames only the list that
	// carries it.
	standalone := decl(nodeType, "func Size(xs []int) int { return len(xs) }", lenBeforeNilGuard)
	file, _ := analyzeSource(t, standalone)
	check("file", standalone, file, "len(xs)", []string{lenAssumption})
	check("package", standalone, withSibling(t, standalone), "len(xs)", []string{packageLenUnnamed})
}

// Only a comparison of the parameter itself with predeclared nil in
// a validated guard condition counts.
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
