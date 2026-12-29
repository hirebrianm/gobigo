package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// wantTransfer asserts one direct unlabeled control transfer carries the bound and
// the reason this fallback earns, and nothing else: no assumption, no storage record
// and no foreign fact. The reason is what separates it from any other rule that could
// bound a statement, so the scope tests name the rule that owns it instead of
// accepting any constant bound.
func wantTransfer(t *testing.T, report analysis.Report, src, anchor string) {
	t.Helper()
	stmt := wantResult(t, report, src, analysis.TargetStatement, anchor)
	if got := describeBound(stmt); got != establishedBound {
		t.Fatalf("the transfer %q reports %s, want %s\n  reason: %s", anchor, got, establishedBound, stmt.Reason)
	}
	if !strings.Contains(stmt.Reason, "control transfer jumps to its loop's statically determined target") {
		t.Errorf("the transfer %q reports %q, want the control transfer rule's own reason", anchor, stmt.Reason)
	}
	if len(stmt.Time.Assumptions) != 0 || stmt.Space != nil || carriesAForeignFact(stmt) {
		t.Errorf("the transfer %q carries assumptions, storage or foreign facts: %+v", anchor, stmt)
	}
}

// TestControlTransferStatement covers the ordinary shape: one unlabeled `break`
// inside a loop of a declaration no rule bounds. The transfer earns an established
// Θ(1) of its own with no assumption, while the loop and the declaration stay unknown.
func TestControlTransferStatement(t *testing.T) {
	src := decl(`func Pick(xs []int, want int) int {
	for i := 0; i < len(xs); i++ {
		if xs[i] == want {
			break
		}
	}
	return slow(want)
}`,
		`func slow(n int) int {
	total := 0
	for i := 0; i < n; i++ {
		total += i
	}
	return total
}`)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	transfer := wantResult(t, report, src, analysis.TargetStatement, "break")
	wantTransfer(t, report, src, "break")
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement,
		"for i := 0; i < len(xs); i++ {")); got != boundUnknown {
		t.Errorf("the loop reports %s, want %s", got, boundUnknown)
	}
	if got := describeBound(declarationOf(t, report, "Pick")); got != boundUnknown {
		t.Errorf("Pick reports %s, want %s", got, boundUnknown)
	}
	// The bound is a claim about the transfer alone, so it names the loop's own steps
	// it refuses to charge and makes no storage or allocation claim in either direction.
	text := transfer.Reason + " " + strings.Join(transfer.Time.Evidence, " ")
	if !strings.Contains(text, "iteration step") {
		t.Errorf("the proof should say what it does not charge: %s", text)
	}
	if strings.Contains(strings.ToLower(text), "allocat") {
		t.Errorf("the time-only proof carries an allocation claim: %s", text)
	}
}

// The two tokens, both loop kinds and both nesting shapes each earn the transfer's
// own bound inside a declaration the rules leave unknown.
func TestControlTransferShapes(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor, declaration string }{
		{"a continue in an ordinary loop",
			decl(`func First(xs []int, want int) int {
	for i := 0; i < len(xs); i++ {
		if xs[i] != want {
			continue
		}
	}
	return slow(want)
}`, slowHelper()), "continue", "First"},
		{"a break out of a range over a slice",
			decl(`func First(xs []int, want int) int {
	for _, x := range xs {
		if x == want {
			break
		}
	}
	return slow(want)
}`, slowHelper()), "break", "First"},
		{"a continue in a range over a map",
			decl(`func First(counts map[string]int) int {
	for name := range counts {
		if name == "" {
			continue
		}
	}
	return slow(0)
}`, slowHelper()), "continue", "First"},
		{"a break in a nested loop",
			decl(`func First(xs []int, ys []int) int {
	for _, x := range xs {
		for _, y := range ys {
			if y == x {
				break
			}
		}
	}
	return slow(0)
}`, slowHelper()), "break", "First"},
		{"a break in a closure's own loop",
			decl(`func Run(xs []int) int {
	run := func() int {
		for i := 0; i < len(xs); i++ {
			break
		}
		return slow(len(xs))
	}
	return run()
}`, slowHelper()), "break", "Run"},
		{"a break in a method loop",
			decl("type Row struct{ Values []int }",
				`func (r *Row) First(want int) int {
	for _, x := range r.Values {
		if x == want {
			break
		}
	}
	return slow(want)
}`, slowHelper()), "break", "First"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			wantTransfer(t, report, tc.src, tc.anchor)
			if got := describeBound(declarationOf(t, report, tc.declaration)); got != boundUnknown {
				t.Errorf("%s reports %s, want %s", tc.declaration, got, boundUnknown)
			}
		})
	}
}

func slowHelper() string {
	return `func slow(n int) int {
	total := 0
	for i := 0; i < n; i++ {
		total += i
	}
	return total
}`
}

