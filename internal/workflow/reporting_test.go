package workflow_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/targets"
	"github.com/hirebrianm/gobigo/internal/workflow"
)

// The fixtures below are the conditions specification section 4.5 and section 9
// require the run to distinguish: a deliberate skip, a failure, and an
// informational report. Each names the outcome the run must report.

// malformedDemo holds an unclosed block with a blank line inside it, so the file
// is not eligible for modification and every byte is preserved.
const malformedDemo = "package demo\n" +
	"\n" +
	"// gobigo:begin\n" +
	"// gobigo| Time: Θ(1)\n" +
	"\n" +
	"func Demo() {}\n"

// protectedDemo carries an owned block inside a build-constraint header, so the
// removal plan is refused to protect the header.
const protectedDemo = "//go:build windows\n" +
	"// gobigo:begin\n" +
	"// gobigo| Time: Θ(1)\n" +
	"// gobigo:end:sep\n" +
	"\n" +
	"package demo\n"

// nearMissDemo holds an annotation-like comment that states no valid line form.
const nearMissDemo = "package demo\n" +
	"\n" +
	"// gobigo notes about Demo\n" +
	"func Demo() {}\n"

// invalidDemo does not parse, so neither operation can trust its comments.
const invalidDemo = "package demo\n\nfunc Demo( {\n"

// safetyCase is one condition specification section 4.5 requires the run to
// classify, and the disposition it must report.
type safetyCase struct {
	name string
	src  string
	// requests is the provider the case runs with.
	requests func(syntax.File) ([]annotate.Request, error)
	// called reports whether the provider is expected to run at all.
	called bool
	// reason reports whether the run must explain why the file was left alone.
	reason bool
	// class is the ownership classification the findings must hold.
	class annotate.Class
	// failure marks the case that must fail the run.
	failure bool
}

// TestSafetySkipsAreReportedNotFailures covers the dispositions the run must keep
// apart: an ineligible snapshot is skipped with a reason and the run stays clean, a
// near-miss is reported informationally, and a file that does not parse fails. Each
// case runs in both modes, because a dry run reports the same classifications
// (sections 4.5, 4.8, 5.4; tests MAL-1, MAL-3, FAIL-3, DRY-1).
func TestSafetySkipsAreReportedNotFailures(t *testing.T) {
	cases := []safetyCase{
		{name: "malformed", src: malformedDemo, requests: summaryProvider(t, "Demo"), reason: true,
			class: annotate.ClassMalformed},
		{name: "protected", src: protectedDemo, requests: summaryProvider(t, "Demo"), reason: true,
			class: annotate.ClassOwned},
		// A near-miss is eligible source, so the provider runs and the file simply
		// has nothing to change.
		{name: "near-miss", src: nearMissDemo, requests: emptyRequests, called: true,
			class: annotate.ClassNearMiss},
		{name: "invalid-syntax", src: invalidDemo, requests: summaryProvider(t, "Demo"), reason: true,
			failure: true},
	}

	for _, tc := range cases {
		for _, dryRun := range []bool{false, true} {
			t.Run(tc.name+"/"+mode(dryRun), func(t *testing.T) {
				dir := tempDir(t)
				write(t, dir, "demo.go", []byte(tc.src))
				before := tree(t, dir)

				// The provider records whether it ran: a snapshot that is refused is
				// refused before any analysis is requested.
				called := false
				report, err := workflow.Annotate(dir, []string{"demo.go"}, dryRun,
					func(clean syntax.File) ([]annotate.Request, error) {
						called = true
						return tc.requests(clean)
					})
				if err != nil {
					t.Fatalf("Annotate: %v", err)
				}
				got := only(t, report)

				if called != tc.called {
					t.Errorf("provider called = %v, want %v", called, tc.called)
				}
				if (got.Reason != "") != tc.reason {
					t.Errorf("Reason = %q, want %s", got.Reason,
						map[bool]string{true: "a reason", false: "none"}[tc.reason])
				}
				if report.Failed() != tc.failure {
					t.Errorf("Failed() = %v, want %v (Err = %v)", report.Failed(), tc.failure, got.Err)
				}
				if tc.failure && (got.Err == nil || len(got.Parse) == 0) {
					t.Fatalf("Err = %v, Parse = %+v, want the parse failure reported", got.Err, got.Parse)
				}
				if got.Changed {
					t.Error("Changed = true, want the file left alone")
				}
				if tc.class != 0 && !hasClass(got.Findings, tc.class) {
					t.Errorf("Findings = %+v, want a %v finding", got.Findings, tc.class)
				}
				requireTreeUnchanged(t, before, tree(t, dir))
			})
		}
	}
}

