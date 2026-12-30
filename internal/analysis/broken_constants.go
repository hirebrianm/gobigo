package analysis

import (
	"errors"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// indexBrokenConstants fills ev.brokenConstants with the constants the checker's
// diagnostics reach directly; the broken-name closure extends the same map over
// every constant derived from one. An erroneous check leaves the map in place,
// empty when no constant is faulty — which is the case a diagnostic that reaches
// no declaration leaves it in — so the closure can extend the one map every copy
// of the selection holds. Only a clean check leaves the field nil, which is the
// case no diagnostic runs this for.
//
// The test is the checker's own and nothing else: a diagnostic inside a declared
// name's, a stated type's or a value expression's physical range in the shared
// file set, and a value list the names cannot map. No diagnostic prose and no
// name spelling takes part, so a clean constant that happens to share a name, an
// independent valid declaration elsewhere in the package and a shadowing local
// all stay usable.
func indexBrokenConstants(ev *evidence, files []*ast.File, diagnostics []error) {
	broken := map[*types.Const]bool{}
	ev.brokenConstants = broken
	positions := diagnosticPositions(diagnostics, true)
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
	for konst := range faultyConstants(ev, files, positions) {
		broken[konst] = true
	}
}

// indexBrokenVariables fills ev.brokenVariables with the variables a checker hard
// diagnostic reaches at a declared name's own site — a name the source declares
// twice, a package variable or a struct field alike; the broken-name closure
// extends the map over every inferred variable declaration whose matched
// initializer reads one. A duplicate declaration still leaves go/types holding a
// usable object for the first declaration, so the recovered type alone does not
// show the name named one storage: the diagnostic at the name site does. Every
// declared name the checker holds an object for is a candidate, struct fields
// included, so the exact object a later read, store or selection resolves to is
// what the index decides.
//
// Only a hard diagnostic seeds the index: the soft unused-variable report lands
// on a declared name too and states no identity failure. Only the name site
// itself is consulted, so a clean declaration that shares a name, an independent
// valid declaration elsewhere and a shadowing parameter all stay usable. An
// erroneous check leaves the map in place, empty when no variable is faulty, so
// the closure can extend the one map every copy of the selection holds; only a
// clean check leaves the field nil, which is the case no diagnostic runs this
// for.
func indexBrokenVariables(ev *evidence, diagnostics []error) {
	broken := map[*types.Var]bool{}
	ev.brokenVariables = broken
	positions := diagnosticPositions(diagnostics, false)
	if len(positions) == 0 {
		// Every diagnostic is unlocated or soft, so no declared name is refused
		// and this index would add nothing.
		return
	}
	for ident, object := range ev.defs {
		variable, ok := object.(*types.Var)
		if !ok || !diagnosticAt(positions, ident.Pos(), ident.End()) {
			continue
		}
		broken[variable] = true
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

// faultyConstants indexes the constants the diagnostics reach directly: a name,
// a stated type or a value expression whose physical range holds one, and a value
// list the names cannot map. A duplicate package-level declaration leaves
// go/types holding a usable object and value for the name even though the source
// declares it twice and the program does not compile, so none of these states an
// established fixed count. Every constant derived from one is the broken-name
// closure's work, which runs after this pass with the type index open to it as
// well, so this pass propagates nothing.
func faultyConstants(ev *evidence, files []*ast.File, positions []token.Pos) map[*types.Const]bool {
	// outputs holds each distinct value expression once, with every constant the
	// declaration maps to it: an implicit repetition shares the expression node of
	// the value it repeats, and one value can serve several names.
	outputs := map[ast.Expr][]*types.Const{}
	broken := map[*types.Const]bool{}
	fail := func(names []*ast.Ident) {
		for _, name := range names {
			if konst, ok := ev.defs[name].(*types.Const); ok {
				broken[konst] = true
			}
		}
	}
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			general, ok := node.(*ast.GenDecl)
			if !ok || general.Tok != token.CONST {
				return true
			}
			// A spec that states no value repeats the value list, and the type that
			// travels with it, of the nearest earlier spec in the same block that
			// stated them.
			var inheritedType ast.Expr
			var inherited []ast.Expr
			for _, spec := range general.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				declaredType := value.Type
				values := value.Values
				if len(values) > 0 {
					inherited = values
					inheritedType = declaredType
				} else {
					values = inherited
					if declaredType == nil {
						declaredType = inheritedType
					}
				}
				if len(values) != len(value.Names) {
					// Go never lets one value declare several names, and never one
					// name several values, so a list of any other length states no
					// count for any name here, whatever the checker recovered.
					fail(value.Names)
					continue
				}
				if declaredType != nil && diagnosticAt(positions, declaredType.Pos(), declaredType.End()) {
					fail(value.Names)
				}
				for i, name := range value.Names {
					if diagnosticAt(positions, name.Pos(), name.End()) {
						fail([]*ast.Ident{name})
					}
					if konst, ok := ev.defs[name].(*types.Const); ok {
						outputs[values[i]] = append(outputs[values[i]], konst)
					}
				}
			}
			return true
		})
	}
	// Each distinct value expression is inspected once: a diagnostic inside its own
	// range refuses every constant mapped to it. A function literal body is a scope
	// of its own that the walk above already indexes, and the value it computes is
	// not part of this expression's count, so its reads are no dependency of it.
	for expr, declared := range outputs {
		if diagnosticAt(positions, expr.Pos(), expr.End()) {
			for _, konst := range declared {
				broken[konst] = true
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
// in such a file. A soft report states no defect a declaration rests on — the
// unused-variable report above all lands on a declared name while leaving the
// declaration sound — so a caller that seeds a broken index from a name site
// excludes them.
func diagnosticPositions(diagnostics []error, includeSoft bool) []token.Pos {
	var positions []token.Pos
	for _, err := range diagnostics {
		var checkerErr types.Error
		if errors.As(err, &checkerErr) && checkerErr.Pos.IsValid() && (includeSoft || !checkerErr.Soft) {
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
