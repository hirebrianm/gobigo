# Architecture and design

This page describes how the internal packages fit together and what each one guarantees. The guides for using
the tool are indexed in the [documentation index](README.md).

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
specified in [docs/annotations.md](annotations.md).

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

See the [initial project concept](concept.md) for the proposed analysis semantics, annotation contract,
architecture, and milestone roadmap. The format, ownership model, and safety guarantees for GoBigO-generated
source comments are specified in the [source annotation specification](annotations.md).

Development uses a common local quality-assurance workflow; see [Continuous integration](development.md#continuous-integration)
for the pipelines that run the same validation.

### Source selection and loading

Milestone M1.1 implements deterministic target selection (`internal/targets`), read-only source loading
(`internal/source`), and the physical-path policy they share (`internal/paths`). `gobigo analyze` and `gobigo explain`
were its first public callers; `gobigo check`, `gobigo annotate`, and `gobigo strip` now use the same selection, and
only the first three use it read-only.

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
a path being replaced between resolution and use. `internal/writeback` re-validates the caller's whole path and holds
the target open before it renames, which reduces the window for a substitution but does not close it. Only the explicit
`annotate` and `strip` commands write source files, and only selected, eligible, non-symlink regular files.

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

Discovery is a foundation, not an analysis. Complexity classification exists as a separate engine
(`internal/analysis`, described under milestone M1.4), and the mapping from its results onto annotation requests
exists too (`internal/annotationplan`, described under the same milestone). The public commands that expose discovery
today are `gobigo analyze`, `gobigo explain`, `gobigo annotate`, and `gobigo strip`; only the first two are read-only.

### Annotation ownership and in-memory stripping

Milestone M1.3A implements annotation ownership discovery and in-memory stripping (`internal/annotate`). It is the
first half of the reversible annotation engine the [source annotation specification](annotations.md) describes:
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

Serialization, placement, and in-memory insertion are the subject of the next section; refresh and the write path
follow them. The public `gobigo strip` command exposes ownership-based removal, and `gobigo annotate` uses the same
ownership rules before inserting or refreshing generated comments.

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
the next milestone's subject, described below. This package writes nothing to disk: the refresh it produces is
in-memory, and the write path, the preview, and the public `annotate` and `strip` commands that drive all three are
separate, described below.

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
is the seam the analysis engine occupies: `annotationplan.Provider` returns a callback that fits here directly, so a
request is derived from an analyzed file rather than typed by hand. A callback rather than an interface keeps that
coupling out of this package.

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
requests produces byte-identical output and reports no change, which is what makes the write step described below a
no-op for an unchanged file.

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

**What this milestone does not do.** Refresh itself is entirely in memory: it has no public command of its own, no
filesystem modification capability, and no dry-run presentation. Filling the annotation information in from an analysis
result is also outside it: the caller supplies the requests. That mapping is implemented separately in
`internal/annotationplan`; the public `annotate` and `strip` commands supply the file orchestration around these
operations.

### Unified previews

Milestone M1.3C.3 implements the diff the dry-run previews print (`internal/preview`); this is the diff itself,
without the file orchestration around it. `preview.Unified` compares one file's current bytes with its planned bytes
and returns one standard unified diff, so `annotate` and `strip` share a single presentation rather than each
describing its own. The package is internal; the public `annotate` and `strip` commands call it through
`internal/workflow` when `--dry-run` is present.

**One function, in memory.** `Unified(path string, before, after []byte) []byte` reads nothing, writes nothing, runs
no external tool, and never modifies its inputs. Identical bytes return no output, which is the same condition as
specification section 4.4 step 6 performing no write.

**Deterministic.** No timestamps, colors, locale, or randomness: the same inputs always produce the same patch. A
hunk carries three lines of context, hunks whose context windows touch or overlap are merged into one, and a run of
changes reports its deletions before its additions.

**Bytes are preserved, not normalized.** Line endings (LF, CRLF, and mixed), a byte-order mark, blank lines, Unicode
text, and a missing final newline — reported with the conventional marker line — pass through unchanged. Lines are
found by scanning rather than with a token scanner, so no line has a length limit.

**A path cannot forge a header.** The caller supplies the display path, normally slash-separated and relative to the
project root. A header holds the `a/` or `b/` prefix together with the path, and the whole name is quoted C-style —
the way Git writes such a path — when any byte of it is a control character, a double quote, or a backslash, so no
caller-supplied byte can end a header line or start a second one; ordinary names, including non-ASCII ones, are
written exactly as given.

**Unchanged source is matched, not rewritten.** The common head and tail of the two versions are taken directly, a
small differing core is matched exactly, and a larger one is split at runs of lines that occur once on both sides. A
run repeated on either side is never offered as an anchor, so a repeated brace is not mistaken for a distinctive one,
though a repeated line can still be paired with another copy of itself when no distinctive run exists. A table-size
limit and a total-work cap bound the memory and the work on large and repetitive sources, and a greedy last resort
bounds the rest. Choosing the anchors and pairing the greedy lines costs `O(n log n)` on top of the scanning, hashing
and byte comparison the layers do; the limits are counted in table entries before any product is taken, so the caps
hold on a 32-bit `int` as well. Every layer produces a valid patch; none promises the shortest one.

The following is real output for one inserted statement annotation, with the Go indentation shown as spaces:

```diff
--- a/internal/allocator/allocator.go
+++ b/internal/allocator/allocator.go
@@ -3,6 +3,7 @@
 // Sum adds the elements of values.
 func Sum(values []int) int {
        total := 0
+       // gobigo Time: Θ(n) | Iterations: n (total)
        for _, v := range values {
                total += v
        }
```

**What this milestone does not do.** There is no command or reporting layer in this package: it compares the two byte
slices it is given. The orchestration that decides which bytes to hand it is [below](#annotation-and-strip-orchestration),
and the public `--dry-run` presentation is implemented in the command layer.

### Atomic writeback and conflict detection

Milestone M1.3C.2 implements the write path (`internal/writeback`). `writeback.Replace` takes the analyzed snapshot
and the validated final bytes, publishes them with one atomic rename when they differ, and reports whether it changed
the file and whether the old target had more than one name.

**An unchanged file is not written.** When the file still holds the analyzed bytes and the candidate equals them,
nothing happens and the result reports no change (specification section 4.4 step 6).

**Eligibility.** The target must be an existing, writable regular file at the absolute, canonical, physical path
`internal/paths` documents. Symbolic links, directories, FIFOs, missing files, and unwritable targets are refused.

**One atomic swap.** The final bytes go to a temporary file in the target's directory, created exclusively under a
private random name and carrying the target's permission bits, and are renamed over the target in a single step. The
target is never truncated, a missing target is never created, and no intermediate source reaches disk (specification
test REF-5).

**Identity checks.** Before publication, the code rechecks the physical path and compares the target and its parent
directory with their respective recorded identities. Open handles keep the original files' inode numbers in use during
these checks. The snapshot records bytes and a path, so a replacement with identical bytes before the call can go
undetected. Another process can also change the path or its contents between the final checks and the rename.

**Conflict detection.** A detected content mismatch with the analyzed bytes stops publication with `ErrConflict`, even
when the size and modification time still match. A mismatch found after staging leaves the new bytes only in the
temporary file.

**Hard links.** A rename replaces one directory entry, so a target with more than one name reports `HardLinked`: the
old target's other names retain the original contents (specification section 4.9, test FAIL-4).

**Limits.** No cross-process locking, and no durability claim beyond the atomicity of the rename. Cleanup is best
effort. The code checks the temporary entry's identity before attempting removal. The public `annotate` and `strip`
commands now drive this path through `internal/workflow`, but the bytes to write remain the caller's responsibility at
this layer. Platform support is macOS and Linux; `Replace` refuses elsewhere.

### Annotation and strip orchestration

Milestone M1.3C.3 completes the picture with `internal/workflow`: `Annotate(base, args, dryRun, requests)` and
`Strip(base, args, dryRun)` run one operation over the files target selection produced, and return a report. The
package composes the components and adds no rule of its own; every classification comes from a typed result field, and
no decision is read out of a message.

**One gate for both operations.** Selection runs once, each selected path is then loaded, discovered, and planned on
its own, and every accepted plan passes through the same gate. A plan that changes no byte is neither diffed nor
written, so an unchanged file keeps its identity and its modification time; only final, accepted bytes reach
`preview.Unified` or `writeback.Replace`, and an intermediate stripped snapshot never reaches either. A dry run stops
at the diff: it calls no writeback and creates no file of any kind.

**Per-file independence.** A file is loaded, planned, and published independently, so a failure on one never blocks or
rolls back another and never suppresses the results of later files. The report holds one result per selected file in
selection order, plus the diagnostics selection produced.

**Failures are not skips.** A snapshot the rules will not modify — a malformed annotation region, a protected
build-constraint or directive zone — is skipped as a whole file and reported with its reason, which leaves the run
clean, the exit-status rule of specification section 4.8. A declined placement request is narrower: the file is still
processed and the requests that were placed still apply. A near-miss comment is neither; it is informational, never
owned or removed, and does not by itself skip anything (specification section 4.3). A file that could not be loaded,
one that does not parse completely, a provider that failed, a planning or validation refusal on a file the rules would
have allowed, and a refused publication fail that file and make `Report.Failed()` true. A conflict is matched with
`errors.Is` against `writeback.ErrConflict`.

**Nothing is inferred.** Complexity information arrives through the request provider `Annotate` is given — in a real
run that is `annotationplan.Provider` over the analyzed file — and a nil provider is an invalid invocation rather than
an empty annotation set; `Strip` needs no analysis at all. The report carries what a user-facing message needs — a
display path relative to the base, whether the file would or did change,
the diff, ownership findings, parser diagnostics, placement skips with their positions and reasons, the line-count
shift that section 5.6 requires an `annotate` message to state, and hard-link reports — and retains no syntax tree and
no whole-file content across the batch. A preview's diff is the one exception, and it holds excerpts of the planned
change rather than the file.

**What this milestone does not do.** There is no command and no analysis of its own: the workflow is a library the
public `annotate` and `strip` commands call — `gobigo analyze` and `gobigo explain` do not use it, because they write
nothing — and it performs no type checking and no dependency resolution. Complexity comes from the request provider it
is handed, which `internal/annotationplan` supplies.

### Conservative constant-time analysis

Milestone M1.4 begins the analyzer with `internal/analysis`, the first small, independent analysis engine. What it
delivers is evidence-backed time classification, which the next section maps onto annotation requests. `gobigo
analyze` and `gobigo explain` were its first public consumers; `gobigo annotate` now turns selected classifications into
a previewable or published source change through the annotation plan. The engine never writes to disk, never reopens a
source file, never executes analyzed code, and retains no state between calls.

**One entry point, exact nodes.** `Analyze(file syntax.File) (Report, error)` classifies the operations one discovered
file contains. `Report.Results` is deterministic in discovery order, and each `Result.Target` is the exact
`syntax.Node` discovery reported — not a reparse — so a caller can map every result back to its source location. An
incomplete parse or a missing file root fails with an error and produces no results.

**Bounds carry their evidence.** Each `Result.Time` includes a kind, a growth class, a symbolic
expression and the dimensions that expression depends on. A supported bound records its certainty,
evidence and any assumptions. An unfilled bound defaults to `Unknown` and `GrowthNone`. Every result
explains its conclusion.

**Single-file evidence.** The engine uses `go/types` to distinguish the built-in `len` and `cap` from
same-file declarations. A sibling file could shadow either name, so the bounds remain conditional.
The checker has no importer. Each import is recorded as a limitation, including standard library imports.
GoBigO can still recognize two `math/bits` wrappers under explicit assumptions about the imported functions.

**What the rules cover.** Constant-time operations include fixed-width scalar arithmetic and comparison,
slice length and capacity reads, supported scalar indexing, a direct call to a scalar leaf of the same
file, a short-circuit `&&` or `||` over two independently proved constant boolean operands, and the
two modeled `math/bits` wrappers. The [integer switch](analysis.md#one-flat-integer-switch) and
[scalar guard return](analysis.md#one-scalar-guard-return) rules cover whole declarations. Separate rules
handle the loop shapes listed above.
Opaque calls, other imported operations, unsupported conversions and ill-typed subtrees remain
unknown. An unknown result gives no evidence that a cost grows.

For example, this range check takes constant time on either path.

```go
// InRange reports whether x lies in [lo, hi).
func InRange(x, lo, hi int) bool {
    return x >= lo && x < hi
}
```

If `x < lo`, Go skips the second comparison. Otherwise it performs both. Each comparison
costs `Θ(1)`, so the function costs `Θ(1)` per call. GoBigO checks both operands even when
one appears decisive. For example, `true || slow()` stays unknown if the cost of `slow()` is unknown.

The engine checks both the destination and the source of an assignment. An index reached through an
opaque call has an unknown cost even if the stored value is a scalar. A return also depends on the
declaration's result signature. The engine checks operands, initializers and implicit conversions,
and classifies closures separately from the work of the enclosing declaration.

### Mapping time results to annotation requests

Milestone M1.4 completes the link with `internal/annotationplan`. It decides which of a file's analysis results become
annotation targets and renders each as the annotation information `internal/annotate` serializes and places. It is the
link and nothing else: it performs no classification, no analysis of its own, and no file I/O, and it never mutates
the file it was given. It does call `annotate.Serialize` — to confirm a payload renders and to choose
the compact form over a block — but decides no insertion point.

**One entry point, two shapes.** `Plan(file, detail)` returns the requests together with the report they were derived
from, so a consumer reads every finding — including the results that are not targets at this level — without analyzing
the file again or reading the source a second time. `Provider(detail)` validates the level once at creation and
returns the callback `workflow.Annotate` takes, which captures nothing but the resolved level; both paths run the
analysis once per file and share one mapping. An incomplete parse, a missing file root, and an invalid level are
actionable errors with no requests.

**Detail levels.** `summary` annotates declarations, `blocks` adds control structures, and `statements` — the default,
which the empty level also means — adds every supported statement. The target set stops widening there: `expressions`
and `educational` annotate the same targets and add content inside each target's one annotation, the expression results
folded into it, and at `educational` the reasoning behind a supported bound. A declaration target receives the separated
summary block the placement rules require of it; a conditional bound receives a block, because the assumptions it rests
on are a block-only field and dropping them to save lines would report a precondition as though it were settled. Any
other level is invalid: it is refused by name, never silently downgraded.

**Expression detail is folded, never inserted.** An expression describes work inside a statement's token span, where no
insertion point exists (specification section 5.5), so no expression ever receives a comment of its own. At the two
wider levels each expression result becomes a `Subexpression` field group in the one block of the nearest enclosing
target: the expression's own source bytes as the value, then its inclusive time, the assumptions a conditional bound
rests on, and at `educational` the evidence behind the bound. A function literal is a boundary — the walk stops at it,
so a closure's expressions never bubble out into the enclosing declaration. A target carries at most eight such groups:
the budget is per target, and an expression past it is reported as an omission rather than silently truncated.

**Omissions are typed and visible.** `PlanResult.Omissions` holds the expression detail a plan computed but could not
represent — an excerpt the grammar could not carry, an expression with no target to carry it, a group past the budget —
each with the exact node, its physical position, and the reason. A target that survives with detail missing also
carries a `Limitations` field, because the `Provider` callback returns requests alone and a reader of an annotated file
must be able to see that something was left out. The source's own bytes are never rewritten to make detail fit.

**What is and is not a target.** Functions, methods, and top-level declarations are targets at every level; an import
never is, because an annotation above it would separate it from a cgo preamble. Control structures join at `blocks`.
The remaining supported statements — returns, assignments, calls, increments, control transfer, and local declaration
statements — join at `statements`. Expression results are never targets, and neither is a function literal, whose
classification is per invocation of the literal; both stay visible in `PlanResult.Report` at every level. An unknown
control-flow cost never erases the separately known work in its body: the enclosing construct and the statements inside
it are distinct targets, requested independently.

**Placement is the planner's decision.** A request is never pre-filtered for placement safety, so a statement the
placement rules decline is still requested and its skip is reported with the planner's own reason rather than
suppressed here.

**What annotations report.** Requests preserve the analysis's bounds, reasons and assumptions. Unknown costs
carry an explanation. `Time` measures one execution of the target. A declaration summary also states the two
storage measures where the analysis proved them, and no annotation carries a case qualifier.

A proved linear range reports `Iterations`. A recognized halving loop reports both `Iterations` and `Evaluations`.
For a direct statement of a proved body, `Executions` gives the exact count and `Cumulative time` gives the
total work over one entry into the loop the proof counts. The size definition records when the input was measured.
Only `gobigo explain` shows the comparison's cumulative work.

A failed analysis returns an error. Returning an empty request set would tell refresh to remove existing annotations.

### Worked annotation output

The mapping's real output — the annotated declaration, the `expressions`-level subexpression block, and the
`statements`-level diffs for the sum, the halving loop, the nested ranges, the indexed product and the guarded
increment — is in [Worked annotation examples](annotation-examples.md).
