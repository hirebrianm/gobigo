package annotate_test

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These tests verify the transformation-safety guarantees of specification
// section 7: a snapshot that is not eligible, or a request that cannot be placed
// safely, returns the original bytes with an explicit refusal or skip rather than
// a corrupted or duplicated result. Each assertion names the outcome and the
// reason the implementation must report.

const safetySrc = "package demo\n" +
	"\n" +
	"func F() int {\n" +
	"\treturn 1\n" +
	"}\n"

// TestInsertRejectsUnpairedSnapshot verifies that a discovery result paired with
// a different snapshot is refused before any AST position is trusted.
func TestInsertRejectsUnpairedSnapshot(t *testing.T) {
	snap, file := discoverOne(t, safetySrc)
	requireParsed(t, file)

	// The same bytes under a different path: the pairing check comes first, so the
	// digest is never reached.
	other := source.Snapshot{Path: syntheticPath + ".other", Data: snap.Data}
	res := annotate.Insert(other, file, nil)

	if res.Outcome != annotate.OutcomeRefused {
		t.Fatalf("Outcome = %v, want OutcomeRefused", res.Outcome)
	}
	if !strings.Contains(res.Reason, "no matching syntax discovery result") {
		t.Errorf("Reason = %q, want it to report the unpaired snapshot", res.Reason)
	}
	requireUnchangedBytes(t, snap, res)
}

// TestInsertRejectsStaleSnapshot verifies that a discovery result not discovered
// from the snapshot's exact bytes is refused as stale.
func TestInsertRejectsStaleSnapshot(t *testing.T) {
	snap, file := discoverOne(t, safetySrc)
	requireParsed(t, file)

	// The same path with different bytes: paired, but the digest no longer matches.
	stale := source.Snapshot{Path: syntheticPath, Data: append([]byte(nil), snap.Data...)}
	stale.Data = append(stale.Data, "// a later edit\n"...)
	res := annotate.Insert(stale, file, nil)

	if res.Outcome != annotate.OutcomeRefused {
		t.Fatalf("Outcome = %v, want OutcomeRefused", res.Outcome)
	}
	if !strings.Contains(res.Reason, "stale") {
		t.Errorf("Reason = %q, want it to report the stale result", res.Reason)
	}
	requireUnchangedBytes(t, stale, res)
}

// TestInsertRejectsIncompleteSyntax verifies that a snapshot whose parse did not
// complete is refused whole, because comment ownership cannot be decided from a
// partial syntax analysis.
func TestInsertRejectsIncompleteSyntax(t *testing.T) {
	// An unbalanced brace: the parser recovers but marks the file incomplete.
	src := "package demo\n\nfunc F() int {\n\treturn 1\n"
	snap, file := discoverOne(t, src)
	if file.Complete {
		t.Fatal("the incomplete fixture parsed as complete")
	}

	res := annotate.Insert(snap, file, nil)
	if res.Outcome != annotate.OutcomeRefused {
		t.Fatalf("Outcome = %v, want OutcomeRefused", res.Outcome)
	}
	if !strings.Contains(res.Reason, "does not parse completely") {
		t.Errorf("Reason = %q, want it to report the incomplete parse", res.Reason)
	}
	requireUnchangedBytes(t, snap, res)
}

// TestInsertRejectsMalformedExisting verifies that a malformed annotation region
// keeps the whole-file refusal behavior: the file is not annotated and every byte
// is preserved.
func TestInsertRejectsMalformedExisting(t *testing.T) {
	// A block that opens but never closes: a structural defect, not a near-miss.
	src := "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: G\n" +
		"// gobigo| Time: Θ(1)\n" +
		"\n" +
		"func G() {}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	res := annotate.Insert(snap, file, nil)
	if res.Outcome != annotate.OutcomeRefused {
		t.Fatalf("Outcome = %v, want OutcomeRefused", res.Outcome)
	}
	requireUnchangedBytes(t, snap, res)
}

