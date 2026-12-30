package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The M31 correction holds at declaration level: a duplicate declaration still
// leaves go/types holding a usable object for it, and whatever reads that object
// — a constant converted from it, a constant derived from another constant that
// reads it, a type declared over it, a local declaration a function body states
// — inherits the same recovered value and states no sound count. The refusal
// rests on the broken-dependency closure, which carries the type index and the
// constant index on one graph keyed by the checker's own objects, so no
// diagnostic prose and no name spelling takes part.
//
// Each table row states one shape: the declarations that must refuse, the
// refusal reason each names when the reason is specific, and the healthy
// declarations that keep the bound they carry. The paired control rows remove
// only the duplicate declaration and keep every proof, which is what shows the
// refusals are the declaration's fault and not the shape.
func TestBrokenDependencyClosureDeclines(t *testing.T) {
	for _, testCase := range []struct {
		label    string
		decls    []string
		illTyped bool
		unknown  []struct {
			name   string
			reason string
		}
		keep []string
	}{
		{
			label: "a constant over the rejected alias and every derivation of it",
			decls: []string{
				"type A = int",
				"type A = string",
				"type B = A",
				"const K = B(3)",
				"const J = K + 1",
				"func Read() int { return J }",
				"func Total() int { t := 0; for i := 0; i < J; i++ { t++ }; return t }",
				"func Good() int { return 1 }",
			},
			illTyped: true,
			unknown: []struct {
				name   string
				reason string
			}{
				{"Read", "rests on a name the type checker rejected"},
				{"Total", ""},
			},
			keep: []string{"Good"},
		},
		{
			// The leaf body is classified while the leaf index is built, so it
			// reads the same closed index the proofs below do; the closure must
			// close first or the leaf would be indexed as eligible off a
			// recovered value the source does not fix.
			label: "a leaf body that reads a type-linked constant is not a leaf",
			decls: []string{
				"type A = int",
				"type A = string",
				"const K = A(3)",
				"func Read() int { return K }",
				"func Forward() int { return Read() }",
				"func Good() int { return 1 }",
			},
			illTyped: true,
			unknown: []struct {
				name   string
				reason string
			}{
				{"Read", "rests on a name the type checker rejected"},
				{"Forward", "not a scalar leaf"},
			},
			keep: []string{"Good"},
		},
		{
			// The three shapes a constant states a type over: an explicit type,
			// an implicit repetition that inherits one, and a nested type
			// expression inside the value.
			label: "an explicit type, an implicit repetition and a nested type expression",
			decls: []string{
				"type A = int",
				"type A = string",
				"const K A = 3",
				"const (\n\tL A = 4\n\tM\n)",
				"const N = len([3]A{})",
				"const Clean = 7",
				"func ViaExplicit() int { return K }",
				"func ViaRepeated() int { return M }",
				"func ViaNested() int { return N }",
				"func ViaClean() int { return Clean }",
			},
			illTyped: true,
			unknown: []struct {
				name   string
				reason string
			}{
				{"ViaExplicit", ""},
				{"ViaRepeated", ""},
				{"ViaNested", ""},
			},
			keep: []string{"ViaClean"},
		},
		{
			// The closure reads the declaration graph and never the source
			// order, so a constant declared before the names it reads refuses
			// the same way.
			label: "a constant declared before the names it reads",
			decls: []string{
				"const J = K + 1",
				"const K = A(3)",
				"type A = int",
				"type A = string",
				"func ViaDerived() int { return J }",
				"func ViaDirect() int { return K }",
				"func Good() int { return 1 }",
			},
			illTyped: true,
			unknown: []struct {
				name   string
				reason string
			}{
				{"ViaDerived", ""},
				{"ViaDirect", ""},
			},
			keep: []string{"Good"},
		},
		{
			// The reverse link: a constant the checker rejects, a type that
			// declares itself over that constant, and a constant whose value
			// reads the type.
			label: "a rejected constant, a type over it and a constant over the type",
			decls: []string{
				"const Bad = 3",
				"const Bad = 2",
				"type Arr = [Bad]int",
				"const K = len(Arr{})",
				"func Read() int { return K }",
				"func Total() int { t := 0; for i := 0; i < K; i++ { t++ }; return t }",
				"func Good() int { return 1 }",
			},
			illTyped: true,
			unknown: []struct {
				name   string
				reason string
			}{
				{"Read", "rests on a name the type checker rejected"},
				{"Total", ""},
			},
			keep: []string{"Good"},
		},
		{
			// A chain that alternates between the two indexes settles the same
			// way: the worklist visits each object once and a cyclic
			// declaration cannot loop.
			label: "a chain that alternates between the two indexes",
			decls: []string{
				"type A = int",
				"type A = string",
				"const K = A(3)",
				"type Arr = [K]int",
				"const N = len(Arr{})",
				"func Read() int { return N }",
				"func Good() int { return 1 }",
			},
			illTyped: true,
			unknown: []struct {
				name   string
				reason string
			}{
				{"Read", "rests on a name the type checker rejected"},
			},
			keep: []string{"Good"},
		},
		{
			// The closure walks the declarations a function body states, not
			// only the top-level ones: a local constant derived from a rejected
			// constant and a local constant typed over the rejected name both
			// state no count, and the returns that read them lose the bound.
			label: "local constants derived from or typed over the rejected declarations",
			decls: []string{
				"type A = int",
				"type A = string",
				"const K = A(4)",
				"func Local() int { const N = K + 1; return N }",
				"func Loc() int { const T A = 3; return T }",
				"func Read() int { return K }",
				"func Good() int { return 1 }",
			},
			illTyped: true,
			unknown: []struct {
				name   string
				reason string
			}{
				{"Local", ""},
				{"Loc", ""},
				{"Read", "rests on a name the type checker rejected"},
			},
			keep: []string{"Good"},
		},
		{
			// A local type alias over the rejected name carries the same edges
			// as a top-level one, and the local constant that reads the alias
			// states no count.
			label: "a local type alias over the rejected name read by a local constant",
			decls: []string{
				"type A = int",
				"type A = string",
				"func Alias() int { type T = A; const K = T(3); return K }",
				"func Good() int { return 1 }",
			},
			illTyped: true,
			unknown: []struct {
				name   string
				reason string
			}{
				{"Alias", ""},
			},
			keep: []string{"Good"},
		},
		{
			// The paired control: the same local shapes with only one valid
			// declaration of the alias keep every proof.
			label: "the local shapes without the duplicate keep every proof",
			decls: []string{
				"type A = int",
				"const K = A(4)",
				"func Local() int { const N = K + 1; return N }",
				"func Loc() int { const T A = 3; return T }",
				"func Read() int { return K }",
				"func Good() int { return 1 }",
			},
			keep: []string{"Local", "Loc", "Read", "Good"},
		},
		{
			label: "the local alias without the duplicate keeps its proof",
			decls: []string{
				"type A = int",
				"func Alias() int { type T = A; const K = T(3); return K }",
				"func Good() int { return 1 }",
			},
			keep: []string{"Alias", "Good"},
		},
		{
			// The indexes are keyed by the checker's own object, never by
			// spelling, so a clean local that happens to share a name with a
			// faulty one stays usable beside the refusal it spells.
			label: "a local constant that spells the rejected name is a different object",
			decls: []string{
				"type A = int",
				"type A = string",
				"const K = A(3)",
				"func Shadow() int {\n\tconst A = 4\n\treturn A\n}",
				"func Read() int { return K }",
			},
			illTyped: true,
			unknown: []struct {
				name   string
				reason string
			}{
				{"Read", "rests on a name the type checker rejected"},
			},
			keep: []string{"Shadow"},
		},
		{
			// The negative control: with one valid declaration of every name,
			// the same shapes all keep the bounds they carry. The closure
			// withholds nothing where no diagnostic reaches a declaration.
			label: "one valid declaration of every name keeps every proof",
			decls: []string{
				"type A = int",
				"type B = A",
				"const K = B(3)",
				"const J = K + 1",
				"const N = len([3]A{})",
				"const M A = 5",
				"func Read() int { return J }",
				"func Total() int { t := 0; for i := 0; i < J; i++ { t++ }; return t }",
				"func Forward() int { return Read() }",
				"func Typed() int { return M }",
				"func Nested() int { return N }",
			},
			keep: []string{"Read", "Total", "Forward", "Typed", "Nested"},
		},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			src := decl(testCase.decls...)
			report, _ := analyzeSource(t, src)
			if report.IllTyped != testCase.illTyped {
				t.Fatalf("the fixture should be ill typed: %v", report.TypeErrors)
			}
			for _, want := range testCase.unknown {
				result := declarationOf(t, report, want.name)
				if got := describeBound(result); got != boundUnknown {
					t.Errorf("%s reports %s, want %s\n  reason: %s", want.name, got, boundUnknown, result.Reason)
					continue
				}
				if want.reason != "" && !strings.Contains(result.Reason, want.reason) {
					t.Errorf("%s does not refuse the broken dependency: %s", want.name, result.Reason)
				}
			}
			for _, name := range testCase.keep {
				result := declarationOf(t, report, name)
				if got := describeBound(result); got != establishedBound {
					t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, establishedBound, result.Reason)
				}
			}
		})
	}
}

