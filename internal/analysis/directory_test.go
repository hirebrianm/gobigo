package analysis_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/packageinput"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The directory fixtures below model one package of one directory. The
// settled clause is what the complete active set states in place of the
// unchecked-sibling assumption.
const (
	directorySettledClause = "every active non-test Go file of the directory was checked together"
	directoryRestatedNil   = "no file outside the checked set shadows the predeclared nil"
	directoryRestatedLen   = "no file outside the checked set shadows the predeclared len"
	directoryRestatedCap   = "no file outside the checked set shadows the predeclared cap"
	directoryRestatedSlice = "no unchecked source shadows the built-in slice length operation"
	directoryStorage       = "obtaining storage for this one fixed-size value succeeds and takes constant time, which this analysis cannot observe"
	// The settled evidence names the built-in whose shadow assumption it
	// replaces, and the map bound states what a map read keeps.
	directorySettledLen = "so no unchecked file can shadow the predeclared len in this build context"
	directorySettledCap = "so no unchecked file can shadow the predeclared cap in this build context"
	directoryMapCount   = "the map implementation maintains an entry count readable in constant time"
)

const directoryTypes = "type Recorder struct{ enabled bool; id string; name string }\n" +
	"type Link struct{ next *Link }\n" +
	"type Heap struct{ items []int }\n" +
	"type Page struct{ done bool; left []int; right []int; name string; counts map[string]int }\n"

const directoryUse = `func (r *Recorder) Enabled() bool { return r != nil && r.enabled }
func (r *Recorder) ID() string { if r == nil { return "" }; return r.id }
func (r *Recorder) Clone() *Recorder { return nil }
func (l *Link) SetNext(next *Link) { if next == nil { return }; l.next = next }
func NewRecorder(seed *Recorder) *Recorder { if seed == nil { return nil }; return &Recorder{enabled: true} }
func Mixed(r *Recorder, xs []int) int { if r == nil && len(xs) == 0 { return 0 }; return 1 }
func (h *Heap) Len() int { return len(h.items) }
func (h *Heap) Size() int { return cap(h.items) }
func (r *Page) IsPartial() bool { return !r.done && (len(r.left) > 0 || len(r.right) > 0) }
func (r *Page) Label() int { return len(r.name) }
func (r *Page) Count() int { return len(r.counts) }
`

