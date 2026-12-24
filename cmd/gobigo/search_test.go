package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// scanFixture is the canonical first-match scan. It is the shape the two time cases are
// proved for and the only declaration in the file, so every figure the CLI states about
// the scan belongs to it alone.
const scanFixture = `package demo

func FirstIndex(values []int, target int) int {
	for i := 0; i < len(values); i++ {
		if values[i] == target {
			return i
		}
	}
	return -1
}
`

const (
	// scanReason is why the declaration reports no single time. The check command prints
	// it beside a bound that renders as unknown, so it names no figure of its own.
	scanReason = "the scan stops at the first match, so its inclusive time depends on where the target " +
		"is and is stated as two separate conditional cases rather than as one tight bound"

	// scanBest and scanWorst are the two cases as the report renders them, each with the
	// explanation behind it. Neither is the cost of the declaration.
	scanBest = "best: Θ(1) (conditional), a match at the front ends the scan after one comparison, " +
		"and an empty slice performs no comparison at all"
	scanWorst = "worst: Θ(1 + n) (conditional), a last-position match or a miss requires a full scan"

	// scanSize is the one quantity both cases are stated in, together with the scope both
	// are measured over.
	scanSize = "size: n = len(values), measured per invocation of this declaration"

	// scanLoopReason is the reason the loop keeps, because the scan's cases belong to the
	// declaration and not to any statement inside it.
	scanLoopReason = "the analysis could not prove this loop's total cost from its control flow and body"
)

// scanFields are the fields the declaration's block carries, in the order they sit in.
// The educational level folds the reasoning into the same block and adds nothing else.
var scanFields = []string{"Function", "Input size", "Time (best)", "Time (worst)", "Assumptions"}

// scanAssumption is the one precondition both cases share, as the serializer writes it,
// with the wrap its own column budget puts in the middle of it.
const scanAssumption = "// gobigo| Assumptions: the predeclared len is not shadowed by a declaration in " +
	"another file of the\n// gobigo+ same package, which this analysis cannot read"

// TestExplainStatesTheTwoCasesOfAScan covers how the CLI presents the scan.
//
// Reasoning: the declaration has two costs and no single one, so its own line names the
// two cases in place of a bound and the block below states each once, with the shared size
// and precondition stated once for both. The generic reason is not printed beside them,
// because it would repeat in prose what the block renders. No statement inside the body
// carries a case, because a case is a fact about one invocation of the whole declaration
// and not about any one target within it.
func TestExplainStatesTheTwoCasesOfAScan(t *testing.T) {
	workspace(t, map[string]string{"demo.go": scanFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}

	heading := fmt.Sprintf("func FirstIndex, line %d:", lineOf(t, scanFixture, "func FirstIndex("))
	own := declarationEntry(stdout, heading)
	entry := flatten(own)
	for _, want := range []string{heading + " two conditional cases", scanBest, scanWorst, scanSize} {
		if !strings.Contains(entry, want) {
			t.Errorf("the declaration does not state %q:\n%s", want, entry)
		}
	}
	if !strings.Contains(entry, "assuming: "+lenPrecondition) {
		t.Errorf("the declaration does not state the precondition both cases share:\n%s", entry)
	}

	// Each case, the size and the precondition are stated once for the whole declaration,
	// and the unknown bound and the generic reason are not printed a second time beside
	// the two cases the block already states.
	for _, once := range []string{"n = len(values)", lenPrecondition, "Θ(1) (conditional)", "Θ(1 + n) (conditional)",
		"two conditional cases"} {
		if count := strings.Count(entry, once); count != 1 {
			t.Errorf("%q is stated %d times inside the entry, want once:\n%s", once, count, entry)
		}
	}
	if strings.Contains(entry, "unknown") || strings.Contains(entry, scanReason) {
		t.Errorf("the entry restates an unknown bound or a reason beside its two cases:\n%s", entry)
	}
	if strings.Contains(entry, "conditional on:") {
		t.Errorf("the entry restates the precondition the assuming line already carries:\n%s", entry)
	}

	// Each case opens its own line, which is what keeps the block scannable instead of one
	// wrapped paragraph.
	for _, lead := range []string{"best:", "worst:", "size:", "assuming:"} {
		found := false
		for _, line := range strings.Split(own, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), lead) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no line of the block opens with %q:\n%s", lead, own)
		}
	}
	// The block wraps, so the count is over the same flattened text the checks above read.
	if count := strings.Count(flatten(stdout), scanWorst); count != 1 {
		t.Errorf("the worst case is stated %d times, want once:\n%s", count, stdout)
	}

	// Each case rests on its own facts, so explain names the facts behind both, each with
	// the case it establishes. The empty input and the absent match are each accounted for
	// by the case that covers them, and the two paths of the worst case are told apart,
	// which is what keeps the pair from reading as one number.
	evidence := flatten(entryOf(t, stdout, "case evidence:"))
	for _, want := range []string{
		"best: every call evaluates the initial loop guard, even for an empty slice",
		"best: a match at the front needs just one fixed-width comparison",
		"worst: the index starts at 0 and increases by one up to n without overflowing",
		"worst: a nonempty slice needs 1 to n comparisons, each with constant work",
		"worst: a first match at the last position returns its index from inside the loop",
		"worst: only an absent target reaches the failed guard and returns -1",
	} {
		if !strings.Contains(evidence, want) {
			t.Errorf("the evidence does not state %q:\n%s", want, evidence)
		}
	}
	// Each case opens its own clause, so the label says which of the two a fact
	// establishes rather than leaving the reader to guess from the sentence.
	for _, lead := range []string{"best:", "worst:"} {
		if count := strings.Count(evidence, lead+" "); count < 2 {
			t.Errorf("the evidence states %d %s clauses, want at least two:\n%s", count, lead, evidence)
		}
	}

	// The scan is one invocation of one declaration, so no statement inside it carries a
	// case. The loop keeps the unknown and the reason the ordinary rules give it, which is
	// what this milestone leaves untouched.
	loop := fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, scanFixture, "for i := 0; i < len(values); i++ {"), columnOf(t, scanFixture, "for i := 0;"))
	if entry := flatten(entryOf(t, stdout, loop)); !strings.Contains(entry, scanLoopReason) {
		t.Errorf("the loop lost the reason it still owes:\n%s", entry)
	} else if strings.Contains(entry, scanBest) {
		t.Errorf("the loop carries the two cases the declaration states alone:\n%s", entry)
	}
}

