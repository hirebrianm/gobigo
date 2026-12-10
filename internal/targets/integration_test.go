package targets_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/targets"
)

// The tests here exercise the full selection-to-loading pipeline: the two
// stages must enforce compatible guarantees. A path selection rejects,
// loading rejects too; everything selection produces loads with its bytes
// and its physical path intact.

// TestSelectToLoadTrustBoundary is the integration regression for the
// source-loading trust-boundary defect: selection rejected
// project/external/deep/other.go while loading accepted the identical path,
// because loading derived its resolution base from the target itself.
func TestSelectToLoadTrustBoundary(t *testing.T) {
	root := physicalTempDir(t)
	project := filepath.Join(root, "project")
	writeString(t, filepath.Join(project, "main.go"), pkg)
	writeString(t, filepath.Join(root, "outside", "deep", "other.go"), pkg)
	// project/external points to ../outside.
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(project, "external")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	traversing := filepath.Join(project, "external", "deep", "other.go")

	t.Run("selection rejects the traversing spelling", func(t *testing.T) {
		res, err := targets.Select(project, []string{traversing})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		if len(res.Files) != 0 {
			t.Errorf("files = %q, want none", res.Files)
		}
		requireDiagnostic(t, res.Diagnostics, traversing, "symbolic link")
	})

	t.Run("loading rejects the identical path", func(t *testing.T) {
		snapshots, err := source.Load([]string{traversing})
		if err == nil {
			t.Fatal("Load: want error, got none")
		}
		if !strings.Contains(err.Error(), "symbolic link") {
			t.Errorf("error = %v, want symbolic-link rejection", err)
		}
		if len(snapshots) != 0 {
			t.Errorf("snapshots = %d, want none", len(snapshots))
		}
	})

	t.Run("selection output loads with bytes and physical path intact", func(t *testing.T) {
		// The real file, selected through a path that never traverses a link.
		real := filepath.Join(root, "outside", "deep", "other.go")
		res, err := targets.Select(project, []string{"../outside/deep/other.go"})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		requireFiles(t, relative(t, root, res.Files), []string{"outside/deep/other.go"})
		if len(res.Diagnostics) != 0 {
			t.Errorf("diagnostics = %v, want none", res.Diagnostics)
		}

		snapshots, err := source.Load(res.Files)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(snapshots) != 1 {
			t.Fatalf("snapshots = %d, want 1", len(snapshots))
		}
		if snapshots[0].Path != real {
			t.Errorf("snapshot path = %q, want %q", snapshots[0].Path, real)
		}
		if !bytes.Equal(snapshots[0].Data, []byte(pkg)) {
			t.Errorf("loaded bytes = %q, want %q", snapshots[0].Data, pkg)
		}
	})
}

// TestSelectToLoadTraversalConcealment is the integration regression for the
// normalization-concealment defect: selection used to clean
// "link/../main.go" to "main.go" and silently select the file the cleaning
// denoted, although file-system resolution reaches somewhere else.
func TestSelectToLoadTraversalConcealment(t *testing.T) {
	root := physicalTempDir(t)
	project := filepath.Join(root, "project")
	writeString(t, filepath.Join(project, "main.go"), "package project\n")
	writeString(t, filepath.Join(root, "outside", "main.go"), "package outside\n")
	// project/link points to ../outside.
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(project, "link")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	t.Run("selection rejects the concealed traversal", func(t *testing.T) {
		res, err := targets.Select(project, []string{"link/../main.go"})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		if len(res.Files) != 0 {
			t.Errorf("files = %q, want none; the traversal must not be silently redirected", res.Files)
		}
		requireDiagnostic(t, res.Diagnostics, "link/../main.go", "symbolic link")
	})

	t.Run("loading rejects the concealed traversal spelling", func(t *testing.T) {
		sep := string(filepath.Separator)
		spelling := filepath.Join(project, "link") + sep + ".." + sep + "main.go"
		snapshots, err := source.Load([]string{spelling})
		if err == nil {
			t.Fatal("Load: want error, got none")
		}
		if len(snapshots) != 0 {
			t.Errorf("snapshots = %d, want none", len(snapshots))
		}
	})

	t.Run("the genuinely selected file still loads", func(t *testing.T) {
		res, err := targets.Select(project, []string{"main.go"})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		requireFiles(t, relative(t, root, res.Files), []string{"project/main.go"})
		snapshots, err := source.Load(res.Files)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(snapshots) != 1 || string(snapshots[0].Data) != "package project\n" {
			t.Errorf("snapshots = %+v, want project/main.go with its bytes", snapshots)
		}
	})
}

