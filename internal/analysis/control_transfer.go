package analysis

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// branchTransferProof establishes the local cost of executing one direct unlabeled
// `break` or `continue` whose associated statement the rules can name: Θ(1) per
// execution, in any branch.
//
// Under the source operation model the transfer is one jump to a point the program
// fixes: the statement after the loop for a `break`, and the loop's own continuation
// point for a `continue`. Neither depends on a value this analysis would have to
// evaluate, so the transfer costs a fixed number of steps however the program got
// there.
//
// The proof claims nothing else. The transfer performs no loop post, condition or
// iteration step of its own, runs no iterator work and does none of the work the
// loop skips; whether the loop runs something after the transfer is a question about
// the loop, and this says nothing about it. Nor does it say anything about how often
// the statement is reached, the cost of the enclosing declaration, loop termination,
// bounds or safety, deferred work, storage, allocation or the caller.
// It only ever lands on a transfer no rule has already classified, and it never
// writes the statement memo, so no enclosing composition reads it.
func (a *analyzer) branchTransferProof(node *syntax.Node, stmt ast.Stmt) (classification, bool) {
	transfer, ok := stmt.(*ast.BranchStmt)
	// One plain break or continue only: a label redirects the transfer to a statement
	// this proof never resolves, and `goto` and `fallthrough` are transfers of their
	// own that the rules do not read.
	if !ok || transfer.Label != nil || a.unsound(node) {
		return classification{}, false
	}
	if transfer.Tok != token.BREAK && transfer.Tok != token.CONTINUE {
		return classification{}, false
	}
	target, ok := a.branchTarget(node, transfer.Tok)
	if !ok {
		return classification{}, false
	}
	named := "an ordinary for statement"
	if _, isRange := target.(*ast.RangeStmt); isRange {
		named = "a range statement over a built-in type the checker resolved"
	}
	return constant([]string{
		"the statement is one direct break or continue with no label, so Go resolves it to one " +
			"associated statement and nothing redirects it",
		"the nearest enclosing statement of that kind is " + named + ", so the point the transfer " +
			"leaves for is fixed by the source",
		"under the source operation model the transfer is that one jump, so the claim covers the jump " +
			"alone: it performs no post, condition or iteration step of its own, runs no iterator work and " +
			"does none of the work the loop skips, and it says nothing about what the loop runs after it",
	}, "an unlabeled control transfer jumps to its loop's statically determined target, so the "+
		"transfer takes Θ(1)"), true
}

// branchTarget returns the statement one direct unlabeled transfer leaves, following
// discovery's own parents and stopping where Go stops.
//
// The walk stops at the innermost enclosing function declaration or closure: a
// transfer never crosses into an enclosing function, so a loop outside one is not a
// target of a statement inside it. Labels are passed over, because a label redirects
// only a labeled transfer and an unlabeled one is unaffected by the labels around it.
//
// For a `break` the associated statements are the nearest enclosing for, range,
// switch, type switch or select, and the rules bound none of the last three, so a
// transfer that reaches one stays unknown. A `continue` reaches past a switch and a
// select to the nearest enclosing for or range, which is what Go resolves. Either
// way a range that fails the built-in check is refused rather than skipped: it is the
// statement the transfer leaves for, so an outer loop cannot answer for it.
func (a *analyzer) branchTarget(discovered *syntax.Node, tok token.Token) (ast.Stmt, bool) {
	for parent := discovered.Parent; parent != nil; parent = parent.Parent {
		switch node := parent.Node.(type) {
		case *ast.FuncDecl, *ast.FuncLit:
			return nil, false
		case *ast.ForStmt:
			return node, true
		case *ast.RangeStmt:
			if a.builtInRange(node) {
				return node, true
			}
			return nil, false
		case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			if tok == token.BREAK {
				return nil, false
			}
		}
	}
	return nil, false
}

