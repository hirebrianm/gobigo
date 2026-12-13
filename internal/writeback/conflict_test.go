//go:build darwin || linux

package writeback_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/writeback"
)

// The tests here drive the guard that specification section 4.9 and test FAIL-2
// describe: the bytes the caller analyzed must still be the bytes on disk when the
// candidate is published, or the write is refused and the concurrent edit survives.
//
// Every conflict below is produced deterministically by changing the file between
// two calls, never by racing a goroutine against the implementation. A timing-based
// test would pass for the wrong reason on a slow machine and fail on a fast one.

// concurrentEdit holds bytes of exactly the same length as lfSource with one
// character changed, so the conflict cannot be detected by comparing sizes.
const concurrentEdit = "package demp\n\nfunc F() {}\n"

// TestReplaceRefusesConcurrentEditWithSameSize verifies that a concurrent edit of
// the same length as the analyzed bytes is a conflict. A guard built on file size
// would publish over the edit here.
func TestReplaceRefusesConcurrentEditWithSameSize(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	snapshot := file.snapshot()

	// Someone else saves the file after the caller loaded it.
	if err := os.WriteFile(file.path, []byte(concurrentEdit), 0o644); err != nil {
		t.Fatalf("concurrent edit: %v", err)
	}
	if len(concurrentEdit) != len(lfSource) {
		t.Fatalf("the fixture is not length-preserving: %d vs %d", len(concurrentEdit), len(lfSource))
	}

	result, err := writeback.Replace(snapshot, []byte(lfChanged))
	if !errors.Is(err, writeback.ErrConflict) {
		t.Fatalf("Replace error = %v, want it to wrap ErrConflict", err)
	}
	if result.Changed || result.HardLinked {
		t.Errorf("Result = %+v, want the zero result on a conflict", result)
	}
	// The concurrent edit is the newer truth and must survive: it is the whole
	// reason the guard exists rather than a nicety.
	if got := string(readSource(t, file.path)); got != concurrentEdit {
		t.Errorf("target bytes = %q, want the concurrent edit preserved", got)
	}
	if got := dirEntries(t, dir); len(got) != 1 {
		t.Errorf("directory entries = %q, want only the target; a conflict must leave no temporary entry", got)
	}
}

// TestReplaceRefusesStaleSnapshotAfterEqualLengthRewrite verifies the guard is a
// content check rather than a metadata check: the file's size and its recorded
// modification time are both restored to their original values, so only the bytes
// can tell the two apart.
func TestReplaceRefusesStaleSnapshotAfterEqualLengthRewrite(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	snapshot := file.snapshot()
	before := statSource(t, file.path)

	if err := os.WriteFile(file.path, []byte(concurrentEdit), 0o644); err != nil {
		t.Fatalf("concurrent edit: %v", err)
	}
	// Restore the recorded modification time, so a timestamp comparison would
	// wrongly conclude nothing changed.
	if err := os.Chtimes(file.path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	after := statSource(t, file.path)
	if after.Size() != before.Size() {
		t.Errorf("the fixture changed size: %d vs %d", after.Size(), before.Size())
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the fixture's modification time changed: %v vs %v", after.ModTime(), before.ModTime())
	}

	_, err := writeback.Replace(snapshot, []byte(lfChanged))
	if !errors.Is(err, writeback.ErrConflict) {
		t.Fatalf("Replace error = %v, want it to wrap ErrConflict", err)
	}
	if !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("error = %v, want it to report the digest comparison", err)
	}
	if got := string(readSource(t, file.path)); got != concurrentEdit {
		t.Errorf("target bytes = %q, want the concurrent edit preserved", got)
	}
}

