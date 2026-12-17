# Complexity budget checks

Use `gobigo check --max-time=constant TARGET...` to check whether work stays within
a constant-time budget. Start with `gobigo check examples/scalar.go --max-time=constant`
from a checkout. Omit the flag for a read-only inventory.

## Budgets and outcomes

Read the first row that applies. The order matters when different files yield different results.

| Exit | Result | What happened |
| --- | --- | --- |
| 1 | Failure | Invalid arguments, a malformed exemption, a target, load, parse or analysis failure, or an output error prevented a successful run. |
| 2 | Needs improvement | At least one assessed unit provably exceeds the selected budget. Other findings may be inconclusive. |
| 3 | Inconclusive | No budget was selected, nothing was assessed, a type-checking gap remains or some work has no comparable bound. |
| 0 | Pass | All assessed work is within the selected budget. A partial pass covers only the statements assessed. |

An operational failure takes precedence over every budget verdict. In text mode, a file failure leaves findings
from other files visible without an overall outcome. JSON requires a completed evaluation. Unknown or conditional work
alone cannot pass a check or establish a violation.

## JSON reports

Use `--json` to capture one UTF-8 JSON object. For example, from the repository root, try this command.

```bash
gobigo check --json --max-time=constant examples/traversal.go > check.json
```

This example exits `2` because the traversal exceeds a constant budget. Read the
report on exits `0`, `2` and `3`. Keep stderr separate for diagnostics. Discard
stdout on exit `1`, including after a write error. Help always prints text.

**Contract `gobigo.check/v1`.** Check `schema` before reading other fields.
`mode` is `file` or `package`. `budget` is `constant` or `none`. `outcome` is
`pass`, `needs_improvement` or `inconclusive`. Empty lists are `[]`.

| Field | Contents |
| --- | --- |
| `files` | Each input's slash-separated `path`, `selected` flag, `type_gap` flag and number of unloaded `imports`. Context files have `selected: false`. |
| `type_gaps` | Number of files with incomplete type information, including context. |
| `findings` | One record per evaluated declaration with `file`, receiver-qualified `name`, physical `line`, `verdict`, `time` and `reason`. |
| `skipped` | Excluded declarations with `file`, `name`, `line`, `directive_line` and `reason`. |
| `partial` | Declarations with `file`, `name`, `line`, `time`, `excluded` lines and reasons, and `assessed` statements. Only the assessed statements get verdicts. |
| `counts` | Whole declarations by verdict (`within`, `over`, `inconclusive`) and certainty (`established`, `conditional`, `unknown`), plus `evaluated`. |
| `statements` | Statement verdict counts plus `total`, `missing` and `excluded`. Excluded statements are outside the total. |

An assessed statement has `line`, `time`, `reason` and `verdict`. Its verdict can
also be `missing` if analysis produced no record. Check `partial` before treating
a pass as whole-declaration coverage. Check `skipped` for omitted work.

The `time` object describes one invocation or statement execution. It carries
`kind` (`theta` or `unknown` for check results), `expression`, `certainty`, `growth`, `dimensions`,
`assumptions` and `evidence`. Growth is `constant`, `logarithmic`, `linear`,
`sequential`, `nested`, `triangular` or `unknown`. Each dimension lists its
`name`, `symbol` and `definition` in expression order. Read the verdict directly.
A measured bound alone cannot tell you whether the user selected a budget.

Paths under the working directory are relative. Other paths are absolute. JSON
preserves filename characters, including newlines. Paths must be valid UTF-8.
Treat filenames and reasons as data and escape them before terminal display.
Explanatory wording can change. Keep repeated names such as `func init` separate.

## Compare two revisions

Run `gobigo compare before.json after.json` to find declarations that newly
exceed a constant budget. Use the same GoBigO binary, working directory,
targets and package mode for both revisions. Run the installed binary directly
so the shell receives its exit status.

