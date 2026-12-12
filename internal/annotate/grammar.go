package annotate

import (
	"fmt"
	"strings"
)

// reserved is the token the annotation format reserves for GoBigO's own
// comments. It is the only evidence ownership analysis accepts: a comment whose
// text begins with it can be annotation-like, and no other evidence — wording,
// position, proximity, complexity notation, or resemblance to a generated
// annotation — can make a comment owned.
const reserved = "gobigo"

// The markers that introduce each version-1 line form. The three delimiters
// carry no payload and match a whole line exactly; the three payload forms
// require exactly one space after the marker, because the compact marker and
// the field marker differ in exactly that one character.
const (
	markerCompact      = reserved
	markerBegin        = reserved + ":begin"
	markerField        = reserved + "|"
	markerContinuation = reserved + "+"
	markerEnd          = reserved + ":end"
	markerEndSeparator = reserved + ":end:sep"
)

// Form is one of the six version-1 annotation line forms of the ownership
// grammar.
type Form int

const (
	// FormCompact is "gobigo <field-list>": a one-line annotation.
	FormCompact Form = iota + 1
	// FormBegin is "gobigo:begin": opens a block annotation.
	FormBegin
	// FormField is "gobigo| <field>": one owned content line of a block.
	FormField
	// FormContinuation is "gobigo+ <text>": continues the preceding field.
	FormContinuation
	// FormEnd is "gobigo:end": closes a block without a generated separator.
	FormEnd
	// FormEndSeparator is "gobigo:end:sep": closes a block and owns the single
	// empty separator line that follows it.
	FormEndSeparator
)

// String renders a form for diagnostics and reports.
func (f Form) String() string {
	switch f {
	case FormCompact:
		return "compact"
	case FormBegin:
		return "begin"
	case FormField:
		return "field"
	case FormContinuation:
		return "continuation"
	case FormEnd:
		return "end"
	case FormEndSeparator:
		return "end:sep"
	default:
		return fmt.Sprintf("Form(%d)", int(f))
	}
}

// formOf matches one of the six version-1 line forms against a comment body.
//
// A body is a line comment's text after the "//" and any insignificant leading
// whitespace. The delimiters match the whole line exactly, so a delimiter
// carrying trailing whitespace states no form and is reported as a near-miss
// rather than owned.
//
// The compact form states it only when its payload satisfies payloadOK: an
// invalid compact payload states no owned form, and the line stays a preserved
// near-miss. The field and continuation markers are different: the marker
// itself names a block line, so a recognized marker states its form whatever
// its payload carries, and markerPayload returns the payload for the caller to
// validate. Outside a valid block such a line is a structural defect —
// malformed, not a near-miss — and inside a block an invalid payload fails the
// block's line rule.
func formOf(body string) (Form, string, bool) {
	switch body {
	case markerBegin:
		return FormBegin, "", true
	case markerEndSeparator:
		return FormEndSeparator, "", true
	case markerEnd:
		return FormEnd, "", true
	}
	if rest, ok := strings.CutPrefix(body, markerCompact+" "); ok && payloadOK(rest) {
		return FormCompact, rest, true
	}
	if rest, ok := markerPayload(body, markerField); ok {
		return FormField, rest, true
	}
	if rest, ok := markerPayload(body, markerContinuation); ok {
		return FormContinuation, rest, true
	}
	return 0, "", false
}

// markerPayload extracts the payload a field or continuation marker carries:
// the marker exactly, or the marker followed by exactly one space and the text
// after it. A marker followed by anything other than a space or the end of the
// line states no form and reports false.
func markerPayload(body, marker string) (string, bool) {
	if body == marker {
		return "", true
	}
	return strings.CutPrefix(body, marker+" ")
}

// payloadOK reports whether a payload-form line's payload satisfies the
// conservative v1 ownership contract: the payload is non-empty and carries no
// leading or trailing whitespace (specification S5: generated lines are free
// of trailing whitespace, and a continuation joins to its field with a single
// space).
//
// A payload failing the contract states no version-1 form: the line is reported
// as a near-miss and preserved rather than owned, because no generated line can
// carry such a payload and its presence signals a hand edit.
func payloadOK(rest string) bool {
	return noEdgeWhitespace(rest)
}

// noEdgeWhitespace reports whether s is non-empty and carries no leading or
// trailing whitespace. It states the ownership contract's whitespace rule in
// one place: a payload and every individual field value are held to the same
// rule, so whitespace validation is never duplicated or divergent.
func noEdgeWhitespace(s string) bool {
	if s == "" {
		return false
	}
	return !isEdgeSpace(s[0]) && !isEdgeSpace(s[len(s)-1])
}

