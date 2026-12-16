package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// annotationLabels returns the field labels one generated block carries, in the order
// they sit in, so an expectation can pin both the fields a block holds and their order
// without restating the serializer's own wrapping. A continuation line is not a field.
func annotationLabels(block string) []string {
	var labels []string
	for _, line := range strings.Split(block, "\n") {
		rest, ok := strings.CutPrefix(line, "// gobigo| ")
		if !ok {
			continue
		}
		if label, _, found := strings.Cut(rest, ":"); found {
			labels = append(labels, label)
		}
	}
	return labels
}

// triangularFixture is the analysis guide's CountEqualPairs pair of loops, the dependent shape
// whose inner length is what the outer index leaves of the same slice.
const triangularFixture = `package demo

func CountEqualPairs(values []int) int {
	n := len(values)
	count := 0
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if values[i] == values[j] {
				count++
			}
		}
	}
	return count
}
`

const (
	triangularOuter = "for i := 0; i < n; i++ {"
	triangularInner = "for j := i + 1; j < n; j++ {"

	// genericLoopReason is the reason every unsupported loop carries in every command.
	genericLoopReason = "loops are not supported; the number of iterations depends on a bound this analysis does " +
		"not evaluate"

	// lenPrecondition is the one assumption the pair's counts and its cost share.
	lenPrecondition = "the predeclared len is not shadowed by a declaration in another file of the same package, " +
		"which this analysis cannot read"

	// triangularCost is the inclusive bound the outer loop and its declaration carry.
	triangularCost = "Θ(1 + n²) (conditional)"

	// triangularAssumption is the one precondition as the serializer writes it, with the
	// wrap its own column budget puts in the middle of it.
	triangularAssumption = "// gobigo| Assumptions: the predeclared len is not shadowed by a declaration in " +
		"another file of the\n// gobigo+ same package, which this analysis cannot read"
)

// triangularFields are the fields the declaration's block carries, in order. The
// educational level folds the reasoning into the same block and adds the advisory
// optimization guidance on top of it, and nothing else.
var triangularFields = []string{"Function", "Input size", "Time", "Assumptions"}

// triangularGuidanceFields are the advisory fields the educational level adds to the
// declaration's block after the reasoning, in the order the serializer places them.
var triangularGuidanceFields = []string{"Improvement", "Trade-off", "Prerequisites"}

// pairUnknown is the bound the two targets whose own time was never proved keep, and the
// explanation their counts make in place of one. It denies no count, because the same block
// states the counts beside it.
const pairUnknown = "unknown (the counts of this target are known under an assumption, " +
	"but its inclusive time is not)"

// pairTarget is one of the pair's four nodes and the fields the block above it states.
// Each field is written with its scope, which is what says whether a figure covers one
// entry into the outer loop or the whole traversal.
type pairTarget struct {
	anchor string
	fields []string
}

// pairTargets are the four nodes the pair's counts land on, in source order. The outer
// loop keeps the bound its own cost proves, the inner loop and the guard keep the unknown
// one beside their counts, and the guarded increment keeps its unconditional constant time.
var pairTargets = []pairTarget{
	{triangularOuter, []string{
		"Input size: n = len(values)",
		"Time: " + triangularCost,
		"Iterations: n (per execution)",
		"Evaluations: n + 1 (per execution)",
		"Assumptions: " + lenPrecondition,
	}},
	{triangularInner, []string{
		"Input size: n = len(values)",
		"Time: " + pairUnknown,
		"Iterations: n·(n - 1)/2 (total)",
		"Evaluations: n·(n + 1)/2 (total)",
		"Assumptions: " + lenPrecondition,
	}},
	{"if values[i] == values[j] {", []string{
		"Input size: n = len(values)",
		"Time: " + pairUnknown,
		"Evaluations: n·(n - 1)/2 (total)",
		"Assumptions: " + lenPrecondition,
	}},
	{"count++", []string{
		"Input size: n = len(values)",
		"Time: Θ(1)",
		"Executions: 0 to n·(n - 1)/2 (total)",
		"Assumptions: " + lenPrecondition,
	}},
}

