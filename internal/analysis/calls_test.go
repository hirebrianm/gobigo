package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The expectations below are reasoned by hand from the cost model documented on the
// analysis package. A call is cost only through a scalar leaf this same file
// declares, so the negative fixtures carry as much weight as the positive ones: a
// rule that widened to any same-file call would still pass the positive cases.

// leafPair is the assignment's example, with the caller declared before the leaf.
const leafPair = `package demo

func Next(x int) int { return Twice(x) + 1 }

func Twice(x int) int { return x + x }
`

// TestScalarLeafCallPropagatesConstantTime covers the propagation itself and that
// declaration order changes nothing.
//
// Reasoning: Twice takes one int and returns one int from a single straight-line
// addition, so its own inclusive cost is an established Θ(1). The call of it is
// therefore one constant operand, the enclosing addition is one constant operation,
// and Next is an established Θ(1) with no assumption, because a function name cannot
// be shadowed by a sibling file the way a predeclared name can.
//
// The second fixture differs only in which declaration comes first. It must produce
// the same seven results as the first, in the other source order, which is also what
// shows the prepass introduces no result of its own and duplicates none.
func TestScalarLeafCallPropagatesConstantTime(t *testing.T) {
	callerFirst := []want{
		{kind: analysis.TargetFunction, name: "Next", anchor: "func Next", bound: establishedBound,
			certainty: analysis.CertaintyEstablished, reason: "supported constant-time operations"},
		{kind: analysis.TargetStatement, anchor: "return Twice(x) + 1", bound: establishedBound,
			certainty: analysis.CertaintyEstablished, reason: "return"},
		{kind: analysis.TargetExpression, anchor: "Twice(x) + 1", bound: establishedBound,
			certainty: analysis.CertaintyEstablished, reason: "arithmetic"},
		{kind: analysis.TargetExpression, anchor: "Twice(x)", bound: establishedBound,
			certainty: analysis.CertaintyEstablished, reason: "call of the scalar leaf Twice"},
		{kind: analysis.TargetFunction, name: "Twice", anchor: "func Twice", bound: establishedBound,
			certainty: analysis.CertaintyEstablished, reason: "supported constant-time operations"},
		{kind: analysis.TargetStatement, anchor: "return x + x", bound: establishedBound,
			certainty: analysis.CertaintyEstablished, reason: "return"},
		{kind: analysis.TargetExpression, anchor: "x + x", bound: establishedBound,
			certainty: analysis.CertaintyEstablished, reason: "arithmetic"},
	}
	const leafFirstSrc = `package demo

func Twice(x int) int { return x + x }

func Next(x int) int { return Twice(x) + 1 }
`
	report, _ := analyzeSource(t, leafPair)
	checkResults(t, report, leafPair, callerFirst)

	// The two reports come out in their own source order, so they are compared as
	// sets. Same seven results, same bounds, same reasons, and nothing extra.
	reversed, _ := analyzeSource(t, leafFirstSrc)
	got, want := signatures(reversed), signatures(report)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("declaring the leaf first changed the results.\ngot  %v\nwant %v", got, want)
	}
}

// signatures renders a report as one entry per result, so two reports can be
// compared without restating every position.
func signatures(report analysis.Report) []string {
	out := make([]string, 0, len(report.Results))
	for _, result := range report.Results {
		out = append(out, result.Kind.String()+" "+result.Name+" "+describeBound(result)+" "+result.Reason)
	}
	return out
}

// TestScalarLeafCallEvidenceNamesTheCallee covers what one supported call states.
//
// Reasoning: a bound is only as good as the facts behind it, so the call must name
// the callee the checker resolved, say what makes that declaration a leaf, and say
// what the argument contributed. Naming the source text instead of the object would
// let a shadowed name read as the declaration it is not.
func TestScalarLeafCallEvidenceNamesTheCallee(t *testing.T) {
	report, _ := analyzeSource(t, leafPair)
	call := leafCallResult(t, report)
	for _, want := range []string{
		"the checker resolved the callee to the function object this file declares as Twice",
		"that declaration is a scalar leaf",
		"no call, index, dereference, division, shift or external read",
		"the argument x is an established unconditional Θ(1) operation with real evidence",
	} {
		if !containsEvidence(call.Time.Evidence, want) {
			t.Errorf("the call evidence lacks %q:\n%v", want, call.Time.Evidence)
		}
	}
	if got := len(call.Time.Evidence); got != 3 {
		t.Errorf("the call carries %d evidence clauses, want 3: %v", got, call.Time.Evidence)
	}
	if got := len(call.Time.Assumptions); got != 0 {
		t.Errorf("the call lists %d assumptions, want none: %v", got, call.Time.Assumptions)
	}
}

// TestScalarLeafCallMatchesObjectIdentity covers the callees that share a name with
// a leaf without being one.
//
// Reasoning: the rule matches the checker's function object, never the text. A local
// variable, a parameter and a method each spell a call the same way, and each
// resolves to something other than the package-level declaration, so each stays
// unknown with the reason that belongs to it.
func TestScalarLeafCallMatchesObjectIdentity(t *testing.T) {
	for _, test := range []struct {
		name string
		src  string
		call string
		want string
	}{
		{
			name: "a local variable of the leaf's name",
			src: `package demo

func Twice(x int) int { return x + x }

func ViaVariable(x int) int {
	Twice := func(y int) int { return y }
	return Twice(x)
}
`,
			call: "Twice(x)",
			want: "the cost of a call belongs to its callee",
		},
		{
			name: "a parameter of the leaf's name",
			src: `package demo

func Twice(x int) int { return x + x }

func ViaParameter(Twice func(int) int, x int) int { return Twice(x) }
`,
			call: "Twice(x)",
			want: "the cost of a call belongs to its callee",
		},
		{
			name: "a method",
			src: `package demo

type box struct{ value int }

func (b box) Twice(x int) int { return x + x }

func ViaMethod(b box, x int) int { return b.Twice(x) }
`,
			call: "b.Twice(x)",
			want: "call through",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			report, _ := analyzeSource(t, test.src)
			result := onlyResultAt(t, report, test.src, test.call, analysis.TargetExpression, "")
			if result.Time.Supported() {
				t.Errorf("the call is %s, want unknown\n  reason: %s", describeBound(result), result.Reason)
			}
			if !strings.Contains(result.Reason, test.want) {
				t.Errorf("reason %q does not contain %q", result.Reason, test.want)
			}
		})
	}
}