// declarationEntry returns one declaration's own report lines, stopping at the first
// nested entry, so a count about a figure inside the declaration is not satisfied by the
// statements and expressions the explain command reports beneath it.
func declarationEntry(stdout, heading string) string {
	lines := strings.Split(stdout, "\n")
	own := []string{}
	inside := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if !inside {
			if !strings.HasPrefix(trimmed, heading) {
				continue
			}
			inside = true
			own = append(own, line)
			continue
		}
		if line == "" || len(strings.TrimLeft(line, " ")) <= indent {
			break
		}
		if strings.HasPrefix(trimmed, "statement, line ") || strings.HasPrefix(trimmed, "expression, line ") {
			break
		}
		own = append(own, line)
	}
	return strings.Join(own, "\n")
}

// columnOf returns the one-based column an anchor starts at on its own line, which is how
// the report names a nested target.
func columnOf(t *testing.T, source, anchor string) int {
	t.Helper()
	offset := strings.Index(source, anchor)
	if offset < 0 {
		t.Fatalf("fixture does not contain the anchor %q", anchor)
	}
	start := strings.LastIndex(source[:offset], "\n") + 1
	return offset - start + 1
}

// TestAnalyzeStatesTheTwoCasesOfAScan covers what the summary command reports.
//
// Reasoning: the summary states a declaration and never a statement inside it, so it
// carries the same two cases the explain command does and nothing else about the scan.
// The size and the precondition are stated once each, because a summary of one
// declaration repeats nothing.
func TestAnalyzeStatesTheTwoCasesOfAScan(t *testing.T) {
	workspace(t, map[string]string{"demo.go": scanFixture})
	stdout, _, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	entry := flatten(entryOf(t, stdout, "func FirstIndex,"))
	for _, want := range []string{"func FirstIndex, line 3: two conditional cases", scanBest, scanWorst, scanSize} {
		if !strings.Contains(entry, want) {
			t.Errorf("the summary lacks %q:\n%s", want, entry)
		}
	}
	if !strings.Contains(entry, "assuming: "+lenPrecondition) {
		t.Errorf("the summary does not state the precondition both cases share:\n%s", entry)
	}
	// The summary states no unknown bound and no reason beside the two cases, because a
	// case is proved and a second statement of the same absence says nothing new.
	if strings.Contains(entry, "unknown") || strings.Contains(entry, scanReason) {
		t.Errorf("the summary restates an unknown bound or a reason beside its two cases:\n%s", entry)
	}
	// The size and the precondition are shared by both cases and so appear once.
	for _, once := range []string{"n = len(values)", lenPrecondition} {
		if count := strings.Count(entry, once); count != 1 {
			t.Errorf("%q is stated %d times in the summary, want once:\n%s", once, count, entry)
		}
	}
	// The scan's own statements are not targets of a summary, so nothing about the loop,
	// the guard or the closing return appears here. The evidence behind each case belongs
	// to explain alone, because a summary states a declaration and never its proof.
	for _, unwanted := range []string{"statement,", "expression,", "GoBigO combines branch costs", "case evidence:"} {
		if strings.Contains(stdout, unwanted) {
			t.Errorf("the summary carries %q:\n%s", unwanted, stdout)
		}
	}
}

