package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The established constant callee route charges one direct call of a guarded
// same-package free function whose whole-declaration bound the ordinary rules already
// proved as an unconditional Θ(1) with real evidence, and whose body holds no call but
// a scalar leaf, a constant-table read, the predeclared len or cap, or a fixed-width
// scalar conversion. The controls below hold the two pinned caller shapes, the safe
// third helper, what the call charges beside the invocation, the refusals, the
// separation of cost from completion and the file-order controls.
//
// The pins are synthetic mirrors: the grammar pair copies the declaration shapes of
// internal/annotate/grammar.go, and the bits family copies the pinned math/bits/bits.go
// shapes — the UintSize constant, the Len guard that chooses Len32 or Len64, and the
// guard-accumulate helpers over one byte table — while the table stays synthetic and
// four entries long, the convention the table-read fixtures already follow.
const (
	// constantCalleeGrammar mirrors the pinned caller: a wrapper over a guarded
	// string helper, so the callee's parameter family is string and the actual is a
	// bare string read the expression rules do not cost as a scalar.
	constantCalleeGrammar = `func payloadOK(rest string) bool { return noEdgeWhitespace(rest) }

func noEdgeWhitespace(s string) bool {
	if s == "" {
		return false
	}
	return !isEdgeSpace(s[0]) && !isEdgeSpace(s[len(s)-1])
}

func isEdgeSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\r' }`

	// constantCalleeBits mirrors the pinned math/bits family.
	constantCalleeBits = `const uintSize = 32 << (^uint(0) >> 63)

const UintSize = uintSize

const len8tab = "\x00\x01\x02\x03"

func LeadingZeros(x uint) int { return UintSize - Len(x) }

func Len(x uint) int {
	if UintSize == 32 {
		return Len32(uint32(x))
	}
	return Len64(uint64(x))
}

func Len32(x uint32) (n int) {
	if x >= 1<<16 {
		x >>= 16
		n = 16
	}
	if x >= 1<<8 {
		x >>= 8
		n += 8
	}
	return n + int(len8tab[uint8(x)])
}

func Len64(x uint64) (n int) {
	if x >= 1<<32 {
		x >>= 32
		n = 32
	}
	if x >= 1<<16 {
		x >>= 16
		n += 16
	}
	if x >= 1<<8 {
		x >>= 8
		n += 8
	}
	return n + int(len8tab[uint8(x)])
}`

	// constantCalleeChoose is the safe third control: a scalar guard the ordinary
	// rules prove on their own and a body that holds no call at all.
	constantCalleeChoose = `func Choose(x int) int {
	if x < 0 {
		return 0
	}
	return x * 2
}`

	// constantCalleeThird is the third acceptance caller, a reordered expression.
	constantCalleeThird = `func ThreeMinusChoose(x int) int { return 3 - Choose(x) }`

	// constantCalleeTrap is a real guarded trap: the guard excludes negatives only,
	// so the division below still divides by zero at 0 and the body may not run to
	// completion however constant its own bound is.
	constantCalleeTrap = `func TrapGuard(x int) int {
	if x < 0 {
		return 0
	}
	return 20 / x
}`

	// constantCalleeMutator is the shared-state control: the guard rule refuses a
	// guarded declaration that writes package storage, so no bound reaches the call.
	constantCalleeMutator = `var total int

func Bump(x int) int {
	if x < 0 {
		return 0
	}
	total = x
	return total
}`
)

// constantCalleeClause is the clause the route's verdict rests on, and
// constantCalleeReason the reason one supported call of an admitted callee states.
const (
	constantCalleeClause = "that declaration is a guarded free function whose whole-declaration bound the " +
		"ordinary rules already established"
	constantCalleeReason = "call of the established constant callee"
	// constantCalleeCostOnly is the contract the clause states: a cost-only call
	// promises no completion, no absence of mutation and no effect.
	constantCalleeCostOnly = "states no completion, no absence of mutation and no effect"
)

// constantCalleeSize is the one dimension a growing actual states through the route.
var constantCalleeSize = analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"}