1. On the first revision, save a [JSON report](#json-reports).

   ```bash
   gobigo check --json --max-time=constant ./... > before.json
   ```

2. After changing the code, run the same check and compare the reports.

   ```bash
   gobigo check --json --max-time=constant ./... > after.json
   gobigo compare before.json after.json
   ```

A check that exits `2` or `3` still produces a usable report. Stop on exit `1`.
For package analysis, add `--package` to **both** checks. The comparison reads
only the two saved reports. It checks their structure, verdicts and counts.
Use trusted reports because it cannot verify which code produced them.

For GoBigO's own source, [`make complexity-report`](development.md#save-a-complexity-report)
builds the current revision and produces a package-mode report.

### Read a comparison

GoBigO matches declarations by the exact pair of file path and name, including
the receiver type. Moving a function down a few lines preserves the match.
Moving it to another file or renaming it appears as a removal and an addition.
Duplicate keys such as two `func init` entries in one file are ambiguous.

A new violation means that a unique declaration now has a proven over-budget
verdict and did not have one before. That includes new declarations and those
previously unassessed. An analysis improvement may reveal an existing cost.
Only a move from over budget to within budget counts as resolved.

| Exit | Meaning |
| --- | --- |
| `1` | A report is unreadable, malformed or incompatible, or writing the comparison failed. Both inputs need the same mode and an explicit constant budget. |
| `2` | At least one new violation was proved. Other declarations may have incomplete coverage. |
| `3` | No new violation was proved, but a type gap, ambiguity, removal, coverage gap or lack of matches prevents a conclusion. |
| `0` | No new violations. Previously over-budget declarations may still be over budget. |

Skipped, partial and inconclusive results on either side are coverage gaps.
The report shows changes to whole-declaration verdicts and growth classes.
It does not rank growth formulas, match individual statements, or count a
changed line number as a regression. The counts can overlap. A newly added
function that exceeds the budget counts as both added and newly over budget.

## How the check decides

The only supported budget is `--max-time=constant`. It can appear before or after the targets.
Use the literal flag value `constant`. The mathematical upper limit is `O(1)` and the analyzer
reports the tight bound `Θ(1)` for known constant work. The command has no implicit budget,
project policy file or saved baseline.

By default the unit is one invocation of a named function or method. A
[statement exemption](#excluding-expensive-but-necessary-work) changes the units assessed.
A loop's local cost alone cannot establish the cost of the enclosing declaration.

- **Within budget.** The bound must be an established `Θ(1)` with evidence and no assumptions.
- **Over budget.** Examples include a full traversal taking `Θ(1 + n)`, a halving loop or direct
  halving recursion taking `Θ(1 + log₂ N)`, and nested ranges taking `Θ(1 + n·(m + 1))`.
  [Two sequential traversals](analysis.md#two-sequential-traversals) take `Θ(1 + n + m)`.
  Both size variables matter even if one slice is empty. A
  [rune count](analysis.md#counting-runes-in-a-string) uses the byte length of its input.
  A supported
  [integer loop](analysis.md#loops-over-an-integer-parameter) takes `Θ(1 + N)` for `N = max(0, n)`.
  It exceeds the constant budget even though the loop skips its body for nonpositive inputs.
- **Inconclusive.** An opaque call, an unproved cost, a conditional indexed traversal or
  incomplete evidence leaves the unit unclassified against the budget. A
  [binary search](analysis.md#iterative-binary-search) with separate best and worst cases
  also lacks a single time bound for the budget. An exclusion can
  document why expensive work is necessary. It supplies no evidence of a cheaper cost.

The evaluator uses typed growth, certainty, evidence and size fields. Symbols and expressions
must agree with the declared dimensions. An inconsistent record cannot justify a verdict.
The comparison never depends on the wording of a reason.

**Reading a report.** Each finding names its file, physical line, declaration and receiver
when applicable. Growing bounds show input sizes and scope. Conditional and unknown results
identify the assumptions or missing evidence. The summary separates budget verdicts,
evidence counts, gaps and any statement-level results. Reports go to stdout and diagnostics
to stderr. The analysis model note appears once per invocation.

By default, files are checked independently. An unresolved import or a missing sibling declaration may
limit the evidence even for a package that builds. A type-checking gap prevents a pass
while preserving independent findings. See [the analysis guide](analysis.md) for details.

### When selected files disagree about a type

Suppose `names.go` contains a package-level type alias.

```go
package demo

type int = string
```

A second file, `ops.go`, uses that name.

```go
package demo

func Join(a, b int) int { return a + b }
```

In this package, `+` concatenates strings. Reading `ops.go` alone makes the same
expression look like fixed-width addition. Run the check with both files selected.

```bash
gobigo check --max-time=constant names.go ops.go
```

The budget check reports `Join` as unknown and exits 3. It names the conflicting type
and the file that declares it. The check compares selected files in the same directory
with the same package name. It follows uses through local aliases, package variables,
constants and functions declared in the same file. It leaves unrelated declarations
eligible for evaluation. A conflict can also invalidate a bound that would otherwise
exceed the budget. Independent proven violations still take precedence.
A statement exemption keeps the remaining statements in an affected function
inconclusive. Whole-declaration exemptions still apply.

**Selection matters.** Without `--package`, selecting only `ops.go` can still give a
constant-time pass. To resolve the alias while evaluating just `Join`, run

```bash
gobigo check --package --max-time=constant ops.go
```

The checker now sees `names.go`. The string concatenation has no established constant
bound, so the check exits 3. If you change the alias to `type int = int64`, the same
command recognizes fixed-width addition and exits 0.

[Package analysis](cli.md#package-analysis) checks active sources in the directory
together. Only selected active declarations count toward the budget. Exemptions apply
to those declarations. A type error in a context file still prevents a pass. With no
budget, the same flag gives an inventory based on the shared type information.

## An actual budget report

This is the real output of `gobigo check --max-time=constant` over the same file the
[analysis report](analysis-report.md) shows `gobigo analyze` reporting on. The declaration
is unknown because of the branch, and the report says exactly why rather than treating
the missing bound as a violation:

```text
Note: check evaluates the named functions and methods against the budget you select and
      reports the time bound per invocation of each. Files are checked in isolation, so
      a declaration whose bound the analysis could not establish stays inconclusive.
  width.go: func Width, line 5: unknown
      Width is not a supported constant-time function: conditional execution is not
      supported; how many times a branch runs depends on the condition's value, which
      this analysis does not evaluate
budget: constant time O(1) per invocation, selected with --max-time=constant
evaluated 1 declaration: 0 within, 0 over, 1 inconclusive (0 established, 0 conditional, 1 unknown)
0 files could not be evaluated, 0 with a type-checking gap
outcome: inconclusive
```

And over the canonical sum the same command reports a proven exceedance: the finding names the declaration, its
physical position, the bound, the size it grows in and the scope it is measured over, the budget, and the outcome:

```text
  sum.go: func Sum, line 4: Θ(1 + n)
      n = len(values), measured over one invocation of the declaration
      exceeds the O(1) per invocation budget selected with --max-time=constant
budget: constant time O(1) per invocation, selected with --max-time=constant
evaluated 1 declaration: 0 within, 1 over, 0 inconclusive (1 established, 0 conditional, 0 unknown)
0 files could not be evaluated, 0 with a type-checking gap
outcome: needs improvement
```

The [halving example](analysis-report.md#halving-an-integer) also exceeds the budget and exits with `2`.

```text
  halve.go: func Halve, line 4: Θ(1 + log₂ N)
      N = max(1, n), measured over one invocation of the declaration
      exceeds the O(1) per invocation budget selected with --max-time=constant
budget: constant time O(1) per invocation, selected with --max-time=constant
evaluated 1 declaration: 0 within, 1 over, 0 inconclusive (1 established, 0 conditional, 0 unknown)
0 files could not be evaluated, 0 with a type-checking gap
outcome: needs improvement
```

The same command over a file whose only declaration is an established constant passes, and because the bound already
says what happened no reason is repeated beneath it:

```text
  answer.go: func Answer, line 4: Θ(1)
budget: constant time O(1) per invocation, selected with --max-time=constant
evaluated 1 declaration: 1 within, 0 over, 0 inconclusive (1 established, 0 conditional, 0 unknown)
0 files could not be evaluated, 0 with a type-checking gap
outcome: pass
```

The bare command over the first file states that no policy was selected, and still distinguishes an unknown bound from
the absence of a budget:

```text
  width.go: func Width, line 5: unknown
budget: none selected
no budget selected; this release evaluates a constant time budget only. Use
--max-time=constant to evaluate against it.
evaluated 1 declaration: 0 within, 0 over, 1 inconclusive (0 established, 0 conditional, 1 unknown)
0 files could not be evaluated, 0 with a type-checking gap
outcome: inconclusive
```

A file the type checker reported a problem in is not fully evaluated. Its independent declaration keeps its finding
and its within-budget verdict, the diagnostic is stated once at the file with the position the checker reported, the
file's limitations block names the file it belongs to, and the run is inconclusive rather than a pass:

```text
illtyped.go: analyzed with limitations:
    1 type error reported: line 3, column 13: type error reported for this operation;
    its cost is not classified
    the checker establishes types in isolation and lacks the context of the rest of
    the package, so it cannot establish every type here; single-file checking alone
    cannot determine whether the package is valid
  illtyped.go: func Independent, line 6: Θ(1)
budget: constant time O(1) per invocation, selected with --max-time=constant
evaluated 1 declaration: 1 within, 0 over, 0 inconclusive (1 established, 0 conditional, 0 unknown)
0 files could not be evaluated, 1 with a type-checking gap
outcome: inconclusive
```

The diagnostic stream states the gap once, at the file it concerns, with the count the checker's own report carries
and what the gap costs the run:

```text
gobigo: check: illtyped.go: 1 type error in this file's own code, so no declaration in it is certified and the run cannot pass
```

Standard output carries the file's limitations block, the diagnostic once with the position the checker reported, and
the statement that the checker established types in isolation. What it reports is a limit of that evidence, so nothing
in the report reads the file as ill typed.

## Excluding expensive but necessary work

Use a directive to document an expensive operation that must stay. Choose the narrowest
scope that covers the necessary work. These examples show the two supported placements.

```go
// Audit writes the export file.
//
//gobigo:skip-check the export format is fixed by an external contract
func Audit(rows []Row) int {
    return len(rows)
}

// Save stores the rows in a stable order.
func Save(rows []Row) int {
    //gobigo:skip-check stable ordering is required by the export format
    sortRows(rows)
    return 1
}
```

Write `//gobigo:skip-check` exactly as shown, followed by a space and a nonblank reason.
The report includes the reason so a reviewer can assess it.

- In a function or method's doc comment, the directive excludes that declaration.
- On its own line immediately above a direct statement in the function or method body,
  it excludes just that statement. Marking a loop excludes its body too.

A directive cannot exclude a file, an arbitrary span of lines, a nested statement,
a closure body or a bare block. You also cannot combine a declaration exemption and
a statement exemption in the same declaration. Invalid or overlapping directives
fail the run and leave the affected file unevaluated. The diagnostic gives the path
and physical line.

**An exclusion is not a bound.** It removes the unit from budget evaluation and changes nothing the analysis reports
about its cost. A wholly excluded declaration is listed with its verified identity, its location, and the reason, and
is counted apart from the evaluated declarations — never marked passed or failed:

```text
  dup.go: func (tally) Add, line 15: Θ(1)
  dup.go: func (*counter) Add, line 8: excluded by directive, line 7: the counter is
  write-only in this release
budget: constant time O(1) per invocation, selected with --max-time=constant
evaluated 1 declaration: 1 within, 0 over, 0 inconclusive (1 established, 0 conditional, 0 unknown)
0 files could not be evaluated, 0 with a type-checking gap
1 declaration excluded by directive, 0 declarations partially checked: 0 statements excluded, 0 statements assessed
outcome: pass
```

A partially excluded declaration keeps the inclusive bound the analysis established for it as context, and its
remaining direct statements are assessed individually by their own results. The report says the coverage is partial,
names each excluded statement with its reason, and reports every assessed statement with the bound and the cause that
bound carries. No whole-declaration certificate is produced, the cost of the exempt code is never inferred by
subtraction, and an unknown or unsupported result among the remaining statements keeps the run unresolved:

```text
  mix.go: func Audit, line 4: partial coverage, 1 statement excluded by directive, 2
  statements assessed, declaration bound unknown
      excluded line 6 by directive: the first call is required by an external contract
      line 7: unknown, call to other is not a supported operation; the cost of a call
      belongs to its callee, which this analysis does not read
      line 8: Θ(1)
```

When every statement the check assessed is within the budget, the run passes and says so: `outcome: pass (partial
coverage)`. That labels what was certified — the statements assessed, not the declaration they sit in. A selection
every part of which is excluded by directive has nothing to evaluate, so it is inconclusive and exits 3.

An assessed statement proven over the budget is labeled on its own line, and the statements are tallied apart from the
declarations. This is the real output of the same command over the canonical sum with only its initializer excluded, so
the proved loop stays assessed: the statement names its physical line, its bound, the size that bound grows in and the
scope it is measured over, and the budget it exceeds, and `0 over` among the declarations cannot be read as though
nothing in the run exceeded the budget:

```text
  sum.go: func Sum, line 4: partial coverage, 1 statement excluded by directive, 2
  statements assessed, declaration bound Θ(1 + n)
      n = len(values), measured over one invocation of the declaration
      excluded line 6 by directive: the initializer is a fixed store
      line 7: Θ(1 + n), n = len(values), measured over one execution of the statement,
      exceeds the O(1) per invocation budget selected with --max-time=constant
      line 10: Θ(1)
budget: constant time O(1) per invocation, selected with --max-time=constant
evaluated 0 declarations: 0 within, 0 over, 0 inconclusive (0 established, 0 conditional, 0 unknown)
0 files could not be evaluated, 0 with a type-checking gap
0 declarations excluded by directive, 1 declaration partially checked: 1 statement excluded, 2 statements assessed
assessed 2 statements: 1 within, 1 over, 0 inconclusive, 0 missing
outcome: needs improvement
```

The two tallies are statements and declarations, not two views of one count: a partially checked declaration reaches no
whole-declaration verdict, so it is counted in neither the first line's verdicts nor the second's.

A comment that is directive-shaped but is not a valid directive — no reason, a space after `//`, sharing its line with
code, detached from its target, ambiguous above two statements on one line or above a statement that shares a line with
another direct statement, overlapping the other exclusion of its declaration, nested, or stated twice for the same
target — fails the run with the physical path and line it was attempted at, and the file it is in is left unevaluated:

```text
gobigo: check: bad.go: line 5: the directive states no reason: write //gobigo:skip-check <reason>
gobigo: check: bad.go: line 7: the directive must begin immediately after // with no space: write //gobigo:skip-check <reason>
run failed: a target or a file could not be evaluated, so no outcome is stated
```

Recognition reads the comments the parser retained and the snapshot's own bytes, never a pattern scan of source lines,
so a lookalike inside a string, a raw string, a rune literal, ordinary prose, or a block comment is not a directive and
produces no diagnostic. Generated annotation text is never read as an instruction: none of the six version-1
annotation forms states this token.

The snapshot's bytes are also the authority on how a directive is spelled. Only a carriage return that terminates the
line is a terminator; one inside the token makes the comment an ordinary comment, so no exemption is synthesized by
parser normalization.

The directive survives the annotation lifecycle. Ownership never classifies it, so `strip` never removes it, and the
placement planner refuses to insert a generated line between a directive and the statement it excludes, reporting the
refusal rather than breaking the binding. `gofmt` re-indents a directive with the statement it excludes and never moves
the two apart, so the association survives formatting as well.

## Advisory scope

Without a budget, `check` lists declarations and evidence. It cannot certify compliance.
GoBigO uses this mode for its [advisory self-check](development.md#the-advisory-self-check-trial).
Neither `make qa` nor the CI build requires a passing budget verdict.

## Developer workflow

Evaluate your own source against the budget:

```bash
gobigo check --max-time=constant ./...
```

Where the work is expensive but necessary, mark it where it sits with `//gobigo:skip-check <reason>`; see
[Excluding expensive but necessary work](#excluding-expensive-but-necessary-work) for the two placements and what each
excludes.

[Documentation index](README.md)
