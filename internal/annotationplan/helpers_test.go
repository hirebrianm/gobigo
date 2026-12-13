package annotationplan_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/annotationplan"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These helpers drive the mapping over fixtures read from physical temporary
// directories, so a test exercises the same read-only loading a real run uses.
//
// Every expected annotation is written out independently of the implementation, as
// the lines the annotate serializer must produce. Nothing here calculates a
// complexity class: each fixture is chosen so the bound every construct in it must
// receive is reasoned out by hand from the cost model internal/analysis documents.

// load writes one fixture into a temporary directory, loads it read-only, and
// discovers its syntax, requiring the parse to complete.
func load(t *testing.T, name, src string) (source.Snapshot, syntax.File) {
	t.Helper()
	path := writeFixture(t, name, src)
	snapshots, err := source.Load([]string{path})
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	if len(snapshots) != 1 {
		t.Fatalf("load returned %d snapshots, want 1", len(snapshots))
	}
	file := syntax.Discover(snapshots)[0]
	if !file.Complete {
		t.Fatalf("fixture did not parse completely: %v", file.Diagnostics)
	}
	return snapshots[0], file
}

// loadIncomplete loads a fixture that does not parse completely and returns its
// discovery result.
func loadIncomplete(t *testing.T, name, src string) syntax.File {
	t.Helper()
	path := writeFixture(t, name, src)
	snapshots, err := source.Load([]string{path})
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	return syntax.Discover(snapshots)[0]
}

