package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// A proved range body may hold direct calls of established constant callees — several of
// them, independent or nested — and only there. The route adds no proof of its own: it
// reads the two facts a call states no cost for, that the callee's own body runs to its
// end and that every store it makes lands in storage that declaration owns, beside the
// callee's bound, the ordinary typed cost of the call and the operand checks the body
// already applies to every other actual.
//
// The controls below hold the acceptance caller, what the loop and its body state, the
// refusals a callee that may trap or write elsewhere earns, and the boundary: a call
// earns nothing outside the direct body of a proved range loop, and it earns nothing in
// the mixed pair, which holds its own straight-line body requirement.

const (
	// rangeCalleeSum is the acceptance caller: one range body whose only work charges
	// each element through a guarded callee.
	rangeCalleeSum = `func SumPicks(xs []int) int {
	total := 0
	for _, v := range xs {
		total += Choose(v)
	}
	return total
}`

	// rangeCalleeNeighbor is the healthy guarded neighbour the caller's file keeps beside
	// it, which holds no call and states no assumption, so it proves in isolation too.
	rangeCalleeNeighbor = "func Neighbor(x int) int {\n\tif x < 0 {\n\t\treturn 0\n\t}\n\treturn x + 1\n}"
)

// rangeCalleeGuardedCall is the clause the loop states when its body holds a call, and
// rangeCalleeBodyCount and rangeCalleeEmpty the clauses that name the count the call
// enters with. The record the route keeps is presence and never a count of calls.
const (
	rangeCalleeGuardedCall = "every direct call this body holds is of an established constant callee"
	rangeCalleeBodyCount   = "enters its body exactly n times per entry into it"
	rangeCalleeEmpty       = "zero times over a nil or empty slice"
)

// TestRangeCalleeEstablishesTheWholeTraversal holds the acceptance caller: a range body
// that charges each element through a guarded callee proves the loop, the exact body count
// and the whole declaration, and states the clause naming both the callee's cost and the
// two facts the loop reads beside it.
func TestRangeCalleeEstablishesTheWholeTraversal(t *testing.T) {
	src := decl(constantCalleeChoose, rangeCalleeSum, rangeCalleeNeighbor)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "SumPicks")
	if got := describeBound(declaration); got != linearBound {
		t.Errorf("SumPicks reports %s, want %s\n  reason: %s", got, linearBound, declaration.Reason)
	}
	if declaration.Time.Dimension != constantCalleeSize {
		t.Errorf("SumPicks states %+v, want %+v", declaration.Time.Dimension, constantCalleeSize)
	}
	if len(declaration.Time.Assumptions) != 0 {
		t.Errorf("SumPicks keeps assumptions: %v", declaration.Time.Assumptions)
	}
	// The call itself is charged where it sits, by the route that already existed for a
	// direct call, and the body statement carries that cost into the loop.
	call := onlyResultAt(t, report, src, "Choose(v)", analysis.TargetExpression, constantCalleeReason)
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
	if !containsEvidence(call.Time.Evidence, constantCalleeClause) {
		t.Errorf("the call lacks the route clause: %v", call.Time.Evidence)
	}
	loop := enclosingLoop(t, report, src, "total += Choose(v)")
	if got := describeBound(loop); got != linearBound {
		t.Errorf("the loop reports %s, want %s\n  reason: %s", got, linearBound, loop.Reason)
	}
	if loop.Trips == nil {
		t.Fatal("the loop carries no body count")
	}
	if loop.Trips.Dimension != constantCalleeSize {
		t.Errorf("the count states %+v, want %+v", loop.Trips.Dimension, constantCalleeSize)
	}
	if loop.Trips.Certainty != analysis.CertaintyEstablished {
		t.Errorf("the count is %v, want established", loop.Trips.Certainty)
	}
	stated := strings.Join(loop.Time.Evidence, " ")
	if !strings.Contains(stated, rangeCalleeGuardedCall) {
		t.Errorf("the loop does not state why the call is safe: %v", loop.Time.Evidence)
	}
	if !strings.Contains(stated, rangeCalleeBodyCount) || !strings.Contains(stated, rangeCalleeEmpty) {
		t.Errorf("the loop does not state the exact count the call enters with: %v", loop.Time.Evidence)
	}
	if loop.Time.Dimension != constantCalleeSize {
		t.Errorf("the loop states %+v, want %+v", loop.Time.Dimension, constantCalleeSize)
	}
	if loop.Space != nil || declaration.Space != nil {
		t.Error("the traversal claims a space record the callee route cannot support")
	}
	// The healthy neighbour keeps the result it earned on its own.
	if got := describeBound(declarationOf(t, report, "Neighbor")); got != establishedBound {
		t.Errorf("Neighbor reports %s, want %s", got, establishedBound)
	}
}

