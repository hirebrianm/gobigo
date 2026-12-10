package targets_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/targets"
)

// TestSelectRejectsMalformedTargets is the regression suite for the target
// parsing defects: an explicitly supplied empty target, and embedded or
// repeated ellipsis patterns that path normalization could conceal and then
// read as authorization to select additional files.
//
// Every rejected target must select nothing and produce an actionable
// diagnostic. A malformed target is never a licence to widen the selection.
func TestSelectRejectsMalformedTargets(t *testing.T) {
	tests := []struct {
		name       string
		targets    []string
		diagTarget string
		diagSubstr string
	}{
		{
			name:       "empty target string",
			targets:    []string{""},
			diagTarget: "",
			diagSubstr: "empty target",
		},
		{
			name:       "whitespace-only target",
			targets:    []string{"   "},
			diagTarget: "   ",
			diagSubstr: "empty target",
		},
		{
			name:       "tab-only target",
			targets:    []string{"\t"},
			diagTarget: "\t",
			diagSubstr: "empty target",
		},
		{
			name:       "embedded ellipsis in a filename",
			targets:    []string{"a...b.go"},
			diagTarget: "a...b.go",
			diagSubstr: "unsupported target pattern",
		},
		{
			name:       "repeated ellipsis",
			targets:    []string{"./.../..."},
			diagTarget: "./.../...",
			diagSubstr: "unsupported target pattern",
		},
		{
			name:       "leading and trailing ellipsis",
			targets:    []string{".../..."},
			diagTarget: ".../...",
			diagSubstr: "unsupported target pattern",
		},
		{
			name:       "ellipsis followed by a path segment",
			targets:    []string{"dir/.../x"},
			diagTarget: "dir/.../x",
			diagSubstr: "unsupported target pattern",
		},
		{
			name:       "ellipsis with a trailing suffix",
			targets:    []string{"./...x"},
			diagTarget: "./...x",
			diagSubstr: "unsupported target pattern",
		},
		{
			name:       "ellipsis in a middle segment",
			targets:    []string{"a.../b"},
			diagTarget: "a.../b",
			diagSubstr: "unsupported target pattern",
		},
		{
			name:       "repeated ellipsis with extra dots",
			targets:    []string{"a...../..."},
			diagTarget: "a...../...",
			diagSubstr: "unsupported target pattern",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := fixture(t)
			res, err := targets.Select(root, tt.targets)
			if err != nil {
				t.Fatalf("Select(%q): %v", tt.targets, err)
			}
			if len(res.Files) != 0 {
				t.Errorf("files = %q, want none; a malformed target must not select files", res.Files)
			}
			requireDiagnostic(t, res.Diagnostics, tt.diagTarget, tt.diagSubstr)
		})
	}
}

// TestSelectMalformedTargetSelectsNothing verifies that a malformed target
// cannot widen a selection that also contains valid targets, and that the
// valid targets still contribute their files.
func TestSelectMalformedTargetSelectsNothing(t *testing.T) {
	root := fixture(t)
	res, err := targets.Select(root, []string{"a.go", "", "./.../...", "b.go"})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	requireFiles(t, relative(t, root, res.Files), []string{"a.go", "b.go"})
	requireDiagnostic(t, res.Diagnostics, "", "empty target")
	requireDiagnostic(t, res.Diagnostics, "./.../...", "unsupported target pattern")
}

// TestSelectEmptyTargetAlongsideValidTargets verifies the empty-target check
// applies to each argument, not only to a lone argument.
func TestSelectEmptyTargetAlongsideValidTargets(t *testing.T) {
	root := fixture(t)
	for _, empty := range []string{"", "  ", "\t"} {
		res, err := targets.Select(root, []string{"a.go", empty})
		if err != nil {
			t.Fatalf("Select(%q): %v", empty, err)
		}
		requireFiles(t, relative(t, root, res.Files), []string{"a.go"})
		requireDiagnostic(t, res.Diagnostics, empty, "empty target")
	}
}

