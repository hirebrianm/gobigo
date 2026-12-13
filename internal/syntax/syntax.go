// Package syntax discovers Go syntax and physical source positions from the
// source snapshots produced by the source package.
//
// # Syntactic discovery only
//
// Discovery parses each snapshot with go/parser and walks the resulting
// go/ast tree once. It never resolves types, imports, or identifiers, and it
// never classifies runtime cost. A call is reported as a call: whether it
// invokes a function, performs a conversion, or reaches a built-in is a
// semantic question, and names such as len, append, make, and new may be
// shadowed by ordinary declarations. Nothing in this package asserts that a
// construct is constant-time, allocates, or scales with anything.
//
// # Constructs
//
// Discovery reports the syntax tree's own nodes, so a consumer distinguishes a
// statement a function performs from a node that merely structures other syntax
// by node kind: *ast.BlockStmt, *ast.FieldList, *ast.Field, and *ast.FuncType
// group and describe, while *ast.AssignStmt, *ast.IfStmt, and their peers are
// the statements executed. Nothing here reclassifies a node, folds a container
// into its contents, or implies that declaring a type or a constant costs
// anything at runtime.
//
// # Positions
//
// Positions are physical. Byte offsets are zero-based and ranges are
// half-open — start inclusive, end exclusive — so a valid range denotes
// exactly the bytes snapshot.Data[Start.Offset:End.Offset]. Lines and columns
// are one-based, and columns count UTF-8 bytes rather than runes, matching
// go/token. Every position is taken unadjusted from token.File, so a //line
// directive can never substitute a logical filename or line number for a
// physical location.
//
// Positions are never fabricated. Where the syntax tree does not establish a
// reliable range — an empty file, or a node the parser left incomplete — the
// range reports itself invalid through Range.Valid, and callers must not slice
// source with it. File nodes in particular do not span the snapshot: trailing
// comments and newlines lie beyond the last declaration.
//
// # Incomplete source
//
// Each snapshot is parsed independently. A file that fails to parse still
// contributes what the parser recovered, its result is marked incomplete
// through File.Complete, and File.Diagnostics reports each problem with the
// affected file and its physical location where one is known. An incomplete
// result is not a complete syntax analysis and authorizes no source
// modification. Even in-bounds ranges in incomplete results describe parser
// recovery and must not be treated as proof of complete syntax.
//
// # Determinism
//
// Files are returned in snapshot order. Nodes are returned in a single
// depth-first pre-order traversal of each syntax tree, which stays stable even
// where nodes share a source position, and no node is reported twice. No
// result depends on map iteration order, and the package keeps no state
// between calls.
package syntax

import (
	"crypto/sha256"
	"errors"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"sort"

	"github.com/hirebrianm/gobigo/internal/source"
)

// Position is a physical source location within one snapshot.
//
// Offsets are zero-based byte offsets into the snapshot; lines and columns are
// one-based. A column counts UTF-8 bytes rather than runes, so a multi-byte
// identifier advances it by its byte length and a tab advances it by one.
//
// The zero Position is not a location. Valid reports whether one was
// established from the source.
type Position struct {
	// Offset is the zero-based byte offset of the location in the snapshot.
	Offset int
	// Line is the one-based physical line number.
	Line int
	// Column is the one-based physical column number, counted in UTF-8 bytes.
	Column int
}

// Valid reports whether the position was established from the source.
func (p Position) Valid() bool { return p.Line > 0 }

// Range is a physical source range within one snapshot. It is half-open:
// Start is inclusive and End is exclusive, so a valid range denotes exactly
// snapshot.Data[Start.Offset:End.Offset].
//
// A range may be invalid where the syntax tree does not establish one. Valid
// reports that case; an invalid range must never be used to slice source.
// Discovery does not invent positions to fill the gap.
type Range struct {
	// Start is the inclusive start of the range.
	Start Position
	// End is the exclusive end of the range.
	End Position
}