// TestRangeCalleeRefusesACalleeWhoseBoundStaysConditional holds the bound gate on the
// caller's side: a callee whose own declaration keeps a conditional Θ(1) earns no call
// inside a proved body, because the route reads an unconditional bound with no
// assumption and would otherwise ride that assumption onto every caller.
func TestRangeCalleeRefusesACalleeWhoseBoundStaysConditional(t *testing.T) {
	src := decl("var limit = []int{1}",
		"func Picked(x int) int {\n\tif x < 0 {\n\t\treturn 0\n\t}\n\treturn len(limit) + x\n}",
		sumThrough("Picked(v)"))
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if got := describeBound(declarationOf(t, report, "Picked")); got != conditionalBound {
		t.Errorf("Picked reports %s, want %s", got, conditionalBound)
	}
	wantUnknown(t, enclosingLoop(t, report, src, "total +="), rangeLoopRefusal)
}

// TestRangeCalleeTrapKeepsItsCostAndRefusesTheBody holds the separation the loop owes the
// callee: TrapGuard keeps its established Θ(1) and its call is charged that bound, while
// the loop over it stays unknown, because the guard excludes negatives only so the
// division inside still divides by zero and the body may not run to its end. The cost is
// what the invocation pays; completion is a separate fact the loop needs.
func TestRangeCalleeTrapKeepsItsCostAndRefusesTheBody(t *testing.T) {
	trap := "func TrapGuard(x int) int {\n\tif x < 0 {\n\t\treturn 0\n\t}\n\treturn 20 / x\n}"
	src := decl(constantCalleeChoose, trap, sumThrough("TrapGuard(v)"))
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if got := describeBound(declarationOf(t, report, "TrapGuard")); got != establishedBound {
		t.Errorf("TrapGuard reports %s, want %s", got, establishedBound)
	}
	call := onlyResultAt(t, report, src, "TrapGuard(v)", analysis.TargetExpression, constantCalleeReason)
	if got := describeBound(call); got != establishedBound {
		t.Errorf("the call is %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
	}
	wantUnknown(t, enclosingLoop(t, report, src, "total +="), rangeLoopRefusal)
}

// TestRangeCalleeAcceptsStraightLineActuals holds the actuals the body may hand the call:
// a reordered arithmetic expression around the callee, which is held to the same operand
// checks as any other, and a call whose actual and parameter are both one alias of the
// same fixed-width scalar, which the callee's parameter contract admits.
func TestRangeCalleeAcceptsStraightLineActuals(t *testing.T) {
	for _, tc := range []struct{ name, callee, caller string }{
		{"a reordered arithmetic actual", constantCalleeChoose,
			"func SumPicks(xs []int) int {\n\ttotal := 0\n\tfor _, v := range xs {\n\t\ttotal += 3 - Choose(v*2) + v\n\t}\n\treturn total\n}"},
		{"a parameter and an element that are one aliased scalar",
			"type Count = int\n\nfunc Picked(c Count) Count {\n\tif c < 0 {\n\t\treturn 0\n\t}\n\treturn c * 2\n}",
			"func SumPicks(xs []Count) Count {\n\ttotal := 0\n\tfor _, v := range xs {\n\t\ttotal += Picked(v)\n\t}\n\treturn total\n}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.callee, tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			if got := describeBound(declarationOf(t, report, "SumPicks")); got != linearBound {
				t.Errorf("SumPicks reports %s, want %s\n  reason: %s", got, linearBound,
					declarationOf(t, report, "SumPicks").Reason)
			}
			loop := enclosingLoop(t, report, src, "total +=")
			if got := describeBound(loop); got != linearBound {
				t.Errorf("the loop reports %s, want %s\n  reason: %s", got, linearBound, loop.Reason)
			}
		})
	}
}

