package main

import (
	"path/filepath"
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/packageinput"
	"github.com/hirebrianm/gobigo/internal/report"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

const packageFlag = "--package"

const packageModel = "Bounds are inclusive per call or execution. Active non-test files are " +
	"type-checked together in each directory. Imports are not loaded."

const checkPackageNote = "Only selected declarations count toward a budget. Active non-test files are " +
	"type-checked together in each directory. Imports are not loaded."

// Extract the bare flag before command-specific validation. Keep the
// separator and all later arguments, including a literal --package.
func takePackageFlag(args []string) (rest []string, seen bool, problem string) {
	afterSeparator := false
	for _, arg := range args {
		switch {
		case afterSeparator:
			rest = append(rest, arg)
		case arg == "--":
			afterSeparator = true
			rest = append(rest, arg)
		case arg == packageFlag:
			if seen {
				return nil, true, "repeated " + packageFlag + " flag; name it at most once"
			}
			seen = true
		default:
			rest = append(rest, arg)
		}
	}
	return rest, seen, ""
}

// Context files supply type evidence without contributing declarations to the report.
type packageEvidence struct {
	display  string
	file     syntax.File
	snapshot source.Snapshot
	report   analysis.Report
	selected bool
}

// packageGroup is the set of selected paths that share one physical directory.
type packageGroup struct {
	dir   string
	paths []string
}

// groupByDirectory groups the selected paths by their physical parent directory,
// keeping both the directories and the paths in the order they were first seen.
// Two files of one directory need not be adjacent in the selection.
func groupByDirectory(files []string) []packageGroup {
	var groups []packageGroup
	slots := map[string]int{}
	for _, path := range files {
		dir := filepath.Dir(path)
		slot, ok := slots[dir]
		if !ok {
			slot = len(groups)
			slots[dir] = slot
			groups = append(groups, packageGroup{dir: dir})
		}
		groups[slot].paths = append(groups[slot].paths, path)
	}
	return groups
}

// Load one directory at a time and report failures without falling
// back to isolated analysis or losing findings from other directories.
func (r *runner) runPackage(files []string, emit func(packageEvidence)) {
	active := 0
	for _, group := range groupByDirectory(files) {
		loaded, err := packageinput.Load(group.dir)
		if err != nil {
			r.failDirectory(group.dir, err)
			continue
		}
		// Snapshots and files share one index, so a path resolves to the pair the
		// exclusions and the report both belong to.
		at := map[string]int{}
		for index, file := range loaded.Files {
			at[file.Path] = index
		}
		selected := make(map[int]bool, len(group.paths))
		for _, path := range group.paths {
			index, ok := at[path]
			if !ok {
				r.inactive(path)
				continue
			}
			selected[index] = true
		}
		if len(selected) == 0 {
			// Context alone cannot satisfy a target.
			continue
		}
		// The loader supplied the whole active set of the directory, so the
		// analysis may settle what that completeness establishes.
		reports, err := analysis.AnalyzeDirectory(loaded)
		if err != nil {
			r.failDirectory(group.dir, err)
			continue
		}
		active += len(selected)
		// The group header is prose on the report stream, so a JSON run emits none;
		// the file list it states travels in the JSON report instead.
		if !r.jsonMode {
			r.write(r.stdout, r.groupHeader(group.dir, loaded.Files))
		}
		for index, file := range loaded.Files {
			emit(packageEvidence{
				display:  r.display(file.Path),
				file:     file,
				snapshot: loaded.Snapshots[index],
				report:   reports[index],
				selected: selected[index],
			})
		}
	}
	if active == 0 && !r.failed {
		r.fail("gobigo: --package: no selected file is an active non-test Go source file")
	}
}

// List all inputs, including files that only supplied context.
func (r *runner) groupHeader(dir string, files []syntax.File) string {
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, r.display(file.Path))
	}
	header := report.WrapUnder("", "Package files in "+r.display(dir)+":") + "\n"
	return header + block("  ", "", paths)
}

func (r *runner) inactive(path string) {
	r.write(r.stderr, "gobigo: note: "+report.Escape(r.display(path))+
		": skipped (outside the active non-test source set)\n")
}

// Loader errors may include paths and source text.
func (r *runner) failDirectory(dir string, err error) {
	r.fail("gobigo: " + r.display(dir) + ": " +
		report.Escape(strings.TrimPrefix(err.Error(), "gobigo: ")))
}
