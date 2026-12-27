// Package targets resolves GoBigO source targets into a deterministic,
// deduplicated set of absolute paths to eligible Go source files.
//
// Selection is source-oriented and uses only the standard library: it never
// invokes the Go command, resolves dependencies, or accesses the network.
// A standalone Go file outside any module or Git repository is a valid
// target. Selection is read-only; the only file content it examines is a
// generated-source declaration check.
//
// Target forms:
//
//   - a single .go file, relative or absolute;
//   - a directory, which selects the eligible .go files directly within it;
//   - a recursive pattern, "..." or "dir/...", which selects eligible files
//     throughout the permitted directory tree;
//   - any mix of the above, including overlapping targets.
//
// A target is one of exactly these forms. An empty target, or one carrying an
// ellipsis anywhere other than the supported pattern position, is rejected
// with an actionable diagnostic and selects nothing. Pattern recognition runs
// on the target as written, so an embedded or repeated ellipsis cannot be
// concealed by path normalization and then read as authorization to select
// additional files.
//
// Results are deterministic: Files holds absolute physical paths sorted
// lexicographically with duplicates removed, and Diagnostics are reported in
// target order, then directory order. A target that fails produces a
// diagnostic and does not prevent other targets from contributing files;
// diagnostics are never silently discarded. Each diagnostic carries a Level: a
// notice reports what selection did by policy rather than what failed — a symbolic
// link it refused to follow, or an explicitly selected generated file, which is
// selected and reported, not skipped.
//
// On a file system that accepts more than one spelling for the same directory
// entry — case or Unicode-normalization variants, as macOS does — every
// selected component carries the stored spelling of the entry it denotes, so
// one entry is selected once however the target spelled it. The mapping asks
// the file system, never the platform: the exact directory-entry spelling takes
// precedence, and an alternate spelling is remapped only on file-system
// identity evidence. Distinct entries stay distinct and separately selectable,
// and no file is deduplicated by inode.
//
// Where the file system cannot settle a spelling, selection refuses rather than
// guesses: a spelling matching several entries at once, and a directory that
// was read and holds no such spelling without proving which entry it denotes,
// are reported and select nothing, while their exact names stay selectable. A
// directory that cannot be read at all keeps the validated spelling, so
// ordinary paths beneath it select normally. But two spellings of one directory,
// at any depth, or of one file under one parent, would split it in two —
// repeating findings and hiding siblings from the guards that group them — so
// selecting both is refused too. A refusal is reported as a failure and the
// path stays out of the selection.
//
// Path policy (the paths package states it in full): every selected path is a
// physical path, and a path that reaches its final component through a
// symbolic link is reported and skipped rather than silently canonicalized.
// Parent traversal is validated before normalization, so cleaning cannot
// conceal a symbolic link or a missing component behind "..". Recursive
// discovery never descends into a symlinked directory, so a directory target
// cannot be used to bypass the policy. Conventional operating-system path
// aliases such as macOS /var and /tmp are accepted; only links below the base
// are reported.
//
// Discovery policy (automatic discovery only):
//
//   - hidden ("."-prefixed) and underscore-prefixed directories, vendor
//     directories, and testdata directories are excluded;
//   - hidden and underscore-prefixed .go filenames are excluded; they remain
//     valid explicit file targets;
//   - files carrying the official generated-source declaration, as recognised
//     by Go's own ast.IsGenerated, are excluded, unless the file is
//     explicitly selected, which takes precedence and is reported; a file
//     whose generated-source declaration cannot be checked — because it
//     cannot be read — is reported and not selected, rather than silently
//     classified;
//   - recursive discovery stops at nested module boundaries: a subdirectory
//     containing go.mod is not descended into. Explicitly selecting the
//     nested module directory, or anchoring a pattern inside it, remains
//     valid;
//   - recursive selection is never anchored at the filesystem root: root-
//     equivalent anchor spellings are rejected on the resolved anchor, before
//     discovery begins;
//   - symbolic links are reported and skipped, never followed, for both
//     explicit file targets and entries encountered during discovery.
//
// Test files and files excluded by build constraints are included: this is
// source-oriented selection, not build-oriented selection. It does not
// reproduce the active build file set of `go list`. Read-only package
// analysis applies its own build filtering after target selection.
package targets

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/hirebrianm/gobigo/internal/paths"
)

// patternSuffix is the only trailing form that denotes a recursive pattern.
const patternSuffix = "/..."

