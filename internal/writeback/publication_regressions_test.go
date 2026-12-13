//go:build darwin || linux

package writeback

import (
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"
)

// This file holds the regression tests for the publication checks an independent
// review found too weak. Each case reproduces one failure they found: a descriptor
// leaked by every failure before the staged file was closed, a symbolic link
// substituted for an ancestor above the file's immediate parent, and a hard link
// created while the candidate was prepared going unreported.
//
// Like the rest of injection_test.go, the cases run in the package so they can
// place a change at an exact point inside one call through the hook seam, which
// is the only deterministic way to reach these states.

// TestStageFailuresCloseTheirDescriptors verifies that every failure before the
// staged file is closed releases its descriptor.
//
// The failures are the preparation steps the injection points model — the write,
// the chmod, the flush, and the close — and each one lands after the temporary
// file exists but before stage's explicit close. A failure path that returns
// without closing the file would hold a descriptor until the process exits.
//
// Garbage collection is disabled for the duration of the test: a leaked
// descriptor would otherwise be reclaimed by a finalizer, and the leak would not
// show up in the count. It is restored when the test ends. The descriptor count
// comes from the directory of open descriptors, which some systems do not
// provide; the test skips there rather than failing.
func TestStageFailuresCloseTheirDescriptors(t *testing.T) {
	dir := injectDir(t)
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	before, err := openDescriptorCount()
	if err != nil {
		t.Skipf("cannot count open descriptors on this system: %v", err)
	}

	steps := []string{"write", "chmod", "sync", "close"}
	for i := range 12 {
		step := steps[i%len(steps)]
		fired := false
		hook := func(stage, _ string) error {
			if stage == step {
				fired = true
				return errInjected
			}
			return nil
		}
		_, err := replace(snap, []byte(injectCandidate), hook)
		if !errors.Is(err, errInjected) {
			t.Fatalf("iteration %d: replace error = %v, want the injected failure", i, err)
		}
		if !fired {
			t.Fatalf("iteration %d: the %q injection point was never reached", i, step)
		}
	}
	after, err := openDescriptorCount()
	if err != nil {
		t.Skipf("cannot count open descriptors on this system: %v", err)
	}
	if after > before+1 {
		t.Errorf("%d open descriptors leaked by 12 pre-close failures (before %d, after %d)",
			after-before, before, after)
	}
	if got := injectRead(t, snap.Path); got != injectOriginal {
		t.Errorf("target bytes = %q, want them untouched", got)
	}
	if got := injectNames(t, dir); len(got) != 1 {
		t.Errorf("directory entries = %q, want only the target", got)
	}
}

// openDescriptorCount counts the open file descriptors of this process through
// the directory that exposes them.
func openDescriptorCount() (int, error) {
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		return 0, err
	}
	return len(entries), nil
}

// TestReplaceRefusesAncestorReplacedBySymbolicLink verifies that a symbolic link
// substituted for an ancestor above the file's immediate parent is refused.
//
// Renaming the parent directory and putting a link to the moved directory at its
// old name leaves the file and the directory immediately above it pointing at the
// same inodes, so a check that compares only those two observations cannot tell
// the substitution apart from nothing happening. The whole path is re-resolved
// before publication, and the write must be refused with the original bytes
// intact.
func TestReplaceRefusesAncestorReplacedBySymbolicLink(t *testing.T) {
	dir := injectDir(t)
	if err := os.MkdirAll(filepath.Join(dir, "parent", "child"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	snap := injectFixture(t, dir, "parent/child/a.go", injectOriginal)

	parent := filepath.Join(dir, "parent")
	moved := filepath.Join(dir, "renamed")
	fired := false
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		fired = true
		if err := os.Rename(parent, moved); err != nil {
			return err
		}
		return os.Symlink(moved, parent)
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !fired {
		t.Fatal("the prepared injection point was never reached")
	}
	if err == nil {
		t.Fatalf("expected a refusal, got %+v", result)
	}
	// The caller's path now reaches the moved directory through the substituted
	// ancestor. The file there must still hold the analyzed bytes: nothing was
	// published through the link.
	if got := injectRead(t, snap.Path); got != injectOriginal {
		t.Errorf("target bytes = %q, want them untouched", got)
	}
	if got := injectRead(t, filepath.Join(moved, "child", "a.go")); got != injectOriginal {
		t.Errorf("moved target bytes = %q, want them untouched", got)
	}
	// The moved directory holds only its original file: the staged candidate was
	// cleaned up and no bytes were published.
	if got := injectNames(t, filepath.Join(moved, "child")); len(got) != 1 || got[0] != "a.go" {
		t.Errorf("entries in the moved directory = %q, want only a.go", got)
	}
}

// TestReplaceReportsHardLinkCreatedDuringPreparation verifies that a hard link
// created while the candidate was prepared is reported.
//
// The link count recorded at eligibility cannot see a link created afterwards, so
// the report is taken from the file information at publication. The alias keeps
// the original contents, which is exactly what the report tells the caller.
func TestReplaceReportsHardLinkCreatedDuringPreparation(t *testing.T) {
	dir := injectDir(t)
	snap := injectFixture(t, dir, "a.go", injectOriginal)
	alias := filepath.Join(dir, "alias.go")

	fired := false
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		fired = true
		return os.Link(snap.Path, alias)
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !fired {
		t.Fatal("the prepared injection point was never reached")
	}
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if !result.Changed || !result.HardLinked {
		t.Errorf("result = %+v, want Changed and HardLinked", result)
	}
	if got := injectRead(t, snap.Path); got != injectCandidate {
		t.Errorf("target bytes = %q, want the published candidate", got)
	}
	if got := injectRead(t, alias); got != injectOriginal {
		t.Errorf("alias bytes = %q, want the original contents", got)
	}
}
