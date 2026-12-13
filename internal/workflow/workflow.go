// Package workflow runs one annotation or strip operation over the files target
// selection produced: selection, read-only loading, syntax discovery, in-memory
// planning, and either a dry-run preview or an atomic publication, with one
// result per file.
//
// It composes the components and adds no rule of its own. Complexity information
// arrives through the request provider Annotate is given, and Strip needs no
// analysis at all (specification section 4.10). Nothing here parses a message,
// decides an outcome from text, or reaches into a component's internals: every
// classification comes from a typed result field.
//
// # Scope
//
// A run touches exactly the files targets.Select returned. Each file is loaded,
// planned, and published independently, so a failure on one never blocks or rolls
// back another (specification sections 4.9 and 5.7), and later files are reported
// even after earlier ones failed.
//
// # The publication gate
//
// Both operations pass their final bytes through one gate. A plan that changes no
// byte is neither diffed nor written, which is specification section 4.4 step 6;
// only an accepted, byte-changing plan reaches preview.Unified or
// writeback.Replace, so an intermediate stripped snapshot is never previewed or
// published and an unchanged file is never touched. A dry run stops at the diff:
// it calls no writeback and creates no file of any kind.
//
// # Failures and skips
//
// A deliberate safety skip is not a failure. A snapshot that is not eligible for
// modification — a malformed annotation region, a protected zone — is reported with
// its reason and the run stays clean (sections 4.5 and 4.8). A load failure, an
// incomplete parse, a failed provider, a planning or validation refusal on a file
// the rules would have allowed, and a failed publication set FileResult.Err and
// make Report.Failed true. FileResult.Reason explains a file that was left alone
// for either cause.
package workflow

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/paths"
	"github.com/hirebrianm/gobigo/internal/preview"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
	"github.com/hirebrianm/gobigo/internal/targets"
	"github.com/hirebrianm/gobigo/internal/writeback"
)

// provider supplies the annotation requests for one file's annotation-free
// snapshot. It is the caller's complexity analysis, which this package does not
// perform.
type provider func(clean syntax.File) ([]annotate.Request, error)

// Annotate runs the refresh lifecycle of specification section 4.4 over the
// selected files: existing annotations are removed in memory, requests supplies
// the replacement for the annotation-free snapshot, and the result is either
// previewed or published.
//
// In a dry run each changed file carries the unified diff of its planned bytes and
// nothing is written. In a real run only a changed file is published, through the
// same gate and the same conflict detection strip uses.
//
// A nil requests is an invalid invocation and returns an error before anything is
// selected or read: a caller that wants annotation-free source supplies a provider
// that returns an empty request set, which is a different request. An error
// returned for a valid invocation reports an unusable base or an empty target
// list; every other failure is per-file and appears in the Report.
func Annotate(base string, args []string, dryRun bool, requests provider) (Report, error) {
	if requests == nil {
		return Report{}, errors.New("gobigo: no annotation request provider was supplied; a caller that wants " +
			"annotation-free source supplies a provider returning an empty request set")
	}
	return run(base, args, dryRun, opAnnotate, requests, nil)
}

// Strip runs the removal half of the lifecycle over the selected files: every
// validated owned annotation unit is removed in memory and the result is either
// previewed or published.
//
// Strip needs no complexity analysis, no type information, and no dependency
// resolution — only a complete parse of each file (specification section 4.10). It
// uses the same publication gate, the same conflict detection, and the same dry-run
// behavior as Annotate.
func Strip(base string, args []string, dryRun bool) (Report, error) {
	return run(base, args, dryRun, opStrip, nil, nil)
}

// operation distinguishes the two commands, which share selection, loading,
// planning, and the publication gate.
type operation int

const (
	// opAnnotate refreshes the annotations a file carries from a provider.
	opAnnotate operation = iota
	// opStrip removes the annotations a file carries.
	opStrip
)

