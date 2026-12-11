package annotate

import (
	"go/ast"
	"go/build/constraint"
	"strconv"
	"strings"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// A removal plan is a permission to modify, and two independent safeguards
// decide whether the permission may be exercised:
//
//   - Protected zones. A build-constraint header decides the file's build
//     eligibility, and a compiler directive associates with the declaration it
//     governs. Both are read from the parsed syntax and its comment groups —
//     the authoritative source — never from raw-text scanning layered over
//     physical lines, which misses block comments, multi-line associations, and
//     the cases where stripping itself creates an association.
//
//   - Established associations. The plan's own bytes are parsed as an in-memory
//     candidate snapshot, and the parser's associations in the candidate are
//     compared against the ones the original holds: the comments the parser
//     retains, the groups it holds them in, and the documentation it attaches
//     to declarations. A plan that would attach a detached comment or directive,
//     detach an attached one, or otherwise change an association is refused.
//
// Both safeguards are checked before a single byte is removed, by both Discover
// and Strip, so the two never disagree about a file's eligibility. The check
// performs no type checking, invokes no compilation, reads no file, and is not
// a general semantic-equivalence framework: it decides one question — whether
// the plan disturbs what the parser established — and nothing else.

// The reasons a removal plan is refused once ownership is established. A reason
// is a report, never an error: the snapshot's bytes are preserved in full, and
// the ownership findings still stand — ownership is a fact about the source,
// while these refusals deny only the permission to modify.
const (
	// reasonProtected reports a removal plan that would disturb a protected
	// build-constraint header or directive association.
	reasonProtected = "the removal plan would disturb a protected build constraint or directive association"
	// reasonCandidate reports a removal plan whose candidate snapshot — the
	// bytes the plan would produce — does not parse completely.
	reasonCandidate = "the removal plan produces a snapshot that does not parse completely, so no byte may be removed"
	// reasonAssociation reports a removal plan that would change a comment
	// association the parser established: a comment or directive that was
	// detached would become attached, one that was attached would be detached,
	// or the comments a declaration holds would change.
	reasonAssociation = "the removal plan would change a comment association the parser established, so no byte may be removed"
)

// protectedZone represents a region of source that stripping must not disturb:
// either a build-constraint header or a directive association (compiler
// directive, cgo preamble, or export directive with its target declaration).
type protectedZone struct {
	// start is the offset of the zone's first byte.
	start int
	// end is the offset just past the zone's last byte.
	end int
	// reason explains what the zone protects.
	reason string
}

// buildConstraintZone protects the complete header when an actual parser
// comment before the package clause states a build constraint. In particular,
// a block comment before a //go:build directive must not hide the constraint.
func buildConstraintZone(file syntax.File) []protectedZone {
	if len(file.Nodes) == 0 {
		return nil
	}
	parsed, ok := file.Nodes[0].Node.(*ast.File)
	if !ok {
		return nil
	}
	pkg := file.Physical(parsed.Package)
	for _, group := range file.Comments {
		for _, c := range group.List {
			pos := file.Physical(c.Slash)
			if !pos.Valid() || pos.Offset >= pkg.Offset {
				continue
			}
			if constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text) || c.Text == "//go:binary-only-package" {
				return []protectedZone{{start: 0, end: pkg.Offset,
					reason: "the file has a protected build-constraint header"}}
			}
		}
	}
	return nil
}

// groupZone protects the comments from first through the end of the group.
// Use physical starts, not parser comment-text lengths (which can omit CR
// bytes). No ownership-eligible comment can begin inside a block comment.
func groupZone(file syntax.File, lines []line, group *ast.CommentGroup, first *ast.Comment, reason string) (protectedZone, bool) {
	start := file.Physical(first.Slash)
	last := file.Physical(group.List[len(group.List)-1].Slash)
	firstLine, lastLine := lineIndexOf(lines, start.Offset), lineIndexOf(lines, last.Offset)
	if !start.Valid() || !last.Valid() || firstLine < 0 || lastLine < firstLine {
		return protectedZone{}, false
	}
	return protectedZone{start: lines[firstLine].start, end: lines[lastLine].next, reason: reason}, true
}

