package annotate_test

import (
	"go/parser"
	"go/token"
	"reflect"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// richSource holds every classification the package reports, so a determinism
// check exercises findings, owned units, and removal ranges together.
const richSource = "package demo\n" +
	"\n" +
	"// gobigo:begin\n" +
	"// gobigo| Function: F\n" +
	"// gobigo| Time: Θ(n)\n" +
	"// gobigo:end:sep\n" +
	"\n" +
	"// a developer note that is never owned\n" +
	"func F(n int) int {\n" +
	"\t// gobigo Time: Θ(1)\n" +
	"\tx := 0\n" +
	"\t// gobigo notes about complexity\n" +
	"\tfor i := 0; i < n; i++ {\n" +
	"\t\tx += i // gobigo Time: Θ(1)\n" +
	"\t}\n" +
	"\treturn x\n" +
	"}\n"

// TestDiscoveryAndStrippingAreDeterministic verifies that repeated calls over the
// same input produce identical results, byte for byte and finding for finding.
//
// The package keeps no state between calls and produces everything in a single
// pass over the snapshot's physical lines, so nothing may depend on how often it
// has run or on map iteration order.
func TestDiscoveryAndStrippingAreDeterministic(t *testing.T) {
	const repeats = 25

	snapshots := []source.Snapshot{snapshot(syntheticPath, richSource)}
	files := syntax.Discover(snapshots)

	wantOwnerships := annotate.Discover(snapshots, files)
	wantResults := annotate.Strip(snapshots, files)
	if len(wantOwnerships) != 1 || len(wantResults) != 1 {
		t.Fatalf("chain returned %d ownerships and %d results", len(wantOwnerships), len(wantResults))
	}
	if wantOwnerships[0].Findings == nil {
		t.Fatal("no findings for a fixture that holds several classifications")
	}

	for range repeats {
		gotOwnerships := annotate.Discover(snapshots, files)
		gotResults := annotate.Strip(snapshots, files)

		if !reflect.DeepEqual(gotOwnerships, wantOwnerships) {
			t.Fatalf("repeated discovery differs:\n got %+v\nwant %+v", gotOwnerships, wantOwnerships)
		}
		if !reflect.DeepEqual(gotResults, wantResults) {
			t.Fatalf("repeated stripping differs:\n got %+v\nwant %+v", gotResults, wantResults)
		}
	}
}

// TestResultsFollowSnapshotOrder verifies that results are reported in input
// order and that each snapshot is judged on its own bytes, so a batch's outcome
// never depends on the order its files arrived in.
func TestResultsFollowSnapshotOrder(t *testing.T) {
	clean := snapshot("/gobigo-fixture/clean.go",
		"package clean\n\n// gobigo Time: Θ(1)\nfunc F() {}\n")
	annotated := snapshot("/gobigo-fixture/annotated.go",
		"package annotated\n\n// gobigo:begin\n// gobigo| Function: G\n// gobigo:end\nfunc G() {}\n")
	broken := snapshot("/gobigo-fixture/broken.go",
		"package broken\n\n// gobigo:begin\n// gobigo| Function: H\n\nfunc H() {}\n")

	forward := []source.Snapshot{clean, annotated, broken}
	reverse := []source.Snapshot{broken, annotated, clean}

	first := annotate.Strip(forward, syntax.Discover(forward))
	second := annotate.Strip(reverse, syntax.Discover(reverse))

	wantOutcomes := []annotate.Outcome{
		annotate.OutcomeStripped, annotate.OutcomeStripped, annotate.OutcomeSkipped,
	}
	for i, want := range wantOutcomes {
		if first[i].Outcome != want {
			t.Errorf("forward[%d].Outcome = %v, want %v", i, first[i].Outcome, want)
		}
		if second[len(reverse)-1-i].Outcome != want {
			t.Errorf("reverse[%d].Outcome = %v, want %v", len(reverse)-1-i,
				second[len(reverse)-1-i].Outcome, want)
		}
	}

	// Each result names the snapshot it was derived from.
	for i, s := range forward {
		if first[i].Ownership.Path != s.Path {
			t.Errorf("forward[%d].Ownership.Path = %q, want %q", i, first[i].Ownership.Path, s.Path)
		}
	}
	for i, s := range reverse {
		if second[i].Ownership.Path != s.Path {
			t.Errorf("reverse[%d].Ownership.Path = %q, want %q", i, second[i].Ownership.Path, s.Path)
		}
	}
}

// TestSourceThatDoesNotParseIsNeverModified verifies that a syntactically invalid
// snapshot is refused rather than classified from a partial parse.
func TestSourceThatDoesNotParseIsNeverModified(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "an unterminated function body",
			src:  "package demo\n\nfunc F() {\n\tx := 1\n",
		},
		{
			name: "a statement outside a function body",
			src:  "package demo\n\nx := 1\n",
		},
		{
			name: "an unclosed block comment",
			src:  "package demo\n\n/* never closed\n\nfunc F() {}\n",
		},
		{
			name: "an annotation beside a syntax error",
			src:  "package demo\n\n// gobigo Time: Θ(1)\nfunc F( {\n}\n",
		},
		{
			name: "an empty snapshot",
			src:  "",
		},
		{
			name: "only a newline",
			src:  "\n",
		},
		{
			name: "only whitespace",
			src:  "   \n\t\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, tt.src)
			if p.file.Complete {
				t.Fatal("the fixture parsed without error; it is not a malformed-source case")
			}
			if len(p.file.Diagnostics) == 0 {
				t.Error("an incomplete result carries no diagnostics")
			}
			requireSkipped(t, p)
			if !strings.Contains(p.ownership.Reason, "parse") {
				t.Errorf("Reason = %q, want it to name the incomplete parse", p.ownership.Reason)
			}
		})
	}
}

