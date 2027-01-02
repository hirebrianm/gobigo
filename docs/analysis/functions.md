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
signature fixes the argument count. The leaf performs no work of its own beyond
the invocation, so the call costs the sum of its arguments and one constant, and
an argument whose cost grows with an input size makes the whole call grow with
that same size: `Leaf(Sum(x))` takes Θ(1 + n) with `n = len(x)`. Every argument
still has to carry a proved cost, including arguments the function ignores.
For example, `Add(x, 1)` qualifies when `Add` returns the sum of two integers.
The call evaluates every argument, so an argument the rules can cost but cannot
bound unconditionally is composed like any other and the call keeps the
precondition that argument carries: `Add(x, len(xs))` is conditional on the
predeclared name not being shadowed and established under a clean active
package. An argument the rules cannot cost at all refuses the call instead of
riding up onto it, and is named in that refusal. A refusal the sum states over
the whole argument list — two arguments growing in two input sizes, or work
that may not run to completion — names no argument, because no one argument
failed. A single call supplying several results also falls outside this rule.

A leaf can use numeric and Boolean constants whose values the type checker
knows. With `const limit = 10`, a helper returning `x < limit` can qualify.
Changing the declaration to `var limit = 10` makes the helper read mutable
package storage and leaves the call unknown. GoBigO checks what each name
refers to, including `true` and `false`. A constant the type checker rejected
stays outside the leaf too: a name the source declares twice still leaves a
usable value around, so a helper reading one is no leaf and its call stays
unknown.

A leaf can combine scalar comparisons with `&&`, `||` and `!`. For example,
`return r < 32 || (r >= 127 && r <= 159)` qualifies for a rune parameter.
GoBigO checks both sides even when one may be skipped. An index, a dereference,
a division, a remainder, a shift or a read of mutable global storage on either
side keeps the declaration outside the leaf rule, so the caller inherits nothing
from it. A call is no longer such an operand: one the wrapper rule below composes
leaves the caller its bound.

