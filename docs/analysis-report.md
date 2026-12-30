# Reading GoBigO reports

Compare `analyze` with `explain` on the same source. For the rules and assumptions
behind each result, see the [analysis guide](analysis.md).

## Reproducing these examples

The `go` blocks below are source and the `text` blocks are tool output. When an example prints
no package clause, prepend `package demo` and a blank line before any doc comment.

A report names physical lines and columns, and `gofmt` indents with one tab per level, so
those tabs move the columns a report prints. Format a file before running `analyze` or
`explain`. `gofmt -w width.go` is one such command, for the `Width` example.

## A function with a conditional bound

Save this as `width.go`.

```go
package demo

// Width reports the width of a row drawn from xs: zero for an empty row, and
// otherwise one column per element plus one column for the trailing border.
func Width(xs []int) int {
    n := len(xs)
    if n == 0 {
        return 0
    }
    return n + 1
}
```

`gobigo analyze width.go` reports conditional constant time. The
[guard rule](analysis/branches.md#one-scalar-guard-return) checks the
short declaration, the comparison and both returns. In file mode, the
analysis cannot rule out a different definition of `len` in another file.

```text
Note: Bounds are inclusive: per invocation of a function or closure, and per execution
      of a statement or expression. Files are checked in isolation, so uncovered work
      stays unknown.
width.go
  func Width, line 5: Θ(1) (conditional)
    conditional on: the predeclared name is not shadowed by a declaration in another
                    file of the same package, which this analysis cannot read
```

`gobigo explain width.go` shows how the assumption reaches the function.
The standalone `if` still has an unknown cost. The function rule can
account for both possible paths without knowing which one will run.

```text
  func Width, line 5: Θ(1) (conditional)
    Width takes Θ(1) time because the short declarations, tests and return have bounded
    cost
    because:
        the source bounds how many short declarations and conditions can run
        each short declaration, condition and possible return takes constant time
    conditional on: the predeclared name is not shadowed by a declaration in another
                    file of the same package, which this analysis cannot read
    statement, line 6:2: Θ(1) (conditional)
      short declaration of supported scalar values
      because: every initializer is a supported fixed-width scalar operation
      conditional on: the predeclared name is not shadowed by a declaration in another
                      file of the same package, which this analysis cannot read
    expression, line 6:7: Θ(1) (conditional)
      len of a slice, which reads its length from the slice descriptor
      because: len resolved to the predeclared built-in by the checker
      conditional on: the predeclared name is not shadowed by a declaration in another
                      file of the same package, which this analysis cannot read
    statement, line 7:2: unknown
      GoBigO combines branch costs only when it recognizes the surrounding function or
      loop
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

## Scalar time and storage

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
The following output uses spaces for indentation. See [field order](annotations/format.md#28-label-vocabulary-and-canonical-order).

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

## Summing a slice

The source is the `Sum` declaration of the [round-trip example](annotations/examples.md#71-round-trip-before-annotated-stripped),
which already prints its `package demo` clause. Save that file as `sum.go`. The following
`gobigo explain` output covers the canonical sum, where the loop qualifies for the linear
proof and the declaration lifts it:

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

## Halving an integer

Save this function in `halve.go`. The following `gobigo explain` output states the
logarithmic bounds for the loop and the declaration, the two constant storage measures of
the shape and the exact counts for the loop and its two operations.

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
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
    space evidence:
        a fixed logical call frame plus fixed-width locals, excluding inputs and results
        one fixed-width scalar returned
        every halving reuses that same fixed-width int parameter in place, and the
        closing return hands back that parameter or an integer literal, so no pass adds
        storage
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

The declaration is the only target here carrying a storage measure. Each pass halves the one parameter in place and
the closing return hands back that parameter or an integer literal, so additional and output space are the two
constants, proved from the declaration shape independently of the time bound.
[Declaration storage for the halving loops](analysis/storage.md#declaration-storage-for-the-halving-loops) covers
the rationale and the shapes that state no storage measure.

For `Halve(8)`, the assignment takes `n` from 8 to 4 to 2 to 1. The fourth comparison ends the loop. For
`Halve(1)`, only that final comparison runs. This is why the two `cumulative work` lines differ.

## Nested ranges

Save the function in `pairs.go`. The first excerpt shows the function bound from
`gobigo analyze pairs.go`.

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

## Indexed loops

The indexed product multiplies every element of `a` by every element of `b`. Its counts assume that
`len` resolves to the built-in function. Save this example in `products.go`.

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

## Counting positive values

Save the function in `positive.go`. The first excerpt shows the function bound from
`gobigo analyze positive.go`.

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
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
    total space: Θ(1 + n) per invocation
```

The guard decides which elements the counter takes, not how much storage the invocation sets aside, so
[declaration storage for a guarded count](analysis/storage.md#declaration-storage-for-a-guarded-count)
states the two constant measures beside a total that counts the input elements once.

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

## Type-checking diagnostics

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

[Documentation index](README.md)
