package checkreport

import (
	"cmp"
	"fmt"
	"slices"
)

// Compare matches decoded constant-budget reports by file and receiver-qualified name.
// Line movement alone leaves a match unchanged. Duplicates prevent a unique match.
func Compare(before, after Report) (Comparison, error) {
	return compareReports(before, after, false)
}

// CompareProtected applies the opt-in policy on top of the same comparison:
// every declaration the baseline report proved must keep a conclusive verdict,
// and new violations are still checked everywhere. The two counts state
// retention of conclusive verdicts, not unchanged cost or continued compliance.
// Assessed statements over budget in either report are report tallies with no
// comparison identity: they are never new, resolved or matched, and while
// either report carries one the protected run stays inconclusive, which only a
// new whole-declaration violation outranks.
func CompareProtected(before, after Report) (Comparison, error) {
	return compareReports(before, after, true)
}

// compareReports validates the pair, matches it and states one outcome. Under
// protect it also tallies, during the same walk, how many baseline proofs the
// newer report still carries a conclusive verdict for, and carries the two
// reports' over-budget statement tallies into the decision.
func compareReports(before, after Report, protect bool) (Comparison, error) {
	for i, report := range [...]Report{before, after} {
		side := "before"
		if i == 1 {
			side = "after"
		}
		if report.Schema != Schema {
			return Comparison{}, fmt.Errorf("checkreport: %s schema: unsupported version %q", side, excerpt(report.Schema))
		}
		if report.Mode != "file" && report.Mode != "package" {
			return Comparison{}, fmt.Errorf("checkreport: %s mode: unknown %q", side, excerpt(report.Mode))
		}
		if report.Budget != "constant" {
			return Comparison{}, fmt.Errorf("checkreport: %s budget: %q is not a constant-budget report", side, excerpt(report.Budget))
		}
	}
	if before.Mode != after.Mode {
		return Comparison{}, fmt.Errorf("checkreport: mode: the reports run in %q and %q, which do not match", before.Mode, after.Mode)
	}
	beforeStates, afterStates := index(before), index(after)
	comparison := Comparison{
		Changes:        make([]Change, 0),
		BeforeTypeGaps: before.TypeGaps,
		AfterTypeGaps:  after.TypeGaps,
	}
	if protect {
		// The statement tallies are facts the two reports carry about their
		// partially checked declarations, so they are stated as they stand
		// and the walk below never reads or changes them.
		comparison.BeforeStatementsOver = before.Statements.Over
		comparison.AfterStatementsOver = after.Statements.Over
	}
	// Every key the before report carries, then every key only the after
	// report carries. Nothing else can differ, and no key is visited twice.
	// A key one report omits is stated explicitly as absent.
	for key, beforeState := range beforeStates {
		afterState, carried := afterStates[key]
		if !carried {
			afterState = State{Status: "absent"}
		}
		if protect {
			// A baseline proof is retained only while the newer report still
			// carries a conclusive verdict for the key; an ambiguous or absent
			// newer side loses it. Retention is about the verdict, not the
			// budget: an over that stayed over or became within is still proved.
			switch {
			case lostProof(beforeState, afterState):
				comparison.LostProofs++
			case proved(beforeState):
				comparison.ProtectedProofs++
			}
		}
		compareKey(key, beforeState, afterState, &comparison)
	}
	for key, afterState := range afterStates {
		if _, carried := beforeStates[key]; !carried {
			compareKey(key, State{Status: "absent"}, afterState, &comparison)
		}
	}
	slices.SortFunc(comparison.Changes, func(a, b Change) int {
		if byFile := cmp.Compare(a.File, b.File); byFile != 0 {
			return byFile
		}
		return cmp.Compare(a.Name, b.Name)
	})
	if protect {
		comparison.Outcome = protectedOutcome(comparison)
	} else {
		comparison.Outcome = outcomeOf(comparison)
	}
	return comparison, nil
}

// State describes a declaration in one report. Only whole findings have a growth class.
type State struct {
	Status string
	Line   int
	Growth string
}

// Change records a difference or an ambiguous match.
type Change struct {
	File   string
	Name   string
	Before State
	After  State
	Kind   string
}

// Comparison summarizes changes in verdicts and coverage.
// A new violation can also be an addition. Resolution requires an over-to-within change.
// The two proof counts and the two statement-over tallies belong to
// CompareProtected alone: Compare leaves them zero. A statement-over tally is
// a report fact about assessed statements, which carry no comparison identity,
// so it never enters Changes, NewOver or Resolved.
type Comparison struct {
	Changes         []Change
	Matched         int
	Unchanged       int
	NewOver         int
	Resolved        int
	Added           int
	Removed         int
	Ambiguous       int
	Incomplete      int
	BeforeTypeGaps  int
	AfterTypeGaps   int
	ProtectedProofs int
	LostProofs      int
	// BeforeStatementsOver and AfterStatementsOver are the two reports'
	// assessed statements over budget, stated as the reports carry them.
	BeforeStatementsOver int
	AfterStatementsOver  int
	Outcome              string
}

// declarationKey is one declaration's identity: the exact file and name.
type declarationKey struct {
	file string
	name string
}

