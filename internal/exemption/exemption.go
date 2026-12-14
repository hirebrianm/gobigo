// Package exemption recognizes the developer-authored directive that excludes
// expensive but necessary work from a complexity budget check.
//
// It reads source and reports what it read, and nothing else. It reads one
// discovered file's real parsed comments and the snapshot's own bytes, resolves
// each directive-shaped comment to the syntax it excludes or to the reason it is
// not a directive, and keeps no state between calls. It never reads or writes the
// file system, never selects a target, never classifies cost, and never infers a
// bound from an exclusion: an excluded unit keeps the bound the analysis reported
// for it, and a unit with no directive is unaffected.
//
// # The directive
//
// One directive exists, at two granularities:
//
//	//gobigo:skip-check <reason>
//
// The token is exact and case-sensitive, must begin immediately after "//" with
// no space, and must be followed by a space and a nonblank human reason. A reason
// is required because an exclusion with no stated reason cannot be reviewed.
//
// A directive in a function or method's parser-attached doc group excludes the
// whole declaration. A directive on a line of its own immediately above one direct
// statement of a function or method body excludes that one statement — a marked
// loop is one statement, including its body — and it binds to that one statement
// by identity, never by a line, so a header that carries an initializer or a post
// statement does not disturb the binding and two marked statements of one body are
// told apart. No other placement is recognized: not a file, not a nested statement,
// not a closure's body, not a statement fragment, not a range toggle, and nothing
// is inherited from an enclosing scope by a directive that is not itself in one of
// the two positions.
//
// One declaration is excluded one way or the other. A doc-group directive and a
// statement directive of the same declaration overlap, and the overlap is reported
// rather than resolved, because a declaration that is both excluded whole and
// narrowed statement by statement states two different exclusions at once.
//
// # What is not a directive
//
// Recognition reads the comments the parser retained, so a lookalike inside a
// string, a raw string, a rune literal, ordinary prose, or a block comment is not
// a directive and produces no diagnostic. No source line is scanned by pattern:
// only a comment the parser kept is a candidate, and only the exact token makes
// one directive-shaped. A comment that is directive-shaped but malformed is
// reported as a Problem rather than ignored, because a developer who wrote it
// meant an exclusion and a silently dropped exclusion is a false sense of safety.
package exemption