// TestScalarLeafCallRefusesUnsupportedCallee covers the declarations that are
// neither leaves, wrappers, transforms nor table reads.
//
// Reasoning: each fixture swaps one clause of the leaf definition and keeps the call
// well typed, so the only thing that can refuse it is the callee test itself. A
// callee the rules cannot bound as an established unconditional constant is refused
// even when it is constant of its own, and a body that calls anything is refused here
// too only where the wrapper rule does not admit that call: a body of one admitted call
// composes, which is TestWrapperCallComposesTheCalleeBound and
// TestWrapperBodyComposesEveryCallItMakes, and a body that calls itself has no first
// wrapper to settle.
func TestScalarLeafCallRefusesUnsupportedCallee(t *testing.T) {
	const shape = "package demo\n\n%s\n\nfunc Use(x int) int { return Twice(x) }\n"
	for _, test := range []struct {
		name   string
		callee string
	}{
		{"the body divides", "func Twice(x int) int { return x / 2 }"},
		{"the body shifts", "func Twice(x int) int { return x << 1 }"},
		{"the body calls itself", "func Twice(x int) int { return Twice(x) }"},
		{"the body reads a package-level variable", "var base = 1\n\nfunc Twice(x int) int { return base + x }"},
		{"another return follows", "func Twice(x int) int { return x + x; return x }"},
		{"the body holds two statements", "func Twice(x int) int { doubled := x + x\n\treturn doubled }"},
		{"a non-scalar second parameter", "func Twice(x int, y string) int { return x }"},
		{"the callee takes an unnamed parameter", "func Twice(int) int { return 0 }"},
		{"the callee takes an interface", "func Twice(x any) int { return 0 }"},
		{"the callee takes a blank parameter", "func Twice(_ int) int { return 0 }"},
		{"the callee names its result", "func Twice(x int) (doubled int) { return x }"},
		{"the callee is variadic", "func Twice(x int, rest ...int) int { return x }"},
		{"the callee is generic", "func Twice[T any](x T) T { return x }"},
	} {
		t.Run(test.name, func(t *testing.T) {
			src := strings.Replace(shape, "%s", test.callee, 1)
			report, _ := analyzeSource(t, src)
			result := onlyResultAt(t, report, src, "Twice(x)", analysis.TargetExpression, "")
			if result.Time.Supported() {
				t.Errorf("the call is %s, want unknown\n  reason: %s", describeBound(result), result.Reason)
			}
			if !strings.Contains(result.Reason, "not a scalar leaf") {
				t.Errorf("reason %q does not say the callee is not a scalar leaf", result.Reason)
			}
			if got := len(result.Reason); got > 220 {
				t.Errorf("the reason is %d bytes, want it bounded", got)
			}
		})
	}
}

// All of these helpers have constant time in isolation. Only the helpers whose own
// cost the call rules compose propagate it to the caller, even when short-circuiting
// would skip the unsupported operand.
func TestScalarLeafShortCircuitOperands(t *testing.T) {
	const caller = "func use(c rune) bool { return control(c) }"
	// A hidden constant-time call is one the wrapper rule composes, so the four
	// fixtures that held only such a call now propagate. The three that stay unknown
	// keep the refusal they state: the callee is not a scalar leaf, and no operand of
	// its body is ever reached. `self` is what the callee's own body earns, which is
	// not always what its caller may charge.
	for _, tc := range []struct{ name, callee, want, self string }{
		{"nested short circuits",
			"func control(r rune) bool { return r < 32 || (r >= 127 && r <= 159) }",
			establishedBound, establishedBound},
		{"negation and parentheses",
			"func control(r rune) bool { return !(r < 32) && (r == 10 || r == 13) }",
			establishedBound, establishedBound},
		{"a hidden call on one side",
			"func hidden(r rune) bool { return true }\n\nfunc control(r rune) bool { return r < 32 || hidden(r) }",
			establishedBound, establishedBound},
		{"a mutable package read",
			"var base = true\n\nfunc control(r rune) bool { return r < 32 || base }",
			boundUnknown, establishedBound},
		{"a division on one side",
			"func control(r rune) bool { return r < 32 || r/2 == 0 }",
			boundUnknown, establishedBound},
		{"a shift on one side",
			"func control(r rune) bool { return r < 32 || r<<1 > 0 }",
			boundUnknown, establishedBound},
		{"a refused side a short circuit skips",
			"func hidden(r rune) bool { return r/2 > 0 }\n\nfunc control(r rune) bool { return false && hidden(r) }",
			boundUnknown, boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.callee, caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, "control(c)", analysis.TargetExpression, "")
			if got := describeBound(call); got != tc.want {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, tc.want, call.Reason)
			}
			if tc.want == boundUnknown && !strings.Contains(call.Reason, "not a scalar leaf") {
				t.Errorf("reason %q does not refuse the callee", call.Reason)
			}
			if got := describeBound(declarationOf(t, report, "use")); got != tc.want {
				t.Errorf("the caller declaration is %s, want %s", got, tc.want)
			}
			// The callee's own declaration is classified from its body directly, so it
			// states what its own body earns even where the stricter callee test keeps
			// the call of it unknown. A body that calls a scalar leaf is a wrapper, and
			// that declaration is an established Θ(1) too.
			if got := describeBound(declarationOf(t, report, "control")); got != tc.self {
				t.Errorf("the callee declaration is %s, want %s", got, tc.self)
			}
		})
	}
	const leaf = "func control(r rune) bool { return r < 32 || (r >= 127 && r <= 159) }"
	for _, layout := range []struct {
		name      string
		selection []source.Snapshot
	}{
		{"two files, leaf first", []source.Snapshot{
			packageInput("leaf.go", leaf), packageInput("caller.go", caller)}},
		{"two files, caller first", []source.Snapshot{
			packageInput("caller.go", caller), packageInput("leaf.go", leaf)}},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			var call analysis.Result
			found := false
			for _, report := range packageReports(t, files, set) {
				for _, result := range report.Results {
					if result.Kind == analysis.TargetExpression &&
						strings.Contains(result.Reason, "call of the scalar leaf control") {
						call, found = result, true
					}
				}
			}
			if !found {
				t.Fatal("no report holds the leaf call")
			}
			if got := describeBound(call); got != establishedBound {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
			}
			if !containsEvidence(call.Time.Evidence, "a function object the package declares as control") {
				t.Errorf("the call evidence lacks the package scope: %v", call.Time.Evidence)
			}
		})
	}
}

