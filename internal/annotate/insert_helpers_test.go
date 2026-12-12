package annotate_test

import (
	"bytes"
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These helpers drive the insertion pipeline over in-memory fixtures. Nothing here
// touches the file system, and the expected annotated bytes in each test are written
// out independently of the implementation, so a placement the implementation invents
// fails here rather than passing because the planner agreed with itself.

// discoverOne discovers one in-memory source at syntheticPath.
func discoverOne(t *testing.T, src string) (source.Snapshot, syntax.File) {
	t.Helper()
	snap := source.Snapshot{Path: syntheticPath, Data: []byte(src)}
	files := syntax.Discover([]source.Snapshot{snap})
	if len(files) != 1 {
		t.Fatalf("Discover returned %d files, want 1", len(files))
	}
	return snap, files[0]
}

// requireParsed fails the test unless the fixture parses completely.
func requireParsed(t *testing.T, file syntax.File) {
	t.Helper()
	if !file.Complete {
		t.Fatalf("fixture does not parse completely: %v", file.Diagnostics)
	}
}

// findNode returns the first discovered node satisfying pred, failing the test when
// none does.
func findNode(t *testing.T, file syntax.File, pred func(ast.Node) bool) *syntax.Node {
	t.Helper()
	for _, n := range file.Nodes {
		if pred(n.Node) {
			return n
		}
	}
	t.Fatalf("no discovered node satisfies the predicate")
	return nil
}

// findNodes returns every discovered node satisfying pred, in source order.
func findNodes(t *testing.T, file syntax.File, pred func(ast.Node) bool) []*syntax.Node {
	t.Helper()
	var out []*syntax.Node
	for _, n := range file.Nodes {
		if pred(n.Node) {
			out = append(out, n)
		}
	}
	return out
}

// funcNamed returns the function or method declaration named name.
func funcNamed(t *testing.T, file syntax.File, name string) *syntax.Node {
	t.Helper()
	return findNode(t, file, func(n ast.Node) bool {
		fd, ok := n.(*ast.FuncDecl)
		return ok && fd.Name.Name == name
	})
}

// declNamed returns the top-level var or const declaration whose first spec names
// name, failing the test when no such declaration exists.
func declNamed(t *testing.T, file syntax.File, name string) *syntax.Node {
	t.Helper()
	return findNode(t, file, func(n ast.Node) bool {
		gd, ok := n.(*ast.GenDecl)
		if !ok || (gd.Tok.String() != "var" && gd.Tok.String() != "const") {
			return false
		}
		vs, ok := gd.Specs[0].(*ast.ValueSpec)
		return ok && len(vs.Names) > 0 && vs.Names[0].Name == name
	})
}

// isKind returns a predicate matching discovered nodes whose ast node is of type T.
func isKind[T ast.Node](n ast.Node) bool {
	_, ok := n.(T)
	return ok
}

// compact is a statement annotation in the compact form.
func compact(fields ...annotate.Field) annotate.Annotation {
	return annotate.Annotation{Fields: fields}
}

// summary is a declaration annotation in the expanded form, closed by a separator.
func summary(fields ...annotate.Field) annotate.Annotation {
	return annotate.Annotation{Fields: fields, Block: true, Separator: true}
}

// blockAnnotation is a statement annotation in the expanded form, without a separator.
func blockAnnotation(fields ...annotate.Field) annotate.Annotation {
	return annotate.Annotation{Fields: fields, Block: true}
}

// runInsert inserts the requests into the snapshot and returns the result.
func runInsert(t *testing.T, snap source.Snapshot, file syntax.File, requests []annotate.Request) annotate.InsertResult {
	t.Helper()
	return annotate.Insert(snap, file, requests)
}

// requireInserted fails the test unless the result reports inserted.
func requireInserted(t *testing.T, res annotate.InsertResult) {
	t.Helper()
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
}

// requireAnnotated fails the test unless the result reports inserted and holds want.
// want is written out independently in each test: the expected bytes are the oracle,
// never the planner's own output.
func requireAnnotated(t *testing.T, res annotate.InsertResult, want string) {
	t.Helper()
	requireInserted(t, res)
	if got := string(res.Data); got != want {
		t.Errorf("annotated bytes =\n%q\nwant\n%q", got, want)
	}
}

// requireRoundTrip fails the test unless stripping the result restores the original
// bytes exactly and reports a stripped outcome.
func requireRoundTrip(t *testing.T, snap source.Snapshot, res annotate.InsertResult) {
	t.Helper()
	candidate := source.Snapshot{Path: snap.Path, Data: res.Data}
	files := syntax.Discover([]source.Snapshot{candidate})
	results := annotate.Strip([]source.Snapshot{candidate}, files)
	if len(results) != 1 {
		t.Fatalf("Strip returned %d results, want 1", len(results))
	}
	if results[0].Outcome != annotate.OutcomeStripped {
		t.Fatalf("strip Outcome = %v, want OutcomeStripped (reason %q)",
			results[0].Outcome, results[0].Ownership.Reason)
	}
	if !bytes.Equal(results[0].Data, snap.Data) {
		t.Errorf("stripped bytes =\n%q\nwant\n%q", results[0].Data, snap.Data)
	}
}

// requireNoPlacement fails the test unless the plan produced no placements.
func requireNoPlacement(t *testing.T, res annotate.InsertResult) {
	t.Helper()
	if len(res.Plan.Placements) != 0 {
		t.Errorf("placements = %d, want 0: %v", len(res.Plan.Placements), res.Plan.Placements)
	}
}

// requireSkipReason fails the test unless some skipped request's reason contains want.
func requireSkipReason(t *testing.T, res annotate.InsertResult, want string) {
	t.Helper()
	for _, s := range res.Plan.Skips {
		if strings.Contains(s.Reason, want) {
			return
		}
	}
	t.Errorf("no skip reason contains %q; skips = %d", want, len(res.Plan.Skips))
	for _, s := range res.Plan.Skips {
		t.Errorf("  skip: %s", s.Reason)
	}
}

// requireUnchangedBytes fails the test unless the result preserved every original byte.
func requireUnchangedBytes(t *testing.T, snap source.Snapshot, res annotate.InsertResult) {
	t.Helper()
	if !bytes.Equal(res.Data, snap.Data) {
		t.Errorf("bytes changed:\n got %q\nwant %q", res.Data, snap.Data)
	}
}
