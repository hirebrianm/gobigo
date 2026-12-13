package annotationplan_test

import (
	"os"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotationplan"
	"github.com/hirebrianm/gobigo/internal/workflow"
)

// The README's "An actual example" section claims to show the real output of the
// implemented analysis and mapping. This test holds it to that claim: the documented
// block must be what a published run produces over the source it came from, and
// stripping that output must restore the source.
//
// A documented example is the first thing a reader trusts and the last thing anyone
// re-runs, so it is the one place where a drift between the prose and the engine is
// invisible until someone acts on it. Checking it here keeps the claim true instead
// of merely plausible.
//
// The one difference the comparison allows is how indentation is spelled. Go source
// indents with tabs and the document indents its blocks with spaces, as every other
// code block in it does, so the published bytes are restated in the document's
// convention before they are compared. Everything the mapping decides — which targets
// are annotated, in which form, with which fields, wrapped where the serializer
// wraps — is compared exactly.

// readmeExampleSource is the source the README example annotates: a slice length read
// conditionally, an empty case guarded by a branch, and a column count returned.
const readmeExampleSource = "package demo\n" +
	"\n" +
	"// Width reports the width of a row drawn from xs: zero for an empty row, and\n" +
	"// otherwise one column per element plus one column for the trailing border.\n" +
	"func Width(xs []int) int {\n" +
	"\tn := len(xs)\n" +
	"\tif n == 0 {\n" +
	"\t\treturn 0\n" +
	"\t}\n" +
	"\treturn n + 1\n" +
	"}\n"

// TestReadmeExampleIsTheRealOutput checks the documented example against a real run.
func TestReadmeExampleIsTheRealOutput(t *testing.T) {
	dir := physicalDir(t)
	path := put(t, dir, "demo.go", readmeExampleSource)

	report := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	requireClean(t, report)
	// The example is meant to show the mapping's output, not the planner's refusals,
	// so a skip here would mean the documented file is not the file this tests.
	if skips := report.Files[0].Skips; len(skips) != 0 {
		t.Fatalf("the example's source produced %d placement skips, want none:\n%s",
			len(skips), describeSkips(skips))
	}

	documented := readmeCodeBlock(t, "#### An actual example")
	published := documentIndent(get(t, path))
	if documented != published {
		t.Errorf("the README example is not what a run produces.\ndocumented:\n%s\npublished:\n%s",
			documented, published)
	}

	// The example must also be reversible: stripping the documented bytes restores the
	// source they were generated from, which is what makes it an example of the
	// annotation format rather than of a one-way transformation.
	stripped, err := workflow.Strip(dir, []string{"demo.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if got := get(t, path); got != readmeExampleSource {
		t.Errorf("stripping the published example did not restore the source:\n%q\nwant\n%q",
			got, readmeExampleSource)
	}
}

// readmeCodeBlock returns the first Go code block at or after a heading in the
// README, failing the test when the section or the block is missing.
func readmeCodeBlock(t *testing.T, heading string) string {
	t.Helper()
	readme, err := os.ReadFile("../../README.md") // #nosec G304 -- the document under test.
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	doc := string(readme)
	idx := strings.Index(doc, heading)
	if idx < 0 {
		t.Fatalf("README.md has no %q section", heading)
	}
	rest := doc[idx:]
	open := strings.Index(rest, "```go\n")
	if open < 0 {
		t.Fatalf("the %q section carries no Go code block", heading)
	}
	rest = rest[open+len("```go\n"):]
	end := strings.Index(rest, "```\n")
	if end < 0 {
		t.Fatalf("the code block in the %q section is not closed", heading)
	}
	return rest[:end]
}

// documentIndent restates Go source in the indentation the README's code blocks use:
// four spaces per level instead of the tab Go source indents with. It rewrites only
// the leading run of tabs on each line, so an annotation's text, the point where the
// serializer wrapped it, and the order the mapping produced it in are untouched.
func documentIndent(source string) string {
	var out strings.Builder
	for _, line := range strings.SplitAfter(source, "\n") {
		indent := len(line) - len(strings.TrimLeft(line, "\t"))
		out.WriteString(strings.Repeat("    ", indent))
		out.WriteString(line[indent:])
	}
	return out.String()
}
