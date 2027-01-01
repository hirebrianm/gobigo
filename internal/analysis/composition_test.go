package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// compositionHelpers are the helpers the composed callers read: an indexed scan the
// rules prove over one traversal, a fixed scalar leaf whose own work is the invocation
// and one addition, a second leaf over two parameters, and a body the rules cannot
// bound as a constant.
const compositionHelpers = `func Sum(items []int) int {
	s := 0
	for _, v := range items {
		s += v
	}
	return s
}

func Leaf(n int) int { return n + 1 }

func Pair(x, y int) int { return x + y }

func sizeHelper(items []int) int {
	n := len(items)
	return n
}
`

// pointerFields are the field shapes the completion premise tells apart: a field behind
// a pointer, a pointer carrying the next hop, and the same field of a value.
const pointerFields = `type Box struct{ N int }

type Inner struct{ N int }

type Outer struct{ P *Inner }
`

// pointerSource joins the shared helpers, the field shapes and one caller.
func pointerSource(caller string) string {
	return "package demo\n\n" + compositionHelpers + "\n" + pointerFields + "\n" + caller + "\n"
}

// compositionSize is the one dimension every composed caller states: the length the
// caller's own slice parameter held at entry.
var compositionSize = analysis.Dimension{Name: "x", Symbol: "n", Definition: "n = len(x)"}

// compositionSource joins the helpers and one caller into one file.
func compositionSource(caller string) string {
	return "package demo\n\n" + compositionHelpers + "\n\n" + caller + "\n"
}

// compositionName reads the declared function's name out of a one-declaration fixture.
func compositionName(caller string) string {
	return strings.TrimPrefix(strings.SplitN(caller, "(", 2)[0], "func ")
}

// wantComposition asserts one result carries the composed linear bound in the caller's
// own size, established and with evidence, and claims nothing else.
//
// The certainty half is the empty-input half: an assumption would be a precondition
// the file could not settle, and a zero-length slice is one the rules already charge.
func wantComposition(t *testing.T, label string, result analysis.Result) {
	t.Helper()
	if got := describeBound(result); got != linearBound {
		t.Errorf("%s is %s, want %s\n  reason: %s", label, got, linearBound, result.Reason)
	}
	if result.Time.Growth != analysis.GrowthLinear {
		t.Errorf("%s growth = %v, want %v", label, result.Time.Growth, analysis.GrowthLinear)
	}
	if result.Time.Certainty != analysis.CertaintyEstablished {
		t.Errorf("%s certainty = %v, want established", label, result.Time.Certainty)
	}
	if len(result.Time.Assumptions) != 0 {
		t.Errorf("%s carries assumptions %v, want none", label, result.Time.Assumptions)
	}
	if len(result.Time.Evidence) == 0 {
		t.Errorf("%s states no evidence for its bound", label)
	}
	if result.Time.Dimension != compositionSize {
		t.Errorf("%s dimension = %+v, want %+v", label, result.Time.Dimension, compositionSize)
	}
	// A time bound says nothing about storage, so no record of one may ride along.
	if carriesAForeignFact(result) {
		t.Errorf("%s carries a count, a storage measure or an advice record", label)
	}
}

