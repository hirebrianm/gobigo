package annotate

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"sort"
	"strings"

	"github.com/hirebrianm/gobigo/internal/exemption"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file plans where generated annotations are inserted. It is the planner
// half of the reversible annotation engine: PlanAnnotations resolves each
// caller-supplied request against a snapshot's bytes and its syntax discovery
// result, and returns an ordered, deterministic insertion plan. A request that
// cannot be placed safely is reported as a skip with an explanation rather than
// forced into the source (guarantee 8, rule P7).
//
// The planner works exclusively in physical byte offsets and physical line
// boundaries read from the snapshot's own bytes. It never uses a //line-adjusted
// logical position, never restructures executable syntax, and never introduces a
// general rewriting framework: an insertion is a whole generated line (or block)
// placed immediately before a non-blank physical line the target owns.

// Request is one caller-supplied annotation request: the annotation information
// and the discovered syntax node it targets.
//
// Target must be a node reported by the syntax discovery result the insertion is
// given; a node from another result is foreign and is rejected. Annotation is
// rendered into owned comment lines by Serialize and inserted before the target's
// anchor line.
type Request struct {
	// Target is the discovered node the annotation describes.
	Target *syntax.Node
	// Annotation is the caller-supplied complexity information to render.
	Annotation Annotation
}

// Placement is one resolved insertion in an ordered plan: the generated lines to
// insert immediately before the physical line at Offset, the indentation every
// generated line carries, and whether a generated separator blank line follows.
type Placement struct {
	// Offset is the byte offset of the physical line the insertion goes before.
	// It is a line start, never an interior.
	Offset int
	// Indent is the indentation each generated line carries, matching the
	// target's indentation level (rule P5), read from the original bytes.
	Indent string
	// Lines are the serialized annotation lines, in source order, each already
	// a complete comment line without indentation or terminator.
	Lines []string
	// Separator reports whether a generated blank separator line follows the
	// block. Only a declaration summary sets it; a statement annotation does not.
	Separator bool
}

// bytes renders the placement's insertion: every generated line as indentation +
// line + the local terminator, then — for a declaration summary — the single
// blank separator line the end:sep marker declares. The terminator is chosen
// from the local source context, so mixed line endings are never normalized.
func (p Placement) bytes(data []byte, dominant string) []byte {
	term := terminatorAt(data, p.Offset, dominant)
	out := make([]byte, 0, 64)
	for _, line := range p.Lines {
		out = append(out, p.Indent...)
		out = append(out, line...)
		out = append(out, term...)
	}
	if p.Separator {
		// The separator is a line consisting of the terminator alone: no
		// indentation, no content. It is the blank line the end:sep marker owns.
		out = append(out, term...)
	}
	return out
}

// Skip is a request that could not be placed safely, reported with the reason
// instead of being forced into the source.
type Skip struct {
	// Target is the requested node, or nil when the request carried no usable
	// target.
	Target *syntax.Node
	// Reason explains why the request was skipped.
	Reason string
}

// Plan is the ordered, deterministic insertion plan for one snapshot: the
// placements to apply, in insertion order, and the requests skipped with
// explanations. Repeated calls over the same input produce the same plan.
type Plan struct {
	// Placements are in ascending offset order, with distinct offsets.
	Placements []Placement
	// Skips are the requests that could not be placed safely, in request order.
	Skips []Skip
}