// builtInRange reports whether one range statement ranges over a value the language's
// own range forms know: a slice, an array or a pointer to one, a string, a map, a
// receive-capable channel or an integer, each resolved by the checker to that shape.
//
// The gate is about the transfer alone. A range over a function — Go's iterators —
// can resume arbitrary work in the callee every time control leaves it, including
// running the deferred cleanup of that callee's own body, so the rules cannot say
// what one transfer out of such a loop costs. A type parameter, an invalid type an
// unloaded import leaves behind and a type this selection did not resolve each leave
// the same question open, and the walk refuses all three rather than reaching past
// the loop for an outer one.
//
// A recovered shape is not by itself proof that the source ranges over a value of
// that shape. The operand must be a value the checker typed, no name it is written
// with — its own, or the element a pointer to an array names — may be one the
// checker reported a problem in, and the header must carry no problem of its own,
// because go/types recovers a usable type for several headers it rejects: a type name
// written where a value belongs, a send-only channel, and a range that declares one
// variable too many each keep the shape they recovered.
func (a *analyzer) builtInRange(loop *ast.RangeStmt) bool {
	if !a.evidence.valueEstablished(loop.X) {
		return false
	}
	resolved := a.evidence.typeOf(loop.X)
	// A name the checker reported a problem in leaves go/types holding a usable
	// object and a usable recovered type, so the mark is read on the type the
	// source wrote. Unaliasing first would erase the name and leave a sound
	// underlying type standing in for a faulty declaration.
	if wordTypeIsBroken(&a.evidence, resolved) {
		return false
	}
	if a.rangeHeaderHoldsProblem(loop) {
		return false
	}
	// A string and an integer are the two Basic kinds Go ranges over, counted by
	// kind flag rather than by identity: an untyped string or integer constant is
	// its own Basic, and an invalid type carries no kind info, so an unloaded import
	// and a broken operand match neither. A type parameter is no basic type at all.
	if basic, ok := underlyingOf(resolved).(*types.Basic); ok && basic.Info()&types.IsString != 0 {
		return true
	}
	if isInteger(resolved) {
		return true
	}
	switch underlying := underlyingOf(resolved).(type) {
	case *types.Slice, *types.Array, *types.Map:
		return true
	case *types.Chan:
		// A send-only channel has nothing to receive, so the loop the transfer
		// leaves is one the language rejects.
		return underlying.Dir() != types.SendOnly
	case *types.Pointer:
		// The element is read the same way as the whole operand: a pointer to an
		// array a faulty name declared keeps the array shape the compiler rejects,
		// so the element's own name is consulted before its shape is.
		if wordTypeIsBroken(&a.evidence, underlying.Elem()) {
			return false
		}
		_, isElement := underlyingOf(underlying.Elem()).(*types.Array)
		return isElement
	default:
		// A function — Go's iterators — and every other shape stay unknown.
		return false
	}
}

// rangeHeaderHoldsProblem reports whether the checker reported a problem anywhere in
// the range statement's header.
//
// The header is every token the statement writes before its body: the `for` keyword,
// the key and value it declares, the `:=` or `=`, the `range` keyword and the
// expression it ranges over. The built-in check reads all of it, so a problem on any
// of it refuses the transfer even when the operand still recovered a usable type —
// go/types rejects `for _ := range x` while holding a slice for `x`, and that
// diagnostic sits on the `:=` no expression covers.
//
// The body and every sibling statement keep their own records: the interval stops at
// the body's opening brace, so one problem in either leaves the header's own evidence
// alone.
func (a *analyzer) rangeHeaderHoldsProblem(loop *ast.RangeStmt) bool {
	if !a.evidence.illTyped || len(a.evidence.problems) == 0 {
		return false
	}
	// The header ends where the body begins, and a range the parser left without a
	// body ends at the expression it ranges over.
	end := loop.X.End()
	if loop.Body != nil && loop.Body.Lbrace.IsValid() {
		end = loop.Body.Lbrace
	}
	// Discovery holds the statement's own physical start and the checker's positions
	// resolve against the same bytes, so the header is that start plus the distance
	// from the `for` keyword to the end of the header. A statement this selection
	// holds no physical range for, or a header the parser left incomplete, cannot be
	// measured against a diagnostic and refuses rather than passing.
	statement := a.nodes[loop]
	if a.problems.invalid || statement == nil || !statement.Range.Valid() ||
		!loop.Pos().IsValid() || !end.IsValid() {
		return true
	}
	width := int(end) - int(loop.Pos())
	if width < 0 {
		return true
	}
	start := statement.Range.Start.Offset
	return a.problems.contains(start, start+width)
}