// TestBrokenDependencyClosureAcrossFiles holds the boundary the shared indexes
// exist for: the rejected alias, the derived constants and the reads sit in
// three files, and the selection's closure reaches all of them in either order,
// while the healthy read in the caller file keeps its bound.
//
// Reasoning: one closure is shared across the whole selection, so a constant in
// one file inherits a fault declared in another, through a type in a third, and
// the verdict does not depend on the file order because the closure runs before
// any leaf, method or scan index and before any proof. The caller file owns no
// diagnostic, so its refusals are the index's alone.
func TestBrokenDependencyClosureAcrossFiles(t *testing.T) {
	snaps := []source.Snapshot{
		packageInput("a_types.go", "type A = int\ntype A = string\ntype B = A"),
		packageInput("b_consts.go", "const K = B(3)\nconst J = K + 1"),
		packageInput("c_calls.go", "func Read() int { return J }\n"+
			"func Total() int { t := 0; for i := 0; i < J; i++ { t++ }; return t }\n"+
			"func Good() int { return 1 }"),
	}
	files, set := syntax.DiscoverTogether(snaps)
	group := files
	for range 2 {
		reports := packageReports(t, group, set)
		byPath := map[string]analysis.Report{}
		for _, report := range reports {
			byPath[report.Path] = report
		}
		// The rejected alias is declared in the types file, so only that file
		// owns a diagnostic; the constants and the caller own none.
		if !byPath["/fixtures/a_types.go"].IllTyped {
			t.Errorf("the types file owns no declaration diagnostic: %v", byPath["/fixtures/a_types.go"].TypeErrors)
		}
		caller := byPath["/fixtures/c_calls.go"]
		if caller.IllTyped {
			t.Errorf("the caller file owns a diagnostic it does not carry: %v", caller.TypeErrors)
		}
		for _, name := range []string{"Read", "Total"} {
			if got := describeBound(declarationOf(t, caller, name)); got != boundUnknown {
				t.Errorf("%s: %s reports %s, want %s", caller.Path, name, got, boundUnknown)
			}
		}
		if result := declarationOf(t, caller, "Good"); describeBound(result) != establishedBound {
			t.Errorf("%s: Good reports %s, want %s\n  reason: %s",
				caller.Path, describeBound(result), establishedBound, result.Reason)
		}
		slices.Reverse(group)
	}
}

