package analysis_test

import (
	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"go/token"
	"slices"
	"strings"
	"testing"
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
