// Command gobigo is the command-line interface for GoBigO, a Go-native
// static analysis and educational tool for algorithmic complexity.
//
// analyze, explain, and check are read-only: they select Go source, load it,
// discover its syntax, and classify the operations it contains, and they never
// write to a source file, invoke the Go command, resolve a dependency, or execute
// anything analyzed. annotate and strip may write only the selected, eligible Go
// files.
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
explains the time complexity of Go code, today as proved constant-time bounds
and three proved growing bounds for a limited subset of Go operations. analyze,
explain, and check are read-only.
annotate and strip may write only selected, eligible Go files; use --dry-run to
preview a write command without changing anything. No command builds or executes
analyzed code.

Implemented commands:
  analyze TARGET...   Report the time complexity of the named functions and
                      methods, each with its physical source position.
  explain TARGET...   Report the same results statement by statement and
                      expression by expression, with the evidence behind them,
                      a bounded range loop's exact body count, the exact body
                      and guard counts of an integer-halving loop, the exact
                      counts of a pair of nested ranges, and the cumulative work
                      of a proved loop's body statements.
  check TARGET...     Report the same declarations and evaluate them against an
                      explicitly selected complexity budget.
  annotate TARGET...  Insert or refresh GoBigO complexity annotations.
  strip TARGET...     Remove validated GoBigO-owned annotations.
  help                Show this help message.
  version             Print the gobigo version.

Global flags:
  --help, -h          Show this help message and exit.
  --version, -v       Print the version and exit.

Usage:
  gobigo analyze TARGET...
  gobigo explain TARGET...
  gobigo check [--max-time=constant] TARGET...
  gobigo annotate [--dry-run] [--detail=LEVEL] TARGET...
  gobigo strip [--dry-run] TARGET...
  gobigo --help
  gobigo --version

Examples:
  gobigo analyze main.go
  gobigo analyze ./internal/...
  gobigo explain main.go
  gobigo check main.go
  gobigo check --max-time=constant main.go
  gobigo annotate --dry-run main.go
  gobigo annotate --detail=statements main.go
  gobigo strip --dry-run main.go
  gobigo analyze -- -weird-name.go

All commands accept Go files, directories, and recursive patterns, in
any mix and with overlapping targets, and accept several in one invocation.
Relative paths are resolved against the current directory, and standalone files
work without a module or a Git repository. Each also accepts -h or --help for
its own help, and -- so a file whose name begins with "-" can be named; the
targets named before -- are kept. An unknown flag is an error, never a target.
A symbolic link is never followed: naming one is a notice, not a failure. A run
that selects nothing else exits 0 with no report, except check, which evaluates
nothing and reports inconclusive.