// run selects the targets once and processes each selected path independently.
//
// interfere, when supplied, runs after a file is loaded and before it is planned.
// It is nil in production. It exists because the load-to-publish interval is the
// only place a concurrent edit can be placed deterministically, and it is the seam
// the tests use to inject one: nothing global is mutated and two runs never observe
// each other.
func run(base string, args []string, dryRun bool, op operation, requests provider,
	interfere func(path string) error) (Report, error) {
	selected, err := targets.Select(base, args)
	if err != nil {
		return Report{}, err
	}

	w := worker{
		op:        op,
		dryRun:    dryRun,
		requests:  requests,
		interfere: interfere,
		origin:    displayOrigin(base),
	}

	// Selection order is the report order, so a caller reads results the same way
	// every run and can correlate them with the diagnostics.
	report := Report{Diagnostics: selected.Diagnostics}
	for _, path := range selected.Files {
		report.Files = append(report.Files, w.process(path))
	}
	return report, nil
}

// worker carries one run's configuration.
type worker struct {
	op        operation
	dryRun    bool
	requests  provider
	interfere func(path string) error
	origin    string
}

// process carries one selected file from load to the publication gate. Every step
// is independent, and every failure is reported on this file alone.
func (w worker) process(path string) FileResult {
	res := FileResult{Path: displayPath(w.origin, path), Physical: path}

	// Loading one path at a time keeps a file that cannot be read from discarding
	// the results of the files that can.
	snapshots, err := source.Load([]string{path})
	if err != nil || len(snapshots) == 0 {
		res.Reason = "the file could not be loaded"
		if err == nil {
			err = fmt.Errorf("gobigo: %s: no snapshot was loaded", path)
		}
		res.Err = err
		return res
	}
	snapshot := snapshots[0]

	file := syntax.Discover([]source.Snapshot{snapshot})[0]
	res.Parse = file.Diagnostics
	if !file.Complete {
		// A file that does not parse completely cannot offer a trustworthy comment
		// map or positions, so both operations refuse it and report the parser's own
		// diagnostics (specification sections 4.10 and 5.4).
		res.Reason = "the file does not parse completely, so no change was planned"
		res.Err = fmt.Errorf("gobigo: %s: %s", path, parseMessage(file.Diagnostics))
		return res
	}

	if w.interfere != nil {
		if err := w.interfere(path); err != nil {
			res.Reason = "the file could not be prepared"
			res.Err = err
			return res
		}
	}

	if w.op == opStrip {
		return w.strip(snapshot, file, res)
	}
	return w.annotate(snapshot, file, res)
}

// strip removes the owned annotation units and passes the result to the gate.
func (w worker) strip(snapshot source.Snapshot, file syntax.File, res FileResult) FileResult {
	result := annotate.Strip([]source.Snapshot{snapshot}, []syntax.File{file})[0]
	res.Findings = result.Ownership.Findings
	if !result.Ownership.Eligible {
		// Ineligible ownership is a deliberate skip: a malformed region or a
		// protected zone preserves every byte, and the run stays clean.
		res.Reason = result.Ownership.Reason
		return res
	}
	// Ownership was eligible, so a skipped plan is a failure rather than a safety
	// skip: the removal plan could not be applied to a file the rules would have
	// allowed, and the snapshot came back untouched.
	if result.Outcome == annotate.OutcomeSkipped {
		res.Reason = result.Ownership.Reason
		res.Err = fmt.Errorf("gobigo: %s: %s", result.Ownership.Path, result.Ownership.Reason)
		return res
	}
	return w.publish(snapshot, result.Data, res)
}

// annotate refreshes the annotations a file carries and passes the result to the
// gate.
func (w worker) annotate(snapshot source.Snapshot, file syntax.File, res FileResult) FileResult {
	result, err := annotate.Refresh(snapshot, file, w.requests)
	if err != nil {
		res.Reason = "the refresh could not be completed"
		res.Err = err
		return res
	}

	res.Findings = result.Ownership.Findings
	res.Skips = placementSkips(result.Plan.Skips)

	if !result.Ownership.Eligible {
		res.Reason = result.Ownership.Reason
		return res
	}
	// Ownership was eligible, so a further refusal is a planning or validation
	// failure rather than a safety skip: these requests could not be applied to a
	// file the placement rules would have allowed. A provider that fails is refused
	// here too, and is never read as an empty annotation set.
	if result.Outcome == annotate.OutcomeSkipped || result.Insert == annotate.OutcomeRefused {
		res.Reason = result.Reason
		res.Err = fmt.Errorf("gobigo: %s: %s", result.Path, result.Reason)
		return res
	}
	// An unchanged refresh still carries the reason that explains it, such as a
	// request set no placement rule could satisfy.
	res.Reason = result.Reason
	return w.publish(snapshot, result.Data, res)
}

