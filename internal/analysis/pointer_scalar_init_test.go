package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The pointer-initialized scalar form initializes one scalar through a pointer
// parameter and returns the same pointer converted to point at a package-local
// defined scalar type.
const pointerScalarInitCount = "type Count int"

func pointerScalarInitFunc(name string) string {
	return "func " + name + "(x int, out *int) *Count { *out = x; return (*Count)(out) }"
}

// pointerScalarInitProof is what the declaration states, and
// pointerScalarInitForbidden is what it never claims: no nil guarantee, no storage
// and no safety wording.
var pointerScalarInitProof = []string{
	"one store through the pointer parameter and one return of the converted pointer",
	"predeclared fixed-width numeric or boolean type",
	"points to exactly that scalar",
	"package-local defined scalar type with the identical underlying type",
	"copying one fixed-size pointer",
}

var pointerScalarInitForbidden = append([]string{"nil", "storage", "allocat", "valid execution"}, setterForbidden...)

// checkPointerScalarInit is the positive check every supported shape shares: the
// declaration and both statements take the established bound with no assumption and
// no foreign fact, and the proof carries the required phrases and none of the
// forbidden ones.
func checkPointerScalarInit(t *testing.T, src, function, store, closing string) {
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
	proof := declaration.Reason + " " + strings.Join(declaration.Time.Evidence, " ")
	for _, phrase := range pointerScalarInitProof {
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
			checkPointerScalarInit(t, src, tc.function, "*out = x", "return (*"+tc.target+")(out)")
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
	checkPointerScalarInit(t, src, "initCount", "*out = x", "return (*Count)(out)")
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
// unknown: the rule reads the input's predeclared width, the pointee and the result
// element as the types the source spells, the exact parameter as the stored value
// and converted pointer, a genuine conversion, and exactly these two statements.
const pointerScalarInitRefusals = `package demo

` + pointerScalarInitCount + `

type Num int

type Alias = int

type CountAlias = Count

type CountPtr = *Count

type IntPtr = *int

type Text string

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

// The input is a string, which has no fixed width.
func Words(s string, out *string) *Text { *out = s; return (*Text)(out) }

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
		"Words", "Tailed", "WrongPointer", "Called", "castCount", "Cast"} {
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
// file, so the proof never depends on which file holds the target.
func TestPointerScalarInitSiblingType(t *testing.T) {
	init := pointerScalarInitFunc("InitCount")
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("types.go", pointerScalarInitCount),
		packageInput("init.go", init),
	})
	isolated, err := analysis.Analyze(files[1])
	if err != nil {
		t.Fatal(err)
	}
	if !isolated.IllTyped {
		t.Fatal("the isolated fixture should not resolve the sibling type")
	}
	wantUnknownDecl(t, isolated, "InitCount")
	declaration := declarationOf(t, packageReports(t, files, set)[1], "InitCount")
	if got := describeBound(declaration); got != establishedBound || len(declaration.Time.Assumptions) != 0 {
		t.Errorf("package InitCount: %s with %v assumptions\n  reason: %s",
			got, declaration.Time.Assumptions, declaration.Reason)
	}
	for _, target := range []string{
		"type Count int\n\ntype Count string",
		"type Count string\n\ntype Count int",
	} {
		broken, brokenSet := syntax.DiscoverTogether([]source.Snapshot{
			packageInput("types.go", target),
			packageInput("init.go", init),
		})
		wantUnknownDecl(t, packageReports(t, broken, brokenSet)[1], "InitCount")
	}
}