// Neither conditional case provides the unconditional bound required by QA.
func TestScanIsInconclusiveUnderTheConstantBudget(t *testing.T) {
	workspace(t, map[string]string{"demo.go": scanFixture})
	stdout, _, code := execute(t, "check", "--max-time=constant", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d:\n%s", code, checkInconclusive, stdout)
	}
	report := flatten(stdout)
	for _, want := range []string{"outcome: inconclusive", "0 over", "1 unknown", scanReason} {
		if !strings.Contains(report, want) {
			t.Errorf("the run does not report %q:\n%s", want, stdout)
		}
	}
	// The declaration decides nothing here, so no figure of either case may be printed
	// beside that verdict: a number there would read as a bound of the declaration.
	if strings.Contains(report, "Θ") {
		t.Errorf("the run states a figure for a declaration it decided nothing about:\n%s", stdout)
	}

	// An exclusion removes the evaluation rather than settling it, so the run then decided
	// nothing for the same reason it did before.
	skipped := strings.Replace(scanFixture, "func FirstIndex(",
		"//gobigo:skip-check needed for the demonstration\nfunc FirstIndex(", 1)
	workspace(t, map[string]string{"demo.go": skipped})
	stdout, _, code = execute(t, "check", "--max-time=constant", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("excluded exit code = %d, want %d:\n%s", code, checkInconclusive, stdout)
	}
	if !strings.Contains(stdout, "excluded by directive") {
		t.Errorf("the excluded run does not report an inconclusive exclusion:\n%s", stdout)
	}
}

// scanCounts states what one detail level reports for the scan's counted
// statements: how many targets are counted, and how many fields of each label
// the whole file then states. The summary level counts no statement, the blocks
// level the loop and its equality test, and the three wider levels the match
// return too. The final miss return is not one of the three, so no level states
// a count it carries.
func scanCounts(detail string) (targets, iterations, evaluations, executions, cumulative int) {
	switch detail {
	case "summary":
	case "blocks":
		targets, iterations, evaluations, cumulative = 2, 1, 2, 1
	default:
		targets, iterations, evaluations, executions, cumulative = 3, 1, 2, 1, 2
	}
	return targets, iterations, evaluations, executions, cumulative
}

