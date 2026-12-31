package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// forwardClaim is the phrase one forward's declaration reason states, and what
// every refusal row below reads to tell that the rule never claimed it.
const forwardClaim = "makes one direct call to the proved method"

// packageLenShadow is the len precondition restated for a package selection, the
// wording scopeBuiltInAssumptions gives the assumption a mirrored bound carries.
const packageLenShadow = "no unchecked source shadows the built-in slice length operation"

// forwardModel is the shape the single-file and package fixtures share: one field
// getter, one guard over the built-in slice length, and the package variable both
// wrapper forms read through.
const forwardModel = `type FlagSet struct {
	parsed bool
	args   []string
}

func (f *FlagSet) Parsed() bool { return f.parsed }

func (f *FlagSet) Arg(i int) string {
	if i < 0 || i >= len(f.args) {
		return ""
	}
	return f.args[i]
}

var CommandLine = &FlagSet{}`

// forwardFixture is the supported shape in every form the rule admits: a package
// variable receiver over a field getter, a parameter holding a pointer, a by-value
// fixed-cost struct receiver, the caller's own receiver, and a conditional callee
// over the built-in slice length whose single assumption the wrapper mirrors.
const forwardFixture = "package demo\n\n" + forwardModel + `

func Parsed() bool { return CommandLine.Parsed() }

func Arg(i int) string { return CommandLine.Arg(i) }

func ViaParam(a *FlagSet) bool { return a.Parsed() }

type S struct{ n int }

func (s S) N() int { return s.n }

func Read(s S) int { return s.N() }

func (f *FlagSet) WasParsed() bool { return f.Parsed() }

type Limiter struct{ lo int }

func (l *Limiter) Pick(i int) int { if i < l.lo { return l.lo }; return i }

var limiter = &Limiter{}

func PickVia(i int) int { return limiter.Pick(i) }
`

// TestMethodForwardCoversTheSupportedShapes covers every admitted receiver form in
// both scopes the rule records, and the one conditional callee keeps exactly the
// assumption it carries: the checker holds the callee and the receiver as one object
// and one type, the callee's own bound is proved and indexed under one canonical
// slot, and the wrapper performs no other work. The rule proves a caller and changes
// no callee.
func TestMethodForwardCoversTheSupportedShapes(t *testing.T) {
	report, _ := analyzeSource(t, forwardFixture)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, anchor := range []string{
		"func Parsed() bool { return CommandLine.Parsed() }",
		"func ViaParam(a *FlagSet) bool { return a.Parsed() }",
		"func Read(s S) int { return s.N() }",
		"func (f *FlagSet) WasParsed() bool { return f.Parsed() }",
		"func PickVia(i int) int { return limiter.Pick(i) }",
	} {
		result := onlyResultAt(t, report, forwardFixture, anchor, analysis.TargetFunction, "")
		if got := describeBound(result); got != establishedBound {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", anchor, got, establishedBound, result.Reason)
		}
		if !strings.Contains(result.Reason, forwardClaim) {
			t.Errorf("%s: reason %q does not state the forward", anchor, result.Reason)
		}
		if carriesAForeignFact(result) || result.Space != nil {
			t.Errorf("%s: the forward earned a measure it does not claim", anchor)
		}
		if len(result.Time.Assumptions) != 0 {
			t.Errorf("%s: an established bound carries assumptions: %v", anchor, result.Time.Assumptions)
		}
	}
	parsed := onlyResultAt(t, report, forwardFixture,
		"func Parsed() bool { return CommandLine.Parsed() }", analysis.TargetFunction, "")
	joined := strings.Join(parsed.Time.Evidence, " ")
	for _, clause := range []string{
		"the method object this file declares as Parsed",
		"initialization happens during package initialization",
		"nothing traverses the value the variable refers to",
		"one bounded guard or one direct field getter",
	} {
		if !strings.Contains(joined, clause) {
			t.Errorf("the forward evidence lacks %q: %q", clause, joined)
		}
	}
	// The declaration, its sole return and the call each carry the claim over the
	// same single bound, and each states its own reason.
	returned := onlyResultAt(t, report, forwardFixture, "return CommandLine.Parsed()",
		analysis.TargetStatement, "")
	called := onlyResultAt(t, report, forwardFixture, "CommandLine.Parsed()",
		analysis.TargetExpression, "")
	if got := describeBound(returned); got != establishedBound {
		t.Errorf("the return is %s, want %s", got, establishedBound)
	}
	if !strings.Contains(returned.Reason, "hands back the fixed-size result") {
		t.Errorf("the return reason %q does not state what it does", returned.Reason)
	}
	if got := describeBound(called); got != establishedBound {
		t.Errorf("the call is %s, want %s", got, establishedBound)
	}
	if !strings.Contains(called.Reason, "whose own inclusive cost is Θ(1)") {
		t.Errorf("the call reason %q does not mirror the callee", called.Reason)
	}
	if returned.Reason == parsed.Reason || returned.Reason == called.Reason {
		t.Error("the forward shares one reason across its three targets")
	}
	// The conditional wrapper mirrors the callee's single built-in precondition
	// exactly, and the callee keeps the bound it already carried.
	arg := onlyResultAt(t, report, forwardFixture,
		"func Arg(i int) string { return CommandLine.Arg(i) }", analysis.TargetFunction, "")
	if got := describeBound(arg); got != conditionalBound {
		t.Errorf("func Arg is %s, want %s\n  reason: %s", got, conditionalBound, arg.Reason)
	}
	if want := []string{lenAssumption}; !slices.Equal(arg.Time.Assumptions, want) {
		t.Errorf("func Arg assumptions = %q, want %q", arg.Time.Assumptions, want)
	}
	if got := describeBound(onlyResultAt(t, report, forwardFixture,
		"func (f *FlagSet) Arg(i int) string {", analysis.TargetFunction, "")); got != conditionalBound {
		t.Errorf("the callee method Arg is %s, want %s", got, conditionalBound)
	}
	for _, anchor := range []string{
		"func (f *FlagSet) Parsed() bool { return f.parsed }",
		"func (s S) N() int { return s.n }",
		"func (l *Limiter) Pick(i int) int { if i < l.lo { return l.lo }; return i }",
	} {
		if got := describeBound(onlyResultAt(t, report, forwardFixture, anchor, analysis.TargetFunction, "")); got != establishedBound {
			t.Errorf("%s: the callee is %s, want %s", anchor, got, establishedBound)
		}
	}
}

