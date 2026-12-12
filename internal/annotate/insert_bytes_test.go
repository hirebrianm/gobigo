package annotate_test

import (
	"go/ast"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// byteCase is one byte-preservation scenario: a source written with its exact
// original bytes, the requests to build against it, and the exact annotated bytes
// written out independently of the implementation. Every placed case also
// round-trips — stripping the annotated bytes must restore the original exactly —
// so byte fidelity is verified in both directions.
type byteCase struct {
	name  string
	src   string
	build func(t *testing.T, file syntax.File) []annotate.Request
	want  string
}

// TestInsertBytePreservation verifies that insertion preserves every original byte
// and produces the exact annotated bytes for the line-ending, encoding, indentation,
// and content conditions of specification section 7. The expected bytes are written
// out independently in each case: a normalization, a re-indentation, a dropped byte,
// or an invented line fails here rather than passing because the implementation
// agreed with itself.
func TestInsertBytePreservation(t *testing.T) {
	cases := []byteCase{
		{
			name: "LF line endings",
			src:  "package demo\n\nfunc F() int {\n\ttotal := 0\n\treturn total\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     findNode(t, file, isKind[*ast.AssignStmt]),
					Annotation: compact(field("Time", "Θ(1)")),
				}}
			},
			want: "package demo\n\nfunc F() int {\n\t// gobigo Time: Θ(1)\n\ttotal := 0\n\treturn total\n}\n",
		},
		{
			name: "CRLF line endings",
			src:  "package demo\r\n\r\nfunc F() int {\r\n\ttotal := 0\r\n\treturn total\r\n}\r\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     findNode(t, file, isKind[*ast.AssignStmt]),
					Annotation: compact(field("Time", "Θ(1)")),
				}}
			},
			// The generated line follows the local CRLF terminator, and every
			// original CRLF pair is preserved (section 5.2).
			want: "package demo\r\n\r\nfunc F() int {\r\n\t// gobigo Time: Θ(1)\r\n\ttotal := 0\r\n\treturn total\r\n}\r\n",
		},
		{
			name: "mixed line endings use the local terminator",
			src:  "package demo\r\n\r\nfunc F() int {\r\n\ta := 1\n\tb := a + 1\n\treturn b\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				var reqs []annotate.Request
				for _, n := range findNodes(t, file, isKind[*ast.AssignStmt]) {
					reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "Θ(1)"))})
				}
				return reqs
			},
			// The first insertion follows the preceding CRLF line; the second
			// follows the preceding LF line. Mixed endings are followed, never
			// normalized (section 5.2).
			want: "package demo\r\n\r\nfunc F() int {\r\n\t// gobigo Time: Θ(1)\r\n\ta := 1\n\t// gobigo Time: Θ(1)\n\tb := a + 1\n\treturn b\n}\n",
		},
		{
			name: "UTF-8 BOM is preserved",
			src:  "\ufeffpackage demo\n\nfunc F() int {\n\treturn 1\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
				}}
			},
			// The byte order mark at the start of the snapshot survives the forward
			// copy untouched.
			want: "\ufeffpackage demo\n\n// gobigo:begin\n// gobigo| Function: F\n// gobigo| Time: Θ(1)\n// gobigo:end:sep\n\nfunc F() int {\n\treturn 1\n}\n",
		},
		{
			name: "Unicode source and payload",
			src:  "package demo\n\n// cálculos de coste\nfunc F() int {\n\treturn 1\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
				}}
			},
			// Multi-byte UTF-8 in the source comment and in the payload value are
			// preserved byte-for-byte; the summary is anchored above the documentation.
			want: "package demo\n\n// gobigo:begin\n// gobigo| Function: F\n// gobigo| Time: Θ(1)\n// gobigo:end:sep\n\n// cálculos de coste\nfunc F() int {\n\treturn 1\n}\n",
		},
		{
			name: "space indentation is matched",
			src:  "package demo\n\nfunc F() int {\n    total := 0\n    return total\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     findNode(t, file, isKind[*ast.AssignStmt]),
					Annotation: compact(field("Time", "Θ(1)")),
				}}
			},
			// The generated line carries the target's own indentation, read from the
			// original bytes (rule P5), so a space-indented file stays space-indented.
			want: "package demo\n\nfunc F() int {\n    // gobigo Time: Θ(1)\n    total := 0\n    return total\n}\n",
		},
		{
			name: "missing final newline is preserved",
			src:  "package demo\n\nfunc F() int {\n\treturn 1\n}",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
				}}
			},
			// The snapshot ends without a final newline; the result ends the same way.
			want: "package demo\n\n// gobigo:begin\n// gobigo| Function: F\n// gobigo| Time: Θ(1)\n// gobigo:end:sep\n\nfunc F() int {\n\treturn 1\n}",
		},
		{
			name: "trailing whitespace is preserved",
			src:  "package demo\n\nfunc F() int {\n\treturn 1   \n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     findNode(t, file, isKind[*ast.ReturnStmt]),
					Annotation: compact(field("Time", "Θ(1)")),
				}}
			},
			// The trailing spaces after the return value are original bytes and are
			// never trimmed.
			want: "package demo\n\nfunc F() int {\n\t// gobigo Time: Θ(1)\n\treturn 1   \n}\n",
		},
		{
			name: "blank lines are preserved",
			src:  "package demo\n\n\nfunc F() int {\n\n\treturn 1\n\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     findNode(t, file, isKind[*ast.ReturnStmt]),
					Annotation: compact(field("Time", "Θ(1)")),
				}}
			},
			want: "package demo\n\n\nfunc F() int {\n\n\t// gobigo Time: Θ(1)\n\treturn 1\n\n}\n",
		},
		{
			name: "multiple annotations in one file",
			src:  "package demo\n\nfunc F() int {\n\ta := 1\n\tb := 2\n\tc := a + b\n\treturn c\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				var reqs []annotate.Request
				for _, n := range findNodes(t, file, isKind[*ast.AssignStmt]) {
					reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "Θ(1)"))})
				}
				return reqs
			},
			want: "package demo\n\nfunc F() int {\n\t// gobigo Time: Θ(1)\n\ta := 1\n\t// gobigo Time: Θ(1)\n\tb := 2\n\t// gobigo Time: Θ(1)\n\tc := a + b\n\treturn c\n}\n",
		},
		{
			name: "compact and expanded forms in one file",
			src:  "package demo\n\nvar limit = 10\n\nfunc F() int {\n\tx := limit * 2\n\treturn x\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				var decl *syntax.Node
				for _, n := range file.Nodes {
					if gd, ok := n.Node.(*ast.GenDecl); ok && gd.Tok.String() == "var" {
						decl = n
					}
				}
				if decl == nil {
					t.Fatal("no var declaration found")
				}
				return []annotate.Request{
					{Target: decl, Annotation: summary(field("Time", "Θ(1)"))},
					{Target: findNode(t, file, isKind[*ast.AssignStmt]), Annotation: compact(field("Time", "Θ(1)"))},
				}
			},
			// The declaration carries a separated expanded summary; the assignment
			// carries a compact line; both forms coexist in one result.
			want: "package demo\n\n// gobigo:begin\n// gobigo| Time: Θ(1)\n// gobigo:end:sep\n\nvar limit = 10\n\nfunc F() int {\n\t// gobigo Time: Θ(1)\n\tx := limit * 2\n\treturn x\n}\n",
		},
		{
			name: "existing documentation keeps its association",
			src:  "package demo\n\n// Sum adds values.\nfunc Sum(values []int) int {\n\treturn 0\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "Sum"),
					Annotation: summary(field("Function", "Sum"), field("Time", "Θ(1)")),
				}}
			},
			// The summary is inserted above the documentation and separated from it,
			// so the documentation keeps its association and never absorbs the block.
			want: "package demo\n\n// gobigo:begin\n// gobigo| Function: Sum\n// gobigo| Time: Θ(1)\n// gobigo:end:sep\n\n// Sum adds values.\nfunc Sum(values []int) int {\n\treturn 0\n}\n",
		},
		{
			name: "existing near-miss comment is preserved",
			src:  "package demo\n\n// gobigo-ish hand note\nfunc F() int {\n\treturn 1\n}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
				}}
			},
			// A near-miss annotation-like comment is not an owned annotation, so the
			// snapshot is still eligible, and the near-miss is preserved untouched.
			want: "package demo\n\n// gobigo:begin\n// gobigo| Function: F\n// gobigo| Time: Θ(1)\n// gobigo:end:sep\n\n// gobigo-ish hand note\nfunc F() int {\n\treturn 1\n}\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, tc.src)
			requireParsed(t, file)
			res := runInsert(t, snap, file, tc.build(t, file))
			requireAnnotated(t, res, tc.want)
			requireRoundTrip(t, snap, res)
		})
	}
}