// PlanAnnotations resolves each request against the snapshot's bytes and its
// syntax discovery result, producing an ordered insertion plan. A request whose
// target does not belong to the discovery result, whose range is invalid, whose
// target kind is unsupported, whose annotation form does not suit the target, or
// whose only candidate position is unsafe is reported as a skip with the reason;
// it is never forced.
//
// PlanAnnotations reads nothing, writes nothing, and never mutates its input. It
// performs the conservative exclusions of specification section 5.3 and 5.4a:
// no insertion inside an expression, control-structure header, composite literal,
// protected build-constraint or directive zone, cgo preamble, package-clause
// header zone, line-directive-governed region, multi-statement line, or labeled
// statement.
func PlanAnnotations(data []byte, file syntax.File, requests []Request) (Plan, error) {
	// Planning is an exposed entry point, so it validates the discovery result
	// itself rather than trusting a caller. A result that is incomplete, or that was
	// discovered from other bytes, carries nodes and positions that describe another
	// source snapshot; resolving requests against them could only misplace an
	// annotation, so it is refused before any position is read.
	if !file.Complete {
		return Plan{}, errors.New("the syntax discovery result is incomplete, so no physical position can be trusted")
	}
	if !file.MatchesSnapshot(source.Snapshot{Path: file.Path, Data: data}) {
		return Plan{}, errors.New("the syntax discovery result was not discovered from these snapshot bytes, so it is stale")
	}

	lines := splitLines(data)

	// The guards the plan is checked against, computed once from the parsed
	// syntax and the snapshot's bytes. The occupancy index and the directive lines
	// are resolved once here so no request repeats a full scan or a position
	// lookup for a position already resolved.
	members := make(map[*syntax.Node]bool, len(file.Nodes))
	for _, n := range file.Nodes {
		members[n] = true
	}
	zones := buildConstraintZone(file)
	zones = append(zones, directiveAssociationZones(file, lines)...)
	pkgOffset := packageOffset(file)
	directiveLines := lineDirectiveLines(file, lines)
	occupancy := buildLineOccupancy(file, lines)
	trailing := trailingCommentLines(data, file, lines)
	exemptions := exemptionLines(data, file, lines)

	seen := make(map[*syntax.Node]bool, len(requests))
	used := make(map[int]bool, len(requests))

	var plan Plan
	for _, req := range requests {
		offset, indent, serialized, separator, reason := resolveRequest(data, file, lines, req, planContext{
			members:        members,
			zones:          zones,
			pkgOffset:      pkgOffset,
			directiveLines: directiveLines,
			occupancy:      occupancy,
			trailing:       trailing,
			exemptions:     exemptions,
			seen:           seen,
			used:           used,
		})
		if reason != "" {
			plan.Skips = append(plan.Skips, Skip{Target: req.Target, Reason: reason})
			continue
		}
		plan.Placements = append(plan.Placements, Placement{
			Offset:    offset,
			Indent:    indent,
			Lines:     serialized,
			Separator: separator,
		})
	}

	// The plan is ordered by offset so the forward copy applies it in one pass.
	// Offsets are distinct: a conflicting request was already skipped above.
	sort.SliceStable(plan.Placements, func(i, j int) bool {
		return plan.Placements[i].Offset < plan.Placements[j].Offset
	})
	return plan, nil
}

// planContext carries the guards PlanAnnotations computes once, so a request is
// resolved without recomputing them.
type planContext struct {
	members        map[*syntax.Node]bool
	zones          []protectedZone
	pkgOffset      int
	directiveLines []int
	occupancy      lineOccupancy
	trailing       map[int]bool
	exemptions     map[int]bool
	seen           map[*syntax.Node]bool
	used           map[int]bool
}

