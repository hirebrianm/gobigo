package checkreport_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// The fixtures below are synthetic reports: Compare only reads schema, mode
// and budget plus the entries, so a hand-built report stands in for a decoded
// one.

const (
	testFile = "a.go"
	testName = "F"
)

func usableReport() checkreport.Report {
	return checkreport.Report{Schema: checkreport.Schema, Mode: "file", Budget: "constant"}
}

// singleReport builds one report whose only entry for a.go/F holds the given
// standing; "absent" builds a report with no entry at all.
func singleReport(status string, line int) checkreport.Report {
	report := usableReport()
	switch status {
	case "within", "over", "inconclusive":
		report.Findings = []checkreport.Finding{{
			File: testFile, Name: testName, Line: line, Verdict: status,
			Time: checkreport.Time{Growth: "constant"},
		}}
	case "skipped":
		report.Skipped = []checkreport.Skipped{{
			File: testFile, Name: testName, Line: line, DirectiveLine: 1, Reason: "debug aid",
		}}
	case "partial":
		report.Partial = []checkreport.Partial{{File: testFile, Name: testName, Line: line}}
	case "absent":
	default:
		panic("unknown status " + status)
	}
	return report
}

// wantState states the standing one side of a combination carries.
func wantState(status string, line int) checkreport.State {
	switch status {
	case "within", "over", "inconclusive":
		return checkreport.State{Status: status, Line: line, Growth: "constant"}
	case "skipped", "partial":
		return checkreport.State{Status: status, Line: line}
	}
	return checkreport.State{Status: status}
}

func TestCompareAllCombinations(t *testing.T) {
	cases := []struct {
		before, after                                 string
		kind                                          string
		unchanged                                     bool
		newOver, resolved, added, removed, incomplete int
		outcome                                       string
	}{
		{"within", "within", "", true, 0, 0, 0, 0, 0, "no_new_violations"},
		{"within", "over", "new_over", false, 1, 0, 0, 0, 0, "new_violations"},
		{"within", "inconclusive", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"within", "skipped", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"within", "partial", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"within", "absent", "removed", false, 0, 0, 0, 1, 1, "inconclusive"},
		{"over", "within", "resolved", false, 0, 1, 0, 0, 0, "no_new_violations"},
		{"over", "over", "", true, 0, 0, 0, 0, 0, "no_new_violations"},
		{"over", "inconclusive", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"over", "skipped", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"over", "partial", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"over", "absent", "removed", false, 0, 0, 0, 1, 1, "inconclusive"},
		{"inconclusive", "within", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"inconclusive", "over", "new_over", false, 1, 0, 0, 0, 1, "new_violations"},
		{"inconclusive", "inconclusive", "", true, 0, 0, 0, 0, 1, "inconclusive"},
		{"inconclusive", "skipped", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"inconclusive", "partial", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"inconclusive", "absent", "removed", false, 0, 0, 0, 1, 1, "inconclusive"},
		{"skipped", "within", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"skipped", "over", "new_over", false, 1, 0, 0, 0, 1, "new_violations"},
		{"skipped", "inconclusive", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"skipped", "skipped", "", true, 0, 0, 0, 0, 1, "inconclusive"},
		{"skipped", "partial", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"skipped", "absent", "removed", false, 0, 0, 0, 1, 1, "inconclusive"},
		{"partial", "within", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"partial", "over", "new_over", false, 1, 0, 0, 0, 1, "new_violations"},
		{"partial", "inconclusive", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"partial", "skipped", "changed", false, 0, 0, 0, 0, 1, "inconclusive"},
		{"partial", "partial", "", true, 0, 0, 0, 0, 1, "inconclusive"},
		{"partial", "absent", "removed", false, 0, 0, 0, 1, 1, "inconclusive"},
		{"absent", "within", "added", false, 0, 0, 1, 0, 0, "inconclusive"},
		{"absent", "over", "new_over", false, 1, 0, 1, 0, 0, "new_violations"},
		{"absent", "inconclusive", "added", false, 0, 0, 1, 0, 1, "inconclusive"},
		{"absent", "skipped", "added", false, 0, 0, 1, 0, 1, "inconclusive"},
		{"absent", "partial", "added", false, 0, 0, 1, 0, 1, "inconclusive"},
		{"absent", "absent", "", false, 0, 0, 0, 0, 0, "inconclusive"},
	}
	for _, testCase := range cases {
		t.Run(testCase.before+"->"+testCase.after, func(t *testing.T) {
			before, after := singleReport(testCase.before, 5), singleReport(testCase.after, 9)
			comparison, err := checkreport.Compare(before, after)
			if err != nil {
				t.Fatalf("Compare: %v", err)
			}
			matched, unchanged := 0, 0
			if testCase.before != "absent" && testCase.after != "absent" {
				matched = 1
			}
			if testCase.unchanged {
				unchanged = 1
			}
			want := checkreport.Comparison{
				Changes:    []checkreport.Change{},
				Matched:    matched,
				Unchanged:  unchanged,
				NewOver:    testCase.newOver,
				Resolved:   testCase.resolved,
				Added:      testCase.added,
				Removed:    testCase.removed,
				Incomplete: testCase.incomplete,
				Outcome:    testCase.outcome,
			}
			if testCase.kind != "" {
				want.Changes = []checkreport.Change{{
					File: testFile, Name: testName, Kind: testCase.kind,
					Before: wantState(testCase.before, 5), After: wantState(testCase.after, 9),
				}}
			}
			if !reflect.DeepEqual(comparison, want) {
				t.Errorf("comparison =\n%+v\nwant\n%+v", comparison, want)
			}
		})
	}
}

