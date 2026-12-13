package workflow

import (
	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/targets"
)

// Report is the outcome of one run over a set of selected files.
type Report struct {
	// Files holds one result per selected file, in selection order: the sorted,
	// deduplicated paths targets.Select produced. A file that failed still has a
	// result, and a failure never removes the results of later files.
	Files []FileResult
	// Diagnostics holds the per-target problems and skips selection reported, in
	// the order selection produced them. A diagnostic at targets.LevelNotice is
	// informational and does not fail the run.
	Diagnostics []targets.Diagnostic
}

// Failed reports whether the run had any failure: a selection diagnostic that is
// not a notice, or a per-file failure.
//
// Deliberate safety skips are not failures. A file left alone because its snapshot
// is ineligible, because it holds no owned annotation, or because a placement rule
// declined a request leaves the run clean; the reason is reported for the user.
func (r Report) Failed() bool {
	for _, diagnostic := range r.Diagnostics {
		if diagnostic.Level != targets.LevelNotice {
			return true
		}
	}
	for _, file := range r.Files {
		if file.Err != nil {
			return true
		}
	}
	return false
}

// FileResult is the outcome for one selected file. It retains no syntax tree and
// no whole-file content: the positions and reasons a user-facing message needs
// are copied out, and the loaded bytes are gone once the run moves on. A preview
// is the exception, and only a preview — Diff holds excerpts of the change a dry
// run planned, not the file itself.
type FileResult struct {
	// Path is the display path: the file relative to the run's base with slash
	// separators when it lies beneath it, and its absolute physical path
	// otherwise. Preview headers and messages name the file this way.
	Path string
	// Physical is the absolute physical path the file was loaded from and, on a
	// real run, published over.
	Physical string
	// Changed reports whether the file would change in a dry run and did change
	// in a real run. It is false for a file the run left alone, whether for safety,
	// because nothing differed, or because publication was refused.
	Changed bool
	// Diff is the unified diff of the planned change, set only for a changed file
	// in a dry run. A real run publishes bytes instead of diffing them, and a file
	// that did not change has no diff at all.
	Diff []byte
	// HardLinked reports that the old target — the file as it was before this run
	// published over it — had more than one name at the check before the rename,
	// so those other names still hold the previous contents rather than the
	// published bytes (specification section 4.9). A rename replaces a single
	// directory entry. It is false in a dry run, where nothing is published.
	HardLinked bool
	// Reason explains why the file was left alone, whether the cause was a
	// deliberate safety skip or a failure, and is empty when the file was
	// processed normally and changed nothing for lack of a plan.
	Reason string
	// Findings are the classified annotation-like comments in source order:
	// owned units, malformed regions, and near-misses. A near-miss is reported
	// informationally and is never removed.
	Findings []annotate.Finding
	// Parse holds the parser's diagnostics for the loaded bytes. They are reported
	// on every file, and a file that did not parse completely also fails.
	Parse []syntax.Diagnostic
	// Skips are the annotation requests the placement rules could not satisfy, in
	// request order, each with the position of its target and the reason. A skip
	// declines one request; it does not by itself skip the file, and the requests
	// that were placed still apply. The positions name lines of the clean,
	// annotation-free tree the plan was built from, not of the bytes on disk when
	// the run started.
	Skips []Skip
	// LineShift is the change in the file's line count between the loaded bytes
	// and the final bytes: positive when lines are added, negative when they are
	// removed. It is reported only for a file that changed or would change, so a
	// file the run left alone carries zero. It is the information a message needs
	// to state that source positions shift (specification section 5.6), and it is
	// a net figure: a zero shift does not show that individual lines stayed put,
	// because lines added above and removed below cancel. It says nothing about
	// where within the file lines moved.
	LineShift int
	// Err is the per-file failure: a file that could not be loaded, a file that
	// does not parse completely, a provider that failed, a planning or validation
	// refusal, or a publication that was refused or failed. A conflict is matched
	// with errors.Is against writeback.ErrConflict. It is nil when the file was
	// processed without failure, including a deliberate skip.
	Err error
}
