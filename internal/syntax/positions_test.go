package syntax_test

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// expectRange asserts a node's exact half-open byte range, so a wrong offset
// fails the test instead of merely looking plausible.
func expectRange(t *testing.T, fx fixture, label string, n *syntax.Node, start, end int) {
	t.Helper()
	if !n.Range.Valid() {
		t.Errorf("%s: range is invalid, want [%d,%d)", label, start, end)
		return
	}
	if n.Range.Start.Offset != start || n.Range.End.Offset != end {
		t.Errorf("%s: range = [%d,%d), want [%d,%d) (%q)",
			label, n.Range.Start.Offset, n.Range.End.Offset, start, end, text(fx, n))
	}
}

// expectStart asserts a node's exact physical start position.
func expectStart(t *testing.T, fx fixture, label string, n *syntax.Node, offset, line, column int) {
	t.Helper()
	got := n.Range.Start
	if got.Offset != offset || got.Line != line || got.Column != column {
		t.Errorf("%s: start = offset %d line %d column %d, want offset %d line %d column %d (%q)",
			label, got.Offset, got.Line, got.Column, offset, line, column, text(fx, n))
	}
}

// atLineStart reports whether a node begins its physical line apart from
// indentation. It distinguishes a construct that owns its line from one
// embedded inside other syntax.
func atLineStart(fx fixture, n *syntax.Node) bool {
	if !n.Range.Valid() {
		return false
	}
	off := n.Range.Start.Offset
	for off > 0 && (fx.data[off-1] == ' ' || fx.data[off-1] == '\t') {
		off--
	}
	return off == 0 || fx.data[off-1] == '\n'
}

// TestPositionsExactOffsetsAndLines verifies physical positions against
// hand-computed offsets for a representative file, covering the line and
// column of each construct rather than only checking that a range is valid.
//
// The fixture is:
//
//	0  package demo\n
//	13 (blank line)
//	14 func F() {\n
//	25 \tx := 1\n
//	33 }\n
func TestPositionsExactOffsetsAndLines(t *testing.T) {
	fx := discoverSource(t, "package demo\n\nfunc F() {\n\tx := 1\n}\n")
	requireComplete(t, fx)

	if len(fx.data) != 35 {
		t.Fatalf("fixture is %d bytes, want 35; the offsets below assume this layout", len(fx.data))
	}

	expectStart(t, fx, "file", nodeFor(fx, fx.file.Nodes[0].Node), 0, 1, 1)
	expectRange(t, fx, "file", fx.file.Nodes[0], 0, 34)

	expectRange(t, fx, "package name", at[*ast.Ident](t, fx, "demo"), 8, 12)
	expectStart(t, fx, "package name", at[*ast.Ident](t, fx, "demo"), 8, 1, 9)

	decl := at[*ast.FuncDecl](t, fx, "func F() {\n\tx := 1\n}")
	expectRange(t, fx, "func decl", decl, 14, 34)
	expectStart(t, fx, "func decl", decl, 14, 3, 1)

	expectRange(t, fx, "func name", at[*ast.Ident](t, fx, "F"), 19, 20)
	expectStart(t, fx, "func name", at[*ast.Ident](t, fx, "F"), 19, 3, 6)

	params := at[*ast.FieldList](t, fx, "()")
	expectRange(t, fx, "parameter list", params, 20, 22)
	expectStart(t, fx, "parameter list", params, 20, 3, 7)

	expectRange(t, fx, "signature", at[*ast.FuncType](t, fx, "func F()"), 14, 22)

	body := at[*ast.BlockStmt](t, fx, "{\n\tx := 1\n}")
	expectRange(t, fx, "body", body, 23, 34)
	expectStart(t, fx, "body", body, 23, 3, 10)

	assign := at[*ast.AssignStmt](t, fx, "x := 1")
	expectRange(t, fx, "assignment", assign, 26, 32)
	expectStart(t, fx, "assignment", assign, 26, 4, 2)

	expectRange(t, fx, "assigned name", at[*ast.Ident](t, fx, "x"), 26, 27)
	expectStart(t, fx, "assigned name", at[*ast.Ident](t, fx, "x"), 26, 4, 2)

	expectRange(t, fx, "literal", at[*ast.BasicLit](t, fx, "1"), 31, 32)
	expectStart(t, fx, "literal", at[*ast.BasicLit](t, fx, "1"), 31, 4, 7)
}