// TestReplaceRefusesWhenTargetAlreadyHoldsTheCandidate verifies the rule the
// assignment states explicitly: a conflict is decided against the analyzed bytes,
// never against the proposed change.
//
// The file holds exactly what the caller proposed, but it did not hold what the
// caller analyzed, so the file changed underneath the caller and the plan was built
// without knowing it. The call reports ErrConflict and touches nothing — not the
// bytes, not the recorded state, and no temporary entry — rather than reporting a
// no-op as though its plan still described the file.
func TestReplaceRefusesWhenTargetAlreadyHoldsTheCandidate(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	snapshot := file.snapshot()

	// Another writer produced exactly the bytes the caller proposed to write.
	if err := os.WriteFile(file.path, []byte(lfChanged), 0o644); err != nil {
		t.Fatalf("candidate written in place: %v", err)
	}
	before := statSource(t, file.path)
	beforeEntries := dirEntries(t, dir)

	_, err := writeback.Replace(snapshot, []byte(lfChanged))
	if !errors.Is(err, writeback.ErrConflict) {
		t.Fatalf("Replace error = %v, want it to wrap ErrConflict", err)
	}
	if !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("error = %v, want it to report the digest comparison", err)
	}
	if got := string(readSource(t, file.path)); got != lfChanged {
		t.Errorf("target bytes = %q, want the bytes another writer produced left in place", got)
	}
	if after := statSource(t, file.path); !sameEntry(before, after) {
		t.Error("the file's recorded state changed; a refused publication must not write")
	}
	if got := dirEntries(t, dir); !equalStrings(got, beforeEntries) {
		t.Errorf("directory entries = %q, want %q; a refused publication must create no temporary entry", got, beforeEntries)
	}
}

// TestReplaceRefusesReplacedTarget verifies that a target replaced by a different
// file during the operation is refused rather than overwritten. The replacement
// holds different bytes, so the content guard reports it as a conflict.
func TestReplaceRefusesReplacedTarget(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	snapshot := file.snapshot()

	// A different file with the same length and the same recorded modification
	// time, holding different bytes: only the contents distinguish it.
	replacement := filePathIn(t, dir, "replacement.go")
	writeSource(t, replacement, []byte(concurrentEdit), 0o644)
	before := statSource(t, file.path)
	if err := os.Chtimes(replacement, before.ModTime(), before.ModTime()); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if err := os.Rename(replacement, file.path); err != nil {
		t.Fatalf("rename: %v", err)
	}

	result, err := writeback.Replace(snapshot, []byte(lfChanged))
	if !errors.Is(err, writeback.ErrConflict) {
		t.Fatalf("Replace error = %v, want it to wrap ErrConflict", err)
	}
	if result.Changed {
		t.Error("Result.Changed = true, want false; a conflict publishes nothing")
	}
	if got := string(readSource(t, file.path)); got != concurrentEdit {
		t.Errorf("target bytes = %q, want the replacement preserved", got)
	}
}

// TestReplacePublishesOverSubstitutionMadeBeforeTheCall records the boundary of the
// guard rather than a defect: the file was substituted before Replace was called, and
// the substitute holds exactly the bytes the caller analyzed with the same size and
// recorded modification time as the original.
//
// Nothing can tell that file from the original. The snapshot is all the caller can
// prove, and it says only what was read at load time; the call records the entry its
// path names when it starts, and this is that entry. The substitution is published
// over and the change is reported.
//
// A substitution made *during* the call is a different matter and is refused: see
// TestReplaceRefusesReplacementWithIdenticalBytes, which places the same swap while
// the candidate is being staged.
func TestReplacePublishesOverSubstitutionMadeBeforeTheCall(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	snapshot := file.snapshot()

	replacement := filePathIn(t, dir, "replacement.go")
	writeSource(t, replacement, []byte(lfSource), 0o644)
	before := statSource(t, file.path)
	if err := os.Chtimes(replacement, before.ModTime(), before.ModTime()); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if err := os.Rename(replacement, file.path); err != nil {
		t.Fatalf("rename: %v", err)
	}

	result, err := writeback.Replace(snapshot, []byte(lfChanged))
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if !result.Changed {
		t.Error("Result.Changed = false, want the write reported for what it did")
	}
	if got := string(readSource(t, file.path)); got != lfChanged {
		t.Errorf("target bytes = %q, want the candidate published", got)
	}
	if got := dirEntries(t, dir); len(got) != 1 {
		t.Errorf("directory entries = %q, want only the target", got)
	}
}

