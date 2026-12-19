# Calls and returns

[Analysis guide](../analysis.md) · [All documentation](../README.md)

A call includes work done by the callee. A return also accounts for computing the result.

## Calls with a known cost

### One call, one leaf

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

A leaf can take zero or more named, fixed-width scalar parameters. Its
signature fixes the argument count. Every argument must independently have
established constant cost, including arguments the function ignores.
For example, `Add(x, 1)` qualifies when `Add` returns the sum of two integers.
`Add(x, len(xs))` stays unknown because the cost of `len(xs)` is conditional.
A single call supplying several results also falls outside this rule.

A leaf can use numeric and Boolean constants whose values the type checker
knows. With `const limit = 10`, a helper returning `x < limit` can qualify.
Changing the declaration to `var limit = 10` makes the helper read mutable
package storage and leaves the call unknown. GoBigO checks what each name
refers to, including `true` and `false`.

A third function calling `Next` would still see an unknown call cost because
`Next` calls another function. With [package analysis](../cli.md#package-analysis), moving `Twice` into
an active sibling file preserves the call bound. Only `Twice` meets the storage rule.
Run `gobigo explain call.go` for the evidence.
This excerpt comes from `gobigo analyze call.go`.

```text
call.go
  func Next, line 4: Θ(1)
  func Twice, line 9: Θ(1)
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
```

### Returning the result of a slice scan

Save both functions in `total.go` and run `gobigo explain total.go`.

```go
package demo

func Total(values []int) int {
    return sum(values)
}

func sum(items []int) int {
    total := 0
    for _, v := range items {
        total += v
    }
    return total
}
```

Passing `values` copies a slice descriptor. The helper visits every element,
so `Total` takes **Θ(1 + n)** with `n = len(values)`. The return and the call
show the same work at different levels. Adding those costs would count the
scan twice.

Each function must take one named `[]int` parameter and return one unnamed
`int`. The direct return passes the caller’s slice parameter unchanged.
GoBigO needs an established linear traversal in the helper. A subslice, a
function variable or a second forwarding call falls outside this rule.

Move `sum` to `sum.go` in the same package. Now use
`gobigo explain --package total.go` to resolve the helper. The report still
shows only the selected file. Without `--package`, the caller's cost is unknown.

#### A fixed number of scans

Eight passes over a slice still take linear time. Add this function beside `sum` above.

```go
func EightPasses(values []int) int {
    total := 0
    for i := 0; i < 8; i++ {
        total += sum(values)
    }
    return total
}
```

For `n = len(values)`, each call traverses `n` elements. The loop performs eight such
traversals, so both the loop and the declaration take Θ(1 + n). The constant-time
budget reports a violation. The addition includes the cost of one call.

This proof requires a fresh counter starting at zero, a positive integer literal
as the exclusive limit, a unit increment and a single addition to the accumulator.
The helper must be a proven scan of the same slice. An unknown callback still has
unknown cost, even when the loop count is fixed.

### Two modeled standard operations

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

## Returning a value

### Constant string returns

```go
const product = "GoBigO"

func Banner() string { return product + " help" }

type Timeout struct{}

func (Timeout) Error() string { return "request timed out" }
```

The compiler can determine both messages before the program runs. GoBigO reports `Θ(1)` per
invocation for both declarations. Both declarations are non-generic and take no parameters.
Each has one unnamed `string` result and a single return statement. A quoted or raw literal also qualifies.

For methods, GoBigO also checks the cost of passing the receiver. It accepts a
pointer to a local, non-generic named type. A value receiver can be a fixed-width
number, a boolean or a struct with a fixed cost per field. Each field must be a
number, boolean, string, slice, map, channel, pointer or interface.

```go
type Failure struct{ msg string }

func (e Failure) Error() string { return e.msg }
```

The type fixes the number of fields to copy. Passing `Timeout` copies no fields.
Passing `Failure` copies one string descriptor, regardless of the message length.
The [direct return rule](#direct-returns-of-existing-values) also accounts for
returning `e.msg`, so `Error` takes Θ(1) time.

GoBigO checks even unused fields. A nested struct, array, function or unresolved
field type falls outside this rule. A type error in the struct declaration also
prevents the proof, even if the checker recovered some fields. The rule excludes
generic receivers and value receivers whose underlying type is a slice, map or string.

Concatenating text at runtime falls outside the constant-string rule. It also excludes
calls and conversions, even when the checker can fold them in isolation. For example,
`min("a", "b")` could call a function named `min` in another file. The proof applies
to the declaration alone.

### Converting a string-backed value

A Go error type can store its message directly as a string.

```go
package demo

type Message string

func (m Message) Error() string { return string(m) }
```

Save this as `message.go` and run `gobigo explain message.go`. The conversion
passes a fixed-size string descriptor. The method, return and conversion each
take **Θ(1)** time, conditional on `string` referring to the predeclared type.

The same rule covers a function with one string parameter and the same direct
return. Converting a byte slice or encoding a rune requires a different analysis.

### Direct returns of existing values

Returning a slice passes its descriptor. The number of elements makes no difference to
the time for this return. Save the following as `record.go` and run `gobigo explain record.go`.

```go
package demo

type Record struct{ data []byte }

func (r *Record) Data() []byte { return r.data }
```

Both `Data` and its return statement take Θ(1). The caller receives a slice sharing
the original backing array. Copying elements or processing the result is separate work.

The same reasoning applies to an existing string, map, channel, pointer or interface
value. The only statement must return a variable or a resolved field path. Its type
must match the single unnamed result exactly. The function must be non-generic and
non-variadic. Each parameter must have fixed scalar or descriptor cost. Methods follow
the [same receiver restrictions](#constant-string-returns) as constant-string returns.

This rule excludes calls, indexing and conversions to an interface. A returned slice
expression is a separate case, covered by
[the subslice rule](#returning-a-subslice-or-substring). It establishes no storage
bound and makes no allocation guarantee.

A direct `return nil` is a separate case. For example, `func Close() error { return nil }`
returns a fixed-size interface value. The same rule covers pointers, slices, maps and channels
under the input and receiver restrictions above. Both the declaration and the return take
**conditional Θ(1)** because an unchecked file could shadow [`nil`](branches.md#comparisons-with-nil).
The constant-time budget stays inconclusive. A function calling `Close` needs its own proof.

### Returning a subslice or substring

Save this as `window.go` and run `gobigo check --max-time=constant window.go`.

```go
package demo

func Window(values []int, lo, hi int) []int {
    return values[lo:hi]
}
```

`Window` passes the budget. The function and its return statement take
**Θ(1)** time. The bounds checks and the fixed-size descriptor cost constant
time. The view shares the original data. This proof makes no claim about
valid indices or how much memory the view keeps alive.

The [direct return restrictions](#direct-returns-of-existing-values) apply.
GoBigO checks every layer of a view, including `values[lo:hi][:0]`, `s[lo:]`
for an existing string, and `r.data[1:]` for a field. The base must be an
existing slice or string of the result type. A call that computes the base
or a bound whose cost is unknown keeps the return unknown.

Omitted bounds add no assumptions. Writing `values[:len(values):cap(values)]`
uses two built-ins, so both assumptions apply and the budget stays inconclusive.

### Returning an address

Save this as `block.go` and run `gobigo check --max-time=constant block.go`.

```go
package demo

type Block struct{ Data [4096]byte }

func (b *Block) DataPtr() *[4096]byte {
    return &b.Data
}
```

For a valid receiver, `DataPtr` returns one pointer in **Θ(1)** time and meets
the budget. The array stays in place. Increasing its length leaves the cost
of taking its address unchanged.

The [same signature restrictions](#direct-returns-of-existing-values) apply.
GoBigO accepts a field path through a pointer receiver or pointer parameter,
and the address of a package variable or one of its fields. A composite
literal such as `&Block{}` constructs a new value and needs a separate proof.
