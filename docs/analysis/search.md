# Searching slices and strings

[Analysis guide](../analysis.md) · [All documentation](../README.md)

An early match can change the cost of a search. Check whether the report gives a single bound or
separate best and worst cases.

## Sequential comparisons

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
The [explicit loop](../annotations/examples.md#73-linear-traversal-with-early-return-and-input-dependent-paths)
calls `len` explicitly, so its two bounds depend on that name.

You can also use `for i := range values` and test `values[i] == target`.
The same best and worst cases apply whether you return the index or `-1`
or report membership with `true` or `false`. The proof requires a fresh
index and an exact access to the slice being searched. It excludes
`values[i+1]`, another slice and an index assigned with `=`.

In these sequential searches, the target can appear on either side of `==`.
Both `target == value` and `target == values[i]` preserve the same bounds.
The second form follows the comparison order in Go's `slices.Index`.
The proof still requires a direct comparison with the current element.
It excludes conversions, computed values and `target == target`.

You can also skip each mismatch with `continue` and return the first match.
Save this as `skip.go` and run `gobigo explain skip.go`.

```go
package demo

func Find(values []int, target int) int {
    for i := range values {
        if values[i] != target {
            continue
        }
        return i
    }
    return -1
}
```

This loop has the same best and worst cases as the direct equality test.
In first-match and membership scans, the target can appear on either side
of `!=`. The `if` must contain only an unlabeled `continue`, followed immediately
outside the `if` by `return i` or `return true`. An initializer, an `else`,
extra work or a `continue` on equality falls outside this proof.

With `data []byte` and `key byte`, both range loops compare one byte per
step. GoBigO establishes the same best and worst cases with `n` measured
in bytes. A range over a string visits rune starts and can skip bytes
inside a rune. To search every byte of a string, use an
[index scan](#scanning-by-index).

Each of these range searches also proves constant logical storage. `analyze`,
`explain` and the annotation summary report Θ(1) additional space and Θ(1)
output space per invocation, both established and unconditional. The scan
keeps only a fixed number of scalar values live and never duplicates the
input backing storage, so a miss or an empty slice add nothing, and neither
an early return nor bounded rune decoding changes either space bound. The
record claims no total, stack or allocation measure, and no statement inside
the declaration carries one. The explicit `len` scan, binary searches, the
palindrome check and string selection state no such record.

`gobigo check --max-time=constant find.go` exits 3. A budget requires one
established bound for the whole declaration. Neither case alone covers every input.

### Skipping a set of bytes

One guard can skip a whole set of bytes and hand back the index of the first
byte it does not skip. Save this as `delims.go` and run `gobigo explain delims.go`.

```go
package demo

func TokenEnd(data []byte) int {
    for i, c := range data {
        if c == ' ' || c == '\n' || c == '\r' || c == '\t' {
            continue
        }
        return i
    }
    return len(data)
}
```

`TokenEnd([]byte(" hi"))` returns the index **1**. `TokenEnd([]byte("  "))`
skips every byte and hands back the length, **2**. Let `n` count the bytes at
entry. GoBigO states two cases.

- **Best Θ(1).** The first byte is one the guard admits, which ends the scan
  after one step at any positive length. An empty or nil slice takes no step
  and still pays the setup and the closing return.
- **Worst Θ(1 + n).** Every byte is skipped until the last one, which the guard
  admits, or no byte is admitted and the closing return runs. One step visits
  one byte.

Neither case covers every input, so the declaration states no single bound and
`gobigo check --max-time=constant delims.go` exits 3. Both witnesses are at
every positive length: an arbitrarily long skipped prefix only adds steps to the
worst case, and a byte the guard admits at the front ends the scan in one step.

**The guard.** A term is `==` or `!=` between the loop's element and an integer
or rune literal, on either side, that the checker resolves to a constant inside
the byte range. `&&` and `||` combine terms under parentheses, but the element
itself is read as a plain identifier, so a parenthesized operand such as
`(c) == 0` is refused. Both sets of byte values must be nonempty: a guard that
skips every byte leaves no front hit to state and one that admits every byte
leaves no exhaustion, so each states a single family and falls outside this
rule. Any other term — an ordering comparison, a call, a named constant, an
indexed read, a conversion — refuses the shape even behind a short circuit,
because both sides of `&&` or `||` are always decided. One proof covers every
guard of this shape, whatever the delimiters, the operator spellings and the
literal values.

**Certainty.** The closing return reads the built-in `len` over the same
parameter, so both cases are conditional on one named precondition: a
declaration in another file could shadow the name, which the checked set does
not always read. The same precondition survives `--package`, where it is
restated as naming the checked files; nothing here settles it. A plain integer
literal, negated or not, such as `return -1`, reads no input, so the same guard
states both cases established with no precondition. Any other closing
expression — an index, a call, a conversion, a variable — falls outside the
rule.

**The scan.** The range must walk one plainly spelled `[]byte` parameter, denoted
by object rather than by spelling, with a fresh index and a fresh byte element
that neither bears that parameter's name. Further parameters are ignored,
including a blank one and an unused callback, because nothing the proof reads
can reach them; a loop variable may bear the name of one of those unused
formals, because the range declares it fresh. The hit must return the loop's own
index. A store into the input, a rewrite before the scan, a labeled `continue`,
an `else`, another statement between the loop and the closing return, a
single-index range over `data[i]`, a range over a `string`, a named slice type,
a named result, a method, a generic and a declaration the checker diagnosed each
fall outside this rule.

The record claims no comparison count. The guard short circuits, so one step
performs a number of comparisons the byte decides, and every step is costed as
constant work instead. The rule states no statement counts and no space record;
the first-match range above states constant logical storage for its own scans.

### Scanning down from the last byte

One guard can skip a whole set of bytes while the scan walks the input from the
last position down. Save this as `delims_down.go` and run `gobigo explain delims_down.go`.

```go
package demo

func TokenStart(data []byte) int {
    for i := len(data) - 1; i >= 0; i-- {
        c := data[i]
        if c != '!' && c != 10 {
            continue
        }
        return i
    }
    return -1
}
```

`TokenStart([]byte("hi!"))` returns the index **2**. `TokenStart([]byte("hi"))`
skips every byte and hands back **-1**. Let `n` count the bytes at entry.
GoBigO states two cases.

- **Best Θ(1).** If the guard admits the last byte, the scan returns in the first
  step at every positive length, whatever precedes it. A nil or empty slice takes
  no step at all and still pays the setup and the closing return.
- **Worst Θ(1 + n).** Every byte is skipped until the first one, which the guard
  admits, or no byte is admitted and the closing return runs. One step is one
  position, so an exhausted scan takes exactly `n` of them.

Neither case covers every input, so the declaration states no single bound and
`gobigo check --max-time=constant delims_down.go` exits 3. Both witnesses sit at
every positive length: an arbitrarily long skipped run only lengthens the worst
scan, and a byte the guard admits at the last position ends it in one step.

**The header.** The loop is the reverse indexed scan's own. The fresh index starts
at exactly the built-in `len` of the same parameter minus the literal one, its
guard admits exactly the nonnegative integers in either spelling, `i >= 0` and
`0 <= i`, and each pass steps that same index down by one, written `i--`, `i -= 1`
or `i = i - 1`, at constant cost. The index is signed storage, so it reaches `-1`
from zero and the scan stops. An offset such as `len(data) - 2`, the bare length,
the length of another object, another step and any other guard fall outside this
rule.

**Certainty.** The header reads the built-in `len`, so both cases are conditional
on one named precondition: a declaration in another file could shadow the name.
The same precondition survives `--package`, where it is restated as naming the
checked files, and nothing here settles it. The closing return has to be a plain
integer literal, negated or not, such as `return -1`, because only the integer
literal fallback is supported in this direction. A `len` read there is refused,
and so are an index, a call, a conversion or a variable.

**The guard.** [The same guard](#skipping-a-set-of-bytes) applies: `==` or `!=`
between the freshly read byte and an integer or rune literal the checker resolves
to a constant inside the byte range, combined with `&&` or `||` under parentheses,
on either side of the comparison. Both sets of byte values must be nonempty, so a
guard that skips every byte or admits every byte states a single family and falls
outside this rule. Any other term refuses the shape even behind a short circuit.

**The scan.** The body holds exactly three statements: one fresh byte read of
`data[i]` under a name that is neither the parameter's nor the index's, then that
guard, whose own branch is a bare unlabeled `continue`, with `return i`
immediately after it. A guard that returns inside itself, a second statement
inside the guard, a store into the input, a statement before the loop, an `else`,
a labeled `continue` and a wrong index fall outside this rule.

**The signature.** The declaration is a clean nonblank free function with
exactly one parameter: a plainly spelled `[]byte` under one nonblank name and no
other field of any type, so a formal cannot shadow the `len` the header reads.
The result is a plain unnamed `int`, and the `int` must be the predeclared type
itself, so a package declaration reusing the name refuses the rule. A
blank declaration or parameter name, a second name in the one field and an extra
parameter each refuse the rule, as do the shapes the shared gates refuse: a named
slice type, a shadowed `byte`, a named result, a method, a generic and a
declaration the checker diagnosed.

Like the range above, the record claims no comparison count, because the guard
short circuits and one step performs a number of comparisons the byte decides. It
states no statement counts and no space record, and no statement of the declaration
carries one.

### Selecting an existing string

Save this as `choose.go` and run `gobigo analyze choose.go`.

```go
package demo

func Choose(parts []string) string {
    for _, part := range parts {
        if part != "" {
            return part
        }
    }
    return ""
}
```

`Choose([]string{"", "a", "b"})` returns `"a"`. Let `n` count the strings at entry.

- **Best Θ(1).** The first element matches, or the slice is empty or nil.
- **Worst Θ(1 + n).** Only the last element matches, or no element matches.

A length mismatch settles the comparison immediately. When lengths match,
the comparison examines at most as many bytes as the literal contains.
Returning a string copies its descriptor. Two runtime strings could share
an arbitrarily long prefix, so the same reasoning would fail.

The guard may use `==` or `!=` with the literal on either side. It can
also skip unwanted elements with a bare `continue` followed immediately
after the `if` by `return part`. The fallback must be a string literal.
For `parts ...string` the bounds cover the callee only. They exclude the
caller's work to assemble the arguments.

`gobigo check --max-time=constant choose.go` exits 3. Neither case alone
provides a tight bound for every input.

### Finding a fixed string

A search can hand back the index of the first string equal to fixed text.
Save this as `find.go` and run `gobigo analyze find.go`.

```go
package demo

const marker = "ok"

func Find(words []string) int {
    for i, word := range words {
        if word == marker {
            return i
        }
    }
    return -1
}
```

`Find([]string{"a", "ok", "b"})` returns **1**. Let `n` count the strings at
entry. GoBigO establishes two cases.

- **Best Θ(1).** The first element matches, or the slice is empty or nil.
- **Worst Θ(1 + n).** Only the last element matches, or no element matches.

The size `n = len(words)` counts the strings at entry. The `range` reads the
slice descriptor directly, so a function named `len` cannot change this
traversal.

The guard compares the element with one fixed string, in either operand order.
The fixed string may be a string literal or a named string constant the checker
accepts; a constant the checker rejected does not fix its text. A length
mismatch settles the comparison immediately. When lengths match, the comparison
examines at most as many bytes as the fixed text holds, so its cost does not
grow with the input. Two runtime strings could share an arbitrarily long
prefix, so the same reasoning would fail.

The equality form returns the index. The guard may also skip unwanted elements
with a bare `continue` on `!=`, followed immediately after the `if` by
`return i`. A miss returns `-1`. This rule covers a plain `[]string`
parameter; the variadic `...string` spelling falls outside it. An
initializer, an `else`,
extra work, a mutation, a wrong operand, a shadowing range variable and a
declaration the checker diagnosed fall outside it as well.

This search also proves constant logical storage. `analyze`, `explain` and the
annotation summary report Θ(1) additional space and Θ(1) output space per
invocation, both established and unconditional. The scan keeps only a
fixed-width index and one string descriptor live and never copies the payload
behind a descriptor or duplicates the input backing storage, so a miss or an
empty slice add nothing and an early return changes neither bound. The record claims no
total, stack or allocation measure, and no statement inside the declaration
carries one.

`gobigo check --max-time=constant find.go` exits 3. Neither case alone provides
a tight bound for every input.

### Scanning by index

Indexing a string reads one byte, and the explicit loop calls `len` directly.
Save this as `byte.go` and run `gobigo explain byte.go`.

```go
package demo

func IndexOf(text string, key byte) int {
    for i := 0; i < len(text); i++ {
        if text[i] == key {
            return i
        }
    }
    return -1
}
```

`IndexOf("a界b", 'b')` returns **4** because `界` occupies bytes 1 through 3.
Searching for the continuation byte `0x95` returns **2**, a position inside
`界`. Indexing also reads invalid UTF-8 one byte at a time. A
[rune search](#finding-a-rune) only reports positions where a rune starts.

For `n = len(text)` bytes, a match at the front takes **Θ(1)** time.
A last-position match or a miss takes **Θ(1 + n)**. Both bounds depend on the
built-in `len`, so the [constant-time budget](../check.md) stays inconclusive.
A string range reads the length directly and avoids that assumption.

The same loop works with `data []byte, key byte` or `xs []int, key int`.
For a slice, `n` counts elements. All three forms can also return a `bool`
by returning `true` on a match and `false` after the loop.

GoBigO checks the parameter types, the unit increment and the exact index
used for each comparison. The loop guard admits exactly the strict comparison's
two spellings, `i < len(text)` and `len(text) > i`. Named results,
user-defined aliases and extra work inside the loop fall outside this rule.

### Statement counts for the indexed scan

For the canonical indexed scan — an `int` slice and an `int` target, a
zero-based `for` over `len(values)`, written either way around, and a final
`return -1` — the analysis also records conditional statement counts for the
statements of the scan. The proved
`[]byte`/`byte` and `string`/`byte` scans handing back their index carry the
same counts over their size in bytes: one byte comparison advances exactly one
index per mismatch, even inside a UTF-8 rune, so the same statement work is
counted over `n = len(data) in bytes` or `n = len(text) in bytes`. The target
may appear on either side of the comparison. Every count is measured per entry
into the loop, which for this shape is one invocation of the declaration. Two
loop bodies qualify: the equality form, whose body is exactly one `if` returning
the index on `==`, and the skip form, whose body is one `if` on `!=` holding a
bare `continue`, with the index returned after it.

The skip loop these counts describe is compact:

```go
for i := 0; i < len(values); i++ {
    if values[i] != target {
        continue
    }
    return i
}
```

| Statement | Count | Per entry into the loop |
| --- | --- | --- |
| The loop | iterations | `0 if n = 0, otherwise 1 to n` |
| The loop | guard evaluations | `1 to n + 1` |
| The `if` | equality or inequality evaluations | `0 if n = 0, otherwise 1 to n` |
| The `continue`, skip form | executions | `0 to n` |
| The `return` inside the loop | executions | `0 if n = 0, otherwise 0 or 1` |

An empty slice is a miss with only the one guard that fails before the fallback,
and the body is never entered. A first match at index `k` evaluates the guard and
the comparison `k + 1` times, enters the body `k + 1` times and returns once,
and never reaches the fallback. A miss evaluates the guard `n + 1` times,
compares, enters the body `n` times, returns from inside zero times and reaches
the fallback once. Only the skip form executes the `continue`, once for every
entry that does not match, so it runs `k` times on a first match at index `k`
and `n` times on a miss. The counts carry the pair's own size symbol, so a
parameter that owns `n` moves the counts to `m` the same way it moves the cases.
They are conditional on the same `len` assumption as the two cases. The
comparison test and, in the skip form, the `continue` carry cumulative
upper bounds of `O(n)`; the match return carries `O(1)`; the loop carries no time
bound, because an inclusive loop pays its setup and its guard even at `n = 0`, so
its counts grant no bound on its time.

`gobigo explain` states these counts and `gobigo analyze` prints none of them.
Each count is per entry into the loop. They stay conditional on the built-in
`len` assumption, count no cost twice and change no budget. The counts stay with
the canonical shape. Membership tests, including a byte scan handing back a
`bool`, range scans and binary searches state no statement counts, and neither
does a scan whose evidence does not type check.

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

### Trimming one byte at a fixed end

A trimming loop shrinks its input by one matching byte at a fixed end.
Save this as `trim.go` and run `gobigo explain trim.go`.

```go
package demo

func TrimLeading(text string, cut byte) string {
    for len(text) > 0 && text[0] == cut {
        text = text[1:]
    }
    return text
}
```

For `n = len(text)` bytes, an empty input or an immediate mismatch takes
**Θ(1)** time. An input of all `n` matching bytes takes **Θ(1 + n)** time.
The guard reads the built-in length before any byte, so it protects both
endpoints, and each successful iteration reslices away exactly one byte:
`k` matches take `k` updates and `k + 1` guard checks. The guard is checked
`k + 1` times in total. This mathematical count can exceed the largest `int`,
but the loop never computes it. The trailing form subtracts one from the
length only at positive length, and the final return copies one fixed-size
descriptor. Both bounds assume the built-in `len`, and the constant-time budget
remains inconclusive because the declaration has two cases. The reslice update
itself is Θ(1) per execution; the trailing form, whose endpoint reads `len`,
states it conditional on the same assumption.

The same proof covers the trailing form `s[len(s)-1] == c` with the update
`s = s[:len(s)-1]`, so the plain leading and trailing forms both work over a
`string` and over a `[]byte`, mirroring the standard library's byte trimming
helpers. The guard and the update must test and drop the same end, and every
`len` must be the built-in over the same parameter. The loop and the
declaration state no single bound and no iteration count. A blank function
name, an extra statement, a loop initializer or post, a comparison at another
index or against another key, a reslice with a third index, a nonprogressing
update, a named or type-mismatched result, an aliased or non-plain type, a
method or a generic and a declaration the checker diagnosed all fall outside
this rule.

A `[]byte` helper may also carry one further statement between the loop and
the final return, as the standard library's left-end byte helper does:

```go
package demo

func TrimLeading(data []byte, cut byte) []byte {
    for len(data) > 0 && data[0] == cut {
        data = data[1:]
    }
    if len(data) == 0 {
        return nil
    }
    return data
}
```

The check has to sit after the loop: a check before it would miss the
remainder the traversal consumed and leave that input to the final return. Its
guard must be the built-in `len` of the same parameter compared with `0`, and
its body exactly one return of the predeclared `nil`. After the loop, one
separate test checks whether the remaining length is zero. It returns `nil` on
initially empty input or exhaustion. A mismatch leaves a nonempty slice for the
final return.

For `n = len(data)` bytes the two cases stay Θ(1) and **Θ(1 + n)**, so `n = 0`
is safe. The `n` updates and the `n + 1` in-loop guard checks of the worst path
are counted as before. The check after the loop is a guard of its own and one
further constant test those `n + 1` do not include: for an input of all `n`
matches the loop guard is evaluated `n + 1` times and the check after the loop
is one separate evaluation on top, while on an immediate mismatch the loop
evaluates its guard once and this check is one separate test. An all-matching
input leaves no byte, so that path returns `nil` and skips the final return of
the residual slice. Both bounds are conditional
on the built-in `len` and now also on the predeclared `nil`, and the
constant-time budget remains inconclusive because the declaration has two
cases. A `string` input has no nil to return, so the exit admits a slice alone,
and any other statement in that position, an initializer or an `else` on the
check, a different operand or operator, a shadowed `len` and a package-level
declaration of `nil` all keep the declaration outside the rule.

## Halving the search interval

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
candidates. The time bounds hold for any input order, but a reliable lookup
requires sorted input. GoBigO leaves the [constant budget](../check.md) inconclusive.

You can replace the `switch` with this `if` chain and get the same best and
worst cases. Keep the loop guard and midpoint calculation unchanged.

```go
        if a[center] == key {
            return center
        } else if a[center] < key {
            low = center + 1
        } else {
            high = center - 1
        }
```

GoBigO also recognizes two variations. You can return on equality in a
standalone `if`, then use a second `if` and `else` to choose which endpoint to
move. Or you can test `<` and then `>`, returning the midpoint in the final
`else` when the values are equal.

The loop guard admits exactly the inclusive comparison's two spellings,
`low <= high` and its mirror `high >= low`, over the same two endpoints. A
reversed direction, an exclusive operator or another object falls outside this
rule.

The proof checks the entire loop. Extra work, an `if` initializer, a comparison
at another index or an update to the wrong endpoint prevents GoBigO from
reporting these cases.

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

The loop guard admits exactly the strict comparison's two spellings, `lo < hi`
and its mirror `hi > lo`, over the same two endpoints. The at-most upper bound
below keeps the same guard.

Sorted input matters for the returned position. The cost bound holds regardless of order.
The [constant-time check](../check.md) stays inconclusive because of the `len` assumption.

Changing the comparison to at-most (`values[mid] <= key`) is the upper bound: it returns
the insertion point after equal keys, or `len(values)` if none is greater. For
`[]int{1, 4, 4, 9}` and key `4`, it visits indices 2 and 3 and returns **3**, while the
lower bound returns 1, so the difference `3 - 1 = 2` counts the elements equal to 4.
GoBigO proves the same **Θ(1 + log₂(1 + n))** bound for the declaration and the loop,
conditional on the built-in `len`.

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
`⌈w/2⌉` of the previous `w` candidates. The loop guard admits exactly the
strict comparison's two spellings, `left < right` and its mirror `right >
left`. The loop and the whole function take **Θ(1 + log₂(1 + n))** time for
`n = len(samples)`, conditional on the built-in `len`. Input order can change
the path. Every path has the same growth rate.

### First occurrence

The [half-open search](#half-open-binary-search) returns an insertion point.
To find the first matching index in a sorted slice, save each match and keep
searching to its left. Save this as `first.go` and run `gobigo explain first.go`.

```go
package demo

func FirstOf(items []int, key int) int {
    left, right, found := 0, len(items)-1, -1
    for left <= right {
        mid := left + (right-left)/2
        if items[mid] >= key {
            if items[mid] == key {
                found = mid
            }
            right = mid - 1
        } else {
            left = mid + 1
        }
    }
    return found
}
```

Searching `[]int{1, 4, 4, 4, 9}` for `4` visits indices 2, 0 and 1.
The search records index 2, then replaces it with the earlier match at
index 1. It returns **1**. Searching for `2` returns **-1**.

With `n = len(items)`, GoBigO reports **Θ(1 + log₂(1 + n))** for the
declaration and the loop, conditional on the built-in `len`. A width `w >= 1`
leaves either `⌊w/2⌋` or `⌊(w−1)/2⌋` candidates, and `w = 1` leaves zero.
The midpoint stays inside the interval without adding the endpoints, and an
empty input pays for the initial guard without indexing the slice.

The loop guard admits exactly the inclusive comparison's two spellings,
`left <= right` and its mirror `right >= left`, over the same two endpoints.

A match updates the saved index and the search continues. At a given length,
the shortest and longest runs differ by at most one step. Sorting matters for
finding the first match. The time bound holds in any order.

### Last occurrence

The mirror of the [first occurrence](#first-occurrence) search uses the same closed
interval, guarded the same two ways, with an at-most comparison (`items[mid] <= key`)
and a nested `==` store, then `left = mid + 1` in that branch and `right = mid - 1` in
the else. Searching `[]int{1, 4, 4, 4, 9}` for `4` visits indices 2, 3 and 4, records 2
and then 3, and returns **3**. Searching for `2` returns **-1**.

With `n = len(items)`, GoBigO reports the same **Θ(1 + log₂(1 + n))** bound for the
declaration and the loop, conditional on the built-in `len`. As with the first
occurrence, sorting matters for finding the last match, but the bound holds in any
order.