// TestPositionsTabCountsAsOneColumn verifies that a tab advances the column by
// one byte, matching go/token, rather than expanding to a tab stop.
func TestPositionsTabCountsAsOneColumn(t *testing.T) {
	fx := discoverSource(t, "package demo\n\nfunc F() {\n\t\treturn 1\n}\n")
	requireComplete(t, fx)

	// Two tabs at the start of line 4 put "return" at byte 27 and column 3.
	stmt := at[*ast.ReturnStmt](t, fx, "return 1")
	expectStart(t, fx, "return", stmt, 27, 4, 3)
	expectRange(t, fx, "return", stmt, 27, 35)
}

// TestPositionsLineEndings verifies that ranges and columns survive LF, CRLF,
// and mixed line endings, and that the snapshot bytes are reported exactly.
func TestPositionsLineEndings(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		declText string
		bodyText string
		retText  string
	}{
		{
			name:     "LF",
			src:      "package demo\n\nfunc F() int {\n\treturn 1\n}\n",
			declText: "func F() int {\n\treturn 1\n}",
			bodyText: "{\n\treturn 1\n}",
			retText:  "return 1",
		},
		{
			name:     "CRLF",
			src:      "package demo\r\n\r\nfunc F() int {\r\n\treturn 1\r\n}\r\n",
			declText: "func F() int {\r\n\treturn 1\r\n}",
			bodyText: "{\r\n\treturn 1\r\n}",
			retText:  "return 1",
		},
		{
			name:     "mixed",
			src:      "package demo\r\n\nfunc F() int {\r\n\treturn 1\n}\r\n",
			declText: "func F() int {\r\n\treturn 1\n}",
			bodyText: "{\r\n\treturn 1\n}",
			retText:  "return 1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fx := discoverSource(t, tt.src)
			requireComplete(t, fx)

			if string(fx.data) != tt.src {
				t.Fatalf("snapshot bytes = %q, want %q", fx.data, tt.src)
			}
			decl := at[*ast.FuncDecl](t, fx, tt.declText)
			expectStart(t, fx, "func decl", decl, strings.Index(tt.src, "func F"), 3, 1)

			// The body and its statement keep their own line endings inside
			// the range the syntax tree reports for them.
			body := at[*ast.BlockStmt](t, fx, tt.bodyText)
			if body.Range.End.Offset > len(fx.data) {
				t.Errorf("body end offset %d exceeds the %d-byte snapshot",
					body.Range.End.Offset, len(fx.data))
			}
			at[*ast.ReturnStmt](t, fx, tt.retText)

			for _, n := range fx.file.Nodes {
				if n.Range.Valid() && n.Range.End.Line < n.Range.Start.Line {
					t.Errorf("%T end line %d precedes start line %d",
						n.Node, n.Range.End.Line, n.Range.Start.Line)
				}
			}
		})
	}
}

// TestPositionsUnicodeByteOffsets verifies that offsets are UTF-8 byte offsets
// and not counts of characters. The fixture is chosen so the two disagree.
func TestPositionsUnicodeByteOffsets(t *testing.T) {
	src := "package démö\n\nfunc F() {\n\tx := 1\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	decl := at[*ast.FuncDecl](t, fx, "func F() {\n\tx := 1\n}")
	// "package démö\n\n" is 14 characters but 16 bytes: é and ö each take two.
	if chars := len([]rune("package démö\n\n")); chars != 14 {
		t.Fatalf("fixture sanity: %d characters, want 14", chars)
	}
	if chars := len([]rune("package démö\n\n")); chars == decl.Range.Start.Offset {
		t.Errorf("the byte offset %d equals the character count; the fixture must tell them apart",
			decl.Range.Start.Offset)
	}
	expectStart(t, fx, "func decl", decl, 16, 3, 1)

	if got := text(fx, decl); got != "func F() {\n\tx := 1\n}" {
		t.Errorf("func decl text = %q, want the bytes after the offset", got)
	}
}

