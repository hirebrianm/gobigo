package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The shape the rule was written for, mirroring the pinned math/bits leading-zero
// family: a byte-width table the package declares as a constant string, a scalar
// helper that reads one element of it, and a caller that subtracts a call from a
// constant. The table is synthetic and four entries long — the pinned package
// declares 256 — while the shapes of the helper and of the caller are the pinned
// ones. Each helper return also spells a predeclared type name, so each
// single-file bound stays conditional on it until the checked set settles it.
const (
	tableReadTable  = `const len8tab = "\x00\x01\x02\x03"`
	tableReadLen8   = `func Len8(x uint8) int { return int(len8tab[x]) }`
	tableReadLen16  = `func Len16(x uint16) (n int) { if x >= 1<<8 { x >>= 8; n = 8 }; return n + int(len8tab[uint8(x)]) }`
	tableReadLead8  = `func LeadingZeros8(x uint8) int { return 8 - Len8(x) }`
	tableReadLead16 = `func LeadingZeros16(x uint16) int { return 16 - Len16(x) }`
)

// One conversion supplies the single assumption of the one-return helper, and two
// supply both of the guard chain's, in the order the rules state them.
var (
	tableReadOneAssumption  = []string{"no unchecked source shadows the predeclared type int"}
	tableReadTwoAssumptions = []string{
		"no unchecked source shadows the predeclared type uint8",
		"no unchecked source shadows the predeclared type int",
	}
	tableReadCallClause = "that declaration is a constant-table read"
	tableReadCallReason = "call of the constant-table read"
)

// TestTableReadCall covers the two helper shapes and the callers the rule was
// written for: one return, a guard chain, a subtraction of either, a bare call,
// two calls in one fixed expression, and an actual the source computes.
func TestTableReadCall(t *testing.T) {
	for _, tc := range []struct {
		name, function, src string
		assumptions         []string
	}{
		{"one return", "Len8", decl(tableReadTable, tableReadLen8), tableReadOneAssumption},
		{"a guard chain", "Len16", decl(tableReadTable, tableReadLen16), tableReadTwoAssumptions},
		{"a subtraction of one call", "LeadingZeros8", decl(tableReadTable, tableReadLen8, tableReadLead8),
			tableReadOneAssumption},
		{"a subtraction of a guard chain", "LeadingZeros16", decl(tableReadTable, tableReadLen16, tableReadLead16),
			tableReadTwoAssumptions},
		{"a bare call", "Only", decl(tableReadTable, tableReadLen8, `func Only(x uint8) int { return Len8(x) }`),
			tableReadOneAssumption},
		{"two calls in one return", "Twice",
			decl(tableReadTable, tableReadLen8, `func Twice(x uint8) int { return Len8(x) + Len8(x) }`),
			tableReadOneAssumption},
		{"a computed actual", "Shifted",
			decl(tableReadTable, tableReadLen8, `func Shifted(x uint8) int { return 8 - Len8(x>>4) }`),
			tableReadOneAssumption},
		{"a constant actual", "Fixed",
			decl(tableReadTable, tableReadLen8, `func Fixed() int { return 8 - Len8(3) }`),
			tableReadOneAssumption},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, tc.src)
			}
			result := declarationOf(t, report, tc.function)
			if got := describeBound(result); got != conditionalBound {
				t.Fatalf("%s reports %s, want %s\n  reason: %s", tc.function, got, conditionalBound, result.Reason)
			}
			if !slices.Equal(result.Time.Assumptions, tc.assumptions) {
				t.Errorf("assumptions = %q, want %q", result.Time.Assumptions, tc.assumptions)
			}
		})
	}
}

