// Package report renders GoBigO's read-only analysis results for a terminal.
//
// It owns presentation only: display paths, bound rendering, control-character
// escaping, and text wrapping. It classifies nothing, reads and writes nothing,
// holds no state between calls, and produces the same text for the same input,
// so a report never depends on when, where, or by whom it was produced.
//
// Escaping is what makes a report safe to print. A target, a filename, and a
// diagnostic can all carry text the source or the file system supplied, and a
// control character in any of them would otherwise reach the terminal as a
// control sequence. Escape renders those bytes visibly instead, so what a report
// prints is always what it means to print.
package report

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// Width is the column a report line is wrapped at.
const Width = 88

// Bound renders a bound the way a reader reads it: Θ(1) for a supported tight
// bound, Θ(1) (conditional) when the bound rests on a stated assumption, and
// unknown when no bound is supported. An unsupported bound never renders as a
// constant, so an absent result cannot read as a cheap one.
func Bound(bound analysis.Bound) string {
	if !bound.Supported() {
		return "unknown"
	}
	rendered := bound.Kind.String() + "(" + bound.Expression + ")"
	if bound.Certainty == analysis.CertaintyConditional {
		rendered += " (conditional)"
	}
	return rendered
}

// Path renders the display path of one absolute physical path: the path relative
// to origin with slash separators when it lies beneath origin, and the absolute
// physical path otherwise. Control characters are escaped, so a filename cannot
// inject a control sequence into a terminal.
func Path(origin, path string) string {
	return Escape(RawPath(origin, path))
}

// RawPath returns the slash-separated path before terminal escaping.
// JSON needs the original text so that a literal escape sequence and a
// control character remain distinct.
func RawPath(origin, path string) string {
	display := filepath.ToSlash(path)
	if relative, err := filepath.Rel(origin, path); err == nil && !escapesBase(relative) {
		display = filepath.ToSlash(relative)
	}
	return display
}

// Escape renders text with every control character and every invalid UTF-8 byte
// replaced by its \xNN byte spelling. The control range is the whole of Unicode's
// Cc: C0, DEL, and C1 (U+0080-U+009F), so a C1 control such as U+009B cannot
// reach a terminal as a command either. Every other rune is ordinary text,
// including Θ, em dashes, and non-Latin scripts, and is left alone. Text that is
// already safe is returned unchanged.
func Escape(text string) string {
	if !unsafeBytes(text) {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	for index := 0; index < len(text); {
		value, size := utf8.DecodeRuneInString(text[index:])
		switch {
		case invalid(value, size) || control(value):
			// Every byte of the rune is spelled out, so a multi-byte control
			// character reads as the bytes it was rather than losing them.
			for offset := 0; offset < size; offset++ {
				out.WriteString(escaped(text[index+offset]))
			}
		default:
			out.WriteString(text[index : index+size])
		}
		index += size
	}
	return out.String()
}

// Wrap lays text out over lines no wider than Width, starting every line with
// prefix. Words are never broken, so a single long word can exceed Width; Escape
// must have run first, so no wrapped line carries a control character.
func Wrap(prefix, text string) string {
	return strings.Join(wrapLines(prefix, prefix, text), "\n")
}

// WrapUnder lays text out over lines no wider than Width, starting the first line
// with prefix and continuing every following line under prefix's own text, so a
// labelled entry reads as one item. As with Wrap, words are never broken and the
// text must already be escaped.
func WrapUnder(prefix, text string) string {
	return strings.Join(wrapLines(prefix, strings.Repeat(" ", len(prefix)), text), "\n")
}

// wrapLines lays text out over lines no wider than Width, starting the first line
// with first and every following line with rest.
func wrapLines(first, rest, text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	var lines []string
	line := first
	for _, word := range strings.Fields(text) {
		switch {
		case line == first:
			line += word
		case len(line)+1+len(word) <= Width:
			line += " " + word
		default:
			lines = append(lines, line)
			line = rest + word
		}
	}
	return append(lines, line)
}

// unsafeBytes reports whether text carries a byte that must be escaped: an
// invalid UTF-8 byte or a control character. Nothing GoBigO prints is indented
// with a tab, so a tab in a target or a diagnostic is escaped too.
func unsafeBytes(text string) bool {
	for index := 0; index < len(text); {
		value, size := utf8.DecodeRuneInString(text[index:])
		if invalid(value, size) || control(value) {
			return true
		}
		index += size
	}
	return false
}

// control reports whether a rune is a control character: one of C0, DEL, or the
// C1 range. C1 matters because a terminal that honours eight-bit controls reads
// U+009B as a command that erases a line.
func control(value rune) bool {
	return value < 0x20 || (value >= 0x7f && value <= 0x9f)
}

// invalid reports whether a decoded rune is the replacement character decoded
// from a byte sequence that is not valid UTF-8. A one-byte rune is ordinary
// ASCII, so the size alone does not decide it.
func invalid(value rune, size int) bool {
	return value == utf8.RuneError && size <= 1
}

// escaped renders one byte as its \xNN spelling.
func escaped(value byte) string { return fmt.Sprintf(`\x%02x`, value) }

// escapesBase reports whether a relative path climbs out of the directory it was
// made relative to.
func escapesBase(relative string) bool {
	return relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
