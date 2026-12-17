package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// Embedding Buffer gives the stream a working WriteString. The CLI must still
// observe errors from Write, even if a writer accepts the entire buffer.
type incompleteWriter struct {
	bytes.Buffer
	full    bool
	offered int
}

func (w *incompleteWriter) Write(p []byte) (int, error) {
	w.offered += len(p)
	if w.full {
		return len(p), io.ErrClosedPipe
	}
	if len(p) == 0 {
		return 0, nil
	}
	return len(p) - 1, nil
}

func TestIncompleteOutput(t *testing.T) {
	workspace(t, map[string]string{"demo.go": mutationFixture, "sum.go": sumLinear})
	if err := os.Symlink("demo.go", "link.go"); err != nil {
		t.Fatal(err)
	}
	if _, _, code := execute(t, "annotate", "demo.go"); code != exitSuccess {
		t.Fatalf("setup annotate returned %d", code)
	}
	cases := []struct {
		command string
		want    int
		notice  bool
	}{
		{"", exitSuccess, false},
		{"help", exitSuccess, false}, {"--help", exitSuccess, false}, {"-h", exitSuccess, false},
		{"version", exitSuccess, false}, {"--version", exitSuccess, false}, {"-v", exitSuccess, false},
		{"analyze --help", exitSuccess, false}, {"explain --help", exitSuccess, false},
		{"check --help", exitSuccess, false}, {"compare --help", exitSuccess, false},
		{"annotate --help", exitSuccess, false}, {"strip --help", exitSuccess, false},
		{"analyze sum.go", exitSuccess, false}, {"explain sum.go", exitSuccess, false},
		{"check sum.go", checkInconclusive, false},
		{"check --max-time=constant sum.go", checkNeedsImprovement, false},
		{"check --json --max-time=constant sum.go", checkNeedsImprovement, false},
		{"annotate --dry-run sum.go", exitSuccess, false},
		{"strip --dry-run demo.go", exitSuccess, false},
		{"analyze link.go", exitSuccess, true},
		{"check --max-time=constant link.go", checkInconclusive, true},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			args := strings.Fields(tc.command)
			out, diagnostic, code := execute(t, args...)
			if code != tc.want || (tc.notice && diagnostic == "") || (!tc.notice && out == "") {
				t.Fatalf("baseline status %d, stdout %d bytes, stderr %q", code, len(out), diagnostic)
			}
			if strings.Contains(tc.command, "--dry-run") && !strings.Contains(diagnostic, "would change") {
				t.Fatalf("missing preview status in %q", diagnostic)
			}
			for _, full := range []bool{false, true} {
				w := &incompleteWriter{full: full}
				var stdout, stderr io.Writer = w, io.Discard
				if tc.notice {
					stdout, stderr = stderr, stdout
				}
				if status := run(args, stdout, stderr, version); status != exitFailure || w.offered == 0 {
					t.Errorf("full count %t, CLI offered %d bytes and returned %d", full, w.offered, status)
				}
			}
		})
	}
}