// A `continue` reaches past a switch or a select to the loop that encloses them,
// which is what Go itself resolves, while a `break` stops at the switch or select it
// belongs to and stays unknown there.
func TestControlTransferNearestTarget(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor, want string }{
		{"a continue inside a switch",
			decl(`func First(xs []int) int {
	for i := 0; i < len(xs); i++ {
		switch xs[i] {
		case 0:
			continue
		}
	}
	return slow(0)
}`, slowHelper()), "continue", establishedBound},
		{"a continue inside a select",
			decl(`func First(xs []int, ch chan int) int {
	for i := 0; i < len(xs); i++ {
		select {
		case <-ch:
			continue
		}
	}
	return slow(0)
}`, slowHelper()), "continue", establishedBound},
		{"a break inside a switch",
			decl(`func First(xs []int) int {
	for i := 0; i < len(xs); i++ {
		switch xs[i] {
		case 0:
			break
		}
	}
	return slow(0)
}`, slowHelper()), "break", boundUnknown},
		{"a break inside a type switch",
			decl(`func First(xs []int) int {
	for i := 0; i < len(xs); i++ {
		switch any(xs[i]).(type) {
		case int:
			break
		}
	}
	return slow(0)
}`, slowHelper()), "break", boundUnknown},
		{"a break inside a select",
			decl(`func First(ch chan int) int {
	select {
	case <-ch:
		break
	}
	return slow(0)
}`, slowHelper()), "break", boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor))
			if got != tc.want {
				t.Errorf("the transfer reports %s, want %s", got, tc.want)
			}
		})
	}
}

// Every shape near the rule keeps its transfer unknown: the proof admits one direct
// unlabeled break or continue whose nearest target is an ordinary loop or a range the
// checker resolved to a built-in type, and nothing beside them.
func TestControlTransferNearMisses(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"a labeled break",
			decl(`func First(xs []int) int {
Loop:
	for i := 0; i < len(xs); i++ {
		break Loop
	}
	return slow(0)
}`, slowHelper()), "break Loop"},
		{"a labeled continue",
			decl(`func First(xs []int) int {
Loop:
	for i := 0; i < len(xs); i++ {
		continue Loop
	}
	return slow(0)
}`, slowHelper()), "continue Loop"},
		{"a range over an iterator",
			decl(`func First(yield func(func(int) bool)) int {
	for range yield {
		break
	}
	return slow(0)
}`, slowHelper()), "break"},
		{"a range over a named iterator type",
			decl("type Iter func(func(int) bool)",
				`func First(it Iter) int {
	for range it {
		break
	}
	return slow(0)
}`, slowHelper()), "break"},
		{"a range over a type parameter",
			decl(`func First[T ~[]int](values T) int {
	for range values {
		break
	}
	return slow(0)
}`, slowHelper()), "break"},
		{"a rejected nearest target inside an ordinary loop",
			decl(`func First(xs []int, yield func(func(int) bool)) int {
	for i := 0; i < len(xs); i++ {
		for range yield {
			continue
		}
	}
	return slow(0)
}`, slowHelper()), "continue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("the near miss should type-check so the refusal has one reason: %v", report.TypeErrors)
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)); got != boundUnknown {
				t.Errorf("the transfer reports %s, want unknown", got)
			}
		})
	}
}

// A transfer the language itself rejects has no associated statement to name. The
// checker reports a problem on the statement and the transfer keeps its unknown.
func TestControlTransferOutsideALoop(t *testing.T) {
	src := decl(`func First() int {
	break
}`)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "break")); got != boundUnknown {
		t.Errorf("the transfer reports %s, want unknown", got)
	}
}

// A range expression this selection did not resolve has no built-in type to check, so
// the transfer keeps its unknown even beside a loop it plainly leaves.
func TestControlTransferUnresolvedImport(t *testing.T) {
	src := decl(`import "github.com/example/nope/nope"`,
		`func First(items nope.Values) int {
	for range items {
		break
	}
	return slow(0)
}`, slowHelper())
	report, _ := analyzeSource(t, src)
	if !hasLimitation(report, "imports were not loaded") {
		t.Errorf("the report does not state the import limitation: %v", report.Limitations)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "break")); got != boundUnknown {
		t.Errorf("the transfer reports %s, want unknown", got)
	}
}

// The bound belongs to the transfer alone. A post that does work this analysis does
// not fold in leaves the transfer's own Θ(1) untouched and promotes nothing around
// it: the loop and the declaration stay unknown.
func TestControlTransferPromotesNothing(t *testing.T) {
	src := decl(`func First(xs []int) int {
	for i := 0; i < len(xs); note(xs) {
		break
	}
	return slow(0)
}`,
		`func note(xs []int) bool {
	seen := map[int]bool{}
	for _, x := range xs {
		seen[x] = true
	}
	return seen[0]
}`, slowHelper())
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	wantTransfer(t, report, src, "break")
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement,
		"for i := 0; i < len(xs); note(xs) {")); got != boundUnknown {
		t.Errorf("the loop reports %s, want %s", got, boundUnknown)
	}
	if got := describeBound(declarationOf(t, report, "First")); got != boundUnknown {
		t.Errorf("First reports %s, want %s", got, boundUnknown)
	}
}