// pairTally is how many times each count label the file states in total at one level. A
// count belongs to exactly one of the four nodes, so these totals also pin that no count
// leaked onto a target the pair does not describe.
var pairTally = map[string]map[string]int{
	"summary":     {"Iterations:": 0, "Evaluations:": 0, "Executions:": 0},
	"blocks":      {"Iterations:": 2, "Evaluations:": 3, "Executions:": 0},
	"statements":  {"Iterations:": 2, "Evaluations:": 3, "Executions:": 1},
	"expressions": {"Iterations:": 2, "Evaluations:": 3, "Executions:": 1},
	"educational": {"Iterations:": 2, "Evaluations:": 3, "Executions:": 1},
}

// statementBlock returns the block written immediately above one line of an annotated
// file, from the begin marker that opens it through the end line that closes it.
func statementBlock(t *testing.T, annotated, anchor string) string {
	t.Helper()
	found := strings.Index(annotated, anchor)
	if found < 0 {
		t.Fatalf("the file holds no %q:\n%s", anchor, annotated)
	}
	const begin = "// gobigo:begin\n"
	const end = "// gobigo:end\n"
	start := strings.LastIndex(annotated[:found], begin)
	if start < 0 {
		t.Fatalf("%q carries no block above it:\n%s", anchor, annotated)
	}
	stop := strings.Index(annotated[start:], end)
	if stop < 0 {
		t.Fatalf("the block above %q is not closed:\n%s", anchor, annotated)
	}
	return annotated[start : start+stop+len(end)]
}

// blockFields states a generated block's fields as one string each, with every
// continuation line folded back into the field it extends, so an expectation can pin a
// wrapped value without restating where the serializer happened to break it. The wrap
// consumes the space it broke at, so the fold puts one back.
func blockFields(block string) []string {
	const (
		field        = "// gobigo| "
		continuation = "// gobigo+ "
	)
	var fields []string
	started := false
	for _, line := range strings.Split(block, "\n") {
		// A block nested inside a declaration is indented with its statement, so the
		// marker is matched past that indentation.
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, field); ok {
			fields = append(fields, rest)
			started = true
			continue
		}
		if !started {
			continue
		}
		if rest, ok := strings.CutPrefix(line, continuation); ok {
			fields[len(fields)-1] += " " + rest
		}
	}
	return fields
}

