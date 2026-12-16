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
		base:    base,
		seen:    make(map[string]bool),
		pending: make([]pendingTarget, 0, len(args)),
	}

	// First pass: classify explicit (non-pattern) targets. Explicit file
	// targets are added immediately so that explicitly selected generated
	// files take precedence over their exclusion from automatic discovery.
	for i, arg := range args {
		s.order = i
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
		s.order = p.order
		s.expand(p)
	}

	sort.Strings(s.res.Files)
	sort.SliceStable(s.res.Diagnostics, func(i, j int) bool {
		return s.res.Diagnostics[i].order < s.res.Diagnostics[j].order
	})
	return s.res, nil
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

// selection carries the mutable state of one Select call.
type selection struct {
	// base is the resolution base exactly as the caller specified it.
	base    string
	res     Result
	seen    map[string]bool
	pending []pendingTarget
	// order is the position in the argument list of the target currently
	// being processed, used to tag its diagnostics.
	order int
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

// add records a selected file, deduplicating by absolute physical path.
func (s *selection) add(path string) {
	if s.seen[path] {
		return
	}
	s.seen[path] = true
	s.res.Files = append(s.res.Files, path)
}

// diagnose records one per-target diagnostic, tagged with the position of the
// target it concerns so the reported order can be restored.
func (s *selection) diagnose(target, path, message string) {
	s.res.Diagnostics = append(s.res.Diagnostics,
		Diagnostic{Target: target, Path: path, Message: message, order: s.order})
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
