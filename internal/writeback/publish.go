package writeback

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
)

// publish confirms the target and the staged candidate, then renames the candidate
// over the target.
//
// The order is deliberate. The analyzed bytes are hashed before the final target
// read, so hashing the caller's buffer never falls inside the interval between the
// last check and the rename. The staged candidate is confirmed before the target is
// read a last time, the final content check compares the SHA-256 sums of the
// analyzed bytes and of the freshly read target contents, and the target's and the
// staged file's identities, modes, and paths are re-anchored with stat probes as
// close to the rename as practical. No content is read a second time after the
// final comparison. The rename is the last step and the only one that changes what
// the target holds: nothing runs afterwards that could report a failure for a write
// that already happened.
func publish(t *target, prepared staged, analyzed, candidate []byte, hook func(stage, path string) error) (Result, error) {
	// The observation point between preparation and the checks below is where a
	// concurrent change is most likely and, for a test, the only place it can be
	// placed deterministically.
	if err := observe(hook, "prepared", t.path); err != nil {
		return Result{}, err
	}
	if err := t.confirmEntry(); err != nil {
		return Result{}, err
	}
	if err := t.confirmPath(); err != nil {
		return Result{}, err
	}

	// The digest of the analyzed bytes is prepared before the final target read,
	// so the comparison itself does not depend on hashing time inside the
	// check-to-rename interval.
	sourceSum := sha256.Sum256(analyzed)

	// The staged candidate is confirmed to hold this call's bytes before the
	// target is read a last time, so a substitution of the staged file is refused
	// without the target being read at all.
	if err := confirmStaged(t, prepared, candidate); err != nil {
		return Result{}, err
	}

	// The target is opened once more and the descriptor is what the content
	// comparison observes, so a path substituted under it cannot redirect the check.
	open, err := t.dir.OpenFile(t.name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return Result{}, fmt.Errorf("gobigo: cannot re-read %s before publishing: %w", t.path, err)
	}
	defer func() { _ = open.Close() }()

	entry, err := open.Stat()
	if err != nil {
		return Result{}, fmt.Errorf("gobigo: cannot re-establish %s before publishing: %w", t.path, err)
	}
	if !os.SameFile(entry, t.given) {
		return Result{}, t.replaced()
	}
	contents, err := io.ReadAll(open)
	if err != nil {
		return Result{}, fmt.Errorf("gobigo: cannot re-read %s before publishing: %w", t.path, err)
	}
	// The final content check is an explicit comparison of the two SHA-256 sums:
	// the sum of the bytes the caller analyzed, prepared above, and the sum of
	// what the file holds right now. Publication proceeds only when they are
	// equal. The comparison is still against the analyzed bytes, never against
	// the proposed change.
	if targetSum := sha256.Sum256(contents); targetSum != sourceSum {
		return Result{}, changed(t.path, contents)
	}

	// Identities, modes, and the path are re-anchored as close to the rename as
	// practical. These are stat probes only: no content is read a second time
	// after the comparison above.
	if err := t.reconfirm(prepared); err != nil {
		return Result{}, err
	}
	if err := t.dir.Rename(prepared.name, t.name); err != nil {
		return Result{}, fmt.Errorf("gobigo: cannot publish the new contents of %s: %w", t.path, err)
	}
	// HardLinked reports what the file information at publication says, so a link
	// added while the candidate was prepared is reported too. The entry recorded
	// at eligibility is never overwritten.
	return Result{Changed: true, HardLinked: linkCount(entry) > 1}, nil
}

// reconfirm re-anchors the target and the staged candidate between the final
// content check and the rename.
//
// The rename is the only commit point, and everything that can still refuse runs
// here, as close to it as the operating system allows. The checks are stat probes:
// the bytes were read once, and no second large read falls in this interval.
func (t *target) reconfirm(prepared staged) error {
	if err := t.confirmEntry(); err != nil {
		return err
	}
	if err := t.confirmPath(); err != nil {
		return err
	}
	return confirmStagedEntry(t, prepared)
}

// confirmStagedEntry verifies that the entry the staged name denotes is still the
// file this call prepared: the same entry, still a regular file, and still carrying
// the target's permission bits.
//
// Renaming whatever holds the name would publish something this call never
// prepared, so the descriptor's record of the created file is compared with the
// directory entry. Both observation points before the rename run these checks, so
// they live in one place rather than being repeated: the entry and the rename can
// still change between them, and each point must ask for itself.
//
// The staged contents are not read here. Reading them is a separate, larger
// observation that only confirmStaged makes.
func confirmStagedEntry(t *target, prepared staged) error {
	info, err := t.dir.Lstat(prepared.name)
	if err != nil {
		return fmt.Errorf("gobigo: the candidate staged for %s is no longer available: %w", t.path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("gobigo: the candidate staged for %s is now a %s instead of a regular file; "+
			"renaming it would publish something this call never prepared", t.path, info.Mode())
	}
	if !os.SameFile(info, prepared.entry) {
		return fmt.Errorf("gobigo: the candidate staged for %s was replaced before it could be published", t.path)
	}
	if info.Mode().Perm() != t.perm {
		return fmt.Errorf("gobigo: the permission bits of the candidate staged for %s changed to %s before it could be published",
			t.path, info.Mode().Perm())
	}
	return nil
}

// confirmStaged verifies that the entry the staged name denotes is the file this
// call prepared, and that it holds the candidate this call wrote.
//
// The entry itself is confirmed by confirmStagedEntry, and the bytes are compared
// with the candidate afterwards: renaming whatever holds the name would publish
// bytes this call never prepared.
func confirmStaged(t *target, prepared staged, candidate []byte) error {
	if err := confirmStagedEntry(t, prepared); err != nil {
		return err
	}
	staged, err := t.read(prepared.name, "the candidate staged for "+t.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(staged, candidate) {
		return fmt.Errorf("gobigo: the candidate staged for %s was modified before it could be published; "+
			"its contents are no longer the ones this call prepared", t.path)
	}
	return nil
}

// changed reports that the file holds contents other than the bytes the caller
// analyzed, naming the digest of what it holds.
//
// The comparison is always against the analyzed bytes, never against the proposed
// change: a file modified underneath the caller is a conflict even when the
// modification happens to be the very change the caller planned, because the plan was
// built without knowing of it.
func changed(path string, contents []byte) error {
	return fmt.Errorf("gobigo: %s changed since it was loaded (%s): %w; "+
		"reload the file and re-plan rather than overwriting the current contents",
		path, digest(contents), ErrConflict)
}

// digest reports the SHA-256 of contents, in the form a diagnostic can carry.
func digest(contents []byte) string {
	sum := sha256.Sum256(contents)
	return fmt.Sprintf("SHA-256 %x", sum)
}
