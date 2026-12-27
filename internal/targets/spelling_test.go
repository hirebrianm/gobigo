package targets_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/targets"
)

// The file system may accept more than one spelling for one directory entry:
// case variants on macOS, canonically equivalent Unicode spellings elsewhere.
// Every test probes the file system's actual behavior at runtime; none assumes a
// platform rule.

// The two canonical forms of one base name, used to probe Unicode handling.
const (
	composedName   = "caf\u00e9.go"
	decomposedName = "cafe\u0301.go"
)

// sameEntry reports whether both paths denote the same file-system object, and
// false when either path cannot be examined.
func sameEntry(t *testing.T, a, b string) bool {
	t.Helper()
	fi, err := os.Lstat(a)
	if err != nil {
		return false
	}
	fj, err := os.Lstat(b)
	if err != nil {
		return false
	}
	return os.SameFile(fi, fj)
}

// alternateSpelling reports whether dir holds stored and also accepts alt as
// another spelling of that one entry. A case-sensitive file system, or one
// where alt collides with a distinct entry, reports false.
func alternateSpelling(t *testing.T, dir, stored, alt string) bool {
	t.Helper()
	return alt != stored && sameEntry(t, filepath.Join(dir, stored), filepath.Join(dir, alt))
}

// storedSpelling returns the name the file system stored for the entry created
// at dir/created, read back from the directory rather than assumed.
func storedSpelling(t *testing.T, dir, created string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	want, err := os.Lstat(filepath.Join(dir, created))
	if err != nil {
		t.Fatalf("Lstat(%s): %v", created, err)
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil && os.SameFile(want, info) {
			return entry.Name()
		}
	}
	t.Fatalf("entry %q not listed in %s", created, dir)
	return ""
}

// unlistable makes dir traversable but not listable, and skips the test when the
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

// selectClean resolves args against root and requires the selection to match
// want — spelled relative to root with forward separators — with no diagnostics.
func selectClean(t *testing.T, root string, args, want []string) {
	t.Helper()
	res, err := targets.Select(root, args)
	if err != nil {
		t.Fatalf("Select(%q): %v", args, err)
	}
	requireFiles(t, relative(t, root, res.Files), want)
	if len(res.Diagnostics) != 0 {
		t.Errorf("diagnostics = %v, want none", res.Diagnostics)
	}
}

// booleanPair writes the shadowed-Boolean pair ops.go and names.go into dir.
func booleanPair(t *testing.T, dir string) {
	t.Helper()
	writeString(t, filepath.Join(dir, "ops.go"), pkg+"func Equal() bool { return true == false }\n")
	writeString(t, filepath.Join(dir, "names.go"), pkg+"var true, false string\nvar A, B = &true, &false\n")
}

