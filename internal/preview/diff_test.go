package preview

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func TestSplitLines(t *testing.T) {
	cases := []struct {
		name string
		data string
		want []string
	}{
		{"empty", "", nil},
		{"one terminated line", "a\n", []string{"a\n"}},
		{"unterminated tail", "a\nb", []string{"a\n", "b"}},
		{"blank lines", "\n\n", []string{"\n", "\n"}},
		{"trailing blank", "a\n\n", []string{"a\n", "\n"}},
		{"crlf", "a\r\nb\r\n", []string{"a\r\n", "b\r\n"}},
		{"mixed", "a\r\nb\nc", []string{"a\r\n", "b\n", "c"}},
	}
	for _, tc := range cases {
		got := splitLines([]byte(tc.data))
		if len(got) != len(tc.want) {
			t.Fatalf("%s: %d lines, want %d", tc.name, len(got), len(tc.want))
		}
		for i := range got {
			if string(got[i]) != tc.want[i] {
				t.Errorf("%s: line %d = %q, want %q", tc.name, i, got[i], tc.want[i])
			}
		}
	}
}

// TestSplitLinesHasNoLengthLimit checks that a line far beyond any scanner buffer
// is still one line.
func TestSplitLinesHasNoLengthLimit(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	data := append([]byte("first\n"), append([]byte(long), '\n')...)
	lines := splitLines(data)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	if len(lines[1]) != len(long)+1 {
		t.Errorf("long line is %d bytes, want %d", len(lines[1]), len(long)+1)
	}
	patch := Unified("a.txt", []byte("first\n"), data)
	if got := mustApply(t, patch, []byte("first\n"), false); !bytes.Equal(got, data) {
		t.Error("a very long line did not round trip")
	}
}

func TestCommonEnds(t *testing.T) {
	a := [][]byte{[]byte("x\n"), []byte("y\n"), []byte("z\n")}
	extended := [][]byte{[]byte("w\n"), []byte("x\n"), []byte("y\n"), []byte("z\n")}
	if got := commonPrefix(a, extended); got != 0 {
		t.Errorf("commonPrefix = %d, want 0", got)
	}
	if got := commonSuffix(a, extended); got != 3 {
		t.Errorf("commonSuffix = %d, want 3", got)
	}
	if got := commonPrefix(a, a[:1]); got != 1 {
		t.Errorf("commonPrefix of a prefix = %d, want 1", got)
	}
	if got := commonSuffix(a, a); got != 3 {
		t.Errorf("commonSuffix of equal inputs = %d, want 3", got)
	}
	if got := commonSuffix(nil, a); got != 0 {
		t.Errorf("commonSuffix with nil = %d, want 0", got)
	}
}

// TestIncreasing checks the patience rule that picks anchors which never cross:
// the longest strictly increasing run of core offsets, in candidate order.
func TestIncreasing(t *testing.T) {
	cases := []struct {
		name  string
		input []match
		want  []int
	}{
		{"empty", nil, nil},
		{"single", []match{{a: 3, b: 1}}, []int{3}},
		{"already increasing", []match{{a: 1, b: 0}, {a: 2, b: 1}, {a: 3, b: 2}}, []int{1, 2, 3}},
		{"reversed", []match{{a: 3, b: 0}, {a: 2, b: 1}, {a: 1, b: 2}}, []int{1}},
		{"one out of place", []match{{a: 1, b: 0}, {a: 2, b: 1}, {a: 5, b: 2}, {a: 3, b: 3}, {a: 6, b: 4}}, []int{1, 2, 3, 6}},
		{"duplicates", []match{{a: 2, b: 0}, {a: 2, b: 1}, {a: 4, b: 2}}, []int{2, 4}},
	}
	for _, tc := range cases {
		got := increasing(tc.input)
		if len(got) != len(tc.want) {
			t.Fatalf("%s: %d anchors, want %d", tc.name, len(got), len(tc.want))
		}
		for i := range got {
			if got[i].a != tc.want[i] {
				t.Errorf("%s: anchor %d has offset %d, want %d", tc.name, i, got[i].a, tc.want[i])
			}
		}
		for i := 1; i < len(got); i++ {
			if got[i].a <= got[i-1].a || got[i].b <= got[i-1].b {
				t.Errorf("%s: anchors %v are not strictly increasing", tc.name, got)
			}
		}
	}
}

