package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Every declaration below is one return of a value that already exists, in each of
// the types the rule covers, reached by identifier, by field or by field chain.
const valueReturnFile = `package demo

type Box struct {
	Name string
	Tags []string
}
type Wrap struct{ Box }
type Names []string
type Alias = map[string]int
type Reader interface{ Read() }

var tags = []string{}

func Plain(v string) string                  { return v }
func Slotted(v []int) []int                  { return v }
func Named(v Names) Names                    { return v }
func Mapped(v map[string]int) map[string]int { return v }
func Aliased(v Alias) Alias                  { return v }
func Streamed(v chan int) chan int           { return v }
func Pointed(v *Box) *Box                    { return v }
func Interfaced(v Reader) Reader             { return v }
func Held() []string                         { return tags }
func Field(v *Box) string                    { return v.Name }
func Chain(v *Box) []string                  { return v.Tags }
func Wrapped(w *Wrap) []string               { return w.Box.Tags }
func Parened(v *Box) string                  { return (v.Name) }
`

// TestValueReturnEstablished pins the supported shapes and what their proof claims.
func TestValueReturnEstablished(t *testing.T) {
	report, _ := analyzeSource(t, valueReturnFile)
	// The one-parameter transfers that return the parameter itself — a slice, a
	// named slice and a pointer — state the value transfer record beside their
	// bound; every other shape states no storage.
	transfers := map[string]bool{"func Slotted": true, "func Named": true, "func Pointed": true}
	for _, anchor := range []string{"func Plain", "func Slotted", "func Named", "func Mapped", "func Aliased",
		"func Streamed", "func Pointed", "func Interfaced", "func Held", "func Field", "func Chain",
		"func Wrapped", "func Parened"} {
		result := findResult(t, report, valueReturnFile, analysis.TargetFunction, anchor)
		if result == nil {
			t.Fatalf("no function result for %q", anchor)
		}
		if got := describeBound(*result); got != establishedBound {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", anchor, got, establishedBound, result.Reason)
			continue
		}
		// The claim is about traversal only: no assumption, and no word about
		// allocation or about what a caller does with the result.
		if len(result.Time.Assumptions) != 0 {
			t.Errorf("%s: carried assumptions: %+v", anchor, result)
		}
		if transfers[anchor] {
			if result.Space == nil || !result.Space.Supported() {
				t.Errorf("%s: the transfer states no supported storage:\n%s", anchor, dumpResults(report))
			}
		} else if result.Space != nil {
			t.Errorf("%s: carried storage: %+v", anchor, result)
		}
		joined := strings.Join(result.Time.Evidence, " ")
		if !strings.Contains(joined, "fixed-size reference or descriptor") || !strings.Contains(joined, "does not traverse") {
			t.Errorf("%s: evidence does not explain the fixed-size copy: %s", anchor, joined)
		}
		if !strings.Contains(result.Reason, "existing reference or descriptor") {
			t.Errorf("%s: reason %q does not state that nothing is traversed", anchor, result.Reason)
		}
		if strings.Contains(joined+result.Reason, "allocat") {
			t.Errorf("%s: claims something about allocation", anchor)
		}
	}
	// The verified proof is recorded for the one return it was proved on, so the
	// statement's own result agrees with the declaration's.
	statement := findResult(t, report, valueReturnFile, analysis.TargetStatement, "return v.Tags")
	if statement == nil {
		t.Fatal("no statement result for the proved return")
	}
	if got := describeBound(*statement); got != establishedBound {
		t.Errorf("statement bound = %s, want %s\n  reason: %s", got, establishedBound, statement.Reason)
	}
	if len(statement.Time.Evidence) == 0 || carriesAForeignFact(*statement) {
		t.Errorf("statement carried unexpected facts: %+v", statement)
	}
}

// Each fixture below is a near miss of the single-value return rule, so that
// rule must leave it unknown, except TwoResults: the direct result rule now
// proves that two-string pair. The proved sibling method shows the refusals
// are specific. The former Subscript refusal moved to element_return_test.go,
// where the element-return rule now proves it.
const valueReturnRefusals = `package demo

type Box struct{ Name string }
type Pair struct{ Name string }
type Handle struct{ Name string }
type Names []string

var plain = "alpha"

func (h *Handle) Title() string   { return h.Name }
func Deref(v **Box) *Box          { return *v }
func Sliced(v *[4]string) []string { return (*v)[:] }
func Built() []int                { return make([]int, 0) }
func Addressed(v *Box) *Box       { return &Box{} }
func MethodValue(h *Handle) func() string { return h.Title }
func Boxing(v string) interface{} { return v }
func Unboxing(v interface{}) string { return v }
func Mismatch(v []int) Names      { return v }
func Aggregate(b Pair) string     { return b.Name }
func CopyArray(b *struct{ Data [512]int }) [512]int { return b.Data }
func Variadic(v ...string) []string { return v }
func TwoResults(v string) (string, string) { return v, v }
func NamedResult(v string) (out string)    { return out }
func Second(v string) string      { plain = v; return v }
func Extra(v string) string       { return v; return v }
`

