package paths_test

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/paths"
)

// physicalTempDir returns the physical spelling of a temporary directory.
// On macOS, t.TempDir may return a path through the /var system alias.
func physicalTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", dir, err)
	}
	return physical
}

// fixture builds a tree with symbolic links in the shapes the policy must
// handle: a single-level directory link, a chain of directory links, a file
// link, and a link inside a directory whose name contains spaces.
func fixture(t *testing.T) (root string, real string) {
	t.Helper()
	root = physicalTempDir(t)
	real = filepath.Join(root, "real")
	if err := os.MkdirAll(filepath.Join(real, "deep"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	write(t, filepath.Join(real, "a.go"), "package demo\n")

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
	return root, real
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestResolveAcceptsPhysicalPaths(t *testing.T) {
	root, real := fixture(t)
	tests := []struct {
		name string
		path string
	}{
		{name: "file in a real directory", path: filepath.Join(real, "a.go")},
		{name: "real subdirectory", path: filepath.Join(real, "deep")},
		{name: "the base directory itself", path: root},
		{name: "relative file beneath the base", path: filepath.Join("real", "a.go")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			physical, err := paths.Resolve(root, tt.path)
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if !filepath.IsAbs(physical) {
				t.Errorf("resolved path is not absolute: %q", physical)
			}
			// A physical path resolves to itself.
			again, err := filepath.EvalSymlinks(physical)
			if err != nil {
				t.Fatalf("EvalSymlinks: %v", err)
			}
			if again != physical {
				t.Errorf("resolved path is not physical: %q resolves to %q", physical, again)
			}
		})
	}
}

func TestResolveReportsSymbolicLinks(t *testing.T) {
	root, _ := fixture(t)
	tests := []struct {
		name string
		path string
	}{
		{name: "file under a symlinked directory", path: filepath.Join(root, "l1", "a.go")},
		{name: "file under a chained symlinked directory", path: filepath.Join(root, "l2", "a.go")},
		{name: "file link itself", path: filepath.Join(root, "filelink")},
		{name: "symlinked directory itself", path: filepath.Join(root, "l1")},
		{name: "symlinked directory containing spaces", path: filepath.Join(root, "dir with spaces", "l3", "a.go")},
		{name: "symlinked directory, relative", path: filepath.Join("l1", "a.go")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			physical, err := paths.Resolve(root, tt.path)
			if !errors.Is(err, paths.ErrSymbolicLink) {
				t.Fatalf("Resolve error = %v, want ErrSymbolicLink", err)
			}
			if physical != "" {
				t.Errorf("physical path = %q, want none; a rejected path is not returned", physical)
			}
			// The error names both the path and what it resolves to, so a
			// diagnostic can be actionable without a separate lookup.
			if !strings.Contains(err.Error(), "resolves to") {
				t.Errorf("error = %v, want it to name the resolved path", err)
			}
		})
	}
}

func TestResolveReportsMissingPaths(t *testing.T) {
	root, real := fixture(t)
	tests := []struct {
		name string
		path string
	}{
		{name: "missing file", path: filepath.Join(root, "missing.go")},
		{name: "missing file under a real directory", path: filepath.Join(real, "missing.go")},
		// Built by concatenation: filepath.Join would clean the traversal
		// away before the resolver ever sees it.
		{name: "missing file below a traversal over a real directory",
			path: real + string(filepath.Separator) + ".." + string(filepath.Separator) + "missing.go"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := paths.Resolve(root, tt.path)
			if err == nil {
				t.Fatal("Resolve: want error, got none")
			}
			if errors.Is(err, paths.ErrSymbolicLink) {
				t.Errorf("Resolve error = %v, want a file-system error, not a policy violation", err)
			}
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Resolve error = %v, want it to classify as ErrNotExist", err)
			}
		})
	}
}

