# Architecture and design

This guide follows one source file from selection to a report, preview or write.
See the [documentation index](README.md) for user guides, the [cost model](concept.md),
the [annotation specification](annotations.md) and [development notes](development.md).

| Follow a decision | Relevant stages |
| --- | --- |
| Which files supply evidence? | [Selection](#source-selection-and-loading), [syntax](#syntax-discovery-and-source-positions), [package context](#package-type-evidence) |
| What can be proved? | [Analysis](#how-analysis-builds-a-report), [budget evaluation](#budget-checks-and-exemptions) |
| How do comments change? | [Ownership](#annotation-ownership-and-in-memory-stripping), [planning](#mapping-time-results-to-annotation-requests), [insertion](#annotation-serialization-and-in-memory-insertion), [refresh](#in-memory-annotation-refresh) |
| What reaches disk? | [Workflow](#annotation-and-strip-orchestration), [previews](#unified-previews), [writeback](#atomic-writeback-and-conflict-detection) |

## Design principles

- **Require evidence.** Describe what the analyzer can prove, including the input sizes
  and assumptions. Loop depth alone cannot establish a bound.
- **Keep analysis local and deterministic.** Use Go syntax and local type information.
  Analyzing a file requires no network access or execution of its code.
- **Preserve source.** A successful annotation and strip cycle restores the original
  annotation-free bytes. Inserting comments shifts later line numbers, which can affect
  diagnostics, stack traces and debugger locations.

## How a command runs

[main.go](../cmd/gobigo/main.go) dispatches commands into three families.

**Five commands work on Go source.** `analyze`, `explain`, `check`, `annotate` and `strip`
each select targets, load the source and discover its syntax.

- [`runAnalysis`](../cmd/gobigo/analyze.go) produces a declaration summary for `analyze`
  and adds statement and expression detail for `explain`.
- [`runCheck`](../cmd/gobigo/check.go) analyzes each file and recognizes exemptions
  before combining the findings into a budget verdict.
- [`runMutation`](../cmd/gobigo/mutate.go) delegates to the [workflow](../internal/workflow/workflow.go).
  For `annotate`, [refresh](../internal/annotate/refresh.go) strips owned comments in memory,
  rediscovers the clean tree, obtains requests for that tree and validates the whole
  candidate. For `strip`, the workflow removes owned comments and runs no analyzer.

[`runCompare`](../cmd/gobigo/compare.go) reads only the two named reports.
It passes them to [comparison](../internal/checkreport/compare.go) without selecting
Go files. Help and version require no input files.

Only the read-only source commands support [package context](#package-type-evidence).
The default is one file at a time. Editing commands use a single-file snapshot
for both preview and [writeback](../internal/writeback/writeback.go).
An intermediate clean snapshot never reaches disk.

## Source selection and loading

[`targets.Select`](../internal/targets/targets.go) accepts files, directories and recursive
patterns such as `./...`. It checks the original target spelling before normalization, so an
embedded ellipsis cannot expand the selection. It rejects empty and malformed targets.
Overlapping selections yield one sorted, deduplicated list of absolute physical paths.
Diagnostics follow target order, and a notice describes a policy skip without failing the
run.

On a file system that accepts more than one spelling for one directory entry — case or
Unicode-normalization variants, as macOS does — selection maps every resolved component to
the stored spelling of the entry it denotes, so one entry is selected once however the
target spelled it. The exact directory-entry spelling takes precedence; an alternate
spelling is remapped only on file-system identity evidence, never by a platform assumption.
Distinct entries stay distinct and separately selectable, and no file is deduplicated by
inode. Remapping runs after the traversal and symbolic-link checks, so a refused traversal
is never rescued, and before a path becomes a selection key, so duplicates, directory
grouping and the loader agree on one name.

[`targets.DisplayBase`](../internal/targets/targets.go) names the directory a run reports
paths against, in the same stored spelling, so a base spelled with an alternate case does not
climb out of itself and report every path beneath it — and every preview diff header — as
absolute. A shell exports the working directory in `$PWD` as the user typed it, and the
process reads it back that way. Where the file system cannot settle one of the base's own
components the validated spelling is kept rather than guessed: a report still needs a base to
be relative to.

For such a base, `DisplayBase.For` decides how a path is spelled for the report. Where the
base keeps a spelling no listing confirmed, a differently spelled path can still name the
very directory the base names — the working directory read back as the shell exported it, and
an absolute target under a directory that cannot be listed — so the identity of the one
directory the two share at the base's own depth is examined, and only on identity is the path
spelled like the base. Each directory at the base's own depth is examined at most once per
display base, and only for a path the base does not already name lexically; a confirmed base
is never stat'ed. Each command builds its own display base for its own run — the CLI report
and a workflow preview do not share one — and it decides how to name a path, never what a
path denotes: selection, the traversal and the write scope are settled before anything is
rendered.

Where the file system cannot settle a spelling, selection refuses instead of guessing. A
spelling matching several entries at once names no entry the file system can single out.
So does a directory that was read and holds no such spelling while its entries cannot prove
which one it denotes: passing that spelling on unconfirmed lets a package-mode run skip the
file it names as though it were not in the package. A directory whose entries cannot be
read keeps the validated spelling rather than a guessed one, so ordinary paths beneath it
select normally. Two spellings of that one directory, however high above the selected files
they differ, or of one file under one such parent, would split it in two — repeating
findings, hiding siblings from the guards that group them, and stating one declaration
twice — so selecting both is refused too, decided on the identity of the entries themselves.
A file collision is scoped to one parent, because distinct parents hold distinct directory
entries; under a single unlistable parent the evidence cannot tell one entry spelled twice
from two hard-linked siblings, so that refusal is conservative and stays so. Every refusal
is reported as a selection failure against the target that selected each dropped path, at
that target's argument position, and the path stays out of the selection, which is the whole
scope the write commands may modify. An identity scan that could not read every entry is
not proof and never remaps.

Selection includes tests and files excluded by build constraints. It needs no module, no
repository and no `go list`. Automatic discovery skips hidden and underscore-prefixed
entries, `vendor` and `testdata` directories, generated files and nested modules. A caller
can still name one excluded Go file directly, and explicit selection of generated source
produces a notice.

[Physical paths](../internal/paths/paths.go) are shared by selection, loading and writeback.
Resolution accepts operating-system aliases above the base, such as the macOS `/tmp` alias.
At or below the base it skips symbolic links, including symlinked directories, and checks
each component before moving to the next, even before a `..`. A path like `main.go/` cannot
select a regular file. A recursive pattern cannot start at the filesystem root, including a
path that resolves to that root.

A path can still change after resolution. See the
[writeback checks](#atomic-writeback-and-conflict-detection) for the remaining risks.

**`source.Load`** ([source.go](../internal/source/source.go)) accepts the absolute physical
paths selection produces. It never establishes a resolution base from an unvalidated target,
so a relative, non-canonical or symbolic-link-traversing path is reported rather than
resolved against a guessed base. Loading preserves file bytes exactly and never normalizes,
reformats, parses or executes source.

## Syntax discovery and source positions

**`syntax.Discover`** ([syntax.go](../internal/syntax/syntax.go)) parses each loaded snapshot
with `go/parser` and walks the tree once, recording what the source contains and where. It
uses only `go/parser`, `go/ast` and `go/token`, parses the bytes `internal/source` already
loaded, and never reopens a file, invokes the Go command or executes analyzed code.

- **Structure.** Each declaration, closure, statement and tracked expression
  records its parent, enclosing function and physical range. This keeps work
  inside a closure separate from the surrounding function.
- **Positions.** Ranges are half-open byte offsets starting at zero. Lines and
  columns start at one, with columns in UTF-8 bytes. Unadjusted `token.File`
  positions ignore `//line` remapping. Unavailable ranges stay invalid.
- **Recovery.** After a parse error, `File.Complete` is false. `File.Diagnostics`
  records problems with physical locations where available. Recovered nodes
  cannot authorize a write. Processing continues with other files.
- **Freshness.** `File.MatchesSnapshot` checks the SHA-256 digest of the bytes
  that produced the tree. A matching path alone cannot establish freshness.

Syntax discovery records calls. The type checker distinguishes functions,
conversions and built-ins, including shadowed names such as `len` or `append`.

### Selected files and predeclared names

The default [budget check](check.md#when-selected-files-disagree-about-a-type) compares the predeclared names
a declaration reaches across selected files after single-file analysis. A package-level declaration in one
file hides the universe object of that name for the whole package, whether it is a type such as `int`, one
of the two Boolean constants such as `true`, the counter `iota`, the zero value `nil`, or a function such as
`len`. A hidden name changes the value a proof reads rather than the cost of a global's initialization: a
hidden type, function or zero value can give a mutable global an inferred type the selected file never saw.
The check withholds affected bounds before comparing them with the budget, naming the kind each hidden name
is. It never loads extra files or changes the underlying analysis reports. A reference is followed by object
identity: a method reached through an instantiated generic type, a bound method value or a method expression
resolves to an instantiated method object, so the trace recovers the declaration it came from with `Func.Origin`
instead of losing the edge, and an unrelated method keeps its own declaration.

### Package type evidence

For [`--package`](cli.md#package-analysis), the [loader](../internal/packageinput/load.go)
groups active non-test source in one directory. It passes the same bytes to `go/build`
for build constraints and to syntax discovery. The CLI separates context from selected
declarations. Neither editing command uses this loader.

The internal [package analyzer](../internal/analysis/package.go) accepts a selection from
`syntax.DiscoverTogether`. A shared file set gives every tree distinct positions. It checks
one package in path order and returns reports in the caller's order. Each file owns its
diagnostics. That matters when two files hold a declaration at the same byte offset or a
line directive assigns a different filename.

Each affected file indexes a sorted copy of its diagnostic offsets. A binary search
checks whether an error falls within a node's half-open byte range. Unrelated
declarations keep their results, and diagnostics retain their original order.
If the checker cannot locate an error, GoBigO withholds bounds across the checked set.

A redeclared name still leaves go/types holding a usable object for it. A recovered
type, count or storage alone therefore cannot show the declaration was sound.

GoBigO marks three sets. It marks the type specs and constant declarations a
diagnostic reaches, and the declared variables a hard diagnostic reaches at the name's
own site, struct fields included. The soft unused-variable report states no identity
failure, so it marks nothing.

It then closes those three sets over every declaration that reads a faulty one, in any
file and inside any function body, before any leaf, method or scan index is built.
Every proof reads the closed indexes, and a clean check leaves them empty.

One graph carries the three kinds, keyed by the checker's own objects and never by
spelling. An edge runs from an object a spec reads to the object that spec declares.
The closure follows those edges and nothing else.

A type reads whatever its right-hand side names. A constant states its count over its
explicit type and value expressions, and an implicit repetition inherits the type that
travels with its value list. An inferred variable takes its width from the one value
its name maps to by position, and one value feeding several names gives every name the
same dependency. A variable that states its type states its width itself and takes
nothing from its initializer, but its own stated type still fixes its width, so a
rejected type refuses it.

The walk stops at a struct body. A field naming a faulty type marks no edge, so one
faulty field taints no other field and the struct stays usable for the declarations
whose proofs read sound fields of it. A problem the checker reports inside the struct
spec still marks that struct.

Outputs group by the declaration expression, so an implicit repetition walks its
inherited expression once. An expression that reads R objects and declares M of them
costs R + M edges and not R × M, and each expression is spent once.

The worklist visits each object once, so a chain alternating between the kinds settles
and a cyclic declaration cannot loop.

When two files declare `Passes`, `go/types` may still supply a value. GoBigO rejects that
count and any count derived from it, whether through a constant, a type, a variable or
a chain alternating between the kinds, across files. A separate local `Passes` keeps its
own proof.

Before classifying callers, each file contributes [scalar leaves](analysis/functions.md#one-call-one-leaf)
and [proven slice scans](analysis/functions.md#returning-the-result-of-a-slice-scan) to separate
indexes. Both use the function object the checker resolved, and each helper is checked in
its own file. A caller can use a sibling definition, but a local variable with the same
name cannot inherit its proof. Neither index follows a chain of calls.

The same pass also records free functions on a chain of [unsigned word
transforms](analysis/functions.md#one-call-one-word-transform), a third index keyed the
same way. Unlike the leaf and scan indexes, this chain follows a chain of calls: one
chain is shared by the selection, every file registers its candidates before any proof
starts, each declaration settles lazily and at most once, and a chain that reaches a
declaration whose proof is already running stays unknown, so a cycle never proves
itself. A declaration keeps the bound its own rules give it, and no storage measure is
stated.

Imports remain unloaded. The caller chooses which snapshots belong together.
Single-file analysis and annotation continue to use the original file alone.

The loader's output is also the trust input.
[`AnalyzeDirectory`](../internal/analysis/directory.go) checks the loaded set and
verifies through [`Intact`](../internal/packageinput/load.go) that the caller still
holds exactly the ordered set the loader returned, so a fabricated, truncated or
substituted selection settles nothing. Within an intact set, a supported conditional
`Θ(1)` whose only remaining assumption is a settled shadow becomes established with the
active-set evidence in place of it. A type gap, an active `import "C"`, a dot import,
an import aliased `nil` or a declaration binding the name `nil` refuses the settlement.
The `len` and `cap` shadow assumptions settle only when the checked set keeps those
names free of an explicit import alias and of any declaration binding them; such a
binding refuses its own name's settlement alone and never the nil one, and a struct
field or a method never binds a name for value references. The predeclared fixed-width
scalar conversion keys and the two selection built-ins carry that same per-name gate:
one key per type name go/types resolves in its own Universe scope, so a conversion to a
non-scalar such as `string` keeps its assumption, and one key each for `min` and `max`,
which the checker resolves to the same predeclared built-in objects. A bound that keeps
other assumptions, such as the map entry count, stays conditional, and a shadowed name
may leave the proof absent rather than conditional.
After all files contribute their diagnostics, the
[straight-line range proof](analysis/loops.md#converting-scalar-elements)
uses the same shadow evidence as the final reports. It checks copies of the
conversion and statement bounds, leaving cached assumptions intact for other rules.
The conversion rule reads the same evidence for its own step when it composes a
growing operand: a conditional growing bound is not the shape the settlement
promotes, so the intact set discharges that one type key at the composition and
the settled evidence travels with the conversion, while a constant conversion
keeps the assumption and the settlement that replaces it. The operand keeps
whatever premises it arrived with, so a `len` the operand rests on stays a
residual however clean the directory is.
The claim covers the active non-test files the loader selected, not compiler-generated
files. `AnalyzePackage` keeps the unchecked-sibling wording, because its caller may
supply an arbitrary subset.

## How analysis builds a report

[`analysis.Analyze`](../internal/analysis/analyzer.go) requires a complete parse,
a file root and token positions. It collects type evidence, indexes eligible helpers
and [walks the tree](../internal/analysis/decls.go) in discovery order. Each result
identifies the original syntax node. Rules may inspect a subtree before the walk
reaches it, so the analyzer caches statement and expression results.

Whole-body rules can establish bounds for loops, recursion and other
[recognized patterns](analysis.md#the-supported-rules). The analyzer checks
logical storage separately. A closure has its own invocation scope.

A supported bound records its growth, expression, dimensions, certainty,
evidence and assumptions. Missing evidence leaves the bound unknown. A
[range search](analysis/search.md#first-match-with-range) can have two established
cases even when its single invocation bound is unknown. The
[budget policy](check.md) requires one established time bound for the
work it assesses.

### One semantic premise per declaration

Every declaration proof reads one shared statement of semantic validity at the
declaration's own record, and every index that publishes evidence for another
declaration reads the same statement before it grants one: the
[method slot index](analysis/functions.md#forwarding-to-a-proved-method), the
scalar leaf index, the scan helper index, the normalization helper index, and the
word, table and wrapper chains, which settle a candidate when the first call needs one. A
declaration that fails the premise earns no bound and no record beside it, so it
keeps no case bound and no storage record for evidence its bound cannot rest on,
and no proof it makes hands a caller a local bound either.

Two facts make the premise up. A diagnostic the checker reports inside the
declaration refuses it, and a declaration that reads a name, a count or a storage
the closed [broken-name index](#package-type-evidence) reaches — in a receiver, a
parameter, a result or the body — states that it rests on something the checker
rejected. `go/types` holds a usable object for both, so a whole-body proof over
either would claim a bound for a declaration the source does not settle. One walk
over the declaration's own syntax settles both facts once per declaration, and
several rules and helper indexes read the memoized verdict.

Method identity is a third fact and stays with the slot index. A name the source
declares over one receiver's type more than once answers to no one method, so
both claimants stay unknown in every physical file order and no proof rests on the
copy the checker happened to reach first.

The premise states validity, never eligibility. A declaration that passes it can
still meet an unsupported rule shape and be refused for that reason alone, and its
reason keeps naming the shape that failed rather than the premise. A refusal
reaches only the declarations that read the faulty object, so a healthy peer keeps
its bound: a pointer getter over a sound field stays proved beside a sibling field
the source declares twice over, while a declaration that reads the rejected name
itself does not. A field declared twice faults that field, and the rules that read
a struct's layout, copy it or store into it keep the refusals of their own.

### Conservative constant-time analysis

The fallback can establish constant time only when every statement has
constant cost. It combines assumptions, checks both sides of assignments
and verifies result types. An unsupported child prevents any conclusion for
the whole body, and a growing child prevents the constant one. Individual
statements keep their own costs, and a straight line whose one growing part
states the bound that part earned rather than losing it.

For example, Go skips the second comparison below when `x < lo`. GoBigO
checks both operands of `&&` and `||`. Both comparisons here take constant
time, while `true || slow()` stays unknown if the cost of `slow` is unknown.

```go
// InRange reports whether x lies in [lo, hi).
func InRange(x, lo, hi int) bool {
    return x >= lo && x < hi
}
```

The checker resolves `len` and `cap` in the files it receives. Bounds that
depend on those built-ins remain conditional because unchecked files could
shadow them. Each unloaded import is recorded as a limitation.

## Proposed analysis direction

The [planned milestones](concept.md#planned-milestones) build on this direction.
The sections above state what the current revision does. Everything here is
guidance for the planned work, and the [demonstrated
findings](concept.md#demonstrated-findings-at-340db10) hold the observations
behind it.

### Semantic validity as one premise

[One premise](#one-semantic-premise-per-declaration) now stands at every
declaration proof and before the helper indexes publish evidence for another
declaration, and it withholds a bound and every record beside it together. What
the direction adds to it is the rest of the identity and value facts: each name a
proof uses resolves to a single object, not only a method name the source declares
twice over, and the shared facts cover source identity and value paths, so a write
invalidates the facts that rested on the old value.

A check that states a proof's own shape or receiver condition stays with the rule
that states it, and the checks that repeat one another are consolidated where they
are equivalent. No single global validity verdict exists, a refusal stays scoped to
the declarations that read the faulty object or the ambiguous name, and no
universal gate rejects unrelated healthy evidence.

### Callable summaries and composition

[Scalar leaves](analysis/functions.md#one-call-one-leaf) and [proven slice
scans](analysis/functions.md#returning-the-result-of-a-slice-scan) each carry
their own callable index and recognition path, while the [forwarding
rule](analysis/functions.md#forwarding-to-a-proved-method) reads the shared
method-slot index. The analyzer caches statement and expression results, and
the word-transform chain settles each declaration lazily and at most once. The
direction generalizes that caching into a reusable summary per callable. It
records growth, actual and formal dimensions, the receiver, argument and result
evaluation, effects, assumptions and the termination argument. At a call site,
the caller's actual input quantities substitute for the formal dimensions. The
call charges receiver and argument evaluation, the invocation, the callee's work
and the handling of the result once each. Termination is proved separately.
Effects apply by invalidating the affected facts. Residual assumptions and the
derivation carry to the existing consumers of the bound. Proof checking itself
adds no execution cost.

Composition covers reachable sequences, alternative paths and repetition,
retains the distinction between local and cumulative work, the feasible cases
and storage lifetimes, and composes through the existing indexes rather than a
new engine. Ambiguous or dynamic dispatch and cycles without a termination
argument stay refused, proved recursion stays proved, the mathematically
necessary specialized proofs stay, and an honest unknown remains wherever the
evidence cannot support a bound. A specialized path retires only on demonstrated
equivalence, per the [replacement process](development.md#retire-and-consolidate).

The first increment of that direction is one shared straight-line combination,
not a summary per callable yet. It states the cost of an assignment, a short
declaration, a `var` declaration, a return, one fixed-width arithmetic step,
the eager fixed-width scalar unary step and comparison, and one fixed-width
scalar conversion step from the costs of the parts it evaluates, and each of
those reads it instead of deciding on its own what a proved part contributes. Two call routes feed it
and neither duplicates it. A call of a [proven slice
scan](analysis/functions.md#returning-the-result-of-a-slice-scan) helper reads
the same [scan helper index](#package-type-evidence) the specialized forwarding
rule reads and states the bound that rule states, in the caller's own size, over
the caller's own parameter that nothing in the body rewrites; a call of a
[scalar leaf](analysis/functions.md#one-call-one-leaf) composes its arguments
through the combination, so an argument that grows makes the call grow with it.
Either way the traversal is charged once at the call that performs it, and a
later read of the local holding the result stays constant.

One derivation settles that call. The plain whole-body forward, the repeated
scan's addend and this composition read one premise: a helper the scan helper
index proves, called over a plain `[]int` parameter of the caller's own free
declaration that nothing in the body rewrites. That premise settles the spelling
too — a proved helper named `len` still forwards by the checker's object identity
and publishes the established linear bound at declaration, return and call —
while only the ordinary call dispatch reads the built-in first, so a shadowed
local, `k := len(n)`, stays unknown. Beyond the premise each route adds the shape
its own body needs: the repeated scan's fixed count, zeroed accumulator and
returned local, the composition's own input sizes.

The combination states the sizes the growing parts add up to, and at most two of
them. Each size carries the `*types.Var` whose length it counts beside the
dimension it renders in, so two parts state one size only when they name the
same parameter object: one object read by two parts adds no second term, and two
parameters that share a symbol stay two sizes. The checker object decides
identity. Printed symbols do not. A third distinct size refuses the whole rather
than stating two of the three. A body holding a loop states no bound here, which
stays the loop rules' decision. It also refuses a growing claim over an operation
that may not run to completion, because a bound states work every invocation pays
for and a
division that may divide by zero, a shift whose count may be negative, an index
outside the storage it reads or an access through a nil pointer finish no such
work. The premise is consulted only where a part grows, so constant work keeps
the per-execution wording it always had. No specialized forwarding path was
retired, and the substitution of actual for formal dimensions and the effects and
termination records above are still ahead.

The second increment is the first reusable callable summary, the wrapper chain.
A [free-function wrapper](analysis/functions.md#one-call-one-wrapper) is a
declaration the ordinary rules already bound whose straight-line body makes no
call but one to a scalar leaf, a scalar value-receiver method leaf, a plain scan
helper, another proved wrapper, a checked fixed-width scalar conversion or the
predeclared `len` or `cap`, assigns only to its
own locals or to the blank identifier, references no package variable directly and
reaches its own end. A conversion names a type and dispatches nothing, so the gate
admits it by the checker's own identity and the shared conversion validation, while
the enclosing walk still inspects every operand and the completion, broken-name and
whole-declaration checks apply as they do to every candidate; a conversion-only body
is a wrapper like any other. A method leaf is read the one way
the method rule reads it, through
the checker's own selection and the shared slot index, so a name the
source declares twice over, a pointer or interface receiver and a method that is no
leaf each stay refused. The chain settles each candidate lazily and at most once, by
checker object, over the whole selection, and a call reads the bound that declaration
already states instead of re-deriving it: the invocation and the fixed-width result
each add a constant, and a growing actual is charged at its own cost rather than as a
constant. A precondition the declaration's own bound carries — a length or capacity
read no unchecked file can settle, a map's entry count — rides onto the call
unchanged. That gate reads the body's own shape and no effect of the calls it holds: a
proved scan a wrapper calls may read or write the elements of a slice it is handed, and
only the length a caller's size is stated over is preserved by handing a descriptor
over. The whole-declaration verdict is memoized per declaration, so the
chain and the walk over the tree read one derivation of it either way round.
A wrapper whose own work grows states the caller's own size, and only
over the actual that stands in the position of the parameter that size belongs
to, when that actual denotes, by the checker's own object, an unchanged plain
`[]int` parameter of the declaration that holds the call. Every other argument
is charged once where the call evaluates it, and the call is the one
straight-line sum those parts add up to.

The chain adds no recognition engine and retires no path. The leaf, method,
word-transform, table and forwarded-scan rules keep their own indexes, wording and
evidence, and a wrapper's own declaration keeps publishing the bound it already
earned. A cycle is refused by the chain's own in-progress record rather than by a
termination argument, a call through an interface names no declaration to settle,
and a body that stores through a shape that is not its own local or the blank identifier,
names a package variable or returns before its last statement or may not reach its own end
states no bound a caller may charge,
however constant the declaration's own classification looks. The substitution of
actual for formal dimensions is carried only where a wrapper's size is the length
of one such parameter, and then only through the actual that stands in that
parameter's own position.

### Callable costs, completion and effects

M37 landed this mechanism and closed its engineering review at `e18897a`; the
owner review is pending and it carries no owner acceptance, integration,
readiness or release claim. The
[reconciliation](concept.md#post-m36-reconciliation-of-2027-01-01) holds the
order it belongs to and the pinned evidence behind it.

The new route serves guarded free functions only. It reuses the wrapper chain's
`wrapperCandidate`, keyed by the checker's own object across files, and settles
one lazy `guardedAdmission` per candidate. That record holds the eligibility, the
evidence the active directory's settlement appended to the callee's bound and two
separate safety facts, `completes` and `keepsStoresLocal`, and it holds no cost of
its own: the bound stays the ordinary whole-declaration record's, so cost,
completion and effects are separate facts instead of one eligibility gate.
Admission requires the shared statement of semantic validity, the guard's start
plus sound named scalar or string parameters and an unnamed scalar result, and a
narrower body dependency gate in `guardedAdmissionFor` rather than in
`declarationClass`: the callee's body may hold no call but an existing scalar
leaf, a proved table read, the built-in `len` or `cap` and a fixed-width scalar
conversion. Only after that gate does the route read the ordinary memoized
`declarationClass`, whose whole-declaration bound must be a supported
unconditional Θ(1). The settled copy carries no residual assumption, so a call
takes nothing of the callee's own and carries only the assumptions its own
arguments state. `handedCallForm` shares the wrappers' invocation checks and
argument handling, and `provedConstantCalleeCall` charges each actual evaluation
once, including an actual whose cost grows. A trap in an actual, or a callee
whose body divides by zero, can still prevent a later scan, so cost establishes no
completion, no absence of mutation and no reachability. The growing straight-line
composition and the direct slice range
each require that safety and never derive completion or effects from cost, and a
loop needs its own progress argument and one independently safe scalar actual per
guarded call. See
[one call, one established constant callee](analysis/functions.md#one-call-one-established-constant-callee)
and [calling a guarded function from a range body](analysis/loops.md#calling-a-guarded-function-from-a-range-body).

Every proof states the premises it requires, which of them the evidence has
discharged and which stay residual, and a residual premise rides onto the bound
and onto each consumer of it. Discharged facts are shared across the proofs that
already exist and across unrelated shapes that satisfy the same premise, so one
settlement serves several callers instead of being re-derived per shape. The
mechanism reuses the typed declaration cache, the shared statement of semantic
validity and the chain's own cycle safeguards, and it shares evidence with the
loop rules, so composition keeps reading loop results from them and a body that
holds a loop stays their decision. It adds no second evaluator, no rewrite of the
existing rules, no broad imports and no speculative framework, and the
specialized math proofs and the existing protections stay where their termination
and case premises differ.

Methods, the mathematical rules, the wider eligibility and the `composeScanSum`
special handling stay preserved until equivalence is shown. Typed size identity
landed with the two-size composition, which retains independent terms and
invalidates stale ones: a size carries the `*types.Var` whose length it counts
beside the dimension it renders in, so each distinct length contributes one term,
even when two scans traverse the same parameter, and the existing whole-body
rewrite and address gates withdraw the facts that rested on a descriptor a store,
a swap or an address has reached, however late in the body that escape sits. That
is no general alias engine, it claims nothing over
the elements and it retires no rule. The
[M38 trial](concept.md#m38--complexity-change-detection) compares
established invocation times internally. The [M38.1](concept.md#m381--composable-paths-and-cases)
case composition now reaches the two pinned `jsonparser` paths, where typed pure
literal guards over all 256 byte outcomes state a tight Θ(1) best and Θ(1 + n)
worst in bytes for each named scan, and the single bound stays unknown when both
cases are proved. The composition of case evidence beyond those families remains
open.
The eligibility and guard checks the scalar leaf, the wrapper chain and the scan
proofs repeat, and
the `composeScanSum` special handling that sums a scan's addends, remain
candidates to simplify or retire. The `composeScanSum` special handling retires
only after all controls hold, and each candidate retires only on the equivalence
evidence the [replacement process](development.md#retire-and-consolidate)
requires, over its own fixtures, its near misses and at least one previously
unseen combination. Analysis stays deterministic, local and offline with explicit
assumptions and honest unknowns, and every public contract stands.

### Value relationships and materialization

The direction makes lengths, capacities, offsets, provenance and rooted access
paths explicit relationships, with aliasing, mutation, copying and
materialization tracked beside hidden operand work, integer boundaries and
empty-input behavior. Additional peak, output and cumulative logical storage
stay distinct measures with their lifetimes, and no claim states physical
allocation. The existing transfer and clone proofs and their conditions stay,
and shadowed built-ins remain conservative controls. The clone proof now reads
the plain-slice family through one recognition — `int`, `byte` and `string`
elements in their own unit, plus a capacity the `make` proves equal to the
length — and the same relationship reaches one direct field of one value as
weaker evidence only, explaining the relation while claiming no bound and no
measure. One further member of that family reads the destination one slot
longer than its source, the single store at that index filling the last slot:
it earns the inclusive Θ(1 + symbol) of those slots over the same size under
one further condition, that the source length is less than `MaxInt` so adding
one cannot overflow, and over a field it stays that same weaker explanation.

### Consolidation and the M36 decision

Every foundation is evaluated on previously unseen combinations before M36
starts, superseded machinery is removed where equivalence is demonstrated, and
the readiness decision or its blockers go to the owner. The work keeps
standalone local operation and every public contract, including
`gobigo.check/v1`, exit codes, annotation ownership and byte-exact removal, and
avoids speculative frameworks, lasting parallel engines, premature SSA and
broad import loading.

## Mapping time results to annotation requests

[`annotationplan.Plan`](../internal/annotationplan/annotationplan.go) returns
requests and the report used to build them. `Provider(detail)` validates the
level once and supplies a callback to `workflow.Annotate`. A missing root,
incomplete parse, invalid level or analysis failure returns an error.
An empty set has a distinct meaning during [refresh](#in-memory-annotation-refresh).

- **Targets.** Functions, methods and other eligible top-level declarations
  get summaries at every level. Imports are excluded to preserve cgo preambles.
  `blocks` adds control structures. `statements`, the default, adds other
  supported statements. Empty detail selects the default. Unknown levels fail.
- **Content.** `expressions` and `educational` expand the content on those same
  targets. Expressions and function literals have no insertion point of their
  own. Each expression contributes a `Subexpression` group to the nearest
  eligible enclosing target. The walk stops at function literals.
- **Limits.** At most eight groups fit on a target. `PlanResult.Omissions`
  records the node, physical position and reason for each omission.
  An affected annotation carries a `Limitations` field even when only requests
  reach the callback. All results remain available in `PlanResult.Report`.
- **Evidence.** `Time` covers one execution or invocation. Searches can show
  separate best and worst cases. Declaration summaries include supported
  storage measures. Unknown control flow does not hide known body costs.

The planner uses `annotate.Serialize` to check representability and choose a
form. Placement safety is decided later, so declined positions remain visible.
See [worked output](annotation-examples.md).

## Annotation ownership and in-memory stripping

**`annotate.Strip`** ([annotate.go](../internal/annotate/annotate.go),
[ownership.go](../internal/annotate/ownership.go)) is the first half of the reversible
engine. It decides which comments GoBigO owns and removes them from a snapshot held in
memory. It never writes to disk, reopens a file or mutates the bytes it was given.

The parser identifies comments. The snapshot supplies the actual bytes.
Only a standalone `//` line with valid grammar can be owned, including an
identical hand-written marker. Inline comments, block comments and text in
strings never qualify. A valid [budget directive](check.md#excluding-expensive-but-necessary-work)
belongs to the developer.

Version 1 has six [line forms](annotations/format.md#22-ownership-grammar-version-1).
Block members require a valid, non-nested block. A declared separator must
be an actual empty line. An unresolved block protects the remaining source.
Near misses produce notices. A malformed region prevents edits to the file.

Removal uses ordered, nonoverlapping half-open ranges in bounds. One forward
copy preserves every other byte. The candidate must parse and preserve
executable tokens, developer comment groups and `Doc` and `Comment` associations.
Incomplete or stale discovery, an unresolved position or a protected header,
directive or cgo preamble can prevent stripping. In that case the original
bytes and reason are returned, even if ownership itself was clear.

## Annotation serialization and in-memory insertion

The second half of the engine turns caller-supplied complexity information into owned comment
lines, plans where each one goes and produces the annotated bytes in memory. It covers
[serialization](../internal/annotate/serialize.go),
[placement](../internal/annotate/place.go),
[protection](../internal/annotate/protection.go) and
[insertion](../internal/annotate/insert.go).

**Serialization.** Nothing here parses a bound, computes a complexity class or type checks.
Serialization renders the supplied values verbatim into the version-1 grammar and reuses the
canonical field vocabulary and line forms the ownership validator reads, so a serialized
annotation and its validation can never disagree. Fields go out in canonical order regardless
of supply order, and the grammar refuses any value or label it does not accept.

**Placement is conservative.** Each request resolves against the snapshot's bytes and its
discovery result, in physical byte offsets only.

- A declaration receives an expanded summary separated from it by a generated blank line, so
  the summary never becomes the declaration's documentation.
- A statement receives a compact line or a block at its own indentation.
- Insertion happens only at standalone physical-line boundaries.
- The planner applies the exclusions of specification section 5.3.
- A request whose only candidate position is unsafe is skipped rather than forced.

**Insertion keeps `gofmt` stable.** Originally `gofmt`-clean source stays `gofmt`-clean. The
planner refuses the two positions that break that rather than reformatting, one insertion
inside a run of `gofmt`-aligned trailing comments and one separated declaration summary
against a preceding top-level declaration. A final formatter-based safeguard then refuses a
candidate the formatter would change. Source bytes are never replaced by formatter output,
and stability is verified against the project's `gofmt -s` convention, which
`make fmt-check` enforces.

**Insertion is validated before it is returned.** The annotated bytes come from one forward
copy, so every original byte outside a generated insertion survives verbatim. The candidate
must parse, hold an executable token stream equivalent to the original, preserve every
comment association, keep protected directives and build constraints intact, hold only
well-formed owned annotations and strip back to the original bytes exactly. A candidate
failing any check is refused and the original bytes are returned.

Insertion requires an annotation-free snapshot. Preserved near misses are
allowed. Existing owned units must first pass through the removal path.
See the [byte-for-byte round trip](annotations/examples.md#71-round-trip-before-annotated-stripped).

## In-memory annotation refresh

**`annotate.Refresh`** ([refresh.go](../internal/annotate/refresh.go)) composes the earlier
components into the refresh lifecycle of [specification section 4.4](annotations/lifecycle.md#44-refresh-lifecycle).
Annotating a file that
may already carry annotations replaces them rather than appending.

The engine strips owned units in memory and discovers syntax again. Each request must target
a node from that new tree. Stale values are replaced, duplicates collapse, and annotations
for deleted targets are dropped without matching old positions to new ones.

A missing provider or provider error, an invalid original or clean parse,
stale discovery, a refused strip or a failed candidate check leaves the entire
original intact. A refusal reports no applied placements.

| Requests | Result |
| --- | --- |
| Explicitly empty | Use the clean source. |
| Nonempty but none can be placed | Keep the original and report skips. |
| Some can be placed | Apply the safe placements and report skipped requests. |
| Candidate equals the original | Report no change and leave the file alone. |

The formatter checks both the original and the stripped snapshot. If either
is already stable, the candidate must be stable too. This matters when
removing a marker joins previously separate groups of aligned comments.
The formatter never supplies replacement source.

## Unified previews

**`preview.Unified`** ([preview.go](../internal/preview/preview.go), [diff.go](../internal/preview/diff.go)) renders
the diff the dry-run previews print, so `annotate` and `strip` share one presentation. It reads and writes nothing,
runs no external tool, and never modifies its inputs. Identical bytes return no output, the same condition
as [specification section 4.4](annotations/lifecycle.md#44-refresh-lifecycle) step 6 performing no write.

**Deterministic.** No timestamps, colors, locale or randomness. A hunk carries three lines of
context, overlapping context windows merge into one, and a run of changes reports its
deletions before its additions.

**Line fidelity.** Line endings of every style, a byte-order mark, blank lines, Unicode text
and a missing final newline pass through unchanged, and the missing newline is reported with
the conventional marker line. Lines are found by scanning, so no line has a length limit.

**A path cannot forge a header.** The header holds the `a/` or `b/` prefix with the
caller-supplied display path. Git quotes such a path C-style whenever any byte of it is a
control character, a double quote or a backslash, and the header does the same, so no
caller-supplied byte can end a header line or start a second one.

**Matching lines.** The common head and tail are taken directly and a small differing core
is matched exactly. A larger one is split at runs of lines that occur once on both sides,
and a run repeated on either side is never offered as an anchor. Table-size and total-work
caps bound memory and work. Every layer produces a valid patch, though none promises the
shortest.

See a [complete preview](annotation-examples.md#linear-traversal).
The [workflow](#annotation-and-strip-orchestration) chooses the bytes and the
CLI sends the patch to stdout.

## Atomic writeback and conflict detection

**`writeback.Replace`** ([writeback.go](../internal/writeback/writeback.go)) publishes already-prepared bytes over
one selected file. [Eligibility](../internal/writeback/eligibility.go) decides whether the target may be written,
[staging](../internal/writeback/stage.go) writes the temporary file and
[publication](../internal/writeback/publish.go) renames it over the target.

**An unchanged file is skipped.** When the file still holds the analyzed bytes and the
candidate equals them, nothing happens and the result reports no change. The directory entry,
modification time and permission bits are kept
([specification section 4.4](annotations/lifecycle.md#44-refresh-lifecycle) step 6).

**Eligibility.** The target must be an existing, writable regular file at the absolute,
canonical, physical path `internal/paths` documents. Symbolic links, directories, FIFOs,
missing files and unwritable targets are refused.

**One atomic swap.** The final bytes go to a temporary file in the target's directory, created
exclusively under a private random name and carrying the target's permission bits, then are
renamed over the target in a single step. The target is never truncated, a missing target is
never created and no intermediate source reaches disk (specification test REF-5).

**Identity and conflict checks.** Before publication the physical path is rechecked and the
target and its parent directory compared with their recorded identities, with open handles
holding the original inode numbers in use. A content mismatch with the analyzed bytes stops
publication with `ErrConflict`, even when the size and modification time still match.

**Hard links.** A rename replaces one directory entry, so a target with more than one name
reports `HardLinked` and its other names retain the original contents (specification section
4.9, test FAIL-4).

**Residual risks.** The check runs at write time and holds no lock. The snapshot records bytes
and a path, so a substitution made before the call that placed the analyzed bytes elsewhere is
indistinguishable. Another process can change the path or its contents between the final
checks and the rename. There is no cross-process locking and no durability claim beyond the
atomicity of the rename. Platform support is macOS and Linux, where `os.Root` anchors
directory-relative operations. `Replace` refuses elsewhere.

## Annotation and strip orchestration

**`workflow.Annotate`** and **`workflow.Strip`** ([workflow.go](../internal/workflow/workflow.go)) run one operation
over the files target selection produced and return a `Report` ([report.go](../internal/workflow/report.go)). The
package composes the components and adds no rule of its own. Every classification comes from a typed result field.

Selection runs once. `Annotate` needs a request provider and rejects a nil
provider before reading files. `Strip` requires no analysis. For each file,
the workflow chooses one action from the validated result.

- Unchanged bytes need no preview or publication.
- A dry run builds a diff in memory. A write run passes the final bytes to
  `writeback.Replace`.
- A malformed annotation or protected region produces a file skip. A declined
  placement leaves other safe placements eligible.
- A load, parse, provider, planning, validation or publication failure sets
  `Report.Failed()`. Non-notice diagnostics also fail the run. Use `errors.Is`
  with `writeback.ErrConflict` to identify conflicts.

Failure never rolls back earlier writes or blocks later files. The report
retains display paths, statuses, ownership and parse findings, placement
skips, hard-link warnings, line-count changes and preview diffs. It retains
no whole syntax trees or original snapshots. Placement lines refer to the
clean tree, so they can differ from the line numbers on disk.

## Budget checks and exemptions

`gobigo check` reuses selection, loading, discovery and analysis, then evaluates the budget and renders the result.

- **`exemption.Recognize`** ([exemption.go](../internal/exemption/exemption.go)) resolves each
  `//gobigo:skip-check <reason>` directive against the comments the parser retained and the
  snapshot's own bytes. It reports the syntax the directive excludes or the reason it is not
  a directive. A malformed directive-shaped comment is reported rather than dropped, and no
  bound is inferred from an exclusion. [check.md](check.md#excluding-expensive-but-necessary-work)
  holds the grammar and its granularities.
- **`complexityqa`** ([complexityqa.go](../internal/complexityqa/complexityqa.go)) evaluates the
  established facts against one explicitly selected budget as a pure function of its inputs.
  It reads typed growth classes, expressions and dimensions rather than the prose of a bound,
  so a declaration with no evidence is not a constant because its reason sounded like one.
- **[`checkreport`](../internal/checkreport/checkreport.go)** maps a completed summary and its
  file metadata to the [versioned JSON contract](check.md#json-reports). Both output formats
  use the same evaluation, and the CLI checks for failures before emitting a JSON document.

`compare` takes a separate read-only path. The [decoder](../internal/checkreport/read.go)
checks the schema, validates each bound through the same typed budget rules and checks
the aggregate counts. The [comparison](../internal/checkreport/compare.go) indexes
each side by file and receiver-qualified name and sorts only changed or ambiguous
entries. It never opens a path taken from the report.

[`CompareGrowth`](../internal/checkreport/growth.go) is an internal trial used by
tests. It reuses the declaration index and the decoder's `analysis.Bound`. The
decoder checks expressions and verdicts for consistency. Only typed growth and
corresponding dimensions determine the order, and each charged dimension must
state the one unit its position's parameter type carries: a validated byte length
over a string, the exact slice length over a slice, or a nonnegative or clamped
integer unit over an integer. The order follows only once those unit pairings,
the source checks and the [review premises](concept.md#m38--complexity-change-detection) hold.
Invalid reports return errors. Insufficient evidence yields a reason for
abstaining. No CLI command uses the trial.

An excluded declaration is reported separately. A statement exclusion limits evaluation
to the remaining direct statements and marks coverage as partial. Neither exclusion
establishes the cost of the omitted work.

The [CLI](../cmd/gobigo/check.go) returns `1` on an operational failure, including an
unreadable file, an incomplete parse or a malformed directive. Otherwise a proven violation
takes precedence over gaps and returns `2`. Without a violation, missing evidence, a
type-checking gap, no selected budget or no assessed work makes the run inconclusive
(`3`). A pass (`0`) requires a selected budget and proven compliance for all assessed work.
See [budget checks](check.md) for the reporting rules.

## Terminal rendering

**[internal/report](../internal/report/report.go)** owns presentation only. It handles display paths,
bound rendering, control-character escaping and text wrapping. An unsupported bound renders as
unknown and never as a constant. It reads nothing: a display path is rendered from the base the
caller supplies and the path the caller has already settled.
