# 7. Examples

[Annotation specification](../annotations.md) · [All documentation](../README.md)

These examples follow the [placement](safety.md#53-placement-rules) and
[ownership](lifecycle.md) rules. Sections [7.3](#73-linear-traversal-with-early-return-and-input-dependent-paths),
[7.5](#75-nested-loops-over-independent-input-collections) and
[7.7](#77-map-based-optimization-and-time-space-trade-off)
distinguish the supported search cases, loop counts and optimization guidance from
proposed output.
The cost model counts logical input size and treats fixed-width scalars as constant storage.

Code examples are rendered with four-space indentation for readability. Real Go source is conventionally
tab-indented, and the verification fixtures behind section [7.1](#71-round-trip-before-annotated-stripped) used
tabs; indentation is irrelevant to the
ownership grammar and to the byte model, which operate per line.

## 7.1 Round trip: before, annotated, stripped

**Before.** These are the original bytes, and what `strip` must restore exactly:

```go
package demo

// Sum adds every element of values and returns the total.
func Sum(values []int) int {
    total := 0
    for _, v := range values {
        total += v
    }
    return total
}
```

**Annotated** (`annotate --detail=statements`). The summary block sits above the documentation comment group,
followed by one generated separator line, per P3 and P12:

```go
package demo

// gobigo:begin
// gobigo| Function: Sum
// gobigo| Input size: n = len(values)
// gobigo| Time: Θ(1 + n)
// gobigo| Additional space: Θ(1)
// gobigo| Output space: Θ(1)
// gobigo| Total space: Θ(1 + n)
// gobigo:end:sep

// Sum adds every element of values and returns the total.
func Sum(values []int) int {
    // gobigo Time: Θ(1)
    total := 0
    // gobigo:begin
    // gobigo| Input size: n = len(values)
    // gobigo| Time: Θ(1 + n)
    // gobigo| Iterations: n (per execution)
    // gobigo:end
    for _, v := range values {
        // gobigo:begin
        // gobigo| Input size: n = len(values) at range entry
        // gobigo| Time: Θ(1)
        // gobigo| Cumulative time: Θ(n)
        // gobigo| Executions: n (per execution)
        // gobigo:end
        total += v
    }
    // gobigo Time: Θ(1)
    return total
}
```

**Stripped.** `strip` removes the declaration summary, its separator, the two statement blocks and
the two compact annotations. The original source is restored byte for byte.

```go
package demo

// Sum adds every element of values and returns the total.
func Sum(values []int) int {
    total := 0
    for _, v := range values {
        total += v
    }
    return total
}
```

The example uses the default `statements` level. The loop executes `n` additions, each costing
`Θ(1)`. Including loop setup gives `Θ(1 + n)` time. The accumulator, range state and current
element take constant working storage. The returned integer occupies constant output space.
Total logical space is `Θ(1 + n)` because the input contributes `n` elements. Spare capacity
does not count. A nil or empty slice still requires the fixed working storage and result.

## 7.2 Constant-time declarations and assignments

The additional space fields illustrate proposed statement-level storage output.
Current storage annotations apply to declarations.

```go
    // gobigo Time: Θ(1) | Additional space: Θ(1)
    total := 0

    // gobigo Time: Θ(1) | Additional space: Θ(1)
    product := a * b
```

Fixed-width arithmetic and scalar declaration are constant-time under the cost model; `product := a * b`
allocates no retained storage beyond the constant-size result.

## 7.3 Linear traversal with early return and input-dependent paths

For this exact scan, `annotate --detail=summary` writes the following block. The two case fields
share one definition of the input size and one assumption about `len`.

```go
// gobigo:begin
// gobigo| Function: FirstIndex
// gobigo| Input size: n = len(values)
// gobigo| Time (best): Θ(1) (conditional)
// gobigo| Time (worst): Θ(1 + n) (conditional)
// gobigo| Assumptions: the predeclared len is not shadowed by a declaration in another file of the
// gobigo+ same package, which this analysis cannot read
// gobigo:end:sep

func FirstIndex(values []int, target int) int {
    for i := 0; i < len(values); i++ {
        if values[i] == target {
            return i
        }
    }
    return -1
}
```

| Input | Comparisons | Loop guard evaluations | Return |
| --- | --- | --- | --- |
| Empty slice | 0 | 1 | `-1` |
| First match at index `k` | `k + 1` | `k + 1` | `k` |
| No match | `n` | `n + 1` | `-1` |

For a nonempty slice, a match at the front takes one comparison. A first match at the last
element and an absent target each require all `n` comparisons. Only the miss reaches the failed
guard and final return. Every step costs constant time. The leading one in `Θ(1 + n)` accounts
for fixed work even on an empty slice.

`analyze` and `explain` report the cases on the function. A sibling file could shadow `len`.
Neither case supplies a single established time for `check --max-time=constant`, so the verdict
remains inconclusive.

[Range scans](../analysis/search.md#first-match-with-range) and
[membership tests](../analysis/search.md#testing-membership)
use the same two time fields. Neither loop calls `len`, so the summary omits the conditional
qualifiers and the `Assumptions` field. A [rune search](../analysis/search.md#finding-a-rune)
measures input size in bytes. The budget stays inconclusive for all these searches.

**Statement counts.** At the `blocks` level the loop states `Iterations: 0 if n = 0,
otherwise 1 to n (per execution)` and its guard `Evaluations: 1 to n + 1 (per execution)`,
and the equality test states its comparisons `0 if n = 0, otherwise 1 to n` with
`Cumulative time: O(n) (conditional)` for the comparison work. From the `statements` level
the match return joins them with `Executions: 0 if n = 0, otherwise 0 or 1 (per execution)`
and `Cumulative time: O(1) (conditional)`. Each counted statement names the size
`n = len(values)` at loop entry and the shared `len` assumption once. The counts qualify
the two cases, state no cost of their own, and never reach a budget. The final miss return
carries none of them. A proved `[]byte`/`byte` or `string`/`byte` scan handing back its
index carries the same counts and names its size in bytes, such as
`n = len(text) in bytes`.

**Skip variant.** The same block shape covers a scan whose guard skips non-matches
with `continue` instead of testing equality, states the size `m = len(n)` at loop entry and
names the shared `len` assumption once. At the `blocks` level the loop keeps its
`Iterations` bound and the inequality guard its `Evaluations`. At the `statements`
level the `continue` reports `Executions: 0 to m (per execution)` with
`Cumulative time: O(m) (conditional)`, names the shared `len` assumption once and
carries no `Evaluations` of its own, its local `Time` staying unknown. The match
return keeps `Executions: 0 if m = 0, otherwise 0 or 1 (per execution)` and
`Cumulative time: O(1) (conditional)`; the miss return carries none of them. Downgrading to
`blocks` removes both `Executions` and keeps the loop and inequality counts.

## 7.4 Logarithmic iteration

The loop reports exact counts for the assignment and comparison. The assignment reports its cost per execution
and its total over one entry into the loop. The following example shows the output from
`annotate --detail=statements` with four spaces per indentation level.

```go
package demo

// gobigo:begin
// gobigo| Function: Halve
// gobigo| Input size: N = max(1, n)
// gobigo| Time: Θ(1 + log₂ N)
// gobigo| Additional space: Θ(1)
// gobigo| Output space: Θ(1)
// gobigo:end:sep

// Halve divides n by two while n is greater than one.
func Halve(n int) int {
    // gobigo:begin
    // gobigo| Input size: N = max(1, n) at loop entry
    // gobigo| Time: Θ(1 + log₂ N)
    // gobigo| Iterations: ⌊log₂ N⌋ (per execution)
    // gobigo| Evaluations: ⌊log₂ N⌋ + 1 (per execution)
    // gobigo:end
    for n > 1 {
        // gobigo:begin
        // gobigo| Input size: N = max(1, n) at loop entry
        // gobigo| Time: Θ(1)
        // gobigo| Cumulative time: Θ(log₂ N)
        // gobigo| Executions: ⌊log₂ N⌋ (per execution)
        // gobigo:end
        n /= 2
    }
    // gobigo Time: Θ(1)
    return n
}
```

Reading the example:

- `Input size` precedes `Time` in both blocks, in the canonical order of section
  [2.8](format.md#28-label-vocabulary-and-canonical-order). The declaration states the size
  over one invocation of it, and the loop states it `at loop entry` — the moment the loop's own size was taken, the
  way a range loop states its size `at range entry`. N is the value the declaration's own fixed-width integer
  parameter held at that moment, clamped from below at one: a zero, one, or negative entry runs the body zero times
  and evaluates the guard once, since `⌊log₂ 1⌋` is zero.
- `Iterations` and `Evaluations` are emitted for the loop alone: exactly `⌊log₂ N⌋` body executions and exactly
  `⌊log₂ N⌋ + 1` condition evaluations per entry into it, each with the mandatory scope qualifier `per execution`.
  They are frequencies, not bounds, and they never become one.
- The declaration block also carries the two constant storage measures the halving rule proves for that signature —
  one plain `int` parameter and one unnamed plain `int` result returned explicitly — and no statement inside the
  declaration carries one. See [declaration storage for the halving loops](../analysis/storage.md#declaration-storage-for-the-halving-loops).
- The bound `Θ(1 + log₂ N)` is proved separately from the counts, from the loop's own two operations: one fixed setup,
  then one condition evaluation and one halving step per body entry, at unit cost for fixed-width integer operations.
  Unit cost is what makes the growth the numeric value the parameter holds and not the length of an encoding of it,
  and a particular fixed-width Go type's range is finite.
- The halving assignment is a direct statement of that proved body, so it states the size `at loop entry`, its own
  `Θ(1)`, and the cumulative work of one entry into the loop: `Θ(log₂ N)` over exactly `⌊log₂ N⌋` executions. Its
  `per execution` scopes `Executions` to one entry into the enclosing loop, as section
  [3.7](model.md#37-loop-cost-accounting) defines it.
- Nothing else in the file gains a logarithmic cost: a loop the rules do not
  recognize, a loop whose body the rules cannot cost, or a declaration the lift refuses is annotated with whatever the
  ordinary composition established for it, `unknown` included.
- The lift is narrow by design. The loop must be the body's first statement, so nothing can change the parameter
  before the loop is reached, and the one statement that may follow it is an ordinary return of the same parameter or
  an integer literal. A preceding reassignment, a return before the loop, a second loop beside it, a mixed body, a
  function literal, or a declaration the checker reported a problem in keeps the declaration at whatever the ordinary
  composition reports.
- `gobigo explain` states the same bound with the evidence behind it, and the two counts under `halving counts` at
  the loop statement's own position. `gobigo check --max-time=constant` reads the proved bound: the declaration above
  is a proven exceedance of the constant budget, the run reports needs improvement, and the exit status is 2. A shape
  the proof does not cover stays inconclusive.

For `Halve(8)`, the assignment runs three times and the comparison runs four times. For `Halve(0)`, the assignment
does no work and the comparison runs once. The analyzer records both totals in `Result.Cumulative` on the
corresponding operations. The assignment's is the annotation above, and the comparison's stays in `gobigo explain`,
where the loop already reports its count as `Evaluations`. Section [3.7](model.md#37-loop-cost-accounting) defines
their scope and bounds.

## 7.4a One direct halving recursion

For the [halving example](../analysis/recursion.md#one-halving-recursion), `annotate --detail=statements`
produces this output, shown with four spaces per indentation level.

```go
package demo

// gobigo:begin
// gobigo| Function: Depth
// gobigo| Input size: N = max(1, n)
// gobigo| Time: Θ(1 + log₂ N)
// gobigo| Additional space: Θ(1 + log₂ N)
// gobigo| Output space: Θ(1)
// gobigo| Stack space: Θ(1 + log₂ N)
// gobigo:end:sep

// Depth counts the halvings of n down to one.
func Depth(n int) int {
    // gobigo:begin
    // gobigo| Time: unknown (GoBigO combines branch costs only when it recognizes the surrounding
    // gobigo+ function or loop)
    // gobigo:end
    if n <= 1 {
        // gobigo Time: Θ(1)
        return 0
    }
    // gobigo:begin
    // gobigo| Time: unknown (return is not a supported constant-time operation: the call to Depth is
    // gobigo+ not a supported operation; this file declares it, but its declaration is not a scalar
    // gobigo+ leaf, so no constant cost is established for it)
    // gobigo:end
    return 1 + Depth(n/2)
}
```

The input size is the parameter value at invocation, clamped at one. The declaration includes
the cost of all recursive calls. Its summary has no loop counters. The statement-level results
remain independent, so the recursive return keeps its own unknown cost. The constant-time
budget reports the declaration as over budget with exit status 2.

Each non-base call waits for its child and adds one after the child returns. At the deepest
point, `1 + ⌊log₂ N⌋` logical frames are active, including the base case. Each occupies constant
logical storage, so `Stack space` is `Θ(1 + log₂ N)`. The `Additional space` field already includes
that storage. Only the returned integer contributes to `Output space`.

For [recursion decreasing by one](../analysis/recursion.md#decreasing-by-one), the same fields use
`N = max(0, n)`. Time, additional space and stack space are each `Θ(1 + N)`.
Output space remains `Θ(1)`.

## 7.5 Nested loops over independent input collections

GoBigO recognizes the following indexed product inside the complete declaration shown below.
Its time bounds and counts assume that `len` denotes the built-in function. The corresponding pair
of slice ranges needs no such assumption.

```go
for i := 0; i < len(a); i++ {
    for j := 0; j < len(b); j++ {
        total += a[i] * b[j]
    }
}
```

The two collections have independent sizes `n = len(a)` and `m = len(b)`. Applying the section
[3.7](model.md#37-loop-cost-accounting) accounting:

| Quantity | Value |
| --- | --- |
| Outer condition evaluations | `n + 1` |
| Outer iterations (inner loop entries) | `n` |
| Inner condition evaluations, per outer iteration | `m + 1` |
| Inner iterations, per outer iteration | `m` |
| Total inner body executions | `n·m` |
| Complete execution cost including loop overhead | `Θ(1 + n·(m+1))` |

So the body's **cumulative** cost is `Θ(n·m)`, the construct's **total inclusive** cost is
`Θ(1 + n·(m+1))`, and the two agree whenever both `n ≥ 1` and `m ≥ 1`. The bound is `Θ(n·m)`, never `Θ(n²)`:
collapsing the independent dimensions would require a stated relationship between `n` and `m`.

Two edge cases the accounting exposes. When `m = 0`, the body executes zero times but the outer condition is
still evaluated `n + 1` times, so the construct costs `Θ(1 + n) = Θ(n)` for `n ≥ 1` — reporting `Θ(n·m)` for
the whole construct would be wrong. When `n = 0` as well, the formula yields `Θ(1)`.

The [bubble sort](../analysis/loops.md#adjacent-swaps) and [selection sort](../analysis/loops.md#selection-sort)
examples also have triangular comparison counts. Each function and its outer loop carry a conditional
`Θ(1 + n²)` bound. The equality counts and frequency-map advice below apply
only to counting equal pairs.

In the [triangular example](../analysis.md#equal-pair-scan), the inner loop starts at `i + 1`.
The declaration and outer loop each take `Θ(1 + n²) (conditional)`. Each affected block
defines `n = len(values)` and states the assumption that `len` is the built-in function.
The declaration summary gives the time bound. The first detail levels that add counts are
shown below. A total covers the entire outer traversal.

| Target | Detail | Iterations | Evaluations | Executions | Scope |
| --- | --- | --- | --- | --- | --- |
| Outer loop | `blocks` | `n` | `n + 1` | — | per execution |
| Inner loop | `blocks` | `n·(n - 1)/2` | `n·(n + 1)/2` | — | total |
| Equality test | `blocks` | — | `n·(n - 1)/2` | — | total |
| Increment | `statements` | — | — | `0 to n·(n - 1)/2` | total |

The inner loop and `if` have unknown inclusive time. The increment takes `Θ(1)` each time it runs.

`explain` states the same counts as one result on the outer loop. The outer guard runs `n + 1` times. Each
inner traversal has one final failed guard, giving `n - i` guard evaluations for outer index `i` and
`n·(n + 1)/2` in total. An empty slice skips the inner loop. A singleton requires one inner guard.
The formulas use mathematical integers. The returned counter may overflow without changing
which pairs are compared.

When both the count and time proofs hold, `explain` gives the
[derivation](../analysis.md#equal-pair-scan) on the outer loop. At `educational` detail the two
equations share one `Bound` field after any `Subexpression` groups and before `Assumptions`.
The sum counts comparisons, including pairs whose values differ. An empty sum is zero.

For **slice ranges**, `explain` reports the exact counts on the outer statement. There are `n` inner
traversals, `m` inner iterations per traversal and `n·m` inner body executions. A range has no explicit
condition count. Each inner traversal pays for setup, including when `m = 0`.

The inner range costs `Θ(1 + m)` per traversal. Its `Iterations` field counts `m` iterations per outer
iteration, with `m` measured at outer entry.

The function inherits the outer bound when it reaches the pair once and all surrounding work consists of
straight-line, constant-time scalar operations that touch neither slice. Reassigning either slice beforehand
prevents this function-wide proof. The local bound still describes the lengths at outer entry.

At statement detail, `gobigo annotate` produces the following annotations for `Pairs`. Indentation is shown
as spaces.

```go
// gobigo:begin
// gobigo| Function: Pairs
// gobigo| Input size: n = len(xs) and m = len(ys)
// gobigo| Time: Θ(1 + n·(m + 1))
// gobigo:end:sep

func Pairs(xs, ys []int) int {
    // gobigo Time: Θ(1)
    total := 0
    // gobigo:begin
    // gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry
    // gobigo| Time: Θ(1 + n·(m + 1))
    // gobigo| Iterations: n (per execution)
    // gobigo:end
    for _, x := range xs {
        // gobigo:begin
        // gobigo| Input size: m = len(ys) at outer range entry
        // gobigo| Time: Θ(1 + m)
        // gobigo| Iterations: m (per outer iteration)
        // gobigo:end
        for _, y := range ys {
            // gobigo:begin
            // gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry
            // gobigo| Time: Θ(1)
            // gobigo| Cumulative time: Θ(n·m)
            // gobigo| Executions: n·m (total)
            // gobigo:end
            total += x + y
        }
    }
    // gobigo Time: Θ(1)
    return total
}
```

For the indexed pair, `gobigo annotate` includes the precondition on each conditional bound.
The outer loop records its own counts. The `explain` command also reports the inner counts
per outer iteration and the total body work.

```go
// gobigo:begin
// gobigo| Function: Products
// gobigo| Input size: n = len(a) and m = len(b)
// gobigo| Time: Θ(1 + n·(m + 1)) (conditional)
// gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
// gobigo+ same package, which this analysis cannot read
// gobigo:end:sep

func Products(a, b []int) int {
    // gobigo Time: Θ(1)
    total := 0
    // gobigo:begin
    // gobigo| Input size: n = len(a) and m = len(b) at outer loop entry
    // gobigo| Time: Θ(1 + n·(m + 1)) (conditional)
    // gobigo| Iterations: n (per execution)
    // gobigo| Evaluations: n + 1 (per execution)
    // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
    // gobigo+ same package, which this analysis cannot read
    // gobigo:end
    for i := 0; i < len(a); i++ {
        // gobigo:begin
        // gobigo| Input size: m = len(b)
        // gobigo| Time: Θ(1 + m) (conditional)
        // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
        // gobigo+ same package, which this analysis cannot read
        // gobigo:end
        for j := 0; j < len(b); j++ {
            // gobigo Time: Θ(1)
            total += a[i] * b[j]
        }
    }
    // gobigo Time: Θ(1)
    return total
}
```

The proof requires the complete three-statement body above, with two plain `[]int` parameters and one
unnamed `int` result. Parameter and local names can vary. The checker verifies that each access uses
the slice and index from its own guard. Named types, aliases, generic receivers and dependent bounds
fall outside this rule. Ordinary non-generic methods qualify. A conditional time bound leaves a
constant-time budget inconclusive.

## 7.6 Slice allocation and copying

For the slice clone below, `analyze` and `explain` report a conditional Θ(1 + n) time bound and
three conditional measures per invocation. The bound is the inclusive Θ(1 + n) of the logical
per-element cost model: the fixed setup an empty input still pays, one fresh destination of `n`
elements, `make` initializing it at most linearly in `n`, exactly `n` fixed-cost element copies
because the destination and the source have equal length `n`, and the fixed-width descriptor
the return hands back. The model claims no promise about the Go run-time, its allocation behavior
or an exact instruction count. The frame and slice descriptors require `Θ(1)` additional space.
The result contains `n` elements, giving `Θ(n)` output space. The destination accounts for
`Θ(n)` cumulative allocation because `make` creates one backing store and `copy` writes into it.
At zero length both element counts are zero.

The proof assumes that `make`, `len` and `copy` resolve to the built-ins and allocation succeeds.
The time bound and the measures rest on that one condition and state the one size `n = len(values)`
names, so the summary states each of them once. Total space remains unknown.

At every detail level, `annotate` emits this declaration summary. The educational level alone
adds the bound's own evidence beside the fields.

```go
// gobigo:begin
// gobigo| Function: Clone
// gobigo| Input size: n = len(values)
// gobigo| Time: Θ(1 + n) (conditional)
// gobigo| Additional space: Θ(1) (conditional)
// gobigo| Output space: Θ(n) (conditional)
// gobigo| Cumulative allocation: Θ(n) (conditional)
// gobigo| Assumptions: make, len and copy resolve to the built-ins; allocation succeeds
// gobigo:end:sep
```

Statement-level space annotations remain **proposed output** and are not generated. No statement of
this declaration carries a space field today, and the declaration's bound composes nothing below
it: the `make` and `copy` statements keep their own unknown outcomes and the return keeps its own
Θ(1).

```go
// proposed statement-level annotations for the same declaration
func Clone(values []int) []int {
    // gobigo Time: Θ(n) | Output space: Θ(n) | Cumulative allocation: Θ(n)
    out := make([]int, len(values))

    // gobigo Time: Θ(n) | Additional space: Θ(1)
    copy(out, values)

    // gobigo Time: Θ(1) | Output space: Θ(n)
    return out
}
```

**The temporary-buffer reference shape.** The allocation-lifetime example in the
[analysis guide](../analysis/storage.md#logical-storage) produces this summary at every detail
level. It states modeled logical storage under the shared assumptions and makes no
physical memory or garbage-collection prediction.

```go
// gobigo:begin
// gobigo| Function: Copied
// gobigo| Input size: n = len(rounds) and m = len(values)
// gobigo| Time: unknown (Copied is not a supported constant-time function: the total cost of this
// gobigo+ range loop is not established)
// gobigo| Additional space: Θ(1 + min(1, n)·m) (conditional)
// gobigo| Output space: Θ(1) (conditional)
// gobigo| Cumulative allocation: Θ(n·m) (conditional)
// gobigo| Assumptions: make, len and copy resolve to the built-ins; allocation succeeds
// gobigo:end:sep
```

## 7.7 Map-based optimization and time-space trade-off

**Advice on the original scan.** For the [equal-pair scan](../analysis.md#equal-pair-scan), `explain`
shows the suggestion once on the declaration. At `educational` detail, the declaration block
adds three fields after `Reason`.

| Field | What it explains |
| --- | --- |
| `Improvement` | Counting earlier occurrences in one pass can avoid the pairwise comparisons. |
| `Trade-off` | A fresh table uses one logical entry per distinct value. |
| `Prerequisites` | The caller needs only the count, memory is available and the hashing model applies. |

The suggested time is an expectation under the stated model. The original scan keeps its
own time, assumptions and budget result. No executable code changes.

**Analysis of the map implementation.** The frequency map holds one logical entry per distinct key.
Each new key increases
the live entry count, duplicates update an existing entry and the loop never deletes a key.
For `d` distinct keys, peak working storage is `Θ(1 + d)`. The constant covers the frame,
map header and counter, even with empty input. The returned integer takes `Θ(1)` space.

Here `0 <= d <= len(values)`. If the parameter is named `d`, the report uses `k` for the distinct
count. The estimate assumes built-in `make` and successful allocation. It counts logical entries,
so it needs no hashing assumption. Time, physical map storage and total space remain unknown.

At every detail level, `annotate` emits this declaration summary, and `analyze` and `explain` report the same
two measures with the size and the shared condition stated once.

```go
// gobigo:begin
// gobigo| Function: CountEqualPairs
// gobigo| Input size: d = number of distinct values in values, 0 <= d <= len(values)
// gobigo| Time: unknown (CountEqualPairs is not a supported constant-time function: seen holds
// gobigo+ storage that is not fixed-width; call to make is not a supported operation; the cost of a
// gobigo+ call belongs to its callee, which this analysis does not read; the total cost of this
// gobigo+ range loop is not established)
// gobigo| Additional space: Θ(1 + d) (conditional)
// gobigo| Output space: Θ(1) (conditional)
// gobigo| Assumptions: make resolves to the built-in; allocation succeeds
// gobigo:end:sep
```

**Proposed, expected time and optimization guidance.** The educational form below reports the map version's
cost as an **expected** bound under the uniform hashing cost model named in `Assumptions` — tagged
`conditional` because it holds **only** under that model — and reports the worst case as `unknown`, because
the Go language specification guarantees no worst-case bound for map operations and a real implementation may
degenerate. The per-statement annotations carry the same distinction explicitly through the `Time (expected)`
label. Reporting an unqualified `O(1)` for a map operation, or inventing a worst-case bound the language does
not promise, would teach an unsupported classification.

```go
// gobigo:begin
// gobigo| Function: CountEqualPairs
// gobigo| Input size: n = len(values), d = number of distinct values, d <= n
// gobigo| Time (worst): unknown (no language-guaranteed bound; depends on
// gobigo+ the runtime's hashing implementation)
// gobigo| Time (expected): O(n) (conditional)
// gobigo| Additional space: O(d)
// gobigo| Assumptions: uniform hashing cost model; keys are comparable; no
// gobigo+ adversarial key distribution.
// gobigo| Limitations: expected map cost is a cost-model assumption, not a
// gobigo+ Go language guarantee; the language specifies no worst-case
// gobigo+ bound for map operations.
// gobigo| Improvement: replaces the pairwise scan's Theta(n^2) comparisons
// gobigo+ with a single pass, trading O(d) memory for the time improvement.
// gobigo| Trade-off: O(d) additional storage; the expected-time gain holds
// gobigo+ only under the stated cost model.
// gobigo| Prerequisites: values are comparable; the expected-cost model is
// gobigo+ acceptable.
// gobigo:end:sep

func CountEqualPairs(values []int) int {
    seen := make(map[int]int)
    count := 0
    for _, v := range values {
        // gobigo Time (expected): O(1) (conditional) | Cumulative time: O(n) (conditional)
        count += seen[v]
        // gobigo Time (expected): O(1) (conditional) | Cumulative time: O(n) (conditional)
        seen[v]++
    }
    return count
}
```

## 7.8 Unresolved function calls

An unresolved call keeps its own explanation. A supported argument remains visible in `explain`
even when GoBigO cannot establish the total cost. The following line illustrates the intended format.

```go
    // gobigo Time: unknown (fetch is not analyzed)
    result := fetch(x)
```

A direct call to a same-file scalar leaf can carry an established `Θ(1)` bound when evaluating
each argument also takes established constant time. The checker must resolve the function object.
The [reference example](../analysis/functions.md#one-call-one-leaf) shows why a wrapper can have a bound
even though a further call to that wrapper stays unknown.

GoBigO can model [two standard library operations](../analysis/functions.md#two-modeled-standard-operations)
without loading the imported package. The single-return wrappers for `OnesCount64` and `Reverse64`
retain the signature and cost assumptions in the summary. The following block is the generated
summary for `Count`. Calls to `Count` still have unknown cost.

```go
// gobigo:begin
// gobigo| Function: Count
// gobigo| Time: Θ(1) (conditional)
// gobigo| Assumptions: the import of math/bits was not loaded, so the model assumes
// gobigo+ math/bits.OnesCount64 has the standard signature of one uint64 argument and one int
// gobigo+ result and takes Θ(1) under the fixed-width model
// gobigo:end:sep
```

## 7.9 Placements that cannot safely receive an annotation

Consider a declaration with an embedding directive.

```go
//go:embed assets/config.json
var config embed.FS
```

Rule P4 protects the association between the directive and the declaration.
GoBigO can place a summary above the pair. It never inserts a line between
them. If there is no safe position, it skips the target and explains why
(guarantee 8).

The same principle applies inside expressions. For `return a * scale(g(x))`, an expression-level result for
`g(x)` cannot receive its own line inside the statement (P2, section [5.4a](safety.md#54a-never-insert-interiors)).
At `expressions` detail the
statement instead receives one block anchored at the statement, with a `Subexpression: g(x)` field and
continuation lines carrying its cost (section [5.5](safety.md#55-expression-level-analysis)). The source is never
restructured to host a comment.
