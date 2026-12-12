package annotate

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/scanner"
	"go/token"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file validates an annotated candidate before a successful transformation is
// returned. The checks are the separate verifications of specification section 6:
// the candidate must parse, hold an executable token stream equivalent to the
// original, preserve every comment association the parser established, keep protected
// directives and build constraints intact, hold only well-formed owned annotations,
// and strip back to the original bytes exactly.
//
// A successful stripping round trip is necessary but not sufficient on its own: a
// summary that merged into a declaration's documentation would still strip back to the
// original, because the merged lines are removed with it. The association comparison
// is what proves a generated summary never became, or joined, documentation.
//
// None of these checks performs type checking, compilation, or dependency resolution,
// and none claims complete semantic equivalence or preservation of physical
// line-number observables.

// validateCandidate verifies the annotated candidate against the original and
// returns the reason it is refused, or an empty reason when it is safe to return.
// expected is the number of insertions the plan resolved, used to confirm every
// generated annotation is recognized as exactly one owned unit.
func validateCandidate(original []byte, originalFile syntax.File, candidate []byte, expected int) string {
	// 1. The candidate parses successfully.
	candidateFile := syntax.Discover([]source.Snapshot{{Path: originalFile.Path, Data: candidate}})[0]
	if !candidateFile.Complete {
		return "the annotated candidate does not parse completely, so the insertion is refused"
	}

	// 2. The executable token streams remain equivalent, including meaningful
	// semicolon insertion. Comments are excluded; generated semicolons are not.
	if !tokenStreamsEqual(original, candidate) {
		return "the annotated candidate changes the executable token stream, so the insertion is refused"
	}

	// 3, 4, 5. Developer comments and documentation associations are preserved, and
	// no generated declaration summary became or joined declaration documentation.
	if reason := associationsPreserved(originalFile, candidateFile); reason != "" {
		return reason
	}

	// 6, 7. Protected directives and cgo preambles are comment associations, already
	// covered above; the build-constraint header zone is verified to be byte-identical.
	if reason := headerZonePreserved(original, originalFile, candidate); reason != "" {
		return reason
	}

	// 8, 9. Every generated annotation is recognized by the ownership validator as
	// exactly one owned unit, and none is malformed. The ownership analysis also
	// carries the candidate's eligibility verdicts — an unresolvable comment
	// position, a malformed region, and a removal plan that would disturb a
	// protected zone or an association the parser established — so every refusal
	// reason it returns is honored here; a malformed candidate is refused through
	// the malformed-region reason.
	_, units, reason := analyze(candidate, candidateFile)
	if reason != "" {
		return reason
	}
	if len(units) != expected {
		return fmt.Sprintf("the annotated candidate holds %d owned annotation units, but the plan inserted %d, so the insertion is refused", len(units), expected)
	}

	// 10. Stripping the candidate restores the original snapshot byte-for-byte. The
	// removal plan the analysis established is applied directly, so the ownership
	// analysis runs once for the candidate instead of once here and once again
	// inside Strip. A successful round trip alone does not establish semantic
	// equivalence, which is why the checks above stand on their own.
	stripped, applied := applyRemovals(candidate, removalsFor(units))
	if !applied || !bytes.Equal(stripped, original) {
		return "stripping the annotated candidate does not restore the original bytes, so the insertion is refused"
	}

	// 11. FMT-1: an originally gofmt-clean snapshot must yield a gofmt-stable
	// candidate. This is the final safeguard for originally clean source, run once
	// per changed file after the whole plan is applied — not once per request — so a
	// placement the conservative planner rules could not rule out is still caught
	// here. The formatter is the oracle and never a source of replacement bytes: an
	// unstable candidate is refused and the original bytes are preserved.
	if reason := fmtStability(original, candidate); reason != "" {
		return reason
	}

	return ""
}

// fmtStability enforces the FMT-1 guarantee for originally gofmt-clean source. When
// the original is gofmt-stable, the candidate must be too: an annotation that makes
// the formatter rewrite the file would break the guarantee that annotating clean
// source keeps it clean. It runs the standard library's formatter as the oracle and
// never uses its output as replacement source — the refusal preserves the original
// bytes. An original the formatter would already change is outside the guarantee and
// is not checked, so such a snapshot is not refused for producing a candidate the
// formatter would also change.
func fmtStability(original, candidate []byte) string {
	if !fmtStable(original) {
		return ""
	}
	if fmtStable(candidate) {
		return ""
	}
	return "the annotated candidate is not gofmt-stable even though the original was, so it would break the FMT-1 formatting guarantee and the insertion is refused"
}

