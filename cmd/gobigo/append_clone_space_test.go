package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// appendCloneFixture holds the append-clone family in all of its supported spellings
// beside one declaration that states no storage of its own. All four carry a
// conditional time bound and the same conditional storage record; the guarded form
// splits that bound across the two paths its guard decides between.
const appendCloneFixture = `package demo

// Snapshot copies a byte slice into a fresh one.
func Snapshot(data []byte) []byte { return append([]byte(nil), data...) }

// Seed copies a byte slice into a fresh one built from the empty literal.
func Seed(data []byte) []byte { return append([]byte{}, data...) }

// Copy copies a string's bytes into a fresh one.
func Copy(s string) []byte { return append([]byte(nil), s...) }

// Clone is the nil-guarded spelling of the same copy.
func Clone(b []byte) []byte {
	if b == nil {
		return nil
	}
	return append([]byte{}, b...)
}

// Twice doubles a scalar and states no size, no condition and no allocation.
func Twice(x int) int {
	y := x + x
	return y
}
`

// appendCloneDeclarations are the four spellings the family proves, each with the
// size line its own parameter's byte length produces and the time bound it states.
// The guarded spelling is the one whose guard splits that bound across two paths.
var appendCloneDeclarations = []struct {
	heading   string
	function  string
	parameter string
	size      string
	time      string
	guarded   bool
}{
	{
		heading: "func Snapshot,", function: "Snapshot", parameter: "data",
		size: "size: n = len(data) in bytes, measured over one invocation of the declaration",
		time: "Θ(1 + n) (conditional)",
	},
	{
		heading: "func Seed,", function: "Seed", parameter: "data",
		size: "size: n = len(data) in bytes, measured over one invocation of the declaration",
		time: "Θ(1 + n) (conditional)",
	},
	{
		heading: "func Copy,", function: "Copy", parameter: "s",
		size: "size: n = len(s) in bytes, measured over one invocation of the declaration",
		time: "Θ(1 + n) (conditional)",
	},
	{
		heading: "func Clone,", function: "Clone", parameter: "b",
		size: "size: n = len(b) in bytes, measured over one invocation of the declaration",
		time: "Θ(1 + n) (conditional)", guarded: true,
	},
}

