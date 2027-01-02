package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The expectations below are reasoned by hand from the cost model on the analysis
// package. A call inherits the bound of a proved unsigned word transform and of no
// other non-leaf callee, so the negative fixtures carry as much weight as the
// positive ones: a rule that charged any same-scope call would still pass the
// positive cases.

// wordSource holds the measured shape of the gap this rule closes, spelled the way
// the pinned sample spells it: one package-level mask, one local constant, a store
// into the declaration's own parameter and a final return. Fold is the transform
// ReverseBytes is, Reverse is the transform that returns one call of it, and Top
// calls Reverse. No name in it is special.
func wordSource() string {
	return decl(
		"const mask = 0x0000ffff0000ffff",
		"func Fold(x uint32) uint32 {\n\tconst m = 1<<32 - 1\n"+
			"\tx = x>>8&(mask&m) | x&(mask&m)<<8\n\treturn x>>16 | x<<16\n}",
		"func Reverse(x uint32) uint32 {\n\tconst m = 1<<32 - 1\n"+
			"\tx = x>>1&(mask&m) | x&(mask&m)<<1\n\treturn Fold(x)\n}",
		"func Top(x uint32) uint32 { return Reverse(x) }",
	)
}

// TestWordTransformCallCarriesTheCalleeBound covers the chain itself.
//
// Reasoning: Fold takes one unsigned integer by value and returns one of the same
// type from a local constant, one store into its own parameter and one return, every
// operation of which the rules already cost, so one invocation of it is an
// established Θ(1). Reverse performs the same straight-line work and returns one call
// of Fold, so its own invocation is that constant plus a constant. Top adds no shape
// of its own. Each declaration keeps the bound its own rules give it: the new rule
// speaks for callers only.
func TestWordTransformCallCarriesTheCalleeBound(t *testing.T) {
	src := wordSource()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, name := range []string{"Fold", "Reverse", "Top"} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != establishedBound {
			t.Errorf("%s is %s, want %s\n  reason: %s", name, got, establishedBound, result.Reason)
		}
	}
	// Every call of a proved transform carries the same evidence: the object the
	// checker resolved, what the callee's declaration is, and what the argument
	// contributed. Nothing here names a package or a standard library, and no clause
	// claims the callee is a leaf.
	for _, anchor := range []string{"Fold(x)", "Reverse(x)"} {
		call := onlyResultAt(t, report, src, anchor, analysis.TargetExpression, "")
		if got := describeBound(call); got != establishedBound {
			t.Errorf("the call of %s is %s, want %s\n  reason: %s", anchor, got, establishedBound, call.Reason)
		}
		if !strings.Contains(call.Reason, "call of the unsigned word transform") {
			t.Errorf("the call of %s does not name the rule: %s", anchor, call.Reason)
		}
		if strings.Contains(call.Reason, "leaf") {
			t.Errorf("the call of %s claims a leaf it is not: %s", anchor, call.Reason)
		}
		if len(call.Time.Evidence) != 3 {
			t.Errorf("the call of %s carries %d evidence clauses, want 3: %v",
				anchor, len(call.Time.Evidence), call.Time.Evidence)
		}
		if len(call.Time.Assumptions) != 0 {
			t.Errorf("the call of %s lists assumptions: %v", anchor, call.Time.Assumptions)
		}
	}
	for _, want := range []string{
		"the checker resolved the callee to the function object this file declares as Fold",
		"that declaration is an unsigned word transform",
		"the argument x is an established unconditional Θ(1) operation with real evidence",
	} {
		if !containsEvidence(onlyResultAt(t, report, src, "Fold(x)", analysis.TargetExpression, "").
			Time.Evidence, want) {
			t.Errorf("the call evidence lacks %q", want)
		}
	}
}