// TestBaseEstablishesTheBase verifies the resolution base as an operation in
// its own right: Base returns the physical directory and reports the bases
// that cannot be used, without resolving any target against them.
func TestBaseEstablishesTheBase(t *testing.T) {
	root, real := fixture(t)
	physicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}

	got, err := paths.Base(root)
	if err != nil {
		t.Fatalf("Base(%q): %v", root, err)
	}
	if got != physicalRoot {
		t.Errorf("Base = %q, want %q", got, physicalRoot)
	}

	tests := []struct {
		name    string
		dir     string
		wantErr error
	}{
		{name: "a file is not a base", dir: filepath.Join(real, "a.go"), wantErr: fs.ErrInvalid},
		{name: "a missing directory", dir: filepath.Join(root, "absent"), wantErr: fs.ErrNotExist},
		{name: "a symlinked directory", dir: filepath.Join(root, "l1"), wantErr: paths.ErrSymbolicLink},
		{name: "a symlinked base with a trailing separator", dir: filepath.Join(root, "l1") + "/", wantErr: paths.ErrSymbolicLink},
		{name: "a symlinked base with a trailing dot", dir: filepath.Join(root, "l1") + "/.", wantErr: paths.ErrSymbolicLink},
		{name: "a symlinked base with repeated trailing dots", dir: filepath.Join(root, "l1") + "/.//./", wantErr: paths.ErrSymbolicLink},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := paths.Base(tt.dir)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Base(%q) error = %v, want %v", tt.dir, err, tt.wantErr)
			}
			if got != "" {
				t.Errorf("Base = %q, want none for an unusable base", got)
			}
		})
	}
}

// TestResolveReportsADanglingSymbolicLink verifies that a link with no target
// is reported as the symbolic link it is: there is nothing to resolve it to,
// so the diagnostic names the link alone.
func TestResolveReportsADanglingSymbolicLink(t *testing.T) {
	root := physicalTempDir(t)
	if err := os.Symlink(filepath.Join(root, "absent"), filepath.Join(root, "dangling")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	_, err := paths.Resolve(root, "dangling")
	if !errors.Is(err, paths.ErrSymbolicLink) {
		t.Fatalf("Resolve error = %v, want ErrSymbolicLink", err)
	}
	if !strings.Contains(err.Error(), root+string(filepath.Separator)+"dangling") {
		t.Errorf("error = %v, want it to name the link", err)
	}
}

// TestResolveReportsTheLinkAheadOfAMissingFile documents the consequence of
// validating components as they are walked: a path whose final component does
// not exist, behind a symlinked directory, is reported as the symbolic link the
// walk reached first rather than as a missing file. The path is rejected either
// way; the report names the first component GoBigO cannot accept.
func TestResolveReportsTheLinkAheadOfAMissingFile(t *testing.T) {
	root, _ := fixture(t)
	_, err := paths.Resolve(root, filepath.Join(root, "l1", "missing.go"))
	if !errors.Is(err, paths.ErrSymbolicLink) {
		t.Errorf("Resolve error = %v, want ErrSymbolicLink", err)
	}
}

func TestResolveRejectsNonDirectoryBase(t *testing.T) {
	_, real := fixture(t)
	file := filepath.Join(real, "a.go")
	if _, err := paths.Resolve(file, file); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("Resolve error = %v, want ErrInvalid for a non-directory base", err)
	}
}

// TestResolveRejectsSymbolicLinkBase verifies that a base reached through a
// symbolic link is reported rather than absorbed. The caller named the base,
// and a link there redirects everything beneath it, so absorbing it would
// hide the very traversal the policy exists to report.
func TestResolveRejectsSymbolicLinkBase(t *testing.T) {
	root, real := fixture(t)

	// Control: the identical file resolves cleanly against the real directory,
	// so the symlinked base is the only possible cause of a rejection.
	if _, err := paths.Resolve(real, filepath.Join(real, "a.go")); err != nil {
		t.Fatalf("control Resolve against the real base: %v", err)
	}

	tests := []struct {
		name string
		base string
		path string
	}{
		{
			name: "base is a symlinked directory",
			base: filepath.Join(root, "l1"),
			path: filepath.Join(root, "l1", "a.go"),
		},
		{
			name: "base is a chained symlinked directory",
			base: filepath.Join(root, "l2"),
			path: filepath.Join(root, "l2", "a.go"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := paths.Resolve(tt.base, tt.path)
			if !errors.Is(err, paths.ErrSymbolicLink) {
				t.Fatalf("Resolve error = %v, want ErrSymbolicLink for a symlinked base", err)
			}
		})
	}
}

