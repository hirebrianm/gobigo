package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// methodLeafPair is the representative example: a scalar value-receiver method
// leaf, a method that calls it, and a free function that calls it. Finished is a
// leaf because its one return is a short-circuit of two scalar comparisons over
// the receiver and known constants. Stable calls the leaf, so Stable is not
// itself a leaf and a call of it stays unknown, while the call of Finished inside
// Stable and inside Ready stays established. Only one leaf level is proved.
const methodLeafPair = `package demo

type Phase uint8

const (
	Done Phase = iota
	Failed
)

func (p Phase) Finished() bool { return p == Done || p == Failed }

func (p Phase) Stable() bool { return p.Finished() }

func Ready(p Phase) bool { return p.Finished() }
`

// TestMethodLeafCallPropagatesConstantTime covers the happy path: a direct call
// of a scalar value-receiver method leaf earns an established Θ(1), the caller
// lifts it, and the file's own order cannot change the resolution.
//
// Reasoning: the checker binds p.Finished to the Phase.Finished method object,
// the receiver p is a plain reference to a value of exactly the declared receiver
// type, and the declaration is a leaf, so the call is one constant operand. The
// prepass indexes the method before any traversal, so a caller that appears
// earlier in the file still resolves the call.
func TestMethodLeafCallPropagatesConstantTime(t *testing.T) {
	report, _ := analyzeSource(t, methodLeafPair)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, name := range []string{"Finished", "Stable", "Ready"} {
		if got := describeBound(declarationOf(t, report, name)); got != establishedBound {
			t.Errorf("func %s is %s, want %s\n  reason: %s", name, got, establishedBound,
				declarationOf(t, report, name).Reason)
		}
	}
	calls := 0
	for _, result := range report.Results {
		if result.Kind != analysis.TargetExpression ||
			!strings.Contains(result.Reason, "call of the scalar leaf method Phase.Finished") {
			continue
		}
		calls++
		if got := describeBound(result); got != establishedBound {
			t.Errorf("the leaf call is %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
		}
		if got := len(result.Time.Assumptions); got != 0 {
			t.Errorf("the leaf call lists %d assumptions, want none", got)
		}
		if got := len(result.Time.Evidence); got != 4 {
			t.Errorf("the leaf call carries %d evidence clauses, want 4: %v", got, result.Time.Evidence)
		}
	}
	if calls != 2 {
		t.Errorf("found %d leaf method call results, want 2", calls)
	}

	// Declaring the caller first changes nothing: the prepass indexes the method
	// before any traversal, so resolution is independent of declaration order.
	const callerFirst = `package demo

func Ready(p Phase) bool { return p.Finished() }

type Phase uint8

const Done Phase = 1

func (p Phase) Finished() bool { return p == Done }
`
	reversed, _ := analyzeSource(t, callerFirst)
	if reversed.IllTyped {
		t.Fatalf("fixture is ill typed: %v", reversed.TypeErrors)
	}
	call := onlyResultAt(t, reversed, callerFirst, "p.Finished()", analysis.TargetExpression, "")
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the caller-first leaf call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
}

// TestMethodLeafCallRefusesUnnamedOrBlankReceiver covers the declaration the
// leaf rule refuses whatever its body: a receiver without a name, or with the
// blank one, is not a named scalar receiver even when the method returns a
// literal, so a call of it stays unknown.
func TestMethodLeafCallRefusesUnnamedOrBlankReceiver(t *testing.T) {
	for _, tc := range []struct{ name, method, anchor string }{
		{"an unnamed receiver", "func (Phase) Leaf() bool { return true }", "p.Leaf()"},
		{"a blank receiver", "func (_ Phase) Blank() bool { return true }", "p.Blank()"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("type Phase uint8", "const Done Phase = 1", tc.method,
				"func Use(p Phase) bool { return "+tc.anchor+" }")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, "not a scalar leaf")
			wantUnknown(t, call, "not a scalar leaf")
		})
	}
}

