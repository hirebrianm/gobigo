// Package packageinput reads one directory of Go sources for type checking.
// It includes generated files as context. It never runs the Go command,
// follows imports or writes files.
package packageinput

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hirebrianm/gobigo/internal/paths"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Package is the loaded content of one directory. Snapshots and Files are
// aligned by index, and FileSet is the one file set they share. A successful
// load also retains the ordered AST file roots it returned, which Intact
// compares a caller's selection against.
type Package struct {
	Snapshots []source.Snapshot
	Files     []syntax.File
	FileSet   *token.FileSet

	// roots holds the parsed file root of every loaded file, in Files order.
	// It is unexported, so only Load can carry it.
	roots []*ast.File
}

// Intact reports whether files is exactly the ordered set Load returned: the
// same length and the same AST file root at every position. It compares the
// retained roots and nothing else — no source is read and nothing is hashed —
// so a caller cannot present a subset, a substitution or a fabricated
// selection as the whole active set. A Package from a failed load retains no
// roots and matches only an empty selection.
func (p Package) Intact(files []syntax.File) bool {
	if len(files) != len(p.roots) {
		return false
	}
	for i, file := range files {
		if fileRoot(file) != p.roots[i] {
			return false
		}
	}
	return true
}

// fileRoot returns the parsed file root a discovery result holds, or nil when
// it holds none, its first node is nil or its first node is not a file.
func fileRoot(file syntax.File) *ast.File {
	if len(file.Nodes) == 0 || file.Nodes[0] == nil {
		return nil
	}
	root, _ := file.Nodes[0].Node.(*ast.File)
	return root
}

// Load selects ordinary, non-test sources using the default build context.
// The caller supplies a canonical, absolute directory without symlinks.
// Inactive inputs can leave the group empty. A parse failure or conflicting
// package name in an active source fails the entire group.
func Load(dir string) (Package, error) { return load(dir, build.Default) }

func load(dir string, ctx build.Context) (Package, error) {
	if err := validateDir(dir); err != nil {
		return Package{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Package{}, fmt.Errorf("gobigo: cannot list %s: %w", dir, err)
	}
	eligible := make([]source.Snapshot, 0, len(entries))
	for _, entry := range entries {
		if !candidate(entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			return Package{}, fmt.Errorf("gobigo: %s: %w", path, paths.ErrSymbolicLink)
		case entry.IsDir():
			continue
		case !entry.Type().IsRegular():
			return Package{}, fmt.Errorf("gobigo: %s: not a regular file", path)
		}
		snapshot, keep, err := eligibleFile(path, ctx)
		if err != nil {
			return Package{}, err
		}
		if keep {
			eligible = append(eligible, snapshot)
		}
	}
	files, fset := syntax.DiscoverTogether(eligible)
	if err := checkGroup(files); err != nil {
		return Package{}, err
	}
	roots := make([]*ast.File, len(files))
	for i, file := range files {
		roots[i] = fileRoot(file)
	}
	return Package{Snapshots: eligible, Files: files, FileSet: fset, roots: roots}, nil
}

// MatchFile can reject a platform suffix without reading the source.
// For build tags, keep the exact bytes it inspected for later discovery.
func eligibleFile(path string, ctx build.Context) (source.Snapshot, bool, error) {
	var snapshot source.Snapshot
	read := false
	ctx.OpenFile = func(filename string) (io.ReadCloser, error) {
		if filename != path {
			return nil, fmt.Errorf("gobigo: %s: not the candidate %s", filename, path)
		}
		if !read {
			loaded, err := source.Load([]string{path})
			if err != nil {
				return nil, err
			}
			snapshot, read = loaded[0], true
		}
		return io.NopCloser(bytes.NewReader(snapshot.Data)), nil
	}
	match, err := ctx.MatchFile(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return source.Snapshot{}, false, fmt.Errorf("gobigo: cannot evaluate build constraints of %s: %w", path, err)
	}
	if !match {
		return source.Snapshot{}, false, nil
	}
	if !read {
		return source.Snapshot{}, false, fmt.Errorf("gobigo: %s: matched but was never read", path)
	}
	if !ctx.CgoEnabled && importsCgo(snapshot) {
		return source.Snapshot{}, false, nil
	}
	return snapshot, true, nil
}

// Check the import list without parsing an inactive cgo body.
func importsCgo(snapshot source.Snapshot) bool {
	parsed, _ := parser.ParseFile(token.NewFileSet(), snapshot.Path, snapshot.Data,
		parser.ImportsOnly|parser.SkipObjectResolution)
	if parsed == nil {
		return false
	}
	for _, spec := range parsed.Imports {
		if importPath, err := strconv.Unquote(spec.Path.Value); err == nil && importPath == "C" {
			return true
		}
	}
	return false
}

// validateDir reports whether dir can be listed as given: an absolute,
// canonical path that denotes a real directory and not a symbolic link.
func validateDir(dir string) error {
	switch {
	case !filepath.IsAbs(dir):
		return fmt.Errorf("gobigo: %s: not an absolute path", dir)
	case filepath.Clean(dir) != dir:
		return fmt.Errorf("gobigo: %s: not a canonical path", dir)
	}
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("gobigo: %s: directory does not exist", dir)
		}
		return fmt.Errorf("gobigo: cannot resolve %s: %w", dir, err)
	}
	if physical != dir {
		return fmt.Errorf("gobigo: %s resolves to %s: %w", dir, physical, paths.ErrSymbolicLink)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("gobigo: cannot stat %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("gobigo: %s: not a directory", dir)
	}
	return nil
}

func candidate(name string) bool {
	if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
		return false
	}
	return !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_")
}

// Diagnose active files in directory order before returning any results.
func checkGroup(files []syntax.File) error {
	var pkg string
	for i, file := range files {
		if !file.Complete {
			return fmt.Errorf("gobigo: %s: %s", file.Path, problem(file))
		}
		name := packageOf(file)
		if i == 0 {
			pkg = name
		} else if name != pkg {
			return fmt.Errorf("gobigo: %s declares package %s; %s declares package %s: one directory holds one package",
				file.Path, name, files[0].Path, pkg)
		}
	}
	return nil
}

// A complete discovery result starts with the file root.
func packageOf(file syntax.File) string {
	root := fileRoot(file)
	if root == nil || root.Name == nil {
		return ""
	}
	return root.Name.Name
}

// problem summarizes a file's first parse diagnostic, with the physical line
// and column where the parser located one.
func problem(file syntax.File) string {
	if len(file.Diagnostics) == 0 {
		return "does not parse"
	}
	diagnostic := file.Diagnostics[0]
	if diagnostic.Position.Valid() {
		return fmt.Sprintf("%d:%d: %s", diagnostic.Position.Line, diagnostic.Position.Column, diagnostic.Message)
	}
	return diagnostic.Message
}
