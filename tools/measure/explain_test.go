package main

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
	"github.com/hirebrianm/gobigo/internal/report"
)

// The fixtures restate the shape the report actually prints: a model note, one
// directory header per target, one section per selected file, storage rows and
// statements at exactly four spaces, and a context file whose header wrapped.
// The storage rows stand before the statements of the declaration they belong to,
// which is the order the renderer prints them in.

const (
	fileA = "/root/pkg/a.go"
	fileB = "/root/pkg/b.go"
)

// fileBLimitations is the limitations header of the context file, rendered the way
// the report renders it. Its path is short, so the header fits the report's column
// and stays on the one line it starts on.
var fileBLimitations = report.WrapUnder("", report.Escape(fileB)+": "+limitationsLabel)

// realisticExplain is one selected file with a proved declaration, an unsupported
// one, a statement nested deeper than the depth this measurement counts, and a
// context file that names the limitation its evidence carries.
var realisticExplain = `Note: Bounds are inclusive per call or execution. Active non-test files are type-checked
      together in each directory. Imports are not loaded.
Package files in /root/pkg:
  /root/pkg/a.go
  /root/pkg/b.go
` + fileA + `
  func Known, line 3: Θ(1)
    the body performs only supported constant-time operations
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
    space evidence:
        a fixed logical call frame
    statement, line 4:2: Θ(1)
      return of supported scalar values
  func Unknown, line 8: unknown
    Unknown is not a supported constant-time function
    statement, line 9:2: unknown
      statement, line 9:9: unknown
        expression, line 9:12: Θ(1)
` + fileBLimitations + `
    imports were not loaded: fmt
`

// caseProse is the line a search states beside its two cases, at the depth of a
// statement of the declaration and exactly as a historical run states it: it opens
// the way a storage row does and carries no scope. renamedRow is the same shape under
// a label no proof states, which is a measure the analysis does not state.
const (
	caseProse = "    best: Θ(1), a match at the front ends the scan after one comparison, and an empty\n" +
		"    slice performs no comparison at all\n" +
		"    worst: Θ(1 + n) (conditional), a last-position match or a miss requires a full scan\n"
	renamedRow = "    Allocated-bytes: Θ(n) (conditional) per invocation\n"
)

// TestParseExplainTellsCaseProseFromAStorageRow holds the two rows that open alike to
// the one fact that tells them apart: a storage measure states the scope its figure
// is over, and the prose a result explains itself with does not. The prose is read as
// prose, and the row of the measure's shape under a label no proof names is refused
// where it stands, in the block it interrupts.
func TestParseExplainTellsCaseProseFromAStorageRow(t *testing.T) {
	text := strings.Replace(realisticExplain, "  func Unknown, line 8: unknown\n",
		"  func Unknown, line 8: two conditional cases\n"+caseProse, 1)
	run, err := parseExplain([]byte(text), decoded())
	if err != nil {
		t.Fatalf("parseExplain: %v", err)
	}
	if len(run.decls) != 2 {
		t.Errorf("declarations = %d, want 2: %v", len(run.decls), sortedStrings(run.decls))
	}
	renamed := strings.Replace(text, "    output space: Θ(1) per invocation\n",
		"    output space: Θ(1) per invocation\n"+renamedRow, 1)
	if renamed == text {
		t.Fatal("the fixture did not state a row of the measure's shape")
	}
	if _, err := parseExplain([]byte(renamed), decoded()); err == nil {
		t.Fatal("parseExplain accepted a measure the analysis does not state")
	} else if !strings.Contains(err.Error(), "the analysis states no such measure") {
		t.Errorf("parseExplain = %v, want a mention of %q", err, "the analysis states no such measure")
	}
}

// TestParseExplainReadsMeasureShapedProseAsProse holds the two shapes that open
// the way a storage row does but are no measure's: a row deeper than the depth
// measures render at, which is the text of a nested target, and a row at the
// measures' depth that carries no scope, which states a figure over no stated
// scope. Both are read as the prose they are, while a scoped row at the depth
// measures render at under a label no proof names is still refused.
func TestParseExplainReadsMeasureShapedProseAsProse(t *testing.T) {
	// A row deeper than the measures is nested text, not a row of any block.
	deeper := strings.Replace(realisticExplain, "      return of supported scalar values\n",
		"      return of supported scalar values\n        cost: Θ(1) per invocation\n", 1)
	if deeper == realisticExplain {
		t.Fatal("the fixture did not state a row deeper than the measures")
	}
	if _, err := parseExplain([]byte(deeper), decoded()); err != nil {
		t.Errorf("parseExplain refused a nested row of the measure's shape: %v", err)
	}
	// A row at the measures' depth with no scope states a figure over no scope,
	// which is how prose states a figure too, so it is read as prose.
	unscoped := strings.Replace(realisticExplain,
		"    the body performs only supported constant-time operations\n", "    cost: Θ(1)\n", 1)
	if unscoped == realisticExplain {
		t.Fatal("the fixture did not state an unscoped row")
	}
	if _, err := parseExplain([]byte(unscoped), decoded()); err != nil {
		t.Errorf("parseExplain refused an unscoped row of the measure's shape: %v", err)
	}
	// The scoped row at the measures' depth is still the measure no proof names.
	scoped := strings.Replace(realisticExplain,
		"    the body performs only supported constant-time operations\n",
		"    cost: Θ(1) per invocation\n", 1)
	if _, err := parseExplain([]byte(scoped), decoded()); err == nil {
		t.Fatal("parseExplain accepted a measure the analysis does not state")
	} else if !strings.Contains(err.Error(), "the analysis states no such measure") {
		t.Errorf("parseExplain = %v, want a mention of %q", err, "the analysis states no such measure")
	}
	// Prose that merely opens with a storage label states no measure, so the label
	// is compared whole and never as a prefix.
	labelled := strings.Replace(realisticExplain,
		"    the body performs only supported constant-time operations\n",
		"    space evidence of the call frame is fixed\n", 1)
	if _, err := parseExplain([]byte(labelled), decoded()); err != nil {
		t.Errorf("parseExplain refused prose opening with a storage label: %v", err)
	}
}