// TestConstantCalleePinsEstablishInDirectory holds both pinned caller shapes and the
// safe third helper: each gains a whole established Θ(1) once the directory settles the
// assumptions the pinned shapes carry.
//
// Reasoning: each callee's own declaration is proved by the ordinary rules — the
// grammar pair by the string guard rule, the bits family by the guard-accumulate and
// table-read rules — and the route admits a callee only on that established bound, read
// from a settled copy so the memoized verdict stays intact. The call then composes
// through the one shared constant-callee combination, so the string actual is charged
// the one fixed-size descriptor it is handed over by, and the table chain keeps its
// priority for the call of Len32 inside Len.
func TestConstantCalleePinsEstablishInDirectory(t *testing.T) {
	src := constantCalleeGrammar + "\n\n" + constantCalleeBits + "\n\n" +
		constantCalleeChoose + "\n\n" + constantCalleeThird
	pins := packageInput("pins.go", src)
	loaded := directoryLoad(t, pins)
	report := directoryReport(t, loaded, "pins.go")
	// The positions the report states are the file's, and the snapshot carries
	// the package clause the raw fixture does not.
	src = string(pins.Data)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, pin := range []struct{ caller, callee, call, ret string }{
		{"payloadOK", "noEdgeWhitespace", "noEdgeWhitespace(rest)", "return noEdgeWhitespace(rest)"},
		{"LeadingZeros", "Len", "Len(x)", "return UintSize - Len(x)"},
		{"ThreeMinusChoose", "Choose", "Choose(x)", "return 3 - Choose(x)"},
	} {
		t.Run(pin.caller, func(t *testing.T) {
			declaration := declarationOf(t, report, pin.caller)
			if got := describeBound(declaration); got != establishedBound {
				t.Errorf("%s reports %s, want %s\n  reason: %s", pin.caller, got, establishedBound,
					declaration.Reason)
			}
			if len(declaration.Time.Assumptions) != 0 {
				t.Errorf("%s keeps assumptions: %v", pin.caller, declaration.Time.Assumptions)
			}
			returned := wantResult(t, report, src, analysis.TargetStatement, pin.ret)
			if !returned.Supported() {
				t.Errorf("the return is unknown: %s", returned.Reason)
			}
			call := onlyResultAt(t, report, src, pin.call, analysis.TargetExpression, constantCalleeReason)
			if got := describeBound(call); got != establishedBound {
				t.Errorf("the call to %s is %s, want %s\n  reason: %s", pin.callee, got, establishedBound,
					call.Reason)
			}
			if !containsEvidence(call.Time.Evidence, constantCalleeClause) {
				t.Errorf("the call lacks the route clause: %v", call.Time.Evidence)
			}
			if !containsEvidence(call.Time.Evidence, constantCalleeCostOnly) {
				t.Errorf("the call does not state the cost-only contract: %v", call.Time.Evidence)
			}
			if len(call.Time.Assumptions) != 0 {
				t.Errorf("the call keeps assumptions: %v", call.Time.Assumptions)
			}
			if carriesAForeignFact(call) {
				t.Error("the call carries storage, a count or an advice record")
			}
		})
	}
	// The string actual is charged what it is: the one fixed-size descriptor the
	// call hands over, which is why the grammar pin composes at all.
	call := onlyResultAt(t, report, src, "noEdgeWhitespace(rest)", analysis.TargetExpression,
		constantCalleeReason)
	if !containsEvidence(call.Time.Evidence, "the argument rest") {
		t.Errorf("the call does not charge its string actual: %v", call.Time.Evidence)
	}
	// The callee's own declaration keeps its settled proof and names the checked
	// set in place of the unchecked-sibling assumption.
	callee := declarationOf(t, report, "noEdgeWhitespace")
	if got := describeBound(callee); got != establishedBound {
		t.Errorf("noEdgeWhitespace reports %s, want %s\n  reason: %s", got, establishedBound, callee.Reason)
	}
	if evidence := strings.Join(callee.Time.Evidence, " "); !strings.Contains(evidence, directorySettledClause) {
		t.Errorf("noEdgeWhitespace does not name the checked set: %s", evidence)
	}
	// The table chain keeps its priority: the call of Len32 inside Len states the
	// table clause, not this one.
	tableCall := onlyResultAt(t, report, src, "Len32(uint32(x))", analysis.TargetExpression, "")
	if got := describeBound(tableCall); got != establishedBound {
		t.Errorf("the call of Len32 is %s, want %s\n  reason: %s", got, establishedBound, tableCall.Reason)
	}
	if !strings.Contains(tableCall.Reason, "constant-table read") {
		t.Errorf("the call of Len32 does not state the table clause: %s", tableCall.Reason)
	}
	if containsEvidence(tableCall.Time.Evidence, constantCalleeClause) {
		t.Error("the table call carries the constant callee clause")
	}
}

