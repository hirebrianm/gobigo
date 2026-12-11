package annotate_test

import (
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
)

// requireOwnedOnly fails the test unless the classification holds exactly the
// owned forms listed, in source order, and nothing else.
func requireOwnedOnly(t *testing.T, p pass, want []annotate.Form) {
	t.Helper()
	if got := formsOf(p.ownership.Findings, annotate.ClassOwned); !slices.Equal(got, want) {
		t.Errorf("owned forms = %v, want %v", got, want)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 0 {
		t.Errorf("malformed findings = %d, want 0: %v", got, findingsOf(p.ownership.Findings, annotate.ClassMalformed))
	}
	if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 0 {
		t.Errorf("near-miss findings = %d, want 0: %v", got, findingsOf(p.ownership.Findings, annotate.ClassNearMiss))
	}
}

// TestValidOwnershipEstablishesOwnedUnits covers annotation sources whose lines
// state valid version-1 forms: every owned unit is removed and nothing else is.
//
// The expected bytes are written out per fixture, so the oracle is the source
// text itself rather than any removal range the implementation computed. Each
// fixture is also checked for identical executable tokens and for removal ranges
// that cover only whole comment lines.
func TestValidOwnershipEstablishesOwnedUnits(t *testing.T) {
	tests := []struct {
		name  string
		src   string
		want  string
		owned []annotate.Form
	}{
		{
			name: "a single compact annotation",
			src: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"}\n",
			want: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"}\n",
			owned: []annotate.Form{annotate.FormCompact},
		},
		{
			name: "multiple compact annotations",
			src: "package demo\n" +
				"\n" +
				"func F(n int) int {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tx := 1\n" +
				"\t// gobigo Time: Θ(n) | Iterations: n (total)\n" +
				"\tfor i := 0; i < n; i++ {\n" +
				"\t\t// gobigo Time: Θ(1) | Cumulative time: Θ(n) (total)\n" +
				"\t\tx += i\n" +
				"\t}\n" +
				"\treturn x\n" +
				"}\n",
			want: "package demo\n" +
				"\n" +
				"func F(n int) int {\n" +
				"\tx := 1\n" +
				"\tfor i := 0; i < n; i++ {\n" +
				"\t\tx += i\n" +
				"\t}\n" +
				"\treturn x\n" +
				"}\n",
			owned: []annotate.Form{
				annotate.FormCompact, annotate.FormCompact, annotate.FormCompact,
			},
		},
		{
			name: "a valid expanded block annotation",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: Sum\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end\n" +
				"\n" +
				"// Sum adds every element of values.\n" +
				"func Sum(values []int) int { return 0 }\n",
			// A plain end marker owns no separator, so the blank lines above and
			// below the block both survive.
			want: "package demo\n" +
				"\n" +
				"\n" +
				"// Sum adds every element of values.\n" +
				"func Sum(values []int) int { return 0 }\n",
			owned: []annotate.Form{
				annotate.FormBegin, annotate.FormField, annotate.FormField, annotate.FormEnd,
			},
		},
		{
			name: "multiple expanded block annotations",
			src: "package demo\n" +
				"\n" +
				"func A() {}\n" +
				"\n" +
				"func B() {}\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: A\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: B\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end\n",
			// Neither block declares a separator, so the blank lines between and
			// after them both survive.
			want: "package demo\n" +
				"\n" +
				"func A() {}\n" +
				"\n" +
				"func B() {}\n" +
				"\n" +
				"\n",
			owned: []annotate.Form{
				annotate.FormBegin, annotate.FormField, annotate.FormField, annotate.FormEnd,
				annotate.FormBegin, annotate.FormField, annotate.FormField, annotate.FormEnd,
			},
		},
		{
			name: "compact and expanded annotations in one file",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F(n int) {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"\t_ = n\n" +
				"}\n",
			want: "package demo\n" +
				"\n" +
				"\n" +
				"func F(n int) {\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"\t_ = n\n" +
				"}\n",
			owned: []annotate.Form{
				annotate.FormBegin, annotate.FormField, annotate.FormField, annotate.FormEnd,
				annotate.FormCompact,
			},
		},
		{
			name: "valid continuation lines",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo| Reason: the loop runs n times because\n" +
				"// gobigo+ every element is visited exactly once,\n" +
				"// gobigo+ and the body costs constant time.\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"\n" +
				"func F() {}\n",
			owned: []annotate.Form{
				annotate.FormBegin, annotate.FormField, annotate.FormField, annotate.FormField,
				annotate.FormContinuation, annotate.FormContinuation, annotate.FormEnd,
			},
		},
		{
			name: "block fields whose values contain separator-like text",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo| Bound: n | b\n" +
				"// gobigo| Reason: the ratio a | b is kept verbatim\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"\n" +
				"func F() {}\n",
			owned: []annotate.Form{
				annotate.FormBegin, annotate.FormField, annotate.FormField,
				annotate.FormField, annotate.FormField, annotate.FormEnd,
			},
		},
		{
			name: "payloads containing marker-like text",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(n)\n" +
				"// gobigo| Reason: the payload mentions gobigo:begin and gobigo:end\n" +
				"// gobigo+ gobigo| and gobigo+ inside prose form no delimiter.\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"\n" +
				"func F() {}\n",
			owned: []annotate.Form{
				annotate.FormBegin, annotate.FormField, annotate.FormField,
				annotate.FormField, annotate.FormContinuation, annotate.FormEnd,
			},
		},
		{
			name: "an end:sep marker owns the empty separator line beneath it",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo| Time: Θ(1)\n" +
				"// gobigo:end:sep\n" +
				"\n" +
				"// F does the work.\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"// F does the work.\n" +
				"func F() {}\n",
			owned: []annotate.Form{
				annotate.FormBegin, annotate.FormField, annotate.FormField, annotate.FormEndSeparator,
			},
		},
		{
			name: "duplicate valid annotations are both owned",
			src: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\t// gobigo Time: Θ(1)\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"}\n",
			want: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"}\n",
			owned: []annotate.Form{annotate.FormCompact, annotate.FormCompact},
		},
		{
			name: "a hand-written comment matching the grammar exactly is owned",
			src: "package demo\n" +
				"\n" +
				"// gobigo Time: Θ(1)\n" +
				"// F does the work.\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"// F does the work.\n" +
				"func F() {}\n",
			owned: []annotate.Form{annotate.FormCompact},
		},
		{
			name: "a block closed without a separator owns no blank line",
			src: "package demo\n" +
				"\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end\n" +
				"\n" +
				"func F() {}\n",
			want: "package demo\n" +
				"\n" +
				"\n" +
				"func F() {}\n",
			owned: []annotate.Form{
				annotate.FormBegin, annotate.FormField, annotate.FormEnd,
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
			requireOwnedOnly(t, p, tt.owned)
		})
	}
}

// TestDeveloperCommentsArePreserved covers sources carrying no annotation-like
// comment at all: ordinary comments, directives, and marker-like text inside
// literals and block comments. Nothing is reported and every byte comes back
// identical.
func TestDeveloperCommentsArePreserved(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "ordinary complexity prose",
			src: "package demo\n" +
				"\n" +
				"// The worst case is O(n log n) because of the sort.\n" +
				"func F(n int) int {\n" +
				"\tx := 0\n" +
				"\tfor i := 0; i < n; i++ {\n" +
				"\t\tx += i\n" +
				"\t}\n" +
				"\treturn x\n" +
				"}\n",
		},
		{
			name: "developer TODO comments",
			src: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\t// TODO: revisit the loop bound\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"}\n",
		},
		{
			name: "existing documentation comments",
			src: "package demo\n" +
				"\n" +
				"// F does the work.\n" +
				"//\n" +
				"// It is linear in n.\n" +
				"func F(n int) int { return n }\n",
		},
		{
			name: "compiler directives",
			src: "package demo\n" +
				"\n" +
				"//go:noinline\n" +
				"func F() {}\n" +
				"\n" +
				"//lint:ignore ST1000 a named return reads better here\n" +
				"func G() (n int) { return 0 }\n",
		},
		{
			name: "build constraints",
			src: "//go:build linux\n" +
				"// +build linux\n" +
				"\n" +
				"package demo\n" +
				"\n" +
				"func F() {}\n",
		},
		{
			name: "a cgo preamble",
			src: "package demo\n" +
				"\n" +
				"/*\n" +
				"#include <stdlib.h>\n" +
				"*/\n" +
				"import \"C\"\n" +
				"\n" +
				"// F converts a C string.\n" +
				"func F(s *C.char) string { return C.GoString(s) }\n",
		},
		{
			name: "marker-like text inside a string literal",
			src: "package demo\n" +
				"\n" +
				"func F() string {\n" +
				"\treturn \"// gobigo:begin\\n// gobigo| Function: F\"\n" +
				"}\n",
		},
		{
			name: "marker-like text inside a raw string literal",
			src: "package demo\n" +
				"\n" +
				"const raw = `// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end\n" +
				"`\n" +
				"\n" +
				"func F() string { return raw }\n",
		},
		{
			name: "marker-like text inside an ordinary block comment",
			src: "package demo\n" +
				"\n" +
				"/*\n" +
				"// gobigo:begin\n" +
				"// gobigo| Function: F\n" +
				"// gobigo:end\n" +
				"*/\n" +
				"func F() {}\n",
		},
		{
			name: "a marker-like line inside a cgo preamble",
			src: "package demo\n" +
				"\n" +
				"/*\n" +
				"#include <stdlib.h>\n" +
				"// gobigo Time: Θ(1)\n" +
				"*/\n" +
				"import \"C\"\n" +
				"\n" +
				"func F() *C.char { return nil }\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, tt.src)
			requireComplete(t, p)
			if !p.ownership.Eligible {
				t.Fatalf("snapshot is ineligible: %s", p.ownership.Reason)
			}
			requireUnchanged(t, p, annotate.OutcomeUnchanged)
			requireNoFindings(t, p)
			requireSameTokens(t, p)
		})
	}
}

