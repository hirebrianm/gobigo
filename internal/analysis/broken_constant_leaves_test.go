package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The M27 correction fixture: one package states a string table and an offset
// twice each, derives a table and an offset from the rejected pair, and reads
// every shape the ordinary leaves bound around them. go/types still holds a
// usable object and value for each rejected name, so only the broken-constant
// index separates the declarations the checker vouches for from those it does
// not. The healthy half — the clean table, the table read and the shadowing
// parameter — keeps the bound it carries.
const brokenConstFixture = `package demo

const table = "abc"
const table = "def"
const tab2 = table
const clean = "abc"
const off = 1
const off = 2
const inc = off + 1

func Bad(x byte) byte { return clean[x] + table[x] }
func Offset(x byte) byte { return clean[x + off] }
func Fault(x byte) (n byte) { if x > off { n = 1 }; return n + clean[x] }
func Direct(x byte) byte { return table[x] }
func Derived(x byte) byte { return tab2[x] }
func Plus(x byte) byte { return x + inc }
func Forward(x byte) byte { return Plus(x) }
func Good(x byte) byte { return clean[x] }
func Okay(x byte) byte { return Good(x) }
func Shadow(off byte) byte { return off + 1 }
func CallShadow(x byte) byte { return Shadow(x) }
`

// The rejected pair and the derivations the fixture states, as the declarations
// a second file may state apart from the reads they reach.
const (
	brokenConstPairs = `const table = "abc"
const table = "def"
const clean = "abc"
const off = 1
const off = 2`

	brokenConstDerived = `const tab2 = table
const inc = off + 1`

	brokenConstReads = `func Direct(x byte) byte { return table[x] }
func Derived(x byte) byte { return tab2[x] }
func Plus(x byte) byte { return x + inc }
func Forward(x byte) byte { return Plus(x) }
func Good(x byte) byte { return clean[x] }
func Okay(x byte) byte { return Good(x) }`
)

// TestBrokenConstantLeavesRefuseTheRejectedObjects holds the correction at
// declaration level: the seven shapes that read a constant the checker
// rejected — a rejected table, a table derived from it, a rejected offset in
// the index, a rejected offset in a guard condition, a scalar derived from a
// rejected offset, and a call of either — report unknown, and the four healthy
// ones keep the established bound.
//
// Reasoning: a duplicate declaration leaves go/types holding a usable object
// and value for the name, so the recovered value alone cannot show the source
// fixed it. The refusal rests on the broken-constant index, keyed by the
// checker's own object with its derivations closed over, and it reaches the
// expression and the enclosing proof alike: the index and the offset reads
// refuse where they are written, the guard condition carries no cost, and no
// fallback proves the declaration back. The shadowing parameter and the clean
// table are different objects, so they keep their reads.
func TestBrokenConstantLeavesRefuseTheRejectedObjects(t *testing.T) {
	report, _ := analyzeSource(t, brokenConstFixture)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
	}
	for _, tc := range []struct{ name, reason string }{
		{"Bad", "reading a string byte requires an existing string variable, field or constant"},
		{"Offset", "rests on a name the type checker rejected"},
		{"Fault", ""},
		{"Direct", "reading a string byte requires an existing string variable, field or constant"},
		{"Derived", "reading a string byte requires an existing string variable, field or constant"},
		{"Plus", "rests on a name the type checker rejected"},
		{"Forward", "not a scalar leaf"},
	} {
		result := declarationOf(t, report, tc.name)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s reports %s, want %s\n  reason: %s", tc.name, got, boundUnknown, result.Reason)
			continue
		}
		if tc.reason != "" && !strings.Contains(result.Reason, tc.reason) {
			t.Errorf("%s does not refuse the broken constant: %s", tc.name, result.Reason)
		}
	}
	for _, name := range []string{"Good", "Okay", "Shadow", "CallShadow"} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != establishedBound {
			t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, establishedBound, result.Reason)
		}
	}
	// The refusal reaches the expression and the enclosing proof alike: the
	// index over a rejected offset, the guard condition and the derived scalar
	// each carry no cost of their own, so the declarations above them lose the
	// proof with them and nothing re-proves it.
	for _, anchor := range []string{"x + off", "x > off", "x + inc"} {
		result := wantResult(t, report, brokenConstFixture, analysis.TargetExpression, anchor)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("the expression at %q reports %s, want %s\n  reason: %s",
				anchor, got, boundUnknown, result.Reason)
			continue
		}
		if !strings.Contains(result.Reason, "rests on a name the type checker rejected") {
			t.Errorf("the expression at %q does not name the rejected constant: %s", anchor, result.Reason)
		}
	}
}

// TestBrokenConstantLeavesAcrossFiles holds the boundary the shared index
// exists for: the rejected declarations live in one file and the reads in
// another, and the selection's broken-constant index reaches both, in either
// order, while the healthy reads in the same file keep their bound.
//
// Reasoning: one index is shared across the whole selection, so a caller in
// one file sees a faulty declaration in another, and the verdict does not
// depend on the file order because the index closes before any proof runs.
func TestBrokenConstantLeavesAcrossFiles(t *testing.T) {
	consts := packageInput("a_consts.go", brokenConstPairs+"\n\n"+brokenConstDerived)
	calls := packageInput("b_calls.go", brokenConstReads)
	for _, order := range []string{"constants first", "calls first"} {
		files := []source.Snapshot{consts, calls}
		if order == "calls first" {
			files = []source.Snapshot{calls, consts}
		}
		discovered, set := syntax.DiscoverTogether(files)
		reports := packageReports(t, discovered, set)
		byFile := map[string]analysis.Report{}
		for _, report := range reports {
			byFile[strings.TrimSuffix(strings.TrimPrefix(report.Path, "/fixtures/"), ".go")] = report
		}
		for _, name := range []string{"Direct", "Derived", "Plus", "Forward"} {
			if got := describeBound(declarationOf(t, byFile["b_calls"], name)); got != boundUnknown {
				t.Errorf("%s: %s reports %s, want %s", order, name, got, boundUnknown)
			}
		}
		for _, name := range []string{"Good", "Okay"} {
			result := declarationOf(t, byFile["b_calls"], name)
			if got := describeBound(result); got != establishedBound {
				t.Errorf("%s: %s reports %s, want %s\n  reason: %s", order, name, got, establishedBound, result.Reason)
			}
		}
	}
}

// TestBrokenConstantLeavesKeepSameSpellingControls holds the near miss the
// index's object identity keeps: a local constant that spells a rejected
// package-level name and a parameter that shadows it are different objects, so
// both reads keep their bound beside the rejected declarations they spell.
//
// Reasoning: the index is keyed by the checker's own object, never by spelling,
// so a clean constant that happens to share a name with a faulty one, and a
// shadowing local, stay usable. The refusal is the index's alone and not a
// veto over the name.
func TestBrokenConstantLeavesKeepSameSpellingControls(t *testing.T) {
	src := decl(brokenConstPairs, brokenConstDerived,
		"func Local(n byte) byte { const off = 1; return n + off }",
		"func Shadow(off byte) byte { return off + 1 }",
		"func Clean(x byte) byte { return clean[x] }")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
	}
	for _, name := range []string{"Local", "Shadow", "Clean"} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != establishedBound {
			t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, establishedBound, result.Reason)
		}
	}
}
