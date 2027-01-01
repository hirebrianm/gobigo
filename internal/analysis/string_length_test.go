package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func TestStringLengthRead(t *testing.T) {
	const types = "type Text string\ntype Alias = string\ntype Box struct{ field Text }"
	for _, operand := range []string{"s", "((s))", "named", "alias", "b.field", "(b).field"} {
		t.Run(operand, func(t *testing.T) {
			expr := "len(" + operand + ")"
			src := decl(types, "func Size(s string,named Text,alias Alias,b *Box) int { size := "+expr+"; return size }")
			report, _ := analyzeSource(t, src)
			read := wantResult(t, report, src, analysis.TargetExpression, expr)
			if report.IllTyped || !strings.Contains(strings.Join(read.Time.Evidence, " "), "byte length") {
				t.Fatalf("expected a byte length read:\n%s", dumpResults(report))
			}
			for _, r := range []analysis.Result{read, resultAt(t, report, src, "size :="), resultAt(t, report, src, "func Size")} {
				if describeBound(r) != conditionalBound || !slices.Equal(r.Time.Assumptions, []string{lenNamedAssumption}) || carriesAForeignFact(r) {
					t.Errorf("unexpected %s result:\n%s", r.Kind, dumpResults(report))
				}
			}
		})
	}
}

func TestStringLengthRefusals(t *testing.T) {
	const setup = "const word = \"hi\"\ntype Word string\nfunc get() string\nfunc load() struct{ Text string }"
	for _, operand := range []string{`"alpha"`, "word", "s+s", "s[:]", "string(r)", "Word(s)", "load().Text", "xs[0]", "*p", "get()", "v"} {
		t.Run(operand, func(t *testing.T) {
			expr := "len(" + operand + ")"
			src := decl(setup, "func Size[T ~string](s string,r rune,xs []string,p *string,v T) int { return "+expr+" }")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			read := wantResult(t, report, src, analysis.TargetExpression, expr)
			if len(read.Time.Assumptions) != 0 {
				t.Error(dumpResults(report))
			}
			want := "the string length rule requires a variable or field"
			if operand == "v" {
				want = "is not a slice"
			}
			wantUnknown(t, read, want)
		})
	}
	for _, tc := range []struct{ expression, reason string }{
		{"len(s, s)", "wrong number of arguments"},
		{"len(s...)", "ellipsis"},
		{"cap(s)", "is not a slice"},
	} {
		src := decl("func Size(s string) int {return " + tc.expression + "}")
		report, _ := analyzeSource(t, src)
		wantUnknown(t, wantResult(t, report, src, analysis.TargetExpression, tc.expression), tc.reason)
	}
}

func TestStringLengthScope(t *testing.T) {
	const size = "func Size(s string) int {return len(s)}"
	src := decl(size, "func len(s string) int {return 0}")
	report, _ := analyzeSource(t, src)
	wantUnknown(t, wantResult(t, report, src, analysis.TargetExpression, "len(s)"), "shadowed here")

	src = decl(size, "func Caller(s string) int {return Size(s)}",
		"func Scan(s string) int {total:=0; for i:=range s {total+=int(s[i])};return total}")
	report, _ = analyzeSource(t, src)
	// Caller is a call of a wrapper whose own bound rests on the named-length shadow
	// premise, so the call states that bound conditionally and carries the same
	// assumption. It never states an established one, and it states nothing about the
	// scan beside it.
	caller := resultAt(t, report, src, "func Caller")
	if describeBound(caller) != conditionalBound ||
		!slices.Equal(caller.Time.Assumptions, []string{lenNamedAssumption}) || carriesAForeignFact(caller) {
		t.Error(dumpResults(report))
	}
	scan := resultAt(t, report, src, "func Scan")
	if scan.Time.Supported() || len(scan.Time.Assumptions) != 0 || carriesAForeignFact(scan) {
		t.Error(dumpResults(report))
	}
}

func TestStringLengthMixedReads(t *testing.T) {
	for _, tc := range []struct {
		expr      string
		file, pkg []string
	}{
		{"len(s)+len(b)", []string{lenNamedAssumption}, []string{packageLength}},
		{"len(b)+len(s)", []string{lenNamedAssumption}, []string{packageLength}},
		{"len(b)+len(s)+len(b)", []string{lenNamedAssumption}, []string{packageLength}},
		{"len(s)+cap(b)", []string{lenNamedAssumption, capAssumption}, []string{packageLength, packageCapacity}},
		{"cap(b)+len(b)+len(s)", []string{capAssumption, lenNamedAssumption}, []string{packageCapacity, packageLength}},
		{"len(s)+len(b)+cap(b)", []string{lenNamedAssumption, capAssumption}, []string{packageLength, packageCapacity}},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			src := decl("func Size(s string,b []byte) int { n:=" + tc.expr + ";return n }")
			file, _ := analyzeSource(t, src)
			check := func(report analysis.Report, want []string) {
				for _, r := range []analysis.Result{resultAt(t, report, src, "func Size"), resultAt(t, report, src, "n:="), wantResult(t, report, src, analysis.TargetExpression, tc.expr)} {
					if describeBound(r) != conditionalBound || !slices.Equal(r.Time.Assumptions, want) {
						t.Errorf("unexpected %s bound %s, assumptions %q, want %q", r.Kind, describeBound(r), r.Time.Assumptions, want)
					}
				}
			}
			check(file, tc.file)
			check(withSibling(t, src), tc.pkg)
		})
	}
}
