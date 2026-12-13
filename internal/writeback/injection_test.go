//go:build darwin || linux

package writeback

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
)

// This file is in the package rather than in writeback_test so it can place a
// failure or a concurrent change at an exact point inside one call. That is the only
// way to test the cleanup and conflict guarantees deterministically: racing a
// goroutine against the implementation would pass for the wrong reason on a slow
// machine and fail on a fast one.
//
// The seam is the hook parameter of the unexported replace, not package state:
// nothing global is mutated, two concurrent calls observe nothing of each other, and
// the exported Replace passes nil. The behavior asserted here — the original bytes
// intact, no temporary entry left behind, and the conflict reported — is the same
// behavior the exported tests assert.

// errInjected is the failure the tests below inject at one point.
var errInjected = errors.New("injected failure")

const (
	injectOriginal  = "package demo\n\nfunc F() {}\n"
	injectEdited    = "package demp\n\nfunc F() {}\n"
	injectCandidate = "package demo\n\n// gobigo Time: Θ(n)\nfunc F(n int) int { return n }\n"
)

// injectDir returns a temporary directory whose path is physical. t.TempDir is not
// physical everywhere: on macOS the temporary root is conventionally reached
// through the /var alias, and this package enforces the physical-path policy.
func injectDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", dir, err)
	}
	return physical
}

// injectFixture writes a fixture file and returns its snapshot.
func injectFixture(t *testing.T, dir, name, content string) source.Snapshot {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return source.Snapshot{Path: path, Data: []byte(content)}
}

// injectNames lists the names in dir.
func injectNames(t *testing.T, dir string) []string {
	t.Helper()
	found, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	names := make([]string, 0, len(found))
	for _, entry := range found {
		names = append(names, entry.Name())
	}
	return names
}

// injectRead returns a file's bytes, failing the test when it cannot be read.
func injectRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- reading a fixture the test created.
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// TestReplaceFailsAfterStagingCleansUp verifies that a failure at each preparation
// step is reported and leaves both the target and the directory exactly as they
// were. The staged file exists at every one of these points, so each case proves
// the cleanup rather than the absence of a temporary file.
func TestReplaceFailsAfterStagingCleansUp(t *testing.T) {
	steps := []string{"write", "chmod", "sync", "close"}
	for _, step := range steps {
		t.Run(step, func(t *testing.T) {
			dir := injectDir(t)
			path := filepath.Join(dir, "a.go")
			snap := injectFixture(t, dir, "a.go", injectOriginal)

			// The failure is injected at the point the step is about to run, so
			// the temporary file already exists — created, and for the later steps
			// holding the candidate — when the failure lands.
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
				t.Fatalf("replace error = %v, want the injected failure", err)
			}
			if !fired {
				t.Fatalf("the %q injection point was never reached, so this case tested nothing", step)
			}
			if got := injectRead(t, path); got != injectOriginal {
				t.Errorf("target bytes = %q, want them untouched", got)
			}
			if got := injectNames(t, dir); len(got) != 1 {
				t.Errorf("directory entries = %q, want only the target; the staged file must be removed", got)
			}
		})
	}
}

// TestReplaceRefusesChangeBetweenPreparationAndPublication is the deterministic
// form of specification test FAIL-2: the file changes after the candidate is staged
// and before publication, and the change is refused.
//
// The edit is a same-length rewrite, so a guard built on the file's size or its
// recorded modification time would not see it. The concurrent bytes must survive.
func TestReplaceRefusesChangeBetweenPreparationAndPublication(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)
	if len(injectOriginal) != len(injectEdited) {
		t.Fatalf("the fixture is not length-preserving: %d vs %d", len(injectOriginal), len(injectEdited))
	}

	fired := false
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		fired = true
		return os.WriteFile(path, []byte(injectEdited), 0o644)
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !fired {
		t.Fatal("the injection point was never reached, so this case tested nothing")
	}
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("replace error = %v, want ErrConflict", err)
	}
	if result.Changed {
		t.Error("Result.Changed = true, want false; a conflict publishes nothing")
	}
	if got := injectRead(t, path); got != injectEdited {
		t.Errorf("target bytes = %q, want the concurrent edit preserved", got)
	}
	if got := injectNames(t, dir); len(got) != 1 {
		t.Errorf("directory entries = %q, want only the target", got)
	}
}

