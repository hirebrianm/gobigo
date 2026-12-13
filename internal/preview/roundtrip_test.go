package preview

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// The round-trip tests here answer the question the previews exist for: does the
// patch turn one version of a file into the other, in both directions? The
// applier below is an independent, deliberately literal reader — it shares no
// logic with the writer and refuses anything it cannot verify — so a passing
// round trip is evidence about the bytes, not about the diff code agreeing with
// itself.

const noNewlineText = `\ No newline at end of file`

// patchLine is one displayed line of a patch.
type patchLine struct {
	kind    byte // ' ', '-', or '+'
	content string
}

// patchHunk is one @@ region of a patch.
type patchHunk struct {
	oldStart, oldCount int
	newStart, newCount int
	lines              []patchLine
}

// position is the zero-based line the hunk's source side starts at. An empty
// side names the line before it, so its position is that line's own count.
func (h patchHunk) position(reverse bool) int {
	start, count := h.oldStart, h.oldCount
	if reverse {
		start, count = h.newStart, h.newCount
	}
	if count == 0 {
		return start
	}
	return start - 1
}

// applyPatch applies a patch to source and returns the result, or reports why it
// could not. With reverse set, the patch is applied backwards: its additions are
// removed and its removals restored.
func applyPatch(patch, source []byte, reverse bool) ([]byte, error) {
	src := testLines(source)
	patchLines := testLines(patch)
	if len(patchLines) < 2 {
		return nil, errors.New("patch has no header pair")
	}
	oldName, err := parseHeaderName(patchLines[0], "--- ", "a/")
	if err != nil {
		return nil, err
	}
	newName, err := parseHeaderName(patchLines[1], "+++ ", "b/")
	if err != nil {
		return nil, err
	}
	// The two sides carry the same path behind their a/ and b/ prefixes.
	if strings.TrimPrefix(oldName, "a/") != strings.TrimPrefix(newName, "b/") {
		return nil, fmt.Errorf("header names differ: %q and %q", oldName, newName)
	}

	var hunks []patchHunk
	for i := 2; i < len(patchLines); i++ {
		line := patchLines[i]
		switch line[0] {
		case '@':
			h, err := parseHunkHeader(strings.TrimSuffix(line, "\n"))
			if err != nil {
				return nil, err
			}
			hunks = append(hunks, h)
		case '\\':
			if !strings.HasPrefix(line, noNewlineText) {
				return nil, fmt.Errorf("unrecognised marker line %q", line)
			}
			if n := len(hunks); n == 0 || len(hunks[n-1].lines) == 0 {
				return nil, errors.New("marker line with no line to mark")
			}
			lines := hunks[len(hunks)-1].lines
			last := &lines[len(lines)-1]
			if strings.HasSuffix(last.content, "\n") {
				return nil, fmt.Errorf("marker line after terminated line %q", last.content)
			}
		case ' ', '-', '+':
			if n := len(hunks); n == 0 {
				return nil, errors.New("body line before any hunk")
			}
			// A displayed line that had no terminator is written without one and
			// followed by the marker, so the marker, not the patch's own line
			// break, says whether the content was terminated.
			marked := i+1 < len(patchLines) && strings.HasPrefix(patchLines[i+1], noNewlineText)
			content := line[1:]
			if marked {
				content = strings.TrimSuffix(content, "\n")
			} else if !strings.HasSuffix(content, "\n") {
				return nil, fmt.Errorf("patch body line %q is not terminated", line)
			}
			hunks[len(hunks)-1].lines = append(hunks[len(hunks)-1].lines, patchLine{kind: line[0], content: content})
		default:
			return nil, fmt.Errorf("unrecognised patch line %q", line)
		}
	}

	var out []string
	pos := 0
	for _, h := range hunks {
		removed, added := 0, 0
		for _, l := range h.lines {
			switch l.kind {
			case ' ':
				removed, added = removed+1, added+1
			case '-':
				removed++
			case '+':
				added++
			}
		}
		if removed != h.oldCount || added != h.newCount {
			return nil, fmt.Errorf("hunk at %d covers %d/%d lines, its range says %d/%d",
				h.oldStart, removed, added, h.oldCount, h.newCount)
		}

		at := h.position(reverse)
		if at < pos || at > len(src) {
			return nil, fmt.Errorf("hunk at line %d is out of order or past the end", at+1)
		}
		out = append(out, src[pos:at]...)
		pos = at
		for _, l := range h.lines {
			consumed := l.kind == ' ' || (l.kind == '-' && !reverse) || (l.kind == '+' && reverse)
			emitted := l.kind == ' ' || (l.kind == '-' && reverse) || (l.kind == '+' && !reverse)
			if consumed {
				if pos >= len(src) {
					return nil, errors.New("hunk runs past the end of the source")
				}
				if src[pos] != l.content {
					return nil, fmt.Errorf("line %d: source %q does not match patch %q", pos+1, src[pos], l.content)
				}
				pos++
			}
			if emitted {
				out = append(out, l.content)
			}
		}
	}
	out = append(out, src[pos:]...)
	return []byte(strings.Join(out, "")), nil
}

