package annotate_test

import (
	"fmt"
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// These tests pin the serializer's payload safety rule: a payload the version-1
// grammar cannot carry is refused, and every payload it can carry is rendered
// verbatim. The refusals are written from the specification's rules rather than
// from the serializer's own behaviour — a newline breaks the physical line (S1),
// text that is not valid UTF-8 or carries a byte order mark is rejected by the Go
// parser outright, and a non-printable control character cannot be carried
// meaningfully by a comment (S4) — and the preservations are written from the
// rules that must not be narrowed by the correction: legitimate Unicode notation,
// marker-like text (S3), and the exact recovery of a wrapped value (S2).

// unsafePayload is one payload the grammar cannot carry, and the wording its
// refusal must name so the caller can tell what was wrong with it.
type unsafePayload struct {
	name string
	text string
	want string
}

// The control characters are written as escapes so the fixtures stay readable and
// this file remains valid source; the invalid encodings are built from explicit
// bytes, since a literal would not survive as written.
var unsafePayloads = []unsafePayload{
	{"NUL", "O(" + "\x00" + "1)", "non-printable control character"},
	{"vertical tab", "O(" + "\x0b" + "1)", "non-printable control character"},
	{"form feed", "O(" + "\x0c" + "1)", "non-printable control character"},
	{"bell", "O(" + "\x07" + "1)", "non-printable control character"},
	{"escape", "O(" + "\x1b[0m" + "1)", "non-printable control character"},
	{"carriage return", "O(" + "\r" + "1)", "newline"},
	{"delete", "O(" + "\x7f" + "1)", "non-printable control character"},
	{"C1 control", "O(\u00851)", "non-printable control character"},
	{"interior tab", "n\tm", "non-printable control character"},
	{"stray continuation byte", "O(" + string([]byte{0xff}) + "1)", "not valid UTF-8"},
	{"truncated sequence", "O(" + string([]byte{0xce}) + ")", "not valid UTF-8"},
	{"encoded surrogate", "O(" + string([]byte{0xed, 0xa0, 0x80}) + ")", "not valid UTF-8"},
	{"leading byte order mark", "\ufeffO(1)", "byte order mark"},
	{"embedded byte order mark", "O(\ufeff1)", "byte order mark"},
}

// TestSerializeRefusesUnrepresentablePayloads verifies that every payload the
// grammar cannot carry is refused in every position it could arrive in — a field
// label, a field value, or a continuation line — and in both the compact and the
// expanded form. Each refusal names the offending payload class, and a refusal
// never returns lines.
func TestSerializeRefusesUnrepresentablePayloads(t *testing.T) {
	positions := []struct {
		name  string
		field func(payload string) annotate.Field
	}{
		{
			name:  "value",
			field: func(p string) annotate.Field { return field("Time", p) },
		},
		{
			name: "label",
			field: func(p string) annotate.Field {
				return annotate.Field{Label: "Ti" + p + "me", Value: "O(1)"}
			},
		},
		{
			name: "continuation",
			field: func(p string) annotate.Field {
				return annotate.Field{
					Label:         "Time",
					Value:         "O(1)",
					Continuations: []string{p},
				}
			},
		},
	}

	for _, p := range unsafePayloads {
		for _, pos := range positions {
			for _, block := range []bool{true, false} {
				form := "compact"
				if block {
					form = "block"
				}
				t.Run(fmt.Sprintf("%s/%s/%s", p.name, pos.name, form), func(t *testing.T) {
					a := annotate.Annotation{
						Block:  block,
						Fields: []annotate.Field{pos.field(p.text)},
					}
					lines, err := annotate.Serialize(a)
					if err == nil {
						t.Fatalf("Serialize accepted the %s payload in a %s position; produced %q",
							p.name, pos.name, lines)
					}
					if len(lines) != 0 {
						t.Errorf("a refusal returned %d lines: %q", len(lines), lines)
					}
					if !strings.Contains(err.Error(), p.want) {
						t.Errorf("error does not name the %s payload: %v", p.name, err)
					}
				})
			}
		}
	}
}

// unicodeNotation is legitimate complexity notation: Greek letters, operators,
// superscripts and subscripts, and the Unicode replacement character. None of it
// is a control character or an invalid encoding, so the payload-safety rule must
// leave it untouched, and specification S2 requires that a wrapped value is
// recovered exactly from its field line and continuations.
var unicodeNotation = []struct {
	name  string
	value string
}{
	{"theta", "Θ(n log n)"},
	{"middle dot", "Θ(n·m)"},
	{"epsilon", "Θ(ε(n))"},
	{"superscript", "O(n²)"},
	{"subscript", "n₁ + n₂"},
	{"aleph", "ℵ₀"},
	{"integral", "O(∫ f) "},
	{"arrow", "n → ∞"},
	{"replacement character", "O(\ufffd)"},
	{"mixed script", "Θ(复雑 n)"},
	{"wrapped", "Θ(" + strings.Repeat("n·m log n ", 12) + "n)"},
}

// TestSerializePreservesUnicodeNotation verifies that legitimate Unicode
// complexity notation serializes in both forms, survives byte for byte, and is
// recovered exactly from the lines the serializer produced — including a value
// long enough that the serializer wraps it into continuation lines.
func TestSerializePreservesUnicodeNotation(t *testing.T) {
	for _, tc := range unicodeNotation {
		// The trailing-space case is not a legal value, so it is checked through
		// the recovery rule only where the value is legal.
		value := strings.TrimRight(tc.value, " ")
		for _, block := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/block=%v", tc.name, block), func(t *testing.T) {
				a := annotate.Annotation{Block: block, Fields: []annotate.Field{field("Time", value)}}
				lines, err := annotate.Serialize(a)
				if err != nil {
					t.Fatalf("Serialize refused legitimate notation %q: %v", value, err)
				}
				if got := recoveredValue(t, lines, "Time"); got != value {
					t.Errorf("value not recovered exactly:\n got %q\nwant %q\nlines %q", got, value, lines)
				}
				requireAllOwned(t, embedInFunction(lines))
			})
		}
	}
}

