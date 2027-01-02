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
// form, one wrapped in a fixed scalar leaf, an ordinary reassignment of a local,
// arithmetic around a nested argument under a different name and the constant-operand
// forms the completion premise reads: a shift by a nonnegative constant count, zero
// included, and a quotient or remainder by a strictly positive one.
//
// Every shape states the caller's own size and nothing else, and every shape reaches
// the scan through an ordinary expression rather than a whole-body recognizer.
func TestStraightLineComposition(t *testing.T) {
	for _, tc := range []struct {
		name, caller string
		// constants holds the named declarations the constant-operand forms read,
		// prefixed to the source beside the caller so no other case carries them.
		constants string
	}{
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
		{
			// The eager unary and comparison rules compose a growing operand through
			// the same shared straight-line sum the arithmetic rule reads, so the
			// shapes below state the scan's own bound and nothing else.
			name:   "a negation sits around the scan",
			caller: "func Negated(x []int) int { return -Sum(x) }",
		},
		{
			name:   "a plus sits around the scan",
			caller: "func Posed(x []int) int { return +Sum(x) }",
		},
		{
			name:   "a complement sits around the scan",
			caller: "func Complemented(x []int) int { return ^Sum(x) }",
		},
		{
			name: "the negation is stored and returned",
			caller: `func StoredNegation(x []int) int {
	v := -Sum(x)
	return v
}`,
		},
		{
			name:   "the scan is compared with a constant",
			caller: "func EqualZero(x []int) bool { return Sum(x) == 0 }",
		},
		{
			name:   "the comparison is negated",
			caller: "func NotZero(x []int) bool { return !(Sum(x) == 0) }",
		},
		{
			name:   "the scan is ordered against a parameter",
			caller: "func Ordered(x []int, k int) bool { return Sum(x) < k }",
		},
		{
			// The healthy inner comparison the short-circuit refusals carry on
			// their other side stays linear on its own.
			name:   "the scan is ordered above zero",
			caller: "func AboveZero(x []int) bool { return Sum(x) > 0 }",
		},
		// The constant-operand forms the completion premise reads. The named
		// constants sit beside the caller and no other case carries them.
		{
			constants: constantOperandsHead,
			name:      "a shift by a literal count",
			caller:    "func Shifted(x []int) int { return Sum(x) >> 1 }",
		},
		{
			constants: constantOperandsHead,
			name:      "a shift by a parenthesized named constant",
			caller:    "func Stepped(x []int) int { return Sum(x) << (Step) }",
		},
		{
			constants: constantOperandsHead,
			name:      "a quotient by a named constant",
			caller:    "func Quotient(x []int) int { return Sum(x) / Step }",
		},
		{
			constants: constantOperandsHead,
			name:      "a remainder by a literal",
			caller:    "func Remained(x []int) int { return Sum(x) % 2 }",
		},
		{
			constants: constantOperandsHead,
			name:      "a shift by a zero named constant",
			caller:    "func Zeroed(x []int) int { return Sum(x) >> Zero }",
		},
		{
			constants: constantOperandsHead,
			name:      "a quotient by one",
			caller:    "func Ones(x []int) int { return Sum(x) / 1 }",
		},
		{
			// Both Sum(x) calls traverse x. Each costs Θ(1 + n), and their sum
			// is still Θ(1 + n) because both use the same input size.
			constants: constantOperandsHead,
			name:      "two scans over the same slice",
			caller:    "func TwiceOver(x []int) int { return Sum(x) / 2 + Sum(x) >> 2 }",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.constants + tc.caller)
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

// constantOperandsHead states the named constants the constant-operand forms of
// TestStraightLineComposition read, spelled the way the milestone states them and
// joined to the caller the way compositionSource joins the helpers to it.
const constantOperandsHead = "const Step = 2\n\nconst Zero = 0\n\n"

// TestConstantOperandRefusals keeps the refused neighbours beside the admitted
// constant-operand forms. Each shape breaks a premise the reading needs: a runtime
// count even when it is unsigned, a negative constant divisor, a zero divisor, a
// constant the checker rejected beside a healthy one, or a trap inside an operand
// the traversal still walks.
func TestConstantOperandRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, caller, reason string
		// head holds extra declarations beside the helpers.
		head string
		// healthy holds a second declaration beside the refused one that keeps the
		// bound the reading earns.
		healthy string
		// broken marks a fixture whose source the checker rejects, which is the
		// premise the case is about and not an invalid fixture.
		broken bool
	}{
		{
			name:   "a runtime shift count stays refused even when unsigned",
			caller: "func ShiftVar(x []int, k uint) int { return Sum(x) >> k }",
			reason: "the operation may not run to completion",
		},
		{
			name:   "a runtime divisor stays refused",
			caller: "func DivVar(x []int, k int) int { return Sum(x) / k }",
			reason: "the operation may not run to completion",
		},
		{
			name:   "a negative constant divisor stays refused",
			caller: "func NegQuotient(x []int) int { return Sum(x) / Neg }",
			reason: "the operation may not run to completion",
			head:   "const Neg = -1",
		},
		{
			// The checker itself rejects this source: a quotient by a zero constant
			// is invalid Go, so the case holds the invalid-source refusal and the
			// reason it states is an earlier rejection, not evidence that the
			// sign check over the divisor ever fired.
			name:   "a zero named-constant divisor stays refused",
			caller: "func ZeroQuotient(x []int) int { return Sum(x) / Zero }",
			reason: "the call to Sum is not a supported operation",
			head:   "const Zero = 0",
			broken: true,
		},
		{
			// The duplicate leaves go/types holding a usable value for Step, so the
			// broken-constant index is what refuses the read of the count, and the
			// healthy constant beside it keeps its form.
			name: "a constant the checker rejected stays refused beside a healthy one",
			head: "const Step = 2\n\nconst Step = 3\n\nconst Good = 2",
			caller: `func Recovered(x []int) int { return Sum(x) >> Step }

func Healthy(x []int) int { return Sum(x) >> Good }`,
			reason:  "rests on a name the type checker rejected",
			healthy: "Healthy",
			broken:  true,
		},
		{
			// The shift's constant count is sound, so the refusal can only be the
			// walk reaching the runtime-divisor quotient under it: the operands are
			// walked as before and the trap inside one still refuses the whole.
			name:   "a trap inside an operand still refuses",
			caller: "func Trapped(x []int, k int) int { return (20/k)>>1 + Sum(x) }",
			reason: "the operation may not run to completion",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.head + "\n\n" + tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tc.broken {
				t.Fatalf("invalid fixture: ill typed = %v, want %v: %v",
					report.IllTyped, tc.broken, report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, compositionName(tc.caller)), tc.reason)
			if tc.healthy != "" {
				wantComposition(t, tc.healthy, declarationOf(t, report, tc.healthy))
			}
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
// its arguments do not add up. The combination names why — three input sizes, or work
// that may not finish — and that statement is the call's cause, not a restatement of
// what one argument has to be.
//
// The first fixture is the near miss the two-size rule leaves: two arguments over two
// sizes compose, so the cause only survives a third distinct size, and the fixture that
// used to state it over two sizes now states the bound the composition earns. The
// discriminating case is therefore a third scan of a third parameter, which the second
// size's own bound cannot absorb.
func TestCompositionKeepsTheCombinationCause(t *testing.T) {
	for _, tc := range []struct{ name, caller, anchor, bound, cause string }{
		{
			name:   "two arguments growing in two sizes",
			caller: "func Mixed(a, b []int) int { return Pair(Sum(a), Sum(b)) }",
			anchor: "Pair(Sum(a), Sum(b))",
			bound:  "Θ(1 + n + m)",
		},
		{
			name:   "a third argument growing in a third size",
			caller: "func Mixed(a, b, c []int) int { return Pair(Pair(Sum(a), Sum(b)), Sum(c)) }",
			anchor: "Pair(Pair(Sum(a), Sum(b)), Sum(c))",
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
			if tc.bound != "" {
				if got := describeBound(call); got != tc.bound+"/established" {
					t.Errorf("%s is %s, want %s\n  reason: %s", tc.name, got, tc.bound, call.Reason)
				}
				if call.Time.Growth != analysis.GrowthSequentialRanges {
					t.Errorf("%s growth = %v, want %v", tc.name, call.Time.Growth,
						analysis.GrowthSequentialRanges)
				}
				want := [2]analysis.Dimension{
					{Name: "a", Symbol: "n", Definition: "n = len(a)"},
					{Name: "b", Symbol: "m", Definition: "m = len(b)"},
				}
				if call.Time.Dimension != want[0] || call.Time.InnerDimension != want[1] {
					t.Errorf("%s dimensions = %+v and %+v, want %+v and %+v", tc.name,
						call.Time.Dimension, call.Time.InnerDimension, want[0], want[1])
				}
				// The whole body is that one call, so the declaration states the same sum.
				declared := declarationOf(t, report, compositionName(tc.caller))
				if got := describeBound(declared); got != tc.bound+"/established" {
					t.Errorf("%s declaration is %s, want %s\n  reason: %s",
						tc.name, got, tc.bound, declared.Reason)
				}
				return
			}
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

// TestCompositionKeepsAConditionalPartConditionalOverTwoSizes holds the same residual
// premise over a sum that states two sizes. The conditional `len(a)` rides up onto the
// two-size bound rather than being discharged by the established traversal beside it, so
// the pair stays conditional on the shadowed-name premise and the directory control keeps
// it conditional: settlement promotes a conditional Θ(1) whose assumptions the checked set
// discharges, and a conditional growing bound is not that shape at one size or two.
func TestCompositionKeepsAConditionalPartConditionalOverTwoSizes(t *testing.T) {
	const caller = `func Mixed(a, b []int) int { return Sum(a) + len(a) + Sum(b) }
`
	src := compositionSource(caller)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	declared := declarationOf(t, report, "Mixed")
	if got := describeBound(declared); got != "Θ(1 + n + m)/conditional" {
		t.Errorf("Mixed is %s, want Θ(1 + n + m)/conditional\n  reason: %s", got, declared.Reason)
	}
	if declared.Time.Growth != analysis.GrowthSequentialRanges {
		t.Errorf("Mixed growth = %v, want %v", declared.Time.Growth, analysis.GrowthSequentialRanges)
	}
	if len(declared.Time.Assumptions) == 0 {
		t.Error("Mixed carries no assumption, want the shadowed-name premise")
	}
	if declared.Time.Dimension != compositionSizeOf("a", "n") {
		t.Errorf("Mixed dimension = %+v, want %+v", declared.Time.Dimension, compositionSizeOf("a", "n"))
	}
	if declared.Time.InnerDimension != compositionSizeOf("b", "m") {
		t.Errorf("Mixed inner dimension = %+v, want %+v",
			declared.Time.InnerDimension, compositionSizeOf("b", "m"))
	}
	loaded := directoryLoad(t, packageInput("a.go", compositionHelpers+caller))
	settled := declarationOf(t, directoryReport(t, loaded, "a.go"), "Mixed")
	if got := describeBound(settled); got != "Θ(1 + n + m)/conditional" {
		t.Errorf("the directory reading is %s, want the same conditional bound\n  reason: %s",
			got, settled.Reason)
	}
}

// TestScalarWorkKeepsAConditionalPartConditional holds the residual premise over the
// eager comparison: the conditional `len(x)` rides up onto the comparison's bound the
// same way it does over the arithmetic sum, so the declaration stays conditional on
// the shadowed-name premise rather than settling as established.
func TestScalarWorkKeepsAConditionalPartConditional(t *testing.T) {
	const caller = `func CondLen(x []int) bool { return Sum(x) == len(x) }
`
	src := compositionSource(caller)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	declared := declarationOf(t, report, "CondLen")
	if got := describeBound(declared); got != "Θ(1 + n)/conditional" {
		t.Errorf("CondLen is %s, want Θ(1 + n)/conditional\n  reason: %s", got, declared.Reason)
	}
	if len(declared.Time.Assumptions) == 0 {
		t.Error("CondLen carries no assumption, want the shadowed-name premise")
	}
	if declared.Time.Dimension != compositionSize {
		t.Errorf("CondLen dimension = %+v, want %+v", declared.Time.Dimension, compositionSize)
	}
}

// TestScalarWorkRefusals keeps the refused neighbours beside the admitted eager
// unary and comparison work. Each shape breaks a premise the composition needs —
// a third input size, a withdrawn length, a part that may not run to completion,
// an unsupported call, the short circuit that may skip its right operand, or a type
// the checker recovered for a declaration it rejected — and each stays at the
// ordinary unknown.
func TestScalarWorkRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, caller, reason string
		// types holds declarations the fixture states beside the helpers, ahead of
		// the caller, so the caller stays the one declaration compositionName reads.
		types string
		// broken marks a fixture whose source the checker rejects, which is the
		// premise the case is about and not an invalid fixture.
		broken bool
	}{
		{
			name:   "a third size joins the comparison",
			caller: "func Three(x, y, z []int) bool { return (Sum(x) + Sum(y)) == Sum(z) }",
			reason: "more than one input size",
		},
		{
			name: "a rewritten length withdraws the scan beside the comparison",
			caller: `func Rewritten(x, y []int) bool {
	x = y
	return Sum(x) == 0
}`,
			reason: "the call to Sum is not a supported operation",
		},
		{
			// The index may fall outside the storage it reads, so the rules cannot
			// state that this invocation runs to completion, and a growing claim
			// needs that premise.
			name:   "a trap beside the growth refuses the completion",
			caller: "func Trapped(x []int) bool { return Sum(x) == x[0] }",
			reason: "the operation may not run to completion",
		},
		{
			name:   "an unsupported call stays refused beside the comparison",
			caller: "func Dyn(x []int, f func([]int) int) bool { return f(x) == 0 }",
			reason: "call to f is not a supported operation",
		},
		{
			// The comparison is eager, but the short circuit is not: `&&` may skip
			// its right operand, so the boolean rule keeps refusing a growing
			// operand and charges no skipped growth.
			name:   "the short circuit keeps refusing the growing operand",
			caller: "func Short(x []int) bool { return (Sum(x) == 0) && len(x) > 0 }",
			reason: "does not carry a tight constant cost per evaluation",
		},
		{
			// The growth may sit on the side `&&` skips instead. The same
			// constant-per-evaluation check refuses it there: the independent flag
			// may skip the right comparison at any size, so the skipped part is a
			// real possibility rather than an artefact of an empty slice.
			name:   "the short circuit refuses growth on the side it may skip",
			caller: "func ShortRight(x []int, ok bool) bool { return ok && Sum(x) == 0 }",
			reason: "does not carry a tight constant cost per evaluation",
		},
		{
			// `||` skips its right operand the other way around, and the growing
			// comparison there is refused the same way: the flag may skip it at any
			// size rather than only beside an empty slice.
			name:   "the short circuit under `||` refuses growth too",
			caller: "func OrSkip(x []int, ok bool) bool { return ok || Sum(x) > 0 }",
			reason: "does not carry a tight constant cost per evaluation",
		},
		{
			// `!` is not defined on an integer, so the checker rejects the source
			// and the early gate refuses the scan inside the rejected expression
			// before any unary composition is reached. This control keeps that
			// early gate beside the new unary work; it does not exercise the
			// composition itself.
			name:   "a unary operator the operand type invalidates",
			caller: "func BadOp(x []int) bool { return !Sum(x) }",
			reason: "the call to Sum is not a supported operation",
			broken: true,
		},
		{
			// The alias is declared twice over, so go/types still holds a usable
			// int for it and the comparison itself stays well typed, and the read
			// of the parameter resting on the rejected name refuses before any
			// composition can credit the scan.
			name:   "a comparison over a type the checker rejected",
			caller: "func Bad(xs []int, b Broken) bool { return Sum(xs) == b }",
			types:  "type Broken = int\n\ntype Broken = int",
			reason: "b rests on a name the type checker rejected",
			broken: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.caller)
			if tc.types != "" {
				src = compositionSource(tc.types + "\n\n" + tc.caller)
			}
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tc.broken {
				t.Fatalf("invalid fixture: ill typed = %v, want %v: %v",
					report.IllTyped, tc.broken, report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, compositionName(tc.caller)), tc.reason)
		})
	}
}

// TestScalarWorkSingleAliasComparison keeps the healthy half beside the duplicate
// above: one sound `type Broken = int` alias states the same shape the duplicate
// fixture does and the rules admit it, so the refusal is the rejected declaration
// and not the alias, the parameter or the comparison.
func TestScalarWorkSingleAliasComparison(t *testing.T) {
	const caller = "func Aliased(x []int, b Broken) bool { return Sum(x) == b }"
	src := compositionSource("type Broken = int\n\n" + caller)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantComposition(t, "the declaration", declarationOf(t, report, "Aliased"))
}

// compositionSizeOf states one input size over a caller's own slice parameter, in the
// symbol the composition assigns it.
func compositionSizeOf(name, symbol string) analysis.Dimension {
	return analysis.Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ")"}
}

// twoSizeBound is how describeBound renders a sum over two independent sizes.
const twoSizeBound = "Θ(1 + n + m)/established"

// TestStraightLineCompositionOverTwoIndependentSizes covers the four forms one sum
// states: a direct addition of two proved scans over two parameters, the same two scans
// saved to locals and then added, that sum plus one, and a fixed scalar leaf around one
// scan added to the other. The first is the shape the whole-body scan sum already
// published, so the other three have to agree with it rather than state a second bound
// for the same work.
//
// Reasoning: one execution of any of them performs exactly one traversal of `a` and one
// of `b`, so the parts add to Θ(1 + n + m) over n = len(a) and m = len(b). A scan saved
// to a local is charged at the store that performed it, so the later reads and the saved
// addition are the constant work they are and `x + x` does not run the scan twice; a leaf
// over a fixed completed argument performs no second scan of its own; and the two lengths
// stay independent even where the two parameters would share backing storage.
//
// The controls beside the four forms keep the identity typed rather than spelled: the
// order the return names the operands in is the order the sizes are named in, parameters
// that already occupy the symbols a pair would pick state theirs in the next free ones,
// and one object read twice is one length however many parts read it.
func TestStraightLineCompositionOverTwoIndependentSizes(t *testing.T) {
	size := compositionSizeOf
	for _, tc := range []struct {
		name, caller string
		// sizes states the declaration's sizes in the order the parts spell them: two
		// entries for a sum over two independent sizes and one for a single size.
		sizes [2]analysis.Dimension
		// wholeBody marks the two fixtures whose whole body is the one return shape the
		// scan sum publishes, which keeps its own evidence and names its own calls.
		wholeBody bool
		// call names the scan call the form holds when its first parameter already
		// carries the composition's own size, which the shared call assertion reads.
		call string
	}{
		{
			name:   "the two scans are added directly",
			caller: "func Direct(a, b []int) int { return Sum(a) + Sum(b) }",
			sizes:  [2]analysis.Dimension{size("a", "n"), size("b", "m")},
			// The whole body is the one shape the scan sum publishes, which states its own
			// evidence and names its own calls rather than the shared composition's.
			wholeBody: true,
		},
		{
			name: "the two scans are saved to locals and then added",
			caller: `func Saved(a, b []int) int {
	x := Sum(a)
	y := Sum(b)
	return x + y
}`,
			sizes: [2]analysis.Dimension{size("a", "n"), size("b", "m")},
		},
		{
			name: "the saved sum is added to a constant",
			caller: `func SavedPlusOne(a, b []int) int {
	x := Sum(a)
	y := Sum(b)
	return x + y + 1
}`,
			sizes: [2]analysis.Dimension{size("a", "n"), size("b", "m")},
		},
		{
			name:   "a scalar leaf sits around one scan",
			caller: "func ViaLeaf(a, b []int) int { return Leaf(Sum(a)) + Sum(b) }",
			sizes:  [2]analysis.Dimension{size("a", "n"), size("b", "m")},
		},
		{
			name:   "the direct sum is parenthesized",
			caller: "func Parenthesized(a, b []int) int { return (Sum(a) + Sum(b)) + 1 }",
			sizes:  [2]analysis.Dimension{size("a", "n"), size("b", "m")},
		},
		{
			name:      "the operands are named in the other order",
			caller:    "func Reversed(a, b []int) int { return Sum(b) + Sum(a) }",
			sizes:     [2]analysis.Dimension{size("b", "n"), size("a", "m")},
			wholeBody: true,
		},
		{
			name: "the parameters already occupy the pair's symbols",
			caller: `func Collided(n, m []int) int {
	x := Sum(n)
	y := Sum(m)
	return x + y
}`,
			sizes: [2]analysis.Dimension{size("n", "p"), size("m", "q")},
		},
		{
			// One object read by two parts is one length: the second read is constant
			// and does not repeat the scan, so the sum states one size and carries no
			// second term.
			name: "one saved scan is added to itself",
			caller: `func Doubled(a []int) int {
	x := Sum(a)
	return x + x + 1
}`,
			sizes: [2]analysis.Dimension{size("a", "n")},
		},
		{
			name:   "one scan is added to itself directly",
			caller: "func Twice(a []int) int { return Sum(a) + Sum(a) }",
			sizes:  [2]analysis.Dimension{size("a", "n")},
		},
		{
			// Reading the saved scan a second time performs no second traversal, so the
			// declaration still states the two lengths it earned and not a doubled one.
			name: "a saved scan is added to itself and to the other saved scan",
			caller: `func SavedDoubled(a, b []int) int {
	x := Sum(a)
	y := Sum(b)
	return x + x + y + 1
}`,
			sizes: [2]analysis.Dimension{size("a", "n"), size("b", "m")},
		},
		{
			// The eager comparison composes the same sum: two distinct parameters are
			// two independent lengths even where the two scans share backing storage,
			// and each side is charged once where the comparison evaluates it.
			name:   "two scans are compared over two parameters",
			caller: "func Compared(a, b []int) bool { return Sum(a) == Sum(b) }",
			sizes:  [2]analysis.Dimension{size("a", "n"), size("b", "m")},
		},
		{
			// Two calls over one object are two executed evaluations of one length:
			// the sum states that one size and no second term.
			name:   "one scan is compared with itself",
			caller: "func SelfCompared(a []int) bool { return Sum(a) == Sum(a) }",
			sizes:  [2]analysis.Dimension{size("a", "n")},
		},
		{
			// The constant-operand reading composes the same pair sum: a quotient by
			// a strictly positive constant and a shift by a constant count each run
			// to completion, so the two scans add to the one two-size bound and the
			// scan call keeps the bound it earned on its own.
			name:   "two constant operations over two scans",
			caller: "func Both(x, y []int) int { return Sum(x) / 2 + Sum(y) >> 2 }",
			sizes:  [2]analysis.Dimension{size("x", "n"), size("y", "m")},
			call:   "Sum(x)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declared := declarationOf(t, report, compositionName(tc.caller))
			inner := tc.sizes[1]
			paired := tc.sizes[1] != (analysis.Dimension{})
			if !paired {
				inner = analysis.Dimension{}
			}
			// The bound is rendered in the symbols the fixture's sizes carry, so a
			// fixture whose parameters already occupy n and m states its own pair.
			want := "Θ(1)/established"
			growth := analysis.GrowthNone
			switch {
			case paired:
				want = "Θ(" + analysis.SequentialExpression(tc.sizes[0].Symbol, inner.Symbol) + ")/established"
				growth = analysis.GrowthSequentialRanges
			case tc.sizes[0] != (analysis.Dimension{}):
				want = "Θ(1 + " + tc.sizes[0].Symbol + ")/established"
				growth = analysis.GrowthLinear
			}
			if got := describeBound(declared); got != want {
				t.Errorf("the declaration is %s, want %s\n  reason: %s", got, want, declared.Reason)
			}
			if declared.Time.Growth != growth {
				t.Errorf("the declaration growth = %v, want %v", declared.Time.Growth, growth)
			}
			if declared.Time.Dimension != tc.sizes[0] || declared.Time.InnerDimension != inner {
				t.Errorf("the declaration dimensions = %+v and %+v, want %+v and %+v",
					declared.Time.Dimension, declared.Time.InnerDimension, tc.sizes[0], inner)
			}
			if declared.Time.Certainty != analysis.CertaintyEstablished {
				t.Errorf("the declaration certainty = %v, want established", declared.Time.Certainty)
			}
			if len(declared.Time.Assumptions) != 0 {
				t.Errorf("the declaration carries assumptions %v, want none", declared.Time.Assumptions)
			}
			// Both sizes are named in the bound, each over the parameter it counts.
			if !strings.Contains(declared.Reason, tc.sizes[0].Definition) {
				t.Errorf("the declaration does not define %s: %s", tc.sizes[0].Definition, declared.Reason)
			}
			if paired && !strings.Contains(declared.Reason, inner.Definition) {
				t.Errorf("the declaration does not define %s: %s", inner.Definition, declared.Reason)
			}
			if paired {
				// The two lengths stay independent, and the boundary the rule states is the
				// case the two lengths actually leave: an input empty in one size still
				// leaves the other length to traverse, so only an input empty in both
				// reduces to the constant the setups and the operation add up to.
				if !containsEvidence(declared.Time.Evidence, "share backing storage") {
					t.Errorf("the two-size bound does not state the independence fact: %v",
						declared.Time.Evidence)
				}
				if tc.wholeBody {
					// The scan sum keeps its own evidence, which states the setup each of
					// its two calls pays and names the two calls it publishes.
					if !containsEvidence(declared.Time.Evidence,
						"each call still pays its own setup when the slice it forwards is nil or empty") {
						t.Errorf("the scan sum does not state the fixed-setup fact: %v",
							declared.Time.Evidence)
					}
				} else {
					boundary := "an input empty in " + tc.sizes[0].Name + " still leaves the part that counts " +
						inner.Name + " to pay Θ(1 + " + inner.Symbol + ")"
					if !containsEvidence(declared.Time.Evidence, boundary) {
						t.Errorf("the two-size bound does not state the boundary it leaves: want %q in %v",
							boundary, declared.Time.Evidence)
					}
					if !containsEvidence(declared.Time.Evidence, "an input empty in both sizes") {
						t.Errorf("the two-size bound does not state the both-empty case: %v",
							declared.Time.Evidence)
					}
					// Each evaluation is charged where it runs and once, so a saved scan
					// read again is not performed again and each length enters the sum once.
					if !containsEvidence(declared.Time.Evidence, "each evaluation is charged once where it runs") {
						t.Errorf("the two-size bound does not say where it charges each evaluation: %v",
							declared.Time.Evidence)
					}
				}
			}
			if tc.call != "" {
				call := onlyResultAt(t, report, src, tc.call, analysis.TargetExpression, "forwards")
				wantComposition(t, "the scan", call)
			}
			// A time bound says nothing about storage, and nothing here claims the
			// elements a scan traverses were left as they were.
			if carriesAForeignFact(declared) {
				t.Error("the declaration carries a count, a storage measure or an advice record")
			}
			for _, clause := range declared.Time.Evidence {
				if strings.Contains(clause, "element") {
					t.Errorf("the declaration claims something about the elements: %q", clause)
				}
			}
		})
	}
}