// TestReplaceRefusesTargetReplacedBySymbolicLink verifies that a target turned into
// a symbolic link during the operation is refused, so nothing is written through
// the link to a file outside the selected scope (specification ISO-3).
func TestReplaceRefusesTargetReplacedBySymbolicLink(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	snapshot := file.snapshot()
	outside := writeSource(t, filePathIn(t, dir, "outside.go"), []byte(lfSource), 0o644)

	// Replace the target with a link to a file the caller never selected.
	if err := os.Remove(file.path); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := os.Symlink(outside.path, file.path); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if _, err := writeback.Replace(snapshot, []byte(lfChanged)); err == nil {
		t.Fatal("Replace: want a refusal for a symlinked target, got none")
	}
	if got := string(readSource(t, outside.path)); got != lfSource {
		t.Errorf("the file outside the selection changed: %q", got)
	}
	if info, err := os.Lstat(file.path); err != nil {
		t.Errorf("lstat(%s): %v", file.path, err)
	} else if info.Mode()&os.ModeSymlink == 0 {
		t.Error("the symbolic link was replaced by a regular file; nothing may be written through it")
	}
}

// TestReplaceRefusesTargetRemovedDuringOperation verifies that a target deleted
// during the operation is refused rather than recreated.
func TestReplaceRefusesTargetRemovedDuringOperation(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	snapshot := file.snapshot()

	if err := os.Remove(file.path); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if _, err := writeback.Replace(snapshot, []byte(lfChanged)); err == nil {
		t.Fatal("Replace: want a refusal for a removed target, got none")
	}
	if _, err := os.Lstat(file.path); err == nil {
		t.Error("the missing target was created; write back never manufactures a file")
	}
	if got := dirEntries(t, dir); len(got) != 0 {
		t.Errorf("directory entries = %q, want none; a refusal must clean up the staged candidate", got)
	}
}

// TestReplaceRefusesTargetMadeReadOnlyDuringOperation verifies that a target made
// unwritable after the caller loaded it is refused rather than written.
func TestReplaceRefusesTargetMadeReadOnlyDuringOperation(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a root process can write a read-only file, so this fixture proves nothing")
	}
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	snapshot := file.snapshot()

	if err := os.Chmod(file.path, 0o444); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(file.path, 0o644) })

	if _, err := writeback.Replace(snapshot, []byte(lfChanged)); err == nil {
		t.Fatal("Replace: want a refusal for a target made read-only, got none")
	}
	if got := string(readSource(t, file.path)); got != lfSource {
		t.Errorf("target bytes = %q, want them preserved", got)
	}
	if got := dirEntries(t, dir); len(got) != 1 {
		t.Errorf("directory entries = %q, want only the target", got)
	}
}