// Expressions that construct or transform a value need separate proofs.
func TestValueReturnRefusals(t *testing.T) {
	report, _ := analyzeSource(t, valueReturnRefusals)
	if result := findResult(t, report, valueReturnRefusals, analysis.TargetFunction, "func (h *Handle)"); result == nil ||
		describeBound(*result) != establishedBound {
		t.Errorf("the well-typed sibling was not proved: %+v", result)
	}
	for _, anchor := range []string{"func Deref", "func Sliced", "func Built",
		"func Addressed", "func MethodValue", "func Boxing", "func Unboxing", "func Mismatch", "func Aggregate", "func CopyArray",
		"func Variadic", "func NamedResult", "func Second", "func Extra"} {
		result := findResult(t, report, valueReturnRefusals, analysis.TargetFunction, anchor)
		if result == nil {
			t.Fatalf("no function result for %q", anchor)
		}
		if got := describeBound(*result); got != boundUnknown {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", anchor, got, boundUnknown, result.Reason)
		}
	}
}

// The two-string pair was a refusal of the single-result rule. The direct
// result rule now proves it as a fixed list of fixed-size values.
func TestValueReturnTwoResultsProved(t *testing.T) {
	report, _ := analyzeSource(t, valueReturnRefusals)
	declaration := wantResult(t, report, valueReturnRefusals, analysis.TargetFunction, "func TwoResults")
	closing := wantResult(t, report, valueReturnRefusals, analysis.TargetStatement, "return v, v")
	for _, result := range []analysis.Result{declaration, closing} {
		if got := describeBound(result); got != establishedBound {
			t.Errorf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
			continue
		}
		if len(result.Time.Assumptions) != 0 || result.Space != nil || carriesAForeignFact(result) {
			t.Errorf("carried assumptions, storage or foreign facts: %+v", result)
		}
	}
}

func TestValueReturnNil(t *testing.T) {
	const header = "type Box struct{ Name string }\ntype Reader interface{ Read() }"
	for _, declaration := range []string{
		"func Nil() *Box { return nil }",
		"func Nothing() []int { return nil }",
		"func Nil() map[string]int { return nil }",
		"func Nil() chan int { return nil }",
		"func Nil() Reader { return nil }",
		"func Nil() error { return nil }",
		"func Nil(code int) *Box { return nil }",
		"func (b *Box) Nil() []string { return nil }",
	} {
		src := decl(header, declaration)
		report, _ := analyzeSource(t, src)
		result := wantResult(t, report, src, analysis.TargetFunction, "func ")
		if describeBound(result) != conditionalBound || result.Time.Certainty != analysis.CertaintyConditional ||
			len(result.Time.Assumptions) != 1 || !strings.Contains(result.Time.Assumptions[0], "predeclared nil") {
			t.Errorf("%s: %s, %v", declaration, describeBound(result), result.Time)
			continue
		}
		joined := strings.Join(result.Time.Evidence, " ")
		if !strings.Contains(joined, "predeclared nil") || !strings.Contains(joined, "fixed-size reference or descriptor") {
			t.Errorf("%s: evidence omits the nil or the fixed-size result: %s", declaration, joined)
		}
		if result.Space != nil || !strings.Contains(result.Reason, "predeclared nil") {
			t.Errorf("%s: carried storage or an unrelated reason: %+v", declaration, result)
		}
		statement := wantResult(t, report, src, analysis.TargetStatement, "return nil")
		if describeBound(statement) != conditionalBound || carriesAForeignFact(statement) {
			t.Errorf("%s: the return carries %+v", declaration, statement)
		}
		supported := 0
		for _, result := range report.Results {
			if result.Supported() {
				supported++
			}
		}
		if supported != 2 {
			t.Errorf("%s: %d supported results, want the declaration and its return:\n%s", declaration, supported,
				dumpResults(report))
		}
	}
	for _, declaration := range []string{
		"func Nil() string { return nil }",
		"func Nil() Pair { return nil }",
		"func Nil(v Pair) error { return nil }",
		"func Nil(v ...string) error { return nil }",
		"func Nil[T any]() []T { return nil }",
		"func Nil() any { return (*Box)(nil) }",
		"func Nil() map[[]int]int { return nil }",
		"func Handler() func() string { return nil }",
		"func Generic[T any]() T { return nil }",
		"func Named() (out []int) { return nil }",
		"func Guarded(b *Box) []int { if b == nil { return nil }; return []int{} }",
	} {
		src := decl(header, "type Pair struct{ Name string }", declaration)
		report, _ := analyzeSource(t, src)
		if got := describeBound(wantResult(t, report, src, analysis.TargetFunction, "func ")); got != boundUnknown {
			t.Errorf("%s: bound = %s, want %s", declaration, got, boundUnknown)
		}
	}
	// A parameter named nil is a value the analysis can read, so it keeps the
	// unconditional proof and carries no nil-shadowing assumption.
	src := decl(header, "func Nil(nil []int) []int { return nil }")
	report, _ := analyzeSource(t, src)
	if result := wantResult(t, report, src, analysis.TargetFunction, "func "); describeBound(result) != establishedBound ||
		len(result.Time.Assumptions) != 0 {
		t.Errorf("a variable named nil was read as the predeclared nil: %s, %v", describeBound(result), result.Time)
	}

	// The nil pair was a refusal of the single-result rule. The direct result
	// rule now proves it as a fixed list, conditional on the predeclared nil.
	src = decl(header, "func PairNil() ([]int, error) { return nil, nil }")
	report, _ = analyzeSource(t, src)
	result := wantResult(t, report, src, analysis.TargetFunction, "func ")
	if describeBound(result) != conditionalBound || len(result.Time.Assumptions) != 1 ||
		!strings.Contains(result.Time.Assumptions[0], "predeclared nil") {
		t.Errorf("PairNil: %s, %v", describeBound(result), result.Time)
	}
	if closing := wantResult(t, report, src, analysis.TargetStatement, "return nil, nil"); describeBound(closing) != conditionalBound ||
		len(closing.Time.Assumptions) != 1 {
		t.Errorf("the PairNil return reports %s, %v", describeBound(closing), closing.Time)
	}
}

