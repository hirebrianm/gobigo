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
the analyzer over one frozen corpus and writes one reconciled Markdown report. The step is
opt-in and never part of `make qa`. The driver's own tests use portable fixtures, not real
corpora. Run this checkout's own script and redirect the report, which is the only thing it
sends to stdout.

```bash
bash tools/measure/measure.sh d9c0955 39c4bcd > /tmp/gobigo-measure.md
```

The script compares its own path with the repository root and refuses a copy run from
anywhere else. It then changes to the root itself, so its Git commands read this checkout.

Both revisions must be trusted local commits, and this working tree must be trusted too.
The script builds and runs the analyzer from each commit and builds and runs the reconciler
from this tree, so a run executes code you would otherwise run yourself.

`BASE` must be a strict ancestor of `CANDIDATE`. The order carries the direction of every
figure, so an equal or reversed pair is refused rather than swapped.

Each analyzer comes from its own `git archive` of its revision and is built offline with
`GOTOOLCHAIN=local`, `GOWORK=off`, `GOFLAGS=-mod=readonly` and `GOPROXY=off`. Neither side
reads the other's tree. The script works in a private temporary directory it removes on
exit. Nothing is written inside the checkout, no analyzed project is compiled or run, and
nothing is downloaded. Keep only the report a run generated successfully.

Use the previous accepted tip as `BASE` for an incremental comparison. Record a cumulative
comparison separately against `e004d9b`, the audited M10 revision the milestone records
compare from.

The report's provenance names both revisions, the corpus pin and the toolchain and
platform.

Before the measurements and again after them the script compares this checkout's `HEAD`,
Git's `clean` or `dirty` flag for `tools/measure`, `internal`, `go.mod` and `go.sum`, and
the unfiltered Git blob ID of its own script. A difference aborts the run. The script
records the unfiltered Git blob ID of the reconciler binary it built from this working tree
once, after the build. The report saves neither the bytes nor the changed paths. A test-only
edit marks the scope dirty and further changes while it is dirty may escape detection, so
prefer a clean checkout, or retain the local tool sources of a dirty run to reproduce it.

The script warns when the toolchain or platform is not Go 1.27.4 on Darwin arm64. The
report states the same.

Group 1 is this repository's `cmd/...` and `internal/...`, exported once at the pin
`28de361`. Both analyzers read that one export. Groups 2 and 3 name absolute `GOROOT` and
module-cache directories the [baseline](concept.md#measurement-baseline) lists. They are
read in place because those absolute paths are part of the evidence, and moving them would
change what the runs report.

Each group is fingerprinted before the first run, after the last, and around each of its
commands. One SHA-256 covers every `.go` file the group's targets name, generated,
context-only, inactive and test files included. Each entry is framed by logical target ID
and path, and the entries are sorted together, so the figure is the same wherever the
sources sit. Group 1's walk is recursive under the export. Groups 2 and 3 stop one
directory deep, as the baseline measured them.

Any difference refuses the run. These are samples and cannot exclude a transient change
inside one run. Groups 2 and 3 carry no historical digest, so their equivalence with the
baseline is only assumed.

Each group receives one `gobigo check --package --json --max-time=constant` and one
`gobigo explain --package` invocation per revision, twice each. A capture stops when the
second run differs in stdout, stderr or exit status. Only a completed status is accepted.
Check exits `0` for compliance, `2` for a proven violation and `3` for unresolved work, and
explain exits `0`. Any other status is an operational failure with no report behind it, not
a measurement. The held-out group 4 stays independent of this driver.

### Read the generated report

Keep the generated provenance and tables together. Record interpretation separately.
Driver success means it produced a report. Each captured command has its own status.

- Validated package-mode check JSON supplies declaration identity (file,
  receiver-qualified name and line), reported time and verdict. The outcome must match the
  exit status and no declarations may be skipped or partially assessed. `explain` must match
  the ordered package file lists, including context files. Only selected files have result
  sections. Each evaluated declaration must have exactly one matching header and a compatible
  displayed bound.
- Compare verdicts separately from time bounds. Even if a supported bound renders
  identically, the report flags changes to the underlying time record, including
  assumptions.
- `check` counts established, conditional and unknown time bounds over **all
  evaluated declarations**, one count per declaration. A best and worst case
  pair in explain counts once in check, as the unknown single time. These time
  counts are separate from statement gains. Only an established bound can
  certify compliance, and a move to conditional never does. Under the constant
  budget a proven violation exits `2` even with inconclusive results. Without
  a violation, unresolved work exits `3`.
- Statements are the rows at exactly four leading spaces, the depth of a statement of a
  declaration body, and match by file, line and column. Bounded includes conditional
  results. A local statement bound alone cannot establish a whole declaration.
- A declaration's storage block opens with the working pair (`additional space`,
  `output space`), may carry one measure that excludes the others, and closes with the
  evidence rows. A measure a proof does not state is absent rather than `unknown`, and
  storage rows match by declaration and measure, so a measure that appears cannot cancel
  a measure that disappears. One declaration contributes several rows, so storage-row
  counts are not declaration counts.
