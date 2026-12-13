package preview

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

// golden compares Unified against an exact expected patch.
func golden(t *testing.T, name, path, before, after, want string) {
	t.Helper()
	if got := string(Unified(path, []byte(before), []byte(after))); got != want {
		t.Errorf("%s: patch mismatch\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func TestUnifiedInsertionKeepsContext(t *testing.T) {
	before := "package demo\n" +
		"\n" +
		"// Sum adds every element of values.\n" +
		"func Sum(values []int) int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"
	after := "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: Sum\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"// Sum adds every element of values.\n" +
		"func Sum(values []int) int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"

	// Three lines of context follow the insertion, so the hunk stops after the
	// third one.
	golden(t, "insertion", "internal/demo/demo.go", before, after,
		"--- a/internal/demo/demo.go\n"+
			"+++ b/internal/demo/demo.go\n"+
			"@@ -1,5 +1,9 @@\n"+
			" package demo\n"+
			" \n"+
			"+// gobigo:begin\n"+
			"+// gobigo| Function: Sum\n"+
			"+// gobigo:end:sep\n"+
			"+\n"+
			" // Sum adds every element of values.\n"+
			" func Sum(values []int) int {\n"+
			" \ttotal := 0\n")
}

func TestUnifiedReplacementAndBlankLine(t *testing.T) {
	before := "one\ntwo\nthree\nfour\nfive\nsix\nseven\n"
	after := "one\nFIVE\nthree\nfour\n\nsix\nseven\n"

	golden(t, "replacement and blank line", "a.txt", before, after,
		"--- a/a.txt\n"+
			"+++ b/a.txt\n"+
			"@@ -1,7 +1,7 @@\n"+
			" one\n"+
			"-two\n"+
			"+FIVE\n"+
			" three\n"+
			" four\n"+
			"-five\n"+
			"+\n"+
			" six\n"+
			" seven\n")
}

func TestUnifiedSingleLineOmitsCount(t *testing.T) {
	golden(t, "single line", "a.txt", "a\n", "b\n",
		"--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+b\n")
}

func TestUnifiedEmptyAndAbsentSides(t *testing.T) {
	golden(t, "new file", "a.txt", "", "x\ny\n",
		"--- a/a.txt\n+++ b/a.txt\n@@ -0,0 +1,2 @@\n+x\n+y\n")
	golden(t, "removed file", "a.txt", "x\ny\n", "",
		"--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +0,0 @@\n-x\n-y\n")
	golden(t, "both empty", "a.txt", "", "", "")
}

func TestUnifiedInsertionAtStartOfFile(t *testing.T) {
	golden(t, "start of file", "a.txt", "a\nb\n", "head\na\nb\n",
		"--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,3 @@\n+head\n a\n b\n")
}

func TestUnifiedMissingFinalNewline(t *testing.T) {
	golden(t, "both unterminated", "a.txt", "a\nx", "a\ny",
		"--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,2 @@\n a\n-x\n"+
			"\\ No newline at end of file\n+y\n\\ No newline at end of file\n")

	golden(t, "terminator added", "a.txt", "a\nx", "a\nx\n",
		"--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,2 @@\n a\n-x\n"+
			"\\ No newline at end of file\n+x\n")

	golden(t, "terminator removed", "a.txt", "a\nx\n", "a\nx",
		"--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,2 @@\n a\n-x\n+x\n"+
			"\\ No newline at end of file\n")

	// Both the replaced line and the new final line are unterminated.
	golden(t, "insertion after unterminated line", "a.txt", "a\nx", "a\nx\nz",
		"--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,3 @@\n a\n-x\n"+
			"\\ No newline at end of file\n+x\n+z\n"+
			"\\ No newline at end of file\n")

	golden(t, "terminated trailing insertion", "a.txt", "a\nx", "a\nx\nz\n",
		"--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,3 @@\n a\n-x\n"+
			"\\ No newline at end of file\n+x\n+z\n")
}

func TestUnifiedPreservesLineEndingsAndByteOrderMark(t *testing.T) {
	before := "\xef\xbb\xbfpackage demo\r\n\r\nfunc f() {\r\n\tg()\n}\r\n"
	after := "\xef\xbb\xbfpackage demo\r\n\r\n// gobigo: O(1)\r\nfunc f() {\r\n\tg()\n}\r\n"

	golden(t, "BOM, CRLF, mixed", "demo.go", before, after,
		"--- a/demo.go\n+++ b/demo.go\n@@ -1,5 +1,6 @@\n"+
			" \xef\xbb\xbfpackage demo\r\n"+
			" \r\n"+
			"+// gobigo: O(1)\r\n"+
			" func f() {\r\n"+
			" \tg()\n"+
			" }\r\n")
}

func TestUnifiedPreservesUnicodeAndBlankLines(t *testing.T) {
	before := "package démo\n\nfunc Σ(xs []int) int {\n\treturn len(xs)\n}\n"
	after := "package démo\n\n// gobigo: Θ(1) — 常数\nfunc Σ(xs []int) int {\n\treturn len(xs)\n}\n"

	golden(t, "unicode", "demo.go", before, after,
		"--- a/demo.go\n+++ b/demo.go\n@@ -1,5 +1,6 @@\n"+
			" package démo\n"+
			" \n"+
			"+// gobigo: Θ(1) — 常数\n"+
			" func Σ(xs []int) int {\n"+
			" \treturn len(xs)\n"+
			" }\n")
}

// TestUnifiedMergesTouchingHunks pins the boundary of the merge rule: an
// unchanged gap of six lines joins two changes into one hunk, a gap of seven
// does not.
func TestUnifiedMergesTouchingHunks(t *testing.T) {
	golden(t, "gap of six merges", "a.txt", string(numbered(20)),
		string(withChanges(map[int]string{5: "X\n", 12: "Y\n"})),
		"--- a/a.txt\n+++ b/a.txt\n@@ -2,14 +2,14 @@\n"+
			" L2\n L3\n L4\n-L5\n+X\n L6\n L7\n L8\n L9\n L10\n L11\n"+
			"-L12\n+Y\n L13\n L14\n L15\n")

	golden(t, "gap of seven splits", "a.txt", string(numbered(20)),
		string(withChanges(map[int]string{5: "X\n", 13: "Y\n"})),
		"--- a/a.txt\n+++ b/a.txt\n@@ -2,7 +2,7 @@\n"+
			" L2\n L3\n L4\n-L5\n+X\n L6\n L7\n L8\n"+
			"@@ -10,7 +10,7 @@\n"+
			" L10\n L11\n L12\n-L13\n+Y\n L14\n L15\n L16\n")
}

// numbered returns twenty lines named L1 to L20; withChanges rewrites the
// listed one-based lines.
func numbered(n int) []byte {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString("L" + strconv.Itoa(i) + "\n")
	}
	return []byte(b.String())
}

func withChanges(changes map[int]string) []byte {
	var out []byte
	for i, line := range strings.Split(strings.TrimSuffix(string(numbered(20)), "\n"), "\n") {
		number := i + 1
		if text, ok := changes[number]; ok {
			out = append(out, text...)
			continue
		}
		out = append(out, line...)
		out = append(out, '\n')
	}
	return out
}

func TestUnifiedIdenticalBytesReturnNothing(t *testing.T) {
	cases := []string{
		"",
		"x",
		"package demo\n\nfunc f() {\n}\n",
		"\xef\xbb\xbfpackage demo\r\n\r\nfunc f() {\n}\r\n",
		string(repeatLines("}\n", 500)),
	}
	for _, text := range cases {
		if got := Unified("a.txt", []byte(text), []byte(text)); got != nil {
			t.Errorf("identical inputs of %d bytes produced %d bytes of patch", len(text), len(got))
		}
	}
}

// TestUnifiedHeaderNamesAreSafe pins the header a caller-supplied path produces:
// the side prefix and the path together, quoted C-style when any byte of them
// needs it.
func TestUnifiedHeaderNamesAreSafe(t *testing.T) {
	cases := []struct {
		name             string
		path             string
		wantOld, wantNew string
	}{
		{"plain", "internal/demo/demo.go", "a/internal/demo/demo.go", "b/internal/demo/demo.go"},
		{"spaces and dots", "a b/c..d.go", "a/a b/c..d.go", "b/a b/c..d.go"},
		{"unicode", "内部/文件.go", "a/内部/文件.go", "b/内部/文件.go"},
		{"tab", "a\tb.go", `"a/a\tb.go"`, `"b/a\tb.go"`},
		{"newline injection", "a.go\n+++ b/pwned.go",
			`"a/a.go\n+++ b/pwned.go"`, `"b/a.go\n+++ b/pwned.go"`},
		{"carriage return", "a\rb.go", `"a/a\rb.go"`, `"b/a\rb.go"`},
		{"quote and backslash", `a"b\c.go`, `"a/a\"b\\c.go"`, `"b/a\"b\\c.go"`},
		{"NUL and DEL", "a\x00b\x7fc.go", `"a/a\000b\177c.go"`, `"b/a\000b\177c.go"`},
		{"empty", "", "a/", "b/"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			patch := string(Unified(tc.path, []byte("a\n"), []byte("b\n")))
			lines := strings.Split(patch, "\n")
			if len(lines) < 4 {
				t.Fatalf("patch has too few lines: %q", patch)
			}
			if lines[0] != "--- "+tc.wantOld {
				t.Errorf("first header = %q, want %q", lines[0], "--- "+tc.wantOld)
			}
			if lines[1] != "+++ "+tc.wantNew {
				t.Errorf("second header = %q, want %q", lines[1], "+++ "+tc.wantNew)
			}
			for i, line := range lines[:2] {
				for j := 0; j < len(line); j++ {
					if c := line[j]; c < 0x20 && c != '\t' || c == 0x7f {
						t.Errorf("header line %d holds control byte %#x at %d: %q", i, c, j, line)
					}
				}
			}
		})
	}
}

