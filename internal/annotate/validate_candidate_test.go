package annotate

import (
	"strconv"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file is a white-box test of validateCandidate, the gate every annotated
// candidate passes before Insert returns it. It is internal because the validator and
// the refusal reasons it reports are unexported: the conservative planner rules keep
// the public Insert path from producing an invalid candidate in the first place, so the
// rejection decisions themselves are verified here rather than through a fixture the
// planner would already have skipped.
//
// Every negative case asserts the specific reason the validator reports, matched as a
// whole string. That is the point of the file: a candidate rejected by an earlier
// safeguard for an unrelated reason would satisfy a bare "was it refused?" assertion
// while leaving the intended check unexercised.
//
// The validator's steps run in a fixed order — parse, token stream, node set and comment
// associations, header zone, ownership analysis, owned-unit count, restoration,
// formatter stability — so a candidate several steps could catch is always caught by the
// earliest one. The fixtures here are therefore built so the earlier steps pass: a
// malformed candidate is written so its executable tokens are unchanged, and a header
// case so only the header bytes differ. Where a step genuinely cannot be reached through
// a legitimate fixture, that is recorded rather than papered over with an artificial
// production abstraction; see TestValidateCandidateStepReachability.
//
// The positive controls matter as much as the negatives: a validator that refused
// everything would pass every test here, so each group is paired with a case proving the
// equivalent valid transformation is accepted.

// validatorPath is the file identity these fixtures use. It is declared here rather than
// reused from the external test package, which an internal test cannot import.
const validatorPath = "/gobigo-fixture/demo.go"

// validatorSource is the minimal gofmt-clean original most negative cases mutate.
const validatorSource = "package p\n\nfunc f() {\n\tx := 1\n\t_ = x\n}\n"

// discoverValidator discovers src as an in-memory snapshot at the fixture path. The
// validator discovers the candidate's own result internally, so only the original's is
// supplied to it.
func discoverValidator(t *testing.T, src string) syntax.File {
	t.Helper()
	files := syntax.Discover([]source.Snapshot{{Path: validatorPath, Data: []byte(src)}})
	if len(files) != 1 {
		t.Fatalf("Discover returned %d files, want 1", len(files))
	}
	return files[0]
}

// requireComplete fails the test unless src parses completely. A negative case needs a
// fixture that parses, or an earlier step would be the one refusing it.
func requireComplete(t *testing.T, src string) {
	t.Helper()
	if file := discoverValidator(t, src); !file.Complete {
		t.Fatalf("the fixture does not parse completely, so an earlier step would refuse it: %v", file.Diagnostics)
	}
}

// requireTokensEquivalent fails the test unless the candidate's executable tokens match
// the original's. A candidate that changed tokens would be refused by step 2 before the
// step under test could run.
func requireTokensEquivalent(t *testing.T, original, candidate string) {
	t.Helper()
	if !tokenStreamsEqual([]byte(original), []byte(candidate)) {
		t.Fatal("the candidate's token stream differs from the original, so the token check would refuse it first")
	}
}

// requireRefused fails the test unless validateCandidate refuses original/candidate with
// exactly wantReason.
func requireRefused(t *testing.T, original, candidate string, expected int, wantReason string) {
	t.Helper()
	got := validateCandidate([]byte(original), discoverValidator(t, original), []byte(candidate), expected)
	if got != wantReason {
		t.Errorf("validateCandidate reason =\n got %q\nwant %q", got, wantReason)
	}
}

// requireAccepted fails the test unless validateCandidate accepts original/candidate.
func requireAccepted(t *testing.T, original, candidate string, expected int) {
	t.Helper()
	if got := validateCandidate([]byte(original), discoverValidator(t, original), []byte(candidate), expected); got != "" {
		t.Errorf("validateCandidate refused a valid candidate: %q", got)
	}
}

// The reasons the validator's own steps report. They are distinct from the
// ownership-analysis refusals in ownership.go and protection.go, which the validator
// honors but does not author.
const (
	wantParseRefusal       = "the annotated candidate does not parse completely, so the insertion is refused"
	wantTokenRefusal       = "the annotated candidate changes the executable token stream, so the insertion is refused"
	wantNodeSetRefusal     = "the annotated candidate changes the set of syntax nodes, so the insertion is refused"
	wantDocRefusal         = "the annotated candidate changes a documentation association the parser established, so the insertion is refused"
	wantTrailingRefusal    = "the annotated candidate changes a trailing comment association the parser established, so the insertion is refused"
	wantHeaderRefusal      = "the annotated candidate changes the protected file-header zone above the package clause, so the insertion is refused"
	wantHeaderUncomparable = "the protected file-header zone could not be compared, so the insertion is refused"
	wantMalformedRefusal   = "the file contains a malformed annotation region, so no byte of it may be removed"
	wantStripRefusal       = "stripping the annotated candidate does not restore the original bytes, so the insertion is refused"
)

// wantFmtClause is the distinguishing clause of the FMT-1 refusal. The full sentence
// names the guarantee rather than a step, so the clause is what identifies it.
const wantFmtClause = "not gofmt-stable even though the original was"

// wantUnitCountRefusal is the owned-unit count refusal for a candidate holding held owned
// units when the plan resolved inserted.
func wantUnitCountRefusal(held, inserted int) string {
	return "the annotated candidate holds " + strconv.Itoa(held) +
		" owned annotation units, but the plan inserted " + strconv.Itoa(inserted) +
		", so the insertion is refused"
}

// TestValidateCandidateRejectsInvalidCandidateSyntax covers step 1: a candidate that does
// not parse is refused for that reason alone, before any token or association comparison
// runs.
func TestValidateCandidateRejectsInvalidCandidateSyntax(t *testing.T) {
	cases := []struct {
		name      string
		candidate string
	}{
		// An unterminated function body: the parser recovers but marks the file
		// incomplete.
		{"unbalanced brace", "package p\n\nfunc f() {\n\tx := 1\n\t_ = x\n"},
		// A NUL byte inside a generated annotation. The scanner reports it, so the file
		// is incomplete even though every line looks intact.
		{"NUL in annotation", "package p\n\nfunc f() {\n\tx := 1\n// gobigo\x00Time: O(1)\n\t_ = x\n}\n"},
		// An unterminated string literal.
		{"unterminated literal", "package p\n\nconst S = \"unterminated\n\nfunc f() {}\n"},
		// Stray delimiters outside any comment.
		{"injected delimiter", "package p\n\nfunc f() {\n\tx := 1\n}}}\n\t_ = x\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if file := discoverValidator(t, tc.candidate); file.Complete {
				t.Fatalf("the candidate parses completely, so step 1 could not be the one refusing it: %v", file.Diagnostics)
			}
			requireRefused(t, validatorSource, tc.candidate, 1, wantParseRefusal)
		})
	}
}

