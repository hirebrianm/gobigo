package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// These fixtures are the shape the direct call rule closes, split across files so
// that only package context can join them: Use calls Mid, Mid folds its own
// parameter and returns one call of Fold, and Fold is an unsigned word transform
// over its own parameter. The gates that refuse a callee are covered declaration
// by declaration in internal/analysis/word_transform_test.go, so every fixture
// here stays minimal and every assertion is about the caller the analysis never
// edits: the verdict and exit code its own report states, and what happens to
// them when a file the proof depends on stops being proved.

const (
	callerSource    = "package p\n\nfunc Use(x uint32) uint32 { return Mid(x) }\n"
	middleSource    = "package p\n\nfunc Mid(x uint32) uint32 { x = x ^ 1; return Fold(x) }\n"
	transformSource = "package p\n\nfunc Fold(x uint32) uint32 { x = x >> 1; return x }\n"
)

// wantFinding is one declaration's expected outcome in a check report. A reason
// is required for an inconclusive verdict and ignored otherwise.
type wantFinding struct {
	file, name string
	line       int
	verdict    string
	reason     string
}

// requireFindings asserts the wanted outcomes and nothing else: one finding per
// entry, an established constant bound with no reason for a pass, and no bound at
// all for an inconclusive one. A caller checks the report's own type gaps beside
// it, so a verdict that rests on a checker cannot pass for one that rests on the
// rules.
func requireFindings(t *testing.T, doc checkreport.Report, want ...wantFinding) {
	t.Helper()
	if len(doc.Findings) != len(want) {
		t.Fatalf("findings = %+v, want %d entries", doc.Findings, len(want))
	}
	for _, entry := range want {
		var found *checkreport.Finding
		for i := range doc.Findings {
			if doc.Findings[i].File == entry.file && doc.Findings[i].Name == entry.name {
				found = &doc.Findings[i]
			}
		}
		if found == nil {
			t.Errorf("%s: no finding for %s, want one at line %d", entry.file, entry.name, entry.line)
			continue
		}
		if found.Line != entry.line {
			t.Errorf("%s: reported at line %d, want %d", entry.name, found.Line, entry.line)
		}
		switch entry.verdict {
		case "within":
			if found.Verdict != "within" || found.Time.Kind != "theta" ||
				found.Time.Growth != "constant" || found.Time.Expression != "1" ||
				found.Time.Certainty != "established" || found.Reason != "" {
				t.Errorf("%s: %+v, want an established Θ(1) within the budget", entry.name, *found)
			}
		case "inconclusive":
			if found.Verdict != "inconclusive" || found.Time.Kind != "unknown" ||
				found.Time.Growth != "unknown" || found.Time.Certainty != "unknown" ||
				len(found.Time.Dimensions) != 0 || len(found.Time.Assumptions) != 0 ||
				len(found.Time.Evidence) != 0 {
				t.Errorf("%s: %+v, want a declaration with no bound at all", entry.name, *found)
			}
			if !strings.Contains(found.Reason, entry.reason) {
				t.Errorf("%s: reason %q does not state %q", entry.name, found.Reason, entry.reason)
			}
		default:
			t.Fatalf("fixture asks for verdict %q, which no verdict takes", entry.verdict)
		}
	}
}