// TestScanAnnotationsAtEveryDetail covers the generated annotations at each of the five
// detail levels and the reversibility of the bytes under the version 1 grammar.
//
// Reasoning: the two cases are a fact about the declaration alone, so they sit in its one
// summary block and nowhere else, and the level adds targets and content elsewhere without
// changing what that block states. The block carries the two labelled cases and no
// unqualified time, because the analysis proved two bounds and no single one. The level
// also decides which of the scan's three statements are counted at all, and each counted
// statement states its own relevant counts and never those of another. Annotating
// twice changes nothing, and stripping removes exactly what annotate inserted.
func TestScanAnnotationsAtEveryDetail(t *testing.T) {
	for _, detail := range detailLevels {
		t.Run(detail, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": scanFixture})
			path := filepath.Join(root, "demo.go")

			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			annotated := readFileString(t, path)
			block := summaryBlock(t, annotated, "// gobigo| Function: FirstIndex\n")
			want := slices.Clone(scanFields)
			if detail == "educational" {
				want = append(want, "Reason")
			}
			if got := annotationLabels(block); !slices.Equal(got, want) {
				t.Errorf("the declaration block carries %v, want %v:\n%s", got, want, block)
			}
			for _, once := range []string{
				"// gobigo| Input size: n = len(values)",
				"// gobigo| Time (best): Θ(1) (conditional)",
				"// gobigo| Time (worst): Θ(1 + n) (conditional)",
				scanAssumption,
			} {
				if count := strings.Count(block, once); count != 1 {
					t.Errorf("%q appears %d times in the declaration block, want once:\n%s", once, count, block)
				}
			}
			// The two cases replace the unqualified time rather than sitting beside it, so
			// the block states no third claim about the scan.
			if strings.Contains(block, "// gobigo| Time:") {
				t.Errorf("the declaration block states an unqualified time beside its two cases:\n%s", block)
			}

			// The cases belong to the declaration alone, so no target inside the body gains
			// one, and no case becomes a count of its own.
			for _, unwanted := range []string{
				"// gobigo| Time (best):", "// gobigo| Time (worst):",
			} {
				if count := strings.Count(annotated, unwanted); count != 1 {
					t.Errorf("the file states %d %s fields, want one at every level:\n%s",
						count, unwanted, annotated)
				}
			}
			// The declaration states the shared size once, and every counted statement
			// states the very same size dated at loop entry. The final miss return is
			// not a counted statement, so it carries no size, count or assumption.
			if count := strings.Count(annotated, "// gobigo| Input size: n = len(values)\n"); count != 1 {
				t.Errorf("the shared size is stated %d times, want once:\n%s", count, annotated)
			}
			targets, iterations, evaluations, executions, cumulative := scanCounts(detail)
			for label, want := range map[string]int{
				"Iterations:": iterations, "Evaluations:": evaluations,
				"Executions:": executions, "Cumulative time:": cumulative,
			} {
				if count := strings.Count(annotated, "// gobigo| "+label); count != want {
					t.Errorf("the file states %d %s fields at the %s level, want %d:\n%s",
						count, label, detail, want, annotated)
				}
			}
			// Every count is a conditional frequency or upper bound scoped to one entry
			// into the loop, the two equality figures stay apart, and no unqualified
			// total appears anywhere in the file. The summary level counts no statement,
			// so it states none of these values at all.
			if targets > 0 {
				for _, once := range []string{
					"Iterations: 0 if n = 0, otherwise 1 to n (per execution)",
					"Evaluations: 1 to n + 1 (per execution)",
					"Evaluations: 0 if n = 0, otherwise 1 to n (per execution)",
					"Cumulative time: O(n) (conditional)",
				} {
					if count := strings.Count(annotated, once); count != 1 {
						t.Errorf("%q appears %d times, want once:\n%s", once, count, annotated)
					}
				}
			}
			if strings.Contains(annotated, "(total)") {
				t.Errorf("the file states an unqualified total the scan does not report:\n%s", annotated)
			}
			if executions == 1 {
				if count := strings.Count(annotated,
					"Executions: 0 if n = 0, otherwise 0 or 1 (per execution)"); count != 1 {
					t.Errorf("the match return's execution count appears %d times, want once:\n%s", count, annotated)
				}
				if count := strings.Count(annotated, "Cumulative time: O(1) (conditional)"); count != 1 {
					t.Errorf("the match return's cumulative bound appears %d times, want once:\n%s", count, annotated)
				}
			}
			// The shared assumption travels with each counted statement, once per
			// target, beside the declaration's own once.
			if count := strings.Count(annotated, "// gobigo| Assumptions:"); count != 1+targets {
				t.Errorf("the Assumptions field appears %d times, want one per counted statement:\n%s",
					count, annotated)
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
			if got := readFileString(t, path); got != scanFixture {
				t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, scanFixture)
			}
		})
	}
}

// TestScanAnnotationsFollowTheSourceNames covers the names the declaration may use.
//
// Reasoning: every reference inside the shape proof is matched by the checker's own object
// identity, so the size is stated in the source's own parameter name and the two cases
// follow it. Nothing here is keyed on the name FirstIndex or on the name values.
func TestScanAnnotationsFollowTheSourceNames(t *testing.T) {
	const renamed = `package demo

func FindFirst(xs []int, wanted int) int {
	for position := 0; position < len(xs); position++ {
		if xs[position] == wanted {
			return position
		}
	}
	return -1
}
`
	root := workspace(t, map[string]string{"demo.go": renamed})
	path := filepath.Join(root, "demo.go")

	stdout, _, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}
	entry := flatten(entryOf(t, stdout, "func FindFirst,"))
	for _, want := range []string{"n = len(xs)", "Θ(1 + n)"} {
		if !strings.Contains(entry, want) {
			t.Errorf("the summary states %q in the renamed declaration:\n%s", want, entry)
		}
	}
	if strings.Contains(entry, "len(values)") {
		t.Errorf("the summary carries the name of a declaration it is not about:\n%s", entry)
	}

	if _, stderr, code := execute(t, "annotate", "--detail=summary", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	block := summaryBlock(t, readFileString(t, path), "// gobigo| Function: FindFirst\n")
	if !strings.Contains(block, "// gobigo| Input size: n = len(xs)") ||
		!strings.Contains(block, "// gobigo| Time (worst): Θ(1 + n) (conditional)") {
		t.Errorf("the block does not state the renamed size:\n%s", block)
	}

	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != renamed {
		t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, renamed)
	}
}