// TestStripSkipsWithoutAnalysis covers strip over the same conditions: it needs no
// provider, an ineligible file is skipped with a reason and the run stays clean,
// and a near-miss file is simply unchanged (section 4.10; tests MAL-1, MAL-3).
func TestStripSkipsWithoutAnalysis(t *testing.T) {
	cases := []struct {
		name   string
		src    string
		failed bool
		reason bool
	}{
		{name: "malformed", src: malformedDemo, reason: true},
		{name: "protected", src: protectedDemo, reason: true},
		{name: "near-miss", src: nearMissDemo},
	}

	for _, tc := range cases {
		for _, dryRun := range []bool{false, true} {
			t.Run(tc.name+"/"+mode(dryRun), func(t *testing.T) {
				dir := tempDir(t)
				write(t, dir, "demo.go", []byte(tc.src))
				before := tree(t, dir)

				report, err := workflow.Strip(dir, []string{"demo.go"}, dryRun)
				if err != nil {
					t.Fatalf("Strip: %v", err)
				}
				got := only(t, report)
				if report.Failed() != tc.failed {
					t.Errorf("Failed() = %v, want %v (Err = %v)", report.Failed(), tc.failed, got.Err)
				}
				if (got.Reason != "") != tc.reason {
					t.Errorf("Reason = %q, want %s", got.Reason,
						map[bool]string{true: "a reason", false: "none"}[tc.reason])
				}
				if got.Changed {
					t.Error("Changed = true, want the file left alone")
				}
				requireTreeUnchanged(t, before, tree(t, dir))
			})
		}
	}
}

