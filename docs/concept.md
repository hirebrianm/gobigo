# GoBigO design and roadmap

For a first run, see the [quickstart](../README.md#quickstart). The
[analysis guide](analysis.md) describes the implemented rules and their limits.

## 1. Mission

GoBigO shows how individual operations contribute to the time and space complexity of
a Go function. Use that evidence to learn an algorithm, review an implementation or
decide whether a budget finding deserves further investigation.

## 2. Scope and non-goals

GoBigO runs locally without an AI model. It can check individual files or a package directory.
It can add or remove its own comments without rewriting executable code.

Whole-program proofs, arbitrary recurrence solving, general alias and concurrency
analysis, and elapsed-time predictions are outside its scope. When the available
evidence cannot establish a bound, GoBigO explains what remains unknown.

### Source targeting

Commands accept explicit Go files, directories and recursive patterns such as `./...`.
Overlapping targets are deduplicated. An invalid explicit target produces an error.
A standalone file needs neither a module nor a Git repository.

By default each file supplies its own type evidence. With [package analysis](cli.md#package-analysis),
read-only commands can also use active sibling files. Neither mode resolves imports.
Stripping valid annotations needs no type information. Neither editing command rewrites
malformed Go source.

Only selected files are eligible for edits. At or below the resolution base, GoBigO skips
symbolic links. It allows operating-system aliases above the base, such as macOS `/tmp`.
Path checks reduce the risk of concurrent substitution but cannot eliminate it. See the
[architecture guide](architecture.md) for the selection and publication checks.

## 2.1 Complexity QA

[`check`](check.md) compares established costs against an explicit policy. A budget violation
identifies work worth reviewing. It cannot establish that a different algorithm would be correct or
faster. Reports identify the declaration and physical position, give the evidence or explain
uncertainty, and remain deterministic for identical inputs.

The current budget is `--max-time=constant`, an `O(1)` limit per invocation. A pass requires a
supported, unconditional constant bound for each assessed unit. A proven violation outranks
inconclusive findings. Operational failures take precedence over both. Without a selected budget the
command reports an inventory.

A developer can document necessary work with `//gobigo:skip-check <reason>` on a declaration or a
direct statement. The exemption changes the coverage of the check and leaves the analysis intact.
Partial coverage certifies only the remaining statements. Excluding everything leaves no basis for a
pass.

Both CI pipelines run this inventory on GoBigO itself after QA and before the build.
The [self-check](development.md#the-advisory-self-check-trial) stays advisory because single-file
analysis leaves most declaration costs unknown. You can [compare two revisions](check.md#compare-two-revisions)
under a constant-time budget. Other budgets and project-level policy are possible extensions.

## 3. Complexity model

### 3.1 Symbolic input sizes

Input sizes are defined explicitly. Collections use separate variables such as `n = len(values)`,
`m = len(other)` and `k = len(result)`. Independent loop bounds remain independent unless a
relationship is established.

A bound may include constants, sums, products, maxima, logarithms or powers.
The rules solve specific recurrences and summations. Other forms can remain unknown.

### 3.2 Time complexity

Each relevant source node may carry distinct measures.

| Measure | Meaning |
| --- | --- |
| Local time | Cost of the operation itself, per evaluation or execution, excluding separately reported child costs. |
| Inclusive time | Cost of the node and its children per entry into that node, including repetitions within it. |
| Execution frequency | Number of evaluations, executions, or entries within an explicitly stated enclosing scope. |
| Cumulative time | Total cost within that enclosing scope, accounting for execution frequency. |

Execution frequency distinguishes condition evaluation, body execution and loop entry. A branch may
be evaluated on every iteration while one of its bodies is executed only for some inputs. Inclusive
costs and child costs are never summed twice.

An exact count alone cannot establish total time. The analyzer also needs a cost per
execution. In a [halving loop](analysis/recursion.md#halving-an-integer), the update runs
`⌊log₂ N⌋` times. The guard runs once more, even when the loop body never runs.
The report keeps each operation's cumulative cost separate from its individual cost.
Budget checks use the bound for the assessed unit.

For supported nested slice ranges, the lengths at outer entry determine the number of inner body
executions. With lengths `n` and `m`, this count is `n·m`. The sizes can differ, so replacing the
product with a square would require an additional assumption. When each inner statement costs
`Θ(1)`, an inner traversal costs `Θ(1 + m)` including setup and range control. The outer traversal
therefore costs `Θ(1 + n·(m + 1))`. An empty outer slice costs `Θ(1)` regardless of `m`. An empty
inner slice leaves `Θ(1 + n)` work. That `Θ(1 + m)` is reported on the inner range's own entry,
scoped per outer iteration. Each direct statement of the inner body then carries its own cumulative
work, `Θ(n·m)` over `n·m` executions, scoped to one execution of the pair and zero where either
slice is empty.

Best-case, worst-case, expected and amortized bounds describe different mathematical claims. They
are reported only when the analysis supports the stated case. Average or expected behavior requires
a specified probabilistic model. Amortized behavior requires a defined sequence of operations.

The model distinguishes O (upper bound), Ω (lower bound) and Θ (tight bound). A known upper bound
alone is not sufficient evidence for a tight bound.

### 3.3 Space complexity

Space analysis states the memory model and scope. For the abstract model, fixed-width scalar values
occupy constant storage, and input size refers to logical input storage rather than the Go runtime's
process-level memory usage.

| Measure | Meaning |
| --- | --- |
| Auxiliary space | Peak extra working storage, excluding existing input and required output under the chosen convention. |
| Output space | Storage required for the returned or produced result. |
| Total space | Peak logical storage including input, working memory, and output, without double-counting shared storage. |
| Stack space | The part of working storage occupied by the call stack at its peak. |
| Cumulative allocation | Total storage allocated across executions, distinct from peak live storage. |

A local declaration does not imply heap allocation. Copying a slice descriptor and
copying its backing array have different costs. Where the type or runtime model
cannot justify a cost, that measure remains unknown.

The analysis distinguishes retained storage from temporary storage. It does not multiply a
temporary object's space by the loop count merely because it is created in a loop. It also does not
assume an object is released when its lexical scope ends if the available analysis cannot establish
that fact.

### 3.4 Evidence and uncertainty

The report ties each bound to a scope and explains any input sizes, cases and assumptions.

- **Established** means the available evidence supports the bound under the cost model.
- **Conditional** means the bound depends on stated assumptions.
- **Unknown** means the evidence does not justify a bound.

The [annotation format](annotations.md) also allows for estimates. The current analyzer
does not emit them. An expression can have a known cost even if its enclosing statement
or function remains unknown.

## 4. Source annotations

The [annotation specification](annotations.md) defines ownership, placement and safe
editing. Compare the [detail levels](annotations/format.md#25-detail-levels-and-form-selection)
with [worked examples](annotation-examples.md).

GoBigO recognizes reserved markers on standalone line comments. It validates an entire
block before removing it. A comment that shares a line with code is never owned.
When a comment cannot safely precede an expression, use `explain` to inspect its cost.

### Annotation contract

1. Analysis is read-only. Only `annotate` and `strip` can write source files.
2. Annotate and strip preserve executable code and existing human comments.
3. For annotation-free input with no intervening edits, `strip(annotate(original))` restores
   every byte, including whitespace, newline style, byte-order mark and final newline state. The only non-comment line an
   insertion may add is a block's generated separator line. Its ownership is declared by the block's
   `end:sep` marker and validated at removal time.
4. Annotating an already annotated file is idempotent under the same inputs and configuration.
5. Refreshing annotations after edits replaces stale tool-owned annotations. Refresh removes valid
   owned insertions in memory, analyzes the resulting snapshot and writes only when the planned bytes
   differ. No intermediate stripped file is written. Both commands report malformed regions
   and leave affected files unchanged. Ambiguous comments are preserved.
6. Dry-run shows intended edits without writing them. Source writes are atomic per file and preserve
   permissions.
7. Annotations avoid interfering with build tags, compiler directives, `//go:` directives, cgo
   preambles, Go documentation associations and other syntax-sensitive comments.
8. Source edits preserve parseability and the meaning of the program. Tests verify the round-trip
   contract and compare semantic syntax after excluding generated comments and source-position
   differences.
9. Generated files and vendored source are excluded by default. No source outside the requested
   scope is modified.

[Preview the changes](cli.md#annotate-and-strip-commands) before writing them.
When placement would disturb source structure, GoBigO skips the insertion.

## 5. Proposed architecture

The diagram shows how evidence reaches different outputs. Package context is available
only to read-only commands. Annotation planning still uses single-file evidence.
See the [implementation guide](architecture.md) for the current package boundaries.

```mermaid
flowchart TD
    A[CLI and configuration] --> B[Package loading and type information]
    B --> C[Source nodes and analysis context]
    C --> D[Complexity rules and symbolic bounds]
    D --> E[Hierarchical aggregation and evidence]
    E --> F[Analysis results]
    F --> G[Terminal explanations]
    F --> H[Annotation planning]
    H --> I[Preview or reversible source edits]
    F --> J[JSON budget reports]
    J --> K[Comparison across revisions]
```

The implementation uses `go/parser`, `go/ast`, `go/token`, `go/build` and `go/types`.
It does not invoke the Go command to select package files or resolve imports.

Analysis is independent of output formatting. Source edits follow an explicit plan.
Reprinting an entire file could change unrelated whitespace and comments.

## 6. Optimization guidance

The [equal-pair example](analysis.md#equal-pair-scan) trades working storage for fewer
comparisons. Its suggestion explains when a frequency map preserves the result and what
hashing assumptions the expected time requires. It leaves the implementation unchanged.

## 7. Milestones

### M10 — First release candidate

The goal for `v0.1.0-rc.1` is to help Go developers explain a function, preview and
remove complexity comments, and catch regressions in previously proved code.
Dependency loading, additional budgets and repository-wide enforcement are outside M10.

The first unchecked item is next unless a release blocker takes priority. Record
progress, supporting evidence and open blockers here.

- [x] **Measure usefulness.** Pin representative Go projects and record the tool revision,
  commands and results. Measure whole-function bounds separately from statement and storage
  evidence. Check repeatability, runtime, memory and report size. Rank the common reasons
  for unknown results and agree on a short list of improvements with measurable goals.
- [x] **Improve the selected cases.** Check the goals against the same inputs. Review
  supported cases, boundaries and near misses independently. Preserve uncertainty whenever
  the evidence falls short.
- [x] **Verify the review workflow.** From a clean checkout, follow the quickstart, find
  and explain a result in a large report, refresh and strip annotations byte for byte,
  and detect a known regression with `compare --protect-proven`. Freeze features here.
- [x] **Prepare the candidate.** Verify versioned builds and installation on supported
  platforms. Document the release changes, limitations and any deferred improvements.
- [ ] **Audit the candidate revision.** Independently check proofs, budget verdicts,
  deterministic JSON, exit codes and source preservation. Review test coverage and
  performance against the baseline. Confirm [QA and CI](development.md#continuous-integration)
  on the exact revision. Include the commit ID and the **Ready** or **Hold** decision
  in the handoff.

Incorrect established bounds, false budget passes and unsafe source edits block release
at any stage. After the freeze, defer new capabilities and recheck fixes before acceptance.

For a **Hold** decision, leave the audit unchecked, record the blockers and audit the
corrected revision. After a **Ready** decision and acceptance of the candidate, use a
separate documentation commit to check the final item and record the accepted commit ID
here. The audited commit remains the release candidate.

#### Measurement baseline

The baseline was recorded at revision `28de361` on Darwin arm64 with Go 1.27.4. The
binary was built from that revision's sources with
`go build -trimpath -o <binary> ./cmd/gobigo`. Hold source revisions fixed when
comparing a later binary. Each group received one combined invocation of
`gobigo check --package --json --max-time=constant <targets>`, which exited `3` on
every row, and `gobigo explain --package <targets>`, which exited `0`. Each command
ran once as a warmup followed by three timed runs into files. The tables report the
median wall time, the maximum child peak RSS and the stdout byte count. Repeated runs
produced identical stdout, stderr and exit status.

| Group | Targets | Declarations | Established | Conditional | Unknown | Statement headers with a bound | Declarations with space |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | GoBigO itself | 1694 | 60 | 91 | 1543 | 1483 of 14370 | 0 |
| 2 | Selected `GOROOT/src` directories | 476 | 53 | 4 | 419 | 834 of 3268 | 4 |
| 3 | Selected module roots | 1345 | 100 | 18 | 1227 | 936 of 8096 | 0 |

Group 1 is this repository's `cmd/...` and `internal/...` at `28de361`. Group 2 is
the nonrecursive directories `slices`, `strings`, `bytes`, `sort`, `strconv`,
`encoding/json` and `math/bits` under the Go 1.27.4 `GOROOT/src`. Group 3 lists module
root directories only (nonrecursive, from the local Go module cache), namely
`github.com/google/uuid@v1.6.0`, `github.com/spf13/cobra@v1.10.2`,
`github.com/spf13/pflag@v1.0.10`, `github.com/BurntSushi/toml@v1.6.0` and
`github.com/buger/jsonparser@v1.6.1`.

Declaration counts come from the `check` JSON report, which counts each declaration
once. Statement bounds and space rows were counted in the `explain` output. Count a
`statement, line L:C:` header with a reported bound, including a conditional bound,
when exactly four leading spaces precede it, and count space evidence as four-space
`additional space:` rows.

| Group | check | explain |
| --- | --- | --- |
| 1 | 116.2 ms, 131.12 MiB, 980075 B | 201.3 ms, 122.17 MiB, 7186670 B |
| 2 | 36.5 ms, 21.30 MiB, 237362 B | 56.0 ms, 22.64 MiB, 1628116 B |
| 3 | 64.0 ms, 35.81 MiB, 690051 B | 104.9 ms, 39.45 MiB, 3333828 B |

Across the 3189 unknown declarations, the most common first reported obstacles,
after stripping the declaration prefix, splitting at the first semicolon and
normalizing variable and call names within the same wording, are non-fixed-width
storage (983), unrecognized enclosing branch context (701) and an unresolved call
through a name (533). The categories overlap in underlying cause, and the counts do
not imply that every unknown is solvable.

These are observations of this sample, and target paths affect the reported byte
sizes.

The M10 goals are this bounded selection of improvements, to be checked against the
same pinned sources above. Preserve the baseline proofs and never trade soundness for
counts:

- at least 100 additional bounded statements from literal string returns common in branches
- 10 more whole-declaration time bounds from scalar stores through pointers followed by
  returning a converted pointer
- 8 more declarations with storage evidence for simple field getters

#### Improvement and review evidence

At `bed1460`, on the identical baseline sources, the bounded statements from literal
string returns grew by 220, 7 and 91 in groups 1, 2 and 3, which is 318 more.
Fourteen further declarations became established from scalar stores through a pointer,
all of them in `pflag`, and their stores and returns added 28 statement bounds. That is
346 more bounded statements overall. Declarations with space evidence grew by 0, 1 and
10, which is 11 more getters. No statement bound, storage proof or declaration proof was
lost. The totals are now 227 established, 113 conditional and 3175 unknown of 3515. The
gains are concentrated in one shape of code and do not generalize. Supported cases,
boundaries and near misses were reviewed independently, and uncertainty stays wherever
the evidence falls short.

At `b67f9cb`, from a clean source export on macOS arm64, the quickstart and an isolated
install worked. The [report navigation example](cli.md#finding-a-declaration-in-a-large-report)
located `compareStatus` in a 124627-line report. Eighteen annotation round trips covered
six fixtures at the default, summary and educational levels, including CRLF endings, a
byte-order mark and a missing final newline, with stable refresh and byte-exact strip.
`compare --protect-proven` returned `0` for an unchanged pair, `3` for a lost proof and
`2` for a newly proved traversal over the constant budget alongside an unknown. Features
are frozen here.

A later independent reproduction found a false proof in both of the new whole-declaration
rules. A target or receiver declared over a type the checker rejected — `type Count Base`
where `Base` is itself faulty — still stated its bound, because only the directly diagnosed
specification was refused and the checker holds a usable object for the derived name. Both
rules now close the broken-name index over the declarations that read a faulty name. The
results lost are exactly those of the derived declaration: for the pointer-initialized scalar
form the initializer time becomes unknown and the store and return statements lose their
bounds with it, and for the field getter the receiver loses its space record while a time
bound proved independently of the receiver type may still stand. Independent proofs beside
the defect are unchanged. The audit stays unchecked and the decision stays **Hold** until the
corrected revision is audited.

A further reproduction on `3a94f7b` found a false pass in the selected-file guard. Two files
compose the defect: `ops.go` holds `func Equal() bool { return true == false }`, which alone reads as a
comparison of the two predeclared Boolean constants, and `names.go` holds the package-level
`var true, false string`, so the checker resolves both names to strings and equal-length strings can
still cost a linear comparison. The guard now records the package-level declarations that hide `true`
or `false` — a variable, constant, type definition or plain function, never a method or field — and the
uses that reach them through the universe objects the checker resolved, then withholds the affected
bounds and names a hidden Boolean constant apart from a hidden type. Only those two names qualify.
A local shadow stays inside its own scope and does not hide the constants for the rest of the package.
Selecting a single file keeps its isolated proof, and `--package` resolves the shadow as it does for a
type. The audit stays unchecked and the decision stays **Hold** until the corrected revision is audited.

A further reproduction on `eba365b` found the same two rules reading too little of the declaration
graph. The closure followed only a whole right-hand-side name, so `type Count Base[bool]` over a
faulty generic `Base`, or `type Count Pair[int, Broken]` over a faulty `Broken` in a type argument,
still proved its bound, and a getter over a rejected alias kept its space record over the sound
struct that alias unaliases to. Widening that walk to a few right-hand-side shapes is not enough
either: `type A = []Broken` over the same faulty `Broken` left `type Count Wrap[A]` and a getter
over `type R V[A]` proved, because the slice shape was skipped before the names inside it were read.
The closure now reads every type name a right-hand side spells, whatever that shape and with nested
arguments included, and stops only at a struct body, where a field merely mentions a name instead of
deriving from it. The field getter reads the name its receiver spells as well as the type that name
unaliases to. No new shape is accepted and no proof is withdrawn from a declaration the fault does
not reach: a healthy instantiation of the same base keeps its proof, and so does a getter over a
struct that only mentions a separately faulty type name in one field, since the checker reports no
problem in that struct itself. A fault reported inside the struct spec still suppresses its space.
The audit stays unchecked and the decision stays **Hold** until the corrected revision is audited.

A further reproduction on `5432db6` found the selected-file guard tracking type declarations that hide a
predeclared type and, in every declaration form, declarations that hide one of the two Boolean constants,
and reading nothing else of the universe. Three more pairs compose the defect, and each is valid Go: `ops.go`
holds `var x, y = int(1), int(2)` with `func Eq() bool { return x == y }` and `names.go` holds the
package-level `var int = func(n int64) string { return "z" }`; `var x, y = len("a"), len("b")` reads a
function a sibling replaces with `var len = func(s string) string { return s }`; and `const k = iota` reads
a counter a sibling replaces with `const iota = "abc"`. Each pair keeps `var A, B = &x, &y`, so the mutable
globals take the type the sibling gives them and `Eq` no longer compares what the isolated proof read.
The guard now records a package-level declaration of any predeclared name — a variable, constant, type
definition or plain function, never a method or field — and every use that reaches it through the universe
objects the checker resolved, carried through same-file variables, constants and functions alike. Each clause
names the kind it hides. A local shadow still stays inside its own scope. Selecting a single file keeps its
isolated proof, and `--package` resolves the shadow as it does for a type. The audit stays unchecked and the
decision stays **Hold** until the corrected revision is audited.

A review of that guard found one more valid pass, because the universe's zero value was still not recorded.
`ops.go` holds `func pick[T any](a *T, v T) T {return v}` with `var x, y = pick(nil, 1), pick(nil, 2)`,
`var A, B = &x, &y` and `func Eq() bool {return x == y}`, which passes on the selected file because the
argument is that zero value and `pick` infers `int`; `names.go` holds `var nil *any`, so in the package the
same call infers `any` and `Eq` can compare two dynamic strings. The guard now records a package-level
declaration of the zero value as well and names it a predeclared zero value, while the helper's exclusion,
the unrelated bounds and any proven violation keep their precedence. The audit stays unchecked and the
decision stays **Hold** until the corrected revision is audited.

The candidate audit found a further false pass in physical source selection on file systems that accept
more than one spelling for one directory entry, such as the macOS default: a target spelled with an
alternate case selected the entry under the caller's spelling, so overlapping spellings duplicated
findings, the file-mode guard grouped two spellings of one directory as different directories, and package
mode skipped an active file whose stored spelling differed. Selection now maps every resolved component to
the stored spelling of the entry it denotes, on file-system identity evidence rather than a platform
assumption, and refuses with a selection error where the evidence cannot settle a spelling: a name shared
by several entries at once, one the directory listing does not hold and its entries cannot place, or two
spellings of one directory — at any depth — or of one file under one parent that cannot be listed. A
refused path stays out of the selection and so out of the write scope, while other selected files are
unaffected. The audit stays unchecked and the decision stays **Hold** until the corrected revision is
audited.

A further reproduction on `eb82458` found the selected-file guard following a method call only when the checker
resolved the selector to the declared method. `ops.go` holds `type Box[T any] struct{}` with
`func (Box[T]) Get() (z int) {return}`, `var x, y = Box[bool]{}.Get(), Box[bool]{}.Get()`, `var A, B = &x, &y`
and `func Eq() bool {return x == y}`, and `names.go` holds `type int = string`, so in the package `x` and `y` are
strings and the comparison can cost a linear scan, while the selected file passed. A selection over an
instantiated generic type resolves to an instantiated method object no declaration indexes, so the edge to `Get`
was lost; a bound method value and a method expression lost it the same way. The guard now recovers the declared
owner of a method reference by object identity, never by spelling, on both the selector and the identifier route.
The exclusion of `Get` itself, `ops.go` alone and the `--package` verdict are unchanged, and a value that comes
from an unrelated declaration keeps its own bound. The audit stays unchecked and the decision stays **Hold** until
the corrected revision is audited.

A further reproduction on `eb82458` found the stored-spelling mapping applied to only one half of a report: a shell
exports the working directory in `$PWD` as the user typed it, so from a directory whose stored name differs in case
the selected path carried the stored spelling while the base it is reported against kept the typed one, and the
relative path climbed out of its own base. Every source command named the absolute path instead — the check report in
text and JSON, package mode, the analysis heading and the `annotate --dry-run` diff header. The base is now named
with the same mapping selection uses, keeping the validated spelling where no listing settled a component; and where
that leaves a base a differently spelled path can denote, the identity of the one directory the two share at the
base's own depth decides — a path naming that directory, the directory itself included, is rendered relative and a
path outside it stays absolute. Selection, the write scope, the traversal, the exit codes and the report schema are
unchanged. The audit stays unchecked and the decision stays **Hold** until the corrected revision is audited.

#### Candidate preparation and release notes

Independently, from a clean export of `17a2fef` with Go 1.27.4, the versioned binary was
built and installed to an isolated `GOBIN` on macOS arm64 and in an offline Alpine Linux
arm64 container with `CGO_ENABLED=0`. Each platform ran the [build and version checks](cli.md#building-and-running-the-cli)
and verified `--version` and `--help`, a constant budget check and a protected comparison
over unchanged reports, and annotation refresh with byte-exact strip. The container built
with `go build` directly using the same flags as `make build`. This evidence covers those
two platforms only.

This first candidate offers time and space explanations for Go functions, reversible
complexity annotations, constant budget checks with cross-revision comparison and proof
protection, and read-only package analysis. M10 adds three improvements. Per-execution
statement bounds now cover the [local cost of a string literal return](analysis/functions.md#local-cost-of-a-literal-return).
Whole-declaration time bounds now cover
[initializing a scalar through a pointer](analysis/values.md#initializing-a-scalar-through-a-pointer).
Whole-declaration storage evidence now covers
[declaration storage for a pointer-receiver field getter](analysis/storage.md#declaration-storage-for-a-pointer-receiver-field-getter).
Work that the evidence does not prove stays unknown, and imports are never loaded. The
improvements deferred at the M10 boundaries recorded above stay out of this candidate.

The decision is **Hold**. An independent audit and an authoritative GitLab CI run on this
exact revision are still pending.

### Completed milestones

The reference examples through M6 are implemented.

- M1 — [reversible annotations](annotations/examples.md#71-round-trip-before-annotated-stripped),
  the [public CLI](cli.md) in M1.5, and [budget checks and exemptions](check.md) in M1.6.
- M2 — loop reference cases for linear traversal, independent nested ranges, indexed products and
  guarded increments. See [loop cost accounting](annotations/model.md#37-loop-cost-accounting),
  [logarithmic iteration](annotations/examples.md#74-logarithmic-iteration) and
  [nested loops](annotations/examples.md#75-nested-loops-over-independent-input-collections).
- M3 — logical storage for scalar functions, slice sums, clones, temporary buffers and frequency maps.
  See [logical storage](analysis/storage.md#logical-storage) and
  [slice allocation and copying](annotations/examples.md#76-slice-allocation-and-copying).
- M4 — calls and composition for slice descriptor reads, same-file scalar leaves and the two
  documented standard operations. See [slice capacity](analysis/values.md#slice-capacity),
  [one call, one leaf](analysis/functions.md#one-call-one-leaf) and
  [two modeled standard operations](analysis/functions.md#two-modeled-standard-operations).
- M5 — recursion and richer bounds, including halving recursion, equal-pair scans, first-match
  cases and binary carries. See [one halving recursion](analysis/recursion.md#one-halving-recursion),
  [equal-pair scan](analysis.md#equal-pair-scan),
  [first-match scan](annotations/examples.md#73-linear-traversal-with-early-return-and-input-dependent-paths)
  and [amortized time for binary carries](analysis/recursion.md#amortized-time-for-binary-carries).
- M6 — educational guidance and runnable exercises. See the
  [example catalog](../examples/README.md), the
  [map-based trade-off](annotations/examples.md#77-map-based-optimization-and-time-space-trade-off) and
  [section 6](#6-optimization-guidance).

The [analysis guide](analysis.md) groups supported patterns by topic and explains
the assumptions and limits of each rule.

#### M6.5 through M9

- **M6.5** adds [read-only package analysis](cli.md#package-analysis). Sibling files
  can resolve aliases and [scalar calls](analysis/functions.md#one-call-one-leaf). Imported
  dependencies and test packages remain outside this mode.
- **M6.6** covers [scalar conversions](analysis/values.md#fixed-width-scalar-conversions),
  [direct returns](analysis/functions.md#direct-returns-of-existing-values),
  [nil comparisons](analysis/branches.md#comparisons-with-nil) and
  [rune counts](analysis/values.md#counting-runes-in-a-string).
- **M6.7** covers [sequential traversals](analysis/loops.md#two-sequential-traversals),
  [fixed work per element](analysis/loops.md#fixed-work-per-slice-element),
  [iterative binary search](analysis/search.md#iterative-binary-search) and
  [a direct call to a slice scan](analysis/functions.md#returning-the-result-of-a-slice-scan).
- **M7** adds [JSON budget reports](check.md#json-reports),
  [comparison across revisions](check.md#compare-two-revisions) and an optional
  [Make target for local and CI reports](development.md#save-a-complexity-report).
- **M8** reduces the cost of reading large reports and adds
  [fuzz tests for JSON input and annotation removal](development.md#exercise-difficult-inputs).
  Validation includes the Go standard library, command-line tools and third-party packages.
- **M9** simplifies the [quickstart](../README.md#quickstart) and makes the CLI report
  an error when it cannot write a complete report. The analyzer now recognizes
  [decreasing recursion](analysis/recursion.md#decreasing-by-one),
  [fixed-base digit loops](analysis/recursion.md#fixed-base-digit-loops),
  [direct `return nil`](analysis/functions.md#direct-returns-of-existing-values) and
  [a fixed number of calls to a slice scan](analysis/functions.md#a-fixed-number-of-scans).

Later work expanded [search analysis](analysis/search.md), [guarded returns](analysis/branches.md)
and [access to strings, slices and maps](analysis/values.md). See the
[analysis topics](analysis.md#the-supported-rules) for the current rules and examples.

## 8. Initial correctness strategy

Correctness starts with independently reasoned expectations. The [example catalog](../examples/README.md)
pairs small Go programs with expected symbolic bounds, scope, case and assumptions stated outside
the analyzer. Its tests check both the algorithms and the analyzer's results on the actual files.

These properties guide test design. Use a positive fixture and a near miss for each
rule. A test expectation for a proposed rule does not imply that the analyzer proves it.

| Fixture | Expected property under its stated cost model |
| --- | --- |
| Fixed-width arithmetic | Constant local time and additional storage. |
| Short-circuit boolean predicate | Θ(1) when both operands have constant cost, retaining any assumptions from either side. |
| [Integer switch](analysis/branches.md#one-flat-integer-switch) | Θ(1) per invocation when a single switch selects a literal label from fixed integer cases. |
| [Scalar guards](analysis/branches.md#one-scalar-guard-return) and [early returns](analysis/branches.md#several-early-returns) | Θ(1) when the source fixes the number of guards and every condition and return takes constant time. |
| [Fixed-count loop](analysis/loops.md#fixed-count-loops) | Θ(1) per entry when a literal or named constant fixes the count and the body leaves the index alone. [One fixed loop per slice element](analysis/loops.md#fixed-work-per-slice-element) takes Θ(1 + n) overall. |
| Slice length and [indexing](analysis/values.md#indexing-slices-and-arrays) | Constant local cost for ordinary supported operations. |
| Linear traversal | `Θ(1 + n)` including setup for a constant-cost body. |
| Independent nested traversals | `Θ(1 + n·(m + 1))` with setup and a constant-cost inner body. |
| Indexed first match | Best Θ(1), worst Θ(1 + n), conditional on built-in len. |
| [Range membership](analysis/search.md#testing-membership) | Both cases established. Best Θ(1), worst Θ(1 + n) in elements or string bytes. |
| [Iterative binary search](analysis/search.md#iterative-binary-search) | Best Θ(1), worst Θ(1 + log₂(1 + n)), conditional on built-in len. |
| Binary carries | For n > 0, fewer than n successful inner iterations across n operations. Θ(1) amortized per operation. |
| Triangular traversal | Θ(1 + n²) assuming built-in len. Exactly n(n-1)/2 comparisons and at most as many increments. |
| [Safe doubling loop](analysis/recursion.md#safe-doubling-loops) | `Θ(1 + log₂ N)` for `N = max(1, n)`; the halved guard keeps every doubling inside the type's range. |
| Conditional increments | Constant cost each time, with a cumulative upper bound that may be loose. |
| Output slice creation | Θ(n) logical output storage, separate from auxiliary space. |
| Unknown call or data-dependent loop | Explicit uncertainty instead of an invented bound. |

Test standalone files, overlapping selections, directories, recursive patterns and invalid
paths. Include an unresolved sibling call. The unselected sibling must remain byte-identical.
Check partial results, read-only previews and stripping without dependency resolution.

The [annotation acceptance matrix](annotations/verification.md#9-acceptance-test-matrix) covers round trips,
idempotent refresh, malformed markers and preservation of comments, syntax and formatting.
Use table-driven tests, real-file integration tests and property checks. Compile the fixtures
before and after editing. Include race detection and static checks in [QA](development.md).

## 9. First demonstration

[Run the examples](../examples/README.md) to compare two ways of counting equal pairs.
The walkthrough builds the CLI, explains the cost of each approach, previews educational
comments and tests both algorithms. See the [round trip](annotations/examples.md#71-round-trip-before-annotated-stripped)
for a byte-by-byte example of adding and removing annotations.