// TestReplaceRefusesSymlinkSubstitutionBeforePublication verifies that a target
// turned into a symbolic link after staging is refused, so nothing is written
// through the link to a file outside the selection (specification ISO-3).
func TestReplaceRefusesSymlinkSubstitutionBeforePublication(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)
	outside := injectFixture(t, dir, "outside.go", injectOriginal)

	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		return os.Symlink(outside.Path, path)
	}

	if _, err := replace(snap, []byte(injectCandidate), hook); err == nil {
		t.Fatal("replace: want a refusal for a symlink substituted before publication, got none")
	}
	if got := injectRead(t, outside.Path); got != injectOriginal {
		t.Errorf("the file outside the selection changed: %q", got)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Error("the symbolic link was replaced by a regular file; nothing may be written through it")
	}
	if got := injectNames(t, dir); len(got) != 2 {
		t.Errorf("directory entries = %q, want the substituted link and the outside file only", got)
	}
}

// TestReplaceRefusesRemovalBeforePublication verifies that a target deleted after
// staging is refused rather than recreated.
func TestReplaceRefusesRemovalBeforePublication(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		return os.Remove(path)
	}

	if _, err := replace(snap, []byte(injectCandidate), hook); err == nil {
		t.Fatal("replace: want a refusal for a target removed before publication, got none")
	}
	if _, err := os.Lstat(path); err == nil {
		t.Error("the missing target was created; write back never manufactures a file")
	}
	if got := injectNames(t, dir); len(got) != 0 {
		t.Errorf("directory entries = %q, want none", got)
	}
}

// TestReplaceRefusesPermissionChangeBeforePublication verifies that a target made
// unwritable after staging is refused rather than written.
func TestReplaceRefusesPermissionChangeBeforePublication(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a root process can write a read-only file, so this fixture proves nothing")
	}
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		return os.Chmod(path, 0o444)
	}

	if _, err := replace(snap, []byte(injectCandidate), hook); err == nil {
		t.Fatal("replace: want a refusal for a target made read-only before publication, got none")
	}
	if got := injectRead(t, path); got != injectOriginal {
		t.Errorf("target bytes = %q, want them preserved", got)
	}
	if got := injectNames(t, dir); len(got) != 1 {
		t.Errorf("directory entries = %q, want only the target", got)
	}
}

// TestReplaceRefusesTargetReplacementBeforePublication verifies that a target
// replaced by a different file after staging is refused. The replacement holds
// different bytes, so the content guard reports the conflict.
func TestReplaceRefusesTargetReplacementBeforePublication(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		return os.WriteFile(path, []byte(injectEdited), 0o644)
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("replace error = %v, want ErrConflict", err)
	}
	if result.Changed {
		t.Error("Result.Changed = true, want false; a conflict publishes nothing")
	}
	if got := injectRead(t, path); got != injectEdited {
		t.Errorf("target bytes = %q, want the replacement preserved", got)
	}
}