// TestStraightLineComposition covers the shapes the composition admits: a proved scan
// handed straight back, one stored into a local and returned by either declaration
// form, one wrapped in a fixed scalar leaf, an ordinary reassignment of a local and
// arithmetic around a nested argument under a different name.
//
// Every shape states the caller's own size and nothing else, and every shape reaches
// the scan through an ordinary expression rather than a whole-body recognizer.
func TestStraightLineComposition(t *testing.T) {
	for _, tc := range []struct{ name, caller string }{
		{
			name:   "the scan is returned directly",
			caller: "func Direct(x []int) int { return Sum(x) }",
		},
		{
			name: "the scan is stored and returned",
			caller: `func ViaLocal(x []int) int {
	v := Sum(x)
	return v
}`,
		},
		{
			name: "the scan is stored in a var group and returned",
			caller: `func ViaVar(x []int) int {
	var v = Sum(x)
	return v
}`,
		},
		{
			name:   "the scan is an argument of a scalar leaf",
			caller: "func ViaLeaf(x []int) int { return Leaf(Sum(x)) }",
		},
		{
			name: "arithmetic sits around a nested argument",
			caller: `func Around(x []int, k int) int {
	y := Sum(x) + k
	return Leaf(y)
}`,
		},
		{
			name:   "two scalar leaves wrap the scan",
			caller: "func Nested(x []int) int { return Leaf(Leaf(Sum(x))) }",
		},
		{
			// An ordinary reassignment is the same straight line as a declaration: the
			// scan is charged at the assignment and the return reads a local.
			name: "an ordinary reassignment states the bound",
			caller: `func Reassigned(x []int) int {
	total := 0
	total = Sum(x)
	return total
}`,
		},
		{
			name: "two scans over one size add to one bound",
			caller: `func Paired(x []int) int {
	return Sum(x) + Sum(x)
}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			wantComposition(t, "the declaration", declarationOf(t, report, compositionName(tc.caller)))
			// The traversal is proved once, at the call that performs it.
			call := onlyResultAt(t, report, src, "Sum(x)", analysis.TargetExpression, "forwards")
			wantComposition(t, "the call", call)
		})
	}
}

// TestCompositionChargesEachStepOnce checks where the work is charged. The scan's
// traversal is charged once at its call and the leaf's invocation once at its own, the
// store into a local is charged at the store, and a later read of that local is the
// constant read it is. Nothing is charged twice and nothing is lost: the growth stays
// with the statement that performed the traversal, and every statement after it is
// constant.
func TestCompositionChargesEachStepOnce(t *testing.T) {
	src := compositionSource(`func ViaLocal(x []int) int {
	v := Sum(x)
	w := v
	return Leaf(w)
}`)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantComposition(t, "the declaration", declarationOf(t, report, "ViaLocal"))
	wantComposition(t, "the call", onlyResultAt(t, report, src, "Sum(x)", analysis.TargetExpression, "forwards"))
	// The declaration performs the scan once and stores it once.
	wantComposition(t, "the declaration of v",
		onlyResultAt(t, report, src, "v := Sum(x)", analysis.TargetStatement, "short declaration"))
	// Everything after the store reads a local, so it is the constant work it is and
	// the leaf contributes no traversal of its own.
	for _, step := range []struct {
		anchor, reason string
		kind           analysis.TargetKind
	}{
		{"w := v", "short declaration", analysis.TargetStatement},
		{"Leaf(w)", "scalar leaf", analysis.TargetExpression},
		{"return Leaf(w)", "return of supported", analysis.TargetStatement},
	} {
		result := onlyResultAt(t, report, src, step.anchor, step.kind, step.reason)
		if got := describeBound(result); got != "Θ(1)/established" {
			t.Errorf("%s is %s, want Θ(1)/established\n  reason: %s", step.anchor, got, result.Reason)
		}
	}
}

// TestCompositionAcrossFiles checks the evidence boundary in both physical orders. A
// selection holds the helpers whichever file they lead, while a file analyzed alone
// reads nothing else, so its caller keeps the ordinary unknown.
func TestCompositionAcrossFiles(t *testing.T) {
	const caller = `func ViaLocal(x []int) int {
	v := Sum(x)
	return v
}

func ViaLeaf(x []int) int { return Leaf(Sum(x)) }
`
	for _, layout := range []struct {
		name  string
		first string
	}{
		{"the helpers lead the selection", compositionHelpers},
		{"the callers lead the selection", caller},
	} {
		t.Run(layout.name, func(t *testing.T) {
			second := caller
			if layout.first == caller {
				second = compositionHelpers
			}
			loaded := directoryLoad(t, packageInput("a.go", layout.first), packageInput("b.go", second))
			// The callers sit in whichever file this layout gives them.
			callerFile := "b.go"
			if layout.first == caller {
				callerFile = "a.go"
			}
			report := directoryReport(t, loaded, callerFile)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			for _, name := range []string{"ViaLocal", "ViaLeaf"} {
				wantComposition(t, name, declarationOf(t, report, name))
			}
		})
	}
	// Alone, the file declares no helper, so no callee resolves.
	isolated, err := analysis.Analyze(discoverSource(t, "package demo\n\n"+caller))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	call := onlyResultAt(t, isolated, "package demo\n\n"+caller, "Sum(x)",
		analysis.TargetExpression, "not a supported operation")
	if call.Time.Supported() {
		t.Errorf("the isolated call is %s, want unknown\n  reason: %s",
			describeBound(call), call.Reason)
	}
}

// TestCompositionRefusals keeps the refused neighbours beside the admitted ones. Each
// shape breaks a premise the composition needs — a semantic premise about the callee
// or the caller, the identity of the argument, a settled cost for the added work, or a
// statement every invocation reaches — and each stays at the ordinary unknown.
//
// `scan` marks the fixtures whose body still holds a proved scan beside the refused
// work: that scan keeps the bound it earned on its own, while the sum of the two
// states none, so a local fact neither becomes a growing bound for the whole nor is
// lost from the file.
func TestCompositionRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, caller, reason, scan string
		// broken marks a fixture whose helper the checker rejects, which is the
		// premise the case is about and not an invalid fixture.
		broken bool
	}{
		{
			name:   "the caller does not settle the branch",
			caller: "func Cond(x []int, flag bool) int { if flag { return Sum(x) }; return 0 }",
			reason: "GoBigO combines branch costs only when it recognizes the surrounding function or loop",
		},
		{
			name:   "the slice is changed before the call",
			caller: "func Changed(xs []int) int { xs = append(xs, 1); return Sum(xs) }",
			reason: "the call to Sum is not a supported operation",
		},
		{
			name:   "the argument is a derived slice",
			caller: "func Slice(x []int) int { return Sum(x[1:]) }",
			reason: "the call to Sum is not a supported operation",
		},
		{
			name:   "the callee is reached through a value",
			caller: "func Dyn(f func([]int) int, x []int) int { return f(x) }",
			reason: "call to f is not a supported operation",
		},
		{
			name:   "a parameter shadows the helper",
			caller: "func Shadow(Sum func([]int) int, x []int) int { return Sum(x) }",
			reason: "call to Sum is not a supported operation",
		},
		{
			// sizeHelper is a wrapper of the predeclared len now, so it composes and the
			// refusal moves to the added division: work the rules cannot bound, which is
			// the shape this fixture is about.
			name:   "added work the rules cannot bound",
			caller: "func Added(x []int, k int) int { return Sum(x) + sizeHelper(x) + 1/k }",
			reason: "the operation may not run to completion",
			scan:   "Sum(x)",
		},
		{
			// The second declaration is the one this file adds beside the helper the
			// base fixture already holds, so the name answers to no one callee.
			name:   "the helper is declared twice",
			caller: "func Dup(x []int) int { return Sum(x) }\nfunc Sum(items []int) int { return 0 }",
			reason: "the call to Sum is not a supported operation",
			broken: true,
		},
		{
			// A helper of its own name, so the broken body is the premise and not a
			// second declaration of Sum hiding it.
			name: "the helper the caller reads is broken",
			caller: `func Bad(x []int) int {
	return Count(x)
}

func Count(items []int) int {
	return wrong
}`,
			reason: "the call to Count is not a supported operation",
			broken: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tc.broken {
				t.Fatalf("invalid fixture: ill typed = %v, want %v: %v",
					report.IllTyped, tc.broken, report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, compositionName(tc.caller)), tc.reason)
			if tc.scan == "" {
				return
			}
			call := onlyResultAt(t, report, src, tc.scan, analysis.TargetExpression, "forwards")
			wantComposition(t, "the scan", call)
		})
	}
}

// TestCompositionRefusesWorkThatMayNotFinish holds the shared completion premise. A
// bound states work an invocation performs, so a composed operation states a growing
// one only when every part of it always finishes. Each hazard below is a constant the
// rules already charge and an operation that may end the invocation early, so the
// whole stays unknown while the same body without the hazard states the bound.
//
// The last two rows are the shapes the scalar rules refuse before the premise is
// reached: a dereference is not a fixed-width scalar operation at all, so its body is
// unknown for that reason and the premise is only the second gate.
func TestCompositionRefusesWorkThatMayNotFinish(t *testing.T) {
	for _, tc := range []struct {
		name, caller, reason string
	}{
		{
			name:   "a division by a value that may be zero",
			caller: "func Quotient(x []int, k int) int { return Sum(x) + 1/k }",
			reason: "the operation may not run to completion",
		},
		{
			name:   "a remainder by a value that may be zero",
			caller: "func Remainder(x []int, k int) int { return Sum(x) + Sum(x)%k }",
			reason: "the operation may not run to completion",
		},
		{
			name:   "a shift by a count nothing bounds",
			caller: "func Shifted(x []int, k uint) int { return Sum(x) + 1<<k }",
			reason: "the operation may not run to completion",
		},
		{
			name:   "an index that may fall outside its storage",
			caller: "func Indexed(x []int) int { return Sum(x) + x[len(x)] }",
			reason: "the operation may not run to completion",
		},
		{
			name: "a compound division after the scan",
			caller: `func Divided(x []int, k int) int {
	v := Sum(x)
	v /= k
	return v
}`,
			reason: "the operation may not run to completion",
		},
		{
			name: "a dereference is not a scalar operand",
			caller: `func Dereferenced(x []int, p *int) int {
	v := *p
	return Sum(x) + v
}`,
			reason: "a pointer type is not a supported expression shape",
		},
		{
			name:   "the same body over accumulating work states the bound",
			caller: "func Safe(x []int, k int) int { return Sum(x) + Sum(x) + k }",
			reason: "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declared := declarationOf(t, report, compositionName(tc.caller))
			if tc.reason == "" {
				wantComposition(t, "the declaration", declared)
				return
			}
			wantUnknown(t, declared, tc.reason)
		})
	}
}

// TestCompositionRefusesADereferenceBeforeTheScan holds the completion premise over
// the access it reads off the checker and not off the syntax. A field behind a pointer
// panics when the pointer is nil, and that happens before the scan runs, so a body
// holding one states no growing bound however the field is spelled.
//
// The controls keep the premise honest. The same field of a value dereferences nothing,
// a body that only reads the field through a pointer keeps the constant it always had,
// and a scan stored in a local beside the pointer types keeps the bound it earns.
func TestCompositionRefusesADereferenceBeforeTheScan(t *testing.T) {
	for _, tc := range []struct {
		name, caller, cause string
		// want is the bound the declaration states where it is not the composed one, so
		// an empty want with an empty cause is the composed linear bound.
		want string
	}{
		{
			name: "a field read through a pointer may panic first",
			caller: `func Indirect(x []int, p *Box) int {
	v := p.N
	return Sum(x) + v
}`,
			cause: "the operation may not run to completion",
		},
		{
			name: "a field written through a pointer may panic first",
			caller: `func Store(x []int, p *Box) int {
	p.N = 1
	return Sum(x)
}`,
			cause: "the operation may not run to completion",
		},
		{
			name: "a field two hops away refuses on the pointer hop",
			caller: `func Deep(x []int, o *Outer) int {
	v := o.P.N
	return Sum(x) + v
}`,
			cause: "the operation may not run to completion",
		},
		{
			name:   "an argument reached through a pointer refuses the whole",
			caller: "func ViaLeaf(x []int, p *Box) int { return Leaf(p.N) + Sum(x) }",
			cause:  "the operation may not run to completion",
		},
		{
			name: "the same field of a value dereferences nothing",
			caller: `func Value(x []int, b Box) int {
	v := b.N
	return Sum(x) + v
}`,
		},
		{
			name:   "a body that only reads the field stays constant",
			caller: "func OnlyField(p *Box) int { return p.N }",
			want:   "Θ(1)/established",
		},
		{
			name: "a scan stored in a local keeps its bound beside the pointer types",
			caller: `func ViaLocal(x []int) int {
	v := Sum(x)
	return v
}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := pointerSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declared := declarationOf(t, report, compositionName(tc.caller))
			switch {
			case tc.want != "":
				if got := describeBound(declared); got != tc.want {
					t.Errorf("%s is %s, want %s\n  reason: %s", tc.name, got, tc.want, declared.Reason)
				}
			case tc.cause != "":
				wantUnknown(t, declared, tc.cause)
			default:
				wantComposition(t, "the declaration", declared)
			}
		})
	}
}

