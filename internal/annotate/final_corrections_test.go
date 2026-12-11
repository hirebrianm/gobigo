package annotate_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file holds the regression tests for the M1.3A final source-preservation
// corrections. Each test reproduces a defect the independent review reported,
// with the expected result established by an oracle that never consults the
// pipeline's own output: freshly parsed comment associations for the
// preservation defects, and the source text itself for the grammar and
// classification defects.

// reasonAssociationText is the refusal a removal plan earns when it would
// change a comment association the parser established.
const reasonAssociationText = "the removal plan would change a comment association the parser established, so no byte may be removed"

// reasonProtectedText is the pinned refusal for a removal plan that would
// disturb a protected build-constraint header or directive association.
const reasonProtectedText = "the removal plan would disturb a protected build constraint or directive association"

// importCDoc returns the documentation text the parser attaches to the
// import "C" declaration, or "" when the declaration has none.
//
// The association is read from a freshly parsed file, independently of the
// pipeline, so a test can tell a detached comment group from an attached one
// without trusting any removal range the implementation computed. For a cgo
// file this is the association that decides whether a comment block serves as
// the preamble of import "C".
func importCDoc(t *testing.T, src string) string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.IMPORT {
			continue
		}
		for _, spec := range gen.Specs {
			is, ok := spec.(*ast.ImportSpec)
			if ok && is.Path.Value == `"C"` {
				if gen.Doc == nil {
					return ""
				}
				return gen.Doc.Text()
			}
		}
	}
	t.Fatalf("no import \"C\" declaration in the fixture")
	return ""
}

// rawDocText returns the documentation comment group the parser attached to the
// named function, rendered as the raw text of every comment it holds joined
// together, rather than the cleaned prose go/ast's Text() renders. Directive
// comments like //go:noinline survive in the raw text, so a test can verify
// the directive stayed attached to its declaration.
func rawDocText(t *testing.T, src, name string) string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != name {
			continue
		}
		if fn.Doc == nil {
			return ""
		}
		var b strings.Builder
		for _, c := range fn.Doc.List {
			b.WriteString(c.Text)
		}
		return b.String()
	}
	t.Fatalf("no function named %q in the fixture", name)
	return ""
}

// requireDiscoveryAgreesWithStrip fails the test unless Discover and Strip
// report the same eligibility for one snapshot, with the same reason, and
// Discover still reports the ownership findings the snapshot holds.
func requireDiscoveryAgreesWithStrip(t *testing.T, src string, wantEligible bool, wantReason string, wantOwned int) {
	t.Helper()
	snapshots := []source.Snapshot{snapshot(syntheticPath, src)}
	ownerships := annotate.Discover(snapshots, syntax.Discover(snapshots))
	results := annotate.Strip(snapshots, syntax.Discover(snapshots))
	if len(ownerships) != 1 || len(results) != 1 {
		t.Fatalf("chain returned %d ownerships and %d results", len(ownerships), len(results))
	}
	if ownerships[0].Eligible != wantEligible {
		t.Errorf("Discover Eligible = %v, want %v", ownerships[0].Eligible, wantEligible)
	}
	if ownerships[0].Reason != wantReason {
		t.Errorf("Discover Reason = %q, want %q", ownerships[0].Reason, wantReason)
	}
	if results[0].Ownership.Reason != wantReason {
		t.Errorf("Strip Reason = %q, want %q", results[0].Ownership.Reason, wantReason)
	}
	if got := countClass(ownerships[0].Findings, annotate.ClassOwned); got != wantOwned {
		t.Errorf("Discover owned findings = %d, want %d", got, wantOwned)
	}
}

