# Complexity budget checks

Milestone M1.6 part 1 adds `gobigo check [--max-time=constant] TARGET...`. It reuses the read-only commands' target
selection, source loading, syntax discovery, and single-file analysis, and evaluates the named declarations against one
explicitly selected budget. The comparison lives in `internal/complexityqa`, which classifies nothing and reads nothing:
it is a pure function of the budget and the declarations it is given, so the decision is separate from the rendering
around it. `check` writes nothing, builds nothing, executes nothing, resolves no dependency, and reads no file outside
the selected set.

## Budgets and outcomes

`gobigo check` evaluates complexity read-only, for a single file, a package, or a whole project recursively,
and reports a deterministic result suitable for CI:

| Outcome | Exit status | Meaning |
| --- | --- | --- |
| Pass | 0 | A budget was selected, and every evaluated named declaration is within it. A pass over a partially checked declaration is reported as `pass (partial coverage)`. |
| Needs improvement | 2 | At least one declaration is proven to exceed the budget. |
| Inconclusive | 3 | Nothing was evaluated — including a selection every part of which is excluded by directive — some bound could not be compared with the budget, or some file could not be fully evaluated. |

Invalid invocations, invalid targets, an attempted exclusion that is not a valid directive, unreadable files,
incomplete syntax, analysis failures, and output write failures exit 1 and outrank every outcome. A run with an
operational failure states no outcome at all, so nothing contradicts the failure, and the findings the files that did
load produced are still reported.

A declaration is judged on the bound for the whole declaration. A proved linear or nested slice traversal, a
logarithmic halving loop, or a direct halving recursion exceeds the constant budget; a loop alone, an opaque call, or
missing evidence cannot establish a violation.

Two limits are deliberate. A high complexity class is not by itself poor code: an algorithm may be genuinely
necessary, and `check` reports a budget violation, not a quality judgement. And an unknown bound is never a pass —
inconclusive is its own outcome, because treating "could not determine" as success would let the check certify
nothing. GoBigO will not claim algorithmic optimality without evidence.

Complexity budgets other than the constant time budget, per-project policy configuration, complexity regression
detection across revisions, and enforcement of GoBigO's own source against a selected budget are not implemented.

