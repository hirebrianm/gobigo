# GoBigO: Initial Project Concept

**Status:** Design document for the project's direction. The annotation format and lifecycle it points to are
specified in [annotations.md](annotations.md) and are implemented in the internal packages, together with the first
conservative constant-time analysis engine in `internal/analysis` and the mapping of its results onto annotation
requests in `internal/annotationplan`, and the read-only budget evaluation in `internal/complexityqa`. The public
`analyze`, `explain`, `check`, `annotate`, and `strip` commands are implemented. [README](../README.md) is the current
status reference.

## 1. Mission

GoBigO is a source-level algorithmic complexity analyzer and educational toolkit for Go. Its distinguishing feature
is an explainable, hierarchical account of how individual operations contribute to the time and space complexity of
a function.

The project should be useful to developers learning algorithms, reviewing existing implementations, preparing for
technical interviews, or evaluating generated code. It should also provide a foundation for automated complexity
checks without compromising the accuracy or educational value of its results.

## 2. Scope and non-goals

The first implementation targets statically analyzable Go source and a small set of well-understood language
constructs. It should run locally, work without an AI model, and provide reversible annotations as its primary
demonstration.

The initial implementation will not attempt whole-program proof, arbitrary recurrence solving, general alias
analysis, comprehensive concurrency analysis, automatic code rewriting, or empirical timing predictions. No feature
should imply that an exact bound can always be derived from arbitrary Go programs.

Support for these areas can be considered when the underlying analysis model and tests justify expansion.

### Source targeting

All source-oriented commands must use consistent target selection. Support explicit `.go` file paths, multiple
explicit files, package directories such as `.`, and recursive package patterns such as `./...`. Deduplicate
selected files when targets overlap. An invalid explicit file target must produce an actionable error.

A standalone Go file must be analyzable and annotatable without a `go.mod` file or Git repository. The loader
should use package and type information when available and fall back to supported syntax-based analysis when it is
not. Missing type information or unresolved calls must be reported as limitations, never assumed constant-time.
Malformed source must not be rewritten by annotation operations.

Separate the analysis context from the selected output and edit targets. Package siblings and dependencies may be
inspected to resolve calls and types, but reports and generated source edits must be scoped to the requested files
or packages. Explicitly selecting one file must not modify its siblings, dependencies, module files, or other source.
The strip command must not require successful type checking or dependency resolution to remove valid tool-owned
annotations safely.

The selected file set therefore bounds **modification**, not analysis. It is the maximum set of files a command may
write, and nothing more: loading related source to resolve types and calls is read-only and never extends it. Any
later scope limit on what may be *read* would be a separate decision, and must not be inferred from the modification
scope.

Target selection resolves every path to a physical path before using it, and reports rather than follows any symbolic
link at or below the resolution base. Conventional operating-system path aliases above the base — macOS `/var` and
`/tmp`, for instance — are accepted, since refusing them would make the tool unusable on such systems. This policy is
static: it describes the file system at resolution time and does not defend against a path being replaced
afterwards. The read-only commands are unaffected by that gap, because they read and never write. The write path
re-validates the resolved path and holds the target open before it renames, which reduces the window for a
substitution but does not close it.

## 2.1 Complexity QA

`check` evaluates complexity read-only and reports a result suitable for continuous integration, for a single file, a
package, or a whole project recursively. It reads each selected file once, analyzes it in isolation, and evaluates the
named declarations against a budget the caller selected explicitly on the command line; there is no project-level
policy file and no source-level budget directive. A developer may exclude expensive but necessary work from a check
with the `//gobigo:skip-check <reason>` directive, which removes a unit from evaluation at the granularity of one
declaration or one direct statement. A declaration is excluded one way or the other, so a doc-group directive and a
statement directive of the same declaration overlap and fail the run. An exclusion is not a bound: it changes nothing
the analysis reports about a unit's cost, and it never grants coverage the analysis did not establish.