// TestScalarLeafCallRefusesUnsupportedArgument covers the operand the call may not
// carry and the one it composes.
//
// Reasoning: a call costs what its argument costs plus a constant, so an argument
// the rules cannot cost at all makes the whole invocation something other than a
// supported constant, and the refusal names that operand rather than repeating it.
// An argument the rules can cost but not bound unconditionally is not that operand:
// the call evaluates it like any other argument, composes its conditional constant
// and keeps the precondition it carries, and the operand keeps its own result beside
// the call, which the second case shows. A refusal the combination states over the
// whole argument list rather than over one argument is a different statement again,
// which TestConstantCalleeCallRefusesACombination covers.
func TestScalarLeafCallRefusesUnsupportedArgument(t *testing.T) {
	t.Run("an unknown argument", func(t *testing.T) {
		const src = `package demo

func Twice(x int) int { return x + x }

// Wrapper holds constant work of its own, but it calls nothing, so neither the leaf
// rule nor the wrapper rule admits the call of it and the argument of the call below
// carries that refusal. A wrapper the chain proved would compose here instead;
// TestWrapperCallComposesTheCalleeBound covers that case.
func Wrapper(x int) int { return x / 2 }

func Use(x int) int { return Twice(Wrapper(x)) }
`
		report, _ := analyzeSource(t, src)
		call := onlyResultAt(t, report, src, "Twice(Wrapper(x))", analysis.TargetExpression, "")
		if call.Time.Supported() {
			t.Errorf("the call is %s, want unknown\n  reason: %s", describeBound(call), call.Reason)
		}
		if !strings.Contains(call.Reason, "cannot be classified because its argument has no composable bound") {
			t.Errorf("reason %q does not state why the argument refused the sum", call.Reason)
		}
		if !strings.Contains(call.Reason, "not a scalar leaf") {
			t.Errorf("reason %q does not carry the operand's own cause", call.Reason)
		}
	})

	t.Run("a conditional argument", func(t *testing.T) {
		const src = `package demo

func Twice(x int) int { return x + x }

func Use(xs []int) int { return Twice(len(xs)) }
`
		report, _ := analyzeSource(t, src)
		call := onlyResultAt(t, report, src, "Twice(len(xs))", analysis.TargetExpression, "")
		if got := describeBound(call); got != conditionalBound {
			t.Errorf("the call is %s, want %s\n  reason: %s", got, conditionalBound, call.Reason)
		}
		if !slices.Equal(call.Time.Assumptions, []string{lenAssumption}) {
			t.Errorf("the call assumptions are %q, want the operand's own premise", call.Time.Assumptions)
		}
		operand := onlyResultAt(t, report, src, "len(xs)", analysis.TargetExpression, "")
		if got := describeBound(operand); got != conditionalBound {
			t.Errorf("the operand is %s, want %s", got, conditionalBound)
		}
	})
}

// TestConstantCalleeCallRefusesACombination keeps the refusal of one call of a
// constant callee honest about where the combination failed.
//
// Reasoning: the straight-line sum can refuse a call over the argument list and not
// over any single argument — three arguments growing in three input sizes, or a growing
// argument inside an operation that may not run to completion. Naming an argument and
// asking for an established constant of it in that case blames an argument the call
// could have carried, as a literal zero would, so the refusal states the combination
// failure and names nobody. An argument the sum did fail on is still named, and named
// as the one it is, which the third case shows against a conditional argument and a
// constant ahead of it.
//
// Two arguments over two sizes compose, since a bound carries two independent lengths,
// so the size refusal now needs a third distinct size and the first case states the sum
// the two sizes add up to. The near miss beside it is a third scan of a third parameter,
// which no two-size bound can absorb.
func TestConstantCalleeCallRefusesACombination(t *testing.T) {
	const src = `package demo

func Three(a int, b int, c int) int { return a + b + c }

func Sum(xs []int) int { total := 0; for _, v := range xs { total += v }; return total }

var next func() int

func TwoSizes(x []int, y []int) int { return Three(0, Sum(x), Sum(y)) }

func ThreeScans(x []int, y []int, z []int) int { return Three(Sum(x), Sum(y), Sum(z)) }

func MayNotFinish(x []int, d int) int { return Three(0, 1/d, Sum(x)) }

func Refused(x []int) int { return Three(len(x), 0, next()) }
`
	report, _ := analyzeSource(t, src)
	for _, tc := range []struct{ name, call, bound, want, cause, notWant string }{
		{"two input sizes", "Three(0, Sum(x), Sum(y))", "Θ(1 + n + m)", "", "", "argument "},
		{"three input sizes", "Three(Sum(x), Sum(y), Sum(z))", "",
			"its arguments do not add up to one bound the rules state",
			"the parts of the operation grow in more than one input size", "argument "},
		{"an operation that may not finish", "Three(0, 1/d, Sum(x))", "",
			"its arguments do not add up to one bound the rules state",
			"the operation may not run to completion", "argument "},
		{"an argument the sum failed on", "Three(len(x), 0, next())", "",
			"argument 3 has no composable bound",
			"call to next is not a supported operation", "argument 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := onlyResultAt(t, report, src, tc.call, analysis.TargetExpression, "")
			if tc.bound != "" {
				if got := describeBound(call); got != tc.bound+"/established" {
					t.Errorf("the call is %s, want %s\n  reason: %s", describeBound(call), tc.bound, call.Reason)
				}
				if call.Time.Growth != analysis.GrowthSequentialRanges {
					t.Errorf("the call growth = %v, want %v", call.Time.Growth, analysis.GrowthSequentialRanges)
				}
				if strings.Contains(call.Reason, tc.notWant) {
					t.Errorf("reason %q names an argument it should not", call.Reason)
				}
				return
			}
			if call.Time.Supported() {
				t.Errorf("the call is %s, want unknown\n  reason: %s", describeBound(call), call.Reason)
			}
			if !strings.Contains(call.Reason, tc.want) {
				t.Errorf("reason %q does not carry %q", call.Reason, tc.want)
			}
			if !strings.Contains(call.Reason, tc.cause) {
				t.Errorf("reason %q does not carry the underlying cause %q", call.Reason, tc.cause)
			}
			if strings.Contains(call.Reason, tc.notWant) {
				t.Errorf("reason %q names an argument it should not", call.Reason)
			}
		})
	}
}

