package main

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hirebrianm/gobigo/internal/checkreport"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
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