// TestSerializePreservesMarkerLikePayload verifies specification S3: a payload is
// opaque and follows its owned marker, so marker-like text inside a value is
// carried verbatim and never forms a delimiter. The payload here holds every
// marker of the vocabulary, and the serialized annotation must still be owned —
// and must still strip back to the original source, which is what proves the
// marker-like text did not turn into an extra delimiter.
func TestSerializePreservesMarkerLikePayload(t *testing.T) {
	value := markerLikeValue
	for _, a := range []annotate.Annotation{
		{Block: true, Separator: true, Fields: []annotate.Field{field("Time", value)}},
		{Fields: []annotate.Field{field("Time", value)}},
		{Block: true, Fields: []annotate.Field{{
			Label:         "Time",
			Value:         "O(1)",
			Continuations: []string{"gobigo:begin carried as prose"},
		}}},
	} {
		lines, err := annotate.Serialize(a)
		if err != nil {
			t.Fatalf("Serialize refused a marker-like payload: %v", err)
		}
		// Every marker the payload carries survives in the emitted lines.
		joined := strings.Join(lines, "\n")
		for _, marker := range []string{"gobigo:begin", "gobigo:end", "//", "gobigo|", "gobigo+"} {
			if !strings.Contains(joined, marker) {
				t.Errorf("marker-like text %q did not survive serialization: %q", marker, lines)
			}
		}
		requireAllOwned(t, embedInFunction(lines))
	}
}

// TestSerializedAnnotationIsOneOwnedUnitInPlace verifies the end-to-end guarantee
// for a successfully serialized annotation: the generated lines parse as Go
// source, the ownership validator classifies every generated line as owned, the
// candidate holds exactly one owned annotation unit, and stripping it restores the
// original bytes. Each case runs through the real insertion path in a placement
// context the planner accepts — a declaration summary, a statement block, and a
// compact statement annotation.
func TestSerializedAnnotationIsOneOwnedUnitInPlace(t *testing.T) {
	notation := "Θ(n·m log n)"
	cases := []struct {
		name  string
		src   string
		build func(t *testing.T, file syntax.File) []annotate.Request
	}{
		{
			name: "declaration summary",
			src:  payloadDeclarationSource,
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     funcNamed(t, file, "F"),
					Annotation: summary(field("Function", "F"), field("Time", notation)),
				}}
			},
		},
		{
			name: "statement block",
			src:  payloadStatementSource,
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target: findNode(t, file, isKind[*ast.AssignStmt]),
					Annotation: blockAnnotation(
						field("Time", notation),
						annotate.Field{
							Label:         "Subexpression",
							Value:         "f(x)·g(y)",
							Continuations: []string{"Local time: Θ(n·m log n)"},
						},
					),
				}}
			},
		},
		{
			name: "compact statement",
			src:  payloadStatementSource,
			build: func(t *testing.T, file syntax.File) []annotate.Request {
				return []annotate.Request{{
					Target:     findNode(t, file, isKind[*ast.AssignStmt]),
					Annotation: compact(field("Time", notation), field("Additional space", "O(1)")),
				}}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, tc.src)
			requireParsed(t, file)

			res := annotate.Insert(snap, file, tc.build(t, file))
			requireInserted(t, res)
			if len(res.Plan.Placements) != 1 {
				t.Fatalf("plan resolved %d placements, want 1", len(res.Plan.Placements))
			}
			generated := res.Plan.Placements[0].Lines

			// The candidate parses: a payload that put unparsable bytes into the
			// source would fail here rather than at insertion time.
			candidate := source.Snapshot{Path: snap.Path, Data: res.Data}
			files := syntax.Discover([]source.Snapshot{candidate})
			if len(files) != 1 {
				t.Fatalf("Discover returned %d files, want 1", len(files))
			}
			if !files[0].Complete {
				t.Fatalf("the annotated candidate does not parse: %v", files[0].Diagnostics)
			}

			// Every annotation-like comment in the candidate is owned, so no
			// generated line was left behind as a near-miss or a malformed region.
			ownerships := annotate.Discover([]source.Snapshot{candidate}, files)
			if len(ownerships) != 1 {
				t.Fatalf("Discover returned %d results, want 1", len(ownerships))
			}
			if !ownerships[0].Eligible {
				t.Fatalf("the annotated candidate is ineligible: %s", ownerships[0].Reason)
			}
			for _, f := range ownerships[0].Findings {
				if f.Class != annotate.ClassOwned {
					t.Errorf("generated line classified %v, want owned: %s", f.Class, f.Message)
				}
			}
			if got := countClass(ownerships[0].Findings, annotate.ClassOwned); got != len(generated) {
				t.Errorf("%d owned findings for %d generated lines", got, len(generated))
			}

			// Exactly one owned annotation unit covers the generated lines, and
			// removing it restores the original source exactly.
			stripped := annotate.Strip([]source.Snapshot{candidate}, files)
			if len(stripped) != 1 {
				t.Fatalf("Strip returned %d results, want 1", len(stripped))
			}
			if got := len(stripped[0].Removals); got != 1 {
				t.Errorf("candidate holds %d owned annotation units, want exactly 1", got)
			}
			requireRoundTrip(t, snap, res)
		})
	}
}

