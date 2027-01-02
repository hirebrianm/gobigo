package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// This file is the M38 growth trial over the frozen M32 corpus. One regression
// test scores all 40 frozen pairs through the accepted checkreport.CompareGrowth,
// the comparator the controls in growth_package_test.go exercise, and reports the
// measured result of every pair, so the trial is readable with:
//
//	go test -v ./cmd/gobigo -run TestGrowthTrialScoresTheFrozenCorpus
//
// The corpus is tools/measure/testdata/m32.tsv, read unchanged.
//
// Only the two source columns reach scoring. The population checks cover source
// bytes in order, ordered IDs, header and category counts. The M32 predictions
// predate this trial. Separate regression assertions pin current observations.
//
// For this frozen population only, independent source review established
// matching work and completion where both whole times are established and all
// typed correspondence checks pass. These tasks count elements, count up to a
// nonnegative limit, sum the integers below it, double a sum, sum directly or
// through a helper, count halvings, and count the bytes of one string: pair 08
// reads the length and counts every byte by index, and pair 31 counts ASCII
// spaces by byte and by rune, reviewed over malformed input too, where
// multibyte sequences never contain 0x20 and an invalid decoding advances one.
// Each traversal completes. Inputs vary independently, integer sizes are
// nonnegative and word arithmetic fits. No equality restriction or case-specific
// proof is supplied. Changes to inputs or newly eligible comparisons require
// review.

// growthTrialCorpus is the frozen M32 corpus, relative to the package directory
// the test binary runs in.
const growthTrialCorpus = "../../tools/measure/testdata/m32.tsv"

// growthTrialSourceDigest is the sha256 of the two source columns of every row,
// in file order, one row at a time as before<TAB>after<NEWLINE>, and of nothing
// else: not the ids, not the expectations and not the rationales. It freezes the
// sources the trial scores, so the ids are checked row by row where the corpus is
// read, and no digest ever enters a scoring decision. A mismatch refuses the run
// for re-review.
const growthTrialSourceDigest = "892fbe18f8ee5f8dc364c7db1c9bfb3f90ec1ade91fa4b8ea76c05a53d998d8a"

// growthTrialLenAssumption is the one residual assumption the after bound of the
// m32-15 assertion keeps: a package-mode length read outside the mixed pair, which
// the guard settlement does not reach.
const growthTrialLenAssumption = "no unchecked source shadows the built-in slice length operation"

// growthTrialPairCount is the frozen row count the six-category denominators are
// kept against.
const growthTrialPairCount = 40

// growthTrialCategories are the six frozen outcome categories with their
// denominators, kept intact against the corpus as read.
var growthTrialCategories = map[string]int{
	"increased":    8,
	"reduced":      8,
	"equivalent":   10,
	"lost":         5,
	"new":          5,
	"incomparable": 4,
}

// growthTrialHeader is the frozen column layout.
var growthTrialHeader = []string{"id", "expected", "before", "after", "rationale"}

// growthTrialRow is one frozen pair. Only before and after reach the scoring
// path; the id and the expected category are read for the population guard, the
// pinned assertions and the report, never for a review, a position or a result.
// The rationale column stays unread: it is a prediction's prose, not evidence.
type growthTrialRow struct {
	id       string
	expected string
	before   string
	after    string
}