// TestConstantCalleeChargesEveryActual holds what the call charges beside the
// invocation: a literal actual, a saved value, one actual whose own cost grows with
// the caller's input size, and one the file cannot settle.
//
// Reasoning: the shared combination costs every argument once where the call evaluates
// it. A literal and a saved value are constants the ordinary rules already proved, so
// the call keeps the constant it always had, a growing actual makes the whole call grow
// with that same size over an operation the completion premise holds to run to
// completion, and an unsettled one rides up onto the call as the precondition it is.
func TestConstantCalleeChargesEveryActual(t *testing.T) {
	for _, tc := range []struct {
		name, caller, anchor, want string
		dimension                  analysis.Dimension
	}{
		{"a literal actual", "func Literal() int { return Choose(3) }", "Choose(3)", establishedBound,
			analysis.Dimension{}},
		{"a saved value", "func Saved(x int) int { doubled := Choose(x)\nreturn doubled + doubled }",
			"Choose(x)", establishedBound, analysis.Dimension{}},
		{"a growing actual", "func Grown(xs []int) int { return Choose(Sum(xs)) }", "Choose(Sum(xs))",
			linearBound, constantCalleeSize},
		{"an actual the file cannot settle", "func Guess(xs []int) int { return Choose(len(xs)) }",
			"Choose(len(xs))", conditionalBound, analysis.Dimension{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(compositionHelpers, constantCalleeChoose, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, constantCalleeReason)
			if got := describeBound(call); got != tc.want {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, tc.want, call.Reason)
			}
			if tc.dimension.Name != "" {
				if call.Time.Dimension != tc.dimension {
					t.Errorf("the call states %+v, want %+v", call.Time.Dimension, tc.dimension)
				}
				if !containsEvidence(call.Time.Evidence, "the call evaluates every argument exactly once") {
					t.Errorf("the grown call lacks the growth clause: %v", call.Time.Evidence)
				}
			}
			if !containsEvidence(call.Time.Evidence, constantCalleeClause) {
				t.Errorf("the call lacks the route clause: %v", call.Time.Evidence)
			}
			// The enclosing declaration keeps the bound the call earned.
			enclosing := declarationOf(t, report, compositionName(tc.caller))
			if got := describeBound(enclosing); got != tc.want {
				t.Errorf("the declaration is %s, want %s\n  reason: %s", got, tc.want, enclosing.Reason)
			}
		})
	}
}

// TestConstantCalleePinsStayUnknownInIsolation holds the honest unknown beside the
// acceptance. One isolated file settles no shadow assumption, so the two pinned shapes
// keep conditional callee bounds the bound gate does not read and their callers stay
// unknown. The safe third helper states no assumption at all, so it keeps its
// established bound even in isolation — the route is not what the isolation refuses.
func TestConstantCalleePinsStayUnknownInIsolation(t *testing.T) {
	grammar, _ := analyzeSource(t, decl(constantCalleeGrammar))
	wantUnknown(t, declarationOf(t, grammar, "payloadOK"), "not a supported operation")
	if got := describeBound(declarationOf(t, grammar, "noEdgeWhitespace")); got != conditionalBound {
		t.Errorf("noEdgeWhitespace reports %s, want %s", got, conditionalBound)
	}
	bits, _ := analyzeSource(t, decl(constantCalleeBits))
	wantUnknown(t, declarationOf(t, bits, "LeadingZeros"), "not a supported operation")
	for _, name := range []string{"Len", "Len32", "Len64"} {
		if got := describeBound(declarationOf(t, bits, name)); got != conditionalBound {
			t.Errorf("%s reports %s, want %s", name, got, conditionalBound)
		}
	}
	third, _ := analyzeSource(t, decl(constantCalleeChoose, constantCalleeThird))
	if got := describeBound(declarationOf(t, third, "ThreeMinusChoose")); got != establishedBound {
		t.Errorf("ThreeMinusChoose reports %s, want %s\n  reason: %s", got, establishedBound,
			declarationOf(t, third, "ThreeMinusChoose").Reason)
	}
}