// TestReplaceOperationsAreIndependent verifies that operations on separate files
// are independent: one refused publication neither rolls back nor blocks another.
func TestReplaceOperationsAreIndependent(t *testing.T) {
	dir := physicalTempDir(t)
	written := writeSource(t, filePathIn(t, dir, "written.go"), []byte(lfSource), 0o644)
	stale := writeSource(t, filePathIn(t, dir, "stale.go"), []byte(lfSource), 0o644)
	staleSnapshot := stale.snapshot()
	readOnly := writeSource(t, filePathIn(t, dir, "readonly.go"), []byte(lfSource), 0o444)

	// Make the second file's snapshot stale before its operation.
	if err := os.WriteFile(stale.path, []byte(concurrentEdit), 0o644); err != nil {
		t.Fatalf("concurrent edit: %v", err)
	}

	writtenResult, err := writeback.Replace(written.snapshot(), []byte(lfChanged))
	if err != nil {
		t.Fatalf("Replace(written): %v", err)
	}
	if !writtenResult.Changed {
		t.Error("Result.Changed = false for the writable target, want true")
	}

	if _, err := writeback.Replace(staleSnapshot, []byte(lfChanged)); !errors.Is(err, writeback.ErrConflict) {
		t.Errorf("Replace(stale) error = %v, want ErrConflict", err)
	}

	if _, err := writeback.Replace(readOnly.snapshot(), []byte(lfChanged)); err == nil {
		t.Error("Replace(readonly): want a refusal, got none")
	}

	// The successful write stands regardless of the two failures.
	if got := string(readSource(t, written.path)); got != lfChanged {
		t.Errorf("the successful write was rolled back: %q", got)
	}
	if got := string(readSource(t, stale.path)); got != concurrentEdit {
		t.Errorf("the stale target's concurrent edit was lost: %q", got)
	}
	if got := string(readSource(t, readOnly.path)); got != lfSource {
		t.Errorf("the read-only target changed: %q", got)
	}
}

// TestReplaceLeavesNoTemporaryEntryOnSuccess verifies that the staged candidate is
// consumed by the rename and leaves nothing behind.
func TestReplaceLeavesNoTemporaryEntryOnSuccess(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)

	if _, err := writeback.Replace(file.snapshot(), []byte(lfChanged)); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	got := dirEntries(t, dir)
	want := []string{"a.go"}
	if !equalStrings(got, want) {
		t.Errorf("directory entries = %q, want %q", got, want)
	}
	for _, name := range got {
		if strings.HasPrefix(name, ".gobigo") {
			t.Errorf("a staged candidate was left behind: %q", name)
		}
	}
}

// TestReplacePreservesConcurrentEditAcrossRepeatedAttempts verifies that a refused
// write does not consume the conflict: retrying with the same stale snapshot keeps
// reporting it rather than eventually succeeding.
func TestReplacePreservesConcurrentEditAcrossRepeatedAttempts(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	snapshot := file.snapshot()

	if err := os.WriteFile(file.path, []byte(concurrentEdit), 0o644); err != nil {
		t.Fatalf("concurrent edit: %v", err)
	}
	for attempt := range 3 {
		if _, err := writeback.Replace(snapshot, []byte(lfChanged)); !errors.Is(err, writeback.ErrConflict) {
			t.Fatalf("attempt %d: Replace error = %v, want ErrConflict every time", attempt+1, err)
		}
	}
	if got := string(readSource(t, file.path)); got != concurrentEdit {
		t.Errorf("target bytes = %q, want the concurrent edit still intact", got)
	}
}

// TestReplacePublishesAfterTheConflictIsResolved verifies the counterpart: once the
// snapshot describes the file as it now is, the same candidate publishes normally.
// Without this, a guard that always refused would also pass the tests above.
func TestReplacePublishesAfterTheConflictIsResolved(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)

	if err := os.WriteFile(file.path, []byte(concurrentEdit), 0o644); err != nil {
		t.Fatalf("concurrent edit: %v", err)
	}
	reloaded := sourceFile{path: file.path, data: readSource(t, file.path)}

	result, err := writeback.Replace(reloaded.snapshot(), []byte(lfChanged))
	if err != nil {
		t.Fatalf("Replace after reloading: %v", err)
	}
	if !result.Changed {
		t.Error("Result.Changed = false, want true")
	}
	if got := string(readSource(t, file.path)); got != lfChanged {
		t.Errorf("target bytes = %q, want the candidate published", got)
	}
	if string(reloaded.data) != concurrentEdit {
		t.Errorf("the reloaded snapshot = %q, want the reloaded bytes", reloaded.data)
	}
}