// Valid reports whether the range was established from the source and denotes
// bytes within it. An empty range is valid: a construct may legitimately
// occupy no bytes.
func (r Range) Valid() bool {
	return r.Start.Valid() && r.End.Valid() && r.End.Offset >= r.Start.Offset
}

// Node is one discovered syntax construct.
type Node struct {
	// Node is the construct in the parsed syntax tree. The go/ast node stays
	// the authoritative representation: this package adds physical location
	// and structural relationships rather than mirroring syntax.
	Node ast.Node
	// Parent is the enclosing discovered node, or nil for the file itself.
	Parent *Node
	// Func is the innermost function or method that lexically encloses the
	// node: the nearest *ast.FuncDecl or *ast.FuncLit on the path from the
	// node up to the file. It is nil at file scope, including for a function
	// declaration or function literal that is not nested inside another
	// function. A statement inside a nested closure therefore reports the
	// closure that contains it, so a closure's body is never mistaken for
	// sequential execution of the function enclosing it.
	Func *Node
	// Range is the physical source range of the construct. It is invalid when
	// the syntax tree does not establish one.
	Range Range
}

// Diagnostic reports one syntax problem found in a source file.
type Diagnostic struct {
	// Path is the absolute physical path of the file the problem was found in.
	Path string
	// Message describes the problem as the parser reported it.
	Message string
	// Position is the physical location of the problem, valid when one could
	// be established.
	Position Position
}

// File is the discovery result for one source snapshot.
type File struct {
	// Path is the absolute physical path carried by the snapshot.
	Path string
	// Complete reports whether the file parsed without a single syntax error.
	// When it is false the result is partial: Nodes holds only what the parser
	// recovered, Diagnostics explains what went wrong, and the result is not a
	// complete syntax analysis.
	Complete bool
	// Diagnostics holds the parser's problems in source order. Each names the
	// affected file and its physical location where one is known.
	Diagnostics []Diagnostic
	// Nodes holds every discovered syntax construct in deterministic
	// depth-first pre-order, beginning with the file itself. Comment groups
	// are not constructs and are retained separately in Comments.
	Nodes []*Node
	// Comments holds the file's comment groups in source order, retained as
	// the parser produced them. Discovery does not interpret their go/token
	// positions; File.Physical resolves one into a physical position.
	Comments []*ast.CommentGroup

	// tf is the token file the positions of this result's syntax tree resolve
	// against. It is retained so a consumer can resolve a position it holds
	// from an ast node, and it is nil for a File this package did not
	// discover.
	tf *token.File

	// digest is the SHA-256 of the exact snapshot bytes this result was
	// discovered from. It binds the result to those bytes so a consumer can
	// detect a stale result — one discovered from different content under the
	// same path — before acting on it. It is unexported in-memory provenance,
	// not a source-visible checksum: it is never emitted into source, never
	// compared against anything in the file, and claims nothing about the
	// content's authorship or ownership. The zero digest belongs to no snapshot,
	// because no SHA-256 sum is all zeroes, so a File this package did not
	// discover never matches any snapshot.
	digest [sha256.Size]byte
}

// MatchesSnapshot reports whether this result was discovered from the exact
// bytes of the given snapshot.
//
// Discovery parses a snapshot's bytes and nothing else, so a result whose
// digest matches the snapshot was produced from precisely those bytes. A
// result that does not match — because it was discovered from different
// content, or because this package did not discover it — describes another
// source snapshot, and a consumer must not interpret its comments, nodes, or
// positions against these bytes.
func (f File) MatchesSnapshot(snapshot source.Snapshot) bool {
	return f.digest == sha256.Sum256(snapshot.Data)
}