// TestWordTransformCallCostsEachCallSeparately covers a caller that invokes one
// transform twice.
//
// Reasoning: two calls in one expression are two invocations, and each is cost from
// its own call site. Both call results are established, each carries the evidence of
// its own argument, and the sum of the two is still one constant.
func TestWordTransformCallCostsEachCallSeparately(t *testing.T) {
	src := decl(
		"func Fold(x uint32) uint32 { x = x>>1 | x<<1\n\treturn x }",
		"func Both(x uint32) uint32 { return Fold(x) + Fold(x>>1) }",
	)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Both")); got != establishedBound {
		t.Errorf("Both is %s, want %s\n  reason: %s", got, establishedBound, declarationOf(t, report, "Both").Reason)
	}
	// The rules name a compound argument by the operation it performs, so the two
	// call sites state two different facts about the argument each one passes.
	for _, test := range []struct{ anchor, argument string }{
		{"Fold(x)", "the argument x is an established"},
		{"Fold(x>>1)", "the argument the binary operation >> is an established"},
	} {
		call := onlyResultAt(t, report, src, test.anchor, analysis.TargetExpression, "unsigned word transform")
		if got := describeBound(call); got != establishedBound {
			t.Errorf("the call of %s is %s, want %s", test.anchor, got, establishedBound)
		}
		if !containsEvidence(call.Time.Evidence, test.argument) {
			t.Errorf("the call of %s does not state the cost of its own argument: %v", test.anchor, call.Time.Evidence)
		}
	}
}

// TestWordTransformCallRefusesAnUnprovedCallee covers the declarations the rule will
// not certify.
//
// Reasoning: each fixture keeps the call well typed and changes one fact the proof
// rests on, so the only thing that can refuse it is the transform gate. The two cycle
// fixtures store into their own parameter, so the shape qualifies and the refusal can
// only be the chain reaching a declaration it is already proving. A store that leaves
// the declaration's own parameter, a shift count the source does not state as a
// constant, a signed parameter, a local type declaration, a fresh local and a method
// each fail one gate of their own. A conversion inside the body is no longer a refusal
// here: the body now composes through the wrapper route, which
// TestConversionInsideBodyComposesViaWrapperOnly holds in place.
func TestWordTransformCallRefusesAnUnprovedCallee(t *testing.T) {
	for _, test := range []struct {
		name string
		src  string
		call string
	}{
		{
			name: "a chain that reaches itself",
			src: decl("func Fold(x uint32) uint32 { x = x ^ 1\n\treturn Fold(x) }",
				"func Use(x uint32) uint32 { return Fold(x) }"),
			call: "Fold(x)",
		},
		{
			name: "a cycle through another transform",
			src: decl("func Fold(x uint32) uint32 { x = x ^ 1\n\treturn Partner(x) }",
				"func Partner(x uint32) uint32 { x = x >> 1\n\treturn Fold(x) }",
				"func Use(x uint32) uint32 { return Fold(x) }"),
			call: "Fold(x)",
		},
		{
			name: "a store to package-level storage",
			src: decl("var shared uint32",
				"func Fold(x uint32) uint32 { shared = x\n\treturn x }",
				"func Use(x uint32) uint32 { return Fold(x) }"),
			call: "Fold(x)",
		},
		{
			name: "a shift whose count is not a constant",
			src: decl("var step = 2",
				"func Fold(x uint32) uint32 { x = x >> step\n\treturn x }",
				"func Use(x uint32) uint32 { return Fold(x) }"),
			call: "Fold(x)",
		},
		{
			name: "a signed parameter",
			src: decl("func Fold(x int32) int32 { x = x >> 1\n\treturn x }",
				"func Use(x int32) int32 { return Fold(x) }"),
			call: "Fold(x)",
		},
		// A guarded Fold is no longer a refusal: the established constant callee route
		// charges a call of a guarded declaration whose bound the ordinary rules proved,
		// and TestConstantCalleeChargesGuardedCalleeControls holds this source as the
		// positive control it now is.
		{
			// A local type declaration executes no work either, but the rule states its
			// bound for local constants alone, so the shape does not qualify.
			name: "a local type declaration",
			src: decl("func Fold(x uint32) uint32 { type alias = uint32\n\tx = x >> 1\n\treturn x }",
				"func Use(x uint32) uint32 { return Fold(x) }"),
			call: "Fold(x)",
		},
		{
			name: "a fresh local",
			src: decl("func Fold(x uint32) uint32 { var y uint32 = x\n\tx = y >> 1\n\treturn x }",
				"func Use(x uint32) uint32 { return Fold(x) }"),
			call: "Fold(x)",
		},
		{
			name: "a method, which keeps the method rule",
			src: decl("type width uint32",
				"func (w width) Fold(x width) width { w = w >> 1\n\treturn w }",
				"func Use(w width) width { return w.Fold(w) }"),
			call: "w.Fold(w)",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			report, _ := analyzeSource(t, test.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			wantUnknown(t, onlyResultAt(t, report, test.src, test.call, analysis.TargetExpression, ""),
				"not a scalar leaf")
		})
	}
}

