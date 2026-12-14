package annotate

import (
	"bytes"
	"sort"
	"strings"

	"github.com/hirebrianm/gobigo/internal/exemption"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// bom is the UTF-8 byte order mark. It is not source text and not a token, so
// it never disqualifies a physical line from ownership and it is never inside a
// removal range.
var bom = []byte{0xef, 0xbb, 0xbf}

// The reasons a snapshot is ineligible for annotation modification. A reason is
// a report, never an error: the snapshot's bytes are preserved in full.
const (
	// reasonIncomplete reports a syntax parse that did not complete, so the
	// parser's comment map cannot be trusted for ownership.
	reasonIncomplete = "the source does not parse completely, so comment ownership cannot be trusted"
	// reasonPosition reports a retained comment whose physical position could
	// not be established, so ownership cannot be decided for the file.
	reasonPosition = "a comment's physical position cannot be established, so ownership cannot be decided"
	// reasonMalformed reports a malformed annotation region somewhere in the
	// file, which makes the whole file ineligible.
	reasonMalformed = "the file contains a malformed annotation region, so no byte of it may be removed"
)

// line is one physical line of a snapshot, carrying the offsets that let
// stripping remove or preserve its bytes exactly.
type line struct {
	// start is the offset of the line's first byte.
	start int
	// end is the offset just past the line's last content byte, before its
	// terminator.
	end int
	// next is the offset of the next line's first byte, or the length of the
	// snapshot for the final line.
	next int
}

// splitLines divides a snapshot into its physical lines.
//
// A line ends at a "\n"; a "\r" immediately before it belongs to that line's
// terminator, so CRLF, LF, and mixed-ending snapshots all split correctly and a
// carriage return is never mistaken for line content. A snapshot that does not
// end in "\n" has a final line with no terminator, and an empty snapshot has no
// lines at all.
func splitLines(data []byte) []line {
	if len(data) == 0 {
		return nil
	}
	lines := make([]line, 0, 8)
	start := 0
	for {
		index := bytes.IndexByte(data[start:], '\n')
		if index < 0 {
			lines = append(lines, line{start: start, end: len(data), next: len(data)})
			return lines
		}
		at := start + index
		end := at
		if at > start && data[at-1] == '\r' {
			end = at - 1
		}
		lines = append(lines, line{start: start, end: end, next: at + 1})
		if at+1 == len(data) {
			return lines
		}
		start = at + 1
	}
}

// lineIndexOf returns the index of the line containing offset, or -1 when the
// offset is not inside the snapshot.
func lineIndexOf(lines []line, offset int) int {
	index := sort.Search(len(lines), func(i int) bool { return lines[i].next > offset })
	if index < len(lines) && offset >= lines[index].start {
		return index
	}
	return -1
}

// hasBOM reports whether a snapshot opens with a UTF-8 byte order mark.
func hasBOM(data []byte) bool {
	return len(data) >= len(bom) && bytes.Equal(data[:len(bom)], bom)
}

// statement is what one physical line states about annotation ownership,
// established from a comment the parser retained and from the snapshot's own
// bytes.
type statement struct {
	// like reports whether the line carries an annotation-like comment.
	like bool
	// standalone reports whether only indentation precedes that comment.
	standalone bool
	// form is the version-1 line form the line states, or 0 when it states
	// none.
	form Form
	// spec is the vocabulary entry of a field line's single field, established
	// when the line states the field form.
	spec fieldSpec
	// valid reports whether the payload is valid for the form the line states.
	valid bool
	// reason explains an invalid payload, for the near-miss finding.
	reason string
	// position is the physical location of the comment's "//".
	position syntax.Position
}

// candidate reports whether the line is a candidate owned annotation line: an
// annotation-like comment on a physical line of its own whose text states one of
// the six version-1 line forms with a payload valid for that form.
//
// Being a candidate is not ownership. Whether a candidate is owned depends on
// its context: a compact line owns itself, and a block line is owned only inside
// a valid block.
func (s statement) candidate() bool {
	return s.like && s.standalone && s.form != 0 && s.valid
}

// commentFact is one comment the parser retained, resolved to the physical facts
// ownership analysis needs about it.
type commentFact struct {
	// position is the physical location of the comment's first byte.
	position syntax.Position
	// lineComment reports whether the comment opens with "//".
	lineComment bool
	// body is the comment's text after the "//" and any insignificant leading
	// whitespace, read from the snapshot's own bytes.
	body string
	// standalone reports whether only indentation precedes the comment on its
	// physical line.
	standalone bool
	// directive reports whether the comment's own bytes state a valid exemption
	// directive. Such a comment is the developer's text and not an annotation, so
	// it is never annotation-like and never owned.
	directive bool
}

// analysis is the per-snapshot state ownership analysis works over.
type analysis struct {
	data       []byte
	lines      []line
	statements []statement
	findings   []Finding
	// hasMalformed reports whether a malformed annotation region was found,
	// which makes the whole snapshot ineligible for modification.
	hasMalformed bool
}

// analyze classifies every annotation-like comment in one snapshot and returns
// the findings in source order, together with the owned units stripping may
// remove and the reason the snapshot is ineligible for modification.
//
// An empty reason means the snapshot is eligible. A snapshot whose syntax parse
// did not complete is not classified at all: ownership cannot be decided from a
// partial parse, so reporting a classification for one would be speculation.
func analyze(data []byte, file syntax.File) (findings []Finding, units []unit, reason string) {
	// Completeness is checked before anything else, including an empty snapshot:
	// ownership is never decided from a partial parse, and an empty snapshot is
	// not a Go file the parser accepted either.
	if !file.Complete {
		return nil, nil, reasonIncomplete
	}
	lines := splitLines(data)
	if len(lines) == 0 {
		return nil, nil, ""
	}

	a := &analysis{data: data, lines: lines}
	a.statements, reason = lineStatements(data, lines, file)
	if reason != "" {
		return nil, nil, reason
	}
	units = a.classify()
	if a.hasMalformed {
		// A malformed region makes the whole file ineligible, so a file that is
		// otherwise fully annotated is never stripped partially.
		return a.findings, nil, reasonMalformed
	}
	// Syntactic ownership is established, but applying it may not be permitted:
	// a removal plan that would disturb a protected build-constraint header or
	// directive association, or change a comment association the parser
	// established, is refused. The findings still report the owned lines —
	// ownership is a fact about the source — while the refusal denies only the
	// permission to modify. Both Discover and Strip see this, so they never
	// disagree about a file's eligibility.
	if reason := planRefusal(data, file, lines, a.findings, units); reason != "" {
		return a.findings, units, reason
	}
	return a.findings, units, ""
}

// lineStatements resolves every comment the parser retained to a physical line
// and records what each line states. It returns the reason the snapshot is
// ineligible when a position cannot be established.
func lineStatements(data []byte, lines []line, file syntax.File) ([]statement, string) {
	statements := make([]statement, len(lines))
	for _, group := range file.Comments {
		for _, comment := range group.List {
			// The physical position is resolved unadjusted, so a //line
			// directive cannot substitute a logical location for a physical
			// one.
			position := file.Physical(comment.Slash)
			index := lineIndexOf(lines, position.Offset)
			if !position.Valid() || index < 0 {
				return nil, reasonPosition
			}

			// The snapshot's bytes are the authority for line contents. The
			// parser's stored comment text is used only to say which comments
			// exist and where they begin, because it need not retain every
			// original byte.
			text := string(data[position.Offset:lines[index].end])
			standalone := indentationOnly(data, lines, index, position.Offset)
			fact := commentFact{
				position:   position,
				standalone: standalone,
				// A directive that shares its line with other content states no
				// exclusion, so it stays annotation-like and is reported as one.
				directive: standalone && exemption.Valid(text),
			}
			if strings.HasPrefix(text, "//") {
				fact.lineComment = true
				fact.body = strings.TrimLeft(text[2:], " \t")
			}
			statements[index] = statementOf(fact)
		}
	}
	return statements, ""
}

// statementOf records what one resolved comment states about its line.
//
// A comment stating a valid exemption directive is the developer's own text and
// not an annotation, so it is not annotation-like at all and produces no finding:
// reporting it as a near-miss would tell the developer their directive is malformed
// when check accepts it. The directive grammar is the one internal/exemption
// states, so the two packages never disagree about what a directive is.
func statementOf(fact commentFact) statement {
	s := statement{
		standalone: fact.standalone,
		position:   fact.position,
	}
	if !fact.lineComment || fact.directive || !annotationLike(fact.body) {
		return s
	}
	s.like = true
	// Ownership is decided only for a comment on a physical line of its own. A
	// comment sharing its line with source code or with another comment is
	// annotation-like but never ownership-eligible.
	if !fact.standalone {
		return s
	}
	form, payload, ok := formOf(fact.body)
	if !ok {
		return s
	}
	s.form = form
	switch form {
	case FormCompact:
		s.reason = validateCompact(payload)
		s.valid = s.reason == ""
	case FormField:
		var msg string
		s.spec, msg = validateField(payload, true)
		s.reason, s.valid = msg, msg == ""
	case FormContinuation:
		// A continuation carries free prose, which must be non-empty and carry
		// no whitespace at either edge: the marker states the form, but the
		// payload still has to satisfy the ownership contract.
		s.valid = payloadOK(payload)
		if !s.valid {
			s.reason = "a continuation payload must be non-empty and carry no leading or trailing whitespace"
		}
	default:
		// A delimiter carries no payload, and the delimiters match whole
		// lines exactly.
		s.valid = true
	}
	return s
}

// indentationOnly reports whether only indentation precedes offset on its
// physical line. A byte order mark is not source text and not a token, so it
// does not disqualify the line; a source token or another comment does.
func indentationOnly(data []byte, lines []line, index, offset int) bool {
	start := lines[index].start
	if index == 0 && hasBOM(data) {
		start += len(bom)
	}
	if offset < start {
		return false
	}
	for _, b := range data[start:offset] {
		if b != ' ' && b != '\t' {
			return false
		}
	}
	return true
}

// unit is one validated owned annotation unit: the contiguous run of physical
// lines stripping removes, including the separator line an end:sep marker owns.
type unit struct {
	// start is the offset of the unit's first byte.
	start int
	// end is the offset just past the unit's last byte.
	end int
}

// classify walks the snapshot's lines once, in source order, recording a finding
// for every annotation-like line and the owned units it establishes.
//
// A recognized standalone field or continuation marker outside a valid block is
// malformed even when its payload is invalid: the marker itself states a block
// form, so a line carrying it with no owning block is a structural defect, not
// merely a payload that fails the grammar. A malformed compact payload, by
// contrast, states no owned form and stays a preserved near-miss.
func (a *analysis) classify() []unit {
	var units []unit
	// A plain loop is required: closing a block advances the walk past the
	// block's own lines, which a range loop would silently ignore.
	for i := 0; i < len(a.lines); i++ {
		s := a.statements[i]
		switch {
		case !s.like:
			// An ordinary developer comment, executable source, or a blank
			// line: not an annotation finding.
		case !s.standalone:
			a.nearMiss(i, "only indentation may precede an owned annotation; this comment shares its physical line")
		case s.form == 0:
			a.nearMiss(i, "the comment states none of the six version-1 line forms")
		case s.form == FormBegin:
			next, u, ok := a.closeBlock(i)
			if ok {
				units = append(units, u)
			}
			// Resume after the block, or after the line that invalidated it,
			// so no line is reported twice.
			i = next - 1
		case s.form == FormCompact:
			if !s.valid {
				a.nearMiss(i, s.reason)
				break
			}
			a.owned(i, FormCompact, "compact annotation")
			units = append(units, unit{start: a.unitStart(i), end: a.lines[i].next})
		default:
			// An orphan field, continuation, end, or end:sep marker: malformed
			// regardless of the payload's validity.
			a.malformed(i, orphanMessage(s.form))
		}
	}
	return units
}

// closeBlock validates the block annotation opened at the begin line and returns
// the index the walk resumes at, the unit stripping may remove, and whether the
// block is valid.
//
// No line is classified until the whole block is validated: a block's content is
// owned only once the complete block proves valid, so a malformed region never
// carries a falsely owned finding. A valid block then classifies every line it
// owns; an invalid one classifies its whole region as malformed, reporting the
// line that invalidates the block with its reason and every annotation-like line
// from the begin marker to the end of the file as part of it.
//
// A failed block never resumes ordinary discovery. Nothing after the failed begin
// marker can be trusted to sit outside the unresolved block structure — a nested
// begin, a foreign comment, or an invalid field leaves the block's extent unknown
// — so the malformed region runs conservatively to the end of the file, and no
// line inside it receives an owned classification. An unclosed block is the same
// case with the failure at the begin marker itself.
func (a *analysis) closeBlock(begin int) (next int, u unit, ok bool) {
	var order fieldOrder
	sawField := false
	endIdx, sepIdx := -1, -1
	failIdx, failMsg := -1, ""
	for i := begin + 1; i < len(a.lines); i++ {
		s := a.statements[i]
		if !s.candidate() {
			failIdx, failMsg = i, "a block annotation contains a line that is not one of its own field or continuation lines"
			break
		}
		switch s.form {
		case FormField:
			if msg := order.check(s.spec); msg != "" {
				failIdx, failMsg = i, msg
			} else {
				sawField = true
			}
		case FormContinuation:
			if !sawField {
				failIdx, failMsg = i, "a continuation line has no preceding field line"
			}
		case FormEnd:
			endIdx = i
		case FormEndSeparator:
			separator := i + 1
			switch {
			case separator >= len(a.lines):
				failIdx, failMsg = i, "an end:sep marker declares a separator line the file does not have"
			case a.lines[separator].end != a.lines[separator].start:
				failIdx, failMsg = i, "the separator line an end:sep marker declares is not empty"
			default:
				endIdx, sepIdx = i, separator
			}
		default:
			failIdx, failMsg = i, "a block annotation contains a nested block annotation"
		}
		if failIdx >= 0 || endIdx >= 0 {
			break
		}
	}

	if endIdx >= 0 {
		// The complete block is valid: classify every line it owns.
		a.owned(begin, FormBegin, "block annotation opened here")
		for i := begin + 1; i <= endIdx; i++ {
			switch a.statements[i].form {
			case FormField:
				a.owned(i, FormField, "block annotation field line")
			case FormContinuation:
				a.owned(i, FormContinuation, "block annotation continuation line")
			case FormEnd:
				a.owned(i, FormEnd, "block annotation closed here")
			case FormEndSeparator:
				a.owned(i, FormEndSeparator,
					"block annotation closed here, owning the empty separator line that follows")
			}
		}
		end := endIdx
		if sepIdx >= 0 {
			end = sepIdx
		}
		return end + 1, unit{start: a.unitStart(begin), end: a.lines[end].next}, true
	}

	if failIdx < 0 {
		failIdx, failMsg = begin, "a block annotation is opened here and never closed"
	}
	// The malformed region runs from the begin marker to the end of the file,
	// and the walk does not resume: discovery never continues inside an
	// unresolved malformed block.
	for i := begin; i < len(a.lines); i++ {
		switch {
		case i == failIdx:
			a.malformed(i, failMsg)
		case a.statements[i].like:
			a.malformed(i, "the line is part of a malformed block annotation region")
		}
	}
	return len(a.lines), unit{}, false
}

// unitStart returns the offset a removal range for the line at index i begins
// at. A byte order mark is never inside a removal range, so a unit beginning on
// the snapshot's first line starts after the mark.
func (a *analysis) unitStart(i int) int {
	if i == 0 && hasBOM(a.data) {
		return a.lines[0].start + len(bom)
	}
	return a.lines[i].start
}

// orphanMessage explains a valid annotation line found outside a valid block.
func orphanMessage(form Form) string {
	switch form {
	case FormField:
		return "a field line appears outside a valid block annotation"
	case FormContinuation:
		return "a continuation line appears outside a valid block annotation"
	case FormEnd:
		return "an end marker appears with no block annotation to close"
	case FormEndSeparator:
		return "an end:sep marker appears with no block annotation to close"
	default:
		return "the annotation line appears outside a valid block annotation"
	}
}

// owned records one owned line.
func (a *analysis) owned(i int, form Form, message string) {
	a.findings = append(a.findings, Finding{
		Class:    ClassOwned,
		Form:     form,
		Position: a.statements[i].position,
		Message:  message,
	})
}

// malformed records one malformed annotation line. A malformed region makes the
// whole file ineligible for modification.
func (a *analysis) malformed(i int, message string) {
	a.hasMalformed = true
	a.findings = append(a.findings, Finding{
		Class:    ClassMalformed,
		Form:     a.statements[i].form,
		Position: a.linePosition(i),
		Message:  message,
	})
}

// linePosition returns the physical location a finding for the line at index i
// reports: the comment's own location where the line carries one, and the
// line's first byte otherwise.
//
// The fallback matters because the line that invalidates a block is not always a
// comment — a blank line or a line of executable source can do it. Such a line
// still reports an exact location from the snapshot's own line table, so no
// finding is ever left without one.
func (a *analysis) linePosition(i int) syntax.Position {
	if p := a.statements[i].position; p.Valid() {
		return p
	}
	return syntax.Position{Offset: a.lines[i].start, Line: i + 1, Column: 1}
}

// nearMiss records one annotation-like comment that is preserved untouched.
func (a *analysis) nearMiss(i int, message string) {
	a.findings = append(a.findings, Finding{
		Class:    ClassNearMiss,
		Form:     a.statements[i].form,
		Position: a.statements[i].position,
		Message:  message,
	})
}