// TestSelectAlternateSpellingsConverge verifies that a file system accepting an
// alternate spelling of a stored name selects one entry once, for explicit
// files, directory anchors and recursive patterns alike, and that overlapping
// and permuted spellings converge on the same sorted selection.
func TestSelectAlternateSpellingsConverge(t *testing.T) {
	root := physicalTempDir(t)
	booleanPair(t, filepath.Join(root, "dir"))
	writeString(t, filepath.Join(root, "p", "good.go"), pkg+"func Good() int { return 1 }\n")
	writeString(t, filepath.Join(root, "p", "work.go"),
		pkg+"func Work(n int) int { c := 0; for range n { c++ }; return c }\n")
	if !alternateSpelling(t, root, "dir", "DIR") ||
		!alternateSpelling(t, filepath.Join(root, "dir"), "ops.go", "OPS.go") {
		t.Skip("file system does not accept alternate spellings of one entry")
	}
	tests := []struct {
		name    string
		targets []string
		want    []string
	}{
		{
			name:    "explicit file under an alternate directory",
			targets: []string{filepath.Join("DIR", "ops.go")},
			want:    []string{"dir/ops.go"},
		},
		{
			name:    "explicit file with an alternate name",
			targets: []string{filepath.Join("dir", "OPS.go")},
			want:    []string{"dir/ops.go"},
		},
		{
			name:    "both components alternate",
			targets: []string{filepath.Join("DIR", "OPS.go")},
			want:    []string{"dir/ops.go"},
		},
		{
			name:    "alternate and stored spellings deduplicate",
			targets: []string{filepath.Join("DIR", "ops.go"), filepath.Join("dir", "ops.go")},
			want:    []string{"dir/ops.go"},
		},
		{
			name:    "directory anchor",
			targets: []string{"DIR"},
			want:    []string{"dir/names.go", "dir/ops.go"},
		},
		{
			name:    "recursive pattern anchor",
			targets: []string{filepath.Join("DIR", "...")},
			want:    []string{"dir/names.go", "dir/ops.go"},
		},
		{
			name:    "overlapping directory spellings select each file once",
			targets: []string{"dir", "DIR"},
			want:    []string{"dir/names.go", "dir/ops.go"},
		},
		{
			name:    "explicit file overlaps recursive discovery",
			targets: []string{filepath.Join("DIR", "ops.go"), "./..."},
			want:    []string{"dir/names.go", "dir/ops.go", "p/good.go", "p/work.go"},
		},
		{
			// The permuted order must not change the selection.
			name:    "permutation keeps the selection stable",
			targets: []string{filepath.Join("dir", "names.go"), filepath.Join("DIR", "ops.go")},
			want:    []string{"dir/names.go", "dir/ops.go"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selectClean(t, root, tt.targets, tt.want)
		})
	}

	t.Run("selected paths load as stored", func(t *testing.T) {
		res, err := targets.Select(root, []string{filepath.Join("DIR", "OPS.go")})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		snapshots, err := source.Load(res.Files)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(snapshots) != 1 || snapshots[0].Path != filepath.Join(root, "dir", "ops.go") {
			t.Errorf("snapshots = %+v, want the stored path %q", snapshots, filepath.Join(root, "dir", "ops.go"))
		}
	})
}

// TestSelectDistinctCaseNamesStayDistinct verifies the counterpart on a
// case-sensitive file system: names that differ only in case are distinct
// entries, each spelling selects its own entry, and no selection retargets one
// name to the other.
func TestSelectDistinctCaseNamesStayDistinct(t *testing.T) {
	dir := physicalTempDir(t)
	writeString(t, filepath.Join(dir, "a.go"), pkg)
	const alt = "A.go"
	if err := os.WriteFile(filepath.Join(dir, alt), []byte(pkg+"// distinct\n"), 0o600); err != nil {
		t.Fatalf("write %s: %v", alt, err)
	}
	if sameEntry(t, filepath.Join(dir, "a.go"), filepath.Join(dir, alt)) {
		t.Skip("file system resolves the alternate case to one entry; distinct names are untestable here")
	}

	tests := []struct {
		name    string
		targets []string
		want    []string
	}{
		{name: "both names select separately", targets: []string{"a.go", alt}, want: []string{"A.go", "a.go"}},
		{name: "one name does not retarget the other", targets: []string{"a.go"}, want: []string{"a.go"}},
		{name: "directory discovery lists both entries", targets: []string{"."}, want: []string{"A.go", "a.go"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selectClean(t, dir, tt.targets, tt.want)
		})
	}

	t.Run("the exact name loads its own entry", func(t *testing.T) {
		res, err := targets.Select(dir, []string{"a.go"})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		snapshots, err := source.Load(res.Files)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(snapshots) != 1 || strings.Contains(string(snapshots[0].Data), "distinct") {
			t.Errorf("a.go loaded the wrong entry: %+v", snapshots)
		}
	})
}

