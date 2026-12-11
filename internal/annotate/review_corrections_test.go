package annotate_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file holds the regression tests for the M1.3A architectural review
// corrections. Each test names the finding it guards and reproduces the review's
// scenario with an independent expected result, so a correction that regresses
// fails here rather than passing because the implementation agreed with itself.

// requireFindingsOrderedAndUnique fails the test unless the findings are in
// physical source order and no two share a position, which is what "each
// annotation-like line receives exactly one classification" means in practice: a
// line classified twice — the defect the two-pass block validation removed —
// would report the same offset twice.
func requireFindingsOrderedAndUnique(t *testing.T, fs []annotate.Finding) {
	t.Helper()
	seen := make(map[int]bool, len(fs))
	for i, f := range fs {
		if !f.Position.Valid() {
			t.Errorf("finding %d (%s) carries no physical position", i, f.Class)
			continue
		}
		if seen[f.Position.Offset] {
			t.Errorf("finding %d repeats position offset %d, so a line is classified twice",
				i, f.Position.Offset)
		}
		seen[f.Position.Offset] = true
		if i > 0 && f.Position.Offset < fs[i-1].Position.Offset {
			t.Errorf("finding %d at offset %d precedes finding %d at offset %d, breaking source order",
				i, f.Position.Offset, i-1, fs[i-1].Position.Offset)
		}
	}
}

// TestStaleDiscoveryResultsAreRejected is the regression test for review finding
// 1, reproduced exactly as the review described it.
//
// The first snapshot holds a genuine owned annotation. The second holds the same
// path and the same number of bytes, and places the very same marker line at the
// very same offset — but inside a multi-line raw string literal, where it is a
// string value and not a comment. A pipeline that paired results by index and
// path alone would read the second snapshot's bytes at the first result's comment
// offset, find a line that looks exactly like an owned annotation, and strip it,
// corrupting the raw string.
//
// The digest binding refuses the stale result instead, so every byte of the
// second snapshot — the raw string included — is preserved.
func TestStaleDiscoveryResultsAreRejected(t *testing.T) {
	const path = "/gobigo-fixture/demo.go"
	const genuine = "package demo\n" +
		"\n" +
		"var x = \"opn\"\n" +
		"// gobigo Time: Θ(1)\n" +
		"func F(){ _ = x }\n"
	const rawString = "package demo\n" +
		"\n" +
		"var s = `open\n" +
		"// gobigo Time: Θ(1)\n" +
		"close`\n" +
		"\n" +
		"var _ = s\n"

	// The reproduction's preconditions: same path, same byte length, marker at
	// the same offset. If these drift the test no longer reproduces the review.
	if len(genuine) != len(rawString) {
		t.Fatalf("fixtures must hold equal bytes: %d vs %d", len(genuine), len(rawString))
	}
	if strings.Index(genuine, "// gobigo") != strings.Index(rawString, "// gobigo") {
		t.Fatal("fixtures must place the marker at the same offset")
	}

	genuineSnap := source.Snapshot{Path: path, Data: []byte(genuine)}
	rawSnap := source.Snapshot{Path: path, Data: []byte(rawString)}
	file := syntax.Discover([]source.Snapshot{genuineSnap})[0]

	if !file.MatchesSnapshot(genuineSnap) {
		t.Fatal("the result does not match the snapshot it was discovered from")
	}
	if file.MatchesSnapshot(rawSnap) {
		t.Fatal("the result matches a same-path, same-length snapshot holding different content")
	}

	// Discover refuses to classify the raw-string snapshot against the other
	// file's comments, and says why.
	ownerships := annotate.Discover([]source.Snapshot{rawSnap}, []syntax.File{file})
	if ownerships[0].Eligible {
		t.Error("Eligible = true, want false for a stale discovery result")
	}
	if !strings.Contains(ownerships[0].Reason, "stale") {
		t.Errorf("Reason = %q, want it to name the stale discovery", ownerships[0].Reason)
	}

	// Strip refuses the removal plan: the raw-string snapshot comes back byte for
	// byte, so the raw string contents are not stripped.
	results := annotate.Strip([]source.Snapshot{rawSnap}, []syntax.File{file})
	r := results[0]
	if r.Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", r.Outcome)
	}
	if string(r.Data) != rawString {
		t.Errorf("bytes changed:\n got %q\nwant %q", r.Data, rawString)
	}
	if len(r.Removals) != 0 {
		t.Errorf("Removals = %v, want none", r.Removals)
	}

	// The contrast that makes the refusal meaningful: discovered correctly, the
	// raw-string snapshot holds no annotation at all, because its marker line is a
	// string value and the parser retained no comment there.
	ownRaw := annotate.Discover([]source.Snapshot{rawSnap}, syntax.Discover([]source.Snapshot{rawSnap}))
	if len(ownRaw[0].Findings) != 0 {
		t.Errorf("the raw-string snapshot discovered correctly should hold no findings, got %v",
			ownRaw[0].Findings)
	}
}

