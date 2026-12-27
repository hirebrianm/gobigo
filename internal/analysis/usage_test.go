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

// The universe declares four kinds of name a package-level declaration can hide:
// a type, a Boolean constant, a counter and a function, plus the zero value nil,
// which the specification lists apart from the other three.
func TestUsagePredeclaredKinds(t *testing.T) {
	for name, want := range map[string]analysis.PredeclaredKind{
		"bool":   analysis.PredeclaredType,
		"int":    analysis.PredeclaredType,
		"string": analysis.PredeclaredType,
		"error":  analysis.PredeclaredType,
		"any":    analysis.PredeclaredType,
		"true":   analysis.PredeclaredBoolean,
		"false":  analysis.PredeclaredBoolean,
		// iota is a counter, not a Boolean constant.
		"iota": analysis.PredeclaredConstant,
		// nil is the universe's zero value, not a constant or a function.
		"nil":  analysis.PredeclaredNil,
		"len":  analysis.PredeclaredFunction,
		"cap":  analysis.PredeclaredFunction,
		"make": analysis.PredeclaredFunction,
		"min":  analysis.PredeclaredFunction,
		"Bool": analysis.NotPredeclared,
		"":     analysis.NotPredeclared,
	} {
		if got := analysis.Predeclared(name); got != want {
			t.Errorf("Predeclared(%q) = %d, want %d", name, got, want)
		}
	}
}

// Every package-level declaration form that hides a predeclared type, constant,
// function or the zero value nil is a shadow, and every form that cannot reach
// package scope is not.
func TestUsagePredeclaredShadows(t *testing.T) {
	const pre = "package demo\n"
	for _, tt := range []struct {
		name string
		src  string
		want []analysis.ShadowedType
	}{
		{"VarType", pre + "var int = func(n int64) string { return \"z\" }\n",
			[]analysis.ShadowedType{{Name: "int", Line: 2}}},
		{"VarBuiltin", pre + "var len = func(s string) string { return s }\n",
			[]analysis.ShadowedType{{Name: "len", Line: 2}}},
		{"ConstConstant", pre + "const iota = \"abc\"\n",
			[]analysis.ShadowedType{{Name: "iota", Line: 2}}},
		{"FuncType", pre + "func int() int64 { return 0 }\n",
			[]analysis.ShadowedType{{Name: "int", Line: 2}}},
		{"FuncBuiltin", pre + "func len(s string) int { return 0 }\n",
			[]analysis.ShadowedType{{Name: "len", Line: 2}}},
		{"Group", pre + "var (\n//line imaginary.go:700\n\tlen, cap = 1, 2\n)\n",
			[]analysis.ShadowedType{{Name: "len", Line: 4}, {Name: "cap", Line: 4}}},
		// A package-level nil hides the universe's zero value like any other name.
		{"VarNil", pre + "var nil *any\n",
			[]analysis.ShadowedType{{Name: "nil", Line: 2}}},
		{"Unrelated", pre + "var lenna = 1\nfunc Length(s string) int { return len(s) }\n", nil},
		{"Method", pre + "type box struct{}\nfunc (box) len() int { return 0 }\n", nil},
		{"Field", pre + "type box struct{ len int }\n", nil},
		{"Local", pre + "func Other(s string) int { var len = 1; return len }\n", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, usage, err := analysis.AnalyzeWithUsage(discoverSource(t, tt.src))
			if err != nil {
				t.Fatal(err)
			}
			if len(usage.Shadows) != len(tt.want) || !slices.Equal(usage.Shadows, tt.want) {
				t.Fatalf("shadows in %q: got %v, want %v", tt.src, usage.Shadows, tt.want)
			}
		})
	}
}

