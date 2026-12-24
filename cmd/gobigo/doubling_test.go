package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// safeDoubling is the shape the analysis proves: a fresh product seeded at the integer
// literal one, a loop that doubles it only while twice that product is at most the
// parameter, and the direct return.
const safeDoubling = `func FloorPower(n int) int {
	p := 1
	for p <= n/2 {
		p *= 2
	}
	return p
}`

// unsafeDoubling keeps the shape and drops the halved guard. On a 64-bit int the last
// admitted doubling passes MaxInt and wraps, so the product can reach zero and the loop
// never ends; the honest bound here is unknown, not logarithmic.
const unsafeDoubling = `func NextPower(n int) int {
	p := 1
	for p < n {
		p *= 2
	}
	return p
}`

const (
	doublingFile       = "package demo\n\n" + safeDoubling + "\n\n" + unsafeDoubling + "\n"
	safeDoublingFile   = "package demo\n\n" + safeDoubling + "\n"
	unsafeDoublingFile = "package demo\n\n" + unsafeDoubling + "\n"

	doublingSetup  = "p := 1"
	doublingLoop   = "for p <= n/2 {"
	doublingReturn = "return p"

	// doublingBound is what both proved scopes state, and doublingSize the one size
	// it is stated in.
	doublingBound = "Θ(1 + log₂ N)"
	doublingSize  = "N = max(1, n)"

	// doublingUpdate is the evidence clause naming the operation the source performs.
	doublingUpdate = "so multiplying by 2 cannot overflow"

	// The declaration-only storage measures, as explain and the annotation grammar
	// each state them. The proof claims no other storage figure.
	doublingAdditionalSpace = "additional space: Θ(1) per invocation"
	doublingOutputSpace     = "output space: Θ(1) per invocation"
	doublingAdditionalField = "Additional space: Θ(1)"
	doublingOutputField     = "Output space: Θ(1)"
)

// doublingStorageLabels are the annotation field labels this proof attaches to the
// declaration alone. A refusal matches the label alone, so it retires a stale measure
// whatever value the serializer rendered beside it.
var doublingStorageLabels = []string{"Additional space:", "Output space:"}

// TestCheckJSONCarriesBothDoublingVerdicts pins the proved bound and the refused guard
// side by side in one budget report.
//
// Reasoning: a logarithmic bound exceeds a constant budget on established evidence, so
// that declaration reads as over, while the guard the proof refuses stays unknown and
// reads as inconclusive rather than settling either way. The strict reader is what says
// the v1 contract still carries both, and the checked tree is untouched by the run.
func TestCheckJSONCarriesBothDoublingVerdicts(t *testing.T) {
	doc := checkedBudgetJSON(t, doublingFile, checkNeedsImprovement)
	if doc.Schema != checkreport.Schema || doc.Budget != "constant" || doc.Outcome != "needs_improvement" {
		t.Errorf("schema/budget/outcome = %q/%q/%q", doc.Schema, doc.Budget, doc.Outcome)
	}
	if want := (checkreport.Counts{Evaluated: 2, Over: 1, Inconclusive: 1, Established: 1, Unknown: 1}); doc.Counts != want {
		t.Errorf("counts = %+v, want %+v", doc.Counts, want)
	}
	byName := map[string]checkreport.Finding{}
	for _, finding := range doc.Findings {
		byName[finding.Name] = finding
	}

	proved := byName["func FloorPower"]
	if proved.Verdict != "over" || proved.Time.Growth != "logarithmic" || proved.Time.Certainty != "established" {
		t.Errorf("the proved declaration reports %+v, want an established logarithmic bound over budget", proved)
	}
	if got := proved.Time.Expression; got != "1 + log₂ N" {
		t.Errorf("expression = %q, want %q", got, "1 + log₂ N")
	}
	if len(proved.Time.Dimensions) != 1 || proved.Time.Dimensions[0].Symbol != "N" ||
		proved.Time.Dimensions[0].Definition != doublingSize {
		t.Errorf("dimensions = %+v, want the one clamped size", proved.Time.Dimensions)
	}
	// The overflow clause is one clause of the evidence, not the whole of it.
	if evidence := strings.Join(proved.Time.Evidence, "\n"); !strings.Contains(evidence, doublingUpdate) {
		t.Errorf("evidence does not carry the overflow clause %q: %q", doublingUpdate, proved.Time.Evidence)
	}

	refused := byName["func NextPower"]
	if refused.Verdict != "inconclusive" || refused.Time.Growth != "unknown" ||
		refused.Time.Certainty != "unknown" || len(refused.Time.Dimensions) != 0 ||
		len(refused.Time.Evidence) != 0 {
		t.Errorf("the refused guard reports %+v, want it to assert nothing", refused)
	}
	if refused.Reason == "" {
		t.Error("the inconclusive finding states no reason")
	}
}

