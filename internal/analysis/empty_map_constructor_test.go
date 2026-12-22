package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// emptyMapConstructorHeader holds the types the positive fixtures build. Every
// map field is a fixed-size descriptor, so each struct is within the rule.
const emptyMapConstructorHeader = `type Examples struct {
	limit int
	seen  map[string]bool
}
type Group struct{ Name string }
type Registry struct {
	Size   int
	Labels map[string]*Group
}
type Seen struct {
	Flag   bool
	Index  map[int]string
	Count  map[int64]int64
	Nested map[string]map[string]int
}
type Grouped struct{ A, B int; Tags map[string]string }
`

// TestEmptyMapConstructorProof covers the constructors the extension proves:
// the two named examples over a boolean map and a pointer-group map, grouped
// field names, two empty map literals in one literal, a nested map value, a map
// parameter beside an empty map literal, and two map fields initialized side by
// side. Each fixture is well typed on its own. Every fixture admits at least one
// empty map literal, so each proof is conditional on the storage precondition
// and on the separate empty map initialization precondition, and lists both
// wordings. Each proof carries evidence for the fixed initialization and the
// zero-entry map work, and claims no space. Only the declaration and its return
// earn a bound.
func TestEmptyMapConstructorProof(t *testing.T) {
	for _, tc := range []struct{ name, declaration string }{
		{"New", "func New(limit int) *Examples { return &Examples{limit: limit, seen: map[string]bool{}} }"},
		{"Register", "func Register(size int) *Registry { return &Registry{Size: size, Labels: map[string]*Group{}} }"},
		{"Fresh", "func Fresh(n int) *Grouped { return &Grouped{A: n, Tags: map[string]string{}} }"},
		{"Both", "func Both(index map[int]string) *Seen { return &Seen{Index: index, Count: map[int64]int64{}} }"},
		{"BothMaps", "func BothMaps() *Seen { return &Seen{Index: map[int]string{}, Count: map[int64]int64{}} }"},
		{"Nested", "func Nested() *Seen { return &Seen{Nested: map[string]map[string]int{}} }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(emptyMapConstructorHeader, tc.declaration)
			checkFixtureClean(t, src)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			fn := declarationOf(t, report, tc.name)
			ret := wantResult(t, report, src, analysis.TargetStatement, "return &")
			for _, result := range []analysis.Result{fn, ret} {
				if got := describeBound(result); got != conditionalBound {
					t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
				}
				// Both targets carry the two independent preconditions: the
				// storage one and the empty map initialization one.
				if result.Time.Certainty != analysis.CertaintyConditional || len(result.Time.Assumptions) != 2 ||
					!strings.Contains(result.Time.Assumptions[0], "obtaining storage") ||
					!strings.Contains(result.Time.Assumptions[1], "initializing each empty map literal") {
					t.Errorf("certainty or assumptions wrong: %+v", result.Time)
				}
				if result.Space != nil || carriesAForeignFact(result) || len(result.Time.Evidence) == 0 {
					t.Errorf("carried facts or missing evidence: %+v", result)
				}
				joined := strings.Join(result.Time.Evidence, " ")
				for _, part := range []string{"no other work", "explicit key", "zero value",
					"fixed number of copies", "traverses none", "one pointer",
					"explicit empty map literal", "source fixes the number", "zero entries",
					"no insertion", "constant cost"} {
					if !strings.Contains(joined, part) {
						t.Errorf("evidence lacks %q: %s", part, joined)
					}
				}
				// "successful" belongs to the assumption, never to the evidence:
				// the proof names the cost it assumes and claims no outcome.
				for _, forbidden := range []string{"allocat", "heap", "escap", "safety", "budget", "measure", "successful"} {
					if strings.Contains(joined+result.Reason, forbidden) {
						t.Errorf("proof claims %q: %s %s", forbidden, result.Reason, joined)
					}
				}
			}
			if !strings.Contains(fn.Reason, "keyed struct literal") {
				t.Errorf("declaration reason %q does not name the keyed shape", fn.Reason)
			}
			if !strings.Contains(ret.Reason, "one pointer") {
				t.Errorf("return reason %q does not name the one pointer", ret.Reason)
			}
			supported := 0
			for _, result := range report.Results {
				if result.Supported() {
					supported++
				}
			}
			if supported != 2 {
				t.Errorf("%d supported results, want the declaration and its return:\n%s", supported, dumpResults(report))
			}
		})
	}
}

