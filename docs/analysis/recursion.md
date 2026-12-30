# Shrinking inputs and amortized work

[Analysis guide](../analysis.md) · [All documentation](../README.md)

Track what changes from one step to the next. A shrinking integer, a recursive call and a
sequence of increments need different arguments.

## Integer loops

### Halving an integer

For `for n > 1 { n /= 2 }`, GoBigO counts body entries and guard evaluations separately.
Writing `n = n / 2` gives the same result, and so do `n >>= 1` and `n = n >> 1`. The guard may be
written `n > 1` or `1 < n`, or `n >= 2` or `2 <= n`. Both pairs admit exactly the same values, so
all four spellings state the same two counts and the same bound, and the evidence names the
threshold the source really compares against rather than one spelling of it. Every reference
to the parameter — the guard's operand, the assignment's destination and the halving's source —
must resolve to the same fixed-width integer object, matched by the checker's own identity rather
than by name, and the halving must use the integer literal 2 or the integer literal 1 as its
divisor or shift count; a name that denotes one of those values is not the literal and falls
outside this rule. The loop must appear directly inside a non-generic function or method, with no
initializer or post statement. A left shift, a shift by any other count, a different divisor, a
local copy or a guard over any other value falls outside this rule too.

The guard admits only values of at least two, so every operand the shift acts on is positive
there, and on positive values a right shift of one place is the floor of half of it and agrees
with integer division by two. Every executed shift therefore yields a value of at least one that
is strictly smaller and reaches one where the guard fails. The counts are the same for all four
spellings, and the evidence names the right shift the source performs instead of a division it
does not carry.

The size uses the value at loop entry. Earlier work might have changed the parameter.
`N = max(1, n)` keeps the logarithm defined even for nonpositive inputs. GoBigO uses `M` if the
parameter is named `N`. The formula describes the source program without running it.

