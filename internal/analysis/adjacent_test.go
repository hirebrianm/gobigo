package analysis_test

import (
	"github.com/hirebrianm/gobigo/internal/analysis"
	"strings"
	"testing"
)

const adjacentSource = `package demo

func Order(data []int) {
	for pass := 0; pass < len(data); pass++ {
		for k := 0; k+1 < len(data)-pass; k++ {
			if data[k] > data[k+1] {
				data[k], data[k+1] = data[k+1], data[k]
			}
		}
	}
}
`

const adjacentCached = `package demo

func Order(data []int) []int {
	width := len(data)
	for pass := 0; pass < width; pass++ {
		for k := 0; k < width-pass-1; k++ {
			if data[k] < data[k+1] {
				data[k], data[k+1] = data[k+1], data[k]
			}
		}
	}
	return data
}
`

func TestAdjacentPasses(t *testing.T) {
	requireSortBounds(t, adjacentSource, "n", "adjacent")
	requireSortBounds(t, adjacentCached, "width", "adjacent")
}

// TestAdjacentOuterGuardSpelling covers the outer header's strict comparison in its
// two spellings, over the built-in length and over a saved size.
//
// Reasoning: `pass < len(data)` and `len(data) > pass` test the same strict upper
// bound, so both spellings keep the same triangular bound, dimension and evidence.
func TestAdjacentOuterGuardSpelling(t *testing.T) {
	for _, tc := range []struct{ source, before, after, symbol string }{
		{adjacentSource, "pass < len(data)", "len(data) > pass", "n"},
		{adjacentCached, "pass < width", "width > pass", "width"},
	} {
		src := strings.Replace(tc.source, tc.before, tc.after, 1)
		requireSortBounds(t, src, tc.symbol, "adjacent")
	}
}

func requireSortBounds(t *testing.T, src, symbol, kind string) {
	t.Helper()

	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("%s: source ill-typed", kind)
	}
	function := declarationOf(t, report, "Order")
	outer := findResult(t, report, src, analysis.TargetStatement, "for pass")
	if outer == nil {
		t.Fatalf("%s: no result for outer pass loop", kind)
	}
	inner := findResult(t, report, src, analysis.TargetStatement, "for k")
	if inner == nil {
		t.Fatalf("%s: no result for inner loop", kind)
	}
	for _, r := range []analysis.Result{function, *outer} {
		if !r.Time.ValidTriangularTime() {
			t.Fatalf("%s: invalid triangular time", kind)
		}
		if r.Time.Dimension.Name != "data" {
			t.Fatalf("%s: dimension name = %q, want data", kind, r.Time.Dimension.Name)
		}
		if r.Time.Dimension.Symbol != symbol {
			t.Fatalf("%s: dimension symbol = %q, want %q", kind, r.Time.Dimension.Symbol, symbol)
		}
		if evidence := strings.Join(r.Time.Evidence, " "); !strings.Contains(evidence, symbol+"·("+symbol+"-1)/2 "+kind+" comparisons") {
			t.Fatalf("%s: missing triangular evidence in %q", kind, evidence)
		}
		if r.Triangular != nil {
			t.Fatalf("%s: unexpected equality-pair Triangular metadata", kind)
		}
		if r.Optimization != nil {
			t.Fatalf("%s: unexpected Optimization metadata", kind)
		}
	}
	if inner.Time.Supported() {
		t.Errorf("%s: inner loop claims supported time", kind)
	}
	if inner.Triangular != nil {
		t.Errorf("%s: inner loop claims triangular metadata without separate evidence", kind)
	}
}

// Change one requirement at a time. In particular, a comparison and
// both halves of a parallel assignment must refer to the same neighbors.
func TestAdjacentRefusals(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{"data []int", "data []string"},
		{"data []int", "data [8]int"},
		{"data []int", "data, other []int"},
		{"Order(", "Order[T any]("},
		{"pass := 0", "pass := 1"},
		{"pass++", "pass--"},
		{"pass < len(data)", "pass <= len(data)"},
		{"pass < len(data)", "pass >= len(data)"},
		{"pass < len(data)", "len(data) < pass"},
		{"pass < len(data)", "pass > len(data)"},
		{"pass < len(data)", "pass < cap(data)"},
		{"k := 0", "k := 1"},
		{"k+1 <", "k+2 <"},
		{"k+1 <", "k <"},
		{"k+1 <", "k+1 <="},
		{"len(data)-pass", "len(data)-k"},
		{"len(data)-pass", "len(data)+pass"},
		{"len(data)-pass", "cap(data)-pass"},
		{"k++", "pass++"},
		{"k++", "k--"},
		{"if data", "if true {break};if data"},
		{"if data", "if k:=pass;data"},
		{"if data", "if println(k);data"},
		{"= data[k+1], data[k]\n\t\t\t}", "= data[k+1], data[k]\n\t\t\t} else {break}"},
		{"if data[k] > data[k+1] {", "if data[k] > data[k+1] { println(k);"},
		{"if data[k]", "if data[pass]"},
		{" > ", " == "},
		{" > data[k+1]", " > data[k+2]"},
		{"data[k], data[k+1] =", "data[pass], data[k+1] ="},
		{"data[k], data[k+1] =", "data[k], data[k+2] ="},
		{"= data[k+1], data[k]", "= data[pass], data[k]"},
		{"= data[k+1], data[k]", "= data[k+1], data[pass]"},
		{"= data[k+1], data[k]", "= data[k+1], data[k];return"},
		{"for k", "data=data[:0];for k"},
		{"for pass", "println(1);for pass"},
		{"width := len(data)", "width := cap(data)"},
		{"pass < width", "pass < len(data)"},
		{"k < width-pass-1", "k < width-pass-0"},
		{"k < width-pass-1", "k < width-pass+1"},
		{"k < width-pass-1", "k < len(data)-pass-1"},
		{"k < width-pass-1", "pass < width-pass-1"},
		{"return data", "return data[:]"},
		{"return data", "return append(data,1)"},
		{"return data", "println(1);return data"},
	} {
		t.Run(tc.after, func(t *testing.T) {
			src := adjacentSource
			if !strings.Contains(src, tc.before) {
				src = adjacentCached
			}
			requireUnknownSort(t, src, tc.before, tc.after)
		})
	}
}

func requireUnknownSort(t *testing.T, src, before, after string) {
	t.Helper()
	if strings.Count(src, before) != 1 {
		t.Fatalf("ambiguous fixture edit %q", before)
	}
	src = strings.Replace(src, before, after, 1)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type error: %v", report.TypeErrors)
	}
	fn := declarationOf(t, report, "Order")
	outer := findResult(t, report, src, analysis.TargetStatement, "for pass")
	if outer == nil || fn.Time.Supported() || outer.Time.Supported() {
		t.Fatalf("expected an unknown function and loop in %s", src)
	}
}
