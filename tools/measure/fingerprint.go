package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The fingerprint helper states one corpus group's actual input sources as a
// single SHA-256, so a capture can say which bytes its runs read. Group 1's
// sources are the private archive of the pin's cmd/ and internal/ trees, walked
// recursively under the export root; groups 2 and 3 name absolute directories
// on this machine, which the baseline measures one directory deep and which
// cannot be relocated without altering what the report states. Every entry
// carries the logical target ID the baseline names and the file's path relative
// to its target root, each length framed, and the digest hashes one file at a
// time behind those frames, so the figure is the same wherever the sources sit,
// no machine path enters it and the corpus is never held in memory whole.
//
// The driver invokes the helper before the first run, around every run after
// it, and once more after the last, and the reconciler reads the digest the
// driver states for each group. A group whose sources cannot be read, that is
// missing, a symlink or otherwise not regular, or that holds no .go file at all
// is refused rather than fingerprinted as something it is not.

// fingerprintRun is the helper mode the driver invokes. It prints the group's
// digest to stdout alone; every diagnostic goes to stderr through the error.
func fingerprintRun(args []string, stdout io.Writer) error {
	group, root, targetsPath, err := parseFingerprintArgs(args)
	if err != nil {
		return err
	}
	digest, err := groupFingerprint(group, root, targetsPath)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(stdout, digest+"\n"); err != nil {
		return fmt.Errorf("cannot write the fingerprint: %w", err)
	}
	return nil
}

