package main

import (
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// These tests cover the exemption directive at the command line: what a check
// says about work a developer excluded, what it refuses to say, and how an
// attempted exclusion that is not a valid directive is reported.
//
// The fixtures are the shapes the help documents, and every expectation below is
// the report a real run produced rather than a paraphrase of it.

// exemptSibling is a declaration excluded whole by a directive in its doc group,
// beside a method that shares its name and differs only by receiver and is within
// the budget.
const exemptSibling = `package demo

type counter struct{ total int }

// Add adds to the counter.
//
//gobigo:skip-check the counter is write-only in this release
func (c *counter) Add(n int) {
	c.total += n
}

type tally struct{ total int }

// Add adds to the tally.
func (t tally) Add(n int) int {
	return t.total + n
}
`

// exemptPartial is a declaration with one directive-marked statement and one
// unmarked statement the analysis cannot resolve, so the scoped check has to stay
// unresolved even though the marked statement is gone.
const exemptPartial = `package demo

// Audit reports two calls, one of them excluded.
func Audit(rows []int) int {
	//gobigo:skip-check the first call is required by an external contract
	external(rows)
	other()
	return 1
}

// external reports how many rows there are.
func external(rows []int) int {
	return len(rows)
}

// other uses two statements, keeping the call outside the leaf rule.
func other() int {
	allowance := 1
	return allowance
}
`

// exemptConstant is a declaration whose only unmarked statement is an established
// constant return, so the scoped check can pass for the statements it assessed.
const exemptConstant = `package demo

// Audit reports a constant after excluded work.
func Audit(rows []int) int {
	//gobigo:skip-check the export format is fixed by an external contract
	_ = len(rows)
	return 1
}
`

// markedLoop is the shape a marked loop takes in real source: the directive is
// immediately above a whole loop whose header carries an initializer and a post
// statement, and the loop's body is work of its own. The loop is one statement and
// the directive binds to it, so the remainder of the body is what the check
// assesses and the declaration's own result stays unknown.
const markedLoop = `package demo

func Work(n int) int {
	//gobigo:skip-check mandatory traversal
	for i := 0; i < n; i++ {
		n--
	}
	return n
}
`

// oneLineLoop is the same marked loop written on one line, so the header, the body,
// and the closing brace share a physical line and none of them is a sibling of the
// loop.
const oneLineLoop = `package demo

func Work(n int) int {
	//gobigo:skip-check mandatory traversal
	for n > 0 { n-- }
	return n
}
`

// sharedLine is a marked statement with a genuine direct sibling that begins on the
// marked statement's own line, so which statement the directive excludes is not
// determinable.
const sharedLine = `package demo

func Work(n int) int {
	//gobigo:skip-check mandatory traversal
	for i := 0; i < n; i++ { n-- }; n++
	return n
}
`

// overlapping carries a doc-group directive and a statement directive of the same
// declaration, which state two different exclusions of one declaration.
const overlapping = `package demo

//gobigo:skip-check whole audit
func Work(n int) int {
	//gobigo:skip-check mandatory traversal
	for i := 0; i < n; i++ {
		n--
	}
	return n
}
`

// twoMarked is one declaration with two distinct direct statements, each carrying
// its own directive and its own reason.
const twoMarked = `package demo

func Work(rows []int) int {
	//gobigo:skip-check the length is required by the export format
	_ = len(rows)
	//gobigo:skip-check the slice is required by the export format
	_ = rows
	return 1
}
`

// TestAMarkedLoopBindsToTheLoopItMarks covers the binding at the command line, for
// both shapes a marked loop takes: the loop is excluded as the one statement it is,
// the checked remainder passes for the statements assessed, and the declaration's
// own result is stated as unknown context rather than decided.
func TestAMarkedLoopBindsToTheLoopItMarks(t *testing.T) {
	for _, fixture := range []struct {
		name string
		src  string
	}{
		{name: "initializer and post statement", src: markedLoop},
		{name: "one-line loop", src: oneLineLoop},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": fixture.src})
			before := snapshotTree(t, root)
			stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

			if code != exitSuccess {
				t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			flat := flatten(stdout)
			for _, want := range []string{
				"partial coverage, 1 statement excluded by directive, 1 statement assessed, " +
					"declaration bound unknown",
				"excluded line " + strconv.Itoa(lineOf(t, fixture.src, "\tfor ")) +
					" by directive: mandatory traversal",
				"line " + strconv.Itoa(lineOf(t, fixture.src, "\treturn n")) + ": Θ(1)",
				"0 declarations excluded by directive, 1 declaration partially checked: " +
					"1 statement excluded, 1 statement assessed",
				"outcome: pass (partial coverage)",
			} {
				if !strings.Contains(flat, want) {
					t.Errorf("stdout does not contain %q:\n%s", want, stdout)
				}
			}
			// Nothing is stated about what the excluded loop costs, and the
			// declaration is not certified whole.
			if strings.Contains(flat, "func Work, line "+
				strconv.Itoa(lineOf(t, fixture.src, "func Work"))+": Θ(") {
				t.Errorf("the declaration was given a whole-declaration verdict:\n%s", stdout)
			}
			requireTreeUnchanged(t, root, before)
		})
	}
}

// TestAGenuineSameLineSiblingFailsTheRun covers the refusal that keeps a
// statement-scoped directive unambiguous: a direct statement beginning on the marked
// statement's own line leaves the scope open to two readings, so the attempt is
// reported and the file is left unevaluated.
func TestAGenuineSameLineSiblingFailsTheRun(t *testing.T) {
	fixtures := map[string]string{
		"sharedLine": sharedLine,
		// A container and a statement on one line, in both orders. The container is
		// a direct statement like any other, so it is what the directive could bind
		// to as much as the statement beside it.
		"blockThenStatement": `package sample

func Cost(n int) int {
	//gobigo:skip-check required work
	{ n++ }; n++
	return n
}
`,
		"statementThenBlock": `package sample

func Cost(n int) int {
	//gobigo:skip-check required work
	n++; {}
	return n
}
`,
		"emptyThenStatement": `package sample

func Cost(n int) int {
	//gobigo:skip-check required work
	; n++
	return n
}
`,
	}
	for name, src := range fixtures {
		t.Run(name, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": src})
			before := snapshotTree(t, root)
			stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

			if code != exitFailure {
				t.Errorf("exit code = %d, want %d: an ambiguous directive fails the run", code, exitFailure)
			}
			if !strings.Contains(stderr, "ambiguous") {
				t.Errorf("stderr does not report the ambiguity:\n%s", stderr)
			}
			if strings.Contains(stdout, "outcome:") {
				t.Errorf("a failed run printed an outcome:\n%s", stdout)
			}
			requireTreeUnchanged(t, root, before)
		})
	}
}

