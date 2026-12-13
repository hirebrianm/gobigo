package writeback

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/hirebrianm/gobigo/internal/paths"
)

// target is one file publication is allowed to write, opened as a unit confined to
// its own directory.
type target struct {
	// path is the absolute physical path of the target, as the caller selected it.
	path string
	// dir confines every file operation to the target's directory.
	dir *os.Root
	// name is the target's final component, usable within dir.
	name string
	// given is the target entry as it stood when this call established eligibility.
	//
	// It is never overwritten. Every later check compares against it, so an entry
	// that changes underneath the operation is detected rather than adopted as the
	// new baseline.
	given fs.FileInfo
	// givenDir is the directory holding the target at the same point, so a
	// directory moved or replaced underneath the operation is detected too.
	givenDir fs.FileInfo
	// pin holds an open descriptor on the target's own entry for as long as any
	// check relies on its identity, until the operation finishes.
	//
	// A retained record of the entry is not enough. Identity is a device and inode
	// pair, and once the entry is unlinked its inode can be handed to a new file at
	// the very same name, which makes the pair — and so os.SameFile — describe two
	// different files. A descriptor keeps the original inode allocated for as long
	// as it is open, so the pair stays unambiguous and a recreated file is a
	// different file by every measure the checks use.
	pin *os.File
	// perm holds the permission bits the published file must carry.
	perm fs.FileMode
}

// statEligible verifies that path is a target GoBigO may publish to, and returns
// the entry the eligibility checks passed on.
//
// The path must be absolute, canonical, and physical — the policy internal/paths
// documents and the one internal/targets and internal/source enforce, so the three
// can never disagree about what a path denotes. The entry it names must exist, must
// be a regular file, and must be writable. A writable parent directory does not
// make a read-only target eligible: publishing replaces the target's own entry and
// carries its permission bits, so a target the caller cannot write cannot be
// published to.
//
// Every refusal names the path and the reason. None of them creates, truncates, or
// writes the file.
func statEligible(path string) (fs.FileInfo, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("gobigo: %s: not an absolute path; write back only the files target selection produced", path)
	}
	if filepath.Clean(path) != path {
		return nil, fmt.Errorf("gobigo: %s: not a canonical path; write back only the files target selection produced", path)
	}

	physical, err := filepath.EvalSymlinks(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("gobigo: cannot write back %s: %w", path, err)
		}
		return nil, fmt.Errorf("gobigo: cannot resolve %s: %w", path, err)
	}
	if physical != path {
		// The path reaches its file through a symbolic link, so it denotes
		// somewhere else. Publishing through it could modify a file the caller
		// never selected, which specification section 5.7 forbids.
		return nil, fmt.Errorf("gobigo: %s resolves to %s: %w; write back the real file instead",
			path, physical, paths.ErrSymbolicLink)
	}

	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("gobigo: cannot write back %s: %w", path, err)
	}
	if err := checkRegular(path, info); err != nil {
		return nil, err
	}
	if err := checkWritable(path, nil, path, info); err != nil {
		return nil, err
	}
	return info, nil
}

// openTarget opens the target's directory and records what publication needs from
// it, confirming the entry in that directory is still the one eligibility passed on.
func openTarget(path string, given fs.FileInfo) (*target, error) {
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("gobigo: cannot open the directory of %s: %w", path, err)
	}
	givenDir, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		_ = dir.Close()
		return nil, fmt.Errorf("gobigo: cannot examine the directory of %s: %w", path, err)
	}

	tgt := &target{path: path, dir: dir, name: filepath.Base(path), given: given, givenDir: givenDir}
	tgt.perm = given.Mode().Perm()
	if err := tgt.confirmEntry(); err != nil {
		_ = dir.Close()
		return nil, err
	}
	// The directory the write is confined to is confirmed against the observed
	// parent here as well as before publication, so a directory that is not the one
	// the path reaches is refused before anything is opened through it.
	if err := tgt.confirmHeldDir(); err != nil {
		_ = dir.Close()
		return nil, err
	}
	pin, err := tgt.hold()
	if err != nil {
		_ = dir.Close()
		return nil, err
	}
	tgt.pin = pin
	return tgt, nil
}