// TestCompositionRefusesADereferenceInOneExpression checks the premise where the
// expression reads it too. An expression composes its own parts, so one holding a
// field behind a pointer states nothing per execution and not only through the body
// around it.
func TestCompositionRefusesADereferenceInOneExpression(t *testing.T) {
	const caller = `func Inline(x []int, p *Box) int { return Sum(x) + p.N }
`
	src := pointerSource(caller)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	expression := onlyResultAt(t, report, src, "Sum(x) + p.N", analysis.TargetExpression,
		"the operation may not run to completion")
	if expression.Time.Supported() {
		t.Errorf("the expression is %s, want unknown\n  reason: %s",
			describeBound(expression), expression.Reason)
	}
	wantUnknown(t, declarationOf(t, report, "Inline"), "the operation may not run to completion")
}

// TestCompositionKeepsTheCombinationCause holds the refusal one leaf call states when
// its arguments do not add up. The combination names why — two input sizes, or work
// that may not finish — and that statement is the call's cause, not a restatement of
// what one argument has to be.
func TestCompositionKeepsTheCombinationCause(t *testing.T) {
	for _, tc := range []struct{ name, caller, anchor, cause string }{
		{
			name:   "two arguments growing in two sizes",
			caller: "func Mixed(a, b []int) int { return Pair(Sum(a), Sum(b)) }",
			anchor: "Pair(Sum(a), Sum(b))",
			cause:  "grow in more than one input size",
		},
		{
			name:   "an argument holding work that may not finish",
			caller: "func Unsafe(a []int, k int) int { return Pair(Sum(a), 1/k) }",
			anchor: "Pair(Sum(a), 1/k)",
			cause:  "the operation may not run to completion",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, tc.cause)
			if call.Time.Supported() {
				t.Errorf("%s is %s, want unknown", tc.name, describeBound(call))
			}
			wantUnknown(t, declarationOf(t, report, compositionName(tc.caller)), tc.cause)
		})
	}
}