// TestConstantCalleeChargesTheSettledCalleeBound holds the whole caller across the
// directory boundary: a callee whose own bound the active directory settles earns an
// established call, and the caller earns the bound that call carries rather than the
// assumption the callee's memoized verdict still names.
//
// Reasoning: the callee converts through the predeclared int, so its memoized Θ(1) is
// conditional on that name being unshadowed and the directory settles it. The route
// reads the settled record and not the memoized one, so the call names the checked set
// and states no assumption, and the caller's growth is the argument's alone. Isolation
// settles nothing, so the callee keeps its conditional bound and the caller keeps the
// unknown it always had; the paired control is a caller whose actual the file cannot
// settle either way, which stays conditional.
func TestConstantCalleeChargesTheSettledCalleeBound(t *testing.T) {
	callee := "func Conv(x int) int {\n\tif x < 0 {\n\t\treturn int(x)\n\t}\n\treturn 1\n}"
	grown := "func Grows(xs []int) int { return Conv(Sum(xs)) }"
	settled := packageInput("settled.go", strings.Join([]string{compositionHelpers, callee, grown}, "\n\n")+"\n")
	report := directoryReport(t, directoryLoad(t, settled), "settled.go")
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	src := string(settled.Data)
	call := onlyResultAt(t, report, src, "Conv(Sum(xs))", analysis.TargetExpression, constantCalleeReason)
	if got := describeBound(call); got != linearBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, linearBound, call.Reason)
	}
	if len(call.Time.Assumptions) != 0 {
		t.Errorf("the call keeps assumptions: %v", call.Time.Assumptions)
	}
	if evidence := strings.Join(call.Time.Evidence, " "); !strings.Contains(evidence, directorySettledClause) {
		t.Errorf("the call does not name the checked set: %s", evidence)
	}
	caller := declarationOf(t, report, "Grows")
	if got := describeBound(caller); got != linearBound {
		t.Errorf("Grows reports %s, want %s\n  reason: %s", got, linearBound, caller.Reason)
	}
	if len(caller.Time.Assumptions) != 0 {
		t.Errorf("Grows keeps assumptions: %v", caller.Time.Assumptions)
	}

	isolated, _ := analyzeSource(t, decl(compositionHelpers, callee, grown))
	wantUnknown(t, declarationOf(t, isolated, "Grows"), "not a supported operation")
	// The paired control: a caller whose actual the file cannot settle stays conditional
	// in isolation whatever this route does for the callee's own bound.
	control, _ := analyzeSource(t, decl(compositionHelpers, constantCalleeChoose,
		"func Guess(xs []int) int { return Choose(len(xs)) }"))
	guessed := declarationOf(t, control, "Guess")
	if got := describeBound(guessed); got != conditionalBound {
		t.Errorf("Guess reports %s, want %s\n  reason: %s", got, conditionalBound, guessed.Reason)
	}
}

// TestConstantCalleeRefuses covers the callees and the invocations the route turns
// away. Every one keeps the caller unknown through the refusal the scalar-leaf rule
// states, and each fails one premise of its own: a body with no guard, a callee that
// writes shared storage, a name that resolves to no function, a second declaration of
// a name and a call that would have to chain.
func TestConstantCalleeRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		// unknownAny holds the declarations that keep no bound whatever their own
		// cause, and established the controls whose callee stands proved on its own.
		unknown, unknownAny, established []string
	}{
		{"an unguarded callee", decl("func Bare(x int) int { return x << 1 }",
			"func Use(x int) int { return 3 - Bare(x) }"),
			[]string{"Use"}, nil, []string{"Bare"}},
		{"a guarded callee that writes shared storage", decl(constantCalleeMutator,
			"func Use(x int) int { return 3 - Bump(x) }"),
			[]string{"Use"}, []string{"Bump"}, nil},
		{"an aliased callee", decl(constantCalleeChoose, "var pick = Choose",
			"func Use(x int) int { return 3 - pick(x) }"),
			[]string{"Use"}, nil, []string{"Choose"}},
		{"a shadowed name", decl(constantCalleeChoose,
			"func Use(x int) int {\nChoose := func(v int) int { return 0 }\nreturn 3 - Choose(x)\n}"),
			[]string{"Use"}, nil, []string{"Choose"}},
		{"a duplicate declaration", decl("func Dup(x int) int { if x < 0 { return 0 }; return x * 2 }",
			"func Dup(x int) int { return x }",
			"func Use(x int) int { return 3 - Dup(x) }"),
			[]string{"Use"}, nil, nil},
		// A cycle states no first callee, so the route admits nothing that would
		// have to chain to settle itself.
		{"a self cycle", decl("func A(x int) int { if x < 0 { return 0 }; return 8 - A(x) }"),
			[]string{"A"}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			for _, name := range tc.unknown {
				wantUnknown(t, declarationOf(t, report, name), "not a supported operation")
			}
			for _, name := range tc.unknownAny {
				if got := describeBound(declarationOf(t, report, name)); got != boundUnknown {
					t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, boundUnknown,
						declarationOf(t, report, name).Reason)
				}
			}
			for _, name := range tc.established {
				if got := describeBound(declarationOf(t, report, name)); got != establishedBound {
					t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, establishedBound,
						declarationOf(t, report, name).Reason)
				}
			}
		})
	}
}

