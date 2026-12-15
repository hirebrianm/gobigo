package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lifetimeFixture pairs the allocation lifetime proof with one declaration that
// states nothing, so the three measures are checked on the declaration they were
// proved for. The parameters are named n and m, which are the first two letters a
// pair would otherwise take, so the proof has to state its sizes in p and q
// instead. That is the case where a hardcoded m and n in the evidence would name
// letters the proof never assigned.
const lifetimeFixture = `package demo

// Twice doubles a scalar.
func Twice(x int) int {
	y := x + x
	return y
}

// Copied counts the elements copied into a fresh buffer at each entry.
func Copied(n, m []int) int {
	total := 0
	for range n {
		tmp := make([]int, len(m))
		total += copy(tmp, m)
	}
	return total
}
`

// TestAnalyzeReportsLifetimeSpace covers the three conditional measures, the size
// pair stated once beside them, and the one shared condition block. The size line
// carries the letters the proof assigned to the two parameters, and neither measure
// leaks to the scalar sibling.
func TestAnalyzeReportsLifetimeSpace(t *testing.T) {
	workspace(t, map[string]string{"demo.go": lifetimeFixture})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func Copied,")
	flat := flatten(entry)
	for _, want := range []string{
		"size: p = len(n) and q = len(m), measured over one invocation of the declaration",
		"additional space: Θ(1 + min(1, p)·q) (conditional) per invocation",
		"output space: Θ(1) (conditional) per invocation",
		"cumulative allocation: Θ(p·q) (conditional) per invocation",
		"conditional on: make, len and copy resolve to the built-ins allocation succeeds",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
	// Each fact is stated once inside the entry, and no evidence block belongs to
	// analyze, which summarizes declarations only.
	for _, tc := range []struct {
		needle string
		want   int
	}{
		{"size:", 1},
		{"additional space:", 1},
		{"output space:", 1},
		{"cumulative allocation:", 1},
		{"total space:", 0},
		{"space evidence:", 0},
	} {
		if count := strings.Count(flat, tc.needle); count != tc.want {
			t.Errorf("%q is stated %d times in the entry, want %d:\n%s", tc.needle, count, tc.want, entry)
		}
	}
	// The scalar sibling states its own two constants and gains no size, condition
	// or allocation claim of its own.
	scalar := flatten(entryOf(t, stdout, "func Twice,"))
	for _, unwanted := range []string{"size:", "conditional on:", "cumulative allocation:", "total space:"} {
		if strings.Contains(scalar, unwanted) {
			t.Errorf("the scalar declaration reports %q:\n%s", unwanted, scalar)
		}
	}
}

// TestExplainReportsLifetimeEvidence covers what explain adds: the evidence behind
// each measure, stated in the letters the proof assigned and describing logical
// reachability rather than any release or physical memory behaviour.
func TestExplainReportsLifetimeEvidence(t *testing.T) {
	workspace(t, map[string]string{"demo.go": lifetimeFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	entry := entryOf(t, stdout, "func Copied,")
	flat := flatten(entry)
	for _, want := range []string{
		"size: p = len(n) and q = len(m), measured over one invocation of the declaration",
		"conditional on: make, len and copy resolve to the built-ins allocation succeeds",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the entry does not contain %q:\n%s", want, entry)
		}
	}
	// The evidence is the whole of what the proof establishes, stated in the letters
	// the proof assigned. This fixture's parameters are named n and m, so a clause
	// that hardcoded m and n would name letters the proof never assigned and would
	// read as a claim about the wrong quantity.
	for _, evidence := range []string{
		"space evidence:",
		"each entry into the outer loop allocates one logical buffer of q elements",
		"the body's only reference to that buffer is as the destination of the built-in copy, and the " +
			"accumulator takes only that copy's integer result, so nothing retains it past that statement",
		"no buffer exists before the first entry, and none at all when p is zero",
		"cumulative allocation is zero if either slice is empty",
	} {
		if !strings.Contains(flat, evidence) {
			t.Errorf("the entry does not carry the evidence %q:\n%s", evidence, entry)
		}
	}
	// No clause describes a release, a heap, a collector, or freed memory, because
	// the proof establishes logical reachability and none of those.
	for _, forbidden := range []string{"releases", "released", "free ", "freed", "heap", "garbage", "collector"} {
		if strings.Contains(strings.ToLower(flat), forbidden) {
			t.Errorf("the entry makes a physical claim with %q:\n%s", forbidden, entry)
		}
	}
	// The time bound is unknown, so the measures are stated once each and only on
	// the declaration.
	for _, label := range []string{"additional space:", "output space:", "cumulative allocation:"} {
		if count := strings.Count(entry, label); count != 1 {
			t.Errorf("%q is stated %d times inside the entry, want once:\n%s", label, count, entry)
		}
	}
}

// TestAnnotateDeclinesLifetimeStorage checks that no storage field is published for
// the lifetime proof in this increment, at any detail level. The analysis proves
// the three measures, and the planner declines the record until two-dimensional
// storage summaries exist, so the annotated file must be the source it started as:
// byte-identical, with no storage field, assumption or size for the declaration.
func TestAnnotateDeclinesLifetimeStorage(t *testing.T) {
	for _, detail := range []string{"summary", "blocks", "statements", "expressions", "educational"} {
		t.Run(detail, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": lifetimeFixture})
			path := filepath.Join(root, "demo.go")

			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			annotated := readFileString(t, path)
			block := summaryBlock(t, annotated, "// gobigo| Function: Copied\n")
			for _, unwanted := range []string{
				"Input size:", "Additional space:", "Output space:", "Total space:",
				"Cumulative allocation:", "Assumptions:",
			} {
				if strings.Contains(block, unwanted) {
					t.Errorf("Copied's summary publishes %q:\n%s", unwanted, block)
				}
			}
			// The scalar sibling is annotated on its own terms, so the decline is
			// about the lifetime record and not about the whole file.
			scalar := summaryBlock(t, annotated, "// gobigo| Function: Twice\n")
			for _, want := range []string{"// gobigo| Additional space: Θ(1)", "// gobigo| Output space: Θ(1)"} {
				if !strings.Contains(scalar, want) {
					t.Errorf("Twice's summary lacks %q:\n%s", want, scalar)
				}
			}
			for _, label := range []string{"min(1,", "cumulative allocation:", "Input size:", "Assumptions:"} {
				if count := strings.Count(annotated, label); count != 0 {
					t.Errorf("%q appears %d times in the annotated file, want none:\n%s", label, count, annotated)
				}
			}

			if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
				t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			if got := readFileString(t, path); got != lifetimeFixture {
				t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, lifetimeFixture)
			}
		})
	}
}