// TestScalarLeafCallComposesAConditionalArgument keeps a direct call of a scalar
// leaf on the same footing as a call of a wrapper over one for an argument the
// rules can cost but not bound unconditionally.
//
// Reasoning: the call evaluates every argument exactly once, so a conditional
// argument is composed like any other and the call keeps the precondition it
// carries, whether the callee is a scalar leaf or a wrapper. An isolated file
// states the shadow premise len keeps, and the call, the return and the declaration
// of the composition each stay conditional on it; a partial package keeps the
// premise it cannot settle in the package wording; and a clean active directory
// settles that premise and only that one, so the direct and the nested composition
// become established there while a map's entry count — an assumption no directory
// can settle — keeps the two-argument call conditional however clean it is. A call
// whose actual the rules cannot cost at all still refuses, the refusal is the
// argument's, and a declaration beside the composition keeps the bound its own body
// earns.
func TestScalarLeafCallComposesAConditionalArgument(t *testing.T) {
	const body = `
func Leaf(i int) int { return i + 1 }

func Bump(i int) int { return Leaf(i) }

func Size(xs []int) int { return len(xs) }

func Direct(xs []int) int { return Leaf(Size(xs)) }

func Nested(xs []int) int { return Leaf(Bump(Size(xs))) }

func Plus(x int, y int) int { return x + y }

func Pair(xs []int, counts map[string]int) int { return Plus(len(xs), len(counts)) }

func Healthy(x int) int { return x + 1 }
`
	isolatedSrc := "package demo\n" + body
	isolated, _ := analyzeSource(t, isolatedSrc)
	// The call and the return of the direct composition each keep the operand's own
	// premise, and so does the declaration.
	for _, want := range []struct {
		anchor string
		kind   analysis.TargetKind
	}{
		{"Leaf(Size(xs))", analysis.TargetExpression},
		{"return Leaf(Size(xs))", analysis.TargetStatement},
	} {
		result := onlyResultAt(t, isolated, isolatedSrc, want.anchor, want.kind, "")
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("isolated %s: %s, want %s\n  reason: %s", want.anchor, got, conditionalBound, result.Reason)
		}
		if !slices.Equal(result.Time.Assumptions, []string{lenAssumption}) {
			t.Errorf("isolated %s: assumptions %q, want the operand's own premise", want.anchor,
				result.Time.Assumptions)
		}
	}
	if got := describeBound(declarationOf(t, isolated, "Direct")); got != conditionalBound {
		t.Errorf("isolated Direct: %s, want %s", got, conditionalBound)
	}
	// The nested composition, a leaf over a wrapper over the conditional Size, keeps
	// the same premise one hop further out.
	nested := declarationOf(t, isolated, "Nested")
	if describeBound(nested) != conditionalBound ||
		!slices.Equal(nested.Time.Assumptions, []string{lenAssumption}) {
		t.Errorf("isolated Nested: %s, assumptions %q", describeBound(nested), nested.Time.Assumptions)
	}
	// Two conditional arguments compose into one call carrying both premises, the
	// len one stated the way a mixed list states it.
	pair := declarationOf(t, isolated, "Pair")
	if describeBound(pair) != conditionalBound ||
		!slices.Equal(pair.Time.Assumptions, []string{lenNamedAssumption, mapEntryCount}) {
		t.Errorf("isolated Pair: %s, assumptions %q", describeBound(pair), pair.Time.Assumptions)
	}
	// A declaration beside the composition keeps the bound its own body earns.
	if got := describeBound(declarationOf(t, isolated, "Healthy")); got != establishedBound {
		t.Errorf("isolated Healthy: %s, want %s", got, establishedBound)
	}

	// A partial selection keeps the premise it cannot settle: read as one package,
	// the shadow premise is restated the way a package restates it, and the composed
	// call keeps it rather than dropping it.
	files, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("composed.go", body)})
	for _, report := range packageReports(t, files, set) {
		result := declarationOf(t, report, "Direct")
		if describeBound(result) != conditionalBound ||
			!slices.Equal(result.Time.Assumptions, []string{packageLenShadow}) {
			t.Errorf("partial package Direct: %s, assumptions %q", describeBound(result), result.Time.Assumptions)
		}
	}

	// A clean active directory settles the shadow premise and only that one: the
	// direct and nested compositions become established, and the map's entry count
	// stays standing because no directory can settle it.
	loaded := directoryLoad(t, packageInput("composed.go", body))
	report := directoryReport(t, loaded, "composed.go")
	for _, name := range []string{"Leaf", "Bump", "Size", "Direct", "Nested", "Plus", "Healthy"} {
		result := declarationOf(t, report, name)
		if describeBound(result) != establishedBound || len(result.Time.Assumptions) != 0 {
			t.Errorf("directory %s: %s, assumptions %q", name, describeBound(result), result.Time.Assumptions)
		}
	}
	pair = declarationOf(t, report, "Pair")
	if describeBound(pair) != conditionalBound ||
		!slices.Contains(pair.Time.Assumptions, directoryMapCount) {
		t.Errorf("directory Pair: %s, assumptions %q", describeBound(pair), pair.Time.Assumptions)
	}

	// Composing a conditional argument is not composing an uncosted one: an actual
	// the rules cannot cost at all still refuses the call, and the refusal is the
	// argument's.
	const uncosted = `package demo

func Leaf(i int) int { return i + 1 }

var next func() int

func Use() int { return Leaf(next()) }
`
	uncostedReport, _ := analyzeSource(t, uncosted)
	wantUnknown(t, declarationOf(t, uncostedReport, "Use"), "call to next is not a supported operation")

	// The argument clause of a composed call never claims an unconditional argument
	// it does not hold.
	call := onlyResultAt(t, isolated, isolatedSrc, "Leaf(Size(xs))", analysis.TargetExpression, "")
	if !containsEvidence(call.Time.Evidence,
		"the argument the call to Size is a supported Θ(1) operation, so evaluating it adds a constant") {
		t.Errorf("the call evidence states the argument's cost untruthfully: %v", call.Time.Evidence)
	}
	if containsEvidence(call.Time.Evidence, unconditionalArgumentEvidence) {
		t.Errorf("the call claims an unconditional argument it does not hold: %v", call.Time.Evidence)
	}
}