// TestCheckJSONKeepsTheOverflowProneDoublingInconclusive covers the refused shape on its
// own, so the inconclusive outcome is not an artifact of the proved declaration beside it.
func TestCheckJSONKeepsTheOverflowProneDoublingInconclusive(t *testing.T) {
	doc := checkedBudgetJSON(t, unsafeDoublingFile, checkInconclusive)
	if doc.Outcome != "inconclusive" || doc.Budget != "constant" {
		t.Errorf("outcome/budget = %q/%q, want an inconclusive run against the constant budget",
			doc.Outcome, doc.Budget)
	}
	if want := (checkreport.Counts{Evaluated: 1, Inconclusive: 1, Unknown: 1}); doc.Counts != want {
		t.Errorf("counts = %+v, want %+v", doc.Counts, want)
	}
	if len(doc.Findings) != 1 {
		t.Fatalf("findings = %+v, want the one declaration", doc.Findings)
	}
	finding := doc.Findings[0]
	if finding.Name != "func NextPower" || finding.Verdict != "inconclusive" {
		t.Errorf("finding = %+v, want an inconclusive NextPower", finding)
	}
	if finding.Time.Growth == "logarithmic" || finding.Time.Expression != "" ||
		len(finding.Time.Dimensions) != 0 || len(finding.Time.Evidence) != 0 {
		t.Errorf("the wrap-prone loop claims a bound: %+v", finding.Time)
	}
}

// TestCheckJSONSkipCheckLeavesTheDoublingSetupAndReturn covers excluding the proved loop
// alone from a statement-by-statement assessment.
//
// Reasoning: the directive covers one direct statement, so the declaration turns into a
// coverage statement rather than a certificate. Its setup and return are each constant
// and read as within, and the proved logarithmic time stays on the declaration as the
// context of what was and was not assessed — the exclusion retires no proved bound. The
// file holds the proved declaration alone, so the pass is this declaration's own.
func TestCheckJSONSkipCheckLeavesTheDoublingSetupAndReturn(t *testing.T) {
	const directive = "//gobigo:skip-check reviewed separately\n\t"
	src := strings.Replace(safeDoublingFile, doublingLoop, directive+doublingLoop, 1)

	doc := checkedBudgetJSON(t, src, exitSuccess)
	if doc.Outcome != "pass" || doc.Counts != (checkreport.Counts{}) {
		t.Fatalf("outcome %q with declaration counts %+v, want a pass with none evaluated",
			doc.Outcome, doc.Counts)
	}
	want := checkreport.Statements{Total: 2, Within: 2, Excluded: 1}
	if doc.Statements != want || len(doc.Findings) != 0 || len(doc.Partial) != 1 {
		t.Fatalf("want the partial with %+v, got %+v", want, doc)
	}

	part := doc.Partial[0]
	if part.Name != "func FloorPower" || part.Time.Growth != "logarithmic" ||
		part.Time.Certainty != "established" || len(part.Time.Dimensions) != 1 ||
		part.Time.Dimensions[0].Definition != doublingSize {
		t.Errorf("the partial loses the declaration's proved time: %+v", part.Time)
	}
	if len(part.Excluded) != 1 || part.Excluded[0].Line != lineOf(t, src, doublingLoop) ||
		part.Excluded[0].Reason != "reviewed separately" {
		t.Errorf("exclusion = %+v, want the loop at its own line", part.Excluded)
	}
	if len(part.Assessed) != 2 {
		t.Fatalf("assessed = %+v, want the setup and the return", part.Assessed)
	}
	setup, returned := part.Assessed[0], part.Assessed[1]
	if setup.Line != lineOf(t, src, doublingSetup) || setup.Verdict != "within" || setup.Time.Growth != "constant" {
		t.Errorf("the setup reports %+v, want a constant statement within budget", setup)
	}
	if returned.Line != lineOf(t, src, doublingReturn) || returned.Verdict != "within" ||
		returned.Time.Growth != "constant" {
		t.Errorf("the return reports %+v, want a constant statement within budget", returned)
	}
}

