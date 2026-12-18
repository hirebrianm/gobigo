# Read-only analysis

`gobigo analyze` and `gobigo explain` report the time and logical storage cost of the named declarations in a
file. They never change it, build it, resolve a dependency, or execute what they read.

Start with [worked reports](analysis-report.md) or find the relevant rule.

| Topic | Patterns |
| --- | --- |
| Scalars | [Conversions](#fixed-width-scalar-conversions), [nil](#comparisons-with-nil), [switches](#one-flat-integer-switch), [guards](#one-scalar-guard-return), [early returns](#several-early-returns) |
| Slices | [Capacity](#slice-capacity), [indexing](#indexing-slices-and-arrays), [fields](#fields-of-slice-elements), [range](#slice-traversal-counts), [per-element work](#fixed-work-per-slice-element), [indexed sums](#indexed-slice-sums), [two traversals](#two-sequential-traversals) |
| Strings | [Byte length](#reading-a-string-length), [byte access](#reading-one-byte), [constant strings](#comparing-a-string-with-a-constant), [rune count](#counting-runes-in-a-string), [conversions](#converting-a-string-backed-value) |
| Search | [First match](#first-match-with-range), [rune position](#finding-a-rune), [membership](#testing-membership), [binary search](#iterative-binary-search), [half-open search](#half-open-binary-search), [peak search](#finding-a-peak), [palindromes](#checking-a-byte-palindrome) |
| Loops | [Fixed counts](#fixed-count-loops), [integer ranges](#loops-over-an-integer-parameter), [halving](#halving-an-integer), [digits](#fixed-base-digit-loops), [powers](#exponentiation-by-squaring), [cumulative work](#cumulative-work-per-body-statement) |
| Maps | [Entry count](#counting-map-entries) |
| Pairs | [Equal pairs](#equal-pair-scan), [nested ranges](#nested-slice-ranges) |
| Recursion | [Halving](#one-halving-recursion), [decreasing by one](#decreasing-by-one) |
| Returns | [Existing values](#direct-returns-of-existing-values), [addresses](#returning-an-address), [constant strings](#constant-string-returns) |
| Calls | [Leaf calls](#one-call-one-leaf), [slice scans](#returning-the-result-of-a-slice-scan), [standard operations](#two-modeled-standard-operations) |
| Other measures | [Amortized cost](#amortized-time-for-binary-carries), [logical storage](#logical-storage) |

## How analyze and explain report

Use `gobigo analyze FILE` for a summary and `gobigo explain FILE` for evidence.
See [the supported rules](#the-supported-rules) for the assumptions behind each result.

Both commands accept files, directories and recursive patterns. A standalone file works
without a module. The CLI reports diagnostics on stderr and continues with other files
when one file fails. See [target selection](architecture.md#source-selection-and-loading).

- `analyze` reports named functions and methods in source order, including physical
  locations, time per invocation and any supported storage measures.
- `explain` adds costs per execution, assumptions and supporting evidence. A known operation
  can still have a bound when its containing statement is unknown. A function literal has
  its own invocation scope.

Read the input sizes next to the bound. For example, `Θ(1 + n)` describes a single
traversal, while the [equal-pair scan](#equal-pair-scan) below has a conditional
`Θ(1 + n²)` bound. Some searches have separate best and worst cases. A conditional
bound carries the assumptions it rests on. An unknown result means GoBigO could not
establish the cost with the available evidence. See
[evidence and uncertainty](concept.md#34-evidence-and-uncertainty) for the vocabulary.

## Equal-pair scan

This function counts unordered pairs of equal integers. Running
`gobigo annotate --detail=summary pairs.go` adds the [summary block](annotations.md)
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

Try [both implementations](../examples/pairs.go) with `./bin/gobigo explain examples/pairs.go`.

## The supported rules

Each rule states the source shape it proves, the assumptions the bound rests on, and what it leaves unknown.

### Fixed-width scalar conversions

In the following example, both input values fit a fixed amount of storage.
Converting them takes constant time, even if the destination has fewer bits.
The time bound says nothing about precision or overflow.

```go
package demo

type Count int32

func Narrow(x int64) Count { return Count(x) }
func AsByte(x int64) byte { return byte(x) }
```

Save the code as `convert.go` and run `gobigo explain convert.go`. The checker
resolves `Count` to the type declared here. `Narrow` takes Θ(1). The bound for
`AsByte` is conditional because an unchecked file could declare a function named
`byte`. A conditional result cannot pass a constant-time budget on its own.

The operand has to qualify too. For example, `Count(fetch())` has unknown cost
when the cost of `fetch` is unknown. This rule covers numeric and boolean scalar
types, including named types and aliases. It excludes strings, slices, interfaces,
pointers and type parameters. It gives no storage bound.

### Slice capacity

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

### Indexing slices and arrays

Reading or writing one fixed-width scalar takes `Θ(1)` time when the container
and index also take constant time to evaluate. The rule follows named types
and aliases. For example, this sort method exchanges two integers per call.

```go
package demo

type Scores []int

func (s Scores) Swap(i, j int) {
    s[i], s[j] = s[j], s[i]
}
```

The rule includes bounds checks. It does not guarantee valid indexes.
An index such as `len(s)-1` carries the assumption about the built-in `len`.
Map lookups and copying entire records fall outside this rule.

### Fields of slice elements

A sort comparison can read a key without scanning the data in each record.

```go
package demo

type Row struct {
    Key     int
    Payload []byte
}

type Rows []Row

func (rows Rows) Less(i, j int) bool {
    return rows[i].Key < rows[j].Key
}
```

`Less` takes `Θ(1)` time per call. Each index locates a row, and the field offset
locates its key. The payload length never enters the comparison. This bound
covers one comparison. It says nothing about the number of comparisons in a sort.

The same rule covers writing a scalar field, as in `rows[i].Key = value`.
Computing the index and the value still counts. For example, `rows[next()].Key`
stays unknown when GoBigO cannot bound `next()`. The rule requires a direct
fixed-width scalar field on a struct in a slice. It does not prove that the
index is in range or assign a cost to copying the whole struct.

### Counting map entries

`len` counts keys. Updating an existing key leaves the count unchanged,
and a nil map has length zero.

```go
package demo

func Entries(counts map[string]int) int {
    return len(counts)
}
```

Save this as `entries.go` and run `gobigo explain entries.go`. The **Θ(1)** bound
assumes the built-in `len` and a map implementation that keeps an entry count
readable in constant time. A constant budget stays inconclusive.

Reading a stored count requires no hashing. The rule covers a map variable
or field and leaves lookups, calls such as `len(load())` and map construction
to separate analysis.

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

GoBigO only propagates this bound through a direct call with an argument of established constant
cost. A third function calling `Next` would still see an unknown call cost because `Next` calls
another function. With [package analysis](cli.md#package-analysis), moving `Twice` into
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

### One flat integer switch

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

### One scalar guard return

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
a non-generic, non-variadic function or [method](#guarded-methods) with named parameters and one unnamed, fixed-width
scalar result. The bound applies to the function. The standalone `if` stays unknown.

### Several early returns

A sign test takes one comparison for negative inputs and two otherwise.
All three return paths take `Θ(1)` time.

```go
package demo

func Sign(x int) int {
    if x < 0 {
        return -1
    }
    if x > 0 {
        return 1
    }
    return 0
}
```

The source fixes the maximum number of tests. Each guard must
omit the initializer and return one scalar immediately. The last return can stand
alone or end an `else if` chain in a final `else` block. Every test and return
must have constant cost. Assumptions from any path apply to the declaration.
For parameters admitted by a [nil test](#comparisons-with-nil), that test
must appear in the first condition.

### Guarded methods

A method can use [one guard](#one-scalar-guard-return) or [several](#several-early-returns) when its
receiver has a fixed cost. For example, an inactive queue can report zero
without inspecting any entries.

```go
package demo

type Queue struct {
    active bool
    count  int
}

func (q *Queue) Size() int {
    if q.active {
        return q.count
    }
    return 0
}
```

`Size` takes `Θ(1)` time per invocation. Passing the pointer and reading either
field take constant time. Every return must qualify, even if one is rarely used.
This rule accepts the same [receiver types](#constant-string-returns) as the
constant string return rule. Calls through a method selector still have unknown
cost at the call site.

### Comparisons with nil

In addition to scalars, slices and strings, a guard may take pointer, map, channel or interface
parameters when the condition tests each of them directly against `nil`.

```go
package demo

type Node struct{ Size int }

func Size(p *Node) int {
    if p == nil {
        return 0
    }
    return p.Size
}
```

The test and both returns take constant time. The bound for `Size` is conditional
because an unchecked file could shadow `nil`. A test on a field such as `p.next == nil`
does not count as a test on `p`.

GoBigO recognizes `==` and `!=` in either order for a variable or a resolved field.
It does not follow calls or indexes to obtain the value. For an interface, the test
asks whether the dynamic type is absent. If `var p *Node` has its zero value, then
`p == nil` is true, while `any(p) == nil` is false because the interface holds a
typed pointer. This rule does not cover that conversion or general interface equality.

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

For methods, GoBigO also checks the cost of passing the receiver. It accepts a pointer to
an ordinary non-generic named type, or a value whose underlying type is a fixed-width
number, a boolean or a struct with no fields. For example, `Timeout` has no fields to copy.
A value receiver with a slice field falls outside this rule even if the method ignores it.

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

This rule excludes calls, indexing, slice expressions and conversions to an interface.
It establishes no storage bound and makes no allocation guarantee.

A direct `return nil` is a separate case. For example, `func Close() error { return nil }`
returns a fixed-size interface value. The same rule covers pointers, slices, maps and channels
under the input and receiver restrictions above. Both the declaration and the return take
**conditional Θ(1)** because an unchecked file could shadow [`nil`](#comparisons-with-nil).
The constant-time budget stays inconclusive. A function calling `Close` needs its own proof.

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

This rule covers a loop directly inside a non-generic function or method. A fresh index starts at zero,
stays below a nonnegative integer literal that fits in an `int`, and advances with `i++`. The body may be
empty or perform supported local scalar operations. It cannot write to the index. Replacing `i` in
`total += i` with a call to an unknown function leaves the time unknown even though the bound is still 12.
The rule supplies no separate iteration count or space estimate.

The shorter `for i := range 12 { total += i }` gives the same result. A loop that needs no index,
such as `for range 5 { x += 2 }`, also qualifies. Both forms require an integer literal and the
same restrictions on the body.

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
body. Its limit must be a literal. The body may read the iteration variables
but cannot assign to them. An input-dependent limit needs a separate proof.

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
unnamed `int` result. It reports time for the loop and the function. There is no separate
iteration count or space estimate. With a constant budget, `gobigo check --max-time=constant count.go`
exits 2 because work grows with `N`.

- **One counter or sum.** Start at zero and return that variable directly. The loop can use
  `for range n` or `for i := 0; i < n; i++`. Its only statement increments the counter or adds
  a fresh index with `c += i`. The latter also works with `for i := range n`.
- **A counter that controls the loop.** Replacing `for range n { c++ }` with
  `for c < n { c++ }` gives the same bound. With `c <= n`, incrementing the largest possible
  `int` could wrap the counter and prevent termination.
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

### Reading a string length

Go stores a string's length in bytes. Reading it takes **Θ(1)** time even when the
string contains multibyte characters. For example, `ByteCount("a界")` returns 4.
The [rune count](#counting-runes-in-a-string) for the same string is 2.

```go
package demo

func ByteCount(s string) int {
    return len(s)
}
```

Save this as `bytes.go` and run `gobigo explain bytes.go`. GoBigO recognizes a string
variable or a string field, including named string types and aliases. The bound
assumes that no unchecked file shadows the built-in `len`, so a constant-time
[budget](check.md) stays inconclusive. A call such as `len(a + b)` also has to
evaluate its argument. The rule leaves that cost open.

### Reading one byte

```go
package demo

func ByteAt(s string, i int) byte {
    return s[i]
}
```

`ByteAt("a界", 1)` returns `0xe7`, the first byte of the UTF-8 encoding of `界`.
The index counts bytes. Reading one takes `Θ(1)` time, including the bounds check.
An out-of-range index can still panic.

The string must already be available through a variable or field. An index
such as `len(s)-1` carries the [assumption on len](#reading-a-string-length).
When GoBigO cannot bound `next()`, it also leaves `s[next()]` unknown.
Finding a particular rune can require a [scan](#finding-a-rune).

A [guard](#one-scalar-guard-return) can handle empty strings before the read.
For example, `if len(s) == 0 { return 0 }` followed by `return s[0]`
takes conditional `Θ(1)` time. The assumption comes from `len`.
Comparing entire strings can take more work, so this rule leaves
a guard such as `if s == other` unknown.

### Comparing a string with a constant

```go
package demo

func IsReady(state string) bool {
    return state == "ready"
}
```

`IsReady` takes `Θ(1)` time as the length of `state` varies. A length mismatch
decides the result immediately. If the lengths match, there are at most five
bytes to compare. A longer literal raises that limit, but the source still
fixes it. The number of bytes actually examined can vary.

GoBigO recognizes `==` and `!=` in either order between an existing string
variable or field and a literal or named string constant. For example,
`const Ready = "ready"` gives `state == Ready` the same bound. With
`var Ready = "ready"`, the value can change. Two variable strings can
share an arbitrarily long prefix, so their comparison stays unknown.
The rule also leaves ordering and computed operands such as `read()` open.

### Counting runes in a string

The following loop counts runes. Its running time is linear in the number of **bytes**
in `s`. Save it as `runes.go` and try `gobigo explain runes.go`.

```go
package demo

func RuneCount(s string) int {
    count := 0
    for range s {
        count++
    }
    return count
}
```

For `"a界"`, the loop increments twice while `len(s)` is four. Each step consumes
one to four bytes. An invalid UTF-8 encoding advances by one byte. For `n` bytes,
the body runs at least `ceil(n / 4)` times and at most `n` times. The step cost
is bounded and the setup still runs for an empty string. The loop and the function
therefore take Θ(1 + n). The report leaves the exact count open.

The counter may also be a zero-valued local declared with `var count int` or the
named `int` result. The range must use the original `string` parameter directly,
without iteration variables. The only work in the loop is the counter increment.
A [constant-time budget](check.md) flags this declaration and exits 2.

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
prevents this proof. The rule covers two distinct parameters.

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
The zeroed accumulator, loop and return must match the example apart from names. Changing the index,
writing to the slice or adding work to the body leaves the sum unproved. The rule supplies no separate
count or space estimate.

### First match with range

Save this as `find.go` and run `gobigo analyze find.go`.

```go
package demo

func Find(values []int, target int) int {
    for i, value := range values {
        if value == target {
            return i
        }
    }
    return -1
}
```

For `[]int{4, 7, 7}`, finding `4` takes one comparison, finding `7` takes two,
and looking for `8` takes three. With `n` elements, GoBigO establishes two cases.

- **Best Θ(1).** The first element matches or the slice is empty.
- **Worst Θ(1 + n).** Only the last element matches or the target is absent.

The size `n = len(values)` describes the number of elements at entry. Go's `range`
reads the slice directly. A function named `len` cannot change this traversal.
The [indexed equivalent](annotations.md#73-linear-traversal-with-early-return-and-input-dependent-paths)
calls `len` explicitly, so its two bounds depend on that name.

`gobigo check --max-time=constant find.go` exits 3. A budget requires one
established bound for the whole declaration. Neither case alone covers every input.

### Finding a rune

A string range yields a byte offset and a decoded rune. Save this as
`locate.go` and run `gobigo explain locate.go`.

```go
package demo

func Locate(text string, key rune) int {
    for pos, current := range text {
        if current == key {
            return pos
        }
    }
    return -1
}
```

`Locate("a界b", 'b')` returns **4**. The two preceding runes occupy four bytes.
For `n` bytes, each step consumes one to four bytes. Invalid UTF-8 consumes one
byte and yields the replacement rune.

A first match at the start takes **Θ(1)** time. A miss or a first match at the
last rune requires a full scan of between `ceil(n/4)` and `n` steps, taking
**Θ(1 + n)** time. Empty input still pays the setup cost. As with the
[slice search](#first-match-with-range), the constant-time budget stays
inconclusive because the declaration has two cases.

### Testing membership

When you only need to know whether a value occurs, discard the position with
`_`. Save this as `contains.go` and run `gobigo explain contains.go`.

```go
package demo

func Contains(values []int, key int) bool {
    for _, value := range values {
        if value == key {
            return true
        }
    }
    return false
}
```

The first element can settle the question in **Θ(1)** time. A miss or a first
match at the end takes **Θ(1 + n)** time. The same loop works with
`values string, key rune`. Then `n` counts [bytes](#finding-a-rune) instead of
slice elements. Both forms use the built-in `bool`, `true` and `false`.
Use `--package` to check for names shadowed in sibling files.

### Checking a byte palindrome

A string index reads one byte. This loop compares pairs from the outside in.
Save it as `mirror.go` and run `gobigo explain mirror.go`.

```go
package demo

func Symmetric(text string) bool {
    for left, right := 0, len(text)-1; left < right; left, right = left+1, right-1 {
        if text[left] != text[right] {
            return false
        }
    }
    return true
}
```

For `"level"` both pairs match. For `"go"` the first pair differs. The single
character `"é"` occupies two different UTF-8 bytes, so this function returns
false. Use the [rune search](#finding-a-rune) to see how decoding differs.

For `n = len(text)` bytes, an empty or one-byte input skips the loop. An
immediate mismatch takes **Θ(1)** time. A palindrome uses `⌊n/2⌋` comparisons
and takes **Θ(1 + n)** time. Both bounds assume the built-in `len`.
The constant-time budget remains inconclusive.

### Iterative binary search

Save the following as `locate.go` and run `gobigo explain locate.go`.

```go
package demo

func Locate(a []int, key int) int {
    low, high := 0, len(a)-1
    for low <= high {
        center := low + (high-low)/2
        switch {
        case a[center] == key:
            return center
        case a[center] < key:
            low = center + 1
        default:
            high = center - 1
        }
    }
    return -1
}
```

With `n = len(a)`, an empty slice or a match at the first midpoint takes **Θ(1)**.
A longest miss takes **Θ(1 + log₂(1 + n))**. For example, if all four elements
are smaller than the key, the remaining lengths are 4, 2, 1 and 0. That takes
three passes through the loop.

Both cases assume the built-in `len`. The midpoint calculation avoids adding
the endpoints, and either update discards at least half of the remaining
candidates. GoBigO checks this specific loop and switch. It leaves the
[constant budget](check.md) inconclusive. Sorted input matters for finding
the key, but the interval shrinks even on unsorted input.

### Half-open binary search

A lower-bound search continues on equality. It narrows the half-open interval `[lo, hi)`
until it is empty. Save this example as `lower.go` and run `gobigo explain lower.go`.

```go
package demo

func LowerBound(values []int, key int) int {
    lo, hi := 0, len(values)
    for lo < hi {
        mid := lo + (hi-lo)/2
        if values[mid] < key {
            lo = mid + 1
        } else {
            hi = mid
        }
    }
    return lo
}
```

For `[]int{1, 4, 4, 9}` and key `4`, the search visits indices 2, 1 and 0.
It returns 1, the first position with a value at least 4.

With `n = len(values)`, GoBigO reports **Θ(1 + log₂(1 + n))** for the declaration
and the loop, conditional on the built-in `len`. A width `w > 0` leaves either
`⌊w/2⌋` or `⌊(w−1)/2⌋` elements. Even the shorter path grows logarithmically.
An empty input pays for the initial guard. The midpoint stays inside the slice
without adding the endpoints.

Sorted input matters for the returned position. The cost bound holds regardless of order.
The [constant-time check](check.md) stays inconclusive because of the `len` assumption.

### Finding a peak

A peak is at least as large as its neighbors. For a nonempty slice, compare
the middle element with the one to its right to decide which half to keep.
Save this as `peak.go` and run `gobigo explain peak.go`.

```go
package demo

func Peak(samples []int) int {
    left, right := 0, len(samples)-1
    for left < right {
        center := left + (right-left)/2
        if samples[center] < samples[center+1] {
            left = center + 1
        } else {
            right = center
        }
    }
    return left
}
```

For `[]int{2, 8, 5, 7, 1}` the candidate indices narrow from `[0, 4]` to
`[3, 4]` to `[3, 3]`. The function returns index 3. A peak can be smaller
than the maximum. Empty input returns 0 without reading the slice, so
check the length before using the result as an index.

Here both endpoints are candidates. Each comparison leaves `⌊w/2⌋` or
`⌈w/2⌉` of the previous `w` candidates. The loop and the whole function
take **Θ(1 + log₂(1 + n))** time for `n = len(samples)`, conditional on the
built-in `len`. Input order can change the path. Every path has the same
growth rate.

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
or `n * F(n-1)`. The guard must be `n <= 1` and `F` must resolve to this function.
As with halving, the bound applies to the declaration alone. Two recursive calls,
mutual recursion and arbitrary helpers need separate proofs.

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

### Logical storage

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
    read; and 1 more unsupported part
    size: n = len(values), measured over one invocation of the declaration
    additional space: Θ(1) (conditional) per invocation
    output space: Θ(n) (conditional) per invocation
    cumulative allocation: Θ(n) (conditional) per invocation
    conditional on:
        make, len and copy resolve to the built-ins
        allocation succeeds
```

The [generated summary](annotations.md#76-slice-allocation-and-copying) includes the input size,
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
    belongs to its callee, which this analysis does not read; the total cost of this
    range loop is not established
    size: d = number of distinct values in values, 0 <= d <= len(values), measured over
          one invocation of the declaration
    additional space: Θ(1 + d) (conditional) per invocation
    output space: Θ(1) (conditional) per invocation
    conditional on:
        make resolves to the built-in
        allocation succeeds
```

The [generated summary](annotations.md#77-map-based-optimization-and-time-space-trade-off)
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

These estimates describe logical reachability. They exclude heap bytes, spare capacity and the timing
of garbage collection. The [generated summary](annotations.md#76-slice-allocation-and-copying)
includes both size definitions, all three conditional measures and both assumptions. It leaves time unknown and
omits total space.

### Slice traversal counts

The `body entries` line in `explain` counts iterations per entry into the loop.
This frequency can be known even when the total time is unknown.
`Result.Trips` records the scope, dimension, certainty and evidence on the range
statement. See [loop cost accounting](annotations.md#37-loop-cost-accounting).

### Cumulative work per body statement

For supported loops, `explain` shows `cumulative work` beside the cost of one
execution. `Result.Cumulative` records the loop kind and physical line, scope,
dimensions, execution count, growth, relation and evidence. Budget checks never
compare this total against a per-invocation budget.

For a guarded increment, the `if` records `n` evaluations and `Θ(n)` cumulative work. The increment
records a count of `0 to n` and an upper bound of `O(n)`. The range body must be a single `if` without
an initializer or `else`. Compare the fresh signed integer range value with literal `0` using
`==`, `!=`, `<`, `<=`, `>` or `>=`. The only guarded statement must increment a local integer
counter declared before the loop.

### Straight-line range eligibility

This rule proves `Θ(1 + n)` per traversal when every direct statement in the
body has an unconditional, evidenced `Θ(1)` bound. The enclosing function
needs its own proof. Other rules cover [nested ranges](#nested-slice-ranges)
and [two sequential traversals](#two-sequential-traversals).

- **Location.** The loop must appear directly in a non-generic function or
  method. A plain pointer receiver is allowed. A generic receiver such as
  `*Box[T]`, a closure, a conditional or a nested block falls outside the rule.
- **Input.** Range over the declaration's own slice parameter with fixed-width
  scalar elements. GoBigO checks object and type identity with `go/types`.
  A shadowed name, local, field, package variable or call result cannot stand
  in for that parameter. Arrays, pointers, maps, strings, channels, integers,
  functions, type parameters, `[]string` and `[]any` are outside this rule.
- **Variables.** Omit iteration variables or declare fresh ones. The body
  cannot assign to them or write to storage outside the declaration.
- **Completion.** The body must finish with straight-line scalar operations.
  This excludes early exits, branches, calls, blocking operations, `defer`,
  `go`, indexing, dereferencing, division, remainder and shifts.
- **Type evidence.** A type error anywhere in the declaration prevents this
  proof. Independent declarations can still qualify.

The size is the length at range entry, zero for nil or empty slices. This
uses the range semantics even when the source contains no call to `len`.
If the parameter is named `n`, the count and evidence use `m = len(n)`.

### Halving an integer

For `for n > 1 { n /= 2 }`, GoBigO counts body entries and guard evaluations separately.
Writing `n = n / 2` gives the same result. Both references must resolve to the same fixed-width
integer parameter. The loop must appear directly inside a non-generic function or method, with no
initializer or post statement. A shift, a different divisor, a local copy or a different guard
falls outside this rule.

The size uses the value at loop entry. Earlier work might have changed the parameter.
`N = max(1, n)` keeps the logarithm defined even for nonpositive inputs. GoBigO uses `M` if the
parameter is named `N`. The formula describes the source program without running it.

For the single-statement loop, the function inherits the loop's time when the loop comes first
and the only following work is an optional return of that parameter or an integer literal.
See the [worked report](analysis-report.md#halving-an-integer).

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
result. A fresh counter starts at zero, advances once after each halving and is returned directly.
Other work or a different order of operations prevents this proof.

| Operation | Exact count per loop entry | Cumulative time |
| --- | --- | --- |
| Halving assignment | `⌊log₂ N⌋` | `Θ(log₂ N)` |
| Counter increment, when present | `⌊log₂ N⌋` | `Θ(log₂ N)` |
| Guard comparison | `⌊log₂ N⌋ + 1` | `Θ(1 + log₂ N)` |

`Result.Halving` holds the counts. Each operation must also have established constant cost.
With that evidence the loop takes `Θ(1 + log₂ N)` per entry. A matching function takes the same
time per call and exceeds a constant budget. Growth is in the numeric value of the input under
the fixed-width integer cost model.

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
```

The same bound holds per loop entry. The base changes the logarithm by a constant factor.
Zero and negative inputs still pay for one guard check.

Replace the addition with `total++` to count passes. The divisor must be a decimal literal
from 2 through 36 without separators or leading zeros. For a sum, the remainder must use
that same base. The guard, both updates and the return must refer to the original parameter
and local accumulator as shown. This rule makes no exact halving count or storage claim.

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

This rule covers the fixed-width `int` operations shown above. Overflow can change the
product but cannot affect the shift or the next loop test. The bound describes the work
even when the mathematical result does not fit in an `int`. GoBigO uses `M` when the exponent
is named `N`. If the base or result already uses the chosen symbol, the bound stays unknown.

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
that touch neither slice. Reassigning either slice before the loop prevents a function-wide proof.
The loop still has a local bound based on the lengths at outer entry.
See [the annotation specification](annotations.md) for details.

### Report scope and diagnostics

Time includes nested work per invocation of a function or closure and per
execution of a statement or expression. A conditional cost alone cannot
settle a constant budget. See [certainty](annotations.md#35-certainty-established-conditional-estimated-unknown)
for the distinctions.

By default GoBigO checks each file independently.
[Package analysis](cli.md#package-analysis) checks active files together in
each directory. Both modes identify unloaded imports and gaps in type evidence.
A file can have gaps even when its package builds.

`analyze` shows the number of type errors and the first diagnostic with its
physical position. When more remain, it points to `gobigo explain` for the
complete list. Both commands state assumptions alongside individual results.

Terminal reports escape control characters (C0, DEL and C1) and invalid UTF-8
bytes in filenames, targets, import paths and diagnostics. For the same input
and analysis context, results appear in a deterministic order.

## A full report

[Read the worked report](analysis-report.md) to compare the summary and detailed
evidence for a slice sum, a scalar function and a declaration with an unknown cost.

[Documentation index](README.md)
