package annotate_test

import (
	"bytes"
	"go/ast"
	"go/format"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
)

// These tests reproduce and pin finding 4: the specification's FMT-1 guarantee
// that a gofmt-clean snapshot yields a gofmt-clean annotated candidate.
//
// The oracle is the standard library's formatting facility, applied to the result.
// The implementation never replaces bytes with formatter output, so a candidate that
// is not stable is a defect the test must catch, not something to be repaired here.
//
// The project's QA convention is `gofmt -s -l`, which is `format.Source` plus the
// simplifier. Simplification rewrites expression tokens — a redundant type in a
// composite literal, an index loop over a range, a slice expression — and never reads
// a comment, so the two oracles agree for a transformation that only adds whole
// comment lines and one blank line. The equivalence was confirmed against the real
// `gofmt -s` binary over every fixture here; see the milestone evidence logs.

// alignedTrailing is the assignment's reproduction: originally gofmt-clean source
// whose two assignments carry trailing comments gofmt aligns into one run.
const alignedTrailing = "package p\n\nfunc F() {\n\tx := 1      // short\n\tlonger := 2 // long\n\t_, _ = x, longer\n}\n"

// runTrailing extends the reproduction to a run of three aligned trailing comments,
// so the rule is pinned for an insertion anywhere inside a longer run and not only
// between the first pair.
const runTrailing = "package p\n\nfunc F() {\n\tx := 1       // a\n\tlonger := 2  // b\n\tlongest := 3 // c\n\t_, _, _ = x, longer, longest\n}\n"

// gofmtStable reports whether the standard library's formatter leaves the bytes
// unchanged.
func gofmtStable(data []byte) bool {
	out, err := format.Source(data)
	return err == nil && bytes.Equal(out, data)
}

// requireGofmtClean fails the test unless the standard library's formatter leaves the
// bytes unchanged.
func requireGofmtClean(t *testing.T, data []byte, what string) {
	t.Helper()
	if gofmtStable(data) {
		return
	}
	out, err := format.Source(data)
	if err != nil {
		t.Fatalf("%s does not format: %v", what, err)
	}
	t.Errorf("%s is not gofmt-clean:\n got:\n%s\nwant:\n%s", what, data, out)
}

// TestInsertPreservesGofmtStability is the positive case: an originally gofmt-clean
// snapshot annotated at every statement yields a candidate the formatter leaves
// unchanged, and still strips back to the original bytes.
func TestInsertPreservesGofmtStability(t *testing.T) {
	snap, file := discoverOne(t, alignedTrailing)
	requireParsed(t, file)
	requireGofmtClean(t, snap.Data, "original")

	targets := findNodes(t, file, isKind[*ast.AssignStmt])
	if len(targets) != 3 {
		t.Fatalf("fixture holds %d assignment targets, want 3", len(targets))
	}
	requests := make([]annotate.Request, 0, len(targets))
	for _, target := range targets {
		requests = append(requests, annotate.Request{
			Target:     target,
			Annotation: compact(field("Time", "O(1)")),
		})
	}

	res := runInsert(t, snap, file, requests)
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
	// The bytes are written out independently: the alignment run keeps the padding
	// gofmt chose, the two safe placements land, and only the placement that would
	// split the run is skipped. A conservative rule that dropped every request would
	// pass a stability check alone, so the counts and the bytes are pinned here.
	requireAnnotated(t, res, "package p\n\nfunc F() {\n\t// gobigo Time: O(1)\n\tx := 1      // short\n"+
		"\tlonger := 2 // long\n\t// gobigo Time: O(1)\n\t_, _ = x, longer\n}\n")
	if len(res.Plan.Placements) != 2 {
		t.Errorf("placements = %d, want 2: the two safe placements must survive the skip",
			len(res.Plan.Placements))
	}
	if len(res.Plan.Skips) != 1 {
		t.Errorf("skips = %d, want 1: only the run-splitting placement is unsafe", len(res.Plan.Skips))
	}
	requireSkipReason(t, res, "gofmt")
	requireGofmtClean(t, res.Data, "annotated candidate")
	requireRoundTrip(t, snap, res)
}