// TestValidateCandidateRejectsChangedExecutableTokens covers step 2: a candidate that
// parses but executes something other than the original is refused as a changed token
// stream. Each candidate parses completely, so the token comparison is the step that
// fires rather than step 1.
func TestValidateCandidateRejectsChangedExecutableTokens(t *testing.T) {
	cases := []struct {
		name      string
		original  string
		candidate string
	}{
		// A changed integer literal: the identifier, operator, and structure are
		// identical, only the token's literal differs.
		{"changed integer literal", validatorSource,
			"package p\n\nfunc f() {\n\tx := 2\n\t_ = x\n}\n"},
		// A changed string literal carrying multi-byte text, so the comparison is over
		// literals and not merely over ASCII identifiers.
		{"changed unicode literal",
			"package p\n\nfunc f() {\n\tconst S = \"αβ 中 \\U0001F600\"\n\t_ = S\n}\n",
			"package p\n\nfunc f() {\n\tconst S = \"αβ 中 \\U0001F601\"\n\t_ = S\n}\n"},
		// A changed identifier: the same kind of token, different text.
		{"changed identifier", "package p\n\nconst café = 1\n", "package p\n\nconst cafd = 1\n"},
		// A changed operator token.
		{"changed operator", validatorSource, "package p\n\nfunc f() {\n\tx := 1\n\t_ == x\n}\n"},
		// A changed keyword.
		{"changed keyword", validatorSource, "package p\n\nfunc f() {\n\tvar x = 1\n\t_ = x\n}\n"},
		// A dropped statement: the stream ends early.
		{"dropped statement", validatorSource, "package p\n\nfunc f() {\n\tx := 1\n}\n"},
		// An added declaration: the stream is longer than the original's.
		{"added declaration", "package p\n\nfunc f() {}\n", "package p\n\nfunc f() {}\n\nfunc g() {}\n"},
		// A changed raw-string literal.
		{"changed raw string", "package p\n\nconst S = `a\\tb`\n", "package p\n\nconst S = `a\\tc`\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireComplete(t, tc.candidate)
			requireRefused(t, tc.original, tc.candidate, 0, wantTokenRefusal)
		})
	}
}

// TestValidateCandidateRetainsMeaningfulSemicolons covers the semicolon rule step 2
// states: the semicolons the scanner inserts are part of the compared stream, so a
// candidate that split or merged statements fails even though the visible tokens look
// equivalent.
func TestValidateCandidateRetainsMeaningfulSemicolons(t *testing.T) {
	// Splitting one line into two inserts the scanner's automatic semicolon, so the
	// streams differ by a token.
	requireRefused(t,
		"package p\n\nfunc f() { var x = 1; _ = x }\n",
		"package p\n\nfunc f() {\n\tvar x = 1;\n\t_ = x;\n}\n", 0, wantTokenRefusal)

	// An explicit trailing semicolon before a closing brace is a real token, so adding
	// it is a change rather than a no-op.
	requireRefused(t,
		"package p\n\nfunc f() { var x = 1; _ = x }\n",
		"package p\n\nfunc f() { var x = 1; _ = x; }\n", 0, wantTokenRefusal)

	// Merging two statement lines onto one line leaves the statements adjacent, which
	// the parser does not accept, so step 1 refuses this one instead.
	requireComplete(t, validatorSource)
	requireRefused(t, validatorSource, "package p\n\nfunc f() {\n\tx := 1 _ = x\n}\n", 0, wantParseRefusal)
}

