package report_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/report"
)

func TestBound(t *testing.T) {
	tests := []struct {
		name  string
		bound analysis.Bound
		want  string
	}{
		{
			name:  "zero bound asserts nothing",
			bound: analysis.Bound{},
			want:  "unknown",
		},
		{
			name: "supported tight bound",
			bound: analysis.Bound{
				Kind:       analysis.Theta,
				Expression: "1",
				Certainty:  analysis.CertaintyEstablished,
			},
			want: "Θ(1)",
		},
		{
			name: "conditional bound is tagged",
			bound: analysis.Bound{
				Kind:        analysis.Theta,
				Expression:  "1",
				Certainty:   analysis.CertaintyConditional,
				Assumptions: []string{"the name is not shadowed"},
			},
			want: "Θ(1) (conditional)",
		},
		{
			name: "a bound without certainty is not supported",
			bound: analysis.Bound{
				Kind:       analysis.Theta,
				Expression: "1",
			},
			want: "unknown",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := report.Bound(tt.bound); got != tt.want {
				t.Errorf("Bound() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEscape(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "ordinary text is unchanged", text: "internal/analysis/rules.go", want: "internal/analysis/rules.go"},
		{name: "printable unicode is unchanged", text: "Θ(1) — width", want: "Θ(1) — width"},
		{name: "bell", text: "a\x07b", want: `a\x07b`},
		{name: "escape sequence", text: "\x1b[31mred\x1b[0m", want: `\x1b[31mred\x1b[0m`},
		{name: "newline", text: "line\nbreak", want: `line\x0abreak`},
		{name: "tab", text: "col\tcolumn", want: `col\x09column`},
		{name: "delete", text: "del\x7f", want: `del\x7f`},
		{name: "invalid utf-8 byte", text: "raw\xff", want: `raw\xff`},
		{name: "C1 control", text: "erase\u009bline", want: `erase\xc2\x9bline`},
		{name: "the last C1 control", text: "\u009f", want: `\xc2\x9f`},
		{name: "the first C0 control", text: "\x00", want: `\x00`},
		{name: "the rune below the C1 range is ordinary text", text: "\u00a0nbsp", want: "\u00a0nbsp"},
		{name: "empty text", text: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := report.Escape(tt.text)
			if got != tt.want {
				t.Errorf("Escape(%q) = %q, want %q", tt.text, got, tt.want)
			}
			for _, control := range []string{"\x07", "\x1b", "\n", "\t", "\x7f", "\x9b", "\xff"} {
				if strings.Contains(got, control) {
					t.Errorf("Escape(%q) still carries %q: %q", tt.text, control, got)
				}
			}
		})
	}
}

func TestPath(t *testing.T) {
	tests := []struct {
		name   string
		origin string
		path   string
		want   string
	}{
		{
			name:   "a file beneath the origin is relative",
			origin: "/base",
			path:   "/base/internal/a.go",
			want:   "internal/a.go",
		},
		{
			name:   "the origin itself",
			origin: "/base",
			path:   "/base",
			want:   ".",
		},
		{
			name:   "a file outside the origin stays absolute",
			origin: "/base",
			path:   "/other/a.go",
			want:   "/other/a.go",
		},
		{
			name:   "climbing out of the origin stays absolute",
			origin: "/base",
			path:   "/base/../other/a.go",
			want:   "/base/../other/a.go",
		},
		{
			name:   "control characters are escaped",
			origin: "/base",
			path:   "/base/odd\x07/a.go",
			want:   `odd\x07/a.go`,
		},
		{
			name:   "C1 control characters are escaped",
			origin: "/base",
			path:   "/base/odd\u009b/a.go",
			want:   `odd\xc2\x9b/a.go`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := report.Path(tt.origin, tt.path); got != tt.want {
				t.Errorf("Path(%q, %q) = %q, want %q", tt.origin, tt.path, got, tt.want)
			}
		})
	}
}

// TestRawPath pins the unescaped twin of Path: the same relative-or-absolute
// slash form, but with control characters left as themselves so a JSON encoder
// can apply its own escaping. Path must equal Escape(RawPath(...)) for every
// input, which is what keeps the two renderers in lockstep.
func TestRawPath(t *testing.T) {
	tests := []struct {
		name   string
		origin string
		path   string
		want   string
	}{
		{
			name:   "a file beneath the origin is relative",
			origin: "/base",
			path:   "/base/internal/a.go",
			want:   "internal/a.go",
		},
		{
			name:   "the origin itself",
			origin: "/base",
			path:   "/base",
			want:   ".",
		},
		{
			name:   "a file outside the origin stays absolute",
			origin: "/base",
			path:   "/other/a.go",
			want:   "/other/a.go",
		},
		{
			name:   "climbing out of the origin stays absolute",
			origin: "/base",
			path:   "/base/../other/a.go",
			want:   "/base/../other/a.go",
		},
		{
			name:   "control characters are left unescaped",
			origin: "/base",
			path:   "/base/odd\x07/a.go",
			want:   "odd\x07/a.go",
		},
		{
			name:   "C1 control characters are left unescaped",
			origin: "/base",
			path:   "/base/odd\u009b/a.go",
			want:   "odd\u009b/a.go",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := report.RawPath(tt.origin, tt.path); got != tt.want {
				t.Errorf("RawPath(%q, %q) = %q, want %q", tt.origin, tt.path, got, tt.want)
			}
			// Path is exactly the escaped RawPath, so the two never diverge.
			if got := report.Path(tt.origin, tt.path); got != report.Escape(tt.want) {
				t.Errorf("Path(%q, %q) = %q, want Escape(RawPath) = %q", tt.origin, tt.path, got,
					report.Escape(tt.want))
			}
		})
	}
}

