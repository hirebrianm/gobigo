package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests reproduce the physical source selection blocker through the real
// command: a target spelled with an alternate case selected the entry under the
// caller's spelling instead of the stored one, duplicating findings across
// spellings of one directory, splitting the directory the file-mode shadow guard
// groups, and letting package mode skip an active file. Selection now converges
// on the stored spelling where the file system can prove it, and refuses with a
// selection error where it cannot, so a run never reports a verdict it cannot
// support. The file system's behavior is probed at runtime; no test assumes a
// platform rule.

// alternateSpelling reports whether dir holds stored and also accepts alt as
// another spelling of that one entry, by asking the file system whether the two
// paths denote one object.
func alternateSpelling(t *testing.T, dir, stored, alt string) bool {
	t.Helper()
	fi, err := os.Lstat(filepath.Join(dir, stored))
	if err != nil {
		return false
	}
	fj, err := os.Lstat(filepath.Join(dir, alt))
	if err != nil {
		return false
	}
	return alt != stored && os.SameFile(fi, fj)
}

// convergence is one reproduction in which several spellings denote one
// selection: every run must report exactly what the identically spelled control
// run reports, in either order.
type convergence struct {
	name  string
	files map[string]string
	flags []string
	// alternate names the entry the runs spell differently, and alt the spelling
	// they use. A run is skipped when the file system does not accept the
	// alternate as one entry.
	alternate string
	alt       string
	// control is the invocation stated with the stored spellings, and runs the
	// invocations stated with the alternate spelling.
	control []string
	runs    [][]string
	// The control's own report is the expectation every run is compared against:
	// want are the phrases it must state, avoid the strings it must not contain,
	// and once the phrases that must appear exactly once, so a duplicated
	// selection cannot pass as a single one.
	code  int
	want  []string
	avoid []string
	once  []string
}

