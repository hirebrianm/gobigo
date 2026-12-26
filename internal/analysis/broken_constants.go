package analysis

import (
	"errors"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// indexBrokenConstants fills ev.brokenConstants with the constants the checker
// will not vouch for, and every constant derived from one. The field stays nil
// when no constant is faulty, which is the case a diagnostic that reaches no
// declaration leaves it in.
//
// The test is the checker's own and nothing else: a diagnostic inside a declared
// name's or value expression's physical range in the shared file set, and object
// identity for the derivation. No diagnostic prose and no name spelling takes
// part, so a clean constant that happens to share a name, an independent valid
// declaration elsewhere in the package and a shadowing local all stay usable.
func indexBrokenConstants(ev *evidence, files []*ast.File, diagnostics []error) {
	positions := diagnosticPositions(diagnostics)
	if len(positions) == 0 {
		// Every diagnostic is unlocated, so the file's own problem index already
		// withholds every confident result and this index would add nothing.
		return
	}
	if !constDeclarationHoldsDiagnostic(files, positions) {
		// An unrelated diagnostic — an unloaded import is the common one — costs no
		// graph and walks no constant expression.
		return
	}
	broken := faultyConstants(ev, files, positions)
	if len(broken) > 0 {
		ev.brokenConstants = broken
	}
}

// constDeclarationHoldsDiagnostic reports whether any const declaration of any
// selected tree states a physical range holding a diagnostic.
func constDeclarationHoldsDiagnostic(files []*ast.File, positions []token.Pos) bool {
	for _, file := range files {
		found := false
		ast.Inspect(file, func(node ast.Node) bool {
			if found || node == nil {
				return false
			}
			// Pos and End can recurse through a deep expression chain, so the
			// descent prunes only on these cheap enclosing ranges.
			switch n := node.(type) {
			case *ast.File, *ast.FuncDecl, *ast.BlockStmt:
				return diagnosticAt(positions, n.Pos(), n.End())
			case *ast.GenDecl:
				held := diagnosticAt(positions, n.Pos(), n.End())
				found = held && n.Tok == token.CONST
				return held
			}
			return true
		})
		if found {
			return true
		}
	}
	return false
}

// faultyConstants indexes the constants the diagnostics reach and returns the ones
// the readers of a fixed count must decline.
//
// A duplicate package-level declaration leaves go/types holding a usable object
// and value for the name even though the source declares it twice and the program
// does not compile, and a constant whose value reads one of them inherits that
// same recovered value. A spec that states no value repeats the value list of the
// spec before it in the same block and inherits the fault the same way, and a
// value list the names cannot map states no count for any name it declares,
// however many values the checker recovered for them. None of these states an
// established fixed count, so the readers of a count decline them all.
func faultyConstants(ev *evidence, files []*ast.File, positions []token.Pos) map[*types.Const]bool {
	// outputs holds each distinct value expression once, with every constant the
	// declaration maps to it: an implicit repetition shares the expression node of
	// the value it repeats, and one value can serve several names. affected is the
	// reverse graph, from a constant a value reads to the expressions that read it.
	// An edge names the expression rather than each constant it declares, so an
	// expression that reads R constants and declares M of them costs R + M edges
	// instead of R × M, and the drain spends each expression once.
	outputs := map[ast.Expr][]*types.Const{}
	affected := map[*types.Const][]ast.Expr{}
	broken := map[*types.Const]bool{}
	var queue []*types.Const
	fail := func(konst *types.Const) {
		if !broken[konst] {
			broken[konst] = true
			queue = append(queue, konst)
		}
	}
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			general, ok := node.(*ast.GenDecl)
			if !ok || general.Tok != token.CONST {
				return true
			}
			// A spec that states no value repeats the value list of the nearest
			// earlier spec in the same block that stated one.
			var inherited []ast.Expr
			for _, spec := range general.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				values := value.Values
				if len(values) > 0 {
					inherited = values
				} else {
					values = inherited
				}
				if len(values) != len(value.Names) {
					// Go never lets one value declare several names, and never one
					// name several values, so a list of any other length states no
					// count for any name here, whatever the checker recovered.
					for _, name := range value.Names {
						if konst, ok := ev.defs[name].(*types.Const); ok {
							fail(konst)
						}
					}
					continue
				}
				for i, name := range value.Names {
					konst, ok := ev.defs[name].(*types.Const)
					if !ok {
						// The checker declined to declare this name, so nothing a
						// reader could resolve denotes it here.
						continue
					}
					if diagnosticAt(positions, name.Pos(), name.End()) {
						fail(konst)
					}
					outputs[values[i]] = append(outputs[values[i]], konst)
				}
			}
			return true
		})
	}
	// Each distinct value expression is inspected once: a diagnostic inside its own
	// range refuses every constant mapped to it, and each constant it reads gains
	// one edge back to the expression. A function literal body is a scope of its
	// own that the walk above already indexes, and the value it computes is not
	// part of this expression's count, so its reads are no dependency of it.
	for expr, declared := range outputs {
		if diagnosticAt(positions, expr.Pos(), expr.End()) {
			for _, konst := range declared {
				fail(konst)
			}
		}
		ast.Inspect(expr, func(node ast.Node) bool {
			if _, ok := node.(*ast.FuncLit); ok {
				return false
			}
			ident, ok := node.(*ast.Ident)
			if !ok {
				return true
			}
			if konst, ok := ev.uses[ident].(*types.Const); ok {
				affected[konst] = append(affected[konst], expr)
			}
			return true
		})
	}
	// The worklist propagates a broken constant through the expressions that read
	// it to everything those expressions declare, so a chain settles without
	// recursion and a cyclic declaration cannot loop. An expression spent by one
	// trigger is deleted, which leaves every later read of it a no-op.
	for len(queue) > 0 {
		konst := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, expr := range affected[konst] {
			declared, ok := outputs[expr]
			if !ok {
				continue
			}
			delete(outputs, expr)
			for _, dependent := range declared {
				fail(dependent)
			}
		}
	}
	return broken
}

// diagnosticPositions collects the physical positions of the checker's diagnostics
// into one sorted slice. Token positions are unique within a file set and the byte
// ranges of two token files never overlap, so one half-open containment test needs
// no grouping by file. A diagnostic with no locatable position belongs to no
// declaration; the file's own problem index already refuses every confident result
// in such a file.
func diagnosticPositions(diagnostics []error) []token.Pos {
	var positions []token.Pos
	for _, err := range diagnostics {
		var checkerErr types.Error
		if errors.As(err, &checkerErr) && checkerErr.Pos.IsValid() {
			positions = append(positions, checkerErr.Pos)
		}
	}
	slices.Sort(positions)
	return positions
}

// diagnosticAt reports whether any diagnostic position falls in the half-open
// range [start, end).
func diagnosticAt(positions []token.Pos, start, end token.Pos) bool {
	at, _ := slices.BinarySearch(positions, start)
	return at < len(positions) && positions[at] < end
}