// directoryLoad writes the fixtures into one canonical temporary directory and
// loads them with the real loader, so the checked set is the set Load selected
// and carries the loader's intact record.
func directoryLoad(t *testing.T, snapshots ...source.Snapshot) packageinput.Package {
	t.Helper()
	// On macOS, the temporary directory may be reached through /var.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, snapshot := range snapshots {
		path := filepath.Join(dir, filepath.Base(snapshot.Path))
		if err := os.WriteFile(path, snapshot.Data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := packageinput.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

func directoryReports(t *testing.T, loaded packageinput.Package) []analysis.Report {
	t.Helper()
	reports, err := analysis.AnalyzeDirectory(loaded)
	if err != nil {
		t.Fatalf("AnalyzeDirectory: %v", err)
	}
	return reports
}

// directoryReport returns the report of the loaded file of this name.
func directoryReport(t *testing.T, loaded packageinput.Package, name string) analysis.Report {
	t.Helper()
	for _, report := range directoryReports(t, loaded) {
		if filepath.Base(report.Path) == name {
			return report
		}
	}
	t.Fatalf("no report for %s", name)
	return analysis.Report{}
}

// activeHolds reports whether the loaded set contains the active file of this name.
func activeHolds(loaded packageinput.Package, name string) bool {
	for _, file := range loaded.Files {
		if filepath.Base(file.Path) == name {
			return true
		}
	}
	return false
}

// wantConditional asserts the unchecked-sibling wording the analysis keeps for
// a selection it cannot treat as the whole active set.
func wantConditional(t *testing.T, result analysis.Result, label string) {
	t.Helper()
	if describeBound(result) != conditionalBound ||
		!slices.Equal(result.Time.Assumptions, []string{directoryRestatedNil}) {
		t.Errorf("%s: %s, assumptions %q", label, describeBound(result), result.Time.Assumptions)
	}
}

// TestAnalyzeDirectorySettlesNilChecks covers the nil-check family the
// complete active set settles: a nil comparison, a guard return, a direct nil
// return and a nil-guarded setter, each becoming an established Θ(1) whose
// evidence records the active set. The same fixture through AnalyzePackage
// and through isolated analysis keeps its assumption, because neither caller
// establishes the completeness of the checked set.
func TestAnalyzeDirectorySettlesNilChecks(t *testing.T) {
	use := packageInput("use.go", directoryUse)
	loaded := directoryLoad(t, packageInput("types.go", directoryTypes), use)
	report := directoryReport(t, loaded, "use.go")
	for _, name := range []string{"Enabled", "ID", "Clone", "SetNext"} {
		result := declarationOf(t, report, name)
		text := strings.Join(result.Time.Evidence, " ")
		if describeBound(result) != establishedBound || len(result.Time.Assumptions) != 0 ||
			!strings.Contains(text, directorySettledClause) {
			t.Errorf("%s: %s, assumptions %q, evidence %q", name, describeBound(result),
				result.Time.Assumptions, text)
		}
	}
	partial, err := analysis.AnalyzePackage(loaded.Files, loaded.FileSet)
	if err != nil {
		t.Fatal(err)
	}
	partialUse := analysis.Report{}
	for _, report := range partial {
		if filepath.Base(report.Path) == "use.go" {
			partialUse = report
		}
	}
	for _, name := range []string{"Enabled", "ID", "Clone", "SetNext"} {
		result := declarationOf(t, partialUse, name)
		if describeBound(result) != conditionalBound ||
			!slices.Equal(result.Time.Assumptions, []string{directoryRestatedNil}) {
			t.Errorf("AnalyzePackage %s: %s, assumptions %q", name, describeBound(result),
				result.Time.Assumptions)
		}
	}
	combined := syntax.Discover([]source.Snapshot{
		packageInput("all.go", directoryTypes+directoryUse),
	})[0]
	isolated, err := analysis.Analyze(combined)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Enabled", "ID", "Clone", "SetNext"} {
		result := declarationOf(t, isolated, name)
		if describeBound(result) != conditionalBound || len(result.Time.Assumptions) != 1 ||
			!strings.Contains(result.Time.Assumptions[0], "another file of the same package") {
			t.Errorf("isolated %s: %s, assumptions %q", name, describeBound(result),
				result.Time.Assumptions)
		}
	}
}

// TestAnalyzeDirectoryKeepsIndependentAssumptions covers the proofs that
// settle the nil shadow but keep their other preconditions: a guarded
// constructor stays conditional on its storage assumption. A nil test
// combined with len settles both names and becomes established, so the
// combined proof records both settled facts and keeps no assumption.
func TestAnalyzeDirectoryKeepsIndependentAssumptions(t *testing.T) {
	loaded := directoryLoad(t, packageInput("types.go", directoryTypes), packageInput("use.go", directoryUse))
	report := directoryReport(t, loaded, "use.go")
	constructor := declarationOf(t, report, "NewRecorder")
	if describeBound(constructor) != conditionalBound ||
		!slices.Equal(constructor.Time.Assumptions, []string{directoryStorage}) ||
		!strings.Contains(strings.Join(constructor.Time.Evidence, " "), directorySettledClause) {
		t.Errorf("NewRecorder: %s, assumptions %q", describeBound(constructor), constructor.Time.Assumptions)
	}
	mixed := declarationOf(t, report, "Mixed")
	text := strings.Join(mixed.Time.Evidence, " ")
	if describeBound(mixed) != establishedBound || len(mixed.Time.Assumptions) != 0 ||
		!strings.Contains(text, directorySettledClause) || !strings.Contains(text, directorySettledLen) {
		t.Errorf("Mixed: %s, assumptions %q, evidence %q", describeBound(mixed),
			mixed.Time.Assumptions, text)
	}
}

// TestAnalyzeDirectorySettlesDescriptorReads covers the descriptor reads the
// complete active set settles: a slice length and capacity read over a field,
// the conditional length reads inside a boolean guard and a string length read
// each become an established Θ(1) whose evidence records the active set, and a
// map length read keeps its entry-count assumption beside the settled
// evidence. The same fixtures through AnalyzePackage keep the
// unchecked-sibling wording, because that caller does not establish the
// completeness of the checked set.
func TestAnalyzeDirectorySettlesDescriptorReads(t *testing.T) {
	loaded := directoryLoad(t, packageInput("types.go", directoryTypes), packageInput("use.go", directoryUse))
	report := directoryReport(t, loaded, "use.go")
	for _, tc := range []struct {
		name     string
		evidence string
	}{
		{"Len", directorySettledLen},
		{"Size", directorySettledCap},
		{"IsPartial", directorySettledLen},
		{"Label", directorySettledLen},
	} {
		result := declarationOf(t, report, tc.name)
		text := strings.Join(result.Time.Evidence, " ")
		if describeBound(result) != establishedBound || len(result.Time.Assumptions) != 0 ||
			!strings.Contains(text, directorySettledClause) || !strings.Contains(text, tc.evidence) {
			t.Errorf("%s: %s, assumptions %q, evidence %q", tc.name, describeBound(result),
				result.Time.Assumptions, text)
		}
	}
	mapped := declarationOf(t, report, "Count")
	text := strings.Join(mapped.Time.Evidence, " ")
	if describeBound(mapped) != conditionalBound ||
		!slices.Equal(mapped.Time.Assumptions, []string{directoryMapCount}) ||
		!strings.Contains(text, directorySettledClause) || !strings.Contains(text, directorySettledLen) {
		t.Errorf("Count: %s, assumptions %q, evidence %q", describeBound(mapped),
			mapped.Time.Assumptions, text)
	}

	partial, err := analysis.AnalyzePackage(loaded.Files, loaded.FileSet)
	if err != nil {
		t.Fatal(err)
	}
	partialUse := analysis.Report{}
	for _, report := range partial {
		if filepath.Base(report.Path) == "use.go" {
			partialUse = report
		}
	}
	for _, tc := range []struct {
		name       string
		assumption string
	}{
		{"Len", directoryRestatedSlice},
		{"Size", directoryRestatedCap},
		{"IsPartial", directoryRestatedSlice},
		{"Label", directoryRestatedLen},
		{"Count", directoryRestatedLen},
	} {
		result := declarationOf(t, partialUse, tc.name)
		if describeBound(result) != conditionalBound || !slices.Contains(result.Time.Assumptions, tc.assumption) {
			t.Errorf("AnalyzePackage %s: %s, assumptions %q", tc.name, describeBound(result),
				result.Time.Assumptions)
		}
	}
}

// TestAnalyzeDirectoryRefusesDescriptorSettlement covers the refusals for the
// len and cap keys: a package-level binding of len, a generated local binding
// of cap and an import aliased len. Each refuses its own name's settlement and
// never the nil one: the nil proofs keep settling, and the other built-in
// keeps whatever its own name allows.
func TestAnalyzeDirectoryRefusesDescriptorSettlement(t *testing.T) {
	canary := packageInput("use.go", directoryUse)
	for _, tc := range []struct {
		name        string
		other       source.Snapshot
		established []string
		conditional []string
		lost        []string
	}{
		{
			// The parameter is any so every len call in the fixtures still
			// type-checks against the user function; its bodyless form leaves
			// its own work unproved.
			name:        "a package-level binding of len",
			other:       packageInput("shadows.go", "func len(xs any) int\n"),
			established: []string{"Size"},
			lost:        []string{"Len", "IsPartial", "Label", "Count"},
		},
		{
			name: "a generated local binding of cap",
			other: packageInput("gen.go", "// Code generated by tool. DO NOT EDIT.\n\n"+
				"func Uses(xs []int) int { cap := 1; _ = cap; return 0 }\n"),
			established: []string{"Len", "IsPartial", "Label", "Mixed"},
			conditional: []string{"Size", "Count"},
		},
		{
			// The nil half of Mixed settles here, and the len half keeps the
			// unchecked-sibling wording, so the declaration stays conditional.
			name:        "an import aliased len",
			other:       packageInput("alias.go", "import len \"strings\"\n\nfunc Alias() int { return 1 }\n"),
			established: []string{"Size"},
			conditional: []string{"Len", "IsPartial", "Label", "Count", "Mixed"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loaded := directoryLoad(t, packageInput("types.go", directoryTypes), tc.other, canary)
			report := directoryReport(t, loaded, "use.go")
			for _, name := range tc.established {
				if got := describeBound(declarationOf(t, report, name)); got != establishedBound {
					t.Errorf("%s: %s, want established", name, got)
				}
			}
			for _, name := range tc.conditional {
				if got := describeBound(declarationOf(t, report, name)); got != conditionalBound {
					t.Errorf("%s: %s, want conditional", name, got)
				}
			}
			for _, name := range tc.lost {
				if result := declarationOf(t, report, name); result.Time.Supported() {
					t.Errorf("%s: %s kept a bound beside the binding", name, describeBound(result))
				}
			}
			// A binding of one name never refuses the settlement of another:
			// the pure nil proofs keep settling.
			for _, name := range []string{"Enabled", "ID"} {
				if got := describeBound(declarationOf(t, report, name)); got != establishedBound {
					t.Errorf("%s: %s, want the nil settlement to hold", name, got)
				}
			}
		})
	}
}

// TestAnalyzeDirectoryKeepsSettlementForTypeScopedNames covers the names a
// type scopes: a generated sibling's struct fields and methods keep their
// names without binding them for value references, so the descriptor reads
// and the nil checks still settle.
func TestAnalyzeDirectoryKeepsSettlementForTypeScopedNames(t *testing.T) {
	loaded := directoryLoad(t, packageInput("types.go", directoryTypes),
		packageInput("gen.go", "// Code generated by tool. DO NOT EDIT.\n\n"+
			"type Generated struct{ len int }\n\n"+
			"func (g *Generated) Len() int { return g.len }\n\n"+
			"func (g *Generated) cap() int { return g.len }\n"),
		packageInput("use.go", directoryUse))
	report := directoryReport(t, loaded, "use.go")
	for _, name := range []string{"Enabled", "ID", "Mixed", "Len", "Size", "IsPartial", "Label"} {
		if got := describeBound(declarationOf(t, report, name)); got != establishedBound {
			t.Errorf("%s: %s, want established", name, got)
		}
	}
}

// TestAnalyzeDirectoryRefusesSettlement covers the refusals: a type gap
// anywhere in the checked set, an active cgo import, a dot import, an import
// aliased nil, a local binding of nil and a package-level binding of nil. In
// every case the canary declaration keeps the unchecked-sibling wording, or,
// when the checker resolves the reference to a binding, no bound at all.
func TestAnalyzeDirectoryRefusesSettlement(t *testing.T) {
	canary := packageInput("use.go", "func (r *Recorder) Enabled() bool { return r != nil && r.enabled }\n")
	for _, tc := range []struct {
		name    string
		other   source.Snapshot
		cgo     bool
		wantNil bool
	}{
		{
			name:  "a type gap in a context file",
			other: packageInput("gap.go", "var Bad = missing\n"),
		},
		{
			name:  "an active cgo import",
			other: packageInput("cgo.go", "import \"C\"\n\nfunc Cgo() int { return 1 }\n"),
			cgo:   true,
		},
		{
			name:  "a dot import",
			other: packageInput("dot.go", "import . \"fmt\"\n\nfunc Dot() int { return 1 }\n"),
		},
		{
			name:  "an import aliased nil",
			other: packageInput("alias.go", "import nil \"fmt\"\n\nfunc Alias() int { return 1 }\n"),
		},
		{
			name: "a local binding of nil",
			other: packageInput("local.go", "func Uses(r *Recorder) bool {\n"+
				"if r == nil { return false }\n"+
				"nil := r.enabled\n"+
				"_ = nil\n"+
				"return true\n"+
				"}\n"),
		},
		{
			name:    "a package-level binding of nil",
			other:   packageInput("shadow.go", "var nil *Recorder\n"),
			wantNil: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loaded := directoryLoad(t, packageInput("types.go", directoryTypes), tc.other, canary)
			if tc.cgo && !activeHolds(loaded, "cgo.go") {
				t.Skip("cgo is disabled in the default build context, so the file is not active")
			}
			result := declarationOf(t, directoryReport(t, loaded, "use.go"), "Enabled")
			if tc.wantNil {
				if result.Time.Supported() {
					t.Errorf("treated the binding as the predeclared nil: %s", describeBound(result))
				}
				return
			}
			wantConditional(t, result, tc.name)
			if name := filepath.Base(tc.other.Path); name == "cgo.go" || name == "dot.go" || name == "alias.go" {
				// The refusal is the import scan, not a type gap: the file
				// itself reports none, and the settlement is still refused.
				if report := directoryReport(t, loaded, name); report.IllTyped {
					t.Errorf("the import file reports a type gap: %v", report.TypeErrors)
				}
			}
		})
	}
}

