package annotate

import (
	"bytes"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file composes the annotation engine into the refresh lifecycle of
// specification section 4.4. Refresh is the operation `annotate` performs on a file
// that may already carry annotations: it strips what is there in memory, has the
// caller describe what the source *should* carry, and inserts the replacement.
//
// Refresh is the reason no annotation ever needs to be matched to a target. The
// existing annotations are removed as whole owned units and the replacement is built
// from a fresh syntax discovery of the annotation-free snapshot, so a stale annotation
// disappears, a duplicate collapses to one, and a deleted target simply produces no
// replacement — with no orphan detection, no proximity matching, and no target
// identity, none of which Go provides.
//
// The lifecycle is entirely in memory. No intermediate stripped source is written or
// returned as a result, no file is read or written, and nothing is reformatted.
//
// # All-or-nothing
//
// Every failure returns the original bytes untouched with an explicit refused
// outcome. The intermediate annotation-free snapshot never escapes as a successful
// refresh: a caller cannot mistake a half-applied transformation for a completed one.
// Malformed annotations, a refused strip, an incomplete parse on either side, a stale
// discovery result, a request provider that fails, and a candidate that fails
// validation are all refusals of the whole transformation.
//
// A placement skip is not a failure. A request the conservative placement rules cannot
// satisfy is reported in the result's plan alongside the placements that were applied,
// exactly as insertion reports it. A refusal after planning reports the plan's skips,
// so the skip diagnostics survive the refusal — but no refused refresh reports a
// placement it did not apply, because it applied none.

// reasonProvider reports a caller-supplied request provider that failed. The
// provider is the caller's complexity analysis, so its failure is reported as a
// refusal rather than treated as an empty annotation set.
const reasonProvider = "the annotation request provider failed, so the refresh was refused"

// reasonCleanParse reports an annotation-free snapshot that does not parse
// completely, so no annotation target can be trusted.
const reasonCleanParse = "the annotation-free snapshot does not parse completely, so the refresh was refused"

// reasonProviderMissing reports a refresh called without a request provider. Only an
// explicit empty request slice asks for annotation-free source; a missing callback
// asked for nothing, so it is refused rather than read as that request.
const reasonProviderMissing = "no annotation request provider was supplied, so the refresh was refused rather than treating the missing analysis as an empty annotation set"

// RefreshResult is the outcome of refreshing one snapshot.
type RefreshResult struct {
	// Path is the absolute physical path of the snapshot.
	Path string
	// Outcome is the disposition over the annotations the input already held:
	// OutcomeStripped when owned units were removed into the returned bytes,
	// OutcomeUnchanged when the input held none or none were placed, and
	// OutcomeSkipped on every refusal.
	//
	// It reports the removal half of the transformation only, so annotating clean
	// source leaves it OutcomeUnchanged while Insert reports OutcomeInserted.
	Outcome Outcome
	// Insert is the disposition of the replacement insertion: OutcomeInserted
	// when replacement annotations were inserted, OutcomeNoChange when none
	// were, and OutcomeRefused with the refusal reason.
	//
	// The two are read through Changed, the single predicate a caller needs for
	// specification section 4.4 step 6. Plan.Skips distinguishes an intentionally
	// empty annotation set from a set no placement rule satisfied.
	Insert InsertOutcome
	// Reason explains a skipped or unchanged refresh, and is empty when the
	// refresh changed the source.
	Reason string
	// Data is the refreshed bytes, or the original annotated bytes on every
	// refusal. It is always freshly allocated, so a caller may retain or modify
	// it without affecting the input, and it equals the original bytes whenever
	// the refresh changed nothing.
	Data []byte
	// Ownership is the classification the existing annotations were removed
	// under, with the findings that report them.
	Ownership Ownership
	// Plan is the resolved replacement insertion: the placements applied and the
	// requests skipped with explanations. It is empty when no insertion ran.
	//
	// A refusal after planning carries the plan's skips, so a skipped request keeps
	// its target and its explanation. The placements it resolved were never applied,
	// so a refused result reports none of them and Changed is false on every refusal.
	Plan Plan
}

// Changed reports whether the refresh produced bytes that differ from the input.
//
// It is the derived disposition specification section 4.4 step 6 turns into a write
// decision: an unchanged refresh means there is nothing to write.
func (r RefreshResult) Changed() bool {
	return r.Outcome == OutcomeStripped || r.Insert == OutcomeInserted
}

// Refresh replaces the annotations a snapshot carries with the ones requests
// supplies, entirely in memory, and reports whether the bytes changed.
//
// The lifecycle is specification section 4.4: the snapshot and its discovery result
// are validated, the existing annotations are discovered and removed through the
// same ownership analysis and stripping the strip command uses, syntax is
// discovered against the resulting annotation-free snapshot, and requests obtained
// for that snapshot are inserted and validated through the same planner and candidate
// validation the insert command uses. The final candidate is then compared against
// the original bytes.
//
// # Requests reference the clean snapshot
//
// The requests argument supplies annotation information for the annotation-free
// snapshot, and receives the syntax discovery result discovered from it. It is
// called only after that snapshot exists, so a request can only target a node of
// the clean tree — which is the only tree the refreshed bytes will contain. A node
// from another discovery result is rejected by the planner's membership guard, and a
// result whose bytes do not match is rejected by its stale guard, so neither an
// original-snapshot node nor a stale result can be placed.
//
// Returning an empty request slice with no error is an explicit request for
// annotation-free source. Returning an error is a failure: it refuses the whole
// refresh rather than being read as an empty set, because a failed analysis is not
// evidence that nothing should be annotated. A nil provider is a third case and is
// refused: it supplied no analysis at all, which is not the request the empty slice
// makes.
//
// # Formatting stability
//
// A refresh preserves the formatting guarantee across the whole transformation, not
// only across the insertion: whichever byte string the formatter already leaves
// alone — the incoming annotated file, or the annotation-free snapshot stripping
// produced — binds the candidate, and a candidate it would rewrite is refused.
//
// Either side can hold the guarantee, because stripping is part of the
// transformation. A file whose annotation sits between two statements whose trailing
// comments gofmt aligns into one run is gofmt-clean: the annotation is what keeps the
// two runs apart, so removing it joins them, and a replacement placed above the first
// statement leaves them adjacent for the formatter to re-align. The candidate is then
// not gofmt-stable even though the file the caller handed over was. The reverse also
// occurs: an annotation gofmt was already re-indenting leaves the incoming file
// unstable while the stripped snapshot is clean, and only that snapshot shows the
// candidate would be a regression.
//
// Such a refresh is refused with the original bytes preserved rather than
// reformatting the caller's file. The formatter stays an oracle and never a source of
// replacement bytes.
//
// # Outcomes
//
// Changed reports the single disposition a caller acts on: an unchanged refresh has
// nothing to write. The two outcome fields explain which half of the transformation
// moved — Outcome over the existing annotations, Insert over the replacement — and
// both are OutcomeUnchanged and OutcomeNoChange exactly when the returned bytes equal
// the input.
//
// Every safety failure returns OutcomeSkipped or OutcomeRefused with the original
// bytes preserved in full, so a caller never receives the intermediate stripped
// snapshot as a completed refresh. A set of requests none of which could be placed
// leaves the source untouched and is reported through the reason and the plan's
// skips, which is how an intentionally empty set is told apart from one that failed
// to place.
//
// Individual placement skips are not refusals: they are reported in Result.Plan and
// leave the other placements applied, matching insertion's behavior. A refusal after
// planning keeps the plan's skips, so a skipped request still reports its target and
// its explanation. A refused refresh never reports a placement as applied, because it
// applied none of them.
//
// Refresh reads nothing, writes nothing, never mutates a snapshot, and never reopens
// or regenerates source. Repeated refreshes with the same requests over unchanged
// source produce byte-identical output.
func Refresh(
	snapshot source.Snapshot,
	file syntax.File,
	requests func(clean syntax.File) ([]Request, error),
) (RefreshResult, error) {
	// Step 1 and 2: validate the snapshot against its discovery result, then
	// discover and validate the existing annotations. The strip helper performs
	// both, and returns the original bytes with a skipped outcome when the
	// snapshot is ineligible — a stale result, a malformed region, an incomplete
	// parse, or a removal plan that would disturb a protected zone.
	stripped := strip(snapshot, file, pairedReason(file, snapshot))
	if stripped.Outcome == OutcomeSkipped {
		return RefreshResult{
			Path:      snapshot.Path,
			Outcome:   OutcomeSkipped,
			Insert:    OutcomeRefused,
			Reason:    stripped.Ownership.Reason,
			Data:      snapshotCopy(snapshot.Data),
			Ownership: stripped.Ownership,
		}, nil
	}

	clean := source.Snapshot{Path: snapshot.Path, Data: stripped.Data}

	// Step 3 is complete: stripped.Data is the annotation-free snapshot, held in
	// memory and never written. Step 4: discover syntax against it, so the
	// requests describe the tree the refreshed bytes will hold.
	cleanFile := syntax.Discover([]source.Snapshot{clean})[0]
	if !cleanFile.Complete {
		return refusedRefresh(snapshot, stripped, Plan{}, reasonCleanParse), nil
	}

	// Step 5: obtain the desired annotations for the clean snapshot. A missing
	// provider refuses the whole refresh rather than being read as an empty set:
	// a caller that supplied no callback has asked for no analysis, which is not
	// the same as a caller whose analysis found nothing. A callable provider
	// returning an empty slice with no error is the explicit empty set.
	if requests == nil {
		return refusedRefresh(snapshot, stripped, Plan{}, reasonProviderMissing), nil
	}
	reqs, err := requests(cleanFile)
	if err != nil {
		return refusedRefresh(snapshot, stripped, Plan{}, reasonProvider+": "+err.Error()), nil
	}

	// Step 6: build and validate the replacement candidate through the same
	// planner, forward copy, and candidate validation insertion uses. A request
	// referencing a node that is not part of the clean tree is rejected here,
	// which is what makes the clean-snapshot requirement enforceable rather than
	// merely documented.
	plan, err := PlanAnnotations(clean.Data, cleanFile, reqs)
	if err != nil {
		return refusedRefresh(snapshot, stripped, Plan{}, err.Error()), nil
	}
	// The candidate is the clean snapshot itself when no placement was resolved.
	// That is already the correct replacement for an explicitly empty annotation
	// set, and for a set nothing could be placed into the original bytes are
	// returned instead below.
	candidate := stripped.Data
	if len(plan.Placements) > 0 {
		// Assign rather than declare: a short variable declaration here would shadow
		// candidate and silently discard the inserted bytes.
		var applied bool
		candidate, applied = applyInsertions(clean.Data, plan.Placements)
		if !applied {
			return refusedRefresh(snapshot, stripped, plan, reasonPlan), nil
		}
		// Every other check compares against the annotation-free snapshot, because
		// that is the source the replacement was built from. The FMT-1 guarantee is
		// checked against both byte strings that can establish it: the file the caller
		// handed over, and the stripped snapshot the formatter may already be keeping
		// stable. Whichever of the two is stable, an unstable candidate is a formatting
		// regression this refresh would have introduced.
		vReason := validateCandidateAgainst(clean.Data, cleanFile, candidate, len(plan.Placements), snapshot.Data, clean.Data)
		if vReason != "" {
			return refusedRefresh(snapshot, stripped, plan, vReason), nil
		}
	}

	// Requests were supplied but none could be placed safely. The skips carry the
	// reasons and the placements that were resolved stay resolved — an individual
	// skip never conceals the others — so the source changes only by those
	// placements. With no placement at all there is nothing to change, and the
	// original bytes are preserved rather than returning a file whose annotations
	// were stripped away and never replaced.
	if len(reqs) > 0 && len(plan.Placements) == 0 {
		return unchangedRefresh(snapshot, stripped, plan, noPlacementReason(plan)), nil
	}

	// Step 7: compare the candidate against the original annotated bytes. This is
	// the comparison that makes idempotency hold and that removes the need for
	// any other refresh mechanism: identical requests over unchanged source
	// produce identical bytes and report no change, while an explicitly empty
	// annotation set over annotated source differs and reports one.
	if bytes.Equal(candidate, snapshot.Data) {
		return unchangedRefresh(snapshot, stripped, plan, ""), nil
	}

	// The stripping disposition is the one the strip result established, so it
	// reports what happened to the annotations that were already there: an
	// insertion into clean source leaves it OutcomeUnchanged even though the
	// bytes change, and the insertion outcome reports that instead.
	return RefreshResult{
		Path:      snapshot.Path,
		Outcome:   stripped.Outcome,
		Insert:    insertionOutcomeFor(plan),
		Data:      candidate,
		Ownership: stripped.Ownership,
		Plan:      plan,
	}, nil
}

// unchangedRefresh returns the original bytes with the reason that explains why
// nothing changed, discarding the candidate so a no-op refresh never returns
// different bytes than it was given.
func unchangedRefresh(snapshot source.Snapshot, stripped Result, plan Plan, reason string) RefreshResult {
	return RefreshResult{
		Path:      snapshot.Path,
		Outcome:   OutcomeUnchanged,
		Insert:    OutcomeNoChange,
		Reason:    reason,
		Data:      snapshotCopy(snapshot.Data),
		Ownership: stripped.Ownership,
		Plan:      plan,
	}
}

// insertionOutcomeFor reports the replacement's disposition: annotations were
// inserted exactly when the plan resolved a placement.
func insertionOutcomeFor(plan Plan) InsertOutcome {
	if len(plan.Placements) > 0 {
		return OutcomeInserted
	}
	return OutcomeNoChange
}

// pairedReason returns the reason a discovery result cannot be interpreted against
// a snapshot, or an empty string when it can. It is the pairing rule Strip applies,
// reached without discarding the result a caller already holds.
func pairedReason(file syntax.File, snapshot source.Snapshot) string {
	if file.Path != snapshot.Path {
		return reasonUnpaired
	}
	if !file.MatchesSnapshot(snapshot) {
		return reasonStale
	}
	return ""
}

// refusedRefresh returns an unchanged result holding the original bytes and the
// reason, discarding the intermediate annotation-free snapshot so it can never be
// mistaken for a completed refresh.
//
// plan is the resolved plan for a refusal that came after planning ran, and is empty
// for one that came before it. Only its skips are carried: a refusal applies no
// placement, so reporting one would describe a change that did not happen and
// contradict Changed. The skips keep their targets and their explanations, so a
// request the planner could not place is never concealed by the refusal.
func refusedRefresh(snapshot source.Snapshot, stripped Result, plan Plan, reason string) RefreshResult {
	return RefreshResult{
		Path:      snapshot.Path,
		Outcome:   OutcomeSkipped,
		Insert:    OutcomeRefused,
		Reason:    reason,
		Data:      snapshotCopy(snapshot.Data),
		Ownership: stripped.Ownership,
		Plan:      Plan{Skips: plan.Skips},
	}
}