// TestCompositionRefusesSkippedWork checks the two ways a body can hold a proved scan
// and still prove nothing: a scan behind the one return never runs, and a body whose
// branch decides which scan runs.
//
// The first fixture holds nothing the rules refuse beside the scan itself, so the
// refusal is the skipped work and not some other statement behind the return.
func TestCompositionRefusesSkippedWork(t *testing.T) {
	for _, tc := range []struct{ name, caller, reason string }{
		{
			name: "the scan behind the return never runs",
			caller: `func Sink(x []int) int {
	return 0
	v := Sum(x)
	return v
}`,
			reason: "a statement returns before the body's last statement",
		},
		{
			name: "one of two branches decides the work",
			caller: `func Either(x []int, flag bool) int {
	if flag {
		return Sum(x)
	}
	return 0
}`,
			reason: "not a supported constant-time function",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, compositionName(tc.caller)), tc.reason)
		})
	}
}

// TestCompositionKeepsParameterLengthsPerObject holds the boundary of the length a
// composed scan states. The bound is stated in the length the argument's own parameter
// held at entry, so it survives whatever the body does to any *other* parameter and
// fails for the one the body rewrites or hands over.
//
// Each rewrite is spelled the way the source can spell it — a bare assignment, a
// parenthesized destination, a `range` header in the assignment form and an address
// taken through parentheses — because all four change what a later read hands over.
//
// The assertion is at the call and not at the declaration, because a rewrite is often
// itself a statement the rules refuse and the declaration would then stay unknown for
// that reason instead of for the length. The call is the record the length belongs to.
func TestCompositionKeepsParameterLengthsPerObject(t *testing.T) {
	for _, tc := range []struct {
		name, caller, scan string
		// kept holds the bound the named scan earns: the composed one, or the ordinary
		// unknown when the body rewrites or hands over the parameter it reads.
		kept bool
	}{
		{
			name: "a rewritten parameter loses its own length",
			caller: `func Rewritten(x, y []int) int {
	first := Sum(x)
	y = x
	return first + Sum(y)
}`,
			scan: "Sum(y)",
		},
		{
			name: "the healthy peer keeps its length beside the rewrite",
			caller: `func Peer(x, y []int) int {
	second := Sum(y)
	y = x
	return second + Sum(x)
}`,
			scan: "Sum(x)",
			kept: true,
		},
		{
			name: "a parenthesized destination is a store",
			caller: `func Parenthesized(x, y []int) int {
	(x) = y
	first := Sum(x)
	return first + len(y)
}`,
			scan: "Sum(x)",
		},
		{
			name: "a range header in the assignment form stores",
			caller: `func Ranged(ys [][]int, x []int) int {
	for _, x = range ys {
	}
	return Sum(x)
}`,
			scan: "Sum(x)",
		},
		{
			name: "an address of the parameter escapes it",
			caller: `func Escaped(x []int, p *[]int) int {
	p = &(x)
	return Sum(x)
}`,
			scan: "Sum(x)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			scan := onlyResultAt(t, report, src, tc.scan, analysis.TargetExpression, "")
			if tc.kept {
				wantComposition(t, tc.scan, scan)
				return
			}
			wantUnknown(t, scan, "the call to Sum is not a supported operation")
		})
	}
}