// directiveAssociationZones protects the parser's attached directive groups
// from each directive onward. It also protects the entire effective cgo
// preamble, including ordinary comments and any annotations within it.
func directiveAssociationZones(file syntax.File, lines []line) []protectedZone {
	var zones []protectedZone
	for _, node := range file.Nodes {
		doc, _ := commentGroupsOf(node.Node)
		if doc != nil && len(doc.List) != 0 {
			for _, c := range doc.List {
				if isDirectiveText(c.Text) {
					if zone, ok := groupZone(file, lines, doc, c, "the file has a directive comment associated with a declaration"); ok {
						zones = append(zones, zone)
					}
					break // The first directive's zone includes later directives.
				}
			}
		}
		decl, ok := node.Node.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range decl.Specs {
			imp, ok := spec.(*ast.ImportSpec)
			if !ok {
				continue
			}
			name, err := strconv.Unquote(imp.Path.Value)
			if err != nil || name != "C" {
				continue
			}
			// cgo uses ImportSpec.Doc, or GenDecl.Doc for a single import
			// without spec documentation. Protect the whole effective preamble.
			preamble := imp.Doc
			if preamble == nil && len(decl.Specs) == 1 {
				preamble = decl.Doc
			}
			if preamble != nil && len(preamble.List) != 0 {
				if zone, ok := groupZone(file, lines, preamble, preamble.List[0], "the file has an attached cgo preamble"); ok {
					zones = append(zones, zone)
				}
			}
		}
	}
	return zones
}

// commentGroupsOf covers every Go AST node with Doc or Comment fields.
// Keep leading documentation and trailing comments distinct.
func commentGroupsOf(n ast.Node) (doc, trailing *ast.CommentGroup) {
	switch n := n.(type) {
	case *ast.File:
		return n.Doc, nil
	case *ast.FuncDecl:
		return n.Doc, nil
	case *ast.GenDecl:
		return n.Doc, nil
	case *ast.Field:
		return n.Doc, n.Comment
	case *ast.ValueSpec:
		return n.Doc, n.Comment
	case *ast.TypeSpec:
		return n.Doc, n.Comment
	case *ast.ImportSpec:
		return n.Doc, n.Comment
	default:
		return nil, nil
	}
}

// isDirectiveText reports whether a parser-retained comment is a compiler
// directive, cgo directive, or export directive: a "//" comment whose text
// begins with go:, export, or cgo.
func isDirectiveText(text string) bool {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "//") {
		return false
	}
	rest := trimmed[2:]
	return strings.HasPrefix(rest, "go:") ||
		strings.HasPrefix(rest, "export") ||
		strings.HasPrefix(rest, "cgo")
}

// overlaps reports whether a removal range overlaps a protected zone.
func overlaps(zone protectedZone, start, end int) bool {
	return start < zone.end && end > zone.start
}

// refusalReason checks a removal plan against the protected zones and returns a
// zone's reason when the plan would disturb a protected region. An empty reason
// means the plan is safe.
func refusalReason(zones []protectedZone, removals []Removal) string {
	for _, zone := range zones {
		for _, rem := range removals {
			if overlaps(zone, rem.Start, rem.End) {
				return zone.reason
			}
		}
	}
	return ""
}

// planRefusal checks a snapshot's owned units — the removal plan they form —
// against every safeguard and returns the reason the plan is refused, or an
// empty reason when the plan is safe.
//
// A snapshot with no owned units has nothing to remove, so it is never refused
// and nothing is scanned.
func planRefusal(data []byte, file syntax.File, lines []line, findings []Finding, units []unit) string {
	if len(units) == 0 {
		return ""
	}
	removals := make([]Removal, len(units))
	for i, u := range units {
		removals[i] = Removal{Start: u.start, End: u.end}
	}

	// The first safeguard: the zones the source protects.
	zones := buildConstraintZone(file)
	zones = append(zones, directiveAssociationZones(file, lines)...)
	if refusalReason(zones, removals) != "" {
		return reasonProtected
	}

	// The second safeguard: the associations the parser established.
	return planPreservation(data, file, removals, findings)
}