// TestDisplayPathFallsBackOutsideBase keeps the display path deterministic when a
// selected file does not lie under the base: the absolute physical path is named
// with slash separators instead (section 4.8).
func TestDisplayPathFallsBackOutsideBase(t *testing.T) {
	root := tempDir(t)
	base := root + "/base"
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	outside := write(t, root, "other.go", []byte(demoFixture))

	report, err := workflow.Annotate(base, []string{outside}, false, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	got := only(t, report)
	if !strings.HasPrefix(got.Path, "/") || !strings.HasSuffix(got.Path, "/other.go") {
		t.Errorf("Path = %q, want the absolute physical path", got.Path)
	}
	if got.Physical != outside {
		t.Errorf("Physical = %q, want %q", got.Physical, outside)
	}
}

// TestProviderFailureFailsOnlyItsFile is a mixed batch: a provider that fails for
// one file refuses that file and never reads the failure as an empty annotation
// set, while the other file is still published.
func TestProviderFailureFailsOnlyItsFile(t *testing.T) {
	dir := tempDir(t)
	failing := write(t, dir, "a-failing.go", []byte(demoFixture))
	write(t, dir, "z-working.go", []byte(demoFixture))
	provider := summaryProvider(t, "Demo")

	report, err := workflow.Annotate(dir, []string{"..."}, false, func(clean syntax.File) ([]annotate.Request, error) {
		if strings.HasSuffix(clean.Path, "a-failing.go") {
			return nil, errors.New("analysis could not resolve the callee")
		}
		return provider(clean)
	})
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if !report.Failed() {
		t.Fatal("Failed() = false, want true")
	}
	if len(report.Files) != 2 {
		t.Fatalf("got %d results, want 2: a failure must not suppress later files", len(report.Files))
	}

	var failed, worked *workflow.FileResult
	for i := range report.Files {
		switch {
		case report.Files[i].Physical == failing:
			failed = &report.Files[i]
		case strings.HasSuffix(report.Files[i].Physical, "z-working.go"):
			worked = &report.Files[i]
		}
	}
	if failed == nil || worked == nil {
		t.Fatalf("missing per-file results: %+v", report.Files)
	}
	if failed.Err == nil || !strings.Contains(failed.Err.Error(), "resolve the callee") {
		t.Errorf("Err = %v, want the provider's failure", failed.Err)
	}
	if failed.Reason == "" {
		t.Error("Reason is empty, want the refusal it reports")
	}
	if failed.Changed {
		t.Error("Changed = true for a refused refresh")
	}
	if !worked.Changed || !strings.Contains(string(read(t, dir+"/z-working.go")), "gobigo:begin") {
		t.Error("the healthy file was not published")
	}
}

// TestLoadFailureIsPerFile covers a file that disappears after selection resolved
// its path but before the run loaded it: the provider for the first file in the
// batch moves the second one away. Selection and processing are separate steps, so
// the missing file fails on its own, the later file is still processed and
// published, and the moved file keeps the bytes it was given (section 4.9).
func TestLoadFailureIsPerFile(t *testing.T) {
	dir := tempDir(t)
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		write(t, dir, name, []byte(demoFixture))
	}
	moved := dir + "/moved.go"
	provider := summaryProvider(t, "Demo")

	report, err := workflow.Annotate(dir, []string{"..."}, false, func(clean syntax.File) ([]annotate.Request, error) {
		if strings.HasSuffix(clean.Path, "a.go") {
			// Selection has already resolved every path, and the batch is processed
			// in selection order, so this lands between resolving b.go and loading it.
			if err := os.Rename(dir+"/b.go", moved); err != nil {
				t.Fatalf("move b.go: %v", err)
			}
		}
		return provider(clean)
	})
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if !report.Failed() {
		t.Fatal("Failed() = false, want true for a file that could not be loaded")
	}
	if len(report.Files) != 3 {
		t.Fatalf("got %d results, want 3: a load failure must not suppress later files", len(report.Files))
	}

	byPath := map[string]workflow.FileResult{}
	for _, file := range report.Files {
		byPath[strings.TrimSuffix(file.Path, ".go")] = file
	}
	missing := byPath["b"]
	if missing.Err == nil {
		t.Error("b.go Err = nil, want the load failure")
	}
	if missing.Changed || missing.Reason == "" || missing.LineShift != 0 {
		t.Errorf("b.go Changed = %v, Reason = %q, LineShift = %d, want false, a reason, and 0",
			missing.Changed, missing.Reason, missing.LineShift)
	}
	for _, name := range []string{"a", "c"} {
		if got := byPath[name]; got.Err != nil || !got.Changed {
			t.Errorf("%s.go Err = %v, Changed = %v, want it published", name, got.Err, got.Changed)
		}
		if got := string(read(t, dir+"/"+name+".go")); !strings.Contains(got, "gobigo:begin") {
			t.Errorf("%s.go was not annotated", name)
		}
	}
	// The moved file was never selected, so it holds exactly what the test put there.
	if got := string(read(t, moved)); got != demoFixture {
		t.Errorf("the moved file's bytes = %q, want the untouched fixture", got)
	}
}

// TestEmptyRequestSetIsNotAMissingProvider keeps the two apart: a provider that
// returns nothing asks for annotation-free source, while no provider at all is an
// invalid invocation (section 4.4).
func TestEmptyRequestSetIsNotAMissingProvider(t *testing.T) {
	dir := tempDir(t)
	path := write(t, dir, "demo.go", []byte(annotatedDemo))

	removed, err := workflow.Annotate(dir, []string{"demo.go"}, false, emptyRequests)
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if removed.Failed() {
		t.Fatalf("Failed() = true: %v", removed.Files[0].Err)
	}
	if !removed.Files[0].Changed {
		t.Error("Changed = false, want the annotations removed")
	}
	if got := string(read(t, path)); got != demoFixture {
		t.Errorf("bytes =\n%q\nwant the annotation-free source\n%q", got, demoFixture)
	}

	// On clean source the same request set changes nothing and fails nothing.
	clean, err := workflow.Annotate(dir, []string{"demo.go"}, false, emptyRequests)
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if clean.Failed() || clean.Files[0].Changed {
		t.Errorf("Failed() = %v, Changed = %v, want false and false", clean.Failed(), clean.Files[0].Changed)
	}

	if _, err := workflow.Annotate(dir, []string{"demo.go"}, true, nil); err == nil {
		t.Error("a missing provider was accepted, want an invalid invocation")
	}
}