// TestConversionInsideBodyComposesViaWrapperOnly keeps the input the transform gate
// refuses as a transform — `x = uint32(x>>1)` is not word work — in place now that the
// completion premise reads constant shift counts. The body is straight-line work over
// one checked conversion into the declaration's own parameter, so the wrapper route is
// what answers the call. The wrapper reason is sensitive to exactly that:
// classifyLeafCall in calls.go settles the transform chain first and reaches the
// wrapper route only in the absence of a transform proof, so a call stating the
// wrapper clause is one the transform gate never admitted, and the assertion below
// that no transform clause rides the call cannot pass on an admitted transform. The
// conversion's own type-shadow premise rides onto the call: the isolated file keeps
// it conditional on that premise, and the checked directory settles it.
func TestConversionInsideBodyComposesViaWrapperOnly(t *testing.T) {
	const fold = "func Fold(x uint32) uint32 { x = uint32(x>>1)\n\treturn x }"
	const use = "func Use(x uint32) uint32 { return Fold(x) }"
	src := decl(fold, use)
	isolated, _ := analyzeSource(t, src)
	if isolated.IllTyped {
		t.Fatalf("invalid fixture: %v", isolated.TypeErrors)
	}
	call := onlyResultAt(t, isolated, src, "Fold(x)", analysis.TargetExpression, "free-function wrapper")
	if got := describeBound(call); got != conditionalBound {
		t.Errorf("the isolated call is %s, want %s\n  reason: %s", got, conditionalBound, call.Reason)
	}
	if !slices.Equal(call.Time.Assumptions, []string{uint32Shadow}) {
		t.Errorf("the call keeps assumptions %q, want the conversion's own premise", call.Time.Assumptions)
	}
	if strings.Contains(call.Reason, "unsigned word transform") {
		t.Errorf("the call states a transform route the transform gate refuses: %s", call.Reason)
	}
	// Fold is no transform: its own declaration keeps the bound the ordinary rules
	// earn for it, conditional on the conversion's premise in this isolated file.
	if got := describeBound(declarationOf(t, isolated, "Fold")); got != conditionalBound {
		t.Errorf("Fold is %s, want %s\n  reason: %s", got, conditionalBound,
			declarationOf(t, isolated, "Fold").Reason)
	}
	// The checked directory settles the shadow premise and only that, so the call and
	// its caller are established there.
	pins := packageInput("fold.go", fold+"\n\n"+use)
	loaded := directoryLoad(t, pins)
	settled := directoryReport(t, loaded, "fold.go")
	if settled.IllTyped {
		t.Fatalf("invalid fixture: %v", settled.TypeErrors)
	}
	settledCall := onlyResultAt(t, settled, string(pins.Data), "Fold(x)", analysis.TargetExpression,
		"free-function wrapper")
	if got := describeBound(settledCall); got != establishedBound {
		t.Errorf("the settled call is %s, want %s\n  reason: %s", got, establishedBound, settledCall.Reason)
	}
	if got := describeBound(declarationOf(t, settled, "Use")); got != establishedBound {
		t.Errorf("the settled caller is %s, want %s\n  reason: %s", got, establishedBound,
			declarationOf(t, settled, "Use").Reason)
	}
}

