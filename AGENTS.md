# Developing GoBigO

GoBigO explains the time and space costs of Go code. Prefer an honest
`unknown` to a claim the evidence cannot support.

## Keep the design simple

- For milestone work, use the [roadmap](docs/concept.md#7-milestones) to select
  the next task and record accepted progress and blockers there.
- Read the relevant [architecture](docs/architecture.md) and
  [development](docs/development.md) guidance before changing behavior. Follow the same
  development guidance when preparing an assignment, implementing it and independently
  accepting the result.
- Start with a concrete example. Extend existing analysis and evidence
  types before adding abstractions, dependencies or configuration.
- Prefer reusable facts and shared premises over new whole-declaration
  recognition, and retire superseded paths only on demonstrated equivalence.
  See [proposed analysis
  direction](docs/architecture.md#proposed-analysis-direction), [retire and
  consolidate](docs/development.md#retire-and-consolidate), and the
  [mission](docs/concept.md#1-mission) of Understand, Improve and Protect.
- Derive results once in the analyzer. Reports, budgets and annotations
  should consume the same evidence. Keep presentation logic out of proofs.

## Protect correctness

- State the input size, assumptions and termination argument for each new
  proof. Check Go types and object identity, including aliases, shadowing,
  mutation and integer boundaries. Identifier spelling alone proves nothing.
  Establish every premise the participating expressions and their
  dependencies require before granting evidence. Recovered `go/types` values
  can survive rejected declarations. See
  [supporting a new proof rule](docs/development.md#support-a-new-proof-rule).
- Keep established, conditional and unknown results distinct. Missing
  evidence cannot justify a budget pass. Preserve independently proven
  violations when other results are inconclusive.
- Distinguish exact counts from asymptotic bounds, local from cumulative
  work, best from worst cases, and time from auxiliary space.
- Preserve deterministic output, diagnostic streams, exit codes and the
  `gobigo.check/v1` contract. Discuss compatibility changes before implementation.
- Follow the [annotation specification](docs/annotations.md). Preserve
  user comments and original bytes, including line endings. Test repeated
  refresh and byte-exact removal. Refuse ambiguous ownership or stale writes.

## Implement and verify

- Preserve unrelated work. Keep scratch files and build outputs out of
  commits. Update affected guides and examples alongside behavior changes.
- Prefer the smallest complete implementation. Reuse existing patterns,
  helpers, fixtures and test tables. Avoid speculative abstractions,
  redundant scaffolding and unrelated refactoring.
- Derive expected results independently. For each new rule, test a
  supported case, a boundary and a near miss that invalidates the proof.
  Reproduce defects with focused regression tests. Never weaken checks
  to obtain a pass.
- Keep explanations concise and technically precise. Ensure comments,
  examples and documentation accurately describe implemented behavior.
- Run focused tests while iterating. Format only changed Go files with
  `gofmt -s -w`. Avoid unnecessary validation outside the assignment.
- A two-revision corpus comparison is opt-in and outside `make qa`. See
  [reconciling two revisions](docs/development.md#reconcile-two-revisions).
- Review the complete diff before handoff. Remove unnecessary changes
  and temporary artifacts.
- Run `make qa` after the last edit of each implementation, correction
  or recovery. It includes linting. Fix failures and rerun, or report
  what remains blocked.
- When using Qwen Handoff, Qwen owns implementation and routine QA.
  Codex reviews the diff and proof independently, handles authorized
  local Git operations and decides acceptance. Carry verified
  architectural findings and fixture controls into related assignments
  and corrections. Report access refusals promptly. Avoid duplicate QA
  for unchanged work.
- At final session acceptance, Codex may run `make qa` once on the
  combined result. Run `make build` and check CLI behavior when affected.
  Use `make test-cover` for analyzer changes. Keep `make complexity-check`
  advisory.

## Git and branch management

Follow the [branch management policy](docs/development.md#branch-management).

- Local commits are authorized by default once the work is complete,
  validated and independently accepted within its assigned scope. Do not ask
  for further approval for routine local commits. Commit focused, logically
  grouped changes with meaningful messages. Stage only intended work and
  preserve unrelated work outside the assignment.
- Conclude development with a repository checkpoint listing the branch, HEAD,
  local commits and working tree status.
- Leave pushes, merges, rebases, tagging, publication, branch deletion and
  Git cleanup to the repository owner. Provide verified, copyable commands
  when requested.
- Recommend local branch cleanup only after verifying that the branch is
  fully merged into `origin/main` and the corresponding GitLab pipeline on
  `main` has passed. Preserve unmerged or unpublished work.
- Never force-delete branches during routine cleanup. Retain remote branches
  unless the operator chooses to delete them.