// TestTableReadBoundary holds the edges of the body shape. The single-return proof
// reads a named result the guard rule would refuse, a guard chain of any proved
// length is read the same way, and a chain whose result is unnamed refuses both
// proofs, because the guard rule reads a named one and the single-return shape
// reads one statement.
func TestTableReadBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, src, function, want string
	}{
		{"a named result and one return",
			decl(tableReadTable, `func Len8(x uint8) (n int) { return int(len8tab[x]) }`, tableReadLead8),
			"LeadingZeros8", conditionalBound},
		{"a chain of two guards",
			decl(tableReadTable,
				`func Len16(x uint16) (n int) { if x >= 1<<8 { x >>= 8; n = 8 }; if x >= 1<<4 { x >>= 4; n += 4 }; return n + int(len8tab[uint8(x)]) }`,
				`func LeadingZeros16(x uint16) int { return 16 - Len16(x) }`), "LeadingZeros16", conditionalBound},
		{"a guard chain with an unnamed result",
			decl(tableReadTable, `func Len8(x uint8) int { if x >= 8 { x >>= 4 }; return int(len8tab[x]) }`,
				tableReadLead8), "LeadingZeros8", boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("the fixture should be well typed, but is not: %v\n  source: %s",
					report.TypeErrors, tc.src)
			}
			if got := describeBound(declarationOf(t, report, tc.function)); got != tc.want {
				t.Errorf("%s reports %s, want %s\n  reason: %s", tc.function, got, tc.want,
					declarationOf(t, report, tc.function).Reason)
			}
		})
	}
}

// TestTableReadCallChargesEveryInvocation holds the line the shared argument gate
// draws: each call in a fixed expression is charged again, and an actual whose own
// cost is conditional composes into the call instead of refusing it, carrying every
// assumption it holds beside the ones the read's own bound keeps.
func TestTableReadCallChargesEveryInvocation(t *testing.T) {
	src := decl(tableReadTable, tableReadLen8, `func Twice(x uint8) int { return Len8(x) + Len8(x) }`)
	report, _ := analyzeSource(t, src)
	whole := wantResult(t, report, src, analysis.TargetExpression, `Len8(x) + Len8(x)`)
	if got := describeBound(whole); got != conditionalBound {
		t.Fatalf("the sum reports %s, want %s\n  reason: %s", got, conditionalBound, whole.Reason)
	}
	var found []analysis.Result
	for _, result := range report.Results {
		if result.Kind == analysis.TargetExpression && strings.Contains(result.Reason, tableReadCallReason) {
			found = append(found, result)
		}
	}
	if len(found) != 2 {
		t.Errorf("%d call results carry the rule's reason, want 2:\n%s", len(found), dumpResults(report))
	}
	for _, result := range found {
		if len(result.Time.Assumptions) != len(tableReadOneAssumption) {
			t.Errorf("a call carries %v, want %v", result.Time.Assumptions, tableReadOneAssumption)
		}
		if result.Space != nil || carriesAForeignFact(result) {
			t.Errorf("a call carries storage or a foreign fact: %+v", result)
		}
	}

	// A conditional actual composes: the call keeps the read's own assumptions beside
	// the ones its actual carries, and an intact active directory settles the shadow
	// ones and only those.
	const guarded = "func Guarded(xs []uint8) int { return 8 - Len8(uint8(len(xs))) }"
	conditional := decl(tableReadTable, tableReadLen8, guarded)
	report, _ = analyzeSource(t, conditional)
	result := declarationOf(t, report, "Guarded")
	if got := describeBound(result); got != conditionalBound {
		t.Errorf("Guarded reports %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
	}
	if !slices.Equal(result.Time.Assumptions, tableReadGuardedAssumptions) {
		t.Errorf("Guarded keeps assumptions %q, want the read's own beside its actual's",
			result.Time.Assumptions)
	}
	// An actual the rules cannot cost at all still refuses the call, and the refusal is
	// the argument's.
	uncosted := decl(tableReadTable, tableReadLen8, "var next func() uint8",
		"func Picked() int { return 8 - Len8(next()) }")
	uncostedReport, _ := analyzeSource(t, uncosted)
	wantUnknown(t, declarationOf(t, uncostedReport, "Picked"), "call to next is not a supported operation")

	loaded := directoryLoad(t, packageInput("bits.go", strings.Join([]string{
		tableReadTable, tableReadLen8, guarded,
	}, "\n\n")))
	settled := directoryReport(t, loaded, "bits.go")
	if got := describeBound(declarationOf(t, settled, "Guarded")); got != establishedBound {
		t.Errorf("directory Guarded reports %s, want %s\n  reason: %s", got, establishedBound,
			declarationOf(t, settled, "Guarded").Reason)
	}
}

// tableReadGuardedAssumptions are the preconditions one read over a length keeps: the
// conversion inside the helper, the length the actual reads, and the conversion of the
// actual into the helper's parameter.
var tableReadGuardedAssumptions = []string{
	"no unchecked source shadows the predeclared type int",
	lenAssumption,
	"no unchecked source shadows the predeclared type uint8",
}

// TestTableReadCount holds the honest count the proof states: a body may read
// the table more than once, and the call states the number of index expressions
// the source writes as the upper bound one invocation reads. The evidence claims
// no exact read count and no index safety, and the helper and the caller keep
// the conditional bound the conversions carry.
func TestTableReadCount(t *testing.T) {
	for _, tc := range []struct{ name, call, src, count string }{
		{"two reads in one return", "Twice(x)",
			decl(tableReadTable, tableReadLen8,
				`func Twice(x uint8) int { return int(len8tab[x]) + int(len8tab[x]) }`,
				`func Use(x uint8) int { return 8 - Twice(x) }`), "2 elements"},
		{"a read in a guard condition", "Cond(x)",
			decl(tableReadTable, tableReadLen8,
				`func Cond(x uint8) (n int) { if x == 0 || len8tab[x] == 1 { n = 1 }; return n + int(len8tab[x]) }`,
				`func Use(x uint8) int { return 8 - Cond(x) }`), "2 elements"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("the fixture should be well typed, but is not: %v\n  source: %s",
					report.TypeErrors, tc.src)
			}
			if got := describeBound(declarationOf(t, report, "Use")); got != conditionalBound {
				t.Fatalf("Use reports %s, want %s\n  reason: %s", got, conditionalBound,
					declarationOf(t, report, "Use").Reason)
			}
			invoked := wantResult(t, report, tc.src, analysis.TargetExpression, tc.call)
			if got := describeBound(invoked); got != conditionalBound {
				t.Fatalf("the call reports %s, want %s\n  reason: %s", got, conditionalBound, invoked.Reason)
			}
			proof := invoked.Reason + " " + strings.Join(invoked.Time.Evidence, " ")
			if !strings.Contains(proof, "reads at most "+tc.count) {
				t.Errorf("the proof does not state the upper count %q:\n%s", tc.count, proof)
			}
			for _, phrase := range []string{"reads one element", "performs nothing else", "bounds safety"} {
				if strings.Contains(proof, phrase) {
					t.Errorf("the proof carries %q:\n%s", phrase, proof)
				}
			}
		})
	}
}

