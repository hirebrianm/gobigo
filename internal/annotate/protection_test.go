package annotate_test

import (
	"go/build"
	"os"
	"path/filepath"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// matchFileOnOS writes content to a fresh temporary directory as fixture.go
// and reports go/build.Context.MatchFile's verdict for the given GOOS.
//
// MatchFile is an independent oracle for build eligibility: it reads the file's
// own constraint header from disk and never consults anything the annotate
// package produced, so it verifies the protection claim without trusting the
// implementation.
func matchFileOnOS(t *testing.T, content, goos string) bool {
	t.Helper()
	dir := t.TempDir()
	name := "fixture.go"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	ctx := build.Default
	ctx.GOOS = goos
	ctx.GOARCH = "amd64"
	match, err := ctx.MatchFile(dir, name)
	if err != nil {
		t.Fatalf("MatchFile: %v", err)
	}
	return match
}

// TestLegacyBuildConstraintReproduction is the regression test for the exact
// legacy build-constraint reproduction from the architectural review.
//
// The original file carries a // +build windows constraint, an owned block
// annotation, and the blank line the end:sep marker owns. Stripping the block
// and its separator would leave the constraint adjacent to the package clause.
// go/build honors a legacy // +build constraint only when its comment block is
// separated from the package clause by a blank line, so the file's build
// eligibility would silently flip: excluded on Linux before, included after.
//
// The pipeline must refuse the removal plan and preserve every byte, so the
// eligibility is unchanged.
func TestLegacyBuildConstraintReproduction(t *testing.T) {
	const original = "// +build windows\n" +
		"// gobigo:begin\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"package demo\n"

	// The bytes a stripper without the protection produced: the owned block and
	// the end:sep separator are gone, leaving the constraint touching the
	// package clause. This is the eligibility flip the protection prevents.
	const buggyStripped = "// +build windows\npackage demo\n"

	// Independent oracle: on Linux the original is excluded by the constraint,
	// while the unprotected output is included. The flip is real, so the
	// MatchFile check below is a meaningful test of the protection.
	if matchFileOnOS(t, original, "linux") {
		t.Fatal("original should be excluded on linux (match=false)")
	}
	if !matchFileOnOS(t, buggyStripped, "linux") {
		t.Fatal("unprotected stripped output should be included on linux (match=true)")
	}

	// The pipeline refuses the removal: the plan would disturb the protected
	// build-constraint header.
	snap := snapshot(syntheticPath, original)
	files := syntax.Discover([]source.Snapshot{snap})
	results := annotate.Strip([]source.Snapshot{snap}, files)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	r := results[0]
	if r.Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", r.Outcome)
	}
	if r.Ownership.Eligible {
		t.Error("Eligible = true, want false for a protected refusal")
	}
	if r.Ownership.Reason != "the removal plan would disturb a protected build constraint or directive association" {
		t.Errorf("Reason = %q, want the protected-zone refusal", r.Ownership.Reason)
	}
	if string(r.Data) != original {
		t.Error("bytes were modified despite the protection refusal")
	}
	if len(r.Removals) != 0 {
		t.Errorf("Removals = %v, want none", r.Removals)
	}

	// The preserved bytes keep the original's eligibility: still excluded on
	// Linux, so build eligibility was not silently modified.
	if matchFileOnOS(t, string(r.Data), "linux") {
		t.Fatal("preserved bytes should remain excluded on linux")
	}
}

// TestGoBuildConstraintHeaderIsProtected verifies that a //go:build header is
// protected the same way as a legacy // +build header: an owned annotation
// inside the leading constraint run is not removed.
//
// Unlike the legacy form, a //go:build constraint is honored regardless of a
// trailing blank line, so stripping would not flip eligibility here. The
// refusal is conservative: the header is protected as a unit.
func TestGoBuildConstraintHeaderIsProtected(t *testing.T) {
	const src = "//go:build windows\n" +
		"// gobigo:begin\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"package demo\n"

	// Sanity: the constraint is honored on Linux before any stripping.
	if matchFileOnOS(t, src, "linux") {
		t.Fatal("original should be excluded on linux (match=false)")
	}

	p := runPass(t, src)
	requireComplete(t, p)
	requireSkipped(t, p)
	if p.ownership.Reason != "the removal plan would disturb a protected build constraint or directive association" {
		t.Errorf("Reason = %q, want the protected-zone refusal", p.ownership.Reason)
	}
}