// TokenFileSet returns a fresh token.FileSet holding this result's own
// token.File, so a consumer can run a checker over this result's syntax tree
// and resolve the positions that tree already carries.
//
// A checker resolves a position against the file set that produced it, and
// discovery does not export its own file set. AddExistingFiles registers this
// result's token.File in a new set unchanged, so the positions the syntax
// tree holds — and therefore the ranges Node.Range reports — resolve
// identically. Nothing is reparsed and no position is synthesized, so a
// consumer cannot drift away from the nodes discovery reported.
//
// The returned set belongs to the caller and is never retained by this
// package. A File this package did not discover has no token file and yields
// nil.
func (f File) TokenFileSet() *token.FileSet {
	if f.tf == nil {
		return nil
	}
	fset := token.NewFileSet()
	fset.AddExistingFiles(f.tf)
	return fset
}

// Physical resolves a go/token position carried by this result's syntax tree
// into the physical position it denotes in the source snapshot.
//
// Comments are the construct that motivates it: discovery retains comment
// groups as go/ast nodes without interpreting their positions, and a consumer
// that must correlate a comment with a physical line needs the same resolution
// every discovered node already reports through Node.Range.
//
// The position is the unadjusted one, so a //line directive cannot substitute
// a logical filename or line number for a physical location.
//
// A token.Pos must originate from this result's syntax tree: its numeric value
// does not establish file-set provenance. Positions from different file sets
// share the same integer space, and one from another tree can fall within this
// file's numeric range and resolve to a location that is not where its author
// meant. Physical cannot detect that case and does not claim to; a caller must
// only pass positions it holds from this result's tree. A position is reported
// as invalid rather than fabricated where it cannot be resolved: for an invalid
// token.Pos, for one outside this file's numeric range, or for a File this
// package did not discover.
func (f File) Physical(p token.Pos) Position {
	return tokenPosition(f.tf, p)
}

// Discover parses each snapshot from its bytes and discovers its syntax.
//
// Snapshots are parsed independently and reported in the same order. A file
// that cannot be parsed contributes an incomplete result and diagnostics
// rather than failing the discovery of the others. Discover never reads from
// the file system, never modifies a snapshot, and never executes analyzed
// code.
func Discover(snapshots []source.Snapshot) []File {
	files := make([]File, 0, len(snapshots))
	for _, snapshot := range snapshots {
		files = append(files, discover(snapshot))
	}
	return files
}

// discover parses one snapshot and records its syntax.
func discover(snapshot source.Snapshot) File {
	// Each snapshot owns its file set. go/token resolves a position against
	// whichever file set created it and reports nonsense rather than an error
	// when given one from another set, so positions are never shared.
	//
	// The snapshot bytes are passed as src, which go/parser takes directly:
	// it reopens a file only when src is absent, and a []byte is never absent.
	// Parsing therefore never touches the file system, and a nil snapshot is
	// parsed as empty source rather than read back from disk.
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, snapshot.Path, snapshot.Data, parser.ParseComments|parser.SkipObjectResolution)

	file := File{Path: snapshot.Path, Complete: err == nil}
	tf := registeredFile(fset)
	file.tf = tf
	file.Diagnostics = diagnostics(tf, snapshot.Path, err)
	file.Comments = parsed.Comments
	file.Nodes = discoverNodes(tf, parsed)
	// Bind the result to the exact bytes it was parsed from, so a consumer can
	// detect a stale result before interpreting its positions against other
	// content. The digest covers the snapshot as given, BOM included.
	file.digest = sha256.Sum256(snapshot.Data)
	return file
}

// registeredFile returns the token file go/parser registered for the snapshot.
// ParseFile adds exactly one file per call — even when the source is empty or
// malformed — so the first registered file is the snapshot's. token.FileSet's
// own File lookup is not usable here: it resolves only positions the caller
// already holds, and the file's base position is not one of them.
func registeredFile(fset *token.FileSet) *token.File {
	var found *token.File
	fset.Iterate(func(f *token.File) bool {
		found = f
		return false
	})
	return found
}