// A generic result type, a missing variable, an ill-typed expression and a package
// selector are each refused on their own, so both halves of the type evidence and
// the field-only rule are pinned beside cases the file proves.
func TestValueReturnUnresolved(t *testing.T) {
	for _, src := range []string{
		"package demo\n\nfunc Generic[T any](v T) T { return v }\n",
		"package demo\n\nfunc Held(v []int) []int { return absent }\n",
		"package demo\n\nimport \"os\"\n\nfunc FromPackage() string { return os.DevNull }\n",
		"package demo\n\ntype Box struct{ Name string }\n\nfunc BadField(v string) string { return v.Name }\n",
	} {
		report, _ := analyzeSource(t, src)
		result := findResult(t, report, src, analysis.TargetFunction, "func ")
		if result == nil {
			t.Fatal("no function result")
		}
		if got := describeBound(*result); got != boundUnknown {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", src, got, boundUnknown, result.Reason)
		}
	}
}

// The receiver is part of the invocation, so it is held to the same restriction the
// constant-string proof uses: a pointer, a scalar, or a struct whose every field is
// itself a fixed-size scalar or descriptor.
func TestValueReturnReceivers(t *testing.T) {
	const header = `package demo

type Box struct{ Name string }
type Pair struct{ A, B int }
type Count int
type Empty struct{}
type Slot[T any] struct{}

var plain = "alpha"
var tags = []string{}
`
	// storage marks the row whose declaration also states a storage measure: the
	// pointer-receiver field getter, which the field getter storage rule covers.
	for _, tt := range []struct {
		name, receiver, method, want string
		storage                      bool
	}{
		{"PointerField", "b *Box", `Title() string { return b.Name }`, establishedBound, true},
		{"PointerSelf", "b *Pair", `Self() *Pair { return b }`, establishedBound, false},
		{"Scalar", "c Count", `Title() string { return plain }`, establishedBound, false},
		{"Empty", "e Empty", `Tags() []string { return tags }`, establishedBound, false},
		{"Parameter", "b *Box", `Title(v string) string { return v }`, establishedBound, false},
		{"Nonempty", "p Pair", `Title() string { return plain }`, establishedBound, false},
		{"Value", "b Box", `Title() string { return b.Name }`, establishedBound, false},
		{"GenericPointer", "b *Slot[T]", `Title() string { return plain }`, boundUnknown, false},
		{"AggregateParam", "b *Box", `Title(p Pair) string { return plain }`, boundUnknown, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := header + "\nfunc (" + tt.receiver + ") " + tt.method + "\n"
			report, _ := analyzeSource(t, src)
			result := findResult(t, report, src, analysis.TargetFunction, "func (")
			if result == nil {
				t.Fatal("missing method")
			}
			if got := describeBound(*result); got != tt.want {
				t.Fatalf("got %s, want %s (%s)", got, tt.want, result.Reason)
			}
			if stated := result.Space != nil; stated != tt.storage {
				t.Errorf("%s: storage stated = %t, want %t", tt.name, stated, tt.storage)
			}
			if tt.want == boundUnknown {
				return
			}
			joined := strings.Join(result.Time.Evidence, " ")
			if !strings.Contains(joined, "receiver") || len(result.Time.Assumptions) != 0 {
				t.Errorf("unexpected method evidence: %+v", result)
			}
		})
	}
}