// TestBrokenDependencyClosureReachesLocalDeclarationsInPackage holds the local
// refusals through the package entry point as well: the rejected alias and the
// constant over it live in one file and the local declarations that read them in
// another, and the selection's closure reaches both.
func TestBrokenDependencyClosureReachesLocalDeclarationsInPackage(t *testing.T) {
	snaps := []source.Snapshot{
		packageInput("a_types.go", "type A = int\ntype A = string\n\nconst K = A(4)"),
		packageInput("b_locals.go", "func Local() int { const N = K + 1; return N }\n"+
			"func Loc() int { const T A = 3; return T }\n"+
			"func Read() int { return K }\n"+
			"func Good() int { return 1 }"),
	}
	files, set := syntax.DiscoverTogether(snaps)
	reports := packageReports(t, files, set)
	byPath := map[string]analysis.Report{}
	for _, report := range reports {
		byPath[report.Path] = report
	}
	if !byPath["/fixtures/a_types.go"].IllTyped {
		t.Fatalf("the types file owns no declaration diagnostic: %v", byPath["/fixtures/a_types.go"].TypeErrors)
	}
	caller := byPath["/fixtures/b_locals.go"]
	if caller.IllTyped {
		t.Errorf("the caller file owns a diagnostic it does not carry: %v", caller.TypeErrors)
	}
	for _, name := range []string{"Local", "Loc", "Read"} {
		result := declarationOf(t, caller, name)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: %s reports %s, want %s\n  reason: %s", caller.Path, name, got, boundUnknown, result.Reason)
		}
	}
	if result := declarationOf(t, caller, "Good"); describeBound(result) != establishedBound {
		t.Errorf("%s: Good reports %s, want %s\n  reason: %s",
			caller.Path, describeBound(result), establishedBound, result.Reason)
	}
}

