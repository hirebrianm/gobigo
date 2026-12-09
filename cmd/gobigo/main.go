// Command gobigo is the command-line interface for GoBigO, a Go-native
// static analysis and educational tool for algorithmic complexity.
//
// This milestone provides the CLI foundation only: help and version output.
// The analyze, explain, annotate, and strip commands described in the
// project roadmap are not implemented.
package main

import (
	"fmt"
	"io"
	"os"
)

// version is the build version. Development builds report "dev"; released
// builds override it at link time (see the build target in the Makefile).
var version = "dev"

// Exit statuses returned by run.
const (
	exitSuccess = 0
	exitFailure = 1
)

const usage = `gobigo - understand algorithmic complexity in Go source code.

GoBigO is a Go-native static analysis and educational tool that reveals and
explains the time and space complexity of Go code.

Implemented commands:
  help          Show this help message.
  version       Print the gobigo version.

Global flags:
  --help, -h    Show this help message and exit.
  --version, -v Print the version and exit.

Not yet implemented: the analyze, explain, annotate, and strip commands from
the project roadmap. See README.md for the planned interface and status.

Usage:
  gobigo <command>
  gobigo --help
  gobigo --version

Exit status:
  0  success
  1  unknown command, invalid arguments, or output write failure
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, version))
}

// run executes the gobigo CLI and returns the process exit status. The
// arguments, output streams, and version are parameters so the behavior is
// fully testable without spawning a subprocess.
func run(args []string, stdout, stderr io.Writer, ver string) int {
	if len(args) == 0 {
		return printUsage(stdout)
	}

	switch args[0] {
	case "help", "--help", "-h":
		if len(args) > 1 {
			reportArgumentError(stderr, args[0], args[1])
			return exitFailure
		}
		return printUsage(stdout)
	case "version", "--version", "-v":
		if len(args) > 1 {
			reportArgumentError(stderr, args[0], args[1])
			return exitFailure
		}
		return printVersion(stdout, ver)
	default:
		reportUnknownCommand(stderr, args[0])
		return exitFailure
	}
}

// printUsage writes the usage text and reports whether it succeeded.
func printUsage(stdout io.Writer) int {
	if _, err := fmt.Fprint(stdout, usage); err != nil {
		return exitFailure
	}
	return exitSuccess
}

// printVersion writes the version line and reports whether it succeeded.
func printVersion(stdout io.Writer, ver string) int {
	if _, err := fmt.Fprintf(stdout, "gobigo %s\n", ver); err != nil {
		return exitFailure
	}
	return exitSuccess
}

// reportUnknownCommand writes an actionable diagnostic for an unrecognized
// command. The exit status is a failure regardless of whether the diagnostic
// write succeeds, so the write error cannot change the outcome.
func reportUnknownCommand(stderr io.Writer, command string) {
	_, _ = fmt.Fprintf(stderr, "gobigo: unknown command %q\n\nRun 'gobigo help' for usage.\n", command)
}

// reportArgumentError writes an actionable diagnostic for a command that was
// given arguments it does not accept. As with reportUnknownCommand, the exit
// status cannot depend on the diagnostic write outcome.
func reportArgumentError(stderr io.Writer, command, argument string) {
	_, _ = fmt.Fprintf(stderr, "gobigo: %s does not accept arguments (got %q)\n\nRun 'gobigo help' for usage.\n", command, argument)
}
