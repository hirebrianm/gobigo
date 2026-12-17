# Architecture and design

This guide follows one source file from selection to a report, preview or write.
See the [documentation index](README.md) for user guides, the [cost model](concept.md),
the [annotation specification](annotations.md) and [development notes](development.md).

## Design principles

- **Require evidence.** Describe what the analyzer can prove, including the input sizes
  and assumptions. Loop depth alone cannot establish a bound.
- **Keep analysis local and deterministic.** Use Go syntax and local type information.
  Analyzing a file requires no network access or execution of its code.
- **Preserve source.** A successful annotation and strip cycle restores the original
  annotation-free bytes. Inserting comments shifts subsequent line numbers, which can
  affect diagnostics, stack traces and debugger locations.

## How a command runs

[main.go](../cmd/gobigo/main.go) dispatches commands. Each path starts by selecting
targets, loading the source and discovering its syntax.

- [`runAnalysis`](../cmd/gobigo/analyze.go) produces a declaration summary for `analyze`
  and adds statement and expression detail for `explain`.
- [`runCheck`](../cmd/gobigo/check.go) analyzes each file and recognizes exemptions
  before combining the findings into a budget verdict.
- [`runMutation`](../cmd/gobigo/mutate.go) delegates to the [workflow](../internal/workflow/workflow.go).
  For `annotate`, [refresh](../internal/annotate/refresh.go) strips owned comments in memory,
  rediscovers the clean syntax tree, obtains analysis and annotation requests for that tree,
  then inserts the replacements and validates the complete candidate.
  For `strip`, the workflow removes owned comments without running the analyzer.

Only `annotate` and `strip` can change source. Unchanged files bypass both preview and
writeback. For each changed file, `--dry-run` prints a unified diff. A real run sends
the validated bytes to [writeback](../internal/writeback/writeback.go). The stripped
intermediate snapshot of a refresh never reaches disk.

## Source selection and loading

[`targets.Select`](../internal/targets/targets.go) accepts files, directories and recursive
patterns such as `./...`. It checks the original target spelling before normalization, so
an embedded ellipsis cannot expand the selection. It rejects empty and malformed targets.
Overlapping selections yield a sorted, deduplicated list of absolute physical paths.
Diagnostics follow target order. A notice describes a policy skip without failing the run.

Selection includes tests and files excluded by build constraints. It works without a module,
a repository or `go list`. Automatic discovery skips hidden and underscore-prefixed entries,
`vendor` and `testdata` directories, generated files and nested modules. A caller can still
name a specific excluded Go file. Explicit selection of generated source produces a notice.

[Physical paths](../internal/paths/paths.go) are shared by selection, loading and writeback.
Resolution accepts operating-system aliases above the base, such as the macOS `/tmp` alias.
At or below the base it skips symbolic links, including symlinked directories. It checks
each component before moving to the next, even before a `..`. A path like `main.go/`
cannot select a regular file. A recursive pattern cannot start at the filesystem root,
including a path that resolves to that root.