// TestCompareProtectedProofs covers the opt-in policy over every standing a
// baseline proof can take afterwards: retained, lost, or never proved at all.
// A proof is the whole-declaration verdict, so an over that becomes within is
// still proved, and an over that stays over is still proved.
func TestCompareProtectedProofs(t *testing.T) {
	cases := []struct {
		before, after   string
		protected, lost int
		outcome         string
	}{
		{"within", "within", 1, 0, "no_new_violations"},
		{"within", "over", 1, 0, "new_violations"},
		{"within", "inconclusive", 0, 1, "inconclusive"},
		{"within", "skipped", 0, 1, "inconclusive"},
		{"within", "partial", 0, 1, "inconclusive"},
		{"within", "absent", 0, 1, "inconclusive"},
		{"over", "within", 1, 0, "no_new_violations"},
		{"over", "over", 1, 0, "no_new_violations"},
		{"over", "inconclusive", 0, 1, "inconclusive"},
		{"over", "absent", 0, 1, "inconclusive"},
		{"inconclusive", "within", 0, 0, "inconclusive"},
		{"inconclusive", "over", 0, 0, "new_violations"},
		{"inconclusive", "inconclusive", 0, 0, "inconclusive"},
		{"skipped", "within", 0, 0, "inconclusive"},
		{"partial", "within", 0, 0, "inconclusive"},
		{"absent", "within", 0, 0, "inconclusive"},
		{"absent", "over", 0, 0, "new_violations"},
	}
	for _, testCase := range cases {
		t.Run(testCase.before+"->"+testCase.after, func(t *testing.T) {
			comparison, err := checkreport.CompareProtected(singleReport(testCase.before, 5), singleReport(testCase.after, 9))
			if err != nil {
				t.Fatalf("CompareProtected: %v", err)
			}
			if comparison.ProtectedProofs != testCase.protected || comparison.LostProofs != testCase.lost ||
				comparison.Outcome != testCase.outcome {
				t.Errorf("comparison = %+v, want %d protected, %d lost, outcome %s",
					comparison, testCase.protected, testCase.lost, testCase.outcome)
			}
		})
	}
}