// Every package-level declaration form that hides a predeclared Boolean constant
// is a shadow, and every form that cannot reach package scope is not.
func TestUsageBooleanConstantShadows(t *testing.T) {
	const pre = "package demo\n"
	for _, tt := range []struct {
		name string
		src  string
		want []analysis.ShadowedType
	}{
		{"Vars", pre + "var true, false = \"a\", \"b\"\nvar A, B = &true, &false\n",
			[]analysis.ShadowedType{{Name: "true", Line: 2}, {Name: "false", Line: 2}}},
		{"Const", pre + "const (\n//line imaginary.go:900\ntrue, false = 1, 2\n)\n",
			[]analysis.ShadowedType{{Name: "true", Line: 4}, {Name: "false", Line: 4}}},
		{"Type", pre + "type true = string\n",
			[]analysis.ShadowedType{{Name: "true", Line: 2}}},
		{"Func", pre + "func true() string { return \"y\" }\n",
			[]analysis.ShadowedType{{Name: "true", Line: 2}}},
		{"Method", pre + "type other struct{}\nfunc (other) true() string { return \"y\" }\n", nil},
		{"Field", pre + "type box struct{ true string }\nfunc (b box) Get() string { return b.true }\n", nil},
		{"Local", pre + "func Other() string { var true = \"y\"; return true }\n", nil},
		// A package-level iota hides the universe counter, which is its own kind and
		// never hides one of the two Boolean constants.
		{"Iota", pre + "const iota = 1\nconst other = iota\n",
			[]analysis.ShadowedType{{Name: "iota", Line: 2}}},
		{"LocalIota", pre + "func Other() int { const iota = 1; return iota }\n", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, usage, err := analysis.AnalyzeWithUsage(discoverSource(t, tt.src))
			if err != nil {
				t.Fatal(err)
			}
			if len(usage.Shadows) != len(tt.want) || !slices.Equal(usage.Shadows, tt.want) {
				t.Fatalf("shadows in %q: got %v, want %v", tt.src, usage.Shadows, tt.want)
			}
		})
	}
}