// TestInsertPreservesGofmtStabilityAcrossALongerRun pins the rule for an insertion
// anywhere inside a longer alignment run: the run is left untouched, and both of the
// placements that would split it are skipped while the two that do not still land.
func TestInsertPreservesGofmtStabilityAcrossALongerRun(t *testing.T) {
	snap, file := discoverOne(t, runTrailing)
	requireParsed(t, file)
	requireGofmtClean(t, snap.Data, "original")

	targets := findNodes(t, file, isKind[*ast.AssignStmt])
	if len(targets) != 4 {
		t.Fatalf("fixture holds %d assignment targets, want 4", len(targets))
	}
	requests := make([]annotate.Request, 0, len(targets))
	for _, target := range targets {
		requests = append(requests, annotate.Request{
			Target:     target,
			Annotation: compact(field("Time", "O(1)")),
		})
	}

	res := runInsert(t, snap, file, requests)
	requireAnnotated(t, res, "package p\n\nfunc F() {\n\t// gobigo Time: O(1)\n\tx := 1       // a\n"+
		"\tlonger := 2  // b\n\tlongest := 3 // c\n\t// gobigo Time: O(1)\n"+
		"\t_, _, _ = x, longer, longest\n}\n")
	if len(res.Plan.Placements) != 2 || len(res.Plan.Skips) != 2 {
		t.Errorf("placements = %d, skips = %d, want 2 and 2",
			len(res.Plan.Placements), len(res.Plan.Skips))
	}
	requireGofmtClean(t, res.Data, "annotated candidate")
	requireRoundTrip(t, snap, res)
}

// TestInsertSkipsPlacementBreakingTrailingCommentAlignment is the negative case: the
// one insertion that would split a run of aligned trailing comments is skipped with an
// actionable explanation, and the remaining safe placements still land.
func TestInsertSkipsPlacementBreakingTrailingCommentAlignment(t *testing.T) {
	snap, file := discoverOne(t, alignedTrailing)
	requireParsed(t, file)

	// The middle assignment is the one whose preceding and following lines both
	// carry a trailing comment, so an insertion there splits the alignment run.
	middle := findNodes(t, file, isKind[*ast.AssignStmt])[1]

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: middle, Annotation: compact(field("Time", "O(1)"))},
	})
	if len(res.Plan.Placements) != 0 {
		t.Errorf("placements = %d, want 0: the insertion would interrupt trailing-comment alignment",
			len(res.Plan.Placements))
	}
	requireSkipReason(t, res, "gofmt")
}

// TestInsertGofmtStabilityAcrossForms checks the guarantee for the expanded forms as
// well as the compact one: a block summary and its generated separator must not
// disturb formatting either.
func TestInsertGofmtStabilityAcrossForms(t *testing.T) {
	src := "package p\n\n// F does something.\nfunc F() {\n\tvar x = 1\n\t_ = x\n\treturn\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)
	requireGofmtClean(t, snap.Data, "original")

	decl := nodeWhere(t, file, isDeclStmt)
	stmt := nodeWhere(t, file, isAssign)

	res := runInsert(t, snap, file, []annotate.Request{
		{Target: decl, Annotation: summary(field("Time", "O(1)"))},
		{Target: stmt, Annotation: blockAnnotation(field("Time", "O(1)"))},
	})
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
	if len(res.Plan.Placements) != 2 {
		t.Errorf("placements = %d, want 2", len(res.Plan.Placements))
	}
	requireGofmtClean(t, res.Data, "annotated candidate")
	requireRoundTrip(t, snap, res)
}

// consecutiveTopLevelVars is the assignment's reproduction: gofmt-clean source whose
// two var declarations are adjacent, with no blank line between them. gofmt keeps a
// run of consecutive top-level declarations tight, so a separated summary block placed
// between two of them makes gofmt insert a blank line before the block — changing bytes
// the insertion must not touch. The planner therefore skips the placement.
const consecutiveTopLevelVars = "package p\n\nvar x = 1\nvar longer = 2\n\nfunc f() {}\n"

// consecutiveTopLevelConsts is the constant-declaration analogue of the above.
const consecutiveTopLevelConsts = "package p\n\nconst a = 1\nconst longer = 2\n\nfunc f() {}\n"

// blankSeparatedTopLevelVars is the positive control: the same two declarations but
// separated by a blank line, so the placement is safe and still lands.
const blankSeparatedTopLevelVars = "package p\n\nvar x = 1\n\nvar longer = 2\n\nfunc f() {}\n"

