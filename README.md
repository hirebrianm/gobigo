# GoBigO

**Understand complexity. One statement at a time.**

GoBigO is a Go-native static analysis and educational tool designed to reveal, explain, and annotate the algorithmic
complexity of Go source code. It aims to show not only how an entire function scales, but how individual
declarations, expressions, function calls, branches, and loops contribute to that result.

Its goal is to make complexity analysis a practical part of writing, reviewing, and understanding real Go programs.

> **Project status:** Initial design. The analyzer and CLI are not yet implemented. The examples and commands below
> describe the intended behavior, not currently available functionality.

## Motivation

Knowing that an algorithm is O(n²) is useful. Understanding exactly which operations produce that bound, why they do
so, and whether a different approach would improve it is considerably more useful.

GoBigO is intended to help developers:

- Understand time and space complexity directly in their own source code.
- See how individual operations compose into block, function, and package-level analysis.
- Distinguish local operation costs from costs accumulated across repeated execution.
- Recognize auxiliary memory, output storage, allocation growth, and time-space trade-offs.
- Evaluate potential optimizations without automatically rewriting working code.
- Learn to reason about algorithms through transparent, evidence-based explanations.

## Example

Consider the following function, which counts pairs of equal integers. The proposed annotation mode makes the
analysis visible alongside the original implementation.

```go
// CountEqualPairs counts unordered pairs of equal values.
//
// gobigo:begin
// Input size:      n = len(values)
// Time (best):     Θ(n²)
// Time (worst):    Θ(n²)
// Auxiliary space: Θ(1)
// Output space:    Θ(1)
// Total space:     Θ(n), including logical input storage
// Reason:          The loops examine n(n-1)/2 pairs.
// Improvement:     A frequency map can count pairs in expected O(n) time
//                  using O(n) auxiliary space in the worst case.
// Assumptions:     Fixed-width integers and the usual hash-table cost model.
// gobigo:end
func CountEqualPairs(values []int) int {
    // gobigo: Time Θ(1) | Additional space Θ(1)
    n := len(values)

    // gobigo: Time Θ(1) | Additional space Θ(1)
    count := 0

    // gobigo: Iterations Θ(n) | Inclusive time Θ(n²)
    for i := 0; i < n; i++ {
        // gobigo: Iterations n-i-1 | Inclusive time O(n-i) per outer iteration
        // gobigo: Cumulative body iterations n(n-1)/2
        for j := i + 1; j < n; j++ {
            // gobigo: Condition Θ(1) per evaluation | Evaluations Θ(n²)
            if values[i] == values[j] {
                // gobigo: Time Θ(1) per execution | Cumulative time O(n²)
                count++
            }
        }
    }

    // gobigo: Time Θ(1) | Output space Θ(1)
    return count
}
```

The inner loop executes a decreasing number of times as the outer loop advances. Although it does not perform n
iterations on every pass, the combined number of comparisons grows quadratically:

```text
(n-1) + (n-2) + ... + 1 + 0 = n(n-1)/2 = Θ(n²)
```

The increment is constant-time when executed, but its cumulative cost depends on the input values. It may execute
zero times or once for every pair.

A frequency-map approach can avoid enumerating the pairs:

```go
func CountEqualPairs(values []int) int {
    seen := make(map[int]int)
    count := 0

    for _, value := range values {
        count += seen[value]
        seen[value]++
    }

    return count
}
```

Under the usual expected hash-table cost assumptions, this has expected O(n) time and O(d) auxiliary space, where d
is the number of distinct input values and d ≤ n. This illustrates the time-space trade-off without implying that
Go's language specification guarantees constant-time map operations.

## Planned capabilities

| Capability | Purpose |
| --- | --- |
| Function and method analysis | Summarize time and space complexity. |
| Statement and expression analysis | Explain the cost of individual operations. |
| Hierarchical analysis | Combine local, inclusive, and cumulative costs. |
| Symbolic input sizes | Preserve independent variables such as n, m, and k. |
| Time analysis | Distinguish best, worst, expected, and amortized costs when justified. |
| Space analysis | Distinguish auxiliary, output, stack, peak, and cumulative allocation costs. |
| Reversible annotations | Insert, refresh, preview, and remove tool-owned comments. |
| Optimization guidance | Explain candidate improvements, prerequisites, and trade-offs. |
| Confidence and evidence | Distinguish established results, conditional bounds, estimates, and unknowns. |
| Reference algorithms | Provide educational examples and regression tests for the analyzer. |