// TestPositionsUnicodeIdentifierColumns verifies that a column is a byte
// count, so a multi-byte identifier earlier on the line shifts it.
func TestPositionsUnicodeIdentifierColumns(t *testing.T) {
	src := "package demo\n\nvar 日本語 = 1\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	name := at[*ast.Ident](t, fx, "日本語")
	expectRange(t, fx, "unicode name", name, 18, 27)
	expectStart(t, fx, "unicode name", name, 18, 3, 5)

	// "var 日本語 = " is 12 characters but 17 bytes, so the literal sits at
	// column 17. Counting characters would report column 9.
	lit := at[*ast.BasicLit](t, fx, "1")
	expectStart(t, fx, "literal", lit, 30, 3, 17)
	if chars := len([]rune("var 日本語 = ")); chars == lit.Range.Start.Column {
		t.Errorf("column %d equals the character count; the fixture must tell them apart",
			lit.Range.Start.Column)
	}
}

// TestPositionsUnicodeStringLiteralOffsets verifies that a multi-byte string
// literal's range covers its UTF-8 bytes exactly.
func TestPositionsUnicodeStringLiteralOffsets(t *testing.T) {
	src := "package demo\n\nconst s = \"héllo wörld\"\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	lit := at[*ast.BasicLit](t, fx, "\"héllo wörld\"")
	expectRange(t, fx, "string literal", lit, 24, 39)
	if got := text(fx, lit); got != "\"héllo wörld\"" {
		t.Errorf("string literal text = %q, want %q", got, "\"héllo wörld\"")
	}
}

// TestPositionsLineDirectiveCannotCorruptPhysicalLocations verifies that a
// //line directive never substitutes a logical filename or line number for a
// physical source location, in either a node position or a diagnostic.
func TestPositionsLineDirectiveCannotCorruptPhysicalLocations(t *testing.T) {
	src := "//line other.go:100\npackage demo\n\nfunc F() {\n\tx := 1\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	// The directive occupies physical line 1, so the declaration is on line 4
	// and the assignment on line 5. Under the directive they would be line 104
	// and 105, in a file called other.go.
	decl := at[*ast.FuncDecl](t, fx, "func F() {\n\tx := 1\n}")
	expectStart(t, fx, "func decl", decl, 34, 4, 1)
	expectStart(t, fx, "assignment", at[*ast.AssignStmt](t, fx, "x := 1"), 46, 5, 2)
	expectStart(t, fx, "literal", at[*ast.BasicLit](t, fx, "1"), 51, 5, 7)

	for _, n := range fx.file.Nodes {
		if n.Range.Valid() && n.Range.Start.Line >= 100 {
			t.Errorf("%T reports line %d, which only the //line directive describes",
				n.Node, n.Range.Start.Line)
		}
	}
}

// TestPositionsLineDirectiveAndDiagnostics verifies that a diagnostic under a
// //line directive still points at the offending byte in the snapshot.
func TestPositionsLineDirectiveAndDiagnostics(t *testing.T) {
	src := "//line other.go:100\npackage demo\n\nvar x = @@\n"
	fx := discoverSource(t, src)
	if fx.file.Complete {
		t.Fatal("Complete = true, want false")
	}
	if len(fx.file.Diagnostics) == 0 {
		t.Fatal("no diagnostics")
	}
	for _, d := range fx.file.Diagnostics {
		if d.Position.Offset == 0 || d.Position.Offset >= len(fx.data) {
			t.Errorf("diagnostic offset %d is outside the %d-byte snapshot", d.Position.Offset, len(fx.data))
			continue
		}
		if got := string(fx.data[d.Position.Offset]); got != "@" {
			t.Errorf("offset %d denotes %q, want %q", d.Position.Offset, got, "@")
		}
		if d.Position.Line < 4 {
			t.Errorf("diagnostic line = %d, want the physical line the problem is on", d.Position.Line)
		}
	}
}

