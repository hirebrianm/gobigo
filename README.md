# GoBigO

**Understand complexity. One statement at a time.**

[![CI](https://github.com/hirebrianm/gobigo/actions/workflows/ci.yml/badge.svg)](https://github.com/hirebrianm/gobigo/actions/workflows/ci.yml)

GoBigO is a Go-native static analysis and educational tool designed to reveal, explain, and annotate the algorithmic
complexity of Go source code. It aims to show not only how an entire function scales, but how individual
declarations, expressions, function calls, branches, and loops contribute to that result.

Its goal is to make complexity analysis a practical part of writing, reviewing, and understanding real Go programs.

> **Project status:** Foundation milestone (M0.3). The Go module, a CLI skeleton (`help` and `version`), the local QA
> workflow, and continuous integration are implemented. The analyzer and the analysis commands are not yet implemented.
> The examples and commands describe the intended behavior, not currently available functionality.
> See [Building and running the CLI](#building-and-running-the-cli) for what works today.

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
are implemented. Only `help` and `version` are implemented today; see
[Building and running the CLI](#building-and-running-the-cli).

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

Development uses a common local quality-assurance workflow; see [Continuous integration](#continuous-integration)
for the pipelines that run the same validation.

### Continuous integration

GitLab is the authoritative repository; GitHub is its public mirror. Both run the same validation and build sequence
on every push and merge request or pull request:

1. `make qa` — formatting, `go vet`, golangci-lint, Markdown lint, gosec, tests with race detection, and whitespace
   validation. Any failing check fails the pipeline.
2. `make build` — compiles `./bin/gobigo`.
3. Smoke checks — the built executable's `--help` and `--version` commands must exit with status 0.

CI installs the pinned QA tools with `make install-tools` before validating. `make qa` itself never installs tools or
modifies files. QA tool versions are defined once, in the Makefile, and both pipelines use those exact versions.

The CI toolchain is pinned to the exact patch version Go 1.27.4, with `GOTOOLCHAIN=local` so pipelines never switch
toolchains automatically. This is distinct from the minimum supported Go version: `go.mod` declares `go 1.27` as the
minimum, and the CI toolchain (1.27.4) satisfies it while matching the version used to verify development.

| Pipeline | Configuration | Triggers |
| --- | --- | --- |
| GitLab CI (authoritative) | `.gitlab-ci.yml` | Branch pushes, tag pushes, and merge requests; a duplicate branch pipeline is suppressed when a merge request is open for the same ref. |
| GitHub Actions (public mirror) | `.github/workflows/ci.yml` | Pushes to `main` (including commits mirrored from GitLab) and pull requests against `main`. |

Caching keeps pipelines fast without storing build output or Git validation artifacts: the Go module and build caches
are reused across runs (a persistent cache volume on GitLab; `actions/setup-go` caching on GitHub). Whitespace
validation uses throwaway index and object stores and is never cached. The badge above reports the GitHub mirror's
workflow status.

### Requirements

- Go 1.27 or newer. The module declares `go 1.27` as the minimum; development and both CI pipelines use the exact
  patch version 1.27.4.
- QA tooling, installed at the versions pinned in the Makefile and expected on your `PATH`:

```bash
make install-tools
```

| Tool | Version | Responsibility |
| --- | --- | --- |
| goldmark-lint | v0.6.3 | Markdown linting. |
| golangci-lint | v2.15.0 | Go linting. |
| gosec | v2.30.0 | Security scanning. |

### Building and running the CLI

Build the `gobigo` executable into `./bin`:

```bash
make build
./bin/gobigo --help
```

Development builds report version `dev`. Override the version at link time with:

```bash
make build VERSION=v0.1.0
```

Implemented commands:

| Command | Behavior |
| --- | --- |
| `gobigo` (no arguments) | Print help to standard output; exit status 0. |
| `gobigo --help`, `gobigo -h`, `gobigo help` | Print help to standard output; exit status 0. |
| `gobigo --version`, `gobigo -v`, `gobigo version` | Print the version to standard output; exit status 0. |

Unknown commands, unknown flags, and extra arguments to `help` or `version` exit with status 1 and print an
actionable error to standard error. A failure writing help, version, or diagnostic output also exits with status 1.
The `analyze`, `explain`, `annotate`, and `strip` commands described below are planned and are not yet implemented.

### Local quality assurance

Run `make help` for the available targets and `make qa` to validate the repository.
Whitespace validation covers staged, unstaged, and new nonignored files, so new files do not need to be staged
before QA. When preparing an approved commit, still run the final QA pass after staging.

| Target | Responsibility |
| --- | --- |
| `make install-tools` | Install the pinned QA tools (goldmark-lint, golangci-lint, gosec); explicit and opt-in. |
| `make qa` | Run all validation checks; validation-only, never modifies source files. |
| `make fmt` | Format Go sources (modifies files). |
| `make fmt-check` | Verify Go formatting without modifying files. |
| `make vet` | Run `go vet` static analysis. |
| `make lint-go` | Run golangci-lint. |
| `make lint` | Run golangci-lint and the Markdown linter. |
| `make security` | Run the gosec security scan. |
| `make test` | Run Go unit tests. |
| `make test-race` | Run Go tests with race detection. |
| `make test-cover` | Measure test coverage (writes `coverage.out`). |
| `make docs-lint` | Lint Markdown documents. |
| `make docs-fix-preview` | Preview suggested Markdown corrections without editing files. |
| `make whitespace-check` | Validate whitespace in staged, unstaged, and new nonignored files. |
| `make build` | Build the executable into `./bin`. |
| `make clean` | Remove generated build artifacts. |

`make qa` combines `fmt-check`, `vet`, `lint`, `security`, `test-race`, and `whitespace-check`; `lint` runs both
`lint-go` and `docs-lint`. `make whitespace-check` validates staged changes, unstaged changes, and new nonignored
files — including filenames containing spaces — against a throwaway index and object store (GIT_INDEX_FILE,
GIT_OBJECT_DIRECTORY, and GIT_ALTERNATE_OBJECT_DIRECTORIES), so it never modifies the repository index or object
database, never persists untracked file contents as Git objects, and never requires staging new files first.
QA is validation-only: it never formats, repairs, annotates, or otherwise modifies repository source files.
Use `make fmt` to format Go sources and `make docs-fix-preview` to preview suggested Markdown corrections
without editing files.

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