// TestCgoPreambleAttachmentIsRefused is the regression test for the review's
// cgo reproduction, held byte for byte.
//
// The preamble comment block sits detached from import "C": a blank line, the
// annotation block, and the separator end:sep declares stand between them. The
// stripper's removal plan takes the annotation block and the separator away,
// which leaves the preamble comment directly above import "C" — and the parser
// then attaches it as the declaration's documentation, making it the cgo
// preamble it never was. Independent compilation confirms the stakes: the
// original source fails to build because C.value is unavailable, while the
// unprotected output builds. The pipeline must refuse the plan instead.
func TestCgoPreambleAttachmentIsRefused(t *testing.T) {
	const original = "package demo\n" +
		"\n" +
		"/* int value = 42; */\n" +
		"// gobigo:begin\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"import \"C\"\n" +
		"\n" +
		"var V = C.value\n"

	// The bytes a stripper without preservation validation produced: the owned
	// block and its separator are gone, leaving the preamble touching import "C".
	const buggyStripped = "package demo\n" +
		"\n" +
		"/* int value = 42; */\n" +
		"import \"C\"\n" +
		"\n" +
		"var V = C.value\n"

	// The association change is real, established by the parser alone: the
	// preamble is detached in the original and attached in the unprotected
	// output, so stripping would hand cgo a preamble the source never had.
	if got := importCDoc(t, original); got != "" {
		t.Errorf("the original's preamble must be detached from import \"C\", got doc %q", got)
	}
	if got := importCDoc(t, buggyStripped); !strings.Contains(got, "int value = 42") {
		t.Errorf("the unprotected output must attach the preamble to import \"C\", got %q", got)
	}

	p := runPass(t, original)
	requireComplete(t, p)

	// The pipeline refuses the removal plan and preserves every byte, so the
	// association the source holds is the association the file keeps.
	requireSkipped(t, p)
	if p.ownership.Reason != reasonAssociationText {
		t.Errorf("Reason = %q, want %q", p.ownership.Reason, reasonAssociationText)
	}
	requireSameTokens(t, p)

	// Ownership is still established and reported — three owned annotation
	// lines — while only the permission to modify is denied, and Discover
	// agrees with Strip on the refusal.
	if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 3 {
		t.Errorf("owned findings = %d, want 3: %v", got, p.ownership.Findings)
	}
	requireDiscoveryAgreesWithStrip(t, original, false, reasonAssociationText, 3)
}

// TestDeveloperNoteDocCreationIsRefused is the regression test for the review's
// documentation reproduction, completed with a package clause so the fixture
// parses.
//
// The developer note shares its comment group with the annotation block, and a
// blank line — the one end:sep declares and the bytes confirm — separates the
// group from func F. Stripping the block and the separator leaves the note
// directly above the declaration, creating a documentation association that
// did not previously exist. The pipeline must refuse the plan instead.
func TestDeveloperNoteDocCreationIsRefused(t *testing.T) {
	const original = "package demo\n" +
		"\n" +
		"// developer note\n" +
		"// gobigo:begin\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo:end:sep\n" +
		"\n" +
		"func F() {}\n"

	const buggyStripped = "package demo\n" +
		"\n" +
		"// developer note\n" +
		"func F() {}\n"

	// The association change is real: the note documents nothing in the
	// original and documents F in the unprotected output.
	if got := docOf(t, original, "F"); got != "" {
		t.Errorf("F must hold no documentation in the original, got %q", got)
	}
	if got := docOf(t, buggyStripped, "F"); !strings.Contains(got, "developer note") {
		t.Errorf("the unprotected output must attach the note to F, got %q", got)
	}

	p := runPass(t, original)
	requireComplete(t, p)
	requireSkipped(t, p)
	if p.ownership.Reason != reasonAssociationText {
		t.Errorf("Reason = %q, want %q", p.ownership.Reason, reasonAssociationText)
	}
	requireSameTokens(t, p)
	requireDiscoveryAgreesWithStrip(t, original, false, reasonAssociationText, 3)
}

// TestDirectiveBlockCommentAnnotationIsRefused is the regression test for the
// review's directive reproduction: a compiler directive followed by an ordinary
// multi-line block comment and then an annotation.
//
// The old raw-text scan stopped its directive zone at the block comment's first
// line, because a "/*" line carries no "//" prefix, and let the annotation
// inside the directive's attached association be removed. The parser holds the
// whole run as one comment group attached to func F, and that association is
// authoritative: the annotation sits inside the directive's protected zone, so
// the removal plan is refused.
func TestDirectiveBlockCommentAnnotationIsRefused(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"//go:noinline\n" +
		"/* a developer block comment\n" +
		"spanning two lines */\n" +
		"// gobigo Time: Θ(1)\n" +
		"func F() {}\n"

	// The oracle: the parser holds the directive, the block comment, and the
	// annotation as one group documented on F, so the annotation is inside the
	// directive's attached association. The raw text is used because go/ast's
	// Text() drops directive comments.
	doc := rawDocText(t, src, "F")
	if !strings.Contains(doc, "go:noinline") || !strings.Contains(doc, "gobigo") || !strings.Contains(doc, "spanning two lines") {
		t.Fatalf("the parser must hold the directive, the block comment, and the annotation in one doc group, got %q", doc)
	}

	p := runPass(t, src)
	requireComplete(t, p)
	requireSkipped(t, p)
	if p.ownership.Reason != reasonProtectedText {
		t.Errorf("Reason = %q, want %q", p.ownership.Reason, reasonProtectedText)
	}
	requireSameTokens(t, p)
	requireDiscoveryAgreesWithStrip(t, src, false, reasonProtectedText, 1)
}

