# Values and containers

[Analysis guide](../analysis.md) · [All documentation](../README.md)

Use these examples to distinguish the cost of accessing a value from the work of computing it.

## Scalar and container operations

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

Under [`--package`](../cli.md#package-analysis) the loader checks the active non-test
files of the directory together, and the analysis settles a bound only when the checked
selection is exactly the ordered set the loader returned. `AsByte` then becomes an
established `Θ(1)` whose evidence records the active set in place of the shadow
assumption, and a conversion that narrows a field inside a guard settles the same way.
Settlement covers the predeclared scalar type names go/types resolves in its own
Universe scope, `byte` and `rune` included. A declaration or an explicit import alias
binding the name a conversion writes refuses that name's settlement alone, exactly as it
does for `len` and `cap`. A conversion to a non-scalar such as `string` keeps its own
assumption, a type error anywhere in the checked set refuses the settlement, and
isolated analysis, arbitrary subsets and selections the loader did not return keep the
assumption.

The operand has to qualify too. For example, `Count(fetch())` has unknown cost
when the cost of `fetch` is unknown. This rule covers numeric and boolean scalar
types, including named types and aliases. It excludes strings, slices, interfaces,
pointers and type parameters. It gives no storage bound.

The conversion composes a proved operand through the
[straight-line sum](functions.md#the-scan-inside-ordinary-work): its own step is
one fixed-width operation charged once, so `Count(sum(values))` for a declared
`type Count int32` states **Θ(1 + n)** with `n = len(values)`. The `sum` here
traverses a `[]int` and returns an `int`, so a conversion to `int32` may narrow
the value depending on the platform width, and the bound states that as cost
only, never as a guarantee about the converted value. Two independent lengths
add to one bound, one object scanned by two parts stays one size, and a third
distinct size refuses the whole. A conversion to a predeclared type carries the
type-shadow premise on its own step alone: read as one file, `int64(sum(values))`
is conditional on that premise, and an intact active directory discharges this
one key so the same bound is established there with the active-set evidence in
place of it, because settlement promotes a conditional `Θ(1)` and a growing
bound is not that shape. A `len` the operand rests on keeps its premise in both
readings only where the bound grows, as `int64(sum(values) + len(values))` does;
a constant conversion operand is already within the promoted `Θ(1)`. The bound
claims no storage and no value.

### Initializing a value through a pointer

A free function can initialize one value through a pointer parameter and return
the same pointer converted to point at a package-local defined type of the
identical underlying type. Save this as `init.go` and run `gobigo explain init.go`.

```go
package demo

type Count int

func initCount(x int, out *int) *Count {
    *out = x
    return (*Count)(out)
}

type Bytes []byte

func initBytes(x []byte, out *[]byte) *Bytes {
    *out = x
    return (*Bytes)(out)
}
```

Both declarations take **Θ(1)** time per invocation. The store writes one value
into the pointee, and the conversion and the return copy one fixed-size pointer
regardless of any other data the package holds. The assignment takes **Θ(1)** each
time it executes, and so does the return. A fixed-width scalar states its own
width, and a string or a slice copies one fixed-size descriptor however long the
value that descriptor names, so neither bound depends on a length or a capacity.
The proof claims no storage bound and no safety guarantee. As with the direct
field setter it covers valid executions, and nothing proves the pointer is nonnil.

The function must be a named free function with exactly two named nonblank
parameters in order, a value first and a pointer to exactly that value second,
plus one unnamed result. The value is a predeclared fixed-width numeric or
boolean type, the predeclared `string`, or an unnamed slice of either. The body
must be exactly the store of the first parameter through the second and the
return of the second parameter converted to the result type. The conversion
must be genuine, converting that same pointer to a pointer to a non-generic
package-local defined type with the identical underlying type, and never a call
through a function or a function pointer.

No alias belongs to the shape. The conversion target, the declared result and the
pointer parameter must each be spelled by the type itself, so an alias of the
defined type and an alias of the pointer type are both outside the rule. Each
pointer element is read the same way, so a result whose element is an alias of the
target and a pointer over an alias of the value are outside the rule too. The
predeclared `byte` and `rune` names are the exception, because the checker
resolves each to the basic type it names. A slice is read one layer deep and
unnamed: its element has to be a predeclared name too, so a named slice, a slice
of a named element and a nested slice are all outside the rule, and a package that
declares its own `byte`, `int` or `string` leaves the shape for the whole value or
for the element alone. The target's own element is read the same way, so a defined
slice whose element is spelled through an alias is outside the rule too. For
`type Byte = byte`, `types.Identical` does read `[]Byte` as identical to `[]byte`
and the conversion stays genuine, but the alias object is what the element holds
rather than the basic type, so the deeper reading of the target refuses it. A
scalar target states a width and has no element to read. The target declaration
must be sound too. A duplicate or otherwise faulty type declaration still leaves
the checker holding a usable type for the name, so the rule refuses a target the
checker reported a problem in, and it refuses a target declared over such a name
too: a derived declaration inherits the fault of the name the source reads,
however many names sit between them, through an alias, a parenthesized name or a
type argument of a generic base — a nested argument included — and whether it is
declared before or after its base.
One faulty declaration does not veto the package, and a sound target beside it
keeps its proof. The target may be declared in an active sibling file under
[`--package`](../cli.md#package-analysis). Single-file analysis cannot resolve a
sibling declaration and keeps the declaration unknown.

Also outside the rule are a named input type, a map, channel, interface, array or
struct input, a generic target, a target from another package, an expression as
the stored value, another pointer in the conversion, a named result and any
further statement. Every name is read through the checker's own resolution, so a
local declaration that shadows the type name or either parameter resolves to a
different object and leaves the shape.

### Resetting a whole receiver through a pointer

A method can reset its whole receiver by storing one positional struct literal
of the receiver's own type through the receiver pointer. Save this as `reset.go`
and run `gobigo explain reset.go`.

```go
package demo

type Reader struct {
    s        []byte
    i        int64
    prevRune int
}

func (r *Reader) Reset(b []byte) { *r = Reader{b, 0, -1} }

type TextReader struct {
    s        string
    i        int64
    prevRune int
}

func (t *TextReader) Reset(s string) { *t = TextReader{s, 0, -1} }
```

Both declarations take **Θ(1)** time per call on a valid receiver, and the one
assignment takes **Θ(1)** each time it executes. The literal stores the
method's own `[]byte` or `string` parameter into the first field as one
fixed-size descriptor and writes one fixed-width scalar literal into every
other field, so the store copies a value the type fixes: the number of stores
is fixed and independent of the length of the input, including the empty input
and shared backing storage. The proof claims no storage measure, no nil
guarantee and nothing about backing allocation.

The method must carry a name other than the blank identifier, take one named
nonblank parameter whose type is the predeclared `string` or an unnamed
`[]byte`, true aliases of either included, declare no results, and have the one
assignment as its whole body. The target must be the receiver pointer itself,
and the literal must construct the receiver's own type, positional and
nonempty, supplying every field exactly once in declaration order. The first
field must be the parameter itself under its exact type; every other field
must be a fixed-width scalar written from a numeric or signed integer literal.
Keyed or empty literals, another target, blank fields, a first element that is
not the parameter itself, conversions, boxed values, calls, computed
expressions, defined slice types, a second parameter, a result and any further
statement stay outside the rule.

Every name is read through the checker's own resolution, so a package-level
declaration that changes the type identity of `byte` — `type byte = int` —
leaves the shape, while a true alias of the predeclared name, `type byte =
uint8`, still reads as `byte` and stays. A name a checker diagnostic reached
also leaves the shape, whether the declaration spells it or one of the
receiver's fields does, because a duplicate declaration still leaves `go/types`
holding a usable type for it. The index is consulted per name, so a sound reset
beside a faulty declaration keeps its own proof.

### Numeric min and max

The predeclared `min` and `max` built-ins select among fixed-width numeric
operands. The source fixes the operand count, every operand is evaluated once,
and the comparisons that order the operands compare fixed-width values, so the
selection takes constant time.

```go
package demo

func Clamp(n, lo, hi int) int { return max(lo, min(n, hi)) }
func Shorter(a, b []byte) int { return min(len(a), len(b)) }
```

Save the code as `clamp.go` and run `gobigo explain clamp.go`. Both declarations
take conditional `Θ(1)` time. `Clamp` assumes no unchecked file shadows `min` or
`max`, and `Shorter` also assumes `len` is the built-in. A conditional result
cannot pass a constant-time budget on its own.

Operands must be integers or floats, including named types and aliases, and the
call needs at least one operand. Strings, complex values, booleans and type
parameters are refused, as is an operand whose cost is unknown: `min(fetch(), 1)`
is unknown when `fetch` is unknown. A local declaration named `min` or `max`
shadows the built-in, so that name keeps the ordinary conversion and function
rules instead.

Under [`--package`](../cli.md#package-analysis) the loader checks the active non-test
files of the directory together, and a realistic capacity clamp settles:

```go
// Limit clamps a bound into the slice.
func Limit(xs []int, bound int) int { return max(0, min(len(xs), bound)) }
```

`Limit` becomes an established `Θ(1)` whose evidence records the active set in place of
the `len`, `min` and `max` assumptions, so a constant-time budget passes on it. A
declaration or an explicit import alias binding one of those names refuses that name's
settlement alone, exactly as it does for `len` and `cap`. A selection over a map length
read keeps its entry-count assumption and stays conditional. A type error anywhere in
the checked set refuses the settlement, and isolated analysis, arbitrary subsets and
selections the loader did not return keep the assumptions.

### Local variables

A local `var` declaration can group several scalar variables. GoBigO checks
each variable and includes the cost of every initializer.

```go
package demo

func FreeSlots(xs []int) int {
    var (
        used = len(xs)
        allocated = cap(xs)
    )
    return allocated - used
}
```

The declaration and the function take conditional `Θ(1)` time. Both
assume `len` and `cap` are the built-ins. A declaration such as `var count int`
starts at zero without evaluating an initializer. One unsupported initializer
or a non-scalar variable leaves the cost of the group unknown.

Local constants and types require no work each time a function or closure runs.
For example, in `const unit = 4` followed by `return n * unit`, only the return
performs work at runtime. GoBigO can prove constant time for this straight-line
body while leaving the declaration itself without a runtime bound. A type error
or a call of unknown cost still prevents that proof.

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

Under [`--package`](../cli.md#package-analysis) the loader checks the whole active
directory, so a slice length or capacity read over an existing variable or field
becomes an established `Θ(1)` when the checked set keeps `len` and `cap` free of a
declaration or an explicit import alias. A binding of one of those names refuses its
own settlement alone.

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

A pointer to an array indexes the same way. `p[i]` where `p` is a `*Table` and `Table` is an array
is shorthand for `(*p)[i]`, so the rule accepts it for the same `Θ(1)` bound when the base is a
plain reference: the implicit dereference is one constant indirection and the bounds check is
unchanged. The evidence names the indirect array indexing. Only one pointer level is unwrapped, and
the rule promises no pointer validity or index safety: it does not check that the pointer denotes a
live array or that the index is in range.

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

### Storing a descriptor into a receiver field

A setter can store one reference or descriptor into one direct field of its
receiver. Save this example as `setter.go` and run `gobigo explain setter.go`.

```go
package demo

type Config struct{ Level int }

type Worker struct{ config *Config }

func (w *Worker) Set(c *Config) { w.config = c }
```

`Set` takes **Θ(1)** time on a valid receiver. The assignment copies one
pointer at a fixed offset. Its cost is independent of the size of `Config`.
GoBigO also recognizes two ways to skip the copy when the argument is nil.
Add these methods to the same file.

```go
func (w *Worker) Enable(c *Config) {
    if c != nil {
        w.config = c
    }
}

func (w *Worker) Configure(c *Config) {
    if c == nil {
        return
    }
    w.config = c
}
```

For each guarded method the time per call is **conditional Θ(1)** because
an unchecked file could shadow [`nil`](branches.md#comparisons-with-nil).
The assignment itself takes **Θ(1)** each time it executes.

The method must take a pointer receiver to a local non-generic struct,
one named parameter and, in these examples, no results. It must store the parameter directly
into a field of the same type. Pointers, strings, slices, maps, channels
and interfaces qualify. Only types comparable with `nil` can use the guard.
Promoted fields, nested selectors, conversions and extra work stay
outside the rule. The proof gives no guarantee about pointer validity,
concurrency or how long the referenced data remains live.

The setter also accepts one pointer to an exported member of an imported
package, stored into one direct field declared the same way. Save this as
`reader.go` and run `gobigo explain reader.go`.

```go
package demo

import s "strings"

type Holder struct{ first, second *s.Reader }

func (h *Holder) Set(v *s.Reader) { h.second = v }
```

`Set` and its assignment take **conditional Θ(1)** time. The assignment
copies one pointer regardless of the size of the value it points to.
GoBigO matches the import binding and exported name on both sides. Since
it leaves imports unloaded, it assumes the member denotes a valid type
and the assignment is well typed. This rule requires a named method with
one assignment. It excludes promoted fields, pointer aliases, guards,
returned receivers and duplicate imports of the same package.

The getter form reads the same field back. Add this to `reader.go`:

```go
func (h *Holder) Get() *s.Reader { return h.second }
```

`Get` and its return take **conditional Θ(1)** time. The return copies one
pointer regardless of the size of the value it points to, and GoBigO matches
the import binding and exported name on both sides under the same assumption.
The body must be exactly that one return of the direct field: a nil-guarded
getter, a value receiver, a foreign base, a promoted field and any extra
argument or statement stay outside the rule.

A setter can also store a callback in a direct field of the same function
type. Save this as `callback.go` and run `gobigo explain callback.go`.

```go
package demo

type Hook func(int) bool

type Worker struct{ hook Hook }

func (w *Worker) Install(h Hook) { w.hook = h }
```

GoBigO reports **conditional Θ(1)** per call to `Install` and per execution
of the assignment. Both bounds assume that copying an existing function
value takes constant time regardless of the data it captures. They cover
only the store. Creating a closure or running the callback may cost more.

Add a guard to see how the assumptions change.

```go
func (w *Worker) Guard(h Hook) {
    if h != nil {
        w.hook = h
    }
}
```

The bound for `Guard` also assumes that another file does not shadow
[`nil`](branches.md#comparisons-with-nil). The assignment still carries
only the copy assumption.

The same receiver and body restrictions apply. The callback can have a
named or anonymous function type, including an alias resolving to either.
Its signature must have no receiver, type parameters or variadic parameter.
Each parameter and result must be a fixed-width scalar or a descriptor.
Instantiations of defined generic function types, method value expressions,
conversions and calls in the setter stay outside the rule.

A setter can also hand its own receiver back, so calls chain. Save this as
`fluent.go` and run `gobigo explain fluent.go`.

```go
package demo

type Config struct {
    Name string
    Next *Config
    Hook func(int) bool
}

func (c *Config) WithName(s string) *Config {
    c.Name = s
    return c
}
```

`WithName` takes **Θ(1)** time on a valid receiver. The assignment takes
**Θ(1)** each time it executes, and so does `return c`. The store copies one
descriptor at a fixed offset and the return copies one pointer.
The declaration bound covers both statements, which are the
whole body.

Add the following callback setter to the same file. The bound for `WithHook`
and its assignment is **conditional Θ(1)** under the function copy assumption.
Returning the pointer still takes **Θ(1)** independently of the callback.

```go
func (c *Config) WithHook(h func(int) bool) *Config {
    c.Hook = h
    return c
}
```

The receiver and destination restrictions are the setter rule's, and the body is
one store followed by one return. The result must be a single unnamed result of
the receiver's own pointer type, and the returned expression must be the
receiver itself. A named result, another variable of the same pointer type, a
conversion, a boxed value, a value receiver, a promoted field, a guard and any
further statement stay outside the rule. A method that stores into `c.Next` and
then returns that other pointer keeps its unknown bound.

A fluent setter can also store a callback whose declared type in this file is
a zero-parameter function returning one exported member of an imported
package, into one direct field declared the same way:

```go
package demo

import s "strings"

type C struct{ now func() s.Reader }

func (c *C) WithClock(f func() s.Reader) *C {
    c.now = f
    return c
}
```

`WithClock` and its assignment take **conditional Θ(1)** time; the return of
the receiver takes **Θ(1)** on its own. The store copies one function value
and never invokes it. As with the imported pointer setter, no import is
loaded, so GoBigO matches the recorded import binding and the exported member
name on both sides, assumes the member denotes a valid type and the assignment
is well typed, and claims no resolved type for the member. The method must be
named, the field and the parameter must both spell a zero-parameter function
over the one exported member, and the body must be one store of the parameter
itself followed by one return of the receiver. A named callback type or an
alias, a callback carrying parameters or a named result, a promoted field, a
guard and any further statement stay outside the rule.

A fluent setter can also store a fixed-width numeric or boolean parameter,
including one of a named type.

```go
type Settings struct{ Level int }

func (s *Settings) WithLevel(level int) *Settings {
    s.Level = level
    return s
}
```

`WithLevel` takes **Θ(1)** on a valid receiver. The ordinary assignment
rule accounts for copying one fixed-width value. The return copies one
pointer. The field and parameter must have identical types. Computing a
different value to store or returning another pointer falls outside this
rule. Scalar setters with no result keep their ordinary assignment analysis.

### Reading a field under a mutex

A getter can acquire one `sync.Mutex` field of its receiver, defer that mutex's
release and return another field. Save this as `cursor.go` and run
`gobigo explain cursor.go`.

```go
package demo

import "sync"

type Counter struct {
    cursor string
    mu     sync.Mutex
}

func (c *Counter) Cursor() string {
    c.mu.Lock()
    defer c.mu.Unlock()
    return c.cursor
}
```

`Cursor` takes **conditional Θ(1)** time. The model charges one acquisition,
one deferred registration, one release and the fixed-size field copy constant
work each. It assumes the unloaded standard `sync` signatures, a valid receiver
and mutex, and successful uncontended operations, including the defer. The
bound excludes waiting, contention and scheduling, and claims no latency,
progress, safety or space guarantee. The return statement alone establishes the
constant field copy; the lock calls and the defer keep their ordinary
classifications.

For a read lock on a `sync.RWMutex`, replace the type and method above with
the following definitions. The same conditional bound applies to this getter.

```go
type Counter struct {
    cursor string
    mu     sync.RWMutex
}

func (c *Counter) Cursor() string {
    c.mu.RLock()
    defer c.mu.RUnlock()
    return c.cursor
}
```

The method must be named, take no parameters and declare one unnamed result on
a pointer receiver to a local non-generic struct. After an optional nil guard,
the body must contain only the acquisition, deferred release and return. Both calls
must use the same direct field. The rule accepts `Lock` with `Unlock` on
`sync.Mutex` and `RLock` with `RUnlock` on `sync.RWMutex`. The import of
`sync` must be unambiguous and may have an alias.

The getter must return another direct field of the same receiver with a
fixed-width scalar or descriptor type identical to the result type.

A getter can also lead with one nil guard on the receiver, when the result can
hold the predeclared `nil`. Add these definitions to the same file.

```go
type PeerSource interface{ Dial() string }

type Engine struct {
    peer PeerSource
    mu   sync.Mutex
}

func (e *Engine) Peer() PeerSource {
    if e == nil {
        return nil
    }
    e.mu.Lock()
    defer e.mu.Unlock()
    return e.peer
}
```

`Peer` takes **conditional Θ(1)** time. The lock assumption applies only
when the receiver is non-nil. The comparison and the early return each assume
that no unchecked file shadows [`nil`](branches.md#comparisons-with-nil).
The early return skips the lock entirely. The final field copy retains its
established bound. Supported results for this guard include pointers,
interfaces, slices, maps and channels.

For a boolean result, the same receiver guard can return the predeclared
`true` or `false`. Add these definitions to the same file.

```go
type Tracker struct {
    complete bool
    mu       sync.Mutex
}

func (t *Tracker) Complete() bool {
    if t == nil {
        return true
    }
    t.mu.Lock()
    defer t.mu.Unlock()
    return t.complete
}
```

`Complete` takes **conditional Θ(1)** time. The lock assumption applies only
when the receiver is non-nil. The early return assumes that no unchecked file
shadows the predeclared `true` it hands back, and the comparison still assumes
that no unchecked file shadows [`nil`](branches.md#comparisons-with-nil).
The early return skips the lock entirely. The final field copy retains its
established bound. The declared result must be a boolean — a named boolean
type counts — and the returned field must carry that same type.

The optional guard must be the first statement. Its single return must use
the predeclared name appropriate for the result type. A shadowing declaration
such as `const true = false`, a named constant or another expression prevents
the proof. Promoted fields, mismatched lock pairs, write locks on
`sync.RWMutex`, wrappers, conversions and extra statements also stay outside
the rule.

### Writing a field under a mutex

A setter can acquire one `sync.Mutex` or `sync.RWMutex` field of its receiver,
defer that mutex's release and store its parameter into another field. Save
this as `source.go` and run `gobigo explain source.go`.

```go
package demo

import "sync"

type PeerSource interface{ Dial() string }

type Engine struct {
    peers PeerSource
    mu    sync.Mutex
}

func (e *Engine) SetPeerSource(p PeerSource) {
    e.mu.Lock()
    defer e.mu.Unlock()
    e.peers = p
}
```

`SetPeerSource` takes **conditional Θ(1)** time. The model charges one
acquisition, one deferred registration, one release and the fixed-size store
constant work each. It assumes the unloaded standard `sync` signatures, a valid
receiver and mutex, and successful uncontended operations, including the defer.
The bound excludes waiting, contention and scheduling, and claims no latency,
progress, safety or space guarantee. The assignment statement earns **Θ(1)** on
its own store-only proof; the lock calls and the defer keep their ordinary
classifications.

The same shape admits an exclusive write lock on a `sync.RWMutex`: declare the
field as `mu sync.RWMutex` and keep the same `Lock` and `Unlock` calls. The
same conditional bound applies, with one further assumption: an exclusive
`Unlock` can wake many waiting readers at once, so the model assumes no reader
and no writer is waiting through the release, and it excludes the wakeups along
with waiting, contention and scheduling.

The shape also admits a callback: an already-created function value stored into
one direct field of the same signature. Save this as `hook.go` and run
`gobigo explain hook.go`.

```go
package demo

import "sync"

type Machine struct {
    hook func(prev, next, reason string)
    mu   sync.RWMutex
}

func (m *Machine) SetTransitionHook(hook func(prev, next, reason string)) {
    m.mu.Lock()
    defer m.mu.Unlock()
    m.hook = hook
}
```

`SetTransitionHook` and its assignment take **conditional Θ(1)**. The
declaration rests on the mutex assumption above — including the waiting clause
of the exclusive pair — beside the function copy assumption, and the
assignment rests on the copy assumption alone. The store copies the existing
value and never invokes it, so nothing runs the callback and the bound claims
no synchronization guarantee beyond the lock. The callback can be named or
anonymous, and its signature must meet the callback setter's restrictions: no
receiver, type parameters or variadic parameter, and every parameter and result
a fixed-width scalar or descriptor. A call in place of the store stays outside
the rule.

The method must be named and take exactly one named parameter and no results,
on a pointer receiver to a local non-generic struct. The parameter must be a
descriptor type — a named interface, string, slice, pointer, map or channel —
or one callback, and the destination must be one other direct field of the
same receiver, of an identical type. The body must be exactly the acquisition,
the deferred release and the assignment, in that order, with both calls on the
same direct mutex field, declared as `sync.Mutex` or `sync.RWMutex`. The import
of `sync` must be unambiguous and may have an alias. Scalars, unverified
imported types, promoted fields, mismatched mutex objects, the read pair
`RLock` with `RUnlock`, a mutex of another object and any extra statement stay
outside the rule.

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

Under [`--package`](../cli.md#package-analysis) the `len` assumption settles, but the
entry-count assumption remains, so the map length read stays conditional and the
constant budget stays inconclusive.

Reading a stored count requires no hashing. The rule covers a map variable
or field and leaves lookups, calls such as `len(load())` and map construction
to separate analysis.

## Strings and bytes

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
[budget](../check.md) stays inconclusive. A call such as `len(a + b)` also has to
evaluate its argument. The rule leaves that cost open.

Under [`--package`](../cli.md#package-analysis) the string length read becomes an
established `Θ(1)` when the checked set keeps `len` free of a declaration or an
explicit import alias, and a constant-time budget passes on it.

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

The string must already be available through a variable, a field, a string
literal, or a named string constant, so a fixed lookup table such as
`const digits = "0123456789"` can be indexed directly as `digits[i]`. A typed
or defined constant such as `const table string = "abc"` works the same way.
A named constant has to be one the checker vouches for: a name the source
declares twice still leaves the type checker holding a usable value for it, so
reading a duplicated table — or a scalar constant it rejects in an index or a
guard condition — stays unknown.
An index such as `len(s)-1` carries the [assumption on len](#reading-a-string-length).
When GoBigO cannot bound `next()`, it also leaves `s[next()]` unknown.
A named constant may carry a concatenated initializer, since the source still
fixes the value: `const joined = "ab" + "cd"` indexes as `joined[i]`. An
inline concatenation such as `("a" + "b")[i]` stays outside this rule.
Finding a particular rune can require a [scan](search.md#finding-a-rune).

A [guard](branches.md#one-scalar-guard-return) can handle empty strings before the read.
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

### Testing a fixed prefix or suffix

A wrapper that returns one `strings.HasPrefix` or `strings.HasSuffix` call over
a source-fixed affix takes conditional **Θ(1)** time for the call, the return
and the function.

```go
package demo

import "strings"

const reserved = "gobigo"

func IsMarker(body string) bool { return strings.HasPrefix(body, reserved) }
func IsVersion(body string) bool { return strings.HasSuffix(body, ".0") }
```

Save this as `affix.go` and run `gobigo explain affix.go`. The length check
rejects shorter inputs before comparing bytes. For longer inputs,
`IsMarker` compares at most six bytes and `IsVersion` compares at most two.
GoBigO assumes the standard signatures and behavior of these two functions
because it does not load `strings`. The constant-time budget therefore stays
inconclusive.

The rule covers a non-generic free function with one named `string`
parameter and one unnamed `bool` result. Its only statement must return the
call directly. The first argument must be the parameter. The second must be
a string literal or a named constant of untyped string, `string` or an alias
of `string`. A variable, a computed argument, a constant of a distinct
defined string type or a selector from another package stays unknown.

A single return can combine these tests with `&&`, `||` and parentheses.

```go
func isExcludedName(name string) bool {
    return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}
```

The first test always runs. A match skips the second. The source fixes
both the maximum number of tests and the number of bytes each can compare.
The function and its return take conditional **Θ(1)** time. The individual
calls and operators in a compound expression keep their unknown bounds.

### Trimming a fixed prefix or suffix

A wrapper that returns one `strings.TrimPrefix` or `strings.TrimSuffix` call
over a source-fixed affix takes conditional **Θ(1)** time for the call, the
return and the function.

```go
package demo

import "strings"

const prefix = "urn:"

func Remove(s string) string { return strings.TrimPrefix(s, prefix) }
func Clean(s string) string { return strings.TrimSuffix(s, ".") }
```

Save this as `trim.go` and run `gobigo explain trim.go`. For example,
`Remove("urn:book")` returns `"book"` and `Clean("host..")` returns
`"host."`. The model charges at most four byte comparisons for `Remove`
and one for `Clean`. It assumes the operation returns a string descriptor
in constant time, regardless of how much text remains. GoBigO also assumes
the standard signatures because it does not load `strings`. The
constant-time budget therefore stays inconclusive.

The same [fixed prefix and suffix restrictions](#testing-a-fixed-prefix-or-suffix)
apply, with one unnamed `string` result. A nested call, a method or a
shadowed import stays outside this rule.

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
named `int` result. The only work in the loop is the counter increment, written
`count++`, `count += 1`, `count = count + 1` or `count = 1 + count`, and each of
those must assign that same counter: a step writing another variable stays outside
this rule even where its operands name the counter. The range must use the original
`string` parameter directly, without iteration variables. The declaration also
states Θ(1) additional and output space per invocation: each pass reuses the one
`int` counter in place beside the range's bounded decoder state, the count never
exceeds `len(s)`, which stays within `MaxInt` even for invalid UTF-8, and no pass
adds logical output. A [constant-time budget](../check.md) flags this declaration
and exits 2.

### Counting every byte or matching rune of a string

The counter need not increment on every step. An indexed loop over the built-in
`len` counts every byte, and a range with a blank key and a fresh rune value can
guard its single increment behind an equality:

```go
package demo

func ByteCount(s string) int {
    n := 0
    for i := 0; i < len(s); i++ {
        n++
    }
    return n
}
func MarkedByteCount(s string) int {
    n := 0
    for i := 0; i < len(s); i++ {
        if s[i] == 'x' {
            n++
        }
    }
    return n
}
func MarkedRuneCount(s string) int {
    n := 0
    for _, r := range s {
        if r == 'x' {
            n++
        }
    }
    return n
}
```

Save this as `counters.go` and run `gobigo explain counters.go`.

For the size in bytes `m` the loops and their functions take Θ(1 + m), setup
included: the counter `n` owns the `n` symbol, so the rule reports the byte
length in `m`. The indexed loops perform exactly `m` byte steps — index
advances, not byte reads — one per index value from zero to `len(s) - 1`. The
unguarded indexed body reads no byte at all, and the guarded form reads the byte
at each index in bounds. The ranged loop performs rune steps: between
`ceil(m / 4)` and `m` of them, where an invalid UTF-8 encoding advances by one
byte. The counter gains at most one increment per step, between zero and `m`,
and only the unguarded byte count is guaranteed to increment `m` times: a
guarded increment may match on every step, while no rule claims every literal
matches. The strict comparison stops the index before it would pass `MaxInt`, so
the increment cannot wrap, and the setup still runs for an empty string.

The indexed form requires the built-in `len` for safety and for completion, so
its bound is conditional on the predeclared `len` not being shadowed, exactly as
a string `len` read is. Under [`--package`](../cli.md#package-analysis) with the
complete active set the premise settles and the indexed loop and function become
established; a type-checking gap or an incomplete active set leaves the premise
unsettled and the bound conditional, and a user-defined `len` is not the built-in
and refuses the proof. Ranging over a string reads no built-in, so the ranged
counter stays established even in isolated analysis.

An established declaration also states Θ(1) additional and output space per
invocation: the range keeps only a bounded decoder state and every pass reuses
its one fixed-width `int` counter in place, while the indexed form keeps one
`int` index and one `int` counter live across its steps; the count never exceeds
the string's byte length within `MaxInt`, and no pass adds logical output. An
unresolved indexed declaration states no storage.

For the exact all-byte count the built-in already returns the same value: a
declaration returning `len(s)` directly would do the same work in constant time
under the same premise. GoBigO explains this and rewrites no source.

The [rune count](#counting-runes-in-a-string) restrictions carry over: one plain
`string` parameter, one plain `int` result and a closing `return` of that same
counter — a declaration that never hands the counter back stays unknown for
every loop shape. The plain range keeps proving its count under a blank function
name, as it did before the counter forms; the two counter forms added beside it
refuse that name, which provides no callable binding. The counter starts at
zero with `count := 0` or `var count int`; a range loop may instead count into
the declaration's named `int` result and return it bare. An
indexed loop always requires the zeroed local counter, though a named result
beside it is fine when the closing `return` hands back that counter. The indexed
header must be the strict `for i := 0; i < len(s); i++` shape over that very
parameter: an inclusive bound, a stride that is not one, another object in the
length and a shadowed or aliased parameter stay outside the rule. The body must
be the single increment, or one `if` with no init and no else whose condition is
a single equality — `==` only — between the byte at the loop's own index or the
step's rune and a character or integer literal the operand's type represents, in
either operand order. A dynamic operand, an out-of-range literal, an extra
statement, a write to the range variable, a mismatched index, a keyed header, a
rune named like the parameter, a non-equality operator and a declaration the
checker reported a problem in stay unknown. The size symbol avoids the parameter,
the counter and the loop variable, and a declaration that occupies both permitted
symbols stays unknown. Under a [constant-time budget](../check.md) an established
count is a proved violation and the check exits 2: a file holding an established
ranged count exits 2 in file mode, and a package checked with `--package` exits 2
once the complete active set settles the indexed premise. A file holding only the
indexed forms stays conditional in file mode, so the check exits 3 and establishes
no violation.

### Checking every rune of a string

The same range also proves a complete validation scan linear. Its loop body is
one `if` that stores a flag behind a condition the source fixes:

```go
package demo

func Valid(s string) bool {
    ok := true
    for _, r := range s {
        if r < ' ' || r == 127 {
            ok = false
        }
    }
    return ok
}
```

Save this as `valid.go` and run `gobigo explain valid.go`. The loop and the
function take Θ(1 + n) for `n = len(s)` in bytes: each step consumes one to four
bytes, an invalid UTF-8 encoding advances by one byte, and the setup still runs
for an empty string. The report leaves the exact step count, the number of
stores and any storage open. A [constant-time budget](../check.md) flags this
declaration and exits 2.

The rule covers a non-generic free function with one named `string` parameter
and one unnamed plain `bool` result. The body must be exactly the fresh local
initialized with the predeclared `true`, the range and the return of that local.
The range must use the original `string` parameter directly, with a blank key
and a fresh rune value. Its whole body must be one `if` with no init statement
and no else, whose condition combines parenthesized `&&` and `||` of comparisons
between that rune and rune or integer literals, in either order, and whose sole
statement stores the predeclared `false` to that same local. Calls, other
operands, shadowed values, an early exit, an extra statement and a declaration
the checker reported a problem in all stay unknown.

### Joining strings with fixed parts

Save this example as `quote.go` and run `gobigo explain quote.go`.

```go
package demo

const Open = "["
const Close = "]"

func Quote(s string) string { return Open + s + Close }
func Mark(s string) string { return s + "!" }
func Repeat(s string) string { return s + s }
```

Each function and its return statement take **conditional Θ(1 + n)**
time for `n = len(s)` in bytes. The model assumes that the result fits in
a string, construction succeeds and materializing the result takes work
proportional to the bytes copied.

`Quote` produces `n + 2` bytes. Even an empty input produces two brackets.
Each join can copy both operands, but the source fixes the number of
joins. Each input byte therefore contributes at least once to the result
and can be copied at most a fixed number of times under this model.

| Input to `Quote` | Input bytes | Output | Output bytes |
| --- | ---: | --- | ---: |
| `""` | 0 | `"[]"` | 2 |
| `"ab"` | 2 | `"[ab]"` | 4 |
| `"a界"` | 4 | `"[a界]"` | 6 |

`Repeat` returns `2n` bytes. In a nested expression like `(s + s) + "!"`,
the outer join may copy the intermediate result again. The source fixes
both the number of occurrences of `s` and the depth of the joins, so the
time bound stays **conditional Θ(1 + n)**. An empty input still incurs
constant overhead. This reasoning does not cover joins inside a loop
whose iteration count depends on the input.

The rule covers a non-generic free function with one named `string`
parameter, one unnamed `string` result and a single return. The expression
must use the parameter at least once. All other operands must be string
literals or named string constants. If the parameter appears only once,
at least one constant part must be nonempty. Parentheses can group joins
on either side. The rule excludes `s + ""`, mutable variables, calls and
conversions.

The same model covers joins with two string parameters. Save the
following example as `join.go` and run `gobigo explain join.go`.

```go
package demo

func Join(n, m string) string { return m + "." + n }
func Dynamic(s, t string) string { return s + t + s }
```

`Join` and its return take **conditional Θ(1 + p + q)** time. The sizes
follow parameter order, so `p = len(n)` and `q = len(m)` in bytes.
`Dynamic` repeats `s` and produces `2n + m` bytes for `n = len(s)` and
`m = len(t)`. Its time is **conditional Θ(1 + n + m)**.

Both parameters must appear at least once. They can be declared together
or separately. Every input byte contributes to the result, and the source
fixes the number of occurrences and the depth of the joins. The model
assumes the full result is copied even for `s + t` when one input is
empty. Two empty inputs still incur constant setup work. Calls, conversions,
mutable variables, a third parameter and named results fall outside the rule.

GoBigO makes no prediction about allocation or storage reuse. A
[constant-time budget](../check.md) stays inconclusive because the time
bound depends on the byte-copy model.

One operand can call a normalization helper in the same file. Save this
example as `joinclean.go` and run `gobigo explain joinclean.go`.

```go
package demo

import st "strings"

func Join(id, suffix string) string { return id + "." + clean(suffix) }

func clean(s string) string {
    s = st.ToLower(st.TrimSpace(s))
    s = st.TrimSuffix(s, ".")
    return s
}
```

`Join` and its return take **conditional Θ(1 + n + m)** time for
`n = len(id)` and `m = len(suffix)` in bytes. The model charges for
copying `id` and scanning all of `suffix`, including any bytes removed
during normalization. Lowercasing can change the byte length, but the
output length grows at most linearly. The call on its own stays unknown.

The expression can contain one direct call to a
[normalization helper](#normalizing-a-string). Pass one parameter unchanged
and include the other directly in the join. Indirect calls, forwarding
chains, transformed arguments and helpers in another file are excluded.

### Normalizing a string

Save this example as `normalize.go` and run `gobigo explain normalize.go`.

```go
package demo

import "strings"

func clean(s string) string {
    s = strings.ToLower(strings.TrimSpace(s))
    s = strings.TrimSuffix(s, ".")
    return s
}
```

For `"  Hi.  "`, the function returns `"hi"`. The whole function and its
first assignment each take **conditional Θ(1 + n)** time, where
`n = len(s)` in bytes on entry.

The model charges `TrimSpace` for the bytes it removes plus constant
overhead. It assumes `ToLower` scans all remaining bytes, even if the
text is already lowercase. Together those two counts sum to `n`. Trimming
does the work on all-whitespace input. Empty input still pays for setup.
Neither call alone has to scan the entire original input.

The model assumes bounded work per rune or invalid byte and amortized
linear work to build the output. Lowercasing can change the UTF-8 byte
length. Comparing a fixed suffix and returning a substring descriptor add
constant work. GoBigO assumes the standard signatures of the unloaded
`strings` package and successful calls with representable results. It
makes no prediction about allocation or storage reuse.

The suffix form requires the exact sequence above in a non-generic free function
with one named `string` parameter and one unnamed `string` result. Both
assignments must read and write that parameter. An import alias is fine.
The [fixed suffix](#trimming-a-fixed-prefix-or-suffix) can be a string
literal or a qualifying named constant. Changing the call order, using a
variable suffix or shadowing the import falls outside the rule.
A [constant-time budget](../check.md) stays inconclusive because the
bound depends on the scan model.

A wrapper can pass its only string parameter unchanged to a modeled
normalization helper in the same file. For example, given `clean` above,
`func Wrap(n string) string { return clean(n) }` gives the function and
its return **conditional Θ(1 + m)** time for `m = len(n)` in bytes. The
wrapper inherits the helper's assumptions. The call expression stays
unknown in isolation. Methods, indirect calls, forwarding chains and
transformed arguments fall outside this rule.

The same scan model applies if the function returns the lowercased text
directly.

```go
func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
```

The function and its return each take **conditional Θ(1 + n)** time.
The two calls retain their individual unknown bounds. As with `clean`,
the model makes no prediction about allocation.

### Splitting a string

A wrapper that returns one `strings.Split` call over a source-fixed nonempty
separator takes conditional **Θ(1 + n)** time for the function and its
return.

```go
package demo

import "strings"

func Fields(s string) []string { return strings.Split(s, ",") }
```

Save this as `split.go` and run `gobigo explain split.go`. For `"a,b,c"`,
`Fields` returns three pieces. Empty input produces one empty piece, and
adjacent separators leave an empty piece between them. For `n = len(s)` bytes the result holds
at most `n + 1` pieces. GoBigO assumes the standard signature of the unloaded
`strings` package, a successful call with a representable result, a scan of
the input with bounded work per byte for the fixed separator and bounded work
per piece. The call keeps its own unknown bound, and the model makes no
prediction about allocation, storage reuse or how the pieces are held.

The rule covers a non-generic free function with one named `string` parameter
and one unnamed `[]string` result whose only statement returns the call. The
first argument must be the parameter itself. The separator must be a string
literal or a constant of untyped `string`, `string` or an alias of `string`,
and it must be nonempty. A variable, a computed or converted argument, an
empty constant and a constant of another type stay unknown. A named result,
a defined slice type, a receiver, type parameters, a variadic or grouped
parameter and extra work fall outside the rule. A
[constant-time budget](../check.md) stays inconclusive because the bound
depends on the scan model.

The same model covers the split-trim-filter idiom, where the wrapper splits the
input, trims every piece and keeps the nonempty ones.

```go
func Fields(s string) []string {
    parts := strings.Split(s, ",")
    result := make([]string, 0, len(parts))
    for _, p := range parts {
        p = strings.TrimSpace(p)
        if p != "" {
            result = append(result, p)
        }
    }
    return result
}
```

For `"a, ,b"` this returns `["a", "b"]`. Only the declaration gets the
conditional **Θ(1 + n)** bound. The model assumes a full scan of the
`n = len(s)` input bytes, which gives the lower bound. The pieces exclude
the matched separators. Their lengths total at most `n` bytes, and there
are at most `n + 1` pieces. Trimming each piece costs at most a constant
plus its original byte length under the model.

The rule requires the body shown above. The import can have an alias and
locals can be renamed. GoBigO checks that the loop trims each piece and
appends only nonempty results. The result starts empty with capacity equal
to the piece count, so at most one append per piece fits that capacity.
Changing the capacity, adding a guard initializer or shadowing a built-in
takes the function outside this rule.

The bound assumes the standard `strings.TrimSpace` signature, the built-in
`make`, `len` and `append`, successful slice creation in at most linear time
in the capacity, and constant time for copying a string descriptor and
appending within capacity.
