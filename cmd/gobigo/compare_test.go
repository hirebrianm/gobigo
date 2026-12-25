package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// These tests cover compare end to end: every report below is the real JSON
// output of a check --json run over a real source file in a temporary
// workspace, and every expectation is what that comparison states. Nothing here
// hand-builds a report, so the CLI is exercised on the documents it is meant to
// read.

// compareV1 is the older revision: one established constant and one traversal
// the constant budget proves over.
const compareV1 = `package demo

// Answer returns a constant.
func Answer() int {
	return 42
}

// Sum adds a slice.
func Sum(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}
`

// compareMoved is compareV1 with the same two declarations, in the same order,
// with the same bodies and the same bounds, pushed further down the file by
// prose: the physical lines move and no result changes.
const compareMoved = `package demo

// Answer returns a constant.
func Answer() int {
	return 42
}

// Sum adds a slice. The lines of prose below push the declaration down the file
// without changing what it does, what it returns, or how it is bounded.
//
// The bound is the same one traversal of the whole slice it always was, so the
// constant budget still proves it over, and the declaration keeps its name.
func Sum(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}
`

// compareV2 repairs Sum, which now touches one element, and adds Extra, a new
// traversal the budget proves over.
const compareV2 = `package demo

// Answer returns a constant.
func Answer() int {
	return 42
}

// Sum returns one element.
func Sum(values []int) int {
	return values[0]
}

// Extra scans a slice.
func Extra(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}
`

// compareDropped is compareV1 with Sum gone entirely: the key leaves the report
// and its result is lost with it.
const compareDropped = `package demo

// Answer returns a constant.
func Answer() int {
	return 42
}
`

// compareExcluded keeps Sum and excludes it whole by a directive, so the key is
// still carried and still states no whole verdict.
const compareExcluded = `package demo

// Answer returns a constant.
func Answer() int {
	return 42
}

// Sum adds a slice.
//
//gobigo:skip-check the export contract requires the full traversal
func Sum(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}
`

// pkgOpaque is the one declaration neither package revision changes: it runs a
// callback whose cost nothing can establish, so both reports carry it without
// a conclusive verdict.
const pkgOpaque = `package demo

// Opaque runs a callback the rules cannot bound.
func Opaque(f func()) {
	f()
}
`

// pkgTotalFixed is the older revision of the second package file: Total
// returns a fixed cost, well within the constant budget.
const pkgTotalFixed = `package demo

// Total returns a fixed cost.
func Total(values []int) int {
	return 0
}
`

// pkgTotalSum is the newer revision: the same name and file, now an
// established traversal the constant budget proves over.
const pkgTotalSum = `package demo

// Total sums a slice.
func Total(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}
`

// compareOpacity, compareWrap and compareTwice are declarations the constant
// budget cannot place. The --protect-proven fixtures add them to the existing
// compareV1 and compareExcluded heads: proofs beside unknowns, the shape the
// flag exists for.
const compareOpacity = `
// Opacity runs a callback the rules cannot bound.
func Opacity(f func()) {
	f()
}
`

const compareWrap = `
// Wrap returns the result of a callback.
func Wrap(f func() int) int {
	return f()
}
`

const compareTwice = `
// Twice runs a callback twice.
func Twice(f func()) {
	f()
	f()
}
`

// compareMixed keeps all three unknowns beside the compareV1 proofs. A plain
// comparison of the pair is inconclusive on the strength of the three, which
// is the run the flag is meant to make reviewable.
const compareMixed = compareV1 + compareOpacity + compareWrap + compareTwice

// compareMixedTrimmed drops Wrap and Twice, two unprotected unknowns. An
// unprotected unknown may disappear without costing a proof.
const compareMixedTrimmed = compareV1 + compareOpacity

// compareMixedSkipped excludes the over-budget proof whole, so that proof is
// lost, and drops Wrap, an unprotected unknown. Both losses are stated, and
// only the first one costs the run.
const compareMixedSkipped = compareExcluded + compareOpacity + compareTwice

// compareMixedReplaced drops the over-budget proof and adds a new declaration
// the budget proves over, so one run carries a lost proof and a violation.
const compareMixedReplaced = `package demo

// Answer returns a constant.
func Answer() int {
	return 42
}

// Extra scans a slice, which the constant budget proves over.
func Extra(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}
` + compareOpacity + compareWrap + compareTwice

// scanSwitch is the older revision of one declaration: Valid selects a bool from
// a fixed list of string cases, which the rules prove constant, beside one
// declaration nothing bounds.
const scanSwitch = `package demo

// Valid accepts a fixed list of names.
func Valid(s string) bool {
	switch s {
	case "ascii", "plain":
		return true
	}
	return false
}

// Opaque runs a callback the rules cannot bound.
func Opaque(f func()) {
	f()
}
`

// scanValidation is the newer revision: the same name, file and signature, now a
// complete validation scan the rules prove linear in the input's byte length.
const scanValidation = `package demo

// Valid rejects control runes and the delete rune.
func Valid(s string) bool {
	ok := true
	for _, r := range s {
		if r < ' ' || r == 127 {
			ok = false
		}
	}
	return ok
}

// Opaque runs a callback the rules cannot bound.
func Opaque(f func()) {
	f()
}
`

// parseSwitch is the older revision of one parser signature: Parse selects a
// named enum constant from a fixed list of string cases, which the rules prove
// constant and the budget accepts.
const parseSwitch = `package demo

type Kind uint8

const Invalid Kind = 0

const Ping Kind = 1

// Parse selects one kind from a fixed list of words.
func Parse(s string) Kind {
	switch s {
	case "ping":
		return Ping
	default:
		return Invalid
	}
}
`

// parseValidatedSwitch is the newer revision: the same name, file and signature,
// now preceded by the complete validation scan and its negative guard, which the
// rules prove linear and the constant budget proves over.
const parseValidatedSwitch = `package demo

type Kind uint8

const Invalid Kind = 0

const Ping Kind = 1

// Parse rejects control runes and the delete rune before it selects one kind.
func Parse(s string) Kind {
	ok := true
	for _, r := range s {
		if r < ' ' || r == 127 {
			ok = false
		}
	}
	if !ok {
		return Invalid
	}
	switch s {
	case "ping":
		return Ping
	default:
		return Invalid
	}
}
`

// stmtGuardBaseline is the statement-over regression's baseline: one
// established constant, the single proof the protected comparisons retain.
const stmtGuardBaseline = `package demo

// OK returns x.
func OK(x int) int {
	return x
}
`

// stmtGuardSum is the partially checked Sum the newer revisions append: the
// directive exempts the initializer, so the assessed statements are the loop
// and the return, and the budget proves the loop over. The over lives only in
// the statement tally, never in a whole verdict, which is what let a protected
// comparison exit 0 on this pair.
const stmtGuardSum = `
// Sum adds a slice.
func Sum(xs []int) int {

	//gobigo:skip-check the initializer is exempt
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum
}
`

// stmtGuardExtra is the new whole-declaration violation the both revision
// appends on top of stmtGuardSum, so the proved violation must win with exit
// 2 while the tally caution still stands.
const stmtGuardExtra = `
// Extra scans a slice.
func Extra(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}
`

// stmtGuardZero is the no-over partial control the clean revision appends: an
// exempt initializer beside an assessed constant, so the newer report stays
// partial without a single over-budget statement.
const stmtGuardZero = `
// Zero returns a constant past an exempt initializer.
func Zero(n int) int {

	//gobigo:skip-check the initializer is exempt
	total := 0
	return total
}
`

// scanEditHead is the part all three revisions of the invisible-edit regression
// share: one proved declaration and the callback the analysis cannot bound.
// Work calls that callback, so Work stays inconclusive.
const scanEditHead = `package demo

// Inc adds one.
func Inc(x int) int {
	return x + 1
}

// hook is callback work no rule can bound.
var hook func()
`

// scanEditZero is the baseline Work: the callback and a constant.
const scanEditZero = `
// Work returns zero after the callback.
func Work(xs []int) int {
	hook()
	return 0
}
`

// scanEditInline is the second Work: the same callback, then a traversal of xs
// inside Work's own body.
const scanEditInline = `
// Work sums a slice after the callback.
func Work(xs []int) int {
	hook()
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum
}
`

// scanEditHelper is the third Work: it keeps the callback and delegates the same
// traversal to Total, which that revision adds.
const scanEditHelper = `
// Work returns a helper's total after the callback.
func Work(xs []int) int {
	hook()
	return Total(xs)
}

// Total sums a slice.
func Total(xs []int) int {
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum
}
`

// pkgContextClean supplies a well-typed declaration in an unselected sibling.
const pkgContextClean = `package demo

// X is a clean sibling declaration.
var X int = 1
`

// pkgContextGapped deliberately tries to initialize an int with a string.
const pkgContextGapped = `package demo

// X cannot hold a string.
var X int = "bad"
`

// revision writes source to one file of the workspace, runs a constant-budget
// check over that file, and saves the JSON report under name in the workspace
// root. It returns the check's own exit status, which is 0, 2 or 3 for every
// report a comparison accepts.
func revision(t *testing.T, root, name, file, source string) int {
	t.Helper()
	write(t, filepath.Join(root, file), source)
	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, file)
	if code != exitSuccess && code != checkNeedsImprovement && code != checkInconclusive {
		t.Fatalf("check --json %s: code=%d stderr=%q", file, code, stderr)
	}
	write(t, filepath.Join(root, name), stdout)
	return code
}