// TestWordTransformCallKeepsTheArgumentGate covers the call sites the one gate every
// supported call shares decides, on a callee the chain did prove.
//
// Reasoning: proving the callee says nothing about the arguments. The arity is this
// rule's own gate and a wrong count is still refused. What an argument costs is the
// shared composition's question, so an actual the rules cannot cost at all still
// refuses the call with that cause, while one they can cost but cannot bound
// unconditionally rides up onto the call as a precondition instead: the call and the
// declaration holding it then state every assumption the actual carries beside the
// ones the callee's own bound carries, an intact active directory settles the shadow
// ones and only those, and a map's entry count stays standing however clean the set
// is. The transform keeps its own bound either way.
func TestWordTransformCallKeepsTheArgumentGate(t *testing.T) {
	const fold = "func Fold(x uint32) uint32 { x = x >> 1 | x << 1\n\treturn x }"
	for _, test := range []struct{ name, call, want string }{
		{"the wrong number of arguments", "Fold(x, 1)", "wrong number of arguments"},
	} {
		t.Run(test.name, func(t *testing.T) {
			src := decl(fold, "var cells []uint32",
				"func Use(x uint32) uint32 { return "+test.call+" }")
			report, _ := analyzeSource(t, src)
			wantUnknown(t, onlyResultAt(t, report, src, test.call, analysis.TargetExpression, ""), test.want)
			if got := describeBound(declarationOf(t, report, "Fold")); got != establishedBound {
				t.Errorf("the transform is %s, want %s", got, establishedBound)
			}
		})
	}

	const callers = `var cells []uint32

func Folded(cells []uint32) uint32 { return Fold(uint32(len(cells))) }

func Counted(counts map[string]int) uint32 { return Fold(uint32(len(counts))) }

var next func() uint32

func Uncosted() uint32 { return Fold(next()) }`
	src := decl(fold, callers)
	isolated, _ := analyzeSource(t, src)
	// The conditional actual composes, so the call keeps the precondition its own
	// conversion carries and the evidence never claims an argument it cannot bound.
	call := onlyResultAt(t, isolated, src, "Fold(uint32(len(cells)))", analysis.TargetExpression, "")
	if got := describeBound(call); got != conditionalBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, conditionalBound, call.Reason)
	}
	if !slices.Equal(call.Time.Assumptions, []string{lenAssumption, uint32Shadow}) {
		t.Errorf("the call keeps assumptions %q, want the actual's own premise", call.Time.Assumptions)
	}
	if !containsEvidence(call.Time.Evidence,
		"the argument the call to uint32 is a supported Θ(1) operation, so evaluating it adds a constant") {
		t.Errorf("the call does not state its argument's cost truthfully: %v", call.Time.Evidence)
	}
	if got := describeBound(declarationOf(t, isolated, "Folded")); got != conditionalBound {
		t.Errorf("Folded is %s, want %s\n  reason: %s", got, conditionalBound,
			declarationOf(t, isolated, "Folded").Reason)
	}
	// An actual the rules cannot cost still refuses the call, and the refusal is the
	// argument's.
	wantUnknown(t, declarationOf(t, isolated, "Uncosted"), "call to next is not a supported operation")

	// A clean active directory settles the shadow premises and only those, so the
	// composition becomes established while the map's entry count stays standing.
	loaded := directoryLoad(t, packageInput("transform.go", fold+"\n\n"+callers))
	settled := directoryReport(t, loaded, "transform.go")
	if got := describeBound(declarationOf(t, settled, "Folded")); got != establishedBound {
		t.Errorf("directory Folded reports %s, want %s\n  reason: %s", got, establishedBound,
			declarationOf(t, settled, "Folded").Reason)
	}
	counted := declarationOf(t, settled, "Counted")
	if got := describeBound(counted); got != conditionalBound {
		t.Errorf("directory Counted reports %s, want %s\n  reason: %s", got, conditionalBound, counted.Reason)
	}
	if !slices.Contains(counted.Time.Assumptions, directoryMapCount) {
		t.Errorf("directory Counted keeps assumptions %q, want the map's own", counted.Time.Assumptions)
	}
}