What the analysis reports today:
  Time only. A supported tight bound is reported as Θ(1) for the constant-time
  operations the rules cover, and anything else is reported unknown with its
  specific reason. Three growing bounds are proved. The first is Θ(1 + n), where n
  is the length of the slice a range loop traverses, for such a loop whose body
  is straight-line fixed-width scalar work, and for the declaration that holds
  exactly that loop and nothing the loop's bound does not already cover. The
  second is Θ(1 + log₂ N), where N is the value the integer parameter of a
  canonical halving loop — written "for n > 1 { n /= 2 }" or "for n > 1 {
  n = n / 2 }" — held at loop entry, clamped from below at one, for such a loop
  whose guard and one halving step are both established constants, and for the
  declaration that holds exactly that loop as its first statement and, at most,
  a closing return of the same parameter or an integer literal. The third is
  Θ(1 + n·(m + 1)) for a pair of nested slice ranges over two independent slice
  parameters, where n and m are the two lengths at outer range entry. Branches,
  strings, conversions, generic functions, opaque calls, sibling loops, and unresolved imports have no bound yet. No space measure,
  best/worst/expected case, or optimization advice is reported. Every reported
  time claim names the size it grows in and the scope it is measured over.

  explain adds one frequency, as "body entries: exactly n per entry into this
  loop, where n = len(values) is the length the slice held at range entry, and
  a nil or empty slice gives zero". The size is stated in the symbol n unless
  the ranged parameter is itself named n, in which case both the count and its
  definition use m instead, as in "exactly m ... where m = len(n)". The count is
  a separate fact from the bound and never becomes one on its own: a loop whose
  body the rules cannot cost states the count and stays unknown, and one they can
  cost states Θ(1 + n) beside it. A count is stated only for a range statement
  that is a direct statement of one non-generic function declaration's own body,
  over that declaration's own slice parameter of fixed-width scalar elements,
  with a body on the allowlist of operations that complete. A loop that could end
  early, block, panic, divide, or write to the loop's own variables states no
  count, and neither does one inside a function literal, a conditional, or
  another loop, one over storage the declaration does not own, or one in a
  declaration the checker reported a problem in.

  explain also states two exact counts for one recognized integer-halving loop,
  written "for n > 1 { n /= 2 }" or "for n > 1 { n = n / 2 }" with no init or
  post clause and no other statement, as "halving counts: exactly ⌊log₂ N⌋ body
  executions and exactly ⌊log₂ N⌋ + 1 condition evaluations per entry into this
  loop, where N = max(1, n) is the mathematical maximum of one and the value the
  integer parameter n held at loop entry ...". N is that entry value clamped from
  below at one, so it is not literally the entry value for a nonpositive entry. The
  parameter must be one of that declaration's own fixed-width integer parameters,
  matched by the checker's own object identity on every reference, and a normal
  pointer receiver is admitted; a local, a field, a global, a receiver, a
  non-integer parameter, a generic declaration, a loop inside a function literal or
  another loop or a conditional, a labeled loop, and a declaration the checker
  reported a problem in all state no counts. A value at or below one enters the body
  zero times and evaluates the condition once, because the floor of log base two of
  one is zero.

  Neither count is a bound and neither becomes one on its own. The loop's time is
  proved separately: where the guard comparison and the one halving assignment
  each carry an established unconditional Θ(1) bound with real evidence and no
  assumption, the loop reports Θ(1 + log₂ N) per execution. Unit cost is assumed
  for fixed-width integer operations, so the growth is in the numeric value the
  parameter holds and not in the length of an encoding of it. A loop whose body
  the rules cannot cost keeps its counts and stays unknown. The enclosing
  declaration reports the same bound only in the narrow shape the lift is sound
  for: the loop is the body's first statement, so nothing can change the input
  before the loop is reached, and the one statement that may follow it is an
  ordinary return over the same parameter or an integer literal. A preceding
  reassignment, a return before the loop, a second loop beside it, a mixed body,
  a closure, or a declaration the checker reported a problem in keeps the
  declaration at whatever the ordinary composition reports. A budget comparison
  reads the bound and never these counts.

  explain also states the cumulative work of a direct statement of such a loop's
  body, as "cumulative work: Θ(n) over one entry into the enclosing range loop,
  the range statement at line 7: this statement costs Θ(1) per execution and
  executes exactly n times per entry into that loop, where n = len(values) is the
  length the slice held at range entry, so at a zero size it executes zero times
  and performs zero cumulative work". That figure is one statement's own cost
  taken over the count of one entry into the loop, named by the loop's own
  physical line: it does not replace the statement's Θ(1), is not added to the
  loop's Θ(1 + n) or to the declaration's bound, and says nothing about how many
  times the enclosing declaration reaches the loop.

  For a proved halving loop, explain reports the cumulative work of the
  assignment, Θ(log₂ N), and the comparison, Θ(1 + log₂ N), over one loop
  entry. Both cost Θ(1) per execution. At n = 8 the assignment runs three
  times and the comparison runs four times, including the final failed test.

  For supported nested ranges over two slice parameters, explain shows
  nested counts on the outer statement. With lengths n and m at outer entry,
  the inner loop is entered n times. Its body runs m times per entry and
  n·m times in total. With proved constant work per inner statement,
  the outer range costs Θ(1 + n·(m + 1)) and the inner range its own
  Θ(1 + m), whose body count is "exactly m per outer iteration". An empty
  outer slice costs Θ(1). An empty inner slice still costs Θ(1 + n) across
  the outer traversal. The function has the same bound if it reaches the pair
  once and all other work is straight-line, constant-time scalar work
  touching neither slice. Each direct inner body statement also carries its
  cumulative work, Θ(n·m) over one entry into the outer range, with the exact
  count n·m and zero executions when either slice is empty.

  The indexed product uses two independent []int parameters. It starts
  total at zero, adds a[i] * b[j] in nested loops from zero to each slice
  length (exclusive), then returns total. For lengths n and m, the outer
  guard runs n + 1 times. The inner guard runs m + 1 times per outer
  iteration. The body runs n·m times in total. The pair costs Θ(1 + n·(m + 1))
  and each inner traversal costs Θ(1 + m). These results assume built-in len.
  A sibling file could shadow it, so the constant budget is inconclusive.

  A range with only "if v > 0 { count++ }" takes Θ(1 + n). The condition
  runs n times. The increment runs 0 to n times depending on the values.
  Both counts are zero for an empty slice. The comparison must use a fresh
  signed integer range value on the left and the literal 0 on the right,
  with ==, !=, <, <=, > or >=. The if must have no initializer or else,
  and the integer counter must be local and declared before the loop.

Evidence is single-file: each file is type-checked on its own with no importer
installed, so no import is loaded. Work that depends on an import has no bound
and stays unknown; only a bound that rests on a predeclared name is reported
conditional, with the assumption it rests on. Checking one file on its own can
also report type problems about code that is not available to it. The commands
say so rather than resolve it from a build list or a network.