// TestStraightLineCompositionChargesEachScanOnce checks where a two-size sum charges the
// work it adds up. Each traversal is charged at the call that performs it, the store into
// a local is charged at the store, and every read after it is the constant read of a
// local — so the saved form and the direct form charge the same two traversals once each.
func TestStraightLineCompositionChargesEachScanOnce(t *testing.T) {
	src := compositionSource(`func Saved(a, b []int) int {
	x := Sum(a)
	y := Sum(b)
	return x + y + 1
}`)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	for _, step := range []struct {
		anchor, reason string
		kind           analysis.TargetKind
		bound          string
	}{
		{"Sum(a)", "forwards", analysis.TargetExpression, linearBound},
		{"Sum(b)", "forwards", analysis.TargetExpression, linearBound},
		{"x := Sum(a)", "short declaration", analysis.TargetStatement, linearBound},
		{"y := Sum(b)", "short declaration", analysis.TargetStatement, linearBound},
		// Every read after the two stores is the constant read of a local, so the
		// return states a constant and the declaration states the sum the stores earned.
		{"x + y", "", analysis.TargetExpression, "Θ(1)/established"},
		{"return x + y + 1", "return of supported", analysis.TargetStatement, "Θ(1)/established"},
	} {
		result := onlyResultAt(t, report, src, step.anchor, step.kind, step.reason)
		if got := describeBound(result); got != step.bound {
			t.Errorf("%s is %s, want %s\n  reason: %s", step.anchor, got, step.bound, result.Reason)
		}
	}
	// Reading a saved scan a second time performs no second traversal, so the return that
	// reads x twice and y once states a constant like the first one does, and the declaration
	// states the two lengths it earned once each and not a doubled one.
	again := compositionSource(`func Saved(a, b []int) int {
	x := Sum(a)
	y := Sum(b)
	return x + x + y + 1
}`)
	second, _ := analyzeSource(t, again)
	if second.IllTyped {
		t.Fatalf("invalid fixture: %v", second.TypeErrors)
	}
	returned := onlyResultAt(t, second, again, "return x + x + y + 1", analysis.TargetStatement,
		"return of supported")
	if got := describeBound(returned); got != "Θ(1)/established" {
		t.Errorf("%s is %s, want Θ(1)/established\n  reason: %s", "return x + x + y + 1", got, returned.Reason)
	}
	declared := declarationOf(t, second, "Saved")
	if got := describeBound(declared); got != twoSizeBound {
		t.Errorf("reading a saved scan twice states %s, want %s\n  reason: %s", got, twoSizeBound,
			declared.Reason)
	}
}