// TestLegitimateStrippingAroundProtectedConstructs verifies that the
// preservation safeguards do not turn into a blanket refusal: a file holding a
// cgo import, compiler directives, developer documentation, and a build
// constraint is still stripped wherever the removal plan disturbs nothing the
// parser established.
func TestLegitimateStrippingAroundProtectedConstructs(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
		// oracle names the parser-established association the stripped bytes
		// must preserve, checked against want by the test body.
		oracle func(t *testing.T, stripped string)
	}{
		{
			name: "an attached cgo preamble and an annotation above another function",
			src: "package demo\n" +
				"\n" +
				"/* int value = 42; */\n" +
				"import \"C\"\n" +
				"\n" +
				"// gobigo Time: Θ(1)\n" +
				"func F() int { return 42 }\n",
			want: "package demo\n" +
				"\n" +
				"/* int value = 42; */\n" +
				"import \"C\"\n" +
				"\n" +
				"func F() int { return 42 }\n",
			oracle: func(t *testing.T, stripped string) {
				t.Helper()
				if got := importCDoc(t, stripped); !strings.Contains(got, "int value = 42") {
					t.Errorf("the preamble must stay attached to import \"C\", got %q", got)
				}
			},
		},
		{
			name: "a detached cgo preamble and an annotation above another function",
			src: "package demo\n" +
				"\n" +
				"/* int value = 42; */\n" +
				"\n" +
				"import \"C\"\n" +
				"\n" +
				"// gobigo Time: Θ(1)\n" +
				"func F() int { return 42 }\n",
			want: "package demo\n" +
				"\n" +
				"/* int value = 42; */\n" +
				"\n" +
				"import \"C\"\n" +
				"\n" +
				"func F() int { return 42 }\n",
			oracle: func(t *testing.T, stripped string) {
				t.Helper()
				// The preamble was never attached, and stripping must not
				// attach it: import "C" holds no documentation before or after.
				if got := importCDoc(t, stripped); got != "" {
					t.Errorf("the detached preamble must stay detached, got doc %q", got)
				}
			},
		},
		{
			name: "an annotation above a compiler directive",
			src: "package demo\n" +
				"\n" +
				"// gobigo Time: Θ(1)\n" +
				"//go:noinline\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"//go:noinline\n" +
				"func F() {}\n",
			oracle: func(t *testing.T, stripped string) {
				t.Helper()
				if got := rawDocText(t, stripped, "F"); !strings.Contains(got, "go:noinline") {
					t.Errorf("the directive must stay attached to F, got %q", got)
				}
			},
		},
		{
			name: "an annotation inside a developer documentation group",
			src: "package demo\n" +
				"\n" +
				"// F does the work.\n" +
				"// gobigo Time: Θ(1)\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"// F does the work.\n" +
				"func F() {}\n",
			oracle: func(t *testing.T, stripped string) {
				t.Helper()
				if got := docOf(t, stripped, "F"); !strings.Contains(got, "F does the work") {
					t.Errorf("the documentation comment must stay attached to F, got %q", got)
				}
			},
		},
		{
			name: "a build constraint, a cgo preamble, a directive, and documentation in one file",
			src: "//go:build linux\n" +
				"\n" +
				"package demo\n" +
				"\n" +
				"/* int value = 42; */\n" +
				"import \"C\"\n" +
				"\n" +
				"//go:noinline\n" +
				"func G() int { return 42 }\n" +
				"\n" +
				"// F does the work.\n" +
				"// gobigo Time: Θ(1)\n" +
				"func F() int { return 42 }\n",
			want: "//go:build linux\n" +
				"\n" +
				"package demo\n" +
				"\n" +
				"/* int value = 42; */\n" +
				"import \"C\"\n" +
				"\n" +
				"//go:noinline\n" +
				"func G() int { return 42 }\n" +
				"\n" +
				"// F does the work.\n" +
				"func F() int { return 42 }\n",
			oracle: func(t *testing.T, stripped string) {
				t.Helper()
				if got := importCDoc(t, stripped); !strings.Contains(got, "int value = 42") {
					t.Errorf("the preamble must stay attached to import \"C\", got %q", got)
				}
				if got := rawDocText(t, stripped, "G"); !strings.Contains(got, "go:noinline") {
					t.Errorf("the directive must stay attached to G, got %q", got)
				}
				if got := docOf(t, stripped, "F"); !strings.Contains(got, "F does the work") {
					t.Errorf("the documentation comment must stay attached to F, got %q", got)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, tt.src)
			requireComplete(t, p)
			requireStripped(t, p, tt.want)
			requireSameTokens(t, p)
			requireValidRemovals(t, p)
			requireOnlyAnnotationLinesRemoved(t, p)
			// The oracle re-parses the expected bytes independently and checks
			// the associations the source holds.
			tt.oracle(t, tt.want)
		})
	}
}

