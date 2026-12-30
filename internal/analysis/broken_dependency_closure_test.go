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