// TestMethodCallToNonLeafStaysUnknown covers the one-leaf-level boundary: Stable
// calls the leaf, so Stable's own declaration is established, but Stable is not a
// leaf, so a call of it stays unknown while the leaf call inside it stays visible.
func TestMethodCallToNonLeafStaysUnknown(t *testing.T) {
	const src = `package demo

type Phase uint8

const Done Phase = 1

func (p Phase) Finished() bool { return p == Done }

func (p Phase) Stable() bool { return p.Finished() }

func Use(p Phase) bool { return p.Stable() }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	use := onlyResultAt(t, report, src, "p.Stable()", analysis.TargetExpression, "")
	wantUnknown(t, use, "not a scalar leaf")
	if !strings.Contains(use.Reason, "this file declares it") {
		t.Errorf("reason %q does not name the callee's declaration scope", use.Reason)
	}
	inner := onlyResultAt(t, report, src, "p.Finished()", analysis.TargetExpression, "")
	if got := describeBound(inner); got != establishedBound {
		t.Errorf("the leaf call inside the non-leaf method is %s, want %s\n  reason: %s", got, establishedBound,
			inner.Reason)
	}
	if got := describeBound(declarationOf(t, report, "Use")); got != boundUnknown {
		t.Errorf("the caller is %s, want %s", got, boundUnknown)
	}
}

// TestMethodLeafShortCircuitOperands covers short-circuit operators inside a
// method leaf: && and || qualify when both sides are pure scalar operands,
// redundant parentheses and the ordinary ! are transparent, and a side the leaf
// rules refuse — a package read, an index, a division, a call — refuses the whole
// leaf. Free leaves and method leaves share one body path, so the same operators
// qualify there as well.
func TestMethodLeafShortCircuitOperands(t *testing.T) {
	t.Run("both sides scalar", func(t *testing.T) {
		const src = `package demo

type Phase uint8

const (
	Started Phase = iota
	Failed
)

func (p Phase) Bounded() bool { return p >= Started && p <= Failed }

func Use(p Phase) bool { return p.Bounded() }
`
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
		}
		call := onlyResultAt(t, report, src, "p.Bounded()", analysis.TargetExpression, "")
		if got := describeBound(call); got != establishedBound {
			t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
		}
	})
	t.Run("parentheses and negation are transparent", func(t *testing.T) {
		const src = `package demo

type Phase uint8

const (
	Started Phase = iota
	Failed
)

func (p Phase) Bounded() bool { return (p >= Started && p <= Failed) || !(p > Started && p < Failed) }

func Use(p Phase) bool { return p.Bounded() }
`
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
		}
		call := onlyResultAt(t, report, src, "p.Bounded()", analysis.TargetExpression, "")
		if got := describeBound(call); got != establishedBound {
			t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
		}
	})
	for _, tc := range []struct{ name, callee string }{
		{"a package read on one side", "var base = true\n\nfunc (p Phase) Mixed() bool { return p == Done || base }"},
		{"a division on one side", "func (p Phase) Mixed() bool { return p == Done || p/2 == 0 }"},
		{"a call on one side", "func (p Phase) Other() bool { return p == Done }\n\n" +
			"func (p Phase) Mixed() bool { return p == Done || p.Other() }"},
		{"a package read under negation", "var base = true\n\nfunc (p Phase) Mixed() bool { return !(p == Done || base) }"},
		{"an index inside a negated pair", "var xs = []Phase{Done}\n\n" +
			"func (p Phase) Mixed() bool { return !(p == Done && xs[0] == Done) }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("type Phase uint8", "const Done Phase = 1", tc.callee,
				"func Use(p Phase) bool { return p.Mixed() }")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, "p.Mixed()", analysis.TargetExpression, "")
			wantUnknown(t, call, "not a scalar leaf")
		})
	}
}

// TestMethodLeafCallRefusesUnsupportedReceivers covers the receivers the call-site
// rule refuses. A receiver that is not a plain variable or direct field path of
// exactly the declared type earns the receiver refusal; a method whose declared
// receiver the rule does not cover keeps the generic unknown for selector calls.
func TestMethodLeafCallRefusesUnsupportedReceivers(t *testing.T) {
	const leaf = `type Phase uint8

const (
	Done Phase = iota
	Failed
)

func (p Phase) Finished() bool { return p == Done || p == Failed }`
	for _, tc := range []struct {
		name, extra, caller, anchor, reason string
	}{
		{
			name:   "a call in the receiver",
			extra:  "func GetPhase() Phase { return Done }",
			caller: "func Use() bool { return GetPhase().Finished() }",
			anchor: "GetPhase().Finished()",
			reason: "the receiver",
		},
		{
			name:   "an index in the receiver",
			caller: "func Use(xs []Phase) bool { return xs[0].Finished() }",
			anchor: "xs[0].Finished()",
			reason: "the receiver",
		},
		{
			name:   "a dereference in the receiver",
			caller: "func Use(pp *Phase) bool { return (*pp).Finished() }",
			anchor: "(*pp).Finished()",
			reason: "the receiver",
		},
		{
			name:   "a pointer variable receiver",
			caller: "func Use(pp *Phase) bool { return pp.Finished() }",
			anchor: "pp.Finished()",
			reason: "the receiver",
		},
		{
			name:   "a constant receiver",
			caller: "func Use() bool { return Done.Finished() }",
			anchor: "Done.Finished()",
			reason: "the receiver",
		},
		{
			name: "a promoted method",
			extra: "type Counter uint8\n\ntype State struct{ Counter }\n\n" +
				"func (c Counter) Ready() bool { return c < 10 }",
			caller: "func Use(s State) bool { return s.Ready() }",
			anchor: "s.Ready()",
			reason: "the receiver",
		},
		{
			name:   "a pointer step in the receiver field path",
			extra:  "type Inner struct{ Code Phase }\n\ntype State struct{ In *Inner }",
			caller: "func Use(s State) bool { return s.In.Code.Finished() }",
			anchor: "s.In.Code.Finished()",
			reason: "the receiver",
		},
		{
			name:   "a promoted field in the receiver path",
			extra:  "type Inner struct{ Code Phase }\n\ntype State struct{ Inner }",
			caller: "func Use(s State) bool { return s.Code.Finished() }",
			anchor: "s.Code.Finished()",
			reason: "the receiver",
		},
		{
			name: "a struct-receiver method",
			extra: "type box struct{ value int }\n\n" +
				"func (b box) Twice(x int) int { return x + x }",
			caller: "func Use(b box, x int) int { return b.Twice(x) }",
			anchor: "b.Twice(x)",
			reason: "call through",
		},
		{
			name:   "an interface method",
			extra:  "type Readiness interface{ Ready() bool }",
			caller: "func Use(r Readiness) bool { return r.Ready() }",
			anchor: "r.Ready()",
			reason: "call through",
		},
		{
			name:   "a method expression",
			caller: "func Use(p Phase) bool { return Phase.Finished(p) }",
			anchor: "Phase.Finished(p)",
			reason: "call through",
		},
		{
			name:   "a function value",
			caller: "func Use(p Phase) bool {\n\tf := p.Finished\n\treturn f()\n}",
			anchor: "f()",
			reason: "the cost of a call belongs to its callee",
		},
		{
			name:   "a pointer-receiver method",
			extra:  "func (p *Phase) Bump() bool { return *p == Done }",
			caller: "func Use(p Phase) bool { return p.Bump() }",
			anchor: "p.Bump()",
			reason: "call through",
		},
		{
			name: "a generic type receiver",
			extra: "type Slot[T any] struct{ v T }\n\n" +
				"func (s Slot[T]) Get() int { return 1 }",
			caller: "func Use[T any](s Slot[T]) int { return s.Get() }",
			anchor: "s.Get()",
			reason: "call through",
		},
		{
			name:   "a generic method",
			extra:  "func (p Phase) Wrap[T any](v T) bool { return true }",
			caller: "func Use(p Phase) bool { return p.Wrap(1) }",
			anchor: "p.Wrap(1)",
			reason: "not a scalar leaf",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			declarations := []string{leaf}
			if tc.extra != "" {
				declarations = append(declarations, tc.extra)
			}
			declarations = append(declarations, tc.caller)
			src := decl(declarations...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, tc.reason)
			wantUnknown(t, call, tc.reason)
		})
	}
}

// TestMethodLeafCallRefusesUnsupportedArguments covers the argument rules over a
// method leaf: an actual the rules cannot cost at all refuses the call with the same
// cause it refuses a free leaf's, per argument position, and the same malformed-call
// refusals. An actual the rules can cost but cannot bound unconditionally is composed
// rather than refused, which TestMethodLeafCallComposesItsArguments covers.
func TestMethodLeafCallRefusesUnsupportedArguments(t *testing.T) {
	const defs = `type Phase uint8

const Done Phase = 1

func (p Phase) Sum(n Phase) Phase { return p + n }

func (p Phase) Sum2(a, b Phase) Phase { return p + a + b }

func Wrap(x Phase) Phase { return Shift(x) }

func Shift(x Phase) Phase { return x }

// Half holds constant work of its own but calls nothing, so neither the leaf rule nor
// the wrapper rule admits the call of it and an argument that reads it is refused with
// that cause.
func Half(x Phase) Phase { return x / 2 }

func pair() (Phase, Phase) { return 1, 1 }`
	for _, tc := range []struct {
		name, caller, anchor, reason string
		illTyped                     bool
	}{
		{
			name:   "an argument of unknown cost",
			caller: "func Use(p Phase, x Phase) Phase { return p.Sum(Half(x)) }",
			anchor: "p.Sum(Half(x))",
			reason: "has no composable bound",
		},
		{
			name:     "a missing argument",
			caller:   "func Use(p Phase) Phase { return p.Sum() }",
			anchor:   "p.Sum()",
			reason:   "wrong number of arguments",
			illTyped: true,
		},
		{
			name:     "an extra argument",
			caller:   "func Use(p Phase) Phase { return p.Sum(1, 2) }",
			anchor:   "p.Sum(1, 2)",
			reason:   "wrong number of arguments",
			illTyped: true,
		},
		{
			name:     "an argument of another type",
			caller:   `func Use(p Phase) Phase { return p.Sum("doubled") }`,
			anchor:   `p.Sum("doubled")`,
			reason:   "not a resolved fixed-width scalar",
			illTyped: true,
		},
		{
			name:   "a multi-value argument",
			caller: "func Use(p Phase) Phase { return p.Sum2(pair()) }",
			anchor: "p.Sum2(pair())",
			reason: "a multi-value argument is outside the scalar leaf rule",
		},
		{
			name:     "a spread argument",
			caller:   "func Use(p Phase, xs []Phase) Phase { return p.Sum(xs...) }",
			anchor:   "p.Sum(xs...)",
			reason:   "called with an ellipsis",
			illTyped: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(defs, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tc.illTyped {
				t.Fatalf("the file is ill typed = %v, want %v: %v", report.IllTyped, tc.illTyped,
					report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, tc.reason)
			wantUnknown(t, call, tc.reason)
		})
	}
}

// TestMethodLeafCallArgumentsCarryEstablishedCost covers the established argument
// costs over a method leaf, mirroring the free-leaf argument rule: each argument
// at the call site must independently be an established constant, and the
// argument count is fixed by the signature.
func TestMethodLeafCallArgumentsCarryEstablishedCost(t *testing.T) {
	const defs = `type Phase uint8

const Done Phase = 1

func (p Phase) Sum(n Phase) Phase { return p + n }

func (p Phase) Sum2(a, b Phase) Phase { return p + a + b }`
	for _, tc := range []struct{ caller, anchor, detail string }{
		{"func Use(p Phase, x Phase) Phase { return p.Sum(x) }", "p.Sum(x)",
			"the argument x is an established unconditional"},
		{"func Use(p Phase) Phase { return p.Sum(Done) }", "p.Sum(Done)",
			"the argument Done is an established unconditional"},
		{"func Use(p Phase) Phase { return p.Sum2(1, 2) }", "p.Sum2(1, 2)",
			"the source fixes the argument count at 2"},
	} {
		src := decl(defs, tc.caller)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
		}
		call := onlyResultAt(t, report, src, tc.anchor, analysis.TargetExpression, "")
		if got := describeBound(call); got != establishedBound {
			t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
		}
		if got := len(call.Time.Evidence); got != 4 {
			t.Errorf("the call carries %d evidence clauses, want 4: %v", got, call.Time.Evidence)
		}
		if !containsEvidence(call.Time.Evidence, tc.detail) {
			t.Errorf("the call evidence lacks %q: %v", tc.detail, call.Time.Evidence)
		}
		if got := describeBound(declarationOf(t, report, "Use")); got != establishedBound {
			t.Errorf("the caller is %s, want %s", got, establishedBound)
		}
	}
}

// TestMethodLeafCallComposesItsArguments holds a method leaf on the same footing as
// a free leaf and a wrapper for what its arguments cost.
//
// Reasoning: the callee's own work is the constant this rule proved, so the call is the
// invocation plus the straight-line sum of its arguments. An actual that grows carries
// that growth onto the call in the caller's own size, with the receiver, the invocation
// and the leaf clause still stated and the actual charged once; an actual the rules can
// cost but not bound unconditionally rides up onto the call as a precondition, which a
// clean active directory settles and a map's entry count never is; and an actual the
// rules cannot cost at all still refuses the call, with that cause.
func TestMethodLeafCallComposesItsArguments(t *testing.T) {
	const methodDecls = `type Num int

func (n Num) Id(x int) int { return x }

func (n Num) Shift(a, b Num) Num { return n + a - b }

func Grown(n Num, x []int) int { return n.Id(Sum(x)) }

func Conditional(n Num, xs []int) int { return n.Id(len(xs)) }

func Paired(n Num, xs, ys []int) Num { return n.Shift(Num(len(xs)), Num(len(ys))) }

func Counted(n Num, counts map[string]int) int { return n.Id(len(counts)) }

var next func() int

func Uncosted(n Num) int { return n.Id(next()) }`
	body := decl(compositionHelpers, methodDecls)
	report, _ := analyzeSource(t, body)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	// The growing actual carries its own size onto the call and onto the declaration
	// that holds it, and the call still states what its callee is and what its receiver
	// is.
	grown := onlyResultAt(t, report, body, "n.Id(Sum(x))", analysis.TargetExpression, "")
	wantComposition(t, "the call", grown)
	wantComposition(t, "Grown", declarationOf(t, report, "Grown"))
	for _, clause := range []string{
		"the checker resolved the callee to the method object this file declares as Num.Id",
		"the receiver n is a plain reference to a fixed-width scalar value of exactly the declared receiver type",
		"that declaration is a scalar leaf with one return",
	} {
		if !containsEvidence(grown.Time.Evidence, clause) {
			t.Errorf("the call evidence lacks %q: %v", clause, grown.Time.Evidence)
		}
	}
	if !strings.Contains(grown.Reason, "call of the scalar leaf method Num.Id") {
		t.Errorf("the call reason does not name the rule: %s", grown.Reason)
	}
	// The conditional actual keeps the precondition it carries rather than refusing the
	// call, and the evidence never claims an unconditional argument it does not hold.
	conditional := onlyResultAt(t, report, body, "n.Id(len(xs))", analysis.TargetExpression, "")
	if got := describeBound(conditional); got != conditionalBound {
		t.Errorf("the conditional call is %s, want %s\n  reason: %s", got, conditionalBound, conditional.Reason)
	}
	if !slices.Equal(conditional.Time.Assumptions, []string{lenAssumption}) {
		t.Errorf("the conditional call keeps assumptions %q, want the actual's own premise",
			conditional.Time.Assumptions)
	}
	if containsEvidence(conditional.Time.Evidence, "established unconditional") {
		t.Errorf("the call claims an unconditional argument it does not hold: %v", conditional.Time.Evidence)
	}
	// Two conditional actuals compose into one call that keeps one premise and words
	// the list the way a list it cannot bound unconditionally has to be worded.
	paired := onlyResultAt(t, report, body, "n.Shift(Num(len(xs)), Num(len(ys)))", analysis.TargetExpression, "")
	if got := describeBound(paired); got != conditionalBound {
		t.Errorf("the paired call is %s, want %s\n  reason: %s", got, conditionalBound, paired.Reason)
	}
	if !slices.Equal(paired.Time.Assumptions, []string{lenAssumption}) {
		t.Errorf("the paired call keeps assumptions %q, want one premise for both actuals",
			paired.Time.Assumptions)
	}
	if !containsEvidence(paired.Time.Evidence,
		"the source fixes the argument count at 2 and each argument is a supported Θ(1) operation, "+
			"so evaluating the list adds a constant") {
		t.Errorf("the paired call does not state its argument list truthfully: %v", paired.Time.Evidence)
	}
	// An actual the rules cannot cost still refuses the call, and the refusal is the
	// argument's.
	wantUnknown(t, onlyResultAt(t, report, body, "n.Id(next())", analysis.TargetExpression,
		"has no composable bound"), "call to next is not a supported operation")

	// A clean active directory settles the shadow premise the len actual keeps and only
	// that one, so the conditional composition becomes established there while a map's
	// entry count — a precondition no directory settles — stays standing.
	loaded := directoryLoad(t, packageInput("method.go", compositionHelpers+"\n\n"+methodDecls))
	settled := directoryReport(t, loaded, "method.go")
	if got := describeBound(declarationOf(t, settled, "Conditional")); got != establishedBound {
		t.Errorf("directory Conditional reports %s, want %s\n  reason: %s", got, establishedBound,
			declarationOf(t, settled, "Conditional").Reason)
	}
	counted := declarationOf(t, settled, "Counted")
	if got := describeBound(counted); got != conditionalBound {
		t.Errorf("directory Counted reports %s, want %s\n  reason: %s", got, conditionalBound, counted.Reason)
	}
	if !slices.Contains(counted.Time.Assumptions, directoryMapCount) {
		t.Errorf("directory Counted keeps assumptions %q, want the map's own", counted.Time.Assumptions)
	}
}

// TestMethodLeafCallsWithSameNameStayIndependent covers two independent methods
// that share a name: each call resolves to its own receiver type's method, and
// the evidence names the receiver-qualified callee the checker resolved.
func TestMethodLeafCallsWithSameNameStayIndependent(t *testing.T) {
	const src = `package demo

type Low uint8

type High uint8

func (l Low) Ready() bool { return l < 10 }

func (h High) Ready() bool { return h > 10 }

func UseLow(l Low) bool { return l.Ready() }

func UseHigh(h High) bool { return h.Ready() }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, tc := range []struct{ name, call, receiver string }{
		{"the low call", "l.Ready()", "Low.Ready"},
		{"the high call", "h.Ready()", "High.Ready"},
	} {
		result := onlyResultAt(t, report, src, tc.call, analysis.TargetExpression,
			"call of the scalar leaf method")
		if got := describeBound(result); got != establishedBound {
			t.Errorf("%s is %s, want %s\n  reason: %s", tc.name, got, establishedBound, result.Reason)
		}
		if !containsEvidence(result.Time.Evidence, "the method object this file declares as "+tc.receiver) {
			t.Errorf("%s evidence lacks the receiver-qualified callee: %v", tc.name, result.Time.Evidence)
		}
	}
}

