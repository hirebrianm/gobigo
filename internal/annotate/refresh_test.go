package annotate_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These tests cover the refresh lifecycle of specification section 4.4 over
// in-memory fixtures: annotating clean source, refreshing annotated source,
// replacing outdated complexity values, changing representation, removing obsolete
// and duplicate annotations, refreshing after developer edits, and the explicitly
// empty annotation set.
//
// Every expected byte string is written out independently of the pipeline. The
// complexity values are fixture data: nothing here calculates a complexity class,
// which specification section 4.4 assigns to the future analysis engine rather than
// to the lifecycle.

// refreshDemo is clean source with one documented function and one declaration
// inside it.
const refreshDemo = "package demo\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"func Demo(n int) int {\n" +
	"\ttotal := 0\n" +
	"\tfor i := 0; i < n; i++ {\n" +
	"\t\ttotal += i\n" +
	"\t}\n" +
	"\treturn total\n" +
	"}\n"

// refreshAnnotated is the source the summary-only refresh of refreshDemo produces:
// the summary sits above the developer's documentation, and the separator its
// end:sep marker declares keeps the two from merging into one comment group.
const refreshAnnotated = "package demo\n" +
	"\n" +
	"// gobigo:begin\n" +
	"// gobigo| Function: Demo\n" +
	"// gobigo| Time: Θ(n)\n" +
	"// gobigo:end:sep\n" +
	"\n" +
	"// Demo sums a range.\n" +
	"func Demo(n int) int {\n" +
	"\ttotal := 0\n" +
	"\tfor i := 0; i < n; i++ {\n" +
	"\t\ttotal += i\n" +
	"\t}\n" +
	"\treturn total\n" +
	"}\n"

// TestRefreshAnnotatesCleanSource covers refresh over previously unannotated source.
// The summary is anchored above the declaration's existing documentation and owns a
// separator, so it never becomes that documentation.
func TestRefreshAnnotatesCleanSource(t *testing.T) {
	snap, file := discoverOne(t, refreshDemo)
	requireParsed(t, file)
	original := append([]byte(nil), snap.Data...)

	result, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// Annotating clean source removes nothing, so the removal half is unchanged
	// and the insertion half reports the change.
	requireRefreshed(t, result, refreshAnnotated)
	if result.Outcome != annotate.OutcomeUnchanged {
		t.Errorf("Outcome = %v, want OutcomeUnchanged: the input held no annotation to remove", result.Outcome)
	}
	requireNoMutation(t, original, snap)
	requireRefreshRestoresClean(t, refreshDemo, result.Data)
}

// TestRefreshAnnotatesCleanSourceWithStatement covers a statement-level compact
// annotation placed alongside the declaration summary.
func TestRefreshAnnotatesCleanSourceWithStatement(t *testing.T) {
	snap, file := discoverOne(t, refreshDemo)
	requireParsed(t, file)

	result, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)", "total"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireRefreshed(t, result, "package demo\n"+
		"\n"+
		"// gobigo:begin\n"+
		"// gobigo| Function: Demo\n"+
		"// gobigo| Time: Θ(n)\n"+
		"// gobigo:end:sep\n"+
		"\n"+
		"// Demo sums a range.\n"+
		"func Demo(n int) int {\n"+
		"\t// gobigo Time: Θ(1)\n"+
		"\ttotal := 0\n"+
		"\tfor i := 0; i < n; i++ {\n"+
		"\t\ttotal += i\n"+
		"\t}\n"+
		"\treturn total\n"+
		"}\n")
	if len(result.Plan.Skips) != 0 {
		t.Errorf("Skips = %d, want 0: %v", len(result.Plan.Skips), result.Plan.Skips)
	}
	requireRefreshRestoresClean(t, refreshDemo, result.Data)
}