// TestTokenStreamsEqual is the direct white-box test of the streaming comparison the token
// check is built on. Each pair names the property under test, so a change to the
// comparison cannot pass by accident.
func TestTokenStreamsEqual(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{"identical", validatorSource, validatorSource, true},
		{"both empty", "", "", true},
		// Comments are excluded, so a comment-only difference is not a token difference.
		// The association check, not this one, is what catches it.
		{"comment text differs", "package p\n\n// note a\nfunc f() {}\n", "package p\n\n// note b\nfunc f() {}\n", true},
		{"comment added", "package p\n\nfunc f() {}\n", "package p\n\n// a note\nfunc f() {}\n", true},
		{"comment removed", "package p\n\n// a note\nfunc f() {}\n", "package p\n\nfunc f() {}\n", true},
		{"block comment added", "package p\n\n/* note */\nfunc f() {}\n", "package p\n\nfunc f() {}\n", true},
		// Whitespace and indentation are not tokens.
		{"indentation differs", "package p\n\nfunc f() {\n\tx := 1\n}\n", "package p\n\nfunc f() {\n  x:=1\n}\n", true},
		{"line endings differ", "package p\r\n\r\nfunc f() {\r\n\tx := 1\r\n}\r\n", "package p\n\nfunc f() {\n\tx := 1\n}\n", true},
		{"blank lines differ", "package p\n\n\nfunc f() {}\n", "package p\n\nfunc f() {}\n", true},
		// Unicode literals compare by their retained text.
		{"identical unicode literal", "package p\n\nconst café = \"αβ 中 \\U0001F600\"\n", "package p\n\nconst café = \"αβ 中 \\U0001F600\"\n", true},
		{"changed unicode code point", "package p\n\nconst café = \"αβ 中 \\U0001F600\"\n", "package p\n\nconst café = \"αβ 中 \\U0001F601\"\n", false},
		{"changed unicode identifier", "package p\n\nconst café = 1\n", "package p\n\nconst cafd = 1\n", false},
		// Raw strings keep their bytes verbatim.
		{"raw string equal", "package p\n\nconst S = `a\\tb`\n", "package p\n\nconst S = `a\\tb`\n", true},
		{"raw string changed", "package p\n\nconst S = `a\\tb`\n", "package p\n\nconst S = `a\\tc`\n", false},
		// Semicolons the scanner inserts are retained.
		{"semicolon inserted by splitting", "package p\n\nfunc f() { var x = 1; _ = x }\n", "package p\n\nfunc f() {\n\tvar x = 1;\n\t_ = x;\n}\n", false},
		{"explicit trailing semicolon added", "package p\n\nfunc f() { var x = 1; _ = x }\n", "package p\n\nfunc f() { var x = 1; _ = x; }\n", false},
		{"semicolon dropped by merging", "package p\n\nfunc f() {\n\tx := 1\n\t_ = x\n}\n", "package p\n\nfunc f() {\n\tx := 1 _ = x\n}\n", false},
		// Structural differences.
		{"statement dropped", validatorSource, "package p\n\nfunc f() {\n\tx := 1\n}\n", false},
		{"declaration added", "package p\n\nfunc f() {}\n", "package p\n\nfunc f() {}\n\nfunc g() {}\n", false},
		{"operator changed", "package p\n\nfunc f() {\n\tx := 1\n}\n", "package p\n\nfunc f() {\n\tx == 1\n}\n", false},
		{"literal changed", "package p\n\nconst n = 1\n", "package p\n\nconst n = 2\n", false},
		// The both-ends-together path against the empty stream.
		{"empty against a real file", "", "package p\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tokenStreamsEqual([]byte(tc.a), []byte(tc.b)); got != tc.want {
				t.Errorf("tokenStreamsEqual() = %v, want %v\n a = %q\n b = %q", got, tc.want, tc.a, tc.b)
			}
		})
	}
}

// TestValidateCandidateRejectsChangedDocumentation covers steps 3 and 4: the
// documentation the parser attached is preserved exactly. Each candidate keeps the token
// stream intact, so this step rather than the token check must fire.
func TestValidateCandidateRejectsChangedDocumentation(t *testing.T) {
	docOriginal := "package p\n\n// F does work.\nfunc F() {}\n"

	cases := []struct {
		name      string
		candidate string
	}{
		// The documentation is reworded: identical tokens, different association text.
		{"reworded", "package p\n\n// F does other work.\nfunc F() {}\n"},
		// The documentation is removed entirely.
		{"removed", "package p\n\nfunc F() {}\n"},
		// A generated summary merged into the declaration's existing documentation.
		// Stripping the merged lines would still restore the original bytes, so this is
		// exactly the case a round trip alone cannot catch.
		{"summary merged into documentation", "package p\n\n// F does work.\n// gobigo:begin\n// gobigo| Time: O(1)\n// gobigo:end\nfunc F() {}\n"},
		// A generated compact annotation joined onto the documentation, changing the
		// group the parser holds.
		{"summary joined to documentation", "package p\n\n// F does work.\n// gobigo Time: O(1)\nfunc F() {}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireComplete(t, tc.candidate)
			requireTokensEquivalent(t, docOriginal, tc.candidate)
			requireRefused(t, docOriginal, tc.candidate, 1, wantDocRefusal)
		})
	}
}

// TestValidateCandidateRejectsChangedTrailingComment covers the trailing-comment half of
// step 4: a comment the parser attached as a trailing note must survive unchanged.
func TestValidateCandidateRejectsChangedTrailingComment(t *testing.T) {
	trailingOriginal := "package p\n\ntype T struct {\n\tA int // first\n\tB int // second\n}\n"

	cases := []struct {
		name      string
		candidate string
	}{
		// A trailing note is reworded.
		{"reworded", "package p\n\ntype T struct {\n\tA int // changed\n\tB int // second\n}\n"},
		// A trailing note is removed.
		{"removed", "package p\n\ntype T struct {\n\tA int\n\tB int // second\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireComplete(t, tc.candidate)
			requireTokensEquivalent(t, trailingOriginal, tc.candidate)
			requireRefused(t, trailingOriginal, tc.candidate, 0, wantTrailingRefusal)
		})
	}

	// A generated annotation merged into an existing trailing note. The merged text
	// stays on the shared line, so ownership analysis never claims it and the
	// association comparison is what rejects it.
	shared := "package p\n\ntype T struct {\n\tA int // first // gobigo Time: O(1)\n}\n"
	requireComplete(t, shared)
	if units := ownedUnitCount(t, shared); units != 0 {
		t.Fatalf("the shared-line annotation holds %d owned units, want 0: it shares its physical line", units)
	}
	requireRefused(t, "package p\n\ntype T struct {\n\tA int // first\n}\n", shared, 1, wantTrailingRefusal)
}

