# GoBigO

**Understand complexity. One statement at a time.**

[![CI](https://github.com/hirebrianm/gobigo/actions/workflows/ci.yml/badge.svg)](https://github.com/hirebrianm/gobigo/actions/workflows/ci.yml)

GoBigO is a Go-native static analysis and educational tool designed to reveal, explain, and annotate the algorithmic
complexity of Go source code. It aims to show not only how an entire function scales, but how individual
declarations, expressions, function calls, branches, and loops contribute to that result.

Its goal is to make complexity analysis a practical part of writing, reviewing, and understanding real Go programs.

> **Project status:** Milestone M1.3C.2. The Go module, a CLI skeleton (`help` and `version`), the local QA workflow,
> continuous integration, the source annotation specification ([docs/annotations.md](docs/annotations.md), design
> only), deterministic target selection with read-only source loading, syntactic discovery of Go source with physical
> source positions, annotation ownership discovery with in-memory stripping, annotation serialization with
> conservative placement and in-memory insertion, the in-memory annotation refresh lifecycle, and the shared atomic
> write path with conflict detection are implemented.
> Selection, loading, discovery, ownership, serialization, insertion, refresh, and writeback live in the internal
> packages `internal/targets`, `internal/source`, `internal/syntax`, `internal/annotate`, and `internal/writeback`; no
> public command uses them yet, there is no public refresh command, and no user-facing command writes to a source
> file. The analyzer and the analysis commands are not yet implemented, so complexity values are supplied by the
> caller rather than calculated. The examples and commands describe the intended behavior, not currently available
> functionality. See [Building and running the CLI](#building-and-running-the-cli) for what works today.

## Motivation

Knowing that an algorithm is O(n²) is useful. Understanding exactly which operations produce that bound, why they do
so, and whether a different approach would improve it is considerably more useful.

GoBigO is intended to help developers:

- Understand time and space complexity directly in their own source code.
- See how individual operations compose into block, function, and package-level analysis.
- Distinguish local operation costs from costs accumulated across repeated execution.
- Recognize auxiliary memory, output storage, allocation growth, and time-space trade-offs.
- Evaluate potential optimizations without automatically rewriting working code.
- Learn to reason about algorithms through transparent, evidence-based explanations.

## Example

Consider the following function, which counts pairs of equal integers. The proposed annotation mode makes the
analysis visible alongside the original implementation. Every generated line carries its own `gobigo` ownership
marker, so a comment a human adds inside a block is detectable rather than silently absorbed; the format is
specified in [docs/annotations.md](docs/annotations.md).

```go
// gobigo:begin
// gobigo| Function: CountEqualPairs
// gobigo| Input size: n = len(values)
// gobigo| Time (best): Θ(n²)
// gobigo| Time (worst): Θ(n²)
// gobigo| Additional space: Θ(1)
// gobigo| Output space: Θ(1)
// gobigo| Total space: Θ(n) (counting logical input storage)
// gobigo| Assumptions: fixed-width integers; uniform hashing cost model.
// gobigo| Reason: the loops examine n(n-1)/2 pairs.
// gobigo| Improvement: a frequency map can count pairs in expected O(n)
// gobigo+ time under the stated cost model, using O(n) auxiliary space.
// gobigo:end:sep

// CountEqualPairs counts unordered pairs of equal values.
func CountEqualPairs(values []int) int {
    // gobigo Time: Θ(1) | Additional space: Θ(1)
    n := len(values)

    // gobigo Time: Θ(1) | Additional space: Θ(1)
    count := 0

    // gobigo Time: Θ(n²) | Iterations: n (total)
    for i := 0; i < n; i++ {
        // gobigo Time: Θ(n-i) | Iterations: n-i-1 (per outer iteration)
        for j := i + 1; j < n; j++ {
            // gobigo Time: Θ(1) | Evaluations: n(n-1)/2 (total)
            if values[i] == values[j] {
                // gobigo Time: Θ(1) | Executions: 0 to n(n-1)/2 (total)
                count++
            }
        }
    }

    // gobigo Time: Θ(1) | Output space: Θ(1)
    return count
}
```

The inner loop executes a decreasing number of times as the outer loop advances. Although it does not perform n
iterations on every pass, the combined number of comparisons grows quadratically:

```text
(n-1) + (n-2) + ... + 1 + 0 = n(n-1)/2 = Θ(n²)
```

That iteration count depends only on `n`. What *is* input-value dependent is the `count++` statement inside the
comparison: it is constant-time when executed, but it runs zero times or once for every pair depending on the
data. The annotation reports the two separately — `Iterations` for the loop, `Executions` for the conditional
statement — because they are different claims.

A frequency-map approach can avoid enumerating the pairs:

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

Under a **uniform hashing cost model**, this has expected O(n) time and O(d) auxiliary space, where d is the
number of distinct input values and d ≤ n. This illustrates the time-space trade-off. It is a cost-model
assumption, not a language guarantee: the Go specification does not promise constant-time map operations, and a
real implementation may degenerate. GoBigO reports map costs as **expected** bounds under the named model,
tagged conditional or estimated rather than established, and never as worst-case bounds — the language
guarantees no worst-case bound for map operations, so none is invented. The model is named in the annotation's
`Assumptions` field.

## Planned capabilities

| Capability | Purpose |
| --- | --- |
| Function and method analysis | Summarize time and space complexity. |
| Statement and expression analysis | Explain the cost of individual operations. |
| Hierarchical analysis | Combine local, inclusive, and cumulative costs. |
| Symbolic input sizes | Preserve independent variables such as n, m, and k. |
| Time analysis | Distinguish best, worst, expected, and amortized costs when justified. |
| Space analysis | Distinguish auxiliary, output, stack, peak, and cumulative allocation costs. |
| Reversible annotations | Insert, refresh, preview, and remove tool-owned comments. |
| Optimization guidance | Explain candidate improvements, prerequisites, and trade-offs. |
| Confidence and evidence | Distinguish established results, conditional bounds, estimates, and unknowns. |
| Reference algorithms | Provide educational examples and regression tests for the analyzer. |
| Complexity QA | Evaluate files and projects against explicit complexity budgets in CI. |

### Planned complexity QA

A future `gobigo check` command will evaluate complexity read-only, for a single file, a package, or a whole project
recursively, and report a deterministic result suitable for CI:

| Outcome | Meaning |
| --- | --- |
| Pass | Every evaluated declaration is within its declared complexity budget. |
| Needs improvement | At least one declaration exceeds its budget. |
| Inconclusive | The analyzer could not establish a bound for some declaration. |

Findings will name the declaration and the budget it failed, so a report is actionable rather than a score. Exit
statuses will distinguish these outcomes, and the command will be usable from the Makefile and from CI like the rest
of the QA workflow.

Two limits are deliberate. A high complexity class is not by itself poor code: an algorithm may be genuinely
necessary, and `check` reports a budget violation, not a quality judgement. And an unknown bound is never a pass —
inconclusive is its own outcome, because treating "could not determine" as success would let the check certify
nothing. GoBigO will not claim algorithmic optimality without evidence.

The initial QA capability is scheduled after the first working analyzer. Explicit budgets, policy configuration, and
complexity regression detection — comparing a revision against an earlier one — will follow incrementally. GoBigO
will eventually evaluate its own source code the same way.

This is roadmap only: `check` is not implemented, and no command in this milestone provides it.

## Proposed command-line interface

The following commands illustrate the planned interface. They are not executable until the corresponding features
are implemented. Only `help` and `version` are implemented today; see
[Building and running the CLI](#building-and-running-the-cli).

```bash
# Analyze individual files or packages without changing files.
gobigo analyze allocator.go
gobigo analyze ./...

# Explain a file in detail.
gobigo explain allocator.go

# Preview source annotations without changing files.
gobigo annotate --dry-run allocator.go

# Annotate a single file, multiple files, a package, or all packages.
gobigo annotate --detail=statements allocator.go
gobigo annotate allocator.go scheduler.go
gobigo annotate ./internal/allocator
gobigo annotate ./...

# Remove only annotations generated by GoBigO.
gobigo strip allocator.go
gobigo strip ./...

# Evaluate complexity read-only against explicit budgets (planned; see
# Planned complexity QA above).
gobigo check allocator.go
gobigo check ./...
```

All source-oriented commands should accept individual Go files, multiple explicit Go files, package directories,
and recursive package patterns. Standalone Go files must be supported without requiring a module or Git repository.
Related source may be loaded for analysis, but annotation and strip operations must only modify selected files.
If full type information cannot be resolved, the analyzer should report supported results and explicit uncertainty.

Planned annotation detail levels:

| Level | Declaration targets | Statement targets |
| --- | --- | --- |
| `summary` | Summary block above each function, method, and other top-level declaration. | None. |
| `blocks` | Summary block. | Compact annotations at control structures. |
| `statements` | Summary block. | Compact annotations at each supported statement. |
| `expressions` | Summary block, plus subexpression fields. | Compact annotations; a statement with subexpression results becomes a block. |
| `educational` | As `expressions`, plus reasoning fields. | As `expressions`, plus reasoning fields. |

Additional capabilities under consideration include machine-readable reports, complexity comparisons between
revisions, editor integrations, complexity regression checks, and interactive exercises. They are not part of the
initial implementation commitment.

## Design principles

**Correctness before coverage.** A justified unknown result is preferable to an incorrect complexity classification.
GoBigO must not infer complexity solely from the presence or nesting depth of loops.

**Explainability.** Results should identify the input-size variables, operation costs, execution frequencies,
assumptions, and aggregation rules that support them.

**Reversible, non-destructive annotations.** Generated comments must be identifiable and removable without deleting
developer comments or changing executable code. Every generated line carries its own ownership marker, so ownership
is decided per line from the comment text alone; a comment a human writes between GoBigO markers is reported and
preserved rather than absorbed, and a blank separator line is removed only when the block's `end:sep` marker
explicitly declares — and the bytes validate — that ownership. A file containing a malformed annotation region is
conservatively skipped for modification. Annotating and stripping an unchanged file must restore its
original bytes exactly.
Inserted comment lines shift the line numbers that follow them, so debugger positions, caller information, and
stack-trace line numbers after an annotation change; the format, its byte-level round-trip model, and its limits are
specified in [docs/annotations.md](docs/annotations.md).

**Deterministic operation.** Identical source, analysis configuration, and tool version should produce identical
results.

**Go-native and local-first.** The core analyzer is intended to use Go's syntax and type-analysis infrastructure
without requiring an external service or an AI model.

**Incremental scope.** Start with a small, verified set of Go constructs. Expand only as correctness tests and
supporting analysis are established.

## Architecture and development

GoBigO will separate source loading, symbolic complexity analysis, and presentation. Its internal analysis model
will represent source locations, operation costs, execution bounds, evidence, and uncertainty. The same model can
drive source annotations, terminal reports, and future integrations.

See the [initial project concept](docs/concept.md) for the proposed analysis semantics, annotation contract,
architecture, and milestone roadmap. The format, ownership model, and safety guarantees for GoBigO-generated
source comments are specified in the [source annotation specification](docs/annotations.md).

Development uses a common local quality-assurance workflow; see [Continuous integration](#continuous-integration)
for the pipelines that run the same validation.

### Source selection and loading

Milestone M1.1 implements deterministic target selection (`internal/targets`), read-only source loading
(`internal/source`), and the physical-path policy they share (`internal/paths`). No public command uses them yet.

Selection accepts single Go files (relative or absolute), directories, recursive patterns (`./...`,
`./internal/...`), and any mix of overlapping targets. Results are deduplicated by normalized absolute physical path
and returned in a stable sorted order, with a diagnostic for every rejected or skipped target. Diagnostics are
reported in target order — the order the targets were given — and, within one target, in directory order. Standalone
Go files work without a module or Git repository; selection and loading never invoke the Go command, resolve
dependencies, or access the network, and they never modify source, module files, or Git metadata.

A target is one of exactly those forms. An empty target, or one carrying `...` anywhere other than the supported
pattern position, is rejected with an actionable diagnostic and selects nothing: a malformed target is never read as
authorization to widen the selection. Recursive selection is never anchored at the filesystem root: `/...` is
rejected at parse time, and root-equivalent spellings (`//...`, `/./...`, or a relative path resolving to the root)
are rejected on the resolved anchor before discovery begins, because expanding them would select the entire tree.

Selection is source-oriented, not build-oriented: it includes test files and files excluded by build constraints,
and it does not reproduce the active build file set of `go list`. Build-context-aware resolution belongs to a later
milestone. Automatic discovery excludes hidden, `_`-prefixed, `vendor`, and `testdata` directories, as well as
hidden and `_`-prefixed `.go` filenames. Files carrying the official generated-source declaration — as recognised by
Go's own `go/ast` — are excluded from automatic discovery but remain valid explicit targets; explicit selection takes
precedence and is reported. Recursive discovery stops at nested module boundaries; explicitly selecting a nested
module directory stays valid.

**Paths and symbolic links.** Every selected path is a *physical* path: absolute, with real directories throughout
and a real file last. A path that reaches its file through a symbolic link is reported and skipped, never silently
canonicalized into a different file, and recursive discovery never descends into a symlinked directory, so a
directory target cannot bypass the policy. The policy applies to the resolution base and everything at or below it.
Components *above* the base are resolved and accepted, which is what makes conventional operating-system path
aliases work: on macOS `/var`, `/tmp`, and `/etc` are symlinks into `/private`, so refusing an aliased ancestor would
make the tool unusable there. A target is then walked component by component, as written, from that base — established
independently of the target — so nothing is cleaned away before it is examined: every `..` steps over the directory it
actually names, a component that is not a directory cannot be descended into (`main.go/` is reported rather than
selecting `main.go`), and a relative target never denotes the base itself.

This policy is static. It describes the file system as it appears at resolution time, and it is not a defense against
a path being replaced between resolution and use. That gap does not matter while GoBigO only reads source, but it
will need closing — by re-validating before any write, and by holding the resolved paths rather than re-resolving
them — before GoBigO modifies source.

Loading accepts the absolute physical paths selection produces and never establishes a resolution base from an
unvalidated target: a relative, non-canonical, or symbolic-link-traversing path is reported rather than resolved
against a guessed base. Loading preserves file bytes exactly — LF, CRLF, and mixed line endings, a UTF-8 BOM, Unicode
text, tabs, and the final-newline state — and never normalizes, reformats, parses, or executes source. The selected
file set is the maximum permitted scope for later **modification**. It is not a limit on read-only analysis: later
milestones may load sibling, imported, and dependency source to resolve types and calls, and doing so never extends
what a command may write.

### Syntax discovery and source positions

Milestone M1.2 implements syntactic discovery (`internal/syntax`). It parses each loaded snapshot with `go/parser`
and walks the resulting syntax tree once, recording what the source contains and where. Discovery uses only the Go
standard library — `go/parser`, `go/ast`, and `go/token` — and parses the bytes `internal/source` already loaded, so
it never reopens a file, never invokes the Go command, never resolves dependencies, and never executes analyzed
code. Standalone Go files work without a module or Git repository.

**What is discovered.** Functions and methods, including value and pointer receivers and generic declarations;
anonymous functions, closures, and nested function literals; package-level and local declarations; assignments, short
variable declarations, increments and decrements; sequential statements; control structures and the expressions in
their headers; labels, `break`, `continue`, `goto`, and `fallthrough`; `go` and `defer` statements; channel sends and
receives; and expressions, including calls, indexing, slicing, selectors, composite literals, type assertions, and
conversions. Each node carries its enclosing function, its parent, and its physical range — enough to tell a statement
inside a nested closure from one in the function that contains it, and to tell package-level initializers from
statements in a body. Comment groups are retained on the file rather than reported as constructs.

**Positions.** Byte offsets are zero-based and ranges are half-open — start inclusive, end exclusive — so a valid
range denotes exactly the bytes the snapshot holds. Lines and columns are one-based, and columns count UTF-8 bytes
rather than runes, matching `go/token`. Every position is taken unadjusted from `token.File`, so a `//line` directive
can never substitute a logical filename or line number for a physical location. Where the syntax tree does not
establish a reliable range, the range reports itself invalid rather than being invented, and callers must not slice
source with it. A file node does not span its snapshot: trailing comments and newlines lie beyond the last
declaration.

**Incomplete source.** Each snapshot is parsed independently. A file that cannot be parsed still contributes what the
parser recovered, its result is explicitly marked incomplete, and every problem is reported with the affected file and
its physical location where one is known. Syntax errors never abort discovery of the other files and never turn into a
panic. A partial result is not a complete syntax analysis and authorizes no source modification.

**Syntax is not semantics.** Discovery reports constructs, not meaning. A call is reported as a call: whether it
invokes a function, performs a conversion, or reaches a built-in is a semantic question, and names such as `len`,
`append`, `make`, and `new` may be shadowed by ordinary declarations. Nothing here classifies runtime cost, resolves
types, or analyzes control or data flow, and no construct is assumed to be constant-time or to allocate. Discovery
reports the syntax tree's own nodes, so a structural node — a block, a parameter list, a signature — stays
distinguishable from a statement a function performs, and declaring a type or a constant is never implied to cost
anything at runtime. Results are deterministic: files come back in snapshot order, nodes in a single depth-first
pre-order traversal that stays stable where nodes share a position, with no node reported twice and no dependence on
map iteration order.

Discovery is a foundation, not an analysis. Annotation placement, complexity classification, and every analysis
command remain unimplemented, and no public command exposes discovery today.

### Annotation ownership and in-memory stripping

Milestone M1.3A implements annotation ownership discovery and in-memory stripping (`internal/annotate`). It is the
first half of the reversible annotation engine the [source annotation specification](docs/annotations.md) describes:
it decides which comments GoBigO owns and removes them from a source snapshot held in memory. It never writes to
disk, never reopens a source file, and never mutates the bytes it was given.

**Ownership is syntactic and conservative.** A comment is owned if and only if it is a `//` comment on a physical line
of its own — with only indentation before it — whose text states one of the six version-1 line forms with a payload
valid for that form and, for a field, continuation, or `end:sep` line, only if it sits inside a valid block. Nothing
else makes a comment owned: not its wording, its position, its proximity to other annotations, its complexity
notation, or its resemblance to generated output. A trailing comment and a comment sharing its physical line with
source code or another comment are never owned. Marker-like text inside a string literal, a raw string literal, or an
ordinary block comment is not a comment and is never owned. A hand-written comment that matches the grammar exactly is
owned, because the tool cannot tell it apart from a generated one and the reserved token is a published contract.

**Three-way classification.** Every annotation-like comment — any `//` comment whose text begins with the reserved
token `gobigo` — is reported as owned, malformed, or near-miss, with a physical location and an explanation. An
ordinary developer comment produces no finding at all. A near-miss is informational: never owned, never removed, and
never enough on its own to refuse a file. A malformed region makes the whole file ineligible, so a file holding one is
never stripped partially — every byte survives, the malformed region included, and a valid annotation elsewhere in the
same file is left in place.

**Valid blocks.** A block opens with an exact `gobigo:begin` line, holds only field and continuation lines, is not
nested inside another block, and is closed by the first subsequent `gobigo:end` or `gobigo:end:sep` line. A blank
line, a line of executable source, a foreign comment, a nested marker, a field outside the section 2.8 vocabulary or
canonical order, a continuation with no preceding field, and an `end:sep` whose declared separator is missing or not
empty all make the region malformed. A recognized standalone field or continuation marker outside a valid block is
malformed even when its payload is absent or whitespace-only. A failed block's malformed region runs conservatively
to the end of the file — discovery never resumes inside an unresolved malformed block, and no line inside it is ever
classified owned. A separator line is owned only where the marker declares it *and* the snapshot's own bytes confirm
the line is empty; a plain `end` marker owns no separator, and a blank line no marker claims is never removed.

**Stripping preserves bytes exactly.** Removal is expressed as ordered, non-overlapping, in-bounds half-open byte
ranges applied by a single forward copy, so every byte outside a validated range survives verbatim: LF, CRLF, and
mixed line endings; a UTF-8 BOM, which is never inside a removal range; Unicode source and annotation text; tabs and
spaces; developer comments; unowned blank lines; trailing whitespace; and the final-newline state. Source is never
reformatted and never regenerated through an AST printer, and the executable token stream is unchanged.

**Line contents come from the source, not the parser.** Ownership is evaluated against the comments the Go parser
retained, but the snapshot's own bytes are the authority for what a line says, because the parser's stored comment
text need not retain every original byte. Positions are resolved unadjusted, so a `//line` directive cannot substitute
a logical filename or line number for a physical location, and a position that cannot be resolved makes the snapshot
ineligible rather than being guessed at.

**Independence.** Stripping requires only a successful syntax parse. It performs no type checking and no dependency,
import, or module resolution, it classifies no complexity and resolves no call, and it does not execute analyzed code
or invoke external commands. A standalone file outside any module strips exactly as well as a file in a large project.

**Conservative refusals.** A snapshot is returned unchanged with an explicit skipped outcome — never silently — when
its syntax parse did not complete, when a comment position cannot be resolved, when it has no matching discovery
result, when it holds a malformed region, when the removal plan would disturb a protected build-constraint header or
a directive association or cgo preamble, or when the plan would change a comment association the parser
established. Before any byte is removed, the plan's own bytes are built in memory and parsed as a candidate
snapshot: surviving comments, their groups, and their `Doc` and `Comment` associations on corresponding syntax
nodes must match the original's.
Stripping can therefore never attach a previously detached comment or directive to a declaration — a cgo preamble
that never was, a documentation comment that never documented — nor detach one that was attached. Syntactic ownership
and permission to modify are distinct: an owned line inside a protected header or directive association is still
reported as owned, but the file is refused and every byte survives, while stripping stays legitimate elsewhere in the
same file. A caller can therefore tell an unchanged valid file apart from one it must not touch. Results are
deterministic: snapshots are processed independently and reported in input order, findings and removal ranges come
from a single pass over the snapshot's physical lines, and the package keeps no state between calls.

Annotation refresh and every command that writes are later milestones; serialization, placement, and in-memory
insertion are the subject of the next section. No public command exposes ownership discovery, stripping, or insertion
today.

### Annotation serialization and in-memory insertion

Milestone M1.3B implements annotation serialization, conservative placement planning, and in-memory insertion
(`internal/annotate`). It is the second half of the reversible annotation engine: it turns caller-supplied complexity
information into owned comment lines, plans where each annotation is inserted without disturbing protected source, and
produces the annotated bytes entirely in memory. It never writes to disk, never reopens a source file, never mutates
the bytes it was given, and never regenerates source through an AST printer.

**Values are supplied, not calculated.** This milestone does not analyze complexity. The annotation information is
supplied by the caller; nothing here parses a bound, computes a complexity class, resolves a call, or performs type
checking, dependency resolution, or loop-bound analysis. Serialization renders the supplied values verbatim into the
version-1 grammar, reusing the same canonical field vocabulary and line forms the ownership validator reads, so a
serialized annotation and its validation can never disagree.

**Serialization is deterministic.** Fields are emitted in the canonical order of the specification regardless of the
order they were supplied in; repeated `Subexpression` fields each start a group carrying its cost as continuation
lines; identical input always produces identical lines. A value or label the grammar rejects — an unknown label, an
invalid scope qualifier, a duplicate or mutually exclusive field, a compact value colliding with the field separator,
or a payload carrying a newline — is refused with an actionable diagnostic rather than emitted.

**Placement is conservative.** Each request resolves against the snapshot's bytes and its syntax discovery result, in
physical byte offsets only. A declaration receives an expanded summary separated from the declaration by a generated
blank line, so it never becomes the declaration's documentation; a statement receives a compact line or a block at its
own indentation. Insertion happens only at standalone physical-line boundaries. The planner applies the specification's
conservative exclusions — build constraints, package documentation, compiler directives, cgo preambles, line
directives, labels, multi-statement lines, control-structure headers, multiline expressions and composite literals,
and incomplete syntax — and skips any request whose only candidate position is unsafe, reporting the reason rather
than forcing the annotation.

**Insertion keeps `gofmt` stable.** Originally `gofmt`-clean source stays `gofmt`-clean after annotation. Trailing
comment alignment is not the only position that breaks this. Two are, and the planner refuses each with an
explanation rather than reformatting: an insertion between two consecutive lines whose trailing comments `gofmt`
aligns into one run (a generated line carries no trailing comment, so it splits the run and `gofmt` re-aligns each
half on its own), and a separated declaration summary placed against a preceding top-level declaration (`gofmt`
keeps consecutive top-level declarations tight, so the generated block makes it insert a blank line). Because a
placement rule could still miss a position, a final formatter-based safeguard runs once per changed file for
originally clean source and refuses a candidate the formatter would change. The planner still lands every request
that remains safe, source bytes are never replaced by formatter output, and stability is verified against the
standard library's formatter and the project's `gofmt -s` convention.

**Insertion preserves bytes exactly.** The annotated bytes are produced by one forward copy, so every original byte
outside a generated insertion survives verbatim: LF, CRLF, and mixed line endings (each generated line follows its
local terminator), a UTF-8 BOM, Unicode source and payload text, tabs and spaces, developer comments, and the
final-newline state. Before a successful transformation is returned, the actual annotated candidate is validated: it
must parse, hold an executable token stream equivalent to the original, preserve every comment association the parser
established, keep protected directives and build constraints intact, hold only well-formed owned annotations, and
strip back to the original bytes exactly. A candidate that fails any check is refused and the original bytes are
returned.

**Round-trip example.** The source below is held in memory, annotated with supplied complexity information, and then
stripped back to its exact original bytes. The annotation values are fixture data supplied to the tool; the tool does
not calculate them.

```go
// Original source.
package demo

// Sum adds every element of values.
func Sum(values []int) int {
    total := 0
    for _, v := range values {
        total += v
    }
    return total
}
```

```go
// In-memory annotated source, with supplied annotation information.
package demo

// gobigo:begin
// gobigo| Function: Sum
// gobigo| Time: Θ(n)
// gobigo:end:sep

// Sum adds every element of values.
func Sum(values []int) int {
    total := 0
    // gobigo Time: Θ(n) | Iterations: n (total)
    for _, v := range values {
        // gobigo Time: Θ(1)
        total += v
    }
    return total
}
```

Stripping removes exactly the owned generated lines and the single separator their `end:sep` marker declares, and
restores the original source shown above byte-for-byte.

**What this milestone does not do.** Insertion requires an annotation-free snapshot apart from preserved near-miss
comments: a snapshot already holding owned annotations is refused rather than duplicated, so repeated insertion never
accumulates annotations, and a malformed region keeps the whole-file refusal behavior. Refreshing an annotated file is
the next milestone's subject, described below. The public `annotate` and `strip` commands are not operational yet, no
dry-run diff is presented, and nothing is written to disk.

### In-memory annotation refresh

Milestone M1.3C.1 composes the earlier components into the refresh lifecycle of specification section 4.4: annotating a
file that may already carry annotations replaces them rather than appending to them. `annotate.Refresh` takes a snapshot,
its syntax discovery result, and a callback that supplies the desired annotation requests.

**Refresh is not an append, and it does not match annotations to targets.** The lifecycle strips the existing owned
units in memory, discovers syntax against the resulting annotation-free snapshot, and inserts the replacement built
from that clean snapshot's own nodes. A stale complexity value is therefore replaced, a duplicated annotation collapses
to one, and an annotation whose target was deleted simply produces no replacement — with no orphan detection, no
proximity matching, and no target identity, none of which Go provides. Because positions are not stable identifiers,
this is the only model that works: any edit above an annotation shifts every position below it.

**Requests reference the clean snapshot.** Removing annotations changes physical offsets and AST identities, so a
request must target a node of the annotation-free tree. The callback receives that tree's discovery result, and a node
from any other result is rejected by the planner's membership guard. This makes the requirement enforceable rather than
merely documented.

**Complexity values are supplied by the caller.** Nothing in the lifecycle calculates a complexity class. The callback
is the seam the future analysis engine will occupy, and a callback rather than an interface keeps the coupling out of
this package.

The following is real output from the lifecycle, with caller-supplied values:

```go
// Before
package allocator

// Sum adds the elements of values.
func Sum(values []int) int {
    total := 0
    for _, v := range values {
        total += v
    }
    return total
}
```

```go
// Refreshed
package allocator

// gobigo:begin
// gobigo| Function: Sum
// gobigo| Input size: n = len(values)
// gobigo| Time: Θ(n)
// gobigo| Additional space: Θ(1)
// gobigo:end:sep

// Sum adds the elements of values.
func Sum(values []int) int {
    // gobigo Time: Θ(1)
    total := 0
    // gobigo Time: Θ(n) | Iterations: n (total)
    for _, v := range values {
        total += v
    }
    return total
}
```

Stripping the refreshed bytes restores the original source exactly. Refreshing the refreshed bytes with the same
requests produces byte-identical output and reports no change, which is what makes a later write step a no-op.

**Refresh is all-or-nothing and entirely in memory.** Every safety failure — a malformed annotation region, a refused
strip, an incomplete parse on either side, a stale or unpaired discovery result, a missing or failing provider, or a
replacement that fails candidate validation — returns the complete original input with an explicit refusal. The
intermediate annotation-free snapshot is never returned as a successful refresh. No intermediate source is written to
disk at any point. A missing provider is refused rather than read as an empty set: a callback that supplied no analysis
asked for nothing, which is not the request an empty request slice makes.

**Refresh preserves formatting across the whole transformation, not only the insertion.** Whichever byte string the
formatter already leaves alone — the incoming annotated file, or the annotation-free snapshot stripping produced — binds
the candidate, and a candidate the formatter would rewrite is refused. Stripping is part of a refresh, so either side can
hold the guarantee: an annotation sitting between two statements whose trailing comments `gofmt` aligns into one run is
what keeps them apart, so removing it leaves them adjacent for the formatter to re-align, while an annotation `gofmt`
was already re-indenting leaves the incoming file unstable and the stripped snapshot clean. Such a refresh is refused
with the original preserved rather than reformatting the caller's file. The formatter stays the oracle and never a source
of replacement bytes.

Individual placement skips are not failures: a request the conservative placement rules cannot satisfy is reported in
the result's plan alongside the placements that were applied, so a skip is never concealed. A refusal after planning
keeps the plan's skips, so a skipped request still reports its target and its explanation — but a refused refresh
reports no placements, because it applied none. An explicitly empty request set is distinguished from a failed request —
it produces clean source, while a set nothing could be placed into leaves the source untouched.

**What this milestone does not do.** Refresh is entirely in memory. There is no public refresh command, no filesystem
modification capability, no dry-run presentation, and no complexity classification: the caller supplies the annotation
information. The public `annotate` and `strip` commands remain unimplemented.

### Atomic writeback and conflict detection

Milestone M1.3C.2 implements the write path both future source-modifying commands share (`internal/writeback`). The
refresh lifecycle decides whether the bytes differ; `writeback.Replace` is what publishes them when they do. It takes
the snapshot the caller loaded and planned against, plus the validated final bytes, and returns whether it changed the
file and whether that file has more than one name.

**An unchanged file is not written.** When the file still holds the bytes the caller analyzed and the candidate equals
them, nothing happens: the file keeps its directory entry, its modification time, and its permission bits, no temporary
file is created, and the result reports no change. This is specification section 4.4 step 6, and it is what makes a
repeated refresh a no-op. Neither buffer the caller supplies is modified.

**A changed candidate requires a file GoBigO may publish to.** The target must be an existing regular file at an
absolute, canonical, physical path — the policy `internal/paths` documents and `internal/targets` and `internal/source`
enforce — that the caller can write. A symbolic link, a symbolic-link ancestor, a directory, a FIFO, a missing file,
and an unwritable target are each refused with an error naming the path and the reason. A writable parent directory
never makes a read-only target eligible, because publishing replaces the target's own entry and carries its permission
bits; a file with no write bit is refused on those bits even for a process that could write it anyway. A FIFO is
refused by its mode rather than by opening it, and every open this package makes refuses to follow a symbolic link and
will not wait on a FIFO, so a file swapped for either underfoot produces a refusal rather than a hang or a write
through a link.

**One atomic swap, and no partial state.** The final bytes go to a temporary file in the target's own directory, created
exclusively under a private, short random name, given the target's permission bits, flushed, and closed. The staged
candidate is the only thing ever written: the target is never truncated, a missing target is never created, no
intermediate stripped source reaches the disk (specification test REF-5), and a failure never falls back to a
non-atomic copy. Publication is a single same-directory rename, and it is the last step: nothing runs after it that
could report a failure for a write that already happened. A failure removes only an entry whose identity still matches
the temporary file this call created, so a name another process reused is left holding what that process put there.
Cleanup is best effort in the one case where it cannot be: when the descriptor of a file this call created cannot
report its entry, there is no identity to verify the pathname against, so the name is left alone rather than removed.

**The target stays the file the caller selected.** The entry the caller's path names is recorded before anything is read
and is never replaced by a later observation. The caller's whole physical path — every component of it, re-resolved —
must still denote the same file immediately before the rename, so a symbolic link substituted for any ancestor is
refused too; the opened target, the directory entry, the directory the write is confined to, and the caller's path are
each compared against that record with `os.SameFile`. The staged candidate is confirmed before the target is read a
last time to still be the file this call created — regular, carrying the target's permission bits, and holding the
candidate — and the target's and staged identities, modes, and paths are rechecked again as close to the rename as
practical, so the rename cannot publish bytes this call never prepared.

An identity comparison is only as good as the identity behind it, and an identity is a device and inode pair that a
filesystem may hand to a new file at the very same name once the original has been unlinked — which Linux does
immediately, so a retained record alone cannot tell a recreated file from the original. Each original file is
therefore held open by a descriptor until every operation relying on its identity has finished: one on the target from
the moment it is opened, and one on the staged candidate taken while its writing descriptor is still open and kept
after that descriptor is closed, through publication and through the conditional cleanup that runs when publication is
refused. While a descriptor is open the inode stays allocated, so the pair cannot be reused and no comparison can be
answered about a different file. Every descriptor is closed on the success, no-op, and failure paths alike.

**A concurrent edit is detected, not overwritten.** The bytes on disk are compared with the snapshot as soon as the
target is opened, and the comparison is made again immediately before publication as an explicit comparison of the
SHA-256 sums of the analyzed bytes and of the freshly read contents, whose digest is what a conflict reports. It is
always against the analyzed bytes, never against the proposed change, so content that differs is reported as
`ErrConflict` and nothing is written — even when the size and the recorded modification time still match, and even
when the file now holds exactly what the caller proposed.

What the guard can show is only what the file holds while this call reads it. The snapshot proves what the caller read
at load time and nothing more, so a substitution made *before* the call that placed the analyzed bytes in a different
file is indistinguishable from the original and is published over; a substitution made *during* the call is caught.

**Hard links keep their other names.** A rename replaces one directory entry, so a target with more than one name
reports `HardLinked` and its other names retain the original contents. The count is taken from the file information at
publication, so a link added while the candidate was prepared is reported too. This is inherent to atomic rename
(specification section 4.9 and test FAIL-4), and it is reported rather than concealed.

**Operations are independent.** Each call concerns exactly one file. A conflict or a failure on one neither rolls back
nor blocks the others.

**What this milestone does not do.** The guard is a check at write time, not a lock. The final checks and the rename are
separate operating-system calls, and no portable primitive makes "compare contents, then rename if unchanged" one
atomic operation, so a file changed in that interval is overwritten. No cross-process locking is offered and no
crash-durability claim is made beyond the atomicity of the rename — a failure between staging and renaming loses the
prepared bytes, though it cannot corrupt the original. There is no multi-file orchestration, no preview, no CLI, and
still no complexity classification. Platform support is macOS and Linux, where an entry's identity is its device and
inode pair and `os.Root` confines every operation to the target's directory; `Replace` refuses with an actionable error
on every other platform rather than claiming semantics that are not verified there.

### Continuous integration

GitLab is the authoritative repository; GitHub is its public mirror. Both run the same validation and build sequence
on every push and merge request or pull request:

1. `make qa` — formatting, `go vet`, golangci-lint, Markdown lint, gosec, tests with race detection, and whitespace
   validation. Any failing check fails the pipeline.
2. `make build` — compiles `./bin/gobigo`.
3. Smoke checks — the built executable's `--help` and `--version` commands must exit with status 0.

CI installs the pinned QA tools with `make install-tools` before validating. `make qa` itself never installs tools or
modifies files. QA tool versions are defined once, in the Makefile, and both pipelines use those exact versions.

The CI toolchain is pinned to the exact patch version Go 1.27.4, with `GOTOOLCHAIN=local` so pipelines never switch
toolchains automatically. This is distinct from the minimum supported Go version: `go.mod` declares `go 1.27` as the
minimum, and the CI toolchain (1.27.4) satisfies it while matching the version used to verify development.

| Pipeline | Configuration | Triggers |
| --- | --- | --- |
| GitLab CI (authoritative) | `.gitlab-ci.yml` | Branch pushes, tag pushes, and merge requests; a duplicate branch pipeline is suppressed when a merge request is open for the same ref. |
| GitHub Actions (public mirror) | `.github/workflows/ci.yml` | Pushes to `main` (including commits mirrored from GitLab) and pull requests against `main`. |

Caching keeps pipelines fast without storing build output or Git validation artifacts: the Go module and build caches
are reused across runs (a persistent cache volume on GitLab; `actions/setup-go` caching on GitHub). Whitespace
validation uses throwaway index and object stores and is never cached. The badge above reports the GitHub mirror's
workflow status.

### Requirements

- Go 1.27 or newer. The module declares `go 1.27` as the minimum; development and both CI pipelines use the exact
  patch version 1.27.4.
- QA tooling, installed at the versions pinned in the Makefile and expected on your `PATH`:

```bash
make install-tools
```

| Tool | Version | Responsibility |
| --- | --- | --- |
| goldmark-lint | v0.6.3 | Markdown linting. |
| golangci-lint | v2.15.0 | Go linting. |
| gosec | v2.30.0 | Security scanning. |

### Building and running the CLI

Build the `gobigo` executable into `./bin`:

```bash
make build
./bin/gobigo --help
```

Development builds report version `dev`. Override the version at link time with:

```bash
make build VERSION=v0.1.0
```

Implemented commands:

| Command | Behavior |
| --- | --- |
| `gobigo` (no arguments) | Print help to standard output; exit status 0. |
| `gobigo --help`, `gobigo -h`, `gobigo help` | Print help to standard output; exit status 0. |
| `gobigo --version`, `gobigo -v`, `gobigo version` | Print the version to standard output; exit status 0. |

Unknown commands, unknown flags, and extra arguments to `help` or `version` exit with status 1 and print an
actionable error to standard error. A failure writing help, version, or diagnostic output also exits with status 1.
The `analyze`, `explain`, `annotate`, `strip`, and `check` commands described below are planned and are not yet
implemented.

### Local quality assurance

Run `make help` for the available targets and `make qa` to validate the repository.
Whitespace validation covers staged, unstaged, and new nonignored files, so new files do not need to be staged
before QA. When preparing an approved commit, still run the final QA pass after staging.

| Target | Responsibility |
| --- | --- |
| `make install-tools` | Install the pinned QA tools (goldmark-lint, golangci-lint, gosec); explicit and opt-in. |
| `make qa` | Run all validation checks; validation-only, never modifies source files. |
| `make fmt` | Format Go sources (modifies files). |
| `make fmt-check` | Verify Go formatting without modifying files. |
| `make vet` | Run `go vet` static analysis. |
| `make lint-go` | Run golangci-lint. |
| `make lint` | Run golangci-lint and the Markdown linter. |
| `make security` | Run the gosec security scan. |
| `make test` | Run Go unit tests. |
| `make test-race` | Run Go tests with race detection. |
| `make test-cover` | Measure test coverage (writes `coverage.out`). |
| `make docs-lint` | Lint Markdown documents. |
| `make docs-fix-preview` | Preview suggested Markdown corrections without editing files. |
| `make whitespace-check` | Validate whitespace in staged, unstaged, and new nonignored files. |
| `make build` | Build the executable into `./bin`. |
| `make clean` | Remove generated build artifacts. |

`make qa` combines `fmt-check`, `vet`, `lint`, `security`, `test-race`, and `whitespace-check`; `lint` runs both
`lint-go` and `docs-lint`. `make whitespace-check` validates staged changes, unstaged changes, and new nonignored
files — including filenames containing spaces — against a throwaway index and object store (GIT_INDEX_FILE,
GIT_OBJECT_DIRECTORY, and GIT_ALTERNATE_OBJECT_DIRECTORIES), so it never modifies the repository index or object
database, never persists untracked file contents as Git objects, and never requires staging new files first.
QA is validation-only: it never formats, repairs, annotates, or otherwise modifies repository source files.
Use `make fmt` to format Go sources and `make docs-fix-preview` to preview suggested Markdown corrections
without editing files.

## Limitations

Static analysis cannot reliably determine the exact complexity of every arbitrary program. Recursion, data-dependent
bounds, dynamic dispatch, concurrency, opaque calls, and memory lifetimes can make a result conditional or
impossible to establish with the available information.

Asymptotic complexity is also not a prediction of wall-clock performance. Compiler optimizations, runtime behavior,
hardware, constant factors, and workload characteristics affect actual performance.

GoBigO will expose these limitations rather than conceal them behind misleading precision.

## License

GoBigO is licensed under the Apache License, Version 2.0.
See [LICENSE](LICENSE) for details.

Copyright © 2026 Brian McGowan.