// TestExplainStatesTheDependentLoopCounts covers how the CLI presents the pair.
//
// Reasoning: the counts are a conditional frequency and the cost beside them is a
// conditional bound, so each of the three facts is stated once and no figure, definition
// or assumption is repeated inside the one result. The size and the condition come from
// the result's own blocks rather than from the counts, and the inner loop is still named
// by its own physical line, which is the only way a reader can tell the two loops of the
// pair apart. The inner loop keeps the generic reason, since only the outer statement
// carries either fact.
func TestExplainStatesTheDependentLoopCounts(t *testing.T) {
	workspace(t, map[string]string{"demo.go": triangularFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}

	outerHeading := fmt.Sprintf("statement, line %d:2:", lineOf(t, triangularFixture, triangularOuter))
	raw := entryOf(t, stdout, outerHeading)
	entry := flatten(raw)
	innerLine := lineOf(t, triangularFixture, triangularInner)
	if !strings.Contains(entry, outerHeading+" "+triangularCost) {
		t.Errorf("the outer loop does not state %s:\n%s", triangularCost, entry)
	}
	for _, want := range []string{
		"size: n = len(values), measured over one execution of the target",
		"conditional on: " + lenPrecondition,
		"triangular counts: outer loop: n body entries, n + 1 guard evaluations",
		fmt.Sprintf("inner loop at line %d: index j starts at i + 1, entered n times", innerLine),
		"measured per entry into the outer loop, each i with 0 ≤ i < n: n - i - 1 inner iterations, " +
			"n - i inner guard evaluations",
		"over the whole pair: n·(n - 1)/2 inner iterations and as many comparisons",
		"over the whole pair: n·(n + 1)/2 inner guard evaluations",
		"guarded increment: 0 to n·(n - 1)/2, decided by which values are equal",
		"no exact figure and no distribution over the values is claimed for it",
		"every figure is a count in the mathematical integers, never a Go int product",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the outer loop does not state %q:\n%s", want, entry)
		}
	}

	// The definition and the precondition each appear once in this one result, which is
	// what the size and conditional-on blocks of the same result already carry.
	for _, once := range []string{"n = len(values)", lenPrecondition} {
		if count := strings.Count(entry, once); count != 1 {
			t.Errorf("%q is stated %d times inside the entry, want once:\n%s", once, count, entry)
		}
	}
	if strings.Contains(entry, "assuming:") {
		t.Errorf("the entry restates the precondition the conditional-on block already carries:\n%s", entry)
	}

	// Representative figures open their own line, which is what keeps the block scannable
	// instead of one wrapped paragraph.
	for _, lead := range []string{"outer loop: n body entries", "guarded increment: 0 to"} {
		found := false
		for _, line := range strings.Split(raw, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), lead) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no line of the block opens with %q:\n%s", lead, raw)
		}
	}
	if count := strings.Count(stdout, "triangular counts:"); count != 1 {
		t.Errorf("the pair's counts are stated %d times, want once:\n%s", count, stdout)
	}
	if strings.Contains(entry, genericLoopReason) {
		t.Errorf("the outer loop keeps the reason its proved cost contradicts:\n%s", entry)
	}

	// The proved cost belongs to this statement and to the declaration alone. The inner
	// loop of the same pair states neither the bound nor the counts.
	innerHeading := fmt.Sprintf("statement, line %d:3:", lineOf(t, triangularFixture, triangularInner))
	inner := flatten(entryOf(t, stdout, innerHeading))
	if strings.Contains(inner, "triangular counts:") || strings.Contains(inner, triangularCost) {
		t.Errorf("the inner loop states what only the outer loop carries:\n%s", inner)
	}
	if !strings.Contains(inner, genericLoopReason) {
		t.Errorf("the inner loop lost the reason it still owes:\n%s", inner)
	}
	if guard := flatten(entryOf(t, stdout,
		fmt.Sprintf("statement, line %d:4:", lineOf(t, triangularFixture, "if values[i] == values[j] {")))); !strings.Contains(guard, "unknown") {
		t.Errorf("the guarded if resolved to a bound:\n%s", guard)
	}
}

// TestAnalyzeUpgradesTheDependentSummary covers what the summary command reports once
// the pair has a cost.
//
// Reasoning: the declaration's summary was unknown before the cost was proved, so the
// upgrade is the claim under test. It names the bound, the one size it grows in and the
// scope that size is measured over, and the one precondition, each once. The counts stay
// out of it, because a summary states a declaration and never a statement inside it.
func TestAnalyzeUpgradesTheDependentSummary(t *testing.T) {
	workspace(t, map[string]string{"demo.go": triangularFixture})
	stdout, _, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	entry := flatten(entryOf(t, stdout, "func CountEqualPairs,"))
	for _, want := range []string{
		"func CountEqualPairs, line 3: " + triangularCost,
		"size: n = len(values), measured over one invocation of the declaration",
		"conditional on: " + lenPrecondition,
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the summary lacks %q:\n%s", want, entry)
		}
	}
	for _, once := range []string{"n = len(values)", lenPrecondition} {
		if count := strings.Count(entry, once); count != 1 {
			t.Errorf("%q is stated %d times in the summary, want once:\n%s", once, count, entry)
		}
	}
	for _, unwanted := range []string{"triangular counts", "n·(n - 1)/2", genericLoopReason} {
		if strings.Contains(stdout, unwanted) {
			t.Errorf("the summary carries %q:\n%s", unwanted, stdout)
		}
	}
}

