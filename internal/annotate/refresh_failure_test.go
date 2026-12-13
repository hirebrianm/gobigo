package annotate_test

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These tests cover the failure handling of the refresh lifecycle: every safety
// check preserves the complete original input, the intermediate stripped snapshot
// never escapes as a successful refresh, and legitimate individual placement skips
// are reported rather than concealed.
//
// Each test asserts that the returned bytes equal the input exactly. That is the
// all-or-nothing guarantee read directly off the result, so a regression that
// returned the annotation-free snapshot — or a partially transformed one — fails
// here even if the outcome name were somehow right.

// reasonMalformedText is the pinned refusal for a malformed annotation region. It
// is the ownership engine's own refusal, reached unchanged through the lifecycle:
// a malformed region makes the snapshot ineligible before any byte moves.
const reasonMalformedText = "the file contains a malformed annotation region, so no byte of it may be removed"

// reasonFmtClause is the distinguishing clause of the FMT-1 refusal. The full sentence
// names the guarantee rather than the step that raised it, so the clause is what
// identifies which safety check refused.
const reasonFmtClause = "not gofmt-stable even though the original was"

// requireRefusesRefresh fails the test unless the refresh refused and preserved the
// complete original input.
//
// The refusal is asserted as both dispositions: Outcome over the removal half and
// Insert over the replacement half. A refusal that reported only one of them would
// leave a caller reading the other for a disposition that did not happen.
func requireRefusesRefresh(t *testing.T, before []byte, snap source.Snapshot, result annotate.RefreshResult) {
	t.Helper()
	requireNoMutation(t, before, snap)
	if result.Changed() {
		t.Errorf("Changed() = true on refusal (outcome %v, insert %v, reason %q)",
			result.Outcome, result.Insert, result.Reason)
	}
	if result.Outcome != annotate.OutcomeSkipped || result.Insert != annotate.OutcomeRefused {
		t.Errorf("outcome = %v/%v, want OutcomeSkipped/OutcomeRefused", result.Outcome, result.Insert)
	}
	if string(result.Data) != string(before) {
		t.Errorf("refused refresh returned different bytes:\n got %q\nwant %q", result.Data, before)
	}
	if strings.Contains(string(result.Data), "gobigo:begin") && !strings.Contains(string(before), "gobigo:begin") {
		t.Errorf("a refused refresh leaked the stripped snapshot")
	}
	if len(result.Data) > 0 && len(before) > 0 && &result.Data[0] == &before[0] {
		t.Error("refused refresh aliased the input buffer")
	}
}

// requireRefreshRefusedForReason fails the test unless the refresh refused, preserved
// the complete original input, and explained the refusal with a reason containing
// want. want is the distinguishing clause of a specific refusal, so a different safety
// check firing does not satisfy it.
func requireRefreshRefusedForReason(t *testing.T, before []byte, snap source.Snapshot, result annotate.RefreshResult, want string) {
	t.Helper()
	requireRefusesRefresh(t, before, snap, result)
	if !strings.Contains(result.Reason, want) {
		t.Errorf("refusal reason = %q, want it to contain %q", result.Reason, want)
	}
}

// TestRefreshRefusesMalformedAnnotation covers a malformed annotation region: the
// whole file is skipped and every byte is preserved, the malformed region included.
func TestRefreshRefusesMalformedAnnotation(t *testing.T) {
	// The block is never closed, so the region is malformed.
	src := "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Time: Θ(1)\n" +
		"func Demo(n int) int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"

	snap, file := discoverOne(t, src)
	requireParsed(t, file)
	before := append([]byte(nil), snap.Data...)

	result, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	requireRefusesRefresh(t, before, snap, result)

	if result.Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", result.Outcome)
	}
	if result.Reason != reasonMalformedText {
		t.Errorf("Reason = %q, want %q", result.Reason, reasonMalformedText)
	}
	// The request provider never ran: discovery and validation come first.
	if len(result.Plan.Placements) != 0 || len(result.Plan.Skips) != 0 {
		t.Errorf("a plan was produced for a refused refresh: %+v", result.Plan)
	}
}