// TestMethodLeafCallFieldReceiver covers the receiver the rule admits beyond a
// plain variable: a resolved fixed-width scalar field path rooted in a variable.
func TestMethodLeafCallFieldReceiver(t *testing.T) {
	const src = `package demo

type Phase uint8

const Done Phase = 1

type State struct{ Current Phase }

func (p Phase) Finished() bool { return p == Done }

func Use(s State) bool { return s.Current.Finished() }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	call := onlyResultAt(t, report, src, "s.Current.Finished()", analysis.TargetExpression, "")
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence, "the receiver Current is a plain reference") {
		t.Errorf("the call evidence lacks the receiver clause: %v", call.Time.Evidence)
	}
	if got := describeBound(declarationOf(t, report, "Use")); got != establishedBound {
		t.Errorf("the caller is %s, want %s", got, establishedBound)
	}
}

// TestMethodLeafCallNestedFieldReceiver covers the receiver path the rule admits
// beyond one field: a chain of direct field selections rooted in a variable. The
// intermediate fields may hold any resolved type; the final field must be a
// fixed-width scalar of exactly the declared receiver type, and reading the path
// must stay an established constant.
func TestMethodLeafCallNestedFieldReceiver(t *testing.T) {
	const src = `package demo

type Phase uint8

const Done Phase = 1

type Inner struct{ Code Phase }

type Outer struct{ In Inner }

func (p Phase) Finished() bool { return p == Done }

func Use(o Outer) bool { return o.In.Code.Finished() }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	call := onlyResultAt(t, report, src, "o.In.Code.Finished()", analysis.TargetExpression, "")
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence, "the receiver Code is a plain reference") {
		t.Errorf("the call evidence lacks the receiver clause: %v", call.Time.Evidence)
	}
	if got := describeBound(declarationOf(t, report, "Use")); got != establishedBound {
		t.Errorf("the caller is %s, want %s", got, establishedBound)
	}
}

