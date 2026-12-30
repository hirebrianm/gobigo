package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The two motivating declarations.
const (
	resetBytesReader = `type Reader struct {
	s        []byte
	i        int64
	prevRune int
}

func (r *Reader) Reset(b []byte) { *r = Reader{b, 0, -1} }`

	resetStringReader = `type TextReader struct {
	s        string
	i        int64
	prevRune int
}

func (t *TextReader) Reset(s string) { *t = TextReader{s, 0, -1} }`
)

// resetProof is what every supported shape states; resetForbidden is what it
// never claims.
var resetProof = []string{
	"the entire body is one assignment and performs no other work",
	"positional struct literal of the receiver's own type",
	"one fixed-size descriptor",
	"fixed-width scalar written from a numeric or signed integer literal",
	"fixed number of stores independent of the length of the input",
	"traverses none of the data a field refers to",
}

var resetForbidden = append([]string{"nil", "storage", "allocat", "valid execution"}, setterForbidden...)

// checkStructReset is the positive check every supported shape shares, over a
// report the caller already holds: the declaration takes the established bound
// with no assumption and no foreign fact, the assignment it covers carries the
// bound on its own record, and the proof carries the required phrases and none
// of the forbidden ones. The caller owns the type-check assertion, because an
// ill-typed fixture can still hold a sound declaration.
func checkStructReset(t *testing.T, report analysis.Report, src, function, anchor string) {
	t.Helper()
	declaration := declarationOf(t, report, function)
	if got := describeBound(declaration); got != establishedBound {
		t.Fatalf("%s reports %s, want %s\n  reason: %s", function, got, establishedBound, declaration.Reason)
	}
	if len(declaration.Time.Assumptions) != 0 || declaration.Space != nil {
		t.Errorf("%s carried facts: %+v", function, declaration)
	}
	if carriesAForeignFact(declaration) {
		t.Errorf("%s carried foreign facts: %+v", function, declaration)
	}
	proof := declaration.Reason + " " + strings.Join(declaration.Time.Evidence, " ")
	for _, phrase := range resetProof {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the proof of %s lacks %q:\n%s", function, phrase, proof)
		}
	}
	for _, phrase := range resetForbidden {
		if strings.Contains(proof, phrase) {
			t.Errorf("the proof of %s carries %q:\n%s", function, phrase, proof)
		}
	}
	store := wantAt(t, report, src, analysis.TargetStatement, anchor, establishedBound)
	if len(store.Time.Assumptions) != 0 || store.Space != nil || len(store.Time.Evidence) == 0 {
		t.Errorf("%s's assignment carried facts: %+v", function, store)
	}
	if !strings.Contains(store.Reason, "store of one fixed-size struct value through the receiver pointer") {
		t.Errorf("%s's assignment reason changed: %s", function, store.Reason)
	}
}

// TestStructResetBothFamilies covers the two motivating declarations: the
// byte-slice reader and the string reader. Each takes the established bound on
// the declaration and on the single assignment, and neither bound depends on
// the length or the capacity of the input.
func TestStructResetBothFamilies(t *testing.T) {
	for _, tc := range []struct{ name, src, function, anchor string }{
		{"bytes.Reader.Reset", resetBytesReader, "Reset", "*r = Reader{b, 0, -1}"},
		{"strings.Reader.Reset", resetStringReader, "Reset", "*t = TextReader{s, 0, -1}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package demo\n\n" + tc.src + "\n"
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
			}
			checkStructReset(t, report, src, tc.function, tc.anchor)
		})
	}
}

