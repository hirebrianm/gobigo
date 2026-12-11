package annotate_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// requireSkipped fails the test unless the snapshot was reported ineligible,
// every byte was preserved, and the reason explains why.
func requireSkipped(t *testing.T, p pass) {
	t.Helper()
	if p.ownership.Eligible {
		t.Errorf("Eligible = true, want false (reason %q)", p.ownership.Reason)
	}
	if p.ownership.Reason == "" {
		t.Error("Reason is empty for an ineligible snapshot")
	}
	requireUnchanged(t, p, annotate.OutcomeSkipped)
}

// TestMalformedRegionsMakeTheWholeFileIneligible covers every way a block
// annotation's structure can be invalid, plus delimiter lines that own nothing.
//
// Each fixture preserves every byte, including the malformed region itself: a
// malformed file is never stripped partially, so a valid unit elsewhere in the
// same file is not removed either.
func TestMalformedRegionsMakeTheWholeFileIneligible(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "a block that runs to the end of the file",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n",
		},
		{
			name: "a block invalidated by a line that is not its own",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "an end marker with no block to close",
			src: "package demo\n" +
				"\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "an end:sep marker with no block to close",
			src: "package demo\n" +
				"\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a nested block marker",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: G\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n" +
				"\n" +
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
			name: "executable source inside a block",
			src: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\t// gobigo:begin\n" +
				"\t// gobigo| Function: F\n" +
				"\tx := 1\n" +
				"\t// gobigo:end\n" +
				"\t_ = x\n" +
				"}\n",
		},
		{
			name: "a blank line inside a block",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a field line with no owning block",
			src: "package demo\n" +
				"\n" +
				"// gobigo| Function: F\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a continuation line with no owning block",
			src: "package demo\n" +
				"\n" +
				"// gobigo+ prose that belongs to no field\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a continuation line with no preceding field",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo+ prose with no field above it\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a block field out of canonical order",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a block field repeated",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a block field whose value carries no scope qualifier",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Iterations: n\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a block field whose label is outside the vocabulary",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Cost: Θ(1)\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a block field written without the field syntax",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function F\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a delimiter carrying trailing text",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end extra\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "an end:sep marker whose declared separator is missing",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end:sep\n",
		},
		{
			name: "an end:sep marker whose declared separator is not empty",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end:sep\n" +
				"// gobigo| Reason: this line is not empty\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "an end:sep marker whose declared separator holds only whitespace",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end:sep\n" +
				"   \n" +
				"func F() {}\n",
		},
		{
			name: "valid annotations beside a malformed region",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"}\n" +
				"\n" +
				"// gobigo:end\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, tt.src)
			requireComplete(t, p)

			findings := findingsOf(p.ownership.Findings, annotate.ClassMalformed)
			if len(findings) == 0 {
				t.Fatalf("no malformed finding for %q", tt.src)
			}
			for i, f := range findings {
				if f.Message == "" {
					t.Errorf("malformed finding %d carries no explanation", i)
				}
				if !f.Position.Valid() {
					t.Errorf("malformed finding %d carries no physical position", i)
				}
			}

			// The whole file is refused, the malformed region included: no byte is
			// removed and no valid unit elsewhere is stripped.
			requireSkipped(t, p)
			requireSameTokens(t, p)
		})
	}
}

// TestMalformedRegionPreservesItsOwnBytes verifies that the bytes of a malformed
// region survive stripping verbatim, rather than being dropped along with the
// valid units around them.
func TestMalformedRegionPreservesItsOwnBytes(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: F\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo:end\n" +
		"\n" +
		"// a developer note inside a broken block\n" +
		"// gobigo| Reason: still inside it\n" +
		"\n" +
		"func F() {\n" +
		"\t// gobigo Time: Θ(1)\n" +
		"\tx := 1\n" +
		"\t_ = x\n" +
		"}\n"

	p := runPass(t, src)
	requireComplete(t, p)
	requireSkipped(t, p)

	// Every line of the source, including both the valid units and the
	// malformed region, is still present in the result.
	for _, line := range physicalLines(src) {
		if !strings.Contains(string(p.result.Data), line) {
			t.Errorf("line %q is missing from the result", line)
		}
	}
}

// TestMalformedRegionDoesNotAffectOtherSnapshots verifies that refusing one file
// leaves the others in the same batch untouched by the refusal.
func TestMalformedRegionDoesNotAffectOtherSnapshots(t *testing.T) {
	clean := "package clean\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: F\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo:end\n" +
		"\n" +
		"func F() {}\n"
	broken := "package broken\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: F\n" +
		"\n" +
		"func F() {}\n"

	snapshots := []source.Snapshot{
		snapshot("/gobigo-fixture/clean.go", clean),
		snapshot("/gobigo-fixture/broken.go", broken),
	}
	files := syntax.Discover(snapshots)
	ownerships := annotate.Discover(snapshots, files)
	results := annotate.Strip(snapshots, files)

	if !ownerships[0].Eligible {
		t.Errorf("clean snapshot is ineligible: %s", ownerships[0].Reason)
	}
	if results[0].Outcome != annotate.OutcomeStripped {
		t.Errorf("clean outcome = %v, want OutcomeStripped", results[0].Outcome)
	}
	// The block declares no separator, so the blank line beneath it survives.
	if want := "package clean\n\n\nfunc F() {}\n"; string(results[0].Data) != want {
		t.Errorf("clean bytes = %q, want %q", results[0].Data, want)
	}

	if ownerships[1].Eligible {
		t.Errorf("broken snapshot is eligible: %s", ownerships[1].Reason)
	}
	if results[1].Outcome != annotate.OutcomeSkipped {
		t.Errorf("broken outcome = %v, want OutcomeSkipped", results[1].Outcome)
	}
	if string(results[1].Data) != broken {
		t.Errorf("broken bytes changed:\n got %q\nwant %q", results[1].Data, broken)
	}
}