import (
	"bytes"
	"go/ast"
	"strings"

	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Directive is the exact, case-sensitive token a developer writes to exclude work
// from a complexity budget check. It is not a flag value, not a configuration
// key, and not a generated annotation marker.
const Directive = "gobigo:skip-check"

// Valid reports whether one comment's own source text is a valid directive: the
// exact token immediately after "//", followed by a space and a nonblank reason.
//
// The text is the comment's physical bytes, as written in the file, and not the
// parser's retained text: only the file's bytes say how the directive is spelled,
// so no exclusion can be synthesized by parser normalization. A carriage return at
// the end of the text is the terminator of a CRLF line and not part of the reason.
func Valid(comment string) bool {
	_, valid, _ := read(comment)
	return valid
}

// Found is one recognized directive and what it excludes.
type Found struct {
	// Reason is the developer's stated reason. It is carried through to a report
	// for a reader and is never consulted for a decision.
	Reason string
	// Line is the physical line the directive comment is on, zero when the syntax
	// tree established none.
	Line int
}

// Problem is one directive-shaped comment that is not a valid directive. Every
// one of them fails a check: a developer who attempted an exclusion needs to know
// it did not take effect, and a check that ignored the attempt would report
// coverage the developer was told they had.
type Problem struct {
	// Line is the physical line the attempted directive is on, zero when the
	// syntax tree established none.
	Line int
	// Message explains what is wrong with the attempt. It names the directive's
	// required shape, so the diagnostic is actionable without a reference.
	Message string
}

// Result is what recognizing one file's directives produced.
type Result struct {
	// Whole maps a function or method declaration a directive excludes from
	// budget evaluation entirely.
	Whole map[*ast.FuncDecl]Found
	// Statements maps a direct statement of a function or method body a directive
	// excludes, to the function whose body holds it and to the directive.
	Statements map[ast.Stmt]Excluded
	// Problems holds the attempted directives that are not valid, in source
	// order. An empty Problems means every directive-shaped comment in the file
	// was a valid directive.
	Problems []Problem
}

// Excluded is one direct statement a directive excludes, with the function whose
// body holds it.
type Excluded struct {
	// Function is the function or method declaration whose body holds the
	// statement as one of its direct statements.
	Function *ast.FuncDecl
	// Reason is the developer's stated reason.
	Reason string
	// Line is the physical line the directive comment is on, zero when the syntax
	// tree established none.
	Line int
}

// Empty reports whether recognition found no directive and no problem at all.
func (r Result) Empty() bool {
	return len(r.Whole) == 0 && len(r.Statements) == 0 && len(r.Problems) == 0
}

// Recognize reads one discovered file's parsed comments and resolves every
// directive-shaped comment to what it excludes, or to the reason it is not a
// directive.
//
// The snapshot's own bytes decide how a directive is spelled and what precedes it
// on its physical line, so a directive sharing a line with code is reported rather
// than read as standalone, and a comment whose parser text differs from the bytes
// written is judged on the bytes. Positions are the unadjusted physical ones, so a
// //line directive cannot substitute a logical location for a physical one.
//
// The problems are reported in the order the parser retained the comments, which is
// source order, so a run over one file always states the same diagnostics first.
//
// A file whose syntax tree cannot be read produces no result: positions taken from
// another tree would name syntax that is not there.
func Recognize(snapshot source.Snapshot, file syntax.File) Result {
	root, ok := fileRoot(file)
	if !ok {
		return Result{}
	}
	index := buildIndex(file, root)
	docOf := docGroups(root)

	result := Result{
		Whole:      make(map[*ast.FuncDecl]Found),
		Statements: make(map[ast.Stmt]Excluded),
	}
	// Which declarations already have one of their direct statements excluded, so a
	// doc-group directive stated for the same declaration is caught as the overlap
	// it is without rescanning the statement map.
	narrowed := make(map[*ast.FuncDecl]bool)
	for _, group := range file.Comments {
		for _, comment := range group.List {
			position := file.Physical(comment.Slash)
			if !lineComment(snapshot.Data, position, comment) {
				// A block comment never states a directive, whatever it holds, so its
				// bytes are not read at all: the answer is known from the opening two
				// bytes.
				continue
			}
			reason, valid, problem := read(spelling(snapshot.Data, comment, position))
			if !valid && problem == "" {
				// Not directive-shaped at all: an ordinary comment or prose. Nothing
				// to report.
				continue
			}
			if !position.Valid() {
				// A position the syntax tree does not establish. Nothing is
				// fabricated, so the attempt is reported without a line rather
				// than dropped.
				result.Problems = append(result.Problems, Problem{Message: problem})
				continue
			}
			if !indentationOnly(snapshot.Data, position.Offset) {
				result.Problems = append(result.Problems, Problem{
					Line:    position.Line,
					Message: "the directive shares its physical line with other content, so it must be on a line of its own",
				})
				continue
			}
			if !valid {
				result.Problems = append(result.Problems, Problem{Line: position.Line, Message: problem})
				continue
			}
			if problem := bind(&result, index, narrowed, file, docOf[comment], position, reason); problem != "" {
				result.Problems = append(result.Problems, Problem{Line: position.Line, Message: problem})
			}
		}
	}
	return result
}

// spelling returns one comment's own bytes as they are physically written: from the
// comment's first "/" to the end of that physical line, minus the carriage return
// that terminates a CRLF line.
//
// go/parser does not retain every byte it read: it drops the carriage return of a
// CRLF-terminated line comment, and any other carriage return such a comment holds.
// Its text is therefore not an authority on how a directive is spelled, and a
// carriage return inside the token would read as a valid directive if it were. The
// file's own bytes decide, so no exclusion can be synthesized by parser
// normalization. The parser's text stands in for a position the tree does not
// establish, where the bytes cannot be found.
func spelling(data []byte, comment *ast.Comment, position syntax.Position) string {
	if !position.Valid() || position.Offset > len(data) {
		return comment.Text
	}
	rest := data[position.Offset:]
	end := len(rest)
	if index := bytes.IndexByte(rest, '\n'); index >= 0 {
		end = index
	}
	if end > 0 && rest[end-1] == '\r' {
		// A carriage return immediately before the newline is the terminator of a
		// CRLF line and not content of this one.
		end--
	}
	return string(rest[:end])
}

// lineComment reports whether a comment opens with "//", read from the file's own
// bytes rather than from the parser's text, so a block comment is told apart before
// any of its bytes are read. Where the position is not established, or the comment
// sits past the end of the bytes, the parser's text decides and a block comment is
// read the long way.
func lineComment(data []byte, position syntax.Position, comment *ast.Comment) bool {
	if !position.Valid() || position.Offset < 0 || position.Offset+1 >= len(data) {
		return strings.HasPrefix(comment.Text, "//")
	}
	return data[position.Offset] == '/' && data[position.Offset+1] == '/'
}

// fileRoot returns the file's own syntax node from its discovery result.
func fileRoot(file syntax.File) (*ast.File, bool) {
	if len(file.Nodes) == 0 || file.Nodes[0] == nil {
		return nil, false
	}
	root, ok := file.Nodes[0].Node.(*ast.File)
	return root, ok && root != nil
}

// read reads one comment's physical bytes against the directive grammar. It
// returns the reason and whether the comment is a valid directive, and what is
// wrong when it is directive-shaped but not valid. An empty problem with false
// means the comment is not directive-shaped and is an ordinary comment.
func read(text string) (reason string, valid bool, problem string) {
	if !strings.HasPrefix(text, "//") {
		// A block comment never states a directive, whatever it holds.
		return "", false, ""
	}
	body := strings.TrimSuffix(text[2:], "\r")
	if !strings.HasPrefix(body, Directive) {
		if strings.HasPrefix(strings.TrimLeft(body, " \t"), Directive) {
			return "", false, "the directive must begin immediately after // with no space: " +
				"write //" + Directive + " <reason>"
		}
		return "", false, ""
	}
	rest := body[len(Directive):]
	switch trimmed := strings.TrimSpace(rest); {
	case rest == "":
		return "", false, "the directive states no reason: write //" + Directive + " <reason>"
	case rest[0] != ' ' && rest[0] != '\t':
		// The token is followed by more of a word, so this is a different marker
		// and not this directive. Reading it as one would fail an unrelated
		// comment.
		return "", false, ""
	case trimmed == "":
		return "", false, "the directive states no reason: write //" + Directive + " <reason>"
	default:
		return trimmed, true, ""
	}
}

// bind resolves one valid directive to the syntax it excludes, and returns the
// reason it excludes nothing. A doc group binds the whole declaration; otherwise
// the directive must sit immediately above exactly one direct statement of a
// function or method body.
//
// A statement can be claimed only once: the directive that binds it is the one on
// the line immediately above it, and two directives cannot share that line. A
// declaration can be claimed twice, by two directives in its own doc group, and
// only the first stands. A declaration claimed one way cannot be claimed the other,
// so a doc-group directive beside a statement directive of the same body is an
// overlap rather than two exclusions.
func bind(result *Result, index index, narrowed map[*ast.FuncDecl]bool, file syntax.File,
	decl *ast.FuncDecl, position syntax.Position, reason string) string {
	if decl != nil {
		if _, taken := result.Whole[decl]; taken {
			return "the directive is already stated for this function or method"
		}
		if narrowed[decl] {
			return "a directive above one of this function's or method's direct statements already excludes " +
				"part of it, so excluding the whole declaration too is an overlap; state one exclusion or the other"
		}
		result.Whole[decl] = Found{Reason: reason, Line: position.Line}
		return ""
	}
	candidates := index.direct[position.Line+1]
	switch {
	case len(candidates) > 1:
		return "the directive is above more than one direct statement sharing a line, so it is ambiguous; give " +
			"each statement its own line"
	case len(candidates) == 1 && isStructural(candidates[0]):
		// A bare block and an empty statement are containers rather than work, and
		// the analysis reports no result for either, so such a target would exclude
		// nothing. It is refused as an invalid target in its own right rather than
		// read as a directive attached to nothing, because the reader can see the
		// block there and needs to be told the target is not exemptable.
		return "the directive is above a bare block or an empty statement, which is not work and excludes " +
			"nothing, so state it in the doc group of a function or method or above one statement the check " +
			"evaluates"
	case len(candidates) == 0:
		if len(index.every[position.Line+1]) > 0 {
			return "the directive is above a statement that is not a direct statement of a function or method " +
				"body, so it is nested and exempts nothing"
		}
		return "the directive is attached to nothing: state it in the doc group of a function or method, or on " +
			"the line immediately above one direct statement of a function or method body"
	}
	statement := candidates[0]
	// A direct statement that begins on the marked statement's closing line is a
	// sibling of the same extent, so the reader cannot tell whether the directive
	// excludes the statement the line above names or the region the two together
	// occupy. It is reported rather than resolved by guessing.
	if end := file.Physical(statement.End()); end.Valid() {
		for _, sibling := range index.direct[end.Line] {
			if sibling != statement {
				return "the directive is above a statement that shares a line with another direct statement, so " +
					"it is ambiguous; give each statement its own line"
			}
		}
	}
	function := index.owner[statement]
	if _, whole := result.Whole[function]; whole {
		return "a directive in this function's or method's doc group already excludes the whole declaration, so " +
			"excluding one of its direct statements as well is an overlap; state one exclusion or the other"
	}
	result.Statements[statement] = Excluded{Function: function, Reason: reason, Line: position.Line}
	narrowed[function] = true
	return ""
}

// index is the file's own syntax resolved once, so recognizing a file's directives
// is linear in the file and never quadratic in its comments or its statements.
type index struct {
	// every holds every statement that is not structural, by the physical line it
	// begins on. It answers a diagnostic only: what a line the directive failed to
	// attach to holds, so the failure can say whether the syntax there is nested or
	// is nothing at all.
	every map[int][]ast.Stmt
	// direct holds every direct statement of each function or method body — a bare
	// block and an empty statement included — by the physical line each one opens
	// on. Descendants are not here, so a loop header carrying an initializer or a
	// post statement does not make its own line look like two statements sharing it,
	// and a statement is matched by identity rather than by the line it happens to
	// be on. The structural ones are held so a line that holds a container beside
	// work is seen as ambiguous: the reader cannot tell which of the two a directive
	// above the line excludes.
	direct map[int][]ast.Stmt
	// owner names the function or method whose body holds a statement directly, so
	// no directive has to search the file for the declaration it sits in.
	owner map[ast.Stmt]*ast.FuncDecl
}

// buildIndex resolves the file's statements in one pass over its declarations, for
// the direct statements and their owner, and in one pass over the tree, for the
// statements a diagnostic has to name.
func buildIndex(file syntax.File, root *ast.File) index {
	out := index{
		every:  make(map[int][]ast.Stmt),
		direct: make(map[int][]ast.Stmt),
		owner:  make(map[ast.Stmt]*ast.FuncDecl),
	}
	for _, decl := range root.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		for _, stmt := range fn.Body.List {
			// A structural statement is indexed too, so a line that holds one beside
			// work reads as ambiguous rather than as two statements' worth of
			// nothing, but it is never indexed as an owner: only a statement the
			// analysis reported a result for can be excluded.
			if !isStructural(stmt) {
				out.owner[stmt] = fn
			}
			if position := file.Physical(stmt.Pos()); position.Valid() {
				out.direct[position.Line] = append(out.direct[position.Line], stmt)
			}
		}
	}
	ast.Inspect(root, func(n ast.Node) bool {
		stmt, ok := n.(ast.Stmt)
		if !ok || stmt == nil || isStructural(stmt) {
			return true
		}
		// A container is skipped because it opens on the same physical line as the
		// structure it holds — the "{" of a loop header, say — so recording it
		// would read as syntax the directive could have bound to.
		if position := file.Physical(stmt.Pos()); position.Valid() {
			out.every[position.Line] = append(out.every[position.Line], stmt)
		}
		return true
	})
	return out
}

