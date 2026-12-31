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
time and space complexity. It runs locally as a standalone tool, with no AI service and no
project configuration to set up. A cost the evidence cannot support stays unknown, and a
conditional bound names the assumptions it rests on. Use it to inspect a loop, compare
algorithms or preview complexity comments alongside your code.
<!-- markdownlint-enable MD033 MD041 -->

## Quickstart

With Go 1.27 or newer, run your first analysis from a fresh checkout.
`go run` builds the CLI automatically.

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

[CountPositive](examples/traversal.go) visits all `n` elements, even when none are positive.
The `1` accounts for the fixed work when the slice is empty.

## Install

From the checkout, install `gobigo` for use in any Go project.

```bash
go install ./cmd/gobigo
gobigo --help
```

If your shell cannot find `gobigo`, add the directory from `go env GOBIN` to `PATH`. If empty,
use the `bin` directory under the first `GOPATH` entry (usually `$HOME/go/bin`).
For a local build, plain `make` or `make build` writes `./bin/gobigo`.

## Try the commands

These examples leave the source unchanged. Substitute your own files or directories.

```bash
gobigo explain examples/traversal.go
gobigo check --max-time=constant examples/scalar.go
gobigo annotate --dry-run examples/traversal.go
gobigo strip --dry-run examples/traversal.go
```

On macOS and Linux, review the diff before removing `--dry-run` to write changes.
See [commands and flags](docs/cli.md) and [annotation safety](docs/cli.md#annotate-and-strip-commands).

## Status and guides

GoBigO checks each file independently by default and leaves unproved costs unknown.
Use [`--package`](docs/cli.md#package-analysis) to include neighboring definitions.
Conditional bounds list their assumptions. See the [analysis guide](docs/analysis.md) for supported
patterns and the [roadmap](docs/concept.md#7-milestones) for current priorities and progress.

- [Run eight examples](examples/README.md) and [understand the results](docs/analysis.md).
- [Check a budget](docs/check.md) or [compare two revisions](docs/check.md#compare-two-revisions).
  Exit codes are `0` for success, `1` for an error, `2` for a violation and `3` for
  an inconclusive result. A bare `gobigo check ./...` inventories declarations and
  exits `3` because no budget was selected. Add
  [`--protect-proven`](docs/check.md#protect-the-proofs-a-baseline-already-holds) to
  `gobigo compare` to protect the baseline's proved declarations without certifying the rest.
- [Browse all guides](docs/README.md), including development, QA and design notes.

## License

GoBigO is licensed under the Apache License, Version 2.0.
See [LICENSE](LICENSE) for details.

Copyright © 2026 Brian McGowan.