// TestSelectHardLinksStaySeparate verifies that separate hard-link names are
// distinct selections even though they share one file-system object, and that
// an alternate spelling matching several of them is refused: the file system
// cannot say which entry was meant, and naming one would silently drop the
// others. The exact names stay independently selectable.
func TestSelectHardLinksStaySeparate(t *testing.T) {
	dir := physicalTempDir(t)
	writeString(t, filepath.Join(dir, "f1.go"), pkg)
	if err := os.Link(filepath.Join(dir, "f1.go"), filepath.Join(dir, "f2.go")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}

	tests := []struct {
		name    string
		targets []string
		want    []string
	}{
		{name: "both names select separately", targets: []string{"f1.go", "f2.go"}, want: []string{"f1.go", "f2.go"}},
		{name: "one name does not select the other", targets: []string{"f2.go"}, want: []string{"f2.go"}},
		{name: "directory discovery lists both entries", targets: []string{"."}, want: []string{"f1.go", "f2.go"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selectClean(t, dir, tt.targets, tt.want)
		})
	}

	const alt = "F2.go"
	if !alternateSpelling(t, dir, "f2.go", alt) {
		t.Skip("file system does not accept alternate spellings of one entry")
	}
	t.Run("an alternate spelling of a hard-linked name is refused", func(t *testing.T) {
		selectRefused(t, dir, []string{alt}, "several entries")
	})
	t.Run("the refusal leaves the exact names selected", func(t *testing.T) {
		res, err := targets.Select(dir, []string{"f1.go", "f2.go", alt})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		requireFiles(t, relative(t, dir, res.Files), []string{"f1.go", "f2.go"})
		if len(res.Diagnostics) != 1 {
			t.Errorf("diagnostics = %v, want exactly one", res.Diagnostics)
		}
		requireDiagnostic(t, res.Diagnostics, alt, "several entries")
	})
}

// TestSelectAlternateUnicodeSpelling verifies that a canonically equivalent
// Unicode spelling selects the stored entry once when the file system resolves
// both forms to one object, and that forms the file system holds as distinct
// entries are never merged.
func TestSelectAlternateUnicodeSpelling(t *testing.T) {
	dir := physicalTempDir(t)
	uni := filepath.Join(dir, "uni")
	writeString(t, filepath.Join(uni, composedName), pkg)
	stored := storedSpelling(t, uni, composedName)
	alternate := decomposedName
	if stored == decomposedName {
		// The file system normalized the name on write; the written form is the
		// spelling to probe.
		alternate = composedName
	}
	altPath := filepath.Join(uni, alternate)

	switch {
	case sameEntry(t, filepath.Join(uni, stored), altPath):
		selectClean(t, dir, []string{filepath.Join("uni", alternate)}, []string{"uni/" + stored})
		selectClean(t, dir, []string{filepath.Join("uni", alternate), filepath.Join("uni", stored)},
			[]string{"uni/" + stored})
	default:
		// The alternate may exist beside the stored form as a distinct entry on
		// file systems that hold both canonical forms.
		if err := os.WriteFile(altPath, []byte(pkg), 0o600); err != nil {
			t.Skip("file system neither aliases nor holds both Unicode spellings as distinct entries")
		}
		if sameEntry(t, filepath.Join(uni, stored), altPath) {
			t.Skip("file system neither aliases nor holds both Unicode spellings as distinct entries")
		}
		t.Run("canonical equivalents held as distinct entries stay separate", func(t *testing.T) {
			// Selection sorts by bytes, and the decomposed form sorts before the
			// composed one whatever the file system stored.
			want := []string{"uni/" + composedName, "uni/" + decomposedName}
			slices.Sort(want)
			selectClean(t, dir, []string{
				filepath.Join("uni", composedName),
				filepath.Join("uni", decomposedName),
			}, want)
		})
	}
}

