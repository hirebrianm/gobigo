// Command gobigo is the command-line interface for GoBigO, a Go-native
// static analysis and educational tool for algorithmic complexity.
//
// analyze, explain, check and compare are read-only: the first three select Go
// source, load it, discover its syntax, and classify the operations it contains,
// and compare reads two saved check reports and states the difference between
// them. None of the four writes to a source file, invokes the Go command,
// resolves a dependency, or executes anything analyzed. annotate and strip may
// write only the selected, eligible Go files.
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

Commands
  gobigo analyze [--package] TARGET...
                              Report time and supported space bounds per call.
  gobigo explain [--package] TARGET...
                              Show statement and expression costs with evidence.
  gobigo check [--package] [--max-time=constant] [--json] TARGET...
                              Check a budget or list results without judging.
  gobigo annotate [--dry-run] [--detail=LEVEL] TARGET...
                              Insert or refresh complexity comments.
  gobigo strip [--dry-run] TARGET...
                              Remove validated GoBigO comments.
  gobigo compare [--protect-proven] BEFORE.json AFTER.json
                              Compare two saved constant-budget check reports.
  gobigo help                 Show this help. Also --help or -h.
  gobigo version              Print the version. Also --version or -v.

Quick start from the source checkout
  go run ./cmd/gobigo analyze examples/traversal.go

With gobigo installed
  gobigo explain examples/traversal.go
  gobigo check --max-time=constant examples/scalar.go
  gobigo annotate --dry-run examples/traversal.go
  gobigo strip --dry-run ./internal/...

Use gobigo analyze --help or the same flag on another source command.
See docs/README.md for guides, docs/cli.md for syntax and README.md for status.

Targets
  Mix Go files, directories and recursive patterns such as ./... in one run.
  Paths are relative to the current directory. Standalone files need no module
  or Git repository. Overlapping targets are allowed. Use -- before a name
  beginning with a dash, as in gobigo analyze -- -demo.go. Earlier targets
  still count. Unknown flags are errors. GoBigO skips symbolic links.

Writes and previews
  analyze, explain and check are read-only. No command builds or executes
  the source being analyzed. annotate and strip write selected, eligible
  regular files unless you specify --dry-run. A preview prints unified diffs
  on stdout. Real writes leave stdout empty. Both send status and diagnostics
  to stderr. GoBigO preserves malformed or protected regions and reports skips.

  Annotation levels are summary, blocks, statements (default), expressions
  and educational. See docs/annotations.md for ownership and safety rules.

Budget checks
  Only --max-time=constant selects a budget. An established Θ(1) fits O(1).
  An established growing cost exceeds it. Conditional and unknown bounds are
  inconclusive. Without a budget, check reports the inventory and exits 3
  on a successful run. Counts alone never decide a budget.

  To exclude necessary work, use //gobigo:skip-check <reason> with a nonblank
  reason in a function or method doc group, or immediately above one direct
  statement in its body. Marking a loop excludes its body too. Statement
  exclusions give partial coverage. They cannot certify the whole function.
  Malformed or overlapping directives fail the run. See docs/check.md.

Comparing revisions
  Compare two saved JSON reports to find new budget violations. Use the same
  mode and targets with --max-time=constant. Add --protect-proven to require
  a conclusive verdict for every baseline proof; new violations are still
  checked everywhere. See gobigo compare --help.

Exit status
  0  Success. A comparison found no new violations. Existing ones may remain.
     Under --protect-proven, every baseline proof must also be retained.
  1  Invalid usage or operational error.
  2  check found a proven violation, even if other results are inconclusive.
     compare found a new violation.
  3  A check or comparison is inconclusive. A check without a budget always
     exits 3 after a successful evaluation.

Analysis limits
  GoBigO checks files independently by default. With --package, analyze,
  explain and check resolve types and simple calls across active non-test
  files in each directory. Only selected active files contribute findings.
  Imports stay unloaded. Uncovered work stays unknown.
  A sibling file could shadow a built-in such as len. Conditional results
  name their assumptions. See docs/analysis.md for supported patterns.

  A direct call to a scalar leaf takes Θ(1) when evaluating
  each argument has established constant cost. The same holds for a direct
  call to a scalar value-receiver method leaf on a plain scalar receiver.
  Calls to wrappers, other methods and closures remain unknown. A function
  that passes its own []int to a proven scan and returns its int result can
  inherit the scan's cost.
  The math/bits models cover direct wrappers of OnesCount64 and Reverse64
  under stated assumptions. Calls to these wrappers stay unknown.

  Integer counters use N = max(0, n). Fixed limits can give constant time
  only when the loop body also qualifies. The analyzer supports one direct
  halving recursion with Θ(1 + log₂ N) per invocation for N = max(1, n).
  A single recursive step from n to n-1 with a base at n <= 1 can take
  Θ(1 + N) per invocation for N = max(0, n).