// TestAnalyzeDirectoryRequiresIntactSet covers the loader-backed guard: the
// intact set settles, but a fabricated Package, a real load truncated to omit
// a sibling, a same-length substitution and a foreign file all keep the
// unchecked-sibling wording or fail, because only the loader's own record of
// the set it returned can settle it.
func TestAnalyzeDirectoryRequiresIntactSet(t *testing.T) {
	// The intact clean set settles, which is what the hand-built sets below
	// imitate without the loader's record.
	clean := directoryLoad(t, packageInput("types.go", directoryTypes), packageInput("use.go", directoryUse))
	if got := describeBound(declarationOf(t, directoryReport(t, clean, "use.go"), "Enabled")); got != establishedBound {
		t.Fatalf("the intact set did not settle: %s", got)
	}

	// A fabricated Package carries no loader roots, even when its trees are
	// otherwise complete and clean.
	fabricatedFiles, fabricatedSet := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("types.go", directoryTypes), packageInput("use.go", directoryUse),
	})
	fabricated := packageinput.Package{Files: fabricatedFiles, FileSet: fabricatedSet}
	wantConditional(t, declarationOf(t, directoryReport(t, fabricated, "use.go"), "Enabled"), "fabricated")

	// A real load truncated to omit the sibling that binds nil keeps the
	// wording, although the remaining trees are the ones the intact run
	// settled with.
	shadowed := directoryLoad(t, packageInput("types.go", directoryTypes),
		packageInput("use.go", directoryUse), packageInput("shadow.go", "var nil *Recorder\n"))
	truncated := shadowed
	truncated.Files = shadowed.Files[1:]
	truncated.Snapshots = shadowed.Snapshots[1:]
	wantConditional(t, declarationOf(t, directoryReport(t, truncated, "use.go"), "Enabled"), "truncated")

	// A same-length substitution keeps it as well: the swapped set is
	// otherwise clean, so only the loader's record can refuse it.
	swapped := clean
	swapped.Files = []syntax.File{clean.Files[1], clean.Files[0]}
	wantConditional(t, declarationOf(t, directoryReport(t, swapped, "use.go"), "Enabled"), "substituted")

	// A file from another load fails the selection outright, even at the
	// same length.
	foreign := directoryLoad(t, packageInput("other.go", directoryTypes))
	replaced := packageinput.Package{
		Files:   []syntax.File{foreign.Files[0], clean.Files[1]},
		FileSet: clean.FileSet,
	}
	if _, err := analysis.AnalyzeDirectory(replaced); err == nil {
		t.Error("the selection accepted a file from another load")
	}
}

// TestAnalyzeDirectoryRefusesNilFirstNode covers the mutated result: a real
// load whose file Nodes are replaced with a single nil node is no longer the
// set the loader returned, and the analysis refuses it with an error and no
// reports instead of panicking on the nil node.
func TestAnalyzeDirectoryRefusesNilFirstNode(t *testing.T) {
	loaded := directoryLoad(t, packageInput("types.go", directoryTypes), packageInput("use.go", directoryUse))
	for index := range loaded.Files {
		if filepath.Base(loaded.Files[index].Path) == "use.go" {
			// Replace the slice, not the nodes it holds: the backing tree and
			// the source file stay as the loader parsed them.
			loaded.Files[index].Nodes = []*syntax.Node{nil}
		}
	}
	if loaded.Intact(loaded.Files) {
		t.Error("the mutated result still matches the loader's record")
	}
	reports, err := analysis.AnalyzeDirectory(loaded)
	if err == nil {
		t.Fatal("AnalyzeDirectory accepted a result whose first node is nil")
	}
	if reports != nil {
		t.Errorf("AnalyzeDirectory returned %d reports with the error", len(reports))
	}
}
