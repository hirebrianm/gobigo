package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// The reconciliation counts every figure before anything is rendered, so these
// tests read the counted result directly: what the report states is these figures
// and the words around them.

// contextFile is the third file the incompatible-input fixture lists in one
// revision only. It supplies context and states nothing, so the run still names
// it and the two file lists differ.
var contextFile = checkreport.File{Path: "/root/pkg/c.go", Selected: false}

// proofSwap lays one capture where the two revisions exchange their proofs: the
// candidate proves the declaration the base did not, and loses the proof of the
// other, so every total stands still while both directions move.
func proofSwap(t *testing.T, root string) {
	t.Helper()
	base := reportJSON(t, []complexityqa.Declaration{known(), unknown()}, fixtureFiles())
	candidate := reportJSON(t, []complexityqa.Declaration{
		{File: fileA, Name: "func Known", Line: 3},
		{File: fileA, Name: "func Unknown", Line: 8, Bound: constantBound()},
	}, fixtureFiles())
	candidateExplain := strings.Replace(strings.Replace(realisticExplain,
		"func Known, line 3: Θ(1)", "func Known, line 3: unknown", 1),
		"func Unknown, line 8: unknown", "func Unknown, line 8: Θ(1)", 1)
	writeCapture(t, root, []string{baseHash}, base, realisticExplain, "3", "0")
	writeCapture(t, root, []string{candidateHash}, candidate, candidateExplain, "3", "0")
}

// restatedTime lays one capture where both revisions render the same conditional
// bound and reach the same verdict, and only the assumption the bound rests on is
// restated.
func restatedTime(t *testing.T, root string) {
	t.Helper()
	explain := strings.Replace(realisticExplain, "func Known, line 3: Θ(1)",
		"func Known, line 3: Θ(1) (conditional)", 1)
	writeCapture(t, root, []string{baseHash},
		reportJSON(t, []complexityqa.Declaration{
			{File: fileA, Name: "func Known", Line: 3, Bound: conditionalBound("the caller keeps its slice")},
			unknown(),
		}, fixtureFiles()), explain, "3", "0")
	writeCapture(t, root, []string{candidateHash},
		reportJSON(t, []complexityqa.Declaration{
			{File: fileA, Name: "func Known", Line: 3, Bound: conditionalBound("the body never appends to it")},
			unknown(),
		}, fixtureFiles()), explain, "3", "0")
}

// measurement states one group's counted figures for one side, or the net between
// the two sides.
func measurement(t *testing.T, doc comparison, group, side string) measurements {
	t.Helper()
	for _, row := range doc.rows {
		if row.group == group && row.side == side {
			return row.figures
		}
	}
	t.Fatalf("the reconciliation counts no %s figures for %s", side, group)
	return nil
}

// counted states one line of a counted table by the population and the movement it
// names.
func counted(t *testing.T, rows []countRow, domain, movement string) countRow {
	t.Helper()
	for _, row := range rows {
		if row.domain == domain && row.movement == movement {
			return row
		}
	}
	t.Fatalf("the reconciliation counts no %s line for %q", movement, domain)
	return countRow{}
}

// TestReconciliationCountsASwapWithoutNetting holds the counted result to a swap
// that leaves every figure of the measurement table unchanged: one declaration
// gains the proof another loses, so every net figure is zero while both directions
// are counted beside one another.
func TestReconciliationCountsASwapWithoutNetting(t *testing.T) {
	root := captureRoot(t)
	proofSwap(t, root)
	doc := mustReconciled(t, root)

	for _, group := range append(slices.Clone(corpusGroups), "all groups") {
		figures := measurement(t, doc, group, "net")
		if moved := slices.ContainsFunc(figures, func(figure int) bool { return figure != 0 }); moved {
			t.Errorf("the net figures for %s do not read as no change: %v", group, figures)
		}
	}
	for _, movement := range []string{"established to unknown", "unknown to established"} {
		row := counted(t, doc.movements, "declaration bound", movement)
		if want := []int{1, 1, 1}; !slices.Equal(row.perGroup, want) || row.total != 3 {
			t.Errorf("the %s movement is %v over %d, want one per group and 3", movement, row.perGroup, row.total)
		}
	}
	for _, movement := range []string{newlySupported, lostMovement} {
		row := counted(t, doc.gross, "declaration bound", movement)
		if want := []int{1, 1, 1}; !slices.Equal(row.perGroup, want) || row.total != 3 {
			t.Errorf("the declaration %s figures are %v over %d, want one per group and 3",
				movement, row.perGroup, row.total)
		}
	}
}

// TestReconciliationCountsARestatedTimeUnderAStillBound holds the counted result
// to a declaration whose whole reported time is restated under a rendered bound
// that stands still: only the time movement is counted.
func TestReconciliationCountsARestatedTimeUnderAStillBound(t *testing.T) {
	root := captureRoot(t)
	restatedTime(t, root)
	doc := mustReconciled(t, root)

	row := counted(t, doc.movements, "declaration reported time", "reported time changed")
	if want := []int{1, 1, 1}; !slices.Equal(row.perGroup, want) || row.total != 3 {
		t.Errorf("the restated time is counted %v over %d, want one per group and 3", row.perGroup, row.total)
	}
	if len(doc.movements) != 1 {
		t.Errorf("the reconciliation counts %v although only the reported time moved", doc.movements)
	}
	for _, movement := range []string{newlySupported, lostMovement} {
		if row := counted(t, doc.gross, "declaration bound", movement); row.total != 0 {
			t.Errorf("the declaration %s figure is %d although the bound stood still", movement, row.total)
		}
	}
}

// TestReconciliationRefusesIncompatibleInputBeforeOutput holds the command to
// producing nothing at all over evidence that is not one input measured twice: the
// two revisions listed different files, so no figure is counted and no report is
// written.
func TestReconciliationRefusesIncompatibleInputBeforeOutput(t *testing.T) {
	root := captureRoot(t)
	valid := []complexityqa.Declaration{known(), unknown()}
	writeCapture(t, root, []string{baseHash}, reportJSON(t, valid, fixtureFiles()), realisticExplain, "3", "0")
	files := append(fixtureFiles(), contextFile)
	writeCapture(t, root, []string{candidateHash}, reportJSON(t, valid, files),
		strings.Replace(realisticExplain, "  "+fileB+"\n", "  "+fileB+"\n  "+contextFile.Path+"\n", 1),
		"3", "0")
	var out bytes.Buffer
	err := run([]string{root, baseHash, candidateHash, corpusHash, baselineGo, baselinePlatform}, &out)
	if err == nil {
		t.Fatal("the command reconciled two revisions that measured different files")
	}
	if !strings.Contains(err.Error(), "did not measure the same input") {
		t.Errorf("run = %v, want a mention of %q", err, "did not measure the same input")
	}
	if out.Len() != 0 {
		t.Errorf("the command wrote %q over evidence it refused", out.String())
	}
}