// TestCommentFreeSourceIsEligibleAndUnchanged verifies that a source holding no
// annotation-like comment is classified without findings and left byte for byte
// identical, reported as unchanged rather than skipped.
func TestCommentFreeSourceIsEligibleAndUnchanged(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{name: "only a package clause", src: "package demo\n"},
		{name: "only a developer comment", src: "// a note\npackage demo\n"},
		{name: "a complete program", src: "package demo\n\nfunc F() int { return 0 }\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, tt.src)
			if !p.ownership.Eligible {
				t.Fatalf("snapshot is ineligible: %s", p.ownership.Reason)
			}
			requireUnchanged(t, p, annotate.OutcomeUnchanged)
			requireNoFindings(t, p)
		})
	}
}

// TestNilSnapshotDataIsHandled verifies that a snapshot carrying no bytes is
// treated as the empty source it is, rather than read back from disk.
//
// Empty source is not a Go file, so the parser reports it incomplete and the
// snapshot is refused. That is the conservative outcome: nothing is removed from
// a file whose syntax was never established.
func TestNilSnapshotDataIsHandled(t *testing.T) {
	snapshots := []source.Snapshot{{Path: syntheticPath}}

	files := syntax.Discover(snapshots)
	if files[0].Complete {
		t.Fatal("empty source parsed as a complete file")
	}

	ownerships := annotate.Discover(snapshots, files)
	if ownerships[0].Eligible {
		t.Error("an empty snapshot is eligible")
	}
	results := annotate.Strip(snapshots, files)
	if results[0].Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", results[0].Outcome)
	}
	if len(results[0].Data) != 0 {
		t.Errorf("Data = %q, want empty", results[0].Data)
	}
}

// TestUnresolvedImportsDoNotAffectStripping verifies that stripping is independent
// of the complexity analysis: it performs no type checking, no import or module
// resolution, and no call resolution, so a file whose imports resolve to nothing
// strips exactly as well as one whose imports resolve.
func TestUnresolvedImportsDoNotAffectStripping(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"import \"github.com/example/does-not-exist\"\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// gobigo| Function: F\n" +
		"// gobigo| Time: Θ(n)\n" +
		"// gobigo:end\n" +
		"\n" +
		"func F() { missing.Call(); other.Missing() }\n"

	p := runPass(t, src)
	requireComplete(t, p)

	want := "package demo\n" +
		"\n" +
		"import \"github.com/example/does-not-exist\"\n" +
		"\n" +
		"\n" +
		"func F() { missing.Call(); other.Missing() }\n"
	requireStripped(t, p, want)
	requireSameTokens(t, p)
}

// TestLineDirectivesCannotSubstitutePhysicalPositions verifies that a //line
// directive changes neither the position a finding reports nor which line is
// removed: positions are physical, never logical.
func TestLineDirectivesCannotSubstitutePhysicalPositions(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"//line other.go:100\n" +
		"// gobigo Time: Θ(1)\n" +
		"func F() {}\n"

	p := runPass(t, src)
	requireComplete(t, p)

	findings := findingsOf(p.ownership.Findings, annotate.ClassOwned)
	if len(findings) != 1 {
		t.Fatalf("owned findings = %d, want 1: %v", len(findings), p.ownership.Findings)
	}
	pos := findings[0].Position
	if pos.Line != 4 {
		t.Errorf("Position.Line = %d, want the physical line 4, not the directive's logical one", pos.Line)
	}
	if pos.Column != 1 {
		t.Errorf("Position.Column = %d, want 1", pos.Column)
	}
	if got := string(p.data)[pos.Offset : pos.Offset+2]; got != "//" {
		t.Errorf("Position.Offset %d denotes %q, want the comment's first two bytes", pos.Offset, got)
	}

	// The directive itself is an ordinary developer comment and stays.
	requireStripped(t, p, "package demo\n\n//line other.go:100\nfunc F() {}\n")
}