// mustApply applies a patch and fails the test if the reader refuses it.
func mustApply(t *testing.T, patch, source []byte, reverse bool) []byte {
	t.Helper()
	out, err := applyPatch(patch, source, reverse)
	if err != nil {
		t.Fatalf("applying patch %s: %v", direction(reverse), err)
	}
	return out
}

func direction(reverse bool) string {
	if reverse {
		return "in reverse"
	}
	return "forwards"
}

// parseHeaderName reads one header line and returns the name it carries, side
// prefix included. marker is "--- " or "+++ " and prefix the "a/" or "b/" the
// name must start with. It is deliberately literal: the name is either C-style
// quoted, in which case every escape must be one the writer emits, or plain, in
// which case it may not hold a byte a header cannot carry literally. A name that
// is not the expected shape is refused rather than trimmed into something usable.
func parseHeaderName(line, marker, prefix string) (string, error) {
	if !strings.HasPrefix(line, marker) {
		return "", fmt.Errorf("header %q does not start with %q", line, marker)
	}
	name := strings.TrimSuffix(line[len(marker):], "\n")
	if strings.HasPrefix(name, `"`) {
		unquoted, err := unquoteName(name)
		if err != nil {
			return "", err
		}
		name = unquoted
	} else {
		for i := 0; i < len(name); i++ {
			if c := name[i]; c < 0x20 || c == 0x7f || c == '"' {
				return "", fmt.Errorf("name %q holds %#x unquoted", name, c)
			}
		}
	}
	if !strings.HasPrefix(name, prefix) {
		return "", fmt.Errorf("name %q does not start with %q", name, prefix)
	}
	return name, nil
}

// unquoteName decodes a C-style quoted name, closing quote included.
func unquoteName(quoted string) (string, error) {
	if len(quoted) < 2 || !strings.HasSuffix(quoted, `"`) {
		return "", fmt.Errorf("quoted name %q is not closed", quoted)
	}
	var out []byte
	for i := 1; i < len(quoted)-1; {
		c := quoted[i]
		if c != '\\' {
			if c == '"' {
				return "", fmt.Errorf("quoted name %q holds an unescaped quote", quoted)
			}
			out = append(out, c)
			i++
			continue
		}
		i++
		if i >= len(quoted)-1 {
			return "", fmt.Errorf("quoted name %q ends with a backslash", quoted)
		}
		switch quoted[i] {
		case 't':
			out, i = append(out, '\t'), i+1
		case 'n':
			out, i = append(out, '\n'), i+1
		case 'r':
			out, i = append(out, '\r'), i+1
		case '"', '\\':
			out, i = append(out, quoted[i]), i+1
		case '0', '1', '2', '3', '4', '5', '6', '7':
			if i+3 > len(quoted)-1 {
				return "", fmt.Errorf("quoted name %q ends in a partial octal escape", quoted)
			}
			value := 0
			for k := 0; k < 3; k++ {
				value = value*8 + int(quoted[i+k]-'0')
			}
			if value > 0xff {
				return "", fmt.Errorf("octal escape %s in %q is out of range", quoted[i:i+3], quoted)
			}
			out, i = append(out, byte(value)), i+3
		default:
			return "", fmt.Errorf("quoted name %q holds the unknown escape \\%c", quoted, quoted[i])
		}
	}
	return string(out), nil
}