// TestEmptyMapConstructorScope covers the well-typed refusals: the positional,
// guarded and by-value shapes, a populated map, a make call, a named map
// literal, a boxing value, a method that stores its receiver, a generic and a
// blank function, and a two-statement body. Each fixture is well typed on its
// own, so the refusals are the rule's, not the checker's.
func TestEmptyMapConstructorScope(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"positional", decl("type Padded struct{ N int; Tags map[string]bool }",
			`func Pad(n int) *Padded { return &Padded{n, map[string]bool{}} }`), "func Pad"},
		{"populated", decl(emptyMapConstructorHeader,
			`func Seeded() *Examples { return &Examples{seen: map[string]bool{"x": true}} }`), "func Seeded"},
		{"make call", decl(emptyMapConstructorHeader,
			`func Built() *Examples { return &Examples{seen: make(map[string]bool)} }`), "func Built"},
		{"named map literal", decl("type Names map[string]bool", "type Tagged struct{ N Names }",
			`func Named() *Tagged { return &Tagged{N: Names{}} }`), "func Named"},
		{"mismatched map type", decl("type Names map[string]bool", "type Tagged struct{ N Names }",
			`func Mismatched() *Tagged { return &Tagged{N: map[string]bool{}} }`), "func Mismatched"},
		{"boxing value", decl("type Blanket struct{ Data any }",
			`func Wrapped() *Blanket { return &Blanket{Data: map[string]bool{}} }`), "func Wrapped"},
		{"method receiver", decl("type Pair struct{ Peer *Pair; Tags map[string]bool }",
			`func (p *Pair) Fresh() *Pair { return &Pair{Peer: p, Tags: map[string]bool{}} }`), "func (p *Pair) Fresh"},
		{"generic function", decl(emptyMapConstructorHeader,
			`func Generic[T any](v T) *Examples { return &Examples{seen: map[string]bool{}} }`), "func Generic"},
		{"blank name", decl(emptyMapConstructorHeader,
			`func _() *Examples { return &Examples{seen: map[string]bool{}} }`), "func _"},
		{"nil-guarded", decl(emptyMapConstructorHeader,
			`func Guarded(seed *Examples) *Examples {
	if seed == nil {
		return nil
	}
	return &Examples{seen: map[string]bool{}}
}`), "func Guarded"},
		{"by value", decl("type ExampleValue struct{ Limit int; Seen map[string]bool }",
			`func Project(limit int) ExampleValue { return ExampleValue{Limit: limit, Seen: map[string]bool{}} }`), "func Project"},
		{"two statements", decl(emptyMapConstructorHeader,
			`func Two(limit int) *Examples {
	seen := map[string]bool{}
	return &Examples{limit: limit, seen: seen}
}`), "func Two"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkFixtureClean(t, tc.src)
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed: %v", report.TypeErrors)
			}
			wantNoCarriedFacts(t, wantAt(t, report, tc.src, analysis.TargetFunction, tc.anchor, boundUnknown))
		})
	}
}

// The elided map literal never reaches the rule: the checker itself refuses a
// struct element without a type, so the literal's own type syntax is the only
// gate an elided or named spelling could ever face. The compiler's refusal is
// the first gate, not the only one, so the analyzer still reports the
// declaration and the rule claims no bound, no assumption and no space for it.
func TestEmptyMapConstructorElidedLiteral(t *testing.T) {
	src := decl(emptyMapConstructorHeader,
		`func Elided() *Examples { return &Examples{seen: {}} }`)
	checkFixtureIllTyped(t, src, "{}", "missing type in composite literal")
	report, _ := analyzeSource(t, src)
	declaration := declarationOf(t, report, "Elided")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
	wantNoCarriedFacts(t, declaration)
}
