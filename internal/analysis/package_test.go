package analysis_test

import (
	"fmt"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

func packageInput(path, code string) source.Snapshot {
	return source.Snapshot{Path: "/fixtures/" + path, Data: []byte("package p\n" + code + "\n")}
}

func packageReports(t *testing.T, files []syntax.File, set *token.FileSet) []analysis.Report {
	t.Helper()
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	reports, err := analysis.AnalyzePackage(files, set)
	if err != nil || len(reports) != len(files) {
		t.Fatalf("got %d reports: %v", len(reports), err)
	}
	for i, r := range reports {
		if files[i].Path != paths[i] || r.Path != paths[i] {
			t.Fatalf("input or result order changed at %d", i)
		}
		for _, v := range r.Results {
			if !slices.Contains(files[i].Nodes, v.Target) || !v.Target.Range.Valid() {
				t.Fatalf("%s: invalid target", r.Path)
			}
		}
		scope := strings.Join(r.Limitations, " ")
		if !strings.Contains(scope, "package") || strings.Contains(scope, "single-file") || strings.Contains(scope, "/fixtures/") {
			t.Errorf("unexpected evidence scope %q", scope)
		}
	}
	return reports
}

func TestPackageSiblingTypes(t *testing.T) {
	for _, tc := range []struct {
		name, definition, use string
		want, alone           bool
	}{
		{"alias", "type Count = int", "func Pick(n Count) int { if n>0{return 1};return 0 }", true, false},
		{"shadow", "type int = string", "func Join(a,b int)int{return a+b}", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether([]source.Snapshot{
				packageInput("types.go", tc.definition), packageInput("ops.go", tc.use), packageInput("other.go", "var unseen = missing"),
			})
			isolated, err := analysis.Analyze(files[1])
			if err != nil || isolated.Results[0].Supported() != tc.alone {
				t.Fatal("unexpected isolated result", err)
			}
			merged := syntax.Discover([]source.Snapshot{packageInput("combined.go", tc.definition+"\n"+tc.use)})
			combined, err := analysis.Analyze(merged[0])
			if err != nil || combined.IllTyped {
				t.Fatal("invalid combined fixture", err)
			}
			var want string
			for _, v := range combined.Results {
				if v.Kind == analysis.TargetFunction {
					want = describeBound(v)
				}
			}
			group := files[:2]
			for _, index := range []int{1, 0} {
				got := packageReports(t, group, set)[index]
				if got.IllTyped || got.Results[0].Supported() != tc.want || describeBound(got.Results[0]) != want {
					t.Fatalf("split and combined declarations differ: %v %s", got.TypeErrors, got.Results[0].Reason)
				}
				slices.Reverse(group)
			}
		})
	}
}

// TestPackageSiblingConstantString covers a byte read whose string constant is
// a sibling declaration.
//
// Reasoning: the single-file view cannot see the sibling constant, so the read
// stays unknown until the package joins the two declarations, after which the
// function and its return earn the established constant bound in either input
// order. A parameter named like the constant shadows it, so the map lookup
// that replaces the read keeps the unknown bound it carries on its own.
func TestPackageSiblingConstantString(t *testing.T) {
	const sibling = "const digits = \"01\" + \"23\""
	for _, tc := range []struct {
		name, use, want string
	}{
		{"constant byte read", "func Read(i int) byte { return digits[i] }", establishedBound},
		{"shadowed by parameter", "func Read(digits map[int]byte, i int) byte { return digits[i] }", boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			use := packageInput("use.go", tc.use)
			src := string(use.Data)
			isolated, err := analysis.Analyze(syntax.Discover([]source.Snapshot{use})[0])
			if err != nil || isolated.Results[0].Supported() {
				t.Fatal("unexpected isolated result", err)
			}
			files, set := syntax.DiscoverTogether([]source.Snapshot{
				packageInput("sib.go", sibling), use,
			})
			group := files
			for _, index := range []int{1, 0} {
				report := packageReports(t, group, set)[index]
				if report.IllTyped {
					t.Fatalf("invalid package fixture: %v", report.TypeErrors)
				}
				for _, anchor := range []string{"func Read", "return digits[i]"} {
					result := resultAt(t, report, src, anchor)
					if got := describeBound(result); got != tc.want {
						t.Fatalf("%s = %s, want %s (%s)", anchor, got, tc.want, result.Reason)
					}
				}
				slices.Reverse(group)
			}
		})
	}
}

// aliasSpot is one physical position a repeated explicit alias must be reported
// at: the line and column of an occurrence after the first.
type aliasSpot struct{ line, column int }