// TestPositionsMultipleStatementsOnOneLine verifies that statements sharing a
// physical line are distinguished by offset rather than by line number.
func TestPositionsMultipleStatementsOnOneLine(t *testing.T) {
	fx := discoverSource(t, "package demo\n\nfunc F() {\n\tx := 1; y := 2; z := 3\n}\n")
	requireComplete(t, fx)

	want := []struct {
		src        string
		start, end int
	}{
		{src: "x := 1", start: 26, end: 32},
		{src: "y := 2", start: 34, end: 40},
		{src: "z := 3", start: 42, end: 48},
	}
	for _, w := range want {
		stmt := at[*ast.AssignStmt](t, fx, w.src)
		expectRange(t, fx, w.src, stmt, w.start, w.end)
		expectStart(t, fx, w.src, stmt, w.start, 4, w.start-24)
	}

	// All three share one physical line, and the ranges do not overlap.
	prev := 0
	for _, stmt := range all[*ast.AssignStmt](fx) {
		if stmt.Range.Start.Line != 4 {
			t.Errorf("%q is on line %d, want line 4", text(fx, stmt), stmt.Range.Start.Line)
		}
		if stmt.Range.Start.Offset < prev {
			t.Errorf("%q overlaps the preceding statement", text(fx, stmt))
		}
		prev = stmt.Range.End.Offset
	}
}

// TestPositionsMultilineExpression verifies that a construct spanning several
// lines reports the whole span and slices back to its exact bytes.
func TestPositionsMultilineExpression(t *testing.T) {
	want := "f(\n\t\t1,\n\t\t2,\n\t)"
	fx := discoverSource(t, "package demo\n\nfunc F() int {\n\treturn "+want+"\n}\n")
	requireComplete(t, fx)

	call := at[*ast.CallExpr](t, fx, want)
	if got := text(fx, call); got != want {
		t.Fatalf("call text = %q, want %q", got, want)
	}
	if call.Range.Start.Line != 4 {
		t.Errorf("call start line = %d, want 4", call.Range.Start.Line)
	}
	if call.Range.End.Line != 7 {
		t.Errorf("call end line = %d, want 7", call.Range.End.Line)
	}
	// The span covers the newlines it contains.
	if got := strings.Count(text(fx, call), "\n"); got != 3 {
		t.Errorf("call text holds %d newlines, want 3", got)
	}

	// The arguments each report their own line inside the span.
	for _, arg := range call.Node.(*ast.CallExpr).Args {
		n := nodeFor(fx, arg)
		if n.Range.Start.Line < call.Range.Start.Line || n.Range.Start.Line > call.Range.End.Line {
			t.Errorf("argument %q line %d is outside the call span %d..%d",
				text(fx, n), n.Range.Start.Line, call.Range.Start.Line, call.Range.End.Line)
		}
	}
}

// TestPositionsMultilineCompositeLiteral verifies a composite literal spread
// over several lines, including the closing brace on its own line.
func TestPositionsMultilineCompositeLiteral(t *testing.T) {
	want := "map[string]int{\n\t\"a\": 1,\n\t\"b\": 2,\n}"
	fx := discoverSource(t, "package demo\n\nvar table = "+want+"\n")
	requireComplete(t, fx)

	lit := at[*ast.CompositeLit](t, fx, want)
	expectRange(t, fx, "composite literal", lit, 26, 61)
	if got := text(fx, lit); got != want {
		t.Errorf("composite literal text = %q, want %q", got, want)
	}
	if lit.Range.Start.Line != 3 || lit.Range.End.Line != 6 {
		t.Errorf("composite literal spans lines %d..%d, want 3..6",
			lit.Range.Start.Line, lit.Range.End.Line)
	}
}