// TestConstantCalleeRequiresScalarOrStringParameters holds the parameter contract in an
// intact directory, where the callee's own bound settles and only this gate can still
// refuse the call. A slice argument does copy in constant time, but that copy is outside
// this contract — no rule here measures it — so the caller keeps the unknown it always
// had while the callee keeps the bound its own declaration earns.
//
// Reasoning: the two accepted shapes are the two the clause states, and the callback
// refuses beside them on the dependency gate rather than the parameter one.
func TestConstantCalleeRequiresScalarOrStringParameters(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  []string
		// unknown holds the callers and established the callees and accepted callers.
		unknown, established []string
	}{
		{"a slice parameter", []string{
			"func Wide(xs []int) int { if len(xs) < 1 { return 1 }; return 2 }",
			"func Use(xs []int) int { return Wide(xs) }"},
			[]string{"Use"}, []string{"Wide"}},
		{"a scalar parameter written as an alias", []string{"type Count = int",
			"func Picked(c Count) int { if c < 0 { return 0 }; return c * 2 }",
			"func Use(c Count) int { return 3 - Picked(c) }"},
			nil, []string{"Picked", "Use"}},
		{"an underlying string parameter", []string{
			"func Trimmed(s string) int { if s == \"\" { return 1 }; return 2 }",
			"func Use(s string) int { return 3 - Trimmed(s) }"},
			nil, []string{"Trimmed", "Use"}},
		{"a callback the callee holds", []string{"var double = func(x int) int { return x + x }",
			"func Halved(x int) int { if x < 0 { return 0 }; return double(x) }",
			"func Use(x int) int { return 3 - Halved(x) }"},
			[]string{"Use", "Halved"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := packageInput("pins.go", strings.Join(tc.src, "\n\n")+"\n")
			report := directoryReport(t, directoryLoad(t, snapshot), "pins.go")
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			for _, name := range tc.unknown {
				wantUnknown(t, declarationOf(t, report, name), "not a supported operation")
			}
			for _, name := range tc.established {
				if got := describeBound(declarationOf(t, report, name)); got != establishedBound {
					t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, establishedBound,
						declarationOf(t, report, name).Reason)
				}
			}
		})
	}
}

// TestConstantCalleeKeepsCostApartFromCompletion holds the separation the route
// draws: a bound states work every invocation pays for, and a call of a callee whose
// own body may not run to completion states that constant cost while it authorizes no
// later work.
//
// Reasoning: the guard of TrapGuard excludes negatives only, so the division inside it
// still divides by zero at 0 and the completion premise refuses the body. The growing
// straight-line composition reads that fact on the new call, with no earlier lookup to
// lean on, whether the call sits in a store before the scan, in the argument itself or
// in a division the call evaluates before the scan, while the safe neighbour shows a
// callee that does complete carrying the growth. An unguarded callee holding the same
// division keeps the Θ(1) its own declaration earns, but opens with no guard, so the
// route admits no invocation of it and its caller keeps the unknown either way.
func TestConstantCalleeKeepsCostApartFromCompletion(t *testing.T) {
	src := decl(compositionHelpers, constantCalleeChoose, constantCalleeTrap,
		"func Before(xs []int) int {\n\t_ = TrapGuard(0)\n\treturn Sum(xs)\n}",
		"func GrownTrap(xs []int) int { return TrapGuard(Sum(xs)) }",
		// The trap rides up on the actual: the callee completes, but the division
		// the call evaluates before the scan may not.
		"func TrappingActual(xs []int) int { return Pair(Choose(20/xs[0]), Sum(xs)) }",
		// The same division behind an unguarded callee: its own declaration is Θ(1),
		// but the route admits no invocation of it, so the caller keeps the unknown
		// even before any growing work.
		"func Unguarded(x int) int { return 20 / x }",
		"func BeforeUnguarded(xs []int) int {\n\t_ = Unguarded(0)\n\treturn Sum(xs)\n}",
		"func Plain(xs []int) int { return Pair(Choose(2), Sum(xs)) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	for _, name := range []string{"Before", "GrownTrap", "TrappingActual"} {
		wantUnknown(t, declarationOf(t, report, name), "may not run to completion")
	}
	wantUnknown(t, declarationOf(t, report, "BeforeUnguarded"), "not a supported operation")
	if got := describeBound(declarationOf(t, report, "Unguarded")); got != establishedBound {
		t.Errorf("Unguarded reports %s, want %s\n  reason: %s", got, establishedBound,
			declarationOf(t, report, "Unguarded").Reason)
	}
	// TrapGuard's own bound is established and the call states it: the work the
	// source performs before the division is the work every invocation pays for.
	if got := describeBound(declarationOf(t, report, "TrapGuard")); got != establishedBound {
		t.Errorf("TrapGuard reports %s, want %s", got, establishedBound)
	}
	call := onlyResultAt(t, report, src, "TrapGuard(0)", analysis.TargetExpression, constantCalleeReason)
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
	// The safe neighbour: a callee that does complete carries the growing actual.
	plain := declarationOf(t, report, "Plain")
	if got := describeBound(plain); got != linearBound {
		t.Errorf("Plain reports %s, want %s\n  reason: %s", got, linearBound, plain.Reason)
	}
	if plain.Time.Dimension != constantCalleeSize {
		t.Errorf("Plain states %+v, want %+v", plain.Time.Dimension, constantCalleeSize)
	}
}