// TestCompactFieldValuesAreValidatedIndividually is the regression test for the
// review's compact grammar reproduction. The overall payload whitespace check
// passed both lines, but each individual field value failed the contract: the
// first carried a tab where the value should start, the second a trailing space
// the split on " | " left on the first value. Neither is owned; both are
// preserved near-misses.
func TestCompactFieldValuesAreValidatedIndividually(t *testing.T) {
	tests := []struct {
		name string
		line string
	}{
		{
			name: "a field value carrying leading whitespace",
			line: "// gobigo Time: \t | Additional space: Θ(1)",
		},
		{
			name: "a field value carrying trailing whitespace",
			line: "// gobigo Time: Θ(1)  | Additional space: Θ(1)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, "package demo\n\n"+tt.line+"\nfunc F() {}\n")
			requireComplete(t, p)
			if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
				t.Errorf("owned findings = %d, want 0: %v", got, p.ownership.Findings)
			}
			if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 1 {
				t.Errorf("near-miss findings = %d, want 1: %v", got, p.ownership.Findings)
			}
			if !p.ownership.Eligible {
				t.Errorf("snapshot is ineligible on a near-miss alone: %s", p.ownership.Reason)
			}
			requireUnchanged(t, p, annotate.OutcomeUnchanged)
		})
	}
}

// TestInvalidFieldValuesInsideBlocksAreMalformed verifies the block side of the
// per-field contract: a field line whose value carries whitespace the contract
// rejects is not one of the block's own lines, so the block is malformed and
// the whole file is refused.
func TestInvalidFieldValuesInsideBlocksAreMalformed(t *testing.T) {
	tests := []struct {
		name string
		line string
	}{
		{
			name: "a field value carrying a leading tab",
			line: "// gobigo| Time: \tΘ(1)",
		},
		{
			name: "a field value carrying trailing whitespace",
			line: "// gobigo| Time: Θ(1) ",
		},
		{
			name: "a field with an empty value",
			line: "// gobigo| Time:",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, "package demo\n\n// gobigo:begin\n"+tt.line+"\n// gobigo:end\n\nfunc F() {}\n")
			requireComplete(t, p)
			if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
				t.Errorf("owned findings = %d, want 0: %v", got, p.ownership.Findings)
			}
			if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got == 0 {
				t.Error("no malformed finding for an invalid field inside a block")
			}
			requireSkipped(t, p)
			requireSameTokens(t, p)
		})
	}
}

// TestBareFieldAndContinuationMarkersAreMalformed is the regression test for
// the review's marker rule: a recognized standalone field or continuation
// marker is malformed outside a valid block even when its payload is absent or
// whitespace-only, because the marker itself states a block form and a line
// carrying it with no owning block is a structural defect.
func TestBareFieldAndContinuationMarkersAreMalformed(t *testing.T) {
	lines := []string{
		"// gobigo|",
		"// gobigo+",
		"// gobigo|   ",
		"// gobigo+  ",
		"// gobigo| ",
		"// gobigo+ ",
		"// gobigo| Time:",
	}

	for _, line := range lines {
		t.Run(line, func(t *testing.T) {
			p := runPass(t, "package demo\n\n"+line+"\nfunc F() {}\n")
			requireComplete(t, p)
			if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 1 {
				t.Errorf("malformed findings = %d, want 1: %v", got, p.ownership.Findings)
			}
			if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
				t.Errorf("owned findings = %d, want 0", got)
			}
			if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 0 {
				t.Errorf("near-miss findings = %d, want 0", got)
			}
			// The whole file is refused: a malformed marker states a structural
			// defect, and a malformed file is never stripped partially.
			requireSkipped(t, p)
			requireSameTokens(t, p)
		})
	}
}