// TestMethodLeafCallRefusesADuplicateCallee covers the ambiguous name: the source
// declares one method name twice over on one receiver type, so the checker still
// hands a usable object to the selector, but no single method stands behind the
// name. The call, the return that carries it and the caller all stay unknown,
// while the same-named method of another type keeps the bound its own healthy
// declaration earns and no leaf claim rides along with the duplicate.
//
// Reasoning: the slot index the wrapper and fmt rules share keys a slot by the
// canonical receiver type, so a value and a pointer receiver of one type claim one
// slot and an alias on either side claims the same one. Two claimants leave the
// slot empty, which is what the call-site rule reads before it bounds a call.
func TestMethodLeafCallRefusesADuplicateCallee(t *testing.T) {
	const healthy = "type T int\n\nfunc (v T) Next() T { return v + 1 }\n\n" +
		"func Use(v T) T { return v.Next() }"
	const other = "type U int\n\nfunc (u U) Next() U { return u + 1 }\n\n" +
		"func Same(u U) U { return u.Next() }"
	for _, tc := range []struct{ name, duplicate string }{
		{"a value duplicate in the same file", "func (v T) Next() T { return v }"},
		{"a pointer duplicate in the same file", "func (v *T) Next() T { for {} }"},
		{"a duplicate the pointer alias spells", "type P = *T\n\nfunc (v P) Next() T { for {} }"},
		{"a duplicate the value alias spells", "type A = T\n\nfunc (v *A) Next() T { for {} }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(healthy, tc.duplicate, other)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped {
				t.Fatal("the checker must reject the duplicate declaration")
			}
			wantUnknown(t, onlyResultAt(t, report, src, "v.Next()", analysis.TargetExpression, ""), "")
			wantUnknown(t, onlyResultAt(t, report, src, "return v.Next()", analysis.TargetStatement, ""), "")
			if got := describeBound(declarationOf(t, report, "Use")); got != boundUnknown {
				t.Errorf("func Use is %s, want %s\n  reason: %s", got, boundUnknown,
					declarationOf(t, report, "Use").Reason)
			}
			// The duplicate spoils one type only: the same-named method of another
			// type keeps its own bound and its own leaf claim.
			call := onlyResultAt(t, report, src, "u.Next()", analysis.TargetExpression,
				"call of the scalar leaf method U.Next")
			if got := describeBound(call); got != establishedBound {
				t.Errorf("the healthy call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
			}
			if got := describeBound(declarationOf(t, report, "Same")); got != establishedBound {
				t.Errorf("func Same is %s, want %s\n  reason: %s", got, establishedBound,
					declarationOf(t, report, "Same").Reason)
			}
			for _, result := range report.Results {
				if strings.Contains(result.Reason, "call of the scalar leaf method T.Next") {
					t.Errorf("the duplicate earns a leaf claim: %s", result.Reason)
				}
			}
		})
	}
}