- The statement and storage comparisons use rendered bounds only, so the reconciliation
  validates the shape of the evidence, never the proofs behind it. Incompatible or invalid
  measured input, such as two revisions that selected different files, a missing digest or
  an unnamed tool, is refused before any Markdown. Nothing partial is printed.
- It cannot detect an arbitrary format change, or evidence both sides omit uniformly.
  Review format changes by hand, and check specific claims against the source at the
  reported positions.

Review gains, losses and transitions even when net change is zero. The same totals
can hide a lost proof and a new one elsewhere. Measure elapsed time, runtime memory and
report size separately. Name the measured population and denominator for every
figure. Do not extrapolate a shortlist to the corpus.

### Support a new proof rule

Prioritize gaps that recur in ordinary Go code and whose resolution unlocks complete
declarations. Before adding a specialized rule, check whether an existing proof can be
combined with the case, extended to it, simplified to cover it or consolidated with it. Do
not generalize speculatively, and reassess a design whose maintenance and testing cost is
disproportionate to its measured benefit. Carry the evidence and the counterexamples into
the assignment brief, test generality beyond the motivating case, and assess the result
independently for value, soundness, clear explanations, reproducibility and preservation of
the contracts. An honest unknown is a valuable outcome. Never relax a proof to satisfy a
measurement, a quota or a milestone.

Establish every premise the rule claims before granting evidence. For each
participating expression, and each declaration, object and constant it depends
on, confirm the claimed condition holds in the source. Then test the rule
against the cases that would invalidate its own premise, in proportion to what
it claims. Which of these apply follows from the rule's stated scope.

- Object identity, not spelling. Cover an alias and a shadowed predeclared
  name. A value, type or object `go/types` recovers can survive a rejected
  declaration, so resolve the unique object behind every name the proof uses,
  for both the caller and the callee, across files and receiver and alias
  conflicts, and for referenced declarations such as fields and constants.
  Trace an inferred constant back to its declaration and inspect the original
  source when alias identity matters, without ruling out supported aliases.
  Reuse the applicable helpers and the existing broken type and constant
  indexes.
- Check each guard, store and return the claimed shape rests on, not only the
  shape, and check a nested type or expression inside the initializer.
- Compare package analysis against isolated analysis when siblings matter, keep an
  unaffected valid neighbour in the fixture, and assert the neighbour keeps its
  expected result.
- Start each negative fixture from a verified supported control and change one
  condition, then check that the intended dependency or ambiguity causes the
  refusal. Drop an extra duplicate that could mask the conflict, as the
  pointer-alias slot fixture in `internal/analysis/method_wrapper_test.go`
  drops its third claimant.
- Check that local evidence cannot promote a whole declaration, and that violation
  precedence still holds beside inconclusive work.
