// Package preview renders the dry-run previews of the annotation workflow as
// unified diffs held in memory.
//
// The package exports one function, Unified, which compares two versions of one
// file and returns a unified diff of the differences. It is the presentation
// both previews will share: annotate will show the insertions it plans, strip
// will show the removals it plans, and neither needs a file, a child process, or
// a working tree to do so.
//
// Output depends only on the bytes it is given. There are no timestamps, no
// colors, no locale, no randomness, and no external tools, so the same inputs
// always produce the same patch. Input bytes are read, never modified, and
// nothing is read from or written to the file system.
//
// Changes are reported at line granularity with three lines of context, and
// hunks whose context windows touch or overlap are merged into one. Any pair of
// byte strings yields a patch that transforms the first into the second; the
// script it describes is a small edit script, not necessarily the shortest one.
// How lines are matched, and what that matching gives up, is documented in
// diff.go.
package preview

import "bytes"

// contextLines is the number of unchanged lines shown on each side of a change.
const contextLines = 3

// noNewlineMarker is the conventional marker written after a displayed line
// that has no line terminator.
const noNewlineMarker = "\\ No newline at end of file"

// Unified returns a unified diff of before and after, labelled with path, or
// nil when the two are byte-identical.
//
// path is the display name written into the --- and +++ headers. Callers pass a
// slash-separated path relative to the project root. The header holds the a/ or
// b/ prefix together with it, and the whole name is quoted C-style, the way Git
// writes such a path, when any byte of it is a control character, a double
// quote, or a backslash. That way no caller supplied byte can end a header line
// or start a second one, and an ordinary name — including a non-ASCII one — is
// still written exactly as given.
//
// The result is a header pair followed by hunks of three context lines, with no
// timestamps and no colors. File bytes are compared and reproduced exactly: line
// endings (LF, CRLF, and mixed), a leading byte-order mark, blank lines,
// Unicode text, and a missing final newline — which is reported with the
// conventional marker line — all pass through untouched.
//
// before and after are never modified and may be reused by the caller
// afterwards.
func Unified(path string, before, after []byte) []byte {
	if bytes.Equal(before, after) {
		return nil
	}
	beforeLines, afterLines := splitLines(before), splitLines(after)
	hunks := hunksFor(diff(beforeLines, afterLines))
	if len(hunks) == 0 {
		return nil
	}

	// The patch is usually far smaller than its inputs, so the buffer starts
	// small and grows rather than reserving room for either file.
	out := make([]byte, 0, 128)
	out = appendHeader(out, "--- ", "a/", path)
	out = appendHeader(out, "+++ ", "b/", path)
	for _, h := range hunks {
		out = h.render(out, beforeLines, afterLines)
	}
	return out
}

// splitLines divides data into lines, each carrying its own terminator. A
// trailing line without a terminator is a line, and a file with no bytes has no
// lines. The result shares memory with data, which stays the caller's.
//
// Lines are found by scanning rather than with a token scanner, so no line has a
// length limit and no token is bounded by a buffer.
func splitLines(data []byte) [][]byte {
	var lines [][]byte
	start := 0
	for i, c := range data {
		if c == '\n' {
			lines = append(lines, data[start:i+1])
			start = i + 1
		}
	}
	if start < len(data) {
		lines = append(lines, data[start:])
	}
	return lines
}

// appendHeader writes one header line: its marker, the name — the side prefix
// and the path together — and the line break. A name holding a byte a header
// cannot carry literally is quoted C-style, quotes included, so the whole name
// is inside them.
func appendHeader(out []byte, marker, prefix, path string) []byte {
	name := prefix + path
	out = append(out, marker...)
	if !needsQuoting(name) {
		return append(append(out, name...), '\n')
	}
	out = append(out, '"')
	out = appendQuoted(out, name)
	return append(out, '"', '\n')
}

// appendQuoted writes name C-style, escaping the bytes a header cannot carry
// literally. It is called between the two quotes.
func appendQuoted(out []byte, name string) []byte {
	for i := 0; i < len(name); i++ {
		switch c := name[i]; c {
		case '\t':
			out = append(out, '\\', 't')
		case '\n':
			out = append(out, '\\', 'n')
		case '\r':
			out = append(out, '\\', 'r')
		case '"', '\\':
			out = append(out, '\\', c)
		default:
			if c < 0x20 || c == 0x7f {
				out = appendEscaped(out, c)
				continue
			}
			out = append(out, c)
		}
	}
	return out
}

// needsQuoting reports whether path holds a byte that a patch reader could
// misread: a control character, DEL, a double quote, or a backslash. Bytes of a
// multi-byte Unicode sequence are all at or above 0x80, so an ordinary
// non-ASCII name is left alone.
func needsQuoting(path string) bool {
	for i := 0; i < len(path); i++ {
		if c := path[i]; c < 0x20 || c == 0x7f || c == '"' || c == '\\' {
			return true
		}
	}
	return false
}

// appendEscaped writes c as a three-digit octal escape.
func appendEscaped(out []byte, c byte) []byte {
	out = append(out, '\\')
	out = append(out,
		byte('0'+(c>>6&7)),
		byte('0'+(c>>3&7)),
		byte('0'+(c&7)),
	)
	return out
}