// TestPackageMethodLeafCallRefusesADuplicateCalleeAcrossFiles covers the duplicate
// the selection holds apart from the caller: the shared slot index closes over
// every file before any proof runs, so a caller refuses a duplicate it never
// reads. The check order sorts by path, so the duplicate's file name decides which
// copy the checker resolves first. dup.go precedes use.go and the pointer duplicate
// resolves first, a refusal the receiver rule already held. zdup.go follows the
// caller's file, so the healthy value leaf resolves first and the caller's file
// stays healthy: only the duplicate refusal stands between the caller and its
// bound. With the duplicate omitted the same caller stays established, so the
// refusal belongs to the duplicate and not to anything in the caller's file.
func TestPackageMethodLeafCallRefusesADuplicateCalleeAcrossFiles(t *testing.T) {
	const caller = "func Use(v T) T { return v.Next() }"
	const first = "type T int\n\nfunc (v T) Next() T { return v + 1 }"
	const second = "func (v *T) Next() T { for {} }"
	for _, layout := range []struct {
		name          string
		selection     []source.Snapshot
		healthyCaller bool
	}{
		{"duplicate first", []source.Snapshot{
			packageInput("dup.go", second), packageInput("use.go", first+"\n\n"+caller)}, false},
		{"duplicate last", []source.Snapshot{
			packageInput("use.go", first+"\n\n"+caller), packageInput("zdup.go", second)}, true},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			checked := false
			for _, report := range packageReports(t, files, set) {
				holdsCaller := false
				for _, result := range report.Results {
					holdsCaller = holdsCaller || result.Kind == analysis.TargetFunction && result.Name == "Use"
					if strings.Contains(result.Reason, "call of the scalar leaf method T.Next") {
						t.Errorf("the caller earns a leaf claim: %s", result.Reason)
					}
				}
				if !holdsCaller {
					continue
				}
				checked = true
				if got := describeBound(declarationOf(t, report, "Use")); got != boundUnknown {
					t.Errorf("func Use is %s, want %s\n  reason: %s", got, boundUnknown,
						declarationOf(t, report, "Use").Reason)
				}
				// When the duplicate sorts after the caller's file, the healthy
				// leaf resolves first and the caller's file stays healthy, so no
				// problem in it masks the refusal.
				if layout.healthyCaller && report.IllTyped {
					t.Errorf("the caller's file is ill typed and could mask the refusal: %v",
						report.TypeErrors)
				}
			}
			if !checked {
				t.Fatal("no report holds the caller")
			}
		})
	}
	// The supported control: the same caller with the duplicate omitted keeps its
	// bound, so the refusal above belongs to the duplicate.
	t.Run("duplicate omitted", func(t *testing.T) {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput("use.go", first+"\n\n"+caller)})
		report := packageReports(t, files, set)[0]
		if got := describeBound(declarationOf(t, report, "Use")); got != establishedBound {
			t.Errorf("func Use is %s, want %s\n  reason: %s", got, establishedBound,
				declarationOf(t, report, "Use").Reason)
		}
	})
}