// TestRefreshRefusesStaleSyntaxResult covers a discovery result that was not
// discovered from the snapshot's bytes. Its nodes and positions describe another
// source, so the refresh is refused before any position is trusted.
func TestRefreshRefusesStaleSyntaxResult(t *testing.T) {
	snap, file := discoverOne(t, refreshDemo)
	requireParsed(t, file)
	before := append([]byte(nil), snap.Data...)

	// The result belongs to different content under the same path.
	stale := source.Snapshot{Path: snap.Path, Data: []byte("package other\n\nfunc Other() {}\n")}
	staleFile := syntax.Discover([]source.Snapshot{stale})[0]

	result, err := refresh(t, snap, staleFile, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	requireRefusesRefresh(t, before, snap, result)
	if result.Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", result.Outcome)
	}
	if !strings.Contains(result.Reason, "stale") {
		t.Errorf("Reason = %q, want the stale-result refusal", result.Reason)
	}
}

// TestRefreshRefusesUnpairedSyntaxResult covers a discovery result naming a
// different path, which belongs to another file entirely.
func TestRefreshRefusesUnpairedSyntaxResult(t *testing.T) {
	snap, file := discoverOne(t, refreshDemo)
	requireParsed(t, file)
	before := append([]byte(nil), snap.Data...)

	other := source.Snapshot{Path: syntheticPath + ".other", Data: snap.Data}
	otherFile := syntax.Discover([]source.Snapshot{other})[0]

	result, err := refresh(t, snap, otherFile, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	requireRefusesRefresh(t, before, snap, result)
	if result.Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", result.Outcome)
	}
	if !strings.Contains(result.Reason, "no matching syntax discovery result") {
		t.Errorf("Reason = %q, want the unpaired refusal", result.Reason)
	}
}

// TestRefreshRefusesIncompleteOriginal covers a source whose parse does not
// complete. Ownership cannot be decided from a partial parse, so nothing is touched.
func TestRefreshRefusesIncompleteOriginal(t *testing.T) {
	// The function has no closing brace.
	src := "package demo\n\nfunc Demo(n int) int {\n\ttotal := 0\n\treturn total\n"

	snap, file := discoverOne(t, src)
	if file.Complete {
		t.Fatalf("fixture was expected not to parse completely")
	}
	before := append([]byte(nil), snap.Data...)

	result, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	requireRefusesRefresh(t, before, snap, result)
	if result.Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", result.Outcome)
	}
}

// TestRefreshRefusesRequestProviderFailure covers a provider that fails. A failed
// analysis is not evidence that nothing should be annotated, so the refresh is
// refused rather than treated as an empty annotation set.
func TestRefreshRefusesRequestProviderFailure(t *testing.T) {
	snap, file := discoverOne(t, refreshAnnotated)
	requireParsed(t, file)
	before := append([]byte(nil), snap.Data...)

	called := false
	result, err := refresh(t, snap, file, func(syntax.File) ([]annotate.Request, error) {
		called = true
		return nil, errProvider
	})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// The provider did run, and its failure was reported as a refusal.
	if !called {
		t.Error("the request provider was never called")
	}
	requireRefusesRefresh(t, before, snap, result)
	if !strings.Contains(result.Reason, "request provider failed") {
		t.Errorf("Reason = %q, want the provider-failure refusal", result.Reason)
	}
	if !strings.Contains(result.Reason, errProvider.Error()) {
		t.Errorf("Reason = %q, want it to carry the provider's own error", result.Reason)
	}
}