// scalarProofDeclares is the one scalar fixture the rows and the cross-file case
// below read. Every declaration except Only and Good rests on the recovered type
// of the name A is declared over: a field, a parameter, a result, an indexed
// element, a declared local, a conversion, a comparison, a method parameter or a
// receiver.
var scalarProofDeclares = []string{
	"type B A",
	"type R = B",
	"type S struct{X B; Y int}",
	"type Counter A",
	"var Global B",
	"var Counted Counter",
	"func Field(v S) B { return v.X }",
	"func Only(v S) int { return v.Y }",
	"func Identity(x R) R { return x }",
	"func Leaf(x R) R { return Identity(x) }",
	"func Get(v []A, i int) int { return v[i] }",
	"func Assign() int { var v A = 2; v++; return 3 }",
	"func Ignore(x A) int { return 1 }",
	"func Caller() int { return Ignore(1) }",
	"type Thing int",
	"func (t Thing) Store(x A) int { return 1 }",
	"func Method(t Thing) int { return t.Store(1) }",
	"func (c Counter) Bump(x int) int { return x }",
	"func CallCounter() int { return Counted.Bump(1) }",
	"func Convert(n int) int { return A(n) }",
	"func Cmp() bool { return Global == Global }",
	"func Sum(n int) int { return A(n) + 1 }",
	"func Pair(v S) bool { return v.X == v.X }",
	"func Good(v int) int { return v + 1 }",
}

// scalarProofReadings is the expectation set the same fixture is read against:
// each declaration in source order, and the reason it states when the rejected
// name withholds its bound. An empty reason keeps the bound either way: the time
// reads no width the name withholds. Ignore, Store and Bump all lose the leaf
// eligibility of a call to them, but only Ignore — a free function — carries a
// scalar storage record to lose: the storage rules never admit a method, so
// Store and Bump state no record even when healthy.
var scalarProofReadings = []struct{ name, reason string }{
	{"Field", "rests on a name the type checker rejected"},
	{"Only", ""},
	{"Identity", "rests on a name the type checker rejected"},
	{"Leaf", "not a scalar leaf"},
	{"Get", "rests on a name the type checker rejected"},
	{"Assign", "rests on a name the type checker rejected"},
	{"Ignore", ""},
	{"Caller", "not a scalar leaf"},
	{"Store", ""},
	{"Method", "not a scalar leaf"},
	{"Bump", ""},
	{"CallCounter", "call through Bump is not resolved"},
	{"Convert", "rests on a name the type checker rejected"},
	{"Cmp", "rests on a name the type checker rejected"},
	{"Sum", "rests on a name the type checker rejected"},
	{"Pair", "rests on a name the type checker rejected"},
	{"Good", ""},
}