// A Go type can retain its outer shape when a referenced type is missing.
func TestValueReturnInvalidComponents(t *testing.T) {
	for _, definition := range []string{
		"type MissingType Absent; type Q *MissingType",
		"type Q []Absent",
		"type Q = chan Missing",
		"type Q interface{Missing}",
		"type Q map[[]int]int",
		"type Q map[Missing]int",
		"type Q map[int]Missing",
	} {
		src := decl(definition, "func F(x Q)Q{return x}", "func Good(x string)string{return x}")
		r, _ := analyzeSource(t, src)
		if !r.IllTyped || declarationOf(t, r, "F").Time.Supported() || !declarationOf(t, r, "Good").Time.Supported() {
			t.Errorf("%s: invalid or unrelated type handled incorrectly", definition)
		}
	}
}

func TestValueReturnInPackage(t *testing.T) {
	for _, typ := range []string{"struct{child *Node}", "struct{child *Node; unused int}"} {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput("tree.go", "type Node "+typ),
			packageInput("read.go", "func Child(n *Node)*Node{return n.child}"),
		})
		r := packageReports(t, files, set)[1]
		if r.IllTyped || describeBound(declarationOf(t, r, "Child")) != establishedBound {
			t.Error("unproved recursive type", r.TypeErrors)
		}
	}
}

const addressTypes = `package demo

type Block struct{ Data [4096]byte }
type Box struct{ Inner Block }
type Pointer *Block
type Alias = *Block

var global Box
`

func TestAddressReturnFamily(t *testing.T) {
	for _, body := range []string{
		"func Default() *Box {return &global}",
		"func Field() Alias {return &global.Inner}",
		"func (b *Block) DataPtr() *[4096]byte {return &b.Data}",
		"func Value(w *Box) *[4096]byte {return &(w.Inner.Data)}",
	} {
		src := addressTypes + body
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", body, report.TypeErrors)
		}
		fn := resultAt(t, report, src, "func ")
		ret := resultAt(t, report, src, "return &")
		for _, result := range []analysis.Result{fn, ret} {
			evidence := strings.Join(result.Time.Evidence, " ")
			if describeBound(result) != establishedBound || len(result.Time.Assumptions) != 0 || result.Space != nil ||
				carriesAForeignFact(result) || strings.Contains(evidence, "allocat") || !strings.Contains(result.Reason, "address") {
				t.Fatalf("%s: unexpected address proof: %+v", body, result)
			}
			for _, part := range []string{"fixed-size pointer", "fixed path", "does not copy"} {
				if !strings.Contains(evidence, part) {
					t.Fatalf("%s: missing %q in %s", body, part, evidence)
				}
			}
		}
		if fn.Reason == ret.Reason || &fn.Time.Evidence[0] == &ret.Time.Evidence[0] {
			t.Errorf("%s: declaration and return share a reason or evidence storage", body)
		}
	}
}

func TestAddressReturnRefusals(t *testing.T) {
	for _, body := range []string{
		"func F(global *Box) **Box {return &global}",
		"func F(b Box) *Block {return &b.Inner}",
		"func F() Pointer {return &global.Inner}",
		"func F() any {return &global}",
		"func F(v []Block) *Block {return &v[0]}",
		"func F() *Box {return &Box{}}",
		"func F(v **Box) **Box {return &(*v)}",
		"func F() *Block {return &get().Inner}; func get() *Box",
		"func F() (out *Box) {return &global}",
		"func F() *Box {_ = global; return &global}",
	} {
		src := addressTypes + body
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", body, report.TypeErrors)
		}
		for _, anchor := range []string{"func F", "return &"} {
			if result := resultAt(t, report, src, anchor); result.Time.Supported() {
				t.Errorf("%s: unexpected proof at %s: %+v", body, anchor, result)
			}
		}
	}
}
