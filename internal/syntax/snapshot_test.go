package syntax_test

import (
	"go/token"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// TestMatchesSnapshotBindsResultToBytes verifies that a discovery result is bound
// to the exact snapshot bytes it was discovered from.
//
// The binding must catch the stale case the review identified: a result discovered
// from one content interpreted against a different snapshot that shares its path
// and byte length. A path-only match would accept that and read the wrong bytes;
// the digest refuses it. A result this package did not discover carries no digest
// and matches nothing, so it can never be mistaken for a real discovery.
func TestMatchesSnapshotBindsResultToBytes(t *testing.T) {
	const path = "/gobigo-fixture/demo.go"
	const original = "package demo\n\n// gobigo Time: Θ(1)\nfunc F() {}\n"
	// sameLength differs from original in one byte of the bound and one of the
	// name, so the two fixtures hold the same number of bytes under one path.
	const sameLength = "package demo\n\n// gobigo Time: Θ(n)\nfunc G() {}\n"
	if len(original) != len(sameLength) {
		t.Fatalf("fixtures must hold equal bytes: %d vs %d", len(original), len(sameLength))
	}

	orig := source.Snapshot{Path: path, Data: []byte(original)}
	other := source.Snapshot{Path: path, Data: []byte(sameLength)}
	files := syntax.Discover([]source.Snapshot{orig})
	if len(files) != 1 {
		t.Fatalf("Discover returned %d files, want 1", len(files))
	}
	f := files[0]

	if !f.MatchesSnapshot(orig) {
		t.Error("a result does not match the snapshot it was discovered from")
	}
	if f.MatchesSnapshot(other) {
		t.Error("a result matches a same-path, same-length snapshot holding different content")
	}
	if (syntax.File{}).MatchesSnapshot(orig) {
		t.Error("a zero-value File matches a snapshot")
	}
}

// TestMatchesSnapshotCoversTheWholeSnapshot verifies that the digest covers every
// byte of the snapshot, including a leading byte order mark: a result discovered
// from one spelling of a file does not match the other spelling, even though the
// two differ only by the mark.
func TestMatchesSnapshotCoversTheWholeSnapshot(t *testing.T) {
	const path = "/gobigo-fixture/demo.go"
	const plain = "package demo\n\nfunc F() {}\n"
	const withBOM = "\xef\xbb\xbf" + plain

	plainSnap := source.Snapshot{Path: path, Data: []byte(plain)}
	bomSnap := source.Snapshot{Path: path, Data: []byte(withBOM)}
	files := syntax.Discover([]source.Snapshot{plainSnap, bomSnap})
	if len(files) != 2 {
		t.Fatalf("Discover returned %d files, want 2", len(files))
	}

	if !files[0].MatchesSnapshot(plainSnap) {
		t.Error("the plain result does not match the plain snapshot")
	}
	if files[0].MatchesSnapshot(bomSnap) {
		t.Error("the plain result matches the BOM snapshot")
	}
	if !files[1].MatchesSnapshot(bomSnap) {
		t.Error("the BOM result does not match the BOM snapshot")
	}
	if files[1].MatchesSnapshot(plainSnap) {
		t.Error("the BOM result matches the plain snapshot")
	}
}

// TestPhysicalResolvesPositionsFromItsOwnTree verifies that File.Physical resolves
// a position held from this result's syntax tree to the physical location the node
// already reports, and reports invalid — never fabricated — locations for the
// positions it cannot resolve.
func TestPhysicalResolvesPositionsFromItsOwnTree(t *testing.T) {
	const src = "package demo\n\n// a comment\nfunc F() {}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	// Every position this result's tree holds resolves to the node's own start,
	// and at least one resolves to a valid location.
	resolved := false
	for i, n := range fx.file.Nodes {
		got := fx.file.Physical(n.Node.Pos())
		if got != n.Range.Start {
			t.Errorf("node %d: Physical = %+v, want the node's start %+v", i, got, n.Range.Start)
		}
		if got.Valid() {
			resolved = true
		}
	}
	if !resolved {
		t.Error("no node position resolved to a valid physical location")
	}

	// Positions this package cannot resolve are reported invalid, not fabricated:
	// the zero position, and one past the end of any file it discovered.
	for _, p := range []token.Pos{token.NoPos, token.Pos(1 << 40)} {
		if got := fx.file.Physical(p); got.Valid() {
			t.Errorf("Physical(%d) = %+v, want invalid", int(p), got)
		}
	}
	// A File this package did not discover has no token file to resolve against,
	// so every position is invalid.
	if got := (syntax.File{}).Physical(token.Pos(10)); got.Valid() {
		t.Errorf("an undiscovered File resolved a position: %+v", got)
	}
}