// sortedStrings returns a run's record keys in a stable order, so a failure never
// depends on the order a map happened to be walked in.
func sortedStrings(values map[string]record) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func listed() []checkreport.File {
	return []checkreport.File{
		{Path: fileA, Selected: true, Imports: 0},
		{Path: fileB, Selected: false, Imports: 1},
	}
}

// decoded is the check report the explain fixtures are read against. It carries
// the same files and the same two evaluated declarations the fixture's section
// states, so the report and the run describe one invocation and neither side is
// hand-written where the tool itself could say it.
func decoded(files ...checkreport.File) checkreport.Report {
	if len(files) == 0 {
		files = listed()
	}
	return checkreport.New(summarize([]complexityqa.Declaration{known(), unknown()}), true, files)
}

func TestParseExplainReadsRealisticRun(t *testing.T) {
	run, err := parseExplain([]byte(realisticExplain), decoded())
	if err != nil {
		t.Fatalf("parseExplain: %v", err)
	}
	if len(run.decls) != 2 {
		t.Errorf("declarations = %d, want 2", len(run.decls))
	}
	known := run.decls[declarationKey(fileA, "func Known", 3)]
	if known.Bound != "Θ(1)" {
		t.Errorf("Known bound = %q, want Θ(1)", known.Bound)
	}
	if known.Identity != fileA+":3 func Known" {
		t.Errorf("Known identity = %q", known.Identity)
	}
	// The verdict and the whole reported time are the check report's own, not the
	// run's rendering of them.
	if known.Verdict != "within" {
		t.Errorf("Known verdict = %q, want the check report's own", known.Verdict)
	}
	if known.Time.Expression != "1" || known.Time.Certainty != "established" {
		t.Errorf("Known time = %+v, want the check report's own", known.Time)
	}
	if len(known.Space) != 2 {
		t.Errorf("Known space = %v, want two measures", known.Space)
	}
	if known.Space["additional space"] != "Θ(1)" || known.Space["output space"] != "Θ(1)" {
		t.Errorf("Known space measures = %v", known.Space)
	}
	// A blank line among the clauses states no clause of its own, and the block
	// still holds the clause it rests on.
	spaced := strings.Replace(realisticExplain, "        a fixed logical call frame\n",
		"        a fixed logical call frame\n        \n", 1)
	if spaced == realisticExplain {
		t.Fatal("the fixture did not state a blank clause line")
	}
	if _, err := parseExplain([]byte(spaced), decoded()); err != nil {
		t.Errorf("parseExplain refused a block whose blank clause line follows a real one: %v", err)
	}
	// The statement one depth deeper belongs to a nested target this measurement
	// does not count.
	if len(run.stmts) != 2 {
		t.Errorf("statements = %d, want 2: %v", len(run.stmts), sortedStrings(run.stmts))
	}
	if _, ok := run.stmts[statementKey(fileA, 9, 9)]; ok {
		t.Error("a statement at six spaces was counted")
	}
	if _, ok := run.stmts[statementKey(fileA, 4, 2)]; !ok {
		t.Error("the statement at four spaces is missing")
	}
}

// wrapDir is a directory whose display path is long enough that the renderer's own
// Wrap puts its "Package files in" header on more than one line, and spaced is a
// file whose name is long enough and carries a space, so the line under it wraps
// too. A path with no space never wraps, because the renderer never breaks a word.
const (
	wrapDir = "/root/packages/a-directory-whose-display-path-is-long-enough-to-wrap-the-header"
	quiet   = wrapDir + "/quiet.go"
	spaced  = wrapDir + "/a file whose name wraps.go"
)

// inventoryFiles is the package inventory the wrapped run describes: two packages,
// each holding one selected file and one context file with imports. The first
// selected file declares nothing and the second carries the fixture's two
// declarations, and neither context file states a statement, because a context
// file opens no section.
func inventoryFiles() []checkreport.File {
	return []checkreport.File{
		{Path: quiet, Selected: true},
		{Path: spaced, Selected: false, Imports: 1},
		{Path: fileA, Selected: true},
		{Path: fileB, Selected: false, Imports: 1},
	}
}

// wrappedInventory states that run in the layout the renderer produces. report's
// own Wrap decides where each header and each path breaks, so the fixture is the
// shape the tool has to read and not a guess at it.
func wrappedInventory() string {
	var out strings.Builder
	out.WriteString(notePrefix + " Bounds are inclusive per call or execution.\n")
	out.WriteString(report.WrapUnder("", groupPrefix+wrapDir+":") + "\n")
	out.WriteString(report.Wrap("  ", quiet) + "\n")
	out.WriteString(report.Wrap("  ", spaced) + "\n")
	out.WriteString(quiet + "\n")
	out.WriteString("  no functions or methods declared\n")
	out.WriteString(report.WrapUnder("", report.Escape(spaced)+": "+limitationsLabel) + "\n")
	out.WriteString("    imports were not loaded: fmt\n")
	out.WriteString(report.WrapUnder("", groupPrefix+"/root/pkg:") + "\n")
	out.WriteString(report.Wrap("  ", fileA) + "\n")
	out.WriteString(report.Wrap("  ", fileB) + "\n")
	out.WriteString(fileA + "\n")
	out.WriteString("  func Known, line 3: Θ(1)\n")
	out.WriteString("  func Unknown, line 8: unknown\n")
	out.WriteString(report.WrapUnder("", report.Escape(fileB)+": "+limitationsLabel) + "\n")
	out.WriteString("    imports were not loaded: fmt\n")
	return out.String()
}