// TestStraightLineCompositionRefusesAThirdSize holds the limit of the two-size sum: a
// third distinct size is one a bound carrying two lengths cannot state, so the whole
// operation refuses rather than reporting a partial sum as the whole's bound.
//
// Reasoning: the refusal is over the third *scan*, not over a third parameter. A
// declaration that takes a third slice nothing traverses states no third size and keeps
// the sum it earned, which the fixture beside these three shows.
func TestStraightLineCompositionRefusesAThirdSize(t *testing.T) {
	for _, tc := range []struct{ name, caller string }{
		{
			name:   "a third scan joins the two directly",
			caller: "func Three(a, b, c []int) int { return Sum(a) + Sum(b) + Sum(c) }",
		},
		{
			name: "a third saved scan joins the two",
			caller: `func ThreeSaved(a, b, c []int) int {
	x := Sum(a)
	y := Sum(b)
	z := Sum(c)
	return x + y + z
}`,
		},
		{
			name:   "a third size sits behind a scalar leaf",
			caller: "func ThreeLeaf(a, b, c []int) int { return Leaf(Sum(a)) + Sum(b) + Sum(c) }",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, compositionName(tc.caller)),
				"more than one input size")
		})
	}
	// A third parameter nothing traverses states no third size, so the sum stands.
	src := compositionSource("func Unused(a, b, c []int) int { return Sum(a) + Sum(b) + 1 }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	declared := declarationOf(t, report, "Unused")
	if got := describeBound(declared); got != twoSizeBound {
		t.Errorf("Unused is %s, want %s\n  reason: %s", got, twoSizeBound, declared.Reason)
	}
	if declared.Time.Dimension != compositionSizeOf("a", "n") {
		t.Errorf("Unused is stated in %+v, want the caller's a", declared.Time.Dimension)
	}
}

