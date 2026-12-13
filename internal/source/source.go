// Package source performs the read-only loading of selected Go source
// files.
//
// Loading preserves file bytes exactly: line endings (LF, CRLF, and mixed),
// a UTF-8 byte-order mark, Unicode text, tabs, and the final-newline state
// are all carried through unchanged. Nothing is normalized, reformatted,
// parsed, executed, or written; snapshots retain their selected file path
// so later milestones can correlate analysis results with physical
// byte-offset positions.
//
// Loading accepts the absolute physical paths that target selection produces
// and enforces the same guarantees as selection (see the paths package for
// the physical-path policy): it never establishes a resolution base from the
// targets it is given. A relative path, a non-canonical path, or one that
// traverses a symbolic link is reported and not loaded, rather than silently
// canonicalized into a different file. Loading never widens the selected set.
//
// Loading depends on nothing beyond the file system: no module context, no
// dependency resolution, no Git repository, and no network access. A file
// with unresolved imports, or syntactically invalid Go source, loads with
// its bytes intact; parsing and syntax discovery belong to the syntax
// package and are never performed here.
package source

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/hirebrianm/gobigo/internal/paths"
)

// Snapshot is one loaded source file: the exact file bytes paired with the
// selected file path they came from.
type Snapshot struct {
	// Path is the absolute physical path of the selected source file.
	Path string
	// Data holds the file's original bytes, unmodified.
	Data []byte
}

// Load reads the given files and returns one snapshot per file that loads
// successfully, in input order. Each snapshot preserves the file's bytes
// exactly, and Snapshot.Path is the file's absolute physical path.
//
// Each file must be an absolute physical path, as produced by target
// selection. Loading never establishes a resolution base from the targets it
// is given: a relative path, a non-canonical path, or one that traverses a
// symbolic link is reported with an actionable diagnostic and skipped, so
// loading enforces compatible guarantees with selection — a path selection
// rejects, loading rejects too. Files that do not exist, are not regular
// files, or cannot be read produce errors wrapped with their path context;
// all such errors are returned joined, and the successfully loaded snapshots
// are still returned.
//
// Load never modifies the file system and never changes the process working
// directory.
func Load(files []string) ([]Snapshot, error) {
	snapshots := make([]Snapshot, 0, len(files))
	var errs []error
	for _, file := range files {
		data, err := loadOne(file)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		snapshots = append(snapshots, Snapshot{Path: file, Data: data})
	}
	return snapshots, errors.Join(errs...)
}

// loadOne verifies that file is an absolute physical path and reads it.
//
// Verification is self-contained: the path must be absolute and canonical,
// and it must denote itself under symbolic-link resolution. A path that
// traverses a link resolves to something else and is reported rather than
// followed, so no trusted base is ever derived from the unvalidated target.
// The file is then verified to be a regular file, so directories, symbolic
// links, and special files are rejected with context rather than read or
// followed.
func loadOne(file string) ([]byte, error) {
	if !filepath.IsAbs(file) {
		return nil, fmt.Errorf("gobigo: %s: not an absolute path; load only the files target selection produced", file)
	}
	if filepath.Clean(file) != file {
		return nil, fmt.Errorf("gobigo: %s: not a canonical path; load only the files target selection produced", file)
	}

	physical, err := filepath.EvalSymlinks(file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("gobigo: cannot stat %s: %w", file, err)
		}
		return nil, fmt.Errorf("gobigo: cannot resolve %s: %w", file, err)
	}
	if physical != file {
		return nil, fmt.Errorf("gobigo: %s resolves to %s: %w; select the real file instead",
			file, physical, paths.ErrSymbolicLink)
	}

	info, err := os.Lstat(file)
	if err != nil {
		return nil, fmt.Errorf("gobigo: cannot stat %s: %w", file, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("gobigo: %s is not a regular file", file)
	}

	data, err := os.ReadFile(file) // #nosec G304 -- reading selected source files is the purpose of this package.
	if err != nil {
		return nil, fmt.Errorf("gobigo: cannot read %s: %w", file, err)
	}
	return data, nil
}