// TestUnsupportedMarkerFormsRemainNearMisses verifies the boundary of the
// marker rule: a marker form the grammar does not recognize — no space between
// the marker and its payload — states no version-1 line form and stays a
// preserved near-miss, never malformed.
func TestUnsupportedMarkerFormsRemainNearMisses(t *testing.T) {
	lines := []string{
		"// gobigo|Time: Θ(1)",
		"// gobigo+prose",
		"// gobigo2:begin",
		"// gobigo:beginning",
	}

	for _, line := range lines {
		t.Run(line, func(t *testing.T) {
			p := runPass(t, "package demo\n\n"+line+"\nfunc F() {}\n")
			requireComplete(t, p)
			if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 1 {
				t.Errorf("near-miss findings = %d, want 1: %v", got, p.ownership.Findings)
			}
			if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 0 {
				t.Errorf("malformed findings = %d, want 0", got)
			}
			if !p.ownership.Eligible {
				t.Errorf("snapshot is ineligible on a near-miss alone: %s", p.ownership.Reason)
			}
			requireUnchanged(t, p, annotate.OutcomeUnchanged)
		})
	}
}

// TestMalformedRegionDoesNotResumeDiscovery is the regression test for the
// review's nested-block reproduction. The outer block is invalidated by the
// foreign developer note, and the old implementation abandoned the outer block
// there and resumed ordinary discovery at the nested begin marker, which
// classified the nested block as owned. Discovery must never resume inside an
// unresolved malformed block: the region runs conservatively to the end of the
// file, and no annotation-like line inside it receives an owned classification.
func TestMalformedRegionDoesNotResumeDiscovery(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// developer note\n" +
		"// gobigo:begin\n" +
		"// gobigo| Time: Θ(1)\n" +
		"// gobigo:end\n" +
		"// gobigo:end\n" +
		"\n" +
		"func F() {}\n"

	p := runPass(t, src)
	requireComplete(t, p)

	// No owned classification anywhere: the nested block is inside the
	// unresolved malformed region, and a malformed region never carries a
	// falsely owned finding.
	if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
		t.Errorf("owned findings = %d, want 0: %v", got, findingsOf(p.ownership.Findings, annotate.ClassOwned))
	}
	// Every annotation-like line of the region is classified exactly once, in
	// physical source order: the two begin markers, the field, and the two end
	// markers. The developer note is an ordinary comment, but it is the line
	// that invalidates the block, and it is reported once with its reason —
	// six malformed findings in all, and no line reported twice.
	if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 6 {
		t.Errorf("malformed findings = %d, want 6: %v", got, p.ownership.Findings)
	}
	requireFindingsOrderedAndUnique(t, p.ownership.Findings)
	requireSkipped(t, p)
	requireSameTokens(t, p)
}

// TestMalformedRegionSwallowsLaterAnnotations verifies the conservative extent
// of an unresolved malformed block: a complete valid annotation after the
// failed block is classified as part of the malformed region rather than owned,
// because nothing after the failed begin marker can be trusted to sit outside
// the unresolved block structure.
func TestMalformedRegionSwallowsLaterAnnotations(t *testing.T) {
	const src = "package demo\n" +
		"\n" +
		"// gobigo:begin\n" +
		"// developer note\n" +
		"// gobigo:end\n" +
		"\n" +
		"// gobigo Time: Θ(1)\n" +
		"func F() {}\n"

	p := runPass(t, src)
	requireComplete(t, p)
	if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
		t.Errorf("owned findings = %d, want 0: %v", got, findingsOf(p.ownership.Findings, annotate.ClassOwned))
	}
	// The begin marker, the invalidating developer note (reported once with
	// its reason), the end marker, and the compact annotation are each
	// classified exactly once, in source order, and all four are malformed.
	if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 4 {
		t.Errorf("malformed findings = %d, want 4 (begin, the failed line, end, compact): %v",
			got, p.ownership.Findings)
	}
	requireFindingsOrderedAndUnique(t, p.ownership.Findings)
	requireSkipped(t, p)
	requireSameTokens(t, p)
}