// TestCheckAlternateSpellingsConverge drives the reproductions through the real
// command: the shadowed-Boolean pair, an active file in package mode, a
// directory anchor and a single file, each stated with an alternate spelling.
func TestCheckAlternateSpellingsConverge(t *testing.T) {
	const activeFile = "package demo\n\nfunc Work(n int) int { c := 0; for range n { c++ }; return c }\n"
	const goodFile = "package demo\n\nfunc Good() int { return 1 }\n"
	tests := []convergence{
		{
			name:      "shadowed siblings stay in one directory",
			files:     map[string]string{"dir/ops.go": booleanOps, "dir/names.go": booleanNames},
			flags:     []string{"check", "--max-time=constant"},
			alternate: "dir",
			alt:       "DIR",
			control:   []string{"dir/ops.go", "dir/names.go"},
			runs: [][]string{
				{"dir/ops.go", "DIR/names.go"},
				{"DIR/names.go", "dir/ops.go"},
				// Overlapping spellings of one directory select each file once.
				{"dir", "DIR"},
			},
			code: checkInconclusive,
			want: []string{
				"dir/ops.go: func Equal, line 2: unknown",
				"is shadowed by dir/names.go line 2",
				"evaluated 1 declaration",
				"0 within, 0 over, 1 inconclusive",
				"outcome: inconclusive",
			},
			avoid: []string{"DIR/"},
			once:  []string{"func Equal, line 2"},
		},
		{
			name:      "an active file is recognized in package mode",
			files:     map[string]string{"p/good.go": goodFile, "p/work.go": activeFile},
			flags:     []string{"check", "--package", "--max-time=constant"},
			alternate: "p/work.go",
			alt:       "p/WORK.go",
			control:   []string{"p/good.go", "p/work.go"},
			runs: [][]string{
				{"p/good.go", "p/WORK.go"},
				{"p/WORK.go", "p/good.go"},
			},
			code: checkNeedsImprovement,
			want: []string{
				"p/work.go: func Work, line 3: Θ(1 + N)",
				"p/good.go: func Good, line 3: Θ(1)",
				"evaluated 2 declarations",
				"1 within, 1 over, 0 inconclusive",
				"outcome: needs improvement",
			},
			avoid: []string{"WORK.go", "skipped"},
			once:  []string{"func Work, line 3"},
		},
		{
			name:      "a directory anchor groups the whole directory",
			files:     map[string]string{"p/good.go": goodFile, "p/work.go": activeFile},
			flags:     []string{"check", "--package", "--max-time=constant"},
			alternate: "p",
			alt:       "P",
			control:   []string{"p/good.go", "p/work.go"},
			runs:      [][]string{{"P"}},
			code:      checkNeedsImprovement,
			want: []string{
				"p/work.go: func Work, line 3: Θ(1 + N)",
				"p/good.go: func Good, line 3: Θ(1)",
				"1 within, 1 over, 0 inconclusive",
			},
			avoid: []string{"P/"},
			once:  []string{"func Work, line 3"},
		},
		{
			name:      "one file alone is still evaluated",
			files:     map[string]string{"p/good.go": goodFile, "p/work.go": activeFile},
			flags:     []string{"check", "--package", "--max-time=constant"},
			alternate: "p/work.go",
			alt:       "p/WORK.go",
			control:   []string{"p/work.go"},
			runs:      [][]string{{"p/WORK.go"}},
			code:      checkNeedsImprovement,
			want:      []string{"p/work.go: func Work, line 3: Θ(1 + N)", "1 over"},
			avoid:     []string{"WORK.go", "skipped"},
			once:      []string{"func Work, line 3"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := workspace(t, tt.files)
			before := snapshotTree(t, root)
			if !alternateSpelling(t, root, tt.alternate, tt.alt) {
				t.Skip("file system does not accept an alternate spelling of one entry")
			}
			wantStdout, wantStderr, wantCode := execute(t, append(append([]string{}, tt.flags...), tt.control...)...)
			if wantCode != tt.code || wantStderr != "" {
				t.Fatalf("control %v: code %d, %s\n%s", tt.control, wantCode, wantStderr, wantStdout)
			}
			// The control's report is the expectation every run below is compared
			// against, so the control's own content is what must be checked;
			// comparing it with itself would prove nothing.
			flat := flatten(wantStdout)
			for _, want := range tt.want {
				if !strings.Contains(flat, want) {
					t.Errorf("control %v missing %q:\n%s", tt.control, want, wantStdout)
				}
			}
			for _, avoid := range tt.avoid {
				if strings.Contains(wantStdout+wantStderr, avoid) {
					t.Errorf("control %v reported %q:\n%s", tt.control, avoid, wantStdout)
				}
			}
			for _, once := range tt.once {
				if n := strings.Count(flat, once); n != 1 {
					t.Errorf("control %v stated %q %d times:\n%s", tt.control, once, n, wantStdout)
				}
			}
			for _, run := range tt.runs {
				stdout, stderr, code := execute(t, append(append([]string{}, tt.flags...), run...)...)
				if code != wantCode || stderr != wantStderr || stdout != wantStdout {
					t.Errorf("%v differs from the identical-spelling run (code %d, stderr %q):\n%s\nwant:\n%s",
						run, code, stderr, stdout, wantStdout)
				}
			}
			requireTreeUnchanged(t, root, before)
		})
	}
}