// readReport reads one saved report back, so a test can prove its two sides
// really are different documents.
func readReport(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

// packageRevision rewrites the two package demo files with the given total.go
// source, runs a constant-budget package check over both, and saves the JSON
// report under name in the workspace root. It returns the check's own exit
// status, which is 0, 2 or 3 for every report a comparison accepts.
func packageRevision(t *testing.T, root, name, total string) int {
	t.Helper()
	write(t, filepath.Join(root, "opaque.go"), pkgOpaque)
	write(t, filepath.Join(root, "total.go"), total)
	stdout, stderr, code := execute(t, "check", "--json", "--package",
		"--max-time="+budgetToken, "opaque.go", "total.go")
	if code != exitSuccess && code != checkNeedsImprovement && code != checkInconclusive {
		t.Fatalf("check --json --package: code=%d stderr=%q", code, stderr)
	}
	write(t, filepath.Join(root, name), stdout)
	return code
}

func TestCompareHelp(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	before := snapshotTree(t, root)

	// The last case names a report that does not exist, so a run that printed the
	// help only after reading its arguments would fail here.
	for _, args := range [][]string{
		{"compare", "--help"},
		{"compare", "-h"},
		{"compare", "--help", "missing.json"},
	} {
		stdout, stderr, code := execute(t, args...)
		if code != exitSuccess || stderr != "" || stdout != compareUsage() {
			t.Errorf("%v: code=%d stderr=%q usage=%t", args, code, stderr, stdout == compareUsage())
		}
		for _, want := range []string{
			"gobigo compare [--protect-proven] BEFORE.json AFTER.json",
			// How the reports are made, and what the two must have in common.
			"gobigo check --json --max-time=constant TARGET... > before.json",
			"gobigo check --json --max-time=constant TARGET... > after.json",
			"same mode",
			"same targets",
			"gobigo.check/v1",
			// Duplicate and skip handling.
			"ambiguous",
			"Duplicate names",
			"Reports from check exits 0, 2 and 3",
			"partial declarations",
			"Skipped",
			"missing evidence",
			"receiver type included",
			// The flag's scope, stated without a wider claim.
			"requires a conclusive verdict for every baseline proof",
			// Flags and statuses.
			"-h, --help",
			"--protect-proven",
			"--",
			"Discard output on exit 1",
			"Exit status:",
			"0 no new violations",
			"1 operational failure",
			"2 new violations, which outrank every inconclusive result",
			"3 inconclusive",
			"a baseline proof lost or absent",
			// The command reads reports only.
			"never reads Go source",
		} {
			if !strings.Contains(flatten(stdout), want) {
				t.Errorf("compare help does not mention %q", want)
			}
		}
		// The guide stays short enough to read: it is a guide, not a manual.
		if lines := strings.Count(strings.TrimRight(stdout, "\n"), "\n") + 1; lines > 40 {
			t.Errorf("compare help is %d lines, want a short guide", lines)
		}
	}
	// The command is listed at the top level too.
	if !strings.Contains(usage, "gobigo compare [--protect-proven] BEFORE.json AFTER.json") {
		t.Error("the top-level usage does not list compare")
	}
	requireTreeUnchanged(t, root, before)
}

func TestCompareIdenticalReports(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	revision(t, root, "before.json", "demo.go", compareV1)
	revision(t, root, "after.json", "demo.go", compareV1)
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "compare", "before.json", "after.json")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"Constant budget comparison",
		"mode: file",
		"before: before.json",
		"after: after.json",
		"Changes: none",
		"2 matched, 2 of them unchanged",
		"0 added", "0 removed", "0 ambiguous", "0 incomplete",
		"0 new over budget", "0 resolved", "0 type gaps before, 0 after",
		"outcome: no new violations",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}
	// An unchanged report carries no change lines, and the prose disclaims any
	// wider claim than the two documents support.
	if strings.Contains(flat, "func Sum") {
		t.Errorf("an identical pair reported a change:\n%s", stdout)
	}
	if !strings.Contains(flat, "Scope: saved reports only") {
		t.Errorf("the report does not bound its own scope:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCompareMovedLinesAreUnchanged(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	revision(t, root, "before.json", "demo.go", compareV1)
	revision(t, root, "after.json", "demo.go", compareMoved)
	// The two sides must really differ, or this would prove nothing about moving.
	if readReport(t, root, "before.json") == readReport(t, root, "after.json") {
		t.Fatal("the two revisions produced the same report, so no line moved")
	}
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "compare", "before.json", "after.json")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"2 matched, 2 of them unchanged",
		"Changes: none",
		"0 new over budget",
		"0 resolved",
		"0 incomplete",
		"outcome: no new violations",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}
	// The traversal is still over the budget on both sides, so it is an existing
	// violation and not a new one, and the comparison says neither more nor less.
	if strings.Contains(flat, "func Sum") {
		t.Errorf("a declaration that only moved was reported as changed:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCompareResolvedAndNewOver(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	revision(t, root, "before.json", "demo.go", compareV1)
	revision(t, root, "after.json", "demo.go", compareV2)
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "compare", "before.json", "after.json")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"demo.go: func Sum,",
		"resolved, over/linear → within/constant",
		"demo.go: func Extra, line - → line",
		"new violation, absent → over/linear",
		"2 matched, 1 of them unchanged",
		"1 added",
		"1 new over budget",
		"1 resolved",
		"outcome: new violations",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}
	// The repaired declaration is stated apart from the new one, and the new
	// declaration is stated as both added and over budget.
	if !strings.Contains(flat, "line - → line") {
		t.Errorf("a declaration absent from the older report states no old line:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCompareLossOfCoverage(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	revision(t, root, "before.json", "demo.go", compareV1)
	revision(t, root, "dropped.json", "demo.go", compareDropped)
	revision(t, root, "excluded.json", "demo.go", compareExcluded)
	before := snapshotTree(t, root)

	cases := []struct {
		name  string
		after string
		want  []string
	}{
		{
			name:  "dropped",
			after: "dropped.json",
			want: []string{
				"demo.go: func Sum, line",
				"removed, over/linear → absent",
				"1 removed",
				"1 incomplete",
				"0 resolved",
				"Removed declarations count as incomplete",
				"outcome: inconclusive",
			},
		},
		{
			name:  "excluded",
			after: "excluded.json",
			want: []string{
				"demo.go: func Sum,",
				"changed, over/linear → skipped",
				"0 removed",
				"1 incomplete",
				"0 resolved",
				"Some declarations lack a conclusive verdict",
				"outcome: inconclusive",
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stdout, stderr, code := execute(t, "compare", "before.json", testCase.after)
			if code != checkInconclusive {
				t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
			}
			flat := flatten(stdout)
			for _, want := range testCase.want {
				if !strings.Contains(flat, want) {
					t.Errorf("the report does not state %q:\n%s", want, stdout)
				}
			}
		})
	}
	requireTreeUnchanged(t, root, before)
}

// TestComparePackageRegression compares two real package-mode reports that
// carry one established and one undecided declaration: the undecided one keeps
// both self-comparisons inconclusive, and a new traversal is the only new
// violation even while the comparison stays incomplete.
func TestComparePackageRegression(t *testing.T) {
	root := workspace(t, map[string]string{
		"opaque.go": pkgOpaque,
		"total.go":  pkgTotalFixed,
	})
	if code := packageRevision(t, root, "before.json", pkgTotalFixed); code != checkInconclusive {
		t.Fatalf("baseline check: code=%d, want %d", code, checkInconclusive)
	}
	if code := packageRevision(t, root, "after.json", pkgTotalSum); code != checkNeedsImprovement {
		t.Fatalf("after check: code=%d, want %d", code, checkNeedsImprovement)
	}
	before := snapshotTree(t, root)

	// A report against itself is never a success while anything is undecided.
	stdout, stderr, code := execute(t, "compare", "before.json", "before.json")
	if code != checkInconclusive {
		t.Fatalf("baseline vs itself: code=%d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"mode: package",
		"2 matched, 2 of them unchanged",
		"1 incomplete",
		"0 new over budget",
		"Some declarations lack a conclusive verdict in one or both reports.",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}

	// The new traversal exceeds the budget even though Opaque remains inconclusive.
	stdout, stderr, code = execute(t, "compare", "before.json", "after.json")
	if code != checkNeedsImprovement {
		t.Fatalf("before vs after: code=%d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
	}
	flat = flatten(stdout)
	for _, want := range []string{
		"mode: package",
		"total.go: func Total,",
		"new violation, within/constant → over/linear",
		"2 matched, 1 of them unchanged",
		"0 added", "0 removed", "0 ambiguous",
		"1 incomplete",
		"1 new over budget",
		"0 resolved",
		"Some declarations lack a conclusive verdict in one or both reports.",
		"outcome: new violations",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(flat, "func Opaque") {
		t.Errorf("the unchanged undecided declaration was reported as changed:\n%s", stdout)
	}

	// The over Total now carries on both sides is an existing violation, not a
	// new one, and the undecided declaration still keeps the run inconclusive.
	stdout, stderr, code = execute(t, "compare", "after.json", "after.json")
	if code != checkInconclusive {
		t.Fatalf("after vs itself: code=%d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat = flatten(stdout)
	for _, want := range []string{
		"2 matched, 2 of them unchanged",
		"1 incomplete",
		"0 new over budget",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}

	// compare reads the saved reports and nothing else.
	requireTreeUnchanged(t, root, before)
}

// TestComparePackageUnselectedTypeGap isolates a gap in an unselected file.
// It prevents a pass even when every selected declaration has a verdict.
// A proven violation in the selected file still takes precedence.
func TestComparePackageUnselectedTypeGap(t *testing.T) {
	root := workspace(t, map[string]string{
		"total.go":   pkgTotalFixed,
		"context.go": pkgContextClean,
	})

	// save rewrites the two stable package files, runs one package check over the
	// selected total.go alone, and saves and decodes the report under name.
	save := func(name, sibling, total string, want int) checkreport.Report {
		t.Helper()
		write(t, filepath.Join(root, "context.go"), sibling)
		write(t, filepath.Join(root, "total.go"), total)
		stdout, stderr, code := execute(t, "check", "--json", "--package",
			"--max-time="+budgetToken, "total.go")
		if code != want {
			t.Fatalf("check --json --package %s: code=%d, want %d (stderr %q)", name, code, want, stderr)
		}
		write(t, filepath.Join(root, name), stdout)
		return decodeCheckJSON(t, stdout)
	}
	clean := save("clean-fixed.json", pkgContextClean, pkgTotalFixed, exitSuccess)
	gapped := save("gapped-fixed.json", pkgContextGapped, pkgTotalFixed, checkInconclusive)
	over := save("gapped-sum.json", pkgContextGapped, pkgTotalSum, checkNeedsImprovement)

	// The gap is the unselected sibling's alone: the clean run carries none, each
	// gapped run carries one, and in each gapped report the flagged file is the
	// unselected context.go while the selected total.go is clean.
	if clean.TypeGaps != 0 || gapped.TypeGaps != 1 || over.TypeGaps != 1 {
		t.Errorf("type_gaps = %d, %d and %d, want 0, 1 and 1",
			clean.TypeGaps, gapped.TypeGaps, over.TypeGaps)
	}
	for name, doc := range map[string]checkreport.Report{"gapped fixed": gapped, "gapped sum": over} {
		files := filesByPath(doc)
		sibling, ok := files["context.go"]
		if !ok {
			t.Fatalf("the %s report does not list the sibling context file", name)
		}
		if sibling.Selected || !sibling.TypeGap {
			t.Errorf("the %s context.go entry = %+v, want the unselected file that carries the gap", name, sibling)
		}
		if selected := files["total.go"]; !selected.Selected || selected.TypeGap {
			t.Errorf("the %s total.go entry = %+v, want the selected file that does not", name, selected)
		}
	}

	before := snapshotTree(t, root)

	// Each fixed-cost direction matches the one conclusive declaration unchanged,
	// states no change, and stays inconclusive on the strength of the gap alone.
	cases := []struct {
		before, after string
		gaps          string
	}{
		{"clean-fixed.json", "gapped-fixed.json", "0 type gaps before, 1 after"},
		{"gapped-fixed.json", "clean-fixed.json", "1 type gaps before, 0 after"},
	}
	for _, testCase := range cases {
		stdout, stderr, code := execute(t, "compare", testCase.before, testCase.after)
		if code != checkInconclusive {
			t.Fatalf("compare %s %s: code=%d, want %d (stderr %q)",
				testCase.before, testCase.after, code, checkInconclusive, stderr)
		}
		flat := flatten(stdout)
		for _, want := range []string{
			"mode: package",
			"Changes: none",
			"1 matched, 1 of them unchanged",
			"0 added", "0 removed", "0 ambiguous", "0 incomplete",
			"0 new over budget", "0 resolved",
			testCase.gaps,
			"Type-checking gaps limit the comparison.",
			"outcome: inconclusive",
		} {
			if !strings.Contains(flat, want) {
				t.Errorf("compare %s %s does not state %q:\n%s",
					testCase.before, testCase.after, want, stdout)
			}
		}
	}

	// The same gap now carries a real crossing: the selected declaration is over
	// on one side, the single new violation is attributed to it, and the gap
	// caution stands with the new-violations outcome.
	stdout, stderr, code := execute(t, "compare", "clean-fixed.json", "gapped-sum.json")
	if code != checkNeedsImprovement {
		t.Fatalf("compare clean-fixed.json gapped-sum.json: code=%d, want %d (stderr %q)",
			code, checkNeedsImprovement, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"total.go: func Total,",
		"new violation, within/constant → over/linear",
		"1 matched, 0 of them unchanged",
		"0 incomplete",
		"1 new over budget",
		"0 type gaps before, 1 after",
		"Type-checking gaps limit the comparison.",
		"outcome: new violations",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}

	// The listing is a statement about the two reports, not a verdict of its own:
	// under --protect-proven the proved violation still wins, and the gap file is
	// named beside it instead of replacing it.
	stdout, stderr, code = execute(t, "compare", "--protect-proven", "clean-fixed.json", "gapped-sum.json")
	if code != checkNeedsImprovement {
		t.Fatalf("compare --protect-proven clean-fixed.json gapped-sum.json: code=%d, want %d (stderr %q)",
			code, checkNeedsImprovement, stderr)
	}
	flat = flatten(stdout)
	for _, want := range []string{
		"1 of 1 baseline proofs retained, 0 lost",
		"1 new over budget",
		"Files with a type gap: after: context.go (context)",
		"outcome: new violations",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the protected report does not state %q:\n%s", want, stdout)
		}
	}

	// compare reads the saved reports and nothing else.
	requireTreeUnchanged(t, root, before)
}

// TestCompareProtectProvenUnselectedConstantKind covers a proof an unselected
// file costs: the sibling's Passes stops being a constant while keeping the same
// count, so neither loop that reads it holds a verdict any more, and the
// protected comparison retains the one untouched proof and marks the two losses.
func TestCompareProtectProvenUnselectedConstantKind(t *testing.T) {
	const loops = `package demo

// Fixed counts down from the fixed pass count.
func Fixed() int {
	total := 0
	for i := Passes; i > 0; i-- {
		total += i
	}
	return total
}

// Repeated scans xs once per pass.
func Repeated(xs []int) int {
	total := 0
	for i := Passes; i > 0; i-- {
		total += sum(xs)
	}
	return total
}

// sum adds a slice.
func sum(items []int) int {
	s := 0
	for _, v := range items {
		s += v
	}
	return s
}
`

	// passes.go is the unselected sibling both loops read; passesVariable keeps the
	// declaration and the count and gives up only the word that made it a constant.
	const passes = `package demo

// Passes is the count both loops in loops.go run.
const Passes = 2
`

	const passesVariable = `package demo

// Passes is the count both loops in loops.go run.
var Passes = 2
`

	root := workspace(t, map[string]string{"loops.go": loops, "passes.go": passes})

	// save rewrites the sibling, runs one package check over the selected loops.go
	// alone, and saves and decodes the report under name.
	save := func(name, sibling string) checkreport.Report {
		t.Helper()
		write(t, filepath.Join(root, "passes.go"), sibling)
		stdout, stderr, code := execute(t, "check", "--json", "--package",
			"--max-time="+budgetToken, "loops.go")
		if code != checkNeedsImprovement || stderr != "" {
			t.Fatalf("check --json --package %s: code=%d, want %d (stderr %q)",
				name, code, checkNeedsImprovement, stderr)
		}
		write(t, filepath.Join(root, name), stdout)
		return decodeCheckJSON(t, stdout)
	}
	baseline := save("before.json", passes)
	changed := save("after.json", passesVariable)

	// Each report lists exactly loops.go and the unselected sibling, with no type
	// gap in either. Both runs are decided by the same over, the sum: while Passes
	// is a constant both loops hold a verdict as well, the one word later only
	// the sum does.
	for _, testCase := range []struct {
		name  string
		doc   checkreport.Report
		wants [][2]string
	}{
		{"const Passes", baseline, [][2]string{
			{"func Fixed", "within/constant"},
			{"func Repeated", "over/linear"},
			{"func sum", "over/linear"},
		}},
		{"var Passes", changed, [][2]string{
			{"func Fixed", "inconclusive/unknown"},
			{"func Repeated", "inconclusive/unknown"},
			{"func sum", "over/linear"},
		}},
	} {
		if testCase.doc.TypeGaps != 0 {
			t.Errorf("the %s report carries %d type gaps, want none", testCase.name, testCase.doc.TypeGaps)
		}
		files := filesByPath(testCase.doc)
		if len(files) != 2 {
			t.Fatalf("the %s report lists %d files, want loops.go and passes.go", testCase.name, len(files))
		}
		sibling, ok := files["passes.go"]
		if !ok || sibling.Selected || sibling.TypeGap {
			t.Errorf("the %s report lists passes.go as %+v (listed: %t), want unselected with no gap",
				testCase.name, sibling, ok)
		}
		selected, ok := files["loops.go"]
		if !ok || !selected.Selected || selected.TypeGap {
			t.Errorf("the %s report lists loops.go as %+v (listed: %t), want selected with no gap",
				testCase.name, selected, ok)
		}
		found := findingsByName(t, testCase.doc, []string{"func Fixed", "func Repeated", "func sum"})
		for _, want := range testCase.wants {
			if got := found[want[0]].Verdict + "/" + found[want[0]].Time.Growth; got != want[1] {
				t.Errorf("%s: %s = %q, want %q", testCase.name, want[0], got, want[1])
			}
		}
	}

	before := snapshotTree(t, root)

	// The protected comparison retains the one proof the edit cannot reach and
	// marks exactly the two losses; the baseline against itself changes nothing.
	for _, testCase := range []struct {
		name   string
		after  string
		want   int
		proofs string
		lost   []string
		wants  []string
	}{
		{
			name:   "lost",
			after:  "after.json",
			want:   checkInconclusive,
			proofs: "1 of 3 baseline proofs retained, 2 lost",
			lost:   []string{"loops.go: func Fixed,", "loops.go: func Repeated,"},
			wants: []string{
				"2 lost baseline proofs.",
				"3 matched, 1 of them unchanged",
				"2 incomplete",
				"0 added", "0 removed", "0 ambiguous", "0 resolved",
				"0 new over budget", "0 type gaps before, 0 after",
				"outcome: inconclusive",
			},
		},
		{
			name:   "self",
			after:  "before.json",
			want:   exitSuccess,
			proofs: "3 of 3 baseline proofs retained, 0 lost",
			wants: []string{
				"Changes: none",
				"3 matched, 3 of them unchanged",
				"0 incomplete", "0 new over budget",
				"outcome: no new violations",
			},
		},
	} {
		stdout, stderr, code := execute(t, "compare", "--protect-proven", "before.json", testCase.after)
		if code != testCase.want {
			t.Fatalf("%s: compare --protect-proven: code=%d, want %d (stderr %q)",
				testCase.name, code, testCase.want, stderr)
		}
		if stderr != "" {
			t.Errorf("%s: the protected comparison wrote to stderr: %q", testCase.name, stderr)
		}
		flat := flatten(stdout)
		for _, want := range append([]string{"mode: package", testCase.proofs}, testCase.wants...) {
			if !strings.Contains(flat, want) {
				t.Errorf("%s: the report does not state %q:\n%s", testCase.name, want, stdout)
			}
		}
		if strings.Contains(flat, "Files with a type gap") {
			t.Errorf("%s: a gapless pair lists a gap file:\n%s", testCase.name, stdout)
		}
		var marked []string
		for _, line := range strings.Split(stdout, "\n") {
			if strings.HasSuffix(line, lostProofMarker) {
				marked = append(marked, strings.TrimSpace(line))
			}
		}
		if len(marked) != len(testCase.lost) {
			t.Fatalf("%s: the report marks %d changes, want %v:\n%s",
				testCase.name, len(marked), testCase.lost, stdout)
		}
		for index, want := range testCase.lost {
			if !strings.HasPrefix(marked[index], want) {
				t.Errorf("%s: marked change %d = %q, want it to state %q", testCase.name, index, marked[index], want)
			}
		}
	}

	// compare reads the saved reports and nothing else.
	requireTreeUnchanged(t, root, before)
}

func TestCompareRefusesUnusableReports(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	revision(t, root, "before.json", "demo.go", compareV1)
	write(t, filepath.Join(root, "pkg", "inner.go"), compareDropped)

	// A report of no budget and one in package mode both decode and neither is
	// comparable with a file-mode constant-budget report.
	stdout, _, code := execute(t, "check", "--json", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("bare check: code=%d, want the inconclusive status a report without a budget carries", code)
	}
	write(t, filepath.Join(root, "nobudget.json"), stdout)
	stdout, _, code = execute(t, "check", "--json", "--package", "--max-time="+budgetToken, "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("package check: code=%d, want the violation the file-mode check found", code)
	}
	write(t, filepath.Join(root, "package.json"), stdout)

	write(t, filepath.Join(root, "corrupt.json"), "not a report at all\n")
	write(t, filepath.Join(root, "truncated.json"), readReport(t, root, "before.json")[:40])
	write(t, filepath.Join(root, "other-schema.json"), `{"schema":"gobigo.check/v2"}`)
	before := snapshotTree(t, root)

	cases := [][]string{
		{"missing.json", "before.json"},
		{"before.json", "pkg"},
		{"before.json", "nobudget.json"},
		{"before.json", "package.json"},
		{"corrupt.json", "before.json"},
		{"truncated.json", "before.json"},
		{"other-schema.json", "before.json"},
	}
	for _, args := range cases {
		stdout, stderr, code := execute(t, append([]string{"compare"}, args...)...)
		if code != exitFailure || stdout != "" || stderr == "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want a refusal on stderr only",
				args, code, stdout, stderr)
		}
	}
	requireTreeUnchanged(t, root, before)
}

func TestCompareOptions(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	revision(t, root, "before.json", "demo.go", compareV1)
	revision(t, root, "after.json", "demo.go", compareV2)
	// The same two reports under other names: a leading dash, no useful
	// extension, and the flag's own spelling. Names are ordinary files
	// whatever they are spelled.
	write(t, filepath.Join(root, "-weird.json"), readReport(t, root, "before.json"))
	write(t, filepath.Join(root, "before.txt"), readReport(t, root, "before.json"))
	write(t, filepath.Join(root, protectFlag), readReport(t, root, "before.json"))
	before := snapshotTree(t, root)

	accepted := [][]string{
		{"before.json", "after.json"},
		{"--", "before.json", "after.json"},
		{"--", "-weird.json", "after.json"},
		{"before.txt", "after.json"},
		// The one flag is taken before -- and never changes the two names.
		{"--protect-proven", "before.json", "after.json"},
		{"--protect-proven", "--", "before.json", "after.json"},
		{"--protect-proven", "--", protectFlag, "after.json"},
	}
	for _, args := range accepted {
		_, stderr, code := execute(t, append([]string{"compare"}, args...)...)
		if code != checkNeedsImprovement || stderr != "" {
			t.Errorf("%v: code=%d stderr=%q, want the comparison to run", args, code, stderr)
		}
	}

	refused := [][]string{
		{"--json", "before.json", "after.json"},
		{"--json=x", "before.json", "after.json"},
		{"-x", "before.json", "after.json"},
		{"--max-time=constant", "before.json", "after.json"},
		{"before.json"},
		{"before.json", "after.json", "before.json"},
		{""},
		{"before.json", ""},
		{"--", "before.json", ""},
		// The flag is never repeated and never given a value, and only --
		// makes a later spelling a name; three names are still too many.
		{"--protect-proven", "--protect-proven", "before.json", "after.json"},
		{"--protect-proven=x", "before.json", "after.json"},
		{"--protect-proven", "before.json"},
		{"--", "before.json", "--protect-proven", "after.json"},
	}
	for _, args := range refused {
		stdout, stderr, code := execute(t, append([]string{"compare"}, args...)...)
		if code != exitFailure || stdout != "" || stderr == "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want a refusal on stderr only",
				args, code, stdout, stderr)
		}
	}
	// A duplicated flag is refused before anything is read, so the diagnostic
	// names the flag rather than the pair of reports.
	_, stderr, code := execute(t, "compare", "--protect-proven", "--protect-proven", "before.json", "after.json")
	if code != exitFailure || !strings.Contains(stderr, "more than once") {
		t.Errorf("duplicated flag: code=%d stderr=%q, want a refusal that names the flag", code, stderr)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCompareProtectProven covers the flag end to end over real reports: the
// scope it states, the losses it refuses to look past, and the priority a
// proved violation keeps.
func TestCompareProtectProven(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareMixed})
	revision(t, root, "before.json", "demo.go", compareMixed)
	revision(t, root, "after.json", "demo.go", compareMixed)
	revision(t, root, "trimmed.json", "demo.go", compareMixedTrimmed)
	revision(t, root, "skipped.json", "demo.go", compareMixedSkipped)
	revision(t, root, "replaced.json", "demo.go", compareMixedReplaced)
	revision(t, root, "opaque.json", "demo.go", pkgOpaque)
	revision(t, root, "opaque-again.json", "demo.go", pkgOpaque)
	revision(t, root, "constant.json", "demo.go", compareDropped)
	before := snapshotTree(t, root)

	// The three undecided declarations keep the plain comparison inconclusive,
	// and the plain report never states the protected scope.
	stdout, stderr, code := execute(t, "compare", "before.json", "after.json")
	if code != checkInconclusive {
		t.Fatalf("plain compare: code=%d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if strings.Contains(flatten(stdout), "Protected proofs") {
		t.Errorf("the plain comparison stated the opt-in scope:\n%s", stdout)
	}

	cases := []struct {
		name  string
		args  []string
		want  int
		wants []string
	}{
		{
			name: "retained proofs carry the run",
			args: []string{"compare", "--protect-proven", "before.json", "after.json"},
			want: exitSuccess,
			wants: []string{
				"Protected proofs --protect-proven:",
				"Requires a conclusive verdict for every baseline proof, and still checks for new violations everywhere.",
				"Other incomplete declarations stay visible and do not establish compliance.",
				"These counts state retention of a conclusive verdict, not unchanged cost or continued compliance.",
				"2 of 2 baseline proofs retained, 0 lost",
				"5 matched, 5 of them unchanged",
				"3 incomplete",
				"0 new over budget",
				"Some declarations lack a conclusive verdict in one or both reports.",
				"outcome: no new violations",
			},
		},
		{
			name: "unprotected unknowns may go",
			args: []string{"compare", "--protect-proven", "before.json", "trimmed.json"},
			want: exitSuccess,
			wants: []string{
				"2 of 2 baseline proofs retained, 0 lost",
				"2 removed",
				"3 incomplete",
				"outcome: no new violations",
			},
		},
		{
			name: "a whole exclusion loses a proof",
			args: []string{"compare", "--protect-proven", "before.json", "skipped.json"},
			want: checkInconclusive,
			wants: []string{
				"demo.go: func Sum,",
				"changed, over/linear → skipped",
				"demo.go: func Wrap,",
				"removed, inconclusive/unknown → absent",
				"1 of 2 baseline proofs retained, 1 lost",
				"1 lost baseline proof.",
				"1 removed",
				"outcome: inconclusive",
			},
		},
		{
			name: "a lost proof does not soften a new violation",
			args: []string{"compare", "--protect-proven", "before.json", "replaced.json"},
			want: checkNeedsImprovement,
			wants: []string{
				"demo.go: func Extra, line - → line",
				"new violation, absent → over/linear",
				"demo.go: func Sum,",
				"removed, over/linear → absent",
				"1 new over budget",
				"1 of 2 baseline proofs retained, 1 lost",
				"1 lost baseline proof.",
				"outcome: new violations",
			},
		},
		{
			name: "nothing proved leaves nothing to protect",
			args: []string{"compare", "--protect-proven", "opaque.json", "opaque-again.json"},
			want: checkInconclusive,
			wants: []string{
				"0 of 0 baseline proofs retained, 0 lost",
				"The older report proved no unique whole declaration, so there is nothing to protect.",
				"1 incomplete",
				"outcome: inconclusive",
			},
		},
		{
			// A proved violation outranks the absence of any proof to protect,
			// which is the priority docs/check.md states for a baseline that
			// proved nothing.
			name: "a new violation outranks no baseline proof",
			args: []string{"compare", "--protect-proven", "opaque.json", "before.json"},
			want: checkNeedsImprovement,
			wants: []string{
				"demo.go: func Sum, line - → line",
				"new violation, absent → over/linear",
				"1 new over budget",
				"0 of 0 baseline proofs retained, 0 lost",
				"The older report proved no unique whole declaration, so there is nothing to protect.",
				"outcome: new violations",
			},
		},
		{
			// A new within is no violation, so nothing outranks the missing
			// proof and the run stays inconclusive.
			name: "no baseline proof and a new within stay inconclusive",
			args: []string{"compare", "--protect-proven", "opaque.json", "constant.json"},
			want: checkInconclusive,
			wants: []string{
				"0 of 0 baseline proofs retained, 0 lost",
				"0 new over budget",
				"outcome: inconclusive",
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stdout, stderr, code := execute(t, testCase.args...)
			if code != testCase.want {
				t.Fatalf("code=%d, want %d (stderr %q)", code, testCase.want, stderr)
			}
			if testCase.want == exitSuccess && stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
			flat := flatten(stdout)
			for _, want := range testCase.wants {
				if !strings.Contains(flat, want) {
					t.Errorf("the report does not state %q:\n%s", want, stdout)
				}
			}
		})
	}
	requireTreeUnchanged(t, root, before)
}

// TestCompareProtectProvenMarksLostProofs checks the marker a protected report
// appends to a change line, over real reports: the line of every declaration
// that cost a baseline proof carries it and the changes beside it do not, the
// marker stands even when a new violation decides the run, and the plain
// comparison of the same pair states nothing of the kind.
func TestCompareProtectProvenMarksLostProofs(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareMixed})
	revision(t, root, "before.json", "demo.go", compareMixed)
	revision(t, root, "opaque.json", "demo.go", pkgOpaque)
	revision(t, root, "replaced.json", "demo.go", compareMixedReplaced)
	before := snapshotTree(t, root)

	cases := []struct {
		name     string
		after    string
		want     int
		marked   []string
		unmarked []string
		counts   string
	}{
		{
			// Both baseline proofs are gone while four declarations nobody
			// proved are added or removed around them.
			name:   "two lost proofs among unrelated changes",
			after:  "opaque.json",
			want:   checkInconclusive,
			marked: []string{"demo.go: func Answer,", "demo.go: func Sum,"},
			unmarked: []string{
				"demo.go: func Opaque,", "demo.go: func Twice,", "demo.go: func Wrap,",
			},
			counts: "0 of 2 baseline proofs retained, 2 lost",
		},
		{
			// A proved new violation decides the run and the lost proof is
			// still marked beside it.
			name:     "a lost proof stays marked beside a new violation",
			after:    "replaced.json",
			want:     checkNeedsImprovement,
			marked:   []string{"demo.go: func Sum,"},
			unmarked: []string{"demo.go: func Extra,"},
			counts:   "1 of 2 baseline proofs retained, 1 lost",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stdout, stderr, code := execute(t, "compare", "--protect-proven", "before.json", testCase.after)
			if code != testCase.want {
				t.Fatalf("code=%d, want %d (stderr %q)", code, testCase.want, stderr)
			}
			flat := flatten(stdout)
			if !strings.Contains(flat, testCase.counts) {
				t.Errorf("the report does not state %q:\n%s", testCase.counts, stdout)
			}
			// The marker rides the one physical line the change already
			// occupies, in the order the changes are already stated in, and
			// no other line carries it.
			var marked []string
			for _, line := range strings.Split(stdout, "\n") {
				if strings.HasSuffix(line, lostProofMarker) {
					marked = append(marked, strings.TrimSpace(line))
				}
			}
			if len(marked) != len(testCase.marked) {
				t.Fatalf("the report marks %d changes, want %d:\n%s", len(marked), len(testCase.marked), stdout)
			}
			for index, want := range testCase.marked {
				if !strings.HasPrefix(marked[index], want) {
					t.Errorf("marked change %d = %q, want it to state %q", index, marked[index], want)
				}
			}
			// The changes beside them are still stated, unmarked.
			for _, want := range testCase.unmarked {
				if !strings.Contains(flat, want) {
					t.Errorf("the report does not state %q:\n%s", want, stdout)
				}
			}
		})
	}

	// The plain comparison of the same pair states every change it already
	// states and no marker, so the opt-in scope alone carries the suffix.
	stdout, stderr, code := execute(t, "compare", "before.json", "opaque.json")
	if code != checkInconclusive {
		t.Fatalf("plain compare: code=%d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if strings.Contains(stdout, lostProofMarker) || strings.Contains(stdout, "[lost baseline proof]") {
		t.Errorf("the plain comparison marked a change:\n%s", stdout)
	}
	if !strings.Contains(flatten(stdout), "demo.go: func Sum,") {
		t.Errorf("the plain comparison dropped a change:\n%s", stdout)
	}
	// compare reads the saved reports and nothing else.
	requireTreeUnchanged(t, root, before)
}

// TestCompareProtectProvenTransitiveLoss covers the proof a proved method also
// costs its unchanged direct caller: one body edit in Ready, and the protected
// comparison states Serve lost too although no revision ever touched it.
func TestCompareProtectProvenTransitiveLoss(t *testing.T) {
	// The single baseline revision, and the callback it does not call yet.
	baseline := `package demo

// Phase is a phase.
type Phase uint8

// hook is callback work no rule can bound.
var hook func()

// Ready reports a ready phase.
func (p Phase) Ready() bool {
	return p == 1 || p == 2
}

// Serve reports readiness through Ready.
func (p Phase) Serve() bool {
	return p.Ready()
}
`
	// The newer revision is the same file with one body edit: Ready calls the
	// hook. Serve, the comments and every other byte stay as they were.
	hooked := strings.Replace(baseline,
		"func (p Phase) Ready() bool {\n\treturn",
		"func (p Phase) Ready() bool {\n\tif hook != nil {\n\t\thook()\n\t}\n\treturn",
		1)
	if hooked == baseline {
		t.Fatal("the replacement did not edit the baseline")
	}

	root := workspace(t, map[string]string{"total.go": baseline})
	if code := packageRevision(t, root, "before.json", baseline); code != checkInconclusive {
		t.Fatalf("baseline check: code=%d, want %d", code, checkInconclusive)
	}
	if code := packageRevision(t, root, "after.json", hooked); code != checkInconclusive {
		t.Fatalf("hooked check: code=%d, want %d", code, checkInconclusive)
	}
	before := snapshotTree(t, root)

	cases := []struct {
		name   string
		after  string
		want   int
		wants  []string
		marked []string
	}{
		{
			// The baseline against itself keeps both proofs and changes
			// nothing, the one unbounded declaration staying undecided.
			name:  "the baseline against itself",
			after: "before.json",
			want:  exitSuccess,
			wants: []string{
				"Changes: none",
				"3 matched, 3 of them unchanged",
				"2 of 2 baseline proofs retained, 0 lost",
				"1 incomplete",
				"0 new over budget",
				"outcome: no new violations",
			},
		},
		{
			// The one edit costs Ready its proof and Serve its caller's, so
			// both receiver-qualified methods ride a marked change line and
			// no new violation or type gap appears.
			name:  "the baseline against the hooked revision",
			after: "after.json",
			want:  checkInconclusive,
			wants: []string{
				"0 of 2 baseline proofs retained, 2 lost",
				"2 lost baseline proofs.",
				"3 matched, 1 of them unchanged",
				"3 incomplete",
				"0 added", "0 removed", "0 ambiguous",
				"0 new over budget",
				"0 type gaps before, 0 after",
				"outcome: inconclusive",
			},
			marked: []string{"total.go: func (Phase) Ready,", "total.go: func (Phase) Serve,"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stdout, stderr, code := execute(t, "compare", "--protect-proven", "before.json", testCase.after)
			if code != testCase.want {
				t.Fatalf("code=%d, want %d (stderr %q)", code, testCase.want, stderr)
			}
			flat := flatten(stdout)
			for _, want := range testCase.wants {
				if !strings.Contains(flat, want) {
					t.Errorf("the report does not state %q:\n%s", want, stdout)
				}
			}
			if strings.Contains(flat, "Files with a type gap") {
				t.Errorf("a gapless pair lists a gap file:\n%s", stdout)
			}
			// The marker rides the loss it belongs to and nothing else.
			var marked []string
			for _, line := range strings.Split(stdout, "\n") {
				if strings.HasSuffix(line, lostProofMarker) {
					marked = append(marked, strings.TrimSpace(line))
				}
			}
			if len(marked) != len(testCase.marked) {
				t.Fatalf("the report marks %d changes, want %d:\n%s", len(marked), len(testCase.marked), stdout)
			}
			for index, want := range testCase.marked {
				if !strings.HasPrefix(marked[index], want) {
					t.Errorf("marked change %d = %q, want it to state %q", index, marked[index], want)
				}
			}
		})
	}
	// compare reads the saved reports and nothing else.
	requireTreeUnchanged(t, root, before)
}

// TestCompareProtectProvenMarkedLineShape checks the marker over standings an
// end-to-end run cannot reach: a proof made ambiguous, a retained over that
// became within, and a file name the report has to escape. The marker is the
// last thing on the line, the escaped identity is untouched, and the order of
// the lines is the order the changes are stated in.
func TestCompareProtectProvenMarkedLineShape(t *testing.T) {
	comparison := checkreport.Comparison{
		Changes: []checkreport.Change{
			{
				File: "a.go", Name: "func Alpha", Kind: "removed",
				Before: checkreport.State{Status: "within", Line: 4, Growth: "constant"},
				After:  checkreport.State{Status: "absent"},
			},
			{
				File: "a.go", Name: "func Beta", Kind: "changed",
				Before: checkreport.State{Status: "inconclusive", Line: 8},
				After:  checkreport.State{Status: "within", Line: 8, Growth: "constant"},
			},
			{
				File: "b\n.go", Name: "func Dup", Kind: "ambiguous",
				Before: checkreport.State{Status: "within", Line: 5, Growth: "constant"},
				After:  checkreport.State{Status: "ambiguous"},
			},
			{
				File: "c.go", Name: "func Gamma", Kind: "resolved",
				Before: checkreport.State{Status: "over", Line: 6, Growth: "linear"},
				After:  checkreport.State{Status: "within", Line: 6, Growth: "constant"},
			},
		},
		ProtectedProofs: 1,
		LostProofs:      2,
	}
	reports := [2]checkreport.Report{
		{Schema: checkreport.Schema, Mode: "file", Budget: "constant"},
		{Schema: checkreport.Schema, Mode: "file", Budget: "constant"},
	}
	const want = "Changes:\n" +
		"  a.go: func Alpha, line 4 → line -: removed, within/constant → absent" + lostProofMarker + "\n" +
		"  a.go: func Beta, line 8 → line 8: changed, inconclusive → within/constant\n" +
		"  b\\x0a.go: func Dup, line 5 → line -: ambiguous, within/constant → ambiguous" + lostProofMarker + "\n" +
		"  c.go: func Gamma, line 6 → line 6: resolved, over/linear → within/constant\n"
	protected := compareReport(reports, "before.json", "after.json", comparison, true)
	if !strings.Contains(protected, want) {
		t.Errorf("the protected report does not mark the lines exactly as\n%q:\n%s", want, protected)
	}
	// The plain comparison states the same four lines and no marker.
	plain := compareReport(reports, "before.json", "after.json", comparison, false)
	if strings.Contains(plain, lostProofMarker) {
		t.Errorf("the plain comparison marked a change:\n%s", plain)
	}
	if !strings.Contains(plain, strings.ReplaceAll(want, lostProofMarker, "")) {
		t.Errorf("the plain comparison does not state the same changes:\n%s", plain)
	}
}

// TestCompareValidationScanCrossesBudget checks the string validation scan rule
// end to end: the constant-budget report states the scan over and linear, and the
// protected comparison states the new violation the constant switch became. The
// one unbounded declaration beside it stays visible and does not decide the run.
func TestCompareValidationScanCrossesBudget(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": scanSwitch})
	if code := revision(t, root, "before.json", "demo.go", scanSwitch); code != checkInconclusive {
		t.Fatalf("baseline check: code=%d, want %d", code, checkInconclusive)
	}
	if code := revision(t, root, "after.json", "demo.go", scanValidation); code != checkNeedsImprovement {
		t.Fatalf("scan check: code=%d, want %d", code, checkNeedsImprovement)
	}
	before := decodeCheckJSON(t, readReport(t, root, "before.json"))
	after := decodeCheckJSON(t, readReport(t, root, "after.json"))
	finding := func(doc checkreport.Report, name string) checkreport.Finding {
		t.Helper()
		for _, found := range doc.Findings {
			if found.Name == name {
				return found
			}
		}
		t.Fatalf("the report holds no finding for %q", name)
		return checkreport.Finding{}
	}
	if f := finding(before, "func Valid"); f.Verdict != "within" || f.Time.Growth != "constant" {
		t.Errorf("baseline Valid = %q/%q, want within/constant", f.Verdict, f.Time.Growth)
	}
	if f := finding(after, "func Valid"); f.Verdict != "over" || f.Time.Growth != "linear" {
		t.Errorf("scan Valid = %q/%q, want over/linear", f.Verdict, f.Time.Growth)
	}
	if f := finding(after, "func Opaque"); f.Verdict != "inconclusive" {
		t.Errorf("Opaque = %q, want inconclusive", f.Verdict)
	}
	beforeTree := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "compare", "--protect-proven", "before.json", "after.json")
	if code != checkNeedsImprovement {
		t.Fatalf("compare --protect-proven: code=%d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"Protected proofs --protect-proven:",
		"demo.go: func Valid,",
		"new violation, within/constant → over/linear",
		"1 of 1 baseline proofs retained, 0 lost",
		"2 matched, 1 of them unchanged",
		"1 new over budget",
		"1 incomplete",
		"Some declarations lack a conclusive verdict in one or both reports.",
		"outcome: new violations",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}
	// compare reads the saved reports and nothing else.
	requireTreeUnchanged(t, root, beforeTree)
}

// TestCompareValidatedSwitchCrossesBudget checks the validated parser rule end to
// end over one signature: the switch-only revision is an established constant the
// budget accepts, and the revision that adds the complete validation scan and its
// guard is proved over, so the protected comparison states the new violation the
// constant switch became.
func TestCompareValidatedSwitchCrossesBudget(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": parseSwitch})
	if code := revision(t, root, "before.json", "demo.go", parseSwitch); code != exitSuccess {
		t.Fatalf("baseline check: code=%d, want %d", code, exitSuccess)
	}
	if code := revision(t, root, "after.json", "demo.go", parseValidatedSwitch); code != checkNeedsImprovement {
		t.Fatalf("scan check: code=%d, want %d", code, checkNeedsImprovement)
	}
	before := decodeCheckJSON(t, readReport(t, root, "before.json"))
	after := decodeCheckJSON(t, readReport(t, root, "after.json"))
	parsed := func(doc checkreport.Report, name string) checkreport.Finding {
		t.Helper()
		for _, found := range doc.Findings {
			if found.Name == name {
				return found
			}
		}
		t.Fatalf("the report holds no finding for %q", name)
		return checkreport.Finding{}
	}
	if f := parsed(before, "func Parse"); f.Verdict != "within" || f.Time.Growth != "constant" {
		t.Errorf("baseline Parse = %q/%q, want within/constant", f.Verdict, f.Time.Growth)
	}
	if f := parsed(after, "func Parse"); f.Verdict != "over" || f.Time.Growth != "linear" {
		t.Errorf("scan Parse = %q/%q, want over/linear", f.Verdict, f.Time.Growth)
	}
	beforeTree := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "compare", "--protect-proven", "before.json", "after.json")
	if code != checkNeedsImprovement {
		t.Fatalf("compare --protect-proven: code=%d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"Protected proofs --protect-proven:",
		"demo.go: func Parse,",
		"new violation, within/constant → over/linear",
		"1 of 1 baseline proofs retained, 0 lost",
		"1 new over budget",
		"outcome: new violations",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}
	// compare reads the saved reports and nothing else.
	requireTreeUnchanged(t, root, beforeTree)
}

// TestCompareProtectProvenInvisibleBodyEdit covers what a saved report cannot
// state: it carries verdicts and no source, so a traversal added inside a body
// the analysis already leaves inconclusive is not a change at all, and the
// protected comparison exits 0 on it. The same traversal becomes a proved
// violation only once a later revision moves it into a declaration of its own.
func TestCompareProtectProvenInvisibleBodyEdit(t *testing.T) {
	baseline := scanEditHead + scanEditZero
	scanned := scanEditHead + scanEditInline
	delegated := scanEditHead + scanEditHelper

	root := workspace(t, map[string]string{"demo.go": baseline})
	if code := revision(t, root, "baseline.json", "demo.go", baseline); code != checkInconclusive {
		t.Fatalf("baseline check: code=%d, want %d", code, checkInconclusive)
	}
	if code := revision(t, root, "scanned.json", "demo.go", scanned); code != checkInconclusive {
		t.Fatalf("scanned check: code=%d, want %d", code, checkInconclusive)
	}
	if code := revision(t, root, "delegated.json", "demo.go", delegated); code != checkNeedsImprovement {
		t.Fatalf("delegated check: code=%d, want %d", code, checkNeedsImprovement)
	}
	before := snapshotTree(t, root)

	cases := []struct {
		name   string
		before string
		after  string
		want   int
		wants  []string
	}{
		{
			// The report states verdicts, not bodies. The added traversal is
			// inside a declaration that was inconclusive before and after, so
			// neither side of the comparison changed and nothing is lost.
			name:   "a scan added to an unproved body states no change",
			before: "baseline.json",
			after:  "scanned.json",
			want:   exitSuccess,
			wants: []string{
				"Changes: none",
				"1 incomplete",
				"0 new over budget",
				"1 of 1 baseline proofs retained, 0 lost",
				"outcome: no new violations",
			},
		},
		{
			// The same traversal now belongs to Total, a declaration of its
			// own, so it is proved over and decides the run. Work is still
			// incomplete, and the retained proof is the one Inc always was.
			name:   "the same scan behind a new declaration is a violation",
			before: "scanned.json",
			after:  "delegated.json",
			want:   checkNeedsImprovement,
			wants: []string{
				"demo.go: func Total,",
				"new violation, absent → over/linear",
				"1 new over budget",
				"1 incomplete",
				"1 of 1 baseline proofs retained, 0 lost",
				"outcome: new violations",
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stdout, stderr, code := execute(t, "compare", "--protect-proven", testCase.before, testCase.after)
			if code != testCase.want {
				t.Fatalf("code=%d, want %d (stderr %q)", code, testCase.want, stderr)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
			flat := flatten(stdout)
			for _, want := range testCase.wants {
				if !strings.Contains(flat, want) {
					t.Errorf("the report does not state %q:\n%s", want, stdout)
				}
			}
			// Neither run lost a proof, so no change line carries the marker.
			if strings.Contains(stdout, lostProofMarker) {
				t.Errorf("the report marked a lost proof:\n%s", stdout)
			}
		})
	}
	// compare reads the saved reports and nothing else.
	requireTreeUnchanged(t, root, before)
}

// TestCompareProtectProvenTypeGap keeps a type gap decisive and names the file
// it stands in. The one proof is retained in every run below, and only the gap
// tells the clean and gapped reports apart.
func TestCompareProtectProvenTypeGap(t *testing.T) {
	root := workspace(t, map[string]string{"total.go": pkgTotalFixed, "context.go": pkgContextClean})
	// save rewrites the unselected sibling, runs one package check over the
	// selected total.go alone, and saves the report under name.
	save := func(name, sibling string, want int) {
		t.Helper()
		write(t, filepath.Join(root, "context.go"), sibling)
		stdout, stderr, code := execute(t, "check", "--json", "--package",
			"--max-time="+budgetToken, "total.go")
		if code != want {
			t.Fatalf("check --json --package %s: code=%d, want %d (stderr %q)", name, code, want, stderr)
		}
		write(t, filepath.Join(root, name), stdout)
	}
	save("clean.json", pkgContextClean, exitSuccess)
	save("gapped.json", pkgContextGapped, checkInconclusive)
	before := snapshotTree(t, root)

	stdout, _, code := execute(t, "compare", "--protect-proven", "clean.json", "clean.json")
	if code != exitSuccess {
		t.Fatalf("clean vs itself: code=%d, want %d", code, exitSuccess)
	}
	flat := flatten(stdout)
	if !strings.Contains(flat, "1 of 1 baseline proofs retained, 0 lost") {
		t.Errorf("the report does not state the retained proof:\n%s", stdout)
	}
	// A run over two reports without a single gap states no gap file at all.
	if strings.Contains(flat, "Files with a type gap") {
		t.Errorf("a gapless pair lists a gap file:\n%s", stdout)
	}

	stdout, _, code = execute(t, "compare", "--protect-proven", "clean.json", "gapped.json")
	if code != checkInconclusive {
		t.Fatalf("clean vs gapped: code=%d, want %d", code, checkInconclusive)
	}
	flat = flatten(stdout)
	for _, want := range []string{
		"1 of 1 baseline proofs retained, 0 lost",
		"0 type gaps before, 1 after",
		"Files with a type gap:",
		// The gap stands in the unselected sibling, which no target list shows.
		"after: context.go (context)",
		"Type-checking gaps limit the comparison.",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the report does not state %q:\n%s", want, stdout)
		}
	}
	// The gap is the after report's alone, so only that side is named.
	if strings.Contains(flat, "before: context.go") {
		t.Errorf("the gapless side is named as gapped:\n%s", stdout)
	}

	// The same file gapped on both sides is stated once per side, never once for
	// the pair.
	stdout, _, code = execute(t, "compare", "--protect-proven", "gapped.json", "gapped.json")
	if code != checkInconclusive {
		t.Fatalf("gapped vs itself: code=%d, want %d", code, checkInconclusive)
	}
	if flat := flatten(stdout); !strings.Contains(flat,
		"Files with a type gap: before: context.go (context) after: context.go (context)") {
		t.Errorf("the report does not list the gap on both sides:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCompareProtectProvenStatementOver is the regression for a false green:
// a protected comparison exited 0 on a pair whose newer report carried an
// assessed statement over budget, because statements cannot be matched across
// reports. The protected run now states both report tallies and stays
// inconclusive at exit 3, unless a proved whole-declaration violation wins
// with exit 2. A partial without an over statement still cannot block a
// retained-proof pass. Every report here is the real JSON output of a
// constant-budget check over real source.
func TestCompareProtectProvenStatementOver(t *testing.T) {
	partial := stmtGuardBaseline + stmtGuardSum
	both := partial + stmtGuardExtra
	clean := stmtGuardBaseline + stmtGuardZero
	root := workspace(t, map[string]string{"demo.go": stmtGuardBaseline})
	for _, fixture := range []struct {
		name, source string
		want         int
	}{
		{"before.json", stmtGuardBaseline, exitSuccess},
		{"partial.json", partial, checkNeedsImprovement},
		{"both.json", both, checkNeedsImprovement},
		{"clean.json", clean, exitSuccess},
	} {
		if code := revision(t, root, fixture.name, "demo.go", fixture.source); code != fixture.want {
			t.Fatalf("check %s: code=%d, want %d", fixture.name, code, fixture.want)
		}
	}
	// The reports must really carry what the comparison is meant to judge:
	// only the partial and both revisions hold one over-budget assessed
	// statement, only the both revision holds a whole over, and the clean
	// one stays partial without either.
	for _, tally := range []struct {
		name                                string
		statementsOver, wholeOver, partials int
	}{
		{"partial.json", 1, 0, 1},
		{"both.json", 1, 1, 1},
		{"clean.json", 0, 0, 1},
	} {
		doc := decodeCheckJSON(t, readReport(t, root, tally.name))
		if doc.Statements.Over != tally.statementsOver || doc.Counts.Over != tally.wholeOver ||
			len(doc.Partial) != tally.partials {
			t.Errorf("%s carries %d over statements, %d whole overs and %d partials, want %d, %d and %d",
				tally.name, doc.Statements.Over, doc.Counts.Over, len(doc.Partial),
				tally.statementsOver, tally.wholeOver, tally.partials)
		}
	}
	before := snapshotTree(t, root)

	cases := []struct {
		name string
		args []string
		want int
		// wants states the phrases the run must print; notWants the phrases
		// it must never print, so a plain or informational run cannot borrow
		// the protected scope or the tally caution.
		wants    []string
		notWants []string
	}{
		{
			name: "a plain comparison states no protected scope",
			args: []string{"compare", "before.json", "partial.json"},
			want: checkInconclusive,
			wants: []string{
				"1 incomplete",
				"0 new over budget",
				"0 resolved",
				"outcome: inconclusive",
			},
			notWants: []string{"Protected proofs", "Assessed statements over budget"},
		},
		{
			name: "an over statement on the newer report holds the run at 3",
			args: []string{"compare", "--protect-proven", "before.json", "partial.json"},
			want: checkInconclusive,
			wants: []string{
				"Assessed statements over budget: 0 before, 1 after",
				"cannot be matched across reports to identify new or resolved violations",
				"1 of 1 baseline proofs retained, 0 lost",
				"0 new over budget",
				"0 resolved",
				"outcome: inconclusive",
			},
		},
		{
			name: "an over statement on the baseline holds the run at 3",
			args: []string{"compare", "--protect-proven", "partial.json", "before.json"},
			want: checkInconclusive,
			wants: []string{
				"Assessed statements over budget: 1 before, 0 after",
				"1 of 1 baseline proofs retained, 0 lost",
				"0 new over budget",
				"0 resolved",
				"outcome: inconclusive",
			},
		},
		{
			name: "a proved whole violation outranks the tallies",
			args: []string{"compare", "--protect-proven", "before.json", "both.json"},
			want: checkNeedsImprovement,
			wants: []string{
				"demo.go: func Extra, line - → line",
				"new violation, absent → over/linear",
				"Assessed statements over budget: 0 before, 1 after",
				"1 new over budget",
				"1 of 1 baseline proofs retained, 0 lost",
				"outcome: new violations",
			},
		},
		{
			name: "a partial without an over stays informational",
			args: []string{"compare", "--protect-proven", "before.json", "clean.json"},
			want: exitSuccess,
			wants: []string{
				"1 of 1 baseline proofs retained, 0 lost",
				"1 incomplete",
				"0 new over budget",
				"outcome: no new violations",
			},
			notWants: []string{"Assessed statements over budget"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stdout, stderr, code := execute(t, testCase.args...)
			if code != testCase.want {
				t.Fatalf("code=%d, want %d (stderr %q)", code, testCase.want, stderr)
			}
			if testCase.want == exitSuccess && stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
			flat := flatten(stdout)
			for _, want := range testCase.wants {
				if !strings.Contains(flat, want) {
					t.Errorf("the report does not state %q:\n%s", want, stdout)
				}
			}
			for _, notWant := range testCase.notWants {
				if strings.Contains(flat, notWant) {
					t.Errorf("the report states %q, which it must not:\n%s", notWant, stdout)
				}
			}
		})
	}
	// compare reads the saved reports and nothing else.
	requireTreeUnchanged(t, root, before)
}

func TestCompareEscapesUntrustedText(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	weird := "key\nrow.go"
	revision(t, root, "before.json", weird, compareV1)
	revision(t, root, "after.json", "plain.go", compareDropped)
	// A name that will not decode, so the second half of this test has its file
	// in place before the tree is snapshotted.
	write(t, filepath.Join(root, "bad\tname.json"), "not a report at all\n")
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "compare", "before.json", "after.json")
	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	if strings.Contains(stdout, weird) {
		t.Errorf("a raw control character reached the report:\n%q", stdout)
	}
	if !strings.Contains(stdout, `key\x0arow.go`) {
		t.Errorf("the control character is not spelled out:\n%s", stdout)
	}

	// The same holds for a name the command was given, which reaches a diagnostic
	// when its document will not decode.
	stdout, stderr, code = execute(t, "compare", "bad\tname.json", "before.json")
	if code != exitFailure || stdout != "" {
		t.Fatalf("code=%d stdout=%q, want a refusal and no report", code, stdout)
	}
	if strings.Contains(stderr, "\t") {
		t.Errorf("a raw control character reached stderr: %q", stderr)
	}
	if !strings.Contains(stderr, `bad\x09name.json`) {
		t.Errorf("the refused name is not spelled out: %q", stderr)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCompareWriteFailures(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	revision(t, root, "before.json", "demo.go", compareV1)
	revision(t, root, "after.json", "demo.go", compareV1)
	before := snapshotTree(t, root)

	for _, out := range []io.Writer{failingWriter{}, truncatedJSONWriter{}} {
		var errout strings.Builder
		code := runCompare([]string{"before.json", "after.json"}, out, &errout)
		if code != exitFailure || !strings.Contains(errout.String(), "write") {
			t.Errorf("output failure: code=%d stderr=%q", code, errout.String())
		}
		if code := runCompare([]string{"--help"}, out, &errout); code != exitFailure {
			t.Errorf("help failure: code=%d, want %d", code, exitFailure)
		}
	}
	requireTreeUnchanged(t, root, before)
}

func TestCompareLongNameIsOneLine(t *testing.T) {
	name := "budget  proof   demo   with   runs  of  spaces\nand  a  newline  plus  enough" +
		"  other  words  to  be  long  enough  to  wrap  if  wrapping  happened  here.go"
	if len(name) <= 100 {
		t.Fatalf("the fixture name is %d characters, want more than 100", len(name))
	}
	root := workspace(t, map[string]string{name: compareV1})
	revision(t, root, "before.json", name, compareV1)
	revision(t, root, "after.json", name, compareDropped)
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "compare", "before.json", "after.json")
	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	escaped := strings.ReplaceAll(name, "\n", `\x0a`)
	var lines []string
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, escaped) {
			lines = append(lines, line)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("the long name reached %d lines, want exactly one:\n%s", len(lines), stdout)
	}
	line := lines[0]
	if !strings.HasPrefix(line, "  ") {
		t.Errorf("the change is not indented by two spaces: %q", line)
	}
	// The whole escaped name is on that one line, so nothing was truncated, and
	// the runs of spaces inside the name survive as written.
	for _, want := range []string{`demo   with   runs`, `spaces\x0aand  a  newline`} {
		if !strings.Contains(line, want) {
			t.Errorf("the change line does not state %q:\n%q", want, line)
		}
	}
	if strings.Contains(stdout, "withheld") || strings.Contains(stdout, "…") {
		t.Errorf("the report cut the long name:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCompareAmbiguousChangeStatesNoLines(t *testing.T) {
	line := changeLine(checkreport.Change{
		File:   "  widget.go ",
		Name:   "(*Widget).  Sum",
		Kind:   "ambiguous",
		Before: checkreport.State{Status: "ambiguous"},
		After:  checkreport.State{Status: "ambiguous"},
	})
	if strings.Contains(line, "\n") {
		t.Errorf("the change is not one line: %q", line)
	}
	if !strings.Contains(line, "ambiguous") {
		t.Errorf("the change does not say ambiguous: %q", line)
	}
	if strings.Contains(line, "line ") {
		t.Errorf("the change states a line no side carries: %q", line)
	}
	if !strings.Contains(line, "  widget.go : (*Widget).  Sum") {
		t.Errorf("the identity is not kept as written: %q", line)
	}
}

func TestCompareBoundsHugeDecoderError(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": compareV1})
	revision(t, root, "before.json", "demo.go", compareV1)
	huge := strings.Repeat("x", 5000)
	doc := readReport(t, root, "before.json")
	cut := strings.LastIndex(doc, "}")
	if cut < 0 {
		t.Fatal("the saved report has no closing brace")
	}
	write(t, filepath.Join(root, "huge.json"), doc[:cut]+`,"`+huge+`":1}`+doc[cut+1:])
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "compare", "huge.json", "before.json")
	if code != exitFailure || stdout != "" {
		t.Fatalf("code=%d stdout=%q, want a refusal and no report", code, stdout)
	}
	if strings.Contains(stderr, huge) {
		t.Errorf("the refusal carries the whole %d-character member name", len(huge))
	}
	if !strings.Contains(stderr, "huge.json") {
		t.Errorf("the refusal does not name the file: %q", stderr)
	}
	if len(stderr) > 4*causeBounds {
		t.Errorf("the refusal is %d bytes, want a bounded line: %q", len(stderr), stderr)
	}
	requireTreeUnchanged(t, root, before)
}

func TestComparisonCautions(t *testing.T) {
	tests := []struct {
		name                     string
		removed, incomplete      int
		before, after            int
		wantRemoved, wantMissing bool
		wantGaps                 bool
	}{
		{"zero caution", 0, 0, 0, 0, false, false, false},
		{"incomplete only", 0, 133, 0, 0, false, true, false},
		{"removed only", 1, 1, 0, 0, true, false, false},
		{"removed and incomplete", 1, 2, 0, 0, true, true, false},
		{"type gap before only", 0, 0, 1, 0, false, false, true},
		{"type gap after only", 0, 0, 0, 1, false, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			comparison := checkreport.Comparison{
				Matched:        166,
				Removed:        tc.removed,
				Incomplete:     tc.incomplete,
				BeforeTypeGaps: tc.before,
				AfterTypeGaps:  tc.after,
			}
			reports := [2]checkreport.Report{{Mode: "package"}, {}}
			output := flatten(compareReport(reports, "before.json", "after.json", comparison, false))
			check := func(want bool, needle string) {
				if got := strings.Contains(output, needle); got != want {
					t.Errorf("Contains(%q) = %v, want %v; output: %s", needle, got, want, output)
				}
			}
			check(tc.wantRemoved, "Removed declarations")
			check(tc.wantMissing, "lack a conclusive verdict")
			check(tc.wantGaps, "Type-checking gaps")
		})
	}
}

// TestCompareProtectProvenGapListing covers the shape of the listing itself,
// which the end-to-end runs cannot reach: more than one gap on one side, a
// filename carrying a control character, and the same path on both sides. Only
// the listing is at issue, so the two file lists are built here instead of
// produced by a check that would have to name such files.
func TestCompareProtectProvenGapListing(t *testing.T) {
	gap := func(path string, selected bool) checkreport.File {
		return checkreport.File{Path: path, Selected: selected, TypeGap: true, Imports: 1}
	}
	plain := checkreport.File{Path: "clean.go", Selected: true}
	// Each side is loaded out of path order, so the listing cannot inherit that
	// order, and the after side repeats a path the before side already carries.
	reports := [2]checkreport.Report{
		{Mode: "package", Files: []checkreport.File{
			gap("zebra.go", false), plain, gap("beta\x01.go", true),
		}},
		{Mode: "package", Files: []checkreport.File{
			gap("beta\x01.go", true), plain, gap("alpha.go", false),
		}},
	}
	comparison := checkreport.Comparison{Matched: 1, BeforeTypeGaps: 2, AfterTypeGaps: 2}

	// One line per occurrence, the before side first, each side sorted by its raw
	// path, the control character spelled out and the file with a gap named as
	// selected or context. The complete file is not named at all.
	const want = "Files with a type gap:\n" +
		"  before: beta\\x01.go (selected)\n" +
		"  before: zebra.go (context)\n" +
		"  after: alpha.go (context)\n" +
		"  after: beta\\x01.go (selected)\n"
	protected := compareReport(reports, "before.json", "after.json", comparison, true)
	if !strings.Contains(protected, want) {
		t.Errorf("the protected report does not list the gaps exactly as\n%q:\n%s", want, protected)
	}
	// A file whose type information is complete is not named at all.
	if strings.Contains(protected, "clean.go") {
		t.Errorf("the protected report names a complete file:\n%s", protected)
	}
	// The listing belongs to the opt-in scope alone: the plain comparison of the
	// same two reports states its counts and cautions and nothing more.
	if output := compareReport(reports, "before.json", "after.json", comparison, false); listsGaps(output) {
		t.Errorf("the plain comparison lists gap files:\n%s", output)
	}
	// Two reports without a gap state no section.
	gapless := [2]checkreport.Report{{Mode: "package", Files: []checkreport.File{plain}}, {Mode: "package"}}
	output := compareReport(gapless, "before.json", "after.json", checkreport.Comparison{Matched: 1}, true)
	if listsGaps(output) {
		t.Errorf("a gapless pair lists a gap file:\n%s", output)
	}
}

// listsGaps reports whether a report carries the gap listing at all.
func listsGaps(output string) bool { return strings.Contains(output, "Files with a type gap") }