// TestConstantCalleeChargesGuardedCalleeControls keeps the two sources the wrapper and
// word-transform controls hold, now that the route charges a guarded callee, and states
// the evidence they no longer carry: the caller proves the bound through this route and
// through no transform or wrapper clause.
func TestConstantCalleeChargesGuardedCalleeControls(t *testing.T) {
	for _, tc := range []struct{ name, src, call, other string }{
		{"a guarded word transform callee",
			decl("func Fold(x uint32) uint32 { if x == 0 {\n\t\treturn 0\n\t}\n\treturn x }",
				"func Use(x uint32) uint32 { return Fold(x) }"),
			"Fold(x)", "unsigned word transform"},
		{"a guarded callee over a scalar leaf",
			decl(wrapperHelpers, "func Guard(x int) int { if x > 0 { return Twice(x) }; return 0 }\n"+
				"func Use(x int) int { return Guard(x) }"),
			"Guard(x)", "free-function wrapper"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			if got := describeBound(declarationOf(t, report, "Use")); got != establishedBound {
				t.Errorf("Use reports %s, want %s\n  reason: %s", got, establishedBound,
					declarationOf(t, report, "Use").Reason)
			}
			call := onlyResultAt(t, report, tc.src, tc.call, analysis.TargetExpression, constantCalleeReason)
			if got := describeBound(call); got != establishedBound {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
			}
			if !containsEvidence(call.Time.Evidence, constantCalleeClause) {
				t.Errorf("the call lacks the route clause: %v", call.Time.Evidence)
			}
			stated := strings.Join(append(append([]string{}, call.Time.Evidence...), call.Reason), " ")
			if strings.Contains(stated, tc.other) {
				t.Errorf("the call states the %s clause although that route refused it: %s", tc.other, stated)
			}
		})
	}
}

// TestConstantCalleeAcrossFilesAndOrders holds the boundary the shared candidate map
// exists for: the callee and the caller live in different files, and neither the file
// order nor the declaration position decides the verdict. A healthy neighbour in the
// caller's file keeps its own result.
func TestConstantCalleeAcrossFilesAndOrders(t *testing.T) {
	callee := constantCalleeChoose
	caller := constantCalleeThird + "\n\nfunc Neighbor(x int) int { return x + 1 }"
	for _, tc := range []struct {
		label                  string
		calleeName, callerName string
		calleeFirst            bool
	}{
		{"the callee first", "a_callee.go", "b_caller.go", true},
		{"the caller first", "b_callee.go", "a_caller.go", false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			calleeFile, callerFile := packageInput(tc.calleeName, callee), packageInput(tc.callerName, caller)
			first, second := calleeFile, callerFile
			if !tc.calleeFirst {
				first, second = second, first
			}
			report := directoryReport(t, directoryLoad(t, first, second), tc.callerName)
			if got := describeBound(declarationOf(t, report, "ThreeMinusChoose")); got != establishedBound {
				t.Errorf("ThreeMinusChoose reports %s, want %s\n  reason: %s", got, establishedBound,
					declarationOf(t, report, "ThreeMinusChoose").Reason)
			}
			call := onlyResultAt(t, report, string(callerFile.Data), "Choose(x)", analysis.TargetExpression,
				constantCalleeReason)
			if got := describeBound(call); got != establishedBound {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
			}
			if got := describeBound(declarationOf(t, report, "Neighbor")); got != establishedBound {
				t.Errorf("the neighbour reports %s, want %s", got, establishedBound)
			}
		})
	}
}