// ellipsis is the token that makes a target a pattern. Any other occurrence
// is malformed rather than a pattern.
const ellipsis = "..."

// Level classifies a diagnostic by what it means for a run that acts on the
// selection.
type Level int

const (
	// LevelFailure means the target could not be honoured: it is empty,
	// missing, malformed, unreadable, not selectable, or it selected nothing.
	LevelFailure Level = iota
	// LevelNotice means selection behaved as designed and the diagnostic only
	// informs the user — an explicitly selected generated file, or a symbolic
	// link selection refused to follow.
	LevelNotice
)

// String names the level for diagnostics and reports.
func (l Level) String() string {
	switch l {
	case LevelFailure:
		return "failure"
	case LevelNotice:
		return "notice"
	default:
		return fmt.Sprintf("Level(%d)", int(l))
	}
}

// Diagnostic records one per-target problem or skip. Diagnostics are
// reports, not errors: the remaining targets still contribute files, and
// the caller is expected to surface every diagnostic to the user.
type Diagnostic struct {
	// Target is the target exactly as the user specified it.
	Target string
	// Path is the resolved absolute path the diagnostic concerns, when known.
	Path string
	// Message describes the problem and, where applicable, how to proceed.
	Message string
	// Level says whether the diagnostic is a failure or an informational
	// notice. A notice does not make a run fail.
	Level Level

	// order is the position of the target in the argument list. Diagnostics
	// are collected in two passes — explicit files before directory and
	// pattern expansion — so the position is what restores the reported
	// target order.
	order int
}

// Result is the outcome of target selection.
type Result struct {
	// Files holds the selected files as absolute physical paths, sorted
	// lexicographically and deduplicated. It is the maximum permitted scope
	// for later modification. Read-only analysis may load related source
	// beyond this set; doing so never extends the modification scope.
	Files []string
	// Diagnostics holds per-target problems and skips in deterministic
	// order: target order, then directory order.
	Diagnostics []Diagnostic
}

// Select resolves targets, with relative paths resolved against base, into
// the deduplicated, sorted set of eligible Go source files they denote.
//
// Per-target problems — empty targets, nonexistent paths, malformed patterns,
// non-Go files, nonregular files, symbolic links, unreadable directories, and
// directories or patterns that yield no eligible files — become Diagnostics.
// The remaining targets still contribute files. An empty target list is a
// usage error and returns a non-nil error with an empty Result.
//
// Select never modifies the file system and never changes the process working
// directory.
func Select(base string, args []string) (Result, error) {
	// The base is established independently of the targets, so an unusable
	// base is reported once, up front, rather than as a per-target failure.
	// Targets are then resolved against the base as the caller spelled it:
	// only the resolver knows which spellings of a base are accepted.
	if _, err := paths.Base(base); err != nil {
		return Result{}, fmt.Errorf("gobigo: cannot resolve base directory: %w", err)
	}

	if len(args) == 0 {
		return Result{}, errors.New("gobigo: no targets specified")
	}

	s := &selection{
		base:          base,
		owner:         make(map[string]ownership),
		pending:       make([]pendingTarget, 0, len(args)),
		listings:      make(map[string]directoryListing),
		identityCache: make(map[string]identitySet),
		unconfirmed:   make(map[string]bool),
	}

	// First pass: classify explicit (non-pattern) targets. Explicit file
	// targets are added immediately so that explicitly selected generated
	// files take precedence over their exclusion from automatic discovery.
	for i, arg := range args {
		s.target, s.order = arg, i
		pending, kind, message := classify(arg)
		switch kind {
		case kindDirectory:
			pending.order = i
			s.pending = append(s.pending, pending)
		case kindFile:
			s.resolveFile(arg)
		case kindRejected:
			s.diagnose(arg, "", message)
		}
	}

	// Second pass: expand directories and recursive patterns. Discovery skips
	// generated, hidden, and underscore-prefixed files, so explicitly selected
	// files are preserved without conflict.
	for _, p := range s.pending {
		s.target, s.order = p.target, p.order
		s.expand(p)
	}

	// Spellings no listing could confirm are reconciled before the results are
	// ordered.
	s.refuseUnconfirmedSpellings()

	sort.Strings(s.res.Files)
	sort.SliceStable(s.res.Diagnostics, func(i, j int) bool {
		return s.res.Diagnostics[i].order < s.res.Diagnostics[j].order
	})
	return s.res, nil
}