// TestDependentLoopAnnotationsAtEveryDetail covers the generated annotations at each of
// the five detail levels, the four targets the pair's counts land on, and the
// reversibility of the bytes under the version 1 grammar.
//
// Reasoning: the level adds targets and content elsewhere without changing what any of
// the four nodes states, so each of them carries the same fields at every level from
// blocks up and none of them at the summary, where only the declaration is a target. The
// size appears once per affected block and never twice in one, and no count becomes a
// cumulative figure, because a count is a frequency and not a cost. Annotating twice
// changes nothing, and stripping removes exactly what annotate inserted.
func TestDependentLoopAnnotationsAtEveryDetail(t *testing.T) {
	sizes := map[string]int{"summary": 1, "blocks": 4, "statements": 5, "expressions": 5, "educational": 5}
	costs := map[string]int{"summary": 1, "blocks": 2, "statements": 2, "expressions": 2, "educational": 2}
	for _, detail := range detailLevels {
		t.Run(detail, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": triangularFixture})
			path := filepath.Join(root, "demo.go")

			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			annotated := readFileString(t, path)
			block := summaryBlock(t, annotated, "// gobigo| Function: CountEqualPairs\n")
			want := slices.Clone(triangularFields)
			if detail == "educational" {
				want = append(want, "Reason")
				want = append(want, triangularGuidanceFields...)
			}
			if got := annotationLabels(block); !slices.Equal(got, want) {
				t.Errorf("the declaration block carries %v, want %v:\n%s", got, want, block)
			}
			for _, once := range []string{"// gobigo| Input size: n = len(values)", triangularAssumption} {
				if count := strings.Count(block, once); count != 1 {
					t.Errorf("%q appears %d times in the declaration block, want once:\n%s", once, count, block)
				}
			}

			// A count is a frequency and never a cost, so no target turns one into a
			// cumulative figure.
			if strings.Contains(annotated, "// gobigo| Cumulative time:") {
				t.Errorf("the file gained a cumulative figure:\n%s", annotated)
			}
			for label, tally := range pairTally[detail] {
				if count := strings.Count(annotated, "// gobigo| "+label); count != tally {
					t.Errorf("the file states %d %s fields, want %d at this level:\n%s",
						count, label, tally, annotated)
				}
			}
			if count := strings.Count(annotated, "// gobigo| Input size: n = len(values)"); count != sizes[detail] {
				t.Errorf("the size is stated %d times, want %d at this level:\n%s",
					count, sizes[detail], annotated)
			}
			if count := strings.Count(annotated, triangularCost); count != costs[detail] {
				t.Errorf("the cost is stated %d times, want %d at this level:\n%s",
					count, costs[detail], annotated)
			}

			// Each of the four nodes states exactly its own counts and nothing the other
			// three state. The guarded increment is a statement, so it joins them only from
			// the statements level up.
			if detail != "summary" {
				targets := pairTargets
				if detail == "blocks" {
					targets = targets[:len(targets)-1]
				}
				placed := 0
				for _, target := range targets {
					got := pairFields(statementBlock(t, annotated, target.anchor))
					if !slices.Equal(got, target.fields) {
						t.Errorf("the block above %q states %v, want %v:\n%s",
							target.anchor, got, target.fields, annotated)
					}
					for _, field := range got {
						if countLabel(field) {
							placed++
						}
					}
				}
				// Every count in the file sits inside one of the four blocks, so no target
				// the pair does not describe carries one. The tally above counts the file
				// and this counts the four blocks.
				tally := pairTally[detail]
				if want := tally["Iterations:"] + tally["Evaluations:"] + tally["Executions:"]; placed != want {
					t.Errorf("%d of the file's %d count fields sit inside the pair's own blocks:\n%s",
						placed, want, annotated)
				}
			}

			// A second run recognizes what it inserted and changes no byte. A dry run with
			// nothing to write states that on the diagnostic stream, since stdout carries
			// only the diff there is.
			_, stderr, code := execute(t, "annotate", "--dry-run", "--detail="+detail, "demo.go")
			if code != exitSuccess {
				t.Fatalf("second annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			if !strings.Contains(stderr, "demo.go: unchanged") {
				t.Errorf("the second run reports a change:\n%s", stderr)
			}
			if got := readFileString(t, path); got != annotated {
				t.Errorf("the second run rewrote the file:\n%q\nwant\n%q", got, annotated)
			}

			if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
				t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			if got := readFileString(t, path); got != triangularFixture {
				t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, triangularFixture)
			}
		})
	}
}

