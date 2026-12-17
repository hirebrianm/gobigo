package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func TestStringConversionIsConditional(t *testing.T) {
	for _, head := range []string{"(v Label) Error()", "Text(v Label)", "Raw(v string)", "FromAlias(v Alias)"} {
		t.Run(head, func(t *testing.T) {
			src := decl("type Label string", "type Alias = string", "func "+head+" string {return string(v)}")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatal(report.TypeErrors)
			}
			reasons := map[string]bool{}
			evidence := map[*string]bool{}
			assumptions := map[*string]bool{}
			for _, anchor := range []string{"func ", "return string", "string(v)"} {
				r := resultAt(t, report, src, anchor)
				b := r.Time
				if describeBound(r) != conditionalBound || b.Growth != analysis.GrowthConstant ||
					carriesAForeignFact(r) || len(b.Assumptions) != 1 ||
					b.Assumptions[0] != "no unchecked source shadows the predeclared type string" {
					t.Fatalf("unexpected bound for %q:\n%s", anchor, dumpResults(report))
				}
				text := strings.Join(b.Evidence, " ")
				if !strings.Contains(text, "fixed-size") || !strings.Contains(text, "predeclared string") {
					t.Fatalf("missing conversion evidence: %q", text)
				}
				if r.Reason == "" || reasons[r.Reason] || evidence[&b.Evidence[0]] || assumptions[&b.Assumptions[0]] {
					t.Errorf("scope or mutable proof data shared at %q", anchor)
				}
				reasons[r.Reason] = true
				evidence[&b.Evidence[0]] = true
				assumptions[&b.Assumptions[0]] = true
			}
		})
	}
}

const stringConversionRefusals = `package demo

type Label string
type Bytes []byte
type Generic[T any] string
type Alias = string
var other Label

func Wrong(v Label) string               { return string(other) }
func (v Label) WithArg(i int) string      { return string(v) }
func (v Generic[T]) Show() string         { return string(v) }
func AsAlias(v Label) Alias               { return string(v) }
func TargetAlias(v Label) string          { return Alias(v) }
func Ellipsis(v ...Label) string          { return string(v[0]) }
func Alternative(v Label) string { return string(v + other) }
func Extra(v Label, other string) string { return string(v) }
func TwoInputs(v Label) (string, string) { return string(v), string(v) }
func NamedResult(v Label) (out string)   { return string(v) }
func Concat(v Label) string              { return string(v) + "!" }
func Indexed(v Bytes) string             { return string(v[0]) }
func Integer(v int) string               { return string(v) }
func Slice(v Bytes) string               { return string(v) }
func Two() string                        { return string("a") }
func Twice(v Label) string               { return string(v); return string(v) }
`

func TestStringConversionRefusals(t *testing.T) {
	report, _ := analyzeSource(t, stringConversionRefusals)
	if report.IllTyped {
		t.Fatal(report.TypeErrors)
	}
	for _, r := range report.Results {
		if r.Kind == analysis.TargetFunction && r.Time.Supported() {
			t.Errorf("%s: expected unknown cost, got %s", r.Name, describeBound(r))
		}
		for _, assumption := range r.Time.Assumptions {
			if strings.Contains(assumption, "predeclared type string") {
				t.Errorf("unexpected conversion proof at line %d", r.Target.Range.Start.Line)
			}
		}
	}
}

func TestStringConversionShadow(t *testing.T) {
	src := decl("type string = []byte", "type Label string", "func Text(v Label) string {return string(v)}")
	report, _ := analyzeSource(t, src)
	if report.IllTyped || resultAt(t, report, src, "func Text").Time.Supported() {
		t.Fatalf("shadowed string:\n%s", dumpResults(report))
	}
}
