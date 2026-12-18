# GoBigO source annotation specification

GoBigO adds complexity comments to Go source. Preview an example from
the repository root without changing a file.

```bash
gobigo annotate --dry-run --detail=educational examples/pairs.go
```

For everyday use, start with the [commands](cli.md#annotate-and-strip-commands)
or [worked examples](annotation-examples.md). All five detail levels use the
same analysis as `analyze` and `explain` in file mode.

This specification defines the
format, ownership, lifecycle and safety requirements for generated comments.
It takes precedence over the [project concept](concept.md) for annotation behavior.

| Question | Reference |
| --- | --- |
| Which comments belong to GoBigO? | [Format and markers](annotations/format.md) |
| What does a cost or an assumption mean? | [Information model](annotations/model.md) |
| How do refresh and strip work? | [Ownership and lifecycle](annotations/lifecycle.md) |
| Which files and positions can change? | [Safety and targets](annotations/safety.md) |
| What should the output look like? | [Reference examples](annotations/examples.md) |
| How do we verify the implementation? | [Diagram and test matrix](annotations/verification.md) |

## 1. Goals and constraints

The annotation format must satisfy four goals, in priority order:

1. **Reversible.** `strip(annotate(original))` must restore the original bytes of an otherwise unchanged file.
2. **Safe.** Executable code, developer comments, formatting, and build-critical directives must never be
   altered, reordered, or deleted by annotation or stripping operations.
3. **Honest.** The format must be able to represent unknown, conditional, partial, and heuristic complexity
   results without ever inventing an unsupported classification.
4. **Readable.** Annotations must be useful to a developer reading the code, in both a compact everyday form
   and an expanded educational form.

The format must also be machine-identifiable: a tool must be able to parse every generated annotation
deterministically from the source text alone, without depending on analysis state, position, or context.

## 2. Annotation format

Compare [compact comments](annotations/format.md#23-compact-annotations) and
[blocks](annotations/format.md#24-block-annotations).
The [ownership grammar](annotations/format.md#22-ownership-grammar-version-1) defines the markers.
The [detail level](annotations/format.md#25-detail-levels-and-form-selection) controls which targets receive comments.

## 3. Complexity information model

The format can represent more than the current rules prove. Read about
[certainty](annotations/model.md#35-certainty-established-conditional-estimated-unknown),
[space](annotations/model.md#34-space-allocation-cost-versus-peak-contribution) and
[loop costs](annotations/model.md#37-loop-cost-accounting) or check the [supported rules](analysis.md).

## 4. Annotation ownership and lifecycle

The [refresh process](annotations/lifecycle.md#44-refresh-lifecycle) removes owned comments before analyzing the
clean source.
Review [malformed markers and conflicts](annotations/lifecycle.md#45-behavior-under-every-discovered-condition)
before editing generated text.

## 5. Source preservation and safety

Read the [byte model](annotations/safety.md#52-insertion-and-removal-byte-model),
[placement rules](annotations/safety.md#53-placement-rules) and
[source position limits](annotations/safety.md#56-source-positions-and-runtime-observability). Inserting lines can
move breakpoints and stack traces.

## 6. Target selection

The [target rules](annotations/safety.md#61-target-forms-and-deduplication) distinguish the files used as evidence from
[the files a command can modify](annotations/safety.md#62-analysis-scope-versus-modification-scope).

## 7. Examples

Follow the [annotate and strip round trip](annotations/examples.md#71-round-trip-before-annotated-stripped) or inspect
[nested loops](annotations/examples.md#75-nested-loops-over-independent-input-collections),
[storage](annotations/examples.md#76-slice-allocation-and-copying) and
[unsafe placements](annotations/examples.md#79-placements-that-cannot-safely-receive-an-annotation). The examples
distinguish current and proposed output.

## 8. Architecture: the annotation lifecycle

The [lifecycle diagram](annotations/verification.md#81-lifecycle-diagram) follows a file from loading to publication.
The [architecture guide](architecture.md) maps the steps to Go packages.

## 9. Acceptance test matrix

The [acceptance matrix](annotations/verification.md#9-acceptance-test-matrix) lists the fixtures and expected outcomes
for ownership, source preservation, analysis and write safety.

## 10. References

- [Project concept](concept.md) — mission, complexity model outline, annotation contract, milestones.
- [Documentation index](README.md) — the analysis, budget, CLI, architecture, and development guides.
- [README](../README.md) — quickstart, project status, and license.