// scalarProofStores names the free declarations whose scalar storage record rests
// on a parameter width. Good's one parameter is a plain int the rejected name
// cannot reach, so its record survives while Identity's and Ignore's do not.
var scalarProofStores = []string{"Identity", "Ignore", "Good"}

// checkScalarProofs reads the expectation set against one report: a rejected name
// withholds the bound of every reading whose reason is stated and takes the scalar
// storage record with it, and leaves the rest.
func checkScalarProofs(t *testing.T, report analysis.Report, scope string, rejected bool) {
	t.Helper()
	for _, reading := range scalarProofReadings {
		result := declarationOf(t, report, reading.name)
		want := establishedBound
		if rejected && reading.reason != "" {
			want = boundUnknown
		}
		if got := describeBound(result); got != want {
			t.Errorf("%s: %s reports %s, want %s\n  reason: %s", scope, reading.name, got, want, result.Reason)
			continue
		}
		if want == boundUnknown && !strings.Contains(result.Reason, reading.reason) {
			t.Errorf("%s: %s does not refuse the broken name: %s", scope, reading.name, result.Reason)
		}
	}
	for _, name := range scalarProofStores {
		recorded := declarationOf(t, report, name).Space != nil
		if want := name == "Good" || !rejected; recorded != want {
			t.Errorf("%s: %s carries a space record = %v, want %v", scope, name, recorded, want)
		}
	}
}

// TestBrokenTypeNamesDeclineScalarProofs holds the scalar side of the M31
// correction: a declaration the checker rejected still leaves go/types holding a
// usable type for the name, so every reading that takes a width on the name's
// behalf declines with it while the healthy reads beside them keep their bounds.
// The two rows read one fixture and differ only in whether A is declared twice.
func TestBrokenTypeNamesDeclineScalarProofs(t *testing.T) {
	for _, testCase := range []struct {
		label     string
		duplicate bool
	}{
		{label: "the rejected name withholds every proof that reads its width", duplicate: true},
		{label: "the same shapes over one valid declaration keep every proof", duplicate: false},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			declares := []string{"type A = int"}
			if testCase.duplicate {
				declares = append(declares, "type A = string")
			}
			src := decl(append(declares, scalarProofDeclares...)...)
			report, _ := analyzeSource(t, src)
			if got := report.IllTyped; got != testCase.duplicate {
				t.Fatalf("IllTyped = %v, want %v: %v", got, testCase.duplicate, report.TypeErrors)
			}
			checkScalarProofs(t, report, "the isolated file", testCase.duplicate)
			// The v++ store declines on its own target and states the rejected
			// name, while the unrelated return 3 beside it keeps its bound.
			want := establishedBound
			if testCase.duplicate {
				want = boundUnknown
			}
			increment := wantResult(t, report, src, analysis.TargetStatement, "v++")
			if got := describeBound(increment); got != want {
				t.Errorf("v++ reports %s, want %s\n  reason: %s", got, want, increment.Reason)
			}
			if want == boundUnknown &&
				!strings.Contains(increment.Reason, "rests on a name the type checker rejected") {
				t.Errorf("v++ does not name the rejected name: %s", increment.Reason)
			}
			returned := wantResult(t, report, src, analysis.TargetStatement, "return 3")
			if got := describeBound(returned); got != establishedBound {
				t.Errorf("return 3 reports %s, want %s\n  reason: %s", got, establishedBound, returned.Reason)
			}
		})
	}
}

// TestBrokenTypeNamesDeclineScalarProofsAcrossFiles holds the same correction
// across a file boundary: the healthy shapes and the surviving declaration live in
// one file and the rejected redeclaration in another. The surviving file is not
// diagnostic-free — go/types points an "other declaration" diagnostic at it as
// well — and the selection's shared index declines the readings that depend on the
// name. One run states the case, the selection being checked in path order.
func TestBrokenTypeNamesDeclineScalarProofsAcrossFiles(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("m.go", strings.Join(append([]string{"type A = int"}, scalarProofDeclares...), "\n")),
		packageInput("x.go", "type A = string\n"),
	})
	reports := packageReports(t, files, set)
	var checked bool
	for _, report := range reports {
		if report.Path == "/fixtures/m.go" {
			checkScalarProofs(t, report, report.Path, true)
			checked = true
		}
	}
	if !checked {
		t.Fatalf("the selection produced no report for /fixtures/m.go: %d reports", len(reports))
	}
}

