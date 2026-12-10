// Package paths resolves GoBigO file-system targets to physical paths under
// one documented symbolic-link policy.
//
// # Physical-path policy
//
// Every path GoBigO reasons about is a physical path: an absolute path whose
// components are all real directories and whose final component is a real
// file. Symbolic links are resolved away, never followed implicitly, and the
// policy is identical for target selection and for source loading, so the two
// can never disagree about what a path denotes.
//
// Resolving to a physical path is a validation and deduplication step, not an
// authorization step. Resolution never widens the set of files a command may
// select, and it never turns a symbolic link the user named into a target the
// user did not name: a path that reaches its file through a symbolic link is
// reported and skipped rather than silently canonicalized. A symlinked
// directory encountered during recursive discovery is likewise skipped, so a
// directory target cannot be used to bypass the policy.
//
// # Scope of the policy
//
// The policy applies to the resolution base and to every component at or
// below it. Components above the base are resolved and accepted.
//
// That distinction is what makes conventional operating-system path aliases
// work. On macOS, /var, /tmp, and /etc are symlinks into /private, so a path
// written under one of them resolves differently than it was written. Refusing
// an aliased ancestor would make the tool unusable on such systems, and a
// temporary directory is often reached through one. Accepting an aliased
// ancestor is therefore correct; accepting an aliased component at or below the
// base is what would silently redirect a write.
//
// # Traversal validation
//
// A target is walked component by component, as written, from a base that has
// already been established, and the current directory is tracked as the walk
// proceeds. Nothing is cleaned first, so no component is discarded before it
// has been examined: a symbolic link is reported, a component that is not a
// directory cannot be descended into, and a missing component is reported by
// the file system.
//
// Tracking the real current directory is what makes a target mean here what it
// means to the file system. "../link/../main.go" steps over the directory link
// actually names rather than over the base, so a link it steps over is
// reported instead of being cleaned away, and a traversal through a real
// sibling directory is accepted. A ".." that steps over the base itself is
// allowed, because components above the base are accepted. Leaving the base
// does not suspend the policy: the components a target descends into after
// leaving it are examined too, so a link met on the way is reported rather
// than followed.
//
// # Limitations
//
// The policy is static. It describes the file system as it appears at
// resolution time and is not a defense against a path being replaced between
// resolution and use. Source modification, introduced by a later milestone,
// will need to close that gap by re-validating before any write and by
// holding resolved paths rather than re-resolving them.
package paths

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrSymbolicLink reports a path that reaches its file through a symbolic
// link. GoBigO does not follow symbolic links, so such a path is reported
// rather than selected.
var ErrSymbolicLink = errors.New("path traverses a symbolic link")

// baseDir is a resolution base in the two forms the resolver needs: the
// spelling the caller used, and the physical location it denotes.
type baseDir struct {
	spelling string
	physical string
}

// Base establishes dir as a resolution base and returns its physical path.
//
// The base is established independently of any target resolved against it. It
// must be a real directory: a base that is itself a symbolic link is reported,
// because a link there redirects everything beneath it. Conventional aliases
// above the base — a macOS /var or /tmp path, for instance — are absorbed, so
// one directory is usable however it is spelled.
//
// Base reports file-system errors unchanged, so callers can distinguish a base
// that does not exist from one that cannot be used.
func Base(dir string) (string, error) {
	b, err := baseDirOf(dir)
	if err != nil {
		return "", err
	}
	return b.physical, nil
}

// Resolve resolves path against base and returns its absolute physical path.
// It reports ErrSymbolicLink when the path reaches its file through a symbolic
// link at or below base.
//
// The base is established first and independently of the target, so a target
// can never lend the resolution its own trust. An absolute target beneath the
// base is walked from the base's physical location, which absorbs the
// conventional aliases the base may be spelled with; an absolute target
// elsewhere is walked from the root, exactly as written.
//
// The target is then walked component by component, as written, before any
// normalization can discard a component. Every ".." steps over the directory
// it actually names, so normalization cannot conceal a symbolic link or a
// missing component, and a target is never silently redirected to a different
// file. A component that is not a directory cannot be descended into, which is
// why "main.go/" and "main.go/." are reported rather than taken to denote
// main.go.
//
// A relative path is resolved against the base, so it never denotes the base
// itself: resolving "project" against the base "project" denotes the "project"
// directory inside it. The path "." denotes the base.
//
// File-system errors — a path that does not exist, or one that cannot be
// examined — are returned unchanged, so callers can distinguish a missing
// target from a policy violation.
//
// Resolve never modifies the file system and never changes the process working
// directory.
func Resolve(base, path string) (string, error) {
	b, err := baseDirOf(base)
	if err != nil {
		return "", err
	}

	start := b.physical
	components := strings.Split(path, string(filepath.Separator))
	if filepath.IsAbs(path) {
		// A target beneath the base is walked from the base, so only the
		// components the target adds are examined. Anywhere else it is walked
		// from the root, exactly as written, and every component is examined.
		start = string(filepath.Separator)
		if rest, ok := belowBase(b, path); ok {
			start, components = b.physical, rest
		}
	}
	return walk(start, components)
}

