package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// constantFile is the fixture a check that passes is reasoned against: three
// named declarations whose bounds the rules support, including two methods that
// share a name and differ only by receiver type.
const constantFile = `package demo

// Answer returns a constant.
func Answer() int {
	return 42
}

type counter struct{ total int }

// Add adds to the counter.
func (c *counter) Add(n int) {
	c.total += n
}

type tally struct{ total int }

// Add adds to the tally.
func (t tally) Add(n int) int {
	return t.total + n
}
`

// TestCheckHelpTouchesNothing covers check's own help: it is printed on stdout,
// says which budget is supported and what the outcomes are, and reads nothing.
func TestCheckHelpTouchesNothing(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})
	before := snapshotTree(t, root)

	for _, args := range [][]string{{"check", "--help"}, {"check", "-h"}} {
		stdout, stderr, code := execute(t, args...)
		if code != exitSuccess || stderr != "" || stdout != checkUsage() {
			t.Errorf("%v: code=%d stderr=%q usage=%t", args, code, stderr, stdout == checkUsage())
		}
		for _, want := range []string{
			"--max-time=" + budgetToken,
			"pass", "needs improvement", "inconclusive",
			"Exit status:",
			// The value is an ASCII token and not a mathematical expression, so
			// the help says which of the two spellings is the flag value.
			"Θ(1) is the",
			"O(1) is the",
			"neither expression is",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("check help does not mention %q", want)
			}
		}
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckRejectsMathematicalExpressionsAsBudgetValues covers the CLI contract's
// one value: --max-time takes the ASCII token constant, and neither Θ(1) nor O(1)
// is a flag value. A run given either expression is refused before any work, which
// is what keeps the two spellings from being read as interchangeable.
func TestCheckRejectsMathematicalExpressionsAsBudgetValues(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})
	before := snapshotTree(t, root)

	for _, value := range []string{"Θ(1)", "O(1)", "Θ (1)", "theta(1)", "1", "Constant", "CONSTANT", " constant"} {
		args := []string{"check", "--max-time=" + value, "demo.go"}
		stdout, stderr, code := execute(t, args...)
		if code != exitFailure || stdout != "" || stderr == "" {
			t.Errorf("%q: code=%d stdout=%q stderr=%q, want a refusal on stderr only",
				value, code, stdout, stderr)
		}
		if !strings.Contains(stderr, budgetToken) {
			t.Errorf("%q: the refusal does not name the accepted token:\n%s", value, stderr)
		}
	}
	// The accepted token works, so the refusals are about the value and not about
	// the flag being broken.
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")
	if code != exitSuccess {
		t.Errorf("the accepted token: code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "outcome: pass") {
		t.Errorf("the accepted token did not evaluate the budget:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckBareInventoryIsAlwaysInconclusive covers the bare check over a file
// whose bounds are all known Θ(1): inventorying established constants with no
// budget selected still exits 3, because a declaration is never certified without
// a selected budget.
func TestCheckBareInventoryIsAlwaysInconclusive(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "demo.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if strings.Contains(stdout, "outcome: pass") {
		t.Errorf("a bare check over known constants passed:\n%s", stdout)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		// Every named declaration is inventoried with its own bound.
		"demo.go: func Answer, line 4: Θ(1)",
		"demo.go: func (*counter) Add, line 11: Θ(1)",
		"demo.go: func (tally) Add, line 18: Θ(1)",
		"budget: none selected",
		"evaluated 3 declarations: 0 within, 0 over, 3 inconclusive",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckTypeCheckingGapNeverPasses covers the file a type checker reported a
// problem in: its independent declarations keep their findings, but the file is a
// gap, so no run over it passes. The first implementation printed "outcome: pass"
// over this file with exit 0.
func TestCheckTypeCheckingGapNeverPasses(t *testing.T) {
	gapFile := "package sample\n\nvar X int = \"cannot\"\n\n// Independent returns a constant.\nfunc Independent() int {\n\treturn 1\n}\n"
	root := workspace(t, map[string]string{"gap.go": gapFile})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "gap.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if strings.Contains(stdout, "outcome: pass") {
		t.Errorf("a file with a type-checking gap passed:\n%s", stdout)
	}
	// Independent is preserved as within: a file-wide gap does not erase the
	// proven findings of a declaration it does not touch.
	if !strings.Contains(stdout, "gap.go: func Independent") ||
		!strings.Contains(stdout, "1 within") {
		t.Errorf("the independent declaration lost its finding:\n%s", stdout)
	}
	// The gap is named at the file it concerns, with the count the checker's own
	// report carries.
	if !strings.Contains(stderr, "gap.go") || !strings.Contains(stderr, "1 type error") {
		t.Errorf("the type-checking gap is not reported on stderr:\n%s", stderr)
	}
	if !strings.Contains(stdout, "0 files could not be evaluated") ||
		!strings.Contains(stdout, "1 with a type-checking gap") {
		t.Errorf("the gap is not counted:\n%s", stdout)
	}
	// The diagnostic itself is stated once, at the file, with the physical position
	// the checker reported it at, and it is not repeated between the two streams.
	if !strings.Contains(stdout, "line 3, column 13") {
		t.Errorf("the diagnostic does not name the physical position of the problem:\n%s", stdout)
	}
	if count := strings.Count(stdout+stderr, "column 13"); count != 1 {
		t.Errorf("the diagnostic is stated %d times, want once:\n%s%s", count, stdout, stderr)
	}
	// The limitation block names the file it belongs to, and the checker's lack of
	// sibling context is stated rather than the file being called ill typed.
	if !strings.Contains(stdout, "gap.go: analyzed with limitations:") {
		t.Errorf("the limitation block does not name its file:\n%s", stdout)
	}
	if !strings.Contains(flatten(stdout), "establishes types in isolation") {
		t.Errorf("the isolated type evidence is not stated:\n%s", stdout)
	}
	// The tally already says which files were not evaluated, so no paragraph
	// restating a claim about them follows it.
	if strings.Contains(stdout, "could not be evaluated may hold") {
		t.Errorf("the redundant unevaluated-file paragraph is back:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// This file compiles. Without an importer, go/types cannot resolve the call
// key http.CanonicalHeaderKey(s) and skips the value that uses label. Its
// unused-variable diagnostic must still prevent a pass and leave Inc's finding
// intact.
func TestCheckPackageTypeGapWithUnloadedImport(t *testing.T) {
	root := workspace(t, map[string]string{
		"header.go": "package demo\n\nimport \"net/http\"\n\nfunc Header(s string) map[string]string {\n\tlabel := s\n\treturn map[string]string{http.CanonicalHeaderKey(s): label}\n}\n\nfunc Inc(x int) int { return x + 1 }\n",
	})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--package", "--max-time="+budgetToken, "header.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	// The gap is named once, on the diagnostic stream, at the file it concerns: a
	// file the limited check reported a problem in cannot be certified, valid Go
	// or not.
	want := "gobigo: check: header.go: GoBigO's limited check reported 1 type error," +
		" so the run cannot pass\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	flat := flatten(stdout)
	// The import is a stated limitation of the evidence, not a defect in the file.
	if !strings.Contains(flat, "header.go: analyzed with limitations:") ||
		!strings.Contains(flat, "imports were not loaded: 1 import") {
		t.Errorf("the import limitation is not stated:\n%s", stdout)
	}
	// Package mode states that an import this analysis never loaded limits type
	// checking even for valid Go, without claiming which import caused the gap.
	if !strings.Contains(flat, "imports were not loaded, so type checking is "+
		"limited even for valid Go") {
		t.Errorf("the package-mode limitation is not stated:\n%s", stdout)
	}
	// The tally counts the gap the diagnostic names.
	if !strings.Contains(flat, "1 with a type-checking gap") {
		t.Errorf("the gap is not counted:\n%s", stdout)
	}
	// Inc is untouched by the unresolved key and keeps its finding; the gap keeps
	// the run from passing.
	if !strings.Contains(flat, "func Inc") || !strings.Contains(flat, "1 within") {
		t.Errorf("the independent declaration lost its finding:\n%s", stdout)
	}
	if strings.Contains(flat, "outcome: pass") {
		t.Errorf("a run with a type-checking gap passed:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// The same map literal keyed by an exported member, in a context file with only
// the independent Inc selected: the rule recognizes the shape and drops the
// checker's false report, so the file carries no gap and the run passes.
func TestCheckPackageSuppressedImportKeyReportPasses(t *testing.T) {
	root := workspace(t, map[string]string{
		"header.go": "package demo\n\nimport \"net/http\"\n\nfunc Header(s string) map[string]string {\n\tlabel := s\n\treturn map[string]string{http.MethodGet: label}\n}\n",
		"inc.go":    "package demo\n\nfunc Inc(x int) int { return x + 1 }\n",
	})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--package", "--max-time="+budgetToken, "inc.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	if !strings.Contains(flatten(stdout), "1 within") {
		t.Errorf("the independent declaration lost its finding:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckNamesTheFileEachLimitationBelongsTo covers the attribution of the
// limitation block: a run over several files states it once per file, so a block
// that does not name its file cannot be told apart from another file's.
func TestCheckNamesTheFileEachLimitationBelongsTo(t *testing.T) {
	root := workspace(t, map[string]string{
		"imports.go": "package demo\n\nimport \"strings\"\n\n// Trim tidies a name.\nfunc Trim(s string) string {\n\treturn strings.TrimSpace(s)\n}\n",
		"gap.go":     "package sample\n\nvar X int = \"cannot\"\n\n// Independent returns a constant.\nfunc Independent() int {\n\treturn 1\n}\n",
	})
	before := snapshotTree(t, root)
	stdout, _, code := execute(t, "check", "--max-time="+budgetToken, "imports.go", "gap.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d", code, checkInconclusive)
	}
	if count := strings.Count(stdout, "analyzed with limitations"); count != 2 {
		t.Errorf("the limitation block is stated %d times, want once per file:\n%s", count, stdout)
	}
	for _, want := range []string{
		"imports.go: analyzed with limitations:",
		"gap.go: analyzed with limitations:",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckUnresolvedImportsDoNotMakeAFileIllTyped covers the other half of the
// gap treatment: a valid file that imports something this analysis does not load
// keeps its findings and its run, and the import is a stated single-file
// limitation rather than a defect in the file.
func TestCheckUnresolvedImportsDoNotMakeAFileIllTyped(t *testing.T) {
	importing := "package demo\n\nimport \"strings\"\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n"
	root := workspace(t, map[string]string{"imports.go": importing})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "imports.go")

	// The file loaded, parsed, and analyzed, and its declaration is within the
	// budget, so the only thing keeping the run from passing is the limitation the
	// report already states once.
	if code != exitSuccess && code != checkInconclusive {
		t.Errorf("exit code = %d, want a check outcome rather than a failure", code)
	}
	if !strings.Contains(stdout, "imports.go: func Answer") || !strings.Contains(stdout, "1 within") {
		t.Errorf("the declaration lost its finding:\n%s", stdout)
	}
	if !strings.Contains(stdout, "imports were not loaded: 1 import") {
		t.Errorf("the import limitation is not stated:\n%s", stdout)
	}
	if strings.Contains(stderr, "type error") || strings.Contains(stderr, "not certified") {
		t.Errorf("a valid file was labelled ill typed for its import:\n%s", stderr)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckSelectionErrorsKeepDiagnosticsAndSiblings covers the mixed batch: a
// syntax error, a nonexistent file, and two valid files. Every diagnostic is
// reported, the successful siblings are still evaluated, and the run fails for the
// operational errors without printing a contradictory outcome.
func TestCheckSelectionErrorsKeepDiagnosticsAndSiblings(t *testing.T) {
	root := workspace(t, map[string]string{
		"broken.go": "package demo\n\nfunc Broken() { if { }\n",
		"scalar.go": "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
		"loop.go":   "package demo\n\n// Total sums a slice.\nfunc Total(xs []int) int {\n\ttotal := 0\n\tfor _, x := range xs {\n\t\ttotal += x\n\t}\n\treturn total\n}\n",
	})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken,
		"broken.go", "missing.go", "scalar.go", "loop.go")

	// The operational failures fail the run.
	if code != exitFailure {
		t.Errorf("exit code = %d, want %d", code, exitFailure)
	}
	// Every bad target is reported, not only the missing path.
	for _, want := range []string{"broken.go", "missing.go", "does not parse completely", "does not exist"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not report %q:\n%s", want, stderr)
		}
	}
	// The successful siblings are still evaluated after the selection errors, each
	// with its own finding.
	for _, want := range []string{
		"scalar.go: func Answer",
		"loop.go: func Total",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	// A failed run states no outcome at all, so nothing contradicts the failures.
	if strings.Contains(stdout, "outcome: pass") {
		t.Errorf("a failed run printed a contradictory outcome:\n%s", stdout)
	}
	if !strings.Contains(stdout, "run failed") {
		t.Errorf("the failed run does not say so:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckBadTargetsAndInvalidFlagsAreDistinct covers the two ways a run can be
// refused for what it was given: a bad target is a target error found during
// selection, and an invalid flag is an invocation error refused before any work.
func TestCheckBadTargetsAndInvalidFlagsAreDistinct(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})
	before := snapshotTree(t, root)

	// A bad target is reported as a target error, and the files that were resolved
	// are still evaluated: the diagnostic names the target and the run says it
	// failed rather than printing an outcome.
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go", "missing.go")
	if code != exitFailure {
		t.Errorf("bad target: code=%d, want %d", code, exitFailure)
	}
	if !strings.Contains(stderr, "missing.go") || !strings.Contains(stderr, "target does not exist") {
		t.Errorf("the bad target is not reported as a target error:\n%s", stderr)
	}
	if !strings.Contains(stdout, "demo.go: func Answer") {
		t.Errorf("the resolved sibling was not evaluated:\n%s", stdout)
	}
	if strings.Contains(stdout, "outcome:") {
		t.Errorf("a failed run printed an outcome:\n%s", stdout)
	}

	// An invalid flag is refused before anything is selected, even when a valid
	// target is also present and even when the flag comes after it.
	stdout, stderr, code = execute(t, "check", "demo.go", "--max-time=n")
	if code != exitFailure || stdout != "" {
		t.Errorf("late invalid flag: code=%d stdout=%q, want a refusal with no report", code, stdout)
	}
	if !strings.Contains(stderr, "--max-time") {
		t.Errorf("the invalid flag is not reported:\n%s", stderr)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckReportsEachDeclarationsOwnReason distinguishes a conditional
// length read, conditional indexed sums in both directions and an unsupported loop.
func TestCheckReportsEachDeclarationsOwnReason(t *testing.T) {
	const sources = `package demo

func Length(xs []int) int { return len(xs) }

func Total(xs []int) int {
	total := 0
	for i := 0; i < len(xs); i++ {
		total += xs[i]
	}
	return total
}

func Backward(xs []int) int {
	total := 0
	for i := len(xs); i > 0; i-- {
		total += xs[i-1]
	}
	return total
}

func Doubled(xs []int) int {
	total := 0
	for i := 0; i < len(xs); i++ {
		total += 2 * xs[i]
	}
	return total
}
`
	root := workspace(t, map[string]string{"demo.go": sources})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	// Join each declaration line with its indented explanation.
	var findings []string
	var current []string
	for _, line := range strings.Split(stdout, "\n") {
		declaration := strings.HasPrefix(line, "  demo.go: func ")
		reason := !declaration && strings.HasPrefix(line, "      ")
		switch {
		case declaration:
			if len(current) > 0 {
				findings = append(findings, strings.Join(current, " "))
			}
			current = []string{strings.TrimSpace(line)}
		case reason:
			if len(current) == 0 {
				continue
			}
			current = append(current, strings.TrimSpace(line))
		default:
			if len(current) > 0 {
				findings = append(findings, strings.Join(current, " "))
				current = nil
			}
		}
	}
	if len(current) > 0 {
		findings = append(findings, strings.Join(current, " "))
	}
	if len(findings) != 4 {
		t.Fatalf("got %d findings, want 4:\n%s", len(findings), stdout)
	}
	for i, want := range [][]string{
		{"func Length,", "Θ(1) (conditional)", "shadowed"},
		{"func Total,", "Θ(1 + n) (conditional)", "n = len(xs)", "shadowed"},
		{"func Backward,", "Θ(1 + n) (conditional)", "n = len(xs)", "shadowed"},
		{"func Doubled,", "unknown", "loop"},
	} {
		for _, part := range want {
			if !strings.Contains(findings[i], part) {
				t.Errorf("finding %q is missing %q", findings[i], part)
			}
		}
	}
	if strings.Contains(strings.Join(findings, " "), "no budget") {
		t.Errorf("unexpected no-budget explanation with a selected budget:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestInvalidCheckFlagsFailBeforeAnyWork covers the invocations that must be
// refused before a file is selected, loaded, or analyzed: an empty, unsupported,
// or repeated budget, a malformed flag, an empty target, and a missing target.
func TestInvalidCheckFlagsFailBeforeAnyWork(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})
	before := snapshotTree(t, root)

	cases := [][]string{
		{"check"},
		{"check", ""},
		{"check", "--max-time="},
		{"check", "--max-time"},
		{"check", "--max-time=n"},
		{"check", "--max-time=O(1)"},
		{"check", "--max-time=constant", "--max-time=constant", "demo.go"},
		{"check", "--max-time=constant", "--max-time=n", "demo.go"},
		{"check", "--max-time=n", "--max-time=constant", "demo.go"},
		{"check", "--bogus", "demo.go"},
		{"check", "-x", "demo.go"},
		{"check", "--detail=summary", "demo.go"},
		{"check", "demo.go", "--dry-run"},
	}
	for _, args := range cases {
		stdout, stderr, code := execute(t, args...)
		if code != exitFailure || stdout != "" || stderr == "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want an argument failure on stderr only",
				args, code, stdout, stderr)
		}
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckBudgetMayPrecedeOrFollowTargets covers the argument shape: the budget
// flag is accepted on either side of a target until --, every argument after --
// is a target including one that begins with "-", and the targets named before
// -- are kept.
func TestCheckBudgetMayPrecedeOrFollowTargets(t *testing.T) {
	root := workspace(t, map[string]string{
		"a.go":         constantFile,
		"-weird.go":    constantFile,
		"separated.go": constantFile,
	})
	before := snapshotTree(t, root)

	stdout, _, code := execute(t, "check", "--max-time="+budgetToken, "a.go")
	if code != exitSuccess || !strings.Contains(stdout, "a.go: func Answer") {
		t.Fatalf("budget before target: code=%d stdout=%q", code, stdout)
	}
	stdout, _, code = execute(t, "check", "separated.go", "--max-time="+budgetToken)
	if code != exitSuccess || !strings.Contains(stdout, "separated.go: func Answer") {
		t.Fatalf("budget after target: code=%d stdout=%q", code, stdout)
	}
	stdout, _, code = execute(t, "check", "--max-time="+budgetToken, "a.go", "--", "-weird.go")
	if code != exitSuccess || !strings.Contains(stdout, "a.go: func Answer") ||
		!strings.Contains(stdout, "-weird.go: func Answer") {
		t.Fatalf("targets on both sides of --: code=%d stdout=%q", code, stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckWithoutABudgetIsInconclusive covers the bare check: it is a useful
// read-only inventory of the named declarations with accurate counts, it says no
// budget was selected and names the option that enables one, and it certifies
// nothing.
func TestCheckWithoutABudgetIsInconclusive(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": mixed})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "demo.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"no budget selected",
		"--max-time=constant to evaluate against it",
		"evaluated 5 declarations: 0 within, 0 over, 5 inconclusive",
		"0 files could not be evaluated",
		"outcome: inconclusive",
		// Every named declaration is inventoried with its own bound.
		"func Length", "func Width", "func Total", "func (*counter) Add", "func (tally) Add",
		"Θ(1) (conditional)", "unknown",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	// No declaration is certified without a budget.
	if strings.Contains(flat, "within budget") || strings.Contains(flat, "outcome: pass") {
		t.Errorf("a run with no budget certified a declaration:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckPassesEveryEstablishedConstant covers the outcome a selected budget
// can reach today: a declaration whose bound is an established inclusive Θ(1)
// with evidence is within the constant budget, and a run over nothing but those
// declarations passes. Two methods that share a name are told apart by their
// receivers, and each is evaluated on its own.
func TestCheckPassesEveryEstablishedConstant(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	for _, want := range []string{
		"demo.go: func Answer, line 4: Θ(1)",
		"demo.go: func (*counter) Add, line 11: Θ(1)",
		"demo.go: func (tally) Add, line 18: Θ(1)",
		// A declaration within the budget carries no reason: the bound on its own
		// line already says what happened, so nothing is restated beneath it.
		// The budget is stated as the upper limit it selects, not as the tight
		// bound the analysis reports for a constant declaration.
		"budget: constant time O(1) per invocation",
		"evaluated 3 declarations: 3 within, 0 over, 0 inconclusive",
		"3 established, 0 conditional, 0 unknown",
		"0 files could not be evaluated",
		"outcome: pass",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)
}

// sumLinear is the canonical sum: one range loop over the declaration's own slice
// parameter with straight-line fixed-width scalar body work, the exact shape the
// linear proof is stated for.
const sumLinear = `package demo

// Sum adds a slice.
func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`

// TestCheckReportsAProvenLinearExceedance covers the finding a real violation
// produces: the proved Θ(1 + n) bound grows with an input size, so it exceeds the
// constant time budget, and the finding names the declaration, its physical
// position, the bound, the size it grows in and the scope it is measured over, the
// budget it is compared against, and the run states its outcome and exits 2.
//
// The same file under a bare check stays an inventory: the proved bound is reported
// with its size, nothing is decided against a policy, and the run is inconclusive,
// because a violation requires a selected budget.
func TestCheckReportsAProvenLinearExceedance(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": sumLinear})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"demo.go: func Sum, line 4: Θ(1 + n)",
		"n = len(values), measured over one invocation of the declaration",
		"exceeds the O(1) per invocation budget selected with --max-time=constant",
		"budget: constant time O(1) per invocation, selected with --max-time=constant",
		"evaluated 1 declaration: 0 within, 1 over, 0 inconclusive (1 established, 0 conditional, 0 unknown)",
		"0 files could not be evaluated, 0 with a type-checking gap",
		"outcome: needs improvement",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)

	stdout, stderr, code = execute(t, "check", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("bare check: exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat = flatten(stdout)
	for _, want := range []string{
		"demo.go: func Sum, line 4: Θ(1 + n)",
		"n = len(values), measured over one invocation of the declaration",
		"budget: none selected",
		"evaluated 1 declaration: 0 within, 0 over, 1 inconclusive (1 established, 0 conditional, 0 unknown)",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the bare check does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(flat, "outcome: pass") || strings.Contains(flat, "needs improvement") {
		t.Errorf("the bare check decided a declaration:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// halveLogarithmic is the canonical halving loop: one recognized halving loop as the
// declaration's first statement with a closing return of the same parameter, the exact
// shape the logarithmic proof and its narrow lift are stated for.
const halveLogarithmic = `package demo

// Halve divides n by two while n is greater than one.
func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`

// TestCheckReportsAProvenLogarithmicExceedance covers the second finding a real
// violation produces: the proved Θ(1 + log₂ N) bound grows with the logarithm of an
// input size, so it exceeds the constant time budget, and the finding names the
// declaration, its physical position, the bound, the size it grows in and the scope it
// is measured over, the budget it is compared against, and the run states its outcome
// and exits 2. The size and the definition come from the bound's own typed dimension,
// so a reader is told N is the maximum of one and the value the parameter held.
//
// The same file under a bare check stays an inventory, and the same file with the loop
// beside another growing part stays inconclusive: a composition the rules refuse is
// unknown, and unknown is never a violation.
func TestCheckReportsAProvenLogarithmicExceedance(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": halveLogarithmic})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"demo.go: func Halve, line 4: Θ(1 + log₂ N)",
		"N = max(1, n), measured over one invocation of the declaration",
		"exceeds the O(1) per invocation budget selected with --max-time=constant",
		"evaluated 1 declaration: 0 within, 1 over, 0 inconclusive (1 established, 0 conditional, 0 unknown)",
		"outcome: needs improvement",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)

	stdout, stderr, code = execute(t, "check", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("bare check: exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if flat := flatten(stdout); !strings.Contains(flat, "budget: none selected") ||
		!strings.Contains(flat, "outcome: inconclusive") {
		t.Errorf("the bare check did not state that it applied no policy:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)

	// The same loop beside a proved linear one is a sum this analysis does not perform,
	// so the declaration stays unknown and the run stays inconclusive: a composition the
	// rules refuse is never a violation, however two proved parts sit beside each other.
	mixed := strings.Replace(strings.Replace(halveLogarithmic,
		"func Halve(n int) int {", "func Halve(n int, other []int) int {", 1),
		"\t}\n\treturn n\n}",
		"\t}\n\ttotal := 0\n\tfor _, v := range other {\n\t\ttotal += v\n\t}\n\treturn total\n}", 1)
	workspace(t, map[string]string{"demo.go": mixed})
	stdout, stderr, code = execute(t, "check", "--max-time="+budgetToken, "demo.go")
	if code != checkInconclusive {
		t.Fatalf("mixed body: exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if !strings.Contains(stdout, "func Halve") {
		t.Errorf("the mixed declaration is not reported:\n%s", stdout)
	}
	if strings.Contains(stdout, "outcome: needs improvement") {
		t.Errorf("a body the rules refuse is a violation:\n%s", stdout)
	}
}

// undecidedFile is the fixture the "never a pass" rule is reasoned against: one
// established constant, one supported bound that rests on an assumption, and one
// declaration the rules do not support. None of the three grows with an input size,
// so no exceedance is reachable through it and every one of them stays undecided.
const undecidedFile = `package demo

// Answer returns a constant.
func Answer() int {
	return 42
}

// Length reports a slice length.
func Length(xs []int) int {
	n := len(xs)
	return n
}

// Width reports a row width: zero for an empty row.
func Width(xs []int) int {
	n := len(xs)
	if n != 0 {
		n++
	}
	return n
}
`

// TestCheckLeavesConditionalAndUnknownInconclusive covers the rule that an
// unknown or a conditional bound is never a pass: a declaration the rules do not
// support, and one whose supported bound rests on an assumption, are both
// inconclusive, each with the bound and the reason it carries.
func TestCheckLeavesConditionalAndUnknownInconclusive(t *testing.T) {
	workspace(t, map[string]string{"demo.go": undecidedFile})
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		// The established constant passes; the rest do not, and the split of the
		// inconclusive ones says which are conditional and which are unknown.
		"evaluated 3 declarations: 1 within, 0 over, 2 inconclusive",
		"1 established, 1 conditional, 1 unknown",
		"outcome: inconclusive",
		// A conditional bound names the bound it carries and the assumption it
		// rests on, and an unknown one names the construct the rules do not cover.
		"func Length",
		"Θ(1) (conditional)",
		"conditional bound, not established",
		"shadowed",
		"GoBigO combines branch costs",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	// Nothing is invented as a violation: an unknown bound is not an exceedance.
	if strings.Contains(flat, "over budget") || strings.Contains(flat, "outcome: needs improvement") {
		t.Errorf("a missing or conditional bound was read as a violation:\n%s", stdout)
	}
}

// TestCheckReportsEachFileLimitationOnce states the file-level evidence gap at
// the file it concerns rather than repeating it per declaration: the imports a
// file declares and never loaded, and the type problems the checker reported.
func TestCheckReportsEachFileLimitationOnce(t *testing.T) {
	workspace(t, map[string]string{
		"imports.go": "package demo\n\nimport \"strings\"\n\n// Trim tidies a name.\nfunc Trim(s string) string {\n\treturn strings.TrimSpace(s)\n}\n",
		"sum.go":     "package demo\n\n// Sum adds a pair.\nfunc Sum(a int, b int) int {\n\treturn a + b\n}\n",
	})
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "imports.go", "sum.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	limitations := strings.Count(stdout, "analyzed with limitations")
	if limitations != 1 {
		t.Errorf("the limitations block is stated %d times, want once:\n%s", limitations, stdout)
	}
	if !strings.Contains(stdout, "imports were not loaded: 1 import") {
		t.Errorf("the import limitation is not stated:\n%s", stdout)
	}
	// The declaration that depends on the import is inconclusive; the sibling
	// file's supported declaration is still evaluated.
	if !strings.Contains(stdout, "evaluated 2 declarations: 1 within, 0 over, 1 inconclusive") {
		t.Errorf("the counts do not cover both files:\n%s", stdout)
	}
}

// TestCheckGapNeverErasesProvenFindings covers the conservative treatment of a
// file that could not be evaluated: the run fails, its reason goes to stderr, and
// the findings the files that did load produced are still reported.
func TestCheckGapNeverErasesProvenFindings(t *testing.T) {
	root := workspace(t, map[string]string{
		"good.go":   constantFile,
		"broken.go": "package demo\n\nfunc Broken( {\n}\n",
	})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "broken.go", "good.go")

	if code != exitFailure {
		t.Errorf("exit code = %d, want %d: an unevaluated file fails the run", code, exitFailure)
	}
	if !strings.Contains(stderr, "broken.go") || !strings.Contains(stderr, "does not parse completely") {
		t.Errorf("the unevaluated file is not reported on stderr:\n%s", stderr)
	}
	// The proven findings of the file that did load survive the gap. A failed run
	// still reports what it proved, and it states no outcome over the failure.
	for _, want := range []string{
		"good.go: func Answer, line 4: Θ(1)",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "outcome:") {
		t.Errorf("a failed run printed an outcome:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckEmptySelectionEvaluatesNothing covers the case where selection
// selected no file at all: the notices are the whole selection answer, and the
// run evaluated nothing, so it is inconclusive rather than a pass.
func TestCheckEmptySelectionEvaluatesNothing(t *testing.T) {
	root := physicalTempDir(t)
	write(t, filepath.Join(root, "a.go"), "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n")
	if err := os.Symlink(filepath.Join(root, "a.go"), filepath.Join(root, "link.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	t.Chdir(root)

	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "link.go")
	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if !strings.Contains(stderr, "symbolic link") {
		t.Errorf("the skipped link is not reported:\n%s", stderr)
	}
	if !strings.Contains(stdout, "evaluated 0 declarations") || !strings.Contains(stdout, "outcome: inconclusive") {
		t.Errorf("the empty selection is not reported as inconclusive:\n%s", stdout)
	}

	// A file with no named declarations evaluates nothing either.
	write(t, filepath.Join(root, "empty.go"), "package demo\n")
	stdout, _, code = execute(t, "check", "--max-time="+budgetToken, "empty.go")
	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d", code, checkInconclusive)
	}
	if !strings.Contains(stdout, "evaluated 0 declarations") {
		t.Errorf("a file with no declarations did not report an empty evaluation:\n%s", stdout)
	}
}

// TestCheckIsDeterministic covers the reproducibility a CI consumer depends on:
// the same source produces byte-identical output across runs, and the report
// carries no path, timestamp, or environment detail beyond the display path.
//
// The fixture holds all four shapes the report renders — an established constant, a
// conditional bound, an unknown one, and a bound that grows — so the repetition is
// checked over every kind of line at once rather than over one.
func TestCheckIsDeterministic(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": mixed})
	before := snapshotTree(t, root)

	first, _, code := execute(t, "check", "--max-time="+budgetToken, ".")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d", code, checkNeedsImprovement)
	}
	for attempt := 0; attempt < 3; attempt++ {
		again, _, code := execute(t, "check", "--max-time="+budgetToken, ".")
		if code != checkNeedsImprovement || again != first {
			t.Fatalf("run %d is not identical: code=%d", attempt, code)
		}
	}
	if strings.Contains(first, root) {
		t.Errorf("the report carries a machine path:\n%s", first)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCheckStatusesMatchTheDocumentedOutcomes covers the exit-status contract on
// its own. The needs-improvement outcome is reachable through the CLI — a proved
// linear bound exceeds the constant budget — but the mapping from an outcome to
// its status is checked directly for every documented outcome, including the zero
// value no run constructs.
func TestCheckStatusesMatchTheDocumentedOutcomes(t *testing.T) {
	cases := []struct {
		outcome complexityqa.Outcome
		want    int
	}{
		{complexityqa.OutcomePass, exitSuccess},
		{complexityqa.OutcomeNeedsImprovement, checkNeedsImprovement},
		{complexityqa.OutcomeInconclusive, checkInconclusive},
		{complexityqa.OutcomeNone, checkInconclusive},
	}
	for _, testCase := range cases {
		if got := checkStatus(complexityqa.Summary{Outcome: testCase.outcome}); got != testCase.want {
			t.Errorf("%v: status = %d, want %d", testCase.outcome, got, testCase.want)
		}
	}
	if exitSuccess != 0 || exitFailure != 1 || checkNeedsImprovement != 2 || checkInconclusive != 3 {
		t.Errorf("statuses are %d/%d/%d/%d, want the documented 0/1/2/3",
			exitSuccess, exitFailure, checkNeedsImprovement, checkInconclusive)
	}
}

// TestCheckEvaluatesOnlyNamedDeclarations covers what a check evaluates: the
// functions and methods the source declares, each once, and nothing else. The
// statements, expressions, and function literals inside them are not named
// declarations, and `explain` is what reports them; counting one as a declaration
// would inflate the tally and evaluate work the program performs inside a call
// rather than the call itself.
func TestCheckEvaluatesOnlyNamedDeclarations(t *testing.T) {
	source := "package demo\n\nimport \"fmt\"\n\n// Run does work inside a closure and a call.\nfunc Run(xs []int) {\n\ttotal := 0\n\tfor _, x := range xs {\n\t\ttotal += x\n\t}\n\trun := func() int { return total }\n\tfmt.Println(run())\n}\n"
	workspace(t, map[string]string{"demo.go": source})
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	// One named declaration, and no closure, statement, or expression counted.
	if !strings.Contains(stdout, "evaluated 1 declaration: 0 within") {
		t.Errorf("the tally does not count only the named declaration:\n%s", stdout)
	}
	for _, unwanted := range []string{"closure", "statement,", "expression,"} {
		if strings.Contains(stdout, unwanted) {
			t.Errorf("the report names a non-declaration target %q:\n%s", unwanted, stdout)
		}
	}
	// The declaration's own bound is reported, and the loop inside it is why it
	// is unknown rather than a bound.
	if !strings.Contains(stdout, fmt.Sprintf("demo.go: func Run, line %d: unknown", lineOf(t, source, "func Run"))) {
		t.Errorf("the declaration is not reported with its bound:\n%s", stdout)
	}
}

// TestCheckSelectionPolicyIsTheSharedOne covers the selection rules check inherits
// rather than reimplements: a generated file is excluded from automatic discovery
// but selected and reported when named explicitly, a symbolic link is a notice and
// is never followed, and overlapping targets select each file once.
func TestCheckSelectionPolicyIsTheSharedOne(t *testing.T) {
	root := physicalTempDir(t)
	constant := "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n"
	write(t, filepath.Join(root, "a.go"), constant)
	write(t, filepath.Join(root, "gen.go"),
		"// Code generated by gobigo. DO NOT EDIT.\n\n"+constant)
	if err := os.Symlink(filepath.Join(root, "a.go"), filepath.Join(root, "link.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	t.Chdir(root)

	// Automatic discovery skips the generated file and the link.
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, ".")
	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if strings.Contains(stdout, "gen.go") {
		t.Errorf("a generated file was selected by discovery:\n%s", stdout)
	}
	if count := strings.Count(stdout, "a.go: func Answer"); count != 1 {
		t.Errorf("a.go is evaluated %d times, want once:\n%s", count, stdout)
	}
	if !strings.Contains(stderr, "symbolic link skipped") {
		t.Errorf("the skipped link is not reported:\n%s", stderr)
	}

	// Naming a generated file explicitly selects it, and selection says so.
	stdout, stderr, code = execute(t, "check", "--max-time="+budgetToken, "gen.go")
	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if !strings.Contains(stdout, "gen.go: func Answer") {
		t.Errorf("an explicitly selected generated file was not evaluated:\n%s", stdout)
	}
	if !strings.Contains(stderr, "generated file explicitly selected") {
		t.Errorf("the explicit generated selection is not reported:\n%s", stderr)
	}

	// Overlapping targets select each file once, so nothing is evaluated twice.
	stdout, _, code = execute(t, "check", "--max-time="+budgetToken, ".", "a.go", "./a.go")
	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d", code, exitSuccess)
	}
	if count := strings.Count(stdout, "func Answer"); count != 1 {
		t.Errorf("overlapping targets evaluated func Answer %d times, want once:\n%s", count, stdout)
	}
}

// TestCheckOutsideModuleOrRepository covers a standalone file: no go.mod, no Git
// metadata, and a check that still evaluates what the isolated evidence supports.
func TestCheckOutsideModuleOrRepository(t *testing.T) {
	root := workspace(t, map[string]string{"standalone.go": constantFile})
	for _, name := range []string{"go.mod", ".git"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s exists in the workspace: %v", name, err)
		}
	}
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "standalone.go")

	if code != exitSuccess {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if !strings.Contains(stdout, "standalone.go: func Answer, line 4: Θ(1)") {
		t.Errorf("a standalone file outside a module was not evaluated:\n%s", stdout)
	}
}

// TestCheckDoesNotChangeSourceOrMetadata covers the read-only guarantee: a check
// writes nothing, and neither the bytes, the modes, the modification times, nor
// the file identities of the tree it read change.
func TestCheckDoesNotChangeSourceOrMetadata(t *testing.T) {
	root := workspace(t, map[string]string{
		"go.mod":      "module demo\n\ngo 1.27\n",
		"go.sum":      "",
		"a.go":        constantFile,
		"nested/b.go": constantFile,
	})
	before := snapshotTree(t, root)

	// Every form of selection is exercised: a pattern, an explicit file with a
	// directory, and the whole directory. Each reads and writes nothing.
	for _, args := range [][]string{
		{"check", "--max-time=" + budgetToken, "./..."},
		{"check", "a.go", "nested"},
		{"check", "."},
	} {
		if _, _, code := execute(t, args...); code == exitFailure {
			t.Fatalf("%v: exit code = %d, want a check outcome rather than a failure", args, code)
		}
	}
	requireTreeUnchanged(t, root, before)
	if _, err := os.Lstat(filepath.Join(root, "coverage.out")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the run created a file in the tree")
	}
}

// TestCheckOutputFailuresFailTheRun covers the streams: a report or a diagnostic
// that cannot be written fails the run, whatever outcome the analysis reached.
func TestCheckOutputFailuresFailTheRun(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})

	t.Run("a failed stdout fails a passing run", func(t *testing.T) {
		var stderr bytes.Buffer
		if code := run([]string{"check", "--max-time=" + budgetToken, "demo.go"}, failingWriter{}, &stderr, version); code != exitFailure {
			t.Errorf("exit code = %d, want %d", code, exitFailure)
		}
	})
	t.Run("a failed stderr fails a real target error", func(t *testing.T) {
		var stdout bytes.Buffer
		if code := run([]string{"check", "missing.go"}, &stdout, failingWriter{}, version); code != exitFailure {
			t.Errorf("exit code = %d, want %d", code, exitFailure)
		}
	})
	t.Run("a failed stderr fails a notice", func(t *testing.T) {
		// The link is skipped by policy, so the notice is all selection has to
		// say and all it can print: when that cannot be written, the run fails
		// rather than reporting an outcome it could not deliver.
		link := filepath.Join(root, "link.go")
		if err := os.Symlink(filepath.Join(root, "demo.go"), link); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		var stdout bytes.Buffer
		if code := run([]string{"check", "--max-time=" + budgetToken, "link.go"}, &stdout, failingWriter{}, version); code != exitFailure {
			t.Errorf("exit code = %d, want %d", code, exitFailure)
		}
	})
}

// TestCheckRendersHostileNamesEscaped covers terminal safety on the one text a
// check reports that the source supplied: a declaration name and a file name can
// carry a control character, and it reaches stdout spelled out rather than as a
// control sequence.
func TestCheckRendersHostileNamesEscaped(t *testing.T) {
	workspace(t, map[string]string{"odd\x07name.go": constantFile})
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "odd\x07name.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if strings.ContainsAny(stdout, "\x07") {
		t.Errorf("stdout carries a raw control character: %q", stdout)
	}
	if !strings.Contains(stdout, `odd\x07name.go`) {
		t.Errorf("stdout does not spell the control character out: %q", stdout)
	}
}

func TestIntegerLoopBudgetAndAnnotations(t *testing.T) {
	const src = `package demo

func Count(n int) int {
	c := 0
	for range n {
		c++
	}
	return c
}
`
	root := workspace(t, map[string]string{"count.go": src})
	before := snapshotTree(t, root)
	out, errText, code := execute(t, "check", "--max-time=constant", "count.go")
	if code != checkNeedsImprovement || !strings.Contains(out, "Θ(1 + N)") ||
		!strings.Contains(out, "N = max(0, n)") || !strings.Contains(out, "1 over") {
		t.Errorf("integer budget exit %d\n%s%s", code, out, errText)
	}
	if _, errText, code = execute(t, "check", "count.go"); code != checkInconclusive {
		t.Errorf("bare check exit %d (%s)", code, errText)
	}
	out, errText, code = execute(t, "annotate", "--dry-run", "--detail=statements", "count.go")
	if code != 0 || strings.Count(out, "Time: Θ(1 + N)") != 2 || strings.Contains(out, "Iterations:") {
		t.Errorf("integer preview exit %d\n%s%s", code, out, errText)
	}
	requireTreeUnchanged(t, root, before)
}