// isEdgeSpace reports whether b is whitespace the ownership contract rejects
// at a payload or field-value edge.
func isEdgeSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r'
}

// annotationLike reports whether a comment body begins with the reserved token.
//
// Only a "//" comment can be annotation-like: the format generates no block
// comment, so a "/* ... */" comment is never annotation-like and stays an
// ordinary developer comment.
func annotationLike(body string) bool {
	return strings.HasPrefix(body, reserved)
}

// fieldSpec is one entry of the canonical field vocabulary: a label, its
// canonical rank, and the constraints the vocabulary places on where the label
// may appear and how often it may repeat.
type fieldSpec struct {
	// label is the field's rendered label.
	label string
	// rank is the label's position in the canonical serialization order.
	rank int
	// blockOnly reports whether the label is available in the block form only.
	blockOnly bool
	// scoped reports whether the label's value carries a mandatory scope
	// qualifier.
	scoped bool
	// repeatable reports whether the label may appear more than once in one
	// annotation, each appearance starting a new group. Subexpression is the
	// only repeatable label: section 5.5 keeps several subexpression results
	// inside one block by repeating it, each group carrying its continuation
	// lines. Every other label is nonrepeatable.
	repeatable bool
	// symbol reports whether the label names the annotation's symbol. Function
	// and Method are alternative labels for that one role: an annotation names
	// a single symbol, so the two never belong to the same annotation, and
	// neither is ordered against the other.
	symbol bool
}

// fields is the canonical field vocabulary of the annotation specification,
// section 2.8, in canonical order. It is the single source of truth for the
// vocabulary: the ownership validator reads it here, and the future annotation
// serializer will read it from here too, so the grammar exists once.
//
// Function and Method share the first rank as alternative symbol labels: an
// annotation names a single symbol, so a block carries one of the two, never
// both, and the two labels are not ordered against each other.
var fields = []fieldSpec{
	{label: "Function", rank: 1, blockOnly: true, symbol: true},
	{label: "Method", rank: 1, blockOnly: true, symbol: true},
	{label: "Input size", rank: 2, blockOnly: true},
	{label: "Time", rank: 3},
	{label: "Time (best)", rank: 4},
	{label: "Time (worst)", rank: 5},
	{label: "Time (expected)", rank: 6},
	{label: "Time (amortized)", rank: 7},
	{label: "Local time", rank: 8},
	{label: "Cumulative time", rank: 9},
	{label: "Iterations", rank: 10, scoped: true},
	{label: "Evaluations", rank: 11, scoped: true},
	{label: "Executions", rank: 12, scoped: true},
	{label: "Additional space", rank: 13},
	{label: "Output space", rank: 14},
	{label: "Total space", rank: 15},
	{label: "Stack space", rank: 16},
	{label: "Peak retained", rank: 17},
	{label: "Cumulative allocation", rank: 18},
	{label: "Subexpression", rank: 19, blockOnly: true, repeatable: true},
	{label: "Bound", rank: 20, blockOnly: true},
	{label: "Assumptions", rank: 21, blockOnly: true},
	{label: "Limitations", rank: 22, blockOnly: true},
	{label: "Reason", rank: 23, blockOnly: true},
	{label: "Improvement", rank: 24, blockOnly: true},
	{label: "Trade-off", rank: 25, blockOnly: true},
	{label: "Prerequisites", rank: 26, blockOnly: true},
}

// scopes is the closed vocabulary of scope qualifiers a count field's value
// carries. Time and space measures take no scope qualifier: their scope is fixed
// by the label and by the target the annotation describes.
var scopes = []string{"total", "per execution", "per evaluation", "per outer iteration"}

// lookupField returns the vocabulary entry for a label, and reports whether the
// label is in the vocabulary at all.
func lookupField(label string) (fieldSpec, bool) {
	for _, f := range fields {
		if f.label == label {
			return f, true
		}
	}
	return fieldSpec{}, false
}