// TestSelectAlternateSpellingKeepsLinkPolicy verifies that remapping never
// rescues a traversal the symbolic-link policy refuses: a target spelled
// through a symlinked component is still reported and skipped, a symlinked
// directory anchor still selects nothing, and discovery of a real directory
// still reports its symlink entries.
func TestSelectAlternateSpellingKeepsLinkPolicy(t *testing.T) {
	root := physicalTempDir(t)
	writeString(t, filepath.Join(root, "real", "a.go"), pkg)
	if err := os.Symlink("a.go", filepath.Join(root, "real", "link.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := os.Symlink("real", filepath.Join(root, "linkdir")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if !alternateSpelling(t, root, "real", "REAL") || !alternateSpelling(t, root, "linkdir", "LINKDIR") {
		t.Skip("file system does not accept alternate spellings of one entry")
	}
	const (
		altReal    = "REAL"
		altLinkDir = "LINKDIR"
	)

	t.Run("explicit file through a symlinked component", func(t *testing.T) {
		selectRefused(t, root, []string{filepath.Join(altReal, "link.go")}, "symbolic link")
	})

	t.Run("symlinked directory anchor", func(t *testing.T) {
		selectRefused(t, root, []string{altLinkDir}, "symbolic link")
	})

	t.Run("real directory under an alternate spelling", func(t *testing.T) {
		res, err := targets.Select(root, []string{altReal})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		requireFiles(t, relative(t, root, res.Files), []string{"real/a.go"})
		// The discovery diagnostic names the entry under its stored spelling,
		// however the anchor was spelled.
		requireEntryDiagnostic(t, res.Diagnostics, filepath.Join(root, "real", "link.go"), "symbolic link")
	})
}

// TestSelectNormalizesBaseSpelling verifies that a base spelled with an
// alternate case still yields stored spellings: the base's own physical form
// can carry the alternate spelling, because resolution accepts the base as
// spelled and only the file system knows the stored name.
func TestSelectNormalizesBaseSpelling(t *testing.T) {
	root := physicalTempDir(t)
	writeString(t, filepath.Join(root, "Work", "ops.go"), pkg+"func A() int { return 1 }\n")
	writeString(t, filepath.Join(root, "Work", "names.go"), pkg)
	altBase := filepath.Join(root, "WORK")
	if !sameEntry(t, filepath.Join(root, "Work"), altBase) {
		t.Skip("file system does not accept an alternate-case spelling of the base")
	}
	// The selection is compared against the real root, because the alternate
	// base denotes that directory and filepath.Rel is lexical.
	res, err := targets.Select(altBase, []string{"ops.go", "."})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	requireFiles(t, relative(t, root, res.Files), []string{"Work/names.go", "Work/ops.go"})
	if len(res.Diagnostics) != 0 {
		t.Errorf("diagnostics = %v, want none", res.Diagnostics)
	}
	if strings.Contains(strings.Join(res.Files, string(filepath.Separator)), "WORK") {
		t.Errorf("selected paths kept the alternate base spelling: %q", res.Files)
	}
}

// TestDisplayBaseNamesTheBaseAsSelectionNamesIt verifies the other half of the
// same mapping: the base a report is relative to carries the stored spellings
// the selected paths beneath it carry, so one path is relative however the base
// was spelled. Where no listing settled a component the validated spelling is
// kept rather than guessed, because a report needs a base to be relative to even
// where selection would drop the target.
func TestDisplayBaseNamesTheBaseAsSelectionNamesIt(t *testing.T) {
	root := physicalTempDir(t)
	writeString(t, filepath.Join(root, "Work", "ops.go"), pkg+"func A() int { return 1 }\n")
	altBase := filepath.Join(root, "WORK")
	aliased := sameEntry(t, filepath.Join(root, "Work"), altBase)
	if !aliased {
		// A case-sensitive file system holds WORK as an entry of its own, so the
		// entry has to exist for the base to resolve, and it has to stay distinct
		// from Work.
		if err := os.Mkdir(altBase, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", altBase, err)
		}
		if sameEntry(t, filepath.Join(root, "Work"), altBase) {
			t.Fatal("the two spellings denote one entry after all")
		}
	}

	t.Run("a distinct entry keeps its own spelling", func(t *testing.T) {
		// The exact spelling is the stored one, so no identity evidence is
		// involved and every component is confirmed.
		if aliased {
			t.Skip("the two spellings are one entry, so neither is distinct")
		}
		if got := requireDisplayBase(t, altBase).Dir(); got != altBase {
			t.Errorf("Dir() = %q, want it unchanged", got)
		}
	})
	if !aliased {
		t.Skip("file system does not accept an alternate-case spelling of the base")
	}

	base := requireDisplayBase(t, altBase)
	want := filepath.Join(root, "Work")
	if got := base.Dir(); got != want {
		t.Errorf("Dir() = %q, want the stored spelling %q", got, want)
	}
	// The selected paths sit beneath it, which is what lets a report be relative.
	res, err := targets.Select(altBase, []string{"ops.go"})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	requireFiles(t, relative(t, root, res.Files), []string{"Work/ops.go"})
	if len(res.Files) == 1 && filepath.Dir(res.Files[0]) != base.Dir() {
		t.Errorf("the selected path sits under %q, not the reported base %q", res.Files[0], base.Dir())
	}

	t.Run("an unlistable ancestor keeps the validated spelling", func(t *testing.T) {
		// The base's own parent cannot be listed, so nothing proves which entry
		// WORK denotes and the spelling the caller used stands. Selection keeps
		// the same spelling beneath it, so the two halves still agree.
		closed := filepath.Join(root, "closed")
		writeString(t, filepath.Join(closed, "Work", "ops.go"), pkg)
		altClosed := filepath.Join(closed, "WORK")
		if !sameEntry(t, filepath.Join(closed, "Work"), altClosed) {
			t.Skip("file system does not accept an alternate-case spelling of the base")
		}
		unlistable(t, closed)
		base := requireDisplayBase(t, altClosed)
		if got := base.Dir(); got != altClosed {
			t.Errorf("Dir() = %q, want the validated spelling kept", got)
		}
		res, err := targets.Select(altClosed, []string{"ops.go"})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		requireFiles(t, relative(t, closed, res.Files), []string{"WORK/ops.go"})
		if len(res.Files) == 1 && filepath.Dir(res.Files[0]) != base.Dir() {
			t.Errorf("the selected path sits under %q, not the reported base %q", res.Files[0], base.Dir())
		}
	})
}

// TestDisplayBaseProvesIdentityAtTheBaseDepth covers what the identity fallback
// names and what it leaves alone. The base below keeps the validated spelling,
// because the directory holding it cannot be listed, so a path the base does not
// name lexically has to earn a relative rendering: the directory it shares with
// the base at the base's own depth is examined, and only on identity is the path
// spelled like the base. A different directory at that depth, a descendant of
// one, a path above it, and a directory that cannot be examined all stay
// absolute.
func TestDisplayBaseProvesIdentityAtTheBaseDepth(t *testing.T) {
	root := physicalTempDir(t)
	closed := filepath.Join(root, "closed")
	writeString(t, filepath.Join(closed, "base", "ops.go"), pkg)
	writeString(t, filepath.Join(closed, "elsewhere", "ops.go"), pkg)
	writeString(t, filepath.Join(root, "outside.go"), pkg)
	unlistable(t, closed)

	base := requireDisplayBase(t, filepath.Join(closed, "base"))
	if got := base.Dir(); got != filepath.Join(closed, "base") {
		t.Errorf("Dir() = %q, want the validated spelling kept", got)
	}

	t.Run("the directory the two share is proved", func(t *testing.T) {
		alias := filepath.Join(closed, "BASE")
		if !sameEntry(t, filepath.Join(closed, "base"), alias) {
			t.Skip("file system does not accept an alternate-case spelling of one entry")
		}
		// A path that names the base comes back as the base, so a report states
		// the directory rather than climbing out of it.
		if got := base.For(alias); got != base.Dir() {
			t.Errorf("For(%q) = %q, want the base %q", alias, got, base.Dir())
		}
		deeper := filepath.Join(alias, "deep", "ops.go")
		want := filepath.Join(base.Dir(), "deep", "ops.go")
		if got := base.For(deeper); got != want {
			t.Errorf("For(%q) = %q, want %q", deeper, got, want)
		}
	})
	// The base itself always exists: a base that does not is a resolution error,
	// so an unavailable path here is one beside the base, never beneath it.
	for _, tc := range []struct {
		name string
		path string
	}{
		{"another directory at the same depth", filepath.Join(closed, "elsewhere", "ops.go")},
		{"a descendant of another directory", filepath.Join(closed, "elsewhere", "deep", "ops.go")},
		{"a directory that cannot be examined", filepath.Join(closed, "gone", "ops.go")},
		{"a path above the base", filepath.Join(root, "outside.go")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := base.For(tc.path); got != tc.path {
				t.Errorf("For(%q) = %q, want the absolute path unchanged", tc.path, got)
			}
		})
	}
}