// TestCompareProtectedLostProofMarks checks the rule the lost count and the
// rendered change line share: a key costs a baseline proof when the baseline
// proved it and the newer report no longer does, whatever it became. Two losses
// sit among changes that cost nothing here, an ambiguous newer side and an
// absent one included, a resolved over is retained, and the added violation
// costs no proof.
func TestCompareProtectedLostProofMarks(t *testing.T) {
	before := usableReport()
	before.Findings = []checkreport.Finding{
		withinFinding("Answer", 5),
		withinFinding("Dup", 9),
		{File: testFile, Name: "Opaque", Line: 13, Verdict: "inconclusive"},
		withinFinding("Scan", 17),
		{File: testFile, Name: "Sum", Line: 21, Verdict: "over", Time: checkreport.Time{Growth: "linear"}},
	}
	after := usableReport()
	after.Findings = []checkreport.Finding{
		{File: testFile, Name: "Add", Line: 7, Verdict: "over", Time: checkreport.Time{Growth: "linear"}},
		withinFinding("Answer", 5),
		// Dup is repeated, so the newer report states no unique verdict.
		withinFinding("Dup", 9),
		withinFinding("Dup", 11),
		withinFinding("Opaque", 13),
		{File: testFile, Name: "Sum", Line: 21, Verdict: "within", Time: checkreport.Time{Growth: "constant"}},
	}
	comparison, err := checkreport.CompareProtected(before, after)
	if err != nil {
		t.Fatalf("CompareProtected: %v", err)
	}
	// Scan left the report and Dup became ambiguous, so both cost a proof.
	// Answer stayed proved and states no change, Sum's over became a retained
	// within, and Opaque was never a proof to lose.
	type standing struct {
		kind   string
		marked bool
	}
	want := map[string]standing{
		"Add":    {"new_over", false},
		"Dup":    {"ambiguous", true},
		"Opaque": {"changed", false},
		"Scan":   {"removed", true},
		"Sum":    {"resolved", false},
	}
	got := make(map[string]standing, len(comparison.Changes))
	for _, change := range comparison.Changes {
		if _, again := got[change.Name]; again {
			t.Errorf("change %q was stated twice", change.Name)
		}
		got[change.Name] = standing{change.Kind, change.LostBaselineProof()}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("changes = %+v, want %+v", got, want)
	}
	// The marked changes are exactly the lost proofs, so a marked line and the
	// count can never disagree.
	if comparison.LostProofs != 2 || comparison.ProtectedProofs != 2 {
		t.Errorf("proofs = %d lost, %d retained, want 2 and 2", comparison.LostProofs, comparison.ProtectedProofs)
	}
	if comparison.NewOver != 1 || comparison.Outcome != "new_violations" {
		t.Errorf("comparison = %+v, want the proved new violation to decide", comparison)
	}
}

// TestCompareProtectedKeepsPlainCounts shows the flag changes the decision and
// nothing else: every plain count and change survives, and declarations nobody
// proved stay incomplete instead of turning into a pass.
func TestCompareProtectedKeepsPlainCounts(t *testing.T) {
	// Two proved declarations and three the budget cannot place, which is the
	// shape that makes a plain self-comparison inconclusive.
	proofs := func() checkreport.Report {
		report := usableReport()
		report.Findings = []checkreport.Finding{
			withinFinding("Answer", 5),
			{File: testFile, Name: "Sum", Line: 9, Verdict: "over", Time: checkreport.Time{Growth: "linear"}},
			{File: testFile, Name: "Opaque", Line: 13, Verdict: "inconclusive"},
			{File: testFile, Name: "AlsoOpaque", Line: 17, Verdict: "inconclusive"},
			{File: testFile, Name: "AlsoUnknown", Line: 21, Verdict: "inconclusive"},
		}
		return report
	}
	before, after := proofs(), proofs()
	plain, err := checkreport.Compare(before, after)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	protected, err := checkreport.CompareProtected(before, after)
	if err != nil {
		t.Fatalf("CompareProtected: %v", err)
	}
	if plain.Outcome != "inconclusive" || plain.Incomplete != 3 || plain.ProtectedProofs != 0 {
		t.Fatalf("plain comparison = %+v", plain)
	}
	if protected.Outcome != "no_new_violations" || protected.ProtectedProofs != 2 || protected.LostProofs != 0 {
		t.Errorf("protected comparison = %+v, want 2 protected, 0 lost, outcome no_new_violations", protected)
	}
	if protected.Incomplete != 3 {
		t.Errorf("incomplete = %d, want the 3 undecided declarations to stay incomplete", protected.Incomplete)
	}
	// With the decision, the two proof counts and the two statement tallies
	// protection alone carries set aside, the two runs agree field for field,
	// so protection changes no plain count the comparison states.
	protected.Outcome, protected.ProtectedProofs, protected.LostProofs = "", 0, 0
	protected.BeforeStatementsOver, protected.AfterStatementsOver = 0, 0
	plain.Outcome = ""
	if !reflect.DeepEqual(protected, plain) {
		t.Errorf("protected comparison differs from the plain one:\n%+v\n%+v", protected, plain)
	}
}

