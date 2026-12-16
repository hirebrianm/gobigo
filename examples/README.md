# Explore GoBigO with seven functions

From the repository root, compare two ways to count equal pairs.

```bash
make build
./bin/gobigo explain examples/pairs.go
./bin/gobigo annotate --detail=educational --dry-run examples/pairs.go
go test ./examples
```

`explain` shows the evidence for each result. The dry run previews the comments
without editing the file. The tests check both the answers and what GoBigO reports.

## What to expect

Time is per invocation unless indicated. A missing storage result means GoBigO
has no proof for that measure. The input slice has length `n`.

| Function | Time | Evidence and limits |
| --- | --- | --- |
| [Double](scalar.go) | Θ(1) | One fixed-width addition. Additional and output space are both Θ(1). |
| [CountPositive](traversal.go) | Θ(1 + n) | The loop visits every element. The increment runs anywhere from zero to n times. |
| [Depth](recursion.go) | Θ(1 + log₂ N) | N = max(1, n). Additional space includes Θ(1 + log₂ N) stack space. Output space is Θ(1). |
| [FirstIndex](search.go) | Best Θ(1), worst Θ(1 + n) | Both cases assume the built-in `len`. The budget check has no single time bound to use. |
| [CountEqualPairs](pairs.go) | Θ(1 + n²) | Assuming the built-in `len`, the scan compares exactly n(n − 1)/2 pairs. The number of matches depends on the values. |
| [CountEqualPairsMap](pairs.go) | Unknown | With the built-in `make` and successful allocation, additional space is Θ(1 + d) for d distinct values. Output space is Θ(1). |
| [CountCarries](carries.go) | Unknown per invocation | For n > 0 increments, the inner loops together take Θ(n) time, or Θ(1) amortized per increment. There is no average for n ≤ 0. |

## Why does the map have unknown time?

For `[7, 2, 7, 7]`, the scan makes six comparisons and finds three matching pairs.
The map stores two keys. Each time it sees `7`, it adds the number of earlier
occurrences, giving `0 + 1 + 2 = 3`. Both functions leave the input unchanged and
return zero for nil or empty slices. A large count can overflow an `int`.

The [suggestion on the scan](../docs/analysis.md#equal-pair-scan) describes expected O(1 + n)
time under uniform hashing and expected amortized constant-time map operations.
Go gives no worst-case guarantee for those operations. The analyzer leaves
the map function's time unknown.

## Try predicting the result

- How much work does `CountPositive` do on `[-1, 0, -2]`? Three visits and zero increments.
- Where does `FirstIndex` find `7` in `[7, 2, 7, 7]`? It stops at index zero after one comparison.
  Searching for `5` takes four comparisons and returns −1.
- Why does `Depth(9)` return three while using four frames? The calls visit 9, 4, 2 and 1.
  The last call returns zero without another halving.
- How can `CountCarries(8)` return seven? The eight increments produce
  `0, 1, 0, 2, 0, 1, 0, 3` carries. The last costs more than the average.

See the [analysis model](../docs/concept.md) and [annotation format](../docs/annotations.md)
for the meaning of each result.