// TestUniqueRunsIgnoresRepeatedLines checks that a line occurring more than once
// on either side is never an anchor, at any width.
func TestUniqueRunsIgnoresRepeatedLines(t *testing.T) {
	core := [][]byte{[]byte("a\n"), []byte("b\n"), []byte("a\n"), []byte("c\n")}
	other := [][]byte{[]byte("a\n"), []byte("b\n"), []byte("a\n"), []byte("d\n")}

	// "a" occurs twice on each side, so it is never an anchor; "b" occurs once.
	got := uniqueRuns(core, other, 1)
	if len(got) != 1 || got[0].a != 1 || got[0].b != 1 {
		t.Errorf("width 1 found %v, want one anchor at 1,1", got)
	}
	// The run "a b a" occurs once on each side, so at width 3 it is an anchor.
	got = uniqueRuns(core, other, 3)
	if len(got) != 1 || got[0].a != 0 || got[0].b != 0 {
		t.Errorf("width 3 found %v, want one anchor at 0,0", got)
	}
	if got := uniqueRuns(core, other, len(core)+1); len(got) != 0 {
		t.Errorf("a width wider than the input found %v", got)
	}
}

// TestUniqueRunsIgnoresRunsRepeatedOnEitherSide checks the promise on both
// sides: a run the other side holds twice cannot anchor a match, even when the
// first side holds it once. Here every line of the core is unique, but each of
// them is repeated on the other side, so nothing may be offered.
func TestUniqueRunsIgnoresRunsRepeatedOnEitherSide(t *testing.T) {
	core := textLines("a\nb\nc\nd\ne\n")
	other := textLines("a\nb\nc\nd\na\nb\nc\nd\n")

	for _, width := range []int{1, 2, 3, 4} {
		if got := uniqueRuns(core, other, width); len(got) != 0 {
			t.Errorf("width %d found anchors %v, want none", width, got)
		}
	}

	// Replacing the repetition with a line the core does not hold leaves the four
	// lines both sides hold once, so those become anchors and the refusal above
	// was about repetition rather than about these shapes.
	other = textLines("a\nb\nc\nd\nz\n")
	got := uniqueRuns(core, other, 1)
	if len(got) != 4 {
		t.Errorf("width 1 found %v, want one anchor for each of a to d", got)
	}
}

// textLines splits a patch-shaped string into lines carrying their terminators,
// for the cases that read more naturally written that way.
func textLines(data string) [][]byte {
	return splitLines([]byte(data))
}

// TestAnchoredSkipsOverlappingMatches checks the guard that drops an anchor whose
// lines would overlap the match before it. Two nearly identical files offer
// several overlapping runs, so the first match absorbs the rest.
func TestAnchoredSkipsOverlappingMatches(t *testing.T) {
	core := make([][]byte, 0, 13)
	other := make([][]byte, 0, 13)
	for i := 0; i < 12; i++ {
		core = append(core, []byte("line "+strconv.Itoa(i)+"\n"))
		other = append(other, []byte("line "+strconv.Itoa(i)+"\n"))
	}
	core = append(core, []byte("old\n"))
	other = append(other, []byte("new\n"))

	if matches := uniqueRuns(core, other, initialAnchorWidth); len(matches) < 2 {
		t.Fatalf("the input offers %d anchors of width %d, want at least 2 so the guard is exercised",
			len(matches), initialAnchorWidth)
	}

	d := differ{cells: maxMatchCells}
	script := d.script(core, other, 0, initialAnchorWidth)
	if got := applyScript(script, core, other); !equalLines(got, other) {
		t.Errorf("overlapping anchors produced %q, want %q", got, other)
	}

	// A single-line anchor halves to zero, so the next level keeps a width of one
	// rather than offering degenerate empty runs.
	if got := d.anchored(nil, nil, core, other, nil, 1, 0); !equalLines(applyScript(got, core, other), other) {
		t.Errorf("a width one anchor produced %q, want %q", got, other)
	}
}

// TestTableMatchesExactly checks the exact layer on a small core.
func TestTableMatchesExactly(t *testing.T) {
	core := [][]byte{[]byte("a\n"), []byte("b\n"), []byte("c\n")}
	other := [][]byte{[]byte("a\n"), []byte("x\n"), []byte("c\n")}

	script := table(core, other)
	want := []edit{editKeep, editDelete, editInsert, editKeep}
	if len(script) != len(want) {
		t.Fatalf("script %v has %d steps, want %d", script, len(script), len(want))
	}
	for i := range want {
		if script[i] != want[i] {
			t.Fatalf("script %v, want %v", script, want)
		}
	}
}

// TestGreedyProducesAValidScript checks the last-resort layer: it may pair a line
// with an earlier copy of itself, but the script it returns still transforms one
// side into the other.
func TestGreedyProducesAValidScript(t *testing.T) {
	core := [][]byte{[]byte("}\n"), []byte("\n"), []byte("}\n"), []byte("x\n")}
	other := [][]byte{[]byte("}\n"), []byte("}\n"), []byte("y\n")}

	script := greedy(core, other)
	if got := applyScript(script, core, other); !equalLines(got, other) {
		t.Errorf("greedy script produced %q, want %q", got, other)
	}
}