// resolveRequest resolves one request to an insertion, or to a reason it cannot
// be placed. On success it returns the offset, indentation, serialized lines, and
// separator flag; on failure it returns the reason and records the request as
// seen or used as appropriate.
func resolveRequest(data []byte, file syntax.File, lines []line, req Request, ctx planContext) (int, string, []string, bool, string) {
	target := req.Target
	if target == nil {
		return 0, "", nil, false, "the request carries no target node"
	}
	if !ctx.members[target] {
		return 0, "", nil, false, "the target does not belong to this syntax discovery result"
	}
	if !target.Range.Valid() {
		return 0, "", nil, false, "the target's source range is invalid, so no physical position can be established"
	}
	if target.Range.Start.Offset < 0 || target.Range.End.Offset > len(data) {
		return 0, "", nil, false, "the target's source range falls outside the snapshot"
	}
	if ctx.seen[target] {
		return 0, "", nil, false, "the target is already the subject of another request, so a second annotation for it would duplicate"
	}

	kind, ok := targetClass(target.Node)
	if !ok {
		return 0, "", nil, false, fmt.Sprintf("the target kind %T is not an annotation target", target.Node)
	}

	// The annotation form must suit the target kind. A declaration target carries
	// an expanded summary closed by a separator; a statement target carries a
	// compact line or a block that declares no separator (P12).
	a := req.Annotation
	switch {
	case kind == classDecl && !a.Block:
		return 0, "", nil, false, "a declaration target requires an expanded summary block; a compact annotation is never used at a declaration (P12)"
	case kind == classDecl && !a.Separator:
		return 0, "", nil, false, "a declaration summary block must be closed by a separator so it never becomes documentation (P12)"
	case kind == classStmt && a.Separator:
		return 0, "", nil, false, "a statement annotation must not declare a separator; statement targets own no separator"
	}

	// The anchor is the first line the annotation is inserted before: above the whole
	// leading comment group for a declaration (P3), or the statement's own first line
	// otherwise. declarationDocAnchor resolves the group through the GenDecl a
	// declaration statement wraps, so a local declaration is anchored above its group
	// exactly as a top-level one is.
	anchor := target.Range.Start.Offset
	if kind == classDecl {
		if doc, ok := declarationDocAnchor(file, target.Node); ok {
			anchor = doc
		}
	}

	index := lineIndexOf(lines, anchor)
	if index < 0 {
		return 0, "", nil, false, "the anchor position does not fall within a physical line of the snapshot"
	}
	offset := lines[index].start

	// The conservative exclusions. Each is a position where safe placement cannot
	// be established, so the target is skipped with the reason (P7).
	if inControlHeader(target, file) {
		return 0, "", nil, false, "the target lies inside a control-structure header, which is never an insertion point (P2, section 5.4a)"
	}
	if reason := inExcludedInterior(target); reason != "" {
		return 0, "", nil, false, reason
	}
	if !indentationOnly(data, lines, index, anchor) {
		return 0, "", nil, false, "the anchor shares its physical line with other content, so it is not a standalone line boundary (P1, P9)"
	}
	// A local GenDecl and the DeclStmt that wraps it share a statement boundary.
	// Check that boundary even when the caller requested the inner declaration.
	boundary := target
	if _, ok := target.Node.(*ast.GenDecl); ok && target.Parent != nil {
		if _, ok := target.Parent.Node.(*ast.DeclStmt); ok {
			boundary = target.Parent
		}
	}
	if isLabeledStatement(boundary) {
		return 0, "", nil, false, "the target is the statement of a labeled statement; a label and its statement are one unit, so an annotation is never inserted between them (P10)"
	}
	// An exemption directive binds to the syntax on the line immediately below it,
	// so an insertion here would separate the two and the developer's exclusion
	// would stop applying. The request is skipped rather than placed: breaking a
	// directive's binding is a change to the source's meaning that no annotation
	// is permitted to make.
	if index > 0 && ctx.exemptions[index-1] {
		return 0, "", nil, false, "the line above the insertion point carries an exemption directive, which binds to the syntax on the line immediately below it, so no generated line may be placed between them"
	}
	if ctx.occupancy.sharesLine(boundary, lines) {
		return 0, "", nil, false, "the target shares its physical line with another statement, so the line is never split to host per-statement annotations (P9)"
	}
	if reason := zoneReason(ctx.zones, offset); reason != "" {
		return 0, "", nil, false, reason
	}
	if ctx.pkgOffset > 0 && offset < ctx.pkgOffset {
		return 0, "", nil, false, "the insertion point lies in the protected file-header zone above the package clause (P4)"
	}
	// The governed-region check uses the target's own position, not the anchor: a
	// declaration summary is anchored above its leading comment group, which can be
	// the line directive itself, but the target is governed when its own position
	// falls after a directive (section 5.4, case 19).
	if governedByDirectiveLines(ctx.directiveLines, lines, target.Range.Start.Offset) {
		return 0, "", nil, false, "the target falls within a region governed by a line directive, so its physical position is not a safe insertion boundary (section 5.4, case 19)"
	}

	// gofmt aligns the trailing comments of consecutive lines into one run. An
	// insertion between two such lines splits the run, and gofmt then re-aligns each
	// part on its own — changing bytes the insertion was never meant to touch. The
	// placement is refused rather than reformatted, because reformatting is never
	// permitted and an unstable candidate would break the FMT-1 guarantee.
	if index > 0 && ctx.trailing[index-1] && ctx.trailing[index] {
		return 0, "", nil, false, "the insertion point falls between two lines that both carry trailing comments, so it would interrupt the alignment gofmt maintains and change bytes the insertion must not touch (FMT-1, guarantee 8)"
	}
	// A separated declaration summary placed against a preceding top-level
	// declaration destabilizes gofmt the same way: gofmt keeps consecutive file-scope
	// declarations tight, and a generated comment group with its separator between two
	// of them makes gofmt insert a blank line before the group, changing bytes the
	// insertion must not touch. The placement is skipped rather than reformatted.
	//
	// Only a file-scope declaration is affected. gofmt does not enforce blank-line
	// separation between the statements of a function body the way it does between
	// top-level declarations, so a local declaration statement against a preceding
	// line is left to place normally.
	if kind == classDecl && target.Func == nil && index > 0 && lineHasContent(data, lines, index-1) {
		return 0, "", nil, false, "the declaration is adjacent to a preceding top-level declaration, so a separated summary block would make gofmt re-separate them and change bytes the insertion must not touch (FMT-1, guarantee 8)"
	}

	serialized, err := Serialize(a)
	if err != nil {
		return 0, "", nil, false, fmt.Sprintf("the annotation could not be serialized: %v", err)
	}

	if ctx.used[offset] {
		return 0, "", nil, false, "another request already plans an insertion at this line, so the requests conflict"
	}

	ctx.seen[target] = true
	ctx.used[offset] = true
	return offset, indentOf(data, lines, index), serialized, a.Separator, ""
}