// isStructural reports whether a statement is a container rather than work.
func isStructural(stmt ast.Stmt) bool {
	switch stmt.(type) {
	case *ast.BlockStmt, *ast.EmptyStmt:
		return true
	default:
		return false
	}
}

// docGroups maps every comment of every top-level function or method's doc group
// to that declaration. Only a function or method's parser-attached doc group
// excludes a whole declaration, so no other doc field is consulted, and the map is
// keyed by the comment the parser retains rather than by a position, so no
// position is resolved twice.
func docGroups(root *ast.File) map[*ast.Comment]*ast.FuncDecl {
	out := make(map[*ast.Comment]*ast.FuncDecl)
	for _, decl := range root.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Doc == nil {
			continue
		}
		for _, comment := range fn.Doc.List {
			out[comment] = fn
		}
	}
	return out
}

// indentationOnly reports whether only indentation precedes offset in the source.
//
// The line the offset falls on is found by walking back to the preceding newline,
// so no line table is built and the cost stays proportional to the indentation
// rather than to the file. A byte order mark is not source text, so it does not
// disqualify a line, and a carriage return belongs to the terminator of the
// preceding line rather than to this one.
func indentationOnly(data []byte, offset int) bool {
	start := 0
	for index := offset - 1; index >= 0; index-- {
		if data[index] == '\n' {
			start = index + 1
			break
		}
	}
	if start == 0 && len(data) >= 3 && data[0] == 0xef && data[1] == 0xbb && data[2] == 0xbf {
		start = 3
	}
	if offset < start {
		return false
	}
	for _, b := range data[start:offset] {
		if b != ' ' && b != '\t' {
			return false
		}
	}
	return true
}