// TestReportedPathsAgreeUnderAlternateWorkingDirectory reopens the same
// blocker from the reporting side. Selection names a selected path with the
// stored spelling of the entry it denotes, while the working directory keeps the
// spelling the shell exported in PWD and the process reads it back with. A
// reported path is relative to the working directory and absolute outside it, so
// a base spelled differently from its own stored entry climbs out of it and
// turns every path beneath it — and every diff header — into an absolute path.
// The same invocations must report exactly the same bytes from either spelling.
func TestReportedPathsAgreeUnderAlternateWorkingDirectory(t *testing.T) {
	const demo = "package demo\n\nfunc A() int { return 1 }\n"
	root := physicalTempDir(t)
	write(t, filepath.Join(root, "spelled", "demo.go"), demo)
	if !alternateSpelling(t, root, "spelled", "SPELLED") {
		t.Skip("file system does not accept an alternate-case spelling of one entry")
	}
	// One invocation per report the run prints — the check report in text and in
	// JSON, in file and in package mode, the analysis heading, and the preview
	// diff a write command prints for a file it did not touch — and the phrases
	// each has to state to have named the file relatively. The target is part of
	// the invocation, not of the report, so every phrase is a rendered path.
	invocations := []struct {
		args []string
		want []string
	}{
		{[]string{"check", "--json", "--max-time=constant", "demo.go"},
			[]string{`"path":"demo.go"`, `"file":"demo.go"`}},
		{[]string{"check", "--json", "--package", "--max-time=constant", "demo.go"},
			[]string{`"path":"demo.go"`, `"file":"demo.go"`}},
		{[]string{"check", "--max-time=constant", "demo.go"}, []string{"demo.go: func A"}},
		{[]string{"analyze", "demo.go"}, []string{"\ndemo.go\n"}},
		{[]string{"annotate", "--dry-run", "demo.go"}, []string{"--- a/demo.go", "+++ b/demo.go"}},
	}
	// outcome is one invocation's own streams and status, compared as they are.
	type outcome struct {
		stdout string
		stderr string
		code   int
	}
	under := func(dir string) []outcome {
		t.Chdir(dir)
		t.Setenv("PWD", dir)
		// The reproduction only exists when the working directory is read back
		// the way it was spelled; without that both runs are the same run.
		if got, err := os.Getwd(); err != nil || got != dir {
			t.Skipf("os.Getwd returns %q, %v, not the working directory %q", got, err, dir)
		}
		outcomes := make([]outcome, 0, len(invocations))
		for _, invocation := range invocations {
			stdout, stderr, code := execute(t, invocation.args...)
			outcomes = append(outcomes, outcome{stdout: stdout, stderr: stderr, code: code})
		}
		return outcomes
	}

	// The stored spelling is the expectation, and it has to state the relative
	// path itself: two runs that both leaked the absolute path would compare
	// equal and prove nothing.
	control := under(filepath.Join(root, "spelled"))
	for i, invocation := range invocations {
		report := control[i]
		if report.code != exitSuccess {
			t.Errorf("%v: exit code = %d, want %d (%s)", invocation.args, report.code, exitSuccess, report.stderr)
		}
		text := report.stdout + report.stderr
		for _, want := range invocation.want {
			if !strings.Contains(text, want) {
				t.Errorf("%v does not report %q:\n%s", invocation.args, want, text)
			}
		}
		if strings.Contains(text, root) {
			t.Errorf("%v reports an absolute path:\n%s", invocation.args, text)
		}
	}
	alternate := under(filepath.Join(root, "SPELLED"))
	for i, invocation := range invocations {
		if alternate[i] != control[i] {
			t.Errorf("%v differs from the stored-spelling working directory\nwant: %+v\ngot:  %+v",
				invocation.args, control[i], alternate[i])
		}
	}
}