// class distinguishes the two target kinds the placement rules treat differently.
type class int

const (
	// classDecl is a declaration target: a function, method, or other top-level
	// declaration. It receives an expanded summary separated from the declaration.
	classDecl class = iota
	// classStmt is a statement target: an individual statement. It receives a
	// compact line or a block that declares no separator.
	classStmt
)

// targetClass classifies a discovered node as a declaration target, a statement
// target, or unsupported. Functions, methods, and other top-level declarations are
// declaration targets; the individual statements of the supported set are statement
// targets. Imports are excluded — an import is not an annotation target, and import "C"
// must never receive an annotation that would separate it from its preamble — and
// labels and labeled statements are excluded under the conservative placement rules.
func targetClass(n ast.Node) (class, bool) {
	switch n := n.(type) {
	case *ast.FuncDecl:
		return classDecl, true
	case *ast.GenDecl:
		if n.Tok == token.IMPORT {
			return classStmt, false
		}
		return classDecl, true
	// A declaration statement is a declaration, not a plain statement: the parser
	// attaches a preceding comment group to the GenDecl it wraps, so a local
	// declaration receives the separated summary a top-level declaration receives
	// and never a compact line that would become its documentation (P12).
	case *ast.DeclStmt:
		return classDecl, true
	case *ast.AssignStmt,
		*ast.IncDecStmt,
		*ast.ReturnStmt,
		*ast.ExprStmt,
		*ast.ForStmt,
		*ast.RangeStmt,
		*ast.IfStmt,
		*ast.BranchStmt,
		*ast.GoStmt,
		*ast.DeferStmt,
		*ast.SendStmt,
		*ast.SwitchStmt,
		*ast.SelectStmt,
		*ast.TypeSwitchStmt:
		return classStmt, true
	default:
		return classStmt, false
	}
}

// declarationDocAnchor returns the physical offset of the first comment of the
// node's leading documentation group, so a declaration summary is inserted above
// the entire group (P3). It reports false when the node carries no documentation.
//
// A declaration statement is resolved through the declaration it wraps. The parser
// attaches a leading comment group to a *ast.GenDecl, never to the enclosing
// *ast.DeclStmt — DeclStmt has no documentation field at all — so reading the group
// from the statement alone would report no group and anchor the summary directly
// above the declaration, which is the one position that joins the group.
func declarationDocAnchor(file syntax.File, n ast.Node) (int, bool) {
	var doc *ast.CommentGroup
	switch n := n.(type) {
	case *ast.FuncDecl:
		doc = n.Doc
	case *ast.GenDecl:
		doc = n.Doc
	case *ast.DeclStmt:
		if gd, ok := n.Decl.(*ast.GenDecl); ok {
			doc = gd.Doc
		}
	}
	if doc == nil || len(doc.List) == 0 {
		return 0, false
	}
	pos := file.Physical(doc.List[0].Slash)
	if !pos.Valid() {
		return 0, false
	}
	return pos.Offset, true
}

