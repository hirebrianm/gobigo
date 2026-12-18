# 2. Annotation format

[Annotation specification](../annotations.md) · [All documentation](../README.md)

## 2.1 Design goals for the format

Every generated annotation is a `//` line comment. The format is designed so that:

- **Every generated line carries its own ownership marker.** There is no such thing as "content between
  delimiters"; each line states that GoBigO owns it. A comment inserted by a human between two GoBigO markers
  is therefore visible to the validator, not absorbed into the block.
- Ownership is decidable from the comment text plus the parser's comment list alone (section
  [4.2](lifecycle.md#42-identification-of-generated-comments)).
- The rendered text is a deterministic serialization of the information model in section
  [3](model.md#3-complexity-information-model).
- The same content can be rendered compactly (one line) or expanded (a delimited block) without changing
  its meaning.

## 2.2 Ownership grammar, version 1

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
| End-with-separator | `gobigo:end:sep` | Closes a block and owns the single empty separator line that follows it (section [5.2](safety.md#52-insertion-and-removal-byte-model)). |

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
- A **continuation line** carries free prose, not a field; it extends the preceding field (section
  [2.9](#29-safe-serialization-of-text-excerpts-and-marker-like-content)).

**Canonical serialization.** Generated lines are emitted as `//` + one space + the form's marker + `␣` +
payload, at the target's indentation (rule P5). Generated lines never carry trailing whitespace.

## 2.3 Compact annotations

A compact annotation is a single owned line:

```go
// gobigo Time: Θ(1) | Additional space: Θ(1)
```

- The line begins with the reserved marker `gobigo` followed by one space and a field list.
- Fields appear in the canonical order of section [2.8](#28-label-vocabulary-and-canonical-order); unused fields are
  omitted.
- A bound that is not `established` carries its certainty tag (section
  [3.5](model.md#35-certainty-established-conditional-estimated-unknown)), for example
  `Time: O(n) (conditional)`. An untagged bound is `established`.
- An unresolvable result is rendered explicitly, for example `Time: unknown (opaque call)`. A compact
  annotation never omits a field to imply it is zero or constant.

Compact annotations are the everyday-development form: they fit on one line, state the salient measures of the
annotated statement, and add minimal visual noise.

## 2.4 Block annotations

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
  when the block also owns the single blank separator line that follows it (section
  [5.2](safety.md#52-insertion-and-removal-byte-model)).
- Every line between them is a field or continuation line. There is no implicit ownership: a line without a
  marker is **not** GoBigO content (section [4.5](lifecycle.md#45-behavior-under-every-discovered-condition)).
- The block must be a contiguous run of owned lines with no blank line, no code line, and no foreign comment
  inside it. Any such line makes the block malformed.
- Blocks do not nest.

Blocks carry content that does not fit on one line: function-level summaries, subexpression breakdowns,
assumptions, reasoning, derivations, and optimization trade-offs.

## 2.5 Detail levels and form selection

Annotation detail levels align with the levels the [command-line interface](../cli.md) documents. The level selects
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

## 2.6 Format evaluation: single-line, block, or combination

Use a compact line for a short statement or operation. A block provides room for
declaration summaries, subexpressions, assumptions, reasoning and trade-offs.
Section [2.5](#25-detail-levels-and-form-selection) determines which form a target receives.

Both forms use one field grammar and canonical order. Validate and test both.
Each block line carries a marker so the validator can detect an intervening
developer comment. The extra lines remain reversible through the byte ranges
in section [5.2](safety.md#52-insertion-and-removal-byte-model). Refresh regenerates at most one annotation per
target (section [4.4](lifecycle.md#44-refresh-lifecycle)),
even when the original includes both forms.

## 2.7 Coverage of required annotation targets

| Carrier | Form | Example label(s) |
| --- | --- | --- |
| Functions and methods | Summary block above the declaration | `Function:`, `Method:`, `Time (worst):` |
| Individual statements | Compact line | `Time:`, `Executions:` |
| Variable declarations and assignments | Compact line, or summary block at declaration level | `Time:`, `Additional space:`, `Cumulative allocation:` |
| Loops and conditional blocks | Compact line or block | `Iterations:`, `Evaluations:`, `Time:` |
| Function calls | Compact line; block when the callee cost is partial or unknown | `Time:`, `Subexpression:` |
| Expressions and individual operations | `Subexpression:` fields in the enclosing statement's block (section [5.5](safety.md#55-expression-level-analysis)) | `Subexpression:`, `Local time:`, `Cumulative time:` |
| Function-level complexity summaries | Summary block | `Time (best):`, `Additional space:`, `Time:` |
| Analysis assumptions and explanations | Block body | `Assumptions:`, `Reason:` |
| Optimization suggestions and trade-offs | Block body | `Improvement:`, `Trade-off:`, `Prerequisites:` |
| Unknown or unsupported complexity | Compact line or block field, explicitly labeled | `Time: unknown (reason)` |

The default `statements` level covers individual declarations, assignments,
calls and control structures.

## 2.8 Label vocabulary and canonical order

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
  Each bound carries its own certainty tag (section
  [3.5](model.md#35-certainty-established-conditional-estimated-unknown)). The information model still derives an
  overall status
  for terminal reports, but annotations do not restate it.

**Scope qualifiers.** A count field's value is either an exact expression (`n`, `n·m`, `n(n-1)/2`) or a bound
(`O(n)`, `Θ(log n)`, `unknown`), followed by a mandatory scope qualifier drawn from a closed vocabulary:
`total`, `per execution`, `per evaluation`, `per outer iteration`. Time and space measures carry no scope
qualifier: their scope is fixed by the label and by the target they annotate.

## 2.9 Safe serialization of text, excerpts, and marker-like content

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

## 2.10 Annotation format version

The annotation format is **version 1**, and the version is the **reserved marker vocabulary** itself: the six
line forms in section [2.2](#22-ownership-grammar-version-1), together with the field grammar and the label
vocabulary of section [2.8](#28-label-vocabulary-and-canonical-order).

- Ownership requires an exact match against a v1 form. A comment that uses a `gobigo`-prefixed token outside
  the v1 vocabulary is a near-miss (section [4.3](lifecycle.md#43-discovery-and-three-way-classification)): it is
  reported, never owned, and never removed.
- **Normative rule for future revisions:** any change that is not backward compatible with v1 — including a
  change to payload semantics that a v1 tool would misread — **must introduce a new marker token** (for
  example `gobigo2:`). A v1 tool then classifies v2 content as a near-miss and preserves it, and a v2 tool
  still recognizes v1 content because v1 tokens remain defined.
- No per-annotation version token, checksum, or cryptographic proof is emitted.

The alternative — an explicit `vN` token on every block's begin line — was evaluated and rejected. It adds
metadata to every block, and it does not close the gap that matters: a v1 tool would still own and could still
strip a v2 block that reused v1 tokens. The token-set rule closes that gap at no per-line cost, and it is
enforceable at specification review time.