// duplicateAliasCases are the layouts one file can bind a local import name in.
// A name declared twice redeclares that identifier, so each repetition after the
// first is a problem at its own position even for the same path. Blank, dot and
// implicit names are skipped, and a layout the check skips still states its
// imports and keeps its bounds.
var duplicateAliasCases = []struct {
	name    string
	code    string
	want    []aliasSpot
	imports string
}{
	{"two declarations", "import a \"fmt\"\nimport a \"os\"", []aliasSpot{{3, 8}}, "fmt, os"},
	{"one group", "import (\n\ta \"fmt\"\n\ta \"os\"\n)", []aliasSpot{{4, 2}}, "fmt, os"},
	{"three declarations", "import a \"fmt\"\nimport a \"os\"\nimport a \"strings\"",
		[]aliasSpot{{3, 8}, {4, 8}}, "fmt, os, strings"},
	{"the same alias and path on one line", "import a \"fmt\"; import a \"fmt\"",
		[]aliasSpot{{2, 24}}, "fmt, fmt"},
	{"repeated blank name", "import _ \"fmt\"\nimport _ \"os\"", nil, "fmt, os"},
	{"repeated dot name", "import . \"fmt\"\nimport . \"os\"", nil, "fmt, os"},
	{"distinct aliases", "import a \"fmt\"\nimport b \"fmt\"", nil, "fmt, fmt"},
	{"repeated implicit path", "import \"os\"\nimport \"os\"", nil, "os, os"},
	{"an implicit suffix is not guessed", "import \"math/big\"\nimport big \"os\"", nil, "math/big, os"},
	{"physical line past a directive",
		"//line elsewhere.go:99\nimport a \"fmt\"\n//line elsewhere.go:100\nimport a \"os\"",
		[]aliasSpot{{5, 8}}, "fmt, os"},
}

// checkDuplicateAliases states what one layout costs the file that carries it: it
// is ill typed exactly when it repeats an explicit alias, once per occurrence
// after the first, and each problem names that occurrence's own line and column
// rather than the first spelling or a line a directive invented. The imports the
// file declares are stated unchanged either way.
func checkDuplicateAliases(t *testing.T, label string, report analysis.Report, want []aliasSpot, imports string) {
	t.Helper()
	if got := report.IllTyped; got != (len(want) > 0) {
		t.Errorf("%s: ill typed = %v, want %v: %v", label, got, len(want) > 0, report.TypeErrors)
	}
	if len(report.TypeErrors) != len(want) {
		t.Errorf("%s: reported %v, want %d problem(s) at %v", label, report.TypeErrors, len(want), want)
		return
	}
	for index, spot := range want {
		prefix := fmt.Sprintf("line %d, column %d:", spot.line, spot.column)
		if got := report.TypeErrors[index]; !strings.HasPrefix(got, prefix) {
			t.Errorf("%s: problem %d names %q, want the prefix %q", label, index, got, prefix)
		}
		if strings.Contains(report.TypeErrors[index], "elsewhere") {
			t.Errorf("%s: problem %d names the line a directive invented: %q", label, index,
				report.TypeErrors[index])
		}
	}
	if stated := strings.Join(report.Limitations, " "); !strings.Contains(stated, imports) {
		t.Errorf("%s: states its imports as %q, want %q", label, stated, imports)
	}
}

// TestDuplicateImportAliasesSingleFile covers the single-file view of the rule.
func TestDuplicateImportAliasesSingleFile(t *testing.T) {
	for _, layout := range duplicateAliasCases {
		t.Run(layout.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package p\n"+layout.code+"\n")
			checkDuplicateAliases(t, layout.name, report, layout.want, layout.imports)
		})
	}
}

// TestPackageDuplicateImportAliases covers the scope of the rule in package mode:
// an alias is bound in the file that declares it, so a repeat in one file says
// nothing about a sibling that spells the same name, and neither file loses an
// import from its limitations.
func TestPackageDuplicateImportAliases(t *testing.T) {
	const sibling = "import a \"fmt\"\nimport b \"os\"\n\n// Show prints a value.\n" +
		"func Show() { a.Println(1); _ = b.Args }"
	for _, layout := range duplicateAliasCases {
		t.Run(layout.name, func(t *testing.T) {
			dup, sib := packageInput("dup.go", layout.code), packageInput("sib.go", sibling)
			files, set := syntax.DiscoverTogether([]source.Snapshot{dup, sib})
			group := files
			for range 2 {
				for _, report := range packageReports(t, group, set) {
					want, imports := layout.want, layout.imports
					if report.Path != dup.Path {
						want, imports = nil, "fmt, os"
					}
					checkDuplicateAliases(t, report.Path, report, want, imports)
				}
				slices.Reverse(group)
			}
		})
	}
}

