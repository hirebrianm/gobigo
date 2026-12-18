# Lifecycle diagram and acceptance tests

[Annotation specification](../annotations.md) · [All documentation](../README.md)

## 8. Architecture: the annotation lifecycle

`internal/workflow` coordinates selection, preview and publication.
`annotate.Refresh` strips owned units in memory, discovers clean syntax
and plans replacements. `internal/analysis` supplies costs and evidence.
`internal/annotationplan` maps them to annotation requests. See the
[architecture guide](../architecture.md) for package boundaries.

### 8.1 Lifecycle diagram

Both commands classify comments before planning changes. Malformed regions
leave the file untouched. Near misses are reported and preserved. Dry runs
only show differences. Writes require changed bytes and an eligible target.

`SEL` uses `targets` and `paths`. The `source` and `syntax` packages supply
the snapshot and tree. `annotate` handles classification, stripping and
placement (`CLS`, `SNAP`, `CUT`, `PLAN`). Both paths share `preview` (`PREV`)
and `writeback` (`WR`, `SWR`).

```mermaid
flowchart TB
  subgraph WS["Write scope: explicitly selected targets"]
    direction TB
    ORIG("Source file")
    ANNO("Annotated file")
  end

  CTX[("Read-only analysis context")]

  SEL("Select and deduplicate targets")
  CLS["Parse and classify annotation-like lines"]
  SNAP("In-memory clean snapshot")

  subgraph AP["Annotate"]
    direction TB
    ANZ("Analyze the snapshot")
    PLAN("Desired annotation plan")
    GATE{"Write?"}
    WR("Atomic per-file write")
  end

  subgraph SP["Strip"]
    direction TB
    CUT("Remove valid owned units")
    SGATE{"Write?"}
    SWR("Atomic per-file write")
  end

  PREV("Preview diff, no writes")
  HOLD["Report and preserve"]

  ORIG --> SEL
  SEL --> CLS
  CLS --> SNAP
  CLS -.-> HOLD
  SNAP --> ANZ
  CTX -. "inspected, never modified" .-> ANZ
  ANZ --> PLAN
  PLAN --> GATE
  GATE -->|"no: dry run or unchanged"| PREV
  GATE -->|yes| WR
  WR --> ANNO
  SNAP --> CUT
  CUT --> SGATE
  SGATE -->|"no: dry run or unchanged"| PREV
  SGATE -->|"yes: differs"| SWR
  SWR -->|"byte-exact restore"| ORIG

  linkStyle default stroke-width:1.8px

  class ORIG,ANNO,SEL,CLS,CUT,PREV new
  class SNAP,ANZ,PLAN,WR,SWR push
  class CTX empty
  class GATE,SGATE guard
  class HOLD missed
```

### 8.2 Diagram conventions

The inline Mermaid source is canonical. It adapts to the host's light or dark
theme. Keep renderer configuration, fixed colors and per-diagram `classDef`
rules out of the source. This repository uses no generated diagram assets.

- **Groups.** The write boundary encloses only selected files. Separate
  subgraphs show annotation and stripping. Keep the shared selection,
  preview and preservation steps outside the two pipelines.
- **Shapes.** Rounded rectangles show processing, diamonds mark decisions and
  the cylinder (`CTX`) represents read-only analysis context. Annotation uses
  the clean file and its cost model. It never loads dependencies or siblings.
- **Lines.** Solid edges follow transformations. Dotted edges show read-only
  inspection or diagnostics. The `byte-exact restore` edge closes the lifecycle.
  Keep `linkStyle default stroke-width:1.8px` for visibility across themes.
- **Classes.** Preserve `new` and `empty` for neutral components and stores
  (slate), `push` for transformations (blue), `guard` for decisions (violet)
  and `missed` for the report-and-preserve path (amber). Labels and shapes
  convey meaning independently of color. These classes describe roles. See the
  [analysis guide](../analysis.md) for supported patterns.
- **Readability.** Use sentence case and short labels of about 40 characters.
  Move long conditions to edges. Aim for 12–14 px text at a content width
  of about 1200 px. Simplify the layout before shrinking the type.

For new technical illustrations, use the [GoBigO artwork](../assets/gobigo.png)
as the color reference. Pair navy and white for contrast with cyan and blue
accents. Keep inline Mermaid diagrams theme-neutral.

### 8.3 Second-diagram decision