// TestExplainNamesTheOverflowSafetyAndTheUpdate covers what explain says about the proved
// loop, and what it declines to say.
//
// Reasoning: the bound is only sound because the guard is halved, so the report has to
// name that safety and the update the source really performs beside the bound and the
// size it is stated in. The declaration also states the two constant storage measures
// of one invocation, and the proved loop and the refused shape state none, because the
// proof attaches its storage record to the declaration alone. The proof establishes no
// exact pass or guard count, so the count blocks a recognized halving loop carries are
// absent here too: a logarithmic bound is not a frequency, and borrowing one would state
// a fact the analyzer never proved.
func TestExplainNamesTheOverflowSafetyAndTheUpdate(t *testing.T) {
	workspace(t, map[string]string{"demo.go": doublingFile})
	stdout, _, code := execute(t, "explain", "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d", code, exitSuccess)
	}

	declaration := flatten(entryOf(t, stdout,
		fmt.Sprintf("func FloorPower, line %d:", lineOf(t, doublingFile, "func FloorPower"))))
	for _, want := range []string{doublingBound, "size: " + doublingSize, doublingUpdate,
		doublingAdditionalSpace, doublingOutputSpace} {
		if !strings.Contains(declaration, want) {
			t.Errorf("the declaration does not state %q:\n%s", want, declaration)
		}
	}
	loop := flatten(entryOf(t, stdout,
		fmt.Sprintf("statement, line %d:2:", lineOf(t, doublingFile, doublingLoop))))
	for _, want := range []string{doublingBound, "size: " + doublingSize, "per loop entry", doublingUpdate} {
		if !strings.Contains(loop, want) {
			t.Errorf("the loop does not state %q:\n%s", want, loop)
		}
	}
	// The storage measures belong to the declaration alone: the proved loop and the
	// refused shape beside it state no space figure.
	for _, silent := range []struct{ label, anchor string }{
		{"the loop", fmt.Sprintf("statement, line %d:2:", lineOf(t, doublingFile, doublingLoop))},
		{"the refused declaration",
			fmt.Sprintf("func NextPower, line %d:", lineOf(t, doublingFile, "func NextPower"))},
	} {
		entry := flatten(entryOf(t, stdout, silent.anchor))
		for _, stated := range []string{"additional space", "output space"} {
			if strings.Contains(entry, stated) {
				t.Errorf("%s states %q, which the proof attaches to the declaration alone:\n%s",
					silent.label, stated, entry)
			}
		}
	}
	for _, borrowed := range []string{"halving counts", "body entries"} {
		if strings.Contains(stdout, borrowed) {
			t.Errorf("the report states %q for a loop that proves no counts:\n%s", borrowed, stdout)
		}
	}
}

// doublingHuman is the comment a human wrote above the declaration, and doublingCRLF is
// that declaration as a disposable file: CRLF breaks throughout, the comment above it,
// and no final line break.
const doublingHuman = "// FloorPower returns the largest power of two at most n.\r\n"

var doublingCRLF = "package demo\r\n\r\n" + doublingHuman + strings.ReplaceAll(safeDoubling, "\n", "\r\n")