// TestInvalidInvocationsReturnErrors reserves the returned error for a run that
// cannot start, and keeps a target that denotes nothing a reported failure.
func TestInvalidInvocationsReturnErrors(t *testing.T) {
	dir := tempDir(t)
	write(t, dir, "demo.go", []byte(demoFixture))

	if _, err := workflow.Annotate(dir, nil, true, summaryProvider(t, "Demo")); err == nil {
		t.Error("no targets was accepted, want an error")
	}
	if _, err := workflow.Strip(dir, nil, true); err == nil {
		t.Error("no targets was accepted, want an error")
	}
	missing := dir + "/does-not-exist"
	if _, err := workflow.Annotate(missing, []string{"..."}, true, summaryProvider(t, "Demo")); err == nil {
		t.Error("an unusable base was accepted, want an error")
	}

	// A target that denotes nothing is not an invalid invocation: the run happens
	// and reports the failure.
	report, err := workflow.Annotate(dir, []string{"nope.go"}, false, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if len(report.Files) != 0 {
		t.Errorf("got %d file results, want none", len(report.Files))
	}
	if !report.Failed() {
		t.Fatal("Failed() = false, want true for a missing target")
	}
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Level != targets.LevelFailure {
		t.Errorf("Diagnostics = %+v, want one failure diagnostic", report.Diagnostics)
	}
}

// TestSelectionNoticesAreNotFailures covers the two informational selections: a
// symbolic link selection refuses to follow, and an explicitly selected generated
// file is reported but still processed.
func TestSelectionNoticesAreNotFailures(t *testing.T) {
	t.Run("symbolic-link", func(t *testing.T) {
		root := tempDir(t)
		dir := root + "/base"
		outside := write(t, root, "outer.go", []byte(demoFixture))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(dir+"/demo.go", []byte(demoFixture), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		if err := os.Symlink("../outer.go", dir+"/link.go"); err != nil {
			t.Skipf("symbolic links unavailable: %v", err)
		}

		report, err := workflow.Annotate(dir, []string{"."}, false, summaryProvider(t, "Demo"))
		if err != nil {
			t.Fatalf("Annotate: %v", err)
		}
		if report.Failed() {
			t.Errorf("Failed() = true for a policy skip: %+v", report.Diagnostics)
		}
		if !hasNotice(report.Diagnostics, "symbolic link") {
			t.Errorf("Diagnostics = %+v, want a symbolic-link notice", report.Diagnostics)
		}
		for _, file := range report.Files {
			if strings.HasSuffix(file.Path, "link.go") {
				t.Error("the symbolic link was selected")
			}
		}
		if got := string(read(t, outside)); got != demoFixture {
			t.Error("a file behind a symbolic link was modified")
		}
		if got := string(read(t, dir+"/demo.go")); !strings.Contains(got, "gobigo:begin") {
			t.Error("the real file in the directory was not annotated")
		}
	})

	t.Run("generated-explicit", func(t *testing.T) {
		dir := tempDir(t)
		// The generated-source declaration must precede the package clause: that is
		// the form go/ast recognises, and selection reads it with the parser.
		generated := "// Code generated by gobigo. DO NOT EDIT.\n\npackage demo\n\nfunc Demo() {}\n"
		write(t, dir, "gen.go", []byte(generated))

		report, err := workflow.Annotate(dir, []string{"gen.go"}, false, summaryProvider(t, "Demo"))
		if err != nil {
			t.Fatalf("Annotate: %v", err)
		}
		if report.Failed() {
			t.Errorf("Failed() = true for an explicit generated target: %+v", report.Diagnostics)
		}
		if !hasNotice(report.Diagnostics, "generated file explicitly selected") {
			t.Errorf("Diagnostics = %+v, want a generated-file notice", report.Diagnostics)
		}
		if len(report.Files) != 1 || !report.Files[0].Changed {
			t.Errorf("Files = %+v, want the generated file annotated", report.Files)
		}
	})
}

// TestExplicitSymlinkSkipsAreNotices covers every spelling of a target that
// reaches source through a symbolic link: an explicit linked file, a path whose
// ancestor is a link, the link itself, and a pattern anchored through it. All
// four are the policy skip traversal already reports, so all four are notices,
// none selects a file, the run stays clean, and nothing behind a link is touched
// — in a dry run and for real (section 4.3, test ISO-3).
func TestExplicitSymlinkSkipsAreNotices(t *testing.T) {
	cases := []struct {
		name   string
		target string
	}{
		{name: "explicit-linked-file", target: "link.go"},
		{name: "ancestor-link", target: "linked/a.go"},
		{name: "linked-directory", target: "linked"},
		{name: "pattern-through-link", target: "linked/..."},
	}

	for _, tc := range cases {
		for _, dryRun := range []bool{true, false} {
			t.Run(tc.name+"/"+mode(dryRun), func(t *testing.T) {
				root := tempDir(t)
				dir := root + "/base"
				// The real source sits outside the base, so a run that followed a
				// link would have to modify a file the base does not contain.
				outside := write(t, root, "outer.go", []byte(demoFixture))
				linked := write(t, root, "linkeddir/a.go", []byte(demoFixture))
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				if err := os.Symlink("../outer.go", dir+"/link.go"); err != nil {
					t.Skipf("symbolic links unavailable: %v", err)
				}
				if err := os.Symlink("../linkeddir", dir+"/linked"); err != nil {
					t.Skipf("symbolic links unavailable: %v", err)
				}

				report, err := workflow.Annotate(dir, []string{tc.target}, dryRun, summaryProvider(t, "Demo"))
				if err != nil {
					t.Fatalf("Annotate: %v", err)
				}
				if report.Failed() {
					t.Errorf("Failed() = true for a policy skip: %+v", report.Diagnostics)
				}
				if len(report.Files) != 0 {
					t.Errorf("Files = %v, want none: a path through a link is not selected", pathsOf(report))
				}
				if !hasNotice(report.Diagnostics, "symbolic link") {
					t.Errorf("Diagnostics = %+v, want a symbolic-link notice", report.Diagnostics)
				}
				for _, path := range []string{outside, linked} {
					if got := string(read(t, path)); got != demoFixture {
						t.Errorf("%s was modified behind a symbolic link", path)
					}
				}
			})
		}
	}
}

// TestPlacementSkipsAreReported covers a request the placement rules cannot
// satisfy: it is reported with its reason, the file is left alone, and the run does
// not fail (section 4.4, section 5.3).
func TestPlacementSkipsAreReported(t *testing.T) {
	dir := tempDir(t)
	write(t, dir, "demo.go", []byte(demoFixture))
	before := tree(t, dir)

	report, err := workflow.Annotate(dir, []string{"demo.go"}, false,
		func(clean syntax.File) ([]annotate.Request, error) {
			// The package clause is a never-insert zone, so this request is skipped.
			return []annotate.Request{{
				Target:     clean.Nodes[0],
				Annotation: annotate.Annotation{Fields: []annotate.Field{{Label: "Time", Value: "Θ(1)"}}},
			}}, nil
		})
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	got := only(t, report)
	if report.Failed() {
		t.Errorf("Failed() = true for a skipped placement: %v", got.Err)
	}
	if len(got.Skips) != 1 || got.Skips[0].Reason == "" {
		t.Fatalf("Skips = %+v, want one skip with a reason", got.Skips)
	}
	if got.Skips[0].Line <= 0 {
		t.Errorf("Skips[0].Line = %d, want the target's physical line", got.Skips[0].Line)
	}
	if got.Changed {
		t.Error("Changed = true, want the file left alone")
	}
	requireTreeUnchanged(t, before, tree(t, dir))
}

// TestIsolationKeepsUnselectedFilesUntouched is modification isolation: a run
// changes only the files it selected, and everything else in the tree — the module
// file, a sibling, vendor, testdata, and hidden directories — is byte-identical
// afterwards (sections 5.7, 6.1; tests TGT-1 and ISO-1).
func TestIsolationKeepsUnselectedFilesUntouched(t *testing.T) {
	dir := tempDir(t)
	const module = "module demo\n\ngo 1.27\n"
	write(t, dir, "go.mod", []byte(module))
	write(t, dir, "demo.go", []byte(demoFixture))
	write(t, dir, "sibling.go", []byte(demoFixture))
	write(t, dir, "sub/nested.go", []byte(demoFixture))
	write(t, dir, "vendor/dep.go", []byte(demoFixture))
	write(t, dir, "testdata/fixture.go", []byte(demoFixture))
	write(t, dir, ".hidden/secret.go", []byte(demoFixture))

	// Only one file is selected, so every other path is outside the modification
	// scope whether or not discovery could have reached it.
	report, err := workflow.Annotate(dir, []string{"demo.go"}, false, summaryProvider(t, "Demo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if report.Failed() {
		t.Fatalf("Failed() = true: %v", report.Files[0].Err)
	}
	if len(report.Files) != 1 || report.Files[0].Path != "demo.go" {
		t.Fatalf("selected %+v, want only demo.go", pathsOf(report))
	}

	for name, want := range map[string]string{
		"go.mod":              module,
		"sibling.go":          demoFixture,
		"sub/nested.go":       demoFixture,
		"vendor/dep.go":       demoFixture,
		"testdata/fixture.go": demoFixture,
		".hidden/secret.go":   demoFixture,
	} {
		if got := string(read(t, dir+"/"+name)); got != want {
			t.Errorf("%s was modified", name)
		}
	}
	if got := string(read(t, dir+"/demo.go")); !strings.Contains(got, "gobigo:begin") {
		t.Error("the selected file was not annotated")
	}
}

// TestStandaloneFileNeedsNoModule covers a lone file with no module metadata and
// an unresolved call: selection, discovery, and planning need no type information
// (test TGT-3).
func TestStandaloneFileNeedsNoModule(t *testing.T) {
	dir := tempDir(t)
	const standalone = "package solo\n\nfunc Solo(n int) int {\n\treturn mystery(n)\n}\n"
	write(t, dir, "solo.go", []byte(standalone))

	report, err := workflow.Annotate(dir, []string{"solo.go"}, false, summaryProvider(t, "Solo"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if report.Failed() {
		t.Fatalf("Failed() = true: %v", report.Files[0].Err)
	}
	if !report.Files[0].Changed {
		t.Error("Changed = false, want the file annotated")
	}
	if got := string(read(t, dir+"/solo.go")); !strings.Contains(got, "gobigo:begin") {
		t.Errorf("the standalone file was not annotated: %q", got)
	}
}

// mode names a run for a subtest.
func mode(dryRun bool) string {
	if dryRun {
		return "dry-run"
	}
	return "real"
}

// only returns the single file result, failing the test when there is not one.
func only(t *testing.T, report workflow.Report) workflow.FileResult {
	t.Helper()
	if len(report.Files) != 1 {
		t.Fatalf("got %d file results, want 1", len(report.Files))
	}
	return report.Files[0]
}

// hasClass reports whether the findings hold one of the given classification.
func hasClass(findings []annotate.Finding, class annotate.Class) bool {
	for _, finding := range findings {
		if finding.Class == class {
			return true
		}
	}
	return false
}

// hasNotice reports whether the diagnostics hold an informational notice whose
// message contains want.
func hasNotice(diagnostics []targets.Diagnostic, want string) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Level == targets.LevelNotice && strings.Contains(diagnostic.Message, want) {
			return true
		}
	}
	return false
}

// pathsOf lists the display paths in a report, for a failure message.
func pathsOf(report workflow.Report) []string {
	paths := make([]string, 0, len(report.Files))
	for _, file := range report.Files {
		paths = append(paths, file.Path)
	}
	return paths
}