// TestInsertSkipsAdjacentTopLevelDeclaration is the core regression: an expanded
// declaration summary requested for a top-level declaration adjacent to a preceding
// top-level declaration is skipped, the original bytes are preserved, and the result
// is still gofmt-clean. Before the fix this placement landed and produced a candidate
// gofmt would rewrite, breaking FMT-1.
func TestInsertSkipsAdjacentTopLevelDeclaration(t *testing.T) {
	snap, file := discoverOne(t, consecutiveTopLevelVars)
	requireParsed(t, file)
	requireGofmtClean(t, snap.Data, "original")

	target := declNamed(t, file, "longer")
	res := runInsert(t, snap, file, []annotate.Request{
		{Target: target, Annotation: summary(field("Time", "O(1)"))},
	})
	if res.Outcome != annotate.OutcomeNoChange {
		t.Fatalf("Outcome = %v, want OutcomeNoChange (reason %q)", res.Outcome, res.Reason)
	}
	requireUnchangedBytes(t, snap, res)
	requireGofmtClean(t, res.Data, "result")
	requireNoPlacement(t, res)
	if len(res.Plan.Skips) != 1 {
		t.Errorf("skips = %d, want 1: the adjacent-declaration placement is the only unsafe one", len(res.Plan.Skips))
	}
	requireSkipReason(t, res, "adjacent to a preceding top-level declaration")
}

// TestInsertSkipsAdjacentTopLevelConstant pins the same rule for consecutive constant
// declarations, which destabilize gofmt exactly as consecutive variable declarations do.
func TestInsertSkipsAdjacentTopLevelConstant(t *testing.T) {
	snap, file := discoverOne(t, consecutiveTopLevelConsts)
	requireParsed(t, file)
	requireGofmtClean(t, snap.Data, "original")

	target := declNamed(t, file, "longer")
	res := runInsert(t, snap, file, []annotate.Request{
		{Target: target, Annotation: summary(field("Time", "O(1)"))},
	})
	if res.Outcome != annotate.OutcomeNoChange {
		t.Fatalf("Outcome = %v, want OutcomeNoChange (reason %q)", res.Outcome, res.Reason)
	}
	requireUnchangedBytes(t, snap, res)
	requireGofmtClean(t, res.Data, "result")
	requireSkipReason(t, res, "adjacent to a preceding top-level declaration")
}

// TestInsertPlacesBlankSeparatedTopLevelDeclaration is the positive control: when the
// target declaration is separated from the preceding declaration by a blank line, the
// placement is safe, lands with the expected bytes, and stays gofmt-clean. It proves
// the conservative rule is scoped to adjacency and does not drop every declaration.
func TestInsertPlacesBlankSeparatedTopLevelDeclaration(t *testing.T) {
	snap, file := discoverOne(t, blankSeparatedTopLevelVars)
	requireParsed(t, file)
	requireGofmtClean(t, snap.Data, "original")

	target := declNamed(t, file, "longer")
	res := runInsert(t, snap, file, []annotate.Request{
		{Target: target, Annotation: summary(field("Time", "O(1)"))},
	})
	requireAnnotated(t, res, "package p\n\nvar x = 1\n\n// gobigo:begin\n// gobigo| Time: O(1)\n"+
		"// gobigo:end:sep\n\nvar longer = 2\n\nfunc f() {}\n")
	requireGofmtClean(t, res.Data, "annotated candidate")
	requireRoundTrip(t, snap, res)
}

// TestInsertDoesNotRefuseUnformattedOriginal pins the boundary of the guarantee: FMT-1
// is about originally gofmt-clean source, so a snapshot the formatter would already
// change is not refused for producing a candidate the formatter would change too.
func TestInsertDoesNotRefuseUnformattedOriginal(t *testing.T) {
	src := "package p\n\nfunc F() {\n\tx   :=   1\n\t_ = x\n}\n"
	snap, file := discoverOne(t, src)
	requireParsed(t, file)
	if gofmtStable(snap.Data) {
		t.Fatalf("fixture is gofmt-clean; this test needs an original the formatter would change")
	}

	stmt := nodeWhere(t, file, isAssign)
	res := runInsert(t, snap, file, []annotate.Request{
		{Target: stmt, Annotation: compact(field("Time", "O(1)"))},
	})
	if res.Outcome != annotate.OutcomeInserted {
		t.Fatalf("Outcome = %v, want OutcomeInserted (reason %q)", res.Outcome, res.Reason)
	}
	requireRoundTrip(t, snap, res)
}