// TestCompareProtectedRefusals covers the ways a retained proof still cannot
// carry a run to a pass, and the identities that are not one proof.
func TestCompareProtectedRefusals(t *testing.T) {
	t.Run("type gap on either side", func(t *testing.T) {
		for _, gaps := range [][2]int{{1, 0}, {0, 1}, {1, 1}} {
			before, after := singleReport("within", 5), singleReport("within", 5)
			before.TypeGaps, after.TypeGaps = gaps[0], gaps[1]
			comparison, err := checkreport.CompareProtected(before, after)
			if err != nil {
				t.Fatalf("CompareProtected: %v", err)
			}
			if comparison.ProtectedProofs != 1 || comparison.LostProofs != 0 || comparison.Outcome != "inconclusive" {
				t.Errorf("gaps %v: %+v, want 1 protected, 0 lost, outcome inconclusive", gaps, comparison)
			}
		}
	})
	t.Run("a repeated baseline key proves nothing", func(t *testing.T) {
		before := usableReport()
		before.Findings = []checkreport.Finding{withinFinding(testName, 5), withinFinding(testName, 7)}
		comparison, err := checkreport.CompareProtected(before, singleReport("within", 9))
		if err != nil {
			t.Fatalf("CompareProtected: %v", err)
		}
		if comparison.Ambiguous != 1 || comparison.ProtectedProofs != 0 || comparison.LostProofs != 0 ||
			comparison.Outcome != "inconclusive" {
			t.Errorf("comparison = %+v, want ambiguity and no proof either way", comparison)
		}
	})
	t.Run("a proof made ambiguous is lost", func(t *testing.T) {
		after := usableReport()
		after.Findings = []checkreport.Finding{withinFinding(testName, 5), withinFinding(testName, 9)}
		comparison, err := checkreport.CompareProtected(singleReport("within", 5), after)
		if err != nil {
			t.Fatalf("CompareProtected: %v", err)
		}
		if comparison.Ambiguous != 1 || comparison.ProtectedProofs != 0 || comparison.LostProofs != 1 ||
			comparison.Outcome != "inconclusive" {
			t.Errorf("comparison = %+v, want the proof lost to ambiguity", comparison)
		}
	})
	t.Run("the receiver type is part of the identity", func(t *testing.T) {
		before, after := usableReport(), usableReport()
		before.Findings = []checkreport.Finding{{File: testFile, Name: "(T).Run", Line: 5, Verdict: "within"}}
		after.Findings = []checkreport.Finding{{File: testFile, Name: "Run", Line: 5, Verdict: "within"}}
		comparison, err := checkreport.CompareProtected(before, after)
		if err != nil {
			t.Fatalf("CompareProtected: %v", err)
		}
		if comparison.ProtectedProofs != 0 || comparison.LostProofs != 1 || comparison.Outcome != "inconclusive" {
			t.Errorf("comparison = %+v, want a renamed proof, never a retained one", comparison)
		}
	})
	t.Run("a new violation outranks every gap", func(t *testing.T) {
		before, after := singleReport("within", 5), singleReport("over", 5)
		after.Findings = append(after.Findings, checkreport.Finding{
			File: "b.go", Name: "Added", Line: 3, Verdict: "over",
		})
		before.TypeGaps, after.TypeGaps = 1, 1
		comparison, err := checkreport.CompareProtected(before, after)
		if err != nil {
			t.Fatalf("CompareProtected: %v", err)
		}
		if comparison.NewOver != 2 || comparison.Outcome != "new_violations" {
			t.Errorf("comparison = %+v, want the proved violations to decide", comparison)
		}
	})
}

