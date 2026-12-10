package paths_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/hirebrianm/gobigo/internal/paths"
)

// traversalFixture builds the tree from the review reproduction:
//
//	root/
//	  project/main.go        package project
//	  project/link -> ../outside/deep
//	  project/link2 -> link  chained link
//	  project/realdir/x.go   real directory for safe-traversal controls
//	  outside/main.go        package outside
//	  outside/deep/inner.go
func traversalFixture(t *testing.T) (root, project string) {
	t.Helper()
	root = physicalTempDir(t)
	project = filepath.Join(root, "project")
	write(t, filepath.Join(project, "main.go"), "package project\n")
	write(t, filepath.Join(project, "realdir", "x.go"), "package project\n")
	write(t, filepath.Join(root, "outside", "main.go"), "package outside\n")
	write(t, filepath.Join(root, "outside", "deep", "inner.go"), "package outside\n")
	links := [][2]string{
		{filepath.Join(root, "outside", "deep"), filepath.Join(project, "link")},
		{filepath.Join(project, "link"), filepath.Join(project, "link2")},
	}
	for _, link := range links {
		if err := os.Symlink(link[0], link[1]); err != nil {
			t.Fatalf("symlink %s: %v", link[1], err)
		}
	}
	return root, project
}

// TestResolveValidatesTraversalBeforeNormalization is the regression suite
// for the concealment defect: normalization ran before symbolic-link
// detection, so "link/../main.go" was silently cleaned to "main.go" and
// resolved to a different file than file-system resolution reaches. Every
// unsafe traversal must be rejected — never silently redirected.
func TestResolveValidatesTraversalBeforeNormalization(t *testing.T) {
	root, project := traversalFixture(t)

	tests := []struct {
		name    string
		path    string
		wantErr error
	}{
		{
			name:    "parent traversal over a symlinked directory",
			path:    "link/../main.go",
			wantErr: paths.ErrSymbolicLink,
		},
		{
			name:    "parent traversal over a chained symlinked directory",
			path:    "link2/../main.go",
			wantErr: paths.ErrSymbolicLink,
		},
		{
			name:    "parent traversal over a symlink below another component",
			path:    "realdir/../link/../main.go",
			wantErr: paths.ErrSymbolicLink,
		},
		{
			name:    "parent traversal over a missing component",
			path:    "nope/../main.go",
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "parent traversal over a missing component below another",
			path:    "nope/deeper/../main.go",
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "parent traversal over a file",
			path:    "main.go/../x.go",
			wantErr: fs.ErrInvalid,
		},
		{
			// Built without filepath.Join, which would clean the traversal
			// away before the resolver ever sees it.
			name:    "absolute spelling beneath the base",
			path:    project + string(filepath.Separator) + "link/.." + string(filepath.Separator) + "main.go",
			wantErr: paths.ErrSymbolicLink,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			physical, err := paths.Resolve(project, tt.path)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Resolve error = %v, want %v", err, tt.wantErr)
			}
			if physical != "" {
				t.Errorf("physical path = %q, want none; a rejected path is not returned", physical)
			}
		})
	}

	t.Run("safe traversal over real directories is accepted", func(t *testing.T) {
		physical, err := paths.Resolve(project, "realdir/../main.go")
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		want := filepath.Join(project, "main.go")
		if physical != want {
			t.Errorf("physical = %q, want %q", physical, want)
		}
	})

	t.Run("absolute safe traversal outside the base is accepted", func(t *testing.T) {
		// A traversal over real directories, resolved exactly as written
		// from the root, denotes project/main.go. The spelling is built
		// from the physical root so the case is platform-independent.
		physicalRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			t.Fatalf("EvalSymlinks: %v", err)
		}
		spelling := filepath.Join(physicalRoot, "outside") + string(filepath.Separator) +
			".." + string(filepath.Separator) + "project" + string(filepath.Separator) + "main.go"
		physical, err := paths.Resolve(project, spelling)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", spelling, err)
		}
		want := filepath.Join(physicalRoot, "project", "main.go")
		if physical != want {
			t.Errorf("physical = %q, want %q", physical, want)
		}
	})
}

