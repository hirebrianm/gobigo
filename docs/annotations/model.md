# 3. Complexity information model

[Annotation specification](../annotations.md) · [All documentation](../README.md)

This section defines the information an annotation may represent. The model is independent of rendering: the
compact and block forms are deterministic serializations of it (sections [2.3](format.md#23-compact-annotations),
[2.4](format.md#24-block-annotations), and [3.6](#36-deterministic-serialization)), and the same model
drives terminal reports and future integrations.

For [supported patterns](../analysis.md), `analyze` and `explain` identify the sizes and scope of
each growing bound. Conditional results list their assumptions. Unknown results include a reason.
`explain` also shows evidence, exact counts and [cumulative work](#37-loop-cost-accounting).
[Package analysis](../cli.md#package-analysis) can use sibling files as evidence.
Annotation commands analyze each file independently.

For supported scalar functions, `analyze` and `explain` report `Θ(1)` additional space and `Θ(1)` output
space per invocation. The canonical slice sum of section [7.1](examples.md#71-round-trip-before-annotated-stripped)
and the [guarded count](../analysis/storage.md#declaration-storage-for-a-guarded-count) add a third measure,
total logical space
`Θ(1 + n)`, which counts their `n` input elements once beside that constant. At every detail level, `annotate`
places the proved measures in the declaration summary in the order specified by section
[2.8](format.md#28-label-vocabulary-and-canonical-order). Incomplete
storage evidence leaves every measure out, and no statement, loop or expression carries one.

`annotate` renders these results at the selected detail level. `strip` removes owned annotations.
Neither command invents counts, case qualifiers or space measurements. Their terminal summaries
limit the number of examples. Use `gobigo explain` to inspect every result.

The [constant-time budget](../check.md#how-the-check-decides) requires an established
bound with evidence. The checker uses the growth class, expression and size definitions
together. A size can represent a container length, an integer limit or another quantity
specified by the rule. A conditional bound leaves the verdict inconclusive.

## 3.1 The annotation record

Every annotation result is a record with the following fields. A field is either produced by the analysis,
produced as an explicit unknown, or not applicable; an applicable field is never silently dropped.

| Field | Content |
| --- | --- |
| Target | The symbol, statement, declaration, call, expression, or block the annotation describes, with its source location. |
| Input sizes | Symbolic size variables and their definitions (section [3.3](#33-independent-input-dimensions)). |
| Inclusive time | Cost of the target and its children per entry into the target. Rendered as `Time`. |
| Local time | Cost of the target's own operation, excluding separately reported child costs. |
| Cumulative time | Total cost within a stated enclosing scope, accounting for execution frequency. |
| Execution counts | Iteration, evaluation, and execution counts, each with its scope qualifier (section [3.7](#37-loop-cost-accounting)). |
| Best-case time | Bound on the best-case cost function, only when justified. |
| Worst-case time | Bound on the worst-case cost function, only when justified. |
| Expected time | Bound under a stated probabilistic model, only when justified. |
| Amortized time | Bound over a defined operation sequence, only when justified. |
| Auxiliary space | Peak extra working storage, excluding existing input and required output under the chosen convention. |
| Output space | Storage required for the returned or produced result. |
| Total space | Peak logical storage including input, working memory, and output, without double-counting shared storage. |
| Stack space | Peak call-stack storage, including recursion where supported. |
| Peak retained memory | Maximum live storage at any point, under the stated memory model and liveness knowledge. |
| Cumulative allocation | Total storage allocated across the execution, including storage since freed (section [3.4](#34-space-allocation-cost-versus-peak-contribution)). |
| Bounds and assumptions | The mathematical bounds, inequalities, and cost-model assumptions supporting each result. |
| Reasoning | The supporting derivation or explanation in prose. |
| Certainty | Per-bound analysis certainty: `established`, `conditional`, `estimated`, or `unknown`, plus limitations. |
| Optimization | Candidate improvements with original cost, proposed cost, trade-offs, prerequisites, and equivalence caveats. |

Each time or space measure is a **bound**: a kind (`O`, `Ω`, `Θ`, or `unknown`), an expression over the input
symbols, a certainty, and the assumptions it depends on.

## 3.2 Case functions and asymptotic notation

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

**Binary carries.** For the [carry-counting loop](../analysis/recursion.md#amortized-time-for-binary-carries),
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

## 3.3 Independent input dimensions

Input sizes are explicit symbolic variables with definitions, e.g. `n = len(values)`, `m = len(other)`,
`k = len(result)`. Independent loop bounds remain independent variables unless a relationship between them is
established by the analysis. Bounds are multivariate when the inputs are independent: a constant-cost body in
nested independent traversals has total inner body execution count `n·m`, not `n²`. Collapsing distinct
dimensions into a single variable requires a justified relationship recorded in `Assumptions`.

## 3.4 Space: allocation cost versus peak contribution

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
   in the [analysis guide](../analysis/storage.md#logical-storage) uses the first slice length for the iteration
   count and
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

## 3.5 Certainty: established, conditional, estimated, unknown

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

## 3.6 Deterministic serialization

Rendering is a deterministic function of the record:

- Block field lines appear in the canonical order of section
  [2.8](format.md#28-label-vocabulary-and-canonical-order), one field per line, only for fields the
  analysis produced or explicitly marked unknown.
- Compact fields appear in the same canonical relative order, joined by ` | `; fields the record does not carry
  are omitted, and unknowns are rendered explicitly.
- Identical source, analysis configuration, and tool version produce byte-identical annotations (test `DET-1`).

## 3.7 Loop cost accounting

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
  report it as a bound with its case, or as an exact range, and never as a single exact number. A recognized
  first-match scan states its counts this way: the loop, its comparison, the optional bare `continue` and the
  match return report conditional ranges over one entry into the loop, each scoped `per execution` beside the
  size taken at loop entry and the shared `len` assumption, and the final miss return reports none.
- **Iteration count and execution time answer different questions.** `Iterations` counts body entries within
  the stated scope. `Time` includes setup, control and the work of the body. For a supported range over a slice
  parameter of length `n`, a nil or empty slice gives zero iterations. The loop still pays its setup cost.
  When each body statement completes in established constant time, the traversal takes `Θ(1 + n)` per entry.
  A straight-line body may read or store one element of the ranged parameter at the loop's own fresh key, which
  stays in bounds throughout the traversal. The function inherits that bound only if the
  surrounding work also qualifies. A [fixed-count
  loop](../analysis/loops.md#fixed-count-loops) can have a time bound without a separate `Iterations` field.
- **Cumulative time is the count taken over one entry, and it is not an inclusive time.** The third increment reports
  it for a direct statement of a proved body: `Cumulative time` is that statement's established `Θ(1)` per execution
  carried over the exactly known number of executions one entry into the loop performs — `Θ(n)` for the accumulator
  `total += v`, and zero where the size is zero, because a nil or empty slice executes the statement not at all.
  `Executions` carries the same count with its mandatory scope qualifier, and **for this field `per execution` means
  per execution of the enclosing loop**: the statement runs once per body entry, so its count over one entry into
  the loop is the loop's own body count. `Input size` names the size the enclosing loop is stated in and says when it
  was taken — `at range entry` for a slice range, and `at loop entry` for a halving loop and for a proved integer
  traversal — because the size a statement's figure rests on is the one that loop held when it was entered. A proved
  integer traversal keeps `at loop entry` even when its loop is written `for range n`: `for range n { c++ }` over a
  zero-initialized counter states `Input size: N = max(0, n) at loop entry`, `Cumulative time: Θ(N)` and
  `Executions: N (per execution)` on its one body statement, and a nonpositive `n` runs the body zero times for zero
  cumulative work. The condition of a proved traversal written as a `for` statement is evaluated `N + 1` times over
  one entry — once before every body entry and once more for the test that fails, and once even for a nonpositive
  `n` — but that figure is explain-only: the guard is an expression and carries no annotation field, exactly as the
  halving guard's does not, and no record lands on the initializer or the post statement. No physical line number
  appears in a generated annotation; the terminal report names the loop by its own position. The statement's `Time`
  stays its own `Θ(1)`,
  the loop keeps its own bound with its setup and control included, and the enclosing declaration keeps its own bound,
  so no cost is counted twice. A cumulative total is scoped to one entry into that loop and says nothing about how
  many times the enclosing invocation reaches it; nothing outside a proved body — no other statement, no expression,
  no declaration, no unproved loop — carries any of these fields.
- **Integer halving.** The [halving rules](../analysis/recursion.md#halving-an-integer) check the guard, parameter
  identity and body. For `N = max(1, n)` at loop entry, the loop reports `Iterations: ⌊log₂ N⌋ (per execution)`
  and `Evaluations: ⌊log₂ N⌋ + 1 (per execution)`. For a parameter named `N`, use `M`. A value at or below
  one gives zero iterations and one comparison. The loop also reports `Input size` and `Time`.
  The counts alone cannot establish a time bound. Each operation needs its own constant-cost proof.
- **Cumulative work in a halving loop.** The assignment and any supported step counter increment each
  cost `Θ(1)` per execution. Over one loop entry each runs `⌊log₂ N⌋` times for `Θ(log₂ N)` work.
  The guard runs once more, for `Θ(1 + log₂ N)` work. Its cumulative cost appears only in `explain`.
  The records name the loop by physical line and use its size at entry. They exclude setup and add
  nothing to the inclusive time or budget. A local proof can survive an unknown declaration bound.
- **Conditional increment.** The range body can consist of a single `if v > 0 { count++ }` with no initializer
  or `else`. One operand must resolve to the loop's own signed storage, the other must be the
  threshold on either side of it, and the operator must be `==`, `!=`, `<`, `<=`, `>` or `>=`. The threshold
  is the literal `0` or a signed integer parameter of the enclosing declaration, as in `if xs[i] > limit`.
  That storage
  is either the fresh signed integer range value the header binds, or one element of the parameter read at the
  header's own fresh nonblank key in a header that binds no value, as in `if xs[i] > 0`. An offset index, a
  second slice and a key the body reassigns are refused. A parameter threshold is matched by object identity,
  never by name, so a local, a package variable, a range variable of the same name, an expression and a call
  are refused, and no figure claims anything about the value that parameter holds. The counter
  must be a local integer declared before the loop, advanced by exactly one in one of the four one-step
  forms `count++`, `count += 1`, `count = count + 1` or `count = 1 + count`, or taking one addition of the
  guarded element itself into that same local, as in `total += v` or `total += xs[i]`. The addition states
  the same records; the local may overflow, which changes its value and not any count. The usual range header and
  declaration checks still apply.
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
  still incurs setup. Section [7.5](examples.md#75-nested-loops-over-independent-input-collections) shows the
  generated annotations.
- **Dependent bounds.** In the triangular example in section
  [7.5](examples.md#75-nested-loops-over-independent-input-collections), the inner loop runs
  `n - i - 1` times for outer index `i`. The length alone determines the total number of
  comparisons. The values determine how often the increment executes. The two counts use
  separate fields on their respective statements.