// forwardBase holds the declarations every refusal row shares: the model the
// supported shapes are proved over, plus one opaque call this rule refuses to
// follow.
var forwardBase = []string{forwardModel, "func opaque(n int) int { total := n; return total }"}

// TestMethodForwardRefusals holds the near misses the checker accepts. Each row
// breaks exactly one premise, so the caller keeps the bound the ordinary rules give
// it and the rule's claim never appears, and a row that names a callee holds it at
// the bound its own declaration earns.
func TestMethodForwardRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, extra, caller, callee string
	}{
		{"a second statement", "func P2() bool { ok := CommandLine.Parsed(); return ok }", "func P2", ""},
		{"a named result", "func ParsedNamed() (out bool) { return CommandLine.Parsed() }", "func ParsedNamed", ""},
		{"a self-call", "func (f *FlagSet) Again() bool { return f.Again() }", "func (f *FlagSet) Again", ""},
		{
			"a wrapper of a wrapper",
			"func (f *FlagSet) P3() bool { return f.P2() }\n\n" +
				"func (f *FlagSet) P2() bool { return f.Parsed() }",
			"func (f *FlagSet) P3", "func (f *FlagSet) P2",
		},
		{
			"an opaque argument",
			"func (f *FlagSet) extra(i int) int { if i < 0 { return 0 }; return i }\n\n" +
				"func Wrap(i int) int { return CommandLine.extra(opaque(i)) }",
			"func Wrap", "func (f *FlagSet) extra",
		},
		{"a local receiver", "func Local() bool { fs := &FlagSet{}; return fs.Parsed() }", "func Local", ""},
		{
			"a promoted receiver",
			"type Inner struct{ n int }\n\nfunc (i Inner) Get() int { return i.n }\n\n" +
				"type Outer struct{ Inner }\n\nfunc (o Outer) Read2() int { return o.Get() }",
			"func (o Outer) Read2", "",
		},
		{
			"an interface selection",
			"type Reader interface{ Read2() int }\n\nfunc ViaIface(r Reader) int { return r.Read2() }",
			"func ViaIface", "",
		},
		{"a variadic caller", "func ParsedV(names ...string) bool { return CommandLine.Parsed() }",
			"func ParsedV", ""},
		{"an anonymous parameter", "func ParsedA(*FlagSet) bool { return CommandLine.Parsed() }",
			"func ParsedA", ""},
		// A slice of pointers passes the caller's own parameter gate, so the
		// index expression is what refuses this receiver.
		{"a receiver that is an index expression",
			"func ReadArr(arr []*FlagSet) bool { return arr[0].Parsed() }", "func ReadArr", ""},
		// A method caller hands over its own receiver too, and a generic or array
		// receiver states no fixed-cost copy.
		{"a generic receiver", "type G[T any] struct{ x T }\n\n" +
			"func (g G[T]) Ignored() bool { return CommandLine.Parsed() }", "func (g G[T]) Ignored", ""},
		{"an array receiver", "type Big [100]FlagSet\n\n" +
			"func (g Big) Wrap() bool { return CommandLine.Parsed() }", "func (g Big) Wrap", ""},
		// The getter has to read the callee's own receiver field: a read of
		// another variable is a getter of something the forward never hands over.
		{"a getter of another variable",
			"var other = &FlagSet{}\n\nfunc (f *FlagSet) Elsewhere() bool { return other.parsed }\n\n" +
				"func Via() bool { return CommandLine.Elsewhere() }",
			"func Via", ""},
		// A real sibling declaration shadows the built-in, so the model's guard
		// states no bound and no assumption travels with it.
		{"a sibling len shadow",
			"func len(xs []string) int { return 0 }\n\n" +
				"func Arg(i int) string { return CommandLine.Arg(i) }",
			"func Arg", ""},
		{
			"a growing callee",
			"func (f *FlagSet) Each(xs []int) int { total := 0; for _, v := range xs { total += v }; return total }\n\n" +
				"func ViaGrow(xs []int) int { return CommandLine.Each(xs) }",
			"func ViaGrow", "func (f *FlagSet) Each",
		},
		{
			"a result the hop would have to reshape",
			"type Holder struct{ xs []int }\n\nfunc (h *Holder) All() []int { return h.xs }\n\n" +
				"var holder = &Holder{}\n\nfunc ReadAll() []int { return holder.All() }",
			"func ReadAll", "func (h *Holder) All",
		},
		// A target is a struct method with scalar parameters: a scalar receiver
		// states the width of a value the call already copies, and a parameter
		// outside the scalar subset admits an implicit conversion the hop never
		// performs.
		{"a scalar receiver target",
			"type Meter int\n\nfunc (m Meter) In(x int) int { if x < 0 { return 0 }; return x }\n\n" +
				"func Metered(m Meter, x int) int { return m.In(x) }",
			"func Metered", ""},
		{"an implicit conversion in the arguments",
			"func (f *FlagSet) ReadI(x any) bool { return f.parsed }\n\n" +
				"func FromInt(i int) bool { return CommandLine.ReadI(i) }",
			"func FromInt", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(append(slices.Clone(forwardBase), tc.extra)...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			caller := onlyResultAt(t, report, src, tc.caller, analysis.TargetFunction, "")
			if caller.Time.Supported() {
				t.Errorf("claimed as %s, want unknown\n  reason: %s", describeBound(caller), caller.Reason)
			}
			if strings.Contains(caller.Reason, forwardClaim) {
				t.Errorf("the rule claims a refusal: %s", caller.Reason)
			}
			if tc.callee == "" {
				return
			}
			callee := onlyResultAt(t, report, src, tc.callee, analysis.TargetFunction, "")
			if !callee.Time.Supported() {
				t.Errorf("the callee %s lost its own bound: %s", tc.callee, callee.Reason)
			}
		})
	}
}