The [project overview](../concept.md#5-proposed-architecture) covers the wider
pipeline. Sections [5.3](safety.md#53-placement-rules)–[5.4a](safety.md#54a-never-insert-interiors)
give the placement rules and exceptions in detail.

## 9. Acceptance test matrix

These scenarios define the annotation contract. Use small Go fixtures with independently
reasoned expectations, as described in the [correctness strategy](../concept.md#8-initial-correctness-strategy).
The matrix records required outcomes. See the [worked examples](../annotation-examples.md) for current output.

| ID | Area | Scenario | Expected outcome |
| --- | --- | --- | --- |
| RT-1 | Round trip | Annotate then strip an unchanged supported file (mixed comments, tabs, one blank-line-separated doc comment). | Stripped bytes are byte-identical to the original (SHA-256 equal); file mode bits unchanged. |
| RT-2 | Round trip | Same fixture; compare parsed token streams and ASTs with generated comments removed and positions ignored. | Token streams and AST structures equal; no executable token added, removed, or moved. |
| RT-3 | Round trip | Fixture ending without a final newline; fixture with CRLF endings; fixture with a UTF-8 BOM; fixture with mixed line endings. | All four round-trip byte-exactly; final-newline state, BOM, and every line ending preserved. |
| RT-4 | Separator | Block inserted above a documented declaration, an undocumented declaration, and a struct field that has a doc comment. | Each block is closed by `end:sep` and followed by exactly one generated blank separator; removing the block's owned lines and that declared separator restores the original bytes. |
| RT-5 | Separator | A valid statement-level block closed by plain `end` followed by an existing developer blank line, and a valid declaration block closed by `end:sep` followed by its generated separator. | The plain-`end` case removes only the block's owned lines and preserves the developer blank line byte-for-byte; the `end:sep` case removes the block plus its declared separator. No other blank line is removed anywhere in the file. |
| RT-6 | Separator | Fixture in which a blank line exists directly above a block's `begin` line or directly below a plain-`end` block. | Those blank lines are original and are never removed; only a blank line claimed by an owned `end:sep` marker is eligible for removal. |
| DOC-1 | Documentation | Annotate a file containing documented functions, undocumented functions, documented struct fields, and a `//go:embed` var. | After annotation and after generated-comment removal, every declaration's `Doc` association text equals the un-annotated file's; no generated line appears in any `Doc`. |
| DOC-2 | Documentation | Annotate a file whose only top-level declaration has no doc comment. | The generated block is not attached as the declaration's `Doc`; godoc output for that declaration is unchanged. |
| IDEM-1 | Idempotency | Run `annotate` twice with identical inputs and configuration. | Second run produces zero writes; file bytes identical after each run. |
| IDEM-2 | Idempotency | Annotate, strip, annotate the same file. | The second annotation is byte-identical to the first (deterministic across cycles). |
| CMT-1 | Comment preservation | Fixture containing developer comments that resemble annotations in wording but not grammar (e.g. `// TODO: gobigo-like note`, `// Time complexity is O(n)`). | All developer comments byte-identical and in position after `annotate` and after `strip`. |
| CMT-2 | Comment preservation | Fixture with trailing inline comments and a doc comment on each function. | Inline and doc comments untouched; doc-comment association preserved (godoc output unchanged). |
| OWN-1 | Ownership | Fixture containing only well-formed generated annotations. | `strip` removes every owned unit and nothing else; result byte-identical to the un-annotated original. |
| OWN-2 | Ownership | Raw string literal containing the text `// gobigo:begin` and a complete marker-like block. | `go/parser` recognizes no comment there; both commands leave the string contents untouched and report no ownership. |
| OWN-3 | Ownership | Hand-written comment matching the grammar exactly (`// gobigo Time: Θ(1)`) in a position where the tool would not generate one. | `annotate` reports "unexpected owned comment" and leaves it; `strip` removes it (documented reserved-prefix contract). |
| OWN-4 | Ownership | Trailing comment on an executable line: `x := 1 // gobigo Time: Θ(1)`; and a `gobigo` line comment sharing its physical line with another comment, e.g. `/* note */ // gobigo Time: Θ(1)`. | Neither is ownership-eligible: only indentation may precede an owned line comment. Both are reported if annotation-like, and never removed by either command. |
| OWN-5 | Ownership | Hand-written `// gobigo\| Function: X` and `// gobigo+ prose` lines with no owning block. | Classified as malformed (field or continuation with no valid block); reported and preserved by both commands. |
| MAL-1 | Malformed markers | `// gobigo:begin` with no matching end; `// gobigo:end` with no begin; a `begin` marker inside a block body; a blank line inside a block; a code line inside a block; an `end:sep` line whose following line is not empty. | All six reported as malformed; the file is skipped for modification by both commands; file bytes unchanged. |
| MAL-2 | Malformed markers | A well-formed block containing one unmarked developer comment line. | The whole block is reported as malformed; the file is skipped for modification, and every byte — including the developer comment — is preserved unchanged by both commands. |
| MAL-3 | Near-miss | `// gobigo: begin`, `// gobigo notes`, `// gobigo Time no colon`, and a token outside the v1 vocabulary. | All classified as near-miss; reported informationally; never owned, never removed; the run still exits 0. |
| REF-1 | Refresh lifecycle | Annotate a file, edit a loop bound inside it, then annotate again. | The stale annotation is replaced in place; no duplicate is created; the second run's bytes differ from the first and the third run writes nothing. |
| REF-2 | Refresh lifecycle | Annotate a file, delete the statement an annotation describes, then annotate again. | The stale annotation is removed and no annotation is regenerated for the deleted target; no orphan-detection or target-identity mechanism is invoked. |
| REF-3 | Refresh lifecycle | Annotate a file, then manually duplicate one of its annotations, then annotate again. | Both duplicates are reported; the snapshot removes both; exactly one annotation is regenerated; the file is written once. |
| REF-4 | Refresh lifecycle | Annotate at `statements`, then re-annotate at `summary` and at `expressions`. | Each run's output matches the plan for that level exactly; annotations for targets the new level does not cover are removed; no intermediate stripped file is ever written to disk. |
| REF-5 | Refresh lifecycle | Observe the filesystem during a refresh (inotify or equivalent). | No temporary "stripped" source file is created; only the atomic temporary file used for the final write appears, and it is renamed or removed. |
| VER-1 | Format version | A comment using a marker token outside the v1 vocabulary (e.g. `// gobigo2:begin`). | Classified as near-miss; reported; never owned, never removed, never upgraded by a v1 tool. |
| SYN-1 | Directives and syntax | Function with a doc comment and `//go:noinline`; var with `//go:embed`; file with `//go:build`; cgo file with a preamble before `import "C"`. | Summary blocks inserted above the whole comment groups with a separator (P3, P12); nothing inserted between any directive and its declaration or inside a cgo preamble (P4); file still builds and `go vet` passes. |
| SYN-2 | Directives and syntax | Multiline expression, composite literal, `for i := 0; i < n; i++` header, labeled statement with `goto`, two statements on one line, struct field list, interface method list. | Annotations only at statement, declaration, spec, and field boundaries (P2, P9, P10, section [5.4a](safety.md#54a-never-insert-interiors)); file parses and gofmt stays clean. |
| SYN-3 | Line directives | File containing `//line` directives, with and without targets inside governed regions. | Targets inside a governed region are skipped and reported; a file dominated by line directives is reported unsupported; no `//line` directive is emitted, modified, or removed. |
| FMT-1 | Formatting | gofmt-clean fixture annotated at every detail level. | `gofmt -s -l` reports nothing for the annotated file; insertion positions are gofmt-stable. |
| END-1 | Line endings | CRLF fixture; LF fixture; mixed-ending fixture; BOM fixture. | Inserted lines use the preceding line's ending; round trip byte-exact for all four. |
| TGT-1 | Targeting | Annotate a single explicit file. | Only that file's bytes change; all other files in the directory byte-identical. |
| TGT-2 | Targeting | Annotate two explicit files plus their package directory (overlapping targets). | Targets deduplicated; each file annotated exactly once; no duplicate annotations. |
| TGT-3 | Targeting | Standalone `.go` file in a temp directory with no `go.mod` or Git metadata. | Annotation succeeds using local type evidence. Report any missing type information as a limitation. |
| ISO-1 | Modification isolation | Two-file package where the selected file calls a sibling function; annotate the selected file only. | Sibling file byte-identical after the operation; sibling was loaded for analysis but never written. |
| ISO-2 | Modification isolation | Annotate a package whose module has an unmet or imprecise requirement. | `go.mod` and `go.sum` are byte-identical afterwards; no implicit `go mod tidy` and no module-file edit occurs; the gap is reported and partial analysis proceeds. |
| ISO-3 | Modification isolation | Target is a symbolic link to a file outside the selected directory; a package directory contains a symlinked `.go` file. | The symlink target is reported and skipped; no write occurs through the link; the real file outside the scope is byte-identical. |
| DRY-1 | Dry run | `annotate --dry-run` and `strip --dry-run` on an annotated fixture. | Unified diff printed to stdout; no file content or mtime change; exit status 0. |
| DET-1 | Determinism | Annotate the same fixture three times with identical inputs, configuration, and tool version. | All three outputs byte-identical; annotation text stable across runs. |
| GRM-1 | Grammar conformance | Every generated line produced for every fixture, at every detail level. | Each line matches exactly one v1 line form of section [2.2](format.md#22-ownership-grammar-version-1) and classifies as owned; no generated line is near-miss or malformed; zero ownership diagnostics. |
| GRM-2 | Canonical order | An annotation carrying many fields, in both the compact and block forms. | Field labels appear in the section [2.8](format.md#28-label-vocabulary-and-canonical-order) canonical order; compact fields joined by ` \| ` share that same relative order. |
| GRM-3 | Field grammar | A block field value containing `\|`, and a compact value that would otherwise contain the separator. | The block value preserves `\|` verbatim; a compact value never contains ` \| `, so re-parsing recovers exactly the fields that were serialized. |
| GRM-4 | One annotation per target | A target that already carries an annotation, re-annotated at the same level and at a different level. | Exactly one annotation unit exists per target afterwards; no target carries both a compact line and a block. |
| GRM-5 | Subexpression anchoring | A statement with several subexpression results, annotated at `expressions` detail. | The statement receives exactly one block; each subexpression is a `Subexpression:` field group with continuation lines; no line is inserted inside the statement. |
| GRM-6 | Serialization fidelity | Concatenate a field line's payload with its continuations joined by one space (rule S2), then re-serialize. | The recovered text equals the original; no payload holds a raw newline or trailing whitespace; marker-like payload text survives verbatim and forms no delimiter. |
| UNK-1 | Unknown costs | Fixture calling an unresolvable function; fixture with a data-dependent loop bound. | Annotations carry explicit `unknown` with reasons; no `O(1)` or other bound invented; report distinguishes analyzed-with-limitations from failed. |
| UNK-2 | Partial analysis | Function with a resolved loop structure around an unresolved call. | Resolved structure reported; dependency on the unknown call recorded as conditional or unknown; both parts visible separately. |
| MTH-1 | Math accuracy | Fixture with independent nested loops over `a` and `b` of sizes `n` and `m`. | The body's cumulative time is `Θ(n·m)`; the construct's total inclusive time is `Θ(1 + n·(m+1))`; the outer `Iterations` is `n` and the inner `Iterations` is `m (per outer iteration)`; the body's total `Executions` is `n·m`. |
| MTH-2 | Math accuracy | The same construct with `m = 0`, and with both `n = 0` and `m = 0`. | `Θ(1 + n·(m+1))` evaluates to `Θ(n)` when `m = 0` (not `Θ(0)`), and to `Θ(1)` when both are empty; the body's execution count is reported as `0` in both cases. |
| MTH-3 | Math accuracy | Triangular loop with a guarded increment. | Annotation counts match section [7.5](examples.md#75-nested-loops-over-independent-input-collections). The inner loop runs exactly n(n-1)/2 times in total. The increment runs zero to that many times, depending on the values. |
| MTH-4 | Math accuracy | First-match scan in section [7.3](examples.md#73-linear-traversal-with-early-return-and-input-dependent-paths). | The summary reports conditional `Time (best): Θ(1)` and `Time (worst): Θ(1 + n)` separately. It omits unqualified time and states the built-in len assumption. |
| MTH-5 | Math accuracy | Map-based function annotated under the uniform hashing cost model. | Expected-case bounds carry `(conditional)` with the model named in `Assumptions`; map operation costs are reported under `Time (expected)`, never as unqualified worst-case bounds; `Limitations` states that the Go language guarantees no worst-case bound for map operations. |
| FAIL-1 | Failure handling | Read-only target file; target path that does not exist. | Actionable errors; no partial writes; other selected targets still processed atomically. |
| FAIL-2 | Failure handling | File modified between analysis and write, simulated for both `annotate` and `strip`. | Write aborted with a conflict report; original bytes preserved; exit status 1. |
| FAIL-3 | Failure handling | Syntactically invalid Go file. | Both `annotate` and `strip` refuse to write and report the parse errors; file bytes unchanged. |
| FAIL-4 | Failure handling | Target is a hard-linked file. | The write is atomic via rename; the run reports that the target's link count exceeds one and that other names retain the old content. |
