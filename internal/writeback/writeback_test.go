//go:build darwin || linux

package writeback_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
)

// physicalTempDir returns a temporary directory whose path is physical — every
// component real.
//
// t.TempDir is not physical everywhere: on macOS the temporary root is
// conventionally reached through the /var alias, and both internal/source and
// this package enforce the physical-path policy, so a fixture reached through an
// alias would test the refusal rather than the behavior.
func physicalTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", dir, err)
	}
	return physical
}

// sourceFile is one fixture file: its path and the bytes it holds.
type sourceFile struct {
	path string
	data []byte
}

// snapshot returns the file as a snapshot, which is what Replace is given.
func (f sourceFile) snapshot() source.Snapshot {
	return source.Snapshot{Path: f.path, Data: f.data}
}

// writeSource creates a fixture file with the given content and mode, returning
// it as a sourceFile.
func writeSource(t *testing.T, path string, data []byte, perm os.FileMode) sourceFile {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}
	return sourceFile{path: path, data: data}
}

// readSource returns the file's current bytes, failing the test when it cannot be
// read.
func readSource(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- reading a fixture the test created.
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

// statSource returns the file's os.FileInfo, failing the test when it cannot be
// examined.
func statSource(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	return info
}

// filePath returns the path of a fixture file inside a fresh temporary directory.
func filePath(t *testing.T, name string) string {
	t.Helper()
	return filePathIn(t, physicalTempDir(t), name)
}

// filePathIn returns the path of a fixture file inside dir.
func filePathIn(t *testing.T, dir, name string) string {
	t.Helper()
	return filepath.Join(dir, name)
}

// sameEntry reports whether two observations name the same directory entry.
//
// The comparison is the entry identity itself, so a test shows that a refused or
// skipped write left the very file it started from rather than merely a file of the
// same size and modification time behind.
func sameEntry(before, after os.FileInfo) bool {
	return os.SameFile(before, after)
}

// entryID describes an entry in a diagnostic.
func entryID(info os.FileInfo) string {
	return fmt.Sprintf("mode %v, size %d, modified %v", info.Mode(), info.Size(), info.ModTime())
}

// equalStrings reports whether two name lists hold the same names.
func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// dirEntries lists the file names in the fixture directory, excluding "." and "..".
func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}
