# Loops and traversals

[Analysis guide](../analysis.md) · [All documentation](../README.md)

Compare how many times a loop runs with how much work one iteration does.

Not every loop states a single bound. The byte-trimming loops of
[trimming one byte at a fixed end](search.md#trimming-one-byte-at-a-fixed-end)
keep best and worst cases over the input bytes, bound each reslice update
per execution, and leave the loop and the declaration without a single bound.

## Accounting for a traversal

### Slice traversal counts

The `body entries` line in `explain` counts iterations per entry into the loop.
This frequency can be known even when the total time is unknown.
`Result.Trips` records the scope, dimension, certainty and evidence on the range
statement. See [loop cost accounting](../annotations/model.md#37-loop-cost-accounting).

### Cumulative work per body statement

For supported loops, `explain` shows `cumulative work` beside the cost of one
execution. `Result.Cumulative` records the loop kind and physical line, scope,
dimensions, execution count, growth, relation and evidence. Budget checks never
compare this total against a per-invocation budget.

For a guarded increment, the `if` records `n` evaluations and `Θ(n)` cumulative work. The increment
records a count of `0 to n` and an upper bound of `O(n)`. The range body must be a single `if` without
an initializer or `else`. One side of the comparison must be the loop's own signed storage and the
other side the threshold, using `==`, `!=`, `<`, `<=`, `>` or `>=`. The threshold is either the
literal `0` or a signed integer parameter of the enclosing declaration, and either side may hold it.
That storage is either the fresh signed integer value a value header binds, or one element of the
parameter read at the header's own fresh nonblank key when the header binds no value, in which case
the range's own count states why that read stays in bounds. An offset index, a second slice and a key
the body reassigns are refused.
The only guarded statement must update a local integer declared before the loop, either by advancing
a counter by exactly one — `count++`, `count += 1`, `count = count + 1` or `count = 1 + count` — or by
adding the guarded element itself into that same local, `total += v` under a value header and
`total += xs[i]` under a keyed one. The addend is matched by the guard's own object checks, so
another local, a second slice, an offset index, a negation and any other arithmetic expression are
refused. Every pass compares once, and a keyed sum reads its element a second time only where the
guard matched. The local can overflow, which changes its value and not any of these counts.

Save this example as `count_above.go`.

```go
package demo

func CountAbove(xs []int, limit int) int {
    count := 0
    for i := range xs {
        if xs[i] > limit {
            count++
        }
    }
    return count
}
```

The range and the declaration each take `Θ(1 + n)` where `n = len(xs)`, the block records its
`n` evaluations and `Θ(n)` cumulative work, and the increment records `0 to n` under `O(n)`.
A parameter threshold is matched by the checker's own object and never by name, so a local, a
package variable, a range variable of the same name, an arithmetic expression and a call are each
refused. Nothing is claimed about the value the parameter holds. The comparison reads the threshold
once per element. An empty slice needs no comparisons. Changing the parameter before the loop can
affect which elements match without changing these bounds. The declaration storage rule below takes
exactly one parameter, so a declaration that adds a threshold states no space record.

Where the declaration also takes one plain `[]int`, returns one unnamed `int`, zeroes the counter ahead of the loop
and hands that counter back, [declaration storage for a guarded
count](storage.md#declaration-storage-for-a-guarded-count) states the two constant measures and a `Θ(1 + n)` total
beside the time bound.

### Straight-line range eligibility

This rule proves `Θ(1 + n)` per traversal when every direct statement in the
body has an unconditional, evidenced `Θ(1)` bound. The enclosing function
needs its own proof. Other rules cover [nested ranges](#nested-slice-ranges),
[mixed range and indexed traversals](#mixed-range-and-indexed-traversals),
[two sequential traversals](#two-sequential-traversals) and
[two passes over one slice](#two-passes-over-one-slice).

- **Location.** The loop must appear directly in a non-generic function or
  method. A plain pointer receiver is allowed. A generic receiver such as
  `*Box[T]`, a closure, a conditional or a nested block falls outside the rule.
- **Input.** Range over the declaration's own slice parameter with fixed-width
  scalar elements. GoBigO checks object and type identity with `go/types`.
  A shadowed name, local, field, package variable or call result cannot stand
  in for that parameter. Arrays, pointers, maps, strings, channels, integers,
  functions, type parameters, `[]string` and `[]any` are outside this rule.
- **Variables.** Omit iteration variables or declare fresh ones. The body
  cannot assign to them or write to storage outside the declaration, although it
  may store one element of the ranged parameter at the loop's own key without
  assigning the slice itself. A checked numeric or Boolean constant can supply an
  operand. For example, `total += v * scale` can qualify with `const scale = 2`
  at package scope.
- **Completion.** The body must finish with straight-line scalar operations.
  This excludes early exits, branches, calls other than the ones the rules
  below admit, blocking operations, `defer`,
  `go`, indexing and dereferencing. The one
  exception for indexing is access at the loop's own range key. See
  [indexing with the range key](#indexing-with-the-range-key).
  On fixed-width scalars, `+=`, `-=`, `*=`, `&=`, `|=`, `^=` and `&^=` qualify.
  A division, a remainder or a shift qualifies when its divisor or shift count
  is a checked integer literal or the name of a checked integer constant,
  parentheses around either included: the divisor of `/` and `%` must be
  strictly positive and a shift count only nonnegative, so `total += v / 2`,
  `total += v % Step` for a checked `const Step = 2` and `total += v >> 0`
  qualify. A runtime divisor or count is conservatively refused even where the
  type is unsigned, because nothing here can vouch for its value, so
  `total += v / v` and `total += v << delta` do not. Each operand is still
  walked, so a trap inside one refuses the operation. The same reading reaches a
  lifted declaration's closing return: when the body holds one proved range loop
  or two sequential ones and ends in one ordinary return, that last statement's
  operands read under this same constant-operand decision. One traversal
  returning `total / 2` states **Θ(1 + n)** for the declaration; two sequential
  traversals over distinct parameters, `n = len(xs)` and `m = len(ys)`,
  returning `total % 2` state **Θ(1 + n + m)**, while two traversals over one
  parameter still state **Θ(1 + n)**. The permission reaches that terminal
  return alone: the same operation written as a statement around the loop, a
  runtime divisor or count, a call, a conversion and an index in the return all
  keep refusing, and the scalar-space rule is unchanged. A
  zero divisor or a negative shift count can panic, so the proof excludes
  `/=`, `%=`, `<<=` and `>>=` whatever the right-hand side reads. The
  bit-clear expression `v &^ 0x0F` clears the low four bits of `v`.
- **Type evidence.** A type error anywhere in the declaration prevents this
  proof. Independent declarations can still qualify.

The size is the length at range entry, zero for nil or empty slices. This
uses the range semantics even when the source contains no call to `len`.
If the parameter is named `n`, the count and evidence use `m = len(n)`.

### Converting scalar elements

A direct range body can convert a fixed-width scalar to another fixed-width
scalar. For example, run `gobigo explain --package` on a directory containing
this file.

```go
package demo

func SumBytes(data []byte, total uint64) uint64 {
    for _, b := range data {
        total += uint64(b)
    }
    return total
}
```

For `n = len(data)`, range reads the slice once and runs the body exactly
`n` times. Each conversion and addition costs Θ(1), giving Θ(n) cumulative
work for the update. Setup and the final end check cost Θ(1) even on a nil or
empty slice. The best and worst cases both take Θ(1 + n). The sum can wrap
without affecting the count.

The checker must resolve the conversion name to a type. A local type or
alias can qualify in file mode. A predeclared name such as `uint64` requires
[package evidence](../architecture.md#package-type-evidence) ruling out a
shadow in another file. File-mode annotations keep the traversal unknown
in that case. The operand must itself pass the straight-line checks, so
`uint64(data[i+1])` and `uint64(1/b)` do not qualify. A call is held to that
same gate rather than refused by its shape, so `uint64(f(b))` may qualify at the
loop where both the conversion and `f` pass every gate, not only a cost: `f` is
an [established constant callee](#calling-a-guarded-function-from-a-range-body)
whose body completes and whose stores stay local, and the refusal stands
everywhere else. Over a `byte` element that holds under
`gobigo explain --package`, and the enclosing declaration still owes its own
proof.

### Calling a guarded function from a range body

A direct range body may hold direct calls of established constant callees: a
guarded free function in the same package whose whole-declaration bound the
ordinary rules already proved as an unconditional `Θ(1)` with real evidence.
As many as the body holds are admitted, independent or nested, and each is
asked on its own. Save this example as `picks.go`.

```go
package demo

// Choose doubles a non-negative value.
func Choose(x int) int {
    if x < 0 {
        return 0
    }
    return x * 2
}

// SumPicks charges every element through Choose.
func SumPicks(xs []int) int {
    total := 0
    for _, v := range xs {
        total += Choose(v)
    }
    return total
}
```

Run `gobigo analyze picks.go`. The loop and the function each take
**Θ(1 + n)**, where `n = len(xs)`, with the exact body count of `n` and zero
over a nil or empty slice. Each body entry pays the invocation once plus the
cost of its one actual; the callee states no count, so nothing is counted twice
and no new storage claim follows from the call.

`total += Choose(v) + Choose(v+1)` and `total += Choose(Choose(v))` both prove
the same **Θ(1 + n)**. The count stays the length the slice held at range entry
rather than a multiple of it, because the callee states a bound and no count.
A body that also reads the parameter at its own fresh key qualifies with the
call, so `total += Choose(xs[i]) + v` over `for i, v := range xs` keeps the
[indexing permission](#indexing-with-the-range-key) beside this one.

The loop reads two facts about each callee beside its bound, and needs both:
the callee's own body runs to its end, and every store it makes lands in storage
that declaration owns. A cost alone cannot say either, so a guarded helper whose
guard still allows a zero divisor keeps its `Θ(1)` while the loop over it stays
unknown.

A callee outside those gates keeps the loop unknown, each on one premise: a
callee whose body may not complete, a callee that writes package storage, a
callee holding a callback, a call through a function value, a shadowed name, a
cycle, a redeclared name, a name the checker rejected, and a callee whose own
bound stays conditional. A plain scalar leaf is not an established constant
callee, so a call of one on its own keeps the body unknown too. Each call takes
exactly one actual, which must itself pass the same operand checks as any other,
so `Choose(20/v)` does not qualify.

The permission belongs to a proved direct range body and to no other state. A
call earns nothing in an indexed loop, in a branch inside a range body, in a
nested loop, or in the mixed pair, each of which keeps the body requirement it
states for itself. Two sequential range loops are not a third route: each is a
proved direct body, so a call in either reuses this same proof and the pair keeps
the sequential bound its own rule states.

### Indexing with the range key

A straight-line range body may read or store one element of the ranged
parameter at the loop's own key. Save this example as `index_sum.go`.

```go
package demo

// IndexSum adds every element of xs by its index.
func IndexSum(xs []int) int {
    total := 0
    for i := range xs {
        total += xs[i]
    }
    return total
}
```

Run `gobigo analyze index_sum.go`. The loop and the function each take
**Θ(1 + n)**, where `n = len(xs)`, with the same exact body count and
cumulative work as any other proved traversal. With a constant budget,
`gobigo check --max-time=constant index_sum.go` reports the function over
budget and exits 2 because Θ(1 + n) grows with `n`.

When the body is the canonical sum — a zeroed accumulator written `total := 0` or
as a bare `var total int` ahead of the loop, one `+=` of the element at the key
and the exact return — the declaration also proves the two constant storage
measures and a `Θ(1 + n)` total beside the time bound, as the value-range sum
does; [total space for the canonical slice
sum](storage.md#total-space-for-the-canonical-slice-sum) covers why.

The access must be the declaration's own ranged parameter at the loop's own
fresh key, matched by object identity and constant per execution. The key
stays in bounds, and nothing in the body can change the key or the length the
count names. `xs[i+1]`, `xs[0]`, another slice, the value as index, a blank
key, a reassigned slice variable, a shadowed key, a division or shift whose
divisor or count is not a checked constant, calls outside
the [guarded function rule](#calling-a-guarded-function-from-a-range-body), early
exits and branches all fall outside this rule. A division, remainder or shift
with a checked constant divisor or count does qualify here, on the same reading
[straight-line range eligibility](#straight-line-range-eligibility) states, so
`total += xs[i] / 2` and `total += xs[i] << 1` keep this bound. The exception reaches
neither nested ranges nor fixed-count bodies, nor statements around the loop,
and it never licenses an index outside this loop. A call the guarded rule admits
stands on that rule: `total += Choose(xs[i]) + v` over
`for i, v := range xs` proves there, while a call of an ordinary scalar leaf stays
refused.

### The cost of one control transfer

A direct, unlabeled `break` or `continue` whose nearest target the rules can name
reports **Θ(1)** per execution on its own statement. Save this example as
`first.go` and run `gobigo explain first.go`.

```go
package demo

// First returns the index of want in xs, or -1 when it is absent.
func First(xs []int, want int) int {
    found := -1
    for i := 0; i < len(xs); i++ {
        if xs[i] == want {
            found = i
            break
        }
    }
    return found
}
```

`First` stays unknown, and so does the loop, while the `break` takes Θ(1): the
transfer is one jump to a point the source fixes — the statement after the loop
for a `break`, the loop's continuation point for a `continue`. The claim covers
the jump alone. It performs no loop post, condition or iteration step of its own
and does none of the work the loop skips; what the loop runs after the transfer
is a question about the loop, which this says nothing about. Nor does it say
anything about how often the statement is reached, loop termination, bounds or
safety, deferred work, storage or the declaration around it.

The target is the nearest enclosing statement of the right kind, resolved through
the syntax tree and stopping at the enclosing function or closure. A `break`
targets the nearest `for`, range, `switch`, type `switch` or `select`, and a
`break` that stops at one of the last three stays unknown. A `continue` reaches
past a `switch` and a `select` to the nearest `for` or range. A range is admitted
only when the checker resolved its expression to a slice, an array or a pointer
to one, a string, a map, a receive-capable channel or an integer. A range over a
function is refused, because leaving an iterator can resume work and run its
cleanup, and a range over a type parameter, an invalid type or one this selection
did not resolve is refused too — a rejected nearest target is never skipped in
favour of an outer loop.

A shape the checker recovered is not by itself a shape the language accepts. The
range expression must be a value, not a type name written where a value belongs,
and neither its own header nor its own name may carry a checker problem. The
header is every token the statement writes before its body, so a problem on the
`:=` of `for _ := range xs` refuses the transfer even though `xs` still reads as
a slice. The name is read on the type the source wrote rather than on what
unaliasing leaves, so an operand declared twice keeps the shape of its first
declaration and is still refused. A send-only channel, one iteration variable too
many and a name declared twice each keep a usable recovered type while the
compiler rejects the loop.

Labels are outside the rule: a labeled `break` or `continue` transfers to a
statement this analysis does not resolve, and `goto` and `fallthrough` are not
transfers it reads at all. A transfer the checker reported a problem in stays
unknown as well, including one outside any loop.

## Fixed and input-dependent counts

### Fixed-count loops

The loop below runs 12 times for every call. Save the example as `fixed.go`.

```go
package demo

// Sum adds the integers from 0 through 11.
func Sum() int {
    total := 0
    for i := 0; i < 12; i++ {
        total += i
    }
    return total
}
```

Run `gobigo analyze fixed.go`. GoBigO reports `Θ(1)` for `Sum`. Run `gobigo explain fixed.go` to see the
loop's cost. Each of the 12 additions takes constant time, and the loop tests its condition 13 times.

Inside a non-generic function or method, a loop can count up or down by one. The loop must be a
direct statement of the body and declare a fresh index. For a fixed count `K`, GoBigO recognizes
these forms.

| Direction | Guard | Step |
| --- | --- | --- |
| Up, from `0` | `i < K` or `K > i` | `i++`, `i += 1`, `i = i + 1` or `i = 1 + i` |
| Down, from `K` | `i > 0`, `0 < i`, `i >= 1` or `1 <= i` | `i--`, `i -= 1` or `i = i - 1` |

Both directions execute the body `K` times and test the guard `K + 1` times. The index stops at
`K` on the way up and at zero on the way down. Neither step can overflow, even when `K` is the
maximum `int`. This countdown runs eight times:

```go
total := 0
for i := 8; i > 0; i-- {
    total += i
}
```

The body may be empty or perform supported local scalar operations. It cannot write to the index.
Replacing `i` in `total += i` with a call to an unknown function leaves the time unknown even
when the iteration count is fixed. The rule supplies no separate iteration count or space
estimate.

In the original Sum example, `for i := range 12 { total += i }` gives the same result. A loop
that needs no index, such as `for range 5 { x += 2 }`, also qualifies. Both forms require a
nonnegative integer limit and the same restrictions on the body.

Use a nonnegative integer literal or the name of an `int` or untyped integer constant that fits in
an `int`. An alias of `int` works too. For example, `const Passes = 2 * 4` lets you use `Passes`
directly. The rule excludes inline arithmetic, rune and floating-point constants, and other
integer types. If a variable hides `Passes`, the checker resolves the name to that variable and
the fixed-count proof no longer applies. Both
[fixed work per slice element](#fixed-work-per-slice-element) and
[the fixed number of scans](functions.md#a-fixed-number-of-scans) use these same headers and
limit rules.

If two declarations conflict, GoBigO rejects the constant and any count derived from it. An
omitted initializer in a constant group repeats the previous expression list. Its `iota` value
can change, but its dependencies remain. Mismatched numbers of names and expressions invalidate
every count in that declaration. Independent constants keep their proofs, including local
constants that hide a conflicting name.

At `K = 0`, setup and any initial guard check still cost Θ(1). A repeated scan needs a positive
count because otherwise the helper never runs.

### Fixed work per slice element

A loop inside another loop can still take linear time overall. Save this example
as `weighted.go` and run `gobigo explain weighted.go`.

```go
package demo

func Weighted(xs []int) int {
    total := 0
    for _, x := range xs {
        for j := 0; j < 4; j++ {
            total += j * x
        }
    }
    return total
}
```

For a slice of length `n`, the inner loop runs `n` times and performs four
additions each time. Its cost is Θ(1) per entry and Θ(n) across the scan.
The function takes **Θ(1 + n)** including setup for an empty slice.

This proof requires the counted loop to be the only statement in the range
body. Its limit must be a nonnegative integer literal or named constant, the same limit
[Fixed-count loops](#fixed-count-loops) admits. The body may read the iteration variables
but cannot assign to them. An input-dependent limit needs a separate proof.

The inner loop may also be the shorter range form over an integer limit, as in
`for _, x := range xs { for j := range 4 { total += j * x } }`, or with no index at all,
`for range 4 { total += x }`. It carries the same restrictions: a nonnegative integer limit that
fits an `int`, a fresh index or no index, and a body that cannot assign to any loop variable of
either loop. Zero is allowed, so `for range 0` still costs one fixed block per entry. The Θ(n)
above is the cumulative work of the inner loop over `n` entries. The whole scan, setup included,
stays Θ(1 + n).

A countdown also works as the inner loop. For example,
`for _, x := range xs { for i := 4; i > 0; i-- { total += i * x } }` carries the same proof.
A zero limit runs no inner passes while the entry still pays its setup, and the body keeps the
same restrictions.

### Loops over an integer parameter

Save this example as `count.go` and run `gobigo explain count.go`.

```go
package demo

func Count(n int) int {
    c := 0
    for range n {
        c++
    }
    return c
}
```

The loop and the function each take `Θ(1 + N)` in their own scope, where `N = max(0, n)`.
For `Count(5)` the increment runs five times. For `Count(0)` and `Count(-5)` the body never runs,
but the function still initializes and returns the counter. The size measures the value of the
integer. A parameter named `N` uses `M` for its size. Here `max` is mathematical notation.

GoBigO recognizes these forms in a non-generic function with one `int` parameter and one
unnamed `int` result. It reports time for the loop and the function, and there is no separate
iteration count. The declaration also states Θ(1) additional and output space per invocation;
[declaration storage for the integer traversal loops](storage.md#declaration-storage-for-the-integer-traversal-loops)
covers their rationale. With a constant budget, `gobigo check --max-time=constant count.go`
exits 2 because work grows with `N`.

- **One counter or sum.** Start at zero, written `c := 0` or as a bare `var c int`, and return
  that variable directly. The loop can use `for range n` or `for i := 0; i < n; i++`, whose post
  may add one in any of the one-step forms [Fixed-count loops](#fixed-count-loops) admits, or the
  same strict comparison written the other way around, `for i := 0; n > i; i++`. Its only
  statement advances the counter by exactly one — `c++`, `c += 1`, `c = c + 1` or `c = 1 + c` — or
  adds a fresh index with `c += i`. The index sum also works with `for i := range n`.
- **A counter that controls the loop.** Replacing `for range n { c++ }` with
  `for c < n { c++ }` gives the same bound; `for n > c { c++ }` is the same strict
  comparison written the other way around, and each of the four one-step forms
  [Fixed-count loops](#fixed-count-loops) lists for the counted index advances that controlling
  counter by one. With `c <= n`, incrementing the largest possible `int` could wrap the counter and
  prevent termination.
- **A countdown from the parameter.** A fresh local index short-declared from the parameter
  itself counts down to zero, as in `for i := n; i > 0; i--`, and the same guard written the
  other three ways that admit exactly the positive integers: `0 < i`, `i >= 1` and `1 <= i`.
  The post has to be that index's own one-step decrement — `i--`, `i -= 1` or `i = i - 1` — and a
  literal, an expression or another object cannot stand in for the parameter as the start. The
  body is then the same single step, `c++` or one of the other three spellings
  above, or `sum += i`. Each pass subtracts one and the guard stops the index at zero, so the
  index never wraps even at `n = MaxInt` and the pass count is still `N = max(0, n)`. A sum in
  the body can still overflow; that changes nothing about the count.
- **Two running values.** Start two fresh locals with integer literals. Update both in one
  assignment, in declaration order, then return either one after the loop. Each right-hand
  expression can read one of the locals or combine two such reads with `+`, `-` or `*`.

For example, the following loop computes successive terms using the previous two values.
Both expressions read the old values before either variable changes. Even if the sum overflows,
the loop still takes `Θ(1 + N)` time because neither value controls the number of passes.

```go
package demo

func Term(n int) int {
    prev, curr := 2, 3
    for range n {
        prev, curr = curr, prev+curr
    }
    return prev
}
```

The single body statement of each proved form carries `cumulative work` in `explain`.
`Result.Cumulative` names the loop kind `integer traversal`, the loop's own physical
line, the scope `one entry into the enclosing integer traversal loop`, and the size
`N` — or `M` when the parameter is named `N`. The exact count and the growth are that
size: `N` executions and `Θ(N)` with no setup term, because the loop's own setup is
not part of the body's work. The statement keeps its `Θ(1)` bound, and the cumulative
figure is that cost taken over the count rather than a replacement for it. For
`Count(0)` and `Count(-5)` the statement executes zero times and performs zero
cumulative work, while the function still takes `Θ(1 + N)`. The traversal states no
separate iteration count. The declaration states the two constant storage measures
described in [declaration storage for the integer traversal
loops](storage.md#declaration-storage-for-the-integer-traversal-loops), and no statement inside it
carries one.

A countdown takes the same figures, with a header of its own. Save this as `descend.go`
and run `gobigo explain descend.go`.

```go
package demo

// Sum adds the integers from 1 through n.
func Sum(n int) int {
    total := 0
    for i := n; i > 0; i-- {
        total += i
    }
    return total
}
```

The loop and the function each take `Θ(1 + N)` where `N = max(0, n)`, the body statement
carries `cumulative work` of `Θ(N)` over exactly `N` executions, and the comparison
carries `Θ(1 + N)` over exactly `N + 1`. For `Sum(0)` and `Sum(-3)` the body runs zero
times and the comparison runs once, while the declaration still initializes and returns
the total.

The condition expression of each proved form written as a `for` statement carries its
own `cumulative work` record in `explain` as well, and only that explicit condition
gets one. The comparison is evaluated once before every body entry and once
more when it fails, so over one entry the count is the mathematical `N + 1` — never a
machine sum — and the growth is `Θ(1 + N)` with no setup term. In an upward loop a
positive limit ends it at the limit itself: the loop control counter reaches that limit
exactly and is never advanced past it, so only that counter's increment is at stake and
it cannot overflow even at the fixed-width integer's maximum. In a countdown the index
counts down from the limit and the guard stops it exactly at zero, so only its decrement
is at stake. Either way the claim covers the loop control index alone and says nothing
about the body's own arithmetic. A nonpositive limit fails the initial check and the
loop makes no passes, yet the comparison is still evaluated once: in an upward loop the
counter stays at zero, and in a countdown the index never leaves the limit it started
at. The guard's record is explain-only, the way the halving guard's is: a generated
annotation never carries it,
while the body statement's annotation keeps stating its own `Cumulative time` and
`Executions` fields unchanged. An integer range has no condition of its own, so no
guard record is synthesized for one, and no record lands on the initializer or the
post statement.

### Byte validators under a fixed cap

This rule proves constant time per call for a byte validator that refuses
inputs over a fixed size before it scans them, even though the scan alone can
run once per byte of an arbitrarily long input. Save this example as
`bounded.go`.

```go
package demo

// IsHex reports whether text contains exactly 16 lowercase hexadecimal digits.
func IsHex(text string) bool {
    if len(text) != 16 {
        return false
    }
    for i := 0; i < len(text); i++ {
        c := text[i]
        if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
            return false
        }
    }
    return true
}
```

Run `gobigo analyze bounded.go`. GoBigO reports **Θ(1)** per invocation,
conditional on the predeclared `len` not being shadowed by a declaration in
another file of the same package, which this analysis cannot read.

The bound covers the whole declaration. The length check takes constant time
even for empty input. Only a 16-byte string reaches the loop. Each pass checks
the index against the length, reads the current byte and tests it against
literal values. The index advances by one, so there are at most 16 passes.
An invalid byte ends the scan early.

With a constant budget,
`gobigo check --max-time=constant bounded.go` reports an inconclusive result
and exits 3, because a conditional bound cannot certify a budget pass.

The rule requires a non-generic free function with one named non-blank `string`
or `[]byte` parameter and one unnamed `bool` result. The statement before the
scan is a plain `if` with no initializer or `else`, whose only statement returns
the predeclared `false`, and whose condition compares the length of the input
with a fixed cap `K`. The supported forms are `len(s) != K`, `K != len(s)`,
`len(s) > K` and `K < len(s)`. `K` is a
nonnegative integer literal or an identifier the checker resolves to an integer
constant. Rejecting only lengths below or equal to `K` still admits
arbitrarily long inputs.

The scan is the canonical indexed loop over the same input, `for i := 0;
i < len(s); i++`, with a body of one fresh byte read and one rejection `if`, or
only that rejection with its reads inline. The fresh read declares its own byte
local, and its name differs from the parameter's and the index's, so it cannot
shadow them. The rejection returns the predeclared `false`, and its condition
tests exactly the byte of that pass against integer or rune literals, combined
with `&&`, `||`, `!` and parentheses. The declaration ends by returning the
predeclared `true`. The rule excludes variable limits, computed cap expressions,
`cap`, a shadowed `len`, extra calls, mutation and ill-typed declarations.

After the length guard and before the loop, a validator can also
reject invalid UTF-8. For example, a string validator can start with
these two checks.

```go
if len(text) != 16 {
    return false
}
if !utf8.ValidString(text) {
    return false
}
```

Pass the original string to `utf8.ValidString` or the original byte
slice to `utf8.Valid`. GoBigO verifies that the qualifier refers to
`unicode/utf8`, including an aliased import. The second guard must negate
the call directly and return `false`, with no initializer or `else`.

The function still takes **conditional Θ(1)** time. In addition to the
assumption about `len`, GoBigO assumes the standard validation signature
and at most constant setup plus linear work in the capped byte length,
including for empty or invalid input. The cap must precede validation.
The validation call on its own has no such bound.

A validator can also return the result of validation directly after
the length guard.

```go
if len(text) > 64 {
    return false
}
return utf8.ValidString(text)
```

The same import and argument checks apply. The cap can be zero and must
be fixed by the source. Only the function gets the conditional **Θ(1)**
bound. The guard limits how many bytes the call can examine.

Without the guard, a string of valid digits forces the scan to visit every
byte. Its worst-case cost then grows with the input length.

## Combining traversals

### Two sequential traversals

Save this example as `totals.go` and run `gobigo explain totals.go`.

```go
package demo

func Total(left, right []int) int {
    sum := 0
    for _, x := range left {
        sum += x
    }
    for _, y := range right {
        sum += y
    }
    return sum
}
```

With `n = len(left)` and `m = len(right)`, the time per call is **Θ(1 + n + m)**.
For lengths 3 and 5, the two loops perform eight additions. Nesting the second
loop inside the first would instead perform fifteen. The leading 1 covers fixed
work even when both slices are empty.

Each loop needs its own proof of a complete traversal with constant work per element.
The statement results keep their own size definitions, so read the symbol in the
scope where it appears. Sharing a backing array does not change how many elements
each loop visits. An early exit, a change to either slice length or an unknown call
prevents this proof. The additive bound above covers two distinct parameters.

Either pass may be proved by the straight-line traversal, by the [guarded
update](#cumulative-work-per-body-statement) or by one [fixed inner
loop](#fixed-work-per-slice-element). The composition reads the established `Θ(1 + n)`
bound and body count each of those rules already published for the loop and never
proves its body again, so a body only one of them covers still composes. Neither rule
lets a body write the slice or its length: the guarded destination is a local integer
declared ahead of the loop, and the fixed inner loop's own body stays on the
straight-line allowlist. What a guard decides remains `0 to n` on its own record, so
only the visits enter the bound.

One plain `var total int` ahead of the two traversals is admitted, the same declaration
the rules already admit ahead of a single proved range loop: fixed-width storage the
language starts at zero, bounded `Θ(1)` whether the passes add into it or not. That one
declaration in the leading segment is the whole exception — a group, an explicit
initializer, another spelling of the type and a second statement are not, and a
declaration between or after the traversals stays an ordinary statement.

### Two passes over one slice

Save this example as `twice.go` and run `gobigo explain twice.go`.

```go
package demo

func Two(values []int) int {
    first := 0
    second := 0
    for _, v := range values {
        first += v
    }
    for _, v := range values {
        second += v
    }
    return first + second
}
```

With `n = len(values)`, the time per call is **Θ(1 + n)**. Both loops visit every
element, `2n` visits between them, but only one length grows, so the declaration
states the linear bound and one size rather than a sum of two. If the parameter is
already named `n`, GoBigO uses `m` for its length.

The two loops are matched to the same parameter by the checker's own object identity
and never by name. The evidence states that both traversals run in sequence over that
one slice and that the work around them leaves its length unchanged. It claims nothing
about the elements, so a body that stores through the loop's own key keeps this bound.
Each loop still keeps its own proof, its own size and its own count. A pass proved by
the [guarded update](#cumulative-work-per-body-statement) or by one [fixed inner
loop](#fixed-work-per-slice-element) composes the same way, since each still visits
every element of the slice.

A third loop, that same input nested inside itself, a reslice between the two passes,
an early exit or an unknown call leaves the declaration unproved. One plain
`var total int` ahead of the two passes is admitted the same way.

### Indexed slice sums

This sum reads each element of `xs` once. Save the example as `sum.go`.

```go
package demo

// Sum adds every element of xs by index.
func Sum(xs []int) int {
    total := 0
    for i := 0; i < len(xs); i++ {
        total += xs[i]
    }
    return total
}
```

Run `gobigo analyze sum.go` to see the time per call.

```text
sum.go
  func Sum, line 4: Θ(1 + n) (conditional)
    size: n = len(xs), measured over one invocation of the declaration
    conditional on: the predeclared name is not shadowed by a declaration in another
                    file of the same package, which this analysis cannot read
```

Run `gobigo explain sum.go` for the loop's cost. With the built-in `len`, each access is in bounds.
The loop checks the guard once even for a nil or empty slice. That accounts for the `1` in `Θ(1 + n)`.
If the parameter is named `n`, GoBigO uses `m` for its length.

The default analysis checks one file at a time. Another file could redefine `len`, so the loop and function bounds
are conditional. `gobigo check --max-time=constant sum.go` reports an inconclusive result and exits 3.

This rule requires a non-generic function with one `[]int` parameter and one unnamed `int` result.
The zeroed accumulator may be written `total := 0` or as a bare `var total int`, whose fixed-width
storage the language itself starts at zero. An initializer, a grouped declaration and a return that is
not the accumulator leave the sum unproved. The loop and return must match the example apart from names.
The loop guard admits exactly the strict comparison's two spellings, `i < len(xs)` and `len(xs) > i`, and
its post statement may add one in any of the one-step forms [Fixed-count loops](#fixed-count-loops) admits.
Changing the index, writing to the slice or adding work to the body leaves the sum unproved. The rule
supplies no separate count or space estimate.

The reverse direction proves the same bound: `for i := len(xs); i > 0; i-- { total += xs[i-1] }` gives
the loop and function the same conditional **Θ(1 + n)**. The initializer must be exactly the built-in
`len(xs)`, the guard must admit exactly the positive integers, the post must be that index's own one-step
decrement — `i--`, `i -= 1` or `i = i - 1` — and the single `+=` must read `xs[i-1]` from the same
slice. While positive the index is at most `len(xs)`, so subtracting one selects a position from
zero through `len(xs) - 1`; the guard stops the index at zero, so the decrement cannot wrap, and a
nil or empty slice performs no reads. An `i >= 0`
guard, another offset, another object or a partial update leaves the sum unproved.

The loop that starts at the last element proves the same bound:
`for k := len(xs) - 1; k >= 0; k-- { total += xs[k] }`, with the mirrored guard `0 <= k`, gives the loop
and function the same conditional **Θ(1 + n)**. The initializer must be exactly the built-in
`len(xs) - 1`, the guard must admit exactly the nonnegative integers, the post must be that index's own
one-step decrement — `k--`, `k -= 1` or `k = k - 1` — and the single `+=` must read `xs[k]` from the
same slice. A nonnegative index is at most `len(xs) - 1`, so every read is in bounds; the guard
stops the index at `-1`, so the decrement cannot wrap even where the length is the integer type's
maximum; a nil or empty slice starts the index at `-1`,
fails its first guard and performs no reads. `k > -1`, `k <= 0`, another start or offset, another object,
a post over another index and a partial update each leave the sum unproved. The two descending headers
keep their own access, so `xs[k-1]` under this one and a bare `xs[k]` under the other are each refused.
A sum can still overflow, which changes the value the total holds and not this bound.

The indexed product applies the same forward strict header — guard and post forms alike — to each of
its two loops, so `len(a) > i` and `len(b) > j` qualify like the canonical `i < len(a)` and
`j < len(b)`. A post of another stride, or over another object, leaves the product unproved. Its
accumulator takes the same two spellings. See
[7.5](../annotations/examples.md#75-nested-loops-over-independent-input-collections) for the full declaration.

### Nested slice ranges

For an outer slice of length `n` and an inner slice of length `m`, the inner loop is entered `n` times. Its body
runs `m` times per entry and `n·m` times in total. The outer statement carries `Result.NestedRanges` with both
dimensions measured at outer entry. The first two symbols in `n, m, p, q` that differ from both parameter names
identify these dimensions.

When every direct statement of the inner body has an unconditional `Θ(1)` bound, each inner traversal
costs `Θ(1 + m)`. Even an empty body still incurs range control for all `m` iterations. Including outer
setup and the `n` traversals gives `Θ(1 + n·(m + 1))`. The two sizes may differ.

The inner range reports `Θ(1 + m)` and `Iterations: m (per outer iteration)`.
Each direct statement in the inner body contributes `Θ(n·m)` over one outer
traversal. If the pair fails this proof, the inner range stays unknown and
those cumulative results are absent.

The outer range must appear directly in a non-generic function or method. Its only body statement must be a
range over a different slice parameter. Both slices must have fixed-width scalar elements. Iteration variables
must be fresh or omitted. The inner body must complete without changing either slice or writing to iteration
variables. Calls, indexing, division, early exits and branches fall outside this rule. The function
inherits the bound only if surrounding statements are straight-line, constant-time scalar operations
that touch neither slice, plus the one plain `var total int` prelude described in
[Two sequential traversals](#two-sequential-traversals). Reassigning either slice before the loop
prevents a function-wide proof.
The loop still has a local bound based on the lengths at outer entry.
See [the annotation specification](../annotations.md) for details.

### Mixed range and indexed traversals

One plain range and one strict indexed loop can nest in either order. Save this example as
`mixed.go` and run `gobigo explain mixed.go`.

```go
package demo

func Mixed(a, b []int) int {
    total := 0
    for _, x := range a {
        for j := 0; j < len(b); j++ {
            total += x * b[j]
        }
    }
    return total
}
```

With `n = len(a)` and `m = len(b)`, the declaration and the outer loop take
**Θ(1 + n·(m + 1))**, conditional on the built-in `len` the indexed header reads, and the inner loop
takes **Θ(1 + m)** per outer visit under the same one assumption. Each of the `n` outer visits enters
the inner traversal once, so the pair performs `n·m` body visits. With the indexed loop inner, its
guard is evaluated `m + 1` times under each outer visit — `m` true and one false at the stop — so the
pair evaluates it `n·(m + 1)` times in total. With the indexed loop outer, that guard is evaluated
`n + 1` times in total, and the inner range still runs its `m` body visits per outer entry. When the
outer slice is empty the pair still pays a constant: the outer header's first check,
the accumulator's setup and the return, which is the leading 1 and no part of `n` or `m`. An empty
inner slice still leaves the `n` inner setups and final control steps, so the pair costs Θ(1 + n) and
never reads as Θ(1 + n·m).

The bound rests on the built-in `len` the indexed header reads, the one premise an indexed length read
carries, and the guard's own proved constant bound decides the pair's certainty. In file mode nothing
rules out an unchecked sibling shadowing it, so the declaration and both loops stay conditional. Under
[`--package`](../cli.md#package-analysis), when the intact active set passes the existing package
safeguards and settles this `len` premise — no type-checking gap anywhere in the checked set, and no
declaration binding the name `len` — the premise settles on a copy of that guard: the declaration, the
outer loop and the inner loop become established, carrying the active-set evidence in place of the
premise, with no assumption left and the dimensions and symbols exactly as the conditional form states
them. A sibling declaration that binds the name `len` — a parameter is enough — keeps the name occupied,
the len key's settlement is refused and the pair stays conditional under the package's restated premise,
while a sibling that declares `len` as a function is a real shadow: the guard no longer reads the
built-in and the pair states nothing. The settlement reaches only the guard's own constant bound: no
growing bound settles anywhere here, no other consumer changes, and no record rides along.

The roles follow the loops, never the spelling. The range loop ranges over one of the declaration's
two `[]int` parameters and the indexed loop guards on the built-in `len` of the other, both matched by
the checker's own object identity, and the outer loop is whichever of the two is the declaration's own
statement. A pair whose signature spells the parameters in the opposite order states the same bound in
the same symbols, and so does the indexed-outer version of the example, `for i := 0; i < len(a); i++`
around `for _, y := range b`, because the outer size is the length of the parameter the outer loop
traverses and the inner size the length of the other. The first two symbols in `n, m, p, q` that differ
from both parameter names identify the two sizes, the same choice [nested slice
ranges](#nested-slice-ranges) makes.

The pair states its inclusive time and nothing else. The indexed product's outer loop carries
`Result.Indexed` with its iteration counts and the nested pair's outer range carries
`Result.NestedRanges`, but here the two loops are different kinds, so neither record describes them,
and no body count, cumulative work or storage record rides along either. Only the declaration and the
two loops take a result from this rule: the declaration and the outer loop state the product and the
inner loop states Θ(1 + m). The other statements are not covered by it, so each keeps the bound its own
rule gives, when any rule gives it: the `var total int` prelude takes Θ(1) from the var-declaration
rule, not from the pair, and a statement no rule covers stays unknown.

The proof keeps the shapes the two component rules already state, and adds no wider one:

- The declaration is a non-generic free function: a receiver of any kind refuses it, because the proof
  reads the declaration's two parameters and nothing of the receiver. It keeps the indexed pair's
  three-statement shape: a zeroed accumulator written `total := 0` or as a bare `var total int`, the
  pair, and the exact return of that accumulator, with one unnamed plain `int` result.
- The declaration takes exactly two distinct parameters, each written `[]int` and resolved to a slice
  of fixed-width scalar elements. Both loops traverse the declaration's own parameters: the range over
  one, and the indexed loop's guard over the other.
- The outer body holds exactly one statement, the other loop. The range header omits or declares fresh
  iteration variables, and the indexed header keeps exactly the strict forms
  [Indexed slice sums](#indexed-slice-sums) admits: the zero start, the strict comparison in either
  spelling over the built-in length, and a post that adds one in any of the one-step forms
  [Fixed-count loops](#fixed-count-loops) admits.
- Every direct statement of the inner loop's body is straight-line fixed-width scalar work with an
  unconditional, evidenced Θ(1) bound, on the allowlist [straight-line range
  eligibility](#straight-line-range-eligibility) describes. The one admitted element access is the
  indexed slice at the indexed loop's own index, which the body may read or store through. A call, a
  conversion, a branch, an early exit, a division, a remainder, a shift and a write to either loop
  variable are each outside the rule.
- Rebinding or reslicing either parameter, a statement around the pair, a type problem in the
  declaration and a shadowed `len` each refuse it, and the refusal scopes to that declaration: an
  independent healthy declaration beside it keeps its own bound.

Both loops terminate because neither depends on anything the body can change: neither slice changes
length, the range ends at its entry length, and the index starts at zero and increments by one only
below the indexed slice's length, so it stops at that length, at most `MaxInt`. Any indexed element
access uses the guarded index, and fixed-width arithmetic on the accumulator cannot change either
loop's control.

With a constant budget, `gobigo check --max-time=constant mixed.go` reports an inconclusive result and
exits 3, because a conditional bound cannot certify a budget pass. The same check under `--package`,
where the intact active set settles the premise, states the established nested bound, and for this
example — a directory holding no other declaration over budget and no diagnostic of its own — the
established nested bound exceeds the constant budget, so the check exits 2. A set that keeps the
premise unsettled leaves this declaration inconclusive, so this example alone still exits 3 as the
file does.

### Adjacent swaps

This version of bubble sort makes every pass, even on sorted input.
Save it as `order.go` and run `gobigo explain order.go`.

```go
package demo

func Order(data []int) {
    for pass := 0; pass < len(data); pass++ {
        for k := 0; k+1 < len(data)-pass; k++ {
            if data[k] > data[k+1] {
                data[k], data[k+1] = data[k+1], data[k]
            }
        }
    }
}
```

For four elements the passes compare 3, 2, 1 and 0 neighboring pairs.
That makes six comparisons whether the input needs six swaps or none.
For `n` elements the count is `n·(n-1)/2`. Each comparison and swap costs
constant time. Even an empty slice tests the outer guard once.

The function and outer loop therefore take **Θ(1 + n²)**, conditional
on the built-in `len`. A constant-time budget stays inconclusive. The
inner loop runs a different number of times on each pass, so it has
no independent time bound here.

GoBigO also accepts a length saved with `:=` before the loops, the
equivalent guard `k < length-pass-1`, the reverse comparison `<`, and
a final return of the same slice. The outer header admits exactly the strict
comparison's two spellings, `pass < len(data)` and `len(data) > pass`, or
`pass < length` and `length > pass` with a saved length; the inner header
keeps the `<` spelling. The rule requires one `[]int` parameter
and a parallel swap of the two compared elements. An early stop after
a pass without swaps changes the best case and falls outside this rule.

### Selection sort

Selection sort scans the remaining suffix to choose where to swap.
Replace the [bubble sort example](#adjacent-swaps) in `order.go` with
the following function and run `gobigo explain order.go` again.

```go
package demo

func Order(data []int) {
    for pass := 0; pass < len(data); pass++ {
        chosen := pass
        for k := pass + 1; k < len(data); k++ {
            if data[k] < data[chosen] {
                chosen = k
            }
        }
        data[pass], data[chosen] = data[chosen], data[pass]
    }
}
```

The selected index starts at the current position. Each update stores an
index from the same suffix, so both swap positions stay in bounds.
Each pass ends with a swap, even if both positions are the same.

For `n = len(data)`, the passes make `n·(n-1)/2` comparisons in total.
The function and outer loop take **Θ(1 + n²)** under the same assumption
about the built-in `len`. A reversed comparison selects the largest remaining
element at the same cost. The length may be saved before the loops and
the function may return the same slice. The outer header admits exactly
the strict comparison's two spellings, `pass < len(data)` and
`len(data) > pass`, with the built-in length or a saved length. An extra
update of the selected index or an early exit prevents this proof.
