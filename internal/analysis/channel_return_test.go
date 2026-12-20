package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// narrowingEvidence is the distinctive phrase of the evidence clause one narrowed
// result must carry exactly once, whatever shape supplies the narrowing.
const narrowingEvidence = "legally narrows"

// checkNarrowed asserts one declaration reports want with the expected
// assumption count, carries the narrowing clause exactly once, never claims the
// declared type identity, and claims no index, safety, allocation, bounds or
// storage. The fixture is required to be well typed before the bound is read.
// A guarded return may still name the guard it is conditional on: that wording
// says what was checked, not what the result promises.
func checkNarrowed(t *testing.T, src, function string, want string, assumptions int) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v\n  source: %s", report.TypeErrors, src)
	}
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != want {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, want, result.Reason)
	}
	if got := len(result.Time.Assumptions); got != assumptions {
		t.Errorf("%s: %d assumptions, want %d: %v", function, got, assumptions, result.Time.Assumptions)
	}
	joined := strings.Join(result.Time.Evidence, " ")
	if got := strings.Count(joined, narrowingEvidence); got != 1 {
		t.Errorf("%s: the narrowing clause appears %d times, want once: %s", function, got, joined)
	}
	if strings.Contains(joined, "the result has the declared type") {
		t.Errorf("%s: a narrowed result claims the declared type identity: %s", function, joined)
	}
	for _, part := range []string{"in bounds", "in range", "safe", "allocat"} {
		if strings.Contains(joined+result.Reason, part) {
			t.Errorf("%s: the proof claims more than the copy: %q in %s | %s", function, part, joined, result.Reason)
		}
	}
	if result.Space != nil || carriesAForeignFact(result) {
		t.Errorf("%s: carried storage or foreign facts: %+v", function, result)
	}
}

// TestChannelNarrowingDirectReturn covers the single direct return of a rooted
// reference whose type legally narrows to the declared result: both directions,
// an alias on either side, and one defined type beside the built-in channel
// types. The narrowing never widens and never crosses two defined types.
func TestChannelNarrowingDirectReturn(t *testing.T) {
	for _, tc := range []struct{ name, src, function string }{
		{"a receive-only result", decl(`func Narrowed(c chan int) <-chan int { return c }`), "Narrowed"},
		{"a send-only result", decl(`func Narrowed(c chan int) chan<- int { return c }`), "Narrowed"},
		{"an aliased original", decl("type Source = chan int", `func Narrowed(c Source) <-chan int { return c }`), "Narrowed"},
		{"an aliased result", decl("type Target = <-chan int", `func Narrowed(c chan int) Target { return c }`), "Narrowed"},
		{"an aliased pair", decl("type Source = chan int", "type Target = <-chan int",
			`func Narrowed(c Source) Target { return c }`), "Narrowed"},
		{"a defined original", decl("type Source chan int", `func Narrowed(c Source) <-chan int { return c }`), "Narrowed"},
		{"a defined result", decl("type Target <-chan int", `func Narrowed(c chan int) Target { return c }`), "Narrowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkNarrowed(t, tc.src, tc.function, establishedBound, 0)
		})
	}
}

// TestChannelNarrowingMethod covers the Worker.Done shape: a method returning a
// field whose bidirectional channel legally narrows to the declared
// one-directional result, in both directions. The declaration and its one return
// both carry the proof, and the receiver stays part of it.
func TestChannelNarrowingMethod(t *testing.T) {
	src := decl(
		"type Worker struct{ done chan struct{}; events chan int }",
		"func (w *Worker) Done() <-chan struct{} { return w.done }",
		"func (w *Worker) Events() chan<- int { return w.events }",
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v\n  source: %s", report.TypeErrors, src)
	}
	for _, tc := range []struct{ function, closing string }{
		{"Done", "return w.done"},
		{"Events", "return w.events"},
	} {
		declaration := declarationOf(t, report, tc.function)
		if got := describeBound(declaration); got != establishedBound {
			t.Fatalf("%s: bound = %s, want %s\n  reason: %s", tc.function, got, establishedBound, declaration.Reason)
		}
		if got := len(declaration.Time.Assumptions); got != 0 {
			t.Errorf("%s: %d assumptions, want 0: %v", tc.function, got, declaration.Time.Assumptions)
		}
		joined := strings.Join(declaration.Time.Evidence, " ")
		if got := strings.Count(joined, narrowingEvidence); got != 1 {
			t.Errorf("%s: the narrowing clause appears %d times, want once: %s", tc.function, got, joined)
		}
		if strings.Contains(joined, "the result has the declared type") {
			t.Errorf("%s: a narrowed result claims the declared type identity: %s", tc.function, joined)
		}
		if !strings.Contains(joined, "receiver") {
			t.Errorf("%s: the proof omits the receiver: %s", tc.function, joined)
		}
		closing := wantResult(t, report, src, analysis.TargetStatement, tc.closing)
		if got := describeBound(closing); got != establishedBound {
			t.Errorf("%s: the return reports %s, want %s\n  reason: %s", tc.closing, got, establishedBound, closing.Reason)
		}
	}
}