// TestRefreshRefusesProtectedSource covers a source whose removal plan would
// disturb a protected build-constraint header: the whole file is skipped and every
// byte is preserved.
func TestRefreshRefusesProtectedSource(t *testing.T) {
	// A build constraint is protected, and an owned annotation sitting inside the
	// protected zone makes the removal plan refuse.
	src := "//go:build linux\n" +
		"\n" +
		"package demo\n" +
		"\n" +
		"// Demo is documented.\n" +
		"//go:generate echo demo\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: Demo\n" +
		"// gobigo| Time: Θ(n)\n" +
		"// gobigo:end\n" +
		"func Demo(n int) int {\n" +
		"\ttotal := 0\n" +
		"\treturn total\n" +
		"}\n"

	snap, file := discoverOne(t, src)
	if !file.Complete {
		t.Fatalf("fixture does not parse completely")
	}
	before := append([]byte(nil), snap.Data...)

	result, err := refresh(t, snap, file, cleanRequester(t, "Θ(n)"))
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	requireRefusesRefresh(t, before, snap, result)
	if result.Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", result.Outcome)
	}
	if result.Reason != reasonProtectedText {
		t.Errorf("Reason = %q, want %q", result.Reason, reasonProtectedText)
	}
}

// TestRefreshPreservesOriginalOnSkippedRequests covers the case where requests were
// supplied but none could be placed safely. The source is left exactly as it was and
// the skips are reported, rather than the annotations being stripped away and never
// replaced.
func TestRefreshPreservesOriginalOnSkippedRequests(t *testing.T) {
	// Both statements share one physical line, so rule P9 never splits it.
	src := "package demo\n" +
		"\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\ttotal := 0; other := n\n" +
		"\treturn total + other\n" +
		"}\n"

	snap, file := discoverOne(t, src)
	requireParsed(t, file)
	before := append([]byte(nil), snap.Data...)

	provider := func(clean syntax.File) ([]annotate.Request, error) {
		return []annotate.Request{{
			Target:     statementNamed(t, clean, "other"),
			Annotation: compact(field("Time", "Θ(1)")),
		}}, nil
	}

	result, err := refresh(t, snap, file, provider)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireNoMutation(t, before, snap)
	if result.Changed() {
		t.Errorf("Changed() = true, want false (reason %q)", result.Reason)
	}
	if string(result.Data) != string(before) {
		t.Errorf("bytes changed:\n got %q\nwant %q", result.Data, before)
	}
	if len(result.Plan.Skips) != 1 {
		t.Fatalf("Skips = %d, want 1: the unplaceable request is reported", len(result.Plan.Skips))
	}
	if !strings.Contains(result.Reason, "no request produced a safe placement") {
		t.Errorf("Reason = %q, want the no-placement explanation", result.Reason)
	}
}

// TestRefreshKeepsSafePlacementsAlongsideSkips covers the requirement that an
// individual skip neither conceals itself nor blocks the placements that are safe.
func TestRefreshKeepsSafePlacementsAlongsideSkips(t *testing.T) {
	src := "package demo\n" +
		"\n" +
		"// Demo sums a range.\n" +
		"func Demo(n int) int {\n" +
		"\ttotal := 0; other := n\n" +
		"\treturn total + other\n" +
		"}\n"

	snap, file := discoverOne(t, src)
	requireParsed(t, file)

	// One request targets the declaration, which places safely, and one targets a
	// statement sharing a physical line, which must be skipped.
	provider := func(clean syntax.File) ([]annotate.Request, error) {
		return []annotate.Request{
			{
				Target:     funcDeclNamed(t, clean, "Demo"),
				Annotation: summary(field("Function", "Demo"), field("Time", "Θ(n)")),
			},
			{
				Target:     statementNamed(t, clean, "other"),
				Annotation: compact(field("Time", "Θ(1)")),
			},
		}, nil
	}

	result, err := refresh(t, snap, file, provider)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// The safe placement is applied and the skip is reported alongside it.
	if !result.Changed() {
		t.Fatalf("Changed() = false, want true (reason %q)", result.Reason)
	}
	if len(result.Plan.Placements) != 1 {
		t.Errorf("Placements = %d, want 1", len(result.Plan.Placements))
	}
	if len(result.Plan.Skips) != 1 {
		t.Errorf("Skips = %d, want 1: the unplaceable request is reported, not concealed", len(result.Plan.Skips))
	}
	requireRefreshed(t, result, "package demo\n"+
		"\n"+
		"// gobigo:begin\n"+
		"// gobigo| Function: Demo\n"+
		"// gobigo| Time: Θ(n)\n"+
		"// gobigo:end:sep\n"+
		"\n"+
		"// Demo sums a range.\n"+
		"func Demo(n int) int {\n"+
		"\ttotal := 0; other := n\n"+
		"\treturn total + other\n"+
		"}\n")
}

