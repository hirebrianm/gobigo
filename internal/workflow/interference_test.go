package workflow

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/hirebrianm/gobigo/internal/writeback"
)

// This file is the package's own test: it reaches the unexported interference hook
// that places a concurrent edit at the one point strip cannot otherwise be observed,
// between loading a file and publishing its stripped bytes. Strip has no request
// provider, so without the hook its conflict path could only be raced.

// stripFixture is one annotated file, strippable back to clean source.
const stripFixture = "package demo\n\n// gobigo:begin\n// gobigo| Time: Θ(1)\n// gobigo:end\n\nfunc Demo() {}\n"

// tempDir returns a physical temporary root. Selection reports and resolves
// physical paths, and t.TempDir() may name the root through an operating-system
// alias such as /tmp on macOS, so the root is resolved once here. This package
// cannot share the workflow_test helper: it is a different package.
func tempDir(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve the temporary root: %v", err)
	}
	return root
}

// TestStripConflictIsReported verifies that a file edited after it was loaded is
// refused rather than overwritten, with the conflict identified by its sentinel and
// the concurrent bytes preserved (specification section 4.9, test FAIL-2).
func TestStripConflictIsReported(t *testing.T) {
	dir := tempDir(t)
	path := filepath.Join(dir, "demo.go")
	if err := os.WriteFile(path, []byte(stripFixture), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	const concurrent = "package demo\n\n// Edited while the run was working.\n\nfunc Demo() {}\n"

	report, err := run(dir, []string{"demo.go"}, false, opStrip, nil, func(string) error {
		return os.WriteFile(path, []byte(concurrent), 0o644)
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Files) != 1 {
		t.Fatalf("got %d file results, want 1", len(report.Files))
	}
	got := report.Files[0]
	if !report.Failed() {
		t.Error("Failed() = false, want true for a refused publication")
	}
	if !errors.Is(got.Err, writeback.ErrConflict) {
		t.Errorf("Err = %v, want it to match writeback.ErrConflict", got.Err)
	}
	if got.Changed {
		t.Error("Changed = true, want false for a refused publication")
	}
	// A refused publication left the file alone, so no change, diff, hard-link
	// report, or line shift is claimed; only Err and Reason explain it.
	if got.Diff != nil || got.HardLinked || got.LineShift != 0 {
		t.Errorf("Diff = %q, HardLinked = %v, LineShift = %d, want none of them reported",
			got.Diff, got.HardLinked, got.LineShift)
	}
	if got.Reason == "" {
		t.Error("Reason is empty, want the refusal explained")
	}
	if data, err := os.ReadFile(path); err != nil { // #nosec G304 -- the fixture this test created.
		t.Fatalf("read: %v", err)
	} else if string(data) != concurrent {
		t.Errorf("the concurrent edit was overwritten: %q", data)
	}
}

// TestInterferenceFailureIsPerFile verifies that a failure at the hook fails the
// file it concerns and leaves the rest of the batch to be processed.
func TestInterferenceFailureIsPerFile(t *testing.T) {
	dir := tempDir(t)
	first := filepath.Join(dir, "a.go")
	second := filepath.Join(dir, "z.go")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte(stripFixture), 0o644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
	}
	boom := errors.New("injected")

	report, err := run(dir, []string{"..."}, false, opStrip, nil, func(path string) error {
		if path == first {
			return boom
		}
		return nil
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Files) != 2 {
		t.Fatalf("got %d file results, want 2", len(report.Files))
	}
	if !report.Failed() {
		t.Error("Failed() = false, want true")
	}
	for _, got := range report.Files {
		switch got.Physical {
		case first:
			if !errors.Is(got.Err, boom) || got.Reason == "" || got.Changed {
				t.Errorf("first file: Err = %v, Reason = %q, Changed = %v", got.Err, got.Reason, got.Changed)
			}
		case second:
			if got.Err != nil || !got.Changed {
				t.Errorf("second file: Err = %v, Changed = %v, want it published", got.Err, got.Changed)
			}
		}
	}
}