// TestChannelNarrowingGuarded covers the guard rule over a narrowed channel: the
// nil-tested parameter behind the guard in both directions, and a chain whose
// arms narrow. The nil assumption and the single narrowing clause reach the
// declaration once however many arms return one.
func TestChannelNarrowingGuarded(t *testing.T) {
	checkNarrowed(t, decl(
		`func Narrowed(c chan int) <-chan int { if c == nil { return nil }; return c }`,
	), "Narrowed", conditionalBound, 1)
	checkNarrowed(t, decl(
		`func Narrowed(c chan int) chan<- int { if c == nil { return nil }; return c }`,
	), "Narrowed", conditionalBound, 1)
	checkNarrowed(t, decl(
		`func Narrowed(a chan int, b chan int, ok bool) <-chan int { if a == nil || b == nil { return nil }; if ok { return a }; return b }`,
	), "Narrowed", conditionalBound, 1)
}

// TestChannelNarrowingList covers the fixed-list rule over a narrowed channel:
// one narrowed position beside a scalar keeps the full list proof, and two
// narrowed positions still carry the narrowing clause exactly once.
func TestChannelNarrowingList(t *testing.T) {
	checkDirectProof(t, decl(
		`func Narrowed(c chan int, ok bool) (<-chan int, bool) { return c, ok }`,
	), "func Narrowed", "return c, ok", establishedBound, 0)
	src := decl(
		`func Narrowed(a chan int, b chan int) (<-chan int, chan<- int) { return a, b }`,
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v\n  source: %s", report.TypeErrors, src)
	}
	declaration := declarationOf(t, report, "Narrowed")
	if got := describeBound(declaration); got != establishedBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, establishedBound, declaration.Reason)
	}
	joined := strings.Join(declaration.Time.Evidence, " ")
	if got := strings.Count(joined, narrowingEvidence); got != 1 {
		t.Errorf("the narrowing clause appears %d times, want once: %s", got, joined)
	}
}

// TestChannelNarrowingIndexed covers the element read of a bidirectional channel
// that legally narrows to the declared result, direct and behind a guard. The
// subscript and the slice element still agree on the original type.
func TestChannelNarrowingIndexed(t *testing.T) {
	checkNarrowed(t, decl(
		`func Narrowed(chs []chan int, i int) chan<- int { return chs[i] }`,
	), "Narrowed", establishedBound, 0)
	checkNarrowed(t, decl(
		`func Narrowed(chs []chan int, i int, ok bool) <-chan int { if !ok { return nil }; return chs[i] }`,
	), "Narrowed", conditionalBound, 1)
}

// TestChannelNarrowingRefusals covers the well-typed reads the rule turns away:
// a receive and an explicit conversion. Neither is a legal direction narrowing of
// an existing reference. The receive fixture brackets the element type so the
// outer channel stays bidirectional: "chan <-chan int" would parse the outer
// channel as send only and the return would not type check.
func TestChannelNarrowingRefusals(t *testing.T) {
	for _, tt := range []struct{ name, function, src string }{
		{"a channel receive", "Receive", decl(
			`func Receive(c chan (<-chan int)) <-chan int { return <-c }`,
		)},
		{"an explicit conversion", "Cast", decl(
			`func Cast(c chan int) <-chan int { return (<-chan int)(c) }`,
		)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkGuardRefusal(t, tt.src, tt.function)
		})
	}
}

// TestChannelNarrowingNamedChanges covers the well-typed named-type changes the
// rule refuses: a same-direction change on either side. Both fixtures compile,
// so the refusal is the rule's alone. The two-defined-types pair is rejected by
// Go itself and is asserted in TestChannelNarrowingMalformed.
func TestChannelNarrowingNamedChanges(t *testing.T) {
	for _, tt := range []struct{ name, function, src string }{
		{"a same-direction defined original", "Narrowed", decl(
			"type Source chan int",
			`func Narrowed(c Source) chan int { return c }`,
		)},
		{"a same-direction defined result", "Narrowed", decl(
			"type Target <-chan int",
			`func Narrowed(c <-chan int) Target { return c }`,
		)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkGuardRefusal(t, tt.src, tt.function)
		})
	}
}

// TestChannelNarrowingMalformed keeps the checker in charge of the combinations
// Go itself rejects: incompatible elements, directions and defined-type pairs
// are ill typed, and the diagnostic comes before any bound.
func TestChannelNarrowingMalformed(t *testing.T) {
	for _, tt := range []struct{ name, function, src string }{
		{"incompatible elements", "Narrowed", decl(
			`func Narrowed(c chan int) <-chan string { return c }`,
		)},
		{"a widened direction", "Widen", decl(
			`func Widen(c <-chan int) chan int { return c }`,
		)},
		{"a flipped direction", "Flip", decl(
			`func Flip(c chan<- int) <-chan int { return c }`,
		)},
		{"two defined channel types", "Narrowed", decl(
			"type Source chan int", "type Target <-chan int",
			`func Narrowed(c Source) Target { return c }`,
		)},
		{"an invalid component", "Narrowed", decl(
			`func Narrowed(c chan Absent) <-chan Absent { return c }`,
		)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkGuardIllTyped(t, tt.src, tt.function)
		})
	}
}