// TestRejectedLocalTypeNameDeclinesScalarEvidence holds the local seeding: a
// rejected alias a function body states enters the shared index as a top-level one
// does, so the conversion over it and the return that reads its constant decline
// together. The paired control removes only the duplicate declaration.
func TestRejectedLocalTypeNameDeclinesScalarEvidence(t *testing.T) {
	for _, testCase := range []struct {
		label     string
		decl      string
		duplicate bool
	}{
		{
			label:     "a local rejected alias declines the conversion and the return",
			decl:      "func Local() int { type A = int; type A = string; const K = A(3); return K }",
			duplicate: true,
		},
		{
			label: "the local alias without the duplicate keeps both proofs",
			decl:  "func Local() int { type A = int; const K = A(3); return K }",
		},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			src := decl(testCase.decl)
			report, _ := analyzeSource(t, src)
			want := boundUnknown
			if !testCase.duplicate {
				want = establishedBound
			}
			for _, target := range []struct {
				anchor string
				kind   analysis.TargetKind
			}{
				{anchor: "A(3)", kind: analysis.TargetExpression},
				{anchor: "return K", kind: analysis.TargetStatement},
			} {
				result := wantResult(t, report, src, target.kind, target.anchor)
				if got := describeBound(result); got != want {
					t.Errorf("%s reports %s, want %s\n  reason: %s", target.anchor, got, want, result.Reason)
				}
			}
			if result := declarationOf(t, report, "Local"); describeBound(result) != want {
				t.Errorf("Local reports %s, want %s\n  reason: %s", describeBound(result), want, result.Reason)
			}
		})
	}
}

// variableIdentityDeclares is the M31 variable fixture the rows and the
// cross-file case below read: a package variable, a declaration copying it, a
// pair whose first name takes its value from it, a read of each by name, a
// parameter shadowing the variable's name, an increment of the variable and two
// field reads beside them.
var variableIdentityDeclares = []string{
	"var Global=1",
	"var Copy=Global",
	"var A,B=Global,2",
	"func Read()bool{return Global==Global}",
	"func Cmp()bool{return Copy==Copy}",
	"func First()int{return A}",
	"func Other()int{return B}",
	"func Local(Global int)int{return Global}",
	"func Update(){Global++}",
	"type S struct{ X int; Y int }",
	"func X(s S)int{return s.X}",
	"func Y(s S)int{return s.Y}",
}