// TestSelectUnconfirmedDirectorySpellings verifies the refusal for a directory
// the file system will not list: two spellings of one directory that no listing
// can confirm must not split the selection in two, at the files' own parent or
// at any ancestor above them, while paths under a single spelling select
// normally.
func TestSelectUnconfirmedDirectorySpellings(t *testing.T) {
	// leaf is the path under the unlistable closed parent that holds the pair;
	// the conflict is probed at the files' parent for a shallow leaf and at an
	// ancestor for a deep one.
	for _, leaf := range []struct {
		name string
		path []string
	}{{"parent", []string{"dir"}}, {"ancestor", []string{"inner", "nested"}}} {
		t.Run(leaf.name, func(t *testing.T) {
			root := physicalTempDir(t)
			closed := filepath.Join(root, "closed")
			booleanPair(t, filepath.Join(append([]string{closed}, leaf.path...)...))
			// The alternate spelling is of the first component beneath closed,
			// the component whose listing the closed parent denies.
			if !alternateSpelling(t, closed, leaf.path[0], strings.ToUpper(leaf.path[0])) {
				t.Skip("file system does not accept alternate spellings of one entry")
			}
			unlistable(t, closed)
			shallow := len(leaf.path) == 1
			under := filepath.Join(append([]string{"closed"}, leaf.path...)...)
			altUnder := filepath.Join(append([]string{"closed", strings.ToUpper(leaf.path[0])}, leaf.path[1:]...)...)

			t.Run("one spelling selects normally", func(t *testing.T) {
				// Both files of the pair stay together under the single spelling.
				selectClean(t, root, []string{
					filepath.Join(under, "ops.go"),
					filepath.Join(under, "names.go"),
				}, []string{under + "/names.go", under + "/ops.go"})
			})

			t.Run("conflicting spellings are refused in either order", func(t *testing.T) {
				for _, order := range [][]string{
					{filepath.Join(under, "ops.go"), filepath.Join(altUnder, "names.go")},
					{filepath.Join(altUnder, "names.go"), filepath.Join(under, "ops.go")},
				} {
					res := selectRefused(t, root, order, "cannot confirm the stored spelling")
					requireTargets(t, res.Diagnostics, order)
				}
			})

			switch {
			case shallow:
				// closed/DIR selects the pair under the alternate spelling and
				// conflicts with the explicit file beneath the stored one.
				t.Run("an alternately spelled anchor conflicts too", func(t *testing.T) {
					selectRefused(t, root, []string{
						filepath.Join("closed", "DIR"),
						filepath.Join(under, "ops.go"),
					}, "cannot confirm the stored spelling")
				})
			default:
				t.Run("a recursive anchor conflicts with an explicit spelling", func(t *testing.T) {
					selectRefused(t, root, []string{
						filepath.Join(altUnder, "..."),
						filepath.Join(under, "ops.go"),
					}, "cannot confirm the stored spelling")
				})

				t.Run("an anchor that selects nothing leaves the spelling usable", func(t *testing.T) {
					// closed/INNER holds no direct .go files, so the directory
					// target selects nothing and only one spelling places files.
					res, err := targets.Select(root, []string{
						filepath.Join("closed", strings.ToUpper(leaf.path[0])),
						filepath.Join(under, "ops.go"),
					})
					if err != nil {
						t.Fatalf("Select: %v", err)
					}
					requireFiles(t, relative(t, root, res.Files), []string{under + "/ops.go"})
					requireDiagnostic(t, res.Diagnostics, filepath.Join("closed", strings.ToUpper(leaf.path[0])),
						"no eligible Go source files")
				})

				t.Run("interleaved failures keep the argument order", func(t *testing.T) {
					res, err := targets.Select(root, []string{
						filepath.Join(under, "ops.go"),
						"missing.go",
						filepath.Join(altUnder, "names.go"),
					})
					if err != nil {
						t.Fatalf("Select: %v", err)
					}
					requireTargets(t, res.Diagnostics, []string{
						filepath.Join(under, "ops.go"),
						"missing.go",
						filepath.Join(altUnder, "names.go"),
					})
				})
			}
		})
	}
}