// TestAbsoluteTargetUnderUnlistableParentReportsRelative keeps one further
// discrepancy closed. Where the working directory's own parent cannot be
// listed, no listing settles the spelling of the working directory or of the
// directory an absolute target names, so both keep the spelling they were
// validated with: the report base carries the one the shell exported and the
// target carries the one it was written with. Both name one directory, which
// identity proves, so the file is named the same way whichever spelling the
// target used — and a file outside that directory stays absolute.
func TestAbsoluteTargetUnderUnlistableParentReportsRelative(t *testing.T) {
	const demo = "package demo\n\nfunc A() int { return 1 }\n"
	root := physicalTempDir(t)
	write(t, filepath.Join(root, "closed", "spelled", "demo.go"), demo)
	write(t, filepath.Join(root, "closed", "spelled", "deep", "other.go"), demo)
	write(t, filepath.Join(root, "closed", "elsewhere", "other.go"), demo)
	write(t, filepath.Join(root, "outside.go"), demo)
	if !alternateSpelling(t, root, "closed/spelled", "closed/SPELLED") {
		t.Skip("file system does not accept an alternate-case spelling of one entry")
	}
	unlistable(t, filepath.Join(root, "closed"))
	t.Chdir(filepath.Join(root, "closed", "SPELLED"))
	t.Setenv("PWD", filepath.Join(root, "closed", "SPELLED"))
	if got, err := os.Getwd(); err != nil || got != filepath.Join(root, "closed", "SPELLED") {
		t.Skipf("os.Getwd returns %q, %v, not the working directory", got, err)
	}

	for _, invocation := range []struct {
		name  string
		args  []string
		want  string
		avoid string
	}{
		{"a file named by the other spelling", []string{
			"check", "--json", "--max-time=constant", filepath.Join(root, "closed", "spelled", "demo.go"),
		}, `"path":"demo.go"`, root},
		{"a descendant named by the other spelling", []string{
			"check", "--json", "--max-time=constant", filepath.Join(root, "closed", "spelled", "deep"),
		}, `"path":"deep/other.go"`, root},
		{"a preview header for the other spelling", []string{
			"annotate", "--dry-run", filepath.Join(root, "closed", "spelled", "demo.go"),
		}, "--- a/demo.go", root},
		{"a file outside the directory stays absolute", []string{
			"check", "--json", "--max-time=constant", filepath.Join(root, "outside.go"),
		}, `"path":"` + filepath.Join(root, "outside.go") + `"`, ""},
		{"a sibling directory at the same depth stays absolute", []string{
			"check", "--json", "--max-time=constant", filepath.Join(root, "closed", "elsewhere"),
		}, `"path":"` + filepath.Join(root, "closed", "elsewhere", "other.go") + `"`, ""},
		// The package heading names the directory the files sit in, so the same
		// directory the base names has to come back as the base itself: the
		// heading is "." and not the base's own name, and not an absolute path.
		{"a package heading for the directory the base names", []string{
			"check", "--package", "--max-time=constant", filepath.Join(root, "closed", "spelled"),
		}, "Package files in .:", root},
		{"a package heading for a sibling stays absolute", []string{
			"check", "--package", "--max-time=constant", filepath.Join(root, "closed", "elsewhere"),
		}, filepath.Join(root, "closed", "elsewhere") + ":", ""},
	} {
		t.Run(invocation.name, func(t *testing.T) {
			stdout, stderr, code := execute(t, invocation.args...)
			if code != exitSuccess {
				t.Fatalf("exit code = %d, want %d (%s)", code, exitSuccess, stderr)
			}
			text := stdout + stderr
			if !strings.Contains(text, invocation.want) {
				t.Errorf("the report does not state %q:\n%s", invocation.want, text)
			}
			if invocation.avoid != "" && strings.Contains(text, invocation.avoid) {
				t.Errorf("the report leaks %q:\n%s", invocation.avoid, text)
			}
		})
	}
}