// TestMethodForwardRefusesDuplicateIdentity holds the ways a name stops standing
// for one method or one sound storage. In each case the wrapper stays unknown and
// whatever the checker left the other declaration keeps its own bound.
func TestMethodForwardRefusesDuplicateIdentity(t *testing.T) {
	t.Run("a two-claimant slot", func(t *testing.T) {
		const src = `package demo

type Box struct{ flag bool }

func (b *Box) Read() bool { return b.flag }

type Alias = Box

func (a Alias) Read() bool { return a.flag }

type Healthy struct{ flag bool }

func (h *Healthy) Read() bool { return h.flag }

var good = &Healthy{}
var box = &Box{}
var alias Alias

func ReadGood() bool { return good.Read() }

func ViaBox() bool { return box.Read() }

func ViaAlias() bool { return alias.Read() }
`
		report, _ := analyzeSource(t, src)
		if !report.IllTyped || len(report.TypeErrors) != 1 {
			t.Fatalf("want exactly the duplicate method diagnostic, got %v", report.TypeErrors)
		}
		// In source order: both claimants of the contested slot keep the shared
		// identity refusal — the checker reports the redeclared method at the
		// alias claim only, and a proof over Box's own clean copy would claim a
		// method no call can rely on — and the healthy type keeps its getter.
		var reads []analysis.Result
		for _, result := range report.Results {
			if result.Kind == analysis.TargetFunction && result.Name == "Read" {
				reads = append(reads, result)
			}
		}
		if len(reads) != 3 {
			t.Fatalf("the report holds %d Read declarations, want 3:\n%s", len(reads), dumpResults(report))
		}
		for index, want := range []string{boundUnknown, boundUnknown, establishedBound} {
			if got := describeBound(reads[index]); got != want {
				t.Errorf("Read declaration %d is %s, want %s\n  reason: %s", index, got, want, reads[index].Reason)
			}
		}
		for index, result := range reads[:2] {
			if !strings.Contains(result.Reason, contestedIdentity) {
				t.Errorf("Read declaration %d reason %q does not state the shared identity refusal",
					index, result.Reason)
			}
		}
		for _, name := range []string{"ViaBox", "ViaAlias"} {
			result := declarationOf(t, report, name)
			if result.Time.Supported() || strings.Contains(result.Reason, forwardClaim) {
				t.Errorf("func %s is claimed as %s over a spoiled slot: %s",
					name, describeBound(result), result.Reason)
			}
		}
		if got := describeBound(declarationOf(t, report, "ReadGood")); got != establishedBound {
			t.Errorf("func ReadGood is %s, want %s", got, establishedBound)
		}
	})
	t.Run("a duplicated caller method", func(t *testing.T) {
		src := decl("type Box struct{ flag bool }", "var B *Box",
			"func (b *Box) Get() bool { return b.flag }",
			"func (b *Box) Check() bool { return b.Get() }",
			"func (b *Box) Check() bool { return b.Get() }")
		report, _ := analyzeSource(t, src)
		var checks []analysis.Result
		for _, result := range report.Results {
			if result.Kind == analysis.TargetFunction && result.Name == "Check" {
				checks = append(checks, result)
			}
		}
		if len(checks) != 2 {
			t.Fatalf("the report holds %d Check declarations, want 2:\n%s", len(checks), dumpResults(report))
		}
		// One name over one receiver, stated twice: neither copy is one method, so
		// neither forwards and the callee keeps the bound its own declaration earns.
		for index, result := range checks {
			if result.Time.Supported() || strings.Contains(result.Reason, forwardClaim) {
				t.Errorf("Check declaration %d is claimed as %s: %s",
					index, describeBound(result), result.Reason)
			}
		}
		if got := describeBound(declarationOf(t, report, "Get")); got != establishedBound {
			t.Errorf("the callee is %s, want %s", got, establishedBound)
		}
	})
	t.Run("a duplicated receiver variable", func(t *testing.T) {
		src := decl("type FlagSet struct{ parsed bool }",
			"func (f *FlagSet) Parsed() bool { return f.parsed }",
			"var CommandLine = &FlagSet{}", "var CommandLine = &FlagSet{}",
			"func Parsed() bool { return CommandLine.Parsed() }")
		report, _ := analyzeSource(t, src)
		var parsed []analysis.Result
		for _, result := range report.Results {
			if result.Kind == analysis.TargetFunction && result.Name == "Parsed" {
				parsed = append(parsed, result)
			}
		}
		if len(parsed) != 2 {
			t.Fatalf("the report holds %d Parsed declarations, want 2:\n%s", len(parsed), dumpResults(report))
		}
		if got := describeBound(parsed[0]); got != establishedBound {
			t.Errorf("the method is %s, want %s", got, establishedBound)
		}
		if got := describeBound(parsed[1]); got != boundUnknown {
			t.Errorf("the wrapper is %s, want unknown\n  reason: %s", got, parsed[1].Reason)
		}
	})
	t.Run("a broken field type", func(t *testing.T) {
		// The receiver's field spells a name the checker rejected, so the storage
		// the callee reads is not one this rule may read, while the healthy getter
		// over the same pointer reads only an int and keeps its proof. The sound
		// alias half is the control: the same wrappers are proved without it.
		for _, alias := range []string{"type Strings = []string\n\ntype Strings = int\n\n",
			"type Strings = []string\n\n"} {
			src := decl("type FlagSet struct{ parsed bool }",
				"func (f *FlagSet) Parsed() bool { return f.parsed }", alias,
				"type Box struct{ v int; data Strings }",
				"func (b *Box) At(i int) string {\n"+
					"\tif i < 0 || i >= len(b.data) { return \"\" }\n\treturn b.data[i]\n}",
				"func (b *Box) Val() int { return b.v }",
				"var box = &Box{}",
				"func ReadAt(i int) string { return box.At(i) }",
				"func ReadValue() int { return box.Val() }",
				// A by-value getter and the wrapper that forwards through it copy
				// every declared field, so both hand over the broken one even
				// though neither reads it.
				"func (b Box) Pick() int { return b.v }",
				"func CopyVal(b Box) int { return b.Pick() }")
			report, _ := analyzeSource(t, src)
			broken := strings.Count(alias, "type Strings") == 2
			if broken != report.IllTyped {
				t.Fatalf("the checker's verdict on %q is %v, want %v: %s", alias, report.IllTyped, broken, src)
			}
			// The field getter over the same pointer is proved either way, and the
			// wrapper over it keeps that proof.
			if got := describeBound(declarationOf(t, report, "Val")); got != establishedBound {
				t.Errorf("the healthy callee is %s, want %s\n  reason: %s", got, establishedBound,
					declarationOf(t, report, "Val").Reason)
			}
			if got := describeBound(declarationOf(t, report, "ReadValue")); got != establishedBound {
				t.Errorf("the healthy wrapper is %s, want %s\n  reason: %s", got, establishedBound,
					declarationOf(t, report, "ReadValue").Reason)
			}
			if !broken {
				for _, clean := range []struct{ name, bound string }{
					{"ReadAt", conditionalBound}, {"CopyVal", establishedBound},
				} {
					if got := describeBound(declarationOf(t, report, clean.name)); got != clean.bound {
						t.Errorf("the clean wrapper %s is %s, want %s\n  reason: %s", clean.name, got, clean.bound,
							declarationOf(t, report, clean.name).Reason)
					}
				}
				continue
			}
			for _, name := range []string{"ReadAt", "CopyVal"} {
				if result := declarationOf(t, report, name); result.Time.Supported() {
					t.Errorf("the broken wrapper %s is claimed as %s, want unknown\n  reason: %s",
						name, describeBound(result), result.Reason)
				}
			}
		}
	})
	t.Run("a broken dependency", func(t *testing.T) {
		// Box is declared twice over, so the checker rejects the name while go/types
		// still holds a usable object for it. The shared premise withholds the
		// callee's bound, and the slot index records no forward for a callee it
		// refuses, so the forward over the pointer declines with it. The control
		// removes only the rival declaration and keeps both.
		src := decl("type Box struct{ flag bool }", "type Box int",
			"func (b *Box) Read() bool { return b.flag }",
			"var CommandLine = &Box{}", "func ReadBox() bool { return CommandLine.Read() }")
		report, _ := analyzeSource(t, src)
		callee := declarationOf(t, report, "Read")
		if got := describeBound(callee); got != boundUnknown {
			t.Errorf("the callee is %s, want %s\n  reason: %s", got, boundUnknown, callee.Reason)
		} else if !strings.Contains(callee.Reason, rejectedDependency) {
			t.Errorf("the callee reason %q does not state the shared premise's refusal", callee.Reason)
		}
		if result := declarationOf(t, report, "ReadBox"); result.Time.Supported() {
			t.Errorf("the forward is claimed as %s, want unknown\n  reason: %s",
				describeBound(result), result.Reason)
		}
		single, _ := analyzeSource(t, decl("type Box struct{ flag bool }",
			"func (b *Box) Read() bool { return b.flag }",
			"var CommandLine = &Box{}", "func ReadBox() bool { return CommandLine.Read() }"))
		for _, name := range []string{"Read", "ReadBox"} {
			result := declarationOf(t, single, name)
			if got := describeBound(result); got != establishedBound {
				t.Errorf("without the rival, %s is %s, want %s\n  reason: %s", name, got,
					establishedBound, result.Reason)
			}
		}
	})
}

