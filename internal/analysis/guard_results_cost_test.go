package analysis

import (
	"go/ast"
	"go/types"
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
		"func F(x int) (int, [4]int) {if x<0{return 0,[4]int{}};return x,[4]int{}}",
		// Neither an array nor a function value is a reference the rule reads.
		"func F(x int) func() string {if x<0{return nil};return nil}",
		// A non-comparable key invalidates the map type itself, so the
		// position never qualifies.
		"func F(x int) map[[]int]int {if x<0{return nil};return nil}",
		// A struct whose fields are not all fixed cost is outside the set.
		"func F(x int) Pair {if x<0{return Pair{}};return Pair{}}\ntype Pair struct{ Data [512]int }",
		// A result spelled with a reserved name the file redeclares denotes
		// another type, so the spelling never qualifies.
		"func F(x int) (int, string) {if x<0{return 0,nil};return x,nil}\ntype string interface{}",
		// An instantiated generic scalar passes the fixed-width test on the
		// checker's type, so only the declared spelling rejects it.
		"func F(x int) Count[byte] {if x<1{return 0};return 1}\ntype Count[T any] int",
		"func F(x int) (string, Count[byte]) {if x<1{return \"\",0};return \"a\",1}\ntype Count[T any] int",
	} {
		a, fn := costFixture(t, "package p\n"+src)
		var proof guardProof
		if slots := a.guardSlots(fn, &proof); len(slots) != 0 {
			t.Errorf("accepted unsupported signature in %s", src)
		}
	}
}

// checkSlotKinds asserts one declaration's positions in order, and that every
// type-retaining position keeps the exact declared type the checker reports after
// unaliasing while a scalar position keeps none.
func checkSlotKinds(t *testing.T, src string, want ...guardSlotKind) {
	t.Helper()
	a, fn := costFixture(t, "package p\n"+src)
	var proof guardProof
	slots := a.guardSlots(fn, &proof)
	if len(slots) != len(want) {
		t.Fatalf("%s reports %d positions, want %d: %+v", src, len(slots), len(want), slots)
	}
	function, ok := a.evidence.defs[fn.Name].(*types.Func)
	if !ok {
		t.Fatalf("the checker resolved no function for %s", src)
	}
	results := function.Signature().Results()
	for position, slot := range slots {
		if slot.kind != want[position] {
			t.Fatalf("%s position %d is %d, want %d: %+v", src, position, slot.kind, want[position], slots)
		}
		declared := types.Unalias(results.At(position).Type())
		if slot.kind == slotScalar {
			if slot.typ != nil {
				t.Errorf("the scalar position at %d retains %s, want no type", position, slot.typ)
			}
			continue
		}
		if _, aliased := slot.typ.(*types.Alias); aliased {
			t.Errorf("position %d retains the alias %s, want the type it denotes", position, slot.typ)
		}
		if !types.Identical(slot.typ, declared) {
			t.Errorf("position %d retains %s, want the declared %s", position, slot.typ, declared)
		}
	}
}

// The plain (int, []int) pair is supported: both positions validate, the slice
// position retains the declared slice type, and the scalar position keeps none.
func TestGuardResultSlotsAcceptSliceBesideScalar(t *testing.T) {
	checkSlotKinds(t, "func F(x int) (int, []int) {if x<0{return 0,nil};return x,nil}", slotScalar, slotSlice)
}

// A lone slice result also qualifies: the guard rule no longer requires a
// second position to share the result list with.
func TestGuardResultSlotsAcceptLoneSlice(t *testing.T) {
	checkSlotKinds(t, "func F(x int) []int {if x<0{return nil};return nil}", slotSlice)
}

// One shared proof covers every reference shape, so a pointer, a map, a channel
// and an interface each validate alone and beside a scalar, and each retains the
// exact declared type after unaliasing.
func TestGuardResultSlotsAcceptReferences(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want []guardSlotKind
	}{
		{"a pointer", "func F(x int) (int, *int) {if x<0{return 0,nil};return x,nil}",
			[]guardSlotKind{slotScalar, slotReference}},
		{"a map", "func F(x int) (int, map[int]int) {if x<0{return 0,nil};return x,nil}",
			[]guardSlotKind{slotScalar, slotReference}},
		{"a channel", "func F(x int) (int, chan int) {if x<0{return 0,nil};return x,nil}",
			[]guardSlotKind{slotScalar, slotReference}},
		{"an error", "func F(x int) (int, error) {if x<0{return 0,nil};return x,nil}",
			[]guardSlotKind{slotScalar, slotReference}},
		{"any", "func F(x int) (int, any) {if x<0{return 0,nil};return x,nil}",
			[]guardSlotKind{slotScalar, slotReference}},
		{"a lone pointer", "func F(x int) *int {if x<0{return nil};return nil}",
			[]guardSlotKind{slotReference}},
		{"a lone map", "func F(x int) map[int]int {if x<0{return nil};return nil}",
			[]guardSlotKind{slotReference}},
		{"a named pointer", "func F(x int) Ref {if x<0{return nil};return nil}\ntype Ref *int",
			[]guardSlotKind{slotReference}},
		{"an alias of an interface", "func F(x int) Source {if x<0{return nil};return nil}\ntype Source = error",
			[]guardSlotKind{slotReference}},
		{"a named interface", "func F(x int) Reader {if x<0{return nil};return nil}\ntype Reader interface{ Read() int }",
			[]guardSlotKind{slotReference}},
		{"a slice beside a reference", "func F(x int) ([]int, error) {if x<0{return nil,nil};return nil,nil}",
			[]guardSlotKind{slotSlice, slotReference}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkSlotKinds(t, tc.src, tc.want...)
		})
	}
}

// A fixed-cost struct result validates as its own kind and retains the declared
// type after unaliasing: a lone struct, a grouped field declaration beside a
// scalar, and an alias that resolves to the struct it denotes all qualify.
func TestGuardResultSlotsAcceptStructs(t *testing.T) {
	checkSlotKinds(t, "func F(x int) Pair {if x<0{return Pair{}};return Pair{}}\ntype Pair struct{ Name string }",
		slotStruct)
	checkSlotKinds(t, "func F(x int) (State, bool) {if x<0{return State{},false};return State{},true}\ntype State struct{ A,B int; Tags []string }",
		slotStruct, slotScalar)
	checkSlotKinds(t, "func F(x int) Alias {if x<0{return Alias{}};return Alias{}}\ntype State struct{ A,B int; Tags []string }\ntype Alias = State",
		slotStruct)
}
