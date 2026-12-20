package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// identityType is the acceptance shape: one locally defined struct with two
// string fields. The guarded function falls back from one field to the other.
const identityType = "type Identity struct{ Primary, Fallback string }"

// TestGuardedStructParameters covers the guard rule over fixed-cost named
// struct value parameters: the acceptance fallback, a scalar result, an alias
// and a defined type over the struct, descriptor fields, a method carrying a
// struct parameter, several struct parameters, an empty struct, and the
// assumptions a built-in or a nil test beside a struct parameter carries.
func TestGuardedStructParameters(t *testing.T) {
	for _, tc := range []struct {
		name, src, function, want string
		assumptions               int
	}{
		{"field fallback", decl(identityType,
			`func Preferred(id Identity) string { if id.Primary != "" { return id.Primary }; return id.Fallback }`,
		), "Preferred", establishedBound, 0},
		{"a scalar result", decl("type Grid struct{ X int }",
			`func Size(g Grid) int { if g.X > 0 { return 1 }; return 0 }`,
		), "Size", establishedBound, 0},
		{"an alias of the type", decl(identityType, "type ID = Identity",
			`func Preferred(id ID) string { if id.Primary != "" { return id.Primary }; return id.Fallback }`,
		), "Preferred", establishedBound, 0},
		{"a defined type over the struct", decl(identityType, "type ID Identity",
			`func Preferred(id ID) string { if id.Primary != "" { return id.Primary }; return id.Fallback }`,
		), "Preferred", establishedBound, 0},
		{"descriptor fields", decl("type Bag struct{ Name string; Items []int; Err error }",
			`func Head(b Bag) string { if b.Name == "" { return "none" }; return b.Name }`,
		), "Head", establishedBound, 0},
		{"a method with a struct parameter", decl(identityType, "type Box struct{ Label string }",
			`func (b Box) Preferred(id Identity) string { if id.Primary != "" { return id.Primary }; return id.Fallback }`,
		), "Preferred", establishedBound, 0},
		{"two struct parameters", decl(identityType,
			`func Prefer(a, b Identity) string { if a.Primary != "" { return a.Primary }; return b.Fallback }`,
		), "Prefer", establishedBound, 0},
		{"an empty struct", decl("type Mark struct{}",
			`func Stamp(m Mark, ok bool) string { if ok { return "yes" }; return "no" }`,
		), "Stamp", establishedBound, 0},
		{"a length assumption beside a struct", decl(identityType,
			`func Preferred(id Identity, xs []int) string { if len(xs) == 0 { return "none" }; return id.Fallback }`,
		), "Preferred", conditionalBound, 1},
		{"a nil assumption beside a struct", decl(identityType, "type Node struct{ next *Node }",
			`func Preferred(id Identity, p *Node) string { if p == nil { return "none" }; return id.Fallback }`,
		), "Preferred", conditionalBound, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedStructParametersRefusals covers the parameters and bodies the
// rule turns away beside a struct parameter. A pointer still owes its direct
// nil comparison — the rule must not admit one as a struct value — and the
// type must be a named local struct the checker accepted, with only
// fixed-size fields. A comparison of two variable-length strings and a body
// doing unsupported work keep the declaration unknown as well.
func TestGuardedStructParametersRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a pointer parameter without a nil test", "Preferred", decl(identityType, "type Node struct{ next *Node }",
			`func Preferred(id Identity, p *Node) string { if id.Primary != "" { return id.Primary }; return id.Fallback }`,
		)},
		{"an anonymous struct", "Anon", decl(
			`func Anon(p struct{ X int }) int { if p.X > 0 { return 1 }; return 0 }`,
		)},
		{"an instantiated generic struct", "Gen", decl("type Box[T any] struct{ V T }",
			`func Gen(b Box[int]) int { if b.V > 0 { return 1 }; return 0 }`,
		)},
		{"an array field", "Cells", decl("type Grid struct{ Cells [4]int }",
			`func Cells(g Grid) int { if g.Cells[0] > 0 { return 1 }; return 0 }`,
		)},
		{"an untouched array field", "Pick", decl("type Row struct{ Name string; Data [4]int }",
			`func Pick(r Row) string { if r.Name != "" { return r.Name }; return "none" }`,
		)},
		{"a nested struct field", "Wrap", decl("type Inner struct{ V int }", "type Outer struct{ In Inner }",
			`func Wrap(o Outer) int { if o.In.V > 0 { return 1 }; return 0 }`,
		)},
		{"an untouched nested struct field", "Wrap", decl("type Inner struct{ V int }", "type Outer struct{ Name string; In Inner }",
			`func Wrap(o Outer) string { if o.Name != "" { return o.Name }; return "none" }`,
		)},
		{"a function field", "Hook", decl("type Handler struct{ Fn func() }",
			`func Hook(h Handler, ok bool) int { if ok { return 1 }; return 0 }`,
		)},
		{"two variable-length strings", "Both", decl(identityType,
			`func Both(a, b Identity) string { if a.Primary == b.Fallback { return a.Primary }; return b.Fallback }`,
		)},
		{"an unresolved imported type", "Stamp", decl(`import "time"`,
			`func Stamp(t time.Time, ok bool) string { if ok { return "a" }; return "b" }`,
		)},
		{"unsupported work in an arm", "Opaq", decl(identityType, "var work func() string",
			`func Opaq(id Identity) string { if id.Primary != "" { return work() }; return id.Fallback }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedStructParametersIllTyped covers the malformed inputs: the type
// error is found first and every function result reports unknown.
func TestGuardedStructParametersIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, src, function string }{
		{"a condition comparing a string field to an int",
			decl(identityType, `func Bad(id Identity) string { if id.Primary == 0 { return "none" }; return id.Fallback }`),
			"Bad"},
		{"an arm returning an int",
			decl(identityType, `func Bad2(id Identity) string { if id.Primary != "" { return 0 }; return id.Fallback }`),
			"Bad2"},
		{"a missing field",
			decl("type Row struct{ Name string }",
				`func Bad3(r Row) string { if r.Nope == "" { return "none" }; return r.Name }`),
			"Bad3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardIllTyped(t, tc.src, tc.function)
		})
	}
}

// TestGuardedStructParametersEvidence checks what the proof says. A struct
// parameter names the fixed-size copy of its fields and never claims storage,
// retention or safety. A declaration without a struct parameter keeps the
// explanation it already had.
func TestGuardedStructParametersEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, src, function string
		required, forbidden []string
	}{
		{
			"a struct parameter",
			decl(identityType, `func Preferred(id Identity) string { if id.Primary != "" { return id.Primary }; return id.Fallback }`),
			"Preferred",
			[]string{"fixed-cost struct parameter", "source-fixed number of declared fields",
				"traverses none of the data", "Θ(1)"},
			[]string{"storage", "retention", "safe", "in bounds"},
		},
		{
			"two struct parameters",
			decl(identityType, `func Prefer(a, b Identity) string { if a.Primary != "" { return a.Primary }; return b.Fallback }`),
			"Prefer",
			[]string{"fixed-cost struct parameter", "Θ(1)"},
			[]string{"storage", "retention", "safe"},
		},
		{
			"an empty struct",
			decl("type Mark struct{}", `func Stamp(m Mark, ok bool) string { if ok { return "yes" }; return "no" }`),
			"Stamp",
			[]string{"fixed-cost struct parameter", "fixed-size value"},
			[]string{"storage", "retention", "safe"},
		},
		{
			"no struct parameter keeps the prior text",
			decl(`func Present(s string) (string, bool) { if s == "" { return "", false }; return s, true }`),
			"Present",
			[]string{"fixed-size descriptor"},
			[]string{"fixed-cost struct parameter", "struct parameter"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardProof(t, tc.src, tc.function, tc.required, tc.forbidden)
		})
	}
}

// TestGuardedStructParametersStateOneClause asserts the clause is stated once
// however many struct parameters the signature holds: every such parameter is
// copied the same fixed-cost way, and one clause covers them all.
func TestGuardedStructParametersStateOneClause(t *testing.T) {
	report, _ := analyzeSource(t, decl(identityType,
		`func Prefer(a, b, c Identity) string { if a.Primary != "" { return a.Primary }; return c.Fallback }`))
	if report.IllTyped {
		t.Fatalf("source is ill typed: %v", report.TypeErrors)
	}
	result := declarationOf(t, report, "Prefer")
	if !result.Time.Supported() {
		t.Fatalf("bound = %s, want a supported bound\n  reason: %s", describeBound(result), result.Reason)
	}
	proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
	if got := strings.Count(proof, "fixed-cost struct parameter"); got != 1 {
		t.Errorf("the clause appears %d times, want 1:\n%s", got, proof)
	}
}

// TestGuardedStructParametersKeepScope holds the line the declaration proof
// must not move: the guard statement and the returns keep the standalone
// results the ordinary rules give them.
func TestGuardedStructParametersKeepScope(t *testing.T) {
	src := decl(identityType,
		`func Preferred(id Identity) string { if id.Primary != "" { return id.Primary }; return id.Fallback }`)
	checkGuardScope(t, src, "Preferred", establishedBound, "if id.Primary", `return id.Primary`, "return id.Fallback")
}

// TestGuardedStructParametersInPackage covers the split selection: the struct
// types are declared in one file and the guarded functions in another, so the
// spec diagnostic must travel with the checked struct across the selection, in
// either sort order. A parameter of the valid sibling's type stays established,
// while the malformed spec leaves its own parameter unknown.
func TestGuardedStructParametersInPackage(t *testing.T) {
	const types = `type Broken struct{ Name string; X int; X string }

type Sibling struct{ Name string }
`
	const uses = `func Tag(b Broken) string { if b.Name == "" { return "none" }; return b.Name }
func Label(s Sibling) string { if s.Name == "" { return "none" }; return s.Name }
`
	for _, tc := range []struct {
		name, typeFile, useFile string
		reverse                 bool
	}{
		{"types sorted first", "a_types.go", "z_uses.go", false},
		{"types sorted last", "z_types.go", "a_uses.go", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshots := []source.Snapshot{
				packageInput(tc.typeFile, types),
				packageInput(tc.useFile, uses),
			}
			typeIdx, useIdx := 0, 1
			if tc.reverse {
				snapshots[0], snapshots[1] = snapshots[1], snapshots[0]
				typeIdx, useIdx = 1, 0
			}
			files, set := syntax.DiscoverTogether(snapshots)
			reports := packageReports(t, files, set)
			if !reports[typeIdx].IllTyped {
				t.Fatalf("%s is well typed: %v", tc.typeFile, reports[typeIdx].TypeErrors)
			}
			// Field names are redacted from the sanitized type errors, so
			// the duplicate X fields of Broken are asserted by location:
			// both X occurrences are on line 2, at columns 34 and 41.
			diag := strings.Join(reports[typeIdx].TypeErrors, "\n")
			for _, wantDiag := range []string{"line 2, column 34:", "line 2, column 41:"} {
				if !strings.Contains(diag, wantDiag) {
					t.Fatalf("%s diagnostic does not report %s: %s", tc.typeFile, wantDiag, diag)
				}
			}
			if reports[useIdx].IllTyped {
				t.Fatalf("%s reports errors of its own: %v", tc.useFile, reports[useIdx].TypeErrors)
			}
			src := "package p\n" + uses + "\n"
			wantNoCarriedFacts(t, wantAt(t, reports[useIdx], src, analysis.TargetFunction, "func Tag", boundUnknown))
			wantAt(t, reports[useIdx], src, analysis.TargetFunction, "func Label", establishedBound)
		})
	}
}
