package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

func decodeCheckJSON(t *testing.T, stdout string) checkreport.Report {
	t.Helper()
	if !strings.HasSuffix(stdout, "\n") {
		t.Errorf("JSON stdout does not end in a newline: %q", stdout)
	}
	body := strings.TrimSuffix(stdout, "\n")
	if strings.Contains(body, "\n") {
		t.Fatalf("JSON stdout carries more than one line:\n%s", stdout)
	}
	var doc checkreport.Report
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("decode JSON report: %v\nstdout: %s", err, stdout)
	}
	return doc
}

// filesByPath indexes a report's file list so an assertion does not depend on the
// order the loader happened to visit the files in.
func filesByPath(doc checkreport.Report) map[string]checkreport.File {
	out := make(map[string]checkreport.File, len(doc.Files))
	for _, file := range doc.Files {
		out[file.Path] = file
	}
	return out
}

func TestCheckJSONPass(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "demo.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if doc.Schema != checkreport.Schema || doc.Mode != "file" || doc.Budget != "constant" ||
		doc.Outcome != "pass" {
		t.Errorf("schema/mode/budget/outcome = %q/%q/%q/%q",
			doc.Schema, doc.Mode, doc.Budget, doc.Outcome)
	}
	if len(doc.Files) != 1 {
		t.Fatalf("files = %+v, want one entry", doc.Files)
	}
	if file := doc.Files[0]; file.Path != "demo.go" || !file.Selected || file.TypeGap || file.Imports != 0 {
		t.Errorf("file entry = %+v", file)
	}
	if doc.Counts.Evaluated != 3 || doc.Counts.Within != 3 || doc.Counts.Established != 3 {
		t.Errorf("counts = %+v", doc.Counts)
	}
	if len(doc.Findings) != 3 {
		t.Fatalf("findings = %+v, want three", doc.Findings)
	}
	for _, finding := range doc.Findings {
		if finding.Verdict != "within" {
			t.Errorf("finding %q verdict = %q, want within", finding.Name, finding.Verdict)
		}
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckJSONConstantViolation(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": sumLinear})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "demo.go")
	if code != checkNeedsImprovement {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkNeedsImprovement, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if doc.Outcome != "needs_improvement" {
		t.Errorf("outcome = %q, want needs_improvement", doc.Outcome)
	}
	if doc.Counts.Over != 1 || doc.Counts.Within != 0 {
		t.Errorf("counts = %+v", doc.Counts)
	}
	if len(doc.Findings) != 1 {
		t.Fatalf("findings = %+v, want one", doc.Findings)
	}
	if finding := doc.Findings[0]; finding.Verdict != "over" || finding.Time.Growth != "linear" {
		t.Errorf("finding = %+v", finding)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckJSONNoPolicy(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "demo.go")
	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if doc.Budget != "none" || doc.Outcome != "inconclusive" {
		t.Errorf("budget/outcome = %q/%q", doc.Budget, doc.Outcome)
	}
	if doc.Counts.Within != 0 || doc.Counts.Inconclusive != 3 {
		t.Errorf("counts = %+v", doc.Counts)
	}
	for _, finding := range doc.Findings {
		if finding.Verdict != "inconclusive" {
			t.Errorf("finding %q verdict = %q, want inconclusive without a budget", finding.Name, finding.Verdict)
		}
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckJSONPackageContext(t *testing.T) {
	root := workspace(t, map[string]string{
		"pkg/a.go": "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
		"pkg/b.go": "package demo\n\n// Helper calls Answer.\nfunc Helper() int {\n\treturn Answer()\n}\n",
	})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "--package", "--max-time="+budgetToken, "pkg/a.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if doc.Mode != "package" {
		t.Errorf("mode = %q, want package", doc.Mode)
	}
	files := filesByPath(doc)
	if len(doc.Files) != 2 {
		t.Fatalf("files = %+v, want two entries", doc.Files)
	}
	if !files["pkg/a.go"].Selected {
		t.Errorf("target file is not selected: %+v", files["pkg/a.go"])
	}
	if files["pkg/b.go"].Selected {
		t.Errorf("context file is marked selected: %+v", files["pkg/b.go"])
	}
	if len(doc.Findings) != 1 || doc.Findings[0].File != "pkg/a.go" {
		t.Errorf("findings = %+v, want only the target's declaration", doc.Findings)
	}
	requireTreeUnchanged(t, root, before)
}

// The caller forwards twice: Count reaches the helper, and Twice is a plain wrapper
// one hop further out.
const forwardedCountCaller = `package demo

func Count(n []int) int { return sum(n) }
func Twice(n []int) int { return Count(n) }
`

// twoPassHelper is the helper Count resolves: a zeroed accumulator, then two
// guarded passes in sequence over its only slice parameter. The %s marks where
// the second case narrows that parameter.
const twoPassHelper = `package demo

func sum(xs []int) int {
	var total int
	for _, v := range xs {
		if v >= 0 { total += v }
	}
	%sfor _, v := range xs {
		if v >= 0 { total += v }
	}
	return total
}
`

// TestCheckJSONPackageComposition covers what package mode reports for a caller that
// forwards twice. Count earns the helper's two-traversal bound directly, and Twice, a
// plain wrapper one hop further out, composes that same bound through the caller's own
// size; the helper is context, never assessed. Narrowing the parameter between the
// passes hands the second walk an empty slice, so nothing is decided and both stay
// unknown.
func TestCheckJSONPackageComposition(t *testing.T) {
	for _, tc := range []struct {
		name, between string
		proven        bool
		code          int
		outcome       string
		counts        checkreport.Counts
	}{
		{name: "two guarded passes", proven: true, code: checkNeedsImprovement,
			outcome: "needs_improvement",
			counts:  checkreport.Counts{Evaluated: 2, Over: 2, Established: 2}},
		{name: "a reslice between the passes", between: "xs = xs[:0]\n\t", code: checkInconclusive,
			outcome: "inconclusive", counts: checkreport.Counts{Evaluated: 2, Inconclusive: 2, Unknown: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := fmt.Sprintf(twoPassHelper, tc.between)
			root := workspace(t, map[string]string{"caller.go": forwardedCountCaller, "helper.go": source})
			before := snapshotTree(t, root)
			stdout, stderr, code := execute(t, "check", "--json", "--package", "--max-time="+budgetToken, "caller.go")
			requireTreeUnchanged(t, root, before)
			if code != tc.code || stderr != "" {
				t.Fatalf("exit code = %d, want %d (stderr %q)", code, tc.code, stderr)
			}
			doc := decodeCheckJSON(t, stdout)
			if doc.Schema != "gobigo.check/v1" || doc.Mode != "package" || doc.Budget != "constant" ||
				doc.Outcome != tc.outcome || doc.TypeGaps != 0 || doc.Counts != tc.counts {
				t.Errorf("schema/mode/budget/outcome/type_gaps/counts = %q/%q/%q/%q/%d/%+v, want %q/%+v",
					doc.Schema, doc.Mode, doc.Budget, doc.Outcome, doc.TypeGaps, doc.Counts, tc.outcome, tc.counts)
			}
			// Both keys must be present: a missing one reads as the zero entry.
			files := filesByPath(doc)
			caller, inCaller := files["caller.go"]
			helper, inHelper := files["helper.go"]
			if len(doc.Files) != 2 || !inCaller || !inHelper || !caller.Selected || helper.Selected ||
				caller.TypeGap || helper.TypeGap {
				t.Fatalf("files = %+v, want the selected caller and its unselected context file", doc.Files)
			}
			// Only the caller's declarations are assessed, nothing from its context.
			if len(doc.Findings) != 2 || len(doc.Skipped) != 0 || len(doc.Partial) != 0 {
				t.Fatalf("findings = %+v, skipped = %+v, partial = %+v",
					doc.Findings, doc.Skipped, doc.Partial)
			}
			byName := map[string]checkreport.Finding{}
			for _, finding := range doc.Findings {
				byName[finding.Name] = finding
				if finding.File != "caller.go" {
					t.Errorf("finding %q comes from %q, want the selected file only", finding.Name, finding.File)
				}
			}
			requireUnknown := func(name string) {
				t.Helper()
				finding := byName[name]
				if finding.Verdict != "inconclusive" || finding.Time.Kind != "unknown" ||
					finding.Time.Growth != "unknown" || finding.Time.Certainty != "unknown" ||
					len(finding.Time.Dimensions) != 0 || len(finding.Time.Assumptions) != 0 ||
					len(finding.Time.Evidence) != 0 {
					t.Errorf("%s = %+v, want a declaration with no bound at all", name, finding)
				}
			}
			if !tc.proven {
				requireUnknown("func Twice")
				requireUnknown("func Count")
				return
			}
			// Twice composes the forward one hop further out, so it states the same
			// bound in the caller's own size and names the wrapper it reads, not the
			// helper's traversals.
			twice := byName["func Twice"]
			if twice.Verdict != "over" || twice.Time.Growth != "linear" || twice.Time.Expression != "1 + m" ||
				twice.Time.Certainty != "established" || len(twice.Time.Dimensions) != 1 ||
				twice.Time.Dimensions[0] !=
					(checkreport.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"}) {
				t.Errorf("Twice = %+v, want the composed established linear bound over the budget", twice)
			}
			if evidence := strings.Join(twice.Time.Evidence, " "); strings.Contains(evidence, "two full traversals") {
				t.Errorf("Twice re-states the helper's traversals: %v", twice.Time.Evidence)
			}
			// Count's bound is stated in the caller's own parameter under a symbol it
			// reserves for itself, and its evidence names the helper's two traversals.
			count := byName["func Count"]
			if count.Verdict != "over" || count.Time.Growth != "linear" || count.Time.Expression != "1 + m" ||
				count.Time.Certainty != "established" {
				t.Errorf("Count = %+v, want an established linear bound over the budget", count)
			}
			if len(count.Time.Dimensions) != 1 || count.Time.Dimensions[0] !=
				(checkreport.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"}) {
				t.Errorf("Count dimensions = %+v, want the caller's own n stated in m", count.Time.Dimensions)
			}
			if evidence := strings.Join(count.Time.Evidence, " "); !strings.Contains(evidence, "two full traversals") ||
				!strings.Contains(evidence, "preserves its length") {
				t.Errorf("the evidence does not name both traversals: %v", count.Time.Evidence)
			}
		})
	}
}

func TestCheckJSONConditionalAndUnknown(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": undecidedFile})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "demo.go")
	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if doc.Outcome != "inconclusive" {
		t.Errorf("outcome = %q, want inconclusive", doc.Outcome)
	}
	if doc.Counts.Established != 1 || doc.Counts.Conditional != 1 || doc.Counts.Unknown != 1 {
		t.Errorf("counts = %+v", doc.Counts)
	}
	var conditional, unknown int
	for _, finding := range doc.Findings {
		switch finding.Time.Certainty {
		case "conditional":
			conditional++
		case "unknown":
			unknown++
		}
	}
	if conditional != 1 || unknown != 1 {
		t.Errorf("conditional=%d unknown=%d, want one of each: %+v", conditional, unknown, doc.Findings)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckJSONSkippedAndPartial(t *testing.T) {
	root := workspace(t, map[string]string{"skip.go": exemptSibling, "part.go": exemptConstant})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "skip.go", "part.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if len(doc.Skipped) != 1 {
		t.Fatalf("skipped = %+v, want one entry", doc.Skipped)
	}
	if entry := doc.Skipped[0]; entry.Name != "func (*counter) Add" || entry.Reason == "" ||
		entry.DirectiveLine == 0 {
		t.Errorf("skipped entry = %+v", entry)
	}
	if len(doc.Partial) != 1 {
		t.Fatalf("partial = %+v, want one entry", doc.Partial)
	}
	entry := doc.Partial[0]
	if !strings.Contains(entry.Name, "Audit") || len(entry.Excluded) != 1 || len(entry.Assessed) != 1 {
		t.Errorf("partial entry = %+v", entry)
	}
	if doc.Statements.Total != 1 || doc.Statements.Excluded != 1 || doc.Statements.Within != 1 {
		t.Errorf("statements = %+v", doc.Statements)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckJSONFileMetadata(t *testing.T) {
	root := workspace(t, map[string]string{
		"imports.go": "package demo\n\nimport \"strings\"\n\n// Trim tidies a name.\nfunc Trim(s string) string {\n\treturn strings.TrimSpace(s)\n}\n",
		"gap.go":     "package sample\n\nvar X int = \"cannot\"\n\n// Independent returns a constant.\nfunc Independent() int {\n\treturn 1\n}\n",
	})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "imports.go", "gap.go")
	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	files := filesByPath(doc)
	if files["imports.go"].Imports != 1 {
		t.Errorf("imports.go imports = %d, want 1", files["imports.go"].Imports)
	}
	if !files["gap.go"].TypeGap {
		t.Errorf("gap.go type_gap = false, want true")
	}
	if doc.TypeGaps != 1 {
		t.Errorf("type_gaps = %d, want 1", doc.TypeGaps)
	}
	requireTreeUnchanged(t, root, before)
}

// The //line directive above the assignment makes the compiler read that line as
// line 1 of another file, so a diagnostic that names line 4 names the line a
// reader can open. The fixture is otherwise a true mismatch: a string constant
// cannot initialize an int.
const mismatchSource = `package demo

//line elsewhere.go:1
var X int = "private"

// Build returns a constant.
func Build() int {
	return 1
}
`

// TestCheckJSONTypeGapStatesTheDiagnostic covers the one fact a JSON run cannot
// otherwise act on: what the checker found in the file that kept the run from
// passing. The diagnostic is the analyzer's own statement with its physical
// position, so neither the checker's prose nor the file's source reaches the
// report.
func TestCheckJSONTypeGapStatesTheDiagnostic(t *testing.T) {
	root := workspace(t, map[string]string{"gap.go": mismatchSource})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "gap.go")
	if code != checkInconclusive {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if file := filesByPath(doc)["gap.go"]; !file.TypeGap || file.Imports != 0 {
		t.Errorf("gap.go entry = %+v, want a type gap and no imports", file)
	}
	if doc.TypeGaps != 1 {
		t.Errorf("type_gaps = %d, want 1", doc.TypeGaps)
	}
	// One attribution for the file the gap is in: the summary, the first
	// diagnostic it reported, and the physical line the assignment sits on. The
	// directive makes the logical line 1, so that line is not the one named.
	want := "gobigo: check: gap.go: GoBigO's limited check reported 1 type error, so the run cannot pass: " +
		"line 4, column 13: type error reported for this operation; its cost is not classified\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if strings.Contains(stderr, "elsewhere") || strings.Contains(stderr, "line 1,") {
		t.Errorf("the diagnostic names the logical line the directive invented:\n%s", stderr)
	}
	// Nothing here is explained by an import the analysis never loaded, so no
	// caveat is stated, and no line of the source is reproduced: the private
	// literal belongs to the file, not to the report.
	if strings.Contains(stderr, importCaveat) {
		t.Errorf("an import caveat is stated for a file with no imports:\n%s", stderr)
	}
	if strings.Contains(stdout+stderr, "private") {
		t.Errorf("the source of the file leaked into the report:\n%s%s", stdout, stderr)
	}
	requireTreeUnchanged(t, root, before)
}

// Both of these compile. The first imports encoding/hex and keys its map by a
// call into that import, which this analysis never loads, so the checker cannot
// see the key and reports a problem in the file's own code. The second states
// the same map with a literal key and is clean.
const (
	hexKeySource = `package demo

import "encoding/hex"

// Dump keys a map by a dump of nothing.
func Dump() map[string]string {
	doc := "v"
	return map[string]string{hex.Dump(nil): doc}
}
`
	literalKeySource = `package demo

// Plain keys a map by a literal.
func Plain() map[string]string {
	doc := "v"
	return map[string]string{"key": doc}
}
`
)

// TestCheckJSONTypeGapPackageMode covers both orders of a package mode gap: the
// gap in the selected file, and the gap in a context file the selection never
// named. The caveat states the file declared imports; it is not proof that an
// import caused the gap. The clean file beside the gap gains no diagnostic of
// its own, and the run is attributed to the file that carries the gap either way.
func TestCheckJSONTypeGapPackageMode(t *testing.T) {
	for _, target := range []string{"dump.go", "plain.go"} {
		t.Run(target, func(t *testing.T) {
			root := workspace(t, map[string]string{
				"dump.go":  hexKeySource,
				"plain.go": literalKeySource,
			})
			before := snapshotTree(t, root)

			stdout, stderr, code := execute(t, "check", "--json", "--package", "--max-time="+budgetToken, target)
			if code != checkInconclusive {
				t.Fatalf("exit code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
			}
			doc := decodeCheckJSON(t, stdout)
			if doc.Mode != "package" {
				t.Errorf("mode = %q, want package", doc.Mode)
			}
			if len(doc.Files) != 2 {
				t.Fatalf("files = %+v, want the target and its context file", doc.Files)
			}
			files := filesByPath(doc)
			gap, ok := files["dump.go"]
			if !ok {
				t.Fatalf("the file with the gap is missing: %+v", doc.Files)
			}
			if gap.Selected != (target == "dump.go") || !gap.TypeGap || gap.Imports != 1 {
				t.Errorf("dump.go entry = %+v, want a type gap with one import", gap)
			}
			plain, ok := files["plain.go"]
			if !ok {
				t.Fatalf("the clean file is missing: %+v", doc.Files)
			}
			if plain.Selected != (target == "plain.go") || plain.TypeGap || plain.Imports != 0 {
				t.Errorf("plain.go entry = %+v, want a clean file with no imports", plain)
			}
			if doc.TypeGaps != 1 {
				t.Errorf("type_gaps = %d, want 1", doc.TypeGaps)
			}
			// The gap is attributed once, to the file that carries it, at the
			// physical position the analyzer reported, and the unloaded imports
			// qualify it without naming a cause.
			want := "gobigo: check: dump.go: GoBigO's limited check reported 1 type error, so the run cannot pass: " +
				"line 7, column 2: type error reported for this operation; its cost is not classified; " +
				importCaveat + "\n"
			if stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
			if strings.Contains(stdout+stderr, `return map[string]string{hex.Dump(nil): doc}`) {
				t.Errorf("the source of the file leaked into the report:\n%s%s", stdout, stderr)
			}
			requireTreeUnchanged(t, root, before)
		})
	}
}

// The two context files below import "fmt" under the alias a and use it, then
// import "os". One repeats the alias a and the other declares the distinct alias
// b, so the pair separates a repeated identifier from two imports.
const (
	duplicateAliasGap   = "package p\n\nimport a \"fmt\"\nimport a \"os\"\n\nvar _ = a.Sprint\n"
	duplicateAliasValid = "package p\n\nimport a \"fmt\"\nimport b \"os\"\n\nvar _ = a.Sprint\nvar _ = b.Args\n"
)

// duplicateAliasPicked is the file the selection names. It declares no imports,
// so the constant it holds is the bound the context file cannot take away.
const duplicateAliasPicked = "package p\n\n// Known adds a constant.\nfunc Known(x int) int {\n\treturn x + 1\n}\n"

// TestCheckJSONDuplicateImportAliasContextGap covers a gap that lives only in a
// file the selection never named, with the control that keeps the run passing
// beside it. The selected declaration earns its bound either way, neither file
// loses an import, and only the repeated identifier gaps the context file.
func TestCheckJSONDuplicateImportAliasContextGap(t *testing.T) {
	for _, tc := range []struct {
		name     string
		source   string
		gap      bool
		wantExit int
	}{
		{name: "a repeated alias", source: duplicateAliasGap, gap: true, wantExit: checkInconclusive},
		{name: "distinct aliases", source: duplicateAliasValid, wantExit: exitSuccess},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := workspace(t, map[string]string{
				"context.go": tc.source,
				"picked.go":  duplicateAliasPicked,
			})
			before := snapshotTree(t, root)

			stdout, stderr, exit := execute(t, "check", "--json", "--package", "--max-time="+budgetToken, "picked.go")
			if exit != tc.wantExit {
				t.Fatalf("exit code = %d, want %d (stderr %q)", exit, tc.wantExit, stderr)
			}
			doc := decodeCheckJSON(t, stdout)
			if doc.Mode != "package" {
				t.Errorf("mode = %q, want package", doc.Mode)
			}
			if len(doc.Files) != 2 {
				t.Fatalf("files = %+v, want the target and its context file", doc.Files)
			}
			files := filesByPath(doc)
			context, ok := files["context.go"]
			if !ok {
				t.Fatalf("the context file is missing: %+v", doc.Files)
			}
			if context.Selected || context.TypeGap != tc.gap || context.Imports != 2 {
				t.Errorf("context.go entry = %+v, want two imports, no selection and a gap of %v",
					context, tc.gap)
			}
			picked, ok := files["picked.go"]
			if !ok {
				t.Fatalf("the selected file is missing: %+v", doc.Files)
			}
			if !picked.Selected || picked.TypeGap || picked.Imports != 0 {
				t.Errorf("picked.go entry = %+v, want a selected file with no gap and no imports", picked)
			}
			if doc.Counts.Within != 1 || doc.Counts.Over != 0 {
				t.Errorf("counts = %+v, want the one declaration within and nothing over", doc.Counts)
			}
			if tc.gap {
				if doc.TypeGaps != 1 || doc.Outcome != "inconclusive" {
					t.Errorf("type_gaps = %d, outcome = %q, want one gap and an inconclusive run",
						doc.TypeGaps, doc.Outcome)
				}
				if !strings.Contains(stderr, "context.go") || !strings.Contains(stderr, "1 type error") {
					t.Errorf("the gap is not attributed to the context file:\n%s", stderr)
				}
			} else if doc.TypeGaps != 0 || doc.Outcome != "pass" || strings.Contains(stderr, "type error") {
				t.Errorf("type_gaps = %d, outcome = %q, want no gap and a passing run (stderr %q)",
					doc.TypeGaps, doc.Outcome, stderr)
			}
			requireTreeUnchanged(t, root, before)
		})
	}
}

// TestCheckJSONTypeGapSummaryBoundaries covers the two edges of the detail a
// JSON run adds. A file the checker marked ill typed without recording a
// diagnostic of its own states the count and nothing after it, rather than an
// empty detail. And the text report keeps stating its diagnostic in the
// limitations block on stdout, so the diagnostic stream says the count alone and
// the fact is never stated twice.
func TestCheckJSONTypeGapSummaryBoundaries(t *testing.T) {
	const diagnostic = "line 4, column 13: type error reported for this operation; its cost is not classified"
	for _, tc := range []struct {
		name   string
		json   bool
		report analysis.Report
		want   string
	}{
		{
			name:   "a gap with no diagnostic",
			json:   true,
			report: analysis.Report{IllTyped: true},
			want: "gobigo: check: gap.go: GoBigO's limited check reported 0 type errors, " +
				"so the run cannot pass\n",
		},
		{
			name:   "the text report states its own diagnostic",
			json:   false,
			report: analysis.Report{IllTyped: true, TypeErrors: []string{diagnostic}},
			want: "gobigo: check: gap.go: GoBigO's limited check reported 1 type error, " +
				"so the run cannot pass\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errout strings.Builder
			r := runner{stdout: &out, stderr: &errout, jsonMode: tc.json}
			r.fileTypeGap("gap.go", syntax.File{}, tc.report)
			if errout.String() != tc.want || out.Len() != 0 {
				t.Errorf("stderr = %q, stdout = %q, want %q on stderr alone",
					errout.String(), out.String(), tc.want)
			}
		})
	}
}

func TestCheckJSONInvalidFlagsAndTargets(t *testing.T) {
	root := workspace(t, map[string]string{"demo.go": constantFile})
	before := snapshotTree(t, root)

	cases := [][]string{
		{"check", "--json=x", "demo.go"},
		{"check", "--json", "--json", "demo.go"},
		{"check", "--json", "--bogus", "demo.go"},
		{"check", "--json"},
		{"check", "--json", ""},
		{"check", "--json", "--max-time=n", "demo.go"},
	}
	for _, args := range cases {
		stdout, stderr, code := execute(t, args...)
		if code != exitFailure || stdout != "" || stderr == "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want a refusal on stderr only",
				args, code, stdout, stderr)
		}
	}
	// A bad target fails the run: the resolved sibling is still evaluated, but a
	// JSON run states no outcome and writes no report.
	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "demo.go", "missing.go")
	if code != exitFailure || stdout != "" {
		t.Errorf("bad target: code=%d stdout=%q, want no report", code, stdout)
	}
	if !strings.Contains(stderr, "missing.go") {
		t.Errorf("the bad target is not reported:\n%s", stderr)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckJSONParseFailure(t *testing.T) {
	root := workspace(t, map[string]string{
		"broken.go": "package demo\n\nfunc Broken() { if { }\n",
		"scalar.go": "package demo\n\n// Answer returns a constant.\nfunc Answer() int {\n\treturn 42\n}\n",
	})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "broken.go", "scalar.go")
	if code != exitFailure {
		t.Errorf("exit code = %d, want %d", code, exitFailure)
	}
	if stdout != "" {
		t.Errorf("a failed run wrote to stdout in JSON mode:\n%s", stdout)
	}
	if !strings.Contains(stderr, "broken.go") || !strings.Contains(stderr, "does not parse completely") {
		t.Errorf("the failure is not reported on stderr:\n%s", stderr)
	}
	requireTreeUnchanged(t, root, before)
}

func TestCheckJSONHelpStaysPlain(t *testing.T) {
	root := workspace(t, map[string]string{
		"a.go":     constantFile,
		"-json.go": constantFile,
	})
	before := snapshotTree(t, root)

	stdout, stderr, code := execute(t, "check", "--json", "--help")
	if code != exitSuccess || stderr != "" || stdout != checkUsage() {
		t.Errorf("code=%d stderr=%q plain help=%t", code, stderr, stdout == checkUsage())
	}
	// The switch before -- selects JSON, and the target after -- is honoured, so
	// both files are evaluated and reported.
	stdout, stderr, code = execute(t, "check", "--json", "--max-time="+budgetToken, "a.go", "--", "-json.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if len(doc.Files) != 2 {
		t.Errorf("files = %+v, want both targets", doc.Files)
	}
	requireTreeUnchanged(t, root, before)
}

type truncatedJSONWriter struct{}

func (truncatedJSONWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestCheckJSONWriterErrors(t *testing.T) {
	workspace(t, map[string]string{"sample.go": constantFile})
	for _, out := range []io.Writer{failingWriter{}, truncatedJSONWriter{}} {
		var errout strings.Builder
		code := runCheck([]string{"--json", "--max-time=constant", "sample.go"}, out, &errout)
		if code != exitFailure || !strings.Contains(errout.String(), "write") {
			t.Errorf("output failure: code=%d stderr=%q", code, errout.String())
		}
	}
}

const digitPolicySource = `package demo

func Digits(n int) int {
	total := 0
	for n > 0 { total += n % 10; n /= 10 }
	return total
}
`

func checkedBudgetJSON(t *testing.T, src string, wantCode int) checkreport.Report {
	t.Helper()
	root := workspace(t, map[string]string{"demo.go": src})
	before := snapshotTree(t, root)
	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "demo.go")
	requireTreeUnchanged(t, root, before)
	if code != wantCode {
		t.Fatalf("check returned %d, want %d (stderr %q)", code, wantCode, stderr)
	}
	doc, err := checkreport.Decode([]byte(stdout))
	if err != nil {
		t.Fatalf("strict reader rejected check output: %v\n%s", err, stdout)
	}
	return doc
}

func TestCheckJSONBoundsReachPolicy(t *testing.T) {
	doc := checkedBudgetJSON(t, digitPolicySource+`
func Factorial(n int) int { if n <= 1 { return 1 }; return n * Factorial(n-1) }
func Close() error { return nil }
`, checkNeedsImprovement)
	if doc.Outcome != "needs_improvement" || doc.Budget != "constant" ||
		doc.Counts != (checkreport.Counts{Evaluated: 3, Over: 2, Inconclusive: 1, Established: 2, Conditional: 1}) {
		t.Errorf("outcome %q for %q budget with counts %+v", doc.Outcome, doc.Budget, doc.Counts)
	}
	byName := map[string]checkreport.Finding{}
	for _, finding := range doc.Findings {
		byName[finding.Name] = finding
	}
	for _, want := range []struct{ name, growth, certainty, verdict string }{
		{"func Factorial", "linear", "established", "over"},
		{"func Digits", "logarithmic", "established", "over"},
		{"func Close", "constant", "conditional", "inconclusive"},
	} {
		got := byName[want.name]
		if got.Time.Growth != want.growth || got.Time.Certainty != want.certainty || got.Verdict != want.verdict {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}

func TestCheckJSONSkipCheckScopesTheBudget(t *testing.T) {
	const loop, ret = "for n > 0", "return total"
	for _, tc := range []struct {
		excluded, assessed       string
		code                     int
		outcome, verdict, growth string
		over                     int
	}{
		{loop, ret, exitSuccess, "pass", "within", "constant", 0},
		{ret, loop, checkNeedsImprovement, "needs_improvement", "over", "logarithmic", 1},
	} {
		t.Run(tc.excluded, func(t *testing.T) {
			src := strings.Replace(digitPolicySource, tc.excluded, "//gobigo:skip-check reviewed separately\n\t"+tc.excluded, 1)
			doc := checkedBudgetJSON(t, src, tc.code)
			want := checkreport.Statements{Total: 2, Within: 2 - tc.over, Over: tc.over, Excluded: 1}
			if doc.Outcome != tc.outcome || doc.Counts != (checkreport.Counts{}) || doc.Statements != want ||
				len(doc.Findings)+len(doc.Skipped) != 0 || len(doc.Partial) != 1 {
				t.Fatalf("want partial %s with %+v, got %+v", tc.outcome, want, doc)
			}
			part := doc.Partial[0]
			if part.Name != "func Digits" || part.Time.Growth != "logarithmic" || len(part.Excluded) != 1 ||
				part.Excluded[0].Line != lineOf(t, src, tc.excluded) || part.Excluded[0].Reason != "reviewed separately" ||
				len(part.Assessed) != 2 {
				t.Fatalf("incorrect exclusion or declaration context: %+v", part)
			}
			first, last := part.Assessed[0], part.Assessed[1]
			if first.Line != lineOf(t, src, "total := 0") || first.Verdict != "within" || first.Time.Growth != "constant" ||
				last.Line != lineOf(t, src, tc.assessed) || last.Verdict != tc.verdict || last.Time.Growth != tc.growth {
				t.Errorf("incorrect remaining statements: %+v", part.Assessed)
			}
		})
	}
}

func TestCheckJSONRejectsUnrepresentablePaths(t *testing.T) {
	for _, selected := range []bool{true, false} {
		var out, errout strings.Builder
		r := runner{stdout: &out, stderr: &errout, packageMode: true, jsonMode: true}
		files := []checkreport.File{{Path: "a.go", Selected: true}, {Path: "bad\xff\n.go", Selected: selected}}
		if code := r.emitJSON(complexityqa.Summary{}, files); code != exitFailure || out.Len() != 0 ||
			!strings.Contains(errout.String(), "UTF-8") || !utf8.ValidString(errout.String()) ||
			strings.Count(errout.String(), "\n") != 1 {
			t.Errorf("selected %v: exit %d stdout %q stderr %q", selected, code, out.String(), errout.String())
		}
	}
}

func TestCheckJSONFilenames(t *testing.T) {
	files := map[string]string{"--json/literal.go": constantFile, "key\nrow.go": constantFile}
	workspace(t, files)
	out, errout, code := execute(t, "check", "key\nrow.go", "--json", "--", "--json")
	if code != checkInconclusive || errout != "" {
		t.Fatalf("exit %d stderr %q", code, errout)
	}
	doc := decodeCheckJSON(t, out)
	if len(doc.Files) != 2 || len(filesByPath(doc)) != 2 {
		t.Fatal(doc.Files)
	}
	for name := range files {
		if _, ok := filesByPath(doc)[name]; !ok {
			t.Errorf("missing raw path %q", name)
		}
	}
	for _, finding := range doc.Findings {
		if _, ok := files[finding.File]; !ok {
			t.Errorf("unexpected file %q", finding.File)
		}
	}
}

func TestHalfOpenGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Half-open binary search", "go")
	for _, mode := range []string{"file", "package"} {
		t.Run(mode, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": src})
			before := snapshotTree(t, root)
			args := []string{"check", "--json", "--max-time=" + budgetToken}
			if mode == "package" {
				args = append(args, "--package")
			}
			stdout, stderr, code := execute(t, append(args, "demo.go")...)
			requireTreeUnchanged(t, root, before)
			doc, err := checkreport.Decode([]byte(stdout))
			want := checkreport.Counts{Evaluated: 1, Inconclusive: 1, Conditional: 1}
			if err != nil || stderr != "" || code != checkInconclusive || doc.Mode != mode ||
				doc.Counts != want || len(doc.Findings) != 1 {
				t.Fatalf("check exit %d, stderr %q, decode error %v, report %s", code, stderr, err, stdout)
			}
			f := doc.Findings[0]
			if f.Time.Growth != "logarithmic" || f.Time.Expression != "1 + log₂(1 + n)" ||
				f.Verdict != "inconclusive" || len(f.Time.Assumptions) != 1 ||
				strings.Contains(f.Time.Assumptions[0], "outside the checked set") != (mode == "package") {
				t.Errorf("unexpected finding: %+v", f)
			}
		})
	}
}

func TestPowerGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Exponentiation by squaring", "go")
	doc := checkedBudgetJSON(t, src, checkNeedsImprovement)
	if doc.Counts != (checkreport.Counts{Evaluated: 1, Established: 1, Over: 1}) || len(doc.Findings) != 1 {
		t.Fatalf("unexpected report: %+v", doc)
	}
	f := doc.Findings[0]
	if f.Time.Growth != "logarithmic" || f.Time.Expression != "1 + log₂ N" ||
		f.Verdict != "over" || len(f.Time.Dimensions) != 1 || f.Time.Dimensions[0].Definition != "N = max(1, exponent)" {
		t.Errorf("unexpected finding: %+v", f)
	}
}

func TestStringLengthGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Reading a string length", "go")
	doc := checkedBudgetJSON(t, src, checkInconclusive)
	if doc.Counts != (checkreport.Counts{Evaluated: 1, Conditional: 1, Inconclusive: 1}) || len(doc.Findings) != 1 {
		t.Fatalf("unexpected byte count report: %+v", doc)
	}
	f := doc.Findings[0]
	if f.Time.Growth != "constant" || f.Verdict != "inconclusive" || len(f.Time.Assumptions) != 1 ||
		!strings.Contains(f.Time.Assumptions[0], "predeclared len") {
		t.Errorf("unexpected byte count finding: %+v", f)
	}
}

func TestStringConversionGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Converting a string-backed value", "go")
	doc := checkedBudgetJSON(t, src, checkInconclusive)
	if len(doc.Findings) != 1 || doc.Counts.Conditional != 1 || doc.Counts.Within != 0 {
		t.Fatalf("unexpected result: %+v", doc)
	}
	f := doc.Findings[0]
	if f.Name != "func (Message) Error" || f.Time.Growth != "constant" || f.Verdict != "inconclusive" ||
		len(f.Time.Assumptions) != 1 || !strings.Contains(f.Time.Assumptions[0], "predeclared type string") {
		t.Errorf("unexpected method: %+v", f)
	}
}

func TestAddressReturnGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Returning an address", "go")
	doc := checkedBudgetJSON(t, src, exitSuccess)
	if len(doc.Findings) != 1 || doc.Counts.Established != 1 || doc.Counts.Within != 1 {
		t.Fatalf("unexpected address return result: %+v", doc)
	}
	f := doc.Findings[0]
	if f.Name != "func (*Block) DataPtr" || f.Time.Growth != "constant" || f.Verdict != "within" || len(f.Time.Assumptions) != 0 {
		t.Errorf("unexpected method: %+v", f)
	}
}

func TestMapLengthGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Counting map entries", "go")
	doc := checkedBudgetJSON(t, src, checkInconclusive)
	if doc.Counts != (checkreport.Counts{Evaluated: 1, Conditional: 1, Inconclusive: 1}) || len(doc.Findings) != 1 {
		t.Fatalf("unexpected map count report: %+v", doc)
	}
	f := doc.Findings[0]
	if f.Time.Growth != "constant" || f.Verdict != "inconclusive" || len(f.Time.Assumptions) != 2 ||
		!strings.Contains(f.Time.Assumptions[0], "predeclared len") ||
		!strings.Contains(f.Time.Assumptions[1], "entry count") {
		t.Errorf("unexpected map count finding: %+v", f)
	}
}

func TestPeakSearchGuide(t *testing.T) {
	src := analysisGuideBlock(t, "### Finding a peak", "go")
	doc := checkedBudgetJSON(t, src, checkInconclusive)
	if len(doc.Findings) != 1 || doc.Counts.Conditional != 1 || doc.Counts.Inconclusive != 1 {
		t.Fatalf("unexpected peak search report: %+v", doc)
	}
	f := doc.Findings[0]
	if f.Time.Growth != "logarithmic" || f.Time.Expression != "1 + log₂(1 + n)" || f.Verdict != "inconclusive" ||
		len(f.Time.Assumptions) != 1 || !strings.Contains(f.Time.Assumptions[0], "predeclared len") {
		t.Errorf("unexpected peak search: %+v", f)
	}
}
