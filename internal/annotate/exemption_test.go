package annotate_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/exemption"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These tests cover the one piece of developer source the annotation engine has to
// leave completely alone: the exemption directive of internal/exemption.
//
// A directive is the developer's own text. It is never an annotation, so ownership
// never classifies it, stripping never removes it, and — because it binds to the
// syntax on the line immediately below it — no generated line may be placed between
// it and what it excludes. Both halves are checked here against bytes written out
// independently of the implementation, and the binding itself is read back with the
// package that owns the directive grammar, so the two packages cannot drift apart.

// directiveBoth carries one directive at each documented granularity, in two
// separate declarations: one in the doc group of the first, and one on the line
// above a direct statement of the second. A declaration is excluded one way or the
// other, so the two granularities never share a declaration.
const directiveBoth = "package demo\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"//gobigo:skip-check the whole routine is required by the export contract\n" +
	"func Demo(n int) int {\n" +
	"\treturn external(n)\n" +
	"}\n" +
	"\n" +
	"// Save reports the sum.\n" +
	"func Save(n int) int {\n" +
	"\t//gobigo:skip-check the callee is outside this module\n" +
	"\ttotal := external(n)\n" +
	"\treturn total\n" +
	"}\n"

// directiveClean is the declaration-granularity fixture with no annotation at all.
const directiveClean = "package demo\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"//gobigo:skip-check the whole routine is required by the export contract\n" +
	"func Demo(n int) int {\n" +
	"\ttotal := external(n)\n" +
	"\treturn total\n" +
	"}\n"

// directiveAnnotated is directiveClean with a declaration summary inserted above the
// developer's documentation. The separator the end:sep marker declares keeps the
// generated group from merging into the doc group, so the directive stays attached
// to the declaration it excludes.
const directiveAnnotated = "package demo\n" +
	"\n" +
	"// gobigo:begin\n" +
	"// gobigo| Function: Demo\n" +
	"// gobigo| Time: Θ(n)\n" +
	"// gobigo:end:sep\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"//gobigo:skip-check the whole routine is required by the export contract\n" +
	"func Demo(n int) int {\n" +
	"\ttotal := external(n)\n" +
	"\treturn total\n" +
	"}\n"