// parseHunkHeader reads "@@ -a,b +c,d @@", leaving out the count the convention
// omits for a single line.
func parseHunkHeader(line string) (patchHunk, error) {
	var h patchHunk
	rest := strings.TrimPrefix(line, "@@ ")
	end := strings.Index(rest, " @@")
	if end < 0 {
		return h, fmt.Errorf("hunk header %q is not closed", line)
	}
	fields := strings.Fields(rest[:end])
	if len(fields) != 2 || fields[0][0] != '-' || fields[1][0] != '+' {
		return h, fmt.Errorf("hunk header %q has no range pair", line)
	}
	var err error
	if h.oldStart, h.oldCount, err = parseRange(fields[0][1:]); err != nil {
		return h, err
	}
	if h.newStart, h.newCount, err = parseRange(fields[1][1:]); err != nil {
		return h, err
	}
	return h, nil
}

func parseRange(text string) (start, count int, err error) {
	count = 1
	if comma := strings.IndexByte(text, ','); comma >= 0 {
		if count, err = strconv.Atoi(text[comma+1:]); err != nil {
			return 0, 0, fmt.Errorf("bad count in %q", text)
		}
		text = text[:comma]
	}
	if start, err = strconv.Atoi(text); err != nil {
		return 0, 0, fmt.Errorf("bad start in %q", text)
	}
	return start, count, nil
}

// testLines splits data into lines carrying their own terminators. It is written
// independently of splitLines so the round trips do not lean on the writer's own
// view of what a line is.
func testLines(data []byte) []string {
	var lines []string
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			return append(lines, string(data))
		}
		lines = append(lines, string(data[:i+1]))
		data = data[i+1:]
	}
	return lines
}

func TestRoundTripCorpus(t *testing.T) {
	for _, tc := range corpus() {
		t.Run(tc.name, func(t *testing.T) {
			patch := Unified("internal/demo/demo.go", tc.before, tc.after)
			if bytes.Equal(tc.before, tc.after) {
				if patch != nil {
					t.Fatalf("identical inputs produced a %d-byte patch", len(patch))
				}
				return
			}
			if patch == nil {
				t.Fatal("differing inputs produced no patch")
			}
			if got := mustApply(t, patch, tc.before, false); !bytes.Equal(got, tc.after) {
				t.Errorf("forward application did not produce the target\npatch:\n%s\ngot:\n%q\nwant:\n%q",
					patch, got, tc.after)
			}
			if got := mustApply(t, patch, tc.after, true); !bytes.Equal(got, tc.before) {
				t.Errorf("reverse application did not restore the source\npatch:\n%s\ngot:\n%q\nwant:\n%q",
					patch, got, tc.before)
			}
		})
	}
}