// contestedIdentity is the phrase one claimant of a contested slot states.
const contestedIdentity = "answers to no one method"

// identityModel declares one name over one receiver's type, a healthy sibling
// getter over the same receiver, a forward over the contested name, and one
// same-named method of another type with its own forward, so a refusal that
// overreached would cost a bound below.
const identityModel = `type T struct{ A int; B []int }

func (t *T) N() int { return t.A }

func (t *T) Good() int { return t.A }

func Forward(t *T) int { return t.N() }

type U struct{ A int }

func (u U) N() int { return u.A }

func ViaU(u U) int { return u.N() }`

// identityRival is the second declaration of the contested name over the same
// receiver's type, its body a growing scan the first copy never performs.
const identityRival = "func (t *T) N() int { s := 0; for _, v := range t.B { s += v }; return s }"

// genericModel and genericRival declare one name over one generic receiver twice
// over, the second spelling its receiver with a type argument of its own, so the
// slot has to key the origin and not the spelling. `T[string]` here restates the
// receiver's type parameter list under the name string; it instantiates nothing.
// No rule admits a generic receiver, and Good states the bound the ordinary rules
// give one.
const genericModel = `type T[B any] struct{ B int }

func (t *T[B]) N() int { return 1 }

func (t *T[B]) Good() int { return 1 }`

const genericRival = "func (t T[string]) N() int { return 2 }"

// identityWant is one function declaration of a selection and what it has to
// carry: its name, its bound, and a phrase its reason has to state, empty when the
// bound alone is the claim. packageReports hands the reports back in input order
// and each report holds its results in source order, so the tables below read
// declaration by declaration and a declaration the rule drops, renames or moves
// fails beside a verdict it gets wrong.
type identityWant struct{ name, bound, reason string }

