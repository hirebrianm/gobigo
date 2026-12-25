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

Development builds report `dev`. To override the version at link time, run
`make build VERSION=v0.1.0`. The examples below use the [installed command](../README.md#install).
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
relative to the current directory. A standalone file needs no module or Git repository.
Flags and targets can mix until `--`. After it, even a name beginning with a dash is a target.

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
- **Nil proofs.** When the active set resolves `nil` to the predeclared identifier, the
  nil-shadow assumption behind nil comparisons, guard returns, direct nil returns and
  nil-guarded setters is replaced by the evidence that every active non-test file was
  checked together. A bound becomes an established `Θ(1)`, recognized by a constant
  budget, only when that was its last assumption. A type error anywhere in the checked
  set, an active `import "C"`, a dot import, an import aliased `nil` or a declaration of
  the name `nil` refuses settlement, and when `nil` is actually shadowed the nil proof
  may be absent rather than conditional. See
  [comparisons with nil](analysis/branches.md#comparisons-with-nil).
- **Len and cap proofs.** The same settlement covers the constant-time `len` and `cap`
  descriptor reads: a slice length, a string length or a capacity read over an existing
  variable or field keeps the evidence that every active non-test file was checked
  together in place of the shadow assumption, and becomes an established `Θ(1)` when
  that was its last assumption. A map length read keeps its entry-count assumption and
  stays conditional. A declaration or an explicit import alias binding `len` or `cap`
  refuses the settlement of that name alone, and never the nil one; the refusals that
  cloud the whole checked set listed above still refuse all of them. See
  [slice capacity](analysis/values.md#slice-capacity) and
  [reading a string length](analysis/values.md#reading-a-string-length).
- **Conversion proofs.** The same settlement covers a conversion to a predeclared
  fixed-width scalar type: its shadow assumption is replaced by the evidence that every
  active non-test file was checked together, and the bound becomes an established `Θ(1)`
  when that was its last assumption. Settlement covers the names go/types resolves in
  its own Universe scope, `byte` and `rune` included. A declaration or an explicit import
  alias binding the name a conversion writes refuses that name's settlement alone, and
  the refusals that cloud the whole checked set listed above still refuse all of them. A
  conversion to a non-scalar such as `string` keeps its own assumption. See
  [fixed-width scalar conversions](analysis/values.md#fixed-width-scalar-conversions).
- **Selection proofs.** The same settlement covers the predeclared `min` and `max`
  built-ins: their shadow assumptions are replaced by the evidence that every active
  non-test file was checked together, and the bound becomes an established `Θ(1)` when
  that was its last assumption. A declaration or an explicit import alias binding `min`
  or `max` refuses that name's settlement alone, and never the other's; the refusals
  that cloud the whole checked set listed above still refuse all of them. See
  [numeric min and max](analysis/values.md#numeric-min-and-max).

Use `--package` once before `--`, without a value. It is available only on
`analyze`, `explain` and `check`.

## Annotate and strip commands

Preview changes before writing. From the repository root, try the educational view.

```bash
gobigo annotate --dry-run --detail=educational examples/pairs.go
gobigo strip --dry-run examples/pairs.go
```

An unannotated file produces no strip diff. Remove `--dry-run` to apply changes.
Only `annotate` accepts `--detail=LEVEL` or `--detail LEVEL`. Each level includes the
previous one. A statement may need a block to hold all its fields.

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
placement skips, omitted expressions and physical parse errors. The analysis summary
counts results by certainty, lists distinct assumptions and import limits, and gives
the number of type errors with the first diagnostic. It shows up to two distinct
reasons for unknown costs and counts the rest. Use `gobigo explain` for full detail. Unknown costs have no stated bound.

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
