package annotate_test

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// syntheticPath is the file identity used by in-memory fixtures. Nothing in the
// pipeline opens it; TestStripNeverTouchesTheFileSystem verifies that.
const syntheticPath = "/gobigo-fixture/demo.go"

// pass is one in-memory source taken through the whole read-only chain: syntax
// discovery, annotation ownership classification, and in-memory stripping.
type pass struct {
	// data is the source the chain was given.
	data []byte
	// file is the syntax discovery result.
	file syntax.File
	// ownership is the ownership classification.
	ownership annotate.Ownership
	// result is the stripping outcome.
	result annotate.Result
}

// snapshot returns one in-memory source snapshot at a named path. Nothing opens
// the path.
func snapshot(path, src string) source.Snapshot {
	return source.Snapshot{Path: path, Data: []byte(src)}
}

// runPass runs the chain over one source held in memory, without writing a file.
func runPass(t *testing.T, src string) pass {
	t.Helper()
	return runPassAt(t, syntheticPath, src)
}

// runPassAt runs the chain over one source at a named path.
func runPassAt(t *testing.T, path, src string) pass {
	t.Helper()
	snapshots := []source.Snapshot{{Path: path, Data: []byte(src)}}
	return runPassAll(t, snapshots...)
}

// runPassAll runs the chain over several snapshots, preserving their order.
func runPassAll(t *testing.T, snapshots ...source.Snapshot) pass {
	t.Helper()
	files := syntax.Discover(snapshots)
	if len(files) != len(snapshots) {
		t.Fatalf("Discover returned %d files, want %d", len(files), len(snapshots))
	}
	ownerships := annotate.Discover(snapshots, files)
	results := annotate.Strip(snapshots, files)
	if len(ownerships) != len(snapshots) || len(results) != len(snapshots) {
		t.Fatalf("chain returned %d ownerships and %d results for %d snapshots",
			len(ownerships), len(results), len(snapshots))
	}
	return pass{
		data:      snapshots[0].Data,
		file:      files[0],
		ownership: ownerships[0],
		result:    results[0],
	}
}

// requireComplete fails the test unless the fixture parsed without error.
func requireComplete(t *testing.T, p pass) {
	t.Helper()
	if !p.file.Complete {
		t.Fatalf("parse incomplete, diagnostics: %v", p.file.Diagnostics)
	}
}

// findingsOf returns the findings of one class, in source order.
func findingsOf(fs []annotate.Finding, class annotate.Class) []annotate.Finding {
	var out []annotate.Finding
	for _, f := range fs {
		if f.Class == class {
			out = append(out, f)
		}
	}
	return out
}

// formsOf returns the line forms of the findings of one class, in source order.
func formsOf(fs []annotate.Finding, class annotate.Class) []annotate.Form {
	findings := findingsOf(fs, class)
	out := make([]annotate.Form, 0, len(findings))
	for _, f := range findings {
		out = append(out, f.Form)
	}
	return out
}

// countClass returns how many findings carry one class.
func countClass(fs []annotate.Finding, class annotate.Class) int {
	return len(findingsOf(fs, class))
}

// requireStripped fails the test unless stripping reported a stripped, eligible
// result whose bytes equal want.
//
// want is written out independently in each test: the expected bytes are the
// oracle, never the implementation's own removal ranges.
func requireStripped(t *testing.T, p pass, want string) {
	t.Helper()
	if !p.ownership.Eligible {
		t.Fatalf("snapshot is ineligible: %s", p.ownership.Reason)
	}
	if p.result.Outcome != annotate.OutcomeStripped {
		t.Fatalf("Outcome = %v, want OutcomeStripped", p.result.Outcome)
	}
	if got := string(p.result.Data); got != want {
		t.Errorf("stripped bytes =\n%q\nwant\n%q", got, want)
	}
}

// requireUnchanged fails the test unless the result preserved every byte and
// reported the given outcome.
func requireUnchanged(t *testing.T, p pass, want annotate.Outcome) {
	t.Helper()
	if p.result.Outcome != want {
		t.Errorf("Outcome = %v, want %v (reason %q)", p.result.Outcome, want, p.ownership.Reason)
	}
	if string(p.result.Data) != string(p.data) {
		t.Errorf("bytes changed:\n got %q\nwant %q", p.result.Data, p.data)
	}
	if len(p.result.Removals) != 0 {
		t.Errorf("Removals = %v, want none", p.result.Removals)
	}
}