// wantIdentity holds one selection against its hand-stated table of function
// declarations, and against the duplicate method diagnostic the checker reports
// exactly once for it.
func wantIdentity(t *testing.T, reports []analysis.Report, want []identityWant) {
	t.Helper()
	var got []analysis.Result
	diagnostics := 0
	for _, report := range reports {
		diagnostics += len(report.TypeErrors)
		for _, result := range report.Results {
			if result.Kind == analysis.TargetFunction {
				got = append(got, result)
			}
		}
	}
	if len(got) != len(want) {
		for _, report := range reports {
			t.Logf("%s:\n%s", report.Path, dumpResults(report))
		}
		t.Fatalf("the selection declares %d functions, want %d", len(got), len(want))
	}
	for index, expected := range want {
		result := got[index]
		if result.Name != expected.name {
			t.Errorf("declaration %d is %s, want %s", index, result.Name, expected.name)
			continue
		}
		if describeBound(result) != expected.bound {
			t.Errorf("%s is %s, want %s\n  reason: %s", expected.name, describeBound(result),
				expected.bound, result.Reason)
		}
		if expected.reason != "" && !strings.Contains(result.Reason, expected.reason) {
			t.Errorf("%s reason %q does not state %q", expected.name, result.Reason, expected.reason)
		}
		if expected.bound == boundUnknown &&
			(result.Space != nil || result.Search != nil || result.Trips != nil) {
			t.Errorf("%s carries a stale record: space %v search %v trips %v", expected.name,
				result.Space != nil, result.Search != nil, result.Trips != nil)
		}
	}
	if diagnostics != 1 {
		t.Errorf("want exactly the duplicate method diagnostic, got %d", diagnostics)
	}
}

// The contested name is N, declared twice over T and once over U. Each table states
// the declarations of its selection in the order packageReports and the analyzer
// hand them back: report by report in input order, and source order within a report.
var (
	// modelFirst is the model's declarations ahead of the rival's, which is both
	// the model file ahead of the rival file and the pair concatenated into one
	// file; rivalFirst reverses the two files.
	modelFirst = []identityWant{
		{"N", boundUnknown, contestedIdentity}, {"Good", establishedBound, ""},
		{"Forward", boundUnknown, ""}, {"N", establishedBound, ""}, {"ViaU", establishedBound, ""},
		{"N", boundUnknown, contestedIdentity},
	}
	rivalFirst = []identityWant{
		{"N", boundUnknown, contestedIdentity},
		{"N", boundUnknown, contestedIdentity}, {"Good", establishedBound, ""},
		{"Forward", boundUnknown, ""}, {"N", establishedBound, ""}, {"ViaU", establishedBound, ""},
	}
	// genericPair and genericReversed are the generic model and its rival, in
	// either file order, the model's own N and Good ahead of the rival's.
	genericPair = []identityWant{
		{"N", boundUnknown, contestedIdentity}, {"Good", establishedBound, ""},
		{"N", boundUnknown, contestedIdentity},
	}
	genericReversed = []identityWant{
		{"N", boundUnknown, contestedIdentity},
		{"N", boundUnknown, contestedIdentity}, {"Good", establishedBound, ""},
	}
)

// TestMethodIdentityRefusesAContestedDeclaration holds the identity a name the
// source declares over one receiver's type twice over never states. The checker
// reports a redeclared method at its second declaration only, so the first copy
// keeps a clean object and a proof no call can rely on. Both claimants stay unknown
// over the shared refusal in both physical file orders, in one file, and across the
// two receiver spellings of one generic type, while every declaration the source
// states once keeps the bound it earns.
func TestMethodIdentityRefusesAContestedDeclaration(t *testing.T) {
	for _, layout := range []struct {
		name      string
		selection []source.Snapshot
		want      []identityWant
	}{
		{name: "the model file first",
			selection: []source.Snapshot{packageInput("a.go", identityModel), packageInput("z.go", identityRival)},
			want:      modelFirst},
		{name: "the rival file first",
			selection: []source.Snapshot{packageInput("a.go", identityRival), packageInput("z.go", identityModel)},
			want:      rivalFirst},
		{name: "the generic pair",
			selection: []source.Snapshot{packageInput("a.go", genericModel), packageInput("z.go", genericRival)},
			want:      genericPair},
		{name: "the generic pair reversed",
			selection: []source.Snapshot{packageInput("a.go", genericRival), packageInput("z.go", genericModel)},
			want:      genericReversed},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			wantIdentity(t, packageReports(t, files, set), layout.want)
		})
	}
	t.Run("one file holds the pair", func(t *testing.T) {
		report, _ := analyzeSource(t, "package demo\n\n"+identityModel+"\n\n"+identityRival)
		wantIdentity(t, []analysis.Report{report}, modelFirst)
	})
	// Removing the rival restores the contested name in both scopes, and the same
	// holds for the generic receiver on its own.
	t.Run("removing the rival restores them", func(t *testing.T) {
		files, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("a.go", identityModel)})
		single, _ := analyzeSource(t, "package demo\n\n"+identityModel)
		for _, report := range append(packageReports(t, files, set), single) {
			for _, name := range []string{"N", "Good", "Forward", "ViaU"} {
				result := declarationOf(t, report, name)
				if got := describeBound(result); got != establishedBound {
					t.Errorf("%s is %s, want %s\n  reason: %s", name, got, establishedBound, result.Reason)
				}
			}
		}
		genericFiles, genericSet := syntax.DiscoverTogether([]source.Snapshot{packageInput("a.go", genericModel)})
		genericSingle, _ := analyzeSource(t, "package demo\n\n"+genericModel)
		for _, report := range append(packageReports(t, genericFiles, genericSet), genericSingle) {
			for _, name := range []string{"N", "Good"} {
				if got := describeBound(declarationOf(t, report, name)); got != establishedBound {
					t.Errorf("the generic %s is %s, want %s", name, got, establishedBound)
				}
			}
		}
	})
	t.Run("valid blank methods stay distinct", func(t *testing.T) {
		// No call selects a blank name and the checker reports nothing, so the pair
		// claims no contested slot and each keeps its own bound.
		const src = "package demo\n\ntype T struct{ A int }\n\n" +
			"func (t *T) _() int { return t.A }\n\nfunc (t *T) _() int { return t.A }\n"
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("the checker must accept the blank pair: %v", report.TypeErrors)
		}
		blanks := 0
		for _, result := range report.Results {
			if result.Kind == analysis.TargetFunction && result.Name == "_" {
				blanks++
				if got := describeBound(result); got != establishedBound {
					t.Errorf("blank method is %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
				}
			}
		}
		if blanks != 2 {
			t.Errorf("the report holds %d blank methods, want 2:\n%s", blanks, dumpResults(report))
		}
	})
}

