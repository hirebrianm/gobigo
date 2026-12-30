package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// structConstructorHeader holds the types the positive fixtures build. Every field
// of every type is a fixed-size scalar or descriptor, so all of them are within
// the rule whether the literal names the field or omits it.
const structConstructorHeader = `type Failure struct {
	Who   string
	Code  int
	Cause error
}
type Flag struct{ On bool }
type Box struct {
	Name string
	Tags []string
	Next *Flag
}
type Wide struct{ Total int64 }
type Rate struct{ Value float32 }
type OnOff bool
type Switch struct{ Active OnOff }
type Payload struct{ Data any }
`

// TestStructConstructorConditional covers the constructors the rule proves, none
// of them established: the full-key example over a string, an int and an error,
// an any parameter kept as the field's own interface value, the predeclared
// boolean example, a signed integer literal, partial literals that omit
// descriptor fields, and untyped literals the checker takes as the field's own
// type. Each fixture is well typed on its own, each proof is conditional on the
// storage precondition, carries evidence for the fixed initialization, and claims
// no space, and each return carries the same conditional bound.
func TestStructConstructorConditional(t *testing.T) {
	for _, tc := range []struct{ name, declaration string }{
		{"NewFailure", "func NewFailure(who string, code int, cause error) *Failure { return &Failure{Who: who, Code: code, Cause: cause} }"},
		{"Disabled", "func Disabled() *Flag { return &Flag{On: false} }"},
		{"Enabled", "func Enabled() *Flag { return &Flag{On: true} }"},
		{"Partial", "func Partial(who string) *Failure { return &Failure{Who: who} }"},
		{"Tagged", "func Tagged(name string, tags []string) *Box { return &Box{Name: name, Tags: tags} }"},
		{"Pinned", "func Pinned(flag *Flag) *Box { return &Box{Next: flag} }"},
		{"Totalled", "func Totalled() *Wide { return &Wide{Total: 5} }"},
		{"Negated", "func Negated() *Wide { return &Wide{Total: -5} }"},
		{"DefaultRate", "func DefaultRate() *Rate { return &Rate{Value: 0.5} }"},
		{"Switched", "func Switched(on OnOff) *Switch { return &Switch{Active: on} }"},
		{"Flipped", "func Flipped() *Switch { return &Switch{Active: true} }"},
		{"Packed", "func Packed(v any) *Payload { return &Payload{Data: v} }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(structConstructorHeader, tc.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, tc.name)
			if got := describeBound(result); got != conditionalBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
			}
			if result.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("certainty = %v, want conditional", result.Time.Certainty)
			}
			if len(result.Time.Assumptions) != 1 || !strings.Contains(result.Time.Assumptions[0], "obtaining storage") ||
				!strings.Contains(result.Time.Assumptions[0], "constant time") {
				t.Errorf("assumptions = %v, want the one storage precondition", result.Time.Assumptions)
			}
			if result.Space != nil || carriesAForeignFact(result) || len(result.Time.Evidence) == 0 {
				t.Errorf("carried facts or missing evidence: %+v", result)
			}
			joined := strings.Join(result.Time.Evidence, " ")
			for _, part := range []string{"no other work", "explicit key", "zero value",
				"fixed number of copies", "traverses none", "one pointer"} {
				if !strings.Contains(joined, part) {
					t.Errorf("evidence lacks %q: %s", part, joined)
				}
			}
			for _, forbidden := range []string{"allocat", "heap", "escap", "safety", "budget"} {
				if strings.Contains(joined+result.Reason, forbidden) {
					t.Errorf("proof claims %q: %s %s", forbidden, result.Reason, joined)
				}
			}
			statement := wantResult(t, report, src, analysis.TargetStatement, "return &")
			if got := describeBound(statement); got != conditionalBound {
				t.Errorf("return bound = %s, want %s\n  reason: %s", got, conditionalBound, statement.Reason)
			}
			if len(statement.Time.Assumptions) != 1 || carriesAForeignFact(statement) {
				t.Errorf("the return carries %+v", statement)
			}
		})
	}
}