// TestResolveReportsMissingBase verifies that a base that does not exist is
// reported as a file-system error, distinct from a policy violation.
func TestResolveReportsMissingBase(t *testing.T) {
	root := filepath.Join(physicalTempDir(t), "absent")
	if _, err := paths.Resolve(root, filepath.Join(root, "a.go")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Resolve error = %v, want ErrNotExist for a missing base", err)
	}
}

// TestResolveRelativeBase verifies that a relative base resolves against the
// process working directory, and that doing so does not change it.
func TestResolveRelativeBase(t *testing.T) {
	root, real := fixture(t)

	// Run from inside the fixture so a relative base is meaningful. The test
	// is not parallel: it changes the working directory and restores it.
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

	// Capture the actual working directory after fixture setup, rather than
	// assuming Getwd preserves the spelling passed to Chdir.
	cwdBefore, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}

	// The base is the working directory and the target is relative to it,
	// which is how targets.Select calls Resolve.
	physical, err := paths.Resolve(".", filepath.Join("real", "a.go"))
	if err != nil {
		t.Fatalf("Resolve with a relative base: %v", err)
	}
	if !filepath.IsAbs(physical) {
		t.Errorf("resolved path is not absolute: %q", physical)
	}
	if physical != filepath.Join(real, "a.go") {
		t.Errorf("resolved = %q, want %q", physical, filepath.Join(real, "a.go"))
	}

	current, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if current != cwdBefore {
		t.Errorf("Resolve changed the working directory: %q -> %q", cwdBefore, current)
	}
}

func TestResolveDoesNotModifyOrChdir(t *testing.T) {
	root, _ := fixture(t)
	before := hashTree(t, root)
	cwdBefore, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}

	if _, err := paths.Resolve(root, filepath.Join(root, "l1", "a.go")); err == nil {
		t.Fatal("Resolve: want error for a symlinked path, got none")
	}

	after := hashTree(t, root)
	if !maps.Equal(before, after) {
		t.Error("file system changed during resolution")
	}
	cwdAfter, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if cwdBefore != cwdAfter {
		t.Errorf("working directory changed: %q -> %q", cwdBefore, cwdAfter)
	}
}

// TestResolveAcceptsAliasedBase verifies the macOS system-path alias case: a
// base reached through a conventional alias such as /var is accepted, because
// refusing it would make the tool unusable on such systems.
func TestResolveAcceptsAliasedBase(t *testing.T) {
	root, real := fixture(t)

	// Reach the fixture root through an alias of its own parent, mirroring a
	// path written under a conventional system alias.
	parent := filepath.Dir(root)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	aliasedRoot := filepath.Join(alias, filepath.Base(root))
	physical, err := paths.Resolve(aliasedRoot, filepath.Join(aliasedRoot, "real", "a.go"))
	if err != nil {
		t.Fatalf("Resolve through an aliased base: %v", err)
	}
	if physical != filepath.Join(real, "a.go") {
		t.Errorf("resolved = %q, want %q", physical, filepath.Join(real, "a.go"))
	}
}

// hashTree returns the SHA-256 of every regular file under root.
func hashTree(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	out := make(map[string][32]byte)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path) // #nosec G304 -- test helper hashing fixture files.
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = sha256.Sum256(data)
		return nil
	})
	if err != nil {
		t.Fatalf("hashTree(%s): %v", root, err)
	}
	return out
}
