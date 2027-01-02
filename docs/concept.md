# GoBigO design and roadmap

For a first run, see the [quickstart](../README.md#quickstart). The
[analysis guide](analysis.md) describes the implemented rules and their limits.

## 1. Mission

GoBigO is a standalone, lightweight, deterministic analyzer for Go code. It runs locally
with no AI inference, no external service and no mandatory project configuration. It shows
how individual operations contribute to the time and space complexity of a function, and
it states what remains unknown when the evidence cannot support a bound.

The direction is to make GoBigO significantly more capable while keeping it simple to use
and maintain. Three jobs organize that growth around the questions developers ask.

- **Understand** answers "How does this code scale?" and "What makes it expensive?" with
  per-operation time and space evidence. Each result states the evidence for its bound,
  listing input sizes when there are any, keeping each case separate and naming assumptions
  only for a conditional rule. Uncertainty stays visible as a conditional or unknown result.
- **Improve** answers "Is there a better approach?" with defensible alternatives and their
  trade-offs. The [equal-pair example](analysis.md#equal-pair-scan) and the
  [optimization guidance](#6-optimization-guidance) show the form, which stays conditional
  because a suggestion rests on assumptions the analyzer can state but not enforce.
- **Protect** answers "Did my change make it worse?" by comparing two saved reports. The
  comparison reports changes to growth classes and to constant-budget verdicts. It does not
  rank growth formulas or match individual statements. A new violation means a unique
  declaration now carries a proved over-budget verdict it did not carry before, which can
  come from a new declaration, from a cost the analyzer did not reach before or from a
  stronger proof, so it is not by itself proof that the change made anything worse. A proof
  that disappears surfaces as incomplete coverage or, under
  [`--protect-proven`](check.md#protect-the-proofs-a-baseline-already-holds), as a named
  lost proof, never as a regression. That flag gates on every conclusive verdict a baseline
  already holds.

## 2. Scope and non-goals

GoBigO checks individual files or a package directory, and it can add or remove its own
comments without rewriting executable code.

Some exclusions are standing scope decisions. AI-generated estimates, automatic optimization
of source code, whole-program proofs, arbitrary recurrence solving, general alias and
concurrency analysis, and elapsed-time predictions stay outside the tool.

Other work is deferred until evidence justifies it. Configurable budgets and project
configuration files, additional commands and editor extensions, hosted services and
dashboards, provider integrations, generalized proof frameworks and broad dependency
resolution each need a measured benefit that outweighs the design, maintenance and testing
cost they carry. The [roadmap](#7-milestones) records which, if any, become planned work.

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

**Completed through M39, with the owner review of M38.1 and M38.2 complete.**
M30 repeated the
usability review on the pinned projects
and an independent sample. [M31](#m31--correctness-and-regression-review) audited
proof correctness and regressions across the new rules and landed four fixes.
[M32](#m32--analytical-effectiveness-baseline) measured the frozen revision-pair
corpus against expectations written before any analyzer ran on it, and recorded
the misses beside the hits. [M33](#m33--function-and-method-composition) proved
direct one-hop forwarding to a same-package struct method and measured the gain
on the pinned groups. [M34](#m34--values-storage-and-copying) separated the transfer
of an existing value from an element copy and new storage, and derived the canonical
slice clone's conditional Θ(1 + n) from its storage proof. [M35](#m35--branches-and-control-flow)
composed a guard that skips a full scan with bounded helpers, so a flag over an
`n`-element scan states the declaration's two cases.
[M35.1](#m351--semantic-validity-and-declaration-identity) withdrew the
order-dependent duplicate method evidence and made one shared statement of
semantic validity that every rule reads, with no pinned change. M10 at `e004d9b`
remains the accepted engineering baseline. The owner has accepted the incremental
direction of M35.1 to M35.4 recorded below, which the [demonstrated
findings](#demonstrated-findings-at-340db10) motivate, M35.1 has landed under it
and the owner has accepted it. [M35.2](#m352--reusable-callable-summaries-and-cost-composition)
composed proved callables through assignments, local variables and bounded call
chains, retired the specialized scan forwarding path on its equivalence
evidence, and closed its independent engineering review at `2a33cbd`, accepted
independently through that revision; the owner review is pending and the
milestone carries no owner acceptance, integration, readiness or release claim.
[M35.3](#m353--value-relationships-and-materialization) grounded logical copy and
materialization counts in complete rooted operand paths, derived the canonical
clone's logical storage from one materialization proof and extended the
conditional Θ(1 + n) M34 already derived for its canonical clone to `byte` and
`string` elements and a final store, and closed its independent engineering
review at `e9e2610`, accepted independently through that revision;
the owner review is pending and the milestone carries no owner acceptance,
integration, readiness or release claim.
[M35.4](#m354--architectural-consolidation-and-validation) evaluated every
foundation on previously unseen combinations, subtracted the superseded operand,
family and materialization machinery on its equivalence evidence, and recorded a
positive readiness decision for M36 with its evidence, accepted independently
under the separate owner authority that authorized this evaluation; the owner
review is pending and the decision carries no owner acceptance, integration or
release readiness claim.
[M36](#m36--loops-searches-and-traversals) composed a new mixed indexed and
range traversal pair from the M35.1 to M35.3 foundations, checked it against the
existing independent sequential and pure nested pass controls, with no new
storage or counts, closed its engineering review at `1156162`, and completed its
mandatory reassessment before M37; the owner review is pending and the milestone
carries no owner acceptance, integration, readiness or release claim.
[M37](#m37--callable-costs-normal-completion-and-effects) charged a call's actual
evaluation once through the existing typed callable mechanism, stated normal
completion and effects beside that cost, proved whole callers by reusing an
established constant bound on a same-package free function at one direct hop and
composed a guarded range body from it, and closed its engineering review at
`e18897a`; the owner review is pending and the milestone carries no owner
acceptance, integration, readiness or release claim.
[M38](#m38--complexity-change-detection) scored the tight growth of the same work
over the 40 frozen pairs through one internal comparator that reads the recovered
typed bound and the paired source together with the reviewer's explicit premises,
took no pair ID, label or rationale as a ranking input and changed no public
contract, closed its engineering review at
`3ec6927` and carries the owner approval recorded at `8a5d3d9`.
[M38.1](#m381--composable-paths-and-cases) composed typed pure literal guards
over all 256 byte outcomes for the two pinned `jsonparser` paths, stating a
tight Θ(1) best and Θ(1 + n) worst in bytes for each named scan with no new
storage and no new counts, and closed its engineering review at `f096cb2`,
recorded at `ddbd266`; the owner has approved it and the milestone carries no
integration or readiness or release claim.
[M38.2](#m382--value-identity-and-multidimensional-costs) carried the typed identity
of each input size through the shared straight-line combination, so two completed
scans over two unchanged plain `[]int` parameters state Θ(1 + n + m) with the two
lengths independent and each scan charged once, while a store, a swap or an address
of a parameter withdraws the facts that rested on its old length. It was
independently accepted at `5c2b5cb`, recorded at `99135d5`; the owner has
approved it and the milestone carries no integration or readiness or release
claim.
[M39](#m39--explanations-and-optimization-guidance) explained the equal-pair
frequency map's Θ(1 + d) additional space and the missing time evidence of a
checker-bound unsupported built-in, added no new proof or policy, and closed its
engineering review at `5984938`. The reassessment below covers the implementation
at `5984938`. The owner review is pending and the milestone carries no
acceptance, integration, readiness or release claim.
[M39.1](#m391--reusing-the-verified-guarded-copy) to
[M39.15](#m3915--constant-operands-in-traversal-returns)
are its sub-milestones, the latest closing at `96c3a9b` with the owner review
pending; the table below carries the current state of each.
None of the sub-milestones carries owner acceptance, integration, readiness or
release claim.
The
[2027-01-01 reconciliation](#post-m36-reconciliation-of-2027-01-01) records what
the pinned population holds after M36 and proposes a revised order for the work
that follows, which charges a call's actual evaluation and states completion and
effects first in M37 and brings a limited internal change-detection trial in M38
next. The [M38.3 dependency
assessment](#m383--narrow-package-evidence-and-len-settlement) defers M38.3,
since neither the M38.1 nor the M38.2 proof, nor the M39 guidance obligation,
needs broader package or `len` settlement, so it stays conditional on a
demonstrated dependency and has not started. The [release
decision](#release-decision) is separate. No candidate,
date or version is assigned and the proposed benchmarks remain open.

The table lists completed outcomes and planned work in order, and the planned
rows follow the priority the reconciliation proposes. The
[historical records](#historical-milestone-records) hold the goals, measurements
and corrections behind each M10 to M35.1 row, and the
[planned milestones](#planned-milestones) detail M35.2 to M40. M35.2's
independent engineering review is closed at `2a33cbd`, with its pinned
comparisons recorded in its record and the owner review pending. M35.3's
independent engineering review is closed at `e9e2610`, with its pinned
comparisons recorded in its record and the owner review pending. M35.4's
readiness decision for M36 is recorded positive in its record, M36 is complete
with its mandatory reassessment recorded there, M37's engineering review is closed
at `e18897a`, M38's at `3ec6927` with the owner approval recorded at `8a5d3d9`
and M38.1's at `f096cb2` and M38.2's at `5c2b5cb`, both approved by the owner,
M38.3 stays deferred under its dependency assessment, M39 is complete with the
reassessment below, the table below states the current state of each M39
sub-milestone, and M40 is separately authorized only in future.
Approving the direction starts no work automatically and authorizes no candidate
or release.

| Milestone | Outcome or planned work | Record |
| --- | --- | --- |
| M1 | [Reversible complexity annotations](annotations/examples.md#71-round-trip-before-annotated-stripped) that round trip byte for byte. | — |
| M1.5 | The [public CLI](cli.md) for running the analysis on Go source. | — |
| M1.6 | [Constant budget checks](check.md) with reasoned [exemptions](check.md#excluding-expensive-but-necessary-work). | — |
| M2 | Loop reference cases for linear traversal, nested ranges, indexed products and guarded increments: [loop cost accounting](annotations/model.md#37-loop-cost-accounting), [logarithmic iteration](annotations/examples.md#74-logarithmic-iteration), [nested loops](annotations/examples.md#75-nested-loops-over-independent-input-collections). | — |
| M3 | [Logical storage](analysis/storage.md#logical-storage) for scalar functions, slice sums, clones, temporary buffers and frequency maps, with [slice allocation and copying](annotations/examples.md#76-slice-allocation-and-copying). | — |
| M4 | Calls and composition for [slice descriptor reads](analysis/values.md#slice-capacity), [one call, one leaf](analysis/functions.md#one-call-one-leaf) and the [two modeled standard operations](analysis/functions.md#two-modeled-standard-operations). | — |
| M5 | Recursion and richer bounds, including [halving recursion](analysis/recursion.md#one-halving-recursion), the [equal-pair scan](analysis.md#equal-pair-scan) and [amortized time for binary carries](analysis/recursion.md#amortized-time-for-binary-carries). | — |
| M6 | Educational guidance and runnable exercises in the [example catalog](../examples/README.md), the [map-based trade-off](annotations/examples.md#77-map-based-optimization-and-time-space-trade-off) and [section 6](#6-optimization-guidance). | — |
| M6.5 | [Read-only package analysis](cli.md#package-analysis) resolves aliases and scalar calls across sibling files. | — |
| M6.6 | [Scalar conversions](analysis/values.md#fixed-width-scalar-conversions), [direct returns](analysis/functions.md#direct-returns-of-existing-values), [nil comparisons](analysis/branches.md#comparisons-with-nil) and [rune counts](analysis/values.md#counting-runes-in-a-string). | — |
| M6.7 | [Sequential traversals](analysis/loops.md#two-sequential-traversals), [fixed work per slice element](analysis/loops.md#fixed-work-per-slice-element), [iterative binary search](analysis/search.md#iterative-binary-search) and [a direct call to a slice scan](analysis/functions.md#returning-the-result-of-a-slice-scan). | — |
| M7 | [JSON budget reports](check.md#json-reports), [comparison across revisions](check.md#compare-two-revisions) and a [Make target for local and CI reports](development.md#save-a-complexity-report). | — |
| M8 | Cheaper reading of large reports and [fuzz tests for JSON input and annotation removal](development.md#exercise-difficult-inputs), checked against the standard library and third-party packages. | — |
| M9 | [Decreasing recursion](analysis/recursion.md#decreasing-by-one), [fixed-base digit loops](analysis/recursion.md#fixed-base-digit-loops), [a fixed number of calls to a slice scan](analysis/functions.md#a-fixed-number-of-scans) and a simpler [quickstart](../README.md#quickstart). | — |
| M10 | Measurements on the pinned corpora, a rehearsed review workflow and the accepted audit of `e004d9b` after its correctness corrections. | [M10](#m10--engineering-baseline) |
| M11 | A guarded string return proved the whole declaration of `(*analyzer).evidenceScope`. | [M11](#m11--branches-and-early-returns) |
| M12 | An explicit empty slice literal no longer blocks a whole-declaration Θ(1), as in `unknownTime`. | [M12](#m12--structs-composite-literals-and-strings) |
| M13 | One call to an [unsigned word transform](analysis/functions.md#one-call-one-word-transform) proved the whole declarations of `Reverse32` and `Reverse64`. | [M13](#m13--calls-across-functions-and-methods) |
| M14 | A [conversion inside a complete traversal](analysis/loops.md#converting-scalar-elements) proved the whole declaration of `foldHash` at Θ(1 + n). | [M14](#m14--loops-collections-and-library-operations) |
| M15 | [Append-clone storage](analysis/storage.md#conditional-storage-for-the-append-clone) states additional, output and cumulative allocation for two declarations, beside the [reused scratch buffer](analysis/storage.md#working-space-for-a-reused-scratch-buffer) rule. | [M15](#m15--space-and-allocation-lifetimes) |
| M16 | Measurements over the three pinned groups and a separately pinned holdout, plus workflows rehearsed from a clean checkout, recommending further scoped improvements. | [M16](#m16--usability-on-real-projects) |
| M17 | A descriptor initializer through a pointer gave three `pflag` value constructors an established Θ(1). | [M17](#m17--descriptor-initializers) |
| M18 | A bare `return nil` to one unnamed `error` result states a conditional local Θ(1) in file mode and an established one in a clean, complete package. | [M18](#m18--bare-nil-error-returns) |
| M19 | A return of an existing variable whose supported type matches its result states an established local Θ(1). | [M19](#m19--returns-of-existing-variables) |
| M20 | The four `strconv` scalar formatting operations state a conditional whole-declaration Θ(1), which twelve `pflag` `String` methods reach. | [M20](#m20--scalar-formatting-wrappers) |
| M21 | A `return T{}, false` of one plain defined struct states a conditional Θ(1) for that statement alone. | [M21](#m21--empty-struct-returns-beside-the-predeclared-false) |
| M22 | One-hop forwarding of a seeded byte scan proved the whole declaration of `hashLine` at Θ(1 + n). | [M22](#m22--one-hop-forwarding-of-a-seeded-byte-scan) |
| M23 | A direct unlabeled `break` or `continue` aimed at a supported loop states Θ(1) for that transfer alone, per execution. | [M23](#m23--the-cost-of-one-control-transfer) |
| M24 | The remaining unknown declarations grouped by first obstacle, and an inspected shortlist ranking the plausible whole-declaration gains for M25 to M29. | [M24](#m24--remaining-unknown-declarations) |
| M25 | A nested guard and a guard chain of scalar stores with one shared return proved `terminatorAt` and the three `math/bits` `Len` functions whole-declaration Θ(1). | [M25](#m25--branches-and-early-returns) |
| M26 | A positional descriptor literal stored through a pointer or returned from a constructor proved `(*bytes.Reader).Reset` and `(*strings.Reader).Reset` whole-declaration Θ(1) and stated the additional and output storage of the two `NewReader` constructors. | [M26](#m26--initializers-and-logical-storage) |
| M27 | A direct call to a constant string table read proved the four `math/bits` leading-zero wrappers whole-declaration Θ(1), and a method forwarding to a direct string conversion proved `(tomlBaseType).String` conditional Θ(1). | [M27](#m27--function-and-method-calls) |
| M28 | A trimming loop that drops one matching byte at a fixed end states two conditional per-invocation cases for the declaration and bounds its reslice update per execution, for three `strings` and `bytes` helpers. | [M28](#m28--loop-bodies-and-collection-traversals) |
| M29 | A direct `fmt.Sprintf` return over one predeclared fixed-width primitive states a conditional Θ(1) for the declaration, its sole return and the call, for six named callers. | [M29](#m29--standard-library-operations) |
| M30 | The repeated [M16 review](#m16--usability-on-real-projects) on groups 1 to 3 and group 4, with a clean-checkout rehearsal and findings for M31. | [M30](#m30--usability-on-real-projects) |
| M31 | An audit of proof correctness and regressions across the new rules, with four fixes and no evidence lost against M30. | [M31](#m31--correctness-and-regression-review) |
| M32 | An [analytical effectiveness baseline](#m32--analytical-effectiveness-baseline) on the pinned groups, with independent expectations for reviewed revision pairs. | [M32](#m32--analytical-effectiveness-baseline) |
| M33 | [Function and method composition](#m33--function-and-method-composition): direct same-package forwarding made the `pflag` `Parsed` wrapper established Θ(1) and the `Arg` wrapper conditional Θ(1). | [M33](#m33--function-and-method-composition) |
| M34 | [Values, storage and copying](#m34--values-storage-and-copying): a direct transfer of an existing value states an established Θ(1) with constant additional and output storage, and the canonical slice clone earns a conditional Θ(1 + n) from its storage proof. | [M34](#m34--values-storage-and-copying) |
| M35 | [Branches and control flow](#m35--branches-and-control-flow): a guard that skips an `n`-element scan states the declaration's best Θ(1) and worst Θ(1 + n) cases, with no pinned change. | [M35](#m35--branches-and-control-flow) |
| M35.1 | [Semantic validity and declaration identity](#m351--semantic-validity-and-declaration-identity): ambiguous duplicate method evidence is refused consistently in both physical file orders, from one shared statement of semantic validity, with no pinned change. Accepted by the owner. | [M35.1](#m351--semantic-validity-and-declaration-identity) |
| M35.2 | [Reusable callable summaries and cost composition](#m352--reusable-callable-summaries-and-cost-composition): compose proved callables through assignments, local variables and bounded call chains, and retire the specialized scan forwarding path on its equivalence evidence. Engineering review closed at `2a33cbd`; owner review pending. | [M35.2](#m352--reusable-callable-summaries-and-cost-composition) |
| M35.3 | [Value relationships and materialization](#m353--value-relationships-and-materialization): grounded logical copy counts in complete rooted operand paths, derived the canonical clone's logical storage from one materialization proof and extended the conditional Θ(1 + n) M34 already derived for its canonical clone to `byte` and `string` elements and a final store. Engineering review closed at `e9e2610`; owner review pending. | [M35.3](#m353--value-relationships-and-materialization) |
| M35.4 | [Architectural consolidation and validation](#m354--architectural-consolidation-and-validation): evaluated every foundation on unseen combinations, retired the superseded operand, family and materialization machinery, weighed the burden against a narrow whole-declaration gain and recorded a positive M36 readiness decision for the owner. Accepted independently under the separate owner authority that authorized this evaluation; owner review pending. | [M35.4](#m354--architectural-consolidation-and-validation) |
| M36 | [Loops, searches and traversals](#m36--loops-searches-and-traversals): a new mixed indexed and range traversal pair composing the M35 foundations, stated as Θ(1 + n·(m + 1)) over the declaration and outer loop with Θ(1 + m) inner work per outer entry, checked against the existing independent sequential Θ(1 + n + m) and pure nested Θ(1 + n·(m + 1)) pass controls, with no new storage or counts, and the mandatory reassessment is complete. Engineering review closed at `1156162`; owner review pending. | [M36](#m36--loops-searches-and-traversals) |
| M37 | [Callable costs, normal completion and effects](#m37--callable-costs-normal-completion-and-effects): charge a call's actual evaluation once through one ordinary typed mechanism and state completion and effects beside the cost, proving whole callers by reusing an existing established constant bound on a same-package free function at one direct hop. Engineering review closed at `e18897a`; owner review pending. | [M37](#m37--callable-costs-normal-completion-and-effects) |
| M38 | [Complexity change detection](#m38--complexity-change-detection) as a limited internal trial over the 40 frozen pairs, scoring the tight growth of the same work through one internal comparator and changing no public contract. Engineering review closed at `3ec6927`; owner approved at `8a5d3d9`. | [M38](#m38--complexity-change-detection) |
| M38.1 | [Composable paths and cases](#m381--composable-paths-and-cases), stating attainable front-hit and exhaustion families for the `jsonparser` `tokenEnd` and `nextTokenConfig` paths through typed guards over all 256 byte outcomes, giving a tight Θ(1) best and Θ(1 + n) worst in bytes for each named scan with no new storage or counts. Engineering review closed at `f096cb2`; owner approved. | [M38.1](#m381--composable-paths-and-cases) |
| M38.2 | [Value identity and multidimensional costs](#m382--value-identity-and-multidimensional-costs), carrying the identity of each input size through the shared straight-line combination, so four forms of two independent completed scans state Θ(1 + n + m) over unchanged plain `[]int` parameters, each scan charged once and no more, while a store, a swap or an address of a parameter withdraws the facts that rested on its old length and element contents need not be preserved. Independently accepted at `5c2b5cb`; owner approved. | [M38.2](#m382--value-identity-and-multidimensional-costs) |
| M38.3 | [Narrow package evidence and `len` settlement](#m383--narrow-package-evidence-and-len-settlement), the former M37 scope, taken only where a proof needs it and it may be pulled forward. Deferred by its dependency assessment, with every task unchecked. | — |
| M39 | [Explanations and optimization guidance](#m39--explanations-and-optimization-guidance) with defensible alternatives, delivered with each increment: the equal-pair frequency map states its additional space and a checker-bound unsupported built-in is explained as missing time evidence, with no new proof or policy. Engineering review closed at `5984938`; owner review pending. | [M39](#m39--explanations-and-optimization-guidance) |
| M39.1 | [Reusing the verified guarded copy](#m391--reusing-the-verified-guarded-copy): the guarded copy shape already verified for `bytes.Clone` reused for one new conditional bound of Θ(1 + n) over n bytes, with no new recognizer and no other declaration change. Engineering review closed at `bc3d816`; owner review pending. | [M39.1](#m391--reusing-the-verified-guarded-copy) |
| M39.2 | [Extending the shared trim proof to the guarded byte slice](#m392--extending-the-shared-trim-proof-to-the-guarded-byte-slice): the trailing `len` guard admitted on the existing trim path, so `bytes.trimLeftByte` states conditional best Θ(1) and worst Θ(1 + n) cases over n bytes beside one established per-execution reslice. Engineering review closed at `9c3a39e`; owner review pending. | [M39.2](#m392--extending-the-shared-trim-proof-to-the-guarded-byte-slice) |
| M39.3 | [Reusing typed fixed-string comparison in a range search returning the index](#m393--reusing-typed-fixed-string-comparison-in-a-range-search-returning-the-index): `jsonparser.wildcardIndex` states one established case pair and constant additional and output space, its single bound staying unknown. Engineering review closed at `2f3573c`; owner review pending. | [M39.3](#m393--reusing-typed-fixed-string-comparison-in-a-range-search-returning-the-index) |
| M39.4 | [Full string counters](#m394--full-string-counters): extend the string count proof to indexed bytes and guarded byte and rune counts by extending `composeStringRange`, with the after side of frozen pair 08 and both sides of pair 31 moving to established linear time in package mode. Engineering review closed at `76ee81b`; owner review pending. | [M39.4](#m394--full-string-counters) |
| M39.5 | [Internal comparator string support](#m395--internal-comparator-string-support): an internal-only trial admitting one plain predeclared string at position 0 with a constant or established linear bound in its validated byte length, without changing any public contract. Engineering review closed at `bf4da35`; owner review pending. | [M39.5](#m395--internal-comparator-string-support) |
| M39.6 | [Reverse indexed scan over a plain byte slice](#m396--reverse-indexed-scan-over-a-plain-byte-slice): extend the byte-set search path to one reverse indexed scan over a plain `[]byte` parameter, so `jsonparser.tokenStart` and `lastToken` state conditional best Θ(1) and worst Θ(1 + n) cases, with no new whole lift and no public change. Engineering review closed at `f3d6285`; owner review pending. | [M39.6](#m396--reverse-indexed-scan-over-a-plain-byte-slice) |
| M39.7 | [Composing fixed-width scalar work over proved scans](#m397--composing-fixed-width-scalar-work-over-proved-scans): extend `classifyUnary` and `classifyComparison` through the shared straight-line composition for eager fixed-width scalar work over proved scan results, with no new lift and no public change. Engineering review closed at `575de0f`; owner review pending. | [M39.7](#m397--composing-fixed-width-scalar-work-over-proved-scans) |
| M39.8 | [Composing a fixed-width scalar conversion over proved scan work](#m398--composing-a-fixed-width-scalar-conversion-over-proved-scan-work): carry an input size through the existing conversion step by adding that step to the shared straight-line composition, with its own type-shadow key that the step alone can discharge, and with no broadened `len` settlement, no new whole lift, no new wrapper eligibility and no public change. Engineering review closed at `c2c39e5`; owner review pending. | [M39.8](#m398--composing-a-fixed-width-scalar-conversion-over-proved-scan-work) |
| M39.9 | [Checked scalar conversions in wrapper bodies](#m399--checked-scalar-conversions-in-wrapper-bodies): admit checked fixed-width scalar conversions, conversion-only bodies included, through the existing scalar conversion validation and the wrapper summary, completion, actual and formal mapping, with no broadened settlement, no new whole lift and no public change. Engineering review closed at `1b3d67e`; owner review pending. | [M39.9](#m399--checked-scalar-conversions-in-wrapper-bodies) |
| M39.10 | [Constant string results on function receivers](#m3910--constant-string-results-on-function-receivers): admit one value receiver whose named type's underlying type is a function for the constant string rule alone, reusing the local named receiver identity, `callbackSignatureOf` with semantic validity and the existing function-copy premise, and predict Θ(1) conditional on copying that receiver including a nil callback that is never invoked, with no other rule broadened, no new whole lift and no public change. Engineering review closed at `b248708`; owner review pending. | [M39.10](#m3910--constant-string-results-on-function-receivers) |
| M39.11 | [Binding comparison units to parameter types](#m3911--binding-comparison-units-to-parameter-types): enforce the comparison's unit per charged formal against the validated bounds, reusing the `complexityqa` dimension predicates at both positions, so a report whose bound unit contradicts its parameter type is refused with a cause, with no public contract, QA gate, scoring policy on valid inputs or analyzer change. Engineering review closed at `c52033b`; owner review pending. | [M39.11](#m3911--binding-comparison-units-to-parameter-types) |
| M39.12 | [Mixed traversal guard evidence](#m3912--mixed-traversal-guard-evidence): discharged the shadow premise `composeMixedTraversal` reintroduced unconditionally on the declaration and both loops by reusing the object checks in `indexedHeader`, the strict termination checks, the fixed work proof and the existing settlement on the actual guard, only where the premise was discharged for the intact active checked set, stating Θ(1 + n·(1 + m)) over n = len(a) and m = len(b) including empty lengths, with M38.3 left deferred, no broad settlement and no new package machinery. Engineering review closed at `4aa9483`; owner review pending. | [M39.12](#m3912--mixed-traversal-guard-evidence) |
| M39.13 | [Constant operands and completion](#m3913--constant-operands-and-completion): admit constant-count binary integer operations over proved work by reusing the shared `completes` and `haltedBy` facts and the checker-backed `wordConstant`, with a sound nonnegative integer literal or named constant count and a strictly positive such divisor for quotient and remainder, meeting the eight file and package forecasts of established Θ(1 + n) for one constant operation over an n-element scan and Θ(1 + n + m) for the two-slice form including empty inputs, while missing the zero pinned movement forecast, with no new lift, no policy or public change and compact reuse. Engineering review closed at `b71e722`; owner review pending. | [M39.13](#m3913--constant-operands-and-completion) |
| M39.14 | [Constant operands in range bodies](#m3914--constant-operands-in-range-bodies): reuse the local binary decision while `traversalOf` has `inRangeBody` active, keeping the recursive operands and every object, type, key, completion, call/effect and constant-cost gate, so the five direct `[]int` range accumulators predicted as established Θ(1 + n) and the two sequential ranges as established Θ(1 + n + m) settle in file and package modes, with no canonical storage claim and no widening of compound assignments, surrounding returns, mixed or nested loops or callable gates, and no new lift, policy or public change. All six bounds settled as forecast, plus a forwarding `Halved` caller, with zero pinned or frozen movement. Engineering review closed at `127b077`; owner review pending. | [M39.14](#m3914--constant-operands-in-range-bodies) |
| M39.15 | [Constant operands in traversal returns](#m3915--constant-operands-in-traversal-returns): reuse the M39.13 local constant decision and the M39.14 recursive operand gates only in terminal returns of existing traversal lifts beside body use, preserving caller sizing with no new recognition path and no enabling of range keys, calls or conversions in returns or adjacent assignment expansion, predicting established Θ(1 + n) for the four constant-cost return forms and the forwarding caller and Θ(1 + n + m) for the sequential pair, with zero pinned and frozen movement. All six predictions held in file and package modes, with zero pinned or frozen movement. Engineering review closed at `96c3a9b`; owner review pending. | [M39.15](#m3915--constant-operands-in-traversal-returns) |
| M40 | [Independent validation and release readiness](#m40--independent-validation-and-release-readiness) on fresh unseen inputs, and it needs separate owner authorization. | — |

The [analysis topics](analysis.md#the-supported-rules) group the supported patterns,
among them [search](analysis/search.md), [guarded returns](analysis/branches.md) and
[access to strings, slices and maps](analysis/values.md), and state the assumptions and
limits of each rule.

### Selecting the next scope

Start with the first unchecked item in the current milestone unless a correctness defect
takes priority. When the owner assigns one, begin with a reproducible gap in the [pinned
sample](#measurement-baseline) and record the affected declarations, a measurable goal
and the cases that must stay unknown before changing a rule. Prefer a rule that helps
several real examples over a special case for one function. Always record accepted
changes, supporting evidence and blockers in the milestone record.

At each milestone review, compare the same inputs with both the audited M10 tool and the
previous accepted tool revision. Record the revision, the results by group and whether
the goal was met. Count newly supported cases and lost evidence separately, and explain
each loss, including corrections to unsound proofs. Review input sizes, assumptions and
termination independently. Test a supported case, a boundary and a near miss, then check
the affected reports, budgets and annotations against the same analyzer evidence,
following the [local quality assurance](development.md#local-quality-assurance) checks.
Measuring two revisions is [supporting practice](development.md#reconcile-two-revisions)
for that review rather than a milestone of its own.

### Release decision

The owner can request a candidate review when the evidence supports a useful first
release. M16 assessed usability and recommended further scoped improvements. No
milestone automatically starts a feature freeze, designates a candidate or authorizes
publication.

These proposed benchmarks are not adopted. They help evaluate progress. Revisit their
feasibility against the pinned and independent samples before adopting any threshold.
Keep the denominator fixed within each comparison and report raw counts. Never weaken
proof requirements, drop difficult inputs or promote conditional results to meet a
target.

| Measure | M10 | Proposed reference point |
| --- | ---: | ---: |
| Established whole-declaration time bounds | 6.5% | At least 25% |
| Established or conditional time bounds | 9.7% | At least 40% |
| Unknown time bounds, the complement of the preceding row | 90.3% | At most 60% |
| Go statement coverage from `make test-cover` | 94.3% | At least 90% |

A useful release needs credible results on ordinary projects, understandable limits
and a repeatable review workflow. Counts alone cannot establish readiness.

1. **Select a revision.** Agree on intended users, supported workflows and platforms.
   Freeze the proposed candidate's features. Rehearse versioned builds, installation,
   the quickstart and removal of annotations. Document changes and limitations.
2. **Audit that exact revision.** Independently review proofs, budget verdicts,
   deterministic JSON, exit codes, source preservation, test coverage and performance.
   Confirm [QA and authoritative CI](development.md#continuous-integration) for its
   commit ID. Record **Hold** with blockers or **Ready** with supporting evidence.
   Incorrect established bounds, false budget passes and unsafe edits block release.
   Recheck fixes and audit the corrected revision before lifting a hold.
3. **Decide separately on publication.** After a Ready assessment and owner acceptance,
   record the audited commit ID in a separate documentation commit. The audited revision
   remains the candidate. Review feedback and revalidate changes before deciding on a
   public release. [Tags and publication](development.md#branch-management) stay with
   the repository owner.

Possible later work includes dependency-aware analysis, additional budgets and
repository-wide enforcement. Each needs a separate scope and compatibility review.
Today analysis stays local, the only budget is constant time, and the inventory
in CI remains advisory.

### Demonstrated findings at 340db10

This record separates the investigation behind the M35.1 to M35.4 plan from the
plan itself. The pinned figures join the Groups 1 to 3 measurements at the
accepted M35 revision `340db10`. The rule count comes from source inspection and
the line totals from Git. These are observations, not projected gains, and no
quota attaches to any of them.

- By source inspection, the evidence pipeline tries 46 ordered whole-declaration
  rules until the first success, and some statement-only facts bypass the
  statement cache.
- The Groups 1 to 3 join of 3,515 named declarations to the measured explanation
  headers leaves 3,135 with an unknown single time bound. Of those, 1,872 have
  no bounded statement, 1,253 are mixed, and 10 unknown declarations had every
  measured statement bounded. Conversely, 80 of the 380 bounded declarations
  hold at least one unknown statement.
- The statement population is 25,732 four-space statement headers in named blocks
  plus 2 in a top-level closure, 25,734 in total.
- The Git line totals sit apart from the pinned changes. The M32 to M35 range
  adds a net 1,122 production and 2,023 Go test lines, while the pinned movement
  is +1 established and +1 conditional declaration, +2 bounded statements and
  +6 storage rows on 3 declarations, with no new explicit growth directions on
  the frozen pairs. The burden is real and the pinned movement is narrow, which
  is why the accepted direction consolidates and composes before it recognizes
  more.

### Planned milestones

Each item follows the [milestone review procedure](#selecting-the-next-scope),
which supplies the shared review, evidence and controls, and prefers composable
proofs over bespoke patterns.

M35.2 to M35.4 and the refined M36 share one review baseline with two
comparisons. Apply the existing review and QA procedures, compare the same
Groups 1 to 3 inputs against the previous accepted revision and the audited
M10 tool at `e004d9b`, and replay the 40 frozen pairs against the expectations
frozen at `7b30583`, which stay independent of the analyzer under review.
Report gross gains, losses and transitions with declarations, statements,
storage rows and cases counted separately, state the assumptions behind every
figure, and distinguish the constant budget verdict, demonstrated growth and
the strength of the evidence. Measure the tool's own elapsed time, peak memory
and output size plus production and test growth, and keep an independent
control beside each change. Group 4 keeps its previously evaluated status and
the M40 inputs stay unseen. An independently reproduced correctness or
composition control counts for a gap where no pinned example exists or the
pinned population shows no movement, and the measurements above remain. The
nonbinding [M32 interim stretch goals](#m32--analytical-effectiveness-baseline)
of about 10% established, about 15% established or conditional, at most about
85% unknown and about 25% bounded statements are goals for the pinned
population, not readings of it. They are separate from the proposed reference
points and the Go test coverage in the [release decision](#release-decision),
and meeting or missing any figure here changes no verdict.

M38.2 has been executed and its tasks below are checked, as are M38.1's and
M39's. The planned sections after M39 follow the order the
[M39 reassessment](#m39--explanations-and-optimization-guidance) proposes, which
carries forward the [2027-01-01 reconciliation](#post-m36-reconciliation-of-2027-01-01)
priority. M38.3 remains conditional on a demonstrated dependency and has not
started, and none of the M38.1 or M38.2 proofs, nor the M39 guidance obligation,
needs it. The table above records progress through the M39 sub-milestones.
Every future task below stays unchecked. Each
increment delivers a useful explanation beside its evidence, so the M39
obligations were worked throughout rather than saved for the end, and the
reassessment checkpoint before M40 stands below.
M40 stays last and needs separate owner authorization.

Acceptance for each future increment extends the
[milestone review procedure](#selecting-the-next-scope). Compare against the
previously accepted revision and the audited M10 tool at `e004d9b`, verify the
group 1 to 3 fingerprints against the recorded values and repeat stdout, stderr
and exit status, attribute every withdrawal by identity, including those a fix
caused, and report growth found by project separately from constant movement,
conditional results and cases. Count a partial statement or call gain apart from
a newly bounded whole caller, and weigh maintenance and usefulness beside both.
Keep the modeled execution and storage costs of analyzed code separate from the
analyzer's own elapsed time, memory and output. Never weaken a proof to reach a
target. Read every increment against the three jobs in [section 1](#1-mission).
For Understand, ask whether the evidence answers how this code scales and what
makes it expensive. For Improve, ask whether an offered alternative rests on a
defensible case with its trade-offs. For Protect, ask whether the comparison
answers whether the change made it worse without overstating a new violation or
a lost proof. An explanation a developer cannot use, a claim the evidence cannot
support or a comparison that misleads all fail the product test however sound
the proof is.

#### M35.2 — Reusable callable summaries and cost composition

Compose proved callables through ordinary program structure, reusing the existing
callable indexes, costs and evidence instead of adding a recognition engine.
Depends on the accepted M35.1, because composition inherits the semantic
validity premise of every callee it reads. The scope is composition of existing
callable facts plus any justified internal facts they need. No new public shape
joins without a compatibility review.

- [x] Carry a callable's summary through ordinary expressions, assignments, local
  variables and bounded call chains, so a proved result composes wherever the
  existing evidence reaches.
- [x] Preserve the actual and formal dimension correspondence, receiver, argument
  and result evaluation, effects, assumptions and the termination argument across
  every composition step, and propagate residual assumptions and the derivation
  to the existing consumers of the bound.
- [x] Close the demonstrated M35 package gaps for each specified ordinary
  combination. Direct `Sum(x)` stays linear through a local variable and
  through fixed-cost `Leaf(Sum(x))`, and a second wrapper of the scalar leaf
  and a wrapper of the proved `len` helper stay constant under clean package
  controls. These four are separate synthetic controls outside the pinned groups,
  in the style of the [earlier milestones' controls](#m34--values-storage-and-copying),
  and no pinned declaration is among them. Where a premise is missing, stay
  unknown with its blocking premise named. Completion also requires the two
  pinned-input results to hold on the pinned inputs — the established `Parsed`
  wrapper and the conditional `Arg` wrapper of
  [M33](#m33--function-and-method-composition) — and equivalence for retired
  paths.
- [x] Refuse ambiguous or dynamic dispatch and cycles without a termination
  argument, while preserving proved recursion such as the halving rule and
  proved nested-loop bounds such as the equal-pair scan.
- [x] Retire a specialized forwarding path only after the composition is shown
  equivalent on its own fixtures and near misses, and name each responsibility
  the retired path carried.

Under the shared baseline, the M35 package controls and the M33 `Parsed` and
`Arg` contrast behave as recorded, and every retired path is demonstrably
equivalent on its own fixtures and near misses.

**Progress at the first increment (`0b87c86`).** Independently accepted; the
milestone is not. One shared straight-line combination now states the cost of an
assignment, a short declaration, a `var` declaration, a return and one
fixed-width arithmetic step
from the costs of the parts it evaluates, and a call of a proved scan helper or
of a scalar leaf feeds it the bound its own rule or index already holds.
Direct `Sum(x)`, `v := Sum(x); return v` and `return Leaf(Sum(x))` each state
the caller's own Θ(1 + n) in the length its own parameter held at entry,
established and with no assumption, in a selection in either physical file order
and in a single file; the traversal is charged once at its call and a later read
of the local that holds it stays Θ(1). A body that holds no branch, loop or
unproved call and ends at its own end states that sum, and its evidence names
only the statements that ran. No specialized forwarding path was retired: the
seeded, two-pass, sum and repeated-scan proofs and the guarded and nested bounds
keep their own rules, and the fixtures that asserted a refused whole-body
recognizer "publishes nothing for the operand that did match" now state the
bound the operand really earns beside the declaration that stays unknown.

A bound states work every invocation pays for, so the combination refuses a
growing claim over an operation that may not run to completion — a division or
remainder that may divide by zero, a shift whose count may be negative, an index
outside the storage it reads or an access through a nil pointer — while the parts
that ran keep the bounds they earned. Constant work is untouched. Parameter
rewrites are tracked per object rather than per declaration, with parenthesized
destinations, range stores and addresses included, and the walk marks a parameter
for any store anywhere in the body rather than reading call order, so a rewritten
parameter loses its own call and a healthy peer keeps its proof. A scan call over
a length the body may rewrite stays unknown; a length beside
a growing operand leaves the composed bound conditional on the predeclared name
not being shadowed in another file, and directory settlement promotes a
conditional constant only, so that bound stays conditional.

**Progress at the second increment (`c4baacf`).** Independently accepted; the
milestone is not. The first reusable callable summary now exists: a free-function
wrapper chain settles, by checker object and lazily, which declarations of the
whole selection are wrappers whose
bound a caller may compose. A wrapper is a declaration the ordinary rules already
bound whose straight-line body makes no call but one to a scalar leaf, a plain
scan helper, another proved wrapper or the predeclared `len`, stores only in the
parameters and locals it declares, reads no storage outside them and reaches its
own end. A call reads the bound that declaration already states and adds the
actual costs of all its arguments beside a constant for the invocation and the
fixed-width result. `Top` over `Wrap` over `Twice` stays constant and the wrapper
of the proved `len` helper stays constant under a clean active package and
conditional where the shadow premise is unsettled; these are the third and fourth
of the four synthetic controls above, and the first two held at the first
increment. A wrapper over a plain scan is an additional control and states the
caller's own Θ(1 + n) in the length its own parameter held at entry.

The consolidation is internal. One shared constant-callee combination now states
the cost of a scalar-leaf call and of a call of a wrapper of one constant bound,
the invocation-form refusals are split out so both read them, and the reason names
the callee's kind instead of restating the leaf's wording. Both compose a
supported growing argument at its actual cost, and they differ only once every
argument cost is constant: a scalar leaf then requires each argument to be an
established unconditional constant, while a wrapper composes a supported
conditional argument and keeps the premises of both the argument and the callee,
so a conditional `len` or map length rides up onto the call instead of being
refused. The whole-declaration verdict is memoized per analyzer, so the chain and
the walk read one derivation of each declaration's bound. The first two checklist items stay
open on partial coverage: direct `Leaf(Size(xs))` remains unknown even with an
established `Size` in a clean directory, because the scalar leaf checks its
argument before the `len` settlement completes, while `W(Size(xs))` through a
wrapper composes. No specialized forwarding path was retired, and retirement
stays conditional: the distinct receiver, seeded, pass-count and return evidence
are retained because the wrapper composition does not reproduce what those proofs
carry, nothing was removed, and no equivalence is claimed. The leaf, method,
word-transform, table, seeded, two-pass, sum and repeated-scan proofs keep their
own indexes, wording and evidence, and a wrapper's own declaration keeps
publishing the bound it earned.
Nothing here re-derives a declaration proof the ordinary composition already
gave.

The gates are the rule's limits and hold for a constant bound exactly as for a
growing one. A cycle is refused by the chain's own in-progress record rather than
by a termination argument, a call through an interface names no declaration to
settle, a name the source declares twice answers to no wrapper, and a body that
moves storage outside its declaration, returns before its last statement or may
not reach its own end states no bound a caller may charge however constant the
declaration looks. A growing wrapper maps its size only over an argument that
denotes, by the checker's own object, an unchanged plain `[]int` parameter of the
declaration holding the call, so a reslice, a derived slice, a package variable,
a field, a rewritten parameter and a second size stay unknown; there is no
general receiver chaining. Logarithmic, nested, sequential and triangular
growth is not carried across a call.

One consumer expectation moved with the rule. The package-mode control in
`cmd/gobigo` that asserted a declaration one hop past a forwarded-scan proof stays
unknown now states the composed bound, because a plain wrapper one hop further out
is exactly what this rule composes; the reslice case beside it still decides
nothing, and the envelope, selection and context-file assertions are unchanged.

**Measurements across both increments.** Both comparisons ran
`bash tools/measure/measure.sh` from a clean checkout under Go 1.27.4 on Darwin
arm64, with the same `28de361` group 1 pin, group fingerprints and local-history
caveat as [M35.1](#m351--semantic-validity-and-declaration-identity) records, over
the ranges `709282a..c4baacf` against the accepted M35.1 revision and
`e004d9b..c4baacf` against the accepted M10. Each command runs twice within each
revision and the two runs agree byte for byte in stdout, stderr and exit status;
the identical check JSON recorded below holds only against `709282a`, not against
M10. Every per-group value in the [M35.1 counts
table](#m351--semantic-validity-and-declaration-identity) is unchanged and the
JSON reports are identical: 247 established, 133 conditional and 3,135 unknown
of 3,515 declarations, 3 of them case-only; 4,870 bounded statements including
conditionals over 25,734 four-space statement headers; 46 storage rows on 22
declarations; and constant-budget verdicts of 245 within, 2 over and 3,268
inconclusive — zero gross gains, losses or transitions in single declaration
bounds, cases, statement headers, storage or budget. Explanation output differs
in groups 1 and 3 only: more specific `isUnknownTime` argument refusals,
initializer wording, and one group 3 movement where the `isReaderValueDelimiter(b)`
expression at `jsonparser` v1.6.1 `reader_parser.go:576:6` moves from unknown to
established Θ(1) while its enclosing branch statement stays unknown. Against M10,
every movement is exactly as the [M35.1 record](#m351--semantic-validity-and-declaration-identity)
states it in aggregate: +20 established and +20 conditional declarations, +646
established and +625 conditional statement bounds, storage gains of 7 additional,
7 output and 2 cumulative rows, 3 case-only results, 18 verdicts to within budget
and 2 to over, with no evidence lost.

**Controls.** All four synthetic controls hold, and the pinned `pflag` `Parsed`
wrapper stays established Θ(1) with the `Arg` wrapper conditional, as M33
recorded; halving `Depth` and the equal pairs stay proved. Shadow, mutation,
cycle, rejected-peer and unsafe-access controls hold, deterministic `check` and
`analyze`, violation precedence and byte-exact LF and CRLF annotate, refresh and
strip round trips are verified.

**Frozen corpus replay.** The 40 pairs frozen at `7b30583` keep their
expectations, and the replay follows the [M35.1](#m351--semantic-validity-and-declaration-identity)
procedure against `709282a`: each side's package check, package and file
explanations and package analysis run twice, and both comparisons run twice per
pair, deterministic in stdout, stderr and exit status.

The analyzer change touches one pair's after source alone. Pair 15's Work side is
unknown at `709282a` and a conditional linear bound at `c4baacf`, and bounded Work
statement headers across the after sides move from 154 of 197 to 155 of 197. This
is distinct from the within-pair movement below, which counts the two source sides
of a pair against each other at one analyzer.

Within a pair at `c4baacf`, pair 15's Work side moves from the established
Θ(1 + n·(m + 1)) its before source still holds, with `n = len(rounds)` and
`m = len(xs)`, to a conditional Θ(1 + n) on its after source, with `n = len(xs)`:
one scan through a local, then multiplied by `len(rounds)`, the `len` shadow
assumption remains, and the short declaration becomes an established linear bound.
That is an equal-size reduction in the source assuming the arithmetic fits, and
`compare` emits no explicit growth direction, so none is reported. The Work
verdict moves from over budget to inconclusive on a linear bound; both comparisons
exit 3 and `--protect-proven` still names the lost proof. The Work-only split is
22 established, 3 conditional and 15 unknown before and 21, 3 and 16 after;
bounded Work statement headers move from 152 of 190 before to 155 of 197 after.
Storage evidence, the case-bearing sides of 5 before and 2 after, the four of five
predicted losses and four of five predicted gains, the 2 of 8 budget proxies in
each direction and both comparison variants' exits stay as the M35.1 replay
records them. Gross before→after movement inside the Work measure is 8 established
gains against 9 established losses and 2 conditional gains against 2 conditional
losses, including pair 15's established-to-conditional move. No claim of source
improvement follows from this replay.

**Tool cost.** In the same separate timing series as
[M35.1](#m351--semantic-validity-and-declaration-identity) — one warmup plus
three timed runs on the group 3 targets, elapsed medians of the post-warmup runs
and maximum RSS across all four runs from `/usr/bin/time -l` — `709282a..c4baacf`
holds `check` at 60 to 60 ms with maximum RSS from 38.91 to 40.17 MiB and
731,634 stdout bytes unchanged, and `explain` at 90 to 90 ms with maximum RSS
from 37.80 to 36.70 MiB and stdout from 3,681,813 to 3,682,562 bytes. No trend
is claimed.

**Burden.** The range `709282a..c4baacf` adds 1,375 lines and removes 137
non-test Go lines, plus 1,969 added and 166 removed Go test lines. The burden is
substantial against the narrow pinned gain, and this record asserts no final
signoff.

**Progress at the closing increments (`366527f` to `2a33cbd`).** Independently
accepted through `2a33cbd`; the owner review is pending and no owner
acceptance, integration, readiness or release claim follows. The composition now
covers the remaining checklist chains. `366527f` composes conditional arguments
consistently through free-function leaf and wrapper calls, so a direct
`Leaf(Size(xs))` is established in a clean package, closing the partial coverage
the second increment record named. `82450cd` maps a growing free wrapper's cost
through the corresponding argument by formal position and checker identity, even
through reordered chains, charges even unused actuals and retains the
assumptions, and refuses mixed sizes. `740090b` withholds a growing bound across
a table-indexed callee that may panic before the scan: four false over verdicts
become inconclusive in a separate synthetic package in each file order, an
independent over is retained, and safe table indices are conservatively blocked
too. `d2e0e4a` shares the constant-callee argument composition with the scalar
method leaves, the unsigned word transforms and the constant tables, and
`2a33cbd` carries a scalar value method leaf and a capacity read through a free
wrapper while keeping the map premise: `n.Id(Sum(x))` is locally linear through
the wrapper and later reads stay constant, while a duplicate method and an
indirect receiver are refused. A scan can write shared elements without
altering its size. There are no arbitrary method chains and no new growth
classes.

The retirement landed in `7a5a62b`, which removed `forwardedScanCall` and the
separate direct forward cost construction: the resolved non-self call reuses
`scanHelperForward` with unchanged caller parameter, type, validity and pass
count, and `classifyScanHelperCall` covers the direct binding. The shape and
publication to declaration, return, call, the specialized seeded, repeated, sum
and other math proofs are retained with their distinct evidence, so each
responsibility the retired path carried names the proof that keeps it. Eighty
eight byte-equal comparisons ran from `d2e0e4a` to `7a5a62b` — 11 controls,
including repeated, mutation, alias, reslice, cycle, rejected helper, shadowed
`len` and nested chain, each in 2 file orders across package check, explain and
analyze plus isolated explain — beside the existing fixtures.

**Measurements across the closing increments.** The measurement driver used the
same environment, pin fingerprints, historical caveat and repeat protocol as
the preceding record, over `c379e21..2a33cbd` against the immediate predecessor
and `709282a..2a33cbd` against the accepted M35.1 revision. Per group
(established/conditional/unknown; bounded statements; within/over/inconclusive
verdicts): group 1 66/92/1,536, 2,428, 64/2/1,628; group 2 67/4/405, 987,
67/0/409; group 3 118/37/1,190, 1,463, 118/0/1,227. Totals are 251 established,
133 conditional and 3,131 unknown of 3,515 declarations, 4,878 bounded
statements of 25,734 four-space statement headers, and 249 within, 2 over and
3,264 inconclusive verdicts. The only movements are +1/+3/+0 unknown to
established declarations and inconclusive to within verdicts
(`noEdgeWhitespace`, `math/bits` `Reverse`, `ReverseBytes` and `Len`) and
+1/+7/+0 unknown to established statements, with no losses, the same 3 case-only
results and 46 storage rows on 22 declarations. Against the audited M10 at
`e004d9b`, per-group established gains are 6/14/4 and conditional gains 1/0/19,
statement gains 725/146/408 (654 established and 625 conditional overall),
within-budget gains 4/14/4 and over verdicts 2/0/0, with the same storage and
case gains as the M35.1 comparison against M10 and no losses. The payoff is
narrow.

The 40 frozen pairs replay identical outputs and statuses from `c379e21` to
`2a33cbd` across every command, twice per pair as the preceding replay
describes, including the protected comparisons; the per-pair results refer to
the preceding record. `compare` emits no explicit growth detection. All prior
synthetic and pinned controls hold, the halving `Depth` and equal-pair
`CountEqualPairs` proofs are preserved, and `make qa`, `make build` and
`make test-cover` (94.2% overall, 94.5% for the analysis package) pass, with
deterministic JSON and CLI exits, verdict precedence and byte-exact LF and CRLF
refresh and removal verified. In the same separate group 3 timing procedure from
`c379e21` to `2a33cbd`, `check` holds a 60 ms median with maximum RSS from
40.12 to 39.72 MiB and 731,634 stdout bytes unchanged, and `explain` holds a
90 ms median with maximum RSS from 36.47 to 40.11 MiB and stdout from 3,682,562
to 3,683,223 bytes. No trend is claimed.

**Burden and closure.** The net diff since `c379e21` adds 395 and removes 310
non-test Go lines plus 1,173 added and 53 removed Go test lines; the full range
since `709282a` adds 1,569 and removes 246 non-test Go lines plus 3,133 added
and 210 removed Go test lines. Weigh this burden at M35.4. The independent
engineering review is closed through `2a33cbd`; the owner review is pending, no
owner acceptance, integration, readiness or release claim is made, and M35.3 is
next.

#### M35.3 — Value relationships and materialization

Model how values relate to storage before any copy or materialization claim, and
compose the result through the accepted M35.1 and M35.2 machinery. The scope is
relationships and measures over existing evidence only. No new public shape
joins without a compatibility review, and no claim states physical allocation.

- [x] Cover lengths, capacities, offsets, provenance and rooted access paths, with
  aliasing, mutation, copying and materialization as explicit relationships. Track
  hidden operand work, integer boundaries and empty-input behavior. The offset `n`
  is proved for the final store only, and no arbitrary offset, alias or mutation
  propagation is claimed.
- [x] State additional peak, output and cumulative logical storage and lifetimes
  as distinct measures, and claim no physical allocation. Each of output and
  cumulative reads the same backing storage and is never summed, and the
  additional peak stays distinct.
- [x] Carry the disposable investigation's examples as conservative controls.
  The canonical clone conditions and the guarded `bytes.Clone` storage proof stay
  beside them.
- [x] Turn the investigation's failures into conservative controls. Conflating
  `a.S` with `b.S`, collapsing `n + n`, missing a selector call or a quadratic
  store right-hand side, and misstating the self-copy logical count and the empty
  output were each caught by narrowing.

The analyzer stayed unknown at M35 even in reduced units. The disposable
investigation recorded below is historical: it ran at `340db10`, before this
milestone's implementation, and is kept as the feasibility evidence and control
source rather than as current behavior. It ran a standard-library probe. In
isolated reductions the probe combined shared operation facts to suggest a
conditional Θ(1 + n) under logical per-element costs, representable lengths and
successful allocation
for `jsonparser` `CompiledPath.Parts`, which copies `n` string descriptors from
`c.parts` into a fresh length `n`, and for `toml` `Key.add`, which copies `n`,
stores at `n` into `n + 1` and holds one slot even when `n` is 0, plus a
combined field-copy-and-store case. `jsonparser` `WriteToBuffer` earned only a
weaker fact of caller-provided storage, `min(len(buffer), len(str))` bytes
copied and a result of `len(str)`. A self-copy states a logical count equal to
the length, which says nothing about actual data movement. The revised probe
panicked on an opaque value as the copy source and rejected whole ill-typed
units, and the probe was discarded. Treat the investigation as feasibility only.
It establishes no package, production, performance or coverage gain.

Acceptance requires demonstrated reuse beyond the motivating fixture, a copy
count kept distinct from the returned result, and new failures refused safely,
without panicking or suppressing healthy neighbors, beside the
shadowed-built-in controls and the intact M34 transfer and clone proofs.

**Progress at the first increment (`f4dbcbc`).** A built-in copy over a rooted
operand now reads the operand as its object plus its complete direct field path,
so the copy counts logical elements over existing storage instead of restating a
length. A self-copy states the logical count equal to its own length and makes no
claim about actual data movement. `jsonparser` `WriteToBuffer` stays unknown: the
`min(len(buffer), len(str))` bytes-copied measure stays distinct from the
separate returned `len(str)`.

**Progress at the second increment (`262fca5`).** One materialization proof now
derives the canonical clone's cost and its field copy evidence together, over
equal lengths with an explicit equal capacity and `int`, `byte` and `string`
elements.

**Progress at the closing increment (`e9e2610`).** The same reader now proves the
exact final store at `n` into a fresh `n + 1` allocation, including `toml`
`Key.add`, as a conditional Θ(1 + n) in time, where `n` is the source length,
with logical output and cumulative storage each a conditional Θ(1 + n) of their
own and two distinct measures of one backing, never summed, beside an additional
peak of Θ(1), a successful allocation, built-in premises, `len < MaxInt` and the
empty input retaining one slot. A plain clone states output and cumulative Θ(n)
and no physical claim.
`jsonparser` `CompiledPath.Parts` and the combined field-plus-store case stay
explanations only: no public field dimension and no bound or space claim.
Offset `n` is proved for the final store, an existing subslice descriptor shares
its storage, and no arbitrary offset, alias or mutation propagation follows. The
guarded `bytes.Clone` storage proof, the scratch and lifetime evidence and the
M34 controls are retained.

The relationship carries no value substitution through arbitrary calls. On the
independent probe, a scalar method wrapper `Via(n, x)` calling a scan is linear
locally while a later read of its result stays constant, and a copy between them
keeps the declaration unknown; using `Via` for the store is still refused even
though the call's cost is known. M35.1's shared semantic validity and M35.2's
composition are reused as recorded, with no new growth classes.

**Measurements.** The measurement driver, group pin, repeat protocol,
environment and historical qualifications are the ones
[M35.2](#m352--reusable-callable-summaries-and-cost-composition) records, over
`70951b6..e9e2610` against the immediate predecessor. Against that predecessor
the only movement is `toml` `Key.add` in group 3 moving from unknown to
conditional, with one added additional, output and cumulative storage row, and
no losses and no budget changes. Totals are 251 established, 134 conditional and
3,130 unknown of 3,515 declarations, 4,878 bounded statements of 25,734
four-space statement headers, the same 3 case-only results, 49 storage rows on
23 declarations, and 249 within, 2 over and 3,264 inconclusive constant-budget
verdicts.

Against the audited M10 at `e004d9b`, per-group established gains are 6/14/4 and
conditional gains 1/0/20, statement gains 725/146/408 (654 established and 625
conditional overall), storage rows 3/7/9, case-only results 0/3/0 and
within-budget gains 4/14/4 and over-budget gains 2/0/0, with no losses. The
payoff is narrow.

**Controls.** Forty-eight extra-slot package probes (24 variants in each of two
physical file orders), 36 field controls and 18 plain controls hold. Distinct
roots and fields, `len` plus `len`, a wrong store, a hidden selector, a quadratic
store right-hand side, an empty trap, a rebind, a reslice, aliases, mixed defined
slices, duplicate methods, rejected dependencies, opaque sources and shadowed
built-ins are each refused as applicable, and healthy neighbors stand.

**Frozen corpus replay.** The 40 frozen M32 pairs replay with outputs and status
identical to `70951b6` across every command, repeated per the M35.2 protocol
including the protected comparisons. `compare` emits no explicit growth
detection. `make qa`, `make build` and `make test-cover` pass (94.3% overall,
94.5% for the analysis package), with deterministic CLI and JSON output and exit
codes, verdict precedence and byte-exact LF and CRLF repeated refresh and exact
removal verified.

**Tool cost.** In the same separate group 3 timing procedure, `70951b6..e9e2610`
holds `check` at a 60 ms median with maximum RSS from 39.62 to 38.80 MiB and
stdout from 731,634 to 732,719 bytes, and moves `explain` from 90 ms to 100 ms
with maximum RSS from 36.78 to 36.58 MiB and stdout from 3,683,223 to 3,689,059
bytes. No trend is claimed.

**Burden and closure.** The range `70951b6..e9e2610` adds 1,180 and removes 132
non-test Go lines plus 1,568 added and no removed Go test lines. That burden is
substantial against the narrow gain, and M35.4 should prioritize subtraction.
The independent engineering review is closed through `e9e2610`; the owner review
is pending, no owner acceptance, integration, readiness or release claim is
made, and M35.4 is next.

#### M35.4 — Architectural consolidation and validation

Evaluate the whole increment independently before M36 starts. Depends on the
accepted M35.1 to M35.3. The scope is evaluation and subtraction only. M36 does
not start on a readiness decision alone.

- [x] Independently evaluate every foundation from M35.1 to M35.3 on previously
  unseen combinations drawn from authorized development material beyond the
  motivating examples, following the [proof rule controls](development.md#support-a-new-proof-rule).
- [x] Remove superseded implementation, obsolete recognizers and redundant checks
  where equivalence is demonstrated, and name the responsibility each removal
  retires, following the [replacement process](development.md#retire-and-consolidate).
- [x] Assess maintainability and measured payoff explicitly, including
  architectural burden, growth, correctness, effectiveness, performance and
  generalization, with production and test growth and the tool's runtime, memory
  and output cost under the shared measurement baseline, and explain any
  machinery the consolidation retains.
- [x] Decide whether sound generalization beyond the motivating examples makes
  M36 ready to start, or record the blockers for the owner. Record the decision
  with its evidence in this roadmap.

**Evaluation.** Twenty-five combinations beyond the motivating examples, each in
both physical file orders and through package `check`, `explain` and `analyze`
plus an isolated `explain`, give 200 byte- and exit-equal comparisons, and eight
more against a separate routing fixture. `Pipe` passes the result of a linear
`Acc` scan into the constant-time `Digit.Shift` method, and `Relay` reorders the
arguments of `Pipe`, so binding its result costs linear time and reading the local
again costs constant time, while nested `(k.L.D).Shift(Acc(x))` is linear and its
promoted and indirect forms are refused. A competing pointer method reached
through an alias invalidates the dependent chain in both orders while the
independent scan stays over and the healthy neighbor stays constant. A cycle, an
early return, a missing body, a rejected alias and an empty trap are each
refused. A clean `MapRead(m map[int]int)` returning `Clear(len(m))` is not
unknown: it carries a conditional constant bound that retains the map
entry-count assumption. For copying, a `copy(k.L.A, k.R.A)` of two full paths
counts the minimum of the two lengths and compares against a self-copy over the
same path at its own length, a nested `byte` field plus a store is weaker
only, and a wrong path or a hidden selector is refused; anonymous, named and
aliased struct fields keep weaker facts and pointer roots fail. The earlier
tables, the M35.2 table-trap and method controls and the M35.3 copy and
materialization controls hold.

**Subtraction.** At `65bd777`, `scalarReceiverReference`'s `rootedVariable` plus
its second directness walk is retired in favor of the `operandReference` single
direct field walk that copying and materialization already use, and the general
`rootedVariable` stays where promotion or indirection can be admitted.
`familyValues` replaces both `slotValues` and `materializationRoot`. It resolves
one root and an optional store parameter, and `composeClone` selects one reader
from the root type, dropping the retry of a make-copy-return on a field path and
the forwarding
`fieldMaterialization` wrapper. The distinct ordinary and extra slot syntax, type
and lifetime gates stay necessary, because aliases, a parenthesized source, an
explicit capacity and `n` against `1 + n` each still need their own gate, and
specialized mathematical proofs are still required where the termination and case
premises differ.

**Measurements.** The measurement driver, group pin, repeat protocol,
environment and historical qualifications are the ones
[M35.2](#m352--reusable-callable-summaries-and-cost-composition) records, over
`dbab951..65bd777`. All three groups are byte and exit identical under `check`
and `explain` across that range, with no gains, losses or transitions; see
[M35.3](#m353--value-relationships-and-materialization) for the exact totals and
for the per-group gains against M10 at `e004d9b`, replayed independently and
unchanged, with no losses. Across M35.1 to M35.4 against M35 the movement is
4 established, 1 conditional, 8 bounded statements and 3 storage rows added,
with no losses and still 3,130 unknown of 3,515 declarations. The 40 frozen pairs
were frozen in their inputs and expectations at `7b30583` and replay identically
between `dbab951` and `65bd777`, including the protected comparisons per the
prior procedure, and `compare` emits no explicit growth detection. No claim is
made about the reserved sample. `make qa`, `make build` and `make test-cover`
pass (94.3% overall, 94.5% for the analysis package), with deterministic CLI and
JSON output and exit codes, verdict precedence and byte-exact LF and CRLF
repeated refresh and exact removal verified.

**Tool cost.** In the same separate group 3 timing procedure,
`dbab951..65bd777` holds `check` at a 60 ms median with maximum RSS from 40.23 to
40.09 MiB and stdout unchanged at 732,719 bytes, and moves `explain` from 100 ms
to 90 ms with maximum RSS from 36.17 to 41.31 MiB and stdout unchanged at
3,689,059 bytes. No trend is claimed.

**Burden.** The range `dbab951..65bd777` adds 134 and removes 195 non-test Go
lines with the Go test lines unchanged, while the whole M35.1 to M35.4 range
`340db10..65bd777` adds 3,193 and removes 581 non-test Go lines plus 5,299 added
and 253 removed Go test lines. That is a significant maintenance burden against a
few whole gains, offset in part by sound refusals, shared responsibilities and
reusable local evidence.

**Decision.** Positive: sound generalization beyond the motivating examples makes
M36 ready to start, within the approved direction and under the separate owner
authority that authorized this evaluation. The owner review is pending and no
owner acceptance, integration or release readiness claim is made, and no broad
payoff is claimed. The evidence warrants testing composition across the existing
mathematical families rather than more
narrow clone forms, and the public contracts stand. M36 should evaluate mixed
traversals and the effect on proof preservation, and the mandatory reassessment
stands before any M37 to M40 work.

#### M36 — Loops, searches and traversals

M36 starts only after a positive M35.4 readiness decision, and composes the
M35.1 to M35.3 foundations rather than adding a further recognition engine.

- [x] Compare one full pass over each of two independent slices, which costs
  Θ(1 + n + m), against scanning the second slice on every outer visit, which
  costs Θ(1 + n·(m + 1)) and leaves Θ(1 + n) when the inner slice is empty.
  Explicitly assume fixed work per visit in both formulas and identify n and m
  as the two slice lengths. Report the work per visit separately from the
  cumulative work.
- [x] Test searches with early exits, loops whose termination needs a progress
  argument and index arithmetic near integer overflow, and include a proved
  constant-cost helper and an unsupported helper as controls.
- [x] Consider mixed indexed and range traversals, including over two independent
  slices, early exit and exhaustion in the `jsonparser` `tokenEnd` and
  `nextTokenConfig` paths, and helper substitution behind a proved traversal,
  composing the M35 foundations.
- [x] Use the frozen corpus pairs 07, 15, 24, 36 and 37 as composition controls,
  whose expectations at `7b30583` stay independent of the analyzer under review.
- [x] Complete the mandatory reassessment after M36 before any M37 to M40 work.
  Review whole-declaration gains and losses and whether change detection works
  in practice. Check that the results generalize beyond the specific comparisons
  above while the final unseen sample stays preserved. Review the remaining
  combinations, correctness and evidence preservation, the architecture, the
  growth and maintenance cost of the code, the runtime, memory and output size,
  and the feasibility and priority of M37 to M40 or of alternative and
  additional work. Reassess when gains are narrow or complexity is
  disproportionate, and skip work without practical value.
  Refer material direction changes to the owner.

**Rules.** Two sequential full passes over independent slices state Θ(1 + n + m)
for `n` and `m` the two slice lengths, and scanning the second slice on every
outer visit states Θ(1 + n·(m + 1)), which leaves Θ(1 + n) when the inner slice
is empty and Θ(1) when the outer one is. Both formulas assume fixed work per
visit, and the work per visit stays separate from the cumulative work; only the
nested forms decompose further, into `n` inner setups and `n·m` body visits. A
range traversal and a strict indexed traversal of a free function compose in
either order through the existing `composeIndexed`, which shares one validity
premise, one set of headers, object roles and traversal walk, and states Θ(1 + m)
of inner work per outer entry. Only the mixed proof retains the built-in `len`
assumption, on its declaration and outer loop bound Θ(1 + n·(m + 1)) and its
inner bound Θ(1 + m), and it does so even in package mode; both plain range
controls state established bounds with no such assumption. No new storage or
iteration count records follow from any of them: the index limit of at most
`MaxInt` and the stable slice lengths justify termination, not storage.

**Controls.** One hundred eighteen package checks in both physical file orders
combined hold, including swapped roles, different scalar bodies, stores, rejected
duplicates and constants, counter writes, and independent over and within-budget
controls. The [M35.4](#m354--architectural-consolidation-and-validation)
comparisons are unchanged at 200, and its table-trap and method controls hold.

**Independent reductions.** For searches and index arithmetic, the independent
sum `xs[i]` with a strict `i < len(xs)` guard, a zero start and a unit step
states a conditional bound, and the three near-miss variants all stay unknown:
an inclusive `i <= len(xs)` guard admits an invalid index, a stride of two can
wrap from `MaxInt - 1` when the length is `MaxInt`, and a body that undoes the
step defeats progress. A range scan for one byte key that skips nonmatching
elements and returns an index or `-1` states an established best Θ(1), including
an empty slice, and a worst Θ(1 + n) for a last element or a miss; this
single-byte KEY control is where the `-1` result stays supported. Changing the
exhaustion result alone to `len(data)`, adding an ignored `Config` parameter, or
adding a second fixed byte to the key test each loses cases, and the fixed-byte
tests with `-1` stay unknown even without the `Config`. The pinned `jsonparser`
paths remain unknown, each with its own shape: `tokenEnd` skips non-delimiters
and returns the first delimiter index or `len(data)` on exhaustion, while
`nextTokenConfig` ignores the `Config`, skips whitespace and returns the first
other index or `-1`; their delimiter and whitespace sets, the `Config` and the
`-1` result are not settled, and a bound would have to justify an attainable hit
and a miss rather than special-case one. For helper substitution, an inline `x+1` inside a
scalar scan stays linear, while a `Leaf(x)` returning `x + 1` proves a constant
call and assignment yet leaves the traversal unknown, as a missing body does.
A `Trap(x)` returning `20/x` is itself Θ(1) but can panic, so cost alone does not
establish completion or the absence of effects. The existing repeated complete
scan helper still yields a nested bound that is established.

**Measurements.** The measurement driver, group pin, repeat protocol, environment
and historical qualifications are the ones
[M35.2](#m352--reusable-callable-summaries-and-cost-composition) records, over
`519a295..1156162`. All three groups are byte and exit identical under `check`
and `explain` across that range, with zero movements, and the M10 tool at
`e004d9b` replays unchanged per the gross results
[M35.3](#m353--value-relationships-and-materialization) records, with no losses.
The pinned population holds 251 established, 134 conditional and 3,130 unknown
of 3,515 declarations including 3 case-only, 4,878 bounded statements of 25,734
and 49 storage rows on 23 declarations. In the same separate group 3 timing
procedure, `check` moves from a 60 ms median to 70 ms with maximum RSS from 40.25
to 39.78 MiB and stdout unchanged at 732,719 bytes, and `explain` holds 90 ms
with maximum RSS from 35.58 to 35.77 MiB and stdout unchanged at 3,689,059 bytes.
No trend is claimed. `make qa`, `make build` and `make test-cover` pass (94.3%
overall, 94.5% for the analysis package), with deterministic CLI and JSON output,
exit codes and verdict precedence, and byte-exact LF and CRLF repeated refresh and
removal verified.

**Frozen corpus replay.** The 40 pairs were frozen in their inputs and
expectations at `7b30583` and were repeated per the prior protocol. Only pair 36
changed against [M35.4](#m354--architectural-consolidation-and-validation), and
its after side alone: its nested pair moved from unknown to conditional and both
loops became newly bounded. The focal `Work` declarations across the two source
sides count 22 established, 3 conditional and 15 unknown on the before sides
against 21, 4 and 15 on the after sides, the case-only subset falls from 5 to 2
and bounded `Work` statement headers rise from 152 of 190 to 157 of 197, with no
storage movement between tools. Both the plain and the protected comparisons hold
10 exit 0, 6 exit 2 and 24 exit 3 unchanged, and `compare` emits no explicit
growth relation, so none is reported. What the comparisons do flag is a budget
crossing and a proof loss. The crossings are still 2 of 8 increased and 2 of 8
reduced, and the expected proof losses and gains are captured 4 of 5 each: pair
07 dependent prefixes move linear to unknown, pair 15 nested to conditional
linear misses an equal-size reduction, pair 24 callback and direct stay both
unknown, pair 36 equivalent still loses an established proof, and pair 37
swapped dimension roles are both over budget yet incomparable over the full
two-dimensional domain, because emptying one or the other reverses dominance.

**Burden.** The range `519a295..1156162` adds 188 and removes no non-test Go
lines plus 547 added and no removed Go test lines. The whole M35.1 to M36 range
`340db10..1156162` adds 3,381 and removes 581 non-test Go lines plus 5,846 added
and 253 removed Go test lines, for 4 established, 1 conditional, 8 bounded
statements and 3 storage rows. The reusable local facts are useful, but the
burden is substantial against gains that stay narrow and below the
[M32 interim stretch goals](#m32--analytical-effectiveness-baseline).

**Reassessment and decision.** Whole-declaration gains on the pinned population
are narrow, and the composition work holds on its tested controls: no loss and
one pair transition. Budget crossings and lost proofs are useful
signals, but the tool establishes no direction of growth on these pairs.
Prioritize a scoped M37 feasibility
investigation into complete healthy package `len` settlement, covering the
triangular equal-pair scan and the frozen pairs 15 and 36, while preserving every
other assumption and building no broad dependency loading. Only six pinned
declarations carry a slice length assumption as their sole no-unchecked-source
premise and all six are constant, so no forecast of gain attaches. Among the
unknown JSON reasons, 232 mention an unproved range total and 138 of those also
report further unsupported parts, so the diagnostics overlap. Reuse of completion
and effect facts should come before further traversal variants. M37 to M39 stay
pending. M38 is the higher priority after M37 because budget crossings miss
changes within a class of verdicts. First require structured correspondence
of inputs, assumptions and execution cases, especially on pairs 15 and 37.
Limit M39 to alternatives with proved applicability and explicit trade-offs
such as the equal-pair example. M40 needs separate owner authorization.
The reserved inputs stay untouched. Engineering review closed at `1156162`.
Owner review, integration and release decisions remain open.

#### Post-M36 reconciliation of 2027-01-01

This record separates what the pinned population holds today from the proposed
revision of the plan that follows M36. It adds no measurement, claims no gain,
changes no recorded figure and starts no work. The owner review is pending.

**Stock.** Groups 1 to 3 hold 3,515 named declarations, each reading one single
time bound. At M32 they held 246 established and 132 conditional, 378 in total.
At M36 they hold 251 established and 134 conditional, 385 in total, a measured
net of +7 since M32, with 3,130 unknown. Of the 251 established bounds, 249 are
constant and two grow, the group 1 `foldHash` and `hashLine`. Groups 2 and 3
hold 476 and 1,345 declarations, 1,821 together, and no established growing
bound among them, since all 67 and 118 established declarations there sit inside
the constant budget. One group 3 conditional grows, the TOML `Key.add` method.
The group fingerprints match the M32 record. No historical digest confirms the
M10 equality of the groups 2 and 3 inputs, so the driver assumes that equality.

**Correcting the case-only reading.** M36 measured no incremental case movement
against M35.4, so the case-only figure is not a movement reading. The M36
record's phrase `including 3 case-only` understates the total, because three is
the net addition since the audited M10, not the stock and not the movement
against the predecessor. The current stock holds four case-only declarations
within the 3,130 unknown singles, `bytes.containsRune`, whose established cases
date to M10, and the three trims `bytes.trimRightByte`, `strings.trimLeftByte`
and `strings.trimRightByte`, to which M28 added conditional pairs. The
denominator stays 3,515.

**Where the unknowns sit.** 2,298 of the 3,130 unknown declarations hold more
than one innermost unsupported site, where an innermost site is a reported
statement or expression with no unsupported descendant of those kinds and nested
closures are skipped. Screens over nested opportunities find 375 callers that
link some failed call to an established or conditional declaration and 77 that
require every failed call to be so mapped, and 29 of those 77 hold just one
innermost site, which is a call. These counts are not additive.

The last two screens are disposable and distinct from the filters above. The
first reads 28 sites in 25 callers, screened for reuse of established constant
free-function callees. The second includes that set and adds direct pointer
method callees, reaching 108 sites in 83 callers. The counts overlap. Neither
screen demonstrates safe dispatch or production gains.

**Priorities then and now.** The former M37 package-first priority moves to
M38.3 as a dependency. Recurring common operations stay a priority through M37
as reuse of an established constant callee proof rather than as new recognition.
M38 keeps all six categories internal to the trial and keeps the wider public
rollout deferred. M39 keeps explanation and advice, delivered with each
increment. M40 keeps both unseen sets and the unchanged release gate.
The revised order, with its acceptance examples, near misses, retirement gates
and stop conditions, is in the planned sections that follow.

#### M37 — Callable costs, normal completion and effects

Revised by the [reconciliation](#post-m36-reconciliation-of-2027-01-01). A bound
states work every invocation pays for, so this milestone charges what a call
actually evaluates and keeps that charge separate from completion and from
effects. It reuses an established constant bound on a same-package free function
reached at one direct hop, through the existing typed callable mechanism, its
declaration cache and its validity and cycle safeguards, adding no recognition
engine. The [architecture](architecture.md#callable-costs-completion-and-effects)
names the mechanism, and the specialized math proofs stay. Analysis stays
deterministic, local and offline, every assumption stays explicit and an honest
unknown stays available.

**Engineering record.** The constant-callee route landed as the
[architecture](architecture.md#callable-costs-completion-and-effects) names it.
The shared call form replaces duplicate argument processing and adds no second
index or evaluator. The goal is met. Both real callers hold as whole established
Θ(1) in an intact `--package` directory — `payloadOK` over `noEdgeWhitespace`
with a string actual and the `math/bits` `LeadingZeros` wrapper over `Len` —
beside `ThreeMinusChoose`, an acceptance caller of the guarded helper `Choose`,
which states no assumption and establishes even in isolation, while a caller of
that same helper over a growing actual, `Choose(Sum(xs))`, grows through the
composition. The guarded range body over `Choose(v)` proves Θ(1 + n) with its
exact body count even with repeated calls and exact `n` entries including zero. A
callee reached through a function-value alias is refused, while a sound scalar
type alias on a parameter still passes. An actual trap, writes, callbacks,
cycles, aliases and invalid or duplicate names each keep the caller or loop
unknown, and a healthy peer keeps its own result in
both physical file orders. A trapping actual, or a division inside the guarded
helper, blocks charging a later scan and blocks proving a range's completion,
while the same callee's constant standalone call is still charged. M36's mixed
traversal holds in both orders unchanged and the old unguarded `Leaf` in a range
remains unknown. On the three goals: Understand separates the fixed work per call
from the `n` loop entries, Improve shows which repeated work to inspect without
claiming a faster alternative, and Protect resolves three previously inconclusive
constant-budget verdicts to `within` while detecting no new growth direction. Net
357 production and 1,125 test lines for three whole pinned gains and no new
growing bound is a substantial maintenance cost.

**Measurements, 2027-01-01.** Same pinned driver and protocol as
[M36](#m36--loops-searches-and-traversals): M36 at `7d7c93d` and the audited M10
at `e004d9b` against `e18897a`, on pin `28de361`, Go 1.27.4, Darwin arm64. The
G1–3 fingerprints match M32; no historical M10 digest confirms the external G2 and
G3 inputs, so the driver assumes that equality. Each stdout, stderr and exit
repeated identically. Across M36 to M37 stderr and exits are stable (`check` 2/3/3,
`explain` 0/0/0) and stdout changed; M10 `check` is 3/3/3. All movement sits in
`5bc4b4c` against the docs base `43b6643`, which carries the same M36 code, and
the range increment against `5bc4b4c` shows identical streams, so only the
independent controls show the range benefit. Per group, established, conditional
and unknown: G1 67/92/1535, +1 established against M36 and +7 established and
+1 conditional against M10; G2 69/4/403, +2 against M36 and +16 against M10; G3
118/38/1189, flat against M36 and +4 established and +20 conditional against M10.
Every gain comes from unknown. The total is 254 established and 134 conditional of
3,515, 388 bounded, with 3,127 unknown. The three new whole results against M36
are all established constant: `payloadOK`, and the `math/bits` `LeadingZeros` and
`TrailingZeros` wrappers. Two established growing bounds remain,
GoBigO's `hashLine` and `foldHash`, with zero external and 252 constant. Of the
134 conditional singles, 72 are constant and 62 are growing: 61 of the growing
ones are GoBigO, the standard library holds none, and the only third-party one is
the TOML `Key.add` method. Four case-only declarations
stay in the unknown singles as the [dated
reconciliation](#post-m36-reconciliation-of-2027-01-01) records, unchanged against
M36 and up three against M10. Coverage is 4,885 of 25,734 statements, +7 against
M36 and +1,286 against M10, and 5,530 of 26,627 expressions, +15 and +67, with the
four-space explain headers matched by file, kind, position and occurrence. Storage
holds 49 rows on 23 declarations, unchanged against M36 and +19 rows against M10,
with no lost bound or storage row against either. Fourteen new calls plus one
enclosing subtraction account for 15 expressions. Six still-unknown callers keep
partial gains: `parseField`, `orderFields`, `fieldLines`, `hunksFor`,
`jsonparser` `decodeSingleUnicodeEscape` and `scanComposite`.

**Frozen corpus replay.** All 40 pairs at `7b30583` per the prior procedure,
repeated against M36, give matched paths identical in bytes and exits in both
compare modes, no explicit direction, the same four budget proxies and no new
comparison failures. This links the [M36 replay](#m36--loops-searches-and-traversals)
and makes no M38 claim.

**Tool cost and burden.** On G3 under the same one-warmup-plus-three-timed
protocol, medians run 60 to 60 ms for `check` and 90 to 90 ms for `explain`,
maximum RSS 40.52 to 39.89 and 36.80 to 36.91 MiB and stdout 732,719 to 732,563
and 3,689,059 to 3,693,405 bytes. No trend is claimed. The range `43b6643` to
`e18897a` adds 412 and removes 55 production Go lines plus 1,140 added and 15
removed Go test lines. `make qa`, `make build` and `make test-cover` pass, 94.2%
overall and 94.5% for the analysis package, with deterministic CLI and JSON
output, verdict precedence and byte-exact LF and CRLF repeated refresh and removal
verified. Engineering review is closed at `e18897a`; owner review, integration and
release decisions remain open and no M38 claim attaches.

- [x] Charge a call through one ordinary typed mechanism, so a caller states the
  bound its own body earns from the callee's existing proof instead of a new rule
  per shape, and charge the evaluation of every actual once, including an actual
  whose cost grows.
- [x] State normal completion and effects beside the cost, and infer neither a
  return, an absence of mutation nor reachability from cost.
- [x] Prove a whole caller declaration by reusing an existing established
  constant bound on a same-package free function at one direct hop, with
  `payloadOK` over `noEdgeWhitespace` and the `math/bits`
  `LeadingZeros` wrapper, whose body subtracts `Len(x)` from the fixed `UintSize`
  word size, as the acceptance examples, both whole established Θ(1) through the
  same mechanism, plus a fresh guarded helper reached through a literal or a
  reordered expression as a third.
- [x] Hold the controls for a safe sibling declaration, callbacks, cycles,
  aliases, shadowing, invalid and duplicate declarations, both physical file
  orders and a healthy neighbour that keeps its own result.
- [x] Prove a second consumer before broadening any dispatch, a loop that proves
  its own progress, and require a safe loop consumer beside a trapping or
  mutating helper before that expansion.
- [x] Simplify or retire only through the candidates the
  [architecture](architecture.md#callable-costs-completion-and-effects) names,
  each on the equivalence evidence the
  [replacement process](development.md#retire-and-consolidate) requires.

A trapping actual, or a `Traps(0)` call over a body that computes `20/x`, may
prevent a later scan from being charged. Constant cost before a panic does not
establish a normal return, and it does not justify charging that scan. A
conservative refusal stays available.

Stop and reassess if either real caller needs bespoke recognition or rests on a
premise the evidence cannot support, and report that to the owner rather than
adding a shape for one function.

#### M38 — Complexity change detection

Revised into a limited internal trial that runs immediately after M37. A bound
rising from linear to quadratic in the same input quantity matters even though
both bounds exceed the constant budget, because the verdict stays over budget on
both sides and gives no signal. The current `compare` reports growth-class and
constant-verdict changes and does not rank growth formulas, and the trial aims
to establish the worsening inside those limits.

- [x] Score the tight growth of the same work over the same inputs, in the same
  units, under the same typed dimension roles, domains, assumptions and cases,
  and never score display text, names or verdicts.
- [x] Score all 40 frozen pairs with one fixed analyzer, taking no label and no
  rationale as an input, and report all six M32 categories with misses and false
  claims counted separately in each direction. Justify each match from structured
  evidence for the declaration, the input quantity, the assumption and the
  execution case, keep uncertain evidence inconclusive and report a lost proof as
  incomplete coverage, never as a demonstrated slowdown.
- [x] Check the four budget crossings the M32 record reports, pairs 01 and 02
  within to over and pairs 10 and 13 over to within, two per direction, against
  the zero explicit growth directions on these pairs.
- [x] Require a fresh same-work example independent of pair 14 that changes
  growth while the verdict stays unchanged, such as counting n² ordered
  positions by nested traversal of one slice against adding n per outer visit,
  over the same nonnegative size n with arithmetic that fits, where the trial
  must prove the quadratic form against the linear form with both proved over
  budget, before claiming more.
- [x] Keep the abstentions honest. Pair 27 changes the charged input, pair 29
  adds a dimension, pair 30 changes units and pair 37 swaps dimension roles, with
  opposite dominance at the empty boundaries. Require abstention on those
  unsupported matches. Pair 21 retention and pair 24 unknown on both sides are
  current observations. Pair 14 gains a new violation although its expectation
  is a reduction. Pair 15 states a reduction
  only over an explicit equal-length domain, under the built-in `len` and
  arithmetic premises, so the unrestricted claim abstains, and no direction
  comes from display text or a budget verdict.
- [x] Separate evidence loss and evidence gain, inconclusive results, budget
  events and operational failures from the direction result.
- [x] Add no per-function budget and change no public contract including
  `gobigo.check/v1`, the report schema, exit codes or `--protect-proven`, unless
  the owner explicitly approves.

The trial starts from 0 of 8 explicit increases and 0 of 8 explicit reductions on
these pairs. Stop and reassess, and defer the wider rollout, if the trial cannot
score a fresh same-work growth change with the verdict unchanged.

**Engineering record.** Run the internal trial with
`go test -v ./cmd/gobigo -run TestGrowthTrialScoresTheFrozenCorpus`.
[`checkreport.CompareGrowth`](../internal/checkreport/growth.go) reuses the
declaration index and recovers an `analysis.Bound` through `boundOf`.
The decoder checks expressions and verdicts for consistency. The comparator
orders typed growth over matched dimensions. Pair IDs, labels and rationales
stay outside scoring. A digest of the two source columns guards the reviewed
population. No proof rule was added or retired and no public contract changed.

Reviewers establish that the two sources perform the same task, complete under
one cost model, and correspond to the reports. They state a nonnegative domain
with unbounded sizes and fitting word arithmetic. This requires source review.
Both reports must use the same mode and each must cover one selected file with
no imports or type gaps. Other declarations may share that file. The trial
checks the unique free function on each side, unshadowed parameter types
(`int`, `[]int` or `[]byte`), formal positions and ordered size roles.
It ranks only established tight invocation times. Conditional bounds, signed
magnitude sizes and case-only results lead to abstention. Storage is outside
the trial. Invalid reports return a separate error.

**Frozen corpus scoring.** On 2027-01-01 the 40 pairs frozen at `7b30583` ran
against one fixed candidate for both sources, each side an isolated `case.go` in
package `sample` under the relative target `.` per the
[M32](#m32--analytical-effectiveness-baseline) procedure, and the M37 and M38
public CLI ran twice on every side and every pair with identical stdout, stderr
and exit status each time and no operational failure.

Eight pairs receive a relation. Four have a direction, the expected increases at
pairs 01 and 02 and the expected reductions at pairs 10 and 13, and four have
equivalent growth at pairs 32, 35, 39 and 40, covering a doubled sum, two
slice-sum spellings, a halving and a helper sum. An equivalence is never counted
as a direction. Each of the three categories carries six misses against its
denominator, 6 of 8 increases, 6 of 8 reductions and 6 of 10 equivalences, and
each carries no incorrect claim: 0 of 2 increases, 0 of 2 reductions and 0 of 4
equivalences. The other 32 pairs abstain: 22 refuse at an unknown single bound, 5
at a conditional one, pair 21 at a parameter type the narrow reading refuses, and
pairs 27, 29, 30 and 37 as incomparable, where 27 changes the charged input, 29
adds an input, 30 changes units and 37 exchanges the nested roles with opposite
empty-axis witnesses. Pair 04 asks about the worst case and pair 05 about the best
case. The trial cannot score the worst-case change in 04 or the best-case change
in 05. Both sides of 04 and the before side of 05 have only case evidence, and
nothing is extrapolated past the pairs scored.

The focal declaration's single time result stands 22 established, 3 conditional
and 15 unknown before and 21, 4 and 15 after. Nine established proofs are lost,
at pairs 03, 07, 08, 15, 17 through 20 and 36, and pairs 15 and 36 become
conditional. For 15 the frozen reduction is an expectation only on equal lengths
under built-in `len` and fitting arithmetic. The trial abstains. With `r` rounds
and `x` elements, the earlier Θ(1 + r·(1 + x)) skips the scan at `r` = 0 while the
later conditional Θ(1 + x) grows with `x`. At `x` = 0 and growing `r` the earlier
time grows and the later stays constant. Pair 36 retains `xs` then `ys` but the
residual built-in `len` assumption prevents an established comparison. Eight
established gains arrive at pairs 05, 11, 14, 16, 22, 23, 25 and 26.
Pairs 12 and 34 move conditional to unknown and pair 09 moves unknown to
conditional. Of the five predicted losses four land at pairs 17 through 20 and
pair 21 stays retained, and of the five predicted gains four land at pairs 22,
23, 25 and 26 with pair 24 unknown on both sides.

The public `compare` still reports no explicit direction, 0 of 8 in each
direction, so its precision stays undefined. Its four conclusive budget crossings
are the same four pairs the internal hits name, 01 and 02 within to over and 10
and 13 in reverse, and pairs 05, 14, 22 and 26 move inconclusive to over
separately, with pair 14 an expected reduction. Both the plain and the protected
comparison exit 0, 2 and 3 on 10, 6 and 24 pairs, and the protected run names
nine of the lost focal proofs plus the removed helper at pair 40. No operational
failure occurred in either mode.

**Fresh same-work example.** Independent of pair 14, the trial scores summing
every `x*y` over `xs` and `ys` against the product of two separately computed
sums, one piece of work under distributivity with every intermediate `int`
fitting, and with both loops complete. Both sides are established over the
constant budget, so the verdict stays unchanged while the growth does not: over
lengths `n` and `m` the nested form states Θ(1 + n·(m + 1)) and the distributed
form Θ(1 + n + m). On the reviewed domain `n = m`, including zero, the trial
detects the quadratic to linear reduction and the reverse increase. Independent
lengths admit no such ordering because `n` can stay zero
while `m` grows or both can grow together. No case or special recognition produces
it. The tests exercise the cost model and the stated task, declaration identity, aliases and
shadowing, the position and quantity roles, a reversed and a self comparison,
invalid reports and a healthy neighbour that keeps its own result.

**Pinned comparison.** The same driver and protocol as
[M37](#m37--callable-costs-normal-completion-and-effects): M37 at `6c4aa3a` and
the audited M10 at `e004d9b` against `3ec6927`, on pin `28de361`, Go 1.27.4,
Darwin arm64, with each stream repeated identically. The G1 to G3 fingerprints
match M32, and no historical M10 digest confirms the external G2 and G3 inputs, so
their equality with the recorded inputs stays the assumption the driver states, as
in [M37](#m37--callable-costs-normal-completion-and-effects). Nothing moves
between M37 and M38 on any group, `check` exits 2, 3 and 3 with `explain` at 0 on
all three and no gain or withdrawal by identity, and M10 `check` stays 3, 3 and 3. Established,
conditional and unknown stay G1 67/92/1535, G2 69/4/403 and G3 118/38/1189, 254
established and 134 conditional of 3,515 with 3,127 unknown, and the M10
differences stay +7 and +1, +16 and 0, and +4 and +20, every gain from unknown.
Of the 254 established, 252 are constant and the two growers `hashLine` and
`foldHash` sit in group 1, with no established growing bound in either external
group, while of the conditional bounds 61 grow in group 1 and the TOML `Key.add`
method is the only grower outside it. The growth and case stock, the 4,885 of
25,734 statements, the 5,530 of 26,627 expressions and the 49 storage rows on 23
declarations all match [M37](#m37--callable-costs-normal-completion-and-effects), as do the four
case-only declarations inside the unknown singles, and against M10 the gains stay
1,286 statements, 67 expressions and 19 storage rows with three case-only
declarations and no withdrawal.

**Tool cost and burden.** On G3 under the same one-warmup-plus-three-timed
protocol the M37 to M38 medians hold at 60 ms for `check` and 90 ms for
`explain`, with maximum RSS 38.88 to 39.67 and 34.28 to 34.91 MiB and stdout
identical at 732,563 and 3,693,405 bytes. No trend is claimed. The trial adds 590
production Go lines and 1,738 Go test lines, a heavy test burden for a comparison
that reads one bound per side. `make build` and `make test-cover` pass at 94.2%
overall and 94.6% for `checkreport`. Developer `make qa` passed on the code.
Independent CLI checks verified deterministic JSON, verdict precedence, idempotent
LF and CRLF refresh and byte-exact removal.

**Three jobs and the next limits.** For Understand, the comparator names which of
two bounds over one reviewed input grows faster, which a constant verdict cannot
show. For Improve, it shows a distributive rewrite the verdict cannot see without
offering that rewrite as an alternative. For Protect, it separates a real growth
move from a lost proof, a changed input and a changed unit, and it refuses rather
than guesses on the four incomparable pairs. The limits are the ones this narrow
reading carries: one free function per side over `int`, `[]int` and `[]byte`, an
established tight invocation bound, a reviewer attestation no report can supply,
and no order over independent inputs without an explicitly reviewed domain. The
M38.1 paths, the M38.2 values and the M38.3 settlement are unstarted and await
owner review, the wider public rollout stays deferred, and no owner acceptance,
integration or release claim attaches.

#### M38.1 — Composable paths and cases

After the M38 trial. This extends the M36 traversal work to the two pinned
`jsonparser` paths that stay unknown, composing the existing foundations instead
of special-casing either function.

- [x] State attainable front-hit and exhaustion families for `tokenEnd`, which
  hits a space from the front, skips repeated letters and returns the built-in
  `len` on exhaustion, and for `nextTokenConfig`, which ignores its `Config`,
  hits a letter and exhausts over spaces to `-1`, giving a tight Θ(1) best and
  Θ(1 + n) worst in bytes over n for each named scan on reachable return or
  continue paths with witnesses at growing lengths, and leaving the single
  unknown even when both cases are proved.
- [x] Cover an empty input, a first element, a last element and no hit, plus
  contradictory guards, which state no cases, and mutation, panic and callbacks
  as near misses.
- [x] Keep every M36 control, including the sequential, nested and mixed
  traversals, the empty, overflow and progress cases and the frozen corpus
  controls, and retire only through the equivalence-gated candidates the
  [architecture](architecture.md#callable-costs-completion-and-effects) names.

Stop and reassess if a family needs a bespoke recognition of one delimiter set or
one result value to hold.

**Engineering record.** On 2027-01-01 the [byte range
proof](../internal/analysis/byte_set_range.go) composed pure literal comparisons
over all 256 byte values. Both the skip and hit sets must be nonempty. No
delimiter or sentinel is special. The shared `guardBody` checks the plain guard,
return and optional bare continue for indexed revalidation, first-match searches
and this proof. It replaces duplicate checks and `isUnlabeledContinue`. The
operator, operand and identity checks remain. No mathematical proof was removed.

In `jsonparser` the scan in `tokenEnd` at parser.go:55 hits a front space and
exhausts on repeated letters. Its closing `len(data)` leaves both cases
conditional on the built-in `len` even in package mode. In `nextTokenConfig` at
parser.go:241 the unused `Config` leaves both cases established. A front letter
hits and repeated spaces exhaust to `-1`. For either scan a hit can come first or
last at every positive length. Each step visits one byte and costs constant work.
The range terminates on return or exhaustion. Empty input pays setup and the
closing return. Thus the [cases](analysis/search.md#skipping-a-set-of-bytes) are
tight Θ(1) best and Θ(1 + n) worst for n input bytes. Neither scan earns a single
bound, a storage claim or an exact comparison count. A mixed guard over 0, 255
and tab with fallback 7 exercises reuse. Contradictory and universal guards,
unsupported short-circuit terms, mutation, traps and callbacks stay refused. The
M36 and keyed controls stand. The proof explains the cost. It gives no reason to
recommend a rewrite or change the budget verdict.

**Pinned comparison.** The [M38](#m38--complexity-change-detection) method,
driver and protocol, with M38 at `8a5d3d9` and the audited M10 at `e004d9b`
against `f096cb2` on pin `28de361`, Go 1.27.4, Darwin arm64, matching the M32
group 1 to 3 fingerprints; no historical M10 digest exists for the external
inputs, so their correspondence stays the assumption the driver states. Repeated
streams and statuses are deterministic. Only two group 3 case gains arrive by
identity against M38, and groups 1 and 2 are unchanged. Case-only totals move to
0, 4 and 2 from 0, 4 and 0 within the 3,127 unknown singles, with no withdrawal.
Every other stock the M38 record names, growth by project included, is unchanged,
with no single, statement or call gain. Gains outside cases match M38.
Case-only gains against M10 total five, three in group 2 and two in group 3.
There were no withdrawals. On group 3 under the one-warmup-plus-three-timed
protocol the `check` and `explain` medians hold at 60 and 90 ms, median maximum
RSS moves 39.28 to 38.34 and 35.09 to 35.09 MiB, and stdout moves 732,563 to
732,512 and 3,693,405 to 3,696,745 bytes. No trend is claimed.

**Frozen pairs and verification.** All 40 frozen pairs repeated with CLI streams
and statuses identical to M38: 2 of 8 increases and 2 of 8 reductions internal,
4 of 10 equivalent, 32 abstentions and no false claim. Pair 04 has conditional
worst cases, logarithmic then linear. Pair 05 has an established constant best
case before and an established linear single after. The internal trial scores
neither direction and public `compare` reports no direction. The summary and
educational refresh repeated twice and stripped byte exactly for LF and CRLF, and
a cross-version JSON compare passed in both modes. The increment adds 384
production Go lines, 429 added and 45 removed, and 427 Go test lines, weighed as
that maintenance cost against the benefit above. Developer `make qa` passed.
M38.2 and M38.3 remain unstarted.

#### M38.2 — Value identity and multidimensional costs

After M38.1. This composes value identity with the multidimensional costs the
M36 traversals already state.

- [x] State the same Θ(1 + n + m) with n the length of `a` and m the length of
  `b` for all four forms, a direct `Scan(a) + Scan(b)`, the same scans saved to
  locals and then added, that sum plus one, and a nested scalar
  `Leaf(Scan(a)) + Scan(b)` over a fixed completed `Leaf` that performs no
  second scan, charging each completed scan once and no more.
- [x] Keep the two input sizes independent unless a stated relationship links
  them.
- [x] Invalidate the facts that rested on an old value when a write or an alias
  reaches it, so a competing write through a pointer method withdraws the
  dependent chain while the healthy neighbour keeps its proof.
- [x] Retain the M36 sequential, nested and mixed, empty, overflow and progress
  controls and the frozen controls, and retire only through the
  equivalence-gated candidates the [architecture](architecture.md#callable-costs-completion-and-effects)
  names.

Stop and reassess if two sizes cannot stay independent or a write cannot
invalidate the facts that depend on it, and report the limit as unknown.

**Engineering record.** On 2027-01-01 the shared
[straight-line combination](../internal/analysis/composition.go) began carrying the
identity of each input size it adds up. A `scanSize` holds the `*types.Var` whose
length the size counts beside the `Dimension` that size renders in, and two parts state
one size only when they name the same parameter object. No printed symbol decides
it, so two parameters that would each render as n in isolation stay two sizes and
one object read by two parts stays one. A completed scan reaches that identity
over an unchanged plain `[]int` parameter, and repeated evaluations each still cost
work while one asymptotic term is stated per distinct length.

Four forms state Θ(1 + n + m) with `n = len(a)` and `m = len(b)` independent: a direct
`Scan(a) + Scan(b)`, the same scans saved to locals and then added, that sum plus one,
and `Leaf(Scan(a)) + Scan(b)` over a fixed completed scalar leaf that performs no
second scan. The direct form was already proved at `ddbd266`; the other three are new
in focused examples. A saved read is constant, either empty input leaves the other's
length, both empty pay setup, and backing overlap is allowed since nothing claims the
elements are unchanged. A constant sum states no size, two distinct lengths are the
most a rendered bound carries, and a third refuses the whole. The two sizes share the
`GrowthSequentialRanges` representation, the pair naming and the bound construction
the sequential rule already uses. The `composeScanSum` special handling stays: its
coordinated per-call symbols and helper and pass evidence are not shown replaceable.
No new public policy and no general alias engine follow from this. A wrapper may charge
a second length in its actuals while still mapping one growing formal of its own, and
no general two-size wrapper substitution is claimed.

Withdrawal reuses the existing whole-body rewrite and address gates, so a scan loses
its proof when a store, a swap or an address of its parameter reaches it, even where
the escape sits after the scan, while a healthy neighbour keeps its own. The contested
slot controls, the completion gates and the residual assumptions, including a
conditional `len`, are unchanged, and the M36 controls stand.

The increment adds 260 net production Go lines, 387 added and 127 removed, and 768 net
Go test lines. The cost is carrying object identity through the participating scan
calls and combining sizes in one place. Repeated scans are charged each time they
run, with one asymptotic term per distinct length.

**Pinned comparison.** The [M38.1](#m381--composable-paths-and-cases) protocol,
environment and M32 fingerprints, with `ddbd266` and the audited M10 at `e004d9b`
against `5c2b5cb` on pin `28de361`. The group 1 to 3 repeated streams and statuses are
byte identical to the M38.1 record, with no identity gain or withdrawal, and the
historical gains over M10 are the same ones M38.1 records, still without a historical
group 2 or 3 hash. Under the one-warmup-plus-three-timed protocol on group 3 the
`check` and `explain` medians hold at 60 and 90 ms, median maximum RSS moves 39.39 to
38.94 and 37.23 to 37.23 MiB, and stdout holds at 732,512 and 3,696,745 bytes. No
trend is claimed.

**Frozen pairs and verification.** All 40 frozen pairs were repeated twice with
statuses and classifications unchanged from M38.1. Only pair 15 differs, and only
on its after side, where the evidence prose the JSON and `explain` reports now
carry changed wording; its before side is unchanged, and the pair stays conditional
on `len` and scores no ordering. The internal trial holds at 2 of 8 increases, 2 of 8
reductions, 4 of 10 equivalent and 32 abstentions with no false claim, pairs 04 and 05
stay unchanged and unscored as directions, and public `compare` reports no growth
direction.
A cross-version saved JSON compare passed in both modes, the summary and educational
annotation refresh repeated twice and stripped byte exactly for LF and CRLF, `make build`
passed, coverage measured 94.2% overall and developer `make qa` passed. M38.3 stays
unstarted and conditional on a demonstrated need, which none of these proofs required.

#### M38.3 — Narrow package evidence and `len` settlement

Follows the M38.2 values by default, but is taken only where a proof needs it,
and may be pulled forward so a dependent proof is never blocked by the order.
This is the former M37 scope, demoted because the reassessment above attaches
no forecast of gain to it.
The owner approved M38.1 and M38.2 with this scope deferred, and every task
below stays unchecked. Neither of those proofs, nor the M39 guidance obligation,
needs a broader package set or a settled `len`: the analyzer's `composeTriangular`
and `OptimizationAdvice` already require `ValidTriangularTime`, the one conditional
form that rests on exactly the built-in `len` premise and on a proved dimension
matching the guidance dimension, so advice preserves that premise rather than
needing settlement. Reopen this scope only where a later proof depends on it
demonstrably. A disposable narrow trial strengthened only the after
sides of pairs 15 and 36 from conditional to established, and it demonstrated no
direction. It requires both sides to be checked. A broader disposable variant
must stay out of production. Its reports failed round trips on the after side of
pair 09, the before side of pair 12, both sides of pair 33 and the before side
of pair 34. Both comparison modes exited `1` for those four pairs, not on one
side alone. The before side of pair 34 also lost its derivation and advice.
These were experimental failures only, and no production failure occurred.
Recheck pairs 15 and 36 together with pairs 09, 12, 33 and 34 across the
consumers listed below before widening this scope.

- [ ] Extend only what package mode settles today, and only where a dependent
  increment needs it. Only the intact active non-test set for the build context,
  under the existing safeguards, can settle supported shadowing premises, and it
  claims nothing about files outside that set.
- [ ] Preserve the existing safeguards and residual assumptions. Settlement
  replaces every supported shadow assumption it resolves and every other
  assumption stays. A supported conditional Θ(1) becomes established only when no
  assumption of any kind remains. A result stays conditional or unknown
  wherever shadowing remains, the checked set is incomplete or is not the ordered
  set the loader returned, a type gap refuses settlement, or a runtime premise
  such as allocation success stands.
- [ ] Keep an independent proof valid even when settlement is refused elsewhere,
  and keep the tool's deterministic local offline default and its health.
- [ ] Require every named consumer to agree and to round trip before widening,
  including interval search and triangular counts, guidance, evidence, budgets,
  JSON decoding, both comparison modes and annotations where they apply.
- [ ] Build no broad import machinery and claim no baseline failure from these
  results.

A resolvable `len` in the triangular equal-pair scan stays a historical
candidate priority within this scope's remaining deferred work, since its time
rule is conditional today, while ordinary nested slice ranges need no `len`.
The mixed traversal guard dependency demonstrated at `c52033b` is tracked in
[M39.12](#m3912--mixed-traversal-guard-evidence) as a specific consumer
dependency without widening this scope, which stays deferred.

#### M39 — Explanations and optimization guidance

Delivered with each increment rather than saved for the end, and its obligations
are unchanged.

- [x] Explain the dominant cost or the unresolved dependency, then offer one
  defensible alternative only when a concrete case justifies it. In the
  [equal-pair example](analysis.md#equal-pair-scan) the nested scan makes
  exactly n·(n - 1)/2 pair comparisons for n elements, zero when n is 0 or 1,
  assuming the built-in `len`, and Θ(1 + n²) total time including setup. A
  frequency map over the same input gives expected O(1 + n) time under uniform
  hashing and expected amortized constant-time map operations, stated as an
  expectation and not a guarantee. It needs Θ(1 + d) additional space for d
  distinct values, assuming the built-in `make` and successful allocation. State
  the conditions, limitations and behavioral trade-offs with the suggestion.
- [x] Preserve order, mutation, ownership, aliases, effects, input
  characteristics and Go semantics, reuse that example, withhold unsupported
  advice and rewrite no source automatically.
- [x] Before M40, run the reassessment checkpoint. Review the architecture and
  reuse, the duplication retired and remaining, the real-world reach by project,
  the practical relevance, the code, test and maintenance burden, and the
  analyzer's own runtime, peak memory and output. Stop and refer to the owner if
  the benefit is narrow or the cost disproportionate.

**Engineering completion.** The review closed at `5984938`. The reassessment
below covers the implementation at `5984938`. The owner review is pending, and
the milestone carries no owner acceptance, integration, readiness or release
claim.

At `82523c0` the `explain` and educational renders of the equal-pair example state
a fresh frequency map's logical Θ(1 + d) auxiliary space for `d` distinct values,
chosen to avoid size and name collisions, over a stable input count only, with
the final `int` the same even on overflow and no timing guarantee. The original
exact comparisons, expected cost and conditions stay in the checklist above. At
`5984938` a checker-bound unsupported built-in is explained as missing time
evidence rather than implying an unread callee body. Neither revision adds a new
proof or policy.

The independent sensitivity checks failed correctly at `99135d5`. The shadow,
inequality and name-collision controls, repeated refresh and strip over both LF
and CRLF, and cross-version JSON in both public modes passed, and the developer
`make qa` passed.

**Pinned comparison.** The [M38.2](#m382--value-identity-and-multidimensional-costs)
protocol at `5984938` against the approved `99135d5` and the audited M10 at
`e004d9b`, on the same Go 1.27.4 Darwin arm64 pin with the corpus pinned at
`28de361`, the M32 fingerprints and the external M10 equivalence assumed, and
repeats were deterministic. Against `99135d5` no bound, verdict, case, storage
row or statement classification moved. Only the reason field moved, in 84, 30 and
139 declaration findings by group, 253 in total, and the `explain` wording
changed with it, while diagnostics and exit statuses stayed stable. The stock is
254 established, 134 conditional and 3,127 unknown of 3,515, including six
case-only results inside unknown at 0, 4 and 2 by group; 4,885 of 25,734
statements are bounded; and 49 storage rows sit on 23 declarations. The gains
over the audited M10 are larger: 27 established, 21 conditional and 5 case-only
results, 661 established and 625 conditional statements and 19 storage rows,
with no withdrawals. Group 3 compared `99135d5` with `5984938`, taking one
warmup and then the median of three timed fresh processes: 60 ms for `check` and
90 ms for `explain` at both tips, median maximum RSS from 40.47 and 34.86 to
38.61 and 35.44 MiB, and stdout from 732,512 and 3,696,745 to 728,394 and
3,668,679 bytes. No trend is claimed.

Over the 40 pairs frozen at `7b30583`, with the scoring unchanged from M38.2, the
repeat CLI streams changed only explain stdout, on pair 20 after and 34 before,
across versions. Internally there were 2 of 8 increases, 2 of 8 reductions, 4 of
10 equivalent and
32 abstentions, including all four incomparable pairs, with no false direction.
Predicted losses and gains were each 4 of 5 realized. Both public modes exit 0, 2
and 3 on 10, 6 and 24 pairs and state no explicit direction.

**Reassessment.** Established, conditional and unknown counts by project are:
GoBigO 67/92/1535, bytes 11/2/104, encoding/json 3/1/52, math/bits 39/0/10,
slices 0/0/47, sort 8/0/29, strconv 1/0/51, strings 7/1/110, TOML 21/7/184,
jsonparser 8/0/129, uuid 5/2/64, cobra 15/3/220 and pflag 69/26/592. Only two
established growing single bounds exist in total, and both are internal to
GoBigO, `foldHash` and `hashLine`. None of the 1,821 external declarations has
an established growing single bound. The only external conditional growing
declaration is TOML's `Key.add`. Net Go lines for production and tests grew by 29
and 99 in M39, and by 5,542 and 11,773 since M32 at `531d666`. That growth is
what produced the eight established and two conditional single bounds net since
M32, and not eight growing bounds. 46 ordered lifts remain, with the M38.1 shared
guard checks and the M38.2 shared dimension identity, and no path was retired in
M39. A screen of unknown single reasons containing the substring "call to " or
"call through " returns 475, 180 and 751, and no projection of recoverable calls
is made. Reuse is preferred over new whole-declaration recognizers because the
46 ordered rules already carry most of the reach, whole gains cost many lines,
and one shared admission path avoids parallel ones. Further work stops before
disproportionate expansion. M40 is held.

Against the three jobs, Understand carries limited transfer through narrow shape
gates. Improve offers useful but tightly gated advice. Protect finds pair 38 with
two established case pairs that the single-time comparator cannot reach, while
pair 08 lacks indexed string count evidence and comparator string support; the
two must not be conflated.

**Rolling opportunities, in order.** First reuse the verified guarded copy, which
[M39.1](#m391--reusing-the-verified-guarded-copy) plans. Then compose fixed-cost
exits with existing traversals, as `bytes.trimLeftByte` would. Then reuse
fixed-string equality in range cases, as `jsonparser.wildcardIndex` would. Then
take full string counters, followed by an independently reviewed byte-domain
comparison. Case consumers follow a typed correspondence, and broader callable
reuse is conditional on safe dispatch and demonstrated reach. None changes the
public contract. These are candidates, not commitments.

#### M39.1 — Reusing the verified guarded copy

This plan is generic for the verified guarded byte-copy shape, with `bytes.Clone`
the pinned target. It follows the M39 reassessment, and closed as an engineering
increment at `bc3d816`. It carries no owner acceptance, integration, readiness or
release claim.

- [x] Reuse the verified guarded copy shape, `appendCloneAssumptions` and the
  existing time and space consumers for `bytes.Clone`, with no new recognizer.
- [x] Positive controls: both destination spellings and the reversed comparison,
  the unchanged direct and `string` neighbors, and the old unknown hazard kept as
  a near miss.
- [x] Negative controls that must refuse: `!=`, shadowing, extra effects and a
  non-fresh destination.
- [x] Require every consumer to agree, take the measurements, run `make qa` and
  obtain independent review. Stop on leakage, unexplained withdrawals, a contract
  change or disproportionate complexity.

`appendCloneFamily` already verified the nil guard and copy for storage, while
`composeAppendClone` excluded the guarded form. The increment extends that one
existing path instead of adding a lift or retiring any: the family reports the
guard in the shape it already reads, the time rule composes the verified constant
nil exit with the verified copy, and the storage record and its consumers state
the same shape unchanged. The checks stay together and no interface changes.

The prediction held as written. One new conditional whole bound appears in
Groups 1 to 3, `bytes.Clone`, with conditional time also on the closing return
and on the append call per execution, the latter outside the statement tally. For
n input bytes the invocation costs Θ(1 + n). A nil input skips the copy at n = 0.
A non-nil empty input reaches it and still pays setup. The bound requires the
predeclared `append`, `byte` and `nil` and the existing byte-copy model with
successful, representable append when reached. No storage row, verdict, frozen
classification or other declaration bound changed, and nothing was withdrawn.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`a69322a` before and `bc3d816` after, on the same Go 1.27.4 Darwin arm64 pin,
with the corpus pinned at `28de361` and the M32 fingerprints and the external M10
equivalence assumed, and the repeats are deterministic. The only movement is `bytes.Clone` in Group 2: the single
bound from unknown to conditional linear, the closing return from unknown to
conditional per execution, and the append expression classified per execution
outside the statement tally. Storage, verdicts and the six case-only results are
unchanged. The stock is 254 established, 135 conditional and 3,126 unknown of
3,515, including those six case-only results inside unknown at 0, 4 and 2 by
group; 4,886 of 25,734 statements are bounded; and 49 storage rows sit on 23
declarations. Against the audited M10 at `e004d9b` the gains are 27 established,
22 conditional and 5 case-only results, 661 established and 626 conditional
statements and 19 storage rows, with no withdrawals. The 40 frozen internal pairs
and both public modes are unchanged from M39 and the repeated streams are stable.

Group 3 measured `5984938` before and `bc3d816` after under the M39 timing
protocol, one warmup and then the median of three timed fresh processes: 60 ms for
`check` and 90 ms for `explain` and stdout of 728,394 and 3,668,679 bytes, both
unchanged, with median maximum RSS from 38.61 and 35.44 to 39.97 and 36.17 MiB.
No trend is claimed. Net Go lines grew by 45 for production and 100 for tests,
extending the existing append clone path, with no new lift and no retired path.

The independent controls passed, covering the shadow, both destination spellings
and orders, repeated refresh and byte-exact strip, and the developer `make qa`
passed.

#### M39.2 — Extending the shared trim proof to the guarded byte slice

The problem was concrete: Group 2's `bytes.trimLeftByte`
(`bytes/bytes.go:1023`, `(s []byte, c byte) []byte`) reported `unknown` although
`trimSearchFacts` already proved the same shrinking traversal and refused only
the extra `if len(s) == 0 { return nil }` check that follows the loop. At
`bytes/bytes.go:1023-1032` the loop runs first, then
`if len(s) == 0 { return nil }`, then `return s`: that nil return catches both
the initially empty input and the input fully consumed by the traversal, and a
positive remaining length reaches `return s`. A leading guard would change
behavior on exhaustion. This plan closed as an engineering increment at
`9c3a39e`. It carries no owner acceptance, integration, readiness or release
claim.

- [x] Extend the shared trim proof to admit the trailing guard of exactly that
  form between the unchanged loop and the final return, at both ends of a plain
  `[]byte` only. Reuse the typed checks, the `SearchTrim` case validation, the
  package restatement, `trimUpdate` and its consumers. Add no parallel
  recognizer.
- [x] Require the built-in `len` and the predeclared `nil` in the guard, validate
  the assumptions that adds, and state accurate exits for the guard, both cases
  and the final return.
- [x] For n input bytes, n = 0 is safe, an immediate mismatch at positive n is
  best Θ(1) and all matching is worst Θ(1 + n), with the n updates and the n + 1
  loop tests counted mathematically and the separate constant exit check counted
  apart. The guarded one-byte shrink still terminates.
- [x] Controls in both directions: the old plain string and slice forms unchanged,
  the formerly excluded input as a positive, and near misses that must refuse for
  a wrong object, shadowing, extra effects and invalid evidence.
- [x] Expect one new conditional case pair, not a single bound, at
  `bytes.trimLeftByte`, plus one established per-execution reslice statement, and
  no frozen classification, storage, verdict or single shift. Require
  documentation, `make qa`, independent controls and measurements before
  acceptance.
- [x] Stop on unsoundness, unexplained losses, a public contract change or
  disproportionate complexity.

The prediction held. `bytes.trimLeftByte` gained conditional best and worst
cases. On n matches the loop tests its guard n + 1 times. A separate `len`
check after the loop returns `nil` on empty input or exhaustion. A mismatch
leaves a positive length and returns the residual slice. The leading reslice
at `bytes/bytes.go:1025:3` is established Θ(1) per execution. No single bound,
storage row, verdict or frozen classification moved.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`0645172` before and `9c3a39e` after, on the same Go 1.27.4 Darwin arm64 pin,
with the corpus pinned at `28de361` and the M32 fingerprints and the external M10
equivalence assumed, and the repeats are deterministic. The stock is 254
established, 135 conditional and 3,126 unknown of 3,515, including seven
case-only results inside unknown at 0, 5 and 2 by group; 4,887 of 25,734
statements are bounded; and 49 storage rows sit on 23 declarations. Against the
audited M10 at `e004d9b` the gains are 27 established, 22 conditional and 6
case-only results, 662 established and 626 conditional statements and 19 storage
rows, with no withdrawals. The 40 frozen internal classifications, both public
modes and the repeated streams are unchanged since M39.1.

Group 3 measured `bc3d816` before and `9c3a39e` after under the M39 timing
protocol, one warmup and then the median of three timed fresh processes: 60 ms
for `check` and 90 ms for `explain`, both unchanged, as were the stdout byte
counts, with median maximum RSS from 39.97 and 36.17 to 40.45 and 35.06 MiB. No
trend is claimed. Net Go lines grew by 83 for production and 147 for tests,
extending the shared trim path, with no path retired.

The independent controls passed, covering both ends, sibling shadowing, the old
trim overlay, the CLI, annotation refresh and byte-exact strip, and the
developer `make qa` passed.

#### M39.3 — Reusing typed fixed-string comparison in a range search returning the index

This was a predeclared focused milestone. It closed as an engineering increment
at `2f3573c`. It carries no owner acceptance, integration, readiness or release
claim.

At `e3132d5`, Group 3's `jsonparser.wildcardIndex` (`wildcard.go:151`) lacked
cases despite its established fixed-string comparison. The selection returned
an element and the ordinary range index search expected a key parameter.

- [x] Extend the shared single string-slice traversal and reuse the existing
  typed fixed comparison evidence, the first-match result, the validated
  `SearchRange` and fixed local storage. Add no parallel recognizer.
- [x] Admit one plain `[]string` with a fresh index and element compared against
  a string literal or a sound named string constant in either order, where
  equality returns the index, or the inverse for a skip, and a miss returns -1.
- [x] For n elements, state best Θ(1) for nil or empty input and for a first
  match and worst Θ(1 + n) for a last or absent match, with all positive sizes
  attainable, the finite range, the string descriptor and fixed text bound, and
  constant additional and output space.
- [x] Controls: typed constants, the literal form, shadowing, dynamic or broken
  constant dependencies, extra effects, a wrong object, and the unchanged
  selection and neighboring search as positives.
- [x] Expect one new established case pair with the single staying unknown, two
  established storage rows and no other pinned shift, with frozen
  classifications unchanged.
- [x] Require the guide, independent verification, `make qa` and measurements.
  Reuse the existing paths, change no policy, and stop on unsoundness,
  unexplained withdrawals, a contract change or disproportionate expansion.

The prediction held exactly. The only pinned movement is `jsonparser.wildcardIndex`
in Group 3: one new established case pair and two established storage rows for
constant additional and output space, with the single bound staying unknown. No
time count, statement classification, verdict or other declaration moved, and
nothing was withdrawn.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`e3132d5` before and `2f3573c` after, on the same Go 1.27.4 Darwin arm64 pin,
with the corpus pinned at `28de361` and the M32 fingerprints and the external M10
equivalence assumed, and the repeats are deterministic. The stock is 254
established, 135 conditional and 3,126 unknown of 3,515, including eight
case-only results inside unknown at 0, 5 and 3 by group; 4,887 of 25,734
statements are bounded; and 51 storage rows sit on 24 declarations. Against the
audited M10 at `e004d9b` the gains are 27 established, 22 conditional and 7
case-only results, 662 established and 626 conditional statements and 21 storage
rows, with no withdrawals. The 40 frozen internal classifications, both public
modes and the repeated streams are unchanged since M39.2.

Group 3 measured `9c3a39e` before and `2f3573c` after under the M39 timing
protocol, one warmup and then the median of three timed fresh processes: 60 ms
for `check` and 90 ms for `explain`, both unchanged, with median maximum RSS from
40.45 and 35.06 to 39.61 and 35.44 MiB and stdout of 728,394 and 3,668,679 to
728,367 and 3,670,315 bytes. No trend is claimed. Net Go lines grew by 149 for
production and 315 for tests, a significant cost for one pinned hit. The work
shared the existing selection traversal and its validation tests, with no new
lift and no retired baseline path.

The independent controls passed, covering the prior production overlay's
regression sensitivity, broken cross-file constants in both orders, and
annotation refresh and byte-exact strip, and the developer `make qa` passed.

#### M39.4 — Full string counters

This was a predeclared focused milestone. It closed as an engineering increment
at `76ee81b`. It carries no owner acceptance, integration, readiness or release
claim. It took the [rolling opportunity](#m39--explanations-and-optimization-guidance)
that full string counters follow the isolated searches, since broader reusable
counters are preferred over more narrow ones.

The unconditional rune counting at `21b53d8` missed both indexed byte counts
and guarded matches, which left that evidence absent separately from the
comparator's missing string support named above. The increment extends
`composeStringRange` and reuses the typed storage, returns, `strictLoopHeader`,
`indexedLengthGuard`, `conditionalBody`, `counterStep`, checked literal and byte
dimensions, adding no parallel recognizer.

- [x] Admit one unchanged plain string with a zero `int` counter that counts all
  indexed bytes, or guards a single increment by equality of the current byte or
  a ranged rune against a representable literal, in either operand order.
- [x] For n bytes, state Θ(1 + n) including setup and full traversal with n byte
  steps against the ceil(n/4) to n rune steps of a full string range, where
  invalid UTF-8 advances one byte, and zero to one increment per step with no
  wrap even at `MaxInt`.
- [x] Require the built-in `len` for indexed safety and completion. Reuse the
  existing active-set settlement on the constant guard alone as `rangeConstant`
  does, and otherwise carry the residual premise. No broader settlement.
- [x] Establish the indexed loop and declaration on clean complete package
  controls. Keep indexed time conditional in isolation and refuse an actual
  shadow. Ranging over a string needs no len assumption, even in isolation.
  Expect constant additional and output storage on established controls, and
  explain a direct built-in len alternative only for exact all-byte counting.
- [x] Preserve the plain rune counts and their validation. Controls: empty input,
  invalid UTF-8, a mismatched index, shadowing, effects, an inclusive limit and
  collisions.
- [x] Predict no pinned movements. In complete package mode, expect three frozen
  sides to move from unknown to established linear time, over the constant
  budget. These are the after side of pair 08 and both sides of pair 31. Expect
  the internal comparator to continue abstaining on both pairs pending a
  separate consumer review.
- [x] Change no frozen expectation, public policy or gate. Require independent
  verification, the guide, `make qa` and measurements, and stop on leakage,
  consumer disagreement, unaccounted losses or excessive complexity.

The prediction held. The rules and their evidence are recorded in the
[Values and containers](analysis/values.md) guide. In complete package mode the
three predicted frozen sides moved from unknown to established linear over the
constant budget, and the internal comparator still refuses both pairs on the
string parameter, with 4 of 16 correct directional, 4 of 10 equivalent and 32
reasoned abstentions across the 40 pairs and no incorrect claim. The public exit
0/2/3 counts per compare mode moved from 10/6/24 to 11/7/22 pairs, with pair 08
newly over exit 2 and pair 31 persistent over exit 0. No corpus, expectation,
pinned classification or gate changed.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`21b53d8` before and `76ee81b` after. There is no movement on the pinned
Groups 1 to 3: the stock and the historical M10 gains are the same as recorded
for M39.3, with no losses. Group 3 measured `2f3573c` before and `76ee81b` after
under the M39 timing protocol: the medians of 60 ms for `check` and 90 ms for
`explain` and the stdout of 728,367 and 3,670,315 bytes are unchanged from
M39.3, and the median maximum RSS moved from 39.61 and 35.44 to 39.80 and
38.86 MiB. The repeats are deterministic and no trend is claimed. Net Go lines
grew by 320 for production and 465 for tests, a substantial cost. The work
extends `composeStringRange`, with no new lift and no baseline path retired.

The independent controls passed, covering unsafe returns and effects, shadowing
in both physical file orders, the prior production overlay's regression
sensitivity, and annotation refresh and byte-exact removal, and the developer
`make qa` passed.

#### M39.5 — Internal comparator string support

This was a predeclared focused milestone. It closed as an engineering increment
at `bf4da35`. It carries no owner acceptance, integration, readiness or release
claim. It took the independently reviewed byte-domain comparison that follows
full string counters in the [rolling opportunity](#m39--explanations-and-optimization-guidance)
list, as an internal trial only, with no public contract change.

The gap this predeclared at `9609b3d` was that the comparator refused a
string-typed parameter, and that a name alone could not ensure a unit, while the
existing established time, single-file review, positional binding in
`internal/checkreport/growth.go`, shared `boundOf`/`FactOf` validation and growth
ranks already sufficed. The increment routes the trial's binding through the one
existing byte-length definition, `complexityqa.ByteLengthConsistent`, which the
growth binding now requires before it takes a bound from a string parameter's
length.

- [x] Narrowly support one plain predeclared string on both sides at position 0,
  with a constant or established linear bound in that parameter's validated byte
  length. Take no rank from prose.
- [x] Review the task and completion independently: 08 counts bytes both ways,
  and 31 counts ASCII spaces by byte and by rune even on malformed strings,
  where multibyte sequences never contain 0x20 and an invalid decoding advances
  one. n bytes, with counts fitting `MaxInt`.
- [x] Predict only that 08 increases and 31 additionally becomes equivalent,
  giving 5 of 16 directional, 5 of 10 equivalent and 30 abstentions, with no
  other classification and no pinned or public changes.
- [x] Require both directions, renamed and colliding symbols, unchanged slice
  neighbors, and refusal of aliases, shadows, wrong units, wrong positions,
  assumptions and unreviewed evidence. Preserve the old regression hazards and
  the immutable frozen predictions, and take no scoring input from labels.
- [x] Keep the change a small shared check, with no new framework. Require `make
  qa`, independent checks and a full replay, and stop on leakage, unsoundness,
  withdrawals, disproportionate expansion or a contract change.

The predeclared predictions held in full. The internal trial alone moved: pair 08
gained an increase and pair 31 became equivalent, leaving 3 of 8 increases and 2
of 8 reductions, 5 of 10 equivalences, no incorrect claim and 30 reasoned
abstentions, with the predicted evidence losses and gains each still standing at
4 of 5. The frozen check JSON and the package explanations repeated
deterministically, and both public comparisons are unchanged, each public mode
still exiting 0/2/3 on 11/7/22 pairs. No corpus, expectation, pinned
classification, gate or public contract changed, and no claim is made about CLI
timing.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`9609b3d` before and `bf4da35` after. There is no movement on the pinned
Groups 1 to 3: the stock and the historical M10 gains are the same as recorded
for M39.4, with no gains and no losses between `9609b3d` and `bf4da35`; the
historical M10 gains still stand. Net Go lines grew by 55 for production
and 198 for tests. The work shares one byte-length check, adds no new growth
rank, changes nothing public and retires no baseline path.

The trial reads the bound from the report. The controls verified that the trial
checks the declaration belongs to the supplied source before reading its
parameters. They covered both directions, renamed parameters and symbol
collisions on real sources and regression sensitivity against the previous
implementation. The developer `make qa` passed.

#### M39.6 — Reverse indexed scan over a plain byte slice

This was a predeclared focused milestone. It closed as an engineering increment
at `f3d6285`. It carries no owner acceptance, integration, readiness or release
claim.

The gap this predeclared at `20d98ed` was that `byteSetRangeFacts` accepted
only a range, so Group 3's `jsonparser.tokenStart` and `lastToken` still
reported unknown despite constant work per step. The increment extends that
same search path to one reverse indexed scan over a single plain `[]byte`
parameter, with no new whole lift and no public change.

- [x] Demonstrate the gap first: show `tokenStart` and `lastToken` lacking cases
  on the pinned sources, and confirm `byteSetRangeFacts` refuses a reverse scan.
- [x] Support `for i := len(data) - 1; i >= 0; i--` reading `c := data[i]`, where
  a literal membership guard continues on skipped bytes and otherwise returns
  `i`, with a literal fallback. Reuse `indexedInclusiveHeader`, `boundedBytesBody`
  and its fresh byte reads, `guardBody`, `guardByteSet`, `bothReachable`,
  `byteSetFallback`, the symbols and `SearchCases` validation.
- [x] Require the same objects, fresh locals, signed progress that safely reaches
  -1, and no step at all on nil or empty input. Keep indexed time conditional on
  the built-in `len` even in package mode, with no settlement.
- [x] For n bytes, state the best case Θ(1) at every positive n where the last
  byte is admitted, and the worst case Θ(1 + n) where only the first byte is
  admitted or none is, as constant work per step rather than an exact
  comparison count.
- [x] Refuse a shadow, an offset, wrong objects or steps, effects and an
  impossible partition, and preserve the range neighbors `tokenEnd` and
  `nextTokenConfig`.
- [x] Predict only two new conditional case pairs, with the singles still unknown
  and no other pinned or frozen classification shift.
- [x] Keep the shared checks and add no new framework. Require the guide, the
  measurements, regression sensitivity, `make qa` and independent verification,
  and stop on unsoundness, unexplained losses, a contract change or
  disproportionate growth.

The prediction held. `jsonparser.tokenStart` and `lastToken` each state the
predicted conditional best Θ(1) and worst Θ(1 + n) case pair, and both singles
remain unknown; no claim is made that a case-only declaration gets a
single-time summary. Ten case-only declarations remain within unknown, 0, 5 and
5 by group, nine more than the audited M10. The 40 frozen classifications and
the repeated CLI streams and exits are unchanged from M39.5.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`20d98ed` before and `f3d6285` after. There is no movement on the pinned
Groups 1 to 3 beyond the two predicted Group 3 case pairs: the stock and the
historical M10 gains are the same as recorded for M39.4, with no withdrawals.
Group 3 measured `76ee81b` before and `f3d6285` after under the M39 timing
protocol: the medians of 60 ms for `check` and 90 ms for `explain` are
unchanged, the median maximum RSS moved from 39.80 and 38.86 to 39.81 and
35.83 MiB, and stdout moved from 728,367 and 3,670,315 to 728,304 and
3,673,448 bytes. No trend is claimed. Net Go lines grew by 212 for production
and 309 for tests. The work shares `byteSetFacts` between the range and
descending scans and factors `freshIndexedByte` with its bounded validator,
and retires no baseline proof.

The controls verified the prior production overlay's regression sensitivity,
with the new enum retained to compile, sibling shadowing in both physical file
orders, and annotation refresh and byte-exact removal, and the developer
`make qa` passed.

#### M39.7 — Composing fixed-width scalar work over proved scans

This was a predeclared focused milestone. It closed as an engineering increment
at `575de0f`. The owner review is pending, and the milestone carries no owner
acceptance, integration, readiness or release claim.

A verified disposable clean example at `f3d6285` has `Sum` as the proved
ordinary `[]int` sum by range. A `Sum(xs)` call is established linear, but
returning `-Sum(xs)`, `^Sum(xs)` or `Sum(xs) == 0` each leaves the declaration
unknown, even though arithmetic already composes. The increment extends
`classifyUnary` and `classifyComparison` through `composeStraightLine` for
eager fixed-width scalar work only, preserving the guards, type validity,
completion, assumption and object identity checks, with no new lift, no general
promote change and no short-circuit expansion.

- [x] Extend `classifyUnary` and `classifyComparison` via `composeStraightLine`
  for eager fixed-width scalar work only, preserving guards, type validity,
  completion, assumption and object identity checks. No new lift, no general
  promote change and no short-circuit expansion.
- [x] Predict that returning `-Sum(xs)`, `^Sum(xs)` and `Sum(xs) == 0`, and
  `!(Sum(xs) == 0)`, each establish Θ(1 + n) with n = len(xs), and that
  `Sum(xs) == Sum(ys)` establishes Θ(1 + n + m) with the two lengths
  independent, two scans over the same object still charged twice.
- [x] Refuse a third size, mutation, traps, unknown calls, invalid types and
  skipped growth behind `&&` or `||`.
- [x] Preserve the constant neighbors and predict no pinned or frozen
  classification shifts.
- [x] Require focused sensitivity, the guide, `make qa`, independent review and
  measurements, and stop on leakage, unexplained withdrawals, disproportionate
  complexity or a contract change.

The predicted bounds held. A third size, mutation, a trap, an unknown call, an
invalid type and possible short-circuiting each kept the whole result unknown.
Independent boolean guards can skip the right scan at any size. Five regression
suites failed against the previous production implementation. Both physical file
orders, annotation refresh and byte-exact removal under LF and CRLF, and the
developer `make qa` passed on the accepted implementation.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`582b106` before and `575de0f` after. There is no movement on the pinned
Groups 1 to 3: the stock and the historical M10 gains are the same as recorded
for M39.6, with no withdrawals and no classification shifts. Group 3 measured
`f3d6285` before and `575de0f` after under the M39 timing protocol: the medians
of 60 ms for `check` and 90 ms for `explain` are unchanged, the median maximum
RSS moved from 39.81 and 35.83 to 40.02 and 35.61 MiB, and stdout is unchanged.
No trend is claimed. Net Go lines grew by 55 for production and 198 for tests.
The work shares one `composeStraightLine` composition and retires no baseline
proof. All 40 frozen classifications and the repeated CLI streams and exits are
unchanged from M39.6.

The backlog prefers reusable composition to more narrow scans. A proved scalar
conversion over a proved scan is the next candidate and is predeclared below.
No additional commitments.

#### M39.8 — Composing a fixed-width scalar conversion over proved scan work

This was a predeclared focused milestone. It closed as an engineering increment
at `c2c39e5`. The owner review is pending, and the milestone carries no owner
acceptance, integration, readiness or release claim.

At `575de0f` the same clean example establishes `Sum(xs)` as linear. The
conversion, its return and its declaration stay unknown for `int64(Sum(xs))`
even in a clean active package. After validating the conversion,
`classifyConversion` passes the growing operand to `promote`, which accepts only
constant costs. The increment composes that one conversion step through
`composeStraightLine`, reusing the existing `conversionOperands` validation, the
broken-name defenses, the predeclared type shadow assumption and the existing
evidence that can discharge that assumption in a complete active set, with no
broadened `len` settlement, no M38.3 dependency, no new whole lift and no new
wrapper eligibility.

- [x] Compose the conversion step through `composeStraightLine` alone, reusing
  `conversionOperands`, the broken-name defenses, the shadow assumption and the
  existing complete active-set evidence on that step only.
- [x] Predict Θ(1 + n) with n = len(xs) for a declared `Count int32` result
  reached through `Count(Sum(xs))`, and `int64(Sum(xs))` conditional in
  isolation and established once the clean complete active set holds.
- [x] Keep two independent lengths summed, charge repeated scans individually,
  state empty input and a narrowing conversion as cost only, and preserve the
  other premises.
- [x] Refuse a third size, traps before the scans, broken aliases, function
  shadows, invalid types and unknown operands.
- [x] Keep the constant neighbors and the storage behavior, and expect no pinned
  or frozen classification shift.
- [x] Require small reuse, the guide, regression sensitivity, `make qa` and
  independent measurements, and stop on an unsupported upgrade, an unexplained
  loss, excessive complexity or a contract change.

The predicted bounds held. The existing `composeStraightLine` carries the new
fixed-width conversion step with its own type-shadow key, and only that step can
discharge that key while composing growth under an intact set. A third size, a
trap before the scans, a broken alias, a function shadow, an invalid type and an
unknown operand each kept the whole result unknown. `int64(Sum(xs) + len(xs))`
stays conditional in the directory case, which rests on the built-in slice length
alone, so no broadened `len` settlement is claimed. The constant neighbors and
the storage behavior are unchanged.

Three regression suites failed against the previous production implementation and
pass now. Both physical shadow file orders, annotation refresh and byte-exact
removal under LF and CRLF, and the developer `make qa` passed.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`8291e0e` before and `c2c39e5` after. There is no movement on the pinned
Groups 1 to 3: the stock and the historical M10 gains are the same as recorded
for M39.7, with no withdrawals and no classification shifts. No fresh timings are
claimed. Net Go lines grew by 26 for production and 242 for tests. All 40 frozen
classifications and the repeated CLI streams and exits are unchanged from M39.7.

No new wrapper admission landed. Admitting a proved fixed-width scalar conversion
to the existing wrapper path is the next candidate and is predeclared below. No
additional commitments.

#### M39.9 — Checked scalar conversions in wrapper bodies

This was a predeclared focused milestone. It closed as an engineering increment
at `1b3d67e`. The owner review is pending, and the milestone carries no owner
acceptance, integration, readiness or release claim.

At `c2c39e5` a clean active directory establishes `Narrow(x int64) uint` returning
`uint(x)` as a constant, while `Via(x int64) uint` returning `Narrow(x)` stays
unknown. Likewise `Wrap(d int, x []int) int64` returning `int64(Sum(x) + d)` is
established linear, but `Wrap(Sum(xs), ys)` stays unknown.
`wrapperCalleeIsAdmitted` rejects conversion syntax, although that syntax names a
type and dispatches nothing. The increment admits checked fixed-width scalar
conversions, including conversion-only bodies, through the existing
`scalarConversion` validation and the wrapper summary, completion, actual and
formal mapping, with no broad settlement and no public change.

- [x] Admit checked fixed-width scalar conversions, conversion-only bodies
  included, through the existing `scalarConversion` validation and the wrapper
  summary, completion, actual and formal mapping.
- [x] Predict that `Via(x int64) uint` states a constant conditional on the
  `uint` conversion in isolation and an established constant in a clean complete
  directory, and that for a defined `Count int` with `F(v int) Count` returning
  `Count(v)`, `F(Sum(xs))` is established linear.
- [x] Expect `Wrap(Sum(xs), ys)` at Θ(1 + n + m) over the two independent
  lengths, established in a clean active set, a repeated object contributing one
  size, and each actual charged once.
- [x] Preserve the original `F(x)` regression source and the no-storage and
  no-scalar-leaf requirements by checking wrapper evidence, and add one nearby
  unsupported control.
- [x] Keep the trap refusals, including shifts, and the refusals for unsupported
  arguments, broken names, recursive shadows, mutation and multi-size callees,
  and preserve the leaf, word and table paths.
- [x] Predict no pinned or frozen classification shift, and verify any unexpected
  movement.
- [x] Require a small shared change, the guide, regression sensitivity, the
  developer `make qa` and independent review and measurements, and stop on
  leakage, unaccounted evidence loss, a contract change or disproportionate
  complexity.

The predicted bounds held. One shared `scalarConversion` check now admits the
conversion syntax inside a wrapper body, while the enclosing walk still inspects
every operand the body holds and the completion, broken-name and
whole-declaration checks still apply to the declaration. `Via(x int64) uint` is
conditional on the predeclared `uint` name in isolation and established in a
clean active directory, and `F(Sum(xs))` is established linear.
`Wrap(Sum(xs), ys)` states the two independent lengths, with a repeated object
contributing one size and each actual charged once. The nearby control keeps the
no-scalar-leaf obligation, since a division ahead of the conversion refuses the
body's completion, and the original conversion-only `F(x)` and `Len8(x)` sources
stay as wrapper proofs that read neither a scalar leaf nor a table. A recursion
that returns to the declaration being proved and a recursive shadow of a
predeclared type each leave the candidate without a summary. No baseline proof
was retired.

Six regression suites failed against the previous production implementation and
pass now. Both physical shadow file orders, annotation refresh and byte-exact
removal under LF and CRLF, and the developer `make qa` passed.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`baf6934` before and `1b3d67e` after. There is no movement on the pinned
Groups 1 to 3: the stock and the historical M10 gains are the same as recorded
for M39.8, with no withdrawals and no classification shifts. No fresh timings
are claimed. Net Go lines grew by 16 for production and 289 for tests. All 40
frozen classifications and the repeated CLI streams and exits are unchanged from
M39.8.

A constant string result reached through a function-valued receiver is the next
candidate and is predeclared below. No additional commitments.

#### M39.10 — Constant string results on function receivers

This was a predeclared focused milestone. It closed as an engineering increment
at `b248708`. The owner review is pending, and the milestone carries no owner
acceptance, integration, readiness or release claim.

At `1b3d67e` a method whose receiver's named type has a function as its
underlying type keeps an unknown declaration although its statement is proved.
With `type Handler func(string) error`, `func (h Handler) Kind() string`
returning `"abc"` states the literal return while the declaration stays unknown,
and the pointer neighbor `func (h *Handler) Kind() string` is established, since
`fixedCostReceiver` admits only a pointer, a fixed-width scalar or a fixed-cost
struct. The pinned `pflag` `funcValue.Type` and `boolfuncValue.Type` hold the
same value-receiver shape, and `composeStringConst` carries no premise for
copying a function-valued receiver.

The increment reuses the local named receiver identity and `callbackSignatureOf`
with its semantic validity, together with the existing `functionCopyAssumption`
for copying an already-created value independently of any capture. Only this
consumer admits this one new conditional receiver: `fixedCostReceiver` is not
broadened for the other rules and no new whole lift is added.

- [x] Admit a value receiver whose named type's underlying type is a function in
  `composeStringConst` alone, reusing the local named receiver identity,
  `callbackSignatureOf` with semantic validity and the existing
  `functionCopyAssumption`, and leave every other receiver rule unchanged.
- [x] Predict Θ(1) conditional on copying that receiver for a string-literal
  return, including a nil callback that is never invoked, and keep the statement,
  the storage and the call dispatch unchanged.
- [x] Preserve the established pointer neighbor, and refuse a recursive or dynamic
  call, a variadic, generic or broken signature and an invalid dependency.
- [ ] Predict exactly two new Group 3 conditional singles, the two pinned `pflag`
  `Type` methods, and no other pinned or frozen shift; verify any unexpected
  movement.
- [x] Require focused controls, the guide, regression sensitivity, the developer
  `make qa` and independent review and measurements, with a modest shared change.
- [x] Stop on leakage, an unexplained loss, excessive cost or a contract change.

The two predicted methods gained conditional Θ(1) at the declaration.
`composeStringConst` uses the factored `localNamedReceiver`,
`callbackSignatureOf` and `functionCopyAssumption`. The receiver can be nil
because the method never invokes it. The statement, storage and call dispatch
stay unchanged, and the pointer neighbor stays established. Recursive and
dynamic calls and variadic, generic or broken signatures remain outside this
proof. The shared outer `declarationValidity` rejects invalid dependencies,
including the duplicate alias in either physical file order. Repeating that
check locally obscured the dependency reason, so the duplicate check was
removed. No baseline proof was retired.

The forecast of exactly two new Group 3 conditional singles was missed: four
arrived. Alongside the two predicted `pflag` `Type` methods, `funcValue.String`
and `boolfuncValue.String`, both returning an empty string on a
`func(string) error` value receiver at line 10 of `func.go` and `bool_func.go`,
gained the same conditional Θ(1) under the function-copy premise. The initial
screen missed those two; the movement verification caught them. There was no
other pinned or frozen movement or withdrawal, so the exact count prediction
stays unchecked while the movement verification completed.

Three regression suites failed against the previous production implementation and
pass now. Both physical file orders of the duplicate alias, annotation refresh
and byte-exact removal under LF and CRLF, and the developer `make qa` passed.

**Pinned comparison.** The comparison follows the M39 protocol and pin, at
`6d39b21` before and `b248708` after, Groups 1 to 3. Of 3515 declarations, 254
are established, 139 conditional and 3122 unknown, ten case-only results within
the unknown; 4887 of 25734 statements are bounded and 51 storage rows stand on 24
declarations. Against the audited M10 baseline the gains are +27 established,
+26 conditional and +9 case-only, +662 and +626 established and conditional
statements and +21 storage, with no losses. All 40 frozen classifications and the
repeated CLI streams and exits are unchanged from M39.9. Group 3 timing at
`575de0f` before and `b248708` after shows the median check and explain at 60/90
ms unchanged, the median maximum RSS from 40.02/35.61 to 38.25/39.89 MiB and
stdout from 728304/3673448 to 730744/3675928 bytes, with no trend. Net Go lines
grew by 43 for production and 136 for tests.

Binding the comparison's units to parameter types is the next candidate and is
predeclared below. No additional commitments.

#### M39.11 — Binding comparison units to parameter types

This was a predeclared focused milestone. It closed as an engineering increment
at `c52033b`. The owner review is pending, and the milestone carries no owner
acceptance, integration, readiness or release claim.

In an independent disposable overlay at `b248708`, the internal `CompareGrowth`
accepted seven inconsistent reviewer-supplied report/source pairings as increases
against constant controls: an int count over `[]int`, a slice length over an
`int` and a logarithmic integer size over `[]int`, each with `EqualLengths`
false and true, and a nested length over a second `int` formal with
`EqualLengths` true. Each report is individually valid and the signatures match
within each pair. These are synthetic mismatches, not claims about production
analyzer outputs. `bindInputs` verifies string bytes and positions but misses
the slice versus integer mismatch.

The fix reuses the `complexityqa` dimension predicates on the validated bounds to
enforce the unit per charged formal at both positions.

- [x] Reuse the `complexityqa` dimension predicates on the validated bounds to
  enforce the comparison's unit per charged formal at both positions, refusing
  all seven inconsistent pairings with a cause.
- [x] Retain the proper int count and logarithmic and slice/string scores, the
  ordered roles and the existing refusals, with no change to the public
  contract, the QA gates, the scoring policy on valid inputs or the analyzer.
- [x] Expect zero pinned or frozen changes and verify any unexpected movement.
- [x] Require a compact shared fix, controls in both directions, regression
  sensitivity, the guide, the developer `make qa` and independent review, and
  stop on leakage, an incompatible change or an unexplained withdrawal.

From `4b22286` to `c52033b` the seven original synthetic false increases are
refused with causes, checked in both comparison directions. Twenty-four
regression negatives, six families across two domains on both sides, fail
against the prior production implementation and pass now, while the valid and
sequential neighbors are retained. Net Go lines grew by 30 for production and
70 for tests. The developer `make qa`, the guide and the independent review
passed. There is zero movement in pinned Groups 1 to 3, and the 40 frozen
results are unchanged in both public modes, with 5/16 directional, 5/10
equivalent and 30 abstain internally.

Mixed traversal guard evidence is the next candidate and is predeclared below.
No additional commitments.

#### M39.12 — Mixed traversal guard evidence

This was a predeclared focused milestone. It closed as an engineering increment
at `4aa9483`, covering the range from `e2d073a`. The owner review is pending, and the
milestone carries no owner acceptance, integration, readiness or release claim.

At `c52033b` an independent multiplication accumulator over distinct `[]int`
parameters `a` and `b` shows an intact package has an established Θ(1) indexed
guard and `len`, but `composeMixedTraversal` unconditionally reintroduces the
shadow premise on the declaration and both loops. Against two ranges, the
internal trial refuses equivalence on assumptions for both loop orders — the
index outside or inside, with `a` always outer — in both comparison directions.
This is a specific consumer dependency under M38.3. M38.3 stays deferred with
its checklist untouched, and the triangular candidate priority there is
qualified as historical within its remaining deferred work. No broad settlement
and no new package machinery.

- [x] Reuse the object checks in `indexedHeader` and the strict termination
  checks, the fixed work proof and the existing settlement on the actual guard,
  and only with the premise discharged for the intact active checked set remove
  it consistently for the declaration and both loops and carry the evidence,
  predicting Θ(1 + n·(1 + m)) over n = len(a) and m = len(b), with one inner
  entry Θ(1 + m), including empty lengths.
- [x] Preserve file and unsettled behavior and the shadow, mutation, type and
  changed-set safeguards, the pure pairs and the other consumers, keep M38.3
  deferred with its checklist untouched, and build no broad settlement and no
  new package machinery. No general settlement expansion followed.
- [x] Forecast four equivalent controls and zero pinned movement. Among the 40
  frozen pairs expect only the after side of pair 36 to move from conditional to
  established over budget (check exit 3 → 2). Predict internal equivalence
  (6/10 equivalent, 5/16 directional, 29 abstentions) and a persistent violation
  (public compare exit 3 → 0 in both modes). Preserve pairs 15, 09, 12, 33 and 34
  with their derivations and advice where present. Verify any unexpected
  movement.
- [x] Require regression sensitivity, the guide, the developer `make qa`, the
  independent review, round trips, the annotations and both comparison modes,
  with no new contract and no scoring change.
- [x] Stop for leakage, a premature proof, an unexplained shift or
  disproportionate growth.

The exact forecast was met. All four independent multiplication comparisons are
equivalent. Separately the three bounds were established for an intact clean set
and a field named `len`, conditional with a local `len`, a type gap, truncation
or reordering, and unsupported with an actual package shadow. Six excluded body
variants kept the declaration unknown. Three focused suites failed against the
prior production implementation and pass now. File-mode summary and educational
annotations refreshed repeatedly and stripped byte exactly for LF and CRLF, and the cross-version JSON compare in
both public modes, the guide, the developer `make qa` and the independent review
passed. Net Go lines grew by 27 for production and 166 for tests. There is zero
movement in pinned Groups 1 to 3.

Of the 40 frozen pairs only pair 36 changed: its after side moved from
conditional to established over budget, with its check exit moving 3 → 2, while
its before side stayed established over budget unchanged, and the pair is
internally equivalent; the public persistent violation now exits 0 in both
modes, from 3. Internally the trial reports 3 of 8 increases, 2 of 8
reductions, 6 of 10 equivalent and 29 abstentions with no false claim, and both
public modes exit 0, 2 and 3 on 12, 7 and 21 pairs. Pairs 15, 09, 12, 33 and 34
are preserved. M38.3 stays deferred with its checklist untouched.

Constant operands and completion is the next candidate and is predeclared below.
No additional commitments.

#### M39.13 — Constant operands and completion

This was a predeclared focused milestone. It closed as an engineering increment
at `b71e722`, covering the range from `75dcb46`. The owner review is pending,
and the milestone carries no owner acceptance, integration, readiness or release
claim.

At `4aa9483` an ordinary total `Sum(x)` over a plain `[]int` parameter states an
established linear bound, but eight independent returns of constant
shift, divide and remainder forms over that total are unknown in both file and
package modes.

Predeclared predictions. For `const Step = 2` and `const Zero = 0` and
`n = len(x)`, predict established Θ(1 + n) for each of `Sum(x)>>1`,
`Sum(x)<<(Step)`, `Sum(x)/Step`, `Sum(x)%2`, `Sum(x)>>Zero`, `Sum(x)/1` and
`Sum(x)/2 + Sum(x)>>2`, and additive established Θ(1 + n + m) over
`m = len(y)` for `Sum(x)/2 + Sum(y)>>2`, each including empty inputs. Predict
zero pinned or frozen movement.

That zero pinned or frozen movement forecast was missed, by the one Group 2
declaration recorded below.

The proposal reuses the shared `completes` and `haltedBy` facts and the
checker-backed `wordConstant` for binary integer operations with a sound
nonnegative integer literal or named constant count, and a strictly positive
such divisor for quotient and remainder. Each fixed-width operation adds
constant work; the increment discards no operand effect, type or dependency
gate and adds no new lift. Wrapper and constant callee propagation are checked
separately, including the conversion assumptions. An existing `Fold` with
`x = uint32(x>>1)` may then compose via the wrapper only; the exact input and
the word-transform-specific refusal are preserved.

- [ ] Reuse the shared `completes` and `haltedBy` facts and the checker-backed
  `wordConstant` to admit constant-count binary integer operations as stated
  above, with the realizations matching the predeclared predictions.
- [x] Preserve dynamic counts even when unsigned, as conservative refusals, and
  dynamic or zero divisors, negative counts, invalid or recovered dependencies
  and the earlier traps, with the range, compound and word restrictions intact.
- [x] Require independent controls and regression sensitivity, the guide, the
  developer `make qa` and both comparison modes, with compact reuse, no policy
  or public changes.
- [x] Stop for leakage, an unexplained shift or disproportionate growth.

All eight file and package forecasts were met, each single-slice form stating
established Θ(1 + n) and the two-slice form Θ(1 + n + m), including empty
inputs.

The pinned movement forecast was missed. In Group 2, `math/bits.OnesCount`'s
line 121 return and the call expression there became established Θ(1) from
unknown. The `OnesCount64` call now composes through the free-function wrapper,
so the existing branch rule sees both constant returns. One declaration moved
inconclusive to within, and one statement gained in the pinned accounting. No
other pinned bound changed, and there was no withdrawal or growing gain.

Of 3,515 declarations, 255 are established, 139 conditional and 3,121 unknown,
with ten case-only results within the unknown; 4,888 of 25,734 statements are
bounded and 51 storage rows stand on 24 declarations. All 40 frozen pairs and
both public modes are unchanged. Net Go lines grew by 35 for production and 250
for tests.

Five focused tests fail against the prior production implementation and pass
now, ten invalid fixtures preserve their healthy neighbors, the original `Fold`
conversion composes through the wrapper only, a guarded helper can complete with
a constant divisor, and direct division in a range is still refused. The guide,
the developer `make qa`, the independent review, the JSON comparisons in both
public modes and the file annotation refresh and strip passed.

Constant operands in range bodies is the next candidate and is predeclared below.
No additional commitments.

#### M39.14 — Constant operands in range bodies

This was a predeclared focused milestone. It closed as an engineering increment
at `127b077`, covering the range from `c8ac8ff`. The owner review is pending,
and the milestone carries no owner acceptance, integration, readiness or release
claim. The predictions below are recorded as originally stated and stay unchanged.

At `b71e722` each arithmetic update below already costs Θ(1) per execution,
but `binaryCompletes` in `ranges.go` separately refuses every shift, division
and remainder, so the range bound stays unknown.

Predeclared predictions. Five direct `[]int` range accumulators are unknown now.
Predict established Θ(1 + n) per invocation and per loop entry in file and
package modes when the single update adds `v/2`, `xs[i]/2`, `xs[i]<<1`,
`v%(Step)` for `const Step = 2` or `v>>0` to the accumulator. Here `i` is the fresh
key, `v` the value and `n` the entry length. The update executes exactly `n`
times, at Θ(1) each, so its cumulative work per loop entry is Θ(n), zero for
an empty slice. The loop itself still pays setup. For two sequential ranges
adding `v/2` over `xs` then `w<<1` over `ys`, predict established Θ(1 + n + m)
with `n = len(xs)` and `m = len(ys)`. Predict zero pinned and frozen movement,
and check all shifts.

The increment reuses the local binary decision M39.13 added, only while
`traversalOf` has `inRangeBody` active, and keeps the recursive operands and
every object, type, key, completion, call/effect and constant-cost gate. The
existing `Halved` and the two key inputs become positive controls, and their
refusal hazards are replaced with runtime divisors and counts.

- [x] Reuse the local binary decision only while `traversalOf` has
  `inRangeBody` active, keeping the recursive operands and all object, type,
  key, completion, call/effect and constant-cost gates, with the realizations
  matching the predeclared predictions above.
- [x] Preserve the existing `Halved` and the two key inputs as positive controls
  and replace their refusal hazards with runtime divisors and counts, with no
  canonical storage claim and no widening of compound assignments, surrounding
  returns, mixed or nested loops or callable gates.
- [x] Require negative and healthy controls, regression sensitivity, the guide,
  the developer `make qa` and the independent review, with no new lift, policy
  or contract.
- [x] Stop for leakage, unexplained movement or disproportionate growth.

The exact forecast was met. All six bounds state their established results in
file and package modes, and a forwarding caller of `Halved` settles beside
them. Nine independent excluded variants leave both the helper and the
forwarding caller unknown. Five focused tests fail against the prior production
implementation and pass now; the original three fixtures plus two former
negative inputs are preserved as positives, with their refusal hazards replaced
by runtime operands. The independent review, the JSON comparisons, both public
modes, the file annotation refresh and strip, the guide and the developer
`make qa` passed after correcting a stale refusal expectation. There is zero
movement in pinned Groups 1 to 3 or in the 40 frozen comparisons, in either
public mode or internally. Net Go lines grew by 16 for production and 287 for
tests, a substantial test cost.

Constant operands in traversal returns is the next candidate and is predeclared
below. No additional commitments.

#### M39.15 — Constant operands in traversal returns

This was a predeclared focused milestone. It closed as an engineering increment
at `96c3a9b`, covering the range from `9f559ac`. The owner review is pending,
and the milestone carries no owner acceptance, integration, readiness or release
claim. The predictions below are recorded as originally stated and stay unchanged.

At `127b077` a full range with one fixed-width scalar update already has an
established linear loop and a constant final return, but
`returnedOperandsComplete` still refuses the same binary operations there, so
six independent file and package cases stay unknown.

Predeclared predictions. For `n` the input entry length, predict established
Θ(1 + n) for `Halved` adding `v/2` then returning `total/2`, `Direct` summing
`v` then returning `total/2`, `Shift` summing `v` then returning `total>>(Step)`
with `const Step = 2`, `Fold` summing `v` then returning `total<<0`, and a
direct unchanged-slice forwarding caller of `Direct`. For two sequential ranges
summing `xs` then `ys` and returning `total%2`, with `n = len(xs)` and
`m = len(ys)`, predict established Θ(1 + n + m). The setup still applies for an
empty input. Predict zero pinned and frozen movement.

The increment reuses the local constant decision M39.13 added and the recursive
operand gates M39.14 reused, only in terminal returns of existing traversal lifts
beside body use, and preserves caller sizing with no new recognition path. Scope
it carefully: the same helper is also used by `scalarSpace`, which must stay
unchanged. Enable no range keys, calls or conversions in returns and no
adjacent assignment expansion. The exact M39.14 return control becomes positive.
A runtime divisor takes its place as a refusal. Controls cover division by total, invalid
constants, the earlier trap, an unchanged neighbor and no storage change.

- [x] Reuse the M39.13 local constant decision and the M39.14 recursive operand
  gates only in terminal returns of existing traversal lifts beside body use,
  preserving caller sizing with no new recognition path and keeping
  `scalarSpace` unchanged, with the realizations matching the predeclared
  predictions above.
- [x] Enable no range keys, calls or conversions in returns and no adjacent
  assignment expansion, turn the exact M39.14 return control into a positive case
  and add a separate runtime divisor refusal, and add controls for division by total,
  invalid constants, the earlier trap, an unchanged neighbor and no storage
  change.
- [x] Require compact tests reusing the prior tables, regression sensitivity,
  the guide, the developer `make qa`, the independent review and both
  comparison modes, with no policy or contract changes.
- [x] Stop for evidence leakage, an unexplained shift or disproportionate
  growth.

From `9f559ac` to `96c3a9b` all six predictions held in file and package modes.
A separate control with two sequential traversals of one parameter retained one
size in the new bound. The existing nested traversal lift also composed the final
quotient. For an independent Boolean skip flag and a full scan ending in the
quotient, `explain` gained two attainable cases, best Θ(1) and worst Θ(1 + n)
over the slice length, while the single bound stayed unknown. Nine excluded
variants left both helper and forwarding caller unknown.

Three focused tests failed against prior production and passed after the change.
Independent review, guide, developer `make qa`, JSON comparisons in both modes
and file annotation refresh and byte-exact removal passed. Net growth was 22
production and 219 test Go lines. No pinned movement in Groups 1 to 3 and no
change across the 40 frozen pairs, including both public modes.

At `96c3a9b` the stock is 255 established, 139 conditional and 3,121 unknown
single bounds among 3,515 declarations. Ten of the unknowns have cases only. No
external declaration has an established growing single bound. The internal trial
scores 3 of 8 increases, 2 of 8 reductions and 6 of 10 equivalences, with 29
abstentions and no false claim. Owner review is pending.

No further commitments.

#### M40 — Independent validation and release readiness

Last, independent of the increments above, and it needs separate owner
authorization before any work.

- [ ] Audit the exact revision under review. Run the fresh unseen evaluation on
  both reserved sets, the extra unseen pairs held from M32 and the fresh
  independent projects, and repeat the pinned comparisons. Review false claims,
  costs, QA and CI, contracts, annotation safety, installation and practical
  workflows.
- [ ] Follow the existing [release procedure](#release-decision). The owner
  retains the decision.

### Historical milestone records

These records are the evidence behind the table above, not a plan for later work. Each
keeps the goal set before its rule changed, the measurements taken, the revision the
change landed on and the corrections that followed.

#### M10 — Engineering baseline

M10 measures how well developers can explain a function, preview and remove complexity
comments, and detect regressions in previously proved code. The original plan targeted
a first release candidate. The high proportion of unknown results led us to keep M10
as a comparison point and leave the release decision open.

- [x] **Measure usefulness.** Pin representative Go projects, record commands and
  resource costs, rank causes of unknown results and set measurable goals.
- [x] **Improve the selected cases.** Review supported examples, boundaries and near
  misses. Compare time, statement and storage evidence on the same inputs.
- [x] **Verify the review workflow.** Follow the quickstart from a clean checkout,
  navigate a large report, refresh and strip comments byte for byte and detect a
  regression with `compare --protect-proven`.
- [x] **Rehearse installation.** Verify versioned builds and installation on the
  [tested platforms](#build-and-installation-rehearsal). Record limitations.
- [x] **Accept the engineering baseline.** The [audit results](#audit-results) for
  `e004d9b` were accepted. M10 is a comparison point for later milestones. Acceptance
  does not designate a release candidate.

##### Audit results

The independent audit covered `e004d9bcdfe0f009688bc0018187363f9e269fee` after the
[correctness fixes](#audit-findings-and-corrections). No unresolved blocker was found
in the checks below. Authoritative GitLab pipeline #351 on `main` passed QA, the
advisory self-check and build on that same revision.

- On macOS arm64 with Go 1.27.4, `make qa` passed. The versioned build, help and
  version checks passed. Tests exercised 94.3% of Go statements overall and 94.6%
  in the analyzer. These percentages measure which code the tests ran.
- The review included proof controls, 36 generic method cases, 16 budget scenarios,
  128 protected comparisons, malformed reports, exit codes, 40 annotation round trips,
  alias refusals and relative path checks.
- An offline Linux arm64 run passed 17 cross-compiled test binaries and CLI checks
  including a source round trip. That run did not exercise the race detector.
- Repeated checks and explanations gave stable output and exit status. All six pinned
  reports matched `9e5c6d2` byte for byte. Across the three groups, median check times
  ranged from 36.7 to 116.9 ms and explain times from 57.0 to 206.1 ms. Peak child
  RSS reached 129.91 MiB. See the [original measurements](#measurement-baseline)
  for the inputs and method.

The audited tool produced these results on the pinned inputs.

| Group | Declarations | Established | Conditional | Unknown | Bounded statement headers | Declarations with space evidence |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| GoBigO | 1,694 | 60 | 91 | 1,543 | 1,703 of 14,370 | 0 |
| Standard library selection | 476 | 53 | 4 | 419 | 841 of 3,268 | 5 |
| Module selection | 1,345 | 114 | 18 | 1,213 | 1,055 of 8,096 | 10 |
| Total | 3,515 | 227 | 113 | 3,175 | 3,599 of 25,734 | 15 |

Only 6.5% of these declarations had an established whole-declaration time bound.
Another 3.2% had a conditional bound. The remaining 90.3% were unknown. A developer
can still learn the cost of a statement inside an unknown function. A conditional
bound cannot pass a budget, and a [new loop in an unknown function](check.md#review-the-loops-a-report-cannot-see)
can escape a protected comparison. This sample cannot predict results for every Go project.

#### M11 — Branches and early returns

- [x] Reproduce a gap beyond the [existing guards](analysis/branches.md). Start with
  `(*analyzer).evidenceScope` in `internal/analysis/analyzer.go` at `28de361`. It tests
  a Boolean field and returns fixed text on either path. The audited tool reports
  the method as unknown. Determine which evidence prevents a whole-method bound
  before selecting the first rule.
- [x] Account for the condition and each reachable path. Test an early return, the
  fallback and a variant with an unresolved call on one path. Preserve independent
  statement costs. Report how many declarations gained bounds and how many still
  lack evidence beyond the branch.

**Item 1, recorded before any rule change.** At `e004d9b` on the pinned `28de361` sources
the audited tool reported `(*analyzer).evidenceScope` as unknown. Its negated Boolean field
test had fixed cost and was not the obstacle. The guard accepted the same text as one literal
or a named constant, but `fixedStringOperand` rejected the three-literal `+` expression even
though the checker folds it into one constant string value. The first return was unknown and
the fallback literal carried an independent local Θ(1).

The goal, set before changing a rule, was to establish at least that one additional
whole-declaration Θ(1) in group 1, from 60 to at least 61 established, with no loss in any
group. Track the 701 M10 unknowns whose first reported obstacle was unrecognized enclosing
branch context, 440, 106 and 155 by group, verified on all exact pinned sources.
Limit new support to checked literal-only string concatenations on existing guarded return
paths. Runtime joins and unresolved calls on either path must keep the declaration unknown.
Built-in calls may be folded but are shadowable, so they need the same care, and the existing
direct variable support stays.

**Item 2, recorded results at `0287d47`.** `0287d47` was compared with `e004d9b`, which
stays the accepted engineering baseline and the previous accepted tool; the revisions in
between changed documentation only. Both runs used the same pinned M10 inputs including
`28de361`, with Go 1.27.4 on Darwin arm64. Group 1 gained exactly one established
whole-declaration Θ(1) time bound, `(*analyzer).evidenceScope`, moving from 60 to 61
established with 91 conditional and 1,542 unknown. Groups 2 and 3 did not change. The three
groups together report 228 established, 113 conditional and 3,174 unknown of 3,515
declarations. No declaration lost a bound, and statement bounds and storage evidence are
unchanged.

Of the 701 declarations whose first reported obstacle was unrecognized enclosing branch
context, 700 still report unknown, 439, 106 and 155 by group. Those declarations fail for
several different reasons, so the count does not imply one root cause. The remaining
obstacles stay [outside the guarded string returns](analysis/branches.md#guarded-string-returns)
rule, which admits a join of string literals only.

The checks behind these numbers covered a call of unknown cost on any path, including a
shadowable built-in such as `min`, which keeps the declaration unknown; a type name the
checker rejected, which withholds the new proof; every previously proved declaration, none
of which lost its bound; and `annotate` refresh and `strip`, which stayed byte-exact. The
goal was met, so M11 is complete.

#### M12 — Structs, composite literals and strings

- [x] Extend [value construction](analysis/functions.md#constructing-one-struct-value)
  where field types and initializer costs are known. Compare copying a string or
  slice descriptor with constructing new contents whose size depends on the input.
- [x] Measure time bounds gained for declarations and statements separately.
  Check aliases, invalid types and an opaque initializer. Fixed-size fields alone
  cannot establish the cost of computing their values.

**Item 1, recorded before any rule change.** The audited `e004d9b` and the M11
revision `8d96ca5`, both run on the exact pinned sources with Go 1.27.4 on
Darwin arm64, report `unknownTime` in `internal/checkreport/checkreport.go`
at line 277 and its return at line 278 as unknown. That one literal sets
`Dimensions`, `Assumptions` and `Evidence` to the explicit zero-element slice
literals `[]Dimension{}`, `[]string{}` and `[]string{}`, and the by-value rule
admits no value it does not already charge. A reduced copy that omits those three
fields, or that passes existing slice and string descriptors instead, is
established constant, so the literals alone block the proof.

The goal, set before changing a rule, is one more established whole-declaration
Θ(1) in group 1, from 61 to at least 62, and one more bounded statement, from
1,703 to at least 1,704, with no lost evidence in any group. Admit an explicit
empty slice literal only where the literal's slice type is the field's own
checked slice type by identity. Slice construction sized by an input, a runtime
string join and an opaque or unresolved initializer must keep the declaration
unknown, as must arrays, implicit conversions, boxing, calls and the pointer and
guarded shapes this rule does not read. A destination, a literal or any type
name the declaration spells that reads a name the checker rejected also stays
unknown, because go/types keeps a usable type for such a name and the identity
test alone cannot tell the two recoveries apart.

**Item 2, recorded results at `4ffdc94`.** `4ffdc94` was compared with `8d96ca5`,
the previous accepted tool, and with the audited `e004d9b` baseline. All runs used
the same pinned M10 inputs including `28de361`, with Go 1.27.4 on Darwin arm64,
`check --package --json --max-time=constant` and `explain --package`. Group 1
reports 62 established, 91 conditional and 1,541 unknown of 1,694 declarations,
1,704 bounded statement headers of 14,370 and no space evidence. Group 2 holds 53
established, 4 conditional and 419 unknown of 476, 841 bounded headers of 3,268
and 5 declarations with space evidence. Group 3 holds 114 established, 18
conditional and 1,213 unknown of 1,345, 1,055 bounded headers of 8,096 and 10
with space evidence. The three groups together report 229 established, 113
conditional and 3,173 unknown of 3,515 declarations, 3,600 bounded statement
headers of 25,734 and 15 declarations with space evidence.

Against `8d96ca5` the only change is the group 1 gain, `unknownTime` now
established Θ(1) within the constant budget and its return at line 278:2
established Θ(1) too. Against `e004d9b` the tool reports two more established
declarations, the M11 `(*analyzer).evidenceScope` and `unknownTime`, and one more
bounded statement. No declaration or statement lost a bound and no storage
evidence changed in any group.

The checks behind these numbers covered invalid and sound aliases across files, an
opaque call, a runtime join, an input-sized `make`, the constant budgets, and
`annotate` refresh on CRLF sources and `strip`, which stayed byte-exact. The goal
was met, so M12 is complete.

#### M13 — Calls across functions and methods

- [x] Extend [direct call analysis](analysis/functions.md#calls-with-a-known-cost)
  for a measured gap in a local helper chain. Resolve the callee by Go object
  identity, map its input sizes to arguments and count repeated calls.
- [x] Compare isolated files with read-only package analysis. Change a callee and
  check the unchanged caller's verdict. Test shadowing, ambiguous dispatch and
  cycles without a termination proof. Report caller gains separately from callees.

**Item 1, recorded before any rule change.** The gap was reproduced on the pinned
Go 1.27.4 Darwin arm64 sample with `check --package --json --max-time=constant`
and `explain --package`, at both the audited `e004d9b` and the current `2fd2b30`.
Group 2 holds 476 declarations, 53 established, 4 conditional and 419 unknown. In
`math/bits/bits.go`, `Reverse32` at line 244 and `Reverse64` at line 253 each
report unknown for one reason: the statement the rules cannot cost is the call
that returns `ReverseBytes32` at line 283 and `ReverseBytes64` at line 292, and
neither callee is a scalar leaf because each holds a local constant declaration
and a store into its by-value parameter before the return. Both callees are
themselves established constant Θ(1), so the obstacle is the missing call and not
the helper. Every other statement of both callers is already cost.

The goal, set before changing a rule, is those two callers established and group
2 from 53 to at least 55 established, with no declaration, statement or storage
evidence lost in any of the three groups.

**The rule that landed** admits a direct call only to a free
[unsigned word transform](analysis/functions.md#one-call-one-word-transform),
whose full shape, gate and evidence are there. Key negatives: a cycle; a callee
whose own declaration is unproved; a variable shift count; a conversion; a read of
storage the declaration does not hold; a constant or a type name the checker
rejected, held by the declaration or passed by one of its calls; and an argument
without an established constant cost. No name, package or standard-library
identity takes part, no declaration keeps a different bound than its own rules
give it, and no storage measure is stated.

**Item 1, recorded results at `fa7ea3a`.** `fa7ea3a` was measured against the
audited `e004d9b` and the M12 revision `2fd2b30` on the same pinned M10 inputs
including `28de361`, with Go 1.27.4 on Darwin arm64 and two deterministic runs per
group. `check` exited 3 and `explain` exited 0 on every row. Group 1 reports 62
established, 91 conditional and 1,541 unknown of 1,694 declarations, 1,704 bounded
statement headers of 14,370 and no space evidence. Group 2 reports 55 established,
4 conditional and 417 unknown of 476, 843 bounded headers of 3,268 and 5
declarations with space evidence. Group 3 is unchanged at 114 established, 18
conditional and 1,213 unknown of 1,345, 1,055 bounded headers of 8,096 and 10 with
space evidence. Together the three groups hold 231 established, 113 conditional
and 3,171 unknown of 3,515 declarations, 3,602 bounded statement headers of 25,734
and 15 declarations with space evidence.

Against `2fd2b30` the whole change is the two callers named above. `Reverse32` and
`Reverse64` are now within the constant budget and their returns at lines 249 and
258 are established Θ(1) as well, which moves group 2 from 53 to 55 established and
its bounded headers from 841 to 843. No callee gained anything: `ReverseBytes32`
and `ReverseBytes64` hold the bound they already held, and `Reverse` and
`ReverseBytes` stay unknown with changed reasons. Against `e004d9b` the tool
reports four more established declarations and three more bounded statements, the
M11 and M12 gains plus these two. No declaration, statement or storage measure was
lost in any group, so the goal was met.

**Item 2, recorded results with tests only.** The goal, set before the comparison,
was that the unchanged caller's verdict follow the callee's proof across files in
both directions, and that a same-spelled name, a shadowing parameter, an interface
dispatch and a cycle cannot lend a proof. No analyzer file changed to reach it.
`cmd/gobigo/word_transform_package_test.go` holds the observations:

- `func Use(x uint32) uint32 { return Mid(x) }` alone is one unknown declaration
  with a type gap and exit 3. The same unchanged file with `Mid` and `Fold` in
  siblings is within the constant budget, established Θ(1), exit 0, with no type
  gap and only the selected file assessed. `explain --package` names the object
  the package resolved the call to.
- Rewriting only the deepest helper, once with a branch and once with a store into
  package storage, leaves the caller's line identical and drops it back to unknown
  with exit 3. The reason then names the callee the package declares and does not
  prove, where the isolated run could only say it reads no callee. The two files
  the check never touches keep their bytes.
- A cycle across files proves nothing: with all three files selected the run
  reports three unknown declarations, the caller among them.
- A function-typed parameter named like the transform shadows the package object.
  The call resolves to the parameter, stays unknown with exit 3, and the package
  transform keeps its own established bound.
- An interface call through a method named like the transform stays unknown with
  exit 3, because the rule does not resolve dynamic dispatch to a supported
  operation. The same-spelled free function keeps its established bound.
- A selector call to a method that shares the transform's name stays unknown,
  even though both the method and the same-spelled free function are themselves
  established constant Θ(1). The caller gains nothing through the selector.

The isolated run is the only arm that reports a type gap: alone, the caller has
no callee for the analysis to read. Every well-typed package-mode arm reports no
gap, so each refusal there is the rule's and not the checker's, and no failing
behavior was found in this scope. The goal was met, so M13 is complete.

#### M14 — Loops, collections and library operations

- [x] Select a common unsupported traversal or collection operation. Derive the
  iteration count and per-step work separately, including setup and a final test
  where applicable. Model a library operation only with evidence for its identity
  and cost under the [existing import limits](#source-targeting).
- [x] Measure gains in nonconstant bounds as well as local statement costs. Check
  empty inputs, early exit, mutation and integer boundaries. Distinguish independent
  sizes and best and worst cases. Check that a newly proved traversal over a
  constant budget triggers a violation even alongside an unknown result.

**Before changing the rule.** On the pinned group 1 input at `28de361`, both
`e004d9b` and `b01ba6d` leave `internal/preview/diff.go:524` (`foldHash`) and
its range at line 525 unknown. In package mode both already establish Θ(1)
for the update at line 526, including the conversion of each byte to `uint64`.
The goal is one new established nonconstant declaration and one newly bounded
loop over M13, with no lost evidence in any group. Cover fixed-width conversions
in straight-line slice traversals. Keep an unresolved conversion, a function
in place of the type, an unsafe index and an early exit outside the proof.

**Results at `e615d67`.** Two runs of each [baseline command](#measurement-baseline)
on the same inputs with Go 1.27.4 on Darwin arm64 gave identical output,
diagnostics and exit status for each revision. Gains count newly bounded
declarations and statements, respectively.

| Group | Established | Conditional | Unknown | Bounded statements | With space | Gains over M10 `e004d9b` | Gains over M13 `b01ba6d` |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 63 | 91 | 1,540 | 1,705 of 14,370 | 0 | 3 and 2 | 1 and 1 |
| 2 | 55 | 4 | 417 | 843 of 3,268 | 5 | 2 and 2 | 0 and 0 |
| 3 | 114 | 18 | 1,213 | 1,055 of 8,096 | 10 | 0 and 0 | 0 and 0 |

No group lost a declaration bound, statement bound or storage record against
either revision. The only change from M13 is `foldHash` and its range. Both
take Θ(1 + n) for `n = len(line)`. The update keeps Θ(1) per execution and
now reports Θ(n) over exactly n executions. The constant budget now exits 2
for group 1 with one violation alongside 1,631 inconclusive findings. Groups
2 and 3 still exit 3. All `explain` runs exited 0.

The [conversion rule](analysis/loops.md#converting-scalar-elements) requires
a complete traversal. Nil and empty inputs skip the update, and even a
wrapping accumulator cannot affect termination. Two sequential passes over
different slices keep separate sizes. A shadowing function, unsafe operand,
early exit or reassignment of the slice or iteration variable prevents the
proof. File-mode annotations keep the predeclared conversion conditional.
A checked alias also exercised the established case through repeated refresh
and byte-exact removal. The goal was met and M14 is complete.

#### M15 — Space and allocation lifetimes

- [x] Expand [logical storage](analysis/storage.md) for a measured family of
  allocations. Contrast a temporary buffer reused across iterations with retained
  results. Account separately for peak working storage, output and cumulative allocation.
- [x] Count declarations gaining each measure. Check empty inputs, shared backing
  arrays and uncertain lifetimes. Preserve a time proof when storage remains unknown.

**Before changing the rule.** The gap was measured twice on the pinned [inputs](#measurement-baseline)
with a binary built from each of the audited `e004d9b` and the then-current `fce7f61`,
against the group 1 tree at `28de361` and the Go 1.27.4 `GOROOT/src` of group 2.
Every run was deterministic, and `check` exited `3` for group 2 and `3` or `2` for
group 1 as the M13 and M14 records report.

Neither revision states any storage for either append-clone declaration. Group 1
holds `internal/annotate/annotate.go:310` (`snapshotCopy`), conditional Θ(1 + n)
time over `n = len(data)` in bytes and no storage row; group 1 states no storage
anywhere. Group 2 holds `bytes/bytes.go:1391` (`Clone`), the guarded spelling that
returns the predeclared nil for a nil argument, with unknown time and no storage
row either.

The goal, set before any rule change, is two declarations gaining each of the
additional, output and cumulative allocation measures over M14 — one per group —
with no lost evidence, no changed time bound and no changed budget verdict. A
preexisting destination, a guard the rules cannot validate, an aliased or defined
spelling and an uncertain lifetime stay unsupported.

**Results at `9d10c94`.** Two runs of each [baseline command](#measurement-baseline)
per revision and per pinned group, with Go 1.27.4 on Darwin arm64, gave identical
stdout, stderr and exit status within each revision. `check --package --json
--max-time=constant` is byte-identical to M14 and exits `2`, `3` and `3` by group,
and every `explain` run exited `0`. That report carries no storage row, so identical
JSON also confirms unchanged time bounds and budget verdicts. The space columns
count declarations stating each measure.

| Group | Established | Conditional | Unknown | Bounded statements | Space records: additional / output / cumulative | Time gains over M10 `e004d9b` | Time gains over M14 `fce7f61` |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 63 | 91 | 1,540 | 1,705 of 14,370 | 1 / 1 / 1 | 3 and 2 | 0 and 0 |
| 2 | 55 | 4 | 417 | 843 of 3,268 | 6 / 6 / 1 | 2 and 2 | 0 and 0 |
| 3 | 114 | 18 | 1,213 | 1,055 of 8,096 | 10 / 10 / 0 | 0 and 0 | 0 and 0 |

Both baselines report `0 / 0 / 0`, `5 / 5 / 0` and `10 / 10 / 0` in the space
columns. The whole change is one new conditional record on `snapshotCopy` and one
on `bytes.Clone`, each Θ(1) additional, Θ(n) output and Θ(n) cumulative allocation
over the copied bytes, so the [append-clone record](analysis/storage.md#conditional-storage-for-the-append-clone)
accounts for every new row and the [reused scratch buffer](analysis/storage.md#working-space-for-a-reused-scratch-buffer)
rule gains nothing on the pinned sample. Neither record states total or stack
space. No declaration bound, statement bound or storage record was lost against
either revision, no time bound changed against M14, and the time gains over M10
are the M11 through M14 ones.

The file and package budgets are unchanged from M14. Annotation refresh at the
summary and educational detail levels, and byte-exact removal on CRLF sources,
were repeated over a seven-declaration fixture covering the reused buffer, the
per-entry buffer, a borrowed backing, an escaping reference and an identity return
that keeps its established constant time with no storage. The goal was met and
M15 is complete.

#### M16 — Usability on real projects

- [x] Repeat the pinned measurements. Also evaluate a separately pinned set of Go
  projects that did not guide rule development. Record selection criteria, source
  revisions, build context, commands, exclusions and type gaps. Report each corpus
  separately. If the independent sample guides subsequent rules, retain it for
  comparisons and choose a fresh sample for independent evaluation.
- [x] From a clean checkout, locate and explain an unfamiliar function, identify
  an assumption or missing proof, refresh and remove annotations, then review a
  known regression and a change that stays inconclusive. Record where a developer
  could draw a wrong conclusion and address the most consequential problems.
- [x] Compare runtime, peak memory, report size and repeatability. Summarize useful
  workflows, gaps and blockers. Recommend a candidate review or further scoped
  improvements with evidence for the choice.

**Item 1, recorded results at `d9c0955`.** Two binaries were built offline from clean
`git archive` exports of the audited M10 revision `e004d9b` and this milestone's entry
`d9c0955`, each with `go build -trimpath -o <binary> ./cmd/gobigo` and `GOPROXY=off`
under Go 1.27.4 on Darwin arm64. Only GoBigO itself was built; no analyzed project was
compiled or executed and no dependency was loaded. Every binary received one warmup and
three timed runs per group and command, `check --package --json --max-time=constant` and
`explain --package`, each into its own file, and a second measurement pass repeated the
whole set. For each binary, group and command, all four runs repeated their stdout, stderr
and exit status exactly.

Repeating the pinned inputs reproduces the [measurement baseline](#measurement-baseline).
A binary built from `28de361` gives every declaration, statement and space count in that
table and every recorded byte size. The targets are the ones that section names. Group 1
ran from the `28de361` export root with its relative `cmd/...` and `internal/...` patterns;
groups 2 to 4 ran with absolute directory paths from a working directory outside every
target tree. Those spellings reproduce the recorded byte sizes. Rendering group 2's
directories relative to `GOROOT/src` instead shortens the printed paths and changes both of
its report sizes by 22,059 and 3,268 bytes. That difference is the path text the baseline's
note about target paths refers to, not a difference in evidence.

The tables below count declarations from the `check` JSON report and statement headers and
space rows in the `explain` output, as the baseline convention prescribes. The report's
`statements` block is empty for these runs, so no statement figure comes from it.

| Group | Corpus | Declarations | Established | Conditional | Unknown | Bounded statements | Space: additional / output / cumulative |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | GoBigO at `28de361` | 1,694 | 63 | 91 | 1,540 | 1,705 of 14,370 | 1 / 1 / 1 |
| 2 | Go 1.27.4 `GOROOT/src` directories | 476 | 55 | 4 | 417 | 843 of 3,268 | 6 / 6 / 1 |
| 3 | Five pinned module roots | 1,345 | 114 | 18 | 1,213 | 1,055 of 8,096 | 10 / 10 / 0 |
| 4 | Five further module roots | 304 | 25 | 1 | 278 | 743 of 3,788 | 5 / 5 / 0 |

At `e004d9b` the same corpora report 60, 53, 114 and 25 established declarations,
1,703, 841, 1,055 and 743 bounded statement headers, and `0 / 0 / 0`, `5 / 5 / 0`,
`10 / 10 / 0` and `5 / 5 / 0` space rows. Groups 1 to 3 therefore reproduce the M15
record exactly. Between `28de361` and `e004d9b` fourteen `pflag` declarations move from
unknown to established Θ(1) with no loss, which is the M10 improvement record's fourteen and
why group 3 stands at 114 rather than the baseline's 100.

Each run also records what it saw beyond the declarations it judged. The `check` report
lists every file the package load supplied and whether a target selected it, and each file
left outside the active non-test source set draws a skipped notice on stderr. The import
column counts import paths, since one grouped declaration can name several.

| Group | Selected | Context only | Skipped: tests / other | Unloaded imports | Files with a type gap |
| --- | ---: | ---: | ---: | ---: | --- |
| 1 | 117 | 0 | 257 / 1 | 511 | none |
| 2 | 31 | 6 | 66 / 14 | 90 | `slices/sort.go`, two diagnostics |
| 3 | 91 | 0 | 92 / 3 | 253 | `toml/lex.go` and `pflag/errors.go`, one each |
| 4 | 18 | 0 | 26 / 6 | 70 | `logr@v1.4.4/context_slog.go`, two diagnostics |

Tests are most of the skipped files and the rest are files whose build constraints do not
select them on this platform, among them fsnotify's non-Darwin backends and logr's
`context_noslog.go`. Group 2's six context files are a different set: files the load of
those directories supplied that no target named, so they were analyzed but not selected.
A type gap is what the run's limited type check reported for that file, so it marks a limit
of that check and not evidence that those Go sources are broken.

| Group | Command | `e004d9b` | `d9c0955` |
| --- | --- | --- | --- |
| 1 | `check` | 120.5 ms, 122.58 MiB, 980075 B | 124.2 ms, 130.19 MiB, 981720 B |
| 1 | `explain` | 209.4 ms, 130.52 MiB, 7263230 B | 218.6 ms, 134.23 MiB, 7268958 B |
| 2 | `check` | 38.0 ms, 21.75 MiB, 237362 B | 36.8 ms, 20.95 MiB, 236931 B |
| 2 | `explain` | 58.0 ms, 20.84 MiB, 1630942 B | 57.1 ms, 22.73 MiB, 1632254 B |
| 3 | `check` | 65.3 ms, 37.92 MiB, 693283 B | 65.1 ms, 37.47 MiB, 693283 B |
| 3 | `explain` | 109.2 ms, 40.00 MiB, 3381338 B | 110.1 ms, 38.14 MiB, 3381338 B |
| 4 | `check` | 28.5 ms, 26.02 MiB, 157016 B | 28.7 ms, 25.97 MiB, 157016 B |
| 4 | `explain` | 46.7 ms, 26.17 MiB, 1482654 B | 47.9 ms, 25.58 MiB, 1482654 B |

The table is the first pass; the second pass repeated every command. Each cell gives the
median elapsed time of that pass's three timed runs, the largest child peak RSS across its
four runs in MiB, reported per child in bytes on Darwin, and the stdout byte count. The two
passes agreed on every stdout byte count and exit status; between them their medians differ
by at most 8.9 ms and their peak RSS by at most 15.4 per cent, the largest of those spreads
and on the biggest group. That spread is what two passes of this one sample showed; it is
not a general noise estimate for this tool. `check` exits `2` for group 1 at `d9c0955`,
with one violation alongside 1,631 inconclusive findings, and `3` elsewhere; every
`explain` run exits `0`.

Against `e004d9b`, group 1 gains three established declarations, `foldHash`,
`(*analyzer).evidenceScope` and `unknownTime`, two newly bounded statements and one
declaration with all three storage measures. Group 2 gains `Reverse32` and `Reverse64`,
two newly bounded statements, and one further declaration with each storage measure.
`Reverse` and `ReverseBytes` stay unknown with changed reasons, which is a rewording and
not a gain. Groups 3 and 4 change nothing at all: their `check` and `explain` reports are
byte-identical between the two revisions. No declaration, statement or storage record was
lost in any group.

Group 4 is the separately pinned sample, chosen from the local module cache as a purposive
cross-section outside the development groups: `github.com/fsnotify/fsnotify@v1.9.0` for
filesystem events, `github.com/hashicorp/go-version@v1.9.0` for version parsing,
`github.com/mitchellh/mapstructure@v1.5.0` for configuration decoding,
`github.com/go-logr/logr@v1.4.4` for logging and `github.com/tidwall/gjson@v1.20.0` for
JSON queries. No reference to any of them was found in the rule development sources. As for
the pinned groups, each root is one nonrecursive directory at the cached revision, analyzed
with the same two commands from a working directory outside the corpora. The run selects 18
files, being 4, 3, 3, 7 and 1 per root.

That corpus reports 304 declarations of 18 files, 8.2 per cent established and 91.4 per
cent unknown, 743 bounded statement headers of 3,788 and 5 declarations with storage, all
five of them simple field getters. Counting the first reported obstacle of each unknown
declaration gives 77 with storage that is not fixed width, 67 in an unrecognized enclosing
branch or loop context, 63 on a call the rules do not support, 23 with an unproved loop
total, 17 with a function literal and 13 with unsupported branching constructs. These
categories overlap in cause and no count implies that every unknown is solvable.

The limitations are these. The sample is purposive and small, judged on one platform with
one toolchain, and its module roots are the cached revisions rather than current releases.
Its byte sizes carry the same path-length effect as the other groups. Independence means
only that these projects did not guide rule development; the rules still decide what counts
as proved, so a rule motivated by this corpus would end its independent use and a fresh
sample would be needed.

**Item 2, rehearsed from a clean checkout at `8b5ece8`.** One binary was built offline with
`go build -trimpath` and `GOPROXY=off` under Go 1.27.4 on Darwin arm64, and every run below
used that one binary in the mode named. No analyzed project was compiled or executed and no
import was loaded. Disposable copies, reports and byte comparisons were kept outside the
checkout, and no tracked source changed.

*Navigation.* The [report navigation query](cli.md#finding-a-declaration-in-a-large-report)
with `snapshotCopy` in place of the guide's `compareStatus` locates that one-line declaration
at `internal/annotate/annotate.go:310` in a 128,990-line
`explain --package cmd/... internal/...` report, and the follow-up command reads that one
file with its siblings as context. The declaration takes conditional `Θ(1 + n)` time over
`n = len(data)` in bytes and states `Θ(1)` additional, `Θ(n)` output and `Θ(n)` cumulative
allocation, every one conditional. Its assumptions are that `append` resolves to the
built-in, that no unchecked source shadows `byte`, that `nil` is not shadowed, and that the
append completes with a representable result under a byte-copy model that claims no Go
runtime behavior. Nothing is missing for that bound. What is absent is every physical claim:
no heap byte count, no allocation count, no reclamation time and no spare capacity, and the
two linear measures name the same copied bytes from either side, so they are never added.
Time and storage stay separate here, as the
[storage record](analysis/storage.md#conditional-storage-for-the-append-clone) states them.
Default file mode reaches the same bound and keeps every assumption, wording the `nil` one as
a declaration in another file of the same package, which this analysis cannot read, where
the package run words it as a file outside the checked set. Neither mode discharges it, so
the mode changes the stated scope of that assumption and not whether one stands.

*Annotations.* On a copy of that file, `annotate --dry-run --detail=educational` planned
856 diff lines and reported one placement skip at line 310. A skip names one request whose
anchor shares its physical line with other content, not one declaration: the annotated copy
carries `snapshotCopy`'s summary block, time and storage rows included, immediately above
its doc comment, and the skipped request is an inner one on that shared line. A skip count is
therefore not a count of uncommented declarations, and the file is the evidence. Applying the
level changed the file by 620 lines. Two further refreshes reported `unchanged` and left the
bytes identical, and `strip` restored the original byte for byte. A CRLF copy of the same
file, annotated at `summary` and refreshed once before removal, also came back byte-identical
to its original. The CLI guide now states the reading rule once, under
[reading a preview](cli.md#reading-a-preview).

*Regression.* Two fixtures each held one file at one path, checked with
`check --package --json --max-time=constant`. In the first, an established `Θ(1)` guard
return became a full range sum. That fixture still holds one declaration, the check moved
from exit `0` and `pass` to exit `2` and `needs_improvement`, the declaration from `within`
and `constant` to `over` and `linear`, and plain `compare` and `compare --protect-proven`
both exited `2` on one new violation for the matched key, the protected run adding
`1 of 1 baseline proofs retained, 0 lost`. In the second, the same declaration gained a call
to a helper whose loop over a map is unproved, and the fixture grew from one declaration to
two. The check moved from exit `0` to exit `3` with both declarations unknown. Plain
`compare` exited `3` and showed the change explicitly, as `changed, within/constant →
inconclusive/unknown` on the matched key plus the added declaration, with `2 incomplete` and
a caution. `--protect-proven` exited `3` on those same changes and added
`[lost baseline proof]` to the matched line, `0 of 1 baseline proofs retained, 1 lost` and
the gate that follows from them. Retention states that a conclusive verdict survived, not
that cost or compliance continued. Each fixture is one file and one or two declarations, so
neither says anything about the rest of a package.

*Where a developer could draw a wrong conclusion.* The consequential one is the mode. Over
`internal/preview`, the default run selects all seven `.go` files including the five tests,
evaluates 100 declarations, reports a type gap in all seven files and finds no violation;
the `--package` run selects the two active files, evaluates 33 declarations, reports no type
gap and proves `foldHash` over the constant budget, so that run reports a violation the
default run does not. The same declaration read on its own tells the same story: `foldHash`
at `internal/preview/diff.go:524` is unknown without the flag and `Θ(1 + n)` with it. A
developer who runs the default mode can miss a proved violation, and a type gap in that mode
is a limit of a single-file check, not a claim that the package is broken. The second is that
`annotate` takes no `--package`, so its counts and comments carry single-file evidence and
can differ from a package-mode report on the same file; that difference is the two runs'
evidence, not a disagreement. The third is that plain `compare` reports the change that costs
a baseline proof and counts the declaration as incomplete without saying that a proof was
lost, so only `--protect-proven` separates that case. The guides now state each of these
once: [package analysis](cli.md#package-analysis) and
[annotate and strip](cli.md#annotate-and-strip-commands) in the CLI guide, and
[read a comparison](check.md#read-a-comparison) in the check guide. No functional defect
surfaced. The placement skip and the file-mode selection of test files are documented
behavior, not faults, and no behavior changed.

**Item 3, recorded results.** Item 1 carries the timing, peak RSS, report-size and exit-status
tables. Across the two binaries, median elapsed time changes by at most 9.2 ms and child peak RSS
by at most 7.61 MiB. At `d9c0955`, the M15 completion and M16 entry, `explain` medians are 1.6 to
1.8 times `check` and peak RSS reaches 134.23 MiB on group 1. Fixed target spellings repeat the
stdout byte counts; path spelling alone can change report size, as group 2's recorded 22,059 and
3,268 byte changes show.

Counting the same reports, pinned groups 1 to 3 hold 3,515 declarations: 232 established and 113
conditional, for 345 established or conditional, with 3,170 unknown. Holdout group 4 holds 304:
25 established and 1 conditional, for 26, with 278 unknown. These fall short of all three
[proposed reference points](#release-decision); that comparison is not an adoption.

Useful workflows remain: navigate a large report with the CLI guide query and re-run on the
single file; state the mode with every result; prove a round trip on a copy before touching
tracked source; and gate on `--protect-proven`, using plain compare for a quick look at changes.
Gaps and limits: about 90 per cent of declarations stay unknown, and missing evidence prevents a
pass for assessed work. A proven over-budget unit outranks inconclusive findings and exits `2`,
as group 1 does with one violation and 1,631 inconclusive findings; otherwise uncertainty exits
`3`. Plain compare identifies changes; `--protect-proven` labels lost baseline proofs and
protects existing proofs, but it can succeed while other declarations remain unproved. Only one
budget exists; an inner request inside a one-line declaration can be skipped because its anchor
shares that line; and the mode decision belongs to the reader rather than the tool. Nothing
blocked this milestone.

The recommendation is further scoped improvements rather than a candidate review. Choose the
next scope on the pinned development inputs of groups 1 to 3, which can be re-measured against
the reports recorded above, and keep group 4 as the held-out sample for independent evaluation.
The item 1 obstacle categories overlap in cause, and no count promises a proof.

#### M17 — Descriptor initializers

- [x] Extend the pointer initializer proof to the two descriptor shapes it can
  read: the predeclared string and an unnamed slice of predeclared fixed-width
  scalar or string elements. Record the scope, the measured goal and the
  exclusions here first.
- [x] Repeat the pinned measurements, confirm the goal below and check the closing
  numbers off here.

**Before changing the rule.** The gap is measured on the pinned group 3 reports M16
recorded at `d9c0955`, and no measurement was repeated here. Every commit since
`d9c0955` before this one touched documentation only, so the Go sources are the
ones that produced those reports, and group 3's reports are byte-identical to
`e004d9b` as that milestone recorded. Three `pflag` v1.0.10 initializers copy
a descriptor through a pointer parameter and return the same pointer converted to a
defined type of the identical underlying type, and all three are unknown and carry
that unknown down to both statements: `newStringValue` at `string.go:6`,
`newBytesHexValue` at `bytes.go:36` and `newBytesBase64Value` at `bytes.go:137`.

The goal, set before any rule change, is group 3 gaining three established
declarations, 114 to 117, and six bounded statement headers, 1,055 to 1,061 of
8,096, with no lost evidence in any of groups 1 to 3. The held-out group 4 is
not used.

The extension adds no new claim: no per-expression, caller, storage or nonnil
claim, no relaxation of the shared scalar classifiers and no change to the ordinary
assignment rule. Only the predeclared string and unnamed slices of predeclared
fixed-width scalar or string elements qualify, so a named slice, an alias of either,
a slice of named elements, a nested slice and a map, channel, interface, array or
struct all stay outside the rule.

**Closing results at `d6d55af`.** A fresh binary was built offline from this
revision with `go build -trimpath` and `GOPROXY=off` under Go 1.27.4 on Darwin
arm64; only GoBigO was built, no analyzed project was compiled or executed and no
import was loaded. The runs repeat the pinned M16 targets of groups 1 to 3 only —
group 1 from the retained `28de361` corpus root with its relative `cmd/...` and
`internal/...` patterns, groups 2 and 3 with the recorded absolute directory
paths from a working directory outside every target — running
`check --package --json --max-time=constant` and `explain --package` twice each.
No timing was rerun. Every pair repeated its stdout, stderr and exit status byte
for byte. Groups 1 and 2 are byte-identical to the `d9c0955` reports M16
retained. Those reports came from the Go sources at `7922c41`, which the two
documentation-only commits after `d9c0955` left unchanged and this revision did
not, so those two groups agree across the rule change rather than from an
unchanged build. `check` exits `2` for group 1 with the one violation and 1,631
inconclusive findings and `3` for groups 2 and 3; every `explain` run exits `0`.
The tables below count declarations from the `check` JSON report and statement
headers and space rows in the `explain` output, as the baseline convention
prescribes. Gains count newly bounded declarations and statements against
`e004d9b` and against the M16 entry `d9c0955`.

| Group | Established | Conditional | Unknown | Bounded statements | Space: additional / output / cumulative | Gains over M10 `e004d9b` | Gains over `d9c0955` |
| --- | ---: | ---: | ---: | --- | ---: | --- | --- |
| 1 | 63 | 91 | 1,540 | 1,705 of 14,370 | 1 / 1 / 1 | 3 and 2 | 0 and 0 |
| 2 | 55 | 4 | 417 | 843 of 3,268 | 6 / 6 / 1 | 2 and 2 | 0 and 0 |
| 3 | 117 | 18 | 1,210 | 1,061 of 8,096 | 10 / 10 / 0 | 3 and 6 | 3 and 6 |

The whole change from `d9c0955` is the three named initializers. Group 3's reports
differ only in those three declarations: each gains an established Θ(1) at the
declaration header and at both of its statements, the six bounded headers the goal
set. Every previously conclusive declaration in all three groups — 63, 55 and 114 —
keeps its verdict and identical time evidence, no declaration, statement or storage
record was lost, and the type gaps and skipped files are unchanged. The budget
policy constant is the same `--max-time=constant` the M16 runs used: group 3 keeps
its established declarations within the goal's 114 to 117, its inconclusive
declaration findings fall from 1,231 to 1,228 as those three become established,
and no group reports a violation the `d9c0955` runs did not.

The CLI verification exercised the rule's boundaries on temporary fixtures. A
supported package proves the predeclared string, an unnamed `[]byte` and the scalar
family at Θ(1) while a defined slice input and a named element stay unknown. In
package mode an initializer whose input is spelled through a sibling's alias of
`string` stays unknown and the constant budget withholds it, and a package whose
sibling shadows the predeclared `string` withholds the same initializer there. The
default multi-file run names the shadow and withholds the bound, while the same
file checked alone keeps its established Θ(1) and passes. On temporary copies,
`annotate --detail=summary` inserted the descriptor bound, a repeated refresh
reported `unchanged`, and `strip` restored the original bytes exactly on both LF
and CRLF copies. The goal was met, so M17 is complete.

#### M18 — Bare nil error returns

- [x] Extend the failed statement fallback beside the literal-string return to one
  bare `return nil` handed to the single unnamed predeclared `error` result of the
  innermost function, method or closure. Record the scope, the measured goal and
  the exclusions here first.
- [x] Repeat the pinned measurements, confirm the goal below and check the closing
  numbers off here.

**Before changing the rule.** The gap comes from a preliminary text screen of the
pinned group 1 to 3 sources at M17 `b05e6c5`: about 150 statement headers the
recorded reports leave unknown matched source text that returns a bare `nil` under
an apparent error signature. The heuristic resolved no names and no signatures. No
measurement was repeated here. Named examples from the screen are `checkPayload` at
`internal/annotate/serialize.go:282` in group 1, `WriteByte` at `bytes/buffer.go:310`
in group 2 and `unify` at `decode.go:236` of `BurntSushi/toml@v1.6.0` in group 3.
Each sits in a declaration the rules do not bound as a whole, so the nil return
keeps an unknown of its own.

The goal, set before any rule change, is at least 100 newly bounded statements
across pinned groups 1 to 3, over the recorded M17 counts of 1,705, 843 and 1,061
bounded statement headers, with no statement, declaration or storage record lost in
any of the three groups. The held-out group 4 is not used.

**Compatibility limits.** The extension adds no new claim: no per-expression,
caller, storage, allocation or non-nil claim, and no change to the whole-declaration
direct return rule, the memo, the composition of an enclosing bound or the budget
policy. Only a bare `return nil` written as one direct identifier qualifies, handed
to the one unnamed result the checker resolved to the predeclared `error` interface,
and it states one fixed-size nil interface per execution. From this fallback alone, a
named or multiple result, a defined or aliased error type, a shadowed `error` or
`nil`, a parenthesized or converted nil, an unresolved result type and a diagnostic
the checker places inside the statement stay unknown; the whole-body direct return
rule already proves some of those shapes. The bound stays conditional on the
predeclared nil not being shadowed elsewhere in the package. A whole-directory check
settles that assumption only when the checked selection is exactly the ordered set
the loader returned and the set carries no type gap, no `import "C"`, no dot import,
no import aliased `nil` and no declaration binding the name `nil`; an actual `nil`
shadow inside the set leaves the statement with no bound rather than a conditional
one. A statement bound never promotes the declaration it sits in.

**Closing results at `96f8f10`.** A fresh binary was built offline from this
revision with `go build -trimpath` and `GOPROXY=off` under Go 1.27.4 on Darwin
arm64; only GoBigO was built, no analyzed project was compiled or executed and no
import was loaded. The runs repeat the pinned groups 1 to 3 with the [M16
method](#m16--usability-on-real-projects), running
`check --package --json --max-time=constant` and `explain --package` twice each.
No timing was rerun. Every pair repeated its stdout, stderr and exit status byte
for byte. The comparison point is M17, the milestone tip `b05e6c5` and its rule
revision `d6d55af`: every `check` JSON report is byte-identical to the M17 report
for the same group, establishing every declaration verdict, inconclusive count
and diagnostic as unchanged. The separate M17 comparison of `explain` outputs
establishes that no statement or storage record was lost.
`check` exits `2` for group 1 and `3` for groups 2 and 3; every `explain` run
exits `0`. The tables below count declarations from the `check` JSON report and
statement headers and space rows in the `explain` output, as the baseline
convention prescribes.

| Group | Established | Conditional | Unknown | Bounded statements | Space: additional / output / cumulative | Gains over M10 `e004d9b` | Gains over M17 `b05e6c5` |
| --- | ---: | ---: | ---: | --- | ---: | --- | --- |
| 1 | 63 | 91 | 1,540 | 1,718 of 14,370 | 1 / 1 / 1 | 3 and 15 | 0 and 13 |
| 2 | 55 | 4 | 417 | 857 of 3,268 | 6 / 6 / 1 | 2 and 16 | 0 and 14 |
| 3 | 117 | 18 | 1,210 | 1,186 of 8,096 | 10 / 10 / 0 | 3 and 131 | 0 and 125 |

Against M10 the gains are three, two and three established declarations and
fifteen, sixteen and 131 bounded statement headers. These are cumulative gains
since the `e004d9b` record M16 kept — 60, 53 and 114 declarations, 1,703, 841
and 1,055 statements — across the intervening milestones, not gains produced
solely by M18. Against M17 the whole change is 152 newly bounded statement
headers, 13 in group 1, 14 in group 2 and 125 in group 3, of which 80 are
established and 72 conditional. No declaration changed verdict and no evidence
was lost. The goal of at least 100 newly bounded statements is met with 152.

The CLI verification gave each boundary its own directory of temporary sources,
because a fixture that mixes a diagnostic into one file cannot separate the nil
return from that diagnostic. A recursive `Read(n int) error` keeps its whole body
unknown while its `return nil` is Θ(1) conditional in a single-file run and an
established Θ(1) in a clean package run, and the declaration itself stays
unknown, so a statement bound never promotes the declaration it sits in. A
sibling `type Err error` and a sibling `type Err = error` each leave the same nil
return unknown, and a sibling `var nil error` leaves it with no bound at all
rather than a conditional one while the file checked alone keeps its conditional
bound. A type error in an unrelated sibling file refuses the improvement: the nil
return stays conditional and `check` exits `3` naming that type error. Exempting
the statement before a `return nil` leaves the nil return assessed: the `check`
report lists it under `partial` as `within` at an established Θ(1), counts one
excluded statement and exits `0`. That partial pass covers assessed work only:
the excluded work remains unassessed and the whole `Write` cost remains unproved.
On a temporary copy `annotate
--detail=statements` placed a Θ(1) conditional block on each nil return
statement, a repeated refresh reported `unchanged` with an empty diff, and
`strip` restored the original bytes exactly. The goal was met, so M18 is
complete.

#### M19 — Returns of existing variables

- [x] Extend the failed statement fallback beside the bare nil error return to one
  `return` of a plain identifier naming an existing variable, handed to the single
  unnamed result of the innermost function, method or closure whose declared type is
  identical to that variable's own. Record the scope, the measured goal and the
  exclusions here first.
- [x] Repeat the pinned measurements, confirm the goal below and check the closing
  numbers off here.

**Before changing the rule.** The gap is a text screen of the pinned group 1 to 3
reports at M18 `098fcde`: 1,718, 857 and 1,186 bounded statement headers, against 250,
89 and 394 unknown four-space statement headers whose source line reads `return
IDENT`, the identifier spelled in letters and underscores and not `nil`. The heuristic
resolved no names, no signatures and no result types, and it counted headers rather
than statements. Named examples from the screen, each verified against its own pinned
source, are `(*runner).space` at `cmd/gobigo/analyze.go:404` in group 1, read at
`28de361`, `Fields` at `bytes/bytes.go:494` in group 2 under Go 1.27.4 and
`Unmarshal` at `decode.go:29` of `BurntSushi/toml@v1.6.0` in group 3. Each returns a
variable from a declaration the rules do not bound as a whole, so the return keeps an
unknown of its own.

The goal, set before any rule change, is at least 200 newly bounded statements across
pinned groups 1 to 3, over the recorded M18 counts of 1,718, 857 and 1,186 bounded
statement headers, with no statement, declaration or storage record lost in any group
and no whole declaration changing verdict. The held-out group 4 is not used.

**Compatibility limits.** The extension adds no new claim: no per-expression, caller,
storage, allocation, safety or frequency claim, and no change to the whole-declaration
direct return rule, the memo, the composition of an enclosing bound or the budget
policy. Only one plain identifier naming an existing variable the checker resolved, and
not a field, a method, a type parameter or `nil`, qualifies, handed to the one unnamed
result the checker resolved to a type identical to that variable's own type and of
supported descriptor shape. The bound copies the variable's own fixed-size descriptor,
pointer or interface value per execution: it reads the variable itself, scans none of
the contents a descriptor refers to, re-evaluates no initializer, and claims nothing
about the dynamic value inside an interface. The bound rests only on the identity and
descriptor shape the checker resolved, so it carries no assumption and is established
rather than conditional, whether the type is local or predeclared. A named or multiple
result, a conversion, a boxed or widened value, a channel direction change, a constant,
a selector, a call, an unresolved import, a type parameter, a component the descriptor
walk rejects and a diagnostic the checker places inside the statement stay unknown; the
whole-body direct return rule already proves some of those shapes. A genuine transparent
alias of an identical sound type qualifies, and an alias or named type a checker
diagnostic reached does not. A statement bound never promotes the declaration it sits
in.

**Closing results at `15f3916`.** The runs repeat the pinned groups 1 to 3 with
the [M16 method](#m16--usability-on-real-projects) from a fresh binary built
offline from this revision; no timing was rerun and the held-out group 4 is not
used. Every pair repeated its stdout, stderr and exit status byte for byte. The
comparison point is M18, the milestone tip `098fcde`: every `check` JSON report
is byte-identical to the M18 report for the same group, so every declaration
verdict, inconclusive count and diagnostic is unchanged, and pairing each
`explain` statement entry by file, declaration and position shows no entry lost,
no bound regressed and no declaration header or space record altered. The tables
below count declarations from the `check` JSON report and statement headers and
space rows in the `explain` output, as the baseline convention prescribes.

| Group | Established | Conditional | Unknown | Bounded statements | Space: additional / output / cumulative | Gains over M10 `e004d9b` | Gains over M18 `098fcde` |
| --- | ---: | ---: | ---: | --- | ---: | --- | --- |
| 1 | 63 | 91 | 1,540 | 1,817 of 14,370 | 1 / 1 / 1 | 3 and 114 | 0 and 99 |
| 2 | 55 | 4 | 417 | 910 of 3,268 | 6 / 6 / 1 | 2 and 69 | 0 and 53 |
| 3 | 117 | 18 | 1,210 | 1,357 of 8,096 | 10 / 10 / 0 | 3 and 302 | 0 and 171 |

The gains over M10 are cumulative across the intervening milestones, not gains
produced solely by M19. Every newly bounded header is an established Θ(1)
carrying no assumption, no declaration changed verdict and no evidence was lost.
The goal of at least 200 newly bounded statements is met with 323 at the
recorded four-space convention and 330 across every statement indent.

The CLI verification gave each boundary its own directory of temporary sources.
A supported package bounds the scalar, slice-descriptor, interface-value and
pointer returns of plain identifiers at an established Θ(1) with no assumption;
the descriptor, interface and pointer declarations stay unknown whole because
their other statements are unsupported, so a statement bound never promotes the
declaration it sits in, while the scalar case is already proven whole by the
existing scalar rule. A named result, two unnamed results, an explicit
conversion to a distinct defined type, a concrete value widened into an `error`
result, a channel direction change, a field selector and a call all stay
unknown; a genuine transparent alias of an identical sound type keeps its
established Θ(1). A type error the checker places inside the return statement
leaves that statement unknown and `explain` names it under the run limitations
and exits `0`. A type error in an unrelated sibling file leaves the new bound in
place and `check` still exits `3` for that sibling. As a control on the existing
scalar rule, exempting a statement before a supported return leaves the return
assessed: the `check` report lists the declaration under `partial`, counts one
excluded and unassessed statement and exits `0`, so that partial pass covers
assessed work only. On temporary LF and CRLF copies
`annotate --detail=statements` placed the bound as a single `// gobigo Time: Θ(1)`
line with no assumption line, a repeated refresh reported `unchanged` with an
empty diff, and `strip` restored the original bytes exactly on both copies. The
goal was met, so M19 is complete.

#### M20 — Scalar formatting wrappers

- [x] Add one whole-declaration conditional Θ(1) model for the four standard
  `strconv` scalar formatting wrappers `FormatInt`, `FormatUint`, `Itoa` and
  `FormatBool`, in the free-function and the pointer-receiver method form. Record
  the scope, the measured goal and the exclusions here first.
- [x] Repeat the pinned measurements, confirm the goal below and check the closing
  numbers off here.

**Before changing the rule.** The gap is a text screen of the pinned group 1 to 3
reports at M19 `a4232f9`, over whole declarations those reports leave unknown: 13
direct returns of those four `strconv` members in `pflag` v1.0.10 and 4 in the Go
1.27.4 `strconv` package. Named examples, each read against its own pinned source,
are `(*int8Value).String` at `int8.go:23`, `(*countValue).String` at `count.go:28`
and `(*boolValue).String` at `bool.go:30` of `pflag` v1.0.10, and `FormatBool` at
`number.go:28` and `Itoa` at `number.go:214` of Go 1.27.4 `src/strconv`. Some of
the screened declarations are unlike this target. Twelve `pflag` `String` methods
do match it: each is one return of one direct call over its own dereferenced
receiver, but only nine of them hand `FormatInt` or `FormatUint` the plain radix
`10`, at `int8.go:23`, `int16.go:23`, `int32.go:23`, `int64.go:23`, `uint.go:23`,
`uint8.go:23`, `uint16.go:23`, `uint32.go:23` and `uint64.go:23`. The other three
pass no base at all: `Itoa` at `count.go:28` and `int.go:23`, and `FormatBool` at
`bool.go:30`, take none in their standard signature.
`(*boolSliceValue).toString`, declared at `bool_slice.go:78` over the call at line
79, is a method that states a parameter of its own; the free-function form allows
one parameter and the method form allows none, so no admitted signature covers a
method with a parameter. Of the `strconv` package ones, `FormatUint` at
`number.go:202` and `FormatInt` at `number.go:209` hand the caller's own `base`
parameter to the call instead of a fixed radix, and the `strconv` qualifier of
those four screened calls binds `internal/strconv`, not the `strconv` this model
admits; `number.go` imports `errors` and `internal/stringslite` alongside it. No
measurement was repeated here.

The goal, set before any rule change, is at least 10 newly conditional declarations
across pinned groups 1 to 3, over the recorded M19 counts of 63, 55 and 117
established and 91, 4 and 18 conditional declarations, with no lost bound, no lost
violation and no false budget pass in any group. The held-out group 4 is not used.

**Compatibility limits.** The model adds conditional time claims and no storage,
allocation, latency, caller or safety claim, and no change to the statement
fallbacks, the memo, the composition of an enclosing bound or the budget policy.
Only a non-generic free function over one named predeclared parameter of the exact
standard type, or a zero-parameter method over a named pointer receiver to a
locally defined, non-generic, non-alias fixed-width integer or bool, qualifies,
with one unnamed predeclared `string` result, a body of exactly one return of the
one direct call, no ellipsis, the parameter itself or the dereferenced receiver
behind one explicit conversion to that type by the checker's own object and, for
the two members whose standard signature takes a base, the plain decimal literal
`10` as it. A defined type is not assignable to a distinct predeclared numeric or
`bool` target here, so that conversion is what makes the method's call well formed,
and an alias of the type does not stand in for its spelling. The width the source
names bounds the text one value of that type can hold, so the bound holds even at
the most negative signed value and for the two fixed bool literals, and it claims
no loop in the caller. A named or multiple result, a generic declaration, a value
receiver, a receiver over an alias, a float, a complex or a non-scalar type, a
wrong, computed or non-literal base, a foreign, indexed or shadowed operand, an
arbitrary method or call, a qualifier bound to another path or shadowed by a local
declaration, and a name a checker diagnostic reaches, directly or through the
declaration it derives, stay outside. The bound is conditional on the standard
signature and cost of the package this analysis does not load, on the call
completing and materializing its result, on a non-nil receiver in the method form,
and on no unchecked file shadowing the predeclared names the source spells.

**Closing results at `9d1b9e6`.** The runs repeat the pinned groups 1 to 3 with the
[M16 method](#m16--usability-on-real-projects) from a fresh binary built offline from
this revision; no timing was rerun and the held-out group 4 is not used.

| Group | Established | Conditional | Unknown | Bounded statements | Space: additional / output | Gains over M10 `e004d9b` | New conditional over M19 `a4232f9` |
| --- | ---: | ---: | ---: | --- | ---: | --- | ---: |
| 1 | 63 | 91 | 1,540 | 1,817 of 14,370 | 1 / 1 | 3 and 114 | 0 |
| 2 | 55 | 4 | 417 | 910 of 3,268 | 6 / 6 | 2 and 69 | 0 |
| 3 | 117 | 30 | 1,198 | 1,369 of 8,096 | 10 / 10 | 3 and 314 | 12 |

Every pair repeated its stdout, stderr and exit status byte for byte, and groups 1
and 2 are byte-identical to the M19 report, so every verdict, diagnostic, statement
header and space record there is unchanged. Pairing each group 3 `check` finding by
file, declaration and line and each `explain` entry by position confines the whole
diff to twelve declarations, with nothing lost and nothing regressed. All twelve are
`pflag` `String` methods — the nine that hand `FormatInt` or `FormatUint` the plain
radix `10` and the three that take no base, `Itoa` at `count.go:28` and `int.go:23`
and `FormatBool` at `bool.go:30` — each a whole-declaration conditional Θ(1) over its
documented assumptions, measured separately from the unchanged established counts;
the gains over M10 are cumulative across the intervening milestones, not produced
solely by M20. No statement bound was lost, group 1's single over-budget declaration
is unchanged, and the constant budget passes no group — the outcomes match M19, group
1 `needs_improvement` and groups 2 and 3 `inconclusive` — so there is no false budget
pass; group 2 gained nothing because the screened `strconv` candidates bind
`internal/strconv` or hand a computed base. The CLI boundary runs and the LF and
CRLF annotation round-trip confirmed each supported and near-miss shape, the accepted
import alias, the ambiguous double import and byte-exact strip. The goal of at least
10 newly conditional declarations is met at 12, so M20 is complete.

#### M21 — Empty struct returns beside the predeclared false

- [x] Extend the failed statement fallback beside the variable return to one
  `return T{}, false`, where the empty literal names one plain package-level defined
  struct and the innermost function, method or closure declares two unnamed results,
  the first of that type and the second the predeclared `bool`. Record the scope,
  the measured goal and the exclusions here first.
- [x] Repeat the pinned measurements, confirm the goal below and check the closing
  numbers off here.

**Before changing the rule.** The gap is a text screen of the pinned group 1 to 3
reports at M20 `932ccf8`: 1,817, 910 and 1,369 bounded four-space statement headers,
against unknown four-space statement headers whose source line reads `return
IDENT{}, false`, the identifier spelled in letters and underscores and the literal
empty. The heuristic resolved no names, no signatures and no result types, and it
counted headers rather than statements: 661, 0 and 2 such headers. Named examples
from the screen, each read against the pinned GoBigO tree at `28de361`, are
`composeHexFormat` at `internal/analysis/hex_format.go:142`, one of 426 `return
classification{}, false` headers, `binarySearchFacts` at
`internal/analysis/binary_search.go:25`, one of 38 `return SearchCases{}, false`
headers, and `amortizedFacts` at `internal/analysis/amortized.go:155`, one of 11
`return Amortized{}, false` headers. Each is one refusal arm of a declaration the
rules do not bound as a whole, so the return keeps an unknown of its own. No
measurement was repeated here.

The goal, set before any rule change, is at least 400 newly bounded headers across
pinned groups 1 to 3, over the recorded M20 counts of 1,817, 910 and 1,369 bounded
statement headers, with no statement, declaration or storage record lost in any
group and no whole declaration changing verdict. The held-out group 4 is not used.

**Compatibility limits.** The extension adds conditional time claims and no storage,
allocation, safety, defer, frequency, caller or per-expression claim, and no change
to the fallbacks before it, the whole-declaration rules, the memo, the composition
of an enclosing bound or the budget policy. Only one empty, unkeyed literal and the
predeclared `false`, each written directly, qualify, handed to the two unnamed
results of the innermost function, method or closure whose first result is one and
the same plain package-level, non-generic defined struct the checker resolved for
the literal and whose second is the predeclared `bool` spelled as a plain identifier
the checker resolved to the universe object. The bound writes the zero value of one
fixed type and copies one boolean, a fixed number of fixed-size words at the size
this program has: it evaluates no field, follows no reference a field holds and
charges no element. It reads the zero value's layout too, so every field the zero
writes is a resolved fixed-width scalar, string or descriptor, a nested by-value
struct is read into its own fields and a pointer, slice, map, channel or interface
field stops at its fixed-size descriptor or pointer. The runtime writes that
descriptor or pointer and never follows the value the field references, and the
analyzer never follows that value either, but it reads a descriptor's component
types and refuses a component the checker could not resolve. It stays conditional
on no unchecked file shadowing the predeclared `false` or the predeclared type
`bool`, and only that `bool` half has an active-set settlement, so the statement
never becomes established. A populated literal, a called element, a named result, a first result
written as an alias or another defined type, a second result that is an alias or a
defined bool, a rebound `false`, a type declared inside a function — one declared
inside a generic function included — a struct spec the checker reported a problem
inside, a declaration derived from such a name, an unresolved import, a field the
checker could not resolve — an invalid component an unloaded import leaves behind —
a field of a shape the rules never size, a nested field naming a broken type or a
generic instantiation and a diagnostic the checker places inside the statement stay
unknown. A statement bound never promotes the declaration it sits in.

**Closing results at `607bebe`.** The runs repeat the pinned groups 1 to 3 with the
[M16 method](#m16--usability-on-real-projects) from a fresh binary built offline from
this revision; no timing was rerun and the held-out group 4 is not used.

| Group | Established | Conditional | Unknown | Bounded statements | Space: additional / output | Gains over M10 `e004d9b` | New bounded over M20 `932ccf8` |
| --- | ---: | ---: | ---: | --- | ---: | --- | ---: |
| 1 | 63 | 91 | 1,540 | 2,350 of 14,370 | 1 / 1 | 3 and 647 | 533 |
| 2 | 55 | 4 | 417 | 910 of 3,268 | 6 / 6 | 2 and 69 | 0 |
| 3 | 117 | 30 | 1,198 | 1,369 of 8,096 | 10 / 10 | 3 and 314 | 0 |

Every pair repeated its stdout, stderr and exit status byte for byte, and every
`check` report with the group 2 and 3 `explain` reports is byte-identical to M20.
Pairing the group 1 statement records by file, line and column confines the whole
diff to 533 records over 54 files, every one `unknown` to a conditional Θ(1). Each
of the 533 carries the reasons above and one conditional assumption, that no other
file of the package shadows the predeclared `false`; its `bool` half is settled in
all 533 by the active-set reason, so only the file mode of the supported fixture,
not these records, states both shadow assumptions as conditional. No previously
supported bound was lost or changed: no bound value or storage record changed and
no declaration changed verdict, as the byte-identical `check` JSON confirms for a
statement bound that never promotes its declaration. The goal of at least 400 newly
bounded headers is met at 533, all in group 1, where 128 of
the 661 screened headers stay unknown — the spot-checked ones hold a pointer field
over the `go/types` import this analysis does not load. Groups 2 and 3 gained nothing.
Group 1's single over-budget declaration is unchanged, the constant budget passes no
group and the outcomes match M20, so there is no false budget pass. The CLI runs
confirmed the supported shape in its free function, method and closure forms, the
rebound `false`, local type, defined bool, aliased result, populated literal and
unresolved-field near misses, and the package-level shadow of `false` that file mode
leaves conditional and package mode refuses; file mode states both shadow assumptions
as conditional, package mode settles the `bool` half against the checked active set.
Insert, repeated refresh and byte-exact strip round-tripped in LF and CRLF. The goal
is met, so M21 is complete.

#### M22 — One-hop forwarding of a seeded byte scan

- [x] Extend the one-hop forwarding rule to a declaration whose whole body is one return
  of one direct call handing a constant seed and its own `[]byte` parameter to a byte
  scan the rules already proved complete over that second parameter, so the caller
  states that scan's **Θ(1 + n)** over its own parameter. Record the scope, the measured
  goal and the exclusions here first.
- [x] Repeat the pinned measurements, confirm the goal below and check the closing
  numbers off here.

**Before changing the rule.** The gap is the pinned group 1 `check --package` report at
M21 `c57603b`, where `hashLine` at `internal/preview/diff.go:510` is one of that
revision's 1,631 inconclusive declarations, 1,540 of them unknown, while the helper it
forwards to, `foldHash` at `internal/preview/diff.go:524`, is an established **Θ(1 + n)**
over `n = len(line)` and group 1's single over-budget declaration. `hashLine` is the whole
of one return of one direct call, `foldHash(fnvOffset, line)`, over an untyped constant
seed and the caller's own parameter, and no admitted shape reads two arguments, a `uint64`
seed or a `[]byte` slice, so the call keeps the ordinary unknown of a call to a declared
non-leaf.
`hashRun` at `internal/preview/diff.go:514` holds the same helper behind a reslice of
its own and stays outside this rule. No measurement was repeated here.

The goal, set before any rule change, is at least one newly established declaration in
pinned group 1, 63 to 64, being `hashLine` itself at an established **Θ(1 + n)** over
`n = len(line)`, over the recorded M21 counts of 63, 55 and 117 established and 91, 4
and 30 conditional declarations, with no lost bound, no lost violation and no false
budget pass in any group. Establishing `hashLine` also names one further genuinely
over-budget declaration in group 1 beside `foldHash`, so that group's over count rises
from 1 to 2 on a real linear declaration rather than on a weaker claim. The held-out
group 4 is not used.

**Compatibility limits.** The extension adds established time claims for one caller
shape: its declaration, its return statement and the forwarded call expression each state
that scan's bound in the caller's own dimension. It adds no second hop, and no storage,
allocation, safety, defer, frequency or seed-value claim, and no change to the statement
fallbacks, the whole-declaration rules before it, the composition of an enclosing bound
or the budget policy. The helper has to be a non-generic free function of one predeclared
`uint64` seed and one plainly spelled `[]byte` slice with one unnamed predeclared
`uint64` result, whose single range over that second parameter the rules already proved a
complete established traversal. The caller has to be a non-generic free function of one
named plain `[]byte` parameter with one unnamed predeclared `uint64` result whose whole
body is that one return. The seed has to be one integer literal, or one package constant of a
single name and a single value whose own declaration writes that integer literal directly, behind
no type or behind a plainly spelled predeclared `uint64`; the example's untyped `fnvOffset`
qualifies. A conditional or unproved helper, a variable, a call, a computed or overflowing seed, a
named constant whose own declaration writes no integer literal, however sound every name it reads
happens to be, a changed or derived slice, a second scanned argument, a variadic or generic
signature, a method, an alias, a named result, a second hop, a recursion and a declaration the
checker reported a problem in each stay unknown. Such a named constant may hold exactly the value
a literal-written one holds, so the gate reads the declaration's provenance and then still demands
the checker's own exact `uint64` value. The one-parameter `[]int` scans keep their own gates, and
one hop only: a call to the newly bounded caller keeps its own unknown.

**Closing results at `01f8d8f`.** The runs repeat the pinned groups 1 to 3 with the
[M16 method](#m16--usability-on-real-projects) from a fresh binary built offline from
this revision; no timing was rerun and the held-out group 4 is not used. Every pair
repeated its stdout, stderr and exit status byte for byte. The group 2 and 3 `check` and
`explain` reports are byte-identical to M21; both group 1 reports changed.

| Group | Established | Conditional | Unknown | Bounded statements | Space: additional / output | Gains over M10 `e004d9b` | New established over M21 `607bebe` |
| --- | ---: | ---: | ---: | --- | ---: | --- | ---: |
| 1 | 64 | 91 | 1,539 | 2,351 of 14,370 | 1 / 1 | 4 and 648 | 1 |
| 2 | 55 | 4 | 417 | 910 of 3,268 | 6 / 6 | 2 and 69 | 0 |
| 3 | 117 | 30 | 1,198 | 1,369 of 8,096 | 10 / 10 | 3 and 314 | 0 |

The whole change from M21 is `hashLine` at `internal/preview/diff.go:510`, which moves
from unknown to established **Θ(1 + n)** over `n = len(line)`, together with its return
statement and call expression. Group 1's `check --package` run exits 2 with 2 over-budget
and 1,630 inconclusive declarations: `hashLine` joins `foldHash` as a genuinely
over-budget linear declaration, so the over count rises from 1 to 2 as the goal
predicted. Pairing the group 1 records by file, name and line confines the whole diff to
that one declaration and its two inner records, so no previously supported bound was
lost: no declaration, statement or storage record disappeared, no bound value changed
and no declaration changed verdict other than `hashLine`, whose return statement moves
from unknown to the same Θ(1 + n). Group 1 gained one bounded statement, rising from
2,350 to 2,351 of 14,370. Groups 2 and 3 exit 3 with unchanged counts and unchanged
reports. The gains over M10 are cumulative across the intervening milestones, not
produced solely by M22. The comparison baseline is the M21 run at its implementation
commit `607bebe`; the M21 milestone tip `c57603b` added documentation only. The goal of
at least one newly established declaration in group 1 is met at 1.

The CLI verification confirmed the supported shape in package mode with an untyped
constant seed, a `uint64` constant seed and a multiline fixture, and confirmed that a
derived constant seed leaves its caller unknown. In the `a-supported`, `b-uint64-conv`,
`c-derived-const` and `e-multiline` fixtures read as single files, the caller stays
unknown as well. Each of those fixtures keeps its caller and helper in a separate file,
and the file-mode reports leave every caller unknown because the cost of a call belongs
to a callee this analysis does not read; the same fixtures read in package mode type the
two files together, and `a-supported`, `b-uint64-conv` and `e-multiline` then resolve
the sibling helpers and bound their callers. `c-derived-const` stays unknown in both
modes, for the reason above. The first three are source selection and not the shape, as
the [rule section](analysis/functions.md#a-byte-scan-forwarded-behind-a-constant-seed)
records. The `d-int-scan` fixture is a separate case and not a near miss of this rule:
its `SumInts` helper is an indexed loop the rules bound only as a conditional
**Θ(1 + n)**, so its `SumWrapper` caller stays unknown because the
[simple `[]int` scan forwarding](analysis/functions.md#returning-the-result-of-a-slice-scan)
needs an established traversal in the helper. Insert, repeated refresh and byte-exact
strip round-tripped on the multiline fixture. The goal is met, so M22 is complete.

#### M23 — The cost of one control transfer

- [x] Extend the failed statement fallback beside the empty struct return to one direct
  unlabeled `break` or `continue` whose nearest target is an ordinary `for` statement
  or a range the checker resolved to a built-in type, so the transfer states **Θ(1)**
  per execution on its own. Record the scope, the measured goal and the exclusions
  here first.
- [x] Repeat the pinned measurements, confirm the goal below and check the closing
  numbers off here.

**Before changing the rule.** The gap is a text screen of the pinned group 1 to 3
reports at M22 `230e581`: 2,351, 910 and 1,369 bounded four-space statement headers,
against unknown four-space statement headers whose source line reads `break` or
`continue` and nothing else. Joining those headers to the source at their own line and
column, 132, 32 and 59 headers read `continue` and 13, 30 and 33 read `break`: 299
candidates in all. These are text matches only. The screen excludes trailing comments
and does not resolve targets. For example, Go 1.27.4 `src/bytes/bytes.go` had an
unbounded `break` at line 45 in `explode` and a `continue` at line 259 in `IndexAny`;
both carry the transfer's bound at `3094e3f`.

The goal, set before any rule change, is at least 130 newly bounded statement headers
across pinned groups 1 to 3, with gains in at least two of the three groups, over the
recorded M22 counts of 2,351, 910 and 1,369, and with no statement, declaration or
storage record lost, no bound value changed and no whole declaration changing verdict
in any group. The held-out group 4 is not used.

**Compatibility limits.** The extension adds established time claims for one statement
shape and nothing else. It writes no memo entry and changes no composition, no control
flow, no whole-declaration rule, no budget policy, no CLI contract, no report schema
and no mode. Only one direct `break` or `continue` with no label qualifies, whose
nearest enclosing statement of the right kind is an ordinary `for`, or a range the
checker resolved to a slice, an array, a pointer to an array, a string, a map, a
receive-capable channel or an integer. Go itself picks the target: a `break` stops at
the nearest `for`, range, `switch`, type `switch` or `select`, and the last three stay
unknown; a `continue` reaches past a `switch` and a `select`. The walk stops at the
innermost enclosing function or closure, and a range that fails the built-in check is
refused rather than skipped in favour of an outer loop. A range over a function is
refused because leaving an iterator can resume work and run its own cleanup. A shape
the checker recovered is not by itself one the language accepts, so the range
expression must be a value rather than a type name written where a value belongs, and
neither its header nor its own name may carry a checker problem. The header is every
token the statement writes before its body, so a problem on its `:=` refuses the
transfer too, and the name is read on the type the source wrote rather than on what
unaliasing leaves, so a duplicate alias keeps its first declaration's shape and is
still refused. A send-only channel, one iteration variable too many and a name
declared twice each stay unknown. Labeled transfers, `goto`, `fallthrough`, a range
over a type parameter, an invalid type and one this selection did not resolve, and a
transfer the checker reported a problem in each stay unknown, including a transfer
outside any loop. The bound covers the transfer alone: it performs no loop post,
condition or iteration step of its own, runs no iterator work and does none of the
work the loop skips, and says nothing about what the loop runs after the transfer. It
also claims nothing about how often the statement is reached, the cost of the enclosing
declaration, loop termination, bounds or safety, deferred work, storage, allocation or
the caller. A statement bound never promotes the loop or the declaration it sits in.

**Closing results at `3094e3f`.** The runs repeat the pinned groups 1 to 3 with the
[M16 method](#m16--usability-on-real-projects) from a fresh binary built offline from
this revision; no timing was rerun and the held-out group 4 is not used. Every pair
repeated its stdout, stderr and exit status byte for byte. All three `check` reports and
every stderr stream are byte-identical to M22, so no declaration changed verdict and
group 1 still exits 2 with `hashLine` and `foldHash` over the constant budget; all three
`explain` reports changed.

| Group | Established | Conditional | Unknown | Bounded statements | Space: additional / output | Gains over M10 `e004d9b` | Newly bounded over M22 `230e581` |
| --- | ---: | ---: | ---: | --- | ---: | --- | ---: |
| 1 | 64 | 91 | 1,539 | 2,426 of 14,370 | 1 / 1 | 4 and 723 | 75 |
| 2 | 55 | 4 | 417 | 971 of 3,268 | 6 / 6 | 2 and 130 | 61 |
| 3 | 117 | 30 | 1,198 | 1,455 of 8,096 | 10 / 10 | 3 and 400 | 86 |

The 222 newly bounded headers are the whole change. Each `explain` diff alters only
statement headers that already existed at identical file, line and column, from
unknown to established **Θ(1)**; read back at their own line and column, 154 read
`continue` and 68 read `break`. Of the screen's 299 single-token candidates 219 now
carry the bound, and three further headers whose lines carry trailing source text
complete the 222. No previously supported bound was lost, and storage records and
budget verdicts are unchanged in every group. The goal of at least 130 newly bounded
headers with gains in at least two of the three groups is exceeded at 222 with gains
across all three, so M23 is complete. The CLI verification confirmed that an ordinary
loop's direct `break` or `continue` is locally bounded, while a `break` at a `switch`
or `select` and a transfer out of a range over a function stay unknown; a repeated
annotation refresh changed nothing and strip restored the original bytes.

#### M24 — Remaining unknown declarations

- [x] Repeat the [pinned measurements](#measurement-baseline) for groups 1 to 3.
  Reconcile the current results with [M23](#m23--the-cost-of-one-control-transfer)
  and audited M10. At M23, 236 of 3,515 declarations had established time bounds,
  125 had conditional bounds and 3,154 were unknown. Explain any differences by group.
- [x] Group unknown declarations by their first reported obstacle. Inspect the source
  for other missing proofs on the same paths. Rank the families in M25 to M29 by how
  many whole declarations each could resolve. Record representative files, names
  and lines, remaining obstacles and cases that must stay unknown. Keep group 4
  independent for M30.

**Measurements at `767ce51`.** The runs follow the [reconciling two revisions](development.md#reconcile-two-revisions)
method: at clean `767ce51`, `bash tools/measure/measure.sh BASE 767ce51` ran separately
with BASE `39c4bcd` (M23) and `e004d9b` (audited M10) under Go 1.27.4 on Darwin arm64,
each command repeated identically within each revision. Group 1 stays pinned at
`28de361`; groups 2 and 3 use the current local sources, whose fingerprints match in
both comparisons, though their equivalence to the recorded M10 sources is assumed.
Group 4 is untouched and no timing was rerun. Against M23, all six commands produced
byte-identical stdout and stderr with the same exit statuses, so nothing moved there.
Against audited M10, `check` exits moved from `3`/`3`/`3` to `2`/`3`/`3` — group 1 still
exits `2` with `foldHash` and `hashLine` over the constant budget — leaving 7 declarations
newly within and 2 newly over budget, and every `explain` run exits `0`.

| Group | Declarations | Established | Conditional | Unknown | Bounded statements | Declarations with storage | Gains over M10 `e004d9b` (established, conditional, statements, storage rows) |
| --- | ---: | ---: | ---: | ---: | --- | ---: | --- |
| 1 | 1,694 | 64 | 91 | 1,539 | 2,426 of 14,370 | 1 | +4, +0, +723, +3 |
| 2 | 476 | 55 | 4 | 417 | 971 of 3,268 | 6 | +2, +0, +130, +3 |
| 3 | 1,345 | 117 | 30 | 1,198 | 1,455 of 8,096 | 10 | +3, +12, +400, +0 |
| All | 3,515 | 236 | 125 | 3,154 | 4,852 of 25,734 | 17 | +9, +12, +1,253, +6 |

No group lost evidence. The 6 new storage rows are the additional, output and cumulative
rows of one declaration each in groups 1 and 2.

**Item 2, obstacle ranking at `767ce51`, with no rule changed.** Each unknown finding was
grouped by its first reported obstacle: the reason after `constant-time function:` up to
the first semicolon, matched by prefix with identifier names ignored and `the declared ...`
kept distinct from a leading single variable. A finding that carries no such marker falls
to the remainder. Group 4 was not opened.

| First reported obstacle | Group 1 | Group 2 | Group 3 | Total |
| --- | ---: | ---: | ---: | ---: |
| `<name>` holds storage that is not fixed-width, one name | 577 | 39 | 367 | 983 |
| GoBigO combines branch costs | 439 | 106 | 155 | 700 |
| `call through <name>` | 54 | 59 | 410 | 523 |
| `[the ]call to <name> is not a supported operation` | 77 | 78 | 84 | 239 |
| the total cost of this range | 48 | 4 | 24 | 76 |
| the analysis could not prove this loop | 14 | 31 | 17 | 62 |
| All other first obstacles and findings without the marker | 330 | 100 | 141 | 571 |
| Total unknown | 1,539 | 417 | 1,198 | 3,154 |

**Ranked shortlist of whole-declaration candidates.** For groups 1 to 3, the same package-mode
check and explain commands were run separately with the analyzer at `767ce51` to inspect
findings alongside the pinned sources. Each case carries several proof obligations.
The shortlist is a bounded inspection, not a rate over the population, and it claims no gain.

1. **M29, six.** `fmt.Sprintf` returns taking a single primitive argument: `escaped`
   (`internal/report/report.go:157`), one byte in fixed hexadecimal, and the pflag
   `toString` methods in `float32_slice.go:64`, `float64_slice.go:58`, `int32_slice.go:64`,
   `int64_slice.go:58` and `uint_slice.go:61`, each with a fixed `%f` or `%d`. Each needs
   the operation's identity under the existing import limits and a conditional cost model.
   Arbitrary formatters stay out, including `duration_slice.go:58`, which formats a
   `time.Duration` with `%s`.
2. **M25, four.** `terminatorAt` (`internal/annotate/place.go:730`) nests byte checks and
   returns a literal or an existing string, so a per-statement return bound does not
   compose across it; `Len16`, `Len32` and `Len64` (`math/bits/bits.go:315`, `:324`,
   `:337`) guard on a fixed-width value and store a scalar before a common return. Each
   needs every guard, exit and fallback, and unresolved calls stay out.
3. **M28, three.** `trimLeftByte` (`strings/strings.go:1010`), `trimRightByte`
   (`strings/strings.go:1055`) and `trimRightByte` (`bytes/bytes.go:1078`) shrink by one
   matching byte and need termination, reslicing and the descriptor return, distinguishing
   an immediate mismatch from a full traversal. `trimLeftByte` (`bytes/bytes.go:1023`)
   carries an extra nil guard outside this shortlist.
4. **M26, two.** `(*bytes.Reader).Reset` (`bytes/reader.go:156`) and
   `(*strings.Reader).Reset` (`strings/reader.go:152`) store a fixed literal through a
   pointer, leaving both the literal cost and the store unknown, and the record must be
   accounted as a descriptor rather than copied contents.
5. **M27, two.** `LeadingZeros8` (`math/bits/bits.go:28`) is arithmetic over the `Len8`
   call at `:310`, established Θ(1) in the same run, and the `tomlBaseType` `String`
   method (`type_toml.go:26`) calls `typeString` at `:25`, conditional in the run. Each
   needs its identity resolved and its condition propagated; `LeadingZeros16` (`:31`) stays
   blocked by `Len16`.

#### M25 — Branches and early returns

- [x] Extend [guarded returns](analysis/branches.md) for a measured family where
  individual returns already have bounds. Account for each condition, work before
  the branch and every reachable exit, including the fallback.
- [x] Count whole functions and methods gaining bounds. Check a chain of guards,
  a costlier fallback and an unresolved call on one path. Preserve independent
  statement bounds when a path still prevents a whole-declaration result.

**Starting observation at `d8ed896`, with no rule changed.** The analyzer at
`d8ed896` is the one measured at M24 `767ce51`, so the group 1 counts below are
read at the pinned `28de361` sources without a new run: 64 established, 91
conditional and 1,539 unknown declarations. The first rule of this milestone
targets the second ranked family of the [M24 shortlist](#m24--remaining-unknown-declarations):
`terminatorAt` (`internal/annotate/place.go:730`) reports `unknown` for the whole
declaration although every condition and every return in it already carries a
local bound. The body is a guard returning an existing string, a second guard
holding an inner byte test that returns once beside the unconditional return that
follows it, and a final return of that same string, so no current rule reads the
nested shape.

The goal for the first rule is at least one additional **established** whole
declaration Θ(1) in group 1, moving 64 to 65 or more, with every bound the
pinned sources already carry preserved. Its input sizes are `len(data)` in bytes,
`len(dominant)` and a fixed-width `offset`; the source fixes how many byte reads
and comparisons the chain can make and traverses neither input, and every return
copies one fixed-size descriptor. The proof promises no bounds safety for either
index. Excluded from this rule: an inner mutation or a second level of nesting,
arbitrary control flow inside a guarded body, an inner initializer or `else`
block, and any path whose cost the rules do not already prove. The rule landed as
[a guard holding one inner test](analysis/branches.md#a-guard-holding-one-inner-test).

**The second rule of this milestone, recorded at `1b38013` before the rule
changed.** The same shortlist family also names `Len16`, `Len32` and `Len64`
(`math/bits/bits.go:315`, `:324`, `:337`). All three still report `unknown` for the
whole declaration at `d8ed896`, with the reason the analyzer gives when it does not
recognize the enclosing branch context, although each guard condition, each store
and the closing return already carry a local bound. Each body is one to three
consecutive guards that shift a fixed-width parameter and store into the named
result, then one return that reads both and converts one element of a table.

The goal for the second rule is three additional **established** whole-declaration
Θ(1) bounds in group 2, moving 55 to 58 or more, with no bound the pinned sources
already carry lost. Its input size is the fixed-width parameter alone: the source
fixes how many guards the chain can test and how many values each one stores, and
the body traverses no input and reads one element of a source-fixed-size table.
The proof promises no bounds safety for that index, no value for the shifts and
stores, and no storage record.

Termination holds because the body holds no loop, no recursion and no call the
rules cannot bound: every path runs the guards in source order and reaches the one
return.

Excluded from the second rule: a receiver, a second parameter or result, a
generic, variadic, unnamed or blank parameter or result name, a non-scalar type on
either side, a guard with an initializer or an `else` block, an empty guard body,
any statement beside a single `=`, `>>=` or `+=` store, a target that is neither of
the two named variables, a nested statement, a statement between guards, a body
with no guard, and any condition, store or return the rules do not already prove
constant per evaluation. The rule landed as [a guard chain that accumulates a
scalar](analysis/branches.md#a-guard-chain-that-accumulates-a-scalar).

**Measurements at `4574425`.** The runs follow the
[reconciling two revisions](development.md#reconcile-two-revisions) method: at
clean `4574425`, `bash tools/measure/measure.sh BASE 4574425` ran separately with
BASE `d8ed896` (M24) and `e004d9b` (audited M10) under Go 1.27.4 on Darwin arm64,
each command repeated identically within each revision. Groups 1 to 3 use the same
pinned targets as M24, and the equivalence of the local group 2 and 3 sources to
the recorded M10 sources is assumed, as at M24. Group 4 is untouched and no timing
was rerun. `check` exits `2`/`3`/`3` — group 1 exits `2` with `foldHash` and
`hashLine` over the constant budget, as at M24 — and every `explain` run exits `0`.

| Group | Declarations | Established | Conditional | Unknown | Bounded statements | Declarations with storage | Gains over M10 `e004d9b` (established, conditional, statements, storage rows) |
| --- | ---: | ---: | ---: | ---: | --- | ---: | --- |
| 1 | 1,694 | 65 | 91 | 1,538 | 2,426 of 14,370 | 1 | +5, +0, +723, +3 |
| 2 | 476 | 58 | 4 | 414 | 971 of 3,268 | 6 | +5, +0, +130, +3 |
| 3 | 1,345 | 117 | 30 | 1,198 | 1,455 of 8,096 | 10 | +3, +12, +400, +0 |
| All | 3,515 | 240 | 125 | 3,150 | 4,852 of 25,734 | 17 | +13, +12, +1,253, +6 |

Against M24, exactly four declarations moved, each from `unknown` to an
**established** whole-declaration Θ(1) bound and from inconclusive to within in
the budget check: `terminatorAt` in group 1 and `Len16`, `Len32` and `Len64` in
group 2. No statement header, storage row or exit status changed against M24, and
group 3 was byte-identical. No group lost evidence against either baseline. Both
goals are met: group 1 moved from 64 to 65 established whole declarations and
group 2 from 55 to 58, with no bound lost.

The CLI verification confirmed the proof boundary. The real `math/bits` `Len16`,
`Len32` and `Len64` are established in a complete package, while `bits.go` alone
stays `unknown` for all three because the conversion table sits in a sibling
file. The nested-guard and shared-return examples are established; a costlier
concatenation fallback and an unresolved call on one path stay `unknown`. A
repeated annotation refresh changed nothing and strip restored the original bytes
on the combined fixture.

#### M26 — Initializers and logical storage

- [x] Extend [value initialization](analysis/values.md) for a measured family of
  string or slice values. Distinguish copying a descriptor from constructing or
  copying its contents. State which input length governs the work.
- [x] Check empty values, aliases and shared backing storage. Count time gains
  separately from [peak working storage, output and cumulative allocation](analysis/storage.md).
  Leave any measure that depends on an uncertain lifetime unknown.

**The first rule of this milestone, recorded before the rule changed.** At M25
`e4c4c30`, group 2 stands at 58 established, 4 conditional and 414 unknown
whole declarations with 971 of 3,268 statements bounded. Under Go 1.27.4,
`(*bytes.Reader).Reset` (`bytes/reader.go:156`) and `(*strings.Reader).Reset`
(`strings/reader.go:152`) each report `unknown` for the whole declaration and
for the single assignment in it: the body is one positional struct literal
stored through the pointer receiver, a shape no rule reads today. The goal for
the first rule is two additional **established** whole-declaration Θ(1) bounds
in group 2 — these two methods — and the same two assignment statements
bounded, with no bound the pinned sources already carry lost. Its input size is
`len(b)` or `len(s)` in bytes: the source fixes how many fields the struct has
and how many stores the assignment performs, the first field holds one
fixed-size descriptor whatever length or capacity it names, and every other
field is a fixed-width scalar written from a literal, so no bound depends on
the input length, including the empty input and shared storage.

**What this rule excludes.** Keyed and empty literals, another assignment
target, blank fields and a blank method name, a first element that is not the
parameter itself, conversions, boxed values, calls, computed expressions,
defined slice types, a second parameter, a declared result and any statement
beside the assignment all stay outside it, as does a generic receiver. So does
any name the broken-type index reaches, whether the declaration spells it or one
of the receiver's fields does; a sound reset beside such a name keeps its own
proof rather than inheriting a veto over the package. Nothing here changes a
constructor, a space measure, a CLI contract or a measurement, and no bound the
pinned sources already carry is given up. The rule landed as [resetting a whole receiver
through a pointer](analysis/values.md#resetting-a-whole-receiver-through-a-pointer).

**A correctness finding of this milestone, recorded before the fix.** At M26
`5ab41cd` the struct constructors read the types the checker recovered, and
the broken-name index the reset rule above already keeps was consulted only
where the empty-slice projection admitted one, and there only over the names
the declaration itself spells. A package that declares one alias twice still
leaves go/types holding a usable type for that name, so a check of one fixture
— a duplicated `Bad`, a `Thru` derived from it and a duplicated `Alias` —
showed ten whole-declaration bounds the source cannot support: eight
conditional, `Param`, `Param2`, `Field`, `Lit`, `Result`, `Keyed`, `ZeroP` and
the nil-guarded `Wrap`, and two established, `Zero` and `ByVal`. Each reads a
name the checker rejected as a parameter, a result, the literal's own spelling
or one field of the constructed struct, and a field's faulty name marks no
struct broken, so the recovered layout did not show its own names were sound.
The nil-guarded `Guard` of the same fixture already reported `unknown` before
the fix: an empty literal leaves the constructor rule on its own.

The goal is that all ten report `unknown` on that fixture — the two established
bounds move from an individual `within` verdict to inconclusive, the eight
conditional ones stay inconclusive as they already were against any budget, and
the whole package stays inconclusive before and after the fix — that no refused
return passes a cost the constructor no longer claims and that no space measure
appears, while the three sound constructors of the same fixture keep the bounds
they carry: `Valid` and `Other` conditional and `Good` established. The fix
reuses the existing broken-name index and its propagation, the way the reset
rule does, and refuses no healthy unrelated work: the index stays empty unless
a diagnostic reaches a type name, so a valid pinned source loses no bound.

**The second rule of this milestone, recorded before the rule changed.** At
M25 `e4c4c30` the pinned sources carry two more of these constructors with a
conditional Θ(1) time and no space: `bytes.NewReader` (`bytes/reader.go:159`)
and `strings.NewReader` (`strings/reader.go:156`), each returning one
positional literal — `&Reader{b, 0, -1}` for the byte reader and
`&Reader{s, 0, -1}` for the string reader — whose first field holds the
parameter descriptor and every other field a fixed-width scalar literal, and
group 2 stands at 6 declarations with storage. The goal for this rule is at
least two more group 2 declarations carrying the declaration-only Θ(1)
additional and output storage measures, with no cumulative measure and no time,
budget or proof loss: the conditional time bound, the reset rule, callers,
verdicts and the `gobigo.check/v1` contracts stay as they are. Its input size
is `len(b)` or `len(s)` in bytes: the type fixes the struct, the literal stores
one fixed-size descriptor whatever length or capacity it names and one
fixed-width scalar per remaining field, so no measure depends on the input
length, including the empty input and shared storage.

**What this rule excludes.** A keyed or empty literal, a method, a blank
function name, a generic function, a second parameter, a parameter that is not
the predeclared `string` or an unnamed byte slice under a true alias, a
remaining field that is not a fixed-width scalar written from a numeric or
signed integer literal, and every conversion, computed expression, boxed value,
copy and arbitrary pointer, as does any name a checker diagnostic reached. The
record claims no cumulative allocation, total, stack, lifetime, retention,
escape or heap measure, and a near miss of the shape states no storage figure.
The rule landed as [declaration storage for a paired positional descriptor
constructor](analysis/storage.md#declaration-storage-for-a-paired-positional-descriptor-constructor).

**Measurements at `9ddea66`.** The runs follow the
[reconciling two revisions](development.md#reconcile-two-revisions) method: at
clean `9ddea66`, `bash tools/measure/measure.sh BASE 9ddea66` ran separately
with BASE `e4c4c30` (M25) and `e004d9b` (audited M10) under Go 1.27.4 on Darwin
arm64, each command repeated identically within each revision. Groups 1 to 3 use
the same pinned targets as M24 and M25, and the equivalence of the local group 2
and 3 sources to the recorded M10 sources is assumed, as at M24 and M25. Group 4
is untouched and no timing was rerun. `check` exits `2`/`3`/`3` — group 1 exits
`2` with `foldHash` and `hashLine` over the constant budget, as at M24 and M25
— and every `explain` run exits `0`.

| Group | Declarations | Established | Conditional | Unknown | Bounded statements | Declarations with storage | Gains over M10 `e004d9b` (established, conditional, statements, storage rows) |
| --- | ---: | ---: | ---: | ---: | --- | ---: | --- |
| 1 | 1,694 | 65 | 91 | 1,538 | 2,426 of 14,370 | 1 | +5, +0, +723, +3 |
| 2 | 476 | 60 | 4 | 412 | 973 of 3,268 | 8 | +7, +0, +132, +7 |
| 3 | 1,345 | 117 | 30 | 1,198 | 1,455 of 8,096 | 10 | +3, +12, +400, +0 |
| All | 3,515 | 242 | 125 | 3,148 | 4,854 of 25,734 | 19 | +15, +12, +1,255, +10 |

Storage rows break down per group as additional, output and cumulative: group 1
one declaration with all three, group 2 eight declarations with the additional
and output measures and one declaration with a cumulative measure, group 3 ten
declarations with the additional and output measures and no cumulative measure.

Against M25, only group 2 moved, by exactly the four declarations both rules
target: the two `Reset` methods from `unknown` to an **established** whole
declaration Θ(1) with their two assignment statements bounded, and the two
`NewReader` constructors gaining the declaration-only additional and output
storage measures while keeping their conditional time and their inconclusive
budget verdicts. Group 2 therefore carries 2 more established declarations, 2
more bounded statements and 4 more storage rows, and groups 1 and 3 were
byte-identical. No group lost evidence against either baseline. Both goals are
met: group 2 moved from 58 to 60 established whole declarations and from 6 to 8
declarations with storage, the two newly covered `NewReader` constructors each
with the additional and output measure and no cumulative one, while of all 8 one
older declaration does carry a cumulative measure as the breakdown above
records, and no bound the pinned sources already carry was given up.

The malformed fixture confirmed the correction. All ten unsupported bounds are
gone at `2ae24ce`, `Guard` stays `unknown`, the healthy constructors of that
fixture keep the bounds they carry — `Valid` and `Other` conditional and `Good`
established — and by `9ddea66` `Valid` and `Other` each carry the two storage
measures while `Good` carries none. A repeated annotation refresh changed
nothing and strip restored the original bytes on the private constructor and
reset controls.

#### M27 — Function and method calls

- [x] Extend [direct calls](analysis/functions.md#calls-with-a-known-cost) where a
  local helper has a proved bound but its caller remains unknown. Resolve the callee
  and receiver by Go object identity, account for argument evaluation and repeated
  calls, and express the result in the caller's input sizes.
- [x] Compare file and package analysis. Change the callee and check the unchanged
  caller's budget verdict. Test shadowing, ambiguous dispatch and a cycle without
  a termination proof. Count caller gains separately from callee gains.

**The direct method wrapper rule, recorded before it changed.** At M26 `f5a3295`
group 3 stands at 117 established, 30 conditional and 1198 unknown whole
declarations. BurntSushi toml v1.6.0 `type_toml.go:26` reports `unknown` for the
whole declaration of `(tomlBaseType).String`, which returns `btype.typeString()`,
while `(tomlBaseType).typeString` at `:25` is a conditional Θ(1) direct string
conversion of its own receiver. The goal is one or more newly conditional
whole-callers in group 3 with no callee change and no pinned loss.

The rule admits exactly one shape: a method whose entire body is one direct
`return r.other()`, over a named nonblank receiver the declaration itself spells
as one local non-generic defined string value type, with zero parameters and one
unnamed predeclared `string` result on both sides, where `other` is a distinct
method the checker resolved by object identity, declared over that same type and
which itself satisfies the direct string conversion proof. The two receivers need
not share a name. Excluded are an implicit pointer receiver, promotion, an
interface, an alias on either side, an ambiguous name or dynamic dispatch, a
function value, a blank method name, a method the source declares twice, any other
call, a chained wrapper, a cycle, a rejected type and a malformed declaration. One
verified conversion terminates the chain, and the fixed descriptor passes and
return hold for every receiver length including the empty one, so the rule claims
no traversal and no storage. No budget is certified. The rule landed as
[forwarding to a conversion method](analysis/functions.md#forwarding-to-a-conversion-method).

**The first rule of this milestone, recorded before the rule changed.** At M26
`f5a3295` group 2 stands at 60 established, 4 conditional and 412 unknown whole
declarations. Under Go 1.27.4 the four `math/bits` leading-zero wrappers
(`bits.go:28`, `:31`, `:34` and `:37`) report `unknown` for the whole declaration
even though the four `Len` calls they make are proved: `Len8` (`bits.go:310`)
predates the guard-chain family and returns `int(len8tab[x])` in one return the
ordinary rules already bound, and `Len16`, `Len32` and `Len64` (`bits.go:315`,
`:324` and `:337`) each accumulate a scalar through the [M25 guard
chain](#m25--branches-and-early-returns) and return `n + int(len8tab[uint8(x)])`,
reading one element of the constant string table `len8tab` the package declares
in a sibling file. `LeadingZeros8` is one subtraction, `return 8 - Len8(x)`, and
the other three wrappers subtract a call to a `Len` the same way. The unsigned
word transform rule already reads a call of a proved declaration whose body is
not a scalar leaf, but no `Len` is a transform: each result is `int`, not the
parameter's own unsigned type, and each body reads a table, which word work
excludes. So each wrapper reports the refusal a non-leaf callee gets.

The goal for this rule is four additional **established** whole-declaration Θ(1)
bounds in group 2 — these four wrappers, over a complete directory — moving 60
to 64 or more, with every bound the pinned sources already carry preserved. Its
input size is the fixed-width parameter alone: the source fixes how many guards
the callee tests and how many values each one stores, the callee reads one
element of a source-fixed-size table and performs nothing else the rules do not
already charge a constant to, and the caller adds one subtraction, so no bound
depends on the input length, including the zero input. Termination holds because
the callee's body holds no loop and no call this rule admits. The proof promises
no bounds safety for the table index, no value for the shifts, the stores or the
subtraction, and no storage record. The corpus measurement behind the goal belongs
to the milestone record and is not claimed here.

**What this rule excludes.** A method and every receiver, a second parameter, a
generic, variadic, unnamed or blank parameter, a parameter or result outside the
fixed-width scalar subset, and a result the checker did not resolve all stay out.
So does a body that is neither one return nor the M25 guard chain: a loop, a
nested statement, a branch beside the guards, a statement between guards, an
initializer or an `else` block, and any work the ordinary rules do not already
charge a constant per evaluation to. Every call the helper holds must be one the
checker verified as a fixed-width scalar conversion, which is what keeps a cycle
and a dynamic dispatch out of the rule; any other call refuses the proof. An
index anywhere in the body refuses it when its subject is not a constant string
the checker resolved without a diagnostic — a variable, a field, a computed
string, an array or slice the source does not fix as a constant — as does a
constant the body names elsewhere, an offset or a guard condition, that a
checker diagnostic reached, and a return that reads no element of a constant
string refuses it too. The call then states the source's own upper count: the
number of index expressions the helper's body writes.

At the call site the one gate every supported call shares still applies: a
matching arity, no ellipsis, no multi-value argument, and each actual carrying an
established constant cost, which a repeated call in one fixed expression pays
again per invocation. An actual resting on a name the checker rejected refuses
the call, and so does a helper the checker reported a problem in or one that
spells a rejected type name. The conversion assumptions the callee's own bound
carries stay with the call and are discharged only by an intact active directory,
never silently upgraded. Nothing here changes a storage measure, a CLI contract,
an annotation or a callee's own bound, and no method extends the rule yet. The
rule landed as [one call, one constant-table
read](analysis/functions.md#one-call-one-constant-table-read).

**A correctness finding of this milestone, recorded before the fix.** At M27
`a6d43c4` the broken-constant index was consulted only by the fixed-count
readers and the table-read, word-transform and seeded-scan rules; the ordinary
scalar and constant-string leaves still vouched for constants the checker
rejected. A duplicate `table` and `off` declaration still leaves go/types
holding a usable object and value for each name, and `check --package --json
--max-time=constant` on a one-file synthetic package showed all eleven whole
declarations established within. Seven rest on a rejected object: `Bad` and
`Direct` read `table`, `Derived` the `tab2` derived from it, `Offset` indexes
through `off`, `Fault` guards on it, `Plus` adds the `inc` derived from it, and
`Forward` calls `Plus`. `Bad`, `Offset` and `Fault` reproduce at declaration
level on M26 `f5a3295` too: the table-call refusal protects the new caller rule
but not the declaration itself.

The goal is that those seven report unknown or inconclusive on that fixture and
the four healthy ones — `Good`, `Okay`, the shadowing `Shadow` and its caller
`CallShadow` — keep the established within verdict they carry, the package
staying inconclusive before and after the fix. The fix reuses the existing
broken-constant index, keyed by checker object with its derivations already
closed over, and refuses only those objects where a leaf reads a constant's
value — the fixed string operand, the scalar constant leaf and the scalar leaf
operand walk. No new index and no broad veto: the resolved-type versus
known-value distinction an unloaded import needs, valid constants, aliases,
shadowing locals and unrelated scalars all stay as they are.

**Measurements at `ea53d23`.** The runs follow the
[reconciling two revisions](development.md#reconcile-two-revisions) method: at
clean `ea53d23`, `bash tools/measure/measure.sh BASE ea53d23` ran separately with
BASE `f5a3295` (M26) and `e004d9b` (audited M10) under Go 1.27.4 on Darwin arm64,
each command repeated identically within each revision. Groups 1 to 3 use the same
pinned targets as M24, and the equivalence of the local group 2 and 3 sources to
the recorded M10 sources is assumed, as at M24 to M26. Group 4 is untouched and no
timing was rerun. `check` exits `2`/`3`/`3` — group 1 exits `2` with `foldHash`
and `hashLine` over the constant budget, as at M24 to M26 — and every `explain`
run exits `0`.

| Group | Established | Conditional | Unknown | Bounded statements | Declarations with storage | Gains over M10 `e004d9b` (established, conditional, statements, storage rows) |
| --- | ---: | ---: | ---: | --- | ---: | --- |
| 1 | 65 | 91 | 1,538 | 2,426 of 14,370 | 1 | +5, +0, +723, +3 |
| 2 | 64 | 4 | 408 | 977 of 3,268 | 8 | +11, +0, +136, +7 |
| 3 | 117 | 31 | 1,197 | 1,456 of 8,096 | 10 | +3, +13, +401, +0 |
| All | 246 | 126 | 3,143 | 4,859 of 25,734 | 19 | +19, +13, +1,260, +10 |

Against M26, group 2 moved by exactly the four declarations the first rule
targets: `LeadingZeros8`, `LeadingZeros16`, `LeadingZeros32` and `LeadingZeros64`
went from `unknown` to an **established** whole-declaration Θ(1) over a complete
directory, with their four return statements bounded. Group 3 gained one
**conditional** whole-declaration Θ(1) for `(tomlBaseType).String` and its
conditional return, its budget verdict still inconclusive. Group 1 did not move.
No callee's own bound and no storage measure changed, and no group lost evidence
against either baseline. Both goals are met: group 2 moved from 60 to 64
established whole declarations, and group 3 carries one newly conditional
whole caller with no callee change and no pinned loss.

The malformed fixture confirmed the correction. All seven unsupported individual
`within` verdicts are gone at `14062ca` — `Bad`, `Direct`, `Derived`, `Offset`,
`Fault`, `Plus` and `Forward` — while `Good`, `Okay`, the shadowing `Shadow` and
its caller `CallShadow` keep the established `within` verdict they carry, the
package stays inconclusive with `check` exiting `3` before and after the fix, and
the same verdicts hold with the fixture spread over several files.

A private split-file control fixed the caller rule's limits. Repeated `Read` calls
in one fixed expression leave the caller `unknown` on its own and `within` budget
over a complete directory, and changing only the helper to a recursion leaves that
unchanged caller `unknown` and the package inconclusive at exit `3`. Duplicated
methods, cycles, interfaces and aliases stay outside the method forwarding rule. A
repeated annotation refresh changed nothing and strip restored the original bytes
on the private controls.

#### M28 — Loop bodies and collection traversals

- [x] Extend [traversal analysis](analysis/loops.md) where a missing body or loop
  bound prevents a whole-function result. State the collection size, prove
  termination and distinguish work per visit from work over the traversal.
- [x] Check an empty collection, a complete traversal and a path that skips work
  or exits early. A local bound for `break` or `continue` gives no execution count.
  Report gains for enclosing declarations separately from gains inside the loop.

**The rule, recorded before it changed.** At M27 `d904ede`
group 2 stands at 64 established, 4 conditional and 408 unknown whole declarations
with 977 of 3,268 bounded statements. Under Go 1.27.4 three short standard-library
loops report `unknown` for the whole declaration although their final return is
already Θ(1): `trimLeftByte` (`strings/strings.go:1010`, `(s string, c byte) string`),
`trimRightByte` (`strings/strings.go:1055`, `(s string, c byte) string`) and
`trimRightByte` (`bytes/bytes.go:1078`, `(s []byte, c byte) []byte`). Each body is
one loop guarded by the built-in length and one byte comparison at a fixed end, one
reslice update that drops exactly one matching byte, and the final return of the
same object.

The goal for this rule is three new declaration case pairs — best Θ(1) for an empty
or immediately mismatched input, worst Θ(1 + n) over `n = len(s)` initial bytes —
and three newly bounded per-execution updates, one per declaration, counted
separately, with no bound and no evidence the pinned sources already carry lost.
Neither the declaration nor its loop gains a single bound, and no budget is
certified. Termination holds because the guard reads the length before any byte
and each successful iteration decreases the length by exactly one, so `k` matches
take `k` updates and `k + 1` guard checks, and the guard protects both endpoints.

Excluded from this rule: `trimLeftByte` (`bytes/bytes.go:1023`), whose extra nil
guard falls outside the shape, and a method, a generic, a variadic, an unnamed or
blank parameter, a named or type-mismatched result, an aliased or non-plain type,
an extra statement, a loop initializer or post, a length read that is not the
built-in `len` of the same parameter in every occurrence, a comparison at another
index or against another key, a guard and update that do not drop the same end, a
reslice with a third index, a nonprogressing update and a declaration the checker
diagnosed. The rule landed as [trimming one byte at a fixed
end](analysis/search.md#trimming-one-byte-at-a-fixed-end).

**Measurements at `fc2d61b`.** The runs follow the
[reconciling two revisions](development.md#reconcile-two-revisions) method: at
clean `fc2d61b`, `bash tools/measure/measure.sh BASE fc2d61b` ran separately with
BASE `d904ede` (M27) and `e004d9b` (audited M10) under Go 1.27.4 on Darwin arm64,
each command repeated identically within each revision. Groups 1 to 3 use the same
pinned targets as M24, and the equivalence of the local group 2 and 3 sources to
the recorded M10 sources is assumed, as at M24 to M27. Group 4 is untouched and no
timing was rerun. `check` exits `2`/`3`/`3` — group 1 exits `2` with `foldHash`
and `hashLine` over the constant budget, as at M24 to M27 — and every `explain`
run exits `0`.

| Group | Established | Conditional | Unknown (including no single bound) | Bounded statements | Declarations with storage | Gains over M10 `e004d9b` (established, conditional, statements, storage rows) |
| --- | ---: | ---: | ---: | --- | ---: | --- |
| 1 | 65 | 91 | 1,538 | 2,426 of 14,370 | 1 | +5, +0, +723, +3 |
| 2 | 64 | 4 | 408 | 980 of 3,268 | 8 | +11, +0, +139, +7 |
| 3 | 117 | 31 | 1,197 | 1,456 of 8,096 | 10 | +3, +13, +401, +0 |
| All | 246 | 126 | 3,143 | 4,862 of 25,734 | 19 | +19, +13, +1,263, +10 |

Against M27 only group 2 moves. All three named targets gain the two conditional
case bounds for the declaration — best Θ(1) and worst Θ(1 + n) per invocation —
and their reslice update is newly established per execution over a complete
directory, adding the three bounded statements; the trailing reads stay conditional
on the built-in `len` when the declaration is read in isolation. The comparison
names the movement `unknown` to `no single bound` against both baselines: the
declaration states two cases and no loop-wide single bound, so none of the three
counts as a new single declaration bound and each budget verdict stays inconclusive.
Declaration totals by certainty and storage measures were unchanged from M27. The
table shows the gains over M10 across all three groups. No evidence was lost
against either.

The controls confirm the rule holds its shape. The byte slice's `trimLeftByte`
with its extra nil guard, a comparison at the wrong end and a blank function name
each stay outside it. On a private fixture a repeated annotation refresh changed
nothing and strip restored the original bytes with a comment present and mixed
line endings. Both goals are met: the collection size, the two per-invocation cases
and the termination argument are stated for the three loops, and the gains inside
the loops are reported without claiming a single bound for any of the three
declarations.

#### M29 — Standard library operations

- [x] Select a recurring library call from the M24 findings. Identify the imported
  operation, state its cost model and assumptions, and include argument and result
  costs in the caller's bound.
- [x] Test a renamed import, a shadowed package name and an argument outside the
  model. Count established and conditional caller gains separately. Verify that
  a conditional model alone cannot certify a budget pass.

**Goal, recorded before any code change.** At M28 `83e8d64` group 1 stands at 91
conditional and group 3 at 31 conditional whole declarations. The first M29 rule
models one direct `fmt.Sprintf` return over one predeclared fixed-width primitive:
a non-generic named free function or method with one named nonblank parameter of
the exact predeclared type `int32`, `int64`, `uint`, `float32`, `float64` or
`byte`, one unnamed predeclared `string` result, and a body of exactly one return
of one direct `fmt.Sprintf` whose format literal decodes to exactly `%d` for the
three integer types, `%f` for the two floats, or `\x%02x` for `byte`. The method
form adds one named unused pointer receiver to a locally defined non-generic
struct that the body never reads and never dereferences. The declaration, its
sole return and the call each state an independent conditional Θ(1), assuming the
standard behavior of the unloaded `fmt` import, bounded processing for the fixed
primitive and format including boxing of the one argument, successful
materialization, and no shadowing of the predeclared names the source spells.

The [M24 shortlist](#m24--remaining-unknown-declarations) names six callers:
`escaped` (`internal/report/report.go:157`), one `byte` in fixed hexadecimal, and
the pflag `v1.0.10` `toString` methods in `float32_slice.go:64`,
`float64_slice.go:58`, `int32_slice.go:64`, `int64_slice.go:58` and
`uint_slice.go:61`, each with a fixed `%d` or `%f`. The goal is at least six new
conditional callers, no new established declaration and no lost evidence.

Excluded from this rule: `duration_slice.go:58`, which formats a `time.Duration`
with `%s`; a format parser, other verbs, and any text, flag, width or precision
beyond the exact literal the rule admits; a conversion of the argument, aliases,
defined or named types, custom formatters, methods that read the receiver,
shadowed, unresolved or checker-rejected bindings, ambiguous or foreign
qualifiers, generic or variadic declarations, named or multiple results, blank
names and any extra work. The rule landed as [formatting one primitive with
fmt.Sprintf](analysis/functions.md#formatting-one-primitive-with-fmtsprintf).

**Measurements at `2885e40`.** The runs follow the
[reconciling two revisions](development.md#reconcile-two-revisions) method: at
clean `2885e40`, `bash tools/measure/measure.sh BASE 2885e40` ran separately with
BASE `83e8d64` (M28) and `e004d9b` (audited M10) under Go 1.27.4 on Darwin arm64,
each command repeated identically within each revision. Groups 1 to 3 use the same
pinned targets as M24, and the equivalence of the local group 2 and 3 sources to
the recorded M10 sources is assumed, as at M24 to M28. Group 4 is untouched and no
timing was rerun. `check` exits `2`/`3`/`3` — group 1 exits `2` with `foldHash`
and `hashLine` over the constant budget, as at M24 to M28 — and every `explain`
run exits `0`.

| Group | Established | Conditional | Unknown (including no single bound) | Bounded statements | Declarations with storage | Gains over M10 `e004d9b` (established, conditional, statements, storage rows) |
| --- | ---: | ---: | ---: | --- | ---: | --- |
| 1 | 65 | 92 | 1,537 | 2,427 of 14,370 | 1 | +5, +1, +724, +3 |
| 2 | 64 | 4 | 408 | 980 of 3,268 | 8 | +11, +0, +139, +7 |
| 3 | 117 | 36 | 1,192 | 1,461 of 8,096 | 10 | +3, +18, +406, +0 |
| All | 246 | 132 | 3,137 | 4,868 of 25,734 | 19 | +19, +19, +1,269, +10 |

Against M28, six declarations move from `unknown` to a conditional
whole-declaration Θ(1) and their six sole returns become newly bounded, one in
group 1 and five in group 3: `escaped` and the five pflag `toString` methods the
shortlist names. Group 2 does not move. No declaration gains an established bound,
no storage measure changes and no budget verdict changes, and each of the six stays
inconclusive on its own budget because a conditional bound alone cannot certify a
pass. The table shows the gains over M10 across all three groups. No evidence was
lost against either baseline.

The controls confirm the rule holds its shape. A renamed `fmt` import still
resolves the qualifier, while a qualifier bound to another name or path stays
outside it. So does a defined type with a custom formatter, a method name the
receiver type declares twice over, and an argument that is not the parameter
itself by the checker's own object. `duration_slice.go:58`, which formats a
`time.Duration` with `%s`, stays outside the rule as well. On a private fixture a
repeated annotation refresh changed nothing and strip restored the original bytes.

Both goals are met. The imported operation, its assumptions and the argument and
result costs are stated in the caller's bound. The renamed import, the shadowed
qualifier and the arguments outside the model were checked, established and
conditional gains are counted separately at zero and six, and no conditional model
certified a budget pass.

#### M30 — Usability on real projects

- [x] Repeat the [M16 review](#m16--usability-on-real-projects) on groups 1 to 3
  and report group 4 separately. If group 4 guided rule development, retain it for
  comparison and pin a fresh independent sample. Compare declaration, statement
  and storage evidence, runtime, peak memory, report size and repeatability.
- [x] From a clean checkout, explain an unfamiliar function, identify a missing
  proof, refresh and remove annotations byte for byte, and distinguish a proved
  regression from a lost proof with `compare --protect-proven`.
- [x] Record which workflows improved, where results still mislead or fall short,
  and whether further analysis work is warranted. Identify the findings to
  investigate in M31.

**Method and inputs.** The review repeats the [M16 review](#m16--usability-on-real-projects)
and follows [reconciling two revisions](development.md#reconcile-two-revisions). Clean
entry `ac95423` carried the guidance atop M29 `116ebf0`, and presentation fix
`ed49225` followed it. Offline binaries came from clean `git archive` exports at
`e004d9b`, `116ebf0`, `ac95423` and `ed49225`, built with `go build -trimpath`
under Go 1.27.4 on Darwin arm64. The entry and M29 binaries were byte-identical.
Only GoBigO was built. No analyzed project was built or run, and no import was loaded.

`bash tools/measure/measure.sh BASE CANDIDATE` ran on groups 1 to 3 for each pair
of the two baselines and the two candidates, and it records no timing. The driver
runs each revision and command twice per group and requires the two runs to agree,
so every capture holds identical stdout, stderr and exit status. Group 1 used the
`28de361` export with its recorded relative patterns. Groups 2 and 3 used the
absolute paths the baseline records, from a working directory outside every target
tree. SHA-256 fingerprints of targeted `.go` inputs were stable around the runs.
The driver assumes historical equivalence for local groups 2 and 3 only, and this
review assumes group 4's equivalence as well.

A separate timing series repeats the final version against both baselines with the
M16 method and includes group 4, which the driver holds out. Each group and
command received two timing passes. Each pass ran one warmup and three timed runs
into files, and the second pass reversed revision order. For each revision, group
and command, all eight runs had identical stdout, stderr and exit status. The
timed commands are `gobigo check --package --json --max-time=constant` and
`gobigo explain --package` over each group's targets. `--package` selects a
directory's active non-test files and checks them together, instead of judging each
selected file alone. Group 4 showed no indication that it guided rule development
since M16. Its initial reports were captured before any edits, and it was never
used to tune results.

**Pinned evidence.** File selection, exclusions, import counts and type-gap files
matched the [M16 record](#m16--usability-on-real-projects). Counting follows the
[measurement baseline](#measurement-baseline), with declarations from `check` JSON
and statements and storage from exactly four-space `explain` headers and rows.

| Group | Declarations | Established | Conditional | Unknown single | Bounded statements | Declarations with storage | Gains over M10 `e004d9b` (established, conditional, statements, storage rows) | Change vs M29 |
| --- | ---: | ---: | ---: | ---: | --- | ---: | --- | --- |
| 1 | 1,694 | 65 | 92 | 1,537 | 2,427 of 14,370 | 1 | +5, +1, +724, +3 | none |
| 2 | 476 | 64 | 4 | 408 | 980 of 3,268 | 8 | +11, +0, +139, +7 | none |
| 3 | 1,345 | 117 | 36 | 1,192 | 1,461 of 8,096 | 10 | +3, +18, +406, +0 | none |
| 1 to 3 | 3,515 | 246 | 132 | 3,137 | 4,868 of 25,734 | 19 | +19, +19, +1,269, +10 | none |

The [M29 table](#m29--standard-library-operations) applies exactly to groups 1 to 3.
Across the pinned declarations, 7.0 per cent are established, 10.8 per cent
established or conditional and 89.2 per cent unknown single. The cumulative
statement gains over M10 divide into 645 established and 624 conditional statements.
The cumulative storage gain covers four more declarations, with 4 additional, 4
output and 2 cumulative measures. Seventeen results became newly within budget, two
newly over it, and three new case pairs remain unknown as a single bound. No
evidence was lost in any population against either baseline, and no group gained
anything over M29.

`check` exits 2 on group 1, reporting 63 within, 2 over and 1,629 inconclusive
findings, and exits 3 on the other groups. M10 exits 3 everywhere. Every `explain`
run exits 0. Final reports and exits equal entry and M29 across all four groups.

**Independent group 4.** Group 4 is the M16 sample, a small purposive set on one
platform. The initial `ac95423` run reports 25 established and 1 conditional of 304
declarations, 8.6 per cent established or conditional, 278 unknown and 279
inconclusive findings. The final run preserves those declaration counts, and its
`check` report is byte-identical even to M10. Bounded statements rise from M10's
743 to 930 of 3,788, with matched file, line and column, 186 newly established and
1 newly conditional statement. The 5 declarations with storage keep one additional
and one output measure each, with no cumulative measure. No evidence is lost.

The initial `ac95423` first pass for group 4 records `check` at 28.9 ms, 26.09 MiB
and 157,016 B, and `explain` at 48.1 ms, 26.38 MiB and 1,588,372 B.

| Group | Command | M10 | M29 | `ed49225` | stdout bytes, M10 → M29 = final |
| --- | --- | --- | --- | --- | --- |
| 1 | `check` | 117.7 / 125.08 | 121.0 / 121.31 | 119.8 / 118.25 | 980075→984232 |
| 1 | `explain` | 204.9 / 132.81 | 210.3 / 126.31 | 204.8 / 135.94 | 7263230→8001124 |
| 2 | `check` | 36.7 / 21.31 | 37.6 / 21.42 | 36.8 / 21.70 | 237362→239874 |
| 2 | `explain` | 57.2 / 22.61 | 57.8 / 20.55 | 56.7 / 22.70 | 1630942→1719376 |
| 3 | `check` | 63.0 / 36.81 | 64.7 / 39.12 | 64.9 / 38.14 | 693283→729290 |
| 3 | `explain` | 104.4 / 36.12 | 109.0 / 38.66 | 109.3 / 40.67 | 3381338→3672023 |
| 4 | `check` | 28.1 / 26.12 | 28.5 / 26.41 | 28.7 / 26.08 | 157016→157016 |
| 4 | `explain` | 47.6 / 25.75 | 48.7 / 25.69 | 47.8 / 26.09 | 1482654→1588372 |

The table is the first pass of that final series. Each timing cell gives the median
wall time in milliseconds of three timed runs and the maximum child peak RSS
across all four runs, reported per child in bytes on Darwin and converted here to
MiB. stdout bytes are counted on Darwin. The table records cost and report size
without claiming a speed trend. The largest absolute pass-to-pass shift across
these 24 combinations is 4.5 ms and 17.04 MiB using displayed numbers. Report size
grows with evidence. Group 1 explain grows from 7,263,230 to 8,001,124 bytes, and
group 4 explain grows from 1,482,654 to 1,588,372 bytes. The group 1 report size
motivates narrowing to a single file in the rehearsal below.

**Clean-checkout rehearsal.** The [report navigation query](cli.md#finding-a-declaration-in-a-large-report)
located `hashLine` in the 134,028-line group 1 `explain` report. The follow-up
`explain --package internal/preview/diff.go` at `28de361` shows that line 510
forwards a descriptor and constant seed to `foldHash` at line 524. That callee makes
one fixed-width update per byte over a finite range, with setup even when empty.
`hashLine` and `foldHash` are both Θ(1+n), where n is `len(line)`, over a constant
budget, and their traversal is the same, so the counts must not be added. `hashRun`
at line 514 remains unknown, and the total over varying line lengths is unproved
despite bounded local steps.

Default `check` on `internal/preview` evaluates 100 declarations, reports type gaps
in 7 files and finds no over-budget declaration, exiting 3. Package mode evaluates
33 declarations, reports no type gap, finds 2 over-budget declarations and exits 2.
Both runs used `--max-time=constant`. Default mode includes test files and judges
each file alone. Package mode checks the directory's active non-test files
together, and that joint view is what proves `foldHash`.

In group 2, `strings.trimLeftByte` at line 1,010 states conditional best Θ(1) and
worst Θ(1+n) under an unshadowed `len`, because one byte is removed per matching
step, where n is `len(s)` in bytes, while its single bound remains unknown.
`bytes.Clone` at line 1,391 has unknown time but conditional Θ(1) additional
storage, Θ(n) output storage and conditional Θ(n) cumulative allocation counting
the same copied bytes, where n counts the slice in bytes, under built-in behavior
and a representable successful copy. It makes no heap claim. In group 3, the pflag
`float32_slice.go:64` `toString` uses `%f` on a fixed primitive and remains
inconclusive under the conditional Θ(1) formatting model, while
`duration_slice.go:58` uses `%s` on `time.Duration` and remains unknown.

Educational `annotate --dry-run` planned the change before write. Applying it,
refreshing twice and stripping on disposable LF and CRLF copies of pinned `diff.go`
restored comments and original bytes, and repeated refresh was identical. File mode
leaves `hashLine` unknown. The diagnostic listing exposed a presentation defect.
Listing 2,193 owned positions buried notices. `ed49225` emits inclusive ranges
while preserving positions, verified by expansion, with unchanged preview and
generated bytes and unchanged malformed or near-miss diagnostics. On the LF `diff.go`
copy, refresh stderr fell from 326 to 97 lines and strip lines fell from 282 to 53.
The change is scoped to the diagnostic renderer.

On the same binary and same file/name fixture, declaration `Cost` changed from a
constant return to a full slice sum. `check` moved from exit 0 to 2, plain
`compare` and `compare --protect-proven` both exited 2, and 1 of 1 baseline proof
was retained. Replacing it with a call to a new unproved map helper moved `check`
from exit 0 to 3, both compares exited 3, and the protected compare marked 1 proof
lost. On an unchanged group 1 self-comparison, plain `compare` exited 3 and
protected exited 0 despite 1,629 incomplete findings and 2 existing violations.
Comparing M10 with entry on unchanged group 1 reports 2 new violations. The
compare reads saved verdicts, so attributing those violations to stronger detection
requires holding the binary fixed across source changes and the source fixed across
analyzer changes.

**Findings and M31 scope.** The M24 first-obstacle method bins each of the 3,137
unknowns by its first reported obstacle, so the bins are disjoint while the
underlying causes can coexist and no gain is promised. The bins record 983
single-name non-fixed-width storage, 696 enclosing branch or loop and 516 reasons
beginning with `call through`, including 145 for `VarP` in group 3. Inspect
groups 1 to 3 for cases with only one remaining blocker before choosing a rule.
Group 4 stays independent and separately records 67 enclosing branch or loop and
65 single-name storage. The sampled workflows show analytic gaps and
presentation shortfalls. No false budget pass or unsafe annotation write was
observed. The recommendation is
focused review and advisory use, with further scoped work selected from groups 1 to
3. No candidate is designated and the proposed reference thresholds are not adopted.

The acceptance set was met.

The M30 findings give M31 these concrete checks.

- Verify the package proofs of `hashLine` and `foldHash` over the constant budget,
  the absence of double counting and the absence of a false budget pass. Verify
  that the total across varying line lengths, which includes the unknown `hashRun`,
  remains unproved. File mode leaves `hashLine` unknown.
- Verify the `strings.trimLeftByte` best and worst cases under shadowed and
  unshadowed `len`, and the `bytes.Clone` conditional storage boundaries, including
  the absence of heap claims.
- Verify that the pflag `%f` conditional formatting model remains inconclusive and
  that `%s` on `time.Duration` remains unknown.
- Verify that compact owned-range diagnostics preserve positions, preview bytes,
  generated bytes, malformed and near-miss diagnostics, and LF and CRLF round trips.
- Verify that `compare --protect-proven` reports retained proofs against lost
  proofs from the saved verdicts only. Attribute a difference by holding the
  binary fixed across source changes and the source fixed across analyzer
  changes.

#### M31 — Correctness and regression review

- [x] Independently review the new rules together. Trace input sizes, assumptions
  and termination through callers, branches and loops. Reproduce any incorrect
  bound, false budget pass or lost evidence and add a regression test for each fix.
- [x] Verify deterministic `gobigo.check/v1` reports, exit codes and violation
  precedence alongside inconclusive results. Check repeated annotation refresh
  and byte-exact removal, including CRLF input and existing user comments.
- [x] Repeat affected comparisons after corrections. Record the reviewed revision,
  QA and coverage results, explained losses and unresolved blockers here. Use the
  M30 findings and this review to recommend the next scope.

The review ran against production revision `d4043d0` with the test-only commit
`3f46a68` on top. It targeted the checklist above and set no coverage target. The
method and the pinned corpora come from the
[M30 record](#m30--usability-on-real-projects).

**Fixes.** Four corrections landed, each with a regression test.

`65f6510` closes alternating dependencies in the broken-name closure. Its fixture
spreads the chain over three files. A types file declares `type A = int`, then a
second `type A = string`, then `type B = A`. A constants file declares
`const K = B(3)` and `const J = K + 1`. A caller file has `Read` returning `J`,
`Total` looping to `J` and `Good` returning 1. At the M30 record commit `1033652`
both `Read` and `Total` were falsely within budget, in both physical orders, the
types file sorting before its readers as `a_types.go` or after them as
`z_types.go`. M31 reports both inconclusive in both orders. `Good` stays within,
and the control that drops the duplicate declaration stays within too. Both
revisions exit 3 on the type gap, so those incorrect verdicts never became a
global pass.

`5201218` requires a unique receiver and method slot before a scalar call is
proved, pointer and alias duplicates included. `ac3ac4d` rejects scalar widths
resting on rejected types, including locals, a nested conversion, a leaf, `v++`
and space. `d4043d0` withholds scalar reads and writes through exact duplicate
variable and field identities, including inferred copies, while independent
fields, a sibling right-hand side and shadows keep their time.

**Verified probes.** The five checks the M30 record lists for M31 all repeat with
the same results.

- The package proofs of `hashLine` and `foldHash` hold. The hash pair shares one
  traversal and sums nothing, so no count doubles.
- `strings.trimLeftByte` states its conditional best and worst cases under an
  unshadowed `len`. Both cases withdraw once a sibling shadows `len`. `bytes.Clone`
  states conditional space only for the guarded fresh copy. An aliased destination
  and a nonempty seed are unsupported.
- The pflag formatting models hold. `%f` stays conditional and `%s` on
  `time.Duration` stays unknown.
- The compact owned-range diagnostics cover the expanded 2,193 positions. Preview
  and generated bytes are byte-exact, and malformed and near-miss diagnostics are
  unchanged. LF and CRLF refresh twice and strip exactly.
- The `compare --protect-proven` exits and proof retention repeat.

New probes prove the full slice `Sum` and direct forwarding linear in `len(a)`.
`Id(Sum(a))` stays unknown, and mutual calls stay unknown.

Halving a signed `n/2` toward a `== 0` base is logarithmic, because the value
reaches zero in logarithmically many steps. A signed `n >> 1` is unknown, because
it can stick at -1. The record keeps the two shapes apart. Doubling is logarithmic
under `p <= n/2` and unknown under `p <= n`, and a `break` never proves the full
range.

A scratch that copies a fresh `m`-element buffer on each of `n` rounds states
conditional peak additional space `Θ(1 + min(1, n)·m)` and cumulative allocation
`Θ(n·m)`. Reusing one buffer states `Θ(1 + m)` and `Θ(m)` in the same notation.
Retaining the buffers keeps the record unknown. A parse error or a bad skip exits
1 with no JSON. A selection whose inputs are all excluded exits 3 from `check`, and
a partial loop violation exits 2. No CLI contract changed.

**QA and coverage.** `make qa` passed, `make build` succeeded and `make test-cover`
reported 94.3 per cent overall and 94.6 per cent for the analysis package. The
advisory `make complexity-check` printed `check`'s status 3, which states that no
budget was applied and every inventoried declaration is inconclusive. It is
neither a pass nor a violation.

**Measurement.** The official `tools/measure` driver ran from the M30 record
commit `1033652` and, against the audited M10 baseline, from `e004d9b` to `d4043d0`
for groups 1 to 3, plus the separate M30 timing procedure on all four groups under
Go 1.27.4 on darwin arm64 with the pinned `28de361` and recorded inputs.
Fingerprints matched M30, each pass ran one warmup and three measured runs, the
second pass reversed the binary order, and 192 executions were stable within each
revision for every group and command.

Groups 1 to 3 hold 3,515 declarations, 246 established, 132 conditional and 3,137
unknown. Against M10 that is +19 established, +19 conditional, +1,269 bounded
statements and +10 storage rows, with no evidence lost. `check` exits 2 on group
1, with `hashLine` and `foldHash` over budget despite 1,629 inconclusive findings
and `hashRun` unknown, and exits 3 on groups 2 and 3.

Group 4 stays separate. It holds 25 established, 1 conditional and 278 unknown of
304 declarations, and bounds 930 of 3,788 statements. That is +187 over M10 and
5 declarations with storage, with no evidence lost. Its `check` run exits 3. Group
4 remains the M16 and M30 purposive holdout, replayed only after the production
fixes, never used during development, and not a fresh blind sample.

The M30 `check` JSON and `explain` stdout, stderr and exit codes are byte-identical
to M31 in every group, so those counts are M30's counts and there are no gains or
losses against M30.

The first-pass timing table follows, as M10 / M30 / M31 tuples. Each cell gives
median wall time in milliseconds over the three timed runs and maximum child peak
RSS in MiB across all four runs of the first pass.

| Group | Command | M10 | M30 | M31 |
| --- | --- | --- | --- | --- |
| 1 | `check` | 118.8 / 125.78 | 119.0 / 114.75 | 121.0 / 123.67 |
| 1 | `explain` | 201.9 / 117.55 | 217.0 / 126.83 | 211.6 / 123.30 |
| 2 | `check` | 36.8 / 21.19 | 37.8 / 21.19 | 36.9 / 21.47 |
| 2 | `explain` | 55.6 / 20.56 | 57.6 / 22.38 | 57.6 / 22.72 |
| 3 | `check` | 63.5 / 36.33 | 64.7 / 38.38 | 64.8 / 38.95 |
| 3 | `explain` | 105.0 / 36.36 | 108.5 / 38.70 | 115.9 / 38.89 |
| 4 | `check` | 28.5 / 26.14 | 29.4 / 26.47 | 29.0 / 26.39 |
| 4 | `explain` | 46.3 / 25.69 | 48.2 / 25.88 | 48.3 / 26.86 |

The group 3 `explain` second pass recorded 109.2 ms for M30 and 108.9 ms for M31.
The table records cost without claiming a trend.

**Readiness.** No remaining blocker was observed in the audited paths, but a finite
audit is no universal guarantee. Imports stay unloaded, one platform is measured
and 89.2 per cent of the pinned declarations are still unknown. The recommendation
stays focused review and advisory use. Broad release is deferred to the owner, and
this record makes no release decision. No candidate, date or publication is
designated.

The next scope draws on groups 1 to 3 only. The M30 first-obstacle reasons were
reconfirmed — 983 storage, 696 enclosing branch or loop and 516 `call through` —
which are not gains. All 983 storage reasons carry further semicolon-separated
detail, so no single blocker may be assumed and no gain is implied by the counts.
Three items follow in priority order.

1. Investigate general direct forwarding to an already bounded same-package method,
   preserving identity, receiver, arguments, termination and assumptions. In pflag
   the `Parsed` wrapper at `flag.go:1257` stays unknown beside the established
   method at `:1232`. A synthetic control that replaces ONLY the method call
   `CommandLine.Parsed()` with its body's field read `CommandLine.parsed` moves the
   wrapper from unknown to established, which locates the cause in the call rather
   than in the method. The `Arg` wrapper at `:825` stays unknown while its method at
   `:816` is conditional, so that control preserves its assumptions instead.
2. Isolate storage and branch candidates whose other costs are all proved.
3. Keep the broad unresolved calls deferred. The 145 `VarP` first reasons lead to
   the `VarPF` struct construction at `flag.go:852`, the `value.String()` dispatch
   and `AddFlag`.

#### M32 — Analytical effectiveness baseline

- [x] Compare pinned groups 1 to 3 with the accepted M10 `e004d9b` and the M31
  records, production `d4043d0`, tests `3f46a68` and record `bc61e8d`, retaining
  the incremental comparisons against the previous tip. Use the existing
  `tools/measure` reconciliation and `check` and `explain` output, with no new
  framework.
- [x] Rank the remaining obstacles from the M30 and M31 first-reason bins, which
  are disjoint as first reasons while the underlying blockers overlap. Look for
  recurring dependencies and other obstacles the first reason hides. The bins
  hold 983 single-name non-fixed-width storage, 696 enclosing branch or loop and
  516 first reasons beginning with `call through`, including 145 `VarP` first
  reasons in group 3. That count tallies the first reason recorded for a
  declaration, not a census of methods. The bin covers selector calls and cases
  where a returned function is invoked, such as `c.UsageFunc()(c)` in Cobra
  v1.10.2 at `command.go:479`. The example shows the call form only and
  attributes no count to it. Assume no gain from the counts. Separate cases with
  a single remaining obstacle from combinations, hidden dependencies and
  reusable evidence, and identify opportunities for simplification, reuse and
  composition in overlapping proofs. Identify the conditional assumptions that
  package evidence could settle, to guide priority only, and defer the
  implementation. Rank achievable whole-function benefit and separate
  demonstrated from estimated.
- [x] Before any rule work, independently predict one outcome for each of about
  40 reviewed before-and-after source revision pairs that cover realistic
  variations and hard near misses. Predictions describe source changes, derived
  by reading the sources before observing the tool and never from analyzer
  output, and each pair gets one focal comparison and one of the six expected
  outcomes below. Compare the tight asymptotic growth of the same work over
  corresponding input sizes under comparable assumptions and execution cases,
  since a higher bound alone does not prove worse growth. Keep the same
  analyzer, targets and mode on both sides and separate source-revision
  expectations from analyzer-revision comparisons. Run one fixed analyzer build
  across every pair, start the baseline measurement in M32 and repeat it as
  rules change.
  - Increased. The growth of the same work is higher over corresponding sizes.
  - Reduced. It is lower over corresponding sizes.
  - Equivalent asymptotic growth. A restructuring keeps the same tight
    asymptotic growth for the same work.
  - Lost established evidence. A bound the earlier revision established is no
    longer established, including when it becomes conditional.
  - Newly established evidence. A declaration the earlier revision left unknown
    or conditional gains a bound. Reporting it adds coverage and does not claim
    the cost improved.
  - Ambiguous or incomparable. The evidence cannot relate the two revisions,
    for example because the input quantity or the object identity differs.
  - Frozen corpus. [tools/measure/testdata/m32.tsv](../tools/measure/testdata/m32.tsv)
    holds the pairs and their expectations, one row per pair with the id, the
    expected outcome, the two declarations and the rationale separated by tabs.
    The 40 rows hold 8 increased, 8 reduced, 10 equivalent, 5 lost, 5 new and
    4 incomparable. Each side is one line of ordinary Go holding exactly one
    focal `Work` and any helpers it needs, with explicit semicolons where the
    grammar requires them, and no imports. Reproduce a pair by writing
    `package sample` on its own line above one side, saving that side as
    `case.go` in a directory of its own, and analyzing the directory in package
    mode with one fixed analyzer build. Every side and every pair is an
    independent package.
  - Cost model. Growth is judged without compiler optimization, with one
    fixed-width operation per word step, predeclared builtins, all data
    arithmetic and intermediate counts fitting in an int, and successful
    operations on valid inputs. The default case is the worst case, and a
    rationale explicitly identifies the focal best case when it names one.
  - Freeze. Every expectation was written from the sources before any analyzer
    ran on any pair, and nothing in the corpus is tuned after observation. The
    corpus stays frozen as the baseline that measurement compares against, and
    a correction before that measurement stays a factual fix to a row or a
    rationale.
- [x] Count results against the predictions. For each direction, the denominator
  for correct detections is the expected changes of that direction, and a miss is
  an expected change the analyzer did not report in that direction. The
  denominator for false claims is every claim the analyzer makes in that
  direction. For pairs expected ambiguous or incomparable, count the results
  that correctly stay inconclusive over those pairs. Tally evidence gains and
  losses against the newly established and lost evidence predictions, and tally
  equivalent cases against the equivalent-growth prediction. Report each figure
  raw and keep the measured execution-time and peak-memory overheads, analytical
  coverage, case-specific bounds, storage and correctness as separate results,
  never as one aggregate accuracy. These overheads are the tool's own cost,
  distinct from time complexity change detection. `gobigo.check/v1` reports carry
  time evidence and no storage measure, and the separate `compare` command
  performs the comparisons. Mark a direction N/A when its base is zero. Reserve extra
  unseen pairs and fresh independent projects for M40. Group 4 remains the
  previously evaluated purposive holdout, separate, with no tuning.

The interim stretch goals are nonbinding. They are not quotas and never justify
relaxing proof, selecting easier inputs or making work. The M31 record splits
the 3,515 pinned declarations into 246 established, 132 conditional and 3,137
unknown single bounds. A declaration analyzed under several cases without a
single proved bound counts as unknown once.

| Measure | M31 baseline | Interim stretch goal |
| --- | --- | --- |
| Established whole-declaration bounds | 246 of 3,515 (7.0%) | About 10% |
| Established or conditional bounds | 378 of 3,515 (10.8%) | About 15% |
| Unknown single bounds | 3,137 of 3,515 (89.2%) | At most about 85% |
| Bounded statements including conditional | 4,868 of 25,734 (18.9%) | About 25% |

Keep these goals separate from Go test coverage and the long-term reference
points in the [release decision](#release-decision).

**Method and inputs.** Three runs of
`bash tools/measure/measure.sh BASE 19a4f0e` cover the accepted M10 base
`e004d9b`, the M31 production base `d4043d0` and the M31 record base `bc61e8d`.
Each run exited 0 with no deviation and no warning. The toolchain is Go 1.27.4
on Darwin arm64, which matches the pinned baseline, and group 1 reads the
`28de361` pin, which fixes group 1's targets only. Every fingerprint is
identical across the three runs, SHA-256
`ac34c47d4829b37372bbab8d064b2dff1c0facbcbb40fb5d6ce8660cad5bbcab` for group 1,
`00552735d77117533dc7f5d4cd5c262211ed93c1f9599739ae97f1e2d75f49f4` for group 2
and `5a4ef6d4349c3d05f7afc6abbaaf2a8f8f23db069f294d0a1bcaf9bd715479f4` for
group 3. Provenance is identical across the three runs as well, with a clean
tool scope over HEAD `19a4f0e`, driver blob
`d828cb92e4b617ce593087d45bc7b464af0601d3` and reconciler blob
`ac79fb17738608e9d7c002bf8efe113c34c17a8f`. Groups 2 and 3 read local
directories that carry no historical digest, so their equivalence with the
baseline stays the assumption the driver states.

**Baseline counts and verdicts.** The candidate counts are identical in all
three runs and equal the M31 record. Groups 1 to 3 hold 3,515 declarations,
246 established, 132 conditional and 3,137 unknown single bounds, with 4,868
of 25,734 statements bounded and 19 declarations with storage evidence, 19
additional and 19 output rows plus 2 cumulative rows. Per group the
established, conditional and unknown single counts are 65, 92 and 1,537 in
group 1, 64, 4 and 408 in group 2 and 117, 36 and 1,192 in group 3, and the
bounded statements are 2,427 of 14,370, 980 of 3,268 and 1,461 of 8,096.
`check` reports 63 within, 2 over and 1,629 inconclusive findings in group 1,
64 within and 412 inconclusive in group 2 and 117 within and 1,228 inconclusive
in group 3. The tool cost table below carries each command's exit status and
report size.

**Gains and losses against `e004d9b`.** The net gains per group of established,
conditional, bounded statements and storage rows are +5, +1, +724 and +3 in
group 1, +11, +0, +139 and +7 in group 2, +3, +18, +406 and +0 in group 3, and
+19, +19, +1,269 and +10 overall, with no evidence lost in any population. The
movements separate into 19 declarations newly established, 19 newly conditional,
3 case-only results in group 2 that state no single bound, 17 verdicts moving
to within budget and 2 moving to over. The 645 newly established and 624 newly
conditional statement bounds and the storage gains of 4 additional, 4 output
and 2 cumulative rows stay separate from the declaration counts. The base is the
audited M10 revision that the [measurement baseline](#measurement-baseline)
accepts.

**Incremental comparisons.** Against `d4043d0` and `bc61e8d` the driver reports
identical measures, stdout and stderr, and no declaration, statement or storage
row moves in either direction. `git diff d4043d0..19a4f0e` touches
documentation and one test file and no production source, which accounts for the
identical streams. There are no gains or losses against the M31 records.

**Tool cost.** A separate series measured the tool's own cost on the `19a4f0e`
analyzer with one warmup and three timed runs per command, a fresh process per
invocation and per-child RSS from `/usr/bin/time -l` in Darwin ru_maxrss bytes.
Elapsed figures are medians at the 10 ms resolution of that harness, and RSS is
the maximum across all four runs. Every run repeated the captured report's
stdout bytes and exit status, and each size equals the M30 final report for the
same command. The series records cost without claiming a speed trend.

| Command | Exit | Median elapsed | Peak RSS | stdout bytes |
| --- | ---: | ---: | ---: | ---: |
| group 1 `check` | 2 | 120 ms | 116.75 MiB | 984,232 |
| group 1 `explain` | 0 | 200 ms | 121.27 MiB | 8,001,124 |
| group 2 `check` | 3 | 30 ms | 21.36 MiB | 239,874 |
| group 2 `explain` | 0 | 50 ms | 20.75 MiB | 1,719,376 |
| group 3 `check` | 3 | 60 ms | 39.77 MiB | 729,290 |
| group 3 `explain` | 0 | 100 ms | 38.52 MiB | 3,672,023 |

**Reason bins.** Applying the M24 first-reason grouping method to the M32 pinned
`19a4f0e` captures reproduces the M30 and M31 counts for 3,137 unknown single
bounds, 1,537 in group 1, 408 in group 2 and 1,192 in group 3. This is a
regrouping of the M32 population, not a recount of an M24 population. 983 first
reasons name a non-fixed-width storage single name,
696 name an enclosing branch or loop and 516 begin with `call through`, which
holds the 145 `VarP` first reasons in group 3. 3,087 unknown declarations carry
a first-reason marker and 50 carry none, and a case where a returned function is
invoked keeps the caveat the M32 checklist records for that bin. Bins stay
disjoint as first reasons and leave the rest of a declaration's reason text
untouched.

**Overlapping signals.** Joining check findings to explain function blocks by
file, line and name matches all 3,515 declarations. Inside one block, from the
first four-space statement or expression header to the next top-level item,
whitespace collapses and two literal substrings are flagged once per
declaration, S for `holds storage that is not fixed-width` and C for
`call through` with a trailing space.

| Population | S and C | S only | C only | Neither |
| --- | ---: | ---: | ---: | ---: |
| All unknown | 1,375 | 332 | 786 | 644 |
| Storage first reason | 791 | 192 | 0 | 0 |
| Branch or loop first reason | 334 | 69 | 163 | 130 |
| Call-through first reason | 44 | 0 | 472 | 0 |

Other first bins are omitted. Signals repeat and nest, and a declaration in the
neither column may still hold obstacles. Wording never yields a count of
independent causes.

**Forwarding candidate.** All 145 group-3 `VarP` first reasons end without a
semicolon after the marker in the check capture, and 142 carry the substring
`the call to` with a trailing space further down the explain block.
The `BoolSliceVar` call site at `bool_slice.go:142` shows the shape, since
it evaluates the unsupported `newBoolSliceValue` as an argument. The dispatch
path stays separate, running `VarP` to `VarPF` at flag.go:852 with `&Flag`
construction, `value.String()` and `AddFlag` at flag.go:871. `AddFlag` calls
`f.normalizeFlagName` and indexes `f.formal[normalizedFlagName]`. `formal` is a
field. The M31 pair stays in view, an established `Parsed` target against a
conditional `Arg` target that carries a `len` assumption, with both package
wrappers unknown. Such a form is a credible
isolated forwarding candidate once identity, evaluation, dependency, termination
and assumptions hold.

**Small controls.** One synthetic package held all definitions together and was
analyzed together with `check --package --json --max-time=constant`. No analyzed
source was compiled. The measured forms are the following.

| Definition | Measured result |
| --- | --- |
| `func Leaf(n int) int { return n + 1 }` | Established Θ(1). |
| `func WrapLeaf(n int) int { return Leaf(n) }` | Established Θ(1). |
| `func WrapChain(n int) int { return WrapLeaf(n) }` | Unknown. |
| `func LenBound(s []int) int { return len(s) }` | Established Θ(1) under the package check. |
| `func WrapLen(s []int) int { return LenBound(s) }` | Unknown. |
| `type T struct{ v int }` | Package context for the method forms. |
| `func (t T) MethodLeaf() int { return t.v }` | Established Θ(1). |
| `func (t T) MethodWrap() int { return t.MethodLeaf() }` | Unknown. |
| `type Desc struct{ a, b int }` | Package context for the value and pointer forms. |
| `func CopyDesc(d Desc) Desc { return d }` | Unknown. |
| `func TransferDesc(d *Desc) *Desc { return d }` | Established Θ(1). |

**Branch and loop profiles.** jsonparser `ParseFloat` at parser.go:2151 shows one
branch reason hiding `err` storage and a non-leaf `parseFloat` call in the
initializer. Read independently from the source, `tokenEnd` at line 55 and
`nextTokenConfig` at line 241 each have an expected best case of Θ(1) at the
first hit and a worst case of Θ(1 + n) over n bytes when the scan is exhausted.
Their measured totals stay unknown because the analyzer has to cover an early hit
and exhaustion together, even though each body carries Θ(1) short-circuit guards,
`continue` and an early return.

**Conditional assumptions.** Splitting the 132 conditional declarations on
whether `time.assumptions` contains `shadow` gives 10 shadow alone, 28 mixed and
94 other only. The seven sole `len` names are the pflag `(*FlagSet) Arg` method,
the `(*FlagSet) NArg` method and the package-level `NArg` function, and toml
`numHasLeadingZero`, `stripFirstNewline`, `byIndex.Len` and `byName.Len`. The
three sole `string` names are `(Number) String` in encoding/json,
`tomlBaseType.String` and `typeString` in toml. Type gaps in
pflag `errors.go` and toml `lex.go` refuse directory settlement for the `len`
group, and no upstream defect is claimed. `string` sits outside the scalar keys
today. `Number.String` at v2_decode.go:197 holds the sole `string` premise with
no type gap, which makes it a possible candidate subject to the full safeguards.
Mixed declarations keep their map count and model residuals. The triangular
equal-pair `len` key is shared yet nonconstant, so `settleActiveSetAssumption`
excludes it and no promotion is projected.

**Ranking by leverage against burden.** M33 composition ranks first, since the
forwarding forms above are the closest measured cases and the `calls.go` object
index already exists for a proof to reuse before any callee is read. M34 values
and copying ranks next, reusing descriptor evidence to separate transfer from
copying and new storage, with the fixed-size copy as the measured anchor. M35
branches rank third and carry the jsonparser branch and loop profiles forward
through guarded paths and progress checks. M36 loops rank fourth on those guards
plus overflow checks. M37 package evidence follows. No payoff count is claimed
from these examples. The forms and counts above are measured on the pinned
captures, while payoff, composition depth and compounding effects stay estimates
for the rule work.

**Measurement.** The corpus frozen at `7b30583` ran against one fixed analyzer
build from `19a4f0e`. Each side occupied its own isolated directory and used
the same relative target `.` and file name `case.go`. The package check and
file explanation ran twice for every side, and both comparison variants ran
twice for every pair. The scored package explanation and analysis ran once for
every side.
An independent replay with one unchanged working directory for both sides
reproduced all 320 package checks, package explanations, analyses and
comparisons in stdout, stderr and exit status. No capture reported a type gap
and no command exited `1`. No analyzed source was compiled or executed.

**Frozen expectations and measured results.** Each row reports the explain header
for the focal declaration, which is the tight bound the analyzer states, or the
cases it states when one bound does not cover every input.

| Pair | Expected | Before | After |
| --- | --- | --- | --- |
| 01 | increased | established Θ(1) | established Θ(1 + n) |
| 02 | increased | established Θ(1) | established Θ(1 + N) |
| 03 | increased | established Θ(1) | unknown |
| 04 | increased | unknown, two conditional cases | unknown, two conditional cases |
| 05 | increased | unknown, two established cases | established Θ(1 + n) |
| 06 | increased | unknown, two established cases | unknown |
| 07 | increased | established Θ(1 + n) | unknown |
| 08 | increased | established Θ(1) | unknown |
| 09 | reduced | unknown | conditional Θ(1 + log₂(1 + n)) |
| 10 | reduced | established Θ(1 + n) | established Θ(1) |
| 11 | reduced | unknown | established Θ(1) |
| 12 | reduced | conditional Θ(1 + n²) | unknown |
| 13 | reduced | established Θ(1 + N) | established Θ(1) |
| 14 | reduced | unknown | established Θ(1 + n) |
| 15 | reduced | established Θ(1 + n·(m + 1)) | unknown |
| 16 | reduced | unknown | established Θ(1) |
| 17 | lost | established Θ(1 + n) | unknown |
| 18 | lost | established Θ(1) | unknown |
| 19 | lost | established Θ(1 + N) | unknown |
| 20 | lost | established Θ(1 + n) | unknown |
| 21 | lost | established Θ(1) | unknown |
| 22 | new | unknown | established Θ(1 + n) |
| 23 | new | unknown | established Θ(1) |
| 24 | new | unknown | unknown |
| 25 | new | unknown | established Θ(1) |
| 26 | new | unknown | established Θ(1 + n) |
| 27 | incomparable | established Θ(1 + n) over `left` | established Θ(1 + n) over `right` |
| 28 | equivalent | unknown, two established cases | unknown |
| 29 | incomparable | established Θ(1 + n) | established Θ(1 + n + m) |
| 30 | incomparable | established Θ(1 + N) | established Θ(1 + n) |
| 31 | equivalent | unknown | unknown |
| 32 | equivalent | established Θ(1 + n) | established Θ(1 + n) |
| 33 | equivalent | conditional Θ(1 + n²) | conditional Θ(1 + n²) |
| 34 | equivalent | conditional Θ(1 + n²) | unknown |
| 35 | equivalent | established Θ(1 + n) | established Θ(1 + n) |
| 36 | equivalent | established Θ(1 + n·(m + 1)) | unknown |
| 37 | incomparable | established Θ(1 + n·(m + 1)) | established Θ(1 + n·(m + 1)) |
| 38 | equivalent | unknown, two established cases | unknown, two established cases |
| 39 | equivalent | established Θ(1 + log₂ N) | established Θ(1 + log₂ N) |
| 40 | equivalent | established Θ(1 + n) | established Θ(1 + n) |

**Direction.** `compare` reports verdict and growth class changes, never a
direct growth relation between revisions. Read against the frozen expectations,
correct increase detection is 0 of 8 and correct decrease detection is 0 of 8,
with eight misses in each direction. The observable proxies are narrower. Within
to over identifies 2 of the 8 expected increases at pairs 01 and 02, and over to
within identifies 2 of the 8 expected reductions at pairs 10 and 13, leaving six
misses by this proxy in each direction. Each direction has zero explicit
growth claims, hence incorrect explicit claims are 0 of 0 and N/A per
direction. Separately, of the two observed budget crossings per direction, 0
of 2 pointed the wrong way on these pairs. Six declarations gained a new over
verdict, adding inconclusive to over at pairs 05, 14, 22 and 26. The label
describes only a newly proved violation, so pair 14 remains an expected
reduction. Case evidence stays readable without two single bounds. Pair 04
changes a conditional worst-case logarithmic bound to a conditional linear
worst case, and pair 05 changes an established front-hit constant case to an
established linear bound.

**Equivalent growth and incomparable pairs.** The analyzer explicitly reports
equivalent growth on 0 of the 10 equivalent pairs. Read from the emitted bounds,
5 of the 10 show the same supported single growth, 4 established at pairs 32,
35, 39 and 40 and 1 conditional at pair 33. Pair 38 keeps the same two cases
without a single bound. Pair 34 loses its conditional bound and pair 36 loses
its established bound. All four incomparable pairs avoid an unsupported
direction and all four comparisons exit 0, but none explicitly flags
incomparability. Pair 29 changes over/linear to over/sequential while the other
three stay unchanged. A successful comparison therefore does not establish
equality or incomparability.

**Evidence.** All five predicted losses occurred at pairs 17 through 21. Five
further focal `Work` declarations lost an established bound at pairs 03, 07, 08,
15 and 36, for 10 established losses altogether. Pairs 12 and 34 separately lost
conditional bounds. Four of the five predicted gains occurred at pairs 22, 23,
25 and 26. Pairs 05, 11, 14 and 16 gained an established bound and pair 09
gained a conditional logarithmic one. Pair 24 remained unknown on the loop total,
and its explanation names the inner branch.

**Protection.** `compare --protect-proven` kept the plain exit status on all
40 pairs, with exits 0, 2 and 3 on 9, 6 and 25 pairs respectively. It named the
10 lost focal `Work` proofs at pairs 03, 07, 08, 15, 17 through 21 and 36, plus
the removed helper at pair 40, for 11 named losses while all 40 focal `Work`
declarations remained. Conditional bounds are not proofs, so pairs 12 and 34
protect nothing and the conditional gain at pair 09 protects nothing.

**Coverage, cases, storage and correctness.** The focal declaration carries a
single bound on 25 of 40 before sides and 22 of 40 after sides. The Work-only
split is 22 established, 3 conditional and 15 unknown single bounds before and
20 established, 2 conditional and 18 unknown single bounds after, of 40 sides
each. Five before sides and two after sides state cases instead of one bound,
at pairs 04, 05, 06, 28 and 38 before and pairs 04 and 38 after. Work-only
statement headers with exactly four leading spaces and a `statement, line`
start in package explain carry a bounded Θ, conditional included, on 152 of
190 statement headers before and 153 of 197 after. Work-only
`analyze --package .` storage evidence appears on 12 of 40 before sides and 8 of
40 after sides, with 12 to 8 additional and output rows, 4 to 4 total-space
rows, one new stack row at pair 39 and no cumulative row. Manual review covered
47 single bounds and 7 case-bearing sides and found no conflicting focal time
bound, which is not a universal correctness claim. Pair
36 states Θ(1 + n·(m + 1)) over two independent lengths, unlike pair 15, whose
rationale names an explicit equal-size domain. Pair 39 separately establishes a
logarithmic bound on each side, and only the recursive side reports stack space.

**Distance to the interim stretch goals.** The goals are nonbinding and this
measurement moves none of the populations they count, since it reads 40 pairs
(80 source variants). Read literally against the M31 baseline of 3,515 declarations and
25,734 statements, about 10% established bounds needs 106 more established
declarations, about 15% established or conditional needs 150 more of either with
the same reduction in unknown single bounds, and about 25% bounded statements
needs 1,566 more bounded statements.

**Pair 07.** The before side holds one range loop, and the analyzer proves
Θ(1 + n) with that loop as the whole of the growth. The after side nests a prefix
sum inside the traversal. Every statement of that body is Θ(1) while both loop
statements stay unknown, so the declaration reports unknown and the linear bound
is lost. The quadratic growth the source shows is never stated, which makes this
pair a loss and not a detection.

**Pair 37.** Both sides state Θ(1 + n·(m + 1)) with `n` bound to the outer slice
and `m` to the inner one, so the symbol binding exchanges while the expression
holds. The comparison reports the later verdict as unchanged, which is retention
of an over-budget verdict and not equal growth. Neither bound dominates the
other, since an empty inner slice leaves Θ(1 + n) on one side and Θ(1) on the
other, and the analyzer states neither dominance.

**Overhead.** Each measurement used one process that timed one command with
`perf_counter` around the spawn and read the peak resident set from
`resource.getrusage(RUSAGE_CHILDREN)` in Darwin bytes, so each measuring process
had exactly one child. The population is 40 pairs, 2 sides each, one line of
declarations per package after the package clause, with no imports.

| Command | Runs | Median elapsed | Peak RSS range | Exit statuses |
| --- | ---: | ---: | --- | --- |
| `check --package --json --max-time=constant .` | 160 | 4.1 ms | 7.61 to 8.36 MiB | 0, 2, 3 |
| `explain .` | 160 | 4.1 ms | 7.25 to 8.22 MiB | 0 |
| `explain --package .` | 80 | 4.1 ms | 7.23 to 8.22 MiB | 0 |
| `analyze --package .` | 80 | 4.1 ms | 7.39 to 8.25 MiB | 0 |
| `compare` | 80 | 3.5 ms | 6.12 to 6.62 MiB | 0, 2, 3 |
| `compare --protect-proven` | 80 | 3.5 ms | 6.23 to 6.70 MiB | 0, 2, 3 |

These figures are the tool's own cost on tiny packages and stay separate from
every other result here. No aggregate accuracy figure is formed from any
combination of them.

**Implications.** Understand should start with pairs 07 and 24, where the
missing composition leaves a source change unproved. Improve has one human
opportunity at pair 07, comparing a running prefix with recomputation under the
stated assumptions, and the record measures no benefit from either approach.
Protect should start with pairs 14 and 37, where a new over verdict does not
establish a growth increase and unchanged verdicts do not establish equal cost.
Pair 21 shows the bounded method-composition gap that M33 can investigate, while
opaque callback pair 23 must stay conservative. The M33 to M36 priority and the
mandatory reassessment after M36 stand. Overlapping obstacles leave the goals
unproven, and no payoff share or estimate follows from these cases.

**Reserved sets.** These 40 pairs are development data. M40 will select a
disjoint unseen pair set and fresh independent projects, and no such input was
read or searched for this measurement.

#### M33 — Function and method composition

- [x] Compose direct same-package forwarding first. The `Parsed` wrapper is
  established beside the established method, and the `Arg` wrapper is conditional
  and keeps every assumption its callee carries.
- [x] Account for receiver, argument, evaluation, result and dependency costs,
  object identity, termination and assumptions.
- [x] Refuse calls with unresolved dispatch, cycles that lack a termination
  argument and ambiguous callee identity, verified in both physical file orders.

The rule is [forwarding to a proved method](analysis/functions.md#forwarding-to-a-proved-method)
on production `81f7aed`, measured from the accepted M32 baseline `531d666` and
against the accepted M10 `e004d9b`. A wrapper whose whole body is one return of one
direct call mirrors the callee's whole-declaration bound. Only two callee shapes
are eligible: a bounded guard whose body holds no call but a resolved built-in, and
one direct read of the receiver's own field. Both are single-step and terminate on
their own, so no chain, cycle, promoted path or dynamic dispatch is in play. A
value struct getter is established on its own terms and borrows no assumption.

**Counts.** Per group the established, conditional and unknown single counts are
65, 92 and 1,537 in group 1, 64, 4 and 408 in group 2 and 118, 37 and 1,190 in
group 3, with 2,427 of 14,370, 980 of 3,268 and 1,463 of 8,096 statements bounded,
conditional included. Group 2 is unchanged from the M32 record. Combined the
populations are 247 established, 133 conditional and 3,135 unknown of 3,515
declarations and 4,870 of 25,734 bounded statements, with 245 within, 2 over and
3,268 inconclusive findings. The three group checks exit 2, 3 and 3 and the
explanations exit 0, as in the M32 record. Storage is unchanged at 19
declarations and 40 rows.

**Increment.** Only group 3 moves, in the two free `pflag` wrapper returns:
`flag.go:1258` for `Parsed` and `flag.go:826` for `Arg`. The `Parsed` wrapper goes
from unknown to an established Θ(1) and therefore within budget, and the `Arg`
wrapper goes from unknown to a conditional Θ(1) that stays inconclusive while
carrying its sole `len` assumption, which the `errors.go` type gap still refuses to
settle. Both original `FlagSet` methods and their returns are unchanged. No
declaration, statement or storage row is lost.

**Against M10.** The net gains per group of established, conditional, bounded
statements and storage rows are +5, +1, +724 and +3 in group 1, +11, +0, +139 and
+7 in group 2, +4, +19, +408 and +0 in group 3, and +20, +20, +1,271 and +10
overall, holding 646 newly established and 625 newly conditional statement bounds
and storage gains of 4 additional, 4 output and 2 cumulative rows. Three case-only
results in group 2 state no single bound and stay separate. Eighteen verdicts move
to within budget and two to over, with no evidence lost.

**Frozen corpus replay.** The 40 pairs frozen at `7b30583` ran again against this
analyzer, each side and each comparison repeated twice, covering the package
check, package and file explanation, package analysis and both comparison
variants. Repeated runs matched in stdout, stderr and exit status. After
accounting for the displayed report paths only pair 21 changes:
both `Work` sides are now established constant, so the predicted loss is absent
because the analysis is stronger, not because the source improved, and the frozen
prediction stands. Of the five predicted losses M32 observed all five, and M33
observes four, since pair 21 is now retained. Both analyzers observe four of
the five predicted gains. All focal established losses fall from 10 to 9. The
Work-only split stays 22 established, 3 conditional and 15 unknown before and
moves from 20, 2 and 18 to
21, 2 and 17 after. Both comparison variants exit 0, 2 and 3 on 10, 6 and 24
pairs, with pair 21 switching from 3 to 0. No explicit growth direction is detected and
the budget proxies stay 2 of 8 in each direction. No claim of source improvement
follows from this replay.

**Tool cost.** The paired corpus-reconciliation runs come from
`bash tools/measure/measure.sh BASE CANDIDATE` on a clean checkout under Go 1.27.4
on Darwin arm64, the same toolchain and the same `28de361` group 1 pin as
[M32](#m32--analytical-effectiveness-baseline), with every group fingerprint
identical to that record and the same historical caveat: groups 2 and 3 read local
directories that carry no historical digest, so their equivalence with the baseline
stays the assumption the driver states. `measure.sh` does not measure runtime or
RSS, and timed stderr was not compared. The rule reuses the canonical method index
and one traversal for dependencies.

In a separate timing series on the group 3 targets, with one warmup and
three timed runs per command, elapsed medians and maximum RSS across all four runs
from `/usr/bin/time -l`, the M32 to M33 figures are `check` 60 to 60 ms, 38.92 to
39.12 MiB and 729,290 to 731,634 stdout bytes, and `explain` 90 to 90 ms, 36.98 to
40.97 MiB and 3,672,023 to 3,680,643 bytes. No trend is claimed. These paired runs
are a separate series from the M32 tool cost table and are not comparable across
the two records.

**Burden.** The change adds 1,376 lines and removes 6, including a 464-line
production file and a 787-line test file, which is substantial for the narrow gains
above.

**Controls.** Both physical file orders were verified, including the guard against
a premature cache lookup, alongside bodyless callees, a duplicate caller or callee
method, broken alias and field dependencies, cycles, a sibling shadow, a healthy
control, violation precedence, deterministic output and CRLF refresh and strip. No
group 4 or reserved input was read, and no analyzed source was compiled.

#### M34 — Values, storage and copying

- [x] Distinguish transfer of an existing descriptor, reference or value from an
  element copy and new storage, covering aliases and lifetimes.
- [x] Contrast returning a slice with allocating and copying n elements, and
  separate additional space, output space and cumulative allocation from
  physical allocation.
- [x] Cover an empty slice, where the control copies zero elements on empty input
  and may still keep a backing array, and an alias control where a returned slice
  shares the input's backing array and retains that storage instead of
  allocating new storage.

The two changes landed on production `2a5011b` for the fixed-size value transfer
and `58d99e3` for the clone's conditional time, measured from the accepted M33
baseline `bf23b20` and against the accepted M10 `e004d9b`. The rules are
[direct value transfer storage](analysis/storage.md#declaration-storage-for-a-direct-value-transfer)
and the clone time derived from the
[clone storage proof](analysis/storage.md#cumulative-allocation-for-a-slice-clone).

**Results.** These are separate synthetic controls outside the pinned groups. `CopyDesc`
moves from unknown to an established Θ(1) and gains the two constant measures, additional
and output, while `TransferDesc` and `Identity` keep their established Θ(1) and gain the
same two measures, each over one invocation and claiming no total, cumulative, physical or
retention measure. A zero-length slice can still share its input's backing array, so an
empty alias keeps that storage instead of allocating new storage. The canonical `[]int`
clone moves from unknown to a conditional Θ(1 + n) from its own storage proof, covering the
fixed work an empty input still pays; equal lengths give exactly `n` copied elements under
the logical per-element cost model, and both assumptions and the three conditional storage
measures survive, so its budget verdict stays inconclusive.

**Counts.** No pinned single bound, budget verdict or statement count changes in any
group. The populations stay 247 established, 133 conditional and 3,135 unknown of 3,515
declarations and 4,870 bounded out of 25,734 statement headers, with 245 within, 2 over and
3,268 inconclusive findings. The only pinned difference is group 3 explanation output:
`(*FlagSet).Args` at `flag.go:836`, `(*Command).Groups` at `command.go:1371` and
`(*MetaData).Keys` at `meta.go:67` each gain an established constant additional and
output measure, with no other transition and no loss. Storage declarations per group
1, 8 and 10 become 1, 8 and 13, that is 19 to 22 overall, and the rows move from 40 to 46:
40 established and 6 conditional, three conditional rows in each of groups 1 and 2, with
all six new rows established.

**Against M10.** The net gains per group of established, conditional, bounded statements
and storage rows are +5, +1, +724 and +3 in group 1, +11, +0, +139 and +7 in group 2,
+4, +19, +408 and +6 in group 3, and +20, +20, +1,271 and +16 overall, holding 646 newly
established and 625 newly conditional statement bounds and storage gains of 7 additional,
7 output and 2 cumulative rows. Three case-only results in group 2 state no single bound
and stay separate. Eighteen verdicts move to within budget and two to over, with no
evidence lost.

**Frozen corpus replay.** As in [M33](#m33--function-and-method-composition), the 40 pairs
frozen at `7b30583` ran again against this analyzer, each side and each comparison
repeated twice, and matched in stdout, stderr and exit status. After accounting for the
displayed report paths nothing changes against M33, and only pair 21 still differs from
the M32 record.

**Tool cost.** The paired corpus-reconciliation runs come from
`bash tools/measure/measure.sh BASE CANDIDATE` on a clean checkout under Go 1.27.4 on
Darwin arm64, with the same `28de361` group 1 pin, toolchain and group fingerprints as
[M33](#m33--function-and-method-composition), and the same caveat: groups 2 and 3 read
local directories that carry no historical digest, so their equivalence with the historical
sources stays the assumption the driver states. `measure.sh` measures neither runtime nor
RSS. In the same separate timing series as [M33](#m33--function-and-method-composition), on
the group 3 targets, with one warmup and three timed runs per command, elapsed medians of
the three post-warmup runs and maximum RSS across all four runs from `/usr/bin/time -l`,
`check` holds 60 to 60 ms and 731,634 stdout bytes with maximum RSS from 39.12 to 39.41
MiB, and `explain` holds 90 to 90 ms with 39.61 MiB from 40.97 MiB and 3,681,813 bytes from
3,680,643. No trend is claimed.

**Burden.** The range `bf23b20..58d99e3` adds 1,455 lines and removes 138, including 345
added and 18 removed non-test Go lines. The payoff is narrow: the pinned gain is three
storage records. The transfer rule adds validation over the walks the direct-return and
alias gates already run, over the parameter, the receiver's field and both result
spellings, rather than a new traversal. The clone bound adds no second storage rule and no
further recognition: `composeClone` calls the existing `cloneSpace` once and attaches that
one record to the conditional Θ(1 + n), so one size and one set of conditions carry both.
What it costs is keeping that validation and the new time path sound against future alias
and method identity changes, which is maintenance the measured benefit does not yet justify
extending.

**Controls.** The unsupported shapes refuse these particular proofs and support nothing
broader. A global return or a foreign field root beside a struct parameter states no bound
and no record while the transfer beside it keeps its proof, and a sibling `copy` in another
file of the package leaves the clone's call well typed yet refuses both its time and its
storage record in either file order, while the same clone analyzed alone keeps its
conditional proof. A rejected alias on either side, as a slice or a pointer, a duplicate
getter, an invalid receiver and a reversed copy refuse their records too, beside healthy
controls. File and package output stays deterministic and a mixed proven violation keeps
its precedence. A refresh over a source carrying the M33 educational clone summary, with
its unknown time and the three conditional storage measures, replaces the unknown time with
the conditional Θ(1 + n) and keeps all three measures; a second refresh is a no-op,
byte-exact stripping restores the original bytes, and CRLF handling holds. No group 4 or
reserved input was read and no analyzed source was compiled.

#### M35 — Branches and control flow

- [x] Compose guards, branches, exits, assignments, returns and bounded helpers
  and state best and worst cases. A flag that skips an n-element scan costs
  Θ(1) on the skipping path and Θ(1 + n) on the path that runs it, so the two
  paths give the best and worst cases.
- [x] Cover all reachable work and unsupported paths. Unsupported reachable work
  prevents establishing a whole-function time bound, so the declaration keeps an
  unknown or conditional result until every reachable path is proved. Unknown
  work alone does not permit a conditional bound.

The change landed on production `4bbc65e`, measured from the accepted M34 baseline
`53fd12f` and against the accepted M10 `e004d9b`. The rule is the
[guard that skips a full scan](analysis/branches.md#a-guard-that-skips-a-full-scan):
one proof of the guard and of both complete paths, each path keeping its own facts,
with the scanning path reusing the existing traversal proof and the forwarding path
reusing the existing helper index.

**Results.** These are separate synthetic controls outside the pinned groups. `Direct`
and `Forward` each earn two established cases over `n = len(values)`, best Θ(1) on the
skipping path and worst Θ(1 + n) on the scanning path. Every length admits both flag
choices, the `1` keeps the guard, the fixed setup and the return that an empty input
still pays for, and the scanning path holds either one inline range or one direct call
to a proven one- or two-pass helper. The traversal is proved over the slice and never
as a count of the elements it reads: the work per iteration is fixed, and nothing
claims how many elements that work reads. `Sum` and its direct caller `Pass` keep their
established linear bound. Neither guarded declaration infers a single bound or any
storage measure, so its budget verdict stays inconclusive.

**Counts.** No pinned group differs from M34 at all: check and explain agree in stdout,
stderr and exit status, each run repeated twice, with no transition, gain or loss. The
populations stay 247 established, 133 conditional and 3,135 unknown of 3,515
declarations, 4,870 bounded out of 25,734 statement headers, and 22 declarations with
space over 46 rows, as [M34](#m34--values-storage-and-copying) records. The triangular
counts at `cmd/gobigo/analyze.go:645` were checked for this milestone and keep their
unknowns, because the non-scalar construction, the append and the other work stay
unresolved. The `jsonparser` float parse and token paths keep the unknowns
[M32](#m32--analytical-effectiveness-baseline) records, and no projection of a pinned
gain is claimed.

**Against M10.** Every movement per group is exactly as
[M34](#m34--values-storage-and-copying) records it, including +20 established, +20
conditional, +1,271 bounded statements and +16 storage rows overall, with no evidence
lost.

**Frozen corpus replay.** As in [M34](#m34--values-storage-and-copying), the 40 pairs
frozen at `7b30583` ran again against this analyzer, each side and each comparison
repeated twice, and matched in stdout, stderr and exit status. Apart from the displayed
report paths nothing changes against M34, and only pair 21 still differs from the M32
record.

**Tool cost.** The paired corpus-reconciliation runs come from
`bash tools/measure/measure.sh BASE CANDIDATE` on a clean checkout under Go 1.27.4 on
Darwin arm64, with the same `28de361` group 1 pin, toolchain and group fingerprints and
the same caveat as [M34](#m34--values-storage-and-copying). `measure.sh` measures
neither runtime nor RSS. In the same separate timing series as M34, on the group 3
targets, with one warmup and three timed runs per command, elapsed medians of the three
post-warmup runs and maximum RSS across all four runs from `/usr/bin/time -l`, `check`
holds 60 to 60 ms with maximum RSS from 39.41 to 39.09 MiB, and `explain` holds 90 to
90 ms with maximum RSS from 39.61 to 38.67 MiB, the stdout sizes unchanged. No trend is
claimed.

**Burden.** The range `53fd12f..4bbc65e` adds 814 lines and removes 8, including 320
added and 7 removed non-test Go lines and 396 new test lines. That is significant
against the narrow gains this buys: the rule adds one new case strategy,
`SearchGuardedScan`, and no new traversal, no new storage rule and no new evidence
kind, while the scanning path, the forwarding path and the two cases themselves reuse
the loop proof, the existing search cases, the helper index and the case machinery.
The strategy covers the guard families it proves, an inline range and a proved
helper behind one flag, and no expansion beyond those families is claimed.

**Controls.** The unsupported shapes refuse these proofs and support nothing broader.
An unsupported skip or scan path, an altered flag, a changed slice or a wrong argument,
a rejected type alias and a dependent typed constant, a duplicate declaration,
recursion, a division before the range and a type gap earn no cases, while a healthy
peer control beside them keeps its proof. File and package output stays deterministic
and a mixed proven violation keeps its precedence. An annotation refresh over the
guarded controls holds, a second refresh is a no-op, byte-exact stripping restores the
original bytes and CRLF handling holds.
No group 4 or reserved input was read and no analyzed source was compiled.

#### M35.1 — Semantic validity and declaration identity

- [x] Make the refusal of ambiguous duplicate method evidence consistent across
  physical file orders, so no declaration earns or loses a bound by file order.
  Preserve healthy peer declarations and their proofs in every case.
- [x] Test both physical orders, isolated and package analysis, aliases, rejected
  dependencies beside valid neighbors, and incomplete or malformed inputs, each
  with a supported control, a boundary and a near miss that invalidates the proof.
- [x] Consolidate the equivalent declaration, method-slot, receiver and dependency
  checks into one shared statement of semantic validity, and separate semantic
  validity from rule eligibility, so a valid declaration can still meet an
  unsupported rule shape and refuse it for that reason alone.

The fix landed on production `c3f4e06` for the consistent refusal and `78c1d3f`
for the shared validity, measured from the accepted planning baseline `ccaa4ac`
and against the accepted M10 `e004d9b`. The scope stayed validity and identity
only: no new proof rule, growth class or public shape joined, and the existing
contracts stayed, including `gobigo.check/v1`, exit codes and annotation
handling.

**Defect and regression.** The original two-file control with competing `(*T).N`
methods, one a scalar getter of `t.A` and one a traversal of `t.B`, reproduced
exactly: the getter landed within the constant budget when its file came first
and inconclusive when it came second, while the forwarding caller stayed
inconclusive, the healthy getter stayed within budget and the overall run exited
3 in both orders. The focused regression test
`TestMethodIdentityRefusesAContestedDeclaration` fails against `ccaa4ac` on the
getter's time and storage and is green in `c3f4e06`. After the fix both physical
orders agree: `Good` holds 1 within-budget finding, the contested `N` and its
forwarding caller `Forward` hold the 3 inconclusive findings, and the overall run
exits 3. Removing the rival method establishes all 3 declarations and exits 0. A
mixed proven linear violation keeps its exit 2 precedence, and incomplete input
exits 1 with no JSON report.

**Shared validity.** `78c1d3f` states semantic validity once and shares it across
the declaration proofs and the helper indexes, and three concrete retirements
land with it. The per-rule caller slot checks the wrapper, forwarding, `fmt`
scalar and getter paths ran are replaced by the one `contestedMethodSlot` check
at the declaration's entry, which reads the completed slot index before
classifying the declaration. The `declarationValidity` memo answers the premise once per
declaration from the closed broken-name, broken-constant and broken-variable
indexes, so the proof and helper paths read those closed indexes instead of
repeating a broken-name syntax walk per rule. `receiverTypeIsSound` is shared by
the getter's time proof and its storage proof, in place of the receiver spelling
and struct checks each ran on its own. Every retirement keeps the behavior of the
duplicate it retires, a helper enters an index only after its dependency closure
is valid, and a getter's receiver checks run jointly with its parameter and
dependency checks.

**Preserved distinctions.** The slot conflict check exempts blank method names,
so the blank forward and the blank slice getter still owe their own slot claim,
and the wrapper still owes the callee's slot and its proved conversion. Copy, layout and
transfer shape checks, and the rule shapes themselves, stay distinct, because
semantic validity is separate from rule eligibility. Field-local faults against a
rejected name stay a distinction the premise draws inside one struct spec. A
valid declaration can still meet an unsupported rule shape and refuse it for that
reason alone, and a rejected declaration whose own rule would refuse it anyway
keeps the cause that refusal names instead of the premise's wording.

**Results.** Independent controls verify a generic pointer and value duplicate, a
two-claimant pointer alias, a rejected alias receiver and parameter, a `len` over
rejected storage, a healthy field beside them, and a valid declaration the rules
do not support. The `gobigo.check/v1` contract, `explain`, deterministic
`analyze`, `compare` including `--protect-proven`, and independent LF and CRLF
annotation controls hold, and annotate, refresh and strip round trip byte exactly
over the duplicate and alias controls.

**Counts.** No pinned group differs from M35 at all: check and explain ran twice
against `ccaa4ac` and agree byte for byte in stdout, stderr and exit status, with
no gross gain, loss or transition in any population. The populations stay:

| Group | Established | Conditional | Unknown | Declarations | Bounded statements | Statement headers | Storage declarations | Storage rows | Within budget | Over budget | Inconclusive |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 65 | 92 | 1,537 | 1,694 | 2,427 | 14,370 | 1 | 3 | 63 | 2 | 1,629 |
| 2 | 64 | 4 | 408 | 476 | 980 | 3,268 | 8 | 17 | 64 | 0 | 412 |
| 3 | 118 | 37 | 1,190 | 1,345 | 1,463 | 8,096 | 13 | 26 | 118 | 0 | 1,227 |
| All | 247 | 133 | 3,135 | 3,515 | 4,870 | 25,734 | 22 | 46 | 245 | 2 | 3,268 |

**Against M10.** Every movement per group is exactly as
[M34](#m34--values-storage-and-copying) records it, one gain sequence of
established declarations, conditional declarations, bounded statements and
storage rows: +5, +1, +724 and +3 in group 1, +11, +0, +139 and +7 in group 2,
+4, +19, +408 and +6 in group 3, and +20, +20, +1,271 and +16 overall, holding
646 newly established and 625 newly conditional statement bounds and storage
gains of 7 additional, 7 output and 2 cumulative rows, with no evidence lost.
Three case-only results in group 2 state no single bound and stay separate, and
eighteen verdicts move to within budget and two to over.

**Frozen corpus replay.** As in [M35](#m35--branches-and-control-flow), the 40
pairs frozen at `7b30583` ran again against this analyzer, each side's package
check, package and file explanation, package analysis and both comparisons
repeated twice, and matched `ccaa4ac` in stdout, stderr and exit status. The M33
results persist: pair 21 stays retained, four of the five predicted losses and
four of the five predicted gains are observed, no explicit growth direction is
detected and the budget proxies stay 2 of 8 in each direction. The Work-only
split stays 22 established, 3 conditional and 15 unknown before and 21, 2 and 17
after, the case-bearing sides stay 5 before and 2 after, bounded Work statement
headers stay 152 of 190 before and 154 of 197 after, storage evidence stays 12
of 40 before sides and 8 of 40 after sides with 12 to 8 additional and output
rows, 4 to 4 total-space rows and one new stack row, and both comparison variants
exit 0, 2 and 3 on 10, 6 and 24 pairs. Gross before→after movement inside the
Work measure is 8 established gains against 9 established losses and 1
conditional gain against 2 conditional losses, which counts the two source sides
of a pair against each other and is distinct from the analyzer comparison above.
No claim of source improvement follows from this replay.

**Tool cost.** The paired corpus-reconciliation runs come from
`bash tools/measure/measure.sh BASE CANDIDATE` on a clean checkout under Go 1.27.4
on Darwin arm64, with the same `28de361` group 1 pin, toolchain and group
fingerprints as [M35](#m35--branches-and-control-flow), and the same historical
caveat: groups 2 and 3 read local directories that carry no historical digest, so
their equivalence with the recorded inputs stays the assumption the driver
states. In the same separate timing series, on the group 3 targets, with one
warmup and three timed runs per command, elapsed medians of the three post-warmup
runs and maximum RSS across all four runs from `/usr/bin/time -l`, `check` holds 60 to 60
ms with maximum RSS from 39.13 to 39.27 MiB and 731,634 stdout bytes, and
`explain` holds 100 to 100 ms with maximum RSS from 34.50 to 38.39 MiB and
3,681,813 stdout bytes unchanged. No trend is claimed.

**Burden.** The range `ccaa4ac..78c1d3f` adds 468 lines and removes 166 non-test
Go lines, plus 598 added and 43 removed Go test lines. The work adds no
recognition: it withdraws the unsound evidence the shared premise refuses and
consolidates checks that already ran into one shared statement, so the burden is
validation and controls rather than a new rule family.

**Controls.** Both physical package orders were verified, and isolated and
same-file analyses are separate controls, with aliases, rejected dependencies
beside valid neighbors and incomplete or malformed inputs, each with a supported
control, a boundary and a near miss that invalidates the proof. The withdrawn
evidence is wider than the order-dependent contested method: besides that
method's time and storage records, a declaration whose receiver or parameter
spells a rejected alias or a name two declarations spell now states no bound even
when its body never reads the name, because a recovered `go/types` object does not
establish that the source declared the declaration soundly; and a guard over
storage whose own type spells a rejected name, as `Index` and `Maybe` read
`len(Data)` through one, now states no bound either. A getter reading a sound
field keeps its time bound beside a duplicate field. Forwarding still requires
its own evidence. When a different field merely uses a rejected alias, the
healthy pointer getter and its forward both keep their bounds. The fix withdraws
that unsound evidence and keeps the
healthy proofs, with no pinned loss and no corrected evidence changing a reported
pinned result. The owner accepted this milestone, and [M35.2](#m352--reusable-callable-summaries-and-cost-composition)
started on its first increment from it. No group 4 or reserved input was read, and
no analyzed source in the pinned groups or the frozen pairs was compiled or run.

#### M10 measurement and review record

##### Measurement baseline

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

M10 set three goals against these pinned sources while preserving sound proofs.

- at least 100 additional bounded statements from literal string returns common in branches
- 10 more whole-declaration time bounds from scalar stores through pointers followed by
  returning a converted pointer
- 8 more declarations with storage evidence for simple field getters

##### Improvement and review evidence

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
`2` for a newly proved traversal over the constant budget alongside an unknown.
The M10 feature freeze began at this revision.

##### Audit findings and corrections

The following findings held up earlier revisions. The [audit results](#audit-results)
cover the corrected revision.

A later independent reproduction found a false proof in both of the new whole-declaration
rules. A target or receiver declared over a type the checker rejected — `type Count Base`
where `Base` is itself faulty — still stated its bound, because only the directly diagnosed
specification was refused and the checker holds a usable object for the derived name. Both
rules now close the broken-name index over the declarations that read a faulty name. The
results lost are exactly those of the derived declaration: for the pointer-initialized scalar
form the initializer time becomes unknown and the store and return statements lose their
bounds with it, and for the field getter the receiver loses its space record while a time
bound proved independently of the receiver type may still stand. Independent proofs beside
the defect are unchanged.

A further reproduction on `3a94f7b` found a false pass in the selected-file guard. Two files
compose the defect: `ops.go` holds `func Equal() bool { return true == false }`, which alone reads as a
comparison of the two predeclared Boolean constants, and `names.go` holds the package-level
`var true, false string`, so the checker resolves both names to strings and equal-length strings can
still cost a linear comparison. The guard now records the package-level declarations that hide `true`
or `false` — a variable, constant, type definition or plain function, never a method or field — and the
uses that reach them through the universe objects the checker resolved, then withholds the affected
bounds and names a hidden Boolean constant apart from a hidden type. That correction covered
the two Boolean constants. Later fixes extended the [guard](check.md#when-selected-files-disagree-about-a-type)
to other predeclared names.
A local shadow stays inside its own scope and does not hide the constants for the rest of the package.
Selecting a single file keeps its isolated proof, and `--package` resolves the shadow as it does for a
type.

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
isolated proof, and `--package` resolves the shadow as it does for a type.

A review of that guard found another false pass in valid Go because the guard still missed `nil`.
`ops.go` holds `func pick[T any](a *T, v T) T {return v}` with `var x, y = pick(nil, 1), pick(nil, 2)`,
`var A, B = &x, &y` and `func Eq() bool {return x == y}`, which passes on the selected file because the
argument is that zero value and `pick` infers `int`; `names.go` holds `var nil *any`, so in the package the
same call infers `any` and `Eq` can compare two dynamic strings. The guard now records a package-level
declaration of the zero value as well and names it a predeclared zero value, while the helper's exclusion,
the unrelated bounds and any proven violation keep their precedence.

The M10 audit found a further false pass in physical source selection on file systems that accept
more than one spelling for one directory entry, such as the macOS default: a target spelled with an
alternate case selected the entry under the caller's spelling, so overlapping spellings duplicated
findings, the file-mode guard grouped two spellings of one directory as different directories, and package
mode skipped an active file whose stored spelling differed. Selection now maps every resolved component to
the stored spelling of the entry it denotes, on file-system identity evidence rather than a platform
assumption, and refuses with a selection error where the evidence cannot settle a spelling: a name shared
by several entries at once, one the directory listing does not hold and its entries cannot place, or two
spellings of one directory — at any depth — or of one file under one parent that cannot be listed. A
refused path stays out of the selection and so out of the write scope, while other selected files are
unaffected.

A further reproduction on `eb82458` found the selected-file guard following a method call only when the checker
resolved the selector to the declared method. `ops.go` holds `type Box[T any] struct{}` with
`func (Box[T]) Get() (z int) {return}`, `var x, y = Box[bool]{}.Get(), Box[bool]{}.Get()`, `var A, B = &x, &y`
and `func Eq() bool {return x == y}`, and `names.go` holds `type int = string`, so in the package `x` and `y` are
strings and the comparison can cost a linear scan, while the selected file passed. A selection over an
instantiated generic type resolves to an instantiated method object no declaration indexes, so the edge to `Get`
was lost; a bound method value and a method expression lost it the same way. The guard now recovers the declared
owner of a method reference by object identity, never by spelling, on both the selector and the identifier route.
The exclusion of `Get` itself, `ops.go` alone and the `--package` verdict are unchanged, and a value that comes
from an unrelated declaration keeps its own bound.

A further reproduction on `eb82458` found the stored-spelling mapping applied to only one half of a report: a shell
exports the working directory in `$PWD` as the user typed it, so from a directory whose stored name differs in case
the selected path carried the stored spelling while the base it is reported against kept the typed one, and the
relative path climbed out of its own base. Every source command named the absolute path instead — the check report in
text and JSON, package mode, the analysis heading and the `annotate --dry-run` diff header. The base is now named
with the same mapping selection uses, keeping the validated spelling where no listing settled a component; and where
that leaves a base a differently spelled path can denote, the identity of the one directory the two share at the
base's own depth decides — a path naming that directory, the directory itself included, is rendered relative and a
path outside it stays absolute. Selection, the write scope, the traversal, the exit codes and the report schema are
unchanged.

##### Build and installation rehearsal

Independently, from a clean export of `17a2fef` with Go 1.27.4, the versioned binary was
built and installed to an isolated `GOBIN` on macOS arm64 and in an offline Alpine Linux
arm64 container with `CGO_ENABLED=0`. Each platform ran the [build and version checks](cli.md#building-and-running-the-cli)
and verified `--version` and `--help`, a constant budget check and a protected comparison
over unchanged reports, and annotation refresh with byte-exact strip. The container built
with `go build` directly using the same flags as `make build`. This evidence covers those
two platforms only.

The M10 baseline offers time and space explanations for Go functions, reversible
complexity annotations, constant budget checks with cross-revision comparison and proof
protection, and read-only package analysis. M10 adds three improvements. Per-execution
statement bounds now cover the [local cost of a string literal return](analysis/functions.md#local-cost-of-a-literal-return).
Whole-declaration time bounds now cover
[initializing a scalar through a pointer](analysis/values.md#initializing-a-value-through-a-pointer).
Whole-declaration storage evidence now covers
[declaration storage for a pointer-receiver field getter](analysis/storage.md#declaration-storage-for-a-pointer-receiver-field-getter).
Unsupported work stays unknown and imports are never loaded. The
[version label](cli.md#building-and-running-the-cli) used for the rehearsal was
an example supplied at build time.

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