// TestSelectUnconfirmedFileSpellings verifies the counterpart of a split
// directory for one file: under a directory that cannot be read, two spellings
// of one entry cannot be told apart from two distinct entries, so selecting both
// is refused rather than reporting the same declaration twice. One spelling
// still selects normally, a directory below it still selects, and on a
// case-sensitive file system two names the file system holds apart stay
// separately selectable.
func TestSelectUnconfirmedFileSpellings(t *testing.T) {
	root := physicalTempDir(t)
	closed := filepath.Join(root, "closed")
	writeString(t, filepath.Join(closed, "ops.go"), pkg)
	writeString(t, filepath.Join(closed, "inner", "deep.go"), pkg)
	// Which of the two cases this file system produces decides the expectation;
	// the refusal is only observable when the directory really cannot be read.
	aliased := alternateSpelling(t, closed, "ops.go", "OPS.go")
	if !aliased {
		// A case-sensitive file system holds OPS.go as a distinct entry, so it
		// has to exist before the directory stops being listable.
		writeString(t, filepath.Join(closed, "OPS.go"), pkg)
	}
	unlistable(t, closed)

	t.Run("one spelling selects normally", func(t *testing.T) {
		selectClean(t, root, []string{filepath.Join("closed", "ops.go")}, []string{"closed/ops.go"})
	})

	t.Run("a directory below it still selects", func(t *testing.T) {
		// inner is readable, so only its own spelling is in question, and one
		// spelling of it splits nothing.
		selectClean(t, root, []string{filepath.Join("closed", "inner", "deep.go")},
			[]string{"closed/inner/deep.go"})
	})

	if aliased {
		t.Run("two spellings of one file are refused in either order", func(t *testing.T) {
			for _, order := range [][]string{
				{filepath.Join("closed", "ops.go"), filepath.Join("closed", "OPS.go")},
				{filepath.Join("closed", "OPS.go"), filepath.Join("closed", "ops.go")},
			} {
				res := selectRefused(t, root, order, "cannot confirm the stored spelling")
				requireTargets(t, res.Diagnostics, order)
			}
		})
	} else {
		t.Run("distinct entries stay separately selectable", func(t *testing.T) {
			selectClean(t, root, []string{filepath.Join("closed", "ops.go"), filepath.Join("closed", "OPS.go")},
				[]string{"closed/OPS.go", "closed/ops.go"})
		})
	}
}

