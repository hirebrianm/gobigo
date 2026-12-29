package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// The fingerprint tests build portable synthetic roots: a group1 corpus export
// with nested packages and a group2-style directory of their own, so every
// figure is derived from files the test wrote rather than from anything on the
// machine running them.

// writeSource states one synthetic input file, creating its parents.
func writeSource(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// writeTargetList states one synthetic target list, one ID<TAB>target pair per
// line, the way the driver states it.
func writeTargetList(t *testing.T, root string, pairs [][2]string) string {
	t.Helper()
	var out strings.Builder
	for _, pair := range pairs {
		out.WriteString(pair[0] + "\t" + pair[1] + "\n")
	}
	path := filepath.Join(root, "targets.txt")
	if err := os.WriteFile(path, []byte(out.String()), 0o600); err != nil {
		t.Fatalf("write the target list: %v", err)
	}
	return path
}

// group1Fixture lays one synthetic corpus export: two packages with a nested
// subpackage, a test file and a generated file beside the sources, and a
// non-Go file no run reads. It returns the export root the patterns resolve
// under and the target list the driver would state for it.
func group1Fixture(t *testing.T) (export, targets string) {
	t.Helper()
	root := t.TempDir()
	export = filepath.Join(root, "corpus")
	writeSource(t, filepath.Join(export, "cmd", "app.go"), "package main\n")
	writeSource(t, filepath.Join(export, "cmd", "sub", "deep.go"), "package sub\n")
	writeSource(t, filepath.Join(export, "cmd", "gen.go"), "// generated\npackage main\n")
	writeSource(t, filepath.Join(export, "internal", "x.go"), "package internal\n")
	writeSource(t, filepath.Join(export, "internal", "x_test.go"), "package internal_test\n")
	writeSource(t, filepath.Join(export, "internal", "context.go"), "package internal\n")
	writeSource(t, filepath.Join(export, "README.md"), "not a source\n")
	targets = writeTargetList(t, root, [][2]string{
		{"cmd/...", "cmd/..."},
		{"internal/...", "internal/..."},
	})
	return export, targets
}

// group2Fixture lays one synthetic nonrecursive directory beside a subpackage
// whose files sit outside the baseline's one-directory-deep scope.
func group2Fixture(t *testing.T) (dir, targets string) {
	t.Helper()
	root := t.TempDir()
	dir = filepath.Join(root, "slices")
	writeSource(t, filepath.Join(dir, "slices.go"), "package slices\n")
	writeSource(t, filepath.Join(dir, "slices_test.go"), "package slices_test\n")
	writeSource(t, filepath.Join(dir, "LICENSE"), "not a source\n")
	targets = writeTargetList(t, root, [][2]string{{"slices", dir}})
	return dir, targets
}

// fingerprintOf states one group's digest, failing the test when the helper
// refuses the input it was handed.
func fingerprintOf(t *testing.T, group, root, targets string) string {
	t.Helper()
	digest, err := groupFingerprint(group, root, targets)
	if err != nil {
		t.Fatalf("groupFingerprint: %v", err)
	}
	return digest
}

// TestGroupFingerprintIsDeterministicAndRelocationIndependent holds the digest
// to the sources alone: two runs over one tree agree, a tree restated under
// another root keeps its figure, a target list stated in another order keeps
// its figure, and a context-only file the runs could read carries the same
// weight as a selected one.
func TestGroupFingerprintIsDeterministicAndRelocationIndependent(t *testing.T) {
	export, targets := group1Fixture(t)
	first := fingerprintOf(t, "group1", export, targets)
	second := fingerprintOf(t, "group1", export, targets)
	if first != second {
		t.Fatalf("two runs over one tree differ: %s and %s", first, second)
	}
	// The same sources under another root and another target order: the figure
	// is the sources', not the paths' or the listing's.
	moved, _ := group1Fixture(t)
	movedTargets := writeTargetList(t, filepath.Dir(moved), [][2]string{
		{"internal/...", "internal/..."},
		{"cmd/...", "cmd/..."},
	})
	relocated := fingerprintOf(t, "group1", moved, movedTargets)
	if first != relocated {
		t.Errorf("the relocated tree digests %s, want %s", relocated, first)
	}
	// A context-only file the runs could read is part of the evidence even
	// though no declaration of it was evaluated: changing its bytes changes
	// the figure.
	writeSource(t, filepath.Join(export, "internal", "context.go"), "package internal\n// restated\n")
	if after := fingerprintOf(t, "group1", export, targets); after == first {
		t.Errorf("a context file's content change left the digest at %s", first)
	}
}

// TestGroupFingerprintNoticesAdditionsAndRemovals holds the digest to the whole
// set of sources: an added and a removed .go file each move it, a non-Go file
// no run reads does not, and a nested file the recursive walk reaches carries
// the group even though no top-level listing shows it.
func TestGroupFingerprintNoticesAdditionsAndRemovals(t *testing.T) {
	export, targets := group1Fixture(t)
	before := fingerprintOf(t, "group1", export, targets)

	writeSource(t, filepath.Join(export, "internal", "added.go"), "package internal\n")
	if after := fingerprintOf(t, "group1", export, targets); after == before {
		t.Errorf("an added .go file left the digest at %s", before)
	}
	if err := os.Remove(filepath.Join(export, "internal", "added.go")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if after := fingerprintOf(t, "group1", export, targets); after != before {
		t.Errorf("removing the added file restated the digest as %s, want %s", after, before)
	}

	writeSource(t, filepath.Join(export, "internal", "note.txt"), "not a source\n")
	if after := fingerprintOf(t, "group1", export, targets); after != before {
		t.Errorf("a non-Go file moved the digest to %s, want %s", after, before)
	}
	if err := os.Remove(filepath.Join(export, "internal", "note.txt")); err != nil {
		t.Fatalf("remove: %v", err)
	}

	writeSource(t, filepath.Join(export, "cmd", "sub", "nested", "deep.go"), "package nested\n")
	if after := fingerprintOf(t, "group1", export, targets); after == before {
		t.Errorf("a nested .go file left the digest at %s", before)
	}
}

// TestGroupFingerprintStatesSameNameFileApart holds the framing to the one job
// it has: two entries the naive stream would spell as one stream never are.
// The first tree states ID "ab" over a file "c.go" and the second states ID "a"
// over a file "bc.go", which plain concatenation spells alike. Both trees hold
// the same bytes, so without the length in front of every field their digests
// would be one figure; the figures differ, so the framing holds.
func TestGroupFingerprintStatesSameNameFileApart(t *testing.T) {
	leftRoot, rightRoot := t.TempDir(), t.TempDir()
	left := filepath.Join(leftRoot, "left")
	right := filepath.Join(rightRoot, "right")
	writeSource(t, filepath.Join(left, "c.go"), "package x\n")
	writeSource(t, filepath.Join(right, "bc.go"), "package x\n")
	leftTargets := writeTargetList(t, leftRoot, [][2]string{{"ab", left}})
	rightTargets := writeTargetList(t, rightRoot, [][2]string{{"a", right}})
	// Plain concatenation spells the two entries alike ("ab"+"c.go" is "a"+"bc.go"
	// read as one stream), so the length in front of every field is what keeps
	// them apart; without it the two trees would share a figure.
	if "ab"+"c.go" != "a"+"bc.go" {
		t.Fatal("the near miss no longer holds")
	}
	first := fingerprintOf(t, "group2", "", leftTargets)
	second := fingerprintOf(t, "group2", "", rightTargets)
	if first == second {
		t.Errorf("the two spellings share the digest %s, so the framing does not hold", first)
	}
	writeSource(t, filepath.Join(left, "c.go"), "package x\n// restated\n")
	if after := fingerprintOf(t, "group2", "", leftTargets); after == first {
		t.Errorf("restating one file left the digest at %s", first)
	}
}

// TestGroupFingerprintReadsNonrecursiveScopes holds groups 2 and 3 to the
// baseline's one-directory-deep scope: the directory's own .go files carry the
// group, a subdirectory's do not, and a non-Go file no run reads does not.
func TestGroupFingerprintReadsNonrecursiveScopes(t *testing.T) {
	dir, targets := group2Fixture(t)
	before := fingerprintOf(t, "group2", "", targets)
	writeSource(t, filepath.Join(dir, "nested", "deep.go"), "package nested\n")
	if after := fingerprintOf(t, "group2", "", targets); before != after {
		t.Errorf("a subdirectory outside the scope moved the digest to %s, want %s", after, before)
	}
	writeSource(t, filepath.Join(dir, "strings.go"), "package slices\n")
	if changed := fingerprintOf(t, "group2", "", targets); changed == before {
		t.Errorf("an added .go file left the digest at %s", before)
	}
}

// TestGroupFingerprintRefusesUnreadableRoots holds the helper to its refusals:
// a missing target, a pattern that escapes the root, a target that is not one
// of the group's shapes, and a directory that holds no source are each a
// refusal, not a figure.
func TestGroupFingerprintRefusesUnreadableRoots(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "empty-dir")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cases := []struct {
		name    string
		group   string
		root    string
		targets [][2]string
		want    string
	}{
		{
			name:  "the group1 pattern directory is missing",
			group: "group1", root: "",
			targets: [][2]string{{"cmd/...", "missing/..."}},
			want:    "cannot read the group1 target directory",
		},
		{
			name:  "the group1 pattern escapes the root",
			group: "group1", root: "",
			targets: [][2]string{{"cmd/...", "../escape/..."}},
			want:    "escapes the corpus root",
		},
		{
			name:  "the group1 target is not a package pattern",
			group: "group1", root: "",
			targets: [][2]string{{"cmd", "cmd"}},
			want:    "not a package pattern",
		},
		{
			name:  "the directory holds no .go file",
			group: "group2", root: "",
			targets: [][2]string{{"empty", empty}},
			want:    "holds no .go file",
		},
		{
			name:  "the target is not absolute",
			group: "group2", root: "",
			targets: [][2]string{{"relative", "slices"}},
			want:    "not an absolute directory",
		},
		{
			name:  "the directory is missing",
			group: "group3", root: "",
			targets: [][2]string{{"missing", filepath.Join(root, "missing-dir")}},
			want:    "cannot read the group3 target directory",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			targets := writeTargetList(t, root, testCase.targets)
			_, err := groupFingerprint(testCase.group, testCase.root, targets)
			if err == nil {
				t.Fatalf("groupFingerprint accepted the input, want a mention of %q", testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("groupFingerprint = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

// TestGroupFingerprintRefusesSymlinksAndUnreadableFiles holds the helper to the
// file-level refusals: a symlinked source inside the tree, a symlinked target
// directory and a source the runs could not read are each a refusal.
func TestGroupFingerprintRefusesSymlinksAndUnreadableFiles(t *testing.T) {
	root := t.TempDir()

	// A symlinked source inside the tree.
	export := filepath.Join(root, "corpus")
	writeSource(t, filepath.Join(export, "cmd", "app.go"), "package main\n")
	real := filepath.Join(export, "cmd", "real.go")
	writeSource(t, real, "package main\n")
	if err := os.Symlink(real, filepath.Join(export, "cmd", "link.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	targets := writeTargetList(t, root, [][2]string{{"cmd/...", "cmd/..."}})
	_, err := groupFingerprint("group1", export, targets)
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a symlinked source = %v, want a mention of %q", err, "not a regular file")
	}

	// A symlinked target directory.
	outside := filepath.Join(root, "outside")
	writeSource(t, filepath.Join(outside, "x.go"), "package outside\n")
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	targets = writeTargetList(t, root, [][2]string{{"linked", link}})
	_, err = groupFingerprint("group2", root, targets)
	if err == nil || !strings.Contains(err.Error(), "is a symlink") {
		t.Errorf("a symlinked directory = %v, want a mention of %q", err, "is a symlink")
	}

	// A source the runs could not read.
	private := filepath.Join(root, "private")
	secret := filepath.Join(private, "secret.go")
	writeSource(t, secret, "package private\n")
	if os.Geteuid() == 0 {
		t.Skip("root reads every file, so the unreadable refusal cannot be held")
	}
	if err := os.Chmod(secret, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	targets = writeTargetList(t, root, [][2]string{{"private", private}})
	_, err = groupFingerprint("group2", root, targets)
	if err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Errorf("an unreadable source = %v, want a mention of %q", err, "cannot read")
	}
}

// TestGroupFingerprintRefusesMalformedTargetLists holds the target list to its
// shape: an empty list, a malformed line and a repeated ID are each a refusal.
func TestGroupFingerprintRefusesMalformedTargetLists(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"an empty list", "", "names no target"},
		{"a line without a pair", "cmd\n", "not an ID and target pair"},
		{"a repeated ID", "a\tone\na\ttwo\n", "repeats the target ID"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			path := filepath.Join(root, "targets.txt")
			if err := os.WriteFile(path, []byte(testCase.content), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			_, err := groupFingerprint("group2", root, path)
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("groupFingerprint = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

// TestFingerprintRunPrintsTheDigestAlone holds the helper mode to its surface:
// the digest and nothing else on stdout, and a refusal prints nothing at all.
func TestFingerprintRunPrintsTheDigestAlone(t *testing.T) {
	export, targets := group1Fixture(t)
	var out bytes.Buffer
	if err := fingerprintRun([]string{
		"--group", "group1", "--root", export, "--targets", targets,
	}, &out); err != nil {
		t.Fatalf("fingerprintRun: %v", err)
	}
	want := fingerprintOf(t, "group1", export, targets) + "\n"
	if out.String() != want {
		t.Errorf("stdout = %q, want %q", out.String(), want)
	}
	var refused bytes.Buffer
	err := fingerprintRun([]string{
		"--group", "group2", "--root", export, "--targets", targets,
	}, &refused)
	if err == nil {
		t.Fatal("fingerprintRun accepted a root beside a non-group1 target list")
	}
	if refused.Len() != 0 {
		t.Errorf("a refusal printed %q, want nothing", refused.String())
	}
}

// TestLoadFingerprintsHoldsTheCaptureProvenance holds the reconciler side: the
// driver's digest files are required, and only a lowercase SHA-256 is one.
func TestLoadFingerprintsHoldsTheCaptureProvenance(t *testing.T) {
	root := captureRoot(t)
	writeCapture(t, root, []string{baseHash}, realisticExplain, realisticExplain, "3", "0")
	digests, err := loadFingerprints(root)
	if err != nil {
		t.Fatalf("loadFingerprints: %v", err)
	}
	if len(digests) != len(corpusGroups) {
		t.Fatalf("loaded %d digests, want %d", len(digests), len(corpusGroups))
	}
	for index, group := range corpusGroups {
		if digests[index] != fixtureDigest(group) {
			t.Errorf("%s fingerprint = %q, want %q", group, digests[index], fixtureDigest(group))
		}
	}
	// Each case builds its own capture and mutates one group's digest file, so
	// no case can pass on an earlier case's mutation, and the refusal must name
	// the group the mutation sits in.
	cases := []struct {
		name    string
		group   string
		content string
		remove  bool
		want    string
	}{
		{name: "the digest file is missing", group: "group2", remove: true,
			want: "cannot read the input fingerprint"},
		{name: "the digest is not a hash", group: "group1", content: "nope\n",
			want: "is not a SHA-256 fingerprint"},
		{name: "the digest is upper case", group: "group3",
			content: strings.ToUpper(fixtureDigest("group3")) + "\n",
			want:    "is not a SHA-256 fingerprint"},
		{name: "the digest is short", group: "group1",
			content: fixtureDigest("group1")[:63] + "\n",
			want:    "is not a SHA-256 fingerprint"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := captureRoot(t)
			writeCapture(t, root, []string{baseHash}, realisticExplain, realisticExplain, "3", "0")
			path := filepath.Join(root, testCase.group+".sha256")
			if testCase.remove {
				if err := os.Remove(path); err != nil {
					t.Fatalf("remove: %v", err)
				}
			} else if err := os.WriteFile(path, []byte(testCase.content), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			_, err := loadFingerprints(root)
			if err == nil {
				t.Fatalf("loadFingerprints accepted the capture, want a mention of %q", testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) || !strings.Contains(err.Error(), testCase.group) {
				t.Errorf("loadFingerprints = %v, want a mention of %q and of the group %q",
					err, testCase.want, testCase.group)
			}
		})
	}
}

// TestRunRefusesACaptureWithoutFingerprints holds the reconciliation itself: a
// capture whose runs read unnamed sources is refused end to end, and the same
// capture with its digests stated reconciles.
func TestRunRefusesACaptureWithoutFingerprints(t *testing.T) {
	root := captureRoot(t)
	check := reportJSON(t, []complexityqa.Declaration{known(), unknown()}, fixtureFiles())
	writeCapture(t, root, []string{baseHash, candidateHash}, check, realisticExplain, "3", "0")
	args := []string{root, baseHash, candidateHash, corpusHash, baselineGo, baselinePlatform}
	if err := run(args, io.Discard); err != nil {
		t.Fatalf("run over a complete capture: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "group2.sha256")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	err := run(args, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "cannot read the input fingerprint") {
		t.Errorf("run = %v, want a mention of %q", err, "cannot read the input fingerprint")
	}
}