// TestTableReadRefusals covers the declarations and the call sites the rule turns
// away. Every one keeps the caller unknown, and the ones whose helper is declared
// but not proved say so in the refusal the index already gives a non-leaf callee.
func TestTableReadRefusals(t *testing.T) {
	for _, tc := range []struct{ name, src, function string }{
		{"a second parameter", decl(tableReadTable,
			`func Len8(x, y uint8) int { return int(len8tab[x]) }`,
			`func A(x uint8) int { return 8 - Len8(x, 1) }`), "A"},
		{"a blank parameter", decl(tableReadTable,
			`func Len8(_ uint8) int { return int(len8tab[0]) }`,
			`func A(x uint8) int { return 8 - Len8(1) }`), "A"},
		{"a generic helper", decl(tableReadTable,
			`func Len8[T ~uint8](x T) int { return int(len8tab[x]) }`,
			`func A(x uint8) int { return 8 - Len8(x) }`), "A"},
		{"a non-scalar result", decl(tableReadTable,
			`func Len8(x uint8) string { return "" }`,
			`func A(x uint8) string { return Len8(x) }`), "A"},
		{"a method helper", decl(tableReadTable, "type Row uint8",
			`func (r Row) Len8(x uint8) int { return int(len8tab[x]) }`,
			`func A(r Row, x uint8) int { return 8 - r.Len8(x) }`), "A"},
		{"a loop in the helper", decl(tableReadTable,
			`func Len8(x uint8) int { n := 0; for i := 0; i < 4; i++ { n += int(len8tab[x]) }; return n }`,
			`func A(x uint8) int { return 8 - Len8(x) }`), "A"},
		{"a helper that calls a helper", decl(tableReadTable, tableReadLen8,
			`func A(x uint8) int { return 8 - Len8(x) }`,
			`func B(x uint8) int { return 8 - A(x) }`), "B"},
		{"a call in a guard", decl(tableReadTable, "var size func() int",
			`func Len8(x uint8) (n int) { if x >= 8 { n = size() }; return n + int(len8tab[x]) }`,
			`func A(x uint8) int { return 8 - Len8(x) }`), "A"},
		{"a self cycle", decl(tableReadTable, `func A(x uint8) int { return 8 - A(x) }`), "A"},
		{"a two step cycle", decl(tableReadTable,
			`func A(x uint8) int { return 8 - B(x) }`,
			`func B(x uint8) int { return 8 - A(x) }`), "A"},
		{"a variable table", decl("var len8tab = [4]byte{0, 1, 2, 3}", tableReadLen8, tableReadLead8), "LeadingZeros8"},
		{"an array parameter table", decl(
			`func Len8(x uint8, tab [4]byte) int { return int(tab[x]) }`,
			`func A(x uint8, tab [4]byte) int { return 8 - Len8(x, tab) }`), "A"},
		// The helper reads no table and holds a division, so no route admits it:
		// the conversion-only body `return int(x)` this line held before is now a
		// proved wrapper of its own — a conversion is CallExpr syntax, though it
		// dispatches nothing — so the hazard needs a body the chains refuse, and
		// TestTableReadNoTableReadIsAWrapper keeps the exact `return int(x)` shape
		// as the positive control.
		{"no table read", decl(tableReadTable,
			`func Len8(x uint8) int { return 16 / (int(x) + 1) }`, tableReadLead8), "LeadingZeros8"},
		{"a variable read beside a constant one", decl(`const t = "abc"`, `var v = "abc"`,
			`func H(x byte) byte { return t[x] + v[x] }`,
			`func Use(x byte) byte { return H(x) }`), "Use"},
		{"a variable read in a guard", decl(`const t = "abc"`, `var v = "abc"`,
			`func H(x byte) (n byte) { if v[x] == 0 { n = 1 }; return n + t[x] }`,
			`func Use(x byte) byte { return H(x) }`), "Use"},
		{"a shadowed helper name", decl(tableReadTable, tableReadLen8,
			`func A() int { Len8 := func(uint8) int { return 0 }; return 8 - Len8(1) }`), "A"},
		{"an indirect call", decl(tableReadTable, tableReadLen8,
			"var pick = Len8",
			`func A(x uint8) int { return 8 - pick(x) }`), "A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("the fixture should be well typed, but is not: %v\n  source: %s",
					report.TypeErrors, tc.src)
			}
			result := declarationOf(t, report, tc.function)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("%s reports %s, want %s\n  reason: %s", tc.function, got, boundUnknown, result.Reason)
			}
		})
	}
}

