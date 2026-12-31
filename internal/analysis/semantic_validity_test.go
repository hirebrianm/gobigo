package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// rejectedDependency is the phrase one half of the shared semantic premise states
// when a declaration rests on a name the checker rejected.
const rejectedDependency = "rests on a name the type checker rejected"

// unsupportedShape is the reason a declaration an ordinary rule does not recognize
// carries. Semantic validity and rule eligibility stay separate, so a valid
// declaration that meets one of these never borrows the premise's wording.
const unsupportedShape = "is not a supported constant-time function"

// validityWant is one function declaration of a selection and what it has to
// carry: the name the source gives it, the bound it has to carry, and a phrase its
// reason has to state, empty when the bound alone is the claim. A refused
// declaration also carries no measure beside the bound, because a premise that
// withholds the bound withholds the storage record and the case bounds with it.
type validityWant struct{ name, bound, reason string }

// checkSelection runs one two-file selection with its two bodies in both places.
// The checker sees the trees in path order, so exchanging the bodies between the
// two names is what states the other order, and no declaration may earn or lose a
// bound by which file the checker reads first.
func checkSelection(t *testing.T, rows []validityWant, first, second string) {
	t.Helper()
	for _, bodies := range [2][2]string{{first, second}, {second, first}} {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput("a.go", bodies[0]), packageInput("z.go", bodies[1])})
		checkRows(t, packageReports(t, files, set), rows)
	}
}

// checkIsolated reads the same rows against one file checked as an isolated
// package, which is the boundary a second file never reaches.
func checkIsolated(t *testing.T, rows []validityWant, code string) {
	t.Helper()
	report, _ := analyzeSource(t, "package demo\n\n"+code)
	checkRows(t, []analysis.Report{report}, rows)
}

// checkRows reads every row against the one report of the selection that declares
// it, so a name the selection declares twice is a failure rather than a coin toss.
func checkRows(t *testing.T, reports []analysis.Report, rows []validityWant) {
	t.Helper()
	for _, row := range rows {
		var found []analysis.Report
		for _, report := range reports {
			if declaresFunction(report, row.name) {
				found = append(found, report)
			}
		}
		if len(found) != 1 {
			t.Fatalf("%s is declared by %d reports of the selection, want 1", row.name, len(found))
		}
		report := found[0]
		result := declarationOf(t, report, row.name)
		if got := describeBound(result); got != row.bound {
			t.Errorf("%s: %s reports %s, want %s\n  reason: %s", report.Path, row.name, got, row.bound,
				result.Reason)
			continue
		}
		if row.reason != "" && !strings.Contains(result.Reason, row.reason) {
			t.Errorf("%s reason %q does not state %q", row.name, result.Reason, row.reason)
		}
		if row.bound == boundUnknown {
			wantNoCarriedFacts(t, result)
		}
	}
}

func declaresFunction(report analysis.Report, name string) bool {
	for _, result := range report.Results {
		if result.Kind == analysis.TargetFunction && result.Name == name {
			return true
		}
	}
	return false
}

// TestRejectedDependencyWithholdsTheDeclaration covers the three shapes one
// rejected name takes over a declaration: a receiver an alias spells, a parameter
// an alias spells and a receiver a conflicting declaration spells. go/types keeps a
// usable object for a name the checker rejected, so a whole-body proof over such a
// declaration otherwise claims a bound for a name the source does not settle. Every
// declaration of the selection reads the same premise, in either physical file
// order, and the healthy declaration beside each keeps the bound it earns.
func TestRejectedDependencyWithholdsTheDeclaration(t *testing.T) {
	const aliasModel = "type T struct{ A int }\n\ntype X = T\n\n" +
		"func (t *X) N() int { return t.A }\n\n" +
		"func Via(t *T) int { return t.N() }\n\n" +
		"func (t *T) Good() int { return t.A }"
	const cleanPeer = "type Unused int"
	t.Run("a receiver an alias spells", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"N", boundUnknown, rejectedDependency}, {"Via", boundUnknown, ""},
			{"Good", establishedBound, ""},
		}, aliasModel, "type X = T")
		// One file holding the pair states the same refusal with no second file in
		// the selection, so the isolated run never depends on a sibling.
		checkIsolated(t, []validityWant{
			{"N", boundUnknown, rejectedDependency}, {"Good", establishedBound, ""},
		}, aliasModel+"\n\ntype X = T\n")
		// Removing the rival restores the method in both scopes: the alias then has
		// one declaration, so neither the receiver nor the field it reads is a
		// rejected name and every declaration keeps the bound it earns.
		checkSelection(t, []validityWant{
			{"N", establishedBound, ""}, {"Via", establishedBound, ""}, {"Good", establishedBound, ""},
		}, aliasModel, cleanPeer)
		checkIsolated(t, []validityWant{
			{"N", establishedBound, ""}, {"Via", establishedBound, ""}, {"Good", establishedBound, ""},
		}, aliasModel)
	})
	t.Run("a parameter an alias spells", func(t *testing.T) {
		const model = "type X = int\n\nfunc N(x X) int { return 1 }\n\n" +
			"func Via(x int) int { return N(x) }\n\nfunc Good() int { return 1 }"
		checkSelection(t, []validityWant{
			{"N", boundUnknown, rejectedDependency}, {"Via", boundUnknown, ""},
			{"Good", establishedBound, ""},
		}, model, "type X = int")
		checkSelection(t, []validityWant{
			{"N", establishedBound, ""}, {"Via", establishedBound, ""}, {"Good", establishedBound, ""},
		}, model, cleanPeer)
	})
	const definedModel = "type X int\n\nfunc (x X) N() int { return 1 }\n\n" +
		"func Via(x X) int { return x.N() }"
	t.Run("a receiver two declarations spell", func(t *testing.T) {
		checkSelection(t, []validityWant{
			{"N", boundUnknown, rejectedDependency}, {"Via", boundUnknown, ""},
		}, definedModel, "type X string")
		checkIsolated(t, []validityWant{
			{"N", boundUnknown, rejectedDependency}, {"Via", boundUnknown, ""},
		}, definedModel+"\n\ntype X string\n")
		checkSelection(t, []validityWant{
			{"N", establishedBound, ""}, {"Via", establishedBound, ""},
		}, definedModel, cleanPeer)
	})
}