// TestSelectRootPatternAnchor verifies the root recursive-pattern anchor.
//
// The bare pattern and the root-anchored form denote the base directory, and
// must be tested against a small temporary tree rather than by recursively
// scanning the actual filesystem root.
func TestSelectRootPatternAnchor(t *testing.T) {
	root := fixture(t)

	t.Run("bare pattern selects the base tree", func(t *testing.T) {
		res, err := targets.Select(root, []string{"..."})
		if err != nil {
			t.Fatalf("Select(\"...\"): %v", err)
		}
		requireFiles(t, relative(t, root, res.Files), recursiveSet)
	})

	t.Run("pattern anchor is not treated as a literal path", func(t *testing.T) {
		// A fixture must not contain a literal "..." entry; the anchor is a
		// pattern position, never a directory name to stat.
		if _, err := os.Lstat(filepath.Join(root, "...")); !os.IsNotExist(err) {
			t.Fatalf("fixture must not contain a literal '...' entry: %v", err)
		}
	})

	t.Run("root-anchored pattern is rejected, not expanded", func(t *testing.T) {
		// Selecting "/" recursively would scan the entire filesystem. It is
		// rejected with an actionable diagnostic instead. This test asserts
		// the rejection; it never expands the pattern.
		res, err := targets.Select(root, []string{"/..."})
		if err != nil {
			t.Fatalf("Select(\"/...\"): %v", err)
		}
		if len(res.Files) != 0 {
			t.Errorf("files = %q, want none; a root-anchored pattern must not be expanded", res.Files)
		}
		requireDiagnostic(t, res.Diagnostics, "/...", "unsupported target pattern")
	})

	t.Run("root-equivalent anchor spellings are rejected before discovery", func(t *testing.T) {
		// Each spelling below resolves to the filesystem root. The resolved
		// anchor is rejected immediately, so no scan of the actual filesystem
		// root ever begins.
		for _, target := range []string{"//...", "///...", "/./..."} {
			res, err := targets.Select(root, []string{target})
			if err != nil {
				t.Fatalf("Select(%q): %v", target, err)
			}
			if len(res.Files) != 0 {
				t.Errorf("files = %q, want none; a root-anchored pattern must not be expanded", res.Files)
			}
			requireDiagnostic(t, res.Diagnostics, target, "filesystem root")
		}
	})

	t.Run("root anchor is rejected for a root base and escaping patterns", func(t *testing.T) {
		// A base of "/" with a bare or escaping pattern would anchor at the
		// filesystem root; the resolved-anchor check rejects it before any
		// scanning. This test asserts the rejection; it never expands a
		// pattern at the actual root.
		for _, target := range []string{"...", "../..."} {
			res, err := targets.Select("/", []string{target})
			if err != nil {
				t.Fatalf("Select(%q): %v", target, err)
			}
			if len(res.Files) != 0 {
				t.Errorf("files = %q, want none; a root-anchored pattern must not be expanded", res.Files)
			}
			requireDiagnostic(t, res.Diagnostics, target, "filesystem root")
		}
	})

	t.Run("traversal resolving to the root is rejected", func(t *testing.T) {
		// "/tmp/.." denotes the filesystem root. On systems where /tmp is a
		// symbolic link the traversal is reported as such; on systems where
		// it is real, the resolved anchor is reported as the root. Either
		// way the pattern is rejected before discovery — the test asserts
		// the rejection, never the expansion.
		res, err := targets.Select(root, []string{"/tmp/../..."})
		if err != nil {
			t.Fatalf("Select(\"/tmp/../...\"): %v", err)
		}
		if len(res.Files) != 0 {
			t.Errorf("files = %q, want none; a root-anchored pattern must not be expanded", res.Files)
		}
		if len(res.Diagnostics) != 1 || res.Diagnostics[0].Target != "/tmp/../..." {
			t.Errorf("diagnostics = %v, want exactly one for the target", res.Diagnostics)
		}
	})

	t.Run("repeated selection is stable", func(t *testing.T) {
		first, err := targets.Select(root, []string{"..."})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		second, err := targets.Select(root, []string{"..."})
		if err != nil {
			t.Fatalf("Select: %v", err)
		}
		if !slices.Equal(first.Files, second.Files) {
			t.Errorf("repeated selection differs:\n%q\n%q", first.Files, second.Files)
		}
	})
}

