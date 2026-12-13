//go:build darwin || linux

package writeback_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/hirebrianm/gobigo/internal/writeback"
)

// The fixtures below are the byte shapes specification section 5.1 requires a
// source-modifying tool to carry through unchanged. Every expected byte string is
// written out in the test rather than derived from the implementation, so a
// writeback that normalized, reformatted, or dropped a byte fails here.

const (
	lfSource  = "package demo\n\nfunc F() {}\n"
	lfChanged = "package demo\n\n// gobigo Time: Θ(n)\nfunc F(n int) int { return n }\n"
)

// TestReplacePreservesExactBytes covers the byte-exact publication guarantee
// (RT-3, END-1 read at the write layer): CRLF, mixed endings, a UTF-8 BOM, a
// missing final newline, and a fixture with no trailing byte all publish verbatim.
func TestReplacePreservesExactBytes(t *testing.T) {
	tests := []struct {
		name      string
		original  string
		candidate string
	}{
		{name: "LF", original: lfSource, candidate: lfChanged},
		{name: "CRLF", original: "package demo\r\n\r\nfunc F() {}\r\n", candidate: "package demo\r\n\r\n// gobigo Time: Θ(n)\r\nfunc F(n int) int { return n }\r\n"},
		{name: "mixed line endings", original: "package demo\r\nfunc F() {}\nfunc G() {}\r\n", candidate: "package demo\r\n// gobigo Time: Θ(1)\nfunc F() {}\nfunc G() {}\r\n"},
		{name: "UTF-8 BOM and Unicode", original: "\ufeffpackage démö\n\nfunc F() {}\n", candidate: "\ufeffpackage démö\n\n// gobigo Time: Θ(n) — ünïcødé\nfunc F(n int) int { return n }\n"},
		{name: "no final newline", original: "package demo\nfunc F() {}", candidate: "package demo\n\n// gobigo Time: Θ(n)\nfunc F(n int) int { return n }"},
		{name: "empty file", original: "", candidate: "package demo\n"},
		{name: "binary NUL and invalid UTF-8", original: "package demo\n// \x00\xff\xfe\n", candidate: "package demo\n// gobigo Time: Θ(1)\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := writeSource(t, filePath(t, "fixture.go"), []byte(tt.original), 0o644)

			result, err := writeback.Replace(file.snapshot(), []byte(tt.candidate))
			if err != nil {
				t.Fatalf("Replace: %v", err)
			}
			if !result.Changed {
				t.Error("Result.Changed = false, want true")
			}
			if got := string(readSource(t, file.path)); got != tt.candidate {
				t.Errorf("published bytes = %q, want %q", got, tt.candidate)
			}
		})
	}
}

// TestReplaceOrdinaryWrite verifies the ordinary case end to end: a changed
// candidate is published, the file reports the change, and the sibling files in the
// directory are untouched.
func TestReplaceOrdinaryWrite(t *testing.T) {
	dir := physicalTempDir(t)
	target := writeSource(t, filePath(t, "a.go"), []byte(lfSource), 0o644)
	sibling := writeSource(t, filePathIn(t, dir, "b.go"), []byte(lfSource), 0o644)

	result, err := writeback.Replace(target.snapshot(), []byte(lfChanged))
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if !result.Changed || result.HardLinked {
		t.Errorf("Result = %+v, want Changed and not HardLinked", result)
	}
	if got := string(readSource(t, target.path)); got != lfChanged {
		t.Errorf("published bytes = %q, want %q", got, lfChanged)
	}
	if got := readSource(t, sibling.path); !bytes.Equal(got, []byte(lfSource)) {
		t.Errorf("sibling bytes = %q, want them unchanged", got)
	}
}

// TestReplacePreservesPermissionBits verifies that the published file carries the
// target's original permission bits rather than the private bits of the staged
// temporary file, across several modes.
func TestReplacePreservesPermissionBits(t *testing.T) {
	for _, perm := range []os.FileMode{0o644, 0o600, 0o400 | 0o200, 0o755, 0o664} {
		t.Run(perm.String(), func(t *testing.T) {
			file := writeSource(t, filePath(t, "fixture.go"), []byte(lfSource), perm)

			if _, err := writeback.Replace(file.snapshot(), []byte(lfChanged)); err != nil {
				t.Fatalf("Replace: %v", err)
			}
			if got := statSource(t, file.path).Mode().Perm(); got != perm {
				t.Errorf("published mode = %v, want %v", got, perm)
			}
		})
	}
}

