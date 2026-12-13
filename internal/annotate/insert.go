package annotate

import (
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file inserts generated annotations into a source snapshot entirely in
// memory. It is the mutation half of the reversible annotation engine: Insert
// accepts a snapshot, its syntax discovery result, and caller-supplied requests,
// and returns the annotated bytes — or the original bytes with an explicit refusal
// when insertion is not safe.
//
// Insertion is a minimal, offset-based line-insertion operation built by one
// forward copy. It never reformats, never regenerates source through an AST
// printer, never mutates the input byte slice, never reopens or writes a file, and
// never normalizes line endings. Every original byte outside a generated insertion
// is preserved exactly: a byte order mark, LF, CRLF and mixed endings, tabs,
// spaces, Unicode text, developer comments, and the final-newline state.
//
// Before a successful transformation is returned, the actual annotated candidate
// is validated against the source-preservation mechanisms the stripping engine
// established: it must parse, hold an equivalent executable token stream, preserve
// every comment association the parser established, and strip back to the original
// bytes exactly. A candidate that fails any check is refused and the original bytes
// are returned.

// InsertOutcome is the disposition of one snapshot under annotation insertion.
type InsertOutcome int

const (
	// OutcomeInserted means generated annotations were inserted and the annotated
	// candidate passed validation, so the result holds the annotated bytes.
	OutcomeInserted InsertOutcome = iota + 1
	// OutcomeNoChange means the snapshot was eligible but no request produced a
	// safe placement — there were no requests, or every request was skipped — so
	// the result equals the snapshot's bytes.
	OutcomeNoChange
	// OutcomeRefused means the snapshot was not eligible for insertion, or the
	// annotated candidate failed validation, so the result equals the snapshot's
	// bytes and every byte is preserved.
	OutcomeRefused
)

// String names the disposition for diagnostics and reports.
func (o InsertOutcome) String() string {
	switch o {
	case OutcomeInserted:
		return "inserted"
	case OutcomeNoChange:
		return "unchanged"
	case OutcomeRefused:
		return "refused"
	default:
		return "InsertOutcome"
	}
}

// InsertResult is the outcome of inserting annotations into one snapshot.
type InsertResult struct {
	// Path is the absolute physical path of the snapshot.
	Path string
	// Outcome is the disposition of the snapshot.
	Outcome InsertOutcome
	// Reason explains an unchanged or refused snapshot, and is empty when
	// annotations were inserted.
	Reason string
	// Data is the annotated snapshot, or the original bytes when nothing was
	// inserted. It is always a freshly allocated slice, so a caller may retain or
	// modify it without affecting the input, and it equals the snapshot's bytes
	// whenever nothing was inserted.
	Data []byte
	// Plan is the resolved insertion plan: the placements that were applied and
	// the requests that were skipped with explanations.
	Plan Plan
}

// Insert inserts the requested annotations into one snapshot and returns the
// annotated bytes, or the original bytes with an explicit refusal.
//
// The snapshot and its discovery result must be paired: the result must name the
// snapshot's path and have been discovered from its exact bytes. A snapshot that is
// not eligible — because its parse did not complete, because it holds a malformed
// annotation region, or because it already holds owned annotations — is returned
// unchanged with a refused outcome rather than annotated or duplicated.
//
// The annotated candidate is validated before it is returned: it must parse, hold
// an executable token stream equivalent to the original, preserve every comment
// association the parser established, and strip back to the original bytes exactly.
// A candidate that fails validation is refused and the original bytes are returned.
//
// Insert reads nothing, writes nothing, never mutates the snapshot, and never
// reopens or regenerates source. Repeated insertion with identical clean inputs and
// requests produces identical output, and reapplying insertion to already annotated
// content is refused rather than accumulating annotations.
func Insert(snapshot source.Snapshot, file syntax.File, requests []Request) InsertResult {
	// The snapshot relationship is validated before any AST position is trusted.
	if file.Path != snapshot.Path {
		return refused(snapshot, reasonUnpaired, Plan{})
	}
	if !file.MatchesSnapshot(snapshot) {
		return refused(snapshot, reasonStale, Plan{})
	}
	data := snapshot.Data

	// Insertion requires an annotation-free snapshot, apart from preserved near-miss
	// comments. A malformed region keeps the whole-file refusal behavior, and existing
	// owned annotations are refused rather than duplicated: Refresh is the operation
	// that handles a snapshot which already carries annotations, so no competing
	// refresh mechanism runs here.
	_, units, reason := analyze(data, file)
	if reason != "" {
		return refused(snapshot, reason, Plan{})
	}
	if len(units) > 0 {
		return refused(snapshot, "the snapshot already holds owned annotations, so insertion is refused rather than duplicating them", Plan{})
	}

	plan, err := PlanAnnotations(data, file, requests)
	if err != nil {
		return refused(snapshot, err.Error(), Plan{})
	}
	if len(plan.Placements) == 0 {
		return InsertResult{
			Path:    snapshot.Path,
			Outcome: OutcomeNoChange,
			Reason:  noPlacementReason(plan),
			Data:    snapshotCopy(data),
			Plan:    plan,
		}
	}

	candidate, applied := applyInsertions(data, plan.Placements)
	if !applied {
		return refused(snapshot, reasonPlan, plan)
	}
	if vReason := validateCandidate(data, file, candidate, len(plan.Placements)); vReason != "" {
		return refused(snapshot, vReason, plan)
	}

	return InsertResult{
		Path:    snapshot.Path,
		Outcome: OutcomeInserted,
		Data:    candidate,
		Plan:    plan,
	}
}

// refused returns an unchanged result carrying the original bytes and a reason.
func refused(snapshot source.Snapshot, reason string, plan Plan) InsertResult {
	return InsertResult{
		Path:    snapshot.Path,
		Outcome: OutcomeRefused,
		Reason:  reason,
		Data:    snapshotCopy(snapshot.Data),
		Plan:    plan,
	}
}

// noPlacementReason explains an eligible snapshot into which nothing was inserted.
func noPlacementReason(plan Plan) string {
	if len(plan.Skips) > 0 {
		return "no request produced a safe placement; every request was skipped"
	}
	return "no annotation requests were supplied"
}

// applyInsertions returns data with every placement's generated lines inserted
// immediately before the physical line at its offset, preserving all other bytes
// exactly. The placements must be ordered by ascending offset with distinct offsets,
// as PlanAnnotations guarantees. It reports false and changes nothing when an offset
// is invalid: an out-of-order or out-of-bounds offset would corrupt the result, so an
// unvalidated plan is never applied.
//
// One forward copy is used rather than repeated replacement, which keeps the operation
// linear and makes it structurally impossible to alter a byte outside a generated
// insertion. The input slice is never mutated.
func applyInsertions(data []byte, placements []Placement) ([]byte, bool) {
	dominant := dominantEnding(data)
	length := len(data)
	cursor := 0
	out := make([]byte, 0, length+64)
	for _, p := range placements {
		// An offset must be inside the snapshot and at or after the end of the last
		// insertion, which enforces ordering and rules out overlap in one comparison.
		if p.Offset < cursor || p.Offset > length {
			return nil, false
		}
		out = append(out, data[cursor:p.Offset]...)
		out = append(out, p.bytes(data, dominant)...)
		cursor = p.Offset
	}
	return append(out, data[cursor:]...), true
}