// TestAssociationsPreservedGuardsNodeSet covers the node-count guard the association
// comparison starts with. It is asserted directly against associationsPreserved because
// validateCandidate cannot reach it through a legitimate fixture: the token comparison runs
// first, and any transformation that changes the number of syntax nodes also changes the
// executable token stream — parentheses included, since the scanner reports them as tokens.
// So the guard is a defense against a candidate whose node count diverges for a reason the
// token comparison does not see, and that divergence cannot be constructed from source.
//
// The guard is still worth pinning: it is what keeps the per-node index correspondence the
// comparison below it relies on from silently comparing unrelated nodes.
func TestAssociationsPreservedGuardsNodeSet(t *testing.T) {
	original := "package p\n\n// F does work.\nfunc F() {}\n"
	file := discoverValidator(t, original)

	// A candidate holding a different node count is refused before any per-node
	// comparison. Adding a declaration changes both the nodes and the tokens, which is
	// exactly why validateCandidate's token step reports it first.
	added := discoverValidator(t, "package p\n\n// F does work.\nfunc F() {}\n\nfunc G() {}\n")
	if tokenStreamsEqual([]byte(original), []byte("package p\n\n// F does work.\nfunc F() {}\n\nfunc G() {}\n")) {
		t.Fatal("the added-declaration candidate is token-equivalent; the node guard would then be reachable through validateCandidate")
	}
	if got := associationsPreserved(file, added); got != wantNodeSetRefusal {
		t.Errorf("associationsPreserved() = %q, want the node-set refusal", got)
	}

	// The same guard for a result that reports fewer nodes than it holds.
	truncated := syntax.File{Path: validatorPath, Complete: true}
	truncated.Nodes = file.Nodes[:len(file.Nodes)-1]
	if got := associationsPreserved(file, truncated); got != wantNodeSetRefusal {
		t.Errorf("associationsPreserved() with fewer nodes = %q, want the node-set refusal", got)
	}

	// The positive control: corresponding results with equal node counts are compared
	// per node rather than refused outright.
	if got := associationsPreserved(file, file); got != "" {
		t.Errorf("associationsPreserved() on corresponding results = %q, want empty", got)
	}
}

// TestValidateCandidateRejectsModifiedHeaderZone covers steps 6 and 7: the bytes above the
// package clause are byte-identical. Insertion never happens there, so any change to that
// zone is a forward-copy error the check exists to catch.
//
// Each candidate changes only the header, leaving the declarations below untouched, so the
// token streams are equivalent and the association comparisons pass. The header byte
// comparison is then the only step that can fire.
func TestValidateCandidateRejectsModifiedHeaderZone(t *testing.T) {
	cases := []struct {
		name      string
		original  string
		candidate string
	}{
		// A build constraint's tag is changed. A constraint comment is not attached to a
		// declaration, so no association changes with it.
		{"build constraint changed",
			"//go:build linux\n\npackage p\n\nvar g = 1\n",
			"//go:build darwin\n\npackage p\n\nvar g = 1\n"},
		// The old-style constraint form is changed the same way.
		{"plus-build constraint changed",
			"// +build linux\n\npackage p\n\nvar g = 1\n",
			"// +build darwin\n\npackage p\n\nvar g = 1\n"},
		// A license header's text is changed.
		{"license header changed",
			"// Copyright 2026 Example.\n\npackage p\n\nvar g = 1\n",
			"// Copyright 2027 Example.\n\npackage p\n\nvar g = 1\n"},
		// Trailing whitespace is added to a header directive. The comment's text changes,
		// but no association does.
		{"header directive whitespace added",
			"//go:binary-only-package\n\npackage p\n\nvar g = 1\n",
			"//go:binary-only-package \n\npackage p\n\nvar g = 1\n"},
		// The header's line endings are normalized. The token comparison treats CRLF and
		// LF as equivalent, so only the byte comparison catches this.
		{"header line endings normalized",
			"//go:build linux\r\n\r\npackage p\r\n\r\nvar g = 1\r\n",
			"//go:build linux\n\npackage p\n\nvar g = 1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireComplete(t, tc.candidate)
			requireTokensEquivalent(t, tc.original, tc.candidate)
			requireRefused(t, tc.original, tc.candidate, 0, wantHeaderRefusal)
		})
	}
}

// TestHeaderZonePreservedAcceptsUnchangedHeader is the positive control for the header
// check, and covers its uncomparable branch.
func TestHeaderZonePreservedAcceptsUnchangedHeader(t *testing.T) {
	src := "//go:build linux\n\npackage p\n\nvar g = 1\n"
	file := discoverValidator(t, src)
	if got := headerZonePreserved([]byte(src), file, []byte(src)); got != "" {
		t.Errorf("headerZonePreserved() = %q, want empty for an identical header", got)
	}

	// A discovery result that established no package-clause offset has no header zone to
	// compare, so the check stands aside rather than refusing.
	if got := headerZonePreserved([]byte(src), syntax.File{Path: validatorPath, Complete: true}, []byte("package q\n")); got != "" {
		t.Errorf("headerZonePreserved() with no package offset = %q, want empty", got)
	}

	// The uncomparable branch: a package offset past the end of the candidate bytes cannot
	// be compared, and that is reported rather than silently allowed. The original here
	// holds a file whose package offset the result established, while the candidate is
	// empty, so the offset exceeds the candidate's length.
	if got := headerZonePreserved(nil, file, nil); got != wantHeaderUncomparable {
		t.Errorf("headerZonePreserved() with an out-of-bounds candidate = %q, want %q", got, wantHeaderUncomparable)
	}
}