// TestParseExplainReadsTheWholePackageInventory holds the run to the inventory it
// has to read when a directory and a file name are long enough to wrap, and to a
// limitations header of each package under that package's own section. The
// declarations are read from the second package, so a section stays attached to the
// file it was printed under and not to the package before it.
func TestParseExplainReadsTheWholePackageInventory(t *testing.T) {
	text := wrappedInventory()
	// Both wraps really happened, or the fixture would prove nothing about them.
	for _, want := range []string{"\n" + groupBreak + "\n", "\n  whose name wraps.go\n"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the fixture does not wrap %q:\n%s", want, text)
		}
	}
	run, err := parseExplain([]byte(text), decoded(inventoryFiles()...))
	if err != nil {
		t.Fatalf("parseExplain: %v", err)
	}
	if len(run.decls) != 2 {
		t.Errorf("declarations = %d, want 2: %v", len(run.decls), sortedStrings(run.decls))
	}
	if _, ok := run.decls[declarationKey(fileA, "func Known", 3)]; !ok {
		t.Error("the declaration of the second package is missing")
	}
	if len(run.stmts) != 0 {
		t.Errorf("statements = %d, want none: %v", len(run.stmts), sortedStrings(run.stmts))
	}
}

// TestParseExplainMatchesARawPathCarryingAControlCharacter holds a selected file
// whose raw path carries a tab to the finding and statement its section states:
// the run prints the escaped display path, and the rows must still be matched
// against the report's own raw paths, or the section matches nothing it states.
func TestParseExplainMatchesARawPathCarryingAControlCharacter(t *testing.T) {
	tabbed := "/root/pkg/a\tb.go"
	display := report.Escape(tabbed)
	if display == tabbed {
		t.Fatalf("the fixture path carries no control character: %q", display)
	}
	declaration := complexityqa.Declaration{File: tabbed, Name: "func Known", Line: 3, Bound: constantBound()}
	text := "Package files in /root/pkg:\n  " + display + "\n" + display + "\n" +
		"  func Known, line 3: Θ(1)\n" +
		"    statement, line 4:2: Θ(1)\n"
	run, err := parseExplain([]byte(text),
		checkreport.New(summarize([]complexityqa.Declaration{declaration}), true,
			[]checkreport.File{{Path: tabbed, Selected: true}}))
	if err != nil {
		t.Fatalf("parseExplain: %v", err)
	}
	if _, ok := run.decls[declarationKey(tabbed, "func Known", 3)]; !ok {
		t.Errorf("declarations = %v, want one under the raw path", sortedStrings(run.decls))
	}
	if _, ok := run.stmts[statementKey(tabbed, 4, 2)]; !ok {
		t.Errorf("statements = %v, want one under the raw path", sortedStrings(run.stmts))
	}
}