// DisplayBase names the directory one run reports paths against: the resolution
// base in the physical spelling Select gives the paths beneath it, so a run
// reports relative paths however the base was spelled. A base spelled with an
// alternate case would otherwise climb out of itself.
//
// Where no listing settled one of the base's own components the validated
// spelling is kept rather than guessed, because a report still needs a base to
// be relative to where selection would drop the target. Such a base can be named
// differently by a path that denotes it, so For asks the file system's identity
// rather than the spelling alone.
type DisplayBase struct {
	dir       string
	confirmed bool
	// proved caches the identity of each directory examined at the base's own
	// depth, so a run renders many paths for the cost of one examination each.
	proved map[string]bool
}

// NewDisplayBase returns the display base for base, resolved with the same
// stored spellings Select gives the paths beneath it. It reads the base's own
// components, listing each at most once and never examining the files beneath
// it. Like Select it never modifies the file system and never changes the
// process working directory.
func NewDisplayBase(base string) (*DisplayBase, error) {
	physical, err := paths.Base(base)
	if err != nil {
		return nil, err
	}
	s := &selection{
		base:          base,
		listings:      make(map[string]directoryListing),
		identityCache: make(map[string]identitySet),
		unconfirmed:   make(map[string]bool),
	}
	stored, state := s.normalize(physical)
	return &DisplayBase{dir: stored, confirmed: state == nameStored}, nil
}

// Dir returns the directory a report renders paths against.
func (d *DisplayBase) Dir() string {
	return d.dir
}

// For returns path for a report to render against Dir, so that rendering stays
// lexical: a path the base does not already name lexically but that denotes it
// is rewritten to the base's spelling. Only an unconfirmed base can reach the
// identity check.
//
// The check covers the one directory the two share at the base's own depth, so a
// descendant named by another spelling comes back spelled like the base, a path
// that names the base comes back as the base — a report then states "." rather
// than repeating its name — and a directory that is not the base's, at that
// depth or a lesser one, stands. Nothing here chooses between spellings or
// changes what a path denotes: selection, the traversal and the write scope are
// settled before a path is rendered.
func (d *DisplayBase) For(path string) string {
	if d.confirmed {
		return path
	}
	separator := string(filepath.Separator)
	base := strings.Split(filepath.Clean(d.dir), separator)
	components := strings.Split(filepath.Clean(path), separator)
	if len(components) < len(base) || slices.Equal(components[:len(base)], base) {
		// The path is above the base, or the base already names it.
		return path
	}
	prefix := strings.Join(components[:len(base)], separator)
	proved, examined := d.proved[prefix]
	if !examined {
		proved = sameDirectory(d.dir, prefix)
		if d.proved == nil {
			d.proved = make(map[string]bool, 1)
		}
		d.proved[prefix] = proved
	}
	if !proved {
		return path
	}
	// The components below the base are already clean, so only the base's own
	// prefix is replaced. They are joined as split, because the leading element
	// of an absolute path is empty and a join would drop the separator with it.
	return strings.Join(append(slices.Clone(base), components[len(base):]...), separator)
}

// sameDirectory reports whether two paths denote one directory, by the file
// system's own identity and never by spelling.
func sameDirectory(a, b string) bool {
	if a == b {
		return true
	}
	first, err := os.Lstat(a)
	if err != nil {
		return false
	}
	second, err := os.Lstat(b)
	if err != nil {
		return false
	}
	return first.IsDir() && second.IsDir() && os.SameFile(first, second)
}

// kind is the classification of one target argument.
type kind int

const (
	// kindFile is an explicit .go file target.
	kindFile kind = iota
	// kindDirectory is a directory or recursive-pattern target, awaiting
	// expansion.
	kindDirectory
	// kindRejected is a target that denotes nothing and selects nothing.
	kindRejected
)

// pendingTarget is a directory or recursive-pattern target awaiting
// expansion. recursive distinguishes a recursive pattern, which selects
// throughout the tree, from a directory target, which selects only the
// directory's own files.
type pendingTarget struct {
	target    string
	dir       string
	recursive bool
	// order is the target's position in the argument list, preserved so
	// diagnostics can be reported in the order the targets were given.
	order int
}

// ownership records the target that selected a path, as the caller wrote it,
// and its position in the argument list.
type ownership struct {
	target string
	order  int
}

