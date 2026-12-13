// Package annotate discovers and validates the source annotations GoBigO owns,
// removes them from a source snapshot in memory, inserts generated ones, and
// refreshes one into the other.
//
// It is the reversible annotation engine: ownership discovery, stripping,
// serialization, placement, insertion, and the refresh lifecycle of
// specification section 4.4. Refresh composes the rest — it strips the existing
// owned units in memory, discovers syntax against the annotation-free snapshot,
// and inserts the replacement built from that snapshot's own nodes — so no
// annotation is ever matched to a target. Everything here is in memory: the write
// path is the separate package internal/writeback, and no complexity class is
// calculated here.
//
// # Ownership
//
// Ownership is syntactic and conservative. A comment is owned if and only if it
// is a "//" comment on a physical line of its own — with only indentation before
// it — whose text states one of the six version-1 line forms with a payload valid
// for that form, and, for a block line, only if it sits inside a valid block.
// Nothing else makes a comment owned: not its wording, its position, its
// proximity to other annotations, its complexity notation, or its resemblance to
// generated output. Marker-like text inside a string literal, a raw string
// literal, or an ordinary block comment is not a comment and is never owned.
//
// Every annotation-like comment is classified as owned, malformed, or near-miss,
// and reported with a physical location and an explanation. An ordinary
// developer comment is not an annotation finding at all. A near-miss is
// informational and is always preserved. A malformed region makes the whole file
// ineligible for modification, so a malformed file is never stripped partially.
//
// Ownership is evaluated against the comments the Go parser retained, and line
// contents are validated against the snapshot's own bytes. The parser's stored
// comment text is used only to say which comments exist and where they begin.
//
// # Stripping
//
// Stripping removes validated owned units and nothing else: each unit's complete
// physical lines, including their indentation and line terminators, plus the
// single empty separator line an "end:sep" marker declares and the bytes confirm.
// The result is built by one forward copy, so every byte outside a validated
// removal range is preserved exactly — line endings of every style, a byte order
// mark, Unicode text, tabs, developer comments, unowned blank lines, executable
// tokens, and the final-newline state. Source is never reformatted and never
// regenerated through an AST printer.
//
// The input snapshot's bytes are never mutated, the source file is never
// reopened, and nothing is written. A snapshot that is not eligible — because its
// syntax parse did not complete, because a comment position cannot be resolved,
// because it holds a malformed region, or because its removal plan would disturb
// a protected zone or change a comment association the parser established — is
// returned unchanged with an explicit skipped outcome, so a caller can tell an
// unchanged valid file apart from one it must not touch.
//
// Before any byte is removed, the plan's own bytes are built in memory and parsed
// as a candidate snapshot: the associations the parser establishes there — the
// comments retained, the groups they sit in, and the documentation attached to
// declarations — must equal the ones the original holds. Stripping may therefore
// remove owned annotations without ever attaching a detached comment or directive
// to a declaration, detaching an attached one, or altering a cgo preamble, a
// compiler directive's association, or developer documentation.
//
// # Independence
//
// Stripping requires only a successful syntax parse. It performs no type
// checking, no dependency resolution, no import or module resolution, no
// complexity classification, and no call resolution; it does not execute analyzed
// code and does not invoke external commands. A standalone file outside any
// module strips exactly as well as a file in a large project.
//
// # Determinism
//
// Snapshots are processed independently and reported in input order. Findings
// and removal ranges are produced by a single pass over the snapshot's physical
// lines, so repeated calls over the same input produce identical results and no
// result depends on map iteration order. The package keeps no state between
// calls.
package annotate