// TestValidateCandidateRejectsMalformedGeneratedAnnotation covers step 8: a generated
// annotation the ownership validator does not recognize as exactly one owned unit is
// malformed. The malformed-region reason is the ownership analysis's own refusal, which the
// validator honors.
//
// Each candidate is written so its executable tokens match the original's. A candidate that
// also changed tokens would be refused by step 2 first, which is why these cases insert only
// comment lines.
func TestValidateCandidateRejectsMalformedGeneratedAnnotation(t *testing.T) {
	// The generated annotations sit between two statements inside a function body, where
	// the parser attaches no documentation slot. An annotation placed directly above a
	// top-level declaration instead becomes that declaration's documentation, so the
	// association comparison would refuse it before the ownership analysis ever ran —
	// which is a real property of the validator, and the reason these fixtures are placed
	// where the malformed region is the only defect.
	original := "package p\n\nfunc f() {\n\tvar g = 1\n\t_ = g\n}\n"

	cases := []struct {
		name      string
		candidate string
	}{
		{"unclosed block", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo:begin\n\t// gobigo| Time: O(1)\n\t_ = g\n}\n"},
		{"orphan field line", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo| Time: O(1)\n\t_ = g\n}\n"},
		{"orphan continuation line", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo+ free prose\n\t_ = g\n}\n"},
		{"orphan end marker", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo:end\n\t_ = g\n}\n"},
		{"orphan end:sep marker", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo:end:sep\n\n\t_ = g\n}\n"},
		{"nested block", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo:begin\n\t// gobigo| Time: O(1)\n\t// gobigo:begin\n\t// gobigo:end\n\t// gobigo:end\n\t_ = g\n}\n"},
		{"blank line inside a block", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo:begin\n\n\t// gobigo:end\n\t_ = g\n}\n"},
		{"out-of-order fields", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo:begin\n\t// gobigo| Time: O(1)\n\t// gobigo| Function: f\n\t// gobigo:end\n\t_ = g\n}\n"},
		{"repeated nonrepeatable field", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo:begin\n\t// gobigo| Time: O(1)\n\t// gobigo| Time: O(2)\n\t// gobigo:end\n\t_ = g\n}\n"},
		{"continuation with no preceding field", "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo:begin\n\t// gobigo+ free prose\n\t// gobigo:end\n\t_ = g\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireComplete(t, tc.candidate)
			requireTokensEquivalent(t, original, tc.candidate)
			requireRefused(t, original, tc.candidate, 1, wantMalformedRefusal)
		})
	}
}

// TestValidateCandidateAcceptsMalformedNeighborhoodControl is the positive control for the
// placement the malformed cases above rely on: the same fixture, with a well-formed
// annotation in the same non-documentation slot, is accepted. Without it, a validator that
// refused every annotation in a function body would pass those cases.
func TestValidateCandidateAcceptsMalformedNeighborhoodControl(t *testing.T) {
	original := "package p\n\nfunc f() {\n\tvar g = 1\n\t_ = g\n}\n"

	compact := "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo Time: O(1)\n\t_ = g\n}\n"
	requireComplete(t, compact)
	requireTokensEquivalent(t, original, compact)
	requireAccepted(t, original, compact, 1)

	block := "package p\n\nfunc f() {\n\tvar g = 1\n\t// gobigo:begin\n\t// gobigo| Time: O(1)\n\t// gobigo:end\n\t_ = g\n}\n"
	requireComplete(t, block)
	requireTokensEquivalent(t, original, block)
	requireAccepted(t, original, block, 1)
}

// TestValidateCandidateRejectsWrongOwnedUnitCount covers step 9: the candidate must hold
// exactly as many owned annotation units as the plan resolved.
func TestValidateCandidateRejectsWrongOwnedUnitCount(t *testing.T) {
	original := validatorSource
	oneUnit := "package p\n\nfunc f() {\n\t// gobigo Time: O(1)\n\tx := 1\n\t_ = x\n}\n"
	twoUnits := "package p\n\nfunc f() {\n\t// gobigo Time: O(1)\n\tx := 1\n\t// gobigo Time: O(2)\n\t_ = x\n}\n"

	// The counts are pinned in both directions and by a margin of more than one.
	requireRefused(t, original, oneUnit, 2, wantUnitCountRefusal(1, 2))
	requireRefused(t, original, oneUnit, 0, wantUnitCountRefusal(1, 0))
	requireRefused(t, original, twoUnits, 1, wantUnitCountRefusal(2, 1))
	requireRefused(t, original, twoUnits, 3, wantUnitCountRefusal(2, 3))
	requireRefused(t, original, twoUnits, 0, wantUnitCountRefusal(2, 0))

	// Positive controls: the count matches in both directions.
	requireAccepted(t, original, oneUnit, 1)
	requireAccepted(t, original, twoUnits, 2)
}

// TestValidateCandidateRejectsFailedRestoration covers step 10: stripping the candidate must
// restore the original bytes exactly. The original holds a byte region the candidate's
// annotation does not cover, so the candidate parses, keeps its tokens, and holds a
// well-formed owned annotation — yet stripping cannot produce the original.
func TestValidateCandidateRejectsFailedRestoration(t *testing.T) {
	// The original ends with a detached trailing comment the candidate drops.
	original := "package p\n\nfunc f() {\n\tx := 1\n\t_ = x\n}\n\n// trailing note\n"
	candidate := "package p\n\nfunc f() {\n\t// gobigo Time: O(1)\n\tx := 1\n\t_ = x\n}\n"

	requireComplete(t, original)
	requireComplete(t, candidate)

	// Confirm the candidate is otherwise sound, so the restoration check is the step that
	// refuses: it holds exactly one well-formed owned unit.
	candFile := discoverValidator(t, candidate)
	_, units, reason := analyze([]byte(candidate), candFile)
	if reason != "" {
		t.Fatalf("the candidate was refused by the ownership analysis (%q), so step 10 could not be the one refusing it", reason)
	}
	if len(units) != 1 {
		t.Fatalf("the candidate holds %d owned units, want 1: this case needs a well-formed annotation", len(units))
	}

	got := validateCandidate([]byte(original), discoverValidator(t, original), []byte(candidate), 1)
	if got != wantStripRefusal {
		t.Errorf("validateCandidate reason =\n got %q\nwant %q", got, wantStripRefusal)
	}
}

// TestValidateCandidateHonorsOwnershipAnalysisRefusals covers the refusal reasons the
// ownership analysis introduced or explicitly honors. validateCandidate must pass them through
// rather than replace them with one of its own.
func TestValidateCandidateHonorsOwnershipAnalysisRefusals(t *testing.T) {
	// A malformed region is the analysis's own reason and surfaces verbatim through the
	// validator.
	malformed := "package p\n\n// gobigo:begin\n// gobigo| Time: O(1)\n\nvar g = 1\n"
	requireComplete(t, malformed)
	requireTokensEquivalent(t, "package p\n\nvar g = 1\n", malformed)
	requireRefused(t, "package p\n\nvar g = 1\n", malformed, 1, reasonMalformed)

	// An unresolvable comment position: the analysis refuses because ownership cannot be
	// decided. validateCandidate discovers the candidate's result itself, so this reason
	// is exercised directly against analyze — the function whose output the validator
	// honors — and asserted to be the reason it reports.
	unpositioned := "package p\n\n// gobigo Time: O(1)\nfunc f() {}\n"
	positionless := syntax.File{Path: validatorPath, Complete: true}
	positionless.Comments = discoverValidator(t, unpositioned).Comments
	if _, _, reason := analyze([]byte(unpositioned), positionless); reason != reasonPosition {
		t.Errorf("analyze() with an unresolvable position = %q, want %q", reason, reasonPosition)
	}

	// An incomplete candidate: the analysis refuses too. validateCandidate catches it at
	// step 1 first, so this asserts the analysis's own reason for the same input, which is
	// the reason the validator would carry had it reached that step.
	if _, _, reason := analyze([]byte(validatorSource), syntax.File{Path: validatorPath}); reason != reasonIncomplete {
		t.Errorf("analyze() with an incomplete file = %q, want %q", reason, reasonIncomplete)
	}
}

// TestOwnershipAnalysisProtectedZoneRefusals covers the protected-zone refusal reason the
// ownership analysis reports.
//
// It is asserted against analyze directly because validateCandidate's association step
// catches the same candidates first: a generated annotation inside a directive or cgo group
// changes that group's contents, which the association comparison refuses before the removal
// plan is ever examined. The validator still honors the reason — see
// TestValidateCandidateHonorsOwnershipAnalysisRefusals — and this test pins that the analysis
// produces it for the fixtures that need it.
func TestOwnershipAnalysisProtectedZoneRefusals(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			"annotation inside a build-constraint header",
			"//go:build linux\n\n// gobigo Time: O(1)\npackage p\n\nvar g = 1\n",
		},
		{
			"annotation inside a directive association",
			"package p\n\n//go:noinline\n// gobigo Time: O(1)\nfunc f() {}\n",
		},
		{
			"annotation inside a cgo preamble",
			"package p\n\n// #include <stdio.h>\n// gobigo Time: O(1)\nimport \"C\"\n\nfunc f() {}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireComplete(t, tc.src)
			_, units, reason := analyze([]byte(tc.src), discoverValidator(t, tc.src))
			if reason != reasonProtected {
				t.Errorf("analyze() = %q, want %q", reason, reasonProtected)
			}
			// The findings still report ownership: the refusal denies only the permission
			// to modify.
			if len(units) == 0 {
				t.Error("analyze() reported no owned units; the ownership fact should still stand")
			}
		})
	}
}

// TestOwnershipRefusalReasonsAreDistinct pins that the reasons the analysis reports are not
// interchangeable. A test asserting only "was refused" could not tell them apart, and a
// regression collapsing them into one message would go unnoticed.
func TestOwnershipRefusalReasonsAreDistinct(t *testing.T) {
	reasons := []string{
		reasonIncomplete, reasonPosition, reasonMalformed,
		reasonProtected, reasonCandidate, reasonAssociation, reasonPlan,
	}
	seen := make(map[string]bool, len(reasons))
	for _, r := range reasons {
		if r == "" {
			t.Error("an ownership refusal reason is empty")
			continue
		}
		if seen[r] {
			t.Errorf("refusal reason %q is not distinct", r)
		}
		seen[r] = true
	}
	if len(seen) != len(reasons) {
		t.Errorf("got %d distinct reasons, want %d", len(seen), len(reasons))
	}
}

// TestValidateCandidateAcceptsValidTransformations is the positive control for the whole
// validator: the transformations the planner legitimately produces are accepted, across the
// compact form, the block form, a separator-owning summary, unicode literals, CRLF endings,
// and a candidate holding several units at once.
func TestValidateCandidateAcceptsValidTransformations(t *testing.T) {
	cases := []struct {
		name      string
		original  string
		candidate string
		expected  int
	}{
		{
			"compact statement annotation",
			validatorSource,
			"package p\n\nfunc f() {\n\t// gobigo Time: O(1)\n\tx := 1\n\t_ = x\n}\n",
			1,
		},
		{
			"block statement annotation",
			validatorSource,
			"package p\n\nfunc f() {\n\t// gobigo:begin\n\t// gobigo| Function: f\n\t// gobigo| Time: O(1)\n\t// gobigo:end\n\tx := 1\n\t_ = x\n}\n",
			1,
		},
		{
			"separator-owning declaration summary",
			"package p\n\nvar x = 1\n\nvar longer = 2\n\nfunc f() {}\n",
			"package p\n\nvar x = 1\n\n// gobigo:begin\n// gobigo| Time: O(1)\n// gobigo:end:sep\n\nvar longer = 2\n\nfunc f() {}\n",
			1,
		},
		{
			"several units in one candidate",
			"package p\n\nfunc f() {\n\tx := 1\n\ty := 2\n\t_, _ = x, y\n}\n",
			"package p\n\nfunc f() {\n\t// gobigo Time: O(1)\n\tx := 1\n\t// gobigo Time: O(2)\n\ty := 2\n\t_, _ = x, y\n}\n",
			2,
		},
		{
			"unicode literals preserved",
			"package p\n\nfunc f() {\n\tconst S = \"αβ 中 \\U0001F600\"\n\t_ = S\n}\n",
			"package p\n\nfunc f() {\n\tconst S = \"αβ 中 \\U0001F600\"\n\t// gobigo Time: O(1)\n\t_ = S\n}\n",
			1,
		},
		{
			"build-constraint header preserved",
			"//go:build linux\n\npackage p\n\nfunc f() {\n\tx := 1\n\t_ = x\n}\n",
			"//go:build linux\n\npackage p\n\nfunc f() {\n\t// gobigo Time: O(1)\n\tx := 1\n\t_ = x\n}\n",
			1,
		},
		{
			"directive association preserved",
			"package p\n\n//go:noinline\nfunc f() {\n\tx := 1\n\t_ = x\n}\n",
			"package p\n\n//go:noinline\nfunc f() {\n\t// gobigo Time: O(1)\n\tx := 1\n\t_ = x\n}\n",
			1,
		},
		{
			"cgo preamble preserved",
			"package p\n\n// #include <stdio.h>\nimport \"C\"\n\nfunc f() {\n\tx := 1\n\t_ = x\n}\n",
			"package p\n\n// #include <stdio.h>\nimport \"C\"\n\nfunc f() {\n\t// gobigo Time: O(1)\n\tx := 1\n\t_ = x\n}\n",
			1,
		},
		{
			"developer documentation and trailing notes preserved",
			"package p\n\n// F does work.\nfunc F() {\n\tx := 1 // note\n\t_ = x\n}\n",
			"package p\n\n// F does work.\nfunc F() {\n\t// gobigo Time: O(1)\n\tx := 1 // note\n\t_ = x\n}\n",
			1,
		},
		{
			"crlf line endings preserved",
			"package p\r\n\r\nfunc f() {\r\n\tx := 1\r\n\t_ = x\r\n}\r\n",
			"package p\r\n\r\nfunc f() {\r\n\t// gobigo Time: O(1)\r\n\tx := 1\r\n\t_ = x\r\n}\r\n",
			1,
		},
		{
			"an unchanged snapshot with no annotation at all",
			validatorSource, validatorSource, 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireComplete(t, tc.original)
			requireComplete(t, tc.candidate)
			requireAccepted(t, tc.original, tc.candidate, tc.expected)
		})
	}
}