// TestEveryPreservedPayloadIsOneOwnedUnitInPlace sweeps every payload the
// serializer must preserve — each piece of Unicode notation, the wrapped value,
// and the marker-like text — through the real insertion path, and asserts the
// same three guarantees for each: the candidate parses, it holds exactly one
// owned annotation unit, and stripping it restores the original source.
func TestEveryPreservedPayloadIsOneOwnedUnitInPlace(t *testing.T) {
	values := append([]string{}, markerLikeValue)
	for _, tc := range unicodeNotation {
		values = append(values, strings.TrimRight(tc.value, " "))
	}

	for _, value := range values {
		t.Run(value, func(t *testing.T) {
			snap, file := discoverOne(t, payloadDeclarationSource)
			requireParsed(t, file)
			res := annotate.Insert(snap, file, []annotate.Request{{
				Target:     funcNamed(t, file, "F"),
				Annotation: summary(field("Time", value)),
			}})
			requireInserted(t, res)
			if len(res.Plan.Placements) != 1 {
				t.Fatalf("plan resolved %d placements, want 1", len(res.Plan.Placements))
			}

			candidate := source.Snapshot{Path: snap.Path, Data: res.Data}
			files := syntax.Discover([]source.Snapshot{candidate})
			if !files[0].Complete {
				t.Fatalf("the annotated candidate does not parse: %v", files[0].Diagnostics)
			}
			ownerships := annotate.Discover([]source.Snapshot{candidate}, files)
			if !ownerships[0].Eligible {
				t.Fatalf("the annotated candidate is ineligible: %s", ownerships[0].Reason)
			}
			for _, f := range ownerships[0].Findings {
				if f.Class != annotate.ClassOwned {
					t.Errorf("generated line classified %v, want owned: %s", f.Class, f.Message)
				}
			}
			stripped := annotate.Strip([]source.Snapshot{candidate}, files)
			if got := len(stripped[0].Removals); got != 1 {
				t.Errorf("candidate holds %d owned annotation units, want exactly 1", got)
			}
			requireRoundTrip(t, snap, res)
		})
	}
}

// markerLikeValue carries every marker of the vocabulary inside one value.
const markerLikeValue = "gobigo:begin // gobigo:end gobigo| gobigo+ gobigo:end:sep"

// payloadDeclarationSource is a function declaration with no owned annotation, so
// a declaration summary can be placed above it.
const payloadDeclarationSource = "package demo\n" +
	"\n" +
	"func F(n int) int {\n" +
	"\ttotal := 0\n" +
	"\tfor i := 0; i < n; i++ {\n" +
	"\t\ttotal += i\n" +
	"\t}\n" +
	"\treturn total\n" +
	"}\n"

// payloadStatementSource holds an expression statement the planner accepts as an
// anchor for expression-level information.
const payloadStatementSource = "package demo\n" +
	"\n" +
	"func F(x, y int) int {\n" +
	"\tresult := f(x) + g(y)\n" +
	"\treturn result\n" +
	"}\n"

// recoveredValue rebuilds one field's value from its serialized lines: the text
// after the field line's "label: " joined to every following continuation line
// with a single space. The compact form carries no field marker, so its value is
// read from the compact line's payload instead. This is the recovery
// specification S2 promises, so it is the check that wrapping never loses or
// reorders a byte.
func recoveredValue(t *testing.T, lines []string, label string) string {
	t.Helper()
	prefix := "// gobigo| " + label + ": "
	compactPrefix := "// gobigo " + label + ": "
	index := -1
	for i, line := range lines {
		if strings.HasPrefix(line, prefix) || strings.HasPrefix(line, compactPrefix) {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatalf("no line carrying %q among %q", label, lines)
	}
	line := strings.TrimPrefix(lines[index], prefix)
	line = strings.TrimPrefix(line, compactPrefix)
	chunks := []string{line}
	for _, line := range lines[index+1:] {
		chunk, ok := strings.CutPrefix(line, "// gobigo+ ")
		if !ok {
			break
		}
		chunks = append(chunks, chunk)
	}
	return strings.Join(chunks, " ")
}