A function whose own body calls another function is no leaf either, so a third
function calling `Next` composes its bound only through the wrapper rule below. With
[package analysis](../cli.md#package-analysis), moving `Twice` into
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

### One call, one wrapper

**A direct call to a free-function wrapper carries the bound its own declaration
states.** Save this example as `wrapper.go`.

```go
package demo

// Total adds one to the doubled value of x.
func Total(x int) int {
    return Double(x) + 1
}

// Double is a wrapper over a scalar leaf.
func Double(x int) int {
    return Twice(x)
}

// Twice doubles a scalar.
func Twice(x int) int {
    return x + x
}
```

`Double` is a wrapper. Its body holds no branch, loop, label, goroutine or deferred
call and no function literal, it assigns only to its own locals or to the blank
identifier and references no package variable directly, it reaches its own end, and the only
call it makes is one to a scalar leaf. The ordinary rules already bound that whole
declaration, so the call reads that bound: the invocation,
the evaluation of the arguments and the fixed-width result each add a constant, and a
growing argument carries its own growth. A second wrapper over `Double` composes the same
bound, and a chain of wrappers terminates because a declaration whose proof is already
running is refused rather than entered again.

The rule speaks for the callers only. `Double` keeps the bound its own declaration earned
and publishes the record it always did, and nothing here states storage, resolution or
dispatch. A call through an interface names no declaration, so it is refused rather than
reasoned about.

The calls a body may hold are the ones the rules already admit: a scalar leaf, a scalar
value-receiver method leaf, a plain scan helper, another proved wrapper, a checked
fixed-width scalar conversion, or the predeclared `len` or `cap`. A conversion names a
type and dispatches nothing, so the gate admits the syntax by the checker's own
identity and the conversion rule's validation — both types fixed-width scalar, the
operand resolved and the whole conversion inside no subtree the checker faulted —
while the enclosing walk still inspects every operand the body holds, and the
completion, broken-name and whole-declaration checks apply as they do to every
candidate. A body that is only a conversion is a wrapper like any other:
`Narrow(x int64) uint` returning `uint(x)` is a proved declaration, and
`Via(x int64) uint` returning `Narrow(x)` composes it — a constant over constant
actuals, conditional on the predeclared type name and established under a clean
active package, and a growing actual keeps its own growth. A method leaf is read the one
way the method rule reads it — the checker's
own selection, the scalar value receiver and the shared slot index — so a name the source
declares twice over, a pointer or interface receiver and a method that is no leaf stay
refused. Admitting a callee says only that the body holds nothing this rule refuses; what
the declaration costs is still the whole-declaration bound the ordinary rules proved for
it, so a receiver form that rule refuses leaves the candidate no summary either.

The call evaluates every argument, so an argument the rules can cost but cannot bound
unconditionally is composed like any other and the call keeps the precondition that
argument carries. A call of a wrapper over a `len` helper is therefore conditional on
the predeclared name not being shadowed wherever the analysis cannot show otherwise,
and established under a clean active package. A wrapper over a `cap` read carries the same
capacity precondition, and a method call whose argument reads a map's length carries that
map's own premises instead. A precondition nothing can settle — a map's entry count, say —
keeps the call conditional however clean the directory is, and an argument the rules cannot
cost at all refuses the call instead of riding up onto it.

A wrapper whose own work grows states the caller's own size, and only over the actual
that stands in the position of the parameter that size belongs to — never over the first
slice in the list and never over a matching spelling. That actual has to denote, by the
checker's own object, an unchanged plain `[]int` parameter of the declaration that holds
the call. A call may carry any number of arguments, and each one is charged once where
the call evaluates it: an actual the wrapper never reads is still charged, and one that
grows in the same size adds to the bound beside it. An actual that grows in a second
independent size states the sum of the two lengths, and the wrapper's own work is then
stated in the symbol the composed bound renders that size in, which may differ from the
symbol a single size over the same object would use. `Span` below hands `values` to
`Count`, which forwards the scan helper of [Returning the result of a slice
scan](#returning-the-result-of-a-slice-scan), and all three state **Θ(1 + n)** in their
own parameter:

```go
package demo

// Count hands its slice to a scan helper.
func Count(values []int) int {
    return sum(values)
}

// Span forwards Count one hop further out.
func Span(xs []int) int {
    return Count(xs)
}

func sum(items []int) int {
    total := 0
    for _, v := range items {
        total += v
    }
    return total
}
```

A reslice, a derived slice, a package variable, a field and a rewritten parameter are not the
unchanged plain `[]int` parameter the wrapper's size is stated over, so the length correspondence
that size would need is unproved for them whatever length they happen to hold, and a body that
stores through a shape that is not its own local or the blank identifier, or that names a
package variable, states no bound here, so the call stays unknown. So does a third argument that
grows in a third input size, since the bound can carry only two distinct lengths, and so does an
argument the rules cannot cost. So does a body that may not reach its own end or returns before
its last statement, however constant the declaration's own bound looks: a caller reads a bound
as work every invocation pays for.

A proved scan a body calls may still read or write the elements a slice argument shares; only
the length the caller's own size counts is preserved by handing a descriptor over.

This excerpt comes from `gobigo analyze wrapper.go`.

```text
wrapper.go
  func Total, line 4: Θ(1)
  func Double, line 9: Θ(1)
  func Twice, line 14: Θ(1)
    additional space: Θ(1) per invocation
    output space: Θ(1) per invocation
```

### One call, one established constant callee

**A direct call of a guarded same-package free function carries the bound that
declaration already states.** Save this example as `call.go`.

```go
package demo

// Total subtracts the guarded value of x from three.
func Total(x int) int {
    return 3 - Choose(x)
}

// Choose doubles a non-negative scalar and refuses a negative one.
func Choose(x int) int {
    if x < 0 {
        return 0
    }
    return x * 2
}
```

`Choose` opens with a guard, which is the shape the guard rule proves a bound for, its
parameters are named and of fixed-width scalar or underlying string type the source
declares soundly, its one result is an
unnamed fixed-width scalar, and the ordinary rules already proved that whole declaration
as an unconditional Θ(1) with real evidence. The call reads that one bound: the
invocation, the evaluation of the arguments and the fixed-width result each add a
constant.

The route reads exactly one hop and proves nothing new about the callee's body. A callee
is admitted only when the calls its body holds are ones the ordinary rules already cost —
a scalar leaf, a constant-table read, the predeclared `len` or `cap`, or a fixed-width
scalar conversion — so no call chains through it and a cycle states no first callee to
settle. Every argument is charged once where the call evaluates it, so a literal or a
saved value keeps the constant the call always had and an argument whose own cost grows
with an input size makes the whole call grow with that same size.

The call states a cost only. No record of it promises a completion, an absence of
mutation or an effect. A guarded callee whose own body may not run to completion — a
division its guard does not exclude, say — keeps the constant cost the source performs
before that division, while a growing composition beside it stays unknown, because work
after the call then rests on an invocation that may not finish. A guarded callee whose
body stores into storage the declaration does not own — package storage, say — earns no
bound of its own under the guard rule, so its call stays unknown too; that refusal is
the guard rule's, not this route's.

Where the callee's own bound is conditional the route reads no bound and the caller keeps
the unknown it always had: a guarded string helper reading `len` in one isolated file
states its Θ(1) conditionally, and only an intact active directory settles that premise
for every reader.

This excerpt comes from `gobigo analyze call.go`.

```text
call.go
  func Total, line 4: Θ(1)
  func Choose, line 9: Θ(1)
```

### One call, one method leaf

**A direct call to a scalar value-receiver method leaf carries its cost.** Save this example as `call.go`.

```go
package demo

// Phase is a small state value.
type Phase uint8

const (
    Started Phase = iota
    Done
    Failed
)

// Finished reports whether p is Done or Failed.
func (p Phase) Finished() bool { return p == Done || p == Failed }

// Stable calls the leaf, so it is not itself a leaf.
func (p Phase) Stable() bool { return p.Finished() }

// Ready reports whether p is Finished.
func Ready(p Phase) bool { return p.Finished() }
```

`Finished` compares a fixed-width value with up to two constants. Each comparison
takes constant time. The second runs only when the first is false.
The checker resolves `p.Finished()` in both callers, regardless of declaration
order. All three declarations meet the constant-time budget. A call to
`Stable` stays unknown because its body contains a call.

A method leaf has a named scalar value receiver, named scalar parameters
if any, and one unnamed scalar result. Its single return can use the receiver,
parameters and known constants. It cannot depend on a call, an index, a
dereference, division, a remainder, a shift or a read of mutable global data.

At the call site, use a variable or a direct field path such as `item.Phase`
of the exact receiver type, and the receiver's read has to be an established
constant. The callee's own work is one constant its body states, and the
arguments are costed beside it: the call is that constant plus the sum of its
arguments, so an argument whose cost grows with an input size
makes the whole call grow with that same size — `n.Id(Sum(x))` takes Θ(1 + n)
with `n = len(x)` and charges `Sum(x)` once, where it runs — and that sum states
the growth only over an operation that runs to completion. An argument the rules
can cost but cannot bound unconditionally is composed like any other and the
call keeps the precondition that argument carries, and one the rules cannot cost
at all refuses the call instead of riding up onto it.
Pointer steps, promotion, interface dispatch,
method values, method expressions and generic receivers stay outside this
rule, and so does a method name the source declares twice over on one
receiver type, which states no single method whatever copy the checker
resolves. The proof covers time only. Run `gobigo explain call.go` for the evidence.
This excerpt comes from `gobigo analyze call.go`.

```text
call.go
  func (Phase) Finished, line 13: Θ(1)
  func (Phase) Stable, line 16: Θ(1)
  func Ready, line 19: Θ(1)
```

### One call, one word transform

**A direct call to an unsigned word transform carries its cost.** Save this example as
`transform.go`.

```go
package demo

// Fold swaps the two half-words of x.
func Fold(x uint32) uint32 {
    x = x>>16&0xffff | x&0xffff<<16
    return x
}

// Rotate turns x one bit to the right and folds the result.
func Rotate(x uint32) uint32 {
    x = x>>1 | x<<31
    return Fold(x)
}
```

`Fold` takes one unsigned integer by value and hands one back of that same type. Its
body holds no branch, no loop and no other storage: one store into its own parameter and
one return, over the parameter, constants whose values the type checker resolved, and
shifts by a constant count. The ordinary cost rules already cover each of those operations,
so one invocation of `Fold` is an established Θ(1) and the call inside `Rotate` carries it.
`Rotate` stores the rotated word into its own parameter and returns that one call, and its
own invocation is a constant under those same rules.

The transform's own work is one constant — its own stores and shifts — and the arguments are
costed beside it, so a direct call is that constant plus the sum of its arguments, and every
evaluation adds that sum again. An argument the rules can cost but cannot bound
unconditionally is composed like any other and the call keeps the preconditions
that argument carries: `Fold(uint32(len(cells)))` is conditional on the
predeclared name and on the conversion of the actual, and an intact active package settles
both, while a map's entry count keeps the call conditional however clean the directory is.
An argument the rules cannot cost at all refuses the call instead. The enclosing function
still needs a proof of its own.

An unsigned word transform is a free function with no receiver, no type parameters and
no variadic parameter, exactly one named parameter of unsigned integer type, and one
unnamed result of that same type, so each invocation passes one unsigned integer
argument and returns one of the same type. Its body is local constant declarations, at
least one plain store into that one parameter, and one final return. The type checker's
own object names the parameter, so a store to a package variable, a field or an element
that happens to share the spelling does not qualify. Every argument of a nested
transform call is word work too, measured by the same gate.

The chain resolves by object identity, lazily and once per declaration, and one chain
covers the whole [package selection](../cli.md#package-analysis), so neither declaration
order nor file order decides a verdict. A chain that reaches a declaration whose proof is
already running stays unknown, so a chain always terminates and a cycle never proves
itself.

This rule leaves the following unknown: a second parameter, an unnamed or blank
parameter, a signed or non-scalar parameter, a generic, variadic or method declaration,
a named result or a result of another type; a short declaration, a local type declaration,
a compound assignment, an increment, a branch, a loop or any other statement; arithmetic on
the parameter, which is not a bit rearrangement; a conversion, a selector, a method call,
a division, a comparison, a unary operation, an index, a dereference, a read of storage the
declaration does not hold, and a shift whose count is not a constant the checker
resolved to a non-negative value; a constant or a type name the checker rejected, held
by the declaration or passed by one of its calls; a callee whose own declaration is
unproved; and a cycle. The one gate every supported call shares still applies: a
matching arity, no ellipsis, no multi-value result, and an argument the rules have to
be able to cost at all. Only time is proved. No storage measure is stated, and no
declaration keeps a different bound than its own rules give it. Run
`gobigo explain transform.go` for the evidence. This excerpt comes from
`gobigo analyze transform.go`.

```text
transform.go
  func Fold, line 4: Θ(1)
  func Rotate, line 10: Θ(1)
```

### One call, one constant-table read

**A direct call to a constant-table read carries its cost.** Save this example as
`table.go`.

```go
package demo

// Widths is the byte-width table the package declares as one constant string.
const Widths = "\x00\x01\x02\x03"

// Bits8 reads the one element of the table x selects.
func Bits8(x uint8) int { return int(Widths[x]) }

// LeadingZeros8 subtracts that read from a constant.
func LeadingZeros8(x uint8) int { return 8 - Bits8(x) }
```

`Widths` is one constant string the checker resolved to a compile-time value, so `Widths[x]`
reads one byte of a table whose length and contents the source itself fixes. `Bits8` takes
one fixed-width scalar by value and hands one back, and every call its body holds is a
conversion the checker verified, so one invocation reads at most one element of that constant
string. The call inside `LeadingZeros8` therefore carries a constant.

The read's own work is one constant, and the arguments are costed beside it, so a direct call
is that constant plus the sum of its arguments, and every evaluation adds that sum again, so
two calls in one fixed expression are charged twice. An argument the rules can cost but cannot
bound unconditionally is composed like any other and the call keeps that precondition beside
the ones the read's own bound carries, so `8 - Bits8(uint8(len(xs)))` keeps all three: the
conversion inside the helper, the predeclared name and the conversion of the actual. Each of
the three is a shadow premise, so an intact active directory discharges them and the call
becomes established there, while a precondition no directory can settle — a map's entry
count, say — keeps it conditional however clean the set is. An argument the rules cannot cost
at all refuses the call instead. The enclosing function still needs a proof of its own.

A constant-table read is a free function with no receiver, no type parameters and no
variadic parameter, exactly one named non-blank parameter of fixed-width scalar type, and
one result of fixed-width scalar type, named or not. Every call anywhere in its body must be
a fixed-width scalar conversion the checker verified, which is what keeps a cycle and a
dynamic dispatch out of the rule, because no helper this rule admits can reach another one.
The body then takes one of two shapes. Either it is that single return, or the rule for
[a guard chain that accumulates a scalar](branches.md#a-guard-chain-that-accumulates-a-scalar)
proves it, and that rule reads a named result. In both cases the returned expression reads
at least one element of a table the source declares as a constant string: an index whose
subject the checker resolves to a constant of string type. Every index anywhere else in the
body reads such a constant too, and every constant the body names — an index subject, an
offset, a guard condition — is one no checker diagnostic reaches. The count the call states
is the source's own: the number of index expressions the body writes. The body holds no
loop, each guard runs at most once and the return runs once, so one invocation reads at
most that many elements of the table and no more.

The chain resolves by object identity, lazily, and each candidate's verdict is settled once
and cached, refusal included, so neither declaration order nor file order decides a verdict
and no candidate is proved twice. The table scan itself is one walk that settles the body's
calls, constants and indexes together and stops at the first refusal, so the returned
expression is still required to hold at least one sound index even when an earlier refusal
skips it. A cycle never proves itself: the rule holds no recursive chain, because the
no-calls gate refuses any helper that calls another one, so a cycle refuses at that gate
instead of at a proof in progress.

The call keeps its own constant, and the enclosing operation is a different question. A
composed operation states a growing bound only when every part of it runs to completion,
and the index this rule reads is not proved safe — not even a literal one inside the
length of the table — so a straight-line operation holding a proved read beside a growing
part states no growing bound. The same premise reads a call of the read itself, so an
actual that grows states no growing bound through it either. Add this to `table.go`, with
`sum` from [Returning the result of a slice scan](#returning-the-result-of-a-slice-scan) and `Leaf`
from [The scan inside ordinary work](#the-scan-inside-ordinary-work):

```go
func Key(i int) byte { return Widths[i] }

func Grow(values []int) byte { return Key(sum(values)) }

func Before(values []int) int {
    _ = Bits8(9)
    return sum(values)
}
```

`Grow` is unknown. Its argument is evaluated first and keeps Θ(1 + n) in its own right, and
the refusal is the read's own guard rather than the argument's: the index inside `Key` reads
storage no rule proves safe, so the rules cannot state that this invocation runs to
completion, and completion is what a growing bound needs. They withhold the bound instead of
reasoning about when each part finishes.

`Bits8` reads a four-element table at 9, so the invocation ends before the scan runs and
`Before` states no bound. The read keeps Θ(1) per evaluation and the scan keeps
Θ(1 + n); only the operation holding both stays unknown. The same body with `_ = Leaf(9)`
in place of `_ = Bits8(9)` still composes Θ(1 + n).

This rule leaves the following unknown: a second parameter, an unnamed or blank parameter,
a generic, variadic or method declaration, a parameter or a result that is not a
fixed-width scalar; a body that is neither one return nor a proved guard chain, which
includes a loop, a branch that is not a guard, and a guard chain whose result is unnamed;
any call in the body that is not a verified scalar conversion, including a call to another
helper; an index anywhere in the body whose subject is not a constant string the checker
resolved without a diagnostic — a variable, a field, an array, a slice or a computed string;
a body that reads no table element; a constant the checker rejected named anywhere in the
body, as a table, an offset or a guard condition; a type name the checker rejected, held by
the declaration or named by one of its conversions; a callee whose own declaration is
unproved; an indirect or shadowed callee; and a cycle. The one gate every
supported call shares still applies: a matching arity, no ellipsis, no multi-value
result, and an argument the rules have to be able to cost at all. Only time is proved. No storage
measure is stated, no bounds safety is claimed for the table index, and no declaration keeps
a different bound than its own rules give it. Run `gobigo explain table.go` for the
evidence.

The conversion inside the helper still names the predeclared type `int`, so a file checked
on its own keeps that assumption, and so does the caller:

```text
table.go
  func Bits8, line 7: Θ(1) (conditional)
    conditional on: no unchecked source shadows the predeclared type int
  func LeadingZeros8, line 10: Θ(1) (conditional)
    conditional on: no unchecked source shadows the predeclared type int
```

The same source analyzed as one [package](../cli.md#package-analysis) is checked against the
whole active set, which settles the name and replaces the assumption with that completeness
fact:

```text
Package files in .:
  table.go
table.go
  func Bits8, line 7: Θ(1)
  func LeadingZeros8, line 10: Θ(1)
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

#### The scan inside ordinary work

The call keeps its bound wherever an ordinary expression holds it, not only in a
bare return. Add this function beside `Total` above.

```go
func Wrap(values []int) int {
    total := sum(values)
    return Leaf(total)
}

func Leaf(n int) int { return n + 1 }
```

`Wrap` takes **Θ(1 + n)** with `n = len(values)`, and so does the statement that
stores the scan. The scan is charged once, at the call that performs it, and the
store is charged at the store. Reading `total` back afterwards is the constant
read of a local, so `Leaf(total)` and the return that hands it back are both
Θ(1). Nothing is charged twice and nothing is lost.

With `sum` and `Total` above it in `total.go`, the two functions land at lines
15 and 20:

```text
  func Wrap, line 15: Θ(1 + n)
    statement, line 16:5: Θ(1 + n)
    expression, line 16:14: Θ(1 + n)
    statement, line 17:5: Θ(1)
    expression, line 17:12: Θ(1)
```

A `var` declaration carries the same bound, since it too charges each initializer
once where the declaration runs it. An ordinary reassignment works the same way,
so `total := 0` followed by `total = sum(values)` states the same bound at the
assignment. Arithmetic around the argument works too: `sum(values) + k` states
Θ(1 + n) in `n = len(values)`, and a second leaf around it adds only its own
constant. A length beside a growing operand is not that arithmetic:
`Leaf(sum(values) + len(values))` states **Θ(1 + n)**, conditional rather than
established, because the predeclared `len` may be shadowed by a declaration in
another file of the package, which this analysis cannot read. The conditional bound
is a residual this rule leaves, not one it promotes; directory settlement promotes
a conditional constant only, so the bound stays conditional in a checked directory
as well as in a file.

The eager unary and comparison rules compose the same sum: `-sum(values)`,
`^sum(values)`, `sum(values) == 0`, `!(sum(values) == 0)` and an ordering of the
scan against a scalar each state **Θ(1 + n)**, the operator adding only its own
fixed-width step, and a comparison of two scans over two parameters states the
same **Θ(1 + n + m)** the arithmetic sum states, with two calls over one object
charged once each into that one size. A short circuit is not eager: `&&` and
`||` may skip their right operand, so the boolean rule keeps refusing a growing
operand on either side and states no bound for the skipped growth.

The explicit conversion rule composes the same sum: `Count(sum(values))` for a
declared `type Count int32` states **Θ(1 + n)**, the conversion adding only its
own fixed-width step. The [conversion guide](values.md#fixed-width-scalar-conversions)
states how the operand, the type-shadow premise and a `len` residual compose.

The bound carries the input sizes the growing parts add up to. Two operands that grow in two
different parameters state the sum of the two lengths, so
`func Two(a, b []int) int { return Leaf(sum(a)) + sum(b) }` takes **Θ(1 + n + m)** with
`n = len(a)` and `m = len(b)`, and a body that saves the two scans to locals and then adds
them states that same bound. Whether two parts state one size or two is read off the
parameter object each counts and never off the symbol either renders, so one object read by
two parts is one length however many parts read it, and two parameters that happen to share
a symbol stay two sizes. A sum over two sizes takes the first two symbols in `n, m, p, q`
that differ from both parameter names, in the order the parts spell them. A third operand
that grows in a third parameter is a size no rendered bound carries a term for, and the
declaration stays unknown rather than stating one of its sizes and dropping the other. So
does a body that holds a loop: what such a body costs is the decision of the loop rules,
which read the statements around the loop.

The premises are the ones the call already needs. The argument has to be the
caller's own slice parameter handed over unchanged, so a subslice, an `append`
result or a package variable leaves the call unknown. A parameter the body
rewrites leaves a call over that parameter unknown too, and the tracking is per
parameter rather than per declaration: in
`func Peers(x, y []int) int { second := sum(y); y = x; return second + sum(x) }`
the first call stays unknown, because the walk marks `y` for any store anywhere in
the body and does not read the order the calls run in, while `sum(x)` keeps
Θ(1 + n) on the parameter nothing rewrites. An assignment, a `for ... = range`
store and taking the address of a parameter each mark the parameter they name.
The callee has to be the declaration the checker resolved, so
a name the source declares twice, a parameter that hides the helper and a call
through a function value each leave it unknown. Added work the rules cannot bound
leaves the whole declaration unknown even though the scan beside it keeps the
bound it earned on its own.

One further premise covers every part that grows. A bound states work every
invocation pays for, so a composed operation refuses a growing claim when a part
may not run to completion: a division or remainder whose divisor is not a
strictly positive integer constant, a shift whose count is not a nonnegative
integer constant, an index that may fall outside the storage it reads or an
access through a nil pointer. This proof accepts integer literals and names of
checked integer constants, including parentheses around either. It excludes
inline arithmetic such as (1+1). A negative signed runtime count can panic. The
proof conservatively excludes all runtime counts, including unsigned counts, and
safe negative constant divisors. So `sum(values) >> 1`, `sum(values) >> Step`
for a declared `const Step = 2` and `sum(values) / 2` each state **Θ(1 + n)**,
the fixed-width step adding only its own constant; a zero shift count is
accepted, while a quotient or a remainder needs a strictly positive constant
divisor. The reading applies only to a well typed binary integer operation, and
the operands are still walked, so a trap inside either — an index, a
dereference or a refused call — refuses the whole operation. A direct call of a
[constant-table read](#one-call-one-constant-table-read) is refused the same
way: the index its body writes is not proved safe, and even a safe one cannot be
vouched for here, so the trap sits inside the callee and not in the caller's own
syntax. The parts that did run keep the bounds they earned on their own.
The scan rules keep their own narrower guards; this is the wider premise the
shared combination applies, and one straight-line
[range body](loops.md#straight-line-range-eligibility) reads its updates under
the same constant-operand decision. Constant work is untouched, since `x / y`
and `k * 2 + 1` stay Θ(1) as they were.

#### A helper proved over two passes

The helper may make two sequential passes over its one parameter instead of one. Save
this beside `Total` above and run `gobigo explain total.go`.

```go
func Twice(values []int) int { return pair(values) }

func pair(items []int) int {
    first := 0
    for _, v := range items {
        first += v
    }
    second := 0
    for _, v := range items {
        second += v
    }
    return first + second
}
```

`Twice` still takes **Θ(1 + n)** with `n = len(values)`, because both passes visit the
length `values` defines. Only the record differs, and it keeps the two counts apart:
the call and the return name the two full traversals of one call. Substituting
`pair(values)` for `sum(values)` in the fixed-header examples below makes the loop and
the declaration report eight calls with two full traversals each, never one multiplied
number. Nothing in the record claims the elements are left as they were, since a proved
helper may still store into them.

Two passes count only where the rules prove both. A reslice between the two, a third
traversal, a pass whose cost is only conditional, and a helper that itself only
forwards each leave the caller unknown.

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

Eight calls to `sum` each traverse `n = len(values)` elements. The loop and the function take
Θ(1 + n), including setup for empty input. Each `+=` costs Θ(1 + n) because it includes one call.
`gobigo check --max-time=constant total.go` reports this declaration over the O(1) budget
and exits 2.

You can replace `total += sum(values)` with `total = total + sum(values)` or
`total = sum(values) + total`. The addition and assignment each include the same call and cost
Θ(1 + n) per execution.

An assignment with no addition, a sum of two calls, a nested sum, and a sum that names the loop
index or any local but the accumulator each leave the declaration unknown.

The count must be positive. With zero iterations the helper never runs, so this rule cannot
prove linear time. A variable that hides a named constant also prevents this proof. Other rules
may still apply.

The example counts up from zero. You can also count down with `for i := 8; i > 0; i--`. Both
forms follow the [fixed-count loop rules](loops.md#fixed-count-loops). The countdown makes
eight passes, eight decrements and nine guard checks. GoBigO writes the check count as `8 + 1`
so the calculation remains valid even at the maximum `int` count.

A bare integer range needs no counter. Add this function beside the two above.

```go
const passes = 2 * 4

func EightRanges(values []int) int {
    var total int
    for range passes {
        total += sum(values)
    }
    return total
}
```

The bare header states the count and declares no index. The call and the addition inside it
still report one scan each. The accumulator may be written `total := 0` or `var total int`
with any of these headers. All three forms pass the caller's slice to the helper unchanged,
which fixes the slice's length and nothing about its elements, so an eligible helper may
still store into the elements it visits. The helper has to be a proven scan of that same
slice, and an unknown callback keeps its cost unknown even when the loop count is fixed.

#### Scans accumulated over a slice

The pass count may come from a slice. Add this function beside `sum` above.

```go
func Work(rounds, values []int) int {
    total := 0
    for range rounds {
        total += sum(values)
    }
    return total
}
```

For `n = len(rounds)` and `m = len(values)`, each of the `n` iterations makes one call that
traverses `m` elements once or twice, so the loop and the declaration both take
**Θ(1 + n·(m + 1))**, while the call and the addition alone take **Θ(1 + m)** over one
execution. If `rounds` is empty, the function pays only setup. Even if `values` is empty,
each iteration still calls the helper and adds its result. The `+ 1` beside `m` covers that
fixed work.

The loop also states its body count apart from that cost. Its body is entered exactly `n`
times per entry, and zero times over a nil or empty `rounds`, whether the helper completes
one pass or two. The range counts its own operand and nothing in the body rewrites either
length, so the count depends on neither `m` nor the helper's pass count.

The declaration must be a non-generic free function with two distinct named parameters and
one unnamed `int` result. The header must be a bare range over one parameter, and the body
must be exactly one addition of one direct call to a proved scan helper, one pass or two,
over the other, written either as `total += sum(values)` or as that same sum written out in
either operand order. The accumulator may be written `total := 0` or `var total int` ahead of
the loop, and the declaration returns it unchanged.

The roles follow that use, and the declaration order decides nothing. The range operand is
the outer size and the helper argument is the inner one, so this spelling reports the same
**Θ(1 + n·(m + 1))** with `n = len(rounds)` and `m = len(values)`.

```go
func Reversed(values []int, rounds []bool) int {
    total := 0
    for range rounds {
        total += sum(values)
    }
    return total
}
```

Whichever parameter the range counts may hold numeric or boolean elements, written plainly, by
a named type or through an alias, since a bare range fixes the iteration count at entry without
reading elements. `rounds []byte` and `type Rounds []bool` both qualify, while `[]string` and
`[]*int` stay outside it. Whichever parameter the call is handed must be written and resolved as
`[]int`, so `values IDs` over `type IDs []int` stays outside the rule in either position even
though Go permits the call. Neither parameter may be variadic. The checker resolves
`rounds ...bool` to `[]bool`, but the signature spells an ellipsis, which this rule does not
read as a slice type.

Each iteration hands `values` to the helper as a copy of one slice descriptor, so the length
it traverses holds across iterations even where the two parameters share backing storage or
the helper stores into its elements. Nothing in the record claims the elements are left as
they were.

Scanning the range's own slice, keeping a range key, an addend beyond that one call, another
statement in the body, rewriting either descriptor before the loop, a conditional or
forwarding helper, a call through a package variable that holds the helper, a method and a
named result each leave the declaration unknown. The helper may sit in a sibling file of the
same package. When the parameters are themselves named `n` or `m`, the pair takes the first
two symbols in `n, m, p, q` that differ from both parameter names, and every record states a
size with the symbol the pair assigned it.

#### Two calls added in one return

The two calls may be added directly, with no loop at all. Add this function beside `sum` and
`pair` above.

```go
func Combined(a, b []int) int { return sum(b) + pair(a) }
```

For `n = len(b)` and `m = len(a)`, the two operands are two complete calls, `sum` making one
traversal of `b` and `pair` making two of `a`, so `Combined` makes three traversals in all
and takes **Θ(1 + n + m)**, with the two sizes named in the order the return spells them. The
return and the addition report that same bound over the invocation, while each call keeps its
own **Θ(1 + n)** or **Θ(1 + m)** over the parameter it forwards. Each argument copies one
slice descriptor and fixes the length that call traverses, so both lengths hold even where
the two parameters share backing storage. Both calls finish before the one fixed-width
addition, and each pays its own setup over a nil or empty slice, so the bound holds at zero.

Both operands over one parameter state that one size instead:
`func One(xs []int) int { return sum(xs) + pair(xs) }` takes **Θ(1 + n)** with
`n = len(xs)`, because three complete traversals of one length still add up to a linear
total.

The declaration must be a non-generic free function with one or two distinct named `[]int`
parameters and one unnamed `int` result, and its whole body must be one return of one
addition whose two operands are direct calls, each handing one of those parameters over
unchanged to a proved scan helper. Each operand picks its own helper, so `sum` and `pair`
may fill either slot and either helper may fill both. Nothing else may join the two calls in
this rule's own shape, and the wider bodies it refuses belong to
[the scan inside ordinary work](#the-scan-inside-ordinary-work), which composes the parts of
the body it can prove and states the same two sizes for them. Two parameters state two
independent lengths, so this rule scans both, and `sum(a) + pair(a)` over
`func Combined(a, b []int)` is not this rule's sum at all: the declaration still takes
**Θ(1 + n)**, because both operands traverse one length and `b` is never scanned, so it
states no length of its own.

Each helper is matched by the checker's own object and never by name, and each of its
traversals has to be established. This rule refuses a conditional pass, a helper that only
forwards, a call through a package variable that holds the helper, a derived argument, a
subtraction, a third operand, a method, a named result and a third parameter, and a refusal
here names only this rule. The shared composition states the sum for most of those anyway:
`sum(b) - pair(a)`, `sum(b) + pair(a) + 1`, a named result, a third parameter nothing scans
and a forwarding helper the wrapper rule admits each take **Θ(1 + n + m)** in the same order
the return spells them. What no two-size bound carries stays unknown: a third scan of a
third parameter, an operand the rules cannot cost, a derived argument, a foreign slice, a
variadic, generic, method or aliased parameter, a call through a package variable and a
conditional pass. Nothing in the record claims the elements are left as they were, since a
proved helper may store into them, and nothing claims the numeric value of the result. The
helpers may sit in sibling files of the same package, and a selection that holds only one of
the two leaves the declaration unknown. When the parameters are themselves named `n` or `m`,
the same symbol pair applies in the order the return spells them.

Each of the three shapes above states one bound over the whole invocation and keeps the cost of
one call apart from it.

| Shape | Sizes | Whole invocation | Per call |
| --- | --- | --- | --- |
| [Fixed positive count](#a-fixed-number-of-scans) | `n = len(values)` | Θ(1 + n) | Θ(1 + n) |
| [Count from a slice](#scans-accumulated-over-a-slice) | `n = len(rounds)` and `m = len(values)` | Θ(1 + n·(m + 1)) | Θ(1 + m) |
| [Two calls added](#two-calls-added-in-one-return) | `n = len(b)` and `m = len(a)` | Θ(1 + n + m) | Θ(1 + n) and Θ(1 + m) |

In each row `n` is the length of the first slice the declaration reads and `m` the length of
the second. One call to a two-pass helper performs two traversals, and no record multiplies the
calls by the passes.

#### A byte scan forwarded behind a constant seed

The same one hop carries a seed. Save this as `hash.go` and run `gobigo explain --package hash.go`.

```go
package demo

func HashLine(line []byte) uint64 { return foldHash(fnvOffset, line) }

const (
    fnvOffset = 14695981039346656037
    fnvPrime  = 1099511628211
)

func foldHash(h uint64, line []byte) uint64 {
    for _, c := range line {
        h = (h ^ uint64(c)) * fnvPrime
    }
    return h
}
```

Passing `line` copies a slice descriptor and `foldHash` visits every element, so `HashLine`
takes **Θ(1 + n)** with `n = len(line)`. The seed is one fixed-width value handed over by
value, so it adds the constant work the scan already pays, and the return and the call report
that same bound. Nothing in the record claims the value the seed holds, the elements the scan
traverses or the numeric result.

The helper must be a free function of one plainly spelled `uint64` seed and one plainly spelled
`[]byte` slice with one unnamed `uint64` result, and the rules must already have proved one
complete established traversal of that second parameter. The caller must be a free function of
one named `[]byte` parameter with one unnamed `uint64` result whose whole body is that one
return, and it hands the parameter over unchanged. The seed must be one integer literal, or one
package constant of a single name and a single value whose own declaration writes that integer
literal directly, behind no type or behind a plainly spelled predeclared `uint64`. The untyped
`fnvOffset` above qualifies, and so does `const fnvSeed uint64 = 14695981039346656037`.

A variable, a call, a computed expression, a float constant and a value too large for `uint64`
each leave the caller unknown. So does a named seed whose own declaration writes no integer
literal of its own, however sound every name it reads happens to be. Such a constant may hold
exactly the value a literal-written one holds, so the gate reads the declaration's provenance and
then still demands the checker's own exact `uint64` value. A conditional or unproved helper, a
helper that ranges over another slice, a helper that only forwards or recurses, a changed or
derived slice, a second scanned argument, a method, a generic, an alias, a named result and a
second hop leave it unknown too. The helper's own parameter never becomes the caller's size: a
caller whose parameter is itself named `n` is stated in `m`. The helper may sit in a sibling file
of the same package, and a selection that leaves it out leaves the caller unknown.

This example needs a settled package. Its helper converts each element to the predeclared
`uint64` inside the loop, so read as one file alone that conversion is conditional, the
helper's traversal and its declaration are unknown, and the caller keeps its unknown. That
limitation is this helper's and not the shape's: a byte scan the rules prove on their own terms
qualifies in file mode too, as the `[]int` scans above do.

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

### A modeled atomic load

Save this example as `counter.go`.

```go
package demo

import "sync/atomic"

type Counter struct{ x, y atomic.Uint64 }

func (c *Counter) Count() uint64 { return c.y.Load() }
```

The file must import `sync/atomic` once, in the default or an explicit alias form. The method must
have a pointer receiver on a local, non-generic struct declared in this file, take no parameters and
return one unnamed predeclared type matching the field's atomic type. The whole body must be the
single return of `Load`, with no arguments, on one direct, named, non-embedded field the source
declares as `atomic.Bool`, `atomic.Int32`, `atomic.Int64`, `atomic.Uint32`, `atomic.Uint64` or
`atomic.Uintptr`. A promoted field, a value receiver, an ambiguous import or any other shape earns
no bound.

The call, return and declaration are conditional `Θ(1)`. The model assumes a valid receiver, the
standard imported signature and fixed work per load. It makes no guarantee about latency or
synchronization.

### A modeled atomic pointer load

Save this example as `holder.go`.

```go
package demo

import "sync/atomic"

type Item struct{ Name string }

type Holder struct{ first, second atomic.Pointer[Item] }

func (h *Holder) Get() *Item { return h.second.Load() }
```

The pointer load rule mirrors the load rule above: one pointer receiver on a local, non-generic struct, no
parameters, one unnamed pointer result, and a body of the single return of `Load`, with no arguments, on
one direct, named, non-embedded field declared as `atomic.Pointer[T]`. The type the index names must be one
and the same as the type the result points to, spelled the same way on both sides: either one local,
non-generic struct or one exported member of an imported package, the latter matched through the checker's
own recorded import binding and the exported member name, since the unloaded import leaves the member with
no resolvable type. Import aliases are allowed. A local type alias on either side, a promoted field,
a value receiver or another object's field falls outside this rule.

The declaration, return and call are conditional `Θ(1)`, assuming a valid receiver, the standard
imported signature and fixed work per pointer load. For an imported pointee, the model also assumes
that the member is a valid type and the load type-checks. The bound makes no guarantee about
latency, synchronization or the size of the pointee.

The pointer load rule also reads one nil-guarded receiver shape, which exits on a nil receiver and
loads on the fall-through path. Save this example as `guarded.go`.

```go
package demo

import "sync/atomic"

type Item struct{ Name string }

type Holder struct{ first, second atomic.Pointer[Item] }

func (h *Holder) Get() *Item {
    if h == nil {
        return nil
    }
    return h.second.Load()
}
```

The guard must test the receiver itself against the predeclared nil, with nil on either side, and
must pass the general nil comparison rule. Its body must be the one `return nil`. An initializer, an
else arm, the opposite comparison direction, a bare return, another pointer or a declaration named
`nil` that shadows the predeclared identifier earns no bound, and neither does the shape behind a
scalar result, which cannot return the predeclared nil. The declaration is conditional `Θ(1)` under
the load assumption plus the one assumption the nil test carries, that the predeclared nil is not
shadowed by a declaration in another file of the same package. The final return and call carry the
load assumption alone. The comparison runs once and at most one load runs, so even the path that
loads nothing takes constant time.

### A modeled atomic increment

Save this example as `counter.go`.

```go
package demo

import "sync/atomic"

type Counter struct{ x, y atomic.Uint64 }

func (c *Counter) Bump() { c.y.Add(1) }
```

The increment rule mirrors the load rule above: one pointer receiver on a local, non-generic struct,
no parameters and no results, and a body of the single statement `c.y.Add(1)` on one direct, named,
non-embedded field declared as one of the five numeric atomic types. `atomic.Bool` has no `Add`
method. A promoted field, a value receiver, an ambiguous import, another delta, a computed argument
or any other shape earns no bound. The declaration, statement and call are conditional `Θ(1)`,
assuming a valid receiver, the standard imported signature and fixed work per add, and making no
guarantee about latency or synchronization.

### A modeled atomic pointer store

Save this example as `holder.go`.

```go
package demo

import "sync/atomic"

type Item struct{ Name string }

type Holder struct{ first, second atomic.Pointer[Item] }

func (h *Holder) Set(v *Item) { h.second.Store(v) }
```

The store rule mirrors the increment rule above: one pointer receiver on a local, non-generic struct, one
named pointer parameter, no results, and a body of the single statement `h.second.Store(v)`, where the one
argument is that parameter and the field is one direct, named, non-embedded field declared as
`atomic.Pointer[T]`. The type the index names and the type the parameter points to must be one and the
same local, non-generic struct this package declares, and the field itself must be one this file
declares. A promoted field, a value receiver, an alias on either side, another object's field, a
grouped parameter list or any other shape earns no bound. The declaration, statement and call are
conditional `Θ(1)`, assuming a valid receiver, the standard imported signature and fixed work per
pointer store, and making no guarantee about latency, synchronization or the size of the stored type.

The element may also be one exported member of an imported package, spelled the same way on both
sides. Save this example as `buffer.go`.

```go
package demo

import (
    "bytes"
    "sync/atomic"
)

type Holder struct{ first, second atomic.Pointer[bytes.Buffer] }

func (h *Holder) Set(v *bytes.Buffer) { h.second.Store(v) }
```

Both sides must be simple selectors over the same exported member, and the qualifier both sides spell
must resolve to one recorded package binding. That binding is the checker's own import binding,
compared by identity and never by a resolved type, because the unloaded import leaves the member with
no type on either side. The import of the element's package must be the file's one unambiguous binding
of that path, so a second alias of the package refuses even when both sides agree. The model assumes
the imported member is a valid type and the store is well typed, on top of the assumptions above, and
still makes no guarantee about latency, synchronization or the size of the stored type. A mixed
spelling, a generic index, an unexported member or any other shape earns no bound.

The store rule also reads the two nil-guarded receiver shapes, which guard the same one store with a
test of the receiver itself against the predeclared nil. Save this example as `guarded.go`.

```go
package demo

import "sync/atomic"

type Item struct{ Name string }

type Holder struct{ first, second atomic.Pointer[Item] }

func (h *Holder) Set(v *Item) {
    if h != nil {
        h.second.Store(v)
    }
}
```

Either `if h != nil { h.second.Store(v) }` or `if h == nil { return }; h.second.Store(v)` qualifies,
with nil on either side of the test, and the test passes the general nil comparison rule. The tested
operand must be the receiver itself: a parameter, a foreign variable or a declaration named `nil`
that shadows the predeclared identifier earns no bound. A guard with an initializer, an else arm, a
wrong comparison direction, extra work or any other statement earns no bound. The declaration is
conditional `Θ(1)` under the store assumption plus the one assumption the nil test carries, that the
predeclared nil is not shadowed by a declaration in another file of the same package; the statement
and the call carry the store assumption alone. The comparison runs once and the store runs at most
once, so even the path that stores nothing takes constant time. The imported element form reads the
same way.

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

A value receiver can also be a local, non-generic named type whose underlying type is
a function. The checker must have resolved the declared receiver type to exactly the
receiver the signature reports, and the function's signature must be one the callback
rule covers: not variadic, without type parameters, with every parameter and result a
resolved fixed-width scalar or descriptor, and with no non-blank name repeated
across the parameters and results. The declaration must also be free of any dependency the type
checker rejected — a receiver type declared twice over or built on a rejected name
proves nothing, even when the checker recovered a usable signature.

```go
type Handler func(string) error

func (h Handler) Kind() string { return "request accepted" }
```

`Kind` is conditional `Θ(1)` under the assumption that copying an already-created
function value costs constant time whatever the value captures. The single return
neither invokes the receiver nor traverses anything the value holds, so a nil
receiver reaches the same return. The bound covers the copy of the receiver the call
passes and the return of one string descriptor; it says nothing about creating the
function value or about dispatching the call, and it claims nothing about the
value's representation. This shape is admitted by the constant-string rule alone.
Other receiver rules keep their existing eligibility. A variadic, generic or
unresolved signature stays outside the rule.

GoBigO checks even unused fields. A nested struct, array, function or unresolved
field type falls outside this rule. A type error in the struct declaration also
prevents the proof, even if the checker recovered some fields. The rule excludes
generic receivers and value receivers whose underlying type is a slice, map or string.

Concatenating text at runtime falls outside the constant-string rule. It also excludes
calls and conversions, even when the checker can fold them in isolation. For example,
`min("a", "b")` could call a function named `min` in another file. The whole-declaration
proof above applies to the declaration alone; a literal return also carries the local
bound described below.

#### Local cost of a literal return

A `return` of one string literal reports **Θ(1)** per execution on the statement
itself, whether the literal is double-quoted or backtick-raw, even when no rule bounds
the enclosing declaration — a guard arm beside a variable return, one switch clause
beside a call the rules do not bound, or the body of a closure:

```go
func Label(n int) string {
    switch n {
    case 1:
        return "low"
    }
    return slow(n)
}

func slow(n int) string { return "" }
```

When `n` is 1 the clause returns the literal; for every other value the switch matches
no clause and `return slow(n)` runs. `Label` stays unknown, but `return "low"` is
established: returning a source-fixed literal copies one fixed-size string descriptor,
with no scan and no call. The bound is the statement's own per-execution cost. It
claims nothing about how often the statement is reached, the cost of the enclosing
declaration, or allocation, and the literal's text never enters the record.

The rule requires one plain literal — not parenthesized, concatenated, converted or
called — handed to the single unnamed result of the innermost enclosing function or
closure, spelled `string` and resolved by the checker to the predeclared type. A named
result, a defined or aliased string type, a shadowed `string`, and a type error the
checker reports inside the statement keep the statement unknown. Multiple results and a
variable return are also outside this rule, but
[the direct return rule](#direct-returns-of-existing-values) and
[returning a fixed list of values](#returning-a-fixed-list-of-values) already prove
those shapes when the whole body is that one return, so the exclusion is a limit of
this proof, not a claim that the statement stays unknown.

#### Local cost of a bare nil error return

A `return nil` handed to the single unnamed predeclared `error` result reports
**Θ(1)** per execution on the statement itself, conditional on the predeclared nil
not being shadowed by another file of the same package, even when no rule bounds the
enclosing declaration:

```go
func Read(path string) error {
    if path == "" {
        return nil
    }
    return load(path)
}

func load(path string) error { return nil }
```

The rules do not combine the branch with the call, so `Read` stays unknown, but the
`return nil` in its guard arm reports Θ(1) on its own: storing nil in an interface
writes one nil interface value, a fixed number of fixed-size words. The bound is that
one return's own per-execution cost, not the guard arm's and not the declaration's. It
claims nothing about how often the statement is reached, the cost of the enclosing
declaration, the storage the result may name later, any deferred work, or allocation.

Isolated analysis and an arbitrary package subset cannot confirm that nil, so the
bound keeps the assumption there. Under [`--package`](../cli.md#package-analysis) the
loader checks the active non-test files of the directory together, and the analysis
settles a bound only when the checked selection is exactly the ordered set the loader
returned. When that set resolves `nil` to the predeclared identifier, the active-set
evidence replaces this bound's only assumption and the statement becomes an
established `Θ(1)` that a constant-time budget recognizes.

A type error in a checked file, an active `import "C"`, a dot import, an import
aliased `nil`, or a declaration binding the name `nil` refuses that settlement for
the whole directory, so this bound keeps its assumption. When `nil` is actually
shadowed inside the checked set, the checker resolves the returned identifier to the
shadowing declaration and the statement earns no bound at all rather than a
conditional one. The claim covers the active non-test files the loader selected from
the directory; it says nothing about compiler-generated files.

The rule requires the nil written as one direct identifier — not parenthesized and
not converted — handed to the single unnamed result of the innermost enclosing
function, method or closure, spelled `error` and resolved by the checker to the
predeclared `error` interface. A named result, several results, a defined error type,
a shadowed `error`, a shadowed `nil`, an unresolved result type, and a type error the
checker reports inside the statement keep the statement unknown. A type error the
checker places on a different statement leaves this statement's own bound intact,
although a type error anywhere in the checked set still refuses the settlement above.
A result spelled through an alias of `error` keeps the identity of that type but
carries the alias's own type name object, and a defined error type is a different
type; neither is the predeclared `error` object, so this fallback earns no bound.

These are limits of this fallback, not claims that the shape stays unknown. The
whole-body [direct return rule](#direct-returns-of-existing-values) already proves a
declaration whose only statement is `return nil`, and it accepts a parenthesized nil
and a defined or aliased error result, so those shapes earn a bound there. This
statement bound changes nothing in that rule.

#### Local cost of a variable return

A `return` of one plain identifier naming an existing variable reports **Θ(1)** per
execution on the statement itself when the innermost enclosing function, method or
closure declares one unnamed result of that variable's own type, even when no rule
bounds the enclosing declaration:

```go
package demo

func Copy(xs []int) []int {
    ys := xs
    return ys
}
```

No rule bounds `Copy` as a whole. `gobigo explain` on this file reports `func Copy`
unknown and the `ys := xs` statement unknown, while `return ys` reports **Θ(1)** of
its own: the return reads the variable and copies its one fixed-size descriptor,
pointer or interface value, and performs nothing else. That is this statement's own
per-execution cost. The copy reads the variable itself; it scans none of the contents
a descriptor refers to, re-evaluates no initializer, and claims nothing about the
dynamic value inside an interface, how often the statement is reached, the cost of the
enclosing declaration, any deferred work, storage or allocation.

The bound rests only on the identity and descriptor shape the checker resolved, so it
carries no assumption and stays established whether the type is local, the predeclared
`string` or the predeclared `error` interface.

The rule requires the variable written as one plain identifier and the checker's own
object deciding what it names, handed to the one unnamed result the checker resolved
to a type identical to that variable's own type and of supported descriptor shape. A
named result, several results, a field, a method, a constant, a type parameter, a
conversion, a boxing into another interface, a widening, a channel direction change,
an unresolved import, a component the descriptor walk rejects, a type name a checker
diagnostic reached, and a type error the checker reports inside the statement keep the
statement unknown. A genuine transparent alias of an identical sound type keeps that
type's identity and qualifies, and the predeclared `nil` stays with the
[bare nil error return](#local-cost-of-a-bare-nil-error-return) rule above. A type
error the checker places on a different statement leaves this statement's own bound
intact.

These are limits of this fallback, not claims that the shape stays unknown. The
whole-body [direct return rule](#direct-returns-of-existing-values) already proves a
declaration whose only statement is `return v`, and it accepts a parenthesized
identifier, a chain of resolved fields and a legal channel narrowing, so those shapes
earn a bound there. This statement bound changes nothing in that rule.

#### Local cost of an empty struct return

A `return` of one empty struct literal and the predeclared `false` reports
**Θ(1)** per execution on the statement itself when the innermost enclosing
function, method or closure declares two unnamed results, the first of that
literal's own type and the second the predeclared `bool`, even when no rule bounds
the enclosing declaration:

```go
package demo

type Facts struct {
    Name   string
    Items  []string
    Detail *Facts
}

func collect(parameter string) Facts { return Facts{} }

func Refine(parameter string) (Facts, bool) {
    if parameter == "" {
        return Facts{}, false
    }
    return collect(parameter), true
}
```

No rule bounds `Refine` as a whole. `gobigo explain` on this file reports
`func Refine` and the branch that holds the return unknown, while `return Facts{},
false` reports **Θ(1)** of its own, conditional on the two predeclared names the
source spells: writing the zero value of one fixed struct type and copying one
boolean is a fixed number of fixed-size words for as long as the program is the
program this analysis reads. The literal holds no element, so no element is charged
and no field is evaluated: a reference a field holds is zeroed and never followed.
That is this statement's own per-execution cost. The bound claims nothing about how
often the statement is reached, the cost of the enclosing declaration, any deferred
work, storage, allocation or the caller.

The rule requires the empty literal and `false` each written directly, with the
checker's own object deciding the type on both sides: the literal's type and the
first result must be one and the same plain package-level, non-generic defined
struct, and the second result must be the predeclared `bool` spelled as a plain
identifier. It reads the zero value's layout as well. Every field the zero value
writes is a resolved fixed-width scalar, string or descriptor; a nested by-value
struct is read into its own fields; and a pointer, slice, map, channel or interface
field stops at its fixed-size descriptor or pointer. Zeroing writes that descriptor
or pointer and never follows the value the field references, and the analyzer never
follows that value either, but it reads a descriptor's component types and refuses
a component the checker could not resolve.

A populated literal, a called element, a named result, a first result written as an
alias or another defined type instead of that same struct, a second result that is
an alias or a defined bool rather than the plain predeclared `bool`, a `false` a
declaration rebound, a type declared inside a function — one declared inside a
generic function included — a struct spec the checker reported a problem inside, a
declaration the checker derives from such a name, a field the checker could not
resolve — an invalid component an unloaded import leaves behind — a field of a
shape the rules never size, a nested field naming a broken type or a generic
instantiation and a type error the checker reports inside the statement keep the
statement unknown. A type error the checker places on a different statement leaves
this statement's own bound intact.

These are limits of this fallback, not claims that the shape stays unknown. The
whole-body [fixed list rule](#returning-a-fixed-list-of-values) already proves a
declaration whose only statement is `return T{}, false` when T is one of the flat
struct shapes that rule supports — every declared field a fixed-width scalar, string
or descriptor — and it charges a zero-initialized struct over those fields, so that
shape earns a bound there. A struct carrying a nested by-value field is outside
those supported shapes, so the fixed list rule leaves it unknown and this statement
bound is what it earns. This statement bound changes nothing in that rule.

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
return.

### Forwarding to a conversion method

A second method can hand its own receiver to that conversion and nothing else.

```go
package demo

type tomlBaseType string

func (btype tomlBaseType) typeString() string { return string(btype) }
func (btype tomlBaseType) String() string     { return btype.typeString() }
```

GoBigO reports **conditional Θ(1)** for the whole declaration of `String`, for its
sole return and for the call, over the same single assumption that no unchecked
file shadows the predeclared type `string`. `typeString` keeps the bound it already
carried, and so does every unrelated method.

The whole body is one direct `return r.other()`. Both methods declare a named
nonblank receiver, no parameters and one unnamed predeclared `string` result, and
each declaration itself spells that receiver as one local non-generic defined
string value type, so an alias over it qualifies on neither side. The two
receivers need not share a name, and `other` is a distinct method that itself
satisfies the direct `string(receiver)` conversion rule. The callee is resolved
through the checker's own method selection and by function object identity, and the
argument reads that method's own receiver object, so the proof never depends on how
the two methods are spelled or ordered in the file.

The bound rests on one verified conversion. Each invocation copies one fixed-size
string descriptor into the call and one back out, so it holds for every receiver
length, the empty one included, and it makes no claim about any byte the receiver
holds. Termination holds because the callee's body holds no loop and no call but
the one conversion the checker verified, so the chain is one hop by construction.
The rule states no storage measure and certifies no budget.

Outside the rule: an implicit pointer receiver, promotion through an embedded
field, an interface, an alias on either side, an ambiguous name and dynamic
dispatch, a method expression or a function value, an argument, an ellipsis, a
second statement, a second or a named result, a callee on another type, a wrapper
of a wrapper, a cycle, a blank method name, a method the source declares twice, a
type name the checker rejected and a malformed declaration. A caller whose helper
the source changed away from the direct conversion keeps its own unknown bound. The
callee's own bound never changes here.

### Forwarding to a proved method

A declaration whose entire body is one return of one direct call to a method the
ordinary rules already proved for its whole declaration mirrors that bound.

```go
package demo

type FlagSet struct {
    parsed bool
    args   []string
}

func (f *FlagSet) Parsed() bool { return f.parsed }

func (f *FlagSet) Arg(i int) string {
    if i < 0 || i >= len(f.args) {
        return ""
    }
    return f.args[i]
}

var CommandLine = &FlagSet{}

func Parsed() bool     { return CommandLine.Parsed() }
func Arg(i int) string { return CommandLine.Arg(i) }
```

Save this as `forward.go` and run `gobigo explain forward.go`. `Parsed` reports
**established Θ(1)**: its callee is one direct read of the receiver's own field.
`Arg` reports **conditional Θ(1)** carrying exactly the one assumption its callee
carries — that no unchecked source shadows the built-in slice length. A clean
directory settles that assumption, and `Parsed` carries none to settle; the pflag
selection this rule was built against does not settle it, because the type gaps in
its `errors.go` refuse directory settlement. The callee over a value struct —
`func (s S) N() int` returning `s.n` under `func Read(s S) int { return s.N() }` —
is established on its own terms and borrows no assumption from `Arg`.

The rule covers a same-package, non-generic method call that is the sole returned
expression of the caller. The callee's whole-declaration bound must already be
proved by the ordinary rules and must be one of two shapes: a bounded guard using
only built-in calls, or one direct field getter. Its parameters must be scalars,
its constant arguments must have an established constant cost, and it must return
one unnamed scalar or string.

The caller's receiver must be a variable of a type identical to the callee's, and
its parameters must be fixed-cost values it holds. Arguments are resolved scalars.
The result is one fixed-width scalar or one string.

Cost follows the signature. A pointer parameter passes one pointer and copies
nothing behind it. A by-value fixed-cost struct parameter copies each of its
fields, each field a scalar or a fixed-size descriptor. The caller's own
parameters, its receiver and any package variable it reads are charged the same
way; a package variable's initialization happens during package initialization,
outside the invocation.

The hop is one step and terminates: the callee follows no call of its own, so no
chain, cycle, dynamic dispatch, ambiguous selection or broken dependency is in
play. One walk over the callee body and the caller's arguments refuses a call that
is not a built-in, a field the checker reached a diagnostic through, a field whose
type spells a rejected name, and any promoted field path — a promoted selection
reaches its field through embedded types of its own, and checking the final field
alone can hide an invalid intermediate one. Only that one forward is refused.

In a package selection the shared index settles over every checked file, so the
bound depends on no declaration or file order. A selection without the file that
declares the callee proves nothing, and single-file mode states the file scope
instead.

Outside the rule: a second statement, a named result, an ellipsis, a self-call, an
interface or promoted selection, a generic or variadic declaration, a receiver
that is not one variable the caller holds, a receiver of another type, an argument
without an established constant cost, a result the hop would have to convert or
reshape, a callee whose bound grows or whose guard follows a call, a method the
source declares twice over on either side, a broken field or type dependency, a
caller parameter outside the fixed-cost subset, and a declaration the checker
reported a problem in.

### Formatting bytes as hex

Save this example as `hex.go` and run `gobigo explain hex.go`.

```go
package demo

import "fmt"

func Hex(h [32]byte) string { return fmt.Sprintf("%x", h) }
func Encode(b []byte) string { return fmt.Sprintf("%X", b) }
func Tag(s string) string { return fmt.Sprintf("%x", s) }
```

GoBigO reports **conditional Θ(1)** for the function, the return and the call
of the array form. The length is any nonnegative integer literal fixed in the
source, including `0`, and the format must decode to exactly `%x` or `%X`. The
literal length fixes the number of bytes the call reads, each byte contributes
exactly two hex digits, and the per-byte work and the setup are bounded, so the
total work is constant. Passing the parameter copies a fixed-size array and
returning the result copies a fixed-size string descriptor, and the call pays
its setup even for a zero-length array.

The same rule covers one plain `[]byte` or one predeclared `string` parameter,
whose length no source literal fixes. `Encode` and `Tag` each report
**conditional Θ(1 + n)** for the function, the return and the call, where `n`
is `len(b)` or `len(s)` in bytes. Each input byte produces two hex digits,
so writing the output takes at least linear work. For example, a three-byte
rune contributes six digits. The model charges
bounded work per input byte and per output digit, and a nil slice or an empty
string still pays the call's setup, so the constant term covers the empty case.

Both bounds assume the standard `fmt.Sprintf` behavior for this exact format,
even though `fmt` is not loaded, and that the call completes successfully and
materializes a result that fits the string representation. All three forms
assume no unchecked file shadows `string`. The array and slice forms also
assume no unchecked file shadows `byte`. These bounds make no allocation
or space guarantee.

The formatting rule covers a non-generic free function whose one statement returns one
direct `fmt.Sprintf` call with the exact format and the parameter itself.
The checker must resolve the names in `[K]byte`, `[]byte` or `string` to
their predeclared meanings. Methods, user-defined types and aliases, lengths
written as named constants, conversions, other values, other verbs and any
extra work stay outside this rule.

For a plain `[]byte` parameter, the same **conditional Θ(1 + n)** bound
applies to `func Hex(b []byte) string { return hex.EncodeToString(b) }`,
its return and the call. The qualifier must refer to `encoding/hex`.
The analyzer assumes the standard behavior of this unloaded package,
successful materialization of a representable result, and no shadowing of
`byte` or `string` in unchecked files. Each input byte produces two hex
digits at bounded cost per digit. Even a nil slice pays the fixed setup.

The decoding wrapper states two unnamed results, a plain `[]byte` and the
predeclared `error`, over one named non-variadic predeclared `string`
parameter:

```go
func Decode(s string) ([]byte, error) { return hex.DecodeString(s) }
```

GoBigO reports **conditional Θ(1 + n)** for the function, the return and the
call, where `n = len(s)` in bytes. The declaration passes its whole parameter
string to `DecodeString`; it does not claim to decode every byte. The standard
`DecodeString` prepares a destination of `floor(n/2)` bytes before it validates
any of the input, and the model charges that preparation over the full
destination length even when the call stops early with a partial result and an
error. The Θ term rests on the stated assumption that a representable
destination is prepared successfully before any validation and that the model
charges a constant positive amount of work per destination byte over those
`floor(n/2)` bytes even when invalid or odd input stops the call early; the
assumption is not a runtime guarantee and requires no success from the
decoding itself. The call consumes at most `n` bytes at bounded work per pair,
so the bound claims no scan of every input byte and no value for the result.
The analyzer assumes the standard behavior of this unloaded package and no
shadowing of `byte`, `string` or `error` in unchecked files. An empty or
one-byte string still pays the fixed setup, and the bound makes no allocation,
latency or space guarantee.

### Formatting one primitive with fmt.Sprintf

Save this example as `label.go` and run `gobigo explain label.go`.

```go
package demo

import "fmt"

type float32SliceValue struct{ values []float32 }

func escaped(value byte) string                        { return fmt.Sprintf(`\x%02x`, value) }
func label(v int32) string                             { return fmt.Sprintf("%d", v) }
func (s *float32SliceValue) toString(val float32) string { return fmt.Sprintf("%f", val) }
```

GoBigO reports **conditional Θ(1)** for the declaration, the return and the
call of each wrapper. Two declaration shapes qualify. A free function states one
named nonblank parameter of the exact predeclared type `int32`, `int64`, `uint`,
`float32`, `float64` or `byte`. A method states the same parameter beside one
named pointer receiver to a locally defined non-generic struct; the body never
reads the receiver, so the caller still hands over one fixed-size pointer that
the body neither reads nor dereferences. Both state one unnamed predeclared
`string` result and a body of exactly one return of one direct `fmt.Sprintf`
call with exactly two arguments and no ellipsis, passing the parameter itself,
a value and never a literal, by the checker's own object.

The format literal must decode to exactly `%d` for `int32`, `int64` or `uint`,
exactly `%f` for `float32` or `float64`, or exactly `\x%02x` for `byte`; a raw
or an interpreted spelling of the literal reads the same. The qualifier must
refer to `fmt` through one unambiguous import of the file, so an import alias is
accepted and a qualifier bound to another name or path is not.

The bound is constant because the source names the width of the value. The exact
format writes a bounded number of characters for one value of that type. An
integer writes its decimal digits and at most one sign, and `uint` writes the
unsigned digits of the fixed-width word its own target has with no sign. A finite
float writes the default precision of six fractional digits beside an integer part
bounded by the float's range, while NaN and each signed infinity write a few fixed
letters. The escape writes two prefix bytes, the backslash and the letter `x`,
beside the two zero-padded hex digits its verb writes, four bytes in total.

The model charges bounded work per character of that text, the boxing of the one
argument into the variadic interface and one fixed setup. The return copies only a
fixed-size descriptor.

The analyzer assumes the standard behavior of this unloaded `fmt` import, that
the call completes successfully and materializes its result, and that no
unchecked file shadows the predeclared `string` or the predeclared type the
parameter spells. These bounds make no allocation, space or safety guarantee and
certify no budget.

Other verbs, extra text and any flag, width or precision the admitted literal does
not carry, the predeclared `int`, the narrow integer kinds, the `uint8` spelling
of `byte`, `rune`, aliases, defined types including ones with a custom formatter,
a conversion of the argument, a method that reads its receiver, a method name the
receiver type declares twice over, a value, alias or non-struct receiver, named or
multiple results, generic or variadic declarations, blank names, an ellipsis, a
foreign operand, an ambiguous or shadowed qualifier and any extra work stay
outside this rule.

### Formatting one scalar value

Save this example as `scalar.go` and run `gobigo explain scalar.go`.

```go
package demo

import "strconv"

type int8Value int8
type boolValue bool

func itoa(i int) string             { return strconv.Itoa(i) }
func formatInt(i int64) string      { return strconv.FormatInt(i, 10) }
func (i *int8Value) String() string { return strconv.FormatInt(int64(*i), 10) }
func (b *boolValue) String() string { return strconv.FormatBool(bool(*b)) }
```

GoBigO reports **conditional Θ(1)** for the declaration, the return and the call
of each wrapper over the four scalar members `strconv.Itoa`, `strconv.FormatInt`,
`strconv.FormatUint` and `strconv.FormatBool`. Two declaration shapes qualify. A
free function states one named parameter of the member's own exact predeclared type
and hands that parameter to the call. A method states no parameters and one pointer
receiver to a locally defined fixed-width integer or bool, and passes the
dereferenced receiver behind one explicit conversion to that type; a defined type
is not assignable to a distinct predeclared numeric or `bool` target here, so that
conversion is what makes the call well formed, and an alias of the type does not
stand in for its spelling.

Both state one unnamed predeclared `string` result and a body of exactly one return
of the one direct call, with no ellipsis. `FormatInt` and `FormatUint` must also be
handed the plain decimal literal `10`. The qualifier must refer to `strconv`
through one unambiguous import of the file, so an import alias is accepted and
another package that happens to be spelled `strconv` is not.

The bound is constant because the source names the width of the value: an `int64`
holds at most 20 characters even at its most negative value, a `uint64` holds at
most 20, the predeclared `int` holds at most its own fixed width's characters and a
sign, and a `bool` holds one of two fixed literals. The model charges bounded work
per character of that text and one fixed setup, and claims no loop in the caller.

The analyzer assumes the standard signature and fixed cost of this unloaded
package, that the call completes and materializes its result, that a method's
receiver is not nil, and that no unchecked file shadows the predeclared `string` or
the value type the parameter or the conversion spells. These bounds make no
allocation, space or safety guarantee.

A value receiver, a receiver over an alias or over a type the checker reported a
problem in, a float, a complex or a non-scalar type, a generic declaration, a named
or multiple result, a base written as a named constant or in another radix, a base
handed in as a parameter, a foreign or shadowed operand, a qualifier bound to
another path, a redundant conversion of a parameter and any extra work stay outside
this rule.

### Converting a byte slice to a string

Save this example as `text.go` and run `gobigo explain text.go`.

```go
package demo

func Text(b []byte) string { return string(b) }
```

Go preserves every byte, including invalid UTF-8. For example,
`Text([]byte{0xff})` returns a one-byte string. No rune decoding occurs.

GoBigO reports **conditional Θ(1 + n)** for the function, the return and
the conversion, where `n = len(b)` in bytes. The model assumes the conversion
succeeds and materializes the result by copying the bytes at linear cost.
It also assumes no unchecked file shadows `string` or `byte`. The constant
term accounts for conversion overhead even when the slice is empty.

This rule covers a non-generic free function whose only statement converts
its one named `[]byte` parameter directly to an unnamed `string` result.
Methods, subslices, aliases, defined slice types, `[]rune` and the spelling
`[]uint8` stay outside this rule.

The reverse conversion also preserves every byte, including invalid UTF-8.
For `func Bytes(s string) []byte { return []byte(s) }`, GoBigO reports
**conditional Θ(1 + n)** with `n = len(s)` in bytes. The same assumptions
and restrictions apply, including the exact spellings `string` and `[]byte`.

### Copying bytes from a slice or string with append

Save this example as `snapshot.go` and run `gobigo explain snapshot.go`.

```go
package demo

func Snapshot(data []byte) []byte { return append([]byte(nil), data...) }
func Seed(data []byte) []byte     { return append([]byte{}, data...) }
func Copy(s string) []byte        { return append([]byte(nil), s...) }

func Clone(b []byte) []byte {
    if b == nil {
        return nil
    }
    return append([]byte{}, b...)
}
```

The idiom copies the whole parameter into a fresh slice. Both destination
spellings start at zero length and zero capacity, so the `append` writes every
input byte into the storage it builds and returns that slice. For a string
operand, Go's `append` copies all the bytes, including any invalid UTF-8,
without decoding runes.

GoBigO reports **conditional Θ(1 + n)** for the function, the return and the
`append` call, where `n = len(data)` in bytes, `n = len(s)` for the string
parameter and `n = len(b)` for `Clone`. The model assumes `append` resolves to the
built-in, that no unchecked file shadows `byte`, that the append completes
successfully with a
representable result, and that the byte-copy model charges the allocation and
copy work linear in the bytes copied. The spelling also assumes no unchecked file
shadows `nil` whenever the source reads the predeclared nil — the `[]byte(nil)`
destination, and the guard, which reads it in its own condition — and the string
parameter adds the assumption that no unchecked file shadows `string`. A direct
form always reaches the copy, so an empty string or a nil or empty slice still
incurs the fixed setup cost. The time bound makes no claim about the result's
capacity or nilness.

The guarded spelling `Clone` adds a `nil` guard ahead of the copy, which is the
[bytes.Clone](https://pkg.go.dev/bytes#Clone) shape, where `n = len(b)` in bytes.
Its **time** is the same conditional **Θ(1 + n)**, and one invocation of it takes
that bound in total as well, because the guard leaves exactly one of the two paths
and the paths are never added together:

- A nil argument leaves through the guard, and that exit is the whole of its path.
  It evaluates neither the `append` nor the destination, costs constant time and
  leaves `n` at zero.
- Every other argument, an empty one included, falls through, pays the fixed setup
  and copies its `n` bytes.

The declaration states both paths, because they are the two an invocation chooses
between. The closing return and the `append` call are reached only by the executions
that fall through, so each of those two targets states the bound for the executions
it runs on. The guard's own `return nil` states nothing, because it runs no
`append`. Its **storage** is proved all the same, because the guard returns the
predeclared nil before any byte is copied and changes no measure: additional space
`Θ(1)`, output space `Θ(n)` and cumulative allocation `Θ(n)`, all conditional on
the same preconditions and stated over the same `n`.

The [logical storage guide](storage.md#conditional-storage-for-the-append-clone)
covers the three measures, what they count once and what they claim about none
of the other quantities.

This rule covers a non-generic free function whose body is either the single
return of the direct form, or one `nil` guard that returns the predeclared nil
ahead of that same return. The return is one `append` with exactly two
arguments: the spread of its one named plain `[]byte` or plain predeclared
`string` parameter, matched by the checker's own object, and either the
conversion `[]byte(nil)` of the predeclared nil or the empty literal `[]byte{}`.
A preexisting destination, a literal that already holds elements, a parameter
type the source does not spell as the plain `[]byte` or the predeclared
`string`, a conversion of the parameter, extra work, a guard that tests another
variable or leaves by something other than the predeclared nil, and a shadowed
`append` stay outside this rule.

### Returning a fixed list literal

Many helpers return a source-fixed list of strings. Save this example as `words.go`
and run `gobigo explain words.go`.

```go
package demo

func words() []string { return []string{"a", "b"} }
```

GoBigO reports **conditional Θ(1)** for the function and its return. The literal
is fixed by the source: every element is a checked string literal, a checked string
constant or one of the function's own `string` parameters, and the construction
copies one fixed-size string descriptor per element without scanning the string's
bytes. The constant term also covers the setup an empty literal pays, so
`return []string{}` carries the same bound.

The bound assumes the construction succeeds and that an explicit cost model charges
at most constant work per element plus the setup. It claims no promise about how
Go allocates or grows storage.

With exactly one `string` parameter, an element may instead be a `+` tree over it
that the single-input string-concatenation rule admits: the parameter appears at
least twice, or once beside a fixed part that holds a byte.

```go
func labels(symbol string) []string {
    return []string{"count", symbol, "each " + symbol + " steps", symbol + symbol}
}
```

GoBigO reports **conditional Θ(1 + n)** for the function and its return, where
`n = len(symbol)` in bytes. The model assumes each concatenation completes
successfully and its result is representable, and that the byte-copy model
materializes the trees at linear cost. The fixed setup and the per-element slot
cost are charged apart from computing the elements, so an empty input still pays
the constant setup. At least one element must be such a tree. Trees that never
hold the parameter, trees that hold it once with only empty fixed parts, calls,
conversions, keyed elements and partial success — a valid element ahead of
unsupported work — stay outside the rule.

With exactly two `string` parameters, an element may instead be a `+` tree over
them, and both parameters must be copied by those trees at least once. A tree
holding only one of them is admitted only where that parameter's own single-input
admission holds, and a bare parameter never counts as a copy.

```go
func nested(first, second string) []string {
    return []string{"first " + first, "mix " + second + first, second}
}
```

GoBigO reports **conditional Θ(1 + n + m)** for the function and its return,
where `n = len(first)` and `m = len(second)` in bytes. The two lengths add, since
each join copies its operands once. The model assumes the byte-copy model
materializes the full result even when one input is empty, on top of the
preconditions above. Nothing here is claimed about the space the list occupies.

The rule reads the exact spellings `string` and `[]string` for the parameters and
the single unnamed result, and it admits zero or more named parameters. Methods,
generic functions, aliased or defined spellings, keyed literal elements, calls,
conversions, global variables and other computed elements stay outside this rule.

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
the same [fixed-cost receiver restrictions](#constant-string-returns) as constant-string
returns, without the named function value receiver that rule alone admits.

A method that returns one direct field of its pointer receiver also states a storage
record when the field and result are each a predeclared scalar or `string`, or one
slice type: see
[the field getter's declaration storage](storage.md#declaration-storage-for-a-pointer-receiver-field-getter).

A local, non-generic named struct with fixed-cost fields can also be the single
result. Return a variable or a field reached from one, as in
`return b.inner.val`. Its type must match exactly after alias resolution.
Copying the fields does not traverse the data they refer to. A call,
explicit dereference or index inside the field path falls outside this rule.

Such a struct can also be a single parameter when the result holds the same struct
type, as in `func CopyDesc(d Desc) Desc { return d }`, which states the established
Θ(1). The copy covers the declared fields and traverses none of the data they refer
to, and a declaration that spells a name a checker diagnostic reached states no
bound. The three one-parameter transfers — a struct value, a pointer and a slice —
also state two constant storage measures beside this bound: see
[the direct value transfer's declaration storage](storage.md#declaration-storage-for-a-direct-value-transfer).

A bidirectional channel can also supply a send-only or receive-only result.
Save this as `worker.go` and run `gobigo explain worker.go`.

```go
package demo

// Worker signals completion over a channel it never exposes for sending.
type Worker struct{ done chan struct{} }

// Done returns the completion signal as a receive-only channel.
func (w *Worker) Done() <-chan struct{} { return w.done }
```

Both `Done` and its return take **Θ(1)** time. The method copies a channel
reference and restricts its direction. It never reads a buffered value or
waits for a sender. Go requires identical element types and at least one
unnamed channel type for this assignment. Explicit conversions, sends,
receives and channel creation stay outside the rule.

This rule excludes calls and conversions to an interface. A returned slice
expression is a separate case, covered by
[the subslice rule](#returning-a-subslice-or-substring). It establishes no storage
bound and makes no allocation guarantee.

For a method that returns a slice element, save this example as `set.go` and
run `gobigo explain set.go`.

```go
package demo

// Item is one entry of a set.
type Item struct{ Name string }

// Set holds a group of items.
type Set struct{ items []*Item }

// At returns the item stored at i.
func (s *Set) At(i int) *Item { return s.items[i] }
```

`At` takes **Θ(1)** time. It evaluates the index, checks the bounds and copies
one pointer without traversing the item. The same reasoning covers a string,
slice, map, channel, interface or fixed-cost struct stored in a slice. The
element type must match the declared result exactly, with the same
channel-narrowing exception as above. An element of `[]chan int` can supply a
`<-chan int` result.

GoBigO requires a slice variable or field and an integer index of known
constant cost. Map and array lookups, call results, slice views, nested
indexing and conversions fall outside this rule. The time bound does not
guarantee a valid index.

A direct `return nil` is a separate case. For example, `func Close() error { return nil }`
returns a fixed-size interface value. The same rule covers pointers, slices, maps and channels
under the input and receiver restrictions above. Both the declaration and the return take
**conditional Θ(1)** because an unchecked file could shadow [`nil`](branches.md#comparisons-with-nil).
The constant-time budget stays inconclusive. A function calling `Close` needs its own proof.

### Returning a fixed list of values

A function can hand back several fixed-size values at once, as long as the whole body is one
return with one expression per declared result. Save this as `read.go` and run
`gobigo explain read.go`.

```go
package demo

// Read passes data through with no error.
func Read(data []byte) ([]byte, error) { return data, nil }
```

`Read` copies a slice descriptor and returns a nil error. It never traverses the
bytes in `data`. Both the function and its return statement take **Θ(1)** time
if `nil` keeps its predeclared meaning. The constant-time budget stays inconclusive.

The [direct return restrictions](#direct-returns-of-existing-values) on parameters
and receivers still apply. Each result must be unnamed. The signature fixes how
many values the function returns, and GoBigO checks every expression separately.
A single call supplying several results falls outside this rule.

A returned view does the constant work per explicit bound described by
[the subslice rule](#returning-a-subslice-or-substring), and a read of one element of an
existing slice includes the cost of computing its index, a bounds check and copying
one fixed-size element. A `len` or `cap` read, or a returned `nil`, adds its
assumption, and the assumptions keep first-use order.

The proof makes no claim about valid indices or how much memory a view keeps alive.
A scalar position accepts supported scalar operations, including a call to a
[scalar leaf](#one-call-one-leaf). An unknown call, an allocation, a conversion
in a descriptor position or an array result leaves the bound unknown.

A local, non-generic named struct with fixed-cost fields can also appear in
a result list. Return a variable of that exact type, a verified chain of
resolved fields rooted in one (`return b.inner.val, true`, exact after alias
resolution), its empty literal (`return State{}, false`) or one element of a
slice of that type (`return rows[i], true`). The read includes computing the
index, checking bounds and copying one fixed-size element.
GoBigO checks every field, including unused ones. A call, an explicit dereference or an
indexing step inside a field chain, a nonempty literal and a conversion in
that position fall outside the rule.

For functions with several return paths, see [guarded mixed results](branches.md#guarded-mixed-results).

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

### Constructing one struct value

Save this as `failure.go` and run `gobigo explain failure.go`.

```go
package demo

// Failure reports what failed and why.
type Failure struct {
    Who   string
    Code  int
    Cause error
}

// NewFailure builds one failure from its parts.
func NewFailure(who string, code int, cause error) *Failure {
    return &Failure{Who: who, Code: code, Cause: cause}
}
```

GoBigO reports **conditional Θ(1)** for both `NewFailure` and its return
statement. The function copies a string descriptor, an integer and an error
interface, then returns one pointer. The cost is independent of the length
of `who` and the data behind `cause`.

This assumes that obtaining storage for one fixed-size value succeeds and
takes constant time. The budget check remains inconclusive. The rule leaves
allocation and escape behavior unspecified.

The [direct return restrictions](#direct-returns-of-existing-values) apply.
The only statement must return `&T{...}`. Any parameters must be named and
non-blank. The single unnamed result must have type `*T`.
Each entry in a keyed literal names a
direct field. A positional literal must supply every field in declaration
order, and none of those fields can be blank.

A parameterless free function can also return `&T{}` as its only statement.
It must have a non-blank name, no type parameters and one unnamed result
of type `*T`. The same field restrictions and storage assumption apply.
[Returning the zero value directly](#returning-a-struct-by-value) needs
no storage assumption.

- `T` must be a local, non-generic named struct. Every field must be a
  fixed-width scalar or a fixed-size descriptor. A keyed literal may omit
  fields, which take their zero values.
- A parameter must have the field's exact type. For an interface field such
  as `Cause`, this permits copying an existing interface value and excludes
  implicit boxing.
- Other fields can also take basic literals or the predeclared `true` or
  `false`. An integer field can take a unary `+` or `-` applied directly to
  an integer literal when the value is representable in the field's type.
  Arithmetic, other unary operations, calls, conversions, selectors and
  computed values stay outside this rule.

Save this positional example as `text.go` and run `gobigo explain text.go`.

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

`Open` copies a string descriptor and two integers in declaration order,
then returns one pointer. The function and its return both have a
**conditional Θ(1)** time bound under the same storage assumption.
The budget check remains inconclusive. The declaration of a constructor with
this paired positional shape also states [two constant
storage measures](storage.md#declaration-storage-for-a-paired-positional-descriptor-constructor),
and its return states none.

A method may store its own pointer receiver the same way. Save this as
`session.go` and run `gobigo explain session.go`.

```go
package demo

// Session holds one token.
type Session struct{ Token string }

// Handle wraps one session.
type Handle struct{ Owner *Session }

// Wrap stores its receiver in the handle it returns.
func (s *Session) Wrap() *Handle {
    return &Handle{Owner: s}
}
```

`Wrap` copies the session pointer into the handle without reading through it.
It returns a pointer to the new handle. The method and its return both have
a **conditional Θ(1)** time bound under the same storage assumption, and the
budget check remains inconclusive.

The receiver must be named, non-blank and a pointer to a struct this package
declares, and the literal must store it in at least one field. A method that
ignores its receiver, a value receiver, a generic receiver and a receiver read
through a selector stay outside this rule.

Every constructor reads the types the checker recovered, and a redeclared name
still leaves go/types holding a usable one, so an identity test alone cannot
tell two recoveries of one faulty declaration apart. A constructor therefore
stays `unknown` when the broken-name index reaches a name it reads: a name the
declaration spells anywhere — a parameter, a result, or the literal's own
spelling — or a name behind one of the constructed struct's fields, which a
field's faulty name does not mark broken. A true alias is the same type, so a
clean package spells one freely and keeps its bound, and a sound constructor
beside a faulty name keeps the proof it already carries rather than inheriting a
veto over the package. The address, the by-value and the
[nil-guarded](#nil-guarded-constructors) constructors all refuse the same names,
and a refused constructor claims no bound of its own; a return inside it may
still carry a bound an independent local rule proves.

### Constructors with empty map fields

Save this as `examples.go` and run `gobigo explain examples.go`.

```go
package demo

// Examples tracks one limit and the keys already seen.
type Examples struct {
    limit int
    seen  map[string]bool
}

// New builds one Examples value with an empty seen set.
func New(limit int) *Examples {
    return &Examples{limit: limit, seen: map[string]bool{}}
}
```

GoBigO reports **conditional Θ(1)** for both `New` and its return statement.
The literal copies an integer and one map descriptor, then returns one pointer.
Each empty map literal initializes zero entries: the source fixes the number of
such literals, each initialization is charged the constant cost the proof
assumes, and the function performs no insertion.

Two assumptions carry the bound, one per kind of work the analysis cannot
observe: obtaining storage for this one fixed-size value succeeds and takes
constant time, and initializing each empty map literal succeeds and takes
constant time. The evidence refers to that assumed cost instead of claiming the
initialization succeeded. A constructor whose literal holds no empty map keeps
the storage assumption alone. The budget check remains inconclusive.

The extension applies only to a named, non-blank, non-generic free function
returning `&T{...}` with keyed elements. Each map literal must spell
`map[K]V{}` with no entries and carry the field's exact type. Populated
literals, `make` calls, elided and named map literals, boxing values, methods
and the positional, guarded and by-value constructors stay outside this rule.

### Nil-guarded constructors

Save this as `handle.go` and run `gobigo explain handle.go`.

```go
package demo

// Node is the value a handle wraps.
type Node struct{}

// Handle wraps one node.
type Handle struct{ P *Node }

// New wraps p, or returns nil when p is nil.
func New(p *Node) *Handle {
    if p == nil {
        return nil
    }
    return &Handle{P: p}
}
```

GoBigO reports **conditional Θ(1)** for the declaration of `New`. Testing
one pointer takes constant time. The function either returns `nil` immediately
or initializes a fixed number of fields and returns one pointer. The rule
adds no bound to the individual statements.

This assumes that no unchecked file shadows the predeclared
[`nil`](branches.md#comparisons-with-nil) and that obtaining storage on the
construction path succeeds in constant time. GoBigO makes no prediction
about heap allocation or escape. The budget check stays inconclusive.

The [constructor restrictions](#constructing-one-struct-value) apply to
the final return. The function must have one named pointer parameter.
The only statement before the constructor must compare that parameter
directly with `nil` using `==` and return `nil` on equality. Either operand
order and parentheses are allowed. An initializer, an `else` arm or a test
of a field falls outside this rule.

### Returning a struct by value

Save this as `label.go` and run `gobigo check --max-time=constant label.go`.

```go
package demo

type Input struct {
    Enabled  bool
    Name     string
    Cache    []byte
    Revision *int
}

type Label struct {
    Name    string
    Enabled bool
}

func Project(in Input) Label {
    return Label{Name: in.Name, Enabled: in.Enabled}
}

func New(name string) Label {
    return Label{Name: name, Enabled: true}
}
```

Both functions pass the constant-time budget. Passing `Input` copies a fixed
number of values, including the slice descriptor and pointer. The size of
the cache has no effect on the copy. Each return initializes two fields and
copies a fixed-size `Label`. GoBigO establishes **Θ(1)** per call and per
execution of the return statement.

The [constructor rules](#constructing-one-struct-value) cover both keyed
and positional literals returned by value, with three differences.

- The result is `T`. The time bound needs no assumption about obtaining
  storage for a pointer result.
- A parameter can itself be a local, non-generic named struct with
  fixed-size fields. A literal entry can copy one direct field of this
  parameter when its type matches the destination exactly. Promoted fields,
  nested selectors and reads through pointers stay outside the rule.
- A field can take an explicit empty slice literal, which the constructors
  do not admit. See [struct values with empty slice fields](#struct-values-with-empty-slice-fields).

For a parameterless constructor, an empty literal initializes each field
to its zero value. The type fixes the amount of work, even when the struct
has no fields.

```go
type State struct{ Hits, Misses int }

func Default() State { return State{} }
func NewState() *State { return &State{} }
```

GoBigO establishes **Θ(1)** for `Default` and its return. For `NewState`
and its return, **Θ(1)** depends on the storage assumption. Both forms
require a local, non-generic named struct with supported fields. Type
aliases preserve identity. Distinct named pointer results, anonymous
structs, methods and named results fall outside the empty-literal rule.

An existing struct value follows the
[direct return rule](#direct-returns-of-existing-values) for variables
and field paths.

The proof makes no claim about allocation or escape behavior.

### Struct values with empty slice fields

A field of a by-value literal can also take an explicit empty slice literal,
in a keyed or a positional literal alike. Save this as `bound.go` and run
`gobigo check --max-time=constant bound.go`.

```go
package demo

type Bound struct {
    Kind       string
    Dimensions []string
    Evidence   []string
}

func Unknown() Bound {
    return Bound{Kind: "unknown", Dimensions: []string{}, Evidence: []string{}}
}
```

GoBigO establishes **Θ(1)** for `Unknown` and its return statement. An
explicit empty slice literal initializes a non-nil descriptor with no
elements, so it performs no element work, depends on no input and carries no
assumption. The [by-value restrictions](#returning-a-struct-by-value) still
apply, and the proof records no space measure, so it says nothing about the
memory the literal occupies.

Copying a descriptor is not building what it describes. A string or slice
field holds a fixed-size descriptor, so passing, storing or zeroing one
copies a fixed number of words whatever the contents cost. What a field's
fixed size cannot establish is the cost of computing its value. A runtime
string join and a `make` call sized by an input can do work whose size grows
with that input, and even a fixed populated literal such as `[]int{1}`
charges element work, so the rule admits only the empty literal.

Each literal must carry the field's exact slice type by identity. A true
alias qualifies on either side, because an alias is the same type, while a
defined named slice type does not. Conversions, boxing values, calls and
values the rule cannot charge stay outside it, and an array field stays
outside the rule as it always has.

A proof that admits an empty slice stays subject to the [refusal of a name
the checker rejected](#constructing-one-struct-value) that every constructor
carries, which the destination, the literal and the result type all read.
The [address](#constructing-one-struct-value) and [guarded](#nil-guarded-constructors)
constructors admit no empty slice literal, so they keep their own boundaries.
