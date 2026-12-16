# GoBigO source annotation specification

**Status:** This is the normative specification, and the annotation lifecycle it defines is implemented. The
annotation format, ownership discovery, stripping, serialization, placement, insertion, refresh lifecycle, atomic
write path, the unified diff both dry-run previews print, and the per-file orchestration that drives selection through
to preview or publication exist in the internal packages `internal/annotate`, `internal/writeback`,
`internal/preview`, and `internal/workflow`, and are exercised by tests. The first conservative constant-time analysis
engine exists in `internal/analysis`, and the mapping that turns its results into the annotation requests the refresh
lifecycle places — at all five detail levels this document names, `summary`, `blocks`, `statements`, `expressions`,
and `educational` — exists in `internal/annotationplan`; both are exercised by tests. The public `annotate` and
`strip` commands now drive that lifecycle, including `--dry-run` preview and the command pipeline that supplies the
requests. The read-only `gobigo analyze` and `gobigo explain` commands render this same complexity model to a
terminal, as section 3 records. Examples that use the fuller planned complexity model, or a caller-supplied value the
current engine does not produce, remain examples of the specification rather than claims about today's output. The
current status reference is the [README](../README.md).

This document is the authoritative specification for annotations that GoBigO generates in Go source files. It
defines the annotation format, the complexity information an annotation may carry, the ownership and lifecycle
rules for generated comments, the source-preservation and safety guarantees, target selection behavior, worked
examples, the annotation lifecycle architecture, and the acceptance test matrix for future implementation.

It elaborates the annotation contract sketched in the [project concept](concept.md) and settles the ownership
format that concept leaves open. Where the two documents overlap, this document is normative for annotation
format and lifecycle; the concept remains authoritative for the overall project direction.

## 1. Goals and constraints

The annotation format must satisfy four goals, in priority order:

1. **Reversible.** `strip(annotate(original))` must restore the original bytes of an otherwise unchanged file.
2. **Safe.** Executable code, developer comments, formatting, and build-critical directives must never be
   altered, reordered, or deleted by annotation or stripping operations.
3. **Honest.** The format must be able to represent unknown, conditional, partial, and heuristic complexity
   results without ever inventing an unsupported classification.
4. **Readable.** Annotations must be useful to a developer reading the code, in both a compact everyday form
   and an expanded educational form.

The format must also be machine-identifiable: a tool must be able to parse every generated annotation
deterministically from the source text alone, without depending on analysis state, position, or context.

## 2. Annotation format

### 2.1 Design goals for the format

Every generated annotation is a `//` line comment. The format is designed so that:

- **Every generated line carries its own ownership marker.** There is no such thing as "content between
  delimiters"; each line states that GoBigO owns it. A comment inserted by a human between two GoBigO markers
  is therefore visible to the validator, not absorbed into the block.
- Ownership is decidable from the comment text plus the parser's comment list alone (section 4.2).
- The rendered text is a deterministic serialization of the information model in section 3.
- The same content can be rendered compactly (one line) or expanded (a delimited block) without changing
  its meaning.

### 2.2 Ownership grammar, version 1

The token `gobigo` is **reserved**. Generated annotations are always `//` line comments; block comments
(`/* ... */`) are never generated and never owned.

Ownership is evaluated against the **comment list produced by the Go parser**, not against raw file text. Text
that merely looks like a marker inside a string literal, rune literal, or raw string literal is not a comment
and can never be owned. A comment that shares its physical line with source code is a *trailing* comment, and a
marker that shares its physical line with another comment is a *shared-line* comment; neither is ever owned: an
ownership-eligible line contains **only indentation** before its `//`, with no source tokens and no other
comment on that physical line.

After the `//` and any insignificant whitespace, the line must match exactly one of the six **line forms**:

| Form | Pattern | Meaning |
| --- | --- | --- |
| Compact | `gobigo␣<field-list>` | A one-line annotation. |
| Begin | `gobigo:begin` | Opens a block. |
| Field | `gobigo\|␣<field>` | One owned content line of a block. |
| Continuation | `gobigo+␣<text>` | Continues the preceding field. |
| End | `gobigo:end` | Closes a block without a generated separator. |
| End-with-separator | `gobigo:end:sep` | Closes a block and owns the single empty separator line that follows it (section 5.2). |

`␣` denotes exactly one space. Whitespace between `//` and the token, and leading indentation, are
insignificant; everything after the form's marker is an opaque **payload** that is never reinterpreted.

Each form is matched by an exact, whole-line comparison, so the six forms cannot be confused with one another.
In particular `gobigo:end` and `gobigo:end:sep` are distinct exact forms, and the field marker `gobigo|`
differs from the compact marker `gobigo` plus a space in exactly that one character.

**Field grammar.** Both annotation forms use one field syntax:

```text
field       := label ":" " " value
label       := one or more characters, containing neither ":" nor "|"
value       := non-empty text
field-list  := field (" | " field)*        compact form only
```

- A **block field line** carries exactly one field; its value runs to the end of the line.
- A **compact line** carries a ` | `-separated field list. Because the compact form relies on ` | ` as a
  separator, a compact value must not contain ` | `. A block field line has no separator, so its value may
  contain `|`.
- A **continuation line** carries free prose, not a field; it extends the preceding field (section 2.9).

**Canonical serialization.** Generated lines are emitted as `//` + one space + the form's marker + `␣` +
payload, at the target's indentation (rule P5). Generated lines never carry trailing whitespace.

### 2.3 Compact annotations

A compact annotation is a single owned line:

```go
// gobigo Time: Θ(1) | Additional space: Θ(1)
```

- The line begins with the reserved marker `gobigo` followed by one space and a field list.
- Fields appear in the canonical order of section 2.8; unused fields are omitted.
- A bound that is not `established` carries its certainty tag (section 3.5), for example
  `Time: O(n) (conditional)`. An untagged bound is `established`.
- An unresolvable result is rendered explicitly, for example `Time: unknown (opaque call)`. A compact
  annotation never omits a field to imply it is zero or constant.

Compact annotations are the everyday-development form: they fit on one line, state the salient measures of the
annotated statement, and add minimal visual noise.

### 2.4 Block annotations

A block annotation is a delimited multi-line annotation. **Every content line carries the field marker**, so
every line is independently owned and independently validated:

```go
// gobigo:begin
// gobigo| Function: Sum
// gobigo| Input size: n = len(values)
// gobigo| Time (worst): Θ(n)
// gobigo| Additional space: Θ(1)
// gobigo| Reason: the range loop body executes exactly n times.
// gobigo+ Each execution is Θ(1), so the traversal is Θ(n).
// gobigo:end
```

- The first line is exactly `// gobigo:begin`; the last is exactly `// gobigo:end`, or `// gobigo:end:sep`
  when the block also owns the single blank separator line that follows it (section 5.2).
- Every line between them is a field or continuation line. There is no implicit ownership: a line without a
  marker is **not** GoBigO content (section 4.5).
- The block must be a contiguous run of owned lines with no blank line, no code line, and no foreign comment
  inside it. Any such line makes the block malformed.
- Blocks do not nest.

Blocks carry content that does not fit on one line: function-level summaries, subexpression breakdowns,
assumptions, reasoning, derivations, and optimization trade-offs.

### 2.5 Detail levels and form selection

Annotation detail levels align with the levels the [command-line interface](cli.md) documents. The level selects
which targets are annotated and which form is used:

| Level | Declaration targets | Statement targets |
| --- | --- | --- |
| `summary` | Summary block above each function, method, and other top-level declaration. | None. |
| `blocks` | Summary block. | Compact annotations at control structures. |
| `statements` (default) | Summary block. | Compact annotations at each supported statement. |
| `expressions` | Summary block, plus subexpression fields. | Compact annotations; a statement with subexpression results becomes a block. |
| `educational` | As `expressions`, plus reasoning and applicable guidance. | As `expressions`, plus reasoning and applicable guidance. |

The default level is `statements`: compact one-line annotations for everyday development, with block summaries
for declarations.

### 2.6 Format evaluation: single-line, block, or combination

Three candidate designs were evaluated:

**Single-line only.** Every annotation is one owned line. This is the quietest option and trivially reversible.
It fails, however, to carry function-level summaries, subexpression breakdowns, assumptions, reasoning, and
trade-offs without compressing them into unreadable run-on lines. Those carriers are first-class requirements
of this specification, so a single-line-only format cannot satisfy them.

**Delimited blocks only.** Every annotation is a `gobigo:begin`/`gobigo:end` block. This is uniform and can
carry everything, but it is heavy for the most common case: a constant-time statement needing one line of
information. Block-per-statement would multiply line noise, enlarge the round-trip surface, and make everyday
annotated code substantially less readable than the code it describes.

**Combination (chosen).** Compact single-line annotations for per-statement and per-operation results, and
delimited blocks for declaration summaries, subexpression detail, and educational content. The detail level
(section 2.5) selects between them per target.

Trade-offs of the chosen design:

- Two line forms must be parsed, validated, and tested instead of one. They share one field grammar and one
  canonical order, which bounds the cost.
- A target can in principle carry both a compact line and a block; the refresh lifecycle (section 4.4)
  regenerates exactly one annotation per target, so duplication cannot survive a successful run.
- Per-line markers make block bodies noisier than an implicitly owned body would be. This is deliberate: it is
  what makes a human comment inside a block detectable and preservable rather than silently absorbable.
- Blocks add several lines per annotated declaration, increasing the byte surface that must round-trip exactly.
  This is accepted because the insertion model (section 5.2) makes round-trip restoration a pure byte-range
  deletion, which is exact by construction.

### 2.7 Coverage of required annotation targets

| Carrier | Form | Example label(s) |
| --- | --- | --- |
| Functions and methods | Summary block above the declaration | `Function:`, `Method:`, `Time (worst):` |
| Individual statements | Compact line | `Time:`, `Executions:` |
| Variable declarations and assignments | Compact line, or summary block at declaration level | `Time:`, `Additional space:`, `Cumulative allocation:` |
| Loops and conditional blocks | Compact line or block | `Iterations:`, `Evaluations:`, `Time:` |
| Function calls | Compact line; block when the callee cost is partial or unknown | `Time:`, `Subexpression:` |
| Expressions and individual operations | `Subexpression:` fields in the enclosing statement's block (section 5.5) | `Subexpression:`, `Local time:`, `Cumulative time:` |
| Function-level complexity summaries | Summary block | `Time (best):`, `Additional space:`, `Time:` |
| Analysis assumptions and explanations | Block body | `Assumptions:`, `Reason:` |
| Optimization suggestions and trade-offs | Block body | `Improvement:`, `Trade-off:`, `Prerequisites:` |
| Unknown or unsupported complexity | Compact line or block field, explicitly labeled | `Time: unknown (reason)` |

Statement-level annotation is a fundamental requirement of the format, not a future extension: the default
`statements` detail level annotates individual declarations, assignments, calls, and control structures.

### 2.8 Label vocabulary and canonical order

Compact field labels and block field labels share one vocabulary and one canonical serialization order. Unused
fields are omitted; unknown results are rendered explicitly.

| # | Label | Form | Meaning |
| --- | --- | --- | --- |
| 1 | `Function` / `Method` | block | Annotated symbol name. |
| 2 | `Input size` | block | Symbolic input-size definitions, e.g. `n = len(values)`. A bound over two independent sizes names both in this one field. |
| 3 | `Time` | both | Headline inclusive time of the target. |
| 4 | `Time (best)` | both | Best-case time bound. |
| 5 | `Time (worst)` | both | Worst-case time bound. |
| 6 | `Time (expected)` | both | Expected time bound under a stated model. |
| 7 | `Time (amortized)` | both | Amortized time bound over a stated operation sequence. |
| 8 | `Local time` | both | Cost of the target's own operation, excluding child costs. |
| 9 | `Cumulative time` | both | Total cost within the enclosing scope. |
| 10 | `Iterations` | both | Loop body execution count (trip count). Scope mandatory. |
| 11 | `Evaluations` | both | Condition evaluation count. Scope mandatory. |
| 12 | `Executions` | both | Statement execution count inside a repeated context. Scope mandatory. |
| 13 | `Additional space` | both | Auxiliary space. |
| 14 | `Output space` | both | Space for the produced result. |
| 15 | `Total space` | both | Peak logical storage including input and output. |
| 16 | `Stack space` | both | Peak call-stack storage. |
| 17 | `Peak retained` | both | Peak live (retained) memory under the stated model. |
| 18 | `Cumulative allocation` | both | Total storage allocated across the execution. |
| 19 | `Subexpression` | block | Anchor for an expression-level result. |
| 20 | `Bound` | block | Mathematical bound or inequality supporting a result. |
| 21 | `Assumptions` | block | Preconditions and cost-model assumptions. |
| 22 | `Limitations` | block | What the analysis cannot establish. |
| 23 | `Reason` | block | Supporting reasoning in prose. |
| 24 | `Improvement` | block | Optimization guidance. |
| 25 | `Trade-off` | block | Cost of the improvement. |
| 26 | `Prerequisites` | block | Conditions under which an improvement applies. |

Reconciliations made by this table:

- **`Time` is inclusive by default.** It denotes the cost of the target and everything it encloses, per entry
  into the target. `Local time` is used only when the target's own operation cost differs from its inclusive
  cost. The earlier `Inclusive time` label is therefore redundant and is not part of the vocabulary.
- **Counts replace the generic `Frequency` label.** `Iterations`, `Evaluations`, and `Executions` are distinct
  because they count distinct things, and each carries a mandatory scope qualifier.
- **The `Condition` label is retired.** A condition's cost is reported under `Time`, whose default scope for a
  condition target is per evaluation; the number of evaluations is reported under `Evaluations`.
- **`Time (amortized)`** gives the average cost per operation over the sequence named in
  `Assumptions`. The field belongs to the operation. Its ordinary `Time` describes a single
  execution and can remain unknown.
- **Certainty is per bound, not per annotation.** The former annotation-level `Status` field is not rendered.
  Each bound carries its own certainty tag (section 3.5). The information model still derives an overall status
  for terminal reports, but annotations do not restate it.

**Scope qualifiers.** A count field's value is either an exact expression (`n`, `n·m`, `n(n-1)/2`) or a bound
(`O(n)`, `Θ(log n)`, `unknown`), followed by a mandatory scope qualifier drawn from a closed vocabulary:
`total`, `per execution`, `per evaluation`, `per outer iteration`. Time and space measures carry no scope
qualifier: their scope is fixed by the label and by the target they annotate.

### 2.9 Safe serialization of text, excerpts, and marker-like content

Generated lines are produced by a serializer with the following rules. They exist so that no legitimate
analysis result can accidentally produce a line that the ownership validator misreads.

- **S1 — No raw newlines in a payload.** A field's value is serialized on exactly one physical line. The
  serializer never emits a line break inside a payload.
- **S2 — Continuations carry overflow.** Content that would exceed the configured line budget (default 100
  columns including indentation) is split at a word boundary into the field line plus one or more continuation
  lines. Concatenating a field line's payload with its continuations, joined by a single space, recovers the
  original text exactly.
- **S3 — Payloads are opaque.** Ownership matching is anchored to the whole physical line, and the payload
  always follows the owned marker. A payload may therefore contain `gobigo:begin`, `gobigo:end`, `//`, or any
  other marker-like text verbatim without forming a delimiter.
