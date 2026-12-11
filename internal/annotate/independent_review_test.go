package annotate_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// TestAllDocumentationAssociationsPreserved covers Doc-bearing nodes outside
// the previously tested function and general declaration cases.
func TestAllDocumentationAssociationsPreserved(t *testing.T) {
	const block = "// gobigo:begin\n// gobigo| Time: Θ(1)\n// gobigo:end:sep\n\n"
	tests := []struct {
		name   string
		prefix string
		suffix string
		doc    func(*ast.File) *ast.CommentGroup
	}{
		{
			name:   "package documentation",
			prefix: "// package note\n",
			suffix: "package demo\n",
			doc:    func(f *ast.File) *ast.CommentGroup { return f.Doc },
		},
		{
			name:   "type spec documentation",
			prefix: "package demo\ntype (\n// type note\n",
			suffix: "T int\n)\n",
			doc: func(f *ast.File) *ast.CommentGroup {
				return f.Decls[0].(*ast.GenDecl).Specs[0].(*ast.TypeSpec).Doc
			},
		},
		{
			name:   "grouped cgo import documentation",
			prefix: "package demo\nimport (\n/* int value = 42; */\n",
			suffix: "\"C\"\n)\nvar V = C.value\n",
			doc:    func(f *ast.File) *ast.CommentGroup { return f.Imports[0].Doc },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := tt.prefix + block + tt.suffix
			before, err := parser.ParseFile(token.NewFileSet(), "demo.go", original, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			candidate, err := parser.ParseFile(token.NewFileSet(), "demo.go", tt.prefix+tt.suffix, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			if tt.doc(before) != nil || tt.doc(candidate) == nil {
				t.Fatal("fixture must create a documentation association after unprotected removal")
			}
			p := runPass(t, original)
			requireComplete(t, p)
			requireSkipped(t, p)
			requireDiscoveryAgreesWithStrip(t, original, false, reasonAssociationText, 3)
		})
	}
}

// TestCompleteCgoPreamblePreserved protects the actual text cgo consumes,
// even if removing an owned annotation leaves the same Doc group attached.
func TestCompleteCgoPreamblePreserved(t *testing.T) {
	tests := []struct {
		name   string
		prefix string
		suffix string
	}{
		{"single import", "package demo\n/* int value = 42; */\n", "import \"C\"\nvar V = C.value\n"},
		{"grouped import", "package demo\nimport (\n/* int value = 42; */\n", "\"C\"\n)\nvar V = C.value\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := tt.prefix + "// gobigo Time: Θ(1)\n" + tt.suffix
			p := runPass(t, original)
			requireComplete(t, p)
			requireSkipped(t, p)
			requireDiscoveryAgreesWithStrip(t, original, false, reasonProtectedText, 1)

			// A safe removal elsewhere must remain possible.
			clean := tt.prefix + tt.suffix
			p = runPass(t, clean+"// gobigo Time: Θ(1)\nfunc F() {}\n")
			requireComplete(t, p)
			requireStripped(t, p, clean+"func F() {}\n")
		})
	}
}

func TestBuildConstraintAfterBlockCommentProtected(t *testing.T) {
	const header = "/* license */\n//go:build windows\n\n"
	const original = header + "// gobigo Time: Θ(1)\n\npackage demo\n"
	if matchFileOnOS(t, original, "linux") {
		t.Fatal("fixture must be excluded on Linux")
	}
	p := runPass(t, original)
	requireComplete(t, p)
	requireSkipped(t, p)
	requireDiscoveryAgreesWithStrip(t, original, false, reasonProtectedText, 1)

	clean := header + "package demo\n"
	p = runPass(t, clean+"// gobigo Time: Θ(1)\nfunc F() {}\n")
	requireComplete(t, p)
	requireStripped(t, p, clean+"func F() {}\n")
}