// TestSelectPatternPreservesLegitimatePaths verifies that pattern rejection
// does not disturb legitimate paths containing spaces and Unicode.
func TestSelectPatternPreservesLegitimatePaths(t *testing.T) {
	root := fixture(t)
	tests := []struct {
		name    string
		targets []string
		want    []string
	}{
		{
			name:    "directory containing spaces",
			targets: []string{"dir with spaces"},
			want:    []string{"dir with spaces/spaced name.go"},
		},
		{
			name:    "file containing spaces",
			targets: []string{"dir with spaces/spaced name.go"},
			want:    []string{"dir with spaces/spaced name.go"},
		},
		{
			name:    "directory containing unicode",
			targets: []string{"ünicøde"},
			want:    []string{"ünicøde/ünïcødé.go"},
		},
		{
			name:    "recursive pattern under a directory containing spaces",
			targets: []string{"dir with spaces/..."},
			want:    []string{"dir with spaces/spaced name.go"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := targets.Select(root, tt.targets)
			if err != nil {
				t.Fatalf("Select(%q): %v", tt.targets, err)
			}
			requireFiles(t, relative(t, root, res.Files), tt.want)
			if len(res.Diagnostics) != 0 {
				t.Errorf("diagnostics = %v, want none", res.Diagnostics)
			}
		})
	}
}

// TestSelectDiagnosticOrder documents and verifies the reported diagnostic
// order: target order, then directory order within a target.
//
// Selection classifies explicit files in one pass and expands directories and
// patterns in a second, so the order is not the order diagnostics happen to be
// produced in. These cases interleave the two kinds of target to verify the
// reported order follows the argument list, not the pass.
func TestSelectDiagnosticOrder(t *testing.T) {
	root := fixture(t)
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "explicit failures before a directory target",
			args: []string{"missing-a.go", "notes.txt", "link.go", "empty"},
			want: []string{"missing-a.go", "notes.txt", "link.go", "empty"},
		},
		{
			name: "directory target before explicit failures",
			args: []string{"empty", "missing-a.go", "notes.txt", "link.go"},
			want: []string{"empty", "missing-a.go", "notes.txt", "link.go"},
		},
		{
			name: "directory target between explicit failures",
			args: []string{"missing-a.go", "empty", "notes.txt"},
			want: []string{"missing-a.go", "empty", "notes.txt"},
		},
		{
			name: "recursive pattern before explicit failures",
			args: []string{"empty/...", "missing-a.go"},
			want: []string{"empty/...", "missing-a.go"},
		},
		{
			name: "explicit failures before a recursive pattern",
			args: []string{"missing-a.go", "empty/..."},
			want: []string{"missing-a.go", "empty/..."},
		},
		{
			name: "malformed targets interleaved with directories",
			args: []string{"a...b.go", "empty", "./.../..."},
			want: []string{"a...b.go", "empty", "./.../..."},
		},
		{
			name: "symbolic link target between a directory and a file",
			args: []string{"empty", "link.go", "missing-a.go"},
			want: []string{"empty", "link.go", "missing-a.go"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := targets.Select(root, tt.args)
			if err != nil {
				t.Fatalf("Select(%q): %v", tt.args, err)
			}
			var got []string
			for _, d := range res.Diagnostics {
				got = append(got, d.Target)
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("diagnostic targets = %q, want target order %q", got, tt.want)
			}
		})
	}
}

// TestSelectDiagnosticOrderWithinTarget verifies that diagnostics produced by
// one target's discovery follow directory order.
func TestSelectDiagnosticOrderWithinTarget(t *testing.T) {
	root := fixture(t)
	res, err := targets.Select(root, []string{"."})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}

	// The fixture's root contains link.go and linkdir as symlink entries.
	// os.ReadDir returns entries sorted by name, so the reported order is
	// link.go then linkdir.
	var got []string
	for _, d := range res.Diagnostics {
		got = append(got, filepath.Base(d.Path))
	}
	if len(got) == 0 {
		t.Fatal("no diagnostics recorded")
	}
	if !slices.IsSorted(got) {
		t.Errorf("entry diagnostics are not in directory order: %q", got)
	}
}
