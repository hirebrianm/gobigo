package annotate

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file serializes caller-supplied annotation information into the owned
// comment lines of the version-1 grammar. It is the write half of the reversible
// annotation engine: Serialize turns an Annotation into the exact lines that
// ownership analysis classifies as owned, and it does so through the same
// vocabulary and field grammar the ownership validator reads, so a serialized
// annotation and its validation can never disagree.
//
// Field values are opaque complexity information supplied by the caller. Nothing
// here interprets a bound, parses a mathematical expression, or calculates a
// complexity class; a value is text that is validated for grammar and rendered
// verbatim.

// wrapWidth is the column budget a serialized block line is wrapped to, per
// specification S2. The budget is applied to the comment content — the marker,
// label, and payload — not to the target's indentation, which insertion adds; a
// deeply indented annotation can therefore run slightly past this width. The
// width is a readability guideline only: it never changes what a line owns or how
// it round-trips.
const wrapWidth = 100

// Field is one annotation field supplied by the caller: a label from the
// canonical vocabulary of specification section 2.8, an opaque value, and any
// owned continuation lines that extend the field.
//
// Value is a single line of opaque text. The serializer wraps an overflowing
// value into owned continuation lines (specification S2) when the caller supplies
// none of its own; caller-supplied Continuations are emitted after the field line
// unchanged, so a Subexpression field can carry its cost detail as continuation
// lines (specification section 5.5).
//
// A value or continuation the grammar cannot carry is rejected rather than emitted
// — a raw newline, text that is not valid UTF-8, a byte order mark, or a
// non-printable control character (checkPayload) — so no payload can inject an
// unowned line or put unparsable bytes into the source. Everything else is carried
// verbatim, including legitimate Unicode notation and marker-like text.
type Field struct {
	// Label names the field. It must be one of the canonical vocabulary labels.
	Label string
	// Value is the field's opaque, single-line content.
	Value string
	// Continuations are owned continuation lines extending this field, emitted
	// after the field line. They carry free prose, not fields.
	Continuations []string
}

// Annotation is the caller-supplied complexity information for one target,
// rendered as either a compact single line or an expanded block.
//
// The rendering is a deterministic function of the record: fields are emitted in
// the canonical order of section 2.8 regardless of the order they were supplied
// in, and identical input always produces identical lines.
type Annotation struct {
	// Fields are the annotation's fields. At least one is required.
	Fields []Field
	// Block reports whether to render an expanded block instead of a single
	// compact line. A block carries block-only fields, continuation lines, and
	// the delimiter lines; a compact line carries neither.
	Block bool
	// Separator reports whether a block declares ownership of the single blank
	// separator line that follows it, closing with "gobigo:end:sep" instead of
	// "gobigo:end". Declaration summaries set it so the block never becomes the
	// declaration's documentation; statement annotations and compact lines leave
	// it false. It is meaningful only when Block is true.
	Separator bool
}

// Serialize renders an annotation into its owned comment lines, in source order,
// without indentation or line terminators: insertion supplies both. Every returned
// line states exactly one version-1 line form and is classified owned by the
// ownership validator, so serialization and ownership never disagree.
//
// Serialize reads nothing, writes nothing, and never mutates its input. It
// returns an error naming the offending field or payload when the annotation
// cannot be rendered into valid version-1 grammar — an unknown label, an invalid
// value or scope qualifier, a duplicate or mutually exclusive field, a compact
// value colliding with the field separator, or a payload the grammar cannot carry
// (a newline, invalid UTF-8, a byte order mark, or a non-printable control
// character).
func Serialize(a Annotation) ([]string, error) {
	if len(a.Fields) == 0 {
		return nil, errors.New("annotation has no fields")
	}
	if a.Block {
		return serializeBlock(a)
	}
	// A compact line is a single line and owns no separator, so a request for one
	// is refused rather than silently dropped: the caller would otherwise believe
	// a separator was rendered when the compact form cannot carry it.
	if a.Separator {
		return nil, errors.New("a compact annotation cannot declare separator ownership; only an expanded block owns a separator")
	}
	return serializeCompact(a)
}

// serializeBlock renders an expanded block: the begin delimiter, one field line
// and its continuations per field in canonical order, and the end delimiter — the
// separator form when the annotation declares a separator.
func serializeBlock(a Annotation) ([]string, error) {
	ordered, err := orderFields(a.Fields, true)
	if err != nil {
		return nil, err
	}
	lines := []string{renderLine(markerBegin, "")}
	for _, f := range ordered {
		field, err := fieldLines(f)
		if err != nil {
			return nil, err
		}
		lines = append(lines, field...)
	}
	end := markerEnd
	if a.Separator {
		end = markerEndSeparator
	}
	return append(lines, renderLine(end, "")), nil
}

