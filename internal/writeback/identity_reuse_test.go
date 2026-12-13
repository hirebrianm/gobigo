//go:build darwin || linux

package writeback

import (
	"errors"
	"os"
	"runtime/debug"
	"testing"
)

// This file holds the regression tests for file identity outliving the descriptors
// it was recorded from.
//
// Every check in this package compares entries with os.SameFile, which compares a
// device and an inode pair. That pair identifies a file only while the inode is
// allocated: unlink a file and a filesystem may hand the very same pair to the new
// file created at its name, so a retained record of the old entry cannot tell the
// original from the replacement. Linux does exactly this in the interval between an
// unlink and a recreation, which is why these cases hold a descriptor on each
// original file until the operations relying on its identity have finished.
//
// The first case is the behavior those descriptors exist for. The second is the
// portable half of the evidence: it checks the descriptors are actually held for
// the whole window, on systems where the recreation does not reuse the pair and so
// cannot show the difference by itself.

// TestReplaceRefusesTargetRecreatedDuringPreparation verifies that a target
// unlinked and recreated while the candidate is prepared is refused, even when the
// replacement holds exactly the bytes the caller analyzed.
//
// The recreated file is a different file, so publishing over it would replace a
// file the caller never selected. Only the identity recorded before the operation
// began can tell the two apart, and that comparison is worth nothing if the
// recreated file is handed the unlinked inode's device and inode pair — which is
// what happens on Linux — so the original entry is held open until the checks are
// through with it.
func TestReplaceRefusesTargetRecreatedDuringPreparation(t *testing.T) {
	dir := injectDir(t)
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	fired := false
	recreated := false
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		fired = true
		before, err := os.Lstat(snap.Path)
		if err != nil {
			return err
		}
		if err := os.Remove(snap.Path); err != nil {
			return err
		}
		// The replacement holds the analyzed bytes, so no content comparison can
		// refuse it.
		if err := os.WriteFile(snap.Path, []byte(injectOriginal), 0o644); err != nil {
			return err
		}
		after, err := os.Lstat(snap.Path)
		if err != nil {
			return err
		}
		recreated = os.SameFile(before, after)
		t.Logf("the recreated file reused the original identity: %v", recreated)
		return nil
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !fired {
		t.Fatal("the prepared injection point was never reached, so this case tested nothing")
	}
	if err == nil || result.Changed {
		t.Fatalf("replace = %+v, %v; want a refusal for the recreated target", result, err)
	}
	if !errors.Is(err, ErrConflict) {
		t.Errorf("error = %v, want it to report the file changed underneath the caller", err)
	}
	if got := injectRead(t, snap.Path); got != injectOriginal {
		t.Errorf("target bytes = %q, want the recreated file left holding them", got)
	}
	if got := injectNames(t, dir); len(got) != 1 || got[0] != "a.go" {
		t.Errorf("directory entries = %q, want only the target", got)
	}
}

// TestReplaceHoldsIdentityHandlesForTheWholeOperation verifies that a descriptor
// stays open on the target and on the staged candidate for the whole window in
// which their identities are compared, and that none is left behind.
//
// The window is measured at the point between preparation and the publication
// checks, where the writing descriptor on the staged file is already closed: what
// is still open there is the directory handle plus one descriptor on each original
// file. Without those two, an inode freed during the operation can be reused by a
// file placed at the same name and every identity comparison would then be answering
// about the wrong file.
//
// Garbage collection is disabled for the duration so a leaked descriptor cannot be
// reclaimed by a finalizer, and the count comes from the directory of open
// descriptors, which some systems do not provide; the test skips there.
func TestReplaceHoldsIdentityHandlesForTheWholeOperation(t *testing.T) {
	dir := injectDir(t)
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	before, err := openDescriptorCount()
	if err != nil {
		t.Skipf("cannot count open descriptors on this system: %v", err)
	}

	during := 0
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		count, err := openDescriptorCount()
		if err != nil {
			t.Skipf("cannot count open descriptors on this system: %v", err)
		}
		during = count
		return nil
	}

	if _, err := replace(snap, []byte(injectCandidate), hook); err != nil {
		t.Fatalf("replace: %v", err)
	}
	after, err := openDescriptorCount()
	if err != nil {
		t.Skipf("cannot count open descriptors on this system: %v", err)
	}

	// One descriptor for the directory handle, one for the target, one for the
	// staged candidate: the staged writer is closed by this point.
	if held := during - before; held < 3 {
		t.Errorf("%d descriptors held during publication (baseline %d, during %d), "+
			"want at least 3: the target and the staged candidate must each still be held open",
			held, before, during)
	}
	if leaked := after - before; leaked > 0 {
		t.Errorf("%d descriptors left open after the call (baseline %d, after %d)", leaked, before, after)
	}
	if got := injectRead(t, snap.Path); got != injectCandidate {
		t.Errorf("target bytes = %q, want the published candidate", got)
	}
	if got := injectNames(t, dir); len(got) != 1 || got[0] != "a.go" {
		t.Errorf("directory entries = %q, want only the target", got)
	}
}