// TestScanHelpDescribesTheTwoCases covers what the usage text claims about the scan.
//
// Reasoning: the usage text is a claim about what the analysis reports today, so it has to
// name both cases, the one precondition they share, the fact that no unqualified time is
// reported, and the conditional counts the scan's statements carry at the wider levels.
func TestScanHelpDescribesTheTwoCases(t *testing.T) {
	// The usage text is wrapped to a column budget, so a phrase is matched past the breaks
	// it happens to fall across.
	text := flatten(usage)
	for _, want := range []string{
		"first-match scan", "Θ(1)", "Θ(1 + n)", "two tight conditional cases",
		"An empty slice performs the one guard that fails and no comparison",
		"the size n = len(values) at entry", "no unqualified time is reported",
		"the match return each carry conditional counts over one entry into the loop",
		"constant budget stays inconclusive",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("usage does not describe the scan, missing %q", want)
		}
	}
}

func TestRangeSearchGuide(t *testing.T) {
	find := analysisGuideBlock(t, "### First match with range", "go")
	locate := analysisGuideBlock(t, "### Finding a rune", "go")
	contains := analysisGuideBlock(t, "### Testing membership", "go")
	for _, tc := range []struct {
		name, function, source, size string
	}{
		{"slice index", "Find", find, "n = len(values)"},
		{"byte offset", "Locate", locate, "n = len(text) in bytes"},
		{"slice membership", "Contains", contains, "n = len(values)"},
		{"rune membership", "Contains", strings.Replace(contains, "values []int, key int", "values string, key rune", 1), "n = len(values) in bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.ReplaceAll(tc.source, "    ", "\t")
			checkRangeGuide(t, tc.function, src, tc.size)
		})
	}
}

func checkRangeGuide(t *testing.T, function, src, size string) {
	t.Helper()
	t.Run("budget", func(t *testing.T) {
		doc := checkedBudgetJSON(t, src, checkInconclusive)
		if doc.Counts.Unknown != 1 || doc.Counts.Established != 0 || doc.Counts.Inconclusive != 1 {
			t.Errorf("case bounds leaked into budget: %+v", doc.Counts)
		}
	})
	root := workspace(t, map[string]string{"find.go": src, "shadow.go": "package demo\nfunc len([]int) int { return 0 }\n"})
	for _, command := range []string{"analyze", "explain"} {
		out, err, code := execute(t, command, "--package", "find.go")
		if code != exitSuccess || err != "" || !strings.Contains(out, "two established cases") ||
			!strings.Contains(out, "best: Θ(1)") || !strings.Contains(out, "worst: Θ(1 + n)") ||
			!strings.Contains(out, size) || strings.Contains(out, "assuming:") || strings.Contains(out, "(conditional)") {
			t.Fatalf("%s returned %d, stderr %q\n%s", command, code, err, out)
		}
		if command == "explain" && strings.HasSuffix(size, " in bytes") && !strings.Contains(out, "UTF-8") {
			t.Errorf("missing decoding cost in %s", out)
		}
	}
	path := filepath.Join(root, "find.go")
	for _, detail := range detailLevels {
		if _, err, code := execute(t, "annotate", "--detail="+detail, "find.go"); code != exitSuccess {
			t.Fatalf("annotate %s returned %d: %s", detail, code, err)
		}
		block := summaryBlock(t, readFileString(t, path), "// gobigo| Function: "+function+"\n")
		if !strings.Contains(block, "Time (best): Θ(1)\n") || !strings.Contains(block, "Time (worst): Θ(1 + n)\n") ||
			!strings.Contains(block, "Input size: "+size+"\n") || strings.Contains(block, "Assumptions:") || strings.Contains(block, "Time:") {
			t.Errorf("unexpected %s summary:\n%s", detail, block)
		}
	}
	if _, err, code := execute(t, "strip", "find.go"); code != exitSuccess || readFileString(t, path) != src {
		t.Errorf("strip did not restore find.go, exit %d: %s", code, err)
	}
}

func TestBytePalindromeGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Checking a byte palindrome", "go")
	doc := checkedBudgetJSON(t, src, checkInconclusive)
	if doc.Counts.Unknown != 1 || doc.Counts.Inconclusive != 1 || doc.Counts.Established != 0 {
		t.Errorf("separate case bounds reached the budget: %+v", doc.Counts)
	}
	out, err, code := execute(t, "explain", "demo.go")
	for _, want := range []string{"two conditional cases", "n = len(text) in bytes", "best: Θ(1)", "worst: Θ(1 + n)", "floor(n/2)"} {
		if code != exitSuccess || err != "" || !strings.Contains(out, want) {
			t.Fatalf("expected %q in palindrome report, status %d, stderr %q\n%s", want, code, err, out)
		}
	}
}

// TestExplainStatesTheStatementCountsOfAScan covers the statement counts explain adds
// for the canonical first-match indexed scan.
//
// Reasoning: each of the three counted statements carries its own record, so each
// entry states only the fields relevant to it, labelled with what it counts, beside
// the conditional scope every count shares, the size definition and the shared
// assumption. The loop states no cumulative bound and no total over invocations, the
// analyze summary prints none of it, a proved byte scan handing back its index states
// the same counts over its size in bytes, and the counts follow the pair's own size
// symbol when the source renames the parameter.
func TestExplainStatesTheStatementCountsOfAScan(t *testing.T) {
	workspace(t, map[string]string{"demo.go": scanFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}

	// The loop carries the body entries and its own guard count, which is not the
	// equality test's: the guard and the comparison are different operations, and the
	// loop states no cumulative bound of its own.
	loopEntry := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, scanFixture, "for i := 0; i < len(values); i++ {"),
		columnOf(t, scanFixture, "for i := 0;"))))
	for _, want := range []string{
		"statement counts:",
		"conditional counts per loop entry (one invocation)",
		"size: n = len(values)",
		"body entries: 0 if n = 0, otherwise 1 to n",
		"guard evaluations: 1 to n + 1",
		"assuming: " + lenPrecondition,
	} {
		if !strings.Contains(loopEntry, want) {
			t.Errorf("the loop entry does not state %q:\n%s", want, loopEntry)
		}
	}
	for _, unwanted := range []string{"equality evaluations", "cumulative work of"} {
		if strings.Contains(loopEntry, unwanted) {
			t.Errorf("the loop entry carries %q, which no loop record states:\n%s", unwanted, loopEntry)
		}
	}

	// The equality test carries the comparisons and their cumulative comparison work,
	// and never the loop's guard count.
	ifEntry := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, scanFixture, "if values[i] == target {"),
		columnOf(t, scanFixture, "if values[i]"))))
	for _, want := range []string{
		"equality evaluations: 0 if n = 0, otherwise 1 to n",
		"cumulative work of the comparison test: O(n)",
		"size: n = len(values)",
		"assuming: " + lenPrecondition,
	} {
		if !strings.Contains(ifEntry, want) {
			t.Errorf("the equality test does not state %q:\n%s", want, ifEntry)
		}
	}
	if strings.Contains(ifEntry, "guard evaluations") {
		t.Errorf("the equality test carries the loop's guard count:\n%s", ifEntry)
	}

	// The match return carries its executions and the constant cumulative work, and
	// none of the loop's counts.
	returnEntry := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, scanFixture, "return i"),
		columnOf(t, scanFixture, "return i"))))
	for _, want := range []string{
		"executions: 0 if n = 0, otherwise 0 or 1",
		"cumulative work of the match return: O(1)",
		"size: n = len(values)",
		"assuming: " + lenPrecondition,
	} {
		if !strings.Contains(returnEntry, want) {
			t.Errorf("the match return does not state %q:\n%s", want, returnEntry)
		}
	}
	if strings.Contains(returnEntry, "body entries") {
		t.Errorf("the match return carries the loop's count:\n%s", returnEntry)
	}

	// The counts qualify the two cases in explain alone: the summary prints no
	// statement entry and no count of its own.
	summary, _, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d", code, exitSuccess)
	}
	for _, unwanted := range []string{"statement counts", "body entries:", "guard evaluations:",
		"equality evaluations", "executions:"} {
		if strings.Contains(summary, unwanted) {
			t.Errorf("the summary carries %q:\n%s", unwanted, summary)
		}
	}

	// A byte scan handing back its index carries the same counts over its size in
	// bytes: one byte comparison advances exactly one index per mismatch, even
	// within a UTF-8 rune, so the proved byte scan performs the same statement work
	// the indexed rule counts.
	const byteScan = `package demo

func FirstByte(text string, key byte) int {
	for i := 0; i < len(text); i++ {
		if text[i] == key {
			return i
		}
	}
	return -1
}
`
	workspace(t, map[string]string{"demo.go": byteScan})
	other, _, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("byte scan exit code = %d, want %d", code, exitSuccess)
	}
	byteLoop := flatten(entryOf(t, other, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, byteScan, "for i := 0; i < len(text); i++ {"),
		columnOf(t, byteScan, "for i := 0;"))))
	for _, want := range []string{
		"statement counts:",
		"conditional counts per loop entry (one invocation)",
		"size: n = len(text) in bytes",
		"body entries: 0 if n = 0, otherwise 1 to n",
		"guard evaluations: 1 to n + 1",
		"assuming: " + lenPrecondition,
	} {
		if !strings.Contains(byteLoop, want) {
			t.Errorf("the byte scan loop entry does not state %q:\n%s", want, byteLoop)
		}
	}
	byteGuard := flatten(entryOf(t, other, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, byteScan, "if text[i] == key {"),
		columnOf(t, byteScan, "if text[i]"))))
	for _, want := range []string{
		"equality evaluations: 0 if n = 0, otherwise 1 to n",
		"cumulative work of the comparison test: O(n)",
		"size: n = len(text) in bytes",
		"assuming: " + lenPrecondition,
	} {
		if !strings.Contains(byteGuard, want) {
			t.Errorf("the byte scan equality test does not state %q:\n%s", want, byteGuard)
		}
	}
	byteReturn := flatten(entryOf(t, other, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, byteScan, "return i"),
		columnOf(t, byteScan, "return i"))))
	for _, want := range []string{
		"executions: 0 if n = 0, otherwise 0 or 1",
		"cumulative work of the match return: O(1)",
		"size: n = len(text) in bytes",
	} {
		if !strings.Contains(byteReturn, want) {
			t.Errorf("the byte scan match return does not state %q:\n%s", want, byteReturn)
		}
	}

	// The summary prints none of the byte scan's counts either.
	byteSummary, _, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("byte scan analyze exit code = %d, want %d", code, exitSuccess)
	}
	for _, unwanted := range []string{"statement counts", "body entries:", "guard evaluations:",
		"equality evaluations", "executions:"} {
		if strings.Contains(byteSummary, unwanted) {
			t.Errorf("the byte scan summary carries %q:\n%s", unwanted, byteSummary)
		}
	}

	// A parameter named n moves the pair's size symbol to m, and the counts move with
	// it, because one letter names one size everywhere.
	const collision = `package demo

func FindFirst(n []int, wanted int) int {
	for i := 0; i < len(n); i++ {
		if n[i] == wanted {
			return i
		}
	}
	return -1
}
`
	workspace(t, map[string]string{"demo.go": collision})
	renamed, _, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("renamed exit code = %d, want %d", code, exitSuccess)
	}
	renamedLoop := flatten(entryOf(t, renamed, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, collision, "for i := 0; i < len(n); i++ {"),
		columnOf(t, collision, "for i := 0;"))))
	for _, want := range []string{"size: m = len(n)", "body entries: 0 if m = 0, otherwise 1 to m",
		"guard evaluations: 1 to m + 1", "assuming: " + lenPrecondition} {
		if !strings.Contains(renamedLoop, want) {
			t.Errorf("the renamed loop entry does not state %q:\n%s", want, renamedLoop)
		}
	}
	if strings.Contains(flatten(renamed), "len(values)") {
		t.Errorf("the renamed run carries a name it is not about:\n%s", renamed)
	}
}