// TestInsertRefusesAlreadyAnnotated verifies that a snapshot already holding owned
// annotations is refused rather than duplicated, and reapplying insertion never
// accumulates annotations.
func TestInsertRefusesAlreadyAnnotated(t *testing.T) {
	src := "package demo\n" +
		"\n" +
		"func F() int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	reqs := []annotate.Request{{
		Target:     findNode(t, file, isKind[*ast.AssignStmt]),
		Annotation: compact(field("Time", "Θ(1)")),
	}}

	// First insertion succeeds.
	first := annotate.Insert(snap, file, reqs)
	requireInserted(t, first)

	// Reinserting into the annotated bytes is refused, not accumulated.
	annotatedSnap := source.Snapshot{Path: syntheticPath, Data: first.Data}
	annotatedFiles := syntax.Discover([]source.Snapshot{annotatedSnap})
	second := annotate.Insert(annotatedSnap, annotatedFiles[0], reqs)
	if second.Outcome != annotate.OutcomeRefused {
		t.Fatalf("reinsert Outcome = %v, want OutcomeRefused", second.Outcome)
	}
	if !strings.Contains(second.Reason, "already holds owned annotations") {
		t.Errorf("Reason = %q, want it to report the existing annotations", second.Reason)
	}
	// No accumulation: the bytes are exactly the first annotated result.
	if !bytes.Equal(second.Data, first.Data) {
		t.Errorf("reinsertion changed the bytes:\n got %q\nwant %q", second.Data, first.Data)
	}
	if got := strings.Count(string(second.Data), "// gobigo"); got != strings.Count(string(first.Data), "// gobigo") {
		t.Errorf("annotation count changed on reinsertion: %d vs %d", got, strings.Count(string(first.Data), "// gobigo"))
	}
}

// TestInsertSkipsForeignTarget verifies that a target node from a different
// discovery result is skipped, not placed: a node from another result must never
// be interpreted against these bytes.
func TestInsertSkipsForeignTarget(t *testing.T) {
	snap, file := discoverOne(t, safetySrc)
	requireParsed(t, file)

	// Discover a second, different source and take a node from it.
	otherSnap := source.Snapshot{Path: syntheticPath, Data: []byte("package other\n\nfunc G() {}\n")}
	otherFiles := syntax.Discover([]source.Snapshot{otherSnap})
	foreign := findNode(t, otherFiles[0], isKind[*ast.FuncDecl])

	res := annotate.Insert(snap, file, []annotate.Request{{
		Target:     foreign,
		Annotation: summary(field("Function", "G"), field("Time", "Θ(1)")),
	}})

	if res.Outcome != annotate.OutcomeNoChange {
		t.Fatalf("Outcome = %v, want OutcomeNoChange", res.Outcome)
	}
	requireNoPlacement(t, res)
	requireSkipReason(t, res, "does not belong to this syntax discovery result")
	requireUnchangedBytes(t, snap, res)
}

// TestInsertSkipsNilTarget verifies that a request carrying no usable target is
// skipped with an explanation rather than forced.
func TestInsertSkipsNilTarget(t *testing.T) {
	snap, file := discoverOne(t, safetySrc)
	requireParsed(t, file)

	res := annotate.Insert(snap, file, []annotate.Request{{
		Target:     nil,
		Annotation: compact(field("Time", "Θ(1)")),
	}})

	if res.Outcome != annotate.OutcomeNoChange {
		t.Fatalf("Outcome = %v, want OutcomeNoChange", res.Outcome)
	}
	requireNoPlacement(t, res)
	requireSkipReason(t, res, "no target node")
	requireUnchangedBytes(t, snap, res)
}

// TestInsertSkipsDuplicateTargetAndNeverDuplicates verifies that a second request
// for a target already annotated is skipped, so one target never receives two
// annotations.
func TestInsertSkipsDuplicateTargetAndNeverDuplicates(t *testing.T) {
	src := "package demo\n" +
		"\n" +
		"func F() int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	target := funcNamed(t, file, "F")
	ann := summary(field("Function", "F"), field("Time", "Θ(1)"))
	res := annotate.Insert(snap, file, []annotate.Request{
		{Target: target, Annotation: ann},
		{Target: target, Annotation: ann},
	})

	// Exactly one placement and one duplicate skip.
	if len(res.Plan.Placements) != 1 {
		t.Errorf("placements = %d, want 1", len(res.Plan.Placements))
	}
	requireSkipReason(t, res, "already the subject of another request")

	// The annotated bytes hold exactly one annotation block.
	requireInserted(t, res)
	if got := strings.Count(string(res.Data), "// gobigo:begin"); got != 1 {
		t.Errorf("annotation blocks = %d, want 1", got)
	}
	requireRoundTrip(t, snap, res)
}

