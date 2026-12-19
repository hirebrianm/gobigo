package analysis

import (
	"go/ast"
	"testing"
)

// Even a known cost cannot turn one tuple-valued call into one explicit operand
// per declared result. The count of the operands decides before any position is
// indexed, so neither memo can stand in for the operand the return does not have.
func TestGuardedScalarResultsRequireExplicitOperands(t *testing.T) {
	const src = `package p
func First(x int) (int, bool) {
 if x < 0 { return 0, false }
 return pair(x)
}
func pair(x int) (int, bool) { return x, true }
`
	a, fn := costFixture(t, src)
	closing := fn.Body.List[1].(*ast.ReturnStmt)
	a.statements[closing] = constant([]string{"known cost"}, "known return")
	a.expressions[closing.Results[0]] = constant([]string{"known cost"}, "known operand")
	if _, ok := a.composeGuard(fn); ok {
		t.Fatal("accepted implicit tuple despite missing explicit operands")
	}
}

// Removing the subscript cost must invalidate the entire declaration proof.
func TestGuardedStringElementReadRequiresIndexCost(t *testing.T) {
	const src = `package p
func Last(xs []string) (string, bool) {
 if len(xs) == 0 { return "", false }
 return xs[len(xs)-1], true
}
`
	a, fn := costFixture(t, src)
	if _, ok := a.composeGuard(fn); !ok {
		t.Fatal("valid string element read rejected")
	}
	index := fn.Body.List[1].(*ast.ReturnStmt).Results[0].(*ast.IndexExpr).Index
	a.expressions[index] = unknown("missing index cost")
	if _, ok := a.composeGuard(fn); ok {
		t.Fatal("accepted a string element read without the cost of its index")
	}
}

func TestGuardResultSlotsRejectUnsupportedResults(t *testing.T) {
	for _, src := range []string{
		"func F[T any](x int) (int, bool) {if x<0{return 0,false};return x,true}",
		"func F(x int) (out int, ok bool) {if x<0{return 0,false};return x,true}",
		"func F(x int) (int, *int) {if x<0{return 0,nil};return x,nil}",
		"func F(x int) (int, map[int]int) {if x<0{return 0,nil};return x,nil}",
		"func F(x int) (int, [4]int) {if x<0{return 0,[4]int{}};return x,[4]int{}}",
		// A map is not a descriptor the rule reads, alone or beside scalars.
		"func F(x int) map[int]int {if x<0{return nil};return nil}",
		// An instantiated generic scalar passes the fixed-width test on the
		// checker's type, so only the declared spelling rejects it.
		"func F(x int) Count[byte] {if x<1{return 0};return 1}\ntype Count[T any] int",
		"func F(x int) (string, Count[byte]) {if x<1{return \"\",0};return \"a\",1}\ntype Count[T any] int",
	} {
		a, fn := costFixture(t, "package p\n"+src)
		if slots := a.guardSlots(fn, fn.Body.List[0].(*ast.IfStmt).Cond); len(slots) != 0 {
			t.Errorf("accepted unsupported signature in %s", src)
		}
	}
}

// The plain (int, []int) pair is now supported: both positions validate and
// the slice position retains the declared slice type.
func TestGuardResultSlotsAcceptSliceBesideScalar(t *testing.T) {
	const src = "func F(x int) (int, []int) {if x<0{return 0,nil};return x,nil}"
	a, fn := costFixture(t, "package p\n"+src)
	slots := a.guardSlots(fn, fn.Body.List[0].(*ast.IfStmt).Cond)
	if len(slots) != 2 || slots[0].kind != slotScalar || slots[1].kind != slotSlice ||
		!isSliceType(slots[1].typ) {
		t.Errorf("rejected a supported (int, []int) signature: %+v", slots)
	}
}

// A lone slice result also qualifies: the guard rule no longer requires a
// second position to share the result list with.
func TestGuardResultSlotsAcceptLoneSlice(t *testing.T) {
	const src = "func F(x int) []int {if x<0{return nil};return nil}"
	a, fn := costFixture(t, "package p\n"+src)
	slots := a.guardSlots(fn, fn.Body.List[0].(*ast.IfStmt).Cond)
	if len(slots) != 1 || slots[0].kind != slotSlice || !isSliceType(slots[0].typ) {
		t.Errorf("rejected a supported lone []int signature: %+v", slots)
	}
}