// TestReadmeLifetimeExampleIsTheRealOutput holds the README's allocation lifetime
// example to its claim that both blocks are the actual source and the actual
// report the command produces over it.
//
// Reasoning: a documented example is the first thing a reader trusts and the last
// thing anyone re-runs, so the source is taken from the document itself and run
// through the command here. The one difference the comparison allows is indentation,
// because Go source indents with tabs and the document indents its blocks with
// spaces. Everything the renderer decides — the reason, the size line, the three
// measures and the conditions — is compared exactly.
func TestReadmeLifetimeExampleIsTheRealOutput(t *testing.T) {
	source := readmeBlock(t, "Working space for an allocation lifetime.", "go")
	report := readmeBlock(t, "Working space for an allocation lifetime.", "text")

	workspace(t, map[string]string{"lifetime.go": strings.ReplaceAll(source, "    ", "\t")})
	stdout, stderr, code := execute(t, "analyze", "lifetime.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	// The report opens with the model that bounds it, which the document shows for
	// the other examples and leaves out of this one excerpt.
	excerpt := stdout[strings.Index(stdout, "lifetime.go"):]
	if got, want := excerpt, report; got != want {
		t.Errorf("the README excerpt is not what analyze produces.\nproduced:\n%s\ndocumented:\n%s", got, want)
	}
}

// readmeBlock returns the first fenced code block of the named language at or after
// a heading in the README, failing the test when either is missing.
func readmeBlock(t *testing.T, heading, language string) string {
	t.Helper()
	readme, err := os.ReadFile("../../README.md") // #nosec G304 -- the document under test.
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	doc := string(readme)
	index := strings.Index(doc, heading)
	if index < 0 {
		t.Fatalf("README.md has no %q paragraph", heading)
	}
	rest := doc[index:]
	fence := "```" + language + "\n"
	open := strings.Index(rest, fence)
	if open < 0 {
		t.Fatalf("the %q paragraph carries no %s code block", heading, language)
	}
	rest = rest[open+len(fence):]
	end := strings.Index(rest, "```\n")
	if end < 0 {
		t.Fatalf("the %s code block in the %q paragraph is not closed", language, heading)
	}
	return rest[:end]
}

// TestCheckIsInconclusiveForLifetime keeps the budget command out of the storage
// fact. The declaration's time is unknown, so it is evaluated as inconclusive and
// no storage label reaches the report.
func TestCheckIsInconclusiveForLifetime(t *testing.T) {
	workspace(t, map[string]string{"demo.go": lifetimeFixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")

	if code != checkInconclusive || !strings.Contains(stdout, "1 within, 0 over, 1 inconclusive") {
		t.Fatalf("check returned %d, want partial evidence and exit 3: %s %s", code, stdout, stderr)
	}
	for _, label := range []string{"additional space", "output space", "cumulative allocation", "space evidence"} {
		if strings.Contains(stdout, label) {
			t.Errorf("check reports %q:\n%s", label, stdout)
		}
	}
}