// TestStructConstructorProofTargets pins where the proof lands and what each
// target says: the declaration and its one return each carry the conditional
// bound with their own wording and their own evidence storage, and no other
// target earns a bound.
func TestStructConstructorProofTargets(t *testing.T) {
	src := decl(structConstructorHeader, "func Disabled() *Flag { return &Flag{On: false} }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	fn := resultAt(t, report, src, "func Disabled")
	ret := resultAt(t, report, src, "return &Flag")
	for _, result := range []analysis.Result{fn, ret} {
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
			continue
		}
		if result.Time.Certainty != analysis.CertaintyConditional || len(result.Time.Assumptions) != 1 ||
			!strings.Contains(result.Time.Assumptions[0], "obtaining storage") {
			t.Errorf("certainty or assumptions wrong: %+v", result.Time)
		}
		if len(result.Time.Evidence) == 0 || result.Space != nil || carriesAForeignFact(result) {
			t.Errorf("carried facts or missing evidence: %+v", result)
		}
	}
	if !strings.Contains(fn.Reason, "keyed struct literal") {
		t.Errorf("declaration reason %q does not name the shape", fn.Reason)
	}
	if !strings.Contains(ret.Reason, "one pointer") {
		t.Errorf("return reason %q does not name the one pointer", ret.Reason)
	}
	if len(fn.Time.Evidence) == 0 || len(ret.Time.Evidence) == 0 {
		t.Error("a target carries no evidence")
	} else if fn.Reason == ret.Reason || &fn.Time.Evidence[0] == &ret.Time.Evidence[0] {
		t.Error("declaration and return share a reason or evidence storage")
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
}

// TestStructConstructorDescriptorClaims pins what the proof says about the data a
// descriptor field refers to. The literal copies the descriptors themselves and
// hands back one pointer; it claims no measure of the storage, no escape and no
// allocation, and it traverses none of the data behind a field.
func TestStructConstructorDescriptorClaims(t *testing.T) {
	src := decl(structConstructorHeader,
		"func Tagged(name string, tags []string) *Box { return &Box{Name: name, Tags: tags} }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, target := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetFunction, "func Tagged"},
		{analysis.TargetStatement, "return &Box"},
	} {
		result := wantResult(t, report, src, target.kind, target.anchor)
		if got := describeBound(result); got != conditionalBound {
			t.Fatalf("%s: bound = %s, want %s", target.anchor, got, conditionalBound)
		}
		if result.Space != nil || carriesAForeignFact(result) {
			t.Errorf("%s: carried a storage or foreign fact: %+v", target.anchor, result)
		}
		joined := strings.Join(result.Time.Evidence, " ")
		if !strings.Contains(joined, "traverses none of the data a field refers to") {
			t.Errorf("%s: evidence omits the traversal claim: %s", target.anchor, joined)
		}
		for _, forbidden := range []string{"allocat", "heap", "escap", "safety", "measure"} {
			if strings.Contains(joined+result.Reason, forbidden) {
				t.Errorf("%s: proof carries %q", target.anchor, forbidden)
			}
		}
	}
}

// TestStructConstructorPositional covers the positional literals the shared
// walker admits for the address rule: one is the former refusal fixture,
// supplying the single field of a one-field struct, and the other supplies
// every field of a three-field struct in declaration order, the last a signed
// integer literal. Each fixture is well typed on its own, and each proof lands
// on the declaration and its return as conditional on the one storage
// precondition, with evidence that says positional and declaration order and
// claims neither an explicit key nor a zero value. Both fixtures are also the
// paired positional descriptor constructor, so each declaration states the
// exact storage record and each return states none.
func TestStructConstructorPositional(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"Unkeyed", decl("type Box struct{ Name string }",
			"func Unkeyed(name string) *Box { return &Box{name} }")},
		{"Open", decl("type Text struct{ Source string; Offset int64; Previous int }",
			"func Open(s string) *Text { return &Text{s, 0, -1} }")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			fn := declarationOf(t, report, tc.name)
			ret := wantResult(t, report, tc.src, analysis.TargetStatement, "return &")
			for _, result := range []analysis.Result{fn, ret} {
				if got := describeBound(result); got != conditionalBound {
					t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
				}
				if result.Time.Certainty != analysis.CertaintyConditional || len(result.Time.Assumptions) != 1 ||
					!strings.Contains(result.Time.Assumptions[0], "obtaining storage") {
					t.Errorf("certainty or assumptions wrong: %+v", result.Time)
				}
				if len(result.Time.Evidence) == 0 {
					t.Errorf("missing evidence: %+v", result)
				}
				joined := strings.Join(result.Time.Evidence, " ")
				for _, part := range []string{"positional", "declaration order", "fixed number of copies",
					"traverses none"} {
					if !strings.Contains(joined, part) {
						t.Errorf("evidence lacks %q: %s", part, joined)
					}
				}
				for _, forbidden := range []string{"explicit key", "zero value", "omitted",
					"allocat", "heap", "escap", "safety", "budget"} {
					if strings.Contains(joined+result.Reason, forbidden) {
						t.Errorf("proof claims %q: %s %s", forbidden, result.Reason, joined)
					}
				}
			}
			// The paired descriptor constructor's record is the declaration's
			// alone: the helper checks it and the declaration's foreign facts,
			// and the return carries no fact of its own.
			wantDescriptorConstructorSpace(t, fn, tc.name)
			if carriesAForeignFact(ret) {
				t.Errorf("the return carries facts: %+v", ret)
			}
			if !strings.Contains(fn.Reason, "positional struct literal") {
				t.Errorf("declaration reason %q does not name the positional shape", fn.Reason)
			}
			if !strings.Contains(ret.Reason, "positional") || !strings.Contains(ret.Reason, "one pointer") {
				t.Errorf("return reason %q does not name the positional shape and its one pointer", ret.Reason)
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

// TestStructConstructorRefusals covers the well-typed near misses: the
// positional literals the walker cannot match against every field, values that
// are not the function's own parameters of the field's exact type, a method,
// and the signatures and result shapes the rule does not read. Each fixture is
// well typed on its own, so the refusals are the rule's, not the checker's.
func TestStructConstructorRefusals(t *testing.T) {
	const header = "type Box struct{ Name string }"
	for _, tc := range []struct{ name, src, anchor string }{
		{"positional blank field", decl("type Padded struct{ N int; _ int }",
			`func Pad(n int) *Padded { return &Padded{n, 2} }`), "func Pad"},
		{"positional field read", decl("type Box struct{ Name int64 }", "type Wide struct{ Total int64 }",
			`func Unkeyed(b *Box) *Wide { return &Wide{b.Name} }`), "func Unkeyed"},
		{"package variable", decl(header, `var who = "alpha"`,
			`func FromGlobal() *Box { return &Box{Name: who} }`), "func FromGlobal"},
		{"shadowing constant", decl(header, `const Name = "alpha"`,
			`func Shadowed() *Box { return &Box{Name: Name} }`), "func Shadowed"},
		{"shadowed true", decl("type Flag struct{ On bool }",
			`const true = false`, `func ShadowedTrue() *Flag { return &Flag{On: true} }`), "func ShadowedTrue"},
		{"shadowed false", decl("type Flag struct{ On bool }",
			`const false = true`, `func ShadowedFalse() *Flag { return &Flag{On: false} }`), "func ShadowedFalse"},
		{"field selector", decl(header, `func FromField(b *Box) *Box { return &Box{Name: b.Name} }`), "func FromField"},
		{"call result", decl(header, `func FromCall() *Box { return &Box{Name: label()} }`,
			`func label() string { return "x" }`), "func FromCall"},
		{"conversion", decl("type Counted struct{ Code int }",
			`func Converted(n int) *Counted { return &Counted{Code: int(n)} }`), "func Converted"},
		{"concatenated value", decl(header,
			`func Joined() *Box { return &Box{Name: "a" + "b"} }`), "func Joined"},
		{"predeclared nil", decl("type ErrBox struct{ Cause error }",
			`func NoCause() *ErrBox { return &ErrBox{Cause: nil} }`), "func NoCause"},
		{"widened interface", decl(
			"type Reader interface{ Read() }", "type FullReader interface{ Read(); Close() }",
			"type ReadBox struct{ R Reader }",
			`func Widened(fr FullReader) *ReadBox { return &ReadBox{R: fr} }`), "func Widened"},
		{"numeric literal into any", decl("type Payload struct{ Data any }",
			`func Boxed() *Payload { return &Payload{Data: 42} }`), "func Boxed"},
		{"boolean literal into any", decl("type Payload struct{ Data any }",
			`func Flagged() *Payload { return &Payload{Data: true} }`), "func Flagged"},
		{"string literal into any", decl("type Payload struct{ Data any }",
			`func Quoted() *Payload { return &Payload{Data: "x"} }`), "func Quoted"},
		{"int parameter into any", decl("type Payload struct{ Data any }",
			`func Wrapped(v int) *Payload { return &Payload{Data: v} }`), "func Wrapped"},
		{"method receiver", decl(header,
			`func (b *Box) With(name string) *Box { return &Box{Name: name} }`), "func (b *Box) With"},
		{"named result", decl("type Flag struct{ On bool }",
			`func Named() (out *Flag) { return &Flag{On: false} }`), "func Named"},
		{"two results", decl("type Flag struct{ On bool }",
			`func Two() (*Flag, error) { return &Flag{On: false}, nil }`), "func Two"},
		{"variadic parameter", decl(header,
			`func Varied(names ...string) *Box { return &Box{Name: names[0]} }`), "func Varied"},
		{"anonymous struct", `package demo

func Anon() *struct{ Name string } { return &struct{ Name string }{Name: "x"} }
`, "func Anon"},
		{"generic instantiation", decl("type Slot[T any] struct{ V T }",
			`func NewSlot(v int) *Slot[int] { return &Slot[int]{V: v} }`), "func NewSlot"},
		{"non-struct named type", decl("type Names []string",
			`func Made() *Names { return &Names{"a"} }`), "func Made"},
		{"named pointer result", decl(header, "type PtrBox *Box",
			`func Ptred() PtrBox { return &Box{Name: "x"} }`), "func Ptred"},
		{"array field omitted", decl("type Padded struct{ Name string; Data [8]byte }",
			`func Built(name string) *Padded { return &Padded{Name: name} }`), "func Built"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed: %v", report.TypeErrors)
			}
			wantNoCarriedFacts(t, wantAt(t, report, tc.src, analysis.TargetFunction, tc.anchor, boundUnknown))
		})
	}
}

// Both forms initialize the same fields. Only the pointer form requires
// the fixed-cost storage assumption.
func TestZeroValueConstruction(t *testing.T) {
	for _, tc := range []struct {
		name, src, fn, anchor string
		pointer               bool
	}{
		{"empty pointer", decl("type Box struct{ Name string }",
			"func Empty() *Box { return &Box{} }"), "Empty", "return &Box{}", true},
		{"empty value", decl("type Label struct{ Name string; Enabled bool }",
			"func Empty() Label { return Label{} }"), "Empty", "return Label{}", false},
		{"alias", decl("type State struct{ A, B int; Tags []string }", "type Alias = State",
			"func Default() State { return Alias{} }"), "Default", "return Alias{}", false},
		{"grouped fields", decl("type Counters struct{ Hits, Misses int }",
			"func Fresh() Counters { return Counters{} }"), "Fresh", "return Counters{}", false},
		{"fieldless value", decl("type Nothing struct{}",
			"func Bare() Nothing { return Nothing{} }"), "Bare", "return Nothing{}", false},
		{"fieldless pointer", decl("type Nothing struct{}",
			"func Bare() *Nothing { return &Nothing{} }"), "Bare", "return &Nothing{}", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			fn := declarationOf(t, report, tc.fn)
			ret := wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)
			want := conditionalBound
			if !tc.pointer {
				want = establishedBound
			}
			for _, result := range []analysis.Result{fn, ret} {
				if got := describeBound(result); got != want {
					t.Fatalf("bound = %s, want %s\n  reason: %s", got, want, result.Reason)
				}
				if tc.pointer {
					if result.Time.Certainty != analysis.CertaintyConditional || len(result.Time.Assumptions) != 1 ||
						!strings.Contains(result.Time.Assumptions[0], "obtaining storage") {
						t.Errorf("certainty or assumptions wrong: %+v", result.Time)
					}
				} else if result.Time.Certainty != analysis.CertaintyEstablished || len(result.Time.Assumptions) != 0 {
					t.Errorf("certainty or assumptions wrong: %+v", result.Time)
				}
				if result.Space != nil || carriesAForeignFact(result) || len(result.Time.Evidence) == 0 {
					t.Errorf("carried facts or missing evidence: %+v", result)
				}
				joined := strings.Join(result.Time.Evidence, " ")
				for _, part := range []string{"no other work", "supplies no element", "zero value",
					"fixed number of zero writes", "traverses none"} {
					if !strings.Contains(joined, part) {
						t.Errorf("evidence lacks %q: %s", part, joined)
					}
				}
				forbidden := []string{"allocat", "heap", "escap", "safety", "budget"}
				if !tc.pointer {
					forbidden = append(forbidden, "storage", "measure")
				}
				for _, word := range forbidden {
					if strings.Contains(joined+result.Reason, word) {
						t.Errorf("proof claims %q: %s %s", word, result.Reason, joined)
					}
				}
			}
			if len(fn.Time.Evidence) > 0 && len(ret.Time.Evidence) > 0 &&
				(fn.Reason == ret.Reason || &fn.Time.Evidence[0] == &ret.Time.Evidence[0]) {
				t.Error("declaration and return share a reason or evidence storage")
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
	for _, tc := range []struct{ name, src, anchor string }{
		{"array field", decl("type Padded struct{ Name string; Data [8]byte }",
			"func Built() Padded { return Padded{} }"), "func Built"},
		{"generic instantiation", decl("type Slot[T any] struct{ V T }",
			"func NewSlot() Slot[int] { return Slot[int]{} }"), "func NewSlot"},
		{"anonymous struct", "package demo\n\nfunc Anon() struct{} { return struct{}{} }\n", "func Anon"},
		{"named pointer result", decl("type Box struct{ Name string }", "type PtrBox *Box",
			"func Ptred() PtrBox { return &Box{} }"), "func Ptred"},
		{"parameter", decl("type Box struct{ Name string }",
			"func Filled(n int) Box { return Box{} }"), "func Filled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed: %v", report.TypeErrors)
			}
			result := wantResult(t, report, tc.src, analysis.TargetFunction, tc.anchor)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
			}
			wantNoCarriedFacts(t, result)
		})
	}
}