// publish is the one gate every accepted plan passes through. Nothing reaches the
// diff or the write path unless the final bytes differ from the loaded ones.
func (w worker) publish(snapshot source.Snapshot, final []byte, res FileResult) FileResult {
	if bytes.Equal(snapshot.Data, final) {
		return res
	}

	if w.dryRun {
		// A dry run reports what would change and stops. No file is created, so no
		// temporary file, no stripped source, and no modification of any kind.
		res.LineShift = lineCount(final) - lineCount(snapshot.Data)
		res.Changed = true
		res.Diff = preview.Unified(res.Path, snapshot.Data, final)
		return res
	}

	result, err := writeback.Replace(snapshot, final)
	if err != nil {
		// Nothing was published, so the report claims no change and no shift: only
		// Err carries the refusal, keeping writeback's path context and its sentinel
		// so a conflict is matched with errors.Is rather than by reading a message.
		res.Reason = "the planned change was not published"
		res.Err = err
		return res
	}
	// The shift is reported only once the bytes are actually on disk, because a
	// refused publication leaves the file as it was.
	res.LineShift = lineCount(final) - lineCount(snapshot.Data)
	res.Changed = result.Changed
	res.HardLinked = result.HardLinked
	return res
}

// Skip is one annotation request the placement rules could not satisfy. A skip is
// not a failure: the placements that were resolved still apply, and the run stays
// clean (specification section 4.4).
type Skip struct {
	// Line is the physical line of the requested target in the snapshot the plan
	// was built from, or 0 when the request carried no usable target.
	Line int
	// Reason explains why the request was skipped.
	Reason string
}

// placementSkips converts the planner's skips, which name syntax nodes, into the
// positions a report can carry without retaining a syntax tree.
func placementSkips(skips []annotate.Skip) []Skip {
	if len(skips) == 0 {
		return nil
	}
	out := make([]Skip, 0, len(skips))
	for _, skip := range skips {
		line := 0
		if skip.Target != nil && skip.Target.Range.Start.Valid() {
			line = skip.Target.Range.Start.Line
		}
		out = append(out, Skip{Line: line, Reason: skip.Reason})
	}
	return out
}

// parseMessage renders the parser's diagnostics into one actionable line.
func parseMessage(diagnostics []syntax.Diagnostic) string {
	messages := make([]string, 0, len(diagnostics))
	for _, d := range diagnostics {
		messages = append(messages, d.Message)
	}
	return strings.Join(messages, "; ")
}

// lineCount counts the lines in data: every newline-terminated line, plus a
// trailing fragment that has no terminator.
func lineCount(data []byte) int {
	count := bytes.Count(data, []byte("\n"))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		count++
	}
	return count
}

// displayOrigin returns the directory display paths are relative to: the physical
// location the base denotes. Selection has already established the base, so a
// failure here cannot reach a file, and the base as spelled is used instead.
func displayOrigin(base string) string {
	physical, err := paths.Base(base)
	if err != nil {
		return base
	}
	return physical
}

// displayPath returns the path a preview header and a message should name: the
// file's path relative to the origin with slash separators when it lies beneath
// it, and its absolute physical path otherwise. The result is deterministic and
// never depends on the working directory.
func displayPath(origin, path string) string {
	relative, err := filepath.Rel(origin, path)
	if err == nil && !escapesBase(relative) {
		return filepath.ToSlash(relative)
	}
	return filepath.ToSlash(path)
}

// escapesBase reports whether a relative path climbs out of the directory it was
// made relative to.
func escapesBase(relative string) bool {
	return relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
