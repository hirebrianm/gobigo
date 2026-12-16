# Development

To build the CLI without installing QA tools, see the [quickstart](../README.md#quickstart).

## Requirements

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

## Local quality assurance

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
| `make complexity-check` | Advisory opt-in trial: inventory this revision's own declarations with `check`. Not part of `qa`. |

`make qa` combines `fmt-check`, `vet`, `lint`, `security`, `test-race`, and `whitespace-check`; `lint` runs both
`lint-go` and `docs-lint`. `make whitespace-check` validates staged changes, unstaged changes, and new nonignored
files — including filenames containing spaces — against a throwaway index and object store (GIT_INDEX_FILE,
GIT_OBJECT_DIRECTORY, and GIT_ALTERNATE_OBJECT_DIRECTORIES), so it never modifies the repository index or object
database, never persists untracked file contents as Git objects, and never requires staging new files first.
QA is validation-only: it never formats, repairs, annotates, or otherwise modifies repository source files.
Use `make fmt` to format Go sources and `make docs-fix-preview` to preview suggested Markdown corrections
without editing files. `make complexity-check` is not one of its dependencies and is never run by it.

## Continuous integration

GitLab is the authoritative repository and GitHub is its public mirror. Both run the same three jobs in order.

1. **QA** runs `make qa` to check formatting, `go vet`, golangci-lint, Markdown lint, gosec, tests with race
   detection, and whitespace. If QA fails, the pipeline skips both remaining jobs.
2. **[Advisory self-check](#the-advisory-self-check-trial)** runs `make complexity-check`. The build waits for
   the report but can proceed even if the trial fails.
3. **Build** runs `make build` to compile `./bin/gobigo`. Both `--help` and `--version` must exit successfully.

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
validation uses throwaway index and object stores and is never cached. The badge on the
[project page](../README.md) reports the GitHub mirror's workflow status.

## The advisory self-check trial

`make complexity-check` is an opt-in M1.6 trial that measures GoBigO in its own QA. It builds this revision's
`./cmd/gobigo` into a fresh private temporary directory, runs `gobigo check ./...` over the repository, and removes
that directory on every exit path. It writes nothing to the repository, depends on neither `./bin/gobigo` nor an
installed `gobigo`, needs no QA tool, and makes no network access. The build is isolated from the surrounding
environment: `GOTOOLCHAIN=local` pins the toolchain to the installed Go, `GOWORK=off` keeps a `go.work` from joining
the build, and `GOFLAGS=-mod=readonly` with `GOPROXY=off` keep the module store read-only and offline.

No budget is selected, so the run is a bare declaration inventory: it reports every named declaration with the bound
the analysis established for it, and it evaluates and enforces no policy. There is no fake `O(1)` budget standing in
for a real one, and a bare `check` never certifies a declaration — only a selected budget can.

The target prints the check's actual numeric status and what it means, then succeeds:

| Status | Meaning | Target result |
| --- | --- | --- |
| 0 | every evaluated declaration is within its selected budget | success, with the status printed |
| 2 | a declaration is proven to exceed its selected budget | success, with the status printed |
| 3 | inconclusive — no budget was applied, so nothing was evaluated and every inventoried declaration is inconclusive, which is what this trial produces | success, with the status printed |
| 1 | invalid invocation or target, an unreadable file, a parse or analysis failure, or a write failure | failure |
| any other | unexpected | failure |

Statuses 0, 2, and 3 are the outcomes `check` defines, so observing them is the point of the trial rather than a
defect. Status 1 and every other status mean the trial itself broke, and the target fails. The status is captured
from the command with an explicit `if` rather than a bare `cmd; status=$?`, so the target behaves the same whatever
the recipe shell's errexit setting is, and the status is then read from that variable — never from a pipeline, whose
status would be the last stage's.

One make behavior is worth knowing: make does not pass a failing recipe line's exit status through, so `make` reports
its own status 2 for any failure while printing `make: *** [complexity-check] Error 1`. A caller that must
distinguish the cases reads the labeled line the target prints, not make's exit status. Both CI jobs capture make's
status and print it.

After QA passes, both pipelines run the trial in a separate job before building. GitLab uses `allow_failure: true`
and GitHub uses `continue-on-error: true` so a trial failure leaves the build eligible to run. The step preserves
the exit status and prints the tail of the log on failure.

The full report covers thousands of declarations. Each job captures it in a temporary log and prints only the
coverage counts, status, limitations, and local reproduction command on success. The summary filter selects known
report lines. Both the summary and failure excerpt replace non-printable bytes with `?`, and each diagnostic gets
a fixed prefix so the runner cannot interpret it as a command. No artifact is stored.

Limitations of the trial as it stands:

- It selects no budget, so nothing is enforced and no declaration is certified. It cannot report a policy breach.
- The analyzer establishes constant-time bounds for only a small fraction of GoBigO's own declarations, so the
  inventory is mostly unknown bounds rather than a usable enforcement baseline.
- Evidence is single-file, so imports are not loaded and most bounds stay unknown.

To promote this from a trial to an enforced gate, the analyzer must first establish bounds for a meaningful share of
real declarations, the inconclusive share must fall to a level where a budget run is informative, and the outcome must
be measured on this repository over repeated runs. Cross-project adoption and enforcement are M7 work, not this trial.

Overhead is measured separately from the analysis output, which carries no clocks or per-run metadata. To measure the
cold cost, point `GOCACHE` at a fresh empty directory and time the target; to measure the warm cost, time it again in
the same subshell without clearing that directory:

```bash
(
  cache=$(mktemp -d)
  trap 'rm -rf "$cache"' EXIT
  export GOCACHE="$cache"
  time make complexity-check
  time make complexity-check
)
```

The first figure includes compiling the standard library and GoBigO into an empty cache; the second reuses them. Both
are hardware- and cache-dependent, so they describe the cost of running the trial on a given machine, and neither is
the target's own analysis cost alone. They are never a pass criterion: the target's exit status does not depend on
elapsed time, and no threshold is applied to it.

[Documentation index](README.md)
