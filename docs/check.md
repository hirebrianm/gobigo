# Complexity budget checks

From the repository root, run `gobigo check --max-time=constant examples/scalar.go`.
The scalar example passes. Try `examples/traversal.go` for a violation.
Omit the flag to inventory declarations without judging their cost.

[Exempt necessary work](#excluding-expensive-but-necessary-work) ·
[Save JSON](#json-reports) · [Compare revisions](#compare-two-revisions)

## Budgets and outcomes

Read the first row that applies. Order matters when files disagree.

| Exit | Result | What happened |
| --- | --- | --- |
| 1 | Failure | Invalid arguments, a malformed exemption, a target, load, parse or analysis failure, or an output error prevented a successful run. |
| 2 | Needs improvement | At least one assessed unit provably exceeds the selected budget. Other findings may be inconclusive. |
| 3 | Inconclusive | No budget was selected, nothing was assessed, a type-checking gap remains or some work has no comparable bound. |
| 0 | Pass | All assessed work is within the selected budget. A partial pass covers only the statements assessed. |

An operational failure outranks every budget verdict. Text mode still shows findings from other files after one file
fails, with no overall outcome. JSON requires a completed evaluation. Unknown or conditional work alone cannot pass
a check or establish a violation.

## JSON reports

Use `--json` to capture one UTF-8 JSON object. From a repository root, try this.

```bash
gobigo check --json --max-time=constant examples/traversal.go > check.json
```

This example exits `2` because the traversal exceeds a constant budget. Read the report on exits `0`, `2` and `3`.
Keep stderr for diagnostics and discard stdout on exit `1`, including after a write error. Help always prints text.

For each file with a type gap, stderr gives the error count and, when available, the first diagnostic with its
physical line and column. If the file declares imports, a warning explains that GoBigO did not load them.
The warning alone cannot establish the cause of the gap. Check the package with the Go toolchain before
concluding that it fails to build.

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

An assessed statement has `line`, `time`, `reason` and `verdict`, which can also be `missing` when analysis produced
no record. Check `partial` before treating a pass as whole-declaration coverage and `skipped` for omitted work.

The `time` object describes one invocation or statement execution and carries `kind` (`theta` or `unknown` for check
results), `expression`, `certainty`, `growth`, `dimensions`, `assumptions` and `evidence`. Growth is `constant`,
`logarithmic`, `linear`, `sequential`, `nested`, `triangular` or `unknown`. Each dimension lists its `name`, `symbol`
and `definition` in expression order. A `sequential` sum uses two slice lengths in traversal order
or two string lengths in parameter order. String lengths use bytes (`n = len(text) in bytes`).
A byte-length sum is conditional and stays inconclusive against every budget.
Older strict readers may reject reports containing these bounds.

Read `verdict` directly. For example, both searches below are inconclusive under a constant budget.

- [Half-open binary search](analysis/search.md#half-open-binary-search) has a logarithmic bound
  conditional on the built-in `len`.
- [Range membership](analysis/search.md#testing-membership) has established best and worst cases.
  JSON reports `unknown` for the single time bound. Use `explain` to see both cases.

Paths under the working directory are relative and others are absolute, however the working directory itself was
spelled. JSON preserves filename characters, including newlines, and paths must be valid UTF-8. Treat filenames and
reasons as data and escape them before terminal display. Explanatory wording can change, so keep repeated names such
as `func init` separate.

## Compare two revisions

Run `gobigo compare before.json after.json` to find declarations that newly exceed a constant budget. Use the same
binary, working directory, targets and package mode for both revisions. Run the installed binary directly so the
shell receives its exit status.

1. On the first revision, save a [JSON report](#json-reports).

   ```bash
   gobigo check --json --max-time=constant ./... > before.json
   ```

2. After changing the code, run the same check and compare.

   ```bash
   gobigo check --json --max-time=constant ./... > after.json
   gobigo compare before.json after.json
   ```

A check that exits `2` or `3` still produces a usable report. Stop on exit `1`. For package analysis add `--package`
to **both** checks. The comparison reads only the two saved reports and checks their structure, verdicts and counts.
Use trusted reports because it cannot verify which code produced them.

For GoBigO's own source, [`make complexity-report`](development.md#save-a-complexity-report)
builds the current revision and produces a package-mode report.

### Read a comparison

GoBigO matches declarations by the exact pair of file path and name, including the receiver type. Moving a function
down a few lines preserves the match. Moving it to another file or renaming it appears as a removal and an addition.
Duplicate keys such as two `func init` entries in one file are ambiguous.

A new violation means a unique declaration now has a proven over-budget verdict and did not have one before. That
includes new declarations and those previously unassessed, and an analysis improvement may reveal an existing cost.
Only a move from over budget to within budget counts as resolved.

A comparison exit describes how the two reports differ. Each report still carries its own budget verdict from the
check that produced it.

| Exit | Meaning |
| --- | --- |
| `1` | A report is unreadable, malformed or incompatible, or writing the comparison failed. Both inputs need the same mode and an explicit constant budget. |
| `2` | At least one new violation was proved. Other declarations may have incomplete coverage. |
| `3` | No new violation was proved, but a type gap, ambiguity, removal, coverage gap or lack of matches prevents a conclusion. |
| `0` | No new violations. Previously over-budget declarations may still be over budget. |

The `incomplete` count includes each removed declaration once. It also includes
declarations with skipped, partial or inconclusive results in either report.
For example, `0 removed` and `1 incomplete` can mean that the same function
had a conditional bound in both reports. Type-checking gaps appear separately.
A plain comparison shows the change that costs a proof on its own change line and counts
the declaration once as `incomplete`, but it does not say that a baseline proof was lost.
Only [protect the proofs a baseline already holds](#protect-the-proofs-a-baseline-already-holds)
names the loss, tallies retention and gates on it.

The report shows changes to
whole-declaration verdicts and growth classes. It does not rank growth formulas, match individual statements, or
count a changed line number as a regression. Counts can overlap, so a newly added function that exceeds the budget
counts as both added and newly over budget.

`--protect-proven` requires a conclusive verdict for every baseline proof and still checks for new violations
everywhere. See [protect the proofs a baseline already holds](#protect-the-proofs-a-baseline-already-holds).

### Adopt the comparison in CI

This POSIX shell snippet runs from the repository root in a clean CI workspace and sets `set -e` itself. Assume a
trusted baseline report exists at a separate path, produced for the baseline revision by the same installed binary,
from the same working directory, with the same targets and flags. Plain `mkdir` creates the dedicated
`complexity-report` directory and fails when it already exists, so a run never reuses a stale directory. The
snippet deletes nothing and keeps every artifact for review.

```bash
set -e

baseline=before.json           # trusted report for the baseline revision
run=complexity-report          # dedicated run directory, created fresh below
after=$run/after.json
diag=$run/after.stderr

mkdir "$run" || exit 1

status=0
gobigo check --package --json --max-time=constant ./... >"$after" 2>"$diag" || status=$?
case $status in
    0 | 2 | 3) ;;              # every documented report-producing exit
    *) printf 'check exited %s; diagnostics in %s\n' "$status" "$diag" >&2; exit "$status" ;;
esac

# A failed redirection can leave no report behind even when the status looks usable.
[ -s "$after" ] || { printf 'no report written to %s\n' "$after" >&2; exit 1; }

# Runs directly, so this job's status is compare's own status, 3 included.
gobigo compare "$baseline" "$after"
```

Read the exit as a statement about the two reports. `2` proves a new violation for a declaration that was not over
budget before, and it wins even while other declarations are still incomplete. A declaration whose bound stayed
unclear in both reports only adds to the incomplete count, so with no new violation proved the comparison exits `3`
and needs a reviewer. `1` is an operational failure, such as an unreadable or incompatible report, and says nothing
about budgets. `0` proves no new violation, and declarations that were already over budget can remain over budget.
A nonzero exit normally fails the CI job. Configure CI-specific advisory handling separately if you want the job to
continue anyway.

Roll the step out under monitoring. Keep the usual build and test jobs and record the comparison result for every
run. Treat `3` as visible manual review. Unresolved imports can leave type gaps even in a package that builds, so
an early `3` is expected. The comparison weighs only the two reports it reads.

### Protect the proofs a baseline already holds

A package with four proved declarations and forty-two the analysis cannot place exits `3` even against a report of
itself. `--protect-proven` requires a conclusive verdict for every baseline proof and still checks for new violations
everywhere, so a repository can adopt the comparison without first proving every declaration:

```bash
gobigo compare --protect-proven before.json after.json
```

The flag takes no value, cannot be repeated and goes before `--`, after which every remaining argument is a report
name. It reads the same two reports under the same matching. It protects every declaration the **older** report
proved, each unique `within` or `over` verdict keyed by the exact file and receiver-qualified name. A proof is
retained while the newer report still carries a unique `within` or `over` for that key. A move from over budget to
within budget is retained. The protected report keeps the ordinary changes, counts and cautions and marks each
lost proof.

| Exit | Meaning with `--protect-proven` |
| --- | --- |
| `2` | A new violation was proved anywhere, including on an added declaration or one that was inconclusive before. This outranks every other result, over-budget assessed statements included. |
| `3` | No proof is retained, a proof was lost, the pair carries ambiguity or a type gap on either side, or an assessed statement is over budget in either report. |
| `0` | Every baseline proof is retained, nothing new was proved over budget, and no assessed statement is over budget in either report. |

The counts state retention of a conclusive verdict, not unchanged cost or continued compliance. An `over` proof that
stays `over` is retained, and its violation remains. A proof is lost when its key is removed, renamed, made
ambiguous, excluded whole, reduced to partial coverage or left inconclusive. A conditional bound is never a proof,
and a duplicated name never is on either side. Every declaration that costs a proof ends its change line with the
stable marker `[lost baseline proof]`, so a long log is searchable for the losses without a second list.
The marker remains visible when a new violation takes priority. Plain comparisons omit the marker.

Incomplete declarations stay visible as `incomplete`. They may stay, appear or disappear, and they are never
reported as within budget. One that is not a baseline proof never blocks a retained-proof pass by itself. Assessed
statements are tallied per report and never matched across the two, so one is never counted new, resolved or cleared.
**Exit `0` here means the baseline's proofs survived and no assessed statement is over budget.** It is not a claim
that the package is within budget, and the report says so beside the counts.

A protected report also names every file the two saved reports mark with a type gap. Each occurrence is one line
stating its side (`before` or `after`), whether the file was a target or `context` only, and its path. The before
side comes first, each side is sorted by raw path, and a path gapped on both sides is stated twice. Unselected
package siblings appear because their gaps hold the comparison too, and the section is absent when neither report
carries one. The listing repeats the paths only. For each gap, the [stderr of the check](#json-reports) that
produced the report states a first diagnostic only when the analysis reported one, with its physical position when
it knows one, and the unloaded-import warning only for a file that declares imports.

To adopt the gate in CI, keep the [safe recipe](#adopt-the-comparison-in-ci) and its safeguards, put a fixed,
reviewed list of package targets in place of `./...`, and replace its final compare line with:

```bash
gobigo compare --protect-proven "$baseline" "$after"
```

Run the recipe once, on the candidate. Produce the trusted `before.json` from the baseline revision with the same
check, the same list of relative target paths and the same installed binary, flags, package mode, build context and
working directory. Files and build tags change between revisions, so a fixed list does not promise the same active
files on both sides. Keep the list fixed, and review a failure deliberately instead of removing a target silently.

Keep a separate advisory run over `./...` that records its result without gating the job, so the rest of the tree
stays visible. The comparison cannot verify which code produced a report, so an untrusted baseline can hide a lost
proof. With no baseline proof the comparison exits `3` unless a new whole-declaration violation takes priority and
gives `2`.

**Pilot example.** A repository pins the gate to the fixed list `internal/scan` and `internal/store` for the
baseline report and the candidate run. The baseline proves `ScanAll` and `Put` and leaves the validation scan
`Valid` unknown. Three later candidate runs show the three exits:

- `Valid` stays unknown and both proofs are retained: exit `0`. An incomplete declaration that is not a proof does
  not block a retained-proof pass.
- An edit makes `Put` partial: exit `3`, and `Put`'s change line ends with `[lost baseline proof]`. The newer report
  no longer carries a conclusive verdict for a declaration the baseline proved.
- A change brings `Valid` into the exact shape of a
  [full validation scan](analysis/values.md#checking-every-rune-of-a-string), so the analysis proves Θ(1 + n) over
  the string's byte length, which exceeds the constant budget: exit `2`. `Valid` now carries a proven over-budget
  verdict it did not have before.

### Review the loops a report cannot see

A `gobigo.check/v1` report records verdicts without the function bodies. Suppose a function calls a callback of
unknown cost. Adding a slice sum can leave its verdict inconclusive. If another proof survives and nothing else
blocks the comparison, `--protect-proven` can still exit `0`. Moving that same sum into a new helper can expose a
linear scan and produce exit `2`. Both versions scan the slice once when the callback returns.

To review loop edits even on exit `0`, run this optional command at the repository root with `base` and `candidate`
set to trusted commit IDs.

```bash
git --no-pager diff --no-ext-diff --no-textconv --no-renames --diff-filter=M \
    --name-only -G '^[[:space:]]*for([[:space:]]|[{])' \
    "$base" "$candidate" -- '*.go' ':(exclude)*_test.go'
```

This lists modified Go files with added or removed lines that look like loop headers. It excludes tests and new
files. It can match text in comments and miss unusual formatting or changes inside an existing loop. Review the
diff and run `gobigo explain --package` on the relevant candidate files. A matching line alone proves no cost.

## How the check decides

Place `--max-time=constant` before or after your targets. This is the only budget.
The limit is `O(1)` per function or method invocation. A
[statement exemption](#excluding-expensive-but-necessary-work) changes which units count.
There is no implicit budget, project policy file or saved baseline.

- **Within budget.** The bound must be an established `Θ(1)` with evidence and no assumptions.
- **Over budget.** Examples include a full traversal taking `Θ(1 + n)`, a halving loop or direct halving recursion
  taking `Θ(1 + log₂ N)`, and nested ranges taking `Θ(1 + n·(m + 1))`.
  [Two sequential traversals](analysis/loops.md#two-sequential-traversals) take `Θ(1 + n + m)`.
  Both size variables matter even if one slice is empty. A
  [rune count](analysis/values.md#counting-runes-in-a-string) uses the byte length of its input.
  A supported
  [integer loop](analysis/loops.md#loops-over-an-integer-parameter) takes `Θ(1 + N)` for `N = max(0, n)`, which exceeds
  the constant budget even though the loop skips its body for nonpositive inputs.
  [Recursion decreasing by one](analysis/recursion.md#decreasing-by-one) has the same linear bound.
- **Inconclusive.** An opaque call, an unproved cost, a conditional indexed traversal or incomplete evidence leaves
  the unit unclassified against the budget. A
  [binary search](analysis/search.md#iterative-binary-search) with separate best and worst cases also lacks a single time
  bound for the budget. An exclusion can document why expensive work is necessary and supplies no evidence of a
  cheaper cost.

Verdicts use growth, certainty, evidence and consistent size definitions. Wording
does not affect them. Text reports identify the file, physical line, declaration,
receiver if present, relevant sizes, assumptions and gaps. Diagnostics go to stderr.

By default, each file is checked independently. Unresolved imports or missing
siblings can limit the [available evidence](analysis.md), even in a package that builds.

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

Here `+` concatenates strings, so reading `ops.go` alone makes the same expression look like fixed-width addition.
Run the check with both files selected.

```bash
gobigo check --max-time=constant names.go ops.go
```

GoBigO names the conflicting type and file, marks `Join` unknown and exits 3.
It checks selected files in the same directory and package, following local aliases,
variables, constants and same-file functions. A conflict can invalidate a violation
as well as a pass. Whole-declaration exclusions still apply. The remaining statements
of an affected partial declaration stay inconclusive. Unrelated findings still count,
including proven violations.

**Selection matters.** Without `--package`, selecting only `ops.go` can still give a
constant-time pass. To resolve the alias while evaluating just `Join`, run

```bash
gobigo check --package --max-time=constant ops.go
```

The checker now sees `names.go`. The string concatenation has no established constant bound, so the check exits 3.
Change the alias to `type int = int64` and the same command recognizes fixed-width addition and exits 0.

The same guard covers the two predeclared Boolean constants. A package-level `var true, false string` hides them
for the whole package, so `func Equal() bool { return true == false }` compares two strings, and equal-length
strings can still cost a linear comparison. With both files selected the check names each hidden constant and its
file, marks `Equal` unknown and exits 3. Selecting only the file that spells the comparison keeps its isolated
proof, and `--package` resolves the shadow the same way it does for a type.

It covers the rest of the universe too. What changes is the value a proof reads, not the cost of initializing a
global. A package-level `var int = func(n int64) string { return "z" }` hides the predeclared type `int` for the
whole package, so the `int(1)` of `ops.go`'s `var x, y = int(1), int(2)` calls that function, and the mutable globals
`x` and `y`, reachable through `var A, B = &x, &y`, hold `string` rather than `int`. `func Eq() bool { return x == y }`
then compares two strings, which can cost a linear scan. A `var len = func(s string) string { return s }` hides the
function `len` the same way, `const iota = "abc"` hides the counter a `const k = iota` reads, and `var nil *any`
hides the universe's zero value, so a generic call such as `pick(nil, 1)` infers a different type in the package than
in the selected file. Any package-level declaration form hides a name: a variable, constant, type definition or plain
function, never a method, field or local. Each clause names the kind the declaration hides — a predeclared type, a
predeclared Boolean constant, a predeclared constant, a predeclared zero value or a predeclared function — and the
same selection, package and exemption rules apply.

How a proof reaches a declaration matters as much as what it reads. A method called through an instantiated generic
type, a bound method value such as `var get = holder.Get` or a method expression such as `var get = Box[bool].Get`
resolves to an instantiated method object rather than the declaration in the source, so `ops.go`'s
`func (Box[T]) Get() (z int) {return}` with `var x, y = Box[bool]{}.Get(), Box[bool]{}.Get()` and
`func Eq() bool {return x == y}` is withheld once `names.go` hides `int`, exactly as a direct call is. The trace
follows each of those forms back to the declaration it came from by object identity, never by the method's spelling,
so a value that comes from an unrelated declaration keeps its own bound.

[Package analysis](cli.md#package-analysis) checks active sources in the directory together. Only selected active
declarations count toward the budget and exemptions apply to those declarations. A type error in a context file
still prevents a pass, and with no budget the same flag gives an inventory from the shared type information.

## An actual budget report

Run `gobigo check --max-time=constant width.go` on the
[Width example](analysis-report.md). The bound depends on an assumption
about `len`, so the verdict stays inconclusive and the command exits with `3`.

```text
Note: check evaluates the named functions and methods against the budget you select and
      reports the time bound per invocation of each. Files are checked in isolation, so
      a declaration whose bound the analysis could not establish stays inconclusive.
  width.go: func Width, line 5: Θ(1) (conditional)
      conditional bound, not established: it rests on the predeclared name is not
      shadowed by a declaration in another file of the same package, which this analysis
      cannot read
budget: constant time O(1) per invocation, selected with --max-time=constant
evaluated 1 declaration: 0 within, 0 over, 1 inconclusive (0 established, 1 conditional, 0 unknown)
0 files could not be evaluated, 0 with a type-checking gap
outcome: inconclusive
```

The sum visits every element and exceeds the budget.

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

An established constant-time function passes.

```text
  answer.go: func Answer, line 4: Θ(1)
budget: constant time O(1) per invocation, selected with --max-time=constant
evaluated 1 declaration: 1 within, 0 over, 0 inconclusive (1 established, 0 conditional, 0 unknown)
0 files could not be evaluated, 0 with a type-checking gap
outcome: pass
```

Without a budget, `gobigo check width.go` reports the same bound and explains exit 3.

```text
  width.go: func Width, line 5: Θ(1) (conditional)
budget: none selected
no budget selected; this release evaluates a constant time budget only. Use
--max-time=constant to evaluate against it.
evaluated 1 declaration: 0 within, 0 over, 1 inconclusive (0 established, 1 conditional, 0 unknown)
0 files could not be evaluated, 0 with a type-checking gap
outcome: inconclusive
```

A type-checking gap prevents a pass even when an independent function has a known cost.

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

A separate stderr diagnostic explains the effect of the gap.

```text
gobigo: check: illtyped.go: GoBigO's limited check reported 1 type error, so the run cannot pass
```

One gap the checker can produce is corrected rather than reported. Neither mode
loads imports, so an import name binds to a placeholder whose scope is empty. A
`map[string]string` literal keyed by one of its exported members, such as
`time.RFC3339`, cannot resolve the key, so the checker skips the corresponding
value and reports the string variable held there unused even though the source
uses it. This analysis recognizes that one shape — a checked
`map[string]string` literal, a direct exported selector on a package name bound
in the file, and a bare identifier value that resolves to a `string` variable —
and drops only the checker's soft `declared and not used` report for that
declaration. A key the rule does not recognize, such as a call like
`http.CanonicalHeaderKey(s)`, keeps its diagnostic. The import remains an
unloaded limitation and the function remains unknown; every other diagnostic,
including a second genuinely unused variable, is kept.

One import fact is reported without loading anything. A file that declares the same
local import name twice redeclares that identifier, so every repetition after the
first records a type error at that occurrence and the file gains a type-checking
gap, even when both occurrences name the same path. This rule ignores blank, dot
and implicit names, and independent bounds still count.

## Excluding expensive but necessary work

Choose the narrowest scope that covers the necessary work.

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

Write `//gobigo:skip-check` exactly as shown, followed by a space and a nonblank reason. The report carries the
reason so a reviewer can assess it.

- In a function or method's doc comment the directive excludes that declaration.
- On its own line immediately above a direct statement in the function or method body it excludes just that
  statement. Marking a loop excludes its body too.

Files, arbitrary line ranges, nested statements, closure bodies and bare blocks
cannot be exempted. Within a declaration, choose either whole or statement scope.

**Whole declaration.** Exclusions change coverage and leave the analyzed cost intact.
The report lists the excluded unit, location and reason separately.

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

**Direct statement.** GoBigO evaluates the remaining direct statements individually.
The inclusive declaration bound is context only. GoBigO never subtracts the cost of
excluded work. An unknown remaining statement can prevent a pass.

```text
  mix.go: func Audit, line 4: partial coverage, 1 statement excluded by directive, 2
  statements assessed, declaration bound unknown
      excluded line 6 by directive: the first call is required by an external contract
      line 7: unknown, call to other is not a supported operation; the cost of a call
      belongs to its callee, which this analysis does not read
      line 8: Θ(1)
```

A partial pass covers only the assessed statements. Excluding everything leaves
nothing to assess and produces exit 3.

Here the initializer is excluded but the loop still exceeds the budget. Read the
statement tally even when the declaration tally says `0 over`.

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

### Invalid directives

A malformed directive fails the run and leaves its file unevaluated. The diagnostic
gives the physical path and line. Check for these mistakes.

- A missing reason, a space after `//` or code on the directive line.
- A detached directive or an unsupported target, including a nested statement.
- A statement sharing its line with another direct statement.
- Duplicate or overlapping exclusions.

```text
gobigo: check: bad.go: line 5: the directive states no reason: write //gobigo:skip-check <reason>
gobigo: check: bad.go: line 7: the directive must begin immediately after // with no space: write //gobigo:skip-check <reason>
run failed: a target or a file could not be evaluated, so no outcome is stated
```

GoBigO checks parser-recognized line comments against the original bytes.
Lookalikes in strings, rune literals, prose, block comments and generated annotations
have no effect. A carriage return inside the token prevents recognition.

`strip` preserves directives. The planner skips a placement that would separate a
directive from its statement. The association also survives `gofmt`.

## Advisory scope

Without a budget, `check` lists declarations and evidence. It cannot certify compliance.
GoBigO uses this mode for its [advisory self-check](development.md#the-advisory-self-check-trial).
Neither `make qa` nor the CI build requires a passing budget verdict.

## Developer workflow

Evaluate your own source against the budget.

```bash
gobigo check --max-time=constant ./...
```

Review inconclusive findings before enforcing a budget. Use
[exemptions](#excluding-expensive-but-necessary-work) to explain necessary costs.

[Documentation index](README.md)
