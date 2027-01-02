# Conditions and early returns

[Analysis guide](../analysis.md) · [All documentation](../README.md)

Start with the possible return paths. A proof for the whole function needs a cost for every path.

## Choosing a result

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
`unknown` when viewed in isolation. The switch must come first and have no initializer.
Only a final fallback return can follow it. Its tag must be the only parameter or a parameterless method's
value receiver.

### String cases and scalar results

The tag can be a non-generic integer or string, including a named type.
Each case must use literals or identifiers that resolve to constants of
the matching kind. The switch needs at least one ordinary case and a fallback.
Use either a default clause or one return immediately after the switch.

```go
package demo

func UsesReadPath(method string) bool {
    switch method {
    case "GET", "HEAD":
        return true
    default:
        return false
    }
}
```

This switch takes Θ(1) time as the length of `method` varies. A length
mismatch rules out a case immediately. Otherwise each comparison examines
at most four bytes. The source fixes both the labels and their count.

Each clause returns one value directly. The result must be unnamed.
GoBigO recognizes string literals for a built-in string result, and integer
or Boolean constants for the corresponding scalar result. Calls, conversions,
computed expressions and reads of unrelated variables fall outside this rule.

A `func(string) bool` can use a [fixed prefix or suffix test](values.md#testing-a-fixed-prefix-or-suffix)
as its fallback. Either a `default` clause or a trailing return can combine
tests with `&&`, `||` and parentheses. Each test must use the same named
string parameter and a source-fixed affix. The result must be unnamed.

```go
package demo

import "strings"

func isExcludedDir(name string) bool {
    switch name {
    case "vendor", "testdata":
        return true
    }
    return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}
```

The fallback runs only when no label matches. A match on `"."` skips the
second prefix test. The function takes **conditional Θ(1)** time assuming
the standard signatures and bounded work for fixed affixes. GoBigO does
not load `strings`. The switch, fallback return and calls keep their
individual unknown bounds.

The fallback may return the original input unchanged. A string return copies
the descriptor and does no work proportional to the number of bytes.

```go
func Label(status string) string {
    switch status {
    case "pending":
        return "Waiting"
    }
    return status
}
```

Here the comparison examines at most seven bytes. Replacing the last return
with `return status + "!"` makes the total time unknown.

### Formatted fallback labels

A label switch can build its fallback with `fmt.Sprintf` instead of returning a literal.
Save this as `label.go`.

```go
package demo

import "fmt"

// Phase is one stage of a run.
type Phase int

const On Phase = 1

// String labels one phase.
func (p Phase) String() string {
    switch p {
    case On:
        return "on"
    default:
        return fmt.Sprintf("phase(%d)", int(p))
    }
}
```

Run `./bin/gobigo explain label.go`. The ordinary cases return string literals.
The fallback, either a `default` clause or a trailing return, formats the integer
tag. Converting the tag to `int` prevents user-defined formatting methods from
running. The fixed text, decimal digits of one machine integer and optional
minus sign bound the output length.

GoBigO accepts one literal format containing exactly one `%d` and no other
percent character after decoding escapes. The only value argument must be
`int` applied directly to the tag. The file must import `fmt` once under an
unambiguous name. An explicit alias works.

The method takes **Θ(1) time conditionally**. GoBigO assumes standard
`fmt.Sprintf` behavior with bounded work for this input and that no unseen
declaration shadows `int`. The proof covers the whole method. The switch,
fallback return and call stay unknown individually. No storage bound follows,
and `check --max-time=constant` remains inconclusive.

### A validation scan before a switch

A parser can run a [complete validation scan](values.md#checking-every-rune-of-a-string)
before the switch that selects its result. Save this as `parse.go`.

```go
package demo

type Kind uint8

const Invalid Kind = 0

const Ping Kind = 1

func Parse(s string) Kind {
    ok := true
    for _, r := range s {
        if r < ' ' || r == 127 {
            ok = false
        }
    }
    if !ok {
        return Invalid
    }
    switch s {
    case "ping":
        return Ping
    default:
        return Invalid
    }
}
```

Run `./bin/gobigo explain parse.go`. `Parse` takes Θ(1 + n) time per invocation
for `n = len(s)` in bytes. The scan is the growing part and carries the
validation proof: each step consumes one to four bytes, an invalid UTF-8
encoding advances by one byte, and the setup runs even for an empty string.
The guard and the switch add constant work on every path: the guard negates
the scan's own flag and returns one constant, and the switch selects one
constant from source-fixed labels, its default included.

The rule covers a non-generic free function with one named plain `string`
parameter and one unnamed result whose type is an integer, including a named
enum. The body must be exactly the fresh `bool` local initialized with the
predeclared `true`, the validation scan, one `if` that negates that same local
by the checker's own object, with no init statement and no `else`, and returns
one constant, and a final switch on the same parameter with no initializer.
Every case label must be a fixed string, and every clause including the default
must return one constant directly. A named result, a guard over another value,
a call or variable result, an early exit and any other statement stay outside
this rule, and so does a declaration the checker reported a problem in. The
guard and the switch keep their own unknown bounds in isolation, and the proof
states no storage and no exact step count.

A [constant-time budget](../check.md) accepts the switch-only revision of this
signature as a constant and flags the revision with the scan, exiting 2. A
protected [`compare`](../check.md#compare-two-revisions) run over the two names
the change as a new violation.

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

The rule requires one return per path in a non-generic, non-variadic function
or [method](#guarded-methods) with named parameters and a fixed number of
unnamed, fixed-width scalar results. Named numeric types and scalar aliases
qualify. An instantiated generic type such as `Count[byte]` for
`type Count[T any] int` stays unknown. The bound applies to the function.
The standalone `if` stays unknown.

For example, `First` reports whether it found an element along with its value.

```go
func First(xs []int) (int, bool) {
    if len(xs) == 0 {
        return 0, false
    }
    return xs[0], true
}
```

Each return must supply one expression per result. The proof for `First`
is conditional on `len` referring to the built-in function. Named results
and a single call returning the whole pair fall outside this rule.
See [guarded mixed results](#guarded-mixed-results),
[guarded slice returns](#guarded-slice-returns) and
[guarded reference returns](#guarded-reference-returns) for returns that
include strings, slices or references.

Short declarations can appear before the first guard or in the initializer
of any guard. Here both `n` and `k` take constant time to compute under the
assumptions for `len` and `cap`. Both assumptions apply to `Spare`.

```go
func Spare(xs []int) int {
    n := len(xs)
    if k := cap(xs); k > n {
        return k - n
    }
    return 0
}
```

GoBigO checks every initializer and destination in each `:=`. A callback
with unknown cost keeps the whole function unknown, even in an `else if`
that rarely runs. Assignments with `=` and increments are outside this rule.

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

The source fixes the maximum number of tests. Each guard must return the
declared results immediately, with one exception: a guard body may hold
[a single inner test](#a-guard-holding-one-inner-test). No other statements can
come between guards. The last return can stand
alone or end an `else if` chain in a final `else` block. Every test and return
must have constant cost. Assumptions from any path apply to the declaration.
A required [nil test](#comparisons-with-nil) may appear in any guard condition.

### A guard holding one inner test

A guard body can hold one test of its own. The body then holds an inner `if` that
returns once, beside the unconditional return that follows it, so the arm the
inner test takes and the return after it are the only two exits.

```go
package demo

// Terminator reports the line ending at offset, or dominant when there is none.
func Terminator(data []byte, offset int, dominant string) string {
    if offset <= 0 {
        return dominant
    }
    if data[offset-1] == '\n' {
        if offset >= 2 && data[offset-2] == '\r' {
            return "\r\n"
        }
        return "\n"
    }
    return dominant
}
```

`Terminator` takes `Θ(1)` time per call. The source fixes the three conditions the
chain can test, and all four returns copy one fixed-size value, a string descriptor
in every case. The proof covers the whole function, and each `if` keeps its own
`unknown` bound in isolation. The result states no assumption and promises no
bounds safety for either index, which the source does not establish.

Both conditions and every return go through the checks a plain chain uses, so an
assumption one condition carries reaches the declaration and a
[required nil test](#comparisons-with-nil) may sit in either condition. The nesting
stays one level deep, each guard may hold its own nest, and it is read in a
guard's own body only: the inner `if` takes
no initializer and no `else` block, its body is exactly one return, and the return
that follows it is the body's last statement. A final `else` block keeps the single
return it has always had to hold. A second level of nesting, a mutation, another
statement, and a call of unknown cost on any of those paths keep the declaration
`unknown`.

### A guard chain that accumulates a scalar

An [early return](#several-early-returns) leaves the function. The guards of this
family do not: each one stores into the named parameter or the named result,
control falls through to the next guard, and all paths reach one explicit return.

```go
package demo

// Fold accumulates through two guards that fall through to one return.
func Fold(x uint32) (n int) {
    if x >= 1<<16 {
        x >>= 16
        n += 16
    }
    if x >= 1<<8 {
        x >>= 8
        n += 8
    }
    return n
}
```

`Fold` takes `Θ(1)` time per call: the source fixes how many conditions the chain
tests and what each guard stores, and every condition and store is constant per
evaluation. Each `if`, each store and the return keep the bound the ordinary rules
give them in isolation.

The rule covers a free non-generic non-variadic function with one named nonblank
fixed-width scalar parameter and one named nonblank fixed-width scalar result. A
named or aliased scalar type qualifies on either side. Every guard is an `if`
with no initializer and no `else` block whose body is a nonempty list of single
assignments using `=`, `>>=` or `+=`. Each assignment aims at one of the two named
variables, matched by the checker's own object, so a package-level name that
happens to share a spelling is not this declaration's storage; one or both
variables may change, no guard is required to shift, and the return is not
required to read both. The body then ends with one explicit return.

No other shape is read. A receiver, a second parameter or result, an unnamed or
blank name, a non-scalar type, a nested statement, a statement between guards, an
empty guard body, a compound target, another operator, a body with no guard, and
a condition, a store or the return the ordinary rules do not already prove
constant per evaluation each keep the declaration out of this rule, though
another rule may still bound it.

The proof claims no bounds safety for an index the return reads, no value for the
arithmetic the guards perform, and no storage record or caller claim.

### Guarded string returns

A guard can return one unnamed result of the built-in string type. Every
path must return a literal, a known string constant, an existing string
variable, a field reached from a variable, one element of a slice of the
built-in `string` (see [guarded string slice reads](#guarded-string-slice-reads)),
a substring view of an existing built-in string, or a concatenation whose
every operand is a string literal. A result declared as one locally defined
string type follows the same rule; see
[guarded defined string returns](#guarded-defined-string-returns).

```go
package demo

// OrDefault returns s, or "none" when s is empty.
func OrDefault(s string) string {
    if s == "" {
        return "none"
    }
    return s
}
```

`OrDefault` takes `Θ(1)` time per call. The condition compares against a fixed
constant, and each return copies one fixed-size string descriptor. The same rule
covers chained guards, an `else` arm, a short declaration or initializer, and a
[guarded method](#guarded-methods), including a nil test on a pointer receiver.
Assumptions from a built-in such as `len` carry through as they do for a scalar
guard.

The proof applies to the whole function. Returning a call result or an explicit
dereference keeps the cost unknown, and so does a concatenation that holds
anything but string literals. The condition can still use a supported call such
as `len(s)` or read a field through a pointer. Comparing two variable strings
stays unknown.

A concatenation whose every operand is a string literal is the one join the rule
admits, because the compiler settles the whole expression before the call runs.

```go
package demo

// Scope states how the evidence for one result was collected.
func Scope(packageMode bool) string {
    if !packageMode {
        return "single " + "file " + "evidence"
    }
    return "checked together"
}
```

`Scope` takes `Θ(1)` time per call. The source fixes the maximum number of
conditions the chain can test and every guard returns immediately, so the call
terminates after a bounded number of tests. The join reads no input: each
operand is a literal, the checker records one constant string for the whole
expression, and the return copies that single fixed-size descriptor. No join
executes per call, the proof states no assumption, and it claims no storage.

Parentheses and nesting stay transparent, and the join may sit on the early arm,
the fallback or an `else` block. The limit is the operand: only string literals
qualify, even though a named constant or an explicit conversion of literals could
fold into one constant too. A variable, a field or a call may leave work the
source does not fix, so the declaration stays unknown. A built-in such as `min`
is excluded for the same reason, because another file could declare an ordinary
function of that name. A call of unknown cost on any path, including a path that
does not hold the join, blocks this whole-function proof, because the function
must return on that path too. A declaration the
[shared semantic premise](../architecture.md#one-semantic-premise-per-declaration)
refuses stays unknown too, because the fold rests on the types the checker
recovers. The bound lands on the declaration alone: the return statement keeps the
local cost the ordinary rules give it, and the direct result rule does not gain
the join.

### Guarded defined string returns

A result can be declared as one locally defined string type instead of the
built-in `string`. The spelling must be a plain identifier that the checker
resolves to one non-generic named type of the same package whose underlying
type is the built-in `string`.

```go
package demo

// Level is how much detail a report carries.
type Level string

// Basic is the level an empty value asks for.
const Basic Level = "basic"

// Default returns the level itself, or Basic when it is empty.
func (l Level) Default() Level {
    if l == "" {
        return Basic
    }
    return l
}
```

`Default` takes `Θ(1)` time per call. The condition tests the receiver against
a fixed constant, and passing the receiver and each return copy one fixed-size
string descriptor. A value receiver of that type qualifies beside the receiver
shapes a [guarded method](#guarded-methods) already accepts.

Every path must supply the declared type: a literal, a constant, a variable, a
field, one element of a slice of that same type, a substring view of a value of
that same type, or a concatenation whose every operand is a string literal. A
join that holds anything else, a call or an explicit conversion keeps the bound
unknown. Chained guards, `else` arms, initializers and results beside scalars or
slices follow the same [guarded string returns](#guarded-string-returns) rule.

An alias declared as the result stays unknown, while a parameter spelled as an
alias of the type qualifies, because parameters are checked by their underlying
type. A type parameter, an instantiated generic type, a generic receiver, a
qualified name, a composite spelling and a shadowed predeclared name also stay
unknown. An indexed read qualifies when the slice element, the subscript and the
declared result agree on one type, so one element of a `[]Level` qualifies while
an element of a `[]string` does not.

### Guarded substring returns

GoBigO checks [each layer of a substring](functions.md#returning-a-subslice-or-substring).
Every explicit bound must have constant cost. Assumptions about `len` or `cap`
in a bound apply to the whole function.

```go
package demo

// Split divides s at a byte offset. On failure it returns s, "" and false.
func Split(s string, at int) (string, string, bool) {
    if at < 0 || at > len(s) {
        return s, "", false
    }
    return s[:at], s[at:], true
}
```

`Split` takes `Θ(1)` time per call if `len` is the built-in function. The two
substrings share the original bytes. Returning them copies two fixed-size
descriptors. The time proof makes no guarantee about index safety or how much
memory the substrings retain.

### Guarded mixed results

A function can return built-in strings and fixed-width scalars in any order.
GoBigO checks each expression on every return path. Each path must supply one
expression per unnamed result. A [fixed-cost struct](#fixed-cost-struct-parameters)
can also be a result. For that position each path must return an empty
`T{}` literal, a variable or a verified chain of checker-resolved fields
rooted in one and carrying the exact type after alias resolution, or one
element of a slice of that type under the index checks of
[guarded string slice reads](#guarded-string-slice-reads). The number of
fields is fixed, and copying the struct does not traverse data behind its
fields. A call, explicit dereference or index inside the field chain, a
nonempty literal and a conversion keep the bound unknown.

```go
package demo

// Present returns s and true, or "none" and false when s is empty.
func Present(s string) (string, bool) {
    if s == "" {
        return "none", false
    }
    return s, true
}
```

`Present` takes `Θ(1)` time per call. The condition compares against a fixed
constant, the string result copies one fixed-size descriptor, and the Boolean
result is a scalar. The same rule covers two strings, chained guards, an `else`
arm, a short declaration or initializer, and a [guarded method](#guarded-methods).
Assumptions from a built-in such as `len` carry through from every position.

The proof establishes only the function's time bound. Each string result must
be declared as the built-in `string` or as one locally defined string type
(see [guarded defined string returns](#guarded-defined-string-returns)). An
alias, a concatenation that holds anything but string literals, a call of
unknown cost or a comparison of two variable strings keeps the bound unknown.

### Guarded string slice reads

A guarded return can read one element of a slice in any result position.

```go
package demo

// First returns the first name, or "" and false when there is none.
func First(names []string) (string, bool) {
    if len(names) == 0 {
        return "", false
    }
    return names[0], true
}
```

`First` takes `Θ(1)` time per call if `len` is the built-in function.
The proof includes computing the index, checking bounds and copying one
fixed-size descriptor. It applies to the whole function. The indexing
expression in isolation stays unknown. A time bound does not guarantee that an
index is safe.

The slice must be a variable or a field reached from one. Its element type
must match the result type exactly after resolving aliases. The same rule
applies to defined strings, slices, references, including `error`, and
fixed-cost structs. Map and array lookups, call results, slice views, nested
indexing and conversions fall outside the rule.

The integer index must have constant cost. For example, `names[len(names)-1]`
carries the assumption about `len` even if the guard never calls it.

### Guarded slice returns

A guard can return a slice alone or alongside other results. On each path,
the slice must be the predeclared `nil`, a variable, a field, one element of a
slice of the exact declared type, or a [view of an existing
slice](functions.md#returning-a-subslice-or-substring). A checked element can
itself be a slice, so one `[]int` element of a `[][]int` qualifies for a
`[]int` result.

```go
package demo

// Take returns the first n bytes of data, or nil and false.
func Take(data []byte, n int) ([]byte, bool) {
    if n < 0 || n > len(data) {
        return nil, false
    }
    return data[:n:n], true
}
```

The `Θ(1)` bound for `Take` depends on both `len` and `nil` retaining their
predeclared meanings. The full slice expression `data[:n:n]` sets the length
and capacity to `n`. The result shares the backing array, so returning the
slice copies a fixed-size descriptor without traversing the bytes.

Named and aliased slices qualify when the returned slice has the exact
declared type after resolving aliases. GoBigO checks every explicit bound
and carries assumptions about `len` and `cap` into the function's result.
The proof leaves index safety and retained memory unassessed.

Slice literals, `make`, `append`, calls that produce a slice, conversions,
array or indexed bases, and bounds of unknown cost fall outside the rule.

### Guarded reference returns

A guard can return an existing reference — a pointer, a map, a channel or an
interface, including `error` — alone or alongside other results. On each path
the reference must be the predeclared `nil`, or a variable or a field that
already holds the exact declared type.

```go
package demo

// Node is one link of a chain.
type Node struct{ next *Node }

// List is a chain with a head and a count.
type List struct {
    n    int
    root Node
}

// Front returns the first link, or nil when the list is empty.
func (l *List) Front() *Node {
    if l.n == 0 {
        return nil
    }
    return l.root.next
}
```

`Front` takes `Θ(1)` time per call, conditional on `nil` keeping its
predeclared meaning. The method compares the count with zero and returns one
pointer without following the chain. The bound covers the whole method.
The `if` and each return stay `unknown` in isolation.

Named and aliased references qualify when the returned value has the exact
declared type after resolving aliases, so a named pointer type and an alias of
`error` both work. A result spelled with a predeclared name the file
redeclares, such as `type string interface{}`, stays unknown, while a genuine
`error` or `any` qualifies.

The one exception to exact type identity is
[channel direction narrowing](functions.md#direct-returns-of-existing-values).
A guard can return a `chan int` variable or an element of `[]chan int` as
`<-chan int` or `chan<- int`. This copies the channel reference. It performs
no communication. Slice elements follow the same index checks as a
[guarded string slice read](#guarded-string-slice-reads).

Returning a concrete value as an interface leaves the time unknown. Explicit
dereferences, `&`, `new`, `make`, channel receives and calls in a reference
position stay outside the rule. The time bound does not establish memory
retention or safe use of a reference.

## Receivers and references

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
This rule accepts the same [fixed-cost receiver types](functions.md#constant-string-returns)
as the constant string return rule — without the named function value receiver that rule
alone admits — plus a value receiver of one locally defined string
type (see [guarded defined string returns](#guarded-defined-string-returns)).
Calls through a method selector still have unknown cost at the call site.

### Comparisons with nil

A guarded function can also take pointer, map, channel and interface parameters.
Each such parameter needs a direct comparison with `nil` in a guard condition.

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

Under [`--package`](../cli.md#package-analysis) the loader checks the active non-test
files of the directory together, and the analysis settles a bound only when the checked
selection is exactly the ordered set the loader returned. When that set resolves `nil`
to the predeclared identifier, the nil-shadow assumption is replaced by the evidence
that every active file was checked together. A bound becomes an established `Θ(1)`,
recognized by the constant-time budget, only when that was its last assumption. A bound
that keeps other assumptions, such as the storage precondition of a guarded constructor,
stays conditional with the active-set evidence recorded. Settlement covers nil
comparisons, guard returns, direct nil returns and nil-guarded setters.

A type error in a checked file, an active `import "C"`, a dot import, an import aliased
`nil`, or a declaration binding the name `nil` refuses settlement for the directory.
When `nil` is actually shadowed, the checker resolves the reference to the shadowing
declaration and the nil proof may be absent rather than conditional. Isolated analysis,
arbitrary subsets of a package and selections the loader did not return always keep the
assumption. The claim covers the active non-test files the loader selected from the
directory. It makes no claim about compiler-generated files.

The tests may sit in different guards of a chain, including an `else if`, and one
condition may combine several of them.

```go
// Node is one link of a chain.
type Node struct{ next *Node }

// Choose returns a when it is set, nil when b is nil, and b's next link
// otherwise.
func Choose(a, b *Node) *Node {
    if a != nil {
        return a
    }
    if b == nil {
        return nil
    }
    return b.next
}
```

`Choose` takes `Θ(1)` time if `nil` keeps its predeclared meaning. It makes
at most two comparisons and reads at most one field.

GoBigO checks which parameter each name denotes. A test on a local variable
with the same name does not count. Neither does a comparison in an initializer
or a return expression. The proof bounds the work per call. It does not
establish that every path runs every test or that a field access is safe.

GoBigO recognizes `==` and `!=` in either order for a variable or a resolved field.
It does not follow calls or indexes to obtain the value. For an interface, the test
asks whether the dynamic type is absent. If `var p *Node` has its zero value, then
`p == nil` is true, while `any(p) == nil` is false because the interface holds a
typed pointer. This rule does not cover that conversion or general interface equality.

### Fixed-cost struct parameters

A guarded function or method can take one or more locally defined structs
by value. Save this example as `identity.go`.

```go
package demo

// Identity names one account by two labels.
type Identity struct {
    Primary  string
    Fallback string
}

// Preferred returns the primary label, or the fallback when it is empty.
func Preferred(id Identity) string {
    if id.Primary != "" {
        return id.Primary
    }
    return id.Fallback
}
```

Run `./bin/gobigo explain identity.go`. `Preferred` takes `Θ(1)` time per
invocation. Passing `id` copies two string descriptors. Comparing `Primary`
with the empty string takes a length check, and either return copies one
descriptor. None of these operations scans the string contents. Comparing
`id.Primary` with `id.Fallback` instead would leave the cost unknown.

The checker must resolve the parameter to a non-generic named struct in the
same package. An alias of that type also qualifies. Each field must be a
fixed-width scalar or a fixed-size descriptor, even if the function never
reads it. Arrays, nested structs and function fields fall outside this rule.
So do anonymous structs, generic instances and malformed struct declarations.
Separate reference parameters still need a direct comparison with `nil`.

## A guard that skips a full scan

A guard can decide between leaving the call and running a whole scan, and the
two paths then give the declaration's two cases instead of one bound.

```go
package demo

func Sum(values []int) int {
    total := 0
    for _, value := range values {
        total += value
    }
    return total
}

func Direct(skip bool, values []int) int {
    if skip {
        return 0
    }
    total := 0
    for _, value := range values {
        total += value
    }
    return total
}

func Forward(values []int, run bool) int {
    if !run {
        return -1
    }
    return Sum(values)
}
```

Save this as `guarded.go` and run `gobigo analyze guarded.go`. `Sum` takes
`Θ(1 + n)` on its own, and both guarded declarations report two established cases
over `n = len(values)`:

- **Best Θ(1).** The flag sends the call straight to its one fixed-width return.
- **Worst Θ(1 + n).** The flag sends the call to complete traversals of `values`,
  which do a fixed amount of work per iteration and never leave early. The `1`
  keeps the guard, the setup and the return, which an empty slice still pays for.

The traversal is proved over the slice and not over its elements, so a body that
only counts the iterations states the same two cases as one that sums, and a
helper that counts is indexed beside one that sums. Nothing here claims how many
elements the work reads.

The flag is one plain `bool` parameter and the guard is the body's first
statement, so nothing can alter the flag before a path is chosen and both values
of it stay reachable at every length. The condition is a read of the flag itself
or of its negation, both by object identity, and the skipping path returns one
fixed-width scalar.

The scanning path either holds one complete range over the declaration's own
`[]int` parameter with straight-line fixed-width work around it, as in `Direct`,
and that is always exactly one traversal, or is one return of one direct call
handing that parameter to a helper the scan-helper index already proved, as in
`Forward`, over one traversal or over a proved pair of them. Two passes keep the
same bound and differ only in the wording. Both spellings of the parameter order
qualify, and the size letter yields when the source already uses it. A blank name
earns nothing, because no caller can reach the declaration.

Each path keeps its own facts. The report states no count, no single time for
the declaration and no storage record from the two cases, and
`gobigo check --max-time=constant` leaves both declarations inconclusive.

A path the rules cannot account for earns nothing, because unknown work does not
license a conditional bound. So do an unsupported helper on either side, a
skipping return that calls a helper or reads the length, an
altered flag, a changed slice or a wrong argument, a name that only shares its
spelling, extra work, a branch exit inside the loop, a division before the range,
a cycle, and a named or non-`int` type in place of the plain `bool`, `[]int` and
`int` this rule reads. See [searching slices and strings](search.md) for the
first-match searches, whose cases come from where a match falls rather than from
a guard.
