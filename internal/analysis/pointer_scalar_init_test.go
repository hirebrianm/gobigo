package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The pointer-initialized form initializes one value through a pointer parameter
// and returns the same pointer converted to point at a package-local defined type
// of the identical underlying type. The value is a predeclared fixed-width
// scalar, the predeclared string or an unnamed slice of either.
const pointerScalarInitCount = "type Count int"

// pointerDescriptorInitTarget is the descriptor family's sibling target: an
// unnamed slice of a predeclared scalar, spelled by the defined type itself.
const pointerDescriptorInitTarget = "type Bytes []byte"

func pointerScalarInitFunc(name string) string {
	return "func " + name + "(x int, out *int) *Count { *out = x; return (*Count)(out) }"
}

// pointerScalarInitProof is what every supported shape states, and
// pointerScalarInitForbidden is what it never claims: no nil guarantee, no storage
// and no safety wording. The family the first parameter spells is named by
// pointerScalarInitScalarProof and pointerDescriptorInitProof.
var pointerScalarInitProof = []string{
	"one store through the pointer parameter and one return of the converted pointer",
	"copying one fixed-size pointer",
}

var pointerScalarInitScalarProof = []string{
	"predeclared fixed-width numeric or boolean type",
	"points to exactly that scalar",
	"package-local defined scalar type with the identical underlying type",
	"store of one fixed-width scalar through the pointer parameter",
}

var pointerDescriptorInitProof = []string{
	"the predeclared string or an unnamed slice of predeclared fixed-width scalar or string elements",
	"points to exactly that descriptor",
	"package-local defined type with the identical underlying type",
	"store of one fixed-size descriptor through the pointer parameter",
}

// pointerDescriptorInitCopied is the store's own statement of the boundary that
// makes a descriptor copy constant: it belongs to the statement that copies, so the
// declaration's evidence does not repeat it.
const pointerDescriptorInitCopied = "whatever length or capacity the value it names holds"

var pointerScalarInitForbidden = append([]string{"nil", "storage", "allocat", "valid execution"}, setterForbidden...)

// checkPointerScalarInit is the positive check every supported shape shares: the
// declaration and both statements take the established bound with no assumption and
// no foreign fact, and the proof carries the required phrases and none of the
// forbidden ones.
func checkPointerScalarInit(t *testing.T, src, function, store, closing string, family []string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	declaration := declarationOf(t, report, function)
	if got := describeBound(declaration); got != establishedBound {
		t.Fatalf("%s reports %s, want %s\n  reason: %s", function, got, establishedBound, declaration.Reason)
	}
	wantNoCarriedFacts(t, declaration)
	if carriesAForeignFact(declaration) {
		t.Errorf("%s carried foreign facts: %+v", function, declaration)
	}
	phrases := append(append([]string{}, pointerScalarInitProof...), family...)
	proof := declaration.Reason + " " + strings.Join(declaration.Time.Evidence, " ")
	for _, phrase := range phrases {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the proof of %s lacks %q:\n%s", function, phrase, proof)
		}
	}
	for _, phrase := range pointerScalarInitForbidden {
		if strings.Contains(proof, phrase) {
			t.Errorf("the proof of %s carries %q:\n%s", function, phrase, proof)
		}
	}
	// The store and the return each carry the bound on their own record.
	for _, anchor := range []string{store, closing} {
		wantNoCarriedFacts(t, wantAt(t, report, src, analysis.TargetStatement, anchor, establishedBound))
	}
}

// wantUnknownDecl asserts one named declaration of an already analyzed report
// claims no bound, so a fixture is never analyzed twice to list its refusals.
func wantUnknownDecl(t *testing.T, report analysis.Report, function string) {
	t.Helper()
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("%s reports %s, want %s\n  reason: %s", function, got, boundUnknown, result.Reason)
	}
}

