package annotate_test

import (
	"bytes"
	"errors"
	"go/ast"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These helpers drive the refresh lifecycle over in-memory fixtures. Nothing here
// touches the file system, and every expected refreshed byte string in the tests is
// written out independently of the implementation, so a placement or a byte the
// implementation invents fails here rather than passing because the pipeline agreed
// with itself.
//
// The complexity values are fixture data. Nothing in this file calculates a
// complexity class, which specification section 4.4 assigns to the future analysis
// engine rather than to the lifecycle.

// errProvider is the failure a request provider reports in the failure tests.
var errProvider = errors.New("analysis could not resolve the callee")

// The three forms of one statement-level fixture, shared so the representation and
// duplicate tests differ only in the annotations they hold.

// refreshStatementClean is the statement fixture with no annotation at all.
const refreshStatementClean = "package demo\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"func Demo(n int) int {\n" +
	"\ttotal := 0\n" +
	"\treturn total\n" +
	"}\n"

// refreshStatementCompact holds one compact statement annotation.
const refreshStatementCompact = "package demo\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"func Demo(n int) int {\n" +
	"\t// gobigo Time: Θ(1)\n" +
	"\ttotal := 0\n" +
	"\treturn total\n" +
	"}\n"

// refreshStatementDuplicated holds the same valid compact annotation twice, the
// state a manual duplication leaves behind.
const refreshStatementDuplicated = "package demo\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"func Demo(n int) int {\n" +
	"\t// gobigo Time: Θ(1)\n" +
	"\t// gobigo Time: Θ(1)\n" +
	"\ttotal := 0\n" +
	"\treturn total\n" +
	"}\n"

// cleanRequester returns the provider used throughout the refresh tests: it requests
// one function summary for the Demo declaration and, for each name supplied, one
// compact statement annotation for the assignment declaring that variable. Both
// targets are looked up in the clean snapshot's own discovery result, which is the
// requirement under test.
func cleanRequester(t *testing.T, time string, statements ...string) func(syntax.File) ([]annotate.Request, error) {
	return func(clean syntax.File) ([]annotate.Request, error) {
		reqs := []annotate.Request{{
			Target:     funcDeclNamed(t, clean, "Demo"),
			Annotation: summary(field("Function", "Demo"), field("Time", time)),
		}}
		for _, stmt := range statements {
			reqs = append(reqs, annotate.Request{
				Target:     statementNamed(t, clean, stmt),
				Annotation: compact(field("Time", "Θ(1)")),
			})
		}
		return reqs, nil
	}
}

// statementNamed returns the first discovered short variable declaration or
// assignment whose left-hand side declares the variable named name, so a test can
// target a specific statement by the variable it defines.
//
// A missing target fails the test rather than returning nil. A nil target is a
// request the planner skips, so a fixture that looked up the wrong name would report
// "no request produced a safe placement" and quietly test nothing.
func statementNamed(t *testing.T, file syntax.File, name string) *syntax.Node {
	t.Helper()
	node := findNode(t, file, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return false
		}
		for _, lhs := range assign.Lhs {
			if ident, ok := lhs.(*ast.Ident); ok && ident.Name == name {
				return true
			}
		}
		return false
	})
	if node == nil {
		t.Fatalf("no discovered assignment declares the variable %q", name)
	}
	return node
}

// funcDeclNamed returns the function declaration named name, failing the test when
// the fixture has none, for the same reason statementNamed does.
func funcDeclNamed(t *testing.T, file syntax.File, name string) *syntax.Node {
	t.Helper()
	node := funcNamed(t, file, name)
	if node == nil {
		t.Fatalf("no discovered function declaration is named %q", name)
	}
	return node
}

// refresh runs the lifecycle over one in-memory fixture, failing the test when the
// provider is not callable.
func refresh(t *testing.T, snap source.Snapshot, file syntax.File,
	provider func(syntax.File) ([]annotate.Request, error)) (annotate.RefreshResult, error) {
	t.Helper()
	result, err := annotate.Refresh(snap, file, provider)
	if err != nil {
		t.Fatalf("Refresh returned an error: %v", err)
	}
	return result, nil
}

// requireRefreshed fails the test unless the refresh changed the source and produced
// want. want is written out independently in each test.
//
// Only Changed and the bytes are asserted here. Which half of the transformation
// reports the change depends on the fixture — annotating clean source leaves the
// removal half OutcomeUnchanged — so a test that cares about the dispositions
// asserts them itself.
func requireRefreshed(t *testing.T, result annotate.RefreshResult, want string) {
	t.Helper()
	if !result.Changed() {
		t.Fatalf("Changed() = false, want true (outcome %v, insert %v, reason %q)",
			result.Outcome, result.Insert, result.Reason)
	}
	if got := string(result.Data); got != want {
		t.Errorf("refreshed bytes =\n%q\nwant\n%q", got, want)
	}
}

// requireRefreshUnchanged fails the test unless the refresh reported no change and
// preserved the input bytes exactly.
func requireRefreshUnchanged(t *testing.T, result annotate.RefreshResult, want string) {
	t.Helper()
	if result.Changed() {
		t.Errorf("Changed() = true, want false (outcome %v, insert %v, reason %q)",
			result.Outcome, result.Insert, result.Reason)
	}
	if result.Outcome != annotate.OutcomeUnchanged || result.Insert != annotate.OutcomeNoChange {
		t.Errorf("outcome = %v/%v, want OutcomeUnchanged/OutcomeNoChange", result.Outcome, result.Insert)
	}
	if got := string(result.Data); got != want {
		t.Errorf("refreshed bytes =\n%q\nwant\n%q", got, want)
	}
}

// requireNoMutation fails the test unless the input snapshot's bytes were left
// exactly as they were before the call, so a snapshot a caller still holds is never
// altered by the lifecycle.
//
// The two arguments are a copy of the input taken before the call and the input
// itself afterwards; the refreshed result is not compared here, because it is
// expected to differ.
func requireNoMutation(t *testing.T, before []byte, snap source.Snapshot) {
	t.Helper()
	if !bytes.Equal(snap.Data, before) {
		t.Errorf("input snapshot was mutated:\n got %q\nwant %q", snap.Data, before)
	}
}

// requireRefreshRestoresClean strips the refreshed bytes and fails the test unless
// they restore the current clean source exactly. This is the reversibility guarantee
// read against the clean snapshot rather than the annotated original.
func requireRefreshRestoresClean(t *testing.T, clean string, refreshed []byte) {
	t.Helper()
	candidate := source.Snapshot{Path: syntheticPath, Data: refreshed}
	files := syntax.Discover([]source.Snapshot{candidate})
	results := annotate.Strip([]source.Snapshot{candidate}, files)
	if len(results) != 1 {
		t.Fatalf("Strip returned %d results, want 1", len(results))
	}
	if results[0].Outcome != annotate.OutcomeStripped {
		t.Fatalf("strip Outcome = %v, want OutcomeStripped (reason %q)",
			results[0].Outcome, results[0].Ownership.Reason)
	}
	if got := string(results[0].Data); got != clean {
		t.Errorf("stripped bytes =\n%q\nwant\n%q", got, clean)
	}
}