func TestPackageFileLocalDiagnostics(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("good.go", "//line other.go:99\nfunc Good(n int)int{return n+1234}"),
		packageInput("bad.go", "//line other.go:99\nfunc Oops(n int)int{return wrong}"),
		packageInput("import.go", "import \"fmt\"\nfunc Show(){fmt.Println(1)}"),
	})
	reports := packageReports(t, files, set)
	if reports[0].IllTyped || !reports[0].Results[0].Supported() {
		t.Error("a sibling error affected Good")
	}
	if !reports[1].IllTyped || len(reports[1].TypeErrors) == 0 || !strings.HasPrefix(reports[1].TypeErrors[0], "line 3,") {
		t.Errorf("missing physical diagnostic %v", reports[1].TypeErrors)
	}
	for i, r := range reports {
		if strings.Contains(strings.Join(r.Limitations, " "), "fmt") != (i == 2) {
			t.Errorf("wrong import scope in %s", r.Path)
		}
	}
	if reports[2].IllTyped {
		t.Errorf("unloaded import marked as ill typed: %v", reports[2].TypeErrors)
	}
}

func TestPackageCycleFailsClosed(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("a.go", "type A = B"), packageInput("b.go", "type B = A\nfunc Bad(x B) B{return x}"),
	})
	r := packageReports(t, files, set)
	if !r[0].IllTyped && !r[1].IllTyped {
		t.Fatal("missing cycle diagnostic")
	}
	for _, v := range r[1].Results {
		if v.Kind == analysis.TargetFunction && v.Supported() {
			t.Error("cyclic type earned a bound")
		}
	}
}

// Change one requirement at a time and check which file owns any type error.
func TestPackageScalarLeafCallAcrossFiles(t *testing.T) {
	const leaf = "func Twice(x int) int { return x + x }"
	for _, tc := range []struct {
		name, callee, call, reason, prelude string
		supported                           bool
		leafBroken, callerBroken            bool
	}{
		{name: "a sibling leaf", callee: leaf, call: "Twice(x)", reason: "call of the scalar leaf Twice",
			supported: true},
		{name: "a two-parameter leaf", callee: "func Twice(x, y int) int { return x + y }",
			call: "Twice(x,x)", reason: "call of the scalar leaf Twice", supported: true},
		{name: "missing second argument", callee: "func Twice(x, y int) int { return x + y }",
			call: "Twice(x)", reason: "wrong number of arguments", callerBroken: true},
		{name: "a zero-parameter leaf", callee: "func Twice() int {return 2}", call: "Twice()", reason: "call of the scalar leaf Twice", supported: true},
		{name: "the callee's body calls itself", callee: "func Twice(x int) int { return Twice(x) }",
			call: "Twice(x)", reason: "the package declares it"},
		{name: "the callee's body holds a problem", callee: "func Twice(x int) int { return x + wrong }",
			call: "Twice(x)", reason: "the package declares it", leafBroken: true},
		{name: "the callee is declared nowhere", call: "Twice(x)", callerBroken: true,
			reason: "call to Twice is not a supported operation"},
		{name: "an argument of a type the parameter does not take", callee: leaf, call: `Twice("doubled")`,
			reason: "not a resolved fixed-width scalar", callerBroken: true},
		{name: "an argument with the wrong arity", callee: leaf, call: "Twice(x, x)",
			reason: "wrong number of arguments", callerBroken: true},
		// A conditional argument rides up onto the call instead of refusing it, so the
		// argument the rules cannot bound is one the rules cannot cost at all, and the
		// refusal names it.
		{name: "an argument the rules cannot bound", callee: leaf, call: "Twice(next())",
			prelude: "var next func() int\n\n", reason: "call to next is not a supported operation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			use := tc.prelude + "func Use(x int, xs []int) int { return " + tc.call + " }"
			selection := []source.Snapshot{packageInput("caller.go", use)}
			if tc.callee != "" {
				selection = append([]source.Snapshot{packageInput("leaf.go", tc.callee)}, selection...)
			}
			files, set := syntax.DiscoverTogether(selection)
			reports := packageReports(t, files, set)
			caller := reports[len(files)-1]
			result := onlyResultAt(t, caller, "package p\n"+use+"\n", tc.call, analysis.TargetExpression, "")
			if result.Time.Supported() != tc.supported {
				t.Errorf("the call is %s, want supported = %v\n  reason: %s",
					describeBound(result), tc.supported, result.Reason)
			}
			if !strings.Contains(result.Reason, tc.reason) {
				t.Errorf("reason %q does not contain %q", result.Reason, tc.reason)
			}
			// Each file carries its own diagnostics, so a problem in one never marks
			// the other's declarations, and an uncheckable callee is never a leaf.
			if got := caller.IllTyped; got != tc.callerBroken {
				t.Errorf("the caller file is ill typed = %v, want %v: %v", got, tc.callerBroken, caller.TypeErrors)
			}
			if tc.callee != "" {
				if got := reports[0].IllTyped; got != tc.leafBroken {
					t.Errorf("the sibling file is ill typed = %v, want %v: %v", got, tc.leafBroken,
						reports[0].TypeErrors)
				}
			}
		})
	}
}