// TestReplaceRefusesStagedCandidateSubstitution verifies that the candidate this
// call staged is still the file it renames.
//
// The staged temporary file is removed and its name reused by a different entry
// before publication. Renaming whatever now holds that name would publish bytes this
// call never prepared, so the identity recorded when staging completed is compared
// against the entry the name denotes at publication time.
func TestReplaceRefusesStagedCandidateSubstitution(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	fired := false
	stagedPath := ""
	hook := func(stage, name string) error {
		// The hook runs at the observation point between preparation and the
		// publication checks, which is where the staged entry can be examined.
		if stage != "prepared" {
			return nil
		}
		fired = true
		staged := findStaged(t, dir)
		if staged == "" {
			return errors.New("no staged candidate found to substitute")
		}
		stagedPath = filepath.Join(dir, staged)
		if err := os.Remove(stagedPath); err != nil {
			return err
		}
		// Recreate the same name holding different bytes.
		return os.WriteFile(stagedPath, []byte(injectEdited), 0o644)
	}

	if _, err := replace(snap, []byte(injectCandidate), hook); err == nil {
		t.Fatal("replace: want a refusal for a substituted staged candidate, got none")
	}
	if !fired {
		t.Fatal("the injection point was never reached, so this case tested nothing")
	}
	if got := injectRead(t, path); got != injectOriginal {
		t.Errorf("target bytes = %q, want the original preserved", got)
	}
	// The name now holds an entry another writer put there. Cleanup removes only an
	// entry whose identity still matches the file this call created, so this one
	// must survive rather than be deleted as though it were the staged candidate.
	if got := injectRead(t, stagedPath); got != injectEdited {
		t.Errorf("the substituted entry = %q, want it left in place", got)
	}
}

// findStaged returns the name of the staged temporary file in dir, if there is one.
func findStaged(t *testing.T, dir string) string {
	t.Helper()
	found, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	for _, entry := range found {
		if strings.HasPrefix(entry.Name(), ".gobigo-writeback-") {
			return entry.Name()
		}
	}
	return ""
}

// TestReplaceRefusesReplacementWithIdenticalBytes verifies the identity guard on its
// own: while the candidate is being staged, the target is replaced by a different
// file holding exactly the bytes the caller analyzed.
//
// No content comparison can tell that file from the original, so only the entry
// identity recorded before the operation began can. Publishing here would silently
// swap the caller's selected file for one it never examined.
func TestReplaceRefusesReplacementWithIdenticalBytes(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	fired := false
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		fired = true
		sibling := filepath.Join(dir, "save.go")
		if err := os.WriteFile(sibling, []byte(injectOriginal), 0o644); err != nil {
			return err
		}
		return os.Rename(sibling, path)
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !fired {
		t.Fatal("the injection point was never reached, so this case tested nothing")
	}
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("replace error = %v, want ErrConflict for a replaced entry", err)
	}
	if result.Changed {
		t.Error("Result.Changed = true, want false; a refusal publishes nothing")
	}
	if got := injectRead(t, path); got != injectOriginal {
		t.Errorf("target bytes = %q, want them untouched", got)
	}
	if got := injectNames(t, dir); len(got) != 1 {
		t.Errorf("directory entries = %q, want only the target", got)
	}
}

// TestReplaceRefusesPermissionChangeBetweenPreparationAndPublication verifies that a
// target whose permission bits change while the candidate is staged is refused, even
// when the new bits are just as writable as the old ones.
//
// The published file carries the target's original bits, so a target that changed
// them is no longer the file the caller planned to modify.
func TestReplaceRefusesPermissionChangeBetweenPreparationAndPublication(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	fired := false
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		fired = true
		return os.Chmod(path, 0o666)
	}

	if _, err := replace(snap, []byte(injectCandidate), hook); err == nil {
		t.Fatal("replace: want a refusal for a target whose permission bits changed, got none")
	}
	if !fired {
		t.Fatal("the injection point was never reached, so this case tested nothing")
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != 0o666 {
		t.Errorf("published mode = %v, want the changed mode left alone and nothing published", got)
	}
	if got := injectRead(t, path); got != injectOriginal {
		t.Errorf("target bytes = %q, want them untouched", got)
	}
}