// TestTableReadNoTableReadIsAWrapper keeps the positive control the refusals table
// held in its own name before the wrapper route admitted conversion-only bodies: the
// exact shape reads no table, so the table route — settled first of the declaration-
// bound routes — refuses it at the returned count, and the call keeps the wrapper
// evidence it now earns and never a constant-table read. The caller keeps the
// conditional bound the wrapper composes.
func TestTableReadNoTableReadIsAWrapper(t *testing.T) {
	src := decl(tableReadTable, `func Len8(x uint8) int { return int(x) }`, tableReadLead8)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture should be well typed, but is not: %v\n  source: %s",
			report.TypeErrors, src)
	}
	if got := describeBound(declarationOf(t, report, "Len8")); got != conditionalBound {
		t.Fatalf("Len8 reports %s, want %s\n  reason: %s", got, conditionalBound,
			declarationOf(t, report, "Len8").Reason)
	}
	invoked := wantResult(t, report, src, analysis.TargetExpression, "Len8(x)")
	if got := describeBound(invoked); got != conditionalBound {
		t.Fatalf("the call reports %s, want %s\n  reason: %s", got, conditionalBound, invoked.Reason)
	}
	if !slices.Equal(invoked.Time.Assumptions, tableReadOneAssumption) {
		t.Errorf("the call assumptions = %q, want the type shadow alone", invoked.Time.Assumptions)
	}
	if !strings.Contains(strings.Join(invoked.Time.Evidence, " "),
		"that declaration is a free-function wrapper") {
		t.Errorf("the call evidence lacks the wrapper clause: %v", invoked.Time.Evidence)
	}
	proof := invoked.Reason + " " + strings.Join(invoked.Time.Evidence, " ")
	for _, phrase := range []string{tableReadCallClause, tableReadCallReason} {
		if strings.Contains(proof, phrase) {
			t.Errorf("the proof carries %q:\n%s", phrase, proof)
		}
	}
	if got := describeBound(declarationOf(t, report, "LeadingZeros8")); got != conditionalBound {
		t.Errorf("LeadingZeros8 reports %s, want %s\n  reason: %s", got, conditionalBound,
			declarationOf(t, report, "LeadingZeros8").Reason)
	}
}