// TestNearMissFindingsAreReported verifies that an annotation-like comment which
// states no valid version-1 line is reported as a near-miss, always preserved,
// and never enough on its own to make the file ineligible.
//
// stripped names the bytes expected when the fixture also holds a valid owned
// unit; an empty stripped means nothing is removed.
//
// Bare field and continuation markers are deliberately absent from these
// fixtures: a recognized gobigo| or gobigo+ marker outside a valid block is
// malformed even when its payload is absent or whitespace-only, and is covered
// by TestBareFieldAndContinuationMarkersAreMalformed.
func TestNearMissFindingsAreReported(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		want     int
		stripped string
	}{
		{
			name: "a marker with a space after the colon",
			src:  "package demo\n\n// gobigo: begin\nfunc F() {}\n",
			want: 1,
		},
		{
			name: "prose beginning with the reserved token",
			src:  "package demo\n\n// gobigo notes about complexity\nfunc F() {}\n",
			want: 1,
		},
		{
			name: "a compact line whose payload names no field",
			src:  "package demo\n\n// gobigo notes\nfunc F() {}\n",
			want: 1,
		},
		{
			name: "a compact line whose field carries no scope qualifier",
			src:  "package demo\n\n// gobigo Iterations: n\nfunc F() {}\n",
			want: 1,
		},
		{
			name: "a compact line whose field label is outside the vocabulary",
			src:  "package demo\n\n// gobigo Cost: Θ(1)\nfunc F() {}\n",
			want: 1,
		},
		{
			name: "a block-only field in compact form",
			src:  "package demo\n\n// gobigo Function: F\nfunc F() {}\n",
			want: 1,
		},
		{
			name: "a compact field list out of canonical order",
			src:  "package demo\n\n// gobigo Time (worst): Θ(n) | Time: Θ(1)\nfunc F() {}\n",
			want: 1,
		},
		{
			name: "a trailing annotation-like comment",
			src: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\tx := 1 // gobigo Time: Θ(1)\n" +
				"\t_ = x\n" +
				"}\n",
			want: 1,
		},
		{
			name: "an annotation-like comment sharing a line with another comment",
			src: "package demo\n" +
				"\n" +
				"func F() {\n" +
				"\t/* note */ // gobigo Time: Θ(1)\n" +
				"\tx := 1\n" +
				"\t_ = x\n" +
				"}\n",
			want: 1,
		},
		{
			name: "unsupported format versions",
			src: "package demo\n" +
				"\n" +
				"// gobigo2:begin\n" +
				"// gobigo:v2 Time: Θ(1)\n" +
				"// gobigo:begin v2\n" +
				"func F() {}\n",
			want: 3,
		},
		{
			name: "near-miss markers",
			src: "package demo\n" +
				"\n" +
				"// gobigo: begin\n" +
				"// gobigo notes\n" +
				"// gobigo Time no colon\n" +
				"func F() {}\n",
			want: 3,
		},
		{
			name: "a near-miss beside a valid annotation",
			src: "package demo\n" +
				"\n" +
				"// gobigo notes\n" +
				"// gobigo Time: Θ(1)\n" +
				"func F() {}\n",
			want:     1,
			stripped: "package demo\n\n// gobigo notes\nfunc F() {}\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, tt.src)
			requireComplete(t, p)

			if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != tt.want {
				t.Errorf("near-miss findings = %d, want %d: %v", got, tt.want, p.ownership.Findings)
			}
			if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 0 {
				t.Errorf("malformed findings = %d, want 0: %v", got, p.ownership.Findings)
			}
			// A near-miss alone never makes the file ineligible.
			if !p.ownership.Eligible {
				t.Errorf("snapshot is ineligible on a near-miss alone: %s", p.ownership.Reason)
			}
			if tt.stripped == "" {
				requireUnchanged(t, p, annotate.OutcomeUnchanged)
			} else {
				requireStripped(t, p, tt.stripped)
			}
			requireSameTokens(t, p)
		})
	}
}
