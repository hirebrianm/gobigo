// Package writeback publishes already-prepared source bytes over one selected
// file. Replace takes the absolute physical path, the bytes the file held when
// loaded, and the validated final bytes, then either leaves the file as it is
// or swaps in the new bytes with one atomic rename.
//
// # Guarantees
//
//   - No write when the analyzed bytes and the candidate both match the file;
//     the directory entry, modification time, and permission bits are kept.
//
//   - The target must be an existing, writable regular file at an absolute,
//     canonical, physical path. Symbolic links, directories, FIFOs, missing
//     files, and unwritable targets are refused.
//
//   - The final bytes go to an exclusively created temporary file in the
//     target's directory and are renamed over the target in a single step.
//     The target is never truncated, a missing target is never created, and
//     no intermediate source reaches disk.
//
//   - Before publication, Replace rechecks the physical path. It compares the
//     target and its parent directory against their respective recorded
//     identities. Open handles prevent inode reuse while those identities are
//     needed.
//
//   - A detected content mismatch with the analyzed bytes stops publication
//     with ErrConflict, even if the file already contains the proposed bytes.
//
//   - Cleanup is best effort. The code checks the temporary entry's identity
//     before attempting removal.
//
//   - HardLinked reports whether the old target had multiple names at the
//     check before rename. Other names retain the old contents.
//
// # Limits
//
// This is a check-at-write guard, not a lock. The checks compare against the
// entry observed during this call, not against historical identity at
// selection: a substitution made before the call that placed the analyzed
// bytes elsewhere is indistinguishable. A file changed between the last check
// and the rename is overwritten. No cross-process locking is offered, and no
// durability claim is made beyond the atomicity of the rename.
//
// Platform support is macOS and Linux, where os.Root anchors directory-relative
// operations and the absolute path checks are separate. On other platforms
// Replace refuses.
package writeback

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/hirebrianm/gobigo/internal/source"
)

// Result reports what one Replace call did to the file.
type Result struct {
	// Changed reports whether the file's bytes were published. It is false when
	// the candidate matched what was already on disk, because a matching candidate
	// is not written at all.
	Changed bool
	// HardLinked reports that the target had more than one directory name when
	// it was observed before publication. A rename replaces a single entry, so
	// the old target's other names still hold the original contents rather than
	// the published bytes.
	HardLinked bool
}

// ErrConflict reports that the file changed between the caller loading it and
// publishing its candidate.
//
// The write is refused and the concurrently edited contents stay in place, so a
// concurrent edit is preserved instead of being overwritten by a plan built
// without it. Errors from this package are matched with errors.Is.
var ErrConflict = errors.New("target file changed since it was loaded")

// Replace publishes candidate over the file the snapshot was loaded from, and
// reports what it did.
//
// original identifies the selected file and supplies the bytes the caller analyzed
// and planned against; candidate is the complete, already validated final content.
// Neither buffer is modified.
//
// When the file still holds the bytes the caller analyzed and the candidate equals
// them, nothing happens: the file keeps its identity, its modification time, and its
// permission bits, no temporary file is created, and the returned Result reports no
// change. This is the write half of annotation specification section 4.4 step 6.
//
// Otherwise the candidate is written to a private temporary file in the target's own
// directory, the target is checked against the entry recorded during this call, its
// freshly read contents are compared with the analyzed bytes, and the temporary file
// is renamed over it as the single and final publication step. A refusal or a failure
// returns an error wrapping the reason, with ErrConflict wrapped when the file changed
// underneath the caller; cleanup of the temporary file is best effort and follows the
// identity check. Every operation concerns exactly one file, so a failure here neither
// rolls back nor blocks the operations for other files.
//
// Replace does not establish cross-process locks and makes no durability claim beyond
// the atomicity of the rename. See the package documentation for the eligibility
// rules, the identity checks, and the interval between the final check and the rename
// that it cannot close.
func Replace(original source.Snapshot, candidate []byte) (Result, error) {
	return replace(original, candidate, nil)
}

// replace carries out one publication, with an optional observation hook.
//
// hook, when supplied, is called at the named points of the operation with the
// target's path. It is the seam the package's own tests use to place a failure or a
// concurrent change at an exact point, which is the only way to test the cleanup
// and conflict paths deterministically instead of by racing them.
//
// It is a parameter rather than package state: nothing global is mutated, two calls
// running concurrently observe nothing of each other, and the shipped path passes
// nil. A hook that returns an error aborts the operation at that point.
func replace(original source.Snapshot, candidate []byte, hook func(stage, path string) error) (Result, error) {
	if !supported {
		return Result{}, fmt.Errorf("gobigo: cannot write back %s: this platform is not supported, and "+
			"the file identity and atomic rename these checks rely on cannot be assumed on it", original.Path)
	}

	// Eligibility is established before anything is read, so a target that is a
	// symbolic link, a symbolic-link ancestor, a FIFO, missing, or read-only is
	// refused with a reason rather than opened, and a FIFO can never be waited on.
	// The entry it passes on is the baseline every later check compares against.
	given, err := statEligible(original.Path)
	if err != nil {
		return Result{}, err
	}

	// The target is held open from here until the operation is over, so the entry
	// every later check compares against cannot have its inode reused by a file
	// placed at the same name in the meantime.
	tgt, err := openTarget(original.Path, given)
	if err != nil {
		return Result{}, err
	}
	defer tgt.release()
	defer func() { _ = tgt.dir.Close() }()

	// Reading through the directory handle keeps this observation in the directory
	// publication would use.
	current, err := tgt.read(tgt.name, tgt.path)
	if err != nil {
		return Result{}, err
	}
	// The bytes on disk must still be the bytes the caller analyzed. This is decided
	// before anything is staged so a file that already changed underneath the caller
	// is refused without being touched at all — including when the change happens to
	// be the proposed one, which is still a plan built without knowing of it. The
	// same comparison is made again immediately before publication, against freshly
	// read contents, because this reading is not the last word.
	if !bytes.Equal(original.Data, current) {
		return Result{}, changed(tgt.path, current)
	}
	// Step 6 of the refresh lifecycle: nothing differs, so nothing is written. The
	// file keeps its directory entry, its modification time, and its permission bits,
	// and no temporary file is created.
	if bytes.Equal(current, candidate) {
		return Result{}, nil
	}

	prepared, err := stage(tgt, candidate, hook)
	if err != nil {
		return Result{}, err
	}
	// The staged file is this call's to remove on every path but one. Publication's
	// rename consumes the name, so once it succeeds there is nothing left to clean
	// up and nothing may be done to the former temporary name afterwards.
	//
	// The descriptor held on the staged file stays open through publication and
	// through the cleanup below: the cleanup checks that the name still denotes the
	// file this call created before attempting removal, and that comparison is only
	// sound while the original inode is still allocated.
	defer prepared.release()
	result, err := publish(tgt, prepared, original.Data, candidate, hook)
	if err != nil {
		tgt.discard(prepared)
		return Result{}, err
	}
	return result, nil
}
