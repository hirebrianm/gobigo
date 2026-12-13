//go:build darwin || linux

package writeback_test

import (
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hirebrianm/gobigo/internal/writeback"
)

// TestReplaceRefusesFIFOWithoutBlocking verifies that a FIFO is refused by its mode
// rather than opened. Opening a FIFO for writing blocks until a reader arrives, so
// an implementation that established eligibility by opening the file first would
// hang here instead of failing, and a timeout turns that into a reportable result.
func TestReplaceRefusesFIFOWithoutBlocking(t *testing.T) {
	dir := physicalTempDir(t)
	fifo := filePathIn(t, dir, "pipe.go")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := writeback.Replace(snapshotAt(fifo, []byte(lfSource)), []byte(lfChanged))
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Replace: want a refusal for a FIFO, got none")
		}
		if !strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("error = %v, want a non-regular-file refusal", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Replace blocked on the FIFO; eligibility must be established by mode, not by opening")
	}
}