// TestSelectUnconfirmedFileCollisionsScopeToOneParent verifies how far an
// unresolved file collision reaches. One object hard-linked under two parents
// that each cannot be listed denotes two directory entries, one per parent, so
// both select independently; the same object hard-linked twice under one parent
// that cannot be listed is one entry reached twice or two hard-linked siblings,
// which the evidence cannot tell apart, so selecting both is refused.
func TestSelectUnconfirmedFileCollisionsScopeToOneParent(t *testing.T) {
	root := physicalTempDir(t)
	writeString(t, filepath.Join(root, "one", "demo.go"), pkg)
	if err := os.MkdirAll(filepath.Join(root, "two"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, link := range []string{
		filepath.Join(root, "two", "demo.go"),
		filepath.Join(root, "one", "twin.go"),
	} {
		if err := os.Link(filepath.Join(root, "one", "demo.go"), link); err != nil {
			t.Skipf("hard links unavailable: %v", err)
		}
	}
	unlistable(t, filepath.Join(root, "one"))
	unlistable(t, filepath.Join(root, "two"))

	t.Run("distinct parents stay independently selectable", func(t *testing.T) {
		selectClean(t, root, []string{"one/demo.go", "two/demo.go"},
			[]string{"one/demo.go", "two/demo.go"})
	})
	t.Run("one parent refuses the collision", func(t *testing.T) {
		selectRefused(t, root, []string{"one/demo.go", "one/twin.go"}, "cannot confirm the stored spelling")
	})
}

// selectRefused resolves args against root, requires an empty selection with
// every target reported for substr, and returns the result for the caller's
// order assertions.
func selectRefused(t *testing.T, root string, args []string, substr string) targets.Result {
	t.Helper()
	res, err := targets.Select(root, args)
	if err != nil {
		t.Fatalf("Select(%q): %v", args, err)
	}
	requireFiles(t, relative(t, root, res.Files), nil)
	for _, target := range args {
		requireDiagnostic(t, res.Diagnostics, target, substr)
	}
	return res
}

// requireTargets reports unless the diagnostics name exactly these targets, in
// this order.
func requireTargets(t *testing.T, diags []targets.Diagnostic, want []string) {
	t.Helper()
	got := make([]string, 0, len(diags))
	for _, d := range diags {
		got = append(got, d.Target)
	}
	if !slices.Equal(got, want) {
		t.Errorf("diagnostic targets = %q, want %q", got, want)
	}
}