// A built-in call the rules do not model has no callee body, so the refusal must not
// name a callee this analysis declined to read. What is missing is a time bound for
// this use, and the claim covers only the binding the checker resolved here.
//
// The four fixtures vary one premise at a time. The first three keep the built-in
// spelling and swap one built-in name for another; the fourth shadows the same
// spelling with an ordinary parameter, which must keep the generic unread-callee
// reason because a shadowed name has a callee after all. The healthy neighbour shows
// the modeled len dispatch is untouched.
func TestUnmodeledBuiltinCallRefusesWithoutACallee(t *testing.T) {
	const missingBound = "no time bound is established here for the built-in "
	// A built-in has no body to read, so nothing here may imply it does.
	const noCallee = "the cost of a call belongs to its callee"

	for _, test := range []struct{ name, call string }{
		{"make", "make(map[int]int)"},
		{"new", "new(int)"},
		{"append", "append(xs, x)"},
	} {
		t.Run(test.name, func(t *testing.T) {
			src := "package demo\n\nfunc Use(xs []int, x int) { _ = " + test.call + " }\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped || len(report.TypeErrors) != 0 {
				t.Fatalf("the fixture does not type check: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, test.call, analysis.TargetExpression, "")
			wantUnknown(t, call, missingBound+test.name+" as resolved in the checked source")
			if strings.Contains(call.Reason, noCallee) {
				t.Errorf("reason %q names a callee the built-in does not have", call.Reason)
			}
		})
	}

	// The same spelling bound to an ordinary parameter is not a built-in, so it keeps
	// the refusal that names a callee.
	t.Run("shadowed by a parameter", func(t *testing.T) {
		src := "package demo\n\nfunc Use(make func(int) int) int { return make(1) }\n"
		report, _ := analyzeSource(t, src)
		call := onlyResultAt(t, report, src, "make(1)", analysis.TargetExpression, "")
		wantUnknown(t, call, "call to make is not a supported operation; the cost of a call belongs to "+
			"its callee, which this analysis does not read")
		if strings.Contains(call.Reason, missingBound) {
			t.Errorf("reason %q claims a built-in the parameter does not denote", call.Reason)
		}
	})

	// The modeled built-ins keep their own dispatch: len of a slice stays a
	// conditional constant read and never reaches the fallback.
	t.Run("healthy modeled neighbor", func(t *testing.T) {
		src := "package demo\n\nfunc Use(xs []int) int { return len(xs) }\n"
		report, _ := analyzeSource(t, src)
		read := onlyResultAt(t, report, src, "len(xs)", analysis.TargetExpression, "")
		if describeBound(read) != conditionalBound {
			t.Errorf("len(xs) is %s, want the conditional descriptor read", describeBound(read))
		}
		if strings.Contains(read.Reason, missingBound) {
			t.Errorf("reason %q reached the unmodeled built-in fallback", read.Reason)
		}
	})
}

// An arity error and an incompatible scalar each invalidate the call.
func TestLeafCallRequiresMatchingArgument(t *testing.T) {
	for _, test := range []struct{ call, reason string }{
		{"Twice(x, x)", "wrong number of arguments"},
		{"Twice(x)", "the call is inside a subtree the type checker reported a problem for"},
	} {
		src := "package demo\nfunc Twice(x int) int {return x+x}\nfunc Use(x uint) int {return " + test.call + "}"
		report, _ := analyzeSource(t, src)
		result := onlyResultAt(t, report, src, test.call, analysis.TargetExpression, "")
		if !report.IllTyped || result.Time.Supported() || !strings.Contains(result.Reason, test.reason) {
			t.Errorf("%s should fail with %q, got %q", test.call, test.reason, result.Reason)
		}
	}
}

// TestScalarLeafCallRefusesAMalformedCall covers a call the checker cannot type.
//
// Reasoning: spreading a slice into a one-parameter function is malformed, so the
// checker reports a problem at the call and the invocation is refused at that site
// rather than costed from a shape the file does not really have.
func TestScalarLeafCallRefusesAMalformedCall(t *testing.T) {
	const src = `package demo

func Twice(x int) int { return x + x }

func Use(xs []int) int { return Twice(xs...) }
`
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Error("the fixture is reported well typed, want ill typed")
	}
	result := onlyResultAt(t, report, src, "Twice(xs...)", analysis.TargetExpression, "")
	if result.Time.Supported() || !strings.Contains(result.Reason, "called with an ellipsis") {
		t.Errorf("the call is %s, want unknown\n  reason: %s", describeBound(result), result.Reason)
	}
}