// TestUndiscoveredResultsAreRejected verifies that a discovery result this package
// did not produce — one carrying no digest — is refused against any snapshot,
// rather than being interpreted against bytes it never saw.
func TestUndiscoveredResultsAreRejected(t *testing.T) {
	const src = "package demo\n\n// gobigo Time: Θ(1)\nfunc F() {}\n"
	snap := source.Snapshot{Path: syntheticPath, Data: []byte(src)}

	// A File assembled by hand carries the zero digest, which belongs to no
	// snapshot, so it never matches.
	unavailable := syntax.File{Path: syntheticPath, Complete: true}
	if unavailable.MatchesSnapshot(snap) {
		t.Fatal("an undiscovered File matches a snapshot")
	}

	ownerships := annotate.Discover([]source.Snapshot{snap}, []syntax.File{unavailable})
	if ownerships[0].Eligible {
		t.Error("Eligible = true, want false for an undiscovered result")
	}
	if !strings.Contains(ownerships[0].Reason, "stale") {
		t.Errorf("Reason = %q, want it to name the stale discovery", ownerships[0].Reason)
	}

	results := annotate.Strip([]source.Snapshot{snap}, []syntax.File{unavailable})
	if results[0].Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", results[0].Outcome)
	}
	if string(results[0].Data) != src {
		t.Errorf("bytes changed:\n got %q\nwant %q", results[0].Data, src)
	}
}

// TestCanonicalFieldOrdering is the regression test for review finding 3.
//
// Section 5.5 permits several Subexpression groups inside one block, and Function
// and Method are alternative labels for a block's single symbol. The ordering
// check must allow the first, keep the duplicate restriction for every other
// field, and refuse both symbol labels on one annotation.
func TestCanonicalFieldOrdering(t *testing.T) {
	t.Run("consecutive subexpression groups are owned", func(t *testing.T) {
		const src = "package demo\n" +
			"\n" +
			"// gobigo:begin\n" +
			"// gobigo| Function: F\n" +
			"// gobigo| Time: Θ(n)\n" +
			"// gobigo| Subexpression: values[i]\n" +
			"// gobigo+ the first group runs in constant time\n" +
			"// gobigo| Subexpression: cache[j]\n" +
			"// gobigo+ the second group also runs in constant time\n" +
			"// gobigo:end\n" +
			"\n" +
			"func F() {}\n"
		const want = "package demo\n\n\nfunc F() {}\n"

		p := runPass(t, src)
		requireComplete(t, p)
		requireStripped(t, p, want)
		requireSameTokens(t, p)
		requireValidRemovals(t, p)
		requireOwnedOnly(t, p, []annotate.Form{
			annotate.FormBegin,
			annotate.FormField, annotate.FormField, annotate.FormField,
			annotate.FormContinuation,
			annotate.FormField, annotate.FormContinuation,
			annotate.FormEnd,
		})
	})

	t.Run("a repeated nonrepeatable field is malformed", func(t *testing.T) {
		const src = "package demo\n" +
			"\n" +
			"// gobigo:begin\n" +
			"// gobigo| Time: Θ(1)\n" +
			"// gobigo| Time: Θ(n)\n" +
			"// gobigo:end\n" +
			"\n" +
			"func F() {}\n"

		p := runPass(t, src)
		requireComplete(t, p)
		requireSkipped(t, p)
	})

	t.Run("both symbol labels in one block are malformed", func(t *testing.T) {
		const src = "package demo\n" +
			"\n" +
			"// gobigo:begin\n" +
			"// gobigo| Function: F\n" +
			"// gobigo| Method: G\n" +
			"// gobigo:end\n" +
			"\n" +
			"func F() {}\n" +
			"func G() {}\n"

		p := runPass(t, src)
		requireComplete(t, p)
		requireSkipped(t, p)
	})

	t.Run("a repeated subexpression after a higher-ranked field is malformed", func(t *testing.T) {
		const src = "package demo\n" +
			"\n" +
			"// gobigo:begin\n" +
			"// gobigo| Subexpression: a\n" +
			"// gobigo| Bound: b\n" +
			"// gobigo| Subexpression: c\n" +
			"// gobigo:end\n" +
			"\n" +
			"func F() {}\n"

		p := runPass(t, src)
		requireComplete(t, p)
		requireSkipped(t, p)
	})
}