Each evaluation reaches one of three outcomes: **pass**, when a budget was selected and every evaluated named
declaration is within it; **needs improvement**, when at least one is proven to exceed its budget; and
**inconclusive**, when nothing was evaluated, a bound could not be compared with the budget, or a file could not be
evaluated. A pass over a partially checked declaration — one a directive narrowed to its remaining direct statements —
is reported as partial coverage: it certifies the statements that were assessed and not the declaration they sit in.
A selection every part of which is excluded by directive has nothing to evaluate and is inconclusive. Findings name the
declaration, its physical position, the bound the analysis established, and the reason a
bound is unknown or conditional, so a report is actionable. Results are deterministic for identical source and
configuration, and exit statuses distinguish the outcomes so the command is usable from the Makefile and from CI. A
usage, target, load, parse, analysis, or output failure — including an attempted exclusion that is not a valid
directive — is a fourth result that outranks the three.

A pass requires evidence, not the absence of a complaint. A declaration is within budget only when its bound is an
established inclusive constant with real evidence and no assumption; a missing, unknown, conditional, inconsistent, or
incomparable bound is inconclusive, and a file that could not be evaluated keeps the run inconclusive without erasing
the findings the files that did load produced.

Two limits are deliberate. A high complexity class is not by itself poor code — an algorithm may be genuinely
necessary — so `check` reports a budget violation, never a quality judgement. And an unknown bound is never a pass:
inconclusive is its own outcome, because treating "could not determine" as success would let the check certify
nothing. GoBigO must not claim algorithmic optimality without evidence.

Status: `check` is implemented with the constant time budget of `O(1)` per invocation, selected with
`--max-time=constant`, which is the only budget this release supports. The flag's value is that ASCII token and never a
mathematical expression: `Θ(1)` is the measured tight bound the analysis reports and `O(1)` is the upper limit it is
compared against. Without the option no policy is selected, nothing is evaluated against one, and the run is
inconclusive. A file the type checker reported a problem in is not fully evaluated, so it keeps the run inconclusive
rather than failing it. A proved linear slice traversal, logarithmic integer-halving loop or nested slice
traversal exceeds the constant budget only when its bound covers the entire declaration. The comparator groups
nested ranges with polynomial growth and retains both input sizes in reports.

Explicit budgets beyond the constant one, policy configuration, and complexity regression detection across revisions
follow incrementally. `check` is independent of the required QA workflow: no build gate depends on it.

`make complexity-check` is the M1.6 advisory self-check trial, and it is deliberately narrow. It builds the current
revision's CLI into a fresh private temporary directory, runs `gobigo check ./...` over GoBigO's own source with no
budget selected, and removes that directory on every exit path. It selects no policy and certifies nothing: with no
budget the run is a bare inventory of the declarations and the bounds the analysis established for them, and the
report states that plainly. It writes nothing to the repository, uses neither `./bin` nor an installed `gobigo`,
needs no QA tool, and reaches no network. Its build is isolated from the surrounding environment: the toolchain is
pinned to the installed Go, no `go.work` may join the build, and the module store is read-only and offline.

The target distinguishes the outcomes the command defines. Statuses 0, 2, and 3 — pass, proven violation, and
inconclusive — are the advisory results of the trial, so the target prints the numeric status and its meaning and
succeeds; status 3 says plainly that no budget was applied, so every inventoried declaration is inconclusive. Status
1, and every other unexpected status, means the trial itself broke and the target fails. Both commands capture their
status with an explicit conditional rather than a bare assignment after the command, so the target behaves the same
whatever the recipe shell's errexit setting is, and make reports its own status for a failing recipe line rather than
the command's, so callers read the labeled status line rather than make's exit status.

Both CI pipelines run the trial in a separate job after QA passes. A QA failure skips the trial and build.
The build waits for the trial to finish and can proceed if the trial fails. Failures retain their exit status
and diagnostics. The job filters report output and prefixes failure lines to keep them separate from CI commands.

The trial inventories declarations without selecting a budget. Single-file analysis leaves most bounds unknown.
Before enforcing a budget, measure how many bounds the analyzer establishes and how often results remain
inconclusive across repeated runs. Enforcement needs enough coverage to make a passing result meaningful.

## 3. Complexity model

### 3.1 Symbolic input sizes

Input sizes must be defined explicitly rather than treating all collections as the same variable. For example, n =
len(values), m = len(other), or k = len(result). Independent loop bounds remain independent unless a relationship
can be established.

A symbolic expression system should eventually support constants, variables, sums, products, maxima, logarithms, and
powers. Bounds should be simplified conservatively. Summation and recurrence analysis can be introduced as dedicated
capabilities.

### 3.2 Time complexity

Each relevant source node may carry distinct measures:

| Measure | Meaning |
| --- | --- |
| Local time | Cost of the operation itself, per evaluation or execution, excluding separately reported child costs. |
| Inclusive time | Cost of the node and its children per entry into that node, including repetitions within it. |
| Execution frequency | Number of evaluations, executions, or entries within an explicitly stated enclosing scope. |
| Cumulative time | Total cost within that enclosing scope, accounting for execution frequency. |

Execution frequency must distinguish condition evaluation, body execution, and loop entry. A branch may be evaluated
on every iteration while one of its bodies is executed only for some inputs. Avoid summing inclusive costs and child
costs twice.

A frequency is reported separately from every bound and is never folded into one. An exact body count of a bounded
range loop is one such frequency: it states exactly how many times the body is entered per entry into that loop, and
the cost of the loop and of the enclosing function remain their own separate results, established only when the
composition between them is.

Cumulative time is the measure that count makes available, and it is reported as its own quantity beside a statement's
inclusive bound rather than folded into it. For a direct statement of a proved body the two are the statement's own
`Θ(1)` per execution and its total over one entry into that loop, which is the count times that cost: `Θ(n)` for
an accumulator, and zero work over a zero-length input, where the statement executes not at all. A proved halving
loop's two operations are counted the same way, and each report separates the exact count from the growth: the
halving step runs `⌊log₂ N⌋` times and grows as `Θ(log₂ N)`, doing nothing where the parameter starts at one or below,
and the comparison runs `⌊log₂ N⌋ + 1` times and grows as `Θ(1 + log₂ N)`, never zero, because the comparison that
fails is evaluated even there. The halving step is a statement, so its total is an annotation field, while the
comparison's stays in the report, where the loop already states that count. The enclosing loop and declaration keep
their own bounds, so no inclusive cost is counted twice, and a cumulative total is never an inclusive time or a
budget input.

For supported nested slice ranges, the lengths at outer entry determine the number of inner body executions.
With lengths `n` and `m`, this count is `n·m`. The sizes can differ, so replacing the product with a square
would require an additional assumption. When each inner statement costs `Θ(1)`, an inner traversal costs
`Θ(1 + m)` including setup and range control. The outer traversal therefore costs `Θ(1 + n·(m + 1))`.
An empty outer slice costs `Θ(1)` regardless of `m`. An empty inner slice leaves `Θ(1 + n)` work.
That `Θ(1 + m)` is reported on the inner range's own entry, scoped per outer iteration. Each direct statement of
the inner body then carries its own cumulative work, `Θ(n·m)` over `n·m` executions, scoped to one execution of
the pair and zero where either slice is empty.

Best-case, worst-case, expected, and amortized bounds describe different mathematical claims. They should be
reported only when the analysis supports the stated case. Average or expected behavior requires a specified
probabilistic model; amortized behavior requires a defined sequence of operations.

The model should distinguish O (upper bound), Ω (lower bound), and Θ (tight bound). A known upper bound alone is not
sufficient evidence for a tight bound.

### 3.3 Space complexity

Space analysis should state the memory model and scope. For the initial abstract model, fixed-width scalar values
occupy constant storage, and input size refers to logical input storage rather than the Go runtime's process-level
memory usage.

| Measure | Meaning |
| --- | --- |
| Auxiliary space | Peak extra working storage, excluding existing input and required output under the chosen convention. |
| Output space | Storage required for the returned or produced result. |
| Total space | Peak logical storage including input, working memory, and output, without double-counting shared storage. |
| Stack space | Peak call-stack storage, including recursion when supported; a component of working storage. |
| Cumulative allocation | Total storage allocated across executions, distinct from peak live storage. |

Local declarations are not necessarily heap allocations. Copying a slice descriptor is different from copying its
backing array. String comparisons, array assignments, interface operations, append growth, maps, and calls must be
analyzed with type and runtime assumptions where needed.

The tool must not multiply a temporary object's space by the loop count merely because it is created in a loop. It
must distinguish retained storage from temporary storage. Conversely, it must not assume an object is released when
its lexical scope ends if the available analysis cannot establish that fact.

### 3.4 Evidence and uncertainty

Each reported bound should carry its scope, size variables, case, evidence, assumptions, and analysis status:

- Established: supported by the implemented rules under the explicitly stated cost model.
- Conditional: valid provided listed assumptions or preconditions hold.
- Estimated: a heuristic result, clearly labeled and never represented as established.
- Unknown: the analyzer does not have sufficient evidence to justify a classification.

Unsupported constructs must not silently be treated as O(1). A known portion of an expression or function can be
reported separately when another portion is unknown. Confidence is categorical evidence, not an invented numerical
probability.

## 4. Source annotations

Source annotation is a first-class feature, not a wrapper around a function-level linter.

GoBigO should support function summaries and progressively more detailed annotations for declarations, assignments,
expressions, calls, loops, branches, and returns. Every supported operation should be attributable to a source
location, with an explanation of its local and relevant cumulative cost.

The format is settled in [annotations.md](annotations.md) and is summarized here. Generated annotations are `//`
line comments built from a reserved `gobigo` token. A declaration summary is a delimited block opened by
`gobigo:begin` and closed by `gobigo:end` — or by `gobigo:end:sep`, which additionally owns the single blank
separator line that follows the block; **every content line inside the block carries its own field marker**
(`gobigo|`), with `gobigo+` for continuation lines. A per-statement annotation is a single compact line whose
marker is `gobigo` followed by a space. Ownership is therefore decided per line from the comment text alone, so
a comment a human writes between two GoBigO markers is detected as unexpected and the whole block is reported
and preserved rather than silently absorbed. Ordinary human comments are never inferred to be generated simply
because of their wording, and a comment that shares a physical line with source code or with another comment is
never owned — only indentation may precede an owned line comment.

The specification defines the compact and block annotation forms, the ownership grammar and its three-way
classification (owned, malformed, near-miss), the complexity information model, the byte-level round-trip model
including generated separator lines, the in-memory refresh lifecycle, placement and safety rules, target
selection, worked examples, and the acceptance test matrix. Its format, ownership discovery, stripping,
serialization, placement, insertion, and refresh lifecycle are implemented in the internal packages and exercised
by tests, as is the complexity analysis they consume and its mapping onto annotation requests. The public `annotate`
and `strip` commands now drive that lifecycle over selected files, and the read-only `check` command evaluates
selected declarations against an explicitly selected budget.

### Annotation contract

1. Analysis is read-only unless an explicit annotation or strip command is invoked.
2. Annotate and strip must preserve executable code and existing human comments.
3. For unchanged files, `strip(annotate(original))` must restore the original bytes, including whitespace, newline
   style, byte-order mark, and final newline state. The only non-comment line an insertion may add is a block's
   generated separator line, and its ownership is explicitly declared by the block's `end:sep` marker and
   validated at removal time, never inferred from adjacency.
4. Annotating an already annotated file must be idempotent under the same inputs and configuration.
5. Refreshing annotations after edits must replace stale tool-owned annotations, not duplicate them. Refresh works
   by removing valid owned insertions in memory, analyzing the resulting snapshot, and writing only when the
   planned bytes differ; no intermediate stripped file is written. Malformed or ambiguous ownership markers must be
   reported rather than removed speculatively, and a file containing a malformed region is conservatively skipped
   for modification by both commands.
6. Dry-run must show intended edits without writing them. Source writes should be atomic per file and preserve
   permissions.
7. Annotations must avoid interfering with build tags, compiler directives, `//go:` directives, cgo preambles, Go
   documentation associations, and other syntax-sensitive comments.
8. Source edits must preserve parseability and the meaning of the program. Tests must verify the round-trip contract
   and compare semantic syntax after excluding the generated comments and source-position differences.
9. Generated files and vendored source should be excluded by default. No source outside the requested scope should be
   modified.

Some Go expressions cannot safely receive their own preceding comment. In those cases, report subexpression costs in
a structured annotation at the enclosing statement or in the terminal report. Do not restructure source merely to
place a comment. The tool should explicitly report any source region it skips.

## 5. Proposed architecture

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
    F --> J[Future structured reports and integrations]