// A reference counts only when the checker resolved it to the universe's own
// Boolean constant, and the use travels through same-file declarations. The
// constant Zero reads the universe counter, which is a different kind.
func TestUsageTracksBooleanConstantUses(t *testing.T) {
	const src = `package demo
func Equal() bool {return true == false}
var Flag = true
func Chain() bool {return Chain2()}
func Chain2() bool {return Flag}
func Parameter(true, false string) bool {return true == false}
func Field(s struct{ true string }) bool {return s.true == s.true}
func Local() bool {const true, false = 1, 2; return true == 1}
const Zero = iota
func Stable() bool {return Zero == 0}
type other struct{}
func (other) Flag() bool {return false}
func Member(o other) bool {return o.Flag()}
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
		t.Fatal("collecting Boolean constant uses changed the analysis report")
	}
	want := map[string][]string{
		"Equal": {"bool", "false", "true"}, "Chain": {"bool", "true"}, "Chain2": {"bool", "true"},
		"Parameter": {"bool", "string"}, "Field": {"bool", "string"}, "Local": {"bool"},
		"Flag": {"bool", "false"}, "Member": {"bool", "false"}, "Stable": {"bool", "iota"},
	}
	if len(usage.Shadows) != 0 {
		t.Errorf("unexpected shadows %v", usage.Shadows)
	}
	for i, result := range report.Results {
		if result.Kind != analysis.TargetFunction {
			continue
		}
		name := result.Name
		expected, ok := want[name]
		if !ok {
			t.Errorf("unexpected declaration %s", name)
			continue
		}
		if got := usage.Declarations[i].Universe; !slices.Equal(got, expected) {
			t.Errorf("%s: got %v, want %v", name, got, expected)
		}
		delete(want, name)
	}
	if len(want) != 0 {
		t.Errorf("missing declarations %v", want)
	}
}

// The uses a package-level shadow can invalidate are not only Boolean constants:
// an inferred type read from a universe type, a call of a universe function, a
// value read from the universe counter and the zero value a generic argument
// spells all travel the same way. A local or parameter of the same spelling does
// not, because the checker resolves it to its own object.
func TestUsageTracksPredeclaredUses(t *testing.T) {
	const src = `package demo
var x, y = int(1), int(2)
var A, B = &x, &y
func Eq() bool { return x == y }
var text, other = "ab", "abc"
func Lengths() bool { return len(text) == len(other) }
func Direct() bool { return len(text) == 2 }
func Via() int { return Sized() }
func Sized() int { return len(text) }
func Sum() int { return x + y }
const Counter = iota
func Count() int { return Counter }
func Parameter(len, int string) bool { return len == int }
func Field(s struct{ len int }) bool { return s.len == 0 }
func Local() int { const len = 1; var x = len; return x }
func IntLocal() bool { const int = 1; return int == 1 }
func pick[T any](a *T, v T) T {return v}
var first, second = pick(nil, 1), pick(nil, 2)
var C, D = &first, &second
func ZeroEq() bool { return first == second }
var pointer *int = nil
func Zero() bool { return pointer == nil }
func NilParameter(nil *int, other *int) bool { return nil == other }
func NilLocal() bool { nil := 1; return nil == 1 }
type Box[T any] struct{}
func (Box[T]) Grab() (z int) { return }
var p, q = Box[bool]{}.Grab(), Box[bool]{}.Grab()
var P, Q = &p, &q
func GrabEq() bool { return p == q }
var holder Box[bool]
var bound = holder.Grab
var r, s = bound(), bound()
var R, S = &r, &s
func BoundEq() bool { return r == s }
var expression = Box[bool].Grab
var v, w = expression(holder), expression(holder)
var V, W = &v, &w
func ExprEq() bool { return v == w }
type Tag[U any] struct{}
func (Tag[U]) Read() (z int32) { return }
var h, k = Tag[bool]{}.Read(), Tag[bool]{}.Read()
var H, K = &h, &k
func TagEq() bool { return h == k }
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
		t.Fatal("collecting predeclared uses changed the analysis report")
	}
	want := map[string][]string{
		"Eq": {"bool", "int"}, "Lengths": {"bool", "len"}, "Direct": {"bool", "len"},
		"Via": {"int", "len"}, "Sized": {"int", "len"}, "Sum": {"int"},
		"Count": {"int", "iota"}, "Parameter": {"bool", "string"},
		// The field named len is not a universe function, but its own type int is.
		"Field": {"bool", "int"}, "Local": {"int"}, "IntLocal": {"bool"},
		// The zero value travels from the generic argument to the variables it
		// infers, and the parameter and local named nil stay their own objects.
		"pick": {"any"}, "ZeroEq": {"any", "bool", "nil"}, "Zero": {"bool", "int", "nil"},
		"NilParameter": {"bool", "int"}, "NilLocal": {"bool"},
		// A method selected through an instantiated type, a bound method value or a
		// method expression reaches its own declaration, so GrabEq, BoundEq and
		// ExprEq carry the int Grab declares and TagEq carries only int32.
		"Grab": {"any", "int"}, "GrabEq": {"any", "bool", "int"},
		"BoundEq": {"any", "bool", "int"}, "ExprEq": {"any", "bool", "int"},
		"Read": {"any", "int32"}, "TagEq": {"any", "bool", "int32"},
	}
	if len(usage.Shadows) != 0 {
		t.Errorf("unexpected shadows %v", usage.Shadows)
	}
	for i, result := range report.Results {
		if result.Kind != analysis.TargetFunction {
			continue
		}
		name := result.Name
		expected, ok := want[name]
		if !ok {
			t.Errorf("unexpected declaration %s", name)
			continue
		}
		if got := usage.Declarations[i].Universe; !slices.Equal(got, expected) {
			t.Errorf("%s: got %v, want %v", name, got, expected)
		}
		delete(want, name)
	}
	if len(want) != 0 {
		t.Errorf("missing declarations %v", want)
	}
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
