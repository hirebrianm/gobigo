package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The shape the rule was written for, mirroring the pinned math/bits Len
// family: the guards shift a fixed-width value and store into the named
// result, and one return reads them. The table is synthetic — the fixture
// supplies its own [256]uint8 array — while the pinned package declares its
// byte-width table as a constant string in a sibling file. Each fixture return
// also spells two predeclared type names, so each single-file bound stays
// conditional on them until the checked set settles them.
const (
	guardAccumulateTable = "var len8tab [256]uint8"
	guardAccumulateLen16 = `func Len16(x uint16) (n int) { if x >= 1<<8 { x >>= 8; n = 8 }; return n + int(len8tab[uint8(x)]) }`
	guardAccumulateLen32 = `func Len32(x uint32) (n int) { if x >= 1<<16 { x >>= 16; n += 16 }; if x >= 1<<8 { x >>= 8; n += 8 }; return n + int(len8tab[uint8(x)]) }`
	guardAccumulateLen64 = `func Len64(x uint64) (n int) { if x >= 1<<32 { x >>= 32; n += 32 }; if x >= 1<<16 { x >>= 16; n += 16 }; if x >= 1<<8 { x >>= 8; n += 8 }; return n + int(len8tab[uint8(x)]) }`
)

// Two conversion assumptions: the uint8 index and the int result of the table
// read each rest on their predeclared type name keeping its meaning.
var guardAccumulateAssumptions = []string{
	"no unchecked source shadows the predeclared type uint8",
	"no unchecked source shadows the predeclared type int",
}

