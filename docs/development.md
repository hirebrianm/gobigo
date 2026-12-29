# Development

To build the CLI without installing QA tools, see the [quickstart](../README.md#quickstart).

## Requirements

Use Go 1.27 or newer. Both CI pipelines use Go 1.27.4 with `GOTOOLCHAIN=local`.

Native development needs the three QA tools below. Install them and put [Go's binary
directory](../README.md#install) on your `PATH`. The [Makefile](../Makefile) pins the
versions for local checks and CI.

```bash
make install-tools
```

| Tool | Version | Responsibility |
| --- | --- | --- |
| goldmark-lint | v0.6.3 | Markdown linting. |
| golangci-lint | v2.15.0 | Go linting. |
| gosec | v2.30.0 | Security scanning. |

## Local quality assurance

Run `make qa` after the final edit of each implementation, correction or recovery.
It checks formatting, runs `go vet`, lints Go and Markdown, runs gosec
and the race tests, and checks whitespace. It leaves source files unchanged.

Review the staged changes before committing and confirm they match the
validated work. Stage only the intended changes so unrelated work stays out of
the commit. Staging unchanged content does not require repeating full QA. If
the proposed commit differs from the validated work, validate the proposed
changes before acceptance.

Use `make help` to list all targets.

| Target | Responsibility |
| --- | --- |
| `make install-tools` | Install the pinned QA tools. |
| `make qa` | Run the required checks. |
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
| `make build` | Build the executable into `./bin`. Plain `make` runs this target. |
| `make clean` | Remove generated build artifacts. |
| `make complexity-check` | Inventory this revision's declarations in a separate advisory check. |
| `make complexity-report` | Print a JSON budget report for non-test Go files to standard output. |

`make whitespace-check` includes staged, unstaged and new nonignored files, including
paths with spaces. It uses a temporary Git index and object store. You can check new files
before staging without recording their contents in the repository's object database.

## Exercise difficult inputs

The regular tests run the saved fuzz seeds. For a longer search, run one target at
a time from the repository root.

```bash
go test -run '^$' -fuzz '^FuzzAnalyze$' -fuzztime 1m ./internal/analysis
go test -run '^$' -fuzz '^FuzzDecode$' -fuzztime 1m ./internal/checkreport
go test -run '^$' -fuzz '^FuzzStrip$' -fuzztime 1m ./internal/annotate
```

All three targets check that input bytes stay intact.

- `FuzzAnalyze` varies Go source, including incomplete syntax and type errors.
  It checks result order, node identity and the separation of unknown time
  from best and worst cases. The analyzer never runs the input program.
- `FuzzDecode` checks that rejected JSON produces no partial report and
  that accepted reports survive a JSON round trip.
- `FuzzStrip` checks that stripping changes only the reported byte ranges.

To measure decoding time and allocations for a report with 10,000 findings, run
the benchmark on both revisions with the same machine and Go version.

```bash
go test -run '^$' -bench '^BenchmarkDecodeReport$' -benchmem -count 5 ./internal/checkreport
```

To measure how type errors affect analysis, run the same 2,000 functions with
zero, 20 and 1,000 diagnostics. The benchmark reuses the parsed file and
includes type checking. It excludes parsing and report formatting.

```bash
go test -run '^$' -bench '^BenchmarkAnalyzeDiagnostics$' -benchmem -count 5 ./internal/analysis
```

## Save a complexity report

For a snapshot of GoBigO itself, run this from the repository root.

```bash
make -s complexity-report > before.json
```

The target builds a temporary copy of the current revision and runs
`gobigo check --package --json --max-time=constant ./...`. A successful Make run
means the report is ready. Check its `outcome` for the budget result. Keep diagnostics
on standard error and discard the output if Make fails.

To try this in CI, save the file only after a successful run. Repeat on the second
revision with `after.json` and run `gobigo compare before.json after.json` with a
compatible binary. The target leaves artifact storage to the caller. Neither pipeline
requires this step.

Each revision builds its own analyzer, so a difference can reflect changes to the
tool itself. To isolate changes in the code under review, use the
[same binary for both checks](check.md#compare-two-revisions).

### Reconcile two revisions

For a milestone-scale comparison, `tools/measure/measure.sh` measures two revisions of
the analyzer over one frozen corpus and writes a reconciled Markdown report. The step
is opt-in and never part of `make qa`. Run it from the repository root and redirect the
report, which is the only thing it writes to stdout.

```bash
bash tools/measure/measure.sh d9c0955 39c4bcd > /tmp/gobigo-measure.md
```

Both revisions must be trusted local commits and `BASE` must be a strict ancestor of
`CANDIDATE`, because the order carries the direction of every figure. The script
exports the corpus and each analyzer with `git archive` into a private temporary
directory, builds a `gobigo` from each of the two commits offline with
`GOTOOLCHAIN=local`, `GOWORK=off`, `GOFLAGS=-mod=readonly` and `GOPROXY=off`, runs
both over the same corpus and removes the directory on exit. Nothing is written
inside the checkout, no analyzed project is compiled or run, and nothing is
downloaded. Keep only the report a run generated successfully.

Use the previous accepted tip as `BASE` for an incremental comparison. Record a
cumulative comparison separately against `e004d9b`, the audited M10 revision the
milestone records compare from.

Each corpus group receives one `gobigo check --package --json --max-time=constant` and
one `gobigo explain --package` invocation, twice per revision, and a capture stops when
the second run differs in stdout, stderr or exit status. Only group 1 is the exported
corpus, which selects `cmd/...` and `internal/...` at the pin `28de361`. Groups 2 and
3 name absolute directories in the local `GOROOT` and module cache that the
[baseline](concept.md#measurement-baseline) lists, assumed to stay present and
unchanged. The script warns when the toolchain or platform is not Go 1.27.4 on
Darwin arm64, and the report states the same in its provenance. The held-out group 4
stays independent of this driver.

### Read the generated report

Keep the generated provenance and tables together. Record interpretation separately.
Driver success means it produced a report. Each captured command has its own status.

- `check` counts established, conditional and unknown time bounds over **all
  evaluated declarations**. Only established bounds can certify compliance. Under
  the constant budget a proven violation exits `2` even with inconclusive results.
  Without a violation, unresolved work exits `3`.
- Match declarations by file, name and line. Compare their verdicts separately
  from their time bounds. Even if a supported bound renders identically, the
  report flags changes to the underlying time record, including assumptions.
- `explain` supplies statement headers with exactly four leading spaces. Bounded
  includes conditional results. A local statement bound alone cannot establish
  a whole declaration. Statements match by file, line and column. Storage rows
  match by declaration and measure. Both comparisons use rendered bounds only.

Review gains, losses and transitions even when net change is zero. The same totals
can hide a lost proof and a new one elsewhere. Check specific claims against the
source at the reported positions, especially after changes to the `explain` format.
Measure elapsed time, runtime memory and report size separately.

### Support a new proof rule

Test the rule against the cases that would invalidate its own premise, in proportion
to what it claims. Which of these apply follows from the rule's stated scope.

- Object identity, not spelling. Cover an alias and a shadowed predeclared name.
- Trace an inferred constant back to its declaration, and check a broken or unresolved
  dependency even where `go/types` recovers a value or type.
- Check a nested type or expression inside the initializer.
- Compare package analysis against isolated analysis when siblings matter, and keep an
  unaffected valid neighbour in the fixture.
- Check that local evidence cannot promote a whole declaration, and that violation
  precedence still holds beside inconclusive work.
- If a fixture now qualifies, keep its original refusal case alive with a near miss
  that still invalidates the proof.

## Branch management

`main` is the integration branch. Give each development branch a descriptive
name that identifies its purpose. Avoid reusing historical branch names.
Reserve tags for releases and significant project milestones.

- **Commits** land locally once the work is complete, validated and
  independently accepted within its assigned scope. Routine local commits need
  no further approval. Pushes, merges, rebases, tagging, publication, branch
  deletion and Git cleanup stay with the repository owner.
- **On GitLab**, keep published branches after merging so their names continue
  to identify the original work. Deleting a remote branch requires an explicit
  decision by the repository owner.
- **Locally**, remove a development branch only after all its commits are in
  `origin/main` and the [GitLab pipeline](#continuous-integration) for that
  revision of `main` has passed. Preserve any unmerged or unpublished work.

## Continuous integration

GitLab is the authoritative repository and GitHub is its public mirror. Both run the same three jobs in order.

1. **QA** runs `make qa`. A failure skips both remaining jobs.
2. **[Advisory self-check](#the-advisory-self-check-trial)** runs `make complexity-check`.
   The build waits for the result and can proceed even if the check fails.
3. **Build** runs `make build` and verifies that `./bin/gobigo --help` and
   `./bin/gobigo --version` both succeed.

| Pipeline | Configuration | Triggers |
| --- | --- | --- |
| GitLab CI (authoritative) | `.gitlab-ci.yml` | Branch pushes, tag pushes, and merge requests. An open merge request suppresses the duplicate branch pipeline. |
| GitHub Actions (public mirror) | `.github/workflows/ci.yml` | Pushes to `main` (including commits mirrored from GitLab) and pull requests against `main`. |

The GitLab jobs run on the prebuilt Go Builder image — one `default:image` reference
pinned by tag and digest — which provides the Go toolchain, make, Git, the C toolchain
and the QA tools, so GitLab installs nothing. GitHub Actions and native development
install the pinned tools with `make install-tools` instead. The Makefile's tool gates
check presence only, not versions: when the toolchain or a QA tool changes, compare the
image's versions against the Makefile pins and bump the image tag and digest together.

CI reuses the Go module and build caches. It discards temporary Git validation files.
The [README badge](../README.md) reports the GitHub mirror's workflow status.

## The advisory self-check trial

Use `make complexity-check` to see how much of GoBigO's own code it can analyze.
The target builds the current checkout in a private temporary directory, runs
`gobigo check ./...` and removes the directory on exit. It works without an installed
GoBigO or any QA tools. The build uses the local toolchain, ignores any surrounding
`go.work` and keeps module resolution offline with `GOWORK=off`, `GOFLAGS=-mod=readonly`
and `GOPROXY=off`.

**An inconclusive inventory is expected.** The command selects no budget. It counts
established, conditional and unknown results and certifies no declarations. To evaluate
a policy, see [budget checks](check.md).

| CLI status | Meaning | Make target |
| --- | --- | --- |
| 3 | Inconclusive, the expected inventory result | Succeeds |
| 0 or 2 | With a selected budget, a pass or a proven violation | Succeeds and reports the status |
| 1 | Invocation, input, analysis or output failure | Fails |
| Other | Unexpected status | Fails |

The target captures the CLI status directly. Check the labeled output when diagnosing a
failure. Make can return its own status 2 for a failed recipe. A failed build also fails
the target before the CLI runs.

Both CI jobs show the make status. GitLab uses `allow_failure` and GitHub uses
`continue-on-error`. On success, the logs show the declaration counts, outcome, limits and
local reproduction command. On failure, they show the final 40 log lines with a prefix
to prevent runner commands. Both paths replace nonprintable bytes with `?` and retain
line breaks. The full report stays local to the job and is discarded afterward.

Most declarations still have unknown cost. Single-file analysis cannot resolve many
dependencies. Before enforcing a budget, measure proof coverage and consistency over
repeated runs on representative projects.

### Measure local overhead

To compare a cold build with a warm one, run the target twice with a separate Go cache.

```bash
(
  cache=$(mktemp -d)
  trap 'rm -rf "$cache"' EXIT
  export GOCACHE="$cache"
  time make complexity-check
  time make complexity-check
)
```

The first run populates the cache, including the standard library. The second reuses it.
Both times include building and running GoBigO. Neither affects the check result.

[Documentation index](README.md)