// siblingFixture builds the tree from the review reproduction, in which one
// name denotes a real directory inside the base and a symbolic link outside
// it:
//
//	root/
//	  main.go                       package root
//	  project/main.go               package project      (the base)
//	  project/link/x.go             a real directory named link
//	  link -> outside/deep          a symbolic link beside the base
//	  outside/main.go               package outside
//	  outside/deep/inner.go
//	  sibling/x.go                  a real directory beside the base
//	  nested/inner/project/main.go  a deeper base, for repeated traversal
func siblingFixture(t *testing.T) (root, project string) {
	t.Helper()
	root = physicalTempDir(t)
	project = filepath.Join(root, "project")
	write(t, filepath.Join(root, "main.go"), "package root\n")
	write(t, filepath.Join(project, "main.go"), "package project\n")
	write(t, filepath.Join(project, "link", "x.go"), "package link\n")
	write(t, filepath.Join(root, "outside", "main.go"), "package outside\n")
	write(t, filepath.Join(root, "outside", "deep", "inner.go"), "package outside\n")
	write(t, filepath.Join(root, "sibling", "x.go"), "package sibling\n")
	write(t, filepath.Join(root, "nested", "inner", "project", "main.go"), "package project\n")
	if err := os.Symlink(filepath.Join(root, "outside", "deep"), filepath.Join(root, "link")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	return root, project
}

// filesystemResolves reports the path the file system itself reaches for a raw
// target string written beneath base. The string is concatenated, never joined:
// filepath.Join would clean the traversal away and conceal the case under test.
func filesystemResolves(base, raw string) (string, error) {
	return filepath.EvalSymlinks(base + string(filepath.Separator) + raw)
}

// TestResolveTraversalFollowsTheFilesystem is the regression for the traversal
// defect: validation stepped over the base whenever its stack was empty, so it
// examined later components against the wrong directory. A traversal over a
// symbolic link beside the base was cleaned away and resolved to a different
// file, while a traversal through a real sibling directory was rejected.
//
// Every case is compared against what the file system itself reaches for the
// same raw string: GoBigO either resolves exactly as the file system does or
// reports the problem, and never substitutes a different file.
func TestResolveTraversalFollowsTheFilesystem(t *testing.T) {
	root, project := siblingFixture(t)
	sep := string(filepath.Separator)
	nested := filepath.Join(root, "nested", "inner", "project")

	tests := []struct {
		name    string
		base    string
		raw     string
		wantErr error
	}{
		{
			name:    "traversal over a symbolic link beside the base",
			base:    project,
			raw:     ".." + sep + "link" + sep + ".." + sep + "main.go",
			wantErr: paths.ErrSymbolicLink,
		},
		{
			name:    "symbolic link reached after leaving the base",
			base:    project,
			raw:     ".." + sep + "link" + sep + "inner.go",
			wantErr: paths.ErrSymbolicLink,
		},
		{
			name: "traversal through a real sibling directory",
			base: project,
			raw:  ".." + sep + "sibling" + sep + ".." + sep + "project" + sep + "main.go",
		},
		{
			name: "repeated parent traversal back down through a real directory",
			base: nested,
			raw:  ".." + sep + ".." + sep + ".." + sep + "project" + sep + "main.go",
		},
		{
			name:    "missing intermediate component",
			base:    project,
			raw:     ".." + sep + "nope" + sep + ".." + sep + "main.go",
			wantErr: fs.ErrNotExist,
		},
		{
			name:    "missing component below a traversal over a real sibling",
			base:    project,
			raw:     ".." + sep + "sibling" + sep + "nope" + sep + ".." + sep + "main.go",
			wantErr: fs.ErrNotExist,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want, fsErr := filesystemResolves(tt.base, tt.raw)
			got, err := paths.Resolve(tt.base, tt.raw)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("Resolve(%q) error = %v, want %v (file system reaches %q, %v)",
						tt.raw, err, tt.wantErr, want, fsErr)
				}
				if got != "" {
					t.Errorf("physical = %q, want none; a rejected path is not returned", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve(%q): %v", tt.raw, err)
			}
			if fsErr != nil {
				t.Fatalf("file system cannot resolve %q: %v", tt.raw, fsErr)
			}
			if got != want {
				t.Errorf("Resolve = %q, want the path the file system reaches, %q", got, want)
			}
		})
	}
}