// TestSemanticValidityStaysSeparateFromEligibility holds the other half of the
// split. A declaration the premise accepts is still refused by an ordinary rule
// that does not recognize its shape, and it keeps the reason that refusal states; a
// declaration the checker reported a problem inside keeps the ordinary reason too,
// because the specific shape is what the reader can act on. Neither borrows the
// premise's wording, and a valid peer beside either keeps its own bound.
func TestSemanticValidityStaysSeparateFromEligibility(t *testing.T) {
	const src = "package demo\n\n" +
		"func Kind(i int) string { switch { case i > 0: return \"pos\"; default: return \"neg\" } }\n\n" +
		"func Bad(lo, lo int) int { if lo > 0 { return 1 }; return 2 }\n\n" +
		"func Good() int { return 1 }\n"
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture is well typed: %v", report.TypeErrors)
	}
	// The switch is valid and simply not one the constant-time rules recognize, and
	// the duplicate parameter is a type error the ordinary composition already
	// reports through its own statements.
	for _, name := range []string{"Kind", "Bad"} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s reports %s, want %s", name, got, boundUnknown)
			continue
		}
		if !strings.Contains(result.Reason, unsupportedShape) {
			t.Errorf("%s reason %q does not name the ordinary composition", name, result.Reason)
		}
		if strings.Contains(result.Reason, rejectedDependency) {
			t.Errorf("%s reason %q borrows the premise's wording", name, result.Reason)
		}
	}
	if got := describeBound(declarationOf(t, report, "Good")); got != establishedBound {
		t.Errorf("Good reports %s, want %s", got, establishedBound)
	}
}

// TestSemanticValidityKeepsHealthyGettersBesideAFault holds the boundary a refusal
// must not cross. A pointer getter over a sound field keeps its bound, and the
// wrapper that forwards to it keeps that proof, beside a sibling field whose type
// the checker rejected, because neither fault reaches the field the getter reads nor
// the name the getter's own receiver spells.
func TestSemanticValidityKeepsHealthyGettersBesideAFault(t *testing.T) {
	const src = "package demo\n\n" +
		"type Strings = []string\n\ntype Strings = int\n\n" +
		"type Box struct{ v int; data Strings }\n\n" +
		"func (b *Box) Val() int { return b.v }\n\n" +
		"var box = &Box{}\n\n" +
		"func ReadValue() int { return box.Val() }\n"
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture is well typed: %v", report.TypeErrors)
	}
	for _, name := range []string{"Val", "ReadValue"} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != establishedBound {
			t.Errorf("%s reports %s, want %s\n  reason: %s", name, got, establishedBound, result.Reason)
		}
	}
}

// TestSemanticValidityWithholdsRejectedStorage holds the dependency half the
// premise reads by the checker's own object: a declaration that reads storage the
// closed indexes refuse states no bound, however sound the rest of its body is. The
// package variable takes its width from a name the source declares twice, so the
// guard that reads it proves nothing, and the control removes only the rival
// declaration and keeps the same bound the healthy variable earns.
func TestSemanticValidityWithholdsRejectedStorage(t *testing.T) {
	const model = "var Data X\n\nfunc Guarded() int {\n\tif len(Data) == 0 {\n\t\treturn -1\n\t}\n\treturn 0\n}"
	checkIsolated(t, []validityWant{
		{"Guarded", boundUnknown, "reads storage the type checker rejected"},
	}, "type X = []int\n\ntype X = []int\n\n"+model)
	checkIsolated(t, []validityWant{
		{"Guarded", conditionalBound, ""},
	}, "type X = []int\n\n"+model)
}

// TestSemanticValidityReadsEveryFaultInAStructSpec holds the control on the one
// distinction the premise draws inside a struct spec. A name the source declares a
// field twice over faults that field alone, so a read of an unrelated sound field
// keeps its bound; the same spec with one more fault the checker reports somewhere
// else in it — a field type it could not resolve — leaves the name itself rejected,
// and both readers of that sound field then state the premise's refusal, because
// nothing else in the spec shows the name the source states was sound.
func TestSemanticValidityReadsEveryFaultInAStructSpec(t *testing.T) {
	const readers = "func (b *Box) Val() int { return b.w }\n\nfunc Read(b Box) int { return b.w }"
	checkIsolated(t, []validityWant{
		{"Val", establishedBound, ""}, {"Read", establishedBound, ""},
	}, "type Box struct{ v int; v string; w int }\n\n"+readers)
	checkIsolated(t, []validityWant{
		{"Val", boundUnknown, rejectedDependency}, {"Read", boundUnknown, rejectedDependency},
	}, "type Box struct{ v int; v string; w int; data Missing }\n\n"+readers)
}
