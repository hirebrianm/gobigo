package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The two facts the paired positional descriptor constructor's record states,
// read as the whole proof: the frame fact and the returned-form fact.
var descriptorConstructorFacts = []string{
	"one logical call frame and the bounded temporaries of the literal",
	"excluding the inputs and the result",
	"the one fixed-size pointer the result holds",
	"newly constructed fixed-size struct",
	"shares the input's existing bytes",
	"no backing byte is counted again",
}

// descriptorConstructorForbidden holds the words a storage record for this shape
// never uses: the record proves two constant measures and nothing about
// allocation, safety, retention, concurrency, physical bytes, the stack, a total,
// a lifetime or escape.
var descriptorConstructorForbidden = []string{
	"allocat", "safe", "retain", "concurren", "physical", "stack", "total",
	"lifetime", "escap", "heap", "nil", "budget",
}

// wantDescriptorConstructorSpace asserts the exact storage record one paired
// positional descriptor constructor states: the two established, unconditional
// Θ(1) measures over one invocation with no input size, no total, stack or
// cumulative measure, the two facts as the whole evidence, and no foreign fact
// on the declaration. It returns the record for the caller's own checks.
func wantDescriptorConstructorSpace(t *testing.T, result analysis.Result, anchor string) *analysis.Space {
	t.Helper()
	space := result.Space
	if space == nil {
		t.Fatalf("%s states no storage record:\n%s", anchor, result.Reason)
	}
	if !space.Supported() {
		t.Errorf("%s: the record is not supported", anchor)
	}
	if space.Scope != analysis.SpaceScope {
		t.Errorf("%s: scope = %q, want %q", anchor, space.Scope, analysis.SpaceScope)
	}
	if space.Total != nil || space.Stack != nil || space.CumulativeAllocation != nil {
		t.Errorf("%s: the record claims a measure it does not prove: %+v", anchor, space)
	}
	wantMeasure(t, anchor+" additional space", space.Additional)
	wantMeasure(t, anchor+" output space", space.Output)
	joined := strings.Join(space.Evidence, " ")
	for _, phrase := range descriptorConstructorFacts {
		if !strings.Contains(joined, phrase) {
			t.Errorf("%s: the record lacks %q:\n%s", anchor, phrase, joined)
		}
	}
	for _, phrase := range descriptorConstructorForbidden {
		if strings.Contains(joined, phrase) {
			t.Errorf("%s: the record carries %q:\n%s", anchor, phrase, joined)
		}
	}
	// The frame and the returned form are the whole proof, so neither measure
	// repeats the other's fact and the declaration carries no foreign fact.
	if len(space.Evidence) != 2 || len(space.Additional.Evidence) != 1 || len(space.Output.Evidence) != 1 ||
		space.Additional.Evidence[0] != space.Evidence[0] || space.Output.Evidence[0] != space.Evidence[1] {
		t.Errorf("%s: the record states its facts twice or differently: %+v", anchor, space)
	}
	if result.Trips != nil || result.Cumulative != nil || result.Halving != nil ||
		result.NestedRanges != nil || result.Indexed != nil || result.Triangular != nil ||
		result.Search != nil || result.Amortized != nil || result.Optimization != nil {
		t.Errorf("%s: the declaration carries a foreign fact: %+v", anchor, result)
	}
	return space
}

// checkDescriptorConstructor is the positive check every supported shape shares:
// the declaration keeps the conditional Θ(1) time bound the constructor rule
// proves, states the exact storage record, and its return keeps the conditional
// bound with no storage measure of its own.
func checkDescriptorConstructor(t *testing.T, report analysis.Report, src, function, returnAnchor string) {
	t.Helper()
	declaration := declarationOf(t, report, function)
	if got := describeBound(declaration); got != conditionalBound {
		t.Fatalf("%s: time = %s, want %s\n  reason: %s", function, got, conditionalBound, declaration.Reason)
	}
	if declaration.Time.Certainty != analysis.CertaintyConditional || len(declaration.Time.Assumptions) != 1 ||
		!strings.Contains(declaration.Time.Assumptions[0], "obtaining storage") {
		t.Errorf("%s: certainty or assumptions wrong: %+v", function, declaration.Time)
	}
	wantDescriptorConstructorSpace(t, declaration, function)
	returned := wantAt(t, report, src, analysis.TargetStatement, returnAnchor, conditionalBound)
	if returned.Space != nil || carriesAForeignFact(returned) {
		t.Errorf("%s: the return carries facts: %+v", function, returned)
	}
}