// baseDirOf establishes dir as a resolution base, keeping both of its forms.
func baseDirOf(dir string) (baseDir, error) {
	separator := string(filepath.Separator)
	absolute := dir
	if !filepath.IsAbs(absolute) {
		// Preserve raw components: joining with filepath.Join could erase a
		// missing directory or change the meaning of traversal through a link.
		wd, err := os.Getwd()
		if err != nil {
			return baseDir{}, err
		}
		absolute = wd + separator + dir
	}
	// Inspect the final directory entry itself, not a spelling that forces
	// Lstat to follow it (such as "link/" or "link/."). Remove only redundant
	// trailing separators and dots, never a parent-traversal component.
	entry := strings.TrimRight(absolute, separator)
	for strings.HasSuffix(entry, separator+".") {
		entry = strings.TrimRight(strings.TrimSuffix(entry, separator+"."), separator)
	}
	if entry == "" {
		entry = separator
	}
	info, err := os.Lstat(entry)
	if err != nil {
		return baseDir{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return baseDir{}, symbolicLink(entry)
	}
	if !info.IsDir() {
		return baseDir{}, fmt.Errorf("%w: %s is not a directory", fs.ErrInvalid, entry)
	}
	physical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return baseDir{}, err
	}
	info, err = os.Lstat(physical)
	if err != nil {
		return baseDir{}, err
	}
	if !info.IsDir() {
		return baseDir{}, fmt.Errorf("%w: %s is not a directory", fs.ErrInvalid, physical)
	}
	return baseDir{spelling: absolute, physical: physical}, nil
}

// belowBase returns the components of an absolute target that lie beneath the
// base, and reports whether it lies beneath it at all. The base is recognised
// in either of its accepted spellings, so an aliased base and its physical
// form behave alike.
func belowBase(b baseDir, target string) ([]string, bool) {
	if rest, ok := beneath(b.spelling, target); ok {
		return rest, true
	}
	return beneath(b.physical, target)
}

// beneath returns the components of target that follow prefix, compared
// component by component as written. The empty and dot components that denote
// no directory are skipped on both sides, so a spelling that adds or omits one
// still matches.
func beneath(prefix, target string) ([]string, bool) {
	separator := string(filepath.Separator)
	want := strings.Split(prefix, separator)
	got := strings.Split(target, separator)
	i := 0
	for _, w := range want {
		if w == "" || w == "." {
			continue
		}
		for i < len(got) && (got[i] == "" || got[i] == ".") {
			i++
		}
		if i >= len(got) || got[i] != w {
			return nil, false
		}
		i++
	}
	return got[i:], true
}

// walk resolves the components of a raw path, starting at start, a real
// directory, and returns the physical path they denote.
//
// Each component is examined before the next one is reached, and the current
// directory is the directory the walk has actually arrived at, so repeated
// parent traversal and traversal above the base both behave as the file system
// does. File-system errors are returned unchanged.
func walk(start string, components []string) (string, error) {
	current := start
	directory := true
	for _, component := range components {
		if !directory {
			// Only a directory can be descended into, stepped out of, or
			// carried further by a dot or a trailing separator.
			return "", fmt.Errorf("%w: %s is not a directory", fs.ErrInvalid, current)
		}
		switch component {
		case "", ".":
			// A dot component denotes the current directory and an empty one
			// is a trailing separator. Neither changes the path, and both are
			// only meaningful for a directory.
		case "..":
			current = filepath.Dir(current)
		default:
			next := filepath.Join(current, component)
			info, err := os.Lstat(next)
			if err != nil {
				return "", err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return "", symbolicLink(next)
			}
			current, directory = next, info.IsDir()
		}
	}
	return current, nil
}

// symbolicLink reports the link at path and what it resolves to, so a
// diagnostic can be actionable without a separate lookup.
func symbolicLink(path string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrSymbolicLink, path)
	}
	return fmt.Errorf("%w: %s resolves to %s", ErrSymbolicLink, path, resolved)
}