// uint32Shadow is the precondition the conversion of one length states beside it.
const uint32Shadow = "no unchecked source shadows the predeclared type uint32"

// TestWordTransformNestedArgumentsStayWordWork covers the arguments of one
// transform call held inside another transform's body.
//
// Reasoning: the callee gate says nothing about what the call passes. The rule
// admits a nested transform call only over word work: the declaration's own
// parameter, a checked integer constant, a bitwise operation, a shift by a
// constant count, arithmetic between constants, or one more proved transform call
// whose arguments are word work too. A read of storage the declaration does not
// hold, a division, a variable shift count and arithmetic on the parameter are
// none of those, so the enclosing declaration is not proved and its caller stays
// unknown with it, even though the ordinary rules still cost the statements it
// holds. A constant the checker rejected is refused at the call site as well, so
// there the statement itself stays unknown. The positive arms hold the same shape
// over arguments the rule does admit, and every arm keeps Fold's own bound.
func TestWordTransformNestedArgumentsStayWordWork(t *testing.T) {
	const fold = "func Fold(x uint32) uint32 { x = x >> 1 | x << 1\n\treturn x }"
	// The fixture states one constant the checker accepted and one pair the
	// checker rejected, so every arm reads the same declaration and only the
	// argument decides the verdict.
	const head = "var g uint32\n\nconst mask = 1\n\nconst mask = 2\n\nconst good = 0x00ff"
	for _, test := range []struct {
		name     string
		argument string
		// established is the bound Use carries; Mid's is midEstablished.
		established    bool
		midEstablished bool
	}{
		{"a read of storage the declaration does not hold", "g", false, true},
		{"a division", "x / g", false, true},
		{"a shift by a variable count", "x << g", false, true},
		{"arithmetic on the parameter", "x + 1", false, true},
		{"a constant the checker rejected", "x ^ mask", false, false},
		{"the declaration's own parameter", "x", true, true},
		{"a shift by a constant count", "x >> 1", true, true},
		{"a bitwise operation over the parameter", "x ^ 3", true, true},
		{"a checked constant", "good", true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			src := decl(head, fold,
				"func Mid(x uint32) uint32 { x = x ^ 1\n\treturn Fold("+test.argument+") }",
				"func Use(x uint32) uint32 { return Mid(x) }")
			report, _ := analyzeSource(t, src)
			if got := describeBound(declarationOf(t, report, "Fold")); got != establishedBound {
				t.Errorf("Fold is %s, want %s", got, establishedBound)
			}
			mid := declarationOf(t, report, "Mid")
			if test.midEstablished {
				if got := describeBound(mid); got != establishedBound {
					t.Errorf("Mid is %s, want %s\n  reason: %s", got, establishedBound, mid.Reason)
				}
			} else {
				wantUnknown(t, mid, "rests on a name the type checker rejected")
			}
			use := declarationOf(t, report, "Use")
			if test.established {
				if got := describeBound(use); got != establishedBound {
					t.Errorf("Use is %s, want %s\n  reason: %s", got, establishedBound, use.Reason)
				}
				return
			}
			wantUnknown(t, use, "not a scalar leaf")
		})
	}
}