// TestEducationalAnnotationStatesTheDoublingBoundAndKeepsTheBytes covers the proved bound
// as an annotation on a file whose bytes the tool has to give back exactly.
//
// Reasoning: the bound belongs to the declaration and to its loop, which is where the
// proof states it, and the annotation states no count the proof does not establish. The
// file is disposable in the ways this project has to survive: CRLF breaks that must stay
// CRLF, a human comment that must survive, and a missing final break that annotate must
// not add. Recognizing its own work on a second run and restoring the source byte for
// byte on strip is what makes the bound reversible.
func TestEducationalAnnotationStatesTheDoublingBoundAndKeepsTheBytes(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": doublingCRLF})
	path := filepath.Join(root, "demo.go")
	if _, stderr, code := execute(t, "annotate", "--detail=educational", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	assertCRLFPreserved(t, "annotate", annotated)

	// The field assertions read the same bytes with the breaks folded back to LF, so
	// the block helpers can address their lines without restating the endings.
	blocks := strings.ReplaceAll(annotated, "\r\n", "\n")
	declaration := blockFields(summaryBlock(t, blocks, "// gobigo| Function: FloorPower\n"))
	if !slices.Contains(declaration, "Input size: "+doublingSize) ||
		!slices.Contains(declaration, "Time: "+doublingBound) {
		t.Errorf("the declaration block does not state the proved bound: %q", declaration)
	}
	// The declaration-only storage measures ride in the summary block beside the
	// bound, and the loop block states none.
	for _, field := range []string{doublingAdditionalField, doublingOutputField} {
		if !slices.Contains(declaration, field) {
			t.Errorf("the declaration block does not state %q: %q", field, declaration)
		}
	}
	loop := blockFields(statementBlock(t, blocks, doublingLoop))
	if !slices.Contains(loop, "Input size: "+doublingSize) || !slices.Contains(loop, "Time: "+doublingBound) {
		t.Errorf("the loop block does not state the proved bound: %q", loop)
	}
	// blockFields returns whole fields such as "Additional space: Θ(1)", so the
	// refusal has to compare each field against the label rather than look for a bare
	// substring of one.
	for _, field := range loop {
		for _, label := range doublingStorageLabels {
			if strings.HasPrefix(field, label) {
				t.Errorf("the loop block states %q, which the proof attaches to the declaration alone: %q",
					field, loop)
			}
		}
	}
	for _, label := range []string{"Iterations:", "Evaluations:", "Executions:"} {
		if strings.Contains(annotated, label) {
			t.Errorf("the annotations state %s, which this proof does not establish:\n%s", label, annotated)
		}
	}

	_, second, code := execute(t, "annotate", "--detail=educational", "demo.go")
	if code != exitSuccess || !strings.Contains(second, "demo.go: unchanged") {
		t.Fatalf("second annotate: code = %d, want %d (stderr %q)", code, exitSuccess, second)
	}
	if got := readFileString(t, path); got != annotated {
		t.Errorf("the second run rewrote the file:\n%q\nwant\n%q", got, annotated)
	}
	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != doublingCRLF {
		t.Errorf("stripping did not restore the source bytes:\n%q\nwant\n%q", got, doublingCRLF)
	}
}

// TestRefreshRetiresTheDoublingClaimsWhenTheGuardChanges covers refreshing the same
// disposable file after its proved guard is replaced by the wrap-prone one.
//
// Reasoning: the bound rested on the guard that is no longer there, so the refresh has to
// retire the size and the logarithmic bound in both scopes, retire the declaration-only
// storage measures with them, and state what the analyzer now refuses to bound. The
// human comment is not the tool's to change, and the bytes it wrote stay removable down
// to that edited source.
func TestRefreshRetiresTheDoublingClaimsWhenTheGuardChanges(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": doublingCRLF})
	path := filepath.Join(root, "demo.go")
	if _, stderr, code := execute(t, "annotate", "--detail=educational", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}

	annotated := readFileString(t, path)
	const (
		provedGuard    = "\t" + doublingLoop + "\r\n"
		wrapProneGuard = "\tfor p < n {\r\n"
	)
	if count := strings.Count(annotated, provedGuard); count != 1 {
		t.Fatalf("the annotated file carries the proved guard %d times, want once", count)
	}
	// The same one-line edit on the clean source is the file strip has to hand back.
	clean := strings.Replace(doublingCRLF, provedGuard, wrapProneGuard, 1)
	write(t, path, strings.Replace(annotated, provedGuard, wrapProneGuard, 1))

	if _, stderr, code := execute(t, "annotate", "--detail=educational", "demo.go"); code != exitSuccess {
		t.Fatalf("refresh: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	refreshed := readFileString(t, path)
	assertCRLFPreserved(t, "refresh", refreshed)
	for _, stale := range []string{doublingBound, "Input size: " + doublingSize} {
		if strings.Contains(refreshed, stale) {
			t.Errorf("the refresh keeps the stale claim %q:\n%s", stale, refreshed)
		}
	}
	// The stale storage claims are refused by label whatever value sits beside it, so a
	// refresh that re-rendered a different measure would still fail.
	for _, label := range doublingStorageLabels {
		if strings.Contains(refreshed, label) {
			t.Errorf("the refresh keeps a stale %s field:\n%s", label, refreshed)
		}
	}
	if count := strings.Count(refreshed, "Time: unknown"); count != 2 {
		t.Errorf("the refresh states unknown %d times, want the declaration and its loop:\n%s", count, refreshed)
	}
	if !strings.Contains(refreshed, doublingHuman) {
		t.Errorf("the refresh dropped the human comment:\n%s", refreshed)
	}

	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != clean {
		t.Errorf("stripping did not restore the edited source:\n%q\nwant\n%q", got, clean)
	}
}

// assertCRLFPreserved states that every break in text is a CRLF pair and that the file
// still ends where the source ended, without a break.
func assertCRLFPreserved(t *testing.T, action, text string) {
	t.Helper()
	breaks, pairs := strings.Count(text, "\n"), strings.Count(text, "\r\n")
	if pairs != breaks {
		t.Errorf("%s wrote %d bare line breaks among %d, want every break to stay CRLF", action, breaks-pairs, breaks)
	}
	if !strings.HasSuffix(doublingCRLF, "\n") && strings.HasSuffix(text, "\n") {
		t.Errorf("%s added the final line break the source never had", action)
	}
}