// TestPositionsRawStringLiteralWithCarriageReturns verifies that a raw string
// literal spanning several lines keeps its carriage returns inside the reported
// range, even though the literal's own value drops them.
func TestPositionsRawStringLiteralWithCarriageReturns(t *testing.T) {
	src := "package demo\r\n\r\nconst s = `a\r\nb`\r\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	lit := at[*ast.BasicLit](t, fx, "`a\r\nb`")
	expectRange(t, fx, "raw string", lit, 26, 32)

	got := text(fx, lit)
	if got != "`a\r\nb`" {
		t.Errorf("raw string text = %q, want %q", got, "`a\r\nb`")
	}
	if !strings.Contains(got, "\r\n") {
		t.Error("the reported range dropped the carriage return inside the raw string")
	}
	if got := strings.Count(got, "\n"); got != 1 {
		t.Errorf("the raw string holds %d newlines, want 1", got)
	}
	if string(fx.data) != src {
		t.Errorf("the snapshot was rewritten: %q, want %q", fx.data, src)
	}
}

// TestPositionsMissingFinalNewline verifies a file that does not end in a
// newline, where the last construct ends exactly at the end of the snapshot.
func TestPositionsMissingFinalNewline(t *testing.T) {
	src := "package demo\nfunc F() {}"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	if strings.HasSuffix(src, "\n") {
		t.Fatal("fixture sanity: the source must not end in a newline")
	}
	decl := at[*ast.FuncDecl](t, fx, "func F() {}")
	expectStart(t, fx, "func decl", decl, 13, 2, 1)
	expectRange(t, fx, "func decl", decl, 13, 24)
	if decl.Range.End.Offset != len(fx.data) {
		t.Errorf("func decl ends at offset %d, want the end of the %d-byte snapshot",
			decl.Range.End.Offset, len(fx.data))
	}
	if decl.Range.End.Line != 2 || decl.Range.End.Column != 12 {
		t.Errorf("func decl ends at line %d column %d, want line 2 column 12",
			decl.Range.End.Line, decl.Range.End.Column)
	}
	// The file node ends with its last declaration, which here is exactly the
	// end of the snapshot; slicing to it must not run past the end.
	expectRange(t, fx, "file", fx.file.Nodes[0], 0, len(fx.data))
	if got := text(fx, fx.file.Nodes[0]); got != src {
		t.Errorf("file range text = %q, want the whole snapshot", got)
	}
}

// TestPositionsByteOrderMark verifies that a leading BOM is preserved in the
// snapshot and that positions are measured against it.
func TestPositionsByteOrderMark(t *testing.T) {
	src := "\xef\xbb\xbfpackage demo\n\nfunc F() int { return 1 }\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	if got := fx.data[:3]; string(got) != "\xef\xbb\xbf" {
		t.Errorf("leading bytes = %q, want the byte order mark", got)
	}
	// go/token skips the mark, so the package clause starts at byte offset 3
	// and column 4.
	file := fx.file.Nodes[0]
	expectStart(t, fx, "file", file, 3, 1, 4)

	decl := at[*ast.FuncDecl](t, fx, "func F() int { return 1 }")
	expectStart(t, fx, "func decl", decl, 17, 3, 1)
	if got := string(fx.data[decl.Range.Start.Offset:decl.Range.End.Offset]); got != "func F() int { return 1 }" {
		t.Errorf("func decl bytes = %q, want the declaration text", got)
	}
}

// TestPositionsBuildConstraintsAndCompilerDirectives verifies that build
// constraints, compiler directives, and documentation comments keep positions
// accurate and remain available to a later milestone.
func TestPositionsBuildConstraintsAndCompilerDirectives(t *testing.T) {
	src := "//go:build linux\n\n// +build linux\n\npackage demo\n\n" +
		"// F does things.\n//go:noinline\nfunc F() {}\n\n//go:generate echo F\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	decl := at[*ast.FuncDecl](t, fx, "func F() {}")
	expectStart(t, fx, "func decl", decl, 81, 9, 1)
	if got := text(fx, decl); got != "func F() {}" {
		t.Errorf("func decl text = %q, want %q", got, "func F() {}")
	}

	got := make([]string, 0, len(fx.file.Comments))
	for _, group := range fx.file.Comments {
		for _, c := range group.List {
			got = append(got, c.Text)
		}
	}
	for _, want := range []string{
		"//go:build linux",
		"// +build linux",
		"// F does things.",
		"//go:noinline",
		"//go:generate echo F",
	} {
		found := false
		for _, c := range got {
			if c == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("retained comments %q do not include %q", got, want)
		}
	}
}