// TestAWholeAndAStatementDirectiveOfOneDeclarationAreRejected covers the one
// exclusion per declaration rule at the command line: excluding a declaration whole
// and narrowing one of its statements state two different exclusions, so the pair is
// reported as an overlap and the run fails.
func TestAWholeAndAStatementDirectiveOfOneDeclarationAreRejected(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": overlapping})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitFailure {
		t.Errorf("exit code = %d, want %d: overlapping directives fail the run", code, exitFailure)
	}
	if !strings.Contains(stderr, "overlap") {
		t.Errorf("stderr does not report the overlap:\n%s", stderr)
	}
	if strings.Contains(stdout, "excluded by directive") {
		t.Errorf("an overlapping pair granted an exclusion:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestTwoMarkedStatementsEachKeepTheirOwnExemption covers two direct statements of
// one declaration each carrying a directive: both exclusions are reported with their
// own reason, both are counted, and the statement neither marks is assessed on its
// own result.
func TestTwoMarkedStatementsEachKeepTheirOwnExemption(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": twoMarked})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"partial coverage, 2 statements excluded by directive, 1 statement assessed",
		"excluded line " + strconv.Itoa(lineOf(t, twoMarked, "_ = len(rows)")) +
			" by directive: the length is required by the export format",
		"excluded line " + strconv.Itoa(lineOf(t, twoMarked, "_ = rows")) +
			" by directive: the slice is required by the export format",
		"line " + strconv.Itoa(lineOf(t, twoMarked, "return 1")) + ": Θ(1)",
		"1 declaration partially checked: 2 statements excluded, 1 statement assessed",
		"outcome: pass (partial coverage)",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)
}

// unmarkedRange is one of two direct range statements of a single body, the first
// excluded by a directive and the second not. Both traverse the declaration's own
// parameter, so both are reported as the statements they are, and the second must be
// assessed on its own result rather than read as absent.
const unmarkedRange = `package demo

// Walk traverses a slice twice, the first traversal excluded.
func Walk(rows []int) int {
	//gobigo:skip-check the first traversal is required by the export format
	for range rows {
	}
	for range rows {
	}
	return 1
}
`

// exemptLinearWhole is a proved linear declaration excluded whole by a directive in
// its doc group: the exclusion removes the declaration as a unit, and the proved
// bound beside it decides nothing.
const exemptLinearWhole = `package demo

//gobigo:skip-check the traversal is required by the export format
// Sum adds a slice.
func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`

// exemptLinearLoop is the same declaration with the exclusion narrowed to the loop
// itself: the remaining direct statements are established constants, so the scoped
// check passes for what it assessed while the declaration keeps no whole
// certificate.
const exemptLinearLoop = `package demo

// Sum adds a slice, the traversal excluded.
func Sum(values []int) int {
	total := 0
	//gobigo:skip-check the traversal is required by the export format
	for _, v := range values {
		total += v
	}
	return total
}
`

// TestAWholeSkipIgnoresAProvedLinearLoop covers the directive's precedence over the
// one bound the analysis can prove to exceed the budget: the declaration is
// excluded as a unit with its identity, location, and reason, its proved bound
// decides nothing while it is excluded, and a selection with nothing else in it
// evaluates nothing and stays inconclusive.
func TestAWholeSkipIgnoresAProvedLinearLoop(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": exemptLinearWhole})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat := flatten(stdout)
	excluded := "demo.go: func Sum, line " + strconv.Itoa(lineOf(t, exemptLinearWhole, "func Sum")) +
		": excluded by directive, line " + strconv.Itoa(lineOf(t, exemptLinearWhole, "//gobigo:skip-check")) +
		": the traversal is required by the export format"
	for _, want := range []string{
		excluded,
		"evaluated 0 declarations: 0 within, 0 over, 0 inconclusive",
		"1 declaration excluded by directive, 0 declarations partially checked: " +
			"0 statements excluded, 0 statements assessed",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	// An exclusion is not a bound and not a verdict: the proved growth decides
	// nothing while the declaration is excluded whole.
	if strings.Contains(flat, "Θ(1 + n)") || strings.Contains(flat, "needs improvement") {
		t.Errorf("an excluded linear declaration was decided:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestAStatementSkipPassesTheRemainderOfALinearDeclaration covers the scoped pass
// over the shape the linear proof produces: the proved loop is excluded as one
// statement, the remaining direct statements are established constants, and the run
// passes for what it assessed, labelled partial. The declaration's own bound is
// stated as context with its size and scope, and the exclusion decides nothing the
// analysis did not prove.
func TestAStatementSkipPassesTheRemainderOfALinearDeclaration(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": exemptLinearLoop})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"partial coverage, 1 statement excluded by directive, 2 statements assessed, " +
			"declaration bound Θ(1 + n)",
		"n = len(values), measured over one invocation of the declaration",
		"excluded line " + strconv.Itoa(lineOf(t, exemptLinearLoop, "for _, v := range values {")) +
			" by directive: the traversal is required by the export format",
		"line " + strconv.Itoa(lineOf(t, exemptLinearLoop, "total := 0")) + ": Θ(1)",
		"line " + strconv.Itoa(lineOf(t, exemptLinearLoop, "return total")) + ": Θ(1)",
		"0 declarations excluded by directive, 1 declaration partially checked: " +
			"1 statement excluded, 2 statements assessed",
		"outcome: pass (partial coverage)",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)
}

// exemptLogarithmicWhole is a proved logarithmic declaration excluded whole, and
// exemptLogarithmicLoop is the same declaration with the exclusion narrowed to the
// loop itself. The loop is the body's only statement, so the narrowed check assesses
// the closing return alone: a constant, so the run passes for what it assessed and
// states no whole certificate.
const (
	exemptLogarithmicWhole = `package demo

//gobigo:skip-check the halving schedule is fixed by an external contract
// Halve divides n by two while n is greater than one.
func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`
	exemptLogarithmicLoop = `package demo

// Halve divides n by two while n is greater than one, the loop excluded.
func Halve(n int) int {
	//gobigo:skip-check the halving schedule is fixed by an external contract
	for n > 1 {
		n /= 2
	}
	return n
}
`
)

// TestAWholeSkipIgnoresAProvedLogarithmicLoop covers the directive's precedence over
// the logarithmic bound: the declaration is excluded as a unit with its identity, its
// location, and its reason, its proved bound decides nothing while it is excluded, and
// a selection with nothing else in it evaluates nothing and stays inconclusive.
func TestAWholeSkipIgnoresAProvedLogarithmicLoop(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": exemptLogarithmicWhole})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"demo.go: func Halve, line " + strconv.Itoa(lineOf(t, exemptLogarithmicWhole, "func Halve")) +
			": excluded by directive, line " +
			strconv.Itoa(lineOf(t, exemptLogarithmicWhole, "//gobigo:skip-check")) +
			": the halving schedule is fixed by an external contract",
		"evaluated 0 declarations: 0 within, 0 over, 0 inconclusive",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(flat, "Θ(1 + log₂") || strings.Contains(flat, "needs improvement") {
		t.Errorf("an excluded logarithmic declaration was decided:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestAStatementSkipPassesTheRemainderOfALogarithmicDeclaration covers the scoped pass
// over the shape the logarithmic proof produces: the loop is excluded as one statement,
// the closing return is an established constant, and the run passes for what it
// assessed, labelled partial. The declaration's own bound is stated as context with its
// size and its scope, and the exclusion decides nothing the analysis did not prove.
func TestAStatementSkipPassesTheRemainderOfALogarithmicDeclaration(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": exemptLogarithmicLoop})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"partial coverage, 1 statement excluded by directive, 1 statement assessed, " +
			"declaration bound Θ(1 + log₂ N)",
		"N = max(1, n), measured over one invocation of the declaration",
		"excluded line " + strconv.Itoa(lineOf(t, exemptLogarithmicLoop, "for n > 1 {")) +
			" by directive: the halving schedule is fixed by an external contract",
		"line " + strconv.Itoa(lineOf(t, exemptLogarithmicLoop, "return n")) + ": Θ(1)",
		"outcome: pass (partial coverage)",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	requireTreeUnchanged(t, root, before)
}

// TestAnUnmarkedRangeStatementIsStillAssessed covers the regression a distinct
// statement kind would cause, and the exemption it doubles as a guard for.
//
// A scoped check matches a directive's statements to the analysis by the kind the
// analysis reports them under, so a range statement reported under another kind is
// not found, and the statement the developer did not exclude would then be reported
// as missing instead of assessed.
//
// Reasoning: the excluded traversal is reported as excluded with its own reason, the
// unmarked one is assessed on the result the analysis established for it, and neither
// is stated as having no result. That unmarked traversal is a proved Θ(1 + n), so the
// exclusion beside it hides nothing: the run reports the exceedance and does not pass.
// The declaration itself stays undecided, because two traversals are not the one loop
// the declaration's bound is composed from.
func TestAnUnmarkedRangeStatementIsStillAssessed(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": unmarkedRange})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q):\n%s", code, checkNeedsImprovement, stderr, stdout)
	}
	// The two traversals are spelled alike, so the one the directive did not name is
	// the later of the two occurrences rather than the first.
	last := strings.LastIndex(unmarkedRange, "for range rows {")
	if last < 0 {
		t.Fatal("the fixture holds no range statement")
	}
	secondLine := 1 + strings.Count(unmarkedRange[:last], "\n")
	flat := flatten(stdout)
	for _, want := range []string{
		"partial coverage, 1 statement excluded by directive, 2 statements assessed",
		"excluded line " + strconv.Itoa(lineOf(t, unmarkedRange, "for range rows {")) +
			" by directive: the first traversal is required by the export format",
		"line " + strconv.Itoa(secondLine) +
			": Θ(1 + n), n = len(rows), measured over one execution of the statement",
		"line " + strconv.Itoa(lineOf(t, unmarkedRange, "return 1")) + ": Θ(1)",
		"outcome: needs improvement",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(flat, "no result reported") {
		t.Errorf("an assessed statement was reported as missing:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// sumInitializerExcluded is Sum with the exclusion narrowed to its initializer, so
// the proved loop stays assessed and the run has to name that statement itself.
const sumInitializerExcluded = `package demo

// Sum adds a slice, its initializer excluded.
func Sum(values []int) int {
	//gobigo:skip-check the initializer is a fixed store
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`

// sumUnexcluded is Sum exactly as the analysis proves it, with no directive at all.
const sumUnexcluded = `package demo

// Sum adds a slice.
func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`

// TestSumIsReportedInEveryForm covers the one declaration the linear proof produces
// as a bare declaration, as a partially checked one whose initializer was excluded,
// and as a partially checked one whose loop was excluded.
//
// Reasoning: the three forms differ in what the check evaluates and not in what the
// analysis proved, so the bound and its size are stated the same way in all three —
// including with no budget selected, where nothing is compared but the size is still
// a fact about the bound. What differs is the outcome and the tally it belongs to.
// The bare form is a whole-declaration exceedance and the run states one evaluated
// declaration; excluding the initializer leaves the loop assessed, and that statement
// is named on its own line with its physical line, its size, and the budget it
// exceeds, with the statements tallied apart from the declarations so that "0 over"
// among the declarations cannot hide it; excluding the loop leaves two established
// constants and the run passes for what it assessed. A bare inventory with no budget
// selected decides nothing and stays inconclusive, and the statement counts in each
// tally are the counts of the statements the fixture really holds.
func TestSumIsReportedInEveryForm(t *testing.T) {
	declaration := "func Sum, line " +
		strconv.Itoa(lineOf(t, sumUnexcluded, "func Sum"))
	loopLine := lineOf(t, sumInitializerExcluded, "for _, v := range values {")
	initializerLine := lineOf(t, sumInitializerExcluded, "total := 0")
	returnLine := lineOf(t, sumInitializerExcluded, "return total")

	t.Run("bare with no budget selected", func(t *testing.T) {
		workspace(t, map[string]string{"demo.go": sumUnexcluded})
		stdout, stderr, code := execute(t, "check", "demo.go")

		if code != checkInconclusive {
			t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
		}
		flat := flatten(stdout)
		for _, want := range []string{
			declaration + ": Θ(1 + n)",
			"n = len(values), measured over one invocation of the declaration",
			"evaluated 1 declaration: 0 within, 0 over, 1 inconclusive",
			"outcome: inconclusive",
		} {
			if !strings.Contains(flat, want) {
				t.Errorf("stdout does not contain %q:\n%s", want, stdout)
			}
		}
		if strings.Contains(flat, "exceeds the") {
			t.Errorf("a run with no budget selected stated an exceedance:\n%s", stdout)
		}
	})

	t.Run("whole declaration over the budget", func(t *testing.T) {
		workspace(t, map[string]string{"demo.go": sumUnexcluded})
		stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

		if code != checkNeedsImprovement {
			t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
		}
		flat := flatten(stdout)
		for _, want := range []string{
			declaration + ": Θ(1 + n)",
			"n = len(values), measured over one invocation of the declaration",
			"exceeds the O(1) per invocation budget selected with --max-time=constant",
			"evaluated 1 declaration: 0 within, 1 over, 0 inconclusive",
			"outcome: needs improvement",
		} {
			if !strings.Contains(flat, want) {
				t.Errorf("stdout does not contain %q:\n%s", want, stdout)
			}
		}
		if strings.Contains(flat, "assessed") {
			t.Errorf("a whole-declaration run stated a statement tally:\n%s", stdout)
		}
	})

	t.Run("initializer excluded and the loop assessed", func(t *testing.T) {
		workspace(t, map[string]string{"demo.go": sumInitializerExcluded})
		stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

		if code != checkNeedsImprovement {
			t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
		}
		flat := flatten(stdout)
		for _, want := range []string{
			"partial coverage, 1 statement excluded by directive, 2 statements assessed, " +
				"declaration bound Θ(1 + n)",
			"n = len(values), measured over one invocation of the declaration",
			"excluded line " + strconv.Itoa(initializerLine) +
				" by directive: the initializer is a fixed store",
			"line " + strconv.Itoa(loopLine) + ": Θ(1 + n), n = len(values), measured over one execution " +
				"of the statement, exceeds the O(1) per invocation budget selected with --max-time=constant",
			"line " + strconv.Itoa(returnLine) + ": Θ(1)",
			"evaluated 0 declarations: 0 within, 0 over, 0 inconclusive",
			"1 statement excluded, 2 statements assessed",
			"assessed 2 statements: 1 within, 1 over, 0 inconclusive, 0 missing",
			"outcome: needs improvement",
		} {
			if !strings.Contains(flat, want) {
				t.Errorf("stdout does not contain %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("loop excluded and the remainder assessed", func(t *testing.T) {
		workspace(t, map[string]string{"demo.go": exemptLinearLoop})
		stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

		if code != exitSuccess {
			t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
		}
		flat := flatten(stdout)
		for _, want := range []string{
			"partial coverage, 1 statement excluded by directive, 2 statements assessed",
			"line " + strconv.Itoa(lineOf(t, exemptLinearLoop, "total := 0")) + ": Θ(1)",
			"assessed 2 statements: 2 within, 0 over, 0 inconclusive, 0 missing",
			"outcome: pass (partial coverage)",
		} {
			if !strings.Contains(flat, want) {
				t.Errorf("stdout does not contain %q:\n%s", want, stdout)
			}
		}
	})
}

// TestACarriageReturnInsideTheTokenGrantsNoExemption covers the spelling the parser
// does not retain: go/parser drops a carriage return embedded in a comment, so a
// directive split by one would read as valid if the parser's text were the
// authority. The file's own bytes decide, so every declaration is evaluated and none
// is excluded.
func TestACarriageReturnInsideTheTokenGrantsNoExemption(t *testing.T) {
	split := "package demo\n" +
		"\n" +
		"//gobigo:skip-\rcheck the export format is fixed by an external contract\n" +
		"func One(n int) int {\n" +
		"\treturn n\n" +
		"}\n\n" +
		"func Two(n int) int {\n" +
		"\treturn n\n" +
		"}\n\n" +
		"func Three(n int) int {\n" +
		"\treturn n\n" +
		"}\n"
	workspace(t, map[string]string{"demo.go": split})
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	if strings.Contains(flat, "excluded by directive") {
		t.Errorf("a directive split by a carriage return granted an exclusion:\n%s", stdout)
	}
	if !strings.Contains(flat, "evaluated 3 declarations: 3 within, 0 over, 0 inconclusive") {
		t.Errorf("the budget run did not cover all three declarations:\n%s", stdout)
	}
}

// exemptAltogether is a selection every part of which is excluded.
const exemptAltogether = `package demo

// Only goes away entirely.
//
//gobigo:skip-check the whole routine is required by an external contract
func Only(n int) int {
	return n
}
`

// TestCheckReportsAnExclusionWithoutDecidingIt covers the central report: a
// declaration a directive excludes is listed with its verified identity, its
// physical location, and the developer's own reason, and it is counted apart from
// the evaluated declarations rather than marked passed or failed.
//
// The sibling that shares the excluded method's name is still evaluated on its own
// and still passes, which is what shows the exclusion removed one unit and not the
// file.
func TestCheckReportsAnExclusionWithoutDecidingIt(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": exemptSibling})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	excluded := "func (*counter) Add, line " + strconv.Itoa(lineOf(t, exemptSibling, "func (c *counter) Add")) +
		": excluded by directive, line " + strconv.Itoa(lineOf(t, exemptSibling, "//gobigo:skip-check")) +
		": the counter is write-only in this release"
	if !strings.Contains(flat, excluded) {
		t.Errorf("the excluded declaration is not reported as %q:\n%s", excluded, stdout)
	}
	// The sibling is evaluated on its own results and not affected by the exclusion
	// beside it.
	if !strings.Contains(flat, "func (tally) Add, line "+
		strconv.Itoa(lineOf(t, exemptSibling, "func (t tally) Add"))+": Θ(1)") {
		t.Errorf("the sibling lost its finding:\n%s", stdout)
	}
	// The exclusion is counted apart, and the evaluated tally covers only what was
	// evaluated: one declaration within, none excluded among them.
	if !strings.Contains(flat, "evaluated 1 declaration: 1 within, 0 over, 0 inconclusive") {
		t.Errorf("the tally does not count the exclusion apart:\n%s", stdout)
	}
	if !strings.Contains(flat, "1 declaration excluded by directive, 0 declarations partially checked: "+
		"0 statements excluded, 0 statements assessed") {
		t.Errorf("the exclusion tally is not stated:\n%s", stdout)
	}
	// An exclusion is never a verdict, so nothing in the report calls it within,
	// over, or inconclusive.
	if strings.Contains(flat, "func (*counter) Add, line "+
		strconv.Itoa(lineOf(t, exemptSibling, "func (c *counter) Add"))+": Θ(") {
		t.Errorf("an excluded declaration was given a bound verdict:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestAnEntirelyExemptSelectionEvaluatesNothing covers the case the exit-status
// contract names: a selection every part of which is excluded by directive has
// nothing to evaluate, so it is inconclusive and not a pass.
func TestAnEntirelyExemptSelectionEvaluatesNothing(t *testing.T) {
	workspace(t, map[string]string{"demo.go": exemptAltogether})
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"evaluated 0 declarations: 0 within, 0 over, 0 inconclusive",
		"1 declaration excluded by directive, 0 declarations partially checked: " +
			"0 statements excluded, 0 statements assessed",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	// Nothing was evaluated, so nothing passed.
	if strings.Contains(flat, "outcome: pass") {
		t.Errorf("a selection with nothing evaluated passed:\n%s", stdout)
	}
}

// TestAScopedCheckAssessesTheRemainingStatements covers statement granularity with
// an unmarked unknown call beside a marked one: the excluded statement is named
// with its reason, every remaining direct statement is reported with the bound the
// analysis established for it, and the unknown one keeps the run unresolved.
//
// The declaration's own inclusive bound is kept as context beside the coverage
// statement, and the cost of the exempt code is not inferred by subtraction.
func TestAScopedCheckAssessesTheRemainingStatements(t *testing.T) {
	workspace(t, map[string]string{"demo.go": exemptPartial})
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"partial coverage, 1 statement excluded by directive, 2 statements assessed",
		// The excluded line is the statement the directive excludes, not the
		// directive's own line.
		"excluded line " + strconv.Itoa(lineOf(t, exemptPartial, "\texternal(rows)")) +
			" by directive: the first call is required by an external contract",
		// The unmarked call beside the marked one is still unresolved on its own
		// result, and the statement after it is still reported.
		"line " + strconv.Itoa(lineOf(t, exemptPartial, "other()")) + ": unknown",
		"call to other is not a supported operation",
		"0 declarations excluded by directive, 1 declaration partially checked: " +
			"1 statement excluded, 2 statements assessed",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	// A partial check produces no whole-declaration certificate, so the run does
	// not pass over it.
	if strings.Contains(flat, "outcome: pass") {
		t.Errorf("a partial check passed without saying so:\n%s", stdout)
	}
}

// TestAScopedCheckPassesForWhatItAssessed covers the one scoped pass: the sole
// unmarked statement of a partially checked declaration is an established constant
// return, so the run passes for the statements it assessed and says the coverage
// is partial rather than claiming a whole-declaration certificate.
func TestAScopedCheckPassesForWhatItAssessed(t *testing.T) {
	workspace(t, map[string]string{"demo.go": exemptConstant})
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	if !strings.Contains(flat, "outcome: pass (partial coverage)") {
		t.Errorf("the scoped pass is not labelled partial:\n%s", stdout)
	}
	if !strings.Contains(flat, "partial coverage, 1 statement excluded by directive, 1 statement assessed") {
		t.Errorf("the coverage is not stated:\n%s", stdout)
	}
	// The excluded statement's cost is not inferred: it is named as excluded, at
	// the line the statement itself begins on, and nothing is stated about what it
	// would have cost.
	if !strings.Contains(flat, "excluded line "+
		strconv.Itoa(lineOf(t, exemptConstant, "\t_ = len(rows)"))+
		" by directive: the export format is fixed by an external contract") {
		t.Errorf("the excluded statement is not named with its reason:\n%s", stdout)
	}
}

// TestAReasonIsRetainedWithoutABudget covers the bare check over a declaration a
// directive narrowed: the exclusion and the reason survive with no budget
// selected, because an exclusion removes work from evaluation and does not depend
// on one being chosen.
func TestAReasonIsRetainedWithoutABudget(t *testing.T) {
	workspace(t, map[string]string{"demo.go": exemptConstant})
	stdout, stderr, code := execute(t, "check", "demo.go")

	if code != checkInconclusive {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	flat := flatten(stdout)
	for _, want := range []string{
		"budget: none selected",
		"partial coverage, 1 statement excluded by directive, 1 statement assessed",
		"excluded line " + strconv.Itoa(lineOf(t, exemptConstant, "\t_ = len(rows)")) +
			" by directive: the export format is fixed by an external contract",
		"outcome: inconclusive",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, stdout)
		}
	}
	// No declaration is certified without a budget, and an exclusion certifies
	// nothing either.
	if strings.Contains(flat, "outcome: pass") {
		t.Errorf("a bare check over an excluded declaration passed:\n%s", stdout)
	}
}

// TestAnAttemptedDirectiveThatIsNotValidFailsTheRun covers the rejection contract:
// a comment that is directive-shaped but is not a valid directive is reported at
// the physical path and line it was attempted at, the file it is in is left
// unevaluated, and the run fails without stating an outcome.
func TestAnAttemptedDirectiveThatIsNotValidFailsTheRun(t *testing.T) {
	attempted := `package demo

// Audit reports a constant.
func Audit(n int) int {
	//gobigo:skip-check
	external(n)
	// gobigo:skip-check with a space before the token
	return 1
}

// external reports n.
func external(n int) int {
	return n
}
`
	root := workspace(t, map[string]string{"demo.go": attempted})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitFailure {
		t.Errorf("exit code = %d, want %d: an invalid attempted directive fails the run", code, exitFailure)
	}
	// Both attempts are reported, each at its own physical line and with the shape
	// the directive requires.
	for _, want := range []string{
		"demo.go: line " + strconv.Itoa(lineOf(t, attempted, "//gobigo:skip-check\n")) +
			": the directive states no reason",
		"demo.go: line " + strconv.Itoa(lineOf(t, attempted, "// gobigo:skip-check")) +
			": the directive must begin immediately after // with no space",
		"write //gobigo:skip-check <reason>",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not report %q:\n%s", want, stderr)
		}
	}
	// The file is left unevaluated: no declaration of it is reported, and a failed
	// run states no outcome.
	if strings.Contains(stdout, "func Audit") || strings.Contains(stdout, "func external") {
		t.Errorf("a file with an invalid attempted directive was evaluated:\n%s", stdout)
	}
	if strings.Contains(stdout, "outcome:") {
		t.Errorf("a failed run printed an outcome:\n%s", stdout)
	}
	if !strings.Contains(stdout, "run failed") {
		t.Errorf("the failed run does not say so:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestDirectiveLookalikesAreNotDirectives covers what recognition ignores: a
// directive-shaped comment inside a raw string or a block comment states no
// exclusion and produces no diagnostic, so the declaration beside it is evaluated
// on its own results.
func TestDirectiveLookalikesAreNotDirectives(t *testing.T) {
	lookalikes := "package demo\n" +
		"\n" +
		"// Audit reports a constant and holds lookalikes.\n" +
		"func Audit(n int) int {\n" +
		"\ttext := `first line\n" +
		"\t//gobigo:skip-check not a directive inside a raw string\n" +
		"\tlast line`\n" +
		"\t_ = text\n" +
		"\t/*\n" +
		"\t//gobigo:skip-check not a directive inside a block comment\n" +
		"\t*/\n" +
		"\treturn 1\n" +
		"}\n"
	root := workspace(t, map[string]string{"demo.go": lookalikes})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	// No exclusion is reported for a lookalike, and none is refused as invalid.
	if strings.Contains(stdout, "excluded by directive") {
		t.Errorf("a lookalike was read as a directive:\n%s", stdout)
	}
	if strings.Contains(stderr, "gobigo:skip-check") {
		t.Errorf("a lookalike was reported as an attempted directive:\n%s", stderr)
	}
	if code == exitFailure {
		t.Errorf("exit code = %d, want a check outcome rather than a failure (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "func Audit") {
		t.Errorf("the declaration beside the lookalikes was not evaluated:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestCRLFDirectivesAreRecognized covers the terminator a Windows-authored file
// carries: a directive still binds to the syntax below it, and the reason reaches
// the report without the carriage return.
func TestCRLFDirectivesAreRecognized(t *testing.T) {
	crlf := "package demo\r\n" +
		"\r\n" +
		"// Audit reports a constant.\r\n" +
		"//\r\n" +
		"//gobigo:skip-check the export format is fixed by an external contract\r\n" +
		"func Audit(n int) int {\r\n" +
		"\texternal(n)\r\n" +
		"\treturn 1\r\n" +
		"}\r\n" +
		"\r\n" +
		"// external reports n.\r\n" +
		"func external(n int) int {\r\n" +
		"\treturn n\r\n" +
		"}\r\n"
	workspace(t, map[string]string{"demo.go": crlf})
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	flat := flatten(stdout)
	if !strings.Contains(flat, "func Audit, line 6: excluded by directive, line 5: "+
		"the export format is fixed by an external contract") {
		t.Errorf("a CRLF directive was not recognized:\n%s", stdout)
	}
	// The reason carries no carriage return: the line ends where the text ends.
	if strings.Contains(stdout, "contract\r") {
		t.Errorf("the reason carries a carriage return: %q", stdout)
	}
}

// TestAnExclusionDoesNotTouchAnotherFile covers the scope of an exclusion: it is
// recognized per file, so a file that could not be evaluated does not hide another
// file's exclusion, and an exclusion in one file says nothing about the next.
func TestAnExclusionDoesNotTouchAnotherFile(t *testing.T) {
	root := workspace(t, map[string]string{
		"exempt.go":   exemptAltogether,
		"broken.go":   "package demo\n\nfunc Broken() { if { }\n",
		"constant.go": constantFile,
	})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken,
		"exempt.go", "broken.go", "constant.go")

	if code != exitFailure {
		t.Errorf("exit code = %d, want %d: an unevaluated file fails the run", code, exitFailure)
	}
	if !strings.Contains(stderr, "broken.go") {
		t.Errorf("the unevaluated file is not reported:\n%s", stderr)
	}
	flat := flatten(stdout)
	// The exclusion in the file that did load is still reported with its reason,
	// and the proven sibling in the third file is still evaluated.
	if !strings.Contains(flat, "func Only, line 6: excluded by directive, line 5: "+
		"the whole routine is required by an external contract") {
		t.Errorf("the exclusion did not survive another file's failure:\n%s", stdout)
	}
	if !strings.Contains(flat, "constant.go: func Answer, line 4: Θ(1)") {
		t.Errorf("the proven sibling was not evaluated:\n%s", stdout)
	}
	if strings.Contains(stdout, "outcome:") {
		t.Errorf("a failed run printed an outcome:\n%s", stdout)
	}
	requireTreeUnchanged(t, root, before)
}

// TestAnnotateAndStripPreserveDirectives covers the lifecycle over a file that
// carries a directive at both granularities: annotate keeps the directive bytes
// and what they bind to, refuses to place a generated line between a directive and
// its target, and strip restores the original bytes exactly.
func TestAnnotateAndStripPreserveDirectives(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": exemptConstant})
	original := readFileString(t, filepath.Join(root, "demo.go"))

	// annotate reports its disposition on stderr, so the placement it refused and
	// the change it made are read from there.
	_, stderr, code := execute(t, "annotate", "demo.go")
	if code != exitSuccess {
		t.Fatalf("annotate: exit code = %d (stderr %q)", code, stderr)
	}
	annotated := readFileString(t, filepath.Join(root, "demo.go"))
	if !strings.Contains(annotated, "//gobigo:skip-check the export format is fixed by an external contract") {
		t.Errorf("annotate dropped the directive:\n%s", annotated)
	}
	if !strings.Contains(flatten(stderr), "demo.go: changed") {
		t.Errorf("annotate did not report a change:\n%s", stderr)
	}
	// The planner refused the insertion that would have separated the directive
	// from the statement it excludes, and says why.
	if !strings.Contains(flatten(stderr), "carries an exemption directive") {
		t.Errorf("annotate did not report the placement it refused:\n%s", stderr)
	}
	// The directive still sits immediately above the statement it excludes, with
	// no generated line between the two.
	adjacent := "//gobigo:skip-check the export format is fixed by an external contract\n" +
		"\t_ = len(rows)"
	if !strings.Contains(annotated, adjacent) {
		t.Errorf("the directive is no longer immediately above its target:\n%q", annotated)
	}
	// A generated annotation was placed for the statement the directive does not
	// exclude, so the directive and the annotation coexist.
	if !strings.Contains(annotated, "// gobigo Time:") {
		t.Errorf("annotate placed no statement annotation:\n%s", annotated)
	}

	_, stderr, code = execute(t, "annotate", "demo.go")
	if code != exitSuccess {
		t.Fatalf("second annotate: exit code = %d (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "demo.go: unchanged") {
		t.Errorf("a second annotate changed the file:\n%s", stderr)
	}

	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: exit code = %d (stderr %q)", code, stderr)
	}
	if got := readFileString(t, filepath.Join(root, "demo.go")); got != original {
		t.Errorf("strip did not restore the original bytes:\n got %q\nwant %q", got, original)
	}

	// The exclusion is still recognized after the round trip.
	stdout, _, _ := execute(t, "check", "--max-time="+budgetToken, "demo.go")
	if code != exitSuccess {
		t.Fatalf("check after strip: exit code = %d", code)
	}
	if !strings.Contains(flatten(stdout), "excluded by directive") {
		t.Errorf("the exclusion was lost by the round trip:\n%s", stdout)
	}
}

// TestAnnotateAndStripPreserveALogarithmicDeclaration covers the lifecycle over the
// shape the logarithmic proof produces: annotate places the declaration block with
// its input size before its time, the loop-only block with both exact counts scoped
// per execution, and strip restores the original bytes exactly so the proof and the
// check that reports it survive the round trip.
func TestAnnotateAndStripPreserveALogarithmicDeclaration(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": halveLogarithmic})
	original := readFileString(t, filepath.Join(root, "demo.go"))

	_, stderr, code := execute(t, "annotate", "demo.go")
	if code != exitSuccess {
		t.Fatalf("annotate: exit code = %d (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "demo.go: changed") {
		t.Errorf("annotate did not report a change:\n%s", stderr)
	}
	annotated := readFileString(t, filepath.Join(root, "demo.go"))

	// The declaration block states the size before the time, with the bound the
	// proof established.
	declBlock := "// gobigo| Input size: N = max(1, n)\n" +
		"// gobigo| Time: Θ(1 + log₂ N)"
	if !strings.Contains(annotated, declBlock) {
		t.Errorf("annotate did not place the declaration block:\n%s", annotated)
	}
	// The loop-only block carries the exact counts, each scoped per execution, and
	// the size as it stands at loop entry.
	loopBlock := "\t// gobigo| Input size: N = max(1, n) at loop entry\n" +
		"\t// gobigo| Time: Θ(1 + log₂ N)\n" +
		"\t// gobigo| Iterations: ⌊log₂ N⌋ (per execution)\n" +
		"\t// gobigo| Evaluations: ⌊log₂ N⌋ + 1 (per execution)"
	if !strings.Contains(annotated, loopBlock) {
		t.Errorf("annotate did not place the loop block:\n%s", annotated)
	}
	// The children of the loop are established constants, and nothing else in the
	// file was given a logarithmic cost.
	if got := strings.Count(annotated, "Θ(1 + log₂ N)"); got != 2 {
		t.Errorf("Θ(1 + log₂ N) appears %d times, want 2:\n%s", got, annotated)
	}

	_, stderr, code = execute(t, "annotate", "demo.go")
	if code != exitSuccess {
		t.Fatalf("second annotate: exit code = %d (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "demo.go: unchanged") {
		t.Errorf("a second annotate changed the file:\n%s", stderr)
	}

	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: exit code = %d (stderr %q)", code, stderr)
	}
	if got := readFileString(t, filepath.Join(root, "demo.go")); got != original {
		t.Errorf("strip did not restore the original bytes:\n got %q\nwant %q", got, original)
	}

	// The proof and the violation it reports survive the round trip.
	_, _, code = execute(t, "check", "--max-time="+budgetToken, "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("check after strip: exit code = %d, want %d", code, checkNeedsImprovement)
	}
}

// exemptBoth carries one directive in a declaration's doc group and another above
// one direct statement of a different body, so a lifecycle run has both
// granularities to preserve in the same file.
const exemptBoth = `package demo

// Audit audits rows.
//
//gobigo:skip-check the export format is fixed by an external contract
func Audit(rows []int) int {
	return len(rows)
}

// Save writes the export file.
func Save(rows []int) int {
	//gobigo:skip-check stable ordering is required by the export format
	_ = len(rows)
	return 1
}
`

// detailLevels are every annotation detail level annotate accepts.
var detailLevels = []string{"summary", "blocks", "statements", "expressions", "educational"}

// TestAnnotatePreservesADirectiveAtEveryDetailLevel covers the lifecycle at every
// detail level: annotate keeps both directive granularities byte for byte, keeps a
// statement directive immediately above the statement it excludes, and reads none
// of the text it generated as an instruction.
func TestAnnotatePreservesADirectiveAtEveryDetailLevel(t *testing.T) {
	for _, level := range detailLevels {
		t.Run(level, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": exemptBoth})

			_, stderr, code := execute(t, "annotate", "--detail="+level, "demo.go")
			if code != exitSuccess {
				t.Fatalf("annotate --detail=%s: exit code = %d (stderr %q)", level, code, stderr)
			}
			annotated := readFileString(t, filepath.Join(root, "demo.go"))

			whole := "//gobigo:skip-check the export format is fixed by an external contract\nfunc Audit"
			if !strings.Contains(annotated, whole) {
				t.Errorf("the doc-group directive is no longer attached to Audit:\n%s", annotated)
			}
			// The planner refuses to place a generated line between a directive and
			// the statement it excludes, at every level that places statements.
			adjacent := "//gobigo:skip-check stable ordering is required by the export format\n" +
				"\t_ = len(rows)"
			if !strings.Contains(annotated, adjacent) {
				t.Errorf("the directive is no longer immediately above its target:\n%q", annotated)
			}
			// The generated text is annotation, never an instruction: a check over
			// the annotated file reports the same two exclusions and no attempted
			// directive that is not valid.
			stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")
			if code != exitSuccess {
				t.Fatalf("check after annotate --detail=%s: exit code = %d (stderr %q)", level, code, stderr)
			}
			report := flatten(stdout)
			for _, want := range []string{
				"func Audit, line ",
				"excluded by directive",
				"the export format is fixed by an external contract",
				"partial coverage",
				"stable ordering is required by the export format",
				"outcome: pass (partial coverage)",
			} {
				if !strings.Contains(report, want) {
					t.Errorf("the report after annotate --detail=%s does not say %q:\n%s", level, want, stdout)
				}
			}
			if strings.Contains(report, "gobigo: check:") {
				t.Errorf("a generated comment was read as an attempted directive:\n%s", stdout)
			}
		})
	}
}

// misindented is the same declaration with indentation gofmt has not normalized,
// so a formatter run has work to do around a directive.
const misindented = `package demo

func Save(rows []int) int {
//gobigo:skip-check stable ordering is required by the export format
      _ = len(rows)
        return 1
}
`

// hostileReason is a fixture whose reasons carry a control character at both
// granularities: a developer's text is text, and a reason that reaches a terminal
// must not carry a command with it.
const hostileReason = "package demo\n\n" +
	"// Audit audits rows.\n" +
	"//gobigo:skip-check \x1b[31mred\x07 bell\n" +
	"func Audit(rows []int) int {\n" +
	"\treturn len(rows)\n" +
	"}\n\n" +
	"// Save writes the export file.\n" +
	"func Save(rows []int) int {\n" +
	"\t//gobigo:skip-check a \a bell in the reason\n" +
	"\t_ = len(rows)\n" +
	"\treturn 1\n" +
	"}\n"

// TestAReasonIsEscapedButStaysVisible covers terminal safety: a reason is the
// developer's own text, so it is reported as written, and every control character
// in it is spelled out rather than sent to the terminal. The reason stays legible
// at both granularities, in the exclusion line and in the excluded-statement line.
func TestAReasonIsEscapedButStaysVisible(t *testing.T) {
	workspace(t, map[string]string{"demo.go": hostileReason})
	whole := lineOf(t, hostileReason, "// Audit audits rows.") + 1
	marked := lineOf(t, hostileReason, "func Save") + 2

	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")
	if code != exitSuccess {
		t.Fatalf("check: exit code = %d (stderr %q)", code, stderr)
	}
	for _, want := range []string{
		fmt.Sprintf("excluded by directive, line %d: \\x1b[31mred\\x07 bell", whole),
		fmt.Sprintf("excluded line %d by directive: a \\x07 bell in the reason", marked),
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout does not carry %q:\n%s", want, stdout)
		}
	}
	if strings.ContainsAny(stdout, "\x1b\x07") {
		t.Errorf("a control character reached the terminal:\n%q", stdout)
	}
}

// TestGofmtKeepsADirectiveWithItsTarget covers the association surviving a
// formatter: gofmt re-indents a directive with the statement it excludes and never
// moves the two apart, so the directive is still standalone on the line above its
// target and still binds to it.
func TestGofmtKeepsADirectiveWithItsTarget(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": misindented})
	path := filepath.Join(root, "demo.go")

	formatted, err := format.Source([]byte(misindented))
	if err != nil {
		t.Fatalf("format.Source: %v", err)
	}
	if string(formatted) == misindented {
		t.Fatal("the fixture needed no reformatting, so it does not exercise the formatter")
	}
	if err := os.WriteFile(path, formatted, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	adjacent := "//gobigo:skip-check stable ordering is required by the export format\n" +
		"\t_ = len(rows)"
	if !strings.Contains(string(formatted), adjacent) {
		t.Errorf("gofmt separated the directive from its target:\n%q", formatted)
	}

	stdout, stderr, code := execute(t, "check", "--max-time="+budgetToken, "demo.go")
	if code != exitSuccess {
		t.Fatalf("check after gofmt: exit code = %d (stderr %q)", code, stderr)
	}
	report := flatten(stdout)
	for _, want := range []string{
		"partial coverage",
		"excluded line 5 by directive: stable ordering is required by the export format",
		"outcome: pass (partial coverage)",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the report after gofmt does not say %q:\n%s", want, stdout)
		}
	}
}