## Proposed command-line interface

The following commands illustrate the planned interface. They are not executable until the corresponding features
are implemented.

```bash
# Analyze individual files or packages without changing files.
gobigo analyze allocator.go
gobigo analyze ./...

# Explain a file in detail.
gobigo explain allocator.go

# Preview source annotations without changing files.
gobigo annotate --dry-run allocator.go

# Annotate a single file, multiple files, a package, or all packages.
gobigo annotate --detail=statements allocator.go
gobigo annotate allocator.go scheduler.go
gobigo annotate ./internal/allocator
gobigo annotate ./...

# Remove only annotations generated by GoBigO.
gobigo strip allocator.go
gobigo strip ./...
```

All source-oriented commands should accept individual Go files, multiple explicit Go files, package directories,
and recursive package patterns. Standalone Go files must be supported without requiring a module or Git repository.
Related source may be loaded for analysis, but annotation and strip operations must only modify selected files.
If full type information cannot be resolved, the analyzer should report supported results and explicit uncertainty.

Planned annotation detail levels:

| Level | Coverage |
| --- | --- |
| `summary` | Functions and methods. |
| `blocks` | Functions, loops, branches, and other control-flow blocks. |
| `statements` | Individual declarations, assignments, calls, and statements. |
| `expressions` | Relevant subexpressions, represented safely at their enclosing source location. |
| `educational` | Detailed reasoning, symbolic derivations, assumptions, and supported improvement suggestions. |

Additional capabilities under consideration include machine-readable reports, complexity comparisons between
revisions, editor integrations, complexity regression checks, and interactive exercises. They are not part of the
initial implementation commitment.

## Design principles

**Correctness before coverage.** A justified unknown result is preferable to an incorrect complexity classification.
GoBigO must not infer complexity solely from the presence or nesting depth of loops.

**Explainability.** Results should identify the input-size variables, operation costs, execution frequencies,
assumptions, and aggregation rules that support them.

**Reversible, non-destructive annotations.** Generated comments must be identifiable and removable without deleting
developer comments or changing executable code. Annotating and stripping an unchanged file must restore its original
bytes.

**Deterministic operation.** Identical source, analysis configuration, and tool version should produce identical
results.

**Go-native and local-first.** The core analyzer is intended to use Go's syntax and type-analysis infrastructure
without requiring an external service or an AI model.

**Incremental scope.** Start with a small, verified set of Go constructs. Expand only as correctness tests and
supporting analysis are established.

## Architecture and development

GoBigO will separate source loading, symbolic complexity analysis, and presentation. Its internal analysis model
will represent source locations, operation costs, execution bounds, evidence, and uncertainty. The same model can
drive source annotations, terminal reports, and future integrations.

See the [initial project concept](docs/concept.md) for the proposed analysis semantics, annotation contract,
architecture, and milestone roadmap.

Development will use a common local quality-assurance workflow, with validation through GitLab CI and GitHub Actions
as the implementation matures.

### Local quality assurance

Install the Go-native Markdown linter using the version specified in the Makefile:

```bash
go install github.com/mrueg/goldmark-lint/cmd/goldmark-lint@v0.6.3
```

Ensure the Go binary installation directory is on your `PATH`. Run `make help` for available targets and `make qa`
to validate the repository. Stage new files before the final QA run so Git whitespace checks include them.

QA is validation-only. Use `make docs-fix-preview` to preview suggested Markdown corrections without editing files.

## Limitations

Static analysis cannot reliably determine the exact complexity of every arbitrary program. Recursion, data-dependent
bounds, dynamic dispatch, concurrency, opaque calls, and memory lifetimes can make a result conditional or
impossible to establish with the available information.

Asymptotic complexity is also not a prediction of wall-clock performance. Compiler optimizations, runtime behavior,
hardware, constant factors, and workload characteristics affect actual performance.

GoBigO will expose these limitations rather than conceal them behind misleading precision.

## License

GoBigO is licensed under the Apache License, Version 2.0.
See [LICENSE](LICENSE) for details.

Copyright © 2026 Brian McGowan.