// TestPositionsEmptyFileHasNoInventedRange verifies that a source the syntax
// tree gives no position for reports an invalid range instead of a fabricated
// one, so a caller can tell the two apart.
func TestPositionsEmptyFileHasNoInventedRange(t *testing.T) {
	fx := discoverSource(t, "")

	for _, n := range fx.file.Nodes {
		if n.Range.Valid() {
			t.Errorf("%T reports a valid range %v for an empty file", n.Node, n.Range)
		}
	}
	var zero syntax.Range
	if zero.Valid() {
		t.Error("the zero Range reports itself valid")
	}
	if (syntax.Range{Start: syntax.Position{Line: 1, Column: 1},
		End: syntax.Position{Line: 1, Column: 1}}).Valid() != true {
		t.Error("an empty range at a real position should be valid")
	}
}

// TestPositionsRangesAlwaysSliceWithinSource verifies, over a wide range of
// valid and malformed source, that every reported range is either invalid or
// denotes bytes inside the snapshot.
func TestPositionsRangesAlwaysSliceWithinSource(t *testing.T) {
	sources := []string{
		"",
		"\n",
		"\xef\xbb\xbfpackage demo\n",
		"package démö\r\n\r\nfunc F(s string) {\r\n\t_ = s + \"héllo\"\r\n}\r\n",
		"package demo\n\nfunc F() {\n\tgoto end\nend:\n\tfor {\n\t\tbreak\n\t}\n}\n",
		"package demo\n\nvar m = map[string][]int{\"a\": {1, 2}}\n",
		"//line other.go:100\npackage demo\nfunc F() { x := 1 }\n",
		"package demo\nconst s = `a\r\nb`\n",
		"package demo\nfunc F() int { return 1 }",
		"package demo\nfunc F( { nope\n",
		"package demo\nfunc F() { x := \n",
		"package demo\nconst s = \"abc\n",
		strings.Repeat("package demo\n", 3),
	}
	for _, src := range sources {
		fx := discoverSource(t, src)
		if len(fx.data) != len(src) {
			t.Fatalf("snapshot length %d, want %d", len(fx.data), len(src))
		}
		assertRangesWithinSource(t, fx)

		for _, n := range fx.file.Nodes {
			if !n.Range.Valid() {
				continue
			}
			span := fx.data[n.Range.Start.Offset:n.Range.End.Offset]
			if len(span) != n.Range.End.Offset-n.Range.Start.Offset {
				t.Errorf("%T range [%d,%d) slices to %d bytes",
					n.Node, n.Range.Start.Offset, n.Range.End.Offset, len(span))
			}
			// A node never starts before the file it belongs to.
			if n.Range.Start.Offset < fx.file.Nodes[0].Range.Start.Offset {
				t.Errorf("%T starts before the file node", n.Node)
			}
		}
	}
}