// TestRefreshDoesNotMutateInput proves the lifecycle never alters the snapshot a
// caller still holds, on both the changed and the unchanged paths.
func TestRefreshDoesNotMutateInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		time string
	}{
		{"clean-source", refreshDemo, "Θ(n)"},
		{"annotated-source", refreshAnnotated, "Θ(n)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, tc.src)
			requireParsed(t, file)
			before := append([]byte(nil), snap.Data...)

			result, err := refresh(t, snap, file, cleanRequester(t, tc.time))
			if err != nil {
				t.Fatalf("Refresh: %v", err)
			}
			requireNoMutation(t, before, snap)

			// The result never aliases the input, so a caller may retain or
			// modify it without affecting the snapshot.
			if len(result.Data) > 0 && &result.Data[0] == &snap.Data[0] {
				t.Error("the result aliases the input slice")
			}
		})
	}
}

// TestRefreshRequestsTargetCleanSnapshotNodes proves the architectural requirement
// directly: a request whose target belongs to the original annotated tree is
// rejected, because the clean snapshot's removal of annotations changes physical
// offsets and AST identities.
func TestRefreshRequestsTargetCleanSnapshotNodes(t *testing.T) {
	snap, file := discoverOne(t, refreshAnnotated)
	requireParsed(t, file)
	before := append([]byte(nil), snap.Data...)

	// Nodes from the original tree, captured before the lifecycle runs. The clean
	// snapshot is a different parse with different node identities.
	originalTargets := []*syntax.Node{}
	for _, n := range file.Nodes {
		if _, ok := n.Node.(*ast.FuncDecl); ok {
			originalTargets = append(originalTargets, n)
		}
	}
	if len(originalTargets) == 0 {
		t.Fatalf("fixture has no function declaration")
	}

	// The provider supplies a request targeting the ORIGINAL tree's node.
	provider := func(syntax.File) ([]annotate.Request, error) {
		return []annotate.Request{{
			Target:     originalTargets[0],
			Annotation: summary(field("Function", "Demo"), field("Time", "Θ(n)")),
		}}, nil
	}

	result, err := refresh(t, snap, file, provider)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// The foreign node is rejected rather than placed against the wrong tree.
	requireNoMutation(t, before, snap)
	if result.Changed() {
		t.Errorf("Changed() = true, want false: a foreign target must not be placed (reason %q)", result.Reason)
	}
	if string(result.Data) != string(before) {
		t.Errorf("bytes changed:\n got %q\nwant %q", result.Data, before)
	}
	if len(result.Plan.Skips) != 1 {
		t.Fatalf("Skips = %d, want 1", len(result.Plan.Skips))
	}
	if !strings.Contains(result.Plan.Skips[0].Reason, "does not belong to this syntax discovery result") {
		t.Errorf("skip reason = %q, want the foreign-node rejection", result.Plan.Skips[0].Reason)
	}
}

