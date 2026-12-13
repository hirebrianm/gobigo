// Package writeback publishes already-prepared source bytes over one selected
// file, and nothing else.
//
// It is the single write path both future source-modifying commands share: the
// refresh lifecycle of annotation specification section 4.4 decides *whether* the
// bytes differ, and this package is what publishes them when they do. The caller
// supplies the absolute physical path of a file it selected, the bytes the file
// held when it was loaded, and the validated final bytes. Replace then either
// leaves the file exactly as it is or swaps in the new bytes with one atomic
// rename, and it reports which of the two happened.
//
// # What Replace guarantees
//
//   - **No write when nothing changed.** When the file still holds the bytes the
//     caller analyzed and the candidate equals them, nothing is written at all: no
//     temporary file is created, and the target keeps its directory entry, its
//     modification time, and its permission bits. This is what makes a repeated
//     refresh a no-op.
//
//   - **A regular file the caller may write.** A changed candidate requires an
//     existing, absolute, canonical, physical path naming a regular file the
//     caller can write. A symbolic link, a symbolic-link ancestor, a directory, a
//     FIFO, a missing file, or an unwritable target is refused. A writable parent
//     directory does not make a read-only target eligible, because publishing
//     would replace the target's own entry and its permission bits. A file with no
//     write bit set is refused on its bits even for a process that could write it
//     anyway, because the published file would carry those bits.
//
//   - **One atomic swap, no partial state.** The final bytes go to an exclusively
//     created private temporary file in the target's own directory, which is
//     renamed over the target in a single step. The target is never truncated,
//     a missing target is never created, no intermediate source is ever written,
//     and a failure never falls back to a non-atomic copy. Every failure leaves
//     the original file untouched and removes the temporary file this call owned.
//
//   - **Permission bits preserved.** The published file carries the target's
//     original permission bits, applied to the staged file before the rename.
//
//   - **The target is the file the caller selected, throughout.** The entry the
//     caller's path named is recorded before anything is read and never replaced by
//     a later observation. The staged candidate is confirmed before the target is
//     read a last time; the final content check compares the SHA-256 of the
//     analyzed bytes with the SHA-256 of the freshly read target contents. The
//     whole physical path — every component of it, re-resolved — must still denote
//     the same file, and the opened target, the directory entry, the directory the
//     write is confined to, and the caller's path are each compared with the record
//     again as close to the rename as practical. Any of them differing refuses the
//     write: a file replaced during preparation, replaced by a symbolic link,
//     deleted, given different permission bits, moved out from under its directory,
//     reached through a substituted ancestor, or edited — even when the edit
//     preserved the size, the recorded modification time, and the very bytes the
//     caller analyzed.
//
//     Those comparisons are only as good as the identity behind them. An identity is
//     a device and inode pair, and once a file is unlinked its inode can be handed
//     to a new file at the very same name — which Linux does at once — so a record of
//     the entry alone cannot tell the original from a file that replaced it. Each
//     original is therefore held open by a descriptor until every check relying on
//     its identity is finished: one on the target from the moment it is opened, and
//     one on the staged candidate, taken while its writing descriptor is still open
//     and kept after that descriptor closes, through publication and through the
//     conditional cleanup below. While a descriptor is open the inode stays allocated,
//     so the pair cannot be reused, and every comparison is answered about the file
//     this call started from. All of them are closed on the success, no-op, and
//     failure paths alike.
//
//     The comparison is against the analyzed bytes, never against the proposed
//     change. A candidate whose bytes already equal the file's is still reported as
//     a conflict when the analyzed bytes differ from what the file holds, because
//     the file changed underneath the caller and the plan was built without knowing
//     of it; nothing is published in that case, but the caller is told rather than
//     left to assume its plan described the file.
//
//   - **The staged candidate is this call's own.** The temporary file's identity is
//     recorded from the descriptor it was created as, and the entry its name denotes
//     is confirmed to still be that file — regular, carrying the target's permission
//     bits, and holding the candidate — before the rename. On failure only an entry
//     that still matches the file this call created is removed, so a name another
//     process reused is left holding what that process put there. That removal is
//     best effort where it cannot be verified: when the descriptor of the file this
//     call created cannot report its entry, there is no identity to check the
//     pathname against, so the name is left alone rather than removed.
//
//   - **Hard links keep their other names.** A rename replaces one directory
//     entry. A target with more than one name therefore reports HardLinked, and
//     its other names keep the original contents. The count is taken from the file
//     information at publication, so a link added while the candidate was prepared
//     is reported too.
//
// # What Replace does not guarantee
//
// This is a check-at-write guard, not a lock. The final checks and the rename are
// separate operating-system calls, and no portable primitive makes "compare
// contents, then rename if unchanged" one atomic operation, so a file changed in
// the interval between the last check and the rename is overwritten. That interval
// is as short as a single rename allows and cannot be closed. Nothing here offers
// cross-process locking, and no crash-durability claim is made beyond the
// atomicity of the rename: a failure between writing the temporary file and
// renaming it can lose the prepared bytes, though it cannot corrupt the original.
// Where safety cannot be established, Replace refuses rather than guessing.
//
// The snapshot can only prove what the caller read when it loaded the file, and a
// call can only add what the file holds while it reads it. A substitution made
// before the call that placed the analyzed bytes in a different file is therefore
// indistinguishable from the original and is published over; what this package
// detects is a change made while it holds the file.
//
// Platform support is macOS and Linux, where an entry's identity is its device and
// inode pair and os.Root confines every operation to the target's directory. On
// every other platform Replace refuses with an error: those platforms are not
// verified here, and neither the identity nor the rename semantics these
// guarantees rest on can be assumed on them.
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
	// HardLinked reports that the published file has more than one directory
	// name. A rename replaces a single entry, so the target's other names still
	// hold the original contents rather than the published bytes.
	HardLinked bool
}