Reading the examples
  The first-match scan has two tight conditional cases for the size
  n = len(values) at entry. Best is Θ(1) and worst is Θ(1 + n). An empty
  slice performs the one guard that fails and no comparison. Because the
  scan assumes built-in len, no unqualified time is reported and the
  constant budget stays inconclusive. From the statements level up, the
  loop, its equality test and the match return each carry conditional
  counts over one entry into the loop.

  CountEqualPairs compares n·(n - 1)/2 pairs. The derivation sums the
  comparisons and adds the loop overhead. Use annotate --detail=blocks
  to see the counts on the loops and comparison. The statements level
  also shows the range of executions for the increment. Each total covers
  one entire outer traversal. Use annotate --detail=educational to put both
  equations in a single Bound field on the outer loop. The constant budget
  stays inconclusive because len could be shadowed.

  Compare a one-pass frequency map and its memory cost in examples/pairs.go.
  Expected linear time assumes favorable hashing. Go promises no worst-case
  map bound. In CountCarries, amortized time refers to the stated sequence.
  An individual operation can take longer.

Logical storage
  Supported scalar functions report additional space and output space of
  Θ(1). No other space measure is inferred for that shape. Other proofs can
  report total space or cumulative allocation. The halving recursion uses
  Θ(1) output space and Θ(1 + log₂ N) stack space per invocation. The stack
  measure counts logical frames and no physical bytes. Decreasing by one
  uses Θ(1 + N) stack space and returns a single fixed-width integer.

Not yet implemented
  Other budgets and project policy files.
`

// commandUsage renders the help of one analysis command. The two differ only in
// the detail they report, so one text serves both.
func commandUsage(command string) string {
	// The explain detail is wrapped by hand: the help is written at a fixed width,
	// and the two commands differ enough in length that one line would otherwise
	// run far past it.
	detail := "the inclusive time bound per invocation of every named function and method, and the\n" +
		"space measures of every declaration the storage rules prove"
	if command == "explain" {
		detail = "the inclusive time bound of every statement, expression, and function literal,\n" +
			"together with the evidence and assumptions behind each result and behind each\n" +
			"space measure"
	}
	return fmt.Sprintf(`gobigo %s [--package] TARGET...

Report %s.

Every result is reported in discovery order with the physical source position it
was found at. A supported tight bound is reported as Θ(1), and the proved growing
bounds as Θ(1 + n) and Θ(1 + log₂ N), each with the size it grows in and the
scope it is measured over; anything the rules do not cover is reported unknown
with its specific reason, and a conditional bound lists the assumption it rests
on.

Targets: Go files, directories, and recursive patterns such as ./..., in any mix
and with overlapping targets, resolved against the current directory. Standalone
files work without a module or a Git repository. A symbolic link is never
followed. By default, selecting only a symbolic link produces a notice and
exits 0 with no report.

Time bounds cover one invocation or one execution. For supported functions,
analyze and explain also report logical storage. The slice sum includes total
space. The slice clone includes conditional output and cumulative allocation
bounds. The allocation lifetime proof adds a conditional working bound over
two lengths beside its output and cumulative allocation. None of these
estimates predicts runtime bytes, and neither command writes, builds or
executes the selected source.

GoBigO defaults to single-file checks. Neither mode loads imports. The two
math/bits models for OnesCount64 and Reverse64 and bounds that
depend on built-ins are conditional.
Other import-dependent work stays unknown. Checking a single file can
report type errors when definitions in other files are unavailable.

Flags:
  --package    Check active non-test files together in each directory.
               Generated files can supply context. Only selected active
               files get results. If none are active, the command exits 1.
  -h, --help   Show this help and exit.
  --           Treat every remaining argument as a target, so a file whose name
               begins with "-" can be named. Targets named before -- are kept.

Exit status:
  0  success, including an analysis whose evidence is limited
  1  invalid invocation or target, or a load, parse, analysis, or output failure
`, command, detail)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, version))
}

// run executes the gobigo CLI and returns the process exit status. The
// arguments, output streams, and version are parameters so the behavior is
// fully testable without spawning a subprocess.
func run(args []string, stdout, stderr io.Writer, ver string) int {
	if len(args) == 0 {
		return printText(stdout, usage)
	}

	switch args[0] {
	case "help", "--help", "-h":
		if len(args) > 1 {
			reportArgumentError(stderr, args[0], args[1])
			return exitFailure
		}
		return printText(stdout, usage)
	case "version", "--version", "-v":
		if len(args) > 1 {
			reportArgumentError(stderr, args[0], args[1])
			return exitFailure
		}
		return printText(stdout, "gobigo "+ver+"\n")
	case "analyze", "explain":
		return runAnalysis(args[0], args[1:], stdout, stderr)
	case "check":
		return runCheck(args[1:], stdout, stderr)
	case "annotate", "strip":
		return runMutation(args[0], args[1:], stdout, stderr)
	case "compare":
		return runCompare(args[1:], stdout, stderr)
	default:
		reportUnknownCommand(stderr, args[0])
		return exitFailure
	}
}

// printText returns the exit status for help and version output.
func printText(w io.Writer, text string) int {
	if writeText(w, text) != nil {
		return exitFailure
	}
	return exitSuccess
}

// Call Write directly so a promoted WriteString cannot bypass the writer.
func writeText(w io.Writer, text string) error {
	n, err := w.Write([]byte(text))
	if err == nil && n != len(text) {
		err = io.ErrShortWrite
	}
	return err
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
