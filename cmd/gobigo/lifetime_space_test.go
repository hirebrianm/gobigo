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

// TestAnnotateCarriesLifetimeStorageAtEveryDetail covers the temporary-buffer
// declaration summary at each detail level. The proof's two sizes, three conditional
// measures and shared assumptions appear once, in order, and strip restores the source.
func TestAnnotateCarriesLifetimeStorageAtEveryDetail(t *testing.T) {
	want := "Function,Input size,Time,Additional space,Output space,Cumulative allocation,Assumptions"
	for _, detail := range []string{"summary", "blocks", "statements", "expressions", "educational"} {
		t.Run(detail, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": lifetimeFixture})
			path := filepath.Join(root, "demo.go")

			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			annotated := readFileString(t, path)
			block := summaryBlock(t, annotated, "// gobigo| Function: Copied\n")
			if got := fieldLabels(block); got != want {
				t.Errorf("Copied's summary states %s, want %s:\n%s", got, want, block)
			}
			for _, line := range []string{
				"// gobigo| Input size: p = len(n) and q = len(m)",
				"// gobigo| Additional space: Θ(1 + min(1, p)·q) (conditional)",
				"// gobigo| Output space: Θ(1) (conditional)",
				"// gobigo| Cumulative allocation: Θ(p·q) (conditional)",
				"// gobigo| Assumptions: make, len and copy resolve to the built-ins; allocation succeeds",
			} {
				if !strings.Contains(block, line) {
					t.Errorf("Copied's summary lacks %q:\n%s", line, block)
				}
			}
			flat := strings.Join(strings.Fields(strings.ReplaceAll(block, "// gobigo+", "")), " ")
			if !strings.Contains(flat, "Time: unknown (Copied is not a supported constant-time function: "+
				"the total cost of this range loop is not established)") {
				t.Errorf("Copied's summary does not preserve its unknown-time reason:\n%s", block)
			}
			if strings.Contains(block, "Total space:") {
				t.Errorf("Copied's summary states Total space:\n%s", block)
			}
			for _, tc := range []struct {
				label string
				want  int
			}{
				{"Input size:", 1}, {"Assumptions:", 1}, {"Cumulative allocation:", 1}, {"Total space:", 0},
				{"Additional space:", 2}, {"Output space:", 2},
			} {
				if count := strings.Count(annotated, tc.label); count != tc.want {
					t.Errorf("%q appears %d times in the file, want %d:\n%s", tc.label, count, tc.want, annotated)
				}
			}
			scalar := summaryBlock(t, annotated, "// gobigo| Function: Twice\n")
			for _, label := range []string{"Input size:", "Assumptions:", "Cumulative allocation:"} {
				if strings.Contains(scalar, label) {
					t.Errorf("the scalar summary carries %q:\n%s", label, scalar)
				}
			}

			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("the second annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			if got := readFileString(t, path); got != annotated {
				t.Errorf("annotating twice changed the file:\n%s\nwant\n%s", got, annotated)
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

// TestAnnotateDeclinesRetainedBufferProof keeps the published storage fields tied to
// the validated reachability proof. A buffer retained outside the iteration has no
// lifetime record, so annotation publishes no lifetime storage field for it.
func TestAnnotateDeclinesRetainedBufferProof(t *testing.T) {
	const source = `package demo

var retained []int

func Copied(rounds, values []int) int {
	total := 0
	for range rounds {
		tmp := make([]int, len(values))
		total += copy(tmp, values)
		retained = tmp
	}
	return total
}
`
	root := workspace(t, map[string]string{"demo.go": source})
	path := filepath.Join(root, "demo.go")
	if _, stderr, code := execute(t, "annotate", "--detail=statements", "demo.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	for _, label := range []string{"Input size:", "Additional space:", "Output space:", "Cumulative allocation:", "Assumptions:"} {
		if strings.Contains(annotated, label) {
			t.Errorf("the retained-buffer file states %q:\n%s", label, annotated)
		}
	}
	if _, stderr, code := execute(t, "strip", "demo.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != source {
		t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, source)
	}
}

// TestLifetimeExampleIsTheRealOutput holds the allocation lifetime example in the
// analysis guide to its claim that both blocks are the actual source and the actual
// report the command produces over it.
//
// Reasoning: a documented example is the first thing a reader trusts and the last
// thing anyone re-runs, so the source is taken from the document itself and run
// through the command here. The one difference the comparison allows is indentation,
// because Go source indents with tabs and the document indents its blocks with
// spaces. Everything the renderer decides — the reason, the size line, the three
// measures and the conditions — is compared exactly.
func TestLifetimeExampleIsTheRealOutput(t *testing.T) {
	source := analysisGuideBlock(t, "## Working space for an allocation lifetime", "go")
	report := analysisGuideBlock(t, "## Working space for an allocation lifetime", "text")

	workspace(t, map[string]string{"lifetime.go": strings.ReplaceAll(source, "    ", "\t")})
	stdout, stderr, code := execute(t, "analyze", "lifetime.go")
	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	// The report opens with the model that bounds it, which the document shows for
	// the other examples and leaves out of this one excerpt.
	excerpt := stdout[strings.Index(stdout, "lifetime.go"):]
	if got, want := excerpt, report; got != want {
		t.Errorf("the documented excerpt is not what analyze produces.\nproduced:\n%s\ndocumented:\n%s", got, want)
	}
}

// Find a unique topic before looking for code so a missing example
// cannot silently pick up a block from the next section.
func analysisGuideSection(t *testing.T, heading string) string {
	t.Helper()
	files, err := filepath.Glob("../../docs/analysis/*.md")
	if err != nil {
		t.Fatalf("glob docs: %v", err)
	}
	var section, matched string
	for _, file := range files {
		data, err := os.ReadFile(file) // #nosec G304 -- fixed documentation glob under test
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		_, rest, ok := strings.Cut(string(data), heading)
		if !ok {
			continue
		}
		if matched != "" {
			t.Fatalf("heading %q matched in both %s and %s", heading, matched, file)
		}
		matched = file
		section, _, _ = strings.Cut(rest, "\n##")
	}
	if matched == "" {
		t.Fatalf("heading %q not found in any analysis doc", heading)
	}
	return section
}

// Extract the first matching fence within the requested topic.
func analysisGuideBlock(t *testing.T, heading, language string) string {
	t.Helper()
	rest := analysisGuideSection(t, heading)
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