// selection carries the mutable state of one Select call.
type selection struct {
	// base is the resolution base exactly as the caller specified it.
	base string
	res  Result
	// owner records, per selected path, the target that selected it. Its
	// presence is the deduplication record: a path is selected at most once.
	owner map[string]ownership
	// target and order are the target as the caller wrote it that is being
	// processed and its position in the argument list. Both tag the diagnostics
	// of the target being resolved and the paths it selects.
	target  string
	order   int
	pending []pendingTarget
	// listings caches one directory reading per selection, keyed by the
	// directory whose entries were read. A failed reading is cached too, so a
	// path whose ancestor cannot be listed keeps its validated spelling without
	// repeating the read.
	listings map[string]directoryListing
	// identityCache holds the stat information of one directory's entries,
	// gathered at most once and only for a directory that has an alternate
	// spelling to settle.
	identityCache map[string]identitySet
	// unconfirmed records the path components no directory listing confirmed,
	// because the directory holding them could not be read.
	unconfirmed map[string]bool
}

// directoryListing is one cached reading of a directory, and whether it
// succeeded.
type directoryListing struct {
	entries []fs.DirEntry
	ok      bool
}

// classify determines what a target argument denotes, returning the pending
// directory or pattern, the kind, and — for a rejected target — the
// actionable diagnostic.
//
// Pattern recognition runs on the argument as written, before normalization,
// so an embedded or repeated ellipsis cannot be concealed by path cleaning
// and then read as authorization to select files.
func classify(arg string) (pendingTarget, kind, string) {
	if strings.TrimSpace(arg) == "" {
		return pendingTarget{}, kindRejected,
			"empty target; specify a Go file, a directory, or a recursive pattern"
	}
	if !strings.Contains(arg, ellipsis) {
		return pendingTarget{target: arg, dir: arg}, kindFile, ""
	}
	anchor, ok := patternAnchor(arg)
	if !ok {
		return pendingTarget{}, kindRejected, fmt.Sprintf(
			"unsupported target pattern %q; a recursive pattern is %q or a directory followed by %q, and %s may appear only once, at the end",
			arg, ellipsis, patternSuffix, ellipsis)
	}
	return pendingTarget{target: arg, dir: anchor, recursive: true}, kindDirectory, ""
}

// patternAnchor returns the directory a recursive pattern is anchored at, and
// reports whether the target is a supported pattern at all.
//
// A supported pattern is the bare ellipsis, or a plain directory path
// followed by the pattern suffix. The anchor must be a plain path: an
// ellipsis anywhere in it, or an anchor that would denote the filesystem
// root, makes the target malformed rather than a pattern. The bare pattern is
// anchored at the base, which "." denotes.
func patternAnchor(arg string) (string, bool) {
	if arg == ellipsis {
		return ".", true
	}
	if !strings.HasSuffix(arg, patternSuffix) {
		return "", false
	}
	anchor := strings.TrimSuffix(arg, patternSuffix)
	// The bare suffix "/..." anchors at the filesystem root, and a root
	// expansion would select the entire tree. Reject it rather than expand it.
	if anchor == "" || strings.Contains(anchor, ellipsis) {
		return "", false
	}
	return anchor, true
}

// resolveFile classifies and adds one explicit file target.
func (s *selection) resolveFile(arg string) {
	physical, err := paths.Resolve(s.base, arg)
	if err != nil {
		s.diagnosePath(arg, err)
		return
	}
	// The traversal has validated every component and the symbolic-link policy
	// is settled; the stored spellings are established here, before the path
	// becomes a selection key.
	physical, state := s.normalize(physical)
	if s.refuseSpelling(arg, physical, state) {
		return
	}

	info, err := os.Lstat(physical)
	if err != nil {
		s.diagnose(arg, physical, fmt.Sprintf("target does not exist: %v", err))
		return
	}
	switch {
	case info.Mode().IsDir():
		// A directory is expanded in the second pass, after every explicit
		// file target has been classified. Its position is carried so its
		// diagnostics are still reported in target order.
		s.pending = append(s.pending, pendingTarget{target: arg, dir: physical, order: s.order})
	case !info.Mode().IsRegular():
		s.diagnose(arg, physical, "target is not a regular file; only regular files can be selected")
	case filepath.Ext(physical) != ".go":
		s.diagnose(arg, physical, "target is not a Go source file; only .go files can be selected")
	default:
		generated, err := isGenerated(physical)
		if err != nil {
			s.diagnose(arg, physical, fmt.Sprintf("cannot check whether the file is generated: %v", err))
			return
		}
		if generated {
			s.diagnoseNotice(arg, physical,
				"generated file explicitly selected; generated files are otherwise excluded from automatic discovery")
		}
		s.add(physical)
	}
}