// inControlHeader reports whether the target lies inside the header of an
// enclosing for, if, switch, select, or type-switch structure — its init, condition,
// post, or clause expressions — which section 5.4a never makes an insertion point.
func inControlHeader(target *syntax.Node, file syntax.File) bool {
	for p := target.Parent; p != nil; p = p.Parent {
		body := controlBody(p.Node)
		if body == 0 {
			continue
		}
		end := file.Physical(body)
		if !end.Valid() {
			continue
		}
		if target.Range.Start.Offset >= p.Range.Start.Offset && target.Range.Start.Offset < end.Offset {
			return true
		}
	}
	return false
}

// inExcludedInterior reports why the target lies inside an excluded expression
// interior, or an empty reason when it does not.
//
// The walk goes outward from the target one ancestor at a time, carrying the child it
// came from, so each step can ask which slot of its parent the child occupies. That is
// what separates an excluded interior from an ordinary statement position: a function
// literal passed as a call argument hosts a statement list, and its statements are
// statements — but the literal occupies the argument slot, so every line inside it is
// inside the call's argument list and never an insertion point (section 5.4a). The same
// literal in a value position, as in "f := func(){ ... }", is not excluded.
//
// The walk continues through function bodies rather than stopping at them, because the
// question is about the interior the enclosing function value occupies, not about the
// statement list it happens to contain.
func inExcludedInterior(target *syntax.Node) string {
	prev := target.Node
	for p := target.Parent; p != nil; p = p.Parent {
		if slot := excludedSlot(p.Node, prev); slot != "" {
			return fmt.Sprintf(
				"the target lies inside %s, which is never an insertion point (P2, section 5.4a)", slot)
		}
		prev = p.Node
	}
	return ""
}

// excludedSlot returns a description of the excluded interior parent holds the child
// in, or an empty string when the child occupies no excluded slot.
//
// Operands, composite elements, call arguments, case expressions, and go/defer
// calls are excluded by section 5.4a. Control-structure headers, including select
// communication clauses, are handled by inControlHeader. Function literals in
// ordinary value positions retain their independent statement boundaries.
func excludedSlot(parent, child ast.Node) string {
	switch p := parent.(type) {
	case *ast.BinaryExpr, *ast.UnaryExpr, *ast.StarExpr, *ast.IndexExpr,
		*ast.IndexListExpr, *ast.SliceExpr, *ast.SelectorExpr, *ast.TypeAssertExpr:
		return "an expression operand"
	case *ast.CompositeLit:
		if containsExpr(p.Elts, child) {
			return "a composite literal's element list"
		}
	case *ast.KeyValueExpr:
		if p.Key == child || p.Value == child {
			return "a composite literal's key or value pair"
		}
	case *ast.CallExpr:
		if containsExpr(p.Args, child) {
			return "a call argument list"
		}
	case *ast.CaseClause:
		if containsExpr(p.List, child) {
			return "a case clause's expression list"
		}
	case *ast.GoStmt:
		if p.Call == child {
			return "a go statement's call expression"
		}
	case *ast.DeferStmt:
		if p.Call == child {
			return "a defer statement's call expression"
		}
	}
	return ""
}

// containsExpr reports whether exprs holds expr.
func containsExpr(exprs []ast.Expr, expr ast.Node) bool {
	for _, e := range exprs {
		if e == expr {
			return true
		}
	}
	return false
}

// lineOccupancy maps a physical line index to the statements that start on it.
//
// The index is built once per planning call, so answering a request costs one line
// lookup plus a scan of the few statements that share that line. Walking the enclosing
// block per request instead performed Θ(n²) sibling inspections for n requested
// statements in one block, and re-resolved a physical position for every sibling each
// time.
type lineOccupancy map[int][]stmtOnLine