// TestBuildConstraintPreservesStrippingElsewhere verifies that a file with a
// build-constraint header is still stripped when the owned annotation sits
// outside the protected header, after the package clause.
func TestBuildConstraintPreservesStrippingElsewhere(t *testing.T) {
	const src = "//go:build linux\n" +
		"\n" +
		"package demo\n" +
		"\n" +
		"// gobigo Time: Θ(1)\n" +
		"func F() {}\n"

	p := runPass(t, src)
	requireComplete(t, p)
	if !p.ownership.Eligible {
		t.Fatalf("snapshot is ineligible: %s", p.ownership.Reason)
	}
	// Only the annotation line is removed; the constraint header is untouched.
	requireStripped(t, p, "//go:build linux\n\npackage demo\n\nfunc F() {}\n")
}

// TestBOMBeforeBuildConstraintProtected verifies that a byte order mark ahead
// of a build-constraint header does not defeat the protection, and that the BOM
// itself is preserved when the removal is refused.
func TestBOMBeforeBuildConstraintProtected(t *testing.T) {
	src := "\xef\xbb\xbf" +
		"//go:build linux\n" +
		"// gobigo Time: Θ(1)\n" +
		"\n" +
		"package demo\n"

	p := runPass(t, src)
	requireComplete(t, p)
	requireSkipped(t, p)
	if p.ownership.Reason != "the removal plan would disturb a protected build constraint or directive association" {
		t.Errorf("Reason = %q, want the protected-zone refusal", p.ownership.Reason)
	}
	// The BOM and every byte survive the refusal.
	if got := string(p.result.Data); got != src {
		t.Errorf("bytes = %q, want the original including the BOM", got)
	}
}

// TestCompilerDirectiveAssociationProtected verifies that an owned annotation
// sitting between a compiler directive and the declaration it governs is not
// removed: the annotation is inside the directive's protected association.
func TestCompilerDirectiveAssociationProtected(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"//go:noinline\n" +
		"// gobigo Time: Θ(1)\n" +
		"func F() {}\n"

	p := runPass(t, src)
	requireComplete(t, p)
	requireSkipped(t, p)
	if p.ownership.Reason != "the removal plan would disturb a protected build constraint or directive association" {
		t.Errorf("Reason = %q, want the protected-zone refusal", p.ownership.Reason)
	}
}

// TestStandaloneDirectiveDoesNotBlockStripping verifies that a directive
// separated from an annotation by a blank line is standalone — it associates
// with nothing — so the annotation elsewhere is still stripped. This guards
// against over-refusing the common //go:generate layout.
func TestStandaloneDirectiveDoesNotBlockStripping(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"//go:generate echo hello\n" +
		"\n" +
		"// gobigo Time: Θ(1)\n" +
		"func F() {}\n"

	p := runPass(t, src)
	requireComplete(t, p)
	if !p.ownership.Eligible {
		t.Fatalf("snapshot is ineligible: %s", p.ownership.Reason)
	}
	requireStripped(t, p, "package demo\n\n//go:generate echo hello\n\nfunc F() {}\n")
}

// TestExportDirectiveWithoutAnnotationIsUnchanged verifies that a file holding
// an //export directive but no owned annotation is reported unchanged: the
// directive zone is detected but there is no removal to refuse.
func TestExportDirectiveWithoutAnnotationIsUnchanged(t *testing.T) {
	const src = "package main\n" +
		"\n" +
		"import \"C\"\n" +
		"\n" +
		"//export foo\n" +
		"func foo() {}\n"

	p := runPass(t, src)
	requireComplete(t, p)
	requireUnchanged(t, p, annotate.OutcomeUnchanged)
}
