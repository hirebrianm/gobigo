package annotationplan_test

import (
	"os"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotationplan"
	"github.com/hirebrianm/gobigo/internal/workflow"
)

// The worked annotation examples' "An actual example" section claims to show the real
// output of the implemented analysis and mapping. This test holds it to that claim:
// the documented block must be what a published run produces over the source it came
// from, and stripping that output must restore the source.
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

// documentedExampleSource is the source the documented example annotates: a slice length read
// conditionally, an empty case guarded by a branch, and a column count returned.
const documentedExampleSource = "package demo\n" +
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

// TestAnnotationExampleIsTheRealOutput checks the documented example against a real run.
func TestAnnotationExampleIsTheRealOutput(t *testing.T) {
	dir := physicalDir(t)
	path := put(t, dir, "demo.go", documentedExampleSource)

	report := runAnnotate(t, dir, "demo.go", annotationplan.Statements, false)
	requireClean(t, report)
	// The example is meant to show the mapping's output, not the planner's refusals,
	// so a skip here would mean the documented file is not the file this tests.
	if skips := report.Files[0].Skips; len(skips) != 0 {
		t.Fatalf("the example's source produced %d placement skips, want none:\n%s",
			len(skips), describeSkips(skips))
	}

	documented := annotationCodeBlock(t, "../../docs/annotation-examples.md", "## An actual example")
	published := documentIndent(get(t, path))
	if documented != published {
		t.Errorf("the documented example is not what a run produces.\ndocumented:\n%s\npublished:\n%s",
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
	if got := get(t, path); got != documentedExampleSource {
		t.Errorf("stripping the published example did not restore the source:\n%q\nwant\n%q",
			got, documentedExampleSource)
	}
}

// documentIndent restates Go source in the indentation the documentation's code blocks use:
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

// TestLifetimeSummaryInAnnotationsIsTheRealOutput holds the temporary-buffer summary
// near section 7.6 to a real run and checks that stripping it restores the source.
func TestLifetimeSummaryInAnnotationsIsTheRealOutput(t *testing.T) {
	const source = `package demo

// Copied counts how many elements the loop copied into a throwaway buffer.
func Copied(rounds, values []int) int {
	total := 0
	for range rounds {
		tmp := make([]int, len(values))
		total += copy(tmp, values)
	}
	return total
}
`
	dir := physicalDir(t)
	path := put(t, dir, "lifetime.go", source)
	report := runAnnotate(t, dir, "lifetime.go", annotationplan.Summary, false)
	requireClean(t, report)

	documented := annotationCodeBlock(t, "../../docs/annotations/examples.md", "**The temporary-buffer reference shape.**")
	published := get(t, path)
	begin := strings.Index(published, "// gobigo:begin\n")
	end := strings.Index(published, "// gobigo:end:sep\n")
	if begin < 0 || end < begin {
		t.Fatalf("the run produced no summary block:\n%s", published)
	}
	published = published[begin : end+len("// gobigo:end:sep\n")]
	if documented != published {
		t.Errorf("the documented summary is not what a run produces.\ndocumented:\n%s\npublished:\n%s",
			documented, published)
	}

	stripped, err := workflow.Strip(dir, []string{"lifetime.go"}, false)
	if err != nil {
		t.Fatalf("Strip: %v", err)
	}
	requireClean(t, stripped)
	if got := get(t, path); got != source {
		t.Errorf("stripping the documented summary did not restore the source:\n%q\nwant\n%q", got, source)
	}
}

// Read the example under one unique label without crossing a section boundary.
func annotationCodeBlock(t *testing.T, path, text string) string {
	t.Helper()
	content, err := os.ReadFile(path) // #nosec G304 -- the document under test.
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	doc := string(content)
	_, rest, found := strings.Cut(doc, text)
	if !found {
		t.Fatalf("%s has no %q paragraph", path, text)
	}
	if strings.Contains(rest, text) {
		t.Fatalf("%s has a duplicate %q paragraph", path, text)
	}
	if section, _, ok := strings.Cut(rest, "\n#"); ok {
		rest = section
	}
	open := strings.Index(rest, "```go\n")
	if open < 0 {
		t.Fatalf("%s: the %q paragraph carries no Go code block", path, text)
	}
	rest = rest[open+len("```go\n"):]
	end := strings.Index(rest, "```\n")
	if end < 0 {
		t.Fatalf("%s: the Go code block in the %q paragraph is not closed", path, text)
	}
	return rest[:end]
}
