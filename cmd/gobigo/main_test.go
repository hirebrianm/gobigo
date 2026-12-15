package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// failingWriter is a minimal io.Writer that always fails, simulating an
// output stream failure such as a closed pipe or a full disk.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("simulated write failure")
}

func TestDefaultVersion(t *testing.T) {
	if version != "dev" {
		t.Errorf("default version = %q, want %q", version, "dev")
	}
}

func TestHelpOutput(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "no arguments", args: nil},
		{name: "help subcommand", args: []string{"help"}},
		{name: "double dash help flag", args: []string{"--help"}},
		{name: "single dash help flag", args: []string{"-h"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tt.args, &stdout, &stderr, version)

			if code != exitSuccess {
				t.Errorf("exit code = %d, want %d", code, exitSuccess)
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			out := stdout.String()
			if out != usage {
				t.Errorf("stdout does not match usage text:\n%s", out)
			}
			for _, want := range []string{"analyze", "explain", "help", "version", "--help", "--version"} {
				if !strings.Contains(out, want) {
					t.Errorf("usage text missing implemented command or flag %q", want)
				}
			}
			if !strings.Contains(out, "Not yet implemented") {
				t.Error("usage text does not identify planned commands as not implemented")
			}
		})
	}
}

// The help distinguishes modeled calls from other unresolved imports.
func TestHelpIsHonestAboutWhatItReports(t *testing.T) {
	texts := map[string]string{
		"usage":   usage,
		"analyze": commandUsage("analyze"),
		"explain": commandUsage("explain"),
	}
	for name, text := range texts {
		if strings.Contains(text, "imported package is conditional") {
			t.Errorf("%s help presents an imported package as a condition on a bound:\n%s", name, text)
		}
		if !strings.Contains(text, "stays unknown") {
			t.Errorf("%s help does not say uncovered work stays unknown:\n%s", name, text)
		}
		if !strings.Contains(text, "math/bits") {
			t.Errorf("%s help does not name the modeled operations of an unloaded import:\n%s", name, text)
		}
	}
	if !strings.Contains(usage, "additional space and output space") {
		t.Error("usage does not say what the analysis reports today")
	}
	if !strings.Contains(usage, "No other space measure") {
		t.Error("usage does not disclaim the space measures it does not report")
	}
	for _, want := range []string{"OnesCount64", "Reverse64", "Calls to these wrappers stay unknown"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage does not describe the modeled operations, missing %q", want)
		}
	}
}

func TestVersionOutput(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		version string
	}{
		{name: "version subcommand", args: []string{"version"}, version: "dev"},
		{name: "double dash version flag", args: []string{"--version"}, version: "dev"},
		{name: "single dash version flag", args: []string{"-v"}, version: "dev"},
		{name: "injected release version", args: []string{"version"}, version: "v1.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tt.args, &stdout, &stderr, tt.version)

			if code != exitSuccess {
				t.Errorf("exit code = %d, want %d", code, exitSuccess)
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			want := "gobigo " + tt.version + "\n"
			if stdout.String() != want {
				t.Errorf("stdout = %q, want %q", stdout.String(), want)
			}
		})
	}
}

func TestUnknownCommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "arbitrary command", args: []string{"bogus"}},
		{name: "unknown flag", args: []string{"--bogus"}},
		{name: "unknown single dash flag", args: []string{"-x"}},
		{name: "empty command", args: []string{""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tt.args, &stdout, &stderr, version)

			if code == exitSuccess {
				t.Errorf("exit code = %d, want nonzero", code)
			}
			if code != exitFailure {
				t.Errorf("exit code = %d, want %d", code, exitFailure)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
			errOut := stderr.String()
			if !strings.Contains(errOut, "unknown command") {
				t.Errorf("stderr %q does not report an unknown command", errOut)
			}
			if !strings.Contains(errOut, "gobigo help") {
				t.Errorf("stderr %q does not point to usage guidance", errOut)
			}
		})
	}
}

func TestInvalidArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "help with extra argument", args: []string{"help", "extra"}},
		{name: "double dash help with extra argument", args: []string{"--help", "extra"}},
		{name: "short help flag with extra argument", args: []string{"-h", "extra"}},
		{name: "version with extra argument", args: []string{"version", "extra"}},
		{name: "double dash version with extra argument", args: []string{"--version", "extra"}},
		{name: "short version flag with extra argument", args: []string{"-v", "extra"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tt.args, &stdout, &stderr, version)

			if code == exitSuccess {
				t.Errorf("exit code = %d, want nonzero", code)
			}
			if code != exitFailure {
				t.Errorf("exit code = %d, want %d", code, exitFailure)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
			errOut := stderr.String()
			if !strings.Contains(errOut, "does not accept arguments") {
				t.Errorf("stderr %q does not report rejected arguments", errOut)
			}
			if !strings.Contains(errOut, tt.args[1]) {
				t.Errorf("stderr %q does not quote the rejected argument", errOut)
			}
			if !strings.Contains(errOut, "gobigo help") {
				t.Errorf("stderr %q does not point to usage guidance", errOut)
			}
		})
	}
}

func TestHelpOutputWriteFailure(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "no arguments", args: nil},
		{name: "help subcommand", args: []string{"help"}},
		{name: "double dash help flag", args: []string{"--help"}},
		{name: "single dash help flag", args: []string{"-h"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run(tt.args, failingWriter{}, &stderr, version)

			if code != exitFailure {
				t.Errorf("exit code = %d, want %d", code, exitFailure)
			}
		})
	}
}

func TestVersionOutputWriteFailure(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "version subcommand", args: []string{"version"}},
		{name: "double dash version flag", args: []string{"--version"}},
		{name: "single dash version flag", args: []string{"-v"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run(tt.args, failingWriter{}, &stderr, version)

			if code != exitFailure {
				t.Errorf("exit code = %d, want %d", code, exitFailure)
			}
		})
	}
}

func TestDiagnosticOutputWriteFailure(t *testing.T) {
	// Diagnostic write failures must not change the failure exit status.
	tests := []struct {
		name string
		args []string
	}{
		{name: "unknown command", args: []string{"bogus"}},
		{name: "invalid arguments", args: []string{"help", "extra"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer
			code := run(tt.args, &stdout, failingWriter{}, version)

			if code != exitFailure {
				t.Errorf("exit code = %d, want %d", code, exitFailure)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}