// TestTableReadIllTyped covers the refusals the checker reaches first: constants
// the source declares twice, which still leave go/types holding a usable value for
// the name, and a caller whose helper the selection does not declare. A broken
// constant refuses the proof wherever the body names it — as the table beside a
// sound one, as an offset of a sound table, or as a guard condition — because the
// proof rests on the constants the checker vouches for, by object. In every case
// the type error, not the rule, is the first thing found, and the caller then
// reports an unknown bound.
func TestTableReadIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, src, function string }{
		{"a rejected table constant", decl("const len8tab = \"ab\"", "const len8tab = \"cd\"",
			tableReadLen8, tableReadLead8), "LeadingZeros8"},
		{"a broken table beside a sound one", decl(`const t = "abc"`, `const b = "abc"`, `const b = "bad"`,
			`func H(x byte) byte { return t[x] + b[x] }`,
			`func Use(x byte) byte { return H(x) }`), "Use"},
		{"a broken constant offset", decl(`const t = "abc"`, `const bad = 1`, `const bad = 2`,
			`func H(x byte) byte { return t[x+bad] }`,
			`func Use(x byte) byte { return H(x) }`), "Use"},
		{"a broken constant guard", decl(`const t = "abc"`, `const bad = 1`, `const bad = 2`,
			`func H(x byte) (n byte) { if x > bad { n = 1 }; return n + t[x] }`,
			`func Use(x byte) byte { return H(x) }`), "Use"},
		{"an unresolved helper", decl(tableReadLead8), "LeadingZeros8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the fixture should be ill typed, but is not: %v\n  source: %s",
					report.TypeErrors, tc.src)
			}
			if got := describeBound(declarationOf(t, report, tc.function)); got != boundUnknown {
				t.Errorf("%s reports %s, want %s", tc.function, got, boundUnknown)
			}
		})
	}
}

// TestTableReadRejectsBrokenTypeNames holds the line the proof must not cross: it
// rests on the scalar types the checker recovers, and a redeclared name still
// leaves one usable, so a helper that spells a rejected name keeps its call
// unknown while the clean sibling of the same package keeps its bound.
func TestTableReadRejectsBrokenTypeNames(t *testing.T) {
	src := decl(
		"type W = uint8",
		"type Bad = int",
		"type Bad = string",
		tableReadTable,
		"func Faulty(x Bad) int { return int(len8tab[x]) }",
		"func Sound(x uint8) int { return int(len8tab[x]) }",
		"func UseFaulty(x Bad) int { return 8 - Faulty(x) }",
		"func UseSound(x uint8) int { return 8 - Sound(x) }",
	)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v\n  source: %s", report.TypeErrors, src)
	}
	if got := describeBound(declarationOf(t, report, "UseFaulty")); got != boundUnknown {
		t.Errorf("UseFaulty reports %s, want %s", got, boundUnknown)
	}
	if got := describeBound(declarationOf(t, report, "UseSound")); got != conditionalBound {
		t.Errorf("UseSound reports %s, want %s", got, conditionalBound)
	}
}