// TestScalarLeafCallRefusesAnArgumentOfAnotherType covers an argument the checker
// will not accept at that parameter.
//
// Reasoning: the rule reads the argument's resolved type before it reads its cost,
// so an argument that is not a fixed-width scalar is refused as one, whether the
// type is another scalar-adjacent kind the parameter does not take or is a name the
// file never declares. Both fixtures are ill typed, and neither call is cost.
func TestScalarLeafCallRefusesAnArgumentOfAnotherType(t *testing.T) {
	const shape = "package demo\n\nfunc Twice(x int) int { return x + x }\n\nfunc Use(x int) int { return %s }\n"
	for _, test := range []struct{ name, call string }{
		{"an argument of a type the parameter does not take", `Twice("doubled")`},
		{"an argument the file never declares", `Twice(missing)`},
	} {
		t.Run(test.name, func(t *testing.T) {
			src := strings.Replace(shape, "%s", test.call, 1)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped {
				t.Error("the fixture is reported well typed, want ill typed")
			}
			call := onlyResultAt(t, report, src, test.call, analysis.TargetExpression, "")
			if call.Time.Supported() {
				t.Errorf("the call is %s, want unknown\n  reason: %s", describeBound(call), call.Reason)
			}
			if !strings.Contains(call.Reason, "not a resolved fixed-width scalar") {
				t.Errorf("reason %q does not refuse the argument's type", call.Reason)
			}
		})
	}
}

// TestScalarLeafCallRefusesADuplicatedDeclaration covers a leaf name declared twice.
//
// Reasoning: a redeclaration is a problem the checker reports, so no declaration of
// the name is a leaf and the call cannot be cost from a shape the file does not
// really have. The report is ill typed, and the call says its callee is not a scalar
// leaf, which is the one refusal both declarations share.
func TestScalarLeafCallRefusesADuplicatedDeclaration(t *testing.T) {
	const src = `package demo

func Twice(x int) int { return x + x }

func Twice(x int) int { return x + x }

func Use(x int) int { return Twice(x) }
`
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Error("the fixture is reported well typed, want ill typed")
	}
	call := onlyResultAt(t, report, src, "Twice(x)", analysis.TargetExpression, "")
	if call.Time.Supported() {
		t.Errorf("the call is %s, want unknown\n  reason: %s", describeBound(call), call.Reason)
	}
	if !strings.Contains(call.Reason, "not a scalar leaf") {
		t.Errorf("reason %q does not refuse either declaration as a leaf", call.Reason)
	}
}

// TestScalarLeafCallKeepsKnownChildInUnknownParent covers the child that survives a
// parent the rules cannot cost.
//
// Reasoning: Wrapper holds constant work of its own but calls nothing, so neither the
// leaf rule nor the wrapper rule admits the call of it and that call stays unknown.
// The argument of that call is a call of the leaf, which is cost on its own, and it
// must stay visible beside the unknown whole rather than disappearing with it.
//
// User is declared first so the anchor for the nested call resolves to that call,
// because a lookup finds an anchor's first occurrence in the source.
func TestScalarLeafCallKeepsKnownChildInUnknownParent(t *testing.T) {
	const src = `package demo

func User(x int) int { return Wrapper(Twice(x)) }

func Wrapper(x int) int { return x / 2 }

func Twice(x int) int { return x + x }
`
	report, _ := analyzeSource(t, src)
	parent := onlyResultAt(t, report, src, "Wrapper(Twice(x))", analysis.TargetExpression, "")
	if parent.Time.Supported() {
		t.Errorf("the call of the wrapper is %s, want unknown\n  reason: %s",
			describeBound(parent), parent.Reason)
	}
	argument := onlyResultAt(t, report, src, "Twice(x)", analysis.TargetExpression, "")
	if got := describeBound(argument); got != establishedBound {
		t.Errorf("the argument is %s, want %s", got, establishedBound)
	}
}

// TestScalarLeafCallKeepsKnownOperandBesideUnknown covers an operation whose parts
// disagree.
//
// Reasoning: an addition is a constant only when every part of it is, so one
// established operand beside one unknown operand makes the whole unsupported and
// names the unknown one. Neither part is rewritten by the other, and the unknown
// operand is never summed into a constant to rescue the whole.
func TestScalarLeafCallKeepsKnownOperandBesideUnknown(t *testing.T) {
	const src = `package demo

func Use(x int) int { return Twice(x) + Wrapper(x) }

func Wrapper(x int) int { return x / 2 }

func Twice(x int) int { return x + x }
`
	report, _ := analyzeSource(t, src)
	// The sum begins at its left operand, which is the column of the leaf call, so
	// the two are told apart by the reason each one carries.
	sum := onlyResultAt(t, report, src, "Twice(x)", analysis.TargetExpression, "binary operation")
	if sum.Time.Supported() {
		t.Errorf("the sum is %s, want unknown\n  reason: %s", describeBound(sum), sum.Reason)
	}
	known := onlyResultAt(t, report, src, "Twice(x)", analysis.TargetExpression, "call of the scalar leaf")
	if got := describeBound(known); got != establishedBound {
		t.Errorf("the known operand is %s, want %s", got, establishedBound)
	}
	unknownOperand := onlyResultAt(t, report, src, "Wrapper(x)", analysis.TargetExpression, "")
	if unknownOperand.Time.Supported() {
		t.Errorf("the unknown operand is %s, want unknown\n  reason: %s",
			describeBound(unknownOperand), unknownOperand.Reason)
	}
}