// hold opens a descriptor on the target entry and confirms it is the entry
// eligibility passed on.
//
// The descriptor is returned open and is held until every check that compares
// against the recorded entry has finished, which is what makes those comparisons
// sound: while it is open the entry's inode cannot be reused by another file, so a
// file unlinked and recreated at the same name cannot be mistaken for the original.
func (t *target) hold() (*os.File, error) {
	pin, err := t.dir.OpenFile(t.name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("gobigo: cannot hold %s open for the duration of the write: %w", t.path, err)
	}
	info, err := pin.Stat()
	if err != nil {
		_ = pin.Close()
		return nil, fmt.Errorf("gobigo: cannot examine %s: %w", t.path, err)
	}
	if !os.SameFile(info, t.given) {
		_ = pin.Close()
		return nil, fmt.Errorf("gobigo: %s was replaced before the write could begin: %w; "+
			"reload the file and re-plan rather than overwriting it", t.path, ErrConflict)
	}
	return pin, nil
}

// release closes the descriptor held on the target entry.
//
// Closing is idempotent, so every path — success, no-op, and failure — can release
// the pin exactly once without risking a double close.
func (t *target) release() {
	if t.pin != nil {
		_ = t.pin.Close()
		t.pin = nil
	}
}

// confirmEntry verifies that the entry the directory handle names is still the
// target this call was given: the same entry, still a regular file, still
// writable, and still carrying the permission bits it started with.
//
// The comparison is against the entry recorded before the operation began, never
// against a newer observation of the same path. That is what separates the target
// from a different file placed at the same path — including one holding exactly the
// bytes this call analyzed, which no content comparison can tell apart.
func (t *target) confirmEntry() error {
	info, err := t.dir.Lstat(t.name)
	if err != nil {
		return fmt.Errorf("gobigo: cannot write back %s: %w", t.path, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("gobigo: %s is now a symbolic link: %w; write back the real file instead",
			t.path, paths.ErrSymbolicLink)
	}
	if err := checkRegular(t.path, info); err != nil {
		return err
	}
	if err := checkWritable(t.path, t.dir, t.name, info); err != nil {
		return err
	}
	if !os.SameFile(info, t.given) {
		return t.replaced()
	}
	if info.Mode().Perm() != t.perm {
		return fmt.Errorf("gobigo: the permission bits of %s changed to %s during the write; the published file would carry them instead of %s",
			t.path, info.Mode().Perm(), t.perm)
	}
	return nil
}

// confirmPath verifies that the caller's whole path still denotes the entry this
// call started from.
//
// The file and the directory immediately above it are not enough. Renaming a
// higher ancestor and putting a symbolic link to the moved directory at its old
// name leaves both of those observations pointing at the same inodes while the
// caller's path now reaches the directory through a link it never selected. The
// entire path is therefore re-resolved and must equal the path this call started
// from, the entry it names must still be the recorded one, and the directory the
// handle acts on is confirmed — with os.SameFile — to be the parent the path
// reaches now.
//
// The directory handle cannot answer this on its own. It holds the directory it
// was opened on, so when that directory is moved away the handle keeps acting on
// the old location while the path the caller holds names something else — a
// different file, or a symbolic link reaching a directory that is not the one it
// used to be.
func (t *target) confirmPath() error {
	physical, err := filepath.EvalSymlinks(t.path)
	if err != nil {
		return fmt.Errorf("gobigo: cannot write back %s: %w", t.path, err)
	}
	if physical != t.path {
		// Some component of the path — the file, its directory, or any ancestor
		// above them — is now a symbolic link, so the path no longer denotes the
		// physical file the caller selected.
		return fmt.Errorf("gobigo: %s resolves to %s: %w; the path no longer reaches the file the caller selected",
			t.path, physical, paths.ErrSymbolicLink)
	}
	info, err := os.Lstat(t.path)
	if err != nil {
		return fmt.Errorf("gobigo: cannot write back %s: %w", t.path, err)
	}
	if !os.SameFile(info, t.given) {
		return t.replaced()
	}
	parent, err := os.Lstat(filepath.Dir(t.path))
	if err != nil {
		return fmt.Errorf("gobigo: cannot examine the directory of %s: %w", t.path, err)
	}
	if !parent.IsDir() || !os.SameFile(parent, t.givenDir) {
		return fmt.Errorf("gobigo: the directory holding %s was moved or replaced during the write; "+
			"the target is no longer the file the caller selected", t.path)
	}
	return t.confirmHeldDir()
}

// confirmHeldDir verifies that the directory handle the write is confined to is
// still the directory holding the target.
//
// The handle acts on the directory it was opened on, even when that directory has
// been moved away and its old name now reaches something else, so it cannot answer
// this question on its own. Comparing the handle's directory with the recorded one
// keeps the write confined to the directory the caller's path denotes. The same
// check runs when the target is opened and again before publication.
func (t *target) confirmHeldDir() error {
	held, err := t.dir.Stat(".")
	if err != nil {
		return fmt.Errorf("gobigo: cannot examine the directory %s is written through: %w", t.path, err)
	}
	if !held.IsDir() || !os.SameFile(held, t.givenDir) {
		return fmt.Errorf("gobigo: the directory holding %s was moved or replaced during the write; "+
			"the directory the write is confined to is no longer the one the caller's path reaches", t.path)
	}
	return nil
}

// replaced reports that the target is no longer the entry the caller selected.
func (t *target) replaced() error {
	return fmt.Errorf("gobigo: %s was replaced while the candidate was staged: %w; "+
		"reload the file and re-plan rather than overwriting it", t.path, ErrConflict)
}

// checkRegular reports whether info describes a regular file at path.
//
// A symbolic link is refused before this point, so the kinds left are directories,
// sockets, devices, and FIFOs. A FIFO matters on its own: opening one for writing
// blocks until a reader arrives, so refusing it by mode is the only way to reject it
// without hanging.
func checkRegular(path string, info fs.FileInfo) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("gobigo: %s is not a regular file (mode %s); it cannot be written back",
			path, info.Mode())
	}
	return nil
}