Expensive but necessary work can be excluded from a check with the `//gobigo:skip-check <reason>` directive,
which a developer writes in the source at the granularity of one declaration or one direct statement. An exclusion is
not a budget: it removes the unit from evaluation, changes nothing the analysis reports about its cost, and never
infers a bound from the exclusion. See
[Excluding expensive but necessary work](#excluding-expensive-but-necessary-work).

## How the check decides

**A budget must be selected, and its value is a token.** `--max-time=constant` is the only accepted value in this
release, and the flag is accepted before or after the targets. The value is the ASCII token `constant`, never a
mathematical expression: `Θ(1)` is the measured tight bound the analysis reports for a constant-time declaration and
`O(1)` is the upper limit that bound is compared against, so neither expression is ever a flag value and passing one
is refused before any work. Without the option, no policy was chosen, so the command states `no budget selected`, names
the option that enables one, evaluates nothing against a policy, and returns inconclusive. A declaration is never
certified without a selected budget. There is no project-level policy file, no source-level budget directive, and no
baseline: the budget is named on the command line and nowhere else.

**Every finding names its declaration.** Each evaluated declaration is reported with its display path, its physical
line, its name with its receiver type where it has one — so two methods that share a name are told apart — and the
bound the analysis established. A declaration within the budget carries no reason, because its bound already says what
happened; one that is not a fit carries the analysis's own specific cause, so `len(s)` names the shadowing assumption
its bound rests on and an unsupported construct names itself. A bound that grows states the size it grows in and the
scope it is measured over beneath it, with no budget selected as well as with one. The run then states the budget it
applied, the per-verdict counts with the split of the inconclusive declarations into established, conditional, and
unknown, how many files could not be evaluated, the tally of the individually assessed statements when a declaration was
partially checked, and its outcome. Unknown and no-budget-selected are different statements, and both are reported on a
bare check. Findings go to standard output and diagnostics to standard error; the single-file model is
stated once per invocation rather than per declaration, and a file's evidence gap is stated once at that file.

**Fail closed, and never read text as a decision.** A declaration passes only when its bound is exactly the closed
typed constant case: the tight relation `Θ`, the expression exactly `"1"`, a certainty that is established, real
evidence, and no assumption. A missing, unknown, conditional, inconsistent, or incomparable bound is inconclusive; a
conditional or unknown bound is never counted as a pass, and a bound that claims to be established while still
carrying the assumption its certainty would have rested on is inconsistent and yields no fact either. A growing bound
passes the same test on its own fields: its dimension must name a real parameter, carry the one approved symbol for
that name, and define that size the way its growth class states it — the length that parameter held for a linear bound,
the value it held clamped from below at one for a logarithmic one — and its expression must state that same symbol, so
a contradictory dimension, a size defined by something other than the parameter it names, or a dimension beside a
constant bound yields no fact. A bound over a pair of nested slice ranges is held to the same test over both of its
sizes, which have to be two different parameters, and a stray inner dimension on any other growth class yields no
fact either. An expression is never parsed for
an input-size symbol, and no reason or diagnostic prose is consulted for a decision.

**A gap is not a pass, and never erases a finding.** A file that cannot be loaded, does not parse completely, or
cannot be analyzed is reported on standard error, fails the run, and keeps the findings the files that did load
produced. A file whose own code the type checker reported a problem in is a gap of a different kind: it was read,
parsed, and analyzed, its independent declarations keep their findings, but no declaration in it is certified and the
run cannot pass over it. That is reported at the file it concerns and keeps the run inconclusive rather than failing
it, because operational failures are the load, parse, analyze, target, and stream errors and those alone exit 1. An
empty selection and a file with no named declarations evaluate nothing and are inconclusive, because a run that
evaluated nothing has certified nothing. Every limitation a file carries is stated in a block that names that file, so
a run over several files never leaves a block without an owner. Unresolved imports stay a stated single-file
limitation, and the type checker establishes types in isolation — with no importer and no sibling declaration of the
file's package loaded — so a problem it reports is a limit of that evidence. Single-file checking alone cannot
determine whether a package is valid: the file may be genuinely invalid, or the problem may be one this isolated
evidence cannot resolve, and the report claims neither. A proven violation outranks a knowledge gap, and a runtime,
usage, or stream failure outranks all outcomes.

A proved `Θ(1 + n)`, `Θ(1 + log₂ N)` or `Θ(1 + n·(m + 1))` declaration exceeds the constant budget.
The comparator groups nested ranges with polynomial growth. The report preserves both lengths and the
full expression. Inconsistent sizes, missing evidence and conditional bounds such as the indexed
product leave the check inconclusive. A run that excludes every declaration is also inconclusive.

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

The proved logarithmic bound reaches the same verdict in the same way: over the halving
declaration the [analysis report](analysis-report.md) shows `explain` reporting on, the
finding names the declaration, the bound `Θ(1 + log₂ N)`, the size N and the definition
that states it, and the run exits 2:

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

Standard output carries the file's limitations block, the diagnostic itself once with the position the checker
reported, and the statement that the checker established types in isolation — it loaded no importer and no sibling
declaration of the package, so it lacks the context to establish every type in one file. What it reports is a limit of
that evidence, and single-file checking alone cannot determine whether the package is valid either way: the file may be
genuinely invalid, or the problem may be one this isolated evidence cannot resolve. Neither is claimed, so nothing in
the report reads the file as ill typed.

## Excluding expensive but necessary work

A high cost is not always a defect. Some work is necessary because an external contract, a stable ordering, or a
callee outside the repository requires it, and a developer who knows that can label it and exclude it from the budget
check. One directive does that, at two granularities, and each declaration carries one directive of its own:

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

The token is exact and case-sensitive, begins immediately after `//` with no space, and is followed by a space and a
nonblank reason. A reason is required because an exclusion with no stated reason cannot be reviewed, and it is the
developer's own text: it is carried into the report and never consulted for a decision.

In the doc group of a function or method the directive excludes the whole declaration. On a line of its own immediately
above one direct statement of a function or method body it excludes that one statement — a marked loop is one statement,
including its body, whatever its header holds. Those are the only two recognized placements. A directive above a nested
statement, inside a closure body, above a bare block, or against a file, a range, or any other target excludes nothing,
and nothing is inherited from an enclosing scope.

**A declaration is excluded one way or the other.** A doc-group directive and a statement directive of the same
declaration state two different exclusions of one declaration, so the pair is an overlap: it fails the run with the
physical path and line of the statement directive, and the file is left unevaluated. The two declarations above are
therefore separate, each with the one directive that applies to it.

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

The snapshot's bytes are also the authority on how a directive is spelled. `go/parser` does not retain every byte it
read — it drops the carriage return of a CRLF-terminated line comment, and any other carriage return a comment holds —
so the parser's text alone would read a token split by a carriage return as valid and grant an exclusion no developer
spelled. Only a carriage return that terminates the line is a terminator; one inside the token makes the comment an
ordinary comment, and no exemption is synthesized by parser normalization.

The directive survives the annotation lifecycle. Ownership never classifies it, so `strip` never removes it, and the
placement planner refuses to insert a generated line between a directive and the statement it excludes, reporting the
refusal rather than breaking the binding. `gofmt` re-indents a directive with the statement it excludes and never moves
the two apart, so the association survives formatting as well.

## Advisory scope

A bare `check` selects no budget, so it evaluates nothing and certifies no declaration: it is an inventory,
and its inconclusive result states that no policy was chosen rather than reporting a violation. `check` is also
independent of the required QA workflow — `make qa` does not run it, and no pipeline gate depends on it.

`make complexity-check` is the opt-in advisory trial that runs a bare inventory over GoBigO's own source; see
[The advisory self-check trial](development.md#the-advisory-self-check-trial). It selects no budget either, so
it cannot report a policy breach whatever the bound.

## Developer workflow

Evaluate your own source against the budget:

```bash
gobigo check --max-time=constant ./...
```

Where the work is expensive but necessary, mark it where it sits with `//gobigo:skip-check <reason>` — in the
doc group of a declaration to exclude the declaration, or on its own line above one direct statement to exclude that
statement. The reason is required and is the developer's own text: it is carried into the report and never consulted
for a decision.

[Documentation index](README.md)