// TestScalarLeafCallChainComposesThroughTheWrapper covers a chain of callers in a
// row, and a leaf call written as a whole statement.
//
// Reasoning: Wrap calls the leaf, so the call of it is cost and Wrap is an
// established Θ(1) of its own. Wrap is not a leaf, but its body is the straight-line
// work over one admitted callee that the wrapper rule composes, so the call of it in
// Top composes the same bound and Top is established too.
//
// Use writes the leaf call as a whole statement, where the statement and the
// expression it holds begin at the same column. Both results are checked there, and
// each lookup names the kind of node it wants, which is what tells the two apart.
func TestScalarLeafCallChainComposesThroughTheWrapper(t *testing.T) {
	const src = `package demo

func Use(x int) int {
	Twice(x)
	return x
}

func Top(x int) int { return Wrap(x) }

func Wrap(x int) int { return Twice(x) }

func Twice(x int) int { return x + x }
`
	report, _ := analyzeSource(t, src)
	for _, test := range []struct {
		name   string
		anchor string
		bound  string
	}{
		{"the leaf", "func Twice", establishedBound},
		{"the wrapper that calls the leaf", "func Wrap", establishedBound},
		{"the caller of the wrapper", "func Top", establishedBound},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := onlyResultAt(t, report, src, test.anchor, analysis.TargetFunction, "")
			if got := describeBound(result); got != test.bound {
				t.Errorf("%s is %s, want %s\n  reason: %s", test.name, got, test.bound, result.Reason)
			}
		})
	}
	call := onlyResultAt(t, report, src, "Wrap(x)", analysis.TargetExpression, "")
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the call of the wrapper is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence, "that declaration is a free-function wrapper") {
		t.Errorf("the call evidence lacks the wrapper clause: %v", call.Time.Evidence)
	}
	for _, kind := range []analysis.TargetKind{analysis.TargetStatement, analysis.TargetExpression} {
		result := onlyResultAt(t, report, src, "Twice(x)", kind, "")
		if got := describeBound(result); got != establishedBound {
			t.Errorf("the leaf call as a %v is %s, want %s\n  reason: %s", kind, got, establishedBound, result.Reason)
		}
	}
}

// TestScalarLeafCallerCarriesNoStorage covers the separation of the two measures.
//
// Reasoning: time and logical storage are proved independently, and this rule proves
// nothing about storage. The caller's returned expression holds a call, which the
// storage allowlist refuses, so it states no measure at all, while the leaf keeps
// the two measures its own scalar shape earns.
func TestScalarLeafCallerCarriesNoStorage(t *testing.T) {
	report, _ := analyzeSource(t, leafPair)
	for _, test := range []struct {
		name   string
		anchor string
		stated bool
	}{
		{"the caller", "func Next", false},
		{"the leaf", "func Twice", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := onlyResultAt(t, report, leafPair, test.anchor, analysis.TargetFunction, "")
			if (result.Space != nil) != test.stated {
				t.Errorf("%s states a storage measure = %v, want %v", test.name, result.Space != nil, test.stated)
			}
		})
	}
}

// leafCallResult returns the one result in the report that is a supported leaf call.
func leafCallResult(t *testing.T, report analysis.Report) analysis.Result {
	t.Helper()
	var found []analysis.Result
	for _, result := range report.Results {
		if strings.Contains(result.Reason, "call of the scalar leaf") {
			found = append(found, result)
		}
	}
	if len(found) != 1 {
		t.Fatalf("found %d leaf call results, want 1", len(found))
	}
	return found[0]
}

// onlyResultAt returns the one result whose target begins where the anchor begins,
// is of one kind, and whose reason contains want, which may be empty to leave the
// reason out of the match.
//
// A position alone does not name a node. A binary operation begins at its left
// operand, so a call on the left of one shares a start column with the whole, and a
// statement holding a single expression shares one with it. The kind separates those
// pairs and the reason separates what is left.
func onlyResultAt(t *testing.T, report analysis.Report, src, anchor string, kind analysis.TargetKind,
	want string,
) analysis.Result {
	t.Helper()
	line, column := positionOf(t, src, anchor)
	var found []analysis.Result
	for _, result := range report.Results {
		if result.Kind != kind || !strings.Contains(result.Reason, want) {
			continue
		}
		if start := result.Target.Range.Start; start.Line == line && start.Column == column {
			found = append(found, result)
		}
	}
	if len(found) != 1 {
		t.Fatalf("anchor %q of kind %v and reason %q matches %d results, want 1", anchor, kind, want, len(found))
	}
	return found[0]
}

// containsEvidence reports whether one evidence clause is present.
func containsEvidence(evidence []string, want string) bool {
	for _, clause := range evidence {
		if strings.Contains(clause, want) {
			return true
		}
	}
	return false
}