// TestBlankSlotUniquenessGatesForwardsAndSliceGetters holds the one boundary a
// valid blank pair draws. The checker accepts several blank declarations of one
// name and reports none, so the shared premise withholds no blank declaration and
// the blank scalar getters above keep their bounds. But the forward and the slice
// field getter owe the one claim their slot holds: a blank pair claims the slot
// of `_` twice over, so both refuse the pair, while the single control, which
// claims it alone, keeps the bound the rules prove it.
func TestBlankSlotUniquenessGatesForwardsAndSliceGetters(t *testing.T) {
	for _, tc := range []struct{ name, model, decl, peer string }{
		{name: "a pair of blank forwards",
			model: "type T struct{ A int }\n\nfunc (t *T) N() int { return t.A }",
			decl:  "func (t *T) _() int { return t.N() }", peer: "N"},
		{name: "a pair of blank slice getters",
			model: "type T struct{ A []int }",
			decl:  "func (t *T) _() []int { return t.A }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tc.model+"\n\n"+tc.decl+"\n\n"+tc.decl)
			if report.IllTyped {
				t.Fatalf("the checker must accept the blank pair: %v", report.TypeErrors)
			}
			blanks := 0
			for _, result := range report.Results {
				if result.Kind != analysis.TargetFunction || result.Name != "_" {
					continue
				}
				blanks++
				if got := describeBound(result); got != boundUnknown {
					t.Errorf("blank method is %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
				}
			}
			if blanks != 2 {
				t.Errorf("the report holds %d blank methods, want 2:\n%s", blanks, dumpResults(report))
			}
			if tc.peer != "" {
				peer := declarationOf(t, report, tc.peer)
				if got := describeBound(peer); got != establishedBound {
					t.Errorf("the pair's peer %s is %s, want %s\n  reason: %s", tc.peer, got,
						establishedBound, peer.Reason)
				}
			}
			// The control removes only the second declaration: the single blank
			// claims the slot alone and keeps the bound the pair's refusal withholds.
			single, _ := analyzeSource(t, "package demo\n\n"+tc.model+"\n\n"+tc.decl)
			singles := 0
			for _, result := range single.Results {
				if result.Kind != analysis.TargetFunction || result.Name != "_" {
					continue
				}
				singles++
				if got := describeBound(result); got != establishedBound {
					t.Errorf("the single blank method is %s, want %s\n  reason: %s", got,
						establishedBound, result.Reason)
				}
			}
			if singles != 1 {
				t.Errorf("the control holds %d blank methods, want 1:\n%s", singles, dumpResults(single))
			}
		})
	}
}

// TestMethodForwardRefusesPromotedFieldPaths holds the boundary a promoted field
// path draws. Judging the selected field alone misses the fields between the
// receiver and it, so a callee whose guard reads one through an embedded field is
// no forward target: the same wrapper stays unknown whether the embedded alias is
// sound or the checker rejected a second declaration of it, and the direct field
// control — the same guard over a field the receiver declares itself — still
// forwards.
func TestMethodForwardRefusesPromotedFieldPaths(t *testing.T) {
	const guard = "func (o *Outer) Guard(i int) int { if len(o.items) > i { return 1 }; return 0 }"
	const wrapper = "func Wrap(o *Outer, i int) int { return o.Guard(i) }"
	for _, tc := range []struct {
		name, prefix string
		broken       bool
	}{
		{name: "a sound embedded field", prefix: "type Inner struct{ items []string }\n\n" +
			"type Embedded = Inner\n\ntype Outer struct{ Embedded }\n\n"},
		{name: "a rejected embedded field", prefix: "type Inner struct{ items []string }\n\n" +
			"type Embedded = Inner\n\ntype Embedded = int\n\ntype Outer struct{ Embedded }\n\n", broken: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, decl(tc.prefix+guard, wrapper))
			if report.IllTyped != tc.broken {
				t.Fatalf("the checker's verdict is %v, want %v: %s", report.IllTyped, tc.broken, tc.prefix)
			}
			if got := describeBound(declarationOf(t, report, "Guard")); got != conditionalBound {
				t.Errorf("the callee keeps its own bound %s, want %s\n  reason: %s", got, conditionalBound,
					declarationOf(t, report, "Guard").Reason)
			}
			result := declarationOf(t, report, "Wrap")
			if result.Time.Supported() || strings.Contains(result.Reason, forwardClaim) {
				t.Errorf("the promoted forward is claimed as %s, want unknown\n  reason: %s",
					describeBound(result), result.Reason)
			}
		})
	}
	t.Run("a direct field control", func(t *testing.T) {
		report, _ := analyzeSource(t, decl("type Outer struct{ items []string }\n\n", guard, wrapper))
		if report.IllTyped {
			t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
		}
		if got := describeBound(declarationOf(t, report, "Wrap")); got != conditionalBound {
			t.Errorf("the direct field forward is %s, want %s\n  reason: %s", got, conditionalBound,
				declarationOf(t, report, "Wrap").Reason)
		}
	})
}

