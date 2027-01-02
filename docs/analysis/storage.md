# Logical storage

[Analysis guide](../analysis.md) · [All documentation](../README.md)

Use these examples to separate working memory, returned data and the total storage allocated
across a call. GoBigO counts logical elements and call frames. The estimates exclude
physical stack and heap bytes, spare capacity and the timing of garbage collection.

## Space per invocation

For supported straight-line scalar functions, `analyze`, `explain` and the annotation summary
show two measures. Both are `Θ(1)`.

- **Additional space** covers the logical call frame and working storage, excluding inputs and the result.
- **Output space** covers the returned scalar.

GoBigO proves each measure independently of time and omits unknown measures.
Use `explain` to see the evidence.

This rule covers non-generic functions without receivers or variadic parameters. It accepts zero or more
fixed-width scalar inputs, one unnamed scalar result and straight-line local scalar operations ending in
an explicit return. A function can consist of the return alone. Calls, loops and branches fall outside
this rule.

For [supported recursive calls](recursion.md#recursive-calls), additional space already
includes the peak stack. Count it once. For example, a [recursion that halves its input
to zero](recursion.md#stopping-at-zero) uses logarithmic stack space even though it
returns a single scalar.

## Declaration storage for a safe doubling loop

The [safe doubling loop](recursion.md#safe-doubling-loops) proves Θ(1 + log₂ N) time and,
separately, the logical storage of one invocation of the declaration. `analyze`, `explain`
and the annotation summary show two measures for it, both `Θ(1)`.

- **Additional space** is Θ(1): one logical call frame, the one fixed-width `int` product
  the loop reuses in place, and the bounded scalar temporaries the guard and the doubling
  evaluate.
- **Output space** is Θ(1): the declaration returns that one `int`.

Both measures are established and unconditional, and this rule proves them from the
declaration shape independently of the time bound. For this rule the record states no
total, stack, cumulative allocation or per-loop storage, and no statement inside the
declaration carries a storage measure. The wrap-prone guards and every other near miss of
this rule stay unknown and state no storage figure.

## Declaration storage for the digit, bit-length and squaring loops

The [fixed-base digit loop](recursion.md#fixed-base-digit-loops), its count-first
[bit-length form](recursion.md#fixed-base-digit-loops) and
[exponentiation by squaring](recursion.md#exponentiation-by-squaring) each prove
Θ(1 + log₂ N) time and, separately, the logical storage of one invocation of the declaration.
`analyze`, `explain` and the annotation summary show two measures for each, both `Θ(1)`.

- **Additional space** is Θ(1): one logical call frame, the fixed-width `int` locals the loop
  updates in place — the accumulator and the parameter for a digit or bit-length loop, the
  product, the base and the exponent for squaring — and the bounded scalar temporaries the
  guard and the updates evaluate.
- **Output space** is Θ(1): the declaration returns one of those `int` locals.

The number of passes changes with the input, but the same fixed set of variables suffices
throughout, so a zero or maximum input adds no storage.

Both measures are established and unconditional, and these rules prove them from the
declaration shape independently of the time bound. As for the doubling loop, the record states
no total, stack, cumulative allocation or per-loop storage, and no statement inside the
declaration carries a storage measure. These rules state no storage record for a near miss of
their shape; another rule may still prove a bound for the same declaration.

## Declaration storage for the halving loops

The [plain halving loop](recursion.md#halving-an-integer) and its
[counter form](recursion.md#halving-an-integer) each prove Θ(1 + log₂ N) time and, separately, the logical storage of
one invocation of the declaration. `analyze`, `explain` and the annotation summary show two measures for each, both
`Θ(1)`.

- **Additional space** is Θ(1): one logical call frame, the fixed-width `int` locals the loop reuses in place — the
  parameter for the plain form, the parameter and the counter for the form that counts steps — and the bounded scalar
  temporaries the guard and the halving step evaluate.
- **Output space** is Θ(1): the declaration returns one fixed-width `int`, which for the plain form is the parameter
  it halved or an integer literal, and for the form that counts steps is the counter it returns.

Both measures are established and unconditional, and these rules prove them from the declaration shape independently
of the time bound. The guard admits zero passes for `n <= 1` and the largest `int` still fits the frame, so neither
adds storage. The plain form states its record only where the declaration takes one plain `int` parameter and returns
one unnamed plain `int` through an explicit closing return; the counter form's shape already requires that signature.
A second parameter, a method, a named or absent result, a wider type and a body with no closing return still keep the
time bound the rules prove and state no storage figure. As for the doubling loop, the record states no total, stack,
cumulative allocation or per-loop storage, and no statement inside the declaration carries a storage measure.

## Declaration storage for the integer traversal loops

The [loops over an integer parameter](loops.md#loops-over-an-integer-parameter) forms — one counter or
sum, a counter that controls the loop, a countdown from the parameter, and two running values —
each prove Θ(1 + N) time and, separately, the logical storage of one invocation of the
declaration. `analyze`, `explain` and the
annotation summary show two measures for each, both `Θ(1)`.

- **Additional space** is Θ(1): one logical call frame, the fixed-width `int` locals the traversal
  updates in place — the counter or sum, the loop's own index where the header declares one, or the
  two running values — and the bounded scalar temporaries the guard and the updates evaluate.
- **Output space** is Θ(1): the declaration returns one of those `int` locals.

Both measures are established and unconditional, and this rule proves them from the declaration shape
independently of the time bound. The number of passes changes with the input, but the same fixed set of
variables suffices throughout, so neither a nonpositive limit nor the largest `int` adds storage. As for
the doubling loop, the record states no total, stack, cumulative allocation or per-loop storage, and no
statement inside the declaration carries a storage measure. A near miss of these shapes states nothing;
another rule may still prove a bound for the same declaration.

## Declaration storage for a pointer-receiver field getter

The simplest getter reads one field of its receiver and returns it. Save this as `options.go`.

```go
package demo

type Options struct {
    label string
    count int
    tags  []string
}

func (o *Options) Label() string  { return o.label }
func (o *Options) Count() int     { return o.count }
func (o *Options) Tags() []string { return o.tags }
```

`analyze`, `explain` and the annotation summary show two measures for each method, both `Θ(1)`.

- **Additional space** is Θ(1): one logical call frame holding the pointer receiver and the
  bounded temporaries of the one field read, excluding the inputs and the result.
- **Output space** is Θ(1): the one value the result holds, which is the copied fixed-width
  scalar for `Count`, the copied string descriptor for `Label` and the copied slice
  descriptor for `Tags`.

Both measures are established and unconditional, and this rule proves them from the
declaration shape independently of the [time bound](functions.md#direct-returns-of-existing-values)
the return rules already prove. The record claims no total, stack or cumulative allocation,
and no statement inside the declaration carries a storage measure.

A string field copies one descriptor, and the bytes that descriptor names are the field's own
existing bytes. They are shared with the receiver and are not copied, so nothing here says how
long they live, who else can reach them, or how much memory the returned value retains. A
numeric field copies the value itself, and no data behind either value is traversed. A slice
field copies one descriptor, and the backing array the descriptor names stays shared and is
not copied. The shared backing can remain live if present, even at zero length, and a nil
slice need not have one at all; the record names no element count and states no lifetime.

The measure covers an execution that completes the read, because the read follows the
receiver. Nothing here proves the receiver is nonnil, and a caller that keeps the result keeps
whatever the result names.

The method must carry a non-blank name, take no parameters and declare one unnamed result on
a named, nonblank pointer receiver of a local, non-generic named struct whose spec the checker
accepted. The whole body must be one return of one direct, named, non-embedded field selected
on the receiver itself. For a scalar or string field, the field and the result must be the
same predeclared type — one of the fixed-width numeric and boolean types or the built-in
`string`. A user alias of a predeclared type is not itself predeclared, so it fails on either
side. A slice field instead requires the field and the result to be one slice type by the
checker's own comparison, which erases a sound alias on either side, so an aliased result
over the field states the same record. A field of any other type states no record.

A value or generic receiver, a parameter, a named result, a promoted or nested field, another
variable, a constant, a method value, a conversion, a defined or user-aliased scalar or string
type, a blank method name, a body with any other statement, or a declaration or receiver spec
the checker rejected each states no storage; the time rules may still bound the same
declaration. A slice getter whose field or result reads a component the broken-name index
reaches states no record either, and a slice getter owes its method slot the uniqueness the
forwarding rules owe, so neither copy of a getter the source states twice over states a bound
or storage. A receiver declared over a name the checker rejected is refused the same way, and
so is one declared over a name derived from it: the fault follows
the declaration graph through any number of intermediate names, an alias, a parenthesized
name or a type argument of a generic base, and in either declaration order. The name the
receiver itself spells is read as well as the type it unaliases to, so a faulty alias over a
sound struct refuses the receiver too. A faulty chain reaches only what reads the faulty
name, so the sound underlying struct it reads and any type derived independently from that
same struct keep their proofs, and so does a getter over either. Under a package selection a
faulty sibling spec is read the same way, and a sound getter beside a faulty one keeps its
record.

## Declaration storage for a direct value transfer

A free function can hand back the value it was given without copying what the value names.
Save this as `transfer.go`.

```go
package demo

type Desc struct{ a, b int }

func CopyDesc(d Desc) Desc { return d }

func TransferDesc(d *Desc) *Desc { return d }

func Identity(d []int) []int { return d }
```

Each declaration keeps the established Θ(1) time the direct-return rules prove, and each
now states two storage measures, both `Θ(1)`.

- **Additional space** is Θ(1): one logical call frame holding the one parameter and the
  bounded temporaries of the return, excluding the inputs and the result.
- **Output space** is Θ(1): the one copied form — the one fixed-size struct value for
  `CopyDesc`, copied over its declared fields and traversing none of the data those fields
  refer to; the one fixed-size pointer for `TransferDesc`, while the storage the pointer
  names stays shared and is not copied; the one slice descriptor for `Identity`, while the
  backing array the descriptor names stays shared and is not copied.

A transfer traverses nothing the value names. A struct value copy covers its declared fields
and stops there; a pointer copy carries the pointer alone; a slice copy carries one descriptor.
The shared backing can remain live if present, even at zero length, and a nil slice need not
have one at all. An empty input copies no element and states the same two figures: the record
names no element count, and neither measure states an input size.

A zero-length slice can still carry a backing. With `backing := []int{7}` and
`empty := backing[:0]`, `Identity(empty)` hands back a descriptor that shares `backing` and
keeps its capacity, while `Clone(empty)` copies zero elements and its result is a fresh slice
of zero capacity. Neither record claims a physical allocation.

Both measures are established and unconditional, and this rule proves them from the
declaration shape independently of the time bound. The record claims no total, cumulative
allocation, physical byte, lifetime, retention or garbage-collection measure, and no
statement inside the declaration carries a storage measure. A near miss states no storage
figure from this rule, which gives no proof for it; an independent rule may still bound the
same declaration, so a struct parameter outside the transfer shape states no storage from this
rule and states no time bound only where no other rule applies — a guarded two-statement body
bounds the same parameter on its own.

The shape is one named, non-blank, non-generic free function taking exactly one parameter and
one unnamed result of the same type, whose whole body is one return of that parameter itself,
matched by the checker's own object, so no clone, another root, mutation or call is in play
and no package-level variable is the source of the result. The parameter type must be one
fixed-cost struct this package declares, one pointer or one slice, and the parameter and
result must be one type after alias resolution, so sound aliases state the same record. The
struct form owes the fixed-cost field check and the walk every by-value copy carries; the
pointer and slice forms owe both spellings — the parameter the return reads and the declared
result — the walk over a component's structure, which never descends into the data the value
names. That check matters because the checker still holds a usable type for a rejected name
and `types.Identical` erases the alias a rejected chain leaves behind: over
`type Bad = int`, `type Bad = string` and `type Wrap = Bad`, the pointer transfer
`func Ptr(v *Wrap) *int { return v }` and the one over a rejected result spelling,
`func Ret(w *int) *Wrap { return w }`, state no bound on the declaration or the return and no
storage, while the sound `func Pass(p *int) *int { return p }` keeps both.

A method with a receiver, a second parameter, a named result, a variadic or generic
signature, a clone, a wrong root, a mutation, an extra call, a nested or otherwise
unsupported field, and any name a checker diagnostic reached state no storage. Under a
package selection the struct may live in a sibling file and the record is the same in either
order, while the single-file analysis cannot resolve the sibling type and states no record.
No claim about a package-level variable or a global root follows from these records.

## Declaration storage for a paired positional descriptor constructor

A free function can build one descriptor-backed struct the same way a reset
method does, returning its address instead of storing through a receiver. Save
the [positional example](functions.md#constructing-one-struct-value) as `text.go`
and run `gobigo explain text.go`.

```go
package demo

type Text struct {
    Source   string
    Offset   int64
    Previous int
}

func Open(s string) *Text {
    return &Text{s, 0, -1}
}
```

`Open` keeps the constructor rule's **conditional Θ(1)** time bound, and its
declaration now also states two storage measures, both `Θ(1)`.

- **Additional space** is Θ(1): one logical call frame and the bounded
  temporaries of the literal, excluding the inputs and the result.
- **Output space** is Θ(1): the one fixed-size pointer the result holds, and
  the one newly constructed fixed-size struct it names, whose descriptor field
  shares the input's existing bytes, so no backing byte is counted again.

Both measures are established and unconditional, and this rule proves them from
the declaration shape independently of the conditional time bound. The measures
hold whatever length or capacity the input holds, so an empty input and shared
storage state the same figures, and no measure states an input size. The record
is the declaration's alone: the return statement keeps its own proof and states
no storage, and the record claims no cumulative allocation, total, stack,
lifetime, retention, escape or heap measure.

The shape is one named, non-blank, non-generic free function taking exactly one
named parameter of the predeclared `string` or an unnamed slice of the
predeclared byte — a true alias of either resolves to the very type go/types
resolves there, while a defined type of the same shape stays out — whose only
statement returns `&T{param, ...}`: one positional literal of a local
non-generic named struct whose first field holds the parameter itself as one
fixed-size descriptor, and every other field a fixed-width scalar written from a
numeric or signed integer literal, or no remaining field at all.

A keyed or empty literal, a method, a blank function name, a generic function, a
second parameter, a conversion, a computed expression, a boxed field, a copy and
an arbitrary pointer state no storage, and so does any name a checker diagnostic
reached, which the constructor rule refuses before this record is reached. A
near miss keeps the time bound its own rule proves and states no storage figure;
another rule may still prove a bound for the same declaration.

## Total space for the canonical slice sum

The supported function takes one `[]int`, initializes a local from zero with `total := 0`
or a bare `var total int`, adds each element to that local in one range loop and returns
the resulting `int`. The loop either adds the ranged value (`for _, v := range xs`) or
the parameter's element at the
loop's own fresh key (`for i := range xs` with `total += xs[i]`, the same slice by identity).
A single accumulator and one element at a time suffice, so working storage stays constant.
Counting the existing `n` input elements once gives `Θ(1 + n)` total logical space. An empty
or nil slice still needs the fixed working storage and result. The estimate excludes unused
capacity and makes no claim about runtime allocations.

## Declaration storage for a guarded count

The [counting example](../analysis-report.md#counting-positive-values) has the slice
sum's signature: one plain `[]int` and one unnamed `int` result. The counter is zeroed
with `count := 0` or a bare `var count int` ahead of the loop, the range header either leaves
its key blank and binds one fresh value or declares one fresh nonblank key and binds no value,
the whole body is the single `if` the
[guarded increment](loops.md#cumulative-work-per-body-statement) rule proves, and the
closing return hands back that same local.

That one local is the accumulator either way: it holds a count under the unit step, or a sum under one
addition of the guarded element, as in `total += v` or `total += xs[i]`, and either form states the
record below. A sum may wrap, which changes the value it holds and not the one integer of working
storage it takes.

The guard decides which elements the counter takes and nothing about how much storage
the invocation sets aside, so one counter and one element at a time suffice. Additional
and output space stay `Θ(1)`, and counting the existing `n` input elements once gives
`Θ(1 + n)` total logical space. A nil or empty slice evaluates the guard not at all and
still needs the fixed frame and the one returned counter, which is the `1` in the total.
The estimate excludes unused capacity and makes no claim about runtime allocations.

All three measures are established and unconditional, and this rule proves them from
the declaration shape independently of the time bound. The record states no stack,
cumulative allocation or per-loop storage, and no statement inside the declaration
carries a storage measure.

A second parameter, a method, a named or absent result, a named or aliased slice type,
an unsigned element, a header that names its key without reading the parameter at it, a threshold other than zero, a
step that is neither one nor an addition of the guarded element, an `else` clause, a guard that advances
another local, a return of another local, and every other near miss of the conditional shape state no
storage figure. Another rule may still prove a bound for the same declaration.

## Cumulative allocation for a slice clone

Save this example as `clone.go`.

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

The declaration also earns a conditional whole-declaration time bound, Θ(1 + n), under the
logical per-element cost model: the fixed setup an empty input still pays, one fresh destination
of `n` elements, `make` initializing it at most linearly in `n`, exactly `n` fixed-cost element
copies because the destination and the source have equal length `n`, and the fixed-width
descriptor the return hands back. The model claims no promise about the Go run-time, its
allocation behavior or an exact instruction count, and it states the inclusive Θ(1 + n), never a
sum of the setup, the initialization and the copies into a second cost.

The rule reads one family and not one spelling. The element must be the predeclared `int`, `byte` or
`string`, spelled plainly in the parameter, the result and the `make` alike, and each element keeps its own unit in
the evidence and the explanation: elements, bytes and string descriptors. A `make` may spell the capacity out as a
third argument only when that argument is the same `len` call as the length, and the record then adds that no spare
element sits behind the length; a capacity read from `cap`, or one the source does not prove equal to the length,
states nothing. A `[]string` destination copies descriptors and leaves the bytes behind them shared with the source,
so the record says so rather than counting them. `byte` is unsigned, so the family admits it; a `[]uint8` element
is refused by its spelling rather than by its signedness. A variadic parameter, a named or absent result, an
aliased or named element type, an element outside the three, parenthesized operands of the `copy`, and every
other near miss of the family state no measure and no bound.

A sibling file could shadow any of the three built-ins. The time bound and the space estimates
assume the built-ins are available and the allocation succeeds. Total space remains unknown. The
following excerpt comes from `gobigo analyze clone.go`.

```text
clone.go
  func Clone, line 4: Θ(1 + n) (conditional)
    size: n = len(values), measured over one invocation of the declaration
    conditional on:
        make, len and copy resolve to the built-ins
        allocation succeeds
    additional space: Θ(1) (conditional) per invocation
    output space: Θ(n) (conditional) per invocation
    cumulative allocation: Θ(n) (conditional) per invocation
```

The [generated summary](../annotations/examples.md#76-slice-allocation-and-copying) includes the
conditional time bound, the input size, all three conditional measures and both assumptions. It
omits total space.

## One extra slot in a materialized slice

Save this example as `grow.go`.

```go
package demo

// Grow appends one piece to a fresh slice holding the whole input.
func Grow(values []int, piece int) []int {
    out := make([]int, len(values)+1)
    copy(out, values)
    out[len(values)] = piece
    return out
}
```

The clone family's shape with one slot more. The destination holds `n + 1` slots, `copy` fills the first `n` of
them and the single store at the index `n` fills the last, so the destination is exactly full at a proved length
and capacity of `n + 1`. The declaration earns the same inclusive Θ(1 + n) as the plain member, and so do its
two growing measures: the record counts the `n + 1` slots the destination holds with the fixed setup beside them,
because the pure element class Θ(n) the plain member states would understate an empty input, which still retains
that one slot. The working measure stays the conditional Θ(1) and the record states no total.

The member reads the same three element types the ordinary clone reads — plain `int`, `byte` and `string` — and
admits a direct value receiver, so a method over a defined slice type is proved too. There the slice type the
`make`, the result and the source share has to be one and the same type by
the checker's own identity, with no alias over the slice, over its element or over the stored value, which is what
a defined slice type is admitted by and what a result of another defined type is refused by; the ordinary clone
still admits the plain spellings alone. The stored operand has to be one bare parameter of the declaration and of
exactly the element type, so a conversion, a call, a selector, a package variable and an operand that panics on an
empty input state nothing.

One further condition joins the two shared ones: the source length is less than `MaxInt`, so adding one cannot
overflow. The bound and every measure state it alike.

A length that is not the source's length plus one, a capacity the `make` spells out, a store at another index or
into another slice, a compound assignment, an extra statement, a shadowed built-in, a defined element type, an
alias over the slice, the element or the stored value, an interface or a named result, a pointer receiver, a
variadic parameter, a generic declaration and a method the source declares twice over state no measure and no
bound.

The following excerpt comes from `gobigo analyze grow.go`.

```text
grow.go
  func Grow, line 4: Θ(1 + n) (conditional)
    size: n = len(values), measured over one invocation of the declaration
    conditional on:
        make, len and copy resolve to the built-ins
        allocation succeeds
        the source length is less than MaxInt, so adding one cannot overflow
    additional space: Θ(1) (conditional) per invocation
    output space: Θ(1 + n) (conditional) per invocation
    cumulative allocation: Θ(1 + n) (conditional) per invocation
```

## Conditional storage for the frequency map

Save this example as `pairs.go`.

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
    is not fixed-width; no time bound is established here for the built-in make as
    resolved in the checked source; the total cost of this range loop is not established
    size: d = number of distinct values in values, 0 <= d <= len(values), measured over
          one invocation of the declaration
    additional space: Θ(1 + d) (conditional) per invocation
    output space: Θ(1) (conditional) per invocation
    conditional on:
        make resolves to the built-in
        allocation succeeds
```

The [generated summary](../annotations/examples.md#77-map-based-optimization-and-time-space-trade-off)
lists the size, both measures and their shared assumptions.

## Working space for an allocation lifetime

Save this example as `lifetime.go`.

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

The accumulator may be zeroed with `total := 0` or a bare `var total int` ahead of the loop.

Let `n = len(rounds)` and `m = len(values)`. Each iteration copies `m` elements into a fresh buffer.
Only the integer returned by `copy` reaches the accumulator. No reference to the buffer survives
the iteration, so the peak includes at most one buffer.

The parameters can appear in either order. The length of the slice after `range` determines how many
buffers the loop creates. The length of the slice passed as the source to `copy` determines how many
elements each buffer holds. The ranged parameter may hold numeric or boolean elements written
plainly, by a named type or through an alias. The copied parameter has to be the plain `[]int` the
built-ins are called with.

A string or composite element leaves the record unknown. So do a variadic parameter, a range over
the slice the body copies, a copy that reads or writes the wrong slice, and a buffer the iteration
keeps a reference to.

Working space is `Θ(1 + min(1, n)·m)`. The frame contributes constant space even when `rounds` is
empty. Cumulative allocation counts every one of the `n` buffers over the invocation, `Θ(n·m)`
elements in all. The returned counter takes `Θ(1)` space.

A loop that binds its buffer once ahead of the loop instead states the
[reused scratch buffer](#working-space-for-a-reused-scratch-buffer) record, which counts that one buffer once.

A sibling file could shadow any of the three built-ins, so the estimates assume they are available and that
the allocation succeeds. Time and total space remain unknown. The following excerpt comes from
`gobigo analyze lifetime.go`.

```text
lifetime.go
  func Copied, line 4: unknown
    Copied is not a supported constant-time function: the total cost of this range loop
    is not established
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

The [generated summary](../annotations/examples.md#76-slice-allocation-and-copying)
includes both size definitions, all three conditional measures and both assumptions. It leaves time unknown and
omits total space.

## Working space for a reused scratch buffer

Save this example as `reuse.go`.

```go
package demo

// Reuse copies into one buffer every pass writes into again.
func Reuse(rounds, values []int) int {
    total := 0
    tmp := make([]int, len(values))
    for range rounds {
        total += copy(tmp, values)
    }
    return total
}
```

Three lifetimes decide how much storage a copying loop holds, and each has its own rule. `Copied` above binds a
fresh buffer on every entry and retains none of them, so its peak is one buffer and its cumulative allocation is
one buffer per entry. This rule binds the buffer once ahead of the loop and every entry copies into that same
buffer, so the peak is that one buffer whatever the iteration count is and the whole invocation allocates it
once. The [slice clone](#cumulative-allocation-for-a-slice-clone) retains its one buffer as the result, so its
output and cumulative allocation name the same storage.

Let `s = len(values)`, the one size this record states, which the report writes as `n`, or as `m` when the copied
parameter is already named `n`. Working space is `Θ(1 + s)`: the fixed frame plus that one buffer. The returned counter
takes `Θ(1)` output space, and cumulative allocation is `Θ(s)`, the one buffer counted once and not once per
pass. Only the buffer's own length enters the record, so the iteration count states no size: an empty or nil
`rounds` states these same three figures, and a nil or empty `values` leaves the fixed frame and the result.
The `range` runs a count fixed before the first pass and its body holds no statement that leaves the loop, so
the passes all run even where the accumulator wraps past the integer boundary.

The two parameters keep the roles the lifetime rule reads, so they can appear in either order and the ranged one
may hold numeric or boolean elements, while the copied one has to be the plain `[]int` the built-ins are called
with. The two parameters may share backing with each other; the scratch has to be storage of its own, bound by a
fresh `make` before the loop that the body reads nowhere else. The accumulator may be zeroed with `total := 0`
or a bare `var total int`.

A buffer bound inside the loop states the lifetime record instead, and only in that exact shape. A rebuild or a
retained reference inside the body, a copy that reads or writes the wrong slice, a range over the slice the body
copies, a buffer declared before the accumulator, an extra statement and a shadowed built-in are all refused
here, and this rule states no storage for any of them.

Time remains unknown, and the record states no total, stack or per-statement storage. A sibling file could shadow
any of the three built-ins, so the estimates assume they are available and that the allocation succeeds. The
following excerpt comes from `gobigo analyze reuse.go`.

```text
reuse.go
  func Reuse, line 4: unknown
    Reuse is not a supported constant-time function: tmp holds storage that is not
    fixed-width; no time bound is established here for the built-in make as resolved in
    the checked source; the total cost of this range loop is not established
    size: n = len(values), measured over one invocation of the declaration
    additional space: Θ(1 + n) (conditional) per invocation
    output space: Θ(1) (conditional) per invocation
    cumulative allocation: Θ(n) (conditional) per invocation
    conditional on:
        make, len and copy resolve to the built-ins
        allocation succeeds
```

`explain` adds the evidence behind the three measures, each stated in that one letter.

## Conditional storage for the append clone

Save this example as `snapshot.go`.

```go
package demo

// Snapshot copies a byte slice into a fresh slice.
func Snapshot(data []byte) []byte { return append([]byte(nil), data...) }

// Clone copies the same slice, returning nil for a nil argument.
func Clone(b []byte) []byte {
    if b == nil {
        return nil
    }
    return append([]byte{}, b...)
}
```

The [append copy rule](functions.md#copying-bytes-from-a-slice-or-string-with-append) proves both spellings'
time. `Clone`'s bound is the same conditional `Θ(1 + n)`, and one invocation of it takes that bound in total as
well, because its guard leaves exactly one of two paths and the paths are never added together: a nil argument
leaves in constant time and evaluates neither the `append` nor the destination, and every other argument, an empty
one included, pays the fixed setup and the copy of its bytes. Its storage is proved by a second rule of the same
shape, which states one size and one set of conditions for both.

Let `n = len(data)` in bytes, and `n = len(b)` for `Clone`. Both destination spellings start at zero length and
zero capacity, so the `append` writes exactly the parameter's bytes and nothing else.

- **Additional space** is `Θ(1)`: the fixed logical call frame and the fixed-width locals of the call, with
  neither the input's bytes nor the result's counted here.
- **Output space** is `Θ(n)`: the bytes the returned slice holds.
- **Cumulative allocation** is `Θ(n)`: the same bytes counted for the storage the `append` builds.

The two linear figures name those same bytes seen from either side, so they are never added together. A nil or
empty input copies no byte, so both are zero and only the constant frame remains. The record counts logical bytes
only: it claims no spare capacity, no physical heap byte, no number of allocations and no statement about when
the runtime reclaims the result. A caller that keeps the result keeps whatever the record names.

For the string input the counted bytes are the parameter's byte length and not its rune count, because Go's
`append` spreads a string operand one byte at a time with no rune decoding. A string can hold no nil, so the
string record states an empty input and no nil one. The nil precondition below appears only where the source
really reads the predeclared nil: the `[]byte(nil)` destination, and the guarded spelling, whose guard reads it
in its own condition. The direct `[]byte{}` spelling of a byte slice parameter reads no nil and states no such
condition.

The following excerpt comes from `gobigo analyze snapshot.go`.

```text
snapshot.go
  func Snapshot, line 4: Θ(1 + n) (conditional)
    size: n = len(data) in bytes, measured over one invocation of the declaration
    conditional on:
        append resolves to the built-in
        no unchecked source shadows the predeclared type byte
        the predeclared nil is not shadowed by a declaration in another file of the same
        package, which this analysis cannot read
        the append completes successfully and its result is representable, and the
        byte-copy cost model charges the allocation and copy work linear in the bytes
        copied, claiming no guarantee about Go allocation or run-time behavior
    additional space: Θ(1) (conditional) per invocation
    output space: Θ(n) (conditional) per invocation
    cumulative allocation: Θ(n) (conditional) per invocation
  func Clone, line 7: Θ(1 + n) (conditional)
    size: n = len(b) in bytes, measured over one invocation of the declaration
    conditional on:
        append resolves to the built-in
        no unchecked source shadows the predeclared type byte
        the predeclared nil is not shadowed by a declaration in another file of the same
        package, which this analysis cannot read
        the append completes successfully and its result is representable, and the
        byte-copy cost model charges the allocation and copy work linear in the bytes
        copied, claiming no guarantee about Go allocation or run-time behavior
    additional space: Θ(1) (conditional) per invocation
    output space: Θ(n) (conditional) per invocation
    cumulative allocation: Θ(n) (conditional) per invocation
```

`explain` adds the evidence behind the three measures. It names the logical bytes both linear figures count from
either side, states that an input holding no byte copies none, and repeats the disclaimer that no figure claims
spare capacity, a physical byte, a number of allocations or a lifetime. For the guarded spelling it adds that
the guard exits before the copy, so a nil argument writes none, and beside the measures it states the time
evidence, which keeps every claim on the branch that earns it: the guard's constant-time exit, the copy the
fall-through runs and the fixed setup an empty non-nil argument still pays.

A preexisting destination, a literal that already holds elements, a parameter type the source does not spell as
the plain `[]byte` or the predeclared `string`, a conversion of the parameter, extra work, a shadowed `append`,
a guard that tests another variable, a guard that leaves by something other than the predeclared nil, and every
other near miss of the family state no storage figure.

## The logical copy of two existing slices

Save this example as `copyinto.go`.

```go
package demo

// WriteToBuffer copies a string into a caller-provided buffer.
func WriteToBuffer(buffer []byte, str string) int { copy(buffer, str); return len(str) }
```

The built-in `copy` writes into storage its caller already holds, so no rule has to prove an allocation for it.
GoBigO reads that relationship and states no cost from it: the copy rule grants no time and no space, so the call
and the statement holding it stay unknown and the explanation is the only thing they gain. An enclosing
declaration can still earn a bound from another rule — the slice clone family proves its own conditional bound
for the canonical allocation-and-copy shape — but it earns that from its own proof, never from the copy.

The explanation states the one condition it rests on and the one relationship the operation reads:

```text
assuming copy is the predeclared built-in, it writes into storage that already exists and logically copies
min(len(buffer), len(str)) bytes, the shorter of the two lengths as they stand at this operation, and returns
that count as the copy's own result, which is not a claim about what the enclosing declaration hands back
```

The count is the shorter of the two lengths **at the operation**, in the unit the destination's own element type
fixes, and the copy returns that count as its own result. `WriteToBuffer` hands back `len(str)`, which is a
different figure from the `min` the copy states, and the explanation keeps the two apart.

Two operands name one value when the checker resolved the same variable at the root of each and the same field
objects all the way down, so `copy(a.S, a.S)` states `len(a.S)` alone and `copy(a.S, b.S)` states both. That
identity is the checker's own object and never the spelling, so one field reached through two different paths is
two values, and distinct paths may still overlap. A self-copy states its own length even when the slice is empty,
and the reason says so and refuses the reading a count cannot support: nothing here proves how much data actually
moves.

The rule states no distinct backing, no fresh allocation, no purity and no physical write. A destination that is
not one rooted slice value, a source the rules cannot resolve, an indirect or promoted field path, an invocation
the predeclared `copy` does not take, a generic declaration, a copy in a closure, an element type the operation
would reject and any declaration the shared semantic premise refuses — a name the checker rejected beneath the
operands included — keep the ordinary unknown and state none of this.

## The materialization of one direct field

Save this example as `compiledpath.go`.

```go
package demo

type CompiledPath struct{ parts []string }

// Parts returns a copy of the compiled path's own segments.
func (c CompiledPath) Parts() []string {
    out := make([]string, len(c.parts), len(c.parts))
    copy(out, c.parts)
    return out
}
```

This is the clone relationship one level down: one `len` over a direct field of one value, one fresh destination of
exactly that length, one `copy` of that field into the destination and the destination handed back. Over storage the
declaration does not own the relationship is weaker evidence and stays an explanation. The count is a legitimate
input size, but it is the length of one field of one value and no parameter dimension of this declaration names
it, so `Parts` keeps its unknown and states no bound and no storage measure, while the copy keeps its own
explanation where the operation stands.

The declaration reason states the relation, the unit the field's own element fixes, the destination's length and
capacity and why no whole bound follows:

```text
assuming make, len and copy resolve to the built-ins and the allocation succeeds, Parts builds one fresh
destination of len(c.parts) string descriptors, copies exactly that many out of c.parts into it once and hands
it back, so the destination's length and capacity are both len(c.parts) and nothing else is written, and the
make spells that same len(c.parts) as the capacity too; the count is one field's length, which no parameter
dimension of this declaration names, so Parts states no bound and no storage measure from it
```

The extra-slot member states the same relation over the same field with the destination one slot longer and one
store at the index `len(c.parts)`, and it stays this explanation for the same reason: the count is still one
field's length and no parameter dimension of this declaration names it. Its premise names the third condition
too, that the source length is less than `MaxInt` so adding one cannot overflow, and it is named as the condition
the relation rests on rather than carried as the assumptions of a bound this declaration never states. Of the
gates below it keeps every one except two: the length has to be exactly that length plus one, and the
declaration's second value is the operand that one store writes.

The relation needs the whole checker root and the direct field path to match at the length, an ordinary single value
parameter or value receiver with no other argument, the one unnamed plain slice result of the same element, and an
element the operation would accept. The field's own slice type and element have to be the plain types the checker
resolved, so an alias over either states nothing. A pointer parameter or pointer receiver, a promoted field, a
second value, a generic declaration, a length taken over another path or altered by arithmetic the one extra slot
does not read, a capacity read from `cap` or proved longer, hidden work inside either operand, a selector call, a
shadowed built-in, a type declared twice, a rejected element, an aliased destination type, a named or interface
result, a mutated or reassigned destination, a copy into the destination itself, a second declaration of the
method and a return of another value all keep the ordinary unknown and state none of this wording.