// TestRefreshProviderReceivesCleanSyntax proves the provider is handed the clean
// snapshot's discovery result, not the original's: the clean tree is the one whose
// nodes the refreshed bytes will contain.
func TestRefreshProviderReceivesCleanSyntax(t *testing.T) {
	snap, file := discoverOne(t, refreshAnnotated)
	requireParsed(t, file)

	var cleanNodes int
	var cleanHasAnnotations bool
	_, err := refresh(t, snap, file, func(clean syntax.File) ([]annotate.Request, error) {
		cleanNodes = len(clean.Nodes)
		// The clean snapshot holds no owned annotation, so it holds no comment
		// whose text opens a block.
		for _, group := range clean.Comments {
			for _, c := range group.List {
				if strings.Contains(c.Text, "gobigo:begin") {
					cleanHasAnnotations = true
				}
			}
		}
		return []annotate.Request{{
			Target:     funcDeclNamed(t, clean, "Demo"),
			Annotation: summary(field("Function", "Demo"), field("Time", "Θ(n)")),
		}}, nil
	})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	if cleanNodes != len(file.Nodes) {
		t.Errorf("clean nodes = %d, original nodes = %d: the provider received the original tree",
			cleanNodes, len(file.Nodes))
	}
	if cleanHasAnnotations {
		t.Error("the clean snapshot still holds an annotation: stripping did not run before the provider")
	}
}

// TestRefreshRefusesFormattingRegressionFromStripping covers the FMT-1 guarantee read
// across the whole transformation rather than only across the insertion.
//
// The existing annotation sits between the two statements and is what keeps their
// trailing comments apart: gofmt aligns each half of the broken run separately, so the
// single-space comments are already aligned and the file is gofmt-clean. Removing the
// annotation leaves the two comments adjacent, and the replacement placed above the
// first assignment does not separate them again — it only moves above the run — so the
// formatter widens the gap and rewrites the candidate. A candidate validator comparing
// only against that annotation-free snapshot sees an unstable original and lets the
// candidate through, so the refresh would hand back a file gofmt rewrites: a formatting
// regression it had no business introducing while claiming to preserve the caller's
// formatting.
//
// The incoming annotated file is the gofmt-clean baseline here, so the refresh is
// refused and every byte is preserved.
func TestRefreshRefusesFormattingRegressionFromStripping(t *testing.T) {
	// The annotation sits between two statements whose trailing comments gofmt
	// aligns once they are adjacent.
	const input = "package p\n\nfunc F() int {\n" +
		"\tx := 1 // short\n" +
		"\t// gobigo Time: O(n)\n" +
		"\tlonger := 2 // long\n" +
		"\treturn x + longer\n}\n"
	// Stripping the annotation joins the two statements. It removes only the owned
	// line, so the single-space comments keep the width the annotated file gave them;
	// gofmt then widens the gap to align the run, which is why this snapshot is not
	// gofmt-clean and the stripped baseline alone could not have caught the regression.
	const strippedSource = "package p\n\nfunc F() int {\n" +
		"\tx := 1 // short\n" +
		"\tlonger := 2 // long\n" +
		"\treturn x + longer\n}\n"

	snap, file := discoverOne(t, input)
	requireParsed(t, file)
	before := append([]byte(nil), snap.Data...)
	requireGofmtClean(t, snap.Data, "the incoming annotated file")
	if gofmtStable([]byte(strippedSource)) {
		t.Fatal("the fixture's annotation-free snapshot is unexpectedly gofmt-clean, so the stripped baseline could not have hidden the regression")
	}

	result, err := refresh(t, snap, file, func(clean syntax.File) ([]annotate.Request, error) {
		// The provider receives the annotation-free snapshot. Pinning it here is what
		// makes the refusal below attributable to the oracle and not to a wrong source:
		// the snapshot the provider sees is the one whose comments are not yet aligned.
		if !clean.MatchesSnapshot(source.Snapshot{Path: clean.Path, Data: []byte(strippedSource)}) {
			t.Error("the provider did not receive the annotation-free snapshot this fixture expects")
		}
		return []annotate.Request{{
			Target:     statementNamed(t, clean, "x"),
			Annotation: compact(field("Time", "O(1)")),
		}}, nil
	})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	requireRefreshRefusedForReason(t, before, snap, result, reasonFmtClause)
}