// stmtOnLine is one statement recorded against the physical line it starts on.
type stmtOnLine struct {
	// parent is the discovered node whose statement list the statement belongs to.
	parent *syntax.Node
	// offset is the physical offset the statement starts at.
	offset int
}

// buildLineOccupancy indexes every statement that starts a physical line of a
// statement list: the direct statements of a block, a switch case clause, or a select
// communication clause.
//
// A case and a communication clause body is a statement list exactly as a block is, so
// treating only ast.BlockStmt as a list would leave "a := 1; b := 2" inside a case or a
// select clause unreported, and rule P9 would be unenforced there.
func buildLineOccupancy(file syntax.File, lines []line) lineOccupancy {
	out := make(lineOccupancy, len(file.Nodes))
	for _, n := range file.Nodes {
		if n.Parent == nil || !isStatementList(n.Parent.Node) || !n.Range.Valid() {
			continue
		}
		index := lineIndexOf(lines, n.Range.Start.Offset)
		if index < 0 {
			continue
		}
		out[index] = append(out[index], stmtOnLine{parent: n.Parent, offset: n.Range.Start.Offset})
	}
	return out
}

// isStatementList reports whether n is a syntax node whose direct children are
// statements: a block, a switch case clause, or a select communication clause.
func isStatementList(n ast.Node) bool {
	switch n.(type) {
	case *ast.BlockStmt, *ast.CaseClause, *ast.CommClause:
		return true
	default:
		return false
	}
}

// sharesLine reports whether the target's physical line carries another statement of
// the same statement list, as in "a := 1; b := 2". Rule P9 never splits such a line to
// give each statement its own annotation, so the target is skipped rather than
// annotated in a way that would misrepresent the whole line as one statement.
//
// Only statements of the same list count. Two statements of different lists can share a
// physical line without being siblings, and reporting that would skip a placement the
// rule permits.
func (o lineOccupancy) sharesLine(target *syntax.Node, lines []line) bool {
	if target.Parent == nil {
		return false
	}
	index := lineIndexOf(lines, target.Range.Start.Offset)
	if index < 0 {
		return false
	}
	for _, s := range o[index] {
		if s.parent == target.Parent && s.offset != target.Range.Start.Offset {
			return true
		}
	}
	return false
}

// isLabeledStatement reports whether the target is the statement of a labeled
// statement. A label and its statement are one unit (P10), so an annotation placed
// before the statement would sit between the label and the statement it labels.
func isLabeledStatement(target *syntax.Node) bool {
	if target.Parent == nil {
		return false
	}
	_, ok := target.Parent.Node.(*ast.LabeledStmt)
	return ok
}

// controlBody returns the end boundary of a control header, or 0 when the node
// has no supported header. For a select communication clause this is its colon;
// for the other supported control structures it is the start of the body.
//
// A range statement is a control structure in its own right: "for ... range ..." is an
// *ast.RangeStmt, not an *ast.ForStmt, so omitting it would leave every range-loop
// header — including a closure written inside it — outside the exclusion.
func controlBody(n ast.Node) token.Pos {
	switch n := n.(type) {
	case *ast.ForStmt:
		if n.Body != nil {
			return n.Body.Pos()
		}
	case *ast.RangeStmt:
		if n.Body != nil {
			return n.Body.Pos()
		}
	case *ast.IfStmt:
		if n.Body != nil {
			return n.Body.Pos()
		}
	case *ast.SwitchStmt:
		if n.Body != nil {
			return n.Body.Pos()
		}
	case *ast.SelectStmt:
		if n.Body != nil {
			return n.Body.Pos()
		}
	case *ast.TypeSwitchStmt:
		if n.Body != nil {
			return n.Body.Pos()
		}
	case *ast.CommClause:
		return n.Colon
	}
	return 0
}

// packageOffset returns the physical offset of the package clause, or 0 when it cannot
// be established. The header zone above it is never an insertion point (P4).
func packageOffset(file syntax.File) int {
	if len(file.Nodes) == 0 {
		return 0
	}
	parsed, ok := file.Nodes[0].Node.(*ast.File)
	if !ok {
		return 0
	}
	pos := file.Physical(parsed.Package)
	if !pos.Valid() {
		return 0
	}
	return pos.Offset
}