// serializeCompact renders a single compact line: the fields joined by the " | "
// separator in canonical order. A compact line carries no continuation and no
// block-only field, and no value may contain the separator.
func serializeCompact(a Annotation) ([]string, error) {
	ordered, err := orderFields(a.Fields, false)
	if err != nil {
		return nil, err
	}
	parts := make([]string, 0, len(ordered))
	for _, f := range ordered {
		if len(f.Continuations) > 0 {
			return nil, fmt.Errorf("field %q carries continuation lines, which the compact form cannot render; use the block form", f.Label)
		}
		if strings.Contains(f.Value, " | ") {
			return nil, fmt.Errorf("compact field %q value %q contains the field separator %q; use the block form, whose values may contain it", f.Label, f.Value, " | ")
		}
		parts = append(parts, f.Label+": "+f.Value)
	}
	payload := strings.Join(parts, " | ")
	// The payload is re-validated with the same compact validator the ownership
	// analyzer uses, so a value that only the join could destabilize — a value
	// ending or beginning with a pipe — is refused rather than emitted.
	if msg := validateCompact(payload); msg != "" {
		return nil, fmt.Errorf("compact annotation: %s", msg)
	}
	return []string{renderLine(markerCompact, payload)}, nil
}

// renderLine renders one owned line: the "//" prefix, the form's marker, and the
// payload when the form carries one. Delimiter markers carry no payload.
func renderLine(marker, payload string) string {
	if payload == "" {
		return "// " + marker
	}
	return "// " + marker + " " + payload
}

// orderFields validates every field against the canonical vocabulary for the form
// that carries it, sorts the fields into canonical order, and enforces the
// duplicate, symbol-exclusivity, and canonical-order rules of the field grammar.
// It returns the fields in canonical order.
//
// Sorting is what makes serialization a deterministic function of the record: the
// caller may supply fields in any order, and the rendered annotation is always in
// the canonical order of section 2.8. A stable sort preserves the caller's order
// among fields that share a rank, which is what keeps repeated Subexpression
// groups in the order they were given.
func orderFields(fields []Field, block bool) ([]Field, error) {
	ordered := make([]Field, len(fields))
	copy(ordered, fields)

	// The line-structure, vocabulary, and continuation rules are checked first,
	// by label, before any sorting. The label is validated on its own and never
	// through the concatenated "label: value" form: concatenating first would let
	// a label that is not in the vocabulary be re-read as part of a value, because
	// the split lands on the first colon it finds.
	for _, f := range ordered {
		if f.Label == "" {
			return nil, errors.New("field has an empty label")
		}
		if err := checkPayload(f.Label); err != nil {
			return nil, fmt.Errorf("field label: %w", err)
		}
		if _, ok := lookupField(f.Label); !ok {
			return nil, fmt.Errorf("field label %q is not in the canonical vocabulary", f.Label)
		}
		if err := checkPayload(f.Value); err != nil {
			return nil, fmt.Errorf("field %q value: %w", f.Label, err)
		}
		if !noEdgeWhitespace(f.Value) {
			return nil, fmt.Errorf("field %q value must be non-empty and carry no leading or trailing whitespace", f.Label)
		}
		for _, c := range f.Continuations {
			if err := checkPayload(c); err != nil {
				return nil, fmt.Errorf("field %q continuation: %w", f.Label, err)
			}
			if !noEdgeWhitespace(c) {
				return nil, fmt.Errorf("field %q continuation must be non-empty and carry no leading or trailing whitespace", f.Label)
			}
		}
	}

	sort.SliceStable(ordered, func(i, j int) bool {
		ri, _ := lookupField(ordered[i].Label)
		rj, _ := lookupField(ordered[j].Label)
		return ri.rank < rj.rank
	})

	// The scope, block-form, canonical-order, duplicate, and symbol-exclusivity
	// rules are the ones the ownership validator enforces, read from the same
	// vocabulary and applied to the label and value separately.
	var order fieldOrder
	for _, f := range ordered {
		spec, msg := validateLabelled(f.Label, f.Value, block)
		if msg != "" {
			return nil, fmt.Errorf("field %q: %s", f.Label, msg)
		}
		if msg := order.check(spec); msg != "" {
			return nil, errors.New(msg)
		}
	}
	return ordered, nil
}