- If a fixture now qualifies, keep its original refusal case alive with a near miss
  that still invalidates the proof.
- Probe the directly related cases of a shared bad assumption, reusing the
  existing fixtures and helpers, and keep coverage proportionate.
- Ask what a cost claim implies beyond cost. A constant operation that may trap
  establishes no completion, and no inferred return, absence of mutation or
  reachability follows from a bound alone.
- Ask whether a composed bound charges the same traversal, the same actual or the
  same value twice, and whether a second consumer reads the same fact without a
  further charge.
- Ask which premises are required, which are discharged and which stay residual,
  and whether a residual premise reaches every consumer of the bound.
- Ask whether a comparison rests on the work or on its presentation. Names,
  display text and budget verdicts establish nothing about growth, so require the
  same inputs, units, dimension roles, domains, assumptions and cases first, and
  abstain where they differ.

### Retire and consolidate

Identify what a replacement can retire before building it, so consolidation
subtracts instead of accumulating parallel paths.

- Name the responsibility each candidate path carries, and demonstrate
  equivalence on its own fixtures, near misses in both physical file orders
  where order could matter, and at least one previously unseen combination from
  authorized development material beyond the motivating example, following the
  [proof rule controls](#support-a-new-proof-rule).
- Remove superseded implementation, obsolete recognizers and checks
  once equivalence is demonstrated, and record what was removed and what now
  covers it in the milestone record. A consolidation that cannot show
  equivalence stays as it is.
- Keep any temporary comparison bounded to the question it answers, and discard
  it once its findings are recorded as controls.

## Branch management

`main` is the integration branch. Give each independently reviewable milestone a
distinct, purpose-named branch. Avoid reusing historical branch names.
Reserve tags for releases and significant project milestones.

- **Commits** land locally once the work is complete, validated and
  independently accepted within its assigned scope. Routine local commits need
  no further approval. Pushes, merges, rebases, tagging, publication, branch
  deletion and Git cleanup stay with the repository owner. At integration and
  cleanup checkpoints, give the owner exact, verified commands directly in the
  conversation, in copyable blocks in execution order. Wait for the owner's
  results at each required checkpoint before giving the next commands. Private
  recovery artifacts may supplement these instructions. Never require a
  separate instruction file.
- **Owner reports** are authoritative for the current maintenance checkpoint,
  including CI. Do not ask for evidence or confirmation, or independently
  recheck a reported result through a browser, API or CLI, unless the owner
  explicitly requests it. Keep required Git safety checks. Treat each new
  revision or distinct checkpoint separately.
- **Stacking** during authorized uninterrupted or overnight work may build on
  accepted tips. At owner review, identify each accepted milestone as an
  integration candidate, proactively recommend consolidating verified stacks
  when appropriate, and keep the owner in control of every step.
- **Integration** preserves history and prefers fast-forward-only merges once
  the exact candidate revision passes [GitLab CI](#continuous-integration). A
  feature pipeline or the GitHub mirror cannot substitute for main CI. Check
  actual ancestry with Git and stop on any divergence.
- **Cleanup gate** is separate from integration. Before recommending cleanup,
  require local `main`, `origin/main` and live GitLab `main` to agree, the exact
  main SHA to pass [GitLab CI](#continuous-integration), every candidate tip to
  be contained in it, and no outstanding use. Protect `main`, branches checked
  out in any worktree, open merge requests, other active branches, reserved or
  protected branches, and unpublished, divergent or unmerged work.
- **Historical names** outlive their branches. Before dropping a name, preserve
  the name-to-full-commit mapping, check `tools/measure` and recorded
  measurements for live-name dependencies, and retain any name still required by
  tooling or historical replay until those resolve.
- **Deletion** requires an explicit owner decision. Keep remote branches by
  default. For remote deletion, use an explicit lease for each reviewed
  branch and its expected full commit ID. For local deletion, use only
  `git branch -d`. Never force-delete a branch.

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