// TestRangeCalleeHoldsSeveralCallsInOneBody holds the count the route never claims: a
// proved body may hold two independent calls or one nested inside the other, each asked
// on its own, while the entry count stays the length the slice held at range entry rather
// than a multiple of it.
func TestRangeCalleeHoldsSeveralCallsInOneBody(t *testing.T) {
	for _, tc := range []struct{ name, anchor, body string }{
		{"two independent calls", "Choose(v) + Choose(v+1)", "Choose(v) + Choose(v+1)"},
		{"a call nested in a call", "Choose(Choose(v))", "Choose(Choose(v))"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(constantCalleeChoose, sumThrough(tc.body))
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			if got := describeBound(declarationOf(t, report, "SumPicks")); got != linearBound {
				t.Errorf("SumPicks reports %s, want %s\n  reason: %s", got, linearBound,
					declarationOf(t, report, "SumPicks").Reason)
			}
			loop := enclosingLoop(t, report, src, tc.anchor)
			if got := describeBound(loop); got != linearBound {
				t.Errorf("the loop reports %s, want %s\n  reason: %s", got, linearBound, loop.Reason)
			}
			if loop.Trips == nil {
				t.Fatal("the loop carries no body count")
			}
			stated := strings.Join(loop.Time.Evidence, " ")
			if !strings.Contains(stated, rangeCalleeGuardedCall) {
				t.Errorf("the loop does not state why the calls are safe: %v", loop.Time.Evidence)
			}
			if !strings.Contains(stated, rangeCalleeBodyCount) {
				t.Errorf("the loop lost the exact entry count: %v", loop.Time.Evidence)
			}
			if got := describeBound(declarationOf(t, report, "Choose")); got != establishedBound {
				t.Errorf("Choose reports %s, want %s", got, establishedBound)
			}
		})
	}
}

// TestRangeCalleeAcrossFileOrders holds the acceptance across the package boundary in
// both physical orders: the chain's candidate is keyed by the checker's object and keeps
// the analyzer of the file that declares it, so neither the file order nor the
// declaration position decides the verdict.
func TestRangeCalleeAcrossFileOrders(t *testing.T) {
	calleeSrc, callerSrc := constantCalleeChoose, rangeCalleeSum+"\n\n"+rangeCalleeNeighbor
	for _, order := range []struct {
		label                string
		calleeName, peerName string
		calleeFirst          bool
	}{
		{"the callee file first", "a_callee.go", "b_caller.go", true},
		{"the caller file first", "b_callee.go", "a_caller.go", false},
	} {
		t.Run(order.label, func(t *testing.T) {
			calleeFile, peerFile := packageInput(order.calleeName, calleeSrc), packageInput(order.peerName, callerSrc)
			first, second := calleeFile, peerFile
			if !order.calleeFirst {
				first, second = second, first
			}
			loaded := directoryLoad(t, first, second)
			report := directoryReport(t, loaded, order.peerName)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, "SumPicks")
			if got := describeBound(declaration); got != linearBound {
				t.Errorf("SumPicks reports %s, want %s\n  reason: %s", got, linearBound, declaration.Reason)
			}
			if got := describeBound(declarationOf(t, report, "Neighbor")); got != establishedBound {
				t.Errorf("Neighbor reports %s, want %s", got, establishedBound)
			}
			loop := enclosingLoop(t, report, string(peerFile.Data), "total += Choose(v)")
			if got := describeBound(loop); got != linearBound {
				t.Errorf("the loop reports %s, want %s\n  reason: %s", got, linearBound, loop.Reason)
			}
			if !strings.Contains(strings.Join(loop.Time.Evidence, " "), rangeCalleeGuardedCall) {
				t.Errorf("the loop does not state why the call is safe: %v", loop.Time.Evidence)
			}
			if got := describeBound(declarationOf(t, directoryReport(t, loaded, order.calleeName), "Choose")); got !=
				establishedBound {
				t.Errorf("Choose reports %s, want %s", got, establishedBound)
			}
		})
	}
}