// forwardGuardModel is the callee file: a bounded guard whose condition calls
// another method, so the guard follows a call and states no one-hop bound of its
// own.
const forwardGuardModel = `
type Box struct{ v int }

func (b *Box) Under(n Count) int {
	if n.OK() {
		return b.v
	}
	return 0
}
`

const forwardCount = `
type Count int

func (n Count) OK() bool { return n>0 }
`

const forwardCall = "func Call(b *Box, n Count) int { return b.Under(n) }"

const forwardParsed = "func Parsed() bool { return CommandLine.Parsed() }"

const forwardArg = "func Arg(i int) string { return CommandLine.Arg(i) }"

// forwardWrappers is the caller file of the last two layouts: both wrappers the
// model proves, held in one file so a selection can move the model around them.
const forwardWrappers = forwardParsed + "\n\n" + forwardArg

// A forwardExpectation is one declaration of one file of a selection and the bound
// it has to carry in that selection.
type forwardExpectation struct{ path, anchor, bound string }

// forwardLayout is one physical selection of files and the bounds it has to hold.
type forwardLayout struct {
	name      string
	selection []source.Snapshot
	want      []forwardExpectation
}

// TestPackageMethodForwardAcrossFileOrders holds the order the shared index has to
// settle: the method index pass proves a callee before any file is classified, so a
// declaration in a file the pass reaches later must not change the verdict, and a
// wrapper over a guard that follows a call stays unknown in every placement.
func TestPackageMethodForwardAcrossFileOrders(t *testing.T) {
	const under = "func (b *Box) Under(n Count) int {"
	const ok = "func (n Count) OK() bool { return n>0 }"
	for _, layout := range []forwardLayout{
		{name: "the callee file first",
			selection: []source.Snapshot{
				packageInput("m.go", forwardGuardModel), packageInput("a.go", forwardCount),
				packageInput("z.go", forwardCall)},
			want: []forwardExpectation{
				{"/fixtures/a.go", ok, establishedBound},
				{"/fixtures/m.go", under, establishedBound},
				{"/fixtures/z.go", forwardCall, boundUnknown}}},
		{name: "the callee file last",
			selection: []source.Snapshot{
				packageInput("a.go", forwardCount), packageInput("z.go", forwardCall),
				packageInput("m.go", forwardGuardModel)},
			want: []forwardExpectation{
				{"/fixtures/a.go", ok, establishedBound},
				{"/fixtures/z.go", forwardCall, boundUnknown},
				{"/fixtures/m.go", under, establishedBound}}},
		{name: "the caller file first",
			selection: []source.Snapshot{
				packageInput("a.go", forwardCall), packageInput("m.go", forwardGuardModel),
				packageInput("z.go", forwardCount)},
			want: []forwardExpectation{
				{"/fixtures/a.go", forwardCall, boundUnknown},
				{"/fixtures/m.go", under, establishedBound},
				{"/fixtures/z.go", ok, establishedBound}}},
		{name: "the model file before the wrappers",
			selection: []source.Snapshot{
				packageInput("a.go", forwardModel), packageInput("m.go", forwardWrappers)},
			want: []forwardExpectation{
				{"/fixtures/a.go", "func (f *FlagSet) Arg(i int) string {", conditionalBound},
				{"/fixtures/m.go", forwardParsed, establishedBound},
				{"/fixtures/m.go", forwardArg, conditionalBound}}},
		{name: "the model file after the wrappers",
			selection: []source.Snapshot{
				packageInput("m.go", forwardWrappers), packageInput("z.go", forwardModel)},
			want: []forwardExpectation{
				{"/fixtures/z.go", "func (f *FlagSet) Arg(i int) string {", conditionalBound},
				{"/fixtures/m.go", forwardParsed, establishedBound},
				{"/fixtures/m.go", forwardArg, conditionalBound}}},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			byPath := map[string]analysis.Report{}
			texts := map[string]string{}
			for _, snapshot := range layout.selection {
				texts[snapshot.Path] = string(snapshot.Data)
			}
			for _, report := range packageReports(t, files, set) {
				if report.IllTyped {
					t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
				}
				byPath[report.Path] = report
			}
			for _, expected := range layout.want {
				result := onlyResultAt(t, byPath[expected.path], texts[expected.path],
					expected.anchor, analysis.TargetFunction, "")
				if got := describeBound(result); got != expected.bound {
					t.Errorf("%s %s is %s, want %s\n  reason: %s", expected.path, expected.anchor,
						got, expected.bound, result.Reason)
				}
			}
		})
	}
	// The conditional wrapper carries the built-in precondition scoped to the
	// selection, and the proved wrapper states the package scope the selection
	// earns rather than a file it was handed.
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("a.go", forwardModel), packageInput("m.go", forwardWrappers)})
	byPath := map[string]analysis.Report{}
	for _, report := range packageReports(t, files, set) {
		if report.IllTyped {
			t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
		}
		byPath[report.Path] = report
	}
	parsed := declarationOf(t, byPath["/fixtures/m.go"], "Parsed")
	if !containsEvidence(parsed.Time.Evidence, "the package declares as Parsed") {
		t.Errorf("the evidence lacks the package scope: %v", parsed.Time.Evidence)
	}
	arg := declarationOf(t, byPath["/fixtures/m.go"], "Arg")
	if want := []string{packageLenShadow}; !slices.Equal(arg.Time.Assumptions, want) {
		t.Errorf("the wrapper assumptions = %q, want %q", arg.Time.Assumptions, want)
	}
}