// TestValidateCandidateOrderingIsDeterministic pins that a candidate caught by several steps
// is always reported by the same one. The steps run in a fixed order, so a candidate that
// changes both the token stream and the documentation is reported as a token change every
// time — which is what makes the per-step assertions in this file meaningful rather than
// incidental.
func TestValidateCandidateOrderingIsDeterministic(t *testing.T) {
	original := validatorSource
	// Both a changed literal and a changed documentation comment.
	candidate := "package p\n\n// F does other work.\nfunc f() {\n\tx := 2\n\t_ = x\n}\n"
	file := discoverValidator(t, original)

	first := validateCandidate([]byte(original), file, []byte(candidate), 0)
	if first != wantTokenRefusal {
		t.Fatalf("validateCandidate reason = %q, want the token refusal: the token check precedes the association check", first)
	}
	for range 8 {
		if got := validateCandidate([]byte(original), file, []byte(candidate), 0); got != first {
			t.Fatalf("repeated validation reported %q, want %q every time", got, first)
		}
	}
}

// TestValidateCandidateRejectsFormattingRegressionAfterValidAnnotations confirms the FMT-1
// safeguard still runs last: a candidate whose annotations are well formed, correctly
// counted, and byte-restorable is still refused when the formatter would rewrite it. The
// existing formatter-validation tests cover fmtStability directly; this one pins that
// validateCandidate reaches it.
func TestValidateCandidateRejectsFormattingRegressionAfterValidAnnotations(t *testing.T) {
	original := []byte(cleanOriginal)
	file := discoverValidator(t, cleanOriginal)

	got := validateCandidate(original, file, []byte(unstableCandidate), 1)
	if !strings.Contains(got, wantFmtClause) {
		t.Errorf("validateCandidate reason = %q, want the FMT-1 refusal", got)
	}
	if !fmtStable(original) {
		t.Fatal("the clean-source fixture is not gofmt-stable, so the safeguard could not be the one refusing")
	}

	// The positive control: a gofmt-stable original with a gofmt-stable, well-formed
	// candidate is accepted, so the safeguard is not refusing everything. This fixture
	// separates the two declarations, which is what makes the placement stable.
	sepOriginal := "package p\n\nvar x = 1\n\nvar longer = 2\n\nfunc f() {}\n"
	sepCandidate := "package p\n\nvar x = 1\n\n// gobigo:begin\n// gobigo| Time: O(1)\n// gobigo:end:sep\n\nvar longer = 2\n\nfunc f() {}\n"
	if !fmtStable([]byte(sepCandidate)) {
		t.Fatal("the positive-control candidate is not gofmt-stable; this control needs a stable candidate")
	}
	requireAccepted(t, sepOriginal, sepCandidate, 1)
}