func TestWrap(t *testing.T) {
	tests := []struct {
		name   string
		prefix string
		text   string
		want   []string
	}{
		{
			name:   "empty text produces nothing",
			prefix: "  ",
			text:   "   ",
			want:   nil,
		},
		{
			name:   "short text stays on one line",
			prefix: "",
			text:   "one two",
			want:   []string{"one two"},
		},
		{
			name:   "a word is never broken",
			prefix: "",
			text:   strings.Repeat("x", report.Width+5),
			want:   []string{strings.Repeat("x", report.Width+5)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := report.Wrap(tt.prefix, tt.text)
			if len(tt.want) == 0 {
				if got != "" {
					t.Errorf("Wrap(%q, %q) = %q, want empty", tt.prefix, tt.text, got)
				}
				return
			}
			if got != strings.Join(tt.want, "\n") {
				t.Errorf("Wrap(%q, %q) =\n%q\nwant\n%q", tt.prefix, tt.text, got, strings.Join(tt.want, "\n"))
			}
			for _, line := range strings.Split(got, "\n") {
				if !strings.HasPrefix(line, tt.prefix) {
					t.Errorf("line %q does not carry the prefix %q", line, tt.prefix)
				}
			}
		})
	}
}

// TestWrapKeepsItsContract states what wrapping promises rather than where it
// happens to break: every line carries the prefix, no line but an over-long word
// exceeds the width, and no word is lost, added, or reordered.
func TestWrapKeepsItsContract(t *testing.T) {
	text := "the rules classify only the operations they can justify, so a loop, a branch, " +
		"a string, a conversion, a generic, an opaque call, and an unresolved import are " +
		"each reported unknown with the specific reason the analysis has for it"
	for _, prefix := range []string{"", "    ", "conditional on: "} {
		got := report.Wrap(prefix, text)
		if got == "" {
			t.Fatalf("Wrap(%q, ...) produced nothing", prefix)
		}
		lines := strings.Split(got, "\n")
		if len(lines) < 2 {
			t.Errorf("Wrap(%q, ...) produced %d lines, want a wrapped report", prefix, len(lines))
		}
		var words []string
		for index, line := range lines {
			if !strings.HasPrefix(line, prefix) {
				t.Errorf("line %d %q does not carry the prefix %q", index, line, prefix)
			}
			if index > 0 && len(line) > report.Width {
				t.Errorf("line %d %q is %d columns, want at most %d", index, line, len(line), report.Width)
			}
			words = append(words, strings.Fields(strings.TrimPrefix(line, prefix))...)
		}
		if len(lines) > 1 && strings.Join(words, " ") != strings.Join(strings.Fields(text), " ") {
			t.Errorf("Wrap(%q, ...) changed the text:\n%s", prefix, strings.Join(words, " "))
		}
	}
}

func TestWrapUnder(t *testing.T) {
	got := report.WrapUnder("Note: ", "one two three four five six seven eight nine ten eleven twelve thirteen "+
		"fourteen fifteen sixteen seventeen")
	lines := strings.Split(got, "\n")
	if len(lines) < 2 {
		t.Fatalf("WrapUnder produced %d lines, want a wrapped report:\n%s", len(lines), got)
	}
	if !strings.HasPrefix(lines[0], "Note: ") {
		t.Errorf("first line %q does not start with the label", lines[0])
	}
	for _, line := range lines[1:] {
		if !strings.HasPrefix(line, strings.Repeat(" ", len("Note: "))) {
			t.Errorf("continuation line %q is not aligned under the label", line)
		}
	}
}