// checkPayload rejects a payload the version-1 grammar cannot carry. It is the
// serializer's single payload gate, applied to every label, value, and
// continuation line in both forms, and it refuses four classes:
//
//   - A raw newline or carriage return would end the comment and start an unowned
//     line — injecting source or a delimiter the validator never saw — so it is
//     refused rather than emitted (specification S1).
//   - Text that is not valid UTF-8 is emitted verbatim into Go source, where the
//     parser rejects it outright, so the whole snapshot would stop parsing and
//     become ineligible for ownership analysis.
//   - A non-printable control character — a C0 control such as NUL or ESC, DEL,
//     or a C1 control — is refused rather than escaped (specification S4). NUL
//     is a control the Go parser also rejects outright; the rest a comment cannot
//     carry meaningfully. Escaping was weighed and not chosen: it would introduce
//     a second payload encoding that neither the ownership grammar nor the
//     stripping engine reads back, and nothing in the pipeline unescapes one, so
//     a refusal is the correction that keeps one grammar and one verbatim
//     rendering. Refusing is also strictly stronger than escaping for the rule's
//     purpose, since no control character is ever emitted either way.
//   - A byte order mark is refused wherever it appears. The Go parser accepts
//     U+FEFF only as the very first byte of a file, and a generated line is never
//     there, so a BOM in a payload always makes the source unparsable.
//
// Everything else a caller may supply is carried verbatim: legitimate Unicode
// complexity notation is untouched, because the rule refuses controls and invalid
// encodings, never a letter, mark, number, punctuation, symbol, or space.
// Marker-like text is allowed for the same reason: a payload is opaque and
// follows its owned marker, so it can never form a delimiter (specification S3).
func checkPayload(payload string) error {
	if strings.ContainsAny(payload, "\n\r") {
		return errors.New("payload contains a newline, which would inject an unowned line; supply one line per field")
	}
	for i := 0; i < len(payload); {
		// Decoding one rune at a time is what separates the two conditions that
		// both report RuneError: an invalid byte decodes to RuneError with a width
		// of one, while a genuine U+FFFD decodes to RuneError with a width of three
		// and is legitimate text.
		r, size := utf8.DecodeRuneInString(payload[i:])
		if r == utf8.RuneError && size <= 1 {
			return fmt.Errorf("payload is not valid UTF-8 at byte %d, which the Go parser would reject outright", i)
		}
		if r == '\uFEFF' {
			return fmt.Errorf("payload carries a byte order mark at byte %d, which the Go parser rejects inside a comment", i)
		}
		if unicode.Is(unicode.Cc, r) {
			return fmt.Errorf("payload carries the non-printable control character %q at byte %d, which a comment cannot carry meaningfully", r, i)
		}
		i += size
	}
	return nil
}

// fieldLines renders one field and its continuations into owned lines. A field
// with caller-supplied continuations emits its value on the field line unchanged
// and appends those continuations; a field without them has an overflowing value
// wrapped into owned continuation lines (specification S2).
func fieldLines(f Field) ([]string, error) {
	if len(f.Continuations) > 0 {
		lines := []string{renderLine(markerField, f.Label+": "+f.Value)}
		for _, c := range f.Continuations {
			lines = append(lines, renderLine(markerContinuation, c))
		}
		return lines, nil
	}

	// A scoped field's value carries its mandatory scope qualifier, and the
	// ownership validator reads that qualifier from the field line itself.
	// Wrapping would move the qualifier onto a continuation line and leave the
	// field line stating no valid field, so a scoped value is emitted whole on
	// the field line and the column budget yields to correctness.
	if spec, _ := lookupField(f.Label); spec.scoped {
		return []string{renderLine(markerField, f.Label+": "+f.Value)}, nil
	}

	// Wrap the value so the field line and each continuation stay within the
	// column budget. The field line carries the marker and label; a continuation
	// carries the continuation marker and one space, which is the prefix a real
	// continuation line adds before its chunk.
	fieldBudget := wrapWidth - len(renderLine(markerField, f.Label+": "))
	contBudget := wrapWidth - len("// "+markerContinuation+" ")
	chunks := wrapValue(f.Value, fieldBudget, contBudget)
	// Wrapping splits on single spaces. A value holding a run of spaces can yield
	// a chunk with edge whitespace, which no generated continuation may carry, so
	// such a value is emitted unwrapped — the field validator already accepted it.
	for _, c := range chunks {
		if !noEdgeWhitespace(c) {
			chunks = []string{f.Value}
			break
		}
	}
	lines := make([]string, 0, len(chunks))
	lines = append(lines, renderLine(markerField, f.Label+": "+chunks[0]))
	for _, c := range chunks[1:] {
		lines = append(lines, renderLine(markerContinuation, c))
	}
	return lines, nil
}

// wrapValue splits a value into chunks that fit the column budget of the field
// line and of each continuation line, splitting at word boundaries. Joining the
// returned chunks with a single space recovers the value exactly: the split is
// performed on single spaces, so a value holding runs of spaces is preserved by
// the empty words a split produces and rejoining restores them. A word longer
// than its budget is emitted whole, since a word is never split.
func wrapValue(value string, fieldBudget, contBudget int) []string {
	if fieldBudget < 1 {
		fieldBudget = 1
	}
	if contBudget < 1 {
		contBudget = 1
	}
	if len(value) <= fieldBudget {
		return []string{value}
	}

	words := strings.Split(value, " ")
	var chunks []string
	var current []string
	size := 0
	budget := fieldBudget
	for _, w := range words {
		add := len(w)
		if len(current) > 0 {
			add++
		}
		if len(current) > 0 && size+add > budget {
			chunks = append(chunks, strings.Join(current, " "))
			current, size, budget = nil, 0, contBudget
			add = len(w)
		}
		current = append(current, w)
		size += add
	}
	if len(current) > 0 {
		chunks = append(chunks, strings.Join(current, " "))
	}
	return chunks
}
