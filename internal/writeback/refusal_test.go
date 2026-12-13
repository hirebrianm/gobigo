//go:build darwin || linux

package writeback_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/paths"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/writeback"
)

// TestReplaceRefusesIneligiblePaths covers specification test FAIL-1 and ISO-3 at
// the write layer: every path or file kind GoBigO must not publish through is
// refused with an actionable error naming the path, and no byte anywhere changes.
func TestReplaceRefusesIneligiblePaths(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string) (path, snapshotData []byte)
		want  []string
		is    error
	}{
		{
			name: "relative path",
			setup: func(t *testing.T, dir string) ([]byte, []byte) {
				file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
				rel, err := filepath.Rel(dir, file.path)
				if err != nil {
					t.Fatalf("Rel: %v", err)
				}
				return []byte(rel), file.data
			},
			want: []string{"not an absolute path"},
		},
		{
			name: "non-canonical path",
			setup: func(t *testing.T, dir string) ([]byte, []byte) {
				file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
				// A trailing separator is a real spelling that filepath.Clean
				// would discard, so it denotes the same file while not being a
				// canonical path.
				return []byte(file.path + string(filepath.Separator)), file.data
			},
			want: []string{"not a canonical path"},
		},
		{
			name: "missing file",
			setup: func(t *testing.T, dir string) ([]byte, []byte) {
				return []byte(filepath.Join(dir, "missing.go")), []byte(lfSource)
			},
			want: []string{"missing.go", "cannot write back"},
		},
		{
			name: "directory",
			setup: func(t *testing.T, dir string) ([]byte, []byte) {
				sub := filePathIn(t, dir, "subdir")
				if err := os.Mkdir(sub, 0o750); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				return []byte(sub), []byte(lfSource)
			},
			want: []string{"not a regular file"},
		},
		{
			name: "symbolic link target",
			setup: func(t *testing.T, dir string) ([]byte, []byte) {
				real := writeSource(t, filePathIn(t, filepath.Join(dir, "real"), "a.go"), []byte(lfSource), 0o644)
				link := filePathIn(t, dir, "link.go")
				if err := os.MkdirAll(filepath.Dir(real.path), 0o750); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				if err := os.Symlink(real.path, link); err != nil {
					t.Fatalf("symlink: %v", err)
				}
				return []byte(link), real.data
			},
			want: []string{"symbolic link"},
			is:   paths.ErrSymbolicLink,
		},
		{
			name: "symbolic link ancestor",
			setup: func(t *testing.T, dir string) ([]byte, []byte) {
				real := writeSource(t, filePathIn(t, filepath.Join(dir, "real"), "a.go"), []byte(lfSource), 0o644)
				if err := os.Symlink(filepath.Dir(real.path), filePathIn(t, dir, "alias")); err != nil {
					t.Fatalf("symlink: %v", err)
				}
				return []byte(filepath.Join(dir, "alias", "a.go")), real.data
			},
			want: []string{"symbolic link"},
			is:   paths.ErrSymbolicLink,
		},
		{
			name: "read-only target in a writable directory",
			setup: func(t *testing.T, dir string) ([]byte, []byte) {
				file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o444)
				return []byte(file.path), file.data
			},
			want: []string{"read-only"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := physicalTempDir(t)
			path, snapshotData := tt.setup(t, dir)
			before := dirEntries(t, dir)

			_, err := writeback.Replace(
				// A snapshot built from bytes on a path this fixture controls, so
				// the eligibility checks are what decide the outcome rather than a
				// snapshot that never existed.
				snapshotAt(string(path), snapshotData),
				[]byte(lfChanged),
			)
			if err == nil {
				t.Fatal("Replace: want a refusal, got none")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %v, want it to mention %q", err, want)
				}
			}
			if tt.is != nil && !errors.Is(err, tt.is) {
				t.Errorf("error = %v, want it to wrap %v", err, tt.is)
			}
			if got := dirEntries(t, dir); !equalStrings(got, before) {
				t.Errorf("directory entries = %q, want %q; a refusal must leave no temporary entry", got, before)
			}
		})
	}
}

// snapshotAt builds a snapshot for a path the package's own checks will examine,
// used where the fixture path is deliberately not the one a real load produced.
func snapshotAt(path string, data []byte) source.Snapshot {
	return source.Snapshot{Path: path, Data: data}
}

// TestReplaceRefusesReadOnlyTargetEvenWhenDirectoryIsWritable isolates the rule the
// assignment states explicitly: a writable parent directory does not make a
// read-only target eligible.
func TestReplaceRefusesReadOnlyTargetEvenWhenDirectoryIsWritable(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o444)

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat %s: %v", dir, err)
	}
	if dirInfo.Mode().Perm()&0o200 == 0 {
		t.Skip("the fixture directory is not writable, so this fixture proves nothing")
	}

	_, err = writeback.Replace(file.snapshot(), []byte(lfChanged))
	if err == nil {
		t.Fatal("Replace: want a refusal for a read-only target, got none")
	}
	if !strings.Contains(err.Error(), "read-only") {
		t.Errorf("error = %v, want a read-only refusal", err)
	}
	if got := string(readSource(t, file.path)); got != lfSource {
		t.Errorf("target bytes = %q, want them preserved", got)
	}
}

// TestReplaceRefusesWithoutCreatingTheTarget verifies that a missing target is
// refused rather than created: the write path never manufactures a file.
func TestReplaceRefusesWithoutCreatingTheTarget(t *testing.T) {
	dir := physicalTempDir(t)
	missing := filePathIn(t, dir, "missing.go")

	_, err := writeback.Replace(snapshotAt(missing, []byte(lfSource)), []byte(lfChanged))
	if err == nil {
		t.Fatal("Replace: want a refusal for a missing target, got none")
	}
	if _, statErr := os.Lstat(missing); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("lstat(%s) = %v, want the file to still be absent", missing, statErr)
	}
	if got := dirEntries(t, dir); len(got) != 0 {
		t.Errorf("directory entries = %q, want none", got)
	}
}

// TestReplaceNeverTruncatesOnFailure verifies that a refused publication leaves the
// target's bytes intact rather than opening it for writing first.
func TestReplaceNeverTruncatesOnFailure(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o444)

	if _, err := writeback.Replace(file.snapshot(), []byte(lfChanged)); err == nil {
		t.Fatal("Replace: want a refusal, got none")
	}
	if got := readSource(t, file.path); string(got) != lfSource {
		t.Errorf("target bytes = %q, want them byte-identical to the original", got)
	}
}