// TestBudgetExhaustedFallsBackToGreedy checks that a diff whose table budget is
// spent still produces a valid script.
func TestBudgetExhaustedFallsBackToGreedy(t *testing.T) {
	before := [][]byte{[]byte("a\n"), []byte("b\n"), []byte("c\n")}
	after := [][]byte{[]byte("a\n"), []byte("z\n"), []byte("c\n")}

	spent := differ{cells: 0}
	script := spent.script(before, after, 0, initialAnchorWidth)
	if got := applyScript(script, before, after); !equalLines(got, after) {
		t.Errorf("exhausted budget produced %q, want %q", got, after)
	}

	fresh := differ{cells: maxMatchCells}
	script = fresh.script(before, after, 0, initialAnchorWidth)
	if got := applyScript(script, before, after); !equalLines(got, after) {
		t.Errorf("unused budget produced %q, want %q", got, after)
	}
}

// TestAnchorDepthIsBounded checks that recursion stops at the cap and the gap is
// matched by the last-resort layer instead.
func TestAnchorDepthIsBounded(t *testing.T) {
	before := [][]byte{[]byte("a\n"), []byte("b\n"), []byte("c\n"), []byte("d\n")}
	after := [][]byte{[]byte("a\n"), []byte("z\n"), []byte("c\n"), []byte("d\n")}

	d := differ{cells: maxMatchCells}
	script := d.script(before, after, maxAnchorDepth, initialAnchorWidth)
	if got := applyScript(script, before, after); !equalLines(got, after) {
		t.Errorf("script at the depth cap produced %q, want %q", got, after)
	}
}

// TestOrderChangesPutsDeletionsFirst checks the convention inside a change run.
func TestOrderChangesPutsDeletionsFirst(t *testing.T) {
	script := []edit{editKeep, editInsert, editDelete, editInsert, editDelete, editKeep}
	got := orderChanges(script)
	want := []edit{editKeep, editDelete, editDelete, editInsert, editInsert, editKeep}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestStartLine(t *testing.T) {
	if got := startLine(0, 0); got != 0 {
		t.Errorf("startLine(0, 0) = %d, want 0", got)
	}
	if got := startLine(5, 0); got != 5 {
		t.Errorf("startLine(5, 0) = %d, want 5", got)
	}
	if got := startLine(5, 3); got != 6 {
		t.Errorf("startLine(5, 3) = %d, want 6", got)
	}
}

func TestAppendCount(t *testing.T) {
	cases := []struct {
		start, count int
		want         string
	}{
		{1, 1, "1"},
		{1, 2, "1,2"},
		{0, 0, "0,0"},
		{120, 400, "120,400"},
	}
	for _, tc := range cases {
		if got := string(appendCount(nil, tc.start, tc.count)); got != tc.want {
			t.Errorf("appendCount(%d, %d) = %q, want %q", tc.start, tc.count, got, tc.want)
		}
	}
}

func TestNeedsQuoting(t *testing.T) {
	plain := []string{"a.go", "a b/c.go", "内部/文件.go", "a-b_c.go", "a..b", "./x/y.go"}
	for _, path := range plain {
		if needsQuoting(path) {
			t.Errorf("%q should be written as it is", path)
		}
	}
	quoted := []string{"a\tb", "a\nb", "a\rb", "a\x00b", "a\x1fb", "a\x7fb", `a"b`, `a\b`}
	for _, path := range quoted {
		if !needsQuoting(path) {
			t.Errorf("%q should be quoted", path)
		}
	}
}

func TestAppendHeader(t *testing.T) {
	cases := []struct{ marker, prefix, path, want string }{
		{"--- ", "a/", "demo.go", "--- a/demo.go\n"},
		{"+++ ", "b/", "demo.go", "+++ b/demo.go\n"},
		{"--- ", "a/", "a\tb.go", "--- \"a/a\\tb.go\"\n"},
		{"+++ ", "b/", "a\nb.go", "+++ \"b/a\\nb.go\"\n"},
		{"--- ", "a/", "a\x00b.go", "--- \"a/a\\000b.go\"\n"},
		{"--- ", "a/", "a\x7fb.go", "--- \"a/a\\177b.go\"\n"},
		{"--- ", "a/", `a"\b.go`, `--- "a/a\"\\b.go"` + "\n"},
		// An empty path holds nothing that needs escaping, so the header is just
		// the marker and the prefix.
		{"--- ", "a/", "", "--- a/\n"},
	}
	for _, tc := range cases {
		got := string(appendHeader(nil, tc.marker, tc.prefix, tc.path))
		if got != tc.want {
			t.Errorf("appendHeader(%q, %q, %q) = %q, want %q", tc.marker, tc.prefix, tc.path, got, tc.want)
		}
	}
}

// TestAnchoredUsesAnchorsAtTheStart checks the other side of that guard: the
// offsets it compares against are already the first unconsumed lines, so an
// anchor that begins inside the first width lines is legal and must be used. The
// table budget is spent in these cases, so an anchor that is refused leaves its
// gap to the greedy last resort and the match gets longer.
func TestAnchoredUsesAnchorsAtTheStart(t *testing.T) {
	cases := []struct {
		name        string
		core, other string
		width       int
		matches     []match
		want        []edit
	}{
		{
			// The run "x y" occurs once on both sides, at offset 1 on each, so
			// using it replaces one line and appends one rather than rewriting
			// the run.
			name:    "anchor inside the first width lines",
			core:    "x\nx\ny\n",
			other:   "y\nx\ny\nz\n",
			width:   2,
			matches: []match{{a: 1, b: 1}},
			want:    []edit{editInsert, editDelete, editKeep, editKeep, editInsert},
		},
		{
			// The anchor is the first run of the other side; what follows it is
			// matched on its own.
			name:    "anchor at the very start of the other side",
			core:    "a\nb\nc\nd\ne\n",
			other:   "b\nc\nf\n",
			width:   2,
			matches: []match{{a: 1, b: 0}},
			want:    []edit{editDelete, editKeep, editKeep, editInsert, editDelete, editDelete},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			core, other := textLines(tc.core), textLines(tc.other)
			got := uniqueRuns(core, other, tc.width)
			if len(got) != len(tc.matches) {
				t.Fatalf("width %d found %v, want %v", tc.width, got, tc.matches)
			}
			for i := range tc.matches {
				if got[i] != tc.matches[i] {
					t.Fatalf("width %d found %v, want %v", tc.width, got, tc.matches)
				}
			}

			d := differ{cells: 0}
			script := d.script(core, other, 0, tc.width)
			if len(script) != len(tc.want) {
				t.Fatalf("script %v has %d steps, want %d", script, len(script), len(tc.want))
			}
			for i := range tc.want {
				if script[i] != tc.want[i] {
					t.Fatalf("script %v, want %v", script, tc.want)
				}
			}
			if got := applyScript(script, core, other); !equalLines(got, other) {
				t.Errorf("the anchored script produced %q, want %q", got, other)
			}
		})
	}
}

