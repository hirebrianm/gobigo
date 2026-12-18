# Source safety and target selection

[Annotation specification](../annotations.md) · [All documentation](../README.md)

## 5. Source preservation and safety

### 5.1 Guarantees

The annotation subsystem must provide these guarantees for supported source files:

1. **Byte-exact round trip.** Annotating and stripping an otherwise unchanged supported file restores its
   original bytes exactly, including whitespace, line-ending style, BOM, and final-newline state.
2. **Idempotency.** Repeated annotation with identical inputs and configuration is a no-op after the first
   application (section [4.4](lifecycle.md#44-refresh-lifecycle), step 6).
3. **Developer comment integrity.** Existing developer comments remain intact, byte-for-byte, in position and
   content.
4. **No executable-token rewriting.** Annotations never modify, split, merge, or reorder executable source
   tokens.
5. **Whitespace preservation.** Whitespace outside generated annotation insertions is preserved. The only
   non-comment line a block insertion may add is its generated separator, whose ownership is declared by the
   block's `end:sep` marker and validated at removal time (section [5.2](#52-insertion-and-removal-byte-model)).
6. **Documentation-association integrity.** A generated annotation never becomes, or joins, a declaration's
   documentation comment.
7. **Modification isolation.** File modification is confined to explicitly selected targets (sections
   [5.7](#57-read-only-loading-and-modification-scope)
   and 6).
8. **Skip, don't force.** Unsafe annotation placements are skipped and explained rather than forced into the
   source.

### 5.2 Insertion and removal byte model

Annotation is implemented as **minimal, offset-based line insertions**, not as source regeneration.

**What `annotate` inserts.** For each target, the planner computes an ordered list of insertions. Each
insertion is a byte offset (a line start) and a byte range to insert:

- **Owned lines.** Each owned line is `<indentation>` + `//` + one space + the form's marker + `␣` + payload +
  a line terminator.
- **Generated separator.** At a **declaration target**, the block's last owned line is `// gobigo:end:sep`,
  and the insertion appends exactly one blank line — a line consisting of the terminator alone — after it.
  That blank line is the separator the marker declares ownership of. Statement targets get no separator; a
  block that generates no separator is closed by a plain `// gobigo:end`.
- **Line terminators.** Each inserted line uses the line ending of the immediately preceding source line. An
  insertion before the first line uses the file's dominant line ending. A leading byte-order mark, if present,
  is preserved, and the tool never inserts within the first three bytes of a file.
- **No other byte changes.** No existing line is edited, split, joined, re-indented, or re-terminated. The file
  is never passed through `gofmt` or an AST printer as part of annotation; reprinting can change unrelated
  whitespace and comment placement and would violate guarantees 3 and 5.

**Why the separator exists.** Go attaches a comment group to the declaration that immediately follows it. A
block inserted directly above a declaration would therefore become that declaration's documentation comment —
polluting the godoc of an already documented declaration, and manufacturing documentation for one that had
none. A single blank line breaks the comment group and prevents this. Verified with `go/parser`: without the
separator the generated block merges into the `Doc` of the following function *and* of a struct field; with it,
the `Doc` of every declaration is byte-identical to the un-annotated file.

**Separator ownership.** A separator's ownership is explicitly declared by the block's end marker and
validated against the actual bytes at removal time; it is never inferred from adjacency:

- `// gobigo:end` closes a block and generates no separator. For each such **valid block**, `strip` removes
  the byte range from the start of its `begin` line to the end of its `end` line, and nothing after it.
- `// gobigo:end:sep` closes a block and declares ownership of exactly one empty separator line — the single
  empty line immediately following the marker. `strip` removes the block's owned lines plus that separator
  only when the following line is validated to be empty (a line consisting of the terminator alone).
- An `end:sep` marker whose following line is not empty, or does not exist, makes the block malformed: the
  whole file is skipped for modification and every byte is preserved (sections
  [4.3](lifecycle.md#43-discovery-and-three-way-classification) and
  [4.5](lifecycle.md#45-behavior-under-every-discovered-condition)).
- For each **valid compact line**, `strip` removes that single line.
- `strip` removes nothing else. In particular it never removes a blank line that no `end:sep` marker claims:
  a developer blank line following a plain `end` block is preserved byte-for-byte.

The placement invariant still holds: **the original line immediately following a declaration-target insertion
point is never blank.** Insertion points are the first line of a leading comment group, the first line of a
declaration, or the first line of a statement — none of which is blank. If that invariant were ever violated,
the placement is skipped under rule P7 rather than annotated without a separator. Consequently, in a file
produced by GoBigO, the only empty line directly beneath an owned `end:sep` line is the separator its marker
declares.

The residual consequence is documented and accepted: a developer who hand-writes a valid block closed with
`end:sep` and follows it with their own blank line loses that blank line on `strip`, because the marker
declares ownership of it. A hand-written block closed with a plain `end` loses nothing. This is the same class
of consequence as a hand-written grammar-matching compact line being removed (section
[4.6](lifecycle.md#46-developer-comments-and-marker-collisions)), and it is the only
case in which `strip` removes a non-comment line.

**Byte-exactness.** `annotate` performs no byte change other than the insertions above, and `strip` removes
exactly those inserted byte ranges. Therefore `strip(annotate(x)) == x` for every supported `x`. Verified
against disposable fixtures for LF, CRLF, missing final newline, UTF-8 BOM, and mixed line endings; all five
round-tripped byte-identically (SHA-256 equality).

**gofmt stability.** Insertion positions are chosen so that the annotated file remains gofmt-stable: if the
original file is gofmt-clean, the annotated file is gofmt-clean too (test `FMT-1`). Blank lines between
declarations, inside type bodies, and between statements are preserved by `gofmt`, so the separator does not
disturb formatting in general. Trailing-comment alignment is not the only position `gofmt` does not preserve,
however. Two are, and the planner refuses each with an explanation rather than reformatting (guarantee 8):

- **Aligned trailing comments.** `gofmt` widens the gap before each comment so consecutive comments line up, and
  a generated line carries no trailing comment of its own, so an insertion between two such lines splits the run
  and `gofmt` then re-aligns each half on its own, changing bytes the insertion must not touch. The planner
  refuses any placement whose anchor line and preceding line both carry a trailing comment.
- **Adjacent top-level declarations.** `gofmt` keeps a run of consecutive top-level declarations tight, so a
  separated summary block and its separator placed between two of them makes `gofmt` insert a blank line before
  the block, changing bytes the insertion must not touch. The planner refuses any file-scope declaration whose
  anchor line is preceded by a content line. A local declaration statement is unaffected, because `gofmt` does
  not enforce blank-line separation between the statements of a function body.

These are the positions the planner can identify, and a placement rule could still miss one. A final
formatter-based safeguard therefore runs once per changed file for originally gofmt-clean source: if the
annotated candidate is not gofmt-stable, the insertion is refused and the original bytes are preserved. The
formatter is the oracle and never a source of replacement bytes, and an original the formatter would already
change is outside the guarantee. Conservative skips are reported rather than reformatted, and the placements
that remain safe still land. Stability is verified against the standard library's formatter and against the
project's `gofmt -s` convention; the two agree, because simplification rewrites expression tokens and never reads
a comment.

### 5.3 Placement rules

- **P1 — Whole lines only.** Generated annotations are inserted as complete lines at line granularity; no
  generated comment ever shares a line with source code or with an existing comment. A generated annotation is
  never a trailing comment.
- **P2 — Statement and declaration boundaries only.** An insertion goes immediately before the first line of a
  statement, declaration, spec, field, method, or control structure, or before a block's opening line. Never
  inside a statement's token span: not inside a multiline expression, composite literal, call argument list,
  or `for` header (section [5.4](#54-go-specific-cases), case 18).
- **P3 — Never inside a leading comment group.** A comment group (documentation comment, directives) stays
  attached to the declaration it precedes. A declaration summary block is inserted **above the entire leading
  comment group**, followed by exactly one generated separator line, so the original group remains intact and
  continues to serve as the declaration's documentation.
- **P4 — Directive zones are untouchable.** No insertion occurs between a `//go:` directive (or build
  constraint, line directive, cgo preamble comment, or `//export` directive) and the declaration it governs,
  and none occurs in the file-header zone above the package clause.
- **P5 — Indentation matches the target.** Compact and block annotations are indented to the target's
  indentation level.
- **P6 — Line endings, BOM, and final-newline state follow the file** (section
  [5.2](#52-insertion-and-removal-byte-model)).
- **P7 — Skip and explain.** When no safe placement exists for a target, the target is skipped and the skip is
  reported with the reason. Forcing an unsafe placement is never acceptable.
- **P8 — Generated and vendored files are excluded by default**, using the `Code generated ... DO NOT EDIT.`
  header convention and well-known generated-file patterns; explicit selection of such a file is required to
  annotate it.
- **P9 — Multiple statements on one line.** A line carrying several statements receives at most one annotation
  covering the line as a whole, or is skipped; the line is never split to give each statement its own
  annotation.
- **P10 — Labeled statements.** A label and its statement are treated as one unit; an annotation is inserted
  before the label line, never between a label and its statement.
- **P11 — Existing inline comments are untouched.** When a target already carries a trailing comment, the
  generated annotation is still inserted as a preceding whole line; the existing comment is not moved, merged,
  or removed.
- **P12 — Never create or join a documentation comment.** A declaration-target block is never inserted
  immediately above a declaration unless it is closed by `end:sep` and its generated separator is placed
  after it, and a compact annotation is never used at a declaration target. If the separator cannot be
  placed, the target is skipped.
- **P13 — Never separate an exemption directive from its target.** A valid `//gobigo:skip-check <reason>`
  directive binds to the syntax on the line immediately below it, so an insertion at that boundary would
  break the binding and silently drop the developer's exclusion. No generated line is placed there; the
  request is skipped and reported with the reason (P7). Only a standalone, valid directive counts: a
  malformed attempt binds to nothing, and a directive-shaped comment sharing its line with other content is
  not standalone. Directive positions come from the parser's comment map rather than a scan of the bytes, so
  lookalikes inside strings and block comments guard nothing, and no generated line can be mistaken for a
  directive because none of the section [2.2](format.md#22-ownership-grammar-version-1) forms states this token.

### 5.4 Go-specific cases

| # | Case | Handling |
| --- | --- | --- |
| 1 | Package comments and documentation comments | P3 and P12: summaries go above the whole leading group followed by a separator, so godoc associations are unchanged. The package clause zone and package documentation are otherwise excluded from insertion (P4). |
| 2 | Build constraints (`//go:build`, `// +build`) | The header zone above the package clause is never modified (P4); insertions cannot disturb the constraint's required position and blank-line separation. |
| 3 | Compiler directives (`//go:noinline`, `//go:linkname`, and similar) | Treated as part of the leading comment group: P3 inserts above the whole group; P4 forbids inserting between a directive and its declaration. |
| 4 | `go:generate` and `go:embed` directives | Same as case 3. These directives must remain adjacent to the declaration they govern; a naive insertion between directive and declaration would break code generation or embedding, so P4 makes that placement impossible. |
| 5 | Line directives (`//line`) | See case 19. |
| 6 | Generated source files | Excluded by default (P8); annotating a generated file requires explicit selection and is reported as such. |
| 7 | Labels and `goto` | P10: annotate before the label; comments do not alter `goto` semantics; the position caveat of section [5.6](#56-source-positions-and-runtime-observability) applies to code after the insertion. |
| 8 | Multiple statements on one line | P9: one whole-line annotation or skip; the line is never rewritten. |
| 9 | Multiline expressions | P2: the annotation goes before the expression's first line; expression-level detail is folded into the enclosing statement's annotation (section [5.5](#55-expression-level-analysis)). |
| 10 | Composite literals | Same as case 9: annotate the enclosing statement, never inside the literal. |
| 11 | Initializer and post statements in control structures (`for i := 0; i < n; i++`) | The init and post statements are part of the header; a single annotation before the `for` line covers the structure (P2). |
| 12 | Raw string literals containing apparent annotation markers | Ownership is evaluated against the parser's comment list (section [4.2](lifecycle.md#42-identification-of-generated-comments)); marker-like text inside a raw string is not a comment, is never owned, and is never stripped. Verified: `go/parser` recognizes zero comments in a raw string containing a complete marker-like block. |
| 13 | Existing inline comments | P11: untouched; generated annotations are separate preceding lines. |
| 14 | CRLF and LF line endings | Inserted lines follow the preceding line's ending (section [5.2](#52-insertion-and-removal-byte-model)); the round trip is byte-exact for either style, and mixed-ending files are handled per insertion. |
| 15 | UTF-8 source text | Insertions are byte-level operations on comment lines; the file is never re-encoded, and a BOM is preserved (section [5.2](#52-insertion-and-removal-byte-model)). |
| 16 | Files without a final newline | The final-newline state is part of the original bytes and is restored exactly; insertions occur at statement boundaries inside the file and do not change the last line's terminator. |
| 17 | Syntactically invalid or partially parseable source | `annotate` and `strip` both refuse to write and report the parse errors. The parser may return a partial AST with errors; because comment ownership and placement cannot be trusted on a partial parse, no speculative edits are made. |
| 18 | Insertion inside a token span | Never permitted (P2). The excluded interiors are enumerated in section [5.4a](#54a-never-insert-interiors). |
| 19 | Physical versus logical source positions | `go/token.Position` can be logical (adjusted by line directives) or physical. The tool operates exclusively in physical byte offsets and physical line numbers — raw offsets or `token.File.PositionFor(pos, false)` — and never uses `//line`-adjusted positions, nor emits, modifies, or removes `//line` directives. An insertion shifts every physical position after it, so any target whose position falls within a region governed by a `//line` directive is skipped and reported; a file whose structure is dominated by line directives is reported as unsupported rather than annotated. |
| 20 | cgo preambles | The comment group immediately preceding `import "C"`, and any `//export` or `//goroutine` directive, form a protected zone under P4: no insertion occurs inside or immediately adjacent to it, and `import "C"` never receives an annotation that would separate it from its preamble. A file whose only eligible targets lie inside the preamble zone is skipped with an explanation. |

### 5.4a Never-insert interiors

Rule P2 excludes every interior of a syntactic span. The following are never insertion points, and a target
whose only candidate position is one of them is skipped under P7:

- inside any expression, including operand interiors, binary-operator operands, conversions, index and slice
  expressions, and call argument lists;
- inside a composite literal's element list, key/value pairs, or braces;
- inside a `for`, `if`, `switch`, `select`, or type-`switch` header, including its init, condition, post, and
  clause expressions;
- inside a type specification's underlying type, including struct field lists, interface method lists, type
  parameter lists, and constraints — insertion immediately *before* a field or method is allowed;
- inside a function type's parameter or result lists;
- inside an import specification list;
- inside a `go` or `defer` statement's call expression;
- inside a `case` or `default` clause list, between a clause keyword and its statement.

The positive statement of the rule: **insertion points are exactly the first line of a statement, declaration,
spec, field, method, or leading comment group.** Everything else is excluded.

### 5.5 Expression-level analysis

Some analysis results describe an expression or subexpression rather than a whole statement — the cost of
`values[i] * b[j]` inside a larger assignment, for example. Inserting a standalone comment directly before or
inside such an expression is frequently unsafe: P2 forbids insertions inside a statement's token span, and
splitting a multiline expression to host a comment would rewrite the source's structure.

The representation is therefore **anchored at the enclosing statement**:

- At `expressions` and `educational` detail levels, a statement with subexpression results receives **one**
  block annotation before the statement (P2 and P3 still apply). One annotation per target is normative.
- Each subexpression result is a `Subexpression:` field whose value identifies the expression by its source
  text, followed by continuation lines carrying that subexpression's local, inclusive, or cumulative cost. A
  later `Subexpression:` field starts a new group. This keeps multiple subexpression results inside a single
  owned unit without restructuring the source.
- At compact levels, the statement's single-line annotation summarizes the whole-statement result only;
  subexpression detail exists in the block form and in terminal reports, never by restructuring source.
- The tool explicitly reports any expression-level region it skipped for lack of a safe placement (guarantee
  8), so the operator knows the detail was computed but not inserted.

Source is never restructured merely to place a comment.

### 5.6 Source positions and runtime observability

Inserting comment lines changes the file's line numbering. The design must not claim that annotation preserves
every observable runtime property. Specifically, after annotation:

- Debugger breakpoints and watch expressions attached by line number can shift.
- `runtime.Caller` results, panic stack traces, and profiler line attribution reflect the new line numbers.
- Coverage tools and any external tooling that maps line numbers to source will observe shifted positions.
- The executable token stream and semantic AST must remain unchanged, and P3 and P12 preserve developer
  documentation associations. Generated comments and source positions themselves change.

**Semantic equivalence checking.** Because positions move, equivalence between an annotated file and its
original cannot be established by comparing positions. The specified comparison is:

1. Parse the original and actual annotated bytes with `go/parser` in `parser.ParseComments` mode. Do not
   strip or reparse a cleaned version of the annotated source for this comparison.
2. Compare their token streams, excluding comments and source positions but retaining inserted semicolons.
3. Compare their ASTs structurally, ignoring source-position and comment fields, not semantic tokens.
4. Independently compare the actual parsed `Doc` and `Comment` associations of corresponding nodes. No
   generated annotation may appear in those associations, and original comment text must remain associated
   with the same node. A mismatch is a failed placement check.
5. Separately strip the annotated bytes and compare the result byte-for-byte against the original to test
   round-trip preservation (section [5.2](#52-insertion-and-removal-byte-model)). A successful round trip does not
   imply safe annotated placement.

The test suite must use only the standard library for these comparisons.
Where exact positions matter, a `//line` directive can re-anchor them, but introducing
or adjusting line directives is the developer's decision, never the tool's. This caveat is stated in the
[command-line interface](../cli.md) and must appear in `annotate` output for every file it modifies.

### 5.7 Read-only loading and modification scope

- **Read-only package loading.** Loading a package for analysis must not modify the project, including
  `go.mod`, `go.sum`, and dependency source. `-mod=readonly` prevents automatic changes to `go.mod` but
  is not by itself a guarantee against changes to `go.sum` or other filesystem writes. The loading mechanism
  must enforce project-file preservation rather than rely solely on this flag. External module and build
  cache activity may occur; cache writes are distinct from authorization to modify project or dependency
  source (section [6.2](#62-analysis-scope-versus-modification-scope)). When safe resolution is unavailable, report
  the gap and proceed with partial
  analysis (section [6.3](#63-partial-analysis)) rather than edit module files or dependency source.
- **Symbolic links.** A target that is a symbolic link is reported and skipped by default: writing through a
  symlink could modify a file outside the selected scope, which would violate modification isolation.
  Recursive patterns do not traverse symlinked directories, consistent with Go tooling. Hard links are handled
  as described in section [4.9](lifecycle.md#49-conflict-detection-and-atomic-writes).
- **Strict modification scope.** The only files written are the explicitly selected, resolved, deduplicated,
  non-symlink regular files. Inspecting a dependency, sibling, or imported file for analysis never authorizes
  writing it.

`analyze`, `explain` and `check` read source without entering the write workflow.
In [package mode](../cli.md#package-analysis), active siblings supply read-only
evidence even if their declarations are outside the requested output.
A candidate source symlink can fail the directory in this mode.

### 5.8 Scope limit

GoBigO's source modification is limited to inserting and removing its own annotations. It is **not** a
refactoring, formatting, codemod, or general-purpose source rewriting framework, and no feature may justify
rewriting executable source. Where a transformation would require rewriting code, the correct outcome is a
reported skip.

## 6. Target selection

The five source commands share one selection step per invocation. `analyze`, `explain`
and `check` read the selected files. Only `annotate` and `strip` can publish changes,
and only to eligible files in the selection.

### 6.1 Target forms and deduplication

- **Files.** Name one or more `.go` files using absolute or relative paths.
  No module or Git metadata is required. Standalone files get the same
  single-file type checking as selected files in a module.
- **Directories.** A directory selects eligible Go files directly inside it.
  A pattern such as `./...` also descends into eligible subdirectories.
  [Automatic discovery](../architecture.md#source-selection-and-loading) skips
  hidden and underscore-prefixed names, `vendor` and `testdata` directories,
  generated files and nested modules. It never follows symlinks. Recursive
  patterns cannot start at the filesystem root.
- **Explicit selection.** A file excluded from automatic discovery may still
  be named directly. Explicit generated files produce a notice. Invalid or
  missing file targets produce errors and no writes for those targets.
- **Overlap.** Deduplicate by canonical path. Plan each selected file at most
  once and publish changes atomically per file.

### 6.2 Analysis scope versus modification scope

- **Analysis scope.** Annotation planning checks each file independently. Only
  [read-only commands](../cli.md#package-analysis) can opt into sibling context.
  Neither mode resolves imports.
- **Modification scope.** The resolved, deduplicated selection sets the maximum
  write scope. If a selected file calls a function in an unselected sibling file,
  that sibling must remain unchanged even when a read-only command uses it as context.

Modification isolation is verified by test `ISO-1` in section [9](verification.md#9-acceptance-test-matrix).

### 6.3 Partial analysis

If the available type information is incomplete, the analyzer reports the limitation
and continues with the evidence it can establish.

- Resolved work keeps its bounds. Unresolved calls stay unknown with a
  reason. The two modeled `math/bits` operations in section [7.8](examples.md#78-unresolved-function-calls) can carry
  conditional bounds.
- `annotate` records unknown results explicitly where placement is safe.
- The report distinguishes limited evidence from operational failure.
  Only the latter fails the command.