// TestCheckJSONCallerFollowsTheCalleeProof compares the caller's own verdict with
// and without package context, then takes the proof away from one downstream file.
//
// Reasoning: analyzed alone, use.go declares no Mid, so the call has no callee
// for the analysis to read, the file carries a type gap and nothing is decided;
// the exit code is the inconclusive one. Read as a package, the same unchanged
// file resolves the call to the object mid.go declares, that declaration is an
// unsigned word transform, Mid's own bound follows and the caller is within the
// constant budget, so the run passes and only the selected file is assessed. The
// last half rewrites fold.go alone: a branch and a store into package storage
// each leave the transform gate, so Mid loses its proof and the unchanged caller
// loses its bound with it, while the two files the check never touches keep
// their bytes and the report still states the callee it can see.
func TestCheckJSONCallerFollowsTheCalleeProof(t *testing.T) {
	root := workspace(t, map[string]string{
		"use.go":  callerSource,
		"mid.go":  middleSource,
		"fold.go": transformSource,
	})
	before := snapshotTree(t, root)
	callerLine := lineOf(t, callerSource, "func Use(")

	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "use.go")
	if code != checkInconclusive || stderr == "" {
		t.Fatalf("isolated: exit %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if doc.Schema != checkreport.Schema || doc.Mode != "file" || doc.Budget != "constant" ||
		doc.Outcome != "inconclusive" || doc.TypeGaps != 1 {
		t.Errorf("schema/mode/budget/outcome/type_gaps = %q/%q/%q/%q/%d",
			doc.Schema, doc.Mode, doc.Budget, doc.Outcome, doc.TypeGaps)
	}
	if doc.Counts != (checkreport.Counts{Evaluated: 1, Inconclusive: 1, Unknown: 1}) {
		t.Errorf("counts = %+v", doc.Counts)
	}
	if len(doc.Files) != 1 || !doc.Files[0].Selected || !doc.Files[0].TypeGap {
		t.Errorf("files = %+v, want the selected file alone and its gap", doc.Files)
	}
	requireFindings(t, doc, wantFinding{"use.go", "func Use", callerLine, "inconclusive",
		"the cost of a call belongs to its callee, which this analysis does not read"})

	stdout, stderr, code = execute(t, "check", "--json", "--package", "--max-time="+budgetToken, "use.go")
	if code != exitSuccess || stderr != "" {
		t.Fatalf("package: exit %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	doc = decodeCheckJSON(t, stdout)
	if doc.Mode != "package" || doc.Outcome != "pass" || doc.TypeGaps != 0 {
		t.Errorf("mode/outcome/type_gaps = %q/%q/%d", doc.Mode, doc.Outcome, doc.TypeGaps)
	}
	if doc.Counts != (checkreport.Counts{Evaluated: 1, Within: 1, Established: 1}) {
		t.Errorf("counts = %+v", doc.Counts)
	}
	files := filesByPath(doc)
	if len(doc.Files) != 3 || !files["use.go"].Selected || files["mid.go"].Selected ||
		files["fold.go"].Selected {
		t.Fatalf("files = %+v, want the selected caller and its two context files", doc.Files)
	}
	requireFindings(t, doc, wantFinding{"use.go", "func Use", callerLine, "within", ""})

	// The explanation names the object the package resolves the call to, which is
	// the fact the JSON verdict above rests on and the one an isolated run lacks.
	details, _, code := execute(t, "explain", "--package", "use.go")
	if code != exitSuccess {
		t.Fatalf("explain: exit %d", code)
	}
	if flat := flatten(details); !strings.Contains(flat, "call of the unsigned word transform Mid") ||
		!strings.Contains(flat, "a function object the package declares as Mid") {
		t.Errorf("explain does not name the resolved callee:\n%s", details)
	}
	requireTreeUnchanged(t, root, before)

	// Only fold.go changes from here. Each body keeps the file well typed and the
	// caller's line identical, so the only fact that moves is Fold's proof.
	for _, body := range []string{
		"package p\n\nfunc Fold(x uint32) uint32 { x = x >> 1; if x == 0 { return 0 }; return x }\n",
		"package p\n\nvar shared uint32\n\nfunc Fold(x uint32) uint32 { shared = x; x = x >> 1; return x }\n",
	} {
		write(t, filepath.Join(root, "fold.go"), body)
		stdout, stderr, code := execute(t, "check", "--json", "--package", "--max-time="+budgetToken, "use.go")
		if code != checkInconclusive || stderr != "" {
			t.Errorf("%q: exit %d, want %d (stderr %q)", body, code, checkInconclusive, stderr)
			continue
		}
		doc := decodeCheckJSON(t, stdout)
		if doc.Outcome != "inconclusive" || doc.TypeGaps != 0 {
			t.Errorf("%q: outcome = %q, type_gaps = %d, want inconclusive with no gap",
				body, doc.Outcome, doc.TypeGaps)
		}
		requireFindings(t, doc, wantFinding{"use.go", "func Use", callerLine, "inconclusive",
			"the package declares it, but its declaration is not a scalar leaf"})
	}
	// The check is read-only, so the caller and the middle helper keep their bytes.
	for name, source := range map[string]string{"use.go": callerSource, "mid.go": middleSource} {
		data, err := os.ReadFile(filepath.Join(root, name)) // #nosec G304 -- reading the test's own tree is the point of the check.
		if err != nil || string(data) != source {
			t.Errorf("%s did not keep its bytes: %v", name, err)
		}
	}
}

// TestCheckJSONASpelledAlikeCalleeKeepsItsOwnProof covers calls that spell a
// proved transform's name and are not that call.
//
// Reasoning: the rule resolves a Go object and never a name, so each arm keeps
// the transform proved while the caller decides nothing. A cycle across files
// leaves every member unproved, the caller among them, because the chain reaches
// a declaration it is already proving. A function-typed parameter named Fold
// shadows the package object, so the call resolves to the parameter, whose cost
// the analysis does not read, and the package-level transform keeps its own bound
// beside it. An interface call through a method named Fold is dynamic dispatch
// the rule does not resolve to a supported operation, and the same-spelled free
// function keeps its own bound. A selector call names the method word.Fold,
// which the method rule proves on its own; neither that bound nor the same-spelled
// free function's reaches the caller through the selector. No arm reports a type
// gap, so every refusal is the rule's.
func TestCheckJSONASpelledAlikeCalleeKeepsItsOwnProof(t *testing.T) {
	const foldCaller = "package p\n\nfunc Use(x uint32) uint32 { return Fold(x) }\n"
	const cycling = "package p\n\nfunc Fold(x uint32) uint32 { x = x ^ 1; return Partner(x) }\n"
	const partner = "package p\n\nfunc Partner(x uint32) uint32 { x = x >> 1; return Fold(x) }\n"
	const shadowing = "package p\n\nfunc Use(Fold func(uint32) uint32, x uint32) uint32 { return Fold(x) }\n"
	const dispatch = "package p\n\nfunc Use(w interface{ Fold(uint32) uint32 }, x uint32) uint32 { return w.Fold(x) }\n"
	const method = "package p\n\ntype word uint32\n\nfunc (w word) Fold(x word) word { x = x >> 1; return x }\n"
	const selector = "package p\n\nfunc Use(w word) word { return w.Fold(w) }\n"
	for _, tc := range []struct {
		name    string
		files   map[string]string
		targets []string
		want    []wantFinding
	}{
		{
			name:    "a cycle across files",
			files:   map[string]string{"use.go": foldCaller, "fold.go": cycling, "partner.go": partner},
			targets: []string{"use.go", "fold.go", "partner.go"},
			want: []wantFinding{
				{"use.go", "func Use", lineOf(t, foldCaller, "func Use("), "inconclusive", "the call to Fold is not a supported operation"},
				{"fold.go", "func Fold", lineOf(t, cycling, "func Fold("), "inconclusive", "the call to Partner is not a supported operation"},
				{"partner.go", "func Partner", lineOf(t, partner, "func Partner("), "inconclusive", "the call to Fold is not a supported operation"},
			},
		},
		{
			name:    "a function-typed parameter that shadows the transform",
			files:   map[string]string{"use.go": shadowing, "fold.go": transformSource},
			targets: []string{"use.go", "fold.go"},
			want: []wantFinding{
				{"use.go", "func Use", lineOf(t, shadowing, "func Use("), "inconclusive", "call to Fold is not a supported operation"},
				{"fold.go", "func Fold", lineOf(t, transformSource, "func Fold("), "within", ""},
			},
		},
		{
			name:    "a dynamic dispatch through a same-spelled method",
			files:   map[string]string{"use.go": dispatch, "fold.go": transformSource},
			targets: []string{"use.go", "fold.go"},
			want: []wantFinding{
				{"use.go", "func Use", lineOf(t, dispatch, "func Use("), "inconclusive", "call through Fold is not resolved to a supported operation"},
				{"fold.go", "func Fold", lineOf(t, transformSource, "func Fold("), "within", ""},
			},
		},
		{
			name: "a method beside a same-spelled transform",
			files: map[string]string{
				"use.go": selector, "method.go": method, "fold.go": transformSource,
			},
			targets: []string{"use.go", "method.go", "fold.go"},
			want: []wantFinding{
				{"use.go", "func Use", lineOf(t, selector, "func Use("), "inconclusive", "the call to word.Fold is not a supported operation"},
				{"method.go", "func (word) Fold", lineOf(t, method, "func (w word) Fold("), "within", ""},
				{"fold.go", "func Fold", lineOf(t, transformSource, "func Fold("), "within", ""},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := workspace(t, tc.files)
			before := snapshotTree(t, root)
			stdout, stderr, code := execute(t, append([]string{"check", "--json", "--package", "--max-time=" + budgetToken}, tc.targets...)...)
			if code != checkInconclusive || stderr != "" {
				t.Fatalf("exit %d, want %d (stderr %q)", code, checkInconclusive, stderr)
			}
			doc := decodeCheckJSON(t, stdout)
			var inconclusive, established int
			for _, entry := range tc.want {
				if entry.verdict == "inconclusive" {
					inconclusive++
					continue
				}
				established++
			}
			// The run cannot pass while one caller decides nothing, and the tallies
			// must agree with the findings the caller spells out below.
			if doc.Outcome != "inconclusive" || doc.TypeGaps != 0 ||
				doc.Counts.Inconclusive != inconclusive || doc.Counts.Established != established {
				t.Errorf("outcome = %q, type_gaps = %d, counts = %+v, want an inconclusive run with no gap "+
					"and %d inconclusive and %d established declarations",
					doc.Outcome, doc.TypeGaps, doc.Counts, inconclusive, established)
			}
			requireFindings(t, doc, tc.want...)
			requireTreeUnchanged(t, root, before)
		})
	}
}
