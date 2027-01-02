# Read-only analysis

Run these commands from the repository root to see the same function at two levels of detail.

```bash
go run ./cmd/gobigo analyze examples/traversal.go
go run ./cmd/gobigo explain examples/traversal.go
```

In `CountPositive`, `n` is the number of elements in the input slice. The function
visits every element. The test inside the loop costs `Θ(1)` each time, while the
whole call takes `Θ(1 + n)`. The `1` includes setup even for an empty slice.

## How analyze and explain report

- `analyze` summarizes named functions and methods with their source locations,
  time per invocation and any supported storage measures.
- `explain` adds evidence for individual statements, expressions and closures.
  A statement can have a known cost even when the whole function remains unknown.

Neither command modifies, builds or runs the code it analyzes. Both accept files,
directories and recursive patterns. See [target selection](architecture.md#source-selection-and-loading)
and [package analysis](cli.md#package-analysis).

Reported time includes nested work. Check the size definition and any assumptions
next to each bound. A conditional result depends on those assumptions. An unknown
result means the available evidence was insufficient. Some searches have separate
best and worst cases.
See [evidence and uncertainty](concept.md#34-evidence-and-uncertainty) or
[compare two ways to count equal pairs](#equal-pair-scan).

## The supported rules

| Guide | What it covers |
| --- | --- |
| [Values and containers](analysis/values.md) | Conversions, indexing, fields, maps and strings |
| [Conditions and early returns](analysis/branches.md) | Switches, guards, methods, nil checks and [a guard that skips a full scan](analysis/branches.md#a-guard-that-skips-a-full-scan) |
| [Calls and returns](analysis/functions.md) | Helpers, [repeated slice scans](analysis/functions.md#a-fixed-number-of-scans), library operations, conversions and addresses |
| [Loops and traversals](analysis/loops.md) | [Fixed-count loops](analysis/loops.md#fixed-count-loops), cumulative work, nested loops, [bubble sort](analysis/loops.md#adjacent-swaps) and [selection sort](analysis/loops.md#selection-sort) |
| [Searching slices and strings](analysis/search.md) | First matches, membership, palindromes, [byte trimming](analysis/search.md#trimming-one-byte-at-a-fixed-end), binary search, [first occurrence](analysis/search.md#first-occurrence) and [last occurrence](analysis/search.md#last-occurrence) |
| [Shrinking inputs and amortized work](analysis/recursion.md) | Halving, [safe doubling](analysis/recursion.md#safe-doubling-loops), powers, recursion and binary carries |
| [Logical storage](analysis/storage.md) | Working space, output space, [recursive calls](analysis/recursion.md#recursive-calls) and allocation lifetimes |

## Equal-pair scan

How much does it cost to count pairs of equal values? Compare both functions
in [examples/pairs.go](../examples/pairs.go) without editing the file.

```bash
go run ./cmd/gobigo explain examples/pairs.go
go run ./cmd/gobigo annotate --dry-run --detail=summary examples/pairs.go
```

`CountEqualPairs` compares each element with every element to its right, for
exactly `n·(n - 1)/2` pair comparisons. For four elements, that gives six
pair comparisons and ten inner guard checks. For `n` of 0 or 1 there are no
pairs, so the number of pair comparisons is zero. The function still pays its
setup and its guard tests, so the total work is not zero either. The guarded
increment ranges from zero for all-distinct input to `n·(n - 1)/2` for
all-equal input, so the four-element example spans zero to six increments.

| Operation | Per outer iteration `i` | Over the entire traversal |
| --- | --- | --- |
| Inner loop guard | `n - i` | `n·(n + 1)/2` |
| Pair comparison | `n - i - 1` | `n·(n - 1)/2` |
| Increment on equality | `0` to `n - i - 1` | `0` to `n·(n - 1)/2` |

Each comparison costs constant time. The `n` term covers the outer iterations
and the last failed guard of each inner loop. The `1` covers setup even when
the input is empty. Look for these equations in the outer loop's explanation.

```text
Σ(0 ≤ i < n) (n - i - 1) = n·(n - 1)/2
Θ(1 + n + n·(n - 1)/2) = Θ(1 + n²)
```

The counter may be written `count := 0` or `var count int`, and its one step may
be spelled `count++`, `count += 1`, `count = count + 1` or `count = 1 + count`.
The checks are on the objects, so what matters is that the same local counter is
both read and written; every combination states the same figures. An explicitly
initialized `var count int = 0`, any step other than one, and a step that reads
or writes another object fall outside this proof. The figures above count how
often the update executes, which holds even where the `int` arithmetic overflows.

The proof assumes the built-in `len`. An unchecked file could shadow it,
so a constant-time budget stays inconclusive. See [loop annotations](annotations/examples.md#75-nested-loops-over-independent-input-collections)
for the counts and derivation at each detail level.

### Trading memory for fewer comparisons

`CountEqualPairsMap` counts earlier occurrences of each value. The three
copies of `7` in `[7, 2, 7, 7]` contribute zero, one and two new pairs.
Both functions return zero for empty or single-element inputs, and both
counters can overflow.

The first function uses constant working storage but compares every pair:
exactly `n·(n - 1)/2` pair comparisons, even when every value is distinct. The
second trades that storage for a single pass: it stores one entry per distinct
value, using `Θ(1 + d)` additional space for `d` distinct values. The extra
storage is conditional on `make` being the built-in and allocation succeeding;
expected `O(1 + n)` time assumes uniform hashing and expected amortized
constant-time map operations. GoBigO explains this trade-off on the first
function and reports
[conditional storage](analysis/storage.md#conditional-storage-for-the-frequency-map)
with unknown time on the second.

## Report scope and diagnostics

GoBigO checks each file independently by default. [Package analysis](cli.md#package-analysis)
checks active files in the same directory together. Neither mode loads
dependencies. A file can have gaps in type evidence even when its package builds.

`analyze` shows the number of type errors and the location of the first one.
Use `explain` for the full list. Both commands escape control characters and
invalid UTF-8 bytes in terminal output. Results appear in deterministic order
for the same input and analysis context.

## A full report

[Read the worked report](analysis-report.md) to compare the summary and detailed
evidence for a slice sum, a scalar function and a conditional bound.

[Documentation index](README.md)