// TestMethodLeafCallCarriesNoStorageFact covers the separation of the two
// measures: the method-leaf rule proves time only, and no storage fact rides
// along with a method leaf or its caller.
func TestMethodLeafCallCarriesNoStorageFact(t *testing.T) {
	const src = `package demo

type Phase uint8

const Done Phase = 1

func (p Phase) Finished() bool { return p == Done }

func Ready(p Phase) bool { return p.Finished() }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, name := range []string{"Finished", "Ready"} {
		if result := declarationOf(t, report, name); result.Space != nil {
			t.Errorf("%s states a storage measure: %+v", name, result.Space)
		}
	}
}

// TestMethodLeafCallRefusesRecursion covers the cycles the leaf rule refuses: a
// method that calls itself and a mutual pair. Neither is a leaf, the prepass does
// not follow either body, and calls of both stay unknown.
func TestMethodLeafCallRefusesRecursion(t *testing.T) {
	t.Run("a method that calls itself", func(t *testing.T) {
		const src = `package demo

type Phase uint8

func (p Phase) Echo() bool { return p.Echo() }
`
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
		}
		call := onlyResultAt(t, report, src, "p.Echo()", analysis.TargetExpression, "")
		wantUnknown(t, call, "not a scalar leaf")
		if got := describeBound(declarationOf(t, report, "Echo")); got != boundUnknown {
			t.Errorf("the recursive declaration is %s, want %s", got, boundUnknown)
		}
	})
	t.Run("a mutual pair", func(t *testing.T) {
		const src = `package demo

type Phase uint8

func (p Phase) A() bool { return p.B() }

func (p Phase) B() bool { return p.A() }
`
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
		}
		for _, anchor := range []string{"p.B()", "p.A()"} {
			call := onlyResultAt(t, report, src, anchor, analysis.TargetExpression, "")
			wantUnknown(t, call, "not a scalar leaf")
		}
	})
}

// TestPackageMethodLeafCallAcrossFiles covers the method leaf across a package
// selection: one file and both two-file orders, with the package-scope evidence
// the selection earns.
func TestPackageMethodLeafCallAcrossFiles(t *testing.T) {
	const leaf = `type Phase uint8

const Done Phase = 1

func (p Phase) Finished() bool { return p == Done }`
	const use = "func Ready(p Phase) bool { return p.Finished() }"
	for _, layout := range []struct {
		name      string
		selection []source.Snapshot
	}{
		{"one file", []source.Snapshot{packageInput("only.go", leaf+"\n"+use)}},
		{"two files, leaf first", []source.Snapshot{
			packageInput("leaf.go", leaf), packageInput("caller.go", use)}},
		{"two files, caller first", []source.Snapshot{
			packageInput("caller.go", use), packageInput("leaf.go", leaf)}},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			var call analysis.Result
			found := false
			for _, report := range packageReports(t, files, set) {
				for _, result := range report.Results {
					if strings.Contains(result.Reason, "call of the scalar leaf method Phase.Finished") {
						call, found = result, true
					}
				}
			}
			if !found {
				t.Fatal("no report holds the leaf method call")
			}
			if got := describeBound(call); got != establishedBound {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
			}
			if !containsEvidence(call.Time.Evidence, "a method object the package declares as Phase.Finished") {
				t.Errorf("the call evidence lacks the package scope: %v", call.Time.Evidence)
			}
		})
	}
}

// TestPackageMethodLeafCallIsolation covers a broken sibling: the caller file
// keeps its own cleanliness, and the unproved callee keeps the package-scope
// refusal.
func TestPackageMethodLeafCallIsolation(t *testing.T) {
	const broken = `type Phase uint8

const Done Phase = 1

func (p Phase) Finished() bool { return p == wrong }`
	const use = "func Ready(p Phase) bool { return p.Finished() }"
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("leaf.go", broken), packageInput("caller.go", use),
	})
	reports := packageReports(t, files, set)
	leaf, caller := reports[0], reports[1]
	if !leaf.IllTyped {
		t.Error("the broken sibling is reported well typed")
	}
	if caller.IllTyped {
		t.Errorf("the caller file is ill typed: %v", caller.TypeErrors)
	}
	call := onlyResultAt(t, caller, "package p\n"+use+"\n", "p.Finished()", analysis.TargetExpression, "")
	wantUnknown(t, call, "the package declares it")
	if !strings.Contains(call.Reason, "not a scalar leaf") {
		t.Errorf("reason %q does not refuse the callee", call.Reason)
	}
}