// TestTableReadSettlesWithTheWholeDirectory checks the synthetic mirror against
// the goal it was written for. The conversion assumptions the helpers carry are
// settled once the loader supplies the whole active set, so all four declarations
// report an established Θ(1) whose evidence names the checked set instead.
func TestTableReadSettlesWithTheWholeDirectory(t *testing.T) {
	loaded := directoryLoad(t, packageInput("bits.go", strings.Join([]string{
		tableReadTable, tableReadLen8, tableReadLen16, tableReadLead8, tableReadLead16,
	}, "\n\n")))
	report := directoryReport(t, loaded, "bits.go")
	for _, name := range []string{"Len8", "Len16", "LeadingZeros8", "LeadingZeros16"} {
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

// TestTableReadAcrossFiles holds the boundary the package index exists for: the
// helper and the caller live in different files, and neither the declaration order
// within a file nor the file order decides the verdict. The same caller alone,
// with no sibling in the selection, keeps the unknown it has today.
func TestTableReadAcrossFiles(t *testing.T) {
	helper := packageInput("a_table.go", tableReadTable+"\n\n"+tableReadLen16)
	caller := packageInput("b_calls.go", tableReadLead16)
	for _, order := range []string{"helper first", "caller first"} {
		files := []source.Snapshot{helper, caller}
		if order == "caller first" {
			files = []source.Snapshot{caller, helper}
		}
		discovered, set := syntax.DiscoverTogether(files)
		reports := packageReports(t, discovered, set)
		byFile := map[string]analysis.Report{}
		for _, report := range reports {
			byFile[strings.TrimSuffix(strings.TrimPrefix(report.Path, "/fixtures/"), ".go")] = report
		}
		if got := describeBound(declarationOf(t, byFile["b_calls"], "LeadingZeros16")); got != conditionalBound {
			t.Errorf("%s: LeadingZeros16 reports %s, want %s", order, got, conditionalBound)
		}
		if got := describeBound(declarationOf(t, byFile["a_table"], "Len16")); got != conditionalBound {
			t.Errorf("%s: Len16 reports %s, want %s", order, got, conditionalBound)
		}
	}
	// The same caller with no sibling in the selection has no helper to resolve.
	isolated, _ := analyzeSource(t, decl(tableReadLead16))
	result := declarationOf(t, isolated, "LeadingZeros16")
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("the isolated caller reports %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
	}
}

// TestTableReadChangedHelper keeps the proof where it belongs: the bound belongs
// to the helper's own declaration, so changing the helper without touching the
// caller takes the caller's bound with it and leaves the caller's own statements
// where the ordinary rules put them.
func TestTableReadChangedHelper(t *testing.T) {
	before := decl(tableReadTable, tableReadLen8, tableReadLead8)
	after := decl(tableReadTable,
		`func Len8(x uint8) int { n := 0; for i := 0; i < 4; i++ { n += int(len8tab[x]) }; return n }`,
		tableReadLead8)
	for _, tc := range []struct{ label, src, want string }{
		{"before", before, conditionalBound},
		{"after", after, boundUnknown},
	} {
		report, _ := analyzeSource(t, tc.src)
		if got := describeBound(declarationOf(t, report, "LeadingZeros8")); got != tc.want {
			t.Errorf("%s: LeadingZeros8 reports %s, want %s", tc.label, got, tc.want)
		}
		returned := wantResult(t, report, tc.src, analysis.TargetStatement, `return 8 - Len8(x)`)
		if got := describeBound(returned); got != tc.want {
			t.Errorf("%s: the return reports %s, want %s", tc.label, got, tc.want)
		}
		if returned.Space != nil || carriesAForeignFact(returned) {
			t.Errorf("%s: the return carries storage or a foreign fact: %+v", tc.label, returned)
		}
	}
}

// tableReadComposed holds the callers the shared completion premise reads beside a
// proved scan. `Len8` reads its four-element table at 9, which is outside it, so
// `Before` and `Chosen` each end the invocation before the scan runs and state no
// growing bound. `Added` is the weaker case: the source runs `Sum(x)` first, and `b`
// may be in range, so the read there need not end the invocation at all — the shared
// guard is conservative even there, and it keeps the control. `Plain` holds a plain
// leaf where the read sits and keeps the bound it earned.
const (
	tableReadBeforeScan = `func Before(x []int) int {
	_ = Len8(9)
	return Sum(x)
}`
	tableReadInArguments = `func Chosen(x []int) int { return Pair(Len8(9), Sum(x)) }`
	tableReadInOperand   = `func Added(x []int, b uint8) int { return Sum(x) + Len8(b) }`
	tableReadBesideLeaf  = `func Plain(x []int) int { return Pair(Leaf(2), Sum(x)) }`
	tableReadOverLength  = `func Read(x []int) int { return Len8(uint8(len(x))) + Sum(x) }`
)

// tableReadComposedSource joins the table helper, the shared composition helpers and
// one caller into one file.
func tableReadComposedSource(caller string) string {
	return decl(tableReadTable, tableReadLen8, compositionHelpers, caller)
}

// TestTableReadRefusesCompletionBesideAGrowingPart holds the line the composition
// premise draws over a proved table read. A bound states work every invocation pays
// for, and the read indexes a constant string at an index nothing here bounds, so a
// straight-line operation holding one beside a growing part states no growing bound —
// through a store before the scan, through an argument of a leaf and through one
// expression that holds both.
func TestTableReadRefusesCompletionBesideAGrowingPart(t *testing.T) {
	for _, tc := range []struct{ name, caller, anchor string }{
		{"a read stored before the scan", tableReadBeforeScan, "Before"},
		{"a read handed to a leaf beside the scan", tableReadInArguments, "Chosen"},
		{"a read added to the scan in one expression", tableReadInOperand, "Added"},
		{"a read over a length added to the scan", tableReadOverLength, "Read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := tableReadComposedSource(tc.caller)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("the fixture should be well typed, but is not: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, tc.anchor), "the operation may not run to completion")
		})
	}
}

