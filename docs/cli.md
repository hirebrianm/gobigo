# Command-line interface

Use `analyze` for a summary and `explain` for the evidence behind it.
The [analysis guide](analysis.md) describes supported patterns and assumptions.

## Building and running the CLI

From the repository root, build and inspect an example.

```bash
make build
./bin/gobigo --help
./bin/gobigo analyze examples/traversal.go
```

To build a versioned binary from the checkout, override the version at link time.
`v0.1.0-rc.1` is an example linker label and makes no claim about tags or availability.

```bash
make build VERSION=v0.1.0-rc.1
./bin/gobigo --version
```

Or install the same versioned binary into the configured Go bin directory.

```bash
go install -trimpath -ldflags "-X main.version=v0.1.0-rc.1" ./cmd/gobigo
gobigo --version
```

Both version checks print `gobigo v0.1.0-rc.1`. After a plain `make build` or
`go install ./cmd/gobigo`, the resulting binary reports `gobigo dev` with `--version`.
To check the intended installation, put the [Go bin directory](../README.md#install)
first on `PATH` or run that binary by path. The examples below use the installed command.
You can substitute `./bin/gobigo` in the checkout.

## Commands

Run `gobigo` with no arguments, `help`, `--help` or `-h` for help.
Use `version`, `--version` or `-v` for the version. Both print to stdout and exit 0.
Each command below also accepts `-h` or `--help`, as in `gobigo compare --help`.

| Command | Result |
| --- | --- |
| `gobigo analyze [--package] TARGET...` | Time and supported space bounds per function or method call. |
| `gobigo explain [--package] TARGET...` | Details for statements, expressions and closures, with evidence. |
| `gobigo check [--package] [--max-time=constant] [--json] TARGET...` | A declaration inventory or a [budget check](check.md), optionally as [JSON](check.md#json-reports). |
| `gobigo compare [--protect-proven] [--] BEFORE.json AFTER.json` | [New budget violations](check.md#compare-two-revisions) between two saved checks. |
| `gobigo annotate [--dry-run] [--detail=LEVEL] TARGET...` | Insert or refresh complexity comments. |
| `gobigo strip [--dry-run] TARGET...` | Remove validated GoBigO comments without analyzing the code. |

### Targets and output

For a source command, supply at least one Go file, directory or recursive pattern such as `./...`.
Combine targets freely. Overlapping selections process each file once. Paths are
relative to the current directory, however that directory itself was spelled. A standalone
file needs no module or Git repository.
Flags and targets can mix until `--`. After it, even a name beginning with a dash is a target.
A file system that accepts more than one spelling for one directory entry
selects the stored spelling once, however the target was spelled, and the name
exactly as the directory lists it always stays selectable. A spelling the file
system cannot settle fails the run with a selection error and exits 1: a name
shared by several entries at once, a name the directory listing does not hold
and its entries cannot place, and two spellings of one directory — at any depth
— or of one file under one parent that cannot be listed. Where a directory
cannot be listed the name is kept as validated rather than replaced by a guess.
A refused path stays out of the selection, which is the whole scope the write
commands may modify.

Source selection skips symbolic links with a notice. In default file mode, selecting only
a link exits 0 without a report, except for `check`, which exits 3.
`compare` requires two regular report files, oldest first. It reads no source
and follows no path inside a report. Its one flag, `--protect-proven`, goes before
`--` and requires a conclusive verdict for the
[baseline's proved declarations](check.md#protect-the-proofs-a-baseline-already-holds)
while new violations are still checked everywhere.

Read-only commands write results to stdout. Diagnostics go to stderr.
For `annotate` and `strip`, stdout contains only preview diffs.

| Exit | Meaning |
| --- | --- |
| 0 | Success, including unchanged files, deliberate skips or analysis with limited evidence. See the check and comparison rules below. |
| 1 | Invalid arguments, unknown flags, a bad target or exemption, or a load, parse, analysis, planning, publication or output failure. |
| 2 | A proven violation for `check` or a new violation for `compare`. |
| 3 | Inconclusive, including a successful inventory without a budget. |

Errors take precedence, including incomplete writes of help, reports or diagnostics.
A violation that already existed can fail a [check](check.md#budgets-and-outcomes)
without failing a [comparison](check.md#read-a-comparison).

## Package analysis

Use `--package` when a type or a simple function is defined in a neighboring file. For
example, from the repository root, try the following read-only commands.

```bash
gobigo analyze --package internal/preview
gobigo explain --package internal/preview/diff.go
gobigo check --package --max-time=constant internal/preview/diff.go
```

The last two commands report declarations from `diff.go` only. All three list the active
files used as evidence. See [how siblings affect a budget](check.md#when-selected-files-disagree-about-a-type).
The budget command can exit 2 or 3 even when the analysis ran successfully.

Record the mode with every result, because it changes what a run sees. Without `--package` a
directory target selects the directory's `.go` files, test files included, and each file is
judged alone. With `--package` the run selects that directory's active non-test files and
checks them together. The same declaration can be unknown in one mode and proved in the
other: in this repository `internal/preview/diff.go` reports `foldHash` unknown without the
flag and `Θ(1 + n)`, over the constant budget, with it.

- **Inputs.** GoBigO checks each directory separately using the default Go build context,
  including platform suffixes, build constraints and whether cgo is enabled. It skips
  test files, hidden files and names starting with an underscore. It reads active
  generated files as context and reports their declarations only when explicitly
  selected. It never runs cgo, builds the package or loads imports.
- **Selection.** A file target adds sibling evidence without adding sibling findings. A
  notice identifies an inactive selection. If no selected file is active, the command
  exits 1. Use the default single-file mode to inspect an excluded source.
- **Failures.** A candidate source symlink, conflicting package names or invalid active
  syntax fails that directory. Other directories can still report results. A type error
  in any active file prevents a budget pass, even in a file used only for context.
- **Package proofs.** With `--package` the loader checks the active non-test files of
  the directory together. That completeness says something only about shadowing, and
  it replaces the shadow assumption behind the constant-time rules below. It replaces
  no other shadow assumption about a predeclared name. A bound becomes an established
  `Θ(1)`, recognized by a constant budget, only when that was its last assumption. A
  type error anywhere in the checked set, an active `import "C"`, a dot import, an
  import aliased `nil` or a declaration of the name `nil` refuses the improvement for
  the whole directory. It refuses that improvement alone, so a bound that states no
  shadow assumption keeps its own proof. The rules that gain from it are:
  - nil comparisons, guard returns, direct nil returns and nil-guarded setters. When
    `nil` is actually shadowed the proof may be absent rather than conditional. See
    [comparisons with nil](analysis/branches.md#comparisons-with-nil).
  - slice length, string length and capacity reads over an existing variable or field.
    A map length read keeps its entry-count assumption and stays conditional. See
    [slice capacity](analysis/values.md#slice-capacity) and
    [reading a string length](analysis/values.md#reading-a-string-length).
  - conversions to a predeclared fixed-width scalar type, including the `byte` and
    `rune` names go/types resolves in its own Universe scope. A conversion to a
    non-scalar such as `string` keeps its own assumption. See
    [fixed-width scalar conversions](analysis/values.md#fixed-width-scalar-conversions).
  - the predeclared `min` and `max` built-ins. See
    [numeric min and max](analysis/values.md#numeric-min-and-max).

  A declaration or an explicit import alias binding `len`, `cap`, `min`, `max` or the
  type name a conversion writes refuses that name's improvement alone and never
  another's. The refusals that cloud the whole checked set still refuse all of them.

Use `--package` once before `--`, without a value. It is available only on
`analyze`, `explain` and `check`.

### Finding a declaration in a large report

A report over a whole repository is long, so navigate it instead of reading it. From the
repository root, run these commands in order. They chain with `&&`, so a failed
`mktemp` or a failed report stops the sequence instead of writing to a fallback path.
`explain` keeps its notices on stderr and its report on stdout, so the report goes to one
temporary file that `mktemp` creates outside the checkout. Remove that file with
`rm "$report"` when you are done.

```bash
report=$(mktemp) &&
gobigo explain --package cmd/... internal/... > "$report" &&
awk '/^[^ ]+\.go$/ {file=$0} /^  func compareStatus,/ {print file, $0}' "$report"

gobigo explain --package cmd/gobigo/compare.go
```

The query prints the enclosing file header and the matching declaration line, and the
last command analyzes that one file with its siblings as context. `compareStatus` is
`Θ(1)` because its switch selects among a fixed list of string cases. A length mismatch
ends each test at once, and the byte comparisons that do run stay within the lengths of
those case strings, so the source bounds the work. The switch statement itself and each
case clause stay unknown in the statement list, because which branch runs depends on a
value this analysis does not evaluate. Each individual `return` is reported `Θ(1)` on its
own, because every returned value is a supported fixed-width scalar.

## Annotate and strip commands

Preview changes before writing. From the repository root, try the educational view.

```bash
gobigo annotate --dry-run --detail=educational examples/pairs.go
gobigo strip --dry-run examples/pairs.go
```

An unannotated file produces no strip diff. Remove `--dry-run` to apply changes.
Only `annotate` accepts `--detail=LEVEL` or `--detail LEVEL`. Each level includes the
previous one. A statement may need a block to hold all its fields.

Neither editing command takes `--package`. `annotate` plans every file from
single-file evidence, so its analysis counts and its comments can differ from a
[package analysis](#package-analysis) report on the same file. That difference is
the two runs' evidence, not a disagreement between them.

| Level | What it adds |
| --- | --- |
| `summary` | Summary blocks for functions, methods and other top-level declarations. |
| `blocks` | Comments at control structures. |
| `statements` (default) | Comments at other supported statements. |
| `expressions` | Subexpression results inside the relevant annotations. |
| `educational` | Reasoning and applicable guidance, including the [equal-pair scan](analysis.md#equal-pair-scan) trade-off. |

### Reading a preview

Status, warnings and diagnostics go to stderr in file order. Preview diffs follow the
same order. With writes enabled, stdout stays empty. Each file reports `would change`
or `changed`, `unchanged`, `skipped`, `conflict` or `failed`.

The report groups repeated messages by line. It includes ownership findings,
placement skips, omitted expressions and physical parse errors. The ownership
summary counts every owned line and reads three or more consecutive owned lines
as one inclusive range, so a large file's report stays compact without losing a
position. The analysis summary counts results by certainty, lists distinct
assumptions and import limits, and gives the number of type errors with the
first diagnostic. It shows up to two distinct reasons for unknown costs and
counts the rest. Use `gobigo explain` for full detail. Unknown costs have no
stated bound.

A placement skip names one request, not one declaration. A request whose anchor is not a
standalone line boundary is skipped while the requests around it are placed, so a
one-line declaration can still carry its summary block above its doc comment. Read the
file before concluding that a declaration carries no annotation.

### Writing safely

GoBigO supports writing changes on macOS and Linux. On systems without
[verified file replacement](architecture.md#atomic-writeback-and-conflict-detection), use `--dry-run` to preview
the diff. If a file needs to change, an attempted write on an unsupported platform
leaves it untouched and exits with status 1.

Only selected, eligible regular files can change. Malformed or protected regions stay
intact. Unchanged files keep their identity and modification time. GoBigO checks for
conflicts before an atomic rename per file. Another writer can still intervene because
there is no cross-process lock. A failure leaves earlier replacements in place.

Adding comments can shift source positions even if the line count stays the same.
Replacing a hard-linked file affects only the selected name. Other names retain
the old contents. See the [annotation specification](annotations.md) for ownership
and preservation rules.

### An actual annotation report

Save the source as `demo.go`. Running `gobigo annotate --dry-run demo.go` writes
the diff to stdout and the report below to stderr.

```go
package demo

import "strings"

func A(xs []string) int {
    if len(xs) > 0 {
        return len(strings.TrimSpace(strings.Join(xs, "")))
    }
    return 0
}
```

```text
Note: Bounds are inclusive: per invocation of a function or closure, and per execution
      of a statement or expression. Files are checked in isolation, so uncovered work
      stays unknown.
demo.go: would change
  analysis: 1 established, 2 conditional, 7 unknown
  unknown result at line 3: an import declaration is resolved by the compiler; no
  run-time execution is reported for it
  unknown result at line 5: A is not a supported constant-time function: GoBigO combines
  branch costs only when it recognizes the surrounding function or loop
  5 more unknown results not listed; use gobigo explain for the full list
  conditional assumptions: assumptions at line 6: the predeclared name is not shadowed
  by a declaration in another file of the same package, which this analysis cannot read
  imports were not loaded: 1 import; every operation that depends on one is unknown
  warning: annotation can shift source positions; debugger breakpoints, runtime.Caller,
  panic traces, profiler attribution, and coverage line numbers may move (net line-count
  change: +15 lines)
```

[Documentation index](README.md)