// pairFields states the fields one of the pair's four blocks carries, with the fields
// the detail level itself adds removed, so the same expectation holds at every level.
// The subexpression groups, the derivation and the reasoning are folded into the block
// by the level and say nothing about the pair's counts.
func pairFields(block string) []string {
	var kept []string
	for _, field := range blockFields(block) {
		label, _, _ := strings.Cut(field, ":")
		if label == "Subexpression" || label == "Bound" || label == "Reason" {
			continue
		}
		kept = append(kept, field)
	}
	return kept
}

// countLabel reports whether one stated field is a count of the pair.
func countLabel(field string) bool {
	label, _, _ := strings.Cut(field, ":")
	switch label {
	case "Iterations", "Evaluations", "Executions", "Cumulative time":
		return true
	}
	return false
}

// markedTriangle is the same declaration with one directive on its outer loop, so the
// declaration is narrowed to its remaining direct statements.
const markedTriangle = `package demo

func CountEqualPairs(values []int) int {
	n := len(values)
	count := 0
	//gobigo:skip-check the traversal is the whole algorithm
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if values[i] == values[j] {
				count++
			}
		}
	}
	return count
}
`

// exemptedTriangle carries a whole-declaration directive instead.
const exemptedTriangle = `package demo

//gobigo:skip-check the pair count is the required contract
func CountEqualPairs(values []int) int {
	n := len(values)
	count := 0
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if values[i] == values[j] {
				count++
			}
		}
	}
	return count
}
`