// TestRoundTripGenerated checks the same property over generated files, including
// repetitive ones built from a handful of repeated lines.
func TestRoundTripGenerated(t *testing.T) {
	alphabets := [][]string{
		{"}\n", "\n", "func f() {\n", "\treturn nil\n", "package demo\n", "// gobigo:end\n"},
		{"a\n", "b\n", "c\n", "d\n"},
		{"\tx := 1\r\n", "\treturn x\r\n", "}\r\n", "\n", "// gobigo: Θ(n)\r\n"},
		{"// 注释\n", "func Σ() {\n", "}\n", "\n"},
		{"line", "another", "third"},
	}

	for i, alphabet := range alphabets {
		lcg := newLCG(0x9e3779b97f4a7c15 + uint64(i))
		for round := 0; round < 12; round++ {
			before := generated(lcg, alphabet, 1+lcg.next(400))
			after := mutate(lcg, before, alphabet)
			patch := Unified("demo.go", before, after)
			if bytes.Equal(before, after) {
				if patch != nil {
					t.Fatalf("alphabet %d round %d: identical inputs produced a patch", i, round)
				}
				continue
			}
			if got := mustApply(t, patch, before, false); !bytes.Equal(got, after) {
				t.Fatalf("alphabet %d round %d: forward application mismatch\n%q", i, round, got)
			}
			if got := mustApply(t, patch, after, true); !bytes.Equal(got, before) {
				t.Fatalf("alphabet %d round %d: reverse application mismatch\n%q", i, round, got)
			}
		}
	}
}

// TestRoundTripLargeRepetitiveFile checks a large input with changes far apart:
// the patch stays small and still applies in both directions.
func TestRoundTripLargeRepetitiveFile(t *testing.T) {
	alphabet := []string{"}\n", "\n", "func f() {\n", "\treturn nil\n", "package demo\n"}
	lcg := newLCG(42)
	before := generated(lcg, alphabet, 120000)
	after := mutate(lcg, before, alphabet)

	patch := Unified("demo.go", before, after)
	if len(patch) > len(after)/4 {
		t.Errorf("patch is %d bytes for a %d-byte file; unchanged lines are not being matched",
			len(patch), len(after))
	}
	if got := mustApply(t, patch, before, false); !bytes.Equal(got, after) {
		t.Error("forward application mismatch on the large file")
	}
	if got := mustApply(t, patch, after, true); !bytes.Equal(got, before) {
		t.Error("reverse application mismatch on the large file")
	}
}

// TestApplyPatchRefusesInconsistentPatch shows the applier is not vacuous: it
// rejects the corruptions a wrong patch would carry.
func TestApplyPatchRefusesInconsistentPatch(t *testing.T) {
	before := []byte("one\ntwo\nthree\nfour\n")
	after := []byte("one\n2\nthree\nfour\nfive\n")
	patch := string(Unified("a.txt", before, after))

	corruptions := map[string]string{
		"wrong context":     strings.Replace(patch, " three\n", " THREE\n", 1),
		"wrong count":       strings.Replace(patch, "@@ -1,4 +1,5 @@", "@@ -1,9 +1,9 @@", 1),
		"dropped hunk line": strings.Replace(patch, "+five\n", "", 1),
		"bad header":        strings.Replace(patch, "--- a/a.txt", "--- c/a.txt", 1),
		"nameless header":   strings.Replace(patch, "+++ b/a.txt\n", "+++ \n", 1),
	}
	for name, corrupted := range corruptions {
		if corrupted == patch {
			t.Fatalf("%s: the corruption did not change the patch", name)
		}
		if _, err := applyPatch([]byte(corrupted), before, false); err == nil {
			t.Errorf("%s: the applier accepted a corrupted patch", name)
		}
	}

	if _, err := applyPatch([]byte(patch), []byte("one\ntwo\nTHREE\nfour\n"), false); err == nil {
		t.Error("the applier accepted a patch applied to the wrong source")
	}
}