// expand resolves one directory or recursive-pattern target. A target that
// yields no eligible files is reported explicitly.
func (s *selection) expand(p pendingTarget) {
	anchor, err := paths.Resolve(s.base, p.dir)
	if err != nil {
		s.diagnosePath(p.target, err)
		return
	}

	// Recursive discovery never anchors at the filesystem root, however the
	// anchor was spelled: "/...", "//...", "/./...", and relative paths that
	// resolve to the root are all rejected here, on the resolved anchor and
	// before any scanning begins.
	if p.recursive && anchor == string(filepath.Separator) {
		s.diagnose(p.target, anchor, "recursive selection is not permitted at the filesystem root")
		return
	}
	// The anchor's stored spelling is established before discovery, so every
	// path scan builds from it carries the file system's own names.
	anchor, state := s.normalize(anchor)
	if s.refuseSpelling(p.target, anchor, state) {
		return
	}

	info, err := os.Lstat(anchor)
	if err != nil {
		s.diagnose(p.target, anchor, fmt.Sprintf("target does not exist: %v", err))
		return
	}
	if !info.Mode().IsDir() {
		s.diagnose(p.target, anchor, "pattern anchor is not a directory")
		return
	}

	found := s.scan(anchor, p.target, p.recursive)
	if found == 0 {
		if p.recursive {
			s.diagnose(p.target, anchor, "recursive pattern matched no eligible Go source files")
		} else {
			s.diagnose(p.target, anchor, "directory contains no eligible Go source files")
		}
	}
}

// scan selects the eligible .go files at dir, applying the automatic-discovery
// exclusions. When recursive is true the whole tree beneath dir is scanned;
// otherwise only dir's own files are, and subdirectories are not entered.
//
// It returns the number of eligible files found, including files already
// selected by another target.
func (s *selection) scan(dir, target string, recursive bool) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.diagnose(target, dir, fmt.Sprintf("cannot read directory: %v", err))
		return 0
	}
	found := 0
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		switch {
		case e.Type()&os.ModeSymlink != 0:
			// Never descend into a symlinked directory, whether the entry is
			// a file or a directory: doing so would let a directory target
			// bypass the symbolic-link policy.
			s.diagnoseNotice(target, path, "symbolic link skipped; GoBigO does not follow symbolic links")
		case e.IsDir():
			if !recursive || isExcludedDir(e.Name()) {
				continue
			}
			if hasGoMod(path) {
				// Nested module boundary: recursive discovery does not
				// descend into another module. A pattern anchored inside the
				// module is scanned directly, not descended into, so explicit
				// selection of it stays valid.
				continue
			}
			found += s.scan(path, target, true)
		case !eligible(e):
			// Not eligible source under the discovery policy.
		default:
			generated, err := isGenerated(path)
			if err != nil {
				s.diagnose(target, path, fmt.Sprintf("cannot check whether the file is generated: %v; skipped", err))
				continue
			}
			if generated {
				continue
			}
			found++
			s.add(path)
		}
	}
	return found
}

// eligible reports whether a discovery entry is a regular .go file that
// automatic discovery may select.
func eligible(e fs.DirEntry) bool {
	return e.Type().IsRegular() && filepath.Ext(e.Name()) == ".go" && !isExcludedName(e.Name())
}

// add records a selected file, deduplicating by absolute physical path, and
// keeps the target that selected it so a later refusal can be reported against
// the argument that asked for it.
func (s *selection) add(path string) {
	if _, ok := s.owner[path]; ok {
		return
	}
	s.owner[path] = ownership{target: s.target, order: s.order}
	s.res.Files = append(s.res.Files, path)
}

// nameState is what the file system proved about one path component. The values
// run from settled to refused, so a path carries the state of its least settled
// component.
type nameState int