// TestReplaceRefusesTargetDirectoryMovedAway verifies that a directory moved out
// from under the operation is refused rather than written through.
//
// The directory handle keeps acting on the directory it was opened on, so the move
// is invisible to it: the renamed directory still holds the target, unchanged and
// eligible. What gives it away is that the path the caller holds no longer names the
// entry this call was given.
func TestReplaceRefusesTargetDirectoryMovedAway(t *testing.T) {
	root := injectDir(t)
	dir := filepath.Join(root, "src")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)
	moved := filepath.Join(root, "moved")

	fired := false
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		fired = true
		if err := os.Rename(dir, moved); err != nil {
			return err
		}
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
		// A different file is put where the caller's path points.
		return os.WriteFile(path, []byte(injectOriginal), 0o644)
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !fired {
		t.Fatal("the injection point was never reached, so this case tested nothing")
	}
	if err == nil || result.Changed {
		t.Fatalf("replace = %+v, %v; want a refusal, not a publication", result, err)
	}
	if got := injectRead(t, filepath.Join(moved, "a.go")); got != injectOriginal {
		t.Errorf("the moved target = %q, want it untouched", got)
	}
	if got := injectRead(t, path); got != injectOriginal {
		t.Errorf("the file at the caller's path = %q, want it untouched", got)
	}
	if got := injectNames(t, moved); len(got) != 1 {
		t.Errorf("directory entries in the moved directory = %q, want only the target; the staged candidate must be removed", got)
	}
}

// TestReplaceRefusesParentReplacedBySymbolicLink verifies that a directory replaced
// by a symbolic link reaching the very directory the operation is still using is
// refused.
//
// Everything the directory handle reports still looks right — the target is the same
// entry, holding the same bytes — but the caller's path now reaches its file through
// a link, so the path no longer denotes what it was verified to denote.
func TestReplaceRefusesParentReplacedBySymbolicLink(t *testing.T) {
	root := injectDir(t)
	dir := filepath.Join(root, "src")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	snap := injectFixture(t, dir, "a.go", injectOriginal)
	moved := filepath.Join(root, "moved")

	fired := false
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		fired = true
		if err := os.Rename(dir, moved); err != nil {
			return err
		}
		return os.Symlink(moved, dir)
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !fired {
		t.Fatal("the injection point was never reached, so this case tested nothing")
	}
	if err == nil || result.Changed {
		t.Fatalf("replace = %+v, %v; want a refusal, not a publication", result, err)
	}
	if got := injectRead(t, filepath.Join(moved, "a.go")); got != injectOriginal {
		t.Errorf("the target = %q, want it untouched", got)
	}
	if info, statErr := os.Lstat(dir); statErr != nil {
		t.Errorf("lstat %s: %v", dir, statErr)
	} else if info.Mode()&os.ModeSymlink == 0 {
		t.Error("the substituted symbolic link was replaced; nothing may be written through it")
	}
}

// TestReplaceRefusesStagedCandidateEditedInPlace verifies that the staged candidate
// is checked for its bytes and not only for its identity.
//
// The temporary file is edited through the same inode it was created as, so an
// identity comparison alone would accept it and publish bytes this call never
// prepared.
func TestReplaceRefusesStagedCandidateEditedInPlace(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	fired := false
	stagedPath := ""
	hook := func(stage, _ string) error {
		if stage != "prepared" {
			return nil
		}
		fired = true
		staged := findStaged(t, dir)
		if staged == "" {
			return errors.New("no staged candidate found")
		}
		stagedPath = filepath.Join(dir, staged)
		return os.WriteFile(stagedPath, []byte(injectEdited), 0o644)
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !fired {
		t.Fatal("the injection point was never reached, so this case tested nothing")
	}
	if err == nil || result.Changed {
		t.Fatalf("replace = %+v, %v; want a refusal, not a publication", result, err)
	}
	if got := injectRead(t, path); got != injectOriginal {
		t.Errorf("target bytes = %q, want the original preserved", got)
	}
	if _, statErr := os.Lstat(stagedPath); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("lstat(%s) = %v, want the edited candidate this call owned removed", stagedPath, statErr)
	}
}

