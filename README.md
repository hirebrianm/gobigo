<!-- markdownlint-disable MD033 MD041 -->
<h1 align="center">
  <img src="docs/assets/gobigo.png" alt="GoBigO — algorithmic complexity analysis for Go" width="480">
</h1>

<p align="center"><strong>Understand complexity. One statement at a time.</strong></p>

<p align="center">
  <a href="https://github.com/hirebrianm/gobigo/actions/workflows/ci.yml">
    <img src="https://github.com/hirebrianm/gobigo/actions/workflows/ci.yml/badge.svg" alt="CI">
  </a>
</p>

<p align="center">
  <a href="#building-and-running-the-cli">Build</a> ·
  <a href="#public-read-only-analysis">Analyze</a> ·
  <a href="#public-complexity-budget-checks">Check</a> ·
  <a href="#public-annotation-and-strip-commands">Annotate</a> ·
  <a href="examples/README.md">Examples</a>
</p>

GoBigO is a Go-native static analysis and educational tool designed to reveal, explain, and annotate the algorithmic
complexity of Go source code. It aims to show not only how an entire function scales, but how individual
declarations, expressions, function calls, branches, and loops contribute to that result.
<!-- markdownlint-enable MD033 MD041 -->

Its goal is to make complexity analysis a practical part of writing, reviewing, and understanding real Go programs.