A path could still change after resolution. See the
[writeback checks](#atomic-writeback-and-conflict-detection) for the remaining risks.

**`source.Load`** ([source.go](../internal/source/source.go)) accepts the absolute physical paths selection produces
and never establishes a resolution base from an unvalidated target: a relative, non-canonical, or
symbolic-link-traversing path is reported rather than resolved against a guessed base. Loading preserves file bytes
exactly and never normalizes, reformats, parses, or executes source.

## Syntax discovery and source positions

**`syntax.Discover`** ([syntax.go](../internal/syntax/syntax.go)) parses each loaded snapshot with `go/parser` and
walks the tree once, recording what the source contains and where. It uses only `go/parser`, `go/ast`, and
`go/token`, parses the bytes `internal/source` already loaded, and never reopens a file, invokes the Go command, or
executes analyzed code.

**What is discovered.** Functions, methods, generic declarations, closures, declarations, assignments, control
structures and their header expressions, labels and control transfer, `go` and `defer`, channel operations, and
expressions. Each node carries its enclosing function, its parent, and its physical range, so a statement inside a
nested closure stays distinguishable from one in the enclosing function.

**Positions.** Byte offsets are zero-based and ranges half-open, so a valid range denotes exactly the bytes the
snapshot holds. Lines and columns are one-based and columns count UTF-8 bytes, matching `go/token`. Positions come
unadjusted from `token.File`, so a `//line` directive cannot substitute a logical location for a physical one, and a
range the tree does not establish is invalid rather than invented.

**Completeness.** A file that cannot be parsed still contributes what the parser recovered, `File.Complete` is
false, and `File.Diagnostics` reports every problem with its physical location where one is known. A partial result
authorizes no source modification and its ranges describe parser recovery only. A syntax error never aborts the
other files.

**Staleness.** Each result carries a SHA-256 digest of the exact bytes it was discovered from, which
`File.MatchesSnapshot` compares, so a consumer can reject a result discovered from different content under the same
path. Ownership, refresh, and writeback all rely on this.

**Syntax is not semantics.** A call is reported as a call: whether it invokes a function, performs a conversion, or
reaches a built-in is a semantic question, and names such as `len` and `append` may be shadowed. Nothing here
classifies runtime cost, resolves types, or analyzes control or data flow.

### Selected files and type names

The default [budget check](check.md#when-selected-files-disagree-about-a-type) compares type
names across selected files after single-file analysis. A package-level declaration
in one file can hide a predeclared type such as `int` in another. The check withholds
affected bounds before comparing them with the budget. It never loads extra files
or changes the underlying analysis reports.

### Package type evidence

For [`--package`](cli.md#package-analysis), the [loader](../internal/packageinput/load.go)
groups active non-test source in one directory. It passes the same bytes to `go/build`
for build constraints and to syntax discovery. The CLI separates context from selected
declarations. Neither editing command uses this loader.

The internal [package analyzer](../internal/analysis/package.go) accepts a selection
from `syntax.DiscoverTogether`. A shared file set gives every tree distinct positions.
It checks a single package in path order and returns reports in the caller's order.
Each file owns its diagnostics. This matters when two files have a declaration at
the same byte offset or a line directive assigns a different filename.

Before classifying callers, each file contributes [scalar leaves](analysis.md#one-call-one-leaf)
and [proven slice scans](analysis.md#returning-the-result-of-a-slice-scan) to separate indexes.
Both use the function object resolved by the checker. Each helper is checked in its own
file. A caller can use a sibling definition, but a local variable with the same name
cannot inherit its proof. Neither index follows a chain of calls.

Imports remain unloaded. The caller chooses which snapshots belong together.
Single-file analysis and annotation continue to use the original file alone.

## Conservative constant-time analysis

**`analysis.Analyze`** ([analyzer.go](../internal/analysis/analyzer.go)) classifies the time and logical space of
one discovered file. The model, rules and evidence are documented in the package doc and the
[analysis guide](analysis.md); what follows are the architectural constraints.

- **Exact nodes.** `Report.Results` is deterministic in discovery order, and each `Result.Target` is the exact
  `*syntax.Node` discovery reported — not a reparse — so a caller can map every result back to its source location.
  An incomplete parse or a missing file root fails with an error and produces no results.
- **Bounds carry their evidence.** Each `Result.Time` includes a kind, a growth class, a symbolic expression and the
  dimensions it depends on; a supported bound records its certainty, evidence and assumptions, and an unfilled bound
  defaults to `Unknown` and `GrowthNone`. An unknown result gives no evidence that a cost grows.
- **Built-ins.** The checker resolves `len` and `cap` against the files it receives.
  Bounds that depend on these names remain conditional on no other source shadowing them.
  Every unloaded import is recorded as a limitation.
- **Composition requires proof.** Constant-time composition rejects a child whose cost grows
  with input size. Whole-body rules can establish other bounds for specific loops, recursion,
  integer switches and guard returns. A linear or binary search can have separate best and worst cases.
  The binary carry loop has an amortized measure. Neither supplies one overall time to the
  [budget checker](check.md).

Constant-time operations include fixed-width scalar arithmetic and comparison, slice length and capacity reads,
supported scalar indexing, [fixed-width conversions](analysis.md#fixed-width-scalar-conversions),
[direct returns of existing values](analysis.md#direct-returns-of-existing-values),
a direct call to a scalar leaf in the checked sources, a short-circuit `&&` or `||` over two
independently proved constant boolean operands, and the two modeled `math/bits` wrappers. Opaque calls, other
imported operations, unsupported conversions and ill-typed subtrees remain unknown. The engine checks both sides of
an assignment and a return's result signature, and classifies a closure separately from its enclosing declaration.

Both comparisons below cost constant time. Go skips the second when `x < lo`.

```go
// InRange reports whether x lies in [lo, hi).
func InRange(x, lo, hi int) bool {
    return x >= lo && x < hi
}
```

GoBigO checks both operands even when one looks decisive: `true || slow()` stays unknown while `slow()` is unknown.

## Mapping time results to annotation requests

**`annotationplan.Plan`** ([annotationplan.go](../internal/annotationplan/annotationplan.go)) decides which of a
file's analysis results become annotation targets and renders each as the annotation information `internal/annotate`
serializes and places. It is the link and nothing else: no classification, no file I/O, no mutation of the file it
was given, and no insertion point. It does call `annotate.Serialize`, to confirm a payload renders and to choose
between the compact form and a block.

**One entry point, two shapes.** `Plan` returns the requests together with the report they were derived from, so a
consumer reads every finding without analyzing the file again. `Provider(detail)` validates the level once and
returns the callback `workflow.Annotate` takes. An incomplete parse, a missing file root, and an invalid level are
actionable errors with no requests; a failed analysis never returns an empty request set, which would tell refresh to
remove existing annotations.

**Detail levels.** `summary` annotates declarations, `blocks` adds control structures, and `statements` — the
default, which the empty level also means — adds every supported statement. The target set stops widening there:
`expressions` and `educational` annotate the same targets and add content inside each one's annotation. Any other
level is refused by name, never silently downgraded.

**Expression detail is folded, never inserted.** An expression describes work inside a statement's token span, where
no insertion point exists (specification section 5.5), so it never receives a comment of its own. At the two wider
levels each expression result becomes a `Subexpression` field group in the one block of the nearest enclosing
target. A function literal is a boundary: the walk stops at it. A target carries at most eight such groups, and an
expression past that budget is an omission rather than a truncation.

**Omissions are typed and visible.** `PlanResult.Omissions` holds the detail a plan computed but could not represent,
each with the exact node, its physical position and the reason, and a target that survives with detail missing also
carries a `Limitations` field, because the provider callback returns requests alone. Source bytes are never rewritten
to make detail fit.

**Targets.** Functions, methods and top-level declarations are targets at every level; an import never is, because an
annotation above it would separate it from a cgo preamble. Control structures join at `blocks`; the remaining
supported statements join at `statements`. Expression results and function literals are never targets and stay
visible in `PlanResult.Report`, and an unknown control-flow cost never erases the separately known work in its body.
A request is never pre-filtered for placement safety, so a declined statement is still requested and skipped.

**What annotations report.** `Time` measures one execution or invocation, a declaration summary also states the
storage measures the analysis proved. A supported linear or binary search reports
`Time (best)` and `Time (worst)` in place of an unqualified `Time`. The mapping's worked output is in
[annotation-examples.md](annotation-examples.md).

## Annotation ownership and in-memory stripping

**`annotate.Strip`** ([annotate.go](../internal/annotate/annotate.go),
[ownership.go](../internal/annotate/ownership.go)) is the first half of the reversible engine: it decides which
comments GoBigO owns and removes them from a snapshot held in memory, never writing to disk, reopening a file, or
mutating the bytes it was given.

**Ownership is syntactic and conservative.** A comment is owned if and only if it is a `//` comment on a physical
line of its own whose text states one of the six version-1 line forms with a payload valid for that form and, for a
block line, only if it sits inside a valid block. Nothing else makes a comment owned. A trailing comment and a
comment sharing its line with source are never owned, and marker-like text inside a string or block comment is not a
comment at all. A hand-written comment matching the grammar exactly is owned, because the tool cannot tell it apart
and the reserved token is a published contract.

**Classification.** A standalone, valid [budget directive](check.md#excluding-expensive-but-necessary-work)
belongs to the developer. It produces no ownership finding. For other line comments whose text
starts with `gobigo` after leading spaces or tabs, the engine reports an owned annotation, a
malformed region or a near miss. A near miss is informational. A malformed region prevents
modification of the entire file.

**Valid blocks and separators.** A block opens with an exact `gobigo:begin` line, holds only field and continuation
lines, is not nested, and closes at the first subsequent `gobigo:end` or `gobigo:end:sep`; the specification lists
what makes a region malformed. A failed block's malformed region runs conservatively to the end of the file, so no
line inside an unresolved block is ever classified owned. A separator line is owned only where the marker declares
it *and* the snapshot's bytes confirm the line is empty.

**Byte-exact removal.** Removal is ordered, non-overlapping, in-bounds half-open byte ranges applied by a single
forward copy, so every byte outside a validated range survives verbatim and the executable token stream is unchanged.
Source is never reformatted and never regenerated through an AST printer. Ownership reads the parser's comments, but
the snapshot's bytes are the authority for what a line says.

**Conservative refusals.** A snapshot comes back unchanged with an explicit skipped outcome — never silently — when
its parse did not complete, a comment position cannot be resolved, it has no matching or a stale discovery result, it
holds a malformed region, or the removal plan would disturb a protected build-constraint header, a directive
association or a cgo preamble. Before any byte is removed, the plan's bytes are built in memory and parsed as a
candidate snapshot whose comments, groups and `Doc` and `Comment` associations must equal the original's, so
stripping can never attach a detached comment or directive to a declaration nor detach one that was. An owned line
inside a protected zone is still reported owned, but the file is refused.

Stripping requires only a successful syntax parse — no type checking, no dependency resolution, no external
commands — and keeps no state between calls.

## Annotation serialization and in-memory insertion

The second half of the engine — [serialization](../internal/annotate/serialize.go),
[placement](../internal/annotate/place.go), [protection](../internal/annotate/protection.go) and
[insertion](../internal/annotate/insert.go) — turns caller-supplied complexity information into owned comment lines,
plans where each one goes, and produces the annotated bytes in memory.

**Serialization.** Nothing here parses a bound, computes a complexity class, or type checks.
Serialization renders the supplied values verbatim into the version-1 grammar, reusing the same canonical field
vocabulary and line forms the ownership validator reads, so a serialized annotation and its validation can never
disagree. Fields go out in canonical order regardless of supply order, and a value or label the grammar rejects is
refused rather than emitted.

**Placement is conservative.** Each request resolves against the snapshot's bytes and its discovery result, in
physical byte offsets only. A declaration receives an expanded summary separated from it by a generated blank line,
so it never becomes the declaration's documentation; a statement receives a compact line or a block at its own
indentation. Insertion happens only at standalone physical-line boundaries, and the planner applies the
specification's exclusions in section 5.3. A request whose only candidate position is unsafe is skipped, not forced.

**Insertion keeps `gofmt` stable.** Originally `gofmt`-clean source stays `gofmt`-clean. The planner refuses the two
positions that break that rather than reformatting — an insertion inside a run of `gofmt`-aligned trailing comments,
and a separated declaration summary against a preceding top-level declaration — and a final formatter-based
safeguard refuses a candidate the formatter would change. Source bytes are never replaced by formatter output;
stability is verified against the project's `gofmt -s` convention, which `make fmt-check` enforces.

**Insertion is validated before it is returned.** The annotated bytes come from one forward copy, so every original
byte outside a generated insertion survives verbatim. The candidate must parse, hold an executable token stream
equivalent to the original, preserve every comment association, keep protected directives and build constraints
intact, hold only well-formed owned annotations, and strip back to the original bytes exactly. A candidate failing
any check is refused and the original bytes are returned.

**Round-trip example.** The source below is annotated in memory with supplied complexity information, then stripped
back to its exact original bytes.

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

Stripping removes exactly the owned generated lines and the single separator their `end:sep` declares, and restores
the original source byte-for-byte.

**Insertion is not refresh.** Insertion requires an annotation-free snapshot apart from preserved near-miss
comments: a snapshot already holding owned annotations is refused rather than duplicated.

## In-memory annotation refresh

**`annotate.Refresh`** ([refresh.go](../internal/annotate/refresh.go)) composes the earlier components into the
refresh lifecycle of specification section 4.4: annotating a file that may already carry annotations replaces them
rather than appending.

The engine strips owned units in memory, then discovers syntax again. Each request must
target a node from that new tree. This replaces stale values, collapses duplicates and
drops annotations for deleted targets without matching old positions to new ones.

**Complexity values are supplied by the caller.** `annotationplan.Provider` returns a callback that fits here directly.

Real output from the lifecycle, with caller-supplied values:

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

Stripping the refreshed bytes restores the original exactly, and refreshing again with the same requests produces
byte-identical output and reports no change, so the write step is a no-op for an unchanged file.

**Refresh is all-or-nothing and entirely in memory.** Every safety failure — a malformed annotation region, a refused
strip, an incomplete parse on either side, a stale or unpaired discovery result, a missing or failing provider, or a
replacement that fails candidate validation — returns the complete original input with an explicit refusal. The
intermediate annotation-free snapshot is never returned as a successful refresh, and no intermediate source reaches
disk. A missing provider is refused rather than read as an empty set.

**Formatting is preserved across the whole transformation.** Whichever byte string the formatter already leaves
alone — the incoming annotated file, or the annotation-free snapshot stripping produced — binds the candidate, and a
candidate the formatter would rewrite is refused with the original preserved. Either side can hold the guarantee:
removing an annotation that kept two `gofmt`-aligned trailing comments apart leaves them adjacent for the formatter
to re-align.

**Placement skips are not failures.** A request the placement rules cannot satisfy is reported in the result's plan
alongside the placements that were applied. A refused refresh reports no placements because it applied none. An
explicitly empty request set produces clean source, which is distinguished from a set nothing could be placed into,
which leaves the source untouched.

## Unified previews

**`preview.Unified`** ([preview.go](../internal/preview/preview.go), [diff.go](../internal/preview/diff.go)) renders
the diff the dry-run previews print, so `annotate` and `strip` share one presentation. It reads and writes nothing,
runs no external tool, and never modifies its inputs. Identical bytes return no output, the same condition
as specification section 4.4 step 6 performing no write.

**Deterministic.** No timestamps, colors, locale, or randomness. A hunk carries three lines of context, overlapping
context windows merge into one, and a run of changes reports its deletions before its additions.

**Line fidelity.** Line endings of every style, a byte-order mark, blank lines, Unicode text,
and a missing final newline — reported with the conventional marker line — pass through unchanged. Lines are found
by scanning, so no line has a length limit.

**A path cannot forge a header.** The header holds the `a/` or `b/` prefix with the caller-supplied display path, and
the whole name is quoted C-style — the way Git writes such a path — when any byte of it is a control character, a
double quote or a backslash, so no caller-supplied byte can end a header line or start a second one.

**Matching lines.** The common head and tail are taken directly, a small differing core
is matched exactly, and a larger one is split at runs of lines that occur once on both sides; a run repeated on
either side is never offered as an anchor. Table-size and total-work caps bound memory and work, and every layer
produces a valid patch, though none promises the shortest one.

Real output for one inserted statement annotation, with the Go indentation shown as spaces:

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

The orchestration that decides which bytes to hand it is
[below](#annotation-and-strip-orchestration); the `--dry-run` presentation lives in the command layer.

## Atomic writeback and conflict detection

**`writeback.Replace`** ([writeback.go](../internal/writeback/writeback.go)) publishes already-prepared bytes over
one selected file: [eligibility](../internal/writeback/eligibility.go) decides whether the target may be written,
[staging](../internal/writeback/stage.go) writes the temporary file, and [publication](../internal/writeback/publish.go)
renames it over the target.

**An unchanged file is not written.** When the file still holds the analyzed bytes and the candidate equals them,
nothing happens and the result reports no change, keeping the directory entry, modification time and permission bits
(specification section 4.4 step 6).

**Eligibility.** An existing, writable regular file at the absolute, canonical, physical path `internal/paths`
documents. Symbolic links, directories, FIFOs, missing files, and unwritable targets are refused.

**One atomic swap.** The final bytes go to a temporary file in the target's directory, created exclusively under a
private random name and carrying the target's permission bits, then are renamed over the target in a single step. The
target is never truncated, a missing target is never created, and no intermediate source reaches disk (specification
test REF-5).

**Identity and conflict checks.** Before publication the physical path is rechecked and the target and its parent
directory compared with their recorded identities, with open handles keeping the original inode numbers in use. A
content mismatch with the analyzed bytes stops publication with `ErrConflict`, even when the size and modification
time still match.

**Hard links.** A rename replaces one directory entry, so a target with more than one name reports `HardLinked`: its
other names retain the original contents (specification section 4.9, test FAIL-4).

**Residual risks.** This is a check-at-write guard, not a lock. The snapshot records bytes and a path, so a
substitution made before the call that placed the analyzed bytes elsewhere is indistinguishable, and another process
can change the path or its contents between the final checks and the rename. There is no cross-process locking and
no durability claim beyond the atomicity of the rename. Platform support is macOS and Linux, where `os.Root` anchors
directory-relative operations; `Replace` refuses elsewhere.

## Annotation and strip orchestration

**`workflow.Annotate`** and **`workflow.Strip`** ([workflow.go](../internal/workflow/workflow.go)) run one operation
over the files target selection produced and return a `Report` ([report.go](../internal/workflow/report.go)). The
package composes the components and adds no rule of its own: every classification comes from a typed result field.

**One gate for both operations.** Selection runs once, each selected path is loaded, discovered and planned on its
own, and every accepted plan passes through the same gate. A plan that changes no byte is neither diffed nor
written, so an unchanged file keeps its identity and its modification time; only final, accepted bytes reach
`preview.Unified` or `writeback.Replace`, and an intermediate stripped snapshot never reaches either. A dry run
stops at the diff: it calls no writeback and creates no file of any kind.

**Per-file independence, and no transaction across files.** A file is loaded, planned, and published independently,
so a failure on one never blocks or rolls back another and never suppresses the results of later files; a run that
fails partway leaves the files it already published changed.

**Failures and skips.** A snapshot the rules will not modify — a malformed annotation region, a protected
build-constraint or directive zone — is skipped as a whole file and reported with its reason, which leaves the run
clean, the exit-status rule of specification section 4.8. A declined placement request is narrower: the file is
still processed and the requests that were placed still apply. A file that could not be loaded, one that does not
parse completely, a provider that failed, a planning or validation refusal on a file the rules would have allowed,
and a refused publication fail that file; `Report.Failed()` reports those and any non-notice diagnostic, and a
conflict is matched with `errors.Is` against `writeback.ErrConflict`.

**Request provider.** Complexity arrives through the request provider `Annotate` is given — in a real run
`annotationplan.Provider` over the analyzed file — and a nil provider is refused before anything is selected or read;
`Strip` needs no analysis at all.

**The report carries what a message needs and retains nothing else**: a display path relative to the base, whether
the file would or did change, the diff, ownership findings, parser diagnostics, placement skips, the net line-count
shift that specification section 5.6 requires an `annotate` message to state, and hard-link reports. It retains no
syntax tree and no whole-file content across the batch; a preview's diff is the one exception. Skip positions name
lines of the annotation-free tree the plan was built from, not of the bytes on disk.

## Budget checks and exemptions

`gobigo check` reuses selection, loading, discovery and analysis, then evaluates the budget and renders the result.

- **`exemption.Recognize`** ([exemption.go](../internal/exemption/exemption.go)) resolves each
  `//gobigo:skip-check <reason>` directive against the comments the parser retained and the snapshot's own bytes,
  reporting the syntax it excludes or the reason it is not a directive. A malformed directive-shaped comment is
  reported rather than dropped, and no bound is inferred from an exclusion. The grammar and its granularities are in
  [check.md](check.md#excluding-expensive-but-necessary-work).
- **`complexityqa`** ([complexityqa.go](../internal/complexityqa/complexityqa.go)) evaluates the established facts
  against one explicitly selected budget as a pure function of its inputs, reading typed growth classes, expressions
  and dimensions rather than the prose of a bound, so a declaration with no evidence is not a constant because its
  reason sounded like one.
- **[`checkreport`](../internal/checkreport/checkreport.go)** maps a completed summary and its
  file metadata to the [versioned JSON contract](check.md#json-reports). Both output formats
  use the same evaluation. The CLI checks for failures before emitting a JSON document.

`compare` takes a separate read-only path. The [decoder](../internal/checkreport/read.go)
checks the schema, validates each bound through the same typed budget rules and checks
the aggregate counts. The [comparison](../internal/checkreport/compare.go) indexes
each side by file and receiver-qualified name and sorts only changed or ambiguous
entries. It never opens a path taken from the report.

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

**[internal/report](../internal/report/report.go)** owns presentation only: display paths, bound rendering,
control-character escaping, and text wrapping. An unsupported bound renders as unknown and never as a constant.