// parseFingerprintArgs reads the helper's flags. Group 1 states its targets as
// patterns under a root and must name one; groups 2 and 3 state absolute
// directories and take no root, so a root beside them is a driver fault, not a
// reading the helper guesses at.
func parseFingerprintArgs(args []string) (group, root, targetsPath string, err error) {
	set := flag.NewFlagSet("fingerprint", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	groupFlag := set.String("group", "", "")
	rootFlag := set.String("root", "", "")
	targetsFlag := set.String("targets", "", "")
	if err := set.Parse(args); err != nil {
		return "", "", "", err
	}
	group, root, targetsPath = *groupFlag, *rootFlag, *targetsFlag
	if set.NArg() != 0 {
		return "", "", "", fmt.Errorf("the fingerprint helper takes --group, --root and --targets, got %q", set.Arg(0))
	}
	if !slices.Contains(corpusGroups, group) {
		return "", "", "", fmt.Errorf("%q is not one of the corpus groups", group)
	}
	if group == "group1" && root == "" {
		return "", "", "", errors.New("group1 states its targets under a root, and no root was named")
	}
	if group != "group1" && root != "" {
		return "", "", "", errors.New("only group1 states its targets under a root")
	}
	if targetsPath == "" {
		return "", "", "", errors.New("no target list was named")
	}
	return group, root, targetsPath, nil
}

// groupFingerprint states one group's input sources as one SHA-256 digest over
// every framed entry of every target. The entries of all targets are sorted
// together, so the digest never depends on the order the target list states
// them in, and every entry carries its logical ID, so the digest never depends
// on the path the sources sit at. The walk collects names only and the digest
// hashes one file at a time, so the corpus is never held in memory whole.
func groupFingerprint(group, root, targetsPath string) (string, error) {
	targets, err := readTargetList(targetsPath)
	if err != nil {
		return "", err
	}
	var entries []fingerprintEntry
	for _, t := range targets {
		found, err := targetEntries(group, root, t)
		if err != nil {
			return "", err
		}
		if len(found) == 0 {
			return "", fmt.Errorf("%s: the target %q holds no .go file, so the group states nothing there",
				group, t.id)
		}
		entries = append(entries, found...)
	}
	slices.SortFunc(entries, compareEntries)
	sum := sha256.New()
	for _, entry := range entries {
		if err := hashEntry(sum, entry); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// fingerprintEntry is one input file: the logical target it belongs to, its
// path relative to the corpus root for group1 or to its own directory for the
// other groups, and its place on disk. Contents are never collected with the
// names: the digest hashes one file at a time after the walk.
type fingerprintEntry struct {
	id   string
	path string
	src  string
}

// compareEntries orders entries by target ID and then by path, so the stream a
// digest is taken over never depends on the order the walk or the file system
// happened to state them in.
func compareEntries(left, right fingerprintEntry) int {
	if compare := strings.Compare(left.id, right.id); compare != 0 {
		return compare
	}
	return strings.Compare(left.path, right.path)
}

// frame states one string with its length in front, so two entries can never be
// spelled as one stream: the length ends the header and the content is exactly
// as many bytes as the header states, whatever the bytes hold.
func frame(value string) []byte {
	return []byte(strconv.Itoa(len(value)) + ":" + value)
}

// hashEntry feeds one entry into the digest: the logical ID and the path, each
// framed with its byte length, then the file's own bytes behind their length.
func hashEntry(sum io.Writer, entry fingerprintEntry) error {
	// A SHA-256's Write never fails, so the framing writes need no error path.
	_, _ = sum.Write(frame(entry.id))
	_, _ = sum.Write(frame(entry.path))
	content, err := os.ReadFile(entry.src) // #nosec G304 -- the walk validated these paths, and the driver re-fingerprints around every run, so a change is refused rather than measured.
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", entry.src, err)
	}
	_, _ = sum.Write(frame(string(content)))
	return nil
}

// target is one line of the driver's target list: the logical ID the evidence
// names the target by, and the target itself, which group1 states as a package
// pattern under the corpus root and groups 2 and 3 as an absolute directory.
type target struct {
	id   string
	spec string
}

// readTargetList reads the driver's target list, one ID<TAB>target pair per
// line, and refuses a list that is empty, malformed or names one ID twice.
func readTargetList(path string) ([]target, error) {
	file, err := os.Open(path) // #nosec G304 G703 -- the driver states this path inside its private working directory.
	if err != nil {
		return nil, fmt.Errorf("cannot read the target list: %w", err)
	}
	defer func() { _ = file.Close() }()
	var targets []target
	seen := map[string]bool{}
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		id, spec, ok := strings.Cut(scanner.Text(), "\t")
		if !ok || id == "" || spec == "" {
			return nil, fmt.Errorf("%s line %d is not an ID and target pair", path, line)
		}
		if seen[id] {
			return nil, fmt.Errorf("%s line %d repeats the target ID %q", path, line, id)
		}
		seen[id] = true
		targets = append(targets, target{id: id, spec: spec})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("cannot read the target list: %w", err)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("%s names no target", path)
	}
	return targets, nil
}

// targetEntries states one target's .go files as name-only entries: group1's
// pattern resolves under the corpus root and the walk is recursive, generated,
// context-only, inactive and test files included, because the export is the
// analyzer's whole readable world; groups 2 and 3 name absolute directories
// the walk reads one directory deep, because the baseline measures them so and
// a subdirectory holds no file of the package the runs read. A top-level entry
// that is neither a regular file nor a directory is refused, because a symlink
// there would let the fingerprint state bytes the runs did not read.
func targetEntries(group, root string, t target) ([]fingerprintEntry, error) {
	recursive := group == "group1"
	relBase := t.spec
	var dir string
	if recursive {
		pattern, ok := strings.CutSuffix(t.spec, "/...")
		if !ok || pattern == "" {
			return nil, fmt.Errorf("%s: the target %q is not a package pattern of the cmd/... form", group, t.spec)
		}
		clean := filepath.Clean(pattern)
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("%s: the target %q escapes the corpus root", group, t.spec)
		}
		dir, relBase = filepath.Join(root, clean), root
	} else {
		if !filepath.IsAbs(t.spec) {
			return nil, fmt.Errorf("%s: the target %q is not an absolute directory", group, t.spec)
		}
		dir = filepath.Clean(t.spec)
	}
	// Group1's pattern is validated to stay under the root, and the root is the
	// driver's private corpus export, so the joined path cannot escape it.
	info, err := os.Lstat(dir) // #nosec G703 -- the path is validated: group1's under the private corpus root, the others absolute.
	if err != nil {
		return nil, fmt.Errorf("cannot read the %s target directory %s: %w", group, dir, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("the %s target directory %s is a symlink", group, dir)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("the %s target %s is not a directory", group, dir)
	}
	var entries []fingerprintEntry
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error { // #nosec G703 -- the walk stays under the validated target directory.
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && !recursive {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("the %s target holds %s, which is not a regular file", group, p)
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		rel, err := filepath.Rel(relBase, p)
		if err != nil {
			return fmt.Errorf("cannot place %s under %s: %w", p, relBase, err)
		}
		entries = append(entries, fingerprintEntry{id: t.id, path: filepath.ToSlash(rel), src: p})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// loadFingerprints reads and validates the input fingerprint the driver states
// for each group. A capture without a digest for a group, or with one that is
// not a SHA-256, says nothing about which sources its runs read, so the
// reconciliation is refused rather than stated over an unnamed input.
func loadFingerprints(capture string) ([]string, error) {
	digests := make([]string, 0, len(corpusGroups))
	for _, group := range corpusGroups {
		data, err := os.ReadFile(filepath.Join(capture, group+".sha256")) // #nosec G304 -- the capture tree is this tool's own input directory.
		if err != nil {
			return nil, fmt.Errorf("%s: cannot read the input fingerprint: %w", group, err)
		}
		text := strings.TrimSpace(string(data))
		if !isDigest(text) {
			return nil, fmt.Errorf("%s: %q is not a SHA-256 fingerprint", group, text)
		}
		digests = append(digests, text)
	}
	return digests, nil
}

// isDigest reports whether text is a lowercase SHA-256 hex digest: 64
// hexadecimal digits and nothing else.
func isDigest(text string) bool {
	return len(text) == 64 && isHex(text)
}
