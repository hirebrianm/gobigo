# Worked annotation examples

Compare the [analysis reports](analysis-report.md) with the comments GoBigO
produces. See [annotation commands](cli.md#annotate-and-strip-commands) to
preview changes and the [specification](annotations.md) for formatting rules.

## An actual example

Run `gobigo annotate --detail=statements width.go` on the
[Width example](analysis-report.md). The returns have established constant
cost. The assumption about `len` applies to both the declaration of `n` and
the whole function. The standalone `if` stays unknown.

```go
package demo

// gobigo:begin
// gobigo| Function: Width
// gobigo| Time: Θ(1) (conditional)
// gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
// gobigo+ same package, which this analysis cannot read
// gobigo:end:sep

// Width reports the width of a row drawn from xs: zero for an empty row, and
// otherwise one column per element plus one column for the trailing border.
func Width(xs []int) int {
    // gobigo:begin
    // gobigo| Time: Θ(1) (conditional)
    // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
    // gobigo+ same package, which this analysis cannot read
    // gobigo:end
    n := len(xs)
    // gobigo:begin
    // gobigo| Time: unknown (GoBigO combines branch costs only when it recognizes the surrounding
    // gobigo+ function or loop)
    // gobigo:end
    if n == 0 {
        // gobigo Time: Θ(1)
        return 0
    }
    // gobigo Time: Θ(1)
    return n + 1
}
```

Stripping the result restores the original bytes exactly, and a second run plans no change, so the file keeps its
identity and its modification time.

The same file at the `expressions` level shows what the wider levels add inside a target. This is the real block the
mapping produces for the last statement above — same source, same run, nothing else about the file changed:

```go
    // gobigo:begin
    // gobigo| Time: Θ(1)
    // gobigo| Subexpression: n + 1
    // gobigo+ inclusive time per execution: Θ(1)
    // gobigo:end
    return n + 1
```

`Subexpression` carries the expression's own source bytes, and the `gobigo+` line states that expression's inclusive
time per execution. At `educational` the same block also carries the evidence behind the bound and the reason field
behind the target's own.

## Linear traversal

For a proved linear bound the mapping emits the v1 size and count fields beside the bound. This is the real
`--dry-run` diff for the canonical sum at the default `statements` level, with the Go indentation shown as spaces and
a blank context line shown without the diff's leading space: `Input size` is the block-only field and precedes
`Time`, and the loop's `Iterations` is the count the analysis established for that very loop, after `Time`:

```diff
--- a/sum.go
+++ b/sum.go
@@ -1,10 +1,32 @@
 package demo

+// gobigo:begin
+// gobigo| Function: Sum
+// gobigo| Input size: n = len(values)
+// gobigo| Time: Θ(1 + n)
+// gobigo| Additional space: Θ(1)
+// gobigo| Output space: Θ(1)
+// gobigo| Total space: Θ(1 + n)
+// gobigo:end:sep
+
 // Sum adds a slice.
 func Sum(values []int) int {
+    // gobigo Time: Θ(1)
     total := 0
+    // gobigo:begin
+    // gobigo| Input size: n = len(values)
+    // gobigo| Time: Θ(1 + n)
+    // gobigo| Iterations: n (per execution)
+    // gobigo:end
     for _, v := range values {
+        // gobigo:begin
+        // gobigo| Input size: n = len(values) at range entry
+        // gobigo| Time: Θ(1)
+        // gobigo| Cumulative time: Θ(n)
+        // gobigo| Executions: n (per execution)
+        // gobigo:end
         total += v
     }
+    // gobigo Time: Θ(1)
     return total
 }
```

The body statement is the one target that carries the work of one entry rather than a bound that grows: `Input size`
names the size the enclosing loop is stated in and says when it was taken — at range entry — and `Cumulative time` and
`Executions` are the two facts the analysis established for that statement over that one entry. `Executions` carries
the mandatory scope qualifier `per execution`, which for this field means per execution of the enclosing range, as
[the annotation specification](annotations.md) defines it; the statement's own cost stays `Time: Θ(1)` and is
never restated as the cumulative figure. No physical line number appears in a generated annotation, and a statement
outside a proved body carries none of these fields.

## Halving loop

For a proved logarithmic bound the mapping emits the same size field and, on the loop alone, two count fields:
`Iterations` and `Evaluations` are the exact floor formulas, each carrying the mandatory scope qualifier
`per execution`. This is the real `--dry-run` diff for the canonical halving declaration at the default `statements`
level, with the Go indentation shown as spaces and a blank context line shown without the diff's leading space:

```diff
--- a/halve.go
+++ b/halve.go
@@ -1,9 +1,30 @@
 package demo

+// gobigo:begin
+// gobigo| Function: Halve
+// gobigo| Input size: N = max(1, n)
+// gobigo| Time: Θ(1 + log₂ N)
+// gobigo| Additional space: Θ(1)
+// gobigo| Output space: Θ(1)
+// gobigo:end:sep
+
 // Halve divides n by two while n is greater than one.
 func Halve(n int) int {
+        // gobigo:begin
+        // gobigo| Input size: N = max(1, n) at loop entry
+        // gobigo| Time: Θ(1 + log₂ N)
+        // gobigo| Iterations: ⌊log₂ N⌋ (per execution)
+        // gobigo| Evaluations: ⌊log₂ N⌋ + 1 (per execution)
+        // gobigo:end
         for n > 1 {
+                // gobigo:begin
+                // gobigo| Input size: N = max(1, n) at loop entry
+                // gobigo| Time: Θ(1)
+                // gobigo| Cumulative time: Θ(log₂ N)
+                // gobigo| Executions: ⌊log₂ N⌋ (per execution)
+                // gobigo:end
                 n /= 2
         }
+        // gobigo Time: Θ(1)
         return n
 }
```

The declaration block states the input size before the time and, for this signature, the two constant storage
measures the halving rule proves for the declaration; the loop-only block adds both counts after the time, with the
size as it stands at loop entry, and no statement inside the declaration carries a storage measure. The two counts
are exact frequencies with the mandatory scope qualifier — never bounds. The halving assignment is a direct
statement of that proved body, so it carries the same size, its own `Θ(1)`, and the cumulative work of one entry into
the loop. The comparison carries none of it, because it is an expression and not a target, and the loop already
reports its count as `Evaluations`. A declaration the lift refuses is annotated with whatever the ordinary
composition established for it.

## Nested ranges

For nested ranges, the declaration and outer loop share a single `Input size` field per annotation.
The loop measures both lengths at outer entry. Its `Iterations` field counts outer iterations only.
The inner range measures its own length at that same entry and counts its own iterations.
Here is the default `statements` preview for `pairs.go`, with tabs expanded and trailing spaces omitted.

```diff
--- a/pairs.go
+++ b/pairs.go
@@ -1,11 +1,35 @@
 package demo

+// gobigo:begin
+// gobigo| Function: Pairs
+// gobigo| Input size: n = len(xs) and m = len(ys)
+// gobigo| Time: Θ(1 + n·(m + 1))
+// gobigo:end:sep
+
 func Pairs(xs, ys []int) int {
+       // gobigo Time: Θ(1)
        total := 0
+       // gobigo:begin
+       // gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry
+       // gobigo| Time: Θ(1 + n·(m + 1))
+       // gobigo| Iterations: n (per execution)
+       // gobigo:end
        for _, x := range xs {
+               // gobigo:begin
+               // gobigo| Input size: m = len(ys) at outer range entry
+               // gobigo| Time: Θ(1 + m)
+               // gobigo| Iterations: m (per outer iteration)
+               // gobigo:end
                for _, y := range ys {
+                       // gobigo:begin
+                       // gobigo| Input size: n = len(xs) and m = len(ys) at outer range entry
+                       // gobigo| Time: Θ(1)
+                       // gobigo| Cumulative time: Θ(n·m)
+                       // gobigo| Executions: n·m (total)
+                       // gobigo:end
                        total += x + y
                }
        }
+       // gobigo Time: Θ(1)
        return total
 }
```

The addition keeps its `Θ(1)` bound and carries the pair's cumulative work, naming both sizes at outer entry with
`Θ(n·m)` cumulative time and `n·m` total executions.

## Indexed loops

For the indexed product, each conditional bound includes its assumption about `len`.
The outer loop annotation counts iterations and guard evaluations. Use `explain` for the inner
counts and cumulative work.
Here is the default `statements` preview for `products.go`, with tabs expanded and trailing spaces omitted.

```diff
--- a/products.go
+++ b/products.go
@@ -1,11 +1,36 @@
 package demo

+// gobigo:begin
+// gobigo| Function: Products
+// gobigo| Input size: n = len(a) and m = len(b)
+// gobigo| Time: Θ(1 + n·(m + 1)) (conditional)
+// gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
+// gobigo+ same package, which this analysis cannot read
+// gobigo:end:sep
+
 func Products(a, b []int) int {
+       // gobigo Time: Θ(1)
        total := 0
+       // gobigo:begin
+       // gobigo| Input size: n = len(a) and m = len(b) at outer loop entry
+       // gobigo| Time: Θ(1 + n·(m + 1)) (conditional)
+       // gobigo| Iterations: n (per execution)
+       // gobigo| Evaluations: n + 1 (per execution)
+       // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
+       // gobigo+ same package, which this analysis cannot read
+       // gobigo:end
        for i := 0; i < len(a); i++ {
+               // gobigo:begin
+               // gobigo| Input size: m = len(b)
+               // gobigo| Time: Θ(1 + m) (conditional)
+               // gobigo| Assumptions: the predeclared name is not shadowed by a declaration in another file of the
+               // gobigo+ same package, which this analysis cannot read
+               // gobigo:end
                for j := 0; j < len(b); j++ {
+                       // gobigo Time: Θ(1)
                        total += a[i] * b[j]
                }
        }
+       // gobigo Time: Θ(1)
        return total
 }
```

## Conditional increment

For `positive.go`, the `if` counts evaluations and the increment counts matches.
This is the default `statements` preview with tabs expanded and trailing spaces omitted.

```diff
--- a/positive.go
+++ b/positive.go
@@ -1,11 +1,39 @@
 package demo

+// gobigo:begin
+// gobigo| Function: CountPositive
+// gobigo| Input size: n = len(values)
+// gobigo| Time: Θ(1 + n)
+// gobigo| Additional space: Θ(1)
+// gobigo| Output space: Θ(1)
+// gobigo| Total space: Θ(1 + n)
+// gobigo:end:sep
+
 func CountPositive(values []int) int {
+       // gobigo Time: Θ(1)
        count := 0
+       // gobigo:begin
+       // gobigo| Input size: n = len(values)
+       // gobigo| Time: Θ(1 + n)
+       // gobigo| Iterations: n (per execution)
+       // gobigo:end
        for _, v := range values {
+               // gobigo:begin
+               // gobigo| Input size: n = len(values) at range entry
+               // gobigo| Time: Θ(1)
+               // gobigo| Cumulative time: Θ(n)
+               // gobigo| Evaluations: n (per execution)
+               // gobigo:end
                if v > 0 {
+                       // gobigo:begin
+                       // gobigo| Input size: n = len(values) at range entry
+                       // gobigo| Time: Θ(1)
+                       // gobigo| Cumulative time: O(n)
+                       // gobigo| Executions: 0 to n (per execution)
+                       // gobigo:end
                        count++
                }
        }
+       // gobigo Time: Θ(1)
        return count
 }
```

The two counts differ in kind. `Evaluations` is the exact number of times the block ran its condition over one entry
into the range, which the loop's proved body count fixes, and its figure is the tight `Θ(n)`. `Executions` is the
span the guarded statement covers, because which elements satisfy the condition is a property of the data, so its
figure is the upper bound `O(n)` and no exact count is claimed. The condition is an expression and not a target, so
it carries no annotation of its own. The declaration's block states the storage the shape proves beside the bound:
[declaration storage for a guarded count](analysis/storage.md#declaration-storage-for-a-guarded-count).

[Documentation index](README.md)