check reports the named declarations and evaluates them against a budget you
name with --max-time. Only the constant time budget is supported, so --max-time=
constant is the only accepted value: the value is an ASCII token, not a
mathematical expression. Θ(1) is the measured tight bound the analysis reports
for a constant-time declaration and O(1) is the upper limit it is compared
against; neither is ever a flag value. Without --max-time no budget is selected:
the command still reports every named declaration with its bound and an accurate
count, but nothing is evaluated against a policy and the run is inconclusive.
Outcomes are pass, needs improvement, and inconclusive; an unknown, conditional,
or unestablished bound is inconclusive and never a pass, and no declaration is
certified without a selected budget. A declaration whose bound is proved to grow
with an input size is a proven exceedance of this budget and reports needs
improvement. A file the type checker reported a problem in is not fully evaluated
and keeps the run inconclusive.

Expensive but necessary work can be excluded from a check with a directive the
developer writes in the source:

  //gobigo:skip-check <reason>

The token is exact and case sensitive, begins immediately after // with no
space, and is followed by a space and a nonblank reason. In the doc group of a
function or method it excludes the whole declaration; on a line of its own
immediately above one direct statement of a body it excludes that one statement,
a marked loop included with its body. No other placement is recognized and
nothing is inherited from an enclosing scope. A declaration is excluded one way
or the other, so a doc-group directive and a statement directive of the same
declaration overlap and fail the run. An exclusion is not a bound: it
removes the unit from evaluation and changes nothing the analysis reports about
its cost, an excluded declaration is listed with its identity, location, and
reason rather than marked passed or failed, a partially excluded declaration is
reported as partial coverage with no whole-declaration certificate, and a
selection every part of which is excluded is inconclusive. A directive-shaped
comment that is not a valid directive fails the run at the physical path and
line it was attempted at. See gobigo check --help for the full contract.

Annotation detail levels are summary, blocks, statements (the default),
expressions, and educational. A dry run prints only planned unified diffs on
stdout and sends the model note, every summary, notice, diagnostic, warning, and
skip to stderr. A real annotate or strip run also uses stderr for its status and
leaves stdout empty. Only selected, eligible, non-symlink regular files are
written; malformed or protected regions are preserved and reported. An unknown
result is annotated as unknown with its reason, never as a bound.

Not yet implemented: complexity budgets other than the constant time budget,
per-project policy configuration, and comparing a revision against an earlier
one. See README.md for the planned interface and the current status.

Exit status:
  0  success, including a full read-only analysis whose evidence is limited,
     an unchanged file, an explained policy skip, or a check whose every
     evaluated declaration is within its selected budget
  1  unknown command, invalid arguments, invalid target, an attempted exclusion
     that is not a valid directive, or a load, parse, analysis, plan, provider,
     publication, or output write failure
  2  check only: a declaration is proven to exceed the selected budget
  3  check only: inconclusive, meaning nothing was evaluated — including a
     selection every part of which is excluded by directive — a bound could not
     be compared with the budget, or a file could not be fully evaluated. A run
     with an operational failure states no outcome.
`

// commandUsage renders the help of one analysis command. The two differ only in
// the detail they report, so one text serves both.
func commandUsage(command string) string {
	// The explain detail is wrapped by hand: the help is written at a fixed width,
	// and the two commands differ enough in length that one line would otherwise
	// run far past it.
	detail := "the inclusive time bound per invocation of every named function and method"
	if command == "explain" {
		detail = "the inclusive time bound of every statement, expression, and function literal,\n" +
			"together with the evidence and assumptions behind each result"
	}
	return fmt.Sprintf(`gobigo %s TARGET...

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
followed: naming one is a notice, not a failure, and a run that selects nothing
else exits 0 with no report.

Every bound is an inclusive time bound: per invocation of a function or closure,
and per execution of a statement or expression. No space measure, iteration
count, best/worst/expected case, or optimization advice is reported, and no
source file is written, built, or executed.

Evidence is single-file: each file is type-checked on its own with no importer
installed, so no import is loaded. Work that depends on an import has no bound
and stays unknown; only a bound that rests on a predeclared name is reported
conditional, with the assumption it rests on. Checking one file on its own can
also report type problems about code that is not available to it.

Flags:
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
	case "analyze", "explain":
		return runAnalysis(args[0], args[1:], stdout, stderr)
	case "check":
		return runCheck(args[1:], stdout, stderr)
	case "annotate", "strip":
		return runMutation(args[0], args[1:], stdout, stderr)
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

// printCommandUsage writes one analysis command's help and reports whether it
// succeeded.
func printCommandUsage(stdout io.Writer, command string) int {
	if _, err := fmt.Fprint(stdout, commandUsage(command)); err != nil {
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