// requireNoFindings fails the test unless the classification is empty.
func requireNoFindings(t *testing.T, p pass) {
	t.Helper()
	if len(p.ownership.Findings) != 0 {
		t.Errorf("findings = %v, want none", p.ownership.Findings)
	}
}

// scanToken is one token of an executable token stream, without its source
// position.
type scanToken struct {
	// Kind is the token's kind.
	Kind token.Token
	// Lit is the token's literal text, empty for a keyword or operator.
	Lit string
}

// tokens returns the executable token stream of source, excluding comments and
// source positions. It is an independent comparison of what the code says, so a
// test never has to trust the implementation's own notion of what was removed.
func tokens(t *testing.T, src string) []scanToken {
	t.Helper()
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("fixture.go", 1, len(src)), []byte(src),
		func(token.Position, string) {}, 0)
	var out []scanToken
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		out = append(out, scanToken{Kind: tok, Lit: string(lit)})
	}
}

// requireSameTokens fails the test unless the executable token streams of the
// original and the stripped source are identical.
func requireSameTokens(t *testing.T, p pass) {
	t.Helper()
	before, after := tokens(t, string(p.data)), tokens(t, string(p.result.Data))
	if len(before) != len(after) {
		t.Fatalf("token streams hold %d and %d tokens\nbefore %v\nafter  %v",
			len(before), len(after), before, after)
	}
	for i := range before {
		if before[i].Kind != after[i].Kind || before[i].Lit != after[i].Lit {
			t.Errorf("token %d = %v %q, want %v %q", i, after[i].Kind, after[i].Lit,
				before[i].Kind, before[i].Lit)
		}
	}
}

