package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

const powerFile = `package demo

type Rank int
var other, product int

func Raise(base, exponent int) int {
	product := 1
	for exponent > 0 {
		if exponent&1 == 1 { product *= base }
		base *= base
		exponent >>= 1
	}
	return product
}
`

// powerReuse is the clause of the storage record's joint evidence naming the in-place
// reuse the square-and-multiply loop performs.
const powerReuse = "reuses the base, the exponent and the product in place"

func TestPowerScopes(t *testing.T) {
	for _, tc := range []struct{ src, exponent, symbol string }{
		{powerFile, "exponent", "N"},
		{strings.Replace(powerFile, "base, exponent", "base int, exponent", 1), "exponent", "N"},
		{strings.NewReplacer("base", "factor", "exponent", "count", "product", "acc").Replace(powerFile), "count", "N"},
		{strings.ReplaceAll(powerFile, "exponent", "N"), "N", "M"},
		{strings.Replace(powerFile, "exponent > 0", "0 < exponent", 1), "exponent", "N"},
		{strings.Replace(powerFile, "exponent > 0", "exponent >= 1", 1), "exponent", "N"},
		{strings.Replace(powerFile, "exponent > 0", "1 <= exponent", 1), "exponent", "N"},
		{strings.Replace(powerFile, "exponent&1 == 1", "exponent&1 != 0", 1), "exponent", "N"},
		{strings.Replace(powerFile, "exponent&1 == 1", "1 == exponent&1", 1), "exponent", "N"},
		{strings.Replace(powerFile, "exponent&1 == 1", "0 != exponent&1", 1), "exponent", "N"},
		{strings.NewReplacer("exponent&1 == 1", "exponent&1 != 0", "exponent >>= 1", "exponent = exponent >> 1").Replace(powerFile), "exponent", "N"},
		{strings.NewReplacer("exponent&1 == 1", "1 == exponent&1", "exponent >>= 1", "exponent = exponent >> 1").Replace(powerFile), "exponent", "N"},
		{strings.NewReplacer("exponent&1 == 1", "0 != exponent&1", "exponent >>= 1", "exponent = exponent >> 1").Replace(powerFile), "exponent", "N"},
	} {
		t.Run(tc.exponent, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			decl := resultAt(t, report, tc.src, "func Raise")
			loop := resultAt(t, report, tc.src, "for ")
			want := analysis.Dimension{Name: tc.exponent, Symbol: tc.symbol,
				Definition: tc.symbol + " = max(1, " + tc.exponent + ")"}
			for _, r := range []analysis.Result{decl, loop} {
				if report.IllTyped || describeBound(r) != "Θ(1 + log₂ "+tc.symbol+")/established" ||
					r.Time.Growth != analysis.GrowthLogarithmic || r.Time.Dimension != want ||
					len(r.Time.Assumptions) != 0 || len(r.Time.Evidence) == 0 {
					t.Fatalf("unexpected bound for %s:\n%s", r.Kind, dumpResults(report))
				}
			}
			if &decl.Time.Evidence[0] == &loop.Time.Evidence[0] ||
				len(decl.Time.Evidence) <= len(loop.Time.Evidence) {
				t.Error("the declaration must separately account for setup and return")
			}
			// The declaration's one expected fact is its storage record; every other
			// result in the file carries none, and the loop the proof covers states no
			// storage of its own.
			for _, r := range report.Results {
				bare := r
				bare.Space = nil
				if carriesAForeignFact(bare) || (r.Time.Growth == analysis.GrowthLogarithmic &&
					r.Target != decl.Target && r.Target != loop.Target) {
					t.Errorf("unexpected result:\n%s", dumpResults(report))
				}
				if r.Target != decl.Target && r.Space != nil {
					t.Errorf("the result at %v carries a storage record %+v the proof attaches to "+
						"the declaration alone", r.Target.Range.Start, *r.Space)
				}
			}
			requireLoopReuseSpace(t, "func Raise", decl.Space, powerReuse)
		})
	}
}