// directiveStatements is the statement-granularity fixture: one direct statement
// carries a directive, and the statement after it carries none.
const directiveStatements = "package demo\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"func Demo(n int) int {\n" +
	"\t//gobigo:skip-check the callee is outside this module\n" +
	"\ttotal := external(n)\n" +
	"\tstep := total + 1\n" +
	"\treturn step\n" +
	"}\n"

// TestAValidDirectiveIsNotAnAnnotation verifies that a directive at either
// granularity produces no ownership finding at all.
//
// The directive begins with the reserved token, so a classifier that only looked for
// the token would read it as annotation-like and report a near-miss — telling the
// developer their directive is malformed when check accepts it. Ownership therefore
// asks the directive package what the comment is before it asks whether it is an
// annotation.
func TestAValidDirectiveIsNotAnAnnotation(t *testing.T) {
	p := runPass(t, directiveBoth)
	requireComplete(t, p)
	requireNoFindings(t, p)

	// Nothing is owned, so stripping has nothing to remove and preserves the bytes.
	requireUnchanged(t, p, annotate.OutcomeUnchanged)

	// The directives are still directives: the package that owns the grammar binds
	// both, and reports no problem with either.
	got := recognize(t, directiveBoth)
	if len(got.Problems) != 0 {
		t.Errorf("problems = %v, want none", got.Problems)
	}
	if len(got.Whole) != 1 {
		t.Errorf("whole declarations excluded = %d, want 1", len(got.Whole))
	}
	if len(got.Statements) != 1 {
		t.Errorf("statements excluded = %d, want 1", len(got.Statements))
	}
}

// TestADirectiveBindingSurvivesInsertionAndStrip verifies that annotating a
// declaration whose doc group carries a directive preserves both the directive's
// bytes and what it binds to.
//
// The summary is anchored above the whole leading comment group, so the directive
// stays inside the group the parser attaches to the declaration. Stripping then
// removes the generated unit and nothing else.
func TestADirectiveBindingSurvivesInsertionAndStrip(t *testing.T) {
	snap, file := discoverOne(t, directiveClean)
	requireParsed(t, file)
	original := append([]byte(nil), snap.Data...)

	res := runInsert(t, snap, file, []annotate.Request{{
		Target:     funcDeclNamed(t, file, "Demo"),
		Annotation: summary(field("Function", "Demo"), field("Time", "Θ(n)")),
	}})
	requireAnnotated(t, res, directiveAnnotated)
	requireRoundTrip(t, snap, res)

	got := recognize(t, string(res.Data))
	if len(got.Problems) != 0 {
		t.Errorf("problems after insertion = %v, want none", got.Problems)
	}
	requireWholeExclusion(t, got, "Demo", "the whole routine is required by the export contract")

	if string(original) != directiveClean {
		t.Errorf("the input snapshot was mutated:\n got %q\nwant %q", original, directiveClean)
	}
}

// TestARefreshPreservesADirective verifies the lifecycle over annotated source that
// carries a directive.
//
// Refresh strips what is there and re-inserts from a fresh discovery of the
// annotation-free snapshot. The directive survives the strip because it is not
// owned, and the replacement is anchored above the doc group again, so the binding
// is unchanged and the refresh is a no-op.
func TestARefreshPreservesADirective(t *testing.T) {
	snap, file := discoverOne(t, directiveAnnotated)
	requireParsed(t, file)
	original := append([]byte(nil), snap.Data...)

	result, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	requireRefreshUnchanged(t, result, directiveAnnotated)
	requireNoMutation(t, original, snap)

	got := recognize(t, string(result.Data))
	requireWholeExclusion(t, got, "Demo", "the whole routine is required by the export contract")
}

// TestAStatementDirectiveBlocksAnInsertionBetweenItAndItsTarget verifies the
// placement guard.
//
// A directive excludes the syntax on the line immediately below it, so a generated
// line placed there would separate the two and silently drop the exclusion. The
// request is skipped with a reason rather than forced, and the statement after it —
// which carries no directive — is still annotated.
func TestAStatementDirectiveBlocksAnInsertionBetweenItAndItsTarget(t *testing.T) {
	snap, file := discoverOne(t, directiveStatements)
	requireParsed(t, file)

	res := runInsert(t, snap, file, []annotate.Request{
		{
			Target:     statementNamed(t, file, "total"),
			Annotation: compact(field("Time", "Θ(1)")),
		},
		{
			Target:     statementNamed(t, file, "step"),
			Annotation: compact(field("Time", "Θ(1)")),
		},
	})
	requireInserted(t, res)

	if got := len(res.Plan.Placements); got != 1 {
		t.Errorf("placements = %d, want 1: %v", got, res.Plan.Placements)
	}
	if got := len(res.Plan.Skips); got != 1 {
		t.Errorf("skips = %d, want 1: %v", got, res.Plan.Skips)
	}
	requireSkipReason(t, res, "carries an exemption directive")

	// The annotated statement keeps the directive immediately above the one it
	// excludes: no generated line was placed between them.
	requireAnnotated(t, res, "package demo\n"+
		"\n"+
		"// Demo sums a range.\n"+
		"func Demo(n int) int {\n"+
		"\t//gobigo:skip-check the callee is outside this module\n"+
		"\ttotal := external(n)\n"+
		"\t// gobigo Time: Θ(1)\n"+
		"\tstep := total + 1\n"+
		"\treturn step\n"+
		"}\n")

	got := recognize(t, string(res.Data))
	if len(got.Problems) != 0 {
		t.Errorf("problems after insertion = %v, want none", got.Problems)
	}
	if len(got.Statements) != 1 {
		t.Fatalf("statements excluded = %d, want 1", len(got.Statements))
	}
	for _, excluded := range got.Statements {
		if excluded.Reason != "the callee is outside this module" {
			t.Errorf("exclusion reason = %q, want %q",
				excluded.Reason, "the callee is outside this module")
		}
	}
}

// TestADirectiveLookalikeIsPreservedAndBlocksNothing verifies the boundary of the
// guard from the other side.
//
// A comment that is directive-shaped but not a valid directive states no exclusion,
// so it is still annotation-like — reported as a near-miss and preserved rather
// than removed — and it guards nothing: a generated line may follow it.
func TestADirectiveLookalikeIsPreservedAndBlocksNothing(t *testing.T) {
	const lookalike = "package demo\n" +
		"\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\t//gobigo:skip-check\n" +
		"\ttotal := external(n)\n" +
		"\treturn total\n" +
		"}\n"

	p := runPass(t, lookalike)
	requireComplete(t, p)
	if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 1 {
		t.Errorf("near-miss findings = %d, want 1: %v", got, p.ownership.Findings)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
		t.Errorf("owned findings = %d, want 0: %v", got, p.ownership.Findings)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 0 {
		t.Errorf("malformed findings = %d, want 0: %v", got, p.ownership.Findings)
	}
	requireUnchanged(t, p, annotate.OutcomeUnchanged)

	snap, file := discoverOne(t, lookalike)
	requireParsed(t, file)
	res := runInsert(t, snap, file, []annotate.Request{{
		Target:     statementNamed(t, file, "total"),
		Annotation: compact(field("Time", "Θ(1)")),
	}})
	requireInserted(t, res)
	requireSkipAbsent(t, res, "exemption directive")
}

// TestADirectiveTextInsideAStringGuardsNothing verifies that the guard reads the
// parser's comments and never the bytes.
//
// The directive-shaped text below sits on a physical line of its own inside a raw
// string. A line scan would record it and refuse the placement that follows; a
// comment-driven guard does not, because the parser retained no comment there.
func TestADirectiveTextInsideAStringGuardsNothing(t *testing.T) {
	const inString = "package demo\n" +
		"\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\ttext := `first line\n" +
		"\t//gobigo:skip-check the callee is outside this module\n" +
		"\tlast line`\n" +
		"\ttotal := external(n)\n" +
		"\treturn total + len(text)\n" +
		"}\n"

	p := runPass(t, inString)
	requireComplete(t, p)
	requireNoFindings(t, p)

	snap, file := discoverOne(t, inString)
	requireParsed(t, file)
	res := runInsert(t, snap, file, []annotate.Request{{
		Target:     statementNamed(t, file, "total"),
		Annotation: compact(field("Time", "Θ(1)")),
	}})
	requireInserted(t, res)
	requireSkipAbsent(t, res, "exemption directive")

	// The directive grammar agrees: the raw string states no directive at all.
	if got := recognize(t, inString); !got.Empty() {
		t.Errorf("recognition = %+v, want empty", got)
	}
}

// recognize reads one source's directives with the package that owns the grammar.
func recognize(t *testing.T, src string) exemption.Result {
	t.Helper()
	snap := source.Snapshot{Path: syntheticPath, Data: []byte(src)}
	files := syntax.Discover([]source.Snapshot{snap})
	if len(files) != 1 {
		t.Fatalf("Discover returned %d files, want 1", len(files))
	}
	return exemption.Recognize(snap, files[0])
}

// requireWholeExclusion fails the test unless exactly one declaration is excluded
// and it is the named one, carrying want as its reason, with no problems reported.
func requireWholeExclusion(t *testing.T, got exemption.Result, name, reason string) {
	t.Helper()
	if len(got.Problems) != 0 {
		t.Fatalf("problems = %v, want none", got.Problems)
	}
	if len(got.Whole) != 1 {
		t.Fatalf("whole declarations excluded = %d, want 1", len(got.Whole))
	}
	for decl, found := range got.Whole {
		if decl.Name.Name != name {
			t.Errorf("excluded declaration = %q, want %q", decl.Name.Name, name)
			continue
		}
		if found.Reason != reason {
			t.Errorf("exclusion reason = %q, want %q", found.Reason, reason)
		}
	}
}

// requireSkipAbsent fails the test unless no skipped request carries want as part of
// its reason.
func requireSkipAbsent(t *testing.T, res annotate.InsertResult, want string) {
	t.Helper()
	for _, s := range res.Plan.Skips {
		if strings.Contains(s.Reason, want) {
			t.Errorf("a request was skipped for the directive guard: %s", s.Reason)
		}
	}
}