- **S4 — Source excerpts are field values, and unsafe payloads are refused rather than escaped.** An excerpt is
  rendered verbatim inside a value and wrapped by S2. A payload never carries a raw line break: content spanning
  lines is represented through the caller-supplied continuation lines of S2, one line per continuation, rather
  than by embedding a break in the value. Version-1 serialization additionally **rejects** a payload carrying
  invalid UTF-8, an embedded byte order mark, or a Unicode `Cc` control character — which includes the tab.
  Refusal replaces an escape sequence: an escape would introduce a second payload encoding that neither the
  ownership grammar nor the stripping engine reads back, and nothing in the pipeline unescapes one, so refusing
  keeps one grammar and one verbatim rendering. It is also strictly stronger for this rule's purpose, since no
  such character is emitted either way. The refusal is scoped to invalid encodings and `Cc` controls only:
  legitimate Unicode and marker-like text are carried verbatim, because a payload is opaque and always follows
  its owned marker (S3).
- **S5 — Payloads are non-empty and carry no trailing whitespace.** Empty content is expressed by omitting the
  field, never by an empty payload. This keeps generated lines free of trailing whitespace.
- **S6 — The separator is reserved.** In the compact form ` | ` separates fields and must not occur inside a
  value. In the block form each line carries one field, so `|` may appear inside a value.

### 2.10 Annotation format version

The annotation format is **version 1**, and the version is the **reserved marker vocabulary** itself: the six
line forms in section 2.2, together with the field grammar and the label vocabulary of section 2.8.

- Ownership requires an exact match against a v1 form. A comment that uses a `gobigo`-prefixed token outside
  the v1 vocabulary is a near-miss (section 4.3): it is reported, never owned, and never removed.
- **Normative rule for future revisions:** any change that is not backward compatible with v1 — including a
  change to payload semantics that a v1 tool would misread — **must introduce a new marker token** (for
  example `gobigo2:`). A v1 tool then classifies v2 content as a near-miss and preserves it, and a v2 tool
  still recognizes v1 content because v1 tokens remain defined.
- No per-annotation version token, checksum, or cryptographic proof is emitted.

The alternative — an explicit `vN` token on every block's begin line — was evaluated and rejected. It adds
metadata to every block, and it does not close the gap that matters: a v1 tool would still own and could still
strip a v2 block that reused v1 tokens. The token-set rule closes that gap at no per-line cost, and it is
enforceable at specification review time.

## 3. Complexity information model

This section defines the information an annotation may represent. The model is independent of rendering: the
compact and block forms are deterministic serializations of it (sections 2.3, 2.4, and 3.6), and the same model
drives terminal reports and future integrations.

The single-file engine reports tight time bounds for supported constant work, slice ranges, integer
halving and nested slice ranges. `analyze` and `explain` identify the sizes and scope of each growing bound.
Conditional results list their assumptions. Unknown results include a reason. `explain` also shows the
evidence, exact counts and any cumulative work described in section 3.7.

For supported scalar functions, `analyze` and `explain` report `Θ(1)` additional space and `Θ(1)` output
space per invocation. The canonical slice sum of section 7.1 adds a third measure, total logical space
`Θ(1 + n)`, which counts its `n` input elements once beside that constant. At every detail level, `annotate`
places the proved measures in the declaration summary in the order specified by section 2.8. Incomplete
storage evidence leaves every measure out, and no statement, loop or expression carries one.

`annotate` renders these results at the selected detail level. `strip` removes owned annotations.
Neither command invents counts, case qualifiers or space measurements. Their terminal summaries
limit the number of examples. Use `gobigo explain` to inspect every result.

`gobigo check --max-time=constant` compares named declarations against an `O(1)` time budget. An
unconditional, evidenced `Θ(1)` passes. A proved linear, logarithmic or nested range bound exceeds it.
The comparator checks the typed growth class, expression and size definitions. A linear size names
a slice length. A logarithmic size names the entry value clamped to at least one. Nested ranges use
two distinct slice parameters and compare as polynomial growth. Duplicate parameters, an unexpected
second size or incomplete evidence leave the result inconclusive.

### 3.1 The annotation record

Every annotation result is a record with the following fields. A field is either produced by the analysis,
produced as an explicit unknown, or not applicable; an applicable field is never silently dropped.

| Field | Content |
| --- | --- |
| Target | The symbol, statement, declaration, call, expression, or block the annotation describes, with its source location. |
| Input sizes | Symbolic size variables and their definitions (section 3.3). |
| Inclusive time | Cost of the target and its children per entry into the target. Rendered as `Time`. |
| Local time | Cost of the target's own operation, excluding separately reported child costs. |
| Cumulative time | Total cost within a stated enclosing scope, accounting for execution frequency. |
| Execution counts | Iteration, evaluation, and execution counts, each with its scope qualifier (section 3.7). |
| Best-case time | Bound on the best-case cost function, only when justified. |
| Worst-case time | Bound on the worst-case cost function, only when justified. |
| Expected time | Bound under a stated probabilistic model, only when justified. |
| Amortized time | Bound over a defined operation sequence, only when justified. |
| Auxiliary space | Peak extra working storage, excluding existing input and required output under the chosen convention. |
| Output space | Storage required for the returned or produced result. |
| Total space | Peak logical storage including input, working memory, and output, without double-counting shared storage. |
| Stack space | Peak call-stack storage, including recursion where supported. |
| Peak retained memory | Maximum live storage at any point, under the stated memory model and liveness knowledge. |
| Cumulative allocation | Total storage allocated across the execution, including storage since freed (section 3.4). |
| Bounds and assumptions | The mathematical bounds, inequalities, and cost-model assumptions supporting each result. |
| Reasoning | The supporting derivation or explanation in prose. |
| Certainty | Per-bound analysis certainty: `established`, `conditional`, `estimated`, or `unknown`, plus limitations. |
| Optimization | Candidate improvements with original cost, proposed cost, trade-offs, prerequisites, and equivalence caveats. |

Each time or space measure is a **bound**: a kind (`O`, `Ω`, `Θ`, or `unknown`), an expression over the input
symbols, a certainty, and the assumptions it depends on.

### 3.2 Case functions and asymptotic notation

**Case functions.** For an input `x` of size `n`, let `cost(x)` be its execution cost. The case qualifiers are
functions over inputs, not adjectives attached to a bound:

| Case function | Definition |
| --- | --- |
| `T_best(n)` | `min` of `cost(x)` over all inputs `x` of size `n`. |
| `T_worst(n)` | `max` of `cost(x)` over all inputs `x` of size `n`. |
| `T_expected(n)` | Expected value of `cost(x)` under an explicitly stated distribution over inputs of size `n`. |
| `T_amortized(seq)` | Average cost per operation over a defined sequence of operations. |

**Bound kinds.** The three notations are distinct mathematical claims about one of those functions:

- `f(n) = O(g(n))`: `g` is an asymptotic **upper bound** on `f` — there exist constants `c` and `n₀` such that
  `f(n) ≤ c·g(n)` for all `n ≥ n₀` in the family considered.
- `f(n) = Ω(g(n))`: `g` is an asymptotic **lower bound** on `f` — `f(n) ≥ c·g(n)` for all sufficiently large
  `n` in the family considered.
- `f(n) = Θ(g(n))`: `g` is a **tight bound** — both `O(g)` and `Ω(g)` hold.

**Big-O is not "worst case" and Big-Omega is not "best case."** A case qualifier selects *which* function is
being bounded; the bound kind states *what kind of limit* is claimed about it. They compose, and both
combinations are meaningful:

| Statement | Correct reading |
| --- | --- |
| Worst-case `O(n)` | `T_worst(n) ≤ c·n` for large `n`: no input of size `n` costs more than `c·n`. |
| Best-case `Ω(1)` | `T_best(n) ≥ c` for large `n`: the **cheapest** input of size `n` still costs at least a constant. It does **not** claim that some inputs are expensive, and it does not bound the expensive end at all. |
| Worst-case `Θ(n)` | `T_worst(n)` is tightly `n`: both a worst-case upper and a worst-case lower bound. |
| Best-case `Θ(1)` | `T_best(n)` is bounded above and below by constants: the best case neither degenerates nor grows. |
| Expected `O(n)` | `T_expected(n) ≤ c·n` under the stated probabilistic model. |
| Amortized `O(1)` | The average cost per operation is bounded over the defined operation sequence. |

The best-case reading is the one most often stated incorrectly. `T_best` is a minimum, so a lower bound on it
is a statement about *every* input, not about a favorable one; and an upper bound on `T_best` says nothing
about the worst case. Best case is therefore normally paired with `Ω` or `Θ`, and worst case with `O` or
`Θ`. A best-case `O(·)` claim is rarely informative and is reported only when it is meaningful.

Rules the analyzer must follow:

- A known upper bound alone does not justify a `Θ` claim.
- `expected` and `amortized` results are reported only when the probabilistic model or operation sequence is
  explicitly stated in `Assumptions`.
- The compact form renders the case qualifier in the label, e.g. `Time (worst): Θ(n)`.