const (
	// nameStored is the exact directory-entry spelling, or an alternate
	// spelling the listing proved to denote one of its entries.
	nameStored nameState = iota
	// nameUnconfirmed had no listing at all, because the directory holding it
	// could not be read, so the validated spelling is kept and recorded for
	// later reconciliation.
	nameUnconfirmed
	// nameUnsettled: the directory was read, holds no entry with this spelling,
	// and the entries cannot prove which one it denotes.
	nameUnsettled
	// nameAmbiguous matched several entries at once, so the file system cannot
	// say which entry the spelling denotes.
	nameAmbiguous
)

// normalize maps every component of a resolved absolute path to the stored
// spelling of the directory entry it denotes, so spellings the file system
// accepts for one entry converge on one deterministic path. It reports the
// state of the least settled component, so a component below an unreadable
// parent cannot pass as confirmed while its parent's spelling is still in
// question. Remapping asks the file system through its own directory entries and
// stat identity, never the platform, and the exact spelling always takes
// precedence; a component whose directory could not be read keeps the validated
// spelling and is recorded, and one the listing cannot place is refused by the
// caller. Discovery builds paths from directory entries already, so only
// explicitly resolved targets and directory anchors need this.
func (s *selection) normalize(path string) (string, nameState) {
	dir := filepath.Dir(path)
	if dir == path {
		// A root: the separator names no entry, so it carries no alternate
		// spelling.
		return path, nameStored
	}
	base := filepath.Base(path)
	parent, state := s.normalize(dir)
	stored, own := s.storedName(parent, base)
	spelling := base
	if own == nameStored {
		spelling = stored
	}
	spelling = filepath.Join(parent, spelling)
	if own == nameUnconfirmed {
		s.unconfirmed[spelling] = true
	}
	if own > state {
		state = own
	}
	return spelling, state
}

// storedName returns the stored spelling of the directory entry that name
// denotes inside dir, and what the listing proved about it. The exact spelling
// wins without any further file-system access. An alternate spelling is proved
// only by identity: the component's own stat information must match exactly one
// listed entry, so a case-sensitive file system with distinct entries never
// conflates them. A directory that could not be read settles nothing and the
// validated spelling is kept for the caller to reconcile later; a directory that
// was read and holds no such spelling proves nothing either, so the spelling is
// refused rather than passed on as though it had been confirmed.
func (s *selection) storedName(dir, name string) (string, nameState) {
	entries, ok := s.listing(dir)
	if !ok {
		return "", nameUnconfirmed
	}
	// os.ReadDir returns the entries sorted by name, so the exact spelling is
	// found by bisection instead of a scan of the whole listing.
	if i := sort.Search(len(entries), func(i int) bool { return entries[i].Name() >= name }); i < len(entries) &&
		entries[i].Name() == name {
		return name, nameStored
	}
	given, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		// The listing holds no such spelling and the file system will not stat
		// one either: the caller reports the target as it stands.
		return "", nameUnconfirmed
	}
	infos, complete := s.identities(dir)
	var stored string
	matches := 0
	for _, info := range infos {
		if !os.SameFile(given, info) {
			continue
		}
		matches++
		if matches > 1 {
			// Hard-linked siblings share one object: the file system cannot
			// say which entry was meant.
			return "", nameAmbiguous
		}
		stored = info.Name()
	}
	if !complete || matches != 1 {
		// No entry is proved, whether the scan missed one or none matched: the
		// caller refuses rather than pass the spelling on unconfirmed.
		return "", nameUnsettled
	}
	return stored, nameStored
}

// identitySet is the stat information of one directory's entries, and whether
// every entry could be examined.
type identitySet struct {
	infos    []fs.FileInfo
	complete bool
}

// identities returns the stat information of every entry of dir, gathered at
// most once per selection. The bool result reports whether every entry could be
// examined: a gap in the evidence is not proof.
func (s *selection) identities(dir string) ([]fs.FileInfo, bool) {
	if set, ok := s.identityCache[dir]; ok {
		return set.infos, set.complete
	}
	entries, ok := s.listing(dir)
	if !ok {
		return nil, false
	}
	set := identitySet{infos: make([]fs.FileInfo, 0, len(entries)), complete: true}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			set.complete = false
			break
		}
		set.infos = append(set.infos, info)
	}
	s.identityCache[dir] = set
	return set.infos, set.complete
}