// TestApplyPatchRefusesMalformedNames shows the header reader is not vacuous:
// every way of writing a name the writer never writes is refused.
func TestApplyPatchRefusesMalformedNames(t *testing.T) {
	patch := string(Unified("a.txt", []byte("one\ntwo\n"), []byte("one\ntwo\nthree\n")))
	const first = "--- a/a.txt\n"

	bad := map[string]string{
		"unterminated quote":   strings.Replace(patch, first, `--- "a/a.txt`+"\n", 1),
		"unknown escape":       strings.Replace(patch, first, `--- "a/\q.txt"`+"\n", 1),
		"unescaped quote":      strings.Replace(patch, first, `--- "a/a".txt"`+"\n", 1),
		"trailing backslash":   strings.Replace(patch, first, `--- "a/a.txt\`+"\n", 1),
		"partial octal escape": strings.Replace(patch, first, `--- "a/\01"`+"\n", 1),
		"octal out of range":   strings.Replace(patch, first, `--- "a/\777.txt"`+"\n", 1),
		"raw control byte":     strings.Replace(patch, first, "--- a/a\x01.txt\n", 1),
		"raw quote":            strings.Replace(patch, first, `--- a/"a.txt`+"\n", 1),
		"other side prefix":    strings.Replace(patch, first, "+++ a/a.txt\n", 1),
	}
	for name, corrupted := range bad {
		if corrupted == patch {
			t.Fatalf("%s: the corruption did not change the patch", name)
		}
		if _, err := applyPatch([]byte(corrupted), []byte("one\ntwo\n"), false); err == nil {
			t.Errorf("%s: the applier accepted a malformed name", name)
		}
	}
}

// TestRoundTripQuotedHeaderNames checks that a path needing quotes still yields a
// patch the literal reader decodes back to the name the caller asked for, and
// that the patch applies in both directions.
func TestRoundTripQuotedHeaderNames(t *testing.T) {
	before, after := []byte("one\ntwo\n"), []byte("one\n2\nthree\n")
	paths := []string{
		"a\tb.go",
		"dir/with space.go",
		"内部/文件.go",
		`a"b\c.go`,
		"a.go\nb.go",
		"a\rb.go",
		"a\x00b\x7fc.go",
		"",
	}
	for _, path := range paths {
		patch := Unified(path, before, after)
		lines := testLines(patch)
		for _, header := range []struct {
			line, marker, want string
		}{
			{lines[0], "--- ", "a/" + path},
			{lines[1], "+++ ", "b/" + path},
		} {
			name, err := parseHeaderName(header.line, header.marker, header.want[:2])
			if err != nil {
				t.Errorf("path %q: %v", path, err)
				continue
			}
			if name != header.want {
				t.Errorf("path %q: header decoded to %q", path, name)
			}
		}
		if got := mustApply(t, patch, before, false); !bytes.Equal(got, after) {
			t.Errorf("path %q: forward application mismatch", path)
		}
		if got := mustApply(t, patch, after, true); !bytes.Equal(got, before) {
			t.Errorf("path %q: reverse application mismatch", path)
		}
	}
}

// lcg is a small deterministic generator, so the generated cases are the same on
// every platform and every run.
type lcg struct{ state uint64 }

func newLCG(seed uint64) *lcg { return &lcg{state: seed} }

func (l *lcg) next(modulus int) int {
	l.state = l.state*6364136223846793005 + 1442695040888963407
	return int((l.state >> 33) % uint64(modulus))
}

// generated builds a file of the given length from the alphabet.
func generated(l *lcg, alphabet []string, lines int) []byte {
	var out []byte
	for i := 0; i < lines; i++ {
		out = append(out, alphabet[l.next(len(alphabet))]...)
	}
	return out
}

// mutate rewrites a few lines of data, inserting, deleting and replacing.
func mutate(l *lcg, data []byte, alphabet []string) []byte {
	lines := testLines(data)
	edits := 1 + l.next(6)
	for i := 0; i < edits; i++ {
		if len(lines) == 0 {
			lines = append(lines, alphabet[l.next(len(alphabet))])
			continue
		}
		switch l.next(3) {
		case 0:
			at := l.next(len(lines))
			lines = append(lines[:at], lines[at+1:]...)
		case 1:
			at := l.next(len(lines))
			inserted := make([]string, 0, len(lines)+1)
			inserted = append(inserted, lines[:at]...)
			inserted = append(inserted, alphabet[l.next(len(alphabet))])
			inserted = append(inserted, lines[at:]...)
			lines = inserted
		default:
			lines[l.next(len(lines))] = alphabet[l.next(len(alphabet))]
		}
	}
	return []byte(strings.Join(lines, ""))
}