// TestGuardAccumulation covers the shape the rule reads: one or more consecutive
// guards storing into the parameter or the result, then one return. The boundary
// is one guard and three, the operator is a plain store, a shift store or an
// addition store, and a named or aliased scalar type qualifies on either side.
func TestGuardAccumulation(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               []string
	}{
		{"one guard over a table read", "Len16", decl(guardAccumulateTable, guardAccumulateLen16),
			conditionalBound, guardAccumulateAssumptions},
		{"consecutive guards", "Len32", decl(guardAccumulateTable, guardAccumulateLen32),
			conditionalBound, guardAccumulateAssumptions},
		{"three guards", "Len64", decl(guardAccumulateTable, guardAccumulateLen64),
			conditionalBound, guardAccumulateAssumptions},
		{"a plain store beside a shift", "Halve", decl(`func Halve(x int) (n int) { if x >= 8 { x >>= 3; n = 1 }; return n + x }`),
			establishedBound, nil},
		{"stores into the result alone", "Count", decl(`func Count(x uint16) (n int) { if x >= 8 { n += 1; n >>= 1 }; return n }`),
			establishedBound, nil},
		{"an aliased parameter", "Span", decl("type Width = uint16",
			`func Span(x Width) (n int) { if x >= 8 { n = 1 }; return n }`), establishedBound, nil},
		{"a named scalar result", "Width", decl("type Count int",
			`func Width(x uint16) (n Count) { if x >= 8 { x >>= 3; n = Count(1) }; return n + Count(x) }`),
			establishedBound, nil},
		{"the result shadows a package name", "Shadow", decl("var counter int",
			`func Shadow(x uint16) (counter int) { if x >= 8 { counter >>= 8 }; return counter + counter }`),
			establishedBound, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardAccumulation(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardAccumulationRefusals covers the shapes the rule turns away. Most keep
// the admitted signature, so the refused part is the body: work beside the
// stores, a nested statement, an initializer or an else block, an empty body, a
// target that is neither of the two variables, an operator outside the three, a
// statement between guards, and a call no rule bounds in the condition, a store
// or the return. The last four refuse the signature instead, and no other rule
// claims any of them.
func TestGuardAccumulationRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"work beside the store", "Worked",
			decl(`func Worked(x uint16) (n int) { if x >= 8 { n = 8; println(n) }; return n }`)},
		{"a shadowing short declaration", "Short",
			decl(`func Short(x uint16) (n int) { if x >= 8 { n := 8; n >>= 1 }; return n }`)},
		{"a nested guard", "Nested",
			decl(`func Nested(x uint16) (n int) { if x >= 8 { if x >= 16 { n = 8 }; n = 1 }; return n }`)},
		{"an empty guard body", "Empty",
			decl(`func Empty(x uint16) (n int) { if x >= 8 { n = 0 }; if x >= 16 { }; return n }`)},
		{"an initializer", "Init",
			decl(`func Init(x uint16) (n int) { if m := x; m >= 8 { n = 8 }; return n }`)},
		{"an else block", "Else",
			decl(`func Else(x uint16) (n int) { if x >= 8 { n = 8 } else { n = 9 }; return n }`)},
		{"a statement between guards", "Between",
			decl(`func Between(x uint16) (n int) { if x >= 8 { n = 8 }; println(n); return n }`)},
		{"a target that is neither variable", "Stored",
			decl("var counter int",
				`func Stored(x uint16) (n int) { if x >= 8 { counter = 8 }; return n }`)},
		{"an operator outside the three", "Shifted",
			decl(`func Shifted(x uint16) (n int) { if x >= 8 { x <<= 1 }; return int(x) }`)},
		{"an unknown call in the condition", "Cond",
			decl("var ready func(uint16) bool",
				`func Cond(x uint16) (n int) { if ready(x) { n = 8 }; return n }`)},
		{"an unknown call in a store", "Sized",
			decl("var size func() int",
				`func Sized(x uint16) (n int) { if x >= 8 { n = size() }; return n }`)},
		{"an unknown call in the return", "Called",
			decl("var call func(uint16) uint16",
				`func Called(x uint16) (n int) { if x >= 8 { n = 8 }; return int(call(x)) }`)},
		{"an alias to a non-scalar", "Slab",
			decl("type Bytes = []byte",
				`func Slab(x Bytes) (n int) { if len(x) >= 8 { n = 8 }; return n }`)},
		{"an unnamed result", "Unnamed",
			decl(`func Unnamed(x uint16) int { if x >= 8 { x >>= 3 }; return int(x) }`)},
		{"a second parameter", "Two",
			decl(`func Two(x, y uint16) (n int) { if x >= y { n = 1 }; return n }`)},
		{"a blank parameter name", "Blank",
			decl(`func Blank(_ uint16) (n int) { if n >= 8 { n = 8 }; return n }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardAccumulationMethod refuses a receiver: the rule reads free functions.
func TestGuardAccumulationMethod(t *testing.T) {
	checkGuardRefusal(t, decl("type Row struct{ kind uint16 }",
		`func (r Row) Bits(x uint16) (n int) { if x >= 8 { n = 8 }; return n }`), "Bits")
}

// TestGuardAccumulationIllTyped covers a condition the checker refuses. The type
// error, not the rule, is the first thing found.
func TestGuardAccumulationIllTyped(t *testing.T) {
	checkGuardIllTyped(t, decl(`func Bad(x uint16) (n int) { if x >= "8" { n = 8 }; return n }`), "Bad")
}

// TestGuardAccumulationRejectsBrokenTypeNames holds the line the chain must not
// cross: the proof rests on the types the checker recovers, and a redeclared
// alias still leaves one usable, so the checker recovering one type for a broken
// name does not make the rule read a declaration that spells it. The refusal
// follows the rejected name directly, through an alias of it and through a type
// defined from it, while the clean siblings of the same package keep their
// bounds: the rule's rejection is distinct from the checker's recovery.
func TestGuardAccumulationRejectsBrokenTypeNames(t *testing.T) {
	src := decl(
		"type W = uint16",
		"type Bad = int",
		"type Bad = string",
		"type Via = Bad",
		"type Indirect Bad",
		"func F(x W)(n W){if x>0{n+=x};return n}",
		"func G(x Bad)(n int){if x>0{n+=1};return n}",
		"func H(x Via)(n int){if x>0{n+=1};return n}",
		"func I(x Indirect)(n int){if x>0{n+=1};return n}",
		"func J(x int)(n int){if x>0{n=1};return n}",
	)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v\n  source: %s", report.TypeErrors, src)
	}
	for _, name := range []string{"G", "H", "I"} {
		checkGuardResult(t, report, name, boundUnknown, 0)
	}
	for _, name := range []string{"F", "J"} {
		checkGuardResult(t, report, name, establishedBound, 0)
	}
}

// TestGuardAccumulationProof checks what the proof says about the shape: it
// states the source-fixed guard count and the two variables the guards may
// write, and it claims no exact comparison count, no index safety and no
// storage.
func TestGuardAccumulationProof(t *testing.T) {
	checkGuardProof(t, decl(guardAccumulateTable, guardAccumulateLen16), "Len16",
		[]string{"source fixes the number of guards", "no initializer and no else block",
			"the one parameter or the one result", "constant per evaluation", "Θ(1)"},
		[]string{"bounds safety", "exact", "space", "descriptor"})
}

// TestGuardAccumulationSettlesWithTheWholeDirectory checks the synthetic mirror
// against the goal it was written for. The two conversion assumptions the table
// read carries are settled once the loader supplies the whole active set, so all
// three declarations report an established Θ(1) whose evidence names the checked
// set instead.
func TestGuardAccumulationSettlesWithTheWholeDirectory(t *testing.T) {
	loaded := directoryLoad(t, packageInput("bits.go", strings.Join([]string{
		guardAccumulateTable, guardAccumulateLen16, guardAccumulateLen32, guardAccumulateLen64,
	}, "\n\n")))
	report := directoryReport(t, loaded, "bits.go")
	for _, name := range []string{"Len16", "Len32", "Len64"} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != establishedBound {
			t.Fatalf("%s reports %s, want %s\n  reason: %s", name, got, establishedBound, result.Reason)
		}
		if len(result.Time.Assumptions) != 0 {
			t.Errorf("%s keeps assumptions: %v", name, result.Time.Assumptions)
		}
		if evidence := strings.Join(result.Time.Evidence, " "); !strings.Contains(evidence, "every active non-test Go file") {
			t.Errorf("%s does not name the checked set: %s", name, evidence)
		}
	}
}

// TestGuardAccumulationKeepsLocalProofs holds the line the declaration proof
// must not move: each guard keeps its own unknown bound, each store and the
// return keep the local bound the ordinary rules give them, and a call of the
// declaration still carries no constant cost.
func TestGuardAccumulationKeepsLocalProofs(t *testing.T) {
	src := decl(guardAccumulateTable, guardAccumulateLen16, `func Use() int { return Len16(1) }`)
	report, _ := analyzeSource(t, src)
	declared := declarationOf(t, report, "Len16")
	if got := describeBound(declared); got != conditionalBound {
		t.Fatalf("Len16 reports %s, want %s\n  reason: %s", got, conditionalBound, declared.Reason)
	}
	if got := describeBound(declarationOf(t, report, "Use")); got != boundUnknown {
		t.Errorf("Use reports %s, want %s", got, boundUnknown)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, `if x >= 1<<8 {`)); got != boundUnknown {
		t.Errorf("the guard reports %s, want it to stay unknown", got)
	}
	for _, anchor := range []string{`x >>= 8`, `n = 8`} {
		stmt := wantResult(t, report, src, analysis.TargetStatement, anchor)
		if got := describeBound(stmt); got != establishedBound {
			t.Errorf("the store %q reports %s, want the local %s\n  reason: %s", anchor, got, establishedBound, stmt.Reason)
		}
		if len(stmt.Time.Assumptions) != 0 || stmt.Space != nil || carriesAForeignFact(stmt) {
			t.Errorf("the store %q carries assumptions, storage or foreign facts: %+v", anchor, stmt)
		}
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, `return n + int(len8tab[uint8(x)])`)
	if got := describeBound(returned); got != conditionalBound {
		t.Errorf("the return reports %s, want the local %s", got, conditionalBound)
	}
	if len(returned.Time.Assumptions) != len(guardAccumulateAssumptions) {
		t.Errorf("the return carries %v, want %v", returned.Time.Assumptions, guardAccumulateAssumptions)
	}
}

// checkGuardAccumulation is the positive check the table shares with the other
// guard tables, plus the exact assumptions in order the fixture must carry.
func checkGuardAccumulation(t *testing.T, src, function, want string, assumptions []string) {
	t.Helper()
	result := checkGuardReturn(t, src, function, want, len(assumptions))
	if !slices.Equal(result.Time.Assumptions, assumptions) {
		t.Errorf("assumptions = %q, want %q", result.Time.Assumptions, assumptions)
	}
}