// TestCompareProtectedStatementOverBudget covers the report-level statement
// tally under protection. An assessed statement over budget carries no
// comparison identity: it is never new, resolved or matched, on either side
// it holds the protected run at inconclusive, and a proved whole-declaration
// violation still wins with new_violations. A partial without an over
// statement stays informational.
func TestCompareProtectedStatementOverBudget(t *testing.T) {
	// pair builds two reports around one retained proof, F within on both
	// sides, and one partially checked declaration G that only the newer
	// report carries, so every case keeps the same standing apart from the
	// statement tallies it sets.
	pair := func(beforeOver, afterOver int) (before, after checkreport.Report) {
		before, after = usableReport(), usableReport()
		before.Findings = []checkreport.Finding{withinFinding(testName, 5)}
		after.Findings = []checkreport.Finding{withinFinding(testName, 5)}
		after.Partial = []checkreport.Partial{{File: testFile, Name: "G", Line: 9}}
		before.Statements.Over, after.Statements.Over = beforeOver, afterOver
		return before, after
	}
	cases := []struct {
		name                       string
		beforeOver, afterOver      int
		newWholeOver               bool
		outcome                    string
		wantProtected, wantNewOver int
	}{
		{"a partial without an over stays informational", 0, 0, false, "no_new_violations", 1, 0},
		{"an over statement on the newer report holds the run", 0, 1, false, "inconclusive", 1, 0},
		{"an over statement on the baseline holds the run", 1, 0, false, "inconclusive", 1, 0},
		{"an over statement retained on both sides holds the run", 1, 1, false, "inconclusive", 1, 0},
		{"a proved whole violation outranks the tallies", 0, 1, true, "new_violations", 1, 1},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			before, after := pair(testCase.beforeOver, testCase.afterOver)
			if testCase.newWholeOver {
				after.Findings = []checkreport.Finding{
					{File: testFile, Name: testName, Line: 9, Verdict: "over", Time: checkreport.Time{Growth: "linear"}},
				}
			}
			comparison, err := checkreport.CompareProtected(before, after)
			if err != nil {
				t.Fatalf("CompareProtected: %v", err)
			}
			if comparison.BeforeStatementsOver != testCase.beforeOver || comparison.AfterStatementsOver != testCase.afterOver {
				t.Errorf("statement tallies = %d before, %d after, want %d and %d",
					comparison.BeforeStatementsOver, comparison.AfterStatementsOver, testCase.beforeOver, testCase.afterOver)
			}
			if comparison.Outcome != testCase.outcome {
				t.Errorf("outcome = %q, want %q", comparison.Outcome, testCase.outcome)
			}
			if comparison.ProtectedProofs != testCase.wantProtected || comparison.LostProofs != 0 {
				t.Errorf("proofs = %d retained, %d lost, want %d and 0",
					comparison.ProtectedProofs, comparison.LostProofs, testCase.wantProtected)
			}
			if comparison.NewOver != testCase.wantNewOver || comparison.Resolved != 0 {
				t.Errorf("new over = %d, resolved = %d; a statement over is never new or resolved",
					comparison.NewOver, comparison.Resolved)
			}
		})
	}
	t.Run("the plain comparison carries no tallies", func(t *testing.T) {
		before, after := pair(1, 1)
		comparison, err := checkreport.Compare(before, after)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.BeforeStatementsOver != 0 || comparison.AfterStatementsOver != 0 {
			t.Errorf("plain comparison carried statement tallies %d and %d, want zero",
				comparison.BeforeStatementsOver, comparison.AfterStatementsOver)
		}
		if comparison.Outcome != "inconclusive" || comparison.NewOver != 0 || comparison.Resolved != 0 {
			t.Errorf("plain comparison = %+v, want the unchanged inconclusive result", comparison)
		}
	})
}

func TestCompareRejectsUnusableReports(t *testing.T) {
	cases := []struct {
		name          string
		setup         func(before, after *checkreport.Report)
		wantInMessage string
	}{
		{"stale before schema", func(b, _ *checkreport.Report) { b.Schema = "gobigo.check/v0" }, "schema"},
		{"stale after schema", func(_, a *checkreport.Report) { a.Schema = "" }, "schema"},
		{"unsupported before mode", func(b, _ *checkreport.Report) { b.Mode = "team" }, "mode"},
		{"unsupported after mode", func(_, a *checkreport.Report) { a.Mode = "team" }, "mode"},
		{"mixed modes", func(_, a *checkreport.Report) { a.Mode = "package" }, "mode"},
		{"bare before inventory", func(b, _ *checkreport.Report) { b.Budget = "none" }, "budget"},
		{"bare after inventory", func(_, a *checkreport.Report) { a.Budget = "none" }, "budget"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			before, after := usableReport(), usableReport()
			testCase.setup(&before, &after)
			comparison, err := checkreport.Compare(before, after)
			if err == nil {
				t.Fatalf("Compare accepted %+v", comparison)
			}
			if !strings.Contains(err.Error(), testCase.wantInMessage) {
				t.Errorf("error %q does not mention %q", err, testCase.wantInMessage)
			}
			if !reflect.DeepEqual(comparison, checkreport.Comparison{}) {
				t.Errorf("rejected comparison is not zero: %+v", comparison)
			}
		})
	}
	// Both sides in package mode with the constant budget compare.
	before, after := usableReport(), usableReport()
	before.Mode, after.Mode = "package", "package"
	if _, err := checkreport.Compare(before, after); err != nil {
		t.Errorf("package-mode comparison: %v", err)
	}
}

func withinFinding(name string, line int) checkreport.Finding {
	return checkreport.Finding{File: testFile, Name: name, Line: line, Verdict: "within"}
}