// TestBrokenVariableIdentityDeclinesScalarProofs holds the variable side of the
// M31 correction: a package-level name declared twice still leaves go/types
// holding a usable object for it, so the reads, the increment and the returns a
// rejected variable feeds decline by the checker's own object, and a declaration
// copied from it inherits the same fault through the closure. The shadowing
// parameter, the independent initializer and the read of an unrelated field are
// different objects and keep their bounds. A duplicate field faults the field
// itself: a read of the duplicated field declines while the unrelated field
// keeps its bound.
func TestBrokenVariableIdentityDeclinesScalarProofs(t *testing.T) {
	const (
		variableRefusal = "names a variable the type checker rejected"
		fieldRefusal    = "selects a field the type checker rejected"
	)
	for _, testCase := range []struct {
		label    string
		dupVar   bool
		dupField bool
		unknown  []struct{ name, reason string }
		keep     []string
	}{
		{
			label: "one valid declaration of every name keeps every proof",
			keep:  []string{"Read", "Cmp", "First", "Other", "Local", "Update", "X", "Y"},
		},
		{
			label:  "a duplicate variable declaration refuses the reads, the derived returns and the increment",
			dupVar: true,
			unknown: []struct{ name, reason string }{{"Read", variableRefusal}, {"Cmp", variableRefusal},
				{"First", variableRefusal}, {"Update", variableRefusal}},
			keep: []string{"Other", "Local", "X", "Y"},
		},
		{
			label:    "a duplicate field declines the reads of that field and leaves every proof beside it",
			dupField: true,
			unknown:  []struct{ name, reason string }{{"X", fieldRefusal}},
			keep:     []string{"Read", "Cmp", "First", "Other", "Local", "Update", "Y"},
		},
		{
			label:    "the two duplicates beside each other refuse only what each reaches",
			dupVar:   true,
			dupField: true,
			unknown: []struct{ name, reason string }{{"Read", variableRefusal}, {"Cmp", variableRefusal},
				{"First", variableRefusal}, {"Update", variableRefusal}, {"X", fieldRefusal}},
			keep: []string{"Other", "Local", "Y"},
		},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			declares := slices.Clone(variableIdentityDeclares)
			if testCase.dupField {
				for i, d := range declares {
					if d == "type S struct{ X int; Y int }" {
						declares[i] = "type S struct{ X int; Y int; X string }"
					}
				}
			}
			if testCase.dupVar {
				declares = append(declares, "var Global string")
			}
			src := decl(declares...)
			report, _ := analyzeSource(t, src)
			wantIllTyped := testCase.dupVar || testCase.dupField
			if report.IllTyped != wantIllTyped {
				t.Fatalf("IllTyped = %v, want %v: %v", report.IllTyped, wantIllTyped, report.TypeErrors)
			}
			for _, refusal := range testCase.unknown {
				result := declarationOf(t, report, refusal.name)
				if got := describeBound(result); got != boundUnknown {
					t.Errorf("%s reports %s, want %s\n  reason: %s", refusal.name, got, boundUnknown, result.Reason)
					continue
				}
				if !strings.Contains(result.Reason, refusal.reason) {
					t.Errorf("%s does not refuse the rejected declaration: %s", refusal.name, result.Reason)
				}
			}
			for _, name := range testCase.keep {
				result := declarationOf(t, report, name)
				if got := describeBound(result); got != establishedBound {
					t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, establishedBound, result.Reason)
				}
			}
			// The increment declines on its own target and names the rejected
			// variable, while the healthy fixture and the duplicate-field fault
			// leave it proved.
			increment := wantResult(t, report, src, analysis.TargetStatement, "Global++")
			want := establishedBound
			if testCase.dupVar {
				want = boundUnknown
			}
			if got := describeBound(increment); got != want {
				t.Errorf("Global++ reports %s, want %s\n  reason: %s", got, want, increment.Reason)
			}
			if want == boundUnknown && !strings.Contains(increment.Reason, variableRefusal) {
				t.Errorf("Global++ does not name the rejected variable: %s", increment.Reason)
			}
		})
	}
}

// TestBrokenVariableIdentityDeclinesAcrossFiles holds the shared-index boundary:
// the duplicate declaration sits in x.go and every reading in m.go, so the
// selection's index refuses the reads that depend on the name across the file
// boundary, and the checker's "other declaration" diagnostic reaches the
// surviving declaration's own file as well. One run states the case; the
// selection is checked in path order.
func TestBrokenVariableIdentityDeclinesAcrossFiles(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("m.go", strings.Join(variableIdentityDeclares, "\n")),
		packageInput("x.go", "var Global string"),
	})
	reports := packageReports(t, files, set)
	byPath := map[string]analysis.Report{}
	for _, report := range reports {
		byPath[report.Path] = report
	}
	for _, path := range []string{"/fixtures/m.go", "/fixtures/x.go"} {
		if !byPath[path].IllTyped {
			t.Errorf("%s owns no declaration diagnostic: %v", path, byPath[path].TypeErrors)
		}
	}
	m := byPath["/fixtures/m.go"]
	for _, name := range []string{"Read", "Cmp", "First", "Update"} {
		result := declarationOf(t, m, name)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, boundUnknown, result.Reason)
			continue
		}
		if !strings.Contains(result.Reason, "names a variable the type checker rejected") {
			t.Errorf("%s does not refuse the rejected variable: %s", name, result.Reason)
		}
	}
	for _, name := range []string{"Other", "Local", "X", "Y"} {
		result := declarationOf(t, m, name)
		if got := describeBound(result); got != establishedBound {
			t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, establishedBound, result.Reason)
		}
	}
}