// TestInsertDeterministicOutput verifies that identical clean inputs and requests
// produce identical bytes, and that request order does not change the result.
func TestInsertDeterministicOutput(t *testing.T) {
	src := "package demo\n" +
		"\n" +
		"func F() int {\n" +
		"\ta := 1\n" +
		"\tb := 2\n" +
		"\tc := a + b\n" +
		"\treturn c\n" +
		"}\n"

	build := func(file syntax.File) []annotate.Request {
		var reqs []annotate.Request
		for _, n := range findNodes(t, file, isKind[*ast.AssignStmt]) {
			reqs = append(reqs, annotate.Request{Target: n, Annotation: compact(field("Time", "Θ(1)"))})
		}
		return reqs
	}

	snap, file := discoverOne(t, src)
	requireParsed(t, file)
	reqs := build(file)

	first := annotate.Insert(snap, file, reqs)
	second := annotate.Insert(snap, file, reqs)
	requireInserted(t, first)
	if !bytes.Equal(first.Data, second.Data) {
		t.Errorf("repeated insertion differs:\n first %q\nsecond %q", first.Data, second.Data)
	}

	// Reversed request order: the plan is ordered by offset, so the bytes match.
	reversed := make([]annotate.Request, len(reqs))
	for i, r := range reqs {
		reversed[len(reqs)-1-i] = r
	}
	other := annotate.Insert(snap, file, reversed)
	requireInserted(t, other)
	if !bytes.Equal(first.Data, other.Data) {
		t.Errorf("request order changed the result:\n ordered %q\nreversed %q", first.Data, other.Data)
	}
}

// TestInsertDoesNotMutateInput verifies that insertion never mutates the snapshot's
// bytes: the input slice is preserved exactly and the result is a fresh allocation.
func TestInsertDoesNotMutateInput(t *testing.T) {
	src := "package demo\n" +
		"\n" +
		"func F() int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	original := append([]byte(nil), snap.Data...)
	res := annotate.Insert(snap, file, []annotate.Request{{
		Target:     findNode(t, file, isKind[*ast.AssignStmt]),
		Annotation: compact(field("Time", "Θ(1)")),
	}})
	requireInserted(t, res)

	if !bytes.Equal(snap.Data, original) {
		t.Errorf("the input snapshot was mutated:\n got %q\nwant %q", snap.Data, original)
	}
	// The result is a distinct allocation, safe to retain or modify.
	if &res.Data[0] == &snap.Data[0] {
		t.Error("the result shares the input's backing array")
	}
}

// TestInsertPreservesDeveloperComments verifies that developer comments and their
// associations survive insertion, checked independently with go/parser.
func TestInsertPreservesDeveloperComments(t *testing.T) {
	src := "package demo\n" +
		"\n" +
		"// F computes a value. It is developer documentation.\n" +
		"func F() int { // trailing note\n" +
		"\ttotal := 0 // inner note\n" +
		"\treturn total\n" +
		"}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	res := annotate.Insert(snap, file, []annotate.Request{{
		Target:     funcNamed(t, file, "F"),
		Annotation: summary(field("Function", "F"), field("Time", "Θ(1)")),
	}})
	requireInserted(t, res)

	// Every developer comment is still present in the annotated bytes.
	for _, want := range []string{"// F computes a value. It is developer documentation.", "// trailing note", "// inner note"} {
		if !strings.Contains(string(res.Data), want) {
			t.Errorf("the developer comment %q was lost", want)
		}
	}

	// Independent parse: the annotated candidate is a complete Go file.
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "candidate.go", res.Data, parser.ParseComments); err != nil {
		t.Fatalf("the annotated candidate does not parse: %v", err)
	}
	requireRoundTrip(t, snap, res)
}

