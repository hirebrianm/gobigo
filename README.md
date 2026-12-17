<!-- markdownlint-disable MD033 MD041 -->
<h1 align="center">
  <img src="docs/assets/gobigo.png" alt="GoBigO — algorithmic complexity analysis for Go" width="480">
</h1>

<p align="center"><strong>Understand complexity. One statement at a time.</strong></p>

<p align="center">
  <a href="https://github.com/hirebrianm/gobigo/actions/workflows/ci.yml">
    <img src="https://github.com/hirebrianm/gobigo/actions/workflows/ci.yml/badge.svg" alt="CI">
  </a>
</p>

<p align="center">
  <a href="docs/cli.md#building-and-running-the-cli">Build</a> ·
  <a href="docs/analysis.md">Analyze</a> ·
  <a href="docs/check.md">Check</a> ·
  <a href="docs/cli.md#annotate-and-strip-commands">Annotate</a> ·
  <a href="examples/README.md">Examples</a>
</p>

GoBigO analyzes Go source and explains how the work inside a function contributes to its
time and space complexity. Use it to inspect a loop, compare algorithms or preview
complexity comments alongside your code.
<!-- markdownlint-enable MD033 MD041 -->

## Quickstart

With Go 1.27 or newer, try a slice traversal. `go run` builds the CLI automatically.

```bash
git clone https://github.com/hirebrianm/gobigo.git
cd gobigo
go run ./cmd/gobigo analyze examples/traversal.go
```

Look for these lines in the report.

```text
examples/traversal.go
  func CountPositive, line 4: Θ(1 + n)
    size: n = len(values), measured over one invocation of the declaration
```

[CountPositive](examples/traversal.go) visits every element, even when none are positive.
The work grows linearly with the slice length `n`. The `1` accounts for the fixed work
that remains when the slice is empty.

## Install

To use GoBigO in other projects, install it from the cloned repository.

```bash
go install ./cmd/gobigo
gobigo --help
```

Add Go's binary directory to your `PATH` if your shell cannot find `gobigo`. Go uses
`GOBIN` when set, otherwise the `bin` directory under the first `GOPATH` entry
(usually `$HOME/go/bin`). For a local build, run `make build` and use `./bin/gobigo`.

## Explore the commands

Try these commands in the checkout. They leave your source files unchanged.

```bash
gobigo analyze examples/pairs.go
gobigo explain examples/traversal.go
gobigo check --max-time=constant examples/scalar.go
gobigo annotate --dry-run examples/traversal.go
gobigo strip --dry-run examples/traversal.go
```

Use your own file or package path in place of `examples/traversal.go`. Review the diff before removing
`--dry-run` to write changes. See [commands and flags](docs/cli.md).

[Budget checks](docs/check.md) exit with `0` for a pass, `1` for an error, `2` for a
proven violation and `3` for an inconclusive result. Running `gobigo check ./...` lists
declarations without choosing a budget, so it exits with `3` on a successful inventory.

## Status and documentation

[Milestones through M7.2](docs/concept.md#package-analysis-and-next-milestones) are implemented.
GoBigO checks each file independently by default. For types and simple calls defined in
neighboring files, try
[`gobigo analyze --package .`](docs/cli.md#package-analysis). Conditional bounds list their
assumptions. Work without enough evidence stays unknown.

- [Run seven examples](examples/README.md), including two ways to count equal pairs.
- [Understand a result](docs/analysis.md) and see which Go patterns the analyzer recognizes.
- [Compare two revisions](docs/check.md#compare-two-revisions) using saved budget reports.
- [Browse the documentation](docs/README.md) for annotation safety, development, QA and the roadmap.

## License

GoBigO is licensed under the Apache License, Version 2.0.
See [LICENSE](LICENSE) for details.

Copyright © 2026 Brian McGowan.