func TestCompareAmbiguous(t *testing.T) {
	duplicateFindings := []checkreport.Finding{
		{File: testFile, Name: testName, Line: 5, Verdict: "within", Time: checkreport.Time{Growth: "constant"}},
		{File: testFile, Name: testName, Line: 7, Verdict: "within", Time: checkreport.Time{Growth: "constant"}},
	}
	t.Run("duplicate before, within after", func(t *testing.T) {
		before := usableReport()
		before.Findings = duplicateFindings
		comparison, err := checkreport.Compare(before, singleReport("within", 9))
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Ambiguous != 1 || comparison.Matched != 0 || comparison.Incomplete != 0 ||
			comparison.Added != 0 || comparison.Removed != 0 || comparison.Outcome != "inconclusive" {
			t.Errorf("counters = %+v", comparison)
		}
		change := onlyChange(t, comparison)
		if change.Kind != "ambiguous" || change.Before != (checkreport.State{Status: "ambiguous"}) ||
			change.After != wantState("within", 9) {
			t.Errorf("change = %+v", change)
		}
	})
	t.Run("duplicate on one line", func(t *testing.T) {
		before := usableReport()
		before.Findings = []checkreport.Finding{
			withinFinding(testName, 5), withinFinding(testName, 5),
		}
		comparison, err := checkreport.Compare(before, singleReport("within", 9))
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Ambiguous != 1 || comparison.Outcome != "inconclusive" {
			t.Errorf("comparison = %+v", comparison)
		}
	})
	t.Run("duplicate across sections", func(t *testing.T) {
		before := usableReport()
		before.Findings = duplicateFindings
		before.Skipped = []checkreport.Skipped{{File: testFile, Name: testName, Line: 5, DirectiveLine: 1, Reason: "debug aid"}}
		comparison, err := checkreport.Compare(before, singleReport("within", 9))
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Ambiguous != 1 || comparison.Outcome != "inconclusive" {
			t.Errorf("comparison = %+v", comparison)
		}
	})
	t.Run("ambiguous outranks removed", func(t *testing.T) {
		before := usableReport()
		before.Findings = duplicateFindings
		comparison, err := checkreport.Compare(before, usableReport())
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Ambiguous != 1 || comparison.Removed != 0 || comparison.Incomplete != 0 ||
			comparison.Outcome != "inconclusive" {
			t.Errorf("counters = %+v", comparison)
		}
		if change := onlyChange(t, comparison); change.Kind != "ambiguous" || change.After.Status != "absent" {
			t.Errorf("change = %+v", change)
		}
	})
	t.Run("ambiguous outranks added", func(t *testing.T) {
		after := usableReport()
		after.Partial = []checkreport.Partial{
			{File: testFile, Name: testName, Line: 9},
			{File: testFile, Name: testName, Line: 9},
		}
		comparison, err := checkreport.Compare(usableReport(), after)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Ambiguous != 1 || comparison.Added != 0 || comparison.Incomplete != 0 ||
			comparison.Outcome != "inconclusive" {
			t.Errorf("counters = %+v", comparison)
		}
		if change := onlyChange(t, comparison); change.Kind != "ambiguous" || change.Before.Status != "absent" {
			t.Errorf("change = %+v", change)
		}
	})
	t.Run("over after ambiguous before proves nothing", func(t *testing.T) {
		// A repeated before key states no standing, so we cannot tell whether
		// the over was already there: ambiguous, never new, and inconclusive.
		before := usableReport()
		before.Findings = duplicateFindings
		comparison, err := checkreport.Compare(before, singleReport("over", 9))
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.NewOver != 0 || comparison.Ambiguous != 1 || comparison.Matched != 0 ||
			comparison.Resolved != 0 || comparison.Added != 0 || comparison.Removed != 0 ||
			comparison.Incomplete != 0 || comparison.Outcome != "inconclusive" {
			t.Errorf("counters = %+v", comparison)
		}
		if change := onlyChange(t, comparison); change.Kind != "ambiguous" ||
			change.Before != (checkreport.State{Status: "ambiguous"}) || change.After.Status != "over" {
			t.Errorf("change = %+v", change)
		}
	})
	t.Run("another key's new over still certifies", func(t *testing.T) {
		// The ambiguous key stays undecided; an unambiguous key over on its
		// own moves NewOver and the outcome with it.
		before, after := usableReport(), usableReport()
		before.Findings = append(duplicateFindings, withinFinding("G", 5))
		after.Findings = append(duplicateFindings, checkreport.Finding{
			File: testFile, Name: "G", Line: 9, Verdict: "over", Time: checkreport.Time{Growth: "constant"},
		})
		comparison, err := checkreport.Compare(before, after)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Ambiguous != 1 || comparison.NewOver != 1 || comparison.Matched != 1 ||
			comparison.Incomplete != 0 || comparison.Outcome != "new_violations" {
			t.Errorf("counters = %+v", comparison)
		}
		if len(comparison.Changes) != 2 || comparison.Changes[0].Name != "F" || comparison.Changes[0].Kind != "ambiguous" ||
			comparison.Changes[1].Name != "G" || comparison.Changes[1].Kind != "new_over" {
			t.Errorf("changes = %+v", comparison.Changes)
		}
	})
}