// TestInsertPreservesBuildConstraint verifies that the protected build-constraint
// header is byte-identical after insertion and still parses as a build constraint.
func TestInsertPreservesBuildConstraint(t *testing.T) {
	src := "//go:build linux\n" +
		"\n" +
		"package demo\n" +
		"\n" +
		"func F() int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	res := annotate.Insert(snap, file, []annotate.Request{{
		Target:     findNode(t, file, isKind[*ast.AssignStmt]),
		Annotation: compact(field("Time", "Θ(1)")),
	}})
	requireInserted(t, res)

	// The bytes above the package clause are unchanged.
	pkgIndex := bytes.Index(snap.Data, []byte("package"))
	candPkg := bytes.Index(res.Data, []byte("package"))
	if !bytes.Equal(snap.Data[:pkgIndex], res.Data[:candPkg]) {
		t.Errorf("the build-constraint header changed:\n got %q\nwant %q", res.Data[:candPkg], snap.Data[:pkgIndex])
	}
	if !strings.HasPrefix(string(res.Data), "//go:build linux\n") {
		t.Errorf("the constraint no longer leads the file: %q", res.Data[:40])
	}
	requireRoundTrip(t, snap, res)
}

// TestInsertPreservesCgoPreamble verifies that a cgo preamble is left intact while
// a function elsewhere in the file is annotated.
func TestInsertPreservesCgoPreamble(t *testing.T) {
	src := "package demo\n" +
		"\n" +
		"// #include <stdio.h>\n" +
		"import \"C\"\n" +
		"\n" +
		"func F() int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	res := annotate.Insert(snap, file, []annotate.Request{{
		Target:     findNode(t, file, isKind[*ast.AssignStmt]),
		Annotation: compact(field("Time", "Θ(1)")),
	}})
	requireInserted(t, res)

	// The cgo preamble and its import are preserved verbatim and adjacent.
	if !strings.Contains(string(res.Data), "// #include <stdio.h>\nimport \"C\"\n") {
		t.Errorf("the cgo preamble was disturbed:\n%q", res.Data)
	}
	requireRoundTrip(t, snap, res)
}

// TestInsertStripRestoresExactly verifies the exact insertion/strip restoration:
// the annotated bytes strip back to the original bytes with no residue.
func TestInsertStripRestoresExactly(t *testing.T) {
	src := "package demo\n" +
		"\n" +
		"// F computes a value.\n" +
		"func F(n int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor i := 0; i < n; i++ {\n" +
		"\t\ttotal += i\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	reqs := []annotate.Request{
		{Target: funcNamed(t, file, "F"), Annotation: summary(field("Function", "F"), field("Input size", "n"), field("Time", "Θ(n)"))},
		{Target: findNode(t, file, isKind[*ast.ForStmt]), Annotation: compact(field("Iterations", "n (total)"), field("Time", "Θ(n)"))},
	}
	res := annotate.Insert(snap, file, reqs)
	requireInserted(t, res)
	requireRoundTrip(t, snap, res)

	// No gobigo token survives stripping.
	candidate := source.Snapshot{Path: snap.Path, Data: res.Data}
	files := syntax.Discover([]source.Snapshot{candidate})
	stripped := annotate.Strip([]source.Snapshot{candidate}, files)
	if bytes.Contains(stripped[0].Data, []byte("gobigo")) {
		t.Errorf("stripping left owned text behind: %q", stripped[0].Data)
	}
	if !bytes.Equal(stripped[0].Data, snap.Data) {
		t.Errorf("stripped bytes differ from the original:\n got %q\nwant %q", stripped[0].Data, snap.Data)
	}
}

// TestPlanRejectsInvalidRange verifies that a target whose source range is invalid
// is skipped: no physical position can be established, so it is never placed.
func TestPlanRejectsInvalidRange(t *testing.T) {
	snap, file := discoverOne(t, safetySrc)
	requireParsed(t, file)

	// Append a member node whose range the syntax tree never established. The
	// membership check passes, so the invalid-range check is the one that must fire.
	invalid := &syntax.Node{
		Node:  &ast.ReturnStmt{},
		Range: syntax.Range{}, // invalid: zero positions
	}
	file.Nodes = append(file.Nodes, invalid)

	res := annotate.Insert(snap, file, []annotate.Request{{
		Target:     invalid,
		Annotation: compact(field("Time", "Θ(1)")),
	}})

	if res.Outcome != annotate.OutcomeNoChange {
		t.Fatalf("Outcome = %v, want OutcomeNoChange", res.Outcome)
	}
	requireNoPlacement(t, res)
	requireSkipReason(t, res, "source range is invalid")
	requireUnchangedBytes(t, snap, res)
}