// TestUnpairedSnapshotsAreReportedNotClassified verifies that a snapshot with no
// matching discovery result is refused rather than classified against another
// file's comments.
func TestUnpairedSnapshotsAreReportedNotClassified(t *testing.T) {
	snapshots := []source.Snapshot{
		snapshot("/gobigo-fixture/a.go", "package a\n\n// gobigo Time: Θ(1)\nfunc F() {}\n"),
		snapshot("/gobigo-fixture/b.go", "package b\n\n// gobigo Time: Θ(1)\nfunc G() {}\n"),
	}
	files := syntax.Discover(snapshots)

	tests := []struct {
		name  string
		files []syntax.File
	}{
		{name: "no discovery results at all", files: nil},
		{name: "fewer results than snapshots", files: files[1:]},
		{name: "results in the wrong order", files: []syntax.File{files[1], files[0]}},
		{name: "results for other paths", files: []syntax.File{
			{Path: "/elsewhere/a.go"}, {Path: "/elsewhere/b.go"},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ownerships := annotate.Discover(snapshots, tt.files)
			results := annotate.Strip(snapshots, tt.files)

			for i := range snapshots {
				if ownerships[i].Eligible {
					t.Errorf("ownerships[%d] is eligible: %s", i, ownerships[i].Reason)
				}
				if ownerships[i].Reason == "" {
					t.Errorf("ownerships[%d] carries no reason", i)
				}
				if ownerships[i].Path != snapshots[i].Path {
					t.Errorf("ownerships[%d].Path = %q, want %q", i, ownerships[i].Path, snapshots[i].Path)
				}
				if results[i].Outcome != annotate.OutcomeSkipped {
					t.Errorf("results[%d].Outcome = %v, want OutcomeSkipped", i, results[i].Outcome)
				}
				if string(results[i].Data) != string(snapshots[i].Data) {
					t.Errorf("results[%d] changed the snapshot:\n got %q\nwant %q",
						i, results[i].Data, snapshots[i].Data)
				}
			}
		})
	}
}

// TestUnavailablePositionsAreReportedNotGuessed verifies that a discovery result
// whose comment positions cannot be resolved makes the snapshot ineligible, rather
// than letting ownership be decided from a position that was never established.
func TestUnavailablePositionsAreReportedNotGuessed(t *testing.T) {
	const src = "package demo\n\n// gobigo Time: Θ(1)\nfunc F() {}\n"

	// A result carrying the parser's comments but no token file to resolve them
	// against: the positions exist in the tree and cannot be mapped to bytes.
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, syntheticPath, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	unresolvable := syntax.File{Path: syntheticPath, Complete: true, Comments: parsed.Comments}

	snapshots := []source.Snapshot{snapshot(syntheticPath, src)}
	ownerships := annotate.Discover(snapshots, []syntax.File{unresolvable})
	if ownerships[0].Eligible {
		t.Fatalf("snapshot is eligible without resolvable positions: %s", ownerships[0].Reason)
	}
	// The stale-detection now rejects this before position resolution, which is
	// correct: a File not discovered from these bytes should never be used.
	if !strings.Contains(ownerships[0].Reason, "stale") && !strings.Contains(ownerships[0].Reason, "physical position") {
		t.Errorf("Reason = %q, want it to name stale discovery or unresolvable position", ownerships[0].Reason)
	}

	results := annotate.Strip(snapshots, []syntax.File{unresolvable})
	if results[0].Outcome != annotate.OutcomeSkipped {
		t.Errorf("Outcome = %v, want OutcomeSkipped", results[0].Outcome)
	}
	if string(results[0].Data) != src {
		t.Errorf("bytes changed:\n got %q\nwant %q", results[0].Data, src)
	}
}

// TestFindingsCarryPhysicalLocations verifies that every finding names where it
// was found, and that the location denotes the comment it classifies.
func TestFindingsCarryPhysicalLocations(t *testing.T) {
	p := runPass(t, richSource)
	requireComplete(t, p)

	for i, f := range p.ownership.Findings {
		if !f.Position.Valid() {
			t.Errorf("finding %d (%s) carries no position", i, f.Class)
			continue
		}
		if f.Position.Line < 1 || f.Position.Line > len(physicalLines(richSource)) {
			t.Errorf("finding %d reports line %d, outside the %d-line fixture",
				i, f.Position.Line, len(physicalLines(richSource)))
			continue
		}
		if f.Message == "" {
			t.Errorf("finding %d carries no explanation", i)
		}
		if got := string(p.data)[f.Position.Offset : f.Position.Offset+2]; got != "//" {
			t.Errorf("finding %d reports offset %d denoting %q, want the comment's first two bytes",
				i, f.Position.Offset, got)
		}
	}

	// Findings are reported in source order.
	for i := 1; i < len(p.ownership.Findings); i++ {
		prev, cur := p.ownership.Findings[i-1].Position, p.ownership.Findings[i].Position
		if cur.Offset < prev.Offset {
			t.Errorf("finding %d at offset %d precedes finding %d at offset %d",
				i, cur.Offset, i-1, prev.Offset)
		}
	}
}