// TestConstantCalleeRefusalsHoldInEitherFileOrder holds the refusals across the same
// boundary: the guarded Choose and the issue callee share one file, the healthy caller
// and the issue caller share the other, and the two files swap both their names and
// their loading order between rows.
//
// Reasoning: the candidate map is keyed by the checker's own object and each entry keeps
// the analyzer of the file that declares it, so neither the file order nor the
// declaration position decides a verdict. The two healthy declarations keep their bound
// in every row, which separates a refusal of the case from a refusal of the selection.
func TestConstantCalleeRefusalsHoldInEitherFileOrder(t *testing.T) {
	// healthy is the guarded callee the rows turn into an issue, and caller the
	// cross-file call of it.
	const healthy = "func Bad(x int) int { if x == 0 { return 0 }; return x }"
	const caller = "func Use(x int) int { return Bad(x) }"
	for _, tc := range []struct {
		name string
		// callee and peer are the declarations each file holds beside its fixed
		// content, and use the caller the caller's file holds.
		callee, peer, use string
		// refusal is the reason the caller states when it claims no bound, and
		// empty in the row where the caller earns the bound its callee does.
		refusal string
	}{
		{"a callee the checker rejects",
			"func Bad(x int) int { if x == 0 { return missing }; return x }", "", caller,
			"not a supported operation"},
		{"a guarded name the other file redeclares", healthy,
			"func Bad(x int) int { return 1 }", caller, "not a supported operation"},
		// A cycle states no first callee, so the route admits nothing that would
		// have to chain to settle itself, and it holds here across the boundary.
		{"a mutual cycle across the two files",
			"func Bad(x int) int { if x < 0 { return 0 }; return B(x) }",
			"func B(x int) int { if x < 0 { return 0 }; return Bad(x) }", caller,
			"not a supported operation"},
		// An actual count the signature does not take leaves the checker no usable
		// subtree, so the caller keeps the refusal the unsound-form rule states.
		{"an actual count the signature does not take", healthy, "",
			"func Use(x int) int { return Choose(x, x) }", "reported a problem for"},
		{"a healthy guarded callee", healthy, "", caller, ""},
	} {
		for _, order := range []struct {
			label                string
			calleeName, peerName string
			calleeFirst          bool
		}{
			{"the callee file first", "a_case.go", "b_peer.go", true},
			{"the caller file first", "b_case.go", "a_peer.go", false},
		} {
			t.Run(tc.name+"/"+order.label, func(t *testing.T) {
				calleeFile := packageInput(order.calleeName,
					strings.Join([]string{constantCalleeChoose, tc.callee}, "\n\n"))
				peerFile := packageInput(order.peerName,
					strings.Join([]string{constantCalleeThird, tc.use, tc.peer}, "\n\n"))
				first, second := calleeFile, peerFile
				if !order.calleeFirst {
					first, second = second, first
				}
				loaded := directoryLoad(t, first, second)
				calleeReport := directoryReport(t, loaded, order.calleeName)
				peerReport := directoryReport(t, loaded, order.peerName)
				for _, held := range []struct {
					report analysis.Report
					name   string
				}{{calleeReport, "Choose"}, {peerReport, "ThreeMinusChoose"}} {
					if got := describeBound(declarationOf(t, held.report, held.name)); got != establishedBound {
						t.Errorf("%s reports %s, want %s\n  reason: %s", held.name, got, establishedBound,
							declarationOf(t, held.report, held.name).Reason)
					}
				}
				issue := declarationOf(t, peerReport, "Use")
				if tc.refusal == "" {
					if got := describeBound(issue); got != establishedBound {
						t.Errorf("Use reports %s, want %s\n  reason: %s", got, establishedBound, issue.Reason)
					}
					return
				}
				wantUnknown(t, issue, tc.refusal)
			})
		}
	}
}