> **Project status** — The reference examples through M6 are implemented. M2 covers loop
> analysis and M3 covers logical storage. M4 adds capacity reads, selected same-file calls and
> two conditional [math/bits models](#two-modeled-standard-operations). M5 covers
> [halving recursion](#one-halving-recursion), [dependent loops](#example),
> [best and worst search times](docs/annotations.md#73-linear-traversal-with-early-return-and-input-dependent-paths)
> and [amortized time](#amortized-time-for-binary-carries). M6 adds the
> [quadratic time derivation and frequency map alternative](#example) and a runnable
> [example catalog](examples/README.md).
>
> The `gobigo` CLI implements `analyze`, `explain`, `check`, `annotate`, `strip`, `help`, and `version`. Analysis
> covers time and logical storage within a single file. It reports `Θ(1)` for supported constant work and explains any unknowns.
> For the equal-pair scan, `explain` and educational annotations also describe a one-pass
> alternative and its memory cost. GoBigO never rewrites executable code.
>
> - **Single slice range** — `Θ(1 + n)` for `n` body executions, where `n` is the slice length at entry.
> - **Integer halving** — `Θ(1 + log₂ N)` for `⌊log₂ N⌋` assignments and one more comparison, where
>   `N = max(1, n)` at entry.
> - **Nested slice ranges** — `Θ(1 + n·(m + 1))` for `n` inner traversals and `n·m` body executions,
>   where `n` and `m` are the slice lengths at outer entry.
> - **Indexed product** — `Θ(1 + n·(m + 1))` for two independent `[]int` inputs. The bound and counts
>   assume that `len` is the built-in function. Another file in the package could shadow it.
> - **Slice length and capacity** — `Θ(1)` for a read of either descriptor field through the predeclared `len` or
>   `cap`. Another file in the package could shadow the name, so each read stays conditional.
> - **Direct calls** — `Θ(1)` when both the argument and the called function meet the
>   [scalar leaf rule](#one-call-one-leaf).
> - **Short-circuit booleans** — `&&` and `||` cost `Θ(1)` when both operands have a proven
>   constant cost. The result retains the assumptions of both operands.
> - **[Integer switches](#one-flat-integer-switch)** — `Θ(1)` for a single switch that selects a
>   string literal from a fixed set of integer cases.
> - **[Scalar guard returns](#one-scalar-guard-return)** — `Θ(1)` when a single condition and both
>   possible returns have constant cost.
> - **Direct halving recursion** — `Θ(1 + log₂ N)` per invocation for a base case and one recursive
>   call on half the input, where `N` is the input value clamped at one.
> - **Dependent pair of indexed loops** — `Θ(1 + n²) (conditional)` per invocation for the equal-pair
>   comparison, where `n` is the slice length at entry. The bound assumes `len` is the built-in.
> - **First-match scan** — best case `Θ(1)` for a match at the front, worst case `Θ(1 + n)`
>   for a last-position match or an absent target. Both assume built-in `len`.
> - **Binary carries** — `Θ(1)` amortized per inner traversal over one complete sequence of
>   `n > 0` operations. Individual traversals can take longer.
> - **Scalar storage** — `Θ(1)` additional space and `Θ(1)` output space for supported scalar functions, reported by
>   `analyze`, `explain`, and the `annotate` summary block of that declaration alone.
> - **Slice sum storage** — `Θ(1)` working space and `Θ(1)` output space. Counting the input once gives
>   `Θ(1 + n)` total logical space.
> - **Slice clone storage** — `Θ(1)` additional space, `Θ(n)` output space and `Θ(n)` cumulative allocation.
> - **Frequency map storage** — `Θ(1 + d)` additional space for `d` distinct keys and `Θ(1)` output space.
> - **Allocation lifetime** — `Θ(1 + min(1, n)·m)` working space, `Θ(1)` output space and `Θ(n·m)` cumulative
>   allocation for a loop that allocates a fresh buffer at each entry and keeps no reference to it.
> - **Recursion stack** — `Θ(1 + log₂ N)` peak logical stack space for that recursion, counting the
>   `1 + ⌊log₂ N⌋` frames outstanding at the deepest point, which additional space counts once.
>
> The clone, map and lifetime estimates assume that the built-ins resolve as expected and allocations succeed.
> Their time bounds remain unknown. The estimates describe logical reachability. They exclude physical
> memory and garbage collection. Each supported declaration summary includes its storage measures.
>
> The analyzer checks the body separately before assigning a loop bound. A function can inherit that
> bound when its other statements do constant work, preserve the inputs and reach the loop exactly once.
> The indexed product requires the specific initializer, loop pair and return shown below.
>
> In a single slice range, `total += v` costs `Θ(1)` each time and `Θ(n)` across the loop. An empty slice
> means zero additions. For nested ranges, each inner body statement costs `Θ(1)` each time and `Θ(n·m)`
> across one entry into the outer range. That total is zero when either slice is empty, even though an
> empty inner slice still leaves `n` inner loop setups.
>
> For `for _, v := range values { if v > 0 { count++ } }`, the condition runs exactly `n` times.
> The increment runs once per positive value, from zero to `n` times. The loop costs `Θ(1 + n)`.
>
> For `for n > 1 { n /= 2 }` or its `n = n / 2` equivalent, eight gives three assignments and four comparisons.
> At one or below, only the last comparison runs. Annotations give the assignment's `Θ(1)` cost per execution
> and `Θ(log₂ N)` cumulative work. Use `explain` for the comparison's work. A function-wide proof requires
> the halving loop first, followed by at most a return of the parameter or an integer literal.
>
> Also implemented: the local QA workflow and continuous integration, the source annotation specification
> ([docs/annotations.md](docs/annotations.md)), deterministic target selection with read-only source loading,
> syntactic discovery of Go source with physical source positions, annotation ownership discovery with in-memory
> stripping, annotation serialization with conservative placement and in-memory insertion, the in-memory annotation
> refresh lifecycle, the shared atomic write path with conflict detection, the deterministic unified diff both dry-run
> previews print, the per-file orchestration that drives selection through to preview or publication, the first
> conservative constant-time analysis engine, the mapping that turns its classifications into the annotation
> requests the refresh lifecycle places, at all five specification detail levels: `summary`, `blocks`, `statements`,
> `expressions`, and `educational`, the read-only complexity budget evaluator `check` uses, and the developer
> exclusions that keep expensive but necessary work out of a budget evaluation. They live in the internal packages
> `internal/targets`, `internal/source`, `internal/syntax`, `internal/annotate`, `internal/writeback`,
> `internal/preview`, `internal/workflow`, `internal/analysis`, `internal/annotationplan`, `internal/complexityqa`,
> `internal/exemption`, and `internal/report`.
>
> Also delivered as an opt-in trial: `make complexity-check`, an advisory self-check that builds this revision's CLI
> into a private temporary directory and runs a bare declaration inventory over GoBigO's own source. It is not part
> of `make qa`, and both CI pipelines run it in a job of its own that is allowed to fail. See
> [The advisory self-check trial](#the-advisory-self-check-trial).
>
> Not implemented: complexity budgets other than the constant time budget, per-project policy configuration,
> complexity regression detection across revisions, and enforcement of GoBigO's own source against a selected budget.
> The advisory self-check inventories declarations only — it selects no budget and enforces no policy, so a bare run
> demonstrates no violation whatever the bound. With a budget selected, a declaration whose bound is proved to grow
> with an input size is a proven exceedance and `check` reports needs improvement. No claim of algorithmic optimality
> is made anywhere.
>
> Preview a write command with `--dry-run` before changing source. `analyze`, `explain`, and `check` are read-only;
> `annotate` and `strip` write only selected, eligible, non-symlink regular files. The analysis examples under
> [Public read-only analysis](#public-read-only-analysis), the budget output described under
> [Public complexity budget checks](#public-complexity-budget-checks), and the annotation output described under
> [Public annotation and strip commands](#public-annotation-and-strip-commands) are actual output the implemented code
> produces; examples inside the other milestone sections use caller-supplied values or the fuller planned complexity
> model. See [Building and running the CLI](#building-and-running-the-cli) for the exact command behavior.

## Motivation

Knowing that an algorithm is O(n²) is useful. Understanding exactly which operations produce that bound, why they do
so, and whether a different approach would improve it is considerably more useful.

GoBigO is intended to help developers:

- Understand time and space complexity directly in their own source code.
- See how individual operations compose into block, function, and package-level analysis.
- Distinguish local operation costs from costs accumulated across repeated execution.
- Recognize auxiliary memory, output storage, allocation growth, and time-space trade-offs.
- Evaluate potential optimizations without automatically rewriting working code.
- Learn to reason about algorithms through transparent, evidence-based explanations.

## Example

This function counts unordered pairs of equal integers. Running
`gobigo annotate --detail=summary pairs.go` adds the [summary block](docs/annotations.md)
above the original doc comment.

```go
package demo

// gobigo:begin
// gobigo| Function: CountEqualPairs
// gobigo| Input size: n = len(values)
// gobigo| Time: Θ(1 + n²) (conditional)
// gobigo| Assumptions: the predeclared len is not shadowed by a declaration in another file of the
// gobigo+ same package, which this analysis cannot read
// gobigo:end:sep

// CountEqualPairs counts unordered equal pairs.
func CountEqualPairs(values []int) int {
    n := len(values)
    count := 0
    for i := 0; i < n; i++ {
        for j := i + 1; j < n; j++ {
            if values[i] == values[j] {
                count++
            }
        }
    }
    return count
}
```

For each index `i`, the inner loop compares one value with every value to its right.
The final outer iteration makes no comparison. Run `gobigo explain pairs.go` to see the
counts on the outer loop. They assume that `len` is the built-in function. Another
file in the package could shadow it.

| Operation | Per outer iteration `i` | Over the entire traversal |
| --- | --- | --- |
| Inner loop guard | `n - i` | `n·(n + 1)/2` |
| Pair comparison | `n - i - 1` | `n·(n - 1)/2` |
| Increment on equality | `0` to `n - i - 1` | `0` to `n·(n - 1)/2` |

For four elements there are six comparisons and ten inner guard evaluations. Four distinct values
produce zero increments. Four equal values produce six. The outer guard runs five times either way.
These are mathematical counts. They make no guarantee that the result fits in an `int`.

**From comparisons to time.** The two equations in `explain` show how to add up the
comparisons and account for the rest of the work.

```text
Σ(0 ≤ i < n) (n - i - 1) = n·(n - 1)/2
Θ(1 + n + n·(n - 1)/2) = Θ(1 + n²)
```

The first sum counts every pair once. Each pair costs constant time, whether or not
the values match. The `n` term covers the outer iterations, including the final failed
guard of each inner traversal. The `1` covers setup even for an empty slice.
`annotate --detail=educational` puts both equations in one `Bound` field on the outer loop.

Use `--detail=blocks` to see the counts next to both loops and the comparison.
With `--detail=statements`, the increment also gets its own block, including
`Executions: 0 to n·(n - 1)/2 (total)`. Each increment takes constant time.
Only the number of increments depends on the values. The inner loop and the `if` have
no separate time bounds.

`check --max-time=constant` stays inconclusive because it cannot verify the assumption about `len`.

**When would a frequency map help?** If you only need the count and can afford additional
memory, `explain` and `annotate --detail=educational` suggest counting earlier occurrences.
For example, the three copies of `7` in `[7, 2, 7, 7]` contribute zero, one and two pairs.
Reading the frequency before incrementing it counts each matching pair once.

Here is the alternative implementation for comparison.

```go
func CountEqualPairs(values []int) int {
    seen := make(map[int]int)
    count := 0

    for _, value := range values {
        count += seen[value]
        seen[value]++
    }

    return count
}
```

The pairwise scan uses constant working storage. The map stores one entry for each of the
`d` distinct values, taking `Θ(1 + d)` additional space if `make` is the built-in and allocation
succeeds. Both return zero for empty or nil input. Both counters can overflow.

The map takes expected `O(1 + n)` time under uniform hashing and expected amortized constant
map operations. Go provides no worst-case guarantee for those operations. GoBigO describes
this trade-off on the original function. When you analyze the [map implementation](#logical-storage)
itself, GoBigO reports conditional storage and leaves its time unknown.

Try [both implementations](examples/pairs.go) with `./bin/gobigo explain examples/pairs.go`.

## Planned capabilities

| Capability | Purpose |
| --- | --- |
| Function and method analysis | Summarize time and space complexity. |
| Statement and expression analysis | Explain the cost of individual operations. |
| Hierarchical analysis | Combine local, inclusive, and cumulative costs. |
| Symbolic input sizes | Preserve independent variables such as n, m, and k. |
| Time analysis | Distinguish best, worst, expected, and amortized costs when justified. |
| Space analysis | Distinguish auxiliary, output, stack, peak, and cumulative allocation costs. |
| Reversible annotations | Insert, refresh, preview, and remove tool-owned comments. |
| Optimization guidance | Explain candidate improvements, prerequisites, and trade-offs. |
| Confidence and evidence | Distinguish established results, conditional bounds, estimates, and unknowns. |
| Reference algorithms | Provide educational examples and regression tests for the analyzer. |
| Complexity QA | Evaluate files and projects against explicit complexity budgets in CI. |

### Complexity QA

`gobigo check` evaluates complexity read-only, for a single file, a package, or a whole project recursively, and
reports a deterministic result suitable for CI:

| Outcome | Exit status | Meaning |
| --- | --- | --- |
| Pass | 0 | A budget was selected, and every evaluated named declaration is within it. A pass over a partially checked declaration is reported as `pass (partial coverage)`. |
| Needs improvement | 2 | At least one declaration is proven to exceed the budget. |
| Inconclusive | 3 | Nothing was evaluated — including a selection every part of which is excluded by directive — some bound could not be compared with the budget, or some file could not be fully evaluated. |

Invalid invocations, invalid targets, an attempted exclusion that is not a valid directive, unreadable files,
incomplete syntax, analysis failures, and output write failures exit 1 and outrank every outcome. A run with an
operational failure states no outcome at all, so nothing contradicts the failure, and the findings the files that did
load produced are still reported.

Findings name the declaration, its physical position, the bound the analysis established, and — when the bound is not
a fit — the specific reason it is not: the assumption a conditional bound rests on, or the unsupported construct behind
an unknown one. A declaration within the budget carries no reason, because its bound already says what happened.

Two limits are deliberate. A high complexity class is not by itself poor code: an algorithm may be genuinely
necessary, and `check` reports a budget violation, not a quality judgement. And an unknown bound is never a pass —
inconclusive is its own outcome, because treating "could not determine" as success would let the check certify
nothing. GoBigO will not claim algorithmic optimality without evidence.

This release evaluates one budget, the constant time budget of `O(1)` per invocation, selected explicitly with
`--max-time=constant`. The value is the ASCII token `constant`, not a mathematical expression: `Θ(1)` is the measured
tight bound the analysis reports and `O(1)` is the upper limit it is compared against, and neither is ever a flag
value. Without the option, no policy was chosen: the command still inventories every named declaration with its bound
and an accurate count, but nothing is evaluated against a policy and the run is inconclusive. No declaration is
certified without a selected budget, and there is no project-level or source-level budget configuration.

Expensive but necessary work can be excluded from a check with the `//gobigo:skip-check <reason>` directive, which a
developer writes in the source at the granularity of one declaration or one direct statement. An exclusion is not a
budget: it removes the unit from evaluation, changes nothing the analysis reports about its cost, and never infers a
bound from the exclusion. See
[Excluding expensive but necessary work](#excluding-expensive-but-necessary-work).

A declaration with a proved linear or nested slice traversal, logarithmic halving loop or direct
halving recursion exceeds the constant budget. The checker requires a bound for the whole declaration. A loop alone,
an opaque call or missing evidence cannot establish a violation.

Policy configuration and complexity regression detection — comparing a revision against an earlier one — will follow
incrementally. GoBigO's own source is inventoried by the opt-in advisory trial `make complexity-check`
(see [The advisory self-check trial](#the-advisory-self-check-trial)); enforcing a budget against it awaits an
analyzer that establishes bounds for a meaningful share of real declarations.

## Command-line interface

The implemented commands cover read-only analysis, read-only complexity budget checks, previewable source
annotation, and removal of GoBigO-owned annotations. See [Building and running the CLI](#building-and-running-the-cli)
for exact output streams and exit statuses.

```bash
# Analyze individual files or packages without changing files.
gobigo analyze allocator.go
gobigo analyze ./...

# Explain a file in detail.
gobigo explain allocator.go

# Inventory the named declarations, then evaluate them against a budget.
gobigo check allocator.go
gobigo check --max-time=constant allocator.go
gobigo check --max-time=constant ./...

# Preview source annotations without changing files.
gobigo annotate --dry-run allocator.go

# Annotate a single file, multiple files, a package, or all packages.
gobigo annotate --detail=statements allocator.go
gobigo annotate allocator.go scheduler.go
gobigo annotate ./internal/allocator
gobigo annotate ./...

# Preview removal, then remove only annotations generated by GoBigO.
gobigo strip --dry-run allocator.go
gobigo strip allocator.go
gobigo strip ./...
```

All source-oriented commands accept individual Go files, multiple explicit Go files, package directories, and
recursive package patterns. Standalone Go files work without a module or Git repository. `annotate` and `strip` modify
only selected files, never related source. If full type information cannot be resolved, the analyzer reports supported
results and explicit uncertainty.

Annotation detail levels:

| Level | Declaration targets | Statement targets |
| --- | --- | --- |
| `summary` | Summary block above each function, method, and other top-level declaration. | None. |
| `blocks` | Summary block. | Compact annotations at control structures. |
| `statements` | Summary block. | Compact annotations at each supported statement. |
| `expressions` | Summary block, plus subexpression fields. | Compact annotations; a statement with subexpression results becomes a block. |
| `educational` | As `expressions`, plus reasoning and applicable guidance. | As `expressions`, plus reasoning and applicable guidance. |

Additional capabilities under consideration include machine-readable reports, complexity comparisons between
revisions, editor integrations, complexity regression checks, and interactive exercises. They are not part of the
initial implementation commitment.

## Design principles

**Correctness before coverage.** A justified unknown result is preferable to an incorrect complexity classification.
GoBigO must not infer complexity solely from the presence or nesting depth of loops.

**Explainability.** Results should identify the input-size variables, operation costs, execution frequencies,
assumptions, and aggregation rules that support them.

**Reversible, non-destructive annotations.** Generated comments must be identifiable and removable without deleting
developer comments or changing executable code. Every generated line carries its own ownership marker, so ownership
is decided per line from the comment text alone; a comment a human writes between GoBigO markers is reported and
preserved rather than absorbed, and a blank separator line is removed only when the block's `end:sep` marker
explicitly declares — and the bytes validate — that ownership. A file containing a malformed annotation region is
conservatively skipped for modification. Annotating and stripping an unchanged file must restore its
original bytes exactly.
Inserted comment lines shift the line numbers that follow them, so debugger positions, caller information, and
stack-trace line numbers after an annotation change; the format, its byte-level round-trip model, and its limits are
specified in [docs/annotations.md](docs/annotations.md).

**Deterministic operation.** Identical source, analysis configuration, and tool version should produce identical
results.

**Go-native and local-first.** The core analyzer is intended to use Go's syntax and type-analysis infrastructure
without requiring an external service or an AI model.

**Incremental scope.** Start with a small, verified set of Go constructs. Expand only as correctness tests and
supporting analysis are established.

## Architecture and development

GoBigO will separate source loading, symbolic complexity analysis, and presentation. Its internal analysis model
will represent source locations, operation costs, execution bounds, evidence, and uncertainty. The same model can
drive source annotations, terminal reports, and future integrations.

See the [initial project concept](docs/concept.md) for the proposed analysis semantics, annotation contract,
architecture, and milestone roadmap. The format, ownership model, and safety guarantees for GoBigO-generated
source comments are specified in the [source annotation specification](docs/annotations.md).

Development uses a common local quality-assurance workflow; see [Continuous integration](#continuous-integration)
for the pipelines that run the same validation.

### Source selection and loading

Milestone M1.1 implements deterministic target selection (`internal/targets`), read-only source loading
(`internal/source`), and the physical-path policy they share (`internal/paths`). `gobigo analyze` and `gobigo explain`
were its first public callers; `gobigo check`, `gobigo annotate`, and `gobigo strip` now use the same selection, and
only the first three use it read-only.

Selection accepts single Go files (relative or absolute), directories, recursive patterns (`./...`,
`./internal/...`), and any mix of overlapping targets. Results are deduplicated by normalized absolute physical path
and returned in a stable sorted order, with a diagnostic for every rejected or skipped target. Diagnostics are
reported in target order — the order the targets were given — and, within one target, in directory order. Standalone
Go files work without a module or Git repository; selection and loading never invoke the Go command, resolve
dependencies, or access the network, and they never modify source, module files, or Git metadata.

A target is one of exactly those forms. An empty target, or one carrying `...` anywhere other than the supported
pattern position, is rejected with an actionable diagnostic and selects nothing: a malformed target is never read as
authorization to widen the selection. Recursive selection is never anchored at the filesystem root: `/...` is
rejected at parse time, and root-equivalent spellings (`//...`, `/./...`, or a relative path resolving to the root)
are rejected on the resolved anchor before discovery begins, because expanding them would select the entire tree.

Selection is source-oriented, not build-oriented: it includes test files and files excluded by build constraints,
and it does not reproduce the active build file set of `go list`. Build-context-aware resolution belongs to a later
milestone. Automatic discovery excludes hidden, `_`-prefixed, `vendor`, and `testdata` directories, as well as
hidden and `_`-prefixed `.go` filenames. Files carrying the official generated-source declaration — as recognised by
Go's own `go/ast` — are excluded from automatic discovery but remain valid explicit targets; explicit selection takes
precedence and is reported. Recursive discovery stops at nested module boundaries; explicitly selecting a nested
module directory stays valid.

**Paths and symbolic links.** Every selected path is a *physical* path: absolute, with real directories throughout
and a real file last. A path that reaches its file through a symbolic link is reported and skipped, never silently
canonicalized into a different file, and recursive discovery never descends into a symlinked directory, so a
directory target cannot bypass the policy. The policy applies to the resolution base and everything at or below it.
Components *above* the base are resolved and accepted, which is what makes conventional operating-system path
aliases work: on macOS `/var`, `/tmp`, and `/etc` are symlinks into `/private`, so refusing an aliased ancestor would
make the tool unusable there. A target is then walked component by component, as written, from that base — established
independently of the target — so nothing is cleaned away before it is examined: every `..` steps over the directory it
actually names, a component that is not a directory cannot be descended into (`main.go/` is reported rather than
selecting `main.go`), and a relative target never denotes the base itself.

This policy is static. It describes the file system as it appears at resolution time, and it is not a defense against
a path being replaced between resolution and use. `internal/writeback` re-validates the caller's whole path and holds
the target open before it renames, which reduces the window for a substitution but does not close it. Only the explicit
`annotate` and `strip` commands write source files, and only selected, eligible, non-symlink regular files.

Loading accepts the absolute physical paths selection produces and never establishes a resolution base from an
unvalidated target: a relative, non-canonical, or symbolic-link-traversing path is reported rather than resolved
against a guessed base. Loading preserves file bytes exactly — LF, CRLF, and mixed line endings, a UTF-8 BOM, Unicode
text, tabs, and the final-newline state — and never normalizes, reformats, parses, or executes source. The selected
file set is the maximum permitted scope for later **modification**. It is not a limit on read-only analysis: later
milestones may load sibling, imported, and dependency source to resolve types and calls, and doing so never extends
what a command may write.

### Syntax discovery and source positions

Milestone M1.2 implements syntactic discovery (`internal/syntax`). It parses each loaded snapshot with `go/parser`
and walks the resulting syntax tree once, recording what the source contains and where. Discovery uses only the Go
standard library — `go/parser`, `go/ast`, and `go/token` — and parses the bytes `internal/source` already loaded, so
it never reopens a file, never invokes the Go command, never resolves dependencies, and never executes analyzed
code. Standalone Go files work without a module or Git repository.

**What is discovered.** Functions and methods, including value and pointer receivers and generic declarations;
anonymous functions, closures, and nested function literals; package-level and local declarations; assignments, short
variable declarations, increments and decrements; sequential statements; control structures and the expressions in
their headers; labels, `break`, `continue`, `goto`, and `fallthrough`; `go` and `defer` statements; channel sends and
receives; and expressions, including calls, indexing, slicing, selectors, composite literals, type assertions, and
conversions. Each node carries its enclosing function, its parent, and its physical range — enough to tell a statement
inside a nested closure from one in the function that contains it, and to tell package-level initializers from
statements in a body. Comment groups are retained on the file rather than reported as constructs.

**Positions.** Byte offsets are zero-based and ranges are half-open — start inclusive, end exclusive — so a valid
range denotes exactly the bytes the snapshot holds. Lines and columns are one-based, and columns count UTF-8 bytes
rather than runes, matching `go/token`. Every position is taken unadjusted from `token.File`, so a `//line` directive
can never substitute a logical filename or line number for a physical location. Where the syntax tree does not
establish a reliable range, the range reports itself invalid rather than being invented, and callers must not slice
source with it. A file node does not span its snapshot: trailing comments and newlines lie beyond the last
declaration.

**Incomplete source.** Each snapshot is parsed independently. A file that cannot be parsed still contributes what the
parser recovered, its result is explicitly marked incomplete, and every problem is reported with the affected file and
its physical location where one is known. Syntax errors never abort discovery of the other files and never turn into a
panic. A partial result is not a complete syntax analysis and authorizes no source modification.

**Syntax is not semantics.** Discovery reports constructs, not meaning. A call is reported as a call: whether it
invokes a function, performs a conversion, or reaches a built-in is a semantic question, and names such as `len`,
`append`, `make`, and `new` may be shadowed by ordinary declarations. Nothing here classifies runtime cost, resolves
types, or analyzes control or data flow, and no construct is assumed to be constant-time or to allocate. Discovery
reports the syntax tree's own nodes, so a structural node — a block, a parameter list, a signature — stays
distinguishable from a statement a function performs, and declaring a type or a constant is never implied to cost
anything at runtime. Results are deterministic: files come back in snapshot order, nodes in a single depth-first
pre-order traversal that stays stable where nodes share a position, with no node reported twice and no dependence on
map iteration order.

Discovery is a foundation, not an analysis. Complexity classification exists as a separate engine
(`internal/analysis`, described under milestone M1.4), and the mapping from its results onto annotation requests
exists too (`internal/annotationplan`, described under the same milestone). The public commands that expose discovery
today are `gobigo analyze`, `gobigo explain`, `gobigo annotate`, and `gobigo strip`; only the first two are read-only.

### Annotation ownership and in-memory stripping

Milestone M1.3A implements annotation ownership discovery and in-memory stripping (`internal/annotate`). It is the
first half of the reversible annotation engine the [source annotation specification](docs/annotations.md) describes:
it decides which comments GoBigO owns and removes them from a source snapshot held in memory. It never writes to
disk, never reopens a source file, and never mutates the bytes it was given.

**Ownership is syntactic and conservative.** A comment is owned if and only if it is a `//` comment on a physical line
of its own — with only indentation before it — whose text states one of the six version-1 line forms with a payload
valid for that form and, for a field, continuation, or `end:sep` line, only if it sits inside a valid block. Nothing
else makes a comment owned: not its wording, its position, its proximity to other annotations, its complexity
notation, or its resemblance to generated output. A trailing comment and a comment sharing its physical line with
source code or another comment are never owned. Marker-like text inside a string literal, a raw string literal, or an
ordinary block comment is not a comment and is never owned. A hand-written comment that matches the grammar exactly is
owned, because the tool cannot tell it apart from a generated one and the reserved token is a published contract.

**Three-way classification.** Every annotation-like comment — any `//` comment whose text begins with the reserved
token `gobigo` — is reported as owned, malformed, or near-miss, with a physical location and an explanation. An
ordinary developer comment produces no finding at all. A near-miss is informational: never owned, never removed, and
never enough on its own to refuse a file. A malformed region makes the whole file ineligible, so a file holding one is
never stripped partially — every byte survives, the malformed region included, and a valid annotation elsewhere in the
same file is left in place.

**Valid blocks.** A block opens with an exact `gobigo:begin` line, holds only field and continuation lines, is not
nested inside another block, and is closed by the first subsequent `gobigo:end` or `gobigo:end:sep` line. A blank
line, a line of executable source, a foreign comment, a nested marker, a field outside the section 2.8 vocabulary or
canonical order, a continuation with no preceding field, and an `end:sep` whose declared separator is missing or not
empty all make the region malformed. A recognized standalone field or continuation marker outside a valid block is
malformed even when its payload is absent or whitespace-only. A failed block's malformed region runs conservatively
to the end of the file — discovery never resumes inside an unresolved malformed block, and no line inside it is ever
classified owned. A separator line is owned only where the marker declares it *and* the snapshot's own bytes confirm
the line is empty; a plain `end` marker owns no separator, and a blank line no marker claims is never removed.

**Stripping preserves bytes exactly.** Removal is expressed as ordered, non-overlapping, in-bounds half-open byte
ranges applied by a single forward copy, so every byte outside a validated range survives verbatim: LF, CRLF, and
mixed line endings; a UTF-8 BOM, which is never inside a removal range; Unicode source and annotation text; tabs and
spaces; developer comments; unowned blank lines; trailing whitespace; and the final-newline state. Source is never
reformatted and never regenerated through an AST printer, and the executable token stream is unchanged.

**Line contents come from the source, not the parser.** Ownership is evaluated against the comments the Go parser
retained, but the snapshot's own bytes are the authority for what a line says, because the parser's stored comment
text need not retain every original byte. Positions are resolved unadjusted, so a `//line` directive cannot substitute
a logical filename or line number for a physical location, and a position that cannot be resolved makes the snapshot
ineligible rather than being guessed at.

**Independence.** Stripping requires only a successful syntax parse. It performs no type checking and no dependency,
import, or module resolution, it classifies no complexity and resolves no call, and it does not execute analyzed code
or invoke external commands. A standalone file outside any module strips exactly as well as a file in a large project.

**Conservative refusals.** A snapshot is returned unchanged with an explicit skipped outcome — never silently — when
its syntax parse did not complete, when a comment position cannot be resolved, when it has no matching discovery
result, when it holds a malformed region, when the removal plan would disturb a protected build-constraint header or
a directive association or cgo preamble, or when the plan would change a comment association the parser
established. Before any byte is removed, the plan's own bytes are built in memory and parsed as a candidate
snapshot: surviving comments, their groups, and their `Doc` and `Comment` associations on corresponding syntax
nodes must match the original's.
Stripping can therefore never attach a previously detached comment or directive to a declaration — a cgo preamble
that never was, a documentation comment that never documented — nor detach one that was attached. Syntactic ownership
and permission to modify are distinct: an owned line inside a protected header or directive association is still
reported as owned, but the file is refused and every byte survives, while stripping stays legitimate elsewhere in the
same file. A caller can therefore tell an unchanged valid file apart from one it must not touch. Results are
deterministic: snapshots are processed independently and reported in input order, findings and removal ranges come
from a single pass over the snapshot's physical lines, and the package keeps no state between calls.

Serialization, placement, and in-memory insertion are the subject of the next section; refresh and the write path
follow them. The public `gobigo strip` command exposes ownership-based removal, and `gobigo annotate` uses the same
ownership rules before inserting or refreshing generated comments.

### Annotation serialization and in-memory insertion

Milestone M1.3B implements annotation serialization, conservative placement planning, and in-memory insertion
(`internal/annotate`). It is the second half of the reversible annotation engine: it turns caller-supplied complexity
information into owned comment lines, plans where each annotation is inserted without disturbing protected source, and
produces the annotated bytes entirely in memory. It never writes to disk, never reopens a source file, never mutates
the bytes it was given, and never regenerates source through an AST printer.

**Values are supplied, not calculated.** This milestone does not analyze complexity. The annotation information is
supplied by the caller; nothing here parses a bound, computes a complexity class, resolves a call, or performs type
checking, dependency resolution, or loop-bound analysis. Serialization renders the supplied values verbatim into the
version-1 grammar, reusing the same canonical field vocabulary and line forms the ownership validator reads, so a
serialized annotation and its validation can never disagree.

**Serialization is deterministic.** Fields are emitted in the canonical order of the specification regardless of the
order they were supplied in; repeated `Subexpression` fields each start a group carrying its cost as continuation
lines; identical input always produces identical lines. A value or label the grammar rejects — an unknown label, an
invalid scope qualifier, a duplicate or mutually exclusive field, a compact value colliding with the field separator,
or a payload carrying a newline — is refused with an actionable diagnostic rather than emitted.

**Placement is conservative.** Each request resolves against the snapshot's bytes and its syntax discovery result, in
physical byte offsets only. A declaration receives an expanded summary separated from the declaration by a generated
blank line, so it never becomes the declaration's documentation; a statement receives a compact line or a block at its
own indentation. Insertion happens only at standalone physical-line boundaries. The planner applies the specification's
conservative exclusions — build constraints, package documentation, compiler directives, cgo preambles, line
directives, labels, multi-statement lines, control-structure headers, multiline expressions and composite literals,
and incomplete syntax — and skips any request whose only candidate position is unsafe, reporting the reason rather
than forcing the annotation.

**Insertion keeps `gofmt` stable.** Originally `gofmt`-clean source stays `gofmt`-clean after annotation. Trailing
comment alignment is not the only position that breaks this. Two are, and the planner refuses each with an
explanation rather than reformatting: an insertion between two consecutive lines whose trailing comments `gofmt`
aligns into one run (a generated line carries no trailing comment, so it splits the run and `gofmt` re-aligns each
half on its own), and a separated declaration summary placed against a preceding top-level declaration (`gofmt`
keeps consecutive top-level declarations tight, so the generated block makes it insert a blank line). Because a
placement rule could still miss a position, a final formatter-based safeguard runs once per changed file for
originally clean source and refuses a candidate the formatter would change. The planner still lands every request
that remains safe, source bytes are never replaced by formatter output, and stability is verified against the
standard library's formatter and the project's `gofmt -s` convention.

**Insertion preserves bytes exactly.** The annotated bytes are produced by one forward copy, so every original byte
outside a generated insertion survives verbatim: LF, CRLF, and mixed line endings (each generated line follows its
local terminator), a UTF-8 BOM, Unicode source and payload text, tabs and spaces, developer comments, and the
final-newline state. Before a successful transformation is returned, the actual annotated candidate is validated: it
must parse, hold an executable token stream equivalent to the original, preserve every comment association the parser
established, keep protected directives and build constraints intact, hold only well-formed owned annotations, and
strip back to the original bytes exactly. A candidate that fails any check is refused and the original bytes are
returned.

**Round-trip example.** The source below is held in memory, annotated with supplied complexity information, and then
stripped back to its exact original bytes. The annotation values are fixture data supplied to the tool; the tool does
not calculate them.

```go
// Original source.
package demo

// Sum adds every element of values.
func Sum(values []int) int {
    total := 0
    for _, v := range values {
        total += v
    }
    return total
}
```

```go
// In-memory annotated source, with supplied annotation information.
package demo

// gobigo:begin
// gobigo| Function: Sum
// gobigo| Time: Θ(n)
// gobigo:end:sep

// Sum adds every element of values.
func Sum(values []int) int {
    total := 0
    // gobigo Time: Θ(n) | Iterations: n (total)
    for _, v := range values {
        // gobigo Time: Θ(1)
        total += v
    }
    return total
}
```

Stripping removes exactly the owned generated lines and the single separator their `end:sep` marker declares, and
restores the original source shown above byte-for-byte.

**What this milestone does not do.** Insertion requires an annotation-free snapshot apart from preserved near-miss
comments: a snapshot already holding owned annotations is refused rather than duplicated, so repeated insertion never
accumulates annotations, and a malformed region keeps the whole-file refusal behavior. Refreshing an annotated file is
the next milestone's subject, described below. This package writes nothing to disk: the refresh it produces is
in-memory, and the write path, the preview, and the public `annotate` and `strip` commands that drive all three are
separate, described below.

### In-memory annotation refresh

Milestone M1.3C.1 composes the earlier components into the refresh lifecycle of specification section 4.4: annotating a
file that may already carry annotations replaces them rather than appending to them. `annotate.Refresh` takes a snapshot,
its syntax discovery result, and a callback that supplies the desired annotation requests.

**Refresh is not an append, and it does not match annotations to targets.** The lifecycle strips the existing owned
units in memory, discovers syntax against the resulting annotation-free snapshot, and inserts the replacement built
from that clean snapshot's own nodes. A stale complexity value is therefore replaced, a duplicated annotation collapses
to one, and an annotation whose target was deleted simply produces no replacement — with no orphan detection, no
proximity matching, and no target identity, none of which Go provides. Because positions are not stable identifiers,
this is the only model that works: any edit above an annotation shifts every position below it.

**Requests reference the clean snapshot.** Removing annotations changes physical offsets and AST identities, so a
request must target a node of the annotation-free tree. The callback receives that tree's discovery result, and a node
from any other result is rejected by the planner's membership guard. This makes the requirement enforceable rather than
merely documented.

**Complexity values are supplied by the caller.** Nothing in the lifecycle calculates a complexity class. The callback
is the seam the analysis engine occupies: `annotationplan.Provider` returns a callback that fits here directly, so a
request is derived from an analyzed file rather than typed by hand. A callback rather than an interface keeps that
coupling out of this package.

The following is real output from the lifecycle, with caller-supplied values:

```go
// Before
package allocator

// Sum adds the elements of values.
func Sum(values []int) int {
    total := 0
    for _, v := range values {
        total += v
    }
    return total
}
```

```go
// Refreshed
package allocator

// gobigo:begin
// gobigo| Function: Sum
// gobigo| Input size: n = len(values)
// gobigo| Time: Θ(n)
// gobigo| Additional space: Θ(1)
// gobigo:end:sep

// Sum adds the elements of values.
func Sum(values []int) int {
    // gobigo Time: Θ(1)
    total := 0
    // gobigo Time: Θ(n) | Iterations: n (total)
    for _, v := range values {
        total += v
    }
    return total
}
```

Stripping the refreshed bytes restores the original source exactly. Refreshing the refreshed bytes with the same
requests produces byte-identical output and reports no change, which is what makes the write step described below a
no-op for an unchanged file.

**Refresh is all-or-nothing and entirely in memory.** Every safety failure — a malformed annotation region, a refused
strip, an incomplete parse on either side, a stale or unpaired discovery result, a missing or failing provider, or a
replacement that fails candidate validation — returns the complete original input with an explicit refusal. The
intermediate annotation-free snapshot is never returned as a successful refresh. No intermediate source is written to
disk at any point. A missing provider is refused rather than read as an empty set: a callback that supplied no analysis
asked for nothing, which is not the request an empty request slice makes.

**Refresh preserves formatting across the whole transformation, not only the insertion.** Whichever byte string the
formatter already leaves alone — the incoming annotated file, or the annotation-free snapshot stripping produced — binds
the candidate, and a candidate the formatter would rewrite is refused. Stripping is part of a refresh, so either side can
hold the guarantee: an annotation sitting between two statements whose trailing comments `gofmt` aligns into one run is
what keeps them apart, so removing it leaves them adjacent for the formatter to re-align, while an annotation `gofmt`
was already re-indenting leaves the incoming file unstable and the stripped snapshot clean. Such a refresh is refused
with the original preserved rather than reformatting the caller's file. The formatter stays the oracle and never a source
of replacement bytes.

Individual placement skips are not failures: a request the conservative placement rules cannot satisfy is reported in
the result's plan alongside the placements that were applied, so a skip is never concealed. A refusal after planning
keeps the plan's skips, so a skipped request still reports its target and its explanation — but a refused refresh
reports no placements, because it applied none. An explicitly empty request set is distinguished from a failed request —
it produces clean source, while a set nothing could be placed into leaves the source untouched.

**What this milestone does not do.** Refresh itself is entirely in memory: it has no public command of its own, no
filesystem modification capability, and no dry-run presentation. Filling the annotation information in from an analysis
result is also outside it: the caller supplies the requests. That mapping is implemented separately in
`internal/annotationplan`; the public `annotate` and `strip` commands supply the file orchestration around these
operations.

### Unified previews

Milestone M1.3C.3 implements the diff the dry-run previews print (`internal/preview`); this is the diff itself,
without the file orchestration around it. `preview.Unified` compares one file's current bytes with its planned bytes
and returns one standard unified diff, so `annotate` and `strip` share a single presentation rather than each
describing its own. The package is internal; the public `annotate` and `strip` commands call it through
`internal/workflow` when `--dry-run` is present.

**One function, in memory.** `Unified(path string, before, after []byte) []byte` reads nothing, writes nothing, runs
no external tool, and never modifies its inputs. Identical bytes return no output, which is the same condition as
specification section 4.4 step 6 performing no write.

**Deterministic.** No timestamps, colors, locale, or randomness: the same inputs always produce the same patch. A
hunk carries three lines of context, hunks whose context windows touch or overlap are merged into one, and a run of
changes reports its deletions before its additions.

**Bytes are preserved, not normalized.** Line endings (LF, CRLF, and mixed), a byte-order mark, blank lines, Unicode
text, and a missing final newline — reported with the conventional marker line — pass through unchanged. Lines are
found by scanning rather than with a token scanner, so no line has a length limit.

**A path cannot forge a header.** The caller supplies the display path, normally slash-separated and relative to the
project root. A header holds the `a/` or `b/` prefix together with the path, and the whole name is quoted C-style —
the way Git writes such a path — when any byte of it is a control character, a double quote, or a backslash, so no
caller-supplied byte can end a header line or start a second one; ordinary names, including non-ASCII ones, are
written exactly as given.

**Unchanged source is matched, not rewritten.** The common head and tail of the two versions are taken directly, a
small differing core is matched exactly, and a larger one is split at runs of lines that occur once on both sides. A
run repeated on either side is never offered as an anchor, so a repeated brace is not mistaken for a distinctive one,
though a repeated line can still be paired with another copy of itself when no distinctive run exists. A table-size
limit and a total-work cap bound the memory and the work on large and repetitive sources, and a greedy last resort
bounds the rest. Choosing the anchors and pairing the greedy lines costs `O(n log n)` on top of the scanning, hashing
and byte comparison the layers do; the limits are counted in table entries before any product is taken, so the caps
hold on a 32-bit `int` as well. Every layer produces a valid patch; none promises the shortest one.

The following is real output for one inserted statement annotation, with the Go indentation shown as spaces:

```diff
--- a/internal/allocator/allocator.go
+++ b/internal/allocator/allocator.go
@@ -3,6 +3,7 @@
 // Sum adds the elements of values.
 func Sum(values []int) int {
        total := 0
+       // gobigo Time: Θ(n) | Iterations: n (total)
        for _, v := range values {
                total += v
        }
```

**What this milestone does not do.** There is no command or reporting layer in this package: it compares the two byte
slices it is given. The orchestration that decides which bytes to hand it is [below](#annotation-and-strip-orchestration),
and the public `--dry-run` presentation is implemented in the command layer.

### Atomic writeback and conflict detection

Milestone M1.3C.2 implements the write path (`internal/writeback`). `writeback.Replace` takes the analyzed snapshot
and the validated final bytes, publishes them with one atomic rename when they differ, and reports whether it changed
the file and whether the old target had more than one name.

**An unchanged file is not written.** When the file still holds the analyzed bytes and the candidate equals them,
nothing happens and the result reports no change (specification section 4.4 step 6).

**Eligibility.** The target must be an existing, writable regular file at the absolute, canonical, physical path
`internal/paths` documents. Symbolic links, directories, FIFOs, missing files, and unwritable targets are refused.

**One atomic swap.** The final bytes go to a temporary file in the target's directory, created exclusively under a
private random name and carrying the target's permission bits, and are renamed over the target in a single step. The
target is never truncated, a missing target is never created, and no intermediate source reaches disk (specification
test REF-5).

**Identity checks.** Before publication, the code rechecks the physical path and compares the target and its parent
directory with their respective recorded identities. Open handles keep the original files' inode numbers in use during
these checks. The snapshot records bytes and a path, so a replacement with identical bytes before the call can go
undetected. Another process can also change the path or its contents between the final checks and the rename.

**Conflict detection.** A detected content mismatch with the analyzed bytes stops publication with `ErrConflict`, even
when the size and modification time still match. A mismatch found after staging leaves the new bytes only in the
temporary file.

**Hard links.** A rename replaces one directory entry, so a target with more than one name reports `HardLinked`: the
old target's other names retain the original contents (specification section 4.9, test FAIL-4).

**Limits.** No cross-process locking, and no durability claim beyond the atomicity of the rename. Cleanup is best
effort. The code checks the temporary entry's identity before attempting removal. The public `annotate` and `strip`
commands now drive this path through `internal/workflow`, but the bytes to write remain the caller's responsibility at
this layer. Platform support is macOS and Linux; `Replace` refuses elsewhere.

### Annotation and strip orchestration

Milestone M1.3C.3 completes the picture with `internal/workflow`: `Annotate(base, args, dryRun, requests)` and
`Strip(base, args, dryRun)` run one operation over the files target selection produced, and return a report. The
package composes the components and adds no rule of its own; every classification comes from a typed result field, and
no decision is read out of a message.

**One gate for both operations.** Selection runs once, each selected path is then loaded, discovered, and planned on
its own, and every accepted plan passes through the same gate. A plan that changes no byte is neither diffed nor
written, so an unchanged file keeps its identity and its modification time; only final, accepted bytes reach
`preview.Unified` or `writeback.Replace`, and an intermediate stripped snapshot never reaches either. A dry run stops
at the diff: it calls no writeback and creates no file of any kind.

**Per-file independence.** A file is loaded, planned, and published independently, so a failure on one never blocks or
rolls back another and never suppresses the results of later files. The report holds one result per selected file in
selection order, plus the diagnostics selection produced.

**Failures are not skips.** A snapshot the rules will not modify — a malformed annotation region, a protected
build-constraint or directive zone — is skipped as a whole file and reported with its reason, which leaves the run
clean, the exit-status rule of specification section 4.8. A declined placement request is narrower: the file is still
processed and the requests that were placed still apply. A near-miss comment is neither; it is informational, never
owned or removed, and does not by itself skip anything (specification section 4.3). A file that could not be loaded,
one that does not parse completely, a provider that failed, a planning or validation refusal on a file the rules would
have allowed, and a refused publication fail that file and make `Report.Failed()` true. A conflict is matched with
`errors.Is` against `writeback.ErrConflict`.

**Nothing is inferred.** Complexity information arrives through the request provider `Annotate` is given — in a real
run that is `annotationplan.Provider` over the analyzed file — and a nil provider is an invalid invocation rather than
an empty annotation set; `Strip` needs no analysis at all. The report carries what a user-facing message needs — a
display path relative to the base, whether the file would or did change,
the diff, ownership findings, parser diagnostics, placement skips with their positions and reasons, the line-count
shift that section 5.6 requires an `annotate` message to state, and hard-link reports — and retains no syntax tree and
no whole-file content across the batch. A preview's diff is the one exception, and it holds excerpts of the planned
change rather than the file.

**What this milestone does not do.** There is no command and no analysis of its own: the workflow is a library the
public `annotate` and `strip` commands call — `gobigo analyze` and `gobigo explain` do not use it, because they write
nothing — and it performs no type checking and no dependency resolution. Complexity comes from the request provider it
is handed, which `internal/annotationplan` supplies.

### Conservative constant-time analysis

Milestone M1.4 begins the analyzer with `internal/analysis`, the first small, independent analysis engine. What it
delivers is evidence-backed time classification, which the next section maps onto annotation requests. `gobigo
analyze` and `gobigo explain` were its first public consumers; `gobigo annotate` now turns selected classifications into
a previewable or published source change through the annotation plan. The engine never writes to disk, never reopens a
source file, never executes analyzed code, and retains no state between calls.

**One entry point, exact nodes.** `Analyze(file syntax.File) (Report, error)` classifies the operations one discovered
file contains. `Report.Results` is deterministic in discovery order, and each `Result.Target` is the exact
`syntax.Node` discovery reported — not a reparse — so a caller can map every result back to its source location. An
incomplete parse or a missing file root fails with an error and produces no results.

**Bounds carry their evidence.** Each `Result.Time` includes a kind, a growth class, a symbolic
expression and the dimensions that expression depends on. A supported bound records its certainty,
evidence and any assumptions. An unfilled bound defaults to `Unknown` and `GrowthNone`. Every result
explains its conclusion.

**Single-file evidence.** The engine uses `go/types` to distinguish the built-in `len` and `cap` from
same-file declarations. A sibling file could shadow either name, so the bounds remain conditional.
The checker has no importer. Each import is recorded as a limitation, including standard library imports.
GoBigO can still recognize two `math/bits` wrappers under explicit assumptions about the imported functions.

**What the rules cover.** Constant-time operations include fixed-width scalar arithmetic and comparison,
slice length and capacity reads, supported scalar indexing, a direct call to a scalar leaf of the same
file, a short-circuit `&&` or `||` over two independently proved constant boolean operands, and the
two modeled `math/bits` wrappers. The [integer switch](#one-flat-integer-switch) and
[scalar guard return](#one-scalar-guard-return) rules cover whole declarations. Separate rules
handle the loop shapes listed above.
Opaque calls, other imported operations, unsupported conversions and ill-typed subtrees remain
unknown. An unknown result gives no evidence that a cost grows.

For example, this range check takes constant time on either path.

```go
// InRange reports whether x lies in [lo, hi).
func InRange(x, lo, hi int) bool {
    return x >= lo && x < hi
}
```

If `x < lo`, Go skips the second comparison. Otherwise it performs both. Each comparison
costs `Θ(1)`, so the function costs `Θ(1)` per call. GoBigO checks both operands even when
one appears decisive. For example, `true || slow()` stays unknown if the cost of `slow()` is unknown.

The engine checks both the destination and the source of an assignment. An index reached through an
opaque call has an unknown cost even if the stored value is a scalar. A return also depends on the
declaration's result signature. The engine checks operands, initializers and implicit conversions,
and classifies closures separately from the work of the enclosing declaration.

### Mapping time results to annotation requests

Milestone M1.4 completes the link with `internal/annotationplan`. It decides which of a file's analysis results become
annotation targets and renders each as the annotation information `internal/annotate` serializes and places. It is the
link and nothing else: it performs no classification, no analysis of its own, and no file I/O, and it never mutates
the file it was given. It does call `annotate.Serialize` — to confirm a payload renders and to choose
the compact form over a block — but decides no insertion point.

**One entry point, two shapes.** `Plan(file, detail)` returns the requests together with the report they were derived
from, so a consumer reads every finding — including the results that are not targets at this level — without analyzing
the file again or reading the source a second time. `Provider(detail)` validates the level once at creation and
returns the callback `workflow.Annotate` takes, which captures nothing but the resolved level; both paths run the
analysis once per file and share one mapping. An incomplete parse, a missing file root, and an invalid level are
actionable errors with no requests.

**Detail levels.** `summary` annotates declarations, `blocks` adds control structures, and `statements` — the default,
which the empty level also means — adds every supported statement. The target set stops widening there: `expressions`
and `educational` annotate the same targets and add content inside each target's one annotation, the expression results
folded into it, and at `educational` the reasoning behind a supported bound. A declaration target receives the separated
summary block the placement rules require of it; a conditional bound receives a block, because the assumptions it rests
on are a block-only field and dropping them to save lines would report a precondition as though it were settled. Any
other level is invalid: it is refused by name, never silently downgraded.

**Expression detail is folded, never inserted.** An expression describes work inside a statement's token span, where no
insertion point exists (specification section 5.5), so no expression ever receives a comment of its own. At the two
wider levels each expression result becomes a `Subexpression` field group in the one block of the nearest enclosing
target: the expression's own source bytes as the value, then its inclusive time, the assumptions a conditional bound
rests on, and at `educational` the evidence behind the bound. A function literal is a boundary — the walk stops at it,
so a closure's expressions never bubble out into the enclosing declaration. A target carries at most eight such groups:
the budget is per target, and an expression past it is reported as an omission rather than silently truncated.

**Omissions are typed and visible.** `PlanResult.Omissions` holds the expression detail a plan computed but could not
represent — an excerpt the grammar could not carry, an expression with no target to carry it, a group past the budget —
each with the exact node, its physical position, and the reason. A target that survives with detail missing also
carries a `Limitations` field, because the `Provider` callback returns requests alone and a reader of an annotated file
must be able to see that something was left out. The source's own bytes are never rewritten to make detail fit.

**What is and is not a target.** Functions, methods, and top-level declarations are targets at every level; an import
never is, because an annotation above it would separate it from a cgo preamble. Control structures join at `blocks`.
The remaining supported statements — returns, assignments, calls, increments, control transfer, and local declaration
statements — join at `statements`. Expression results are never targets, and neither is a function literal, whose
classification is per invocation of the literal; both stay visible in `PlanResult.Report` at every level. An unknown
control-flow cost never erases the separately known work in its body: the enclosing construct and the statements inside
it are distinct targets, requested independently.

**Placement is the planner's decision.** A request is never pre-filtered for placement safety, so a statement the
placement rules decline is still requested and its skip is reported with the planner's own reason rather than
suppressed here.

**What annotations report.** Requests preserve the analysis's bounds, reasons and assumptions. Unknown costs
carry an explanation. `Time` measures one execution of the target. A declaration summary also states the two
storage measures where the analysis proved them, and no annotation carries a case qualifier.

A proved linear range reports `Iterations`. A recognized halving loop reports both `Iterations` and `Evaluations`.
For a direct statement of a proved body, `Executions` gives the exact count and `Cumulative time` gives the
total work over one entry into the loop the proof counts. The size definition records when the input was measured.
Only `gobigo explain` shows the comparison's cumulative work.

A failed analysis returns an error. Returning an empty request set would tell refresh to remove existing annotations.

#### An actual example

This is the real output of the implemented analysis and mapping over the `statements` level, for a function that reads
a slice length, guards the empty case with a branch, and returns a column count. The three certainty shapes appear in
one file: the established constant inside the branch, the conditional `len` with the assumption it depends on, and the
unknown bounds that carry their own specific reasons. The block is indented with spaces, as every code block in this
document is; the source is tab-indented, and neither run rewrites the source's own indentation.

```go
package demo

// gobigo:begin
// gobigo| Function: Width
// gobigo| Time: unknown (Width is not a supported constant-time function: conditional execution is
// gobigo+ not supported; how many times a branch runs depends on the condition's value, which this
// gobigo+ analysis does not evaluate)
// gobigo:end:sep

// Width reports the width of a row drawn from xs: zero for an empty row, and
// otherwise one column per element plus one column for the trailing border.
func Width(xs []int) int {
    // gobigo:begin
    // gobigo| Time: Θ(1) (conditional)
    // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
    // gobigo+ same package, which this analysis cannot read
    // gobigo:end
    n := len(xs)
    // gobigo:begin
    // gobigo| Time: unknown (conditional execution is not supported; how many times a branch runs
    // gobigo+ depends on the condition's value, which this analysis does not evaluate)
    // gobigo:end
    if n == 0 {
        // gobigo Time: Θ(1)
        return 0
    }
    // gobigo Time: Θ(1)
    return n + 1
}
```

Stripping the result restores the original bytes exactly, and a second run plans no change, so the file keeps its
identity and its modification time.

The same file at the `expressions` level shows what the wider levels add inside a target. This is the real block the
mapping produces for the last statement above — same source, same run, nothing else about the file changed:

```go
    // gobigo:begin
    // gobigo| Time: Θ(1)
    // gobigo| Subexpression: n + 1
    // gobigo+ inclusive time per execution: Θ(1)
    // gobigo:end
    return n + 1
```

`Subexpression` carries the expression's own source bytes, and the `gobigo+` line states that expression's inclusive
time per execution. At `educational` the same block also carries the evidence behind the bound and the reason field
behind the target's own.

For a proved linear bound the mapping emits the v1 size and count fields beside the bound. This is the real
`--dry-run` diff for the canonical sum at the default `statements` level, with the Go indentation shown as spaces and
a blank context line shown without the diff's leading space: `Input size` is the block-only field and precedes
`Time`, and the loop's `Iterations` is the count the analysis established for that very loop, after `Time`:

```diff
--- a/sum.go
+++ b/sum.go
@@ -1,10 +1,32 @@
 package demo

+// gobigo:begin
+// gobigo| Function: Sum
+// gobigo| Input size: n = len(values)
+// gobigo| Time: Θ(1 + n)
+// gobigo| Additional space: Θ(1)
+// gobigo| Output space: Θ(1)
+// gobigo| Total space: Θ(1 + n)
+// gobigo:end:sep
+
 // Sum adds a slice.
 func Sum(values []int) int {
+    // gobigo Time: Θ(1)
     total := 0
+    // gobigo:begin
+    // gobigo| Input size: n = len(values)
+    // gobigo| Time: Θ(1 + n)
+    // gobigo| Iterations: n (per execution)
+    // gobigo:end
     for _, v := range values {
+        // gobigo:begin
+        // gobigo| Input size: n = len(values) at range entry
+        // gobigo| Time: Θ(1)
+        // gobigo| Cumulative time: Θ(n)
+        // gobigo| Executions: n (per execution)
+        // gobigo:end
         total += v
     }
+    // gobigo Time: Θ(1)
     return total
 }
```

The body statement is the one target that carries the work of one entry rather than a bound that grows: `Input size`
names the size the enclosing loop is stated in and says when it was taken — at range entry — and `Cumulative time` and
`Executions` are the two facts the analysis established for that statement over that one entry. `Executions` carries
the mandatory scope qualifier `per execution`, which for this field means per execution of the enclosing range, as
[the annotation specification](docs/annotations.md) defines it; the statement's own cost stays `Time: Θ(1)` and is
never restated as the cumulative figure. No physical line number appears in a generated annotation, and a statement
outside a proved body carries none of these fields.

For a proved logarithmic bound the mapping emits the same size field and, on the loop alone, two count fields:
`Iterations` and `Evaluations` are the exact floor formulas, each carrying the mandatory scope qualifier
`per execution`. This is the real `--dry-run` diff for the canonical halving declaration at the default `statements`
level, with the Go indentation shown as spaces and a blank context line shown without the diff's leading space:

```diff
--- a/halve.go
+++ b/halve.go
@@ -1,9 +1,28 @@
 package demo

+// gobigo:begin
+// gobigo| Function: Halve
+// gobigo| Input size: N = max(1, n)
+// gobigo| Time: Θ(1 + log₂ N)
+// gobigo:end:sep
+
 // Halve divides n by two while n is greater than one.
 func Halve(n int) int {
+        // gobigo:begin
+        // gobigo| Input size: N = max(1, n) at loop entry
+        // gobigo| Time: Θ(1 + log₂ N)
+        // gobigo| Iterations: ⌊log₂ N⌋ (per execution)
+        // gobigo| Evaluations: ⌊log₂ N⌋ + 1 (per execution)
+        // gobigo:end
         for n > 1 {
+                // gobigo:begin
+                // gobigo| Input size: N = max(1, n) at loop entry
+                // gobigo| Time: Θ(1)
+                // gobigo| Cumulative time: Θ(log₂ N)
+                // gobigo| Executions: ⌊log₂ N⌋ (per execution)
+                // gobigo:end
                 n /= 2
         }
+        // gobigo Time: Θ(1)
         return n
 }
```

The declaration block states the input size before the time, and the loop-only block adds both counts after the time,
with the size as it stands at loop entry. The two counts are exact frequencies with the mandatory scope qualifier —
never bounds. The halving assignment is a direct statement of that proved body, so it carries the same size, its own
`Θ(1)`, and the cumulative work of one entry into the loop. The comparison carries none of it, because it is an
expression and not a target, and the loop already reports its count as `Evaluations`. A declaration the lift refuses
is annotated with whatever the ordinary composition established for it.

For nested ranges, the declaration and outer loop share a single `Input size` field per annotation.
The loop measures both lengths at outer entry. Its `Iterations` field counts outer iterations only.
The inner range measures its own length at that same entry and counts its own iterations.
Here is the default `statements` preview for `pairs.go`, with tabs expanded and trailing spaces omitted.

```diff
--- a/pairs.go
+++ b/pairs.go
@@ -1,11 +1,35 @@
 package demo

+// gobigo:begin
+// gobigo| Function: Pairs
+// gobigo| Input size: n = len(xs) and m = len(ys)
+// gobigo| Time: Θ(1 + n·(m + 1))
+// gobigo:end:sep
+
 func Pairs(xs, ys []int) int {
+       // gobigo Time: Θ(1)
        total := 0
+       // gobigo:begin
+       // gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry
+       // gobigo| Time: Θ(1 + n·(m + 1))
+       // gobigo| Iterations: n (per execution)
+       // gobigo:end
        for _, x := range xs {
+               // gobigo:begin
+               // gobigo| Input size: m = len(ys) at outer range entry
+               // gobigo| Time: Θ(1 + m)
+               // gobigo| Iterations: m (per outer iteration)
+               // gobigo:end
                for _, y := range ys {
+                       // gobigo:begin
+                       // gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry
+                       // gobigo| Time: Θ(1)
+                       // gobigo| Cumulative time: Θ(n·m)
+                       // gobigo| Executions: n·m (total)
+                       // gobigo:end
                        total += x + y
                }
        }
+       // gobigo Time: Θ(1)
        return total
 }
```

The addition keeps its `Θ(1)` bound and carries the pair's cumulative work, naming both sizes at outer entry with
`Θ(n·m)` cumulative time and `n·m` total executions.

For the indexed product, each conditional bound includes its assumption about `len`.
The outer loop annotation counts iterations and guard evaluations. Use `explain` for the inner
counts and cumulative work.
Here is the default `statements` preview for `products.go`, with tabs expanded and trailing spaces omitted.

```diff
--- a/products.go
+++ b/products.go
@@ -1,11 +1,36 @@
 package demo

+// gobigo:begin
+// gobigo| Function: Products
+// gobigo| Input size: n = len(a) and m = len(b)
+// gobigo| Time: Θ(1 + n·(m + 1)) (conditional)
+// gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
+// gobigo+ same package, which this analysis cannot read
+// gobigo:end:sep
+
 func Products(a, b []int) int {
+       // gobigo Time: Θ(1)
        total := 0
+       // gobigo:begin
+       // gobigo| Input size: n = len(a) and m = len(b) at outer loop entry
+       // gobigo| Time: Θ(1 + n·(m + 1)) (conditional)
+       // gobigo| Iterations: n (per execution)
+       // gobigo| Evaluations: n + 1 (per execution)
+       // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
+       // gobigo+ same package, which this analysis cannot read
+       // gobigo:end
        for i := 0; i < len(a); i++ {
+               // gobigo:begin
+               // gobigo| Input size: m = len(b)
+               // gobigo| Time: Θ(1 + m) (conditional)
+               // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
+               // gobigo+ same package, which this analysis cannot read
+               // gobigo:end
                for j := 0; j < len(b); j++ {
+                       // gobigo Time: Θ(1)
                        total += a[i] * b[j]
                }
        }
+       // gobigo Time: Θ(1)
        return total
 }
```

For `positive.go`, the `if` counts evaluations and the increment counts matches.
This is the default `statements` preview with tabs expanded and trailing spaces omitted.

```diff
--- a/positive.go
+++ b/positive.go
@@ -1,11 +1,36 @@
 package demo

+// gobigo:begin
+// gobigo| Function: CountPositive
+// gobigo| Input size: n = len(values)
+// gobigo| Time: Θ(1 + n)
+// gobigo:end:sep
+
 func CountPositive(values []int) int {
+       // gobigo Time: Θ(1)
        count := 0
+       // gobigo:begin
+       // gobigo| Input size: n = len(values)
+       // gobigo| Time: Θ(1 + n)
+       // gobigo| Iterations: n (per execution)
+       // gobigo:end
        for _, v := range values {
+               // gobigo:begin
+               // gobigo| Input size: n = len(values) at range entry
+               // gobigo| Time: Θ(1)
+               // gobigo| Cumulative time: Θ(n)
+               // gobigo| Evaluations: n (per execution)
+               // gobigo:end
                if v > 0 {
+                       // gobigo:begin
+                       // gobigo| Input size: n = len(values) at range entry
+                       // gobigo| Time: Θ(1)
+                       // gobigo| Cumulative time: O(n)
+                       // gobigo| Executions: 0 to n (per execution)
+                       // gobigo:end
                        count++
                }
        }
+       // gobigo Time: Θ(1)
        return count
 }
```

The two counts differ in kind. `Evaluations` is the exact number of times the block ran its condition over one entry
into the range, which the loop's proved body count fixes, and its figure is the tight `Θ(n)`. `Executions` is the
span the guarded statement covers, because which elements satisfy the condition is a property of the data, so its
figure is the upper bound `O(n)` and no exact count is claimed. The condition is an expression and not a target, so
it carries no annotation of its own.

### Public read-only analysis

Milestone M1.5 part 1 delivered the read-only half of the user-facing tool with `gobigo analyze TARGET...` and
`gobigo explain TARGET...`, in `cmd/gobigo`, and the shared terminal rendering in `internal/report`; part 2 adds the
writing commands described under [Public annotation and strip commands](#public-annotation-and-strip-commands). Both
read-only commands select once over the current directory, load each selected file read-only, discover its syntax,
analyze it, and print a report. They write nothing, build nothing, resolve no dependency, load no module, and execute
nothing analyzed, and they use the standard library alone.

**Selection is shared with the writing commands, and used once.** A single `targets.Select` call resolves every
target form — explicit `.go` files, directories, recursive patterns, and any overlapping mix — against the physical
current directory, and
each selected file is then loaded, discovered, and analyzed independently. A file that cannot be loaded, does not
parse completely, or cannot be analyzed is reported and the remaining files are still processed; a partial parse
never presents a confident result, because the parser's recovered tree is not proof of anything. Reports go to
standard output and every diagnostic to standard error, including the informational notices selection produces, so
nothing is swallowed.

**Analyze summarizes, explain explains.** `analyze` reports the named functions and methods in discovery order, each
with its physical source position, its inclusive time per invocation, and — for a result the rules do not support —
the specific reason, or for a supported bound, the condition it rests on. A supported tight bound is rendered `Θ(1)`,
and the proved growing bounds are rendered `Θ(1 + n)`, `Θ(1 + log₂ N)` and `Θ(1 + n·(m + 1))`, each with the size it
grows in and the scope it is measured over. Nothing else is rendered as a bound, and no probabilistic or case
claim is invented.
`explain` adds the per-execution result of every statement and expression, reports known children inside constructs
the rules do not support, gives each function literal its own scope rather than folding it into the enclosing
declaration, and shows the evidence and assumptions behind each result.

#### Slice capacity

**A capacity read is one descriptor load.** Save this example as `capacity.go`.

```go
package demo

// Capacity reports the longest slice xs can be resliced to without allocating.
func Capacity(xs []int) int {
    capacity := cap(xs)
    return capacity
}
```

The built-in `cap` reads one field of the slice descriptor in `Θ(1)` time. For a slice of length 3
and capacity 8, `cap` returns 8. Five more elements fit before the backing array must grow.
A sibling file could shadow `cap`, so the bound remains conditional and `check` reports an
inconclusive result. This excerpt comes from `gobigo analyze capacity.go`.

```text
capacity.go
  func Capacity, line 4: Θ(1) (conditional)
    conditional on: the predeclared cap is not shadowed by a declaration in another file
                    of the same package, which this analysis cannot read
```

#### One call, one leaf

**A direct call to a scalar leaf carries its cost.** Save this example as `call.go`.

```go
package demo

// Next adds one to the doubled value of x.
func Next(x int) int {
    return Twice(x) + 1
}

// Twice doubles a scalar.
func Twice(x int) int {
    return x + x
}
```

`Twice` is a leaf function. It takes one fixed-width scalar and returns one scalar expression
without calling another function. The type checker links the call in `Next` to that declaration,
even though it appears later in the file. Reading `x`, executing `Twice` and adding one each take
constant time. Both functions meet the constant-time budget.

GoBigO only propagates this bound through a direct call with an argument of established constant
cost. A third function calling `Next` would still see an unknown call cost because `Next` calls
another function. Only `Twice` meets the storage rule. Run `gobigo explain call.go` for the evidence.
This excerpt comes from `gobigo analyze call.go`.

```text
call.go
  func Next, line 4: Θ(1)
  func Twice, line 9: Θ(1)
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
```

#### Two modeled standard operations

**A modeled operation of an unloaded import is conditional.** Save this example as `bits.go`.

```go
package demo

import "math/bits"

// Count reports how many bits of x are set.
func Count(x uint64) int {
    return bits.OnesCount64(x)
}
```

The type checker identifies the imported package without loading it. GoBigO assumes the standard
signature and a constant cost for each fixed-width operation. `OnesCount64` counts set bits and
returns an `int`. `Reverse64` reverses the bits and returns a `uint64`.

The file must import only `math/bits`. An explicit package alias is fine. Each wrapper must take
one named `uint64`, return one unnamed value of the matching type and pass its parameter directly
to the operation in a single return statement. A call to the wrapper still has unknown cost.

The call, return and declaration are conditional `Θ(1)`, so `check --max-time=constant` remains
inconclusive. This excerpt comes from `gobigo analyze bits.go`.

```text
bits.go
  func Count, line 6: Θ(1) (conditional)
    conditional on: the import of math/bits was not loaded, so the model assumes
                    math/bits.OnesCount64 has the standard signature of one uint64
                    argument and one int result and takes Θ(1) under the fixed-width
                    model
  analyzed with limitations:
    imports were not loaded: math/bits
```

#### One flat integer switch

How much work does it take to turn a mode into a label? Save this as `label.go`.

```go
package demo

// Mode controls verbosity.
type Mode int

const (
    Quiet Mode = iota
    Loud
)

// Name returns the label of one mode.
func (m Mode) Name() string {
    switch m {
    case Quiet:
        return "quiet"
    case Loud:
        return "loud"
    default:
        return "unknown"
    }
}
```

Run `./bin/gobigo explain label.go`. The method takes `Θ(1)` time per call. The source
fixes the number of possible comparisons, and every path returns a string literal.
GoBigO makes no claim about the exact comparison count or storage.

The proof covers the whole declaration. The switch statement itself still reports
`unknown` when viewed in isolation. To qualify, the switch must be the entire body,
with no initializer. Its tag must be the only parameter or a parameterless method's
value receiver. The input must be a non-generic integer. Cases use integer or rune
literals or same-file constants. At least one case and a default are required.
Each clause returns one literal and the result must be an unnamed, built-in `string`.
A computed label such as `fmt.Sprintf("mode %d", m)` makes the proof inapplicable.

#### One scalar guard return

Consider a function that returns the larger of two integers.

```go
func Larger(a, b int) int {
    if a > b {
        return a
    }
    return b
}
```

Each call makes one comparison and returns one integer, so it takes `Θ(1)` time on either path.
The second return can also be in an `else` block. GoBigO checks the condition and both returns
independently. A call with unknown cost on either path keeps the function's time unknown.
Assumptions about built-ins such as `len` or `cap` carry through to the function.

This rule covers a single `if` without an initializer and one return per path. It requires
a non-generic, non-variadic function with named scalar or slice parameters and one unnamed
fixed-width scalar result. The bound applies to the function. The standalone `if` stays unknown.

#### One halving recursion

**One direct halving recursion costs logarithmic time.** Save this example as `recursion.go`.

```go
package demo

// Depth counts the halvings of n down to one.
func Depth(n int) int {
    if n <= 1 {
        return 0
    }
    return 1 + Depth(n/2)
}
```

For `n <= 1`, including negative inputs, `Depth` returns zero immediately. Otherwise it calls
itself once with `⌊n/2⌋` and adds one. The comparison, division, addition and return take constant
work around that call. This gives `T(n) = T(⌊n/2⌋) + Θ(1)`.

Let `N = max(1, n)`. There are `1 + ⌊log₂ N⌋` invocations, including the base case. For example,
`Depth(9)` visits 9, 4, 2 and 1, then returns 3. The declaration exceeds the constant-time budget.

GoBigO checks that the recursive call refers to this function and halves the same parameter.
The proof applies to the whole declaration. The call itself, the return containing it and
calls from other functions still have unknown cost.

Each call to `Depth` keeps one fixed-size logical frame. At the deepest point, `Depth(9)` has
four active frames, including the base case. In general the peak is `1 + ⌊log₂ N⌋` frames.
`Additional space` already includes `Stack space`. The returned `int` takes constant output space.
These are logical estimates and make no prediction about runtime stack bytes.

This excerpt comes from `gobigo analyze recursion.go`.

```text
recursion.go
  func Depth, line 4: Θ(1 + log₂ N)
    size: N = max(1, n), measured over one invocation of the declaration
    additional space: Θ(1 + log₂ N) per invocation
    output space: Θ(1) per invocation
    stack space: Θ(1 + log₂ N) per invocation
```

#### Amortized time for binary carries

When a binary number increases by one, each trailing one produces a carry.
Save this example as `carries.go` and run `gobigo explain carries.go`.

```go
package demo

func CountCarries(n int) int {
    total := 0
    for i := 0; i < n; i++ {
        for x := i; x % 2 == 1; x /= 2 {
            total++
        }
    }
    return total
}
```

One operation is a complete traversal of the inner loop, including initialization and the
final failed guard. For `n = 8` the operation costs vary even though the code is the same.

| Outer index `i` | 0 | 1 | 2 | 3 | 4 | 5 | 6 | 7 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Binary | 000 | 001 | 010 | 011 | 100 | 101 | 110 | 111 |
| Inner body executions | 0 | 1 | 0 | 2 | 0 | 1 | 0 | 3 |

Those eight operations execute the body seven times. In general, an index has at least
`k` trailing ones exactly when `i + 1` is divisible by `2^k`. For `n > 0`, summing over all
positions gives fewer than `n` inner body executions.

```text
⌊n/2⌋ + ⌊n/4⌋ + ⌊n/8⌋ + ... < n
```

Each operation also pays for setup and one failed guard. With constant work per step,
the full sequence takes `Θ(n)` time. Dividing by `n` gives **`Θ(1)` amortized per operation**.
For `n ≤ 0` there are no operations and no average.

`annotate --detail=blocks` puts `Time (amortized): Θ(1)` on the inner loop and names the
sequence in `Assumptions`. Its single-execution time and the function's own time remain
unknown. The constant-time budget remains inconclusive.

#### Logical storage

**Space per invocation.** For a supported scalar function, `analyze` and `explain` report two measures
independently of the time bound, and `annotate` renders both into that declaration's summary block as
`Additional space` and `Output space`. Additional space covers the logical call frame and working storage,
excluding inputs and the result. Output space covers the returned scalar. Both are `Θ(1)`.
Use `explain` to see the evidence. Missing measures mean the storage cost is unknown, and no field is rendered
for them.

This rule covers non-generic functions without receivers or variadic parameters. It accepts zero or more
fixed-width scalar inputs, one unnamed scalar result and straight-line local scalar operations ending in
an explicit return. A function can consist of the return alone. Calls, loops and branches fall outside
this rule. The estimates describe logical storage. They do not predict heap allocation, stack bytes
or garbage collection.

**Total space for the canonical slice sum.** The supported function takes one `[]int`, initializes
a local to zero, adds each value to that local in one range loop and returns the resulting `int`.
A single accumulator and one element at a time suffice, so working storage stays constant.
Counting the existing `n` input elements once gives `Θ(1 + n)` total logical space. An empty or nil
slice still needs the fixed working storage and result. The estimate excludes unused capacity
and makes no claim about runtime allocations.

**Cumulative allocation for a slice clone.** Save this example as `clone.go`.

```go
package demo

// Clone copies values into a fresh slice.
func Clone(values []int) []int {
    out := make([]int, len(values))
    copy(out, values)
    return out
}
```

The result contains `n` elements. The call to `make` allocates storage for those elements once,
and `copy` fills it. Output space and cumulative allocation describe the same backing storage.
Adding them would count it twice. An empty input produces zero output elements while the call
frame and slice descriptors still take constant space.

A sibling file could shadow any of the three built-ins. The space estimates assume the built-ins
are available and the allocation succeeds. Time and total space remain unknown. The following
excerpt comes from `gobigo analyze clone.go`.

```text
clone.go
  func Clone, line 4: unknown
    Clone is not a supported constant-time function: out holds storage that is not
    fixed-width; call to make is not a supported operation; the cost of a call belongs
    to its callee, which this analysis does not read; call to copy is not a supported
    operation; the cost of a call belongs to its callee, which this analysis does not
    read; and 1 more unsupported parts
    size: n = len(values), measured over one invocation of the declaration
    additional space: Θ(1) (conditional) per invocation
    output space: Θ(n) (conditional) per invocation
    cumulative allocation: Θ(n) (conditional) per invocation
    conditional on:
        make, len and copy resolve to the built-ins
        allocation succeeds
```

The [generated summary](docs/annotations.md#76-slice-allocation-and-copying) includes the input size,
all three conditional measures and both assumptions. It leaves time unknown and omits total space.

The estimate describes logical backing elements. It does not predict heap bytes, spare capacity, or garbage
collection.

**Conditional storage for the frequency map.** Save this example as `pairs.go`.

```go
package demo

// CountEqualPairs counts the equal pairs in values.
func CountEqualPairs(values []int) int {
    seen := make(map[int]int)
    count := 0
    for _, v := range values {
        count += seen[v]
        seen[v]++
    }
    return count
}
```

The map holds one logical entry per distinct value, and duplicates update an existing entry, so the peak is
`Θ(1 + d)` additional space, where `d` counts the distinct input values and stays between zero and the input
length. The one returned counter is `Θ(1)` output space. An empty input leaves the constant frame, map header
and counter alone. The estimate needs no uniform hashing assumption and says nothing about hashing cost. Time
remains unknown. The following is the real output of `gobigo analyze pairs.go`.

```text
Note: Bounds are inclusive: per invocation of a function or closure, and per execution
      of a statement or expression. Files are checked in isolation, so uncovered work
      stays unknown.
pairs.go
  func CountEqualPairs, line 4: unknown
    CountEqualPairs is not a supported constant-time function: seen holds storage that
    is not fixed-width; call to make is not a supported operation; the cost of a call
    belongs to its callee, which this analysis does not read; the inclusive cost of a
    range loop is not composed
    size: d = number of distinct values in values, 0 <= d <= len(values), measured over
          one invocation of the declaration
    additional space: Θ(1 + d) (conditional) per invocation
    output space: Θ(1) (conditional) per invocation
    conditional on:
        make resolves to the built-in
        allocation succeeds
```

The [generated summary](docs/annotations.md#77-map-based-optimization-and-time-space-trade-off)
lists the size, both measures and their shared assumptions.

**Working space for an allocation lifetime.** Save this example as `lifetime.go`.

```go
package demo

// Copied counts how many elements the loop copied into a throwaway buffer.
func Copied(rounds, values []int) int {
    total := 0
    for range rounds {
        tmp := make([]int, len(values))
        total += copy(tmp, values)
    }
    return total
}
```

Let `n = len(rounds)` and `m = len(values)`. Each iteration copies `m` elements into a fresh buffer.
Only the integer returned by `copy` reaches the accumulator. No reference to the buffer survives
the iteration, so the peak includes at most one buffer.

Working space is `Θ(1 + min(1, n)·m)`. The frame contributes constant space even when `rounds` is
empty. Cumulative allocation counts all `n` buffers over the invocation, or `Θ(n·m)` elements.
The returned counter takes `Θ(1)` space.

A sibling file could shadow any of the three built-ins, so the estimates assume they are available and that
the allocation succeeds. Time and total space remain unknown. The following excerpt comes from
`gobigo analyze lifetime.go`.

```text
lifetime.go
  func Copied, line 4: unknown
    Copied is not a supported constant-time function: the inclusive cost of a range loop
    is not composed
    size: n = len(rounds) and m = len(values), measured over one invocation of the
          declaration
    additional space: Θ(1 + min(1, n)·m) (conditional) per invocation
    output space: Θ(1) (conditional) per invocation
    cumulative allocation: Θ(n·m) (conditional) per invocation
    conditional on:
        make, len and copy resolve to the built-ins
        allocation succeeds
```

`explain` adds the evidence behind the three measures, each stated in the letters the proof assigned to the two
lengths. Those are the first two of `n`, `m`, `p` and `q` that name neither parameter, so a declaration whose
parameters are already named `n` and `m` states its sizes in `p` and `q` instead.

These estimates describe logical reachability. They exclude heap bytes, spare capacity and the timing
of garbage collection. The [generated summary](docs/annotations.md#76-slice-allocation-and-copying)
includes both size definitions, all three conditional measures and both assumptions. It leaves time unknown and
omits total space.

**A loop's body count is a frequency, not a bound.** The first increment of loop analysis counts exactly how many
times the body of a bounded range loop is entered per entry into that loop, and `explain` states it under `body
entries`. A range statement is reported as the statement it is; the count is an optional extra fact on that result,
never a separate kind of target.

**A body statement's cumulative work is a separate optional fact too.** Where a loop's time is proved, each direct
statement of its body carries `Result.Cumulative` — the loop's physical line, the kind of loop that holds it, the
scope of one entry into it, the very dimension the loop's count and bound carry, the relation and growth it adds up
to, the number of runs, and the evidence — which `explain` renders under `cumulative work`. The growth and the
count are separate facts and a record carries both. It is not a `Bound`: it is a total over one entry and never an
inclusive time, so it cannot be read as one or compared with a per-invocation budget.

For a guarded increment, the `if` records `n` evaluations and `Θ(n)` cumulative work. The increment
records a count of `0 to n` and an upper bound of `O(n)`. The range body must be a single `if` without
an initializer or `else`. Compare the fresh signed integer range value with literal `0` using
`==`, `!=`, `<`, `<=`, `>` or `>=`. The only guarded statement must increment a local integer
counter declared before the loop.

The straight-line range rule requires a direct statement in a non-generic
function declaration or method, over that declaration's own slice parameter of fixed-width scalar elements, with a
header that declares fresh iteration variables, and every statement of the body on an allowlist of straight-line
fixed-width scalar operations that complete. That rule excludes a loop inside a function literal, a
conditional, a nested block, or another loop; a generic function or a method with a generic receiver, the pointer form
included — `func (b *Box[T])` is unwrapped to the type it points at and judged on that type's own type parameters, while
`func (p *Plain)` is admitted; a header that
assigns to existing storage; a body that could end early, block, panic, or divide — a `return`, `break`, `continue`,
`goto`, a call, a `defer`, a `go`, an index, a dereference, division, a remainder, a shift; a store into the loop's own
iteration variables or into storage the declaration does not own; a range over an array, a pointer, a map, a string,
a channel, an integer, a function, or a type parameter; a slice whose elements are not fixed-width scalars, such as
`[]string` or `[]any`; a ranged expression that is a local, a field, a package-level slice, a call result, or a
shadowed name; and any declaration the checker reported a problem anywhere in, which is refused for that declaration
alone while the file's other declarations are reasoned about on their own.

The size is the length the slice held at range entry, so a nil or empty slice gives zero, and it is the parameter's
length rather than a `len` call in the source, a value at function entry, or a cumulative cost. It is stated in the
symbol `n` unless the ranged parameter is itself named `n`, in which case it is stated in `m` and the definition is
`m = len(n)` — one letter never names two quantities at once. The symbol is carried on the count as its own fact and
is the same one the definition, the evidence, and the rendered sentence all use. Every match is made through
`go/types` object and type identity, never by name or by position arithmetic on rendered source. The count never
becomes a bound on its own: no bound is multiplied by it. Where the loop qualifies for the linear proof — exactly one
direct, fully proved range whose body statements each carry an established, unconditional `Θ(1)` bound with real
evidence — the loop's inclusive time is proved `Θ(1 + n)` per entry into it, and the enclosing declaration lifts that
bound under a narrow composition; everywhere else the count stands alone, and the loop's time and the enclosing
declaration's bound stay unknown. The analyzer's `Result.Trips` carries the count as a typed record — its scope, its
input dimension, its certainty, and its evidence — so a consumer reads the fact without reparsing prose.

**Two exact counts of an integer-halving loop are a third optional fact.** The canonical loop `for n > 1 { n /= 2 }`
— or the same loop written `n = n / 2` — carries `Result.Halving`: exactly `⌊log₂ N⌋` body executions and exactly
`⌊log₂ N⌋ + 1` condition evaluations per entry into it, which `explain` renders under `halving counts`. The guard is
evaluated once before every body entry and once more when it fails, so the two differ by one and both are worth
stating. n is the value that declaration's own fixed-width integer parameter held when the loop was entered — a
statement before the loop may already have changed it — and `N = max(1, n)` is that value clamped from below at one,
a mathematical definition and not a call, a floating-point logarithm, or anything this tool evaluates. N equals the
entry value when it is at least one. For zero or negative inputs, N is one. Every input at or below one gives zero
iterations and one guard evaluation, because `⌊log₂ 1⌋` is zero. The symbol is `N` unless the parameter is itself
named `N`, in which case it is `M`.

The rule is narrow. The loop must be a direct statement of one non-generic function declaration's or method's own
body, with no init or post clause, exactly one body statement — the halving — and no other work or control transfer.
Every reference to the parameter, in the guard and in the body, is matched through `go/types` object identity with a
parameter that declaration declares, so a local, a field, a package-level variable, a receiver, a call result, a
selector, a shadowed name, and a non-integer type are all refused. Ordinary signed and unsigned widths and a named
integer type are admitted, and a normal pointer receiver is: `func (b *Box[T])` is refused as a generic receiver
exactly as `func (b Box[T])` is, while `func (p *Plain)` is admitted. A generic declaration, a loop inside a function
literal, another loop, a conditional, or a label, and a declaration the checker reported a problem anywhere in all
state no counts. A short declaration `n := n / 2` is not a halving of the parameter the guard tests, and a shift, a
different literal, or a reversed comparison is a different loop.

Time is proved separately from the counts, and no time claim follows from either count on its own. Where the guard
comparison and the one halving step each carry an established unconditional `Θ(1)` bound with real evidence and no
assumption, the loop's inclusive time is proved `Θ(1 + log₂ N)` per execution: one fixed setup, then one condition
evaluation and one halving step per body entry, at unit cost for fixed-width integer operations, so the growth is in
the numeric value the parameter holds and not in the length of an encoding of it. A loop whose body the rules cannot
cost keeps its counts and stays unknown. The enclosing declaration lifts the same bound only in the narrow shape the
lift is sound for: the loop is the body's first statement, so nothing before it can have changed the parameter the
size is the value of, and the one statement that may follow it is an ordinary return of the same parameter or an
integer literal. A preceding reassignment, a return before the loop, a second loop beside it, a mixed body, a function
literal, or a declaration the checker reported a problem in keeps the declaration at whatever the ordinary composition
reports, and `check --max-time=constant` over a declaration holding nothing but such a loop whose proof does not hold
is inconclusive rather than a verdict; over the proved shape it is a proven exceedance of the constant budget. The
counts live in `Result.Halving` as a typed record — scope, dimension, both formulas, certainty, and evidence — and the
time proof rests on the same established facts, the loop's own dimension and the cost of its two operations. Nothing
parses rendered output.

For a proved halving loop, `Result.Cumulative` records the exact count separately from the time bound for each
operation. Both cost `Θ(1)` each time they run. The figures cover one entry into the loop and exclude setup.

| Operation | Exact count | Cumulative time |
| --- | --- | --- |
| Assignment | `⌊log₂ N⌋` | `Θ(log₂ N)` |
| Comparison | `⌊log₂ N⌋ + 1` | `Θ(1 + log₂ N)` |

The assignment's annotation includes `Cumulative time` and `Executions`. The comparison's cumulative time
appears only in `explain`. Neither total adds cost to the loop or its enclosing declaration.

**Nested slice ranges.** For an outer slice of length `n` and an inner slice of length `m`, the inner loop
is entered `n` times. Its body runs `m` times per entry and `n·m` times in total. The outer statement carries
`Result.NestedRanges` with both dimensions measured at outer entry. The first two symbols in `n, m, p, q`
that differ from both parameter names identify these dimensions.

When every direct statement of the inner body has an unconditional `Θ(1)` bound, each inner traversal
costs `Θ(1 + m)`. Even an empty body still incurs range control for all `m` iterations. Including outer
setup and the `n` traversals gives `Θ(1 + n·(m + 1))`. The two sizes may differ.

That same proof reports the inner range's own time and count, in the pair's symbol rather than the one a
single range picks. The inner statement carries `Θ(1 + m)` and `Iterations: m (per outer iteration)`, with
its size measured at outer range entry. The same proof records each direct inner body statement's cumulative
work, `Θ(n·m)` over one entry into the outer range, with the exact count `n·m`. A pair the proof refuses
leaves the inner range unknown, and no cumulative record belongs to it.

The outer range must appear directly in a non-generic function or method. Its only body statement must be a
range over a different slice parameter. Both slices must have fixed-width scalar elements. Iteration variables
must be fresh or omitted. The inner body must complete without changing either slice or writing to iteration
variables. Calls, indexing, division, early exits and branches fall outside this rule. The function
inherits the bound only if surrounding statements are straight-line, constant-time scalar operations
that touch neither slice. Reassigning either slice before the loop prevents a function-wide proof.
The loop still has a local bound based on the lengths at outer entry.
See [the annotation specification](docs/annotations.md) for details.

**The single-file model is stated once, and its consequences at the file.** Every report opens with the model that
bounds it: bounds are inclusive, per invocation of a function or closure and per execution of a statement or
expression, and files are checked in isolation. What that could not establish for a particular file — the imports it
declares and the type problems the checker reported — is reported at that file, which is what distinguishes an
analysis that succeeded with limited evidence from one that failed. The first is a successful run; the second, and
any invalid invocation, invalid target, or output write failure, exits 1.

**`analyze` summarizes checker diagnostics; `explain` lists them.** Checking a file in isolation makes the type
checker report a diagnostic for operations whose cost depends on code it cannot read, so a large file — or a whole
project — can carry thousands of them, and repeating each one buries the summaries that answer the question the
command was asked. `analyze` therefore states how many the checker reported for the file, gives the first as an
example with its physical position, and, when more remain, points at `gobigo explain` for the full list; the count
comes from the checker's own report, not from parsing its prose, and a single diagnostic is reported on its own
without the hint. `explain` keeps the complete list. Import limitations and per-result conditions are stated as
before by both commands, and no diagnostic is dropped by either.

**Display is safe by construction.** Filenames, targets, import paths, and diagnostics can carry text the file system
or the source supplied, so every control character — C0, DEL, and the C1 range — and every invalid UTF-8 byte is
rendered visibly rather than passed through, escaped once on the way out, and a report is a deterministic function of
its inputs: no time, environment, or random data appears in it.

#### An actual report

This is the real output of `gobigo analyze` over a function that reads a slice length, guards the empty case, and
returns a column count. The declaration is unknown because of the branch, and the report says exactly why:

```text
Note: Bounds are inclusive: per invocation of a function or closure, and per execution
      of a statement or expression. Files are checked in isolation, so uncovered work
      stays unknown.
width.go
  func Width, line 5: unknown
    Width is not a supported constant-time function: conditional execution is not
    supported; how many times a branch runs depends on the condition's value, which this
    analysis does not evaluate
```

The same file under `gobigo explain` keeps that result and adds the work inside it. The branch is still unknown, but
the comparison inside its condition, the supported declaration and returns, and the `len` it depends on are each
reported on their own, with the evidence and the assumption behind the conditional bound:

```text
  func Width, line 5: unknown
    Width is not a supported constant-time function: conditional execution is not
    supported; how many times a branch runs depends on the condition's value, which this
    analysis does not evaluate
    statement, line 6:2: Θ(1) (conditional)
      short declaration of supported scalar values
      because: every initializer is a supported fixed-width scalar operation
      conditional on: the predeclared name is not shadowed by a declaration in another
                      file of the same package, which this analysis cannot read
    expression, line 6:7: Θ(1) (conditional)
      len of a slice, conditional on the predeclared built-in not being shadowed
      elsewhere in the package
      because: len resolved to the predeclared built-in by the checker
      conditional on: the predeclared name is not shadowed by a declaration in another
                      file of the same package, which this analysis cannot read
    statement, line 7:2: unknown
      conditional execution is not supported; how many times a branch runs depends on
      the condition's value, which this analysis does not evaluate
    expression, line 7:5: Θ(1)
      comparison of fixed-width scalar values
      because: comparison of two resolved fixed-width scalars
    statement, line 8:3: Θ(1)
      return of supported scalar values
      because: every returned expression is a supported fixed-width scalar operation
    statement, line 10:2: Θ(1)
      return of supported scalar values
      because: every returned expression is a supported fixed-width scalar operation
    expression, line 10:9: Θ(1)
      fixed-width scalar arithmetic
      because: arithmetic on two resolved fixed-width scalars of the same class
```

Neither run touched the file.

Save this example as `twice.go`.

```go
package demo

// Twice doubles a scalar.
func Twice(x int) int {
    y := x + x
    return y
}
```

The declaration in `gobigo analyze twice.go` shows the two storage measures separately.

```text
twice.go
  func Twice, line 4: Θ(1)
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
```

Running `gobigo annotate twice.go` adds both measures to the function summary.
The following output uses spaces for indentation. See [field order](docs/annotations.md#28-label-vocabulary-and-canonical-order).

```go
package demo

// gobigo:begin
// gobigo| Function: Twice
// gobigo| Time: Θ(1)
// gobigo| Additional space: Θ(1)
// gobigo| Output space: Θ(1)
// gobigo:end:sep

// Twice doubles a scalar.
func Twice(x int) int {
    // gobigo Time: Θ(1)
    y := x + x
    // gobigo Time: Θ(1)
    return y
}
```

Running `gobigo strip twice.go` restores the original file. When no storage proof applies, the summary
retains the time field alone or with other supported time information.

And this is the real `gobigo explain` output for the canonical sum, where the loop qualifies for the linear proof and
the declaration lifts it:

```text
  func Sum, line 4: Θ(1 + n)
    the body holds exactly one range loop, whose inclusive cost is Θ(1 + n) per entry
    into it; every other direct statement is a constant-time straight-line operation,
    nothing in the body can skip the loop or change the length it counts, so the
    inclusive cost per invocation is Θ(1 + n) where n = len(values)
    size: n = len(values), measured over one invocation of the declaration
    because:
        the body holds exactly one range loop and the rules proved that loop's inclusive
        cost linear, so it accounts for the whole of the growth in the bound
        every other direct statement of the body is a straight-line fixed-width scalar
        operation with an established unconditional Θ(1) bound and real evidence, so
        each adds a constant per invocation
        the loop is a direct statement of the body reached without any branch, return,
        call, or control transfer, so no invocation skips it and no invocation enters it
        twice
        no statement outside the loop reads or writes the slice parameter the loop
        ranges over, so the length that parameter held at function entry is the length n
        counted at range entry, and values is that same parameter
        the checker reported no problem anywhere in the declaration, so its evidence is
        complete rather than partly missing
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
    total space: Θ(1 + n) per invocation
    space evidence:
        a fixed logical call frame plus fixed-width locals, excluding inputs and results
        one fixed-width scalar returned
        the n input elements count once alongside constant working and output space
    statement, line 5:2: Θ(1)
      short declaration of supported scalar values
      because: every initializer is a supported fixed-width scalar operation
    statement, line 6:2: Θ(1 + n)
      the inclusive cost per entry into this loop is Θ(1 + n): one fixed setup, n range
      control steps, and one Θ(1) body entry per step, where n is the length the ranged
      slice held at range entry
      size: n = len(values), measured over one execution of the target
      body entries: exactly n per entry into this loop, where n = len(values) is the
                    length the slice held at range entry, and a nil or empty slice gives
                    zero
      because:
          the exact body count is established for this very loop, so it enters its body
          exactly n times per entry into it and zero times over a nil or empty slice
          every statement of the body carries an established unconditional Θ(1) bound
          with real evidence and no assumption, so each of those entries costs a fixed
          number of machine steps
          the loop's setup is one fixed number of steps performed once per entry into
          the loop, and it is counted even when the slice is empty, which is what the 1
          in the bound is
          range control costs one fixed number of steps per body entry in the
          source-level abstract model, so the n control steps and the n body entries are
          the size in the bound
    statement, line 7:3: Θ(1)
      simple assignment of supported scalar values
      cumulative work: Θ(n) over one entry into the enclosing range loop, the range
                       statement at line 6: this statement costs Θ(1) per execution and
                       executes exactly n times per entry into that loop, where n =
                       len(values) is the length the slice held at range entry, so at a
                       zero size it executes zero times and performs zero cumulative
                       work
      because:
          every right-hand side is a supported fixed-width scalar operation
          every destination is storage of a fixed width
    statement, line 9:2: Θ(1)
      return of supported scalar values
      because: every returned expression is a supported fixed-width scalar operation
```

Every time claim here names its size and its scope: the declaration's bound is measured over one invocation of it,
the loop's over one entry into the loop, and both state that n is `len(values)` at the relevant moment. The `body
entries` line remains a frequency separate from the bound — it says exactly how many times the body is entered per
entry into the loop, and a nil or empty slice gives zero — and the bound composes it only because the proof is
complete: exactly one direct range loop whose body statements each carry an established, unconditional `Θ(1)` bound
with real evidence.

The body statement carries a third fact, `cumulative work`: `Θ(n)` over one entry into the loop that holds it, which
the report names by its own physical line. It is that statement's `Θ(1)` per execution taken over the count of one
entry, so a zero-length slice executes it zero times and performs zero work, and it is neither the statement's bound
nor a part of the loop's or the declaration's — nothing is summed into either twice. It says nothing about how many
times the enclosing invocation reaches the loop, which is a question this analysis does not answer. No other result
here carries one: not the declaration, not the loop, not the statements outside the body.

The declaration carries three storage measures and no other target here does. Additional and output space are the
two constants, and total space counts the `n` input elements once beside them, stated in the size and symbol the
bound above already names.

And this is the real `gobigo explain` output for one halving loop, whose shape the proof and its narrow lift are
stated for: the loop is the declaration's first statement and the closing return hands back the same parameter, so
the declaration and the loop both report the proved logarithmic bound, the loop's line carries the two exact counts
beside it, and the loop's two operations each carry the work they perform over one entry into it:

```go
// Halve divides n by two while n is greater than one.
func Halve(n int) int {
    for n > 1 {
        n /= 2
    }
    return n
}
```

```text
  func Halve, line 4: Θ(1 + log₂ N)
    the body holds one halving loop, which is its first statement, whose inclusive cost
    is Θ(1 + log₂ N) per entry into it; the optional closing return hands back the
    same parameter or an integer literal, nothing can change the input before the loop
    is reached, so the inclusive cost per invocation is Θ(1 + log₂ N) where N =
    max(1, n)
    size: N = max(1, n), measured over one invocation of the declaration
    because:
        the body holds exactly one loop and the rules proved that loop's inclusive cost
        logarithmic, so it accounts for the whole of the growth in the bound
        the loop is the body's first statement, so nothing before it can have changed
        the parameter the size is the value of, and the value at function entry is the
        value at loop entry
        every direct statement after the loop is the optional closing return over the
        same parameter or a literal, so no other statement performs work the loop's
        bound does not already cover and no invocation ends before the loop or enters it
        twice
        the checker reported no problem anywhere in the declaration, so its evidence is
        complete rather than partly missing
        unit cost is assumed for fixed-width integer operations, so the growth is in the
        numeric value the parameter holds and not in the length of an encoding of it,
        and a particular fixed-width Go type's range is finite
    statement, line 5:2: Θ(1 + log₂ N)
      the inclusive cost of this halving loop is Θ(1 + log₂ N): one fixed setup, then
      one condition evaluation and one halving step per body entry, both at unit cost,
      where N = max(1, n)
      size: N = max(1, n), measured over one execution of the target
      halving counts: exactly ⌊log₂ N⌋ body executions and exactly ⌊log₂ N⌋
                      + 1 condition evaluations per entry into this loop, where N =
                      max(1, n) is the mathematical maximum of one and the value the
                      integer parameter n held at loop entry, which a statement before
                      the loop may already have changed, so a value at or below one
                      enters the body zero times and evaluates the condition once;
                      neither count is a bound or a time claim
      because:
          the loop performs ⌊log₂ N⌋ halvings and ⌊log₂ N⌋ + 1 comparisons
          per entry into it, the last comparison failing and ending the loop
          the condition is one comparison of that declaration's own fixed-width integer
          parameter against the integer literal 1, and the one body statement is the
          halving of that same parameter by the integer literal 2, and each carries an
          established unconditional Θ(1) bound with real evidence and no assumption
          each comparison and each division is constant time under the unit-cost integer
          model, so the bound is one unit per comparison and one unit per halving summed
          over those two counts, plus the loop's fixed setup
          at a size of one the body is never entered, the single comparison is evaluated
          once and fails, and that one guard is what the 1 in the bound counts
          growth is measured in the numeric value the parameter held at entry, not in
          the length of an encoding of it and not in the machine time of the operations,
          and the width of the Go type limits the values that parameter can hold
    expression, line 5:6: Θ(1)
      comparison of fixed-width scalar values
      cumulative work: Θ(1 + log₂ N) over one entry into the enclosing halving loop
                       at line 5, where N = max(1, n) at entry. This comparison costs
                       Θ(1) per evaluation and runs exactly ⌊log₂ N⌋ + 1 times
                       including the final failed test. It runs once when n starts at
                       one or below.
      because: comparison of two resolved fixed-width scalars
    statement, line 6:3: Θ(1)
      simple assignment of supported scalar values
      cumulative work: Θ(log₂ N) over one entry into the enclosing halving loop at
                       line 5, where N = max(1, n) at entry. This assignment costs Θ(1)
                       per execution and runs exactly ⌊log₂ N⌋ times. It does no
                       work when n starts at one or below.
      because:
          every right-hand side is a supported fixed-width scalar operation
          every destination is storage of a fixed width
    statement, line 8:2: Θ(1)
      return of supported scalar values
      because: every returned expression is a supported fixed-width scalar operation
```

Here the loop starts with the argument passed to `Halve`, so the loop and the function share one input size.
A preceding reassignment or a second loop can prevent a function-wide proof while leaving the local proof intact.

For `Halve(8)`, the assignment takes `n` from 8 to 4 to 2 to 1. The fourth comparison ends the loop. For
`Halve(1)`, only that final comparison runs. This is why the two `cumulative work` lines differ.

For this example, save the function in `pairs.go` after `package demo` and a blank line.
The first excerpt shows the function bound from `gobigo analyze pairs.go`.

```go
func Pairs(xs, ys []int) int {
    total := 0
    for _, x := range xs {
        for _, y := range ys {
            total += x + y
        }
    }
    return total
}
```

```text
  func Pairs, line 3: Θ(1 + n·(m + 1))
    size: n = len(xs) and m = len(ys), measured over one invocation of the declaration
```

`gobigo explain pairs.go` also shows how often the inner loop runs. Here is the full outer statement entry.

```text
    statement, line 5:2: Θ(1 + n·(m + 1))
      the inclusive cost per entry into the outer range includes setup and n inner
      traversals of Θ(1 + m) each
      size: n = len(xs) and m = len(ys), measured over one execution of the target
      nested counts: At outer entry n = len(xs) and m = len(ys). The inner range at line
                     6 is entered n times per entry into this loop. Its body runs
                     exactly m times per entry and n·m times in total. An empty outer
                     slice gives zero inner entries. An empty inner slice gives n
                     entries and zero body executions. These counts alone establish no
                     time bound.
      because:
          each direct inner statement has an unconditional Θ(1) cost per execution
          each inner traversal pays for setup and m range steps, even with an empty body
          the outer range pays for setup and enters the inner range n times
```

The same proof gives the inner range its own entry.

```text
    statement, line 6:3: Θ(1 + m)
      the inclusive cost per outer iteration of the inner range is Θ(1 + m): one fixed
      setup and m range control steps, where m is the length the inner slice held at
      outer range entry
      size: m = len(ys), measured over one execution of the target
      body entries: exactly m per outer iteration, where m = len(ys) is the length the
                    slice held at outer range entry, and a nil or empty slice gives zero
```

The body statement carries the pair's cumulative work over one entry into the outer range.

```text
    statement, line 7:4: Θ(1)
      simple assignment of supported scalar values
      cumulative work: Θ(n·m) over one entry into the outer range at line 5. At outer
                       entry n = len(xs) and m = len(ys). This statement runs exactly
                       n·m times at Θ(1) per execution. If either slice is empty it
                       runs zero times. Outer setup still applies.
```

For lengths 3 and 5, the inner range runs three times and its body runs fifteen times. If the second slice is
empty, the range still runs three times and the body never executes, and the bound is `Θ(1 + n)`.

The indexed product multiplies every element of `a` by every element of `b`. Its counts assume that
`len` resolves to the built-in function. Save this example in `products.go` after `package demo` and a blank line.

```go
func Products(a, b []int) int {
    total := 0
    for i := 0; i < len(a); i++ {
        for j := 0; j < len(b); j++ {
            total += a[i] * b[j]
        }
    }
    return total
}
```

The declaration in `gobigo analyze products.go` shows the conditional bound.

```text
  func Products, line 3: Θ(1 + n·(m + 1)) (conditional)
```

The outer loop in `gobigo explain products.go` shows the counts.

```text
    statement, line 5:2: Θ(1 + n·(m + 1)) (conditional)
      The outer loop pays for setup once and starts n inner traversals. Each checks its
      guard m + 1 times.
      size: n = len(a) and m = len(b), measured over one execution of the target
      indexed counts: Assuming built-in len, the outer loop runs n iterations and checks
                      its guard n + 1 times. Per outer iteration, the inner loop at line
                      6 runs m iterations and checks its guard m + 1 times. The body
                      runs n·m times in total. An empty outer slice skips all inner
                      checks.
```

For lengths 3 and 5, the outer guard runs four times. Each of the three inner traversals checks its
guard six times, for fifteen products in total. If `a` is empty, the outer guard runs once and the inner
loop never starts. If only `b` is empty, each outer iteration still checks the inner guard once, so the
pair costs `Θ(1 + n)` even though it computes no products.

For this example, save the function in `positive.go` after `package demo` and a blank line.
The first excerpt shows the function bound from `gobigo analyze positive.go`.

```go
func CountPositive(values []int) int {
    count := 0
    for _, v := range values {
        if v > 0 {
            count++
        }
    }
    return count
}
```

```text
  func CountPositive, line 3: Θ(1 + n)
    size: n = len(values), measured over one invocation of the declaration
```

The following excerpts from `gobigo explain positive.go` show the condition and its guarded increment.

```text
    statement, line 6:3: Θ(1)
      one comparison and at most one increment, each costing Θ(1)
      cumulative work: Θ(n) over one entry into the enclosing range loop at line 5. The
                       condition runs exactly n times, once per element, where n =
                       len(values) at range entry. Empty input gives zero evaluations.
```

```text
    statement, line 7:4: Θ(1)
      ++ updates one fixed-width scalar value
      cumulative work: O(n) over one entry into the enclosing range loop at line 5. The
                       increment runs 0 to n times depending on the values, where n =
                       len(values) at range entry. Empty input gives zero increments.
```

For `[-2, 0, 5, 1, -7]` the condition runs five times and the increment runs twice. For an empty slice
both counts are zero. The constant budget check uses the function's `Θ(1 + n)` bound, so it reports
an exceedance even though the increment can run zero times.

A file the checker reports two problems in shows the two presentations at the file. This is the real end of the
`analyze` report for one:

```text
  analyzed with limitations:
    2 type errors reported: line 5, column 9: type error reported for this operation;
                            its cost is not classified
      Use gobigo explain for the full list.
```

and the same lines from `explain`, which reports every diagnostic instead:

```text
  analyzed with limitations:
    type errors:
        line 5, column 9: type error reported for this operation; its cost is not
        classified
        line 10, column 9: type error reported for this operation; its cost is not
        classified
```

### Public complexity budget checks

Milestone M1.6 part 1 adds `gobigo check [--max-time=constant] TARGET...`. It reuses the read-only commands' target
selection, source loading, syntax discovery, and single-file analysis, and evaluates the named declarations against one
explicitly selected budget. The comparison lives in `internal/complexityqa`, which classifies nothing and reads nothing:
it is a pure function of the budget and the declarations it is given, so the decision is separate from the rendering
around it. `check` writes nothing, builds nothing, executes nothing, resolves no dependency, and reads no file outside
the selected set.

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

#### An actual budget report

This is the real output of `gobigo check --max-time=constant` over the same file `gobigo analyze` reported on above.
The declaration is unknown because of the branch, and the report says exactly why rather than treating the missing
bound as a violation:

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

The proved logarithmic bound reaches the same verdict in the same way: over the halving declaration `explain`
reported on above, the finding names the declaration, the bound `Θ(1 + log₂ N)`, the size N and the definition that
states it, and the run exits 2:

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

#### Excluding expensive but necessary work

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

### Public annotation and strip commands

Milestone M1.5 part 2 adds `gobigo annotate TARGET...` and `gobigo strip TARGET...`. They use the same target
selection, source loading, ownership rules, placement planner, preview renderer, and atomic writeback as the internal
workflow. `annotate` calls `annotationplan.Plan` on each clean snapshot and passes the resulting requests to
`workflow.Annotate`; `strip` calls `workflow.Strip` and performs no analysis.

Preview first. `--dry-run` prints only the concatenated unified diffs produced by `internal/preview` to standard
output, in the same deterministic order used for per-file status on standard error. A dry run calls no writeback,
creates no file, and prints nothing for an unchanged file. Without `--dry-run`, standard output is unused and the
human-readable report remains on standard error. Both modes report the same status; only the wording of the outcome
differs.

Each file gets one outcome: `would change` or `changed`, `unchanged`, `skipped`, `conflict`, or `failed`. The report
includes ownership classes and positions, physical parse errors, placement skips, expression omissions, and the
analysis summary: the exact per-certainty counts, up to two distinct unknown reasons as examples with their lines and
the count of the rest with a pointer to `gobigo explain`, every distinct conditional assumption, the import
limitation, and the checker's type-error count with its first diagnostic. The single-file model note is stated once
per invocation rather than per file, and the generic analyzer limitation text is not repeated for every file. Unknown
results are rendered as unknown, never as a bound. Intentional policy skips and limited analysis are successful
outcomes; load, parse, plan, provider, publication, conflict, and output write failures are not. A failed file does
not roll back files published earlier in the same invocation.

Only the unknown reasons are bounded. Nothing else is capped or hidden: placement skips, malformed and near-miss
findings, expression omissions, file failures, conflicts, and the hard-link and position warnings are each reported
with their positions, including a position warning for a net-zero line-count change, and messages that repeat are
grouped into one entry carrying every line it applies to.

The write safety model is unchanged: only selected, eligible, non-symlink regular files are written; malformed or
protected regions are preserved; unchanged files keep their identity and modification time; and publication uses one
atomic rename with conflict detection. There is still no cross-process lock, so the conflict check narrows but does
not close the replacement window. Annotation changes can shift source positions even when the net line-count change is
zero, so the command warns on every `annotate` change. A file published over a hard-linked target also receives a
warning, because the rename replaces only the named directory entry and the target's other names still hold the
previous contents.

#### An actual annotation report

This is the real stderr of `gobigo annotate --dry-run` over one file holding an import, a branch, a `len` of a slice,
and a `len` of a string; stdout carried only the unified diff.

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
  unknown result at line 5: A is not a supported constant-time function: conditional
  execution is not supported; how many times a branch runs depends on the condition's
  value, which this analysis does not evaluate
  5 more unknown results not listed; use gobigo explain for the full list
  conditional assumptions: assumptions at line 6: the predeclared name is not shadowed
  by a declaration in another file of the same package, which this analysis cannot read
  imports were not loaded: 1 import; every operation that depends on one is unknown
  warning: annotation can shift source positions; debugger breakpoints, runtime.Caller,
  panic traces, profiler attribution, and coverage line numbers may move (net line-count
  change: +16 lines)
```

`annotate` marks unsupported time bounds as unknown. Scalar function summaries include additional
and output space. The slice sum also includes total space. The slice clone's summary includes the input
size and both assumptions alongside its three conditional measures.
Only the educational level adds frequency-map advice to the recognized
[equal-pair scan](#example). Other functions receive no such suggestion.
A proved linear range states its
`Iterations`, a recognized halving loop states its `Iterations` and `Evaluations`, and a direct statement of a
proved body states the `Executions` and `Cumulative time` of that one entry. A halving loop's comparison keeps its own
cumulative record for `explain` and never becomes a field. Use `gobigo explain` when the full statement and expression
evidence matters.

### Continuous integration

GitLab is the authoritative repository and GitHub is its public mirror. Both run the same three jobs in order.

1. **QA** runs `make qa` to check formatting, `go vet`, golangci-lint, Markdown lint, gosec, tests with race
   detection, and whitespace. If QA fails, the pipeline skips both remaining jobs.
2. **[Advisory self-check](#the-advisory-self-check-trial)** runs `make complexity-check`. The build waits for
   the report but can proceed even if the trial fails.
3. **Build** runs `make build` to compile `./bin/gobigo`. Both `--help` and `--version` must exit successfully.

CI installs the pinned QA tools with `make install-tools` before validating. `make qa` itself never installs tools or
modifies files. QA tool versions are defined once, in the Makefile, and both pipelines use those exact versions.

The CI toolchain is pinned to the exact patch version Go 1.27.4, with `GOTOOLCHAIN=local` so pipelines never switch
toolchains automatically. This is distinct from the minimum supported Go version: `go.mod` declares `go 1.27` as the
minimum, and the CI toolchain (1.27.4) satisfies it while matching the version used to verify development.

| Pipeline | Configuration | Triggers |
| --- | --- | --- |
| GitLab CI (authoritative) | `.gitlab-ci.yml` | Branch pushes, tag pushes, and merge requests; a duplicate branch pipeline is suppressed when a merge request is open for the same ref. |
| GitHub Actions (public mirror) | `.github/workflows/ci.yml` | Pushes to `main` (including commits mirrored from GitLab) and pull requests against `main`. |

Caching keeps pipelines fast without storing build output or Git validation artifacts: the Go module and build caches
are reused across runs (a persistent cache volume on GitLab; `actions/setup-go` caching on GitHub). Whitespace
validation uses throwaway index and object stores and is never cached. The badge above reports the GitHub mirror's
workflow status.

### Requirements

- Go 1.27 or newer. The module declares `go 1.27` as the minimum; development and both CI pipelines use the exact
  patch version 1.27.4.
- QA tooling, installed at the versions pinned in the Makefile and expected on your `PATH`:

```bash
make install-tools
```

| Tool | Version | Responsibility |
| --- | --- | --- |
| goldmark-lint | v0.6.3 | Markdown linting. |
| golangci-lint | v2.15.0 | Go linting. |
| gosec | v2.30.0 | Security scanning. |

### Building and running the CLI

Build the `gobigo` executable into `./bin`:

```bash
make build
./bin/gobigo --help
./bin/gobigo analyze ./internal/analysis
```

Development builds report version `dev`. Override the version at link time with:

```bash
make build VERSION=v0.1.0
```

Implemented commands:

| Command | Behavior |
| --- | --- |
| `gobigo` (no arguments) | Print help to standard output; exit status 0. |
| `gobigo --help`, `gobigo -h`, `gobigo help` | Print help to standard output; exit status 0. |
| `gobigo --version`, `gobigo -v`, `gobigo version` | Print the version to standard output; exit status 0. |
| `gobigo analyze TARGET...` | Report the time complexity of the named functions and methods; read-only; exit status 0, or 1 on an invalid invocation or target, a load, parse, or analysis failure, or an output write failure. |
| `gobigo explain TARGET...` | Show the evidence for each result, exact loop counts, and cumulative work for supported operations. Read-only, with the same exit statuses as `analyze`. |
| `gobigo check [--max-time=constant] TARGET...` | Report the named declarations and evaluate them against an explicitly selected budget; read-only; exit 0 on a pass, 2 on a proven budget violation, 3 when inconclusive, or 1 on an invalid invocation or target, an attempted exclusion that is not a valid directive, a load, parse, analysis, or output failure. |
| `gobigo annotate [--dry-run] [--detail=LEVEL] TARGET...` | Insert or refresh supported GoBigO annotations at `summary`, `blocks`, `statements` (default), `expressions`, or `educational` detail; dry-run diffs go to stdout and all status, including the model note, to stderr. |
| `gobigo strip [--dry-run] TARGET...` | Remove validated GoBigO-owned annotation units without analyzing; dry-run diffs go to stdout and all status to stderr. |
| `gobigo analyze -h`, `gobigo explain --help`, `gobigo check --help`, `gobigo annotate -h`, `gobigo strip --help` | Print that command's help to standard output; exit status 0. |

All five source commands accept Go files, directories, recursive patterns such as `./...`, and any overlapping mix of
them, resolved against the current directory; a standalone file needs no module or Git repository. `--` separates the
flags from the targets, so a file whose name begins with `-` can be named and the targets named before it are kept,
and an unknown flag is an error rather than a target. `annotate` and `strip` accept `--dry-run`, only `annotate`
accepts `--detail=LEVEL` or `--detail LEVEL`, and only `check` accepts `--max-time=constant`, whose value is that ASCII
token and not a mathematical expression. A missing target is a usage error, never an implicit current directory.
A symbolic link is never followed: naming one is a notice rather than a failure. A run whose only target was such a
link exits 0 with the notice and no report, except `check`, which evaluates nothing and reports inconclusive.
Read-only reports go to standard output; `annotate` and `strip` send
dry-run diffs to standard output and every summary, notice, diagnostic, warning, and skip to stderr. In a real write
run, stdout is unused.

Unknown commands, unknown flags, and extra arguments to `help` or `version` exit with status 1 and print an
actionable error to standard error. A failure writing help, version, a report, or a diagnostic also exits with
status 1. An analysis with limited evidence, an unchanged file, and an explained policy skip are successful outcomes.
`check` reports its own outcomes: 0 on a pass, 2 on a proven budget violation, and 3 when inconclusive. A failure —
an invalid invocation or target, an unreadable file, incomplete syntax, an attempted exclusion that is not a valid
directive, an analysis failure, or an output write failure — exits 1 and outranks every check outcome.

`check` is independent of the required QA workflow: `make qa` does not run it, and no pipeline gate depends on it.
The advisory self-check trial below is likewise opt-in and non-blocking.

### The advisory self-check trial

`make complexity-check` is an opt-in M1.6 trial that measures GoBigO in its own QA. It builds this revision's
`./cmd/gobigo` into a fresh private temporary directory, runs `gobigo check ./...` over the repository, and removes
that directory on every exit path. It writes nothing to the repository, depends on neither `./bin/gobigo` nor an
installed `gobigo`, needs no QA tool, and makes no network access. The build is isolated from the surrounding
environment: `GOTOOLCHAIN=local` pins the toolchain to the installed Go, `GOWORK=off` keeps a `go.work` from joining
the build, and `GOFLAGS=-mod=readonly` with `GOPROXY=off` keep the module store read-only and offline.

No budget is selected, so the run is a bare declaration inventory: it reports every named declaration with the bound
the analysis established for it, and it evaluates and enforces no policy. There is no fake `O(1)` budget standing in
for a real one, and a bare `check` never certifies a declaration — only a selected budget can.

The target prints the check's actual numeric status and what it means, then succeeds:

| Status | Meaning | Target result |
| --- | --- | --- |
| 0 | every evaluated declaration is within its selected budget | success, with the status printed |
| 2 | a declaration is proven to exceed its selected budget | success, with the status printed |
| 3 | inconclusive — no budget was applied, so nothing was evaluated and every inventoried declaration is inconclusive, which is what this trial produces | success, with the status printed |
| 1 | invalid invocation or target, an unreadable file, a parse or analysis failure, or a write failure | failure |
| any other | unexpected | failure |

Statuses 0, 2, and 3 are the outcomes `check` defines, so observing them is the point of the trial rather than a
defect. Status 1 and every other status mean the trial itself broke, and the target fails. The status is captured
from the command with an explicit `if` rather than a bare `cmd; status=$?`, so the target behaves the same whatever
the recipe shell's errexit setting is, and the status is then read from that variable — never from a pipeline, whose
status would be the last stage's.

One make behavior is worth knowing: make does not pass a failing recipe line's exit status through, so `make` reports
its own status 2 for any failure while printing `make: *** [complexity-check] Error 1`. A caller that must
distinguish the cases reads the labeled line the target prints, not make's exit status. Both CI jobs capture make's
status and print it.

After QA passes, both pipelines run the trial in a separate job before building. GitLab uses `allow_failure: true`
and GitHub uses `continue-on-error: true` so a trial failure leaves the build eligible to run. The step preserves
the exit status and prints the tail of the log on failure.

The full report covers thousands of declarations. Each job captures it in a temporary log and prints only the
coverage counts, status, limitations, and local reproduction command on success. The summary filter selects known
report lines. Both the summary and failure excerpt replace non-printable bytes with `?`, and each diagnostic gets
a fixed prefix so the runner cannot interpret it as a command. No artifact is stored.

Limitations of the trial as it stands:

- It selects no budget, so nothing is enforced and no declaration is certified. It cannot report a policy breach.
- The analyzer establishes constant-time bounds for only a small fraction of GoBigO's own declarations, so the
  inventory is mostly unknown bounds rather than a usable enforcement baseline.
- Evidence is single-file, so imports are not loaded and most bounds stay unknown.

To promote this from a trial to an enforced gate, the analyzer must first establish bounds for a meaningful share of
real declarations, the inconclusive share must fall to a level where a budget run is informative, and the outcome must
be measured on this repository over repeated runs. Cross-project adoption and enforcement are M7 work, not this trial.

Overhead is measured separately from the analysis output, which carries no clocks or per-run metadata. To measure the
cold cost, point `GOCACHE` at a fresh empty directory and time the target; to measure the warm cost, time it again in
the same subshell without clearing that directory:

```bash
(
  cache=$(mktemp -d)
  trap 'rm -rf "$cache"' EXIT
  export GOCACHE="$cache"
  time make complexity-check
  time make complexity-check
)
```

The first figure includes compiling the standard library and GoBigO into an empty cache; the second reuses them. Both
are hardware- and cache-dependent, so they describe the cost of running the trial on a given machine, and neither is
the target's own analysis cost alone. They are never a pass criterion: the target's exit status does not depend on
elapsed time, and no threshold is applied to it.

### Local quality assurance

Run `make help` for the available targets and `make qa` to validate the repository.
Whitespace validation covers staged, unstaged, and new nonignored files, so new files do not need to be staged
before QA. When preparing an approved commit, still run the final QA pass after staging.

| Target | Responsibility |
| --- | --- |
| `make install-tools` | Install the pinned QA tools (goldmark-lint, golangci-lint, gosec); explicit and opt-in. |
| `make qa` | Run all validation checks; validation-only, never modifies source files. |
| `make fmt` | Format Go sources (modifies files). |
| `make fmt-check` | Verify Go formatting without modifying files. |
| `make vet` | Run `go vet` static analysis. |
| `make lint-go` | Run golangci-lint. |
| `make lint` | Run golangci-lint and the Markdown linter. |
| `make security` | Run the gosec security scan. |
| `make test` | Run Go unit tests. |
| `make test-race` | Run Go tests with race detection. |
| `make test-cover` | Measure test coverage (writes `coverage.out`). |
| `make docs-lint` | Lint Markdown documents. |
| `make docs-fix-preview` | Preview suggested Markdown corrections without editing files. |
| `make whitespace-check` | Validate whitespace in staged, unstaged, and new nonignored files. |
| `make build` | Build the executable into `./bin`. |
| `make clean` | Remove generated build artifacts. |
| `make complexity-check` | Advisory opt-in trial: inventory this revision's own declarations with `check`. Not part of `qa`. |

`make qa` combines `fmt-check`, `vet`, `lint`, `security`, `test-race`, and `whitespace-check`; `lint` runs both
`lint-go` and `docs-lint`. `make whitespace-check` validates staged changes, unstaged changes, and new nonignored
files — including filenames containing spaces — against a throwaway index and object store (GIT_INDEX_FILE,
GIT_OBJECT_DIRECTORY, and GIT_ALTERNATE_OBJECT_DIRECTORIES), so it never modifies the repository index or object
database, never persists untracked file contents as Git objects, and never requires staging new files first.
QA is validation-only: it never formats, repairs, annotates, or otherwise modifies repository source files.
Use `make fmt` to format Go sources and `make docs-fix-preview` to preview suggested Markdown corrections
without editing files. `make complexity-check` is not one of its dependencies and is never run by it.

## Limitations

Static analysis cannot reliably determine the exact complexity of every arbitrary program. Recursion beyond the one
exact halving shape, data-dependent bounds, dynamic dispatch, concurrency, opaque calls, and memory lifetimes can make
a result conditional or impossible to establish with the available information.

Asymptotic complexity is also not a prediction of wall-clock performance. Compiler optimizations, runtime behavior,
hardware, constant factors, and workload characteristics affect actual performance.

GoBigO will expose these limitations rather than conceal them behind misleading precision.

## License

GoBigO is licensed under the Apache License, Version 2.0.
See [LICENSE](LICENSE) for details.

Copyright © 2026 Brian McGowan.