// TestPointerScalarInitCoversTheBoundaryScalars covers the predeclared scalar
// families the proof reads: the signed and unsigned integers, the byte and rune
// aliases, the floats, the complex pair and the boolean. Each defined target has
// the identical underlying type, so the conversion is genuine and the whole shape
// is established. The predeclared aliases resolve to basic types, which is what
// keeps them inside the rule.
func TestPointerScalarInitCoversTheBoundaryScalars(t *testing.T) {
	for _, tc := range []struct{ name, scalar, target, function string }{
		{"int", "int", "Count", "InitInt"},
		{"uint8 as byte", "byte", "Code", "InitByte"},
		{"rune", "rune", "Glyph", "InitRune"},
		{"bool", "bool", "Flag", "InitFlag"},
		{"float32", "float32", "Rate", "InitRate"},
		{"complex64", "complex64", "Pair", "InitPair"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("type "+tc.target+" "+tc.scalar,
				"func "+tc.function+"(x "+tc.scalar+", out *"+tc.scalar+") *"+tc.target+
					" { *out = x; return (*"+tc.target+")(out) }")
			checkPointerScalarInit(t, src, tc.function, "*out = x", "return (*"+tc.target+")(out)",
				pointerScalarInitScalarProof)
		})
	}
}

// TestPointerScalarInitMotivator checks the motivating declaration end to end: the
// same fixture as the guide's example.
func TestPointerScalarInitMotivator(t *testing.T) {
	const src = `package demo

type Count int

func initCount(x int, out *int) *Count {
	*out = x
	return (*Count)(out)
}
`
	checkPointerScalarInit(t, src, "initCount", "*out = x", "return (*Count)(out)",
		pointerScalarInitScalarProof)
}

// TestPointerDescriptorInitCoversTheDescriptorTypes covers the descriptor family
// the rule reads: the predeclared string and unnamed slices of predeclared
// fixed-width scalar and string elements. Each defined target has the identical
// underlying type, so the conversion is genuine and the whole shape is established.
// Nothing here says anything about the length or the capacity of the value a
// descriptor names.
func TestPointerDescriptorInitCoversTheDescriptorTypes(t *testing.T) {
	for _, tc := range []struct{ name, value, target, function string }{
		{"string", "string", "Text", "InitText"},
		{"[]byte", "[]byte", "Bytes", "InitBytes"},
		{"[]uint8", "[]uint8", "Octets", "InitOctets"},
		{"[]rune", "[]rune", "Glyphs", "InitGlyphs"},
		{"[]int", "[]int", "Counters", "InitCounters"},
		{"[]float32", "[]float32", "Rates", "InitRates"},
		{"[]bool", "[]bool", "Flags", "InitFlags"},
		{"[]complex64", "[]complex64", "Pairs", "InitPairs"},
		{"[]string", "[]string", "Names", "InitNames"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("type "+tc.target+" "+tc.value,
				"func "+tc.function+"(x "+tc.value+", out *"+tc.value+") *"+tc.target+
					" { *out = x; return (*"+tc.target+")(out) }")
			checkPointerScalarInit(t, src, tc.function, "*out = x", "return (*"+tc.target+")(out)",
				pointerDescriptorInitProof)
		})
	}
}

// TestPointerDescriptorInitMotivator checks the shape the pinned sample holds,
// with the pointer parameter named `p` rather than `out`: the rule matches the
// parameter objects, not their spelling.
func TestPointerDescriptorInitMotivator(t *testing.T) {
	const src = `package demo

type Bytes []byte

func Init(x []byte, p *[]byte) *Bytes {
	*p = x
	return (*Bytes)(p)
}
`
	checkPointerScalarInit(t, src, "Init", "*p = x", "return (*Bytes)(p)", pointerDescriptorInitProof)
}