// diagnostics converts a parse error into per-problem diagnostics.
//
// The location a scanner error carries is the adjusted one: under a //line
// directive its filename and line number are the directive's, not the
// snapshot's. Its byte offset is not adjusted, so the physical location is
// recovered from the offset and the message is reported against that.
func diagnostics(tf *token.File, path string, err error) []Diagnostic {
	if err == nil {
		return nil
	}
	var list scanner.ErrorList
	if !errors.As(err, &list) {
		return []Diagnostic{{Path: path, Message: err.Error()}}
	}
	out := make([]Diagnostic, 0, len(list))
	for _, e := range list {
		out = append(out, Diagnostic{
			Path:     path,
			Message:  e.Msg,
			Position: physicalPosition(tf, e.Pos.Offset),
		})
	}
	// The parser orders errors using logical filenames and line numbers.
	// Restore physical source order after converting their positions.
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Position, out[j].Position
		if a.Valid() != b.Valid() {
			return a.Valid()
		}
		return a.Offset < b.Offset
	})
	return out
}

// physicalPosition resolves a byte offset into a physical position. The end of
// the source is a valid position; offsets outside the file are rejected.
func physicalPosition(tf *token.File, offset int) Position {
	if tf == nil || offset < 0 || offset > tf.Size() {
		return Position{}
	}
	return tokenPosition(tf, token.Pos(tf.Base()+offset))
}

// tokenPosition converts a syntax tree position into a physical position.
//
// The unadjusted form is used throughout. The adjusted form honours //line
// directives and would report a logical filename and line number instead of
// where the construct actually is in the snapshot.
func tokenPosition(tf *token.File, p token.Pos) Position {
	if tf == nil || !p.IsValid() {
		return Position{}
	}
	// PositionFor clamps out-of-file positions to a file boundary. Do not
	// let a recovered AST endpoint masquerade as an exact source location.
	if int(p) < tf.Base() || int(p)-tf.Base() > tf.Size() {
		return Position{}
	}
	pos := tf.PositionFor(p, false)
	if !pos.IsValid() {
		return Position{}
	}
	return Position{Offset: pos.Offset, Line: pos.Line, Column: pos.Column}
}

// frame is one level of the traversal stack: the node being visited and the
// function context that applies to its children.
type frame struct {
	node *Node
	fn   *Node
}

// discoverNodes walks the syntax tree once, in depth-first pre-order, recording
// every construct with its physical range and structural relationships.
//
// One pass visits each node exactly once, so no node is reported twice. Comment
// groups are skipped: they are retained on the file rather than discovered as
// constructs, and walking them here would report the same nodes a second time.
func discoverNodes(tf *token.File, parsed *ast.File) []*Node {
	nodes := make([]*Node, 0, 16)
	var stack []frame

	ast.Inspect(parsed, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return false
		}
		if isComment(n) {
			return false
		}

		node := &Node{Node: n, Range: nodeRange(tf, n)}
		if len(stack) > 0 {
			top := stack[len(stack)-1]
			node.Parent = top.node
			node.Func = top.fn
		}
		nodes = append(nodes, node)
		stack = append(stack, frame{node: node, fn: functionContext(node)})
		return true
	})
	return nodes
}

// functionContext returns the function context a node establishes for its
// children. A function declaration or function literal becomes the context for
// everything inside it; every other node passes the existing context through.
func functionContext(n *Node) *Node {
	switch n.Node.(type) {
	case *ast.FuncDecl, *ast.FuncLit:
		return n
	default:
		return n.Func
	}
}

// nodeRange records the physical range a construct occupies. A node whose
// positions the syntax tree does not establish — an empty file, or a node the
// parser left incomplete — yields an invalid range rather than a fabricated one.
func nodeRange(tf *token.File, n ast.Node) Range {
	return Range{Start: tokenPosition(tf, n.Pos()), End: tokenPosition(tf, n.End())}
}

// isComment reports whether a node is comment syntax rather than a Go
// construct.
func isComment(n ast.Node) bool {
	switch n.(type) {
	case *ast.CommentGroup, *ast.Comment:
		return true
	default:
		return false
	}
}