// TestCompositionAmbiguousHelperAcrossFiles checks the shared semantic premise in a
// selection where two files each declare the helper. The checker keeps one object for
// the name in either physical order, so neither order may lend the caller a callee.
//
// The control is a second helper of a different name declared once in the same
// selection: it proves the refusal is about the name the source declares twice over
// and not about the selection, the leaf or the caller's shape.
func TestCompositionAmbiguousHelperAcrossFiles(t *testing.T) {
	const leafAndHelper = `func Leaf(n int) int { return n + 1 }

func Sum(items []int) int { s := 0; for _, v := range items { s += v }; return s }

func Total(items []int) int { s := 0; for _, v := range items { s += v }; return s }
`
	const secondSum = `func Sum(items []int) int { return 0 }
`
	const caller = `func ViaLeaf(x []int) int { return Leaf(Sum(x)) }

func ViaTotal(x []int) int { return Leaf(Total(x)) }
`
	for _, layout := range []struct {
		name          string
		first, second string
	}{
		{"the helper leads the selection", leafAndHelper, secondSum + caller},
		{"the caller leads the selection", caller + secondSum, leafAndHelper},
	} {
		t.Run(layout.name, func(t *testing.T) {
			loaded := directoryLoad(t, packageInput("a.go", layout.first), packageInput("b.go", layout.second))
			ambiguous, healthy := false, false
			for _, report := range directoryReports(t, loaded) {
				for _, result := range report.Results {
					switch result.Kind {
					case analysis.TargetFunction, analysis.TargetExpression:
					default:
						continue
					}
					if result.Name == "ViaLeaf" {
						ambiguous = true
						wantUnknown(t, result, "the call to Sum is not a supported operation")
					}
					if result.Name == "ViaTotal" {
						healthy = true
						wantComposition(t, "the control", result)
					}
				}
			}
			if !ambiguous {
				t.Error("no report holds the ambiguous caller")
			}
			if !healthy {
				t.Error("no report holds the healthy control")
			}
		})
	}
}