// TestRangeCalleeRefusalsHoldInEitherFileOrder holds the refusals across the package
// boundary: each row fails one premise of its own and keeps the whole caller unknown,
// because a cost alone cannot say the callee's body completes. The two healthy
// declarations keep their bound in every row, which separates a refusal of the case from
// a refusal of the selection.
func TestRangeCalleeRefusalsHoldInEitherFileOrder(t *testing.T) {
	const (
		trap = "func TrapGuard(x int) int {\n\tif x < 0 {\n\t\treturn 0\n\t}\n\treturn 20 / x\n}"
		// A caller whose actual the body cannot evaluate: the callee completes, but the
		// division the actual holds may not.
		dividedActual = "func SumPicks(xs []int) int {\n\ttotal := 0\n\tfor _, v := range xs {\n\t\ttotal += Choose(20/v)\n\t}\n\treturn total\n}"
	)
	for _, tc := range []struct {
		name string
		// callee is the declaration beside Choose in the callee's file, and caller the
		// loop the caller's file holds.
		callee, caller string
		// healthy marks the row whose callee admits the call, so the loop proves.
		healthy bool
	}{
		{"a callee whose body may divide by zero", trap, sumThrough("TrapGuard(v)"), false},
		{"a callee that writes shared storage", constantCalleeMutator, sumThrough("Bump(v)"), false},
		{"a callee that holds a callback",
			"var double = func(x int) int { return x + x }\n\nfunc Halved(x int) int {\n\tif x < 0 {\n\t\treturn 0\n\t}\n\treturn double(x)\n}",
			sumThrough("Halved(v)"), false},
		{"a callee reached through a function value", "var pick = Choose", sumThrough("pick(v)"), false},
		{"a callee the file shadows with a function value", "",
			"func SumPicks(xs []int) int {\n\ttotal := 0\n\tChoose := func(v int) int { return 0 }\n\tfor _, v := range xs {\n\t\ttotal += Choose(v)\n\t}\n\treturn total\n}",
			false},
		{"a self-recursive callee", "func A(x int) int {\n\tif x < 0 {\n\t\treturn 0\n\t}\n\treturn 8 - A(x)\n}",
			sumThrough("A(v)"), false},
		{"a redeclared callee", "func Dup(x int) int {\n\tif x == 0 {\n\t\treturn 0\n\t}\n\treturn x * 2\n}\n\nfunc Dup(x int) int { return x }",
			sumThrough("Dup(v)"), false},
		{"a callee the checker rejects", "func Bad(x int) int {\n\tif x == 0 {\n\t\treturn missing\n\t}\n\treturn x\n}",
			sumThrough("Bad(v)"), false},
		{"an actual the body cannot evaluate", "", dividedActual, false},
		// The control row adds no second callee, so the guarded Choose the callee file
		// already holds is the one the loop charges.
		{"a healthy guarded callee", "", sumThrough("Choose(v)"), true},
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
				calleeSrc := strings.Join([]string{constantCalleeChoose, tc.callee}, "\n\n")
				peerSrc := strings.Join([]string{constantCalleeThird, tc.caller, rangeCalleeNeighbor}, "\n\n")
				calleeFile, peerFile := packageInput(order.calleeName, calleeSrc), packageInput(order.peerName, peerSrc)
				first, second := calleeFile, peerFile
				if !order.calleeFirst {
					first, second = second, first
				}
				loaded := directoryLoad(t, first, second)
				report := directoryReport(t, loaded, order.peerName)
				// The healthy neighbour keeps the bound it earns whatever the case does.
				if got := describeBound(declarationOf(t, report, "Neighbor")); got != establishedBound {
					t.Errorf("Neighbor reports %s, want %s", got, establishedBound)
				}
				// So does the guarded callee every row reads, in both files' order.
				calleeReport := directoryReport(t, loaded, order.calleeName)
				if got := describeBound(declarationOf(t, calleeReport, "Choose")); got != establishedBound {
					t.Errorf("Choose reports %s, want %s", got, establishedBound)
				}
				loop := enclosingLoop(t, report, string(peerFile.Data), "total +=")
				if tc.healthy {
					if got := describeBound(loop); got != linearBound {
						t.Errorf("the loop reports %s, want %s\n  reason: %s", got, linearBound, loop.Reason)
					}
					if got := describeBound(declarationOf(t, report, "SumPicks")); got != linearBound {
						t.Errorf("SumPicks reports %s, want %s", got, linearBound)
					}
					return
				}
				wantUnknown(t, loop, rangeLoopRefusal)
				// The refused loop is the whole of its declaration's growing part, so
				// the caller stays unknown too and claims no trip it may not perform.
				wantUnknown(t, declarationOf(t, report, "SumPicks"), rangeLoopRefusal)
				// A body the rules cannot hold to complete earns no count either, so
				// nothing in the report claims a trip the traversal may not perform.
				if loop.Trips != nil {
					t.Errorf("the refused loop states a trip count: %+v", *loop.Trips)
				}
			})
		}
	}
}