// Splitting or reordering declarations must preserve the call bound.
func TestPackageScalarLeafCallOrder(t *testing.T) {
	const leaf = "func Twice(x int) int { return x + x }"
	const use = "func Use(x int) int { return Twice(x) }"
	combined := syntax.Discover([]source.Snapshot{packageInput("combined.go", leaf+"\n"+use)})
	alone, err := analysis.Analyze(combined[0])
	if err != nil || alone.IllTyped {
		t.Fatalf("invalid combined fixture: %v", err)
	}
	want := describeBound(leafCallResult(t, alone))
	for _, layout := range []struct {
		name      string
		selection []source.Snapshot
	}{
		{"one file, leaf first", []source.Snapshot{packageInput("only.go", leaf+"\n"+use)}},
		{"one file, caller first", []source.Snapshot{packageInput("only.go", use+"\n"+leaf)}},
		{"two files, leaf first", []source.Snapshot{
			packageInput("leaf.go", leaf), packageInput("caller.go", use)}},
		{"two files, caller first", []source.Snapshot{
			packageInput("caller.go", use), packageInput("leaf.go", leaf)}},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			var call analysis.Result
			for _, report := range packageReports(t, files, set) {
				for _, result := range report.Results {
					if strings.Contains(result.Reason, "call of the scalar leaf") {
						call = result
					}
				}
			}
			if got := describeBound(call); got != want {
				t.Errorf("the call is %s, want %s\n  reason: %s", got, want, call.Reason)
			}
			declared := "a function object the package declares as Twice"
			if !containsEvidence(call.Time.Evidence, declared) {
				t.Errorf("the call evidence lacks %q: %v", declared, call.Time.Evidence)
			}
		})
	}
}

// A local variable can hide a leaf with the same name.
func TestPackageScalarLeafCallMatchesObjectIdentity(t *testing.T) {
	const use = "func Use(x int) int { Twice := func(y int) int { return y }; return Twice(x) }"
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("leaf.go", "func Twice(x int) int { return x + x }"), packageInput("caller.go", use),
	})
	report := packageReports(t, files, set)[1]
	call := onlyResultAt(t, report, "package p\n"+use+"\n", "Twice(x)", analysis.TargetExpression, "")
	if call.Time.Supported() || !strings.Contains(call.Reason, "the cost of a call belongs to its callee") {
		t.Errorf("the call is %s, want the unknown of an unresolved callee\n  reason: %s",
			describeBound(call), call.Reason)
	}
}

func TestAnalyzePackageRefuses(t *testing.T) {
	a := packageInput("a.go", "")
	good, set := syntax.DiscoverTogether([]source.Snapshot{a})
	foreign, _ := syntax.DiscoverTogether([]source.Snapshot{a})
	bad, bset := syntax.DiscoverTogether([]source.Snapshot{packageInput("bad.go", "func Broken(")})
	twice, tset := syntax.DiscoverTogether([]source.Snapshot{a, a})
	mixed, mset := syntax.DiscoverTogether([]source.Snapshot{a, {Path: "/fixtures/b.go", Data: []byte("package q")}})
	dirs, dset := syntax.DiscoverTogether([]source.Snapshot{a, packageInput("subdir/b.go", "")})
	renamed := slices.Clone(good)
	renamed[0].Path = "/fixtures/b.go"
	for _, tt := range []struct {
		name  string
		files []syntax.File
		set   *token.FileSet
	}{
		{"empty", nil, set}, {"missing set", good, nil}, {"foreign tree", foreign, set}, {"no tree", []syntax.File{{}}, set},
		{"incomplete", bad, bset}, {"duplicate", twice, tset}, {"mixed names", mixed, mset}, {"directories", dirs, dset}, {"renamed", renamed, set},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := analysis.AnalyzePackage(tt.files, tt.set); err == nil || got != nil {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}