// TestTableCellsAreBudgetedBeforeMultiplying checks the guard in front of the
// table sizes: 65,536 lines against 65,536 lines is 2^32 entries, which wraps to
// zero in a 32-bit int and would hand the table past both caps. The count is
// reported as oversized on every platform, and the boundary row and column are
// included, so the caps describe the memory a table really takes.
func TestTableCellsAreBudgetedBeforeMultiplying(t *testing.T) {
	if got := tableCells(65536, 65536); got <= maxTableCells {
		t.Errorf("tableCells(65536, 65536) = %d, which a cap would accept", got)
	}
	if got := tableCells(1<<24, 1<<24); got <= maxMatchCells || got <= tableCells(65536, 65536) {
		t.Errorf("tableCells(1<<24, 1<<24) = %d, which is not larger than the 65,536 case", got)
	}
	if got := tableCells(1, 2); got != 6 {
		t.Errorf("tableCells(1, 2) = %d, want 6 entries for a 2 by 3 table", got)
	}
	if got := tableCells(0, 3); got != 4 {
		t.Errorf("tableCells(0, 3) = %d, want 4 entries for a 1 by 4 table", got)
	}
}

// TestOversizedCoresStayWithinBudget checks the reported case end to end: two
// large files that share nothing are matched by the bounded layers rather than
// by a table, and the patch still transforms one into the other.
func TestOversizedCoresStayWithinBudget(t *testing.T) {
	const lines = 65536
	before := repeatLines("a\n", lines)
	after := repeatLines("b\n", lines)

	patch := Unified("a.txt", before, after)
	if len(patch) == 0 {
		t.Fatal("two entirely different files produced no patch")
	}
	if got := mustApply(t, patch, before, false); !bytes.Equal(got, after) {
		t.Error("forward application mismatch on the oversized core")
	}
}

// applyScript rebuilds the target from a script. It returns nil when the script
// does not consume both inputs exactly, so a malformed script cannot pass.
func applyScript(script []edit, before, after [][]byte) [][]byte {
	var out [][]byte
	i, j := 0, 0
	for _, e := range script {
		switch e {
		case editKeep:
			out = append(out, before[i])
			i, j = i+1, j+1
		case editDelete:
			i++
		case editInsert:
			out = append(out, after[j])
			j++
		}
	}
	if i != len(before) || j != len(after) {
		return nil
	}
	return out
}

func equalLines(a, b [][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}