// refuseUnconfirmedSpellings drops the selected paths that conflict with another
// spelling of the same entry, when no listing confirmed either.
//
// Such an entry is still reachable and the entries below it still carry their
// stored names; what cannot be checked is the entry's own name. Two spellings of
// one directory split it in two — findings repeat, and a file-mode guard looks
// for a shadowing sibling in a directory the selection never grouped, which can
// turn a withheld proof into a false pass — and two spellings of one file state
// its declarations twice. Identity is the only admissible evidence and is asked
// of the entries themselves, so distinct entries on a case-sensitive file system
// never conflict. Where one entry really does carry two spellings, every
// selected path under both is refused with a selection error, so nothing is
// written to a target whose entry cannot be named and no report claims a verdict
// for it. A spelling no selected path depends on splits nothing and is left
// alone.
func (s *selection) refuseUnconfirmedSpellings() {
	if len(s.unconfirmed) == 0 {
		// Every spelling the selection used came from a directory that could be
		// read, so there is nothing to reconcile.
		return
	}
	for _, group := range s.spellingGroups() {
		if len(group.paths) < 2 {
			// One spelling of one entry cannot conflict with itself.
			continue
		}
		// The spellings are named in a fixed order, so the diagnostic reads the
		// same however the targets were given.
		names := make([]string, len(group.paths))
		for i, path := range group.paths {
			names[i] = filepath.Base(path)
		}
		kind, effect := "directory", "split it into two"
		if !group.info.IsDir() {
			kind, effect = "file", "state it twice"
		}
		message := fmt.Sprintf(
			"cannot confirm the stored spelling of this %s: %s may name one %s, and selecting the spellings together "+
				"would %s; select it from one spelling, or under a directory that can be listed",
			kind, strings.Join(names, ", "), kind, effect)
		for _, file := range s.res.Files {
			own, ok := s.owner[file]
			if !ok || !s.beneathAny(file, group.paths) {
				continue
			}
			// The refusal is reported against the target that selected the file,
			// at that target's argument position, so interleaved failures keep
			// the order the targets were given in.
			s.diagnoseAt(own.target, own.order, file, message)
			delete(s.owner, file)
		}
	}
	kept := s.res.Files[:0]
	for _, file := range s.res.Files {
		if _, ok := s.owner[file]; ok {
			kept = append(kept, file)
		}
	}
	s.res.Files = kept
}

// spellingGroups groups the unconfirmed spellings the selection depends on by
// the file-system object they denote, in a fixed order. Candidates are collected
// by walking each selected path up through its ancestors, so every spelling the
// selection uses is visited once.
//
// A file collision is scoped to one parent: distinct parents hold distinct
// directory entries, so they cannot be one entry however the objects beneath
// them relate. Under one parent that cannot be listed, two spellings denoting a
// single object may be one entry reached twice, or hard-linked siblings that are
// genuinely two entries, and the evidence cannot tell them apart — so that
// conservative refusal stands, documented as a limitation rather than resolved by
// a guess. A directory conflict is scoped to no parent, because a split directory
// repeats the findings of everything beneath it.
func (s *selection) spellingGroups() []spellingGroup {
	seen := make(map[string]bool)
	var candidates []string
	for _, file := range s.res.Files {
		for path := file; !seen[path]; path = filepath.Dir(path) {
			seen[path] = true
			if s.unconfirmed[path] {
				candidates = append(candidates, path)
			}
		}
	}
	sort.Strings(candidates)
	var groups []spellingGroup
	for _, path := range candidates {
		info, err := os.Lstat(path)
		if err != nil {
			// An entry that cannot be examined confirms no identity, so it
			// conflicts with nothing.
			continue
		}
		parent := filepath.Dir(path)
		joined := false
		for i := range groups {
			if !info.IsDir() && groups[i].parent != parent {
				continue
			}
			if os.SameFile(info, groups[i].info) {
				groups[i].paths = append(groups[i].paths, path)
				joined = true
				break
			}
		}
		if !joined {
			groups = append(groups, spellingGroup{info: info, parent: parent, paths: []string{path}})
		}
	}
	return groups
}