// zoneReason returns the reason of the protected zone that strictly contains offset,
// or an empty reason when the offset lies outside every zone. An insertion at a zone's
// first line is allowed: rule P3 inserts a declaration summary above the whole leading
// comment group, and that line is the zone's start.
func zoneReason(zones []protectedZone, offset int) string {
	for _, zone := range zones {
		if offset > zone.start && offset < zone.end {
			return zone.reason
		}
	}
	return ""
}

// lineHasContent reports whether the physical line at index holds any byte other
// than spaces, tabs, and a leading byte order mark — that is, whether it is a
// content line rather than a blank one. An insertion before a declaration whose
// preceding line is a content line sits between two declarations with no blank line
// between them, which is the adjacency gofmt re-separates.
func lineHasContent(data []byte, lines []line, index int) bool {
	if index < 0 || index >= len(lines) {
		return false
	}
	l := lines[index]
	start := l.start
	if l.start == 0 && hasBOM(data) {
		start += len(bom)
	}
	for i := start; i < l.end; i++ {
		if data[i] != ' ' && data[i] != '\t' {
			return true
		}
	}
	return false
}

// indentOf returns the indentation of the physical line at index: the run of spaces
// and tabs before its first content byte. The original bytes are the authority, so a
// tab-indented file and a space-indented file each get their own style back.
func indentOf(data []byte, lines []line, index int) string {
	start := lines[index].start
	if index == 0 && hasBOM(data) {
		start += len(bom)
	}
	end := start
	for end < lines[index].end && (data[end] == ' ' || data[end] == '\t') {
		end++
	}
	return string(data[start:end])
}

// dominantEnding returns the line ending the majority of the snapshot's lines use,
// defaulting to LF. An insertion before the first line uses it (section 5.2).
func dominantEnding(data []byte) string {
	crlf, lf := 0, 0
	for i := 0; i < len(data); i++ {
		if data[i] != '\n' {
			continue
		}
		if i > 0 && data[i-1] == '\r' {
			crlf++
		} else {
			lf++
		}
	}
	if crlf > lf {
		return "\r\n"
	}
	return "\n"
}

// terminatorAt returns the line terminator an insertion at offset uses: the ending of
// the immediately preceding source line, so mixed line endings are followed rather than
// normalized. An insertion before the first line uses the file's dominant ending.
func terminatorAt(data []byte, offset int, dominant string) string {
	if offset <= 0 {
		return dominant
	}
	if data[offset-1] == '\n' {
		if offset >= 2 && data[offset-2] == '\r' {
			return "\r\n"
		}
		return "\n"
	}
	return dominant
}

// lineDirectiveLines returns the physical line indices of the snapshot's line
// directives, in ascending order.
//
// A line directive may be written as a line comment or as a block comment:
// "/*line generated.go:1*/" governs the region below it exactly as "//line
// generated.go:1" does. Recognizing only the line-comment form would leave a
// block-governed region treated as ungoverned, and an insertion there would shift the
// physical positions the directive re-anchors.
//
// The lines are resolved once here rather than per request: a directive governs every
// line below it, so the earliest directive line is the only one a request needs.
func lineDirectiveLines(file syntax.File, lines []line) []int {
	var offsets []int
	for _, group := range file.Comments {
		for _, c := range group.List {
			if !isLineDirectiveComment(c.Text) {
				continue
			}
			if pos := file.Physical(c.Slash); pos.Valid() {
				offsets = append(offsets, pos.Offset)
			}
		}
	}
	sort.Ints(offsets)
	lineSet := make([]int, 0, len(offsets))
	for _, offset := range offsets {
		if index := lineIndexOf(lines, offset); index >= 0 {
			lineSet = append(lineSet, index)
		}
	}
	return lineSet
}