// The built-in range forms the rules admit each carry the transfer's own bound, from
// a slice through a string, an array, a map, a channel and an integer limit.
func TestControlTransferRangeForms(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"a string", decl(`func First(text string) int {
	for range text {
		break
	}
	return slow(0)
}`, slowHelper()), "break"},
		{"an array", decl(`func First(values [8]int) int {
	for range values {
		break
	}
	return slow(0)
}`, slowHelper()), "break"},
		{"a pointer to an array", decl(`func First(values *[8]int) int {
	for range values {
		break
	}
	return slow(0)
}`, slowHelper()), "break"},
		{"a channel", decl(`func First(ch chan int) int {
	for range ch {
		break
	}
	return slow(0)
}`, slowHelper()), "break"},
		{"an integer limit", decl(`func First(limit int) int {
	for range limit {
		break
	}
	return slow(0)
}`, slowHelper()), "break"},
		{"an untyped string literal", decl(`func First() int {
	for range "abc" {
		break
	}
	return slow(0)
}`, slowHelper()), "break"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			wantTransfer(t, report, tc.src, tc.anchor)
		})
	}
}

// A header the checker rejected keeps the shape go/types recovered for it, and a
// recovered shape is not proof that the source is one the language accepts: a
// send-only channel has nothing to receive, a type name written where a value
// belongs names a type instead of evaluating one, one iteration variable too many
// is a range the compiler refuses, and an untyped float limit is no range form at
// all. Four of these carry their problem on the header itself, at the operand or at
// the extra variable. The fifth, a name declared twice, carries its problem on the
// type declaration rather than on the header, which is why the operand's own name is
// consulted beside the header. Each keeps its transfer unknown.
func TestControlTransferRejectedHeaders(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"a send-only channel",
			decl(`func First(out chan<- int) {
	for range out {
		break
	}
}`), "break"},
		{"a type name where a value belongs",
			decl(`func First() {
	for range int {
		continue
	}
}`), "continue"},
		{"one iteration variable too many",
			decl(`func First(limit int) {
	for first, second := range limit {
		_, _ = first, second
		break
	}
}`), "break"},
		{"a name the checker reported a problem in",
			decl("type Gone []int", "type Gone func(func() bool)",
				`func First(value Gone) {
	for range value {
		continue
	}
}`), "continue"},
		{"an untyped float limit",
			decl(`func First() {
	for range 1.2 {
		break
	}
}`), "break"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped {
				t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)); got != boundUnknown {
				t.Errorf("the transfer reports %s, want unknown", got)
			}
		})
	}
}

// The refusal reaches the header at fault and nothing beside it. One file holding a
// rejected header and a clean one keeps both records: the rejected transfer stays
// unknown while the transfer over a receive-capable channel keeps its own bound.
func TestControlTransferRejectedHeaderLeavesSiblings(t *testing.T) {
	src := decl(`func Sender(out chan<- int) {
	for range out {
		break
	}
}`, `func Receiver(in <-chan int) {
	for range in {
		continue
	}
}`)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "break")); got != boundUnknown {
		t.Errorf("the rejected transfer reports %s, want unknown", got)
	}
	wantTransfer(t, report, src, "continue")
}

// A declaration the checker rejected keeps a usable recovered type, and the shape it
// kept is the one the rules would read: a duplicate alias still resolves to the type
// its first declaration wrote, a pointer through a duplicate alias still reaches the
// array shape, and a header the checker rejects on a token no expression covers — the
// `:=` of `for _ := range x`, which names no key, no value and no operand of its own
// — still ranges over the value beside it. Each of these reads its refusal off the
// name the source wrote or off the whole header, so the transfer keeps its unknown
// while a clean sibling in the same file keeps its own bound.
func TestControlTransferRejectedOperandsAndHeaderTokens(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"a duplicate alias whose second declaration is an iterator",
			decl("type Shape = []int", "type Shape = func(func() bool)", "type Clean = []int",
				`func Rejected(value Shape) {
	for range value {
		break
	}
}`,
				`func Kept(value Clean) {
	for range value {
		continue
	}
}`)},
		{"a pointer to a duplicate alias that is no longer an array",
			decl("type Cells = [5]int", "type Cells = int", "type Rows = [5]int",
				`func Rejected(value *Cells) {
	for range value {
		break
	}
}`,
				`func Kept(value *Rows) {
	for range value {
		continue
	}
}`)},
		{"a header the checker rejects on its own := token",
			decl(`func Rejected(xs []int) {
	for _ := range xs {
		break
	}
}`,
				`func Kept(xs []int) {
	for range xs {
		continue
	}
}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped {
				t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, "break")); got != boundUnknown {
				t.Errorf("the rejected transfer reports %s, want unknown", got)
			}
			wantTransfer(t, report, tc.src, "continue")
		})
	}
}