// TestExplainStatesTheStatementCountsOfTheSkipForm covers the statement counts
// explain adds for the skip form of the first-match indexed scan.
//
// Reasoning: the skip form proves the same scan with the guard inverted and a bare
// continue, so explain states the inequality guard's comparisons under the
// inequality label, the continue's executions and cumulative work, and the match
// return's executions and constant cumulative work, each beside the conditional
// scope, the size definition and the shared assumption. The analyze summary prints
// none of it.
func TestExplainStatesTheStatementCountsOfTheSkipForm(t *testing.T) {
	const skipForm = `package demo

func FirstIndex(values []int, target int) int {
	for i := 0; i < len(values); i++ {
		if values[i] != target {
			continue
		}
		return i
	}
	return -1
}
`
	workspace(t, map[string]string{"demo.go": skipForm})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}

	// The inequality guard carries the comparisons and their cumulative work, and
	// never the equality label.
	guardEntry := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, skipForm, "if values[i] != target {"),
		columnOf(t, skipForm, "if values[i]"))))
	for _, want := range []string{
		"inequality evaluations: 0 if n = 0, otherwise 1 to n",
		"cumulative work of the comparison test: O(n)",
		"size: n = len(values)",
		"assuming: " + lenPrecondition,
	} {
		if !strings.Contains(guardEntry, want) {
			t.Errorf("the inequality guard does not state %q:\n%s", want, guardEntry)
		}
	}
	// The continue carries its executions and the cumulative work of the continue.
	continueEntry := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, skipForm, "continue"),
		columnOf(t, skipForm, "continue"))))
	for _, want := range []string{"executions: 0 to n", "cumulative work of the continue: O(n)"} {
		if !strings.Contains(continueEntry, want) {
			t.Errorf("the continue does not state %q:\n%s", want, continueEntry)
		}
	}

	// The match return keeps the executions and constant cumulative work.
	returnEntry := flatten(entryOf(t, stdout, fmt.Sprintf("statement, line %d:%d:",
		lineOf(t, skipForm, "return i"),
		columnOf(t, skipForm, "return i"))))
	for _, want := range []string{
		"executions: 0 if n = 0, otherwise 0 or 1",
		"cumulative work of the match return: O(1)",
	} {
		if !strings.Contains(returnEntry, want) {
			t.Errorf("the match return does not state %q:\n%s", want, returnEntry)
		}
	}

	// The counts qualify the two cases in explain alone: the summary prints none.
	summary, _, code := execute(t, "analyze", "demo.go")
	if code != exitSuccess {
		t.Fatalf("analyze exit code = %d, want %d", code, exitSuccess)
	}
	for _, unwanted := range []string{"statement counts", "body entries:", "guard evaluations:",
		"inequality evaluations", "equality evaluations", "executions:"} {
		if strings.Contains(summary, unwanted) {
			t.Errorf("the summary carries %q:\n%s", unwanted, summary)
		}
	}
}