// TestPointerDescriptorInitClaimsNoLengthOrCapacity pins the boundary that makes
// the descriptor bound constant and the scope it keeps. A time proof alone
// establishes nothing about space, neither statement leaks a bound the declaration
// did not earn, and a caller stays unknown whatever it passes.
func TestPointerDescriptorInitClaimsNoLengthOrCapacity(t *testing.T) {
	src := decl("type Bytes []byte",
		"func InitBytes(x []byte, out *[]byte) *Bytes { *out = x; return (*Bytes)(out) }",
		"func CallInitBytes(x []byte, out *[]byte) *Bytes { return InitBytes(x, out) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	declaration := declarationOf(t, report, "InitBytes")
	if got := describeBound(declaration); got != establishedBound {
		t.Fatalf("InitBytes reports %s, want %s\n  reason: %s", got, establishedBound, declaration.Reason)
	}
	wantNoCarriedFacts(t, declaration)
	if carriesAForeignFact(declaration) {
		t.Errorf("InitBytes carried foreign facts: %+v", declaration)
	}
	for _, anchor := range []string{"*out = x", "return (*Bytes)(out)"} {
		wantNoCarriedFacts(t, wantAt(t, report, src, analysis.TargetStatement, anchor, establishedBound))
	}
	store := wantAt(t, report, src, analysis.TargetStatement, "*out = x", establishedBound)
	if !strings.Contains(strings.Join(store.Time.Evidence, " "), pointerDescriptorInitCopied) {
		t.Errorf("the store does not name the descriptor boundary:\n%s",
			strings.Join(store.Time.Evidence, "\n"))
	}
	wantUnknownDecl(t, report, "CallInitBytes")
}

// pointerDescriptorInitRefusals holds the well-typed near misses of the descriptor
// family. Every one stays unknown and records no statement proof of its own.
const pointerDescriptorInitRefusals = `package demo

type Bytes []byte

type Text string

type Num int

type BytesAlias = []byte

type Named Bytes

type Numbers []Num

type Words []Text

// AliasedElements spells its element through the alias below. types.Identical
// erases that alias, so the underlying type alone would read the target as a
// plain []byte, but the element object is the alias and not the basic type.
type AliasedElements []Byte

type Grid [][]byte

type Mapping map[string]int

type Byte = byte

type TextAlias = string

var cast func(*[]byte) *Bytes

// The input is a defined slice, not an unnamed one.
func NamedInput(x Named, out *Named) *Bytes { *out = x; return (*Bytes)(out) }

// The input is an alias of the slice.
func AliasedInput(x BytesAlias, out *BytesAlias) *Bytes { *out = x; return (*Bytes)(out) }

// The pointer parameter points through an alias of the slice.
func AliasedPointee(x []byte, out *BytesAlias) *Bytes { *out = x; return (*Bytes)(out) }

// The input's element is an alias the checker erases, and the pointee is plain.
func InputAliasedElem(x []Byte, out *[]byte) *Bytes { *out = x; return (*Bytes)(out) }

// The pointee's element is an alias the checker erases, and the input is plain.
func PointeeAliasedElem(x []byte, out *[]Byte) *Bytes { *out = x; return (*Bytes)(out) }

// The target's own element is an alias the checker erases, under a plain input
// and a plain pointee, so the deeper reading of the target is the only refusal.
func AliasedTargetElem(x []byte, out *[]byte) *AliasedElements { *out = x; return (*AliasedElements)(out) }

// The element is a named scalar.
func NamedElem(x []Num, out *[]Num) *Numbers { *out = x; return (*Numbers)(out) }

// The element is a named string.
func NamedStringElem(x []Text, out *[]Text) *Words { *out = x; return (*Words)(out) }

// The element is itself a slice.
func Nested(x [][]byte, out *[][]byte) *Grid { *out = x; return (*Grid)(out) }

// The value is a map, which this rule does not read as a descriptor.
func Mapped(x map[string]int, out *map[string]int) *Mapping { *out = x; return (*Mapping)(out) }

// The stored value is a slice expression, not the parameter itself.
func Sliced(x []byte, out *[]byte) *Bytes { *out = x[:1]; return (*Bytes)(out) }

// The stored value is an empty slice literal, not the parameter.
func Empty(x []byte, out *[]byte) *Bytes { *out = []byte{}; return (*Bytes)(out) }

// The stored value is nil, not the parameter.
func Cleared(x []byte, out *[]byte) *Bytes { *out = nil; return (*Bytes)(out) }

// The conversion converts another pointer, not the parameter.
func WrongPointer(x []byte, out *[]byte) *Bytes { *out = x; return (*Bytes)(&x) }

// The return calls a function instead of converting.
func Cast(x []byte, out *[]byte) *Bytes { *out = x; return cast(out) }

// A guard adds work the two-statement body refuses.
func Guarded(x []byte, out *[]byte) *Bytes { if out == nil { return nil }; *out = x; return (*Bytes)(out) }

// The target is an alias, not a defined type.
func AliasTarget(x string, out *string) *TextAlias { *out = x; return (*TextAlias)(out) }
`

// TestPointerDescriptorInitRefusals asserts every well-typed near miss stays
// unknown, and that no statement in the fixture earns a bound of its own.
func TestPointerDescriptorInitRefusals(t *testing.T) {
	report, _ := analyzeSource(t, pointerDescriptorInitRefusals)
	if report.IllTyped {
		t.Fatalf("the refusals fixture must be well typed: %v\n  source: %s",
			report.TypeErrors, pointerDescriptorInitRefusals)
	}
	for _, function := range []string{"NamedInput", "AliasedInput", "AliasedPointee", "InputAliasedElem",
		"PointeeAliasedElem", "AliasedTargetElem", "NamedElem", "NamedStringElem", "Nested", "Mapped",
		"Sliced", "Empty", "Cleared", "WrongPointer", "Cast", "Guarded", "AliasTarget"} {
		wantUnknownDecl(t, report, function)
	}
	for _, result := range report.Results {
		if result.Kind == analysis.TargetStatement && result.Time.Supported() {
			t.Errorf("a refusal earned a statement bound: %s", result.Reason)
		}
	}
}

// TestPointerInitRefusesAShadowedPredeclaredName covers the guard the Universe
// reading provides. A package that declares one of the predeclared names gives that
// name a different type, so every family the rule reads leaves the shape, whether
// the declaration shadows the whole value or only a slice's element.
func TestPointerInitRefusesAShadowedPredeclaredName(t *testing.T) {
	const src = `package demo

type Count float64

type Bytes []int

type int = float64

type byte = int

type string = Count

// The input is the package's own int, not the predeclared one.
func ShadowedScalar(x int, out *int) *Count { *out = x; return (*Count)(out) }

// The input is the package's own string alias.
func ShadowedString(x string, out *string) *Count { *out = x; return (*Count)(out) }

// The element is the package's own byte, so the slice is not one the rule reads.
func ShadowedElem(x []byte, out *[]byte) *Bytes { *out = x; return (*Bytes)(out) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture must be well typed: %v\n  source: %s", report.TypeErrors, src)
	}
	for _, function := range []string{"ShadowedScalar", "ShadowedString", "ShadowedElem"} {
		wantUnknownDecl(t, report, function)
	}
}

// TestPointerDescriptorInitRefusesABrokenTarget covers the false proof the scalar
// family already refuses, on a descriptor target the checker still holds a usable
// type for. The duplicate declaration is the whole fault: the recovered underlying
// type is the plain `[]byte`, the conversion is genuine and the body carries no
// type error, so only the broken-name index turns the proof away. Neither statement
// of the refused declaration keeps a record, and a sound initializer beside it
// keeps its own rather than inheriting a package-wide veto.
func TestPointerDescriptorInitRefusesABrokenTarget(t *testing.T) {
	src := decl("type Bytes []byte", "type Bytes []byte",
		"func Work(x []byte, out *[]byte) *Bytes { *out = x; return (*Bytes)(out) }",
		pointerScalarInitCount,
		"func Keep(n int, p *int) *Count { *p = n; return (*Count)(p) }")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the checker must reject the duplicate declaration: %s", src)
	}
	wantUnknownDecl(t, report, "Work")
	for _, anchor := range []string{"*out = x", "return (*Bytes)(out)"} {
		wantAt(t, report, src, analysis.TargetStatement, anchor, boundUnknown)
	}
	kept := declarationOf(t, report, "Keep")
	if got := describeBound(kept); got != establishedBound {
		t.Errorf("Keep reports %s beside the duplicate target, want %s\n  reason: %s",
			got, establishedBound, kept.Reason)
	}
	for _, anchor := range []string{"*p = n", "return (*Count)(p)"} {
		wantAt(t, report, src, analysis.TargetStatement, anchor, establishedBound)
	}
}

// TestPointerScalarInitClaimsNoStorageOrCaller pins the boundaries: the proof
// claims no storage measure, the conversion expression keeps its own unknown cost,
// and a caller of the proved function stays unknown.
func TestPointerScalarInitClaimsNoStorageOrCaller(t *testing.T) {
	src := decl(pointerScalarInitCount, pointerScalarInitFunc("InitCount"),
		"func CallInit(x int, out *int) *Count { return InitCount(x, out) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	if declaration := declarationOf(t, report, "InitCount"); declaration.Space != nil {
		t.Errorf("a time proof alone cannot establish space: %+v", declaration.Space)
	}
	wantAt(t, report, src, analysis.TargetExpression, "(*Count)(out)", boundUnknown)
	wantUnknownDecl(t, report, "CallInit")
}

// pointerScalarInitRefusals holds the well-typed near misses. Every one stays
// unknown: the rule reads the input's predeclared width or fixed-size descriptor,
// the pointee and the result element as the types the source spells, the exact
// parameter as the stored value and converted pointer, a genuine conversion, and
// exactly these two statements.
const pointerScalarInitRefusals = `package demo

` + pointerScalarInitCount + `

type Num int

type Alias = int

type CountAlias = Count

type CountPtr = *Count

type IntPtr = *int

type Numbers []Num

var conv *func(*int) *Count

// The input is a named type, not the predeclared scalar.
func NamedInput(x Num, out *Num) *Count { *out = x; return (*Count)(out) }

// The target is an alias, not a defined type.
func AliasTarget(x int, out *int) *Alias { *out = x; return (*Alias)(out) }

// The conversion target is a real alias of Count.
func AliasedTarget(x int, out *int) *Count { *out = x; return (*CountAlias)(out) }

// The declared result is an alias of the pointer type.
func AliasedResult(x int, out *int) CountPtr { *out = x; return (*Count)(out) }

// The pointer parameter is an alias of the pointer type.
func AliasedPointer(x int, out IntPtr) *Count { *out = x; return (*Count)(out) }

// The result element is an alias of the target, which the checker erases.
func AliasedElem(x int, out *int) *CountAlias { *out = x; return (*Count)(out) }

// The pointer parameter points through an alias of the scalar.
func AliasedPointee(x int, out *Alias) *Count { *out = x; return (*Count)(out) }

// The stored value is an expression, not the parameter itself.
func Bumped(x int, out *int) *Count { *out = x + 1; return (*Count)(out) }

// A guard adds work the two-statement body refuses.
func Guarded(x int, out *int) *Count { if out == nil { return nil }; *out = x; return (*Count)(out) }

// The return hands back the pointer without the conversion.
func Direct(x int, out *int) *int { *out = x; return out }

// The result is named.
func NamedResult(x int, out *int) (result *Count) { *out = x; return (*Count)(out) }

// The input is a slice of a named element, not a predeclared one.
func NamedElements(x []Num, out *[]Num) *Numbers { *out = x; return (*Numbers)(out) }

// A third parameter is extra work the two-parameter shape refuses.
func Tailed(x int, out *int, tail int) *Count { *out = x; return (*Count)(out) }

// The conversion converts another pointer, not the parameter.
func WrongPointer(x int, out *int) *Count { *out = x; return (*Count)(&x) }

// The spelling of a conversion is a call through a function pointer.
func Called(x int, out *int) *Count { *out = x; return (*conv)(out) }

func castCount(p *int) *Count { return (*Count)(p) }

// The return calls a function instead of converting.
func Cast(x int, out *int) *Count { *out = x; return castCount(out) }
`

// TestPointerScalarInitRefusals asserts every well-typed near miss stays unknown
// and records no statement proof of its own, from one analysis.
func TestPointerScalarInitRefusals(t *testing.T) {
	report, _ := analyzeSource(t, pointerScalarInitRefusals)
	if report.IllTyped {
		t.Fatalf("the refusals fixture must be well typed: %v\n  source: %s",
			report.TypeErrors, pointerScalarInitRefusals)
	}
	for _, function := range []string{"NamedInput", "AliasTarget", "AliasedTarget", "AliasedResult",
		"AliasedPointer", "AliasedElem", "AliasedPointee", "Bumped", "Guarded", "Direct", "NamedResult",
		"NamedElements", "Tailed", "WrongPointer", "Called", "castCount", "Cast"} {
		wantUnknownDecl(t, report, function)
	}
	wantAt(t, report, pointerScalarInitRefusals, analysis.TargetStatement, "*out = x + 1", boundUnknown)
}

// TestPointerScalarInitMismatchedUnderlying keeps the checker in charge of the
// conversion the target refuses: a defined target whose underlying type differs
// from the input's is not convertible, so the declaration is ill typed.
func TestPointerScalarInitMismatchedUnderlying(t *testing.T) {
	const src = `package demo

type Count int32

func Narrow(x int, out *int) *Count { *out = x; return (*Count)(out) }
`
	checkGuardIllTyped(t, src, "Narrow")
}

// TestPointerScalarInitRefusesABrokenTarget covers the false proof a duplicate
// declaration of the target used to produce. go/types keeps a usable type for a
// redeclared name, so the recovered type alone would prove the claim on a package
// the checker rejects, and only the broken-name index turns the proof away. The
// refusal lands after the shape was read, so neither statement keeps a record, and
// a sound target beside a faulty declaration keeps its proof rather than inheriting
// a package-wide veto.
func TestPointerScalarInitRefusesABrokenTarget(t *testing.T) {
	for _, tc := range []struct{ name, target string }{
		{"the scalar first", "type Count int\n\ntype Count string"},
		{"the scalar second", "type Count string\n\ntype Count int"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.target, pointerScalarInitFunc("Work"))
			report, _ := analyzeSource(t, src)
			if !report.IllTyped {
				t.Fatalf("the checker must reject the duplicate declaration: %s", src)
			}
			wantUnknownDecl(t, report, "Work")
			for _, anchor := range []string{"*out = x", "return (*Count)(out)"} {
				wantAt(t, report, src, analysis.TargetStatement, anchor, boundUnknown)
			}
		})
	}
	kept := decl("type Broken struct{ X int; X string }", pointerScalarInitCount,
		pointerScalarInitFunc("Kept"))
	report, _ := analyzeSource(t, kept)
	if !report.IllTyped {
		t.Fatalf("the checker must reject the faulty declaration: %s", kept)
	}
	if declaration := declarationOf(t, report, "Kept"); describeBound(declaration) != establishedBound {
		t.Errorf("Kept reports %s beside a faulty declaration, want %s\n  reason: %s",
			describeBound(declaration), establishedBound, declaration.Reason)
	}
}

// TestPointerScalarInitRefusesABrokenDerivation covers the false proof a derived
// target used to produce. go/types keeps a usable object for `type Count Base`
// even when the checker rejects Base itself, so a faulty declaration one level up
// reached the conversion target only through the name the source reads. The refusal
// follows the declaration graph, not the spelling: a parenthesized name, a chain of
// any length and a target declared before its own base are read the same way, a
// faulty cycle terminates, and a sound chain beside the defect keeps its proof.
func TestPointerScalarInitRefusesABrokenDerivation(t *testing.T) {
	// work is the declaration every fixture carries, over the target the case names.
	const work = "func Work(x int, out *int) *Count { *out = x; return (*Count)(out) }"
	for _, tc := range []struct{ name, types string }{
		{"one derived name", "type Base int\n\ntype Base int\n\ntype Count Base"},
		{"a parenthesized name", "type Base int\n\ntype Base int\n\ntype Count (Base)"},
		{"a chain of two", "type Base int\n\ntype Base int\n\ntype Mid Base\n\ntype Count Mid"},
		{"through an alias", "type Base int\n\ntype Base int\n\ntype Alias = Base\n\ntype Count Alias"},
		{"declared before its base", "type Count Base\n\ntype Base int\n\ntype Base int"},
		{"a faulty cycle", "type Ping Pong\n\ntype Pong Ping\n\ntype Count Ping"},
		{"an instantiated base", "type Base[T any] int\n\ntype Base[T any] string\n\ntype Count Base[bool]"},
		{
			"a nested type argument",
			"type Broken int\n\ntype Broken string\n\n" +
				"type Pair[A, B any] int\n\ntype Count Pair[[]Broken, int]",
		},
		{
			// The alias is the whole right-hand side's shape here, and a slice
			// carries no evidence that it derives from nothing faulty.
			"a faulty name behind a slice alias",
			"type Broken int\n\ntype Broken string\n\n" +
				"type Names = []Broken\n\ntype Wrap[T any] int\n\ntype Count Wrap[Names]",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.types, work)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped {
				t.Fatalf("the checker must reject the fixture: %v", report.TypeErrors)
			}
			wantUnknownDecl(t, report, "Work")
			for _, anchor := range []string{"*out = x", "return (*Count)(out)"} {
				wantAt(t, report, src, analysis.TargetStatement, anchor, boundUnknown)
			}
		})
	}
}

// TestPointerScalarInitKeepsASoundDerivation pins the other side of the graph: a
// type derived from a sound base keeps the proof even beside a faulty declaration,
// because no faulty name reaches it. Two instantiations of one generic base split the
// same way: only the one whose type argument reads the faulty name loses its proof.
func TestPointerScalarInitKeepsASoundDerivation(t *testing.T) {
	src := decl("type Base int", "type Count Base",
		"func Work(x int, out *int) *Count { *out = x; return (*Count)(out) }",
		"type Broken int", "type Broken int", "type Derived Broken",
		"func Bad(x int, out *int) *Derived { *out = x; return (*Derived)(out) }",
		// Two instantiations of one generic base: the faulty name reaches only
		// the one whose argument reads it, and the healthy one keeps its proof.
		"type Names = []Broken", "type Box[T any] int",
		"type Tainted Box[Names]", "type Fresh Box[int]",
		"func Faulty(x int, out *int) *Tainted { *out = x; return (*Tainted)(out) }",
		"func Sound(x int, out *int) *Fresh { *out = x; return (*Fresh)(out) }")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the checker must reject the faulty declaration: %v", report.TypeErrors)
	}
	if declaration := declarationOf(t, report, "Work"); describeBound(declaration) != establishedBound {
		t.Errorf("Work reports %s beside a faulty declaration, want %s\n  reason: %s",
			describeBound(declaration), establishedBound, declaration.Reason)
	}
	for _, anchor := range []string{"*out = x", "return (*Count)(out)"} {
		wantAt(t, report, src, analysis.TargetStatement, anchor, establishedBound)
	}
	for _, name := range []string{"Bad", "Faulty"} {
		wantUnknownDecl(t, report, name)
	}
	if declaration := declarationOf(t, report, "Sound"); describeBound(declaration) != establishedBound {
		t.Errorf("Sound reports %s beside a faulty sibling instantiation, want %s\n  reason: %s",
			describeBound(declaration), establishedBound, declaration.Reason)
	}
}

// TestPointerScalarInitSiblingBrokenDerivation reads the same graph under a package
// selection, where the faulty base, the derived target and the declaration that
// reads it live in three different files, so the closure cannot rest on one file's
// declarations. Both file orders carry the same proof, and a target derived
// independently of the faulty name keeps it.
func TestPointerScalarInitSiblingBrokenDerivation(t *testing.T) {
	const base = "type Base int\n\ntype Base string\n\ntype Good int"
	const derived = "type Mid = (Base)\n\ntype Count Mid\n\ntype Fine Good"
	use := pointerScalarInitFunc("Work") +
		"\n\nfunc OK(x int, out *int) *Fine { *out = x; return (*Fine)(out) }"
	for _, paths := range [][2]string{{"a.go", "z.go"}, {"z.go", "a.go"}} {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput(paths[0], base),
			packageInput(paths[1], derived),
			packageInput("m.go", use),
		})
		report := packageReports(t, files, set)[2]
		wantUnknownDecl(t, report, "Work")
		kept := declarationOf(t, report, "OK")
		if got := describeBound(kept); got != establishedBound {
			t.Errorf("%s-%s: OK reports %s beside a faulty sibling chain, want %s\n  reason: %s",
				paths[0], paths[1], got, establishedBound, kept.Reason)
		}
	}
}

// TestPointerScalarInitSiblingType covers the declarations supplied by active
// sibling files: under a package selection the checker resolves the target in the
// sibling and the proof holds, while single-file analysis cannot resolve it and
// keeps the declaration unknown. A faulty target is read the same way from either
// file, so the proof never depends on which file holds the target. Both families
// the rule reads reach the target through a sibling the same way, and the
// descriptor's proof keeps its two statements beside its declaration.
func TestPointerScalarInitSiblingType(t *testing.T) {
	for _, testCase := range []struct {
		name, target, function, init string
		store, closing               string
		faulty                       []string
	}{
		{
			name: "a scalar target", target: pointerScalarInitCount, function: "InitCount",
			init: pointerScalarInitFunc("InitCount"), store: "*out = x", closing: "return (*Count)(out)",
			faulty: []string{
				"type Count int\n\ntype Count string",
				"type Count string\n\ntype Count int",
			},
		},
		{
			name: "a descriptor target", target: pointerDescriptorInitTarget, function: "InitBytes",
			init:  "func InitBytes(x []byte, out *[]byte) *Bytes { *out = x; return (*Bytes)(out) }",
			store: "*out = x", closing: "return (*Bytes)(out)",
			// The duplicate declaration is the whole fault here: the recovered
			// underlying type is still the plain `[]byte`, the conversion is genuine
			// and the body carries no type error, so only the broken name refuses.
			faulty: []string{"type Bytes []byte\n\ntype Bytes []byte"},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether([]source.Snapshot{
				packageInput("types.go", testCase.target),
				packageInput("init.go", testCase.init),
			})
			isolated, err := analysis.Analyze(files[1])
			if err != nil {
				t.Fatal(err)
			}
			if !isolated.IllTyped {
				t.Fatalf("the isolated fixture should not resolve the sibling type: %s", testCase.target)
			}
			wantUnknownDecl(t, isolated, testCase.function)
			report := packageReports(t, files, set)[1]
			declaration := declarationOf(t, report, testCase.function)
			if got := describeBound(declaration); got != establishedBound || len(declaration.Time.Assumptions) != 0 {
				t.Errorf("package %s: %s with %v assumptions\n  reason: %s",
					testCase.function, got, declaration.Time.Assumptions, declaration.Reason)
			}
			src := "package p\n" + testCase.init + "\n"
			for _, anchor := range []string{testCase.store, testCase.closing} {
				wantNoCarriedFacts(t,
					wantAt(t, report, src, analysis.TargetStatement, anchor, establishedBound))
			}
			for _, target := range testCase.faulty {
				broken, brokenSet := syntax.DiscoverTogether([]source.Snapshot{
					packageInput("types.go", target),
					packageInput("init.go", testCase.init),
				})
				wantUnknownDecl(t, packageReports(t, broken, brokenSet)[1], testCase.function)
			}
		})
	}
}