// exemptionLines returns the physical line indices carrying a valid exemption
// directive, as a set.
//
// A directive binds to the syntax on the line immediately below it, so the planner
// must know where those lines are: an insertion immediately after one would
// separate the directive from what it excludes and silently drop the developer's
// exclusion. Only a standalone, valid directive counts. A malformed attempt binds to
// nothing, and a directive-shaped comment sharing its line with other content is not
// standalone, so neither is recorded.
//
// Comment positions come from the parser's comment map rather than a scan of the
// bytes, so a directive-shaped text inside a string or a block comment is never
// mistaken for one, and no generated annotation line can be mistaken for a
// directive: the six version-1 forms none of them states this token.
func exemptionLines(data []byte, file syntax.File, lines []line) map[int]bool {
	var out map[int]bool
	for _, group := range file.Comments {
		for _, c := range group.List {
			pos := file.Physical(c.Slash)
			if !pos.Valid() {
				continue
			}
			index := lineIndexOf(lines, pos.Offset)
			if index < 0 || !indentationOnly(data, lines, index, pos.Offset) {
				continue
			}
			if !exemption.Valid(string(data[pos.Offset:lines[index].end])) {
				continue
			}
			if out == nil {
				out = make(map[int]bool)
			}
			out[index] = true
		}
	}
	return out
}

// isLineDirectiveComment reports whether a comment's text opens a line directive, in
// either the line-comment or the block-comment form.
func isLineDirectiveComment(text string) bool {
	switch {
	case strings.HasPrefix(text, "//"):
		return isLineDirectiveText(text[2:])
	case strings.HasPrefix(text, "/*"):
		return isLineDirectiveText(strings.TrimLeft(text[2:], " \t"))
	default:
		return false
	}
}

// isLineDirectiveText reports whether the text after a comment opener opens a line
// directive: the token "line" followed by whitespace or the end of the comment, so
// "//linear" and "/*lineage*/" are not mistaken for one.
func isLineDirectiveText(rest string) bool {
	if !strings.HasPrefix(rest, "line") {
		return false
	}
	after := rest[len("line"):]
	return after == "" || after[0] == ' ' || after[0] == '\t'
}

// governedByDirectiveLines reports whether offset falls in a region governed by a line
// directive: a directive sits on a physical line before the offset's line. A target in
// such a region is skipped, because the directive re-anchors the logical positions the
// insertion would shift (section 5.4, case 19).
//
// directiveLines is resolved once and in ascending order, so the earliest one decides:
// a directive governs every line below it, and no line at or above the earliest
// directive can lie inside a governed region.
func governedByDirectiveLines(directiveLines []int, lines []line, offset int) bool {
	if len(directiveLines) == 0 {
		return false
	}
	targetLine := lineIndexOf(lines, offset)
	if targetLine < 0 {
		return false
	}
	return directiveLines[0] < targetLine
}

// trailingCommentLines reports, by physical line index, the snapshot's lines that
// carry a comment following code on the same line.
//
// Those comments are the ones the formatter aligns into a run across consecutive
// lines: gofmt widens the gap before a trailing comment so the comments of adjacent
// code lines line up. An insertion line carries no trailing comment of its own, so
// placing one between two such lines splits the run, the formatter then aligns each
// half on its own, and the bytes of the original lines change — which no insertion
// is permitted to do, and which breaks the FMT-1 guarantee for originally
// gofmt-clean source.
//
// Comment positions come from the parser's comment map rather than a scan of the
// bytes, so a "//" inside a string or a rune literal is never mistaken for a comment.
// The result is computed once per planning call.
func trailingCommentLines(data []byte, file syntax.File, lines []line) map[int]bool {
	var out map[int]bool
	for _, group := range file.Comments {
		for _, c := range group.List {
			pos := file.Physical(c.Slash)
			if !pos.Valid() {
				continue
			}
			index := lineIndexOf(lines, pos.Offset)
			if index < 0 {
				continue
			}
			if contentBeforeOnLine(data, lines[index], pos.Offset) {
				if out == nil {
					out = make(map[int]bool)
				}
				out[index] = true
			}
		}
	}
	return out
}

// contentBeforeOnLine reports whether the physical line at l holds non-blank content
// before the offset at which a comment starts, which is what makes the comment a
// trailing comment of that line's code rather than a comment of its own.
func contentBeforeOnLine(data []byte, l line, comment int) bool {
	start := l.start
	if l.start == 0 && hasBOM(data) {
		start += len(bom)
	}
	for i := start; i < comment && i < l.end; i++ {
		if data[i] != ' ' && data[i] != '\t' {
			return true
		}
	}
	return false
}