// TestStructResetAliases covers the true aliases of the two parameter families
// and the two spellings of the receiver's own type: an alias of the parameter
// type, a field declared through an alias, the literal spelled through an
// alias of the receiver type and the receiver spelled through an alias. Each
// alias resolves to the very type go/types resolves there, so every shape
// stays inside the rule.
func TestStructResetAliases(t *testing.T) {
	const src = `package demo

type Bytes = []byte

type Str = string

type Bin struct{ s []byte; i int }

func (b *Bin) Reset(x Bytes) { *b = Bin{x, 0} }

type StrBox struct{ s Str; i int }

func (s *StrBox) ResetStr(x string) { *s = StrBox{x, 0} }

type R = Bin

func (b *R) ResetAliased(x Bytes) { *b = R{x, 0} }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	checkStructReset(t, report, src, "Reset", "*b = Bin{x, 0}")
	checkStructReset(t, report, src, "ResetStr", "*s = StrBox{x, 0}")
	checkStructReset(t, report, src, "ResetAliased", "*b = R{x, 0}")
}

// TestStructResetEmptyAndSharedInputs pins the boundary the proof states: the
// declaration keeps its established bound whatever the caller hands it — an
// empty value, a shared backing store or a conversion — and no caller gains a
// bound from the reset.
func TestStructResetEmptyAndSharedInputs(t *testing.T) {
	const src = `package demo

` + resetBytesReader + `

func Empty(r *Reader) { r.Reset([]byte{}) }

func Shared(a, b *Reader) { b.Reset(a.s) }

func FromText(r *Reader, s string) { r.Reset([]byte(s)) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	declaration := declarationOf(t, report, "Reset")
	if got := describeBound(declaration); got != establishedBound {
		t.Fatalf("Reset reports %s, want %s\n  reason: %s", got, establishedBound, declaration.Reason)
	}
	if !strings.Contains(strings.Join(declaration.Time.Evidence, " "),
		"independent of the length of the input") {
		t.Errorf("the proof does not name the length boundary:\n%s",
			strings.Join(declaration.Time.Evidence, "\n"))
	}
	for _, caller := range []string{"Empty", "Shared", "FromText"} {
		wantUnknownDecl(t, report, caller)
	}
}

// structResetRefusals holds the well-typed near misses of the rule. Each stays
// unknown: the rule is specific about the receiver, the parameter, the literal
// and every element of it. The receiver type is spelled here without the
// motivating method, so every assignment anchor below is unique.
const structResetRefusals = `package demo

type Reader struct {
	s        []byte
	i        int64
	prevRune int
}

type Bytes []byte

type Boxed struct{ s Bytes; i int }

type Padded struct{ s []byte; m map[string]int }

type IBoxed struct{ v any; i int }

type Blanked struct{ s []byte; _ int }

type Empty2 struct{}

var shared []byte

var elsewhere *Reader

const zero = 0

func nextInt() int { return 1 }

func (r *Reader) ResetKeyed(b []byte) { *r = Reader{s: b, i: 0, prevRune: -1} }

func (r *Reader) ResetGlobal(b []byte) { *r = Reader{shared, 0, -1} }

func (r *Reader) ResetConv(b []byte) { *r = Reader{[]byte(b), 0, -1} }

func (r *Reader) ResetComputed(b []byte) { *r = Reader{b, 0, len(b)} }

func (r *Reader) ResetCall(b []byte) { *r = Reader{b, 0, nextInt()} }

func (r *Reader) ResetNamed(b []byte) { *r = Reader{b, zero, -1} }

func (p *Padded) ResetMap(b []byte) { *p = Padded{b, nil} }

// The first field is an interface, so the parameter would be boxed.
func (i *IBoxed) ResetBoxed(b []byte) { *i = IBoxed{b, 0} }

func (b *Boxed) ResetDefined(x Bytes) { *b = Boxed{x, 0} }

func (b *Blanked) ResetBlank(x []byte) { *b = Blanked{x, 0} }

func (e *Empty2) ResetEmpty(b []byte) { *e = Empty2{} }

func (r *Reader) ResetElsewhere(b []byte) { *elsewhere = Reader{b, 0, -1} }

func (r *Reader) ResetTwo(b []byte, n int) { *r = Reader{b, 0, -1} }

func (r *Reader) ResetResult(b []byte) int { *r = Reader{b, 0, -2}; return 0 }

func (r *Reader) ResetExtra(b []byte) { r.i = 0; *r = Reader{b, 1, -1} }

func (r *Reader) ResetGuarded(c []byte) { if c == nil { return }; *r = Reader{c, 0, -1} }
`

// TestStructResetRefusals asserts every well-typed near miss stays unknown,
// and that no refused assignment earns a statement bound of its own.
func TestStructResetRefusals(t *testing.T) {
	report, _ := analyzeSource(t, structResetRefusals)
	if report.IllTyped {
		t.Fatalf("the refusals fixture must be well typed: %v\n  source: %s",
			report.TypeErrors, structResetRefusals)
	}
	for _, function := range []string{"ResetKeyed", "ResetGlobal", "ResetConv", "ResetComputed",
		"ResetCall", "ResetNamed", "ResetMap", "ResetBoxed", "ResetDefined", "ResetBlank",
		"ResetEmpty", "ResetElsewhere", "ResetTwo", "ResetResult", "ResetExtra", "ResetGuarded"} {
		wantUnknownDecl(t, report, function)
	}
	for _, anchor := range []string{"*r = Reader{s: b, i: 0, prevRune: -1}", "*r = Reader{shared, 0, -1}",
		"*r = Reader{[]byte(b), 0, -1}", "*r = Reader{b, 0, len(b)}", "*r = Reader{b, 0, nextInt()}",
		"*r = Reader{b, zero, -1}", "*p = Padded{b, nil}", "*i = IBoxed{b, 0}", "*b = Boxed{x, 0}",
		"*b = Blanked{x, 0}", "*e = Empty2{}", "*elsewhere = Reader{b, 0, -1}", "*r = Reader{b, 0, -1}",
		"*r = Reader{b, 0, -2}", "*r = Reader{b, 1, -1}", "*r = Reader{c, 0, -1}"} {
		wantAt(t, report, structResetRefusals, analysis.TargetStatement, anchor, boundUnknown)
	}
}

// TestStructResetMalformedReceiver covers the duplicate declaration the
// checker still holds a usable type for: the receiver struct is marked broken,
// so the reset refuses and neither target keeps a record, while a sound reset
// beside it keeps its own proof rather than inheriting a package-wide veto.
func TestStructResetMalformedReceiver(t *testing.T) {
	const src = `package demo

type Reader struct{ s []byte; i int64; prevRune int }

type Reader struct{ s []byte; i int64; prevRune int }

func (r *Reader) Reset(b []byte) { *r = Reader{b, 0, -1} }

type Other struct{ s []byte; i int }

func (o *Other) ResetOther(b []byte) { *o = Other{b, 0} }
`
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the checker must reject the duplicate declaration: %s", src)
	}
	wantUnknownDecl(t, report, "Reset")
	wantAt(t, report, src, analysis.TargetStatement, "*r = Reader{b, 0, -1}", boundUnknown)
	kept := declarationOf(t, report, "ResetOther")
	if got := describeBound(kept); got != establishedBound {
		t.Errorf("ResetOther reports %s beside the duplicate target, want %s\n  reason: %s",
			got, establishedBound, kept.Reason)
	}
}