// TestRefreshRefusesFormattingRegressionTheStrippedSnapshotShows covers the FMT-1
// guarantee from the other side: the incoming annotated file is not gofmt-clean while
// the annotation-free snapshot is.
//
// The annotation is indented with spaces inside a tab-indented body, so the formatter
// was already re-indenting the file the caller handed over and that file binds nothing.
// Stripping it leaves gofmt-clean source, and that snapshot does bind the candidate:
// the replacement carries a trailing non-breaking space the ownership grammar accepts
// and the formatter trims, so the candidate is not gofmt-stable. A validator checking
// only the incoming file sees an unstable baseline, lets the candidate through, and
// hands back a file gofmt rewrites — a regression the refresh introduced into source
// that was already clean once its annotations were gone.
//
// The control runs the same placement with a value the formatter leaves alone, so the
// refusal cannot pass by refusing everything.
func TestRefreshRefusesFormattingRegressionTheStrippedSnapshotShows(t *testing.T) {
	// The space-indented annotation line is what the formatter would re-indent, and
	// removing it leaves the tab-indented body it already wanted.
	const input = "package p\n\nfunc F() int {\n" +
		"    // gobigo Time: O(n)\n" +
		"\tx := 1\n" +
		"\treturn x\n}\n"
	const cleanSource = "package p\n\nfunc F() int {\n" +
		"\tx := 1\n" +
		"\treturn x\n}\n"

	for _, tc := range []struct {
		name    string
		value   string
		refused bool
	}{
		{name: "control", value: "O(1)"},
		{name: "refused", value: "O(1)\u00a0", refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, input)
			requireParsed(t, file)
			before := append([]byte(nil), snap.Data...)
			if gofmtStable(snap.Data) {
				t.Fatal("the fixture's annotated file is unexpectedly gofmt-clean, so the incoming baseline could not have hidden the regression")
			}
			requireGofmtClean(t, []byte(cleanSource), "the annotation-free snapshot")

			result, err := refresh(t, snap, file, func(clean syntax.File) ([]annotate.Request, error) {
				// The provider's view is what tells the two baselines apart: the file it
				// receives is the clean one, and only it is gofmt-clean in this fixture.
				if !clean.MatchesSnapshot(source.Snapshot{Path: clean.Path, Data: []byte(cleanSource)}) {
					t.Fatal("the provider did not receive the annotation-free snapshot this fixture expects")
				}
				return []annotate.Request{{
					Target:     statementNamed(t, clean, "x"),
					Annotation: compact(field("Time", tc.value)),
				}}, nil
			})
			if err != nil {
				t.Fatalf("Refresh: %v", err)
			}

			if !tc.refused {
				requireRefreshed(t, result, strings.Replace(cleanSource, "\tx := 1", "\t// gobigo Time: O(1)\n\tx := 1", 1))
				requireRefreshRestoresClean(t, cleanSource, result.Data)
				return
			}

			requireRefreshRefusedForReason(t, before, snap, result, reasonFmtClause)
			if len(result.Plan.Placements) != 0 {
				t.Errorf("refusal reports %d placements, want 0: %v", len(result.Plan.Placements), result.Plan.Placements)
			}
			if len(result.Plan.Skips) != 0 {
				t.Errorf("refusal reports %d skips, want 0: %v", len(result.Plan.Skips), result.Plan.Skips)
			}
			if len(result.Ownership.Findings) == 0 {
				t.Error("the refusal dropped the ownership findings the original annotation produced")
			}
		})
	}
}