// checkWritable reports whether the caller may publish to the target, explaining a
// refusal with the target's own permission bits where they account for it.
//
// A file with no write bit set is refused on its bits alone, before any probe: the
// effective user may own the file, or hold an override the bits do not describe, so
// a probe would answer "writable" for a process running as root. Publishing
// replaces the entry and carries its bits, so a target nobody can write through
// them is not eligible even for a privileged caller.
//
// Otherwise the verdict comes from opening the file through dir, the handle
// publication uses, so the check observes the entry in the directory the write will
// happen in rather than a path another process could repoint. A writable parent
// directory never stands in for a writable target.
func checkWritable(path string, dir *os.Root, name string, info fs.FileInfo) error {
	if info.Mode().Perm()&0o222 == 0 {
		return fmt.Errorf("gobigo: %s is read-only (mode %s); a writable directory does not make it eligible for write back",
			path, info.Mode())
	}
	if err := writable(dir, name); err != nil {
		return fmt.Errorf("gobigo: %s: %w", path, err)
	}
	return nil
}

// writable reports whether the caller may write the named entry.
//
// The file is opened for writing without a byte of it being touched, which lets the
// operating system answer with its own access control rather than with an inference.
// dir, when supplied, is the directory handle publication uses, so the check
// observes the entry in that directory rather than a path another process could
// repoint; name is then the file's final component. Without a handle, name is a
// path.
//
// The file is closed immediately. This is not the write GoBigO performs — that
// replaces a directory entry rather than writing through one — but it is the
// strongest portable evidence that the caller may act on the file.
func writable(dir *os.Root, name string) error {
	file, err := openWritable(dir, name)
	if err != nil {
		// A read-only file is the expected refusal. Anything else means eligibility
		// could not be established, so it is reported rather than read as a refusal:
		// failing open would mean publishing to a file this call may not write.
		if errors.Is(err, fs.ErrPermission) {
			return errors.New("not writable by this process")
		}
		return fmt.Errorf("cannot establish whether it is writable: %w", err)
	}
	return file.Close()
}

// openWritable opens the named file for writing without truncating or creating it.
//
// The path form is used only for the target the caller selected and that
// statEligible has already verified to be absolute, canonical, and physical, so it
// cannot denote anything else.
func openWritable(dir *os.Root, name string) (*os.File, error) {
	if dir != nil {
		return dir.OpenFile(name, os.O_WRONLY|openFlags, 0)
	}
	return os.OpenFile(name, os.O_WRONLY|openFlags, 0) // #nosec G304 -- opening the already-validated selected target to establish access.
}

// read reads an entry in the target's directory through its handle, reporting a
// failure against what names it.
//
// Reading through the handle keeps the observation in the directory publication
// uses, and the open does not follow a symbolic link or wait on a FIFO substituted
// for the entry in the interval.
func (t *target) read(name, what string) ([]byte, error) {
	file, err := t.dir.OpenFile(name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("gobigo: cannot read %s: %w", what, err)
	}
	defer func() { _ = file.Close() }()

	contents, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("gobigo: cannot read %s: %w", what, err)
	}
	return contents, nil
}