func TestFixedScalarArguments(t *testing.T) {
	const defs = `func Zero() int {return 0}
func Add(x,y int) int {return x+y}
func Pick(x int,y float64,z bool) int {return x}
func Blank(x int,_ int)int{return x}
func Box(x int,v any)int{return x}
func Pair()(int,int){return 1,2}
func Wrapper(n int)int{return Add(n,1)}
var next func() int`
	for _, tc := range []struct {
		call, want, detail string
		wrapper            bool
	}{
		{"Zero()", establishedBound, "no arguments", false},
		{"Add(x, x+1)", establishedBound, "2", false},
		{"Pick(x, 1.0, ok)", establishedBound, "3", false},
		{"Add(Zero(), Add(x,1))", establishedBound, "2", false},
		{"Add(next(), x)", boundUnknown, "argument 1", false},
		{"Add(x, next())", boundUnknown, "argument 2", false},
		{"Add(x, len(xs))", conditionalBound, "call of the scalar leaf Add", false},
		// A conditional argument composes, so the refusal below names the argument
		// the sum actually failed on rather than the one before it.
		{"Add(len(xs), next())", boundUnknown, "argument 2", false},
		{"Pick(x, 1.0, next()>0)", boundUnknown, "argument 3", false},
		{"Add(Pair())", boundUnknown, "multi-value", false},
		{"Blank(x,x)", boundUnknown, "not a scalar leaf", false},
		{"Box(x,x)", boundUnknown, "not a scalar leaf", false},
		// Wrapper calls Add, so it composes as a free-function wrapper: the argument
		// evidence is the leaf-shaped clause it always was, and the call carries the
		// wrapper's own declaration clause ahead of it.
		{"Wrapper(x)", establishedBound, "the argument x", true},
	} {
		t.Run(tc.call, func(t *testing.T) {
			src := decl("func Use(x int,xs []int,ok bool)int{return "+tc.call+"}", defs)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			call := onlyResultAt(t, report, src, tc.call, analysis.TargetExpression, "")
			if got := describeBound(call); got != tc.want {
				t.Errorf("call = %s, want %s (%s)", got, tc.want, call.Reason)
			}
			if got := describeBound(declarationOf(t, report, "Use")); got != tc.want {
				t.Errorf("function = %s, want %s", got, tc.want)
			}
			if tc.want == establishedBound {
				if len(call.Time.Evidence) != 3 || !strings.Contains(call.Time.Evidence[2], tc.detail) {
					t.Errorf("missing argument evidence: %v", call.Time.Evidence)
				}
			} else if !strings.Contains(call.Reason, tc.detail) {
				t.Errorf("missing %q in %q", tc.detail, call.Reason)
			}
			if tc.wrapper && !containsEvidence(call.Time.Evidence, "that declaration is a free-function wrapper") {
				t.Errorf("the composed call lacks the wrapper clause: %v", call.Time.Evidence)
			}
		})
	}
}

func TestScalarArgumentPosition(t *testing.T) {
	for _, tc := range []struct{ call, reason string }{
		{"Add(x)", "wrong number of arguments"},
		{"Add(s,x)", "argument 1"},
		{"Add(x,s)", "argument 2"},
		{"Add(x,b)", "type checker"},
	} {
		src := decl("func Add(i,j int) int{return i+j}", "func Use(x int,s string,b bool)int{return "+tc.call+"}")
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("expected a type error for %s", tc.call)
		}
		wantUnknown(t, onlyResultAt(t, report, src, tc.call, analysis.TargetExpression, ""), tc.reason)
	}
}

func TestScalarConstantOperands(t *testing.T) {
	for _, tc := range []struct{ name, definitions, call, want string }{
		{"literal truth", "func Ready()bool{return true}", "Ready()", establishedBound},
		{"literal falsehood", "func Ready()bool{return false}", "Ready()", establishedBound},
		{"named cutoff", "const limit=10; func Ready(n int)bool{return n<limit}", "Ready(x)", establishedBound},
		{"named type", "type Scale int; const small Scale=2; func Ready(n Scale)bool{return n<small}", "Ready(1)", establishedBound},
		{"constant formula", "const K=2*3;func Ready(n int)bool{return (n+K)<10}", "Ready(x)", establishedBound},
		{"variable cutoff", "var limit=10;func Ready(n int)bool{return n<limit}", "Ready(x)", boundUnknown},
		{"shadowed truth", "var true bool;func Ready()bool{return true}", "Ready()", boundUnknown},
		{"unsafe quotient", "const K=2;func Ready(n int)bool{return n/K<10}", "Ready(x)", boundUnknown},
		{"unsafe shift", "const K=2;func Ready(n int)bool{return n<<K<10}", "Ready(x)", boundUnknown},
		{"text constant", "const s=\"ok\";func Ready()bool{return s==s}", "Ready()", boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("func Caller(x int)bool{return "+tc.call+"}", tc.definitions)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("type errors: %v", report.TypeErrors)
			}
			fn := declarationOf(t, report, "Caller")
			if got := describeBound(fn); got != tc.want {
				t.Errorf("got %s, want %s: %s", got, tc.want, fn.Reason)
			}
		})
	}
}

func TestScalarConstantRange(t *testing.T) {
	for _, tc := range []struct {
		binding string
		known   bool
	}{{"const", true}, {"var", false}} {
		src := decl(tc.binding+" scale = 2", "func Sum(a []int)int{total:=0;for _,v:=range a {total+=v*scale};return total}")
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("type errors: %v", report.TypeErrors)
		}
		r := declarationOf(t, report, "Sum")
		if r.Time.Supported() != tc.known || tc.known && (r.Time.Growth != analysis.GrowthLinear || r.Time.Certainty != analysis.CertaintyEstablished) {
			t.Errorf("%s binding: %v", tc.binding, r)
		}
	}
}

func TestScalarConstantEvidence(t *testing.T) {
	src := decl("import ext \"example.org/limits\"", "const bound int = ext.Size", "func Limit()int{return bound}", "func Use()int{return Limit()}")
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Use")); got != boundUnknown {
		t.Fatalf("a call depending on an unresolved value has bound %s", got)
	}
	sibling := withSibling(t, "package demo\nfunc Limit()int{return Other}\nfunc Use()int{return Limit()}")
	if got := describeBound(declarationOf(t, sibling, "Use")); got != establishedBound {
		t.Fatalf("call with resolved sibling constant has bound %s", got)
	}
}