// TestApplyRemovalsGuardsInvalidRanges documents the defensive branch step 10 relies on. The
// units analyze produces are always in-bounds, non-empty, and source-ordered, so a legitimate
// candidate never yields an invalid removal range; the guard exists for a plan built
// elsewhere. It is exercised here directly rather than through a fixture, because no
// legitimate fixture can reach it.
func TestApplyRemovalsGuardsInvalidRanges(t *testing.T) {
	data := []byte("abcdef")
	cases := []struct {
		name     string
		removals []Removal
	}{
		{"overlapping", []Removal{{Start: 4, End: 6}, {Start: 2, End: 3}}},
		{"out of order", []Removal{{Start: 3, End: 4}, {Start: 1, End: 2}}},
		{"empty range", []Removal{{Start: 2, End: 2}}},
		{"out of bounds", []Removal{{Start: 0, End: 99}}},
		{"negative start", []Removal{{Start: -1, End: 2}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, applied := applyRemovals(data, tc.removals); applied {
				t.Errorf("applyRemovals() applied an invalid plan, got %q", got)
			}
		})
	}

	// The positive control: a valid plan applies and omits exactly the ranges.
	got, applied := applyRemovals(data, []Removal{{Start: 1, End: 3}, {Start: 4, End: 5}})
	if !applied {
		t.Fatal("applyRemovals() refused a valid plan")
	}
	if string(got) != "adf" {
		t.Errorf("applyRemovals() = %q, want %q", got, "adf")
	}
}