// TestWordTransformCallRefusesBrokenActuals covers the actuals of a transform
// call that rest on a name the checker rejected.
//
// Reasoning: go/types still holds a usable object and value for a name the
// source declares twice, so the recovered type and value alone cannot show the
// declaration was sound. The broken-name and broken-constant indexes reach
// those names, and a transform call reads them before it states a bound: an
// actual whose type is a rejected alias or named type, and an actual that is a
// rejected constant, each refuse the call at its own call site. A sound alias,
// a valid constant and a diagnostic the indexes do not reach keep the call,
// because the refusal is the index's alone and not a blanket package refusal.
func TestWordTransformCallRefusesBrokenActuals(t *testing.T) {
	const mid = "func Mid(x uint32) uint32 { x = x ^ 1\n\treturn x }"
	for _, test := range []struct {
		name        string
		src         string
		call        string
		established bool
	}{
		{
			name: "an actual typed by a rejected alias",
			src: decl("type Word = uint32", "type Word = uint64", mid,
				"func Use(x Word) uint32 { return Mid(x) }"),
			call: "Mid(x)",
		},
		{
			name: "a compound actual typed by a rejected alias",
			src: decl("type Word = uint32", "type Word = uint64", mid,
				"func Use(x Word) uint32 { return Mid(x ^ 1) }"),
			call: "Mid(x ^ 1)",
		},
		{
			name: "a rejected constant",
			src: decl("const mask = 1", "const mask = 2", mid,
				"func Use(x uint32) uint32 { return Mid(mask) }"),
			call: "Mid(mask)",
		},
		{
			name: "a compound actual over a rejected constant",
			src: decl("const mask = 1", "const mask = 2", mid,
				"func Use(x uint32) uint32 { return Mid(x ^ mask) }"),
			call: "Mid(x ^ mask)",
		},
		{
			name: "a sound alias keeps the call",
			src: decl("type Word = uint32", mid,
				"func Use(x Word) uint32 { return Mid(x) }"),
			call:        "Mid(x)",
			established: true,
		},
		{
			name: "a valid constant keeps the call",
			src: decl("const mask = 2", mid,
				"func Use(x uint32) uint32 { return Mid(mask) }"),
			call:        "Mid(mask)",
			established: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			report, _ := analyzeSource(t, test.src)
			call := onlyResultAt(t, report, test.src, test.call, analysis.TargetExpression, "")
			if got := describeBound(declarationOf(t, report, "Mid")); got != establishedBound {
				t.Errorf("Mid is %s, want %s", got, establishedBound)
			}
			if test.established {
				if got := describeBound(call); got != establishedBound {
					t.Errorf("the call of %s is %s, want %s\n  reason: %s", test.call, got, establishedBound, call.Reason)
				}
				return
			}
			wantUnknown(t, call, "rests on a name the type checker rejected")
			wantUnknown(t, declarationOf(t, report, "Use"), "rests on a name the type checker rejected")
		})
	}
}

// TestWordTransformChainCrossesFiles covers a chain whose two halves live in
// different files of one selection, in both orders.
//
// Reasoning: one chain is shared by the selection and every file registers its
// candidates before any of them is proved, so neither the file order nor the
// declaration order decides a verdict. The report of the caller's file still names
// the callee as a function object the package declares.
func TestWordTransformChainCrossesFiles(t *testing.T) {
	const fold = "const mask = 0x00ff\n\nfunc Fold(x uint32) uint32 {\n\tconst m = 1<<8 - 1\n" +
		"\tx = x>>4&(mask&m) | x&(mask&m)<<4\n\treturn x>>2 | x<<2\n}\n"
	const caller = "func Top(x uint32) uint32 { return Fold(x) }\n"
	for _, layout := range []struct {
		name      string
		selection []source.Snapshot
	}{
		{"transform first", []source.Snapshot{packageInput("fold.go", fold), packageInput("top.go", caller)}},
		{"caller first", []source.Snapshot{packageInput("top.go", caller), packageInput("fold.go", fold)}},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			var top analysis.Result
			var call analysis.Result
			found := false
			for _, report := range packageReports(t, files, set) {
				for _, result := range report.Results {
					if result.Kind == analysis.TargetFunction && result.Name == "Top" {
						top = result
					}
					if result.Kind == analysis.TargetExpression &&
						strings.Contains(result.Reason, "call of the unsigned word transform Fold") {
						call, found = result, true
					}
				}
			}
			if !found {
				t.Fatal("no report holds the transform call")
			}
			if got := describeBound(top); got != establishedBound {
				t.Errorf("Top is %s, want %s\n  reason: %s", got, establishedBound, top.Reason)
			}
			if !containsEvidence(call.Time.Evidence, "a function object the package declares as Fold") {
				t.Errorf("the call evidence lacks the package scope: %v", call.Time.Evidence)
			}
		})
	}
}