// TestCompositionKeepsAConditionalPartConditional holds the residual premise a
// conditional part leaves behind. `len(x)` rests on the premise that the predeclared
// name is not shadowed by a declaration in another file of the package, so the sum of
// it and a proved scan is conditional linear and states that premise.
//
// The directory control keeps it conditional as well: settlement promotes a conditional
// Θ(1) whose stated assumptions the checked set discharges, and a conditional growing
// bound is not that shape, so no directory reading turns it established.
func TestCompositionKeepsAConditionalPartConditional(t *testing.T) {
	const caller = `func ViaLeaf(x []int) int { return Leaf(Sum(x) + len(x)) }
`
	src := compositionSource(caller)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	declared := declarationOf(t, report, "ViaLeaf")
	if got := describeBound(declared); got != "Θ(1 + n)/conditional" {
		t.Errorf("ViaLeaf is %s, want Θ(1 + n)/conditional\n  reason: %s", got, declared.Reason)
	}
	if len(declared.Time.Assumptions) == 0 {
		t.Error("ViaLeaf carries no assumption, want the shadowed-name premise")
	}
	if declared.Time.Dimension != compositionSize {
		t.Errorf("ViaLeaf dimension = %+v, want %+v", declared.Time.Dimension, compositionSize)
	}
	loaded := directoryLoad(t, packageInput("a.go", compositionHelpers+caller))
	settled := declarationOf(t, directoryReport(t, loaded, "a.go"), "ViaLeaf")
	if got := describeBound(settled); got != "Θ(1 + n)/conditional" {
		t.Errorf("the directory reading is %s, want the same conditional bound\n  reason: %s",
			got, settled.Reason)
	}
}