// writeFixture creates one file under a physical temporary directory and returns
// its path. The root must be physical: source.Load refuses a path that traverses a
// symbolic link, and t.TempDir() names the root through an alias on macOS, where
// /var/folders and /tmp resolve elsewhere. physicalDir normalizes once.
func writeFixture(t *testing.T, name, src string) string {
	t.Helper()
	path := filepath.Join(physicalDir(t), name)
	if err := os.WriteFile(path, []byte(src), 0o644); // #nosec G304 -- the path is the test's own fixture.
	err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

// plan plans one file at a detail level, requiring the analysis to succeed.
func plan(t *testing.T, file syntax.File, detail annotationplan.Detail) annotationplan.PlanResult {
	t.Helper()
	result, err := annotationplan.Plan(file, detail)
	if err != nil {
		t.Fatalf("Plan(%q): %v", detail, err)
	}
	return result
}

// providerFor returns the callback Provider builds for a level, failing the test
// when the level itself is refused.
func providerFor(t *testing.T, detail annotationplan.Detail) func(syntax.File) ([]annotate.Request, error) {
	t.Helper()
	provider, err := annotationplan.Provider(detail)
	if err != nil {
		t.Fatalf("Provider(%q): %v", detail, err)
	}
	return provider
}

// render serializes one request into the owned comment lines the annotate engine
// would insert, so an expectation can be written as the lines themselves.
func render(t *testing.T, request annotate.Request) []string {
	t.Helper()
	lines, err := annotate.Serialize(request.Annotation)
	if err != nil {
		t.Fatalf("Serialize the request for line %d: %v", request.Target.Range.Start.Line, err)
	}
	return lines
}

// wantRequest is one hand-reasoned expected request: the physical line its target
// starts on, the form the annotation must carry, and the fields the annotation must
// state.
//
// The fields are stated as their logical label and value rather than as serialized
// lines, because where a long value wraps onto continuation lines is the serializer's
// decision and not this package's. TestSerializationMatchesTheSpecification checks the
// rendered lines, markers, and wrapping verbatim for representative forms.
type wantRequest struct {
	line      int
	block     bool
	separator bool
	fields    [][2]string
}

// checkRequests asserts that the requests are exactly the expected ones, in order,
// with the expected forms and fields.
func checkRequests(t *testing.T, requests []annotate.Request, wants []wantRequest) {
	t.Helper()
	if len(requests) != len(wants) {
		t.Fatalf("got %d requests, want %d:\n%s", len(requests), len(wants), dumpRequests(t, requests))
	}
	for i, want := range wants {
		label := "line " + strconv.Itoa(want.line)
		request := requests[i]
		if request.Annotation.Block != want.block {
			t.Errorf("request %d (%s): Block = %v, want %v",
				i, label, request.Annotation.Block, want.block)
		}
		if request.Annotation.Separator != want.separator {
			t.Errorf("request %d (%s): Separator = %v, want %v",
				i, label, request.Annotation.Separator, want.separator)
		}
		if request.Target.Range.Start.Line != want.line {
			t.Errorf("request %d targets line %d, want %d", i, request.Target.Range.Start.Line, want.line)
		}
		checkFields(t, i, label, request.Annotation.Fields, want.fields)
	}
}

// checkFields asserts that an annotation states exactly the expected fields, in the
// order they were supplied: the serializer sorts them into canonical order, so the
// expectation is about which fields carry which value, not about the rendered order.
func checkFields(t *testing.T, index int, label string, fields []annotate.Field, want [][2]string) {
	t.Helper()
	if len(fields) != len(want) {
		t.Errorf("request %d (%s) states %d fields, want %d: %s",
			index, label, len(fields), len(want), describeFields(fields))
		return
	}
	for i, field := range fields {
		if field.Label != want[i][0] || field.Value != want[i][1] {
			t.Errorf("request %d (%s) field %d is %q: %q, want %q: %q",
				index, label, i, field.Label, field.Value, want[i][0], want[i][1])
		}
		// A subexpression group is the one field that carries its own continuation
		// lines: its excerpt and its cost are content the serializer must not place,
		// because they are the group's. Every other field leaves the wrapping to the
		// serializer, so a continuation there would be this package second-guessing
		// the column budget.
		if field.Label != "Subexpression" && len(field.Continuations) != 0 {
			t.Errorf("request %d (%s) field %q carries %d caller-supplied continuations, want none: "+
				"a continuation is the serializer's to place", index, label, field.Label, len(field.Continuations))
		}
	}
}

// checkSubsequence asserts that want appears inside got in the same order, with the
// same target line, form, and fields.
//
// It expresses what a narrower detail level owes a wider one: widening the level adds
// targets, and never reorders, rewrites, or drops one the narrower level already
// covered. The two plans analyze the file separately, so the requests are compared by
// what they say rather than by node identity.
func checkSubsequence(t *testing.T, got, want []annotate.Request) {
	t.Helper()
	cursor := 0
	for i, expected := range want {
		found := false
		for ; cursor < len(got); cursor++ {
			if describeRequest(got[cursor]) == describeRequest(expected) {
				found = true
				cursor++
				break
			}
		}
		if !found {
			t.Errorf("the wider level does not contain the %s-level request %d (%s); it has:\n%s",
				"narrower", i, describeRequest(expected), describeRequests(got))
			return
		}
	}
}

// requestsOutside returns the requests of got that want does not hold, in got's
// order. It isolates what a wider detail level adds, so an expectation can state the
// addition without restating everything the narrower level already covered.
func requestsOutside(got, want []annotate.Request) []annotate.Request {
	covered := make(map[string]bool, len(want))
	for _, request := range want {
		covered[describeRequest(request)] = true
	}
	var out []annotate.Request
	for _, request := range got {
		if !covered[describeRequest(request)] {
			out = append(out, request)
		}
	}
	return out
}

// describeRequest renders a request as the single string its identity is: the target
// line, the form, and every field.
func describeRequest(request annotate.Request) string {
	form := "compact"
	if request.Annotation.Block {
		form = "block"
		if request.Annotation.Separator {
			form = "separated block"
		}
	}
	return form + " at line " + strconv.Itoa(request.Target.Range.Start.Line) + ": " +
		describeFields(request.Annotation.Fields)
}

// describeRequests renders every request for a failure message.
func describeRequests(requests []annotate.Request) string {
	var out strings.Builder
	for _, request := range requests {
		out.WriteString("  " + describeRequest(request) + "\n")
	}
	return out.String()
}

func describeFields(fields []annotate.Field) string {
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		parts = append(parts, field.Label+": "+field.Value)
	}
	return strings.Join(parts, " | ")
}

// dumpRequests renders the actual requests for a failure message: the physical line
// each target starts on and the lines each annotation serializes to.
func dumpRequests(t *testing.T, requests []annotate.Request) string {
	t.Helper()
	var out strings.Builder
	for _, r := range requests {
		out.WriteString("  line " + strconv.Itoa(r.Target.Range.Start.Line) + "\n")
		for _, line := range render(t, r) {
			out.WriteString("    " + line + "\n")
		}
	}
	return out.String()
}

// requireExactNodes asserts that every request targets a node discovery reported,
// by identity: a reparse would produce equal but distinct nodes and must fail here.
func requireExactNodes(t *testing.T, file syntax.File, requests []annotate.Request) {
	t.Helper()
	members := make(map[*syntax.Node]bool, len(file.Nodes))
	for _, node := range file.Nodes {
		members[node] = true
	}
	for i, r := range requests {
		if r.Target == nil {
			t.Errorf("request %d carries no target", i)
			continue
		}
		if !members[r.Target] {
			t.Errorf("request %d (line %d) targets a node discovery did not report",
				i, r.Target.Range.Start.Line)
		}
	}
}