// TestConstantCalleeRejectsBrokenTypeNames holds the line the proof must not cross: a
// redeclared name still leaves go/types holding one usable type, so a callee whose
// parameter rests on a rejected name keeps its call unknown while the clean sibling of
// the same package keeps its bound.
func TestConstantCalleeRejectsBrokenTypeNames(t *testing.T) {
	src := decl(
		"type Bad = int",
		"type Bad = string",
		"func Faulty(x Bad) int { if x < 0 { return 0 }; return x * 2 }",
		constantCalleeChoose,
		"func UseFaulty(x Bad) int { return 3 - Faulty(x) }",
		"func UseSound(x int) int { return 3 - Choose(x) }",
	)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v\n  source: %s", report.TypeErrors, src)
	}
	if got := describeBound(declarationOf(t, report, "UseFaulty")); got != boundUnknown {
		t.Errorf("UseFaulty reports %s, want %s", got, boundUnknown)
	}
	if got := describeBound(declarationOf(t, report, "UseSound")); got != establishedBound {
		t.Errorf("UseSound reports %s, want %s\n  reason: %s", got, establishedBound,
			declarationOf(t, report, "UseSound").Reason)
	}
}

// TestConstantCalleePropagatesConstantOperands holds the completion propagation the
// constant-operand reading has for this route. A guarded callee over a constant shift
// now earns the shared completion premise, so a call of it with a growing actual
// composes into the caller's size. Two neighbours keep the premise honest: a callee
// whose body divides by a runtime value still refuses completion, and a callee reading
// through a conversion keeps the conversion's shadow premise — the route admits an
// unconditional Θ(1) only, so the isolated caller stays unknown until the directory
// settles that premise and only that.
func TestConstantCalleePropagatesConstantOperands(t *testing.T) {
	const shifted = "func Shifted(x int) int { if x < 0 { return 0 }; return x >> 1 }"
	const converted = "func Converted(x int) int { if x < 0 { return 0 }; return int(x >> 1) }"
	const divided = "func Divided(x int) int { if x < 0 { return 0 }; return 20 / x }"
	const callers = "func Grown(xs []int) int { return Shifted(Sum(xs)) }\n\n" +
		"func Guarded(xs []int) int { return Converted(Sum(xs)) }\n\n" +
		"func Unsafe(xs []int) int { return Divided(Sum(xs)) }"
	src := decl(compositionHelpers, shifted, converted, divided, callers)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	// The constant-shift body completes, so the growing actual composes and the call
	// states this route's reason beside the scan's bound.
	call := onlyResultAt(t, report, src, "Shifted(Sum(xs))", analysis.TargetExpression, constantCalleeReason)
	if got := describeBound(call); got != linearBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, linearBound, call.Reason)
	}
	grown := declarationOf(t, report, "Grown")
	if got := describeBound(grown); got != linearBound {
		t.Errorf("Grown reports %s, want %s\n  reason: %s", got, linearBound, grown.Reason)
	}
	if grown.Time.Dimension != constantCalleeSize {
		t.Errorf("Grown states %+v, want %+v", grown.Time.Dimension, constantCalleeSize)
	}
	// The conversion keeps its shadow premise, so the route admits no invocation in
	// the isolated file and the caller keeps the unknown.
	wantUnknown(t, declarationOf(t, report, "Guarded"), "not a supported operation")
	// The runtime divisor still refuses the completion.
	wantUnknown(t, declarationOf(t, report, "Unsafe"), "may not run to completion")

	// The checked directory settles the conversion's premise and only that, so the
	// guarded caller earns the bound its call carries while the trap stays.
	pins := packageInput("pins.go", strings.Join([]string{
		compositionHelpers, shifted, converted, divided, callers}, "\n\n")+"\n")
	settled := directoryReport(t, directoryLoad(t, pins), "pins.go")
	guarded := declarationOf(t, settled, "Guarded")
	if got := describeBound(guarded); got != linearBound {
		t.Errorf("the settled Guarded reports %s, want %s\n  reason: %s", got, linearBound, guarded.Reason)
	}
	wantUnknown(t, declarationOf(t, settled, "Unsafe"), "may not run to completion")
}

// TestConstantCalleeLeavesTheWrapperRouteAlone holds the boundary between the two
// declaration-bound routes: the wrapper route reads straight-line bodies and this one
// reads guarded ones, so no declaration is a candidate for both and the wrapper proofs
// keep exactly the verdicts they held before this route existed.
func TestConstantCalleeLeavesTheWrapperRouteAlone(t *testing.T) {
	src := decl(wrapperHelpers, "func Use(x int) int { return Wrap(x) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	call := onlyResultAt(t, report, src, "Wrap(x)", analysis.TargetExpression, "")
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence, "free-function wrapper") {
		t.Errorf("the call does not state the wrapper clause: %v", call.Time.Evidence)
	}
	if containsEvidence(call.Time.Evidence, constantCalleeClause) {
		t.Error("the call states the constant callee clause although the wrapper route answered first")
	}
}
