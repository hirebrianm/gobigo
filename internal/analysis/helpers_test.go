package analysis_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// fixturePath is the path fixtures are analyzed under. It names a file that does
// not exist, which is deliberate: discovery and analysis work from the snapshot
// bytes alone, so a fixture that analyzes successfully from a nonexistent path
// proves neither step touched the file system.
const fixturePath = "/gobigo-fixture/fixture.go"

// analyzeSource discovers and analyzes one fixture, requiring both to succeed.
func analyzeSource(t *testing.T, src string) (analysis.Report, syntax.File) {
	t.Helper()
	file := discoverSource(t, src)
	report, err := analysis.Analyze(file)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	return report, file
}

// discoverSource discovers one fixture and requires it to parse completely.
func discoverSource(t *testing.T, src string) syntax.File {
	t.Helper()
	files := syntax.Discover([]source.Snapshot{{Path: fixturePath, Data: []byte(src)}})
	if len(files) != 1 {
		t.Fatalf("discovery returned %d files, want 1", len(files))
	}
	file := files[0]
	if !file.Complete {
		t.Fatalf("fixture did not parse completely: %v", file.Diagnostics)
	}
	return file
}

// describeBound renders a result's bound the way a reader would read it, so an
// expectation can be stated in one short string.
func describeBound(result analysis.Result) string {
	if !result.Time.Supported() {
		return "unknown"
	}
	return result.Time.Kind.String() + "(" + result.Time.Expression + ")/" + result.Time.Certainty.String()
}

// want is one hand-reasoned expected result.
//
// The position is stated as the source text the target begins with, resolved
// against the fixture, rather than as a hard-coded line number: the expectation
// is about which construct the result belongs to, and spelling that directly is
// what makes the expectation reviewable by hand.
type want struct {
	// kind is the expected target kind.
	kind analysis.TargetKind
	// name is the expected declared name, empty for a non-declaration target.
	name string
	// anchor is the source text the target begins with.
	anchor string
	// bound is the expected bound as describeBound renders it.
	bound string
	// certainty is the expected certainty, checked only for a supported bound.
	certainty analysis.Certainty
	// assumptions is the expected number of listed assumptions.
	assumptions int
	// reason is a substring the reason must contain.
	reason string
}

// checkResults asserts that a report holds exactly the expected results, in
// order, with the expected bounds, positions, and reasons.
func checkResults(t *testing.T, report analysis.Report, src string, expectations []want) {
	t.Helper()
	if len(report.Results) != len(expectations) {
		t.Fatalf("got %d results, want %d:\n%s", len(report.Results), len(expectations), dumpResults(report))
	}
	for i, expected := range expectations {
		result := report.Results[i]
		label := expected.kind.String()
		if expected.name != "" {
			label += " " + expected.name
		}
		if result.Kind != expected.kind {
			t.Errorf("result %d (%s): kind = %v, want %v", i, label, result.Kind, expected.kind)
		}
		if result.Name != expected.name {
			t.Errorf("result %d (%s): name = %q, want %q", i, label, result.Name, expected.name)
		}
		if got := describeBound(result); got != expected.bound {
			t.Errorf("result %d (%s): bound = %s, want %s\n  reason: %s",
				i, label, got, expected.bound, result.Reason)
		}
		if expected.bound != "unknown" {
			if result.Time.Certainty != expected.certainty {
				t.Errorf("result %d (%s): certainty = %v, want %v",
					i, label, result.Time.Certainty, expected.certainty)
			}
			if got := len(result.Time.Assumptions); got != expected.assumptions {
				t.Errorf("result %d (%s): %d assumptions, want %d: %v",
					i, label, got, expected.assumptions, result.Time.Assumptions)
			}
			if len(result.Time.Evidence) == 0 {
				t.Errorf("result %d (%s): supported bound carries no evidence", i, label)
			}
		} else if len(result.Time.Assumptions) != 0 {
			t.Errorf("result %d (%s): an unknown bound lists assumptions: %v",
				i, label, result.Time.Assumptions)
		}
		if expected.reason != "" && !strings.Contains(result.Reason, expected.reason) {
			t.Errorf("result %d (%s): reason %q does not contain %q", i, label, result.Reason, expected.reason)
		}
		if result.Reason == "" {
			t.Errorf("result %d (%s): reason is empty", i, label)
		}
		checkPosition(t, i, label, result, src, expected.anchor)
	}
}

// checkPosition asserts that a result's target begins where the fixture says the
// anchor begins, and that its range is the physical range of that construct.
func checkPosition(t *testing.T, index int, label string, result analysis.Result, src, anchor string) {
	t.Helper()
	if result.Target == nil {
		t.Fatalf("result %d (%s): target is nil", index, label)
	}
	line, column := positionOf(t, src, anchor)
	got := result.Target.Range.Start
	if got.Line != line || got.Column != column {
		t.Errorf("result %d (%s): starts at line %d column %d, want line %d column %d",
			index, label, got.Line, got.Column, line, column)
	}
	if !result.Target.Range.Valid() {
		t.Errorf("result %d (%s): target range is invalid", index, label)
	}
}

// positionOf resolves a source anchor into a one-based physical line and column.
//
// The column counts UTF-8 bytes, matching syntax.Position, so it is computed from
// byte offsets rather than runes.
func positionOf(t *testing.T, src, anchor string) (line, column int) {
	t.Helper()
	offset := strings.Index(src, anchor)
	if offset < 0 {
		t.Fatalf("fixture does not contain the anchor %q", anchor)
	}
	line = 1 + strings.Count(src[:offset], "\n")
	lineStart := strings.LastIndex(src[:offset], "\n") + 1
	return line, offset - lineStart + 1
}

// dumpResults renders a report for a failure message.
func dumpResults(report analysis.Report) string {
	var out strings.Builder
	for _, result := range report.Results {
		out.WriteString("  ")
		out.WriteString(result.Kind.String())
		if result.Name != "" {
			out.WriteString(" " + result.Name)
		}
		out.WriteString(" line ")
		out.WriteString(strconv.Itoa(result.Target.Range.Start.Line))
		out.WriteString(" ")
		out.WriteString(describeBound(result))
		out.WriteString("\n    ")
		out.WriteString(result.Reason)
		out.WriteString("\n")
	}
	return out.String()
}

func carriesAForeignFact(result analysis.Result) bool {
	return result.Space != nil || result.Trips != nil || result.Cumulative != nil || result.Halving != nil ||
		result.NestedRanges != nil || result.Indexed != nil || result.Triangular != nil ||
		result.Search != nil || result.Amortized != nil || result.Optimization != nil
}