// growthTrialRows reads the frozen corpus unchanged and states the population
// the trial scores: the frozen row count, the frozen column layout, the exact
// ordered ids and the frozen category denominators. A corpus that no longer is
// the frozen one is refused before any pair is scored.
func growthTrialRows(t *testing.T) []growthTrialRow {
	t.Helper()
	data, err := os.ReadFile(growthTrialCorpus)
	if err != nil {
		t.Fatalf("read the frozen corpus %s: %v", growthTrialCorpus, err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if got, want := lines[0], strings.Join(growthTrialHeader, "\t"); got != want {
		t.Fatalf("the corpus header is %q, want the frozen %q", got, want)
	}
	var rows []growthTrialRow
	counts := map[string]int{}
	for index, line := range lines[1:] {
		fields := strings.Split(line, "\t")
		if len(fields) != len(growthTrialHeader) {
			t.Fatalf("corpus row %d states %d field(s), want the frozen %d",
				index+1, len(fields), len(growthTrialHeader))
		}
		row := growthTrialRow{id: fields[0], expected: fields[1], before: fields[2], after: fields[3]}
		if want := fmt.Sprintf("m32-%02d", index+1); row.id != want {
			t.Fatalf("corpus row %d carries the id %q, want the frozen %q", index+1, row.id, want)
		}
		if _, ok := growthTrialCategories[row.expected]; !ok {
			t.Fatalf("corpus row %s states the expected outcome %q, which is not one of the six frozen categories",
				row.id, row.expected)
		}
		counts[row.expected]++
		rows = append(rows, row)
	}
	if len(rows) != growthTrialPairCount {
		t.Fatalf("the corpus holds %d row(s), want the frozen %d", len(rows), growthTrialPairCount)
	}
	for _, category := range slices.Sorted(maps.Keys(growthTrialCategories)) {
		if counts[category] != growthTrialCategories[category] {
			t.Fatalf("the corpus holds %d %s row(s), want the frozen %d",
				counts[category], category, growthTrialCategories[category])
		}
	}
	return rows
}

// growthTrialDigest hashes the two source columns of every row, in file order,
// and nothing else, so the guard reads the scoring population only.
func growthTrialDigest(rows []growthTrialRow) string {
	hash := sha256.New()
	for _, row := range rows {
		hash.Write([]byte(row.before))
		hash.Write([]byte{'\t'})
		hash.Write([]byte(row.after))
		hash.Write([]byte{'\n'})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// growthTrialSide writes one side of a pair as its own package and checks it
// with this build, the way the frozen procedure reproduces a pair: `package
// sample` over the one-line snippet, saved as case.go, analyzed in package mode
// over the workspace under the constant budget. Every side and every pair is an
// independent package. Exit statuses 0, 2 and 3 all carry a report; any other
// status is an operational failure and fails the trial. The returned run reuses
// the workspace, execution and decode helpers of the growth controls, and pairs
// the report entry with the declaration the very source the check read holds.
func growthTrialSide(t *testing.T, snippet string) growthRun {
	t.Helper()
	source := "package sample\n" + snippet + "\n"
	root := workspace(t, map[string]string{"case.go": source})
	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "--package", ".")
	switch code {
	case exitSuccess, checkNeedsImprovement, checkInconclusive:
	default:
		t.Fatalf("check . in package mode exited %d, which carries no report:\n%s", code, stderr)
	}
	decoded, err := checkreport.Decode([]byte(stdout))
	if err != nil {
		t.Fatalf("Decode the report: %v\n%s", err, stdout)
	}
	return growthRun{report: decoded, root: root, file: "case.go"}
}

// growthTrialPositions states the charge for one pair: the parameter positions
// both declarations list, by declaration order. The mapping is the same on both
// sides and comes from the two sources alone; whether the sizes a bound states
// actually bind to those positions is the comparator's typed check, never the
// trial's.
func growthTrialPositions(before, after *ast.FuncDecl) []int {
	count := min(before.Type.Params.NumFields(), after.Type.Params.NumFields())
	positions := make([]int, count)
	for position := range positions {
		positions[position] = position
	}
	return positions
}

// growthTrialScore scores one frozen pair through the accepted comparator under
// the reviewed population stated at the head of this file. Nothing here reads a
// label: the premise, the domain and the charged positions come from the two
// sources and the decoded reports only, and every input stays independent.
func growthTrialScore(t *testing.T, before, after string) (checkreport.GrowthComparison, growthRun, growthRun) {
	t.Helper()
	beforeRun := growthTrialSide(t, before)
	afterRun := growthTrialSide(t, after)
	beforeSide := beforeRun.side(t, "func Work")
	afterSide := afterRun.side(t, "func Work")
	review := checkreport.GrowthReview{
		SameTask: true, Completes: true, SameModel: true, FittingArithmetic: true,
		DomainStated: true, EqualLengths: false,
		Match: checkreport.GrowthMatch{
			Before: beforeSide, After: afterSide,
			Positions: growthTrialPositions(beforeSide.Decl, afterSide.Decl),
		},
	}
	comparison, err := checkreport.CompareGrowth(beforeRun.report, afterRun.report, review)
	if err != nil {
		t.Fatalf("CompareGrowth: %v", err)
	}
	return comparison, beforeRun, afterRun
}

// dimensionNames lists the sizes one bound states, in the order it states them,
// so a pinned assertion reads the roles a bound keeps.
func dimensionNames(finding checkreport.Finding) string {
	names := make([]string, 0, len(finding.Time.Dimensions))
	for _, dimension := range finding.Time.Dimensions {
		names = append(names, dimension.Name)
	}
	return strings.Join(names, ", ")
}

// growthTrialTally renders one transition tally deterministically, so the
// reported trial is stable across runs.
func growthTrialTally(moves map[string]int) string {
	var parts []string
	for _, key := range slices.Sorted(maps.Keys(moves)) {
		parts = append(parts, fmt.Sprintf("%s x%d", key, moves[key]))
	}
	return strings.Join(parts, "; ")
}

// TestGrowthTrialScoresTheFrozenCorpus scores all 40 frozen pairs through the
// accepted comparator and reports the measured result of every pair. This is a
// human-reviewed closed trial: the review it rests on covers this frozen
// population and nothing else, the population guard refuses a changed corpus
// before anything is scored, and the pinned expectations fail on a changed
// outcome, so no future source change inherits the grant silently.
func TestGrowthTrialScoresTheFrozenCorpus(t *testing.T) {
	rows := growthTrialRows(t)
	if digest := growthTrialDigest(rows); digest != growthTrialSourceDigest {
		t.Fatalf("the frozen source population changed:\n got %s\nwant %s\n"+
			"The attestation this trial states covers the reviewed population only; "+
			"have the changed set re-reviewed before any pair is scored.",
			digest, growthTrialSourceDigest)
	}

	// The independent expectations, frozen before the trial ran and applied after
	// each observation. They key on the ids the population guard fixes in order,
	// and enter no scoring decision. Explicit directions exist only where the
	// review found them; every other pair must stay a reasoned abstention.
	// These regression assertions check each observation. They never enter
	// scoring. Cases stay separate from established single times. The two string
	// byte comparisons joined these controls after the comparator admitted one
	// plain string at position 0 and the independent review above covered them.
	wantIncreased := map[string]bool{"m32-01": true, "m32-02": true, "m32-08": true}
	wantReduced := map[string]bool{"m32-10": true, "m32-13": true}
	// The mixed pair joined the equivalent controls when the intact active set
	// settled the indexed guard's length premise: m32-36's range form and indexed
	// form state the same established nested bound over the same two dimensions.
	wantEquivalent := map[string]bool{
		"m32-31": true, "m32-32": true, "m32-35": true, "m32-36": true,
		"m32-39": true, "m32-40": true,
	}
	// The four incomparable pairs refuse for the reasons the review attributed to
	// them: a charged position that moved, a signature that changed arity, a unit
	// that changed, and swapped dimension roles.
	wantRefusals := map[string]string{
		"m32-27": `the after bound states the size "right" where position 0 is the parameter "left"`,
		"m32-29": "the before and after declarations state 1 and 2 parameter(s), so they are not one signature",
		"m32-30": "parameter 0 differs: int versus []int",
		"m32-37": `the after bound states the size "ys" where position 0 is the parameter "xs"`,
	}
	// The pairs the review pinned as carrying evidence loss and gain, four against
	// the five the frozen corpus predicts in each category. The residue is reported
	// by the transitions below rather than forced into the tally: 21 keeps both
	// bounds established with the verdicts retained within, and 24 stays unknown on
	// both sides, so neither shows the transition the category names.
	wantsLoss := map[string]bool{"m32-17": true, "m32-18": true, "m32-19": true, "m32-20": true}
	wantsGain := map[string]bool{"m32-22": true, "m32-23": true, "m32-25": true, "m32-26": true}

	observed := map[string]string{}
	certaintyMoves := map[string]int{}
	verdictMoves := map[string]int{}
	lostPredicted, gainedPredicted := 0, 0

	for _, row := range rows {
		comparison, beforeRun, afterRun := growthTrialScore(t, row.before, row.after)
		before := beforeRun.finding(t, "func Work")
		after := afterRun.finding(t, "func Work")

		switch {
		case wantIncreased[row.id]:
			if comparison.Direction != checkreport.GrowthIncreased || comparison.Reason != "" {
				t.Errorf("%s = %+v, want the scored increase", row.id, comparison)
			}
		case wantReduced[row.id]:
			if comparison.Direction != checkreport.GrowthReduced || comparison.Reason != "" {
				t.Errorf("%s = %+v, want the scored reduction", row.id, comparison)
			}
		case wantEquivalent[row.id]:
			if comparison.Direction != checkreport.GrowthEquivalent || comparison.Reason != "" {
				t.Errorf("%s = %+v, want the scored equivalence", row.id, comparison)
			}
		default:
			if comparison.Direction != "" {
				t.Errorf("%s scored direction %q, want a reasoned abstention (reason %q)",
					row.id, comparison.Direction, comparison.Reason)
			}
			if comparison.Reason == "" {
				t.Errorf("%s abstained without stating a reason", row.id)
			}
			if want, ok := wantRefusals[row.id]; ok && comparison.Reason != want {
				t.Errorf("%s refused with reason %q, want %q", row.id, comparison.Reason, want)
			}
		}

		beforeEstablished := before.Time.Certainty == "established"
		afterEstablished := after.Time.Certainty == "established"
		switch {
		case wantsLoss[row.id]:
			if !beforeEstablished || afterEstablished {
				t.Errorf("%s: want the established evidence lost, before %q after %q",
					row.id, before.Time.Certainty, after.Time.Certainty)
			}
		case wantsGain[row.id]:
			if beforeEstablished || !afterEstablished {
				t.Errorf("%s: want the bound newly established, before %q after %q",
					row.id, before.Time.Certainty, after.Time.Certainty)
			}
		}
		if row.expected == "lost" && beforeEstablished && !afterEstablished {
			lostPredicted++
		}
		if row.expected == "new" && !beforeEstablished && afterEstablished {
			gainedPredicted++
		}
		certaintyMoves[before.Time.Certainty+"->"+after.Time.Certainty]++
		verdictMoves[before.Verdict+"->"+after.Verdict]++

		switch row.id {
		case "m32-01", "m32-02", "m32-08":
			// The focal budget crossing of the scored increases: the two
			// original pairs, and the string length read against the indexed
			// byte count, each within then over.
			if before.Verdict != "within" || after.Verdict != "over" {
				t.Errorf("%s: verdicts %s and %s, want within then over",
					row.id, before.Verdict, after.Verdict)
			}
		case "m32-31":
			// The byte and rune space counts stay equivalent over one budget both
			// revisions exceed.
			if before.Verdict != "over" || after.Verdict != "over" {
				t.Errorf("m32-31: verdicts %s and %s, want over then over",
					before.Verdict, after.Verdict)
			}
		case "m32-10", "m32-13":
			// The focal budget crossing of the two scored reductions.
			if before.Verdict != "over" || after.Verdict != "within" {
				t.Errorf("%s: verdicts %s and %s, want over then within",
					row.id, before.Verdict, after.Verdict)
			}
		case "m32-14":
			// Unknown before, established over after: the pair reports a new
			// violation, never a scored slowdown, because the older bound leaves
			// the comparator nothing to rank.
			if before.Time.Certainty != "unknown" || after.Time.Certainty != "established" ||
				after.Verdict != "over" {
				t.Errorf("m32-14: before %s/%s, after %s/%s, want unknown before and established over after",
					before.Time.Certainty, before.Time.Growth, after.Time.Certainty, after.Verdict)
			}
		case "m32-15":
			// Established nested before, conditional after: the dimension roles
			// stay in the order each bound states them and the one residual
			// built-in length assumption stays stated, so the refusal names the
			// assumptions instead of scoring a direction. The after bound reads
			// a length outside the mixed pair, so the guard settlement does not
			// reach it and the premise stays.
			if before.Time.Certainty != "established" || before.Time.Growth != "nested" ||
				dimensionNames(before) != "rounds, xs" {
				t.Errorf("m32-15: before %s %s over %q, want established nested over %q",
					before.Time.Certainty, before.Time.Growth, dimensionNames(before), "rounds, xs")
			}
			if after.Time.Certainty != "conditional" || !slices.Equal(after.Time.Assumptions,
				[]string{growthTrialLenAssumption}) {
				t.Errorf("m32-15: after %s with assumptions %q, want the conditional bound keeping %q",
					after.Time.Certainty, after.Time.Assumptions, growthTrialLenAssumption)
			}
			if after.Time.Growth != "linear" || dimensionNames(after) != "xs" {
				t.Errorf("m32-15: after %s over %q, want linear over %q",
					after.Time.Growth, dimensionNames(after), "xs")
			}
			if !strings.Contains(comparison.Reason, "rests on assumptions") {
				t.Errorf("m32-15: reason = %q, want it to name the conditional bound", comparison.Reason)
			}
		case "m32-36":
			// Established nested on both sides over the same two dimensions: the
			// intact active set settles the indexed guard's length premise, the
			// after side states the same established bound as the range form,
			// both stay over the constant budget, and the comparison scores the
			// equivalence the frozen rationale predicted.
			if before.Time.Certainty != "established" || before.Time.Growth != "nested" ||
				dimensionNames(before) != "xs, ys" {
				t.Errorf("m32-36: before %s %s over %q, want established nested over %q",
					before.Time.Certainty, before.Time.Growth, dimensionNames(before), "xs, ys")
			}
			if after.Time.Certainty != "established" || after.Time.Growth != "nested" ||
				dimensionNames(after) != "xs, ys" || len(after.Time.Assumptions) != 0 {
				t.Errorf("m32-36: after %s %s over %q with assumptions %q, "+
					"want the established nested bound",
					after.Time.Certainty, after.Time.Growth, dimensionNames(after),
					after.Time.Assumptions)
			}
			if before.Verdict != "over" || after.Verdict != "over" {
				t.Errorf("m32-36: verdicts %s and %s, want over then over",
					before.Verdict, after.Verdict)
			}
		case "m32-21":
			// Retained within: both verdicts stay within the budget.
			if before.Verdict != "within" || after.Verdict != "within" {
				t.Errorf("m32-21: verdicts %s and %s, want both within", before.Verdict, after.Verdict)
			}
		case "m32-24":
			// Unknown on both sides: neither report states a bound to compare.
			if before.Time.Certainty != "unknown" || after.Time.Certainty != "unknown" {
				t.Errorf("m32-24: before %q after %q, want unknown on both sides",
					before.Time.Certainty, after.Time.Certainty)
			}
		}

		result := comparison.Direction
		if result == "" {
			result = "abstained: " + comparison.Reason
		}
		observed[row.id] = comparison.Direction
		t.Logf("%s [%s] before %s/%s/%s after %s/%s/%s => %s",
			row.id, row.expected,
			before.Time.Growth, before.Time.Certainty, before.Verdict,
			after.Time.Growth, after.Time.Certainty, after.Verdict,
			result)
	}

	// The measured result per pair is above. The tallies below keep the 40 and the
	// six category denominators intact, and separate the direction result from the
	// evidence transitions and the budget verdicts, which never score a direction.
	abstained := 0
	for _, direction := range observed {
		if direction == "" {
			abstained++
		}
	}
	for _, category := range []string{
		checkreport.GrowthIncreased, checkreport.GrowthReduced, checkreport.GrowthEquivalent,
	} {
		hits, misses, falseClaims := 0, 0, 0
		for _, row := range rows {
			switch {
			case row.expected == category && observed[row.id] == category:
				hits++
			case row.expected == category:
				misses++
			case observed[row.id] == category:
				falseClaims++
			}
		}
		t.Logf("%s: %d of %d predicted reported, %d missed, %d claimed outside the prediction",
			category, hits, growthTrialCategories[category], misses, falseClaims)
	}
	t.Logf("pairs scored: %d; %d abstained with a reason; %d scored",
		len(rows), abstained, len(rows)-abstained)
	t.Logf("evidence lost: %d of the %d predicted pairs show the loss; newly established: %d of the %d predicted pairs show the gain",
		lostPredicted, growthTrialCategories["lost"], gainedPredicted, growthTrialCategories["new"])
	t.Logf("certainty transitions: %s", growthTrialTally(certaintyMoves))
	t.Logf("budget verdict transitions: %s", growthTrialTally(verdictMoves))
}