// TestPositionsSupportAnnotationPlacementContext verifies that discovery keeps
// enough positional information to tell a construct that owns its physical
// line from one embedded inside other syntax, without deciding where an
// annotation may go.
func TestPositionsSupportAnnotationPlacementContext(t *testing.T) {
	src := "package demo\n\nfunc F(a []int, ch chan int) int {\n" +
		"\tif v := len(a); v > 0 {\n\t\tfor i := 0; i < v; i++ {\n\t\t\t_ = a[i]\n\t\t}\n\t}\n" +
		"loop:\n\tfor range a {\n\t\tbreak loop\n\t}\n" +
		"\tx := 1; y := 2\n" +
		"\treturn f(g(1), 2)\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	decl := at[*ast.FuncDecl](t, fx, "func F(a []int, ch chan int) int {\n"+
		"\tif v := len(a); v > 0 {\n\t\tfor i := 0; i < v; i++ {\n\t\t\t_ = a[i]\n\t\t}\n\t}\n"+
		"loop:\n\tfor range a {\n\t\tbreak loop\n\t}\n"+
		"\tx := 1; y := 2\n"+
		"\treturn f(g(1), 2)\n}")

	if !atLineStart(fx, decl) {
		t.Error("the func decl should begin its physical line")
	}

	// An inline if initializer is embedded in the if statement's own line.
	ifStmt := at[*ast.IfStmt](t, fx, "if v := len(a); v > 0 {\n"+
		"\t\tfor i := 0; i < v; i++ {\n\t\t\t_ = a[i]\n\t\t}\n\t}")
	init := nodeFor(fx, ifStmt.Node.(*ast.IfStmt).Init)
	if atLineStart(fx, init) {
		t.Errorf("the inline initializer %q should not begin its physical line", text(fx, init))
	}
	if init.Range.Start.Line != ifStmt.Range.Start.Line {
		t.Errorf("the inline initializer is on line %d, the if on line %d",
			init.Range.Start.Line, ifStmt.Range.Start.Line)
	}

	// A loop initializer and post statement are embedded in the for header.
	forStmt := at[*ast.ForStmt](t, fx, "for i := 0; i < v; i++ {\n\t\t\t_ = a[i]\n\t\t}")
	forInit := nodeFor(fx, forStmt.Node.(*ast.ForStmt).Init)
	forPost := nodeFor(fx, forStmt.Node.(*ast.ForStmt).Post)
	if atLineStart(fx, forInit) || atLineStart(fx, forPost) {
		t.Error("the for header initializer and post should not begin physical lines")
	}
	if forInit.Range.Start.Line != forStmt.Range.Start.Line {
		t.Error("the for initializer should share the for statement's line")
	}

	// A condition expression is embedded in the control structure.
	cond := nodeFor(fx, ifStmt.Node.(*ast.IfStmt).Cond)
	if atLineStart(fx, cond) {
		t.Errorf("the condition %q should not begin its physical line", text(fx, cond))
	}
	if cond.Range.Start.Line != ifStmt.Range.Start.Line {
		t.Error("the condition should share the if statement's line")
	}

	// A label owns its line, and the statement it labels owns the next one —
	// indentation does not stop a construct from owning its physical line.
	label := at[*ast.LabeledStmt](t, fx, "loop:\n\tfor range a {\n\t\tbreak loop\n\t}")
	if !atLineStart(fx, label) {
		t.Error("the labeled statement should begin its physical line")
	}
	rng := nodeFor(fx, label.Node.(*ast.LabeledStmt).Stmt.(*ast.RangeStmt))
	if !atLineStart(fx, rng) {
		t.Error("the indented statement a label applies to should still begin its physical line")
	}
	if rng.Range.Start.Line != label.Range.Start.Line+1 {
		t.Errorf("the labeled statement is on line %d and its statement on line %d, want them adjacent",
			label.Range.Start.Line, rng.Range.Start.Line)
	}

	// On a shared line, only the first statement owns it.
	for _, want := range []string{"x := 1", "y := 2"} {
		stmt := at[*ast.AssignStmt](t, fx, want)
		if atLineStart(fx, stmt) != (want == "x := 1") {
			t.Errorf("%q owns its physical line = %v, want %v",
				want, atLineStart(fx, stmt), want == "x := 1")
		}
		if stmt.Range.Start.Line != 13 {
			t.Errorf("%q is on line %d, want line 13", want, stmt.Range.Start.Line)
		}
	}

	// Nested calls are distinguished by offset inside one statement.
	outer := at[*ast.CallExpr](t, fx, "f(g(1), 2)")
	inner := at[*ast.CallExpr](t, fx, "g(1)")
	if outer.Range.Start.Offset >= inner.Range.Start.Offset {
		t.Error("the nested call should begin inside the outer call")
	}
	if inner.Range.End.Offset > outer.Range.End.Offset {
		t.Error("the nested call should end inside the outer call")
	}
	if inner.Range.Start.Line != outer.Range.Start.Line {
		t.Error("both calls should share a physical line in this fixture")
	}
}