// parseField splits one field into its label and value, and reports whether the
// text has the shape "label: value": a non-empty label containing neither ':'
// nor '|', exactly one space after the colon, and a value that is non-empty and
// carries no whitespace at either edge.
//
// Every individual field value is held to the same whitespace contract a whole
// payload is, stated once in noEdgeWhitespace: a value that starts or ends with
// whitespace is not one a generated field line can hold, whatever surrounds it.
// This matters inside a compact field list, where the split on " | " can leave
// such whitespace on a value the overall payload check never sees.
//
// The value is opaque text from here on. Nothing in this package parses a
// complexity bound or a mathematical expression.
func parseField(text string) (string, string, bool) {
	colon := strings.IndexByte(text, ':')
	if colon <= 0 {
		return "", "", false
	}
	label := text[:colon]
	if strings.ContainsAny(label, ":|") {
		return "", "", false
	}
	// Exactly one space separates the label from the value, and the value
	// itself must satisfy the whitespace contract: never empty, never carrying
	// leading or trailing whitespace.
	rest := text[colon+1:]
	if rest == "" || rest[0] != ' ' {
		return "", "", false
	}
	value := rest[1:]
	if !noEdgeWhitespace(value) {
		return "", "", false
	}
	return label, value, true
}

// validateField validates one field against the canonical vocabulary for the
// form that carries it. It returns the vocabulary entry and an empty message
// when the field is valid.
func validateField(text string, block bool) (fieldSpec, string) {
	label, value, ok := parseField(text)
	if !ok {
		return fieldSpec{}, fmt.Sprintf("field %q is not of the form \"label: value\"", text)
	}
	return validateLabelled(label, value, block)
}

// validateLabelled validates one label and its value against the canonical
// vocabulary for the form that carries them, and is the single statement of the
// vocabulary rules: a label must be in the vocabulary, a block-only label must
// not appear in the compact form, and a count field's value must carry its scope
// qualifier.
//
// It exists so a caller holding a label and a value separately can be held to
// exactly the rule a rendered line is held to. Validating the two only after
// concatenating them into "label: value" would let a label that is not in the
// vocabulary be re-read as part of a value, because the split lands on the first
// colon it finds; the serializer therefore validates through this function and
// never through the concatenated form.
func validateLabelled(label, value string, block bool) (fieldSpec, string) {
	spec, ok := lookupField(label)
	if !ok {
		return fieldSpec{}, fmt.Sprintf("field label %q is not in the canonical vocabulary", label)
	}
	if spec.blockOnly && !block {
		return fieldSpec{}, fmt.Sprintf("field %q is available in the block form only", label)
	}
	if spec.scoped && !hasScope(value) {
		return fieldSpec{}, fmt.Sprintf("field %q value %q carries no scope qualifier", label, value)
	}
	return spec, ""
}

// hasScope reports whether a count field's value ends with one of the scope
// qualifiers, preceded by non-empty text.
func hasScope(value string) bool {
	for _, scope := range scopes {
		if rest, ok := strings.CutSuffix(value, " ("+scope+")"); ok && rest != "" {
			return true
		}
	}
	return false
}

// fieldOrder tracks canonical field order, repeated labels, and the symbol
// label across the fields of one annotation. A compact annotation tracks its
// whole field list at once; a block annotation tracks its field lines as it
// walks them, because every block content line is validated independently.
type fieldOrder struct {
	previous fieldSpec
	have     bool
	// symbol is the symbol label already recorded, empty until a Function or
	// Method field is seen.
	symbol string
}

// check records one validated field and reports whether it continues the
// annotation's canonical order.
//
// A nonrepeatable label may appear only once. A repeatable label — Subexpression
// — may appear again to start a new group (section 5.5), but only in canonical
// order relative to every other field: the canonical order is preserved, so a
// repeated group may not reappear after a higher-ranked field. Function and
// Method are alternative labels for the annotation's single symbol, so an
// annotation carries one of the two and never both.
func (o *fieldOrder) check(spec fieldSpec) string {
	if o.have {
		switch {
		case spec.label == o.previous.label:
			if !spec.repeatable {
				return fmt.Sprintf("field %q is repeated", spec.label)
			}
		case spec.rank < o.previous.rank:
			return fmt.Sprintf("field %q is out of canonical order after %q", spec.label, o.previous.label)
		}
	}
	if spec.symbol {
		if o.symbol != "" && o.symbol != spec.label {
			return fmt.Sprintf("fields %q and %q are alternative symbol labels; one annotation names a single symbol", o.symbol, spec.label)
		}
		o.symbol = spec.label
	}
	o.previous, o.have = spec, true
	return ""
}

// validateCompact validates a compact line's payload as a " | "-separated field
// list, and returns an empty message when the list is valid.
//
// Splitting on " | " is what enforces the rule that a compact value must not
// contain the separator: a value holding it would split into a remainder that
// is not itself a valid field.
func validateCompact(payload string) string {
	var order fieldOrder
	for _, text := range strings.Split(payload, " | ") {
		spec, msg := validateField(text, false)
		if msg != "" {
			return msg
		}
		if msg := order.check(spec); msg != "" {
			return msg
		}
	}
	return ""
}