// rangeScanFixture is the canonical range first-match scan: the space fact the
// range rule proves joins the two cases the same declaration states.
const rangeScanFixture = `package demo

func Find(values []int, target int) int {
	for i, value := range values {
		if value == target {
			return i
		}
	}
	return -1
}
`

// TestRangeSearchCarriesCasesAndSpace covers the coexistence of the two facts a
// proved range search states.
//
// Reasoning: the range search has two costs and no single one, and its storage is
// proved independently of them, so the declaration's entry states both established
// cases and both constant measures, and explain adds the evidence behind the
// measures. The summary block carries the two labelled cases and the two measures,
// with no assumption, because the record is established.
func TestRangeSearchCarriesCasesAndSpace(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": rangeScanFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("explain: exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	entry := flatten(entryOf(t, stdout, "func Find,"))
	for _, want := range []string{
		"two established cases", "best: Θ(1)", "worst: Θ(1 + n)",
		"additional space: Θ(1) per invocation", "output space: Θ(1) per invocation",
		"space evidence:", "never duplicates the input backing storage",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the entry does not state %q:\n%s", want, entry)
		}
	}
	if strings.Contains(entry, "assuming:") || strings.Contains(entry, "conditional on:") {
		t.Errorf("the entry states a condition the established facts do not carry:\n%s", entry)
	}

	if _, stderr, code := execute(t, "annotate", "--detail=summary", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	block := summaryBlock(t, readFileString(t, filepath.Join(root, "demo.go")), "// gobigo| Function: Find\n")
	for _, want := range []string{
		"// gobigo| Time (best): Θ(1)",
		"// gobigo| Time (worst): Θ(1 + n)",
		"// gobigo| Additional space: Θ(1)",
		"// gobigo| Output space: Θ(1)",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("the block does not state %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, "Assumptions:") {
		t.Errorf("the block states an assumption the established facts do not carry:\n%s", block)
	}
}