// TestReplaceNoWriteWhenIdentical covers specification section 4.4 step 6 and
// test IDEM-1 at the write layer: a candidate equal to the bytes on disk is not
// written, so the file keeps its directory entry, its modification time, and its
// permission bits, and no temporary file appears.
func TestReplaceNoWriteWhenIdentical(t *testing.T) {
	dir := physicalTempDir(t)
	file := writeSource(t, filePathIn(t, dir, "fixture.go"), []byte(lfSource), 0o640)
	before := statSource(t, file.path)
	beforeEntries := dirEntries(t, dir)

	// A candidate built fresh from the file's own bytes: nothing in this test
	// assumes the implementation reuses the caller's slice.
	result, err := writeback.Replace(file.snapshot(), []byte(lfSource))
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if result.Changed || result.HardLinked {
		t.Errorf("Result = %+v, want the zero change result", result)
	}

	after := statSource(t, file.path)
	if !sameEntry(before, after) {
		t.Errorf("the file was replaced: inode %v, want the unchanged entry %v", entryID(after), entryID(before))
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("modification time = %v, want the unchanged %v", after.ModTime(), before.ModTime())
	}
	if after.Mode() != before.Mode() {
		t.Errorf("mode = %v, want the unchanged %v", after.Mode(), before.Mode())
	}
	if got := dirEntries(t, dir); !equalStrings(got, beforeEntries) {
		t.Errorf("directory entries = %q, want %q; an identical candidate must create no temporary entry", got, beforeEntries)
	}
}

// TestReplaceDoesNotMutateCallerBuffers verifies that neither buffer the caller
// supplies is modified, on either the no-write path or the publishing path.
func TestReplaceDoesNotMutateCallerBuffers(t *testing.T) {
	for _, tt := range []struct {
		name      string
		original  string
		candidate string
	}{
		{name: "no write", original: lfSource, candidate: lfSource},
		{name: "publish", original: lfSource, candidate: lfChanged},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := writeSource(t, filePath(t, "fixture.go"), []byte(tt.original), 0o644)
			snapshot := file.snapshot()
			snapshotCopy := append([]byte(nil), snapshot.Data...)
			candidate := []byte(tt.candidate)
			candidateCopy := append([]byte(nil), candidate...)

			if _, err := writeback.Replace(snapshot, candidate); err != nil {
				t.Fatalf("Replace: %v", err)
			}
			if !bytes.Equal(snapshot.Data, snapshotCopy) {
				t.Errorf("the snapshot was mutated: %q, want %q", snapshot.Data, snapshotCopy)
			}
			if !bytes.Equal(candidate, candidateCopy) {
				t.Errorf("the candidate was mutated: %q, want %q", candidate, candidateCopy)
			}
		})
	}
}

// TestReplaceReportsHardLinkedTarget verifies specification test FAIL-4: the rename
// replaces one directory entry, so a hard-linked target reports that its other
// names keep the original contents.
func TestReplaceReportsHardLinkedTarget(t *testing.T) {
	dir := physicalTempDir(t)
	target := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	alias := filePathIn(t, dir, "alias.go")
	if err := os.Link(target.path, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	aliasBefore := readSource(t, alias)

	result, err := writeback.Replace(target.snapshot(), []byte(lfChanged))
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if !result.Changed {
		t.Error("Result.Changed = false, want true")
	}
	if !result.HardLinked {
		t.Error("Result.HardLinked = false, want true for a hard-linked target")
	}
	if got := string(readSource(t, target.path)); got != lfChanged {
		t.Errorf("target bytes = %q, want the published candidate", got)
	}
	// The other name still names the old inode, so it keeps the old contents. This
	// is inherent to rename, not a defect, and the result reports it rather than
	// concealing it.
	if got := readSource(t, alias); !bytes.Equal(got, aliasBefore) {
		t.Errorf("the other name's bytes = %q, want them to retain the original contents", got)
	}
}

// TestReplaceLeavesOtherNamesAlone verifies that an ordinary write touches only the
// selected file.
func TestReplaceLeavesOtherNamesAlone(t *testing.T) {
	dir := physicalTempDir(t)
	first := writeSource(t, filePathIn(t, dir, "a.go"), []byte(lfSource), 0o644)
	second := writeSource(t, filePathIn(t, dir, "b.go"), []byte(lfSource), 0o644)

	if _, err := writeback.Replace(first.snapshot(), []byte(lfChanged)); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if got := readSource(t, second.path); !bytes.Equal(got, []byte(lfSource)) {
		t.Errorf("the other file changed: %q", got)
	}
}