**Binary carries.** For the [carry-counting loop](analysis.md#amortized-time-for-binary-carries),
one operation includes the entire inner traversal. In one invocation with `n > 0`, the outer
index visits `0` through `n - 1` in order. The inner body executes fewer than `n` times in
total, although it executes three times for `i = 7`. Setup and the final guard contribute
constant work per operation. The total cost is `Θ(n)`, giving `Θ(1)` amortized time.
For `n ≤ 0` no operation runs and no average is claimed.

At `blocks` and higher detail, only the inner loop receives the amortized field and sequence.
The ordinary time stays unknown. The average supplies no bound for the declaration, callers
or budget check.

**Hash-map operations are the standing example.** A map operation's cost is an *expected* bound under an
explicitly stated cost model (such as uniform hashing), never a worst-case bound: the Go language
specification guarantees no worst-case bound for map operations. Annotations report map costs under
`Time (expected)` with the model named in `Assumptions`, and report any worst-case claim about code that uses
maps as `unknown` or as a bound whose model is stated — never as an unqualified `O(1)` and never as an
invented degenerate bound.

### 3.3 Independent input dimensions

Input sizes are explicit symbolic variables with definitions, e.g. `n = len(values)`, `m = len(other)`,
`k = len(result)`. Independent loop bounds remain independent variables unless a relationship between them is
established by the analysis. Bounds are multivariate when the inputs are independent: a constant-cost body in
nested independent traversals has total inner body execution count `n·m`, not `n²`. Collapsing distinct
dimensions into a single variable requires a justified relationship recorded in `Assumptions`.

### 3.4 Space: allocation cost versus peak contribution

The model distinguishes logical storage from the Go runtime's process-level memory usage. Fixed-width scalar
values occupy constant storage; input size refers to logical input storage.

Four distinctions are mandatory, and the vocabulary keeps them separate:

1. **Cost of an individual allocation or assignment versus its peak-memory contribution.** Assigning a value
   into existing storage (`a[i] = v`) has `Θ(1)` local time and adds no new storage. An allocating operation
   (`make([]int, n)`, a growing `append`) adds storage whose *cost* is its allocation cost, but its
   contribution to **peak retained memory** depends on liveness: how much of it is simultaneously live at the
   worst point.
2. **Auxiliary versus output space.** The result a caller receives is **output** space, not auxiliary space.
   Reporting an allocated result as auxiliary space overstates the function's working memory.
3. **Cumulative allocation versus peak retained memory.** A loop that allocates a `Θ(n)` buffer on each of `k`
   iterations has cumulative allocation `Θ(n·k)`. If the analysis proves that no reference survives each
   iteration, the buffers contribute `Θ(n)` to the peak for positive `k`, and zero for `k = 0`. Otherwise the
   peak remains `unknown` and `Limitations` should explain the uncertainty. The temporary buffer example
   in the [analysis guide](analysis.md#logical-storage) uses the first slice length for the iteration count and
   the second for the buffer length. Only the integer result of the built-in `copy` survives each iteration.
   Logical reachability makes no prediction about garbage collection or physical memory.
4. **Total space versus the sum of the parts.** Total space is peak logical storage without double-counting
   storage shared between categories; it is not the arithmetic sum of auxiliary, output, and stack space.

The implemented lifetime reference shape publishes both size definitions, its conditional Additional space,
Output space and Cumulative allocation measures, and their shared assumptions in the declaration summary. Time and
total space remain unknown, and the figures describe logical reachability only.

The analyzer must not multiply a temporary object's space by a loop count merely because the object is created
in a loop, and must not assume storage is released when a lexical scope ends unless the analysis can establish
that fact.

### 3.5 Certainty: established, conditional, estimated, unknown

Every bound carries a certainty, and the analyzer is never required — or permitted — to invent an unsupported
classification:

| Certainty | Meaning | Rendering |
| --- | --- | --- |
| `established` | Supported by the implemented rules under the explicitly stated cost model. | Untagged bound; the tag is elided. |
| `conditional` | Valid provided the listed assumptions hold. | `Θ(n) (conditional)`, with the conditions in `Assumptions`. |
| `estimated` | A heuristic result, clearly labeled; never presented as established. | `O(n) (estimated)`. |
| `unknown` | The analysis lacks sufficient evidence. | `unknown (reason)`, e.g. `unknown (opaque call)`; never defaulted to `O(1)`. |

A bound's certainty is a property of **that bound**, not of the annotation. One annotation may legitimately
report an `established` worst case alongside an `estimated` expected case, and the two tags appear separately.
The information model derives an overall status — the weakest certainty among the annotation's bounds — for
terminal reports; annotations do not restate it.

**Conditional is not estimated.** A `conditional` result follows from rules that are sound given stated
preconditions; an `estimated` result is a heuristic that the rules do not guarantee. Conflating them would
present a guess with the authority of a derivation.

**Partial results:** when one part of an expression or function is resolvable and another is not, the resolved
parts are reported separately and the unresolved remainder is marked `unknown`. A function whose cost depends
on an unresolved call may still report its own loop structure as conditional on that call's bound.

Unsupported constructs are reported as `unknown` or skipped with an explanation. They are never silently
treated as constant-time.

### 3.6 Deterministic serialization

Rendering is a deterministic function of the record:

- Block field lines appear in the canonical order of section 2.8, one field per line, only for fields the
  analysis produced or explicitly marked unknown.
- Compact fields appear in the same canonical relative order, joined by ` | `; fields the record does not carry
  are omitted, and unknowns are rendered explicitly.
- Identical source, analysis configuration, and tool version produce byte-identical annotations (test `DET-1`).

### 3.7 Loop cost accounting

Loop results must separate four quantities that are easily conflated. For independent nested loops:

```go
for i := 0; i < len(a); i++ {        // outer loop L1
    for j := 0; j < len(b); j++ {    // inner loop L2
        body                          // statement B
    }
}
```

| Quantity | Value |
| --- | --- |
| `Evaluations` of L1's condition | `n + 1` |
| `Iterations` of L1 (executions of its body, i.e. entries into L2) | `n` |
| `Evaluations` of L2's condition, per outer iteration | `m + 1` |
| `Iterations` of L2, per outer iteration | `m` |
| `Executions` of B, per outer iteration | `m` |
| `Executions` of B, total | `n·m` |

Consequences the analyzer must respect:

- **Loop-control overhead is real cost.** The complete inclusive execution cost of the construct is
  `Θ(1 + n·(m+1))`, not `Θ(n·m)`: L1 contributes `n + 1` condition evaluations — at least one even when
  `n = 0` — and L2 contributes `n·(m+1)` condition evaluations across its `n` entries. The leading `1`
  accounts for that first evaluation, so the formula also covers the empty dimensions; when `n ≥ 1` and
  `m ≥ 1` it simplifies to `Θ(n·m)`.
- **Empty independent dimensions do not collapse the cost to zero.** When `m = 0`, B executes `0` times, but L1
  still evaluates its condition `n + 1` times, so the construct costs `Θ(1 + n)` — `Θ(n)` for `n ≥ 1` and
  `Θ(1)` at `n = 0`. The product formula `n·m` describes B's execution count, never the construct's total
  cost. Reporting `Θ(n·m)` for the whole construct would be wrong at `m = 0`.
- **Outer iterations are not inner executions.** `n` outer iterations and `m` inner iterations per outer
  iteration give `n·m` total inner body executions. Stating `Iterations: n` for the outer loop and
  `Iterations: m (per outer iteration)` for the inner loop is not the same claim as `Executions: n·m (total)`
  for the body, and all three are reported where they differ.
- **Unconditional traversal is deterministic; conditional execution is not.** A loop whose body always runs has
  an exact trip count. A loop or branch whose body runs conditionally has an input-dependent execution count:
  report it as a bound with its case, or as an exact range, and never as a single exact number.
- **A body count is a frequency and never a bound.** The `Iterations` field counts body entries and carries its
  mandatory scope qualifier; the `Time` field of the same loop is a separate result about cost. The first increment of
  loop analysis establishes one such count — exactly how many times the body of a range statement is entered per entry
  into that loop, where `n` is the length the ranged slice held at range entry and a nil or empty slice gives zero.
  The count is established only for a range statement that is a direct statement of the body of one non-generic
  function declaration or method, over that declaration's own slice parameter of fixed-width scalar elements;
  everything else states none. The second increment composes that count with a per-execution body cost exactly once:
  where a body holds exactly one such fully proved range — every body statement carrying an established,
  unconditional `Θ(1)` bound with real evidence and no assumption — and nothing the loop's bound does not already
  cover, the loop's inclusive time is proved `Θ(1 + n)` per entry, the enclosing declaration lifts that bound under a
  narrow composition in which every other direct statement is the same kind of straight-line scalar work and an
  optional closing return hands back only operands on that same allowlist, and the annotation carries the `Input size`
  and `Iterations` fields the proof establishes.
  Every other loop states its count, or nothing, and its time and the enclosing function's bound stay unknown; no
  annotation field is emitted from a count alone.
- **Cumulative time is the count taken over one entry, and it is not an inclusive time.** The third increment reports
  it for a direct statement of a proved body: `Cumulative time` is that statement's established `Θ(1)` per execution
  carried over the exactly known number of executions one entry into the loop performs — `Θ(n)` for the accumulator
  `total += v`, and zero where the size is zero, because a nil or empty slice executes the statement not at all.
  `Executions` carries the same count with its mandatory scope qualifier, and **for this field `per execution` means
  per execution of the enclosing loop**: the statement runs once per body entry, so its count over one entry into
  the loop is the loop's own body count. `Input size` names the size the enclosing loop is stated in and says when it
  was taken — `at range entry` for a range and `at loop entry` for a halving loop — because the size a statement's
  figure rests on is the one that loop held when it was entered. No physical line number appears in a generated
  annotation; the terminal report names the loop by its own position. The statement's `Time` stays its own `Θ(1)`,
  the loop keeps its own bound with its setup and control included, and the enclosing declaration keeps its own bound,
  so no cost is counted twice. A cumulative total is scoped to one entry into that loop and says nothing about how
  many times the enclosing invocation reaches it; nothing outside a proved body — no other statement, no expression,
  no declaration, no unproved loop — carries any of these fields.
- **A halving loop's counts are exact too, and are still not a bound.** The fourth increment establishes two counts
  for the canonical integer-halving loop — `for n > 1 { n = n / 2 }` or `for n > 1 { n /= 2 }`, with no init or post
  clause and exactly one body statement: `⌊log₂ N⌋` body executions and `⌊log₂ N⌋ + 1` condition evaluations per entry
  into it, where n is the value that declaration's own fixed-width integer parameter held when the loop was entered
  and `N = max(1, n)` is that value clamped from below at one. N equals the entry value when it is at least one. For
  zero or negative inputs, N is one. Every input at or below one gives zero iterations and one guard evaluation,
  because `⌊log₂ 1⌋` is zero. The two counts differ by one because the guard is evaluated once before every body
  entry and once more when it fails, so `Evaluations` and `Iterations` are reported separately for it as they are
  for a bounded loop. The counts are established only for a direct statement of one non-generic function declaration's
  or method's own body whose guard and whose one body statement operate on the same parameter, matched by the
  checker's own object
  identity on every reference. Everything else states no counts. The fifth increment proves the loop's time separately,
  from the loop's own two operations: where the guard comparison and the one halving step each carry an established
  unconditional `Θ(1)` bound with real evidence and no assumption, the loop's inclusive time is `Θ(1 + log₂ N)` per
  entry into it — one fixed setup, then one condition evaluation and one halving step per body entry, at unit cost for
  fixed-width integer operations — and the annotation carries `Input size`, `Time`, `Iterations`, and `Evaluations`
  for that loop alone, both counts with their exact floor formulas and the mandatory `per execution` scope. The
  enclosing declaration lifts the same bound only in the narrow shape the lift is sound for: the loop is the body's
  first statement, so nothing before it can change the input, and the one statement that may follow it is an ordinary
  return of the same parameter or an integer literal. **Neither count is a bound and neither becomes one on its
  own:** where the proof does not hold, the loop keeps its counts and stays `unknown`, the declaration keeps whatever
  the ordinary composition reports, no `Θ(log n)` is emitted from a frequency or an unproved shape, and no annotation
  field carries either count for any other loop.
- **Cumulative work in a halving loop.** After the loop's time is proved, both of its operations carry cumulative
  work. Both cost `Θ(1)` per execution. Over one entry the assignment runs `⌊log₂ N⌋` times for `Θ(log₂ N)` work,
  which is the annotation section 7.4 shows. The guard runs `⌊log₂ N⌋ + 1` times for `Θ(1 + log₂ N)` work, and stays
  in `explain`, because it is one expression and never a target and the loop already reports that count as
  `Evaluations`. When the parameter starts at one or below, only the final comparison runs. Neither total includes
  setup. The reports identify the loop by physical line and use its input dimension. A local proof survives even if
  the enclosing declaration has an unknown bound. These totals never enter a budget comparison or add to the
  loop's inclusive bound.
- **Conditional increment.** The range body can consist of a single `if v > 0 { count++ }` with no initializer
  or `else`. The left operand must resolve to the fresh signed integer range value, the right operand must be
  the literal `0`, and the operator must be `==`, `!=`, `<`, `<=`, `>` or `>=`. The counter must be a local
  integer declared before the loop. The usual range header and declaration checks still apply.
  The range costs `Θ(1 + n)`. The `if` costs `Θ(1)` each time and reports `Evaluations: n (per execution)`
  and `Cumulative time: Θ(n)`. The increment costs `Θ(1)` when reached. It reports
  `Executions: 0 to n (per execution)` and `Cumulative time: O(n)`. Both counts cover one range traversal
  and both are zero for an empty slice. The comparison has no separate annotation. Only the declaration's
  inclusive time can determine its budget verdict.
- **Nested slice ranges.** The outer range must be a direct statement of a non-generic function or method.
  Its body must consist of a single range over a different slice parameter. Both slices must have fixed-width
  scalar elements. Each header may omit its iteration variables or declare fresh ones. The inner body must
  satisfy the straight-line completion rules and may write to neither slice nor either loop's iteration variables.
  Both lengths are measured at outer entry. The outer statement carries the exact counts in
  `Result.NestedRanges`. The inclusive bound `Θ(1 + n·(m + 1))` also requires an unconditional, evidenced
  `Θ(1)` bound on each direct inner statement. The annotation names both lengths in one `Input size` field.
  The outer loop states `n` iterations per execution. For the inner range the same proof gives
  `Θ(1 + m)` and `m` iterations per outer iteration. Both use the inner symbol chosen for the pair.
  A direct inner statement costs `Θ(1)` per execution and `Θ(n·m)` over one entry into the outer range.
  Its annotation gives both sizes at outer entry and `Executions: n·m (total)`. This total is scoped to
  one traversal of the pair. If either slice is empty, the statement performs no work. The outer range
  still incurs setup. Section 7.5 shows the generated annotations.
- **Dependent bounds.** In the triangular example in section 7.5, the inner loop runs
  `n - i - 1` times for outer index `i`. The length alone determines the total number of
  comparisons. The values determine how often the increment executes. The two counts use
  separate fields on their respective statements.

## 4. Annotation ownership and lifecycle

This section defines the behavior of the `annotate` and `strip` commands.

```text
gobigo annotate [--dry-run] [--detail=LEVEL] TARGET...
gobigo strip    [--dry-run] TARGET...
```

`LEVEL` is one of the detail levels in section 2.5; the default is `statements`. Both commands accept the
target forms in section 6 and share their targeting, dry-run, conflict, and atomic-write behavior.

### 4.1 Commands are insertions and removals, nothing else

Both commands modify source in exactly one way: they insert GoBigO-owned lines, or remove GoBigO-owned lines.
Neither command reformats, refactors, reorders, or rewrites executable source. This boundary is a scope limit,
not an implementation detail (section 5.8).

### 4.2 Identification of generated comments

Ownership is purely syntactic, per the grammar in section 2.2, evaluated against the parser's comment list.
A comment is tool-owned if and only if it is a **standalone** line matching one of the six v1 line forms, and
only indentation precedes the comment on its physical line. No other evidence — wording, position, proximity,
or similarity to known annotation text — can make a comment owned or unowned.

Three consequences follow directly from the grammar and are load-bearing:

- **Trailing comments are never owned.** A comment sharing a line with source code is not ownership-eligible,
  because an ownership-eligible line contains no source tokens before its `//`.
- **Shared-line comments are never owned.** Only indentation may precede an owned line comment on its physical
  line. A `gobigo` marker sharing that line with another comment — for example a line comment following a
  block comment — is not ownership-eligible, and its presence never authorizes removal of that line.
- **Block bodies are not implicitly owned.** Every content line carries the field marker. Ownership is decided
  per line, so a foreign comment inside a block is detected rather than absorbed.

### 4.3 Discovery and three-way classification

Both commands first parse the file and classify every **annotation-like** line — any comment line whose text
begins with the reserved token `gobigo`. Each such line falls into exactly one class:

| Class | Definition | Handling |
| --- | --- | --- |
| **Owned** | A standalone line matching a v1 line form exactly, with only indentation before it, and — for field, continuation, and `end:sep` lines — part of a valid block. | Eligible for removal by `strip`; replaced or regenerated by `annotate` per section 4.4. |
| **Malformed** | A `begin` or `end` delimiter whose block structure is invalid (unclosed, blank line inside, code line inside, foreign comment inside, nested marker, `end:sep` not followed by an empty line), or a field or continuation line with no owning valid block. | Reported. A file containing one or more malformed regions is **skipped for modification** by both commands: every byte of the file, malformed regions included, is preserved unchanged (section 4.5). |
| **Near-miss** | An annotation-like comment matching no v1 form, e.g. `// gobigo: begin`, `// gobigo notes`, or a token outside the v1 vocabulary. | Reported informationally. Never owned, never removed, never rewritten. |

The classification is deterministic: it is a function of the line text and the parser's comment list alone.
Every class is reported with its line number and reason, so an operator can see what the command found before
anything is written. Near-miss and malformed findings are diagnostics, not errors: they never fail a run and
never authorize an edit. A near-miss is informational only and does not by itself cause a skip; a malformed
finding authorizes no edit either — it conservatively skips modification of the whole file (section 4.5).

**Valid block.** A block is valid when it opens with an exact `begin` line, is closed by the first subsequent
exact `end` or `end:sep` line, contains only field and continuation lines in between, contains no blank or
code line, is not nested inside another block, and — when closed by `end:sep` — is followed by exactly one
empty line.

A recognized standalone field or continuation marker is malformed outside a valid block even when its payload
is absent or whitespace-only: the marker itself states a block form, so a line carrying it with no owning
block is a structural defect, not a near-miss. When a block fails validation, its malformed region runs
conservatively to the end of the file — discovery never resumes inside an unresolved malformed block, and no
annotation-like line in the region receives an owned classification.

**Ownership and safe modification are distinct.** Whether a line is owned is a syntactic fact, decided by its text
and the parser's comment list alone, and it does not by itself authorize removal. A removal plan is refused — the
file is skipped, every byte is preserved, and the refusal is reported, while stripping remains legitimate
elsewhere in the file — when either of two safeguards is disturbed:

- **Protected zones.** A removal plan that would disturb a build-constraint header — a `//go:build` or legacy
  `// +build` constraint deciding the file's build eligibility — or a directive association is refused. A
  directive association is read from the parsed syntax: when a `//go:`, `//export`, or `//cgo` directive sits in
  a comment group the parser attached as a declaration's documentation, the directive and everything attached
  beneath it form one protected association, and a removal plan overlapping it is refused. A directive the
  parser left detached — a standalone `//go:generate` behind a blank line — protects nothing, and stripping
  elsewhere stays legitimate. The entire effective cgo preamble is protected, including its ordinary comments
  and any annotation-like lines within it.
- **Established associations.** Before any byte is removed, the plan's own bytes are built in memory and parsed
  as a candidate snapshot. The associations the parser establishes there — the comments retained, the groups
  they sit in, and their `Doc` and `Comment` associations on corresponding syntax nodes — must match the
  original for surviving developer comments. A plan
  that would attach a previously detached comment or directive to a declaration (a cgo preamble that never
  was, a documentation comment that never documented), detach an attached one, or otherwise change an
  association is refused. A plan that removes owned annotations and leaves every surviving association exactly
  as the parser holds it is not.

### 4.4 Refresh lifecycle

`annotate` on an already-annotated file is a **refresh**, not an append. It is implemented as a six-step
in-memory lifecycle:

1. **Discover and validate.** Parse the file and classify every annotation-like line per section 4.3. Determine
   which regions are valid blocks and which compact lines are valid owned units. If any malformed region is
   found, the file is skipped for modification and the lifecycle stops for that file (section 4.5).
2. **Build a clean snapshot.** Remove every valid owned unit **in memory** — each valid block's lines plus,
   for a block closed by `end:sep`, the single empty separator line its marker owns, or each valid compact
   line — to reconstruct the source as it would be without GoBigO annotations. **No intermediate stripped
   file is written.** Near-miss regions are left in the snapshot as ordinary source text.
3. **Analyze the snapshot.** Run the complexity analysis against the snapshot, so previously generated
   annotations cannot influence the results.
4. **Generate the desired plan.** Produce the complete set of annotations the current detail level calls for,
   keyed by target. The plan is complete: it describes the whole file's annotation state, not a delta.
5. **Compare bytes.** Serialize the planned result and compare it against the file's current bytes.
6. **Write only on difference.** If the bytes differ, write atomically (section 4.9). If they are equal,
   perform no write at all.

This replaces the earlier position-based refresh model, in which the planner tried to match existing
annotations to targets by position and then patch them in place. That model was rejected for two reasons:

- **Positions are not stable identifiers.** Any edit above an annotation shifts every position below it, so
  position matching cannot reliably associate an existing annotation with its target.
- **Orphan detection would require target identity that Go does not provide.** Detecting an annotation whose
  target was deleted needs a stable target identity. Go offers none: line numbers move, names are not unique
  across packages and receivers, and the AST carries no identifiers. Requiring it would mean inventing a
  heuristic and presenting it as ground truth.

The snapshot lifecycle removes both problems. A deleted target simply produces no annotation in step 4, so its
stale annotation disappears when the bytes are compared in step 6; no orphan detection is needed, and none is
claimed. Ambiguous ownership stays conservative: only *valid* owned units are removed in step 2.

Idempotency follows from step 6: a second run with identical inputs and configuration produces byte-identical
planned output, so it performs zero writes.

### 4.5 Behavior under every discovered condition

| Condition | Behavior |
| --- | --- |
| Malformed block or delimiter (unclosed, blank or code line inside, nested marker, `end:sep` not followed by an empty line) | Not owned. **The file is skipped for modification by both commands**: reported with a reason, and every byte preserved — the malformed region and the rest of the file alike. |
| Foreign or unmarked comment inside a block | The block is malformed by the rule above, so the **whole block is reported and preserved**, including the foreign comment. Nothing inside the delimiters is ever treated as generated content merely because it sits between markers. |
| Field or continuation line with no owning block | Not owned. Malformed per section 4.3: reported, and the file is skipped for modification by both commands. |
| Near-miss annotation-like comment | Reported informationally. Never owned, never removed. A near-miss alone does not cause the file to be skipped. |
| Stale annotation (target still exists, result changed) | Handled by the lifecycle: the owned unit is removed in step 2, the analysis produces the current result in step 3, and step 6 writes the regenerated content because the bytes differ. No special-case logic. |
| Deleted target | The owned unit is removed in step 2 and no annotation is regenerated for the now-absent target in step 4. The net effect is removal of the stale annotation. No target-identity tracking or orphan detection is involved. |
| Duplicate annotations for one target | Both are valid owned units, so both are removed in step 2 and step 4 regenerates exactly one. The duplicate is eliminated by the byte comparison in step 6, and the condition is reported. |
| Changed detail level | The snapshot is detail-independent, so a level change only alters step 4's plan. Bytes are compared and rewritten accordingly; annotations for targets the new level does not cover are removed. |
| Unsupported format version | A comment using a marker token outside the v1 vocabulary is a near-miss: reported, never owned, never removed. A v1 tool neither upgrades nor deletes it. |
| Owned marker text inside a string or raw string literal | Not a comment; not annotation-like; never owned and never reported. |
| A `/* gobigo: ... */` block comment | Not a generated form. It does not begin with `//`, so it is not annotation-like; treated as an ordinary developer comment. |

### 4.6 Developer comments and marker collisions

Only the section 2.2 grammar decides ownership. A developer comment that merely resembles a GoBigO annotation
— similar wording, similar position, similar labels — is never inferred to be generated and is never removed.
Ordinary comments are invisible to annotation planning except where placement rules (section 5.3) require
keeping a safe distance from them.

The `gobigo` token is a reserved contract published in this document: developers are asked not to write comments
beginning with `gobigo` by hand. The consequences are deliberate and documented:

- **A hand-written comment that matches the grammar exactly is owned.** `strip` removes it exactly like a
  generated one, because the tool cannot tell the two apart and the reservation is published. This is the
  reserved-prefix contract, not a defect.
- **A hand-written comment that does not match the grammar is preserved.** It is a near-miss or malformed
  finding: reported, never removed.
- **A valid `//gobigo:skip-check <reason>` directive is the developer's own text, not an annotation.** It
  begins with the reserved token but states none of the section 2.2 forms, so it is never annotation-like,
  never owned, and never removed. Reporting it as a near-miss would tell the developer their exclusion is
  malformed when `check` accepts it, so ownership asks the directive grammar of `internal/exemption` what a
  comment is before it asks whether the comment is an annotation. A directive-shaped comment that is *not*
  a valid directive states no exclusion and stays a preserved near-miss, exactly as above. The directive is
  spelled from the file's own bytes, which is what ownership reads too, so a comment whose parser text differs
  from the bytes written is judged the same way by both.
- **No generated line is ever placed between a directive and its target.** A directive binds to the syntax
  on the line immediately below it, so an insertion there would separate the two and silently drop the
  exclusion. The placement rule skips such a request with a reason rather than breaking the binding
  (section 5.3).
- **A comment inside a GoBigO block is preserved.** Because every content line carries a marker, an unmarked
  comment makes the block malformed, and the whole block is then reported and preserved. A developer who edits
  inside a block therefore protects it from stripping rather than risking its loss.
- **A hand-edited line that keeps its marker remains owned.** A developer who edits `// gobigo| Reason: ...`
  has used the reserved marker and accepted tool ownership; refresh regenerates that line. This is the
  documented trade-off for keeping block bodies readable.

### 4.7 Limits of ownership detection

**Syntactic ownership cannot prove authorship.** The grammar decides what the tool will treat as its own; it
cannot establish who wrote a comment. Specifically:

- The tool cannot verify that a marker-matching comment was generated by GoBigO, and it makes no such claim.
- A human who writes grammar-matching comments takes on the documented removal behavior of section 4.6.
- Detection cannot see inside string literals, so marker-like text there is always safe.
- **Separator ownership is declared, not inferred.** An `end:sep` marker declares ownership of the single
  empty line beneath it; a plain `end` marker declares no separator. After manual edits the declared state can
  diverge from the actual bytes, and the tool handles the divergence conservatively rather than guessing: a
  blank line that no `end:sep` marker claims is never removed, and a block whose claimed separator is missing
  or non-empty is malformed — reported, and the whole file skipped for modification (sections 4.3 and 4.5).
- No checksum, signature, or cryptographic provenance is used. Adding one would not change what the tool is
  entitled to conclude from source text alone.

Where ownership is ambiguous — malformed markers, near-miss comments, unresolved targets — the conservative
default everywhere in this document is: **report, and do not edit.**

### 4.8 Dry-run previews

`--dry-run` executes steps 1 through 5 and nothing more. It reports exactly the same classifications, skips,
and diagnostics, then prints a unified diff of the intended insertions and removals per file to standard
output. It performs no file writes of any kind. `strip --dry-run` behaves the same way for removals: it
discovers and classifies, computes the removal plan for the valid owned units — including each `end:sep`-
declared separator — prints the diff, and writes nothing. A file containing a malformed region is reported and
skipped by both commands in dry-run and real runs alike, and the diff shows no changes for it. Exit status is
0 when the plan is clean (including files intentionally skipped with an explanation), and 1 when a target
failed to load or plan. Dry-run is the recommended way to inspect what a command will do before committing to
it.

The diff itself is implemented and shared: `internal/preview` turns the current bytes of one file and its planned
bytes into one standard unified diff, so both commands print the same presentation from the same code. Its output is
deterministic — no timestamps, no colors, no locale, and no external tools — and it preserves the byte-level details
the preservation guarantees cover: line endings, a byte-order mark, blank lines, Unicode text, and a missing final
newline, which it marks with the conventional line. Identical bytes produce no output at all, which is the same
condition as step 6 of section 4.4 performing no write.

`internal/workflow` is the orchestration around it: `Annotate` and `Strip` select once, load and plan each selected
file independently, and pass every accepted plan through one gate, so a plan that changes no byte is neither diffed
nor written and an unchanged file is never touched. A dry run stops at the diff and creates no file of any kind, and
a real run publishes through `internal/writeback` with the same conflict detection for both commands. Each file is
reported on its own — display path, whether it would or did change, the diff, ownership findings, parse diagnostics,
placement skips, hard-link reports, and a per-file failure — and a failure on one file never suppresses the results
of the others. A snapshot the rules will not modify is skipped as a whole file and reported with its reason, which
leaves the run clean; a declined placement request is narrower and still leaves the file processed, and a near-miss is
informational and does not by itself skip anything (section 4.3). The public `annotate` and `strip` commands print
this report, and `gobigo annotate` supplies the requests through `internal/annotationplan` over the clean snapshot.

### 4.9 Conflict detection and atomic writes

Both `annotate` and `strip` use the same write path.

- **Conflict detection.** Before writing, each command re-reads the target file and compares its content hash
  against the bytes it analyzed and planned against. If the file changed in between — an editor save, a
  formatter, a concurrent process — the write for that file is aborted and reported as a conflict; no partial
  state is left behind. This is a check-at-write guard, not a file lock: the window between check and rename is
  minimized but cannot be made atomic across processes, and the design prefers reporting a rare conflict over
  risking a stale write.
- **Atomic write.** The new content is written to a temporary file in the same directory and renamed over the
  target, preserving the file's permission bits. A failed write leaves the original file untouched.
- **Per-file independence.** Each selected file is planned, checked, and written independently. A conflict or
  failure on one file does not roll back or block the others; the run reports the failure and exits non-zero.
- **Hard links.** The rename replaces the directory entry, so a target that is hard-linked keeps its other
  names pointing at the old content. This is inherent to atomic rename and is reported when a target's link
  count is greater than one.

### 4.10 Strip independence from analysis

`strip` requires only a successful syntax parse of each selected file. It does not require type checking,
dependency resolution, module context, or any complexity analysis: ownership is decided purely by the grammar.
This holds for **file targets and package targets alike** — stripping a package directory or a recursive
pattern removes owned units from each selected file without loading the package's dependencies.

Stripping a file whose dependencies are unresolvable, or whose annotations were generated by a different tool
version, therefore always works. Files with syntax errors are refused by both `annotate` and `strip`
(section 5.4, case 17), because the parser cannot guarantee a trustworthy comment map for them.

## 5. Source preservation and safety

### 5.1 Guarantees

The annotation subsystem must provide these guarantees for supported source files:

1. **Byte-exact round trip.** Annotating and stripping an otherwise unchanged supported file restores its
   original bytes exactly, including whitespace, line-ending style, BOM, and final-newline state.
2. **Idempotency.** Repeated annotation with identical inputs and configuration is a no-op after the first
   application (section 4.4, step 6).
3. **Developer comment integrity.** Existing developer comments remain intact, byte-for-byte, in position and
   content.
4. **No executable-token rewriting.** Annotations never modify, split, merge, or reorder executable source
   tokens.
5. **Whitespace preservation.** Whitespace outside generated annotation insertions is preserved. The only
   non-comment line a block insertion may add is its generated separator, whose ownership is declared by the
   block's `end:sep` marker and validated at removal time (section 5.2).
6. **Documentation-association integrity.** A generated annotation never becomes, or joins, a declaration's
   documentation comment.
7. **Modification isolation.** File modification is confined to explicitly selected targets (sections 5.7
   and 6).
8. **Skip, don't force.** Unsafe annotation placements are skipped and explained rather than forced into the
   source.

### 5.2 Insertion and removal byte model

Annotation is implemented as **minimal, offset-based line insertions**, not as source regeneration.

**What `annotate` inserts.** For each target, the planner computes an ordered list of insertions. Each
insertion is a byte offset (a line start) and a byte range to insert:

- **Owned lines.** Each owned line is `<indentation>` + `//` + one space + the form's marker + `␣` + payload +
  a line terminator.
- **Generated separator.** At a **declaration target**, the block's last owned line is `// gobigo:end:sep`,
  and the insertion appends exactly one blank line — a line consisting of the terminator alone — after it.
  That blank line is the separator the marker declares ownership of. Statement targets get no separator; a
  block that generates no separator is closed by a plain `// gobigo:end`.
- **Line terminators.** Each inserted line uses the line ending of the immediately preceding source line. An
  insertion before the first line uses the file's dominant line ending. A leading byte-order mark, if present,
  is preserved, and the tool never inserts within the first three bytes of a file.
- **No other byte changes.** No existing line is edited, split, joined, re-indented, or re-terminated. The file
  is never passed through `gofmt` or an AST printer as part of annotation; reprinting can change unrelated
  whitespace and comment placement and would violate guarantees 3 and 5.

**Why the separator exists.** Go attaches a comment group to the declaration that immediately follows it. A
block inserted directly above a declaration would therefore become that declaration's documentation comment —
polluting the godoc of an already documented declaration, and manufacturing documentation for one that had
none. A single blank line breaks the comment group and prevents this. Verified with `go/parser`: without the
separator the generated block merges into the `Doc` of the following function *and* of a struct field; with it,
the `Doc` of every declaration is byte-identical to the un-annotated file.

**Separator ownership.** A separator's ownership is explicitly declared by the block's end marker and
validated against the actual bytes at removal time; it is never inferred from adjacency:

- `// gobigo:end` closes a block and generates no separator. For each such **valid block**, `strip` removes
  the byte range from the start of its `begin` line to the end of its `end` line, and nothing after it.
- `// gobigo:end:sep` closes a block and declares ownership of exactly one empty separator line — the single
  empty line immediately following the marker. `strip` removes the block's owned lines plus that separator
  only when the following line is validated to be empty (a line consisting of the terminator alone).
- An `end:sep` marker whose following line is not empty, or does not exist, makes the block malformed: the
  whole file is skipped for modification and every byte is preserved (sections 4.3 and 4.5).
- For each **valid compact line**, `strip` removes that single line.
- `strip` removes nothing else. In particular it never removes a blank line that no `end:sep` marker claims:
  a developer blank line following a plain `end` block is preserved byte-for-byte.

The placement invariant still holds: **the original line immediately following a declaration-target insertion
point is never blank.** Insertion points are the first line of a leading comment group, the first line of a
declaration, or the first line of a statement — none of which is blank. If that invariant were ever violated,
the placement is skipped under rule P7 rather than annotated without a separator. Consequently, in a file
produced by GoBigO, the only empty line directly beneath an owned `end:sep` line is the separator its marker
declares.

The residual consequence is documented and accepted: a developer who hand-writes a valid block closed with
`end:sep` and follows it with their own blank line loses that blank line on `strip`, because the marker
declares ownership of it. A hand-written block closed with a plain `end` loses nothing. This is the same class
of consequence as a hand-written grammar-matching compact line being removed (section 4.6), and it is the only
case in which `strip` removes a non-comment line.

**Byte-exactness.** `annotate` performs no byte change other than the insertions above, and `strip` removes
exactly those inserted byte ranges. Therefore `strip(annotate(x)) == x` for every supported `x`. Verified
against disposable fixtures for LF, CRLF, missing final newline, UTF-8 BOM, and mixed line endings; all five
round-tripped byte-identically (SHA-256 equality).

**gofmt stability.** Insertion positions are chosen so that the annotated file remains gofmt-stable: if the
original file is gofmt-clean, the annotated file is gofmt-clean too (test `FMT-1`). Blank lines between
declarations, inside type bodies, and between statements are preserved by `gofmt`, so the separator does not
disturb formatting in general. Trailing-comment alignment is not the only position `gofmt` does not preserve,
however. Two are, and the planner refuses each with an explanation rather than reformatting (guarantee 8):

- **Aligned trailing comments.** `gofmt` widens the gap before each comment so consecutive comments line up, and
  a generated line carries no trailing comment of its own, so an insertion between two such lines splits the run
  and `gofmt` then re-aligns each half on its own, changing bytes the insertion must not touch. The planner
  refuses any placement whose anchor line and preceding line both carry a trailing comment.
- **Adjacent top-level declarations.** `gofmt` keeps a run of consecutive top-level declarations tight, so a
  separated summary block and its separator placed between two of them makes `gofmt` insert a blank line before
  the block, changing bytes the insertion must not touch. The planner refuses any file-scope declaration whose
  anchor line is preceded by a content line. A local declaration statement is unaffected, because `gofmt` does
  not enforce blank-line separation between the statements of a function body.

These are the positions the planner can identify, and a placement rule could still miss one. A final
formatter-based safeguard therefore runs once per changed file for originally gofmt-clean source: if the
annotated candidate is not gofmt-stable, the insertion is refused and the original bytes are preserved. The
formatter is the oracle and never a source of replacement bytes, and an original the formatter would already
change is outside the guarantee. Conservative skips are reported rather than reformatted, and the placements
that remain safe still land. Stability is verified against the standard library's formatter and against the
project's `gofmt -s` convention; the two agree, because simplification rewrites expression tokens and never reads
a comment.

### 5.3 Placement rules

- **P1 — Whole lines only.** Generated annotations are inserted as complete lines at line granularity; no
  generated comment ever shares a line with source code or with an existing comment. A generated annotation is
  never a trailing comment.
- **P2 — Statement and declaration boundaries only.** An insertion goes immediately before the first line of a
  statement, declaration, spec, field, method, or control structure, or before a block's opening line. Never
  inside a statement's token span: not inside a multiline expression, composite literal, call argument list,
  or `for` header (section 5.4, case 18).
- **P3 — Never inside a leading comment group.** A comment group (documentation comment, directives) stays
  attached to the declaration it precedes. A declaration summary block is inserted **above the entire leading
  comment group**, followed by exactly one generated separator line, so the original group remains intact and
  continues to serve as the declaration's documentation.
- **P4 — Directive zones are untouchable.** No insertion occurs between a `//go:` directive (or build
  constraint, line directive, cgo preamble comment, or `//export` directive) and the declaration it governs,
  and none occurs in the file-header zone above the package clause.
- **P5 — Indentation matches the target.** Compact and block annotations are indented to the target's
  indentation level.
- **P6 — Line endings, BOM, and final-newline state follow the file** (section 5.2).
- **P7 — Skip and explain.** When no safe placement exists for a target, the target is skipped and the skip is
  reported with the reason. Forcing an unsafe placement is never acceptable.
- **P8 — Generated and vendored files are excluded by default**, using the `Code generated ... DO NOT EDIT.`
  header convention and well-known generated-file patterns; explicit selection of such a file is required to
  annotate it.
- **P9 — Multiple statements on one line.** A line carrying several statements receives at most one annotation
  covering the line as a whole, or is skipped; the line is never split to give each statement its own
  annotation.
- **P10 — Labeled statements.** A label and its statement are treated as one unit; an annotation is inserted
  before the label line, never between a label and its statement.
- **P11 — Existing inline comments are untouched.** When a target already carries a trailing comment, the
  generated annotation is still inserted as a preceding whole line; the existing comment is not moved, merged,
  or removed.
- **P12 — Never create or join a documentation comment.** A declaration-target block is never inserted
  immediately above a declaration unless it is closed by `end:sep` and its generated separator is placed
  after it, and a compact annotation is never used at a declaration target. If the separator cannot be
  placed, the target is skipped.
- **P13 — Never separate an exemption directive from its target.** A valid `//gobigo:skip-check <reason>`
  directive binds to the syntax on the line immediately below it, so an insertion at that boundary would
  break the binding and silently drop the developer's exclusion. No generated line is placed there; the
  request is skipped and reported with the reason (P7). Only a standalone, valid directive counts: a
  malformed attempt binds to nothing, and a directive-shaped comment sharing its line with other content is
  not standalone. Directive positions come from the parser's comment map rather than a scan of the bytes, so
  lookalikes inside strings and block comments guard nothing, and no generated line can be mistaken for a
  directive because none of the section 2.2 forms states this token.

### 5.4 Go-specific cases

| # | Case | Handling |
| --- | --- | --- |
| 1 | Package comments and documentation comments | P3 and P12: summaries go above the whole leading group followed by a separator, so godoc associations are unchanged. The package clause zone and package documentation are otherwise excluded from insertion (P4). |
| 2 | Build constraints (`//go:build`, `// +build`) | The header zone above the package clause is never modified (P4); insertions cannot disturb the constraint's required position and blank-line separation. |
| 3 | Compiler directives (`//go:noinline`, `//go:linkname`, and similar) | Treated as part of the leading comment group: P3 inserts above the whole group; P4 forbids inserting between a directive and its declaration. |
| 4 | `go:generate` and `go:embed` directives | Same as case 3. These directives must remain adjacent to the declaration they govern; a naive insertion between directive and declaration would break code generation or embedding, so P4 makes that placement impossible. |
| 5 | Line directives (`//line`) | See case 19. |
| 6 | Generated source files | Excluded by default (P8); annotating a generated file requires explicit selection and is reported as such. |
| 7 | Labels and `goto` | P10: annotate before the label; comments do not alter `goto` semantics; the position caveat of section 5.6 applies to code after the insertion. |
| 8 | Multiple statements on one line | P9: one whole-line annotation or skip; the line is never rewritten. |
| 9 | Multiline expressions | P2: the annotation goes before the expression's first line; expression-level detail is folded into the enclosing statement's annotation (section 5.5). |
| 10 | Composite literals | Same as case 9: annotate the enclosing statement, never inside the literal. |
| 11 | Initializer and post statements in control structures (`for i := 0; i < n; i++`) | The init and post statements are part of the header; a single annotation before the `for` line covers the structure (P2). |
| 12 | Raw string literals containing apparent annotation markers | Ownership is evaluated against the parser's comment list (section 4.2); marker-like text inside a raw string is not a comment, is never owned, and is never stripped. Verified: `go/parser` recognizes zero comments in a raw string containing a complete marker-like block. |
| 13 | Existing inline comments | P11: untouched; generated annotations are separate preceding lines. |
| 14 | CRLF and LF line endings | Inserted lines follow the preceding line's ending (section 5.2); the round trip is byte-exact for either style, and mixed-ending files are handled per insertion. |
| 15 | UTF-8 source text | Insertions are byte-level operations on comment lines; the file is never re-encoded, and a BOM is preserved (section 5.2). |
| 16 | Files without a final newline | The final-newline state is part of the original bytes and is restored exactly; insertions occur at statement boundaries inside the file and do not change the last line's terminator. |
| 17 | Syntactically invalid or partially parseable source | `annotate` and `strip` both refuse to write and report the parse errors. The parser may return a partial AST with errors; because comment ownership and placement cannot be trusted on a partial parse, no speculative edits are made. |
| 18 | Insertion inside a token span | Never permitted (P2). The excluded interiors are enumerated in section 5.4a. |
| 19 | Physical versus logical source positions | `go/token.Position` can be logical (adjusted by line directives) or physical. The tool operates exclusively in physical byte offsets and physical line numbers — raw offsets or `token.File.PositionFor(pos, false)` — and never uses `//line`-adjusted positions, nor emits, modifies, or removes `//line` directives. An insertion shifts every physical position after it, so any target whose position falls within a region governed by a `//line` directive is skipped and reported; a file whose structure is dominated by line directives is reported as unsupported rather than annotated. |
| 20 | cgo preambles | The comment group immediately preceding `import "C"`, and any `//export` or `//goroutine` directive, form a protected zone under P4: no insertion occurs inside or immediately adjacent to it, and `import "C"` never receives an annotation that would separate it from its preamble. A file whose only eligible targets lie inside the preamble zone is skipped with an explanation. |

### 5.4a Never-insert interiors

Rule P2 excludes every interior of a syntactic span. The following are never insertion points, and a target
whose only candidate position is one of them is skipped under P7:

- inside any expression, including operand interiors, binary-operator operands, conversions, index and slice
  expressions, and call argument lists;
- inside a composite literal's element list, key/value pairs, or braces;
- inside a `for`, `if`, `switch`, `select`, or type-`switch` header, including its init, condition, post, and
  clause expressions;
- inside a type specification's underlying type, including struct field lists, interface method lists, type
  parameter lists, and constraints — insertion immediately *before* a field or method is allowed;
- inside a function type's parameter or result lists;
- inside an import specification list;
- inside a `go` or `defer` statement's call expression;
- inside a `case` or `default` clause list, between a clause keyword and its statement.

The positive statement of the rule: **insertion points are exactly the first line of a statement, declaration,
spec, field, method, or leading comment group.** Everything else is excluded.

### 5.5 Expression-level analysis

Some analysis results describe an expression or subexpression rather than a whole statement — the cost of
`values[i] * b[j]` inside a larger assignment, for example. Inserting a standalone comment directly before or
inside such an expression is frequently unsafe: P2 forbids insertions inside a statement's token span, and
splitting a multiline expression to host a comment would rewrite the source's structure.

The representation is therefore **anchored at the enclosing statement**:

- At `expressions` and `educational` detail levels, a statement with subexpression results receives **one**
  block annotation before the statement (P2 and P3 still apply). One annotation per target is normative.
- Each subexpression result is a `Subexpression:` field whose value identifies the expression by its source
  text, followed by continuation lines carrying that subexpression's local, inclusive, or cumulative cost. A
  later `Subexpression:` field starts a new group. This keeps multiple subexpression results inside a single
  owned unit without restructuring the source.
- At compact levels, the statement's single-line annotation summarizes the whole-statement result only;
  subexpression detail exists in the block form and in terminal reports, never by restructuring source.
- The tool explicitly reports any expression-level region it skipped for lack of a safe placement (guarantee
  8), so the operator knows the detail was computed but not inserted.

Source is never restructured merely to place a comment.

### 5.6 Source positions and runtime observability

Inserting comment lines changes the file's line numbering. The design must not claim that annotation preserves
every observable runtime property. Specifically, after annotation:

- Debugger breakpoints and watch expressions attached by line number can shift.
- `runtime.Caller` results, panic stack traces, and profiler line attribution reflect the new line numbers.
- Coverage tools and any external tooling that maps line numbers to source will observe shifted positions.
- The executable token stream and semantic AST must remain unchanged, and P3 and P12 preserve developer
  documentation associations. Generated comments and source positions themselves change.

**Semantic equivalence checking.** Because positions move, equivalence between an annotated file and its
original cannot be established by comparing positions. The specified comparison is:

1. Parse the original and actual annotated bytes with `go/parser` in `parser.ParseComments` mode. Do not
   strip or reparse a cleaned version of the annotated source for this comparison.
2. Compare their token streams, excluding comments and source positions but retaining inserted semicolons.
3. Compare their ASTs structurally, ignoring source-position and comment fields, not semantic tokens.
4. Independently compare the actual parsed `Doc` and `Comment` associations of corresponding nodes. No
   generated annotation may appear in those associations, and original comment text must remain associated
   with the same node. A mismatch is a failed placement check.
5. Separately strip the annotated bytes and compare the result byte-for-byte against the original to test
   round-trip preservation (section 5.2). A successful round trip does not imply safe annotated placement.

These checks are to be implemented in the test package using only the standard library; no comparison
dependency is required. Where exact positions matter, a `//line` directive can re-anchor them, but introducing
or adjusting line directives is the developer's decision, never the tool's. This caveat is stated in the
[command-line interface](cli.md) and must appear in `annotate` output for every file it modifies.

### 5.7 Read-only loading and modification scope

- **Read-only package loading.** Loading a package for analysis must not modify the project, including
  `go.mod`, `go.sum`, and dependency source. `-mod=readonly` prevents automatic changes to `go.mod` but
  is not by itself a guarantee against changes to `go.sum` or other filesystem writes. The loading mechanism
  must enforce project-file preservation rather than rely solely on this flag. External module and build
  cache activity may occur; cache writes are distinct from authorization to modify project or dependency
  source (section 6.2). When safe resolution is unavailable, report the gap and proceed with partial
  analysis (section 6.3) rather than edit module files or dependency source.
- **Symbolic links.** A target that is a symbolic link is reported and skipped by default: writing through a
  symlink could modify a file outside the selected scope, which would violate modification isolation.
  Recursive patterns do not traverse symlinked directories, consistent with Go tooling. Hard links are handled
  as described in section 4.9.
- **Strict modification scope.** The only files written are the explicitly selected, resolved, deduplicated,
  non-symlink regular files. Inspecting a dependency, sibling, or imported file for analysis never authorizes
  writing it.

Status: the read-only commands honour all three. `analyze`, `explain`, and `check` load each selected file once
through the read-only loader, write nothing, and never route a file through a write workflow to analyze it; a
symbolic link is a notice and is never followed, and a file outside the selected set is never read.

### 5.8 Scope limit

GoBigO's source modification is limited to inserting and removing its own annotations. It is **not** a
refactoring, formatting, codemod, or general-purpose source rewriting framework, and no feature may justify
rewriting executable source. Where a transformation would require rewriting code, the correct outcome is a
reported skip.

## 6. Target selection

Target selection is shared by `analyze`, `explain`, `check`, `annotate`, and `strip`, and preserves the requirements
established in the concept document.

Status: `analyze`, `explain`, `check`, `annotate`, and `strip` are implemented and use it once per invocation over the
current directory, reporting every diagnostic and notice selection produces. `analyze`, `explain`, and `check` use the
selection read-only; `annotate` and `strip` use it to limit writes to the selected, eligible files.

### 6.1 Target forms and deduplication

- **Single file:** an explicit `.go` path, relative or absolute.
- **Multiple explicit files:** several paths in one invocation; each is planned and written independently and
  atomically.
- **Standalone files outside Go modules:** a lone `.go` file with no `go.mod` or Git metadata is a valid
  target; analysis falls back to supported syntax-based results and reports the missing type information as a
  limitation (section 6.3).
- **Package directories:** a directory path selects the package's Go files in that directory.
- **Recursive package targeting:** `./...` selects packages recursively, excluding directories the Go tool
  itself ignores and not traversing symlinked directories (section 5.7).
- **Deduplication:** overlapping targets (a file listed explicitly and again via its package or pattern) are
  resolved to one file each, selected by canonical path; each file is annotated at most once per invocation.
- **Invalid targets:** an explicit path that does not exist or is not a Go file produces an actionable error
  and no writes for that target.

### 6.2 Analysis scope versus modification scope

The two scopes are strictly separated:

- **Analysis scope** may include anything the loader needs to resolve symbols and types: module dependencies,
  sibling packages, imported files. It is read-only by construction (section 5.7).
- **Modification scope** is exactly the resolved, deduplicated set of selected target files. Inspecting a
  dependency for analysis never implicitly authorizes modification of that dependency. A selected file that
  calls a sibling function may cause the sibling to be loaded and analyzed; the sibling is never written.

Modification isolation is verified by test `ISO-1` in section 9.

### 6.3 Partial analysis

When dependencies cannot be resolved — a standalone file, a missing module, an unresolved import — the
analysis proceeds on what is supported and reports the gap:

- Resolved results are produced normally; unresolved calls become `unknown` results with reasons (section
  3.5), never silent constant-time assumptions. The two modeled `math/bits` operations of section 7.8 are
  the one exception, and their result is conditional rather than established.
- `annotate` still writes annotations for the selected files, including explicit `unknown` results, because an
  honest unknown is a valid annotation. A future configuration option may restrict writing to
  `established`-only output; the default is to record what is known and mark what is not.
- The report distinguishes "analyzed with limitations" from "failed," and exits accordingly.

## 7. Examples

The examples use the placement and ownership rules above. Sections 7.3, 7.5 and 7.7
distinguish the supported search cases, loop counts and optimization guidance from
proposed output.
The cost model counts logical input size and treats fixed-width scalars as constant storage.

Code examples are rendered with four-space indentation for readability. Real Go source is conventionally
tab-indented, and the verification fixtures behind section 7.1 used tabs; indentation is irrelevant to the
ownership grammar and to the byte model, which operate per line.

### 7.1 Round trip: before, annotated, stripped

**Before.** These are the original bytes, and what `strip` must restore exactly:

```go
package demo

// Sum adds every element of values and returns the total.
func Sum(values []int) int {
    total := 0
    for _, v := range values {
        total += v
    }
    return total
}
```

**Annotated** (`annotate --detail=statements`). The summary block sits above the documentation comment group,
followed by one generated separator line, per P3 and P12:

```go
package demo

// gobigo:begin
// gobigo| Function: Sum
// gobigo| Input size: n = len(values)
// gobigo| Time: Θ(1 + n)
// gobigo| Additional space: Θ(1)
// gobigo| Output space: Θ(1)
// gobigo| Total space: Θ(1 + n)
// gobigo:end:sep

// Sum adds every element of values and returns the total.
func Sum(values []int) int {
    // gobigo Time: Θ(1)
    total := 0
    // gobigo:begin
    // gobigo| Input size: n = len(values)
    // gobigo| Time: Θ(1 + n)
    // gobigo| Iterations: n (per execution)
    // gobigo:end
    for _, v := range values {
        // gobigo:begin
        // gobigo| Input size: n = len(values) at range entry
        // gobigo| Time: Θ(1)
        // gobigo| Cumulative time: Θ(n)
        // gobigo| Executions: n (per execution)
        // gobigo:end
        total += v
    }
    // gobigo Time: Θ(1)
    return total
}
```

**Stripped.** `strip` removes the declaration summary, its separator, the two statement blocks and
the two compact annotations. The original source is restored byte for byte.

```go
package demo

// Sum adds every element of values and returns the total.
func Sum(values []int) int {
    total := 0
    for _, v := range values {
        total += v
    }
    return total
}
```

The example uses the default `statements` level. The loop executes `n` additions, each costing
`Θ(1)`. Including loop setup gives `Θ(1 + n)` time. The accumulator, range state and current
element take constant working storage. The returned integer occupies constant output space.
Total logical space is `Θ(1 + n)` because the input contributes `n` elements. Spare capacity
does not count. A nil or empty slice still requires the fixed working storage and result.

### 7.2 Constant-time declarations and assignments

Proposed behavior; not implemented.

```go
    // gobigo Time: Θ(1) | Additional space: Θ(1)
    total := 0

    // gobigo Time: Θ(1) | Additional space: Θ(1)
    product := a * b
```

Fixed-width arithmetic and scalar declaration are constant-time under the cost model; `product := a * b`
allocates no retained storage beyond the constant-size result.

### 7.3 Linear traversal with early return and input-dependent paths

For this exact scan, `annotate --detail=summary` writes the following block. The two case fields
share one definition of the input size and one assumption about `len`.

```go
// gobigo:begin
// gobigo| Function: FirstIndex
// gobigo| Input size: n = len(values)
// gobigo| Time (best): Θ(1) (conditional)
// gobigo| Time (worst): Θ(1 + n) (conditional)
// gobigo| Assumptions: the predeclared len is not shadowed by a declaration in another file of the
// gobigo+ same package, which this analysis cannot read
// gobigo:end:sep

func FirstIndex(values []int, target int) int {
    for i := 0; i < len(values); i++ {
        if values[i] == target {
            return i
        }
    }
    return -1
}
```

| Input | Comparisons | Loop guard evaluations | Return |
| --- | --- | --- | --- |
| Empty slice | 0 | 1 | `-1` |
| First match at index `k` | `k + 1` | `k + 1` | `k` |
| No match | `n` | `n + 1` | `-1` |

For a nonempty slice, a match at the front takes one comparison. A first match at the last
element and an absent target each require all `n` comparisons. Only the miss reaches the failed
guard and final return. Every step costs constant time. The leading one in `Θ(1 + n)` accounts
for fixed work even on an empty slice.

`analyze` and `explain` report the cases on the function. A sibling file could shadow `len`.
Neither case supplies a single established time for `check --max-time=constant`, so the verdict
remains inconclusive.

**Planned statement counts.** The loop and equality test would each report a total of zero
for an empty slice and one to `n` for a nonempty slice. The return inside the loop would
report zero or one execution in total. These counts are separate from the existing
per-execution costs and are not emitted for this shape yet.

### 7.4 Logarithmic iteration

The loop reports exact counts for the assignment and comparison. The assignment reports its cost per execution
and its total over one entry into the loop. The following example shows the output from
`annotate --detail=statements` with four spaces per indentation level.

```go
package demo

// gobigo:begin
// gobigo| Function: Halve
// gobigo| Input size: N = max(1, n)
// gobigo| Time: Θ(1 + log₂ N)
// gobigo:end:sep

// Halve divides n by two while n is greater than one.
func Halve(n int) int {
    // gobigo:begin
    // gobigo| Input size: N = max(1, n) at loop entry
    // gobigo| Time: Θ(1 + log₂ N)
    // gobigo| Iterations: ⌊log₂ N⌋ (per execution)
    // gobigo| Evaluations: ⌊log₂ N⌋ + 1 (per execution)
    // gobigo:end
    for n > 1 {
        // gobigo:begin
        // gobigo| Input size: N = max(1, n) at loop entry
        // gobigo| Time: Θ(1)
        // gobigo| Cumulative time: Θ(log₂ N)
        // gobigo| Executions: ⌊log₂ N⌋ (per execution)
        // gobigo:end
        n /= 2
    }
    // gobigo Time: Θ(1)
    return n
}
```

Reading the example:

- `Input size` precedes `Time` in both blocks, in the canonical order of section 2.8. The declaration states the size
  over one invocation of it, and the loop states it `at loop entry` — the moment the loop's own size was taken, the
  way a range loop states its size `at range entry`. N is the value the declaration's own fixed-width integer
  parameter held at that moment, clamped from below at one: a zero, one, or negative entry runs the body zero times
  and evaluates the guard once, since `⌊log₂ 1⌋` is zero.
- `Iterations` and `Evaluations` are emitted for the loop alone: exactly `⌊log₂ N⌋` body executions and exactly
  `⌊log₂ N⌋ + 1` condition evaluations per entry into it, each with the mandatory scope qualifier `per execution`.
  They are frequencies, not bounds, and they never become one.
- The bound `Θ(1 + log₂ N)` is proved separately from the counts, from the loop's own two operations: one fixed setup,
  then one condition evaluation and one halving step per body entry, at unit cost for fixed-width integer operations.
  Unit cost is what makes the growth the numeric value the parameter holds and not the length of an encoding of it,
  and a particular fixed-width Go type's range is finite.
- The halving assignment is a direct statement of that proved body, so it states the size `at loop entry`, its own
  `Θ(1)`, and the cumulative work of one entry into the loop: `Θ(log₂ N)` over exactly `⌊log₂ N⌋` executions. Its
  `per execution` scopes `Executions` to one entry into the enclosing loop, as section 3.7 defines it.
- Nothing else in the file gains a logarithmic cost: a loop the rules do not
  recognize, a loop whose body the rules cannot cost, or a declaration the lift refuses is annotated with whatever the
  ordinary composition established for it, `unknown` included.
- The lift is narrow by design. The loop must be the body's first statement, so nothing can change the parameter
  before the loop is reached, and the one statement that may follow it is an ordinary return of the same parameter or
  an integer literal. A preceding reassignment, a return before the loop, a second loop beside it, a mixed body, a
  function literal, or a declaration the checker reported a problem in keeps the declaration at whatever the ordinary
  composition reports.
- `gobigo explain` states the same bound with the evidence behind it, and the two counts under `halving counts` at
  the loop statement's own position. `gobigo check --max-time=constant` reads the proved bound: the declaration above
  is a proven exceedance of the constant budget, the run reports needs improvement, and the exit status is 2. A shape
  the proof does not cover stays inconclusive.

For `Halve(8)`, the assignment runs three times and the comparison runs four times. For `Halve(0)`, the assignment
does no work and the comparison runs once. The analyzer records both totals in `Result.Cumulative` on the
corresponding operations. The assignment's is the annotation above, and the comparison's stays in `gobigo explain`,
where the loop already reports its count as `Evaluations`. Section 3.7 defines their scope and bounds.

### 7.4a One direct halving recursion

For the [halving example](analysis.md#one-halving-recursion), `annotate --detail=statements`
produces this output, shown with four spaces per indentation level.

```go
package demo

// gobigo:begin
// gobigo| Function: Depth
// gobigo| Input size: N = max(1, n)
// gobigo| Time: Θ(1 + log₂ N)
// gobigo| Additional space: Θ(1 + log₂ N)
// gobigo| Output space: Θ(1)
// gobigo| Stack space: Θ(1 + log₂ N)
// gobigo:end:sep

// Depth counts the halvings of n down to one.
func Depth(n int) int {
    // gobigo:begin
    // gobigo| Time: unknown (conditional execution is not supported; how many times a branch runs
    // gobigo+ depends on the condition's value, which this analysis does not evaluate)
    // gobigo:end
    if n <= 1 {
        // gobigo Time: Θ(1)
        return 0
    }
    // gobigo:begin
    // gobigo| Time: unknown (return is not a supported constant-time operation: the call to Depth is
    // gobigo+ not a supported operation; this file declares it, but its declaration is not a scalar
    // gobigo+ leaf, so no constant cost is established for it)
    // gobigo:end
    return 1 + Depth(n/2)
}
```

The input size is the parameter value at invocation, clamped at one. The declaration includes
the cost of all recursive calls. Its summary has no loop counters. The statement-level results
remain independent, so the recursive return keeps its own unknown cost. The constant-time
budget reports the declaration as over budget with exit status 2.

Each non-base call waits for its child and adds one after the child returns. At the deepest
point, `1 + ⌊log₂ N⌋` logical frames are active, including the base case. Each occupies constant
logical storage, so `Stack space` is `Θ(1 + log₂ N)`. The `Additional space` field already includes
that storage. Only the returned integer contributes to `Output space`.

### 7.5 Nested loops over independent input collections

GoBigO recognizes the following indexed product inside the complete declaration shown below.
Its time bounds and counts assume that `len` denotes the built-in function. The corresponding pair
of slice ranges needs no such assumption.

```go
for i := 0; i < len(a); i++ {
    for j := 0; j < len(b); j++ {
        total += a[i] * b[j]
    }
}
```

The two collections have independent sizes `n = len(a)` and `m = len(b)`. Applying the section 3.7 accounting:

| Quantity | Value |
| --- | --- |
| Outer condition evaluations | `n + 1` |
| Outer iterations (inner loop entries) | `n` |
| Inner condition evaluations, per outer iteration | `m + 1` |
| Inner iterations, per outer iteration | `m` |
| Total inner body executions | `n·m` |
| Complete execution cost including loop overhead | `Θ(1 + n·(m+1))` |

So the body's **cumulative** cost is `Θ(n·m)`, the construct's **total inclusive** cost is
`Θ(1 + n·(m+1))`, and the two agree whenever both `n ≥ 1` and `m ≥ 1`. The bound is `Θ(n·m)`, never `Θ(n²)`:
collapsing the independent dimensions would require a stated relationship between `n` and `m`.

Two edge cases the accounting exposes. When `m = 0`, the body executes zero times but the outer condition is
still evaluated `n + 1` times, so the construct costs `Θ(1 + n) = Θ(n)` for `n ≥ 1` — reporting `Θ(n·m)` for
the whole construct would be wrong. When `n = 0` as well, the formula yields `Θ(1)`.

In the [triangular example](analysis.md#equal-pair-scan), the inner loop starts at `i + 1`.
The declaration and outer loop each take `Θ(1 + n²) (conditional)`. Each affected block
defines `n = len(values)` and states the assumption that `len` is the built-in function.
The declaration summary gives the time bound. The first detail levels that add counts are
shown below. A total covers the entire outer traversal.

| Target | Detail | Iterations | Evaluations | Executions | Scope |
| --- | --- | --- | --- | --- | --- |
| Outer loop | `blocks` | `n` | `n + 1` | — | per execution |
| Inner loop | `blocks` | `n·(n - 1)/2` | `n·(n + 1)/2` | — | total |
| Equality test | `blocks` | — | `n·(n - 1)/2` | — | total |
| Increment | `statements` | — | — | `0 to n·(n - 1)/2` | total |

The inner loop and `if` have unknown inclusive time. The increment takes `Θ(1)` each time it runs.

`explain` states the same counts as one result on the outer loop. The outer guard runs `n + 1` times. Each
inner traversal has one final failed guard, giving `n - i` guard evaluations for outer index `i` and
`n·(n + 1)/2` in total. An empty slice skips the inner loop. A singleton requires one inner guard.
The formulas use mathematical integers. The returned counter may overflow without changing
which pairs are compared.

When both the count and time proofs hold, `explain` gives the
[derivation](analysis.md#equal-pair-scan) on the outer loop. At `educational` detail the two
equations share one `Bound` field after any `Subexpression` groups and before `Assumptions`.
The sum counts comparisons, including pairs whose values differ. An empty sum is zero.

For **slice ranges**, `explain` reports the exact counts on the outer statement. There are `n` inner
traversals, `m` inner iterations per traversal and `n·m` inner body executions. A range has no explicit
condition count. Each inner traversal pays for setup, including when `m = 0`.

The inner range costs `Θ(1 + m)` per traversal. Its `Iterations` field counts `m` iterations per outer
iteration, with `m` measured at outer entry.

The function inherits the outer bound when it reaches the pair once and all surrounding work consists of
straight-line, constant-time scalar operations that touch neither slice. Reassigning either slice beforehand
prevents this function-wide proof. The local bound still describes the lengths at outer entry.

At statement detail, `gobigo annotate` produces the following annotations for `Pairs`. Indentation is shown
as spaces.

```go
// gobigo:begin
// gobigo| Function: Pairs
// gobigo| Input size: n = len(xs) and m = len(ys)
// gobigo| Time: Θ(1 + n·(m + 1))
// gobigo:end:sep

func Pairs(xs, ys []int) int {
    // gobigo Time: Θ(1)
    total := 0
    // gobigo:begin
    // gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry
    // gobigo| Time: Θ(1 + n·(m + 1))
    // gobigo| Iterations: n (per execution)
    // gobigo:end
    for _, x := range xs {
        // gobigo:begin
        // gobigo| Input size: m = len(ys) at outer range entry
        // gobigo| Time: Θ(1 + m)
        // gobigo| Iterations: m (per outer iteration)
        // gobigo:end
        for _, y := range ys {
            // gobigo:begin
            // gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry
            // gobigo| Time: Θ(1)
            // gobigo| Cumulative time: Θ(n·m)
            // gobigo| Executions: n·m (total)
            // gobigo:end
            total += x + y
        }
    }
    // gobigo Time: Θ(1)
    return total
}
```

For the indexed pair, `gobigo annotate` includes the precondition on each conditional bound.
The outer loop records its own counts. The `explain` command also reports the inner counts
per outer iteration and the total body work.

```go
// gobigo:begin
// gobigo| Function: Products
// gobigo| Input size: n = len(a) and m = len(b)
// gobigo| Time: Θ(1 + n·(m + 1)) (conditional)
// gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
// gobigo+ same package, which this analysis cannot read
// gobigo:end:sep

func Products(a, b []int) int {
    // gobigo Time: Θ(1)
    total := 0
    // gobigo:begin
    // gobigo| Input size: n = len(a) and m = len(b) at outer loop entry
    // gobigo| Time: Θ(1 + n·(m + 1)) (conditional)
    // gobigo| Iterations: n (per execution)
    // gobigo| Evaluations: n + 1 (per execution)
    // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
    // gobigo+ same package, which this analysis cannot read
    // gobigo:end
    for i := 0; i < len(a); i++ {
        // gobigo:begin
        // gobigo| Input size: m = len(b)
        // gobigo| Time: Θ(1 + m) (conditional)
        // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
        // gobigo+ same package, which this analysis cannot read
        // gobigo:end
        for j := 0; j < len(b); j++ {
            // gobigo Time: Θ(1)
            total += a[i] * b[j]
        }
    }
    // gobigo Time: Θ(1)
    return total
}
```

The proof requires the complete three-statement body above, with two plain `[]int` parameters and one
unnamed `int` result. Parameter and local names can vary. The checker verifies that each access uses
the slice and index from its own guard. Named types, aliases, generic receivers and dependent bounds
fall outside this rule. Ordinary non-generic methods qualify. A conditional time bound leaves a
constant-time budget inconclusive.

### 7.6 Slice allocation and copying

For the slice clone below, `analyze` and `explain` report three conditional measures per invocation.
The frame and slice descriptors require `Θ(1)` additional space. The result contains `n` elements,
giving `Θ(n)` output space. The destination accounts for `Θ(n)` cumulative allocation because
`make` creates one backing store and `copy` writes into it. At zero length both element counts are zero.

The proof assumes that `make`, `len` and `copy` resolve to the built-ins and allocation succeeds.
Time and total space remain unknown.

At every detail level, `annotate` emits this declaration summary. The storage proof supplies
the input size and both assumptions independently of the unknown time bound.

```go
// gobigo:begin
// gobigo| Function: Clone
// gobigo| Input size: n = len(values)
// gobigo| Time: unknown (Clone is not a supported constant-time function: out holds storage that is
// gobigo+ not fixed-width; call to make is not a supported operation; the cost of a call belongs to
// gobigo+ its callee, which this analysis does not read; call to copy is not a supported operation;
// gobigo+ the cost of a call belongs to its callee, which this analysis does not read; and 1 more
// gobigo+ unsupported parts)
// gobigo| Additional space: Θ(1) (conditional)
// gobigo| Output space: Θ(n) (conditional)
// gobigo| Cumulative allocation: Θ(n) (conditional)
// gobigo| Assumptions: make, len and copy resolve to the built-ins; allocation succeeds
// gobigo:end:sep
```

Statement-level space annotations remain **proposed output** and are not generated. No statement of this
declaration carries a space field today, and a `Θ(n)` time bound for this shape is a future target rather
than a claim the analyzer makes.

```go
// proposed statement-level annotations for the same declaration
func Clone(values []int) []int {
    // gobigo Time: Θ(n) | Output space: Θ(n) | Cumulative allocation: Θ(n)
    out := make([]int, len(values))

    // gobigo Time: Θ(n) | Additional space: Θ(1)
    copy(out, values)

    // gobigo Time: Θ(1) | Output space: Θ(n)
    return out
}
```

**The temporary-buffer reference shape.** The allocation-lifetime example in the
[analysis guide](analysis.md#logical-storage) produces this summary at every detail
level. It states modeled logical storage under the shared assumptions and makes no
physical memory or garbage-collection prediction.

```go
// gobigo:begin
// gobigo| Function: Copied
// gobigo| Input size: n = len(rounds) and m = len(values)
// gobigo| Time: unknown (Copied is not a supported constant-time function: the inclusive cost of a
// gobigo+ range loop is not composed)
// gobigo| Additional space: Θ(1 + min(1, n)·m) (conditional)
// gobigo| Output space: Θ(1) (conditional)
// gobigo| Cumulative allocation: Θ(n·m) (conditional)
// gobigo| Assumptions: make, len and copy resolve to the built-ins; allocation succeeds
// gobigo:end:sep
```

### 7.7 Map-based optimization and time-space trade-off

**Advice on the original scan.** For the [equal-pair scan](analysis.md#equal-pair-scan), `explain`
shows the suggestion once on the declaration. At `educational` detail, the declaration block
adds three fields after `Reason`.

| Field | What it explains |
| --- | --- |
| `Improvement` | Counting earlier occurrences in one pass can avoid the pairwise comparisons. |
| `Trade-off` | A fresh table uses one logical entry per distinct value. |
| `Prerequisites` | The caller needs only the count, memory is available and the hashing model applies. |

The suggested time is an expectation under the stated model. The original scan keeps its
own time, assumptions and budget result. No executable code changes.

**Analysis of the map implementation.** The frequency map holds one logical entry per distinct key.
Each new key increases
the live entry count, duplicates update an existing entry and the loop never deletes a key.
For `d` distinct keys, peak working storage is `Θ(1 + d)`. The constant covers the frame,
map header and counter, even with empty input. The returned integer takes `Θ(1)` space.

Here `0 <= d <= len(values)`. If the parameter is named `d`, the report uses `k` for the distinct
count. The estimate assumes built-in `make` and successful allocation. It counts logical entries,
so it needs no hashing assumption. Time, physical map storage and total space remain unknown.

At every detail level, `annotate` emits this declaration summary, and `analyze` and `explain` report the same
two measures with the size and the shared condition stated once.

```go
// gobigo:begin
// gobigo| Function: CountEqualPairs
// gobigo| Input size: d = number of distinct values in values, 0 <= d <= len(values)
// gobigo| Time: unknown (CountEqualPairs is not a supported constant-time function: seen holds
// gobigo+ storage that is not fixed-width; call to make is not a supported operation; the cost of a
// gobigo+ call belongs to its callee, which this analysis does not read; the inclusive cost of a
// gobigo+ range loop is not composed)
// gobigo| Additional space: Θ(1 + d) (conditional)
// gobigo| Output space: Θ(1) (conditional)
// gobigo| Assumptions: make resolves to the built-in; allocation succeeds
// gobigo:end:sep
```

**Proposed, expected time and optimization guidance.** The educational form below reports the map version's
cost as an **expected** bound under the uniform hashing cost model named in `Assumptions` — tagged
`conditional` because it holds **only** under that model — and reports the worst case as `unknown`, because
the Go language specification guarantees no worst-case bound for map operations and a real implementation may
degenerate. The per-statement annotations carry the same distinction explicitly through the `Time (expected)`
label. Reporting an unqualified `O(1)` for a map operation, or inventing a worst-case bound the language does
not promise, would teach an unsupported classification.

```go
// gobigo:begin
// gobigo| Function: CountEqualPairs
// gobigo| Input size: n = len(values), d = number of distinct values, d <= n
// gobigo| Time (worst): unknown (no language-guaranteed bound; depends on
// gobigo+ the runtime's hashing implementation)
// gobigo| Time (expected): O(n) (conditional)
// gobigo| Additional space: O(d)
// gobigo| Assumptions: uniform hashing cost model; keys are comparable; no
// gobigo+ adversarial key distribution.
// gobigo| Limitations: expected map cost is a cost-model assumption, not a
// gobigo+ Go language guarantee; the language specifies no worst-case
// gobigo+ bound for map operations.
// gobigo| Improvement: replaces the pairwise scan's Theta(n^2) comparisons
// gobigo+ with a single pass, trading O(d) memory for the time improvement.
// gobigo| Trade-off: O(d) additional storage; the expected-time gain holds
// gobigo+ only under the stated cost model.
// gobigo| Prerequisites: values are comparable; the expected-cost model is
// gobigo+ acceptable.
// gobigo:end:sep

func CountEqualPairs(values []int) int {
    seen := make(map[int]int)
    count := 0
    for _, v := range values {
        // gobigo Time (expected): O(1) (conditional) | Cumulative time: O(n) (conditional)
        count += seen[v]
        // gobigo Time (expected): O(1) (conditional) | Cumulative time: O(n) (conditional)
        seen[v]++
    }
    return count
}
```

### 7.8 Unresolved function calls

An unresolved call keeps its own explanation. A supported argument remains visible in `explain`
even when GoBigO cannot establish the total cost. The following line illustrates the intended format.

```go
    // gobigo Time: unknown (fetch is not analyzed)
    result := fetch(x)
```

A direct call to a same-file scalar leaf can carry an established `Θ(1)` bound when evaluating the
argument also takes established constant time. The checker must resolve the function object.
The [reference example](analysis.md#one-call-one-leaf) shows why a wrapper can have a bound
even though a further call to that wrapper stays unknown.

GoBigO can model [two standard library operations](analysis.md#two-modeled-standard-operations)
without loading the imported package. The single-return wrappers for `OnesCount64` and `Reverse64`
retain the signature and cost assumptions in the summary. The following block is the generated
summary for `Count`. Calls to `Count` still have unknown cost.

```go
// gobigo:begin
// gobigo| Function: Count
// gobigo| Time: Θ(1) (conditional)
// gobigo| Assumptions: the import of math/bits was not loaded, so the model assumes
// gobigo+ math/bits.OnesCount64 has the standard signature of one uint64 argument and one int
// gobigo+ result and takes Θ(1) under the fixed-width model
// gobigo:end:sep
```

### 7.9 Placements that cannot safely receive an annotation

Proposed behavior; not implemented.

Consider the embedding directive pattern:

```go
//go:embed assets/config.json
var config embed.FS
```

A naive annotation pass might try to insert `// gobigo Time: Θ(1) ...` between the directive and the
declaration. That insertion would break embedding: `//go:embed` must remain adjacent to the declaration it
governs. Rule P4 makes this placement impossible — no insertion ever occurs between a directive and its
declaration — and the target is skipped with an explanation (guarantee 8) if no other safe placement exists.

The same principle applies inside expressions. For `return a * scale(g(x))`, an expression-level result for
`g(x)` cannot receive its own line inside the statement (P2, section 5.4a). At `expressions` detail the
statement instead receives one block anchored at the statement, with a `Subexpression: g(x)` field and
continuation lines carrying its cost (section 5.5). The source is never restructured to host a comment.

## 8. Architecture: the annotation lifecycle

Sections 2 through 7 define the contract; this section shows how the pieces connect. The internal packages implement
the individual stages; `internal/workflow` drives the whole lifecycle from selection to preview or publication, and
`annotate.Refresh` composes the stages inside one file (strip, discover, insert).

Mapping the diagram onto the code: `SEL` is `internal/targets` over `internal/paths`, loading is `internal/source`,
`CLS` and `SNAP` are `internal/syntax` together with the ownership classification and stripping in
`internal/annotate`, `CUT` is that same stripping path, `PLAN` corresponds to the placement planning in
`internal/annotate`, the `PREV` diff is `internal/preview`, and `WR` and `SWR` are `internal/writeback`.
`internal/workflow` is the loop that walks the selected paths through them and collects the per-file report.
`internal/analysis` produces the time and storage bounds. `internal/annotationplan` maps supported
time bounds, sizes, counts and declaration storage measures into annotations.
The public `annotate` and `strip` commands use the same workflow for previews and writes.

### 8.1 Lifecycle diagram

The diagram shows the lifecycle end to end. Both commands share a front end that selects targets,
parses each file, and classifies every annotation-like line; `annotate` then analyzes an in-memory clean
snapshot and writes only when the planned bytes differ, while `strip` removes valid owned units and writes only
when the result differs. Both commands' dry-run paths converge on one shared preview node: the diff is
printed and nothing is written. A malformed region causes the whole file to be reported, skipped, and
preserved; near-miss and already-current regions are reported and preserved. Write scope is confined to
explicitly selected targets; everything outside that scope is analysis context and is never modified.

```mermaid
flowchart TB
  subgraph WS["Write scope: explicitly selected targets"]
    direction TB
    ORIG("Source file")
    ANNO("Annotated file")
  end

  CTX[("Read-only analysis context")]

  SEL("Select and deduplicate targets")
  CLS["Parse and classify annotation-like lines"]
  SNAP("In-memory clean snapshot")

  subgraph AP["Annotate"]
    direction TB
    ANZ("Analyze the snapshot")
    PLAN("Desired annotation plan")
    GATE{"Write?"}
    WR("Atomic per-file write")
  end

  subgraph SP["Strip"]
    direction TB
    CUT("Remove valid owned units")
    SGATE{"Write?"}
    SWR("Atomic per-file write")
  end

  PREV("Preview diff, no writes")
  HOLD["Report and preserve"]

  ORIG --> SEL
  SEL --> CLS
  CLS --> SNAP
  CLS -.-> HOLD
  SNAP --> ANZ
  CTX -. "inspected, never modified" .-> ANZ
  ANZ --> PLAN
  PLAN --> GATE
  GATE -->|"no: dry run or unchanged"| PREV
  GATE -->|yes| WR
  WR --> ANNO
  SNAP --> CUT
  CUT --> SGATE
  SGATE -->|"no: dry run or unchanged"| PREV
  SGATE -->|"yes: differs"| SWR
  SWR -->|"byte-exact restore"| ORIG

  linkStyle default stroke-width:1.8px

  class ORIG,ANNO,SEL,CLS,CUT,PREV new
  class SNAP,ANZ,PLAN,WR,SWR push
  class CTX empty
  class GATE,SGATE guard
  class HOLD missed
```

### 8.2 Diagram conventions

The diagram follows the visual design conventions established for project documentation (the GossipGrid
visual design system), adapted as follows:

- **Semantic groupings as subgraphs.** The write-scope boundary — the only region the tool may modify — is
  drawn as a subgraph containing the source file and the annotated file. The two pipelines are grouped
  separately. The shared front end (selection, classification, snapshot), the dry-run preview node shared by
  both commands, and the report-and-preserve region are deliberately **not** subgraphs: grouping them added a
  layout column and pushed the diagram past the compact-width guideline without adding meaning, so they are
  conveyed by adjacency and by the surrounding prose instead.
- **Read-only context.** The analysis context is a single cylinder, `CTX`, standing for dependency and sibling
  source plus the complexity rules and symbolic model. It is drawn with a cylinder shape and a dotted,
  labelled edge, so the never-modified relationship survives grayscale rendering by shape and line style, not
  color alone.
- **Shape semantics.** Rounded rectangles are process steps; diamonds (`GATE`, `SGATE`) are decisions; the
  cylinder is a read-only store.
- **Line-style semantics.** Solid edges are transformation flow; the dotted edges mark read-only inspection and
  the diagnostic path to the report-and-preserve region; the labelled `byte-exact restore` edge closes the
  round-trip loop.
- **Semantic color classes.** Node classes map to the established palette: `new`/`empty` (slate) for neutral
  components and stores, `push` (blue) for transformation steps, `guard` (violet) for decisions and safety
  gates, `missed` (amber) for the conservative report-and-leave path. Per the convention, the canonical source
  carries only semantic class names — no per-diagram `classDef` color declarations — so the same source renders
  theme-neutrally inline and semantically in generated assets.
- **Theme-neutral line weight.** The source carries `linkStyle default stroke-width:1.8px`, which sets edge
  thickness without imposing colors and is safe under a host's adaptive light or dark theme.
- **Typography and labels.** Node labels are kept short (roughly 40 characters or fewer), in sentence case,
  with detail carried by the surrounding prose and captions rather than long labels. Conditions that would
  lengthen a decision node are moved onto its outgoing edges, which cost no layout width.

**Measured composition.** Rendered with the pinned Mermaid CLI (mmdc v11.4.1), the canonical source produces a
1306 × 1268 px canvas. At a 1200 px content width the effective flowchart font size is therefore about
12.9 px, inside the established 12–14 px readability band and under the ~1200 px compact-width guideline. An
earlier composition that also subgraphed the front end and the report-and-preserve region measured 1534 ×
1825 px and dropped the effective font to about 10.9 px; it was recomposed rather than rescaled, per the
convention that an oversized diagram should be simplified, not shrunk. Adding the strip dry-run path initially
widened the canvas to 1613 px (about 10.4 px effective); sharing one preview node between both pipelines —
placed outside the subgraphs for the same reason the shared front end is — brought the composition back
inside the band without losing meaning.

**Brand colors.** Use the [GoBigO artwork](assets/gobigo.png) as the color reference for new technical illustrations.
Pair navy and white for contrast, with cyan and blue accents. Keep inline Mermaid diagrams theme-neutral and preserve
their semantic classes. Use labels or shapes alongside color to distinguish roles.

**Canonical source versus rendered assets.** The established convention distinguishes two rendering hosts for
one canonical diagram source:

- The **inline canonical source** — the ` ```mermaid ` block above — is **theme-neutral**. It carries semantic
  class names, native shape syntax, and the theme-neutral `linkStyle` declaration, but no fixed colors. A host
  such as GitHub renders it with its own adaptive light or dark theme and never sees a local renderer
  configuration, so the inline diagram is deliberately theme-adaptive rather than fixed-palette.
- A **rendered asset** is produced outside the document by the pinned Mermaid CLI with a centralized renderer
  configuration that supplies the fixed light theme, the semantic colors, and the shape-aware stroke rules.
  Rendered assets are deterministic and do not depend on a viewer's theme, which is why they need that
  external configuration and the inline source must not carry it.

GoBigO adopts the first host only. This specification commits the canonical inline source and **no rendered
assets**: the repository carries no `docs/diagrams/` directory, no renderer configuration, and no diagram CI
target, and adding them would introduce new tooling during a documentation-only correction. A rendered SVG was
produced in the external verification workspace purely as evidence that the canonical source is valid and
legible; it is not a repository deliverable. Adopting the rendered-asset convention, including the standardized
adjacent artifact links, is deferred to a milestone that can own the renderer configuration and its checks.

**Status convention.** The diagram shows the lifecycle as one coherent pipeline. Its implementation status is carried
by the document status banner and the surrounding prose rather than by mixing solid and dashed elements inside the
diagram: the lifecycle nodes are implemented, while the current engine's complexity coverage remains narrower than the
full annotation model this specification defines.

### 8.3 Second-diagram decision

No additional diagram is included. Annotation placement rules (section 5.3), the never-insert interiors
(section 5.4a), and the Go-specific case table (section 5.4) are fully expressed as prose and tables, and
complexity aggregation (sections 3.1–3.7) is defined per field and per quantity; a second diagram would restate
them without materially improving comprehension. The concept document's architecture diagram covers the
broader analyzer pipeline, which is out of scope here.

## 9. Acceptance test matrix

The following tests specify the acceptance criteria for future implementation milestones. Each row states a
concrete expected outcome. Fixtures are small Go files paired with independently reasoned expectations, per
the concept document's correctness strategy.

| ID | Area | Scenario | Expected outcome |
| --- | --- | --- | --- |
| RT-1 | Round trip | Annotate then strip an unchanged supported file (mixed comments, tabs, one blank-line-separated doc comment). | Stripped bytes are byte-identical to the original (SHA-256 equal); file mode bits unchanged. |
| RT-2 | Round trip | Same fixture; compare parsed token streams and ASTs with generated comments removed and positions ignored. | Token streams and AST structures equal; no executable token added, removed, or moved. |
| RT-3 | Round trip | Fixture ending without a final newline; fixture with CRLF endings; fixture with a UTF-8 BOM; fixture with mixed line endings. | All four round-trip byte-exactly; final-newline state, BOM, and every line ending preserved. |
| RT-4 | Separator | Block inserted above a documented declaration, an undocumented declaration, and a struct field that has a doc comment. | Each block is closed by `end:sep` and followed by exactly one generated blank separator; removing the block's owned lines and that declared separator restores the original bytes. |
| RT-5 | Separator | A valid statement-level block closed by plain `end` followed by an existing developer blank line, and a valid declaration block closed by `end:sep` followed by its generated separator. | The plain-`end` case removes only the block's owned lines and preserves the developer blank line byte-for-byte; the `end:sep` case removes the block plus its declared separator. No other blank line is removed anywhere in the file. |
| RT-6 | Separator | Fixture in which a blank line exists directly above a block's `begin` line or directly below a plain-`end` block. | Those blank lines are original and are never removed; only a blank line claimed by an owned `end:sep` marker is eligible for removal. |
| DOC-1 | Documentation | Annotate a file containing documented functions, undocumented functions, documented struct fields, and a `//go:embed` var. | After annotation and after generated-comment removal, every declaration's `Doc` association text equals the un-annotated file's; no generated line appears in any `Doc`. |
| DOC-2 | Documentation | Annotate a file whose only top-level declaration has no doc comment. | The generated block is not attached as the declaration's `Doc`; godoc output for that declaration is unchanged. |
| IDEM-1 | Idempotency | Run `annotate` twice with identical inputs and configuration. | Second run produces zero writes; file bytes identical after each run. |
| IDEM-2 | Idempotency | Annotate, strip, annotate the same file. | The second annotation is byte-identical to the first (deterministic across cycles). |
| CMT-1 | Comment preservation | Fixture containing developer comments that resemble annotations in wording but not grammar (e.g. `// TODO: gobigo-like note`, `// Time complexity is O(n)`). | All developer comments byte-identical and in position after `annotate` and after `strip`. |
| CMT-2 | Comment preservation | Fixture with trailing inline comments and a doc comment on each function. | Inline and doc comments untouched; doc-comment association preserved (godoc output unchanged). |
| OWN-1 | Ownership | Fixture containing only well-formed generated annotations. | `strip` removes every owned unit and nothing else; result byte-identical to the un-annotated original. |
| OWN-2 | Ownership | Raw string literal containing the text `// gobigo:begin` and a complete marker-like block. | `go/parser` recognizes no comment there; both commands leave the string contents untouched and report no ownership. |
| OWN-3 | Ownership | Hand-written comment matching the grammar exactly (`// gobigo Time: Θ(1)`) in a position where the tool would not generate one. | `annotate` reports "unexpected owned comment" and leaves it; `strip` removes it (documented reserved-prefix contract). |
| OWN-4 | Ownership | Trailing comment on an executable line: `x := 1 // gobigo Time: Θ(1)`; and a `gobigo` line comment sharing its physical line with another comment, e.g. `/* note */ // gobigo Time: Θ(1)`. | Neither is ownership-eligible: only indentation may precede an owned line comment. Both are reported if annotation-like, and never removed by either command. |
| OWN-5 | Ownership | Hand-written `// gobigo\| Function: X` and `// gobigo+ prose` lines with no owning block. | Classified as malformed (field or continuation with no valid block); reported and preserved by both commands. |
| MAL-1 | Malformed markers | `// gobigo:begin` with no matching end; `// gobigo:end` with no begin; a `begin` marker inside a block body; a blank line inside a block; a code line inside a block; an `end:sep` line whose following line is not empty. | All six reported as malformed; the file is skipped for modification by both commands; file bytes unchanged. |
| MAL-2 | Malformed markers | A well-formed block containing one unmarked developer comment line. | The whole block is reported as malformed; the file is skipped for modification, and every byte — including the developer comment — is preserved unchanged by both commands. |
| MAL-3 | Near-miss | `// gobigo: begin`, `// gobigo notes`, `// gobigo Time no colon`, and a token outside the v1 vocabulary. | All classified as near-miss; reported informationally; never owned, never removed; the run still exits 0. |
| REF-1 | Refresh lifecycle | Annotate a file, edit a loop bound inside it, then annotate again. | The stale annotation is replaced in place; no duplicate is created; the second run's bytes differ from the first and the third run writes nothing. |
| REF-2 | Refresh lifecycle | Annotate a file, delete the statement an annotation describes, then annotate again. | The stale annotation is removed and no annotation is regenerated for the deleted target; no orphan-detection or target-identity mechanism is invoked. |
| REF-3 | Refresh lifecycle | Annotate a file, then manually duplicate one of its annotations, then annotate again. | Both duplicates are reported; the snapshot removes both; exactly one annotation is regenerated; the file is written once. |
| REF-4 | Refresh lifecycle | Annotate at `statements`, then re-annotate at `summary` and at `expressions`. | Each run's output matches the plan for that level exactly; annotations for targets the new level does not cover are removed; no intermediate stripped file is ever written to disk. |
| REF-5 | Refresh lifecycle | Observe the filesystem during a refresh (inotify or equivalent). | No temporary "stripped" source file is created; only the atomic temporary file used for the final write appears, and it is renamed or removed. |
| VER-1 | Format version | A comment using a marker token outside the v1 vocabulary (e.g. `// gobigo2:begin`). | Classified as near-miss; reported; never owned, never removed, never upgraded by a v1 tool. |
| SYN-1 | Directives and syntax | Function with a doc comment and `//go:noinline`; var with `//go:embed`; file with `//go:build`; cgo file with a preamble before `import "C"`. | Summary blocks inserted above the whole comment groups with a separator (P3, P12); nothing inserted between any directive and its declaration or inside a cgo preamble (P4); file still builds and `go vet` passes. |
| SYN-2 | Directives and syntax | Multiline expression, composite literal, `for i := 0; i < n; i++` header, labeled statement with `goto`, two statements on one line, struct field list, interface method list. | Annotations only at statement, declaration, spec, and field boundaries (P2, P9, P10, section 5.4a); file parses and gofmt stays clean. |
| SYN-3 | Line directives | File containing `//line` directives, with and without targets inside governed regions. | Targets inside a governed region are skipped and reported; a file dominated by line directives is reported unsupported; no `//line` directive is emitted, modified, or removed. |
| FMT-1 | Formatting | gofmt-clean fixture annotated at every detail level. | `gofmt -s -l` reports nothing for the annotated file; insertion positions are gofmt-stable. |
| END-1 | Line endings | CRLF fixture; LF fixture; mixed-ending fixture; BOM fixture. | Inserted lines use the preceding line's ending; round trip byte-exact for all four. |
| TGT-1 | Targeting | Annotate a single explicit file. | Only that file's bytes change; all other files in the directory byte-identical. |
| TGT-2 | Targeting | Annotate two explicit files plus their package directory (overlapping targets). | Targets deduplicated; each file annotated exactly once; no duplicate annotations. |
| TGT-3 | Targeting | Standalone `.go` file in a temp directory with no `go.mod` or Git metadata. | Annotation succeeds with syntax-based results; missing type information reported as a limitation. |
| ISO-1 | Modification isolation | Two-file package where the selected file calls a sibling function; annotate the selected file only. | Sibling file byte-identical after the operation; sibling was loaded for analysis but never written. |
| ISO-2 | Modification isolation | Annotate a package whose module has an unmet or imprecise requirement. | `go.mod` and `go.sum` are byte-identical afterwards; no implicit `go mod tidy` and no module-file edit occurs; the gap is reported and partial analysis proceeds. |
| ISO-3 | Modification isolation | Target is a symbolic link to a file outside the selected directory; a package directory contains a symlinked `.go` file. | The symlink target is reported and skipped; no write occurs through the link; the real file outside the scope is byte-identical. |
| DRY-1 | Dry run | `annotate --dry-run` and `strip --dry-run` on an annotated fixture. | Unified diff printed to stdout; no file content or mtime change; exit status 0. |
| DET-1 | Determinism | Annotate the same fixture three times with identical inputs, configuration, and tool version. | All three outputs byte-identical; annotation text stable across runs. |
| GRM-1 | Grammar conformance | Every generated line produced for every fixture, at every detail level. | Each line matches exactly one v1 line form of section 2.2 and classifies as owned; no generated line is near-miss or malformed; zero ownership diagnostics. |
| GRM-2 | Canonical order | An annotation carrying many fields, in both the compact and block forms. | Field labels appear in the section 2.8 canonical order; compact fields joined by ` \| ` share that same relative order. |
| GRM-3 | Field grammar | A block field value containing `\|`, and a compact value that would otherwise contain the separator. | The block value preserves `\|` verbatim; a compact value never contains ` \| `, so re-parsing recovers exactly the fields that were serialized. |
| GRM-4 | One annotation per target | A target that already carries an annotation, re-annotated at the same level and at a different level. | Exactly one annotation unit exists per target afterwards; no target carries both a compact line and a block. |
| GRM-5 | Subexpression anchoring | A statement with several subexpression results, annotated at `expressions` detail. | The statement receives exactly one block; each subexpression is a `Subexpression:` field group with continuation lines; no line is inserted inside the statement. |
| GRM-6 | Serialization fidelity | Concatenate a field line's payload with its continuations joined by one space (rule S2), then re-serialize. | The recovered text equals the original; no payload holds a raw newline or trailing whitespace; marker-like payload text survives verbatim and forms no delimiter. |
| UNK-1 | Unknown costs | Fixture calling an unresolvable function; fixture with a data-dependent loop bound. | Annotations carry explicit `unknown` with reasons; no `O(1)` or other bound invented; report distinguishes analyzed-with-limitations from failed. |
| UNK-2 | Partial analysis | Function with a resolved loop structure around an unresolved call. | Resolved structure reported; dependency on the unknown call recorded as conditional or unknown; both parts visible separately. |
| MTH-1 | Math accuracy | Fixture with independent nested loops over `a` and `b` of sizes `n` and `m`. | The body's cumulative time is `Θ(n·m)`; the construct's total inclusive time is `Θ(1 + n·(m+1))`; the outer `Iterations` is `n` and the inner `Iterations` is `m (per outer iteration)`; the body's total `Executions` is `n·m`. |
| MTH-2 | Math accuracy | The same construct with `m = 0`, and with both `n = 0` and `m = 0`. | `Θ(1 + n·(m+1))` evaluates to `Θ(n)` when `m = 0` (not `Θ(0)`), and to `Θ(1)` when both are empty; the body's execution count is reported as `0` in both cases. |
| MTH-3 | Math accuracy | Triangular loop with a guarded increment. | Annotation counts match section 7.5. The inner loop runs exactly n(n-1)/2 times in total. The increment runs zero to that many times, depending on the values. |
| MTH-4 | Math accuracy | First-match scan in section 7.3. | The summary reports conditional `Time (best): Θ(1)` and `Time (worst): Θ(1 + n)` separately. It omits unqualified time and states the built-in len assumption. |
| MTH-5 | Math accuracy | Map-based function annotated under the uniform hashing cost model. | Expected-case bounds carry `(conditional)` with the model named in `Assumptions`; map operation costs are reported under `Time (expected)`, never as unqualified worst-case bounds; `Limitations` states that the Go language guarantees no worst-case bound for map operations. |
| FAIL-1 | Failure handling | Read-only target file; target path that does not exist. | Actionable errors; no partial writes; other selected targets still processed atomically. |
| FAIL-2 | Failure handling | File modified between analysis and write, simulated for both `annotate` and `strip`. | Write aborted with a conflict report; original bytes preserved; exit status 1. |
| FAIL-3 | Failure handling | Syntactically invalid Go file. | Both `annotate` and `strip` refuse to write and report the parse errors; file bytes unchanged. |
| FAIL-4 | Failure handling | Target is a hard-linked file. | The write is atomic via rename; the run reports that the target's link count exceeds one and that other names retain the old content. |

## 10. References

- [Project concept](concept.md) — mission, complexity model outline, annotation contract, milestones.
- [Documentation index](README.md) — the analysis, budget, CLI, architecture, and development guides.
- [README](../README.md) — quickstart, project status, and license.