// rangeLoopRefusal is the reason a loop whose body the rules cannot hold to complete
// states, which is every refusal above.
const rangeLoopRefusal = "the total cost of this range loop is not established"

// sumThrough spells the acceptance caller with one call in its body.
func sumThrough(call string) string {
	return "func SumPicks(xs []int) int {\n\ttotal := 0\n\tfor _, v := range xs {\n\t\ttotal += " + call +
		"\n\t}\n\treturn total\n}"
}

// TestRangeCalleeGrantsNothingOutsideTheDirectBody holds the boundary of the permission:
// the gate is reached only from a state that carries a proved loop's own active key and
// its own range, so an indexed loop body and a branch inside a range body each keep the
// refusal the allowlist states, and a call the signature does not take keeps the arity
// refusal before either route reads an actual.
func TestRangeCalleeGrantsNothingOutsideTheDirectBody(t *testing.T) {
	for _, tc := range []struct{ name, caller string }{
		{"an indexed loop body",
			"func SumPicks(xs []int) int {\n\ttotal := 0\n\tfor j := 0; j < len(xs); j++ {\n\t\ttotal += Choose(xs[j])\n\t}\n\treturn total\n}"},
		{"a branch inside a range body",
			"func SumPicks(xs []int) int {\n\ttotal := 0\n\tfor _, v := range xs {\n\t\tif v > 0 {\n\t\t\ttotal += Choose(v)\n\t\t}\n\t}\n\treturn total\n}"},
		{"an actual count the route does not read",
			"func SumPicks(xs []int) int {\n\ttotal := 0\n\tfor _, v := range xs {\n\t\ttotal += Pair(Choose(v), v)\n\t}\n\treturn total\n}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, decl(constantCalleeChoose, compositionHelpers, tc.caller))
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, "SumPicks")
			if got := describeBound(declaration); got != boundUnknown {
				t.Errorf("SumPicks reports %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
			}
			if got := describeBound(declarationOf(t, report, "Choose")); got != establishedBound {
				t.Errorf("Choose reports %s, want %s", got, establishedBound)
			}
		})
	}
}

// mixedCalleeBound is the bound the mixed pair states in isolation, conditional on the
// built-in len the indexed header reads.
const mixedCalleeBound = "Θ(1 + n·(m + 1))/conditional"

// TestRangeCalleeKeepsTheMixedTraversalRefusal holds the retained M36 near miss: the
// mixed pair states its bound over straight-line bodies, reads neither the scalar
// allowlist nor this gate, and so keeps it unknown with a guarded call inside the inner
// body while the control states the bound the pair has always stated.
func TestRangeCalleeKeepsTheMixedTraversalRefusal(t *testing.T) {
	declare := replace("package demo", "package demo\n\n"+constantCalleeChoose)
	control, _ := analyzeSource(t, mixedFixture())
	if got := describeBound(declarationOf(t, control, "Mixed")); got != mixedCalleeBound {
		t.Errorf("the control reports %s, want %s", got, mixedCalleeBound)
	}
	withCall, _ := analyzeSource(t,
		mixedFixture(declare, replace("total += x + b[j]", "total += Choose(x) + b[j]")))
	wantUnknown(t, declarationOf(t, withCall, "Mixed"), rangeLoopRefusal)
}
