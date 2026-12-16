package analysis_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func TestUsageShadowLocations(t *testing.T) {
	const src = `package demo
type ID = int
type int = string
type (
//line imaginary.go:1000
 rune = byte
 kept = rune
)
type error struct{ message string }
func Local() { type bool = string }
func Join(a,b int) int { return a+b }
`
	report, usage, err := analysis.AnalyzeWithUsage(discoverSource(t, src))
	if err != nil {
		t.Fatal(err)
	}
	want := []analysis.ShadowedType{{Name: "int", Line: 3}, {Name: "rune", Line: 6}, {Name: "error", Line: 9}}
	if usage.Package != "demo" || !slices.Equal(usage.Shadows, want) {
		t.Fatalf("unexpected declarations in %q: %v", usage.Package, usage.Shadows)
	}
	for i, result := range report.Results {
		if result.Kind == analysis.TargetFunction && result.Name == "Join" {
			if got := usage.Declarations[i].Universe; !slices.Equal(got, []string{"string"}) {
				t.Errorf("same-file alias resolves to %v", got)
			}
			return
		}
	}
	t.Fatal("missing Join")
}

func TestUsageTracksResolvedDependencies(t *testing.T) {
	const src = `package demo
type ID = int
type Key = ID
type box struct { field Key }
var a,b Key
const ( first uint32 = 1; second; third; other float32 = 2; fourth )
func Compare() bool {return a < b}
func Literal() string { return "int" }
func Parameter(int bool) bool {return !int}
func Field(s struct{ int bool }) bool {return s.int}
func Local() string {type int = string; var x int; return x}
func Label() bool {return third > 0}
func Another() bool {return fourth > 0}
func Via(x Key) Key {return x}
func Leaf() bool {var local int; return local==0}
func Chain() bool {return Leaf()}
func (b box) Get() bool {return b.field==0}
func Use(b box) bool {return b.Get()}
func F() bool {return G()}
func G() bool {var v uint8; return v==0 || F()}
`
	file := discoverSource(t, src)
	plain, err := analysis.Analyze(file)
	if err != nil {
		t.Fatal(err)
	}
	report, usage, err := analysis.AnalyzeWithUsage(file)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(report, plain) {
		t.Fatal("collecting type uses changed the analysis report")
	}
	if len(usage.Shadows) != 0 || len(usage.Declarations) != len(report.Results) {
		t.Fatalf("unexpected usage metadata: %+v", usage)
	}
	want := map[string][]string{
		"Compare": {"bool", "int"}, "Literal": {"string"}, "Parameter": {"bool"}, "Field": {"bool"}, "Local": {"string"},
		"Another": {"bool", "float32"}, "Label": {"bool", "uint32"}, "Via": {"int"}, "Leaf": {"bool", "int"}, "Chain": {"bool", "int"},
		"Get": {"bool", "int"}, "Use": {"bool", "int"}, "F": {"bool", "uint8"}, "G": {"bool", "uint8"},
	}
	for i, result := range report.Results {
		got := usage.Declarations[i].Universe
		if result.Kind != analysis.TargetFunction {
			if len(got) != 0 {
				t.Errorf("non-function result %d carries %v", i, got)
			}
			continue
		}
		name := result.Name
		if expected, ok := want[name]; !ok || !slices.Equal(got, expected) {
			t.Errorf("%s: got %v, want %v", name, got, expected)
		}
		delete(want, name)
	}
	if len(want) != 0 {
		t.Errorf("missing declarations %v", want)
	}
}