// TestValidateCandidateStepReachability records, as an executable check, that every
// validator step's reason is distinct and that each is pinned by a test in this file. It
// exists so a future reader can tell a step that is untested from one that cannot be
// legitimately reached.
//
// Two branches are unreachable through a legitimate fixture, and neither is forced:
//
//   - headerZonePreserved's uncomparable branch (a package offset past the candidate's
//     length) requires a discovery result whose package offset describes bytes other than
//     the candidate's. validateCandidate discovers the candidate itself, so the offset always
//     belongs to the candidate. The branch is covered directly against headerZonePreserved in
//     TestHeaderZonePreservedAcceptsUnchangedHeader instead.
//
//   - The restoration failure branch needs a candidate whose annotation is well formed but
//     whose original holds bytes the annotation does not cover. That is a legitimate
//     construction and TestValidateCandidateRejectsFailedRestoration uses it; it is noted here
//     only because a reader might expect a round-trip failure to imply a malformed annotation.
//
// The protected-zone reasons reasonProtected, reasonCandidate, reasonAssociation, and
// reasonPlan are produced by the ownership analysis, not by validateCandidate. The validator
// honors whatever the analysis returns, which TestValidateCandidateHonorsOwnershipAnalysisRefusals
// pins; the analysis's own production of the protected-zone reason is covered by
// TestOwnershipAnalysisProtectedZoneRefusals.
func TestValidateCandidateStepReachability(t *testing.T) {
	// The steps validateCandidate runs, in order, each with the reason it reports.
	steps := []struct {
		step   string
		reason string
	}{
		{"parse", wantParseRefusal},
		{"token stream", wantTokenRefusal},
		{"documentation association", wantDocRefusal},
		{"trailing association", wantTrailingRefusal},
		{"header zone", wantHeaderRefusal},
		{"malformed region", wantMalformedRefusal},
		{"owned unit count", wantUnitCountRefusal(1, 2)},
		{"restoration", wantStripRefusal},
	}

	// Every reason must be distinct, or a test could pass on another step's wording.
	seen := make(map[string]string, len(steps))
	for _, s := range steps {
		if s.reason == "" {
			t.Errorf("step %q reports no reason", s.step)
			continue
		}
		if prior, ok := seen[s.reason]; ok {
			t.Errorf("steps %q and %q report the same reason %q", prior, s.step, s.reason)
		}
		seen[s.reason] = s.step
	}

	// The unit-count reason must vary with the counts, or the count check could not tell
	// a shortfall from a surplus.
	if wantUnitCountRefusal(1, 2) == wantUnitCountRefusal(2, 1) {
		t.Error("the unit-count refusal does not distinguish the counts it reports")
	}
}

// ownedUnitCount returns how many owned annotation units a source holds.
func ownedUnitCount(t *testing.T, src string) int {
	t.Helper()
	_, units, _ := analyze([]byte(src), discoverValidator(t, src))
	return len(units)
}