func TestPowerRefusals(t *testing.T) {
	for _, tc := range []struct{ name, old, replacement string }{
		{"width", "base, exponent int", "base int, exponent int64"},
		{"named type", "base, exponent int", "base int, exponent Rank"},
		{"method", "func Raise", "func (r Rank) Raise"},
		{"generic", "Raise(", "Raise[T any]("},
		{"named result", ") int {", ") (v int) {"},
		{"extra parameter", "exponent int)", "exponent, extra int)"},
		{"swapped", "base, exponent int", "exponent, base int"},
		{"initial value", "product := 1", "product := 0"},
		{"global", "product := 1", "product = 1"},
		{"pair", "product := 1", "product, extra := 1, 0; _ = extra"},
		{"loop init", "for exponent > 0", "for _ = base; exponent > 0;"},
		{"loop post", "for exponent > 0", "for ; exponent > 0; exponent++"},
		{"inclusive", "exponent > 0", "exponent >= 0"},
		{"threshold", "exponent > 0", "exponent > 1"},
		{"guard operand", "exponent > 0", "base > 0"},
		{"global guard", "exponent > 0", "other > 0"},
		{"zero inclusive", "exponent > 0", "0 <= exponent"},
		{"below one", "exponent > 0", "1 < exponent"},
		{"not zero", "exponent > 0", "exponent != 0"},
		{"parenthesized", "exponent > 0", "(exponent) > 0"},
		{"else", "*= base }", "*= base } else { product = 2 }"},
		{"shadow", "if exponent", "if product := 2; exponent"},
		{"parity test", "&1 == 1", "&1 != 1"},
		{"parity value", "&1 == 1", "&1 == 0"},
		{"mask operator", "&1 == 1", "|1 == 1"},
		{"mask literal", "&1 == 1", "&2 == 1"},
		{"mask operand", "exponent&1", "base&1"},
		{"parity even left", "exponent&1 == 1", "0 == exponent&1"},
		{"parity not one left", "exponent&1 == 1", "1 != exponent&1"},
		{"mask operand left", "exponent&1 == 1", "1 == base&1"},
		{"mask width left", "exponent&1 == 1", "1 == exponent&2"},
		{"update", "product *= base", "product += base"},
		{"destination", "product *= base", "exponent *= base"},
		{"operand", "product *= base", "product *= other"},
		{"extra branch work", "product *= base", "product *= base; product++"},
		{"square", "base *= base", "base += base"},
		{"square operand", "base *= base", "base *= exponent"},
		{"shift direction", "exponent >>= 1", "exponent <<= 1"},
		{"shift width", "exponent >>= 1", "exponent >>= 2"},
		{"shift destination", "exponent >>= 1", "base >>= 1"},
		{"shift width explicit", "exponent >>= 1", "exponent = exponent >> 2"},
		{"shift target explicit", "exponent >>= 1", "base = base >> 1"},
		{"shift source explicit", "exponent >>= 1", "exponent = base >> 1"},
		{"no shift", "exponent >>= 1", ""},
		{"extra loop work", "exponent >>= 1", "exponent >>= 1; product++"},
		{"step order", "base *= base\n\t\texponent >>= 1", "exponent >>= 1; base *= base"},
		{"extra statement", "return product", "_ = base; return product"},
		{"wrong result", "return product", "return base"},
		{"base collision", "base", "N"},
		{"product collision", "product", "N"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.ReplaceAll(powerFile, tc.old, tc.replacement)
			report, _ := analyzeSource(t, src)
			if src == powerFile || report.IllTyped {
				t.Fatalf("invalid negative fixture: %s\n%v", src, report.TypeErrors)
			}
			for _, anchor := range []string{"func ", "for "} {
				r := resultAt(t, report, src, anchor)
				if describeBound(r) != boundUnknown {
					t.Errorf("%s unexpectedly has a bound:\n%s", anchor, dumpResults(report))
				}
				if r.Space != nil {
					t.Errorf("%s: the refusal carries a storage record %+v\n%s",
						anchor, *r.Space, dumpResults(report))
				}
			}
		})
	}
}

func TestPowerRequiresResolvedParameters(t *testing.T) {
	for _, src := range []string{
		"package demo\nfunc Unnamed(int, int) int { product := 1; for product > 0 {}; return product }",
		strings.Replace(powerFile, "base, exponent int", "base, base int", 1),
	} {
		report, _ := analyzeSource(t, src)
		if report.IllTyped != strings.Contains(src, "base, base int") {
			t.Fatalf("unexpected type errors: %v", report.TypeErrors)
		}
		if r := resultAt(t, report, src, "func "); describeBound(r) != boundUnknown {
			t.Errorf("unexpected power proof:\n%s", dumpResults(report))
		}
	}
}
