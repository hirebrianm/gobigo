# GoBigO documentation

Start with the [quickstart](../README.md#quickstart) or [run the examples](../examples/README.md).

## Use the CLI

| I want to… | Read |
| --- | --- |
| Choose a command, target or flag | [CLI reference](cli.md) |
| Resolve types and simple calls across files | [Package analysis](cli.md#package-analysis) |
| Understand time, storage and assumptions | [Analysis guide](analysis.md) |
| Find a supported pattern | [Analysis topics](analysis.md#the-supported-rules) |
| See a complete analysis | [Worked report](analysis-report.md) |
| Check a budget or document an exception | [Budget checks](check.md) |
| Read budget results from another tool | [JSON reports](check.md#json-reports) |
| Find new budget violations between revisions | [Compare two reports](check.md#compare-two-revisions) |
| Preview, insert or remove comments | [Annotation commands](cli.md#annotate-and-strip-commands) |
| See what generated comments look like | [Annotated examples](annotation-examples.md) |
| Check ownership and placement rules | [Lifecycle](annotations/lifecycle.md) and [safety](annotations/safety.md) |

## Contribute

- [Development and QA](development.md) covers local tools, required checks,
  [branch management](development.md#branch-management) and CI.
- [Architecture](architecture.md) follows source selection, analysis and safe writes.
- [Annotation specification](annotations.md) defines ownership, formatting and preservation guarantees.
- The [roadmap](concept.md#7-milestones) holds every milestone number and its progress.
  The [release decision](concept.md#release-decision) stays separate from them, and the
  [measurement records](concept.md#measurement-baseline) hold the evidence behind those results.
- [Reconciling two revisions](development.md#reconcile-two-revisions) compares two analyzer
  revisions over one frozen corpus. The step is opt-in and never part of `make qa`.

## Known limits

GoBigO checks each file independently unless you request [package analysis](cli.md#package-analysis).
Neither mode loads dependencies. Unresolved calls, dynamic dispatch, concurrency and
data-dependent work can leave costs unknown. Check the assumptions beside each result,
especially when another file could [change the meaning of a name](check.md#when-selected-files-disagree-about-a-type).
A bound describes how work grows with input size. Measure elapsed time on the target system.