// TestReplaceRefusesStagedCandidateSymlinked verifies that a staged name turned
// into a symbolic link before publication is refused, and that the link is left
// where it is.
//
// Renaming the link would replace the target with a link instead of publishing the
// candidate, and cleanup would then delete a file this call never created.
func TestReplaceRefusesStagedCandidateSymlinked(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)
	outside := injectFixture(t, dir, "outside.go", injectOriginal)

	fired := false
	stagedPath := ""
	hook := func(stage, _ string) error {
		// The substitution lands during preparation, before the staged file is
		// closed, which is the earliest point the name can be taken over.
		if stage != "sync" {
			return nil
		}
		fired = true
		staged := findStaged(t, dir)
		if staged == "" {
			return errors.New("no staged candidate found")
		}
		stagedPath = filepath.Join(dir, staged)
		if err := os.Remove(stagedPath); err != nil {
			return err
		}
		return os.Symlink(outside.Path, stagedPath)
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if !fired {
		t.Fatal("the injection point was never reached, so this case tested nothing")
	}
	if err == nil || result.Changed {
		t.Fatalf("replace = %+v, %v; want a refusal, not a publication", result, err)
	}
	if got := injectRead(t, path); got != injectOriginal {
		t.Errorf("target bytes = %q, want the original preserved", got)
	}
	if got := injectRead(t, outside.Path); got != injectOriginal {
		t.Errorf("the file the link names = %q, want it untouched", got)
	}
	if dst, readErr := os.Readlink(stagedPath); readErr != nil || dst != outside.Path {
		t.Errorf("the substituted link is gone or changed: %q, %v", dst, readErr)
	}
}

// TestReplaceHookRunsOnThePublishingPath confirms the seam does not disturb the
// success path: with a hook that changes nothing, the publication proceeds and
// reports the change. Without this, a seam that always failed would pass every test
// above.
func TestReplaceHookRunsOnThePublishingPath(t *testing.T) {
	dir := injectDir(t)
	path := filepath.Join(dir, "a.go")
	snap := injectFixture(t, dir, "a.go", injectOriginal)

	var stages []string
	hook := func(stage, _ string) error {
		stages = append(stages, stage)
		return nil
	}

	result, err := replace(snap, []byte(injectCandidate), hook)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if !result.Changed {
		t.Error("Result.Changed = false, want true")
	}
	if got := injectRead(t, path); got != injectCandidate {
		t.Errorf("target bytes = %q, want the candidate published", got)
	}
	if len(stages) == 0 {
		t.Error("the hook was never consulted, so the seam is not exercised by the success path")
	}
	if got := injectNames(t, dir); len(got) != 1 {
		t.Errorf("directory entries = %q, want only the target", got)
	}
}

// TestReplaceConcurrentCallsAreIndependent verifies that the operation holds no
// state between calls: two publications in the same directory, each with its own
// hook, produce their own outcomes.
func TestReplaceConcurrentCallsAreIndependent(t *testing.T) {
	dir := injectDir(t)
	first := injectFixture(t, dir, "a.go", injectOriginal)
	second := injectFixture(t, dir, "b.go", injectOriginal)

	firstResult, firstErr := replace(first, []byte(injectCandidate),
		func(string, string) error { return errInjected })
	secondResult, secondErr := replace(second, []byte(injectCandidate), nil)

	if !errors.Is(firstErr, errInjected) {
		t.Errorf("the failing call's error = %v, want the injected failure", firstErr)
	}
	if firstResult.Changed {
		t.Error("the failing call reported a change")
	}
	if secondErr != nil {
		t.Errorf("the succeeding call's error = %v, want none", secondErr)
	}
	if !secondResult.Changed {
		t.Error("the succeeding call reported no change")
	}
	if got := injectRead(t, first.Path); got != injectOriginal {
		t.Errorf("the failing call's target changed: %q", got)
	}
	if got := injectRead(t, second.Path); got != injectCandidate {
		t.Errorf("the succeeding call's target = %q, want the candidate published", got)
	}
	if got := injectNames(t, dir); len(got) != 2 {
		t.Errorf("directory entries = %q, want only the two targets", got)
	}
}