// TestCheckRefusesUnsettledSpellings covers the spellings the file system
// cannot settle. Each must fail the run with an actionable selection error:
// exit 1, no JSON report, and no outcome stated. The target is refused rather
// than written to, so the write commands fail too.
func TestCheckRefusesUnsettledSpellings(t *testing.T) {
	const activeFile = "package demo\n\nfunc Work(n int) int { c := 0; for range n { c++ }; return c }\n"
	const goodFile = "package demo\n\nfunc Good() int { return 1 }\n"
	tests := []struct {
		name  string
		files map[string]string
		// arrange adds the fixture the reproduction needs and skips the row when
		// the file system cannot produce the required condition.
		arrange func(t *testing.T, root string)
		// snapshot records the tree before the runs. An unlistable-directory row
		// leaves it off: walking that tree is exactly what the arrangement
		// forbids.
		snapshot bool
		flags    []string
		targets  []string
		reason   string
	}{
		{
			name:  "hard-linked siblings leave an alternate spelling ambiguous",
			files: map[string]string{"p/good.go": goodFile, "p/work.go": activeFile},
			arrange: func(t *testing.T, root string) {
				// A second name for the active file, with no .go extension, so
				// the package keeps one active file and the alternate spelling
				// has two entries to choose between.
				if err := os.Link(filepath.Join(root, "p", "work.go"), filepath.Join(root, "p", "backup")); err != nil {
					t.Skipf("hard links unavailable: %v", err)
				}
				if !alternateSpelling(t, root, "p/work.go", "p/WORK.go") {
					t.Skip("file system does not accept an alternate spelling of one entry")
				}
			},
			snapshot: true,
			// The reproduction is the package-mode one: the ambiguous spelling
			// must be refused before the loader could skip the active file.
			flags:   []string{"check", "--json", "--package", "--max-time=constant"},
			targets: []string{"p/good.go", "p/WORK.go"},
			reason:  "several entries",
		},
		{
			name: "conflicting directory spellings cannot be confirmed",
			files: map[string]string{
				"closed/inner/nested/ops.go":   booleanOps,
				"closed/inner/nested/names.go": booleanNames,
			},
			arrange: func(t *testing.T, root string) {
				closed := filepath.Join(root, "closed")
				if !alternateSpelling(t, closed, "inner", "INNER") {
					t.Skip("file system does not accept an alternate spelling of one entry")
				}
				unlistable(t, closed)
			},
			flags:   []string{"check", "--json", "--max-time=constant"},
			targets: []string{"closed/inner/nested/ops.go", "closed/INNER/nested/names.go"},
			reason:  "cannot confirm the stored spelling",
		},
		{
			name:  "one file and a variant of its name under an unlistable directory",
			files: map[string]string{"closed/good.go": goodFile, "closed/work.go": activeFile},
			arrange: func(t *testing.T, root string) {
				closed := filepath.Join(root, "closed")
				if !alternateSpelling(t, closed, "work.go", "WORK.go") {
					t.Skip("file system does not accept an alternate spelling of one entry")
				}
				unlistable(t, closed)
			},
			flags:   []string{"check", "--json", "--max-time=constant"},
			targets: []string{"closed/work.go", "closed/WORK.go"},
			reason:  "cannot confirm the stored spelling",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := workspace(t, tt.files)
			tt.arrange(t, root)
			var before map[string]treeEntry
			if tt.snapshot {
				before = snapshotTree(t, root)
			}
			for _, order := range [][]string{tt.targets, reverse(tt.targets)} {
				// No machine-readable verdict is emitted for a failed run.
				stdout, stderr, code := execute(t, append(append([]string{}, tt.flags...), order...)...)
				if code != exitFailure {
					t.Errorf("%v: code %d, want %d\n%s\n%s", order, code, exitFailure, stdout, stderr)
				}
				if stdout != "" {
					t.Errorf("%v emitted a report:\n%s", order, stdout)
				}
				if !strings.Contains(stderr, tt.reason) {
					t.Errorf("%v missing the refusal %q:\n%s", order, tt.reason, stderr)
				}
				// A refused target is not written to either: the write commands
				// fail before planning anything for it.
				stdout, stderr, code = execute(t, append([]string{"annotate", "--dry-run"}, order...)...)
				if code != exitFailure {
					t.Errorf("annotate %v: code %d, want %d\n%s\n%s", order, code, exitFailure, stdout, stderr)
				}
				if !strings.Contains(stderr, tt.reason) {
					t.Errorf("annotate %v missing the refusal %q:\n%s", order, tt.reason, stderr)
				}
			}
			if before != nil {
				requireTreeUnchanged(t, root, before)
			}
		})
	}
}

