package annotate_test

import (
	"go/ast"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// placementCase is one placement scenario: a source, the requests to build against
// it, and the exact expected outcome — either the annotated bytes or an explicit skip.
//
// The expected bytes are written out independently of the planner in each case, so a
// placement the implementation invents — a wrong anchor, a dropped separator, a
// mis-indented line — fails here rather than passing because the planner agreed with
// itself.
type placementCase struct {
	name  string
	src   string
	build func(t *testing.T, file syntax.File) []annotate.Request
	// want is the exact annotated bytes when every request is placed. Empty when
	// the case expects a skip.
	want string
	// skip is a substring of the expected skip reason when the case expects no
	// placement. Empty when want is set.
	skip string
}

// TestPlacement verifies the initial annotation targets and the conservative
// placement exclusions of specification section 5.3 and 5.4a. Each case asserts the
// exact expected placement or an explicit skip, and every placed case round-trips
// back to its original bytes.
func TestPlacement(t *testing.T) {
	cases := []placementCase{
		{
			name: "function with existing documentation",
			src: "package demo\n" +
				"\n" +
				"// Sum adds values.\n" +
				"func Sum(values []int) int {\n" +
				"\treturn 0\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "Sum"),
					Annotation: summary(field("Function", "Sum"), field("Time", "Θ(n)")),
				}}
			},
			// The summary is inserted above the entire leading comment group and
			// closed by a separator, so the original documentation keeps its
			// association and never absorbs the generated block (P3, P12).
			want: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Sum\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// Sum adds values.\n" +
				"func Sum(values []int) int {\n" +
				"\treturn 0\n" +
				"}\n",
		},
		{
			name: "function without documentation",
			src: "package demo\n" +
				"\n" +
				"func Sum(values []int) int {\n" +
				"\treturn 0\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "Sum"),
					Annotation: summary(field("Function", "Sum"), field("Time", "Θ(n)")),
				}}
			},
			// With no documentation, the separator is what keeps the generated
			// summary from becoming the function's documentation (P12).
			want: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Sum\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"func Sum(values []int) int {\n" +
				"\treturn 0\n" +
				"}\n",
		},
		{
			name: "method",
			src: "package demo\n" +
				"\n" +
				"type Counter struct{ n int }\n" +
				"\n" +
				"// Add increments the counter.\n" +
				"func (c *Counter) Add(v int) {\n" +
				"\tc.n += v\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "Add"),
					Annotation: summary(field("Method", "Add"), field("Time", "Θ(1)")),
				}}
			},
			want: "package demo\n" +
				"\n" +
				"type Counter struct{ n int }\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Method: Add\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// Add increments the counter.\n" +
				"func (c *Counter) Add(v int) {\n" +
				"\tc.n += v\n" +
				"}\n",
		},
		{
			name: "top-level declaration and assignment",
			src: "package demo\n" +
				"\n" +
				"var limit = 10\n" +
				"\n" +
				"func F() int {\n" +
				"\tx := limit * 2\n" +
				"\treturn x\n" +
				"}\n",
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
					{
						Target:     findNode(t, file, isKind[*ast.AssignStmt]),
						Annotation: compact(field("Time", "Θ(1)")),
					},
				}
			},
			// The declaration carries a separated summary; the assignment inside
			// the function carries a compact line at the statement's indentation.
			want: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"var limit = 10\n" +
				"\n" +
				"func F() int {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tx := limit * 2\n" +
				"\treturn x\n" +
				"}\n",
		},
		{
			name: "sequential statements",
			src: "package demo\n" +
				"\n" +
				"func F() int {\n" +
				"\ta := 1\n" +
				"\tb := a + 1\n" +
				"\treturn b\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				var reqs []annotate.Request
				for _, n := range findNodes(t, file, isKind[*ast.AssignStmt]) {
					reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "Θ(1)"))})
				}
				return reqs
			},
			want: "package demo\n" +
				"\n" +
				"func F() int {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\ta := 1\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tb := a + 1\n" +
				"\treturn b\n" +
				"}\n",
		},
		{
			name: "nested loops and conditionals",
			src: "package demo\n" +
				"\n" +
				"func F(n int) int {\n" +
				"\ttotal := 0\n" +
				"\tfor i := 0; i < n; i++ {\n" +
				"\t\tif i%2 == 0 {\n" +
				"\t\t\ttotal += i\n" +
				"\t\t}\n" +
				"\t}\n" +
				"\treturn total\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{
					{
						Target:     findNode(t, file, isKind[*ast.ForStmt]),
						Annotation: compact(field("Iterations", "n (total)"), field("Time", "Θ(n)")),
					},
					{
						Target:     findNode(t, file, isKind[*ast.IfStmt]),
						Annotation: compact(field("Time", "Θ(1)")),
					},
				}
			},
			// The loop and the conditional each receive a compact line at their
			// own indentation; the loop header is never split (P2). The compact
			// fields are emitted in canonical order — Time (rank 3) before
			// Iterations (rank 10) — regardless of the order they were supplied.
			want: "package demo\n" +
				"\n" +
				"func F(n int) int {\n" +
				"\ttotal := 0\n" +
				"\t// gobigo Time: Θ(n) | Iterations: n (total)\n" +
				"\tfor i := 0; i < n; i++ {\n" +
				"\t\t// gobigo Time: Θ(1)\n" +
				"\t\tif i%2 == 0 {\n" +
				"\t\t\ttotal += i\n" +
				"\t\t}\n" +
				"\t}\n" +
				"\treturn total\n" +
				"}\n",
		},
		{
			name: "return and expression statements",
			src: "package demo\n" +
				"\n" +
				"func F() int {\n" +
				"\tcompute()\n" +
				"\treturn 1\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{
					{
						Target:     findNode(t, file, isKind[*ast.ExprStmt]),
						Annotation: compact(field("Time", "Θ(1)")),
					},
					{
						Target:     findNode(t, file, isKind[*ast.ReturnStmt]),
						Annotation: compact(field("Time", "Θ(1)")),
					},
				}
			},
			want: "package demo\n" +
				"\n" +
				"func F() int {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tcompute()\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\treturn 1\n" +
				"}\n",
		},
		{
			name: "annotations at different nesting levels",
			src: "package demo\n" +
				"\n" +
				"func Outer() {\n" +
				"\tfor i := 0; i < 3; i++ {\n" +
				"\t\tInner()\n" +
				"\t}\n" +
				"}\n" +
				"\n" +
				"func Inner() {}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{
					{
						Target:     funcNamed(t, file, "Outer"),
						Annotation: summary(field("Function", "Outer"), field("Time", "Θ(n)")),
					},
					{
						Target:     funcNamed(t, file, "Inner"),
						Annotation: summary(field("Function", "Inner"), field("Time", "Θ(1)")),
					},
					{
						Target:     findNode(t, file, isKind[*ast.ExprStmt]),
						Annotation: compact(field("Time", "Θ(1)")),
					},
				}
			},
			// Declarations get separated summaries and the nested call gets a
			// compact line at its deeper indentation, all in one plan.
			want: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Outer\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"func Outer() {\n" +
				"\tfor i := 0; i < 3; i++ {\n" +
				"\t\t// gobigo Time: Θ(1)\n" +
				"\t\tInner()\n" +
				"\t}\n" +
				"}\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Inner\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"func Inner() {}\n",
		},
		{
			name: "subexpression information anchored to a statement",
			src: "package demo\n" +
				"\n" +
				"func F(x, y int) int {\n" +
				"\tresult := f(x) + g(y)\n" +
				"\treturn result\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target: findNode(t, file, isKind[*ast.AssignStmt]),
					// Each subexpression result is one Subexpression field group:
					// the field identifies the expression by its source text, and
					// that group's local cost rides as an owned continuation line
					// (section 5.5). A later Subexpression field starts a new group.
					Annotation: blockAnnotation(
						annotate.Field{Label: "Subexpression", Value: "f(x)", Continuations: []string{"Local time: Θ(1)"}},
						annotate.Field{Label: "Subexpression", Value: "g(y)", Continuations: []string{"Local time: Θ(1)"}},
					),
				}}
			},
			// Expression-level information is anchored to the enclosing statement
			// as one block with repeated Subexpression groups, each carrying its
			// cost as a continuation; the source is never restructured to host it
			// (section 5.5).
			want: "package demo\n" +
				"\n" +
				"func F(x, y int) int {\n" +
				"\t// gobigo:begin\n" +
				"\t// gobigo| Subexpression: f(x)\n" +
				"\t// gobigo+ Local time: Θ(1)\n" +
				"\t// gobigo| Subexpression: g(y)\n" +
				"\t// gobigo+ Local time: Θ(1)\n" +
				"\t// gobigo:end\n" +
				"\tresult := f(x) + g(y)\n" +
				"\treturn result\n" +
				"}\n",
		},
		{
			name: "compiler directive keeps its association",
			src: "package demo\n" +
				"\n" +
				"//go:noinline\n" +
				"func F() int {\n" +
				"\treturn 1\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
				}}
			},
			// The summary is inserted above the whole directive group, never between
			// the directive and its declaration (P3, P4).
			want: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"//go:noinline\n" +
				"func F() int {\n" +
				"\treturn 1\n" +
				"}\n",
		},
		{
			name: "build constraint header stays untouched",
			src: "//go:build linux\n" +
				"\n" +
				"package demo\n" +
				"\n" +
				"func F() int {\n" +
				"\treturn 1\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
				}}
			},
			// A safe annotation elsewhere in the file proceeds while the protected
			// build-constraint header is preserved byte-for-byte (P4).
			want: "//go:build linux\n" +
				"\n" +
				"package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"func F() int {\n" +
				"\treturn 1\n" +
				"}\n",
		},
		{
			name: "cgo preamble stays intact",
			src: "package demo\n" +
				"\n" +
				"// #include <stdio.h>\n" +
				"import \"C\"\n" +
				"\n" +
				"func F() int {\n" +
				"\treturn 1\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
				}}
			},
			// The cgo preamble is a protected zone; the function elsewhere is
			// annotated safely and the preamble is never disturbed (P4, case 20).
			want: "package demo\n" +
				"\n" +
				"// #include <stdio.h>\n" +
				"import \"C\"\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"func F() int {\n" +
				"\treturn 1\n" +
				"}\n",
		},
		{
			name: "package documentation stays intact",
			src: "// Package demo provides things.\n" +
				"package demo\n" +
				"\n" +
				"func F() int {\n" +
				"\treturn 1\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
				}}
			},
			// The package clause zone and package documentation are excluded from
			// insertion; the function below them is annotated safely (P4, case 1).
			want: "// Package demo provides things.\n" +
				"package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"func F() int {\n" +
				"\treturn 1\n" +
				"}\n",
		},
		{
			name: "multiline composite literal is annotated at the statement",
			src: "package demo\n" +
				"\n" +
				"func F() []int {\n" +
				"\tv := []int{\n" +
				"\t\t1,\n" +
				"\t\t2,\n" +
				"\t}\n" +
				"\treturn v\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     findNode(t, file, isKind[*ast.AssignStmt]),
					Annotation: compact(field("Time", "Θ(n)")),
				}}
			},
			// The annotation goes before the statement's first line; the multiline
			// literal is never entered (P2, cases 9 and 10).
			want: "package demo\n" +
				"\n" +
				"func F() []int {\n" +
				"\t// gobigo Time: Θ(n)\n" +
				"\tv := []int{\n" +
				"\t\t1,\n" +
				"\t\t2,\n" +
				"\t}\n" +
				"\treturn v\n" +
				"}\n",
		},
		{
			name: "multiple statements on one line are skipped",
			src: "package demo\n" +
				"\n" +
				"func F() int {\n" +
				"\ta := 1; b := 2\n" +
				"\treturn a + b\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{
					{
						Target:     findNodes(t, file, isKind[*ast.AssignStmt])[0],
						Annotation: compact(field("Time", "Θ(1)")),
					},
				}
			},
			// The line carries two statements, so it is never split to host a
			// per-statement annotation (P9).
			skip: "shares its physical line",
		},
		{
			name: "inline if initializer is skipped",
			src: "package demo\n" +
				"\n" +
				"func F() int {\n" +
				"\tif v := compute(); v > 0 {\n" +
				"\t\treturn v\n" +
				"\t}\n" +
				"\treturn 0\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				// Target the if statement's initializer, which is part of the header.
				return []annotate.Request{{
					Target:     findNode(t, file, isKind[*ast.AssignStmt]),
					Annotation: compact(field("Time", "Θ(1)")),
				}}
			},
			// The initializer is part of the control-structure header, which is
			// never an insertion point (P2, case 11).
			skip: "control-structure header",
		},
		{
			name: "for-header statements are skipped",
			src: "package demo\n" +
				"\n" +
				"func F(n int) int {\n" +
				"\ttotal := 0\n" +
				"\tfor i := 0; i < n; i++ {\n" +
				"\t\ttotal += i\n" +
				"\t}\n" +
				"\treturn total\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				// Target the loop's init and post statements, whose parent is the
				// for structure itself — they are header parts.
				var reqs []annotate.Request
				for _, n := range file.Nodes {
					if n.Parent == nil {
						continue
					}
					if _, isFor := n.Parent.Node.(*ast.ForStmt); !isFor {
						continue
					}
					if isKind[*ast.AssignStmt](n.Node) || isKind[*ast.IncDecStmt](n.Node) {
						reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "Θ(1)"))})
					}
				}
				if len(reqs) == 0 {
					t.Fatal("no for-header statements found")
				}
				return reqs
			},
			// The init and post are part of the for header; a single annotation
			// before the for line covers the structure, and the header is never
			// entered (P2, case 11).
			skip: "control-structure header",
		},
		{
			name: "labels are skipped",
			src: "package demo\n" +
				"\n" +
				"func F() int {\n" +
				"loop:\n" +
				"\tfor {\n" +
				"\t\tbreak loop\n" +
				"\t}\n" +
				"\treturn 0\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     findNode(t, file, isKind[*ast.LabeledStmt]),
					Annotation: compact(field("Time", "Θ(1)")),
				}}
			},
			// Labels and labeled statements are a conservative exclusion.
			skip: "not an annotation target",
		},
		{
			name: "targets after a line directive are skipped",
			src: "package demo\n" +
				"\n" +
				"//line fake.go:100\n" +
				"func F() int {\n" +
				"\treturn 1\n" +
				"}\n",
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
				}}
			},
			// The target falls within a region governed by a line directive, so its
			// physical position is not a safe insertion boundary (case 19).
			skip: "line directive",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, tc.src)
			requireParsed(t, file)
			requests := tc.build(t, file)
			res := runInsert(t, snap, file, requests)

			if tc.want != "" {
				requireAnnotated(t, res, tc.want)
				requireRoundTrip(t, snap, res)
				return
			}
			requireNoPlacement(t, res)
			requireSkipReason(t, res, tc.skip)
			requireUnchangedBytes(t, snap, res)
		})
	}
}

// field is one annotation field, a convenience for the test tables.
func field(label, value string) annotate.Field {
	return annotate.Field{Label: label, Value: value}
}