// TestUnifiedPathCannotInjectHeaders checks that a path holding a newline and a
// header-shaped line produces exactly two header lines and no forged one.
func TestUnifiedPathCannotInjectHeaders(t *testing.T) {
	patch := string(Unified("x.go\n--- a/evil.go\n+++ b/evil.go\n", []byte("a\n"), []byte("b\n")))
	lines := strings.Split(strings.TrimSuffix(patch, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("patch has %d lines, want 5:\n%s", len(lines), patch)
	}
	if lines[0] != `--- "a/x.go\n--- a/evil.go\n+++ b/evil.go\n"` {
		t.Errorf("first header = %q", lines[0])
	}
	if lines[1] != `+++ "b/x.go\n--- a/evil.go\n+++ b/evil.go\n"` {
		t.Errorf("second header = %q", lines[1])
	}
}

// TestUnifiedDoesNotModifyInputs checks that the bytes it is given survive the
// call untouched and usable.
func TestUnifiedDoesNotModifyInputs(t *testing.T) {
	before := []byte("package demo\r\n\nfunc f() {\n}\n")
	after := []byte("package demo\r\n\n// gobigo: O(n)\r\nfunc f() {\n}\n")
	beforeCopy, afterCopy := append([]byte(nil), before...), append([]byte(nil), after...)

	patch := Unified("demo.go", before, after)
	if !bytes.Equal(before, beforeCopy) {
		t.Error("before was modified")
	}
	if !bytes.Equal(after, afterCopy) {
		t.Error("after was modified")
	}
	if got := string(Unified("demo.go", before, after)); got != string(patch) {
		t.Error("a second call after the first did not reproduce the patch")
	}
}

func TestUnifiedIsDeterministic(t *testing.T) {
	before := joinBytes(repeatLines("}\n", 400), repeatLines("\n", 200), []byte("func f() {\n}\n"))
	after := joinBytes(repeatLines("}\n", 400), repeatLines("\n", 200), []byte("// gobigo: end\nfunc f() {\n}\n"))

	want := string(Unified("demo.go", before, after))
	for i := 0; i < 25; i++ {
		if got := string(Unified("demo.go", before, after)); got != want {
			t.Fatalf("run %d differed from the first", i)
		}
	}
	if !strings.Contains(want, "+// gobigo: end\n") {
		t.Errorf("patch does not report the insertion:\n%s", want)
	}
}

// TestUnifiedRepeatedLinesAreNotDumped pins that unchanged lines around repeated
// ones are matched rather than rewritten: one inserted annotation in a
// two-thousand-line file of closing braces is still a six-line hunk.
func TestUnifiedRepeatedLinesAreNotDumped(t *testing.T) {
	before := joinBytes(repeatLines("}\n", 2000), []byte("func f() {\n}\n"))
	after := joinBytes(repeatLines("}\n", 2000), []byte("// gobigo: O(1)\nfunc f() {\n}\n"))

	golden(t, "repeated lines", "demo.go", string(before), string(after),
		"--- a/demo.go\n+++ b/demo.go\n@@ -1998,5 +1998,6 @@\n"+
			" }\n }\n }\n+// gobigo: O(1)\n func f() {\n }\n")
}

func repeatLines(line string, n int) []byte {
	out := make([]byte, 0, n*len(line))
	for i := 0; i < n; i++ {
		out = append(out, line...)
	}
	return out
}

func joinBytes(parts ...[]byte) []byte {
	return bytes.Join(parts, nil)
}