// reverse returns names in the opposite order, so both argument orders are
// checked without restating the fixture.
func reverse(names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[len(names)-1-i] = name
	}
	return out
}

// unlistable makes dir traversable but not listable, and skips the row when the
// directory can still be read: a privileged run may still list it, and the
// refusal under test is only observable when the listing really fails.
func unlistable(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o111); err != nil {
		t.Skipf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("the directory is still listable")
	}
}

// TestCheckAlternateSpellingKeepsLinkPolicy verifies that remapping spellings
// never rescues a traversal the symbolic-link policy refuses: a target spelled
// through a link is still reported and skipped, a symlinked directory still
// selects nothing, and a real directory selected through an alternate spelling
// still reports its symlink entries under the stored spelling.
func TestCheckAlternateSpellingKeepsLinkPolicy(t *testing.T) {
	root := workspace(t, map[string]string{
		"real/a.go": "package demo\n\nfunc A() int { return 1 }\n",
	})
	if err := os.Symlink("a.go", filepath.Join(root, "real", "link.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := os.Symlink("real", filepath.Join(root, "linkdir")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if !alternateSpelling(t, root, "real", "REAL") || !alternateSpelling(t, root, "linkdir", "LINKDIR") {
		t.Skip("file system does not accept an alternate spelling of one entry")
	}
	const (
		altReal    = "REAL"
		altLinkDir = "LINKDIR"
	)
	// No tree snapshot here: snapshotTree reads entries through symlinks, and
	// a symlinked directory cannot be recorded that way.

	t.Run("explicit file through a symlinked component", func(t *testing.T) {
		stdout, stderr, code := execute(t, "check", "--max-time=constant", filepath.Join(altReal, "link.go"))
		if code != checkInconclusive {
			t.Fatalf("code %d, %s\n%s", code, stderr, stdout)
		}
		if !strings.Contains(stderr, "symbolic link") || !strings.Contains(stderr, filepath.Join(altReal, "link.go")) {
			t.Errorf("missing the link notice for %q:\n%s", filepath.Join(altReal, "link.go"), stderr)
		}
		if strings.Contains(stdout, "a.go") {
			t.Errorf("the link was followed or selected:\n%s", stdout)
		}
	})

	t.Run("symlinked directory anchor", func(t *testing.T) {
		stdout, stderr, code := execute(t, "check", "--max-time=constant", altLinkDir)
		if code != checkInconclusive {
			t.Fatalf("code %d, %s\n%s", code, stderr, stdout)
		}
		if !strings.Contains(stderr, "symbolic link") {
			t.Errorf("missing the link notice:\n%s", stderr)
		}
		if strings.Contains(stdout, "a.go") {
			t.Errorf("the symlinked directory selected its target:\n%s", stdout)
		}
	})

	t.Run("real directory under an alternate spelling", func(t *testing.T) {
		stdout, stderr, code := execute(t, "check", "--max-time=constant", altReal)
		if code != exitSuccess {
			t.Fatalf("code %d, %s\n%s", code, stderr, stdout)
		}
		flat := flatten(stdout)
		for _, want := range []string{"real/a.go: func A, line 3: Θ(1)", "1 within", "outcome: pass"} {
			if !strings.Contains(flat, want) {
				t.Errorf("missing %q:\n%s", want, stdout)
			}
		}
		if strings.Contains(stdout, "REAL/") {
			t.Errorf("the report used an alternate spelling:\n%s", stdout)
		}
		// The symlink entry is still reported, under its stored spelling.
		if !strings.Contains(stderr, "symbolic link") || !strings.Contains(stderr, "real/link.go") {
			t.Errorf("missing the stored-spelling link notice:\n%s", stderr)
		}
	})
}