// TestMethodForwardIsolationHolds the boundary with package mode: a forward reads
// the shared method index, so a selection without the file that declares the
// callee proves nothing and claims nothing.
func TestMethodForwardIsolationHolds(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("a.go", "type FlagSet struct{ parsed bool }\n\nvar CommandLine = &FlagSet{}\n\n"+
			forwardParsed),
	})
	// The selection names the method but holds no declaration of it: the forward
	// reads the shared method index, and an unchecked callee proves nothing.
	reports, err := analysis.AnalyzePackage(files, set)
	if err != nil {
		t.Fatalf("AnalyzePackage: %v", err)
	}
	if len(reports) != 1 {
		t.Fatalf("got %d reports, want 1", len(reports))
	}
	result := declarationOf(t, reports[0], "Parsed")
	if result.Time.Supported() || strings.Contains(result.Reason, forwardClaim) {
		t.Errorf("claimed as %s over an unchecked callee: %s", describeBound(result), result.Reason)
	}
}

// TestMethodForwardRefusesABodylessMethod holds the boundary a declaration with no
// body draws: its cost stays unknown, so it is no callee, and the gate that settles
// a callee has to refuse it before it reads a body the declaration does not have.
// Its slot stays claimed either way, which is what keeps a name the source declares
// twice over from answering to any method.
func TestMethodForwardRefusesABodylessMethod(t *testing.T) {
	const model = "type Box struct{ n int }\n\nfunc (b *Box) External() int"
	const caller = "func Call(b *Box) int { return b.External() }"
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("m.go", model), packageInput("z.go", caller)})
	byPath := map[string]analysis.Report{}
	for _, report := range packageReports(t, files, set) {
		if report.IllTyped {
			t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
		}
		byPath[report.Path] = report
	}
	for _, expected := range []struct{ path, name string }{
		{"/fixtures/m.go", "External"}, {"/fixtures/z.go", "Call"},
	} {
		result := declarationOf(t, byPath[expected.path], expected.name)
		if result.Time.Supported() || strings.Contains(result.Reason, forwardClaim) {
			t.Errorf("%s is claimed as %s: %s", expected.name, describeBound(result), result.Reason)
		}
	}
	// One file indexes its own methods the same way, so the gate holds in both
	// scopes.
	single, _ := analyzeSource(t, decl("type Box struct{ n int }", "func (b *Box) External() int", caller))
	result := declarationOf(t, single, "Call")
	if result.Time.Supported() || strings.Contains(result.Reason, forwardClaim) {
		t.Errorf("the single-file wrapper is claimed as %s: %s", describeBound(result), result.Reason)
	}
}

// forwardDependencyModel is the fixture behind the boundary the broken indexes draw
// outside the fields a forward selects: a value struct carrying a field whose
// declared type the fixture may reject, a clean getter over the same package, a
// bounded guard over a package variable of that type, and one wrapper per shape.
const forwardDependencyModel = `type Extra struct{ data Strings }

type Box struct{ flag bool }

var B *Box

func (b *Box) Get() bool { return b.flag }

func (g Extra) Call() bool { return B.Get() }

func Use(g Extra) bool { return B.Get() }

var Data Strings

func (b *Box) Index() int {
	if len(Data) == 0 {
		return -1
	}
	return 0
}

func FromVar() int { return B.Index() }

func (b *Box) Maybe(i int) int {
	if len(Data) == 0 {
		return -1
	}
	return i
}

func FromData(i int) int { return B.Maybe(i) }

func FromLength(i int) int { return B.Maybe(len(Data)) }
`

// TestMethodForwardRefusesBrokenDependencies holds that boundary. A wrapper that
// copies a value struct carrying a faulty field, and a callee whose guard reads a
// variable whose own type spells one, each refuse the forward: the checker still
// holds a usable object, value and type for a name it rejected, so neither the copy
// nor the read states storage this rule may charge. The callee whose guard reads
// that variable states no bound of its own either, because the shared premise
// withholds every measure of a declaration that reads rejected storage, guard or no
// guard. A rejection stays a rejection for the rest of the callee body, so a guard
// that reads the faulty name before a healthy parameter refuses too, and a wrapper
// whose own argument reads it stays unknown either way. The declarations keep the
// bound their own rules earn, and the same fixture over a sound alias proves both
// wrappers while FromVar and FromData keep the one assumption their callees carry.
func TestMethodForwardRefusesBrokenDependencies(t *testing.T) {
	type boundOf struct{ name, want string }
	for _, tc := range []struct {
		name, alias string
		broken      bool
		want        []boundOf
	}{
		{
			name: "a rejected alias", alias: "type Strings = int\n\n", broken: true,
			want: []boundOf{{"Get", establishedBound}, {"Index", boundUnknown}, {"Maybe", boundUnknown},
				{"Call", boundUnknown}, {"Use", boundUnknown}, {"FromVar", boundUnknown},
				{"FromData", boundUnknown}, {"FromLength", boundUnknown}},
		},
		{
			name: "a sound alias",
			want: []boundOf{{"Get", establishedBound}, {"Index", conditionalBound}, {"Maybe", conditionalBound},
				{"Call", establishedBound}, {"Use", establishedBound}, {"FromVar", conditionalBound},
				{"FromData", conditionalBound}, {"FromLength", boundUnknown}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "type Strings = []string\n\n" + tc.alias + forwardDependencyModel
			single, _ := analyzeSource(t, "package demo\n\n"+body)
			files, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("m.go", body)})
			reports := packageReports(t, files, set)
			if len(reports) != 1 {
				t.Fatalf("got %d reports, want 1", len(reports))
			}
			if single.IllTyped != tc.broken || reports[0].IllTyped != tc.broken {
				t.Fatalf("the checker's verdict is %v in a file and %v in a package selection, want %v: %s",
					single.IllTyped, reports[0].IllTyped, tc.broken, body)
			}
			for _, scope := range []struct {
				label  string
				report analysis.Report
			}{{"the file", single}, {"the package selection", reports[0]}} {
				for _, expected := range tc.want {
					result := declarationOf(t, scope.report, expected.name)
					if got := describeBound(result); got != expected.want {
						t.Errorf("%s: func %s is %s, want %s\n  reason: %s", scope.label, expected.name,
							got, expected.want, result.Reason)
					}
				}
			}
		})
	}
}