// beneathAny reports whether path is one of the entries or sits beneath one of
// them, at any depth.
func (s *selection) beneathAny(path string, entries []string) bool {
	for _, entry := range entries {
		if path == entry || strings.HasPrefix(path, entry+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// spellingGroup is one file-system object among the candidate spellings, its
// parent directory, and the paths that proved it.
type spellingGroup struct {
	info   fs.FileInfo
	parent string
	paths  []string
}

// listing returns the entries of dir, reading the directory at most once per
// selection. The bool result reports whether the reading succeeded.
func (s *selection) listing(dir string) ([]fs.DirEntry, bool) {
	if listing, ok := s.listings[dir]; ok {
		return listing.entries, listing.ok
	}
	entries, err := os.ReadDir(dir)
	listing := directoryListing{ok: err == nil}
	if err == nil {
		listing.entries = entries
	}
	s.listings[dir] = listing
	return listing.entries, listing.ok
}

// diagnose records one per-target diagnostic, tagged with the position of the
// target it concerns so the reported order can be restored.
func (s *selection) diagnose(target, path, message string) {
	s.diagnoseAt(target, s.order, path, message)
}

// diagnoseAt records one diagnostic tagged with an explicit argument position,
// for a report produced after the target being processed has changed, such as a
// refusal of a path an earlier target selected.
func (s *selection) diagnoseAt(target string, order int, path, message string) {
	s.res.Diagnostics = append(s.res.Diagnostics,
		Diagnostic{Target: target, Path: path, Message: message, order: order})
}

// refuseSpelling reports whether the file system could not settle the spelling
// of one component of an already-resolved path, having reported and dropped it.
// The entries below an unreadable directory are not settled here; they are
// reconciled once every target is resolved. The two refusals below denote
// nothing the file system can name, so neither may be passed on: naming any one
// of several entries sharing one object would silently drop the rest, and
// passing an unplaceable spelling on would let a package-mode run read the
// directory's own listing, find no such file, and skip a target the user named
// as though it were not part of the package.
func (s *selection) refuseSpelling(target, path string, state nameState) bool {
	switch state {
	case nameAmbiguous:
		s.diagnose(target, path, "several entries in this directory are one file: the file system cannot say which one "+
			"this spelling names, so it is not selected; name the entry exactly as the directory lists it")
	case nameUnsettled:
		s.diagnose(target, path, "the directory was read and holds no entry with this spelling, and its entries cannot "+
			"prove which one this spelling names, so it is not selected; name the entry exactly as the directory lists it")
	default:
		return false
	}
	return true
}

// diagnoseNotice records an informational diagnostic: selection did what it was
// designed to do, and the user is told about it without the run failing.
func (s *selection) diagnoseNotice(target, path, message string) {
	s.res.Diagnostics = append(s.res.Diagnostics,
		Diagnostic{Target: target, Path: path, Message: message, Level: LevelNotice, order: s.order})
}

// diagnosePath records a path-resolution failure. Reaching a target through a
// symbolic link is the policy skip traversal already reports, so it is a notice
// however the target was spelled; every other resolution failure is a failure.
func (s *selection) diagnosePath(target string, err error) {
	if errors.Is(err, paths.ErrSymbolicLink) {
		s.diagnoseNotice(target, "", pathMessage(err))
		return
	}
	s.diagnose(target, "", pathMessage(err))
}

// pathMessage renders a path-resolution failure as an actionable diagnostic.
func pathMessage(err error) string {
	if errors.Is(err, paths.ErrSymbolicLink) {
		return fmt.Sprintf("%v; select the real file or directory instead", err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Sprintf("target does not exist: %v", err)
	}
	return err.Error()
}

// isExcludedDir reports whether a directory name is excluded from automatic
// recursive discovery.
func isExcludedDir(name string) bool {
	switch name {
	case "vendor", "testdata":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// isExcludedName reports whether a file name is excluded from automatic
// discovery.
func isExcludedName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// hasGoMod reports whether dir contains a go.mod file, marking it as a
// nested module boundary.
func hasGoMod(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, "go.mod"))
	return err == nil
}

// isGenerated reports whether path carries Go's official generated-source
// declaration, as recognised by go/ast.
//
// The file is parsed for its package clause only, with comments retained,
// which is all the declaration check needs. A parse error is not reported:
// the package clause is still recognised in files whose bodies are invalid,
// and selection must not depend on source being well-formed. A file that
// cannot be parsed at all is treated as not generated, which keeps it
// selectable rather than silently discarding it.
//
// A file that cannot be read is an unsuccessful check, not a classification:
// the error is returned so callers can report it, rather than the file being
// silently treated as not generated and selected.
func isGenerated(path string) (bool, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- reading selected source files is the purpose of this check.
	if err != nil {
		return false, err
	}
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, path, data, parser.PackageClauseOnly|parser.ParseComments)
	if f == nil {
		return false, nil
	}
	return ast.IsGenerated(f), nil
}