// TestMalformedRegionClassification is the regression test for review finding 4.
//
// closeBlock used to emit owned findings before a block was proven valid, so an
// unclosed block reported its begin marker both owned and malformed and returned
// findings out of source order. The two-pass validate-then-classify design must
// never report an owned finding inside a malformed region, must classify each
// line exactly once, and must keep source order.
func TestMalformedRegionClassification(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "an unclosed block",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n",
		},
		{
			name: "a nested block",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: G\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n" +
				"func G() {}\n",
		},
		{
			name: "a foreign comment inside a block",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// a developer note edited into the block\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "an invalid field inside a block",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Cost: Θ(1)\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a missing separator",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end:sep\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, tt.src)
			requireComplete(t, p)

			// A malformed region never carries a falsely owned finding.
			if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
				t.Errorf("malformed region carries %d owned findings, want 0: %v",
					got, findingsOf(p.ownership.Findings, annotate.ClassOwned))
			}
			// Each line is classified exactly once, and the findings keep source
			// order.
			requireFindingsOrderedAndUnique(t, p.ownership.Findings)
			// The whole file is refused and every byte, the malformed region
			// included, is preserved.
			requireSkipped(t, p)
			requireSameTokens(t, p)
		})
	}
}

// TestGrammarPayloadAndAdjacency is the regression test for review finding 5.
//
// It covers the conservative payload contract (whitespace-only and trailing
// whitespace payloads state no form and stay preserved near-misses), the rule
// that a recognized standalone field or continuation marker outside a valid block
// is malformed even when its payload is invalid, and the rule that two adjacent
// complete blocks are separate owned units because adjacency is not nesting.
func TestGrammarPayloadAndAdjacency(t *testing.T) {
	t.Run("a trailing-whitespace payload is a preserved near-miss", func(t *testing.T) {
		p := runPass(t, "package demo\n\n// gobigo Time: Θ(1) \nfunc F() {}\n")
		requireComplete(t, p)
		if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 1 {
			t.Errorf("near-miss findings = %d, want 1: %v", got, p.ownership.Findings)
		}
		if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
			t.Errorf("owned findings = %d, want 0", got)
		}
		requireUnchanged(t, p, annotate.OutcomeUnchanged)
	})

	t.Run("a whitespace-only payload is a preserved near-miss", func(t *testing.T) {
		p := runPass(t, "package demo\n\n// gobigo   \nfunc F() {}\n")
		requireComplete(t, p)
		if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 1 {
			t.Errorf("near-miss findings = %d, want 1: %v", got, p.ownership.Findings)
		}
		if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
			t.Errorf("owned findings = %d, want 0", got)
		}
		requireUnchanged(t, p, annotate.OutcomeUnchanged)
	})

	t.Run("an orphan field marker with an invalid payload is malformed", func(t *testing.T) {
		p := runPass(t, "package demo\n\n// gobigo| Cost: Θ(1)\n\nfunc F() {}\n")
		requireComplete(t, p)
		if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 1 {
			t.Errorf("malformed findings = %d, want 1: %v", got, p.ownership.Findings)
		}
		requireSkipped(t, p)
	})

	t.Run("an orphan continuation marker is malformed", func(t *testing.T) {
		p := runPass(t, "package demo\n\n// gobigo+ prose that belongs to no field\n\nfunc F() {}\n")
		requireComplete(t, p)
		if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 1 {
			t.Errorf("malformed findings = %d, want 1: %v", got, p.ownership.Findings)
		}
		requireSkipped(t, p)
	})

	t.Run("adjacent complete blocks are separate owned units", func(t *testing.T) {
		const src = "package demo\n" +
			"\n" +
			"// gobigo:begin\n" +
			"// gobigo| Function: F\n" +
			"// gobigo:end\n" +
			"// gobigo:begin\n" +
			"// gobigo| Function: G\n" +
			"// gobigo:end\n" +
			"\n" +
			"func F() {}\n" +
			"func G() {}\n"
		const want = "package demo\n\n\nfunc F() {}\nfunc G() {}\n"

		p := runPass(t, src)
		requireComplete(t, p)
		requireStripped(t, p, want)
		requireSameTokens(t, p)
		requireValidRemovals(t, p)
		requireOwnedOnly(t, p, []annotate.Form{
			annotate.FormBegin, annotate.FormField, annotate.FormEnd,
			annotate.FormBegin, annotate.FormField, annotate.FormEnd,
		})
	})
}