func TestCompareIdentityExact(t *testing.T) {
	t.Run("receiver type differs", func(t *testing.T) {
		before, after := usableReport(), usableReport()
		before.Findings = []checkreport.Finding{{File: testFile, Name: "(T).Run", Line: 5, Verdict: "within"}}
		after.Findings = []checkreport.Finding{{File: testFile, Name: "Run", Line: 5, Verdict: "within"}}
		comparison, err := checkreport.Compare(before, after)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Matched != 0 || comparison.Added != 1 || comparison.Removed != 1 {
			t.Fatalf("counters = %+v", comparison)
		}
		if comparison.Changes[0].Name != "(T).Run" || comparison.Changes[0].Kind != "removed" ||
			comparison.Changes[1].Name != "Run" || comparison.Changes[1].Kind != "added" {
			t.Errorf("changes = %+v", comparison.Changes)
		}
	})
	t.Run("file differs", func(t *testing.T) {
		before, after := usableReport(), usableReport()
		before.Findings = []checkreport.Finding{withinFinding(testName, 5)}
		after.Findings = []checkreport.Finding{{File: "b.go", Name: testName, Line: 5, Verdict: "within"}}
		comparison, err := checkreport.Compare(before, after)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Matched != 0 || comparison.Added != 1 || comparison.Removed != 1 ||
			comparison.Outcome != "inconclusive" {
			t.Errorf("counters = %+v", comparison)
		}
	})
	t.Run("no concatenation", func(t *testing.T) {
		// "Sum" and "Inner" never merge into a key called "SumInner".
		before, after := usableReport(), usableReport()
		before.Findings = []checkreport.Finding{withinFinding("Sum", 5), withinFinding("Inner", 9)}
		after.Findings = []checkreport.Finding{withinFinding("SumInner", 5)}
		comparison, err := checkreport.Compare(before, after)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Added != 1 || comparison.Removed != 2 || comparison.Matched != 0 {
			t.Errorf("counters = %+v", comparison)
		}
	})
}

func TestCompareGrowthAndLines(t *testing.T) {
	finding := func(line int, verdict, growth string) checkreport.Finding {
		return checkreport.Finding{
			File: testFile, Name: testName, Line: line, Verdict: verdict,
			Time: checkreport.Time{Growth: growth},
		}
	}
	t.Run("line movement is unchanged", func(t *testing.T) {
		before, after := usableReport(), usableReport()
		before.Findings = []checkreport.Finding{finding(5, "over", "linear")}
		after.Findings = []checkreport.Finding{finding(42, "over", "linear")}
		comparison, err := checkreport.Compare(before, after)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Matched != 1 || comparison.Unchanged != 1 || len(comparison.Changes) != 0 ||
			comparison.Outcome != "no_new_violations" {
			t.Errorf("comparison = %+v", comparison)
		}
	})
	t.Run("growth alone changed", func(t *testing.T) {
		before, after := usableReport(), usableReport()
		before.Findings = []checkreport.Finding{finding(5, "over", "linear")}
		after.Findings = []checkreport.Finding{finding(5, "over", "nested")}
		comparison, err := checkreport.Compare(before, after)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.Unchanged != 0 || comparison.NewOver != 0 || comparison.Resolved != 0 ||
			comparison.Outcome != "no_new_violations" {
			t.Errorf("comparison = %+v", comparison)
		}
		change := onlyChange(t, comparison)
		if change.Kind != "changed" || change.Before.Growth != "linear" || change.After.Growth != "nested" {
			t.Errorf("change = %+v", change)
		}
	})
}