// TestRefreshReplacesOutdatedComplexityValue covers the central refresh case: a
// previously annotated source whose stated complexity is no longer current.
//
// No mechanism matches the old annotation to its target. The owned unit is removed
// whole and the replacement comes from the clean snapshot's own syntax, which is
// what lets a stale value be replaced without orphan detection or position matching.
func TestRefreshReplacesOutdatedComplexityValue(t *testing.T) {
	snap, file := discoverOne(t, refreshAnnotated)
	requireParsed(t, file)
	original := append([]byte(nil), snap.Data...)

	// The same requested value produces the same bytes, so the refresh is a no-op.
	result, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	requireRefreshUnchanged(t, result, refreshAnnotated)

	// A changed value replaces the stale one, and the rest of the file is preserved.
	result, err = refresh(t, snap, file, cleanRequester(t, "Θ(n²)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	requireRefreshed(t, result, "package demo\n"+
		"\n"+
		"// gobigo:begin\n"+
		"// gobigo| Function: Demo\n"+
		"// gobigo| Time: Θ(n²)\n"+
		"// gobigo:end:sep\n"+
		"\n"+
		"// Demo sums a range.\n"+
		"func Demo(n int) int {\n"+
		"\ttotal := 0\n"+
		"\tfor i := 0; i < n; i++ {\n"+
		"\t\ttotal += i\n"+
		"\t}\n"+
		"\treturn total\n"+
		"}\n")
	requireNoMutation(t, original, snap)
	requireRefreshRestoresClean(t, refreshDemo, result.Data)
}

// TestRefreshSwitchesCompactToBlock covers a change of representation in one
// direction: an existing compact statement annotation becomes an expanded block.
// The compact unit is removed whole and the block takes its place.
func TestRefreshSwitchesCompactToBlock(t *testing.T) {
	annotated := "package demo\n" +
		"\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\t// gobigo Time: Θ(1)\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"

	snap, file := discoverOne(t, annotated)
	requireParsed(t, file)

	provider := func(clean syntax.File) ([]annotate.Request, error) {
		return []annotate.Request{{
			Target: statementNamed(t, clean, "total"),
			Annotation: blockAnnotation(
				field("Time", "Θ(1)"),
				field("Additional space", "Θ(1)"),
				field("Reason", "a constant-time assignment"),
			),
		}}, nil
	}

	result, err := refresh(t, snap, file, provider)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireRefreshed(t, result, "package demo\n"+
		"\n"+
		"// Demo sums a range.\n"+
		"func Demo(n int) int {\n"+
		"\t// gobigo:begin\n"+
		"\t// gobigo| Time: Θ(1)\n"+
		"\t// gobigo| Additional space: Θ(1)\n"+
		"\t// gobigo| Reason: a constant-time assignment\n"+
		"\t// gobigo:end\n"+
		"\ttotal := 0\n"+
		"\treturn total\n"+
		"}\n")
	requireRefreshRestoresClean(t, refreshStatementClean, result.Data)
}

// TestRefreshSwitchesBlockToCompact covers the reverse direction: an existing
// expanded statement block becomes a compact line.
func TestRefreshSwitchesBlockToCompact(t *testing.T) {
	annotated := "package demo\n" +
		"\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\t// gobigo:begin\n" +
		"\t// gobigo| Time: Θ(1)\n" +
		"\t// gobigo| Additional space: Θ(1)\n" +
		"\t// gobigo:end\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"

	snap, file := discoverOne(t, annotated)
	requireParsed(t, file)

	provider := func(clean syntax.File) ([]annotate.Request, error) {
		return []annotate.Request{{
			Target:     statementNamed(t, clean, "total"),
			Annotation: compact(field("Time", "Θ(1)")),
		}}, nil
	}

	result, err := refresh(t, snap, file, provider)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireRefreshed(t, result, refreshStatementCompact)
}

// TestRefreshRemovesObsoleteAnnotation covers the deleted-target case of section
// 4.5: an annotation whose target no longer exists is removed and no replacement is
// generated for it. No orphan detection and no target identity is involved — the
// clean snapshot simply has no node to request it for.
func TestRefreshRemovesObsoleteAnnotation(t *testing.T) {
	// The statement annotation is obsolete: only the function summary is requested.
	annotated := "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: Demo\n" +
		"// gobigo| Time: Θ(n)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\t// gobigo Time: Θ(1)\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"

	snap, file := discoverOne(t, annotated)
	requireParsed(t, file)

	result, err := refresh(t, snap, file, func(clean syntax.File) ([]annotate.Request, error) {
		return []annotate.Request{{
			Target:     funcDeclNamed(t, clean, "Demo"),
			Annotation: summary(field("Function", "Demo"), field("Time", "Θ(n)")),
		}}, nil
	})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// The summary is regenerated identically and the obsolete annotation is gone.
	requireRefreshed(t, result, "package demo\n"+
		"\n"+
		"// gobigo:begin\n"+
		"// gobigo| Function: Demo\n"+
		"// gobigo| Time: Θ(n)\n"+
		"// gobigo:end:sep\n"+
		"\n"+
		"// Demo sums a range.\n"+
		"func Demo(n int) int {\n"+
		"\ttotal := 0\n"+
		"\treturn total\n"+
		"}\n")
	requireRefreshRestoresClean(t, "package demo\n\n// Demo sums a range.\nfunc Demo(n int) int {\n\ttotal := 0\n\treturn total\n}\n", result.Data)
}

// TestRefreshRemovesDuplicateAnnotations covers the duplicate case of section 4.5:
// both duplicates are valid owned units, both are removed, and exactly one
// annotation is regenerated.
func TestRefreshRemovesDuplicateAnnotations(t *testing.T) {
	snap, file := discoverOne(t, refreshStatementDuplicated)
	requireParsed(t, file)

	provider := func(clean syntax.File) ([]annotate.Request, error) {
		return []annotate.Request{{
			Target:     statementNamed(t, clean, "total"),
			Annotation: compact(field("Time", "Θ(1)")),
		}}, nil
	}

	result, err := refresh(t, snap, file, provider)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// Exactly one annotation survives, and the duplicate is eliminated.
	requireRefreshed(t, result, refreshStatementCompact)

	// Both duplicates are reported as owned findings rather than concealed.
	owned := 0
	for _, f := range result.Ownership.Findings {
		if f.Class == annotate.ClassOwned {
			owned++
		}
	}
	if owned != 2 {
		t.Errorf("owned findings = %d, want 2: both duplicates are reported", owned)
	}
}

// TestRefreshAfterDeveloperEdit preserves an ordinary developer edit between
// refreshes. The requested values still match, so the refresh is a no-op and every
// developer byte survives untouched — including the mis-indented loop line.
func TestRefreshAfterDeveloperEdit(t *testing.T) {
	edited := "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: Demo\n" +
		"// gobigo| Time: Θ(n)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\ttotal := 0\n" +
		" \tfor i := 0; i < n*2; i++ {\n" +
		"\t\ttotal += i\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	snap, file := discoverOne(t, edited)
	requireParsed(t, file)

	result, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireRefreshUnchanged(t, result, edited)
}

// TestRefreshReplacesAfterDeveloperEdit refreshes source whose developer edit makes
// the requested complexity different from the annotated one, so the annotation is
// replaced while the developer's bytes are preserved.
func TestRefreshReplacesAfterDeveloperEdit(t *testing.T) {
	edited := "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: Demo\n" +
		"// gobigo| Time: Θ(n)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\ttotal := 0\n" +
		"\tfor i := 0; i < n; i++ {\n" +
		"\t\tfor j := 0; j < n; j++ {\n" +
		"\t\t\ttotal += i\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"

	snap, file := discoverOne(t, edited)
	requireParsed(t, file)

	result, err := refresh(t, snap, file, func(clean syntax.File) ([]annotate.Request, error) {
		return []annotate.Request{{
			Target:     funcDeclNamed(t, clean, "Demo"),
			Annotation: summary(field("Function", "Demo"), field("Time (worst)", "Θ(n²)")),
		}}, nil
	})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireRefreshed(t, result, "package demo\n"+
		"\n"+
		"// gobigo:begin\n"+
		"// gobigo| Function: Demo\n"+
		"// gobigo| Time (worst): Θ(n²)\n"+
		"// gobigo:end:sep\n"+
		"\n"+
		"// Demo sums a range.\n"+
		"func Demo(n int) int {\n"+
		"\ttotal := 0\n"+
		"\tfor i := 0; i < n; i++ {\n"+
		"\t\tfor j := 0; j < n; j++ {\n"+
		"\t\t\ttotal += i\n"+
		"\t\t}\n"+
		"\t}\n"+
		"\treturn total\n"+
		"}\n")
}

// TestRefreshPreservesDocumentationAndNearMiss covers the preservation requirement:
// the developer's own documentation survives, and a near-miss comment — annotation-like
// but stating no valid version-1 form — is carried through untouched and is never
// owned.
func TestRefreshPreservesDocumentationAndNearMiss(t *testing.T) {
	src := "package demo\n" +
		"\n" +
		"// gobigo notes: hand-written, not a real marker.\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"

	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	result, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireRefreshed(t, result, "package demo\n"+
		"\n"+
		"// gobigo:begin\n"+
		"// gobigo| Function: Demo\n"+
		"// gobigo| Time: Θ(n)\n"+
		"// gobigo:end:sep\n"+
		"\n"+
		"// gobigo notes: hand-written, not a real marker.\n"+
		"// Demo sums a range.\n"+
		"func Demo(n int) int {\n"+
		"\ttotal := 0\n"+
		"\treturn total\n"+
		"}\n")

	// The near-miss is reported informationally and never classified owned.
	var nearMiss int
	for _, f := range result.Ownership.Findings {
		switch f.Class {
		case annotate.ClassNearMiss:
			nearMiss++
		case annotate.ClassOwned:
			t.Errorf("a near-miss was classified owned: %+v", f)
		}
	}
	if nearMiss != 1 {
		t.Errorf("near-miss findings = %d, want 1", nearMiss)
	}
}

// TestRefreshEmptySetOnAnnotatedSource covers the explicitly requested empty
// annotation set over annotated source: the annotations are removed and clean source
// is returned.
func TestRefreshEmptySetOnAnnotatedSource(t *testing.T) {
	snap, file := discoverOne(t, refreshAnnotated)
	requireParsed(t, file)
	original := append([]byte(nil), snap.Data...)

	result, err := refresh(t, snap, file, func(syntax.File) ([]annotate.Request, error) {
		return nil, nil
	})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireRefreshed(t, result, refreshDemo)
	requireNoMutation(t, original, snap)
}

// TestRefreshEmptySetOnCleanSource distinguishes an intentionally empty annotation
// set over source that already holds no annotation from a failed request: nothing
// changes, and no request was skipped.
func TestRefreshEmptySetOnCleanSource(t *testing.T) {
	snap, file := discoverOne(t, refreshDemo)
	requireParsed(t, file)

	result, err := refresh(t, snap, file, func(syntax.File) ([]annotate.Request, error) {
		return nil, nil
	})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireRefreshUnchanged(t, result, refreshDemo)
	if len(result.Plan.Skips) != 0 {
		t.Errorf("Skips = %d, want 0: an empty set skips nothing", len(result.Plan.Skips))
	}
	if len(result.Plan.Placements) != 0 {
		t.Errorf("Placements = %d, want 0", len(result.Plan.Placements))
	}
}

// TestRefreshIsIdempotent proves specification section 4.4 step 6 and guarantee 2:
// repeated refresh with identical requests over unchanged source produces
// byte-identical output, and every run after the first reports no change.
func TestRefreshIsIdempotent(t *testing.T) {
	snap, file := discoverOne(t, refreshDemo)
	requireParsed(t, file)

	first, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)", "total"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if !first.Changed() {
		t.Fatalf("Changed() = false on the first refresh, want true (reason %q)", first.Reason)
	}
	want := string(first.Data)

	for i := 0; i < 3; i++ {
		again := source.Snapshot{Path: snap.Path, Data: append([]byte(nil), first.Data...)}
		againFile := syntax.Discover([]source.Snapshot{again})[0]
		requireParsed(t, againFile)

		result, err := refresh(t, again, againFile, cleanRequester(t, "Θ(n)", "total"))
		if err != nil {
			t.Fatalf("Refresh %d: %v", i+2, err)
		}
		requireRefreshUnchanged(t, result, want)
	}
}