func TestParseExplainRefusesUnreadableEvidence(t *testing.T) {
	cases := []struct {
		name  string
		files []checkreport.File
		text  string
		want  string
	}{
		{
			name: "a file the check report does not list",
			// Only the section's own line is replaced, so the package list still
			// names the file the check report loaded and the section is the only
			// thing the run cannot place.
			files: listed(),
			text:  strings.Replace(realisticExplain, "\n"+fileA+"\n", "\n/root/pkg/other.go\n", 1),
			want:  "neither a listed file nor a limitations header",
		},
		{
			name: "a selected file that states no section",
			files: []checkreport.File{
				{Path: fileA, Selected: true},
				{Path: fileB, Selected: true},
			},
			text: strings.Replace(realisticExplain, fileBLimitations+"\n", "", 1),
			want: "no section for 1 selected file",
		},
		{
			name:  "a context file stated as a section",
			files: listed(),
			text:  strings.Replace(realisticExplain, fileBLimitations+"\n", fileB+"\n", 1),
			want:  "which the check report lists as context only",
		},
		{
			name:  "a repeated section",
			files: listed(),
			text:  realisticExplain + fileA + "\n",
			want:  "more than one section",
		},
		{
			name:  "a repeated declaration",
			files: listed(),
			text: strings.Replace(realisticExplain, "  func Unknown, line 8: unknown",
				"  func Known, line 3: Θ(1)\n  func Unknown, line 8: unknown", 1),
			want: "reported twice",
		},
		{
			name:  "a declaration with no line number",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3:", "func Known, line third:", 1),
			want:  "malformed",
		},
		{
			name:  "a declaration on line zero",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3:", "func Known, line 0:", 1),
			want:  "states no line number",
		},
		{
			name:  "a statement at position zero",
			files: listed(),
			text:  strings.Replace(realisticExplain, "statement, line 4:2:", "statement, line 0:0:", 1),
			want:  "states no position",
		},
		{
			name:  "an empty bound expression",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3: Θ(1)", "func Known, line 3: Θ()", 1),
			want:  "which no result renders",
		},
		{
			name:  "a declaration with no bound",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3: Θ(1)", "func Known, line 3:", 1),
			want:  "malformed",
		},
		{
			name:  "a declaration bound no result renders",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3: Θ(1)", "func Known, line 3: quick", 1),
			want:  "which no result renders",
		},
		{
			name:  "a statement with no column",
			files: listed(),
			text:  strings.Replace(realisticExplain, "statement, line 4:2:", "statement, line 4:", 1),
			want:  "malformed",
		},
		{
			name:  "a repeated statement",
			files: listed(),
			text: strings.Replace(realisticExplain, "    statement, line 4:2: Θ(1)\n",
				"    statement, line 4:2: Θ(1)\n    statement, line 4:2: Θ(1)\n", 1),
			want: "reported twice",
		},
		{
			name:  "a storage row with no declaration above it",
			files: []checkreport.File{{Path: fileA, Selected: true}},
			text:  "Package files in /root/pkg:\n  " + fileA + "\n" + fileA + "\n    additional space: Θ(1) per invocation\n",
			want:  "no declaration above it",
		},
		{
			name:  "one half of a storage pair",
			files: listed(),
			text:  strings.Replace(realisticExplain, "    output space: Θ(1) per invocation\n", "", 1),
			want:  "additional space without output space",
		},
		{
			name:  "a storage bound no measure renders",
			files: listed(),
			text:  strings.Replace(realisticExplain, "additional space: Θ(1) per invocation", "additional space: small per invocation", 1),
			want:  "which no measure renders",
		},
		{
			name:  "a storage bound with no per-invocation scope",
			files: listed(),
			text:  strings.Replace(realisticExplain, "additional space: Θ(1) per invocation", "additional space: Θ(1)", 1),
			want:  "which no measure states per invocation",
		},
		{
			name:  "a storage measure that states unknown",
			files: listed(),
			text:  strings.Replace(realisticExplain, "additional space: Θ(1) per invocation", "additional space: unknown per invocation", 1),
			want:  "no supported storage measure",
		},
		{
			name:  "a storage measure that states two cases",
			files: listed(),
			text:  strings.Replace(realisticExplain, "output space: Θ(1) per invocation", "output space: two established cases per invocation", 1),
			want:  "no supported storage measure",
		},
		{
			name:  "a solitary storage measure with no working pair",
			files: listed(),
			text: strings.Replace(realisticExplain,
				"    additional space: Θ(1) per invocation\n    output space: Θ(1) per invocation\n",
				"    total space: Θ(1) per invocation\n", 1),
			want: "with no additional or output space",
		},
		{
			name:  "two storage measures that exclude one another",
			files: listed(),
			text: strings.Replace(realisticExplain, "    space evidence:\n",
				"    total space: Θ(1) per invocation\n    cumulative allocation: Θ(1) per invocation\n    space evidence:\n", 1),
			want: "together, which no proof states",
		},
		{
			name: "evidence clauses that are only whitespace",
			// The block closed on lines of the detail's shape that state no clause,
			// so the evidence the block rests on could be replaced by blank space.
			files: listed(),
			text:  strings.Replace(realisticExplain, "        a fixed logical call frame\n", "        \n", 1),
			want:  "no clause beneath it",
		},
		{
			name: "a storage block one depth deeper than its rows render at",
			// Every measure of the block stands and the evidence detail stays where the
			// renderer puts it, so a run that matched the rows at their own depth alone
			// would read the whole block as prose and let the measures vanish.
			files: listed(),
			text: strings.NewReplacer(
				"    additional space:", "      additional space:",
				"    output space:", "      output space:",
				"    space evidence:", "      space evidence:",
			).Replace(realisticExplain),
			want: "at a depth no storage row renders",
		},
		{
			name: "a storage row among the clauses of the evidence",
			// The row stands at the depth the clauses render at, so a loop that took
			// every line there for a clause would swallow it and seal the block.
			files: listed(),
			text: strings.Replace(realisticExplain, "        a fixed logical call frame\n",
				"        a fixed logical call frame\n        output space: Θ(1) per invocation\n", 1),
			want: "at a depth no storage row renders",
		},
		{
			name: "an evidence clause shallower than the depth a clause renders at",
			// Five spaces is deeper than a storage row and shallower than a clause, so a
			// block that read any line past the row would close on text the renderer
			// never put beneath it.
			files: listed(),
			text: strings.Replace(realisticExplain, "        a fixed logical call frame\n",
				"     a fixed logical call frame\n", 1),
			want: "no clause beneath it",
		},
		{
			name: "a storage measure the analysis does not state",
			// The pair is gone and a row of the very shape a storage row has stands
			// where one of them was, under a label no proof names, so the figures of
			// both would read as no change while the evidence moved.
			files: listed(),
			text: strings.Replace(realisticExplain, "additional space: Θ(1) per invocation",
				"working memory: Θ(1) per invocation", 1),
			want: "the analysis states no such measure",
		},
		{
			name: "a result header between a declaration and its storage block",
			// A result of a target ends the storage eligibility of the declaration
			// above it however shallowly the header is indented, so the block that
			// follows it is credited to no declaration at all.
			files: listed(),
			text: strings.Replace(realisticExplain, "    additional space: Θ(1) per invocation\n",
				"  statement, line 999:1: unknown\n    additional space: Θ(1) per invocation\n", 1),
			want: "after the results of the body",
		},
		{
			name: "a storage measure the analysis does not state, outside every section",
			// The row stands before any package header, where no section can carry it,
			// so a run that read sections alone would skip it and let the measure it
			// names vanish without a word.
			files: listed(),
			text:  "    working memory: Θ(1) per invocation\n" + realisticExplain,
			want:  "outside every selected section",
		},
		{
			name: "a storage block outside every section",
			// Neither row can be credited: the measure states a figure of no
			// declaration, and the evidence row states the closure of no block.
			files: listed(),
			text:  "    additional space: Θ(1) per invocation\n    space evidence:\n" + realisticExplain,
			want:  "outside every selected section",
		},
		{
			name:  "storage rows with no evidence to close them",
			files: []checkreport.File{{Path: fileA, Selected: true}},
			text: "Package files in /root/pkg:\n  " + fileA + "\n" + fileA + "\n" +
				"  func Known, line 3: Θ(1)\n" +
				"    additional space: Θ(1) per invocation\n" +
				"    output space: Θ(1) per invocation\n",
			want: `no "space evidence"`,
		},
		{
			name: "storage rows after the results of the body",
			// The renderer states the block before the results of the body, so rows
			// that follow them are a block the run moved out of place.
			files: listed(),
			text: strings.Replace(realisticExplain, "    statement, line 9:2: unknown\n",
				"    statement, line 9:2: unknown\n"+
					"    additional space: Θ(1) per invocation\n"+
					"    output space: Θ(1) per invocation\n", 1),
			want: "after the results of the body",
		},
		{
			name:  "a storage evidence header with no colon",
			files: listed(),
			text:  strings.Replace(realisticExplain, "    space evidence:\n", "    space evidence\n", 1),
			want:  "malformed",
		},
		{
			name:  "evidence with no storage row beside it",
			files: listed(),
			text: strings.Replace(realisticExplain,
				"    additional space: Θ(1) per invocation\n    output space: Θ(1) per invocation\n", "", 1),
			want: "beside no storage row",
		},
		{
			name:  "a storage row after the evidence that closes the block",
			files: listed(),
			text: strings.Replace(realisticExplain, "        a fixed logical call frame\n",
				"        a fixed logical call frame\n    total space: Θ(1) per invocation\n", 1),
			want: "closed the storage block",
		},
		{
			name:  "the working pair stated the other way round",
			files: listed(),
			text: strings.Replace(realisticExplain,
				"    additional space: Θ(1) per invocation\n    output space: Θ(1) per invocation\n",
				"    output space: Θ(1) per invocation\n    additional space: Θ(1) per invocation\n", 1),
			want: "out of the order",
		},
		{
			name:  "a statement inside the storage block",
			files: listed(),
			text: strings.Replace(realisticExplain, "    output space: Θ(1) per invocation\n",
				"    output space: Θ(1) per invocation\n    statement, line 4:9: Θ(1)\n", 1),
			want: "left open",
		},
		{
			name:  "a statement stating the cases of a search",
			files: listed(),
			text: strings.Replace(realisticExplain, "statement, line 9:2: unknown",
				"statement, line 9:2: two established cases", 1),
			want: "which no result renders",
		},
		{
			name:  "a declaration bound whose relation does not close",
			files: listed(),
			text:  strings.Replace(realisticExplain, "func Known, line 3: Θ(1)", "func Known, line 3: Θ(1))", 1),
			want:  "which no result renders",
		},
		{
			name:  "a declaration bound marked conditional twice",
			files: listed(),
			text: strings.Replace(realisticExplain, "func Known, line 3: Θ(1)",
				"func Known, line 3: Θ(1) (conditional) (conditional)", 1),
			want: "which no result renders",
		},
		{
			name:  "a measured row outside every selected section",
			files: listed(),
			text:  realisticExplain + "    statement, line 1:1: Θ(1)\n",
			want:  "sits outside every selected section",
		},
		{
			name: "a limitations header for a file the check report does not list",
			// The package list still agrees with the report, and the file the file it
			// belongs to is silent instead, so the header is the only thing that
			// cannot be placed.
			files: listed(),
			text:  strings.Replace(realisticExplain, fileBLimitations, "/root/pkg/other.go: "+limitationsLabel, 1),
			want:  "neither a listed file nor a limitations header",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := parseExplain([]byte(testCase.text), decoded(testCase.files...))
			if err == nil {
				t.Fatalf("parseExplain accepted input it should refuse, want a mention of %q", testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("parseExplain = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

// TestParseExplainRefusesAPackageInventoryTheReportDoesNotCarry holds the run's
// package inventory to the file list the check report states. Every case here
// leaves every selected section intact and every bound in agreement, so a run
// that read only the sections would accept all of them.
func TestParseExplainRefusesAPackageInventoryTheReportDoesNotCarry(t *testing.T) {
	cases := []struct {
		name  string
		files []checkreport.File
		text  string
		want  string
	}{
		{
			name: "a context file dropped from the package list",
			// The context file contributes no section and no result, so dropping it
			// from the list is invisible to a run that reads sections alone.
			files: listed(),
			text:  strings.Replace(realisticExplain, "  "+fileB+"\n", "", 1),
			want:  "ends before the 2 file(s)",
		},
		{
			name:  "a package stated under the wrong directory",
			files: listed(),
			text:  strings.Replace(realisticExplain, "Package files in /root/pkg:", "Package files in /root/other:", 1),
			want:  "which is not the directory",
		},
		{
			name:  "a file stated under the wrong member of its package",
			files: listed(),
			text:  strings.Replace(realisticExplain, "  "+fileB+"\n", "  /root/pkg/c.go\n", 1),
			want:  "at position 2 of",
		},
		{
			name:  "a path stated twice in one package",
			files: listed(),
			text:  strings.Replace(realisticExplain, "  "+fileB+"\n", "  "+fileB+"\n  "+fileB+"\n", 1),
			want:  "beyond the files the check report lists there",
		},
		{
			name:  "a member no package carries",
			files: listed(),
			text:  strings.Replace(realisticExplain, "  "+fileB+"\n", "  "+fileB+"\n  /root/pkg/c.go\n", 1),
			want:  "beyond the files the check report lists there",
		},
		{
			name:  "a package the check report lists no file for",
			files: listed(),
			text:  realisticExplain + "Package files in /root/other:\n  /root/other/c.go\n",
			want:  "a package beyond the 2 file(s)",
		},
		{
			name:  "a directory header flattened onto the line it wrapped from",
			files: inventoryFiles(),
			text: strings.Replace(wrappedInventory(),
				report.WrapUnder("", groupPrefix+wrapDir+":")+"\n", groupPrefix+wrapDir+":\n", 1),
			want: "which is not the directory",
		},
		{
			name:  "a wrapped file path flattened onto one line",
			files: inventoryFiles(),
			text: strings.Replace(wrappedInventory(),
				report.Wrap("  ", spaced)+"\n", "  "+spaced+"\n", 1),
			want: "ends before the 2 file(s)",
		},
		{
			name: "a file no package states",
			// The two files live in different directories, so dropping the second
			// package leaves the report stating a file the run never listed.
			files: []checkreport.File{
				{Path: fileA, Selected: true},
				{Path: "/root/other/b.go", Selected: false, Imports: 1},
			},
			text: "Package files in /root/pkg:\n  " + fileA + "\n" + fileA + `
  func Known, line 3: Θ(1)
  func Unknown, line 8: unknown
`,
			want: "the check report does not state in any package",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := parseExplain([]byte(testCase.text), decoded(testCase.files...))
			if err == nil {
				t.Fatalf("parseExplain accepted input it should refuse, want a mention of %q", testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("parseExplain = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

// TestParseExplainRefusesAHeaderOutsideItsPackage holds a section and a
// limitations header to the package that loaded their file. A header the report
// lists and that agrees in every other respect is still refused when it sits under
// another directory, before any package header, or twice.
func TestParseExplainRefusesAHeaderOutsideItsPackage(t *testing.T) {
	spacedHeader := report.WrapUnder("", report.Escape(spaced)+": "+limitationsLabel) + "\n" +
		"    imports were not loaded: fmt\n"
	fileBHeader := report.WrapUnder("", report.Escape(fileB)+": "+limitationsLabel) + "\n" +
		"    imports were not loaded: fmt\n"
	firstGroup := report.WrapUnder("", groupPrefix+wrapDir+":") + "\n"
	cases := []struct {
		name  string
		files []checkreport.File
		text  string
		want  string
	}{
		{
			name:  "a section under a package that does not load it",
			files: inventoryFiles(),
			// The file is one the report lists and the run opens its section for,
			// but the package then active loaded no such file.
			text: strings.Replace(wrappedInventory(),
				"\n"+quiet+"\n  no functions or methods declared\n",
				"\n"+quiet+"\n  no functions or methods declared\n"+fileA+"\n", 1),
			want: "does not load",
		},
		{
			name:  "a section before any package header",
			files: listed(),
			text: strings.Replace(realisticExplain,
				"Package files in /root/pkg:\n  "+fileA+"\n  "+fileB+"\n", "", 1),
			want: "before it states any package",
		},
		{
			name:  "a limitations header before any package header",
			files: inventoryFiles(),
			text:  strings.Replace(wrappedInventory(), firstGroup, spacedHeader+firstGroup, 1),
			want:  "before it states any package",
		},
		{
			name:  "a limitations header under a package that does not load it",
			files: inventoryFiles(),
			// The header states a file of the second package while the first is
			// active, so no context file of that package renders it.
			text: strings.Replace(wrappedInventory(),
				"\n"+quiet+"\n  no functions or methods declared\n",
				"\n"+quiet+"\n  no functions or methods declared\n"+fileBHeader, 1),
			want: "neither a listed file nor a limitations header",
		},
		{
			name:  "a limitations header stated twice",
			files: inventoryFiles(),
			text:  strings.Replace(wrappedInventory(), spacedHeader, spacedHeader+spacedHeader, 1),
			want:  "more than once",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := parseExplain([]byte(testCase.text), decoded(testCase.files...))
			if err == nil {
				t.Fatalf("parseExplain accepted input it should refuse, want a mention of %q", testCase.want)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("parseExplain = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

// TestValidBound holds the bound grammar to its shape and nothing else: one
// relation over one expression, carrying at most the one conditional marking. The
// word for a bound no evidence reached and the two case headings a search names
// are not bounds, so no relation carries them and a target states them instead.
func TestValidBound(t *testing.T) {
	cases := []struct {
		name  string
		bound string
		ok    bool
	}{
		{"established", "Θ(1)", true},
		{"conditional", "Θ(1 + n) (conditional)", true},
		{"upper bound", "O(n)", true},
		{"nested relation", "Θ(1 + Θ(n))", true},
		{"nested and conditional", "O(Θ(n)) (conditional)", true},
		{"unknown", "unknown", false},
		{"two cases", "two established cases", false},
		{"no relation", "(1)", false},
		{"bare expression", "1", false},
		{"unbalanced close", "Θ(1))", false},
		{"unbalanced open", "Θ((1)", false},
		{"text after the relation", "Θ(1) log n", false},
		{"dangling conditional", "Θ(1) (conditional", false},
		{"conditional twice", "Θ(1) (conditional) (conditional)", false},
		{"unspaced conditional", "Θ(1)(conditional)", false},
		{"empty expression", "Θ()", false},
		{"blank expression", "Θ(   )", false},
		{"empty", "", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := validBound(testCase.bound); got != testCase.ok {
				t.Errorf("validBound(%q) = %v, want %v", testCase.bound, got, testCase.ok)
			}
		})
	}
}

func TestDeclarationHeaderKeepsTheFuncPrefix(t *testing.T) {
	// The check report names a method with its receiver and the "func " the report
	// prints, so the explain header must be read whole or the two never meet.
	found := declarationHeader.FindStringSubmatch("  func (*runner) packageSection, line 113: unknown")
	if found == nil {
		t.Fatal("the declaration header did not match a method")
	}
	if want := "func (*runner) packageSection"; found[1] != want {
		t.Errorf("label = %q, want %q", found[1], want)
	}
}

func TestDirectionOfNamesEveryMovement(t *testing.T) {
	cases := []struct {
		name   string
		before string
		after  string
		want   string
	}{
		{"unchanged", "Θ(1)", "Θ(1)", ""},
		{"unknown to established", "unknown", "Θ(1)", "unknown to established"},
		{"unknown to conditional", "unknown", "Θ(1) (conditional)", "unknown to conditional"},
		{"established to unknown", "Θ(1)", "unknown", "established to unknown"},
		{"conditional to unknown", "Θ(1) (conditional)", "unknown", "conditional to unknown"},
		{"established to conditional", "Θ(1)", "Θ(1) (conditional)", "established to conditional"},
		{"conditional to established", "Θ(1) (conditional)", "Θ(1)", "conditional to established"},
		{"changed expression", "Θ(1)", "Θ(1 + n)", "bound changed"},
		{"case heading appears", "unknown", "two established cases", "unknown to no single bound"},
		{"case heading leaves", "two established cases", "Θ(1)", "no single bound to established"},
		{"case heading to conditional", "two conditional cases", "Θ(1) (conditional)", "no single bound to conditional"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := directionOf(testCase.before, testCase.after); got != testCase.want {
				t.Errorf("directionOf(%q, %q) = %q, want %q", testCase.before, testCase.after, got, testCase.want)
			}
		})
	}
}

// side builds one side of a comparison from the two populations a group measures.
func side(decls, stmts map[string]record) evidence {
	return evidence{parsed: explainRun{decls: decls, stmts: stmts}}
}

func records(keys ...string) map[string]record {
	found := map[string]record{}
	for _, key := range keys {
		found[key] = record{Identity: key, Bound: "Θ(1)"}
	}
	return found
}

func TestMovementsRefuseDifferentKeySets(t *testing.T) {
	cases := []struct {
		name            string
		base, candidate evidence
		want            string
	}{
		{
			name:      "a declaration one revision does not measure",
			base:      side(records("a"), nil),
			candidate: side(records("a", "b"), nil),
			want:      "describe 1 and 2 records",
		},
		{
			name:      "an equal set with one declaration measured by one revision only",
			base:      side(records("a", "b"), nil),
			candidate: side(records("a", "c"), nil),
			want:      "measured by one revision only",
		},
		{
			name:      "a statement one revision does not measure",
			base:      side(records("a"), records("4:2")),
			candidate: side(records("a"), records("9:2")),
			want:      "measured by one revision only",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, _, err := movements(testCase.base, testCase.candidate); err == nil {
				t.Fatalf("movements accepted two revisions that measured different records, "+
					"want a mention of %q", testCase.want)
			} else if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("movements = %v, want a mention of %q", err, testCase.want)
			}
		})
	}
}

// TestMovementsCountBothDirectionsOfOneSwap holds a comparison to two swaps that
// leave every total unchanged: the proof moves to the record that lost it, in the
// declarations and in the statements at once.
func TestMovementsCountBothDirectionsOfOneSwap(t *testing.T) {
	base := side(
		map[string]record{
			"d": {Identity: "d", Bound: "unknown"},
			"e": {Identity: "e", Bound: "Θ(1)"},
		},
		map[string]record{
			"4:2": {Identity: "4:2", Bound: "unknown"},
			"9:2": {Identity: "9:2", Bound: "Θ(1)"},
		},
	)
	swapped := side(
		map[string]record{
			"d": {Identity: "d", Bound: "Θ(1)"},
			"e": {Identity: "e", Bound: "unknown"},
		},
		map[string]record{
			"4:2": {Identity: "4:2", Bound: "Θ(1)"},
			"9:2": {Identity: "9:2", Bound: "unknown"},
		},
	)
	counts, totals, err := movements(base, swapped)
	if err != nil {
		t.Fatalf("movements: %v", err)
	}
	// A report that read totals would call this no change at all, so each direction
	// is counted beside the other and nothing else moves.
	if len(counts) != 4 {
		t.Errorf("movements = %+v, want the two directions of each population and nothing else", counts)
	}
	for _, key := range []movementKey{
		{"declaration bound", "unknown to established"},
		{"declaration bound", "established to unknown"},
		{"statement bound", "unknown to established"},
		{"statement bound", "established to unknown"},
	} {
		if counts[key] != 1 {
			t.Errorf("movements[%+v] = %d, want 1", key, counts[key])
		}
	}
	for domain, want := range map[string]gross{
		"declaration bound": {gained: 1, lost: 1},
		"statement bound":   {gained: 1, lost: 1},
		"storage row":       {},
	} {
		if totals[domain] != want {
			t.Errorf("gross %s = %+v, want %+v", domain, totals[domain], want)
		}
	}
}

// TestMovementsCountAVerdictApartFromItsBound holds a budget verdict to its own
// domain: a verdict compares a bound against a budget, so either one can move
// while the other stands still.
func TestMovementsCountAVerdictApartFromItsBound(t *testing.T) {
	was := map[string]record{"d": {Identity: "d", Bound: "Θ(1)", Verdict: "within"}}
	cases := []struct {
		name string
		now  map[string]record
		want map[movementKey]int
	}{
		{
			name: "a bound that moved under a verdict that stands still",
			now:  map[string]record{"d": {Identity: "d", Bound: "Θ(1 + n)", Verdict: "within"}},
			want: map[movementKey]int{{Domain: "declaration bound", Movement: "bound changed"}: 1},
		},
		{
			name: "a verdict that moved under a bound that stands still",
			now:  map[string]record{"d": {Identity: "d", Bound: "Θ(1)", Verdict: "over"}},
			want: map[movementKey]int{{Domain: "declaration verdict", Movement: "within to over"}: 1},
		},
		{
			name: "a verdict only one revision states",
			now:  map[string]record{"d": {Identity: "d", Bound: "Θ(1)"}},
			want: map[movementKey]int{},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			counts, _, err := movements(side(was, nil), side(testCase.now, nil))
			if err != nil {
				t.Fatalf("movements: %v", err)
			}
			if !maps.Equal(counts, testCase.want) {
				t.Errorf("movements = %+v, want %+v", counts, testCase.want)
			}
		})
	}
}

// TestMovementsCountARestatedTimeUnderAStillBound holds a declaration's whole
// reported time to comparison. The rendered bound is what a reader sees, and it
// stands still here while the payload behind it is restated.
func TestMovementsCountARestatedTimeUnderAStillBound(t *testing.T) {
	time := checkreport.Time{
		Kind: "Θ", Growth: "constant", Expression: "1", Certainty: "established",
		Dimensions: []checkreport.Dimension{}, Assumptions: []string{}, Evidence: []string{"a fixed frame"},
	}
	restated := time
	restated.Assumptions = []string{"the caller keeps its slice"}
	cases := []struct {
		name string
		was  record
		now  record
		want string
	}{
		{
			name: "an unchanged time",
			was:  record{Bound: "Θ(1)", Time: time},
			now:  record{Bound: "Θ(1)", Time: time},
		},
		{
			name: "restated assumptions under the same bound",
			was:  record{Bound: "Θ(1)", Time: time},
			now:  record{Bound: "Θ(1)", Time: restated},
			want: "reported time changed",
		},
		{
			name: "a bound that moved states no time movement",
			was:  record{Bound: "Θ(1)", Time: time},
			now:  record{Bound: "Θ(1 + n)", Time: restated},
		},
		{
			name: "an unsupported time states nothing",
			was:  record{Bound: "unknown"},
			now:  record{Bound: "unknown", Time: time},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			counts, _, err := movements(side(map[string]record{"d": testCase.was}, nil),
				side(map[string]record{"d": testCase.now}, nil))
			if err != nil {
				t.Fatalf("movements: %v", err)
			}
			changed := counts[movementKey{"declaration reported time", "reported time changed"}]
			if testCase.want == "" {
				if changed != 0 {
					t.Errorf("movements = %+v, want no time movement", counts)
				}
				return
			}
			if changed != 1 || len(counts) != 1 {
				t.Errorf("movements = %+v, want one %q and nothing else", counts, testCase.want)
			}
		})
	}
}

// storageBlock states the working pair every storage block opens with. The parser
// reads the pair as one unit and refuses either half alone, so a run states both
// rows or neither, and a fixture holds one row states a block no run can produce.
func storageBlock(bound string) map[string]string {
	return map[string]string{additionalLabel: bound, outputLabel: bound}
}

// withOptional adds the one measure a block may hold apart from the working pair.
func withOptional(pair map[string]string, measure, bound string) map[string]string {
	found := maps.Clone(pair)
	found[measure] = bound
	return found
}

// TestMovementsKeepsAbsentStorageRowsVisible holds a storage measure the two
// revisions do not both carry to its own row, and refuses to net a lost row
// against a gained one.
func TestMovementsKeepsAbsentStorageRowsVisible(t *testing.T) {
	one := func(space map[string]string) map[string]record {
		return map[string]record{"d": {Identity: "d", Space: space}}
	}
	cases := []struct {
		name      string
		before    map[string]string
		after     map[string]string
		want      map[movementKey]int
		wantGross gross
	}{
		{
			name:   "a block the candidate stopped stating",
			before: storageBlock("Θ(1)"),
			after:  nil,
			want: map[movementKey]int{
				{Domain: "storage additional space", Movement: "lost"}: 1,
				{Domain: "storage output space", Movement: "lost"}:     1,
			},
			wantGross: gross{lost: 2},
		},
		{
			name:   "a block only the candidate states",
			before: nil,
			after:  storageBlock("Θ(1)"),
			want: map[movementKey]int{
				{Domain: "storage additional space", Movement: "gained"}: 1,
				{Domain: "storage output space", Movement: "gained"}:     1,
			},
			wantGross: gross{gained: 2},
		},
		{
			name:   "the optional measure the candidate dropped",
			before: withOptional(storageBlock("Θ(1)"), "total space", "Θ(1)"),
			after:  storageBlock("Θ(1)"),
			want: map[movementKey]int{
				{Domain: "storage total space", Movement: "lost"}: 1,
			},
			wantGross: gross{lost: 1},
		},
		{
			name:   "the optional measure moves to another measure",
			before: withOptional(storageBlock("Θ(1)"), "total space", "Θ(1)"),
			after:  withOptional(storageBlock("Θ(1)"), "cumulative allocation", "Θ(1 + n)"),
			want: map[movementKey]int{
				{Domain: "storage total space", Movement: "lost"}:             1,
				{Domain: "storage cumulative allocation", Movement: "gained"}: 1,
			},
			wantGross: gross{gained: 1, lost: 1},
		},
		{
			name:      "a block neither revision carries",
			before:    nil,
			after:     nil,
			want:      map[movementKey]int{},
			wantGross: gross{},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			counts, totals, err := movements(side(one(testCase.before), nil), side(one(testCase.after), nil))
			if err != nil {
				t.Fatalf("movements: %v", err)
			}
			if !maps.Equal(counts, testCase.want) {
				t.Errorf("movements = %+v, want %+v", counts, testCase.want)
			}
			if totals["storage row"] != testCase.wantGross {
				t.Errorf("storage gross = %+v, want %+v", totals["storage row"], testCase.wantGross)
			}
		})
	}
}

func TestSupportMovementNamesGrossMovementsOnly(t *testing.T) {
	cases := []struct {
		name         string
		before       string
		after        string
		gained, lost bool
	}{
		{"a proof appears", "unknown", "Θ(1)", true, false},
		{"a proof is restated conditionally", "Θ(1)", "Θ(1 + n) (conditional)", false, false},
		{"a conditional proof is lost", "Θ(1) (conditional)", "unknown", false, true},
		{"an established bound changes expression", "Θ(1)", "Θ(1 + n)", false, false},
		{"a case heading arrives", "unknown", "two established cases", false, false},
		{"a case heading leaves", "two established cases", "Θ(1)", true, false},
		{"nothing moves", "Θ(1)", "Θ(1)", false, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			gained, lost := supportMovement(testCase.before, testCase.after)
			if gained != testCase.gained || lost != testCase.lost {
				t.Errorf("supportMovement(%q, %q) = %t, %t, want %t, %t",
					testCase.before, testCase.after, gained, lost, testCase.gained, testCase.lost)
			}
		})
	}
}