func TestCompareOrderIndependent(t *testing.T) {
	before := usableReport()
	before.Findings = []checkreport.Finding{
		{File: "c.go", Name: "B", Line: 3, Verdict: "within"},
		{File: "a.go", Name: "z", Line: 30, Verdict: "over"},
		{File: "b.go", Name: "A", Line: 3, Verdict: "within"},
		{File: "a.go", Name: "A", Line: 3, Verdict: "within"},
	}
	after := usableReport()
	after.Findings = []checkreport.Finding{
		{File: "a.go", Name: "z", Line: 31, Verdict: "over"},
		{File: "c.go", Name: "C", Line: 9, Verdict: "within"},
		{File: "a.go", Name: "A", Line: 4, Verdict: "over"},
		{File: "b.go", Name: "A", Line: 4, Verdict: "skipped"},
	}
	comparison, err := checkreport.Compare(before, after)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	want := checkreport.Comparison{
		Changes: []checkreport.Change{
			{File: "a.go", Name: "A", Kind: "new_over", Before: checkreport.State{Status: "within", Line: 3}, After: checkreport.State{Status: "over", Line: 4}},
			{File: "b.go", Name: "A", Kind: "changed", Before: checkreport.State{Status: "within", Line: 3}, After: checkreport.State{Status: "skipped", Line: 4}},
			{File: "c.go", Name: "B", Kind: "removed", Before: checkreport.State{Status: "within", Line: 3}, After: checkreport.State{Status: "absent"}},
			{File: "c.go", Name: "C", Kind: "added", Before: checkreport.State{Status: "absent"}, After: checkreport.State{Status: "within", Line: 9}},
		},
		Matched: 3, Unchanged: 1, NewOver: 1, Added: 1, Removed: 1, Incomplete: 2,
		Outcome: "new_violations",
	}
	if !reflect.DeepEqual(comparison, want) {
		t.Errorf("comparison =\n%+v\nwant\n%+v", comparison, want)
	}
	reversed := func(in []checkreport.Finding) []checkreport.Finding {
		out := make([]checkreport.Finding, len(in))
		for i, entry := range in {
			out[len(in)-1-i] = entry
		}
		return out
	}
	reversedBefore, reversedAfter := before, after
	reversedBefore.Findings, reversedAfter.Findings = reversed(before.Findings), reversed(after.Findings)
	again, err := checkreport.Compare(reversedBefore, reversedAfter)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if !reflect.DeepEqual(comparison, again) {
		t.Errorf("reordering input changed the output:\n%+v\n%+v", comparison, again)
	}
}

func TestCompareTypeGapsAndEmpty(t *testing.T) {
	t.Run("empty reports", func(t *testing.T) {
		comparison, err := checkreport.Compare(usableReport(), usableReport())
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if !reflect.DeepEqual(comparison, checkreport.Comparison{Changes: []checkreport.Change{}, Outcome: "inconclusive"}) {
			t.Errorf("comparison = %+v", comparison)
		}
	})
	for _, gaps := range [][2]int{{0, 1}, {1, 0}, {1, 2}} {
		before, after := singleReport("within", 5), singleReport("within", 5)
		before.TypeGaps, after.TypeGaps = gaps[0], gaps[1]
		comparison, err := checkreport.Compare(before, after)
		if err != nil {
			t.Fatal(err)
		}
		if comparison.BeforeTypeGaps != gaps[0] || comparison.AfterTypeGaps != gaps[1] || comparison.Outcome != "inconclusive" {
			t.Errorf("type gaps %v: %+v", gaps, comparison)
		}
	}
	t.Run("new violations outrank gaps", func(t *testing.T) {
		before, after := singleReport("within", 5), singleReport("over", 5)
		before.TypeGaps, after.TypeGaps = 1, 1
		comparison, err := checkreport.Compare(before, after)
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if comparison.NewOver != 1 || comparison.Outcome != "new_violations" {
			t.Errorf("comparison = %+v", comparison)
		}
	})
}

func TestCompareNoMutation(t *testing.T) {
	before := singleReport("over", 5)
	after := singleReport("within", 9)
	encode := func(report checkreport.Report) string {
		data, err := json.Marshal(report)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return string(data)
	}
	beforeBefore, afterBefore := encode(before), encode(after)
	if _, err := checkreport.Compare(before, after); err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if encode(before) != beforeBefore || encode(after) != afterBefore {
		t.Error("Compare modified one of its inputs")
	}
}

func onlyChange(t *testing.T, comparison checkreport.Comparison) checkreport.Change {
	t.Helper()
	if len(comparison.Changes) != 1 {
		t.Fatalf("changes = %+v, want exactly one", comparison.Changes)
	}
	return comparison.Changes[0]
}