```

Use Go's existing compiler and tooling infrastructure where appropriate:

- `go/parser`, `go/ast`, and `go/token` for syntax and source positions.
- `go/types` and `golang.org/x/tools/go/packages` for resolved symbols, types, and package loading.
- `golang.org/x/tools/go/analysis` as a possible integration layer for analysis tooling.
- Control-flow graphs and SSA only when a supported analysis feature requires them.

The analysis engine should be independent of CLI output and annotation formatting. Source rewriting should consume
an explicit edit plan rather than regenerate the complete file through an AST printer. Reprinting can change
unrelated whitespace and comments, which would violate the round-trip requirement.

The following is a proposed starting layout, not a requirement to create every directory or interface before the
implementation needs it:

```text
gobigo/
├── cmd/gobigo/          Command-line entry point
├── internal/analysis/  Analysis rules and result aggregation
├── internal/annotate/  Source edit planning and reversible annotations
├── internal/report/    Human-readable analysis output
├── examples/           Educational reference algorithms
├── testdata/           Analyzer and annotation fixtures
├── docs/               Concept, architecture, and development notes
├── go.mod
├── Makefile
├── README.md
└── LICENSE
```

The [architecture](architecture.md) describes the implemented packages. The
[`examples` package](../examples/README.md) contains runnable exercises.
A separate `testdata` directory remains proposed.

Keep symbolic expressions within the analysis package until their complexity warrants a separate package. Avoid
speculative abstractions and circular dependencies.

## 6. Optimization guidance

Optimization suggestions should be rules supported by recognizable code patterns, not guesses based solely on a
reported complexity class.

A suggestion should identify the original cost, the proposed cost, relevant input assumptions, the memory trade-off,
and behavioral constraints. For example, counting equal pairs with a frequency map trades additional storage for
avoiding pairwise comparisons. The suggestion must recognize cases where a replacement is not equivalent or where a
map's expected cost model does not apply.

Suggestions are advisory. GoBigO will not rewrite executable code as part of the annotation operation.

## 7. Milestones

Status: milestone M1.6 is delivered in two parts — `gobigo analyze`, `gobigo explain`, `gobigo check`, `gobigo annotate`,
and `gobigo strip` are implemented, along with `help` and `version`. `check` evaluates the constant time budget only.
Part 2 adds the `//gobigo:skip-check <reason>` exemption directive. The milestone also ships the advisory self-check
trial, `make complexity-check`, described under section 2.1.

M2 covers the reference loops below. For each supported shape the analyzer distinguishes how often
an operation runs, what it costs each time and how much work accumulates. A declaration inherits a
loop bound only when the proof covers the full invocation.

For two independent slice lengths, setup matters even when the product of the lengths is zero.
Nested ranges and the indexed product both cost `Θ(1 + n·(m + 1))`. The indexed result assumes
built-in `len`. In a separate single-range example, a conditional increment runs zero to `n` times,
so its cumulative cost has an upper bound of `O(n)`. Other indexed forms, additional dimensions and arbitrary predicates
remain outside these time proofs.

M3 covers five reference cases. The CLI and declaration summaries report logical storage per invocation.