// TestStructConstructorMalformedSpecs keeps the checker's diagnostics apart from
// the rule's refusals: a spec the checker rejects still yields recovered fields,
// and the indexed diagnostic is what turns the proof away, with the declaration
// left unknown.
func TestStructConstructorMalformedSpecs(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"duplicate field", decl("type R struct{ Name string; X int; X string }",
			`func Build(name string) *R { return &R{Name: name} }`)},
		{"unresolved field type", decl("type R struct{ Name string; Bad Missing }",
			`func Build(name string) *R { return &R{Name: name} }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardIllTyped(t, tc.src, "Build")
		})
	}
}

// TestStructConstructorPackageOrder pins that the proof does not depend on
// declaration or file order: the type may follow the function in one file, or sit
// in a sibling that sorts before or after it. The checker sees the whole package
// at once, and the storage assumption keeps its wording in package mode.
func TestStructConstructorPackageOrder(t *testing.T) {
	const types = "type Flag struct{ On bool }"
	const use = "func Disabled() *Flag { return &Flag{On: false} }"
	single := "package demo\n\n" + use + "\n\n" + types + "\n"
	report, _ := analyzeSource(t, single)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	result := declarationOf(t, report, "Disabled")
	if got := describeBound(result); got != conditionalBound {
		t.Errorf("function before type: bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
	} else if len(result.Time.Assumptions) != 1 || !strings.Contains(result.Time.Assumptions[0], "obtaining storage") {
		t.Errorf("function before type: assumptions = %v", result.Time.Assumptions)
	}
	for _, order := range [][]source.Snapshot{
		{packageInput("a_use.go", use), packageInput("z_types.go", types)},
		{packageInput("z_types.go", types), packageInput("a_use.go", use)},
	} {
		files, set := syntax.DiscoverTogether(order)
		reports := packageReports(t, files, set)
		found := false
		for _, report := range reports {
			if report.IllTyped {
				t.Errorf("split package report %s is ill typed: %v", report.Path, report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Kind != analysis.TargetFunction || result.Name != "Disabled" {
					continue
				}
				found = true
				if got := describeBound(result); got != conditionalBound {
					t.Errorf("split package: bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
				}
				if len(result.Time.Assumptions) != 1 || !strings.Contains(result.Time.Assumptions[0], "obtaining storage") {
					t.Errorf("split package: assumptions = %v", result.Time.Assumptions)
				}
			}
		}
		if !found {
			t.Error("no Disabled result in the package reports")
		}
	}
}

const receiverConstructorHeader = `type Session struct {
	Token  string
	Parent *Session
}
type Handle struct{ Owner *Session }
type Label struct {
	Owner *Session
	Note  string
	On    bool
}
type Seat struct{ Owner Session }
type Blanket struct{ Owner any }
type Slot[T any] struct{ Value T }
`

// The pointer copy and return both depend on the same storage assumption.
func TestReceiverConstructorStoresReceiver(t *testing.T) {
	for _, tc := range []struct{ name, declaration, shape string }{
		{"Handle", "func (s *Session) Handle() *Handle { return &Handle{Owner: s} }", "keyed struct literal"},
		{"Labeled", "func (s *Session) Labeled(note string) *Label { return &Label{Owner: s, Note: note} }", "keyed struct literal"},
		{"Switched", "func (s *Session) Switched(on bool) *Label { return &Label{Owner: s, On: on} }", "keyed struct literal"},
		{"Placed", "func (s *Session) Placed(note string) *Label { return &Label{s, note, false} }", "positional struct literal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(receiverConstructorHeader, tc.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			fn := declarationOf(t, report, tc.name)
			ret := wantResult(t, report, src, analysis.TargetStatement, "return &")
			wanted := []string{"no other work", "stores the receiver", "fixed number of copies",
				"traverses none", "one pointer"}
			refused := []string{"allocat", "heap", "escap", "safety", "budget", "dereference"}
			if tc.shape == "keyed struct literal" {
				wanted = append(wanted, "explicit key", "zero value")
			} else {
				wanted = append(wanted, "positional", "declaration order")
				refused = append(refused, "explicit key", "zero value")
			}
			for _, result := range []analysis.Result{fn, ret} {
				if got := describeBound(result); got != conditionalBound {
					t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
				}
				if result.Time.Certainty != analysis.CertaintyConditional || len(result.Time.Assumptions) != 1 ||
					!strings.Contains(result.Time.Assumptions[0], "obtaining storage") {
					t.Errorf("certainty or assumptions wrong: %+v", result.Time)
				}
				if result.Space != nil || carriesAForeignFact(result) || len(result.Time.Evidence) == 0 {
					t.Errorf("carried facts or missing evidence: %+v", result)
				}
				joined := strings.Join(result.Time.Evidence, " ")
				for _, part := range wanted {
					if !strings.Contains(joined, part) {
						t.Errorf("evidence lacks %q: %s", part, joined)
					}
				}
				for _, forbidden := range refused {
					if strings.Contains(joined+result.Reason, forbidden) {
						t.Errorf("proof claims %q: %s %s", forbidden, result.Reason, joined)
					}
				}
			}
			if !strings.Contains(fn.Reason, tc.shape) {
				t.Errorf("declaration reason %q does not name the %s shape", fn.Reason, tc.shape)
			}
			if !strings.Contains(ret.Reason, "one pointer") {
				t.Errorf("return reason %q does not name the one pointer", ret.Reason)
			}
		})
	}
}

// Each refusal is valid Go. Only the constructor proof should fail.
func TestReceiverConstructorRefusals(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"receiver unread", decl(receiverConstructorHeader,
			`func (s *Session) Quiet(note string) *Label { return &Label{Note: note} }`), "func (s *Session) Quiet"},
		{"other pointer", decl(receiverConstructorHeader,
			`func (s *Session) Anchored(other *Session) *Handle { return &Handle{Owner: other} }`), "func (s *Session) Anchored"},
		{"boxing", decl(receiverConstructorHeader,
			`func (s *Session) Boxed() *Blanket { return &Blanket{Owner: s} }`), "func (s *Session) Boxed"},
		{"value receiver", decl(receiverConstructorHeader,
			`func (s Session) Seated() *Seat { return &Seat{Owner: s} }`), "func (s Session) Seated"},
		{"generic receiver", decl(receiverConstructorHeader,
			`func (s *Slot[T]) Packed(v T) *Slot[T] { return &Slot[T]{Value: v} }`), "func (s *Slot[T]) Packed"},
		{"receiver through a selector", decl(receiverConstructorHeader,
			`func (s *Session) Child() *Handle { return &Handle{Owner: s.Parent} }`), "func (s *Session) Child"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed: %v", report.TypeErrors)
			}
			wantNoCarriedFacts(t, wantAt(t, report, tc.src, analysis.TargetFunction, tc.anchor, boundUnknown))
		})
	}
}

// A recovered receiver type with a duplicate field cannot justify a bound.
func TestReceiverConstructorBrokenReceiverSpec(t *testing.T) {
	checkGuardIllTyped(t, decl(receiverConstructorHeader,
		"type Ruptured struct{ Name string; X int; X string }",
		"type Holds struct{ Owner *Ruptured }",
		"func (r *Ruptured) Held() *Holds { return &Holds{Owner: r} }"), "Held")
}