// tableReadByteRead is the same read with neither the conversion nor the shadow premise:
// one element of a one-character constant string, read at a byte index.
const tableReadByteRead = `const tab = "a"

func Byte(b uint8) byte { return tab[b] }

func Hard(x []int) int { _ = Byte(2); return Sum(x) }`

// TestTableReadRefusesCompletionForAPlainByteRead holds the refusal where the fixture is
// plainest: the helper spells no conversion and no shadowed type, so no assumption can
// be the reason. The read is still the established constant it always was, and the
// completion premise still refuses to compose it with a growing part beside it.
func TestTableReadRefusesCompletionForAPlainByteRead(t *testing.T) {
	src := decl(tableReadByteRead, compositionHelpers)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture should be well typed, but is not: %v", report.TypeErrors)
	}
	called := wantResult(t, report, src, analysis.TargetExpression, "Byte(2)")
	if got := describeBound(called); got != establishedBound {
		t.Fatalf("the read is %s, want %s\n  reason: %s", got, establishedBound, called.Reason)
	}
	if !strings.Contains(called.Reason, tableReadCallReason) {
		t.Errorf("reason %q does not name %q", called.Reason, tableReadCallReason)
	}
	wantUnknown(t, declarationOf(t, report, "Hard"), "the operation may not run to completion")
}