// retainedComment is one parser-retained comment, resolved to the comment group
// the parser holds it in.
type retainedComment struct {
	// text is the comment's text as the parser retained it.
	text string
	// group is the index of the comment group holding the comment.
	group int
}

// retainedComments lists a discovery result's comments in source order,
// skipping the comments the removal plan removes when removed is given, and
// records the group the parser holds each in.
func retainedComments(file syntax.File, removed map[int]bool) []retainedComment {
	var out []retainedComment
	for g, group := range file.Comments {
		for _, c := range group.List {
			if removed != nil {
				// The original result's comment positions are all resolved:
				// analyze refuses a snapshot whose positions cannot be
				// established before a plan is ever built.
				if removed[file.Physical(c.Slash).Offset] {
					continue
				}
			}
			out = append(out, retainedComment{text: c.Text, group: g})
		}
	}
	return out
}

// planPreservation parses the candidate snapshot a removal plan produces — the
// plan's own bytes, in memory, nothing else — and verifies that the plan
// preserves every association the parser established in the original: the
// comments the parser retains, the groups it holds them in, and the
// documentation it attaches to declarations.
//
// The comparison catches every way stripping can disturb an association:
// removing the separator an end:sep marker owns can attach a previously detached
// comment group to the declaration below it — a cgo preamble that never was, a
// documentation comment that never documented — while removing a line inside a
// group can merge comments the parser held apart. A plan that changes any of
// those is refused; a plan that removes owned annotations and leaves every
// surviving association exactly as the parser holds it is not.
//
// A comment group the plan empties entirely has no association left to
// preserve: its comments were owned annotations, and removing them is the
// plan's purpose. The check performs no type checking, invokes no compilation,
// reads no file, and claims nothing beyond the parser's own associations.
func planPreservation(data []byte, file syntax.File, removals []Removal, findings []Finding) string {
	candidate, ok := applyRemovals(data, removals)
	if !ok {
		return reasonPlan
	}

	// The comments the plan removes, by the physical offsets ownership
	// established for them: every owned line is one comment the parser
	// retained.
	removed := make(map[int]bool, len(findings))
	for _, f := range findings {
		if f.Class == ClassOwned {
			removed[f.Position.Offset] = true
		}
	}

	candidateFile := syntax.Discover([]source.Snapshot{{Path: file.Path, Data: candidate}})[0]
	if !candidateFile.Complete {
		return reasonCandidate
	}

	// The candidate must retain exactly the comments the plan did not remove,
	// in source order and with identical text.
	original := retainedComments(file, removed)
	surviving := retainedComments(candidateFile, nil)
	if len(surviving) != len(original) {
		return reasonAssociation
	}
	for i := range surviving {
		if surviving[i].text != original[i].text {
			return reasonAssociation
		}
	}

	// Grouping: consecutive survivors that the parser held in one group must
	// stay in one group, and survivors it held apart must stay apart. Equal
	// counts, identical text, and equal consecutive adjacency together pin the
	// partition of survivors into groups exactly.
	for i := 1; i < len(surviving); i++ {
		together := original[i].group == original[i-1].group
		if (surviving[i].group == surviving[i-1].group) != together {
			return reasonAssociation
		}
	}

	// Map original groups to their surviving candidate groups. An entirely
	// removed annotation group maps to nil. Then compare the actual Doc and
	// Comment associations on corresponding syntax nodes, not merely whether
	// a group is documentation somewhere in the file.
	groups := make(map[*ast.CommentGroup]*ast.CommentGroup)
	for i := range original {
		groups[file.Comments[original[i].group]] = candidateFile.Comments[surviving[i].group]
	}
	if len(file.Nodes) != len(candidateFile.Nodes) {
		return reasonAssociation
	}
	for i, node := range file.Nodes {
		beforeDoc, beforeTrailing := commentGroupsOf(node.Node)
		afterDoc, afterTrailing := commentGroupsOf(candidateFile.Nodes[i].Node)
		if groups[beforeDoc] != afterDoc || groups[beforeTrailing] != afterTrailing {
			return reasonAssociation
		}
	}
	return ""
}