// TestSelectToLoadTraversalBesideTheBase is the integration regression for the
// traversal defect: validation stepped over the base whenever its stack was
// empty, so it examined the components after a traversal against the wrong
// directory. The reproduction names a symbolic link beside the base and a real
// directory of the same name inside it; selection used to clean the traversal
// away and select a different file without a diagnostic.
func TestSelectToLoadTraversalBesideTheBase(t *testing.T) {
	root := physicalTempDir(t)
	project := filepath.Join(root, "project")
	writeString(t, filepath.Join(root, "main.go"), "package root\n")
	writeString(t, filepath.Join(project, "main.go"), "package project\n")
	writeString(t, filepath.Join(project, "link", "x.go"), "package link\n")
	writeString(t, filepath.Join(root, "outside", "main.go"), "package outside\n")
	writeString(t, filepath.Join(root, "sibling", "x.go"), "package sibling\n")
	// root/link points to outside, while project/link is a real directory.
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(root, "link")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	// Built by concatenation: filepath.Join would clean the traversal away
	// before selection ever sees it.
	sep := string(filepath.Separator)
	overLink := ".." + sep + "link" + sep + ".." + sep + "main.go"
	overSibling := ".." + sep + "sibling" + sep + ".." + sep + "project" + sep + "main.go"

	t.Run("selection rejects the traversal over the link beside the base", func(t *testing.T) {
		res, err := targets.Select(project, []string{overLink})
		if err != nil {
			t.Fatalf("Select(%q): %v", overLink, err)
		}
		if len(res.Files) != 0 {
			t.Errorf("files = %q, want none; the traversal must not be redirected to another file", res.Files)
		}
		requireDiagnostic(t, res.Diagnostics, overLink, "symbolic link")
	})

	t.Run("selection accepts the traversal over a real sibling directory", func(t *testing.T) {
		res, err := targets.Select(project, []string{overSibling})
		if err != nil {
			t.Fatalf("Select(%q): %v", overSibling, err)
		}
		requireFiles(t, relative(t, root, res.Files), []string{"project/main.go"})
		if len(res.Diagnostics) != 0 {
			t.Errorf("diagnostics = %v, want none", res.Diagnostics)
		}

		snapshots, err := source.Load(res.Files)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(snapshots) != 1 || string(snapshots[0].Data) != "package project\n" {
			t.Errorf("snapshots = %+v, want project/main.go with its bytes", snapshots)
		}
	})
}

// TestSelectToLoadAliasedBaseSpellings is the integration regression for the
// discarded-base-spelling defect: Select replaced the base with its physical
// form, so an absolute target written beneath an accepted aliased base was
// rejected although the relative spelling of the same target succeeded.
func TestSelectToLoadAliasedBaseSpellings(t *testing.T) {
	root := physicalTempDir(t)
	writeString(t, filepath.Join(root, "real", "a.go"), pkg)

	// Reach the fixture root through an alias of its own parent, mirroring a
	// base written under a conventional system alias.
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(filepath.Dir(root), alias); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	aliasedRoot := filepath.Join(alias, filepath.Base(root))
	want := filepath.Join(root, "real", "a.go")

	spellings := []struct {
		name   string
		target string
	}{
		{name: "relative", target: filepath.Join("real", "a.go")},
		{name: "absolute physical", target: want},
		{name: "absolute aliased", target: filepath.Join(aliasedRoot, "real", "a.go")},
	}
	for _, s := range spellings {
		t.Run(s.name, func(t *testing.T) {
			res, err := targets.Select(aliasedRoot, []string{s.target})
			if err != nil {
				t.Fatalf("Select(%q): %v", s.target, err)
			}
			if !slices.Equal(res.Files, []string{want}) {
				t.Errorf("files = %q, want %q", res.Files, []string{want})
			}
			if len(res.Diagnostics) != 0 {
				t.Errorf("diagnostics = %v, want none", res.Diagnostics)
			}

			snapshots, err := source.Load(res.Files)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if len(snapshots) != 1 {
				t.Fatalf("snapshots = %d, want 1", len(snapshots))
			}
			if snapshots[0].Path != want {
				t.Errorf("snapshot path = %q, want %q", snapshots[0].Path, want)
			}
			if string(snapshots[0].Data) != pkg {
				t.Errorf("loaded bytes = %q, want %q", snapshots[0].Data, pkg)
			}
		})
	}
}

// TestSelectRelativeBase verifies that a relative base resolves correctly:
// Select used to fail on any relative base other than "." because resolving
// the base against itself duplicated it beneath its own physical form.
func TestSelectRelativeBase(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	writeString(t, filepath.Join(sub, "a.go"), pkg)

	subPhysical, err := filepath.EvalSymlinks(sub)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}

	previous, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})

	res, err := targets.Select("sub", []string{"a.go", "./..."})
	if err != nil {
		t.Fatalf("Select with a relative base: %v", err)
	}
	requireFiles(t, relative(t, subPhysical, res.Files), []string{"a.go"})
	if len(res.Diagnostics) != 0 {
		t.Errorf("diagnostics = %v, want none", res.Diagnostics)
	}
}