// ErrConflict reports that the file changed between the caller loading it and
// publishing its candidate.
//
// The write is refused and the original bytes stay on disk, so a concurrent edit
// is preserved instead of being overwritten by a plan built without it. Errors
// from this package are matched with errors.Is.
var ErrConflict = errors.New("target file changed since it was loaded")

// Replace publishes candidate over the file the snapshot was loaded from, and
// reports what it did.
//
// original identifies the selected file and supplies the bytes the caller
// analyzed and planned against; candidate is the complete, already validated
// final content. Neither buffer is modified.
//
// When the file still holds the bytes the caller analyzed and the candidate equals
// them, nothing happens: the file keeps its identity, its modification time, and
// its permission bits, no temporary file is created, and the returned Result
// reports no change. This is the write half of annotation specification section 4.4
// step 6.
//
// Otherwise the target must be an existing regular file at an absolute,
// canonical, physical path — the physical-path policy internal/targets and
// internal/source enforce — that the caller can write. A symbolic link, a
// symlinked ancestor, a non-regular target, a missing file, and an unwritable
// target are each refused with an error naming the path and the reason.
//
// The candidate is then written to a private, exclusively created temporary file
// in the target's own directory, given the target's permission bits, flushed, and
// closed. The staged file is confirmed to be the one this call prepared, the
// target is re-established as the entry the caller selected, and its freshly read
// contents are compared with the analyzed bytes by their SHA-256 sums; the
// target's and staged identities, modes, and paths are rechecked again as close to
// the rename as practical, and only then is the temporary file renamed over the
// target. The rename is the single publication step and the last one; the target
// is never truncated or written in place, and no intermediate source ever reaches
// the disk.
//
// That comparison is against original.Data, never against candidate: a file whose
// contents differ from the bytes analyzed is a conflict even when they already
// equal the candidate, because the plan was built without knowing of the change.
// Nothing is published in that case, but the caller is told.
//
// A refusal or a failure removes the temporary file this call still owns and
// returns an error wrapping the reason, with ErrConflict wrapped when the file
// changed underneath the caller. Every operation concerns exactly one file, so a
// failure here neither rolls back nor blocks the operations for other files.
//
// The target and the staged candidate are each held open by a descriptor for as
// long as any check compares against the identity recorded for them, so an inode
// freed meanwhile cannot be reused by a file placed at the same name and answer for
// the original one. Every descriptor is closed before Replace returns.
//
// Replace does not establish cross-process locks and makes no durability claim
// beyond the atomicity of the rename. See the package documentation for the
// interval between the final check and the rename that it cannot close.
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
	// through the conditional cleanup below: the cleanup removes the name only while
	// it still denotes the file this call created, and that comparison is only sound
	// while the original inode is still allocated.
	defer prepared.release()
	result, err := publish(tgt, prepared, original.Data, candidate, hook)
	if err != nil {
		tgt.discard(prepared)
		return Result{}, err
	}
	return result, nil
}