// TestTableReadKeepsTheBoundsItEarned holds what the premise leaves standing beside the
// refusal. The read is still the constant per evaluation it always was, the scan is
// still the linear work it proved, and a plain leaf in the same place still composes
// that bound; only the operation holding both states nothing.
func TestTableReadKeepsTheBoundsItEarned(t *testing.T) {
	src := tableReadComposedSource(tableReadBeforeScan + "\n\n" + tableReadInOperand + "\n\n" + tableReadBesideLeaf)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture should be well typed, but is not: %v", report.TypeErrors)
	}
	wantComposition(t, "the control", declarationOf(t, report, "Plain"))
	invoked := wantResult(t, report, src, analysis.TargetExpression, "Len8(9)")
	if got := describeBound(invoked); got != conditionalBound {
		t.Errorf("the read is %s, want %s\n  reason: %s", got, conditionalBound, invoked.Reason)
	}
	wantComposition(t, "the scan", onlyResultAt(t, report, src, "Sum(x)", analysis.TargetExpression, "forwards"))
	wantUnknown(t, onlyResultAt(t, report, src, "Sum(x) + Len8(b)", analysis.TargetExpression,
		"the operation may not run to completion"), "the operation may not run to completion")
}

// TestTableReadRefusesCompletionAcrossFiles holds the same refusal where the chain
// crosses a file boundary. The helper and the caller sit in different files, and
// neither file order decides the verdict, because the chain settles by checker object
// once the whole selection is discovered.
func TestTableReadRefusesCompletionAcrossFiles(t *testing.T) {
	helpers := tableReadTable + "\n\n" + tableReadLen8 + "\n\n" + compositionHelpers
	callers := tableReadBeforeScan + "\n\n" + tableReadInArguments + "\n\n" + tableReadBesideLeaf
	for _, layout := range []struct{ name, first, second, selected string }{
		{"the helper leads the selection", helpers, callers, "b.go"},
		{"the caller leads the selection", callers, helpers, "a.go"},
	} {
		t.Run(layout.name, func(t *testing.T) {
			loaded := directoryLoad(t, packageInput("a.go", layout.first), packageInput("b.go", layout.second))
			report := directoryReport(t, loaded, layout.selected)
			if report.IllTyped {
				t.Fatalf("the fixture should be well typed, but is not: %v", report.TypeErrors)
			}
			for _, name := range []string{"Before", "Chosen"} {
				wantUnknown(t, declarationOf(t, report, name), "the operation may not run to completion")
			}
			wantComposition(t, "the control", declarationOf(t, report, "Plain"))
		})
	}
}

// TestTableReadProof checks what the proof says about the shape: it names the
// constant table and the shape of the helper's body, and it claims no scalar-leaf
// or word-transform wording, no index safety and no storage.
func TestTableReadProof(t *testing.T) {
	src := decl(tableReadTable, tableReadLen8, tableReadLead8)
	report, _ := analyzeSource(t, src)
	called := declarationOf(t, report, "Len8")
	if got := describeBound(called); got != conditionalBound {
		t.Fatalf("Len8 reports %s, want %s\n  reason: %s", got, conditionalBound, called.Reason)
	}
	// The proof rides on the call itself, so the caller's declaration keeps the
	// evidence of its own body and the call carries the rule's clauses.
	invoked := wantResult(t, report, src, analysis.TargetExpression, "Len8(x)")
	if got := describeBound(invoked); got != conditionalBound {
		t.Fatalf("the call reports %s, want %s\n  reason: %s", got, conditionalBound, invoked.Reason)
	}
	if !strings.Contains(invoked.Reason, tableReadCallReason) {
		t.Errorf("the call does not carry the rule's reason: %s", invoked.Reason)
	}
	proof := invoked.Reason + " " + strings.Join(invoked.Time.Evidence, " ")
	for _, phrase := range []string{tableReadCallClause, "constant string", "one fixed-width scalar argument",
		"reads at most one element", "Θ(1)", "the argument"} {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the proof lacks %q:\n%s", phrase, proof)
		}
	}
	for _, phrase := range []string{"scalar leaf", "unsigned word transform", "bounds safety", "space",
		"descriptor", "performs nothing else"} {
		if strings.Contains(proof, phrase) {
			t.Errorf("the proof carries %q:\n%s", phrase, proof)
		}
	}
}