// TestDuplicateFieldDeclinesReadsStoresAndGetters holds the M10 distinction of
// the M31 correction: a duplicate field faults the field itself, never the whole
// struct's proofs. A read, a store and a pointer-receiver getter over the
// duplicated field decline, because the source declares that field twice and the
// selection still resolves to one recovered field object, while the unrelated
// field keeps its own time. The paired control removes only the duplicate and
// keeps every proof.
func TestDuplicateFieldDeclinesReadsStoresAndGetters(t *testing.T) {
	const fieldRefusal = "selects a field the type checker rejected"
	for _, testCase := range []struct {
		label     string
		duplicate bool
	}{
		{label: "the duplicated field declines its read, its store and its getter", duplicate: true},
		{label: "the same shapes over one valid field keep every proof"},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			structDecl := "type S struct{ X int; Y int }"
			if testCase.duplicate {
				structDecl = "type S struct{ X int; X string; Y int }"
			}
			src := decl(structDecl,
				"func Get(v S) int { return v.X }",
				"func Y(v S) int { return v.Y }",
				"func Store(v *S) { v.X = 1 }",
				"func Save(v *S) { v.Y = 2 }",
				"func (o *S) Getter() int { return o.X }",
				"func (o *S) Reader() int { return o.Y }",
			)
			report, _ := analyzeSource(t, src)
			if report.IllTyped != testCase.duplicate {
				t.Fatalf("IllTyped = %v, want %v: %v", report.IllTyped, testCase.duplicate, report.TypeErrors)
			}
			// The read of the duplicated field declines with the getter over it,
			// while the unrelated field keeps its own bound either way.
			duplicated := map[string]bool{"Get": true, "Getter": true}
			for _, name := range []string{"Get", "Y", "Getter", "Reader"} {
				result := declarationOf(t, report, name)
				want := establishedBound
				if testCase.duplicate && duplicated[name] {
					want = boundUnknown
				}
				if got := describeBound(result); got != want {
					t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, want, result.Reason)
					continue
				}
				if want == boundUnknown && !strings.Contains(result.Reason, fieldRefusal) {
					t.Errorf("%s does not refuse the rejected field: %s", name, result.Reason)
				}
			}
			// The store declines on its own target: the duplicated field refuses
			// the storage the write names, and the unrelated field keeps its bound.
			store := wantResult(t, report, src, analysis.TargetStatement, "v.X = 1")
			save := wantResult(t, report, src, analysis.TargetStatement, "v.Y = 2")
			wantStore := establishedBound
			if testCase.duplicate {
				wantStore = boundUnknown
			}
			if got := describeBound(store); got != wantStore {
				t.Errorf("v.X = 1 reports %s, want %s\n  reason: %s", got, wantStore, store.Reason)
			}
			if wantStore == boundUnknown && !strings.Contains(store.Reason, fieldRefusal) {
				t.Errorf("v.X = 1 does not refuse the rejected field: %s", store.Reason)
			}
			if got := describeBound(save); got != establishedBound {
				t.Errorf("v.Y = 2 reports %s, want %s\n  reason: %s", got, establishedBound, save.Reason)
			}
			// The getter's storage record: the duplicated field declines it, and
			// the sound struct keeps it for both getters.
			getterSpace := declarationOf(t, report, "Getter").Space != nil
			readerSpace := declarationOf(t, report, "Reader").Space != nil
			if testCase.duplicate {
				if getterSpace {
					t.Errorf("the getter over the duplicated field states space")
				}
			} else if !getterSpace || !readerSpace {
				t.Errorf("the sound getters state space = %v, %v", getterSpace, readerSpace)
			}
		})
	}
}