// TestRefreshRefusesCandidateAndKeepsPlannerSkip covers a refusal raised by candidate
// validation alongside a request the planner skipped.
//
// The trailing non-breaking space is accepted by the ownership grammar and survives
// planning, but the formatter trims it from the comment, so the candidate fails the
// FMT-1 check. The second request is a separate, legitimate skip: its insertion point
// falls between two lines that both carry trailing comments. The refusal drops the
// whole transformation, and must not drop that diagnostic with it — the skip keeps its
// target and its explanation, and the one placement the planner resolved is not
// reported as applied.
func TestRefreshRefusesCandidateAndKeepsPlannerSkip(t *testing.T) {
	const input = "package p\n\nfunc F() int {\n" +
		"\t// gobigo Time: O(n)\n" +
		"\tx := 1      // short\n" +
		"\tlonger := 2 // long\n" +
		"\treturn x + longer\n}\n"
	// The annotation-free snapshot the provider receives: the fixture above with the
	// owned annotation line removed.
	const cleanSource = "package p\n\nfunc F() int {\n" +
		"\tx := 1      // short\n" +
		"\tlonger := 2 // long\n" +
		"\treturn x + longer\n}\n"

	for _, tc := range []struct {
		name  string
		value string
		mixed bool
		// refused marks the cases candidate validation refuses. The control is the
		// same placement with a value the formatter leaves alone, so it succeeds and
		// strips back exactly: without it the refusals below could pass by refusing
		// everything.
		refused bool
	}{
		{name: "control", value: "O(1)"},
		{name: "refused", value: "O(1)\u00a0", refused: true},
		{name: "refused_with_skip", value: "O(1)\u00a0", mixed: true, refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, input)
			requireParsed(t, file)
			before := append([]byte(nil), snap.Data...)
			requireGofmtClean(t, snap.Data, "the incoming annotated file")

			var wantSkip annotate.Skip
			var sawSkip bool
			result, err := refresh(t, snap, file, func(clean syntax.File) ([]annotate.Request, error) {
				reqs := []annotate.Request{{
					Target:     statementNamed(t, clean, "x"),
					Annotation: compact(field("Time", tc.value)),
				}}
				if tc.mixed {
					reqs = append(reqs, annotate.Request{
						Target:     statementNamed(t, clean, "longer"),
						Annotation: compact(field("Time", "O(1)")),
					})
				}
				// Planning is the caller's own view of the same requests, taken from
				// the clean snapshot the provider receives. It is what tells the test
				// which skip to expect, independently of the refresh result. The
				// digest check confirms that reconstruction is the tree it describes.
				cleanSnap := source.Snapshot{Path: clean.Path, Data: []byte(cleanSource)}
				if !clean.MatchesSnapshot(cleanSnap) {
					t.Fatal("the provider did not receive the annotation-free snapshot this fixture expects")
				}
				plan, planErr := annotate.PlanAnnotations(cleanSnap.Data, clean, reqs)
				if planErr != nil {
					t.Fatalf("PlanAnnotations: %v", planErr)
				}
				if len(plan.Placements) != 1 || len(plan.Skips) != len(reqs)-1 {
					t.Fatalf("planning resolved %d placements and %d skips, want 1 and %d",
						len(plan.Placements), len(plan.Skips), len(reqs)-1)
				}
				if tc.mixed {
					wantSkip = plan.Skips[0]
					if wantSkip.Target != reqs[1].Target {
						t.Fatal("the expected skip does not target the second request")
					}
					if !strings.Contains(wantSkip.Reason, "alignment") {
						t.Errorf("the expected skip reason = %q, want the trailing-comment alignment explanation", wantSkip.Reason)
					}
					sawSkip = true
				}
				return reqs, nil
			})
			if err != nil {
				t.Fatalf("Refresh: %v", err)
			}
			if tc.mixed && !sawSkip {
				t.Fatal("the provider did not run, so nothing was asserted")
			}

			if !tc.refused {
				// The positive control: the same placement with a value the formatter
				// leaves alone succeeds and strips back to the clean snapshot.
				requireRefreshed(t, result, strings.Replace(input, "O(n)", "O(1)", 1))
				requireRefreshRestoresClean(t, cleanSource, result.Data)
				return
			}

			requireRefreshRefusedForReason(t, before, snap, result, reasonFmtClause)
			// The refusal preserves the ownership findings the incoming file's
			// annotations were classified under, so a caller still learns what the file
			// held even though nothing was changed.
			if len(result.Ownership.Findings) == 0 {
				t.Error("the refusal dropped the ownership findings the original annotations produced")
			}
			if !result.Ownership.Eligible {
				t.Errorf("Ownership.Eligible = false, want true: the original was eligible and was refused by candidate validation")
			}
			if !tc.mixed {
				// The plain refusal carries no skip: the only request was placed, and
				// it is candidate validation that refused it.
				if len(result.Plan.Skips) != 0 {
					t.Errorf("refusal reports %d skips, want 0: %v", len(result.Plan.Skips), result.Plan.Skips)
				}
			} else {
				// The planner's skip is the diagnostic the refusal must not take with
				// it: it keeps its target and its explanation even though no placement
				// was applied.
				if len(result.Plan.Skips) != 1 {
					t.Fatalf("refusal reports %d skips, want 1: %v", len(result.Plan.Skips), result.Plan.Skips)
				}
				if result.Plan.Skips[0] != wantSkip {
					t.Errorf("the planner's skip did not survive the refusal:\n got %v\nwant %v",
						result.Plan.Skips[0], wantSkip)
				}
			}
			// The resolved placement was never applied, so it is not reported at all:
			// a placement in a refused result would describe a change Changed() denies.
			if len(result.Plan.Placements) != 0 {
				t.Errorf("refusal reports %d placements, want 0: %v", len(result.Plan.Placements), result.Plan.Placements)
			}
		})
	}
}

