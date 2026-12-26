package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// These tests read evidence at the public CLI: a proof a callback costs, a
// statement a directive leaves inside a partially excluded declaration, and a
// getter's storage measures carried through a CRLF file's annotation lifecycle.
//
// pointerScalarInit is the pointer-initialized scalar form: one store through the
// pointer parameter and one return of the converted pointer, which the constant
// budget proves within. pointerScalarInitWithCallback is the same declaration once
// a real callback runs before the store, so its body is no longer those two
// statements.
const pointerScalarInit = `package demo

type Count int

// Init stores n through out and returns the converted pointer.
func Init(n int, out *int) *Count {
	*out = n
	return (*Count)(out)
}
`

// TestProtectedCompareStatesALostPointerScalarProof covers what --protect-proven
// says when the baseline's one proof is this form and the next revision costs it a
// callback: the comparison is inconclusive, stating neither a pass, which would
// claim the proof survived, nor a violation, which nothing proves.
func TestProtectedCompareStatesALostPointerScalarProof(t *testing.T) {
	const pointerScalarInitWithCallback = `package demo

type Count int

// Init runs the callback, stores n through out and returns the pointer.
func Init(f func(), n int, out *int) *Count {
	f()
	*out = n
	return (*Count)(out)
}
`
	root := workspace(t, map[string]string{"demo.go": pointerScalarInit})
	proved, callback := revision(t, root, "proved.json", "demo.go", pointerScalarInit),
		revision(t, root, "callback.json", "demo.go", pointerScalarInitWithCallback)
	if proved != exitSuccess || callback != checkInconclusive {
		t.Fatalf("report exits = %d and %d, want %d and %d", proved, callback, exitSuccess, checkInconclusive)
	}

	// The two saved reports carry the proof and its loss, which the exit statuses
	// alone do not: a report that dropped the declaration would exit the same way.
	before, after := decodeCheckJSON(t, readReport(t, root, "proved.json")),
		decodeCheckJSON(t, readReport(t, root, "callback.json"))
	if len(before.Findings) != 1 || before.Findings[0].Name != "func Init" ||
		before.Findings[0].Verdict != "within" || before.Findings[0].Time.Growth != "constant" {
		t.Errorf("baseline Init = %+v, want exactly one within/constant finding", before.Findings)
	}
	if len(after.Findings) != 1 || after.Findings[0].Name != "func Init" ||
		after.Findings[0].Verdict != "inconclusive" || after.Findings[0].Time.Growth != "unknown" {
		t.Errorf("callback Init = %+v, want exactly one inconclusive/unknown finding", after.Findings)
	}

	stdout, stderr, code := execute(t, "compare", "--protect-proven", "proved.json", "callback.json")
	if code != checkInconclusive {
		t.Fatalf("compare --protect-proven: code = %d, want %d (stderr %q)", code, checkInconclusive, stderr)
	}
	if flat := flatten(stdout); !strings.Contains(flat, "0 of 1 baseline proofs retained, 1 lost") {
		t.Errorf("the comparison does not state the loss:\n%s", stdout)
	}
}

// codeWithCallback is a declaration a statement directive excludes one statement of,
// whose remaining statement returns a source-fixed string literal.
const codeWithCallback = `package demo

// Code reports a code after a callback.
func Code(f func()) string {
	//gobigo:skip-check callback excluded
	f()
	return "ok"
}
`