- Scalar functions and the [slice sum](annotations.md#71-round-trip-before-annotated-stripped) use
  `Θ(1)` working and output space. The sum also reports `Θ(1 + n)` total space, counting the input once.
- The [slice clone](annotations.md#76-slice-allocation-and-copying) uses `Θ(1)` working space.
  Both output space and cumulative allocation count the `n` elements in the copy.
- The [frequency map](annotations.md#77-map-based-optimization-and-time-space-trade-off) holds one entry
  per distinct key. For `d` keys, working space is `Θ(1 + d)` and output space is `Θ(1)`.
- The temporary buffer loop makes `n` copies of `m` elements. At most one buffer remains reachable during
  the loop. Working space is `Θ(1 + min(1, n)·m)`, output space is `Θ(1)` and cumulative allocation is `Θ(n·m)`.

The final three cases assume successful allocation and built-in `make`. Both copying examples also assume
built-in `len` and `copy`. Time remains unknown for all three. Logical storage estimates exclude physical
memory use and garbage collection timing. Other allocation lifetimes remain open.

M4 covers three kinds of calls.

- The built-ins `len` and `cap` read fixed-width fields of a slice. These bounds assume that no sibling
  file shadows the name. Capacity alone establishes no traversal count.
- [Direct calls to scalar leaves](analysis.md#one-call-one-leaf) take established constant time when the
  checker resolves the declaration in this file and the argument has established constant cost.
  A further call to the wrapper remains unknown.
- [Two math/bits wrappers](analysis.md#two-modeled-standard-operations) carry conditional bounds.
  The analyzer checks the import binding and wrapper signature locally. It assumes the standard
  signature and fixed-width cost of the selected operation without loading any dependency.
  The constant-time budget remains inconclusive for those wrappers.

M5 covers the following reference cases. The [halving recursion](analysis.md#one-halving-recursion) has an established
time of `Θ(1 + log₂ N)` per invocation for `N = max(1, n)`. The proof checks one base case and a single
direct call on half the input. The declaration reports `Θ(1)` output space and `Θ(1 + log₂ N)`
working space, including the stack. At the peak, `1 + ⌊log₂ N⌋` fixed-size logical frames are
active, including the base case.

For the [triangular traversal](analysis.md#equal-pair-scan), the function and its outer loop take
`Θ(1 + n²)` time assuming built-in `len`. Each of the `n·(n - 1)/2` comparisons costs constant
time whether or not the values match.

The [first-match scan](annotations.md#73-linear-traversal-with-early-return-and-input-dependent-paths)
has separate conditional time bounds. The best case takes Θ(1) and the worst takes Θ(1 + n).
A match at the front stops the scan immediately. An absent target requires all n comparisons.
Both cases assume built-in len. The constant-time budget remains inconclusive.

The [binary carry example](analysis.md#amortized-time-for-binary-carries) treats a whole inner
traversal as one operation. For `n > 0` the `n` operations in one invocation perform Θ(n) work
in total. This gives Θ(1) amortized per operation. For `n ≤ 0` there is no average. The budget
remains inconclusive because no single-execution time follows from this average.

M6 adds guidance and runnable exercises. For the [equal-pair example](analysis.md#equal-pair-scan), `explain` and
educational annotations derive the quadratic cost on the outer loop and describe a
one-pass alternative on the function. The suggestion requires both the exact comparison
count and the time proof. The map's expected time depends on a hashing model.
[Section 7.7](annotations.md#77-map-based-optimization-and-time-space-trade-off) separates
that advice from the storage bounds GoBigO reports on the map implementation.

| Milestone | Deliverable and acceptance criteria |
| --- | --- |
| M0: Foundation | Establish repositories, project identity, license, Go module, basic CLI, local QA, and CI. Document the annotation ownership format. |
| M1: Reversible source annotation | Discover Go functions and statements; emit previewable annotations for a small set of known constant-time operations; strip exactly those annotations; report unsupported constructs. Demonstrate byte-for-byte restoration and idempotency. |
| M1.5: Public analysis and reversible annotation | Expose the analyzer as `gobigo analyze` and `gobigo explain` over the shared target selection: explicit files, directories, recursive patterns, overlapping mixes, and standalone files, reported deterministically with physical positions, explicit diagnostics, and exit statuses that separate an analysis with limited evidence from a failure. Both are read-only by construction: no source, module file, or build state is touched. Delivered in part 1; part 2 adds `gobigo annotate` and `gobigo strip`, which preview their change with `--dry-run` and write only selected, eligible, non-symlink regular files. |
| M1.6: Complexity QA | Add the read-only `check` command: single-file, package, and recursive evaluation; pass, needs-improvement, and inconclusive outcomes; actionable findings with deterministic reports and meaningful exit statuses; Makefile and CI integration. Scheduled after the first working analyzer. Delivered in part 1 with the constant time budget of `O(1)` per invocation, selected explicitly with `--max-time=constant`, and independent of the required QA workflow. Part 2 adds the `//gobigo:skip-check <reason>` exemption directive, which excludes expensive but necessary work from budget evaluation at the granularity of one declaration or one direct statement, with partial-coverage reporting and no inference of a bound from an exclusion. The advisory self-check trial delivered with this milestone is `make complexity-check`: a bare, unbudgeted inventory of GoBigO's own declarations behind an opt-in target and an allowed-to-fail CI job on both platforms. It enforces no policy and gates nothing; broader cross-project adoption and enforcement are M7 work. |
| M2: Loop analysis | Delivered for linear slice traversals, integer-halving loops, independent nested ranges, the conditional indexed product and a guarded increment. Reference fixtures check counts and local, inclusive and cumulative time. See [the annotation specification](annotations.md), sections 3.7, 7.4 and 7.5. |
| M3: Space analysis | Delivered for the five cases above. The examples separate fixed and input-dependent storage, working and output space, and peak and cumulative allocation. |
| M4: Calls and composition | Delivered for slice descriptor reads, same-file scalar leaf calls and the two documented `math/bits` wrappers. Unresolved calls retain their reasons. |
| M5: Recursion and richer bounds | Support selected recurrences, stack-depth analysis, dependent loop bounds, and justified best, worst and amortized results. |
| M6: Educational guidance | Provide symbolic derivations, verified optimization suggestions, time-space trade-offs, and a curated educational algorithm catalog. |
| M7: Integrations | Consider structured reports, complexity comparisons, complexity regression detection for `check`, editor support, and empirical scaling experiments as separate features. Broader cross-project adoption of the `check` workflow — and turning GoBigO's own source evaluation into an enforced gate rather than the M1.6 advisory inventory — belongs here. |

M1 acceptance criteria include single-file and multiple-file targeting, package targeting, and standalone files
outside a Go module. Verify that analyze and explain are read-only, dry-run does not write, and annotation and strip
only modify selected files. Later milestones can improve resolution of calls into other files without expanding the
edit scope.

Do not consider a milestone complete simply because its code compiles. Its declared acceptance criteria must be
backed by passing tests and reviewable evidence. Future work should include a simplification and refactoring review
to reduce complexity within GoBigO itself while preserving verified behavior.

## 8. Initial correctness strategy

A reference suite should pair small Go programs with independently reasoned expectations. Store expected symbolic
bounds, scope, case, and assumptions explicitly rather than generating expected results using the same code being
tested. The [example catalog](../examples/README.md) checks both the algorithms and the
analyzer's results on the actual files. Its tests state expected bounds independently.

Initial fixtures should include:

| Fixture | Expected property under its stated cost model |
| --- | --- |
| Fixed-width arithmetic | Constant local time and additional storage. |
| Short-circuit boolean predicate | Θ(1) when both operands have constant cost, retaining any assumptions from either side. |
| [Integer switch](analysis.md#one-flat-integer-switch) | Θ(1) per invocation when a single switch selects a literal label from fixed integer cases. |
| [Scalar guard return](analysis.md#one-scalar-guard-return) | Θ(1) per invocation when one `if` has a constant-cost condition and both return statements take constant time. |
| Slice length and indexing | Constant local cost for ordinary supported operations. |
| Linear traversal | Θ(n) traversal time for a constant-cost body. |
| Independent nested traversals | Θ(nm) for a constant-cost inner body when both dimensions grow. |
| First-match scan | Best Θ(1), worst Θ(1 + n), conditional on built-in len. |
| Binary carries | For n > 0, fewer than n successful inner iterations across n operations. Θ(1) amortized per operation. |
| Triangular traversal | Θ(1 + n²) assuming built-in len. Exactly n(n-1)/2 comparisons and at most as many increments. |
| Doubling loop | Θ(log n) under a documented termination/no-overflow assumption. |
| Conditional increments | Constant local cost; cumulative upper bound, not necessarily a tight bound. |
| Output slice creation | Θ(n) logical output storage; distinct from auxiliary space. |
| Unknown call or data-dependent loop | Explicit uncertainty instead of an invented bound. |
| Comments and formatting | Preserve existing comments, line endings, and untouched source through annotation round trips. |
| Malformed annotation markers | Report and avoid destructive edits. |

Source targeting tests must cover a standalone file in a temporary directory without a module or Git metadata,
multiple explicit files, package directories, recursive patterns, overlapping targets, and invalid file paths.
Include a multi-file package in which a selected file calls a sibling function. Verify that the sibling remains
byte-for-byte unchanged, even if it is inspected for analysis. Test partial results when type resolution fails,
read-only analysis and previews, and stripping valid annotations without requiring dependency resolution.

Use table-driven unit tests, integration tests with real Go files, golden annotation fixtures, and targeted
fuzz/property tests for source editing. Validate that formatting, parsing, and compilation of supported fixtures
remain sound after annotation and stripping. Race detection and static checks should be part of the shared
quality-assurance workflow as applicable.

## 9. First demonstration

The first usable release should analyze a compact Go file containing constant-cost declarations, slice traversal,
and nested loops; show how those costs aggregate; insert readable comments; and remove them while restoring the
original file exactly.

That demonstration should work without a cloud service, LLM, or editor plugin. It is a stronger foundation than a
wide but unreliable list of supported constructs.