// fmtStable reports whether the standard library's formatter leaves data unchanged.
func fmtStable(data []byte) bool {
	out, err := format.Source(data)
	return err == nil && bytes.Equal(out, data)
}

// tokenStreamsEqual reports whether two snapshots hold the same executable token
// stream. Comments are excluded and source positions are ignored, but the semicolons
// the scanner inserts are retained, so a transformation that split, merged, or dropped
// a statement fails here.
//
// The two streams are compared token by token in lockstep as they are scanned, so no
// token is ever stored and no token slice is allocated: the scanner runs in mode 0 on
// both sides, and the first difference in kind or literal ends the comparison, while
// reaching both ends together proves the streams equal.
func tokenStreamsEqual(a, b []byte) bool {
	var sa, sb scanner.Scanner
	sa.Init(token.NewFileSet().AddFile("candidate.go", 1, len(a)), a,
		func(token.Position, string) {}, 0)
	sb.Init(token.NewFileSet().AddFile("candidate.go", 1, len(b)), b,
		func(token.Position, string) {}, 0)
	for {
		_, kindA, litA := sa.Scan()
		_, kindB, litB := sb.Scan()
		if kindA != kindB {
			return false
		}
		if kindA == token.EOF {
			return true
		}
		if litA != litB {
			return false
		}
	}
}

// associationsPreserved verifies that the candidate holds exactly the comment
// associations the original established: for every corresponding syntax node, the
// documentation and trailing comment the parser attaches are unchanged. Because the
// two results walk the same tree in the same pre-order, node i of the original
// corresponds to node i of the candidate; only the comment groups around each node
// may differ, and they must not.
//
// This is the check that proves a generated declaration summary never became, or
// joined, documentation: a summary merged into a declaration's Doc would change that
// node's documentation text and fail here, even though stripping the merged lines
// would still restore the original bytes.
func associationsPreserved(original, candidate syntax.File) string {
	if len(original.Nodes) != len(candidate.Nodes) {
		return "the annotated candidate changes the set of syntax nodes, so the insertion is refused"
	}
	for i := range original.Nodes {
		beforeDoc, beforeTrailing := commentGroupsOf(original.Nodes[i].Node)
		afterDoc, afterTrailing := commentGroupsOf(candidate.Nodes[i].Node)
		if !commentGroupsEqual(beforeDoc, afterDoc) {
			return "the annotated candidate changes a documentation association the parser established, so the insertion is refused"
		}
		if !commentGroupsEqual(beforeTrailing, afterTrailing) {
			return "the annotated candidate changes a trailing comment association the parser established, so the insertion is refused"
		}
	}
	return ""
}

// commentGroupsEqual reports whether two parser-retained comment groups hold the same
// comments. The groups come from two different parses, so they are compared by their
// retained text and their grouping, never by pointer identity.
func commentGroupsEqual(a, b *ast.CommentGroup) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if len(a.List) != len(b.List) {
		return false
	}
	for i := range a.List {
		if a.List[i].Text != b.List[i].Text {
			return false
		}
	}
	return true
}

// headerZonePreserved verifies that the bytes above the package clause — the protected
// build-constraint header zone — are byte-identical in the candidate. Insertions never
// occur there, so the zone is preserved exactly; the check makes that guarantee
// explicit and catches any forward-copy error that reached the header.
func headerZonePreserved(original []byte, originalFile syntax.File, candidate []byte) string {
	pkg := packageOffset(originalFile)
	if pkg <= 0 {
		return ""
	}
	if pkg > len(original) || pkg > len(candidate) {
		return "the protected file-header zone could not be compared, so the insertion is refused"
	}
	if !bytes.Equal(original[:pkg], candidate[:pkg]) {
		return "the annotated candidate changes the protected file-header zone above the package clause, so the insertion is refused"
	}
	return ""
}
