package targets_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/targets"
)

// symlinkFixture builds a tree whose reachable paths traverse symbolic links
// in several shapes:
//
//	root/
//	  real/{a.go, deep/b.go, spaced name.go, ünïcødé.go}
//	  l1 -> real          single-level directory link
//	  l2 -> l1            chained directory link
//	  filelink -> real/a.go
//	  dir with spaces/l3 -> ../real   link inside a path containing spaces
func symlinkFixture(t *testing.T) string {
	t.Helper()
	root := physicalTempDir(t)
	real := filepath.Join(root, "real")
	writeString(t, filepath.Join(real, "a.go"), pkg)
	writeString(t, filepath.Join(real, "deep", "b.go"), pkg)
	writeString(t, filepath.Join(real, "spaced name.go"), pkg)
	writeString(t, filepath.Join(real, "ünïcødé.go"), pkg)

	links := [][2]string{
		{real, filepath.Join(root, "l1")},
		{filepath.Join(root, "l1"), filepath.Join(root, "l2")},
		{filepath.Join(real, "a.go"), filepath.Join(root, "filelink")},
		{real, filepath.Join(root, "dir with spaces", "l3")},
	}
	for _, link := range links {
		if err := os.MkdirAll(filepath.Dir(link[1]), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.Symlink(link[0], link[1]); err != nil {
			t.Fatalf("symlink %s: %v", link[1], err)
		}
	}
	return root
}

// TestSelectRejectsSymbolicLinkAncestors is the regression suite for the
// symbolic-link ancestor defect: the previous os.Lstat checks rejected a link
// only when it was the final path component, so a path traversing a symlinked
// ancestor directory was accepted.
//
// Every case here names a path that reaches a real .go file through a
// symlinked ancestor. Selection must report it and select nothing.
func TestSelectRejectsSymbolicLinkAncestors(t *testing.T) {
	tests := []struct {
		name    string
		targets []string
	}{
		{name: "explicit file under a symlinked directory", targets: []string{"l1/a.go"}},
		{name: "explicit file under a chained symlinked directory", targets: []string{"l2/a.go"}},
		{name: "explicit file under a symlinked directory containing spaces", targets: []string{"dir with spaces/l3/a.go"}},
		{name: "explicit file under a symlinked directory with unicode", targets: []string{"l1/ünïcødé.go"}},
		{name: "explicit file under a symlinked directory, spaced filename", targets: []string{"l1/spaced name.go"}},
		{name: "absolute explicit file under a symlinked directory", targets: []string{"ABS/l1/a.go"}},
		{name: "directory target under a symlinked directory", targets: []string{"l1/deep"}},
		{name: "recursive pattern anchored under a symlinked directory", targets: []string{"l1/..."}},
		{name: "recursive pattern under a chained symlinked directory", targets: []string{"l2/..."}},
		{name: "explicit symlinked file itself", targets: []string{"filelink"}},
		{name: "symlinked directory itself", targets: []string{"l1"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := symlinkFixture(t)
			args := make([]string, len(tt.targets))
			for i, arg := range tt.targets {
				args[i] = strings.ReplaceAll(arg, "ABS/", root+string(filepath.Separator))
			}

			res, err := targets.Select(root, args)
			if err != nil {
				t.Fatalf("Select(%q): %v", args, err)
			}
			if len(res.Files) != 0 {
				t.Errorf("files = %q, want none; a path traversing a symbolic link must not be selected",
					res.Files)
			}
			requireDiagnostic(t, res.Diagnostics, args[0], "symbolic link")
			// Refusing to follow a link is a policy skip, so it is a notice however
			// the target was spelled: an explicit file, an ancestor component, the
			// link itself, or a pattern anchored through it.
			for _, d := range res.Diagnostics {
				if d.Level != targets.LevelNotice {
					t.Errorf("diagnostic %q for %q is %v, want a notice", d.Message, args[0], d.Level)
				}
			}
		})
	}
}

// TestSelectSymbolicLinkAncestorPartialResults verifies that rejecting a
// symlink-ancestor target does not discard the results of the other targets,
// and that every rejection is still reported.
func TestSelectSymbolicLinkAncestorPartialResults(t *testing.T) {
	root := symlinkFixture(t)
	res, err := targets.Select(root, []string{"real/a.go", "l1/a.go", "real/deep/b.go"})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}

	want := []string{
		filepath.Join(root, "real", "a.go"),
		filepath.Join(root, "real", "deep", "b.go"),
	}
	requireFiles(t, relative(t, root, res.Files), []string{"real/a.go", "real/deep/b.go"})
	_ = want

	requireDiagnostic(t, res.Diagnostics, "l1/a.go", "symbolic link")
	if len(res.Files) != 2 {
		t.Errorf("files = %q, want the two real files", res.Files)
	}
}

// TestSelectAcceptsPhysicalPaths verifies the counterpart: real paths, and
// paths reached through a conventional operating-system alias above the base,
// are still selected. Rejecting an aliased ancestor would make the tool
// unusable on systems such as macOS, where the temporary directory sits under
// a /var alias.
func TestSelectAcceptsPhysicalPaths(t *testing.T) {
	root := symlinkFixture(t)

	// Resolve the fixture root itself, mirroring how a caller supplies a base
	// that sits under an aliased ancestor.
	physicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}

	t.Run("real directory target", func(t *testing.T) {
		res, err := targets.Select(physicalRoot, []string{"real"})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		requireFiles(t, relative(t, physicalRoot, res.Files),
			[]string{"real/a.go", "real/spaced name.go", "real/ünïcødé.go"})
	})

	t.Run("real recursive pattern", func(t *testing.T) {
		res, err := targets.Select(physicalRoot, []string{"real/..."})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		requireFiles(t, relative(t, physicalRoot, res.Files),
			[]string{"real/a.go", "real/deep/b.go", "real/spaced name.go", "real/ünïcødé.go"})
	})

	t.Run("aliased base directory", func(t *testing.T) {
		// Supplying the aliased form of the base must still work: the alias
		// is above the base, not a link the target traverses.
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(filepath.Dir(root), alias); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		aliasedRoot := filepath.Join(alias, filepath.Base(root))
		res, err := targets.Select(aliasedRoot, []string{"real/a.go"})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		requireFiles(t, res.Files, []string{filepath.Join(root, "real", "a.go")})
		if len(res.Diagnostics) != 0 {
			t.Errorf("diagnostics = %v, want none", res.Diagnostics)
		}
	})
}

// TestSelectSelectedPathsArePhysical verifies that every selected path is a
// physical path containing no symbolic-link component.
func TestSelectSelectedPathsArePhysical(t *testing.T) {
	root := symlinkFixture(t)
	physicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}

	res, err := targets.Select(physicalRoot, []string{".", "./..."})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(res.Files) == 0 {
		t.Fatal("no files selected")
	}
	for _, f := range res.Files {
		physical, err := filepath.EvalSymlinks(f)
		if err != nil {
			t.Errorf("EvalSymlinks(%s): %v", f, err)
			continue
		}
		if physical != f {
			t.Errorf("selected path is not physical: %s resolves to %s", f, physical)
		}
	}
}