// TestRefreshRefusesMissingProvider covers a refresh called without a request provider.
//
// A missing callback supplied no analysis at all, which is not the request an empty
// slice makes: an explicit empty set asks for annotation-free source, while no provider
// asked for nothing. Treating nil as the empty set would silently strip every
// annotation out of a file whose analysis never ran.
func TestRefreshRefusesMissingProvider(t *testing.T) {
	snap, file := discoverOne(t, refreshAnnotated)
	requireParsed(t, file)
	before := append([]byte(nil), snap.Data...)

	result, err := annotate.Refresh(snap, file, nil)
	if err != nil {
		t.Fatalf("Refresh returned an error: %v", err)
	}

	requireRefreshRefusedForReason(t, before, snap, result, "no annotation request provider was supplied")
	// Nothing ran, so no plan and no placement was resolved.
	if len(result.Plan.Placements) != 0 || len(result.Plan.Skips) != 0 {
		t.Errorf("plan = %v, want no placements and no skips: nothing was planned", result.Plan)
	}
}

// TestRefreshAcceptsEmptyRequestSetFromProvider pins the boundary the missing-provider
// refusal must not cross: a callable provider returning no requests and no error is an
// explicit request for annotation-free source, and removing the annotations the file
// already held is exactly that.
//
// The bytes do change here, so Changed is true and the removal half reports the strip:
// this is the disposition the nil-provider refusal must not produce. Reading it as the
// empty set would strip a file whose analysis never ran, and report it as a completed
// refresh.
func TestRefreshAcceptsEmptyRequestSetFromProvider(t *testing.T) {
	snap, file := discoverOne(t, refreshAnnotated)
	requireParsed(t, file)
	before := append([]byte(nil), snap.Data...)

	result, err := refresh(t, snap, file, func(syntax.File) ([]annotate.Request, error) {
		return []annotate.Request{}, nil
	})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if !result.Changed() {
		t.Errorf("Changed() = false, want true: the annotations were removed (outcome %v, insert %v, reason %q)",
			result.Outcome, result.Insert, result.Reason)
	}
	if result.Outcome != annotate.OutcomeStripped {
		t.Errorf("Outcome = %v, want OutcomeStripped: the requested empty set removed the owned units",
			result.Outcome)
	}
	if got := string(result.Data); got != refreshDemo {
		t.Errorf("refreshed bytes =\n%q\nwant the annotation-free source\n%q", got, refreshDemo)
	}
	requireNoMutation(t, before, snap)
}