// TestResolveRejectsTraversalThroughAFile is the regression for the trailing
// separator defect: "main.go/" and "main.go/." were cleaned to "main.go" and
// selected it, although the file system rejects both as a traversal through a
// file. A trailing separator on a real directory is still meaningful.
func TestResolveRejectsTraversalThroughAFile(t *testing.T) {
	root := physicalTempDir(t)
	sep := string(filepath.Separator)
	write(t, filepath.Join(root, "main.go"), "package main\n")
	write(t, filepath.Join(root, "sub", "a.go"), "package sub\n")

	tests := []string{
		"main.go" + sep,
		"main.go" + sep + ".",
		"main.go" + sep + "..",
		"main.go" + sep + "x.go",
	}
	for _, raw := range tests {
		t.Run(raw, func(t *testing.T) {
			got, err := paths.Resolve(root, raw)
			if err == nil {
				t.Fatalf("Resolve(%q) = %q, want a rejection", raw, got)
			}
			if !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("Resolve(%q) error = %v, want ErrInvalid", raw, err)
			}
			if got != "" {
				t.Errorf("physical = %q, want none", got)
			}
			if resolved, fsErr := filesystemResolves(root, raw); fsErr == nil {
				t.Errorf("file system resolved %q to %q; the fixture no longer exercises the case", raw, resolved)
			}
		})
	}

	t.Run("a directory keeps its trailing separator", func(t *testing.T) {
		got, err := paths.Resolve(root, "sub"+sep)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", "sub"+sep, err)
		}
		if want := filepath.Join(root, "sub"); got != want {
			t.Errorf("Resolve = %q, want %q", got, want)
		}
	})
}

// TestResolveRelativeBaseWithSameNamedChild is the regression for the
// base-self ambiguity: a relative path that spelled the base was taken to
// denote the base itself, so Resolve("project", "project") returned the base
// instead of the "project" directory inside it. The base is established
// independently, and a relative target is always resolved against it — even
// when a directory of the same name sits inside it.
func TestResolveRelativeBaseWithSameNamedChild(t *testing.T) {
	root := physicalTempDir(t)
	sub := filepath.Join(root, "sub")
	child := filepath.Join(sub, "sub")
	write(t, filepath.Join(sub, "a.go"), "package sub\n")
	write(t, filepath.Join(child, "b.go"), "package child\n")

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

	subPhysical, err := filepath.EvalSymlinks(sub)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	childPhysical, err := filepath.EvalSymlinks(child)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}

	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "the base itself", path: ".", want: subPhysical},
		{name: "dot-prefixed base spelling", path: "./", want: subPhysical},
		{name: "a child of the same name as the base", path: "sub", want: childPhysical},
		{name: "dot-prefixed child", path: "./sub", want: childPhysical},
		{name: "child with a trailing separator", path: "sub/", want: childPhysical},
		{name: "a file beneath the base", path: "a.go", want: filepath.Join(subPhysical, "a.go")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := paths.Resolve("sub", tt.path)
			if err != nil {
				t.Fatalf("Resolve(%q, %q): %v", "sub", tt.path, err)
			}
			if got != tt.want {
				t.Errorf("Resolve(%q, %q) = %q, want %q", "sub", tt.path, got, tt.want)
			}
		})
	}

	t.Run("traversal that cleans to the base is still validated", func(t *testing.T) {
		// "link/../sub" cleans to "sub", but the raw traversal over a
		// symlinked link must be rejected, not absorbed into the base.
		if err := os.Symlink("..", filepath.Join(root, "sub", "link")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		if _, err := paths.Resolve("sub", "link/../sub"); !errors.Is(err, paths.ErrSymbolicLink) {
			t.Errorf("Resolve error = %v, want ErrSymbolicLink", err)
		}
	})

	t.Run("the working directory is a base like any other", func(t *testing.T) {
		got, err := paths.Resolve(".", ".")
		if err != nil {
			t.Fatalf(`Resolve(".", "."): %v`, err)
		}
		if !filepath.IsAbs(got) {
			t.Errorf("resolved path is not absolute: %q", got)
		}
		if again, err := filepath.EvalSymlinks(got); err != nil || again != got {
			t.Errorf("resolved path is not physical: %q (%v)", got, err)
		}
	})
}