For the single-statement loop, the function inherits the loop's time when the loop comes first
and the only following work is an optional return of that parameter or an integer literal.
See the [worked report](../analysis-report.md#halving-an-integer).

The declaration that lifts that bound also states two constant storage measures when it takes one plain `int`
parameter and returns one unnamed plain `int` explicitly: both are `Θ(1)` per invocation, because every pass halves
the one parameter in place and the closing return hands back that parameter or an integer literal. A second parameter,
a method, a named or absent result and a wider type keep that time bound and state no storage measure.
[Declaration storage for the halving loops](storage.md#declaration-storage-for-the-halving-loops) covers the details.

A second form counts the steps. Save this example as `halves.go` and run `gobigo explain halves.go`.

```go
package demo

func Halves(n int) int {
    steps := 0
    for n > 1 {
        n /= 2
        steps++
    }
    return steps
}
```

For `Halves(9)`, the successive values are 9, 4, 2 and 1. The division and increment each run
three times. The guard runs four times. At `n <= 1` only the initial guard runs inside the loop.

The counter form requires a non-generic function with one `int` parameter and one unnamed `int`
result. A fresh counter starts at zero, written `steps := 0` or as a bare `var steps int`, advances
once each pass alongside the halving and is returned directly. The halving step accepts the same
four spellings, and the counter accepts the one-step increment in any of its spellings: `count++`,
`count += 1`, `count = count + 1` or `count = 1 + count`. The two body statements may appear in
either order; other work prevents this proof.

| Operation | Exact count per loop entry | Cumulative time |
| --- | --- | --- |
| Halving assignment | `⌊log₂ N⌋` | `Θ(log₂ N)` |
| Counter increment, when present | `⌊log₂ N⌋` | `Θ(log₂ N)` |
| Guard comparison | `⌊log₂ N⌋ + 1` | `Θ(1 + log₂ N)` |

`Result.Halving` holds the counts. Each operation must also have established constant cost.
With that evidence the loop takes `Θ(1 + log₂ N)` per entry. A matching function takes the same
time per call and exceeds a constant budget, and it states the same two `Θ(1)` storage measures
per invocation, its passes reusing the parameter and the counter in place. Growth is in the
numeric value of the input under the fixed-width integer cost model.

`Result.Cumulative` reports work over one loop entry, excluding setup. Statement annotations show
`Cumulative time` and `Executions` for each body statement. The guard's cumulative time appears
only in `explain`. These figures explain the loop's inclusive cost and are never added to it again.

### Fixed-base digit loops

A loop that divides a positive integer by a fixed base removes one digit per pass.
For example, `105` becomes `10`, then `1`, then `0`. The loop below takes three passes and returns `6`.

```go
package demo

func DigitTotal(value int) int {
    total := 0
    for value > 0 {
        total += value % 10
        value /= 10
    }
    return total
}
```

Save the example as `digits.go` and run `gobigo analyze digits.go`.

```text
digits.go
  func DigitTotal, line 3: Θ(1 + log₂ N)
    size: N = max(1, value), measured over one invocation of the declaration
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
```

The same bound holds per loop entry. The base changes the logarithm by a constant factor.
Zero and negative inputs still pay for one guard check.

Replace the addition with a count that advances by one to count passes: `total++`, `total += 1`,
`total = total + 1` or `total = 1 + total`, and the count stays first in the body. The divisor
must be a decimal literal from 2 through 36 without separators or leading zeros, and the division
may be written either as the compound `n /= K` or as the plain assignment `n = n / K` with the same
parameter as both target and dividend. For a sum, the remainder must use that same base.
The guard, both updates and the return must refer to the original parameter
and local accumulator as shown. This rule makes no exact halving or pass count claim.

The guard admits exactly the positive integers and may be written `n > 0`, `0 < n`, `n >= 1`
or `1 <= n`. Admitting zero would prevent progress: at zero neither a division nor a shift
changes the value, so a guard such as `n >= 0` could let the body run forever. The parameter
is matched by the checker's own object identity, so a named constant, another variable or a
shadowed copy falls outside the rule.

The rule also recognizes a count-first bit-length loop, which keeps the same shape as the digit
form: one `int` parameter, a fresh `int` accumulator written `total := 0` or as a bare
`var total int`, the loop and a direct return of that accumulator. It accepts the body
`for n > 0 { count++; n >>= 1 }` under any parameter and accumulator names and any of the four
guard spellings above, with the right shift written either as the compound `n >>= 1` or as the
plain assignment `n = n >> 1`:

```go
package demo

func BitLength(n int) int {
    count := 0
    for n > 0 {
        count++
        n >>= 1
    }
    return count
}
```

The shift must move the same parameter right by the bare literal 1, written either as the compound
`n >>= 1` or as the assignment `n = n >> 1`; `n >>= 2`, a left shift, a shift of a different object,
a named constant and a shadowed copy of the parameter fall outside this rule, as does a counter
advanced by a sum such as `count += n % 2` instead of one of the one-step counts above. The body never
runs for `n <= 0` and runs exactly once at `n = 1`, unlike the exact-halving guard `n > 1` above,
which runs zero times at one; `n = 2` and `n = 3` each run twice and `n = 4` runs three times,
because a positive one-bit shift strictly decreases toward zero. GoBigO proves Θ(1 + log₂ N) per
loop entry and per invocation for `N = max(1, n)`, using `M` when the parameter is named `N`, and
the evidence names the right shift, the guard, the increment and the decrease without claiming an
exact halving count.

The declaration also states Θ(1) additional and output space per invocation, covered with
their rationale in [declaration storage for the digit, bit-length and squaring
loops](storage.md#declaration-storage-for-the-digit-bit-length-and-squaring-loops).

### Safe doubling loops

A doubling loop is safe only while every pass keeps the product inside the value's own
range. The guard below compares the product against the parameter halved, and that is what
makes the bound hold for every input, including the largest `int`.

```go
package demo

func FloorPower(n int) int {
    p := 1
    for p <= n/2 {
        p *= 2
    }
    return p
}
```

Save the example as `doubling.go` and run `gobigo explain doubling.go`, or run
`gobigo explain examples/doubling.go`, where the catalog ships this exact function as
[examples/doubling.go](../../examples/doubling.go). Both the function
and the loop take **Θ(1 + log₂ N)** time for `N = max(1, n)`. A pass happens exactly while
twice the current product is still at most `n`, so for `n = 20` the product runs 1, 2, 4, 8
and 16: four passes and five guard evaluations. For `n <= 1` the halved value is at most
zero while the product is one, so the body never runs and only the failed guard is paid
for. On a 64-bit `int` the largest value is `2^63 − 1` and its halved value is `2^62 − 1`,
so the last admitted doubling produces `2^62` and the guard then fails: 62 passes. With a
constant-time budget, `gobigo check --max-time=constant doubling.go` reports a violation
and exits 2.

The rule requires one `int` parameter, one unnamed `int` result, and a body of exactly
three statements: a fresh `int` local seeded with the integer literal `1`, the loop with no
initializer or post statement, and a direct return of that local. The guard may be written
`p <= n/2` or `n/2 >= p`, because both spellings state the same comparison. The other
arrangement of the same two operands, `n/2 <= p`, states the reversed comparison, which does
not imply that twice the product stays within the parameter and so cannot rule out an
overflowing doubling. It stays unknown. The update may be written `p *= 2`, `p = p * 2`,
`p <<= 1` or `p = p << 1`; the multiplication and the shift form double the same value, and
the evidence names the operation the source really performs.

Every operand is matched by the checker's own object identity, so a package-level variable,
a shadowed copy of the parameter and a named constant all fall outside the rule. The
divisor has to be the bare integer literal `2`, the initializer the bare literal `1`, and
the doubling factor the literal `2` or, for a shift, the literal `1`; a name that denotes
one of those values is not the literal. The declaration must also type-check without a gap,
since a subtree the checker reported a problem in has no established cost.

GoBigO uses `M` when the parameter is named `N`. A product local named with the symbol the
size takes leaves the bound unknown, because one letter would then name two quantities.

Time is **Θ(1 + log₂ N)** per invocation and per loop entry. The declaration also states
its logical storage, proved from the same verified shape independently of that bound; the
two measures and what they rest on are covered by
[declaration storage for a safe doubling loop](storage.md#declaration-storage-for-a-safe-doubling-loop).
The loop statement carries no storage measure, and the rule publishes no exact pass or
guard count, no cumulative work, and no total, stack or allocation figure. The growth is
measured in the numeric value of the parameter rather than in the length of an encoding of
it. A guard that admits the product up to `n` itself is not proved: on a 64-bit `int`, at
`p = 2^62` the next doubling would pass the largest `int`, so a loop whose count wrapped
proves nothing. Those shapes, and every other guard, update, divisor or initializer, stay
unknown, and they state no storage figure either. See the
[halving rules](#halving-an-integer) for the shrinking form.

### Exponentiation by squaring

Each pass removes the lowest bit of a positive exponent. For example, an exponent of
13 goes through 6, 3, 1 and 0. The loop runs four times and multiplies the result three times.

```go
package demo

func Power(base, exponent int) int {
    result := 1
    for exponent > 0 {
        if exponent&1 == 1 {
            result *= base
        }
        base *= base
        exponent >>= 1
    }
    return result
}
```

Save this as `power.go` and run `gobigo explain power.go`. Both the function and the loop
take **Θ(1 + log₂ N)** time for `N = max(1, exponent)`. A nonpositive exponent still costs
one guard check. With a constant-time budget, `gobigo check --max-time=constant power.go`
reports a violation and exits 2.

The loop guard admits exactly the positive exponents and may be written `exponent > 0`,
`0 < exponent`, `exponent >= 1` or `1 <= exponent`. Admitting zero would prevent progress: at
zero the shift never changes the exponent, so a guard such as `exponent >= 0` could let the
loop run forever. The exponent is matched by the checker's own object identity, so a named
constant, a different variable or a shadowed copy falls outside the rule. The low-bit test
admits `exponent&1` compared by `== 1` or `!= 0`, with the comparison literal on either side,
because the mask yields only zero or one; `exponent&1 == 0` and `exponent&1 != 1` instead test
the even exponents. The final shift may be written `exponent >>= 1` or `exponent = exponent >> 1`.

This rule covers the fixed-width `int` operations shown above. Overflow can change the
product but cannot affect the shift or the next loop test. The bound describes the work
even when the mathematical result does not fit in an `int`. GoBigO uses `M` when the exponent
is named `N`. If the base or result already uses the chosen symbol, the bound stays unknown.

This shape states the same two constant storage measures per invocation as the digit and
bit-length loops above. The [declaration storage for the digit, bit-length and squaring
loops](storage.md#declaration-storage-for-the-digit-bit-length-and-squaring-loops) covers
the rationale for all three.

## Recursive calls

### One halving recursion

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

The same proof covers a guarded one-bit right shift in place of the division. For a
matching predeclared `int` -> `int` or `uint` -> `uint` signature, the closing step may be
`return 1 + Depth(n >> 1)`, where the shift count is the bare literal 1:

```go
func Depth(n int) int {
    if n <= 1 {
        return 0
    }
    return 1 + Depth(n >> 1)
}
```

For every value above one, one place of right shift is the floor of half and strictly
smaller, exactly the argument the division form passes, so `T(n) = T(⌊n/2⌋) + Θ(1)`
unrolls the same way into `1 + ⌊log₂ N⌋` invocations and peak frames with `N = max(1, n)`.
Zero and one stop at the guard, a negative input never reaches the shift, and the maximum
`int` or `uint` shrinks like any other value above one. The evidence names the right shift
the source carries instead of a division it does not, and claims no `int`-specific range
behaviour.

The base guard may be written `n <= 1`, `1 >= n`, `n < 2` or `2 > n`, and one of these four
spellings is required even for `uint`: all four admit exactly the values at or below one, so
they all state the same base case, the same counts and the same bound, and the evidence names
the mathematical condition rather than one spelling of it. Only the exact bare `1` or `2`
literal each spelling is written with qualifies; a named constant, a different variable and
any other comparison fall outside the rule. The shift rule stops at this shape. A zero guard
with a shift stays unknown, because a right shift of a negative `int` can leave it at `-1`
forever. Division,
decrement and the signed zero-guard recursion stay `int`-only, so the `uint` forms of `n/2`,
`n-1` and `n == 0` are unknown, a mixed `int`/`uint` signature is unknown, and a shift by
another count, a left shift, a named constant and a shadowed operand fall outside the rule as
they do for the division.

This excerpt comes from `gobigo analyze recursion.go`.

```text
recursion.go
  func Depth, line 4: Θ(1 + log₂ N)
    size: N = max(1, n), measured over one invocation of the declaration
    additional space: Θ(1 + log₂ N) per invocation
    output space: Θ(1) per invocation
    stack space: Θ(1 + log₂ N) per invocation
```

### Decreasing by one

A single recursive call can still take linear time. Save this example as `sum.go`.

```go
package demo

func SumTo(n int) int {
    if n <= 1 {
        return 1
    }
    return n + SumTo(n-1)
}
```

`SumTo(4)` visits 4, 3, 2 and 1. Each call does constant work around one smaller call.
With `N = max(0, n)` the peak is exactly `max(1, N)` active frames, including the base case.
Even a negative input uses one frame. Overflow in the sum on the way back cannot change
the number of calls.

`gobigo analyze sum.go` reports the stack once as part of additional space.

```text
sum.go
  func SumTo, line 3: Θ(1 + N)
    size: N = max(0, n), measured over one invocation of the declaration
    additional space: Θ(1 + N) per invocation
    output space: Θ(1) per invocation
    stack space: Θ(1 + N) per invocation
```

The same rule covers a base of `0` or `1` and a final step of `n + F(n-1)`, `1 + F(n-1)`
or `n * F(n-1)`. The guard must be one of `n <= 1`, `1 >= n`, `n < 2` and `2 > n`, and `F`
must resolve to this function. As with halving, the bound applies to the declaration alone.
Two recursive calls, mutual recursion and arbitrary helpers need separate proofs.

### Stopping at zero

Save this example as `power.go` and run `gobigo explain power.go`.

```go
package demo

// Raise uses one recursive call per nonzero exponent.
func Raise(base, exponent int) int {
    if exponent == 0 {
        return 1
    }
    part := Raise(base, exponent/2)
    if exponent%2 == 0 {
        return part * part
    }
    return part * part * base
}
```

For an exponent of `-9`, the calls visit `-9`, `-4`, `-2`, `-1` and `0`.
Go divides integers toward zero. Even the minimum `int` shrinks safely.
The multiplication happens after the recursive call, so overflow cannot
change the number of calls. The proof describes cost and makes no claim
about the returned value for negative exponents.

For `N = 1 + abs(exponent)`, the peak is exactly `1 + ⌈log₂ N⌉` logical
frames, including the base case. The magnitude is mathematical. The program
never computes `abs`. GoBigO uses `M` if the exponent is named `N`.

Time and additional space are both **Θ(1 + log₂ N)** per invocation.
The stack is counted once in additional space. Output space is **Θ(1)**.
The function exceeds a constant-time budget.

The same argument applies to `func Bits(n int) int` with a guard that
returns `0` when `n == 0` and a final `return 1 + Bits(n/2)`. Both forms
require a single direct self-call. Shifting a negative integer to the right
can leave it at `-1` forever, so the proof requires division by two. One halving
recursion above admits a right shift only behind the `n <= 1` base guard and the
three spellings equivalent to it, where no negative value reaches it; a
shift behind a zero guard stays unknown.

## Cost across a sequence

### Amortized time for binary carries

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
