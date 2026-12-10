//go:build unix

package targets_test

import (
	"path/filepath"
	"syscall"
	"testing"

	"github.com/hirebrianm/gobigo/internal/targets"
)

// TestSelectRejectsNonregularFile verifies that a nonregular file target is
// rejected with an actionable diagnostic. A FIFO is used rather than a
// permission-based fixture so the check is reliable under privileged
// execution as well.
func TestSelectRejectsNonregularFile(t *testing.T) {
	root := t.TempDir()
	fifo := filepath.Join(root, "pipe.go")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}

	res, err := targets.Select(root, []string{"pipe.go"})
	if err != nil {
		t.Fatalf("Select(pipe.go): %v", err)
	}
	if len(res.Files) != 0 {
		t.Errorf("files = %q, want none", res.Files)
	}
	requireDiagnostic(t, res.Diagnostics, "pipe.go", "not a regular file")
}