// TestDependentLoopBudgetStaysInconclusive covers what the budget does with a conditional
// bound, whole and narrowed.
//
// Reasoning: the bound is present and it grows, but it rests on an assumption the file
// cannot settle, so it is neither a pass nor a proven exceedance. The run stays
// inconclusive on that ground and names both the size and the condition. A directive
// excludes evaluation and infers nothing, so a whole-declaration exclusion states the
// exclusion and a narrowed one assesses the three remaining statements, each of which is
// conditional too, and neither reaches a verdict.
func TestDependentLoopBudgetStaysInconclusive(t *testing.T) {
	t.Run("whole declaration", func(t *testing.T) {
		workspace(t, map[string]string{"demo.go": triangularFixture})
		check, _, code := execute(t, "check", "--max-time=constant", "demo.go")
		if code != checkInconclusive {
			t.Fatalf("check exit code = %d, want %d:\n%s", code, checkInconclusive, check)
		}
		entry := flatten(entryOf(t, check, "demo.go: func CountEqualPairs,"))
		for _, want := range []string{
			triangularCost,
			"n = len(values), measured over one invocation of the declaration",
			"conditional bound, not established: it rests on " + lenPrecondition,
		} {
			if !strings.Contains(entry, want) {
				t.Errorf("the finding lacks %q:\n%s", want, entry)
			}
		}
		if !strings.Contains(check, "outcome: inconclusive") ||
			!strings.Contains(check, "1 inconclusive (0 established, 1 conditional, 0 unknown)") {
			t.Errorf("the run does not tally the conditional bound it reported:\n%s", check)
		}
		for _, unwanted := range []string{"over budget", "outcome: pass", "n·(n - 1)/2"} {
			if strings.Contains(check, unwanted) {
				t.Errorf("the budget reports %q:\n%s", unwanted, check)
			}
		}
	})

	t.Run("narrowed declaration", func(t *testing.T) {
		workspace(t, map[string]string{"demo.go": markedTriangle})
		check, _, code := execute(t, "check", "--max-time=constant", "demo.go")
		if code != checkInconclusive {
			t.Fatalf("check exit code = %d, want %d:\n%s", code, checkInconclusive, check)
		}
		report := flatten(check)
		for _, want := range []string{
			"partial coverage, 1 statement excluded by directive, 3 statements assessed",
			"declaration bound " + triangularCost,
			"n = len(values), measured over one invocation of the declaration",
			"by directive: the traversal is the whole algorithm",
			"1 statement excluded, 3 statements assessed",
			"assessed 3 statements: 2 within, 0 over, 1 inconclusive, 0 missing",
		} {
			if !strings.Contains(report, want) {
				t.Errorf("the partial report lacks %q:\n%s", want, check)
			}
		}
		for _, unwanted := range []string{"over budget", "outcome: pass"} {
			if strings.Contains(check, unwanted) {
				t.Errorf("the budget reports %q:\n%s", unwanted, check)
			}
		}
	})

	t.Run("excluded declaration", func(t *testing.T) {
		workspace(t, map[string]string{"demo.go": exemptedTriangle})
		check, _, code := execute(t, "check", "--max-time=constant", "demo.go")
		if code != checkInconclusive {
			t.Fatalf("check exit code = %d, want %d:\n%s", code, checkInconclusive, check)
		}
		report := flatten(check)
		for _, want := range []string{
			"excluded by directive",
			"the pair count is the required contract",
			"1 declaration excluded by directive, 0 declarations partially checked",
		} {
			if !strings.Contains(report, want) {
				t.Errorf("the exclusion report lacks %q:\n%s", want, check)
			}
		}
	})
}

// TestDependentLoopCountsLeaveTheMapExampleAlone covers the neighbouring shape.
//
// Reasoning: the frequency map in section 7.7 counts the same pairs in one traversal and
// states storage rather than loop counts, so its report has to come out byte for byte as
// it did before this rule existed. The pair's record and its bound belong to one shape and
// one outer statement, and a declaration of the other shape states neither.
func TestDependentLoopCountsLeaveTheMapExampleAlone(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mapFixture})
	stdout, _, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	if strings.Contains(stdout, "triangular counts:") || strings.Contains(stdout, triangularCost) {
		t.Errorf("the frequency map states the dependent pair's counts or cost:\n%s", stdout)
	}
	entry := flatten(entryOf(t, stdout, "func CountEqualPairs,"))
	for _, want := range []string{
		"size: d = number of distinct values in values, 0 <= d <= len(values), measured over one invocation of the declaration",
		"additional space: Θ(1 + d) (conditional) per invocation",
		"output space: Θ(1) (conditional) per invocation",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the map's entry does not contain %q:\n%s", want, entry)
		}
	}
	if strings.Contains(stdout, "Iterations:") || strings.Contains(stdout, "Executions:") {
		t.Errorf("the frequency map states the dependent pair's counts:\n%s", stdout)
	}
}

// Help ties each count to a detail level and defines the scope of a total.
func TestHelpDescribesTheProjectedCounts(t *testing.T) {
	for _, want := range []string{
		"annotate --detail=blocks to see the counts on the loops and comparison",
		"statements level also shows the range of executions for the increment",
		"Each total covers one entire outer traversal",
		"The constant budget stays inconclusive because len could be shadowed",
		"The derivation sums the comparisons and adds the loop overhead",
		"annotate --detail=educational to put both equations in a single Bound field on the outer loop",
		"a one-pass frequency map and its memory cost",
		"Go promises no worst-case map bound",
	} {
		if !strings.Contains(flatten(usage), want) {
			t.Errorf("usage does not contain %q", want)
		}
	}
}