// TestStructResetMalformedField covers the struct the checker rejected inside:
// the type error, not the rule, is found first, and the declaration then
// reports an unknown bound.
func TestStructResetMalformedField(t *testing.T) {
	const src = `package demo

type Broken struct {
	s []byte
	x missing
}

func (b *Broken) Reset(v []byte) { *b = Broken{v, 0} }
`
	checkGuardIllTyped(t, src, "Reset")
}

// TestStructResetShadowedPredeclaredName covers the guard the predeclared
// reading provides. What decides is type identity, not spelling: a package that
// redeclares one of the two names over a different type gives that spelling a
// different type and the reset over it leaves the shape, while a reset over the
// untouched name beside it keeps its proof.
func TestStructResetShadowedPredeclaredName(t *testing.T) {
	const src = `package demo

type byte = int

type Ints struct{ s []int; i int }

func (b *Ints) Reset(x []byte) { *b = Ints{x, 0} }

type Strings struct{ s string; i int }

func (s *Strings) ResetText(x string) { *s = Strings{x, 0} }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture must be well typed: %v\n  source: %s", report.TypeErrors, src)
	}
	// The []byte spelling now reads []int, so the reset over it refuses.
	wantUnknownDecl(t, report, "Reset")
	// The clean neighbor over the untouched predeclared name keeps its proof.
	checkGuardReturn(t, src, "ResetText", establishedBound, 0)

	// A true alias of the predeclared name resolves to the very byte go/types
	// resolves there, so the reset over it stays inside the rule.
	const aliased = `package demo

type byte = uint8

type Bin struct{ s []byte; i int }

func (b *Bin) Reset(x []byte) { *b = Bin{x, 0} }
`
	checkGuardReturn(t, aliased, "Reset", establishedBound, 0)
}

// resetBrokenNames is one package holding every way a redeclared alias can
// reach a reset. A duplicate leaves go/types a usable type, so the recovered
// types alone would establish a bound the source cannot support: Bad and Elem
// are spelled by the declaration, Through is derived from Bad, Alias is both
// the literal's spelling and a receiver, and a field of F, B or Z names a
// broken type without marking that struct broken. The scalar of each literal
// differs so every assignment has its own anchor.
const resetBrokenNames = `package demo

type Bad = string
type Bad = int

type Through = Bad

type Elem = byte
type Elem = int

type Count = int
type Count = string

type R struct{ s string; n int }
type F struct{ s Bad; n int }
type B struct{ s []byte; n int }
type Z struct{ s string; n Count }
type G[T any] struct{ s string; n int }

type Alias = R
type Alias = int

func (r *R) Valid(v string)      { *r = R{v, 0} }
func (r *R) Param(v Bad)         { *r = R{v, 1} }
func (r *R) Param2(v Through)    { *r = R{v, 2} }
func (r *R) Lit(v string)        { *r = Alias{v, 3} }
func (r *Alias) Rec(v string)    { *r = R{v, 4} }
func (r *F) Field(v string)      { *r = F{v, 5} }
func (r *B) Element(v []Elem)    { *r = B{v, 6} }
func (r *Z) Scalar(v string)     { *r = Z{v, 7} }
func (r *G[T]) Generic(v string) { *r = G[T]{v, 8} }
func (r *R) _(v string)          { *r = R{v, 9} }
`

// TestStructResetRejectsBrokenNames covers the names a reset must not read as
// evidence. Each refused declaration and the assignment inside it stay unknown,
// the blank method stays out of the rule whatever its parameter, and the one
// sound declaration and the one generic receiver are unaffected: the refusal is
// per name, never a veto over the package.
func TestStructResetRejectsBrokenNames(t *testing.T) {
	report, _ := analyzeSource(t, resetBrokenNames)
	if !report.IllTyped {
		t.Fatalf("the fixture must be ill typed: %v\n  source: %s", report.TypeErrors, resetBrokenNames)
	}
	for _, function := range []string{"Param", "Param2", "Lit", "Rec", "Field", "Element", "Scalar", "_"} {
		wantUnknownDecl(t, report, function)
	}
	for _, anchor := range []string{"*r = R{v, 1}", "*r = R{v, 2}", "*r = Alias{v, 3}", "*r = R{v, 4}",
		"*r = F{v, 5}", "*r = B{v, 6}", "*r = Z{v, 7}", "*r = G[T]{v, 8}", "*r = R{v, 9}"} {
		wantAt(t, report, resetBrokenNames, analysis.TargetStatement, anchor, boundUnknown)
	}
	wantUnknownDecl(t, report, "Generic")
	checkStructReset(t, report, resetBrokenNames, "Valid", "*r = R{v, 0}")
}

// TestStructResetBrokenAliasAcrossFiles covers the same refusal in a package
// selection: the two declarations of one alias sit in different files, and the
// reset reads that alias through its struct's field in a third. The recovered
// object is the checker's, not the file's, so the reset file owns no diagnostic
// and still refuses, while a reset over an untouched field beside it keeps its
// proof.
func TestStructResetBrokenAliasAcrossFiles(t *testing.T) {
	const declared = "type Text = string\ntype Cell struct{ s Text; n int }\n" +
		"type Plain struct{ s string; n int }"
	const conflict = "type Text = int"
	const used = "func (c *Cell) Reset(v string) { *c = Cell{v, 0} }\n" +
		"func (p *Plain) ResetPlain(v string) { *p = Plain{v, 0} }"
	snapshot := packageInput("c.go", used)
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("a.go", declared),
		packageInput("b.go", conflict),
		snapshot,
	})
	byPath := map[string]analysis.Report{}
	for _, report := range packageReports(t, files, set) {
		byPath[report.Path] = report
	}
	using := byPath["/fixtures/c.go"]
	if using.IllTyped {
		t.Errorf("the file that only reads the alias owns a diagnostic: %v", using.TypeErrors)
	}
	wantUnknownDecl(t, using, "Reset")
	wantAt(t, using, string(snapshot.Data), analysis.TargetStatement, "*c = Cell{v, 0}", boundUnknown)
	checkStructReset(t, using, string(snapshot.Data), "ResetPlain", "*p = Plain{v, 0}")
}