// TestAnalyzeReportsAppendCloneSpace covers the three conditional storage measures
// on every supported spelling, the size stated once beside them, and the one shared
// condition block.
//
// Reasoning: the two linear figures name one backing store seen from either side, so
// a report that added them, or that stated a total, would claim more than the copy
// establishes. The size and the conditions belong to one declaration, so each is
// stated once inside its entry however many measures rest on them.
func TestAnalyzeReportsAppendCloneSpace(t *testing.T) {
	workspace(t, map[string]string{"demo.go": appendCloneFixture})
	stdout, stderr, code := execute(t, "analyze", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	for _, declaration := range appendCloneDeclarations {
		t.Run(declaration.function, func(t *testing.T) {
			entry := entryOf(t, stdout, declaration.heading)
			flat := flatten(entry)
			if !strings.Contains(flat, declaration.time) {
				t.Errorf("the entry does not carry the time %q:\n%s", declaration.time, entry)
			}
			for _, want := range []string{
				declaration.size,
				"additional space: Θ(1) (conditional) per invocation",
				"output space: Θ(n) (conditional) per invocation",
				"cumulative allocation: Θ(n) (conditional) per invocation",
				"conditional on: append resolves to the built-in",
			} {
				if !strings.Contains(flat, want) {
					t.Errorf("the entry does not contain %q:\n%s", want, entry)
				}
			}
			for _, tc := range []struct {
				needle string
				want   int
			}{
				{"size:", 1},
				{"conditional on:", 1},
				{"additional space:", 1},
				{"output space:", 1},
				{"cumulative allocation:", 1},
				{"total space:", 0},
				{"stack space:", 0},
				{"space evidence:", 0},
			} {
				if count := strings.Count(entry, tc.needle); count != tc.want {
					t.Errorf("%q is stated %d times in the entry, want %d:\n%s", tc.needle, count, tc.want, entry)
				}
			}
			// The record claims no capacity and no lifetime, so no clause of the
			// summary may name either.
			for _, forbidden := range []string{"capacity", "reclaim", "garbage", "collector", "freed"} {
				if strings.Contains(strings.ToLower(flat), forbidden) {
					t.Errorf("the entry makes a claim the record does not with %q:\n%s", forbidden, entry)
				}
			}
		})
	}
	// The scalar sibling states its two unconditional constants and gains no size,
	// no condition and no allocation claim of its own.
	scalar := flatten(entryOf(t, stdout, "func Twice,"))
	for _, unwanted := range []string{"size:", "conditional on:", "cumulative allocation:", "total space:"} {
		if strings.Contains(scalar, unwanted) {
			t.Errorf("the scalar declaration reports %q:\n%s", unwanted, scalar)
		}
	}
	// Each of the four declarations states its own three measures, and the scalar
	// adds the two unconditional ones, so the file holds exactly these.
	for _, tc := range []struct {
		label string
		want  int
	}{
		{"size:", 4}, {"conditional on:", 4}, {"additional space:", 5}, {"output space:", 5},
		{"cumulative allocation:", 4}, {"total space:", 0},
	} {
		if count := strings.Count(stdout, tc.label); count != tc.want {
			t.Errorf("%q is stated %d times over the file, want %d:\n%s", tc.label, count, tc.want, stdout)
		}
	}
}

// TestExplainReportsAppendCloneSpaceEvidence covers what explain adds: the evidence
// behind the measures, stated in the letters the proof assigned and describing
// logical reachability rather than any release or physical memory behaviour. The
// evidence names logical elements and no allocation count, because a guarded nil
// argument never reaches the copy and a string parameter can never be nil. The
// guarded spelling adds the two facts only it has: that the guard leaves before
// any byte is copied, and that a nil argument therefore writes none.
//
// The guarded entry also carries the time evidence beside its measures, and that
// evidence keeps every claim on the branch that earns it: the guard's constant-time
// exit, the copy the fall-through runs and the setup an empty non-nil argument
// still pays.
func TestExplainReportsAppendCloneSpaceEvidence(t *testing.T) {
	workspace(t, map[string]string{"demo.go": appendCloneFixture})
	stdout, stderr, code := execute(t, "explain", "demo.go")

	if code != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	for _, declaration := range appendCloneDeclarations {
		t.Run(declaration.function, func(t *testing.T) {
			entry := entryOf(t, stdout, declaration.heading)
			flat := flatten(entry)
			for _, want := range []string{
				"space evidence:",
				"the copy writes exactly n logical bytes into the fresh destination the caller receives",
				"the two linear measures name those same bytes from either side, so they are never added together",
				"copies no byte, so both linear measures are zero and only the constant frame remains",
				"the record counts logical bytes only, claiming no spare capacity",
			} {
				if !strings.Contains(flat, want) {
					t.Errorf("the entry does not carry the evidence %q:\n%s", want, entry)
				}
			}
			guard := strings.Contains(flat, "the guard returns the predeclared nil before the copy runs")
			if guard != declaration.guarded {
				t.Errorf("the entry states the guard = %v, want %v:\n%s", guard, declaration.guarded, entry)
			}
			if declaration.guarded {
				for _, want := range []string{
					"because:",
					"leaves in constant time, evaluates neither the append nor the destination",
					"on the executions whose guard falls through",
					"empty non-nil argument still pays",
					"the caller declares no loop",
				} {
					if !strings.Contains(flat, want) {
						t.Errorf("the guarded entry does not carry the time evidence %q:\n%s", want, entry)
					}
				}
			} else if strings.Contains(flat, "behind a guard that compares the parameter with the predeclared nil") {
				t.Errorf("the direct entry states a branch the copy does not have:\n%s", entry)
			}
			if guarded := strings.Contains(flat,
				"a nil argument writes none because the guard exits before the copy"); guarded != declaration.guarded {
				t.Errorf("the entry states the guarded nil = %v, want %v:\n%s", guarded, declaration.guarded, entry)
			}
			if declaration.function == "Copy" &&
				!strings.Contains(flat, "no rune decoding, so the counted bytes are the parameter's byte length") {
				t.Errorf("the string entry does not state that it counts bytes and not runes:\n%s", entry)
			}
			// The evidence names logical elements only, so no clause of it claims a
			// number of allocations. A string parameter can hold no nil, so only the
			// byte slice records are told about a nil argument.
			for _, forbidden := range []string{"allocated once", "not a second time"} {
				if strings.Contains(flat, forbidden) {
					t.Errorf("the entry counts allocations with %q:\n%s", forbidden, entry)
				}
			}
			empty := "a nil or empty parameter copies no byte"
			if declaration.function == "Copy" {
				empty = "an empty parameter copies no byte"
			}
			if !strings.Contains(flat, empty) {
				t.Errorf("the entry does not state the empty-input measure %q:\n%s", empty, entry)
			}
			if declaration.function == "Copy" && strings.Contains(flat, "a nil or empty parameter") {
				t.Errorf("the string entry tells a string parameter about nil:\n%s", entry)
			}
			// No clause describes a release or a collector, because the proof
			// establishes logical reachability and none of those. The record names
			// "heap" and "reclaims" only inside its own disclaimer, which the
			// assertion above holds to its wording, so those two words are not
			// scanned here.
			for _, forbidden := range []string{"releases", "released", "freed", "garbage", "collector"} {
				if strings.Contains(strings.ToLower(flat), forbidden) {
					t.Errorf("the entry makes a physical claim with %q:\n%s", forbidden, entry)
				}
			}
			// Each measure is stated once inside the entry, whatever its time bound.
			for _, label := range []string{"additional space:", "output space:", "cumulative allocation:"} {
				if count := strings.Count(entry, label); count != 1 {
					t.Errorf("%q is stated %d times inside the entry, want once:\n%s", label, count, entry)
				}
			}
		})
	}
}

// TestAnnotateCarriesAppendCloneStorageAtEveryDetail covers the declaration summary
// at each detail level. The three measures appear in field order after the time, the
// size and the conditions are stated once each, and strip restores the source.
func TestAnnotateCarriesAppendCloneStorageAtEveryDetail(t *testing.T) {
	want := "Function,Input size,Time,Additional space,Output space,Cumulative allocation,Assumptions"
	for _, detail := range []string{"summary", "blocks", "statements", "expressions", "educational"} {
		t.Run(detail, func(t *testing.T) {
			root := workspace(t, map[string]string{"demo.go": appendCloneFixture})
			path := filepath.Join(root, "demo.go")

			if _, stderr, code := execute(t, "annotate", "--detail="+detail, "demo.go"); code != exitSuccess {
				t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
			}
			annotated := readFileString(t, path)
			for _, declaration := range appendCloneDeclarations {
				block := summaryBlock(t, annotated, "// gobigo| Function: "+declaration.function+"\n")
				// The educational detail states the reason behind every supported
				// bound as a field of its own, and all four spellings are supported.
				labels := want
				if detail == "educational" {
					labels += ",Reason"
				}
				if got := fieldLabels(block); got != labels {
					t.Errorf("%s's summary states %s, want %s:\n%s", declaration.function, got, labels, block)
				}
				if !strings.Contains(block, "// gobigo| Input size: n = len("+declaration.parameter+") in bytes") {
					t.Errorf("%s's summary lacks its size:\n%s", declaration.function, block)
				}
				for _, line := range []string{
					"// gobigo| Additional space: Θ(1) (conditional)",
					"// gobigo| Output space: Θ(n) (conditional)",
					"// gobigo| Cumulative allocation: Θ(n) (conditional)",
					"// gobigo| Assumptions: append resolves to the built-in; no unchecked source shadows the predeclared",
				} {
					if !strings.Contains(block, line) {
						t.Errorf("%s's summary lacks %q:\n%s", declaration.function, line, block)
					}
				}
				if !strings.Contains(block, "// gobigo| Time: Θ(1 + n) (conditional)") {
					t.Errorf("%s's summary lacks its time bound:\n%s", declaration.function, block)
				}
				if strings.Contains(block, "Total space:") {
					t.Errorf("%s's summary states Total space:\n%s", declaration.function, block)
				}
			}
			// The guarded copy's closing return and its append call state a bound of
			// their own, so every detail that annotates inside the body carries one
			// more size and one more condition block than the two summary details.
			carriers := 4
			if detail != "summary" && detail != "blocks" {
				carriers = 5
			}
			for _, tc := range []struct {
				label string
				want  int
			}{
				{"Input size:", carriers}, {"Assumptions:", carriers}, {"Cumulative allocation:", 4},
				{"Total space:", 0}, {"Additional space:", 5}, {"Output space:", 5},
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
			if got := readFileString(t, path); got != appendCloneFixture {
				t.Errorf("stripping did not restore the source:\n%q\nwant\n%q", got, appendCloneFixture)
			}
		})
	}
}

// TestCheckIsInconclusiveForAppendCloneStorage keeps the budget command out of the
// storage fact. Every spelling of the family is conditional, so each is inconclusive
// against a constant budget and no storage label reaches the report.
func TestCheckIsInconclusiveForAppendCloneStorage(t *testing.T) {
	workspace(t, map[string]string{"demo.go": appendCloneFixture})
	stdout, stderr, code := execute(t, "check", "--max-time=constant", "demo.go")

	if code != checkInconclusive || !strings.Contains(stdout, "1 within, 0 over, 4 inconclusive") {
		t.Fatalf("check returned %d, want partial evidence and exit 3: %s %s", code, stdout, stderr)
	}
	for _, label := range []string{"additional space", "output space", "cumulative allocation", "space evidence"} {
		if strings.Contains(stdout, label) {
			t.Errorf("check reports %q:\n%s", label, stdout)
		}
	}
}