// The two motivating declarations, the standard library readers' constructors:
// the byte reader stores its []byte parameter and the string reader its string
// parameter, each into the first field of one positional literal.
const descriptorConstructorReaders = `package demo

type BytesReader struct {
	s        []byte
	i        int64
	prevRune int
}

func NewBytesReader(b []byte) *BytesReader { return &BytesReader{b, 0, -1} }

type TextReader struct {
	s        string
	i        int64
	prevRune int
}

func NewTextReader(s string) *TextReader { return &TextReader{s, 0, -1} }
`

// TestDescriptorConstructorSpaceBothFamilies covers the two motivating shapes:
// the byte-slice constructor and the string constructor. Each keeps the
// constructor rule's conditional time bound, states the exact storage record on
// the declaration alone, and its return states no storage.
func TestDescriptorConstructorSpaceBothFamilies(t *testing.T) {
	report, _ := analyzeSource(t, descriptorConstructorReaders)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, descriptorConstructorReaders)
	}
	checkDescriptorConstructor(t, report, descriptorConstructorReaders,
		"NewBytesReader", "return &BytesReader{b, 0, -1}")
	checkDescriptorConstructor(t, report, descriptorConstructorReaders,
		"NewTextReader", "return &TextReader{s, 0, -1}")
}

// TestDescriptorConstructorSpaceSingleField covers the zero-remaining-field
// boundary: a one-field struct whose only field is the parameter descriptor.
func TestDescriptorConstructorSpaceSingleField(t *testing.T) {
	src := decl("type Text struct{ Source string }",
		"func Open(s string) *Text { return &Text{s} }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	checkDescriptorConstructor(t, report, src, "Open", "return &Text{s}")
}

// TestDescriptorConstructorSpaceAliases covers the true aliases every side of
// the shape may read: the parameter's type, the literal's own spelling and a
// field's type. An alias is the same type, so each shape keeps the record.
func TestDescriptorConstructorSpaceAliases(t *testing.T) {
	const src = `package demo

type Words = string

type Bytes = []byte

type Text struct{ Source string; Offset int64 }

func ByParam(v Words) *Text { return &Text{v, 0} }

type Alias = Text

func ByLiteral(v string) *Alias { return &Alias{v, 0} }

type BytesBox struct{ s Bytes; n int }

func ByBytes(v Bytes) *BytesBox { return &BytesBox{v, 0} }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	for _, tc := range []struct{ function, returnAnchor string }{
		{"ByParam", "return &Text{v, 0}"},
		{"ByLiteral", "return &Alias{v, 0}"},
		{"ByBytes", "return &BytesBox{v, 0}"},
	} {
		checkDescriptorConstructor(t, report, src, tc.function, tc.returnAnchor)
	}
}

// TestDescriptorConstructorSpaceEmptyAndSharedInputs pins the boundary the
// record states: the measures hold whatever the caller hands the constructor —
// an empty value, a shared backing store or a conversion at the call site — so
// the declaration states the same figures and no measure carries an input size.
func TestDescriptorConstructorSpaceEmptyAndSharedInputs(t *testing.T) {
	const src = `package demo

type BytesReader struct {
	s        []byte
	i        int64
	prevRune int
}

func NewBytesReader(b []byte) *BytesReader { return &BytesReader{b, 0, -1} }

func Empty() *BytesReader { return NewBytesReader([]byte{}) }

func Shared(a, b []byte) *BytesReader { return NewBytesReader(a) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	declaration := declarationOf(t, report, "NewBytesReader")
	if got := describeBound(declaration); got != conditionalBound {
		t.Fatalf("NewBytesReader: time = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
	}
	space := wantDescriptorConstructorSpace(t, declaration, "NewBytesReader")
	// The record states no input size, so the empty input and the shared
	// backing store state the same figures as any other input.
	if space.Additional.Dimension.Name != "" || space.Output.Dimension.Name != "" {
		t.Errorf("the record states an input size: %+v", space)
	}
	// The callers are ordinary calls the storage rules do not read, and they
	// gain nothing from the constructor's record.
	for _, caller := range []string{"Empty", "Shared"} {
		wantUnknownDecl(t, report, caller)
	}
}

// descriptorConstructorRefusals holds the well-typed near misses of the record.
// Each states no storage: the rule reads one named parameter of the predeclared
// string or an unnamed byte slice under a true alias, one positional literal
// whose first field holds that parameter itself and every other field a
// fixed-width scalar written from a numeric or signed integer literal, under a
// non-blank, non-generic free function name. Each row also names the time bound
// the existing rules prove for it, which the storage rule leaves alone.
const descriptorConstructorRefusals = `package demo

type Text struct{ s string; n int }
type Bytes []byte
type Bin struct{ s []byte; n int }
type Pair struct{ s string; t string }
type Mapped struct{ s string; m map[string]int }
type AnyBox struct{ v any; n int }
type Flag struct{ On bool }

func nextInt() int { return 1 }

var globalFlag *Flag

// A keyed literal is not the positional shape.
func Keyed(v string) *Text { return &Text{s: v, n: 0} }

// A method is not a free function.
func (t *Text) Dup(v string) *Text { return &Text{t.s, 0} }

// A second parameter leaves the one-parameter shape.
func Second(v string, n int) *Text { return &Text{v, n} }

// A defined slice type is not the unnamed byte slice.
func Defined(b Bytes) *Bin { return &Bin{b, 0} }

// A string literal is not a numeric or signed integer literal.
func Quoted(v string) *Pair { return &Pair{v, "x"} }

// A second descriptor field is not a fixed-width scalar, though the
// constructor rule still copies the parameter into it.
func Twice(v string) *Pair { return &Pair{v, v} }

// A map field is not a fixed-width scalar.
func Mapped2(v string) *Mapped { return &Mapped{v, nil} }

// A boxed field is not a fixed-width scalar, though the constructor rule still
// copies a parameter of the field's own interface type into it.
func Boxed2(v any) *AnyBox { return &AnyBox{v, 0} }

// A conversion is not a literal.
func Converted(v string) *Text { return &Text{v, int(v[0])} }

// A call is not a literal.
func Called(v string) *Text { return &Text{v, nextInt()} }

// A computation is not a literal.
func Computed(v string) *Text { return &Text{v, len(v)} }

// A blank parameter is not a named one.
func Blanked(_ string) *Text { return &Text{"", 0} }

// A generic function leaves the shape.
func Generic[T any](v string) *Text { return &Text{v, 0} }

// A named result leaves the shape.
func Named(v string) (out *Text) { return &Text{v, 0} }

// A by-value return is the projection rule, not this constructor.
func ByVal(v string) Text { return Text{v, 0} }

// An empty literal supplies no descriptor field.
func EmptyLiteral() *Text { return &Text{} }

// An anonymous result is not a local named struct, and the literal stores a
// package pointer the rule never reads.
func Pointer(v string) *struct {
	s string
	p *Flag
} { return &struct {
	s string
	p *Flag
}{v, globalFlag} }

// A literal over a defined non-struct type is not the local named struct.
func DefinedLiteral() *Bytes { return &Bytes{0} }
`

// TestDescriptorConstructorSpaceRefusals asserts every well-typed near miss
// states no storage and keeps the time bound its own rule proves, from one
// analysis.
func TestDescriptorConstructorSpaceRefusals(t *testing.T) {
	report, _ := analyzeSource(t, descriptorConstructorRefusals)
	if report.IllTyped {
		t.Fatalf("the refusals fixture must be well typed: %v\n  source: %s",
			report.TypeErrors, descriptorConstructorRefusals)
	}
	for _, tt := range []struct{ anchor, want string }{
		{"func Keyed", conditionalBound},
		{"func (t *Text) Dup", boundUnknown},
		{"func Second", conditionalBound},
		{"func Defined", boundUnknown},
		{"func Quoted", conditionalBound},
		{"func Twice", conditionalBound},
		{"func Mapped2", boundUnknown},
		{"func Boxed2", conditionalBound},
		{"func Converted", boundUnknown},
		{"func Called", boundUnknown},
		{"func Computed", boundUnknown},
		{"func Blanked", boundUnknown},
		{"func Generic", boundUnknown},
		{"func Named", boundUnknown},
		{"func ByVal", establishedBound},
		{"func EmptyLiteral", conditionalBound},
		{"func Pointer", boundUnknown},
		{"func DefinedLiteral", boundUnknown},
	} {
		t.Run(tt.anchor, func(t *testing.T) {
			result := wantAt(t, report, descriptorConstructorRefusals, analysis.TargetFunction, tt.anchor, tt.want)
			if result.Space != nil {
				t.Errorf("%s states storage: %+v", tt.anchor, result.Space)
			}
		})
	}
}