// index retains a single state per identity. A repeated identity stays ambiguous.
func index(report Report) map[declarationKey]State {
	states := make(map[declarationKey]State)
	remember := func(key declarationKey, state State) {
		if _, again := states[key]; again {
			states[key] = State{Status: "ambiguous"}
			return
		}
		states[key] = state
	}
	for _, finding := range report.Findings {
		remember(declarationKey{finding.File, finding.Name}, State{
			Status: finding.Verdict, Line: finding.Line, Growth: finding.Time.Growth,
		})
	}
	for _, entry := range report.Skipped {
		remember(declarationKey{entry.File, entry.Name}, State{
			Status: "skipped", Line: entry.Line,
		})
	}
	for _, entry := range report.Partial {
		// A partial declaration carries coverage context only, never a whole
		// verdict or a growth the comparison may quote.
		remember(declarationKey{entry.File, entry.Name}, State{
			Status: "partial", Line: entry.Line,
		})
	}
	return states
}

func compareKey(key declarationKey, before, after State, comparison *Comparison) {
	if before.Status == "ambiguous" || after.Status == "ambiguous" {
		comparison.Ambiguous++
		comparison.Changes = append(comparison.Changes, Change{
			File: key.file, Name: key.name, Before: before, After: after, Kind: "ambiguous",
		})
		return
	}
	matched := before.Status != "absent" && after.Status != "absent"
	if matched {
		comparison.Matched++
	}
	removed := after.Status == "absent"
	// A removed key is lost evidence and counts as incomplete, unchanged or
	// not; so does any verdict that never proved the whole declaration. A
	// newly evaluated declaration is not incomplete merely for having been
	// absent.
	if removed || incompleteState(before) || incompleteState(after) {
		comparison.Incomplete++
	}
	if matched && before.Status == after.Status && before.Growth == after.Growth {
		// The same verdict on the same key, wherever the line moved to.
		comparison.Unchanged++
		return
	}
	// Only a verdict both sides agree on may hide a new over: a unique over
	// reached from any other verdict is new, absent included.
	newOver := after.Status == "over" && before.Status != "over"
	if newOver {
		comparison.NewOver++
	}
	if before.Status == "over" && after.Status == "within" {
		// Only a whole over proven within is resolved; a removal, exclusion or
		// lost evidence is not.
		comparison.Resolved++
	}
	if before.Status == "absent" {
		comparison.Added++
	}
	if removed {
		comparison.Removed++
	}
	kind := "changed"
	switch {
	case newOver:
		kind = "new_over"
	case before.Status == "over" && after.Status == "within":
		kind = "resolved"
	case before.Status == "absent":
		kind = "added"
	case removed:
		kind = "removed"
	}
	comparison.Changes = append(comparison.Changes, Change{
		File: key.file, Name: key.name, Before: before, After: after, Kind: kind,
	})
}

func incompleteState(state State) bool {
	switch state.Status {
	case "inconclusive", "skipped", "partial":
		return true
	}
	return false
}

// proved reports whether a state is a whole-declaration proof: a unique
// within or over verdict. A repeated key is ambiguous and proves nothing, and
// no other status certifies the declaration as a whole.
func proved(state State) bool {
	return state.Status == "within" || state.Status == "over"
}

// lostProof is the one rule the protected count and the rendered change line
// share: the baseline proved the key and the newer report no longer carries a
// conclusive verdict for it, ambiguity or absence included.
func lostProof(before, after State) bool {
	return proved(before) && !proved(after)
}

// LostBaselineProof reports whether this change costs a baseline proof: the
// older report proved the declaration and the newer one does not, whether the
// key became ambiguous, inconclusive, excluded, partially checked or left the
// report. It states the same rule Comparison.LostProofs counts, so a marked
// line and the lost count can never disagree. A retained proof, including an
// over that stayed over or became within, is not lost.
func (c Change) LostBaselineProof() bool {
	return lostProof(c.Before, c.After)
}

// protectedOutcome states the opt-in decision. A proved violation outranks
// everything, as it does without protection, including one proved on a
// declaration nobody protected. Beyond that the baseline proofs and the
// statement tallies decide: the run is inconclusive when no baseline proof
// survived, when one was lost, when ambiguity or a type gap limits either
// report, or when either report carries an assessed statement over budget.
// Such a statement has no comparison identity, so it is never matched,
// counted as new or resolved, nor cleared by a retained proof. Other
// declarations nobody proved take no further part, which is the point of
// asking.
func protectedOutcome(comparison Comparison) string {
	switch {
	case comparison.NewOver > 0:
		return "new_violations"
	case comparison.ProtectedProofs == 0 || comparison.LostProofs > 0 ||
		comparison.Ambiguous > 0 || comparison.BeforeTypeGaps > 0 || comparison.AfterTypeGaps > 0 ||
		comparison.BeforeStatementsOver > 0 || comparison.AfterStatementsOver > 0:
		return "inconclusive"
	default:
		return "no_new_violations"
	}
}

func outcomeOf(comparison Comparison) string {
	switch {
	case comparison.NewOver > 0:
		return "new_violations"
	case comparison.BeforeTypeGaps > 0 || comparison.AfterTypeGaps > 0 ||
		comparison.Ambiguous > 0 || comparison.Incomplete > 0 || comparison.Matched == 0:
		return "inconclusive"
	default:
		return "no_new_violations"
	}
}
