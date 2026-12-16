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

GoBigO analyzes the time complexity of Go code and reports logical storage
for supported declarations. analyze, explain, and check are read-only.
annotate and strip may write only selected, eligible Go files; use --dry-run to
preview a write command without changing anything. No command builds or executes
analyzed code.

Implemented commands:
  analyze TARGET...   Report the time complexity of the named functions and
                      methods, each with its physical source position, and the
                      space measures of every declaration the storage rules
                      prove.
  explain TARGET...   Report the same results statement by statement and
                      expression by expression, with the evidence behind them,
                      a bounded range loop's exact body count, the exact body
                      and guard counts of an integer-halving loop, the exact
                      counts of a pair of nested ranges, the cumulative work
                      of a proved loop's body statements, and the evidence
                      behind each space measure.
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
  Time bounds cover constant-time operations, fixed-count loops, linear
  slice traversals including indexed sums, loops over an integer parameter,
  logarithmic integer halving, one direct halving recursion, integer switches,
  scalar guard returns, constant string returns and selected nested loops.

  A loop that counts or sums the indices below n can take
  Θ(1 + N) for N = max(0, n). The function must initialize its accumulator,
  run the loop and return the accumulator without other work.

  Each growing bound names its inputs and scope. Unsupported work stays
  unknown with a reason. A slice's length and capacity are each one
  constant-time read of its descriptor, conditional on len and cap being
  the built-ins.

  For && and ||, Go may skip the right operand. GoBigO reports Θ(1)
  only if both operands have constant cost. Any assumptions on either
  side also apply to the result.

  A direct call to a scalar leaf in this file takes Θ(1) when evaluating
  the argument has established constant cost. The checker must resolve
  the function itself. A leaf takes one named scalar parameter and returns
  one unnamed scalar in a single supported expression without calls.
  Calls to wrappers, methods and closures remain unknown.

  A single switch on an integer input can select a string label
  in Θ(1) per call. The switch must be the entire body, with fixed
  cases, a default and one literal return per clause. The proof
  applies to the declaration as a whole.

  A function with one if and a return on each path takes Θ(1) when
  the condition and both returns have constant cost. The second
  return can follow the if or appear in an else block.

  GoBigO models math/bits.OnesCount64 and math/bits.Reverse64 when
  math/bits is the only import. Each wrapper takes one named uint64
  and directly returns the operation on that parameter. The result
  must be unnamed and match the standard signature. The bound assumes
  that signature and constant work under the fixed-width model.
  Calls to these wrappers stay unknown.

  For supported scalar functions, analyze and explain also report
  additional space and output space, each Θ(1) per invocation. The first
  covers the logical call frame and working storage. The second covers
  the returned scalar. The slice sum also reports total space Θ(1 + n).
  This counts the n input elements once and excludes spare capacity.
  The slice allocation and copying pattern reports Θ(1) additional space,
  Θ(n) output space, and Θ(n) cumulative allocation per invocation, all
  conditional on len, make and copy being the built-ins and on the
  allocation succeeding. Total space stays unknown.
  The frequency map pattern reports Θ(1 + d) additional space and Θ(1)
  output space per invocation, where d counts the distinct values in the
  input, conditional on make being the built-in and on the allocation
  succeeding.
  The allocation lifetime pattern reports Θ(1 + min(1, n)·m) working space,
  Θ(1) output space and Θ(n·m) cumulative allocation per invocation, for a
  loop that allocates one fresh buffer at each entry and keeps no reference
  to it. At most one logical buffer is reachable at a time. The estimate
  assumes built-in make, len and copy and successful allocation.
  Time and total space stay unknown for all three conditional patterns.
  These estimates do not predict runtime bytes. No other space measure is
  reported for those five patterns. explain shows the storage evidence.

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

  For the triangular CountEqualPairs example, explain shows the guard
  and body counts on the outer loop. Assuming built-in len, the inner
  loop compares n·(n - 1)/2 pairs. The guarded increment runs between
  zero and that many times. The outer loop and the function both cost
  Θ(1 + n²) per entry and per invocation under that same assumption.
  The derivation sums the comparisons and adds the loop overhead.
  Use annotate --detail=educational to put both equations in a single
  Bound field on the outer loop.
  For this function, explain and educational annotations describe
  a one-pass frequency map and its memory cost. Expected linear time
  depends on the hashing model. Go promises no worst-case map bound.
  Use annotate --detail=blocks to see the counts on the loops and
  comparison. The statements level also shows the range of executions
  for the increment. Each total covers one entire outer traversal.
  The constant budget stays inconclusive because len could be shadowed.

  The first-match scan walks a []int from zero and returns the index
  of the first element equal to the target, or minus one when there is
  none. Its summary states two tight conditional cases rather than one
  bound. Best is Θ(1), because a match at the front ends the call after
  one comparison. Worst is Θ(1 + n), because a match at the last
  position or none at all compares every element. An empty slice
  performs the one guard that fails and no comparison. Both cases share
  the size n = len(values) at entry and assume built-in len, so the
  constant budget stays inconclusive and no unqualified time is
  reported. No iteration annotation exists for this shape yet, and no
  statement inside it changed.

  In CountCarries, one operation is an entire inner traversal.
  For n > 0, explain shows Θ(1) amortized time across the n operations
  of one invocation. For n ≤ 0 there are no operations and no average.
  From --detail=blocks upward, annotate states the sequence and the
  amortized time on the inner loop. A single operation can take longer.
  The constant budget stays inconclusive.

  A range with only "if v > 0 { count++ }" takes Θ(1 + n). The condition
  runs n times. The increment runs 0 to n times depending on the values.
  Both counts are zero for an empty slice. The comparison must use a fresh
  signed integer range value on the left and the literal 0 on the right,
  with ==, !=, <, <=, > or >=. The if must have no initializer or else,
  and the integer counter must be local and declared before the loop.

  The direct halving recursion returns zero for n <= 1 and otherwise
  returns one plus the result of calling itself on n/2. With one named
  int parameter and one unnamed int result, this exact shape takes
  Θ(1 + log₂ N) per invocation for N = max(1, n). The proof applies to the
  declaration. Calls to it stay unknown.

  This recursion uses Θ(1) output space and Θ(1 + log₂ N) stack space per
  invocation. The peak includes the base case. Additional space counts the
  same frames once. The stack measure counts logical frames and no physical bytes.

GoBigO uses single-file type checking without loading imports. The two
math/bits models above and bounds that depend on built-ins are conditional.
Other import-dependent work stays unknown. Checking a single file can
report type errors when definitions in other files are unavailable.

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
one. See docs/README.md for the guides and README.md for project status.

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
	detail := "the inclusive time bound per invocation of every named function and method, and the\n" +
		"space measures of every declaration the storage rules prove"
	if command == "explain" {
		detail = "the inclusive time bound of every statement, expression, and function literal,\n" +
			"together with the evidence and assumptions behind each result and behind each\n" +
			"space measure"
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

Time bounds cover one invocation or one execution. For supported functions,
analyze and explain also report logical storage. The slice sum includes total
space. The slice clone includes conditional output and cumulative allocation
bounds. The allocation lifetime proof adds a conditional working bound over
two lengths beside its output and cumulative allocation. None of these
estimates predicts runtime bytes, and neither command writes, builds or
executes the selected source.

GoBigO uses single-file type checking without loading imports. The two
math/bits models for OnesCount64 and Reverse64 and bounds that
depend on built-ins are conditional.
Other import-dependent work stays unknown. Checking a single file can
report type errors when definitions in other files are unavailable.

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