// TestResolveAliasedBaseSpellingsAgree verifies that absolute and relative
// target spellings beneath an accepted aliased base produce the same physical
// result. The alias is an ancestor of the base, not a base of its own: the
// base itself must still be a real directory (see
// TestResolveRejectsSymbolicLinkBase).
func TestResolveAliasedBaseSpellingsAgree(t *testing.T) {
	root, _ := fixture(t)
	physicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}

	// Reach the fixture root through an alias of its own parent, mirroring a
	// path written under a conventional system alias.
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(filepath.Dir(root), alias); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	aliasedRoot := filepath.Join(alias, filepath.Base(root))

	want := filepath.Join(physicalRoot, "real", "a.go")
	spellings := []struct {
		name string
		path string
	}{
		{name: "relative", path: filepath.Join("real", "a.go")},
		{name: "absolute aliased", path: filepath.Join(aliasedRoot, "real", "a.go")},
		{name: "absolute physical", path: filepath.Join(physicalRoot, "real", "a.go")},
	}
	for _, s := range spellings {
		t.Run(s.name, func(t *testing.T) {
			physical, err := paths.Resolve(aliasedRoot, s.path)
			if err != nil {
				t.Fatalf("Resolve(%q): %v", s.path, err)
			}
			if physical != want {
				t.Errorf("resolved = %q, want %q", physical, want)
			}
		})
	}
}

// TestRelativeBasePreservesTraversal ensures base establishment, like target
// resolution, does not hide nonexistent components or change the directory
// denoted by a raw path. Links above the final base remain permitted.
func TestRelativeBasePreservesTraversal(t *testing.T) {
	root := physicalTempDir(t)
	write(t, filepath.Join(root, "project", "main.go"), "package project\n")
	write(t, filepath.Join(root, "outside", "deep", "inner.go"), "package deep\n")
	write(t, filepath.Join(root, "outside", "main.go"), "package outside\n")
	if err := os.Symlink(filepath.Join(root, "outside", "deep"), filepath.Join(root, "link")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})

	for _, base := range []string{"missing/../project", root + "/missing/../project"} {
		if got, err := paths.Base(base); !errors.Is(err, fs.ErrNotExist) || got != "" {
			t.Errorf("Base(%q) = %q, %v; want missing-component error", base, got, err)
		}
	}
	for _, base := range []string{"link", "link/", "link/.", root + "/link/./"} {
		if got, err := paths.Base(base); !errors.Is(err, paths.ErrSymbolicLink) || got != "" {
			t.Errorf("Base(%q) = %q, %v; want symbolic-link error", base, got, err)
		}
	}
	for _, base := range []string{"link/..", root + "/link/..", "project/../outside", "outside/.//"} {
		raw := base
		if !filepath.IsAbs(raw) {
			raw = root + "/" + raw
		}
		want, err := filepath.EvalSymlinks(raw)
		if err != nil {
			t.Fatal(err)
		}
		got, err := paths.Base(base)
		if err != nil || got != want {
			t.Errorf("Base(%q) = %q, %v; want %q", base, got, err, want)
		}
		resolved, err := paths.Resolve(base, "main.go")
		if err != nil || resolved != filepath.Join(want, "main.go") {
			t.Errorf("Resolve(%q, main.go) = %q, %v", base, resolved, err)
		}
	}
}