// TestPartialDeclarationAssessesTheStringReturnAlone covers the statement evidence a
// literal return carries inside a declaration the check assesses only partially: the
// excluded call leaves the return assessed within on the strength of the literal,
// while the declaration's own time stays unknown and no finding certifies it.
func TestPartialDeclarationAssessesTheStringReturnAlone(t *testing.T) {
	workspace(t, map[string]string{"demo.go": codeWithCallback})

	stdout, stderr, code := execute(t, "check", "--json", "--max-time="+budgetToken, "demo.go")
	if code != exitSuccess {
		t.Fatalf("check --json: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	doc := decodeCheckJSON(t, stdout)
	if len(doc.Findings) != 0 || doc.Counts.Evaluated != 0 || doc.Counts.Within != 0 {
		t.Errorf("the excluded declaration was certified: findings = %+v, counts = %+v", doc.Findings, doc.Counts)
	}
	if len(doc.Partial) != 1 {
		t.Fatalf("partial = %+v, want one entry", doc.Partial)
	}
	entry := doc.Partial[0]
	if entry.Name != "func Code" || entry.Time.Growth != "unknown" {
		t.Errorf("partial entry = %+v, want the declaration's own time unknown", entry)
	}
	if len(entry.Excluded) != 1 || entry.Excluded[0].Line != lineOf(t, codeWithCallback, "\tf()\n") {
		t.Errorf("excluded = %+v, want the callback line", entry.Excluded)
	}
	if len(entry.Assessed) != 1 || entry.Assessed[0].Line != lineOf(t, codeWithCallback, `return "ok"`) ||
		entry.Assessed[0].Verdict != "within" {
		t.Errorf("assessed = %+v, want the one return within the budget", entry.Assessed)
	}
}

// recordGetter is the direct string field getter over a named pointer receiver,
// exercised as a Windows-authored file with CRLF breaks throughout.
const recordGetter = `package demo

// Record is a record.
type Record struct {
	name string
}

// Name reports the record name.
func (r *Record) Name() string {
	return r.name
}
`

// TestStringGetterCarriesItsSpaceThroughARefreshAndStrip covers the getter's two
// storage measures at the CLI and the byte-exactness an annotation lifecycle owes a
// CRLF file: the receiver's pointer frame and the descriptor copied into the result
// are both stated for the getter and by nothing else, the method's educational block
// carries the same measures, an unchanged source refreshes to the same bytes with
// every break still CRLF, and strip hands the source back byte for byte.
func TestStringGetterCarriesItsSpaceThroughARefreshAndStrip(t *testing.T) {
	recordCRLF := strings.ReplaceAll(recordGetter, "\n", "\r\n")
	root := workspace(t, map[string]string{"record.go": recordCRLF})
	path := filepath.Join(root, "record.go")

	stdout, stderr, code := execute(t, "explain", "record.go")
	if code != exitSuccess {
		t.Fatalf("explain: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	entry := flatten(entryOf(t, stdout, "func (*Record) Name,"))
	for _, want := range []string{
		"additional space: Θ(1) per invocation",
		"output space: Θ(1) per invocation",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the entry does not state %q:\n%s", want, entry)
		}
	}
	// Both measures belong to the getter alone.
	for _, label := range []string{"additional space:", "output space:"} {
		if count := strings.Count(stdout, label); count != 1 {
			t.Errorf("%q is stated %d times over the file, want once:\n%s", label, count, stdout)
		}
	}

	if _, stderr, code = execute(t, "annotate", "--detail=educational", "record.go"); code != exitSuccess {
		t.Fatalf("annotate: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	annotated := readFileString(t, path)
	breaks, pairs := strings.Count(annotated, "\n"), strings.Count(annotated, "\r\n")
	if pairs != breaks {
		t.Errorf("annotate left %d bare line breaks among %d, want every break to stay CRLF",
			breaks-pairs, breaks)
	}
	if !strings.Contains(annotated, "// Name reports the record name.") {
		t.Errorf("annotate dropped the human doc comment:\n%s", annotated)
	}
	block := summaryBlock(t, strings.ReplaceAll(annotated, "\r\n", "\n"), "// gobigo| Method: Name\n")
	for _, want := range []string{"Time: Θ(1)", "Additional space: Θ(1)", "Output space: Θ(1)"} {
		if !strings.Contains(block, want) {
			t.Errorf("the method's block does not state %q:\n%s", want, block)
		}
	}

	// An unchanged source refreshes to the same bytes, and strip hands the source
	// back down to its CRLF breaks and its doc comments.
	_, refreshed, code := execute(t, "annotate", "--detail=educational", "record.go")
	if code != exitSuccess || !strings.Contains(refreshed, "record.go: unchanged") {
		t.Fatalf("the refresh: code = %d, want %d (stderr %q)", code, exitSuccess, refreshed)
	}
	if got := readFileString(t, path); got != annotated {
		t.Errorf("the refresh rewrote the file:\n%q\nwant\n%q", got, annotated)
	}
	if _, stderr, code = execute(t, "strip", "record.go"); code != exitSuccess {
		t.Fatalf("strip: code = %d, want %d (stderr %q)", code, exitSuccess, stderr)
	}
	if got := readFileString(t, path); got != recordCRLF {
		t.Errorf("stripping did not restore the source bytes:\n%q\nwant\n%q", got, recordCRLF)
	}
}