// scanCallRefusal is the framing the scan rule states for one call it cannot admit, which
// is what names a refused call at a position the enclosing expression also begins at.
const scanCallRefusal = "the call to Sum is not a supported operation"

// compositionHolder is the pointer shape a competing write reaches a parameter through:
// it stores a pointer to the caller's slice parameter and a pointer method writes through
// it, so the write is real and the source never assigns the parameter.
const compositionHolder = `type Holder struct{ p *[]int }

func (h *Holder) Reset() { *h.p = nil }
`

// compositionHolderSource joins the helpers, the holder shape and one caller.
func compositionHolderSource(caller string) string {
	return "package demo\n\n" + compositionHelpers + "\n\n" + compositionHolder + "\n\n" + caller + "\n"
}

// TestCompositionWithdrawsAFactAWriteReaches checks that a write or an alias withdraws
// the facts that rested on the old value, and that it withdraws them at the call that
// depends on it and nowhere else.
//
// Reasoning: a scan bound is the length its parameter held at function entry, so a store
// into that parameter, an address taken of it or a write that reaches it through a pointer
// states no length a later call may be charged. The invalidation is per parameter, so the
// scan over the parameter nothing touched keeps the bound it earned while the declaration
// that adds the two stays unknown — which is the check that separates a withdrawn fact
// from a declaration refused by some earlier unsupported statement.
//
// The dependent call has to refuse rather than merely fail to earn a proof, since no
// supported result at a position could pass a check that only looks for one: a call that
// vanished from the source would leave the position empty and the check would hold. So
// each dependent is required to state a refusal of its own, which the scan rule's own
// reason names and a position alone cannot, because the enclosing addition begins at its
// left operand. The swap fixture states both calls, so both refusals are required.
//
// The tracking reads the whole body and not the order the statements run in, so an escape
// that follows the scan still withdraws it. A branch is the separate limit: it keeps the
// return's own sum while the declaration over it stays unknown, because what a body with a
// branch costs is not this composition's decision.
func TestCompositionWithdrawsAFactAWriteReaches(t *testing.T) {
	for _, tc := range []struct {
		name, caller string
		// dependents are the calls that read a parameter the write reached, each of which
		// has to refuse. healthy is the scan over the parameter nothing touched, empty
		// where the write reached both.
		dependents           []string
		healthy, healthySize string
	}{
		{
			name: "a pointer method writes through the parameter",
			caller: `func Combined(a, b []int) int {
	r := Holder{&a}
	r.Reset()
	return Sum(a) + Sum(b) + 1
}`,
			dependents:  []string{"Sum(a)"},
			healthy:     "Sum(b)",
			healthySize: "b",
		},
		{
			name: "the parameter is written directly",
			caller: `func Combined(a, b []int) int {
	a = nil
	return Sum(a) + Sum(b) + 1
}`,
			dependents:  []string{"Sum(a)"},
			healthy:     "Sum(b)",
			healthySize: "b",
		},
		{
			// The write reaches the neighbour, so the neighbour is the one that loses its
			// proof and the untouched parameter keeps its own.
			name: "a write reaches the other parameter",
			caller: `func Combined(a, b []int) int {
	b = a
	return Sum(a) + Sum(b) + 1
}`,
			dependents:  []string{"Sum(b)"},
			healthy:     "Sum(a)",
			healthySize: "a",
		},
		{
			// The swap rewrites both, so neither scan keeps a proof and both refuse.
			name: "the two parameters are swapped",
			caller: `func Combined(a, b []int) int {
	a, b = b, a
	return Sum(a) + Sum(b) + 1
}`,
			dependents: []string{"Sum(a)", "Sum(b)"},
		},
		{
			// The escape follows the scan, and the withdrawal does not read order.
			name: "the address is taken after the scan",
			caller: `func Combined(a, b []int) int {
	x := Sum(a)
	r := Holder{&a}
	r.Reset()
	y := Sum(b)
	return x + y + 1
}`,
			dependents:  []string{"Sum(a)"},
			healthy:     "Sum(b)",
			healthySize: "b",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := compositionHolderSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			// The declaration adds a scan whose length no longer holds, so it states none.
			wantUnknown(t, declarationOf(t, report, "Combined"), "not a supported")
			// Each dependent call refuses where it stands: the scan over the length the
			// write reached states no bound, and nothing at that position earned the proof
			// the withdrawn sum would have published. A position alone does not name the
			// call, since the enclosing addition begins at its left operand, so the refusal
			// is the one the scan rule states in its own reason.
			for _, dependent := range tc.dependents {
				line, column := positionOf(t, src, dependent)
				var reasons []string
				refused := false
				for _, result := range report.Results {
					start := result.Target.Range.Start
					if result.Kind != analysis.TargetExpression ||
						start.Line != line || start.Column != column {
						continue
					}
					if result.Time.Supported() {
						t.Errorf("%s earned %s\n  reason: %s", dependent, describeBound(result), result.Reason)
					}
					reasons = append(reasons, describeBound(result)+": "+result.Reason)
					if strings.HasPrefix(result.Reason, scanCallRefusal) {
						refused = true
					}
				}
				if !refused {
					t.Errorf("%s states no refusal of its own; the position holds %v", dependent, reasons)
				}
			}
			if tc.healthy == "" {
				// Both parameters were rewritten, so no scan in the body keeps a proof.
				for _, result := range report.Results {
					if result.Kind == analysis.TargetExpression && strings.Contains(result.Reason, "forwards") {
						t.Errorf("a scan kept %s\n  reason: %s", describeBound(result), result.Reason)
					}
				}
				return
			}
			// The scan over the parameter nothing touched keeps the bound it earned on
			// its own, stated over that parameter and nothing else.
			neighbour := onlyResultAt(t, report, src, tc.healthy, analysis.TargetExpression, "forwards")
			if got := describeBound(neighbour); got != linearBound {
				t.Errorf("%s is %s, want %s\n  reason: %s", tc.healthy, got, linearBound, neighbour.Reason)
			}
			if neighbour.Time.Dimension.Name != tc.healthySize {
				t.Errorf("%s is stated in %+v, want the caller's %s",
					tc.healthy, neighbour.Time.Dimension, tc.healthySize)
			}
		})
	}
}

// TestCompositionRefusesATwoSizeSumBehindABranch holds the limit beside the withdrawal:
// a branch keeps the composition out of the declaration even where the return itself
// states the two-size sum, because a body that may leave early never pays work its last
// statement charges.
func TestCompositionRefusesATwoSizeSumBehindABranch(t *testing.T) {
	const caller = `func Guarded(a, b []int) int {
	if len(a) == 0 {
		return 0
	}
	return Sum(a) + Sum(b) + 1
}
`
	src := compositionSource(caller)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantUnknown(t, declarationOf(t, report, "Guarded"), "combines branch costs")
	// The return's own sum is proved; what the body around it costs is not this rule's.
	returned := onlyResultAt(t, report, src, "return Sum(a) + Sum(b) + 1", analysis.TargetStatement,
		"return of supported")
	if got := describeBound(returned); got != twoSizeBound {
		t.Errorf("the return is %s, want %s\n  reason: %s", got, twoSizeBound, returned.Reason)
	}
}
