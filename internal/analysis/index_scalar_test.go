package analysis_test

import "testing"

func TestScalarIndexClassification(t *testing.T) {
	tests := []struct{ name, src, function, anchor, want string }{
		{"named slice comparison", decl("type Ints []int",
			"func (a Ints) Less(i, j int) bool { return a[i] < a[j] }"),
			"Less", "return a[i]", establishedBound},
		{"named slice exchange", decl("type Floats []float64",
			"func (a Floats) Swap(i, j int) { a[i], a[j] = a[j], a[i] }"),
			"Swap", "a[i], a[j] =", establishedBound},
		{"array alias", decl("type Block = [4]int",
			"func Cell(m Block, i int) int { return m[i] }"),
			"Cell", "return m[i]", establishedBound},
		{"named array", decl("type Block [4]int",
			"func Cell(m Block, i int) int { return m[i] }"),
			"Cell", "return m[i]", establishedBound},
		{"length assumption", decl("type Ints []int",
			"func Last(a Ints) int { return a[len(a)-1] }"),
			"Last", "return a[len(a)-1]", conditionalBound},
		{"map index", decl("type Dict map[int]int",
			"func Get(m Dict, k int) int { return m[k] }"),
			"Get", "return m[k]", boundUnknown},
		{"callback index", decl("type Ints []int",
			"func At(s Ints, f func() int) int { return s[f()] }"),
			"At", "return s[f()]", boundUnknown},
		{"whole row", decl("type Grid [][4]int",
			"func Row(g Grid, r int) [4]int { return g[r] }"),
			"Row", "return g[r]", boundUnknown},
		{"pointer to named array", decl("type Table [256]bool",
			"func (p *Table) At(c byte) bool { return p[c] }"),
			"At", "return p[c]", establishedBound},
		{"pointer to array parameter", decl("type Block [4]int",
			"func Cell(p *Block, i int) int { return p[i] }"),
			"Cell", "return p[i]", establishedBound},
		{"pointer to aliased array", decl("type Block = [4]int",
			"func Cell(p *Block, i int) int { return p[i] }"),
			"Cell", "return p[i]", establishedBound},
		{"named pointer to array", decl("type Cells *[4]int",
			"func Cell(p Cells, i int) int { return p[i] }"),
			"Cell", "return p[i]", establishedBound},
		{"explicit dereference equivalence", decl("type Table [256]bool",
			"func (p *Table) At(c byte) bool { return (*p)[c] }"),
			"At", "return (*p)[c]", establishedBound},
		{"pointer array store", decl("type Table [256]bool",
			"func (p *Table) Set(c byte, v bool) { p[c] = v }"),
			"Set", "p[c] = v", establishedBound},
		{"pointer length assumption", decl("type Table [256]bool",
			"func At(p *Table, s []bool) bool { return p[len(s)-1] }"),
			"At", "return p[len(s)-1]", conditionalBound},
		{"pointer callback base", decl("type Table [256]bool",
			"func At(f func() *Table) bool { return f()[0] }"),
			"At", "return f()[0]", boundUnknown},
		{"pointer callback index", decl("type Table [256]bool",
			"func At(p *Table, f func() int) bool { return p[f()] }"),
			"At", "return p[f()]", boundUnknown},
		{"pointer aggregate element", decl("type Grid [4][4]int",
			"func Row(p *Grid, r int) [4]int { return p[r] }"),
			"Row", "return p[r]", boundUnknown},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			if got := describeBound(declarationOf(t, report, tc.function)); got != tc.want {
				t.Errorf("function = %s, want %s", got, tc.want)
			}
			if got := describeBound(resultAt(t, report, tc.src, tc.anchor)); got != tc.want {
				t.Errorf("statement = %s, want %s", got, tc.want)
			}
		})
	}
}