import (
	"fmt"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// reasonUnpaired reports a snapshot with no matching syntax discovery result.
const reasonUnpaired = "the snapshot has no matching syntax discovery result"

// reasonStale reports a paired discovery result that was not discovered from
// the snapshot's bytes, so its comments and positions describe other content.
const reasonStale = "the syntax discovery result was not discovered from this snapshot's bytes, so it is stale and was rejected"

// reasonPlan reports a removal plan that could not be validated, so no byte was
// removed rather than risk corrupting the snapshot.
const reasonPlan = "the removal plan could not be validated, so no byte was removed"

// Class is the classification of one annotation-like comment.
type Class int

const (
	// ClassOwned means the comment is a validated owned annotation unit, or one
	// of its lines, and is therefore eligible for removal.
	ClassOwned Class = iota + 1
	// ClassMalformed means the comment belongs to a malformed annotation
	// region. The whole file is then ineligible for modification and every byte
	// of it, the malformed region included, is preserved.
	ClassMalformed
	// ClassNearMiss means the comment is annotation-like but states no valid
	// version-1 line form. It is reported informationally and always preserved.
	ClassNearMiss
)

// String names the classification for diagnostics and reports.
func (c Class) String() string {
	switch c {
	case ClassOwned:
		return "owned"
	case ClassMalformed:
		return "malformed"
	case ClassNearMiss:
		return "near-miss"
	default:
		return fmt.Sprintf("Class(%d)", int(c))
	}
}

// Finding is one classified annotation-like comment.
type Finding struct {
	// Class is the classification.
	Class Class
	// Form is the version-1 line form the comment states, or 0 when it states
	// none.
	Form Form
	// Position is the physical location of the comment's "//".
	Position syntax.Position
	// Message explains the classification.
	Message string
}

// Ownership is the annotation-ownership result for one snapshot.
type Ownership struct {
	// Path is the absolute physical path of the snapshot.
	Path string
	// Eligible reports whether the snapshot may be modified: its syntax parse
	// completed, every comment position resolved, it holds no malformed
	// annotation region, and no removal plan would disturb a protected
	// build-constraint header or directive association or change a comment
	// association the parser established.
	Eligible bool
	// Reason explains an ineligible snapshot, and is empty when it is eligible.
	Reason string
	// Findings holds every classified annotation-like comment in source order.
	// An ordinary developer comment produces no finding.
	Findings []Finding
}

// Outcome is the disposition of one snapshot under stripping.
type Outcome int

const (
	// OutcomeStripped means validated owned annotation units were removed and
	// the result holds the annotation-free snapshot.
	OutcomeStripped Outcome = iota + 1
	// OutcomeUnchanged means the snapshot was eligible and held no owned unit,
	// so the result equals the snapshot's bytes.
	OutcomeUnchanged
	// OutcomeSkipped means the snapshot was not eligible for modification, so
	// the result equals the snapshot's bytes and every byte is preserved.
	OutcomeSkipped
)

// String names the disposition for diagnostics and reports.
func (o Outcome) String() string {
	switch o {
	case OutcomeStripped:
		return "stripped"
	case OutcomeUnchanged:
		return "unchanged"
	case OutcomeSkipped:
		return "skipped"
	default:
		return fmt.Sprintf("Outcome(%d)", int(o))
	}
}

// Removal is one validated byte range stripping removes from a snapshot. Like
// syntax.Range it is half-open: Start is inclusive and End is exclusive, so a
// range denotes exactly data[Start:End].
type Removal struct {
	// Start is the inclusive start of the range.
	Start int
	// End is the exclusive end of the range.
	End int
}

// Valid reports whether the range denotes at least one byte inside a snapshot of
// the given length.
func (r Removal) Valid(length int) bool {
	return r.Start >= 0 && r.End > r.Start && r.End <= length
}

// Result is the outcome of stripping one snapshot.
type Result struct {
	// Ownership is the classification the removals were derived from. Outcome
	// is OutcomeSkipped exactly when Ownership.Eligible is false.
	Ownership Ownership
	// Outcome is the disposition of the snapshot.
	Outcome Outcome
	// Data is the annotation-free snapshot. It is always a freshly allocated
	// slice, so a caller may retain or modify it without affecting the input,
	// and it equals the snapshot's bytes whenever nothing was removed.
	Data []byte
	// Removals holds the validated byte ranges that were removed, in source
	// order: ordered, non-overlapping, and inside the snapshot.
	Removals []Removal
}

// Discover classifies the annotation-like comments of each snapshot.
//
// Snapshots and discovery results are paired by index, as syntax.Discover
// produces them. A snapshot whose paired result names a different path, was not
// discovered from its bytes, or that has no paired result, is reported
// ineligible rather than classified against another source's comments.
//
// Discover reads nothing, writes nothing, and never mutates a snapshot.
func Discover(snapshots []source.Snapshot, files []syntax.File) []Ownership {
	out := make([]Ownership, 0, len(snapshots))
	for i, snapshot := range snapshots {
		ownership := Ownership{Path: snapshot.Path}
		file, reason := paired(files, i, snapshot)
		if reason != "" {
			ownership.Reason = reason
			out = append(out, ownership)
			continue
		}
		findings, _, reason := analyze(snapshot.Data, file)
		ownership.Findings = findings
		ownership.Reason = reason
		ownership.Eligible = reason == ""
		out = append(out, ownership)
	}
	return out
}

// Strip removes every validated owned annotation unit from each snapshot and
// returns the annotation-free bytes.
//
// Snapshots and discovery results are paired by index, as syntax.Discover
// produces them, under the same rule Discover applies. A snapshot that is not
// eligible is returned unchanged with an explicit skipped outcome, so a caller
// can distinguish an unchanged valid file from one it must not touch.
//
// Strip reads nothing, writes nothing, never mutates a snapshot, and never
// reopens or regenerates source.
func Strip(snapshots []source.Snapshot, files []syntax.File) []Result {
	out := make([]Result, 0, len(snapshots))
	for i, snapshot := range snapshots {
		file, reason := paired(files, i, snapshot)
		out = append(out, strip(snapshot, file, reason))
	}
	return out
}

// strip removes the owned units of one snapshot. reason is the refusal of the
// paired discovery result, empty when the result belongs to the snapshot.
func strip(snapshot source.Snapshot, file syntax.File, reason string) Result {
	if reason != "" {
		return Result{
			Ownership: Ownership{Path: snapshot.Path, Reason: reason},
			Outcome:   OutcomeSkipped,
			Data:      snapshotCopy(snapshot.Data),
		}
	}

	findings, units, reason := analyze(snapshot.Data, file)
	result := Result{Ownership: Ownership{
		Path:     snapshot.Path,
		Eligible: reason == "",
		Reason:   reason,
		Findings: findings,
	}}
	if reason != "" {
		result.Outcome = OutcomeSkipped
		result.Data = snapshotCopy(snapshot.Data)
		return result
	}

	removals := removalsFor(units)

	data, applied := applyRemovals(snapshot.Data, removals)
	if !applied {
		result.Ownership.Reason = reasonPlan
		result.Outcome = OutcomeSkipped
		result.Data = snapshotCopy(snapshot.Data)
		return result
	}

	result.Data = data
	result.Removals = removals
	if len(removals) > 0 {
		result.Outcome = OutcomeStripped
		return result
	}
	result.Outcome = OutcomeUnchanged
	return result
}

// snapshotCopy returns a fresh copy of a snapshot's bytes, so a result never
// aliases the input a caller may still hold.
func snapshotCopy(data []byte) []byte { return append([]byte(nil), data...) }

// paired returns the discovery result belonging to a snapshot, and the reason
// the snapshot is refused when no usable result does.
//
// Results are paired with snapshots by index, as syntax.Discover produces them.
// Two facts must hold before a result may be interpreted against a snapshot:
// it must name the snapshot's path, and it must have been discovered from the
// snapshot's exact bytes. A result naming a different path belongs to another
// file, and a result whose digest does not match was discovered from different
// content — interpreting either against these bytes could only produce wrong
// findings or removals, so both are refused with an actionable reason.
func paired(files []syntax.File, i int, snapshot source.Snapshot) (syntax.File, string) {
	if i >= len(files) || files[i].Path != snapshot.Path {
		return syntax.File{}, reasonUnpaired
	}
	if !files[i].MatchesSnapshot(snapshot) {
		return syntax.File{}, reasonStale
	}
	return files[i], ""
}

// removalsFor converts validated owned units into the removal ranges stripping
// applies, in source order. The conversion is shared so stripping and candidate
// validation apply one analysis's units identically.
func removalsFor(units []unit) []Removal {
	removals := make([]Removal, 0, len(units))
	for _, u := range units {
		removals = append(removals, Removal{Start: u.start, End: u.end})
	}
	return removals
}

// applyRemovals returns data with every range omitted, preserving all other
// bytes exactly. It reports false and changes nothing when a range is invalid:
// an out-of-order, overlapping, empty, or out-of-bounds range would corrupt the
// result, so an unvalidated plan is never applied.
//
// One forward copy is used rather than repeated replacement, which both keeps
// the operation linear and makes it structurally impossible to alter a byte
// outside a validated range.
func applyRemovals(data []byte, removals []Removal) ([]byte, bool) {
	length := len(data)
	cursor := 0
	out := make([]byte, 0, length)
	for _, r := range removals {
		// A range must be inside the snapshot, non-empty, and begin at or after
		// the end of the range before it, which enforces ordering and rules out
		// overlap in one comparison.
		if !r.Valid(length) || r.Start < cursor {
			return nil, false
		}
		out = append(out, data[cursor:r.Start]...)
		cursor = r.End
	}
	return append(out, data[cursor:]...), true
}