// TestStripRoundTripsTheSpecificationExample verifies the worked example of the
// annotation specification: the annotated source strips back to the exact bytes
// the specification presents as the original.
//
// The expected bytes are the specification's own "before" fixture, written out
// here independently of any removal range the implementation computes.
func TestStripRoundTripsTheSpecificationExample(t *testing.T) {
	annotated, original := specAnnotated, specOriginal

	p := runPass(t, annotated)
	requireComplete(t, p)
	requireStripped(t, p, original)
	requireSameTokens(t, p)
	requireValidRemovals(t, p)
	requireOnlyAnnotationLinesRemoved(t, p)

	// One block unit plus four compact units, and no other classification. The
	// specification counts the block's eleven owned lines.
	if got := len(p.result.Removals); got != 5 {
		t.Errorf("Removals = %d, want 5 (one block and four compact lines)", got)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 15 {
		t.Errorf("owned findings = %d, want 15 (11 block lines and 4 compact lines)", got)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 0 {
		t.Errorf("malformed findings = %d, want 0", got)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 0 {
		t.Errorf("near-miss findings = %d, want 0", got)
	}

	// The documentation comment keeps its association: it still documents the
	// declaration, and no generated line joined it.
	want := "Sum adds every element of values and returns the total.\n"
	if got := docOf(t, string(p.result.Data), "Sum"); got != want {
		t.Errorf("documentation comment = %q, want %q", got, want)
	}
}

// TestStrippingIsIdempotent verifies that stripping source which has already been
// stripped produces identical bytes.
//
// The annotation-free snapshot holds no owned unit, so a second pass reports the
// file unchanged rather than removing anything else. This is the round-trip
// property the annotation lifecycle depends on: annotating and stripping an
// unchanged file restores its original bytes exactly.
func TestStrippingIsIdempotent(t *testing.T) {
	first := runPass(t, specAnnotated)
	requireComplete(t, first)
	requireStripped(t, first, specOriginal)

	second := runPass(t, string(first.result.Data))
	requireComplete(t, second)
	requireUnchanged(t, second, annotate.OutcomeUnchanged)
	requireNoFindings(t, second)

	if !bytes.Equal(first.result.Data, second.result.Data) {
		t.Errorf("a second pass changed the bytes:\n first  %q\n second %q",
			first.result.Data, second.result.Data)
	}

	// The result is the specification's own "before" fixture, byte for byte.
	if got := string(second.result.Data); got != specOriginal {
		t.Errorf("bytes after two passes =\n%q\nwant\n%q", got, specOriginal)
	}
}

// specAnnotated is the annotation specification's worked example: a summary block
// above a declaration and a compact annotation at each supported statement.
const specAnnotated = "package demo\n" +
	"\n" +
	"// gobigo:begin\n" +
	"// gobigo| Function: Sum\n" +
	"// gobigo| Input size: n = len(values)\n" +
	"// gobigo| Time (worst): Θ(n)\n" +
	"// gobigo| Iterations: n (total)\n" +
	"// gobigo| Additional space: Θ(1)\n" +
	"// gobigo| Output space: Θ(1)\n" +
	"// gobigo| Total space: Θ(n) (counting logical input storage)\n" +
	"// gobigo| Reason: the range loop body executes exactly n times.\n" +
	"// gobigo+ Each execution is Θ(1), so the traversal is Θ(n).\n" +
	"// gobigo:end:sep\n" +
	"\n" +
	"// Sum adds every element of values and returns the total.\n" +
	"func Sum(values []int) int {\n" +
	"\t// gobigo Time: Θ(1) | Additional space: Θ(1)\n" +
	"\ttotal := 0\n" +
	"\t// gobigo Time: Θ(n) | Iterations: n (total)\n" +
	"\tfor _, v := range values {\n" +
	"\t\t// gobigo Time: Θ(1) | Cumulative time: Θ(n) (total)\n" +
	"\t\ttotal += v\n" +
	"\t}\n" +
	"\t// gobigo Time: Θ(1) | Output space: Θ(1)\n" +
	"\treturn total\n" +
	"}\n"

// specOriginal is the source the specification presents as the original, and the
// independent oracle for stripping specAnnotated.
const specOriginal = "package demo\n" +
	"\n" +
	"// Sum adds every element of values and returns the total.\n" +
	"func Sum(values []int) int {\n" +
	"\ttotal := 0\n" +
	"\tfor _, v := range values {\n" +
	"\t\ttotal += v\n" +
	"\t}\n" +
	"\treturn total\n" +
	"}\n"

// requireValidRemovals fails the test unless the removal ranges are non-empty,
// inside the snapshot, ordered, and non-overlapping.
func requireValidRemovals(t *testing.T, p pass) {
	t.Helper()
	cursor := 0
	for i, r := range p.result.Removals {
		if !r.Valid(len(p.data)) {
			t.Errorf("Removals[%d] = [%d,%d) is not a valid range inside %d bytes",
				i, r.Start, r.End, len(p.data))
			continue
		}
		if r.Start < cursor {
			t.Errorf("Removals[%d] = [%d,%d) overlaps or precedes the range before it, which ends at %d",
				i, r.Start, r.End, cursor)
		}
		cursor = r.End
	}
}

// physicalLines splits source into its physical lines, dropping the empty
// element a final newline produces and any carriage return that terminates a
// line.
func physicalLines(src string) []string {
	lines := strings.Split(src, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// requireOnlyAnnotationLinesRemoved fails the test unless every physical line a
// removal range covers is a whole-line comment, with at most one blank line per
// range: the single separator an end:sep marker declares.
//
// This checks removal ranges against the source text directly, independently of
// how the implementation decided a line was owned.
func requireOnlyAnnotationLinesRemoved(t *testing.T, p pass) {
	t.Helper()
	for _, r := range p.result.Removals {
		blank := 0
		for _, text := range physicalLines(string(p.data)[r.Start:r.End]) {
			switch content := strings.TrimLeft(text, " \t"); {
			case content == "":
				blank++
			case !strings.HasPrefix(content, "//"):
				t.Errorf("removal range [%d,%d) covers the non-comment line %q", r.Start, r.End, text)
			}
		}
		if blank > 1 {
			t.Errorf("removal range [%d,%d) covers %d blank lines, want at most one declared separator",
				r.Start, r.End, blank)
		}
	}
}

// docOf returns the documentation comment the parser associates with the named
// function, rendered as Go renders it, or "" when the function has none.
//
// The association is read from a freshly parsed file rather than from anything
// the pipeline produced, so it is an independent check that no generated line
// became, or joined, a declaration's documentation.
func docOf(t *testing.T, src, name string) string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != name {
			continue
		}
		if fn.Doc == nil {
			return ""
		}
		return fn.Doc.Text()
	}
	t.Fatalf("no function named %q in the fixture", name)
	return ""
}
